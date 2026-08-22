package coordinator

import "testing"

func TestR38DECOMP002_100PercentOnlyWhenEveryDependencyAndBoundaryIsAnswered(t *testing.T) {
	functions := r38decomp001Fixture()
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}

	report, err := MeasureObligationCompleteness(functions, graph, nil)
	if err != nil {
		t.Fatalf("MeasureObligationCompleteness: %v", err)
	}
	if !report.Complete() {
		t.Fatalf("report.Complete() = false, want true: unmapped=%#v", report.Unmapped)
	}
	if report.Percent() != 100 {
		t.Fatalf("report.Percent() = %v, want 100", report.Percent())
	}
	if len(report.Unmapped) != 0 {
		t.Fatalf("len(Unmapped) = %d, want 0: %#v", len(report.Unmapped), report.Unmapped)
	}

	// formatSum -> addValues is a real dependency and formatSum owns a
	// composition unit: it must be Mapped.
	foundMappedDependency := false
	for _, subject := range report.Mapped {
		if subject == dependencySubject("formatSum", "addValues") {
			foundMappedDependency = true
		}
	}
	if !foundMappedDependency {
		t.Fatalf("formatSum->addValues was not reported Mapped: %#v", report.Mapped)
	}

	// main is out of scope: its dependency on formatSum and its own
	// decision boundary must be mechanically Exempted, not silently
	// dropped and not counted as Unmapped.
	foundMainExemptions := 0
	for _, claim := range report.Exempted {
		if claim.Subject.Name == "main->formatSum" || claim.Subject.Name == "main" {
			foundMainExemptions++
			if claim.Kind != ExemptionOutOfScopeDeclaration || claim.Reason == "" {
				t.Fatalf("main's exemption is not mechanically justified: %#v", claim)
			}
		}
	}
	if foundMainExemptions != 2 {
		t.Fatalf("expected main's dependency and boundary to both be exempted, got %d exemptions", foundMainExemptions)
	}
}

func TestR38DECOMP002_UnmappedDependencyDropsBelow100AndIsNamed(t *testing.T) {
	functions := r38decomp001Fixture()
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}

	// Break the guarded line: remove formatSum's composition unit, so its
	// real dependency on addValues has nothing covering it.
	var broken []SemanticUnit
	for _, unit := range graph.Units {
		if unit.ID == compositionUnitID("formatSum") {
			continue
		}
		broken = append(broken, unit)
	}
	brokenGraph := SemanticUnitGraph{Units: broken, Fusions: graph.Fusions}

	report, err := MeasureObligationCompleteness(functions, brokenGraph, nil)
	if err != nil {
		t.Fatalf("MeasureObligationCompleteness: %v", err)
	}
	if report.Complete() {
		t.Fatal("report.Complete() = true after removing the covering composition unit, want false")
	}
	if report.Percent() >= 100 {
		t.Fatalf("report.Percent() = %v, want less than 100", report.Percent())
	}
	want := dependencySubject("formatSum", "addValues")
	found := false
	for _, subject := range report.Unmapped {
		if subject == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("Unmapped does not name the exact missing dependency %+v: %#v", want, report.Unmapped)
	}
}

func TestR38DECOMP002_UnmappedControlBoundaryDropsBelow100AndIsNamed(t *testing.T) {
	functions := r38decomp001Fixture()
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}
	var broken []SemanticUnit
	for _, unit := range graph.Units {
		if unit.ID == controlUnitID("formatSum") {
			continue
		}
		broken = append(broken, unit)
	}
	brokenGraph := SemanticUnitGraph{Units: broken, Fusions: graph.Fusions}

	report, err := MeasureObligationCompleteness(functions, brokenGraph, nil)
	if err != nil {
		t.Fatalf("MeasureObligationCompleteness: %v", err)
	}
	want := boundarySubject("formatSum")
	found := false
	for _, subject := range report.Unmapped {
		if subject == want {
			found = true
		}
	}
	if !found {
		t.Fatalf("Unmapped does not name the exact missing boundary %+v: %#v", want, report.Unmapped)
	}
	if report.Complete() {
		t.Fatal("report.Complete() = true with an unmapped boundary, want false")
	}
}

func TestR38DECOMP002_ExemptionWithoutMechanicalJustificationIsRefused(t *testing.T) {
	functions := r38decomp001Fixture()
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}

	// addValues is genuinely in scope; classifyDeclaration says so. An
	// exemption CLAIMING it is out of scope must be refused rather than
	// counted, even though the caller supplied a kind and a reason.
	_, err = MeasureObligationCompleteness(functions, graph, []ExemptionClaim{
		{Subject: dependencySubject("formatSum", "addValues"),
			Kind: ExemptionOutOfScopeDeclaration, Reason: "trust me"},
	})
	if err == nil {
		t.Fatal("expected an error refusing an exemption that contradicts classifyDeclaration, got nil")
	}

	// An empty reason is refused outright, independent of the kind.
	_, err = MeasureObligationCompleteness(functions, graph, []ExemptionClaim{
		{Subject: boundarySubject("formatSum"), Kind: ExemptionOutOfScopeDeclaration, Reason: ""},
	})
	if err == nil {
		t.Fatal("expected an error refusing an exemption with an empty reason, got nil")
	}

	// An unrecognized kind is refused outright.
	_, err = MeasureObligationCompleteness(functions, graph, []ExemptionClaim{
		{Subject: boundarySubject("formatSum"), Kind: ExemptionKind("because-i-said-so"), Reason: "trust me"},
	})
	if err == nil {
		t.Fatal("expected an error refusing an exemption with an unrecognized kind, got nil")
	}

	// A claim naming a declaration this run never produced is refused.
	_, err = MeasureObligationCompleteness(functions, graph, []ExemptionClaim{
		{Subject: boundarySubject("neverProduced"), Kind: ExemptionOutOfScopeDeclaration, Reason: "trust me"},
	})
	if err == nil {
		t.Fatal("expected an error refusing an exemption naming an unproduced declaration, got nil")
	}
}

func TestR38DECOMP002_ValidExplicitExemptionIsAcceptedAndCounted(t *testing.T) {
	// A boundary belonging to test scaffolding is genuinely out of scope,
	// so an explicit claim naming it correctly must be accepted -- the
	// refusal rule targets FALSE claims, not every claim.
	functions := append(append([]producedFunction{}, r38decomp001Fixture()...), producedFunction{
		Name: "TestSomething", File: "math_test.go", IsTest: true, Branches: 1,
	})
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}
	report, err := MeasureObligationCompleteness(functions, graph, []ExemptionClaim{
		{Subject: boundarySubject("TestSomething"), Kind: ExemptionOutOfScopeDeclaration, Reason: "test scaffolding"},
	})
	if err != nil {
		t.Fatalf("MeasureObligationCompleteness: %v", err)
	}
	found := false
	for _, claim := range report.Exempted {
		if claim.Subject == boundarySubject("TestSomething") {
			found = true
		}
	}
	if !found {
		t.Fatalf("the valid explicit exemption was not counted: %#v", report.Exempted)
	}
}

func TestR38DECOMP002_ZeroDependenciesReportsHonestOneHundredPercent(t *testing.T) {
	functions := []producedFunction{
		{Name: "constant", File: "x.go", Parameters: []string{"n int"}, Results: []string{"int"}, Pure: true},
	}
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}
	report, err := MeasureObligationCompleteness(functions, graph, nil)
	if err != nil {
		t.Fatalf("MeasureObligationCompleteness: %v", err)
	}
	if report.Total() != 0 {
		t.Fatalf("report.Total() = %d, want 0: a lone atom declares no dependency and no boundary", report.Total())
	}
	if report.Percent() != 100 {
		t.Fatalf("report.Percent() = %v, want 100 (honest, not a divide-by-zero artifact)", report.Percent())
	}
	if !report.Complete() {
		t.Fatal("report.Complete() = false for a graph with nothing to map, want true")
	}
}
