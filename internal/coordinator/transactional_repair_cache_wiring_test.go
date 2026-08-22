package coordinator

import (
	"context"
	"errors"
	"testing"
)

func pipe145abHash(character byte) string {
	value := make([]byte, 64)
	for index := range value {
		value[index] = character
	}
	return string(value)
}

func pipe145abCountingCheck(id string, kind repairCheckKind, result func(candidate string) (string, error)) (cacheableRepairValidationCheck, *int) {
	calls := 0
	entry := cacheableRepairValidationCheck{
		Check: repairValidationCheck{ID: id, Level: repairValidationAffectedCompile, Run: func(_ context.Context, candidate string) (string, error) {
			calls++
			return result(candidate)
		}},
		Kind: kind,
	}
	return entry, &calls
}

func TestPIPE145abCachedRepairValidationCheckReusesExactPassingResult(t *testing.T) {
	cache := newRepairResultCache()
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	entry, calls := pipe145abCountingCheck("compile", repairCheckCompile, func(string) (string, error) { return pipe145abHash('e'), nil })
	checks := cachedRepairValidationChecks(cache, binding, []cacheableRepairValidationCheck{entry})

	candidate := pipe145abHash('a')
	first, err := checks[0].Run(t.Context(), candidate)
	if err != nil || first != pipe145abHash('e') || *calls != 1 {
		t.Fatalf("first run result=%q err=%v calls=%d", first, err, *calls)
	}
	second, err := checks[0].Run(t.Context(), candidate)
	if err != nil || second != pipe145abHash('e') || *calls != 1 {
		t.Fatalf("second run (should reuse) result=%q err=%v calls=%d", second, err, *calls)
	}
}

func TestPIPE145abAffectedOrUncertainClosureReruns(t *testing.T) {
	cache := newRepairResultCache()
	entry, calls := pipe145abCountingCheck("compile", repairCheckCompile, func(candidate string) (string, error) { return pipe145abHash('e'), nil })

	certainBinding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	checks := cachedRepairValidationChecks(cache, certainBinding, []cacheableRepairValidationCheck{entry})
	if _, err := checks[0].Run(t.Context(), pipe145abHash('a')); err != nil {
		t.Fatal(err)
	}

	// A DIFFERENT candidate (the affected closure) is a different key: rerun.
	if _, err := checks[0].Run(t.Context(), pipe145abHash('b')); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Fatalf("affected candidate should rerun: calls=%d", *calls)
	}

	// The SAME candidate again, but with the caller now reporting an
	// uncertain dependency closure: must rerun rather than reuse the exact
	// entry already cached for the certain case.
	uncertainBinding := certainBinding
	uncertainBinding.ClosureCertain = false
	uncertainChecks := cachedRepairValidationChecks(cache, uncertainBinding, []cacheableRepairValidationCheck{entry})
	if _, err := uncertainChecks[0].Run(t.Context(), pipe145abHash('a')); err != nil {
		t.Fatal(err)
	}
	if *calls != 3 {
		t.Fatalf("uncertain closure should rerun even for a previously-cached key: calls=%d", *calls)
	}
}

func TestPIPE145abAnotherProjectOrToolchainCannotSatisfyAGate(t *testing.T) {
	cache := newRepairResultCache()
	entry, calls := pipe145abCountingCheck("compile", repairCheckCompile, func(string) (string, error) { return pipe145abHash('e'), nil })
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	checks := cachedRepairValidationChecks(cache, binding, []cacheableRepairValidationCheck{entry})
	if _, err := checks[0].Run(t.Context(), pipe145abHash('a')); err != nil {
		t.Fatal(err)
	}

	otherProject := binding
	otherProject.ProjectID = "project-b"
	if _, err := cachedRepairValidationChecks(cache, otherProject, []cacheableRepairValidationCheck{entry})[0].Run(t.Context(), pipe145abHash('a')); err != nil {
		t.Fatal(err)
	}
	otherToolchain := binding
	otherToolchain.ToolchainHash = pipe145abHash('9')
	if _, err := cachedRepairValidationChecks(cache, otherToolchain, []cacheableRepairValidationCheck{entry})[0].Run(t.Context(), pipe145abHash('a')); err != nil {
		t.Fatal(err)
	}
	if *calls != 3 {
		t.Fatalf("another project and another toolchain must each miss the original project/toolchain's cache row: calls=%d", *calls)
	}
}

func TestPIPE145abFailedResultIsNeverServedFromCache(t *testing.T) {
	cache := newRepairResultCache()
	failing := true
	entry := cacheableRepairValidationCheck{
		Check: repairValidationCheck{ID: "compile", Level: repairValidationAffectedCompile, Run: func(_ context.Context, _ string) (string, error) {
			if failing {
				return pipe145abHash('f'), errors.New("compile failed")
			}
			return pipe145abHash('5'), nil
		}},
		Kind: repairCheckCompile,
	}
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	checks := cachedRepairValidationChecks(cache, binding, []cacheableRepairValidationCheck{entry})
	candidate := pipe145abHash('a')

	if _, err := checks[0].Run(t.Context(), candidate); err == nil {
		t.Fatal("first (failing) run unexpectedly passed")
	}
	// A failed verdict is never cached: a second call with the exact same key
	// must invoke the check again, not silently reuse anything from the
	// failed attempt.
	if _, err := checks[0].Run(t.Context(), candidate); err == nil {
		t.Fatal("second run reused a cached failure as a pass")
	}

	failing = false
	if result, err := checks[0].Run(t.Context(), candidate); err != nil || result != pipe145abHash('5') {
		t.Fatalf("corrected run result=%q err=%v", result, err)
	}
	// Now that a passing result exists for this exact key, it is reused --
	// proven by flipping the underlying check back to failing and confirming
	// the cached PASS still answers rather than the check being invoked again.
	failing = true
	if result, err := checks[0].Run(t.Context(), candidate); err != nil || result != pipe145abHash('5') {
		t.Fatalf("cached pass not reused after underlying check regressed: result=%q err=%v", result, err)
	}
}

func TestPIPE145abChecksWithoutACacheableKindAlwaysRunFresh(t *testing.T) {
	cache := newRepairResultCache()
	calls := 0
	entry := cacheableRepairValidationCheck{
		Check: repairValidationCheck{ID: "apply", Level: repairValidationApply, Run: func(_ context.Context, _ string) (string, error) {
			calls++
			return pipe145abHash('e'), nil
		}},
		// Deliberately no Kind: apply/scope/adversarial-review are not one of
		// PIPE-145ab's six cacheable kinds.
	}
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	checks := cachedRepairValidationChecks(cache, binding, []cacheableRepairValidationCheck{entry})
	candidate := pipe145abHash('a')
	if _, err := checks[0].Run(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	if _, err := checks[0].Run(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("uncacheable check should run every time: calls=%d", calls)
	}
}

func TestPIPE145abNilCacheRunsEveryCheckFresh(t *testing.T) {
	entry, calls := pipe145abCountingCheck("compile", repairCheckCompile, func(string) (string, error) { return pipe145abHash('e'), nil })
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	checks := cachedRepairValidationChecks(nil, binding, []cacheableRepairValidationCheck{entry})
	candidate := pipe145abHash('a')
	if _, err := checks[0].Run(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	if _, err := checks[0].Run(t.Context(), candidate); err != nil {
		t.Fatal(err)
	}
	if *calls != 2 {
		t.Fatalf("nil cache should never dedupe: calls=%d", *calls)
	}
}

// End-to-end proof that the wiring actually composes with the existing
// validation-pyramid runner (runPatchValidation), not just the wrapper in
// isolation: a full patch-validation pass over cacheable checks executes
// each once, and replaying the identical run reuses every result.
func TestPIPE145abComposesWithRunPatchValidation(t *testing.T) {
	cache := newRepairResultCache()
	binding := repairValidationCacheBinding{ProjectID: "project-a", ToolchainHash: pipe145abHash('c'), DependencyClosureHash: pipe145abHash('c'), ClosureCertain: true}
	applyEntry, applyCalls := pipe145abCountingCheck("apply", "", func(string) (string, error) { return pipe145abHash('1'), nil })
	applyEntry.Check.Level = repairValidationApply
	compileEntry, compileCalls := pipe145abCountingCheck("compile", repairCheckCompile, func(string) (string, error) { return pipe145abHash('2'), nil })
	compileEntry.Check.Level = repairValidationAffectedCompile

	checks := cachedRepairValidationChecks(cache, binding, []cacheableRepairValidationCheck{applyEntry, compileEntry})
	candidate := pipe145abHash('a')

	run, err := runPatchValidation(t.Context(), candidate, checks)
	if err != nil || !run.Passed || len(run.Results) != 2 {
		t.Fatalf("first run=%+v err=%v", run, err)
	}
	replay, err := runPatchValidation(t.Context(), candidate, checks)
	if err != nil || !replay.Passed || len(replay.Results) != 2 {
		t.Fatalf("replayed run=%+v err=%v", replay, err)
	}
	if *compileCalls != 1 {
		t.Fatalf("cacheable compile check should execute once across both runs: calls=%d", *compileCalls)
	}
	if *applyCalls != 2 {
		t.Fatalf("uncacheable apply check should execute on every run: calls=%d", *applyCalls)
	}
}
