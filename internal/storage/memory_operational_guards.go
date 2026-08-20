// Package storage: the memory subsystem's operational guards (MEM-057, §4.21).
//
// A mint pipeline that hangs or half-writes is worse than one that refuses, and
// the three rules below are the ones most likely to be "improved" into bugs by
// someone applying a general principle to a specific case where it is wrong.
package storage

import (
	"errors"
	"strings"
	"time"
)

// MemoryOperationTimeouts bounds every memory operation.
//
// A ZERO FIELD MEANS UNSET AND TAKES THE DEFAULT. It never means unlimited.
// That distinction is the whole reason this is a struct rather than a set of
// constants: a caller that forgets a field gets the declared bound, and a
// caller that wants no bound cannot express it.
type MemoryOperationTimeouts struct {
	// Mint bounds one candidate through the whole pipeline. On expiry the
	// candidate is refused with mint-timeout and the evidence stays in L0,
	// which is what makes it re-mintable rather than lost.
	Mint time.Duration
	// Retrieval bounds one pre-work gate pass.
	Retrieval time.Duration
	// Traversal bounds one traversal operation.
	Traversal time.Duration
	// ModelGate bounds one model-backed gate. Shortest of the four on purpose:
	// a model gate that has not answered is an abstain, and the whole design
	// treats an abstain as a normal outcome.
	ModelGate time.Duration
}

// Declared defaults. Stated once so a change is a decision rather than a drift
// across call sites.
const (
	DefaultMintTimeout      = 5 * time.Second
	DefaultRetrievalTimeout = 10 * time.Second
	DefaultTraversalTimeout = 2 * time.Second
	DefaultModelGateTimeout = 20 * time.Second
)

// Resolved fills every unset field with its declared default.
//
// Negative durations resolve to the default too, rather than to "already
// expired": a negative timeout is a caller error, and failing every operation
// instantly is a worse response to it than applying the bound the caller
// clearly meant to have.
func (timeouts MemoryOperationTimeouts) Resolved() MemoryOperationTimeouts {
	resolve := func(value, fallback time.Duration) time.Duration {
		if value <= 0 {
			return fallback
		}
		return value
	}
	return MemoryOperationTimeouts{
		Mint:      resolve(timeouts.Mint, DefaultMintTimeout),
		Retrieval: resolve(timeouts.Retrieval, DefaultRetrievalTimeout),
		Traversal: resolve(timeouts.Traversal, DefaultTraversalTimeout),
		ModelGate: resolve(timeouts.ModelGate, DefaultModelGateTimeout),
	}
}

// MemoryRetryDecision classifies what to do about a failed memory operation.
type MemoryRetryDecision string

const (
	// MemoryRetryTransient: the operation may succeed unchanged. A busy
	// database is the canonical case.
	MemoryRetryTransient MemoryRetryDecision = "retry"
	// MemoryRetryNever: retrying reaches the same answer, so it buys nothing
	// and costs the wall clock. A constraint violation is deterministic.
	MemoryRetryNever MemoryRetryDecision = "never"
	// MemoryRetryFailLoud: the failure means an invariant is broken, and
	// carrying on would build on a state nobody has verified.
	MemoryRetryFailLoud MemoryRetryDecision = "fail-loud"
)

// MaximumMemoryRetryAttempts bounds a retried operation.
//
// Three, then record and continue. The point of the bound is that a memory
// operation must never be the reason a run does not finish: memory is the
// thing that makes the NEXT run cheaper, and spending this one on it inverts
// the trade.
const MaximumMemoryRetryAttempts = 3

// ClassifyMemoryRetry decides whether a failed memory operation is worth
// repeating.
//
// The two fail-loud cases are deliberate and narrow: a bounded scan that
// exceeded its bound means the store grew past an assumption the code makes,
// and an idempotency-key collision carrying different content means two
// different facts are claiming one identity. Both are states where continuing
// quietly would build on something nobody has verified.
func ClassifyMemoryRetry(err error) MemoryRetryDecision {
	if err == nil {
		return MemoryRetryNever
	}
	switch {
	case errors.Is(err, ErrConflict):
		// An idempotency key carrying different content: two facts, one
		// identity. Retrying cannot resolve which is right.
		return MemoryRetryFailLoud
	case strings.Contains(err.Error(), "exceeded"):
		// A bounded scan past its bound. The bound is an assumption about
		// store size, and a violated assumption is not a transient failure.
		return MemoryRetryFailLoud
	case errors.Is(err, ErrNotFound):
		return MemoryRetryNever
	case errors.Is(err, ErrConstraint):
		// Deterministic by construction: the same write violates the same
		// constraint every time.
		return MemoryRetryNever
	default:
		return MemoryRetryTransient
	}
}

// ModelGateTimeoutIsTheVerdict states the rule most likely to be "improved"
// into a bug.
//
// A model gate that times out has ABSTAINED, and an abstain is a normal
// outcome the whole design already handles: the deterministic answer stands.
// Retrying converts a fast abstain into a slow one and reaches the same place,
// so the retry buys nothing and costs the run its wall clock -- twice, because
// the second call is as likely to time out as the first.
//
// A function rather than a comment because a comment does not fail a test.
func ModelGateTimeoutIsTheVerdict() MemoryRetryDecision {
	return MemoryRetryNever
}

// MemoryExposureOrdering states the second rule that is easy to get backwards.
//
// The exposure row is written BEFORE the model call, never after. Both
// orderings lose rows when the call fails, and the two losses are not
// symmetric:
//
//   - Written first, a failed call leaves an exposure for material the model
//     may not have seen. OVER-recording, which costs one artifact its ability
//     to be independently confirmed later.
//   - Written after, a failed call leaves NO exposure for material the model
//     did see. UNDER-recording, which silently inflates measured effectiveness
//     and contaminates the clean-room cohort -- and nothing downstream can
//     detect it, because the missing row looks exactly like an exposure that
//     never happened.
//
// One is a recoverable overcount and the other is undetectable corruption of
// the only measurement the subsystem has.
const MemoryExposureOrdering = "exposure-row-before-model-call"

// MemoryTransactionBoundary names one group of writes that must commit or fail
// together (§4.21).
//
// Named rather than left implicit so a reader can check a call site against the
// list, and so a future group that SHOULD be atomic and is not can be seen to
// be missing.
type MemoryTransactionBoundary string

const (
	// MemoryTransactionMintAndEvidence: mint, evidence, supporting episode and
	// derived_from. A partial artifact has unknown provenance, which the
	// Known/UnknownReason rule forbids representing as absence.
	MemoryTransactionMintAndEvidence MemoryTransactionBoundary = "mint-and-evidence"
	// MemoryTransactionQuarantineAndCascade: a half-cascade leaves
	// authority-bearing descendants of a failed claim standing, which is the
	// exact state the cascade exists to prevent.
	MemoryTransactionQuarantineAndCascade MemoryTransactionBoundary = "quarantine-and-cascade"
	// MemoryTransactionCitationsAndEdges: statement citations and the
	// derived_from edges materialised from them. Citations without edges are
	// invisible to the cascade.
	MemoryTransactionCitationsAndEdges MemoryTransactionBoundary = "citations-and-edges"
	// MemoryTransactionSupersession: invalidate the prior, mint the successor,
	// record the edge. Any two without the third is a lie about lineage.
	MemoryTransactionSupersession MemoryTransactionBoundary = "supersession"
	// MemoryTransactionContradictionResolution: resolve the question and apply
	// whatever settled it.
	MemoryTransactionContradictionResolution MemoryTransactionBoundary = "contradiction-resolution"
)

// MemoryTransactionBoundaries is the declared set.
func MemoryTransactionBoundaries() []MemoryTransactionBoundary {
	return []MemoryTransactionBoundary{
		MemoryTransactionMintAndEvidence,
		MemoryTransactionQuarantineAndCascade,
		MemoryTransactionCitationsAndEdges,
		MemoryTransactionSupersession,
		MemoryTransactionContradictionResolution,
	}
}

// IsAtomicToday reports whether this boundary is actually enforced by a
// transaction in the current code.
//
// A deliberately honest map rather than an aspiration. A boundary listed as
// required and not enforced is a known gap; a boundary silently assumed to be
// enforced is a bug waiting for a partial failure to reveal it, and this is the
// difference between the two.
func (boundary MemoryTransactionBoundary) IsAtomicToday() bool {
	switch boundary {
	case MemoryTransactionMintAndEvidence,
		MemoryTransactionCitationsAndEdges,
		MemoryTransactionSupersession,
		MemoryTransactionContradictionResolution,
		MemoryTransactionQuarantineAndCascade:
		// All five are enforced. Quarantine-and-cascade was the last: it used
		// to be three calls ordered so a partial failure was safe, which
		// narrows the window rather than closing it -- a failure between the
		// cascade's first and last quarantine still left authority-bearing
		// descendants of a refuted claim standing.
		return true
	default:
		return false
	}
}
