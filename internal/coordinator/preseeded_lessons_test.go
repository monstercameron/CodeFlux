package coordinator

import (
	"strings"
	"testing"
)

func TestPreseededLessonsUseTheGovernedMemoryPath(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "parse structured integer input and aggregate it safely"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	if flight.considered != len(preseededPreventiveLessons) {
		t.Fatalf("considered %d preseeded lessons, want %d: %#v",
			flight.considered, len(preseededPreventiveLessons), flight)
	}
	if len(flight.presented) == 0 || len(flight.presented) > maximumLessonsInContext {
		t.Fatalf("bounded preseed presentation = %#v", flight.presented)
	}
	if flight.quarantined != 0 ||
		flight.omittedByLimit != len(preseededPreventiveLessons)-maximumLessonsInContext {
		t.Fatalf("bounded omission was mislabeled: %#v", flight)
	}
	for _, audit := range flight.audit {
		if audit.State == "quarantined" {
			t.Fatalf("manifest-backed preseed was quarantined: %#v", flight.audit)
		}
	}
	evidence := flight.evidence()
	presented := evidence["presented"].([]map[string]string)
	for _, item := range presented {
		if item["basis"] != "versioned-preseeded-coding-policy" {
			t.Fatalf("preseed provenance disappeared: %#v", presented)
		}
	}

	// Startup is idempotent: it reconfirms the same versioned facts rather than
	// creating a second pack.
	execution.ensurePreseededLessons(t.Context(), scope)
	again := execution.loadPreventiveLessons(t.Context(), scope)
	if again.considered != len(preseededPreventiveLessons) {
		t.Fatalf("second seed duplicated memory: %#v", again)
	}
	context := again.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(context) != 1 || !strings.Contains(context[0].ContentRedacted,
		"Current requirements and verification remain authoritative") {
		t.Fatalf("preseed context lost advisory boundary: %#v", context)
	}
	if context[0].Path != "verified-preventive-constraints/implementation" {
		t.Fatalf("memory exposure surface was not recorded in context: %#v", context)
	}
	if items := again.contextItemsForSurface(memorySurfaceIndependent, scope.requirement); len(items) != 0 {
		t.Fatalf("independent verification inherited synthesis memory: %#v", items)
	}
	if policy := llmMemoryPolicies[memorySurfaceIndependent]; !policy.PreserveIndependence {
		t.Fatalf("independent surface does not state its isolation invariant: %#v", policy)
	}
	if evidence := llmMemoryPolicyEvidence(); evidence["routing"]["inject"] != false ||
		evidence["repair"]["inject"] != true {
		t.Fatalf("memory surface policy evidence = %#v", evidence)
	}
}

func TestPreventiveLessonsAreRerankedForTheRepairSurface(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "render a report"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceRepair,
		"atom-complexity requires benchmarks for sorting growth")
	if len(items) != 1 || items[0].Path != "verified-preventive-constraints/repair" {
		t.Fatalf("repair memory surface = %#v", items)
	}
	if !strings.Contains(items[0].ContentRedacted, "opaque library work such as sorting") {
		t.Fatalf("repair did not rerank complexity memory against the active gate: %s",
			items[0].ContentRedacted)
	}
}

func TestPreseededExecutionLessonsReachRelevantImplementationStages(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "write a multi-file command-line program with a runner that returns errors"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("implementation memory context = %#v", items)
	}
	for _, wanted := range []string{
		"exact planned file path",
		"never discard an error returned by the program runner",
	} {
		if !strings.Contains(items[0].ContentRedacted, wanted) {
			t.Fatalf("relevant preseed %q was omitted:\n%s", wanted, items[0].ContentRedacted)
		}
	}
}

func TestSimpleNumericTaskIsNotBiasedTowardMultiFileDecomposition(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "compute the nth Fibonacci number by repeated squaring"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfacePlanning, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("planning memory context = %#v", items)
	}
	if strings.Contains(items[0].ContentRedacted, "planned multi-file program") {
		t.Fatalf("simple task inherited multi-file construction bias:\n%s", items[0].ContentRedacted)
	}
	if !strings.Contains(items[0].ContentRedacted, "unbounded mathematical result") {
		t.Fatalf("numeric safety was lost while removing decomposition bias:\n%s", items[0].ContentRedacted)
	}
}

func TestConstrainedArgvTaskGetsSearchMemoryWithoutInventedInputReader(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "Write a command-line program that counts arrangements with no two pieces attacking; N is its first command-line argument."
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfacePlanning, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("planning memory context = %#v", items)
	}
	context := items[0].ContentRedacted
	if !strings.Contains(context, "Constrained enumeration may have an exponential state space") {
		t.Fatalf("constraint-search memory was omitted:\n%s", context)
	}
	if strings.Contains(context, "explicit reader and writer capabilities") {
		t.Fatalf("argv-only task inherited stdin-reader advice:\n%s", context)
	}
	for _, forbidden := range []string{"benchmark", "resource limit", "generate assignments"} {
		if strings.Contains(strings.ToLower(context), forbidden) {
			t.Fatalf("planning inherited implementation-only %q advice:\n%s", forbidden, context)
		}
	}
}

func TestCheckedArithmeticPreseedRanksIntoNumericImplementationContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "compute the integer mean and maximum of command-line arguments"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"integer or exact rational arithmetic") {
		t.Fatalf("numeric task omitted checked-arithmetic memory: %#v", items)
	}
}

func TestCheckedArithmeticPreseedRanksIntoExactRationalContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "solve a linear system exactly from integer coefficients without floating point"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"integer or exact rational arithmetic") {
		t.Fatalf("exact arithmetic omitted numeric-safety memory: %#v", items)
	}
}

func TestCheckedArithmeticPreseedNormalizesTotalsAndAggregates(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "return per-name totals and the overall total from entries"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"integer or exact rational arithmetic") {
		t.Fatalf("total/aggregate vocabulary omitted arithmetic memory: %#v", items)
	}
}

func TestCheckedArithmeticPreseedCarriesSignedMultiplicationQuadrants(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "evaluate integer arithmetic primitives including multiplication"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"negative-by-negative") || !strings.Contains(items[0].ContentRedacted,
		"MinInt multiplied by -1") {
		t.Fatalf("signed multiplication guidance was omitted: %#v", items)
	}
}

func TestCheckedArithmeticPreseedReachesUnboundedSequenceConstruction(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "compute the nth Fibonacci number by repeated squaring"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 ||
		!strings.Contains(items[0].ContentRedacted, "unbounded mathematical result") ||
		!strings.Contains(items[0].ContentRedacted, "arbitrary precision") {
		t.Fatalf("unbounded sequence omitted numeric-domain guidance: %#v", items)
	}
}

func TestAutomataPreseedReachesRelevantConstruction(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "compile a pattern to an NFA and DFA with subset construction and epsilon closure"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 ||
		!strings.Contains(items[0].ContentRedacted, "canonicalize each NFA-state subset") ||
		!strings.Contains(items[0].ContentRedacted, "empty-language and empty-string") {
		t.Fatalf("automata construction guidance was omitted: %#v", items)
	}
}

func TestPersistentStatePreseedReachesVersionedConstruction(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "maintain a persistent immutable map where each set creates a version and get reads any earlier version"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 ||
		!strings.Contains(items[0].ContentRedacted, "first update must produce version 1") ||
		!strings.Contains(items[0].ContentRedacted, "cross-version isolation") {
		t.Fatalf("persistent-state construction guidance was omitted: %#v", items)
	}
	if strings.Contains(items[0].ContentRedacted, "multiple equivalent representations") {
		t.Fatalf("generic map wording admitted unrelated equivalence guidance:\n%s", items[0].ContentRedacted)
	}
}

func TestOrdinaryMapDoesNotReceivePersistentStatePreseed(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "store string keys and integer values in a mutable map"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 0 && strings.Contains(items[0].ContentRedacted, "cross-version isolation") {
		t.Fatalf("ordinary map inherited persistent-state guidance: %#v", items)
	}
}

func TestProtocolPreseedRanksIntoInterfaceRepairContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceRepair,
		"Less implements heap.Interface. A mutation at the exclusive index boundary survived; strengthen the interface method tests.")
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted, "protocol's caller-guaranteed preconditions") {
		t.Fatalf("protocol-precondition memory was not selected for interface repair: %#v", items)
	}
}

func TestImportShadowingPreseedRanksIntoCompilerRepairContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceRepair,
		`main_test.go: "errors" imported and not used; errors.New undefined (type bytes.Buffer has no method New)`)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted, "instead of shadowing the package") {
		t.Fatalf("import-shadowing memory was not selected for compiler repair: %#v", items)
	}
}

func TestCommandCapabilityInjectionPreseedRanksIntoStreamContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "Build a command runner that reads standard input and writes the result to standard output, with tests."
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"make the testable runner accept explicit reader and writer capabilities") {
		t.Fatalf("command capability-injection memory was not selected: %#v", items)
	}
	if !strings.Contains(items[0].ContentRedacted,
		"do not pass a diagnostic writer that is merely reserved") {
		t.Fatalf("command memory omitted unused-capability constraint: %#v", items)
	}
}

func TestCombinatorialSearchPreseedRanksIntoSATContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "Read a CNF formula and use a SAT solver to decide whether an assignment satisfies it."
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"generate assignments incrementally with early contradiction checks") {
		t.Fatalf("SAT task omitted bounded-search memory: %#v", items)
	}
}

func TestLanguageEvaluationPreseedRanksIntoLispContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "Read a Lisp-like program and evaluate define, if, lambda, lexical closures, and recursion."
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"represent lexical environments and closures explicitly") {
		t.Fatalf("language evaluator omitted semantic construction memory: %#v", items)
	}
	if !strings.Contains(items[0].ContentRedacted,
		"special forms with their own arity and evaluation rules") {
		t.Fatalf("language evaluator memory omitted special-form constraint: %#v", items)
	}
}

func TestLanguageEvaluationPreseedDoesNotPolluteOrdinaryArithmetic(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "sum a list of integers and print the total"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("ordinary arithmetic memory context = %#v", items)
	}
	if strings.Contains(items[0].ContentRedacted,
		"represent lexical environments and closures explicitly") {
		t.Fatalf("language-evaluator memory polluted ordinary arithmetic:\n%s", items[0].ContentRedacted)
	}
}

func TestSpecializedPreseedsDoNotPolluteTextDiffConstruction(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	// The requirement names standard input on purpose: the governed topic
	// gate (preventivePreseedApplicable) admits stream-capability advice
	// only when the task actually has a stream -- an argv-only command
	// must not be handed a fictional input reader.
	scope.requirement = "build a command that reads two blocks of lines from standard input and emits their longest common subsequence diff"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("text-diff memory context = %#v", items)
	}
	content := items[0].ContentRedacted
	for _, unwanted := range []string{
		"integer or exact rational arithmetic",
		"instead of shadowing the package",
		"protocol's caller-guaranteed preconditions",
	} {
		if strings.Contains(content, unwanted) {
			t.Fatalf("unrelated specialized preseed %q polluted text diff:\n%s", unwanted, content)
		}
	}
	if !strings.Contains(content, "explicit reader and writer capabilities") {
		t.Fatalf("relevant command capability memory was lost:\n%s", content)
	}
}

func TestSemanticEquivalencePreseedRanksIntoBindingContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "parse lambda calculus and normalize it with capture-avoiding substitution"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 || !strings.Contains(items[0].ContentRedacted,
		"test the semantic equivalence relation or a deterministic canonical form") {
		t.Fatalf("binding task omitted semantic-equivalence memory: %#v", items)
	}
}

func TestSemanticEquivalencePreseedDoesNotPolluteIntervalQueryContext(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "Write a command-line program that reads from standard input a list of closed integer intervals, one per line as two integers separated by a space, then a line holding a single question mark, then a list of integer queries one per line. For each query print only the number of intervals that contain it, one per line. Print nothing else."
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfaceImplementation, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("interval-query memory context = %#v", items)
	}
	if strings.Contains(items[0].ContentRedacted, "semantic equivalence relation") {
		t.Fatalf("equivalence memory polluted interval query construction:\n%s", items[0].ContentRedacted)
	}
	evidence := flight.evidenceForSurface(memorySurfacePlanning, scope.requirement)
	if evidence["selection_surface"] != "planning" {
		t.Fatalf("surface-specific evidence = %#v", evidence)
	}
	for _, presented := range evidence["presented"].([]map[string]string) {
		if strings.Contains(presented["statement"], "semantic equivalence relation") {
			t.Fatalf("telemetry claimed a filtered lesson was presented: %#v", evidence)
		}
	}
}
