package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-147m. Registration reachability on a fast-path delivery.
//
// The README's second bet is that reuse compounds. It cannot even start while
// nothing survives to registration, and LAD-002 records that nothing has: no
// run has recalled an atom, and the revisions that were admitted carried blank
// documentation. PIPE-147f introduces a second planning route, which is exactly
// the kind of change that quietly makes registration reachable on one route and
// not the other -- and the route the fast path serves is the one most likely to
// actually reach delivery.
//
// So the property is stated as: registration depends on whether a program was
// PRODUCED, never on how it was PLANNED.

// TestPIPE147m_RegistrationIsGatedOnProductionNotOnPlanningRoute walks the
// source at the call site.
//
// A behavioural test would need a complete run, which the engine suite already
// provides and pays nine minutes for. What that suite cannot catch is the shape
// change: an `if compiledImplementation != nil` wrapped around registration
// would still pass every full-cascade test and silently exclude every fast-path
// delivery, which is the whole of LAD-002 happening again on a new route.
func TestPIPE147m_RegistrationIsGatedOnProductionNotOnPlanningRoute(t *testing.T) {
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "agent_execution.go", nil, 0)
	if err != nil {
		t.Fatalf("parse agent_execution.go: %v", err)
	}

	// Find the if-statement whose body records the two registration stages,
	// then read its condition.
	var condition ast.Expr
	ast.Inspect(file, func(node ast.Node) bool {
		branch, ok := node.(*ast.IfStmt)
		if !ok || branch.Body == nil {
			return true
		}
		registers := false
		ast.Inspect(branch.Body, func(inner ast.Node) bool {
			selector, ok := inner.(*ast.SelectorExpr)
			if ok && selector.Sel.Name == "StageAtomRegistration" {
				registers = true
				return false
			}
			return true
		})
		if !registers {
			return true
		}
		// The innermost such branch is the gate; keep overwriting as the walk
		// descends so an outer wrapper does not masquerade as the condition.
		condition = branch.Cond
		return true
	})
	if condition == nil {
		t.Fatal("no branch guards the registration stages; the call site has moved")
	}
	identifier, ok := condition.(*ast.Ident)
	if !ok {
		t.Fatalf("registration is guarded by a compound condition at %s; it must depend on "+
			"production alone, so that a fast-path delivery registers exactly as a "+
			"full-cascade one does", fileSet.Position(condition.Pos()))
	}
	if identifier.Name != "compiles" {
		t.Fatalf("registration is guarded by %q, want the production gate `compiles`",
			identifier.Name)
	}

	// And nothing on the path reads the planning route.
	body, err := os.ReadFile("agent_stage_registration.go")
	if err != nil {
		t.Fatalf("read the registration stage: %v", err)
	}
	for _, forbidden := range []string{
		"compiledImplementation", "planningProfile", "FastPath",
	} {
		if strings.Contains(string(body), forbidden) {
			t.Fatalf("the registration stage reads %q; registration must not depend on how "+
				"the run was planned", forbidden)
		}
	}
}

// TestPIPE147m_TheFastPathProfileLeavesRegistrationApplicable is the other way
// the reachability could be lost: not by a condition, but by the profile
// declining the stage before the run starts.
func TestPIPE147m_TheFastPathProfileLeavesRegistrationApplicable(t *testing.T) {
	applicable := map[pipeline.Number]bool{}
	for _, stage := range pipeline.ProfileTrivialSurface.ApplicableStages() {
		applicable[stage] = true
	}
	for _, required := range []struct {
		stage pipeline.Number
		why   string
	}{
		{pipeline.StageRecall, "reuse cannot be measured if the fast path never searches"},
		{pipeline.StageAtomRegistration, "nothing survives to be reused later"},
		{pipeline.StageMoleculeRegistration, "composed reuse would never be registered"},
	} {
		if !applicable[required.stage] {
			named, _ := pipeline.StageByNumber(required.stage)
			t.Fatalf("the fast path declines %s: %s", named.Name, required.why)
		}
	}
}

// TestPIPE147m_ADocumentationRevisionWithBlankFieldsIsNotComplete pins the
// failure LAD-002 records, at the level that can actually be asserted here.
//
// The blank-documentation admission is what made the registry useless: rows
// existed, so registration looked like it worked, and nothing in them could
// ever be retrieved. A revision is complete only when every one of the nineteen
// fields carries something.
func TestPIPE147m_ADocumentationRevisionWithBlankFieldsIsNotComplete(t *testing.T) {
	if atomdoc.MaximumFieldCount != 19 {
		t.Fatalf("the schema now declares %d fields; the nineteen this ticket counts have changed "+
			"and the completeness claim needs re-reading", atomdoc.MaximumFieldCount)
	}
	blank := atomdoc.Field{}
	if !blank.IsEmpty() {
		t.Fatal("a zero-valued documentation field does not report itself empty, so a blank " +
			"revision could be admitted as populated")
	}
	populated := atomdoc.Field{Text: "Derives the idempotency key for one payment attempt."}
	if populated.IsEmpty() {
		t.Fatal("a field carrying prose reports itself empty")
	}
	// An explained absence is content; a silent one is not. That distinction is
	// what stops "None" being used as a way to ship a blank field.
	if explained := (atomdoc.Field{None: true, Reason: "this atom performs no effect"}); explained.IsEmpty() {
		t.Fatal("an explained None reports itself empty")
	}
	if silent := (atomdoc.Field{Reason: "written but never marked None"}); !silent.IsEmpty() {
		t.Fatal("a reason with no None and no text was accepted as content")
	}
}
