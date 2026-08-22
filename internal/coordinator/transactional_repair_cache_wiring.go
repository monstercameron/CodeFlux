package coordinator

import "context"

// PIPE-145ab ("Cache deterministic shape, compile, test, oracle, static
// analysis, and context-slice results by content plus sound
// dependency-closure hashes") already has its cache primitive:
// repairResultCache in transactional_repair_cache.go is exact-match only,
// refuses a lookup whenever the caller cannot certify the dependency
// closure, and is immutable per key -- exactly the "unaffected checks reuse
// exact results, affected/uncertain closures rerun" and "a cache record from
// another project or toolchain cannot satisfy a gate" verification the
// ticket names. What it has never had is a caller: nothing in
// transactional_repair_validation.go's runRepairValidationRange consults it,
// so every level 0-8 check reruns on every call regardless of whether an
// identical (project, toolchain, kind, candidate, dependency-closure) tuple
// was already checked.
//
// This file is that wiring, kept in its own file rather than growing either
// transactional_repair_validation.go or transactional_repair_cache.go so it
// composes with both without editing either. It deliberately does not touch
// runBoundRepairValidationRange's existing signature or its tests: a caller
// opts in by wrapping its checks with cachedRepairValidationChecks before
// handing them to runPatchValidation / runStageValidation / runEpochBarrier /
// runEpochBarrierForGOOD, all of which are unchanged.

// cacheableRepairValidationCheck pairs one repairValidationCheck with the
// PIPE-145ab cache dimension its answer belongs to. Only shape, compile,
// test, GOOD-oracle, static-analysis, and context-slice checks are
// deterministic content-pure functions of (candidate, dependency closure) in
// the sense the ticket caches; apply/scope/adversarial-review are not paired
// with a kind here and always run fresh -- level 9's adversarial review in
// particular is a fresh model judgment PIPE-145ag requires never be
// short-circuited by a cached answer.
type cacheableRepairValidationCheck struct {
	Check repairValidationCheck
	Kind  repairCheckKind
}

// repairValidationCacheBinding is the dependency-closure scope PIPE-145ab's
// cache keys on for one validation run: which project, which toolchain, and
// a sound accounting of everything a check's answer could depend on beyond
// the candidate content itself.
//
// ClosureCertain must be true only when DependencyClosureHash is known to be
// a *sound* (over- rather than under-approximating) accounting of that
// dependency closure. A caller unsure whether it captured every relevant
// dependency reports ClosureCertain=false, which -- per repairResultCache.Get
// -- makes every lookup for this binding a guaranteed miss: uncertainty is
// represented by refusing the cache, never by trusting a closure hash that
// might be missing something.
type repairValidationCacheBinding struct {
	ProjectID             string
	ToolchainHash         string
	DependencyClosureHash string
	ClosureCertain        bool
}

// cachedRepairValidationChecks wraps each cacheable check's Run with
// PIPE-145ab's content-addressed cache and returns plain []repairValidationCheck,
// ready for runPatchValidation, runStageValidation, runEpochBarrier, or
// runEpochBarrierForGOOD exactly as an uncached check list would be. Passing
// a nil cache returns every check unwrapped, so a caller without a cache yet
// available still runs correctly, just without reuse.
func cachedRepairValidationChecks(cache *repairResultCache, binding repairValidationCacheBinding, checks []cacheableRepairValidationCheck) []repairValidationCheck {
	wrapped := make([]repairValidationCheck, len(checks))
	for index, entry := range checks {
		wrapped[index] = cachedRepairValidationCheck(cache, binding, entry)
	}
	return wrapped
}

// cachedRepairValidationCheck wraps one check. A check with no valid Kind
// (apply, scope, and adversarial review, which this file deliberately never
// pairs with a kind) is returned unwrapped and always runs fresh.
//
// A cache hit is only ever a previously PASSING result: cachedRepairValidationCheck
// never calls repairResultCache.Put on a failed run, so a stored entry is
// always known-passing and reusing it never needs to reconstruct the
// original failure text repairCacheResult does not carry. A failed check
// therefore always reruns -- which is also the only way a corrected patch
// converts a cached failure into a cached (and thereafter reusable) success.
func cachedRepairValidationCheck(cache *repairResultCache, binding repairValidationCacheBinding, entry cacheableRepairValidationCheck) repairValidationCheck {
	check := entry.Check
	if cache == nil || !entry.Kind.valid() {
		return check
	}
	kind := entry.Kind
	original := check.Run
	check.Run = func(ctx context.Context, candidateHash string) (string, error) {
		key := repairCacheKey{
			ProjectID: binding.ProjectID, ToolchainHash: binding.ToolchainHash, Kind: kind,
			CandidateHash: candidateHash, DependencyClosureHash: binding.DependencyClosureHash,
		}
		if result, found := cache.Get(key, binding.ClosureCertain); found {
			return result.ResultHash, nil
		}
		evidence, err := original(ctx, candidateHash)
		if err == nil && key.validate() == nil && isCanonicalSHA256(evidence) {
			// Best-effort: a Put conflict here would mean a concurrent caller
			// already cached a different result for this exact key, which
			// repairResultCache treats as a durable invariant violation
			// rather than something this wrapper should surface as a
			// validation failure -- the fresh evidence just computed is
			// still returned to this caller either way.
			_ = cache.Put(key, repairCacheResult{Passed: true, ResultHash: evidence})
		}
		return evidence, err
	}
	return check
}
