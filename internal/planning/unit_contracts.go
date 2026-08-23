package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
)

// Host-compiled behavior-unit contracts (PIPE-151g, first slice).
//
// A BehaviorUnit is an ID with a class and pointers into the relation
// layer — a label. The registry's atom, the thing the reuse thesis
// compounds on, is a CONTRACT: inputs, outputs, invariants, dependencies.
// Until now nothing connected the two: the plan's semantic content
// evaporated at the source boundary and every downstream system re-derived
// meaning from source on its own, which is the disagreement the operator's
// audits keep finding.
//
// The scope here is deliberately the half that cannot hurt: the contract
// is COMPILED, not authored. Every field is a deterministic projection of
// what the reviewed graph already holds — the model produces nothing new,
// no phase gains schema, no gate gains a rule, and a graph that compiled
// yesterday compiles identically today plus contracts. Model-authored
// contract fields were considered and rejected: each new required field is
// a new way for a 1-3 minute codex turn to fail, which is the exact class
// PIPE-151bd and PIPE-151bp just removed.

// UnitContract is one behavior unit's compiled contract: the semantic
// content its relations reach, projected by source role, plus its
// composition edges. It travels inside the sealed CompiledPlan, so the
// synthesis instruction, later verification, and eventually the registry
// (PIPE-151m/151s, not wired yet) can all read the SAME object.
type UnitContract struct {
	UnitID      string `json:"unit_id"`
	ComponentID string `json:"component_id,omitempty"`
	Class       string `json:"class,omitempty"`
	// Inputs, Outputs, Transitions, and Invariants are the requirement's own
	// words, reached through the unit's relations: sources with role input,
	// output, segment, and acceptance/deferred respectively. They are
	// verbatim quotations — authority stays with the requirement, exactly as
	// the semantics validator demands of the graph itself.
	Inputs      []string `json:"inputs,omitempty"`
	Outputs     []string `json:"outputs,omitempty"`
	Transitions []string `json:"transitions,omitempty"`
	Invariants  []string `json:"invariants,omitempty"`
	// DependsOn names the units this unit composes or requires, from the
	// reviewed BehaviorDependency edges — the composition layout, carried
	// on the unit instead of rediscovered from call graphs at registration.
	DependsOn []string `json:"depends_on,omitempty"`
	// OracleRelationIDs are the verification attachments naming which
	// relations judge this unit.
	OracleRelationIDs []string `json:"oracle_relation_ids,omitempty"`
	// ContractSHA256 is the digest of everything above, canonically
	// encoded — the stable identity a registry row or a recall key can
	// carry once PIPE-151m consumes it.
	ContractSHA256 string `json:"contract_sha256"`
}

// CompileUnitContracts derives one contract per behavior unit from the
// already-assembled implementation context. Pure and deterministic over
// its argument: same context, same contracts, same digests.
func CompileUnitContracts(context ImplementationContext) []UnitContract {
	sources := map[string]SemanticSource{}
	for _, source := range context.SemanticSources {
		sources[source.ID] = source
	}
	relations := map[string]SemanticRelation{}
	for _, relation := range context.SemanticRelations {
		relations[relation.ID] = relation
	}
	contracts := make([]UnitContract, 0, len(context.BehaviorUnits))
	for _, unit := range context.BehaviorUnits {
		contract := UnitContract{
			UnitID: unit.ID, ComponentID: unit.ComponentID, Class: unit.Class,
		}
		buckets := map[string]map[string]bool{}
		admit := func(sourceID string) {
			source, ok := sources[sourceID]
			if !ok || source.Text == "" {
				return
			}
			role := source.Role
			if role == "deferred" {
				role = "acceptance"
			}
			if buckets[role] == nil {
				buckets[role] = map[string]bool{}
			}
			buckets[role][source.Text] = true
		}
		for _, relationID := range unit.SemanticRelationIDs {
			relation, ok := relations[relationID]
			if !ok {
				continue
			}
			admit(relation.SubjectSourceID)
			for _, sourceID := range relation.SourceIDs {
				admit(sourceID)
			}
		}
		contract.Inputs = sortedBucket(buckets["input"])
		contract.Outputs = sortedBucket(buckets["output"])
		contract.Transitions = sortedBucket(buckets["segment"])
		contract.Invariants = sortedBucket(buckets["acceptance"])
		for _, dependency := range context.BehaviorDependencies {
			if dependency.FromUnitID == unit.ID {
				contract.DependsOn = append(contract.DependsOn, dependency.ToUnitID)
			}
		}
		slices.Sort(contract.DependsOn)
		for _, attachment := range context.OracleAttachments {
			if attachment.UnitID == unit.ID {
				contract.OracleRelationIDs = append(contract.OracleRelationIDs, attachment.RelationID)
			}
		}
		slices.Sort(contract.OracleRelationIDs)
		contract.ContractSHA256 = unitContractDigest(contract)
		contracts = append(contracts, contract)
	}
	slices.SortFunc(contracts, func(a, b UnitContract) int {
		return strings.Compare(a.UnitID, b.UnitID)
	})
	return contracts
}

func sortedBucket(bucket map[string]bool) []string {
	if len(bucket) == 0 {
		return nil
	}
	values := make([]string, 0, len(bucket))
	for value := range bucket {
		values = append(values, value)
	}
	slices.Sort(values)
	return values
}

// unitContractDigest hashes the contract with its own digest field empty,
// so the digest covers exactly the content and nothing self-referential.
func unitContractDigest(contract UnitContract) string {
	contract.ContractSHA256 = ""
	body, _ := json.Marshal(contract)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
