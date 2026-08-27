package runtranscript

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// rung6DatabasePath names the retained isolated rung-6 ladder run.
//
// It is a disposable artifact, so this check skips rather than fails when it
// is absent: a machine that has not run the ladder has nothing to verify
// against, and failing there would make a clean clone look broken.
const rung6DatabasePath = "../../.artifacts/ladder/" +
	"20260824T155346Z-isolated-rung-6-1005401659/codeflux.sqlite3"

// openRung6Transcript loads the rung-6 run against a private copy.
//
// The copy matters. Opening a SQLite database creates journal files beside it,
// and this one is another lane's retained evidence; a verification that
// mutates its subject is not a read-only verification.
func openRung6Transcript(t *testing.T) Transcript {
	t.Helper()
	source, err := filepath.Abs(rung6DatabasePath)
	if err != nil {
		t.Skipf("resolve rung-6 database: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Skipf("the retained rung-6 database is not present: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	copyFile(t, source, destination)
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(source + suffix); err == nil {
			copyFile(t, source+suffix, destination+suffix)
		}
	}

	ctx := context.Background()
	database, err := storage.Open(ctx, storage.OpenOptions{Path: destination})
	if err != nil {
		t.Fatalf("open rung-6 copy: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatalf("repositories: %v", err)
	}
	tasks, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectTask, Limit: 2,
	})
	if err != nil || len(tasks.Rows) == 0 {
		t.Fatalf("inspect task: %v (rows %d)", err, len(tasks.Rows))
	}
	taskID, err := domain.ParseTaskID(tasks.Rows[0].Fields["id"])
	if err != nil {
		t.Fatalf("parse task: %v", err)
	}
	runs, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectRun, TaskID: taskID.String(), Limit: 1,
	})
	if err != nil || len(runs.Rows) == 0 {
		t.Fatalf("inspect run: %v (rows %d)", err, len(runs.Rows))
	}
	transcript, err := Load(ctx, repositories, taskID, runs.Rows[0].Fields["id"])
	if err != nil {
		t.Fatalf("load transcript: %v", err)
	}
	return transcript
}

func copyFile(t *testing.T, source, destination string) {
	t.Helper()
	input, err := os.Open(source)
	if err != nil {
		t.Fatalf("open %s: %v", source, err)
	}
	defer func() { _ = input.Close() }()
	output, err := os.Create(destination)
	if err != nil {
		t.Fatalf("create %s: %v", destination, err)
	}
	if _, err := io.Copy(output, input); err != nil {
		_ = output.Close()
		t.Fatalf("copy %s: %v", source, err)
	}
	if err := output.Close(); err != nil {
		t.Fatalf("close %s: %v", destination, err)
	}
}

// TestPIPE168bRung6RendersEightIdenticallyRejectedPlanningTurns pins the
// planning half of the real run this work was designed against.
func TestPIPE168bRung6RendersEightIdenticallyRejectedPlanningTurns(t *testing.T) {
	transcript := openRung6Transcript(t)
	var planning []TurnRecord
	for _, turn := range transcript.Turns {
		if turn.Phase == PhasePlanning {
			planning = append(planning, turn)
		}
	}
	if len(planning) != 8 {
		t.Fatalf("planning turns = %d, want 8", len(planning))
	}
	for _, turn := range planning {
		if !strings.HasPrefix(turn.Verdict.Label, LabelRejectedPrefix) {
			t.Fatalf("%s verdict = %q, want a rejection", turn.Ref, turn.Verdict.Label)
		}
		if turn.Verdict.Basis != BasisTurnRecord {
			t.Fatalf("%s basis = %q, want the turn's own record", turn.Ref, turn.Verdict.Basis)
		}
		if !turn.Prompt.Complete() || !turn.Schema.Complete() || !turn.Reply.Complete() {
			t.Fatalf("%s is missing a body: prompt=%v schema=%v reply=%v",
				turn.Ref, turn.Prompt.Kind, turn.Schema.Kind, turn.Reply.Kind)
		}
		if turn.PlanningPhase != "interface" || turn.PredecessorRevision != 2 {
			t.Fatalf("%s frontier = %s r%d, want interface r2",
				turn.Ref, turn.PlanningPhase, turn.PredecessorRevision)
		}
	}
	// The identical-rejection machinery is what makes these a single frontier
	// rather than eight unrelated refusals.
	first := planning[0].Verdict.Reason
	for _, turn := range planning[1:] {
		if turn.Verdict.Reason != first {
			t.Fatalf("%s rejection differs from the first; the run's own record says "+
				"all eight were refused identically", turn.Ref)
		}
	}
	if !strings.Contains(first, "interface contract violation") {
		t.Fatalf("rejection reason = %q", first)
	}
}

// TestPIPE168bRung6YieldsNoPreferencePairs is the negative case the design
// hinges on: eight rejections at one frontier and no acceptance behind them
// is not a preference signal, and an exporter that produced pairs here would
// be inventing the accepted side.
func TestPIPE168bRung6YieldsNoPreferencePairs(t *testing.T) {
	transcript := openRung6Transcript(t)
	var supervised, preference strings.Builder
	result, err := Export(transcript, &supervised, &preference)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if result.PreferencePairs != 0 {
		t.Fatalf("preference pairs = %d, want none; nothing was accepted at that frontier",
			result.PreferencePairs)
	}
	if preference.Len() != 0 {
		t.Fatalf("preference corpus is not empty:\n%s", preference.String())
	}
	if result.SupervisedExamples != 0 {
		t.Fatalf("supervised examples = %d, want none; no turn was accepted",
			result.SupervisedExamples)
	}
	if !containsSubstring(result.Notes, "no frontier in this run holds both") {
		t.Fatalf("the empty corpus was not explained: %v", result.Notes)
	}
}

// TestPIPE168bRung6CodingRepliesAreSummariesAndSaySo checks the coding half
// against the real run, including the rounds whose replies were never
// captured at all.
func TestPIPE168bRung6CodingRepliesAreSummariesAndSaySo(t *testing.T) {
	transcript := openRung6Transcript(t)
	summarized, absent, judged := 0, 0, 0
	for _, turn := range transcript.Turns {
		if turn.Phase != PhaseCoding {
			continue
		}
		if turn.Verdict.Accepted() {
			t.Fatalf("%s was labelled accepted; no row supports that", turn.Ref)
		}
		if !turn.Prompt.Complete() || turn.Prompt.Kind != BodyProjection {
			t.Fatalf("%s prompt = %v, want a projection", turn.Ref, turn.Prompt.Kind)
		}
		switch turn.Reply.Kind {
		case BodySummary:
			summarized++
			if turn.Reply.SHA256 == "" {
				t.Fatalf("%s summary carries no content hash", turn.Ref)
			}
			if !strings.Contains(turn.Reply.Note, "PIPE-168c") {
				t.Fatalf("%s does not state the capture gap: %q", turn.Ref, turn.Reply.Note)
			}
		case BodyAbsent:
			absent++
		default:
			t.Fatalf("%s reply = %v; a full coding reply cannot exist yet",
				turn.Ref, turn.Reply.Kind)
		}
		if strings.HasPrefix(turn.Verdict.Label, LabelProducedWorkPrefix) {
			judged++
			if turn.Attempt == 0 {
				t.Fatalf("%s carries gate outcomes with no attempt", turn.Ref)
			}
		}
	}
	if summarized == 0 {
		t.Fatal("no coding round linked a reply summary")
	}
	if absent == 0 {
		t.Fatal("every coding round linked a reply; the run has more rounds than captures")
	}
	if judged == 0 {
		t.Fatal("no coding round was attributed to an attempt's gate outcomes")
	}
	if !containsSubstring(transcript.Notes, "never durably recorded") &&
		!containsSubstring(transcript.Notes, "cannot be recovered") {
		t.Fatalf("the transcript did not report its missing replies: %v", transcript.Notes)
	}
}

// TestPIPE168bRung6RendersEveryTurnWithoutTheReportWall checks the rendered
// form, which is the deliverable an operator actually reads.
func TestPIPE168bRung6RendersEveryTurnWithoutTheReportWall(t *testing.T) {
	transcript := openRung6Transcript(t)
	sections := Render(transcript, DefaultBodyLineLimit)
	if len(sections) != len(transcript.Turns)+1 {
		t.Fatalf("sections = %d, want one overview plus %d turns",
			len(sections), len(transcript.Turns))
	}
	var builder strings.Builder
	WriteSections(&builder, sections)
	rendered := builder.String()
	if !strings.Contains(rendered, "planning/interface r2") {
		t.Fatal("the rendered transcript omits the planning frontier")
	}
	if !strings.Contains(rendered, "verdict: rejected:semantic") {
		t.Fatal("the rendered transcript omits the rejection verdict")
	}
	// The 7.6MB run-report wall is the thing this replaces. The elided
	// transcript of the same run must be smaller by orders of magnitude, or
	// it has reproduced the problem it was opened against.
	const wallBytes = 7_600_000
	if len(rendered) >= wallBytes/4 {
		t.Fatalf("rendered transcript = %d bytes; the elided form is not compact", len(rendered))
	}

	full := Render(transcript, -1)
	var fullBuilder strings.Builder
	WriteSections(&fullBuilder, full)
	if fullBuilder.Len() <= builder.Len() {
		t.Fatalf("--full-bodies (%d) did not exceed the elided form (%d)",
			fullBuilder.Len(), builder.Len())
	}
}
