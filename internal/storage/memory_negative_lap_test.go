package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// MEM-G15. One full lap: a gate failure mints something, it promotes by
// proposing a test that fails at the old revision and passes at the new, and
// the original retires.
//
// THE PLAN SAYS "NEGATIVE" AND THIS SAYS "HYPOTHESIS", and the substitution is
// forced rather than chosen. A negative-polarity memory is a `mechanical-rule`
// or an `advisory-pattern`, and both are content types MEM-051 is blocked on.
// What a gate failure can mint today is an observation-hypothesis, so the lap
// runs with that in the first position. Every other link -- the promotion
// route, the demonstration, the retirement, the recurrence count -- is the one
// the plan specifies, and swapping the kind back in when MEM-051 lands changes
// the first step and nothing else.

type negativeLapFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
}

func newNegativeLapFixture(t *testing.T, seed int) *negativeLapFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	return &negativeLapFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task:    task,
		episode: mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task),
	}
}

// TestMemoryG15_OneFullLapFromGateFailureToRetirement.
func TestMemoryG15_OneFullLapFromGateFailureToRetirement(t *testing.T) {
	ctx := t.Context()
	fixture := newNegativeLapFixture(t, 12000)

	// ---- 1. A gate fails.
	if _, err := fixture.repositories.RecordPipelineStageResult(ctx, RecordPipelineStage{
		TaskID: fixture.task.ID, Attempt: fixture.episode.Attempt,
		Stage: pipeline.StageEndToEndTests, State: pipeline.StateFailed,
		DetailRedacted: "the executable printed nothing for an empty input where the example requires an exit code",
	}); err != nil {
		t.Fatal(err)
	}
	closed, err := fixture.repositories.CloseEpisode(ctx, CloseEpisode{
		EpisodeID: fixture.episode.ID, EndingRevision: "deadbeefcafefeed",
		Outcome: domain.EpisodeOutcomeRejected,
	})
	if err != nil {
		t.Fatal(err)
	}

	// ---- 2. The failure is captured. Inert: navigation domain, no evidence.
	captured, err := fixture.repositories.ExtractGateFailureHypothesesFromEpisode(ctx, closed.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(captured) != 1 {
		t.Fatalf("captured = %#v, want the failed gate", captured)
	}
	hypothesis := captured[0].Upsert
	if hypothesis.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate", hypothesis.Maturity)
	}

	// ---- 3. A test is written and RUN: fail at the old revision, pass at the
	// new, agree on repeat. Propose-and-execute, never propose-and-judge.
	evidenceID := mustLapCounterexample(t, fixture)
	promoted, err := fixture.repositories.PromoteHypothesisByReproduction(ctx, closed,
		hypothesis.ArtifactID, ReproductionEvidence{
			FailedAtOldRevision: true, PassedAtNewRevision: true, RepeatsAgree: true,
			ReproducibleInput: "an empty string on standard input",
			Oracle:            "the process exits non-zero and names the missing input",
			ExpectedOutcome:   "Must exit non-zero and name the missing input.",
		},
		domain.RegressionClassificationSemantic, evidenceID,
		domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"})
	if err != nil {
		t.Fatal(err)
	}
	if !promoted.Minted || promoted.Content.Kind != domain.MemoryArtifactKindAcceptedRegressionCase {
		t.Fatalf("promotion = %#v, want an accepted regression case", promoted)
	}

	// ---- 4. The original retires, because the mechanised form now carries the
	// claim. A memory that has been mechanised and is still injected costs
	// every later run twice for one fact.
	if err := fixture.repositories.CurateMemoryArtifactRetirement(ctx, MemoryCurationRequest{
		ArtifactID: hypothesis.ArtifactID, ApprovalID: "approval-lap",
		ReasonRedacted: "mechanised into a regression case, which now carries the claim",
		IdempotencyKey: "lap-retire",
	}); err != nil {
		t.Fatal(err)
	}
	retired, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, hypothesis.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if retired.Maturity != domain.MaturityStateRetired {
		t.Fatalf("maturity = %q, want retired", retired.Maturity)
	}

	// ---- 5. The retired original can NEVER be injected again, while the
	// regression case that replaced it starts where every new claim starts and
	// can earn its way in.
	//
	// The successor is a CANDIDATE, not a validated fact, and that is correct
	// rather than an incomplete lap: the reproduction demonstrated the defect,
	// and the regression case still has to earn authority through its own
	// evidence like anything else. A lap that ended with an automatically
	// authoritative memory would be the self-promotion this whole subsystem
	// exists to stop.
	if retired.Maturity.CanReachAuthority() || retired.Maturity.DiscoverableForRetrieval() {
		t.Fatalf("a retired memory can still come back at %q", retired.Maturity)
	}
	successor, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, promoted.Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if successor.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("successor maturity = %q, want candidate", successor.Maturity)
	}
	if !successor.Maturity.CanReachAuthority() {
		t.Fatal("the successor can never earn authority, so the lap produced nothing usable")
	}
	// The whole lap is auditable: the promotion attempt names the successor and
	// the retirement names its approver.
	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, hypothesis.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].Outcome != PromotionPromoted {
		t.Fatalf("attempts = %#v, want the promotion recorded", attempts)
	}
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, hypothesis.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Operation != CurationRetire {
		t.Fatalf("events = %#v, want the retirement recorded", events)
	}
}

// TestMemoryG15_AStillUnmechanisedMemoryAfterKRecurrencesIsReportable.
//
// The ticket's second half: a memory that keeps recurring and has never been
// mechanised is a FAILURE TO MECHANISE IT, not a memory doing its job. The
// distinction is visible because the attempt log records what was tried --
// recurrence with no attempts is a ladder nobody ran, and recurrence with four
// is a claim no route could promote.
func TestMemoryG15_AStillUnmechanisedMemoryAfterKRecurrencesIsReportable(t *testing.T) {
	ctx := t.Context()
	fixture := newNegativeLapFixture(t, 12100)

	content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: fixture.repositoryID,
		Statement:  "The same wall keeps appearing and nothing has mechanised it.",
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	minted, err := fixture.repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID: fixture.projectID, Content: content,
		DeterministicSeed: "recurring", SupportingEpisode: &fixture.episode.ID,
	})
	if err != nil {
		t.Fatal(err)
	}

	// No route has been attempted, so this is a ladder nobody ran rather than a
	// claim that survived the ladder -- and only the second is a fact about the
	// memory.
	verdict, err := fixture.repositories.JudgeHypothesisExpiry(ctx, minted.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if verdict.LadderRan {
		t.Fatalf("verdict = %#v, want it to report that nothing tried", verdict)
	}
	if !strings.Contains(verdict.Reason, "no route has ever been attempted") {
		t.Fatalf("reason = %q, want it to name the ladder rather than blame the memory", verdict.Reason)
	}
}

func mustLapCounterexample(t *testing.T, fixture *negativeLapFixture) domain.EvidenceID {
	t.Helper()
	ctx := t.Context()
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(ctx, CreateValidation{
		ID: validationID, TaskID: fixture.task.ID, State: domain.ValidationStateFailed,
		Severity: domain.ValidationSeverityBlocking, ProfileName: "negative-lap",
	}); err != nil {
		t.Fatal(err)
	}
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateEvidence(ctx, CreateEvidence{
		ID: evidenceID, ValidationID: validationID, TaskID: fixture.task.ID,
		AssuranceLevel: domain.AssuranceLevelRuntimeOnly,
		EvidenceType:   "demonstrated-failure", ContentHash: strings.Repeat("d", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
