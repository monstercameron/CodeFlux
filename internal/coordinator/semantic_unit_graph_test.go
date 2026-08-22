package coordinator

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// r38decomp001Fixture builds a small, deterministic produced-declaration set
// covering every semantic-unit kind:
//
//   - addValues: an atom, bound to exactly one planned unit (no fusion).
//   - formatSum: a molecule that calls addValues, takes a decision
//     (Branches > 0, so it also owns a control unit), and is bound to THREE
//     planned units -- the fusion case.
//   - main: excluded by classifyDeclaration, so its own dependency on
//     formatSum and its own decision boundary are never counted as unmapped.
func r38decomp001Fixture() []producedFunction {
	return []producedFunction{
		{
			Name: "addValues", File: "math.go",
			Parameters: []string{"a int", "b int"}, Results: []string{"int"},
			Pure: true, PlanningBehaviorUnitIDs: []string{"bu-0"},
		},
		{
			Name: "formatSum", File: "math.go",
			Parameters: []string{"a int"}, Results: []string{"string"},
			Pure: true, Calls: []string{"addValues"}, Branches: 1,
			PlanningBehaviorUnitIDs: []string{"bu-2", "bu-1", "bu-1", "bu-3"},
		},
		{
			Name: "main", File: "main.go",
			Calls: []string{"formatSum"}, Branches: 2,
		},
	}
}

func TestR38DECOMP001_AllSixUnitKindsPresentInOneGraph(t *testing.T) {
	registrations := []registrationRecord{
		{Name: "addValues", Registered: true, AtomID: "atom-1"},
		{Name: "formatSum", Registered: false, SkipReason: "documentation missing"},
	}
	recalls := map[string]recallDecision{
		"addValues":    {Decision: "write", Justification: "no match"},
		"legacyHelper": {Decision: "reuse", MatchedFunction: "legacyHelper", ContractHash: "abc"},
	}

	graph, err := BuildSemanticUnitGraph(r38decomp001Fixture(), registrations, recalls)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}

	counts := graph.UnitCount()
	for _, kind := range AllUnitKinds() {
		if counts[kind] == 0 {
			t.Errorf("UnitCount()[%q] = 0, want at least one unit of every kind (got %#v)", kind, counts)
		}
	}

	if _, ok := graph.FindUnit(atomUnitID("addValues")); !ok {
		t.Error("atom unit for addValues is missing")
	}
	molecule, ok := graph.FindUnit(moleculeUnitID("formatSum"))
	if !ok {
		t.Fatal("molecule unit for formatSum is missing")
	}
	if !containsUnitID(molecule.DependsOn, atomUnitID("addValues")) {
		t.Errorf("formatSum's molecule unit does not depend on addValues's atom unit: %v", molecule.DependsOn)
	}
	composition, ok := graph.FindUnit(compositionUnitID("formatSum"))
	if !ok {
		t.Fatal("composition unit for formatSum is missing")
	}
	if !containsUnitID(composition.DependsOn, moleculeUnitID("formatSum")) ||
		!containsUnitID(composition.DependsOn, atomUnitID("addValues")) {
		t.Errorf("composition unit does not depend on both its own molecule and the part it composes: %v", composition.DependsOn)
	}
	if _, ok := graph.FindUnit(controlUnitID("formatSum")); !ok {
		t.Error("control unit for formatSum is missing even though it takes a decision")
	}
	if _, ok := graph.FindUnit(registrationUnitID("addValues")); !ok {
		t.Error("registration unit for addValues is missing")
	}
	if _, ok := graph.FindUnit(registrationUnitID("formatSum")); !ok {
		t.Error("registration unit for formatSum (refused) is missing")
	}
	if _, ok := graph.FindUnit(reuseUnitID("addValues")); !ok {
		t.Error("reuse unit for the write decision is missing")
	}
	if _, ok := graph.FindUnit(reuseUnitID("legacyHelper")); !ok {
		t.Error("reuse unit for the reuse decision is missing")
	}

	// main is excluded by classifyDeclaration: it must not receive an atom,
	// molecule, composition, or control unit of its own.
	if _, ok := graph.FindUnit(atomUnitID("main")); ok {
		t.Error("main received an atom unit; classifyDeclaration excludes it")
	}
	if _, ok := graph.FindUnit(controlUnitID("main")); ok {
		t.Error("main received a control unit; classifyDeclaration excludes it")
	}
}

func TestR38DECOMP001_FusionRecordedAndDownstreamCountReflectsIt(t *testing.T) {
	graph, err := BuildSemanticUnitGraph(r38decomp001Fixture(), nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}

	if len(graph.Fusions) != 1 {
		t.Fatalf("len(Fusions) = %d, want exactly 1 fusion record, got %#v", len(graph.Fusions), graph.Fusions)
	}
	fusion := graph.Fusions[0]
	if fusion.DeclarationName != "formatSum" {
		t.Fatalf("fusion.DeclarationName = %q, want formatSum", fusion.DeclarationName)
	}
	if fusion.UnitID != moleculeUnitID("formatSum") {
		t.Fatalf("fusion.UnitID = %q, want the molecule unit id", fusion.UnitID)
	}
	// The three raw markers included a duplicate ("bu-1" twice); the fusion
	// record must be deduplicated and sorted, not a raw echo of the source.
	want := []string{"bu-1", "bu-2", "bu-3"}
	if !equalStringSlices(fusion.PlannedUnitIDs, want) {
		t.Fatalf("fusion.PlannedUnitIDs = %v, want %v", fusion.PlannedUnitIDs, want)
	}

	// The declaration that fused three planned units still contributes
	// EXACTLY ONE molecule unit -- the downstream count that "reflects the
	// fusion rather than over-counting" R38-DECOMP-001 asks for.
	moleculeUnits := graph.UnitsByKind(UnitKindMolecule)
	if len(moleculeUnits) != 1 {
		t.Fatalf("UnitsByKind(molecule) = %d units, want exactly 1 (one declaration, not three)", len(moleculeUnits))
	}

	// addValues bound only one planned unit and must not appear as a fusion.
	for _, fusion := range graph.Fusions {
		if fusion.DeclarationName == "addValues" {
			t.Fatalf("addValues bound only one planned unit and must not be recorded as a fusion: %#v", fusion)
		}
	}
}

func TestR38DECOMP001_ZeroPlannedUnitsIsNotAFusion(t *testing.T) {
	functions := []producedFunction{
		{Name: "quiet", File: "x.go", Parameters: []string{"n int"}, Results: []string{"int"}, Pure: true},
	}
	graph, err := BuildSemanticUnitGraph(functions, nil, nil)
	if err != nil {
		t.Fatalf("BuildSemanticUnitGraph: %v", err)
	}
	if len(graph.Fusions) != 0 {
		t.Fatalf("a declaration with no planned-unit markers must not be recorded as a fusion, got %#v", graph.Fusions)
	}
}

// TestR38DECOMP001_OnlyOneAuthoritativeGraphStructureExists is the
// source-level assertion R38-DECOMP-001's Verify requires: a reader must be
// able to prove, mechanically, that a second parallel "semantic unit graph"
// was not stood up beside this one.
func TestR38DECOMP001_OnlyOneAuthoritativeGraphStructureExists(t *testing.T) {
	root := repositoryRootForTest(t)
	if root == "" {
		t.Fatal("could not locate the repository root (no go.mod found in any parent directory)")
	}
	pattern := regexp.MustCompile(`(?m)^type\s+SemanticUnitGraph\s+struct\b`)

	var matches []string
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			name := entry.Name()
			if name == ".git" || name == "node_modules" || name == ".artifacts" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		if pattern.Match(content) {
			matches = append(matches, path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walking the repository for rival graph structures: %v", err)
	}
	sort.Strings(matches)
	if len(matches) != 1 {
		t.Fatalf("found %d definitions of `type SemanticUnitGraph struct`, want exactly 1 (the "+
			"authoritative one in internal/coordinator/semantic_unit_graph.go); a second parallel "+
			"structure was introduced: %v", len(matches), matches)
	}
	if !strings.HasSuffix(filepath.ToSlash(matches[0]), "internal/coordinator/semantic_unit_graph.go") {
		t.Fatalf("the one SemanticUnitGraph definition lives at %q, not internal/coordinator/semantic_unit_graph.go", matches[0])
	}
}

func containsUnitID(haystack []SemanticUnitID, needle SemanticUnitID) bool {
	for _, id := range haystack {
		if id == needle {
			return true
		}
	}
	return false
}

func equalStringSlices(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if left[i] != right[i] {
			return false
		}
	}
	return true
}
