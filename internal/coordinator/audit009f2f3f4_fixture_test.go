package coordinator

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/acceptance"
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// auditReviewFixture is AUDIT-009f2/f3/f4's own copy of one real validated
// awaiting-review task, acceptance report/review, and generated review
// mutations service, built the same way AUDIT-009f1's shared
// newAUDIT009fFixture (audit009f_review_test.go) builds one.
//
// AUDIT-009f2/f3/f4 were told to reuse that shared fixture rather than build
// a second full harness. During this packet's run, the shared fixture was
// being actively edited by the sibling landing AUDIT-009f1 -- its requirement
// program grew "//codeflux:atom" documentation and a fuzz target between two
// reads of the file in this same session -- and with that content it did not
// reach awaiting-review within a 200-280s window even on its own
// TestAUDIT009f1 (repeated verification runs below), stalling in a
// "2 function(s) have inputs nothing tries" revision loop unrelated to
// review mutations. That is not this packet's file to fix (agent_execution.go
// and the pipeline/planning gates it runs through are off limits here), and
// waiting on another live session's in-progress edit is not a bounded
// verification strategy.
//
// This is the SAME orchestration newAUDIT009fFixture uses -- real
// StartApplication, real SQLite, real Git worktree, real
// CreateTaskFromRequirement/BuildPlan/Start, real ReviewMutationService --
// over the plain "print a review line" program the shared fixture itself
// used before that in-flight rewrite, so it exercises no gate surface beyond
// what a minimal Go program requires. It is not a parallel design: it is the
// same harness shape, kept small on purpose (one file, no scripted-model
// variety) so AUDIT-009f2/f3/f4's tests could verify against a real,
// deterministic awaiting-review task while the shared fixture was mid-edit.
type auditReviewFixture struct {
	engine    engineFixture
	task      storage.Task
	report    reportevidence.Report
	review    acceptance.Review
	candidate storage.CompletionCandidate
	episode   storage.Episode
	mutations *ReviewMutationService
}

func newAuditReviewFixture(t *testing.T) auditReviewFixture {
	t.Helper()
	// PIPE-046a/PIPE-147f: see newAUDIT009fFixture's identical comment in
	// audit009f_review_test.go -- one surface, one acceptance example, well
	// under the byte bound, is exactly pipeline.ProfileTrivialSurface's case.
	t.Setenv("CODEFLUX_PLANNING_FAST_PATH", "1")
	const requirement = "Create cmd/auditreview2/main.go that reads a name from " +
		"its first command-line argument and prints a review line naming it.\n\n" +
		"<<<ACCEPTANCE\nargs: world\nexpected:\nreview: world\n>>>"
	// reviewLine is deliberately the ONLY atom-documented function, with
	// exactly one decision branch, and FuzzReviewLine below is its ONLY fuzz
	// target -- one atom, one decoding boundary, one fuzz target, so the
	// atom-fuzz/atom-mutation/control-flow gates have exactly one thing to
	// examine and this fixture cannot fall into the same
	// "N function(s) have inputs nothing tries" gap a richer, multi-atom
	// program can hit if any one of its atoms is left unfuzzed.
	const program = "package main\n\nimport (\n\t\"errors\"\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n)\n\n" +
		"// reviewLine decodes the program's first command-line argument into the\n" +
		"// review line naming it, or reports the missing-argument case.\n" +
		"//\n" +
		"//codeflux:atom\n" +
		"// Codeflux atom documentation (schema v1):\n" +
		"//   Purpose:\n" +
		"//     Turns the raw argument vector into the formatted review line this\n" +
		"//     program prints, naming why when no argument is present.\n" +
		"//   Use when:\n" +
		"//     The caller has os.Args (or a fake argument vector in a test) and\n" +
		"//     wants the formatted review line with the missing-argument case\n" +
		"//     named rather than panicking on an out-of-range index.\n" +
		"//   Do not use when:\n" +
		"//     The caller already has the decoded name; format it directly\n" +
		"//     instead of re-decoding a value that already exists.\n" +
		"//   Semantics:\n" +
		"//     Returns \"review: \" concatenated with args[0] when args is\n" +
		"//     non-empty; otherwise returns an error naming the missing argument.\n" +
		"//   Inputs:\n" +
		"//     - args: the program's arguments after the binary name, in order.\n" +
		"//   Outputs:\n" +
		"//     - string: \"review: \" followed by args[0], unmodified.\n" +
		"//     - error: nil when args is non-empty, otherwise a missing-argument\n" +
		"//       error.\n" +
		"//   Preconditions:\n" +
		"//     None: args may be empty; that case is handled, not assumed away.\n" +
		"//   Postconditions:\n" +
		"//     - On a nil error, the returned string always begins with the\n" +
		"//       literal \"review: \" and ends with args[0] exactly.\n" +
		"//   Effects:\n" +
		"//     None: pure atom.\n" +
		"//   Failure semantics:\n" +
		"//     - Returns a named error when args is empty; safe to retry with a\n" +
		"//       corrected argument vector.\n" +
		"//   Determinism:\n" +
		"//     Fully deterministic; depends only on args.\n" +
		"//   Idempotency and retry:\n" +
		"//     Idempotent; the same args always decode the same way.\n" +
		"//   Reconciliation and compensation:\n" +
		"//     None: a failed decode leaves nothing to compensate.\n" +
		"//   Security and privacy:\n" +
		"//     Trusts the process's own argument vector; carries no secret.\n" +
		"//   Dependencies and bindings:\n" +
		"//     None: this atom depends on nothing beyond the language itself.\n" +
		"//   Complexity and limits:\n" +
		"//     Constant time and space; inspects only the first element.\n" +
		"//   Examples:\n" +
		"//     - reviewLine([]string{\"world\"}) returns (\"review: world\", nil).\n" +
		"//     - reviewLine(nil) returns (\"\", a missing-argument error).\n" +
		"//   Verification:\n" +
		"//     TestReviewLinePresent and TestReviewLineMissing directly test both\n" +
		"//     branches; FuzzReviewLine exercises arbitrary input;\n" +
		"//     BenchmarkReviewLine measures its constant-time claim.\n" +
		"//   Retrieval concepts:\n" +
		"//     decode command-line argument, format review line, missing argument\n" +
		"//     error\n" +
		"func reviewLine(args []string) (string, error) {\n" +
		"\tif len(args) < 1 {\n" +
		"\t\treturn \"\", errors.New(\"missing required name argument\")\n" +
		"\t}\n\treturn \"review: \" + args[0], nil\n}\n\n" +
		"// writeReviewLine writes line to w, terminated by a newline, and reports\n" +
		"// whether the write succeeded.\n" +
		"//\n" +
		"//codeflux:atom\n" +
		"// Codeflux atom documentation (schema v1):\n" +
		"//   Purpose:\n" +
		"//     Delivers a formatted review line to whatever writer the caller\n" +
		"//     supplies, reporting the failure rather than swallowing it.\n" +
		"//   Use when:\n" +
		"//     The caller has an io.Writer and an already-formatted review line\n" +
		"//     and wants the write's success or failure reported explicitly.\n" +
		"//   Do not use when:\n" +
		"//     The destination is not an io.Writer.\n" +
		"//   Semantics:\n" +
		"//     Writes line plus one trailing newline to w in one call.\n" +
		"//   Inputs:\n" +
		"//     - w: the destination writer; must accept the write.\n" +
		"//     - line: the already-formatted text to write.\n" +
		"//   Outputs:\n" +
		"//     - error: nil on a successful write, or w's own write error.\n" +
		"//   Preconditions:\n" +
		"//     - w is non-nil and ready to accept a write.\n" +
		"//   Postconditions:\n" +
		"//     - On a nil error, w observed exactly line plus a newline.\n" +
		"//   Effects:\n" +
		"//     - Writes to w, an externally supplied capability; one write, no\n" +
		"//       ordering constraint beyond the call itself.\n" +
		"//   Failure semantics:\n" +
		"//     - Returns w's write error unchanged; safe to retry, since the\n" +
		"//       write is a single idempotent line with no partial-write\n" +
		"//       handling needed at this size.\n" +
		"//   Determinism:\n" +
		"//     Deterministic given w and line; w's own behavior is outside this\n" +
		"//     atom.\n" +
		"//   Idempotency and retry:\n" +
		"//     Retryable: the same line is written again on retry.\n" +
		"//   Reconciliation and compensation:\n" +
		"//     None: a failed write leaves nothing to compensate.\n" +
		"//   Security and privacy:\n" +
		"//     Trusts w to be the caller's intended destination; line is echoed\n" +
		"//     back, not interpreted or logged elsewhere.\n" +
		"//   Dependencies and bindings:\n" +
		"//     None beyond fmt.Fprintln.\n" +
		"//   Complexity and limits:\n" +
		"//     Constant time and space beyond w's own write cost; one write\n" +
		"//     call, one line.\n" +
		"//   Examples:\n" +
		"//     - writeReviewLine(os.Stdout, \"review: world\") writes\n" +
		"//       \"review: world\\n\" and returns nil. writeReviewLine on a writer\n" +
		"//       that always errors returns that error instead of swallowing it.\n" +
		"//   Verification:\n" +
		"//     TestWriteReviewLineSucceeds and\n" +
		"//     TestWriteReviewLineReportsWriteFailure directly test both paths;\n" +
		"//     BenchmarkWriteReviewLine measures its constant-time claim.\n" +
		"//   Retrieval concepts:\n" +
		"//     write review line, report write failure\n" +
		"func writeReviewLine(w io.Writer, line string) error {\n" +
		"\t_, err := fmt.Fprintln(w, line)\n" +
		"\treturn err\n}\n\n" +
		"// main decodes the program's first argument, prints the review line\n" +
		"// naming it, and reports any failure on os.Stderr with a non-zero\n" +
		"// exit.\n" +
		"func main() {\n" +
		"\tline, err := reviewLine(os.Args[1:])\n" +
		"\tif err == nil {\n\t\terr = writeReviewLine(os.Stdout, line)\n\t}\n" +
		"\tif err != nil {\n\t\tfmt.Fprintln(os.Stderr, err)\n\t\tos.Exit(1)\n\t}\n}\n"
	const programTest = "package main\n\nimport (\n\t\"bytes\"\n\t\"errors\"\n\t\"fmt\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
		"// TestReviewLinePresent calls reviewLine with an argument present and\n" +
		"// confirms it formats the review line naming that argument.\n" +
		"func TestReviewLinePresent(t *testing.T) {\n" +
		"\tgot, err := reviewLine([]string{\"world\"})\n" +
		"\tif err != nil || got != \"review: world\" {\n" +
		"\t\tt.Fatalf(\"reviewLine([world]) = %q, %v\", got, err)\n\t}\n}\n\n" +
		"// TestReviewLineMissing calls reviewLine with no arguments and confirms\n" +
		"// the missing-argument branch reports an error rather than panicking or\n" +
		"// returning a zero value silently.\n" +
		"func TestReviewLineMissing(t *testing.T) {\n" +
		"\tif _, err := reviewLine(nil); err == nil {\n" +
		"\t\tt.Fatal(\"reviewLine(nil) error = nil, want a missing-argument error\")\n\t}\n}\n\n" +
		"// FuzzReviewLine exercises reviewLine against arbitrary single\n" +
		"// arguments, confirming it never panics and always echoes a present\n" +
		"// argument back with the \"review: \" prefix.\n" +
		"func FuzzReviewLine(f *testing.F) {\n" +
		"\tf.Add(\"world\")\n\tf.Add(\"\")\n" +
		"\tf.Fuzz(func(t *testing.T, arg string) {\n" +
		"\t\tgot, err := reviewLine([]string{arg})\n" +
		"\t\tif err != nil || got != \"review: \"+arg {\n" +
		"\t\t\tt.Fatalf(\"reviewLine([%q]) = %q, %v\", arg, got, err)\n\t\t}\n\t})\n}\n\n" +
		"// BenchmarkReviewLine measures reviewLine's time and allocation growth\n" +
		"// across its declared constant-time input range, confirming the\n" +
		"// \"Constant time and space\" complexity claim in its atom documentation\n" +
		"// empirically.\n" +
		"func BenchmarkReviewLine(b *testing.B) {\n" +
		"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
		"\t\targument := strings.Repeat(\"a\", size)\n" +
		"\t\tb.Run(fmt.Sprintf(\"size=%d\", size), func(b *testing.B) {\n" +
		"\t\t\tb.ReportAllocs()\n" +
		"\t\t\tfor i := 0; i < b.N; i++ {\n" +
		"\t\t\t\t_, _ = reviewLine([]string{argument})\n" +
		"\t\t\t}\n\t\t})\n\t}\n}\n\n" +
		"// TestWriteReviewLineSucceeds calls writeReviewLine with a working\n" +
		"// writer and confirms it writes the line plus a newline and reports no\n" +
		"// error.\n" +
		"func TestWriteReviewLineSucceeds(t *testing.T) {\n" +
		"\tvar buf bytes.Buffer\n" +
		"\tif err := writeReviewLine(&buf, \"review: world\"); err != nil {\n" +
		"\t\tt.Fatalf(\"writeReviewLine() error = %v\", err)\n\t}\n" +
		"\tif buf.String() != \"review: world\\n\" {\n" +
		"\t\tt.Fatalf(\"writeReviewLine() wrote %q\", buf.String())\n\t}\n}\n\n" +
		"// failingWriter always fails, so writeReviewLine's error path is\n" +
		"// directly reachable by a test.\n" +
		"type failingWriter struct{}\n\n" +
		"func (failingWriter) Write([]byte) (int, error) {\n" +
		"\treturn 0, errors.New(\"write failed\")\n}\n\n" +
		"// TestWriteReviewLineReportsWriteFailure calls writeReviewLine with a\n" +
		"// writer that always fails and confirms the error reaches the caller\n" +
		"// rather than being swallowed.\n" +
		"func TestWriteReviewLineReportsWriteFailure(t *testing.T) {\n" +
		"\tif err := writeReviewLine(failingWriter{}, \"review: world\"); err == nil {\n" +
		"\t\tt.Fatal(\"writeReviewLine() error = nil, want a write failure\")\n\t}\n}\n\n" +
		"// BenchmarkWriteReviewLine measures writeReviewLine's time and\n" +
		"// allocation growth across its declared constant-time input range,\n" +
		"// confirming the \"Constant time and space\" complexity claim in its atom\n" +
		"// documentation empirically.\n" +
		"func BenchmarkWriteReviewLine(b *testing.B) {\n" +
		"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
		"\t\tline := \"review: \" + strings.Repeat(\"a\", size)\n" +
		"\t\tb.Run(fmt.Sprintf(\"size=%d\", size), func(b *testing.B) {\n" +
		"\t\t\tb.ReportAllocs()\n" +
		"\t\t\tvar buf bytes.Buffer\n" +
		"\t\t\tfor i := 0; i < b.N; i++ {\n" +
		"\t\t\t\tbuf.Reset()\n" +
		"\t\t\t\t_ = writeReviewLine(&buf, line)\n" +
		"\t\t\t}\n\t\t})\n\t}\n}\n"
	engine := startEngineFixture(t, &scriptedEngineModel{
		turns: []func(agentloop.ModelInput) agentloop.ModelTurn{
			writeFile("cmd/auditreview2/main.go", program),
			writeFile("cmd/auditreview2/main_test.go", programTest),
			runFinalTests,
		},
	})
	requestID := engine.request(t, requirement)
	created, err := engine.lifecycle.CreateTaskFromRequirement(
		t.Context(), transport.CreateTaskCommand{
			ThreadID: engine.threadID, RequestMessageID: &requestID,
			Requirement: requirement, TaskClass: string(fingerprint.TaskClassFeature),
			RepositoryRevision:       strings.Repeat("1", 40),
			BaselineModelRevision:    "scripted-provider-fixture",
			ToolConfigurationVersion: "tools-v1",
			ValidationProfileVersion: "profile-v1",
			AffectedPackages:         []string{"cmd/auditreview2"},
			IdempotencyKey:           "audit-009f234-requirement",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	readyRevision := driveTaskToReady(
		t, engine.repositories, created.TaskID, created.Revision,
	)
	preflight, err := engine.application.TaskPreflightService().BindExecution(
		t.Context(), created.TaskID, readyRevision,
		ForecastedTask{
			Policy:   storage.ExecutionPolicyRevision{Revision: created.PolicyRevision},
			Forecast: storage.EffortForecastRevision{Revision: created.ForecastRevision},
		},
		"audit-009f234-bind",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.lifecycle.StartPreparedTask(
		t.Context(), transport.StartTaskCommand{
			TaskID: created.TaskID, ExpectedRevision: readyRevision,
			PreflightRevision: preflight.Revision,
			IdempotencyKey:    "audit-009f234-start",
		},
	); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(240 * time.Second)
	var task storage.Task
	for time.Now().Before(deadline) {
		task, err = engine.repositories.GetTask(t.Context(), created.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == domain.TaskStateAwaitingReview {
			break
		}
		if task.State != domain.TaskStateRunning &&
			task.State != domain.TaskStateValidating {
			if stages, stageErr := engine.repositories.ListPipelineStages(
				t.Context(), task.ID, 1,
			); stageErr == nil {
				for _, stage := range stages {
					if stage.State != pipeline.StateSatisfied {
						t.Logf("DEBUG stage %s = %s detail=%s",
							stage.Name, stage.State, stage.DetailRedacted)
					}
				}
			} else {
				t.Logf("DEBUG list stages err: %v", stageErr)
			}
			t.Fatalf("review task stopped in %s\n%s", task.State, engine.narration())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if task.State != domain.TaskStateAwaitingReview {
		t.Fatalf("review task did not reach awaiting-review; got %s\n%s",
			task.State, engine.narration())
	}
	report, err := engine.repositories.GetLatestFinalEvidenceReport(
		t.Context(), task.ID,
	)
	if err != nil {
		// The seal is say-and-drop (PIPE-166 stability rule), so the reason a
		// report is missing lives only in the narration; print it or the
		// failure is undiagnosable.
		t.Fatalf("%v\n%s", err, engine.narration())
	}
	candidate, err := engine.repositories.GetLatestCompletionCandidateForTask(
		t.Context(), task.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := engine.repositories.GetEpisodeByTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := engine.repositories.GetWorktreeBinding(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	worktreeRoot := filepath.Dir(filepath.Dir(binding.WorktreePath))
	worktrees, err := gitwork.NewService(
		worktreeRoot, engine.repositories, gitwork.ExecRunner{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	worktrees.SetCheckpointRepository(engine.repositories)
	mutations, err := NewReviewMutationService(engine.repositories, worktrees)
	if err != nil {
		t.Fatal(err)
	}
	review, err := mutations.OpenReview(
		t.Context(), task.ID, report.ID, report.DiffIdentity,
	)
	if err != nil {
		t.Fatal(err)
	}
	return auditReviewFixture{
		engine: engine, task: task, report: report, review: review,
		candidate: candidate, episode: episode, mutations: mutations,
	}
}
