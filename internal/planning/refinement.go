package planning

import (
	"errors"
	"fmt"
	"slices"
	"sort"
)

// PIPE-139cq. graph.go already conserves obligations WITHIN one phase
// transition (validateConservation, PIPE-139da): a node may not silently
// drop an input obligation, and every disposition needs evidence. This file
// enforces the same idea ACROSS the PIPE-139cp artifact DAG, expressed as
// four distinct, independently detectable rejection reasons instead of one
// generic "invalid disposition" error, and composed with provenance.go for
// the one reason conservation never had to name: an obligation with no
// traceable upstream source at all.
//
// "Preserve or explicitly resolve" is deliberately not "never disappear":
// PIPE-143's DisappearedGateFailureObligations draws the same distinction
// between a gate obligation that was discharged (recorded) and one that
// merely vanished (silent). A RefinementClaim with a recorded Resolution is
// the discharge record; an upstream obligation with no such claim at all is
// the silent vanish this file calls Missing.

// RefinementRejectionReason names which of the four ways a downstream
// artifact failed to account for an upstream obligation.
type RefinementRejectionReason string

const (
	RefinementMissing      RefinementRejectionReason = "missing"
	RefinementContradicted RefinementRejectionReason = "contradicted"
	RefinementDuplicated   RefinementRejectionReason = "duplicated"
	RefinementUntraceable  RefinementRejectionReason = "untraceable"
)

// RefinementClaim is what one downstream artifact explicitly asserts about
// one upstream Obligation it inherited. Contradicts marks a claim that
// asserts the opposite of the obligation rather than preserving or
// resolving it. Discharged marks a claim that fully resolves the
// obligation, so it need not reappear as upstream to the next refinement
// step; a claim with Discharged false but a non-empty Resolution preserves
// the obligation unchanged into the next step's frontier.
type RefinementClaim struct {
	ArtifactID   string
	ObligationID string
	Contradicts  bool
	Discharged   bool
	Resolution   string
}

// MissingObligationError is returned when an active upstream obligation has
// no downstream claim addressing it at all: the same silent-vanish shape as
// PIPE-143's DisappearedGateFailureObligations, one abstraction layer up.
type MissingObligationError struct {
	ObligationID string
	Detail       string
}

func (err *MissingObligationError) Error() string {
	return fmt.Sprintf("planning refinement: obligation %q disappears downstream with no recorded resolution: %s", err.ObligationID, err.Detail)
}

// ContradictedObligationError is returned when a downstream artifact
// asserts the opposite of an upstream obligation instead of preserving or
// explicitly resolving it.
type ContradictedObligationError struct {
	ObligationID string
	ArtifactID   string
	Detail       string
}

func (err *ContradictedObligationError) Error() string {
	return fmt.Sprintf("planning refinement: artifact %q asserts the opposite of obligation %q: %s", err.ArtifactID, err.ObligationID, err.Detail)
}

// DuplicatedObligationError is returned when more than one downstream
// artifact claims ownership of the same upstream obligation: ambiguous
// ownership, not redundant agreement.
type DuplicatedObligationError struct {
	ObligationID string
	ArtifactIDs  []string
	Detail       string
}

func (err *DuplicatedObligationError) Error() string {
	return fmt.Sprintf("planning refinement: obligation %q is claimed by more than one artifact %v: %s", err.ObligationID, err.ArtifactIDs, err.Detail)
}

// UntraceableObligationError is returned when a claim names an obligation
// ID that has no provenance back to an upstream source at all -- either it
// is absent from the upstream frontier this refinement step was given, or
// (via ValidateMonotonicRefinementWithProvenance) the graph's own
// provenance bindings refuse it as foreign or stale.
type UntraceableObligationError struct {
	ObligationID string
	ArtifactID   string
	Detail       string
}

func (err *UntraceableObligationError) Error() string {
	return fmt.Sprintf("planning refinement: artifact %q claims obligation %q with no traceable upstream source: %s", err.ArtifactID, err.ObligationID, err.Detail)
}

// ValidateMonotonicRefinement checks one refinement step: downstream claims
// against the upstream obligations they must preserve or explicitly
// resolve. Only ObligationActive upstream obligations are applicable --
// an obligation already ObligationSuperseded or ObligationConflict has
// already left the frontier through the existing conservation machinery
// (graph.go's validateConservation) and is not re-demanded here.
//
// Each claim is checked, in order, for the reason that would make it
// invalid on its own (untraceable, then contradicted); only claims that
// pass both are counted toward an obligation's coverage, so a claim with an
// empty Resolution silently fails to cover its obligation rather than
// satisfying it. Missing and duplicated are then reported per applicable
// obligation, using only the surviving coverage.
func ValidateMonotonicRefinement(upstream []Obligation, claims []RefinementClaim) error {
	upstreamByID := make(map[string]Obligation, len(upstream))
	for _, obligation := range upstream {
		upstreamByID[obligation.ID] = obligation
	}

	coverage := map[string][]RefinementClaim{}
	for _, claim := range claims {
		if cleanID(claim.ObligationID) == "" || cleanID(claim.ArtifactID) == "" {
			return &UntraceableObligationError{ObligationID: claim.ObligationID, ArtifactID: claim.ArtifactID,
				Detail: "claim names no obligation or artifact"}
		}
		obligation, known := upstreamByID[claim.ObligationID]
		if !known {
			return &UntraceableObligationError{ObligationID: claim.ObligationID, ArtifactID: claim.ArtifactID,
				Detail: "obligation is absent from the upstream frontier this refinement step was given"}
		}
		if claim.Contradicts {
			return &ContradictedObligationError{ObligationID: claim.ObligationID, ArtifactID: claim.ArtifactID,
				Detail: "claim is marked as asserting the opposite of the obligation's statement"}
		}
		if cleanID(claim.Resolution) == "" {
			// An unresolved claim does not cover its obligation. It is not
			// itself an error -- a caller may record a proposal claim that
			// never became a real resolution -- but it must not count.
			continue
		}
		_ = obligation
		coverage[claim.ObligationID] = append(coverage[claim.ObligationID], claim)
	}

	var applicable []string
	for id, obligation := range upstreamByID {
		if obligation.State == ObligationActive {
			applicable = append(applicable, id)
		}
	}
	sort.Strings(applicable)

	for _, id := range applicable {
		covering := coverage[id]
		if len(covering) == 0 {
			return &MissingObligationError{ObligationID: id, Detail: "no downstream artifact recorded a resolution for this obligation"}
		}
		artifacts := uniqueArtifactIDs(covering)
		if len(artifacts) > 1 {
			return &DuplicatedObligationError{ObligationID: id, ArtifactIDs: artifacts,
				Detail: "ownership of this obligation is ambiguous across artifacts"}
		}
	}
	return nil
}

func uniqueArtifactIDs(claims []RefinementClaim) []string {
	seen := map[string]bool{}
	var ids []string
	for _, claim := range claims {
		if !seen[claim.ArtifactID] {
			seen[claim.ArtifactID] = true
			ids = append(ids, claim.ArtifactID)
		}
	}
	sort.Strings(ids)
	return ids
}

// ValidateMonotonicRefinementWithProvenance composes ValidateMonotonicRefinement
// with provenance.go's ValidateProvenanceBeforeCompile: bindings must trace
// every derived artifact in graph back to graph and ctx before the plain
// obligation-coverage check runs at all. A provenance rejection is
// re-wrapped as UntraceableObligationError so callers of this function see
// the same four-reason vocabulary regardless of which mechanism caught the
// problem.
func ValidateMonotonicRefinementWithProvenance(
	graph Graph, ctx ProvenanceContext, bindings []DerivedArtifactProvenance,
	upstream []Obligation, claims []RefinementClaim,
) error {
	if err := ValidateProvenanceBeforeCompile(graph, ctx, bindings); err != nil {
		var rejected *ProvenanceRejectedError
		if errors.As(err, &rejected) {
			return &UntraceableObligationError{ObligationID: rejected.ArtifactID, Detail: rejected.Error()}
		}
		return err
	}
	return ValidateMonotonicRefinement(upstream, claims)
}

// RefinementStep is one level of a monotonic-refinement chain: the
// obligation frontier a phase inherited, and the claims that phase's
// artifacts recorded against it.
type RefinementStep struct {
	Upstream []Obligation
	Claims   []RefinementClaim
}

// ErrFrontierAltered is returned by ValidateMonotonicChain when a step's
// declared upstream does not match the frontier the previous step actually
// produced: a dynamically added phase extended the frontier, or a repair
// silently erased part of it, instead of carrying it forward exactly.
var ErrFrontierAltered = errors.New("planning refinement: a chain step's upstream frontier was altered rather than carried forward")

// ValidateMonotonicChain validates every step with ValidateMonotonicRefinement,
// then checks that each step's surviving (non-discharged, preserved)
// obligations are exactly the next step's declared upstream -- monotonic
// refinement across the whole chain, not merely within one transition.
// Dynamically added phases may extend this frontier (a later step's
// upstream may include obligations no earlier step carried, for example a
// freshly raised obligation from expansion) but may never drop an
// obligation the previous step preserved without a claim covering it.
func ValidateMonotonicChain(steps []RefinementStep) error {
	for index, step := range steps {
		if err := ValidateMonotonicRefinement(step.Upstream, step.Claims); err != nil {
			return fmt.Errorf("chain step %d: %w", index, err)
		}
		if index+1 >= len(steps) {
			continue
		}
		carriedForward, err := frontierAfterStep(step)
		if err != nil {
			return fmt.Errorf("chain step %d: %w", index, err)
		}
		nextUpstream := make(map[string]bool, len(steps[index+1].Upstream))
		for _, obligation := range steps[index+1].Upstream {
			nextUpstream[obligation.ID] = true
		}
		for _, id := range carriedForward {
			if !nextUpstream[id] {
				return fmt.Errorf("chain step %d: %w: preserved obligation %q is absent from step %d's upstream", index, ErrFrontierAltered, id, index+1)
			}
		}
	}
	return nil
}

// frontierAfterStep returns the obligation IDs step preserved (covered by a
// non-discharged claim) and must therefore reappear in the next step's
// upstream. Discharged obligations are resolved and do not carry forward.
func frontierAfterStep(step RefinementStep) ([]string, error) {
	discharged := map[string]bool{}
	for _, claim := range step.Claims {
		if claim.Contradicts || cleanID(claim.Resolution) == "" {
			continue
		}
		if claim.Discharged {
			discharged[claim.ObligationID] = true
		}
	}
	var preserved []string
	for _, obligation := range step.Upstream {
		if obligation.State != ObligationActive {
			continue
		}
		if !discharged[obligation.ID] {
			preserved = append(preserved, obligation.ID)
		}
	}
	slices.Sort(preserved)
	return preserved, nil
}
