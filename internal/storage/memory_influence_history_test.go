package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// MEM-041. The influence report has recorded a disposition and a justification
// for every presented candidate since MEM-004a, and nothing has ever read them.
// These tests hold the read, and specifically the one distinction the design
// turns on: rejections with VARIED reasons are an effectiveness signal, the
// SAME reason repeatedly is a truth signal.

func TestNormaliseRejectionReason_CollapsesFormattingNotMeaning(t *testing.T) {
	for _, testCase := range []struct{ raw, want string }{
		{"Not applicable.", "not applicable."},
		{"not  applicable.", "not applicable."},
		{"  NOT\tAPPLICABLE.  ", "not applicable."},
		{"", ""},
	} {
		if got := NormaliseRejectionReason(testCase.raw); got != testCase.want {
			t.Fatalf("NormaliseRejectionReason(%q) = %q, want %q", testCase.raw, got, testCase.want)
		}
	}
	// Crude on purpose: it must not decide that two different arguments are
	// the same one. Anything smarter would be a judgement dressed as a
	// normalisation, feeding a decision about a memory's truth.
	if NormaliseRejectionReason("wrong toolchain") == NormaliseRejectionReason("toolchain is wrong") {
		t.Fatal("normalisation collapsed two differently-worded reasons; it must only collapse formatting")
	}
}

func TestGetMemoryInfluenceHistory_CountsEachDisposition(t *testing.T) {
	fixture := newInfluenceFixture(t, 6100)
	fixture.record(t, retrievalgate.AgentInfluenceActionUsed, "reused as-is")
	fixture.record(t, retrievalgate.AgentInfluenceActionAdapted, "adapted the flags")
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "wrong toolchain")

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if history.Used != 1 || history.Adapted != 1 || history.Rejected != 1 {
		t.Fatalf("history = %#v, want one of each", history)
	}
	if history.Presented() != 3 {
		t.Fatalf("Presented() = %d, want 3", history.Presented())
	}
	if !history.Helped() {
		t.Fatal("Helped() = false with a used and an adapted disposition")
	}
}

// TestGetMemoryInfluenceHistory_ConsistentReasonsAreATruthSignal is the
// distinction MEM-041 exists for.
func TestGetMemoryInfluenceHistory_ConsistentReasonsAreATruthSignal(t *testing.T) {
	fixture := newInfluenceFixture(t, 6110)
	for range 3 {
		fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "The stated command does not exist.")
	}

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if history.ConsistentRejectionReason != "the stated command does not exist." {
		t.Fatalf("ConsistentRejectionReason = %q, want the normalised shared reason",
			history.ConsistentRejectionReason)
	}
	if !history.RejectionPatternReached(3) {
		t.Fatal("three agreeing rejections must reach the pattern threshold")
	}
	if history.RejectionPatternReached(4) {
		t.Fatal("three rejections must not reach a threshold of four")
	}
}

// TestGetMemoryInfluenceHistory_VariedReasonsAreNotATruthSignal: this is the
// difference between "did not help here" and "is wrong". Only the second
// justifies opening a question.
func TestGetMemoryInfluenceHistory_VariedReasonsAreNotATruthSignal(t *testing.T) {
	fixture := newInfluenceFixture(t, 6120)
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "wrong toolchain")
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "not relevant to this package")
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "superseded by the new build file")

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if history.Rejected != 3 {
		t.Fatalf("Rejected = %d, want 3", history.Rejected)
	}
	if history.ConsistentRejectionReason != "" {
		t.Fatalf("ConsistentRejectionReason = %q, want empty: the reasons disagree",
			history.ConsistentRejectionReason)
	}
	if history.RejectionPatternReached(3) {
		t.Fatal("three DISAGREEING rejections must not reach the pattern threshold")
	}
}

// TestGetMemoryInfluenceHistory_OneRejectionIsNotAPattern: a single rejection is
// trivially consistent with itself, and acting on it would make the curation
// queue a transcript of whatever the last run happened to think.
func TestGetMemoryInfluenceHistory_OneRejectionIsNotAPattern(t *testing.T) {
	fixture := newInfluenceFixture(t, 6130)
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "wrong toolchain")

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if history.ConsistentRejectionReason == "" {
		t.Fatal("one rejection is consistent with itself; the reason should still be reported")
	}
	if history.RejectionPatternReached(3) {
		t.Fatal("one rejection reached a threshold of three")
	}
}

// TestConsistentReason_BlanksNeverAgree covers the guard directly rather than
// through the write path, because RecordEpisodeMemoryInfluence already refuses
// an empty justification -- a good constraint, and one that makes the case
// unreachable end to end.
//
// The guard stays as defence in depth: an unexplained rejection is a
// disposition without a claim, and treating blanks as agreement would let a run
// of silent rejections read as a repeated argument.
func TestConsistentReason_BlanksNeverAgree(t *testing.T) {
	if got := consistentReason([]string{"", "", ""}); got != "" {
		t.Fatalf("consistentReason(blanks) = %q, want empty", got)
	}
	if got := consistentReason([]string{"same", "same"}); got != "same" {
		t.Fatalf("consistentReason(agreeing) = %q, want the shared reason", got)
	}
	if got := consistentReason([]string{"a", "b"}); got != "" {
		t.Fatalf("consistentReason(disagreeing) = %q, want empty", got)
	}
	if got := consistentReason(nil); got != "" {
		t.Fatalf("consistentReason(none) = %q, want empty", got)
	}
}

// TestGetMemoryInfluenceHistory_IsArtifactScopedAcrossRevisions: a re-worded
// fact is the same claim, so a run rejecting revision 2 for the reason it
// rejected revision 1 is one complaint twice, not two unrelated ones.
func TestGetMemoryInfluenceHistory_IsArtifactScopedAcrossRevisions(t *testing.T) {
	fixture := newInfluenceFixture(t, 6150)
	fixture.record(t, retrievalgate.AgentInfluenceActionRejected, "the stated command does not exist")

	// A correction produces a second revision of the SAME artifact.
	second := mustCorrectMemoryArtifactFixture(t, fixture)
	fixture.recordForRevision(t, second, retrievalgate.AgentInfluenceActionRejected,
		"the stated command does not exist")

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if history.Rejected != 2 {
		t.Fatalf("Rejected = %d, want 2 across both revisions of one artifact", history.Rejected)
	}
	if history.ConsistentRejectionReason == "" {
		t.Fatal("the same complaint about two revisions of one artifact must read as consistent")
	}
}

func TestGetMemoryInfluenceHistory_UnknownArtifactIsEmptyNotAnError(t *testing.T) {
	fixture := newInfluenceFixture(t, 6160)
	other := createMemoryArtifactFixture(t, fixture.repositories, fixture.projectID, fixture.repositoryID, 6169)

	history, err := fixture.repositories.GetMemoryInfluenceHistory(t.Context(), other)
	if err != nil {
		t.Fatal(err)
	}
	if history.Presented() != 0 || history.Helped() {
		t.Fatalf("history = %#v, want empty for an artifact nothing has been said about", history)
	}
}

// -----------------------------------------------------------------------

type influenceFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
	seed         int
}

func newInfluenceFixture(t *testing.T, seed int) *influenceFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed)
	revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &influenceFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		artifactID: artifactID, revisionID: revision.RevisionID, seed: seed,
	}
}

func (fixture *influenceFixture) record(t *testing.T, action retrievalgate.AgentInfluenceAction, reason string) {
	t.Helper()
	fixture.recordForRevision(t, fixture.revisionID, action, reason)
}

// recordForRevision creates one candidate for the revision and records one
// episode's disposition against it. Each call gets its own episode, because one
// episode records at most one influence per candidate by design.
// recordForRevision gives each disposition its own task, episode, and
// retrieval query.
//
// All three are required by real constraints, not fixture taste: one episode
// records at most one influence per candidate, and the
// episode_memory_influence_events candidate-boundary trigger refuses a
// candidate that was not queried for THAT episode's task. A fixture that shared
// any of them would silently record fewer dispositions than it asked for, and
// every count in these tests would be wrong in the passing direction.
func (fixture *influenceFixture) recordForRevision(
	t *testing.T,
	revisionID domain.MemoryArtifactRevisionID,
	action retrievalgate.AgentInfluenceAction,
	reason string,
) {
	t.Helper()
	fixture.seed++
	seed := fixture.seed * 10
	taskID, episodeID := mustOpenInfluenceEpisode(t, fixture, seed)

	queryID := "influence-query-" + itoa(seed)
	if err := fixture.repositories.CreateMemoryRetrievalQuery(t.Context(), CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: fixture.projectID, TaskID: &taskID,
		FingerprintSchemaVersion: 1, QueryKind: RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	candidateID := "influence-candidate-" + itoa(seed)
	if err := fixture.repositories.CreateMemoryRetrievalCandidate(t.Context(), CreateMemoryRetrievalCandidate{
		ID: candidateID, QueryID: queryID, RevisionID: revisionID,
		Rank: 1, Channels: []MemoryRetrievalCandidateSource{RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.RecordEpisodeMemoryInfluence(t.Context(), RecordEpisodeMemoryInfluence{
		ID: "influence-" + candidateID, EpisodeID: episodeID, CandidateID: candidateID,
		Action: action, JustificationRedacted: reason,
		IdempotencyKey: "influence-key-" + candidateID,
	}); err != nil {
		t.Fatal(err)
	}
}

func mustCorrectMemoryArtifactFixture(t *testing.T, fixture *influenceFixture) domain.MemoryArtifactRevisionID {
	t.Helper()
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: fixture.repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "corrected statement for the influence fixture",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := fixture.repositories.CreateMemoryArtifactCorrection(t.Context(), CreateMemoryArtifactCorrection{
		PriorRevisionID: fixture.revisionID, NewRevisionID: revisionID, CorrectedContent: content,
		IdempotencyKey: "influence-correction",
	})
	if err != nil {
		t.Fatal(err)
	}
	return created.RevisionID
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var digits []byte
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

// mustOpenInfluenceEpisode gives each recorded disposition its own episode: one
// episode records at most one influence per candidate by design, so a fixture
// reusing an episode would silently record fewer dispositions than it asked for
// and every count in these tests would be wrong in the passing direction.
func mustOpenInfluenceEpisode(t *testing.T, fixture *influenceFixture, seed int) (domain.TaskID, domain.EpisodeID) {
	t.Helper()
	threadID := testThreadID(t, seed)
	if _, err := fixture.repositories.CreateThread(t.Context(), CreateThread{
		ID: threadID, ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID,
		Title: "Influence fixture",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := fixture.repositories.CreateTask(t.Context(), CreateTask{
		ID: testTaskID(t, seed+1), ThreadID: threadID, RepositoryID: fixture.repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "influence-fixture-task-" + itoa(seed),
	})
	if err != nil {
		t.Fatal(err)
	}
	schemaVersion, hash := mustEpisodeFingerprint(t, fixture.projectID, fixture.repositoryID)
	episode, err := fixture.repositories.OpenEpisode(t.Context(), OpenEpisode{
		ID: testEpisodeID(t, seed+2), ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID,
		TaskID: task.ID, Attempt: 1,
		FingerprintSchemaVersion: schemaVersion, FingerprintHash: hash,
		StartingRevision: "deadbeefcafefeed", IdempotencyKey: "influence-open-" + itoa(seed),
	})
	if err != nil {
		t.Fatal(err)
	}
	return task.ID, episode.ID
}
