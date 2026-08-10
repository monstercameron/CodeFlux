package coordinator

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/atomdoc"
)

// semanticFactsForFunction projects only facts the structural analysis and
// admitted v1 retrieval document actually establish. Unknown alias, panic,
// mutation, and termination properties remain unknown; the v2 evaluator then
// fails closed instead of manufacturing purity or composition permissions.
func semanticFactsForFunction(function producedFunction, document atomdoc.Document) atomdoc.SemanticFacts {
	knownNo := func(basis string) atomdoc.Fact {
		return atomdoc.Fact{State: atomdoc.KnowledgeNo, Basis: basis}
	}
	knownYes := func(basis string) atomdoc.Fact {
		return atomdoc.Fact{State: atomdoc.KnowledgeYes, Basis: basis}
	}
	unknown := func(basis string) atomdoc.Fact {
		return atomdoc.Fact{State: atomdoc.KnowledgeUnknown, Basis: basis}
	}

	inputs := make([]atomdoc.InputFact, 0, len(function.Parameters)+1)
	inputMutation := knownNo("the signature has no input value to mutate")
	receiverReads := knownNo("the declaration has no receiver state to read")
	receiverWrites := knownNo("the declaration has no receiver state to mutate")
	if function.ReceiverType != "" {
		receiverReads = factFromBool(function.ReceiverReads,
			"receiver-rooted syntax analysis")
		switch {
		case function.ReceiverWrites:
			receiverWrites = knownYes("an assignment, mutation builtin, or receiver-rooted method call writes receiver-owned state")
			inputMutation = knownYes("the method writes through its receiver semantic input")
		case function.ReceiverWriteUnknown:
			receiverWrites = unknown("the receiver escapes to code whose mutation behavior is not established")
			inputMutation = unknown("receiver alias analysis cannot exclude mutation")
		default:
			receiverWrites = knownNo("receiver-rooted syntax analysis found no write or escape")
			inputMutation = knownNo("receiver and explicit argument analysis found no mutation")
		}
		receiverMutation := receiverWrites
		inputs = append(inputs, atomdoc.InputFact{
			Name: "receiver", Type: receiverSemanticType(function),
			Role:      "method receiver state used by " + function.Name,
			Ownership: "caller-owned receiver state", MutationAllowed: receiverMutation,
			AliasingConstraints: receiverAliasingDescription(function),
			ValidDomain:         "receiver values satisfying declared invariants",
			SizeConstraints:     "not established beyond receiver resource limits",
		})
	}
	for index, parameter := range function.Parameters {
		mutation := knownNo("the parameter type is passed by value and has no mutable referent")
		if referenceLikeType(parameter) {
			mutation = unknown("structural analysis has not proven writes through aliases of this parameter")
			// A known receiver write is stronger than an unresolved argument
			// alias. Do not let a later parameter downgrade "mutation occurs" to
			// merely "mutation may occur"; the aggregate is used to derive every
			// reuse and composition permission.
			if inputMutation.State != atomdoc.KnowledgeYes {
				inputMutation = unknown("at least one input may refer to mutable caller-owned state")
			}
		}
		inputs = append(inputs, atomdoc.InputFact{
			Name: fmt.Sprintf("argument_%d", index+1), Type: parameter,
			Role: "value supplied to " + function.Name, Ownership: "caller-owned",
			MutationAllowed: mutation, AliasingConstraints: "not established by the Go signature",
			ValidDomain:     "values admitted by the declared Go type and explicit preconditions",
			SizeConstraints: "not established beyond runtime and resource limits",
		})
	}

	preconditions := predicateFacts(document.Preconditions, "precondition", true)
	postconditions := predicateFacts(document.Postconditions, "postcondition", false)
	obligations := make([]atomdoc.VerificationObligation, 0, len(postconditions)+1)
	for _, condition := range postconditions {
		obligations = append(obligations, atomdoc.VerificationObligation{
			ID: "verify_" + condition.ID, PropertyID: condition.ID, Property: condition.Predicate,
			Method: atomdoc.VerificationManualAssumption, Required: true,
			Status: atomdoc.VerificationUnresolved,
		})
	}
	obligations = append(obligations, atomdoc.VerificationObligation{
		ID: "implementation_compiles", PropertyID: "implementation_compiles",
		Property: "the exact persisted declaration type-checks in its package",
		Method:   atomdoc.VerificationTypeSystem, Required: true,
		Status: atomdoc.VerificationUnresolved,
	})

	externalReads := externalFunctionEffects(function.Effects)
	externalWrites := externalFunctionEffects(function.Effects)
	globalReads := unknown("effect analysis found external calls but does not classify package-global reads separately")
	globalWrites := unknown("effect analysis found external calls but does not classify package-global writes separately")
	if len(externalReads) == 0 && len(externalWrites) == 0 {
		externalReads = nil
		externalWrites = nil
		globalReads = knownNo("the produced-function effect analysis found no observable global read")
		globalWrites = knownNo("the produced-function effect analysis found no observable global write")
	}

	influences := []string{}
	if consumesAStream(function) {
		influences = append(influences, "process_state")
	}
	if len(externalReads) > 0 || len(externalWrites) > 0 {
		influences = append(influences, "external_state")
	}
	if function.ReceiverPointer && function.ReceiverReads {
		influences = append(influences, "receiver_state")
	}
	architectureIndependent := knownYes("no architecture-width primitive appears in the signature")
	var architectureDependencies []string
	if usesArchitectureWidth(function) {
		architectureIndependent = knownNo("Go int, uint, or uintptr width changes the representable domain")
		architectureDependencies = []string{"Go architecture-dependent integer width"}
		influences = append(influences, "platform")
	}
	osIndependent := knownYes("effect analysis found no operating-system boundary")
	for _, effect := range function.Effects {
		if strings.HasPrefix(effect, "os.") || strings.HasPrefix(effect, "syscall.") {
			osIndependent = knownNo("the implementation reaches " + effect)
			break
		}
	}

	termination := unknown("loops and callees require a separate termination argument")
	if function.LoopDepth == 0 && !containsString(function.Calls, function.Name) {
		termination = knownYes("the body has no loop or direct recursive call")
	}
	panicPossible := unknown("structural analysis does not yet prove every indexing, assertion, and arithmetic path panic-free")
	partialSuccess := knownNo("the function has no explicit error result")
	totality := atomdoc.TotalityPartial
	var recoverable []atomdoc.FailureCase
	if function.ReturnsError {
		partialSuccess = unknown("the returned error does not alone establish whether other results or effects are partial")
		recoverable = append(recoverable, atomdoc.FailureCase{
			ID: "returned_error", Trigger: "an implementation-defined failure path",
			Classification: "validation_or_dependency", Representation: "non-nil Go error",
			PartialEffects: "not established", RetrySemantics: "not established",
		})
	}

	aliasesInput := knownNo("the result and input types have no mutable referent in the signature")
	if anyReferenceLike(function.Results) && anyReferenceLike(function.Parameters) {
		aliasesInput = unknown("the signature permits result/input aliasing and body analysis has not excluded it")
	}
	canonicalForm := unknown("canonical representation requires a semantic postcondition and proof")

	blocking := knownNo("no observed effect is a known blocking boundary")
	if consumesAStream(function) || len(externalReads) > 0 || len(externalWrites) > 0 {
		blocking = unknown("stream or external calls may block")
	}
	unbounded := unknown("input bounds and callee growth are not fully established")
	if function.LoopDepth == 0 && len(function.Calls) == 0 {
		unbounded = knownNo("the body has no loop, recursion, or produced-function call")
	}

	return atomdoc.SemanticFacts{
		Identity: atomdoc.SemanticIdentity{
			Name: function.Name, Purpose: semanticText(document.Purpose, function.Name+" computes its declared result."),
			SemanticDomain:    semanticDomain(function, document),
			UseWhen:           semanticItems(document.UseWhen, "the caller needs the documented behavior"),
			DoNotUseWhen:      semanticItems(document.DoNotUseWhen, "the documented exclusions apply"),
			RetrievalConcepts: retrievalConcepts(function, document),
		},
		Inputs: inputs, Preconditions: preconditions,
		Output: atomdoc.OutputFacts{
			Type: phraseList(function.Results, "no returned value"), Ownership: "returned to the caller",
			AliasesInput: aliasesInput, Ordering: "not established unless a postcondition states it",
			CanonicalForm: canonicalForm,
		},
		Postconditions: postconditions,
		Execution: atomdoc.ExecutionFacts{
			Totality: totality, Domain: "inputs satisfying the declared type and explicit preconditions",
			Termination: termination,
		},
		Failures: atomdoc.FailureFacts{
			Recoverable: recoverable, PanicPossible: panicPossible,
			PartialSuccess: partialSuccess, PartialSemantics: "not established beyond explicit failure cases",
		},
		Effects: atomdoc.EffectFacts{
			InputMutation: inputMutation, ReceiverReads: receiverReads,
			ReceiverWrites:  receiverWrites,
			LocalMutation:   unknown("local allocation and mutation are not observable but are not yet classified"),
			FreshAllocation: unknown("allocation escape analysis has not classified fresh results"),
			ExternalReads:   externalReads, ExternalWrites: externalWrites,
			GlobalReads: globalReads, GlobalWrites: globalWrites,
			Atomicity: "not established for observable effects", Rollback: "not established for observable effects",
		},
		Determinism: atomdoc.DeterminismFacts{Influences: influences},
		Arithmetic:  atomdoc.ArithmeticFacts{NumericDomain: numericDomain(function)},
		Portability: atomdoc.PortabilityFacts{
			ArchitectureIndependent:  architectureIndependent,
			ArchitectureDependencies: architectureDependencies,
			OSIndependent:            osIndependent, EndiannessSensitive: unknown("byte-order behavior has not been analyzed"),
			RuntimeDependencies: []string{"Go runtime"}, CompilerDependencies: []string{"Go compiler and language version"},
		},
		Resources: atomdoc.ResourceFacts{
			TimeComplexity: derivedComplexity(function), TimeMeasure: "declared input size",
			MemoryComplexity: "not established", MemoryMeasure: "declared input size",
			AllocationBound: "unknown", CopiesInput: unknown("allocation and copy analysis is incomplete"),
			RecursionUsed:    factFromBool(containsString(function.Calls, function.Name), "direct call-graph analysis"),
			BlockingPossible: blocking, UnboundedBehavior: unbounded,
			Amplification: "not established",
		},
		Security: atomdoc.SecurityFacts{
			AcceptsUntrustedInput: unknown("trust classification belongs to the calling boundary"),
			TrustRequirements:     semanticItems(document.SecurityAndPrivacy, "caller must enforce the documented trust boundary"),
			DenialOfService:       unknown("resource analysis has not proven hostile-input bounds"),
		},
		Dependencies: atomdoc.DependencyFacts{
			LanguageRuntime: "Go language runtime", Internal: append([]string(nil), function.Calls...),
			SemanticAssumptions: semanticItems(document.DependenciesAndBindings, "the persisted dependency bindings remain compatible"),
		},
		Verification: obligations,
		Substitutability: atomdoc.SubstitutabilityFacts{
			ObservableBehavior:  []string{"declared outputs, failures, and observable effects"},
			EquivalenceRelation: []string{"same accepted domain and postconditions"},
			ReplacementRequires: []string{"no stronger preconditions", "same output semantics", "same failure semantics", "no additional observable effects", "compatible resource limits"},
		},
	}
}

func receiverSemanticType(function producedFunction) string {
	if function.ReceiverType == "" {
		return "no receiver"
	}
	if function.ReceiverPointer {
		return "*" + function.ReceiverType
	}
	return function.ReceiverType
}

func receiverAliasingDescription(function producedFunction) string {
	if function.ReceiverPointer {
		return "pointer receiver aliases caller-owned mutable state"
	}
	return "receiver value itself is copied; reference-like fields may still alias"
}

func externalFunctionEffects(effects []string) []string {
	var external []string
	for _, effect := range effects {
		if !strings.HasPrefix(effect, "receiver.") {
			external = append(external, effect)
		}
	}
	return external
}

func predicateFacts(field atomdoc.Field, prefix string, precondition bool) []atomdoc.PredicateFact {
	items := semanticItems(field, "")
	result := make([]atomdoc.PredicateFact, 0, len(items))
	for index, item := range items {
		if item == "" {
			continue
		}
		entry := atomdoc.PredicateFact{ID: fmt.Sprintf("%s_%d", prefix, index+1), Predicate: item, Description: item}
		if precondition {
			entry.Enforceability = atomdoc.EnforceabilityUnverifiable
		}
		result = append(result, entry)
	}
	return result
}

func semanticText(field atomdoc.Field, fallback string) string {
	if field.None {
		return fallback
	}
	if strings.TrimSpace(field.Text) != "" {
		return field.Text
	}
	if len(field.Items) > 0 {
		return strings.Join(field.Items, "; ")
	}
	return fallback
}

func semanticItems(field atomdoc.Field, fallback string) []string {
	if field.None {
		if fallback == "" {
			return nil
		}
		return []string{fallback + ": " + field.Reason}
	}
	if len(field.Items) > 0 {
		return append([]string(nil), field.Items...)
	}
	if strings.TrimSpace(field.Text) != "" {
		return []string{field.Text}
	}
	if fallback != "" {
		return []string{fallback}
	}
	return nil
}

func semanticDomain(function producedFunction, document atomdoc.Document) string {
	concepts := retrievalConcepts(function, document)
	if len(concepts) > 0 {
		return strings.Join(concepts, " / ")
	}
	return function.Name + " behavior"
}

func retrievalConcepts(function producedFunction, document atomdoc.Document) []string {
	raw := semanticText(document.RetrievalConcepts, function.Name+" behavior")
	parts := strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '.' })
	var result []string
	seen := map[string]bool{}
	for _, part := range append([]string{function.Name}, parts...) {
		part = strings.TrimSpace(part)
		key := strings.ToLower(part)
		if part != "" && !seen[key] {
			seen[key] = true
			result = append(result, part)
		}
	}
	return result
}

func referenceLikeType(value string) bool {
	return strings.Contains(value, "[]") || strings.Contains(value, "map[") ||
		strings.Contains(value, "*") || strings.Contains(value, "chan ") ||
		strings.Contains(value, "io.Reader") || strings.Contains(value, "io.Writer") ||
		strings.Contains(value, "interface{") || value == "any"
}

func anyReferenceLike(values []string) bool {
	for _, value := range values {
		if referenceLikeType(value) {
			return true
		}
	}
	return false
}

func usesArchitectureWidth(function producedFunction) bool {
	values := append(append([]string{}, function.Parameters...), function.Results...)
	for _, value := range values {
		for _, token := range strings.FieldsFunc(value, func(r rune) bool {
			return !(r >= 'A' && r <= 'Z') && !(r >= 'a' && r <= 'z') &&
				!(r >= '0' && r <= '9') && r != '_'
		}) {
			if token == "int" || token == "uint" || token == "uintptr" {
				return true
			}
		}
	}
	return false
}

func numericDomain(function producedFunction) string {
	if usesArchitectureWidth(function) {
		return "architecture-dependent Go integer domain"
	}
	return "the numeric domains declared by the Go signature"
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func factFromBool(value bool, basis string) atomdoc.Fact {
	state := atomdoc.KnowledgeNo
	if value {
		state = atomdoc.KnowledgeYes
	}
	return atomdoc.Fact{State: state, Basis: basis}
}
