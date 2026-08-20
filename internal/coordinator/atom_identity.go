// Package coordinator: ONE definition of what a declaration is.
//
// THE DEFECT THIS CLOSES. Five places decided what an "atom" was and they did
// not agree. Ladder rung 14 (2026-08-20) reported the result exactly:
//
//	atoms_registered:     0
//	molecules_registered: 3
//	reuse_regrets:        healthHandler, main, requestStatus, run, writeProbe
//	                      -- all "registry-gap"
//
// Three of those five numbers are wrong, and each is wrong for its own reason.
//
//   - `main` is reported as a registry gap. Registration excludes main from
//     every notion of a candidate, so nothing was ever going to register it,
//     and calling its absence a gap invents a defect that cannot be repaired.
//     classifyReuseRegret was simply not asking the registrability question.
//
//   - `atoms_registered: 0` is indistinguishable from "this run produced no
//     atoms". registerVerifiedAtoms dropped a non-registrable atom with a bare
//     `continue`: no record, no reason. registrationStageOutcome then saw an
//     empty record list and said "this run produced no candidate atom", which
//     is a different claim from "it produced two and admitted neither".
//
//   - The two survivors disagree structurally. The classifier calls a
//     declaration an atom when it has parameters, has results, is not
//     error-only, and is pure. The registry calls it a candidate when it makes
//     any produced call at all. A function that calls something and returns
//     only an error is therefore a registry molecule and not a classifier
//     atom -- and the run's ledger reports whichever notion looked last.
//
// So this file holds the single answer, and every notion is derived from it
// rather than re-deciding it. The four that must agree are:
//
//	classifier  is this an atom or a molecule
//	schema      must it carry //codeflux:atom documentation
//	registry    may it be registered for a later run to reuse
//	verifier    must a test prove it
//
// The first three are now one call and cannot drift. The fourth is a fact the
// run establishes rather than a predicate, so it stays separate and is
// COMPARED -- see computeAtomIdentityClosure, which reports any surviving
// divergence instead of letting the stricter notion silently win.
//
// WHY NOT JUST PICK THE UNION. Because the admission rules are load-bearing.
// worthAdmitting exists because asking nineteen documentation fields about a
// task-local procedure that prints and returns nothing put it in the same
// queue as a reusable parser, and ladder rung 2 spent its attempts oscillating
// over it. The rules are kept exactly as they were; what changes is that one
// function states them and everything else asks it.
package coordinator

import "strings"

// declarationRoleKind is what a declaration is, structurally.
type declarationRoleKind string

const (
	// declarationAtom is a leaf: it calls no other produced function.
	declarationAtom declarationRoleKind = "atom"
	// declarationMolecule composes other produced functions.
	declarationMolecule declarationRoleKind = "molecule"
)

// declarationRole is the single classification every notion reads.
type declarationRole struct {
	Name string
	// Kind is meaningful only when Excluded is empty.
	Kind declarationRoleKind
	// Excluded is why this declaration is outside EVERY notion -- test
	// scaffolding, main, init. Empty means it is in scope.
	//
	// This is the field classifyReuseRegret was missing: "not a candidate" and
	// "a candidate nothing registered" are different facts and only the second
	// is a gap.
	Excluded string
	// Registrable is whether the durable registry may hold this declaration,
	// which is the same question as whether it must carry schema documentation.
	// One field, because they were never two questions.
	Registrable bool
	// Refusal is why an in-scope declaration is not registrable. Never empty
	// when Excluded is empty and Registrable is false: a refusal without a
	// reason is the silent `continue` this file exists to remove.
	Refusal string
}

// InScope reports whether any notion should consider this declaration.
func (role declarationRole) InScope() bool { return role.Excluded == "" }

// classifyDeclaration is the one place that decides what a declaration is.
//
// The order matters and mirrors the reasoning: first whether anything should
// look at this at all, then what it structurally is, then whether the registry
// wants it. Reversing the first two is how `main` became a registry gap.
func classifyDeclaration(function producedFunction) declarationRole {
	role := declarationRole{Name: function.Name}
	switch {
	case isTestScaffolding(function):
		role.Excluded = "test scaffolding is not reusable work"
		return role
	case function.Name == "main":
		role.Excluded = "main is a program entry point, not a reusable declaration"
		return role
	case function.Name == "init":
		role.Excluded = "init runs implicitly and cannot be called by a later task"
		return role
	}

	if len(function.Calls) == 0 {
		role.Kind = declarationAtom
	} else {
		role.Kind = declarationMolecule
	}

	// A molecule is registrable on the strength of composing produced work.
	// An atom must additionally be worth remembering, which is what the
	// admission rules below decide.
	if role.Kind == declarationMolecule {
		role.Registrable = true
		return role
	}
	if refusal := atomAdmissionRefusal(function); refusal != "" {
		role.Refusal = refusal
		return role
	}
	role.Registrable = true
	return role
}

// atomAdmissionRefusal states which admission rule rejects a leaf, or returns
// empty when none does.
//
// These are worthAdmitting's rules, unchanged, with the reason attached. The
// reason is the point: "0 of 2 produced atom(s) reached the registry" told a
// reader that something went wrong without telling them what, and it took a
// full ladder session to find out that nothing had gone wrong at all -- the
// declarations had simply never been candidates.
func atomAdmissionRefusal(function producedFunction) string {
	switch {
	case len(function.Results) == 0:
		return "it returns nothing, so a later task has no value to reuse from it"
	case len(function.Parameters) == 0:
		return "it takes no arguments, so a later task cannot apply it to its own inputs"
	case len(function.Results) == 1 && function.ReturnsError:
		return "it returns only an error, which is an effect with a receipt rather than a value"
	case !function.Pure:
		return "it is not pure, so its result is not determined by its arguments alone"
	}
	return ""
}

// registrableDeclarationRefusals collects, for one classified set, every
// in-scope declaration the registry refused and why.
//
// Returned sorted by nothing in particular because the caller keys it by name;
// the point is only that a refusal now exists as data rather than as an early
// `continue`.
func registrableDeclarationRefusals(
	functions map[string]producedFunction,
) map[string]string {
	refusals := map[string]string{}
	for name, function := range functions {
		role := classifyDeclaration(function)
		if !role.InScope() || role.Registrable {
			continue
		}
		refusals[name] = role.Refusal
	}
	return refusals
}

// atomIdentityMembership is the set membership the closure compares, derived
// from the one classification rather than recomputed.
func atomIdentityMembership(function producedFunction) (classifier, schema, registry bool) {
	role := classifyDeclaration(function)
	if !role.InScope() {
		return false, false, false
	}
	// All three are the same call by construction. They are still returned
	// separately so computeAtomIdentityClosure keeps naming the notion a
	// divergence belongs to -- and so that anyone who later splits one of them
	// apart gets a failing closure test rather than a quiet disagreement.
	return role.Registrable, role.Registrable, role.Registrable
}

// describeDeclarationRoles renders a classified set for stage evidence, so a
// reader can see what the run decided each declaration was without inferring
// it from a count that came out zero.
func describeDeclarationRoles(functions map[string]producedFunction) map[string]string {
	described := map[string]string{}
	for name, function := range functions {
		role := classifyDeclaration(function)
		switch {
		case !role.InScope():
			described[name] = "out of scope: " + role.Excluded
		case role.Registrable:
			described[name] = string(role.Kind) + ", registrable"
		default:
			described[name] = string(role.Kind) + ", not registrable: " + role.Refusal
		}
	}
	return described
}

// atomIdentityNotionNames is the fixed vocabulary the closure reports in, kept
// here so a divergence message and the membership map cannot drift apart.
var atomIdentityNotionNames = []string{"classifier", "registry", "schema", "verifier"}

// atomIdentityNotionList renders the notion names for a message.
func atomIdentityNotionList(names []string) string { return strings.Join(names, "+") }
