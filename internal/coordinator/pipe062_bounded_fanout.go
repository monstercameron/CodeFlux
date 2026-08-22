// Package coordinator: PIPE-062 fans out per-unit work across items -- per
// atom, per mutant, per fuzz target, per platform target -- through ONE
// generic, bounded-concurrency primitive rather than four hand-rolled
// goroutine loops. boundedFanOut is that primitive: PIPE-061's isolated
// mutant evaluation (pipe061_parallel_mutation.go) was the first caller and
// is refactored here to use it rather than its own private copy, and
// checkPlatformMatrix (agent_stage_checks.go) and verifyEachUnit
// (agent_stage_unit_verification.go, atom and molecule verification's
// shared per-unit evaluator) are the two further call sites this ticket
// converts.
//
// Deliberately NOT extended to checkFuzzingWithRunner
// (agent_stage_checks.go): that loop shares one fixed wall-clock budget
// across every target AND returns on a target's first failure/timeout/
// execution-refusal, then runs a full-budget single-worker replay to
// disambiguate a flaky worker death from a real finding. Fanning it out
// changes both of those semantics -- "all targets get their own real slice
// of time" and "the first failure stops everything" would no longer be the
// same claims a parallel version makes -- and that rewrite deserves its own
// dedicated verification rather than a hurried adaptation under this
// ticket's remaining scope. boundedFanOut is ready for it; the adaptation of
// checkFuzzingWithRunner's retry/replay logic to a parallel form is reported
// here as the deliberately deferred piece of PIPE-062, not attempted.
package coordinator

import (
	"context"
	"sync"
)

// boundedFanOutAdmission is the bounded-concurrency gate boundedFanOut
// acquires a slot from before starting each item's evaluate call --
// providers.AdmissionController's own exported shape (Acquire), restated as
// a narrow interface so a test can substitute a fake gate without depending
// on that package's concrete type, and so any admission-shaped gate --
// providers.AdmissionController today, internal/admission's point/governor
// shapes tomorrow -- can drive the same fan-out.
type boundedFanOutAdmission interface {
	Acquire(context.Context) (func(), error)
}

// boundedFanOut evaluates every one of items concurrently, each through
// evaluate, admitted one at a time through admission. Each item writes to
// its own index-owned slot in the returned slice, never a shared one, so one
// item's evaluate call can never observe or corrupt another's result
// regardless of how their goroutines interleave -- the correctness property
// PIPE-061's "a failure in one parallel item does not corrupt another's
// verdict" requirement and PIPE-062's ticket text both ask for, proven once
// here rather than once per call site.
//
// A slot that could never be acquired (ctx cancelled, or admission itself
// refused) records via zero(), so a caller can distinguish "never started"
// from every genuine evaluate outcome without evaluate itself needing an
// error return.
func boundedFanOut[Item any, Result any](
	ctx context.Context,
	items []Item,
	admission boundedFanOutAdmission,
	evaluate func(context.Context, Item) Result,
	zero func(item Item, acquireErr error) Result,
) []Result {
	results := make([]Result, len(items))
	var group sync.WaitGroup
	for index, item := range items {
		group.Add(1)
		go func(index int, item Item) {
			defer group.Done()
			release, acquireErr := admission.Acquire(ctx)
			if acquireErr != nil {
				results[index] = zero(item, acquireErr)
				return
			}
			defer release()
			results[index] = evaluate(ctx, item)
		}(index, item)
	}
	group.Wait()
	return results
}
