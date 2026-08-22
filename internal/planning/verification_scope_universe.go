package planning

// VerificationScopeUniverse reports the obligation and artifact IDs a
// verification assertion may bind (PIPE-149d).
//
// It is the same set graph.go builds inline when it validates a verification
// node, exported so a caller can prune an assertion to what exists BEFORE the
// validator has to refuse it for naming something that does not. The two are
// held together by TestPIPE148d_TheExportedUniverseMatchesTheValidators,
// which walks a graph through both.
//
// Only accepted predecessors contribute. An artifact from a node the graph has
// invalidated is not a thing a plan may assert about, and admitting one here
// would let pruning keep a reference the validator then refuses -- which is
// the exact failure this function exists to prevent, arrived at from the other
// side.
func VerificationScopeUniverse(graph Graph) (obligations map[string]bool, artifacts map[string]bool) {
	obligations, artifacts = map[string]bool{}, map[string]bool{}
	for _, obligation := range graph.Obligations {
		if obligation.State == ObligationActive {
			obligations[obligation.ID] = true
		}
	}
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted {
			continue
		}
		artifacts[node.ID] = true
		if node.Behavior != nil {
			for _, unit := range node.Behavior.Units {
				artifacts[unit.ID] = true
			}
		}
		if node.Semantics != nil {
			for _, relation := range node.Semantics.Relations {
				artifacts[relation.ID] = true
			}
		}
		if node.Interface != nil {
			artifacts[node.Interface.ID] = true
			for _, surface := range node.Interface.Surfaces {
				artifacts[surface.ID] = true
			}
		}
		if node.Architecture != nil {
			for _, component := range node.Architecture.Components {
				artifacts[component.ID] = true
			}
			for _, boundary := range node.Architecture.Boundaries {
				artifacts[boundary.ID] = true
			}
		}
	}
	return obligations, artifacts
}
