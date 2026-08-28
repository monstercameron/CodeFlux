package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
)

// validateSemanticsRepairPreservation prevents a broad parent lease from
// silently authorizing removal of an existing dependency member. An exact
// relation lease is sufficient authority for the LLM to choose its member
// edits; otherwise a removed member must itself be named by the active finding.
// This keeps the host at the authority boundary instead of deterministically
// deciding which semantic members constitute the repair.
func validateSemanticsRepairPreservation(frontier planning.Graph, answer semanticsPhaseAnswer, rawProjection string) error {
	type projectedFinding struct {
		ID             string `json:"id"`
		ArtifactSpan   string `json:"artifact_span"`
		Invariant      string `json:"invariant"`
		Counterexample string `json:"counterexample"`
		Regression     string `json:"regression"`
	}
	var projection struct {
		ActiveGroup *struct {
			FindingIDs        []string         `json:"finding_ids"`
			SourceFindingIDs  []string         `json:"source_finding_ids"`
			ScheduledSurfaces []repair.Surface `json:"scheduled_surfaces"`
		} `json:"active_group"`
		Review struct {
			Findings []projectedFinding `json:"findings"`
		} `json:"review"`
	}
	if err := json.Unmarshal([]byte(rawProjection), &projection); err != nil || projection.ActiveGroup == nil {
		return errors.New("semantics repair preservation check has no active-group findings")
	}
	activeIDs := projection.ActiveGroup.SourceFindingIDs
	if len(activeIDs) == 0 {
		activeIDs = projection.ActiveGroup.FindingIDs
	}
	active := make(map[string]bool, len(activeIDs))
	for _, id := range activeIDs {
		active[id] = true
	}
	authority := ""
	for _, finding := range projection.Review.Findings {
		if active[finding.ID] {
			authority += "\x00" + finding.ArtifactSpan + "\x00" + finding.Invariant + "\x00" + finding.Counterexample + "\x00" + finding.Regression
		}
	}
	leasedRelations := make(map[string]bool, len(projection.ActiveGroup.ScheduledSurfaces))
	for _, surface := range projection.ActiveGroup.ScheduledSurfaces {
		leasedRelations[surface.Name] = true
	}
	current := map[string]planning.SemanticRelation{}
	for _, node := range frontier.Nodes {
		if node.State == planning.NodeAccepted && node.Semantics != nil {
			for _, relation := range node.Semantics.Relations {
				current[relation.ID] = relation
			}
		}
	}
	missing := func(before, after []string) string {
		kept := make(map[string]bool, len(after))
		for _, id := range after {
			kept[id] = true
		}
		for _, id := range before {
			if !kept[id] && !strings.Contains(authority, id) {
				return id
			}
		}
		return ""
	}
	for _, proposed := range answer.Relations {
		prior, exists := current[proposed.ID]
		if !exists {
			continue
		}
		if leasedRelations[proposed.ID] {
			continue
		}
		if id := missing(prior.SourceIDs, proposed.SourceIDs); id != "" {
			return fmt.Errorf("semantics repair relation %q removed preserved source_id %q not named by the active findings", proposed.ID, id)
		}
		if id := missing(prior.RelationIDs, proposed.RelationIDs); id != "" {
			return fmt.Errorf("semantics repair relation %q removed preserved relation_id %q not named by the active findings", proposed.ID, id)
		}
	}
	return nil
}

func mergeSemanticsRepairDelta(current []planning.SemanticRelation, delta []semanticRelationAnswer) []semanticRelationAnswer {
	byID := make(map[string]semanticRelationAnswer, len(current)+len(delta))
	for _, relation := range current {
		byID[relation.ID] = semanticRelationAnswer{ID: relation.ID, Kind: relation.Kind, SubjectSourceID: relation.SubjectSourceID, SourceIDs: append([]string(nil), relation.SourceIDs...), RelationIDs: append([]string(nil), relation.RelationIDs...)}
	}
	for _, relation := range delta {
		byID[relation.ID] = relation
	}
	result := make([]semanticRelationAnswer, 0, len(byID))
	for _, relation := range byID {
		result = append(result, relation)
	}
	slices.SortFunc(result, func(a, b semanticRelationAnswer) int { return compareRepairText(a.ID, b.ID) })
	return result
}

func mergeArchitectureRepairDelta(current []planning.ArchitectureComponent, delta []architectureComponentAnswer) []architectureComponentAnswer {
	touched := map[string]bool{}
	for _, component := range delta {
		for _, relationID := range component.SemanticRelationIDs {
			touched[relationID] = true
		}
	}
	byID := make(map[string]architectureComponentAnswer, len(current)+len(delta))
	for _, component := range current {
		kept := []string{}
		for _, relationID := range component.SemanticRelationIDs {
			if !touched[relationID] {
				kept = append(kept, relationID)
			}
		}
		if len(kept) > 0 {
			byID[component.ID] = architectureComponentAnswer{ID: component.ID, SemanticRelationIDs: kept}
		}
	}
	for _, component := range delta {
		byID[component.ID] = component
	}
	result := make([]architectureComponentAnswer, 0, len(byID))
	for _, component := range byID {
		slices.Sort(component.SemanticRelationIDs)
		result = append(result, component)
	}
	slices.SortFunc(result, func(a, b architectureComponentAnswer) int { return compareRepairText(a.ID, b.ID) })
	return result
}

func mergeInterfaceRepairDelta(frontier planning.Graph, delta interfacePhaseAnswer) (interfacePhaseAnswer, error) {
	current, err := acceptedInterfaceRepairSource(frontier)
	if err != nil {
		return interfacePhaseAnswer{}, err
	}
	answer := interfaceAnswerFromSpecification(*current)
	byID := make(map[string]interfaceAnswer, len(answer.Interfaces)+len(delta.Interfaces))
	for _, surface := range answer.Interfaces {
		byID[surface.ID] = surface
	}
	for _, surface := range delta.Interfaces {
		byID[surface.ID] = surface
	}
	answer.Interfaces = answer.Interfaces[:0]
	for _, surface := range byID {
		answer.Interfaces = append(answer.Interfaces, surface)
	}
	slices.SortFunc(answer.Interfaces, func(a, b interfaceAnswer) int { return compareRepairText(a.ID, b.ID) })
	if delta.Evidence != "" {
		answer.Evidence = delta.Evidence
	}
	if delta.InapplicableReason != "" {
		answer.InapplicableReason = delta.InapplicableReason
	}
	return answer, nil
}

func acceptedInterfaceRepairSource(frontier planning.Graph) (*planning.InterfaceSpecification, error) {
	var current *planning.InterfaceSpecification
	for index := range frontier.Nodes {
		node := &frontier.Nodes[index]
		if node.State == planning.NodeAccepted && node.Interface != nil {
			if current != nil {
				return nil, errors.New("interface repair source is ambiguous")
			}
			current = node.Interface
		}
	}
	if current == nil {
		return nil, errors.New("interface repair has no accepted source")
	}
	return current, nil
}

// restrictInterfaceRepairDelta enforces the patch contract before merging a
// model response. Interface repair output is a delta: an interface that owns
// no scheduled surface is omitted even if the model copied the full phase.
// The later artifact-scope gate still checks every child inside retained
// interfaces, so this removes accidental whole-phase replacement without
// granting any additional write authority.
func restrictInterfaceRepairDelta(frontier planning.Graph, delta interfacePhaseAnswer, scheduled []repair.Surface) (interfacePhaseAnswer, error) {
	current, err := acceptedInterfaceRepairSource(frontier)
	if err != nil {
		return interfacePhaseAnswer{}, err
	}
	owners := map[string]string{}
	for _, surface := range current.Surfaces {
		owners[surface.ID] = surface.ID
		for _, input := range surface.Inputs {
			owners[input.ID] = surface.ID
		}
		for _, output := range surface.Outputs {
			owners[output.ID] = surface.ID
		}
		for _, status := range surface.Statuses {
			owners[status.ID] = surface.ID
		}
		for _, unresolved := range surface.Unresolved {
			owners[unresolved.ID] = surface.ID
		}
		for _, grammar := range surface.Grammars {
			owners[grammar.ID] = surface.ID
			for _, segment := range grammar.Segments {
				owners[segment.ID] = surface.ID
			}
		}
	}
	for _, deferred := range current.DeferredSemantics {
		if deferred.ScopeID != "" {
			owners[deferred.ID] = deferred.ScopeID
		}
	}
	for _, evidence := range current.EvidenceRecords {
		if evidence.ScopeID != "" {
			owners[evidence.ID] = evidence.ScopeID
		}
	}
	allowed, global := map[string]bool{}, false
	for _, surface := range scheduled {
		if surface.Name == current.ID || surface.Kind == repair.SurfaceInvariant && surface.Name == "planning-frontier" {
			global = true
			break
		}
		if owner := owners[surface.Name]; owner != "" {
			allowed[owner] = true
		}
	}
	if global {
		return delta, nil
	}
	if len(allowed) == 0 {
		return interfacePhaseAnswer{}, fmt.Errorf("interface repair schedule does not resolve to an interface owner")
	}
	filtered := delta
	filtered.Interfaces = nil
	for _, surface := range delta.Interfaces {
		if allowed[surface.ID] {
			filtered.Interfaces = append(filtered.Interfaces, surface)
		}
	}
	if len(filtered.Interfaces) == 0 {
		return interfacePhaseAnswer{}, fmt.Errorf("interface repair delta omitted every scheduled interface")
	}
	return filtered, nil
}

func interfaceAnswerFromSpecification(spec planning.InterfaceSpecification) interfacePhaseAnswer {
	evidence := make(map[string]string, len(spec.EvidenceRecords))
	for _, record := range spec.EvidenceRecords {
		evidence[record.ID] = record.Fragment
	}
	fragments := func(ids []string) []string {
		result := make([]string, 0, len(ids))
		for _, id := range ids {
			if value := evidence[id]; value != "" {
				result = append(result, value)
			}
		}
		return result
	}
	copyStrings := func(values []string) []string {
		return append([]string{}, values...)
	}
	answer := interfacePhaseAnswer{
		Interfaces:         make([]interfaceAnswer, 0, len(spec.Surfaces)),
		Evidence:           "host-preserved accepted interface",
		InapplicableReason: spec.InapplicableReason,
	}
	for _, item := range spec.Surfaces {
		surface := interfaceAnswer{
			ID: item.ID, Kind: item.Kind,
			Inputs: make([]interfaceInputAnswer, 0, len(item.Inputs)), Outputs: make([]interfaceOutputAnswer, 0, len(item.Outputs)),
			Statuses: make([]interfaceStatusAnswer, 0, len(item.Statuses)), Unresolved: make([]interfaceUnresolvedAnswer, 0, len(item.Unresolved)),
			Grammars: make([]interfaceGrammarAnswer, 0, len(item.Grammars)), DeferredSemantics: []interfaceDeferredSemanticAnswer{},
		}
		for _, value := range item.Inputs {
			surface.Inputs = append(surface.Inputs, interfaceInputAnswer{ID: value.ID, Name: value.Name, Transport: string(value.Transport), Position: value.Position, Key: value.Key, Cardinality: string(value.Cardinality), Domain: string(value.Domain), Constraints: copyStrings(value.Constraints), Literal: value.Literal, MissingPolicy: string(value.MissingPolicy), MalformedPolicy: string(value.MalformedPolicy), Evidence: fragments(value.EvidenceIDs)})
		}
		for _, value := range item.Outputs {
			surface.Outputs = append(surface.Outputs, interfaceOutputAnswer{ID: value.ID, Channel: value.Channel, Domain: string(value.Domain), Cardinality: string(value.Cardinality), Framing: value.Framing, Condition: value.Condition, AdditionalOutputPolicy: string(value.AdditionalOutputPolicy), TerminatorPolicy: value.TerminatorPolicy, Constraints: copyStrings(value.Constraints), Evidence: fragments(value.EvidenceIDs)})
		}
		for _, value := range item.Statuses {
			surface.Statuses = append(surface.Statuses, interfaceStatusAnswer{ID: value.ID, Condition: value.Condition, Policy: value.Policy, Evidence: fragments(value.EvidenceIDs)})
		}
		for _, value := range item.Unresolved {
			surface.Unresolved = append(surface.Unresolved, interfaceUnresolvedAnswer{ID: value.ID, ScopeID: value.ScopeID, PolicyKind: value.PolicyKind, Field: value.Field, Class: string(value.Class), Constraint: value.Constraint})
		}
		for _, grammar := range item.Grammars {
			converted := interfaceGrammarAnswer{ID: grammar.ID, Transport: string(grammar.Transport), Framing: grammar.Framing, LineEndingPolicy: grammar.LineEndingPolicy, FinalTerminatorPolicy: grammar.FinalTerminatorPolicy, Segments: make([]interfaceGrammarSegmentAnswer, 0, len(grammar.Segments)), Evidence: fragments(grammar.EvidenceIDs)}
			for _, segment := range grammar.Segments {
				converted.Segments = append(converted.Segments, interfaceGrammarSegmentAnswer{ID: segment.ID, Order: segment.Order, Cardinality: string(segment.Cardinality), OccurrencePolicy: segment.OccurrencePolicy, Packing: segment.Packing, InputIDs: copyStrings(segment.InputIDs), FieldDelimiter: segment.FieldDelimiter, RecordDelimiter: segment.RecordDelimiter, Termination: segment.Termination, TerminatorInputID: segment.TerminatorInputID, CountInputID: segment.CountInputID, Evidence: fragments(segment.EvidenceIDs)})
			}
			surface.Grammars = append(surface.Grammars, converted)
		}
		answer.Interfaces = append(answer.Interfaces, surface)
	}
	if len(answer.Interfaces) > 0 {
		for _, value := range spec.DeferredSemantics {
			target := 0
			if value.ScopeID != "" {
				for index := range answer.Interfaces {
					if answer.Interfaces[index].ID == value.ScopeID {
						target = index
						break
					}
				}
			}
			answer.Interfaces[target].DeferredSemantics = append(answer.Interfaces[target].DeferredSemantics, interfaceDeferredSemanticAnswer{ID: value.ID, Statement: value.Statement, Evidence: fragments(value.EvidenceIDs)})
		}
	}
	return answer
}

func compareRepairText(left, right string) int {
	if left < right {
		return -1
	}
	if left > right {
		return 1
	}
	return 0
}
