package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-059. Two prohibitions are harmless pairwise; they are a problem only when
// jointly exhaustive, which no pairwise check can see. The escape must never be
// a silent drop.

func deadlockRejection(t *testing.T, seed int, key string) NegativeRejection {
	t.Helper()
	return NegativeRejection{CollisionKey: key, ArtifactID: testMemoryArtifactID(t, seed)}
}

// TestDetectNegativeDeadlock_NeedsKConsecutiveDistinctProhibitions.
func TestDetectNegativeDeadlock_NeedsKConsecutiveDistinctProhibitions(t *testing.T) {
	three := []NegativeRejection{
		deadlockRejection(t, 8600, "build"),
		deadlockRejection(t, 8610, "build"),
		deadlockRejection(t, 8620, "build"),
	}
	deadlock := DetectNegativeDeadlock(three, DefaultNegativeDeadlockThreshold)
	if !deadlock.Detected {
		t.Fatal("three attempts each blocked by a different prohibition on one subject is a deadlock")
	}
	if deadlock.CollisionKey != "build" {
		t.Fatalf("key = %q, want the subject with no legal answer", deadlock.CollisionKey)
	}
	if deadlock.Trigger != SuspensionTriggerConsecutiveRejections {
		t.Fatalf("trigger = %q", deadlock.Trigger)
	}
	// Newest first: an older prohibition has survived more runs uncontradicted,
	// so suspending it is the more dangerous choice.
	if deadlock.Suspend[0] != three[2].ArtifactID || deadlock.Suspend[2] != three[0].ArtifactID {
		t.Fatalf("suspend order = %v, want newest first", deadlock.Suspend)
	}
}

// TestDetectNegativeDeadlock_OneRuleHitRepeatedlyIsNotADeadlock: that is the
// system working, not a set with no legal answer.
func TestDetectNegativeDeadlock_OneRuleHitRepeatedlyIsNotADeadlock(t *testing.T) {
	same := deadlockRejection(t, 8630, "build")
	if DetectNegativeDeadlock([]NegativeRejection{same, same, same},
		DefaultNegativeDeadlockThreshold).Detected {
		t.Fatal("one prohibition blocking three attempts was read as exhaustion")
	}
}

// TestDetectNegativeDeadlock_ProhibitionsOnDifferentSubjectsAreABusyRun.
func TestDetectNegativeDeadlock_ProhibitionsOnDifferentSubjectsAreABusyRun(t *testing.T) {
	mixed := []NegativeRejection{
		deadlockRejection(t, 8640, "build"),
		deadlockRejection(t, 8650, "test"),
		deadlockRejection(t, 8660, "build"),
	}
	if DetectNegativeDeadlock(mixed, DefaultNegativeDeadlockThreshold).Detected {
		t.Fatal("three prohibitions on three questions was read as one question with no answer")
	}
}

// TestDetectNegativeDeadlock_ReadsTheMostRecentWindow: a deadlock is a fact
// about where the run is NOW, and a window the run already escaped is not one.
func TestDetectNegativeDeadlock_ReadsTheMostRecentWindow(t *testing.T) {
	escaped := []NegativeRejection{
		deadlockRejection(t, 8670, "build"),
		deadlockRejection(t, 8680, "build"),
		deadlockRejection(t, 8690, "build"),
		deadlockRejection(t, 8700, "test"),
	}
	if DetectNegativeDeadlock(escaped, DefaultNegativeDeadlockThreshold).Detected {
		t.Fatal("an older window the run already moved past was reported as current")
	}
}

// TestDetectNegativeDeadlock_TooFewAttemptsDecideNothing: two is a coincidence.
func TestDetectNegativeDeadlock_TooFewAttemptsDecideNothing(t *testing.T) {
	two := []NegativeRejection{
		deadlockRejection(t, 8710, "build"),
		deadlockRejection(t, 8720, "build"),
	}
	if DetectNegativeDeadlock(two, DefaultNegativeDeadlockThreshold).Detected {
		t.Fatal("two consecutive prohibitions were read as exhaustion")
	}
	if DetectNegativeDeadlock(nil, 0).Detected {
		t.Fatal("an empty history reported a deadlock")
	}
}

type suspensionFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	episode      Episode
	artifactID   domain.MemoryArtifactID
}

func newSuspensionFixture(t *testing.T, seed int) *suspensionFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	return &suspensionFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		episode:    episode,
		artifactID: createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+30),
	}
}

func (fixture *suspensionFixture) suspend(t *testing.T, id string) error {
	t.Helper()
	return fixture.repositories.SuspendNegativeForRun(t.Context(), SuspendNegativeForRun{
		ID: id, ProjectID: fixture.projectID, EpisodeID: fixture.episode.ID,
		ArtifactID: fixture.artifactID, CollisionKey: "build",
		Trigger:        SuspensionTriggerConsecutiveRejections,
		ReasonRedacted: "three consecutive attempts were each blocked by a different prohibition",
	})
}

// TestSuspendNegativeForRun_RecordsWhichProhibitionStoppedApplying is the whole
// point: "the run proceeded" and "the run proceeded because a prohibition was
// lifted" must be different facts in the record.
func TestSuspendNegativeForRun_RecordsWhichProhibitionStoppedApplying(t *testing.T) {
	fixture := newSuspensionFixture(t, 8800)
	if err := fixture.suspend(t, "suspension-8800"); err != nil {
		t.Fatal(err)
	}
	suspensions, err := fixture.repositories.ListSuspendedNegativesForEpisode(
		t.Context(), fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(suspensions) != 1 {
		t.Fatalf("suspensions = %#v, want the one lifted prohibition", suspensions)
	}
	switch {
	case suspensions[0].ArtifactID != fixture.artifactID:
		t.Fatalf("artifact = %s", suspensions[0].ArtifactID)
	case suspensions[0].CollisionKey != "build":
		t.Fatalf("key = %q, want the subject with no legal answer", suspensions[0].CollisionKey)
	case suspensions[0].ReasonRedacted == "":
		t.Fatal("a prohibition stopped applying and recorded no reason: that is the silent drop")
	}
}

// TestSuspendNegativeForRun_RefusesASuspensionWithNoStatedReason.
func TestSuspendNegativeForRun_RefusesASuspensionWithNoStatedReason(t *testing.T) {
	fixture := newSuspensionFixture(t, 8810)
	err := fixture.repositories.SuspendNegativeForRun(t.Context(), SuspendNegativeForRun{
		ID: "suspension-8810", ProjectID: fixture.projectID, EpisodeID: fixture.episode.ID,
		ArtifactID: fixture.artifactID, CollisionKey: "build",
		Trigger: SuspensionTriggerConsecutiveRejections,
	})
	if err == nil {
		t.Fatal("a prohibition was lifted with no stated reason")
	}
	// And an undeclared trigger cannot lift one either.
	err = fixture.repositories.SuspendNegativeForRun(t.Context(), SuspendNegativeForRun{
		ID: "suspension-8811", ProjectID: fixture.projectID, EpisodeID: fixture.episode.ID,
		ArtifactID: fixture.artifactID, CollisionKey: "build",
		Trigger: "because-i-said-so", ReasonRedacted: "the run wanted to proceed",
	})
	if err == nil {
		t.Fatal("an undeclared trigger lifted a prohibition")
	}
}

// TestSuspendNegativeForRun_DoesNotOutliveItsEpisode: an episode is one
// attempt, and the next opens its own and inherits nothing.
func TestSuspendNegativeForRun_DoesNotOutliveItsEpisode(t *testing.T) {
	ctx := t.Context()
	fixture := newSuspensionFixture(t, 8820)
	if err := fixture.suspend(t, "suspension-8820"); err != nil {
		t.Fatal(err)
	}

	next, err := fixture.repositories.OpenEpisode(ctx, OpenEpisode{
		ID: testEpisodeID(t, 8825), ProjectID: fixture.projectID,
		RepositoryID: fixture.repositoryID, TaskID: fixture.episode.TaskID,
		Attempt:                  2,
		FingerprintSchemaVersion: fixture.episode.FingerprintSchemaVersion,
		FingerprintHash:          fixture.episode.FingerprintHash,
		StartingRevision:         "deadbeefcafefeed",
		IdempotencyKey:           "suspension-next-attempt",
	})
	if err != nil {
		t.Fatal(err)
	}
	carried, err := fixture.repositories.ListSuspendedNegativesForEpisode(ctx, next.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(carried) != 0 {
		t.Fatalf("the next attempt inherited %d suspension(s): a lifted prohibition must not outlive its run",
			len(carried))
	}
}

// TestSuspendNegativeForRun_IsIdempotentAndImmutable: suspending the same
// prohibition twice in one run is the same fact, and rewriting the record would
// make which prohibitions were lifted unfalsifiable.
func TestSuspendNegativeForRun_IsIdempotentAndImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newSuspensionFixture(t, 8830)
	if err := fixture.suspend(t, "suspension-8830"); err != nil {
		t.Fatal(err)
	}
	if err := fixture.suspend(t, "suspension-8831"); err != nil {
		t.Fatal(err)
	}
	suspensions, err := fixture.repositories.ListSuspendedNegativesForEpisode(ctx, fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(suspensions) != 1 {
		t.Fatalf("suspensions = %d, want one: suspending the same prohibition twice is one fact", len(suspensions))
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_negative_suspensions SET reason_redacted = 'rewritten'`); err == nil {
		t.Fatal("a suspension record was rewritten")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`DELETE FROM memory_negative_suspensions`); err == nil {
		t.Fatal("a suspension record was deleted")
	}
}

// TestSuspendNegativeForRun_RefusesAnotherProjectsEpisode.
func TestSuspendNegativeForRun_RefusesAnotherProjectsEpisode(t *testing.T) {
	fixture := newSuspensionFixture(t, 8840)
	other := newSuspensionFixture(t, 8850)
	err := fixture.repositories.SuspendNegativeForRun(t.Context(), SuspendNegativeForRun{
		ID: "suspension-cross", ProjectID: fixture.projectID, EpisodeID: other.episode.ID,
		ArtifactID: fixture.artifactID, CollisionKey: "build",
		Trigger: SuspensionTriggerAgentReported, ReasonRedacted: "every option is prohibited",
	})
	if err == nil {
		t.Fatal("a suspension was filed against another project's episode")
	}
}
