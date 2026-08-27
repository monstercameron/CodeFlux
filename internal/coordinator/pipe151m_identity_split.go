// Package coordinator: PIPE-151m splits the four identities a run was
// reporting as one number.
//
// THE DEFECT. The rung-151 run recorded `atom_identity_closed=true` while not
// one produced declaration carried a validated semantic identity. Nothing lied
// on purpose: computeAtomIdentityClosure compares SET MEMBERSHIP, and three of
// its notions -- classifier, schema, registry -- are one predicate since
// atom_identity.go, so what it can still find is a declaration the registry
// admits that no test proved. That is a real and valuable check. It is not
// identity closure, because "schema" in it means "must this carry
// documentation", never "does this HAVE a validated identity". A run whose
// declarations agree about membership and carry no documentation at all
// satisfies it completely.
//
// So the number a reviewer reads as "the semantic spine holds" was answering a
// different question, and answering it correctly. That is the worst kind of
// wrong report: it is not repairable by fixing the computation, only by
// splitting the claim.
//
// THE FOUR, SEPARATED.
//
//	structural    the classifier/schema/registry membership predicates agree,
//	              and agree with what verification established
//	              (computeAtomIdentityClosure, unchanged)
//	semantic      each registrable declaration carries a validated schema-v1
//	              documentation identity -- producedFunction.SemanticIdentity,
//	              which is empty for ordinary or invalid comments
//	verification  which declarations a test actually named and proved
//	registry      which declarations the durable registry may hold
//
// atom_identity_closed is now the conjunction and cannot be true while any
// registrable declaration has no semantic identity. The three inputs are
// reported beside it, because "closed=false" without which notion failed is
// not actionable, and the rung-151 report is the case that proves it.
//
// WHAT THIS DOES NOT DO. It does not merge the notions, and it does not
// recompute any of them. computeAtomIdentityClosure keeps its exact contract
// and its tests; this reads its answer. Semantic identity is read off the
// producedFunction the structure stage already populated, never re-derived
// here -- a second derivation would be a fifth notion, which is the defect
// this file exists to prevent rather than commit.
package coordinator

import (
	"fmt"
	"sort"
)

// atomIdentitySplit is the four identities, separately established.
type atomIdentitySplit struct {
	// Considered is the number of in-scope declarations, the population every
	// notion below quantifies over.
	Considered int
	// Structural is computeAtomIdentityClosure's answer, verbatim.
	Structural atomIdentityClosure
	// SemanticEstablished counts registrable declarations carrying a validated
	// semantic identity; SemanticMissing names the ones that owe one and have
	// none, sorted, because a count alone cannot be acted on.
	SemanticEstablished int
	SemanticMissing     []string
	// SemanticOwed is the population of the semantic notion: registrable
	// declarations. A declaration the registry refuses is not failing to carry
	// an identity it never owed.
	SemanticOwed int
	// VerificationEstablished counts declarations a test proved, and
	// VerificationKnown says whether the run established that set at all. A
	// run that did not measure verification is not a run whose verification
	// failed.
	VerificationEstablished int
	VerificationKnown       bool
	// RegistryAdmitted counts declarations the registry may hold.
	RegistryAdmitted int
}

// computeAtomIdentitySplit establishes each of the four identities separately.
//
// verified and documented carry the same meaning they carry for
// computeAtomIdentityClosure, and are passed straight through to it: nil means
// the run did not establish that set, which is left out of the comparison
// rather than counted as a disagreement.
func computeAtomIdentitySplit(
	functions map[string]producedFunction,
	verified map[string]bool,
	documented map[string]bool,
) atomIdentitySplit {
	split := atomIdentitySplit{
		Structural:        computeAtomIdentityClosure(functions, verified, documented),
		VerificationKnown: verified != nil,
	}
	split.Considered = split.Structural.Considered
	for name, function := range functions {
		role := classifyDeclaration(function)
		if !role.InScope() {
			continue
		}
		if verified != nil && verified[name] {
			split.VerificationEstablished++
		}
		if !role.Registrable {
			continue
		}
		split.RegistryAdmitted++
		split.SemanticOwed++
		if function.SemanticIdentity != "" {
			split.SemanticEstablished++
			continue
		}
		split.SemanticMissing = append(split.SemanticMissing, name)
	}
	sort.Strings(split.SemanticMissing)
	return split
}

// SemanticIdentityClosed reports whether every declaration that owes a
// validated semantic identity carries one.
//
// A run with nothing registrable owes none, and this is true for it. That is a
// vacuous hold, so Detail names the empty population explicitly rather than
// letting a reader read "closed" as "established".
func (split atomIdentitySplit) SemanticIdentityClosed() bool {
	return len(split.SemanticMissing) == 0
}

// Closed is the conjunction: membership agreement AND a validated semantic
// identity on everything that owes one. It is what atom_identity_closed now
// means, and it is the claim rung 151 could not have made.
func (split atomIdentitySplit) Closed() bool {
	return split.Structural.Closed() && split.SemanticIdentityClosed()
}

// Detail renders which notion is unestablished, in the order a reader would
// investigate them.
func (split atomIdentitySplit) Detail() string {
	if split.Considered == 0 {
		return "no produced declaration is in scope for any notion of identity"
	}
	switch {
	case !split.Structural.Closed() && !split.SemanticIdentityClosed():
		return split.Structural.Detail() + "; and " + split.semanticDetail()
	case !split.Structural.Closed():
		return split.Structural.Detail()
	case !split.SemanticIdentityClosed():
		return "the membership notions agree, but " + split.semanticDetail()
	case split.SemanticOwed == 0:
		return "the membership notions agree and no declaration is registrable, " +
			"so none owed a semantic identity: identity holds vacuously"
	default:
		return fmt.Sprintf("all %d registrable declaration(s) carry a validated "+
			"semantic identity and the membership notions agree",
			split.SemanticOwed)
	}
}

func (split atomIdentitySplit) semanticDetail() string {
	return fmt.Sprintf(
		"%d of %d registrable declaration(s) carry no validated semantic "+
			"identity: %v", len(split.SemanticMissing), split.SemanticOwed,
		split.SemanticMissing)
}

// Evidence renders the split for a stage row.
//
// atom_identity_closed keeps its key and loses its old meaning deliberately: a
// reader who has been reading that number now reads the conjunction, which is
// what they believed they were reading. The narrower membership answer keeps
// its own key beside it rather than disappearing.
func (split atomIdentitySplit) Evidence() map[string]any {
	missing := split.SemanticMissing
	if missing == nil {
		missing = []string{}
	}
	return map[string]any{
		"atom_identity_closed":                     split.Closed(),
		"atom_identity_considered":                 split.Considered,
		"atom_identity_detail":                     split.Detail(),
		"atom_structural_identity_closed":          split.Structural.Closed(),
		"atom_structural_identity_detail":          split.Structural.Detail(),
		"atom_semantic_identity_closed":            split.SemanticIdentityClosed(),
		"atom_semantic_identities_established":     split.SemanticEstablished,
		"atom_semantic_identities_owed":            split.SemanticOwed,
		"atom_semantic_identities_missing":         missing,
		"atom_verification_identities_established": split.VerificationEstablished,
		"atom_verification_identity_known":         split.VerificationKnown,
		"atom_registry_identities_admitted":        split.RegistryAdmitted,
		"atom_identity_notions": "structural membership, semantic " +
			"documentation identity, verification, and registry admission are " +
			"established separately (PIPE-151m); atom_identity_closed is their " +
			"conjunction and cannot hold on membership agreement alone",
	}
}
