package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/providers"
)

func TestPromptProjectionRetainsCountsAndDigestWithoutRepositoryContents(t *testing.T) {
	input := ModelInput{
		Round:    3,
		TaskGoal: "repair the parser",
		RepositoryContext: []RepositoryContextItem{{
			Path: "parser.go", ContentSHA256: strings.Repeat("a", 64),
			ContentRedacted: "package parser\n\nconst secretMarker = 41\n",
		}},
		Plan: PlanProjection{Revision: 2, Steps: []PlanStep{{ID: "edit"}}},
		ApprovedTools: []providers.ToolDeclaration{{
			Name: "apply-patch", InputSchema: json.RawMessage(`{"type":"object"}`),
		}},
		PreviousResults: []ToolFeedback{{Tool: "apply-patch", State: "failed"}},
	}
	projection, err := promptProjectionOf(input)
	if err != nil {
		t.Fatal(err)
	}
	if projection.RepositoryContextBytes == 0 || projection.ToolSchemasBytes == 0 ||
		projection.TotalProjectionBytes == 0 || len(projection.ProjectionSHA256) != 64 {
		t.Fatalf("incomplete projection metrics: %+v", projection)
	}
	if strings.Contains(projection.ProjectionRedactedJSON, "secretMarker") {
		t.Fatal("bounded prompt evidence retained repository contents")
	}
	if !strings.Contains(projection.ProjectionRedactedJSON, "parser.go") ||
		!strings.Contains(projection.ProjectionRedactedJSON, "apply-patch") ||
		!strings.Contains(projection.ProjectionRedactedJSON,
			`"capture_phase":"prepared-before-provider-dispatch"`) {
		t.Fatalf("prompt evidence lost structural identity: %s",
			projection.ProjectionRedactedJSON)
	}

	changed := input
	changed.PreviousResults = append(changed.PreviousResults,
		ToolFeedback{Tool: "test", State: "failed"})
	second, err := promptProjectionOf(changed)
	if err != nil {
		t.Fatal(err)
	}
	if second.ProjectionSHA256 == projection.ProjectionSHA256 ||
		second.PreviousResultsBytes <= projection.PreviousResultsBytes {
		t.Fatal("prompt feedback growth was not observable")
	}
}
