package coordinator

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/testselection"
)

// TestPIPE126_ChangedFilePackageScopeDerivesModuleQualifiedPackages covers
// the package-identity building block every narrowed stage shares: a file's
// package is the module path plus its slash-separated directory, deduplicated
// and sorted, and every ChangedFile carries that same identity as its key.
func TestPIPE126_ChangedFilePackageScopeDerivesModuleQualifiedPackages(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod":               "module codeflux.test/scope\n\ngo 1.26.0\n",
		"lib.go":               "package lib\n",
		"internal/widget/a.go": "package widget\n",
		"internal/widget/b.go": "package widget\n",
	})
	files := []string{"lib.go", "internal/widget/a.go", "internal/widget/b.go"}
	changed, packages, mapped := changedFilePackageScope(worktree, files)
	if !mapped {
		t.Fatal("expected the module path to resolve")
	}
	wantPackages := []string{"codeflux.test/scope", "codeflux.test/scope/internal/widget"}
	if len(packages) != len(wantPackages) || packages[0] != wantPackages[0] || packages[1] != wantPackages[1] {
		t.Fatalf("packages = %#v, want %#v", packages, wantPackages)
	}
	if len(changed) != 3 {
		t.Fatalf("changed = %#v, want 3 entries", changed)
	}
	byPath := map[string]string{}
	for _, file := range changed {
		byPath[file.Path] = file.Package
	}
	if byPath["lib.go"] != "codeflux.test/scope" {
		t.Errorf("lib.go package = %q, want the module root", byPath["lib.go"])
	}
	if byPath["internal/widget/a.go"] != "codeflux.test/scope/internal/widget" {
		t.Errorf("internal/widget/a.go package = %q", byPath["internal/widget/a.go"])
	}
	if byPath["internal/widget/b.go"] != byPath["internal/widget/a.go"] {
		t.Errorf("two files in the same directory resolved to different packages: %q vs %q",
			byPath["internal/widget/a.go"], byPath["internal/widget/b.go"])
	}
}

// TestPIPE126_ChangedFilePackageScopeFailsWithoutAModulePath proves the
// widen-on-uncertainty half of the safety property: a worktree whose module
// path cannot be read must never be silently narrowed to nothing.
func TestPIPE126_ChangedFilePackageScopeFailsWithoutAModulePath(t *testing.T) {
	worktree := t.TempDir()
	if _, _, mapped := changedFilePackageScope(worktree, []string{"lib.go"}); mapped {
		t.Fatal("a worktree with no go.mod resolved a package scope")
	}
}

// TestPIPE126_NarrowTestSelectionEmptyFilesSelectsNothing is the "a change
// touching nothing still selects the correct (possibly empty) set" case,
// answered at the layer every narrowed stage shares: no files means nothing
// to narrow to, reported honestly as ok=false rather than as an empty
// package list that a caller might mistake for "narrowed to nothing runnable".
func TestPIPE126_NarrowTestSelectionEmptyFilesSelectsNothing(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{"lib.go": "package lib\n"})
	packages, ok := narrowTestSelection(worktree, nil)
	if ok || len(packages) != 0 {
		t.Fatalf("narrowTestSelection(nil) = (%v, %v), want (nil, false)", packages, ok)
	}
}

// TestPIPE126_NarrowTestSelectionNarrowsToTheChangedPackages is the ordinary
// representative-change case: a real, non-empty file set resolves to exactly
// the packages those files live in.
func TestPIPE126_NarrowTestSelectionNarrowsToTheChangedPackages(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod":  "module codeflux.test/narrow\n\ngo 1.26.0\n",
		"calc.go": "package calc\n",
	})
	packages, ok := narrowTestSelection(worktree, []string{"calc.go"})
	if !ok {
		t.Fatal("expected narrowing to succeed")
	}
	if len(packages) != 1 || packages[0] != "codeflux.test/narrow" {
		t.Fatalf("packages = %#v, want [codeflux.test/narrow]", packages)
	}
}

// TestPIPE126_SelectionCoversEveryChangedFileSafetyProperty is PIPE-126's
// safety property, tested directly against the mechanical check every
// narrowed stage relies on: a testselection.Result that does not attribute
// every changed file to a selected check must be refused, and one that does
// must be accepted. This is the property that turns "narrow when possible"
// into "narrow only when provably safe" -- it is exercised here without a
// real go test subprocess so the refusal case can be engineered directly
// rather than hoped for.
func TestPIPE126_SelectionCoversEveryChangedFileSafetyProperty(t *testing.T) {
	changed := []testselection.ChangedFile{
		{Path: "a.go", Package: "pkg/a"},
		{Path: "b.go", Package: "pkg/b"},
	}
	t.Run("every changed file covered", func(t *testing.T) {
		result := testselection.Result{Checks: []testselection.SelectedCheck{
			{CoveredChangedFiles: []string{"a.go", "b.go"}},
		}}
		if !selectionCoversEveryChangedFile(changed, result) {
			t.Fatal("a selection covering every changed file was refused")
		}
	})
	t.Run("one changed file dropped", func(t *testing.T) {
		result := testselection.Result{Checks: []testselection.SelectedCheck{
			{CoveredChangedFiles: []string{"a.go"}},
		}}
		if selectionCoversEveryChangedFile(changed, result) {
			t.Fatal("a selection that dropped b.go was accepted instead of refused/widened")
		}
	})
	t.Run("no checks selected at all", func(t *testing.T) {
		if selectionCoversEveryChangedFile(changed, testselection.Result{}) {
			t.Fatal("an empty selection was accepted for a non-empty changed set")
		}
	})
	t.Run("no changed files never trusts an accidental match", func(t *testing.T) {
		if selectionCoversEveryChangedFile(nil, testselection.Result{}) {
			t.Fatal("an empty changed set was reported as covered")
		}
	})
}

// TestPIPE126_WholeSuiteSelectionAlwaysResolvesToTheGivenCommand is the
// mechanism repetition, non-functional, and mutation all share: routed
// through testselection.Select, but always -- regardless of what changed --
// resolving to the exact whole-suite command it was given, with the reason
// recorded as ReasonProtectedRepository so the record says this was a
// deliberate whole-suite decision rather than an oversight.
func TestPIPE126_WholeSuiteSelectionAlwaysResolvesToTheGivenCommand(t *testing.T) {
	given := []string{"test", "-count=1", "./..."}
	arguments, selection := wholeSuiteSelection(given)
	if len(arguments) != len(given) {
		t.Fatalf("arguments = %#v, want %#v", arguments, given)
	}
	for index := range given {
		if arguments[index] != given[index] {
			t.Fatalf("arguments = %#v, want %#v", arguments, given)
		}
	}
	if selection.PolicyVersion != testselection.PolicyVersion {
		t.Fatalf("policy version = %d, want %d", selection.PolicyVersion, testselection.PolicyVersion)
	}
	if len(selection.Checks) != 1 {
		t.Fatalf("checks = %#v, want exactly one", selection.Checks)
	}
	found := false
	for _, reason := range selection.Checks[0].Reasons {
		if reason == testselection.ReasonProtectedRepository {
			found = true
		}
	}
	if !found {
		t.Fatalf("reasons = %#v, want ReasonProtectedRepository present", selection.Checks[0].Reasons)
	}
}

// fakeVerificationRunner records every call it receives, standing in for
// directVerificationStageRunner so the two always-whole-suite stages can be
// tested without spending three or more real `go test ./...` invocations.
type fakeVerificationRunner struct {
	calls [][]string
}

func (fake *fakeVerificationRunner) run(
	_ context.Context, _ string, _ string, arguments []string, _ time.Duration,
) (string, bool, bool, error) {
	fake.calls = append(fake.calls, append([]string(nil), arguments...))
	return "", true, false, nil
}

// TestPIPE126_RepetitionAlwaysRunsTheWholeSuite proves repetition's "a stage
// whose claim requires the whole suite is proven to still run the whole
// suite" case: every one of its three runs must be handed "./..." exactly,
// regardless of what the worktree contains -- flake detection is a
// suite-wide property this ticket deliberately does not narrow (see
// stage_test_selection.go).
func TestPIPE126_RepetitionAlwaysRunsTheWholeSuite(t *testing.T) {
	fake := &fakeVerificationRunner{}
	outcome := checkRepetitionWithRunner(t.Context(), "unused-worktree", fake.run)
	if len(fake.calls) != 3 {
		t.Fatalf("runner was called %d times, want 3", len(fake.calls))
	}
	for index, call := range fake.calls {
		if len(call) == 0 || call[len(call)-1] != "./..." {
			t.Fatalf("call %d arguments = %#v, want the last argument to be ./...", index, call)
		}
	}
	if !outcome.Held {
		t.Fatalf("outcome = %+v, want held given a runner that always succeeds", outcome)
	}
	if outcome.Evidence["test_selection_policy_version"] != testselection.PolicyVersion {
		t.Errorf("evidence did not record the test selection decision: %#v", outcome.Evidence)
	}
}

// TestPIPE126_NonFunctionalAlwaysRunsTheWholeSuite is
// TestPIPE126_RepetitionAlwaysRunsTheWholeSuite's counterpart for the other
// always-whole-suite stage: duration is compared against a baseline
// calibrated on the whole suite, so narrowing would make the comparison
// meaningless rather than merely cheaper.
func TestPIPE126_NonFunctionalAlwaysRunsTheWholeSuite(t *testing.T) {
	fake := &fakeVerificationRunner{}
	outcome := checkNonFunctionalWithRunner(t.Context(), "unused-worktree", nonFunctionalScope{}, fake.run)
	if len(fake.calls) != 1 {
		t.Fatalf("runner was called %d times, want 1", len(fake.calls))
	}
	call := fake.calls[0]
	if len(call) == 0 || call[len(call)-1] != "./..." {
		t.Fatalf("call arguments = %#v, want the last argument to be ./...", call)
	}
	if outcome.Evidence["test_selection_policy_version"] != testselection.PolicyVersion {
		t.Errorf("evidence did not record the test selection decision: %#v", outcome.Evidence)
	}
}

// TestPIPE126_VerificationNarrowsAwayFromANameCollisionInAnUnrelatedPackage
// is verification's discriminating proof. Before PIPE-126, runNamedTests
// ran `-run '^(TestTestedLeaf)$' ./...`: package scope was the whole
// repository, so a same-named test anywhere else in the module ran too. A
// pre-existing, untouched "other" package that happens to declare its own
// (deliberately failing) TestTestedLeaf would fail this run's atom
// verification for a test it never wrote and a defect that is not its own.
// After PIPE-126, package scope is narrowed to exactly the packages
// containing this run's own produced files -- provably sufficient, because
// testsNamingInFiles only ever discovers a test name by parsing one of
// them -- so the unrelated package's collision is never invoked at all.
func TestPIPE126_VerificationNarrowsAwayFromANameCollisionInAnUnrelatedPackage(t *testing.T) {
	worktree := writeWorktree(t, nil)
	commitEverything := func(message string) {
		t.Helper()
		add := exec.CommandContext(t.Context(), "git", "add", ".")
		add.Dir = worktree
		if output, err := add.CombinedOutput(); err != nil {
			t.Fatalf("git add: %v\n%s", err, output)
		}
		commit := exec.CommandContext(t.Context(), "git",
			"-c", "user.name=Codeflux Test", "-c", "user.email=codeflux@example.invalid",
			"commit", "-m", message)
		commit.Dir = worktree
		if output, err := commit.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v\n%s", err, output)
		}
	}
	writeSourceFile(t, worktree, "other/other.go", "package other\n\nfunc Noop() {}\n")
	writeSourceFile(t, worktree, "other/other_test.go", "package other\n\n"+
		"import \"testing\"\n\n"+
		"func TestTestedLeaf(t *testing.T) {\n"+
		"\tt.Fatal(\"collision: an unrelated package's test must never run\")\n"+
		"}\n")
	commitEverything("pre-existing unrelated package")

	// This run's own, uncommitted work: a produced calc package whose test
	// happens to share a name with the pre-existing, deliberately failing
	// test above.
	writeSourceFile(t, worktree, "calc/calc.go", "package calc\n\n"+
		"func testedLeaf(value int) int { return value + 1 }\n")
	writeSourceFile(t, worktree, "calc/calc_test.go", "package calc\n\n"+
		"import \"testing\"\n\n"+
		"func TestTestedLeaf(t *testing.T) {\n"+
		"\tif testedLeaf(1) != 2 {\n\t\tt.Fatal(\"wrong result\")\n\t}\n"+
		"}\n")

	outcome := checkAtomVerification(t.Context(), worktree)
	if !outcome.Held || outcome.Skipped {
		t.Fatalf("atom verification = %#v, want held: the narrowed package "+
			"scope should never have reached the unrelated package's "+
			"collision", outcome)
	}
}

// TestPIPE126_CoverageIgnoresAnUnrelatedPreexistingFailureWhenNarrowed is
// coverage's discriminating proof, paired with the whole-module fallback so
// the contrast is direct rather than assumed. A pre-existing, broken package
// this run never touched must not block coverage measurement of what this
// run actually wrote once attribution narrows the invocation to the changed
// package alone -- exactly PIPE-115's own stated claim, "did a test
// exercise what this run wrote", not "does anything in this module have a
// gap". The unestablished-attribution fallback, by contrast, still needs the
// whole module and is shown still failing on the same broken package.
func TestPIPE126_CoverageIgnoresAnUnrelatedPreexistingFailureWhenNarrowed(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"broken/broken.go": "package broken\n\nfunc Noop() {}\n",
		"broken/broken_test.go": "package broken\n\n" +
			"import \"testing\"\n\n" +
			"func TestBroken(t *testing.T) {\n" +
			"\tt.Fatal(\"pre-existing broken test, not part of this run\")\n" +
			"}\n",
		"lib/lib.go": "package lib\n\nfunc Existing(value int) int { return value }\n",
		"lib/lib_test.go": "package lib\n\nimport \"testing\"\n\n" +
			"func TestExisting(t *testing.T) {\n" +
			"\tif Existing(1) != 1 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
	})
	writeAttributionFile(t, worktree, "lib/lib.go", "package lib\n\n"+
		"func Existing(value int) int { return value }\n\n"+
		"func New(value int) int { return value + 2 }\n", true)
	writeAttributionFile(t, worktree, "lib/lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestExisting(t *testing.T) {\n"+
			"\tif Existing(1) != 1 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n\n"+
			"func TestNew(t *testing.T) {\n"+
			"\tif New(1) != 3 {\n\t\tt.Fatal(\"no\")\n\t}\n}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	narrowed := checkFunctionCoverage(t.Context(), worktree, attribution)
	if !narrowed.Held {
		t.Fatalf("narrowed coverage = %+v, want held: the pre-existing broken "+
			"package this run never touched must not block measuring what it "+
			"actually wrote", narrowed)
	}

	// Contrast: the whole-module fallback genuinely needs the whole module
	// (PIPE-115's fail-toward-inclusion rule), so it must still fail on the
	// same pre-existing broken package.
	unscoped := checkFunctionCoverage(t.Context(), worktree, changeAttribution{})
	if unscoped.Held {
		t.Fatal("the whole-module fallback held despite a broken, unattributed " +
			"package, so it is not actually exercising the whole module any more")
	}
}

// writeSourceFile is a small local helper so the collision test above can build a
// two-commit history (a pre-existing package, then this run's own
// uncommitted edits) without duplicating newAttributionFixture's
// single-base-commit shape.
func writeSourceFile(t *testing.T, worktree, path, content string) {
	t.Helper()
	full := filepath.Join(worktree, filepath.FromSlash(path))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// TestPIPE126_MutationStillRunsTheWholeSuiteSoACrossPackageTestCatchesTheDefect
// is mutation's "requires the whole suite" proof, made observable rather
// than asserted: Double is this run's own new function, and the only test
// that exercises it lives in a *different*, pre-existing package that
// imports it. If mutation's suite invocation were narrowed to Double's own
// package -- which has no test of its own -- the mutant would survive.
// Because PIPE-126 deliberately keeps mutation's suite run at "./..." (see
// stage_test_selection.go), the cross-package test still runs and still
// catches it.
func TestPIPE126_MutationStillRunsTheWholeSuiteSoACrossPackageTestCatchesTheDefect(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
		"consumer/consumer_test.go": "package consumer\n\n" +
			"import (\n\t\"testing\"\n\n\tlib \"codeflux.test/attribution\"\n)\n\n" +
			"func TestConsumerUsesDouble(t *testing.T) {\n" +
			"\tif lib.Double(3) != 6 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go",
		"package lib\n\nfunc Existing() int {\n\treturn 0\n}\n\n"+
			"func Double(value int) int {\n\treturn value * 2\n}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	outcome := execution.checkMutations(t.Context(), worktree, attribution)
	if !outcome.Held {
		t.Fatalf("mutation of Double survived despite a cross-package test "+
			"that exercises it -- the whole-suite claim (PIPE-126) is not "+
			"actually holding: %+v", outcome)
	}
	caught, _ := outcome.Evidence["mutations_caught"].(int)
	if caught == 0 {
		t.Fatalf("mutations_caught = 0, want at least 1: %#v", outcome.Evidence)
	}
}
