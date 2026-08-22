package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-145l ("Preserve closed finding identity permanently") is already
// enforced at the write path: RecordRepairFindings (repair_epoch_repository.go)
// only ever INSERTs a finding row, repair_findings is immutable and
// append-only by trigger (repair_findings_immutable,
// repair_finding_dispositions_no_update/no_delete in
// migrations/000077_transactional_repair_epochs.sql), and the
// repair_finding_scope_before_insert trigger already refuses a recurrence_of
// reference to anything but a finding whose latest disposition-history row is
// not 'open'. A recurrence therefore always receives a new FindingID and can
// never reopen or mutate the closed row it recurs.
//
// What that write path deliberately does not provide is a query: given a new
// finding's identity signature, whether a previously-closed finding with the
// same signature already exists so it can be recorded as a recurrence rather
// than filed as an unrelated new finding, and a stable count of how many
// closed findings are recurrences for PIPE-145aj's "closed_finding_recurrence"
// metric (internal/coordinator/transactional_repair_metrics.go), which today
// has no caller populating it from real data. This file adds both queries. It
// intentionally reuses the existing repair_findings/repair_finding_dispositions
// schema and the same "latest disposition-history row" definition of closed
// the write-path trigger already uses, rather than inventing a second notion
// of identity or of closed.

// ClosedFindingRecurrenceSignature is what makes one finding "the same
// underlying defect" as another for recurrence-detection purposes: the
// invariant it violates plus what was observed, expected, and the
// counterexample that proved it. Deliberately excluded: the finding's own
// ID, its confidence, its provenance, and any prose -- two independently
// authored findings describing the same defect can differ in all of those
// while still being the same recurrence.
type ClosedFindingRecurrenceSignature struct {
	InvariantID        domain.InvariantID
	ObservedHash       domain.ContentHash
	ExpectedHash       domain.ContentHash
	CounterexampleHash domain.ContentHash
}

func (signature ClosedFindingRecurrenceSignature) validate() error {
	if signature.InvariantID.IsZero() || signature.ObservedHash.IsZero() || signature.ExpectedHash.IsZero() || signature.CounterexampleHash.IsZero() {
		return errors.New("closed finding recurrence signature requires an invariant and observed/expected/counterexample hashes")
	}
	return nil
}

// DetectClosedFindingRecurrence reports whether a finding matching signature
// has already been closed somewhere in this project -- in the same epoch or
// any other -- and, if so, returns its identity.
//
// This is the detection half of PIPE-145l: a caller assembling a new
// review's findings calls this before deciding whether to file a fresh
// finding, so a defect that reappears is recorded with RecurrenceOf pointing
// at the closed identity (RecordRepairFindings then enforces, at the trigger
// level, that the target really is closed) instead of silently becoming an
// unrelated new finding with no link to its history. It never mutates
// anything; it is a pure read.
//
// "Closed" here is the same definition the write-path trigger uses: the
// latest row in repair_finding_dispositions for that finding has a
// to_disposition other than 'open'. When more than one closed finding shares
// the signature -- a defect that recurred more than once -- the most
// recently closed one is returned, so a fresh recurrence links to the latest
// occurrence rather than always back to the original.
func (repositories *Repositories) DetectClosedFindingRecurrence(
	ctx context.Context,
	projectID domain.ProjectID,
	signature ClosedFindingRecurrenceSignature,
) (domain.FindingID, bool, error) {
	if projectID.IsZero() {
		return domain.FindingID{}, false, errors.New("detect closed finding recurrence: project ID is required")
	}
	if err := signature.validate(); err != nil {
		return domain.FindingID{}, false, fmt.Errorf("detect closed finding recurrence: %w", err)
	}
	var id string
	err := repositories.database.sql.QueryRowContext(ctx, `
		SELECT f.id
		  FROM repair_findings f
		  JOIN repair_epochs e ON e.id = f.epoch_id
		 WHERE e.project_id = ?
		   AND f.invariant_id = ?
		   AND f.observed_sha256 = ?
		   AND f.expected_sha256 = ?
		   AND f.counterexample_sha256 = ?
		   AND (SELECT d.to_disposition FROM repair_finding_dispositions d
		         WHERE d.finding_id = f.id ORDER BY d.sequence DESC LIMIT 1) <> 'open'
		 ORDER BY f.created_at_unix_micros DESC, f.id DESC
		 LIMIT 1`,
		projectID, signature.InvariantID, signature.ObservedHash, signature.ExpectedHash, signature.CounterexampleHash,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FindingID{}, false, nil
	}
	if err != nil {
		return domain.FindingID{}, false, classify("detect closed finding recurrence", err)
	}
	findingID, parseErr := domain.ParseFindingID(id)
	if parseErr != nil {
		return domain.FindingID{}, false, fmt.Errorf("detect closed finding recurrence: %w", parseErr)
	}
	return findingID, true, nil
}

// ClosedFindingRecurrenceCounts is the query half of PIPE-145l's "recurrence
// metrics count only linked new findings" verification: how many findings in
// this project are closed, and how many findings -- by their own, individual
// FindingID, never the closed identity they recur -- carry a recurrence_of
// link. Feeding these into
// coordinator.repairEpochMeasurements{ClosedFindings, RecurringClosedFindings}
// makes PIPE-145aj's "closed_finding_recurrence" metric measure real data
// instead of an always-zero struct nothing populates; wiring that call is
// outside this package's exclusions-cleared scope and is reported separately.
type ClosedFindingRecurrenceCounts struct {
	ClosedFindings          uint64
	RecurringClosedFindings uint64
}

// ClosedFindingRecurrenceCountsForProject computes ClosedFindingRecurrenceCounts
// across every epoch in one project. A closed finding is counted once, by its
// own identity, whether or not it is itself later recurred; a recurrence is
// counted once, by its own new identity, never by re-counting the closed
// finding it points at -- so a defect closed once and recurring three times
// contributes one to ClosedFindings for the original plus three more when
// each recurrence is itself later closed, and three to
// RecurringClosedFindings regardless of whether those recurrences are
// currently open or closed. That asymmetry is deliberate: the metric answers
// "how often did a closed finding recur", not "how many closed findings are
// there right now".
func (repositories *Repositories) ClosedFindingRecurrenceCountsForProject(
	ctx context.Context,
	projectID domain.ProjectID,
) (ClosedFindingRecurrenceCounts, error) {
	if projectID.IsZero() {
		return ClosedFindingRecurrenceCounts{}, errors.New("closed finding recurrence counts: project ID is required")
	}
	var counts ClosedFindingRecurrenceCounts
	err := repositories.database.sql.QueryRowContext(ctx, `
		SELECT
		  (SELECT count(*) FROM repair_findings f JOIN repair_epochs e ON e.id = f.epoch_id
		     WHERE e.project_id = ?
		       AND (SELECT d.to_disposition FROM repair_finding_dispositions d
		             WHERE d.finding_id = f.id ORDER BY d.sequence DESC LIMIT 1) <> 'open'),
		  (SELECT count(*) FROM repair_findings f JOIN repair_epochs e ON e.id = f.epoch_id
		     WHERE e.project_id = ? AND f.recurrence_of_id IS NOT NULL)`,
		projectID, projectID,
	).Scan(&counts.ClosedFindings, &counts.RecurringClosedFindings)
	if err != nil {
		return ClosedFindingRecurrenceCounts{}, classify("closed finding recurrence counts", err)
	}
	return counts, nil
}
