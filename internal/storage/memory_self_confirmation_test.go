package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-033. Two facts share memory_artifact_supporting_episode and are not the
// same relation: an episode that PRODUCED a fact, and an episode that was
// EXPOSED to it. Independence turns on the second; provenance on the first.
// These tests hold that line, and hold the promotion guard that depends on it.

// TestSupportingEpisodeRelations_AreSeparateFacts is the base property. Before
// migration 000057 these were one row shape, which made the independence check
// unusable: extraction records the producing episode moments before promotion,
// so every candidate looked exposed to its own promoting episode.
func TestSupportingEpisodeRelations_AreSeparateFacts(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5701)
	repositoryID := testRepositoryID(t, 5701)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5701)
	episodeID := mustOpenFixtureEpisode(t, repositories, projectID, repositoryID, 5701)

	if err := repositories.RecordMemoryArtifactSupportingEpisode(ctx, artifactID, episodeID); err != nil {
		t.Fatal(err)
	}
	// The same pair, the other relation. This must be admitted, not collapsed:
	// one episode can legitimately both produce a fact and later be shown it.
	if err := repositories.RecordMemoryArtifactEpisodeExposure(ctx, artifactID, episodeID); err != nil {
		t.Fatalf("the same (artifact, episode) pair must be recordable under both relations: %v", err)
	}

	lineage, err := repositories.GetMemoryArtifactLineage(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if !lineage.SupportingEpisodesKnown {
		t.Fatal("SupportingEpisodesKnown must be true once the table has been queried")
	}
	if len(lineage.SupportingEpisodes) != 1 || lineage.SupportingEpisodes[0] != episodeID {
		t.Fatalf("lineage SupportingEpisodes = %v, want exactly the EXPOSED episode", lineage.SupportingEpisodes)
	}

	produced, err := repositories.ListMemoryArtifactsSupportedByEpisode(ctx, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(produced) != 1 || produced[0] != artifactID {
		t.Fatalf("ListMemoryArtifactsSupportedByEpisode = %v, want exactly the PRODUCED artifact", produced)
	}
}

// TestSupportingEpisodeRelations_ExposureIsNotProvenance: an artifact a run was
// merely shown established nothing in that run. Discovery must not return it as
// though the episode had produced it, or a contaminated artifact would be
// discovered through the very run it contaminated.
func TestSupportingEpisodeRelations_ExposureIsNotProvenance(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5702)
	repositoryID := testRepositoryID(t, 5702)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5702)
	episodeID := mustOpenFixtureEpisode(t, repositories, projectID, repositoryID, 5702)

	if err := repositories.RecordMemoryArtifactEpisodeExposure(ctx, artifactID, episodeID); err != nil {
		t.Fatal(err)
	}

	produced, err := repositories.ListMemoryArtifactsSupportedByEpisode(ctx, episodeID)
	if err != nil {
		t.Fatal(err)
	}
	if len(produced) != 0 {
		t.Fatalf("an exposed-only artifact was reported as supported by the episode: %v", produced)
	}
}

// TestSupportingEpisodeRelations_ProvenanceIsNotExposure is the converse, and
// it is the one that makes promotion possible at all: the producing episode
// must not appear in the exposure set, or every extraction would look like a
// contaminated confirmation of its own fact.
func TestSupportingEpisodeRelations_ProvenanceIsNotExposure(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5703)
	repositoryID := testRepositoryID(t, 5703)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5703)
	episodeID := mustOpenFixtureEpisode(t, repositories, projectID, repositoryID, 5703)

	if err := repositories.RecordMemoryArtifactSupportingEpisode(ctx, artifactID, episodeID); err != nil {
		t.Fatal(err)
	}

	lineage, err := repositories.GetMemoryArtifactLineage(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.SupportingEpisodes) != 0 {
		t.Fatalf("a producing episode leaked into the exposure set: %v", lineage.SupportingEpisodes)
	}
	if !lineage.SupportingEpisodesKnown {
		t.Fatal("known-and-empty must be distinguishable from unknown; SupportingEpisodesKnown was false")
	}
}

// TestSupportingEpisodeRelations_RefusesUndeclaredRelation: the relation is a
// closed set at the Go boundary as well as in the CHECK, so a typo cannot
// reach SQLite and fail there with a constraint error nobody can attribute.
func TestSupportingEpisodeRelations_RefusesUndeclaredRelation(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5704)
	repositoryID := testRepositoryID(t, 5704)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5704)
	episodeID := mustOpenFixtureEpisode(t, repositories, projectID, repositoryID, 5704)

	if err := repositories.recordMemoryArtifactEpisode(ctx, artifactID, episodeID, MemoryArtifactEpisodeRelation("shown-ish")); err == nil {
		t.Fatal("an undeclared relation must be refused before it reaches SQLite")
	}
}

// TestSupportingEpisodeRelations_StillProjectBounded: the rebuild in 000057
// recreated the project-boundary trigger by hand, and a lost boundary trigger
// is a cross-project memory leak that no Go-side check would catch.
func TestSupportingEpisodeRelations_StillProjectBounded(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectA := testProjectID(t, 5705)
	repositoryA := testRepositoryID(t, 5705)
	mustCreateProjectRepository(t, repositories, projectA, repositoryA)
	projectB := testProjectID(t, 5706)
	repositoryB := testRepositoryID(t, 5706)
	mustCreateProjectRepository(t, repositories, projectB, repositoryB)

	artifactA := createMemoryArtifactFixture(t, repositories, projectA, repositoryA, 5705)
	episodeB := mustOpenFixtureEpisode(t, repositories, projectB, repositoryB, 5706)

	if err := repositories.RecordMemoryArtifactEpisodeExposure(ctx, artifactA, episodeB); err == nil {
		t.Fatal("exposure across the project boundary must be refused by the recreated trigger")
	}
}

// TestSupportingEpisodeRelations_StillImmutable: 000057 dropped the table, so
// both immutability triggers had to be recreated. A lost one turns a durable
// provenance record into an editable row.
func TestSupportingEpisodeRelations_StillImmutable(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 5707)
	repositoryID := testRepositoryID(t, 5707)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 5707)
	episodeID := mustOpenFixtureEpisode(t, repositories, projectID, repositoryID, 5707)
	if err := repositories.RecordMemoryArtifactSupportingEpisode(ctx, artifactID, episodeID); err != nil {
		t.Fatal(err)
	}

	for name, statement := range map[string]string{
		"update": `UPDATE memory_artifact_supporting_episode SET relation = 'exposed'`,
		"delete": `DELETE FROM memory_artifact_supporting_episode`,
	} {
		if _, err := repositories.database.sql.ExecContext(ctx, statement); err == nil {
			t.Fatalf("%s succeeded; the immutability trigger was lost in the 000057 rebuild", name)
		}
	}
}

// -----------------------------------------------------------------------
// The promotion guard itself
// -----------------------------------------------------------------------

// TestUpsertExtractedMemoryFact_PromotesOnAnIndependentEpisode is the control
// arm for the two tests below: with no prior exposure, extraction promotes as
// it always has. A guard that blocked this would have closed the loop by
// breaking the feature.
func TestUpsertExtractedMemoryFact_PromotesOnAnIndependentEpisode(t *testing.T) {
	fixture := newSelfConfirmationFixture(t, 5710)
	outcome := fixture.upsert(t, "go test ./... (independent)")
	if !outcome.Created {
		t.Fatal("expected a fresh mint")
	}
	if outcome.Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q, want validated: an unexposed episode is a legitimate independent confirmation", outcome.Maturity)
	}
}

// TestUpsertExtractedMemoryFact_RefusesPromotionFromAnExposedEpisode is
// MEM-033's whole point.
//
// The loop it closes: inject a candidate into a run, let the run pass, then
// extract that pass as corroborating evidence. The memory is promoted on the
// strength of a run it shaped. §31: "Descendants of a pattern do not
// independently confirm their ancestor."
//
// The artifact stays at candidate. It is not quarantined -- nothing here says
// the fact is wrong, only that this particular run cannot be the one to vouch
// for it -- so a later, genuinely independent episode can still promote it.
func TestUpsertExtractedMemoryFact_RefusesPromotionFromAnExposedEpisode(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 5720)

	first := fixture.upsertWithoutEvidence(t, "go test ./... (contaminated)")
	if first.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("precondition: a mint with no evidence must stay candidate, got %q", first.Maturity)
	}
	// The run was shown this artifact before it produced its verdict.
	if err := fixture.repositories.RecordMemoryArtifactEpisodeExposure(ctx, first.ArtifactID, fixture.episodeID); err != nil {
		t.Fatal(err)
	}

	second := fixture.upsert(t, "go test ./... (contaminated)")
	if second.ArtifactID != first.ArtifactID {
		t.Fatalf("precondition: the same normalised identity must reconfirm, not remint (%v vs %v)", second.ArtifactID, first.ArtifactID)
	}
	if second.Maturity == domain.MaturityStateValidated {
		t.Fatal("an episode that was shown this artifact promoted it: the self-confirmation loop is open")
	}
	if second.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate: a refused confirmation is not a failed claim", second.Maturity)
	}
}

// TestUpsertExtractedMemoryFact_ExposureToAnAncestorAlsoBlocksPromotion is the
// case a naive check misses. The run was never shown THIS artifact -- it was
// shown the artifact this one derives from. §31 treats the whole evidence
// family as contaminated, and so must the guard, or the loop reopens one hop
// away.
func TestUpsertExtractedMemoryFact_ExposureToAnAncestorAlsoBlocksPromotion(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 5730)

	ancestor := createMemoryArtifactFixture(t, fixture.repositories, fixture.projectID, fixture.repositoryID, 5739)
	if err := fixture.repositories.RecordMemoryArtifactEpisodeExposure(ctx, ancestor, fixture.episodeID); err != nil {
		t.Fatal(err)
	}

	descendant := fixture.upsertWithoutEvidence(t, "go test ./... (descendant)")
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, descendant.ArtifactID, ancestor); err != nil {
		t.Fatal(err)
	}

	promoted := fixture.upsert(t, "go test ./... (descendant)")
	if promoted.ArtifactID != descendant.ArtifactID {
		t.Fatalf("precondition: the reconfirmation minted a new artifact (%v) instead of reusing %v, so the derived_from edge is not on the artifact under test",
			promoted.ArtifactID, descendant.ArtifactID)
	}
	if promoted.Maturity == domain.MaturityStateValidated {
		t.Fatal("exposure to an ancestor did not block promotion: descendants confirmed their own ancestor's family")
	}
}

// TestUpsertExtractedMemoryFact_NoEpisodeStillPromotes: the guard judges an
// exposure relationship, and an extraction carrying no episode has none to
// judge. Refusing it would block the ordinary path rather than a contaminated
// one -- a guard that fails closed on absence of information rather than on
// evidence of contamination.
func TestUpsertExtractedMemoryFact_NoEpisodeStillPromotes(t *testing.T) {
	fixture := newSelfConfirmationFixture(t, 5740)
	outcome := fixture.upsertNoEpisode(t, "go build ./... (no episode)")
	if outcome.Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q, want validated: no episode means no exposure to judge", outcome.Maturity)
	}
}

// TestUpsertExtractedMemoryFact_ProducingEpisodeIsNotSelfContamination is the
// regression that the relation split exists to prevent. UpsertExtractedMemoryFact
// records the producing episode BEFORE it promotes. If production and exposure
// shared a relation, that write would make every candidate look exposed to its
// own promoting episode and nothing would ever reach validated again.
func TestUpsertExtractedMemoryFact_ProducingEpisodeIsNotSelfContamination(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 5750)

	outcome := fixture.upsert(t, "go vet ./... (producer)")
	if outcome.Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q, want validated: the producing episode must not contaminate its own fact", outcome.Maturity)
	}

	// And the producing episode really was recorded -- the test would pass
	// vacuously if the write had simply not happened.
	produced, err := fixture.repositories.ListMemoryArtifactsSupportedByEpisode(ctx, fixture.episodeID)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, id := range produced {
		if id == outcome.ArtifactID {
			found = true
		}
	}
	if !found {
		t.Fatal("the producing episode was never recorded, so this test proved nothing")
	}
}

// -----------------------------------------------------------------------

type selfConfirmationFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	taskID       domain.TaskID
	episodeID    domain.EpisodeID
	seed         int
}

func newSelfConfirmationFixture(t *testing.T, seed int) *selfConfirmationFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episodeID := mustOpenFixtureEpisodeForTask(t, repositories, projectID, repositoryID, task.ID, seed)
	return &selfConfirmationFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		taskID: task.ID, episodeID: episodeID, seed: seed,
	}
}

// mustOpenFixtureEpisodeForTask opens one episode for an existing task.
func mustOpenFixtureEpisodeForTask(
	t *testing.T,
	repositories *Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	taskID domain.TaskID,
	seed int,
) domain.EpisodeID {
	t.Helper()
	schemaVersion, hash := mustEpisodeFingerprint(t, projectID, repositoryID)
	episode, err := repositories.OpenEpisode(t.Context(), OpenEpisode{
		ID: testEpisodeID(t, seed+4), ProjectID: projectID, RepositoryID: repositoryID, TaskID: taskID,
		Attempt:                  1,
		FingerprintSchemaVersion: schemaVersion, FingerprintHash: hash,
		StartingRevision: "deadbeefcafefeed", IdempotencyKey: "self-confirmation-open-" + taskID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return episode.ID
}

// mustOpenFixtureEpisode creates a task and opens an episode for it, for the
// relation tests that only need an episode identity.
func mustOpenFixtureEpisode(
	t *testing.T,
	repositories *Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	seed int,
) domain.EpisodeID {
	t.Helper()
	threadID := testThreadID(t, seed+5)
	if _, err := repositories.CreateThread(t.Context(), CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "Relation fixture",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := repositories.CreateTask(t.Context(), CreateTask{
		ID: testTaskID(t, seed+6), ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "relation-fixture-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	return mustOpenFixtureEpisodeForTask(t, repositories, projectID, repositoryID, task.ID, seed)
}

func (fixture *selfConfirmationFixture) content(t *testing.T, statement string) domain.MemoryArtifactContent {
	t.Helper()
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: statement,
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func (fixture *selfConfirmationFixture) upsert(t *testing.T, statement string) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	return fixture.run(t, statement, &fixture.episodeID, true)
}

func (fixture *selfConfirmationFixture) upsertWithoutEvidence(t *testing.T, statement string) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	return fixture.run(t, statement, &fixture.episodeID, false)
}

// upsertSameIdentityNewContent changes a fact's content while keeping its
// normalised identity, which is the M21-048 invalidate-and-remint branch.
//
// It works because NormalizedMemoryFactIdentity for a repository-fact is
// (kind, repository, category) and deliberately EXCLUDES the statement
// (memory.go:1611): two facts of the same category about the same repository
// are the same claim, and a different statement is that claim changing its
// mind. Callers pass a different statement and get the remint branch.
func (fixture *selfConfirmationFixture) upsertSameIdentityNewContent(
	t *testing.T,
	replacement string,
) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	return fixture.run(t, replacement, &fixture.episodeID, true)
}

// runWithSeed captures one fact under a caller-chosen deterministic seed, so a
// test can drive the same seed twice and observe whether it deduplicates.
func (fixture *selfConfirmationFixture) runWithSeed(
	t *testing.T,
	statement string,
	seed string,
) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	outcome, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           fixture.content(t, statement),
		DeterministicSeed: seed,
		SupportingEpisode: &fixture.episodeID,
		Evidence: &UpsertExtractedMemoryFactEvidence{
			Source:       domain.EvidenceSourceKindAutomatedValidationRun,
			TaskID:       fixture.taskID,
			ContentHash:  strings.Repeat("c", 64),
			EvidenceType: "capture-idempotency-fixture",
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

func (fixture *selfConfirmationFixture) upsertNoEpisode(t *testing.T, statement string) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	return fixture.run(t, statement, nil, true)
}

func (fixture *selfConfirmationFixture) run(
	t *testing.T,
	statement string,
	episode *domain.EpisodeID,
	withEvidence bool,
) UpsertExtractedMemoryFactOutcome {
	t.Helper()
	fixture.seed++
	input := UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           fixture.content(t, statement),
		DeterministicSeed: "self-confirmation-" + statement + "-" + strings.Repeat("x", fixture.seed%3),
		SupportingEpisode: episode,
	}
	if withEvidence {
		input.Evidence = &UpsertExtractedMemoryFactEvidence{
			Source:       domain.EvidenceSourceKindAutomatedValidationRun,
			TaskID:       fixture.taskID,
			ContentHash:  strings.Repeat("b", 64),
			EvidenceType: "self-confirmation-fixture",
		}
	}
	outcome, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

// -----------------------------------------------------------------------
// MEM-045: the supersession edge
// -----------------------------------------------------------------------

// TestUpsertExtractedMemoryFact_RecordsTheSupersessionEdge is the lineage
// graph's first naturally occurring writer.
//
// When a fact's content changes, M21-048 invalidates the prior and mints a
// fresh identity. That edge used to be returned to the caller and persisted
// nowhere, so supersession history was unanswerable and derived_from stayed
// empty on the one path that produces an edge for free.
func TestUpsertExtractedMemoryFact_RecordsTheSupersessionEdge(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 6300)

	first := fixture.upsert(t, "go test ./... (original)")
	if first.Maturity != domain.MaturityStateValidated {
		t.Fatalf("precondition: the first fact must be live, got %q", first.Maturity)
	}

	// Same normalised identity, different content: invalidate and re-mint.
	second := fixture.upsertSameIdentityNewContent(t, "go test -race ./...")
	if second.InvalidatedPriorArtifactID == nil {
		t.Fatal("precondition: this must be the invalidate-and-remint branch")
	}
	if second.ArtifactID == first.ArtifactID {
		t.Fatal("precondition: a content change must mint a fresh identity")
	}

	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, second.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.DerivedFrom) != 1 || lineage.DerivedFrom[0] != first.ArtifactID {
		t.Fatalf("DerivedFrom = %v, want exactly the artifact it replaced (%v)",
			lineage.DerivedFrom, first.ArtifactID)
	}
}

// TestUpsertExtractedMemoryFact_SupersessionEdgeSurvivesTheTransaction: the
// edge and the successor must arrive together. A successor without its edge
// reopens the churn loop the edge exists to close.
func TestUpsertExtractedMemoryFact_SupersessionEdgeSurvivesTheTransaction(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 6310)

	first := fixture.upsert(t, "go build ./... (original)")
	second := fixture.upsertSameIdentityNewContent(t, "go build -trimpath ./...")

	// The invalidated prior is terminal, and the successor points at it.
	prior, err := fixture.repositories.GetMemoryArtifactRevision(ctx, first.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if prior.Maturity.CanReachAuthority() {
		t.Fatalf("the superseded revision is still able to reach authority: %q", prior.Maturity)
	}
	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, second.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.DerivedFrom) == 0 {
		t.Fatal("the successor exists without the edge naming what it replaced")
	}
}

// -----------------------------------------------------------------------
// MEM-052: capture idempotency
// -----------------------------------------------------------------------

// TestUpsertExtractedMemoryFact_SameSeedNeverDuplicates is the property the
// ticket asked for, tested where the key actually lives.
//
// An earlier version of this test drove ExtractDeterministicFactsAtEpisodeClose
// instead, and was VACUOUS: that fixture produced zero facts, so every count it
// compared was 0 == 0. The property is real and worth pinning, so it is pinned
// here, against a call that genuinely mints.
//
// A retry is not hypothetical. closeReviewDecisionEpisode is best-effort and
// its caller can be re-entered, so one accepted decision can drive this path
// more than once.
func TestUpsertExtractedMemoryFact_SameSeedNeverDuplicates(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 6950)

	var first UpsertExtractedMemoryFactOutcome
	for attempt := range 5 {
		outcome := fixture.runWithSeed(t, "go test ./... (retried capture)", "stable-seed")
		if attempt == 0 {
			first = outcome
			if !outcome.Created {
				t.Fatal("the first capture must mint")
			}
			continue
		}
		if outcome.Created {
			t.Fatalf("attempt %d minted a second artifact for one fact", attempt+1)
		}
		if outcome.ArtifactID != first.ArtifactID {
			t.Fatalf("attempt %d produced a different artifact: %v vs %v",
				attempt+1, outcome.ArtifactID, first.ArtifactID)
		}
	}

	artifacts, err := fixture.repositories.ListLatestMemoryArtifactRevisionsForProject(ctx, fixture.projectID, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("five captures of one fact produced %d artifacts", len(artifacts))
	}
}

// TestUpsertExtractedMemoryFact_RefusesAnEmptySeed: the key is what makes a
// retry safe, so a capture without one must fail loudly at the boundary rather
// than write a row nothing can deduplicate later.
func TestUpsertExtractedMemoryFact_RefusesAnEmptySeed(t *testing.T) {
	fixture := newSelfConfirmationFixture(t, 6960)
	if _, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), UpsertExtractedMemoryFact{
		ProjectID:         fixture.projectID,
		Content:           fixture.content(t, "go test ./... (no seed)"),
		DeterministicSeed: "   ",
	}); err == nil {
		t.Fatal("a capture with no deterministic seed was accepted")
	}
}

// TestUpsertExtractedMemoryFact_SeedIsStableAcrossTime is invariant 89: no key
// may contain a timestamp, because a time-derived key breaks retry safety
// exactly when the clock is least trustworthy, and the failure is silent.
//
// Two captures separated by real elapsed time must still collapse to one fact.
func TestUpsertExtractedMemoryFact_SeedIsStableAcrossTime(t *testing.T) {
	ctx := t.Context()
	fixture := newSelfConfirmationFixture(t, 6970)

	first := fixture.runWithSeed(t, "go vet ./... (timed)", "time-stable-seed")
	// The repository stamps recorded_at from the clock on every write, so the
	// second call genuinely happens at a later instant.
	second := fixture.runWithSeed(t, "go vet ./... (timed)", "time-stable-seed")

	if second.ArtifactID != first.ArtifactID {
		t.Fatalf("captures at different instants produced different artifacts; a key depends on time")
	}
	artifacts, err := fixture.repositories.ListLatestMemoryArtifactRevisionsForProject(ctx, fixture.projectID, 500)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 {
		t.Fatalf("artifacts = %d, want 1: elapsed time duplicated a fact", len(artifacts))
	}
}
