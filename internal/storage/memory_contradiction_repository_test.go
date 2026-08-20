package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-047. Contradictions are the curation queue and tombstones are what stops
// retirement from being a loop. Both are referenced throughout the memory
// design and neither existed until now, so these tests pin the properties the
// rest of the design assumes.

type contradictionFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	subject      domain.MemoryArtifactID
	counterpart  domain.MemoryArtifactID
}

func newContradictionFixture(t *testing.T, seed int) contradictionFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return contradictionFixture{
		repositories: repositories,
		projectID:    projectID,
		repositoryID: repositoryID,
		subject:      createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed),
		counterpart:  createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+1),
	}
}

func (fixture contradictionFixture) open(t *testing.T, id string, mutate func(*OpenMemoryContradiction)) (MemoryContradiction, error) {
	t.Helper()
	input := OpenMemoryContradiction{
		ID: id, ProjectID: fixture.projectID, Kind: ContradictionRejectionPattern,
		SubjectArtifactID: fixture.subject,
		DetailRedacted:    "rejected five times for the same stated reason",
		IdempotencyKey:    id,
	}
	if mutate != nil {
		mutate(&input)
	}
	return fixture.repositories.OpenMemoryContradiction(t.Context(), input)
}

func TestOpenMemoryContradiction_StoresAndReadsBack(t *testing.T) {
	fixture := newContradictionFixture(t, 5900)
	opened, err := fixture.open(t, "c-5900", nil)
	if err != nil {
		t.Fatal(err)
	}
	if opened.State != ContradictionOpen {
		t.Fatalf("State = %q, want open", opened.State)
	}

	stored, found, err := fixture.repositories.GetMemoryContradiction(t.Context(), "c-5900")
	if err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("the contradiction just opened was not found")
	}
	if stored.Kind != ContradictionRejectionPattern || stored.SubjectArtifactID != fixture.subject {
		t.Fatalf("stored = %#v", stored)
	}
	if stored.ResolvedBy != nil || stored.ResolvedAtMicros != nil {
		t.Fatal("an open contradiction carried a resolution")
	}
}

// TestOpenMemoryContradiction_IsIdempotent is the property that keeps the queue
// usable. Collision detection re-runs on every co-retrieval, so without this
// one disagreement would file one row per run.
func TestOpenMemoryContradiction_IsIdempotent(t *testing.T) {
	fixture := newContradictionFixture(t, 5910)
	first, err := fixture.open(t, "c-5910", nil)
	if err != nil {
		t.Fatal(err)
	}
	for range 5 {
		again, err := fixture.open(t, "c-5910", nil)
		if err != nil {
			t.Fatal(err)
		}
		if again.ID != first.ID || again.OpenedAtMicros != first.OpenedAtMicros {
			t.Fatalf("a retry produced a different contradiction: %#v vs %#v", again, first)
		}
	}
	count, err := fixture.repositories.CountOpenContradictions(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("open contradictions = %d after six identical filings, want 1", count)
	}
}

// TestOpenMemoryContradiction_CollisionMustNameItsCounterpart: only a collision
// has another party, and only a falsification names refuting evidence. Both
// directions are checked, because a kind carrying a field it has no meaning for
// is as wrong as one missing a field it needs.
func TestOpenMemoryContradiction_CollisionMustNameItsCounterpart(t *testing.T) {
	fixture := newContradictionFixture(t, 5920)

	if _, err := fixture.open(t, "c-no-counterpart", func(input *OpenMemoryContradiction) {
		input.Kind = ContradictionCollision
	}); err == nil {
		t.Fatal("a collision without a counterpart must be refused")
	}
	if _, err := fixture.open(t, "c-stray-counterpart", func(input *OpenMemoryContradiction) {
		input.Kind = ContradictionStaleness
		input.CounterpartArtifactID = &fixture.counterpart
	}); err == nil {
		t.Fatal("a non-collision naming a counterpart must be refused")
	}
	if _, err := fixture.open(t, "c-good-collision", func(input *OpenMemoryContradiction) {
		input.Kind = ContradictionCollision
		input.CounterpartArtifactID = &fixture.counterpart
	}); err != nil {
		t.Fatalf("a well-formed collision was refused: %v", err)
	}
}

func TestOpenMemoryContradiction_OnlyFalsificationNamesEvidence(t *testing.T) {
	fixture := newContradictionFixture(t, 5930)
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.open(t, "c-stray-evidence", func(input *OpenMemoryContradiction) {
		input.Kind = ContradictionStaleness
		input.EvidenceID = &evidenceID
	}); err == nil {
		t.Fatal("a non-falsification naming evidence must be refused")
	}
}

// TestResolveMemoryContradiction_ClosesTheQueueEntry and its siblings hold the
// state machine.
func TestResolveMemoryContradiction_ClosesTheQueueEntry(t *testing.T) {
	fixture := newContradictionFixture(t, 5940)
	if _, err := fixture.open(t, "c-5940", nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5940", ContradictionResolvedNotADefect, "approval-1",
	); err != nil {
		t.Fatal(err)
	}

	stored, _, err := fixture.repositories.GetMemoryContradiction(t.Context(), "c-5940")
	if err != nil {
		t.Fatal(err)
	}
	if stored.State != ContradictionResolvedNotADefect {
		t.Fatalf("State = %q, want resolved-not-a-defect", stored.State)
	}
	if stored.ResolvedBy == nil || *stored.ResolvedBy != "approval-1" {
		t.Fatal("a resolution must name who or what resolved it")
	}
	if stored.ResolvedAtMicros == nil {
		t.Fatal("a resolution must be timestamped")
	}

	count, err := fixture.repositories.CountOpenContradictions(t.Context(), fixture.projectID)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("open contradictions = %d after resolving the only one", count)
	}
}

// TestResolveMemoryContradiction_RefusesToReopenOrDoubleResolve: a resolved
// question must not quietly become unresolved. A genuine reopening is a new
// contradiction with its own row and its own opener.
func TestResolveMemoryContradiction_RefusesToReopenOrDoubleResolve(t *testing.T) {
	fixture := newContradictionFixture(t, 5950)
	if _, err := fixture.open(t, "c-5950", nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5950", ContradictionResolvedQuarantined, "oracle-re-execution",
	); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5950", ContradictionResolvedNarrowed, "someone-else",
	); err == nil {
		t.Fatal("resolving an already-resolved contradiction must be refused")
	}
	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5950", ContradictionOpen, "someone",
	); err == nil {
		t.Fatal("'open' is not a resolution and must be refused")
	}
}

func TestResolveMemoryContradiction_RequiresAResolver(t *testing.T) {
	fixture := newContradictionFixture(t, 5960)
	if _, err := fixture.open(t, "c-5960", nil); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5960", ContradictionResolvedNarrowed, "",
	); err == nil {
		t.Fatal("a resolution nobody can be attributed to is not a resolution")
	}
}

// TestHasOpenContradiction_IsTheAutoRetirementGuard: this predicate is what
// stops the retirement sweep from answering a question by deletion.
func TestHasOpenContradiction_IsTheAutoRetirementGuard(t *testing.T) {
	fixture := newContradictionFixture(t, 5970)

	blocked, err := fixture.repositories.HasOpenContradiction(t.Context(), fixture.subject)
	if err != nil {
		t.Fatal(err)
	}
	if blocked {
		t.Fatal("a memory with no contradictions must not be blocked")
	}

	if _, err := fixture.open(t, "c-5970", nil); err != nil {
		t.Fatal(err)
	}
	blocked, err = fixture.repositories.HasOpenContradiction(t.Context(), fixture.subject)
	if err != nil {
		t.Fatal(err)
	}
	if !blocked {
		t.Fatal("an open contradiction must block auto-retirement of its subject")
	}

	if err := fixture.repositories.ResolveMemoryContradiction(
		t.Context(), "c-5970", ContradictionResolvedNotADefect, "approval-2",
	); err != nil {
		t.Fatal(err)
	}
	blocked, err = fixture.repositories.HasOpenContradiction(t.Context(), fixture.subject)
	if err != nil {
		t.Fatal(err)
	}
	if blocked {
		t.Fatal("a resolved contradiction must stop blocking")
	}
}

// TestMemoryContradictions_AreResolvedNeverDeleted: a contradiction that was
// opened is a fact about what the system noticed. Resolving is a transition;
// deleting would erase the noticing.
func TestMemoryContradictions_AreResolvedNeverDeleted(t *testing.T) {
	fixture := newContradictionFixture(t, 5980)
	if _, err := fixture.open(t, "c-5980", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(
		t.Context(), `DELETE FROM memory_contradictions WHERE id = 'c-5980'`,
	); err == nil {
		t.Fatal("deleting a contradiction succeeded; the record of what was noticed is erasable")
	}
	// And the immutable fields cannot be rewritten under cover of a resolution.
	if _, err := fixture.repositories.database.sql.ExecContext(
		t.Context(), `UPDATE memory_contradictions SET kind = 'collision' WHERE id = 'c-5980'`,
	); err == nil {
		t.Fatal("a contradiction's kind was rewritten after the fact")
	}
}

func TestOpenMemoryContradiction_IsProjectBounded(t *testing.T) {
	fixture := newContradictionFixture(t, 5990)
	otherProject := testProjectID(t, 5995)
	otherRepository := testRepositoryID(t, 5995)
	mustCreateProjectRepository(t, fixture.repositories, otherProject, otherRepository)

	if _, err := fixture.open(t, "c-cross", func(input *OpenMemoryContradiction) {
		input.ProjectID = otherProject
	}); err == nil {
		t.Fatal("a contradiction naming another project's artifact must be refused")
	}
}

// -----------------------------------------------------------------------
// Tombstones
// -----------------------------------------------------------------------

// TestMintIsRefusedByTombstone_OnlyForACounterexample is the judgement the
// tombstone reasons encode.
//
// A memory that failed to earn its slot may be minted again and ranked down; a
// memory that was REFUTED may not, because §31 requires a successor to carry a
// new identity and fresh admission requirements, and re-minting from the same
// evidence is the repair-in-place that section forbids.
func TestMintIsRefusedByTombstone_OnlyForACounterexample(t *testing.T) {
	fixture := newContradictionFixture(t, 6000)
	evidenceID := mustCreateTombstoneEvidence(t, fixture)

	for _, testCase := range []struct {
		reason         MemoryTombstoneReason
		counterexample *domain.EvidenceID
		wantRefused    bool
	}{
		{TombstoneNeverUsed, nil, false},
		{TombstoneNeverEligible, nil, false},
		{TombstoneNeverPresented, nil, false},
		{TombstoneExpiredHypothesis, nil, false},
		{TombstoneInvalidatedWithCounterexample, &evidenceID, true},
	} {
		identity := "identity-" + string(testCase.reason)
		if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
			ProjectID: fixture.projectID, NormalisedIdentity: identity,
			Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
			Reason: testCase.reason, CounterexampleEvidenceID: testCase.counterexample,
			ExposuresAtRetirement: 7,
		}); err != nil {
			t.Fatalf("%s: %v", testCase.reason, err)
		}

		_, refused, err := fixture.repositories.MintIsRefusedByTombstone(
			t.Context(), fixture.projectID, identity)
		if err != nil {
			t.Fatal(err)
		}
		if refused != testCase.wantRefused {
			t.Fatalf("%s: refused = %v, want %v", testCase.reason, refused, testCase.wantRefused)
		}
	}
}

// TestRecordMemoryTombstone_CounterexampleIsRequiredExactlyWhereItMeansSomething
func TestRecordMemoryTombstone_CounterexampleIsRequiredExactlyWhereItMeansSomething(t *testing.T) {
	fixture := newContradictionFixture(t, 6010)
	evidenceID := mustCreateTombstoneEvidence(t, fixture)

	if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
		ProjectID: fixture.projectID, NormalisedIdentity: "no-counterexample",
		Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
		Reason: TombstoneInvalidatedWithCounterexample,
	}); err == nil {
		t.Fatal("a counterexample retirement without its counterexample must be refused")
	}
	if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
		ProjectID: fixture.projectID, NormalisedIdentity: "stray-counterexample",
		Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
		Reason: TombstoneNeverUsed, CounterexampleEvidenceID: &evidenceID,
	}); err == nil {
		t.Fatal("a never-used retirement naming a counterexample must be refused")
	}
}

// TestListMemoryTombstones_KeepsEveryRetirement: an identity can be retired more
// than once, and a re-mint that failed again is a later, different fact. The
// history is what a mint-time check reads, not only the latest verdict.
func TestListMemoryTombstones_KeepsEveryRetirement(t *testing.T) {
	fixture := newContradictionFixture(t, 6020)
	for range 3 {
		if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
			ProjectID: fixture.projectID, NormalisedIdentity: "repeatedly-retired",
			Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
			Reason: TombstoneNeverUsed, ExposuresAtRetirement: 3,
		}); err != nil {
			t.Fatal(err)
		}
	}
	tombstones, err := fixture.repositories.ListMemoryTombstones(
		t.Context(), fixture.projectID, "repeatedly-retired")
	if err != nil {
		t.Fatal(err)
	}
	if len(tombstones) == 0 {
		t.Fatal("no tombstone survived")
	}
	if tombstones[0].ExposuresAtRetirement != 3 {
		t.Fatalf("ExposuresAtRetirement = %d, want 3: the count is what distinguishes 'expired after honest attempts' from 'nobody ever ran the ladder'",
			tombstones[0].ExposuresAtRetirement)
	}
}

// TestMemoryTombstones_AreImmutable: a tombstone must outlive the artifact it
// describes, and an editable one reopens the churn loop it exists to close.
func TestMemoryTombstones_AreImmutable(t *testing.T) {
	fixture := newContradictionFixture(t, 6030)
	if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
		ProjectID: fixture.projectID, NormalisedIdentity: "immutable",
		Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
		Reason: TombstoneNeverUsed,
	}); err != nil {
		t.Fatal(err)
	}
	for name, statement := range map[string]string{
		"update": `UPDATE memory_tombstones SET reason = 'never-eligible'`,
		"delete": `DELETE FROM memory_tombstones`,
	} {
		if _, err := fixture.repositories.database.sql.ExecContext(t.Context(), statement); err == nil {
			t.Fatalf("%s on memory_tombstones succeeded", name)
		}
	}
}

// TestMintIsRefusedByTombstone_IsProjectScoped: one project's retirement must
// not forbid another project from learning the same thing.
func TestMintIsRefusedByTombstone_IsProjectScoped(t *testing.T) {
	fixture := newContradictionFixture(t, 6040)
	evidenceID := mustCreateTombstoneEvidence(t, fixture)
	if err := fixture.repositories.RecordMemoryTombstone(t.Context(), RecordMemoryTombstone{
		ProjectID: fixture.projectID, NormalisedIdentity: "shared-identity",
		Kind: domain.MemoryArtifactKindRepositoryFact, RetiredArtifactID: fixture.subject,
		Reason: TombstoneInvalidatedWithCounterexample, CounterexampleEvidenceID: &evidenceID,
	}); err != nil {
		t.Fatal(err)
	}

	other := testProjectID(t, 6045)
	otherRepository := testRepositoryID(t, 6045)
	mustCreateProjectRepository(t, fixture.repositories, other, otherRepository)

	_, refused, err := fixture.repositories.MintIsRefusedByTombstone(t.Context(), other, "shared-identity")
	if err != nil {
		t.Fatal(err)
	}
	if refused {
		t.Fatal("another project's tombstone forbade this project from minting")
	}
}

func mustCreateTombstoneEvidence(t *testing.T, fixture contradictionFixture) domain.EvidenceID {
	t.Helper()
	threadID := testThreadID(t, 7000)
	if _, err := fixture.repositories.CreateThread(t.Context(), CreateThread{
		ID: threadID, ProjectID: fixture.projectID, RepositoryID: fixture.repositoryID, Title: "Tombstone fixture",
	}); err != nil {
		t.Fatal(err)
	}
	task, err := fixture.repositories.CreateTask(t.Context(), CreateTask{
		ID: testTaskID(t, 7001), ThreadID: threadID, RepositoryID: fixture.repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "tombstone-fixture-task",
	})
	if err != nil {
		t.Fatal(err)
	}
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(t.Context(), CreateValidation{
		ID: validationID, TaskID: task.ID, State: domain.ValidationStateFailed,
		Severity: domain.ValidationSeverityBlocking, ProfileName: "tombstone-counterexample",
	}); err != nil {
		t.Fatal(err)
	}
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateEvidence(t.Context(), CreateEvidence{
		ID: evidenceID, ValidationID: validationID, TaskID: task.ID,
		AssuranceLevel: domain.AssuranceLevelRuntimeOnly,
		EvidenceType:   "counterexample", ContentHash: strings.Repeat("d", 64),
	}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
