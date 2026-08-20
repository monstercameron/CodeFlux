// Package storage: promotion route ④ and the top of the maturity lattice
// (MEM-067, docs/memory-subsystem.md §4.13, §4.5).
//
// THE ONE DISTINCTION THIS FILE EXISTS TO ENFORCE.
//
//	validated                 -- earned authority. The claim is supported.
//	preferred-for-experiment  -- earned authority AND outperformed the
//	                             alternatives. The claim is supported AND
//	                             using it demonstrably went better.
//
// Those are different questions and only the second is about effectiveness.
// Nothing here may consult evidence count, confirmation count, or corroboration
// breadth, because wiring any of them to this transition makes "confirmed
// often" quietly mean "better" -- and then the top of the lattice stops meaning
// anything, since the most-confirmed memory is usually just the oldest one.
//
// MEM-067's deliverable needs authorised paid runs to produce the pairs. This
// is the decision rule those pairs feed, written first on purpose: a promotion
// bar authored while looking at the first experiment's results is a bar fitted
// to that experiment.
package storage

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// ExperimentPromotionRefusal says why route ④ did not promote.
type ExperimentPromotionRefusal string

const (
	// ExperimentRefusedNotValidated: only an artifact that already earned
	// authority can be asked whether it also outperformed. Asking the question
	// of a candidate would let effectiveness substitute for truth.
	ExperimentRefusedNotValidated ExperimentPromotionRefusal = "not-validated"
	// ExperimentRefusedNoReading: the cohort measured nothing.
	ExperimentRefusedNoReading ExperimentPromotionRefusal = "nothing-measured"
	// ExperimentRefusedIntervalTooWide: measured, but not tightly enough to act.
	ExperimentRefusedIntervalTooWide ExperimentPromotionRefusal = "interval-too-wide"
	// ExperimentRefusedNoEffect: measured tightly, and the interval contains
	// no-effect. A precise measurement of nothing.
	ExperimentRefusedNoEffect ExperimentPromotionRefusal = "no-effect"
	// ExperimentRefusedWrongDirection: measured tightly, and the exposed arm
	// did WORSE. Recorded as its own reason rather than folded into no-effect,
	// because it is the one outcome that should also demote.
	ExperimentRefusedWrongDirection ExperimentPromotionRefusal = "exposed-arm-did-worse"
	// ExperimentRefusedTooManyVoids: more pairs were voided than kept, so
	// whatever the survivors say, the experiment was not run under control.
	ExperimentRefusedTooManyVoids ExperimentPromotionRefusal = "most-pairs-voided"
)

// MaximumVoidedShareForAnExperiment is how much of a cohort may be voided
// before the surviving pairs stop being an experiment.
//
// Half. Not because half is a natural constant, but because past it the
// surviving pairs are a filtered subset chosen by whatever caused the voids,
// and a result computed on them is a result about that cause.
const MaximumVoidedShareForAnExperiment = 0.5

// ExperimentPromotionVerdict is route ④'s answer.
type ExperimentPromotionVerdict struct {
	// Promote is true only when every condition held.
	Promote bool
	// Demote is true when the artifact currently sits at
	// preferred-for-experiment and the evidence no longer supports it. Separate
	// from !Promote, because "not shown to be better" and "shown to be worse"
	// are different findings and only the second takes something away.
	Demote  bool
	Refusal ExperimentPromotionRefusal
	Reason  string
	// Reading is the measurement the verdict was drawn from, so the decision is
	// auditable against the number rather than only against its conclusion.
	Reading MemoryEfficacyReading
}

// JudgeExperimentPromotion decides route ④ from one cohort report.
//
// The yield is the measure it reads, and the choice matters: yield is "did the
// work get accepted", which is the outcome the harness exists to produce. Cost
// and attempts are reported by MEM-066 and deliberately do NOT drive this --
// a memory that made runs cheaper while accepting less often has not
// outperformed anything, and letting a cost saving promote it would put the
// system's own convenience above its output.
func JudgeExperimentPromotion(
	current domain.MaturityState,
	report MemoryEfficacyCohortReport,
	cleanArmYield float64,
) ExperimentPromotionVerdict {
	verdict := ExperimentPromotionVerdict{Reading: report.Yield}
	atTheTop := current == domain.MaturityStatePreferredForExperiment

	if current != domain.MaturityStateValidated && !atTheTop {
		verdict.Refusal = ExperimentRefusedNotValidated
		verdict.Reason = fmt.Sprintf(
			"an artifact at %q has not earned authority, so whether it also outperformed is not yet a question", current)
		return verdict
	}
	if report.Considered > 0 &&
		float64(report.Voided)/float64(report.Considered) > MaximumVoidedShareForAnExperiment {
		verdict.Refusal = ExperimentRefusedTooManyVoids
		verdict.Reason = fmt.Sprintf(
			"%d of %d pairs were voided, so the survivors are a subset chosen by whatever voided the rest",
			report.Voided, report.Considered)
		verdict.Demote = atTheTop
		return verdict
	}
	if !report.Yield.Measured {
		verdict.Refusal = ExperimentRefusedNoReading
		verdict.Reason = "no comparable pairs, so nothing has been measured"
		return verdict
	}
	if !report.Yield.IsActionable() {
		verdict.Refusal = ExperimentRefusedIntervalTooWide
		verdict.Reason = fmt.Sprintf(
			"the yield is somewhere in a %.0f-point range over %d pairs, which supports no action",
			report.Yield.IntervalWidth()*100, report.Yield.Pairs)
		return verdict
	}
	if !report.Yield.ExcludesNoEffect(cleanArmYield) {
		verdict.Refusal = ExperimentRefusedNoEffect
		verdict.Reason = fmt.Sprintf(
			"the exposed yield interval [%.2f, %.2f] contains the clean arm's %.2f",
			report.Yield.LowerBound, report.Yield.UpperBound, cleanArmYield)
		return verdict
	}
	if report.Yield.UpperBound < cleanArmYield {
		verdict.Refusal = ExperimentRefusedWrongDirection
		verdict.Reason = fmt.Sprintf(
			"the exposed arm accepted less often than the clean arm (%.2f against %.2f)",
			report.Yield.Value, cleanArmYield)
		// This is the finding that takes something away: an artifact sitting at
		// the top of the lattice on an effect that has since reversed must come
		// down, and staying is not a neutral default.
		verdict.Demote = atTheTop
		return verdict
	}
	if atTheTop {
		// Already there and still earning it. Not a promotion.
		verdict.Reason = "the effect still holds, so it stays"
		return verdict
	}
	verdict.Promote = true
	verdict.Reason = fmt.Sprintf(
		"the exposed arm accepted %.2f against the clean arm's %.2f over %d comparable pairs",
		report.Yield.Value, cleanArmYield, report.Yield.Pairs)
	return verdict
}

// ApplyExperimentPromotion records route ④'s verdict and moves the artifact.
//
// The attempt is recorded WHATEVER the verdict, including a refusal, because
// route ⑤'s expiry has to be able to tell "the experiment ran and it did not
// outperform" from "nobody ran the experiment". Those are opposite findings and
// only the first is a fact about the memory.
func (repositories *Repositories) ApplyExperimentPromotion(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	revisionID domain.MemoryArtifactRevisionID,
	verdict ExperimentPromotionVerdict,
	exposureCount int,
	idempotencyKey string,
) error {
	if artifactID.IsZero() || revisionID.IsZero() {
		return errors.New("an experiment promotion names its artifact and revision")
	}
	if idempotencyKey == "" {
		return errors.New("an experiment promotion carries an idempotency key")
	}
	outcome := PromotionRefused
	var successor *domain.MemoryArtifactID
	switch {
	case verdict.Promote:
		outcome = PromotionPromoted
		// Route ④ moves the artifact rather than minting a successor -- the
		// claim did not change, only what is known about using it -- so the
		// attempt names the artifact itself.
		successor = &artifactID
	case verdict.Refusal == ExperimentRefusedNoReading ||
		verdict.Refusal == ExperimentRefusedIntervalTooWide:
		// The route did not conclude. Recording this as a refusal would count
		// an unrun experiment against the memory.
		outcome = PromotionInconclusive
	case verdict.Refusal == ExperimentRefusedNotValidated:
		outcome = PromotionNotApplicable
	}
	if err := repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: artifactID, Route: PromotionByExperiment, Outcome: outcome,
		ReasonRedacted: verdict.Reason, PromotedToArtifactID: successor,
		ExposureCountAtAttempt: exposureCount, IdempotencyKey: idempotencyKey,
	}); err != nil {
		return err
	}

	switch {
	case verdict.Promote:
		// No reason kind. The vocabulary classifies why a revision was
		// INVALIDATED, and promotion to the top of the lattice is not a failure
		// -- the same reason the candidate-to-validated promotion leaves it
		// empty.
		return repositories.transitionForExperiment(ctx, revisionID,
			domain.MaturityStateValidated, domain.MaturityStatePreferredForExperiment,
			"", verdict.Reason, idempotencyKey)
	case verdict.Demote:
		// `lesson-arm-worse` is exactly this and already exists: the exposed arm
		// did worse than the clean one. It is an effectiveness verdict, and the
		// demotion stops at `validated` rather than continuing to quarantine,
		// because nothing here says the claim is untrue.
		return repositories.transitionForExperiment(ctx, revisionID,
			domain.MaturityStatePreferredForExperiment, domain.MaturityStateValidated,
			MemoryArtifactInvalidationReasonLessonArmWorse, verdict.Reason, idempotencyKey)
	default:
		return nil
	}
}

func (repositories *Repositories) transitionForExperiment(
	ctx context.Context,
	revisionID domain.MemoryArtifactRevisionID,
	from, to domain.MaturityState,
	reasonKind MemoryArtifactInvalidationReasonKind,
	reason string,
	idempotencyKey string,
) error {
	_, err := repositories.TransitionMemoryArtifactMaturity(ctx, TransitionMemoryArtifactMaturity{
		RevisionID: revisionID, From: from, To: to,
		// No counterexample, ever. This transition is about EFFECTIVENESS, and
		// a counterexample is evidence about TRUTH. Attaching one would be the
		// category error this whole file guards against, expressed in the
		// schema -- and it would make an artifact that merely underperformed
		// look like one that was refuted.
		ReasonKind:     reasonKind,
		DetailRedacted: reason,
		IdempotencyKey: "experiment-" + idempotencyKey,
	})
	return err
}
