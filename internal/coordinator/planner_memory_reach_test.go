package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// Memory must reach every planning phase that asks a model something.
//
// MEASURED, NOT ASSUMED: a real rung-144 database showed the preflight reaching
// exactly one of the three model-bearing phases. Interface carried `Prework`;
// semantics and architecture did not, so the phase that decides what the
// program MEANS and the phase that draws its boundaries both proposed with no
// view of what earlier runs had established about the repository.
//
// Structural rather than behavioural. A behavioural test would need a live
// provider for each phase; what has to hold is simpler and stricter -- every
// phase that builds a ModelInput appends its Prework -- and that is a property
// of the source. Behavior, verification and execution are deterministic
// derivations that call no model, so they are correctly absent.
func TestEveryModelBearingPlanningPhaseReceivesMemory(t *testing.T) {
	const path = "adaptive_planning.go"
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, path, nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}

	// A phase is model-bearing exactly when it constructs an agentloop.ModelInput.
	modelBearing := map[string]bool{}
	carriesPrework := map[string]bool{}
	for _, declaration := range file.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || !strings.HasPrefix(function.Name.Name, "runAdaptivePlanning") {
			continue
		}
		ast.Inspect(function, func(node ast.Node) bool {
			switch typed := node.(type) {
			case *ast.CompositeLit:
				if selector, ok := typed.Type.(*ast.SelectorExpr); ok &&
					selector.Sel.Name == "ModelInput" {
					modelBearing[function.Name.Name] = true
				}
			case *ast.SelectorExpr:
				if typed.Sel.Name == "Prework" {
					carriesPrework[function.Name.Name] = true
				}
			}
			return true
		})
	}
	if len(modelBearing) == 0 {
		t.Fatal("no model-bearing planning phase found; this test is not reading what it thinks it is")
	}
	for name := range modelBearing {
		if !carriesPrework[name] {
			t.Errorf("%s builds a ModelInput and never appends its Prework, so the "+
				"memory preflight does not reach it", name)
		}
	}
	if len(modelBearing) < 3 {
		t.Errorf("found %d model-bearing phases, want at least the three "+
			"(interface, semantics, architecture) the planner actually asks a model", len(modelBearing))
	}
}

// TestUnprovenFindingsAreNotRetrievable pins the OTHER half of the vocabulary
// question, which is a deliberate exclusion rather than a gap.
//
// A real run held 24 artifacts, every one an observation-hypothesis, and
// retrieval produced zero candidates. The fix is NOT to discover hypotheses:
// §31 admits unproven findings for offline research and says they are "not
// shown to working agents", so discovering them would inject exactly the
// unsupported material the tier exists to hold back. A hypothesis becomes
// retrievable by being PROMOTED. This test states that so the next person to
// find zero candidates does not close the gap the wrong way.
func TestUnprovenFindingsAreNotRetrievable(t *testing.T) {
	if domain.MemoryArtifactKindObservationHypothesis.IsValid() != true {
		t.Fatal("the hypothesis kind is not declared, so this test is stale")
	}
	// The grain is what the admissibility axis reads, and navigation is what
	// keeps a hypothesis out of every correctness decision.
	grain := storage.MemoryGrainForKind(domain.MemoryArtifactKindObservationHypothesis).Domain
	if grain != storage.MemoryDomainNavigation {
		t.Fatalf("an observation-hypothesis sits in the %q domain; it must be navigation, "+
			"or an unproven finding could clear a gate about whether a program is right", grain)
	}
}
