package storage

import (
	"strconv"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-048. Traversal has to work from any grain a run might be holding, return
// addresses rather than content, and be bounded before the query runs.

type traversalFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	task         Task
	episode      Episode
	artifactID   domain.MemoryArtifactID
	revisionID   domain.MemoryArtifactRevisionID
}

func newTraversalFixture(t *testing.T, seed int) *traversalFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	artifactID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+30)
	revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &traversalFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		task: task, episode: episode, artifactID: artifactID, revisionID: revision.RevisionID,
	}
}

func (fixture *traversalFixture) artifact(t *testing.T, seed int) domain.MemoryArtifactID {
	t.Helper()
	return createMemoryArtifactFixture(t, fixture.repositories, fixture.projectID, fixture.repositoryID, seed)
}

// TestMemoryAddress_RoundTrips: the address is what the event table stores, and
// one a reader cannot parse back is a log line nobody can act on.
func TestMemoryAddress_RoundTrips(t *testing.T) {
	for _, address := range []MemoryAddress{
		{Kind: MemoryAddressEvidence, ID: "evd_1"},
		{Kind: MemoryAddressEpisode, ID: "epi_1"},
		{Kind: MemoryAddressArtifact, ID: "mem_1"},
		{Kind: MemoryAddressRevision, ID: "mrv_1"},
		{Kind: MemoryAddressStatement, ID: "mrv_1", Ordinal: 3},
	} {
		parsed, err := ParseMemoryAddress(address.String())
		if err != nil {
			t.Fatalf("%s: %v", address, err)
		}
		if parsed != address {
			t.Fatalf("%s round-tripped to %#v", address, parsed)
		}
	}
}

func TestMemoryAddress_RefusesMalformedForms(t *testing.T) {
	for _, malformed := range []string{
		"", "mem_1", "nonsense:mem_1", "statement:mrv_1", "statement:mrv_1#x", "artifact:",
	} {
		if _, err := ParseMemoryAddress(malformed); err == nil {
			t.Fatalf("%q was parsed rather than refused", malformed)
		}
	}
	// An ordinal on a non-statement address is a category error, not a value to
	// ignore: it would silently name a claim inside something that has none.
	if err := (MemoryAddress{Kind: MemoryAddressArtifact, ID: "mem_1", Ordinal: 2}).Validate(); err == nil {
		t.Fatal("an artifact address carrying an ordinal was accepted")
	}
}

// TestTraverseMemory_EvidenceCannotDescend: L0 is the floor of the graph as
// well as of the budget, and "there is nothing below this" is a different
// answer from "nothing matched".
func TestTraverseMemory_EvidenceCannotDescend(t *testing.T) {
	fixture := newTraversalFixture(t, 7400)
	result, err := fixture.repositories.TraverseMemory(t.Context(),
		MemoryAddress{Kind: MemoryAddressEvidence, ID: "evd_whatever"},
		MemoryTraversalDescend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if result.Stop != MemoryTraversalStopAtFloor {
		t.Fatalf("stop = %q, want the typed floor refusal", result.Stop)
	}
	if len(result.Results) != 0 {
		t.Fatalf("results = %#v, want none", result.Results)
	}
}

// TestTraverseMemory_EpisodeIsAContainerNotANode: an episode ascends to what it
// touched and refuses everything else, by name.
func TestTraverseMemory_EpisodeIsAContainerNotANode(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7410)
	if err := fixture.repositories.RecordMemoryArtifactSupportingEpisode(
		ctx, fixture.artifactID, fixture.episode.ID); err != nil {
		t.Fatal(err)
	}
	from := MemoryAddress{Kind: MemoryAddressEpisode, ID: fixture.episode.ID.String()}

	up, err := fixture.repositories.TraverseMemory(ctx, from, MemoryTraversalAscend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.Results) != 1 || up.Results[0].Kind != MemoryAddressArtifact ||
		up.Results[0].ID != fixture.artifactID.String() {
		t.Fatalf("ascent = %#v, want the artifact this episode touched", up.Results)
	}
	for _, refused := range []MemoryTraversalOperation{
		MemoryTraversalDescend, MemoryTraversalLateral, MemoryTraversalCite,
	} {
		result, err := fixture.repositories.TraverseMemory(ctx, from, refused, MemoryTraversalBudget{})
		if err != nil {
			t.Fatal(err)
		}
		if result.Stop != MemoryTraversalStopNotApplicable {
			t.Fatalf("%s from an episode = %q, want a typed refusal", refused, result.Stop)
		}
	}
}

// TestTraverseMemory_CiteReturnsAddressesAndNoContent is the property the
// return type enforces: an evidence bundle wants provenance links and a person
// wants a clickable row; neither wants the bytes in a run's context.
func TestTraverseMemory_CiteReturnsAddressesAndNoContent(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7420)
	evidenceID := fixture.linkEvidence(t, 7421)

	result, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressRevision, ID: fixture.revisionID.String()},
		MemoryTraversalCite, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 {
		t.Fatalf("cite = %#v, want the one linked evidence row", result.Results)
	}
	if result.Results[0].Kind != MemoryAddressEvidence || result.Results[0].ID != evidenceID.String() {
		t.Fatalf("cite = %#v, want evidence:%s", result.Results[0], evidenceID)
	}
}

// TestTraverseMemory_AscentReportsFanOutRatherThanReturningEverything: fan-out
// is bounded BEFORE the query runs, and a bound that binds says so.
func TestTraverseMemory_AscentReportsFanOutRatherThanReturningEverything(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7430)
	for index := 0; index < 5; index++ {
		descendant := fixture.artifact(t, 7440+index*2)
		if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(
			ctx, descendant, fixture.artifactID); err != nil {
			t.Fatal(err)
		}
	}

	result, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		MemoryTraversalAscend, MemoryTraversalBudget{FanOut: 3})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 3 {
		t.Fatalf("results = %d, want exactly the bound", len(result.Results))
	}
	if result.Stop != MemoryTraversalStopFanOut {
		t.Fatalf("stop = %q, want fan-out-limit: a truncated neighbourhood and a complete one must not look alike",
			result.Stop)
	}

	// Unbounded-by-default is still bounded, and a neighbourhood inside the
	// bound reports no stop at all.
	whole, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		MemoryTraversalAscend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(whole.Results) != 5 || whole.Stop != "" {
		t.Fatalf("unbounded ascent = %d result(s) stop %q, want all five and no stop",
			len(whole.Results), whole.Stop)
	}
}

// TestTraverseMemory_DescentFollowsDerivedFromOnlyByDefault: the two edges mean
// different things, and a caller that conflates them is asking a question it
// cannot interpret.
func TestTraverseMemory_DescentFollowsDerivedFromOnlyByDefault(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7460)
	semantic := fixture.artifact(t, 7462)
	contextual := fixture.artifact(t, 7464)
	if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, fixture.artifactID, semantic); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordMemoryArtifactInfluencedBy(ctx, fixture.artifactID, contextual); err != nil {
		t.Fatal(err)
	}
	from := MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()}

	narrow, err := fixture.repositories.TraverseMemory(ctx, from, MemoryTraversalDescend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(narrow.Results) != 1 || narrow.Results[0].ID != semantic.String() {
		t.Fatalf("default descent = %#v, want the semantic ancestor alone", narrow.Results)
	}

	wide, err := fixture.repositories.TraverseMemory(ctx, from, MemoryTraversalDescend,
		MemoryTraversalBudget{IncludeInfluencedBy: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(wide.Results) != 2 {
		t.Fatalf("widened descent = %#v, want both edges", wide.Results)
	}
}

// TestTraverseMemory_StatementDescendsToItsOwnCitation is the whole point of
// statement-grained citations: a reader who disagrees with one line drills into
// that line's row, not into everything the projection was built from.
func TestTraverseMemory_StatementDescendsToItsOwnCitation(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7480)
	firstSource := fixture.artifact(t, 7482)
	secondSource := fixture.artifact(t, 7484)
	first, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, firstSource)
	if err != nil {
		t.Fatal(err)
	}
	second, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, secondSource)
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.CheckAndRecordStatementCitations(ctx, fixture.revisionID,
		[]MemoryStatementCitation{
			{Ordinal: 0, CitedRevisionID: first.RevisionID},
			{Ordinal: 1, CitedRevisionID: second.RevisionID},
		}); err != nil {
		t.Fatal(err)
	}

	result, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressStatement, ID: fixture.revisionID.String(), Ordinal: 1},
		MemoryTraversalDescend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 || result.Results[0].ID != second.RevisionID.String() {
		t.Fatalf("statement descent = %#v, want only the row THAT line cites", result.Results)
	}

	// And it ascends to its containing revision, from which ordinary artifact
	// ascent continues.
	up, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressStatement, ID: fixture.revisionID.String(), Ordinal: 1},
		MemoryTraversalAscend, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(up.Results) != 1 || up.Results[0].Kind != MemoryAddressRevision ||
		up.Results[0].ID != fixture.revisionID.String() {
		t.Fatalf("statement ascent = %#v, want its containing revision", up.Results)
	}
}

// TestTraverseMemory_LateralIsEmptyAndKnownWithoutParents: from an artifact
// with no parents, "no siblings" is an answer rather than a failure.
func TestTraverseMemory_LateralIsEmptyAndKnownWithoutParents(t *testing.T) {
	fixture := newTraversalFixture(t, 7500)
	result, err := fixture.repositories.TraverseMemory(t.Context(),
		MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		MemoryTraversalLateral, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 0 || result.Stop != "" {
		t.Fatalf("lateral = %#v stop %q, want empty and unstopped", result.Results, result.Stop)
	}
}

// TestTraverseMemory_LateralFindsTheOtherChildrenOfMyParents.
func TestTraverseMemory_LateralFindsTheOtherChildrenOfMyParents(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7510)
	parent := fixture.artifact(t, 7512)
	sibling := fixture.artifact(t, 7514)
	for _, child := range []domain.MemoryArtifactID{fixture.artifactID, sibling} {
		if err := fixture.repositories.RecordMemoryArtifactDerivedFrom(ctx, child, parent); err != nil {
			t.Fatal(err)
		}
	}

	result, err := fixture.repositories.TraverseMemory(ctx,
		MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		MemoryTraversalLateral, MemoryTraversalBudget{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Results) != 1 || result.Results[0].ID != sibling.String() {
		t.Fatalf("lateral = %#v, want the sibling and never the node itself", result.Results)
	}
}

// TestRecordMemoryTraversal_IsMeasurableAndImmutable is why the table exists:
// a traversal nothing records is a traversal nobody can measure.
func TestRecordMemoryTraversal_IsMeasurableAndImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newTraversalFixture(t, 7520)
	from := MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()}
	if err := fixture.repositories.RecordMemoryTraversal(ctx, RecordMemoryTraversal{
		ID: "traversal-7520", ProjectID: fixture.projectID,
		TaskID: &fixture.task.ID, EpisodeID: &fixture.episode.ID,
		From: from, Operation: MemoryTraversalAscend,
		ResultCount: 3, Stop: MemoryTraversalStopFanOut, CostMicros: 1200,
	}); err != nil {
		t.Fatal(err)
	}

	events, err := fixture.repositories.ListMemoryTraversalsForProject(ctx, fixture.projectID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("events = %#v, want the one recorded traversal", events)
	}
	event := events[0]
	switch {
	case event.FromAddress != from.String():
		t.Fatalf("from = %q, want %q", event.FromAddress, from)
	case event.Operation != MemoryTraversalAscend:
		t.Fatalf("operation = %q", event.Operation)
	case event.ResultCount != 3:
		t.Fatalf("result count = %d", event.ResultCount)
	case event.Stop != MemoryTraversalStopFanOut:
		t.Fatalf("stop = %q, want the bound that fired recorded", event.Stop)
	case event.IncludeInfluencedBy:
		t.Fatal("a derived_from-only traversal was recorded as including influenced_by")
	}

	// A traversal is a historical fact about a read that happened. Rewriting one
	// would make the measurement it exists for unfalsifiable.
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_traversal_events SET result_count = 99 WHERE id = ?`, "traversal-7520",
	); err == nil {
		t.Fatal("a recorded traversal was rewritten")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`DELETE FROM memory_traversal_events WHERE id = ?`, "traversal-7520",
	); err == nil {
		t.Fatal("a recorded traversal was deleted")
	}
}

// TestRecordMemoryTraversal_RefusesAnEpisodeFromAnotherProject: a traversal
// filed under the wrong project would make every per-project measurement wrong
// in a way nobody would notice.
func TestRecordMemoryTraversal_RefusesAnEpisodeFromAnotherProject(t *testing.T) {
	fixture := newTraversalFixture(t, 7530)
	other := newTraversalFixture(t, 7540)
	err := fixture.repositories.RecordMemoryTraversal(t.Context(), RecordMemoryTraversal{
		ID: "traversal-cross", ProjectID: fixture.projectID,
		EpisodeID: &other.episode.ID,
		From:      MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		Operation: MemoryTraversalAscend,
	})
	if err == nil {
		t.Fatal("a traversal was filed against another project's episode")
	}
}

// TestRecordMemoryTraversal_RefusesAnUndeclaredOperation keeps the log's
// vocabulary closed: an operation nobody declared is one no reader can group by.
func TestRecordMemoryTraversal_RefusesAnUndeclaredOperation(t *testing.T) {
	fixture := newTraversalFixture(t, 7550)
	if err := fixture.repositories.RecordMemoryTraversal(t.Context(), RecordMemoryTraversal{
		ID: "traversal-bad-op", ProjectID: fixture.projectID,
		From:      MemoryAddress{Kind: MemoryAddressArtifact, ID: fixture.artifactID.String()},
		Operation: "wander",
	}); err == nil {
		t.Fatal("an undeclared traversal operation was recorded")
	}
}

// linkEvidence mints one validation and evidence row and links it to the
// fixture's revision, which is what Cite reads back.
func (fixture *traversalFixture) linkEvidence(t *testing.T, seed int) domain.EvidenceID {
	t.Helper()
	ctx := t.Context()
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateValidation(ctx, CreateValidation{
		ID: validationID, TaskID: fixture.task.ID, State: domain.ValidationStatePassed,
		Severity: domain.ValidationSeverityAdvisory, ProfileName: "traversal-fixture",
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
		EvidenceType:   "traversal-fixture",
		ContentHash:    strings.Repeat(strconv.Itoa(seed%10), 64),
	}); err != nil {
		t.Fatal(err)
	}
	if err := fixture.repositories.RecordMemoryArtifactSupportingEvidence(ctx, fixture.revisionID,
		domain.SupportingEvidenceRecord{
			Evidence: evidenceID,
			Source:   domain.EvidenceSourceKindAutomatedValidationRun,
			Strength: domain.EvidenceStrengthCorroborated,
		}); err != nil {
		t.Fatal(err)
	}
	return evidenceID
}
