package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-014. §31 Regression Cases: "A failure becomes a regression case only
// when it has: a reproducible input; a stable or versioned oracle; a
// demonstrated failure; an expected outcome." This file proves the
// four-way distinction: exactly the all-present combination promotes, and
// every other combination -- fifteen of sixteen -- stores an observation
// naming precisely what was missing.

// completeFindingRegressionEvidence returns evidence satisfying all four
// §31 preconditions, built from a real promotionFixture's real evidence
// row (mustPromotionEvidence), so "demonstrated failure" really does
// reference something the storage layer round-trips rather than an
// in-memory-only placeholder.
func completeFindingRegressionEvidence(fixture *promotionFixture) FindingRegressionEvidence {
	return FindingRegressionEvidence{
		ReproducibleInput:   "an empty string on standard input",
		Oracle:              "the process exits 0 and prints nothing",
		DemonstratedFailure: fixture.evidenceID,
		ExpectedOutcome:     "must exit 0 and print nothing for empty input",
	}
}

// TestMEM014_SixteenPreconditionCombinationsPromoteOnlyWhenAllFourArePresent
// is the ticket's own test: table-driven over all 2^4 combinations of the
// four §31 preconditions. Exactly the all-present case promotes to a
// regression case; the other fifteen store an observation, each recording
// which precondition(s) were absent.
func TestMEM014_SixteenPreconditionCombinationsPromoteOnlyWhenAllFourArePresent(t *testing.T) {
	ctx := t.Context()

	for mask := 0; mask < 16; mask++ {
		mask := mask
		hasInput := mask&1 != 0
		hasOracle := mask&2 != 0
		hasFailure := mask&4 != 0
		hasOutcome := mask&8 != 0

		t.Run(bitmaskName(hasInput, hasOracle, hasFailure, hasOutcome), func(t *testing.T) {
			fixture := newPromotionFixture(t, 9600+mask)
			evidence := completeFindingRegressionEvidence(fixture)
			var wantMissing []RegressionCasePrecondition
			if !hasInput {
				evidence.ReproducibleInput = ""
				wantMissing = append(wantMissing, RegressionCasePreconditionReproducibleInput)
			}
			if !hasOracle {
				evidence.Oracle = ""
				wantMissing = append(wantMissing, RegressionCasePreconditionStableOracle)
			}
			if !hasFailure {
				evidence.DemonstratedFailure = domain.EvidenceID{}
				wantMissing = append(wantMissing, RegressionCasePreconditionDemonstratedFailure)
			}
			if !hasOutcome {
				evidence.ExpectedOutcome = ""
				wantMissing = append(wantMissing, RegressionCasePreconditionExpectedOutcome)
			}

			outcome, err := fixture.repositories.PromoteFindingToRegressionCaseOrObservation(ctx,
				PromoteFindingToRegressionCase{
					Episode:                  fixture.episode,
					FindingObligationID:      "ADV-mem014-mask-" + bitmaskName(hasInput, hasOracle, hasFailure, hasOutcome),
					FindingStatementRedacted: "The parser mishandles an empty input in a way nothing currently checks.",
					Evidence:                 evidence,
					Classification:           domain.RegressionClassificationSemantic,
					Binding:                  domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
				})
			if err != nil {
				t.Fatalf("mask=%04b: %v", mask, err)
			}
			if len(wantMissing) != len(outcome.Missing) {
				t.Fatalf("mask=%04b: missing = %v, want %v", mask, outcome.Missing, wantMissing)
			}
			for index, want := range wantMissing {
				if outcome.Missing[index] != want {
					t.Fatalf("mask=%04b: missing = %v, want %v", mask, outcome.Missing, wantMissing)
				}
			}

			if mask == 15 {
				// The ONE combination (all four present) that must promote.
				if !outcome.Promoted {
					t.Fatalf("mask=%04b: all four preconditions present but not promoted (mint=%#v)", mask, outcome.Mint)
				}
				if outcome.Mint.Content.Kind != domain.MemoryArtifactKindAcceptedRegressionCase {
					t.Fatalf("mask=%04b: minted kind = %q, want accepted-regression-case", mask, outcome.Mint.Content.Kind)
				}
				return
			}
			// Every other combination -- fifteen of sixteen -- must NOT promote,
			// and must store an observation instead.
			if outcome.Promoted {
				t.Fatalf("mask=%04b: promoted with a missing precondition %v", mask, outcome.Missing)
			}
			if outcome.Mint.Refused {
				t.Fatalf("mask=%04b: the observation fallback was refused: %#v", mask, outcome.Mint)
			}
			if outcome.Mint.Content.Kind != domain.MemoryArtifactKindObservationHypothesis {
				t.Fatalf("mask=%04b: minted kind = %q, want observation-hypothesis", mask, outcome.Mint.Content.Kind)
			}
		})
	}
}

func bitmaskName(hasInput, hasOracle, hasFailure, hasOutcome bool) string {
	name := func(present bool, label string) string {
		if present {
			return label
		}
		return "no-" + label
	}
	return strings.Join([]string{
		name(hasInput, "input"), name(hasOracle, "oracle"),
		name(hasFailure, "failure"), name(hasOutcome, "outcome"),
	}, "_")
}

// TestMEM014_APromotedRegressionCaseReproducesItsDemonstratedFailure proves
// the promoted artifact is not a paraphrase: read back from real SQLite, it
// carries exactly the reproducible input, oracle, expected outcome, and
// demonstrated-failure evidence reference it was given, so a later reader
// can actually reproduce the failure rather than trust a summary of it.
func TestMEM014_APromotedRegressionCaseReproducesItsDemonstratedFailure(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9700)
	evidence := completeFindingRegressionEvidence(fixture)

	outcome, err := fixture.repositories.PromoteFindingToRegressionCaseOrObservation(ctx,
		PromoteFindingToRegressionCase{
			Episode:                  fixture.episode,
			FindingObligationID:      "ADV-mem014-reproduces",
			FindingStatementRedacted: "The parser mishandles an empty input.",
			Evidence:                 evidence,
			Classification:           domain.RegressionClassificationSemantic,
			Binding:                  domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
		})
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Promoted {
		t.Fatalf("outcome = %#v, want a promoted regression case", outcome)
	}

	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, outcome.Mint.Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	regression := revision.Content.AcceptedRegressionCase
	if regression == nil {
		t.Fatalf("revision content = %#v, want an accepted-regression-case payload", revision.Content)
	}
	if regression.ReproducibleInput != evidence.ReproducibleInput {
		t.Errorf("reproducible input = %q, want %q", regression.ReproducibleInput, evidence.ReproducibleInput)
	}
	if regression.Oracle != evidence.Oracle {
		t.Errorf("oracle = %q, want %q", regression.Oracle, evidence.Oracle)
	}
	if regression.ExpectedOutcome != evidence.ExpectedOutcome {
		t.Errorf("expected outcome = %q, want %q", regression.ExpectedOutcome, evidence.ExpectedOutcome)
	}
	if regression.DemonstratedFailure != evidence.DemonstratedFailure {
		t.Errorf("demonstrated failure = %v, want %v", regression.DemonstratedFailure, evidence.DemonstratedFailure)
	}
}

// TestMEM014_MissingFindingObligationIDIsRefused proves the admission
// check: a caller that cannot name which PIPE-096 finding this is about
// gets a typed error rather than a silently-minted, untraceable artifact.
func TestMEM014_MissingFindingObligationIDIsRefused(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9710)
	_, err := fixture.repositories.PromoteFindingToRegressionCaseOrObservation(ctx,
		PromoteFindingToRegressionCase{
			Episode:                  fixture.episode,
			FindingStatementRedacted: "The parser mishandles an empty input.",
			Evidence:                 completeFindingRegressionEvidence(fixture),
			Classification:           domain.RegressionClassificationSemantic,
			Binding:                  domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
		})
	if err == nil {
		t.Fatal("a finding with no obligation ID was accepted")
	}
}
