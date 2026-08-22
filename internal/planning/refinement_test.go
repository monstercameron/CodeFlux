package planning

import (
	"errors"
	"testing"
)

func activeObligation(id string) Obligation {
	return Obligation{ID: id, Claim: ClaimIntent, Statement: "statement for " + id,
		Authority: AuthorityUser, SourceNodeID: "node-intent", State: ObligationActive}
}

// TestPIPE139cq_MissingObligationIsRefused is the MISSING fixture: an
// upstream obligation nothing downstream addresses at all.
func TestPIPE139cq_MissingObligationIsRefused(t *testing.T) {
	upstream := []Obligation{activeObligation("o-1")}
	err := ValidateMonotonicRefinement(upstream, nil)
	var missing *MissingObligationError
	if !errors.As(err, &missing) || missing.ObligationID != "o-1" {
		t.Fatalf("expected *MissingObligationError for o-1, got %v (%T)", err, err)
	}
}

// TestPIPE139cq_ContradictedObligationIsRefused is the CONTRADICTED
// fixture: a downstream artifact asserts the opposite of the obligation.
func TestPIPE139cq_ContradictedObligationIsRefused(t *testing.T) {
	upstream := []Obligation{activeObligation("o-1")}
	claims := []RefinementClaim{
		{ArtifactID: "artifact-a", ObligationID: "o-1", Contradicts: true, Resolution: "negated by design change"},
	}
	err := ValidateMonotonicRefinement(upstream, claims)
	var contradicted *ContradictedObligationError
	if !errors.As(err, &contradicted) || contradicted.ObligationID != "o-1" || contradicted.ArtifactID != "artifact-a" {
		t.Fatalf("expected *ContradictedObligationError for artifact-a/o-1, got %v (%T)", err, err)
	}
}

// TestPIPE139cq_DuplicatedObligationIsRefused is the DUPLICATED fixture:
// two different artifacts both claim ownership of the same obligation.
func TestPIPE139cq_DuplicatedObligationIsRefused(t *testing.T) {
	upstream := []Obligation{activeObligation("o-1")}
	claims := []RefinementClaim{
		{ArtifactID: "artifact-a", ObligationID: "o-1", Resolution: "preserved unchanged"},
		{ArtifactID: "artifact-b", ObligationID: "o-1", Resolution: "also claims to preserve it"},
	}
	err := ValidateMonotonicRefinement(upstream, claims)
	var duplicated *DuplicatedObligationError
	if !errors.As(err, &duplicated) || duplicated.ObligationID != "o-1" {
		t.Fatalf("expected *DuplicatedObligationError for o-1, got %v (%T)", err, err)
	}
	if len(duplicated.ArtifactIDs) != 2 {
		t.Fatalf("expected both claiming artifacts named, got %v", duplicated.ArtifactIDs)
	}
}

// TestPIPE139cq_UntraceableObligationIsRefused is the UNTRACEABLE fixture:
// a claim names an obligation with no provenance back to an upstream
// source -- it is simply absent from the frontier this step was given.
func TestPIPE139cq_UntraceableObligationIsRefused(t *testing.T) {
	upstream := []Obligation{activeObligation("o-1")}
	claims := []RefinementClaim{
		{ArtifactID: "artifact-a", ObligationID: "o-ghost", Resolution: "resolves an obligation nobody raised"},
	}
	err := ValidateMonotonicRefinement(upstream, claims)
	var untraceable *UntraceableObligationError
	if !errors.As(err, &untraceable) || untraceable.ObligationID != "o-ghost" {
		t.Fatalf("expected *UntraceableObligationError for o-ghost, got %v (%T)", err, err)
	}
	// o-1 itself is still Missing in this same call, but Untraceable is
	// detected while walking claims, before the Missing sweep runs, so the
	// two reasons never collapse into one report.
}

// TestPIPE139cq_UntraceableViaProvenanceRejection proves the provenance.go
// composition: a foreign/stale provenance binding is refused as
// Untraceable through the same public four-reason vocabulary, without
// ValidateMonotonicRefinement ever running.
func TestPIPE139cq_UntraceableViaProvenanceRejection(t *testing.T) {
	graph := compilablePlanningGraph()
	ctx := provenanceCtx()
	bindings, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	if len(bindings) == 0 {
		t.Fatal("fixture graph produced no provenance bindings")
	}
	foreign := bindings
	foreign[0].Identity.GraphHash = "0000000000000000000000000000000000000000000000000000000000000000"[:64]

	err = ValidateMonotonicRefinementWithProvenance(graph, ctx, foreign, nil, nil)
	var untraceable *UntraceableObligationError
	if !errors.As(err, &untraceable) {
		t.Fatalf("expected a foreign provenance binding to be reported as *UntraceableObligationError, got %v (%T)", err, err)
	}
}

// TestPIPE139cq_DischargedDisappearanceIsAccepted_SilentDisappearanceIsRefused
// is the sharp pair the ticket packet calls out explicitly, mirroring
// PIPE-143's discharged-vs-vanished distinction one layer up: an obligation
// that disappears from the next step's upstream WITH a recorded resolution
// is accepted, while one that disappears WITHOUT a recorded resolution is
// refused.
func TestPIPE139cq_DischargedDisappearanceIsAccepted_SilentDisappearanceIsRefused(t *testing.T) {
	upstream := []Obligation{activeObligation("o-1")}

	t.Run("discharged with recorded resolution is accepted", func(t *testing.T) {
		claims := []RefinementClaim{
			{ArtifactID: "artifact-a", ObligationID: "o-1", Discharged: true,
				Resolution: "fully satisfied by the interaction surface; no further obligation remains"},
		}
		if err := ValidateMonotonicRefinement(upstream, claims); err != nil {
			t.Fatalf("discharged obligation with a recorded resolution was refused: %v", err)
		}
		next, err := frontierAfterStep(RefinementStep{Upstream: upstream, Claims: claims})
		if err != nil {
			t.Fatalf("frontierAfterStep: %v", err)
		}
		if len(next) != 0 {
			t.Fatalf("discharged obligation should not carry forward, got %v", next)
		}
	})

	t.Run("silent disappearance with no claim at all is refused", func(t *testing.T) {
		err := ValidateMonotonicRefinement(upstream, nil)
		var missing *MissingObligationError
		if !errors.As(err, &missing) || missing.ObligationID != "o-1" {
			t.Fatalf("expected *MissingObligationError for the silently vanished obligation, got %v (%T)", err, err)
		}
	})
}

// TestPIPE139cq_MonotoneRefinementAcrossThreeLevels proves refinement is
// monotone across a chain: level 0 preserves o-1 into level 1's declared
// upstream, level 1 discharges it, and level 2 never has to re-address it.
func TestPIPE139cq_MonotoneRefinementAcrossThreeLevels(t *testing.T) {
	level0 := []Obligation{activeObligation("o-1")}
	claims01 := []RefinementClaim{
		{ArtifactID: "semantics-artifact", ObligationID: "o-1", Resolution: "carried forward unchanged into semantics"},
	}
	level1 := []Obligation{activeObligation("o-1")}
	claims12 := []RefinementClaim{
		{ArtifactID: "architecture-artifact", ObligationID: "o-1", Discharged: true,
			Resolution: "fully realized by a bound architecture component"},
	}
	level2 := []Obligation{} // nothing left to address; o-1 was discharged at level 1

	err := ValidateMonotonicChain([]RefinementStep{
		{Upstream: level0, Claims: claims01},
		{Upstream: level1, Claims: claims12},
		{Upstream: level2, Claims: nil},
	})
	if err != nil {
		t.Fatalf("a correctly carried three-level chain was refused: %v", err)
	}
}

// TestPIPE139cq_ChainThatErasesTheFrontierIsRefused is the negative half of
// the monotone-chain test: level 1 preserves o-1 (no Discharged claim), but
// level 2's declared upstream drops it without ever addressing it -- the
// frontier was silently erased rather than carried forward.
func TestPIPE139cq_ChainThatErasesTheFrontierIsRefused(t *testing.T) {
	level0 := []Obligation{activeObligation("o-1")}
	claims01 := []RefinementClaim{
		{ArtifactID: "semantics-artifact", ObligationID: "o-1", Resolution: "carried forward unchanged"},
	}
	level1 := []Obligation{activeObligation("o-1")}
	claims12 := []RefinementClaim{
		{ArtifactID: "architecture-artifact", ObligationID: "o-1", Resolution: "carried forward unchanged again"},
	}
	level2 := []Obligation{} // o-1 was preserved, not discharged, yet it is absent here

	err := ValidateMonotonicChain([]RefinementStep{
		{Upstream: level0, Claims: claims01},
		{Upstream: level1, Claims: claims12},
		{Upstream: level2, Claims: nil},
	})
	if !errors.Is(err, ErrFrontierAltered) {
		t.Fatalf("expected ErrFrontierAltered when a preserved obligation is dropped from the next level's upstream, got %v", err)
	}
}
