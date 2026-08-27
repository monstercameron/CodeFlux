package storage

// PIPE-169a: the virtual output store.
//
// A generated output -- a run report, a transcript, a finetune export, an
// evidence dump -- is a row here and a file only when someone asks for one.
// The measurement that opened PIPE-169 was 6,324 files and 2.1GB under
// .artifacts, most of it output nobody read; the point of this file is that
// producing an output stops meaning writing a file.
//
// The content itself goes through the existing artifacts machinery rather than
// into a second content store: artifacts already does content addressing,
// dedupe, media typing, and redaction discipline, and a parallel table would
// have to reimplement all four. What this file adds is the run-scoped
// classification artifacts cannot express -- see 000105_virtual_outputs.sql
// for why that is a side table and not a new storage class.
//
// WRITES GO THROUGH THE QUEUE, AWAITABLY. An export must not silently vanish,
// so Put returns only once its batch has committed, and the caller gets either
// the ref or the error. That also gives the store read-your-writes for free:
// by the time Put returns, Get can find it.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// VirtualOutputMaximumBytes is the registered per-blob ceiling (PIPE-169a).
//
// 16 MiB, chosen against the measurement that opened the ticket: the run
// report that motivated it was 7.6MB, so the ceiling has to clear that with
// room, and it also has to stay small enough that the bounded in-flight blob
// count (queuedWriterInFlightBlobs) times this number is memory a process can
// hold without thinking about it. Eight in flight at 16 MiB is 128 MiB worst
// case. The same number is restated as a CHECK in the migration, because a
// bound only the writer enforces is one the next writer can forget.
const VirtualOutputMaximumBytes = 16 << 20

// ErrVirtualOutputNotFound is returned by Get and Materialize for a ref this
// database does not carry.
var ErrVirtualOutputNotFound = errors.New("virtual output not found")

// VirtualOutputRef is the handle a producer keeps and a consumer materializes.
//
// Derived rather than minted -- see newVirtualOutputRef -- so recording the
// same output twice is idempotent and a caller that lost the ref can
// recompute it from facts it still has.
type VirtualOutputRef string

// String renders the ref for a command line or a log.
func (ref VirtualOutputRef) String() string { return string(ref) }

// VirtualOutput is one recorded output. Content is present on Get and left
// empty by List, which is a listing rather than a bulk read: returning every
// blob to answer "what is here" is how a listing becomes the thing it was
// meant to avoid.
type VirtualOutput struct {
	Ref         VirtualOutputRef
	ArtifactID  domain.ArtifactID
	RunID       domain.RunID
	Kind        string
	Name        string
	SizeBytes   int64
	ContentHash string
	CreatedAt   time.Time
	Content     []byte
}

// PutVirtualOutput is one output being recorded.
//
// ProjectID is required because that is what artifacts is keyed by; TaskID is
// optional and carried through to the artifact's own task attribution when
// present. Content must arrive REDACTED -- producers hold redacted text today
// and this store does not re-redact, because a store that quietly rewrote its
// input would make the producer's own redaction untestable.
type PutVirtualOutput struct {
	ProjectID    domain.ProjectID
	RepositoryID *domain.RepositoryID
	TaskID       *domain.TaskID
	RunID        domain.RunID
	Kind         string
	Name         string
	Content      []byte
	// StorageClass is the retention policy for the underlying artifact, and
	// it stays the caller's decision: virtualness says when the bytes become
	// a file, not how long they are worth keeping.
	StorageClass ArtifactStorageClass
	// MediaType may be empty, in which case it is derived from Name the same
	// way every other artifact's is.
	MediaType string
}

// newVirtualOutputRef derives a ref from the output's identity and content.
//
// Identity is (run, kind, name) -- the tuple the table is unique on -- and the
// content digest is mixed in so a re-emitted output with changed bytes is a
// different ref rather than a silent overwrite of the old one under a handle
// somebody already holds.
//
// The NUL separators are only unambiguous because validatePutVirtualOutput
// refuses a kind or name containing one. Without that refusal the delimiter is
// forgeable and two different outputs derive one ref; the check and this
// derivation are a pair, and neither is safe to relax alone.
func newVirtualOutputRef(
	runID domain.RunID, kind, name, contentHash string,
) VirtualOutputRef {
	digest := sha256.New()
	fmt.Fprintf(digest, "virtual-output\x00%s\x00%s\x00%s\x00%s",
		runID, kind, name, contentHash)
	return VirtualOutputRef(hex.EncodeToString(digest.Sum(nil)))
}

// PutVirtualOutput records one output and returns its ref once durable.
//
// Awaitable by design: this is the enqueue mode that exists because an export
// must not silently vanish. The write shares a batch transaction with whatever
// else is queued, and this returns that batch's outcome.
func (repositories *Repositories) PutVirtualOutput(
	ctx context.Context, input PutVirtualOutput,
) (VirtualOutputRef, error) {
	if repositories == nil || repositories.database == nil {
		return "", errors.New("repositories are unavailable")
	}
	if err := validatePutVirtualOutput(&input); err != nil {
		return "", err
	}
	digest := sha256.Sum256(input.Content)
	contentHash := hex.EncodeToString(digest[:])
	ref := newVirtualOutputRef(input.RunID, input.Kind, input.Name, contentHash)
	_, micros := repositories.timestamp()

	// The statements below run inside a batch transaction shared with other
	// callers, so they are detached from this caller's cancellation. A
	// cancelled context here would fail the statement, roll the whole batch
	// back, and destroy every stranger's record alongside this one -- and this
	// one too, which is precisely what EnqueueAwaitable promises will not
	// happen to a caller that merely stops waiting. Cancellation still governs
	// the enqueue and the wait below; it just may not reach into the shared
	// transaction.
	batched := context.WithoutCancel(ctx)
	write := func(transaction *Transaction) error {
		artifact, err := recordArtifactWithinTransaction(
			batched, repositories, transaction, RecordArtifact{
				ProjectID: input.ProjectID, RepositoryID: input.RepositoryID,
				TaskID: input.TaskID, Type: input.Kind, Path: input.Name,
				Content: input.Content, MediaType: input.MediaType,
				StorageClass: input.StorageClass,
			}, contentHash)
		if err != nil {
			return err
		}
		// Idempotent on the derived ref: the same output recorded twice is the
		// same row, so a producer retrying after a lost response does not
		// accumulate duplicates or fail on a uniqueness collision.
		if _, err := transaction.sql.ExecContext(
			batched,
			`INSERT INTO virtual_outputs (
				ref, artifact_id, run_id, kind, name, size_bytes,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT (ref) DO NOTHING`,
			string(ref), artifact.ID, input.RunID, input.Kind, input.Name,
			int64(len(input.Content)), micros,
		); err != nil {
			return repositoryWriteError("record virtual output", err)
		}
		return nil
	}

	if err := repositories.database.Writer().EnqueueAwaitable(
		ctx, write, true,
	); err != nil {
		return "", err
	}
	return ref, nil
}

// validatePutVirtualOutput refuses an output that cannot be stored, and fills
// the one field that has a defensible default.
func validatePutVirtualOutput(input *PutVirtualOutput) error {
	switch {
	case input.ProjectID.IsZero():
		return errors.New("virtual output project is required")
	case input.RunID.IsZero():
		return errors.New("virtual output run is required")
	case strings.TrimSpace(input.Kind) == "" || len(input.Kind) > 255:
		return errors.New("virtual output kind must be non-empty and at most 255 bytes")
	case strings.TrimSpace(input.Name) == "" || len(input.Name) > 1024:
		return errors.New("virtual output name must be non-empty and at most 1024 bytes")
	// A NUL in either identity field forges newVirtualOutputRef's own
	// delimiter. ("report\x00alpha", "beta") and ("report", "alpha\x00beta")
	// hash identical bytes and therefore derive an identical ref, at which
	// point the second output's insert is swallowed by ON CONFLICT (ref) DO
	// NOTHING and its producer is told an export is durable that was never
	// stored -- the one thing this store exists to make impossible. SQLite
	// also measures such a value with length() only up to the first NUL, so a
	// leading one fails an artifacts CHECK four layers below this call and
	// rolls back a batch transaction shared with unrelated writers. Refusing
	// here keeps both facts local to the store that owns them.
	case strings.ContainsRune(input.Kind, 0) || strings.ContainsRune(input.Name, 0):
		return errors.New(
			"virtual output kind and name must not contain a NUL byte, which " +
				"would make two different outputs derive one ref")
	// Non-empty is asserted rather than tolerated: an empty output is almost
	// always a producer that failed and did not notice, and storing it would
	// turn that into a file somebody later reads as a real answer.
	case len(input.Content) == 0:
		return errors.New("virtual output content must not be empty")
	case len(input.Content) > VirtualOutputMaximumBytes:
		return fmt.Errorf(
			"virtual output content is %d bytes, over the %d byte limit",
			len(input.Content), VirtualOutputMaximumBytes)
	case !input.StorageClass.valid():
		return fmt.Errorf(
			"virtual output storage class %q is not one of the retention "+
				"classes artifacts accepts", input.StorageClass)
	}
	if strings.TrimSpace(input.MediaType) == "" {
		input.MediaType = ArtifactMediaType(input.Name)
	}
	return nil
}

// GetVirtualOutput reads one output, content included.
func (repositories *Repositories) GetVirtualOutput(
	ctx context.Context, ref VirtualOutputRef,
) (VirtualOutput, error) {
	if repositories == nil || repositories.database == nil {
		return VirtualOutput{}, errors.New("repositories are unavailable")
	}
	if strings.TrimSpace(string(ref)) == "" {
		return VirtualOutput{}, errors.New("virtual output ref must not be empty")
	}
	var output VirtualOutput
	var micros int64
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT output.ref, output.artifact_id, output.run_id, output.kind,
		        output.name, output.size_bytes, output.created_at_unix_micros,
		        artifact.content_hash, artifact.sanitized_content
		 FROM virtual_outputs AS output
		 JOIN artifacts AS artifact ON artifact.id = output.artifact_id
		 WHERE output.ref = ?`, string(ref),
	).Scan(&output.Ref, &output.ArtifactID, &output.RunID, &output.Kind,
		&output.Name, &output.SizeBytes, &micros,
		&output.ContentHash, &output.Content)
	if errors.Is(err, sql.ErrNoRows) {
		return VirtualOutput{}, fmt.Errorf("%w: %s", ErrVirtualOutputNotFound, ref)
	}
	if err != nil {
		return VirtualOutput{}, classify("get virtual output", err)
	}
	output.CreatedAt = time.UnixMicro(micros).UTC()
	return output, nil
}

// ListVirtualOutputs reports one run's outputs, newest first, optionally
// narrowed to one kind.
//
// Content is deliberately not read here. A listing that returned every blob
// would be the filesystem walk this subsystem exists to replace, one layer
// down.
func (repositories *Repositories) ListVirtualOutputs(
	ctx context.Context, runID domain.RunID, kind string,
) ([]VirtualOutput, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("repositories are unavailable")
	}
	if runID.IsZero() {
		return nil, errors.New("virtual output run is required")
	}
	query := `SELECT output.ref, output.artifact_id, output.run_id, output.kind,
	                 output.name, output.size_bytes,
	                 output.created_at_unix_micros, artifact.content_hash
	          FROM virtual_outputs AS output
	          JOIN artifacts AS artifact ON artifact.id = output.artifact_id
	          WHERE output.run_id = ?`
	arguments := []any{runID}
	if strings.TrimSpace(kind) != "" {
		query += ` AND output.kind = ?`
		arguments = append(arguments, kind)
	}
	query += ` ORDER BY output.created_at_unix_micros DESC, output.ref`
	rows, err := repositories.database.sql.QueryContext(ctx, query, arguments...)
	if err != nil {
		return nil, classify("list virtual outputs", err)
	}
	defer rows.Close()
	var outputs []VirtualOutput
	for rows.Next() {
		var output VirtualOutput
		var micros int64
		if err := rows.Scan(&output.Ref, &output.ArtifactID, &output.RunID,
			&output.Kind, &output.Name, &output.SizeBytes, &micros,
			&output.ContentHash); err != nil {
			return nil, classify("scan virtual output", err)
		}
		output.CreatedAt = time.UnixMicro(micros).UTC()
		outputs = append(outputs, output)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list virtual outputs", err)
	}
	return outputs, nil
}

// MaterializeVirtualOutput writes one output's bytes to a path, which is the
// only way a virtual output becomes a file.
//
// It refuses to overwrite. Materialization is an explicit request for a
// specific file, and silently replacing something already there is how an
// explicit request becomes a destructive one; a caller that means to replace
// can remove the old file itself and say so.
func (repositories *Repositories) MaterializeVirtualOutput(
	ctx context.Context, ref VirtualOutputRef, path string,
) (int64, error) {
	if strings.TrimSpace(path) == "" {
		return 0, errors.New("materialization path must not be empty")
	}
	output, err := repositories.GetVirtualOutput(ctx, ref)
	if err != nil {
		return 0, err
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return 0, fmt.Errorf("resolve materialization path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absolute), 0o700); err != nil {
		return 0, fmt.Errorf("create materialization directory: %w", err)
	}
	file, err := os.OpenFile(absolute, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return 0, fmt.Errorf("open materialization target: %w", err)
	}
	written, writeErr := file.Write(output.Content)
	closeErr := file.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		return int64(written), fmt.Errorf("write materialized output: %w", err)
	}
	return int64(written), nil
}
