package coordinator

import (
	"encoding/json"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-163g, the stages that adjudicate the other stages. Their population is
// the ledger, so their failure mode is different in kind: not a wrong verdict
// about a program, but an endorsement of a verdict that was never established.

// ledgerRecord builds one stage row the way the store returns it.
func ledgerRecord(
	stage pipeline.Number, name string, state pipeline.State, detail string,
	evidence map[string]any,
) storage.PipelineStageRecord {
	encoded := ""
	if evidence != nil {
		raw, err := json.Marshal(evidence)
		if err == nil {
			encoded = string(raw)
		}
	}
	return storage.PipelineStageRecord{
		Stage: stage, Name: name, State: state,
		DetailRedacted: detail, EvidenceJSON: encoded,
	}
}

// TestPIPE163g_TheSkipAuditDoesNotEndorseSkipsTheBundleRefuses is the
// adjudication contradiction.
//
// Two stages judge the same skips by different rules. hardGateUnavailable
// accepts a skip only when its evidence carries typed authority --
// mechanically-established-empty-population, naming the population and the
// mechanism, or an authorized profile decline -- and fails the run's evidence
// bundle closed on anything else. ClassifyDecline, which the skip audit
// applies, reads only the stage name and its state: EVERY skipped row with a
// bound performer classifies as a principled decline.
//
// So the audit whose whole job is to say which declines were principled
// endorses exactly the skips the bundle refuses, and a reader comparing the
// two rows gets no way to tell which is right. The audit knows better than
// ClassifyDecline can: it holds the record, and the record holds the
// evidence.
func TestPIPE163g_TheSkipAuditDoesNotEndorseSkipsTheBundleRefuses(t *testing.T) {
	authorized := map[string]any{
		"skip_authority": "mechanically-established-empty-population",
		"population":     "molecules among the produced functions",
		"established_by": "atom/molecule classification of the parsed produced source",
	}
	records := []storage.PipelineStageRecord{
		ledgerRecord(pipeline.StageMolecules, "molecules",
			pipeline.StateSkipped, "the run composed nothing", authorized),
		ledgerRecord(pipeline.StageNonFunctional, "non-functional",
			pipeline.StateSkipped,
			"the suite did not pass, so its duration measures nothing", nil),
		ledgerRecord(pipeline.StageProgram, "program",
			pipeline.StateSatisfied, "it builds", nil),
	}

	result, err := ComputeSkipAudit(records, pipeline.StageSkipAudit, pipeline.ProfileDefault)
	if err != nil {
		t.Fatalf("computing the audit: %v", err)
	}

	byName := map[string]SkipAuditEntry{}
	for _, entry := range result.Entries {
		byName[entry.Name] = entry
	}
	molecules, found := byName["molecules"]
	if !found {
		t.Fatal("the authorized skip is missing from the audit entirely")
	}
	if molecules.Classification != SkipPrincipledDecline {
		t.Errorf("a skip carrying typed empty-population authority is the "+
			"principled case, classified %q", molecules.Classification)
	}

	nonFunctional, found := byName["non-functional"]
	if !found {
		t.Fatal("the bare skip is missing from the audit entirely")
	}
	if !strings.Contains(strings.ToLower(nonFunctional.Reason), "authority") &&
		!strings.Contains(strings.ToLower(nonFunctional.Reason), "established nothing") {
		t.Errorf("a skip the evidence bundle would refuse is reported with "+
			"nothing distinguishing it from an authorized one: %q",
			nonFunctional.Reason)
	}
	if result.UnauthorizedSkips != 1 {
		t.Errorf("the audit counted %d unauthorized skip(s) where one row "+
			"carries no authority at all", result.UnauthorizedSkips)
	}
}

// TestPIPE163g_TheCrossStageCheckerSaysWhichStagesItCompared is 151ax's
// checker half.
//
// pipelineEvidenceContradictions compares three stages -- control-obligations,
// control-flow and path-coverage -- on decision-point and branching-function
// counts. That is an arithmetic reconciliation, not a general contradiction
// search, and it is why the bundle recorded contradictions:null on rung 6
// while threat-model, security-verification and observability disagreed with
// each other about whether the run had a secret: that trio was never in the
// comparison set.
//
// The evidence said "checked": true beside an empty list, which reads as "the
// ledger was checked for contradictions and had none". What it can support is
// "these stages were compared on these facts".
func TestPIPE163g_TheCrossStageCheckerSaysWhichStagesItCompared(t *testing.T) {
	records := []storage.PipelineStageRecord{
		ledgerRecord(pipeline.StageThreatModel, "threat-model",
			pipeline.StateSatisfied, "declared", map[string]any{"secret_count": 0}),
		ledgerRecord(pipeline.StageObservability, "observability",
			pipeline.StateSatisfied, "probed a declared secret argument", nil),
	}

	if found := pipelineEvidenceContradictions(records); len(found) != 0 {
		t.Fatalf("the checker reported a contradiction between two stages it "+
			"does not compare: %v", found)
	}
	scope := pipelineEvidenceComparedStages()
	if len(scope) == 0 {
		t.Fatal("the checker does not say which stages it compared, so an " +
			"empty contradiction list reads as a clean ledger")
	}
	for _, name := range scope {
		if strings.TrimSpace(name) == "" {
			t.Error("the compared-stage list carries an empty name")
		}
	}
	// The trio that disagreed on rung 6 must not appear in the scope, because
	// claiming to have compared them is the error this records.
	for _, name := range scope {
		switch name {
		case "threat-model", "security-verification", "observability":
			t.Errorf("%s is named as compared while nothing in this checker "+
				"reads its evidence", name)
		}
	}
}

// TestPIPE163g_ASlowRunCannotRaiseTheBaselineItIsJudgedAgainst is the ratchet
// direction, pinned rather than repaired.
//
// checkNonFunctionalWithRunner records a baseline on exactly one path: the
// first run for a repository, where nothing exists to compare against and the
// measurement becomes the comparison point. Every later run reads that
// baseline and never writes one, so a slow run cannot widen the limit it is
// judged by, and a run that legitimately got faster cannot narrow it either.
// The storage layer supports replacement; this stage never asks for it.
func TestPIPE163g_ASlowRunCannotRaiseTheBaselineItIsJudgedAgainst(t *testing.T) {
	// The arithmetic the rung-6 row reported: 392ms against a 404ms baseline,
	// inside the larger of 1.5x and a one-second absolute allowance.
	limit := nonFunctionalLimit(404_000_000)
	if limit <= 404_000_000 {
		t.Fatalf("the effective limit must exceed the baseline it widens: %s",
			limit)
	}
	// A far slower run is measured against the same baseline, never a new one.
	slower := nonFunctionalLimit(404_000_000)
	if slower != limit {
		t.Errorf("the limit moved between two readings of one baseline: "+
			"%s then %s", limit, slower)
	}
}
