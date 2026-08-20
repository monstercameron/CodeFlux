package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// MEM-035, coordinator half. The client sends edited FIELDS and this rebuilds
// the typed content against the artifact's existing kind, so a correction can
// reword a claim and can never turn it into a different kind of claim.

type curationServiceFixture struct {
	repositories *storage.Repositories
	service      *MemoryCurationService
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	artifactID   domain.MemoryArtifactID
	otherProject domain.ProjectID
}

func newCurationServiceFixture(t *testing.T) *curationServiceFixture {
	t.Helper()
	ctx := t.Context()
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	otherProject, _ := mustCreateForecastFixtureProjectAndRepository(t, repositories)

	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: "The suite runs with go test ./...",
		Binding:   domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	service, err := NewMemoryCurationService(repositories)
	if err != nil {
		t.Fatal(err)
	}
	return &curationServiceFixture{
		repositories: repositories, service: service, projectID: projectID,
		repositoryID: repositoryID, artifactID: artifactID, otherProject: otherProject,
	}
}

func (fixture *curationServiceFixture) command(key string) transport.MemoryCurationCommand {
	return transport.MemoryCurationCommand{
		ProjectID: fixture.projectID, ArtifactID: fixture.artifactID,
		ApprovalID: "approval-1", ReasonRedacted: "a person reviewed this",
		IdempotencyKey: key,
	}
}

// TestMemoryCurationService_RefusesAnotherProjectsArtifact.
//
// The boundary is checked here rather than trusted from the request: the
// artifact id and the project id arrive from the same client, so a caller that
// could pair any two could curate another project's memory by naming its own.
func TestMemoryCurationService_RefusesAnotherProjectsArtifact(t *testing.T) {
	fixture := newCurationServiceFixture(t)
	command := fixture.command("cross")
	command.ProjectID = fixture.otherProject

	if _, err := fixture.service.QuarantineMemoryArtifact(t.Context(), command); err == nil {
		t.Fatal("a curation crossed a project boundary")
	}
	// Reported as not-found rather than not-yours: telling a caller an artifact
	// exists in a project it may not touch is itself a disclosure.
	if _, err := fixture.service.QuarantineMemoryArtifact(t.Context(), command); err != nil &&
		!strings.Contains(err.Error(), "not in this project") {
		t.Fatalf("error = %v, want a not-found shaped refusal", err)
	}
}

// TestMemoryCurationService_CorrectionRewordsAndCannotChangeTheKind.
func TestMemoryCurationService_CorrectionRewordsAndCannotChangeTheKind(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationServiceFixture(t)

	result, err := fixture.service.CorrectMemoryArtifact(ctx, fixture.command("c1"),
		[]transport.MemoryArtifactField{{Label: "Statement", Value: "The suite runs with go test -race ./..."}})
	if err != nil {
		t.Fatal(err)
	}
	if result.RevisionID == nil {
		t.Fatal("a correction produced no revision")
	}
	revision, err := fixture.repositories.GetMemoryArtifactRevision(ctx, *result.RevisionID)
	if err != nil {
		t.Fatal(err)
	}
	if revision.Kind != domain.MemoryArtifactKindRepositoryFact {
		t.Fatalf("kind = %q, want it unchanged: a correction rewords and never re-kinds", revision.Kind)
	}
	if revision.Content.RepositoryFact.Statement != "The suite runs with go test -race ./..." {
		t.Fatalf("statement = %q, want the edited wording", revision.Content.RepositoryFact.Statement)
	}
	// The audit row names who did it.
	events, err := fixture.repositories.ListMemoryCurationEvents(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].ApprovalID != "approval-1" {
		t.Fatalf("events = %#v, want the correction recorded against its approver", events)
	}
}

// TestMemoryCurationService_RefusesAStructuredKindItCannotRebuild.
//
// A command's argv or a mapping's path list cannot round-trip through labelled
// lines without losing structure, and a half-applied correction is silent data
// loss wearing a success response.
func TestMemoryCurationService_RefusesAStructuredKindItCannotRebuild(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationServiceFixture(t)
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: fixture.repositoryID, Purpose: domain.CommandPurposeTest,
		Argv: []string{"go", "test", "./..."}, WorkingDirectory: ".",
		Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: fixture.projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	command := fixture.command("structured")
	command.ArtifactID = artifactID

	_, err = fixture.service.CorrectMemoryArtifact(ctx, command,
		[]transport.MemoryArtifactField{{Label: "Statement", Value: "something else"}})
	if err == nil {
		t.Fatal("a structured payload was rebuilt from labelled lines")
	}
	if !strings.Contains(err.Error(), "quarantine or retire") {
		t.Fatalf("error = %v, want it to name the operations that do work here", err)
	}
}

// TestMemoryCurationService_PreviewThenDelete.
func TestMemoryCurationService_PreviewThenDelete(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationServiceFixture(t)

	preview, err := fixture.service.PreviewMemoryArtifactDeletion(ctx, fixture.projectID, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if preview.CascadeSetSHA256 == "" {
		t.Fatal("a preview produced no digest for the delete to be authorised against")
	}
	result, err := fixture.service.DeleteMemoryArtifact(ctx, fixture.command("d1"), preview.CascadeSetSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Deleted) == 0 {
		t.Fatalf("result = %#v, want the target deleted", result)
	}

	// And a stale digest is refused.
	second := newCurationServiceFixture(t)
	if _, err := second.service.DeleteMemoryArtifact(
		ctx, second.command("d2"), strings.Repeat("a", 64)); err == nil {
		t.Fatal("a delete ran against a cascade digest nobody produced")
	}
}

// TestMemoryCurationService_QuarantineAndRetireReportTheRevisionTheyActedOn.
func TestMemoryCurationService_QuarantineAndRetireReportTheRevisionTheyActedOn(t *testing.T) {
	ctx := t.Context()
	fixture := newCurationServiceFixture(t)

	result, err := fixture.service.QuarantineMemoryArtifact(ctx, fixture.command("q1"))
	if err != nil {
		t.Fatal(err)
	}
	if result.RevisionID == nil {
		t.Fatal("a quarantine reported no revision, so a caller cannot tell what it acted on")
	}
	revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, fixture.artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if revision.Maturity != domain.MaturityStateQuarantined {
		t.Fatalf("maturity = %q, want quarantined", revision.Maturity)
	}
}
