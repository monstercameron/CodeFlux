package testharness

import (
	"context"
	"database/sql"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"

	_ "modernc.org/sqlite"
)

// TestREPO041_StartMountedThreadProducesRealDurableRows builds the exact
// fixture the mounted browser matrix needs (REPO-041) without a browser: it
// drives StartMountedThread's real requirement through a real Application
// over real SQLite, the same call `codeflux-dev seed success` makes under
// CODEFLUX_DEV_SEED_SERVE=1, and then reads the produced database back with a
// plain read-only connection rather than trusting that the drive succeeded.
// "The fixture works" means real rows exist in messages, tasks, task_events,
// and the graph tables -- not merely that StartMountedThread returned nil.
//
// It deliberately leaves FrontendAssetsDirectory empty: this test only needs
// the database and task-control surface a browser would point at, not a
// served browser page, so it never touches the shared, fixed
// .artifacts/frontend asset directory `codeflux-dev build-frontend` writes
// to -- the resource collision that has blocked this ticket's browser-based
// verification before, under concurrent lanes.
func TestREPO041_StartMountedThreadProducesRealDurableRows(t *testing.T) {
	name := "codeflux-worker"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	workerPath := filepath.Join(t.TempDir(), name)
	buildCtx, cancelBuild := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelBuild()
	buildCmd := exec.CommandContext(buildCtx,
		"go", "build", "-o", workerPath, "codeflux.dev/codeflux/cmd/codeflux-worker")
	if built, err := buildCmd.CombinedOutput(); err != nil {
		t.Skipf("cannot build the worker executable in this environment: %v\n%s", err, built)
	}

	root := t.TempDir()
	// The failure-handling gate (agent_adversarial_review.go,
	// mainReportsAndExits) mechanically faults a main that discards
	// fmt.Println's result, and a scripted model cannot respond to that
	// send-back, so the fixture program arrives already holding the exact
	// remedy the gate names: check the write, report on os.Stderr, exit 1.
	const program = "package main\n\nimport (\n\t\"fmt\"\n\t\"os\"\n)\n\n" +
		"// main prints the report line this task was asked for, reporting a\n" +
		"// failed standard-output write on os.Stderr with a non-zero exit\n" +
		"// rather than claiming success for a line nobody received.\n" +
		"func main() {\n" +
		"\tif _, err := fmt.Println(\"report\"); err != nil {\n" +
		"\t\tfmt.Fprintln(os.Stderr, err)\n" +
		"\t\tos.Exit(1)\n" +
		"\t}\n}\n"
	const programTest = "package main\n\nimport \"testing\"\n\n" +
		"// TestReport calls main to confirm the program runs without a panic.\n" +
		"func TestReport(t *testing.T) {\n\tmain()\n}\n"

	ctx, cancelRun := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancelRun()
	result, err := StartMountedThread(ctx, MountedThreadOptions{
		Root:             root,
		WorkerExecutable: workerPath,
		Requirement:      "Create cmd/report/main.go so the program prints a report line.\n\n<<<ACCEPTANCE\nexpected:\nreport\n>>>",
		AffectedPackages: []string{"cmd/report"},
		EditPath:         "cmd/report/main.go",
		EditContent:      program,
		TestPath:         "cmd/report/main_test.go",
		TestContent:      programTest,
	})
	if err != nil {
		t.Fatalf("StartMountedThread: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancelShutdown := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancelShutdown()
		_ = result.Application.Shutdown(shutdownCtx)
	})

	if result.FinalState != domain.TaskStateAwaitingReview && result.FinalState != domain.TaskStateCompleted {
		t.Fatalf("final state = %q, want awaiting-review or completed", result.FinalState)
	}
	if result.ThreadID.IsZero() || result.TaskID.IsZero() {
		t.Fatalf("result carries a zero identity: thread=%v task=%v", result.ThreadID, result.TaskID)
	}

	dbPath := filepath.Join(root, "coordinator.sqlite3")
	handle, err := sql.Open("sqlite", "file:"+dbPath+"?mode=ro")
	if err != nil {
		t.Fatalf("open the produced database: %v", err)
	}
	defer handle.Close()

	// The requirement message this run recorded -- not a row the test
	// inserted, the same AppendMessage call driveMountedRequirement makes for
	// a real composer submission.
	var messageCount int
	if err := handle.QueryRowContext(ctx,
		`SELECT count(*) FROM messages WHERE thread_id = ?`, result.ThreadID.String(),
	).Scan(&messageCount); err != nil {
		t.Fatalf("count messages: %v", err)
	}
	if messageCount < 1 {
		t.Fatalf("messages for thread %s = %d, want at least 1", result.ThreadID, messageCount)
	}

	// The task's own durable row, in the state StartMountedThread reported.
	var taskState string
	if err := handle.QueryRowContext(ctx,
		`SELECT state FROM tasks WHERE id = ? AND thread_id = ?`,
		result.TaskID.String(), result.ThreadID.String(),
	).Scan(&taskState); err != nil {
		t.Fatalf("read the task row: %v", err)
	}
	if domain.TaskState(taskState) != result.FinalState {
		t.Fatalf("durable task state = %q, want %q (what the drive reported)", taskState, result.FinalState)
	}

	// The durable event journal a real run through the agent loop and the
	// state machine actually produces -- plan, tool calls, transitions.
	var eventCount int
	if err := handle.QueryRowContext(ctx,
		`SELECT count(*) FROM task_events WHERE task_id = ?`, result.TaskID.String(),
	).Scan(&eventCount); err != nil {
		t.Fatalf("count task events: %v", err)
	}
	if eventCount < 1 {
		t.Fatalf("task_events for task %s = %d, want at least 1", result.TaskID, eventCount)
	}

	// The task graph REPO-044 wired real emitters for: real nodes across
	// more than one class, joined from the task through its graph binding
	// rather than assumed from a fixed count, because the exact number is
	// this run's business, not this test's.
	var nodeCount, classCount int
	if err := handle.QueryRowContext(ctx, `
		SELECT count(*), count(DISTINCT gnr.node_class)
		FROM graph_task_bindings AS binding
		JOIN graph_node_revisions AS gnr ON gnr.graph_id = binding.graph_id
		WHERE binding.task_id = ?
	`, result.TaskID.String()).Scan(&nodeCount, &classCount); err != nil {
		t.Fatalf("count graph nodes: %v", err)
	}
	if nodeCount < 1 {
		t.Fatalf("graph nodes for task %s = %d, want at least 1", result.TaskID, nodeCount)
	}
	if classCount < 2 {
		t.Fatalf("distinct graph node classes for task %s = %d, want at least 2 (REPO-044)", result.TaskID, classCount)
	}

	t.Logf("REPO-041 fixture: thread=%s task=%s state=%s messages=%d task_events=%d graph_nodes=%d classes=%d",
		result.ThreadID, result.TaskID, result.FinalState, messageCount, eventCount, nodeCount, classCount)
}
