package storage

import (
	"fmt"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-055. The canonical order, and the two ways it is easy to get backwards.

type mintPipelineFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
}

func newMintPipelineFixture(t *testing.T, seed int) *mintPipelineFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	return &mintPipelineFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task:    task,
		episode: mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task),
	}
}

func (fixture *mintPipelineFixture) factContent(t *testing.T, statement string) domain.MemoryArtifactContent {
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

func (fixture *mintPipelineFixture) mint(
	t *testing.T, content domain.MemoryArtifactContent, seed string,
) MintMemoryOutcome {
	t.Helper()
	outcome, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{
			Episode: fixture.episode, Content: content, DeterministicSeed: seed,
		})
	if err != nil {
		t.Fatal(err)
	}
	return outcome
}

// TestMintPipeline_AdmitsAWellFormedCandidate is the happy path, so the refusal
// tests below are refusing something that would otherwise be admitted.
func TestMintPipeline_AdmitsAWellFormedCandidate(t *testing.T) {
	fixture := newMintPipelineFixture(t, 9100)
	outcome := fixture.mint(t, fixture.factContent(t, "The suite runs with go test ./..."), "well-formed")
	if outcome.Refused {
		t.Fatalf("a well-formed candidate was refused by %q", outcome.Gate)
	}
	if !outcome.Minted {
		t.Fatalf("outcome = %#v, want a mint", outcome)
	}
	if outcome.Upsert.Maturity != domain.MaturityStateCandidate {
		t.Fatalf("maturity = %q, want candidate: nothing has corroborated it", outcome.Upsert.Maturity)
	}
}

// TestMintPipeline_Q1RefusesAVolatileBinding is the ticket's own Verify.
func TestMintPipeline_Q1RefusesAVolatileBinding(t *testing.T) {
	ctx := t.Context()
	fixture := newMintPipelineFixture(t, 9110)
	outcome := fixture.mint(t,
		fixture.factContent(t, `Tests read their fixture from C:\Users\someone\AppData\Local\Temp\t7.`),
		"volatile")
	if !outcome.Refused || outcome.Gate != MintRefusedByVolatileBinding {
		t.Fatalf("outcome = %#v, want a Q1 refusal", outcome)
	}
	// Every refusal writes a row naming its gate: a refusal nobody can see is
	// indistinguishable from a run that observed nothing.
	refusals, err := fixture.repositories.ListMemoryMintRefusalsForEpisode(ctx, fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(refusals) != 1 || refusals[0].Gate != MintRefusedByVolatileBinding {
		t.Fatalf("refusals = %#v, want one naming Q1", refusals)
	}
	if refusals[0].DetailRedacted == "" {
		t.Fatal("a refusal recorded no detail")
	}
}

// TestMintPipeline_Q3RefusesWhatTheRendererCannotRender is the cheapest and
// most revealing gate: if the fields do not describe an actionable claim, the
// memory is malformed.
func TestMintPipeline_Q3RefusesWhatTheRendererCannotRender(t *testing.T) {
	fixture := newMintPipelineFixture(t, 9120)
	// A content value carrying a declared kind and no payload is exactly what
	// the renderer cannot turn into a sentence.
	outcome, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{
			Episode:           fixture.episode,
			Content:           domain.MemoryArtifactContent{Kind: domain.MemoryArtifactKindRepositoryFact},
			DeterministicSeed: "unrenderable",
		})
	// Validate catches a payload-less union before the gate does, which is the
	// stronger refusal: the type system got there first.
	if err == nil && (!outcome.Refused || outcome.Gate != MintRefusedByUnrenderable) {
		t.Fatalf("outcome = %#v err = %v, want a refusal", outcome, err)
	}
}

// TestMintPipeline_Q5RefusesAStaleBindingAndSkipsAnUnknownHead.
//
// "We could not tell whether this was stale" is not "this was stale", and
// refusing on a failed head read would drop good memory for a reason that has
// nothing to do with the memory.
func TestMintPipeline_Q5RefusesAStaleBindingAndSkipsAnUnknownHead(t *testing.T) {
	fixture := newMintPipelineFixture(t, 9130)
	content := fixture.factContent(t, "The suite runs with go test ./...")

	stale, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{
			Episode: fixture.episode, Content: content,
			DeterministicSeed: "stale", HeadRevision: "0123456789abcdef",
		})
	if err != nil {
		t.Fatal(err)
	}
	if !stale.Refused || stale.Gate != MintRefusedByStaleOnArrival {
		t.Fatalf("outcome = %#v, want a Q5 refusal", stale)
	}

	unknown := fixture.mint(t, content, "unknown-head")
	if unknown.Refused {
		t.Fatalf("an unknown head refused a candidate by %q: unknown is not stale", unknown.Gate)
	}
}

// TestMintPipeline_TheTombstoneIsCheckedBeforeDedupe is the first ordering that
// is easy to get backwards.
//
// Reversed, a retired identity meets the dedupe path first, matches the
// artifact it was retired from, and is RECONFIRMED back into life -- the
// retirement silently undone by the mechanism meant to notice it.
func TestMintPipeline_TheTombstoneIsCheckedBeforeDedupe(t *testing.T) {
	ctx := t.Context()
	fixture := newMintPipelineFixture(t, 9140)
	content := fixture.factContent(t, "The suite runs with go test ./...")

	first := fixture.mint(t, content, "before-retirement")
	if !first.Minted {
		t.Fatalf("outcome = %#v, want the original mint", first)
	}
	identity, err := domain.NormalizedMemoryFactIdentity(content)
	if err != nil {
		t.Fatal(err)
	}
	evidenceID := mustCounterexampleEvidence(t, fixture)
	if err := fixture.repositories.RecordMemoryTombstone(ctx, RecordMemoryTombstone{
		ProjectID: fixture.projectID, NormalisedIdentity: identity,
		Kind: content.Kind, RetiredArtifactID: first.Upsert.ArtifactID,
		Reason: TombstoneInvalidatedWithCounterexample, CounterexampleEvidenceID: &evidenceID,
	}); err != nil {
		t.Fatal(err)
	}

	again := fixture.mint(t, content, "after-retirement")
	if !again.Refused || again.Gate != MintRefusedByTombstone {
		t.Fatalf("outcome = %#v, want the retirement to hold: dedupe reconfirmed a retired identity", again)
	}
}

// TestMintPipeline_TheCollisionIsCheckedAfterDedupe is the second ordering.
//
// Reversed, two artifacts that are the SAME fact look like two that disagree,
// and a dedupe failure gets filed as a contradiction -- the ledger fills with
// disagreements between a fact and itself.
func TestMintPipeline_TheCollisionIsCheckedAfterDedupe(t *testing.T) {
	ctx := t.Context()
	fixture := newMintPipelineFixture(t, 9150)
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: fixture.repositoryID, Purpose: domain.CommandPurposeBuild,
		Argv: []string{"go", "build", "./..."}, WorkingDirectory: ".",
		Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}

	if outcome := fixture.mint(t, content, "collision-first"); !outcome.Minted {
		t.Fatalf("outcome = %#v", outcome)
	}
	// The same fact again: a reconfirmation, which must file nothing. It shares
	// a collision key with itself, so a pre-dedupe check would file here.
	repeat := fixture.mint(t, content, "collision-first")
	if repeat.Collided {
		t.Fatal("a reconfirmation filed a contradiction: a dedupe hit is not a disagreement")
	}
	open, err := fixture.repositories.CountOpenContradictions(ctx, fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if open != 0 {
		t.Fatalf("%d contradiction(s) open after a reconfirmation", open)
	}
}

// TestMintPipeline_TheMintCapRefusesAndRecords: a capped run and a quiet one
// look identical otherwise, and only one of them means the caps are wrong.
func TestMintPipeline_TheMintCapRefusesAndRecords(t *testing.T) {
	ctx := t.Context()
	fixture := newMintPipelineFixture(t, 9160)
	for index := 0; index < MaximumEpisodeHypotheses; index++ {
		content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
			Repository: fixture.repositoryID,
			Statement:  fmt.Sprintf("Observation number %d looked worth writing down.", index),
			Strength:   domain.EvidenceStrengthNone,
		})
		if err != nil {
			t.Fatal(err)
		}
		if outcome := fixture.mint(t, content, fmt.Sprintf("hypothesis-%d", index)); !outcome.Minted {
			t.Fatalf("hypothesis %d = %#v, want a mint below the cap", index, outcome)
		}
	}
	overflow, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: fixture.repositoryID,
		Statement:  "One observation too many.",
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	refused := fixture.mint(t, overflow, "hypothesis-overflow")
	if !refused.Refused || refused.Gate != MintRefusedByHypothesisCap {
		t.Fatalf("outcome = %#v, want the hypothesis cap to refuse", refused)
	}
	refusals, err := fixture.repositories.ListMemoryMintRefusalsForEpisode(ctx, fixture.episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(refusals) != 1 || !strings.Contains(refusals[0].DetailRedacted, "20") {
		t.Fatalf("refusals = %#v, want the count recorded with the refusal", refusals)
	}

	// A non-hypothesis still mints: the two allowances are separate, so one
	// chatty run cannot spend the whole episode's budget on observations.
	if outcome := fixture.mint(t, fixture.factContent(t, "The suite runs with go test ./..."), "fact"); !outcome.Minted {
		t.Fatalf("outcome = %#v, want the fact allowance untouched by hypotheses", outcome)
	}
}

// TestMintPipeline_SelfReportCannotAdmitAClaim, and the waiver that applies to
// a hypothesis because it claims nothing.
func TestMintPipeline_SelfReportCannotAdmitAClaim(t *testing.T) {
	fixture := newMintPipelineFixture(t, 9170)
	outcome, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{
			Episode: fixture.episode,
			Content: fixture.factContent(t, "The suite runs with go test ./..."),
			Evidence: &UpsertExtractedMemoryFactEvidence{
				Source: domain.EvidenceSourceKindAgentSelfReport, TaskID: fixture.task.ID,
				ContentHash: strings.Repeat("a", 64), EvidenceType: "self-report",
			},
			DeterministicSeed: "self-reported",
		})
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Refused || outcome.Gate != MintRefusedBySourceAdmission {
		t.Fatalf("outcome = %#v, want a source-admission refusal", outcome)
	}
}

// TestMintPipeline_AMalformedCallIsAnErrorAndARefusalIsNot: one malformed
// candidate must never abort a batch, so a refusal is an outcome; a malformed
// CALL is still an error.
func TestMintPipeline_AMalformedCallIsAnErrorAndARefusalIsNot(t *testing.T) {
	fixture := newMintPipelineFixture(t, 9180)
	if _, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{Content: fixture.factContent(t, "x"), DeterministicSeed: "orphan"},
	); err == nil {
		t.Fatal("a candidate with no episode was accepted")
	}
	if _, err := fixture.repositories.MintMemoryCandidateThroughPipeline(t.Context(),
		MintMemoryCandidate{Episode: fixture.episode, Content: fixture.factContent(t, "x")},
	); err == nil {
		t.Fatal("a candidate with no deterministic seed was accepted")
	}
}

func mustCounterexampleEvidence(t *testing.T, fixture *mintPipelineFixture) domain.EvidenceID {
	t.Helper()
	ctx := t.Context()
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(ctx, CreateValidation{
		ID: validationID, TaskID: fixture.task.ID, State: domain.ValidationStateFailed,
		Severity: domain.ValidationSeverityBlocking, ProfileName: "mint-pipeline-fixture",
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
		EvidenceType:   "counterexample", ContentHash: strings.Repeat("b", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
