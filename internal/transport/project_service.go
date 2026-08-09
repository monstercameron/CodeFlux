package transport

import (
	"context"
	"errors"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// ErrProjectNotFound reports a project that is not there, so this service does
// not have to recognize the storage package's errors.
var ErrProjectNotFound = errors.New("project not found")

// ErrProjectInvalidCursor rejects a page cursor this application did not issue,
// mirroring ErrThreadInvalidCursor and ErrTaskArtifactInvalidCursor rather than
// inventing a third vocabulary for the same failure.
var ErrProjectInvalidCursor = errors.New("project page cursor is invalid")

// ErrProjectRevisionConflict reports that the project moved under a caller
// holding a stale expected revision.
var ErrProjectRevisionConflict = errors.New("project revision conflict")

// ProjectCountsRecord is what one project holds.
//
// A zero is a real answer and is carried as one: a project with no threads is
// a normal state, and dropping it from the response would make "none" and "not
// counted" indistinguishable.
type ProjectCountsRecord struct {
	Repositories    int64
	Threads         int64
	Tasks           int64
	Artifacts       int64
	RegisteredAtoms int64
	MemoryArtifacts int64
}

// ProjectSummaryRecord is one listing row.
//
// It is this adapter's own type rather than the storage package's, because
// transport may not import storage; the coordinator composition root converts,
// the same way it already does for repositories and task artifacts.
type ProjectSummaryRecord struct {
	ProjectID domain.ProjectID
	Name      string
	// Description is nil when nobody has ever set one and non-nil (possibly
	// pointing at an empty string) when somebody has. The pointer is what keeps
	// "never described" and "described as nothing" apart, which is the whole
	// reason migration 000042 made the column nullable.
	Description  *string
	MetadataJSON string
	Counts       ProjectCountsRecord
	Revision     uint64
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ProjectPage is one bounded page of projects.
type ProjectPage struct {
	Projects   []ProjectSummaryRecord
	NextCursor string
	HasMore    bool
}

// ListProjectsQuery is a bounded listing request.
type ListProjectsQuery struct {
	Cursor string
	Limit  uint32
}

// SetProjectDescriptionCommand carries the one mutation this service has.
type SetProjectDescriptionCommand struct {
	ProjectID        domain.ProjectID
	IdempotencyKey   string
	ExpectedRevision uint64
	// Description nil clears; non-nil sets, including to an empty string.
	Description *string
}

// ProjectApplication is the narrow surface the project service needs.
type ProjectApplication interface {
	ListProjects(context.Context, ListProjectsQuery) (ProjectPage, error)
	GetProject(context.Context, domain.ProjectID) (ProjectSummaryRecord, error)
	SetProjectDescription(context.Context, SetProjectDescriptionCommand) (ProjectSummaryRecord, error)
}

// ProjectService makes the top of the hierarchy addressable (FE-004, FE-005).
//
// `projects` existed in the schema and nowhere in the product: no service
// listed them, no route named one, and every repository-scoped surface reached
// a project only by joining through a repository, so the browser could show
// only whichever one sorted first.
//
// Creating a project is deliberately absent. FE-011 decided that a repository
// enters this database through `codeflux-dev approve-repository` at a shell
// followed by WorkspaceService.OpenWorkspace consuming that grant; an RPC here
// that minted projects would route around the approval entirely.
type ProjectService struct {
	codefluxv1.UnimplementedProjectServiceServer
	application ProjectApplication
}

// NewProjectService builds the service.
func NewProjectService(application ProjectApplication) (*ProjectService, error) {
	if application == nil {
		return nil, errors.New("project application is required")
	}
	return &ProjectService{application: application}, nil
}

// ListProjects returns one bounded page of projects with their counts.
func (service *ProjectService) ListProjects(
	ctx context.Context,
	request *codefluxv1.ListProjectsRequest,
) (*codefluxv1.ListProjectsResponse, error) {
	if request == nil {
		return nil, &RequestValidationError{Field: "request", Reason: "is required"}
	}
	page, err := service.application.ListProjects(ctx, ListProjectsQuery{
		Cursor: request.GetPage().GetCursor(),
		Limit:  request.GetPage().GetLimit(),
	})
	if err != nil {
		return nil, mapProjectError(err)
	}
	summaries := make([]*codefluxv1.ProjectSummary, 0, len(page.Projects))
	for _, record := range page.Projects {
		summary, convertErr := projectSummaryToProto(record)
		if convertErr != nil {
			return nil, convertErr
		}
		summaries = append(summaries, summary)
	}
	return &codefluxv1.ListProjectsResponse{
		Projects: summaries,
		Page: &codefluxv1.PageInfo{
			NextCursor: page.NextCursor,
			HasMore:    page.HasMore,
		},
	}, nil
}

// GetProject reads one project by identity.
func (service *ProjectService) GetProject(
	ctx context.Context,
	request *codefluxv1.GetProjectRequest,
) (*codefluxv1.GetProjectResponse, error) {
	if request == nil {
		return nil, &RequestValidationError{Field: "request", Reason: "is required"}
	}
	projectID, err := ProjectIDFromProto(request.GetProjectId())
	if err != nil {
		return nil, requestIdentityError("project_id", err)
	}
	record, err := service.application.GetProject(ctx, projectID)
	if err != nil {
		return nil, mapProjectError(err)
	}
	summary, err := projectSummaryToProto(record)
	if err != nil {
		return nil, err
	}
	return &codefluxv1.GetProjectResponse{Project: summary}, nil
}

// SetProjectDescription writes the one field that makes a listing row worth
// reading when every project is named after a directory (FE-005).
func (service *ProjectService) SetProjectDescription(
	ctx context.Context,
	request *codefluxv1.SetProjectDescriptionRequest,
) (*codefluxv1.SetProjectDescriptionResponse, error) {
	if request == nil {
		return nil, &RequestValidationError{Field: "request", Reason: "is required"}
	}
	control := request.GetControl()
	if control == nil || control.ExpectedRevision == nil {
		return nil, &RequestValidationError{
			Field: "control.expected_revision", Reason: "is required",
		}
	}
	if control.GetIdempotencyKey() == "" {
		return nil, &RequestValidationError{
			Field: "control.idempotency_key", Reason: "is required",
		}
	}
	projectID, err := ProjectIDFromProto(request.GetProjectId())
	if err != nil {
		return nil, requestIdentityError("project_id", err)
	}
	command := SetProjectDescriptionCommand{
		ProjectID:        projectID,
		IdempotencyKey:   control.GetIdempotencyKey(),
		ExpectedRevision: control.GetExpectedRevision(),
	}
	// An absent field clears the description; a present one sets it, including
	// to an empty string. Reading GetDescription() unconditionally would
	// collapse the two, since an unset optional and an empty string both read
	// as "".
	if request.Description != nil {
		value := request.GetDescription()
		command.Description = &value
	}
	record, err := service.application.SetProjectDescription(ctx, command)
	if err != nil {
		return nil, mapProjectError(err)
	}
	summary, err := projectSummaryToProto(record)
	if err != nil {
		return nil, err
	}
	return &codefluxv1.SetProjectDescriptionResponse{Project: summary}, nil
}

// projectSummaryToProto renders one row.
func projectSummaryToProto(
	record ProjectSummaryRecord,
) (*codefluxv1.ProjectSummary, error) {
	projectID, err := ProjectIDToProto(record.ProjectID)
	if err != nil {
		return nil, status.Error(codes.Internal, "a stored project identity is invalid")
	}
	summary := &codefluxv1.ProjectSummary{
		ProjectId:    projectID,
		Name:         &codefluxv1.RedactedText{Value: record.Name},
		MetadataJson: record.MetadataJSON,
		Counts: &codefluxv1.ProjectCounts{
			Repositories:    record.Counts.Repositories,
			Threads:         record.Counts.Threads,
			Tasks:           record.Counts.Tasks,
			Artifacts:       record.Counts.Artifacts,
			RegisteredAtoms: record.Counts.RegisteredAtoms,
			MemoryArtifacts: record.Counts.MemoryArtifacts,
		},
		Revision: record.Revision,
	}
	if record.Description != nil {
		summary.Description = &codefluxv1.RedactedText{Value: *record.Description}
	}
	if !record.CreatedAt.IsZero() {
		summary.CreatedAt = timestamppb.New(record.CreatedAt.UTC())
	}
	if !record.UpdatedAt.IsZero() {
		summary.UpdatedAt = timestamppb.New(record.UpdatedAt.UTC())
	}
	return summary, nil
}

// mapProjectError converts an application failure to a safe status.
func mapProjectError(err error) error {
	switch {
	case errors.Is(err, ErrProjectInvalidCursor):
		return status.Error(codes.InvalidArgument, "the page cursor is invalid")
	case errors.Is(err, ErrProjectNotFound):
		return status.Error(codes.NotFound, "the project could not be found")
	case errors.Is(err, ErrProjectRevisionConflict):
		return status.Error(codes.Aborted,
			"the project changed since it was read; re-read it and retry")
	}
	var validation *RequestValidationError
	if errors.As(err, &validation) {
		return validation
	}
	return status.Error(codes.Internal, "the projects could not be read")
}
