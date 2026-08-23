package coordinator

import (
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// --- PIPE-151bg: registration is fail-closed on verification evidence ---
//
// Rung 156 registered atoms {newStore, tenantFrom} and one molecule while
// atom-verification had proven the disjoint set {count, create, get,
// handler, list, seedTenant}: a nil verified map DISABLED the per-name
// gate, and molecules had no gate at all. Those rows then surfaced as
// pre-work reuse candidates in the resume — uncertified work leaking into
// persistent reuse memory. RegisteredUnits ⊆ VerifiedUnits is now a hard
// invariant, fail-closed: no verification record means nothing registers.

// seedUnitVerificationProvenBy records satisfied atom- and molecule-
// verification rows whose proven_by covers names, standing in for the unit
// verification a full run performs. Fixtures that assert registration
// happens must state this precondition since PIPE-151bg: registration
// without verification evidence is exactly the contamination the gate
// refuses.
func seedUnitVerificationProvenBy(
	t *testing.T,
	execution *AgentExecution,
	scope agentScope,
	names ...string,
) {
	t.Helper()
	// recallFixture never creates the task row, so pipeline-stage writes in
	// these fixtures used to fail their FOREIGN KEY silently — which is the
	// very hole the fail-open registration leaned on. The seed creates the
	// repository/thread/task chain the ledger requires; a task that already
	// exists makes CreateTask fail, and that failure is ignored on purpose.
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = execution.repositories.CreateRepository(context.Background(), storage.CreateRepository{
		ID: repositoryID, ProjectID: scope.projectID,
		CanonicalPath: "/fixture/" + repositoryID.String(),
		GitIdentity:   "git-" + repositoryID.String(),
	})
	_, _ = execution.repositories.CreateThread(context.Background(), storage.CreateThread{
		ID: threadID, ProjectID: scope.projectID, RepositoryID: repositoryID,
		Title: "seeded verification fixture thread",
	})
	_, _ = execution.repositories.CreateTask(context.Background(), storage.CreateTask{
		ID: scope.taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "seeded-verification-task-" + scope.taskID.String(),
	})
	proven := map[string]any{}
	for _, name := range names {
		proven[name] = []string{"seeded-by-test"}
	}
	attempt := currentAttemptBestEffort(
		context.Background(), execution.repositories, scope.taskID)
	recorded := map[pipeline.Number]bool{}
	if rows, listErr := execution.repositories.ListPipelineStages(
		context.Background(), scope.taskID, attempt); listErr == nil {
		for _, row := range rows {
			recorded[row.Stage] = true
		}
	}
	for _, stage := range []pipeline.Number{
		pipeline.StageAtomVerification, pipeline.StageMoleculeVerification,
	} {
		if recorded[stage] {
			continue
		}
		if _, err := execution.repositories.RecordPipelineStageResult(
			context.Background(), storage.RecordPipelineStage{
				TaskID:         scope.taskID,
				Attempt:        attempt,
				Stage:          stage,
				State:          pipeline.StateSatisfied,
				DetailRedacted: "seeded by test: these units are proven",
				Evidence:       map[string]any{"proven_by": proven},
				StartedAt:      time.Now(),
			}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPIPE151bg_NothingRegistersWithoutVerificationEvidence(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "fail-closed-fixture-revision"
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	outcome, registration := execution.recallKnownAtoms(
		context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall itself must still hold: %s", outcome.Detail)
	}
	if registered, _ := outcome.Evidence["atoms_registered"].(int); registered != 0 {
		t.Fatalf("atoms_registered = %d with no verification record; the "+
			"fail-open rung-156 contamination is back", registered)
	}
	if !strings.Contains(registration.atom.Detail, "fail-closed") {
		t.Fatalf("the withhold must name the fail-closed rule: %s",
			registration.atom.Detail)
	}
}

func TestPIPE151bg_OnlyProvenNamesRegister(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "subset-fixture-revision"
	worktree := recallWorktree(t, atomRegistrationFixtureSource)
	// Verification proves a DIFFERENT name than the produced atom — the
	// rung-156 shape. The produced atom must be refused by name.
	seedUnitVerificationProvenBy(t, execution, scope, "SomethingElseEntirely")

	outcome, registration := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	if registered, _ := outcome.Evidence["atoms_registered"].(int); registered != 0 {
		t.Fatalf("an unproven atom registered (%d): RegisteredUnits ⊆ "+
			"VerifiedUnits is violated", registered)
	}
	refusals, _ := registration.atom.Evidence["refused"].(map[string]string)
	if reason := refusals["ReserveFundsForCheckout"]; !strings.Contains(reason, "no successful direct verification") {
		t.Fatalf("the refusal must name the missing verification: %q (all: %v)",
			reason, refusals)
	}
}
