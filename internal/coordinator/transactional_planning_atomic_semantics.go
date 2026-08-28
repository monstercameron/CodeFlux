package coordinator

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
)

type semanticsRepairOperation struct {
	Op              string   `json:"op"`
	RelationID      string   `json:"relation_id"`
	Kind            string   `json:"kind"`
	SubjectSourceID string   `json:"subject_source_id"`
	SourceIDs       []string `json:"source_ids"`
	RelationIDs     []string `json:"relation_ids"`
	MemberID        string   `json:"member_id"`
}

type semanticsRepairAnswer struct {
	Operations []semanticsRepairOperation `json:"operations"`
}

func semanticsRepairPhaseSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name:        "planning_semantics_atomic_repair",
		Strict:      true,
		Description: "atomic operations against retained semantic relations and dependency members",
		Schema:      json.RawMessage(`{"type":"object","properties":{"operations":{"type":"array","minItems":1,"maxItems":64,"items":{"type":"object","properties":{"op":{"type":"string","enum":["add-relation","add-source-id","add-relation-id","remove-source-id","remove-relation-id","replace-kind","replace-subject-source-id"]},"relation_id":{"type":"string","pattern":"^relation-[a-z0-9-]+$","maxLength":100},"kind":{"type":"string","maxLength":40},"subject_source_id":{"type":"string","maxLength":240},"source_ids":{"type":"array","maxItems":16,"items":{"type":"string","maxLength":240}},"relation_ids":{"type":"array","maxItems":16,"items":{"type":"string","maxLength":100}},"member_id":{"type":"string","maxLength":240}},"required":["op","relation_id","kind","subject_source_id","source_ids","relation_ids","member_id"],"additionalProperties":false}}},"required":["operations"],"additionalProperties":false}`),
	}
}

func semanticsRepairInstruction() string {
	return `Repair only the assigned hostile-review group through atomic semantic operations. Never return a relations array and never reconstruct an existing relation. active_group_base_candidate is the immutable accepted relation document. For add-relation, supply relation_id, kind, subject_source_id, complete source_ids and complete relation_ids, with member_id="". For add-source-id or add-relation-id, name one existing relation_id and one member_id; all other value fields must be empty. For remove-source-id or remove-relation-id, choose the exact wrong member inside a relation explicitly leased by active_group.scheduled_surfaces; all other value fields must be empty. The host constrains which relations are writable, while you decide the correct member repair from the finding and current candidate. For replace-kind, set only relation_id and kind. For replace-subject-source-id, set only relation_id and subject_source_id. Existing source_ids and relation_ids are host-preserved automatically and cannot be lost by omission. Use the smallest operation set that fixes active_group.finding_ids; every unmentioned relation and member is immutable.`
}

func decodeSemanticsRepairAnswer(raw string) (semanticsRepairAnswer, []string, error) {
	// PIPE-151i: resolve string-vs-[]string and its inverse before the strict
	// decode, so a semantically exact answer is not a wasted paid turn.
	raw, corrections := normalizeRepairAnswerShapes(raw, semanticsRepairShapeExpectations())
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.DisallowUnknownFields()
	var answer semanticsRepairAnswer
	if err := decoder.Decode(&answer); err != nil {
		return answer, corrections, err
	}
	if len(answer.Operations) == 0 || len(answer.Operations) > 64 {
		return answer, corrections, errors.New("semantics repair requires 1..64 atomic operations")
	}
	return answer, corrections, nil
}

// applyAtomicSemanticsRepair turns atomic member edits into the existing typed
// delta representation. Only touched relations are returned, so the normal
// repair merger continues to preserve every omitted relation exactly.
func applyAtomicSemanticsRepair(frontier planning.Graph, raw string, allowed map[string]bool) (semanticsPhaseAnswer, []string, error) {
	answer, corrections, err := decodeSemanticsRepairAnswer(raw)
	if err != nil {
		return semanticsPhaseAnswer{}, corrections, err
	}
	current := map[string]semanticRelationAnswer{}
	for _, node := range frontier.Nodes {
		if node.State != planning.NodeAccepted || node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			if _, exists := current[relation.ID]; exists {
				return semanticsPhaseAnswer{}, corrections, fmt.Errorf("semantics repair source repeats relation %q", relation.ID)
			}
			current[relation.ID] = semanticRelationAnswer{ID: relation.ID, Kind: relation.Kind, SubjectSourceID: relation.SubjectSourceID, SourceIDs: append([]string(nil), relation.SourceIDs...), RelationIDs: append([]string(nil), relation.RelationIDs...)}
		}
	}
	touched := map[string]bool{}
	emptyValues := func(operation semanticsRepairOperation) bool {
		return operation.Kind == "" && operation.SubjectSourceID == "" && len(operation.SourceIDs) == 0 && len(operation.RelationIDs) == 0
	}
	for _, operation := range answer.Operations {
		relation, exists := current[operation.RelationID]
		switch operation.Op {
		case "add-relation":
			if operation.MemberID != "" || operation.Kind == "" || operation.SubjectSourceID == "" {
				return semanticsPhaseAnswer{}, corrections, fmt.Errorf("invalid add-relation operation for %q", operation.RelationID)
			}
			proposed := semanticRelationAnswer{ID: operation.RelationID, Kind: operation.Kind, SubjectSourceID: operation.SubjectSourceID, SourceIDs: append([]string(nil), operation.SourceIDs...), RelationIDs: append([]string(nil), operation.RelationIDs...)}
			if exists {
				if relation.Kind != proposed.Kind || relation.SubjectSourceID != proposed.SubjectSourceID || !slices.Equal(relation.SourceIDs, proposed.SourceIDs) || !slices.Equal(relation.RelationIDs, proposed.RelationIDs) {
					return semanticsPhaseAnswer{}, corrections, fmt.Errorf("add-relation changed existing relation %q", operation.RelationID)
				}
				// Exact replay from a later hostile-review batch is a no-op. The
				// retained relation still participates in the typed delta so the
				// batch can close stale/recurrent findings after validation.
			} else {
				relation = proposed
			}
		case "add-source-id", "add-relation-id", "remove-source-id", "remove-relation-id":
			if !exists || operation.MemberID == "" || !emptyValues(operation) {
				return semanticsPhaseAnswer{}, corrections, fmt.Errorf("invalid %s operation for %q", operation.Op, operation.RelationID)
			}
			var members *[]string
			if operation.Op == "add-source-id" || operation.Op == "remove-source-id" {
				members = &relation.SourceIDs
			} else {
				members = &relation.RelationIDs
			}
			index := slices.Index(*members, operation.MemberID)
			if strings.HasPrefix(operation.Op, "add-") {
				if index < 0 {
					*members = append(*members, operation.MemberID)
				}
			} else {
				if index < 0 {
					// Symmetric with add-: the operation's postcondition -- the
					// member absent from this relation -- already holds, so the
					// operation is satisfied, not invalid. Rung 150 r11 burned
					// five identical rejections and an abandoned cascade on
					// exactly this refusal. If the model misdiagnosed which
					// relation holds the wrong member, the delta either still
					// changes something real, or the no-observable-change
					// bounded retry and the fresh L9 review catch it -- both
					// cheaper than a dead cascade.
					corrections = append(corrections, fmt.Sprintf(
						"%s: member %q is already absent from %q, so the operation's postcondition holds",
						operation.Op, operation.MemberID, operation.RelationID))
				} else {
					*members = append((*members)[:index:index], (*members)[index+1:]...)
				}
			}
		case "replace-kind":
			if !exists || operation.Kind == "" || operation.MemberID != "" || operation.SubjectSourceID != "" || len(operation.SourceIDs) != 0 || len(operation.RelationIDs) != 0 {
				return semanticsPhaseAnswer{}, corrections, fmt.Errorf("invalid replace-kind operation for %q", operation.RelationID)
			}
			relation.Kind = operation.Kind
		case "replace-subject-source-id":
			if !exists || operation.SubjectSourceID == "" || operation.MemberID != "" || operation.Kind != "" || len(operation.SourceIDs) != 0 || len(operation.RelationIDs) != 0 {
				return semanticsPhaseAnswer{}, corrections, fmt.Errorf("invalid replace-subject-source-id operation for %q", operation.RelationID)
			}
			relation.SubjectSourceID = operation.SubjectSourceID
		default:
			return semanticsPhaseAnswer{}, corrections, fmt.Errorf("unsupported semantics repair operation %q", operation.Op)
		}
		current[operation.RelationID] = relation
		touched[operation.RelationID] = true
	}
	delta := semanticsPhaseAnswer{}
	for id := range touched {
		delta.Relations = append(delta.Relations, current[id])
	}
	slices.SortFunc(delta.Relations, func(a, b semanticRelationAnswer) int { return strings.Compare(a.ID, b.ID) })
	encoded, err := json.Marshal(delta)
	if err != nil {
		return semanticsPhaseAnswer{}, corrections, err
	}
	answer2, decodeErr := decodeSemanticsPhaseAnswer(string(encoded), allowed)
	return answer2, corrections, decodeErr
}
