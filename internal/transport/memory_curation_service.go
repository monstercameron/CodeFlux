package transport

// The curation half of MemoryService (MEM-035, §4.12).
//
// The read half is deliberately read-only, and these five are deliberately
// separate rather than folded into it: a caller granted the ability to READ a
// project's memory has not thereby been granted the ability to delete it.
//
// Every curation carries an approval identity naming a PERSON. That is the
// whole point of the surface -- extraction concluded something and a person is
// overruling it -- and a model overruling extraction is just extraction with
// extra steps.

import (
	"context"
	"errors"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
)

// MemoryCurationCommand is one authorised mutation, as the coordinator receives
// it.
type MemoryCurationCommand struct {
	ProjectID      domain.ProjectID
	ArtifactID     domain.MemoryArtifactID
	ApprovalID     string
	ReasonRedacted string
	IdempotencyKey string
}

// MemoryDeletionPreviewView is what a person approves before a delete runs.
type MemoryDeletionPreviewView struct {
	CascadingDeletions     []domain.MemoryArtifactID
	ContextuallyInfluenced []domain.MemoryArtifactID
	CascadeSetSHA256       string
}

// MemoryCurationResult is what a mutation produced.
type MemoryCurationResult struct {
	RevisionID *domain.MemoryArtifactRevisionID
	Deleted    []domain.MemoryArtifactID
}

// MemoryCurationApplication is the coordinator-side write surface.
//
// Separate from MemoryQueryApplication so a deployment can wire the read half
// without the write half, which is the shape a read-only console wants.
type MemoryCurationApplication interface {
	QuarantineMemoryArtifact(context.Context, MemoryCurationCommand) (MemoryCurationResult, error)
	RetireMemoryArtifact(context.Context, MemoryCurationCommand) (MemoryCurationResult, error)
	CorrectMemoryArtifact(context.Context, MemoryCurationCommand, []MemoryArtifactField) (MemoryCurationResult, error)
	PreviewMemoryArtifactDeletion(context.Context, domain.ProjectID, domain.MemoryArtifactID) (MemoryDeletionPreviewView, error)
	DeleteMemoryArtifact(context.Context, MemoryCurationCommand, string) (MemoryCurationResult, error)
}

// WithCuration attaches the write surface to an existing MemoryService.
//
// Nil-able on purpose: a service with no curation application refuses every
// mutation rather than panicking, so a read-only deployment is a supported
// configuration rather than a crash waiting for a click.
func (service *MemoryService) WithCuration(application MemoryCurationApplication) *MemoryService {
	service.curation = application
	return service
}

func (service *MemoryService) curationCommand(
	authority *codefluxv1.MemoryCurationAuthority,
) (MemoryCurationCommand, error) {
	if authority == nil {
		return MemoryCurationCommand{}, &RequestValidationError{Field: "authority", Reason: "is required"}
	}
	projectID, err := ProjectIDFromProto(authority.GetProjectId())
	if err != nil {
		return MemoryCurationCommand{}, err
	}
	artifactID, err := MemoryArtifactIDFromProto(authority.GetArtifactId())
	if err != nil {
		return MemoryCurationCommand{}, err
	}
	command := MemoryCurationCommand{
		ProjectID: projectID, ArtifactID: artifactID,
		ApprovalID:     authority.GetApprovalId(),
		ReasonRedacted: authority.GetReason().GetValue(),
		IdempotencyKey: authority.GetIdempotencyKey(),
	}
	switch {
	case command.ApprovalID == "":
		return MemoryCurationCommand{}, &RequestValidationError{
			Field: "authority.approval_id", Reason: "a curation must name the person who approved it"}
	case command.ReasonRedacted == "":
		return MemoryCurationCommand{}, &RequestValidationError{
			Field: "authority.reason", Reason: "a curation must record why it was applied"}
	case command.IdempotencyKey == "":
		return MemoryCurationCommand{}, &RequestValidationError{
			Field: "authority.idempotency_key", Reason: "is required"}
	}
	return command, nil
}

func (service *MemoryService) requireCuration() error {
	if service.curation == nil {
		return errors.New("this deployment exposes memory read-only")
	}
	return nil
}

// QuarantineMemoryArtifact removes a memory's authority pending resolution.
func (service *MemoryService) QuarantineMemoryArtifact(
	ctx context.Context,
	request *codefluxv1.QuarantineMemoryArtifactRequest,
) (*codefluxv1.QuarantineMemoryArtifactResponse, error) {
	if err := service.requireCuration(); err != nil {
		return nil, err
	}
	command, err := service.curationCommand(request.GetAuthority())
	if err != nil {
		return nil, err
	}
	result, err := service.curation.QuarantineMemoryArtifact(ctx, command)
	if err != nil {
		return nil, mapMemoryQueryError(err)
	}
	revision, revisionErr := curationRevision(result)
	if revisionErr != nil {
		return nil, revisionErr
	}
	return &codefluxv1.QuarantineMemoryArtifactResponse{RevisionId: revision}, nil
}

// RetireMemoryArtifact ends a memory. Terminal.
func (service *MemoryService) RetireMemoryArtifact(
	ctx context.Context,
	request *codefluxv1.RetireMemoryArtifactRequest,
) (*codefluxv1.RetireMemoryArtifactResponse, error) {
	if err := service.requireCuration(); err != nil {
		return nil, err
	}
	command, err := service.curationCommand(request.GetAuthority())
	if err != nil {
		return nil, err
	}
	result, err := service.curation.RetireMemoryArtifact(ctx, command)
	if err != nil {
		return nil, mapMemoryQueryError(err)
	}
	revision, revisionErr := curationRevision(result)
	if revisionErr != nil {
		return nil, revisionErr
	}
	return &codefluxv1.RetireMemoryArtifactResponse{RevisionId: revision}, nil
}

// CorrectMemoryArtifact applies a person's correction.
//
// The client sends edited FIELDS, never a content payload. A client that could
// send content could change an artifact's kind, which a correction may never
// do -- so the coordinator rebuilds the typed content from the fields and the
// artifact's existing kind.
func (service *MemoryService) CorrectMemoryArtifact(
	ctx context.Context,
	request *codefluxv1.CorrectMemoryArtifactRequest,
) (*codefluxv1.CorrectMemoryArtifactResponse, error) {
	if err := service.requireCuration(); err != nil {
		return nil, err
	}
	command, err := service.curationCommand(request.GetAuthority())
	if err != nil {
		return nil, err
	}
	fields := make([]MemoryArtifactField, 0, len(request.GetCorrectedFields()))
	for _, field := range request.GetCorrectedFields() {
		fields = append(fields, MemoryArtifactField{
			Label: field.GetLabel(), Value: field.GetValue().GetValue(),
		})
	}
	if len(fields) == 0 {
		return nil, &RequestValidationError{
			Field: "corrected_fields", Reason: "a correction must say what it corrects"}
	}
	result, err := service.curation.CorrectMemoryArtifact(ctx, command, fields)
	if err != nil {
		return nil, mapMemoryQueryError(err)
	}
	revision, revisionErr := curationRevision(result)
	if revisionErr != nil {
		return nil, revisionErr
	}
	return &codefluxv1.CorrectMemoryArtifactResponse{RevisionId: revision}, nil
}

// PreviewMemoryArtifactDeletion shows what a delete would remove.
func (service *MemoryService) PreviewMemoryArtifactDeletion(
	ctx context.Context,
	request *codefluxv1.PreviewMemoryArtifactDeletionRequest,
) (*codefluxv1.PreviewMemoryArtifactDeletionResponse, error) {
	if err := service.requireCuration(); err != nil {
		return nil, err
	}
	projectID, err := ProjectIDFromProto(request.GetProjectId())
	if err != nil {
		return nil, err
	}
	artifactID, err := MemoryArtifactIDFromProto(request.GetArtifactId())
	if err != nil {
		return nil, err
	}
	preview, err := service.curation.PreviewMemoryArtifactDeletion(ctx, projectID, artifactID)
	if err != nil {
		return nil, mapMemoryQueryError(err)
	}
	cascading, err := memoryArtifactIdentitiesToProto(preview.CascadingDeletions)
	if err != nil {
		return nil, err
	}
	influenced, err := memoryArtifactIdentitiesToProto(preview.ContextuallyInfluenced)
	if err != nil {
		return nil, err
	}
	return &codefluxv1.PreviewMemoryArtifactDeletionResponse{
		CascadingDeletions: cascading, ContextuallyInfluenced: influenced,
		CascadeSetSha256: preview.CascadeSetSHA256,
	}, nil
}

// DeleteMemoryArtifact removes a memory, against a preview that still holds.
func (service *MemoryService) DeleteMemoryArtifact(
	ctx context.Context,
	request *codefluxv1.DeleteMemoryArtifactRequest,
) (*codefluxv1.DeleteMemoryArtifactResponse, error) {
	if err := service.requireCuration(); err != nil {
		return nil, err
	}
	command, err := service.curationCommand(request.GetAuthority())
	if err != nil {
		return nil, err
	}
	if request.GetApprovedCascadeSetSha256() == "" {
		return nil, &RequestValidationError{
			Field:  "approved_cascade_set_sha256",
			Reason: "a deletion must echo the cascade set the approver saw",
		}
	}
	result, err := service.curation.DeleteMemoryArtifact(ctx, command, request.GetApprovedCascadeSetSha256())
	if err != nil {
		return nil, mapMemoryQueryError(err)
	}
	deleted, deletedErr := memoryArtifactIdentitiesToProto(result.Deleted)
	if deletedErr != nil {
		return nil, deletedErr
	}
	return &codefluxv1.DeleteMemoryArtifactResponse{Deleted: deleted}, nil
}

// One response type per RPC, which buf requires and which is right: a shared
// type leaves every one of these RPCs unable to grow a field the others should
// not have, and a caller cannot tell from the type which operation produced it.
// The revision-bearing curations share this helper for the one field they do
// have in common.
func curationRevision(result MemoryCurationResult) (*codefluxv1.StableIdentity, error) {
	if result.RevisionID == nil {
		return nil, nil
	}
	return MemoryArtifactRevisionIDToProto(*result.RevisionID)
}
