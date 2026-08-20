package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// MEM-060. A recipe that works for one repository and fails for another is not
// false -- it is true with a missing predicate. Narrowing is safer than
// quarantine because it is testable against history, and quarantine is not.

type narrowingFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	otherRepoID  domain.RepositoryID
	task         Task
	episode      Episode
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
	queryID      string
}

func newNarrowingFixture(t *testing.T, seed int) *narrowingFixture {
	t.Helper()
	ctx := t.Context()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	otherRepoID := testRepositoryID(t, seed+2)
	if _, err := repositories.CreateRepository(ctx, CreateRepository{
		ID: otherRepoID, ProjectID: projectID,
		CanonicalPath: "/fixture/" + otherRepoID.String(),
		GitIdentity:   "git-" + otherRepoID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+30)
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &narrowingFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		otherRepoID: otherRepoID, task: task, episode: episode,
		artifactID: artifactID, revisionID: revision.RevisionID,
		queryID: "narrowing-query-" + task.ID.String(),
	}
}

// recordHelp records that some episode in a repository used this memory, which
// is what the replay guard reads.
func (fixture *narrowingFixture) recordHelp(
	t *testing.T, repositoryID domain.RepositoryID, seed int, action retrievalgate.AgentInfluenceAction,
) {
	t.Helper()
	ctx := t.Context()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateThread(ctx, CreateThread{
		ID: threadID, ProjectID: fixture.projectID, RepositoryID: repositoryID,
		Title: "Narrowing fixture",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateTask(ctx, CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "narrowing-task-" + taskID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	episode, err := fixture.repositories.OpenEpisode(ctx, OpenEpisode{
		ID: testEpisodeID(t, seed), ProjectID: fixture.projectID, RepositoryID: repositoryID,
		TaskID: taskID, Attempt: 1, FingerprintSchemaVersion: 1,
		FingerprintHash:  strings.Repeat("e", 64),
		StartingRevision: "deadbeefcafefeed",
		IdempotencyKey:   "narrowing-episode-" + taskID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	queryID := "narrowing-query-" + taskID.String()
	if err := fixture.repositories.CreateMemoryRetrievalQuery(ctx, CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: fixture.projectID, TaskID: &taskID,
		FingerprintSchemaVersion: 1, QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	candidateID := "narrowing-candidate-" + taskID.String()
	if err := fixture.repositories.CreateMemoryRetrievalCandidate(ctx, CreateMemoryRetrievalCandidate{
		ID: candidateID, QueryID: queryID, RevisionID: fixture.revisionID, Rank: 1,
		Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.RecordEpisodeMemoryInfluence(ctx, RecordEpisodeMemoryInfluence{
		ID: "narrowing-influence-" + taskID.String(), EpisodeID: episode.ID,
		CandidateID: candidateID, Action: action,
		JustificationRedacted: "the run acted on this memory",
		IdempotencyKey:        "narrowing-influence-" + taskID.String(),
	}); err != nil {
		t.Fatal(err)
	}
}

// TestNarrowMemoryArtifactToRepository_RefusesToExcludeAHelpedEpisode is the
// guard that makes narrowing safer than quarantine.
func TestNarrowMemoryArtifactToRepository_RefusesToExcludeAHelpedEpisode(t *testing.T) {
	fixture := newNarrowingFixture(t, 9600)
	fixture.recordHelp(t, fixture.otherRepoID, 9640, retrievalgate.AgentInfluenceActionUsed)

	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = fixture.repositories.NarrowMemoryArtifactToRepository(t.Context(),
		fixture.artifactID, fixture.repositoryID, newRevisionID,
		"it failed in the other repository")
	if err == nil {
		t.Fatal("a narrowing excluded a repository where the memory was demonstrably used")
	}
	if !strings.Contains(err.Error(), "was used") {
		t.Fatalf("error = %v, want it to name the episode the narrowing would have excluded", err)
	}
}

// TestNarrowMemoryArtifactToRepository_ARejectionIsNotEvidenceItApplied.
//
// A run that DECLINED the memory is not evidence the memory applied there, so
// it must not block a narrowing.
func TestNarrowMemoryArtifactToRepository_ARejectionIsNotEvidenceItApplied(t *testing.T) {
	fixture := newNarrowingFixture(t, 9700)
	fixture.recordHelp(t, fixture.otherRepoID, 9740, retrievalgate.AgentInfluenceActionRejected)

	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.NarrowMemoryArtifactToRepository(t.Context(),
		fixture.artifactID, fixture.repositoryID, newRevisionID,
		"it does not apply there"); err != nil {
		t.Fatalf("a narrowing was blocked by a run that declined the memory: %v", err)
	}
}

// TestNarrowMemoryArtifactToRepository_MintsACandidateRevisionThatIsNotACorrection.
//
// The narrowed claim must re-earn authority, and a new revision starts at
// candidate by construction -- which is the demotion the ticket asks for
// WITHOUT an edge back into candidate that the lattice deliberately lacks. And
// the inspector must not report a person's correction that never happened.
func TestNarrowMemoryArtifactToRepository_MintsACandidateRevisionThatIsNotACorrection(t *testing.T) {
	ctx := t.Context()
	fixture := newNarrowingFixture(t, 9800)
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}

	narrowed, err := fixture.repositories.NarrowMemoryArtifactToRepository(ctx,
		fixture.artifactID, fixture.repositoryID, newRevisionID, "narrowed to where it holds")
	if err != nil {
		t.Fatal(err)
	}
	if narrowed.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate: a narrowed claim re-earns authority", narrowed.Maturity)
	}
	if narrowed.RevisionNumber != 2 {
		t.Fatalf("revision = %d, want a successor", narrowed.RevisionNumber)
	}

	origin, err := fixture.repositories.MemoryRevisionOriginFor(ctx, newRevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if origin != MemoryRevisionFromNarrowing {
		t.Fatalf("origin = %q, want narrowing: the inspector must not report a correction nobody made", origin)
	}

	// The predicate lands on the NEW revision, not the prior one: attaching it
	// to the prior would narrow a revision whose maturity was earned without it.
	predicates, err := fixture.repositories.ListMemoryArtifactApplicabilityPredicates(ctx, newRevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(predicates) != 1 || predicates[0].PredicateKind != ApplicabilityPredicateRepositoryMatch {
		t.Fatalf("predicates = %#v, want one repository-match predicate", predicates)
	}
	if predicates[0].UnknownFieldBehavior != ApplicabilityUnknownFieldReject {
		t.Fatalf("unknown-field behaviour = %q, want reject: a narrowing that cannot be evaluated must not apply",
			predicates[0].UnknownFieldBehavior)
	}
	prior, err := fixture.repositories.ListMemoryArtifactApplicabilityPredicates(ctx, fixture.revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(prior) != 0 {
		t.Fatalf("the prior revision gained %d predicate(s) it never earned", len(prior))
	}
}

// TestMemoryRevisionOrigin_ExistingCorrectionsKeepTheirLabel: the migration
// backfills from the boolean, so no correction loses its label.
func TestMemoryRevisionOrigin_ExistingCorrectionsKeepTheirLabel(t *testing.T) {
	ctx := t.Context()
	fixture := newNarrowingFixture(t, 9900)
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "a person reworded this",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifactCorrection(ctx, CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.revisionID, NewRevisionID: newRevisionID,
		CorrectedContent: content, IdempotencyKey: "narrowing-correction",
	}); err != nil {
		t.Fatal(err)
	}
	origin, err := fixture.repositories.MemoryRevisionOriginFor(ctx, newRevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if origin != MemoryRevisionFromUserCorrection {
		t.Fatalf("origin = %q, want user-correction", origin)
	}
	// And a first revision is extraction, not a correction.
	first, err := fixture.repositories.MemoryRevisionOriginFor(ctx, fixture.revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if first != MemoryRevisionFromExtraction {
		t.Fatalf("origin = %q, want extraction for a first revision", first)
	}
}

// TestNarrowMemoryArtifactToRepository_RefusesAnUnexplainedNarrowing: a
// narrowing nobody explained cannot be reviewed later.
func TestNarrowMemoryArtifactToRepository_RefusesAnUnexplainedNarrowing(t *testing.T) {
	fixture := newNarrowingFixture(t, 9950)
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.NarrowMemoryArtifactToRepository(t.Context(),
		fixture.artifactID, fixture.repositoryID, newRevisionID, ""); err == nil {
		t.Fatal("a narrowing with no stated reason was accepted")
	}
}
