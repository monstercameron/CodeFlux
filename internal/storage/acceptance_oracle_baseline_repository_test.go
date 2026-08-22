package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// TestR36SPINE008_BaselineIsPersistedOnceAndReusedByRecovery proves the
// ticket's core claim: the pre-synthesis suite result is written once, and a
// later read (standing in for recovery) gets back the exact recorded value,
// not something re-derived.
func TestR36SPINE008_BaselineIsPersistedOnceAndReusedByRecovery(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9300)
	repositories := fixture.repositories

	suite := pipeline.PreChangeSuiteResult{
		Revision: "abc123def456", Failing: []string{"pkg.TestFlaky"},
	}
	recorded, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(
		t.Context(),
		RecordPreSynthesisAcceptanceOracleBaseline{
			TaskID: fixture.task.ID, RunID: fixture.runID,
			RequirementRevision: fixture.requirement.Revision,
			Suite:               suite,
		},
	)
	if err != nil {
		t.Fatalf("recording the pre-synthesis baseline: %v", err)
	}
	if recorded.Suite.Revision != suite.Revision {
		t.Fatalf("recorded tree digest = %q, want %q", recorded.Suite.Revision, suite.Revision)
	}
	if recorded.RequirementRevision != fixture.requirement.Revision {
		t.Fatalf("recorded requirement revision = %d, want %d",
			recorded.RequirementRevision, fixture.requirement.Revision)
	}

	// Recovery reuses the persisted baseline: it reads back exactly what was
	// captured before synthesis, never re-derived.
	got, found, err := repositories.GetPreSynthesisAcceptanceOracleBaseline(t.Context(), fixture.runID)
	if err != nil {
		t.Fatalf("reading the pre-synthesis baseline: %v", err)
	}
	if !found {
		t.Fatal("a recorded baseline was not found")
	}
	if got.Suite.Revision != suite.Revision || !stringSlicesEqual(got.Suite.Failing, suite.Failing) {
		t.Fatalf("read-back baseline = %+v, want tree digest %q and failing %v",
			got, suite.Revision, suite.Failing)
	}
}

// TestR36SPINE008_ASecondIdenticalRecordIsIdempotent proves a retry carrying
// the same run and identical facts is a no-op that returns the original
// recorded row rather than writing a second time (the table is also
// immutable by trigger, so this is the only way a "retry" can succeed at
// all).
func TestR36SPINE008_ASecondIdenticalRecordIsIdempotent(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9310)
	repositories := fixture.repositories

	input := RecordPreSynthesisAcceptanceOracleBaseline{
		TaskID: fixture.task.ID, RunID: fixture.runID,
		RequirementRevision: fixture.requirement.Revision,
		Suite:               pipeline.PreChangeSuiteResult{Revision: "rev-one"},
	}
	first, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), input)
	if err != nil {
		t.Fatalf("first record: %v", err)
	}
	second, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), input)
	if err != nil {
		t.Fatalf("identical retry was refused rather than treated as idempotent: %v", err)
	}
	if first.RecordedAt != second.RecordedAt || first.Suite.Revision != second.Suite.Revision {
		t.Fatalf("idempotent retry returned a different row: first=%+v second=%+v", first, second)
	}
}

// TestR36SPINE008_ADisagreeingSecondRecordIsRefused is the ticket's named
// requirement: a baseline whose requirement revision or tree digest
// disagrees with the one already recorded for this run is refused with a
// typed error rather than silently overwriting it -- overwriting would be
// exactly the "infer from a mutated worktree" defect this ticket exists to
// prevent, only moved into the write path.
func TestR36SPINE008_ADisagreeingSecondRecordIsRefused(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9320)
	repositories := fixture.repositories

	base := RecordPreSynthesisAcceptanceOracleBaseline{
		TaskID: fixture.task.ID, RunID: fixture.runID,
		RequirementRevision: fixture.requirement.Revision,
		Suite:               pipeline.PreChangeSuiteResult{Revision: "rev-one"},
	}
	if _, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), base); err != nil {
		t.Fatalf("first record: %v", err)
	}

	t.Run("disagreeing tree digest", func(t *testing.T) {
		conflicting := base
		conflicting.Suite = pipeline.PreChangeSuiteResult{Revision: "rev-two-a-mutated-worktree"}
		if _, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), conflicting); err == nil {
			t.Fatal("a disagreeing tree digest was accepted rather than refused")
		} else if !isErrConflict(err) {
			t.Fatalf("error = %v, want ErrConflict", err)
		}
	})

	t.Run("disagreeing requirement revision", func(t *testing.T) {
		conflicting := base
		conflicting.RequirementRevision = base.RequirementRevision + 1
		if _, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), conflicting); err == nil {
			t.Fatal("a disagreeing requirement revision was accepted rather than refused")
		} else if !isErrConflict(err) {
			t.Fatalf("error = %v, want ErrConflict", err)
		}
	})

	t.Run("disagreeing failing set", func(t *testing.T) {
		conflicting := base
		conflicting.Suite = pipeline.PreChangeSuiteResult{
			Revision: base.Suite.Revision, Failing: []string{"pkg.TestNew"},
		}
		if _, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), conflicting); err == nil {
			t.Fatal("a disagreeing failing set was accepted rather than refused")
		} else if !isErrConflict(err) {
			t.Fatalf("error = %v, want ErrConflict", err)
		}
	})
}

// TestR36SPINE008_MutatingUnrelatedTaskRunStateDoesNotChangeTheBaseline
// mutates the worktree-adjacent durable state (the task and run's own
// lifecycle) after the baseline is recorded, and asserts the persisted
// baseline is byte-for-byte unchanged: recovery must reuse the pre-synthesis
// evidence exactly as captured, never a value that drifted because
// something else about the run moved on.
func TestR36SPINE008_MutatingUnrelatedTaskRunStateDoesNotChangeTheBaseline(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9330)
	repositories := fixture.repositories

	suite := pipeline.PreChangeSuiteResult{Revision: "rev-before-synthesis", BuildFailed: true}
	if _, err := repositories.RecordPreSynthesisAcceptanceOracleBaseline(
		t.Context(),
		RecordPreSynthesisAcceptanceOracleBaseline{
			TaskID: fixture.task.ID, RunID: fixture.runID,
			RequirementRevision: fixture.requirement.Revision, Suite: suite,
		},
	); err != nil {
		t.Fatalf("recording the baseline: %v", err)
	}
	before, _, err := repositories.GetPreSynthesisAcceptanceOracleBaseline(t.Context(), fixture.runID)
	if err != nil {
		t.Fatal(err)
	}

	// Simulate the worktree/run moving on: an ordinary, unrelated durable
	// write against the same task/run rows.
	if _, err := repositories.database.sql.ExecContext(
		t.Context(), `UPDATE runs SET revision = revision + 1 WHERE id = ?`, fixture.runID,
	); err != nil {
		t.Fatal(err)
	}

	after, found, err := repositories.GetPreSynthesisAcceptanceOracleBaseline(t.Context(), fixture.runID)
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("the baseline disappeared after an unrelated run mutation")
	}
	if after.Suite.Revision != before.Suite.Revision ||
		after.Suite.BuildFailed != before.Suite.BuildFailed ||
		!stringSlicesEqual(after.Suite.Failing, before.Suite.Failing) ||
		after.RequirementRevision != before.RequirementRevision ||
		!after.RecordedAt.Equal(before.RecordedAt) {
		t.Fatalf("baseline changed after an unrelated mutation: before=%+v after=%+v", before, after)
	}

	// The immutability trigger also refuses a direct UPDATE against the
	// baseline row itself.
	if _, err := repositories.database.sql.ExecContext(
		t.Context(),
		`UPDATE pre_synthesis_acceptance_oracle_baselines SET tree_digest = 'tampered' WHERE run_id = ?`,
		fixture.runID,
	); err == nil {
		t.Fatal("a direct UPDATE against an immutable baseline row succeeded")
	}
}

// TestR36SPINE008_AnUnrecordedRunReadsAsNotFoundNotInferred proves the
// no-guess contract on the read side: a run with no recorded baseline (every
// run before this table existed, or one whose true capture call site is not
// yet wired) comes back as (zero value, false, nil) rather than an error or
// a fabricated substitute.
func TestR36SPINE008_AnUnrecordedRunReadsAsNotFoundNotInferred(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9340)
	value, found, err := fixture.repositories.GetPreSynthesisAcceptanceOracleBaseline(t.Context(), fixture.runID)
	if err != nil {
		t.Fatalf("reading an unrecorded baseline returned an error: %v", err)
	}
	if found {
		t.Fatal("an unrecorded baseline was reported found")
	}
	if value.Suite.Revision != "" {
		t.Fatalf("an unrecorded baseline carried a non-empty tree digest: %+v", value)
	}
}

// TestR36SPINE008_InvalidInputIsRefused covers the boundary and internal-
// consistency refusals: a zero requirement revision, an empty tree digest,
// and Suite.Validate()'s own rule (a build-failed suite cannot also name
// failing tests, since none ran).
func TestR36SPINE008_InvalidInputIsRefused(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9350)
	base := RecordPreSynthesisAcceptanceOracleBaseline{
		TaskID: fixture.task.ID, RunID: fixture.runID,
		RequirementRevision: fixture.requirement.Revision,
		Suite:               pipeline.PreChangeSuiteResult{Revision: "rev-ok"},
	}
	for name, mutate := range map[string]func(*RecordPreSynthesisAcceptanceOracleBaseline){
		"no task": func(r *RecordPreSynthesisAcceptanceOracleBaseline) { r.TaskID = domain.TaskID{} },
		"no run":  func(r *RecordPreSynthesisAcceptanceOracleBaseline) { r.RunID = domain.RunID{} },
		"zero requirement revision": func(r *RecordPreSynthesisAcceptanceOracleBaseline) {
			r.RequirementRevision = 0
		},
		"empty tree digest": func(r *RecordPreSynthesisAcceptanceOracleBaseline) {
			r.Suite = pipeline.PreChangeSuiteResult{Revision: ""}
		},
		"build failed with named failures": func(r *RecordPreSynthesisAcceptanceOracleBaseline) {
			r.Suite = pipeline.PreChangeSuiteResult{
				Revision: "rev-ok", BuildFailed: true, Failing: []string{"pkg.TestX"},
			}
		},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			mutate(&input)
			if _, err := fixture.repositories.RecordPreSynthesisAcceptanceOracleBaseline(t.Context(), input); err == nil {
				t.Fatal("an invalid pre-synthesis baseline was recorded")
			}
		})
	}
}

func isErrConflict(err error) bool {
	return errors.Is(err, ErrConflict)
}

func stringSlicesEqual(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
