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

// ErrTaskArtifactInvalidCursor rejects a page cursor this application did not
// issue, mirroring ErrThreadInvalidCursor rather than inventing a second
// vocabulary for the same failure.
var ErrTaskArtifactInvalidCursor = errors.New("task artifact page cursor is invalid")

// ErrTaskArtifactNotFound is the single answer for an artifact this task does
// not have.
//
// There is deliberately no separate "belongs to another task" error. The
// application returns this both for an identity that exists nowhere and for
// one that exists under a different task, so a caller cannot use the
// difference between two error codes to discover that another task's artifact
// exists. A second sentinel would be a covert channel wearing a helpful name.
var ErrTaskArtifactNotFound = errors.New("task artifact not found")

// TaskArtifactSummaryRecord is one produced artifact described without its
// content.
//
// The transport package may not import storage, so this is transport's own
// word for the same row and the composition root converts between them -- the
// same arrangement workspaceApplication already uses for repositories.
type TaskArtifactSummaryRecord struct {
	ArtifactID   domain.ArtifactID
	Type         string
	MediaType    string
	StorageClass string
	SizeBytes    int64
	ContentHash  string
	// Path is repository-relative and is empty for an artifact that is not a
	// file and for every row recorded before migration 000038 began storing
	// it. Empty is a real state and is rendered as one; it is not a path.
	Path      string
	CreatedAt time.Time
}

// TaskArtifactPage is one bounded page of produced artifacts.
type TaskArtifactPage struct {
	Artifacts  []TaskArtifactSummaryRecord
	NextCursor string
	HasMore    bool
}

// TaskArtifactContent is one artifact read whole.
type TaskArtifactContent struct {
	Summary TaskArtifactSummaryRecord
	// Content is the already-sanitized copy the store holds. Transport never
	// reads a worktree to answer this: the artifact is the durable record, and
	// the file it came from may no longer exist.
	Content []byte
}

// ListTaskArtifactsQuery is a bounded, task-scoped listing request.
type ListTaskArtifactsQuery struct {
	TaskID domain.TaskID
	Cursor string
	Limit  uint32
}

// TaskArtifactApplication reads what a task's runs produced.
//
// Both reads are task-scoped by construction rather than by convention. A
// single artifact is addressed by task and artifact together so that an
// identity belonging to another task cannot be read by guessing it, and the
// application is required to refuse that case identically to a missing
// artifact -- distinguishing them would confirm the other task's artifact
// exists to a caller with no right to know.
type TaskArtifactApplication interface {
	ListTaskArtifacts(context.Context, ListTaskArtifactsQuery) (TaskArtifactPage, error)
	GetTaskArtifact(context.Context, domain.TaskID, domain.ArtifactID) (TaskArtifactContent, error)
}

// ListTaskArtifacts returns the metadata for what one task's runs wrote.
//
// Content is deliberately absent from every row. A task that produced a
// hundred files would otherwise return a hundred file bodies to render a list
// of names, and the bound that makes the page safe would be doing nothing for
// the response size that actually matters.
func (service *ReviewService) ListTaskArtifacts(
	ctx context.Context,
	request *codefluxv1.ListTaskArtifactsRequest,
) (*codefluxv1.ListTaskArtifactsResponse, error) {
	if request == nil {
		return nil, &RequestValidationError{Field: "request", Reason: "is required"}
	}
	if service.artifacts == nil {
		return nil, status.Error(codes.Unimplemented,
			"produced artifacts cannot be read by this coordinator")
	}
	taskID, err := TaskIDFromProto(request.GetTaskId())
	if err != nil {
		return nil, requestIdentityError("task_id", err)
	}
	page, err := service.artifacts.ListTaskArtifacts(ctx, ListTaskArtifactsQuery{
		TaskID: taskID,
		Cursor: request.GetPage().GetCursor(),
		Limit:  request.GetPage().GetLimit(),
	})
	if err != nil {
		return nil, mapTaskArtifactError(err)
	}
	summaries := make([]*codefluxv1.TaskArtifactSummary, 0, len(page.Artifacts))
	for _, record := range page.Artifacts {
		summaries = append(summaries, taskArtifactSummaryToProto(record))
	}
	return &codefluxv1.ListTaskArtifactsResponse{
		Artifacts: summaries,
		Page: &codefluxv1.PageInfo{
			NextCursor: page.NextCursor,
			HasMore:    page.HasMore,
		},
	}, nil
}

// GetTaskArtifact reads one artifact's sanitized content.
func (service *ReviewService) GetTaskArtifact(
	ctx context.Context,
	request *codefluxv1.GetTaskArtifactRequest,
) (*codefluxv1.GetTaskArtifactResponse, error) {
	if request == nil {
		return nil, &RequestValidationError{Field: "request", Reason: "is required"}
	}
	if service.artifacts == nil {
		return nil, status.Error(codes.Unimplemented,
			"produced artifacts cannot be read by this coordinator")
	}
	taskID, err := TaskIDFromProto(request.GetTaskId())
	if err != nil {
		return nil, requestIdentityError("task_id", err)
	}
	artifactID, err := domain.ParseArtifactID(request.GetArtifactId().GetValue())
	if err != nil {
		return nil, requestIdentityError("artifact_id", err)
	}
	read, err := service.artifacts.GetTaskArtifact(ctx, taskID, artifactID)
	if err != nil {
		return nil, mapTaskArtifactError(err)
	}
	return &codefluxv1.GetTaskArtifactResponse{
		Summary: taskArtifactSummaryToProto(read.Summary),
		Content: &codefluxv1.RedactedText{Value: string(read.Content)},
	}, nil
}

// taskArtifactSummaryToProto renders one row.
//
// The path is carried as a SafePath with Exists and Directory left false,
// because this row describes a durable record rather than the working tree:
// claiming a file exists would be asserting something this read never checked
// and which the artifact does not depend on.
func taskArtifactSummaryToProto(
	record TaskArtifactSummaryRecord,
) *codefluxv1.TaskArtifactSummary {
	summary := &codefluxv1.TaskArtifactSummary{
		ArtifactId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
			Value: record.ArtifactID.String(),
		},
		ArtifactType: record.Type,
		MediaType:    record.MediaType,
		StorageClass: record.StorageClass,
		SizeBytes:    record.SizeBytes,
		ContentHash:  record.ContentHash,
		RepositoryRelativePath: &codefluxv1.SafePath{
			WorkspaceRelativeSlashPath: record.Path,
		},
	}
	if !record.CreatedAt.IsZero() {
		summary.CreatedAt = timestamppb.New(record.CreatedAt.UTC())
	}
	return summary
}

// mapTaskArtifactError converts an application failure to a safe status.
//
// A refused cross-task read arrives here as the same not-found the store
// returns for an artifact that does not exist, and it is mapped identically on
// purpose: the two must stay indistinguishable at the boundary or the
// refusal's whole point is lost.
func mapTaskArtifactError(err error) error {
	switch {
	case errors.Is(err, ErrTaskArtifactInvalidCursor):
		return status.Error(codes.InvalidArgument, "the page cursor is invalid")
	case errors.Is(err, ErrTaskArtifactNotFound):
		return status.Error(codes.NotFound, "the artifact could not be found for this task")
	}
	var validation *RequestValidationError
	if errors.As(err, &validation) {
		return validation
	}
	return status.Error(codes.Internal, "the produced artifacts could not be read")
}
