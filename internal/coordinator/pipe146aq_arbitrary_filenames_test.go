package coordinator

import (
	"os"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-146aq: the fixed main.go/main_test.go execution scaffold is being
// replaced by a model-authored, host-validated execution-unit DAG
// (internal/coordinator/adaptive_planning_execution.go's executionPhaseAnswer
// and applyModelExecutionPhase). That file, and the deterministic two-file
// fallback it replaces (deriveDeterministicExecutionPhase in
// adaptive_planning.go), are hard-excluded here -- another session owns them.
//
// What these tests prove instead is that every host-side consumer of a
// produced program downstream of the planner -- the pieces this ticket's
// fixture requirement actually reaches, and the pieces still reachable here
// -- already judges a produced program by what the Go toolchain reports
// (package name, test name), never by an assumption that the production file
// is named main.go or the test file main_test.go. A DAG-authored program
// naming its own files can only be graded correctly end to end if that is
// true, so this is the host-side half of the ticket's verification: prove a
// produced program using deliberately different filenames still builds,
// runs, and tests correctly through checkAcceptance, producedCommands, and
// runNamedTestExamples.

// TestPIPE146aq_ProducedCommandsFindsNonMainDotGoEntrypoint proves
// producedCommands names a command whose production source is not main.go.
// It asks the Go toolchain which directory holds a "package main", which by
// construction cannot depend on any particular filename -- so this
// discriminates against a producedCommands that quietly required main.go by
// name rather than one that read the package clause.
func TestPIPE146aq_ProducedCommandsFindsNonMainDotGoEntrypoint(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/greet/entrypoint.go": "package main\n\nimport \"fmt\"\n\n" +
			"func main() {\n\tfmt.Println(\"hi\")\n}\n",
		"internal/greeting/say.go": "package greeting\n\n" +
			"func Greet() string { return \"hi\" }\n",
	})
	execution := &AgentExecution{}
	commands, err := execution.producedCommands(t.Context(), worktree, "")
	if err != nil {
		t.Fatalf("producedCommands: %v", err)
	}
	if len(commands) != 1 || commands[0] != "./cmd/greet" {
		t.Fatalf("commands = %#v, want exactly [\"./cmd/greet\"] found from its "+
			"package clause, not its filename", commands)
	}
}

// TestPIPE146aq_CheckAcceptanceBuildsAndRunsNonMainDotGoProgram is the
// end-to-end claim for a single-module program: an acceptance example must
// build and run a program whose production file is named entrypoint.go, not
// main.go. Before a model-authored DAG can safely replace the fixed
// main.go/main_test.go scaffold, this is what the host side has to already
// tolerate -- otherwise a DAG-authored program that (correctly) does not
// call its file main.go would fail acceptance for a reason that has nothing
// to do with its own correctness.
func TestPIPE146aq_CheckAcceptanceBuildsAndRunsNonMainDotGoProgram(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/greet/entrypoint.go": "package main\n\nimport \"fmt\"\n\n" +
			"func main() {\n\tfmt.Println(\"hi\")\n}\n",
	})
	requirement := "Create cmd/greet/entrypoint.go that prints a greeting.\n\n" +
		"<<<ACCEPTANCE\nexpected:\nhi\n>>>"
	examples := parseAcceptanceExamples(requirement)
	if len(examples) != 1 {
		t.Fatalf("%d example(s) parsed, want 1", len(examples))
	}

	execution := &AgentExecution{settings: pipeline.DefaultSettings()}
	outcome, failures := execution.checkAcceptance(
		t.Context(), worktree, requirement, examples)
	if len(failures) != 0 {
		t.Errorf("failures = %v, want none", failures)
	}
	if !outcome.Held {
		t.Fatalf("acceptance did not hold for a working program whose "+
			"production source is not named main.go: %s", outcome.Detail)
	}
}

// TestPIPE146aq_NamedTestExampleRunsFromNonMainTestDotGoFilename proves the
// other half of the fixed scaffold: a named-test acceptance example must run
// and pass a test that lives in a file other than main_test.go.
// runNamedTestExamples dispatches "go test -run ^Name$", which by
// construction is filename-blind -- this test discriminates a
// runNamedTestExamples that somehow assumed main_test.go from one that does
// not, by putting the named test nowhere near that filename.
func TestPIPE146aq_NamedTestExampleRunsFromNonMainTestDotGoFilename(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"internal/greeting/say.go": "package greeting\n\n" +
			"func Greet() string { return \"hi\" }\n",
		"internal/greeting/say_verify_test.go": "package greeting\n\n" +
			"import \"testing\"\n\n" +
			"func TestGreetSaysHi(t *testing.T) {\n" +
			"\tif Greet() != \"hi\" {\n\t\tt.Fatal(\"wrong greeting\")\n\t}\n}\n",
	})
	requirement := "Implement greeting.Greet.\n\n" +
		"<<<ACCEPTANCE\ntest: TestGreetSaysHi\npackage: ./internal/greeting\n>>>"
	examples := parseNamedTestExamples(requirement)
	if len(examples) != 1 || examples[0].Name != "TestGreetSaysHi" {
		t.Fatalf("parsed %#v, want one TestGreetSaysHi example", examples)
	}

	execution := &AgentExecution{}
	passed, failures := execution.runNamedTestExamples(t.Context(), worktree, examples)
	if len(failures) != 0 {
		t.Fatalf("failures = %v, want none", failures)
	}
	if len(passed) != 1 {
		t.Fatalf("passed = %v, want exactly one passing named test", passed)
	}
}

// TestPIPE146aq_NestedModuleAndNonMainFilenamesTogether combines both axes
// this ticket names: a module that is not at the worktree root (PIPE-123,
// resolved through internal/discovery.FindModuleDir via the now-consolidated
// moduleRootIn) and a produced program whose files are named neither main.go
// nor main_test.go. A model-authored DAG is free to place a multi-package
// program's entrypoint anywhere in a nested module and name its files
// anything; this proves the host-side build/run/test path already tolerates
// exactly that combination rather than assuming the fixed single-file
// module-root scaffold this ticket exists to remove.
func TestPIPE146aq_NestedModuleAndNonMainFilenamesTogether(t *testing.T) {
	worktree := writeNestedModuleWorktree(t, map[string]string{
		"backend/go.mod": "module codeflux.test/backend\n\ngo 1.26.0\n",
		"backend/cmd/serve/app.go": "package main\n\nimport \"fmt\"\n\n" +
			"func main() {\n\tfmt.Println(\"serving\")\n}\n",
	})

	// The module root has to resolve through internal/discovery.FindModuleDir
	// (via moduleRootIn), not from an assumption that go.mod sits at the
	// worktree root.
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		t.Fatalf("moduleRootIn: %v", err)
	}
	want := filepath.Join(worktree, "backend")
	if moduleRoot != want {
		t.Fatalf("moduleRootIn = %q, want %q", moduleRoot, want)
	}
	if _, err := os.Stat(filepath.Join(moduleRoot, "go.mod")); err != nil {
		t.Fatalf("resolved module root has no go.mod: %v", err)
	}

	requirement := "Create backend/cmd/serve/app.go that announces it is serving.\n\n" +
		"<<<ACCEPTANCE\nexpected:\nserving\n>>>"
	examples := parseAcceptanceExamples(requirement)
	if len(examples) != 1 {
		t.Fatalf("%d example(s) parsed, want 1", len(examples))
	}

	execution := &AgentExecution{settings: pipeline.DefaultSettings()}
	outcome, failures := execution.checkAcceptance(
		t.Context(), worktree, requirement, examples)
	if len(failures) != 0 {
		t.Errorf("failures = %v, want none", failures)
	}
	if !outcome.Held {
		t.Fatalf("acceptance did not hold for a nested-module program named "+
			"outside the fixed main.go scaffold: %s", outcome.Detail)
	}
}

// TestPIPE146aq_ModuleRootInSkipsVendorUnlikeTheOldHandRolledWalk is direct
// discrimination for the consolidation half of this ticket: moduleRootIn
// used to be its own unbounded breadth-first walk that only excluded
// directories starting with ".", so it would happily descend into vendor/
// and report a vendored tool's go.mod as this repository's module root.
// internal/discovery.FindModuleDir's named skip list (vendor, node_modules,
// ...) refuses that. A worktree with no go.mod anywhere except inside
// vendor/ must fail honestly here -- exactly the case the old
// implementation would have gotten wrong by picking the vendored module.
func TestPIPE146aq_ModuleRootInSkipsVendorUnlikeTheOldHandRolledWalk(t *testing.T) {
	worktree := writeNestedModuleWorktree(t, map[string]string{
		"vendor/some.dep/go.mod": "module some.dep\n\ngo 1.26.0\n",
		"README.md":              "no first-party module here\n",
	})
	if _, err := moduleRootIn(worktree); err == nil {
		t.Fatal("moduleRootIn resolved a go.mod inside vendor/, which the " +
			"consolidated implementation must skip")
	}
}
