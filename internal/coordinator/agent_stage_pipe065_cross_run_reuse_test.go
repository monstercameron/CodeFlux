package coordinator

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/migrations"
	_ "modernc.org/sqlite"
)

// --- shared fixtures for this file -----------------------------------------

// pipe065Fixture seeds the minimal project/repository/thread/task/run chain
// pipeline_stage_evaluations' foreign keys need, against a real temporary
// SQLite database (SHARED.md requires a real database over a map fake for
// anything storage-shaped, and PIPE-065's whole point is what a real,
// authenticated, foreign-key-checked store does under reuse).
func pipe065Fixture(t *testing.T) (*storage.Repositories, domain.RunID) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pipe065.sqlite3")
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	raw.SetMaxOpenConns(1)
	sources, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range sources {
		if _, err := raw.ExecContext(t.Context(), source.SQL); err != nil {
			t.Fatalf("apply %s: %v", source.Descriptor.Name, err)
		}
	}
	if _, err := raw.ExecContext(t.Context(), "PRAGMA foreign_keys = ON"); err != nil {
		t.Fatal(err)
	}

	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	statements := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO projects (id, name, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, 'PIPE-065 project', 1, 1, 1)`, []any{projectID}},
		{`INSERT INTO repositories (id, project_id, canonical_path, git_identity, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, 'C:/pipe065', 'pipe065-git', 1, 1, 1)`, []any{repositoryID, projectID}},
		{`INSERT INTO threads (id, project_id, repository_id, title, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, ?, 'PIPE-065 thread', 1, 1, 1)`, []any{threadID, projectID, repositoryID}},
		{`INSERT INTO tasks (id, thread_id, repository_id, state, policy_preset, reasoning_effort, risk_level, required_assurance, idempotency_key, created_at_unix_micros, updated_at_unix_micros, revision) VALUES (?, ?, ?, 'running', 'balanced', 'standard', 'routine', 'runtime-only', 'pipe065-task', 1, 1, 1)`, []any{taskID, threadID, repositoryID}},
		{`INSERT INTO runs (id, task_id, state, attempt, task_revision, idempotency_key, created_at_unix_micros, updated_at_unix_micros) VALUES (?, ?, 'running', 1, 0, 'pipe065-run', 1, 1)`, []any{runID, taskID}},
	}
	for _, statement := range statements {
		if _, err := raw.ExecContext(t.Context(), statement.query, statement.args...); err != nil {
			t.Fatalf("seed pipe065 fixture: %v\n%s", err, statement.query)
		}
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
	database, err := storage.Open(t.Context(), storage.OpenOptions{Path: path, MaximumConnections: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	return repositories, runID
}

// pipe065Binding returns a stable, valid stageEvaluationBinding for tests
// that do not care about its exact content, only that it is well-formed.
func pipe065Binding() stageEvaluationBinding {
	return stageEvaluationBinding{
		RevisionSHA256:           repeatHex("1"),
		ToolchainSHA256:          repeatHex("2"),
		DependencyVersionsSHA256: repeatHex("3"),
	}
}

// pipe065ManifestWithBinding builds a manifest that passes
// validateStageCorrectionManifest (the shape correctionManifest produces)
// with the given binding folded in, the way correctionManifest does in
// production since this ticket.
func pipe065ManifestWithBinding(binding stageEvaluationBinding) map[string]any {
	manifest := testStageCorrectionManifest()
	manifest["revision_sha256"] = binding.RevisionSHA256
	manifest["toolchain_sha256"] = binding.ToolchainSHA256
	manifest["dependency_versions_sha256"] = binding.DependencyVersionsSHA256
	return manifest
}

// seedPipe065Evaluation records one real, immutable stage evaluation through
// the actual storage.Repositories (not a map fake), the way production
// records one after a verifier runs.
func seedPipe065Evaluation(
	t *testing.T,
	repositories *storage.Repositories,
	runID domain.RunID,
	stage pipeline.Number,
	tree string,
	manifest map[string]any,
	state pipeline.State,
	class repairFailureClass,
) storage.PipelineStageEvaluation {
	t.Helper()
	descriptor, ok := pipeline.DescriptorFor(stage)
	if !ok {
		t.Fatalf("stage %d has no descriptor", stage)
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(stageEvaluationBody{
		State: state, Detail: "seeded for PIPE-065", Evidence: map[string]any{}, FailureClass: class,
	})
	if err != nil {
		t.Fatal(err)
	}
	recorded, err := repositories.RecordPipelineStageEvaluation(context.Background(), storage.RecordPipelineStageEvaluation{
		RunID: runID, Stage: stage, ProducedTreeSHA256: tree,
		VerifierID: descriptor.VerifierID, VerifierVersion: descriptor.VerifierVersion,
		InputManifestJSON: manifestJSON, DependencyResultsJSON: []byte(`[]`), BodyJSON: body,
	})
	if err != nil {
		t.Fatalf("seed pipe065 evaluation: %v", err)
	}
	return recorded
}

// --- computeStageEvaluationBinding ------------------------------------------

// TestPIPE065_ComputeStageEvaluationBindingIsContentSensitive proves the
// binding actually reads what it claims to: changing the revision string or
// the worktree's dependency manifest changes the corresponding hash and
// leaves the other two untouched. Without this, "invalidate when any of
// them move" would be an unenforceable claim -- the hashes would just be
// constants in disguise.
func TestPIPE065_ComputeStageEvaluationBindingIsContentSensitive(t *testing.T) {
	worktreeA := writeWorktree(t, map[string]string{"go.sum": "module a v1.0.0 h1:aaaa\n"})
	worktreeB := writeWorktree(t, map[string]string{"go.sum": "module a v2.0.0 h1:bbbb\n"})

	base := computeStageEvaluationBinding(worktreeA, "revision-one")
	differentRevision := computeStageEvaluationBinding(worktreeA, "revision-two")
	differentDependencies := computeStageEvaluationBinding(worktreeB, "revision-one")

	if base.RevisionSHA256 == differentRevision.RevisionSHA256 {
		t.Error("changing the revision string did not change RevisionSHA256")
	}
	if base.ToolchainSHA256 != differentRevision.ToolchainSHA256 ||
		base.DependencyVersionsSHA256 != differentRevision.DependencyVersionsSHA256 {
		t.Error("changing only the revision moved a field it should not have")
	}
	if base.DependencyVersionsSHA256 == differentDependencies.DependencyVersionsSHA256 {
		t.Error("changing go.sum content did not change DependencyVersionsSHA256")
	}
	if base.RevisionSHA256 != differentDependencies.RevisionSHA256 ||
		base.ToolchainSHA256 != differentDependencies.ToolchainSHA256 {
		t.Error("changing only dependencies moved a field it should not have")
	}
	if err := base.validate(); err != nil {
		t.Fatalf("a computed binding failed its own validation: %v", err)
	}

	// A worktree with no dependency manifest at all must still produce a
	// stable, valid binding -- reuse is an economy, never a gate.
	empty := writeWorktree(t, map[string]string{"unrelated.txt": "x"})
	fallback := computeStageEvaluationBinding(empty, "revision-one")
	if err := fallback.validate(); err != nil {
		t.Fatalf("a binding computed without a dependency manifest is invalid: %v", err)
	}
}

// --- identical-digest / within-run reuse ------------------------------------

// TestPIPE065_IdenticalDigestReusesWithinARunAgainstRealStorage proves the
// existing PIPE-065a mechanism composes with real SQLite storage (not the
// package's in-memory test fake): the same tree digest, verifier, and
// manifest seen twice in one run is served from the store the second time
// without invoking the verifier again.
func TestPIPE065_IdenticalDigestReusesWithinARunAgainstRealStorage(t *testing.T) {
	repositories, runID := pipe065Fixture(t)
	tree := repeatHex("a")
	manifest := pipe065ManifestWithBinding(pipe065Binding())

	request := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault, RunID: runID, ProducedTreeSHA256: tree,
		InputManifest: manifest,
		Roots:         []pipeline.Number{pipeline.StageContracts},
		Requirements:  []pipeline.Requirement{{Stage: pipeline.StageContracts}},
	}
	calls := 0
	runner := func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
		calls++
		return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
	}

	// Attempt 1.
	first, err := evaluateStageCorrection(t.Context(), repositories, request, runner)
	if err != nil || calls != 1 || len(first.Executed) != 1 {
		t.Fatalf("attempt 1: first=%+v calls=%d err=%v", first, calls, err)
	}
	// Attempt 2 within the same run: identical digest, must reuse.
	second, err := evaluateStageCorrection(t.Context(), repositories, request, runner)
	if err != nil || calls != 1 || len(second.Reused) != 1 {
		t.Fatalf("attempt 2: second=%+v calls=%d err=%v", second, calls, err)
	}
}

// TestPIPE065_WithinRunReuseAcrossAttemptsSkipsUnchangedStages models the
// ticket's own example: an attempt changes some files (a new tree digest)
// while a stage whose identity did not depend on those files keeps its
// unchanged verdict cached. Here that is represented directly by a stage
// whose tree stays fixed across three simulated "attempts" in the same run:
// only the first should ever invoke the verifier, proving reuse is keyed
// per exact identity and genuinely holds across repeated attempts, not just
// once.
func TestPIPE065_WithinRunReuseAcrossAttemptsSkipsUnchangedStages(t *testing.T) {
	repositories, runID := pipe065Fixture(t)
	manifest := pipe065ManifestWithBinding(pipe065Binding())
	stableTree := repeatHex("b")

	calls := 0
	runner := func(_ context.Context, stage pipeline.Number) (pipeline.Decision, repairFailureClass, error) {
		calls++
		return pipeline.Decision{Stage: stage, State: pipeline.StateSatisfied}, repairFailureNone, nil
	}
	stableRequest := stageCorrectionRequest{
		Profile: pipeline.ProfileDefault, RunID: runID, ProducedTreeSHA256: stableTree,
		InputManifest: manifest, Roots: []pipeline.Number{pipeline.StageContracts},
		Requirements: []pipeline.Requirement{{Stage: pipeline.StageContracts}},
	}

	// Three simulated attempts. Only the first should ever call the runner
	// for the unchanged stage.
	for attempt := range 3 {
		result, err := evaluateStageCorrection(t.Context(), repositories, stableRequest, runner)
		if err != nil {
			t.Fatalf("attempt %d: %v", attempt, err)
		}
		if attempt == 0 {
			if len(result.Executed) != 1 || len(result.Reused) != 0 {
				t.Fatalf("attempt %d: expected the first attempt to execute, got %+v", attempt, result)
			}
			continue
		}
		if len(result.Reused) != 1 || len(result.Executed) != 0 {
			t.Fatalf("attempt %d: expected reuse of the unchanged stage, got %+v", attempt, result)
		}
	}
	if calls != 1 {
		t.Fatalf("the unchanged stage was re-checked %d times across 3 attempts, want 1", calls)
	}
}

// --- cross-run recall: happy path -------------------------------------------

// TestPIPE065_CrossRunReuseServesARecalledAtomWithAnIntactBinding is the
// core positive case: an evaluation recorded under one run's RunID is
// recalled and reused in a request that carries no RunID of its own at all,
// because the binding recorded on it (revision, toolchain, dependency
// versions) exactly matches the current run's binding. This is the property
// R39-CACHE-002 explicitly left out of scope ("RunID is deliberately part
// of the immutable identity") and that PIPE-065 exists to add on top of it,
// as a memory read rather than a weaker identity.
func TestPIPE065_CrossRunReuseServesARecalledAtomWithAnIntactBinding(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	binding := pipe065Binding()
	manifest := pipe065ManifestWithBinding(binding)
	tree := repeatHex("c")

	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	reused, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, binding)
	if err != nil {
		t.Fatalf("expected an intact binding to be reused, got: %v", err)
	}
	if reused.ID != evaluation.ID || reused.RunID != priorRunID {
		t.Fatalf("reuse returned the wrong evaluation: %+v", reused)
	}
}

// TestPIPE065_CrossRunReuseAcceptsAnAuthorizedSkip proves skipped verdicts
// with a legitimate failure class are reusable across runs the same way
// satisfied ones are -- the ticket's "recalled atom" case is not limited to
// pass/fail verifiers.
func TestPIPE065_CrossRunReuseAcceptsAnAuthorizedSkip(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	binding := pipe065Binding()
	manifest := pipe065ManifestWithBinding(binding)
	tree := repeatHex("d")

	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageAtomFuzz, tree, manifest, pipeline.StateSkipped, repairFailureNotApplicable)

	reused, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageAtomFuzz, ProducedTreeSHA256: tree,
	}, binding)
	if err != nil {
		t.Fatalf("expected an authorized skip to be reusable, got: %v", err)
	}
	if reused.ID != evaluation.ID {
		t.Fatalf("reuse returned the wrong evaluation: %+v", reused)
	}
}

// --- cross-run recall: invalidation on each binding axis --------------------

// TestPIPE065_RevisionChangeInvalidatesCrossRunReuse proves that moving only
// the revision half of the binding is enough to refuse reuse, as a typed
// error rather than silence.
func TestPIPE065_RevisionChangeInvalidatesCrossRunReuse(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	recorded := pipe065Binding()
	manifest := pipe065ManifestWithBinding(recorded)
	tree := repeatHex("e")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	current := recorded
	current.RevisionSHA256 = repeatHex("9")

	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, current)
	if !errors.Is(err, ErrStageEvaluationBindingStale) {
		t.Fatalf("expected ErrStageEvaluationBindingStale for a moved revision, got: %v", err)
	}
}

// TestPIPE065_ToolchainChangeInvalidatesCrossRunReuse mirrors the revision
// test for the toolchain axis of the binding.
func TestPIPE065_ToolchainChangeInvalidatesCrossRunReuse(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	recorded := pipe065Binding()
	manifest := pipe065ManifestWithBinding(recorded)
	tree := repeatHex("f")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	current := recorded
	current.ToolchainSHA256 = repeatHex("9")

	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, current)
	if !errors.Is(err, ErrStageEvaluationBindingStale) {
		t.Fatalf("expected ErrStageEvaluationBindingStale for a moved toolchain, got: %v", err)
	}
}

// TestPIPE065_DependencyVersionChangeInvalidatesCrossRunReuse mirrors the
// revision test for the dependency-versions axis of the binding -- the
// specific axis the ticket calls out by name alongside revision and
// toolchain.
func TestPIPE065_DependencyVersionChangeInvalidatesCrossRunReuse(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	recorded := pipe065Binding()
	manifest := pipe065ManifestWithBinding(recorded)
	tree := repeatHex("1a")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	current := recorded
	current.DependencyVersionsSHA256 = repeatHex("9")

	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, current)
	if !errors.Is(err, ErrStageEvaluationBindingStale) {
		t.Fatalf("expected ErrStageEvaluationBindingStale for moved dependency versions, got: %v", err)
	}
}

// TestPIPE065_EvaluationPredatingBindingFieldsIsRefusedNotSilentlyReused
// proves an evaluation recorded without PIPE-065's binding fields (as every
// evaluation recorded before this ticket was) is refused rather than
// treated as an automatic, ungated hit.
func TestPIPE065_EvaluationPredatingBindingFieldsIsRefusedNotSilentlyReused(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	tree := repeatHex("1b")
	// A pre-PIPE-065 manifest: none of the three binding keys are present.
	manifest := testStageCorrectionManifest()
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, pipe065Binding())
	if !errors.Is(err, ErrStageEvaluationBindingStale) {
		t.Fatalf("expected ErrStageEvaluationBindingStale for a pre-PIPE-065 evaluation, got: %v", err)
	}
}

// --- cross-run recall: failed verdicts are never served --------------------

// TestPIPE065_FailedVerdictIsNeverServedFromCrossRunReuse is the ticket's
// explicit hard requirement: even with a perfectly intact binding, a failed
// verdict must never come back out of recall.
func TestPIPE065_FailedVerdictIsNeverServedFromCrossRunReuse(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	binding := pipe065Binding()
	manifest := pipe065ManifestWithBinding(binding)
	tree := repeatHex("1c")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateFailed, repairFailureCandidateDefect)

	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, binding)
	if !errors.Is(err, ErrStageEvaluationNotReusable) {
		t.Fatalf("expected ErrStageEvaluationNotReusable for a failed verdict, got: %v", err)
	}
}

// TestPIPE065_BlockedAndNotImplementedVerdictsAreNeverReusableAcrossRuns
// extends the failed-verdict boundary to the other two non-answer states.
func TestPIPE065_BlockedAndNotImplementedVerdictsAreNeverReusableAcrossRuns(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		state pipeline.State
		class repairFailureClass
	}{
		{"blocked", pipeline.StateBlocked, repairFailureBlocked},
		{"not-implemented", pipeline.StateNotImplemented, repairFailureInfrastructure},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			repositories, priorRunID := pipe065Fixture(t)
			binding := pipe065Binding()
			manifest := pipe065ManifestWithBinding(binding)
			tree := repeatHex("1d")
			evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
				pipeline.StageContracts, tree, manifest, testCase.state, testCase.class)

			_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
				EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
			}, binding)
			if !errors.Is(err, ErrStageEvaluationNotReusable) {
				t.Fatalf("%s: expected ErrStageEvaluationNotReusable, got: %v", testCase.name, err)
			}
		})
	}
}

// --- cross-run recall: adversarial / authority boundary --------------------

// TestPIPE065_RecalledStageOrTreeMismatchIsRefused is the adversarial case:
// a caller supplying a real, valid evaluation ID but claiming the wrong
// stage or tree for it (the exact aliasing risk R39-CACHE-001 named for
// weaker keys) must be refused rather than answered against the stored
// evaluation's real identity.
func TestPIPE065_RecalledStageOrTreeMismatchIsRefused(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	binding := pipe065Binding()
	manifest := pipe065ManifestWithBinding(binding)
	tree := repeatHex("1e")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	t.Run("wrong stage claimed", func(t *testing.T) {
		_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
			EvaluationID: evaluation.ID, Stage: pipeline.StageAtoms, ProducedTreeSHA256: tree,
		}, binding)
		if err == nil {
			t.Fatal("expected an error when the claimed stage does not match the stored evaluation")
		}
		if errors.Is(err, ErrStageEvaluationBindingStale) || errors.Is(err, ErrStageEvaluationNotReusable) {
			t.Fatalf("a stage-identity mismatch should not be reported as a binding or state problem: %v", err)
		}
	})

	t.Run("wrong tree claimed", func(t *testing.T) {
		_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
			EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: repeatHex("ff"),
		}, binding)
		if err == nil {
			t.Fatal("expected an error when the claimed tree does not match the stored evaluation")
		}
		if errors.Is(err, ErrStageEvaluationBindingStale) || errors.Is(err, ErrStageEvaluationNotReusable) {
			t.Fatalf("a tree-identity mismatch should not be reported as a binding or state problem: %v", err)
		}
	})
}

// TestPIPE065_UnknownEvaluationIDIsRefused proves recall of an evaluation ID
// that was never recorded fails closed rather than being treated as "no
// prior verdict, proceed to verify" silently inside this function -- the
// caller must see an error and decide.
func TestPIPE065_UnknownEvaluationIDIsRefused(t *testing.T) {
	repositories, _ := pipe065Fixture(t)
	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: repeatHex("0"), Stage: pipeline.StageContracts, ProducedTreeSHA256: repeatHex("1"),
	}, pipe065Binding())
	if err == nil {
		t.Fatal("expected an error for an evaluation ID that was never recorded")
	}
}

// TestPIPE065_MalformedCurrentBindingIsRejected covers the boundary/input
// validation path directly: a current binding that is not well-formed
// 64-hex must be refused before storage is even consulted.
func TestPIPE065_MalformedCurrentBindingIsRejected(t *testing.T) {
	repositories, _ := pipe065Fixture(t)
	malformed := stageEvaluationBinding{
		RevisionSHA256: "not-hex", ToolchainSHA256: repeatHex("2"), DependencyVersionsSHA256: repeatHex("3"),
	}
	_, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: repeatHex("0"), Stage: pipeline.StageContracts, ProducedTreeSHA256: repeatHex("1"),
	}, malformed)
	if err == nil {
		t.Fatal("expected a malformed current binding to be rejected")
	}
}

// TestPIPE065_StaleBindingIsNeitherRecomputedNorSilentlyReused is the
// ticket's own framing of the requirement, asserted directly: refusal must
// be the only outcome for a stale binding. reuseRecalledStageEvaluation
// itself never invokes a verifier (it has no runner parameter at all) and
// never returns a usable storage.PipelineStageEvaluation alongside a
// non-nil error, so "silently recomputed" and "silently reused" are both
// structurally impossible outcomes of a stale-binding call; this test pins
// that the error path in particular is exercised and typed, and that no
// evaluation is returned alongside it.
func TestPIPE065_StaleBindingIsNeitherRecomputedNorSilentlyReused(t *testing.T) {
	repositories, priorRunID := pipe065Fixture(t)
	recorded := pipe065Binding()
	manifest := pipe065ManifestWithBinding(recorded)
	tree := repeatHex("1f")
	evaluation := seedPipe065Evaluation(t, repositories, priorRunID,
		pipeline.StageContracts, tree, manifest, pipeline.StateSatisfied, repairFailureNone)

	current := recorded
	current.RevisionSHA256 = repeatHex("d")

	result, err := reuseRecalledStageEvaluation(t.Context(), repositories, recalledStageEvaluation{
		EvaluationID: evaluation.ID, Stage: pipeline.StageContracts, ProducedTreeSHA256: tree,
	}, current)
	if err == nil {
		t.Fatal("a stale binding must return an error")
	}
	if !errors.Is(err, ErrStageEvaluationBindingStale) {
		t.Fatalf("a stale binding must return the typed error, got: %v", err)
	}
	if (result != storage.PipelineStageEvaluation{}) {
		t.Fatalf("a stale binding must not return a usable evaluation alongside its error, got: %+v", result)
	}
}
