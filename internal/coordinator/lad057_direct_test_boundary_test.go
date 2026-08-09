package coordinator

import "testing"

func TestLAD057DirectTestsStopAtObservableBoundaries(t *testing.T) {
	worktree := t.TempDir()
	writeEchoFixture(t, worktree, "cmd/tool/main.go", `package main

func main() { run() }
func run() { commandHelper() }
func commandHelper() {}
`)
	writeEchoFixture(t, worktree, "parser/parser.go", `package parser

func Parse() { parseValue() }
func parseValue() { scanToken() }
func scanToken() {}
`)

	functions, err := parseProducedFunctions(worktree, []string{
		"cmd/tool/main.go", "parser/parser.go",
	})
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]producedFunction, len(functions))
	for _, function := range functions {
		byName[function.Name] = function
	}

	assertScope := func(name string, want bool) {
		t.Helper()
		function, ok := byName[name]
		if !ok {
			t.Fatalf("parsed function %q is missing", name)
		}
		if got := needsOwnTest(function); got != want {
			t.Errorf("needsOwnTest(%s) = %v, want %v", name, got, want)
		}
		if got := needsVerification(function); got != want {
			t.Errorf("needsVerification(%s) = %v, want %v", name, got, want)
		}
	}

	assertScope("main", false)
	assertScope("run", true)
	assertScope("commandHelper", false)
	assertScope("Parse", true)
	assertScope("parseValue", false)
	assertScope("scanToken", false)
}

func TestLAD057UnknownScopeRetainsConservativeObligation(t *testing.T) {
	legacy := producedFunction{Name: "privateHelper", File: "helper.go"}
	if !needsOwnTest(legacy) || !needsVerification(legacy) {
		t.Fatal("a caller without parsed boundary metadata lost its obligation")
	}

	scaffolding := producedFunction{Name: "helper", File: "helper_test.go"}
	if needsOwnTest(scaffolding) || needsVerification(scaffolding) {
		t.Fatal("test scaffolding acquired an obligation")
	}
}

func TestLAD057SynthesizedEdgesStopAtTheSameBoundary(t *testing.T) {
	private := producedFunction{
		Name: "eliminateColumn", Parameters: []string{"int"},
		OwnTestScopeKnown: true,
	}
	if edges := edgesWorthChecking([]producedFunction{private}); len(edges) != 0 {
		t.Fatalf("private helper manufactured adversarial input obligations: %+v", edges)
	}

	boundary := private
	boundary.Name = "run"
	boundary.CommandBoundary = true
	edges := edgesWorthChecking([]producedFunction{boundary})
	if len(edges) != 2 || edges[0].token != "-1" || edges[1].token != "0" {
		t.Fatalf("command boundary lost its signed-integer edges: %+v", edges)
	}
}

func TestLAD057AtomAndMoleculeGatesUseTheSameBoundary(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": `package main
func main() { run() }
func run() { privateMolecule() }
func privateMolecule() { privateAtom() }
func privateAtom() { if true {} }
`,
		"main_test.go": `package main
import "testing"
func TestRun(t *testing.T) { run() }
`,
	})
	cache := newProducedFunctionCache(worktree)
	if outcome := checkAtomTests(worktree, cache); !outcome.Held && !outcome.Skipped {
		t.Fatalf("private atom acquired a direct-test obligation: %s", outcome.Detail)
	}
	if outcome := checkMolecules(worktree, cache); !outcome.Held && !outcome.Skipped {
		t.Fatalf("private molecule acquired a direct-test obligation: %s", outcome.Detail)
	}
	if outcome := checkMoleculeTests(worktree); !outcome.Held && !outcome.Skipped {
		t.Fatalf("molecule-test gate contradicted the boundary scope: %s", outcome.Detail)
	}
	if outcome := checkControlTests(worktree); !outcome.Held && !outcome.Skipped {
		t.Fatalf("control-test gate contradicted the boundary scope: %s", outcome.Detail)
	}
}
