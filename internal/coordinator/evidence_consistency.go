package coordinator

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

var decisionCountPattern = regexp.MustCompile(`takes ([0-9]+) decision`)

// pipelineEvidenceContradictions compares independently recorded stage facts
// before the existing evidence-bundle stage can certify them as one coherent
// account. It does not add a model stage: contradictions fail the bundle that
// already aggregates the ledger.
func pipelineEvidenceContradictions(
	records []storage.PipelineStageRecord,
) []string {
	type fact struct {
		record   storage.PipelineStageRecord
		evidence map[string]any
	}
	byStage := map[pipeline.Number]fact{}
	for _, record := range records {
		evidence := map[string]any{}
		if record.EvidenceJSON != "" {
			_ = json.Unmarshal([]byte(record.EvidenceJSON), &evidence)
		}
		byStage[record.Stage] = fact{record: record, evidence: evidence}
	}

	var findings []string
	controlObligations, hasObligations := byStage[pipeline.StageControlObligations]
	controlFlow, hasControlFlow := byStage[pipeline.StageControlFlow]
	if hasObligations && hasControlFlow {
		obligationDecisions, obligationKnown := integerEvidence(
			controlObligations.evidence, "decision_points")
		flowDecisions, flowKnown := integerEvidence(controlFlow.evidence,
			"decision_points", "branches")
		if !flowKnown {
			detail := controlFlow.record.DetailRedacted
			if nested, ok := controlFlow.evidence["control_flow_detail"].(string); ok {
				detail += " " + nested
			}
			if match := decisionCountPattern.FindStringSubmatch(detail); len(match) == 2 {
				flowDecisions, _ = strconv.Atoi(match[1])
				flowKnown = true
			}
		}
		if obligationKnown && flowKnown && obligationDecisions != flowDecisions {
			findings = append(findings, fmt.Sprintf(
				"control-obligations records %d decision point(s), but control-flow records %d",
				obligationDecisions, flowDecisions))
		}
		branching, branchingKnown := integerEvidence(
			controlObligations.evidence, "branching_functions")
		if branchingKnown && branching == 0 && flowKnown && flowDecisions > 0 {
			findings = append(findings,
				"control-obligations records zero branching functions while control-flow records decisions")
		}
	}

	if coverage, ok := byStage[pipeline.StagePathCoverage]; ok {
		coverable, coverableKnown := integerEvidence(
			coverage.evidence, "changed_coverable_lines")
		covered, coveredKnown := integerEvidence(
			coverage.evidence, "changed_covered_lines")
		uncovered, uncoveredKnown := sliceLengthEvidence(
			coverage.evidence, "uncovered_changed_lines")
		if coverableKnown && coveredKnown && covered > coverable {
			findings = append(findings,
				"path-coverage records more covered changed lines than coverable changed lines")
		}
		if coverableKnown && coveredKnown && uncoveredKnown &&
			covered+uncovered != coverable {
			findings = append(findings, fmt.Sprintf(
				"path-coverage arithmetic disagrees: %d covered + %d uncovered != %d coverable",
				covered, uncovered, coverable))
		}
	}

	sort.Strings(findings)
	return findings
}

func integerEvidence(evidence map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		switch value := evidence[key].(type) {
		case float64:
			if value >= 0 && value == float64(int(value)) {
				return int(value), true
			}
		case int:
			return value, value >= 0
		}
	}
	return 0, false
}

func sliceLengthEvidence(evidence map[string]any, key string) (int, bool) {
	value, ok := evidence[key]
	if !ok {
		return 0, false
	}
	switch values := value.(type) {
	case []any:
		return len(values), true
	case []string:
		return len(values), true
	default:
		return 0, false
	}
}
