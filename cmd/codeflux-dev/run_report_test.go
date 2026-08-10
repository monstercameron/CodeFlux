package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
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

func TestDiscoverRunReportSourceRootPrefersActiveThenVerified(t *testing.T) {
	runRoot := t.TempDir()
	worktreeParent := filepath.Join(runRoot, "worktrees", "repository")
	if err := os.MkdirAll(worktreeParent, 0o700); err != nil {
		t.Fatal(err)
	}
	const taskID = "tsk_019fe947-6420-7888-93b5-058d8e0a1594"
	verified := filepath.Join(worktreeParent, taskID+".verified")
	if err := os.Mkdir(verified, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err := discoverRunReportSourceRoot(runRoot, taskID)
	if err != nil || got != verified {
		t.Fatalf("verified discovery = %q, %v", got, err)
	}
	active := filepath.Join(worktreeParent, taskID)
	if err := os.Mkdir(active, 0o700); err != nil {
		t.Fatal(err)
	}
	got, err = discoverRunReportSourceRoot(runRoot, taskID)
	if err != nil || got != active {
		t.Fatalf("active discovery = %q, %v", got, err)
	}
}
