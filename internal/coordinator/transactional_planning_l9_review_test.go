package coordinator

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
)

func TestCanonicalPlanningL9DefersFutureExecutionVocabularyWithoutDroppingMUST(t *testing.T) {
	verification := canonicalPlanningL9PhaseBoundary(planning.PhaseVerification)
	for _, required := range []string{
		"cumulative only through the current verification phase",
		"Confirm a blocking finding only when its repair is expressible",
		"do not demand files, package layout, imports, database drivers, migrations",
		"Keep those MUST requirements in authority",
		"final execution review",
	} {
		if !strings.Contains(verification, required) {
			t.Fatalf("verification L9 boundary omitted %q: %s", required, verification)
		}
	}
	execution := canonicalPlanningL9PhaseBoundary(planning.PhaseExecution)
	for _, required := range []string{"last planning phase", "judge every applicable MUST now", "file/package layout", "persistence technology", "test ownership"} {
		if !strings.Contains(execution, required) {
			t.Fatalf("execution L9 boundary omitted %q: %s", required, execution)
		}
	}
}

func TestCanonicalPlanningL9RequiresEveryScreenedDimension(t *testing.T) {
	dimensions := make([]canonicalPlanningDimensionResult, len(canonicalPlanningReviewDimensions))
	for index, dimension := range canonicalPlanningReviewDimensions {
		dimensions[index] = canonicalPlanningDimensionResult{Dimension: dimension, Screened: true}
	}
	answer := canonicalPlanningReviewAnswer{Verdict: "cleared", Report: "no counterexample survived", Dimensions: dimensions, Findings: []planningReviewFinding{}}
	body, _ := json.Marshal(answer)
	if _, normalized, err := decodeCanonicalPlanningReviewAnswer(string(body)); err != nil || normalized.Verdict != "cleared" {
		t.Fatalf("complete L9 review rejected: normalized=%#v err=%v", normalized, err)
	}
	answer.Dimensions = answer.Dimensions[:len(answer.Dimensions)-1]
	body, _ = json.Marshal(answer)
	if _, _, err := decodeCanonicalPlanningReviewAnswer(string(body)); err == nil {
		t.Fatal("partial L9 dimension pass was accepted")
	}
	answer.Dimensions = dimensions
	answer.Dimensions[0].Screened = false
	body, _ = json.Marshal(answer)
	if _, _, err := decodeCanonicalPlanningReviewAnswer(string(body)); err == nil {
		t.Fatal("unscreened L9 dimension was accepted")
	}
}

func TestCanonicalPlanningL9UsesCompactCurrentPhaseCandidate(t *testing.T) {
	graph := planningScopeGraph(t)
	graph.Nodes = append(graph.Nodes, planning.Node{ID: "obsolete-history", Phase: planning.PhaseInterface, State: planning.NodeInvalidated, Subject: "must-not-reach-l9"})
	projection, err := planningReviewCandidateProjection(graph, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	text := string(projection)
	if !strings.Contains(text, `"accepted_interfaces"`) || strings.Contains(text, "must-not-reach-l9") || strings.Contains(text, `"Nodes"`) {
		t.Fatalf("canonical L9 candidate was not compact: %s", text)
	}
}

func TestCanonicalPlanningL9RetriesOnlyTransientProviderFailure(t *testing.T) {
	for _, err := range []error{context.DeadlineExceeded, fmt.Errorf("wrapped: %w", context.DeadlineExceeded), providers.ErrTransport} {
		if !canonicalPlanningReviewRetryable(err) {
			t.Fatalf("transient error was not retryable: %v", err)
		}
	}
	for _, err := range []error{context.Canceled, providers.ErrInvalidRequest, fmt.Errorf("decode failed")} {
		if canonicalPlanningReviewRetryable(err) {
			t.Fatalf("non-transient error was retryable: %v", err)
		}
	}
}
