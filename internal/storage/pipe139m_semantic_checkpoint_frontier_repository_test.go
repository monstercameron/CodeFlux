package storage

import (
	"errors"
	"testing"
)

func pipe139mBaseWork() SemanticCheckpointFrontierWork {
	return SemanticCheckpointFrontierWork{
		Gate:                   "atom-mutation",
		Because:                "its tests cannot detect a defect",
		Summary:                "2 deliberate defect(s) its tests did not notice",
		BlockingSummary:        "2 deliberate defect(s) its tests did not notice",
		BlockingCategoryNames:  []string{"atom-mutation", "path-coverage"},
		BlockingCategoryDebt:   map[string]int{"atom-mutation": 2, "path-coverage": 1},
		Instruction:            "fix the surviving mutants and the uncovered line",
		PresentedCategoryNames: []string{"atom-mutation", "path-coverage"},
		AskedForMutation:       true,
		AskedForCoverage:       true,
		CoverageFingerprint:    "widget.go:12",
		OwedCases:              0,
	}
}

func pipe139mBinding(fixture boundAgentRunFixture) SemanticCheckpointBinding {
	return SemanticCheckpointBinding{
		RequirementRevision: fixture.requirement.Revision,
		GraphRevision:       fixture.plan.Revision,
		GraphHash:           fixture.plan.ContentSHA256,
		TreeDigest:          "tree-digest-one",
	}
}

// TestPIPE139m_CheckpointAndFrontierRoundTrip proves the ticket's core claim:
// a verified checkpoint's binding and its complete outstanding frontier are
// persisted together and a later resume reads back exactly what was
// captured, not something re-derived.
func TestPIPE139m_CheckpointAndFrontierRoundTrip(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9400)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)
	work := pipe139mBaseWork()

	persisted, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: binding, CheckpointReason: "verified suite passed", Work: work,
			ExpectedRevision: 0,
		},
	)
	if err != nil {
		t.Fatalf("persisting the checkpoint and frontier: %v", err)
	}
	if persisted.Sequence != 1 || persisted.Revision != 0 {
		t.Fatalf("persisted sequence/revision = %d/%d, want 1/0", persisted.Sequence, persisted.Revision)
	}

	resumed, found, err := repositories.ResumeSemanticCheckpointFrontier(t.Context(), fixture.runID, binding)
	if err != nil {
		t.Fatalf("resuming the checkpoint and frontier: %v", err)
	}
	if !found {
		t.Fatal("a persisted checkpoint and frontier was not found")
	}
	if resumed.CheckpointReason != "verified suite passed" {
		t.Fatalf("resumed reason = %q, want %q", resumed.CheckpointReason, "verified suite passed")
	}
	if !sameSemanticCheckpointFrontierWork(resumed.Work, work) {
		t.Fatalf("resumed work = %+v, want %+v", resumed.Work, work)
	}
	if resumed.Binding != binding {
		t.Fatalf("resumed binding = %+v, want %+v", resumed.Binding, binding)
	}
}

// TestPIPE139m_NoPersistedCheckpointResumesAsNotFound proves the reuse-not-
// infer contract for a run that never captured a checkpoint: no error, and
// specifically no attempt to derive a substitute.
func TestPIPE139m_NoPersistedCheckpointResumesAsNotFound(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9410)
	_, found, err := fixture.repositories.ResumeSemanticCheckpointFrontier(
		t.Context(), fixture.runID, pipe139mBinding(fixture),
	)
	if err != nil {
		t.Fatalf("resuming an unrecorded checkpoint: %v", err)
	}
	if found {
		t.Fatal("an unrecorded checkpoint was reported found")
	}
}

// TestPIPE139m_WritingTheSameCheckpointTwiceIsIdempotent proves a retry
// carrying byte-for-byte identical binding, reason, and frontier is a no-op:
// same sequence and revision, no error, and ExpectedRevision does not even
// need to be known by the caller.
func TestPIPE139m_WritingTheSameCheckpointTwiceIsIdempotent(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9420)
	repositories := fixture.repositories
	input := PersistSemanticCheckpointFrontier{
		RunID: fixture.runID, TaskID: fixture.task.ID,
		Binding: pipe139mBinding(fixture), CheckpointReason: "verified suite passed",
		Work: pipe139mBaseWork(), ExpectedRevision: 0,
	}
	first, err := repositories.PersistSemanticCheckpointFrontier(t.Context(), input)
	if err != nil {
		t.Fatalf("first persist: %v", err)
	}
	// A naive retry does not know the resulting revision, so it replays with
	// the same ExpectedRevision it started with -- 0 -- and must still
	// succeed as a no-op rather than being refused as stale.
	second, err := repositories.PersistSemanticCheckpointFrontier(t.Context(), input)
	if err != nil {
		t.Fatalf("identical retry was refused rather than treated as idempotent: %v", err)
	}
	if first.Sequence != second.Sequence || first.Revision != second.Revision {
		t.Fatalf("idempotent retry advanced the checkpoint: first=%+v second=%+v", first, second)
	}
}

// TestPIPE139m_AGenuineAdvanceRequiresTheCurrentRevision proves that a
// checkpoint replacing an outstanding frontier with a smaller one (repair
// closed a category) requires the caller's ExpectedRevision to be current,
// and that the advance is visible on the next resume.
func TestPIPE139m_AGenuineAdvanceRequiresTheCurrentRevision(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9430)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)
	first, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: binding, CheckpointReason: "first verified suite passed",
			Work: pipe139mBaseWork(), ExpectedRevision: 0,
		},
	)
	if err != nil {
		t.Fatalf("first persist: %v", err)
	}

	advancedBinding := binding
	advancedBinding.TreeDigest = "tree-digest-two"
	closedWork := SemanticCheckpointFrontierWork{}

	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: advancedBinding, CheckpointReason: "repair closed the mutation category",
			Work: closedWork, ExpectedRevision: first.Revision + 1,
		},
	); err == nil {
		t.Fatal("an advance against a stale expected revision was accepted rather than refused")
	} else if !errors.Is(err, ErrStaleRevision) {
		t.Fatalf("error = %v, want ErrStaleRevision", err)
	}

	advanced, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: advancedBinding, CheckpointReason: "repair closed the mutation category",
			Work: closedWork, ExpectedRevision: first.Revision,
		},
	)
	if err != nil {
		t.Fatalf("genuine advance: %v", err)
	}
	if advanced.Sequence != first.Sequence+1 || advanced.Revision != first.Revision+1 {
		t.Fatalf("advanced sequence/revision = %d/%d, want %d/%d",
			advanced.Sequence, advanced.Revision, first.Sequence+1, first.Revision+1)
	}
	if advanced.Work.Any() {
		t.Fatalf("advanced work still reports outstanding: %+v", advanced.Work)
	}

	resumed, found, err := repositories.ResumeSemanticCheckpointFrontier(
		t.Context(), fixture.runID, advancedBinding,
	)
	if err != nil || !found {
		t.Fatalf("resuming the advanced checkpoint: found=%v err=%v", found, err)
	}
	if resumed.Work.Any() {
		t.Fatalf("resumed advanced work still reports outstanding: %+v", resumed.Work)
	}
}

// TestPIPE139m_AnAdvanceThatChangesBindingIdentityIsRefused proves that
// requirement revision and graph identity cannot drift under a run that has
// not been replanned -- only tree_digest and the frontier are expected to
// move between advances.
func TestPIPE139m_AnAdvanceThatChangesBindingIdentityIsRefused(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9440)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)
	first, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: binding, CheckpointReason: "verified", Work: pipe139mBaseWork(),
			ExpectedRevision: 0,
		},
	)
	if err != nil {
		t.Fatalf("first persist: %v", err)
	}

	drifted := binding
	drifted.RequirementRevision = binding.RequirementRevision + 1
	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: drifted, CheckpointReason: "verified", Work: pipe139mBaseWork(),
			ExpectedRevision: first.Revision,
		},
	); err == nil {
		t.Fatal("a drifted requirement revision was accepted rather than refused")
	} else if !errors.Is(err, ErrSemanticCheckpointFrontierBindingChanged) {
		t.Fatalf("error = %v, want ErrSemanticCheckpointFrontierBindingChanged", err)
	}
}

// TestPIPE139m_ABindingMismatchOnResumeIsRefusedWithATypedError proves the
// ticket's named requirement: a checkpoint whose requirement revision, graph
// hash, or tree digest disagrees with the run being resumed is refused, and
// the error names exactly which field mismatched rather than a generic
// failure.
func TestPIPE139m_ABindingMismatchOnResumeIsRefusedWithATypedError(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9450)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)
	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: binding, CheckpointReason: "verified", Work: pipe139mBaseWork(),
			ExpectedRevision: 0,
		},
	); err != nil {
		t.Fatalf("persist: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(SemanticCheckpointBinding) SemanticCheckpointBinding
		wantErr error
	}{
		{
			"requirement revision",
			func(b SemanticCheckpointBinding) SemanticCheckpointBinding {
				b.RequirementRevision++
				return b
			},
			ErrSemanticCheckpointFrontierRequirementRevisionMismatch,
		},
		{
			"graph revision",
			func(b SemanticCheckpointBinding) SemanticCheckpointBinding {
				b.GraphRevision++
				return b
			},
			ErrSemanticCheckpointFrontierGraphRevisionMismatch,
		},
		{
			"graph hash",
			func(b SemanticCheckpointBinding) SemanticCheckpointBinding {
				b.GraphHash = b.GraphHash + "-mutated"
				return b
			},
			ErrSemanticCheckpointFrontierGraphHashMismatch,
		},
		{
			"tree digest",
			func(b SemanticCheckpointBinding) SemanticCheckpointBinding {
				b.TreeDigest = b.TreeDigest + "-mutated"
				return b
			},
			ErrSemanticCheckpointFrontierTreeDigestMismatch,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			observed := testCase.mutate(binding)
			_, found, err := repositories.ResumeSemanticCheckpointFrontier(t.Context(), fixture.runID, observed)
			if err == nil {
				t.Fatalf("a mismatched %s was accepted rather than refused (found=%v)", testCase.name, found)
			}
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want %v", err, testCase.wantErr)
			}
			if !isErrConflict(err) {
				t.Fatalf("error = %v, want ErrConflict", err)
			}
		})
	}
}

// TestPIPE139m_ATruncatedFrontierIsRefusedRatherThanResumed builds the sharp
// case deliberately: a row whose blocking_category_names_json satisfies the
// array-length CHECK against blocking_category_count, but whose
// blocking_category_debt_json is missing an entry for one of those names --
// exactly what a crash mid-write, or a legacy writer this package does not
// control, could leave behind. No SQL CHECK constraint can express "these two
// JSON collections name the same set", so this proves the Go-level
// completeness check on the READ path refuses it rather than silently
// resuming a frontier that would drop the missing category's obligation.
func TestPIPE139m_ATruncatedFrontierIsRefusedRatherThanResumed(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9460)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)

	_, micros := repositories.timestamp()
	if _, err := repositories.database.sql.ExecContext(
		t.Context(),
		`INSERT INTO semantic_checkpoint_frontiers (
			run_id, task_id, requirement_revision, graph_revision, graph_hash,
			tree_digest, checkpoint_reason, gate, because, summary,
			blocking_summary, instruction, coverage_fingerprint, owed_cases,
			blocking_category_count, blocking_category_names_json,
			blocking_category_debt_json, presented_category_names_json,
			asked_for_cases, asked_for_documentation, asked_for_coverage,
			asked_for_adversarial, asked_for_mutation, asked_for_fuzz_target,
			asked_for_fuzz_repair, asked_for_property,
			sequence, revision, recorded_at_unix_micros, updated_at_unix_micros
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 2,
			'["atom-mutation","path-coverage"]', '{"atom-mutation":2}', '[]',
			0, 0, 0, 0, 1, 0, 0, 0, 1, 0, ?, ?)`,
		fixture.runID, fixture.task.ID,
		binding.RequirementRevision, binding.GraphRevision, binding.GraphHash,
		binding.TreeDigest, "captured mid-write", "atom-mutation",
		"its tests cannot detect a defect", "s", "s", "fix it", "", 0,
		micros, micros,
	); err != nil {
		t.Fatalf("constructing a deliberately truncated row: %v", err)
	}

	_, found, err := repositories.ResumeSemanticCheckpointFrontier(t.Context(), fixture.runID, binding)
	if err == nil {
		t.Fatalf("a truncated frontier was resumed rather than refused (found=%v)", found)
	}
	if !errors.Is(err, ErrCorrupt) {
		t.Fatalf("error = %v, want ErrCorrupt", err)
	}
	if !errors.Is(err, ErrSemanticCheckpointFrontierTruncated) {
		t.Fatalf("error = %v, want it to wrap ErrSemanticCheckpointFrontierTruncated", err)
	}
}

// TestPIPE139m_PersistRefusesAnIncompleteFrontierBeforeAnySQLRuns proves the
// write side also refuses a caller-constructed incomplete frontier, rather
// than relying solely on the read-side check.
func TestPIPE139m_PersistRefusesAnIncompleteFrontierBeforeAnySQLRuns(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9470)
	incomplete := pipe139mBaseWork()
	delete(incomplete.BlockingCategoryDebt, "path-coverage")

	_, err := fixture.repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: pipe139mBinding(fixture), CheckpointReason: "verified",
			Work: incomplete, ExpectedRevision: 0,
		},
	)
	if err == nil {
		t.Fatal("an incomplete frontier was persisted rather than refused")
	}
	if !errors.Is(err, ErrSemanticCheckpointFrontierTruncated) {
		t.Fatalf("error = %v, want ErrSemanticCheckpointFrontierTruncated", err)
	}
}

// TestPIPE139m_ResumingAnOutstandingFrontierNeverMarksItSatisfied proves the
// R36-SPINE-009-style hazard this ticket shares: resuming must not silently
// clear a gate that was never actually satisfied before the crash.
func TestPIPE139m_ResumingAnOutstandingFrontierNeverMarksItSatisfied(t *testing.T) {
	fixture := createBoundAgentRunFixture(t, 9480)
	repositories := fixture.repositories
	binding := pipe139mBinding(fixture)
	work := pipe139mBaseWork()
	if !work.Any() {
		t.Fatal("test fixture work must itself be outstanding")
	}
	if _, err := repositories.PersistSemanticCheckpointFrontier(
		t.Context(),
		PersistSemanticCheckpointFrontier{
			RunID: fixture.runID, TaskID: fixture.task.ID,
			Binding: binding, CheckpointReason: "verified", Work: work,
			ExpectedRevision: 0,
		},
	); err != nil {
		t.Fatalf("persist: %v", err)
	}

	resumed, found, err := repositories.ResumeSemanticCheckpointFrontier(t.Context(), fixture.runID, binding)
	if err != nil || !found {
		t.Fatalf("resume: found=%v err=%v", found, err)
	}
	if !resumed.Work.Any() {
		t.Fatal("resume marked an outstanding frontier as satisfied")
	}
	if resumed.Work.Gate != "atom-mutation" {
		t.Fatalf("resumed gate = %q, want %q", resumed.Work.Gate, "atom-mutation")
	}
	if resumed.Work.BlockingCategoryDebt["atom-mutation"] != 2 {
		t.Fatalf("resumed atom-mutation debt = %d, want 2", resumed.Work.BlockingCategoryDebt["atom-mutation"])
	}
}
