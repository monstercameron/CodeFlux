package coordinator

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"
)

// TestPIPE060_OneInstrumentedRunAnswersAllThreeStagesTheSameAsFourSeparateRuns
// is the ticket's headline equivalence claim: atom-verification,
// molecule-verification and path-coverage, computed from ONE shared
// instrumented run, must report the same verdict (and the same underlying
// counts) as the three original functions each running their own separate
// `go test` pass. The runner call count proves the sharing actually
// happened -- three logically distinct stage requests for the identical
// tree must still perform exactly one build, one instrumented test run, and
// one coverage-report format pass, never three of each.
func TestPIPE060_OneInstrumentedRunAnswersAllThreeStagesTheSameAsFourSeparateRuns(t *testing.T) {
	worktree, base := newAttributionFixture(t, nil)
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Double(value int) int {\n\treturn value * 2\n}\n\n"+
		"func Increment(value int) int {\n\treturn value + 1\n}\n\n"+
		"func DoubleThenIncrement(value int) int {\n\treturn Increment(Double(value))\n}\n", false)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestDouble(t *testing.T) {\n\tif Double(3) != 6 {\n\t\tt.Fatal(\"want 6\")\n\t}\n}\n\n"+
			"func TestIncrement(t *testing.T) {\n\tif Increment(3) != 4 {\n\t\tt.Fatal(\"want 4\")\n\t}\n}\n\n"+
			"func TestDoubleThenIncrement(t *testing.T) {\n\tif DoubleThenIncrement(3) != 7 {\n\t\tt.Fatal(\"want 7\")\n\t}\n}\n", false)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	oldAtoms := checkAtomVerification(t.Context(), worktree)
	oldMolecules := checkMoleculeVerification(t.Context(), worktree)
	oldCoverage := checkFunctionCoverage(t.Context(), worktree, attribution)

	globalInstrumentedRunRegistry.reset()
	var runnerCalls int32
	countingRunner := func(
		ctx context.Context, dir, stage string, arguments []string, timeout time.Duration,
	) (string, bool, bool, error) {
		atomic.AddInt32(&runnerCalls, 1)
		return directVerificationStageRunner(ctx, dir, stage, arguments, timeout)
	}
	run1 := instrumentedSuiteShared(t.Context(), worktree, attribution, countingRunner)
	run2 := instrumentedSuiteShared(t.Context(), worktree, attribution, countingRunner)
	run3 := instrumentedSuiteShared(t.Context(), worktree, attribution, countingRunner)
	if runnerCalls != 3 {
		t.Fatalf("runner invoked %d times across three stage requests for the "+
			"identical tree, want exactly 3 (one build + one instrumented test "+
			"+ one cover-func pass, for ONE instrumented run)", runnerCalls)
	}

	newAtoms := checkAtomVerificationFromRun(worktree, run1)
	newMolecules := checkMoleculeVerificationFromRun(worktree, run2)
	newCoverage := checkFunctionCoverageFromRun(worktree, attribution, run3)

	if !oldAtoms.Held || !oldMolecules.Held || !oldCoverage.Held {
		t.Fatalf("fixture must genuinely pass all three checks to be a "+
			"meaningful equivalence proof: atoms=%+v molecules=%+v coverage=%+v",
			oldAtoms, oldMolecules, oldCoverage)
	}
	if oldAtoms.Held != newAtoms.Held {
		t.Fatalf("atom verification verdict differs: old Held=%v (%s) new Held=%v (%s)",
			oldAtoms.Held, oldAtoms.Detail, newAtoms.Held, newAtoms.Detail)
	}
	if fmt.Sprint(oldAtoms.Evidence["atoms_verified"]) != fmt.Sprint(newAtoms.Evidence["atoms_verified"]) ||
		fmt.Sprint(oldAtoms.Evidence["atoms_total"]) != fmt.Sprint(newAtoms.Evidence["atoms_total"]) {
		t.Fatalf("atom verification evidence differs: old=%+v new=%+v",
			oldAtoms.Evidence, newAtoms.Evidence)
	}
	if oldMolecules.Held != newMolecules.Held {
		t.Fatalf("molecule verification verdict differs: old Held=%v (%s) new Held=%v (%s)",
			oldMolecules.Held, oldMolecules.Detail, newMolecules.Held, newMolecules.Detail)
	}
	if fmt.Sprint(oldMolecules.Evidence["molecules_verified"]) != fmt.Sprint(newMolecules.Evidence["molecules_verified"]) {
		t.Fatalf("molecule verification evidence differs: old=%+v new=%+v",
			oldMolecules.Evidence, newMolecules.Evidence)
	}
	if oldCoverage.Held != newCoverage.Held {
		t.Fatalf("coverage verdict differs: old Held=%v (%s) new Held=%v (%s)",
			oldCoverage.Held, oldCoverage.Detail, newCoverage.Held, newCoverage.Detail)
	}
	if fmt.Sprint(oldCoverage.Evidence["changed_line_coverage_percent"]) !=
		fmt.Sprint(newCoverage.Evidence["changed_line_coverage_percent"]) {
		t.Fatalf("coverage percent differs: old=%v new=%v",
			oldCoverage.Evidence["changed_line_coverage_percent"],
			newCoverage.Evidence["changed_line_coverage_percent"])
	}
}

// TestPIPE060_ABuildFailureIsReportedConsistentlyAcrossAllThree proves the
// merged run does not launder a module that does not build into a
// misleading verdict for any of the three stages: each must report broke,
// matching what the original, separately-run checks would also report.
func TestPIPE060_ABuildFailureIsReportedConsistentlyAcrossAllThree(t *testing.T) {
	worktree, base := newAttributionFixture(t, nil)
	writeAttributionFile(t, worktree, "lib.go",
		"package lib\n\nfunc Broken() int {\n\treturn \"not an int\"\n}\n", false)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestBroken(t *testing.T) {\n\tif Broken() != 1 {\n\t\tt.Fatal(\"want 1\")\n\t}\n}\n", false)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	oldAtoms := checkAtomVerification(t.Context(), worktree)
	oldCoverage := checkFunctionCoverage(t.Context(), worktree, attribution)
	if oldAtoms.Held || oldCoverage.Held {
		t.Fatalf("a non-building fixture must fail both original checks: atoms=%+v coverage=%+v",
			oldAtoms, oldCoverage)
	}

	globalInstrumentedRunRegistry.reset()
	run := instrumentedSuiteShared(t.Context(), worktree, attribution, directVerificationStageRunner)
	if run.BuildSucceeded {
		t.Fatalf("the shared run must record the build failure, got %+v", run)
	}

	newAtoms := checkAtomVerificationFromRun(worktree, run)
	newMolecules := checkMoleculeVerificationFromRun(worktree, run)
	newCoverage := checkFunctionCoverageFromRun(worktree, attribution, run)

	if newAtoms.Held {
		t.Fatalf("atom verification must not report held against a build failure: %+v", newAtoms)
	}
	if newCoverage.Held {
		t.Fatalf("coverage must not report held against a build failure: %+v", newCoverage)
	}
	// No molecule exists in this fixture (Broken calls nothing), so molecule
	// verification's own honest answer is "nothing to verify" -- it must
	// still never claim Held against a broken build.
	if newMolecules.Held {
		t.Fatalf("molecule verification must not report held against a build failure: %+v", newMolecules)
	}
}

// TestPIPE060_ParseInstrumentedTestJSON is a narrow unit test on the `go
// test -json` line reader: pass, fail and skip terminal events populate
// Units keyed by package+test, package-level rollups (empty Test) are
// ignored, and a line that is not valid JSON -- stray interleaved output --
// is skipped rather than aborting the whole parse.
func TestPIPE060_ParseInstrumentedTestJSON(t *testing.T) {
	output := `{"Action":"run","Package":"p","Test":"TestA"}
{"Action":"output","Package":"p","Test":"TestA","Output":"    ok\n"}
{"Action":"pass","Package":"p","Test":"TestA"}
{"Action":"run","Package":"p","Test":"TestB"}
{"Action":"output","Package":"p","Test":"TestB","Output":"    lib_test.go:5: want 4\n"}
{"Action":"fail","Package":"p","Test":"TestB"}
this is not json at all, a stray panic line
{"Action":"run","Package":"p","Test":"TestC"}
{"Action":"skip","Package":"p","Test":"TestC"}
{"Action":"fail","Package":"p"}
`
	results := parseInstrumentedTestJSON(output)
	if len(results) != 3 {
		t.Fatalf("got %d units, want 3 (package-level rollup with no Test must be excluded): %+v",
			len(results), results)
	}
	pass, ok := results[instrumentedUnitKey("p", "TestA")]
	if !ok || !pass.Passed {
		t.Fatalf("TestA must be recorded passed: %+v", results)
	}
	fail, ok := results[instrumentedUnitKey("p", "TestB")]
	if !ok || fail.Passed {
		t.Fatalf("TestB must be recorded failed: %+v", results)
	}
	if fail.Detail == "" {
		t.Fatal("a failed test's detail must not be empty")
	}
	skip, ok := results[instrumentedUnitKey("p", "TestC")]
	if !ok || skip.Passed {
		t.Fatalf("TestC must be recorded as not passed (skipped): %+v", results)
	}
}

// TestPIPE060_SharedRunKeyChangesOnTreeOrScope proves
// instrumentedSuiteRunKey distinguishes a changed tree digest and a changed
// scope, the correctness property the whole sharing mechanism depends on:
// sharing across a genuinely different question would silently substitute
// the wrong answer, which is worse than the doubled cost this ticket exists
// to remove.
func TestPIPE060_SharedRunKeyChangesOnTreeOrScope(t *testing.T) {
	base := instrumentedSuiteRunKey("/work", "digest-a", []string{"./..."})
	differentDigest := instrumentedSuiteRunKey("/work", "digest-b", []string{"./..."})
	differentScope := instrumentedSuiteRunKey("/work", "digest-a", []string{"./pkg"})
	sameAgain := instrumentedSuiteRunKey("/work", "digest-a", []string{"./..."})
	if base == differentDigest {
		t.Fatal("a changed tree digest must produce a different key")
	}
	if base == differentScope {
		t.Fatal("a changed scope must produce a different key")
	}
	if base != sameAgain {
		t.Fatal("the identical question must produce the identical key")
	}
	// Scope order must not matter: it is a set of packages, not a sequence.
	reordered := instrumentedSuiteRunKey("/work", "digest-a",
		[]string{"./pkg/b", "./pkg/a"})
	sameSetDifferentOrder := instrumentedSuiteRunKey("/work", "digest-a",
		[]string{"./pkg/a", "./pkg/b"})
	if reordered != sameSetDifferentOrder {
		t.Fatal("scope order must not change the key for the identical package set")
	}
}

// TestPIPE060_BoundedRegistryEvictsOldestEntry proves
// sharedInstrumentedRunRegistry never grows past its configured capacity
// (AGENTS.md forbids unbounded caches the same way it forbids unbounded
// goroutines/queues): filling it past capacity must evict the oldest entry
// rather than growing further, and a subsequent lookup for the evicted key
// must be treated as a fresh entry rather than reusing a stale one.
func TestPIPE060_BoundedRegistryEvictsOldestEntry(t *testing.T) {
	registry := &sharedInstrumentedRunRegistry{entries: map[string]*sharedInstrumentedRunEntry{}}
	first := registry.entryFor("key-0")
	for index := 1; index < maxSharedInstrumentedRunEntries+5; index++ {
		registry.entryFor(fmt.Sprintf("key-%d", index))
	}
	registry.mu.Lock()
	size := len(registry.entries)
	registry.mu.Unlock()
	if size > maxSharedInstrumentedRunEntries {
		t.Fatalf("registry grew to %d entries, want at most %d",
			size, maxSharedInstrumentedRunEntries)
	}
	again := registry.entryFor("key-0")
	if again == first {
		t.Fatal("an evicted key must produce a fresh entry, not the original evicted pointer")
	}
}
