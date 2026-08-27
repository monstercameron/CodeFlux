package coordinator

// PIPE-151f: confirmed hostile-review findings survive cascade fallback.
//
// A finding the independent hostile review CONFIRMED is knowledge about the
// requirement -- an invariant the plan violated, a counterexample that
// reproduces, a regression the change would cause. When the cascade is
// abandoned and the requirement planner supplies the plan, that knowledge
// used to die with the cascade: rung 151's Sol review confirmed two
// high-severity authority findings (including HTTP-body requirements
// invented from CLI output) and the fallback plan inherited nothing. The
// rendering here is what the coding loop reads them as: typed constraints
// under explicit review authority, distinct from the unreviewed plan digest
// that rides beside them as guidance only.

import (
	"encoding/json"
	"sort"

	"codeflux.dev/codeflux/internal/storage"
)

// maximumInheritedFindings bounds the rendered constraint list the way every
// other context lane is bounded; findings beyond it are counted rather than
// silently dropped.
const maximumInheritedFindings = 16

type inheritedPlanningFinding struct {
	FindingID      string `json:"finding_id"`
	Severity       string `json:"severity"`
	ArtifactSpan   string `json:"artifact_span"`
	Invariant      string `json:"invariant"`
	Counterexample string `json:"counterexample,omitempty"`
	Regression     string `json:"regression,omitempty"`
}

type inheritedPlanningFindings struct {
	Authority string                     `json:"authority"`
	Findings  []inheritedPlanningFinding `json:"findings"`
	Omitted   int                        `json:"omitted_beyond_bound,omitempty"`
}

// renderConfirmedPlanningFindings renders the surviving findings for the
// coding loop's context. Severity orders the list so a bounded read keeps
// the worst first.
func renderConfirmedPlanningFindings(
	findings []storage.RecordPlanningHostileReview,
) string {
	ordered := append([]storage.RecordPlanningHostileReview(nil), findings...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return severityRank(ordered[i].Severity) > severityRank(ordered[j].Severity)
	})
	rendered := inheritedPlanningFindings{
		Authority: "confirmed by the independent hostile review of the " +
			"abandoned adaptive plan; these are constraints on the " +
			"requirement, not suggestions",
	}
	for index, finding := range ordered {
		if index >= maximumInheritedFindings {
			rendered.Omitted = len(ordered) - maximumInheritedFindings
			break
		}
		rendered.Findings = append(rendered.Findings, inheritedPlanningFinding{
			FindingID:      finding.FindingID,
			Severity:       finding.Severity,
			ArtifactSpan:   finding.ArtifactSpanRedacted,
			Invariant:      finding.InvariantRedacted,
			Counterexample: finding.CounterexampleRedacted,
			Regression:     finding.RegressionRedacted,
		})
	}
	encoded, err := json.Marshal(rendered)
	if err != nil {
		return `{"authority":"confirmed hostile-review findings could not be rendered"}`
	}
	return string(encoded)
}

func severityRank(severity string) int {
	switch severity {
	case "high":
		return 3
	case "medium":
		return 2
	case "low":
		return 1
	default:
		return 0
	}
}
