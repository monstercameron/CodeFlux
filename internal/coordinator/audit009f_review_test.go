package coordinator

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/acceptance"
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

func TestAUDIT009f1_RealValidatedReviewHarnessOwnsEveryAuthority(t *testing.T) {
	fixture := newAUDIT009fFixture(t)
	if fixture.task.State != domain.TaskStateAwaitingReview ||
		fixture.report.TaskID != fixture.task.ID ||
		fixture.report.DiffIdentity == "" ||
		fixture.review.TaskID != fixture.task.ID ||
		fixture.review.ReportID != fixture.report.ID ||
		fixture.review.DiffIdentity != fixture.report.DiffIdentity ||
		fixture.candidate.TaskID != fixture.task.ID ||
		fixture.candidate.RunID != fixture.checkpoint.RunID ||
		fixture.episode.TaskID != fixture.task.ID ||
		fixture.episode.Status != domain.EpisodeStatusOpen ||
		fixture.mutations == nil {
		t.Fatalf("review harness = %#v", fixture)
	}
}

type audit009fFixture struct {
	engine     engineFixture
	task       storage.Task
	report     reportevidence.Report
	review     acceptance.Review
	candidate  storage.CompletionCandidate
	checkpoint checkpoint.PersistedCheckpoint
	episode    storage.Episode
	mutations  *ReviewMutationService
}

func newAUDIT009fFixture(t *testing.T) audit009fFixture {
	t.Helper()
	const requirement = "Create cmd/auditreview/main.go so the program prints a review line."
	const program = "package main\n\nimport \"fmt\"\n\n" +
		"// main prints the review line this task was asked for.\n" +
		"func main() {\n\tfmt.Println(\"review\")\n}\n"
	const programTest = "package main\n\nimport \"testing\"\n\n" +
		"// TestReview calls main to confirm the program runs without a panic.\n" +
		"func TestReview(t *testing.T) {\n\tmain()\n}\n"
	engine := startEngineFixture(t, &scriptedEngineModel{
		turns: []func(agentloop.ModelInput) agentloop.ModelTurn{
			writeFile("cmd/auditreview/main.go", program),
			writeFile("cmd/auditreview/main_test.go", programTest),
			runFinalTests,
		},
	})
	requestID := engine.request(t, requirement)
	created, err := engine.lifecycle.CreateTaskFromRequirement(
		t.Context(), transport.CreateTaskCommand{
			ThreadID: engine.threadID, RequestMessageID: &requestID,
			Requirement: requirement, TaskClass: string(fingerprint.TaskClassFeature),
			RepositoryRevision:       strings.Repeat("1", 40),
			BaselineModelRevision:    "scripted-provider-fixture",
			ToolConfigurationVersion: "tools-v1",
			ValidationProfileVersion: "profile-v1",
			AffectedPackages:         []string{"cmd/auditreview"},
			IdempotencyKey:           "audit-009f-requirement",
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	readyRevision := driveTaskToReady(
		t, engine.repositories, created.TaskID, created.Revision,
	)
	preflight, err := engine.application.TaskPreflightService().BindExecution(
		t.Context(), created.TaskID, readyRevision,
		ForecastedTask{
			Policy:   storage.ExecutionPolicyRevision{Revision: created.PolicyRevision},
			Forecast: storage.EffortForecastRevision{Revision: created.ForecastRevision},
		},
		"audit-009f-bind",
	)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.lifecycle.StartPreparedTask(
		t.Context(), transport.StartTaskCommand{
			TaskID: created.TaskID, ExpectedRevision: readyRevision,
			PreflightRevision: preflight.Revision,
			IdempotencyKey:    "audit-009f-start",
		},
	); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(90 * time.Second)
	var task storage.Task
	for time.Now().Before(deadline) {
		task, err = engine.repositories.GetTask(t.Context(), created.TaskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.State == domain.TaskStateAwaitingReview {
			break
		}
		if task.State != domain.TaskStateRunning &&
			task.State != domain.TaskStateValidating {
			t.Fatalf("review task stopped in %s\n%s", task.State, engine.narration())
		}
		time.Sleep(100 * time.Millisecond)
	}
	if task.State != domain.TaskStateAwaitingReview {
		t.Fatalf("review task did not reach awaiting-review; got %s", task.State)
	}
	report, err := engine.repositories.GetLatestFinalEvidenceReport(
		t.Context(), task.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := engine.repositories.GetLatestCompletionCandidateForTask(
		t.Context(), task.ID,
	)
	if err != nil {
		t.Fatal(err)
	}
	persisted, err := engine.repositories.LatestCheckpoint(
		t.Context(), task.ID, candidate.RunID,
	)
	if err != nil {
		t.Fatal(err)
	}
	episode, err := engine.repositories.GetEpisodeByTask(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := engine.repositories.GetWorktreeBinding(t.Context(), task.ID)
	if err != nil {
		t.Fatal(err)
	}
	worktreeRoot := filepath.Dir(filepath.Dir(binding.WorktreePath))
	worktrees, err := gitwork.NewService(
		worktreeRoot, engine.repositories, gitwork.ExecRunner{}, nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	worktrees.SetCheckpointRepository(engine.repositories)
	mutations, err := NewReviewMutationService(engine.repositories, worktrees)
	if err != nil {
		t.Fatal(err)
	}
	review, err := mutations.OpenReview(
		t.Context(), task.ID, report.ID, report.DiffIdentity,
	)
	if err != nil {
		t.Fatal(err)
	}
	return audit009fFixture{
		engine: engine, task: task, report: report, review: review,
		candidate: candidate, checkpoint: persisted, episode: episode,
		mutations: mutations,
	}
}
