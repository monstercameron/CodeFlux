package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-149k. A host-derived relation assertion is never a model lease breach.
//
// These are source-level tests on purpose. observePlanningRepairScope takes two
// whole planning graphs and a scheduled surface set, and building a pair that
// differs in exactly one derived assertion means hand-constructing a valid
// six-phase frontier -- a fixture that would test the fixture. The properties
// that actually matter here are structural: which prefix is excused, that it is
// excused unconditionally, and that nothing the model authors joined it.

func scopeSource(t *testing.T) (*ast.File, *token.FileSet) {
	t.Helper()
	fileSet := token.NewFileSet()
	source, err := parser.ParseFile(fileSet,
		"transactional_planning_scope.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	return source, fileSet
}

// The excuse must be the bare prefix test, with no extra conjunct. The two
// closures it replaced were both conditional, and their conditions are exactly
// what left the ordinary repair case failing.
func TestPIPE149k_TheDerivedAssertionExcuseIsUnconditional(t *testing.T) {
	source, _ := scopeSource(t)
	var found *ast.AssignStmt
	ast.Inspect(source, func(node ast.Node) bool {
		assign, ok := node.(*ast.AssignStmt)
		if !ok || len(assign.Lhs) != 1 {
			return true
		}
		identifier, ok := assign.Lhs[0].(*ast.Ident)
		if !ok || identifier.Name != "hostDerivedRelationAssertion" {
			return true
		}
		found = assign
		return false
	})
	if found == nil {
		t.Fatal("hostDerivedRelationAssertion is gone; a derived assertion is refusable again")
	}
	call, ok := found.Rhs[0].(*ast.CallExpr)
	if !ok {
		t.Fatalf("expected a bare HasPrefix call, got %T -- an added conjunct reopens "+
			"the case where the host re-derives an assertion with a changed hash", found.Rhs[0])
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || selector.Sel.Name != "HasPrefix" {
		t.Fatalf("expected strings.HasPrefix, got %v", call.Fun)
	}
	literal, ok := call.Args[1].(*ast.BasicLit)
	if !ok || !strings.Contains(literal.Value, "assert-relation-") {
		t.Fatalf("the excused prefix must be assert-relation-, got %v", call.Args[1])
	}
}

// The narrower predicates must be gone, not merely unused: leaving one in the
// guard would restore the conditional behaviour this ticket removed.
func TestPIPE149k_TheNarrowerClosuresAreGone(t *testing.T) {
	source, _ := scopeSource(t)
	var names []string
	ast.Inspect(source, func(node ast.Node) bool {
		if identifier, ok := node.(*ast.Ident); ok {
			names = append(names, identifier.Name)
		}
		return true
	})
	for _, gone := range []string{"stableDerivedAssertionEnvelope", "scheduledVerificationDerivation"} {
		for _, name := range names {
			if name == gone {
				t.Fatalf("%s still exists; PIPE-149k subsumes it and two rules for one "+
					"fact is how the ordinary case fell between them", gone)
			}
		}
	}
}

// The blast radius. Only this one host-derived family is excused; every
// artifact the model can actually author must still be inside the lease.
func TestPIPE149k_OnlyTheDerivedFamilyIsExcused(t *testing.T) {
	source, _ := scopeSource(t)
	var guard *ast.IfStmt
	ast.Inspect(source, func(node ast.Node) bool {
		statement, ok := node.(*ast.IfStmt)
		if !ok || statement.Cond == nil {
			return true
		}
		binary, ok := statement.Cond.(*ast.BinaryExpr)
		if !ok || binary.Op != token.LOR {
			return true
		}
		ast.Inspect(binary, func(inner ast.Node) bool {
			if identifier, ok := inner.(*ast.Ident); ok &&
				identifier.Name == "hostDerivedRelationAssertion" {
				guard = statement
			}
			return true
		})
		return true
	})
	if guard == nil {
		t.Fatal("hostDerivedRelationAssertion is not part of the scope guard")
	}
	var literals []string
	ast.Inspect(guard.Cond, func(node ast.Node) bool {
		if literal, ok := node.(*ast.BasicLit); ok {
			literals = append(literals, literal.Value)
		}
		return true
	})
	for _, literal := range literals {
		if strings.Contains(literal, "verify-") || strings.Contains(literal, "if-") ||
			strings.Contains(literal, "relation-constraint") {
			t.Fatalf("the scope guard now excuses %s, which the model does author", literal)
		}
	}
}
