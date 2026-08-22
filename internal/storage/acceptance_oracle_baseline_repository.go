package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// AcceptanceOracleBaseline is PIPE-119/PIPE-120's base-side evidence
// (pipeline.PreChangeSuiteResult) captured once, before synthesis begins,
// and bound to the exact requirement revision the run was launched against
// (R36-SPINE-008).
//
// Suite.Revision IS the tree digest the ticket asks for: that field's own
// doc comment already states it ("the exact commit this result was observed
// at"), so this type composes with pipeline.PreChangeSuiteResult rather than
// duplicating a second field with the same meaning under a different name.
// RequirementRevision is the one fact that type cannot carry on its own,
// since it knows nothing about tasks or requirements.
type AcceptanceOracleBaseline struct {
	TaskID              domain.TaskID
	RunID               domain.RunID
	RequirementRevision uint64
	Suite               pipeline.PreChangeSuiteResult
	RecordedAt          time.Time
}

// RecordPreSynthesisAcceptanceOracleBaseline declares intent to persist one
// run's pre-synthesis baseline. Suite must already satisfy
// pipeline.PreChangeSuiteResult.Validate(); Suite.Revision is what this
// baseline calls its tree digest.
type RecordPreSynthesisAcceptanceOracleBaseline struct {
	TaskID              domain.TaskID
	RunID               domain.RunID
	RequirementRevision uint64
	Suite               pipeline.PreChangeSuiteResult
}

// RecordPreSynthesisAcceptanceOracleBaseline persists input exactly once per
// run.
//
// A retry carrying the same RunID and identical RequirementRevision/Suite is
// idempotent and returns the already-recorded baseline unchanged: the table
// is immutable by trigger, so a second identical call can only ever be
// observing what the first one already wrote. A retry whose
// RequirementRevision or Suite (tree digest, build-failed flag, or failing
// set) DISAGREES with the persisted baseline is refused with a typed
// ErrConflict -- silently overwriting it would be exactly the "infer it from
// a mutated worktree" defect this ticket exists to close, just moved one
// layer down into the write path instead of the read path.
func (repositories *Repositories) RecordPreSynthesisAcceptanceOracleBaseline(
	ctx context.Context,
	input RecordPreSynthesisAcceptanceOracleBaseline,
) (AcceptanceOracleBaseline, error) {
	if input.TaskID.IsZero() || input.RunID.IsZero() {
		return AcceptanceOracleBaseline{}, errors.New(
			"pre-synthesis acceptance-oracle baseline task and run identities are required")
	}
	if input.RequirementRevision == 0 {
		return AcceptanceOracleBaseline{}, errors.New(
			"pre-synthesis acceptance-oracle baseline requirement revision must be greater than zero")
	}
	if err := input.Suite.Validate(); err != nil {
		return AcceptanceOracleBaseline{}, fmt.Errorf(
			"pre-synthesis acceptance-oracle baseline: %w", err)
	}
	if strings.TrimSpace(input.Suite.Revision) == "" || len(input.Suite.Revision) > 255 {
		return AcceptanceOracleBaseline{}, errors.New(
			"pre-synthesis acceptance-oracle baseline tree digest is invalid")
	}

	failingJSON, err := marshalBaselineFailing(input.Suite.Failing)
	if err != nil {
		return AcceptanceOracleBaseline{}, err
	}

	now, micros := repositories.timestamp()
	var result AcceptanceOracleBaseline
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, findErr := findAcceptanceOracleBaseline(ctx, transaction.sql, input.RunID)
		if findErr != nil {
			return findErr
		}
		if found {
			if existing.TaskID != input.TaskID ||
				existing.RequirementRevision != input.RequirementRevision ||
				!sameSuite(existing.Suite, input.Suite) {
				return typedError(
					ErrConflict, "record pre-synthesis acceptance-oracle baseline",
					errors.New("a baseline already recorded for this run disagrees with this one"),
				)
			}
			result = existing
			return nil
		}
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`INSERT INTO pre_synthesis_acceptance_oracle_baselines (
				run_id, task_id, requirement_revision, tree_digest,
				build_failed, failing_tests_json, recorded_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			input.RunID, input.TaskID, input.RequirementRevision, input.Suite.Revision,
			boolInteger(input.Suite.BuildFailed), failingJSON, micros,
		); execErr != nil {
			return repositoryWriteError("record pre-synthesis acceptance-oracle baseline", execErr)
		}
		result = AcceptanceOracleBaseline{
			TaskID: input.TaskID, RunID: input.RunID,
			RequirementRevision: input.RequirementRevision,
			Suite:               input.Suite, RecordedAt: now,
		}
		return nil
	})
	if err != nil {
		return AcceptanceOracleBaseline{}, err
	}
	return result, nil
}

// GetPreSynthesisAcceptanceOracleBaseline returns the run's durably recorded
// pre-synthesis baseline, if one was ever recorded.
//
// A run with no row -- including every run that predates this table, and
// every run for which the true call site (blocked this session, see
// TODOS.md R36-SPINE-008) has not yet been wired -- reads back as (zero
// value, false, nil): no error, and specifically no attempt to derive a
// substitute from a compiled plan or the current worktree. That reuse-not-
// infer contract is the entire point of this read existing at all.
func (repositories *Repositories) GetPreSynthesisAcceptanceOracleBaseline(
	ctx context.Context,
	runID domain.RunID,
) (AcceptanceOracleBaseline, bool, error) {
	if runID.IsZero() {
		return AcceptanceOracleBaseline{}, false, errors.New("run ID is required")
	}
	return findAcceptanceOracleBaseline(ctx, repositories.database.sql, runID)
}

func findAcceptanceOracleBaseline(
	ctx context.Context,
	queries acceptanceQuerier,
	runID domain.RunID,
) (AcceptanceOracleBaseline, bool, error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT task_id, requirement_revision, tree_digest, build_failed,
		        failing_tests_json, recorded_at_unix_micros
		 FROM pre_synthesis_acceptance_oracle_baselines WHERE run_id = ?`,
		runID,
	)
	var value AcceptanceOracleBaseline
	var buildFailed int
	var failingJSON string
	var micros int64
	err := row.Scan(
		&value.TaskID, &value.RequirementRevision, &value.Suite.Revision,
		&buildFailed, &failingJSON, &micros,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return AcceptanceOracleBaseline{}, false, nil
	}
	if err != nil {
		return AcceptanceOracleBaseline{}, false, classify("get pre-synthesis acceptance-oracle baseline", err)
	}
	value.RunID = runID
	value.Suite.BuildFailed = buildFailed != 0
	failing, unmarshalErr := unmarshalBaselineFailing(failingJSON)
	if unmarshalErr != nil {
		return AcceptanceOracleBaseline{}, false, typedError(
			ErrCorrupt, "parse pre-synthesis acceptance-oracle baseline", unmarshalErr,
		)
	}
	value.Suite.Failing = failing
	value.RecordedAt = repositoryTime(micros)
	return value, true, nil
}

func sameSuite(left, right pipeline.PreChangeSuiteResult) bool {
	return left.Revision == right.Revision &&
		left.BuildFailed == right.BuildFailed &&
		reflect.DeepEqual(sortedCopy(left.Failing), sortedCopy(right.Failing))
}

func sortedCopy(values []string) []string {
	if len(values) == 0 {
		return nil
	}
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func marshalBaselineFailing(failing []string) (string, error) {
	if len(failing) == 0 {
		return "[]", nil
	}
	encoded, err := json.Marshal(failing)
	if err != nil {
		return "", fmt.Errorf("encode pre-synthesis acceptance-oracle baseline failing tests: %w", err)
	}
	return string(encoded), nil
}

func unmarshalBaselineFailing(encoded string) ([]string, error) {
	if strings.TrimSpace(encoded) == "" || encoded == "[]" {
		return nil, nil
	}
	var failing []string
	if err := json.Unmarshal([]byte(encoded), &failing); err != nil {
		return nil, err
	}
	if len(failing) == 0 {
		return nil, nil
	}
	return failing, nil
}
