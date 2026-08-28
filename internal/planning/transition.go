package planning

import (
	"fmt"
	"reflect"
	"slices"
)

// ValidateTransition proves that one accepted phase advances, rather than
// replaces, the retained frontier. CAS storage calls this against the exact
// predecessor snapshot before committing a new revision.
func ValidateTransition(previous, proposed Graph, phase PhaseKind) error {
	if err := previous.Validate(); err != nil {
		return fmt.Errorf("previous planning frontier is invalid: %w", err)
	}
	if err := proposed.Validate(); err != nil {
		return fmt.Errorf("proposed planning frontier is invalid: %w", err)
	}
	if previous.ID != proposed.ID || proposed.Revision != previous.Revision+1 ||
		previous.SchemaVersion != proposed.SchemaVersion ||
		previous.RepositoryRevision != proposed.RepositoryRevision ||
		previous.RequirementRevision != proposed.RequirementRevision ||
		previous.MaxPhaseNodes != proposed.MaxPhaseNodes || !reflect.DeepEqual(previous.Profile, proposed.Profile) ||
		!reflect.DeepEqual(previous.UserRequirementFacts, proposed.UserRequirementFacts) || phaseRank(phase) < 0 {
		return fmt.Errorf("planning frontier identity changed outside revision advancement")
	}
	if phase != PhaseExecution && !reflect.DeepEqual(previous.InterfaceResolutions, proposed.InterfaceResolutions) {
		return fmt.Errorf("model planning transition changes coordinator-owned interface resolutions")
	}
	if phase == PhaseExecution {
		priorByChoice := map[string]InterfaceChoiceResolution{}
		for _, resolution := range previous.InterfaceResolutions {
			priorByChoice[resolution.UnresolvedID] = resolution
		}
		for _, resolution := range proposed.InterfaceResolutions {
			prior, exists := priorByChoice[resolution.UnresolvedID]
			var expected *InterfaceChoiceResolution
			if exists {
				expected = &prior
			}
			if resolution.ExpectedPriorSHA256 != InterfaceChoiceResolutionStateSHA256(expected) {
				return fmt.Errorf("execution transition has stale interface choice write %q", resolution.UnresolvedID)
			}
		}
	}
	if phase == PhaseExecution && len(previous.InterfaceResolutions) > 0 && !reflect.DeepEqual(previous.InterfaceResolutions, proposed.InterfaceResolutions) {
		oldChoices, newChoices := map[string]bool{}, map[string]bool{}
		for _, resolution := range previous.InterfaceResolutions {
			oldChoices[resolution.UnresolvedID] = true
			old := indexNodes(previous.Nodes)[resolution.ExecutionNodeID]
			current := indexNodes(proposed.Nodes)[resolution.ExecutionNodeID]
			if old.State != NodeAccepted || current.State != NodeInvalidated {
				return fmt.Errorf("execution transition rewrites a live interface resolution")
			}
		}
		for _, resolution := range proposed.InterfaceResolutions {
			newChoices[resolution.UnresolvedID] = true
		}
		// PIPE-149s completes PIPE-149n. This rule demanded an IDENTICAL
		// resolved choice set across execution revisions, which was free to
		// satisfy while the set was always "every implementation choice":
		// deterministic input, deterministic set, so a repair trivially
		// matched. PIPE-149n made partial coverage admissible, and the set
		// became whatever that attempt happened to resolve -- so a repair that
		// resolved a different subset was refused for changing the set, and
		// rung 151's 2026-08-22 pass 12 lost execution attempts 3 and 4 to
		// exactly that, then spent the rest of its cascade budget on it.
		//
		// Growth is not the harm this rule guards against. A repair that
		// resolves MORE choices than the revision before it has improved the
		// plan; the loss of a previously resolved choice is the regression,
		// because a decision the graph had recorded would silently stop being
		// recorded. So the set may grow and may not shrink, and every choice
		// resolved before must still be resolved now.
		for id := range oldChoices {
			if !newChoices[id] {
				return fmt.Errorf("execution transition drops resolved interface choice %q", id)
			}
		}
	}
	oldNodes := indexNodes(previous.Nodes)
	newNodes := indexNodes(proposed.Nodes)
	for id, old := range oldNodes {
		if old.State == NodeAccepted && old.Semantics != nil && old.Semantics.SchemaVersion == 0 {
			current := newNodes[id]
			if phase != PhaseSemantics || current.State != NodeInvalidated {
				return fmt.Errorf("legacy semantics node %q must be corrected before successor phases", id)
			}
		}
	}
	for id, old := range oldNodes {
		current := newNodes[id]
		if old.State == NodeAccepted && old.Architecture != nil && old.Architecture.SchemaVersion == 0 && (phase != PhaseArchitecture || current.State != NodeInvalidated) {
			return fmt.Errorf("legacy architecture node %q must be corrected before successor phases", id)
		}
	}
	for id, old := range oldNodes {
		current := newNodes[id]
		if old.State == NodeAccepted && old.Behavior != nil && old.Behavior.SchemaVersion == 0 && (phase != PhaseBehavior || current.State != NodeInvalidated) {
			return fmt.Errorf("legacy behavior node %q must be corrected before successor phases", id)
		}
	}
	for id, old := range oldNodes {
		current := newNodes[id]
		if old.State == NodeAccepted && old.Verification != nil && old.Verification.SchemaVersion == 2 && (phase != PhaseVerification || current.State != NodeInvalidated) {
			return fmt.Errorf("legacy verification node %q must be corrected before successor phases", id)
		}
	}
	for id, old := range oldNodes {
		current, ok := newNodes[id]
		if !ok || !sameNodeRecord(old, current) || !legalNodeStateTransition(old.State, current.State) {
			return fmt.Errorf("planning transition rewrites or removes node %q", id)
		}
	}
	for id, node := range newNodes {
		if _, existed := oldNodes[id]; existed {
			continue
		}
		if node.Phase != phase || node.State != NodeAccepted || (node.Authority != AuthorityModel && !(slices.Contains([]PhaseKind{PhaseBehavior, PhaseVerification, PhaseExecution}, phase) && node.Authority == AuthorityCoordinator)) {
			return fmt.Errorf("planning transition adds unauthorized node %q", id)
		}
		if node.Phase == PhaseSemantics && node.Kind == NodeReconcile && (node.Semantics == nil || node.Semantics.SchemaVersion != 2 || len(node.Semantics.Relations) == 0) {
			return fmt.Errorf("planning transition adds relationless or legacy semantics node %q", id)
		}
		if node.Phase == PhaseArchitecture && (node.Architecture == nil || node.Architecture.SchemaVersion != 2) {
			return fmt.Errorf("planning transition adds legacy architecture node %q", id)
		}
		if node.Phase == PhaseBehavior && (node.Behavior == nil || node.Behavior.SchemaVersion != 2) {
			return fmt.Errorf("planning transition adds legacy behavior node %q", id)
		}
		if node.Phase == PhaseVerification && (node.Verification == nil || !slices.Contains([]uint32{3, 6}, node.Verification.SchemaVersion)) {
			return fmt.Errorf("planning transition adds legacy verification node %q", id)
		}
		if node.Phase == PhaseExecution && node.Kind == NodeVerification && (node.Verification == nil || node.Verification.SchemaVersion != 5) {
			return fmt.Errorf("planning transition adds invalid choice-conformance node %q", id)
		}
		if len(node.ProducedObligationIDs) > 0 && len(node.InputObligationIDs) == 0 {
			return fmt.Errorf("planning transition adds ex nihilo obligation authority at node %q", id)
		}
	}
	if err := validatePhaseConservation(previous, proposed, oldNodes); err != nil {
		return err
	}
	oldObligations := indexObligations(previous.Obligations)
	newObligations := indexObligations(proposed.Obligations)
	for id, old := range oldObligations {
		current, ok := newObligations[id]
		if !ok || !sameObligationRecord(old, current, phase) ||
			!legalObligationStateTransition(old, current) {
			return fmt.Errorf("planning transition rewrites or removes obligation %q", id)
		}
		if old.Authority == AuthorityUser && (old.State != current.State || old.SupersededByID != current.SupersededByID) {
			return fmt.Errorf("planning transition attempts to reject user obligation %q", id)
		}
	}
	for id, obligation := range newObligations {
		if _, existed := oldObligations[id]; existed {
			continue
		}
		_, newSource := oldNodes[obligation.SourceNodeID]
		source := newNodes[obligation.SourceNodeID]
		coordinatorBehavior := obligation.Authority == AuthorityCoordinator && source.Phase == PhaseBehavior && source.Authority == AuthorityCoordinator
		if newSource || (obligation.Authority != AuthorityModel && !coordinatorBehavior) {
			return fmt.Errorf("planning transition adds unauthorized obligation %q", id)
		}
	}
	if err := retainsEdges(previous.Edges, proposed.Edges, oldNodes); err != nil {
		return err
	}
	if err := retainsDispositions(previous.Dispositions, proposed.Dispositions, oldNodes); err != nil {
		return err
	}
	if err := validateNewOutputConservation(previous, proposed, oldNodes); err != nil {
		return err
	}
	if err := validateExpansionTransition(previous, proposed, oldNodes); err != nil {
		return err
	}
	if err := validateCorrectionInvalidation(previous, proposed, oldObligations); err != nil {
		return err
	}
	return nil
}

func validateNewOutputConservation(previous, proposed Graph, oldNodes map[string]Node) error {
	oldObligations := indexObligations(previous.Obligations)
	covered := map[string]bool{}
	for _, disposition := range proposed.Dispositions {
		if _, existed := oldNodes[disposition.PhaseNodeID]; existed {
			continue
		}
		if _, priorInput := oldObligations[disposition.InputObligationID]; !priorInput {
			continue
		}
		for _, outputID := range disposition.OutputObligationIDs {
			if _, old := oldObligations[outputID]; !old {
				covered[outputID] = true
			}
		}
	}
	for _, obligation := range proposed.Obligations {
		if _, old := oldObligations[obligation.ID]; !old && !covered[obligation.ID] {
			return fmt.Errorf("planning transition creates obligation %q without a conserved predecessor", obligation.ID)
		}
	}
	return nil
}

func sameNodeRecord(old, current Node) bool {
	old.State, current.State = "", ""
	return reflect.DeepEqual(old, current)
}

func legalNodeStateTransition(old, current NodeState) bool {
	if old == current {
		return true
	}
	return old == NodeAccepted && slices.Contains([]NodeState{NodeInvalidated, NodeConflicting}, current)
}

func sameObligationRecord(old, current Obligation, phase PhaseKind) bool {
	old.State, current.State = "", ""
	old.SupersededByID, current.SupersededByID = "", ""
	if old.OracleProvenanceID != current.OracleProvenanceID {
		if phase != PhaseVerification || old.OracleProvenanceID != "" || current.OracleProvenanceID == "" {
			return false
		}
		old.OracleProvenanceID = current.OracleProvenanceID
	}
	return reflect.DeepEqual(old, current)
}

func legalObligationStateTransition(old, current Obligation) bool {
	if old.State == current.State && old.SupersededByID == current.SupersededByID {
		return true
	}
	return old.State == ObligationActive &&
		(current.State == ObligationSuperseded && current.SupersededByID != "" ||
			current.State == ObligationConflict && current.SupersededByID == "")
}

func retainsEdges(old, current []Edge, oldNodes map[string]Node) error {
	for _, edge := range old {
		if !slices.Contains(current, edge) {
			return fmt.Errorf("planning transition removes edge %q -> %q", edge.From, edge.To)
		}
	}
	for _, edge := range current {
		if slices.Contains(old, edge) {
			continue
		}
		if _, targetExisted := oldNodes[edge.To]; targetExisted {
			return fmt.Errorf("planning transition adds an edge to pre-existing node %q", edge.To)
		}
	}
	return nil
}

func retainsDispositions(old, current []Disposition, oldNodes map[string]Node) error {
	for _, disposition := range old {
		if !slices.ContainsFunc(current, func(candidate Disposition) bool {
			return reflect.DeepEqual(candidate, disposition)
		}) {
			return fmt.Errorf("planning transition removes disposition for %q", disposition.InputObligationID)
		}
	}
	for _, disposition := range current {
		if slices.ContainsFunc(old, func(candidate Disposition) bool {
			return reflect.DeepEqual(candidate, disposition)
		}) {
			continue
		}
		if _, phaseExisted := oldNodes[disposition.PhaseNodeID]; phaseExisted {
			return fmt.Errorf("planning transition adds a disposition to pre-existing node %q", disposition.PhaseNodeID)
		}
	}
	return nil
}

func validatePhaseConservation(previous, proposed Graph, oldNodes map[string]Node) error {
	consumed := map[string]int{}
	for _, node := range proposed.Nodes {
		if _, existed := oldNodes[node.ID]; existed {
			continue
		}
		if node.Authority != AuthorityModel && !(slices.Contains([]PhaseKind{PhaseBehavior, PhaseVerification, PhaseExecution}, node.Phase) && node.Authority == AuthorityCoordinator) {
			continue
		}
		for _, obligationID := range node.InputObligationIDs {
			consumed[obligationID]++
		}
	}
	for _, obligation := range previous.Obligations {
		if obligation.State == ObligationActive && consumed[obligation.ID] != 1 {
			return fmt.Errorf("planning phase dispositions prior obligation %q %d times", obligation.ID, consumed[obligation.ID])
		}
	}
	return nil
}

func validateExpansionTransition(previous, proposed Graph, oldNodes map[string]Node) error {
	prior := map[string]ExpansionRequest{}
	for _, expansion := range previous.Expansions {
		prior[expansion.ID] = expansion
	}
	current := map[string]ExpansionRequest{}
	for _, expansion := range proposed.Expansions {
		current[expansion.ID] = expansion
		if _, existed := prior[expansion.ID]; !existed {
			if expansion.State != ExpansionRequested || expansion.FrontierRevision != proposed.Revision {
				return fmt.Errorf("planning transition inserts expansion %q without a fresh request", expansion.ID)
			}
			if _, triggerExisted := oldNodes[expansion.TriggerNodeID]; triggerExisted {
				return fmt.Errorf("planning transition inserts expansion %q from stale trigger", expansion.ID)
			}
		}
	}
	for _, old := range previous.Expansions {
		next, ok := current[old.ID]
		if !ok {
			return fmt.Errorf("planning transition removes expansion %q", old.ID)
		}
		oldState, nextState := old.State, next.State
		old.State, next.State = "", ""
		if !reflect.DeepEqual(old, next) ||
			(oldState != nextState && !(oldState == ExpansionRequested && nextState == ExpansionResolved)) {
			return fmt.Errorf("planning transition rewrites expansion %q", old.ID)
		}
		if oldState == ExpansionRequested && nextState == ExpansionResolved {
			resolved := false
			for _, node := range proposed.Nodes {
				_, existed := oldNodes[node.ID]
				if !existed && node.Phase == old.Phase && node.Subject == old.Subject && node.State == NodeAccepted {
					resolved = true
				}
			}
			if !resolved {
				return fmt.Errorf("planning expansion %q resolves without a result node", old.ID)
			}
		}
	}
	return nil
}

func validateCorrectionInvalidation(previous, proposed Graph, oldObligations map[string]Obligation) error {
	descendants := map[string][]string{}
	for _, edge := range previous.Edges {
		descendants[edge.From] = append(descendants[edge.From], edge.To)
	}
	newObligations := indexObligations(proposed.Obligations)
	newNodes := indexNodes(proposed.Nodes)
	for id, old := range oldObligations {
		current := newObligations[id]
		if old.State != ObligationActive || current.State != ObligationSuperseded {
			continue
		}
		if source := newNodes[old.SourceNodeID]; source.State == NodeAccepted {
			return fmt.Errorf("planning correction leaves superseded source %q accepted", old.SourceNodeID)
		}
		visited := map[string]bool{}
		queue := append([]string(nil), descendants[old.SourceNodeID]...)
		for len(queue) > 0 {
			nodeID := queue[0]
			queue = queue[1:]
			if visited[nodeID] {
				continue
			}
			visited[nodeID] = true
			if node := newNodes[nodeID]; node.State == NodeAccepted {
				return fmt.Errorf("planning correction leaves stale descendant %q accepted", nodeID)
			}
			queue = append(queue, descendants[nodeID]...)
		}
	}
	return nil
}

func indexNodes(nodes []Node) map[string]Node {
	indexed := make(map[string]Node, len(nodes))
	for _, node := range nodes {
		indexed[node.ID] = node
	}
	return indexed
}

func indexObligations(obligations []Obligation) map[string]Obligation {
	indexed := make(map[string]Obligation, len(obligations))
	for _, obligation := range obligations {
		indexed[obligation.ID] = obligation
	}
	return indexed
}
