package planning

import (
	"fmt"
	"slices"
	"strings"
)

// interfaceSpecificationDefects names every invariant violation
// validInterfaceSpecification enforces, not only the first one it happens to
// trip. THE BOOL STAYS THE SOLE ADMISSION AUTHORITY (validInterfaceSpecification
// itself, unchanged) -- this function never decides validity, it only explains
// a refusal the bool already returned.
//
// PIPE-146b: rung 151 burned three full provider turns on an interface
// candidate that violated the literal-grounding gate, the framing gate, and a
// terminator-policy gate at once, because the diagnostic that followed the
// refusal named exactly one of the three per turn -- the other two survived
// to fail the NEXT attempt too. Naming every violated invariant in the same
// response lets one repair turn address everything that is wrong, which is
// also PIPE-146's ask: a diagnostic this complete removes the reason for
// whole-interface retry churn in the first place.
//
// Ordering is deterministic: evidence records, then acceptance-vector shape
// (including raw-input/raw-output shape), then surfaces (id/shape/grounding/
// grammar/segment), then deferred semantics, then vector-to-surface bindings
// (input/output bindings and raw-input record bindings) -- each in the slice
// order the specification itself declares, so the same candidate always
// produces the same diagnostic text.
func interfaceSpecificationDefects(specification InterfaceSpecification) []string {
	if len(specification.Surfaces) == 0 {
		if specification.InapplicableReason == "" {
			return []string{"it declares no surfaces and gives no inapplicable_reason"}
		}
		return []string{"it declares no surfaces"}
	}

	var defects []string
	add := func(format string, args ...any) {
		defects = append(defects, fmt.Sprintf(format, args...))
	}

	if cleanID(specification.ID) == "" {
		add("its id is empty or not trimmed")
	}
	if specification.Kind != "inventory" {
		add("its kind is %q, and an inventory specification must be \"inventory\"", specification.Kind)
	}
	if specification.InapplicableReason != "" {
		add("it declares surfaces and an inapplicable_reason together, which contradict")
	}

	declaredSurfaces := map[string]bool{}
	for _, surface := range specification.Surfaces {
		declaredSurfaces[surface.ID] = true
	}

	seenEvidence := map[string]bool{}
	for _, record := range specification.EvidenceRecords {
		switch {
		case cleanID(record.ID) == "":
			add("an evidence record has an empty or untrimmed id")
		case strings.TrimSpace(record.Fragment) == "":
			add("evidence record %q has an empty fragment", record.ID)
		case record.Start < 0:
			add("evidence record %q could not be located in the requirement, so its "+
				"span is negative; the fragment must appear verbatim", record.ID)
		case record.End <= record.Start:
			add("evidence record %q has an empty or inverted span", record.ID)
		case seenEvidence[record.ID]:
			add("evidence record %q is declared twice", record.ID)
		case record.ScopeID != "" && !declaredSurfaces[record.ScopeID]:
			add("evidence record %q has scope_id %q, which names no declared surface", record.ID, record.ScopeID)
		}
		seenEvidence[record.ID] = true
	}

	seenVectors := map[string]bool{}
	for _, vector := range specification.AcceptanceVectors {
		switch {
		case cleanID(vector.ID) == "":
			add("an acceptance vector has an empty or untrimmed id")
		case cleanID(vector.SurfaceID) == "":
			add("acceptance vector %q names no surface", vector.ID)
		case len(vector.OutputBindings) == 0 && vector.RawOutput == nil:
			add("acceptance vector %q binds no output", vector.ID)
		case seenVectors[vector.ID]:
			add("acceptance vector %q is declared twice", vector.ID)
		case vector.RawInput != nil && vector.RawInput.Transport != TransportStdin:
			add("acceptance vector %q raw input has transport %q, and raw input must be stdin",
				vector.ID, vector.RawInput.Transport)
		case vector.RawInput != nil && cleanID(vector.RawInput.GrammarID) == "":
			add("acceptance vector %q raw input names no grammar", vector.ID)
		case vector.RawInput != nil && vector.RawInput.Value == "":
			add("acceptance vector %q raw input has an empty value", vector.ID)
		case vector.RawInput != nil && !vector.RawInput.FullyConsumed:
			add("acceptance vector %q raw input is not marked fully_consumed, and it must account for every byte", vector.ID)
		case vector.RawInput != nil && len(vector.RawInput.Records) == 0:
			add("acceptance vector %q raw input declares no records", vector.ID)
		case vector.RawOutput != nil && vector.RawOutput.Channel == "":
			add("acceptance vector %q raw output has an empty channel", vector.ID)
		case vector.RawOutput != nil && vector.RawOutput.Value == "":
			add("acceptance vector %q raw output has an empty value", vector.ID)
		case vector.RawOutput != nil && vector.RawOutput.Bytes == "":
			add("acceptance vector %q raw output has no canonical byte transcript", vector.ID)
		case vector.RawOutput != nil && !slices.Contains([]string{"none", "lf", "crlf", "other"}, vector.RawOutput.Terminator):
			add("acceptance vector %q raw output has invalid terminator %q", vector.ID, vector.RawOutput.Terminator)
		case vector.RawOutput != nil && !vector.RawOutput.ExactOracle:
			add("acceptance vector %q raw output is not marked exact_oracle, and raw output must be an exact match", vector.ID)
		}
		seenVectors[vector.ID] = true
	}

	seenSurfaces := map[string]bool{}
	for _, surface := range specification.Surfaces {
		switch {
		case cleanID(surface.ID) == "":
			add("a surface has an empty or untrimmed id")
			continue
		case cleanID(surface.Kind) == "":
			add("surface %q has no kind", surface.ID)
		case seenSurfaces[surface.ID]:
			add("surface %q is declared twice", surface.ID)
		case interfaceUnresolvedDefect(surface.Unresolved) != "":
			add("surface %q has invalid unresolved choices: %s", surface.ID, interfaceUnresolvedDefect(surface.Unresolved))
		}
		seenSurfaces[surface.ID] = true

		if !validInterfaceSpecification(InterfaceSpecification{
			ID: surface.ID, Kind: surface.Kind, Inputs: surface.Inputs, Outputs: surface.Outputs, Statuses: surface.Statuses,
		}) {
			add("%s", interfaceSurfaceShapeDefect(surface))
		}

		for _, input := range surface.Inputs {
			if input.Literal == "" {
				continue
			}
			grounded := false
			for _, evidenceID := range input.EvidenceIDs {
				for _, record := range specification.EvidenceRecords {
					if record.ID == evidenceID &&
						InterfaceLiteralGrounded(input.Literal, strings.ToLower(record.Fragment)) {
						grounded = true
					}
				}
			}
			if !grounded {
				add("input %q on surface %q declares literal %q that none of its evidence records ground",
					input.ID, surface.ID, input.Literal)
			}
		}

		if len(surface.Grammars) > 1 {
			add("surface %q declares %d grammars, and at most one is allowed", surface.ID, len(surface.Grammars))
		}
		stdinCount := 0
		for _, input := range surface.Inputs {
			if input.Transport == TransportStdin {
				stdinCount++
			}
		}
		if stdinCount > 0 && len(surface.Grammars) != 1 {
			add("surface %q has %d stdin input(s) but %d grammars; it requires exactly one",
				surface.ID, stdinCount, len(surface.Grammars))
		}
		for _, grammar := range surface.Grammars {
			if defect := interfaceGrammarDefect(surface, grammar); defect != "" {
				add("%s", defect)
			}
		}
	}

	seenDeferred := map[string]bool{}
	for _, deferred := range specification.DeferredSemantics {
		switch {
		case cleanID(deferred.ID) == "":
			add("a deferred semantic has an empty or untrimmed id")
			continue
		case strings.TrimSpace(deferred.Statement) == "":
			add("deferred semantic %q has an empty statement", deferred.ID)
		case len(deferred.EvidenceIDs) == 0:
			add("deferred semantic %q has no evidence", deferred.ID)
		case hasDuplicateStrings(deferred.EvidenceIDs):
			add("deferred semantic %q repeats an evidence id", deferred.ID)
		case seenDeferred[deferred.ID]:
			add("deferred semantic %q is declared twice", deferred.ID)
		case deferred.ScopeID != "" && !seenSurfaces[deferred.ScopeID]:
			add("deferred semantic %q has scope_id %q, which names no declared surface", deferred.ID, deferred.ScopeID)
		}
		seenDeferred[deferred.ID] = true
	}

	for _, vector := range specification.AcceptanceVectors {
		if defect := interfaceAcceptanceBindingDefect(specification.Surfaces, vector); defect != "" {
			add("%s", defect)
		}
	}

	if len(defects) == 0 {
		defects = append(defects, "the specification is structurally invalid in a way this diagnostic "+
			"does not yet name; the grammar, segment and acceptance-binding rules in "+
			"validInterfaceSpecification are the authority")
	}
	return defects
}

// interfaceSpecificationDefectBatch renders interfaceSpecificationDefects as a
// single deterministic string, numbering each named defect so a reader (human
// or model) can tell an interface candidate violated three invariants from
// one that violated only the first thing checked.
func interfaceSpecificationDefectBatch(specification InterfaceSpecification) string {
	defects := interfaceSpecificationDefects(specification)
	if len(defects) == 1 {
		return defects[0]
	}
	numbered := make([]string, len(defects))
	for index, defect := range defects {
		numbered[index] = fmt.Sprintf("(%d) %s", index+1, defect)
	}
	return fmt.Sprintf("%d invariant violations: %s", len(defects), strings.Join(numbered, "; "))
}
