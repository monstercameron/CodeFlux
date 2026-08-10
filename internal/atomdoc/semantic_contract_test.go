package atomdoc

import "testing"

func TestSemanticPropertiesAreDerivedFromPrimitiveFacts(t *testing.T) {
	facts := semanticFixture()
	contract, err := EvaluateSemanticContract(facts)
	if err != nil {
		t.Fatal(err)
	}
	if !contract.Derived.Pure || !contract.Derived.Deterministic ||
		!contract.Derived.StableAcrossRuns || !contract.Derived.StableAcrossProcesses ||
		contract.Derived.StableAcrossArchitectures ||
		!contract.Derived.ReferentiallyTransparent || !contract.Derived.InputPreserving ||
		!contract.Derived.RetrySafe || !contract.Derived.ParallelSafe ||
		!contract.Derived.Memoizable || !contract.Derived.SpeculativeExecutionSafe ||
		!contract.Derived.ValueIdempotent {
		t.Fatalf("derived properties = %#v", contract.Derived)
	}
	if contract.FactsHash == "" || contract.DerivedHash == "" || contract.FactsHash == contract.DerivedHash {
		t.Fatalf("semantic hashes = %q / %q", contract.FactsHash, contract.DerivedHash)
	}
}

func TestUnknownOrObservableFactsFailClosed(t *testing.T) {
	facts := semanticFixture()
	facts.Effects.ExternalWrites = []string{"filesystem"}
	facts.Determinism.Influences = []string{"external_state", "scheduling"}
	facts.Inputs[0].MutationAllowed = Fact{State: KnowledgeUnknown, Basis: "alias analysis is incomplete"}
	facts.Effects.InputMutation = Fact{State: KnowledgeUnknown, Basis: "write-target analysis is incomplete"}
	contract, err := EvaluateSemanticContract(facts)
	if err != nil {
		t.Fatal(err)
	}
	if contract.Derived.Pure || contract.Derived.Deterministic ||
		contract.Derived.ReferentiallyTransparent || contract.Derived.InputPreserving ||
		contract.Derived.RetrySafe || contract.Derived.ParallelSafe || contract.Derived.Memoizable {
		t.Fatalf("unsafe facts produced permissive properties: %#v", contract.Derived)
	}
}

func TestAllowedMutationDoesNotClaimThatMutationOccurs(t *testing.T) {
	facts := semanticFixture()
	facts.Inputs[0].MutationAllowed = Fact{State: KnowledgeYes, Basis: "the caller permits in-place normalization"}
	contract, err := EvaluateSemanticContract(facts)
	if err != nil {
		t.Fatal(err)
	}
	if !contract.Derived.InputPreserving {
		t.Fatal("permission to mutate was incorrectly treated as an observed mutation")
	}

	facts = semanticFixture()
	facts.Effects.ExternalReads = []string{"filesystem:configuration"}
	contract, err = EvaluateSemanticContract(facts)
	if err != nil {
		t.Fatal(err)
	}
	if contract.Derived.ParallelSafe {
		t.Fatal("an unclassified external read produced parallel-safe permission")
	}
}

func TestReceiverMutationCannotDeriveReuseOrCompositionPermissions(t *testing.T) {
	facts := semanticFixture()
	facts.Effects.InputMutation = Fact{State: KnowledgeYes, Basis: "method updates cache recency"}
	facts.Effects.ReceiverReads = Fact{State: KnowledgeYes, Basis: "method reads cache entries"}
	facts.Effects.ReceiverWrites = Fact{State: KnowledgeYes, Basis: "method moves an entry to the front"}
	facts.Determinism.Influences = []string{"receiver_state"}
	contract, err := EvaluateSemanticContract(facts)
	if err != nil {
		t.Fatal(err)
	}
	if contract.Derived.Pure || contract.Derived.Deterministic ||
		contract.Derived.ReferentiallyTransparent || contract.Derived.InputPreserving ||
		contract.Derived.RetrySafe || contract.Derived.ParallelSafe ||
		contract.Derived.Memoizable || contract.Derived.SpeculativeExecutionSafe {
		t.Fatalf("stateful receiver produced unsafe permissions: %#v", contract.Derived)
	}
}

func TestEveryClaimedPropertyRequiresAnObligation(t *testing.T) {
	facts := semanticFixture()
	facts.Verification = nil
	if _, err := EvaluateSemanticContract(facts); err == nil {
		t.Fatal("postconditions without obligations were accepted")
	}
	facts = semanticFixture()
	facts.Verification[0].Status = VerificationRuntimeVerified
	facts.Verification[0].Evidence = nil
	if _, err := EvaluateSemanticContract(facts); err == nil {
		t.Fatal("a proven obligation without evidence was accepted")
	}
}

func TestSemanticPrimitiveVocabularyAndInputShapeAreValidated(t *testing.T) {
	facts := semanticFixture()
	facts.Preconditions[0].Enforceability = "probably"
	if _, err := EvaluateSemanticContract(facts); err == nil {
		t.Fatal("an unknown precondition enforceability was accepted")
	}
	facts = semanticFixture()
	facts.Determinism.Influences = []string{"mood"}
	if _, err := EvaluateSemanticContract(facts); err == nil {
		t.Fatal("an unknown determinism influence was accepted")
	}
	facts = semanticFixture()
	facts.Inputs[0].Ownership = ""
	if _, err := EvaluateSemanticContract(facts); err == nil {
		t.Fatal("an input without ownership semantics was accepted")
	}
}

func semanticFixture() SemanticFacts {
	no := func(basis string) Fact { return Fact{State: KnowledgeNo, Basis: basis} }
	yes := func(basis string) Fact { return Fact{State: KnowledgeYes, Basis: basis} }
	return SemanticFacts{
		Identity: SemanticIdentity{
			Name: "mergeIntervals", Purpose: "Normalize discrete integer intervals.",
			SemanticDomain:    "discrete integer interval union",
			UseWhen:           []string{"normalized integer ranges are required"},
			DoNotUseWhen:      []string{"continuous adjacency must remain distinct"},
			RetrievalConcepts: []string{"range normalization", "interval merging"},
		},
		Inputs: []InputFact{{
			Name: "intervals", Type: "slice of interval", Role: "ranges to normalize",
			Ownership: "caller-owned", MutationAllowed: no("input-preservation analysis"),
			AliasingConstraints: "no output alias is permitted", ValidDomain: "ordered integer endpoints",
			SizeConstraints: "bounded by available memory",
		}},
		Preconditions: []PredicateFact{{ID: "ordered_endpoints", Predicate: "forall i: i.start <= i.end", Description: "Endpoints are ordered.", Enforceability: EnforceabilityRuntime}},
		Output:        OutputFacts{Type: "slice of interval", Ownership: "caller-owned result", AliasesInput: no("fresh allocation analysis"), Ordering: "ascending by start", CanonicalForm: yes("maximal merge postcondition")},
		Postconditions: []PredicateFact{
			{ID: "union_preserved", Predicate: "integer_set(output) == integer_set(input)", Description: "The represented union is unchanged."},
			{ID: "sorted", Predicate: "sorted_by_start(output)", Description: "Results are ordered."},
		},
		Invariants:   []PredicateFact{{ID: "maximally_merged", Predicate: "no_mergeable_neighbors(output)", Description: "No neighbors can be merged."}},
		Execution:    ExecutionFacts{Totality: TotalityPreconditionedTotal, Domain: "all inputs satisfying ordered_endpoints", Termination: yes("finite sort and scan")},
		Failures:     FailureFacts{PanicPossible: no("no panic path found"), PartialSuccess: no("single returned value")},
		Effects: EffectFacts{
			InputMutation: no("write-target analysis"), ReceiverReads: no("not a method"),
			ReceiverWrites: no("not a method"), LocalMutation: yes("fresh result slice is updated"),
			FreshAllocation: yes("fresh result slice is allocated"),
			GlobalReads: no("selector/call analysis"), GlobalWrites: no("selector/call analysis"),
			Atomicity: "not applicable: no observable writes", Rollback: "not applicable: no observable writes",
		},
		Determinism:  DeterminismFacts{},
		Arithmetic:   ArithmeticFacts{NumericDomain: "signed Go integer endpoints"},
		Portability:  PortabilityFacts{ArchitectureIndependent: no("Go int width changes the accepted endpoint range"), OSIndependent: yes("no OS operation"), EndiannessSensitive: no("no byte representation"), RuntimeDependencies: []string{"Go runtime"}},
		Resources:    ResourceFacts{TimeComplexity: "O(n log n)", TimeMeasure: "interval count", MemoryComplexity: "O(n)", MemoryMeasure: "interval count", AllocationBound: "input_bounded", CopiesInput: yes("fresh result copy"), RecursionUsed: no("no recursive call"), BlockingPossible: no("no blocking operation"), UnboundedBehavior: no("finite input bounds every loop"), Amplification: "output length does not exceed input length"},
		Security:     SecurityFacts{AcceptsUntrustedInput: yes("caller controls interval values"), DenialOfService: no("time and allocation are input-bounded")},
		Dependencies: DependencyFacts{LanguageRuntime: "Go language runtime", StandardLibrary: []string{"sort"}},
		Verification: []VerificationObligation{
			{ID: "verify_union", PropertyID: "union_preserved", Property: "integer_set(output) == integer_set(input)", Method: VerificationPropertyTest, Required: true, Status: VerificationRuntimeVerified, Evidence: []string{"TestMergePreservesUnion"}},
			{ID: "verify_sorted", PropertyID: "sorted", Property: "sorted_by_start(output)", Method: VerificationPropertyTest, Required: true, Status: VerificationRuntimeVerified, Evidence: []string{"TestMergeSorted"}},
			{ID: "verify_maximal", PropertyID: "maximally_merged", Property: "no_mergeable_neighbors(output)", Method: VerificationPropertyTest, Required: true, Status: VerificationRuntimeVerified, Evidence: []string{"TestMergeMaximal"}},
			{ID: "verify_idempotent", PropertyID: "value_idempotent", Property: "f(f(x)) == f(x)", Method: VerificationPropertyTest, Required: true, Status: VerificationRuntimeVerified, Evidence: []string{"TestMergeIdempotent"}},
		},
		Substitutability: SubstitutabilityFacts{ObservableBehavior: []string{"canonical integer interval union"}, EquivalenceRelation: []string{"same canonical integer interval union"}, ReplacementRequires: []string{"same accepted domain", "same failure behavior", "no additional observable effects"}},
	}
}
