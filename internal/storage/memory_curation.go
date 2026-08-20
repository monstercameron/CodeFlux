// Package storage: the curation surface (MEM-035, §4.12, D15).
//
// Auto-promotion mints a synthetic validation and moves candidate to validated
// in one call (`recordExtractedFactEvidenceAndPromote`), so a WRONG FACT
// PROMOTES ITSELF. Three domain functions and one storage method existed with
// zero callers -- correction, deletion preview, deletion validation, deletion --
// which meant the only way to remove a bad memory was editing SQLite.
//
// EVERY MUTATION CARRIES AN APPROVAL IDENTITY AND WRITES AN AUDIT ROW. The
// moment a person can remove a memory, the removal becomes something that has
// to be as traceable as the extraction was: a curation nobody recorded is
// indistinguishable from a fact that was never learned, and the two call for
// opposite responses.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryCurationOperation names one mutation through this surface.
type MemoryCurationOperation string

const (
	// CurationCorrect: a person changed what a memory says.
	CurationCorrect MemoryCurationOperation = "correct"
	// CurationQuarantine: a person removed its authority pending resolution.
	CurationQuarantine MemoryCurationOperation = "quarantine"
	// CurationRetire: a person ended it. Terminal.
	CurationRetire MemoryCurationOperation = "retire"
	// CurationDelete: a person removed it, cascading to what derived from it.
	CurationDelete MemoryCurationOperation = "delete"
	// CurationPropose: a person proposed a change without applying it.
	CurationPropose MemoryCurationOperation = "propose"
)

// IsValid reports whether the operation is declared.
func (operation MemoryCurationOperation) IsValid() bool {
	switch operation {
	case CurationCorrect, CurationQuarantine, CurationRetire, CurationDelete, CurationPropose:
		return true
	default:
		return false
	}
}

// MemoryCurationRequest is what every mutation on this surface carries.
//
// ApprovalID names the PERSON. A model cannot curate: the whole point of the
// surface is that a person can overrule what extraction concluded, and a model
// overruling extraction is just extraction with extra steps.
type MemoryCurationRequest struct {
	ArtifactID     domain.MemoryArtifactID
	ApprovalID     string
	ReasonRedacted string
	IdempotencyKey string
}

func (request MemoryCurationRequest) validate() error {
	switch {
	case request.ArtifactID.IsZero():
		return errors.New("a curation must name the artifact it changes")
	case strings.TrimSpace(request.ApprovalID) == "":
		return errors.New("a curation must name the person who approved it")
	case strings.TrimSpace(request.ReasonRedacted) == "":
		return errors.New("a curation must record why it was applied")
	case strings.TrimSpace(request.IdempotencyKey) == "":
		return errors.New("a curation must carry an idempotency key")
	}
	return nil
}

// CurateMemoryArtifactQuarantine removes a memory's authority, pending
// resolution.
//
// Quarantine rather than delete is the right first response to "this looks
// wrong": it stops the memory influencing anything while keeping the evidence
// that would settle the question. Deleting instead destroys the thing an oracle
// would have checked.
func (repositories *Repositories) CurateMemoryArtifactQuarantine(
	ctx context.Context,
	request MemoryCurationRequest,
) error {
	return repositories.curateMaturity(ctx, request, CurationQuarantine, domain.MaturityStateQuarantined)
}

// CurateMemoryArtifactRetirement ends a memory.
//
// Terminal, and separate from quarantine because the two say different things:
// quarantine says "this may be wrong", retirement says "this no longer
// describes anything", and only the second is a statement about the world
// rather than about the memory.
func (repositories *Repositories) CurateMemoryArtifactRetirement(
	ctx context.Context,
	request MemoryCurationRequest,
) error {
	return repositories.curateMaturity(ctx, request, CurationRetire, domain.MaturityStateRetired)
}

func (repositories *Repositories) curateMaturity(
	ctx context.Context,
	request MemoryCurationRequest,
	operation MemoryCurationOperation,
	target domain.MaturityState,
) error {
	if err := request.validate(); err != nil {
		return err
	}
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, request.ArtifactID)
	if err != nil {
		return err
	}
	if _, err := repositories.TransitionMemoryArtifactMaturity(ctx, TransitionMemoryArtifactMaturity{
		RevisionID: revision.RevisionID, From: revision.Maturity, To: target,
		ReasonKind:     MemoryArtifactInvalidationReasonUserCorrection,
		DetailRedacted: request.ReasonRedacted,
		IdempotencyKey: "curation:" + request.IdempotencyKey,
	}); err != nil {
		return err
	}
	return repositories.recordMemoryCuration(ctx, request, operation, &revision.RevisionID, "")
}

// CurateMemoryArtifactCorrection applies a person's correction.
//
// The domain function it calls refuses a prior revision whose maturity cannot
// reach authority: a quarantined or retired claim cannot be edited back into
// life, because that would let a correction do what the maturity lattice
// forbids. Such a claim needs a NEW IDENTITY, which is what
// ErrMemoryArtifactCorrectionRequiresNewIdentity says.
func (repositories *Repositories) CurateMemoryArtifactCorrection(
	ctx context.Context,
	request MemoryCurationRequest,
	newRevisionID domain.MemoryArtifactRevisionID,
	corrected domain.MemoryArtifactContent,
) (MemoryArtifactRevisionRecord, error) {
	if err := request.validate(); err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	prior, err := repositories.GetLatestMemoryArtifactRevision(ctx, request.ArtifactID)
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	record, err := repositories.CreateMemoryArtifactCorrection(ctx, CreateMemoryArtifactCorrection{
		PriorRevisionID: prior.RevisionID, NewRevisionID: newRevisionID,
		CorrectedContent: corrected, IdempotencyKey: "curation:" + request.IdempotencyKey,
	})
	if err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	if err := repositories.recordMemoryCuration(
		ctx, request, CurationCorrect, &record.RevisionID, ""); err != nil {
		return MemoryArtifactRevisionRecord{}, err
	}
	return record, nil
}

// PreviewMemoryArtifactCuration computes what a deletion would remove, and the
// digest the delete must be authorised against.
//
// Preview-then-delete rather than delete-with-confirmation: the person approves
// a SPECIFIC cascade set, and if the graph changed between the two the approval
// no longer describes what would happen.
func (repositories *Repositories) PreviewMemoryArtifactCuration(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (domain.MemoryArtifactDeletionPreview, string, error) {
	if artifactID.IsZero() {
		return domain.MemoryArtifactDeletionPreview{}, "", errors.New("memory artifact ID must not be empty")
	}
	index, err := loadMemoryArtifactLineageIndexForDeletion(ctx, repositories.database.sql, artifactID)
	if err != nil {
		return domain.MemoryArtifactDeletionPreview{}, "", err
	}
	preview, err := domain.PreviewMemoryArtifactDeletion(artifactID, index)
	if err != nil {
		return domain.MemoryArtifactDeletionPreview{}, "", err
	}
	// The digest covers the DIRECT DEPENDENTS, which is the set the delete
	// actually cascades to. Contextually influenced descendants are shown to
	// the approver and are not deleted, so folding them into the digest would
	// refuse an approval whenever something merely SAW the target.
	return preview, MemoryCascadeSetDigest(preview.DirectDependents), nil
}

// CurateMemoryArtifactDeletion deletes, but only against a preview that still
// holds.
//
// The digest is checked BEFORE the delete rather than trusted: between the
// preview and the approval, another run can derive something new from the
// target, and deleting then removes an artifact nobody agreed to lose.
func (repositories *Repositories) CurateMemoryArtifactDeletion(
	ctx context.Context,
	request MemoryCurationRequest,
	approvedCascadeDigest string,
) (MemoryArtifactDeletionOutcome, error) {
	if err := request.validate(); err != nil {
		return MemoryArtifactDeletionOutcome{}, err
	}
	if len(approvedCascadeDigest) != 64 {
		return MemoryArtifactDeletionOutcome{}, errors.New(
			"a deletion must name the cascade set the approver saw")
	}
	preview, digest, err := repositories.PreviewMemoryArtifactCuration(ctx, request.ArtifactID)
	if err != nil {
		return MemoryArtifactDeletionOutcome{}, err
	}
	if digest != approvedCascadeDigest {
		return MemoryArtifactDeletionOutcome{}, typedError(ErrConflict, "curate memory artifact deletion",
			errors.New("the cascade set changed since it was previewed, so the approval no longer describes what would happen"))
	}
	outcome, err := repositories.DeleteMemoryArtifact(ctx, DeleteMemoryArtifact{
		Target: request.ArtifactID, AcknowledgedDependents: preview.DirectDependents,
		ReasonRedacted: request.ReasonRedacted,
	})
	if err != nil {
		return MemoryArtifactDeletionOutcome{}, err
	}
	if err := repositories.recordMemoryCuration(
		ctx, request, CurationDelete, nil, digest); err != nil {
		return MemoryArtifactDeletionOutcome{}, err
	}
	return outcome, nil
}

// MemoryCascadeSetDigest identifies a cascade set.
//
// Order-independent: two previews listing the same artifacts describe the same
// deletion whatever order the graph walk emitted them in, and an order-sensitive
// digest would refuse an approval that was still perfectly valid.
func MemoryCascadeSetDigest(ids []domain.MemoryArtifactID) string {
	rendered := make([]string, 0, len(ids))
	for _, id := range ids {
		rendered = append(rendered, id.String())
	}
	sort.Strings(rendered)
	sum := sha256.Sum256([]byte(strings.Join(rendered, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (repositories *Repositories) recordMemoryCuration(
	ctx context.Context,
	request MemoryCurationRequest,
	operation MemoryCurationOperation,
	revisionID *domain.MemoryArtifactRevisionID,
	cascadeDigest string,
) error {
	if !operation.IsValid() {
		return errors.New("memory curation operation is not declared")
	}
	var revision, cascade any
	if revisionID != nil && !revisionID.IsZero() {
		revision = *revisionID
	}
	if cascadeDigest != "" {
		cascade = cascadeDigest
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_curation_events
		 (artifact_id, revision_id, operation, approval_id, reason_redacted,
		  cascade_set_sha256, idempotency_key, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(artifact_id, idempotency_key) DO NOTHING`,
		request.ArtifactID, revision, string(operation), request.ApprovalID,
		request.ReasonRedacted, cascade, request.IdempotencyKey, micros,
	)
	return classify("record memory curation", err)
}

// MemoryCurationEvent is one recorded mutation.
type MemoryCurationEvent struct {
	Operation        MemoryCurationOperation
	ApprovalID       string
	ReasonRedacted   string
	CascadeSetSHA256 string
}

// ListMemoryCurationEvents reads what people did to one memory, oldest first.
func (repositories *Repositories) ListMemoryCurationEvents(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) ([]MemoryCurationEvent, error) {
	if artifactID.IsZero() {
		return nil, errors.New("memory artifact ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT operation, approval_id, reason_redacted, cascade_set_sha256
		 FROM memory_curation_events
		 WHERE artifact_id = ?
		 ORDER BY recorded_at_unix_micros, idempotency_key`,
		artifactID,
	)
	if err != nil {
		return nil, classify("list memory curation events", err)
	}
	defer rows.Close()
	var events []MemoryCurationEvent
	for rows.Next() {
		var (
			event   MemoryCurationEvent
			cascade *string
		)
		if err := rows.Scan(&event.Operation, &event.ApprovalID,
			&event.ReasonRedacted, &cascade); err != nil {
			return nil, classify("scan memory curation event", err)
		}
		if cascade != nil {
			event.CascadeSetSHA256 = *cascade
		}
		events = append(events, event)
	}
	return events, classify("list memory curation events", rows.Err())
}
