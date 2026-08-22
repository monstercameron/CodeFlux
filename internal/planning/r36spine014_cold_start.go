// R36-SPINE-014 reduces the layered planner's cold-start context to the
// authenticated ancestors each phase turn actually consumes, instead of
// PIPE-139de's authority firewall's target -- "the whole accumulated
// planning state" -- reaching every phase turn's prompt.
//
// This file is deliberately a thin caller of PIPE-139de's own mechanism
// (PhaseAuthority, BuildPhaseProjection, RenderPromptProjection in
// authority_firewall.go): it is not a second, rival projection. The one
// thing this file adds is the missing piece PIPE-139de itself leaves to
// its callers -- WHICH claim kinds a phase's ReadableClaims should name
// for a cold start -- and it derives that answer from graph.go's own
// authoritative phaseAllowsClaim/phaseOrder tables rather than inventing a
// second, possibly-inconsistent mapping.
//
// The layered planner call site that should invoke BuildColdStartProjection
// per phase turn is internal/coordinator/adaptive_planning*.go, which is
// out of scope for this ticket (excluded from edits by the working
// agreement covering that file group). See r36spine014_measurement.go for
// the construction-side before/after token measurement this ticket
// requires, and r36spine014_retry_delta.go for the compact-retry half.
package planning

import "sort"

// AncestorReadableClaims returns the ClaimKind values every phase STRICTLY
// EARLIER than phase (per phaseOrder) is allowed to originate, per
// graph.go's own phaseAllowsClaim table -- the same table Graph.Validate
// already enforces obligations against, so this can never authorize a
// claim kind Validate itself would refuse to let that phase produce.
//
// It never includes phase's own native claims (a phase is not its own
// ancestor) and never includes a later phase's claims. The result is
// sorted by phaseOrder rank and, within a phase, by allClaimKinds' own
// stable declaration order -- both fixed, so two calls for the same phase
// always return byte-identical slices, which is what keeps the cold-start
// prefix this projection feeds (RenderColdStartPrompt) stable for provider
// prompt caching.
func AncestorReadableClaims(phase PhaseKind) []ClaimKind {
	rank := phaseRank(phase)
	if rank < 0 {
		return nil
	}
	seen := make(map[ClaimKind]bool, len(allClaimKinds()))
	var claims []ClaimKind
	for _, candidate := range phaseOrder {
		if phaseRank(candidate) >= rank {
			continue
		}
		for _, claim := range allClaimKinds() {
			if !phaseAllowsClaim(candidate, claim) || seen[claim] {
				continue
			}
			seen[claim] = true
			claims = append(claims, claim)
		}
	}
	return claims
}

// allClaimKinds is validClaim's own enumeration, exposed in one place so
// AncestorReadableClaims iterates the same closed vocabulary Validate
// checks against rather than a second, possibly-stale list.
func allClaimKinds() []ClaimKind {
	return []ClaimKind{
		ClaimIntent, ClaimInterface, ClaimState, ClaimEffect, ClaimBoundary,
		ClaimBehavior, ClaimArchitecture, ClaimVerification, ClaimExecution,
	}
}

// ColdStartAuthority builds the PhaseAuthority a phase's cold-start turn
// should present to BuildPhaseProjection: ReadableClaims is exactly
// AncestorReadableClaims(phase), and immutablePredecessorIDs names the
// specific retained node(s) this turn is anchored to (PIPE-139ct). It
// leaves WritableClaims, ResolvableObligations, and AllowedExpansions at
// their zero (closed) value: a cold-start read projection authorizes what
// a phase may READ, never what it may write or resolve, so those three
// axes are the layered planner call site's own concern, not this ticket's.
func ColdStartAuthority(phase PhaseKind, immutablePredecessorIDs []string) PhaseAuthority {
	return PhaseAuthority{
		Phase:                   phase,
		ReadableClaims:          AncestorReadableClaims(phase),
		ImmutablePredecessorIDs: append([]string(nil), immutablePredecessorIDs...),
	}
}

// BuildColdStartProjection is R36-SPINE-014's one entry point for a
// phase's cold-start read context: it authorizes exactly phase's
// authenticated ancestors (via ColdStartAuthority) and then defers to
// BuildPhaseProjection, PIPE-139de's own assembly function, for the
// actual filtering, immutable-copy, and refusal behavior. No node ever
// reaches the returned projection by any path other than that call.
func BuildColdStartProjection(graph Graph, phase PhaseKind, immutablePredecessorIDs []string) (PromptProjection, error) {
	return BuildPhaseProjection(graph, ColdStartAuthority(phase, immutablePredecessorIDs))
}

// ColdStartPrompt is a phase turn's cold-start prompt, split into exactly
// the two parts provider prompt caching cares about:
//
//   - Prefix is the byte-stable part: a fixed system preamble followed by
//     the deterministically rendered authenticated projection. Nothing
//     that varies across otherwise-identical calls (a timestamp, an
//     attempt counter, a freshly generated ID) may ever be folded into
//     Prefix, because a provider's prompt cache keys on an exact prefix
//     match and one unstable byte early in the prompt invalidates the
//     cache for every byte after it.
//
// Turn-specific, variable material (retry attempt number, wall-clock,
// reviewer notes) is deliberately NOT a field of this type: it belongs
// appended by the caller strictly AFTER Prefix, never merged into it.
type ColdStartPrompt struct {
	Phase  PhaseKind
	Prefix string
}

// RenderColdStartPrompt renders projection through RenderPromptProjection
// (the sole authorized renderer; see its own doc comment) and prepends
// preamble, producing the stable, cacheable Prefix. preamble itself must
// be a fixed string the caller does not rebuild per call (e.g. not
// map-iteration-order-dependent or timestamped) or it becomes the
// instability this ticket exists to remove; RenderColdStartPrompt cannot
// enforce that of its caller, only of the projection it is given.
func RenderColdStartPrompt(preamble string, projection PromptProjection) (ColdStartPrompt, error) {
	rendered, err := RenderPromptProjection(projection)
	if err != nil {
		return ColdStartPrompt{}, err
	}
	return ColdStartPrompt{Phase: projection.Phase, Prefix: preamble + "\n\n" + rendered}, nil
}

// sortedClaimKinds is a small determinism helper used by tests that need
// to compare a claim set irrespective of construction order without
// affecting AncestorReadableClaims' own already-deterministic order.
func sortedClaimKinds(claims []ClaimKind) []ClaimKind {
	out := append([]ClaimKind(nil), claims...)
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
