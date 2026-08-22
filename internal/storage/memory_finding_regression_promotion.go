// Package storage: MEM-014, the four-way regression-case promotion test.
//
// §31 "Regression Cases" states the whole rule this file implements: "A
// failure becomes a regression case only when it has: a reproducible input;
// a stable or versioned oracle; a demonstrated failure; an expected outcome.
// An alleged anti-pattern without a reproducible failing case is stored
// only as an observation." PIPE-096 gives a finding a stable proof-
// obligation identity that survives its own attempt in principle
// (findingObligationID, internal/coordinator/agent_adversarial_review.go);
// this file is where such a finding, once a caller can supply the four
// preconditions, is either promoted into domain.AcceptedRegressionCaseContent
// or, missing any one of the four, stored as a domain.ObservationHypothesisContent
// instead -- recording precisely which precondition was absent, because
// "some of the four" and "which one" are different findings and only the
// second is auditable.
//
// THIS DOES NOT BUILD A SECOND MINT PATH. Both outcomes route through the
// same repositories.MintMemoryCandidateThroughPipeline (MEM-055) that
// PromoteHypothesisByReproduction (memory_promotion_ladder.go, MEM-056
// route ②) already uses for the identical successor kind. Reuse rather
// than reinvention is deliberate: a second entry point into the mint
// pipeline is exactly the duplication this session's own instructions warn
// against.
//
// Every one of the four preconditions is caller-attested, the same
// limitation every other admission gate in this subsystem carries
// (memory_candidacy_funnel.go's MemoryCandidacyObservation doc comment
// states it plainly: this file trusts none of its own inputs more than the
// caller earned them). What this file guarantees is that a truthfully
// described finding cannot be promoted past the four-way test, not that
// every caller is honest about what it demonstrated.
package storage

import (
	"context"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// RegressionCasePrecondition names one of §31's four regression-case
// requirements. Declared as its own type, rather than four bare bools with
// no shared vocabulary, so a caller reporting "which one was absent" names
// it the same way every other caller does.
type RegressionCasePrecondition string

const (
	// RegressionCasePreconditionReproducibleInput is §31's "a reproducible input".
	RegressionCasePreconditionReproducibleInput RegressionCasePrecondition = "reproducible-input"
	// RegressionCasePreconditionStableOracle is §31's "a stable or versioned oracle".
	RegressionCasePreconditionStableOracle RegressionCasePrecondition = "stable-oracle"
	// RegressionCasePreconditionDemonstratedFailure is §31's "a demonstrated
	// failure" -- referenced by an domain.EvidenceID, never by prose, matching
	// domain.AcceptedRegressionCaseContent's own DemonstratedFailure field.
	RegressionCasePreconditionDemonstratedFailure RegressionCasePrecondition = "demonstrated-failure"
	// RegressionCasePreconditionExpectedOutcome is §31's "an expected outcome".
	RegressionCasePreconditionExpectedOutcome RegressionCasePrecondition = "expected-outcome"
)

// AllRegressionCasePreconditions is every declared precondition, in the
// fixed order MissingPreconditions reports them, so two callers (and two
// test cases) never disagree about ordering.
func AllRegressionCasePreconditions() []RegressionCasePrecondition {
	return []RegressionCasePrecondition{
		RegressionCasePreconditionReproducibleInput,
		RegressionCasePreconditionStableOracle,
		RegressionCasePreconditionDemonstratedFailure,
		RegressionCasePreconditionExpectedOutcome,
	}
}

// FindingRegressionEvidence is what a caller has established about one
// PIPE-096 finding by the time it asks this file to decide its fate. Field
// for field, this is exactly what domain.AcceptedRegressionCaseContent
// requires -- deliberately, since this file's whole job is deciding whether
// that content type's four required fields are all populated before ever
// constructing one.
type FindingRegressionEvidence struct {
	// ReproducibleInput is §31's first precondition: the input a later run
	// can replay verbatim.
	ReproducibleInput string
	// Oracle is §31's second: what a replay checks the input against.
	Oracle string
	// DemonstratedFailure is §31's third, checkable rather than asserted: a
	// reference to the evidence row that recorded the failure actually
	// happening. The IsZero value means "not demonstrated" -- there is no
	// valid placeholder ID standing in for a failure nobody observed.
	DemonstratedFailure domain.EvidenceID
	// ExpectedOutcome is §31's fourth: what the program should have done
	// instead, which is exactly the field MEM-053's gate-failure capture
	// (memory_gate_failure_capture.go) documents as the one nobody knows
	// until a person says so.
	ExpectedOutcome string
}

// MissingPreconditions reports every §31 precondition evidence does not
// satisfy, in AllRegressionCasePreconditions order. An empty result means
// all four are present -- the only case §31 permits promoting to a
// regression case.
func (evidence FindingRegressionEvidence) MissingPreconditions() []RegressionCasePrecondition {
	var missing []RegressionCasePrecondition
	if strings.TrimSpace(evidence.ReproducibleInput) == "" {
		missing = append(missing, RegressionCasePreconditionReproducibleInput)
	}
	if strings.TrimSpace(evidence.Oracle) == "" {
		missing = append(missing, RegressionCasePreconditionStableOracle)
	}
	if evidence.DemonstratedFailure.IsZero() {
		missing = append(missing, RegressionCasePreconditionDemonstratedFailure)
	}
	if strings.TrimSpace(evidence.ExpectedOutcome) == "" {
		missing = append(missing, RegressionCasePreconditionExpectedOutcome)
	}
	return missing
}

// Complete reports whether every §31 precondition is satisfied -- the exact
// condition under which MEM-014 promotes to a regression case rather than
// storing an observation.
func (evidence FindingRegressionEvidence) Complete() bool {
	return len(evidence.MissingPreconditions()) == 0
}

// PromoteFindingToRegressionCase declares one PIPE-096 finding's attempt to
// become a regression case (or, failing that, an observation).
type PromoteFindingToRegressionCase struct {
	Episode Episode
	// FindingObligationID is PIPE-096's stable proof-obligation identity
	// (findingObligationID in agent_adversarial_review.go), which is what
	// lets the same underlying finding, raised again on a later attempt or
	// run, resolve to the same deterministic mint seed rather than minting
	// a fresh artifact per occurrence.
	FindingObligationID string
	// FindingStatementRedacted renders the finding as a claim a later run
	// could recognise. Used as the observation's statement when any
	// precondition is absent; required either way, because a regression
	// case minted from a caller that could not describe its own finding
	// would be exactly the "prose that has to be believed" §31 warns
	// against for a weaker tier.
	FindingStatementRedacted string
	Evidence                 FindingRegressionEvidence
	Classification           domain.RegressionClassification
	Binding                  domain.RevisionBinding
	// HeadRevision is forwarded to the mint pipeline's staleness gate (Q5);
	// empty means unknown and skips it, matching MintMemoryCandidate's own
	// documented default.
	HeadRevision string
}

func (input PromoteFindingToRegressionCase) validate() error {
	switch {
	case input.Episode.ID.IsZero():
		return errors.New("a finding regression promotion must name its episode")
	case strings.TrimSpace(input.FindingObligationID) == "":
		return errors.New("a finding regression promotion must carry the PIPE-096 finding's obligation ID")
	case strings.TrimSpace(input.FindingStatementRedacted) == "":
		return errors.New("a finding regression promotion must carry a redacted statement of the finding")
	default:
		return nil
	}
}

// FindingRegressionPromotionOutcome is what PromoteFindingToRegressionCase
// decided and did.
type FindingRegressionPromotionOutcome struct {
	// Promoted is true only when every §31 precondition was present and the
	// mint pipeline accepted the resulting regression case. Missing is
	// always empty when Promoted is true, and always non-empty when it is
	// false and Mint.Refused is false (a stored observation).
	Promoted bool
	Missing  []RegressionCasePrecondition
	Mint     MintMemoryOutcome
}

// PromoteFindingToRegressionCaseOrObservation applies MEM-014: if
// input.Evidence.Complete(), it mints a domain.AcceptedRegressionCaseContent;
// otherwise it mints a domain.ObservationHypothesisContent carrying the
// finding's own statement, and the outcome names exactly which
// precondition(s) were absent. Either way, minting goes through
// repositories.MintMemoryCandidateThroughPipeline -- the one mint entry
// point this file shares with every other extractor, including
// PromoteHypothesisByReproduction next to it.
func (repositories *Repositories) PromoteFindingToRegressionCaseOrObservation(
	ctx context.Context,
	input PromoteFindingToRegressionCase,
) (FindingRegressionPromotionOutcome, error) {
	if err := input.validate(); err != nil {
		return FindingRegressionPromotionOutcome{}, err
	}
	missing := input.Evidence.MissingPreconditions()
	seed := "finding-observation:" + input.FindingObligationID
	var (
		content domain.MemoryArtifactContent
		err     error
	)
	if len(missing) == 0 {
		seed = "finding-regression-case:" + input.FindingObligationID
		content, err = domain.NewAcceptedRegressionCaseMemoryContent(domain.AcceptedRegressionCaseContent{
			Repository:          input.Episode.RepositoryID,
			Classification:      input.Classification,
			ReproducibleInput:   input.Evidence.ReproducibleInput,
			Oracle:              input.Evidence.Oracle,
			DemonstratedFailure: input.Evidence.DemonstratedFailure,
			ExpectedOutcome:     input.Evidence.ExpectedOutcome,
			Binding:             input.Binding,
		})
	} else {
		var hypothesis domain.ObservationHypothesisContent
		hypothesis, err = domain.NewObservationHypothesisContent(
			input.Episode.RepositoryID, input.FindingStatementRedacted)
		if err == nil {
			content, err = domain.NewObservationHypothesisMemoryContent(hypothesis)
		}
	}
	if err != nil {
		return FindingRegressionPromotionOutcome{}, err
	}
	mint, err := repositories.MintMemoryCandidateThroughPipeline(ctx, MintMemoryCandidate{
		Episode: input.Episode, Content: content,
		DeterministicSeed: seed, HeadRevision: input.HeadRevision,
	})
	if err != nil {
		return FindingRegressionPromotionOutcome{}, err
	}
	return FindingRegressionPromotionOutcome{
		Promoted: len(missing) == 0 && !mint.Refused,
		Missing:  missing,
		Mint:     mint,
	}, nil
}
