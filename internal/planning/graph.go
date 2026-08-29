// Package planning defines the authoritative, revisioned planning graph.
// Model replies are proposals; only a graph that passes these deterministic
// invariants may be compiled into execution work.
package planning

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
)

const GraphSchemaVersion = 1

type PhaseKind string

const (
	PhaseDepth        PhaseKind = "depth"
	PhaseIntent       PhaseKind = "intent"
	PhaseInterface    PhaseKind = "interface"
	PhaseSemantics    PhaseKind = "semantics"
	PhaseArchitecture PhaseKind = "architecture"
	PhaseBehavior     PhaseKind = "behavior"
	PhaseVerification PhaseKind = "verification"
	PhaseExecution    PhaseKind = "execution"
)

var phaseOrder = []PhaseKind{
	PhaseDepth, PhaseIntent, PhaseInterface, PhaseSemantics,
	PhaseArchitecture, PhaseBehavior, PhaseVerification, PhaseExecution,
}

type NodeKind string

const (
	NodeArtifact     NodeKind = "artifact"
	NodeReconcile    NodeKind = "reconciliation"
	NodeVerification NodeKind = "verification"
	NodeExecution    NodeKind = "execution"
)

type NodeState string

const (
	NodeProposed    NodeState = "proposed"
	NodeAccepted    NodeState = "accepted"
	NodeInvalidated NodeState = "invalidated"
	NodeConflicting NodeState = "conflicting"
)

type AuthorityClass string

const (
	AuthorityUser        AuthorityClass = "user"
	AuthorityRepository  AuthorityClass = "repository"
	AuthorityCoordinator AuthorityClass = "coordinator"
	AuthorityModel       AuthorityClass = "model-proposal"
)

// ClaimProvenanceClass names why a semantic claim is allowed to exist. It is
// deliberately separate from AuthorityClass, which names the actor that wrote
// the record. A coordinator-authored record can still carry only an observed
// acceptance fact, and a model-authored implementation choice does not become
// a user requirement merely because later phases repeat it.
type ClaimProvenanceClass string

const (
	ClaimRequirementFact      ClaimProvenanceClass = "requirement-fact"
	ClaimAcceptanceObserved   ClaimProvenanceClass = "acceptance-observed"
	ClaimImplementationChoice ClaimProvenanceClass = "implementation-choice"
	ClaimDerivedConsequence   ClaimProvenanceClass = "derived-consequence"
	ClaimReviewedPlanContract ClaimProvenanceClass = "reviewed-plan-contract"
	ClaimDerivedBehavior      ClaimProvenanceClass = "derived-behavior-contract"
)

type ClaimKind string

const (
	ClaimIntent       ClaimKind = "intent"
	ClaimInterface    ClaimKind = "interface"
	ClaimState        ClaimKind = "state"
	ClaimEffect       ClaimKind = "effect"
	ClaimBoundary     ClaimKind = "boundary"
	ClaimBehavior     ClaimKind = "behavior"
	ClaimArchitecture ClaimKind = "architecture"
	ClaimVerification ClaimKind = "verification"
	ClaimExecution    ClaimKind = "execution"
)

type EdgeKind string

const (
	EdgeGroundedIn EdgeKind = "grounded-in"
	EdgeRefines    EdgeKind = "refines"
	EdgeDerives    EdgeKind = "derives"
	EdgeReconciles EdgeKind = "reconciles"
	EdgeVerifiedBy EdgeKind = "verified-by"
	EdgeCompiledTo EdgeKind = "compiled-to"
)

type ObligationState string

const (
	ObligationActive     ObligationState = "active"
	ObligationSuperseded ObligationState = "superseded"
	ObligationConflict   ObligationState = "conflict"
)

type DispositionKind string

const (
	DispositionPreserved    DispositionKind = "preserved"
	DispositionSpecialized  DispositionKind = "specialized"
	DispositionReconciled   DispositionKind = "reconciled"
	DispositionInapplicable DispositionKind = "inapplicable"
	DispositionConflicting  DispositionKind = "conflicting"
	DispositionSuperseded   DispositionKind = "superseded"
)

type ExpansionState string

const (
	ExpansionRequested ExpansionState = "requested"
	ExpansionResolved  ExpansionState = "resolved"
)

type Node struct {
	ID                    string
	Kind                  NodeKind
	Phase                 PhaseKind
	State                 NodeState
	Authority             AuthorityClass
	Claim                 ClaimKind
	Subject               string
	RepositoryRevision    string
	InputObligationIDs    []string
	ProducedObligationIDs []string
	Interface             *InterfaceSpecification
	Semantics             *ProgramSemanticsSpecification
	Architecture          *ArchitectureSpecification
	Behavior              *BehaviorSpecification
	Verification          *VerificationSpecification
	Derivation            *CoordinatorDerivation
	Execution             *ExecutionSpecification
}

type ProgramSemanticsSpecification struct {
	SchemaVersion       uint32
	Entities            []SemanticEntity
	Transitions         []SemanticTransition
	Effects             []SemanticEffect
	Invariants          []SemanticInvariant
	Relations           []SemanticRelation
	ComplexityContracts []ComplexityContract `json:",omitempty"`
	ResourceContracts   []ResourceContract   `json:",omitempty"`
}

// ComplexityContract is a host-compiled, reviewable proof target. It keeps
// construction, steady-state processing, output sensitivity, pass count, and
// ordering strategy separate so "scan once" cannot be satisfied by a scan
// followed by an unreviewed global O(M log M) sort.
type ComplexityContract struct {
	ID, Subject, Construction, Processing, OutputCost, Memory, OrderingStrategy string
	PassBound                                                                   uint32
	GlobalReorderPolicy                                                         string
	SourceIDs                                                                   []string
	Provenance                                                                  ClaimProvenanceClass
}

// ResourceContract makes finite operational bounds visible in the promoted
// semantic IR. Requirement-authored limits and implementation-selected safety
// limits share the shape but retain different Provenance values.
type ResourceContract struct {
	ID, Subject, Metric, Bound, Scope, Enforcement string
	SourceIDs                                      []string
	Provenance                                     ClaimProvenanceClass
}

// UserRequirementFact is an exact, host-extracted statement whose authority
// remains the accepted user intent. Providers may project or defer a fact but
// cannot omit it from the interface frontier.
type UserRequirementFact struct {
	ID           string
	Statement    string
	Provenance   ClaimProvenanceClass
	SourceNodeID string
}
type SemanticEntity struct{ ID, Meaning, SourceID string }
type SemanticTransition struct {
	ID                                    string
	Reads, Writes                         []string
	Precondition, Postcondition, SourceID string
}
type SemanticEffect struct{ ID, Kind, TargetID, SourceID string }
type SemanticInvariant struct{ ID, Statement, SourceID string }
type SemanticRelation struct {
	ID, Kind, SubjectSourceID string
	SourceIDs, RelationIDs    []string
	Operators                 []string             `json:",omitempty"`
	Provenance                ClaimProvenanceClass `json:",omitempty"`
}

type SemanticSource struct {
	ID, Role, Text, OriginalID string
	InterfaceNodeID, SurfaceID string
	RelatedIDs                 []string
	Domain                     InputDomain          `json:",omitempty"`
	Type                       string               `json:",omitempty"`
	Provenance                 ClaimProvenanceClass `json:",omitempty"`
}

type ArchitectureSpecification struct {
	SchemaVersion           uint32
	Components              []ArchitectureComponent
	Boundaries              []ArchitectureBoundary
	Dependencies            []ArchitectureDependency
	VerificationAttachments []ArchitectureVerificationAttachment
}

type ArchitectureComponent struct {
	ID, Class           string
	UnitKind            string `json:",omitempty"`
	SemanticRelationIDs []string
}

type ArchitectureBoundary struct {
	ID, Kind     string
	ComponentIDs []string
}

type ArchitectureDependency struct{ FromComponentID, ToComponentID, Kind string }
type ArchitectureVerificationAttachment struct{ RelationID, ComponentID string }

func InterfaceSemanticCatalog(nodeID string, spec InterfaceSpecification) map[string]SemanticSource {
	sources := map[string]SemanticSource{}
	requirementFacts := map[string]bool{}
	for _, id := range spec.RepresentedRequirementFactIDs {
		requirementFacts[id] = true
	}
	encode := func(value any) string { body, _ := json.Marshal(value); return string(body) }
	for _, surface := range spec.Surfaces {
		prefix := "source-" + nodeID + "-" + surface.ID + "-"
		sources[prefix+"surface"] = SemanticSource{ID: prefix + "surface", Role: "surface", Text: encode(surface.Kind), OriginalID: surface.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID}
		for _, input := range surface.Inputs {
			id := prefix + "input-" + input.ID
			sources[id] = SemanticSource{ID: id, Role: "input", Text: encode(input), OriginalID: input.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID}
		}
		for _, output := range surface.Outputs {
			id := prefix + "output-" + output.ID
			sources[id] = SemanticSource{ID: id, Role: "output", Text: encode(output), OriginalID: output.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID, Domain: output.Domain, Type: "external<" + string(output.Domain) + ">", Provenance: ClaimDerivedConsequence}
			internalID := prefix + "internal-value-" + output.ID
			internal := struct {
				Domain   InputDomain `json:"domain"`
				Type     string      `json:"type"`
				OutputID string      `json:"output_id"`
			}{
				Domain: output.Domain, Type: "result<" + string(output.Domain) + ",eval-failure>", OutputID: output.ID,
			}
			sources[internalID] = SemanticSource{ID: internalID, Role: "internal-value", Text: encode(internal),
				OriginalID: "value-" + output.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID,
				Domain: output.Domain, Type: internal.Type, Provenance: ClaimDerivedConsequence}
		}
		for _, status := range surface.Statuses {
			id := prefix + "status-" + status.ID
			sources[id] = SemanticSource{ID: id, Role: "status", Text: encode(status), OriginalID: status.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID}
		}
		for _, unresolved := range surface.Unresolved {
			id := prefix + "unresolved-" + unresolved.ID
			sources[id] = SemanticSource{ID: id, Role: "unresolved", Text: encode(unresolved), OriginalID: unresolved.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID}
		}
		for _, grammar := range surface.Grammars {
			gid := prefix + "grammar-" + grammar.ID
			sources[gid] = SemanticSource{ID: gid, Role: "grammar", Text: encode(grammar), OriginalID: grammar.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID}
			for _, segment := range grammar.Segments {
				id := prefix + "segment-" + segment.ID
				related := []string{}
				for _, inputID := range segment.InputIDs {
					related = append(related, prefix+"input-"+inputID)
				}
				sources[id] = SemanticSource{ID: id, Role: "segment", Text: encode(segment), OriginalID: segment.ID, InterfaceNodeID: nodeID, SurfaceID: surface.ID, RelatedIDs: related}
			}
		}
	}
	for _, semantic := range spec.DeferredSemantics {
		id := "source-" + nodeID + "-deferred-" + semantic.ID
		provenance := ClaimDerivedConsequence
		if requirementFacts[semantic.ID] {
			provenance = ClaimRequirementFact
		}
		sources[id] = SemanticSource{ID: id, Role: "deferred", Text: semantic.Statement, OriginalID: semantic.ID,
			InterfaceNodeID: nodeID, SurfaceID: semantic.ScopeID, Provenance: provenance}
	}
	for _, vector := range spec.AcceptanceVectors {
		id := "source-" + nodeID + "-acceptance-" + vector.ID
		related := []string{}
		for _, output := range vector.OutputBindings {
			for _, surface := range spec.Surfaces {
				if surface.ID == vector.SurfaceID {
					related = append(related, "source-"+nodeID+"-"+surface.ID+"-output-"+output.OutputID)
				}
			}
		}
		// PIPE-151bs. A raw-oracle acceptance vector (PIPE-151bd) carries no
		// typed OutputBindings, which left the acceptance source related to
		// NOTHING — and wedged the semantics phase between a hostile review
		// demanding direct output sources on the oracle and a validator
		// forcing the oracle's sources to equal exactly this empty list.
		// Rung 157's runs 4 and 6 both died in that trap. The raw stdout
		// oracle's own meaning is that the surface's declared stdout outputs
		// jointly produce the transcript, so they are the related set.
		if len(related) == 0 && vector.RawOutput != nil && vector.RawOutput.Channel == "stdout" {
			for _, surface := range spec.Surfaces {
				if surface.ID != vector.SurfaceID {
					continue
				}
				for _, output := range surface.Outputs {
					if output.Channel == "stdout" {
						related = append(related, "source-"+nodeID+"-"+surface.ID+"-output-"+output.ID)
					}
				}
			}
		}
		sources[id] = SemanticSource{ID: id, Role: "acceptance", Text: encode(vector), OriginalID: vector.ID, InterfaceNodeID: nodeID, SurfaceID: vector.SurfaceID, RelatedIDs: related}
	}
	for _, evidenceID := range spec.EvidenceIDs {
		id := "source-" + nodeID + "-legacy-" + evidenceID
		sources[id] = SemanticSource{ID: id, Role: "legacy", Text: encode(spec), OriginalID: evidenceID}
	}
	return sources
}

type CoordinatorDerivation struct {
	RuleID       string
	RuleVersion  string
	SourceNodeID string
	EvidenceID   string
	EvidenceSHA  string
}

type InputTransport string

const (
	TransportArgv        InputTransport = "argv"
	TransportStdin       InputTransport = "stdin"
	TransportAPIField    InputTransport = "api-field"
	TransportParameter   InputTransport = "parameter"
	TransportEvent       InputTransport = "event"
	TransportEnvironment InputTransport = "environment"
	TransportFile        InputTransport = "file"
	TransportHTTP        InputTransport = "http"
	TransportSocket      InputTransport = "socket"
	TransportUI          InputTransport = "ui-control"
	TransportOther       InputTransport = "other"
)

type InputCardinality string

const (
	CardinalityRequiredOne InputCardinality = "required-one"
	CardinalityOptionalOne InputCardinality = "optional-one"
	CardinalityRepeated    InputCardinality = "repeated"
	CardinalityVariadic    InputCardinality = "variadic"
)

type InputDomain string

const (
	DomainOpaqueString InputDomain = "opaque-string"
	DomainInteger      InputDomain = "integer"
	DomainBoolean      InputDomain = "boolean"
	DomainEnum         InputDomain = "enum"
	DomainPath         InputDomain = "path"
	DomainJSON         InputDomain = "json"
	DomainUUID         InputDomain = "uuid"
	DomainDate         InputDomain = "date"
	DomainDecimal      InputDomain = "decimal"
	DomainBytes        InputDomain = "bytes"
	DomainXML          InputDomain = "xml"
	DomainStream       InputDomain = "stream"
	DomainOther        InputDomain = "other"
)

type BoundaryPolicy string

const (
	PolicyAccepted      BoundaryPolicy = "accepted"
	PolicyRejected      BoundaryPolicy = "rejected"
	PolicyNotApplicable BoundaryPolicy = "not-applicable"
	PolicyUnspecified   BoundaryPolicy = "unspecified"
)

type InterfaceSpecification struct {
	ID                            string
	Kind                          string
	Surfaces                      []InterfaceSurface
	Inputs                        []InterfaceInput
	Outputs                       []InterfaceOutput
	Statuses                      []InterfaceStatus
	UnresolvedFields              []string
	InapplicableReason            string
	EvidenceRecords               []InterfaceEvidence
	AcceptanceVectors             []InterfaceAcceptanceVector
	DeferredSemantics             []InterfaceDeferredSemantic
	RepresentedRequirementFactIDs []string `json:",omitempty"`
	// Legacy scalar fields remain readable for schema-v1 retained graphs.
	Transport       InputTransport
	Cardinality     InputCardinality
	Domain          InputDomain
	MissingPolicy   BoundaryPolicy
	MalformedPolicy BoundaryPolicy
	SuccessChannel  string
	FailureChannel  string
	StatusPolicy    string
	EvidenceIDs     []string
}

type InterfaceEvidence struct {
	ID       string
	ScopeID  string `json:",omitempty"`
	Fragment string
	Start    int32
	End      int32
}
type InterfaceAcceptanceVector struct {
	ID             string
	SurfaceID      string
	RawInput       *InterfaceAcceptanceRawInput
	InputBindings  []InterfaceAcceptanceInput
	OutputBindings []InterfaceAcceptanceOutput
	RawOutput      *InterfaceAcceptanceRawOutput
}
type InterfaceAcceptanceRawOutput struct {
	Channel     string
	Value       string
	Bytes       string
	Terminator  string
	ExactOracle bool
}
type InterfaceAcceptanceRawInput struct {
	Transport     InputTransport
	GrammarID     string
	Value         string
	FullyConsumed bool
	Records       []InterfaceAcceptanceRecord
}
type InterfaceAcceptanceRecord struct {
	SegmentID   string
	RecordIndex int32
	Fields      []InterfaceAcceptanceField
}
type InterfaceAcceptanceField struct {
	InputID string
	Value   string
}
type InterfaceAcceptanceInput struct {
	InputID  string
	Position int32
	Value    string   `json:",omitempty"`
	Values   []string `json:",omitempty"`
}
type InterfaceAcceptanceOutput struct {
	OutputID string
	Value    string
}

type InterfaceSurface struct {
	ID         string
	Kind       string
	Inputs     []InterfaceInput
	Outputs    []InterfaceOutput
	Statuses   []InterfaceStatus
	Unresolved []InterfaceUnresolved
	Grammars   []InterfaceGrammar
}

type InterfaceGrammar struct {
	ID                    string
	Transport             InputTransport
	Framing               string
	LineEndingPolicy      string
	FinalTerminatorPolicy string
	Segments              []InterfaceGrammarSegment
	EvidenceIDs           []string
}

type InterfaceGrammarSegment struct {
	ID                string
	Order             int32
	Cardinality       InputCardinality
	OccurrencePolicy  string
	Packing           string
	InputIDs          []string
	FieldDelimiter    string
	RecordDelimiter   string
	Termination       string
	TerminatorInputID string
	CountInputID      string
	EvidenceIDs       []string
}

type InterfaceResolutionClass string

const (
	ResolutionBlockingAmbiguity       InterfaceResolutionClass = "blocking-ambiguity"
	ResolutionImplementationChoice    InterfaceResolutionClass = "implementation-choice"
	ResolutionExplicitlyUnconstrained InterfaceResolutionClass = "explicitly-unconstrained"
	ResolutionPreservedFreedom        InterfaceResolutionClass = "preserved-freedom"
	ResolutionRequiresUser            InterfaceResolutionClass = "requires-user"
)

type InterfaceUnresolved struct {
	ID         string
	ScopeID    string
	PolicyKind string
	Field      string
	Class      InterfaceResolutionClass
	Constraint string
}

type InterfaceDeferredSemantic struct {
	ID string
	// ScopeID is the host-owned interface surface that introduced this
	// deferred rule. Older retained graphs may omit it; newly compiled
	// interface phases always preserve it so bounded repairs can authorize a
	// child semantic through its leased interface without leasing the frontier.
	ScopeID     string `json:",omitempty"`
	Statement   string
	EvidenceIDs []string
}

type InterfaceInput struct {
	ID              string
	Name            string
	Transport       InputTransport
	Position        int32
	Key             string
	Cardinality     InputCardinality
	Domain          InputDomain
	Constraints     []string
	Literal         string
	MissingPolicy   BoundaryPolicy
	MalformedPolicy BoundaryPolicy
	EvidenceIDs     []string
}

type InterfaceOutput struct {
	ID                     string
	Channel                string
	Domain                 InputDomain
	Cardinality            InputCardinality
	Framing                string
	Condition              string
	AdditionalOutputPolicy BoundaryPolicy
	TerminatorPolicy       string
	Constraints            []string
	EvidenceIDs            []string
}

type InterfaceStatus struct {
	ID          string
	Condition   string
	Policy      string
	EvidenceIDs []string
}

type ActionKind string

const (
	ActionInput     ActionKind = "input"
	ActionCompute   ActionKind = "compute"
	ActionOutput    ActionKind = "output"
	ActionFailure   ActionKind = "failure"
	ActionState     ActionKind = "state"
	ActionInterface ActionKind = "interface"
)

type BehaviorSpecification struct {
	SchemaVersion           uint32
	Units                   []BehaviorUnit
	Dependencies            []BehaviorDependency
	VerificationAttachments []BehaviorVerificationAttachment
	ActionKind              ActionKind
	BoundaryNodeIDs         []string
	ContractObligationIDs   []string
}
type BehaviorUnit struct {
	ID, ComponentID, Class string
	UnitKind               string `json:",omitempty"`
	SemanticRelationIDs    []string
}
type BehaviorDependency struct{ FromUnitID, ToUnitID string }
type BehaviorVerificationAttachment struct{ RelationID, UnitID string }

type OracleClass string

const (
	OracleAcceptance              OracleClass = "exact-acceptance"
	OracleRepositoryTest          OracleClass = "repository-test"
	OracleCoordinatorRule         OracleClass = "coordinator-derivation"
	OracleIndependentReview       OracleClass = "independent-review"
	OracleImplementationCandidate OracleClass = "implementation-candidate"
)

type VerificationSpecification struct {
	SchemaVersion          uint32
	OracleClass            OracleClass
	EvidenceID             string
	Positive               bool
	Negative               bool
	Strategy               string
	BehaviorUnitIDs        []string
	SemanticRelationIDs    []string
	SourceIDs              []string
	UnresolvedExclusionIDs []string
	OracleBindings         []VerificationOracleBinding
	Assertions             []VerificationAssertion
	ContractAssertions     []VerificationContractAssertion
	ChoiceAssertions       []VerificationChoiceAssertion
}

type VerificationOracleBinding struct {
	RelationID, AcceptanceSourceID, ProducerUnitID string
	OutputSourceIDs                                []string
}

type VerificationAssertion struct {
	ID, Kind, SubjectRelationID string
	OperandSourceIDs            []string
	DependencyRelationIDs       []string
}

// VerificationContractAssertion is a model-authored verification intent
// bound to host-authenticated task and architecture authority. It describes
// what an implementation test must prove without pretending the host has
// deterministically derived the test design from a semantic relation.
type VerificationContractAssertion struct {
	ID, Kind, Statement, TestMethod string
	ObligationIDs                   []string
	ArtifactIDs                     []string
	VerificationLayer               string               `json:",omitempty"`
	Provenance                      ClaimProvenanceClass `json:",omitempty"`
}

// VerificationChoiceAssertion is coordinator-owned policy conformance
// evidence. It does not claim that a product behavior was independently
// observed; it proves that an implementation choice is explicit, scoped, and
// carried by both production and test execution authority.
type VerificationChoiceAssertion struct {
	ID, UnresolvedID, PolicyKind, ScopeID, Decision, Constraint string
	Provenance                                                  ClaimProvenanceClass
	NumericContract                                             *NumericContract `json:",omitempty"`
	NumericContractID                                           string           `json:",omitempty"`
	BehaviorUnitIDs                                             []string         `json:",omitempty"`
	SemanticRelationIDs                                         []string         `json:",omitempty"`
	SourceIDs                                                   []string         `json:",omitempty"`
	TestObligationID                                            string           `json:",omitempty"`
	TestMethod                                                  string           `json:",omitempty"`
}

type Edge struct {
	From string
	To   string
	Kind EdgeKind
}

type Obligation struct {
	ID                 string
	Claim              ClaimKind
	Statement          string
	Authority          AuthorityClass
	SourceNodeID       string
	State              ObligationState
	SupersededByID     string
	OracleProvenanceID string
}

type Disposition struct {
	PhaseNodeID         string
	InputObligationID   string
	Kind                DispositionKind
	OutputObligationIDs []string
	Evidence            string
	EvidenceSourceIDs   []string `json:",omitempty"`
	DerivationRuleID    string   `json:",omitempty"`
	ProofSHA256         string   `json:",omitempty"`
}

type ExpansionRequest struct {
	ID               string
	Phase            PhaseKind
	Subject          string
	FrontierRevision uint64
	ProgressMeasure  uint32
	TriggerNodeID    string
	State            ExpansionState
}

type Graph struct {
	SchemaVersion        uint32
	ID                   string
	Revision             uint64
	RepositoryRevision   string
	RequirementRevision  uint64
	MaxPhaseNodes        uint32
	Profile              *PlanningProfile
	Nodes                []Node
	Edges                []Edge
	Obligations          []Obligation
	Dispositions         []Disposition
	Expansions           []ExpansionRequest
	InterfaceResolutions []InterfaceChoiceResolution
	UserRequirementFacts []UserRequirementFact `json:",omitempty"`
}
type InterfaceChoiceResolution struct {
	ID                  string
	UnresolvedID        string
	ExecutionNodeID     string
	VerificationNodeID  string
	Decision            string
	Provenance          ClaimProvenanceClass
	NumericContract     *NumericContract `json:",omitempty"`
	NumericContractID   string           `json:",omitempty"`
	ExpectedPriorSHA256 string
}

func (graph Graph) Validate() error {
	if graph.SchemaVersion != GraphSchemaVersion || cleanID(graph.ID) == "" ||
		graph.Revision == 0 || cleanID(graph.RepositoryRevision) == "" || graph.RequirementRevision == 0 || graph.MaxPhaseNodes == 0 {
		return errors.New("planning graph identity or bound is invalid")
	}
	if graph.Profile == nil || graph.Profile.PhaseNodeBudget != graph.MaxPhaseNodes {
		return errors.New("planning graph has no matching depth profile")
	}
	if err := graph.Profile.Validate(); err != nil {
		return fmt.Errorf("planning graph depth profile: %w", err)
	}
	// PhaseNodeBudget bounds the current executable planning shape. Corrective
	// transitions retain invalidated/conflicting nodes as immutable audit
	// history; charging those dead records against the live shape makes a
	// reviewed multi-unit replacement impossible even when the replacement is
	// itself within budget. Keep a separate generous hard history ceiling so a
	// malformed graph still cannot grow without bound.
	liveNodes := livePlanningNodeCount(graph.Nodes)
	if liveNodes > int(graph.MaxPhaseNodes) {
		return errors.New("planning graph exhausted its phase-node budget")
	}
	// The multiplier was 8, then 16, until rung 100's r13 root exposed the
	// real growth engine: a repair EPOCH's staged candidate carries every
	// superseded attempt as invalidated audit nodes -- 370 nodes, 352 of
	// them corpses, at internal revision 39 -- and each execution repair
	// round adds ~30 more, so any ceiling sits one round from firing on a
	// long-fought epoch. Thirty-two prices the deepest observed fight with
	// headroom while staying a hard anti-runaway bound; the principled
	// successor is epoch-candidate compaction (drop never-promoted attempt
	// corpses at staging under a sanctioned squash), recorded in the ledger
	// as backlog.
	if len(graph.Nodes) > int(graph.MaxPhaseNodes)*32 {
		return errors.New("planning graph exhausted its retained-history budget")
	}
	nodes := make(map[string]Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if err := validateNode(node, graph.RepositoryRevision); err != nil {
			return err
		}
		if _, exists := nodes[node.ID]; exists {
			return fmt.Errorf("duplicate planning node %q", node.ID)
		}
		nodes[node.ID] = node
	}
	if err := validateEdges(graph.Edges, nodes); err != nil {
		return err
	}
	obligations := make(map[string]Obligation, len(graph.Obligations))
	for _, obligation := range graph.Obligations {
		if cleanID(obligation.ID) == "" || strings.TrimSpace(obligation.Statement) == "" ||
			!validClaim(obligation.Claim) || !validAuthority(obligation.Authority) ||
			!validObligationState(obligation.State) {
			return fmt.Errorf("planning obligation %q is invalid", obligation.ID)
		}
		if _, exists := obligations[obligation.ID]; exists {
			return fmt.Errorf("duplicate planning obligation %q", obligation.ID)
		}
		source, exists := nodes[obligation.SourceNodeID]
		if !exists || obligation.State == ObligationActive && source.State == NodeInvalidated {
			return fmt.Errorf("planning obligation %q has no active source", obligation.ID)
		}
		if obligation.State == ObligationSuperseded && cleanID(obligation.SupersededByID) == "" {
			return fmt.Errorf("superseded obligation %q names no successor", obligation.ID)
		}
		if obligation.State != ObligationSuperseded && obligation.SupersededByID != "" {
			return fmt.Errorf("active obligation %q spuriously names a successor", obligation.ID)
		}
		if authorityRank(obligation.Authority) > authorityRank(source.Authority) {
			return fmt.Errorf("planning obligation %q amplifies its source authority", obligation.ID)
		}
		if !phaseAllowsClaim(source.Phase, obligation.Claim) {
			return fmt.Errorf("planning obligation %q claims outside its source phase", obligation.ID)
		}
		obligations[obligation.ID] = obligation
	}
	for _, obligation := range graph.Obligations {
		if obligation.SupersededByID != "" {
			if _, ok := obligations[obligation.SupersededByID]; !ok {
				return fmt.Errorf("obligation %q has an invalid successor", obligation.ID)
			}
		}
	}
	if err := validateSupersessionChains(obligations); err != nil {
		return err
	}
	if err := validateExactModelGrounding(graph.Edges, nodes, obligations); err != nil {
		return err
	}
	if err := validateNodeObligationBindings(graph.Nodes, obligations, graph.Dispositions); err != nil {
		return err
	}
	if err := validateTypedReferences(graph.Nodes, graph.Edges, nodes, obligations); err != nil {
		return err
	}
	if err := validateRequirementFactCoverage(graph, nodes); err != nil {
		return err
	}
	if err := validateConservation(graph.Nodes, graph.Dispositions, obligations); err != nil {
		return err
	}
	if err := validateExpansions(graph.Expansions, nodes, graph.Revision, graph.MaxPhaseNodes); err != nil {
		return err
	}
	if err := validateInterfaceChoiceResolutions(graph, nodes); err != nil {
		return err
	}
	return nil
}

func livePlanningNodeCount(nodes []Node) int {
	count := 0
	for _, node := range nodes {
		if node.State != NodeInvalidated && node.State != NodeConflicting {
			count++
		}
	}
	return count
}

func validateInterfaceChoiceResolutions(graph Graph, nodes map[string]Node) error {
	unresolved := map[string]InterfaceUnresolved{}
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted || node.Interface == nil {
			continue
		}
		for _, surface := range node.Interface.Surfaces {
			for _, choice := range surface.Unresolved {
				unresolved[choice.ID] = choice
			}
		}
	}
	seenID, seenChoice := map[string]bool{}, map[string]bool{}
	for _, resolution := range graph.InterfaceResolutions {
		choice, ok := unresolved[resolution.UnresolvedID]
		execution, executionOK := nodes[resolution.ExecutionNodeID]
		verification, verificationOK := nodes[resolution.VerificationNodeID]
		excluded := verificationOK && verification.Verification != nil && slices.ContainsFunc(verification.Verification.UnresolvedExclusionIDs, func(id string) bool {
			return id == resolution.UnresolvedID || strings.HasSuffix(id, "-unresolved-"+resolution.UnresolvedID)
		})
		assertionOK := verificationOK && verification.Verification != nil && verification.Verification.SchemaVersion == 5 &&
			slices.ContainsFunc(verification.Verification.ChoiceAssertions, func(assertion VerificationChoiceAssertion) bool {
				legacyUntyped := assertion.Provenance == "" && resolution.Provenance == "" && resolution.ExpectedPriorSHA256 == ""
				return assertion.UnresolvedID == resolution.UnresolvedID && assertion.PolicyKind == choice.PolicyKind &&
					assertion.ScopeID == choice.ScopeID && assertion.Decision == resolution.Decision && assertion.Constraint == choice.Constraint &&
					((assertion.Provenance == ClaimImplementationChoice && resolution.Provenance == ClaimImplementationChoice) || legacyUntyped) &&
					reflect.DeepEqual(assertion.NumericContract, resolution.NumericContract) && assertion.NumericContractID == resolution.NumericContractID
			}) && !excluded
		// Historical schema-4 frontiers remain readable only so a sealed hostile
		// review can route them into an execution correction. Compilation rejects
		// their excluded choice ownership below.
		legacyRepairable := verificationOK && verification.Verification != nil && verification.Verification.SchemaVersion == 4 && excluded
		testOwnerOK := slices.ContainsFunc(graph.Nodes, func(candidate Node) bool {
			return candidate.Kind == NodeExecution && candidate.State == NodeAccepted && candidate.Execution != nil && candidate.Execution.Role == FileTestSource &&
				executionDependencyPath(nodes, candidate.ID, execution.ID) && slices.Contains(candidate.Execution.VerificationNodeIDs, verification.ID) &&
				hasEdge(graph.Edges, verification.ID, candidate.ID, EdgeCompiledTo)
		})
		legacyUntyped := resolution.Provenance == "" && resolution.ExpectedPriorSHA256 == ""
		if cleanID(resolution.ID) == "" || (!legacyUntyped && (!validClaimProvenance(resolution.Provenance) || !canonicalPlanningSHA256(resolution.ExpectedPriorSHA256))) || seenID[resolution.ID] || seenChoice[resolution.UnresolvedID] || !ok || choice.Class != ResolutionImplementationChoice || strings.TrimSpace(resolution.Decision) == "" || !executionOK || execution.Kind != NodeExecution || execution.State != NodeAccepted || !verificationOK || verification.Kind != NodeVerification || verification.State != NodeAccepted || verification.Authority == AuthorityModel || (!assertionOK && !legacyRepairable) || (!testOwnerOK && !legacyRepairable) || !hasEdge(graph.Edges, verification.ID, execution.ID, EdgeCompiledTo) {
			return fmt.Errorf("interface choice resolution %q is dangling, duplicate, conflicting, or unverified", resolution.ID)
		}
		seenID[resolution.ID] = true
		seenChoice[resolution.UnresolvedID] = true
	}
	return nil
}

// executionDependencyPath reports whether from transitively depends on target.
// Choice verification is commonly black-box: a test unit depends on the CLI,
// while the CLI depends on the domain evaluator that owns a numeric policy.
// Requiring a direct test -> evaluator edge rejects that valid atomic DAG and
// needlessly widens the test unit's declared dependencies.
func executionDependencyPath(nodes map[string]Node, from, target string) bool {
	seen := map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if id == target {
			return true
		}
		if seen[id] {
			return false
		}
		seen[id] = true
		node, ok := nodes[id]
		if !ok || node.State != NodeAccepted || node.Kind != NodeExecution || node.Execution == nil {
			return false
		}
		for _, dependencyID := range node.Execution.DependencyNodeIDs {
			if visit(dependencyID) {
				return true
			}
		}
		return false
	}
	return visit(from)
}

func canonicalPlanningSHA256(value string) bool {
	return len(value) == 64 && regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(value)
}

func validClaimProvenance(value ClaimProvenanceClass) bool {
	return slices.Contains([]ClaimProvenanceClass{ClaimRequirementFact, ClaimAcceptanceObserved, ClaimImplementationChoice, ClaimDerivedConsequence, ClaimReviewedPlanContract, ClaimDerivedBehavior}, value)
}

func validateRequirementFactCoverage(graph Graph, nodes map[string]Node) error {
	if len(graph.UserRequirementFacts) == 0 { // retained schema-v1 frontiers
		return nil
	}
	seen, represented := map[string]bool{}, map[string]bool{}
	for _, fact := range graph.UserRequirementFacts {
		source, ok := nodes[fact.SourceNodeID]
		if cleanID(fact.ID) == "" || seen[fact.ID] || !ok || source.Phase != PhaseIntent ||
			source.Authority != AuthorityUser || fact.Provenance != ClaimRequirementFact ||
			strings.TrimSpace(fact.Statement) == "" || !strings.Contains(source.Subject, fact.Statement) {
			return fmt.Errorf("user requirement fact %q is invalid or loses exact USER authority", fact.ID)
		}
		seen[fact.ID] = true
	}
	acceptedInterface := false
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted || node.Interface == nil {
			continue
		}
		acceptedInterface = true
		deferred := map[string]InterfaceDeferredSemantic{}
		for _, item := range node.Interface.DeferredSemantics {
			deferred[item.ID] = item
		}
		for _, id := range node.Interface.RepresentedRequirementFactIDs {
			if !seen[id] || represented[id] {
				return fmt.Errorf("interface %q has an unknown or duplicate represented requirement fact %q", node.ID, id)
			}
			fact := slices.IndexFunc(graph.UserRequirementFacts, func(value UserRequirementFact) bool { return value.ID == id })
			item, deferredOK := deferred[id]
			if fact < 0 || !deferredOK || item.Statement != graph.UserRequirementFacts[fact].Statement {
				return fmt.Errorf("interface %q does not preserve exact text for requirement fact %q", node.ID, id)
			}
			represented[id] = true
		}
	}
	if acceptedInterface {
		for id := range seen {
			if !represented[id] {
				return fmt.Errorf("interface promotion dropped user requirement fact %q", id)
			}
		}
	}
	return nil
}

func validateTypedReferences(nodeList []Node, edges []Edge, nodes map[string]Node, obligations map[string]Obligation) error {
	for _, node := range nodeList {
		if node.Interface != nil {
			interfaceEvidence := map[string]bool{}
			for _, record := range node.Interface.EvidenceRecords {
				interfaceEvidence[record.ID] = true
			}
			for _, evidenceID := range node.Interface.EvidenceIDs {
				evidence, ok := obligations[evidenceID]
				if !ok || evidence.State != ObligationActive || !slices.Contains(node.InputObligationIDs, evidenceID) {
					return fmt.Errorf("interface node %q names unknown evidence %q", node.ID, evidenceID)
				}
			}
			for _, input := range node.Interface.Inputs {
				for _, evidenceID := range input.EvidenceIDs {
					if evidence, ok := obligations[evidenceID]; !interfaceEvidence[evidenceID] && (!ok || evidence.State != ObligationActive || !slices.Contains(node.InputObligationIDs, evidenceID)) {
						return fmt.Errorf("interface input %q names unknown evidence %q", input.ID, evidenceID)
					}
				}
			}
			for _, output := range node.Interface.Outputs {
				for _, evidenceID := range output.EvidenceIDs {
					if evidence, ok := obligations[evidenceID]; !interfaceEvidence[evidenceID] && (!ok || evidence.State != ObligationActive || !slices.Contains(node.InputObligationIDs, evidenceID)) {
						return fmt.Errorf("interface output %q names unknown evidence %q", output.ID, evidenceID)
					}
				}
			}
			for _, surface := range node.Interface.Surfaces {
				for _, ids := range func() [][]string {
					var all [][]string
					for _, input := range surface.Inputs {
						all = append(all, input.EvidenceIDs)
					}
					for _, output := range surface.Outputs {
						all = append(all, output.EvidenceIDs)
					}
					for _, status := range surface.Statuses {
						all = append(all, status.EvidenceIDs)
					}
					for _, grammar := range surface.Grammars {
						all = append(all, grammar.EvidenceIDs)
						for _, segment := range grammar.Segments {
							all = append(all, segment.EvidenceIDs)
						}
					}
					return all
				}() {
					seen := map[string]bool{}
					for _, evidenceID := range ids {
						if seen[evidenceID] {
							return fmt.Errorf("interface surface %q repeats evidence %q", surface.ID, evidenceID)
						}
						seen[evidenceID] = true
						if evidence, ok := obligations[evidenceID]; !interfaceEvidence[evidenceID] && (!ok || evidence.State != ObligationActive || !slices.Contains(node.InputObligationIDs, evidenceID)) {
							return fmt.Errorf("interface surface %q names unknown evidence %q", surface.ID, evidenceID)
						}
					}
				}
			}
		}
		if node.Semantics != nil {
			semanticSources := map[string]SemanticSource{}
			for _, edge := range edges {
				if edge.To != node.ID || (edge.Kind != EdgeReconciles && edge.Kind != EdgeGroundedIn && edge.Kind != EdgeRefines) {
					continue
				}
				candidate, ok := nodes[edge.From]
				if !ok || candidate.Interface == nil {
					continue
				}
				for id, source := range InterfaceSemanticCatalog(candidate.ID, *candidate.Interface) {
					semanticSources[id] = source
				}
			}
			if len(semanticSources) == 0 {
				return fmt.Errorf("semantics node %q has no reconciled interface catalog", node.ID)
			}
			covered, entities, entityBySource := map[string]bool{}, map[string]bool{}, map[string]string{}
			checkSource := func(source string) (SemanticSource, bool) {
				value, ok := semanticSources[source]
				covered[source] = covered[source] || ok
				return value, ok && value.Text != ""
			}
			for _, item := range node.Semantics.Entities {
				source, ok := checkSource(item.SourceID)
				if !ok || !slices.Contains([]string{"surface", "input", "grammar", "output", "status"}, source.Role) || item.Meaning != source.Text {
					return fmt.Errorf("semantics entity %q names unknown or altered source %q", item.ID, item.SourceID)
				}
				entities[item.ID] = true
				entityBySource[item.SourceID] = item.ID
			}
			for _, item := range node.Semantics.Transitions {
				source, ok := checkSource(item.SourceID)
				related := []string{}
				for _, sourceID := range source.RelatedIDs {
					related = append(related, entityBySource[sourceID])
				}
				if !ok || source.Role != "segment" || item.Precondition != "" || item.Postcondition != source.Text || hasUnknownSemanticEntity(item.Reads, entities) || hasUnknownSemanticEntity(item.Writes, entities) || !slices.Equal(item.Reads, related) || len(item.Writes) != 0 {
					return fmt.Errorf("semantics transition %q has invalid references", item.ID)
				}
			}
			for _, item := range node.Semantics.Effects {
				source, ok := checkSource(item.SourceID)
				wantKind := map[string]string{"input": "read", "output": "emit", "status": "return"}[source.Role]
				if !ok || wantKind == "" || !entities[item.TargetID] || item.TargetID != entityBySource[item.SourceID] || item.Kind != wantKind {
					return fmt.Errorf("semantics effect %q has invalid references", item.ID)
				}
			}
			for _, item := range node.Semantics.Invariants {
				source, ok := checkSource(item.SourceID)
				if !ok || !slices.Contains([]string{"deferred", "acceptance", "unresolved", "legacy"}, source.Role) || item.Statement != source.Text {
					return fmt.Errorf("semantics invariant %q does not preserve exact source authority", item.ID)
				}
			}
			relations := map[string]SemanticRelation{}
			for _, item := range node.Semantics.Relations {
				relations[item.ID] = item
			}
			for _, item := range node.Semantics.Relations {
				roles := map[string]int{}
				subject, subjectOK := semanticSources[item.SubjectSourceID]
				covered[item.SubjectSourceID] = covered[item.SubjectSourceID] || subjectOK
				for _, sourceID := range item.SourceIDs {
					source, ok := checkSource(sourceID)
					if !ok {
						return fmt.Errorf("semantics relation %q names unknown source %q", item.ID, sourceID)
					}
					roles[source.Role]++
				}
				valid := false
				switch item.Kind {
				case "coupled-record":
					valid = subjectOK && subject.Role == "segment" && slices.Equal(item.SourceIDs, subject.RelatedIDs)
				case "constraint":
					valid = subjectOK && subject.Role == "deferred" && len(item.SourceIDs) >= 1 && relationLayeringSatisfied(item.RelationIDs, relations, "coupled-record", "state-flow", "supported-operators")
				case "feasibility":
					valid = subjectOK && subject.Role == "deferred" && roles["input"] >= 2 && relationLayeringSatisfied(item.RelationIDs, relations, "constraint", "coupled-record")
				case "objective":
					valid = subjectOK && subject.Role == "deferred" && roles["input"] >= 1 && roles["output"] == 1 && relationLayeringSatisfied(item.RelationIDs, relations, "feasibility")
				case "output-binding":
					valid = subjectOK && subject.Role == "output" && len(item.SourceIDs) == 0 && relationLayeringSatisfied(item.RelationIDs, relations, "objective", "state-flow")
				case "acceptance-oracle":
					valid = subjectOK && subject.Role == "acceptance" && slices.Equal(item.SourceIDs, subject.RelatedIDs) && relationLayeringSatisfied(item.RelationIDs, relations, "output-binding")
				case "state-flow":
					valid = subjectOK && subject.Role == "internal-value" && stateFlowDirectSourcesSatisfied(subject, item.SourceIDs, semanticSources)
				case "supported-operators":
					valid = subjectOK && subject.Role == "input" && len(item.SourceIDs) == 0 && len(item.RelationIDs) == 0
				}
				if !valid {
					surfaceDetail := ""
					if item.Kind == "state-flow" {
						surfaceDetail = " " + describeStateFlowSurfaceMismatch(
							subject, item.SourceIDs, semanticSources)
					}
					// PIPE-151bp: a definitional list the model must equal
					// exactly is stated, not withheld — rung 157's run 4
					// paid three provider turns guessing it.
					if subjectOK && (item.Kind == "acceptance-oracle" || item.Kind == "coupled-record") {
						surfaceDetail += fmt.Sprintf(
							" The subject's related source ids — which source_ids must equal exactly, in order — are: %s.",
							strings.Join(subject.RelatedIDs, ", "))
					}
					return fmt.Errorf(
						"semantics relation %q does not satisfy the rule for kind %q. "+
							"It declares subject_source_id with role %q, %s, and "+
							"relation_ids %s. The rule is: %s.%s",
						item.ID, item.Kind, subject.Role,
						describeObservedRoles(roles),
						describeDependencyKinds(item.RelationIDs, relations),
						semanticRelationRule(item.Kind), surfaceDetail)
				}
			}
			for _, item := range node.Semantics.Relations {
				for _, relationID := range item.RelationIDs {
					if _, ok := relations[relationID]; !ok || relationID == item.ID {
						return fmt.Errorf("semantics relation %q names invalid dependency %q", item.ID, relationID)
					}
				}
			}
			if semanticRelationCycle(node.Semantics.Relations) {
				return fmt.Errorf("semantics node %q contains a relation cycle", node.ID)
			}
			// Early retained semantics frontiers predate typed relations. Keep
			// them readable only so a blocked review can supersede them; every
			// newly accepted semantics artifact contains relations and receives
			// the stronger completeness check below.
			// EVERY MISSING SOURCE, NOT THE FIRST ONE.
			//
			// This loop used to return on the first source lacking a typed
			// relationship. A model told "you are missing X" writes X and
			// resubmits, and is then told about Y. On a small frontier that
			// converges; on a large one it burns one attempt per source and
			// exhausts the retry budget having fixed a handful.
			//
			// Ladder rung 151 measured it exactly: seven interfaces, eight
			// semantics attempts, six DIFFERENT sources named, retry budget
			// exhausted, planning durably paused. The model was not failing to
			// understand the rule -- it was being told one instance of it at a
			// time.
			//
			// It also iterates a map, so which single source got reported was
			// not even stable between identical proposals. Collecting and
			// sorting fixes the diagnostic and makes it reproducible.
			var missingRelationships []string
			for sourceID, source := range semanticSources {
				if len(node.Semantics.Relations) == 0 {
					break
				}
				requiredKind := semanticSourceObligationKind(source)
				if requiredKind == "" {
					continue
				}
				found := slices.ContainsFunc(node.Semantics.Relations, func(relation SemanticRelation) bool {
					if requiredKind == "subject" {
						return relation.SubjectSourceID == sourceID
					}
					if requiredKind == "output" {
						return relation.SubjectSourceID == sourceID && slices.Contains([]string{"output-binding", "state-flow"}, relation.Kind)
					}
					return relation.SubjectSourceID == sourceID && relation.Kind == requiredKind
				})
				if !found {
					// The required kind travels with the name. "lacks a typed
					// relationship" tells the model something is missing; naming
					// the kind tells it what to write.
					missingRelationships = append(missingRelationships,
						fmt.Sprintf("%q needs %s", sourceID, requiredRelationshipAdvice(requiredKind)))
					continue
				}
				if source.Role == "deferred" && semanticSourceRequiresObjective(source.Text) {
					objectiveIDs := map[string]bool{}
					for _, relation := range node.Semantics.Relations {
						if relation.Kind == "objective" && relation.SubjectSourceID == sourceID {
							objectiveIDs[relation.ID] = true
						}
					}
					bound := slices.ContainsFunc(node.Semantics.Relations, func(relation SemanticRelation) bool {
						return relation.Kind == "output-binding" && slices.ContainsFunc(relation.RelationIDs, func(id string) bool { return objectiveIDs[id] })
					})
					if len(objectiveIDs) == 0 || !bound {
						return fmt.Errorf("semantics node %q does not bind optimization source %q through an objective", node.ID, sourceID)
					}
				}
			}
			if len(missingRelationships) > 0 {
				sort.Strings(missingRelationships)
				return fmt.Errorf(
					"semantics node %q lacks typed relationships for %d source(s), "+
						"and every one of them must be present in the SAME response: %s",
					node.ID, len(missingRelationships),
					strings.Join(missingRelationships, "; "))
			}
			// Same aggregation, same reason: one omitted source per attempt is
			// one attempt per omitted source.
			var omitted []string
			for source := range semanticSources {
				if !covered[source] {
					omitted = append(omitted, fmt.Sprintf("%q", source))
				}
			}
			if len(omitted) > 0 {
				sort.Strings(omitted)
				return fmt.Errorf(
					"semantics node %q omits %d required source(s), and every one "+
						"must be covered in the SAME response: %s",
					node.ID, len(omitted), strings.Join(omitted, ", "))
			}
		}
		if node.Behavior != nil {
			if node.Behavior.SchemaVersion == 2 {
				components, componentRelations, relationComponent, relations, verification := map[string]bool{}, map[string][]string{}, map[string]string{}, map[string]SemanticRelation{}, map[string]string{}
				for _, edge := range edges {
					if edge.To != node.ID {
						continue
					}
					predecessor := nodes[edge.From]
					if predecessor.Architecture != nil && predecessor.State == NodeAccepted {
						for _, component := range predecessor.Architecture.Components {
							components[component.ID] = true
							componentRelations[component.ID] = append([]string(nil), component.SemanticRelationIDs...)
							for _, relationID := range component.SemanticRelationIDs {
								relationComponent[relationID] = component.ID
							}
						}
						for _, attachment := range predecessor.Architecture.VerificationAttachments {
							verification[attachment.RelationID] = attachment.ComponentID
						}
					}
					if predecessor.Semantics != nil && predecessor.State == NodeAccepted {
						for _, relation := range predecessor.Semantics.Relations {
							relations[relation.ID] = relation
						}
					}
				}
				covered, relationUnit, units, componentUnits := map[string]bool{}, map[string]string{}, map[string]bool{}, map[string]string{}
				for _, unit := range node.Behavior.Units {
					if componentUnits[unit.ComponentID] != "" || !sameStringSet(unit.SemanticRelationIDs, componentRelations[unit.ComponentID]) {
						return fmt.Errorf("behavior unit %q is not the exact unit for component %q", unit.ID, unit.ComponentID)
					}
					componentUnits[unit.ComponentID] = unit.ID
					units[unit.ID] = true
					for _, relationID := range unit.SemanticRelationIDs {
						if !components[unit.ComponentID] || relationComponent[relationID] != unit.ComponentID || covered[relationID] {
							return fmt.Errorf("behavior unit %q crosses architecture or duplicates relation %q", unit.ID, relationID)
						}
						covered[relationID], relationUnit[relationID] = true, unit.ID
					}
				}
				if len(covered) != len(relationComponent) || len(componentUnits) != len(components) {
					return fmt.Errorf("behavior node %q does not partition runtime relations", node.ID)
				}
				// Units are the components relabeled one-to-one, so their
				// dependency graph is the SAME quotient the architecture
				// carries — computed by the shared authority, not a private
				// RelationIDs-only walk (rung 100 r18: architecture promoted
				// the typed dataflow edges and this walk refused the behavior
				// projection derived from them as non-derived).
				behaviorCatalog := map[string]SemanticSource{}
				for _, candidate := range nodeList {
					if candidate.Interface == nil || candidate.State != NodeAccepted {
						continue
					}
					for id, source := range InterfaceSemanticCatalog(candidate.ID, *candidate.Interface) {
						behaviorCatalog[id] = source
					}
				}
				expected, quotientErr := ArchitectureQuotientEdges(behaviorCatalog, relations, relationUnit)
				if quotientErr != nil {
					return fmt.Errorf("behavior node %q %s", node.ID, quotientErr)
				}
				actual := map[string]bool{}
				for _, dependency := range node.Behavior.Dependencies {
					actual[dependency.FromUnitID+"\x00"+dependency.ToUnitID] = true
				}
				if !mapsEqualStringBool(expected, actual) {
					return fmt.Errorf("behavior node %q has non-derived dependencies", node.ID)
				}
				seenVerification := map[string]bool{}
				for _, attachment := range node.Behavior.VerificationAttachments {
					componentID, ok := verification[attachment.RelationID]
					if !ok || componentUnits[componentID] != attachment.UnitID || seenVerification[attachment.RelationID] {
						return fmt.Errorf("behavior node %q has invalid verification attachment %q", node.ID, attachment.RelationID)
					}
					seenVerification[attachment.RelationID] = true
				}
				if len(verification) != len(seenVerification) {
					return fmt.Errorf("behavior node %q omits verification relations", node.ID)
				}
				continue
			}
			for _, boundaryID := range node.Behavior.BoundaryNodeIDs {
				boundary, ok := nodes[boundaryID]
				if !ok || boundary.Phase != PhaseInterface || boundary.State != NodeAccepted ||
					!slices.ContainsFunc(node.InputObligationIDs, func(inputID string) bool {
						return obligations[inputID].SourceNodeID == boundaryID
					}) {
					return fmt.Errorf("behavior node %q names invalid boundary %q", node.ID, boundaryID)
				}
			}
			for _, obligationID := range node.Behavior.ContractObligationIDs {
				contract, ok := obligations[obligationID]
				if !ok || contract.State != ObligationActive || !slices.Contains(node.InputObligationIDs, obligationID) {
					return fmt.Errorf("behavior node %q names unknown contract %q", node.ID, obligationID)
				}
			}
		}
		if node.Verification != nil && slices.Contains([]uint32{3, 4, 6}, node.Verification.SchemaVersion) && node.State == NodeAccepted {
			units, runtimeRelations, oracleRelations, sources, unresolvedSources, acceptanceSources := map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}
			artifacts, activeObligations := map[string]bool{}, map[string]bool{}
			for _, obligation := range obligations {
				if obligation.State == ObligationActive {
					activeObligations[obligation.ID] = true
				}
			}
			relationRecords := map[string]SemanticRelation{}
			for _, predecessor := range nodeList {
				if predecessor.State != NodeAccepted {
					continue
				}
				artifacts[predecessor.ID] = true
				if predecessor.Behavior != nil {
					for _, unit := range predecessor.Behavior.Units {
						units[unit.ID] = true
						artifacts[unit.ID] = true
					}
				}
				if predecessor.Semantics != nil {
					for _, relation := range predecessor.Semantics.Relations {
						artifacts[relation.ID] = true
						relationRecords[relation.ID] = relation
						if relation.Kind == "acceptance-oracle" {
							oracleRelations[relation.ID] = true
						} else {
							runtimeRelations[relation.ID] = true
						}
					}
				}
				if predecessor.Interface != nil {
					artifacts[predecessor.Interface.ID] = true
					for _, surface := range predecessor.Interface.Surfaces {
						artifacts[surface.ID] = true
					}
					for id, source := range InterfaceSemanticCatalog(predecessor.ID, *predecessor.Interface) {
						sources[id] = true
						if source.Role == "unresolved" {
							unresolvedSources[id] = true
						}
						if source.Role == "acceptance" || source.Role == "output" {
							acceptanceSources[id] = true
						}
					}
				}
				if predecessor.Architecture != nil {
					for _, component := range predecessor.Architecture.Components {
						artifacts[component.ID] = true
					}
					for _, boundary := range predecessor.Architecture.Boundaries {
						artifacts[boundary.ID] = true
					}
				}
			}
			if !allIDsKnown(node.Verification.BehaviorUnitIDs, units) || !allIDsKnown(node.Verification.SourceIDs, sources) ||
				(len(node.Verification.UnresolvedExclusionIDs) > 0 && !allIDsKnown(node.Verification.UnresolvedExclusionIDs, sources)) {
				return fmt.Errorf("verification node %q has unknown scope", node.ID)
			}
			completed := node.Verification.SchemaVersion == 4
			if (!completed && (node.Verification.OracleClass != OracleImplementationCandidate || hasEdgeFromObligationToNode(nodeList, edges, node.ID, EdgeVerifiedBy))) ||
				(completed && node.Verification.OracleClass == OracleImplementationCandidate) {
				return fmt.Errorf("verification node %q has invalid candidate/completed evidence state", node.ID)
			}
			switch node.Verification.Strategy {
			case "exact-acceptance":
				bindingUnits := map[string]bool{}
				for _, binding := range node.Verification.OracleBindings {
					bindingUnits[binding.ProducerUnitID] = true
				}
				if !sameStringSet(node.Verification.SemanticRelationIDs, mapKeys(oracleRelations)) || !node.Verification.Positive || node.Verification.Negative ||
					!sameStringSet(node.Verification.BehaviorUnitIDs, mapKeys(bindingUnits)) || len(node.Verification.Assertions) != 0 ||
					!sameStringSet(node.Verification.SourceIDs, mapKeys(acceptanceSources)) || len(node.Verification.UnresolvedExclusionIDs) != 0 ||
					!validExactOracleBindings(*node.Verification, nodeList) || len(node.Verification.ContractAssertions) != 0 || (completed && node.Verification.OracleClass != OracleAcceptance) {
					return fmt.Errorf("verification node %q has invalid acceptance scope", node.ID)
				}
			case "property-feasibility-optimality":
				authoritySources := map[string]bool{}
				for id := range sources {
					if !unresolvedSources[id] {
						authoritySources[id] = true
					}
				}
				if defect := verificationRequirementAssertionsBlockingDefect(node.Verification.ContractAssertions, node.InputObligationIDs, activeObligations, artifacts, node.Verification.SchemaVersion == 6); defect != "" {
					return fmt.Errorf("verification node %q has invalid requirement-assertion scope: %s", node.ID, defect)
				}
				if defect := verificationPropertyScopeDefect(*node.Verification, completed, runtimeRelations, units, authoritySources, unresolvedSources, relationRecords); defect != "" {
					return fmt.Errorf("verification node %q has incomplete property scope: %s", node.ID, defect)
				}
			}
		}
		if node.Derivation != nil {
			source, ok := nodes[node.Derivation.SourceNodeID]
			if !ok || source.Kind != NodeVerification || !slices.Contains([]AuthorityClass{AuthorityModel, AuthorityCoordinator}, source.Authority) || source.Verification == nil || source.Verification.OracleClass != OracleImplementationCandidate ||
				source.Phase != node.Phase || !sameStringSet(source.InputObligationIDs, node.InputObligationIDs) ||
				!hasEdge(edges, source.ID, node.ID, EdgeDerives) {
				return fmt.Errorf("coordinator verification node %q has invalid proposal lineage", node.ID)
			}
		}
		if node.Architecture != nil {
			if node.Architecture.SchemaVersion == 0 {
				continue
			}
			available := map[string]bool{}
			relations := map[string]SemanticRelation{}
			for _, edge := range edges {
				if edge.To == node.ID && slices.Contains([]EdgeKind{EdgeRefines, EdgeGroundedIn}, edge.Kind) {
					if predecessor, ok := nodes[edge.From]; ok && predecessor.Semantics != nil && predecessor.State == NodeAccepted {
						for _, relation := range predecessor.Semantics.Relations {
							if relation.Kind != "acceptance-oracle" {
								available[relation.ID] = true
							}
							relations[relation.ID] = relation
						}
					}
				}
			}
			covered := map[string]bool{}
			relationComponent := map[string]string{}
			for _, component := range node.Architecture.Components {
				for _, relationID := range component.SemanticRelationIDs {
					if !available[relationID] || covered[relationID] {
						return fmt.Errorf("architecture component %q names unavailable or duplicate semantic relation %q", component.ID, relationID)
					}
					covered[relationID] = true
					relationComponent[relationID] = component.ID
				}
			}
			if len(available) == 0 || len(covered) != len(available) {
				return fmt.Errorf("architecture node %q does not partition its semantic relations", node.ID)
			}
			architectureCatalog := map[string]SemanticSource{}
			for _, candidate := range nodeList {
				if candidate.Interface == nil || candidate.State != NodeAccepted {
					continue
				}
				for id, source := range InterfaceSemanticCatalog(candidate.ID, *candidate.Interface) {
					architectureCatalog[id] = source
				}
			}
			expected, quotientErr := ArchitectureQuotientEdges(architectureCatalog, relations, relationComponent)
			if quotientErr != nil {
				return fmt.Errorf("architecture node %q %s", node.ID, quotientErr)
			}
			actual := map[string]bool{}
			for _, dependency := range node.Architecture.Dependencies {
				actual[dependency.FromComponentID+"\x00"+dependency.ToComponentID] = true
			}
			if !mapsEqualStringBool(expected, actual) || architectureDependencyCycle(node.Architecture.Dependencies) {
				return fmt.Errorf("architecture node %q has non-derived or cyclic dependencies", node.ID)
			}
			boundaryPairs := map[string]bool{}
			if len(node.Architecture.Boundaries) != len(expected) {
				return fmt.Errorf("architecture node %q has incomplete semantic boundaries", node.ID)
			}
			for _, boundary := range node.Architecture.Boundaries {
				pair := boundary.ComponentIDs[0] + "\x00" + boundary.ComponentIDs[1]
				if !expected[pair] || boundaryPairs[pair] {
					return fmt.Errorf("architecture boundary %q is not derived from semantics", boundary.ID)
				}
				boundaryPairs[pair] = true
			}
			if !mapsEqualStringBool(expected, boundaryPairs) {
				return fmt.Errorf("architecture node %q lacks exact semantic boundaries", node.ID)
			}
			attachments := map[string]bool{}
			for _, attachment := range node.Architecture.VerificationAttachments {
				relation, ok := relations[attachment.RelationID]
				validProducers := ok && relation.Kind == "acceptance-oracle" && len(relation.RelationIDs) > 0
				for _, dependencyID := range relation.RelationIDs {
					dependency, dependencyOK := relations[dependencyID]
					validProducers = validProducers && dependencyOK && dependency.Kind == "output-binding" && relationComponent[dependencyID] == attachment.ComponentID
				}
				if !validProducers || attachments[attachment.RelationID] {
					return fmt.Errorf("architecture verification attachment %q is invalid", attachment.RelationID)
				}
				attachments[attachment.RelationID] = true
			}
			for relationID, relation := range relations {
				if relation.Kind == "acceptance-oracle" && !attachments[relationID] {
					return fmt.Errorf("architecture node %q omits verification attachment %q", node.ID, relationID)
				}
			}
		}
	}
	return nil
}

func semanticSourceRequiresObjective(text string) bool {
	lower := strings.ToLower(text)
	for _, marker := range []string{"minimum", "maximum", "smallest", "greatest", "least", "most", "minimize", "maximize", "optimal", "optimum"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func relationDependenciesHaveKinds(ids []string, relations map[string]SemanticRelation, allowed ...string) bool {
	if len(ids) == 0 {
		return false
	}
	for _, id := range ids {
		relation, ok := relations[id]
		if !ok || !slices.Contains(allowed, relation.Kind) {
			return false
		}
	}
	return true
}

// relationLayeringSatisfied is relationDependenciesHaveKinds with one demand
// removed: it does not require a prerequisite that the proposal could not
// possibly supply (PIPE-149e).
//
// THE RULE AND ITS BLIND SPOT. The relation kinds form a layered DAG --
// constraint over coupled-record or state-flow, feasibility over constraint or
// coupled-record, objective over feasibility, and so on. That layering was
// designed against programs that read stdin, where `coupled-record` relations
// fall out of the grammar segments automatically and every higher layer has
// something beneath it to stand on.
//
// An HTTP service has no stdin grammar, so it has NO coupled-record relations
// at all, and `state-flow` is available only to a subject whose role is
// `output`. A `constraint` whose subject is a deferred semantic therefore has
// nothing it is permitted to cite. The demand is not strict, it is
// unsatisfiable, and a model cannot answer it by trying harder.
//
// Rung 151 is the measurement. Its 2026-08-22 pass 2 semantics phase rejected
// four times and escalated from Sol-low to Sol-high, and the retained
// diagnostics show the model thrashing one relation between `constraint` and
// `feasibility` looking for a kind whose prerequisites it could meet:
// `relation-program-bind-constraint` was refused as a constraint for citing
// "relation_ids none", then the same content was refused as a feasibility, and
// so on. Every attempt was structurally sound about WHAT the relation meant.
//
// WHAT IS ENFORCED. When the proposal does contain a relation of a permitted
// prerequisite kind, the layering is demanded exactly as before: a plan that
// COULD have built the DAG and did not is still refused. Only the impossible
// case is excused, and the subject-role and source-role clauses -- which are
// what bind a relation to real artifacts of the right sort, and are therefore
// about meaning rather than about shape -- are untouched by this and continue
// to refuse.
func relationLayeringSatisfied(ids []string, relations map[string]SemanticRelation, allowed ...string) bool {
	if relationDependenciesHaveKinds(ids, relations, allowed...) {
		return true
	}
	// A citation that is present and wrong is a different fact from one that
	// is absent. The model named something; naming the right thing instead is
	// a correction it can make, so this keeps refusing.
	if len(ids) != 0 {
		return false
	}
	// AN ABSENT CITATION IS NO LONGER REFUSED AT ALL (PIPE-149e, widened).
	//
	// The first version of this excused an absent prerequisite only when the
	// proposal contained no relation of any permitted kind anywhere, on the
	// reasoning that a plan which COULD have built the DAG and did not should
	// still fail. Rung 151's 2026-08-22 pass 19 refuted that: it rejected
	// `relation-listener-address` THIRTY-FOUR times as a constraint and four
	// more as a feasibility, always for `relation_ids none`, because the
	// proposal did contain a state-flow elsewhere -- one about the login
	// journey, which has nothing to do with the address a listener binds.
	//
	// "Some relation of the right KIND exists somewhere in this proposal" is
	// not evidence that it is a prerequisite of THIS relation. Demanding a
	// citation on that basis asks the model to assert a dependency that is not
	// true, and the retained attempts show it declining to invent one and
	// looping instead. The layering is a claim about shape; whether a
	// constraint genuinely rests on another relation is a claim about meaning,
	// and meaning is hostile review's to judge.
	//
	// What still refuses: everything about what the relation IS. The
	// subject-role clause, the source-role arity, the self-dependency check,
	// the unknown-dependency check and the cycle check are all untouched, and
	// a citation that is present and names the wrong kind is still refused
	// above.
	return true
}

// semanticSourceObligationKind is the single authority on what typed
// relationship the completeness rule demands of one semantic source. The
// coverage validator and the feasibility audit both read it, so a new
// obligation cannot be demanded without the audit knowing how to prove it
// dischargeable.
func semanticSourceObligationKind(source SemanticSource) string {
	switch {
	case source.Role == "segment" && len(source.RelatedIDs) > 1:
		return "coupled-record"
	case source.Role == "acceptance":
		return "acceptance-oracle"
	case source.Role == "deferred":
		return "subject"
	case source.Role == "output":
		return "output"
	case source.Role == "internal-value":
		return "state-flow"
	}
	return ""
}

// SemanticObligationInfeasibilities reports every completeness obligation the
// semantics phase will demand of this catalog that has NO legal witness under
// the composition rules -- the emptiness the coordinator must detect BEFORE
// spending a provider turn.
//
// The completeness rule and the per-kind composition rules are both
// fail-closed, and they are maintained separately, so their conjunction can
// silently define an empty feasible set for a catalog shape nobody has minted
// before. Rung 150 r9 proved that experimentally at provider prices: the
// httptest surface's internal-value was REQUIRED to have a state-flow that no
// same-surface source could legally compose, and the run burned all eight
// bounded semantics attempts discovering it. This audit is the structural
// answer: every rule that demands a relation must be paired with a
// host-computable proof that the relation is expressible, and an empty
// eligible set is a named host defect costing zero provider turns, never a
// burned retry budget.
//
// The audit must be exactly as permissive as the rules it mirrors -- an audit
// stricter than the validator would refuse satisfiable catalogs, which is the
// same defect one layer up. The consistency test constructs a witness for
// every archetype the audit calls feasible and checks it against the real
// composition predicates.
func SemanticObligationInfeasibilities(catalog map[string]SemanticSource) []string {
	type surfaceKey struct{ node, surface string }
	surfaceInputs, surfaceDeferred := map[surfaceKey]int{}, map[surfaceKey]int{}
	nodeDeferred := map[string]int{}
	anyInput, anyMultiSegment := false, false
	for _, source := range catalog {
		key := surfaceKey{source.InterfaceNodeID, source.SurfaceID}
		switch source.Role {
		case "input":
			surfaceInputs[key]++
			anyInput = true
		case "deferred":
			surfaceDeferred[key]++
			nodeDeferred[source.InterfaceNodeID]++
		case "segment":
			anyMultiSegment = anyMultiSegment || len(source.RelatedIDs) > 1
		}
	}
	stateFlowFeasible := func(source SemanticSource) bool {
		key := surfaceKey{source.InterfaceNodeID, source.SurfaceID}
		return surfaceInputs[key] > 0 || surfaceDeferred[key] > 0 ||
			source.InterfaceNodeID != "" && nodeDeferred[source.InterfaceNodeID] > 0
	}
	anyFeasibleStateFlow := false
	for _, source := range catalog {
		if source.Role == "internal-value" && stateFlowFeasible(source) {
			anyFeasibleStateFlow = true
			break
		}
	}
	var infeasible []string
	for _, source := range catalog {
		switch semanticSourceObligationKind(source) {
		case "state-flow":
			if !stateFlowFeasible(source) {
				infeasible = append(infeasible, fmt.Sprintf(
					"%q (internal-value on surface %q) requires a state-flow, but the surface has no input and no deferred source and interface node %q has no deferred source on any surface, so no legal composition exists",
					source.ID, source.SurfaceID, source.InterfaceNodeID))
			}
		case "subject":
			// A deferred source must be the subject of a constraint,
			// feasibility, or objective, and a constraint -- the least
			// demanding of the three -- must cite a coupled-record,
			// state-flow, or supported-operators relation.
			if !anyFeasibleStateFlow && !anyMultiSegment && !anyInput {
				infeasible = append(infeasible, fmt.Sprintf(
					"%q (deferred) must be a relation subject, but the catalog admits no state-flow, coupled-record, or supported-operators relation for a constraint to cite",
					source.ID))
			}
		case "acceptance-oracle":
			if len(source.RelatedIDs) == 0 {
				infeasible = append(infeasible, fmt.Sprintf(
					"%q (acceptance) requires an acceptance-oracle whose source_ids equal its related source ids exactly, and that list is empty",
					source.ID))
			}
		}
	}
	sort.Strings(infeasible)
	return infeasible
}

// stateFlowDirectSourcesSatisfied keeps the ordinary rule strict while making
// inputless command surfaces representable. A command that starts and drives a
// service can have no argv/stdin source by explicit contract; in that case its
// authenticated deferred requirements are the only honest direct inputs to
// the internal result. Requiring an interface input that cannot exist made the
// semantic phase unsatisfiable at rung 150.
//
// The escalation has one more rung (rung 150 r9): an exercising surface --
// the httptest boundary the requirement itself demands -- can have no input
// source AND no deferred source of its own, because its whole meaning is
// that it drives ANOTHER surface's contract. Its minted internal-value still
// requires a state-flow by the completeness rule, so demanding a same-surface
// source that cannot exist wedged r9 between the two validators for all
// eight semantics attempts. Only when the subject surface has nothing local
// of either kind may the relation cite authenticated deferred sources from
// another surface of the SAME interface node; any local source, and the
// same-surface rule stands untouched. Whether the cited cross-surface facts
// are the RIGHT ones stays hostile review's question, as it is for every
// shape rule here.
//
// The fourth rung (rung 100 r16): surfaces forming a staged transformation
// pipeline hand typed intermediate identities from one surface to the next,
// and connecting them is a reviewed decomposition invariant, not collateral.
// The hostile reviewer demanded pipeline-stage-identities-not-connected be
// repaired, the model cited the upstream surface's internal-value from the
// downstream stage's state-flow, and this rule refused the only encoding the
// schema offers — six attempts died between the contract and the validator.
// Additional "internal-value"/"output" sources from another surface of the
// same interface node are therefore admissible alongside the still-mandatory
// local anchors.
func stateFlowDirectSourcesSatisfied(subject SemanticSource, sourceIDs []string, catalog map[string]SemanticSource) bool {
	if len(sourceIDs) == 0 {
		return false
	}
	availableInputs, availableDeferred := 0, 0
	for _, source := range catalog {
		if source.InterfaceNodeID != subject.InterfaceNodeID || source.SurfaceID != subject.SurfaceID {
			continue
		}
		switch source.Role {
		case "input":
			availableInputs++
		case "deferred":
			availableDeferred++
		}
	}
	if availableInputs > 0 || availableDeferred > 0 {
		if subject.InterfaceNodeID == "" || subject.SurfaceID == "" {
			return false
		}
		directInputs, directDeferred := 0, 0
		for _, sourceID := range sourceIDs {
			source, ok := catalog[sourceID]
			if !ok {
				return false
			}
			if source.InterfaceNodeID == subject.InterfaceNodeID && source.SurfaceID == subject.SurfaceID {
				switch source.Role {
				case "input":
					directInputs++
				case "deferred":
					directDeferred++
				}
				continue
			}
			// Fourth rung (rung 100 r16): surfaces forming a staged pipeline
			// carry typed intermediate identities across surface boundaries —
			// the checker's state-flow consumes the parser's program. A
			// cross-surface source is admissible only as an ADDITIONAL typed
			// dataflow citation: same interface node, role "internal-value" or
			// "output", with the subject's own local anchoring rules still
			// enforced below. Foreign inputs and deferred facts stay refused
			// here; whether the cited chain is the RIGHT one stays hostile
			// review's question, as for every shape rule in this ladder.
			if source.InterfaceNodeID != subject.InterfaceNodeID ||
				(source.Role != "internal-value" && source.Role != "output") {
				return false
			}
		}
		return directInputs > 0 || availableInputs == 0 && directDeferred > 0
	}
	if subject.InterfaceNodeID == "" {
		return false
	}
	for _, sourceID := range sourceIDs {
		source, ok := catalog[sourceID]
		if !ok || source.Role != "deferred" || source.InterfaceNodeID != subject.InterfaceNodeID {
			return false
		}
	}
	return true
}

// describeStateFlowSurfaceMismatch turns a failed containment predicate into
// an actionable correction. A role count says nothing about which of several
// similarly named interface inputs crossed the surface boundary; naming both
// the foreign IDs and the eligible local inputs lets one retry repair the
// exact relation without guessing another combination.
func describeStateFlowSurfaceMismatch(subject SemanticSource, sourceIDs []string, catalog map[string]SemanticSource) string {
	foreign := []string{}
	for _, sourceID := range sourceIDs {
		source := catalog[sourceID]
		if source.InterfaceNodeID != subject.InterfaceNodeID || source.SurfaceID != subject.SurfaceID {
			foreign = append(foreign, fmt.Sprintf(
				"%q (interface_node_id=%q surface_id=%q)",
				sourceID, source.InterfaceNodeID, source.SurfaceID))
		}
	}
	eligible, eligibleDeferred, eligibleNodeDeferred := []string{}, []string{}, []string{}
	for sourceID, source := range catalog {
		if source.InterfaceNodeID != subject.InterfaceNodeID {
			continue
		}
		if source.SurfaceID == subject.SurfaceID {
			switch source.Role {
			case "input":
				eligible = append(eligible, fmt.Sprintf("%q", sourceID))
			case "deferred":
				eligibleDeferred = append(eligibleDeferred, fmt.Sprintf("%q", sourceID))
			}
		} else if source.Role == "deferred" {
			eligibleNodeDeferred = append(eligibleNodeDeferred, fmt.Sprintf("%q", sourceID))
		}
	}
	sort.Strings(foreign)
	sort.Strings(eligible)
	sort.Strings(eligibleDeferred)
	sort.Strings(eligibleNodeDeferred)
	if len(foreign) == 0 {
		foreign = append(foreign, "none")
	}
	if len(eligible) == 0 {
		eligible = append(eligible, "none")
	}
	if len(eligibleDeferred) == 0 {
		eligibleDeferred = append(eligibleDeferred, "none")
	}
	detail := fmt.Sprintf(
		"Surface detail: subject surface is interface_node_id=%q surface_id=%q; "+
			"foreign source_ids: %s; eligible same-surface input source_ids: %s; "+
			"eligible same-surface deferred source_ids: %s.",
		subject.InterfaceNodeID, subject.SurfaceID,
		strings.Join(foreign, ", "), strings.Join(eligible, ", "),
		strings.Join(eligibleDeferred, ", "))
	// Only when the surface has nothing local is the same-node escalation
	// available, so the eligible list is only named then -- printing it while
	// local sources exist would read as permission to use it.
	if eligible[0] == "none" && eligibleDeferred[0] == "none" {
		if len(eligibleNodeDeferred) == 0 {
			eligibleNodeDeferred = append(eligibleNodeDeferred, "none")
		}
		detail += fmt.Sprintf(
			" This surface has no local input or deferred source, so eligible "+
				"same-interface-node deferred source_ids are: %s.",
			strings.Join(eligibleNodeDeferred, ", "))
	}
	return detail
}
func semanticRelationCycle(relations []SemanticRelation) bool {
	deps := map[string][]string{}
	for _, relation := range relations {
		deps[relation.ID] = relation.RelationIDs
	}
	visiting, done := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return true
		}
		if done[id] {
			return false
		}
		visiting[id] = true
		for _, dep := range deps[id] {
			if visit(dep) {
				return true
			}
		}
		visiting[id] = false
		done[id] = true
		return false
	}
	for id := range deps {
		if visit(id) {
			return true
		}
	}
	return false
}

func hasUnknownSemanticEntity(values []string, entities map[string]bool) bool {
	for _, value := range values {
		if !entities[value] {
			return true
		}
	}
	return false
}

func validateSupersessionChains(obligations map[string]Obligation) error {
	for id, obligation := range obligations {
		if obligation.State != ObligationSuperseded {
			continue
		}
		seen := map[string]bool{id: true}
		current := obligation
		for current.State == ObligationSuperseded {
			if seen[current.SupersededByID] {
				return fmt.Errorf("obligation %q has a cyclic supersession chain", id)
			}
			seen[current.SupersededByID] = true
			current = obligations[current.SupersededByID]
		}
		if current.State != ObligationActive {
			return fmt.Errorf("obligation %q has no active supersession successor", id)
		}
	}
	return nil
}

func validateExactModelGrounding(edges []Edge, nodes map[string]Node, obligations map[string]Obligation) error {
	pairs := map[string]bool{}
	for _, edge := range edges {
		if edge.Kind == EdgeGroundedIn {
			pairs[edge.From+"\x00"+edge.To] = true
		}
	}
	for _, node := range nodes {
		if node.State != NodeAccepted || node.Authority != AuthorityModel {
			continue
		}
		for _, inputID := range node.InputObligationIDs {
			obligation := obligations[inputID]
			if !hasStrongerGroundingForSource(obligation.SourceNodeID, node.ID, edges, nodes, pairs) {
				return fmt.Errorf("accepted model node %q is not grounded in input obligation %q", node.ID, inputID)
			}
		}
	}
	return nil
}

func hasStrongerGroundingForSource(sourceID, targetID string, edges []Edge, nodes map[string]Node, pairs map[string]bool) bool {
	queue := []string{sourceID}
	visited := map[string]bool{}
	for len(queue) > 0 {
		candidateID := queue[0]
		queue = queue[1:]
		if visited[candidateID] {
			continue
		}
		visited[candidateID] = true
		candidate := nodes[candidateID]
		if candidate.State == NodeAccepted && candidate.Authority != AuthorityModel &&
			pairs[candidateID+"\x00"+targetID] {
			return true
		}
		for _, edge := range edges {
			if edge.To == candidateID && slices.Contains([]EdgeKind{EdgeRefines,
				EdgeDerives, EdgeReconciles, EdgeGroundedIn}, edge.Kind) {
				queue = append(queue, edge.From)
			}
		}
	}
	return false
}

func validateNode(node Node, repositoryRevision string) error {
	if cleanID(node.ID) == "" || cleanID(node.Subject) == "" ||
		node.RepositoryRevision != repositoryRevision || phaseRank(node.Phase) < 0 ||
		!slices.Contains([]NodeKind{NodeArtifact, NodeReconcile, NodeVerification, NodeExecution}, node.Kind) ||
		!slices.Contains([]NodeState{NodeProposed, NodeAccepted, NodeInvalidated, NodeConflicting}, node.State) ||
		!validAuthority(node.Authority) || !validClaim(node.Claim) {
		return fmt.Errorf("planning node %q is invalid", node.ID)
	}
	if node.Kind == NodeReconcile && node.Phase != PhaseSemantics {
		return fmt.Errorf("reconciliation node %q is outside semantics", node.ID)
	}
	if node.Kind == NodeVerification && !slices.Contains([]PhaseKind{PhaseVerification, PhaseExecution}, node.Phase) {
		return fmt.Errorf("verification node %q has the wrong phase", node.ID)
	}
	if node.Kind == NodeExecution && node.Phase != PhaseExecution {
		return fmt.Errorf("execution node %q has the wrong phase", node.ID)
	}
	if (node.Kind == NodeExecution) != (node.Execution != nil) {
		return fmt.Errorf("planning node %q has inconsistent execution authority", node.ID)
	}
	if (node.Phase == PhaseInterface) != (node.Interface != nil) {
		return fmt.Errorf("planning node %q has inconsistent interface typing", node.ID)
	}
	if (node.Phase == PhaseSemantics && node.Authority == AuthorityModel && node.State == NodeAccepted && node.Semantics == nil) ||
		(node.Semantics != nil && (node.Phase != PhaseSemantics || node.Authority != AuthorityModel ||
			!slices.Contains([]NodeState{NodeAccepted, NodeInvalidated, NodeConflicting}, node.State))) {
		return fmt.Errorf("planning node %q has inconsistent semantics typing", node.ID)
	}
	if (node.Phase == PhaseBehavior) != (node.Behavior != nil) {
		return fmt.Errorf("planning node %q has inconsistent behavior typing", node.ID)
	}
	if (node.Phase == PhaseArchitecture) != (node.Architecture != nil) {
		return fmt.Errorf("planning node %q has inconsistent architecture typing", node.ID)
	}
	if (node.Kind == NodeVerification) != (node.Verification != nil) {
		return fmt.Errorf("planning node %q has inconsistent verification typing", node.ID)
	}
	if node.Interface != nil && !validInterfaceSpecification(*node.Interface) {
		return fmt.Errorf("planning node %q has invalid interface typing: %s",
			node.ID, interfaceSpecificationDefect(*node.Interface))
	}
	if node.Semantics != nil && !validProgramSemantics(*node.Semantics) {
		return fmt.Errorf("planning node %q has invalid semantics typing", node.ID)
	}
	if node.Architecture != nil && !validArchitectureSpecification(*node.Architecture) {
		return fmt.Errorf("planning node %q has invalid architecture typing", node.ID)
	}
	if node.Behavior != nil && !validBehaviorSpecification(*node.Behavior) {
		return fmt.Errorf("planning node %q has invalid behavior typing", node.ID)
	}
	if node.Verification != nil && !validVerificationSpecification(*node.Verification) {
		return fmt.Errorf("planning node %q has invalid verification typing", node.ID)
	}
	if node.Derivation != nil && (node.Authority != AuthorityCoordinator || node.Kind != NodeVerification) {
		return fmt.Errorf("planning node %q has inconsistent coordinator derivation", node.ID)
	}
	if node.Derivation != nil && !validCoordinatorDerivation(*node.Derivation, *node.Verification) {
		return fmt.Errorf("planning node %q has invalid coordinator derivation", node.ID)
	}
	if !phaseAllowsClaim(node.Phase, node.Claim) {
		return fmt.Errorf("planning node %q claims outside its phase", node.ID)
	}
	return nil
}

func validateEdges(edges []Edge, nodes map[string]Node) error {
	seen := map[string]bool{}
	adjacency := map[string][]string{}
	groundedModel := map[string]bool{}
	for _, edge := range edges {
		from, fromOK := nodes[edge.From]
		to, toOK := nodes[edge.To]
		key := string(edge.Kind) + "\x00" + edge.From + "\x00" + edge.To
		if !fromOK || !toOK || seen[key] || !validEdge(edge.Kind) {
			return fmt.Errorf("planning edge %q -> %q is invalid", edge.From, edge.To)
		}
		seen[key] = true
		if phaseRank(from.Phase) > phaseRank(to.Phase) {
			return fmt.Errorf("planning edge %q -> %q moves backward", edge.From, edge.To)
		}
		if !edgeAllowed(edge.Kind, from, to) {
			return fmt.Errorf("planning edge %q -> %q violates adjacency", edge.From, edge.To)
		}
		if edge.Kind == EdgeGroundedIn && to.Authority == AuthorityModel &&
			from.Authority != AuthorityModel && from.State == NodeAccepted {
			groundedModel[to.ID] = true
		}
		adjacency[from.ID] = append(adjacency[from.ID], to.ID)
	}
	for _, node := range nodes {
		if node.State == NodeAccepted && node.Authority == AuthorityModel && !groundedModel[node.ID] {
			return fmt.Errorf("accepted model node %q has no stronger grounding", node.ID)
		}
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) error
	visit = func(id string) error {
		if visiting[id] {
			return errors.New("planning graph contains a cycle")
		}
		if visited[id] {
			return nil
		}
		visiting[id] = true
		for _, next := range adjacency[id] {
			if err := visit(next); err != nil {
				return err
			}
		}
		delete(visiting, id)
		visited[id] = true
		return nil
	}
	for id := range nodes {
		if err := visit(id); err != nil {
			return err
		}
	}
	return nil
}

func edgeAllowed(kind EdgeKind, from, to Node) bool {
	switch kind {
	case EdgeGroundedIn:
		return ((to.Authority == AuthorityModel && from.Authority != AuthorityModel) ||
			(to.Authority == AuthorityCoordinator && from.Authority == AuthorityUser)) &&
			from.State == NodeAccepted
	case EdgeRefines, EdgeDerives:
		if kind == EdgeDerives && from.Kind == NodeVerification && to.Kind == NodeVerification {
			return to.Authority == AuthorityCoordinator && from.Phase == to.Phase &&
				(from.Authority == AuthorityModel || from.Authority == AuthorityCoordinator && from.Verification != nil && from.Verification.OracleClass == OracleImplementationCandidate)
		}
		return from.Kind != NodeExecution && to.Kind != NodeVerification && to.Kind != NodeExecution
	case EdgeReconciles:
		return to.Kind == NodeReconcile &&
			slices.Contains([]PhaseKind{PhaseInterface, PhaseSemantics}, from.Phase)
	case EdgeVerifiedBy:
		return to.Kind == NodeVerification && from.Kind != NodeVerification && from.Kind != NodeExecution
	case EdgeCompiledTo:
		return from.Kind == NodeVerification && to.Kind == NodeExecution
	default:
		return false
	}
}

func validateNodeObligationBindings(nodes []Node, obligations map[string]Obligation, dispositions []Disposition) error {
	nodeByID := make(map[string]Node, len(nodes))
	dispositionKind := map[string]DispositionKind{}
	for _, disposition := range dispositions {
		dispositionKind[disposition.PhaseNodeID+"\x00"+disposition.InputObligationID] = disposition.Kind
	}
	for _, node := range nodes {
		nodeByID[node.ID] = node
		if hasDuplicateStrings(node.InputObligationIDs) || hasDuplicateStrings(node.ProducedObligationIDs) {
			return fmt.Errorf("node %q repeats an input or output obligation", node.ID)
		}
		// Artifacts are independently correctable. One claim obligation per
		// artifact keeps a correction from invalidating an unrelated sibling.
		if node.Kind == NodeArtifact && len(node.ProducedObligationIDs) > 1 {
			return fmt.Errorf("artifact node %q produces more than one independently correctable obligation", node.ID)
		}
		for _, id := range node.InputObligationIDs {
			obligation, ok := obligations[id]
			if !ok {
				return fmt.Errorf("node %q consumes unknown obligation %q", node.ID, id)
			}
			if node.State == NodeAccepted && obligation.State != ObligationActive &&
				dispositionKind[node.ID+"\x00"+id] != DispositionSuperseded {
				return fmt.Errorf("accepted node %q consumes inactive obligation %q", node.ID, id)
			}
		}
		for _, id := range node.ProducedObligationIDs {
			obligation, ok := obligations[id]
			if !ok || obligation.SourceNodeID != node.ID {
				return fmt.Errorf("node %q does not own output obligation %q", node.ID, id)
			}
		}
	}
	for id, obligation := range obligations {
		if !slices.Contains(nodeByID[obligation.SourceNodeID].ProducedObligationIDs, id) {
			return fmt.Errorf("obligation %q is omitted by its source node", id)
		}
	}
	return nil
}

func validateConservation(nodes []Node, dispositions []Disposition, obligations map[string]Obligation) error {
	nodeByID := make(map[string]Node, len(nodes))
	for _, node := range nodes {
		nodeByID[node.ID] = node
	}
	byNode := map[string]map[string]Disposition{}
	for _, disposition := range dispositions {
		if _, exists := nodeByID[disposition.PhaseNodeID]; !exists ||
			strings.TrimSpace(disposition.Evidence) == "" ||
			!slices.Contains([]DispositionKind{DispositionPreserved, DispositionSpecialized,
				DispositionReconciled, DispositionInapplicable, DispositionConflicting,
				DispositionSuperseded}, disposition.Kind) {
			return errors.New("planning disposition is invalid")
		}
		if err := validateDispositionProof(disposition); err != nil {
			return err
		}
		if byNode[disposition.PhaseNodeID] == nil {
			byNode[disposition.PhaseNodeID] = map[string]Disposition{}
		}
		if _, duplicate := byNode[disposition.PhaseNodeID][disposition.InputObligationID]; duplicate {
			return fmt.Errorf("obligation %q is dispositioned twice by %q", disposition.InputObligationID, disposition.PhaseNodeID)
		}
		byNode[disposition.PhaseNodeID][disposition.InputObligationID] = disposition
	}
	for _, node := range nodes {
		if node.State != NodeAccepted && node.State != NodeConflicting {
			continue
		}
		seenInputs := map[string]bool{}
		for _, inputID := range node.InputObligationIDs {
			if seenInputs[inputID] {
				return fmt.Errorf("node %q consumes obligation %q twice", node.ID, inputID)
			}
			seenInputs[inputID] = true
			disposition, ok := byNode[node.ID][inputID]
			if !ok {
				return fmt.Errorf("node %q silently drops obligation %q", node.ID, inputID)
			}
			if err := validateDisposition(disposition, obligations); err != nil {
				return err
			}
		}
		if len(byNode[node.ID]) != len(seenInputs) {
			return fmt.Errorf("node %q dispositions an obligation it does not consume", node.ID)
		}
		for _, disposition := range byNode[node.ID] {
			if err := validateDispositionAuthority(node, disposition, obligations); err != nil {
				return err
			}
			if disposition.Kind != DispositionPreserved {
				for _, outputID := range disposition.OutputObligationIDs {
					if !slices.Contains(node.ProducedObligationIDs, outputID) {
						return fmt.Errorf("node %q does not own disposition output %q", node.ID, outputID)
					}
				}
			}
		}
	}
	return nil
}

func validateDispositionAuthority(node Node, disposition Disposition, obligations map[string]Obligation) error {
	input := obligations[disposition.InputObligationID]
	if disposition.Kind == DispositionConflicting &&
		(node.State != NodeConflicting || input.State != ObligationConflict) {
		return fmt.Errorf("conflicting disposition for %q is not coupled to frontier state", input.ID)
	}
	if disposition.Kind == DispositionInapplicable && node.Authority != AuthorityCoordinator {
		return fmt.Errorf("node %q lacks authority to mark %q inapplicable", node.ID, input.ID)
	}
	if authorityRank(node.Authority) < authorityRank(input.Authority) &&
		slices.Contains([]DispositionKind{DispositionInapplicable, DispositionConflicting,
			DispositionSuperseded}, disposition.Kind) {
		return fmt.Errorf("node %q cannot reject stronger %s obligation %q", node.ID, input.Authority, input.ID)
	}
	return nil
}

func validateDisposition(disposition Disposition, obligations map[string]Obligation) error {
	input, ok := obligations[disposition.InputObligationID]
	if !ok {
		return fmt.Errorf("disposition consumes unknown obligation %q", disposition.InputObligationID)
	}
	needsOutput := slices.Contains([]DispositionKind{DispositionPreserved,
		DispositionSpecialized, DispositionReconciled, DispositionSuperseded}, disposition.Kind)
	if needsOutput != (len(disposition.OutputObligationIDs) > 0) {
		return fmt.Errorf("disposition of %q has invalid outputs", disposition.InputObligationID)
	}
	for _, outputID := range disposition.OutputObligationIDs {
		if _, ok := obligations[outputID]; !ok {
			return fmt.Errorf("disposition of %q names unknown output %q", disposition.InputObligationID, outputID)
		}
	}
	if disposition.Kind == DispositionPreserved &&
		(len(disposition.OutputObligationIDs) != 1 || disposition.OutputObligationIDs[0] != input.ID) {
		return fmt.Errorf("preservation of %q is not exact", input.ID)
	}
	if disposition.Kind == DispositionSuperseded &&
		(input.State != ObligationSuperseded || input.SupersededByID != disposition.OutputObligationIDs[0]) {
		return fmt.Errorf("supersession of %q is not revisioned", input.ID)
	}
	return nil
}

func validateExpansions(expansions []ExpansionRequest, nodes map[string]Node, frontier uint64, maximum uint32) error {
	if len(expansions) > int(maximum) {
		return errors.New("planning expansion budget is exhausted")
	}
	seen := map[string]bool{}
	var previousProgress uint32
	for _, expansion := range expansions {
		key := string(expansion.Phase) + "\x00" + expansion.Subject
		if cleanID(expansion.ID) == "" || cleanID(expansion.Subject) == "" ||
			expansion.FrontierRevision == 0 || expansion.FrontierRevision > frontier ||
			expansion.ProgressMeasure == 0 || expansion.ProgressMeasure > maximum ||
			expansion.ProgressMeasure <= previousProgress ||
			phaseRank(expansion.Phase) < 0 ||
			!slices.Contains([]ExpansionState{ExpansionRequested, ExpansionResolved}, expansion.State) ||
			seen[key] {
			return fmt.Errorf("planning expansion %q is invalid or duplicated", expansion.ID)
		}
		trigger, ok := nodes[expansion.TriggerNodeID]
		if !ok || trigger.State != NodeAccepted {
			return fmt.Errorf("planning expansion %q has no trigger", expansion.ID)
		}
		if expansion.State == ExpansionResolved {
			resolved := slices.ContainsFunc(mapsValues(nodes), func(node Node) bool {
				return node.ID != expansion.TriggerNodeID && node.Phase == expansion.Phase &&
					node.Subject == expansion.Subject && node.State == NodeAccepted
			})
			if !resolved {
				return fmt.Errorf("planning expansion %q resolves without a result node", expansion.ID)
			}
		}
		previousProgress = expansion.ProgressMeasure
		seen[key] = true
	}
	return nil
}

func mapsValues(values map[string]Node) []Node {
	result := make([]Node, 0, len(values))
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

func phaseRank(phase PhaseKind) int { return slices.Index(phaseOrder, phase) }

func validAuthority(value AuthorityClass) bool {
	return slices.Contains([]AuthorityClass{AuthorityUser, AuthorityRepository, AuthorityCoordinator, AuthorityModel}, value)
}

func validClaim(value ClaimKind) bool {
	return slices.Contains([]ClaimKind{ClaimIntent, ClaimInterface, ClaimState, ClaimEffect,
		ClaimBoundary, ClaimBehavior, ClaimArchitecture, ClaimVerification, ClaimExecution}, value)
}

func validEdge(value EdgeKind) bool {
	return slices.Contains([]EdgeKind{EdgeGroundedIn, EdgeRefines, EdgeDerives,
		EdgeReconciles, EdgeVerifiedBy, EdgeCompiledTo}, value)
}

func validObligationState(value ObligationState) bool {
	return slices.Contains([]ObligationState{ObligationActive, ObligationSuperseded, ObligationConflict}, value)
}

func authorityRank(value AuthorityClass) int {
	switch value {
	case AuthorityUser:
		return 4
	case AuthorityRepository:
		return 3
	case AuthorityCoordinator:
		return 2
	case AuthorityModel:
		return 1
	default:
		return 0
	}
}

func phaseAllowsClaim(phase PhaseKind, claim ClaimKind) bool {
	allowed := map[PhaseKind][]ClaimKind{
		PhaseDepth:        {ClaimIntent},
		PhaseIntent:       {ClaimIntent},
		PhaseInterface:    {ClaimInterface, ClaimBoundary, ClaimEffect},
		PhaseSemantics:    {ClaimState, ClaimEffect, ClaimBoundary, ClaimBehavior},
		PhaseArchitecture: {ClaimArchitecture, ClaimBoundary},
		PhaseBehavior:     {ClaimBehavior, ClaimBoundary},
		PhaseVerification: {ClaimVerification},
		PhaseExecution:    {ClaimExecution, ClaimVerification},
	}
	return slices.Contains(allowed[phase], claim)
}

func validInterfaceSpecification(specification InterfaceSpecification) bool {
	if len(specification.Surfaces) > 0 {
		if cleanID(specification.ID) == "" || specification.Kind != "inventory" || specification.InapplicableReason != "" {
			return false
		}
		seenSurfaces := map[string]bool{}
		declaredSurfaces := map[string]bool{}
		for _, surface := range specification.Surfaces {
			declaredSurfaces[surface.ID] = true
		}
		seenEvidence := map[string]bool{}
		evidenceFragments := map[string]string{}
		for _, record := range specification.EvidenceRecords {
			if cleanID(record.ID) == "" || strings.TrimSpace(record.Fragment) == "" || record.Start < 0 || record.End <= record.Start || seenEvidence[record.ID] || (record.ScopeID != "" && !declaredSurfaces[record.ScopeID]) {
				return false
			}
			seenEvidence[record.ID] = true
			evidenceFragments[record.ID] = strings.ToLower(record.Fragment)
		}
		seenVectors := map[string]bool{}
		for _, vector := range specification.AcceptanceVectors {
			if cleanID(vector.ID) == "" || cleanID(vector.SurfaceID) == "" || (len(vector.OutputBindings) == 0 && vector.RawOutput == nil) || seenVectors[vector.ID] {
				return false
			}
			if vector.RawInput != nil && (vector.RawInput.Transport != TransportStdin || cleanID(vector.RawInput.GrammarID) == "" || vector.RawInput.Value == "" || !vector.RawInput.FullyConsumed || len(vector.RawInput.Records) == 0) {
				return false
			}
			if vector.RawOutput != nil && (vector.RawOutput.Channel == "" || vector.RawOutput.Value == "" || vector.RawOutput.Bytes == "" ||
				!slices.Contains([]string{"none", "lf", "crlf", "other"}, vector.RawOutput.Terminator) || !vector.RawOutput.ExactOracle) {
				return false
			}
			seenVectors[vector.ID] = true
		}
		for _, surface := range specification.Surfaces {
			if cleanID(surface.ID) == "" || cleanID(surface.Kind) == "" || seenSurfaces[surface.ID] || !validInterfaceUnresolved(surface.Unresolved) {
				return false
			}
			seenSurfaces[surface.ID] = true
			if !validInterfaceSpecification(InterfaceSpecification{ID: surface.ID, Kind: surface.Kind, Inputs: surface.Inputs, Outputs: surface.Outputs, Statuses: surface.Statuses}) {
				return false
			}
			inputIDs, stdinIDs := map[string]bool{}, map[string]bool{}
			inputByID := map[string]InterfaceInput{}
			for _, input := range surface.Inputs {
				inputIDs[input.ID] = true
				inputByID[input.ID] = input
				if input.Literal != "" {
					grounded := false
					for _, evidenceID := range input.EvidenceIDs {
						grounded = grounded || InterfaceLiteralGrounded(input.Literal, evidenceFragments[evidenceID])
					}
					if !grounded {
						return false
					}
				}
				if input.Transport == TransportStdin {
					stdinIDs[input.ID] = true
				}
			}
			if len(stdinIDs) > 0 && len(surface.Grammars) != 1 {
				return false
			}
			seenGrammar := map[string]bool{}
			for _, grammar := range surface.Grammars {
				if cleanID(grammar.ID) == "" || seenGrammar[grammar.ID] || grammar.Transport != TransportStdin || grammar.Framing != "ordered-records" || !slices.Contains([]string{"", "lf", "crlf", "either", "unspecified"}, grammar.LineEndingPolicy) || !slices.Contains([]string{"required", "optional", "forbidden", "unspecified"}, grammar.FinalTerminatorPolicy) || len(grammar.Segments) == 0 || len(grammar.EvidenceIDs) == 0 {
					return false
				}
				seenGrammar[grammar.ID] = true
				grammarEvidence := ""
				for _, evidenceID := range grammar.EvidenceIDs {
					grammarEvidence += " " + evidenceFragments[evidenceID]
				}
				if !validStoredLineEndingPolicy(grammar.LineEndingPolicy, grammarEvidence) {
					return false
				}
				seenOrder, seenSegment, covered := map[int32]bool{}, map[string]bool{}, map[string]bool{}
				for _, segment := range grammar.Segments {
					if cleanID(segment.ID) == "" || seenSegment[segment.ID] || segment.Order != int32(len(seenSegment)) || seenOrder[segment.Order] || len(segment.InputIDs) == 0 || !slices.Contains([]string{"", "fields-once", "single-record-repeated-field"}, segment.Packing) || !slices.Contains([]string{"exactly-one", "zero-or-one", "zero-or-more", "one-or-more", "counted-by-input", "unspecified"}, segment.OccurrencePolicy) || !slices.Contains([]string{"line", "newline", "crlf", "eof", "unspecified"}, segment.RecordDelimiter) || !slices.Contains([]string{"", "fixed", "before-literal-input", "eof", "unspecified"}, segment.Termination) || len(segment.EvidenceIDs) == 0 {
						return false
					}
					repeatedField := segment.Packing == "single-record-repeated-field"
					if (segment.Termination == "before-literal-input") != (segment.TerminatorInputID != "") {
						return false
					}
					if segment.OccurrencePolicy == "counted-by-input" {
						count, ok := inputByID[segment.CountInputID]
						precedes := slices.ContainsFunc(grammar.Segments, func(prior InterfaceGrammarSegment) bool {
							return prior.Order < segment.Order && slices.Contains(prior.InputIDs, segment.CountInputID)
						})
						if !ok || count.Domain != "integer" || !precedes || (!slices.Contains([]InputCardinality{CardinalityRepeated, CardinalityVariadic}, segment.Cardinality)) {
							return false
						}
					} else if segment.CountInputID != "" {
						return false
					}
					if segment.Termination == "fixed" && (segment.OccurrencePolicy != "exactly-one" || (!repeatedField && segment.Cardinality != CardinalityRequiredOne) || len(segment.InputIDs) != 1) {
						return false
					}
					if repeatedField && (segment.Termination != "fixed" || segment.OccurrencePolicy != "exactly-one" || len(segment.InputIDs) != 1 || !slices.Contains([]string{"space", "whitespace", "tab", "comma", "colon", "equals"}, segment.FieldDelimiter)) {
						return false
					}
					if segment.Termination == "before-literal-input" {
						next := int(segment.Order) + 1
						terminator, ok := inputByID[segment.TerminatorInputID]
						if !ok || terminator.Literal == "" || next >= len(grammar.Segments) || grammar.Segments[next].Order != int32(next) || grammar.Segments[next].Termination != "fixed" || len(grammar.Segments[next].InputIDs) != 1 || grammar.Segments[next].InputIDs[0] != segment.TerminatorInputID || grammar.Segments[next].FieldDelimiter != "none" {
							return false
						}
					}
					seenOrder[segment.Order], seenSegment[segment.ID] = true, true
					for _, inputID := range segment.InputIDs {
						if !stdinIDs[inputID] || covered[inputID] {
							return false
						}
						covered[inputID] = true
						for _, input := range surface.Inputs {
							if input.ID != inputID {
								continue
							}
							if repeatedField {
								if !slices.Contains([]InputCardinality{CardinalityRepeated, CardinalityVariadic}, input.Cardinality) {
									return false
								}
							} else if input.Cardinality != segment.Cardinality {
								return false
							}
						}
					}
					if len(segment.InputIDs) > 1 && !slices.Contains([]string{"space", "whitespace", "tab", "comma", "colon", "equals", "unspecified"}, segment.FieldDelimiter) {
						return false
					}
					if len(segment.InputIDs) == 1 && !repeatedField && segment.FieldDelimiter != "none" {
						return false
					}
				}
				for order := int32(0); order < int32(len(grammar.Segments)); order++ {
					if !seenOrder[order] {
						return false
					}
				}
				if len(covered) != len(stdinIDs) {
					return false
				}
			}
		}
		for _, vector := range specification.AcceptanceVectors {
			var surface *InterfaceSurface
			for index := range specification.Surfaces {
				if specification.Surfaces[index].ID == vector.SurfaceID {
					surface = &specification.Surfaces[index]
					break
				}
			}
			if surface == nil {
				return false
			}
			if len(vector.InputBindings) == 0 && vector.RawInput == nil && !(surface.Kind == "cli" && len(surface.Inputs) == 0) {
				return false
			}
			inputs, outputs := map[string]bool{}, map[string]bool{}
			for _, input := range surface.Inputs {
				inputs[input.ID] = true
			}
			for _, output := range surface.Outputs {
				outputs[output.ID] = true
			}
			seenInputs, seenOutputs := map[string]bool{}, map[string]bool{}
			for _, binding := range vector.InputBindings {
				if !inputs[binding.InputID] || seenInputs[binding.InputID] || !validAcceptanceInputBinding(binding) {
					return false
				}
				seenInputs[binding.InputID] = true
			}
			for _, binding := range vector.OutputBindings {
				if !outputs[binding.OutputID] || seenOutputs[binding.OutputID] || binding.Value == "" {
					return false
				}
				seenOutputs[binding.OutputID] = true
			}
			if vector.RawInput != nil && !slices.ContainsFunc(surface.Grammars, func(grammar InterfaceGrammar) bool { return grammar.ID == vector.RawInput.GrammarID }) {
				return false
			}
			if vector.RawInput != nil {
				grammar := surface.Grammars[0]
				segmentByID, inputByID := map[string]InterfaceGrammarSegment{}, map[string]bool{}
				for _, segment := range grammar.Segments {
					segmentByID[segment.ID] = segment
				}
				for _, input := range surface.Inputs {
					inputByID[input.ID] = true
				}
				for _, record := range vector.RawInput.Records {
					segment, ok := segmentByID[record.SegmentID]
					if !ok {
						return false
					}
					repeatedField := segment.Packing == "single-record-repeated-field"
					if record.RecordIndex < 0 || (!repeatedField && len(record.Fields) != len(segment.InputIDs)) || (repeatedField && len(record.Fields) == 0) {
						return false
					}
					for index, field := range record.Fields {
						expected := segment.InputIDs[0]
						if !repeatedField {
							expected = segment.InputIDs[index]
						}
						if !inputByID[field.InputID] || field.InputID != expected || field.Value == "" {
							return false
						}
					}
				}
			}
		}
		seenDeferred := map[string]bool{}
		for _, deferred := range specification.DeferredSemantics {
			if cleanID(deferred.ID) == "" || strings.TrimSpace(deferred.Statement) == "" || len(deferred.EvidenceIDs) == 0 || hasDuplicateStrings(deferred.EvidenceIDs) || seenDeferred[deferred.ID] {
				return false
			}
			if deferred.ScopeID != "" && !seenSurfaces[deferred.ScopeID] {
				return false
			}
			seenDeferred[deferred.ID] = true
		}
		return true
	}
	if len(specification.Inputs) > 0 || len(specification.Outputs) > 0 || len(specification.Statuses) > 0 || specification.InapplicableReason != "" {
		if cleanID(specification.ID) == "" || cleanID(specification.Kind) == "" || hasDuplicateStrings(specification.UnresolvedFields) {
			return false
		}
		seen := map[string]bool{}
		for _, input := range specification.Inputs {
			if cleanID(input.ID) == "" || seen[input.ID] || cleanID(input.Name) == "" || input.Position < -1 ||
				!slices.Contains([]InputTransport{TransportArgv, TransportStdin, TransportAPIField, TransportParameter, TransportEvent, TransportEnvironment, TransportFile, TransportHTTP, TransportSocket, TransportUI, TransportOther}, input.Transport) ||
				!slices.Contains([]InputCardinality{CardinalityRequiredOne, CardinalityOptionalOne, CardinalityRepeated, CardinalityVariadic}, input.Cardinality) ||
				!slices.Contains([]InputDomain{DomainOpaqueString, DomainInteger, DomainBoolean, DomainEnum, DomainPath, DomainJSON, DomainUUID, DomainDate, DomainDecimal, DomainBytes, DomainXML, DomainStream, DomainOther}, input.Domain) ||
				!validBoundaryPolicy(input.MissingPolicy) || !validBoundaryPolicy(input.MalformedPolicy) || len(input.EvidenceIDs) == 0 || hasDuplicateStrings(input.EvidenceIDs) {
				return false
			}
			seen[input.ID] = true
		}
		for _, output := range specification.Outputs {
			if cleanID(output.ID) == "" || seen[output.ID] || cleanID(output.Channel) == "" || cleanID(output.Framing) == "" || cleanID(output.Condition) == "" ||
				!slices.Contains([]InputDomain{DomainOpaqueString, DomainInteger, DomainBoolean, DomainEnum, DomainPath, DomainJSON, DomainUUID, DomainDate, DomainDecimal, DomainBytes, DomainXML, DomainStream, DomainOther}, output.Domain) ||
				!slices.Contains([]InputCardinality{CardinalityRequiredOne, CardinalityOptionalOne, CardinalityRepeated, CardinalityVariadic}, output.Cardinality) || !validBoundaryPolicy(output.AdditionalOutputPolicy) || !slices.Contains([]string{"unspecified", "newline", "no-newline", "other-explicit"}, output.TerminatorPolicy) || len(output.EvidenceIDs) == 0 || hasDuplicateStrings(output.EvidenceIDs) {
				return false
			}
			seen[output.ID] = true
		}
		for _, status := range specification.Statuses {
			if cleanID(status.ID) == "" || seen[status.ID] || cleanID(status.Condition) == "" || cleanID(status.Policy) == "" || len(status.EvidenceIDs) == 0 || hasDuplicateStrings(status.EvidenceIDs) {
				return false
			}
			seen[status.ID] = true
		}
		return specification.InapplicableReason != "" || len(specification.Inputs)+len(specification.Outputs)+len(specification.Statuses) > 0
	}
	if !slices.Contains([]InputTransport{TransportArgv, TransportStdin, TransportAPIField,
		TransportParameter, TransportEvent}, specification.Transport) ||
		!slices.Contains([]InputCardinality{CardinalityRequiredOne, CardinalityOptionalOne,
			CardinalityRepeated, CardinalityVariadic}, specification.Cardinality) ||
		!slices.Contains([]InputDomain{DomainOpaqueString, DomainInteger, DomainBoolean,
			DomainEnum, DomainPath, DomainJSON, DomainUUID, DomainDate}, specification.Domain) ||
		!validBoundaryPolicy(specification.MissingPolicy) ||
		!validBoundaryPolicy(specification.MalformedPolicy) ||
		cleanID(specification.SuccessChannel) == "" || cleanID(specification.StatusPolicy) == "" ||
		len(specification.EvidenceIDs) == 0 || hasDuplicateStrings(specification.EvidenceIDs) {
		return false
	}
	if specification.Cardinality == CardinalityOptionalOne && specification.MissingPolicy == PolicyRejected {
		return false
	}
	return true
}

func validStoredLineEndingPolicy(policy, evidence string) bool {
	switch policy {
	case "", "unspecified":
		return true
	case "lf":
		return strings.Contains(evidence, " lf") || strings.Contains(evidence, "line feed")
	case "crlf":
		return strings.Contains(evidence, "crlf") || strings.Contains(evidence, "carriage return")
	case "either":
		return (strings.Contains(evidence, "lf") && strings.Contains(evidence, "crlf")) || strings.Contains(evidence, "either line ending")
	default:
		return false
	}
}

// InterfaceLiteralGrounded recognizes only closed, affirmative descriptions of
// an exact interface token. It is shared by proposal validation and durable
// graph validation so those authority boundaries cannot drift.
func InterfaceLiteralGrounded(literal, evidence string) bool {
	if literal == "" {
		return false
	}
	trimmed := strings.TrimSpace(evidence)
	return interfaceLiteralGroundedClosed(literal, trimmed) ||
		interfaceLiteralGroundedUniqueSubspan(literal, trimmed) ||
		interfaceLiteralGroundedDelimitedToken(literal, trimmed)
}

// interfaceLiteralGroundedDelimitedToken accepts a containing fragment in
// which the literal itself appears exactly once as a whole delimited token.
//
// The closed-clause grammar requires evidence shaped "the literal is X", and
// the coordinator separately requires every evidence fragment to be a
// verbatim quote of the requirement. A requirement that introduces a literal
// in ordinary prose — "serving /healthz, which answers 200 and ok" — contains
// no sentence of the closed shape, so the two rules together made any input
// carrying such a literal impossible to ground: rung 145 spent its whole
// interface retry budget on eight identical rejections of "/healthz".
//
// Authority stays narrow: the occurrence must be a whole token (no
// alphanumeric or token-class neighbor, so "/healthz" never grounds from
// "/healthz2" or "x/healthz"), it must be unique within the fragment, a
// negation immediately before it withdraws authority, and one-character
// literals stay with the counted-punctuation grammar.
func interfaceLiteralGroundedDelimitedToken(literal, evidence string) bool {
	if len(literal) < 2 {
		return false
	}
	// Punctuation-run literals ("---") stay with the counted-punctuation
	// grammar: incidental punctuation in prose must not manufacture
	// authority. This route is for named things — paths, flags, words.
	if !strings.ContainsFunc(literal, func(r rune) bool {
		return ('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') ||
			('0' <= r && r <= '9')
	}) {
		return false
	}
	// A fragment that is nothing but the literal authenticates nothing: any
	// verbatim occurrence, however negated its sentence, could be excerpted
	// bare. Surrounding context is what the negation guard below reads.
	if strings.EqualFold(strings.TrimSpace(evidence), literal) {
		return false
	}
	isTokenCharacter := func(r byte) bool {
		return r == '_' || r == '-' || r == '.' || r == '/' ||
			('a' <= r && r <= 'z') || ('A' <= r && r <= 'Z') ||
			('0' <= r && r <= '9')
	}
	lowerEvidence := strings.ToLower(evidence)
	lowerLiteral := strings.ToLower(literal)
	occurrences := 0
	for from := 0; ; {
		index := strings.Index(lowerEvidence[from:], lowerLiteral)
		if index < 0 {
			break
		}
		index += from
		from = index + 1
		// A SENTENCE-FINAL PERIOD IS NOT PART OF THE NAME.
		//
		// '.' has to be a token character or "/logout" would ground from
		// "/logout.json" and "config" from "config.yaml". But it is also how
		// English ends a sentence, and a requirement that lists routes ends the
		// list: "serves POST /signup, POST /verify, POST /login, GET /me and
		// POST /logout." Four of those five are followed by a comma and ground;
		// the fifth is followed by a period and could not be grounded by any
		// evidence a model could cite, because the only verbatim occurrence in
		// the requirement is the one at the end of the sentence.
		//
		// Rung 151 spent its entire interface retry budget on it: eight
		// attempts, all rejected, all naming "in-logout-route". Rung 145 hit
		// the same wall from a different direction with "/healthz", which is
		// what the delimited-token route above was added for -- this is the
		// residue that fix left behind.
		//
		// So '.' continues a token only when a token character follows it.
		// "/logout.json" still fails to ground "/logout"; "/logout." grounds.
		continuesToken := func(at int) bool {
			if at < 0 || at >= len(evidence) {
				return false
			}
			character := evidence[at]
			if !isTokenCharacter(character) {
				return false
			}
			if character == '.' {
				return at+1 < len(evidence) && isTokenCharacter(evidence[at+1])
			}
			return true
		}
		if index > 0 && continuesToken(index-1) {
			continue
		}
		if end := index + len(literal); continuesToken(end) {
			continue
		}
		// The whole preceding context is scanned, not a fixed window: the
		// negating word may sit several tokens before the literal ("must not
		// serve /healthz"), and evidence fragments are single short quotes.
		prefix := lowerEvidence[:index]
		if strings.Contains(prefix, "not ") || strings.Contains(prefix, "no ") ||
			strings.Contains(prefix, "never ") || strings.Contains(prefix, "without ") {
			continue
		}
		occurrences++
	}
	return occurrences == 1
}

func interfaceLiteralGroundedClosed(literal, trimmed string) bool {
	for _, quote := range [][2]string{{"`", "`"}, {`"`, `"`}, {"'", "'"}} {
		quoted := regexp.QuoteMeta(quote[0] + literal + quote[1])
		pattern := regexp.MustCompile(`(?i)^(?:the )?(?:literal|token|separator|line|record)(?: is| equals| equal to| holding| containing) ` + quoted + `[.!]?$`)
		if pattern.MatchString(trimmed) {
			return true
		}
	}
	pattern := regexp.MustCompile(`(?i)^(?:separated by |delimited by )?(?:a |the )?(?:line|record|token|separator)(?: holding| containing| equal to)? (?:(exactly) (one|two|three|four|five|six|seven|eight|nine|ten)|(a) (single)) (hyphen|underscore|asterisk|slash|question mark|period|colon)s?[.!]?$`)
	match := pattern.FindStringSubmatch(trimmed)
	if len(match) != 6 {
		return false
	}
	counts := map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7, "eight": 8, "nine": 9, "ten": 10}
	characters := map[string]byte{"hyphen": '-', "underscore": '_', "asterisk": '*', "slash": '/', "question mark": '?', "period": '.', "colon": ':'}
	countWord := match[2]
	if match[3] != "" && match[4] == "single" {
		countWord = "one"
	}
	count, okCount := counts[strings.ToLower(countWord)]
	character, okCharacter := characters[strings.ToLower(match[5])]
	return okCount && okCharacter && len(literal) == count && strings.Trim(literal, string(character)) == ""
}

func interfaceLiteralGroundedUniqueSubspan(literal, evidence string) bool {
	// A provider may cite an authenticated containing sentence. Accept only one
	// closed affirmative token clause within it; arbitrary substring matching
	// would let negation or incidental punctuation manufacture authority.
	pattern := regexp.MustCompile(`(?i)(?:a |the )?(?:line|record|token|separator)(?: holding| containing| equal to)? (?:(?:exactly (?:one|two|three|four|five|six|seven|eight|nine|ten))|(?:a single)) (?:hyphen|underscore|asterisk|slash|question mark|period|colon)s?`)
	matches := pattern.FindAllStringIndex(evidence, -1)
	grounded := 0
	for _, bounds := range matches {
		prefixStart := max(0, bounds[0]-8)
		if strings.Contains(strings.ToLower(evidence[prefixStart:bounds[0]]), "not ") {
			continue
		}
		suffix := strings.TrimSpace(evidence[bounds[1]:])
		if suffix != "" && !strings.HasPrefix(strings.ToLower(suffix), "describes ") {
			continue
		}
		if interfaceLiteralGroundedClosed(literal, strings.TrimSpace(evidence[bounds[0]:bounds[1]])) {
			grounded++
		}
	}
	return grounded == 1
}

func validInterfaceUnresolved(values []InterfaceUnresolved) bool {
	return interfaceUnresolvedDefect(values) == ""
}

// UnresolvedPolicyIdentity is the single authority on an unresolved leaf's
// question identity: the (scope, policy_kind) pair, extended by the FIELD for
// the open-ended "other" kind, whose enumerated questions (a validation
// stage's rejection classes, rung 100 r20) are distinct per field on one
// scope while closed kinds keep the strict pair so aggregates still collapse.
// The typed validator here and the coordinator's answer normalizer both call
// it — the two had drifted into separate implementations once already.
func UnresolvedPolicyIdentity(scopeID, policyKind, field string) string {
	key := strings.TrimSpace(scopeID) + "\x00" + strings.TrimSpace(policyKind)
	if strings.TrimSpace(policyKind) == "other" {
		key += "\x00" + strings.ToLower(strings.TrimSpace(field))
	}
	return key
}

func interfaceUnresolvedDefect(values []InterfaceUnresolved) string {
	seen, seenPolicy := map[string]bool{}, map[string]bool{}
	for _, value := range values {
		policyKey := UnresolvedPolicyIdentity(value.ScopeID, value.PolicyKind, value.Field)
		switch {
		case cleanID(value.ID) == "":
			return fmt.Sprintf("unresolved entry %q has an empty or untrimmed id", value.ID)
		case cleanID(value.ScopeID) == "":
			return fmt.Sprintf("unresolved entry %q has an empty or untrimmed scope_id", value.ID)
		case !slices.Contains([]string{"missing", "malformed", "range", "occurrence", "field-delimiter", "record-delimiter", "final-terminator", "output-terminator", "error-channel", "exit-status", "extra-input", "eof", "blank-line", "trailing-data", "incomplete-record", "arithmetic-overflow", "division-rounding", "division-by-zero", "integer-domain", "final-stack-cardinality", "position-domain", "empty-pattern", "duplicate-pattern", "ordering-comparator", "resource-limits", "occurrence-order-strategy", "rate-limit-scope", "rate-limit-window", "other"}, value.PolicyKind):
			return fmt.Sprintf("unresolved entry %q has unsupported policy_kind %q", value.ID, value.PolicyKind)
		case strings.TrimSpace(value.Field) == "":
			return fmt.Sprintf("unresolved entry %q has an empty field", value.ID)
		case strings.TrimSpace(value.Constraint) == "":
			return fmt.Sprintf("unresolved entry %q has an empty constraint", value.ID)
		case seen[value.ID]:
			return fmt.Sprintf("unresolved id %q is declared twice", value.ID)
		case seenPolicy[policyKey]:
			return fmt.Sprintf("unresolved entry %q duplicates policy_kind %q for scope_id %q; each scope_id/policy_kind pair must be unique", value.ID, value.PolicyKind, value.ScopeID)
		case !slices.Contains([]InterfaceResolutionClass{ResolutionBlockingAmbiguity, ResolutionImplementationChoice, ResolutionExplicitlyUnconstrained, ResolutionPreservedFreedom, ResolutionRequiresUser}, value.Class):
			return fmt.Sprintf("unresolved entry %q has unsupported class %q", value.ID, value.Class)
		}
		seen[value.ID] = true
		seenPolicy[policyKey] = true
	}
	return ""
}

func validProgramSemantics(spec ProgramSemanticsSpecification) bool {
	seen := map[string]bool{}
	validSource := func(value string) bool { return cleanID(value) != "" }
	for _, entity := range spec.Entities {
		if cleanID(entity.ID) == "" || len(entity.ID) > 100 || len(entity.Meaning) > 2000 || strings.TrimSpace(entity.Meaning) == "" || !validSource(entity.SourceID) || seen[entity.ID] {
			return false
		}
		seen[entity.ID] = true
	}
	for _, transition := range spec.Transitions {
		if cleanID(transition.ID) == "" || len(transition.Reads) > 64 || len(transition.Writes) > 64 || !validSource(transition.SourceID) || len(transition.Precondition) > 2000 || len(transition.Postcondition) > 2000 || strings.TrimSpace(transition.Postcondition) == "" || seen[transition.ID] || hasDuplicateStrings(transition.Reads) || hasDuplicateStrings(transition.Writes) {
			return false
		}
		for _, id := range append(append([]string{}, transition.Reads...), transition.Writes...) {
			if !seen[id] {
				return false
			}
		}
		seen[transition.ID] = true
	}
	for _, effect := range spec.Effects {
		if cleanID(effect.ID) == "" || !slices.Contains([]string{"read", "write", "emit", "return", "mutate", "persist", "external-call"}, effect.Kind) || cleanID(effect.TargetID) == "" || !validSource(effect.SourceID) || seen[effect.ID] {
			return false
		}
		seen[effect.ID] = true
	}
	for _, invariant := range spec.Invariants {
		if cleanID(invariant.ID) == "" || strings.TrimSpace(invariant.Statement) == "" || !validSource(invariant.SourceID) || seen[invariant.ID] {
			return false
		}
		seen[invariant.ID] = true
	}
	for _, relation := range spec.Relations {
		if spec.SchemaVersion != 2 || cleanID(relation.ID) == "" || cleanID(relation.SubjectSourceID) == "" || seen[relation.ID] || len(relation.SourceIDs) > 16 || len(relation.RelationIDs) > 16 || hasDuplicateStrings(relation.SourceIDs) || hasDuplicateStrings(relation.RelationIDs) ||
			!slices.Contains([]string{"coupled-record", "constraint", "feasibility", "objective", "output-binding", "acceptance-oracle", "state-flow", "supported-operators"}, relation.Kind) ||
			(relation.Kind == "supported-operators" && (!sameStringSet(relation.Operators, []string{"+", "-", "*", "/"}) || len(relation.SourceIDs) != 0 || len(relation.RelationIDs) != 0)) ||
			(relation.Kind != "supported-operators" && len(relation.Operators) != 0) {
			return false
		}
		seen[relation.ID] = true
		for _, sourceID := range relation.SourceIDs {
			if !validSource(sourceID) {
				return false
			}
		}
		for _, relationID := range relation.RelationIDs {
			if cleanID(relationID) == "" {
				return false
			}
		}
	}
	for _, contract := range spec.ComplexityContracts {
		if cleanID(contract.ID) == "" || seen[contract.ID] || strings.TrimSpace(contract.Subject) == "" ||
			strings.TrimSpace(contract.Processing) == "" || contract.PassBound == 0 ||
			!validClaimProvenance(contract.Provenance) || hasDuplicateStrings(contract.SourceIDs) {
			return false
		}
		seen[contract.ID] = true
		for _, sourceID := range contract.SourceIDs {
			if !validSource(sourceID) {
				return false
			}
		}
	}
	for _, contract := range spec.ResourceContracts {
		if cleanID(contract.ID) == "" || seen[contract.ID] || strings.TrimSpace(contract.Subject) == "" ||
			strings.TrimSpace(contract.Metric) == "" || strings.TrimSpace(contract.Bound) == "" ||
			!validClaimProvenance(contract.Provenance) || hasDuplicateStrings(contract.SourceIDs) {
			return false
		}
		seen[contract.ID] = true
		for _, sourceID := range contract.SourceIDs {
			if !validSource(sourceID) {
				return false
			}
		}
	}
	return (spec.SchemaVersion == 0 && len(spec.Relations) == 0 || spec.SchemaVersion == 2 && len(spec.Relations) > 0) && len(spec.Entities)+len(spec.Transitions)+len(spec.Effects)+len(spec.Invariants)+len(spec.Relations) > 0
}

func validBoundaryPolicy(policy BoundaryPolicy) bool {
	return slices.Contains([]BoundaryPolicy{PolicyAccepted, PolicyRejected,
		PolicyNotApplicable, PolicyUnspecified}, policy)
}

func validArchitectureSpecification(spec ArchitectureSpecification) bool {
	if spec.SchemaVersion == 0 {
		return len(spec.Components) > 0
	}
	if spec.SchemaVersion != 2 {
		return false
	}
	if len(spec.Components) == 0 || len(spec.Components) > 32 || len(spec.Boundaries) > 64 || len(spec.Dependencies) > 64 {
		return false
	}
	components := map[string]bool{}
	relations := map[string]bool{}
	for _, component := range spec.Components {
		if cleanID(component.ID) == "" || component.Class != "semantic-component" ||
			(component.UnitKind != "" && !slices.Contains([]string{"atom", "molecule"}, component.UnitKind)) ||
			components[component.ID] || len(component.SemanticRelationIDs) == 0 || len(component.SemanticRelationIDs) > 32 || hasDuplicateStrings(component.SemanticRelationIDs) {
			return false
		}
		components[component.ID] = true
		for _, relationID := range component.SemanticRelationIDs {
			if cleanID(relationID) == "" || relations[relationID] {
				return false
			}
			relations[relationID] = true
		}
	}
	boundaries := map[string]bool{}
	for _, boundary := range spec.Boundaries {
		if cleanID(boundary.ID) == "" || boundary.Kind != "semantic-separation" || boundaries[boundary.ID] || len(boundary.ComponentIDs) != 2 || hasDuplicateStrings(boundary.ComponentIDs) {
			return false
		}
		boundaries[boundary.ID] = true
		for _, componentID := range boundary.ComponentIDs {
			if !components[componentID] {
				return false
			}
		}
	}
	seenDependencies := map[string]bool{}
	for _, dependency := range spec.Dependencies {
		key := dependency.FromComponentID + "\x00" + dependency.ToComponentID + "\x00" + dependency.Kind
		if !components[dependency.FromComponentID] || !components[dependency.ToComponentID] || dependency.FromComponentID == dependency.ToComponentID || dependency.Kind != "semantic" || seenDependencies[key] {
			return false
		}
		seenDependencies[key] = true
	}
	seenAttachments := map[string]bool{}
	for _, attachment := range spec.VerificationAttachments {
		if cleanID(attachment.RelationID) == "" || !components[attachment.ComponentID] || seenAttachments[attachment.RelationID] {
			return false
		}
		seenAttachments[attachment.RelationID] = true
	}
	return true
}

// ArchitectureQuotientEdges is the single authority on which cross-component
// edges an architecture partition induces, shared by the coordinator's
// derivation and this package's validator so the two can never disagree
// (rung 100 r18: the coordinator derived typed dataflow edges while the
// validator re-derived RelationIDs-only edges and refused every honest
// partition as non-derived).
//
// Three rules, all downstream of the surface-scoped cut doctrine:
//   - a same-class dependency inside one interface surface must be
//     co-located, and crossing components is returned as a cut violation;
//   - a same-class dependency ACROSS surfaces is a spec-level cut — no edge,
//     no violation (for a staged pipeline it is the module boundary);
//   - runtime dataflow is carried by a state-flow citing another typed value
//     producer's subject (an internal-value or output), which induces edges
//     from the owner's component and from the output-binding that
//     externalizes the owner's value.
//
// Edge keys are FromComponentID + "\x00" + ToComponentID.
func ArchitectureQuotientEdges(
	catalog map[string]SemanticSource,
	relations map[string]SemanticRelation,
	relationComponent map[string]string,
) (map[string]bool, error) {
	surfaceOf := func(relationID string) string {
		return catalog[relations[relationID].SubjectSourceID].SurfaceID
	}
	edges := map[string]bool{}
	for _, relation := range relations {
		if relation.Kind == "acceptance-oracle" {
			continue
		}
		for _, prerequisite := range relation.RelationIDs {
			if architectureRelationClass(relations[prerequisite].Kind) == architectureRelationClass(relation.Kind) {
				left, right := surfaceOf(prerequisite), surfaceOf(relation.ID)
				if left != "" && right != "" && left != right {
					continue
				}
				if relationComponent[prerequisite] != relationComponent[relation.ID] {
					return nil, fmt.Errorf("cuts same-class semantic relations %q and %q", prerequisite, relation.ID)
				}
			}
			from, to := relationComponent[prerequisite], relationComponent[relation.ID]
			if from != to {
				edges[from+"\x00"+to] = true
			}
		}
	}
	subjectOwner := map[string]string{}
	for _, relation := range relations {
		if (relation.Kind == "state-flow" || relation.Kind == "output-binding") && relation.SubjectSourceID != "" {
			subjectOwner[relation.SubjectSourceID] = relation.ID
		}
	}
	outputBindingOf := map[string]string{}
	for _, relation := range relations {
		if relation.Kind != "output-binding" {
			continue
		}
		for _, prerequisite := range relation.RelationIDs {
			if relations[prerequisite].Kind == "state-flow" {
				outputBindingOf[prerequisite] = relation.ID
			}
		}
	}
	for _, relation := range relations {
		if relation.Kind != "state-flow" {
			continue
		}
		to := relationComponent[relation.ID]
		if to == "" {
			continue
		}
		for _, sourceID := range relation.SourceIDs {
			ownerID, owned := subjectOwner[sourceID]
			if !owned || ownerID == relation.ID {
				continue
			}
			if from := relationComponent[ownerID]; from != "" && from != to {
				edges[from+"\x00"+to] = true
			}
			if bindingID, bound := outputBindingOf[ownerID]; bound {
				if from := relationComponent[bindingID]; from != "" && from != to {
					edges[from+"\x00"+to] = true
				}
			}
		}
	}
	return edges, nil
}

func architectureRelationClass(kind string) string {
	if slices.Contains([]string{"constraint", "feasibility", "objective", "state-flow", "supported-operators"}, kind) {
		return "domain"
	}
	if slices.Contains([]string{"coupled-record", "output-binding"}, kind) {
		return "interaction"
	}
	if kind == "acceptance-oracle" {
		return "verification"
	}
	return "unknown"
}

func mapsEqualStringBool(left, right map[string]bool) bool {
	if len(left) != len(right) {
		return false
	}
	for key := range left {
		if !right[key] {
			return false
		}
	}
	return true
}

func architectureDependencyCycle(dependencies []ArchitectureDependency) bool {
	adjacency := map[string][]string{}
	for _, dependency := range dependencies {
		adjacency[dependency.FromComponentID] = append(adjacency[dependency.FromComponentID], dependency.ToComponentID)
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return true
		}
		if visited[id] {
			return false
		}
		visiting[id] = true
		for _, next := range adjacency[id] {
			if visit(next) {
				return true
			}
		}
		visiting[id], visited[id] = false, true
		return false
	}
	for id := range adjacency {
		if visit(id) {
			return true
		}
	}
	return false
}

func validBehaviorSpecification(specification BehaviorSpecification) bool {
	if specification.SchemaVersion == 2 {
		if len(specification.Units) == 0 || len(specification.Units) > 64 || len(specification.Dependencies) > 128 {
			return false
		}
		units, relations := map[string]bool{}, map[string]bool{}
		for _, unit := range specification.Units {
			wantClass := "atom"
			if unit.UnitKind == "" && len(unit.SemanticRelationIDs) > 1 {
				wantClass = "molecule"
			} else if unit.UnitKind != "" {
				wantClass = unit.UnitKind
			}
			if cleanID(unit.ID) == "" || cleanID(unit.ComponentID) == "" || unit.Class != wantClass ||
				(unit.UnitKind != "" && !slices.Contains([]string{"atom", "molecule"}, unit.UnitKind)) ||
				units[unit.ID] || len(unit.SemanticRelationIDs) == 0 || hasDuplicateStrings(unit.SemanticRelationIDs) {
				return false
			}
			units[unit.ID] = true
			for _, relationID := range unit.SemanticRelationIDs {
				if cleanID(relationID) == "" || relations[relationID] {
					return false
				}
				relations[relationID] = true
			}
		}
		seen := map[string]bool{}
		for _, dependency := range specification.Dependencies {
			key := dependency.FromUnitID + "\x00" + dependency.ToUnitID
			if !units[dependency.FromUnitID] || !units[dependency.ToUnitID] || dependency.FromUnitID == dependency.ToUnitID || seen[key] {
				return false
			}
			seen[key] = true
		}
		if behaviorDependencyCycle(specification.Dependencies) {
			return false
		}
		attachments := map[string]bool{}
		for _, attachment := range specification.VerificationAttachments {
			if cleanID(attachment.RelationID) == "" || !units[attachment.UnitID] || attachments[attachment.RelationID] {
				return false
			}
			attachments[attachment.RelationID] = true
		}
		return true
	}
	if specification.SchemaVersion != 0 {
		return false
	}
	return slices.Contains([]ActionKind{ActionInput, ActionCompute, ActionOutput,
		ActionFailure, ActionState, ActionInterface}, specification.ActionKind) &&
		!hasDuplicateStrings(specification.BoundaryNodeIDs) &&
		!hasDuplicateStrings(specification.ContractObligationIDs) &&
		len(specification.ContractObligationIDs) > 0
}

func behaviorDependencyCycle(dependencies []BehaviorDependency) bool {
	adjacent := map[string][]string{}
	for _, dependency := range dependencies {
		adjacent[dependency.FromUnitID] = append(adjacent[dependency.FromUnitID], dependency.ToUnitID)
	}
	visiting, visited := map[string]bool{}, map[string]bool{}
	var visit func(string) bool
	visit = func(id string) bool {
		if visiting[id] {
			return true
		}
		if visited[id] {
			return false
		}
		visiting[id] = true
		for _, next := range adjacent[id] {
			if visit(next) {
				return true
			}
		}
		delete(visiting, id)
		visited[id] = true
		return false
	}
	for id := range adjacent {
		if visit(id) {
			return true
		}
	}
	return false
}

func mapKeys(values map[string]bool) []string {
	result := make([]string, 0, len(values))
	for value := range values {
		result = append(result, value)
	}
	return result
}

func allIDsKnown(values []string, allowed map[string]bool) bool {
	if len(values) == 0 {
		return false
	}
	for _, value := range values {
		if !allowed[value] {
			return false
		}
	}
	return true
}

func hasEdgeFromObligationToNode(nodes []Node, edges []Edge, nodeID string, kind EdgeKind) bool {
	for _, edge := range edges {
		if edge.To != nodeID || edge.Kind != kind {
			continue
		}
		for _, node := range nodes {
			if node.ID == edge.From && node.Kind != NodeVerification {
				return true
			}
		}
	}
	return false
}

func validExactOracleBindings(spec VerificationSpecification, nodes []Node) bool {
	if len(spec.OracleBindings) != len(spec.SemanticRelationIDs) {
		return false
	}
	relations, units, sources := map[string]SemanticRelation{}, map[string]string{}, map[string]SemanticSource{}
	for _, node := range nodes {
		if node.State != NodeAccepted {
			continue
		}
		if node.Semantics != nil {
			for _, relation := range node.Semantics.Relations {
				relations[relation.ID] = relation
			}
		}
		if node.Behavior != nil {
			for _, attachment := range node.Behavior.VerificationAttachments {
				units[attachment.RelationID] = attachment.UnitID
			}
		}
		if node.Interface != nil {
			for id, source := range InterfaceSemanticCatalog(node.ID, *node.Interface) {
				sources[id] = source
			}
		}
	}
	seen := map[string]bool{}
	for _, binding := range spec.OracleBindings {
		relation, ok := relations[binding.RelationID]
		if !ok || relation.Kind != "acceptance-oracle" || seen[binding.RelationID] || relation.SubjectSourceID != binding.AcceptanceSourceID || units[binding.RelationID] != binding.ProducerUnitID {
			return false
		}
		source, ok := sources[binding.AcceptanceSourceID]
		if !ok || source.Role != "acceptance" || !sameStringSet(binding.OutputSourceIDs, source.RelatedIDs) {
			return false
		}
		seen[binding.RelationID] = true
	}
	return len(seen) == len(spec.SemanticRelationIDs)
}

func verificationAssertionsCoverageDefect(assertions []VerificationAssertion, relations map[string]SemanticRelation) string {
	seen := map[string]bool{}
	wantKind := map[string]string{"coupled-record": "record-coupling", "constraint": "semantic-constraint", "feasibility": "semantic-feasibility", "objective": "semantic-optimality", "output-binding": "output-equality", "state-flow": "state-transform", "supported-operators": "operator-set"}
	for _, assertion := range assertions {
		relation, ok := relations[assertion.SubjectRelationID]
		operands := append([]string{relation.SubjectSourceID}, relation.SourceIDs...)
		switch {
		case cleanID(assertion.ID) == "":
			return "typed assertion has an invalid ID"
		case !ok:
			return fmt.Sprintf("assertion %q names unknown relation %q", assertion.ID, assertion.SubjectRelationID)
		case assertion.Kind != wantKind[relation.Kind]:
			return fmt.Sprintf("assertion %q kind=%q, want %q for relation kind %q", assertion.ID, assertion.Kind, wantKind[relation.Kind], relation.Kind)
		case seen[assertion.SubjectRelationID]:
			return fmt.Sprintf("relation %q has duplicate typed assertions", assertion.SubjectRelationID)
		case !sameStringSet(assertion.OperandSourceIDs, operands):
			return fmt.Sprintf("assertion %q operands=%v, want %v", assertion.ID, assertion.OperandSourceIDs, operands)
		case !sameStringSet(assertion.DependencyRelationIDs, relation.RelationIDs):
			return fmt.Sprintf("assertion %q dependencies=%v, want %v", assertion.ID, assertion.DependencyRelationIDs, relation.RelationIDs)
		}
		seen[assertion.SubjectRelationID] = true
	}
	want := map[string]bool{}
	for id, relation := range relations {
		if relation.Kind != "acceptance-oracle" {
			want[id] = true
		}
	}
	if !mapsEqualStringBool(seen, want) {
		return fmt.Sprintf("asserted relation set=%v, want %v", mapKeys(seen), mapKeys(want))
	}
	return ""
}

func verificationPropertyScopeDefect(spec VerificationSpecification, completed bool, runtimeRelations map[string]bool, units map[string]bool, authoritySources, unresolvedSources map[string]bool, relationRecords map[string]SemanticRelation) string {
	switch {
	case !sameStringSet(spec.SemanticRelationIDs, mapKeys(runtimeRelations)):
		return fmt.Sprintf("semantic relation scope=%v, want %v", spec.SemanticRelationIDs, mapKeys(runtimeRelations))
	case !sameStringSet(spec.BehaviorUnitIDs, mapKeys(units)):
		return fmt.Sprintf("behavior unit scope=%v, want %v", spec.BehaviorUnitIDs, mapKeys(units))
	case !spec.Positive || !spec.Negative:
		return "property evidence must request both positive and negative checks"
	case !sameStringSet(spec.SourceIDs, mapKeys(authoritySources)):
		return fmt.Sprintf("authority source scope=%v, want %v", spec.SourceIDs, mapKeys(authoritySources))
	case !sameStringSet(spec.UnresolvedExclusionIDs, mapKeys(unresolvedSources)):
		return fmt.Sprintf("unresolved exclusion scope=%v, want %v", spec.UnresolvedExclusionIDs, mapKeys(unresolvedSources))
	case len(spec.OracleBindings) != 0:
		return "property candidate contains acceptance-oracle bindings"
	case len(spec.Assertions) == 0:
		return "property candidate has no typed semantic assertions"
	case verificationAssertionsCoverageDefect(spec.Assertions, relationRecords) != "":
		return "typed semantic assertions do not cover the exact live runtime relation set: " + verificationAssertionsCoverageDefect(spec.Assertions, relationRecords)
	case completed && spec.OracleClass != OracleIndependentReview:
		return "completed property evidence is not independently reviewed"
	default:
		return ""
	}
}

func validVerificationSpecification(specification VerificationSpecification) bool {
	if specification.SchemaVersion == 5 {
		typed := slices.ContainsFunc(specification.ChoiceAssertions, func(assertion VerificationChoiceAssertion) bool {
			return assertion.Provenance != ""
		})
		if specification.OracleClass != OracleImplementationCandidate || specification.Strategy != "implementation-choice-review-candidate" ||
			cleanID(specification.EvidenceID) == "" || !specification.Positive || specification.Negative || len(specification.ChoiceAssertions) == 0 ||
			len(specification.UnresolvedExclusionIDs)+len(specification.OracleBindings)+len(specification.Assertions) != 0 ||
			(typed && (len(specification.BehaviorUnitIDs) == 0 || len(specification.SemanticRelationIDs) == 0 || len(specification.SourceIDs) == 0)) ||
			(!typed && len(specification.BehaviorUnitIDs)+len(specification.SemanticRelationIDs)+len(specification.SourceIDs) != 0) ||
			hasDuplicateStrings(specification.BehaviorUnitIDs) || hasDuplicateStrings(specification.SemanticRelationIDs) || hasDuplicateStrings(specification.SourceIDs) {
			return false
		}
		seen, seenID := map[string]bool{}, map[string]bool{}
		for _, assertion := range specification.ChoiceAssertions {
			if cleanID(assertion.ID) == "" || cleanID(assertion.UnresolvedID) == "" || cleanID(assertion.PolicyKind) == "" || cleanID(assertion.ScopeID) == "" ||
				strings.TrimSpace(assertion.Decision) == "" || strings.TrimSpace(assertion.Constraint) == "" ||
				(assertion.Provenance != "" && assertion.Provenance != ClaimImplementationChoice) ||
				seen[assertion.UnresolvedID] || seenID[assertion.ID] ||
				(typed && (len(assertion.BehaviorUnitIDs) == 0 || len(assertion.SemanticRelationIDs) == 0 || len(assertion.SourceIDs) == 0 ||
					cleanID(assertion.TestObligationID) == "" || strings.TrimSpace(assertion.TestMethod) == "")) ||
				hasDuplicateStrings(assertion.BehaviorUnitIDs) || hasDuplicateStrings(assertion.SemanticRelationIDs) || hasDuplicateStrings(assertion.SourceIDs) {
				return false
			}
			if assertion.NumericContract != nil && ValidateNumericContract(*assertion.NumericContract) != nil {
				return false
			}
			if assertion.NumericContractID != "" && cleanID(assertion.NumericContractID) == "" {
				return false
			}
			seen[assertion.UnresolvedID] = true
			seenID[assertion.ID] = true
		}
		return true
	}
	base := slices.Contains([]OracleClass{OracleAcceptance, OracleRepositoryTest,
		OracleCoordinatorRule, OracleIndependentReview,
		OracleImplementationCandidate}, specification.OracleClass) &&
		cleanID(specification.EvidenceID) != "" && (specification.Positive || specification.Negative)
	if !base {
		return false
	}
	if specification.SchemaVersion == 0 {
		return specification.Strategy == "" && len(specification.BehaviorUnitIDs)+len(specification.SemanticRelationIDs)+len(specification.SourceIDs) == 0
	}
	if specification.SchemaVersion == 2 {
		return slices.Contains([]string{"exact-acceptance", "property-feasibility-optimality"}, specification.Strategy) && len(specification.BehaviorUnitIDs) > 0 && len(specification.SemanticRelationIDs) > 0 && len(specification.SourceIDs) > 0 && !hasDuplicateStrings(specification.BehaviorUnitIDs) && !hasDuplicateStrings(specification.SemanticRelationIDs) && !hasDuplicateStrings(specification.SourceIDs)
	}
	return slices.Contains([]uint32{3, 4, 6}, specification.SchemaVersion) &&
		(specification.SchemaVersion != 3 && specification.SchemaVersion != 6 || specification.OracleClass == OracleImplementationCandidate) &&
		(specification.SchemaVersion != 6 || specification.Strategy == "property-feasibility-optimality") &&
		slices.Contains([]string{"exact-acceptance", "property-feasibility-optimality"}, specification.Strategy) &&
		len(specification.BehaviorUnitIDs) > 0 && len(specification.SemanticRelationIDs) > 0 && len(specification.SourceIDs) > 0 &&
		!hasDuplicateStrings(specification.BehaviorUnitIDs) && !hasDuplicateStrings(specification.SemanticRelationIDs) && !hasDuplicateStrings(specification.SourceIDs) && !hasDuplicateStrings(specification.UnresolvedExclusionIDs)
}

// verificationRequirementAssertionsBlockingDefect is the subset of
// verificationRequirementAssertionsDefect that refuses a candidate (PIPE-149d).
//
// WHAT MOVED AND WHY. Under-coverage -- the plan asserts nothing about an
// obligation the node still owes -- used to refuse. It no longer does. It is
// incompleteness, and incompleteness is what the independent hostile review
// that runs immediately after this phase exists to find; the acceptance
// oracle and the coding stage's own gates are downstream of it as well. A
// refusal here buys another whole verification plan from the provider and, on
// the retained evidence, buys the same shortfall again: rung 151's 2026-08-22
// pass 1 spent three verification attempts and an escalation from low to high
// effort producing plans that each covered a different proper subset, and
// Repairman61 on 2026-08-21 produced 13, then 21, then another complete-looking
// set that each covered exactly two of the owed obligations. Asking a model
// four times for total coverage it has not once produced is not enforcement,
// it is a stall.
//
// WHAT DID NOT MOVE. Over-coverage still refuses: an assertion bound to an
// obligation the node does not own is a plan claiming authority it was not
// given, which is a different fact from a plan that claims too little.
// Unknown obligation and artifact IDs, duplicate IDs, unsupported kinds, and
// empty statements or test methods all still refuse, because none of them is
// incompleteness -- they are claims about things that do not exist.
//
// The full diagnostic, shortfall included, stays available through
// verificationRequirementAssertionsDefect so the shortfall can be recorded
// rather than merely tolerated. A gate that stops refusing must not also stop
// reporting.
func verificationRequirementAssertionsBlockingDefect(assertions []VerificationContractAssertion, inputObligations []string, obligations, artifacts map[string]bool, required bool) string {
	defect := verificationRequirementAssertionsDefect(assertions, inputObligations, obligations, artifacts, required)
	if defect == "" {
		return ""
	}
	// The coverage diagnostic is the only one whose blocking half is a proper
	// subset of itself, so it is the only one that needs re-deciding. Its
	// exact shape is fixed by this file and asserted by
	// TestPIPE146av_ExtraObligationCoverageIsNamed.
	if !strings.HasPrefix(defect, "obligation coverage must equal") {
		return defect
	}
	if strings.Contains(defect, "extra=[]") {
		return ""
	}
	return defect
}

// VerificationCoverageShortfall reports the obligations a verification plan
// owes and does not assert, so a caller that no longer refuses under-coverage
// can still record it. An empty result means the plan covers everything it
// owes.
func VerificationCoverageShortfall(assertions []VerificationContractAssertion, inputObligations []string) []string {
	covered := map[string]bool{}
	for _, assertion := range assertions {
		for _, obligationID := range assertion.ObligationIDs {
			covered[obligationID] = true
		}
	}
	missing := []string{}
	for _, obligationID := range inputObligations {
		if !covered[obligationID] {
			missing = append(missing, obligationID)
		}
	}
	slices.Sort(missing)
	return slices.Compact(missing)
}

func verificationRequirementAssertionsDefect(assertions []VerificationContractAssertion, inputObligations []string, obligations, artifacts map[string]bool, required bool) string {
	if required && len(assertions) == 0 {
		return "schema version 6 requires at least one requirement assertion"
	}
	covered, ids := map[string]bool{}, map[string]bool{}
	validKinds := map[string]bool{
		"package-boundary": true, "dependency": true, "persistence": true,
		"migration": true, "query-safety": true, "schema-constraint": true,
		"runtime-configuration": true, "integration": true, "other": true,
	}
	for _, assertion := range assertions {
		switch {
		case cleanID(assertion.ID) == "":
			return fmt.Sprintf("assertion %q has an empty or untrimmed id", assertion.ID)
		case ids[assertion.ID]:
			return fmt.Sprintf("assertion id %q is duplicated", assertion.ID)
		case !validKinds[assertion.Kind]:
			return fmt.Sprintf("assertion %q has unsupported kind %q", assertion.ID, assertion.Kind)
		case strings.TrimSpace(assertion.Statement) == "":
			return fmt.Sprintf("assertion %q has an empty statement", assertion.ID)
		case strings.TrimSpace(assertion.TestMethod) == "":
			return fmt.Sprintf("assertion %q has an empty test_method", assertion.ID)
		case len(assertion.ObligationIDs) == 0:
			return fmt.Sprintf("assertion %q has no obligation_ids", assertion.ID)
		case len(assertion.ArtifactIDs) == 0:
			return fmt.Sprintf("assertion %q has no artifact_ids", assertion.ID)
		case hasDuplicateStrings(assertion.ObligationIDs):
			return fmt.Sprintf("assertion %q repeats an obligation_id", assertion.ID)
		case hasDuplicateStrings(assertion.ArtifactIDs):
			return fmt.Sprintf("assertion %q repeats an artifact_id", assertion.ID)
		case !allIDsKnown(assertion.ObligationIDs, obligations):
			return fmt.Sprintf("assertion %q names an unknown obligation_id", assertion.ID)
		case !allIDsKnown(assertion.ArtifactIDs, artifacts):
			return fmt.Sprintf("assertion %q names an unknown artifact_id", assertion.ID)
		}
		ids[assertion.ID] = true
		for _, obligationID := range assertion.ObligationIDs {
			covered[obligationID] = true
		}
	}
	if !required && len(assertions) == 0 {
		return ""
	}
	want := map[string]bool{}
	for _, obligationID := range inputObligations {
		want[obligationID] = true
	}
	missing, extra := []string{}, []string{}
	for id := range want {
		if !covered[id] {
			missing = append(missing, id)
		}
	}
	for id := range covered {
		if !want[id] {
			extra = append(extra, id)
		}
	}
	slices.Sort(missing)
	slices.Sort(extra)
	if len(missing) != 0 || len(extra) != 0 {
		return fmt.Sprintf("obligation coverage must equal the node input obligations; missing=%v extra=%v", missing, extra)
	}
	return ""
}

func validCoordinatorDerivation(derivation CoordinatorDerivation, verification VerificationSpecification) bool {
	if cleanID(derivation.SourceNodeID) == "" || cleanID(derivation.RuleVersion) == "" ||
		cleanID(derivation.EvidenceID) == "" || derivation.EvidenceID != verification.EvidenceID ||
		len(derivation.EvidenceSHA) != 64 || strings.Trim(derivation.EvidenceSHA, "0123456789abcdef") != "" {
		return false
	}
	wantRule := map[OracleClass]string{
		OracleAcceptance:        "promote-exact-acceptance",
		OracleRepositoryTest:    "promote-repository-test",
		OracleCoordinatorRule:   "promote-coordinator-rule",
		OracleIndependentReview: "promote-independent-review",
	}[verification.OracleClass]
	return wantRule != "" && derivation.RuleID == wantRule &&
		trustedPromotionRules[derivation.RuleID][derivation.RuleVersion] == verification.OracleClass
}

func cleanID(value string) string {
	if strings.TrimSpace(value) != value {
		return ""
	}
	return value
}

// requiredRelationshipAdvice names the relation kinds that would actually
// satisfy a source, in the vocabulary the model writes.
//
// THE INTERNAL TOKEN IS NOT THE SCHEMA. requiredKind is this validator's own
// bookkeeping: "output" means "a relation whose kind is output-binding or
// state-flow", and "subject" means "any relation naming this source as its
// subject". Neither is a value the model may put in a relation's kind field.
//
// Reporting the token verbatim produced "needs a output relationship", and a
// model that writes kind "output" is refused again for the same reason. Rung
// 151 closed seven of twenty missing sources -- the coupled-record and
// acceptance-oracle ones, whose tokens happen to BE real kinds -- and then sat
// at thirteen for six consecutive attempts, every one of them an output source.
//
// This was introduced by the fix that made the diagnostic report every missing
// source at once. That change was right and this was the cost of it: naming
// more things wrongly is worse than naming one thing wrongly.
func requiredRelationshipAdvice(requiredKind string) string {
	switch requiredKind {
	case "output":
		return `a relationship whose kind is "output-binding" or "state-flow" ` +
			`and whose subject_source_id is this source`
	case "subject":
		return "a relationship whose subject_source_id is this source"
	default:
		return fmt.Sprintf("a relationship whose kind is %q and whose "+
			"subject_source_id is this source", requiredKind)
	}
}

// interfaceSpecificationDefect locates every failure validInterfaceSpecification
// has already reported, and renders them as one deterministic diagnostic.
//
// THE BOOL STAYS THE AUTHORITY. This does not decide validity and must never
// be consulted to admit anything -- it runs only after the real check has
// refused, and explains where.
//
// It exists because "planning node %q has invalid interface typing" is one
// message for roughly forty conditions. Rung 151's interface repair hit it and
// there was no way to tell an unparseable evidence span from a malformed
// grammar segment without reading the validator line by line -- and, because
// the original version of this function returned only the FIRST defect it
// found, a candidate violating three invariants at once cost three repair
// turns instead of one (PIPE-146b; and PIPE-146's whole-interface retry churn
// is the cost of that, one round trip per gate). The full per-defect list
// lives in interfaceSpecificationDefects (interface_spec_diagnostics.go);
// this wraps it for callers that want the one-string historical shape.
func interfaceSpecificationDefect(specification InterfaceSpecification) string {
	return interfaceSpecificationDefectBatch(specification)
}

func interfaceSurfaceShapeDefect(surface InterfaceSurface) string {
	if len(surface.Inputs)+len(surface.Outputs)+len(surface.Statuses) == 0 {
		return fmt.Sprintf("surface %q declares no externally observable inputs, outputs, or statuses; remove the empty/internal surface instead of inventing interface members", surface.ID)
	}
	seen := map[string]bool{}
	for _, input := range surface.Inputs {
		if cleanID(input.ID) == "" {
			return fmt.Sprintf("surface %q has an input with an empty or untrimmed id", surface.ID)
		}
		if seen[input.ID] {
			return fmt.Sprintf("surface %q declares member id %q more than once", surface.ID, input.ID)
		}
		seen[input.ID] = true
		// One message for eight conditions was unactionable: rung 160's
		// interface phase was rejected identically three times on this line
		// because nothing named WHICH field was invalid or what value it
		// held, and the breaker abandoned the cascade (PIPE-151cl). Each
		// field now fails by name with its value and the accepted set, the
		// same shape the output checks below already have.
		switch {
		case cleanID(input.Name) == "":
			return fmt.Sprintf("input %q on surface %q has an empty or untrimmed name", input.ID, surface.ID)
		case input.Position < -1:
			return fmt.Sprintf("input %q on surface %q has invalid position %d; use -1 for unpositioned or a zero-based position", input.ID, surface.ID, input.Position)
		case !slices.Contains([]InputTransport{TransportArgv, TransportStdin, TransportAPIField, TransportParameter, TransportEvent, TransportEnvironment, TransportFile, TransportHTTP, TransportSocket, TransportUI, TransportOther}, input.Transport):
			return fmt.Sprintf("input %q on surface %q has unsupported transport %q; use one of argv, stdin, api-field, parameter, event, environment, file, http, socket, ui-control, or other", input.ID, surface.ID, input.Transport)
		case !slices.Contains([]InputCardinality{CardinalityRequiredOne, CardinalityOptionalOne, CardinalityRepeated, CardinalityVariadic}, input.Cardinality):
			return fmt.Sprintf("input %q on surface %q has unsupported cardinality %q; use one of required-one, optional-one, repeated, or variadic", input.ID, surface.ID, input.Cardinality)
		case !slices.Contains([]InputDomain{DomainOpaqueString, DomainInteger, DomainBoolean, DomainEnum, DomainPath, DomainJSON, DomainUUID, DomainDate, DomainDecimal, DomainBytes, DomainXML, DomainStream, DomainOther}, input.Domain):
			return fmt.Sprintf("input %q on surface %q has unsupported domain %q; use one of opaque-string, integer, boolean, enum, path, json, uuid, date, decimal, bytes, xml, stream, or other", input.ID, surface.ID, input.Domain)
		case !validBoundaryPolicy(input.MissingPolicy):
			return fmt.Sprintf("input %q on surface %q has unsupported missing_policy %q; use one of accepted, rejected, not-applicable, or unspecified", input.ID, surface.ID, input.MissingPolicy)
		case !validBoundaryPolicy(input.MalformedPolicy):
			return fmt.Sprintf("input %q on surface %q has unsupported malformed_policy %q; use one of accepted, rejected, not-applicable, or unspecified", input.ID, surface.ID, input.MalformedPolicy)
		case len(input.EvidenceIDs) == 0:
			return fmt.Sprintf("input %q on surface %q cites no evidence ids; every input must quote at least one requirement evidence span", input.ID, surface.ID)
		case hasDuplicateStrings(input.EvidenceIDs):
			return fmt.Sprintf("input %q on surface %q repeats an evidence id", input.ID, surface.ID)
		}
	}
	for _, output := range surface.Outputs {
		switch {
		case cleanID(output.ID) == "":
			return fmt.Sprintf("surface %q has an output with an empty or untrimmed id", surface.ID)
		case seen[output.ID]:
			return fmt.Sprintf("surface %q has an empty, untrimmed, or duplicate output id %q", surface.ID, output.ID)
		case cleanID(output.Channel) == "":
			return fmt.Sprintf("output %q on surface %q has an empty or untrimmed channel", output.ID, surface.ID)
		case cleanID(output.Framing) == "":
			return fmt.Sprintf("output %q on surface %q has empty or untrimmed framing", output.ID, surface.ID)
		case cleanID(output.Condition) == "":
			return fmt.Sprintf("output %q on surface %q has an empty or untrimmed condition", output.ID, surface.ID)
		case !slices.Contains([]InputDomain{DomainOpaqueString, DomainInteger, DomainBoolean, DomainEnum, DomainPath, DomainJSON, DomainUUID, DomainDate, DomainDecimal, DomainBytes, DomainXML, DomainStream, DomainOther}, output.Domain):
			return fmt.Sprintf("output %q on surface %q has unsupported domain %q; use one of opaque-string, integer, boolean, enum, path, json, uuid, date, decimal, bytes, xml, stream, or other", output.ID, surface.ID, output.Domain)
		case !slices.Contains([]InputCardinality{CardinalityRequiredOne, CardinalityOptionalOne, CardinalityRepeated, CardinalityVariadic}, output.Cardinality):
			return fmt.Sprintf("output %q on surface %q has unsupported cardinality %q; use one of required-one, optional-one, repeated, or variadic", output.ID, surface.ID, output.Cardinality)
		case !validBoundaryPolicy(output.AdditionalOutputPolicy):
			return fmt.Sprintf("output %q on surface %q has unsupported additional_output_policy %q; use one of accepted, rejected, not-applicable, or unspecified", output.ID, surface.ID, output.AdditionalOutputPolicy)
		case !slices.Contains([]string{"unspecified", "newline", "no-newline", "other-explicit"}, output.TerminatorPolicy):
			return fmt.Sprintf("output %q on surface %q has unsupported terminator_policy %q; use one of unspecified, newline, no-newline, or other-explicit", output.ID, surface.ID, output.TerminatorPolicy)
		case len(output.EvidenceIDs) == 0:
			return fmt.Sprintf("output %q on surface %q has no evidence", output.ID, surface.ID)
		case hasDuplicateStrings(output.EvidenceIDs):
			return fmt.Sprintf("output %q on surface %q repeats an evidence id", output.ID, surface.ID)
		}
		seen[output.ID] = true
	}
	for _, status := range surface.Statuses {
		if cleanID(status.ID) == "" || seen[status.ID] || cleanID(status.Condition) == "" || cleanID(status.Policy) == "" || len(status.EvidenceIDs) == 0 || hasDuplicateStrings(status.EvidenceIDs) {
			return fmt.Sprintf("status %q on surface %q has invalid or duplicate identity, condition, policy, or evidence fields", status.ID, surface.ID)
		}
		seen[status.ID] = true
	}
	return fmt.Sprintf("surface %q has invalid interface member typing", surface.ID)
}

func interfaceGrammarDefect(surface InterfaceSurface, grammar InterfaceGrammar) string {
	if cleanID(grammar.ID) == "" || grammar.Transport != TransportStdin || grammar.Framing != "ordered-records" || !slices.Contains([]string{"", "lf", "crlf", "either", "unspecified"}, grammar.LineEndingPolicy) || !slices.Contains([]string{"required", "optional", "forbidden", "unspecified"}, grammar.FinalTerminatorPolicy) || len(grammar.Segments) == 0 || len(grammar.EvidenceIDs) == 0 {
		return fmt.Sprintf("grammar %q on surface %q has invalid identity, stdin transport, ordered-records framing, line policy, terminator policy, segments, or evidence", grammar.ID, surface.ID)
	}
	stdinIDs := map[string]InterfaceInput{}
	for _, input := range surface.Inputs {
		if input.Transport == TransportStdin {
			stdinIDs[input.ID] = input
		}
	}
	seenOrder, seenSegment, covered := map[int32]bool{}, map[string]bool{}, map[string]bool{}
	for _, segment := range grammar.Segments {
		if cleanID(segment.ID) == "" || seenSegment[segment.ID] || segment.Order != int32(len(seenSegment)) || seenOrder[segment.Order] || len(segment.InputIDs) == 0 || !slices.Contains([]string{"", "fields-once", "single-record-repeated-field"}, segment.Packing) || !slices.Contains([]string{"exactly-one", "zero-or-one", "zero-or-more", "one-or-more", "counted-by-input", "unspecified"}, segment.OccurrencePolicy) || !slices.Contains([]string{"line", "newline", "crlf", "eof", "unspecified"}, segment.RecordDelimiter) || !slices.Contains([]string{"", "fixed", "before-literal-input", "eof", "unspecified"}, segment.Termination) || len(segment.EvidenceIDs) == 0 {
			return fmt.Sprintf("segment %q in grammar %q has invalid identity, order, inputs, packing, occurrence, delimiter, termination, or evidence", segment.ID, grammar.ID)
		}
		seenOrder[segment.Order], seenSegment[segment.ID] = true, true
		repeatedField := segment.Packing == "single-record-repeated-field"
		if segment.OccurrencePolicy == "counted-by-input" {
			count, ok := stdinIDs[segment.CountInputID]
			precedes := slices.ContainsFunc(grammar.Segments, func(prior InterfaceGrammarSegment) bool {
				return prior.Order < segment.Order && slices.Contains(prior.InputIDs, segment.CountInputID)
			})
			if !ok || count.Domain != "integer" || !precedes || !slices.Contains([]InputCardinality{CardinalityRepeated, CardinalityVariadic}, segment.Cardinality) {
				return fmt.Sprintf("counted segment %q in grammar %q has no preceding integer count binding", segment.ID, grammar.ID)
			}
		} else if segment.CountInputID != "" {
			return fmt.Sprintf("segment %q in grammar %q has a count input without counted occurrence", segment.ID, grammar.ID)
		}
		for _, inputID := range segment.InputIDs {
			input, ok := stdinIDs[inputID]
			if !ok {
				return fmt.Sprintf("segment %q in grammar %q names non-stdin or unknown input %q", segment.ID, grammar.ID, inputID)
			}
			if covered[inputID] {
				return fmt.Sprintf("stdin input %q is bound more than once in grammar %q", inputID, grammar.ID)
			}
			covered[inputID] = true
			if repeatedField && !slices.Contains([]InputCardinality{CardinalityRepeated, CardinalityVariadic}, input.Cardinality) {
				return fmt.Sprintf("repeated-field segment %q binds non-repeated input %q", segment.ID, inputID)
			}
			if !repeatedField && input.Cardinality != segment.Cardinality {
				return fmt.Sprintf("segment %q cardinality %q does not match input %q cardinality %q", segment.ID, segment.Cardinality, inputID, input.Cardinality)
			}
		}
		if len(segment.InputIDs) > 1 && !slices.Contains([]string{"space", "whitespace", "tab", "comma", "colon", "equals", "unspecified"}, segment.FieldDelimiter) {
			return fmt.Sprintf("multi-field segment %q in grammar %q has invalid field delimiter %q", segment.ID, grammar.ID, segment.FieldDelimiter)
		}
		if len(segment.InputIDs) == 1 && !repeatedField && segment.FieldDelimiter != "none" {
			return fmt.Sprintf("single-field segment %q in grammar %q must use field delimiter none", segment.ID, grammar.ID)
		}
	}
	if len(covered) != len(stdinIDs) {
		return fmt.Sprintf("grammar %q binds %d of %d stdin inputs", grammar.ID, len(covered), len(stdinIDs))
	}
	return ""
}

func interfaceAcceptanceBindingDefect(surfaces []InterfaceSurface, vector InterfaceAcceptanceVector) string {
	var surface *InterfaceSurface
	for index := range surfaces {
		if surfaces[index].ID == vector.SurfaceID {
			surface = &surfaces[index]
			break
		}
	}
	if surface == nil {
		return fmt.Sprintf("acceptance vector %q names unknown surface %q", vector.ID, vector.SurfaceID)
	}
	if len(vector.InputBindings) == 0 && vector.RawInput == nil && !(surface.Kind == "cli" && len(surface.Inputs) == 0) {
		return fmt.Sprintf("acceptance vector %q binds no input, and surface %q is not an implicit zero-input CLI",
			vector.ID, surface.ID)
	}
	inputs, outputs := map[string]bool{}, map[string]bool{}
	for _, input := range surface.Inputs {
		inputs[input.ID] = true
	}
	for _, output := range surface.Outputs {
		outputs[output.ID] = true
	}
	seenInputs, seenOutputs := map[string]bool{}, map[string]bool{}
	for _, binding := range vector.InputBindings {
		switch {
		case !inputs[binding.InputID]:
			return fmt.Sprintf("acceptance vector %q input binding names unknown input %q on surface %q",
				vector.ID, binding.InputID, surface.ID)
		case seenInputs[binding.InputID]:
			return fmt.Sprintf("acceptance vector %q binds input %q more than once", vector.ID, binding.InputID)
		case !validAcceptanceInputBinding(binding):
			return fmt.Sprintf("acceptance vector %q input binding %q has an empty value", vector.ID, binding.InputID)
		}
		seenInputs[binding.InputID] = true
	}
	for _, binding := range vector.OutputBindings {
		switch {
		case !outputs[binding.OutputID]:
			return fmt.Sprintf("acceptance vector %q output binding names unknown output %q on surface %q",
				vector.ID, binding.OutputID, surface.ID)
		case seenOutputs[binding.OutputID]:
			return fmt.Sprintf("acceptance vector %q binds output %q more than once", vector.ID, binding.OutputID)
		case binding.Value == "":
			return fmt.Sprintf("acceptance vector %q output binding %q has an empty value", vector.ID, binding.OutputID)
		}
		seenOutputs[binding.OutputID] = true
	}
	if vector.RawInput == nil {
		return ""
	}
	grammarIndex := slices.IndexFunc(surface.Grammars, func(grammar InterfaceGrammar) bool { return grammar.ID == vector.RawInput.GrammarID })
	if grammarIndex < 0 {
		return fmt.Sprintf("acceptance vector %q raw input names unknown grammar %q on surface %q", vector.ID, vector.RawInput.GrammarID, surface.ID)
	}
	grammar := surface.Grammars[grammarIndex]
	segmentByID, inputByID := map[string]InterfaceGrammarSegment{}, map[string]bool{}
	for _, segment := range grammar.Segments {
		segmentByID[segment.ID] = segment
	}
	for _, input := range surface.Inputs {
		inputByID[input.ID] = true
	}
	for _, record := range vector.RawInput.Records {
		segment, ok := segmentByID[record.SegmentID]
		if !ok {
			return fmt.Sprintf("acceptance vector %q raw input record names unknown segment %q", vector.ID, record.SegmentID)
		}
		repeatedField := segment.Packing == "single-record-repeated-field"
		switch {
		case record.RecordIndex < 0:
			return fmt.Sprintf("acceptance vector %q raw input record for segment %q has a negative record_index",
				vector.ID, segment.ID)
		case !repeatedField && len(record.Fields) != len(segment.InputIDs):
			return fmt.Sprintf("acceptance vector %q raw input record for segment %q has %d field(s), and the segment declares %d",
				vector.ID, segment.ID, len(record.Fields), len(segment.InputIDs))
		case repeatedField && len(record.Fields) == 0:
			return fmt.Sprintf("acceptance vector %q raw input record for segment %q declares no fields, and the segment repeats a field",
				vector.ID, segment.ID)
		}
		for index, field := range record.Fields {
			expected := segment.InputIDs[0]
			if !repeatedField {
				expected = segment.InputIDs[index]
			}
			if !inputByID[field.InputID] || field.InputID != expected || field.Value == "" {
				return fmt.Sprintf("acceptance vector %q raw input record for segment %q has an invalid field at index %d",
					vector.ID, segment.ID, index)
			}
		}
	}
	return ""
}

func validAcceptanceInputBinding(binding InterfaceAcceptanceInput) bool {
	if binding.Value != "" {
		return len(binding.Values) == 0
	}
	if len(binding.Values) == 0 {
		return false
	}
	return !slices.ContainsFunc(binding.Values, func(value string) bool { return value == "" })
}

// semanticRelationRule states, in the model's own vocabulary, what a relation
// of each kind must look like.
//
// The message this feeds used to render only what the model wrote --
// "kind=constraint subject_role=deferred source_roles=map[input:1]" -- and
// never what was required. Two things were wrong with that. It printed Go's
// map syntax into a prompt, and more importantly the roles it showed are often
// CORRECT: a constraint also requires dependency relations of particular
// kinds, so a model reading that line sees a composition that satisfies every
// stated condition and is told it is invalid.
//
// Rung 151 spent all eight semantics attempts here, each on a different
// relation, none of them told the rule they were breaking.
func semanticRelationRule(kind string) string {
	switch kind {
	case "coupled-record":
		return `subject_source_id must be a source with role "segment", and ` +
			`source_ids must be exactly that segment's related source ids, in order`
	case "constraint":
		return `subject_source_id must be a source with role "deferred", ` +
			`source_ids must name at least one source, and relation_ids must ` +
			`name at least one relation of kind "coupled-record", "state-flow", or "supported-operators"`
	case "feasibility":
		return `subject_source_id must be a source with role "deferred", ` +
			`source_ids must include at least two sources with role "input", and ` +
			`relation_ids must name at least one relation of kind "constraint" or ` +
			`"coupled-record"`
	case "objective":
		return `subject_source_id must be a source with role "deferred", ` +
			`source_ids must include at least one "input" source and exactly one ` +
			`"output" source, and relation_ids must name a relation of kind ` +
			`"feasibility"`
	case "output-binding":
		return `subject_source_id must be a source with role "output", ` +
			`source_ids must be EMPTY, and relation_ids must name at least one ` +
			`relation of kind "objective" or "state-flow"`
	case "acceptance-oracle":
		return `subject_source_id must be a source with role "acceptance", ` +
			`source_ids must be exactly that acceptance source's related source ` +
			`ids, in order, and relation_ids must name a relation of kind ` +
			`"output-binding"`
	case "state-flow":
		return `subject_source_id must be a source with role "internal-value", ` +
			`source_ids must include at least one source with role "input"; only ` +
			`when the subject surface has no input source at all, one or more ` +
			`authenticated "deferred" sources are used instead; every source must ` +
			`belong to the same interface surface as the subject, except that ` +
			`additional "internal-value" or "output" sources from another ` +
			`surface of the same interface node may be cited to connect a ` +
			`staged pipeline's typed intermediate identities; and only when ` +
			`the subject surface has no input source AND no deferred source of ` +
			`its own, "deferred" sources from another surface of the same ` +
			`interface node are used instead`
	case "supported-operators":
		return `subject_source_id must be a source with role "input", ` +
			`source_ids and relation_ids must be EMPTY, and operators must ` +
			`be exactly "+", "-", "*", and "/"`
	default:
		return `the kind must be one of "coupled-record", "constraint", ` +
			`"feasibility", "objective", "output-binding", "acceptance-oracle" ` +
			`"state-flow", or "supported-operators"`
	}
}

// describeObservedRoles renders the source roles a relation actually declared,
// without printing a Go map into a prompt.
func describeObservedRoles(roles map[string]int) string {
	if len(roles) == 0 {
		return "no source_ids"
	}
	names := make([]string, 0, len(roles))
	for role := range roles {
		names = append(names, role)
	}
	sort.Strings(names)
	rendered := make([]string, 0, len(names))
	for _, role := range names {
		rendered = append(rendered, fmt.Sprintf("%d source(s) with role %q", roles[role], role))
	}
	return strings.Join(rendered, " and ")
}

// describeDependencyKinds renders what the relation's relation_ids point at,
// which is the half of the rule the old message omitted entirely.
func describeDependencyKinds(relationIDs []string, relations map[string]SemanticRelation) string {
	if len(relationIDs) == 0 {
		return "none"
	}
	rendered := make([]string, 0, len(relationIDs))
	for _, id := range relationIDs {
		if dependency, ok := relations[id]; ok {
			rendered = append(rendered, fmt.Sprintf("%q (kind %q)", id, dependency.Kind))
			continue
		}
		rendered = append(rendered, fmt.Sprintf("%q (no such relation)", id))
	}
	return strings.Join(rendered, ", ")
}
