package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPIPE028_DiscoveryFindsNothingInAnAtomOnlyFile is the fixture that
// proves this stage measures something new rather than a second measurement
// of atom-mutation's own claim: a function with nothing to call has no
// wiring to perturb, so it contributes zero composition candidates even
// though it is exactly the shape atom-mutation's own
// discoverASTMutationCandidates would find a live operator candidate in (the
// `<=` in WithinLimit is the same fixture shape
// TestPIPE127_UncompilableMutantDoesNotDeflateAGenuineScore uses as a
// genuinely mutatable atom).
//
// Discrimination: if discoverCompositionMutationCandidates fell back to
// scanning every function rather than only the molecule set
// atomsAndMolecules names, this would find the `<=` and report a false
// composition candidate for code that composes nothing.
func TestPIPE028_DiscoveryFindsNothingInAnAtomOnlyFile(t *testing.T) {
	worktree := t.TempDir()
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func WithinLimit(value, limit int) bool {\n"+
		"\treturn value <= limit\n"+
		"}\n", false)

	functions, err := parseProducedFunctions(worktree, []string{"lib.go"})
	if err != nil {
		t.Fatal(err)
	}
	atoms, molecules := atomsAndMolecules(functions)
	if len(atoms) != 1 || len(molecules) != 0 {
		t.Fatalf("fixture classification drifted: %d atoms, %d molecules "+
			"(want 1 atom, 0 molecules)", len(atoms), len(molecules))
	}

	declared := map[string]bool{"WithinLimit": true}
	byName := map[string]producedFunction{"WithinLimit": functions[0]}
	candidates := discoverCompositionMutationCandidates(
		worktree, "lib.go", changeAttribution{}, molecules, declared, byName)
	if len(candidates) != 0 {
		t.Fatalf("an atom with no calls produced %d composition candidate(s), "+
			"want 0: %+v", len(candidates), candidates)
	}
}

// TestPIPE028_DiscoveryFindsCandidatesInAMolecule is
// TestPIPE028_DiscoveryFindsNothingInAnAtomOnlyFile's positive counterpart: a
// function that composes two declared atoms in a bare-statement sequence
// yields at least a call-drop candidate for each call.
func TestPIPE028_DiscoveryFindsCandidatesInAMolecule(t *testing.T) {
	worktree := t.TempDir()
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func StepA() {}\n\n"+
		"func StepB() {}\n\n"+
		"func Compose() {\n"+
		"\tStepA()\n"+
		"\tStepB()\n"+
		"}\n", false)

	functions, err := parseProducedFunctions(worktree, []string{"lib.go"})
	if err != nil {
		t.Fatal(err)
	}
	_, molecules := atomsAndMolecules(functions)
	if len(molecules) != 1 || molecules[0].Name != "Compose" {
		t.Fatalf("expected exactly one molecule named Compose, got %+v", molecules)
	}

	declared := map[string]bool{}
	byName := map[string]producedFunction{}
	for _, function := range functions {
		declared[function.Name] = true
		byName[function.Name] = function
	}
	candidates := discoverCompositionMutationCandidates(
		worktree, "lib.go", changeAttribution{}, molecules, declared, byName)
	if len(candidates) == 0 {
		t.Fatal("a molecule composing two declared atoms produced zero " +
			"composition candidates")
	}
	var sawDrop bool
	for _, candidate := range candidates {
		if candidate.Kind == compositionMutationCallDrop {
			sawDrop = true
		}
	}
	if !sawDrop {
		t.Errorf("expected at least one call-drop candidate among %+v", candidates)
	}
}

// TestPIPE028_NoMoleculeReportsHonestly covers the fallback the ticket
// requires: a program with no molecule must report that honestly rather than
// being scored as satisfied or silently treated as not-implemented.
func TestPIPE028_NoMoleculeReportsHonestly(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Existing() int {\n\treturn 0\n}\n\n"+
		"func WithinLimit(value, limit int) bool {\n"+
		"\treturn value <= limit\n"+
		"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	outcome := execution.checkMoleculeMutation(t.Context(), worktree, attribution)
	if outcome.Held {
		t.Fatalf("a program with no molecule reported held: %+v", outcome)
	}
	if !outcome.Skipped {
		t.Fatalf("a program with no molecule should skip honestly, got: %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "no molecule") {
		t.Errorf("detail does not say why: %q", outcome.Detail)
	}
}

// TestPIPE028_AnAtomMutantDoesNotSatisfyThisStage is the fixture the ticket
// names explicitly: a file holding only an atom mutant's own target (the
// `<=` in WithinLimit, exactly what atom-mutation's own discoverASTMutation
// Candidates would plant a mutant in) cannot satisfy molecule-mutation --
// there is no molecule for it to compose, so the stage can only skip, never
// hold, no matter how strong that atom's own tests are.
func TestPIPE028_AnAtomMutantDoesNotSatisfyThisStage(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Existing() int {\n\treturn 0\n}\n\n"+
		"func WithinLimit(value, limit int) bool {\n"+
		"\treturn value <= limit\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestWithinLimit(t *testing.T) {\n"+
			"\tif !WithinLimit(5, 5) {\n\t\tt.Fatal(\"5 should be within limit 5\")\n\t}\n"+
			"\tif WithinLimit(6, 5) {\n\t\tt.Fatal(\"6 should not be within limit 5\")\n\t}\n"+
			"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}

	// Sanity: this is a genuine, strong atom-mutation fixture -- the kind
	// atom-mutation's own gate can hold on (mirrors
	// TestPIPE130_TheSameFixtureWithAThoroughTestPassesMutation's shape).
	atomOutcome := execution.checkMutations(t.Context(), worktree, attribution)
	if atomOutcome.Skipped {
		t.Fatalf("expected atom-mutation to find a live candidate in this "+
			"fixture, it skipped instead: %+v", atomOutcome)
	}

	moleculeOutcome := execution.checkMoleculeMutation(t.Context(), worktree, attribution)
	if moleculeOutcome.Held {
		t.Fatalf("an atom-only fixture satisfied molecule-mutation: %+v", moleculeOutcome)
	}
	if !moleculeOutcome.Skipped {
		t.Fatalf("an atom-only fixture should make molecule-mutation skip, "+
			"not fail or hold: %+v", moleculeOutcome)
	}
}

// TestPIPE028_ACompositionMutantKilledByACompositionTestPasses is the first
// of the ticket's two live-suite proofs: Compose's own test asserts both the
// membership and the order of what it calls, so every composition mutant
// this stage can plant against it -- dropping a call, reordering the two
// calls, or substituting one for the other (StepA and StepB share the
// identical zero-argument, zero-result signature) -- is caught.
func TestPIPE028_ACompositionMutantKilledByACompositionTestPasses(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"var order []string\n\n"+
		"func StepA() { order = append(order, \"A\") }\n\n"+
		"func StepB() { order = append(order, \"B\") }\n\n"+
		"func Compose() {\n"+
		"\tStepA()\n"+
		"\tStepB()\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestCompose(t *testing.T) {\n"+
			"\torder = nil\n"+
			"\tCompose()\n"+
			"\tif len(order) != 2 || order[0] != \"A\" || order[1] != \"B\" {\n"+
			"\t\tt.Fatalf(\"wrong order: %v\", order)\n"+
			"\t}\n"+
			"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	outcome := execution.checkMoleculeMutation(t.Context(), worktree, attribution)
	if !outcome.Held {
		t.Fatalf("a composition test that asserts membership and order did "+
			"not hold molecule-mutation: %+v", outcome)
	}
	applied, _ := outcome.Evidence["composition_mutations_applied"].(int)
	caught, _ := outcome.Evidence["composition_mutations_caught"].(int)
	if applied == 0 {
		t.Fatal("no composition mutant was ever applied against this fixture")
	}
	if caught != applied {
		t.Errorf("caught %d of %d applied composition mutants, want all of "+
			"them caught: %+v", caught, applied, outcome.Evidence)
	}

	// The ledger's own tally must agree with the raw counts this check kept
	// independently -- evidence that classify-before-score actually ran
	// over the same population, not a second, disagreeing bookkeeping path.
	distinct, _ := outcome.Evidence["ledger_distinct"].(int)
	distinctCaught, _ := outcome.Evidence["ledger_distinct_caught"].(int)
	if distinct != applied || distinctCaught != caught {
		t.Errorf("ledger tally (distinct=%d, caught=%d) disagrees with the "+
			"raw counts (applied=%d, caught=%d)", distinct, distinctCaught,
			applied, caught)
	}

	// Restored: the mutation loop must never leave a deliberately broken
	// composition on disk.
	confirmComposeRestored(t, worktree)
}

// TestPIPE028_ASurvivingCompositionMutantFailsAndIsNamed is the ticket's
// second live-suite proof: the same molecule as above, this time guarded
// only by a test that checks how many steps ran and never which ones or in
// what order, so every composition mutant this stage plants survives.
func TestPIPE028_ASurvivingCompositionMutantFailsAndIsNamed(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"lib.go": "package lib\n\nfunc Existing() int {\n\treturn 0\n}\n",
	})
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"var order []string\n\n"+
		"func StepA() { order = append(order, \"A\") }\n\n"+
		"func StepB() { order = append(order, \"B\") }\n\n"+
		"func Compose() {\n"+
		"\tStepA()\n"+
		"\tStepB()\n"+
		"}\n", true)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestComposeWeak(t *testing.T) {\n"+
			"\torder = nil\n"+
			"\tCompose()\n"+
			"\tif len(order) == 0 {\n"+
			"\t\tt.Fatal(\"expected at least one step to run\")\n"+
			"\t}\n"+
			"}\n", true)

	attribution := deriveChangeAttribution(t.Context(), worktree, base)
	if !attribution.Established {
		t.Fatal("attribution was not established")
	}

	execution := &AgentExecution{}
	outcome := execution.checkMoleculeMutation(t.Context(), worktree, attribution)
	if outcome.Held {
		t.Fatalf("a test blind to order and membership held molecule-mutation: %+v", outcome)
	}
	if outcome.Skipped {
		t.Fatalf("expected a scored failure, not a skip: %+v", outcome)
	}
	survivors, _ := outcome.Evidence["survivors"].([]string)
	if len(survivors) == 0 {
		t.Fatalf("no surviving composition mutant was named: %+v", outcome.Evidence)
	}
	if !strings.Contains(outcome.Detail, "survivor") {
		t.Errorf("detail does not name the survivors: %q", outcome.Detail)
	}

	confirmComposeRestored(t, worktree)
}

// confirmComposeRestored asserts the mutation loop returned lib.go to
// exactly what the fixture produced, regardless of which composition
// mutants were tried against it.
func confirmComposeRestored(t *testing.T, worktree string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(worktree, "lib.go"))
	if err != nil {
		t.Fatal(err)
	}
	content := string(raw)
	if !strings.Contains(content, "func Compose() {\n\tStepA()\n\tStepB()\n}") {
		t.Errorf("lib.go was not restored to its original composition: %s", content)
	}
}
