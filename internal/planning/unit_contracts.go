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
	UnitKind    string `json:"unit_kind,omitempty"`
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
	DependsOn   []string   `json:"depends_on,omitempty"`
	InputPorts  []UnitPort `json:"input_ports,omitempty"`
	OutputPorts []UnitPort `json:"output_ports,omitempty"`
	// OracleRelationIDs are the verification attachments naming which
	// relations judge this unit.
	OracleRelationIDs []string `json:"oracle_relation_ids,omitempty"`
	// ContractSHA256 is the digest of everything above, canonically
	// encoded — the stable identity a registry row or a recall key can
	// carry once PIPE-151m consumes it.
	ContractSHA256 string `json:"contract_sha256"`
}

// UnitPort is a typed cross-unit value edge compiled from a semantic relation
// reference. It prevents a consumer contract from inheriting the producer's
// original interface inputs when what actually crosses the boundary is a
// computed result.
type UnitPort struct {
	ID         string      `json:"id"`
	Direction  string      `json:"direction"`
	Domain     InputDomain `json:"domain"`
	SourceID   string      `json:"source_id"`
	RelationID string      `json:"relation_id"`
	PeerUnitID string      `json:"peer_unit_id"`
	Type       string      `json:"type"`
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
			UnitID: unit.ID, ComponentID: unit.ComponentID, Class: unit.Class, UnitKind: unit.UnitKind,
		}
		buckets := map[string]map[string]bool{}
		admit := func(sourceID, relationKind string, subject bool) {
			source, ok := sources[sourceID]
			if !ok || source.Text == "" {
				return
			}
			role := source.Role
			// A state-flow subject names the value that crosses an internal
			// behavior boundary. Its source record may also be the external CLI
			// stdout declaration, but copying that record into the producer's
			// general Outputs leaks interaction semantics into a reusable domain
			// atom. The typed OutputPort below is the producer contract; only the
			// unit that owns output-binding exposes the external output object.
			if role == "output" && relationKind == "state-flow" {
				return
			}
			if role == "deferred" {
				role = "acceptance"
			}
			// An internal value is this unit's OUTPUT only when the relation
			// OWNS it as its subject. A cited internal value is a consumed
			// upstream value (the fourth state-flow rung's typed dataflow) —
			// rung 100 r18's compiled contracts listed every prior stage's
			// output as the downstream unit's own, one stage off across the
			// whole pipeline (adversarial critique #1, P1-5).
			if role == "internal-value" {
				if subject {
					role = "output"
				} else {
					role = "input"
				}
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
			admit(relation.SubjectSourceID, relation.Kind, true)
			for _, sourceID := range relation.SourceIDs {
				admit(sourceID, relation.Kind, false)
			}
		}
		contract.Inputs = sortedBucket(buckets["input"])
		contract.Outputs = sortedBucket(buckets["output"])
		contract.Transitions = sortedBucket(buckets["segment"])
		contract.Invariants = sortedBucket(buckets["acceptance"])
		for _, dependency := range context.BehaviorDependencies {
			if dependency.ToUnitID == unit.ID {
				contract.DependsOn = append(contract.DependsOn, dependency.FromUnitID)
			}
		}
		slices.Sort(contract.DependsOn)
		contract.InputPorts, contract.OutputPorts = compileUnitPorts(unit.ID, context, sources, relations)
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

func compileUnitPorts(unitID string, context ImplementationContext, sources map[string]SemanticSource, relations map[string]SemanticRelation) ([]UnitPort, []UnitPort) {
	unitRelations := map[string]map[string]bool{}
	for _, unit := range context.BehaviorUnits {
		unitRelations[unit.ID] = map[string]bool{}
		for _, relationID := range unit.SemanticRelationIDs {
			unitRelations[unit.ID][relationID] = true
		}
	}
	inputs, outputs := []UnitPort{}, []UnitPort{}
	for _, dependency := range context.BehaviorDependencies {
		if dependency.FromUnitID != unitID && dependency.ToUnitID != unitID {
			continue
		}
		for targetRelationID := range unitRelations[dependency.ToUnitID] {
			target := relations[targetRelationID]
			for _, referencedID := range target.RelationIDs {
				if !unitRelations[dependency.FromUnitID][referencedID] {
					continue
				}
				referenced := relations[referencedID]
				source := sources[referenced.SubjectSourceID]
				domain := semanticSourceDomain(source)
				portType := semanticRelationPortType(source, referenced, sources)
				baseID := "port-" + dependency.FromUnitID + "-to-" + dependency.ToUnitID + "-" + referencedID
				if unitID == dependency.FromUnitID {
					outputs = append(outputs, UnitPort{ID: baseID, Direction: "output", Domain: domain, SourceID: source.ID, RelationID: referencedID, PeerUnitID: dependency.ToUnitID, Type: portType})
				}
				if unitID == dependency.ToUnitID {
					inputs = append(inputs, UnitPort{ID: baseID, Direction: "input", Domain: domain, SourceID: source.ID, RelationID: referencedID, PeerUnitID: dependency.FromUnitID, Type: portType})
				}
			}
		}
	}
	// Citation-carried dataflow (rung 100 r18): a downstream state-flow cites
	// the upstream surface's internal-value in its SourceIDs, and the quotient
	// authority derives dependencies from exactly that (plus the owner's
	// output-binding). Deriving ports only from RelationIDs references left
	// those dependencies portless, and the compiler refused every one as
	// having no typed semantic value port. The typed value crossing the edge
	// is the cited source itself.
	subjectOwner := map[string]string{}
	for id, relation := range relations {
		if (relation.Kind == "state-flow" || relation.Kind == "output-binding") && relation.SubjectSourceID != "" {
			subjectOwner[relation.SubjectSourceID] = id
		}
	}
	outputBindingOf := map[string]string{}
	for id, relation := range relations {
		if relation.Kind != "output-binding" {
			continue
		}
		for _, prerequisite := range relation.RelationIDs {
			if relations[prerequisite].Kind == "state-flow" {
				outputBindingOf[prerequisite] = id
			}
		}
	}
	appendCitationPort := func(dependency BehaviorDependency, ownedRelationID string, valueSource SemanticSource) {
		portType := semanticRelationPortType(valueSource, relations[ownedRelationID], sources)
		baseID := "port-" + dependency.FromUnitID + "-to-" + dependency.ToUnitID + "-" + ownedRelationID
		if unitID == dependency.FromUnitID {
			outputs = append(outputs, UnitPort{ID: baseID, Direction: "output", Domain: semanticSourceDomain(valueSource), SourceID: valueSource.ID, RelationID: ownedRelationID, PeerUnitID: dependency.ToUnitID, Type: portType})
		}
		if unitID == dependency.ToUnitID {
			inputs = append(inputs, UnitPort{ID: baseID, Direction: "input", Domain: semanticSourceDomain(valueSource), SourceID: valueSource.ID, RelationID: ownedRelationID, PeerUnitID: dependency.FromUnitID, Type: portType})
		}
	}
	for _, dependency := range context.BehaviorDependencies {
		if dependency.FromUnitID != unitID && dependency.ToUnitID != unitID {
			continue
		}
		for targetRelationID := range unitRelations[dependency.ToUnitID] {
			target := relations[targetRelationID]
			if target.Kind != "state-flow" {
				continue
			}
			for _, sourceID := range target.SourceIDs {
				ownerID, owned := subjectOwner[sourceID]
				if !owned || ownerID == targetRelationID {
					continue
				}
				if unitRelations[dependency.FromUnitID][ownerID] {
					appendCitationPort(dependency, ownerID, sources[sourceID])
				}
				if bindingID, bound := outputBindingOf[ownerID]; bound && unitRelations[dependency.FromUnitID][bindingID] {
					appendCitationPort(dependency, bindingID, sources[relations[bindingID].SubjectSourceID])
				}
			}
		}
	}
	slices.SortFunc(inputs, func(a, b UnitPort) int { return strings.Compare(a.ID, b.ID) })
	slices.SortFunc(outputs, func(a, b UnitPort) int { return strings.Compare(a.ID, b.ID) })
	inputs = slices.CompactFunc(inputs, func(a, b UnitPort) bool { return a.ID == b.ID })
	outputs = slices.CompactFunc(outputs, func(a, b UnitPort) bool { return a.ID == b.ID })
	return inputs, outputs
}

func semanticRelationPortType(source SemanticSource, relation SemanticRelation, sources map[string]SemanticSource) string {
	if source.Type != "" {
		return source.Type
	}
	if source.Role == "segment" && len(source.RelatedIDs) != 0 {
		fields := make([]string, 0, len(source.RelatedIDs))
		for _, id := range source.RelatedIDs {
			domain := semanticSourceDomain(sources[id])
			fields = append(fields, string(domain))
		}
		return "record<" + strings.Join(fields, ",") + ">"
	}
	if domain := semanticSourceDomain(source); domain != DomainOther {
		return string(domain)
	}
	// A pipeline intermediate with no declared domain still has a NAME. Typing
	// every stage handoff "semantic<state-flow>" collapsed tokens, parsed
	// programs, checked programs and generated code into one anonymous bucket
	// (adversarial critique #1, P1-4); the owned identity keeps each stage's
	// value distinct so two implementers cannot silently interchange them.
	if (source.Role == "internal-value" || source.Role == "output") && source.OriginalID != "" {
		return "value<" + source.OriginalID + ">"
	}
	return "semantic<" + relation.Kind + ">"
}

func semanticSourceDomain(source SemanticSource) InputDomain {
	if source.Domain != "" {
		return source.Domain
	}
	var typed struct {
		Domain InputDomain
	}
	if json.Unmarshal([]byte(source.Text), &typed) == nil && typed.Domain != "" {
		return typed.Domain
	}
	return DomainOther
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
