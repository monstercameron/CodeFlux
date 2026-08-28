package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

// InterfaceChoiceResolutionStateSHA256 binds a repair proposal to the exact
// semantic field value it read. A nil prior is a stable absent-value hash.
// Revision-scoped execution and verification owner IDs are excluded.
func InterfaceChoiceResolutionStateSHA256(resolution *InterfaceChoiceResolution) string {
	state := any(struct {
		State string `json:"state"`
	}{State: "absent"})
	if resolution != nil {
		state = struct {
			UnresolvedID      string               `json:"unresolved_id"`
			Decision          string               `json:"decision"`
			Provenance        ClaimProvenanceClass `json:"provenance"`
			NumericContract   *NumericContract     `json:"numeric_contract,omitempty"`
			NumericContractID string               `json:"numeric_contract_id,omitempty"`
		}{resolution.UnresolvedID, resolution.Decision, resolution.Provenance, resolution.NumericContract, resolution.NumericContractID}
	}
	encoded, _ := json.Marshal(state)
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:])
}

// ResolveInterfaceChoices is the coordinator-owned production transition that
// binds implementation choices only after execution and independent
// verification nodes exist. A provider cannot manufacture those authorities.
func ResolveInterfaceChoices(graph Graph, resolutions []InterfaceChoiceResolution) (Graph, error) {
	if err := graph.Validate(); err != nil {
		return Graph{}, err
	}
	if len(resolutions) == 0 {
		return Graph{}, errors.New("no interface choice resolutions supplied")
	}
	priorByChoice := map[string]InterfaceChoiceResolution{}
	for _, prior := range graph.InterfaceResolutions {
		priorByChoice[prior.UnresolvedID] = prior
	}
	prepared := append([]InterfaceChoiceResolution(nil), resolutions...)
	for index := range prepared {
		if prepared[index].ExpectedPriorSHA256 != "" {
			continue
		}
		prior, exists := priorByChoice[prepared[index].UnresolvedID]
		if exists {
			prepared[index].ExpectedPriorSHA256 = InterfaceChoiceResolutionStateSHA256(&prior)
		} else {
			prepared[index].ExpectedPriorSHA256 = InterfaceChoiceResolutionStateSHA256(nil)
		}
	}
	resolved := graph
	resolved.Revision++
	resolved.InterfaceResolutions = append(append([]InterfaceChoiceResolution(nil), graph.InterfaceResolutions...), prepared...)
	if err := resolved.Validate(); err != nil {
		return Graph{}, err
	}
	return resolved, nil
}
