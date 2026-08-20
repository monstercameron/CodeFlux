package coordinator

import (
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestR39CACHE002_ADeterministicStageVerdictIsReusedForAnIdenticalTree pins
// the attempt loop's stage-evaluation reuse: the same run, tree, verifier,
// and manifest asks the store before the verifier and records what it had to
// compute, so the second identical pass answers from the cache. A volatile
// stage never touches the store, and a failed verdict is recomputed every
// time rather than cached.
func TestR39CACHE002_ADeterministicStageVerdictIsReusedForAnIdenticalTree(t *testing.T) {
	execution, _, taskID, path := mustOpenRunEpisodeFixture(t)
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)

	tree := strings.Repeat("a", 64)
	manifest := json.RawMessage(`{"probe":"r39-cache-002"}`)
	calls := 0
	inner := func(_ context.Context, _ pipeline.Number) (pipeline.State, string, map[string]any) {
		calls++
		return pipeline.StateSatisfied, "computed by the verifier", map[string]any{"computed": true}
	}
	runner := execution.reusableStageRunner(runID, tree, manifest, inner)

	state, detail, _ := runner(context.Background(), pipeline.StageAntiPatterns)
	if state != pipeline.StateSatisfied || detail != "computed by the verifier" || calls != 1 {
		t.Fatalf("first pass state=%v detail=%q calls=%d", state, detail, calls)
	}
	state, detail, evidence := runner(context.Background(), pipeline.StageAntiPatterns)
	if state != pipeline.StateSatisfied || detail != "computed by the verifier" || calls != 1 {
		t.Fatalf("second pass recomputed: state=%v detail=%q calls=%d", state, detail, calls)
	}
	if _, reused := evidence["stage_evaluation_reused"]; !reused {
		t.Fatalf("a reused verdict must say so in evidence: %v", evidence)
	}

	// A volatile stage passes straight through both times.
	volatile := 0
	volatileRunner := execution.reusableStageRunner(runID, tree, manifest,
		func(_ context.Context, _ pipeline.Number) (pipeline.State, string, map[string]any) {
			volatile++
			return pipeline.StateSatisfied, "volatile", nil
		})
	volatileRunner(context.Background(), pipeline.StageAtomFuzz)
	volatileRunner(context.Background(), pipeline.StageAtomFuzz)
	if volatile != 2 {
		t.Fatalf("a volatile-final-only stage was cached: calls=%d", volatile)
	}

	// A failed verdict is never cached: repair rounds exist to change it.
	failures := 0
	failingRunner := execution.reusableStageRunner(runID, strings.Repeat("b", 64), manifest,
		func(_ context.Context, _ pipeline.Number) (pipeline.State, string, map[string]any) {
			failures++
			return pipeline.StateFailed, "still broken", nil
		})
	failingRunner(context.Background(), pipeline.StageAntiPatterns)
	failingRunner(context.Background(), pipeline.StageAntiPatterns)
	if failures != 2 {
		t.Fatalf("a failed verdict was reused: calls=%d", failures)
	}
}

// TestBehaviorUnitMarkersSurviveDirectiveStripping pins the marker parser to
// the raw comment list. CommentGroup.Text deletes directive-style lines, and
// "//codeflux:behavior-unit <id>" is a directive by Go's own rule — parsed
// through Text, every correctly placed marker read as missing and the
// contracts gate failed a candidate that had bound all of them.
func TestBehaviorUnitMarkersSurviveDirectiveStripping(t *testing.T) {
	source := "package main\n\n" +
		"//codeflux:behavior-unit behavior-unit-component-command-domain\n" +
		"// Event identifies a delivered event.\n" +
		"type Event struct{}\n\n" +
		"// run executes the workflow.\n" +
		"//codeflux:behavior-unit behavior-unit-component-output\n" +
		"func run() {}\n"
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, declaration := range file.Decls {
		switch typed := declaration.(type) {
		case *ast.GenDecl:
			found = append(found, planningBehaviorUnitMarkers(typed.Doc)...)
		case *ast.FuncDecl:
			found = append(found, planningBehaviorUnitMarkers(typed.Doc)...)
		}
	}
	if len(found) != 2 ||
		found[0] != "behavior-unit-component-command-domain" ||
		found[1] != "behavior-unit-component-output" {
		t.Fatalf("markers = %v, want both directives found whether the "+
			"directive leads or follows the doc sentence", found)
	}
}
