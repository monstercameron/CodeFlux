package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-067. Route ④ and the top of the maturity lattice.
//
// The tests that matter here are the refusals. Promotion working is easy to
// get right; what this file has to guarantee is that the ONE thing which must
// never promote -- more evidence that the claim is true -- cannot.

func yieldReport(exposedSuccesses, pairs int) MemoryEfficacyCohortReport {
	return MemoryEfficacyCohortReport{
		Key:        MemoryEfficacyCohortKey{ProjectionVersion: "v1", AdmittedUnder: MemoryAdmittedGated, Level: 2},
		Considered: pairs,
		VoidedBy:   map[MemoryEfficacyVoidReason]int{},
		Yield:      MeasureProportion(exposedSuccesses, pairs),
	}
}

// TestJudgeExperimentPromotion_PromotesOnAMeasuredOutperformance.
func TestJudgeExperimentPromotion_PromotesOnAMeasuredOutperformance(t *testing.T) {
	verdict := JudgeExperimentPromotion(domain.MaturityStateValidated, yieldReport(190, 200), 0.5)
	if !verdict.Promote {
		t.Fatalf("a 95%% exposed yield against a 50%% clean arm did not promote: %+v", verdict)
	}
	if verdict.Demote {
		t.Fatal("a promotion also demoted")
	}
	if verdict.Reason == "" {
		t.Fatal("the promotion states no reason")
	}
}

// TestJudgeExperimentPromotion_EvidenceCountCannotReachTheTopOfTheLattice.
//
// THE TEST THIS TICKET EXISTS FOR. The failure mode is not a crash, it is a
// design drifting: somebody wires confirmation count to this transition,
// "confirmed often" quietly becomes "better", and the top of the lattice stops
// meaning anything because the most-confirmed memory is usually just the
// oldest one.
//
// Structural rather than behavioural, because a behavioural test would only
// prove that today's caller passes a yield. The judge's signature takes a
// COHORT REPORT and a clean-arm yield and nothing else -- there is no evidence
// count, confirmation count, or supporting-episode count in scope for it to
// read. What this test pins is that a report carrying overwhelming support and
// no measured effect still refuses.
func TestJudgeExperimentPromotion_EvidenceCountCannotReachTheTopOfTheLattice(t *testing.T) {
	// A memory confirmed by a thousand episodes, whose exposed arm accepted at
	// exactly the clean arm's rate. Truth: abundant. Outperformance: none.
	report := yieldReport(500, 1000)
	verdict := JudgeExperimentPromotion(domain.MaturityStateValidated, report, 0.5)
	if verdict.Promote {
		t.Fatal("a memory that matched the clean arm exactly was promoted for being well supported")
	}
	if verdict.Refusal != ExperimentRefusedNoEffect {
		t.Fatalf("refusal = %q, want no-effect", verdict.Refusal)
	}
	// And the reading is carried on the verdict, so the refusal is auditable
	// against the number rather than only against its conclusion.
	if !verdict.Reading.Measured || verdict.Reading.Pairs != 1000 {
		t.Fatalf("reading = %+v, want the measurement it refused on", verdict.Reading)
	}
}

// TestJudgeExperimentPromotion_ACandidateIsNotAskedTheQuestion.
//
// Effectiveness must never substitute for truth. An artifact that has not
// earned authority cannot reach the top of the lattice by performing well,
// however well it performed.
func TestJudgeExperimentPromotion_ACandidateIsNotAskedTheQuestion(t *testing.T) {
	for _, state := range []domain.MaturityState{
		domain.MaturityStateCandidate,
		domain.MaturityStateQuarantined,
		domain.MaturityStateInvalidated,
		domain.MaturityStateRetired,
	} {
		verdict := JudgeExperimentPromotion(state, yieldReport(190, 200), 0.5)
		if verdict.Promote {
			t.Errorf("an artifact at %q was promoted to the top of the lattice", state)
		}
		if verdict.Refusal != ExperimentRefusedNotValidated {
			t.Errorf("%q: refusal = %q, want not-validated", state, verdict.Refusal)
		}
	}
}

// TestJudgeExperimentPromotion_AWideIntervalIsInconclusiveAndNotARefusal.
//
// The distinction route ⑤ depends on: "the experiment ran and it did not
// outperform" is a fact about the memory, and "not enough pairs to say" is a
// fact about the experiment. Counting the second against the memory would
// expire memories for the harness's own lack of data.
func TestJudgeExperimentPromotion_AWideIntervalIsInconclusiveAndNotARefusal(t *testing.T) {
	verdict := JudgeExperimentPromotion(domain.MaturityStateValidated, yieldReport(18, 20), 0.5)
	if verdict.Promote {
		t.Fatal("twenty pairs promoted an artifact")
	}
	if verdict.Refusal != ExperimentRefusedIntervalTooWide {
		t.Fatalf("refusal = %q, want interval-too-wide", verdict.Refusal)
	}

	empty := MemoryEfficacyCohortReport{VoidedBy: map[MemoryEfficacyVoidReason]int{}}
	verdict = JudgeExperimentPromotion(domain.MaturityStateValidated, empty, 0.5)
	if verdict.Refusal != ExperimentRefusedNoReading {
		t.Fatalf("refusal = %q, want nothing-measured", verdict.Refusal)
	}
}

// TestJudgeExperimentPromotion_AMostlyVoidedCohortIsNotAnExperiment.
//
// Past half voided, the survivors are a subset selected by whatever caused the
// voids, and a result computed on them is a result about that cause. This is
// the refusal that is easiest to skip, because the surviving pairs still look
// like a clean measurement.
func TestJudgeExperimentPromotion_AMostlyVoidedCohortIsNotAnExperiment(t *testing.T) {
	report := yieldReport(190, 200)
	report.Considered = 500
	report.Voided = 300
	verdict := JudgeExperimentPromotion(domain.MaturityStateValidated, report, 0.5)
	if verdict.Promote {
		t.Fatal("a cohort with 300 of 500 pairs voided promoted an artifact")
	}
	if verdict.Refusal != ExperimentRefusedTooManyVoids {
		t.Fatalf("refusal = %q, want most-pairs-voided", verdict.Refusal)
	}
}

// TestJudgeExperimentPromotion_AReversedEffectTakesTheArtifactBackDown.
//
// Sitting at the top is not a neutral default. `preferred-for-experiment` is a
// claim about current effectiveness, so when the effect reverses the artifact
// comes down -- and it stops at `validated`, because nothing here says the
// claim is untrue.
func TestJudgeExperimentPromotion_AReversedEffectTakesTheArtifactBackDown(t *testing.T) {
	worse := JudgeExperimentPromotion(
		domain.MaturityStatePreferredForExperiment, yieldReport(20, 200), 0.5)
	if !worse.Demote {
		t.Fatalf("an artifact whose exposed arm now does worse stayed at the top: %+v", worse)
	}
	if worse.Refusal != ExperimentRefusedWrongDirection {
		t.Fatalf("refusal = %q, want exposed-arm-did-worse", worse.Refusal)
	}

	// Still earning it: no promotion (it is already there) and no demotion.
	holding := JudgeExperimentPromotion(
		domain.MaturityStatePreferredForExperiment, yieldReport(190, 200), 0.5)
	if holding.Promote || holding.Demote {
		t.Fatalf("an artifact still earning its place moved: %+v", holding)
	}

	// AND the distinction that matters: an inconclusive measurement does NOT
	// demote. Taking authority away because nobody gathered enough pairs would
	// punish a memory for the harness's own gap.
	thin := JudgeExperimentPromotion(
		domain.MaturityStatePreferredForExperiment, yieldReport(18, 20), 0.5)
	if thin.Demote {
		t.Fatal("a memory was demoted because the experiment was too small to say anything")
	}
}

// TestApplyExperimentPromotion_MovesTheArtifactAndRecordsTheAttempt.
func TestApplyExperimentPromotion_MovesTheArtifactAndRecordsTheAttempt(t *testing.T) {
	ctx := t.Context()
	const seed = 12300
	fixture := newNewKindFixture(t, seed)
	artifactID := fixture.mint(t, mechanicalRuleContent(t, fixture.repositoryID), "experiment")
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	mustReachValidated(t, fixture, revision.RevisionID, seed)

	verdict := JudgeExperimentPromotion(domain.MaturityStateValidated, yieldReport(190, 200), 0.5)
	if !verdict.Promote {
		t.Fatalf("fixture did not produce a promotion: %+v", verdict)
	}
	if err := fixture.repositories.ApplyExperimentPromotion(ctx,
		artifactID, revision.RevisionID, verdict, 12, "promote-1"); err != nil {
		t.Fatal(err)
	}

	moved, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if moved.Maturity != domain.MaturityStatePreferredForExperiment {
		t.Fatalf("maturity = %q, want preferred-for-experiment", moved.Maturity)
	}
	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 1 || attempts[0].Route != PromotionByExperiment {
		t.Fatalf("attempts = %#v, want one experiment attempt", attempts)
	}
	if attempts[0].Outcome != PromotionPromoted {
		t.Fatalf("outcome = %q, want promoted", attempts[0].Outcome)
	}
	if attempts[0].ExposureCountAtAttempt != 12 {
		t.Fatal("the exposure count at the attempt was not recorded, so expiry cannot audit this")
	}
}

// TestApplyExperimentPromotion_ARefusalIsRecordedAndMovesNothing.
//
// An attempt nobody recorded is indistinguishable from a ladder nobody ran, and
// those are opposite findings. This is also where "inconclusive" and "refused"
// must stay distinct in the LOG, not only in the verdict.
func TestApplyExperimentPromotion_ARefusalIsRecordedAndMovesNothing(t *testing.T) {
	ctx := t.Context()
	const seed = 12310
	fixture := newNewKindFixture(t, seed)
	artifactID := fixture.mint(t, advisoryPatternContent(t, fixture.repositoryID), "refused")
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	mustReachValidated(t, fixture, revision.RevisionID, seed)

	// A measured no-effect: the route RAN and the memory failed it.
	refused := JudgeExperimentPromotion(domain.MaturityStateValidated, yieldReport(500, 1000), 0.5)
	if err := fixture.repositories.ApplyExperimentPromotion(ctx,
		artifactID, revision.RevisionID, refused, 4, "refuse-1"); err != nil {
		t.Fatal(err)
	}
	// A thin sample: the route did NOT conclude.
	thin := JudgeExperimentPromotion(domain.MaturityStateValidated, yieldReport(18, 20), 0.5)
	if err := fixture.repositories.ApplyExperimentPromotion(ctx,
		artifactID, revision.RevisionID, thin, 4, "thin-1"); err != nil {
		t.Fatal(err)
	}

	unmoved, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if unmoved.Maturity != domain.MaturityStateValidated {
		t.Fatalf("maturity = %q, want it left where it was", unmoved.Maturity)
	}
	attempts, err := fixture.repositories.ListMemoryPromotionAttempts(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(attempts) != 2 {
		t.Fatalf("attempts = %d, want both recorded", len(attempts))
	}
	outcomes := map[MemoryPromotionOutcome]bool{}
	for _, attempt := range attempts {
		outcomes[attempt.Outcome] = true
	}
	if !outcomes[PromotionRefused] {
		t.Error("a measured no-effect was not recorded as a refusal, so the memory gets no credit for having been tested")
	}
	if !outcomes[PromotionInconclusive] {
		t.Error("a thin sample was recorded as something other than inconclusive, so a gap in the data counts against the memory")
	}
}

// mustReachValidated gives a revision real supporting evidence and promotes it.
//
// Through the evidence path rather than by writing the state, because the
// transition REFUSES an authority grant with no supporting evidence -- which is
// the governance working, and a fixture that could set the flag directly would
// be testing a system this one is not.
func mustReachValidated(
	t *testing.T, fixture *newKindFixture,
	revisionID domain.MemoryArtifactRevisionID, seed int,
) {
	t.Helper()
	ctx := t.Context()
	evidenceID := createMemoryEvidenceFixture(t, fixture.repositories, fixture.repositoryID, seed+5)
	if err := fixture.repositories.RecordMemoryArtifactSupportingEvidence(ctx, revisionID,
		domain.SupportingEvidenceRecord{
			Evidence: evidenceID,
			Source:   domain.EvidenceSourceKindAutomatedValidationRun,
			Strength: domain.EvidenceStrengthCorroborated,
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.TransitionMemoryArtifactMaturity(ctx,
		TransitionMemoryArtifactMaturity{
			RevisionID: revisionID,
			From:       domain.MaturityStateCandidate, To: domain.MaturityStateValidated,
			IdempotencyKey: "seed-validated",
		}); err != nil {
		t.Fatal(err)
	}
}
