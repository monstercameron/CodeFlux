package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// MEM-053. Three of EpisodeOutcome's four values taught nothing, and even in an
// accepted episode the failed attempts were discarded. A gate that failed is a
// fact about the world regardless of what a person later decided about the run.

type gateFailureFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
}

func newGateFailureFixture(t *testing.T, seed int, outcome domain.EpisodeOutcome) *gateFailureFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	fixture := &gateFailureFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task: task, episode: episode,
	}
	fixture.recordStage(t, pipeline.StageEndToEndTests, pipeline.StateFailed,
		"the built executable printed 4 where the acceptance example requires 5")
	closed, err := repositories.CloseEpisode(t.Context(), CloseEpisode{
		EpisodeID: episode.ID, EndingRevision: "deadbeefcafefeed", Outcome: outcome,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture.episode = closed
	return fixture
}

func (fixture *gateFailureFixture) recordStage(
	t *testing.T, stage pipeline.Number, state pipeline.State, detail string,
) {
	t.Helper()
	if _, err := fixture.repositories.RecordPipelineStageResult(t.Context(), RecordPipelineStage{
		TaskID: fixture.task.ID, Attempt: fixture.episode.Attempt,
		Stage: stage, State: state, DetailRedacted: detail,
	}); err != nil {
		t.Fatal(err)
	}
}

// TestExtractGateFailureHypotheses_ARejectedEpisodeStillTeaches is the ticket.
func TestExtractGateFailureHypotheses_ARejectedEpisodeStillTeaches(t *testing.T) {
	ctx := t.Context()
	fixture := newGateFailureFixture(t, 7600, domain.EpisodeOutcomeRejected)

	facts, err := fixture.repositories.ExtractGateFailureHypothesesFromEpisode(ctx, fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 1 {
		t.Fatalf("facts = %#v, want the one failed gate captured", facts)
	}
	hypothesis := facts[0]
	if hypothesis.Content.Kind != domain.MemoryArtifactKindObservationHypothesis {
		t.Fatalf("kind = %q, want an observation-hypothesis", hypothesis.Content.Kind)
	}
	if hypothesis.Content.ObservationHypothesis.Strength != domain.EvidenceStrengthNone {
		t.Fatalf("strength = %q, want none: a gate failure claims nothing yet",
			hypothesis.Content.ObservationHypothesis.Strength)
	}
	if !strings.Contains(hypothesis.Content.ObservationHypothesis.Statement, "end-to-end-tests") ||
		!strings.Contains(hypothesis.Content.ObservationHypothesis.Statement, "printed 4") {
		t.Fatalf("statement = %q, want the stage and its detail",
			hypothesis.Content.ObservationHypothesis.Statement)
	}

	// It stays a candidate. Nothing about a failed run is corroborated.
	if hypothesis.Upsert.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate", hypothesis.Upsert.Maturity)
	}
	// And it is navigation-domain, so no correctness gate can ever read it.
	grain, found, err := fixture.repositories.GetMemoryArtifactGrain(ctx, hypothesis.Upsert.ArtifactID)
	if err != nil || !found {
		t.Fatalf("grain: %v (found=%v)", err, found)
	}
	if grain.Domain.MayInformCorrectness() {
		t.Fatalf("domain = %q, want a domain that cannot reach a correctness gate", grain.Domain)
	}
}

// TestExtractGateFailureHypotheses_MintsNoPositives is the half of the old rule
// that was right: nobody accepted the work, so nothing about it is known good.
func TestExtractGateFailureHypotheses_MintsNoPositives(t *testing.T) {
	ctx := t.Context()
	fixture := newGateFailureFixture(t, 7610, domain.EpisodeOutcomeRejected)
	if _, err := fixture.repositories.ExtractGateFailureHypothesesFromEpisode(ctx, fixture.episode.ID); err != nil {
		t.Fatal(err)
	}

	records, err := fixture.repositories.ListLatestMemoryArtifactRevisionsForProject(ctx, fixture.projectID, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, record := range records {
		if record.Kind != domain.MemoryArtifactKindObservationHypothesis {
			t.Fatalf("a rejected episode minted a %q: only hypotheses may come out of a run nobody accepted",
				record.Kind)
		}
	}
}

// TestExtractGateFailureHypotheses_DedupesAcrossEpisodes: an agent hitting the
// same wall in forty episodes should produce one hypothesis with forty
// supporting episodes, not forty artifacts.
func TestExtractGateFailureHypotheses_DedupesAcrossEpisodes(t *testing.T) {
	ctx := t.Context()
	fixture := newGateFailureFixture(t, 7620, domain.EpisodeOutcomeRejected)
	first, err := fixture.repositories.ExtractGateFailureHypothesesFromEpisode(ctx, fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 {
		t.Fatalf("first capture = %#v", first)
	}

	// A second attempt on the same task, hitting the same wall.
	second := fixture.openSecondAttempt(t, 7625)
	if _, err := fixture.repositories.RecordPipelineStageResult(ctx, RecordPipelineStage{
		TaskID: fixture.task.ID, Attempt: 2,
		Stage: pipeline.StageEndToEndTests, State: pipeline.StateFailed,
		DetailRedacted: "the built executable printed 4 where the acceptance example requires 5",
	}); err != nil {
		t.Fatal(err)
	}
	closedSecond, err := fixture.repositories.CloseEpisode(ctx, CloseEpisode{
		EpisodeID: second.ID, EndingRevision: "deadbeefcafefeed",
		Outcome: domain.EpisodeOutcomeRejected,
	})
	if err != nil {
		t.Fatal(err)
	}
	repeat, err := fixture.repositories.ExtractGateFailureHypothesesFromEpisode(ctx, closedSecond.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeat) != 1 {
		t.Fatalf("second capture = %#v", repeat)
	}
	if repeat[0].Upsert.Created {
		t.Fatal("the same wall minted a second artifact")
	}
	if repeat[0].Upsert.ArtifactID != first[0].Upsert.ArtifactID {
		t.Fatalf("second capture = %s, want the first artifact reconfirmed",
			repeat[0].Upsert.ArtifactID)
	}

	summary, err := fixture.repositories.GetMemoryArtifactFactObservationSummary(
		ctx, first[0].Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SupportingEpisodeCount != 2 {
		t.Fatalf("supporting episodes = %d, want both runs recorded against one hypothesis",
			summary.SupportingEpisodeCount)
	}
}

// TestExtractGateFailureHypotheses_IgnoresSatisfiedAndUnnamedStages: a stage
// that passed observed nothing worth remembering, and a stage without a stable
// oracle would mint an unfalsifiable claim.
func TestExtractGateFailureHypotheses_IgnoresSatisfiedAndUnnamedStages(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 7630)
	projectID := testProjectID(t, 7630)
	repositoryID := testRepositoryID(t, 7631)
	episode := mustOpenEpisode(t, repositories, 7650, projectID, repositoryID, task)
	for _, stage := range []struct {
		number pipeline.Number
		state  pipeline.State
		detail string
	}{
		{pipeline.StageEndToEndTests, pipeline.StateSatisfied, "every acceptance example reproduced"},
		{pipeline.StageAntiPatterns, pipeline.StateFailed, "a swallowed error was found"},
		{pipeline.StageAtomVerification, pipeline.StateFailed, ""},
	} {
		if _, err := repositories.RecordPipelineStageResult(ctx, RecordPipelineStage{
			TaskID: task.ID, Attempt: episode.Attempt, Stage: stage.number,
			State: stage.state, DetailRedacted: stage.detail,
		}); err != nil {
			t.Fatal(err)
		}
	}
	closed, err := repositories.CloseEpisode(ctx, CloseEpisode{
		EpisodeID: episode.ID, EndingRevision: "deadbeefcafefeed",
		Outcome: domain.EpisodeOutcomeRejected,
	})
	if err != nil {
		t.Fatal(err)
	}

	facts, err := repositories.ExtractGateFailureHypothesesFromEpisode(ctx, closed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("facts = %#v, want none: a passing gate, an unnamed stage, and a detail-free failure all teach nothing",
			facts)
	}
}

// TestExtractGateFailureHypotheses_RefusesAnOpenEpisode: a stage that is still
// running has not failed yet.
func TestExtractGateFailureHypotheses_RefusesAnOpenEpisode(t *testing.T) {
	repositories, task := createTaskFixture(t, 7660)
	projectID := testProjectID(t, 7660)
	repositoryID := testRepositoryID(t, 7661)
	episode := mustOpenEpisode(t, repositories, 7680, projectID, repositoryID, task)
	if _, err := repositories.ExtractGateFailureHypothesesFromEpisode(t.Context(), episode.ID); err == nil {
		t.Fatal("an open episode was harvested")
	}
}

// TestGateFailureStatement_IsBoundedAndNamesTheGate: the statement is the
// dedupe key, so an unbounded one would make the key unbounded too and one
// enormous failure would crowd out every other hypothesis.
func TestGateFailureStatement_IsBoundedAndNamesTheGate(t *testing.T) {
	long := gateFailureStatement(PipelineStageRecord{
		Name: "adversarial", Gate: "hostile input produces no violation",
		DetailRedacted: strings.Repeat("x", MaximumGateFailureStatementBytes*2),
	})
	if len(long) != MaximumGateFailureStatementBytes {
		t.Fatalf("statement length = %d, want the bound", len(long))
	}
	if !strings.Contains(long, "adversarial") || !strings.Contains(long, "hostile input") {
		t.Fatalf("statement = %q, want the stage and its gate", long[:80])
	}
	if gateFailureStatement(PipelineStageRecord{Name: "adversarial"}) != "" {
		t.Fatal("a failure with no detail produced a statement")
	}
}

// openSecondAttempt opens attempt two of the same task, which is what a repair
// round produces: a new episode over the same work.
func (fixture *gateFailureFixture) openSecondAttempt(t *testing.T, seed int) Episode {
	t.Helper()
	episode, err := fixture.repositories.OpenEpisode(t.Context(), OpenEpisode{
		ID: testEpisodeID(t, seed), ProjectID: fixture.projectID,
		RepositoryID: fixture.repositoryID, TaskID: fixture.task.ID,
		Attempt:                  2,
		FingerprintSchemaVersion: fixture.episode.FingerprintSchemaVersion,
		FingerprintHash:          fixture.episode.FingerprintHash,
		StartingRevision:         "deadbeefcafefeed",
		IdempotencyKey:           "gate-failure-second-attempt",
	})
	if err != nil {
		t.Fatal(err)
	}
	return episode
}

// TestMemoryStatementFormGate_RefusesTheUnmatchable is the form gate: it asks
// nothing about where a claim came from, only whether it can still be true of
// anything after the run that produced it ends.
func TestMemoryStatementFormGate_RefusesTheUnmatchable(t *testing.T) {
	for name, statement := range map[string]string{
		"a temp directory":  `The end-to-end-tests gate failed: cannot open C:\Users\someone\AppData\Local\Temp\t42\main.go`,
		"a unix temp path":  "The adversarial gate failed: /tmp/build-7/fuzz corpus was rejected",
		"a home directory":  "The gate failed while reading /home/runner/work/main.go",
		"one run's own id":  "The gate failed during run_0199f2c4-1d1d-7000-8000-0000000000aa",
		"one artifact's id": "The claim in mem_0199f2c4-1d1d-7000-8000-0000000000aa no longer holds",
		"nothing at all":    "   ",
	} {
		if err := MemoryStatementFormGate(statement); err == nil {
			t.Errorf("%s was admitted: it can never match a later run", name)
		}
	}
	// And the gate is crude on purpose: an ordinary claim passes untouched. A
	// gate that tried to judge whether prose was "general enough" would refuse
	// real memories, and a false refusal here loses one silently.
	for _, statement := range []string{
		"The end-to-end-tests gate failed: the executable printed 4 where the acceptance example requires 5",
		"The adversarial gate failed: a hostile input reached the output unescaped",
		"Run `go test ./internal/storage/...` to exercise the repository layer.",
	} {
		if err := MemoryStatementFormGate(statement); err != nil {
			t.Errorf("an ordinary claim was refused: %v\n%s", err, statement)
		}
	}
}

// TestExtractGateFailureHypotheses_DropsAnUnmatchableFailure: dropped at
// capture rather than filtered at retrieval, where the cost of storing and
// ranking it has already been paid.
func TestExtractGateFailureHypotheses_DropsAnUnmatchableFailure(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 7700)
	projectID := testProjectID(t, 7700)
	repositoryID := testRepositoryID(t, 7701)
	episode := mustOpenEpisode(t, repositories, 7720, projectID, repositoryID, task)
	if _, err := repositories.RecordPipelineStageResult(ctx, RecordPipelineStage{
		TaskID: task.ID, Attempt: episode.Attempt,
		Stage: pipeline.StageAdversarial, State: pipeline.StateFailed,
		DetailRedacted: `the fuzz corpus under C:\Users\someone\AppData\Local\Temp\run-9 was unreadable`,
	}); err != nil {
		t.Fatal(err)
	}
	closed, err := repositories.CloseEpisode(ctx, CloseEpisode{
		EpisodeID: episode.ID, EndingRevision: "deadbeefcafefeed",
		Outcome: domain.EpisodeOutcomeRejected,
	})
	if err != nil {
		t.Fatal(err)
	}

	facts, err := repositories.ExtractGateFailureHypothesesFromEpisode(ctx, closed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 0 {
		t.Fatalf("facts = %#v, want none: a failure naming one machine's temp directory helps nobody", facts)
	}
}
