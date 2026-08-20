package coordinator

import (
	"strings"
	"testing"
)

// P0: classifier atom = verifier atom = schema atom = registry candidate.
//
// The divergence these tests used to pin is now closed by construction:
// classifyDeclaration answers the classifier, schema, and registry questions
// with one call, so the only comparison left is against the verifier, which is
// a fact the run establishes rather than a predicate anything can re-decide.
//
// The first test below is the inversion of the one that stood here before. It
// asserted that an impure caller was a registry candidate the classifier
// refused, and it passed, and it was describing the defect. It now asserts the
// opposite, so a change that reintroduces a second opinion fails here.

// TestTheClassifierAndTheRegistryCannotDisagree walks the shapes that used to
// split the two notions apart and requires all of them to agree now.
//
// The impure caller is the one that mattered in practice: ladder rung 14
// produced five declarations, registered three as molecules and zero as atoms,
// and reported the difference as five registry gaps.
func TestTheClassifierAndTheRegistryCannotDisagree(t *testing.T) {
	shapes := []struct {
		name     string
		function producedFunction
	}{
		{"impure caller", producedFunction{
			Name: "emit", File: "main.go",
			Calls: []string{"fmt.Fprintln"}, Pure: false,
		}},
		{"error-only leaf", producedFunction{
			Name: "writeProbe", File: "main.go",
			Parameters: []string{"output io.Writer"},
			Results:    []string{"error"}, ReturnsError: true,
		}},
		{"pure leaf", producedFunction{
			Name: "total", File: "main.go",
			Parameters: []string{"values []int"},
			Results:    []string{"int"}, Pure: true,
		}},
		{"parameterless leaf", producedFunction{
			Name: "now", File: "main.go",
			Results: []string{"time.Time"}, Pure: true,
		}},
	}
	for _, shape := range shapes {
		t.Run(shape.name, func(t *testing.T) {
			role := classifyDeclaration(shape.function)
			if role.Registrable != needsRegistrableSemanticContract(shape.function) {
				t.Fatal("the registry predicate no longer agrees with the classification")
			}
			classifier, schema, registry := atomIdentityMembership(shape.function)
			if classifier != registry || classifier != schema {
				t.Fatalf("classifier=%t schema=%t registry=%t; the three must be one answer",
					classifier, schema, registry)
			}
			closure := computeAtomIdentityClosure(
				map[string]producedFunction{shape.function.Name: shape.function}, nil, nil)
			if !closure.Closed() {
				t.Fatalf("the three predicate notions diverged: %s", closure.Detail())
			}
		})
	}
}

// TestAnInScopeRefusalAlwaysCarriesItsReason.
//
// A refusal without a reason is the bare `continue` that made "0 atoms
// registered" indistinguishable from "no atoms produced". The reason is the
// whole repair, so its absence is a failure.
func TestAnInScopeRefusalAlwaysCarriesItsReason(t *testing.T) {
	refusable := []producedFunction{
		{Name: "shout", File: "main.go", Results: []string{"string"}, Pure: true},
		{Name: "sink", File: "main.go", Parameters: []string{"v int"}},
		{Name: "flush", File: "main.go", Parameters: []string{"w io.Writer"},
			Results: []string{"error"}, ReturnsError: true},
		{Name: "readClock", File: "main.go", Parameters: []string{"z string"},
			Results: []string{"int"}, Pure: false},
	}
	for _, function := range refusable {
		role := classifyDeclaration(function)
		if !role.InScope() {
			t.Fatalf("%s was excluded outright; this test needs an in-scope refusal", function.Name)
		}
		if role.Registrable {
			t.Fatalf("%s was admitted; this test needs a refusal", function.Name)
		}
		if strings.TrimSpace(role.Refusal) == "" {
			t.Fatalf("%s was refused with no reason recorded", function.Name)
		}
	}
	refusals := registrableDeclarationRefusals(map[string]producedFunction{
		"shout": refusable[0],
	})
	if refusals["shout"] == "" {
		t.Fatal("the refusal map dropped an in-scope refusal")
	}
}

// TestExcludedDeclarationsAreNotRefusals separates the two facts that rung 14
// conflated. `main` is not a registry gap, not a refusal, and not a
// divergence: nothing was ever going to register it.
func TestExcludedDeclarationsAreNotRefusals(t *testing.T) {
	for _, name := range []string{"main", "init"} {
		role := classifyDeclaration(producedFunction{Name: name, File: "main.go"})
		if role.InScope() {
			t.Fatalf("%s is in scope; it must be excluded from every notion", name)
		}
		if role.Refusal != "" {
			t.Fatalf("%s carries a refusal reason, which reads as a repairable gap", name)
		}
		if role.Excluded == "" {
			t.Fatalf("%s is excluded with no reason recorded", name)
		}
	}
	excluded := map[string]producedFunction{"main": {Name: "main", File: "main.go"}}
	if len(registrableDeclarationRefusals(excluded)) != 0 {
		t.Fatal("an excluded declaration was reported as a registry refusal")
	}
	closure := computeAtomIdentityClosure(excluded, nil, nil)
	if closure.Considered != 0 {
		t.Fatalf("considered = %d, want main excluded from the comparison",
			closure.Considered)
	}
}

// TestTheVerifierIsStillComparedAndCanStillDissent.
//
// This is the divergence worth keeping: a declaration the registry admits that
// no test proved. It is the row that poisons a later run's reuse, and it is
// the one the closure exists to find now that the other three cannot differ.
func TestTheVerifierIsStillComparedAndCanStillDissent(t *testing.T) {
	atom := producedFunction{
		Name: "total", File: "main.go",
		Parameters: []string{"values []int"},
		Results:    []string{"int"}, Pure: true,
	}
	closure := computeAtomIdentityClosure(
		map[string]producedFunction{"total": atom},
		map[string]bool{"total": false},
		map[string]bool{"total": true},
	)
	if closure.Closed() {
		t.Fatal("an unverified atom agreed with the other notions")
	}
	if !strings.Contains(closure.Detail(), "verifier") {
		t.Fatalf("detail = %q, want the verifier named as the dissenter", closure.Detail())
	}
	if !strings.Contains(closure.Detail(), "total") {
		t.Fatalf("detail = %q, want it to name the declaration", closure.Detail())
	}
}

// TestAnUnestablishedNotionIsNotADisagreement. A nil verified set means the
// run did not establish that notion; counting absence as exclusion would
// report every function as divergent on a run that skipped verification.
func TestAnUnestablishedNotionIsNotADisagreement(t *testing.T) {
	atom := producedFunction{
		Name: "total", File: "main.go",
		Parameters: []string{"values []int"},
		Results:    []string{"int"}, Pure: true,
	}
	closure := computeAtomIdentityClosure(
		map[string]producedFunction{"total": atom}, nil, nil)
	if !closure.Closed() {
		t.Fatalf("an unestablished notion was counted as a disagreement: %s",
			closure.Detail())
	}
	if closure.Considered != 1 {
		t.Fatalf("considered = %d, want 1", closure.Considered)
	}
}
