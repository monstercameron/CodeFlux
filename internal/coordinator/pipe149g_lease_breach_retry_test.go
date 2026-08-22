package coordinator

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// PIPE-149g. A repair that writes outside its lease is refused and retried,
// not turned into the end of the cascade.

func TestPIPE149g_TheLeaseBreachIsIdentifiable(t *testing.T) {
	wrapped := fmt.Errorf("stage planning repair patch scope: %w %q",
		errPlanningRepairUnscheduledArtifact, "relation-login-status-objective")
	if !errors.Is(wrapped, errPlanningRepairUnscheduledArtifact) {
		t.Fatal("the lease breach must survive wrapping, or the runner cannot classify it")
	}
	if !strings.Contains(wrapped.Error(), "relation-login-status-objective") {
		t.Fatalf("the diagnostic must name the artifact so the retry is actionable, got %q", wrapped)
	}
	// The distinct sentinel must not swallow the other scope outcome.
	if errors.Is(errPlanningRepairNoObservableChange, errPlanningRepairUnscheduledArtifact) {
		t.Fatal("no-observable-change and lease breach are different facts and must stay distinguishable")
	}
}

// The refusal itself must not have been softened: the scope observer still
// fails, because a lease that admits collateral mutation is decorative.
func TestPIPE149g_TheScopeCheckStillRefuses(t *testing.T) {
	source, err := parser.ParseFile(token.NewFileSet(),
		"transactional_planning_scope.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	ast.Inspect(source, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		selector, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || selector.Sel.Name != "Errorf" {
			return true
		}
		literal, ok := call.Args[0].(*ast.BasicLit)
		if !ok || !strings.Contains(literal.Value, "%w %q") {
			return true
		}
		for _, argument := range call.Args[1:] {
			if identifier, ok := argument.(*ast.Ident); ok &&
				identifier.Name == "errPlanningRepairUnscheduledArtifact" {
				found = true
			}
		}
		return true
	})
	if !found {
		t.Fatal("observePlanningRepairScope no longer returns the lease-breach sentinel; " +
			"the check must keep refusing the patch, only its classification moved")
	}
}

// The runner must classify the breach as a retry rather than letting it reach
// the cascade loop as a hard phase error, which is what ended the run.
func TestPIPE149g_TheRunnerRetriesTheLeaseBreach(t *testing.T) {
	source, err := parser.ParseFile(token.NewFileSet(),
		"transactional_planning_runner.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	guarded, retried := false, false
	ast.Inspect(source, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if ok {
			if selector, isSelector := call.Fun.(*ast.SelectorExpr); isSelector &&
				selector.Sel.Name == "Is" && len(call.Args) == 2 {
				if identifier, isIdent := call.Args[1].(*ast.Ident); isIdent &&
					identifier.Name == "errPlanningRepairUnscheduledArtifact" {
					guarded = true
				}
			}
		}
		if composite, isComposite := node.(*ast.CompositeLit); isComposite {
			if identifier, isIdent := composite.Type.(*ast.Ident); isIdent &&
				identifier.Name == "adaptivePlanningRetryError" && guarded {
				retried = true
			}
		}
		return true
	})
	if !guarded {
		t.Fatal("finishCanonicalPlanningRepairTurn does not test for the lease breach, " +
			"so it still travels as an anonymous hard error and ends the cascade")
	}
	if !retried {
		t.Fatal("the lease breach is recognised but not converted into an " +
			"adaptivePlanningRetryError, so the cascade still stops on it")
	}
}
