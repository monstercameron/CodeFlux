package storage

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-021 / MEM-021a. §31's Advisory Lesson Failure investigation: attempt N
// is the clean arm and attempt N+1 the exposed arm, and a pair whose rung
// moved between the two proves nothing and is excluded from confirming
// anything (docs/plan.md §31; docs/memory-subsystem.md §4.11a).

type lessonArmPairFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
}

func newLessonArmPairFixture(t *testing.T, seed int) *lessonArmPairFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return &lessonArmPairFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
	}
}

// mustOpenLessonArmPairEpisode opens a fresh thread, task, and episode inside
// the fixture's existing project/repository, so multiple independent "runs"
// can be created against the SAME database -- required to test that two
// pairs from two different runs are kept apart rather than blended.
func (fixture *lessonArmPairFixture) mustOpenLessonArmPairEpisode(t *testing.T, seed int) Episode {
	t.Helper()
	ctx := context.Background()
	threadID := testThreadID(t, seed)
	if _, err := fixture.repositories.CreateThread(ctx, CreateThread{
		ID: threadID, ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID,
		Title: "Lesson arm pair fixture",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := fixture.repositories.CreateTask(ctx, CreateTask{
		ID: testTaskID(t, seed+1), ThreadID: threadID, RepositoryID: fixture.repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: fmt.Sprintf("lesson-arm-task-%d", seed),
	})
	if err != nil {
		t.Fatal(err)
	}
	return mustOpenEpisode(t, fixture.repositories, seed+2, fixture.projectID, fixture.repositoryID, task)
}

// mustMintAdvisoryRevision mints a memory artifact revision to stand in for
// the advisory pattern (or its origin hypothesis) an exposed arm's send-back
// carried. Storage only needs a real memory_artifact_revisions row to satisfy
// the foreign key; which content kind mints it is not this table's concern.
func (fixture *lessonArmPairFixture) mustMintAdvisoryRevision(
	t *testing.T, episodeID domain.EpisodeID, deterministicSeed string,
) domain.MemoryArtifactRevisionID {
	t.Helper()
	content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: fixture.repositoryID,
		Statement:  "The parser seems to mishandle an empty input: " + deterministicSeed,
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	minted, err := fixture.repositories.UpsertExtractedMemoryFact(context.Background(), UpsertExtractedMemoryFact{
		ProjectID: fixture.projectID, Content: content,
		DeterministicSeed: deterministicSeed, SupportingEpisode: &episodeID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return minted.RevisionID
}

func hex64(seed int) string {
	return fmt.Sprintf("%064x", seed+1)
}

func validLessonArmPairInput(
	episodeID domain.EpisodeID,
	revisionID domain.MemoryArtifactRevisionID,
	gateName string,
	cleanRung, exposedRung string,
	cleanAttempt uint64,
	seed int,
) RecordMemoryLessonArmPair {
	return RecordMemoryLessonArmPair{
		EpisodeID: episodeID, GateName: gateName, ArtifactRevisionID: revisionID,
		Clean:                              MemoryLessonArm{AttemptNumber: cleanAttempt, Rung: cleanRung},
		Exposed:                            MemoryLessonArm{AttemptNumber: cleanAttempt + 1, Rung: exposedRung},
		InheritedEditsDigestSHA256:         hex64(seed),
		InheritedFailureOutputDigestSHA256: hex64(seed + 1000),
		IdempotencyKey:                     fmt.Sprintf("lesson-arm-pair-%d", seed),
	}
}

// --- MEM-021: recording, stamped rungs, and voiding on a rung change ---

func TestMEM021_SameRungPairIsValidAndConfirms(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 100)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 100)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "same-rung")

	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 1)
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
		t.Fatalf("RecordMemoryLessonArmPair() error = %v", err)
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 {
		t.Fatalf("len(pairs) = %d, want 1", len(pairs))
	}
	pair := pairs[0]
	if pair.Void() {
		t.Fatalf("pair.Void() = true, want false for two arms at the same rung")
	}
	if pair.VoidReason != LessonArmPairValid {
		t.Fatalf("pair.VoidReason = %q, want empty", pair.VoidReason)
	}
	if pair.Clean.Rung != "small-model" || pair.Exposed.Rung != "small-model" {
		t.Fatalf("stamped rungs = (%q, %q), want (small-model, small-model)", pair.Clean.Rung, pair.Exposed.Rung)
	}
	if pair.Clean.AttemptNumber != 1 || pair.Exposed.AttemptNumber != 2 {
		t.Fatalf("stamped attempts = (%d, %d), want (1, 2)", pair.Clean.AttemptNumber, pair.Exposed.AttemptNumber)
	}

	count, err := fixture.repositories.CountConfirmingMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("CountConfirmingMemoryLessonArmPairs() = %d, want 1", count)
	}
	confirmed, err := fixture.repositories.MemoryLessonArmPairsConfirm(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if !confirmed {
		t.Fatal("MemoryLessonArmPairsConfirm() = false, want true for a single valid pair")
	}
}

func TestMEM021_RungChangeBetweenArmsVoidsThePair(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 110)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 110)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "rung-changed")

	// Escalation triggers on the same gate failing repeatedly, exactly when
	// the advisory is admitted, so the collision this models is the common
	// case, not the edge case (§31).
	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "large-model", 1, 2)
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
		t.Fatalf("RecordMemoryLessonArmPair() error = %v", err)
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 {
		t.Fatalf("len(pairs) = %d, want 1: a void pair must not silently become a single-arm observation", len(pairs))
	}
	pair := pairs[0]
	if !pair.Void() {
		t.Fatal("pair.Void() = false, want true when the two arms ran at different rungs")
	}
	if pair.VoidReason != LessonArmPairVoidRungChanged {
		t.Fatalf("pair.VoidReason = %q, want %q", pair.VoidReason, LessonArmPairVoidRungChanged)
	}
	// The pair still records BOTH arms in full -- voiding a pair is not the
	// same as dropping half of it.
	if pair.Clean.Rung != "small-model" || pair.Exposed.Rung != "large-model" {
		t.Fatalf("stamped rungs = (%q, %q), want (small-model, large-model)", pair.Clean.Rung, pair.Exposed.Rung)
	}
	if pair.Clean.AttemptNumber != 1 || pair.Exposed.AttemptNumber != 2 {
		t.Fatalf("stamped attempts = (%d, %d), want (1, 2)", pair.Clean.AttemptNumber, pair.Exposed.AttemptNumber)
	}
	if pair.InheritedEditsDigestSHA256 == "" || pair.InheritedFailureOutputDigestSHA256 == "" {
		t.Fatal("a void pair must still record what it inherited")
	}
}

func TestMEM021_ExposedArmMustBeTheAttemptImmediatelyAfterClean(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 120)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 120)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "non-consecutive")

	input := RecordMemoryLessonArmPair{
		EpisodeID: episode.ID, GateName: "adversarial", ArtifactRevisionID: revisionID,
		Clean:                              MemoryLessonArm{AttemptNumber: 1, Rung: "small-model"},
		Exposed:                            MemoryLessonArm{AttemptNumber: 3, Rung: "small-model"},
		InheritedEditsDigestSHA256:         hex64(3),
		InheritedFailureOutputDigestSHA256: hex64(4),
		IdempotencyKey:                     "lesson-arm-pair-gap",
	}
	err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input)
	if err == nil {
		t.Fatal("RecordMemoryLessonArmPair() error = nil, want a refusal for a non-consecutive attempt pair")
	}

	pairs, listErr := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(pairs) != 0 {
		t.Fatalf("len(pairs) = %d, want 0: a refused pair must not be written", len(pairs))
	}
}

func TestMEM021_IdempotentRetryDoesNotDuplicate(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 130)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 130)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "idempotent-retry")

	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 5)
	for i := 0; i < 2; i++ {
		if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
			t.Fatalf("RecordMemoryLessonArmPair() attempt %d error = %v", i, err)
		}
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 {
		t.Fatalf("len(pairs) = %d, want 1 after two identical writes", len(pairs))
	}
}

// --- MEM-021a: inheritance is required, void pairs are excluded from
// confirmation, and pairs from different runs are not mixed. ---

func TestMEM021a_MissingInheritedEditsDigestIsRefused(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 200)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 200)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "missing-edits")

	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 6)
	input.InheritedEditsDigestSHA256 = ""
	err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input)
	if !errors.Is(err, ErrLessonArmPairMissingInheritance) {
		t.Fatalf("RecordMemoryLessonArmPair() error = %v, want ErrLessonArmPairMissingInheritance", err)
	}

	pairs, listErr := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(pairs) != 0 {
		t.Fatalf("len(pairs) = %d, want 0: a pair missing what it inherited must not be written", len(pairs))
	}
}

func TestMEM021a_MissingInheritedFailureOutputDigestIsRefused(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 210)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 210)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "missing-failure-output")

	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 7)
	input.InheritedFailureOutputDigestSHA256 = "not-a-real-digest"
	err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input)
	if !errors.Is(err, ErrLessonArmPairMissingInheritance) {
		t.Fatalf("RecordMemoryLessonArmPair() error = %v, want ErrLessonArmPairMissingInheritance", err)
	}

	pairs, listErr := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(pairs) != 0 {
		t.Fatalf("len(pairs) = %d, want 0", len(pairs))
	}
}

func TestMEM021a_VoidPairExcludedFromConfirmationCount(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 300)
	revisionEpisode := fixture.mustOpenLessonArmPairEpisode(t, 300)
	revisionID := fixture.mustMintAdvisoryRevision(t, revisionEpisode.ID, "mixed-fixture")

	// Three valid pairs, two void pairs, all confirming (or not) the SAME
	// advisory revision. Each pair needs its own episode because the void
	// ones must still be full, independent runs -- not a single episode
	// reused, which would blur exactly the isolation this test checks.
	validCount := 0
	seed := 301
	for i := 0; i < 3; i++ {
		episode := fixture.mustOpenLessonArmPairEpisode(t, seed)
		input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, seed)
		if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
			t.Fatal(err)
		}
		validCount++
		seed += 10
	}
	for i := 0; i < 2; i++ {
		episode := fixture.mustOpenLessonArmPairEpisode(t, seed)
		input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "large-model", 1, seed)
		if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
			t.Fatal(err)
		}
		seed += 10
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 5 {
		t.Fatalf("len(pairs) = %d, want 5: every recorded pair, valid and void, stays on the record", len(pairs))
	}
	voided := 0
	for _, pair := range pairs {
		if pair.Void() {
			voided++
		}
	}
	if voided != 2 {
		t.Fatalf("voided pairs = %d, want 2", voided)
	}

	count, err := fixture.repositories.CountConfirmingMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if count != validCount {
		t.Fatalf("CountConfirmingMemoryLessonArmPairs() = %d, want %d (the valid count exactly, not %d)",
			count, validCount, len(pairs))
	}
}

func TestMEM021a_AdvisoryConfirmedOnlyByVoidPairsIsNotConfirmed(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 400)
	revisionEpisode := fixture.mustOpenLessonArmPairEpisode(t, 400)
	revisionID := fixture.mustMintAdvisoryRevision(t, revisionEpisode.ID, "only-void")

	seed := 401
	for i := 0; i < 3; i++ {
		episode := fixture.mustOpenLessonArmPairEpisode(t, seed)
		input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "large-model", 1, seed)
		if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
			t.Fatal(err)
		}
		seed += 10
	}

	count, err := fixture.repositories.CountConfirmingMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("CountConfirmingMemoryLessonArmPairs() = %d, want 0 when every recorded pair is void", count)
	}
	confirmed, err := fixture.repositories.MemoryLessonArmPairsConfirm(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed {
		t.Fatal("MemoryLessonArmPairsConfirm() = true, want false: an advisory confirmed only by void pairs is not confirmed")
	}
}

func TestMEM021a_PairsFromDifferentRunsAreNotMixed(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 500)
	firstEpisode := fixture.mustOpenLessonArmPairEpisode(t, 500)
	secondEpisode := fixture.mustOpenLessonArmPairEpisode(t, 510)
	revisionID := fixture.mustMintAdvisoryRevision(t, firstEpisode.ID, "two-runs")

	first := validLessonArmPairInput(firstEpisode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 501)
	second := validLessonArmPairInput(secondEpisode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 511)
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), second); err != nil {
		t.Fatal(err)
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 2 {
		t.Fatalf("len(pairs) = %d, want 2: one pair per run, kept apart rather than blended", len(pairs))
	}
	episodeIDs := map[domain.EpisodeID]int{}
	for _, pair := range pairs {
		episodeIDs[pair.EpisodeID]++
	}
	if episodeIDs[firstEpisode.ID] != 1 || episodeIDs[secondEpisode.ID] != 1 {
		t.Fatalf("episode counts = %#v, want exactly one pair per episode", episodeIDs)
	}

	count, err := fixture.repositories.CountConfirmingMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("CountConfirmingMemoryLessonArmPairs() = %d, want 2", count)
	}
}

// --- Adversarial: a caller that bypasses the Go API and writes to the table
// directly must still be refused by the schema itself, not merely trusted to
// have computed void_reason correctly. Historical evidence tables in this
// subsystem are immutable by design; a writer that could edit or delete a
// pair after the fact could quietly rewrite what a run actually did.

func TestMEM021_DatabaseRejectsAVoidReasonThatDisagreesWithTheRungs(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 600)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 600)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "trigger-guard")

	insert := `INSERT INTO memory_lesson_arm_pairs (
		episode_id, gate_name, clean_attempt_number, clean_rung,
		exposed_attempt_number, exposed_rung, artifact_revision_id,
		inherited_edits_digest_sha256, inherited_failure_output_digest_sha256,
		void_reason, recorded_at_unix_micros, idempotency_key
	) VALUES (?, 'adversarial', 1, 'small-model', 2, 'small-model', ?, ?, ?, 'rung-changed', 0, 'raw-1')`
	_, err := fixture.repositories.database.sql.ExecContext(
		t.Context(), insert, episode.ID, revisionID, hex64(900), hex64(901),
	)
	if err == nil {
		t.Fatal("raw INSERT with matching rungs but void_reason = rung-changed succeeded, want the trigger to reject it")
	}

	insertOpposite := `INSERT INTO memory_lesson_arm_pairs (
		episode_id, gate_name, clean_attempt_number, clean_rung,
		exposed_attempt_number, exposed_rung, artifact_revision_id,
		inherited_edits_digest_sha256, inherited_failure_output_digest_sha256,
		void_reason, recorded_at_unix_micros, idempotency_key
	) VALUES (?, 'adversarial', 1, 'small-model', 2, 'large-model', ?, ?, ?, NULL, 0, 'raw-2')`
	_, err = fixture.repositories.database.sql.ExecContext(
		t.Context(), insertOpposite, episode.ID, revisionID, hex64(902), hex64(903),
	)
	if err == nil {
		t.Fatal("raw INSERT with differing rungs but void_reason = NULL succeeded, want the trigger to reject it")
	}

	pairs, listErr := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(pairs) != 0 {
		t.Fatalf("len(pairs) = %d, want 0: neither malformed raw write should have persisted", len(pairs))
	}
}

func TestMEM021_RecordedPairsAreImmutable(t *testing.T) {
	fixture := newLessonArmPairFixture(t, 700)
	episode := fixture.mustOpenLessonArmPairEpisode(t, 700)
	revisionID := fixture.mustMintAdvisoryRevision(t, episode.ID, "immutable")

	input := validLessonArmPairInput(episode.ID, revisionID, "adversarial", "small-model", "small-model", 1, 999)
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
		t.Fatal(err)
	}

	if _, err := fixture.repositories.database.sql.ExecContext(
		t.Context(),
		`UPDATE memory_lesson_arm_pairs SET clean_rung = 'rewritten' WHERE episode_id = ?`,
		episode.ID,
	); err == nil {
		t.Fatal("UPDATE against a recorded lesson arm pair succeeded, want it refused")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(
		t.Context(),
		`DELETE FROM memory_lesson_arm_pairs WHERE episode_id = ?`,
		episode.ID,
	); err == nil {
		t.Fatal("DELETE against a recorded lesson arm pair succeeded, want it refused")
	}

	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 || pairs[0].Clean.Rung != "small-model" {
		t.Fatalf("pairs = %#v, want the original recorded row untouched", pairs)
	}
}
