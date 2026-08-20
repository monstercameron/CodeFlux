package coordinator

// The coordinator half of the curation surface (MEM-035, §4.12).
//
// The transport layer takes edited FIELDS from a client and this rebuilds the
// typed content from them, against the artifact's EXISTING kind. That is the
// load-bearing part of the design: a client that could send a content payload
// could change an artifact's kind, and a correction may never do that -- a
// reviewed command edited into a repository fact is a different claim wearing
// the same identity.

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// MemoryCurationWriter is the storage surface curation depends on.
type MemoryCurationWriter interface {
	CurateMemoryArtifactQuarantine(context.Context, storage.MemoryCurationRequest) error
	CurateMemoryArtifactRetirement(context.Context, storage.MemoryCurationRequest) error
	CurateMemoryArtifactCorrection(
		context.Context, storage.MemoryCurationRequest,
		domain.MemoryArtifactRevisionID, domain.MemoryArtifactContent,
	) (storage.MemoryArtifactRevisionRecord, error)
	PreviewMemoryArtifactCuration(
		context.Context, domain.MemoryArtifactID,
	) (domain.MemoryArtifactDeletionPreview, string, error)
	CurateMemoryArtifactDeletion(
		context.Context, storage.MemoryCurationRequest, string,
	) (storage.MemoryArtifactDeletionOutcome, error)
	GetLatestMemoryArtifactRevision(
		context.Context, domain.MemoryArtifactID,
	) (storage.MemoryArtifactRevisionRecord, error)
	GetMemoryArtifactProject(
		context.Context, domain.MemoryArtifactID,
	) (domain.ProjectID, bool, error)
}

// MemoryCurationService answers the inspector's write surface.
type MemoryCurationService struct {
	repositories MemoryCurationWriter
}

// NewMemoryCurationService binds curation to storage.
func NewMemoryCurationService(repositories MemoryCurationWriter) (*MemoryCurationService, error) {
	if repositories == nil {
		return nil, errors.New("memory curation repositories are required")
	}
	return &MemoryCurationService{repositories: repositories}, nil
}

// QuarantineMemoryArtifact removes a memory's authority.
func (service *MemoryCurationService) QuarantineMemoryArtifact(
	ctx context.Context,
	command transport.MemoryCurationCommand,
) (transport.MemoryCurationResult, error) {
	request, err := service.authorise(ctx, command)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	if err := service.repositories.CurateMemoryArtifactQuarantine(ctx, request); err != nil {
		return transport.MemoryCurationResult{}, err
	}
	return service.currentRevisionResult(ctx, command.ArtifactID)
}

// RetireMemoryArtifact ends a memory.
func (service *MemoryCurationService) RetireMemoryArtifact(
	ctx context.Context,
	command transport.MemoryCurationCommand,
) (transport.MemoryCurationResult, error) {
	request, err := service.authorise(ctx, command)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	if err := service.repositories.CurateMemoryArtifactRetirement(ctx, request); err != nil {
		return transport.MemoryCurationResult{}, err
	}
	return service.currentRevisionResult(ctx, command.ArtifactID)
}

// CorrectMemoryArtifact rebuilds the typed content from edited fields.
func (service *MemoryCurationService) CorrectMemoryArtifact(
	ctx context.Context,
	command transport.MemoryCurationCommand,
	fields []transport.MemoryArtifactField,
) (transport.MemoryCurationResult, error) {
	request, err := service.authorise(ctx, command)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	prior, err := service.repositories.GetLatestMemoryArtifactRevision(ctx, command.ArtifactID)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	corrected, err := applyMemoryFieldCorrections(prior.Content, fields)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	newRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	record, err := service.repositories.CurateMemoryArtifactCorrection(
		ctx, request, newRevisionID, corrected)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	revision := record.RevisionID
	return transport.MemoryCurationResult{RevisionID: &revision}, nil
}

// PreviewMemoryArtifactDeletion shows what a delete would remove.
func (service *MemoryCurationService) PreviewMemoryArtifactDeletion(
	ctx context.Context,
	projectID domain.ProjectID,
	artifactID domain.MemoryArtifactID,
) (transport.MemoryDeletionPreviewView, error) {
	if err := service.checkProject(ctx, projectID, artifactID); err != nil {
		return transport.MemoryDeletionPreviewView{}, err
	}
	preview, digest, err := service.repositories.PreviewMemoryArtifactCuration(ctx, artifactID)
	if err != nil {
		return transport.MemoryDeletionPreviewView{}, err
	}
	return transport.MemoryDeletionPreviewView{
		CascadingDeletions:     preview.DirectDependents,
		ContextuallyInfluenced: preview.ContextuallyInfluenced,
		CascadeSetSHA256:       digest,
	}, nil
}

// DeleteMemoryArtifact removes a memory against an approved preview.
func (service *MemoryCurationService) DeleteMemoryArtifact(
	ctx context.Context,
	command transport.MemoryCurationCommand,
	approvedCascadeDigest string,
) (transport.MemoryCurationResult, error) {
	request, err := service.authorise(ctx, command)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	outcome, err := service.repositories.CurateMemoryArtifactDeletion(
		ctx, request, approvedCascadeDigest)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	return transport.MemoryCurationResult{Deleted: outcome.DeletedArtifacts}, nil
}

// authorise checks the project boundary and shapes the storage request.
//
// The boundary is checked HERE rather than trusted from the request, because
// the artifact id and the project id arrive from the same client: a caller that
// could name any project alongside any artifact could curate another project's
// memory by naming its own.
func (service *MemoryCurationService) authorise(
	ctx context.Context,
	command transport.MemoryCurationCommand,
) (storage.MemoryCurationRequest, error) {
	if err := service.checkProject(ctx, command.ProjectID, command.ArtifactID); err != nil {
		return storage.MemoryCurationRequest{}, err
	}
	return storage.MemoryCurationRequest{
		ArtifactID: command.ArtifactID, ApprovalID: command.ApprovalID,
		ReasonRedacted: command.ReasonRedacted, IdempotencyKey: command.IdempotencyKey,
	}, nil
}

func (service *MemoryCurationService) checkProject(
	ctx context.Context,
	projectID domain.ProjectID,
	artifactID domain.MemoryArtifactID,
) error {
	if projectID.IsZero() || artifactID.IsZero() {
		return fmt.Errorf("%w: project and artifact are required", transport.ErrMemoryQueryInvalid)
	}
	owner, found, err := service.repositories.GetMemoryArtifactProject(ctx, artifactID)
	if err != nil {
		return err
	}
	if !found || owner != projectID {
		// Reported as not-found rather than not-yours: telling a caller that an
		// artifact exists in a project it may not touch is itself a disclosure.
		return fmt.Errorf("%w: artifact is not in this project", transport.ErrMemoryArtifactNotFound)
	}
	return nil
}

func (service *MemoryCurationService) currentRevisionResult(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (transport.MemoryCurationResult, error) {
	revision, err := service.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		return transport.MemoryCurationResult{}, err
	}
	id := revision.RevisionID
	return transport.MemoryCurationResult{RevisionID: &id}, nil
}

// applyMemoryFieldCorrections rebuilds typed content from edited labelled lines.
//
// It edits the payload the artifact ALREADY has, so the kind cannot change: a
// correction may reword a claim and may not turn it into a different kind of
// claim. Kinds whose payload cannot be reconstructed from labelled lines are
// refused rather than partially applied -- a half-applied correction is a
// silent data loss wearing a success response.
func applyMemoryFieldCorrections(
	prior domain.MemoryArtifactContent,
	fields []transport.MemoryArtifactField,
) (domain.MemoryArtifactContent, error) {
	edited := map[string]string{}
	for _, field := range fields {
		edited[strings.ToLower(strings.TrimSpace(field.Label))] = strings.TrimSpace(field.Value)
	}
	pick := func(label, fallback string) string {
		if value, present := edited[label]; present && value != "" {
			return value
		}
		return fallback
	}
	switch {
	case prior.RepositoryFact != nil:
		payload := *prior.RepositoryFact
		payload.Statement = pick("statement", payload.Statement)
		return domain.NewRepositoryFactMemoryContent(payload)

	case prior.RepositoryConvention != nil:
		payload := *prior.RepositoryConvention
		payload.Statement = pick("statement", payload.Statement)
		return domain.NewRepositoryConventionMemoryContent(payload)

	case prior.ObservationHypothesis != nil:
		payload := *prior.ObservationHypothesis
		payload.Statement = pick("statement", payload.Statement)
		return domain.NewObservationHypothesisMemoryContent(payload)

	default:
		// Commands, mappings, recipes, regression cases and atom references
		// carry structured payloads -- argv, path lists, oracles -- that a
		// labelled-line editor cannot round-trip without losing structure.
		// Refused explicitly: quarantine or retire the artifact instead, which
		// are the operations that do not require reconstructing it.
		return domain.MemoryArtifactContent{}, fmt.Errorf(
			"%w: a %s carries structured fields a labelled-line correction cannot rebuild; quarantine or retire it instead",
			transport.ErrMemoryQueryInvalid, prior.Kind)
	}
}
