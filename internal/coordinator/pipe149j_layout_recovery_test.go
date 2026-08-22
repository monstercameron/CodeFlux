package coordinator

import (
	"reflect"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-149j. A degraded run keeps the abandoned cascade's file layout, which
// is the one thing the structural checks fail a degraded run on. Passes 2, 3,
// 14 and 17 all wrote compiling code into the hardcoded two-file default and
// all failed "at least 4 packages" by construction.

func executionNode(id string, order uint32, path string, state planning.NodeState) planning.Node {
	return planning.Node{
		ID: id, Phase: planning.PhaseExecution, State: state,
		Execution: &planning.ExecutionSpecification{ID: id, Order: order, Path: path},
	}
}

// The layout pass 1's accepted decomposition actually declared, shuffled, so
// the test proves declaration order is restored rather than input order kept.
func TestPIPE149j_TheAcceptedLayoutIsRecoveredInDeclarationOrder(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		executionNode("execution-store-r7", 2, "store/store.go", planning.NodeAccepted),
		executionNode("execution-main-r7", 5, "main.go", planning.NodeAccepted),
		executionNode("execution-domain-r7", 1, "domain/account.go", planning.NodeAccepted),
		executionNode("execution-web-r7", 3, "web/handler.go", planning.NodeAccepted),
		executionNode("execution-app-r7", 4, "app/run.go", planning.NodeAccepted),
	}}
	want := []string{"domain/account.go", "store/store.go", "web/handler.go", "app/run.go", "main.go"}
	if got := executionLayoutFromGraph(graph); !reflect.DeepEqual(got, want) {
		t.Fatalf("layout = %v, want %v", got, want)
	}
}

// Only ACCEPTED units contribute: a proposed or invalidated unit is a layout
// the cascade did not commit to.
func TestPIPE149j_OnlyAcceptedUnitsContribute(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		executionNode("execution-domain-r7", 1, "domain/account.go", planning.NodeAccepted),
		executionNode("execution-ghost-r7", 2, "ghost/ghost.go", planning.NodeInvalidated),
		executionNode("execution-maybe-r7", 3, "maybe/maybe.go", planning.NodeProposed),
		// Non-execution phases never contribute, whatever they carry.
		{ID: "if-inventory-r4", Phase: planning.PhaseInterface, State: planning.NodeAccepted},
	}}
	if got := executionLayoutFromGraph(graph); !reflect.DeepEqual(got, []string{"domain/account.go"}) {
		t.Fatalf("layout = %v, want only the accepted execution unit", got)
	}
}

func TestPIPE149j_DuplicateAndEmptyPathsAreDropped(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		executionNode("execution-a-r7", 1, "domain/account.go", planning.NodeAccepted),
		executionNode("execution-b-r7", 2, "Domain/Account.go", planning.NodeAccepted),
		executionNode("execution-c-r7", 3, "  ", planning.NodeAccepted),
	}}
	if got := executionLayoutFromGraph(graph); len(got) != 1 {
		t.Fatalf("layout = %v, want the one distinct path", got)
	}
}

// A graph whose cascade never reached execution yields nothing, so the
// caller's two-file default stands exactly as before.
func TestPIPE149j_AGraphWithoutExecutionYieldsNothing(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: "if-inventory-r4", Phase: planning.PhaseInterface, State: planning.NodeAccepted},
	}}
	if got := executionLayoutFromGraph(graph); len(got) != 0 {
		t.Fatalf("layout = %v, want none", got)
	}
}

// The recovered layout must flow through the same step builder the parser's
// files do, and the degradation note must say the layout was recovered — the
// run's evidence has to distinguish this from the hardcoded default.
func TestPIPE149j_TheDegradationBranchUsesTheRecoveredLayout(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")
	recover := strings.Index(source, "execution.recoverAbandonedCascadeLayout(ctx, scope, runID)")
	if recover < 0 {
		t.Fatal("the degradation branch no longer recovers the abandoned cascade's layout")
	}
	if !strings.Contains(source, "agentPlanStepsForFiles(scope.worktree, scope.requirement, layout)") {
		t.Fatal("the recovered layout must go through agentPlanStepsForFiles, the same " +
			"builder the parser's own files use")
	}
	if !strings.Contains(source, "recovered from the abandoned cascade's accepted execution decomposition") {
		t.Fatal("the planning note must say the layout was recovered")
	}
	degradation := strings.Index(source, `if cascadeDegradation != "" {`)
	if degradation < 0 || recover < degradation {
		t.Fatal("layout recovery must happen inside the degradation branch only; an " +
			"undegraded run must never take it")
	}
}

// PIPE-149j second half: when the cascade left no execution decomposition, the
// requirement's own structure prose selects the layout. Pass 23 printed the
// exact eleven-line transcript and survived every hostile input, then failed
// "at least 4 packages and it is in 1" -- a layout hardcoded before any model
// ran, for a requirement that says its packages in prose.

func bandRequirementFixture() string {
	return "Write a program in the module codeflux.test/workspace. The layout is yours. " +
		"One package, which must be pure, it holds the account state machine. " +
		"One package holds accounts and sessions. The routing layer serves POST /signup, " +
		"POST /verify, POST /login, GET /me and POST /logout. Package store is a real " +
		"SQLite database opened through database/sql.\n\n" +
		acceptanceOpen + "\nexpected:\n201 pending\n>>>\n"
}

func TestPIPE149j_TheBandRequirementYieldsALayeredLayout(t *testing.T) {
	layout := layoutFromRequirementStructure(bandRequirementFixture())
	want := []string{
		"domain/domain.go", "domain/domain_test.go",
		"store/store.go", "store/store_test.go",
		"web/web.go", "web/web_test.go",
		"app/app.go", "app/app_test.go",
		"main.go", "main_test.go",
	}
	if !reflect.DeepEqual(layout, want) {
		t.Fatalf("layout = %v, want %v", layout, want)
	}
	// Five packages, of which domain is the pure candidate: satisfies the
	// band's minPackages 4 / purePackages 1 shape STRUCTURALLY; whether the
	// written code honors it stays the checks' judgement.
	if len(layout) < 8 {
		t.Fatal("a band requirement must yield at least four packages")
	}
}

// A requirement without multi-package language keeps the old default exactly.
func TestPIPE149j_ASimpleRequirementYieldsNothing(t *testing.T) {
	for name, requirement := range map[string]string{
		"fixed line":     "Write a command-line program whose main function prints exactly this one line: Hello",
		"single package": "Write a Go package that sums numbers from stdin.",
	} {
		if got := layoutFromRequirementStructure(requirement); got != nil {
			t.Fatalf("%s: layout = %v, want nil so the old default stands", name, got)
		}
	}
}

// Acceptance bytes are not structure prose: a transcript mentioning packages
// or routes must not manufacture a layout.
func TestPIPE149j_TheAcceptanceBlockIsNotVocabulary(t *testing.T) {
	requirement := "Print one line.\n" + acceptanceOpen +
		"\npackage package pure sqlite http routing layer post / database\n>>>\n"
	if got := layoutFromRequirementStructure(requirement); got != nil {
		t.Fatalf("layout = %v, want nil: acceptance bytes selected it", got)
	}
}

// The prose layout is a second resort only: a recovered cascade layout wins.
func TestPIPE149j_TheCascadeLayoutOutranksProse(t *testing.T) {
	source := readCoordinatorSource(t, "agent_execution.go")
	recover := strings.Index(source, "execution.recoverAbandonedCascadeLayout(ctx, scope, runID)")
	prose := strings.Index(source, "layoutFromRequirementStructure(scope.requirement)")
	if recover < 0 || prose < 0 {
		t.Fatal("both layout sources must be wired into the degradation branch")
	}
	if prose < recover {
		t.Fatal("the requirement-prose layout must be the fallback, not the first choice: " +
			"the cascade's own accepted decomposition is the better authority")
	}
	if !strings.Contains(source, "derived from the requirement's own package structure prose") {
		t.Fatal("the planning note must say which authority chose the layout")
	}
}
