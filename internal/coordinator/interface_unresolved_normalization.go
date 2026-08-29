package coordinator

import (
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
)

// Host normalization of the unresolved list (PIPE-149a).
//
// WHAT THIS IS FOR. "unresolved" is the interface phase's list of open
// questions: what the requirement did not say about a field, and the
// constraint no answer may contradict. It is bookkeeping about absent
// authority. It names nothing the program must do, binds no acceptance
// vector, and carries no requirement evidence -- applyInterfacePhaseAnswer
// compiles obligations from inputs, outputs, statuses, grammars and deferred
// semantics, never from here.
//
// It was nevertheless fail-closed on six separate shape rules, each of which
// threw away the whole proposal -- every input, output, status, grammar and
// evidence fragment in it -- and bought another provider turn. Rung 151's
// 2026-08-22 pass 1 is the measurement: four interface attempts in 104
// seconds, an effort escalation from low to high, roughly 15,000 output
// tokens, and both distinct rejections were in this list. One entry duplicated
// (scope_id, policy_kind) with another; one named a scope that did not exist.
// Neither changed what the program was being asked to be.
//
// THE RULE APPLIED. A defect the host can resolve deterministically, in a list
// with no authority, is corrected by the host and recorded. That is the
// mechanical-correctable policy interface_gate_policy.go already defines; this
// extends it to the typed structural layer in internal/planning, which the
// policy table never covered because those refusals happen before
// validateInterfaceEvidence runs.
//
// WHAT IS NOT EASED. Nothing here touches requirement authority. An unresolved
// entry is only ever dropped or retyped -- never invented, never promoted, and
// never allowed to add a constraint the model did not write. Dropping one
// removes a question, which can at worst leave an implementation choice
// unremarked; it cannot make a wrong program pass, because acceptance is
// decided by the oracle and by hostile review, and neither reads this list.
// The explicitly-unconstrained class stays fail-closed in
// validateInterfaceEvidence: that one is a claim about what the user said, so
// it is authority and not bookkeeping.

// unresolvedPolicyKinds mirrors internal/planning's accepted enum. It is
// duplicated rather than exported because the two layers must be able to
// disagree loudly: if planning adds a kind and this list does not, the effect
// is a needless coercion recorded in an annotation, not a silent divergence.
var unresolvedPolicyKinds = []string{
	"missing", "malformed", "range", "occurrence", "field-delimiter",
	"record-delimiter", "final-terminator", "output-terminator",
	"error-channel", "exit-status", "extra-input", "eof", "blank-line",
	"trailing-data", "incomplete-record", "arithmetic-overflow",
	"division-rounding", "division-by-zero", "integer-domain",
	"final-stack-cardinality", "position-domain", "empty-pattern",
	"duplicate-pattern", "ordering-comparator", "resource-limits",
	"occurrence-order-strategy", "rate-limit-scope", "rate-limit-window",
	"other",
}

var unresolvedClasses = []string{
	"blocking-ambiguity", "implementation-choice", "explicitly-unconstrained",
	"preserved-freedom", "requires-user",
}

// normalizeInterfaceUnresolved rewrites each surface's unresolved list into
// one the typed validator accepts, and returns one annotation per change.
//
// Order matters and is the order the validator itself checks in: an entry is
// first made well-formed, then deduplicated. Deduplicating first would keep a
// malformed entry and drop the sound duplicate behind it.
//
// It runs only on initial generations, for the same reason
// applyMechanicalInterfaceCorrections does: an atomic repair holds a lease on
// named artifacts, and rewriting an unresolved entry the repair never
// mentioned would breach it even though the rewrite is safe in isolation.
func normalizeInterfaceUnresolved(answer interfacePhaseAnswer) (interfacePhaseAnswer, []interfaceGateAnnotation) {
	var annotations []interfaceGateAnnotation
	for surfaceIndex := range answer.Interfaces {
		surface := &answer.Interfaces[surfaceIndex]
		scopeIDs := unresolvedScopeUniverse(*surface)
		kept := make([]interfaceUnresolvedAnswer, 0, len(surface.Unresolved))
		seenID := map[string]bool{}
		seenPolicy := map[string]bool{}
		for _, entry := range surface.Unresolved {
			normalized, entryAnnotations, keep := normalizeOneUnresolved(
				entry, surface.ID, scopeIDs, seenID, seenPolicy)
			annotations = append(annotations, entryAnnotations...)
			if !keep {
				continue
			}
			seenID[normalized.ID] = true
			seenPolicy[unresolvedPolicyIdentity(normalized.ScopeID, normalized.PolicyKind, normalized.Field)] = true
			kept = append(kept, normalized)
		}
		surface.Unresolved = kept
	}
	return answer, annotations
}

// normalizeOneUnresolved decides one entry. The boolean is whether it survives.
func normalizeOneUnresolved(
	entry interfaceUnresolvedAnswer,
	surfaceID string,
	scopeIDs map[string]bool,
	seenID map[string]bool,
	seenPolicy map[string]bool,
) (interfaceUnresolvedAnswer, []interfaceGateAnnotation, bool) {
	var annotations []interfaceGateAnnotation
	drop := func(gate, note string) (interfaceUnresolvedAnswer, []interfaceGateAnnotation, bool) {
		return entry, append(annotations, interfaceGateAnnotation{
			Gate:     gate,
			Class:    interfaceGateAdvisoryAnnotate,
			TargetID: entry.ID,
			Field:    "unresolved",
			Before:   unresolvedDescription(entry),
			After:    "",
			Note:     note,
		}), false
	}

	entry.ID = strings.TrimSpace(entry.ID)
	entry.ScopeID = strings.TrimSpace(entry.ScopeID)
	entry.PolicyKind = strings.TrimSpace(entry.PolicyKind)

	// An entry with no identity cannot be corrected into one: any ID the host
	// chose would be the host writing a question the model did not ask.
	if entry.ID == "" {
		return drop("unresolved-empty-id",
			"an unresolved entry arrived without an id; the host cannot name a question it did not ask, so the entry was dropped")
	}
	// A question with no field or no constraint states nothing. The constraint
	// is the whole content -- "no choice may contradict this" -- and an empty
	// one is an entry every later reader would discard anyway.
	if strings.TrimSpace(entry.Field) == "" || strings.TrimSpace(entry.Constraint) == "" {
		return drop("unresolved-empty-content",
			"the unresolved entry named no field or stated no constraint, so it recorded no open question and was dropped")
	}
	// A scope that is not an artifact of this surface is a question about
	// something that does not exist. Re-pointing it at the surface would
	// invent a claim about the surface; dropping it removes a question whose
	// subject the proposal never contained.
	if !scopeIDs[entry.ScopeID] {
		return drop("unresolved-unknown-scope",
			fmt.Sprintf("scope %q is not an artifact of surface %q, so the entry asked about something the proposal does not contain and was dropped", entry.ScopeID, surfaceID))
	}
	if !slices.Contains(unresolvedPolicyKinds, entry.PolicyKind) {
		before := entry.PolicyKind
		entry.PolicyKind = "other"
		annotations = append(annotations, interfaceGateAnnotation{
			Gate:     "unresolved-policy-kind",
			Class:    interfaceGateMechanicalCorrectable,
			TargetID: entry.ID,
			Field:    "policy_kind",
			Before:   before,
			After:    "other",
			Note:     "policy_kind is not in the supported enum; the host retyped it as the catch-all rather than discarding the question",
		})
	}
	if !slices.Contains(unresolvedClasses, entry.Class) {
		before := entry.Class
		entry.Class = "implementation-choice"
		annotations = append(annotations, interfaceGateAnnotation{
			Gate:     "unresolved-class",
			Class:    interfaceGateMechanicalCorrectable,
			TargetID: entry.ID,
			Field:    "class",
			Before:   before,
			After:    "implementation-choice",
			Note:     "class is not in the supported enum; the host retyped it as the weakest class, which claims no authority the model did not establish",
		})
	}
	// PIPE-174m. The initial-acceptance demotion is useless if a repair can
	// smuggle the class back: rung-6 attempt 5's interface was demoted
	// correctly, then the first repair re-emitted the same entry as
	// blocking-ambiguity and this path preserved it (2026-08-27).
	if uncitedBlockingAmbiguity(entry.PolicyKind, entry.Class, entry.Constraint) {
		entry.Class = "implementation-choice"
		annotations = append(annotations, interfaceGateAnnotation{
			Gate:     "unresolved-uncited-blocking",
			Class:    interfaceGateMechanicalCorrectable,
			TargetID: entry.ID,
			Field:    "class",
			Before:   "blocking-ambiguity",
			After:    "implementation-choice",
			Note:     "a blocking-ambiguity must cite what distinguishes its alternatives; a constraint that only demands consistency concedes any consistent choice is acceptable, so the class was demoted",
		})
	}
	if seenID[entry.ID] {
		return drop("unresolved-duplicate-id",
			"a second entry reused this id; the first is retained and this one dropped, because two questions under one identity cannot both be answered")
	}
	// The uniqueness rule the typed validator enforces. Two entries with the
	// same (scope_id, policy_kind) are the same question asked twice about the
	// same artifact -- most often a specific leaf plus an aggregate summary of
	// it. The first is kept, which is the specific one whenever the model
	// emitted leaves before overflows.
	if seenPolicy[unresolvedPolicyIdentity(entry.ScopeID, entry.PolicyKind, entry.Field)] {
		return drop("unresolved-duplicate-policy",
			fmt.Sprintf("policy_kind %q was already recorded for scope %q; the duplicate asks the same question twice and was dropped", entry.PolicyKind, entry.ScopeID))
	}
	return entry, annotations, true
}

// unresolvedScopeUniverse is the set of IDs an unresolved entry may name. It
// mirrors validateInterfaceEvidence's own scopeIDs construction exactly; the
// two are checked against each other by test rather than by reading.
// uncitedBlockingAmbiguity reports whether a kind-"other" blocking-ambiguity
// fails its burden of proof. The class is DEFINED by whether alternatives
// change acceptance, so the constraint -- the entry's only evidence slot --
// must cite what distinguishes them; a constraint that only demands
// consistency concedes any consistent choice is acceptable, which is the
// implementation-choice contract verbatim. Shared by the initial-acceptance
// demotion and the repair path so a repair cannot smuggle the class back.
func uncitedBlockingAmbiguity(policyKind, class, constraint string) bool {
	if class != "blocking-ambiguity" || policyKind != "other" {
		return false
	}
	lowered := strings.ToLower(constraint)
	return !strings.Contains(lowered, "differ") &&
		!strings.Contains(lowered, "conflict") &&
		!strings.Contains(lowered, "distinguish")
}

func unresolvedScopeUniverse(surface interfaceAnswer) map[string]bool {
	scopeIDs := map[string]bool{surface.ID: true}
	for _, input := range surface.Inputs {
		scopeIDs[input.ID] = true
	}
	for _, output := range surface.Outputs {
		scopeIDs[output.ID] = true
	}
	for _, status := range surface.Statuses {
		scopeIDs[status.ID] = true
	}
	for _, deferred := range surface.DeferredSemantics {
		scopeIDs[deferred.ID] = true
	}
	for _, grammar := range surface.Grammars {
		scopeIDs[grammar.ID] = true
		for _, segment := range grammar.Segments {
			scopeIDs[segment.ID] = true
		}
	}
	return scopeIDs
}

// unresolvedDescription renders a dropped entry for its annotation, so the
// record says what was removed and not merely that something was.
func unresolvedDescription(entry interfaceUnresolvedAnswer) string {
	return fmt.Sprintf("%s scope=%s policy_kind=%s class=%s field=%s",
		entry.ID, entry.ScopeID, entry.PolicyKind, entry.Class, entry.Field)
}

// normalizeRepairAddedUnresolved is the atomic-repair form of
// normalizeInterfaceUnresolved (PIPE-149h).
//
// WHY THE INITIAL FORM CANNOT BE REUSED. An atomic repair holds a lease on the
// artifacts the reviewer scheduled. Running whole-candidate normalization over
// its result is exactly the defect PIPE-146e found and fixed: corrections
// landed on artifacts the repair never named, the scope observer saw
// collateral mutation, and the run died for a change the model did not make.
//
// WHAT IS SAFE. An unresolved entry the repair ADDED is the repair's own
// output. Removing or retyping one is acting on this repair's authority, not
// reaching outside it, and it cannot produce a mutation the base did not
// already differ on. Entries the candidate inherited unchanged from the base
// are left strictly alone, so an inherited defect still refuses -- which is
// correct, because the host has no authority to clean up an artifact nobody
// scheduled.
//
// Rung 151's 2026-08-22 pass 4 is why this exists: its interface repair epoch
// spent three attempts and escalated to high effort, each response refused
// because the REPAIR introduced a duplicate `unresolved-stderr-error-channel`
// on surface `if-stderr`. The initial generation had already been admitted
// with the host correcting the same class of defect.
func normalizeRepairAddedUnresolved(
	base planning.Graph,
	answer interfacePhaseAnswer,
) (interfacePhaseAnswer, []interfaceGateAnnotation) {
	inherited := baseUnresolvedIdentities(base)
	var annotations []interfaceGateAnnotation
	for surfaceIndex := range answer.Interfaces {
		surface := &answer.Interfaces[surfaceIndex]
		scopeIDs := unresolvedScopeUniverse(*surface)
		kept := make([]interfaceUnresolvedAnswer, 0, len(surface.Unresolved))
		seenID := map[string]bool{}
		seenPolicy := map[string]bool{}
		// Inherited identities are reserved BEFORE anything is decided, in a
		// pass of their own. Claiming them as they are encountered would let an
		// added entry that happened to be serialized earlier take a pair the
		// host has no authority to move, so which entry survived would depend
		// on the order the model wrote them in.
		untouched := func(entry interfaceUnresolvedAnswer) bool {
			content, present := inherited[surface.ID+"\x00"+strings.TrimSpace(entry.ID)]
			return present && content == answerUnresolvedContentKey(entry)
		}
		for _, entry := range surface.Unresolved {
			if !untouched(entry) {
				continue
			}
			seenID[strings.TrimSpace(entry.ID)] = true
			seenPolicy[unresolvedPolicyIdentity(entry.ScopeID, entry.PolicyKind, entry.Field)] = true
		}
		for _, entry := range surface.Unresolved {
			if untouched(entry) {
				// Not this repair's to touch: inherited by identity AND
				// byte-identical to the base. A mutated inherited entry falls
				// through to the same normalization an added one gets.
				kept = append(kept, entry)
				continue
			}
			// Atomic add-child encodes the child as JSON inside value_json, so the
			// outer structured-output schema cannot require its navigation-only
			// field/class members. Fill those two non-authoritative defaults and
			// canonicalize only policy kinds made unambiguous by the durable ID.
			// This does not invent behavior: constraint remains mandatory and is
			// the model's exact statement of what no later choice may violate.
			beforePolicy := entry.PolicyKind
			if entry.PolicyKind == "other" {
				for _, policy := range unresolvedPolicyKinds {
					if policy != "other" && strings.Contains(entry.ID, policy) {
						entry.PolicyKind = policy
						break
					}
				}
			}
			if beforePolicy != entry.PolicyKind {
				annotations = append(annotations, interfaceGateAnnotation{Gate: "repair-unresolved-policy-kind", Class: interfaceGateMechanicalCorrectable, TargetID: entry.ID, Field: "policy_kind", Before: beforePolicy, After: entry.PolicyKind, Note: "the durable unresolved id names one supported canonical policy kind"})
			}
			if strings.TrimSpace(entry.Field) == "" {
				entry.Field = strings.ReplaceAll(strings.TrimPrefix(entry.ID, "unresolved-"), "-", " ") + " behavior"
				annotations = append(annotations, interfaceGateAnnotation{Gate: "repair-unresolved-field", Class: interfaceGateMechanicalCorrectable, TargetID: entry.ID, Field: "field", Before: "", After: entry.Field, Note: "field is a navigation label derived from the durable id"})
			}
			if strings.TrimSpace(entry.Class) == "" {
				entry.Class = "implementation-choice"
				annotations = append(annotations, interfaceGateAnnotation{Gate: "repair-unresolved-class", Class: interfaceGateMechanicalCorrectable, TargetID: entry.ID, Field: "class", Before: "", After: entry.Class, Note: "missing authority was filled with the weakest non-authoritative class"})
			}
			normalized, entryAnnotations, keep := normalizeOneUnresolved(
				entry, surface.ID, scopeIDs, seenID, seenPolicy)
			annotations = append(annotations, entryAnnotations...)
			if !keep {
				continue
			}
			seenID[normalized.ID] = true
			seenPolicy[unresolvedPolicyIdentity(normalized.ScopeID, normalized.PolicyKind, normalized.Field)] = true
			kept = append(kept, normalized)
		}
		surface.Unresolved = kept
	}
	return answer, annotations
}

// refusedDroppedInterfaceRepairLeaf turns a lossy "mechanical correction"
// into an actionable repair rejection. Dropping an initial proposal's
// duplicate bookkeeping is safe; dropping a repair-authored leaf can erase
// the very finding the active group was dispatched to close while some sibling
// edit makes the overall candidate look changed. The fresh review then finds
// the same missing policy and pays for another epoch. Refuse only the gates
// whose result is removal; harmless scalar retyping remains mechanical.
func refusedDroppedInterfaceRepairLeaf(annotations []interfaceGateAnnotation) error {
	for _, annotation := range annotations {
		switch annotation.Gate {
		case "unresolved-empty-content", "unresolved-unknown-scope", "unresolved-duplicate-id", "unresolved-duplicate-policy":
			return fmt.Errorf(
				"atomic interface repair would drop unresolved artifact %q at %s: %s; choose a unique canonical scope_id/policy_kind pair from active_group_base_candidate",
				annotation.TargetID, annotation.Gate, annotation.Note)
		}
	}
	return nil
}

func interfaceGateAnnotationSummary(annotations []interfaceGateAnnotation) string {
	if len(annotations) == 0 {
		return ""
	}
	parts := make([]string, 0, min(len(annotations), 3))
	for _, annotation := range annotations {
		parts = append(parts, fmt.Sprintf("%s target=%q: %s", annotation.Gate, annotation.TargetID, annotation.Note))
		if len(parts) == 3 {
			break
		}
	}
	return strings.Join(parts, "; ")
}

// baseUnresolvedIdentities is every (surface, unresolved) identity the repair
// inherited rather than authored.
// baseUnresolvedIdentities keys each inherited entry by its identity AND its
// content. Identity alone let a repair MUTATE an inherited entry -- the live
// rung-6 cascade (2026-08-27) replace-field'ed an inherited entry's scope to
// the invented "semantic-rpn-evaluation:+" three turns running, and the
// identity-only check filed each mutation under "not this repair's to touch",
// handing the invented scope straight to the validator. An inherited entry
// whose content the repair changed is repair-authored in substance and gets
// the same normalization every added entry gets.
func baseUnresolvedIdentities(base planning.Graph) map[string]string {
	identities := map[string]string{}
	for _, node := range base.Nodes {
		if node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, entry := range surface.Unresolved {
				identities[surface.ID+"\x00"+strings.TrimSpace(entry.ID)] =
					unresolvedContentKey(entry.ScopeID, entry.PolicyKind,
						entry.Field, string(entry.Class), entry.Constraint)
			}
		}
	}
	return identities
}

func unresolvedContentKey(scopeID, policyKind, field, class, constraint string) string {
	return strings.Join([]string{
		strings.TrimSpace(scopeID), strings.TrimSpace(policyKind),
		strings.TrimSpace(field), strings.TrimSpace(class),
		strings.TrimSpace(constraint),
	}, "\x00")
}

func answerUnresolvedContentKey(entry interfaceUnresolvedAnswer) string {
	return unresolvedContentKey(entry.ScopeID, entry.PolicyKind,
		entry.Field, entry.Class, entry.Constraint)
}

// unresolvedPolicyIdentity mirrors the typed validator's uniqueness key: the
// (scope, policy_kind) pair, extended by the FIELD for the open-ended "other"
// kind, whose enumerated questions (a validation stage's rejection classes,
// rung 100 r20) are distinct per field on one scope.
func unresolvedPolicyIdentity(scopeID, policyKind, field string) string {
	key := strings.TrimSpace(scopeID) + "\x00" + strings.TrimSpace(policyKind)
	if strings.TrimSpace(policyKind) == "other" {
		key += "\x00" + strings.ToLower(strings.TrimSpace(field))
	}
	return key
}
