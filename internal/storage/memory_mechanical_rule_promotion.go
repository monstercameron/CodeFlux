// Package storage: MEM-015, routing a candidate mechanical rule through §31
// "Mechanical-Rule Governance" -- promotion route ① of MEM-056's ladder
// (memory_promotion_ladder.go), declared there as PromotionByMechanising
// but, until this file, never implemented: "the observation becomes a
// checkable predicate, runs in warn mode, and its false-positive rate is
// measured."
//
// ONE PROMOTION PATH, NOT TWO. §31 already gives every mechanical rule its
// governance at the domain layer: domain.MechanicalRuleContent.Validate
// (internal/domain/memory_new_kinds.go, MEM-051) refuses `enforce` mode
// unless MayEnforce()'s replay-count and false-positive-rate bar clears,
// and that is the ONLY threshold check this file uses -- it is not
// reimplemented here, moved here, or loosened here. This file adds exactly
// two things the domain layer cannot: (1) a mint path that can only ever
// construct a mechanical rule at Mode: warn, so a candidate cannot be born
// at enforce no matter what its caller-supplied replay counters already
// say (the domain layer alone would allow a caller to hand it counters
// that already clear the bar and mint stright to enforce -- this file's
// candidate type has no Mode field at all, so that request cannot even be
// expressed); and (2) a single, shared entry point for turning ANY
// finder's measured false-positive evidence -- PIPE-105's swallowed-error
// and boundary finders, PIPE-130/PIPE-130a's mutation-score calibration,
// or any later one -- into that mint, so a second finder never needs its
// own bespoke promotion code. PIPE-105 and PIPE-130a's own doc comments in
// TODOS.md already name this: "the *methodology* is shared with PIPE-105 --
// labelled fixture population, per-case failure, tallied rates" while "the
// *execution harness* cannot be" (each finder measures its own way); this
// file is where those tallies land once measured, all through the same
// two functions.
package storage

import (
	"context"
	"errors"

	"codeflux.dev/codeflux/internal/domain"
)

// MechanicalRuleReplayResult is what running a candidate predicate against
// one accepted historical revision found. Fired true on an accepted
// revision is, by definition, a false positive: the revision was already
// accepted, so an objection to it is the rule being wrong rather than the
// revision being wrong.
type MechanicalRuleReplayResult struct {
	Revision string
	Fired    bool
}

// MechanicalRuleCandidate is what route ① needs from a caller. Deliberately
// carries NO Mode field: there is no way to ask this type for an
// enforce-mode rule, which is what makes "cannot be born at enforce" a
// property of the type rather than a check that could be forgotten.
type MechanicalRuleCandidate struct {
	Repository        domain.RepositoryID
	PredicateKind     string
	PredicateJSON     string
	StatementRedacted string
	Binding           domain.RevisionBinding
	// Replay is the labelled fixture population's per-case results --
	// PIPE-105's and PIPE-130/PIPE-130a's own described methodology,
	// tallied here rather than by a second measurement mechanism.
	Replay []MechanicalRuleReplayResult
}

// falsePositiveCount tallies how many replayed accepted revisions the
// candidate predicate fired on.
func (candidate MechanicalRuleCandidate) falsePositiveCount() int {
	count := 0
	for _, result := range candidate.Replay {
		if result.Fired {
			count++
		}
	}
	return count
}

// PromoteHypothesisByMechanising is route ①, end to end: a hypothesis
// becomes a mechanical rule, always minted at warn, carrying the replay
// count and false-positive count its candidate's Replay measured.
//
// Mirrors PromoteHypothesisByReproduction (route ②) deliberately -- same
// attempt-ledger bookkeeping, same single mint entry point
// (MintMemoryCandidateThroughPipeline), same derived-from lineage edge --
// so a reader who already understands one route recognises the other.
func (repositories *Repositories) PromoteHypothesisByMechanising(
	ctx context.Context,
	episode Episode,
	hypothesisID domain.MemoryArtifactID,
	candidate MechanicalRuleCandidate,
) (MintMemoryOutcome, error) {
	if hypothesisID.IsZero() {
		return MintMemoryOutcome{}, errors.New("hypothesis artifact ID must not be empty")
	}
	exposures, err := repositories.countHypothesisExposures(ctx, hypothesisID)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	record := func(outcome MemoryPromotionOutcome, reason string, successor *domain.MemoryArtifactID) error {
		return repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
			ArtifactID: hypothesisID, Route: PromotionByMechanising, Outcome: outcome,
			ReasonRedacted: reason, PromotedToArtifactID: successor,
			ExposureCountAtAttempt: exposures,
			IdempotencyKey:         "mechanise:" + episode.ID.String(),
		})
	}

	// ALWAYS warn. §31: "New rules default to warn." A caller cannot ask
	// this call for anything else -- MechanicalRuleCandidate has no Mode
	// field -- so this line is the only place Mode is ever set for a
	// newly-born rule.
	content, err := domain.NewMechanicalRuleMemoryContent(domain.MechanicalRuleContent{
		Repository: candidate.Repository, PredicateKind: candidate.PredicateKind,
		PredicateJSON: candidate.PredicateJSON, StatementRedacted: candidate.StatementRedacted,
		Mode:                    domain.MechanicalRuleModeWarn,
		ReplayAcceptedRevisions: len(candidate.Replay),
		FalsePositiveCount:      candidate.falsePositiveCount(),
		Binding:                 candidate.Binding,
	})
	if err != nil {
		if recordErr := record(PromotionNotApplicable,
			"the observation does not carry the fields a mechanical rule requires: "+err.Error(), nil); recordErr != nil {
			return MintMemoryOutcome{}, recordErr
		}
		return MintMemoryOutcome{Refused: true}, nil
	}

	minted, err := repositories.MintMemoryCandidateThroughPipeline(ctx, MintMemoryCandidate{
		Episode: episode, Content: content,
		DeterministicSeed: "promote-mechanise:" + hypothesisID.String(),
	})
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	if minted.Refused {
		if err := record(PromotionRefused,
			"the mint pipeline refused the successor at the "+string(minted.Gate)+" gate", nil); err != nil {
			return MintMemoryOutcome{}, err
		}
		return minted, nil
	}
	successor := minted.Upsert.ArtifactID
	if err := repositories.RecordMemoryArtifactDerivedFrom(ctx, successor, hypothesisID); err != nil {
		return MintMemoryOutcome{}, err
	}
	if err := record(PromotionPromoted,
		"the observation was mechanised into a checkable predicate, minted at warn", &successor); err != nil {
		return MintMemoryOutcome{}, err
	}
	return minted, nil
}

// ErrMechanicalRuleEnforceHeldBack classifies AdvanceMechanicalRuleToEnforce's
// refusal, so a caller can branch on it rather than parse message text.
var ErrMechanicalRuleEnforceHeldBack = errors.New(
	"memory mechanical rule: replay evidence does not yet clear the bar for enforce mode")

// AdvanceMechanicalRuleToEnforce is the only place production code may ask
// a mechanical rule to leave warn mode. It changes nothing about §31's
// bar: domain.MechanicalRuleContent.MayEnforce (MEM-051) is the single
// threshold this file or any caller of it may ever consult, so a rule
// whose replay evidence does not clear it -- not enough replays, or any
// accepted revision fired -- is held back at warn, and that governance
// lives in exactly one place rather than being re-derived here.
func AdvanceMechanicalRuleToEnforce(rule domain.MechanicalRuleContent) (domain.MechanicalRuleContent, error) {
	if !rule.MayEnforce() {
		return domain.MechanicalRuleContent{}, ErrMechanicalRuleEnforceHeldBack
	}
	rule.Mode = domain.MechanicalRuleModeEnforce
	// rule.Validate(), not domain.NewMechanicalRuleMemoryContent(rule): the
	// latter builds a MemoryArtifactContent for MINTING, which
	// PromoteHypothesisByMechanising already owns as the one call site for
	// this file's package doc comment ("ONE PROMOTION PATH, NOT TWO") to
	// mean anything. This function only needs the same internal-consistency
	// check Validate already runs, not a second mintable value.
	if err := rule.Validate(); err != nil {
		return domain.MechanicalRuleContent{}, err
	}
	return rule, nil
}
