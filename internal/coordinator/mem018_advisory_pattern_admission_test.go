package coordinator

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-018. §31: "Advisory patterns may not enter the specification request at
// all, and may not enter the first attempt of a run. An advisory pattern
// enters only through the send-back for the gate it is indexed under, and
// only once that gate has already failed in that run." (docs/plan.md §31;
// TODOS.md:7153.)

// --- Pure decision tests: no I/O, every branch of DecideAdvisoryPatternAdmission ---

func TestMEM018_RefusesAnIndexedGateThatCannotSendWorkBack(t *testing.T) {
	decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "repetition", SendBackGate: "repetition", GateFailureCount: 3,
	})
	if decision.Admit {
		t.Fatal("a capture-only gate was admitted as an injection surface")
	}
	if !strings.Contains(decision.Reason, "not eligible for injection") {
		t.Fatalf("Reason = %q, want it to explain the gate is ineligible", decision.Reason)
	}
}

func TestMEM018_RefusesAnUnknownGate(t *testing.T) {
	decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "not-a-real-gate", SendBackGate: "not-a-real-gate", GateFailureCount: 3,
	})
	if decision.Admit {
		t.Fatal("an unknown gate name was admitted")
	}
}

func TestMEM018_RefusesWhenTheSendBackGateDiffersFromTheIndexedGate(t *testing.T) {
	decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "adversarial", SendBackGate: "assembly", GateFailureCount: 5,
	})
	if decision.Admit {
		t.Fatal("a pattern indexed under one gate was admitted through a different gate's send-back")
	}
	if !strings.Contains(decision.Reason, `indexed under "adversarial"`) {
		t.Fatalf("Reason = %q, want it to name the mismatch", decision.Reason)
	}
}

func TestMEM018_RefusesTheFirstAttemptSoItStaysTheCleanArm(t *testing.T) {
	// GateFailureCount == 0: the gate has not failed at all yet. There is no
	// send-back to admit the pattern through.
	neverFailed := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "assembly", SendBackGate: "assembly", GateFailureCount: 0,
	})
	if neverFailed.Admit {
		t.Fatal("a gate that has not failed admitted an advisory pattern")
	}

	// GateFailureCount == 1: this send-back IS the gate's first failure. The
	// attempt that just ran must be the clean arm -- the advisory is not
	// admitted for the attempt that follows this exact failure being the
	// first one recorded.
	firstFailure := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "assembly", SendBackGate: "assembly", GateFailureCount: 1,
	})
	if firstFailure.Admit {
		t.Fatal("a gate's first-ever failure in this run admitted an advisory pattern; it must stay the clean arm")
	}
	if !strings.Contains(firstFailure.Reason, "clean arm") {
		t.Fatalf("Reason = %q, want it to name the clean-arm rule", firstFailure.Reason)
	}
}

func TestMEM018_AdmitsOnceTheGateHasAlreadyFailedOnceBefore(t *testing.T) {
	decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "assembly", SendBackGate: "assembly", GateFailureCount: 2,
	})
	if !decision.Admit {
		t.Fatalf("a gate on its second failure refused the advisory: %s", decision.Reason)
	}
	if decision.Gate != "assembly" {
		t.Fatalf("decision.Gate = %q, want assembly", decision.Gate)
	}
}

func TestMEM018_EveryModelBearingGateAdmitsOnItsSecondFailureAndNoOther(t *testing.T) {
	for _, gate := range pipeline.ModelBearingStages() {
		for count := uint64(0); count <= 3; count++ {
			decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
				IndexedGate: gate, SendBackGate: gate, GateFailureCount: count,
			})
			want := count >= 2
			if decision.Admit != want {
				t.Errorf("gate %q count %d: Admit = %v, want %v (%s)", gate, count, decision.Admit, want, decision.Reason)
			}
		}
	}
}

func TestMEM018_SpecificationRequestNeverAdmitsRegardlessOfGateFailureCount(t *testing.T) {
	// The specification/planning surface has no gate at all -- there is no
	// send-back yet at that point in a run. Modelling that as an empty gate
	// must refuse for every failure count, not merely the low ones: MEM-019's
	// "at any rung" and this ticket's "first attempt" rule must agree that an
	// empty/absent send-back gate never admits anything.
	for count := uint64(0); count <= 10; count++ {
		decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
			IndexedGate: "assembly", SendBackGate: "", GateFailureCount: count,
		})
		if decision.Admit {
			t.Fatalf("an empty send-back gate (no send-back in progress) admitted an advisory at count %d", count)
		}
	}
}

// --- Composition with MEM-021's storage repository: build, don't reinvent ---

type mem018Fixture struct {
	repositories *storage.Repositories
	scope        agentScope
	episode      storage.Episode
}

func newMEM018Fixture(t *testing.T) mem018Fixture {
	t.Helper()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	episode, err := execution.repositories.OpenEpisode(t.Context(), storage.OpenEpisode{
		ID: episodeID, ProjectID: scope.projectID, RepositoryID: scope.repositoryID, TaskID: taskID,
		Attempt: 1, FingerprintSchemaVersion: 1,
		FingerprintHash:  strings.Repeat("d", 64),
		StartingRevision: scope.revision,
		IdempotencyKey:   "mem018-open-" + episodeID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return mem018Fixture{repositories: execution.repositories, scope: scope, episode: episode}
}

func (fixture mem018Fixture) mustMintAdvisoryRevision(t *testing.T, seed string) domain.MemoryArtifactRevisionID {
	t.Helper()
	content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: fixture.scope.repositoryID,
		Statement:  "MEM-018 fixture candidate: " + seed,
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	minted, err := fixture.repositories.UpsertExtractedMemoryFact(t.Context(), storage.UpsertExtractedMemoryFact{
		ProjectID: fixture.scope.projectID, Content: content,
		DeterministicSeed: "mem018:" + seed, SupportingEpisode: &fixture.episode.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	return minted.RevisionID
}

func hex64ForSeed(seed int) string {
	return fmt.Sprintf("%064x", seed+1)
}

func TestMEM018_ArmPairForRefusesWhenTheDecisionWasNotAdmitted(t *testing.T) {
	fixture := newMEM018Fixture(t)
	revisionID := fixture.mustMintAdvisoryRevision(t, "refused")

	refused := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "assembly", SendBackGate: "assembly", GateFailureCount: 1,
	})
	_, err := AdvisoryPatternArmPairFor(
		refused, fixture.episode.ID, revisionID,
		1, "small-model", 2, "small-model",
		hex64ForSeed(1), hex64ForSeed(2), "mem018-refused",
	)
	if !errors.Is(err, ErrAdvisoryPatternNotAdmitted) {
		t.Fatalf("AdvisoryPatternArmPairFor() error = %v, want ErrAdvisoryPatternNotAdmitted", err)
	}
}

func TestMEM018_AnAdmittedDecisionComposesIntoARecordableArmPair(t *testing.T) {
	fixture := newMEM018Fixture(t)
	revisionID := fixture.mustMintAdvisoryRevision(t, "admitted")

	admitted := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
		IndexedGate: "adversarial", SendBackGate: "adversarial", GateFailureCount: 2,
	})
	if !admitted.Admit {
		t.Fatalf("precondition: expected admission, got refusal: %s", admitted.Reason)
	}

	input, err := AdvisoryPatternArmPairFor(
		admitted, fixture.episode.ID, revisionID,
		1, "small-model", 2, "small-model",
		hex64ForSeed(10), hex64ForSeed(11), "mem018-admitted",
	)
	if err != nil {
		t.Fatalf("AdvisoryPatternArmPairFor() error = %v", err)
	}
	if input.GateName != "adversarial" {
		t.Fatalf("input.GateName = %q, want adversarial (carried from the decision, not re-supplied)", input.GateName)
	}

	// The whole point of composing rather than reinventing: this input must be
	// exactly what MEM-021's repository accepts, unmodified.
	if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
		t.Fatalf("RecordMemoryLessonArmPair() with the composed input error = %v", err)
	}
	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 {
		t.Fatalf("len(pairs) = %d, want 1", len(pairs))
	}
	if pairs[0].Void() {
		t.Fatalf("recorded pair unexpectedly void: %+v", pairs[0])
	}
	if pairs[0].GateName != "adversarial" {
		t.Fatalf("recorded GateName = %q, want adversarial", pairs[0].GateName)
	}
}

// TestMEM018_EndToEnd_OnlyTheSecondFailureOfTheMatchingGateEverReachesStorage
// is the adversarial case: simulate a run's whole sequence of send-backs
// across a wrong gate, a first failure, and a second failure, and confirm
// exactly one pair reaches storage -- the one MEM-018's rule actually admits.
func TestMEM018_EndToEnd_OnlyTheSecondFailureOfTheMatchingGateEverReachesStorage(t *testing.T) {
	fixture := newMEM018Fixture(t)
	revisionID := fixture.mustMintAdvisoryRevision(t, "end-to-end")

	type sendBackEvent struct {
		gate             string
		gateFailureCount uint64
		cleanAttempt     uint64
	}
	// A run's send-back history: a different gate fires first (must never
	// admit this pattern, which is indexed under "assembly"), then "assembly"
	// fails once (the clean arm -- must not admit), then "assembly" fails a
	// second time (the exposed arm -- must admit).
	events := []sendBackEvent{
		{gate: "adversarial", gateFailureCount: 1, cleanAttempt: 1},
		{gate: "assembly", gateFailureCount: 1, cleanAttempt: 2},
		{gate: "assembly", gateFailureCount: 2, cleanAttempt: 3},
	}
	recorded := 0
	for index, event := range events {
		decision := DecideAdvisoryPatternAdmission(AdvisoryPatternAdmissionRequest{
			IndexedGate: "assembly", SendBackGate: event.gate, GateFailureCount: event.gateFailureCount,
		})
		if !decision.Admit {
			continue
		}
		input, err := AdvisoryPatternArmPairFor(
			decision, fixture.episode.ID, revisionID,
			event.cleanAttempt-1, "small-model", event.cleanAttempt, "small-model",
			hex64ForSeed(100+index), hex64ForSeed(200+index),
			fmt.Sprintf("mem018-e2e-%d", index),
		)
		if err != nil {
			t.Fatalf("event %d: AdvisoryPatternArmPairFor() error = %v", index, err)
		}
		if err := fixture.repositories.RecordMemoryLessonArmPair(t.Context(), input); err != nil {
			t.Fatalf("event %d: RecordMemoryLessonArmPair() error = %v", index, err)
		}
		recorded++
	}
	if recorded != 1 {
		t.Fatalf("recorded %d pairs across the send-back sequence, want exactly 1 (only the exposed arm)", recorded)
	}
	pairs, err := fixture.repositories.ListMemoryLessonArmPairs(t.Context(), revisionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(pairs) != 1 || pairs[0].Clean.AttemptNumber != 2 || pairs[0].Exposed.AttemptNumber != 3 {
		t.Fatalf("pairs = %#v, want exactly the assembly gate's second-failure pair (clean=2, exposed=3)", pairs)
	}
}
