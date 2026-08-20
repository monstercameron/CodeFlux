package storage

import (
	"errors"
	"testing"
	"time"
)

// MEM-057. The guards, and the three rules most likely to be "improved" into
// bugs by someone applying a general principle where it is wrong.

// TestMemoryOperationTimeouts_ZeroMeansUnsetAndNeverUnlimited.
func TestMemoryOperationTimeouts_ZeroMeansUnsetAndNeverUnlimited(t *testing.T) {
	resolved := MemoryOperationTimeouts{}.Resolved()
	for name, pair := range map[string][2]time.Duration{
		"mint":       {resolved.Mint, DefaultMintTimeout},
		"retrieval":  {resolved.Retrieval, DefaultRetrievalTimeout},
		"traversal":  {resolved.Traversal, DefaultTraversalTimeout},
		"model gate": {resolved.ModelGate, DefaultModelGateTimeout},
	} {
		if pair[0] != pair[1] {
			t.Errorf("%s = %v, want the declared default %v", name, pair[0], pair[1])
		}
		if pair[0] <= 0 {
			t.Errorf("%s resolved to %v: no operation may be unbounded", name, pair[0])
		}
	}

	// A caller's own value survives, and a negative one -- which is a caller
	// error -- takes the default rather than expiring every operation instantly.
	custom := MemoryOperationTimeouts{Mint: time.Minute, Retrieval: -time.Second}.Resolved()
	if custom.Mint != time.Minute {
		t.Fatalf("mint = %v, want the caller's own bound", custom.Mint)
	}
	if custom.Retrieval != DefaultRetrievalTimeout {
		t.Fatalf("retrieval = %v, want the default rather than an already-expired bound", custom.Retrieval)
	}
}

// TestClassifyMemoryRetry_FailsLoudOnlyWhereAnInvariantBroke.
func TestClassifyMemoryRetry_FailsLoudOnlyWhereAnInvariantBroke(t *testing.T) {
	for name, testCase := range map[string]struct {
		err  error
		want MemoryRetryDecision
	}{
		"nothing failed":            {nil, MemoryRetryNever},
		"two facts, one identity":   {ErrConflict, MemoryRetryFailLoud},
		"a bounded scan overran":    {errors.New("lineage traversal exceeded its bound"), MemoryRetryFailLoud},
		"the row does not exist":    {ErrNotFound, MemoryRetryNever},
		"a constraint rejected it":  {ErrConstraint, MemoryRetryNever},
		"something else went wrong": {errors.New("connection reset"), MemoryRetryTransient},
	} {
		if got := ClassifyMemoryRetry(testCase.err); got != testCase.want {
			t.Errorf("%s: %q, want %q", name, got, testCase.want)
		}
	}
}

// TestModelGateTimeoutIsNeverRetried is the first of the three rules.
//
// A model gate that times out has abstained, and an abstain is a normal
// outcome: the deterministic answer stands. Retrying converts a fast abstain
// into a slow one and reaches the same place.
func TestModelGateTimeoutIsNeverRetried(t *testing.T) {
	if ModelGateTimeoutIsTheVerdict() != MemoryRetryNever {
		t.Fatal("a model gate timeout was made retryable: the timeout IS the verdict")
	}
}

// TestMemoryExposureOrdering_IsBeforeTheModelCall is the second rule.
//
// Both orderings lose rows when the call fails and the losses are not
// symmetric: over-recording costs one artifact its independence, while
// under-recording silently inflates measured effectiveness and is undetectable
// afterwards, because a missing row looks exactly like an exposure that never
// happened.
func TestMemoryExposureOrdering_IsBeforeTheModelCall(t *testing.T) {
	if MemoryExposureOrdering != "exposure-row-before-model-call" {
		t.Fatalf("ordering = %q", MemoryExposureOrdering)
	}
}

// TestMemoryTransactionBoundaries_AreDeclaredAndHonestAboutWhatIsEnforced.
//
// A boundary listed as required and not enforced is a known gap; one silently
// assumed to be enforced is a bug waiting for a partial failure to reveal it.
func TestMemoryTransactionBoundaries_AreDeclaredAndHonestAboutWhatIsEnforced(t *testing.T) {
	boundaries := MemoryTransactionBoundaries()
	if len(boundaries) != 5 {
		t.Fatalf("boundaries = %v, want the five §4.21 declares", boundaries)
	}
	for _, boundary := range boundaries {
		if !boundary.IsAtomicToday() {
			t.Errorf("%q is declared required and reports itself unenforced", boundary)
		}
	}
	if MemoryTransactionBoundary("invented").IsAtomicToday() {
		t.Fatal("an undeclared boundary claimed to be enforced")
	}
}
