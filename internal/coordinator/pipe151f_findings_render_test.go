package coordinator

// PIPE-151f, render half: what the coding loop actually reads. Worst first,
// bounded with the omission counted, authority stated.

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/storage"
)

func TestPIPE151fRenderOrdersWorstFirstAndStatesAuthority(t *testing.T) {
	rendered := renderConfirmedPlanningFindings([]storage.RecordPlanningHostileReview{
		{FindingID: "F-LOW", Severity: "low", ArtifactSpanRedacted: "a", InvariantRedacted: "i1"},
		{FindingID: "F-HIGH", Severity: "high", ArtifactSpanRedacted: "b", InvariantRedacted: "i2",
			CounterexampleRedacted: "c2", RegressionRedacted: "r2"},
		{FindingID: "F-MED", Severity: "medium", ArtifactSpanRedacted: "c", InvariantRedacted: "i3"},
	})
	var decoded inheritedPlanningFindings
	if err := json.Unmarshal([]byte(rendered), &decoded); err != nil {
		t.Fatalf("the render is not JSON: %v", err)
	}
	if !strings.Contains(decoded.Authority, "hostile review") ||
		!strings.Contains(decoded.Authority, "constraints") {
		t.Fatalf("the authority line does not say what these are: %q", decoded.Authority)
	}
	if len(decoded.Findings) != 3 || decoded.Findings[0].FindingID != "F-HIGH" ||
		decoded.Findings[2].FindingID != "F-LOW" {
		t.Fatalf("severity ordering lost: %+v", decoded.Findings)
	}
	if decoded.Findings[0].Counterexample != "c2" || decoded.Findings[0].Regression != "r2" {
		t.Fatal("the finding's substance was dropped in the render")
	}
	if decoded.Omitted != 0 {
		t.Fatalf("nothing was omitted, yet %d claimed", decoded.Omitted)
	}
}

func TestPIPE151fRenderBoundsWithoutSilence(t *testing.T) {
	var findings []storage.RecordPlanningHostileReview
	for index := 0; index < maximumInheritedFindings+5; index++ {
		findings = append(findings, storage.RecordPlanningHostileReview{
			FindingID: fmt.Sprintf("F-%02d", index), Severity: "medium",
			ArtifactSpanRedacted: "span", InvariantRedacted: "invariant",
		})
	}
	var decoded inheritedPlanningFindings
	if err := json.Unmarshal([]byte(renderConfirmedPlanningFindings(findings)), &decoded); err != nil {
		t.Fatal(err)
	}
	if len(decoded.Findings) != maximumInheritedFindings {
		t.Fatalf("bound not applied: %d rendered", len(decoded.Findings))
	}
	if decoded.Omitted != 5 {
		t.Fatalf("the omission is not counted: %d", decoded.Omitted)
	}
}
