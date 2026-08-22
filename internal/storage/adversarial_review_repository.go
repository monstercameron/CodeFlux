// PIPE-098 / PIPE-101. Durable storage for the adversarial critic's findings
// and their disposition across attempts, and for the reviewer-independence
// lineage docs/plan.md §31 requires.
//
// See migrations/000083_adversarial_review_findings.sql for the schema and
// the reasoning behind it, and internal/coordinator/agent_adversarial_review.go
// for the review that produces the findings this package persists.
package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// AdversarialReviewLineage names where a finding's criteria came from
// (PIPE-101; plan.md §31 "Influence Lineage").
//
// Only AdversarialReviewLineageIndependentCritic is ever persisted --
// RecordAdversarialFinding refuses AdversarialReviewLineageAuthorDerived
// outright, and the migration's own CHECK constraint refuses it a second
// time even if some future caller bypassed this package. The author-derived
// constant still exists, deliberately: it is what a caller states when its
// finding was checked against criteria the same run's implementer derived
// (its own contracts, acceptance examples, or decomposition) rather than
// against the specification and the diff directly, so the refusal has
// something concrete to say no to instead of merely omitting a value nobody
// would think to pass anyway.
type AdversarialReviewLineage string

const (
	// AdversarialReviewLineageIndependentCritic is a finding established by
	// evaluating the specification and the diff, not the author's own
	// derived criteria. The only lineage this package ever durably records.
	AdversarialReviewLineageIndependentCritic AdversarialReviewLineage = "independent-critic"
	// AdversarialReviewLineageAuthorDerived is a finding checked against
	// criteria the same run's implementer derived. Recording one under this
	// lineage is refused: it is not an independent review, and persisting it
	// as though it were would let a self-graded pass read as an audited one.
	AdversarialReviewLineageAuthorDerived AdversarialReviewLineage = "author-derived"
)

// ErrAdversarialReviewLineageNotIndependent is returned when a caller asks
// to persist a finding under a lineage other than
// AdversarialReviewLineageIndependentCritic.
var ErrAdversarialReviewLineageNotIndependent = errors.New(
	"a finding checked against the author's own derived criteria is not an " +
		"independent review and cannot be recorded under the critic's lineage")

// AdversarialFindingDisposition is where one finding stands.
type AdversarialFindingDisposition string

const (
	// AdversarialFindingOpen means the finding was raised and no later
	// attempt's review has yet failed to raise it again.
	AdversarialFindingOpen AdversarialFindingDisposition = "open"
	// AdversarialFindingFixed means a later attempt's review no longer
	// raised this finding, so the weakness it named is treated as resolved.
	AdversarialFindingFixed AdversarialFindingDisposition = "fixed"
)

// RecordAdversarialReviewPass declares that one attempt's review ran and how
// many findings it raised, including zero (PIPE-098).
//
// This is written unconditionally, whether or not any finding follows it,
// because "the review ran and found nothing" and "the review never ran" must
// not collapse into the same absent row.
type RecordAdversarialReviewPass struct {
	TaskID        domain.TaskID
	RunID         *domain.RunID
	Attempt       uint64
	ReviewLineage AdversarialReviewLineage
	LineageRootID string
	FindingCount  int
}

// AdversarialReviewPass is one recorded review pass.
type AdversarialReviewPass struct {
	TaskID        domain.TaskID
	Attempt       uint64
	ReviewLineage AdversarialReviewLineage
	LineageRootID string
	FindingCount  int
	RecordedAt    time.Time
}

// RecordAdversarialReviewPass persists that a review ran (PIPE-098), or
// leaves an existing record for the same attempt alone.
//
// Refused for any lineage other than AdversarialReviewLineageIndependentCritic
// (PIPE-101): a pass is the review that findings below are attributed to, and
// a pass recorded under a non-independent lineage would let every finding it
// covers inherit a lineage this package otherwise refuses to persist.
func (repositories *Repositories) RecordAdversarialReviewPass(
	ctx context.Context,
	input RecordAdversarialReviewPass,
) (AdversarialReviewPass, error) {
	if err := input.validate(); err != nil {
		return AdversarialReviewPass{}, err
	}
	if input.ReviewLineage != AdversarialReviewLineageIndependentCritic {
		return AdversarialReviewPass{}, typedError(
			ErrAdversarialReviewLineageNotIndependent,
			"record adversarial review pass", nil)
	}
	moment, micros := repositories.timestamp()
	identity := digestOfAdversarialReviewPass(input.TaskID.String(), input.Attempt)
	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO adversarial_review_passes
		   (id, task_id, run_id, attempt, review_lineage, lineage_root_id,
		    finding_count, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (task_id, attempt) DO NOTHING`,
		identity, input.TaskID, nullableRunID(input.RunID), input.Attempt,
		string(input.ReviewLineage), input.LineageRootID, input.FindingCount,
		micros,
	); err != nil {
		return AdversarialReviewPass{}, classify("record adversarial review pass", err)
	}
	return AdversarialReviewPass{
		TaskID: input.TaskID, Attempt: input.Attempt,
		ReviewLineage: input.ReviewLineage, LineageRootID: input.LineageRootID,
		FindingCount: input.FindingCount, RecordedAt: moment,
	}, nil
}

func (input RecordAdversarialReviewPass) validate() error {
	switch {
	case input.TaskID.IsZero():
		return errors.New("a review pass must belong to a task")
	case input.Attempt == 0:
		return errors.New("attempt must be at least one")
	case strings.TrimSpace(string(input.ReviewLineage)) == "":
		return errors.New("a review pass must declare its lineage")
	case strings.TrimSpace(input.LineageRootID) == "":
		return errors.New("a review pass must name its lineage root")
	case input.FindingCount < 0:
		return errors.New("finding count cannot be negative")
	}
	return nil
}

// GetAdversarialReviewPass reads back one attempt's recorded pass, reporting
// whether it exists.
func (repositories *Repositories) GetAdversarialReviewPass(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) (AdversarialReviewPass, bool, error) {
	if taskID.IsZero() || attempt == 0 {
		return AdversarialReviewPass{}, false, errors.New(
			"task ID and attempt are required to read a review pass")
	}
	var (
		lineage      string
		root         string
		findingCount int
		micros       int64
	)
	err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT review_lineage, lineage_root_id, finding_count, recorded_at_unix_micros
		   FROM adversarial_review_passes
		  WHERE task_id = ? AND attempt = ?`,
		taskID, attempt,
	).Scan(&lineage, &root, &findingCount, &micros)
	if errors.Is(err, sql.ErrNoRows) {
		return AdversarialReviewPass{}, false, nil
	}
	if err != nil {
		return AdversarialReviewPass{}, false, classify("get adversarial review pass", err)
	}
	return AdversarialReviewPass{
		TaskID: taskID, Attempt: attempt,
		ReviewLineage: AdversarialReviewLineage(lineage), LineageRootID: root,
		FindingCount: findingCount, RecordedAt: time.UnixMicro(micros).UTC(),
	}, true, nil
}

// RecordAdversarialFinding is one finding one attempt's review raised
// (PIPE-098).
type RecordAdversarialFinding struct {
	TaskID        domain.TaskID
	RunID         *domain.RunID
	Attempt       uint64
	FindingID     string
	FindingKind   string
	FinderLineage string
	EvidenceLevel string
	ReviewLineage AdversarialReviewLineage
	LineageRootID string
	InfluencedBy  []string
	Where         string
	WhatRedacted  string
	FixRedacted   string
}

// AdversarialFindingRecord is one durable finding and its current
// disposition.
type AdversarialFindingRecord struct {
	TaskID            domain.TaskID
	Attempt           uint64
	FindingID         string
	FindingKind       string
	FinderLineage     string
	EvidenceLevel     string
	ReviewLineage     AdversarialReviewLineage
	LineageRootID     string
	InfluencedBy      []string
	Where             string
	WhatRedacted      string
	FixRedacted       string
	Disposition       AdversarialFindingDisposition
	ResolvedAtAttempt *uint64
	RaisedAt          time.Time
	ResolvedAt        time.Time
}

var validAdversarialFindingKinds = map[string]bool{
	"defect": true, "blind-spot": true,
}

var validAdversarialFinderLineages = map[string]bool{
	"mutation-survivor": true, "swallowed-error": true,
	"boundary-coverage": true, "anti-pattern": true, "synthesized-case": true,
}

var validAdversarialEvidenceLevels = map[string]bool{
	"measured": true, "mechanical-rule": true, "synthesized-case": true,
}

// RecordAdversarialFinding persists one finding as open, or leaves an
// existing row for the same (task, attempt, finding) alone.
//
// Refused with ErrAdversarialReviewLineageNotIndependent (PIPE-101) for any
// lineage other than AdversarialReviewLineageIndependentCritic, before any
// SQL is attempted -- a finding checked against the author's own derived
// criteria is not an independent review and this package never records one
// as though it were.
func (repositories *Repositories) RecordAdversarialFinding(
	ctx context.Context,
	input RecordAdversarialFinding,
) (AdversarialFindingRecord, error) {
	if err := input.validate(); err != nil {
		return AdversarialFindingRecord{}, err
	}
	if input.ReviewLineage != AdversarialReviewLineageIndependentCritic {
		return AdversarialFindingRecord{}, typedError(
			ErrAdversarialReviewLineageNotIndependent,
			"record adversarial finding", nil)
	}
	moment, micros := repositories.timestamp()
	identity := digestOfAdversarialFinding(
		input.TaskID.String(), input.Attempt, input.FindingID)
	influenced := input.InfluencedBy
	if influenced == nil {
		influenced = []string{}
	}
	influencedJSON, err := json.Marshal(influenced)
	if err != nil {
		return AdversarialFindingRecord{}, fmt.Errorf("encode influenced_by: %w", err)
	}
	fix := nullableString(nonEmptyStringPointer(input.FixRedacted))
	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO adversarial_review_findings
		   (id, task_id, run_id, attempt, finding_id, finding_kind,
		    finder_lineage, evidence_level, review_lineage, lineage_root_id,
		    influenced_by_json, where_named, what_redacted, fix_redacted,
		    disposition, raised_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'open', ?)
		 ON CONFLICT (task_id, attempt, finding_id) DO NOTHING`,
		identity, input.TaskID, nullableRunID(input.RunID), input.Attempt,
		input.FindingID, input.FindingKind, input.FinderLineage,
		input.EvidenceLevel, string(input.ReviewLineage), input.LineageRootID,
		string(influencedJSON), input.Where, input.WhatRedacted, fix, micros,
	); err != nil {
		return AdversarialFindingRecord{}, classify("record adversarial finding", err)
	}
	return AdversarialFindingRecord{
		TaskID: input.TaskID, Attempt: input.Attempt, FindingID: input.FindingID,
		FindingKind: input.FindingKind, FinderLineage: input.FinderLineage,
		EvidenceLevel: input.EvidenceLevel, ReviewLineage: input.ReviewLineage,
		LineageRootID: input.LineageRootID, InfluencedBy: influenced,
		Where: input.Where, WhatRedacted: input.WhatRedacted,
		FixRedacted: input.FixRedacted, Disposition: AdversarialFindingOpen,
		RaisedAt: moment,
	}, nil
}

func (input RecordAdversarialFinding) validate() error {
	switch {
	case input.TaskID.IsZero():
		return errors.New("a finding must belong to a task")
	case input.Attempt == 0:
		return errors.New("attempt must be at least one")
	case strings.TrimSpace(input.FindingID) == "":
		return errors.New("a finding must carry its stable identity")
	case !validAdversarialFindingKinds[input.FindingKind]:
		return fmt.Errorf("unknown finding kind %q", input.FindingKind)
	case !validAdversarialFinderLineages[input.FinderLineage]:
		return fmt.Errorf("unknown finder lineage %q", input.FinderLineage)
	case !validAdversarialEvidenceLevels[input.EvidenceLevel]:
		return fmt.Errorf("unknown evidence level %q", input.EvidenceLevel)
	case strings.TrimSpace(string(input.ReviewLineage)) == "":
		return errors.New("a finding must declare its review lineage")
	case strings.TrimSpace(input.LineageRootID) == "":
		return errors.New("a finding must name its lineage root")
	case strings.TrimSpace(input.Where) == "":
		return errors.New("a finding must name what it is about")
	case strings.TrimSpace(input.WhatRedacted) == "":
		return errors.New("a finding must state what was found")
	}
	return nil
}

// ResolveAdversarialFinding marks one prior attempt's finding fixed, naming
// the later attempt whose review no longer raised it (PIPE-098).
//
// Attempts, not deletions: the original row is extended in place with when
// and by what it was resolved, matching proof_obligations' open->discharged
// transition. Resolving a finding that is not open, or does not exist, is
// refused with ErrNotFound rather than silently accepted.
func (repositories *Repositories) ResolveAdversarialFinding(
	ctx context.Context,
	taskID domain.TaskID,
	raisedAtAttempt uint64,
	findingID string,
	resolvedAtAttempt uint64,
) error {
	if taskID.IsZero() || raisedAtAttempt == 0 || strings.TrimSpace(findingID) == "" {
		return errors.New("task, attempt, and finding are required to resolve a finding")
	}
	if resolvedAtAttempt <= raisedAtAttempt {
		return errors.New("a finding can only be resolved by a later attempt")
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(
		ctx,
		`UPDATE adversarial_review_findings
		    SET disposition = 'fixed', resolved_at_attempt = ?,
		        resolved_at_unix_micros = ?
		  WHERE task_id = ? AND attempt = ? AND finding_id = ? AND disposition = 'open'`,
		resolvedAtAttempt, micros, taskID, raisedAtAttempt, findingID,
	)
	if err != nil {
		return classify("resolve adversarial finding", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return classify("confirm adversarial finding resolution", err)
	}
	if affected == 0 {
		return typedError(ErrNotFound, "resolve adversarial finding",
			errors.New("no open finding with that identity"))
	}
	return nil
}

// ListAdversarialFindings returns one attempt's findings, oldest first.
func (repositories *Repositories) ListAdversarialFindings(
	ctx context.Context,
	taskID domain.TaskID,
	attempt uint64,
) ([]AdversarialFindingRecord, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	if attempt == 0 {
		attempt = 1
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		adversarialFindingSelect+` WHERE task_id = ? AND attempt = ? ORDER BY finding_id`,
		taskID, attempt,
	)
	if err != nil {
		return nil, classify("list adversarial findings", err)
	}
	defer func() { _ = rows.Close() }()
	return scanAdversarialFindingRows(rows)
}

// ListOpenAdversarialFindingsBefore returns every still-open finding raised
// strictly before the given attempt, across all earlier attempts of the
// task.
//
// This is what reconciliation reads to decide which prior findings a new
// review pass has, by omission, fixed: any of these whose finding_id the new
// pass does not raise again is resolved against the attempt that raised it.
func (repositories *Repositories) ListOpenAdversarialFindingsBefore(
	ctx context.Context,
	taskID domain.TaskID,
	beforeAttempt uint64,
) ([]AdversarialFindingRecord, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		adversarialFindingSelect+
			` WHERE task_id = ? AND attempt < ? AND disposition = 'open'
			  ORDER BY attempt, finding_id`,
		taskID, beforeAttempt,
	)
	if err != nil {
		return nil, classify("list open adversarial findings", err)
	}
	defer func() { _ = rows.Close() }()
	return scanAdversarialFindingRows(rows)
}

// ListAdversarialFindingsByLineage returns every finding recorded under one
// review lineage for a task, across every attempt (PIPE-101).
//
// Used to prove the independent lineage is queryable and provably distinct
// from an author-derived one: nothing can ever be inserted under
// AdversarialReviewLineageAuthorDerived (RecordAdversarialFinding refuses
// it), so a query for that lineage always returns empty while the same
// query for AdversarialReviewLineageIndependentCritic returns exactly what
// was recorded.
func (repositories *Repositories) ListAdversarialFindingsByLineage(
	ctx context.Context,
	taskID domain.TaskID,
	lineage AdversarialReviewLineage,
) ([]AdversarialFindingRecord, error) {
	if taskID.IsZero() {
		return nil, errors.New("task ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		adversarialFindingSelect+
			` WHERE task_id = ? AND review_lineage = ? ORDER BY attempt, finding_id`,
		taskID, string(lineage),
	)
	if err != nil {
		return nil, classify("list adversarial findings by lineage", err)
	}
	defer func() { _ = rows.Close() }()
	return scanAdversarialFindingRows(rows)
}

const adversarialFindingSelect = `
	SELECT task_id, attempt, finding_id, finding_kind, finder_lineage,
	       evidence_level, review_lineage, lineage_root_id, influenced_by_json,
	       where_named, what_redacted, fix_redacted, disposition,
	       resolved_at_attempt, raised_at_unix_micros, resolved_at_unix_micros
	  FROM adversarial_review_findings`

type adversarialFindingScanner interface {
	Next() bool
	Scan(...any) error
	Err() error
}

func scanAdversarialFindingRows(rows adversarialFindingScanner) ([]AdversarialFindingRecord, error) {
	var records []AdversarialFindingRecord
	for rows.Next() {
		var (
			record            AdversarialFindingRecord
			reviewLineage     string
			influencedJSON    string
			fix               *string
			disposition       string
			resolvedAtAttempt *int64
			raisedMicros      int64
			resolvedMicros    *int64
		)
		if err := rows.Scan(&record.TaskID, &record.Attempt, &record.FindingID,
			&record.FindingKind, &record.FinderLineage, &record.EvidenceLevel,
			&reviewLineage, &record.LineageRootID, &influencedJSON,
			&record.Where, &record.WhatRedacted, &fix, &disposition,
			&resolvedAtAttempt, &raisedMicros, &resolvedMicros); err != nil {
			return nil, classify("scan adversarial finding", err)
		}
		record.ReviewLineage = AdversarialReviewLineage(reviewLineage)
		record.Disposition = AdversarialFindingDisposition(disposition)
		record.RaisedAt = time.UnixMicro(raisedMicros).UTC()
		if fix != nil {
			record.FixRedacted = *fix
		}
		if resolvedAtAttempt != nil {
			attempt := uint64(*resolvedAtAttempt)
			record.ResolvedAtAttempt = &attempt
		}
		if resolvedMicros != nil {
			record.ResolvedAt = time.UnixMicro(*resolvedMicros).UTC()
		}
		var influenced []string
		if err := json.Unmarshal([]byte(influencedJSON), &influenced); err != nil {
			return nil, classify("decode adversarial finding influenced_by", err)
		}
		record.InfluencedBy = influenced
		records = append(records, record)
	}
	return records, rows.Err()
}

// digestOfAdversarialReviewPass names a review pass deterministically, so
// recording the same attempt's pass twice collides on its own key rather
// than producing a second answer to "did attempt N's review run".
func digestOfAdversarialReviewPass(taskID string, attempt uint64) string {
	return fmt.Sprintf("advpass:%s:%d", taskID, attempt)
}

// digestOfAdversarialFinding names one finding row deterministically. It
// hashes the finding ID rather than embedding it directly because a
// finder-derived identity is not itself bounded to fit a primary key
// alongside the task and attempt it belongs to.
func digestOfAdversarialFinding(taskID string, attempt uint64, findingID string) string {
	sum := sha256.Sum256([]byte(findingID))
	return fmt.Sprintf("advfind:%s:%d:%s", taskID, attempt, hex.EncodeToString(sum[:8]))
}
