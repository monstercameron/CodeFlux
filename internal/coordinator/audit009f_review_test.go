package coordinator

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/acceptance"
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

func TestAUDIT009f1_RealValidatedReviewHarnessOwnsEveryAuthority(t *testing.T) {
	fixture := newAUDIT009fFixture(t)
	if fixture.task.State != domain.TaskStateAwaitingReview ||
		fixture.report.TaskID != fixture.task.ID ||
		fixture.report.DiffIdentity == "" ||
		fixture.review.TaskID != fixture.task.ID ||
		fixture.review.ReportID != fixture.report.ID ||
		fixture.review.DiffIdentity != fixture.report.DiffIdentity ||
		fixture.candidate.TaskID != fixture.task.ID ||
		fixture.candidate.RunID != fixture.checkpoint.RunID ||
		fixture.episode.TaskID != fixture.task.ID ||
		fixture.episode.Status != domain.EpisodeStatusOpen ||
		fixture.mutations == nil {
		t.Fatalf("review harness = %#v", fixture)
	}
}

type audit009fFixture struct {
	engine     engineFixture
	task       storage.Task
	report     reportevidence.Report
	review     acceptance.Review
	candidate  storage.CompletionCandidate
	checkpoint checkpoint.PersistedCheckpoint
	episode    storage.Episode
	mutations  *ReviewMutationService
}

func newAUDIT009fFixture(t *testing.T) audit009fFixture {
	t.Helper()
	// PIPE-046a/PIPE-147f: this fixture's requirement is one surface, one
	// acceptance example, well under the byte bound, so it is exactly what
	// pipeline.ProfileTrivialSurface exists for -- without opting in, the
	// declared profile stays pipeline.ProfileDefault (planningFastPathRoutingEnabled
	// defaults off) and every molecule/contract/control-flow/atom-fuzz gate
	// applies even though this program has no such surface to examine, which
	// blocks completion on "hard gate unavailable" rather than any real defect.
	t.Setenv("CODEFLUX_PLANNING_FAST_PATH", "1")
	const requirement = "Create cmd/auditreview/main.go that reads a name from " +
		"its first command-line argument and prints a review line naming it.\n\n" +
		"<<<ACCEPTANCE\nargs: world\nexpected:\nreview: world\n>>>"
	const program = "package main\n\n" +
		"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"io\"\n\t\"os\"\n)\n\n" +
		"// parseArgument decodes the program's first command-line argument into\n" +
		"// the name the review line should carry.\n" +
		"//\n" +
		"//codeflux:atom\n" +
		"// Codeflux atom documentation (schema v1):\n" +
		"//   Purpose:\n" +
		"//     Turns the raw argument vector into the one value the rest of the\n" +
		"//     program needs, and says why when that is not possible.\n" +
		"//   Use when:\n" +
		"//     The caller has os.Args (or a fake argument vector in a test) and\n" +
		"//     wants the first argument decoded with the missing-argument case\n" +
		"//     named rather than panicking on an out-of-range index.\n" +
		"//   Do not use when:\n" +
		"//     The caller already has the name as a plain string; decoding an\n" +
		"//     already-decoded value would be redundant.\n" +
		"//   Semantics:\n" +
		"//     Returns args[0] when args is non-empty; otherwise returns an\n" +
		"//     error naming the missing argument.\n" +
		"//   Inputs:\n" +
		"//     - args: the program's arguments after the binary name, in order.\n" +
		"//   Outputs:\n" +
		"//     - string: the first argument's raw text, unmodified.\n" +
		"//     - error: nil when args is non-empty, otherwise a missing-argument\n" +
		"//       error.\n" +
		"//   Preconditions:\n" +
		"//     None: args may be empty; that case is handled, not assumed away.\n" +
		"//   Postconditions:\n" +
		"//     - On a nil error, the returned string equals args[0] exactly.\n" +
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
		"//     - parseArgument([]string{\"world\"}) returns (\"world\", nil).\n" +
		"//     - parseArgument(nil) returns (\"\", a missing-argument error).\n" +
		"//   Verification:\n" +
		"//     TestParseArgumentPresent and TestParseArgumentMissing directly\n" +
		"//     test both branches; FuzzParseArgument exercises arbitrary input.\n" +
		"//   Retrieval concepts:\n" +
		"//     decode command-line argument, missing argument error\n" +
		"func parseArgument(args []string) (string, error) {\n" +
		"\tif len(args) < 1 {\n" +
		"\t\treturn \"\", errors.New(\"missing required name argument\")\n" +
		"\t}\n\treturn args[0], nil\n}\n\n" +
		"// reviewLine formats the review line naming who it is for.\n" +
		"//\n" +
		"//codeflux:atom\n" +
		"// Codeflux atom documentation (schema v1):\n" +
		"//   Purpose:\n" +
		"//     Produces the exact text the program must print, given the decoded\n" +
		"//     name.\n" +
		"//   Use when:\n" +
		"//     A caller has already decoded the name and wants the formatted\n" +
		"//     line without writing it anywhere.\n" +
		"//   Do not use when:\n" +
		"//     The raw, undecoded argument vector is all that is available;\n" +
		"//     decode it with parseArgument first.\n" +
		"//   Semantics:\n" +
		"//     Returns \"review: \" concatenated with name, unmodified.\n" +
		"//   Inputs:\n" +
		"//     - name: the value to name in the review line; used verbatim.\n" +
		"//   Outputs:\n" +
		"//     - string: \"review: \" followed by name.\n" +
		"//   Preconditions:\n" +
		"//     None: any string value of name is accepted, including empty.\n" +
		"//   Postconditions:\n" +
		"//     - The result always begins with the literal \"review: \".\n" +
		"//   Effects:\n" +
		"//     None: pure atom.\n" +
		"//   Failure semantics:\n" +
		"//     None: string concatenation cannot fail.\n" +
		"//   Determinism:\n" +
		"//     Fully deterministic; depends only on name.\n" +
		"//   Idempotency and retry:\n" +
		"//     Idempotent; safe to call any number of times.\n" +
		"//   Reconciliation and compensation:\n" +
		"//     None: nothing here can become uncertain.\n" +
		"//   Security and privacy:\n" +
		"//     No trust boundary; name is echoed back verbatim, not interpreted.\n" +
		"//   Dependencies and bindings:\n" +
		"//     None: this atom depends on nothing beyond the language itself.\n" +
		"//   Complexity and limits:\n" +
		"//     Constant time and space beyond name's own length.\n" +
		"//   Examples:\n" +
		"//     - reviewLine(\"world\") returns \"review: world\". reviewLine(\"\")\n" +
		"//       returns \"review: \", the boundary case of an empty name.\n" +
		"//   Verification:\n" +
		"//     TestReviewLine asserts the formatted literal for a sample name.\n" +
		"//   Retrieval concepts:\n" +
		"//     format review line, name a review line\n" +
		"func reviewLine(name string) string {\n\treturn \"review: \" + name\n}\n\n" +
		"// writeReviewLine writes reviewLine's formatted text for name to w,\n" +
		"// terminated by a newline, and reports whether the write succeeded.\n" +
		"//\n" +
		"//codeflux:atom\n" +
		"// Codeflux atom documentation (schema v1):\n" +
		"//   Purpose:\n" +
		"//     Delivers the formatted review line to whatever writer the caller\n" +
		"//     supplies.\n" +
		"//   Use when:\n" +
		"//     The caller has an io.Writer and a decoded name, and wants the\n" +
		"//     review line written with the failure reported rather than\n" +
		"//     swallowed.\n" +
		"//   Do not use when:\n" +
		"//     The destination is not an io.Writer, or the caller wants the\n" +
		"//     formatted value back instead of a side effect; call reviewLine\n" +
		"//     directly then.\n" +
		"//   Semantics:\n" +
		"//     Writes reviewLine(name) plus one trailing newline to w in one\n" +
		"//     call.\n" +
		"//   Inputs:\n" +
		"//     - w: the destination writer; must accept the write.\n" +
		"//     - name: the value to name in the written review line.\n" +
		"//   Outputs:\n" +
		"//     - error: nil on a successful write, or w's own write error.\n" +
		"//   Preconditions:\n" +
		"//     - w is non-nil and ready to accept a write.\n" +
		"//   Postconditions:\n" +
		"//     - On a nil error, w observed exactly reviewLine(name) plus a\n" +
		"//       newline.\n" +
		"//   Effects:\n" +
		"//     - Writes to w, an externally supplied capability; one write, no\n" +
		"//       ordering constraint beyond the call itself.\n" +
		"//   Failure semantics:\n" +
		"//     - Returns w's write error unchanged; safe to retry, since the\n" +
		"//       write is a single idempotent line with no partial-write\n" +
		"//       handling needed at this size.\n" +
		"//   Determinism:\n" +
		"//     Deterministic given w and name; w's own behavior is outside this\n" +
		"//     atom.\n" +
		"//   Idempotency and retry:\n" +
		"//     Retryable: the same line is written again on retry.\n" +
		"//   Reconciliation and compensation:\n" +
		"//     None: a failed write leaves nothing to compensate.\n" +
		"//   Security and privacy:\n" +
		"//     Trusts w to be the caller's intended destination; name is echoed\n" +
		"//     back, not interpreted or logged elsewhere.\n" +
		"//   Dependencies and bindings:\n" +
		"//     Composes reviewLine to obtain the text it writes.\n" +
		"//   Complexity and limits:\n" +
		"//     Constant time and space beyond w's own write cost; one write\n" +
		"//     call, one line.\n" +
		"//   Examples:\n" +
		"//     - writeReviewLine(os.Stdout, \"world\") writes \"review: world\\n\"\n" +
		"//       and returns nil. writeReviewLine on a writer that always\n" +
		"//       errors returns that error instead of swallowing it.\n" +
		"//   Verification:\n" +
		"//     TestWriteReviewLineSucceeds and\n" +
		"//     TestWriteReviewLineReportsWriteFailure directly test both paths.\n" +
		"//   Retrieval concepts:\n" +
		"//     write review line, report write failure\n" +
		"func writeReviewLine(w io.Writer, name string) error {\n" +
		"\t_, err := fmt.Fprintln(w, reviewLine(name))\n" +
		"\treturn err\n}\n\n" +
		"// main decodes the program's first argument, prints the review line\n" +
		"// naming it, and reports any failure on os.Stderr with a non-zero\n" +
		"// exit.\n" +
		"func main() {\n" +
		"\tname, err := parseArgument(os.Args[1:])\n" +
		"\tif err == nil {\n\t\terr = writeReviewLine(os.Stdout, name)\n\t}\n" +
		"\tif err != nil {\n\t\tfmt.Fprintln(os.Stderr, err)\n\t\tos.Exit(1)\n\t}\n}\n"
	const programTest = "package main\n\n" +
		"import (\n\t\"bytes\"\n\t\"errors\"\n\t\"fmt\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
		"// TestParseArgumentPresent calls parseArgument with an argument present\n" +
		"// and confirms it decodes to that argument with no error.\n" +
		"func TestParseArgumentPresent(t *testing.T) {\n" +
		"\tgot, err := parseArgument([]string{\"world\"})\n" +
		"\tif err != nil || got != \"world\" {\n" +
		"\t\tt.Fatalf(\"parseArgument([world]) = %q, %v\", got, err)\n\t}\n}\n\n" +
		"// TestParseArgumentMissing calls parseArgument with no arguments and\n" +
		"// confirms the missing-argument branch reports an error rather than\n" +
		"// panicking or returning a zero value silently.\n" +
		"func TestParseArgumentMissing(t *testing.T) {\n" +
		"\tif _, err := parseArgument(nil); err == nil {\n" +
		"\t\tt.Fatal(\"parseArgument(nil) error = nil, want a missing-argument error\")\n\t}\n}\n\n" +
		"// FuzzParseArgument exercises parseArgument against arbitrary single\n" +
		"// arguments, confirming it never panics and always echoes a present\n" +
		"// argument back unchanged.\n" +
		"func FuzzParseArgument(f *testing.F) {\n" +
		"\tf.Add(\"world\")\n\tf.Add(\"\")\n" +
		"\tf.Fuzz(func(t *testing.T, arg string) {\n" +
		"\t\tgot, err := parseArgument([]string{arg})\n" +
		"\t\tif err != nil || got != arg {\n" +
		"\t\t\tt.Fatalf(\"parseArgument([%q]) = %q, %v\", arg, got, err)\n\t\t}\n\t})\n}\n\n" +
		"// TestReviewLine calls reviewLine and confirms it formats the exact\n" +
		"// literal this task was asked to print for a sample name.\n" +
		"func TestReviewLine(t *testing.T) {\n" +
		"\tif got := reviewLine(\"world\"); got != \"review: world\" {\n" +
		"\t\tt.Fatalf(\"reviewLine(world) = %q, want %q\", got, \"review: world\")\n\t}\n}\n\n" +
		"// TestWriteReviewLineSucceeds calls writeReviewLine with a working\n" +
		"// writer and confirms it writes the formatted review line and reports\n" +
		"// no error.\n" +
		"func TestWriteReviewLineSucceeds(t *testing.T) {\n" +
		"\tvar buf bytes.Buffer\n" +
		"\tif err := writeReviewLine(&buf, \"world\"); err != nil {\n" +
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
		"\tif err := writeReviewLine(failingWriter{}, \"world\"); err == nil {\n" +
		"\t\tt.Fatal(\"writeReviewLine() error = nil, want a write failure\")\n\t}\n}\n\n" +
		"// TestParseArgumentTable drives parseArgument over a set of argument\n" +
		"// vector shapes -- many distinct elements, a duplicate, an empty\n" +
		"// vector -- so the suite examines a set of cases rather than one\n" +
		"// example.\n" +
		"func TestParseArgumentTable(t *testing.T) {\n" +
		"\tcases := [][]string{{\"a\", \"b\", \"c\"}, {\"c\", \"a\"}, {\"world\"}}\n" +
		"\tfor _, args := range cases {\n" +
		"\t\tif got, err := parseArgument(args); err != nil || got != args[0] {\n" +
		"\t\t\tt.Fatalf(\"parseArgument(%q) = %q, %v\", args, got, err)\n" +
		"\t\t}\n" +
		"\t}\n" +
		"\tfor _, args := range [][]string{{}, nil} {\n" +
		"\t\tif _, err := parseArgument(args); err == nil {\n" +
		"\t\t\tt.Fatalf(\"parseArgument(%q) error = nil, want a missing-argument error\", args)\n" +
		"\t\t}\n" +
		"\t}\n" +
		"}\n\n" +
		"// TestReviewLineTable drives reviewLine over a set of name shapes,\n" +
		"// including whitespace-mixed text and very long input.\n" +
		"func TestReviewLineTable(t *testing.T) {\n" +
		"\tfor _, name := range []string{\"\", \"a  b\\tc\\nd\"} {\n" +
		"\t\tif got := reviewLine(name); got != \"review: \"+name {\n" +
		"\t\t\tt.Fatalf(\"reviewLine(%q) = %q\", name, got)\n\t\t}\n" +
		"\t}\n" +
		"\tlong := strings.Repeat(\"x\", 100000)\n" +
		"\tif got := reviewLine(long); got != \"review: \"+long {\n" +
		"\t\tt.Fatalf(\"reviewLine(long) = %d chars, want the same length\", len(got))\n\t}\n" +
		"}\n\n" +
		"// TestWriteReviewLineTable writes whitespace-mixed and very long lines\n" +
		"// through a working writer.\n" +
		"func TestWriteReviewLineTable(t *testing.T) {\n" +
		"\tfor _, line := range []string{\"review: a  b\\tc\\nd\"} {\n" +
		"\t\tvar buf bytes.Buffer\n" +
		"\t\tif err := writeReviewLine(&buf, line); err != nil {\n" +
		"\t\t\tt.Fatalf(\"writeReviewLine(%q) error = %v\", line, err)\n\t\t}\n" +
		"\t}\n" +
		"\tvar buf bytes.Buffer\n" +
		"\tlong := strings.Repeat(\"x\", 100000)\n" +
		"\tif err := writeReviewLine(&buf, long); err != nil {\n" +
		"\t\tt.Fatalf(\"writeReviewLine(long) error = %v\", err)\n\t}\n" +
		"}\n\n" +
		"// BenchmarkParseArgument measures parseArgument across its input-size\n" +
		"// range, evidencing its constant-time claim in the atom documentation.\n" +
		"func BenchmarkParseArgument(b *testing.B) {\n" +
		"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
		"\t\targs := []string{strings.Repeat(\"a\", size)}\n" +
		"\t\tb.Run(fmt.Sprintf(\"size=%d\", size), func(b *testing.B) {\n" +
		"\t\t\tb.ReportAllocs()\n" +
		"\t\t\tfor i := 0; i < b.N; i++ {\n" +
		"\t\t\t\t_, _ = parseArgument(args)\n" +
		"\t\t\t}\n\t\t})\n\t}\n}\n\n" +
		"// BenchmarkReviewLine measures reviewLine's time and allocation growth\n" +
		"// across its declared constant-time input range, evidencing the\n" +
		"// complexity claim in its atom documentation empirically.\n" +
		"func BenchmarkReviewLine(b *testing.B) {\n" +
		"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
		"\t\tname := strings.Repeat(\"a\", size)\n" +
		"\t\tb.Run(fmt.Sprintf(\"size=%d\", size), func(b *testing.B) {\n" +
		"\t\t\tb.ReportAllocs()\n" +
		"\t\t\tfor i := 0; i < b.N; i++ {\n" +
		"\t\t\t\t_ = reviewLine(name)\n" +
		"\t\t\t}\n\t\t})\n\t}\n}\n\n" +
		"// BenchmarkWriteReviewLine measures writeReviewLine's time and\n" +
		"// allocation growth across its declared constant-time input range,\n" +
		"// evidencing the complexity claim in its atom documentation empirically.\n" +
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
			writeFile("cmd/auditreview/main.go", program),
			writeFile("cmd/auditreview/main_test.go", programTest),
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
			AffectedPackages:         []string{"cmd/auditreview"},
			IdempotencyKey:           "audit-009f-requirement",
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
		"audit-009f-bind",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.lifecycle.StartPreparedTask(
		t.Context(), transport.StartTaskCommand{
			TaskID: created.TaskID, ExpectedRevision: readyRevision,
			PreflightRevision: preflight.Revision,
			IdempotencyKey:    "audit-009f-start",
		},
	); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(200 * time.Second)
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
		t.Fatal(err)
	}
	candidate, err := engine.repositories.GetLatestCompletionCandidateForTask(
		t.Context(), task.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := engine.repositories.LatestCheckpoint(
		t.Context(), task.ID, candidate.RunID,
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
	return audit009fFixture{
		engine: engine, task: task, report: report, review: review,
		candidate: candidate, checkpoint: persisted, episode: episode,
		mutations: mutations,
	}
}
