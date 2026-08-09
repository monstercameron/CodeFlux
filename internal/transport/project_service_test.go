package transport

import (
	"context"
	"testing"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// projectApplicationStub answers with whatever a test hands it.
type projectApplicationStub struct {
	page       ProjectPage
	record     ProjectSummaryRecord
	listErr    error
	getErr     error
	setErr     error
	sawCursor  string
	sawLimit   uint32
	sawProject domain.ProjectID
	sawCommand SetProjectDescriptionCommand
}

func (stub *projectApplicationStub) ListProjects(
	_ context.Context, query ListProjectsQuery,
) (ProjectPage, error) {
	stub.sawCursor, stub.sawLimit = query.Cursor, query.Limit
	return stub.page, stub.listErr
}

func (stub *projectApplicationStub) GetProject(
	_ context.Context, projectID domain.ProjectID,
) (ProjectSummaryRecord, error) {
	stub.sawProject = projectID
	return stub.record, stub.getErr
}

func (stub *projectApplicationStub) SetProjectDescription(
	_ context.Context, command SetProjectDescriptionCommand,
) (ProjectSummaryRecord, error) {
	stub.sawCommand = command
	return stub.record, stub.setErr
}

func newProjectTestService(t *testing.T, application ProjectApplication) *ProjectService {
	t.Helper()
	service, err := NewProjectService(application)
	if err != nil {
		t.Fatal(err)
	}
	return service
}

func newProjectTestID(t *testing.T) domain.ProjectID {
	t.Helper()
	id, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestFE004AListingRowCarriesEveryFieldThatMakesItWorthReading is FE-004's
// requirement stated as an assertion: name, description, counts, and the
// identity that opens it, all intact across the boundary.
func TestFE004AListingRowCarriesEveryFieldThatMakesItWorthReading(t *testing.T) {
	description := "the ladder's own project"
	created := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	projectID := newProjectTestID(t)
	stub := &projectApplicationStub{page: ProjectPage{
		Projects: []ProjectSummaryRecord{{
			ProjectID: projectID, Name: "Engine", Description: &description,
			MetadataJSON: `{"kind":"ladder"}`,
			Counts: ProjectCountsRecord{
				Repositories: 1, Threads: 3, Tasks: 250, Artifacts: 512,
				RegisteredAtoms: 15, MemoryArtifacts: 4,
			},
			Revision: 7, CreatedAt: created, UpdatedAt: created,
		}},
		NextCursor: "opaque", HasMore: true,
	}}
	service := newProjectTestService(t, stub)

	response, err := service.ListProjects(context.Background(),
		&codefluxv1.ListProjectsRequest{
			Page: &codefluxv1.PageRequest{Cursor: "from-caller", Limit: 25},
		})
	if err != nil {
		t.Fatal(err)
	}
	if stub.sawCursor != "from-caller" || stub.sawLimit != 25 {
		t.Fatalf("the page request did not reach the application: cursor %q limit %d",
			stub.sawCursor, stub.sawLimit)
	}
	if len(response.GetProjects()) != 1 {
		t.Fatalf("listed %d projects, want 1", len(response.GetProjects()))
	}
	row := response.GetProjects()[0]
	if row.GetProjectId().GetValue() != projectID.String() {
		t.Errorf("project_id = %q, want %q", row.GetProjectId().GetValue(), projectID)
	}
	if row.GetName().GetValue() != "Engine" {
		t.Errorf("name = %q, want Engine", row.GetName().GetValue())
	}
	if row.GetDescription().GetValue() != description {
		t.Errorf("description = %q, want %q", row.GetDescription().GetValue(), description)
	}
	if row.GetMetadataJson() != `{"kind":"ladder"}` {
		t.Errorf("metadata_json = %q", row.GetMetadataJson())
	}
	counts := row.GetCounts()
	if counts.GetRepositories() != 1 || counts.GetThreads() != 3 ||
		counts.GetTasks() != 250 || counts.GetArtifacts() != 512 ||
		counts.GetRegisteredAtoms() != 15 || counts.GetMemoryArtifacts() != 4 {
		t.Errorf("counts = %+v, want them carried intact", counts)
	}
	if row.GetRevision() != 7 {
		t.Errorf("revision = %d, want 7", row.GetRevision())
	}
	if !row.GetCreatedAt().AsTime().Equal(created) {
		t.Errorf("created_at = %v, want %v", row.GetCreatedAt().AsTime(), created)
	}
	if response.GetPage().GetNextCursor() != "opaque" || !response.GetPage().GetHasMore() {
		t.Errorf("page = %+v, want the application's own cursor and flag", response.GetPage())
	}
}

// TestFE005AnAbsentDescriptionStaysAbsentOnTheWire is the distinction migration
// 000042 exists to keep, carried across the boundary rather than flattened.
//
// A non-optional string field would make "nobody has ever described this" and
// "somebody saved an empty description" both arrive as "", which is the exact
// information loss the nullable column was chosen to avoid.
func TestFE005AnAbsentDescriptionStaysAbsentOnTheWire(t *testing.T) {
	projectID := newProjectTestID(t)
	stub := &projectApplicationStub{
		record: ProjectSummaryRecord{ProjectID: projectID, Name: "undescribed"},
	}
	service := newProjectTestService(t, stub)

	response, err := service.GetProject(context.Background(),
		&codefluxv1.GetProjectRequest{
			ProjectId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
				Value: projectID.String(),
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetProject().Description != nil {
		t.Fatalf("an absent description arrived as %q, want the field unset",
			response.GetProject().GetDescription().GetValue())
	}

	empty := ""
	stub.record.Description = &empty
	response, err = service.GetProject(context.Background(),
		&codefluxv1.GetProjectRequest{
			ProjectId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
				Value: projectID.String(),
			},
		})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetProject().Description == nil {
		t.Fatal("an empty-but-set description arrived as absent")
	}
	if response.GetProject().GetDescription().GetValue() != "" {
		t.Fatalf("description = %q, want the empty string",
			response.GetProject().GetDescription().GetValue())
	}
}

// TestFE005AnAbsentRequestDescriptionMeansClearNotEmpty is the same
// distinction in the other direction, and it is the one a handler is most
// likely to lose: GetDescription() reads "" for an unset optional, so reading
// it unconditionally would turn every clear into a save-empty.
func TestFE005AnAbsentRequestDescriptionMeansClearNotEmpty(t *testing.T) {
	projectID := newProjectTestID(t)
	stub := &projectApplicationStub{
		record: ProjectSummaryRecord{ProjectID: projectID, Name: "described"},
	}
	service := newProjectTestService(t, stub)
	identity := &codefluxv1.StableIdentity{
		Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
		Value: projectID.String(),
	}
	revision := uint64(4)

	if _, err := service.SetProjectDescription(context.Background(),
		&codefluxv1.SetProjectDescriptionRequest{
			Control: &codefluxv1.MutationControl{
				IdempotencyKey: "clear-1", ExpectedRevision: &revision,
			},
			ProjectId: identity,
		}); err != nil {
		t.Fatal(err)
	}
	if stub.sawCommand.Description != nil {
		t.Fatalf("an omitted description reached the application as %q, want nil "+
			"(clear)", *stub.sawCommand.Description)
	}
	if stub.sawCommand.ExpectedRevision != 4 || stub.sawCommand.IdempotencyKey != "clear-1" {
		t.Errorf("mutation control did not reach the application: %+v", stub.sawCommand)
	}

	empty := ""
	if _, err := service.SetProjectDescription(context.Background(),
		&codefluxv1.SetProjectDescriptionRequest{
			Control: &codefluxv1.MutationControl{
				IdempotencyKey: "set-empty-1", ExpectedRevision: &revision,
			},
			ProjectId: identity, Description: &empty,
		}); err != nil {
		t.Fatal(err)
	}
	if stub.sawCommand.Description == nil || *stub.sawCommand.Description != "" {
		t.Fatalf("an explicit empty description reached the application as %v, "+
			"want a pointer to the empty string", stub.sawCommand.Description)
	}
}

// TestFE005AMutationWithoutAnExpectedRevisionIsRefused: without it, two tabs
// open on one project overwrite each other silently.
func TestFE005AMutationWithoutAnExpectedRevisionIsRefused(t *testing.T) {
	service := newProjectTestService(t, &projectApplicationStub{})
	identity := &codefluxv1.StableIdentity{
		Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
		Value: newProjectTestID(t).String(),
	}
	if _, err := service.SetProjectDescription(context.Background(),
		&codefluxv1.SetProjectDescriptionRequest{
			Control:   &codefluxv1.MutationControl{IdempotencyKey: "no-revision"},
			ProjectId: identity,
		}); err == nil {
		t.Fatal("a mutation with no expected revision was accepted")
	}

	revision := uint64(1)
	if _, err := service.SetProjectDescription(context.Background(),
		&codefluxv1.SetProjectDescriptionRequest{
			Control:   &codefluxv1.MutationControl{ExpectedRevision: &revision},
			ProjectId: identity,
		}); err == nil {
		t.Fatal("a mutation with no idempotency key was accepted")
	}
}

// TestFE004ApplicationFailuresMapToSafeStatuses keeps an internal error from
// reaching a caller as detail, and keeps a missing project from arriving as an
// internal failure a client would retry forever.
func TestFE004ApplicationFailuresMapToSafeStatuses(t *testing.T) {
	identity := &codefluxv1.StableIdentity{
		Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
		Value: newProjectTestID(t).String(),
	}
	for _, testCase := range []struct {
		name string
		err  error
		want codes.Code
	}{
		{"not found", ErrProjectNotFound, codes.NotFound},
		{"stale revision", ErrProjectRevisionConflict, codes.Aborted},
		{"invalid cursor", ErrProjectInvalidCursor, codes.InvalidArgument},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			service := newProjectTestService(t, &projectApplicationStub{
				getErr: testCase.err, listErr: testCase.err,
			})
			_, err := service.GetProject(context.Background(),
				&codefluxv1.GetProjectRequest{ProjectId: identity})
			if status.Code(err) != testCase.want {
				t.Fatalf("GetProject error code = %v, want %v", status.Code(err), testCase.want)
			}
		})
	}
}

// TestFE004AMalformedProjectIdentityIsRefusedBeforeAnyRead keeps a parse
// failure from reaching the store as a query.
func TestFE004AMalformedProjectIdentityIsRefusedBeforeAnyRead(t *testing.T) {
	stub := &projectApplicationStub{}
	service := newProjectTestService(t, stub)
	if _, err := service.GetProject(context.Background(),
		&codefluxv1.GetProjectRequest{
			ProjectId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
				Value: "not-a-project-identity",
			},
		}); err == nil {
		t.Fatal("a malformed project identity was accepted")
	}
	if !stub.sawProject.IsZero() {
		t.Fatal("the malformed identity reached the application")
	}
}
