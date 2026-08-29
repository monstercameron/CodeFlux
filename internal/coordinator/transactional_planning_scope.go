package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
)

type planningArtifactIndex struct {
	hashes          map[string]string
	intrinsicHashes map[string]string
	parent          map[string]string
}

// planningArtifactIntrinsic removes identified-child references while retaining
// the artifact's own scalar/object content. It lets the scope observer
// distinguish an owner collection-envelope mutation from an unrelated edit to
// the owner itself, including when an older retained planning projection still
// contains the removed child.
func planningArtifactIntrinsic(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		if _, reference := typed["$ref"]; reference && len(typed) == 1 {
			return nil
		}
		result := make(map[string]any, len(typed))
		for key, child := range typed {
			if intrinsic := planningArtifactIntrinsic(child); intrinsic != nil {
				result[key] = intrinsic
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	case map[string]string:
		if _, reference := typed["$ref"]; reference && len(typed) == 1 {
			return nil
		}
		return value
	case []any:
		result := make([]any, 0, len(typed))
		for _, child := range typed {
			if intrinsic := planningArtifactIntrinsic(child); intrinsic != nil {
				result = append(result, intrinsic)
			}
		}
		if len(result) == 0 {
			return nil
		}
		return result
	default:
		return value
	}
}

// indexPlanningArtifacts turns every host-owned planning object carrying an
// `id` into an independently hashable surface. Nested identified objects are
// represented by references in their parent, so editing a child does not
// falsely look like a write to every ancestor. Membership changes still alter
// the parent, which is the authority required to add or remove a child.
func indexPlanningArtifacts(graph planning.Graph) (planningArtifactIndex, error) {
	body, err := json.Marshal(graph)
	if err != nil {
		return planningArtifactIndex{}, err
	}
	var document any
	if err := json.Unmarshal(body, &document); err != nil {
		return planningArtifactIndex{}, err
	}
	index := planningArtifactIndex{hashes: map[string]string{}, intrinsicHashes: map[string]string{}, parent: map[string]string{}}
	definitions := map[string][]string{}
	intrinsicDefinitions := map[string][]string{}
	currentDefinitions := map[string]string{}
	currentIntrinsicDefinitions := map[string]string{}
	var normalize func(any, string) (any, error)
	normalize = func(value any, owner string) (any, error) {
		switch typed := value.(type) {
		case map[string]any:
			id, _ := typed["id"].(string)
			if id == "" {
				id, _ = typed["ID"].(string)
			}
			id = strings.TrimSpace(id)
			artifactKey := id
			scoped, _ := typed["scope_id"].(string)
			if scoped == "" {
				scoped, _ = typed["ScopeID"].(string)
			}
			if id != "" && strings.TrimSpace(scoped) != "" {
				artifactKey = id + "@" + strings.TrimSpace(scoped)
			}
			currentOwner := owner
			if id != "" {
				if owner != "" {
					if previous, exists := index.parent[artifactKey]; !exists {
						index.parent[artifactKey] = owner
					} else if previous != owner {
						// The graph may embed one immutable record at multiple
						// projection sites. Direct authority over its ID remains
						// unambiguous, but parent-only authority must not silently
						// select one of several owners.
						index.parent[artifactKey] = ""
					}
				}
				currentOwner = artifactKey
			}
			keys := make([]string, 0, len(typed))
			for key := range typed {
				keys = append(keys, key)
			}
			slices.Sort(keys)
			normalized := make(map[string]any, len(typed))
			for _, key := range keys {
				child, err := normalize(typed[key], currentOwner)
				if err != nil {
					return nil, err
				}
				// Interface evidence is a host-derived, content-addressed child
				// collection. Each record carries its owning interface scope and
				// every consumer retains the evidence ID, so hashing membership into
				// the inventory root would make a bounded evidence repair look like
				// an unrelated write to the whole interface phase.
				if strings.EqualFold(strings.ReplaceAll(key, "_", ""), "evidencerecords") {
					normalized[key] = map[string]string{"$scoped_children": "evidence-records"}
					continue
				}
				if childMap, ok := typed[key].(map[string]any); ok {
					childID, _ := childMap["id"].(string)
					if childID == "" {
						childID, _ = childMap["ID"].(string)
					}
					if strings.TrimSpace(childID) != "" && childID != id {
						child = map[string]string{"$ref": childID}
					}
				}
				if childList, ok := typed[key].([]any); ok {
					if len(childList) == 0 {
						normalized[key] = nil
						continue
					}
					refs := make([]any, len(childList))
					copy(refs, child.([]any))
					for position, rawChild := range childList {
						if childMap, ok := rawChild.(map[string]any); ok {
							childID, _ := childMap["id"].(string)
							if childID == "" {
								childID, _ = childMap["ID"].(string)
							}
							if strings.TrimSpace(childID) != "" {
								refs[position] = map[string]string{"$ref": childID}
							}
						}
					}
					child = refs
				}
				normalized[key] = child
			}
			if id != "" {
				encoded, err := json.Marshal(normalized)
				if err != nil {
					return nil, err
				}
				definitions[artifactKey] = append(definitions[artifactKey], textSHA(string(encoded)))
				currentDefinitions[artifactKey] = textSHA(string(encoded))
				intrinsic, err := json.Marshal(planningArtifactIntrinsic(normalized))
				if err != nil {
					return nil, err
				}
				intrinsicDefinitions[artifactKey] = append(intrinsicDefinitions[artifactKey], textSHA(string(intrinsic)))
				currentIntrinsicDefinitions[artifactKey] = textSHA(string(intrinsic))
			}
			return normalized, nil
		case []any:
			// Planning collection fields use nil and an empty slice
			// interchangeably to mean "no members". Phase adapters may preserve
			// one spelling while typed reconstruction emits the other; scope
			// identity must follow the semantic collection, not JSON allocation.
			if len(typed) == 0 {
				return nil, nil
			}
			result := make([]any, len(typed))
			for position, item := range typed {
				child, err := normalize(item, owner)
				if err != nil {
					return nil, err
				}
				result[position] = child
			}
			return result, nil
		default:
			return value, nil
		}
	}
	if _, err := normalize(document, ""); err != nil {
		return planningArtifactIndex{}, err
	}
	// PIPE-174p. "Current" comes from the LIVE view, invalidated nodes
	// excluded. Taking the last retained copy as current made a pure
	// REMOVAL hash as no change at all whenever the removed artifact's
	// parent is envelope-excluded: the artifact survives byte-identical in
	// the retained invalidated predecessor. Rung 6 attempt 8 paid three
	// identical turns for a correct remove-artifact repair of a deferred
	// semantic -- whose parent is the interface spec, an envelope -- and
	// the observer reported "no observable artifact change" every time
	// (2026-08-27). History still feeds Definitions, so reversion
	// detection is unchanged; an id absent from the live view carries an
	// empty current, which is exactly the removal signal.
	liveGraph := graph
	liveGraph.Nodes = make([]planning.Node, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if node.State != planning.NodeInvalidated {
			liveGraph.Nodes = append(liveGraph.Nodes, node)
		}
	}
	liveBody, err := json.Marshal(liveGraph)
	if err != nil {
		return planningArtifactIndex{}, err
	}
	var liveDocument any
	if err := json.Unmarshal(liveBody, &liveDocument); err != nil {
		return planningArtifactIndex{}, err
	}
	fullDefinitions, fullIntrinsicDefinitions := definitions, intrinsicDefinitions
	definitions, intrinsicDefinitions = map[string][]string{}, map[string][]string{}
	currentDefinitions, currentIntrinsicDefinitions = map[string]string{}, map[string]string{}
	if _, err := normalize(liveDocument, ""); err != nil {
		return planningArtifactIndex{}, err
	}
	definitions, intrinsicDefinitions = fullDefinitions, fullIntrinsicDefinitions
	for id, hashes := range definitions {
		slices.Sort(hashes)
		// A repair frontier retains the accepted predecessor and appends a
		// successor. Unchanged artifacts therefore appear in both historical
		// projections. Scope is defined by the canonical set of distinct
		// definitions, not by how many retained revisions embed one definition.
		hashes = slices.Compact(hashes)
		// Retained planning history may contain A, then B, then a legitimate
		// repair back to A. The distinct-definition set is unchanged in that
		// case, but the current definition changed. Bind both the historical
		// set and the last retained definition so exact duplicate successors do
		// not look like writes while a reversion remains observable.
		encoded, err := json.Marshal(struct {
			Definitions []string `json:"definitions"`
			Current     string   `json:"current"`
		}{Definitions: hashes, Current: currentDefinitions[id]})
		if err != nil {
			return planningArtifactIndex{}, err
		}
		index.hashes[id] = textSHA(string(encoded))
		intrinsic := intrinsicDefinitions[id]
		slices.Sort(intrinsic)
		intrinsic = slices.Compact(intrinsic)
		intrinsicEncoded, err := json.Marshal(struct {
			Definitions []string `json:"definitions"`
			Current     string   `json:"current"`
		}{Definitions: intrinsic, Current: currentIntrinsicDefinitions[id]})
		if err != nil {
			return planningArtifactIndex{}, err
		}
		index.intrinsicHashes[id] = textSHA(string(intrinsicEncoded))
	}
	return index, nil
}

type planningObservedScope struct {
	ChangedIDs []string
	Hash       string
}

var errPlanningRepairNoObservableChange = errors.New("planning repair produced no observable artifact change")

// errPlanningRepairUnscheduledArtifact marks a repair that changed something
// outside its lease (PIPE-149g).
//
// The check itself is unchanged and still fails the patch: a repair group is
// authorized over exactly the artifacts the reviewer scheduled, and letting an
// unscheduled mutation through would make the lease decorative. What the
// sentinel changes is what happens NEXT. The failure used to travel as an
// anonymous error, reach the cascade loop as a hard phase error, and end the
// adaptive movement for the whole run -- the frontier abandoned over one
// collateral edit the model can simply not make again.
//
// It is the most frequent way the cascade dies. The retained 2026-08-21
// journal records it as Repairman41, 44, 45 and 46, and rung 151's 2026-08-22
// pass 3 died the same way on `relation-login-status-objective` after
// interface and semantics had both been accepted and promoted.
//
// Named, it can be classified as a semantic attempt failure instead: the
// attempt is recorded, the group is released, and the repair is retried with a
// diagnostic that says which artifact was out of bounds. That is a fact the
// model can act on, which is the test for whether a refusal should retry or
// terminate.
var errPlanningRepairUnscheduledArtifact = errors.New("planning repair changed unscheduled artifact")

func observePlanningRepairScope(before, after planning.Graph, scheduled []repair.Surface) (planningObservedScope, error) {
	oldIndex, err := indexPlanningArtifacts(before)
	if err != nil {
		return planningObservedScope{}, err
	}
	newIndex, err := indexPlanningArtifacts(after)
	if err != nil {
		return planningObservedScope{}, err
	}
	// Graph and phase-node lifecycle records are written by the coordinator
	// while applying a validated transition; they are not model patch surfaces.
	// Counting the retained predecessor plus its successor as repair writes
	// makes every atomic delta appear to mutate the graph envelope. Nested
	// planning artifacts remain independently indexed and fail closed below.
	hostEnvelopeIDs := map[string]bool{before.ID: true, after.ID: true}
	for _, graph := range []planning.Graph{before, after} {
		for _, node := range graph.Nodes {
			hostEnvelopeIDs[node.ID] = true
			if node.Interface != nil {
				hostEnvelopeIDs[node.Interface.ID] = true
			}
		}
		for _, obligation := range graph.Obligations {
			hostEnvelopeIDs[obligation.ID] = true
		}
		for _, expansion := range graph.Expansions {
			hostEnvelopeIDs[expansion.ID] = true
		}
		for _, resolution := range graph.InterfaceResolutions {
			hostEnvelopeIDs[resolution.ID] = true
		}
	}
	for id := range hostEnvelopeIDs {
		delete(oldIndex.hashes, id)
		delete(newIndex.hashes, id)
	}
	allowed := make(map[string]bool, len(scheduled))
	global := false
	for _, surface := range scheduled {
		allowed[surface.Name] = true
		global = global || surface.Kind == repair.SurfaceInvariant && surface.Name == "planning-frontier"
	}
	// Requirement-verification assertions are authored by the model but bound
	// to exact host-owned obligations and phase artifacts. Adding or replacing
	// one is an authorized derived write only when the assertion itself or at
	// least one of those authenticated sources is in the group's lease. This is
	// the narrow closure deterministic verification re-derivation lacked: it
	// admits the requested check without leasing unrelated semantic assertions.
	allowedRequirementAssertions := map[string]bool{}
	verificationAggregateScheduled := false
	for _, graph := range []planning.Graph{before, after} {
		for _, node := range graph.Nodes {
			if node.Verification == nil {
				continue
			}
			verificationAggregateScheduled = verificationAggregateScheduled || allowed[node.ID]
			for _, assertion := range node.Verification.ContractAssertions {
				if verificationAggregateScheduled || allowed[node.ID] || allowed[assertion.ID] || assertionBoundToScheduledSurface(assertion, allowed) {
					allowedRequirementAssertions[assertion.ID] = true
				}
			}
		}
	}
	// A hostile semantic finding can require a new relation path whose ID does
	// not exist when the lease is compiled. The model still authors that ID and
	// relation, but creation authority is bounded by the exact scheduled
	// deferred/interface subject: only a newly added relation whose authenticated
	// subject OriginalID is scheduled is admitted. Existing relation edits still
	// require their own scheduled IDs, so this cannot be used to rewrite GOOD.
	allowedAddedRelations := scheduledAddedSemanticRelationIDs(before, after, allowed)
	// compileSemanticHostInvariants wires every state-flow and output-binding
	// to the constraint relations its typed sources intersect, and it runs over
	// the WHOLE merged relation set on every repair. Widening one leased
	// constraint's member list therefore rewrites sibling relations'
	// RelationIDs deterministically: rung 100's 2026-08-29 r16 run repaired
	// missing-pipeline-state-conservation with twelve add-source-id operations
	// on the exactly leased relation-command-pipeline, and the host's own
	// wiring pass then appended that constraint into every per-stage
	// state-flow's dependency list, which the observer charged to the model
	// three times until the cascade died. Those edges carry no model authority:
	// a change is admitted only when the relation's own content (kind, subject,
	// sources, operators, provenance) is untouched and every dependency-list
	// delta member is itself a scheduled or scheduled-added relation. A scalar
	// edit or an unscheduled dependency member still fails closed.
	hostWiringRelations := hostRecompiledSemanticWiringIDs(before, after, allowed, allowedAddedRelations)
	executionRepairArtifacts := scheduledExecutionRepairArtifactIDs(before, after, allowed)
	// Evidence records are content-addressed at the owning interface because the
	// planning schema requires that scope, while their actual consumers are
	// finer-grained inputs, outputs, statuses, grammars, and segments. Replacing
	// or removing an exactly scheduled child can therefore add/remove a derived
	// evidence record whose serialized scope names only the parent interface.
	// Authenticate that envelope from the child's retained EvidenceIDs instead
	// of widening the lease to every evidence record owned by the interface.
	allowedEvidence := scheduledInterfaceEvidenceIDs(before, allowed)
	for id := range scheduledInterfaceEvidenceIDs(after, allowed) {
		allowedEvidence[id] = true
	}
	allowedAcceptance := scheduledDerivedAcceptanceIDs(before, after, allowed)
	// Removing an explicitly scheduled child necessarily changes the retained
	// parent's membership envelope as well as deleting the child definition.
	// That envelope change is host-derived, not extra model authority. Rung 151
	// scheduled out-me-anonymous, accepted its atomic removal, then falsely
	// rejected the resulting if-me reference-list change as collateral damage.
	// Authorize only the old parent of an exact scheduled child that disappeared;
	// adding an unknown child still requires explicit parent authority, and the
	// atomic operation allowlist remains the stricter mutation boundary.
	removedChildEnvelopes := map[string]bool{}
	for id := range oldIndex.hashes {
		baseID, _, _ := strings.Cut(id, "@")
		if !allowed[id] && !allowed[baseID] {
			continue
		}
		if _, stillPresent := newIndex.hashes[id]; stillPresent {
			continue
		}
		if parent := oldIndex.parent[id]; parent != "" {
			removedChildEnvelopes[parent] = true
		}
	}
	// Adding an unresolved leaf whose exact scope_id is assigned necessarily
	// changes the owning interface's child-membership envelope. The new leaf is
	// itself authorized below only through that exact scope_id; allow the
	// resulting owner reference change without broadening authority to the owner
	// or any sibling. This is the additive counterpart to the removal envelope
	// above and lets a repair preserve a logical input while marking its wire
	// binding as an implementation choice.
	addedScopedChildEnvelopes := map[string]bool{}
	for id := range newIndex.hashes {
		if _, existed := oldIndex.hashes[id]; existed {
			continue
		}
		_, scopeID, scoped := strings.Cut(id, "@")
		if !scoped || !allowed[scopeID] {
			continue
		}
		if parent := newIndex.parent[id]; parent != "" {
			addedScopedChildEnvelopes[parent] = true
		}
	}
	// A planning graph retains earlier accepted projections. Removing an exact
	// scheduled child from the current candidate therefore may leave that child
	// present in history, so presence alone cannot identify the owner-envelope
	// write. Authorize the child's unchanged owner only when the owner's
	// intrinsic (non-child-reference) content is byte-identical. This admits the
	// collection membership change while continuing to reject scalar edits to
	// the owner and all sibling artifacts.
	scheduledChildEnvelopes := map[string]bool{}
	for childID := range oldIndex.hashes {
		baseID, _, _ := strings.Cut(childID, "@")
		if !allowed[childID] && !allowed[baseID] {
			continue
		}
		oldParent, newParent := oldIndex.parent[childID], newIndex.parent[childID]
		if oldParent == "" || oldParent != newParent {
			continue
		}
		if oldIndex.intrinsicHashes[oldParent] != "" && oldIndex.intrinsicHashes[oldParent] == newIndex.intrinsicHashes[oldParent] {
			scheduledChildEnvelopes[oldParent] = true
		}
	}
	all := map[string]bool{}
	for id := range oldIndex.hashes {
		all[id] = true
	}
	for id := range newIndex.hashes {
		all[id] = true
	}
	changed := []string{}
	for id := range all {
		if oldIndex.hashes[id] == newIndex.hashes[id] {
			continue
		}
		changed = append(changed, id)
		baseID, scopeID, _ := strings.Cut(id, "@")
		// Rebuilding a verification aggregate can rebind an unchanged derived
		// relation assertion to the successor phase-node envelope. Its intrinsic
		// assertion is still byte-identical and model-inert. Treat only that
		// provenance/reference churn as host-owned; a semantic field change alters
		// intrinsicHashes and continues to fail closed.
		// Relation assertions are host-derived, not model-authored, and this is
		// unconditional (PIPE-149k).
		//
		// applyModelVerificationPhase's coordinator derivation builds every one
		// of them from a semantic relation -- the ID is literally
		// "assert-"+relationID, and the kind, operands and dependencies are all
		// computed from that relation. The verification repair schema returns
		// `contract_assertions`, whose IDs are `verify-*`. A model CANNOT
		// author, name or edit an `assert-relation-*` artifact, so a change in
		// one is always the host re-deriving after a relation moved, and never
		// a breach of the model's lease.
		//
		// Two narrower closures used to live here: one for an assertion whose
		// intrinsic hash was unchanged, and one for when the reviewer had
		// scheduled the whole verification aggregate. Both were special cases of
		// this same fact, and between them they left the ordinary case open --
		// an exact leaf repair that legitimately changes a relation, whose
		// assertion the host then re-derives with a DIFFERENT intrinsic hash.
		// Rung 151's 2026-08-22 pass 5 is that case: it cleared all six phases
		// with zero rejections, then spent its verification repair epoch
		// retrying `assert-relation-step-order` and
		// `assert-relation-step-feasibility` under PIPE-149g's bounded retry.
		// The retry is futile by construction, which is the test for whether a
		// refusal should retry or be excused.
		//
		// What still fails closed: everything the model does author. A
		// `verify-*` requirement assertion, an interface artifact, a semantic
		// relation and every other leaf remain inside the lease.
		hostDerivedRelationAssertion := strings.HasPrefix(baseID, "assert-relation-")
		// Architecture boundaries are compiled from the component partition;
		// the architecture response schema has no boundary field and a model can
		// neither author nor target one. Repartitioning an exactly leased
		// component necessarily regenerates these records, so they belong to the
		// host transaction envelope just like relation assertions.
		hostDerivedArchitectureBoundary := strings.HasPrefix(baseID, "boundary-semantic-")
		if global || allowed[id] || allowed[baseID] || allowedAddedRelations[baseID] || hostWiringRelations[baseID] || allowedRequirementAssertions[baseID] || allowedEvidence[baseID] || allowedAcceptance[baseID] || executionRepairArtifacts[baseID] || hostDerivedRelationAssertion || hostDerivedArchitectureBoundary || (scopeID != "" && allowed[scopeID]) || removedChildEnvelopes[id] || addedScopedChildEnvelopes[id] || scheduledChildEnvelopes[id] {
			continue
		}
		parent := newIndex.parent[id]
		if parent == "" {
			parent = oldIndex.parent[id]
		}
		for parent != "" && !allowed[parent] {
			next := newIndex.parent[parent]
			if next == "" {
				next = oldIndex.parent[parent]
			}
			parent = next
		}
		if parent == "" {
			return planningObservedScope{}, fmt.Errorf("%w %q",
				errPlanningRepairUnscheduledArtifact, id)
		}
	}
	slices.Sort(changed)
	if len(changed) == 0 {
		return planningObservedScope{}, errPlanningRepairNoObservableChange
	}
	encoded, _ := json.Marshal(changed)
	return planningObservedScope{ChangedIDs: changed, Hash: textSHA(string(encoded))}, nil
}

// scheduledDerivedAcceptanceIDs admits only host-recompiled binding changes.
// Atomic interface repair can split or rename an output while the exact
// acceptance bytes stay immutable; parseInterfaceAcceptance then rebinds those
// bytes to the new logical output IDs. That is a derived closure of the leased
// output write, not new model authority. Surface identity, raw input/output and
// every other oracle field must remain byte-for-byte equal, and at least one
// old/new binding must be explicitly scheduled. Any raw-oracle mutation stays
// outside the lease and is refused by the ordinary scope gate.
func scheduledDerivedAcceptanceIDs(before, after planning.Graph, allowed map[string]bool) map[string]bool {
	collect := func(graph planning.Graph) map[string]planning.InterfaceAcceptanceVector {
		result := map[string]planning.InterfaceAcceptanceVector{}
		for _, node := range graph.Nodes {
			if node.State != planning.NodeAccepted || node.Interface == nil {
				continue
			}
			for _, vector := range node.Interface.AcceptanceVectors {
				result[vector.ID] = vector
			}
		}
		return result
	}
	oldVectors, newVectors := collect(before), collect(after)
	result := map[string]bool{}
	for id, next := range newVectors {
		prior, exists := oldVectors[id]
		if !exists || reflect.DeepEqual(prior, next) {
			continue
		}
		priorBindings, nextBindings := append([]planning.InterfaceAcceptanceInput(nil), prior.InputBindings...), append([]planning.InterfaceAcceptanceInput(nil), next.InputBindings...)
		priorOutputs, nextOutputs := append([]planning.InterfaceAcceptanceOutput(nil), prior.OutputBindings...), append([]planning.InterfaceAcceptanceOutput(nil), next.OutputBindings...)
		prior.InputBindings, prior.OutputBindings = nil, nil
		next.InputBindings, next.OutputBindings = nil, nil
		if !reflect.DeepEqual(prior, next) {
			continue
		}
		leasedBinding := allowed[prior.SurfaceID]
		for _, binding := range append(priorBindings, nextBindings...) {
			leasedBinding = leasedBinding || allowed[binding.InputID]
		}
		for _, binding := range append(priorOutputs, nextOutputs...) {
			leasedBinding = leasedBinding || allowed[binding.OutputID]
		}
		if leasedBinding {
			result[id] = true
		}
	}
	return result
}

// scheduledExecutionRepairArtifactIDs carries exact reviewer authority across
// the revisioned IDs of two execution aggregates. A finding on an execution
// unit authorizes replacement of the model-authored file DAG. That replacement
// necessarily rebinds the coordinator-owned implementation-choice verifier to
// the successor unit IDs, so its assertion envelope is included as a derived
// write. A finding on the choice verifier also reaches the units that implement
// and test those choices. Neither direction grants authority over upstream
// interface, semantic, architecture, or oracle artifacts; unauthorized choice
// decisions are restored before this scope check runs.
func scheduledExecutionRepairArtifactIDs(before, after planning.Graph, allowed map[string]bool) map[string]bool {
	unitAggregate, choiceAggregate := false, false
	for _, node := range before.Nodes {
		if node.Phase != planning.PhaseExecution {
			continue
		}
		if node.Execution != nil && (allowed[node.ID] || allowed[node.Execution.ID]) {
			unitAggregate = true
		}
		if node.Verification != nil && allowed[node.ID] && strings.Contains(node.Verification.Strategy, "implementation-choice") {
			choiceAggregate = true
		}
	}
	result := map[string]bool{}
	for _, graph := range []planning.Graph{before, after} {
		for _, node := range graph.Nodes {
			if node.Phase != planning.PhaseExecution {
				continue
			}
			if unitAggregate && node.Execution != nil {
				result[node.ID] = true
				result[node.Execution.ID] = true
			}
			if (choiceAggregate || unitAggregate) && node.Verification != nil && strings.Contains(node.Verification.Strategy, "implementation-choice") {
				result[node.ID] = true
				for _, assertion := range node.Verification.ChoiceAssertions {
					result[assertion.ID] = true
				}
			}
			// PIPE-174n. A choice lease reaches the units that carry the
			// choices: every implementation choice names a production unit
			// that implements it and a test unit that verifies it, so a
			// repair to a choice assertion necessarily rewrites those units'
			// tests. Rung 6 sealed a plan, drew a choice-assertion finding,
			// and every one of ten repair turns was refused for touching
			// "unit-main-test" -- the only artifact that could satisfy the
			// finding -- until the breaker abandoned the cascade
			// (2026-08-27). The aggregate granularity matches unitAggregate
			// above; collateral damage stays caught by the L9 re-review.
			if choiceAggregate && node.Execution != nil {
				result[node.ID] = true
				result[node.Execution.ID] = true
			}
		}
	}
	return result
}

// hostRecompiledSemanticWiringIDs authorizes semantic relations whose only
// change is a dependency-list delta the host's invariant compiler derived from
// a scheduled relation edit. See the call site for the rung 100 r16 account.
func hostRecompiledSemanticWiringIDs(before, after planning.Graph, allowed, addedRelations map[string]bool) map[string]bool {
	collect := func(graph planning.Graph) map[string]planning.SemanticRelation {
		relations := map[string]planning.SemanticRelation{}
		for _, node := range graph.Nodes {
			if node.Semantics == nil || node.State != planning.NodeAccepted {
				continue
			}
			for _, relation := range node.Semantics.Relations {
				relations[relation.ID] = relation
			}
		}
		return relations
	}
	oldRelations, newRelations := collect(before), collect(after)
	memberAuthorized := func(id string) bool {
		return allowed[id] || addedRelations[id] || id == "relation-supported-operators"
	}
	result := map[string]bool{}
	for id, updated := range newRelations {
		previous, exists := oldRelations[id]
		if !exists || allowed[id] {
			continue
		}
		if previous.Kind != updated.Kind || previous.SubjectSourceID != updated.SubjectSourceID ||
			!slices.Equal(previous.SourceIDs, updated.SourceIDs) || !slices.Equal(previous.Operators, updated.Operators) ||
			previous.Provenance != updated.Provenance || slices.Equal(previous.RelationIDs, updated.RelationIDs) {
			continue
		}
		authorized := true
		for _, member := range updated.RelationIDs {
			if !slices.Contains(previous.RelationIDs, member) && !memberAuthorized(member) {
				authorized = false
			}
		}
		for _, member := range previous.RelationIDs {
			if !slices.Contains(updated.RelationIDs, member) && !memberAuthorized(member) {
				authorized = false
			}
		}
		if authorized {
			result[id] = true
		}
	}
	return result
}

func scheduledAddedSemanticRelationIDs(before, after planning.Graph, allowed map[string]bool) map[string]bool {
	existing := map[string]bool{}
	for _, node := range before.Nodes {
		if node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			existing[relation.ID] = true
		}
	}
	sources := map[string]planning.SemanticSource{}
	for _, node := range after.Nodes {
		if node.Interface == nil {
			continue
		}
		for id, source := range planning.InterfaceSemanticCatalog(node.ID, *node.Interface) {
			sources[id] = source
		}
	}
	// Rung 100 r16 (2026-08-29): a hostile finding can demand a NEW contract
	// on a subject the reviewer leased only through an existing relation.
	// missing-codegen-execution-preservation-contract scheduled exactly
	// relation-codegen-order, and the model's add-relation used that
	// relation's own subject (the codegen-order deferred fact) — refused
	// three times until the group died, because creation authority knew only
	// the subject's OriginalID and SurfaceID. Authority over a scheduled
	// relation extends to minting a sibling relation on the SAME exact
	// subject; unrelated subjects still require their own scheduling.
	scheduledSubjects := map[string]bool{}
	for _, node := range before.Nodes {
		if node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			if allowed[relation.ID] && relation.SubjectSourceID != "" {
				scheduledSubjects[relation.SubjectSourceID] = true
			}
		}
	}
	result := map[string]bool{}
	for _, node := range after.Nodes {
		if node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			if existing[relation.ID] {
				continue
			}
			if scheduledSubjects[relation.SubjectSourceID] {
				result[relation.ID] = true
				continue
			}
			subject, ok := sources[relation.SubjectSourceID]
			if ok && (allowed[subject.OriginalID] || allowed[subject.SurfaceID]) {
				result[relation.ID] = true
				continue
			}
			// Rung 100 r20: checker-rejection-classes-not-defined leased the
			// enumerated unresolved leaves, and the model discharged it with
			// new constraints whose SOURCES cite those leaves while the
			// subject is the (unscheduled) language deferred fact. Citing a
			// scheduled source IS discharging the finding — the lease named
			// the leaf so relations binding it could exist. Any cited source
			// whose original id or surface is scheduled authorizes the mint.
			for _, sourceID := range relation.SourceIDs {
				if cited, held := sources[sourceID]; held &&
					(allowed[cited.OriginalID] || allowed[sourceID]) {
					result[relation.ID] = true
					break
				}
			}
		}
	}
	return result
}

func scheduledInterfaceEvidenceIDs(graph planning.Graph, allowed map[string]bool) map[string]bool {
	result := map[string]bool{}
	add := func(id string, evidenceIDs []string) {
		if !allowed[id] {
			return
		}
		for _, evidenceID := range evidenceIDs {
			if evidenceID != "" {
				result[evidenceID] = true
			}
		}
	}
	for _, node := range graph.Nodes {
		if node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, input := range surface.Inputs {
				add(input.ID, input.EvidenceIDs)
			}
			for _, output := range surface.Outputs {
				add(output.ID, output.EvidenceIDs)
			}
			for _, status := range surface.Statuses {
				add(status.ID, status.EvidenceIDs)
			}
			for _, grammar := range surface.Grammars {
				add(grammar.ID, grammar.EvidenceIDs)
				for _, segment := range grammar.Segments {
					add(segment.ID, segment.EvidenceIDs)
				}
			}
		}
		for _, deferred := range node.Interface.DeferredSemantics {
			add(deferred.ID, deferred.EvidenceIDs)
		}
	}
	return result
}
