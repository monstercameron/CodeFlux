package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-056. Routes ① and ② are mechanical and need no control arm; the attempt
// log is what lets expiry tell "tried and failed" from "nobody ran the ladder".

type promotionFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
	hypothesisID domain.MemoryArtifactID
	evidenceID   domain.EvidenceID
}

func newPromotionFixture(t *testing.T, seed int) *promotionFixture {
	t.Helper()
	ctx := t.Context()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)

	content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: repositoryID,
		Statement:  "The parser seems to mishandle an empty input.",
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	minted, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID: projectID, Content: content,
		DeterministicSeed: "promotion-hypothesis", SupportingEpisode: &episode.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	fixture := &promotionFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task: task, episode: episode, hypothesisID: minted.ArtifactID,
	}
	fixture.evidenceID = mustPromotionEvidence(t, fixture, seed)
	return fixture
}

func reproducingEvidence() ReproductionEvidence {
	return ReproductionEvidence{
		FailedAtOldRevision: true, PassedAtNewRevision: true, RepeatsAgree: true,
		ReproducibleInput: "an empty string on standard input",
		Oracle:            "the process exits 0 and prints nothing",
		ExpectedOutcome:   "Must exit 0 and print nothing for empty input.",
	}
}

// TestReproductionEvidence_RequiresBothHalvesOfTheDemonstration.
//
// A test that passes at the new revision and was never run at the old one
// demonstrates nothing: it may have passed there too, in which case it
// reproduces nothing and the hypothesis is unsupported.
func TestReproductionEvidence_RequiresBothHalvesOfTheDemonstration(t *testing.T) {
	if !reproducingEvidence().Reproduces() {
		t.Fatal("complete evidence was rejected")
	}
	for name, mutate := range map[string]func(*ReproductionEvidence){
		"never failed at the old revision": func(e *ReproductionEvidence) { e.FailedAtOldRevision = false },
		"never passed at the new one":      func(e *ReproductionEvidence) { e.PassedAtNewRevision = false },
		"a flake":                          func(e *ReproductionEvidence) { e.RepeatsAgree = false },
		"no reproducible input":            func(e *ReproductionEvidence) { e.ReproducibleInput = "" },
		"no oracle":                        func(e *ReproductionEvidence) { e.Oracle = "" },
		"no expected outcome":              func(e *ReproductionEvidence) { e.ExpectedOutcome = "" },
	} {
		evidence := reproducingEvidence()
		mutate(&evidence)
		if evidence.Reproduces() {
			t.Errorf("%s still counted as a reproduction", name)
		}
	}
}

// TestPromoteHypothesisByReproduction_MintsARegressionCaseAndRecordsTheAttempt.
func TestPromoteHypothesisByReproduction_MintsARegressionCaseAndRecordsTheAttempt(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9500)

	outcome, err := fixture.repositories.PromoteHypothesisByReproduction(ctx,
		fixture.episode, fixture.hypothesisID, reproducingEvidence(),
		domain.RegressionClassificationSemantic, fixture.evidenceID,
		domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"})
	if err != nil {
		t.Fatal(err)
	}
	if outcome.Refused || !outcome.Minted {
		t.Fatalf("outcome = %#v, want a minted regression case", outcome)
	}
	if outcome.Content.Kind != domain.MemoryArtifactKindAcceptedRegressionCase {
		t.Fatalf("kind = %q, want an accepted-regression-case", outcome.Content.Kind)
	}

	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].Outcome != PromotionPromoted {
		t.Fatalf("attempts = %#v, want one recorded promotion", attempts)
	}
	if attempts[0].PromotedToArtifactID == nil ||
		*attempts[0].PromotedToArtifactID != outcome.Upsert.ArtifactID {
		t.Fatalf("attempt = %#v, want it to name the successor it produced", attempts[0])
	}

	// The hypothesis itself is untouched: §31 makes a successor a NEW identity
	// with no inherited confidence, and rewriting the hypothesis in place would
	// give a claim nobody corroborated the maturity its successor earned.
	hypothesis, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if hypothesis.Kind != domain.MemoryArtifactKindObservationHypothesis {
		t.Fatalf("the hypothesis was rewritten into a %q", hypothesis.Kind)
	}
	// And the successor names what it came from.
	lineage, err := fixture.repositories.GetMemoryArtifactLineage(ctx, outcome.Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	var derived bool
	for _, ancestor := range lineage.DerivedFrom {
		if ancestor == fixture.hypothesisID {
			derived = true
		}
	}
	if !derived {
		t.Fatalf("lineage = %v, want the successor derived from the hypothesis", lineage.DerivedFrom)
	}
}

// TestPromoteHypothesisByReproduction_RefusesWithoutTheDemonstration, and
// records the refusal: a route that ran and failed is a fact, not an absence.
func TestPromoteHypothesisByReproduction_RefusesWithoutTheDemonstration(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9510)
	evidence := reproducingEvidence()
	evidence.FailedAtOldRevision = false

	outcome, err := fixture.repositories.PromoteHypothesisByReproduction(ctx,
		fixture.episode, fixture.hypothesisID, evidence,
		domain.RegressionClassificationSemantic, fixture.evidenceID,
		domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"})
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Refused {
		t.Fatal("a test that never failed at the old revision promoted a hypothesis")
	}
	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].Outcome != PromotionRefused {
		t.Fatalf("attempts = %#v, want the refusal recorded", attempts)
	}
	if attempts[0].PromotedToArtifactID != nil {
		t.Fatal("a refusal named a successor")
	}
}

// TestJudgeHypothesisExpiry_DistinguishesFourAttemptsFromNoLadder is the
// ticket's own Verify, and the reason the attempt table exists.
func TestJudgeHypothesisExpiry_DistinguishesFourAttemptsFromNoLadder(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9520)

	// Nobody has run the ladder: not expired, and the verdict says why.
	verdict, err := fixture.repositories.JudgeHypothesisExpiry(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Expired || verdict.LadderRan {
		t.Fatalf("verdict = %#v, want not-expired with the ladder recorded as never run", verdict)
	}
	if !strings.Contains(verdict.Reason, "no route has ever been attempted") {
		t.Fatalf("reason = %q", verdict.Reason)
	}

	// Three routes tried: still not expired, because the untried one may still
	// promote it and retiring early discards exactly what needs time to recur.
	for index, route := range []MemoryPromotionRoute{
		PromotionByMechanising, PromotionByReproducing, PromotionByCorroborating,
	} {
		if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
			ArtifactID: fixture.hypothesisID, Route: route, Outcome: PromotionNotApplicable,
			ReasonRedacted: "this route cannot apply to this observation",
			IdempotencyKey: strings.Repeat("a", index+1),
		}); err != nil {
			t.Fatal(err)
		}
	}
	verdict, err = fixture.repositories.JudgeHypothesisExpiry(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Expired {
		t.Fatalf("verdict = %#v, want not-expired with a route still untried", verdict)
	}
	if !verdict.LadderRan {
		t.Fatal("three recorded attempts and the ladder reports itself never run")
	}

	// The fourth: now it has had its chance.
	if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: fixture.hypothesisID, Route: PromotionByExperiment,
		Outcome: PromotionNotApplicable, ReasonRedacted: "no clean/exposed pair exists",
		IdempotencyKey: "fourth",
	}); err != nil {
		t.Fatal(err)
	}
	verdict, err = fixture.repositories.JudgeHypothesisExpiry(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if !verdict.Expired || !verdict.LadderRan {
		t.Fatalf("verdict = %#v, want expired after every route was attempted", verdict)
	}
}

// TestJudgeHypothesisExpiry_APromotedHypothesisNeverExpires.
func TestJudgeHypothesisExpiry_APromotedHypothesisNeverExpires(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9530)
	successor := createMemoryArtifactFixture(t, fixture.repositories,
		fixture.projectID, fixture.repositoryID, 9535)
	if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: fixture.hypothesisID, Route: PromotionByReproducing,
		Outcome: PromotionPromoted, ReasonRedacted: "a test demonstrated it",
		PromotedToArtifactID: &successor, IdempotencyKey: "promoted",
	}); err != nil {
		t.Fatal(err)
	}
	verdict, err := fixture.repositories.JudgeHypothesisExpiry(ctx, fixture.hypothesisID)
	if err != nil {
		t.Fatal(err)
	}
	if verdict.Expired {
		t.Fatalf("verdict = %#v, want a promoted hypothesis kept", verdict)
	}
}

// TestRecordMemoryPromotionAttempt_OnlyAPromotionNamesASuccessor, in Go and by
// trigger: a refusal naming a successor would claim the hypothesis both failed
// and was promoted.
func TestRecordMemoryPromotionAttempt_OnlyAPromotionNamesASuccessor(t *testing.T) {
	ctx := t.Context()
	fixture := newPromotionFixture(t, 9540)
	successor := createMemoryArtifactFixture(t, fixture.repositories,
		fixture.projectID, fixture.repositoryID, 9545)

	if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: fixture.hypothesisID, Route: PromotionByReproducing,
		Outcome: PromotionRefused, ReasonRedacted: "the test passed at both revisions",
		PromotedToArtifactID: &successor, IdempotencyKey: "contradictory",
	}); err == nil {
		t.Fatal("a refusal named a successor")
	}
	if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: fixture.hypothesisID, Route: PromotionByReproducing,
		Outcome: PromotionPromoted, ReasonRedacted: "promoted", IdempotencyKey: "successorless",
	}); err == nil {
		t.Fatal("a promotion named no successor")
	}
	// A reason is required: an attempt nobody explained cannot be audited.
	if err := fixture.repositories.RecordMemoryPromotionAttempt(ctx, RecordMemoryPromotionAttempt{
		ArtifactID: fixture.hypothesisID, Route: PromotionByReproducing,
		Outcome: PromotionRefused, IdempotencyKey: "reasonless",
	}); err == nil {
		t.Fatal("an attempt with no stated reason was recorded")
	}
}

// TestMemoryPromotionRoute_OnlyTwoAreMechanical: the mechanical routes ask the
// WORLD rather than a population, which is why they need no control arm.
func TestMemoryPromotionRoute_OnlyTwoAreMechanical(t *testing.T) {
	for route, want := range map[MemoryPromotionRoute]bool{
		PromotionByMechanising: true, PromotionByReproducing: true,
		PromotionByCorroborating: false, PromotionByExperiment: false,
	} {
		if got := route.IsMechanical(); got != want {
			t.Errorf("%s mechanical = %v, want %v", route, got, want)
		}
	}
	if MemoryPromotionRoute("vibes").IsValid() {
		t.Fatal("an undeclared route was accepted")
	}
}

func mustPromotionEvidence(t *testing.T, fixture *promotionFixture, seed int) domain.EvidenceID {
	t.Helper()
	ctx := t.Context()
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(ctx, CreateValidation{
		ID: validationID, TaskID: fixture.task.ID, State: domain.ValidationStateFailed,
		Severity: domain.ValidationSeverityBlocking, ProfileName: "promotion-fixture",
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
		EvidenceType:   "demonstrated-failure", ContentHash: strings.Repeat("c", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
