package atomdoc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// SemanticContractSchemaVersion is the behavioral-contract schema. It is
// deliberately distinct from SchemaVersion: schema v1 remains the compatible
// human/retrieval document, while schema v2 stores primitive semantic facts
// and mechanically derived composition permissions.
const SemanticContractSchemaVersion uint32 = 2

var ErrInvalidSemanticContract = errors.New("invalid atom semantic contract")

type KnowledgeState string

const (
	KnowledgeYes     KnowledgeState = "yes"
	KnowledgeNo      KnowledgeState = "no"
	KnowledgeUnknown KnowledgeState = "unknown"
)

func (state KnowledgeState) IsValid() bool {
	return state == KnowledgeYes || state == KnowledgeNo || state == KnowledgeUnknown
}

// Fact is a primitive yes/no/unknown observation and the deterministic or
// specification basis for it. Unknown is first-class: absence of evidence is
// never silently converted into a favorable composition property.
type Fact struct {
	State KnowledgeState `json:"state"`
	Basis string         `json:"basis"`
}

type Enforceability string

const (
	EnforceabilityStatic       Enforceability = "static"
	EnforceabilityRuntime      Enforceability = "runtime"
	EnforceabilityCaller       Enforceability = "caller"
	EnforceabilityUnverifiable Enforceability = "unverifiable"
)

func (value Enforceability) IsValid() bool {
	switch value {
	case EnforceabilityStatic, EnforceabilityRuntime, EnforceabilityCaller, EnforceabilityUnverifiable:
		return true
	default:
		return false
	}
}

type TotalityClassification string

const (
	TotalityTotal                     TotalityClassification = "total"
	TotalityPreconditionedTotal       TotalityClassification = "preconditioned_total"
	TotalityPartial                   TotalityClassification = "partial"
	TotalityUndefinedBehaviorPossible TotalityClassification = "undefined_behavior_possible"
)

func (value TotalityClassification) IsValid() bool {
	switch value {
	case TotalityTotal, TotalityPreconditionedTotal, TotalityPartial, TotalityUndefinedBehaviorPossible:
		return true
	default:
		return false
	}
}

type VerificationMethod string

const (
	VerificationTypeSystem       VerificationMethod = "type_system"
	VerificationStaticAnalysis   VerificationMethod = "static_analysis"
	VerificationSymbolic         VerificationMethod = "symbolic"
	VerificationPropertyTest     VerificationMethod = "property_test"
	VerificationUnitTest         VerificationMethod = "unit_test"
	VerificationBoundaryTest     VerificationMethod = "boundary_test"
	VerificationFuzz             VerificationMethod = "fuzz"
	VerificationDifferentialTest VerificationMethod = "differential_test"
	VerificationRuntimeAssertion VerificationMethod = "runtime_assertion"
	VerificationManualAssumption VerificationMethod = "manual_assumption"
)

func (value VerificationMethod) IsValid() bool {
	switch value {
	case VerificationTypeSystem, VerificationStaticAnalysis, VerificationSymbolic,
		VerificationPropertyTest, VerificationUnitTest, VerificationBoundaryTest,
		VerificationFuzz, VerificationDifferentialTest, VerificationRuntimeAssertion,
		VerificationManualAssumption:
		return true
	default:
		return false
	}
}

type VerificationStatus string

const (
	VerificationUnresolved       VerificationStatus = "unresolved"
	VerificationStaticallyProven VerificationStatus = "statically_proven"
	VerificationRuntimeVerified  VerificationStatus = "runtime_verified"
)

func (value VerificationStatus) IsValid() bool {
	return value == VerificationUnresolved || value == VerificationStaticallyProven || value == VerificationRuntimeVerified
}

type SemanticIdentity struct {
	Name              string   `json:"name"`
	Purpose           string   `json:"purpose"`
	SemanticDomain    string   `json:"semantic_domain"`
	UseWhen           []string `json:"use_when"`
	DoNotUseWhen      []string `json:"do_not_use_when"`
	RetrievalConcepts []string `json:"retrieval_concepts"`
}

type InputFact struct {
	Name                string `json:"name"`
	Type                string `json:"type"`
	Role                string `json:"role"`
	Ownership           string `json:"ownership"`
	MutationAllowed     Fact   `json:"mutation_allowed"`
	AliasingConstraints string `json:"aliasing_constraints"`
	ValidDomain         string `json:"valid_domain"`
	SizeConstraints     string `json:"size_constraints"`
}

type PredicateFact struct {
	ID             string         `json:"id"`
	Predicate      string         `json:"predicate"`
	Description    string         `json:"description"`
	Enforceability Enforceability `json:"enforceability,omitempty"`
}

type OutputFacts struct {
	Type          string `json:"type"`
	Ownership     string `json:"ownership"`
	AliasesInput  Fact   `json:"aliases_input"`
	Ordering      string `json:"ordering"`
	CanonicalForm Fact   `json:"canonical_form"`
}

type ExecutionFacts struct {
	Totality       TotalityClassification `json:"totality"`
	Domain         string                 `json:"domain"`
	ExcludedInputs []string               `json:"excluded_inputs"`
	Termination    Fact                   `json:"termination_guaranteed"`
	Conditions     []string               `json:"termination_conditions"`
}

type FailureCase struct {
	ID             string `json:"id"`
	Trigger        string `json:"trigger"`
	Classification string `json:"classification"`
	Representation string `json:"representation"`
	PartialEffects string `json:"partial_effects"`
	RetrySemantics string `json:"retry_semantics"`
}

type FailureFacts struct {
	Recoverable      []FailureCase `json:"recoverable"`
	Unrecoverable    []FailureCase `json:"unrecoverable"`
	PanicPossible    Fact          `json:"panic_possible"`
	PanicConditions  []string      `json:"panic_conditions"`
	PartialSuccess   Fact          `json:"partial_success_possible"`
	PartialSemantics string        `json:"partial_success_semantics"`
}

// EffectFacts contains only observable primitive facts. Mutation of freshly
// allocated local state is recorded separately and does not make an atom
// impure.
type EffectFacts struct {
	InputMutation   Fact     `json:"input_mutation"`
	ReceiverReads   Fact     `json:"receiver_reads"`
	ReceiverWrites  Fact     `json:"receiver_writes"`
	LocalMutation   Fact     `json:"local_mutation"`
	FreshAllocation Fact     `json:"fresh_allocation"`
	ExternalReads   []string `json:"external_reads"`
	ExternalWrites  []string `json:"external_writes"`
	GlobalReads     Fact     `json:"global_reads"`
	GlobalWrites    Fact     `json:"global_writes"`
	Atomicity       string   `json:"atomicity"`
	Rollback        string   `json:"rollback"`
}

type DeterminismFacts struct {
	Influences []string `json:"non_argument_influences"`
}

type ArithmeticOperation struct {
	ID         string `json:"id"`
	Expression string `json:"expression"`
	Risk       string `json:"risk"`
	Guarded    Fact   `json:"guarded"`
	Behavior   string `json:"behavior"`
}

type ArithmeticFacts struct {
	NumericDomain string                `json:"numeric_domain"`
	Operations    []ArithmeticOperation `json:"operations"`
}

type PortabilityFacts struct {
	ArchitectureIndependent  Fact     `json:"architecture_independent"`
	ArchitectureDependencies []string `json:"architecture_dependencies"`
	OSIndependent            Fact     `json:"os_independent"`
	OSDependencies           []string `json:"os_dependencies"`
	EndiannessSensitive      Fact     `json:"endianness_sensitive"`
	RuntimeDependencies      []string `json:"runtime_dependencies"`
	CompilerDependencies     []string `json:"compiler_dependencies"`
}

type ResourceFacts struct {
	TimeComplexity    string `json:"time_complexity"`
	TimeMeasure       string `json:"time_measure"`
	MemoryComplexity  string `json:"memory_complexity"`
	MemoryMeasure     string `json:"memory_measure"`
	AllocationBound   string `json:"allocation_bound"`
	CopiesInput       Fact   `json:"copies_input"`
	RecursionUsed     Fact   `json:"recursion_used"`
	MaximumDepth      string `json:"maximum_depth"`
	BlockingPossible  Fact   `json:"blocking_possible"`
	UnboundedBehavior Fact   `json:"unbounded_behavior_possible"`
	Amplification     string `json:"output_vs_input_amplification"`
}

type SecurityFacts struct {
	AcceptsUntrustedInput  Fact     `json:"accepts_untrusted_input"`
	TrustRequirements      []string `json:"trust_requirements"`
	Surfaces               []string `json:"surfaces"`
	DenialOfService        Fact     `json:"denial_of_service_possible"`
	DenialOfServiceVectors []string `json:"denial_of_service_vectors"`
}

type DependencyFacts struct {
	LanguageRuntime     string   `json:"language_runtime"`
	StandardLibrary     []string `json:"standard_library"`
	Internal            []string `json:"internal"`
	ThirdParty          []string `json:"third_party"`
	ExternalServices    []string `json:"external_services"`
	SemanticAssumptions []string `json:"semantic_assumptions"`
}

type VerificationObligation struct {
	ID         string             `json:"id"`
	PropertyID string             `json:"property_id"`
	Property   string             `json:"property"`
	Method     VerificationMethod `json:"method"`
	Required   bool               `json:"required"`
	Status     VerificationStatus `json:"status"`
	Evidence   []string           `json:"evidence"`
}

type SubstitutabilityFacts struct {
	ObservableBehavior  []string `json:"observable_behavior"`
	EquivalenceRelation []string `json:"equivalence_relation"`
	ReplacementRequires []string `json:"replacement_requires"`
}

// SemanticFacts is the sole model/analyzer-authored source of truth. It does
// not contain purity, determinism, retry, memoization, or parallel-safety
// booleans; those are calculated by DeriveSemanticProperties.
type SemanticFacts struct {
	Identity         SemanticIdentity         `json:"identity"`
	Inputs           []InputFact              `json:"inputs"`
	Preconditions    []PredicateFact          `json:"preconditions"`
	Output           OutputFacts              `json:"output"`
	Postconditions   []PredicateFact          `json:"postconditions"`
	Invariants       []PredicateFact          `json:"invariants"`
	Execution        ExecutionFacts           `json:"execution"`
	Failures         FailureFacts             `json:"failures"`
	Effects          EffectFacts              `json:"effects"`
	Determinism      DeterminismFacts         `json:"determinism"`
	Arithmetic       ArithmeticFacts          `json:"arithmetic"`
	Portability      PortabilityFacts         `json:"portability"`
	Resources        ResourceFacts            `json:"resources"`
	Security         SecurityFacts            `json:"security"`
	Dependencies     DependencyFacts          `json:"dependencies"`
	Verification     []VerificationObligation `json:"verification_obligations"`
	Substitutability SubstitutabilityFacts    `json:"substitutability"`
}

type DerivedProperties struct {
	Pure                      bool `json:"pure"`
	Deterministic             bool `json:"deterministic"`
	StableAcrossRuns          bool `json:"stable_across_runs"`
	StableAcrossProcesses     bool `json:"stable_across_processes"`
	StableAcrossArchitectures bool `json:"stable_across_architectures"`
	ReferentiallyTransparent  bool `json:"referentially_transparent"`
	InputPreserving           bool `json:"input_preserving"`
	RetrySafe                 bool `json:"retry_safe"`
	ParallelSafe              bool `json:"parallel_safe"`
	Memoizable                bool `json:"memoizable"`
	SpeculativeExecutionSafe  bool `json:"speculative_execution_safe"`
	ArchitectureInvariant     bool `json:"architecture_invariant"`
	ValueIdempotent           bool `json:"value_idempotent"`
}

type SemanticContract struct {
	SchemaVersion uint32            `json:"schema_version"`
	Kind          string            `json:"kind"`
	Facts         SemanticFacts     `json:"facts"`
	Derived       DerivedProperties `json:"derived"`
	FactsHash     string            `json:"facts_hash"`
	DerivedHash   string            `json:"derived_hash"`
}

func DeriveSemanticProperties(facts SemanticFacts) DerivedProperties {
	inputPreserving := facts.Effects.InputMutation.State == KnowledgeNo &&
		facts.Effects.ReceiverWrites.State == KnowledgeNo
	noObservableReads := len(facts.Effects.ExternalReads) == 0 && facts.Effects.GlobalReads.State == KnowledgeNo
	noObservableWrites := len(facts.Effects.ExternalWrites) == 0 &&
		facts.Effects.GlobalWrites.State == KnowledgeNo && inputPreserving
	pure := noObservableReads && noObservableWrites
	deterministic := len(facts.Determinism.Influences) == 0 && noObservableReads
	referential := pure && deterministic
	terminates := facts.Execution.Termination.State == KnowledgeYes
	blockingFree := facts.Resources.BlockingPossible.State == KnowledgeNo
	unboundedFree := facts.Resources.UnboundedBehavior.State == KnowledgeNo
	parallelSafe := noObservableReads && noObservableWrites &&
		!containsFold(facts.Determinism.Influences, "scheduling") &&
		!containsFold(facts.Determinism.Influences, "receiver_state")
	valueIdempotent := hasProvenObligation(facts.Verification, "value_idempotent")
	return DerivedProperties{
		Pure: pure, Deterministic: deterministic,
		StableAcrossRuns:      deterministic,
		StableAcrossProcesses: deterministic,
		StableAcrossArchitectures: deterministic &&
			facts.Portability.ArchitectureIndependent.State == KnowledgeYes,
		ReferentiallyTransparent: referential,
		InputPreserving:          inputPreserving,
		RetrySafe:                referential && terminates,
		ParallelSafe:             parallelSafe,
		Memoizable:               referential && terminates,
		SpeculativeExecutionSafe: referential && terminates && blockingFree && unboundedFree,
		ArchitectureInvariant:    facts.Portability.ArchitectureIndependent.State == KnowledgeYes,
		ValueIdempotent:          valueIdempotent,
	}
}

func EvaluateSemanticContract(facts SemanticFacts) (SemanticContract, error) {
	if err := ValidateSemanticFacts(facts); err != nil {
		return SemanticContract{}, err
	}
	// Canonicalization must not mutate analyzer/model-owned slices. The JSON
	// round trip also gives this boundary one plain data copy before hashes are
	// calculated and persisted.
	rawFacts, err := json.Marshal(facts)
	if err != nil {
		return SemanticContract{}, fmt.Errorf("%w: copy facts: %v", ErrInvalidSemanticContract, err)
	}
	var canonicalFacts SemanticFacts
	if err := json.Unmarshal(rawFacts, &canonicalFacts); err != nil {
		return SemanticContract{}, fmt.Errorf("%w: copy facts: %v", ErrInvalidSemanticContract, err)
	}
	canonicalizeSemanticFacts(&canonicalFacts)
	derived := DeriveSemanticProperties(canonicalFacts)
	factsJSON, err := json.Marshal(canonicalFacts)
	if err != nil {
		return SemanticContract{}, fmt.Errorf("%w: encode facts: %v", ErrInvalidSemanticContract, err)
	}
	derivedJSON, err := json.Marshal(derived)
	if err != nil {
		return SemanticContract{}, fmt.Errorf("%w: encode derived properties: %v", ErrInvalidSemanticContract, err)
	}
	return SemanticContract{
		SchemaVersion: SemanticContractSchemaVersion, Kind: "atom", Facts: canonicalFacts,
		Derived: derived, FactsHash: semanticHash(factsJSON), DerivedHash: semanticHash(derivedJSON),
	}, nil
}

func ValidateSemanticFacts(facts SemanticFacts) error {
	requireText := func(label, value string) error {
		if len(strings.Fields(value)) < 2 {
			return fmt.Errorf("%w: %s is not substantive", ErrInvalidSemanticContract, label)
		}
		return nil
	}
	if strings.TrimSpace(facts.Identity.Name) == "" {
		return fmt.Errorf("%w: identity name is empty", ErrInvalidSemanticContract)
	}
	for label, value := range map[string]string{
		"identity purpose": facts.Identity.Purpose,
		"semantic domain":  facts.Identity.SemanticDomain, "execution domain": facts.Execution.Domain,
	} {
		if err := requireText(label, value); err != nil {
			return err
		}
	}
	if len(facts.Identity.UseWhen) == 0 || len(facts.Identity.DoNotUseWhen) == 0 || len(facts.Identity.RetrievalConcepts) == 0 {
		return fmt.Errorf("%w: identity requires positive use, exclusion, and retrieval concepts", ErrInvalidSemanticContract)
	}
	if strings.TrimSpace(facts.Output.Type) == "" {
		return fmt.Errorf("%w: output type is empty", ErrInvalidSemanticContract)
	}
	for label, values := range map[string][]string{
		"use_when": facts.Identity.UseWhen, "do_not_use_when": facts.Identity.DoNotUseWhen,
		"retrieval_concepts": facts.Identity.RetrievalConcepts,
	} {
		for _, value := range values {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%w: %s contains an empty item", ErrInvalidSemanticContract, label)
			}
		}
	}
	if !facts.Execution.Totality.IsValid() {
		return fmt.Errorf("%w: totality classification %q is invalid", ErrInvalidSemanticContract, facts.Execution.Totality)
	}
	for label, fact := range semanticFactsToCheck(facts) {
		if !fact.State.IsValid() || strings.TrimSpace(fact.Basis) == "" {
			return fmt.Errorf("%w: %s requires yes/no/unknown and a basis", ErrInvalidSemanticContract, label)
		}
	}
	inputNames := map[string]bool{}
	for _, input := range facts.Inputs {
		if strings.TrimSpace(input.Name) == "" || strings.TrimSpace(input.Type) == "" ||
			strings.TrimSpace(input.Role) == "" || strings.TrimSpace(input.Ownership) == "" ||
			strings.TrimSpace(input.AliasingConstraints) == "" || strings.TrimSpace(input.ValidDomain) == "" ||
			strings.TrimSpace(input.SizeConstraints) == "" {
			return fmt.Errorf("%w: every input fact requires identity, type, role, ownership, aliasing, domain, and size semantics", ErrInvalidSemanticContract)
		}
		if inputNames[input.Name] {
			return fmt.Errorf("%w: input name %q is duplicated", ErrInvalidSemanticContract, input.Name)
		}
		inputNames[input.Name] = true
	}
	ids := map[string]string{}
	checkPredicates := func(kind string, predicates []PredicateFact, requireEnforceability bool) error {
		for _, predicate := range predicates {
			if strings.TrimSpace(predicate.ID) == "" || strings.TrimSpace(predicate.Predicate) == "" ||
				strings.TrimSpace(predicate.Description) == "" {
				return fmt.Errorf("%w: %s requires an id, predicate, and description", ErrInvalidSemanticContract, kind)
			}
			if requireEnforceability && !predicate.Enforceability.IsValid() {
				return fmt.Errorf("%w: precondition %q has invalid enforceability %q", ErrInvalidSemanticContract, predicate.ID, predicate.Enforceability)
			}
			if prior := ids[predicate.ID]; prior != "" {
				return fmt.Errorf("%w: property id %q is duplicated in %s and %s", ErrInvalidSemanticContract, predicate.ID, prior, kind)
			}
			ids[predicate.ID] = kind
		}
		return nil
	}
	if err := checkPredicates("preconditions", facts.Preconditions, true); err != nil {
		return err
	}
	claimedIDs := map[string]bool{}
	for _, group := range []struct {
		kind       string
		predicates []PredicateFact
	}{{"postconditions", facts.Postconditions}, {"invariants", facts.Invariants}} {
		if err := checkPredicates(group.kind, group.predicates, false); err != nil {
			return err
		}
		for _, predicate := range group.predicates {
			claimedIDs[predicate.ID] = true
		}
	}
	for _, influence := range facts.Determinism.Influences {
		if !validDeterminismInfluence(influence) {
			return fmt.Errorf("%w: non-argument determinism influence %q is invalid", ErrInvalidSemanticContract, influence)
		}
	}
	for _, operation := range facts.Arithmetic.Operations {
		if strings.TrimSpace(operation.ID) == "" || strings.TrimSpace(operation.Expression) == "" ||
			strings.TrimSpace(operation.Risk) == "" || strings.TrimSpace(operation.Behavior) == "" {
			return fmt.Errorf("%w: arithmetic operation is incomplete", ErrInvalidSemanticContract)
		}
	}
	for label, value := range map[string]string{
		"output ownership": facts.Output.Ownership, "output ordering": facts.Output.Ordering,
		"numeric domain": facts.Arithmetic.NumericDomain, "time complexity": facts.Resources.TimeComplexity,
		"time measure": facts.Resources.TimeMeasure, "memory complexity": facts.Resources.MemoryComplexity,
		"memory measure": facts.Resources.MemoryMeasure, "allocation bound": facts.Resources.AllocationBound,
		"output amplification": facts.Resources.Amplification, "language runtime": facts.Dependencies.LanguageRuntime,
	} {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("%w: %s is empty", ErrInvalidSemanticContract, label)
		}
	}
	if len(facts.Substitutability.ObservableBehavior) == 0 ||
		len(facts.Substitutability.EquivalenceRelation) == 0 ||
		len(facts.Substitutability.ReplacementRequires) == 0 {
		return fmt.Errorf("%w: substitutability requires behavior, equivalence, and replacement constraints", ErrInvalidSemanticContract)
	}
	covered := map[string]bool{}
	obligationIDs := map[string]bool{}
	for _, obligation := range facts.Verification {
		if obligation.ID == "" || obligation.PropertyID == "" || obligation.Property == "" ||
			!obligation.Method.IsValid() || !obligation.Status.IsValid() {
			return fmt.Errorf("%w: verification obligation is incomplete", ErrInvalidSemanticContract)
		}
		if obligationIDs[obligation.ID] {
			return fmt.Errorf("%w: verification obligation id %q is duplicated", ErrInvalidSemanticContract, obligation.ID)
		}
		obligationIDs[obligation.ID] = true
		if obligation.Required {
			covered[obligation.PropertyID] = true
		}
		if obligation.Status != VerificationUnresolved && len(obligation.Evidence) == 0 {
			return fmt.Errorf("%w: proven obligation %q has no evidence", ErrInvalidSemanticContract, obligation.ID)
		}
	}
	for id := range claimedIDs {
		if !covered[id] {
			return fmt.Errorf("%w: property %q has no required verification obligation", ErrInvalidSemanticContract, id)
		}
	}
	return nil
}

func validDeterminismInfluence(value string) bool {
	switch strings.TrimSpace(value) {
	case "platform", "architecture", "process_state", "global_state", "clock",
		"randomness", "external_state", "scheduling", "environment", "receiver_state":
		return true
	default:
		return false
	}
}

func semanticFactsToCheck(facts SemanticFacts) map[string]Fact {
	result := map[string]Fact{
		"output aliases input":      facts.Output.AliasesInput,
		"output canonical form":     facts.Output.CanonicalForm,
		"termination":               facts.Execution.Termination,
		"panic possibility":         facts.Failures.PanicPossible,
		"partial success":           facts.Failures.PartialSuccess,
		"input mutation":            facts.Effects.InputMutation,
		"receiver reads":            facts.Effects.ReceiverReads,
		"receiver writes":           facts.Effects.ReceiverWrites,
		"local mutation":            facts.Effects.LocalMutation,
		"fresh allocation":          facts.Effects.FreshAllocation,
		"global reads":              facts.Effects.GlobalReads,
		"global writes":             facts.Effects.GlobalWrites,
		"architecture independence": facts.Portability.ArchitectureIndependent,
		"OS independence":           facts.Portability.OSIndependent,
		"endianness sensitivity":    facts.Portability.EndiannessSensitive,
		"copies input":              facts.Resources.CopiesInput,
		"recursion":                 facts.Resources.RecursionUsed,
		"blocking":                  facts.Resources.BlockingPossible,
		"unbounded behavior":        facts.Resources.UnboundedBehavior,
		"accepts untrusted input":   facts.Security.AcceptsUntrustedInput,
		"denial of service":         facts.Security.DenialOfService,
	}
	for _, input := range facts.Inputs {
		result["input "+input.Name+" mutation"] = input.MutationAllowed
	}
	for _, operation := range facts.Arithmetic.Operations {
		result["arithmetic "+operation.ID+" guard"] = operation.Guarded
	}
	return result
}

func canonicalizeSemanticFacts(facts *SemanticFacts) {
	nilStrings := func(values []string) []string {
		if len(values) == 0 {
			return nil
		}
		return values
	}
	facts.Identity.UseWhen = nilStrings(facts.Identity.UseWhen)
	facts.Identity.DoNotUseWhen = nilStrings(facts.Identity.DoNotUseWhen)
	facts.Identity.RetrievalConcepts = nilStrings(facts.Identity.RetrievalConcepts)
	facts.Inputs = nilIfEmpty(facts.Inputs)
	facts.Preconditions = nilIfEmpty(facts.Preconditions)
	facts.Postconditions = nilIfEmpty(facts.Postconditions)
	facts.Invariants = nilIfEmpty(facts.Invariants)
	facts.Execution.ExcludedInputs = nilStrings(facts.Execution.ExcludedInputs)
	facts.Execution.Conditions = nilStrings(facts.Execution.Conditions)
	facts.Failures.Recoverable = nilIfEmpty(facts.Failures.Recoverable)
	facts.Failures.Unrecoverable = nilIfEmpty(facts.Failures.Unrecoverable)
	facts.Failures.PanicConditions = nilStrings(facts.Failures.PanicConditions)
	facts.Effects.ExternalReads = nilStrings(facts.Effects.ExternalReads)
	facts.Effects.ExternalWrites = nilStrings(facts.Effects.ExternalWrites)
	facts.Determinism.Influences = nilStrings(facts.Determinism.Influences)
	facts.Arithmetic.Operations = nilIfEmpty(facts.Arithmetic.Operations)
	facts.Portability.ArchitectureDependencies = nilStrings(facts.Portability.ArchitectureDependencies)
	facts.Portability.OSDependencies = nilStrings(facts.Portability.OSDependencies)
	facts.Portability.RuntimeDependencies = nilStrings(facts.Portability.RuntimeDependencies)
	facts.Portability.CompilerDependencies = nilStrings(facts.Portability.CompilerDependencies)
	facts.Security.TrustRequirements = nilStrings(facts.Security.TrustRequirements)
	facts.Security.Surfaces = nilStrings(facts.Security.Surfaces)
	facts.Security.DenialOfServiceVectors = nilStrings(facts.Security.DenialOfServiceVectors)
	facts.Dependencies.StandardLibrary = nilStrings(facts.Dependencies.StandardLibrary)
	facts.Dependencies.Internal = nilStrings(facts.Dependencies.Internal)
	facts.Dependencies.ThirdParty = nilStrings(facts.Dependencies.ThirdParty)
	facts.Dependencies.ExternalServices = nilStrings(facts.Dependencies.ExternalServices)
	facts.Dependencies.SemanticAssumptions = nilStrings(facts.Dependencies.SemanticAssumptions)
	facts.Verification = nilIfEmpty(facts.Verification)
	facts.Substitutability.ObservableBehavior = nilStrings(facts.Substitutability.ObservableBehavior)
	facts.Substitutability.EquivalenceRelation = nilStrings(facts.Substitutability.EquivalenceRelation)
	facts.Substitutability.ReplacementRequires = nilStrings(facts.Substitutability.ReplacementRequires)
	for index := range facts.Verification {
		facts.Verification[index].Evidence = nilStrings(facts.Verification[index].Evidence)
	}
	sort.Strings(facts.Identity.RetrievalConcepts)
	sort.Strings(facts.Effects.ExternalReads)
	sort.Strings(facts.Effects.ExternalWrites)
	sort.Strings(facts.Determinism.Influences)
	sort.Strings(facts.Dependencies.StandardLibrary)
	sort.Strings(facts.Dependencies.Internal)
	sort.Strings(facts.Dependencies.ThirdParty)
	sort.Strings(facts.Dependencies.ExternalServices)
}

func nilIfEmpty[T any](values []T) []T {
	if len(values) == 0 {
		return nil
	}
	return values
}

func hasProvenObligation(obligations []VerificationObligation, propertyID string) bool {
	for _, obligation := range obligations {
		if obligation.PropertyID == propertyID && obligation.Required &&
			(obligation.Status == VerificationStaticallyProven || obligation.Status == VerificationRuntimeVerified) {
			return true
		}
	}
	return false
}

func containsFold(values []string, wanted string) bool {
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), wanted) {
			return true
		}
	}
	return false
}

func semanticHash(value []byte) string {
	sum := sha256.Sum256(value)
	return hex.EncodeToString(sum[:])
}
