package storage

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-054. The source gate is waived because a hypothesis claims nothing; the
// form gates are not, because unmatchable material is pure cost whatever its
// epistemic status.

type observationFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
}

func newObservationFixture(t *testing.T, seed int) *observationFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	return &observationFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task:    task,
		episode: mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task),
	}
}

func (fixture *observationFixture) capture(
	t *testing.T, source AgentObservationSource, statement string,
) (ExtractedMemoryFact, bool) {
	t.Helper()
	fact, kept, err := fixture.repositories.CaptureAgentObservation(t.Context(), CaptureAgentObservation{
		Episode: fixture.episode, Source: source, Statement: statement,
	})
	if err != nil {
		t.Fatal(err)
	}
	return fact, kept
}

// TestCaptureAgentObservation_AdmitsWhatTheRunNoticedAsAHypothesis.
func TestCaptureAgentObservation_AdmitsWhatTheRunNoticedAsAHypothesis(t *testing.T) {
	ctx := t.Context()
	fixture := newObservationFixture(t, 8900)

	fact, kept := fixture.capture(t, AgentObservationClarification,
		"The request does not say whether an empty input is an error or an empty result.")
	if !kept {
		t.Fatal("a clarification question was refused")
	}
	if fact.Content.Kind != domain.MemoryArtifactKindObservationHypothesis {
		t.Fatalf("kind = %q, want an observation-hypothesis", fact.Content.Kind)
	}
	if fact.Upsert.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate: nothing about it is corroborated", fact.Upsert.Maturity)
	}
	// Navigation domain, so MEM-030's gate structurally bars it from any
	// correctness decision.
	grain, found, err := fixture.repositories.GetMemoryArtifactGrain(ctx, fact.Upsert.ArtifactID)
	if err != nil || !found {
		t.Fatalf("grain: %v (found=%v)", err, found)
	}
	if grain.Domain.MayInformCorrectness() {
		t.Fatalf("domain = %q, want one that cannot reach a correctness gate", grain.Domain)
	}
	if fact.Content.ObservationHypothesis.Strength != domain.EvidenceStrengthNone {
		t.Fatalf("strength = %q, want none", fact.Content.ObservationHypothesis.Strength)
	}
}

// TestCaptureAgentObservation_FortyIdenticalStatementsProduceOneArtifact is the
// ticket's own Verify, driven across forty episodes.
func TestCaptureAgentObservation_FortyIdenticalStatementsProduceOneArtifact(t *testing.T) {
	ctx := t.Context()
	fixture := newObservationFixture(t, 8910)
	statement := "The build script assumes a POSIX shell and this host does not have one."

	first, kept := fixture.capture(t, AgentObservationNarrative, statement)
	if !kept {
		t.Fatal("the first observation was refused")
	}
	for attempt := 2; attempt <= 40; attempt++ {
		episode, err := fixture.repositories.OpenEpisode(ctx, OpenEpisode{
			ID: testEpisodeID(t, 20000+attempt), ProjectID: fixture.projectID,
			RepositoryID: fixture.repositoryID, TaskID: fixture.task.ID,
			Attempt:                  uint64(attempt),
			FingerprintSchemaVersion: fixture.episode.FingerprintSchemaVersion,
			FingerprintHash:          fixture.episode.FingerprintHash,
			StartingRevision:         "deadbeefcafefeed",
			IdempotencyKey:           fmt.Sprintf("observation-attempt-%d", attempt),
		})
		if err != nil {
			t.Fatal(err)
		}
		// Said with different spacing each time, same claim. Whitespace is
		// exactly what the identity normalisation folds and nothing more --
		// domain.normalizeMemoryFactText is deliberately case-SENSITIVE, so
		// two capitalisations of one sentence remain two observations.
		said := "  " + statement + "  "
		if attempt%2 == 0 {
			said = strings.Join(strings.Fields(statement), "   ")
		}
		repeat, _, err := fixture.repositories.CaptureAgentObservation(ctx, CaptureAgentObservation{
			Episode: episode, Source: AgentObservationToolTrace, Statement: said,
		})
		if err != nil {
			t.Fatal(err)
		}
		if repeat.Upsert.Created {
			t.Fatalf("attempt %d minted a second artifact for one observation", attempt)
		}
	}

	summary, err := fixture.repositories.GetMemoryArtifactFactObservationSummary(
		ctx, first.Upsert.ArtifactID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.SupportingEpisodeCount != 40 {
		t.Fatalf("supporting episodes = %d, want forty runs against one hypothesis",
			summary.SupportingEpisodeCount)
	}
}

// TestCaptureAgentObservation_DistinctClaimsStayDistinct: normalisation folds
// whitespace only, because anything cleverer would be a similarity judgement
// and two statements differing in substance are two observations.
func TestCaptureAgentObservation_DistinctClaimsStayDistinct(t *testing.T) {
	fixture := newObservationFixture(t, 9000)
	first, _ := fixture.capture(t, AgentObservationNarrative, "The suite needs a POSIX shell.")
	second, _ := fixture.capture(t, AgentObservationNarrative, "The suite needs a POSIX shell and Python.")
	if first.Upsert.ArtifactID == second.Upsert.ArtifactID {
		t.Fatal("two different claims were folded into one hypothesis")
	}
}

// TestCaptureAgentObservation_TheFormGatesStillApply: the source gate is waived
// and these are not.
func TestCaptureAgentObservation_TheFormGatesStillApply(t *testing.T) {
	fixture := newObservationFixture(t, 9010)
	for name, statement := range map[string]string{
		"a temp path":  `The fixture under C:\Users\someone\AppData\Local\Temp\x9 was missing.`,
		"one run's id": "Something failed in run_0199f2c4-1d1d-7000-8000-0000000000aa.",
		"nothing":      "   ",
	} {
		if _, kept := fixture.capture(t, AgentObservationNarrative, statement); kept {
			t.Errorf("%s was kept: it can never match a later run", name)
		}
	}
}

// TestCaptureAgentObservation_TheSourceIsNotPartOfTheIdentity: the same
// observation arriving through two channels is one observation twice.
func TestCaptureAgentObservation_TheSourceIsNotPartOfTheIdentity(t *testing.T) {
	fixture := newObservationFixture(t, 9020)
	statement := "The generated client and the server disagree about the timeout field."
	narrated, _ := fixture.capture(t, AgentObservationNarrative, statement)
	traced, _ := fixture.capture(t, AgentObservationToolTrace, statement)
	if narrated.Upsert.ArtifactID != traced.Upsert.ArtifactID {
		t.Fatal("one observation seen through two channels minted two hypotheses")
	}
}

// TestCaptureAgentObservation_RefusesAnUndeclaredSourceOrEpisode: a refusal by
// a form gate is an ordinary outcome, but a malformed CALL is an error, and a
// caller must be able to tell them apart.
func TestCaptureAgentObservation_RefusesAnUndeclaredSourceOrEpisode(t *testing.T) {
	fixture := newObservationFixture(t, 9030)
	if _, _, err := fixture.repositories.CaptureAgentObservation(t.Context(), CaptureAgentObservation{
		Episode: fixture.episode, Source: "vibes", Statement: "something",
	}); err == nil {
		t.Fatal("an undeclared observation source was accepted")
	}
	if _, _, err := fixture.repositories.CaptureAgentObservation(t.Context(), CaptureAgentObservation{
		Source: AgentObservationNarrative, Statement: "something",
	}); err == nil {
		t.Fatal("an observation with no episode was accepted")
	}
}
