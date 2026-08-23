package coordinator

import (
	"strings"

	"codeflux.dev/codeflux/internal/planning"
)

// Definitional linkage is host-repaired, never guessed (PIPE-151bp).
//
// Planner run 4 of rung 157: the semantics phase cleared its hostile
// review's substance, then died in the repair loop — three identical
// rejections of `relation-acceptance-oracle`, breaker, cascade abandoned —
// because the rule for that kind demands source_ids EXACTLY EQUAL the
// acceptance source's RelatedIDs, in order, while neither the rule text
// nor the rejection states what those ids are. The model was asked to
// reproduce, byte-exactly, a list only the host holds.
//
// A field with exactly one valid value carries no model judgment: the
// host fills it. Three relation kinds are definitional this way —
// acceptance-oracle and coupled-record (source_ids = the subject's
// RelatedIDs), and output-binding (source_ids = empty). Everything else
// about the relation — its existence, kind, subject, dependencies — stays
// the model's claim and stays validated.

// semanticCatalogOfAcceptedInterfaces gathers the semantic sources of every
// accepted interface node, the same catalog the semantics validator reads.
func semanticCatalogOfAcceptedInterfaces(frontier planning.Graph) map[string]planning.SemanticSource {
	catalog := map[string]planning.SemanticSource{}
	for _, node := range frontier.Nodes {
		if node.State == planning.NodeAccepted && node.Interface != nil {
			for id, source := range planning.InterfaceSemanticCatalog(node.ID, *node.Interface) {
				catalog[id] = source
			}
		}
	}
	return catalog
}

// canonicalizeDefinitionalRelationSources returns the one valid source_ids
// value for a definitional relation kind, or the model's own list when the
// kind carries real choice (or the subject cannot be resolved — then the
// validator's rejection stands and now names the expected list).
func canonicalizeDefinitionalRelationSources(
	catalog map[string]planning.SemanticSource,
	kind, subjectSourceID string,
	sources []string,
) []string {
	subject, ok := catalog[subjectSourceID]
	if !ok {
		return sources
	}
	switch {
	case kind == "acceptance-oracle" && subject.Role == "acceptance",
		kind == "coupled-record" && subject.Role == "segment":
		return append([]string(nil), subject.RelatedIDs...)
	case kind == "output-binding" && subject.Role == "output":
		return nil
	}
	return sources
}

// renderUnitContractInstruction renders the plan's host-compiled unit
// contracts (PIPE-151g) into the synthesis instruction, bounded because
// this is prompt space: the sealed plan is the authority, this is the
// working summary the coder writes against.
func renderUnitContractInstruction(contracts []planning.UnitContract) string {
	if len(contracts) == 0 {
		return ""
	}
	var builder strings.Builder
	builder.WriteString("; each unit's reviewed contract follows — implement to it:")
	const totalBudget = 4096
	for _, contract := range contracts {
		line := "\n  " + contract.UnitID
		if contract.Class != "" {
			line += " (" + contract.Class + ")"
		}
		line += ": " + summarizeContractFacet("inputs", contract.Inputs) +
			summarizeContractFacet("outputs", contract.Outputs) +
			summarizeContractFacet("holds", contract.Invariants) +
			summarizeContractFacet("depends on", contract.DependsOn)
		if builder.Len()+len(line) > totalBudget {
			builder.WriteString("\n  … (remaining contracts in the sealed plan)")
			break
		}
		builder.WriteString(line)
	}
	return builder.String()
}

// summarizeContractFacet renders one contract facet compactly; each value
// is clipped so a long requirement quotation cannot flood the prompt.
func summarizeContractFacet(label string, values []string) string {
	if len(values) == 0 {
		return ""
	}
	const valueClip = 120
	clipped := make([]string, 0, len(values))
	for _, value := range values {
		if len(value) > valueClip {
			value = value[:valueClip] + "…"
		}
		clipped = append(clipped, value)
	}
	return " " + label + ": " + strings.Join(clipped, " | ") + ";"
}

// plannedUnitContractCount is the delivery-stage telemetry accessor.
func plannedUnitContractCount(plan *planning.CompiledPlan) int {
	if plan == nil {
		return 0
	}
	return len(plan.Implementation.UnitContracts)
}
