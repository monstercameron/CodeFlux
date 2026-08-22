// Package coordinator: MEM-018, the producer half of §31's Advisory Lesson
// Failure investigation.
//
// docs/plan.md §31 ("Injection Surfaces and Timing"): "Advisory patterns may
// not enter the specification request at all, and may not enter the first
// attempt of a run. An advisory pattern enters only through the send-back for
// the gate it is indexed under, and only once that gate has already failed in
// that run." TODOS.md:7153 (MEM-018) restates the same rule as this ticket.
//
// This file is the admission decision that rule requires, plus the seam that
// composes an admitted pattern into the clean/exposed pairing
// internal/storage/memory_lesson_arm_pair_repository.go (MEM-021/MEM-021a)
// already persists. It deliberately does not reimplement any part of that
// repository: DecideAdvisoryPatternAdmission decides WHETHER an advisory may
// be shown; AdvisoryPatternArmPairFor turns an admitted decision into the
// exact storage.RecordMemoryLessonArmPair shape that repository expects,
// which the caller then passes to storage.RecordMemoryLessonArmPair
// unmodified.
//
// WHY THIS IS A SEAM RATHER THAN A WIRED PATH. The only place §31's four
// gate-bearing surfaces actually fire -- sendBack, in
// internal/coordinator/agent_execution.go -- is hard-excluded for this
// session (another agent session is mid-edit there; see this task's own
// coordination instructions and AGENTS.md's concurrency discipline). Wiring
// requires two edits sendBack does not currently make: passing the gate that
// is actually failing into the memory-selection call
// (internal/coordinator/run_lessons.go's contextItemsForSurface currently
// receives free prose, `sentBackBecause + "\n" + failure`, not a gate name),
// and calling DecideAdvisoryPatternAdmission / AdvisoryPatternArmPairFor at
// the point an advisory is about to be shown. Both require editing the
// excluded file. This file establishes the decision and the pairing so that
// wiring is one call at that point, once the exclusion lifts.
package coordinator

import (
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// AdvisoryPatternAdmissionRequest is everything MEM-018's rule needs to
// decide whether an advisory pattern may be shown to the attempt about to
// run.
type AdvisoryPatternAdmissionRequest struct {
	// IndexedGate is the gate this pattern is indexed under (MEM-020's
	// pipeline.ValidateAdvisoryPatternGate governs which names are legal).
	IndexedGate string
	// SendBackGate is the gate actually sending work back right now. The
	// pattern is admitted only when this equals IndexedGate: an advisory
	// indexed under "adversarial" must not ride in on an "assembly"
	// send-back merely because both are model-bearing.
	SendBackGate string
	// GateFailureCount is how many times SendBackGate has already failed in
	// THIS run, counting the attempt about to be sent back for again. A
	// gate's first failure -- the attempt that is the clean arm -- has
	// GateFailureCount == 1: it failed once, and nothing has been shown to
	// the run about it yet. The exposed arm, the next attempt after that
	// failure, is admitted; the clean arm itself is not, which is what keeps
	// attempt N clean for §31's comparison.
	GateFailureCount uint64
}

// AdvisoryPatternAdmissionDecision is MEM-018's answer: whether to show the
// pattern, and why, so a refusal is auditable rather than a silent no-op.
type AdvisoryPatternAdmissionDecision struct {
	Admit bool
	// Gate is the send-back gate the decision was made for, carried forward
	// so AdvisoryPatternArmPairFor can name it without asking the caller to
	// repeat a value the decision already fixed.
	Gate   string
	Reason string
}

// DecideAdvisoryPatternAdmission applies §31's rule exactly: only through the
// send-back for the gate the pattern is indexed under, and only once that
// gate has already failed once in this run.
//
// Pure and total -- no I/O, no clock, no randomness -- so every branch is
// unit-testable without a database, and the eventual caller inside sendBack
// can call it on every attempt without cost.
func DecideAdvisoryPatternAdmission(request AdvisoryPatternAdmissionRequest) AdvisoryPatternAdmissionDecision {
	if err := pipeline.ValidateAdvisoryPatternGate(request.IndexedGate); err != nil {
		return AdvisoryPatternAdmissionDecision{
			Admit:  false,
			Gate:   request.SendBackGate,
			Reason: "the pattern's indexed gate is not eligible for injection: " + err.Error(),
		}
	}
	if request.SendBackGate != request.IndexedGate {
		return AdvisoryPatternAdmissionDecision{
			Admit: false,
			Gate:  request.SendBackGate,
			Reason: fmt.Sprintf(
				"this send-back is for gate %q, but the pattern is indexed under %q; "+
					"an advisory is admitted only through the send-back for its own gate",
				request.SendBackGate, request.IndexedGate),
		}
	}
	if request.GateFailureCount == 0 {
		return AdvisoryPatternAdmissionDecision{
			Admit: false,
			Gate:  request.SendBackGate,
			Reason: fmt.Sprintf(
				"gate %q has not failed yet in this run; the first attempt stays the "+
					"clean arm §31's lesson-failure protocol compares against",
				request.SendBackGate),
		}
	}
	if request.GateFailureCount == 1 {
		// This send-back IS the gate's first failure: the attempt that just
		// ran is the clean arm. Showing the advisory now would inject it
		// into the very attempt whose absence of advisory material is what
		// makes it the clean arm. It is admitted starting the NEXT time this
		// gate sends work back (GateFailureCount == 2), which is the exposed
		// arm.
		return AdvisoryPatternAdmissionDecision{
			Admit: false,
			Gate:  request.SendBackGate,
			Reason: fmt.Sprintf(
				"gate %q has failed exactly once in this run; that attempt is the clean "+
					"arm and must not see the advisory. It is eligible starting the next "+
					"time %q fails", request.SendBackGate, request.SendBackGate),
		}
	}
	return AdvisoryPatternAdmissionDecision{
		Admit: true,
		Gate:  request.SendBackGate,
		Reason: fmt.Sprintf(
			"gate %q has already failed %d times in this run; the pattern indexed under "+
				"it is admitted for this send-back", request.SendBackGate, request.GateFailureCount),
	}
}

// ErrAdvisoryPatternNotAdmitted is returned by AdvisoryPatternArmPairFor when
// called against a decision that refused admission. Building a pair from a
// refused decision would record a clean/exposed pair for an advisory that was
// never shown, which is not what the pairing means.
var ErrAdvisoryPatternNotAdmitted = errors.New(
	"an advisory pattern arm pair cannot be built from an admission decision that refused the pattern")

// AdvisoryPatternArmPairFor composes an admitted decision into the exact
// input shape storage.RecordMemoryLessonArmPair expects (MEM-021), rather
// than reimplementing that repository's validation or its void-reason
// derivation. The caller passes the result to
// (*storage.Repositories).RecordMemoryLessonArmPair unmodified; every field
// the repository itself validates (attempt adjacency, digest format,
// idempotency key) is left to it rather than duplicated here.
//
// cleanRung and exposedRung are supplied by the caller because the rung an
// attempt ran on is decided by the escalation ladder (pipeline.Settings,
// progress.currentModel()), which this decision has no visibility into and
// must not guess at.
func AdvisoryPatternArmPairFor(
	decision AdvisoryPatternAdmissionDecision,
	episodeID domain.EpisodeID,
	artifactRevisionID domain.MemoryArtifactRevisionID,
	cleanAttempt uint64, cleanRung string,
	exposedAttempt uint64, exposedRung string,
	inheritedEditsDigestSHA256, inheritedFailureOutputDigestSHA256 string,
	idempotencyKey string,
) (storage.RecordMemoryLessonArmPair, error) {
	if !decision.Admit {
		return storage.RecordMemoryLessonArmPair{}, ErrAdvisoryPatternNotAdmitted
	}
	return storage.RecordMemoryLessonArmPair{
		EpisodeID:          episodeID,
		GateName:           decision.Gate,
		ArtifactRevisionID: artifactRevisionID,
		Clean: storage.MemoryLessonArm{
			AttemptNumber: cleanAttempt, Rung: cleanRung,
		},
		Exposed: storage.MemoryLessonArm{
			AttemptNumber: exposedAttempt, Rung: exposedRung,
		},
		InheritedEditsDigestSHA256:         inheritedEditsDigestSHA256,
		InheritedFailureOutputDigestSHA256: inheritedFailureOutputDigestSHA256,
		IdempotencyKey:                     idempotencyKey,
	}, nil
}
