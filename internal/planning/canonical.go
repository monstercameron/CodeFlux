package planning

import (
	"encoding/json"
	"slices"
	"strings"
)

// CanonicalJSON returns the sole durable encoding of a validated graph.
// Collection order is not semantic, so it is normalized before hashing.
func (graph Graph) CanonicalJSON() ([]byte, error) {
	if err := graph.Validate(); err != nil {
		return nil, err
	}
	canonical := graph
	canonical.Nodes = append([]Node(nil), graph.Nodes...)
	for index := range canonical.Nodes {
		canonical.Nodes[index].InputObligationIDs = sortedCopy(canonical.Nodes[index].InputObligationIDs)
		canonical.Nodes[index].ProducedObligationIDs = sortedCopy(canonical.Nodes[index].ProducedObligationIDs)
		if canonical.Nodes[index].Interface != nil {
			copy := *canonical.Nodes[index].Interface
			copy.EvidenceIDs = sortedCopy(copy.EvidenceIDs)
			copy.UnresolvedFields = sortedCopy(copy.UnresolvedFields)
			copy.Surfaces = append([]InterfaceSurface(nil), copy.Surfaces...)
			for surfaceIndex := range copy.Surfaces {
				copy.Surfaces[surfaceIndex].Inputs = append([]InterfaceInput(nil), copy.Surfaces[surfaceIndex].Inputs...)
				copy.Surfaces[surfaceIndex].Outputs = append([]InterfaceOutput(nil), copy.Surfaces[surfaceIndex].Outputs...)
				copy.Surfaces[surfaceIndex].Statuses = append([]InterfaceStatus(nil), copy.Surfaces[surfaceIndex].Statuses...)
				copy.Surfaces[surfaceIndex].Unresolved = append([]InterfaceUnresolved(nil), copy.Surfaces[surfaceIndex].Unresolved...)
			}
			copy.Inputs = append([]InterfaceInput(nil), copy.Inputs...)
			for inputIndex := range copy.Inputs {
				copy.Inputs[inputIndex].EvidenceIDs = sortedCopy(copy.Inputs[inputIndex].EvidenceIDs)
				copy.Inputs[inputIndex].Constraints = sortedCopy(copy.Inputs[inputIndex].Constraints)
			}
			copy.Outputs = append([]InterfaceOutput(nil), copy.Outputs...)
			for outputIndex := range copy.Outputs {
				copy.Outputs[outputIndex].EvidenceIDs = sortedCopy(copy.Outputs[outputIndex].EvidenceIDs)
				copy.Outputs[outputIndex].Constraints = sortedCopy(copy.Outputs[outputIndex].Constraints)
			}
			canonical.Nodes[index].Interface = &copy
		}
		if canonical.Nodes[index].Behavior != nil {
			copy := *canonical.Nodes[index].Behavior
			copy.Units = append([]BehaviorUnit(nil), copy.Units...)
			for unitIndex := range copy.Units {
				copy.Units[unitIndex].SemanticRelationIDs = sortedCopy(copy.Units[unitIndex].SemanticRelationIDs)
			}
			slices.SortFunc(copy.Units, func(a, b BehaviorUnit) int { return strings.Compare(a.ID, b.ID) })
			copy.Dependencies = append([]BehaviorDependency(nil), copy.Dependencies...)
			slices.SortFunc(copy.Dependencies, func(a, b BehaviorDependency) int {
				return strings.Compare(a.FromUnitID+"\x00"+a.ToUnitID, b.FromUnitID+"\x00"+b.ToUnitID)
			})
			copy.VerificationAttachments = append([]BehaviorVerificationAttachment(nil), copy.VerificationAttachments...)
			slices.SortFunc(copy.VerificationAttachments, func(a, b BehaviorVerificationAttachment) int {
				return strings.Compare(a.RelationID+"\x00"+a.UnitID, b.RelationID+"\x00"+b.UnitID)
			})
			copy.BoundaryNodeIDs = sortedCopy(copy.BoundaryNodeIDs)
			copy.ContractObligationIDs = sortedCopy(copy.ContractObligationIDs)
			canonical.Nodes[index].Behavior = &copy
		}
		if canonical.Nodes[index].Architecture != nil {
			copy := *canonical.Nodes[index].Architecture
			copy.Components = append([]ArchitectureComponent(nil), copy.Components...)
			for componentIndex := range copy.Components {
				copy.Components[componentIndex].SemanticRelationIDs = sortedCopy(copy.Components[componentIndex].SemanticRelationIDs)
			}
			slices.SortFunc(copy.Components, func(a, b ArchitectureComponent) int { return strings.Compare(a.ID, b.ID) })
			copy.Dependencies = append([]ArchitectureDependency(nil), copy.Dependencies...)
			slices.SortFunc(copy.Dependencies, func(a, b ArchitectureDependency) int {
				return strings.Compare(a.FromComponentID+"\x00"+a.ToComponentID+"\x00"+a.Kind, b.FromComponentID+"\x00"+b.ToComponentID+"\x00"+b.Kind)
			})
			copy.Boundaries = append([]ArchitectureBoundary(nil), copy.Boundaries...)
			slices.SortFunc(copy.Boundaries, func(a, b ArchitectureBoundary) int { return strings.Compare(a.ID, b.ID) })
			copy.VerificationAttachments = append([]ArchitectureVerificationAttachment(nil), copy.VerificationAttachments...)
			slices.SortFunc(copy.VerificationAttachments, func(a, b ArchitectureVerificationAttachment) int { return strings.Compare(a.RelationID, b.RelationID) })
			canonical.Nodes[index].Architecture = &copy
		}
		if canonical.Nodes[index].Execution != nil {
			copy := *canonical.Nodes[index].Execution
			copy.VerificationNodeIDs = sortedCopy(copy.VerificationNodeIDs)
			copy.DependencyNodeIDs = sortedCopy(copy.DependencyNodeIDs)
			copy.Tools = sortedCopy(copy.Tools)
			copy.RequiredTests = sortedCopy(copy.RequiredTests)
			copy.BehaviorUnitIDs = sortedCopy(copy.BehaviorUnitIDs)
			canonical.Nodes[index].Execution = &copy
		}
		if canonical.Nodes[index].Verification != nil {
			copy := *canonical.Nodes[index].Verification
			copy.BehaviorUnitIDs = sortedCopy(copy.BehaviorUnitIDs)
			copy.SemanticRelationIDs = sortedCopy(copy.SemanticRelationIDs)
			copy.SourceIDs = sortedCopy(copy.SourceIDs)
			copy.UnresolvedExclusionIDs = sortedCopy(copy.UnresolvedExclusionIDs)
			copy.OracleBindings = append([]VerificationOracleBinding(nil), copy.OracleBindings...)
			for bindingIndex := range copy.OracleBindings {
				copy.OracleBindings[bindingIndex].OutputSourceIDs = sortedCopy(copy.OracleBindings[bindingIndex].OutputSourceIDs)
			}
			slices.SortFunc(copy.OracleBindings, func(a, b VerificationOracleBinding) int { return strings.Compare(a.RelationID, b.RelationID) })
			copy.Assertions = append([]VerificationAssertion(nil), copy.Assertions...)
			for assertionIndex := range copy.Assertions {
				copy.Assertions[assertionIndex].OperandSourceIDs = sortedCopy(copy.Assertions[assertionIndex].OperandSourceIDs)
				copy.Assertions[assertionIndex].DependencyRelationIDs = sortedCopy(copy.Assertions[assertionIndex].DependencyRelationIDs)
			}
			slices.SortFunc(copy.Assertions, func(a, b VerificationAssertion) int { return strings.Compare(a.ID, b.ID) })
			copy.ContractAssertions = append([]VerificationContractAssertion(nil), copy.ContractAssertions...)
			for assertionIndex := range copy.ContractAssertions {
				copy.ContractAssertions[assertionIndex].ObligationIDs = sortedCopy(copy.ContractAssertions[assertionIndex].ObligationIDs)
				copy.ContractAssertions[assertionIndex].ArtifactIDs = sortedCopy(copy.ContractAssertions[assertionIndex].ArtifactIDs)
			}
			slices.SortFunc(copy.ContractAssertions, func(a, b VerificationContractAssertion) int { return strings.Compare(a.ID, b.ID) })
			copy.ChoiceAssertions = append([]VerificationChoiceAssertion(nil), copy.ChoiceAssertions...)
			for assertionIndex := range copy.ChoiceAssertions {
				copy.ChoiceAssertions[assertionIndex].BehaviorUnitIDs = sortedCopy(copy.ChoiceAssertions[assertionIndex].BehaviorUnitIDs)
				copy.ChoiceAssertions[assertionIndex].SemanticRelationIDs = sortedCopy(copy.ChoiceAssertions[assertionIndex].SemanticRelationIDs)
				copy.ChoiceAssertions[assertionIndex].SourceIDs = sortedCopy(copy.ChoiceAssertions[assertionIndex].SourceIDs)
			}
			slices.SortFunc(copy.ChoiceAssertions, func(a, b VerificationChoiceAssertion) int { return strings.Compare(a.ID, b.ID) })
			canonical.Nodes[index].Verification = &copy
		}
	}
	slices.SortFunc(canonical.Nodes, func(a, b Node) int { return strings.Compare(a.ID, b.ID) })
	canonical.Edges = append([]Edge(nil), graph.Edges...)
	slices.SortFunc(canonical.Edges, func(a, b Edge) int {
		return strings.Compare(string(a.Kind)+"\x00"+a.From+"\x00"+a.To, string(b.Kind)+"\x00"+b.From+"\x00"+b.To)
	})
	canonical.Obligations = append([]Obligation(nil), graph.Obligations...)
	slices.SortFunc(canonical.Obligations, func(a, b Obligation) int { return strings.Compare(a.ID, b.ID) })
	canonical.Dispositions = append([]Disposition(nil), graph.Dispositions...)
	for index := range canonical.Dispositions {
		canonical.Dispositions[index].OutputObligationIDs = sortedCopy(canonical.Dispositions[index].OutputObligationIDs)
		canonical.Dispositions[index].EvidenceSourceIDs = sortedCopy(canonical.Dispositions[index].EvidenceSourceIDs)
	}
	slices.SortFunc(canonical.Dispositions, func(a, b Disposition) int {
		return strings.Compare(a.PhaseNodeID+"\x00"+a.InputObligationID, b.PhaseNodeID+"\x00"+b.InputObligationID)
	})
	canonical.Expansions = append([]ExpansionRequest(nil), graph.Expansions...)
	slices.SortFunc(canonical.Expansions, func(a, b ExpansionRequest) int {
		if a.ProgressMeasure != b.ProgressMeasure {
			if a.ProgressMeasure < b.ProgressMeasure {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return json.Marshal(canonical)
}

func sortedCopy(values []string) []string {
	copy := append([]string(nil), values...)
	slices.Sort(copy)
	return copy
}
