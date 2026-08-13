package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/workspace"
)

func TestRunReportRendersRoutingStageEvidenceAndGeneratedSource(t *testing.T) {
	taskID, err := domain.ParseTaskID("tsk_019fe947-6420-7888-93b5-058d8e0a1594")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 8, 9, 21, 0, 0, 0, time.UTC)
	data := runReportData{
		DatabasePath: `C:\run\codeflux.sqlite3`,
		SourceRoot:   `C:\run\worktrees\task`,
		Task: runReportTask{
			ID: taskID, State: "paused", RiskLevel: "routine", CreatedAt: started,
		},
		Attempts: []runReportAttempt{{
			Number: 1,
			Stages: []storage.PipelineStageRecord{{
				Attempt: 1, Stage: pipeline.StageContracts, Name: "contracts",
				State: pipeline.StateFailed, DetailRedacted: "missing contract for run",
				EvidenceJSON:    `{"missing":["run"]}`,
				StartedAt:       started,
				FinishedAt:      started.Add(125 * time.Millisecond),
				ElapsedMeasured: true,
				Decision: storage.PipelineDecisionTelemetry{
					CandidateModel: "gpt-5.6-terra:low", VerificationMethod: "static-analysis",
					EvidenceSource: "mechanical-rule-check", AssuranceStrength: "supporting",
					Independence: "mechanically-derived", RationaleCode: "gate-failed",
					RationaleRedacted: "three declarations lack contracts",
					Claims:            []string{"stage:contracts:gate"},
				},
			}},
		}},
		Transitions: []runReportTransition{{
			Attempt: 1, Gate: "contracts", Failure: "missing contract for run",
			Rung: "gpt-5.6-terra:low", Outcome: "sent-back", NextRung: "gpt-5.6-terra:low",
			RoutingActor: "mechanical", RoutingRationale: "frontier remains repairable",
			ProgressVectorJSON: `{"unresolved_obligations":3}`, RecordedAt: started.Add(time.Second),
		}},
		Sources: []runReportSource{{
			Path: "main.go", Content: "package main\n\nfunc main() {}\n", SizeBytes: 29,
		}},
	}

	var report bytes.Buffer
	if err := writeRunReport(&report, data); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"ASCII WORKFLOW", "attempt 01", "gpt-5.6-terra:low", "gate=contracts -> sent-back",
		"failure: missing contract for run", `progress: {"unresolved_obligations":3}`,
		"05 contracts", "duration: 125ms", `evidence: {"missing":["run"]}`,
		"GENERATED SOURCE", "+-- main.go (29 bytes)", "    3 | func main() {}",
	} {
		if !strings.Contains(report.String(), required) {
			t.Errorf("report missing %q:\n%s", required, report.String())
		}
	}
}

func TestRunReportRendersAdaptivePlanningAsSeparateAuthorityJournal(t *testing.T) {
	taskID, err := domain.ParseTaskID("tsk_019fe947-6420-7888-93b5-058d8e0a1594")
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 8, 11, 22, 0, 0, 0, time.UTC)
	data := runReportData{
		Task:           runReportTask{ID: taskID, State: "running", CreatedAt: at},
		Run:            runReportRun{ID: "run-33", State: "running", CreatedAt: at},
		PlanningGraphs: []runReportPlanningGraph{{ID: "graph-33", RunID: "run-33", State: "planning", RepositoryRevision: "repo-a", RequirementRevision: 1, CurrentRevision: 3, CreatedAt: at, UpdatedAt: at.Add(time.Second)}},
		PlanningTurns: []runReportPlanningTurn{
			{ID: "turn-interface-2", GraphID: "graph-33", Phase: "interface", Subject: "CLI", State: "accepted", DispatchKey: "interface/repair-1", RepairReviewID: "review-1", Model: "gpt-5.6-sol", Provider: "codex", Lineage: "sol", ProducerRank: 33, Effort: "low", RouteBasis: "complex boundary", PromptSHA: "provider-sha", ReplayPromptSHA: "replay-sha", SchemaSHA: "schema-sha", ReplySHA: "reply-sha", EventSHA: "event-sha", UsageJSON: `{"input_tokens":10}`, DecodeResult: "accepted", SemanticResult: "accepted", PredecessorRevision: 2, AcceptedRevision: 3, CreatedAt: at, UpdatedAt: at.Add(time.Second)},
			{ID: "turn-interface-3", GraphID: "graph-33", Phase: "interface", Subject: "CLI repair", State: "accepted", DispatchKey: "interface/repair-2", Model: "gpt-5.6-sol", Provider: "codex", Lineage: "sol", ProducerRank: 33, Effort: "low", RouteBasis: "repair", PromptSHA: "provider-sha-2", ReplayPromptSHA: "replay-sha-2", SchemaSHA: "schema-sha", PredecessorRevision: 3, AcceptedRevision: 4, CreatedAt: at.Add(4 * time.Second), UpdatedAt: at.Add(5 * time.Second)},
		},
		PlanningReviews:     []runReportPlanningReview{{ID: "review-1", GraphID: "graph-33", TurnID: "turn-interface-2", Reviewer: "Carson", Provider: "codex", Lineage: "sol", ReviewerRank: 33, Status: "blocked", ReportSHA: "report-sha", Report: "missing malformed-input policy", FrontierRevision: 3, CreatedAt: at.Add(2 * time.Second)}},
		PlanningFindings:    []runReportPlanningFinding{{ID: "finding-row-1", GraphID: "graph-33", TurnID: "turn-interface-2", ReviewID: "review-1", FindingID: "IF-1", Severity: "blocker", Span: "inputs[0]", Invariant: "policy has evidence", Counterexample: "invented rejection", Regression: "reject unsupported policy", Disposition: "confirmed", FrontierRevision: 3, BlocksSuccessors: true, CreatedAt: at.Add(3 * time.Second)}},
		PlanningResolutions: []runReportPlanningResolution{{ReviewID: "finding-row-1", GraphID: "graph-33", ResolverTurnID: "turn-interface-3", ResolvedFrontierRevision: 4, Evidence: "policy downgraded to implementation choice", CreatedAt: at.Add(4 * time.Second)}},
	}
	var report bytes.Buffer
	if err := writeRunReport(&report, data); err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		"ADAPTIVE PLANNING JOURNAL", "pipeline attempt: unrecorded", "+ GRAPH graph-33 [PLANNING]",
		"frontier provenance: phase acceptance is linked below; other revision origins are unrecorded by schema",
		"TURN turn-interface-2  phase=interface [ACCEPTED]", "predecessor/accepted revision: 2 / 3",
		"dispatch route: model=gpt-5.6-sol provider=codex lineage=sol rank=33 effort=low",
		"response source: unrecorded", "reply/event sha256: reply-sha / event-sha", `usage: {"input_tokens":10}`, "REVIEW review-1 [BLOCKED]", "FINDING IF-1 (blocker) [confirmed] blocks-successors=true",
		"RESOLUTION by turn=turn-interface-3 frontier=4",
	} {
		if !strings.Contains(report.String(), required) {
			t.Errorf("report missing %q:\n%s", required, report.String())
		}
	}
}

func TestRunReportRejectsCrossGraphPlanningAuthorityLinks(t *testing.T) {
	data := runReportData{
		PlanningGraphs:  []runReportPlanningGraph{{ID: "graph-a"}, {ID: "graph-b"}},
		PlanningTurns:   []runReportPlanningTurn{{ID: "turn-a", GraphID: "graph-a"}},
		PlanningReviews: []runReportPlanningReview{{ID: "review-a", GraphID: "graph-b", TurnID: "turn-a"}},
	}
	var report bytes.Buffer
	if err := writeRunReport(&report, data); err == nil || !strings.Contains(err.Error(), "inconsistent turn/graph linkage") {
		t.Fatalf("cross-graph review error = %v", err)
	}
}

func TestRunReportLabelsLegacyRunWithoutAdaptiveRecords(t *testing.T) {
	taskID, err := domain.ParseTaskID("tsk_019fe947-6420-7888-93b5-058d8e0a1594")
	if err != nil {
		t.Fatal(err)
	}
	var report bytes.Buffer
	if err := writeRunReport(&report, runReportData{Task: runReportTask{ID: taskID}, Run: runReportRun{ID: "legacy-run"}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "(no adaptive planning records retained for selected run)") {
		t.Fatalf("legacy absence was not explicit:\n%s", report.String())
	}
}

func TestCollectRunReportSourcesIsBoundedAndSkipsRuntimeArtifacts(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "workspace.exe"), []byte("binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "hidden.go"), []byte("package hidden\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	large := bytes.Repeat([]byte{'x'}, runReportSourceFileLimit+1)
	if err := os.WriteFile(filepath.Join(root, "large.go"), large, 0o600); err != nil {
		t.Fatal(err)
	}

	sources, notes, err := collectRunReportSources(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 1 || sources[0].Path != "main.go" {
		t.Fatalf("sources = %#v, want only main.go", sources)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "large.go omitted") {
		t.Fatalf("notes = %q, want an explicit large-file omission", notes)
	}
}

func TestRunReportSourceRootMustMatchCanonicalWorktree(t *testing.T) {
	canonical := t.TempDir()
	selected, err := selectRunReportSourceRoot(canonical, canonical)
	if err != nil {
		t.Fatal(err)
	}
	want, err := canonicalReportPath(canonical)
	if err != nil {
		t.Fatal(err)
	}
	if !sameReportPath(selected, want) {
		t.Fatalf("selected = %q, want canonical %q", selected, want)
	}
	other := t.TempDir()
	if _, err := selectRunReportSourceRoot(canonical, other); err == nil ||
		!strings.Contains(err.Error(), "not the candidate's canonical worktree") {
		t.Fatalf("mismatched source root error = %v", err)
	}
}

func TestRunReportSourceMustMatchVerifiedCandidateDigest(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	expected, err := workspace.ProducedTreeSHA256(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := requireRunReportDiff(context.Background(), root, expected); err != nil {
		t.Fatalf("verified candidate rejected: %v", err)
	}
	if err := os.WriteFile(path, []byte("package main\n\nfunc main() { panic(\"changed\") }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := requireRunReportDiff(context.Background(), root, expected); err == nil ||
		!strings.Contains(err.Error(), "candidate diff sha256 mismatch") {
		t.Fatalf("changed candidate error = %v", err)
	}
}

func TestRunReportWithoutCandidateDoesNotClaimRenderedSource(t *testing.T) {
	data := runReportData{SourceNotes: []string{
		"generated source omitted: this run has no verified completion candidate",
	}}
	var report bytes.Buffer
	if err := writeRunReport(&report, data); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "verified candidate: none") ||
		!strings.Contains(report.String(), "generated source omitted") {
		t.Fatalf("unverified source status absent:\n%s", report.String())
	}
}
