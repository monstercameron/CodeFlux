package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-139m closes the gap its own ticket text names: existing task/run
// recovery (Checkpoint, above) preserves durable EXECUTION facts -- a
// repository revision, a worktree diff hash, an event sequence -- but the
// ladder's own verifiedCheckpoint and its outstanding repair frontier
// (internal/coordinator/verified_checkpoint.go,
// internal/coordinator/agent_outstanding.go) are process-local. A crash
// between attempts loses both, and a restarted coordinator could only
// re-derive the frontier by re-running every deterministic check --
// contracts, coverage, mutation, fuzz, adversarial -- from scratch, which is
// exactly the repeated planning and synthesis this ticket exists to avoid.
//
// This file is deliberately a plain round-trip store, like
// internal/storage/semantic_unit_graph_repository.go: internal/coordinator
// already decides what belongs in a verified checkpoint and what its
// frontier is (semanticFrontierRegression already governs when a candidate
// may replace one); nothing here re-decides either question.

// SemanticCheckpointBinding identifies the exact requirement revision, graph
// revision/hash, and produced-tree digest one persisted checkpoint and
// frontier describe. A resume that observes any different value for any of
// these four fields is refused rather than reused -- see
// ResumeSemanticCheckpointFrontier.
type SemanticCheckpointBinding struct {
	RequirementRevision uint64
	GraphRevision       uint64
	GraphHash           string
	TreeDigest          string
}

// SemanticCheckpointFrontierWork is internal/coordinator's private
// `outstanding` type, exported as plain primitives so this package can
// persist it without importing internal/coordinator (which already imports
// internal/storage; the dependency must not run both ways -- the same
// constraint semantic_unit_graph_repository.go's own doc comment states).
type SemanticCheckpointFrontierWork struct {
	Gate                   string
	Because                string
	Summary                string
	BlockingSummary        string
	BlockingCategoryNames  []string
	BlockingCategoryDebt   map[string]int
	Instruction            string
	PresentedCategoryNames []string
	AskedForCases          bool
	AskedForDocumentation  bool
	AskedForCoverage       bool
	CoverageFingerprint    string
	AskedForAdversarial    bool
	AskedForMutation       bool
	AskedForFuzzTarget     bool
	AskedForFuzzRepair     bool
	AskedForProperty       bool
	OwedCases              int
}

// Any reports whether this snapshot represents outstanding work. Mirrors
// internal/coordinator's `outstanding.any()`: an empty Instruction means
// nothing is owed.
func (work SemanticCheckpointFrontierWork) Any() bool { return work.Instruction != "" }

// SemanticCheckpointFrontier is one run's persisted verified checkpoint and
// its complete outstanding frontier.
type SemanticCheckpointFrontier struct {
	RunID            domain.RunID
	TaskID           domain.TaskID
	Binding          SemanticCheckpointBinding
	CheckpointReason string
	Work             SemanticCheckpointFrontierWork
	Sequence         uint64
	Revision         uint64
}

// PersistSemanticCheckpointFrontier declares intent to persist or advance one
// run's verified checkpoint and frontier.
type PersistSemanticCheckpointFrontier struct {
	RunID            domain.RunID
	TaskID           domain.TaskID
	Binding          SemanticCheckpointBinding
	CheckpointReason string
	Work             SemanticCheckpointFrontierWork
	// ExpectedRevision must equal the currently persisted revision (0 for a
	// run with no row yet). Ignored when the call is a byte-for-byte replay of
	// the currently persisted content -- see the function comment.
	ExpectedRevision uint64
}

var (
	// ErrSemanticCheckpointFrontierBindingChanged means a later advance for
	// the same run named a different requirement revision or graph
	// revision/hash than the run's existing checkpoint. Those two identify
	// WHICH run and plan this checkpoint belongs to and must not drift under
	// a run that has not been replanned; only tree_digest and the frontier
	// itself are expected to change between advances.
	ErrSemanticCheckpointFrontierBindingChanged = errors.New(
		"semantic checkpoint frontier: requirement revision or graph identity disagrees with this run's existing checkpoint")
	// ErrSemanticCheckpointFrontierTruncated means the persisted row's
	// category names and per-category debt do not name the same set --
	// exactly what a partially-written frontier looks like. Refused rather
	// than resumed: resuming a truncated frontier would silently drop
	// obligations and let the run certify against less than it should.
	ErrSemanticCheckpointFrontierTruncated = errors.New(
		"semantic checkpoint frontier: recorded frontier is truncated or partially written")
	// ErrSemanticCheckpointFrontierRequirementRevisionMismatch names exactly
	// which binding field a resume attempt disagreed on.
	ErrSemanticCheckpointFrontierRequirementRevisionMismatch = errors.New(
		"semantic checkpoint frontier: requirement revision does not match the run being resumed")
	ErrSemanticCheckpointFrontierGraphRevisionMismatch = errors.New(
		"semantic checkpoint frontier: graph revision does not match the run being resumed")
	ErrSemanticCheckpointFrontierGraphHashMismatch = errors.New(
		"semantic checkpoint frontier: graph hash does not match the run being resumed")
	ErrSemanticCheckpointFrontierTreeDigestMismatch = errors.New(
		"semantic checkpoint frontier: tree digest does not match the run being resumed")
)

// PersistSemanticCheckpointFrontier durably persists a run's verified
// checkpoint and complete outstanding frontier, or advances a previously
// persisted one.
//
// Idempotent: a call whose Binding, CheckpointReason, and Work are byte-for-
// byte identical to what is already persisted for RunID is a no-op that
// returns the existing row unchanged -- ExpectedRevision is not even
// consulted, so a naive retry that does not know the resulting revision still
// succeeds. A call that genuinely changes anything requires ExpectedRevision
// to equal the current revision (optimistic concurrency, the same pattern
// every other control table in this schema uses) and must keep
// RequirementRevision and the graph identity unchanged from the run's
// existing checkpoint; only TreeDigest and Work are expected to move between
// advances.
func (repositories *Repositories) PersistSemanticCheckpointFrontier(
	ctx context.Context,
	input PersistSemanticCheckpointFrontier,
) (SemanticCheckpointFrontier, error) {
	if input.RunID.IsZero() || input.TaskID.IsZero() {
		return SemanticCheckpointFrontier{}, errors.New(
			"semantic checkpoint frontier: run and task identities are required")
	}
	if err := validateSemanticCheckpointBinding(input.Binding); err != nil {
		return SemanticCheckpointFrontier{}, err
	}
	if err := validateBounded(
		"semantic checkpoint frontier reason", input.CheckpointReason, 2000,
	); err != nil {
		return SemanticCheckpointFrontier{}, err
	}
	if err := validateSemanticCheckpointFrontierWork(input.Work); err != nil {
		return SemanticCheckpointFrontier{}, err
	}

	namesJSON, err := marshalStringArray(input.Work.BlockingCategoryNames)
	if err != nil {
		return SemanticCheckpointFrontier{}, fmt.Errorf(
			"encode semantic checkpoint frontier blocking category names: %w", err)
	}
	debtJSON, err := marshalCategoryDebt(input.Work.BlockingCategoryDebt)
	if err != nil {
		return SemanticCheckpointFrontier{}, fmt.Errorf(
			"encode semantic checkpoint frontier blocking category debt: %w", err)
	}
	presentedJSON, err := marshalStringArray(input.Work.PresentedCategoryNames)
	if err != nil {
		return SemanticCheckpointFrontier{}, fmt.Errorf(
			"encode semantic checkpoint frontier presented category names: %w", err)
	}

	_, micros := repositories.timestamp()
	var result SemanticCheckpointFrontier
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, findErr := findSemanticCheckpointFrontier(
			ctx, transaction.sql, input.RunID,
		)
		if findErr != nil {
			return findErr
		}
		if !found {
			if input.ExpectedRevision != 0 {
				return typedError(
					ErrStaleRevision, "persist semantic checkpoint frontier",
					errors.New("no checkpoint is recorded yet for this run"),
				)
			}
			if _, execErr := transaction.sql.ExecContext(
				ctx,
				`INSERT INTO semantic_checkpoint_frontiers (
					run_id, task_id, requirement_revision, graph_revision, graph_hash,
					tree_digest, checkpoint_reason, gate, because, summary,
					blocking_summary, instruction, coverage_fingerprint, owed_cases,
					blocking_category_count, blocking_category_names_json,
					blocking_category_debt_json, presented_category_names_json,
					asked_for_cases, asked_for_documentation, asked_for_coverage,
					asked_for_adversarial, asked_for_mutation, asked_for_fuzz_target,
					asked_for_fuzz_repair, asked_for_property,
					sequence, revision, recorded_at_unix_micros, updated_at_unix_micros
				) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 0, ?, ?)`,
				input.RunID, input.TaskID,
				input.Binding.RequirementRevision, input.Binding.GraphRevision, input.Binding.GraphHash,
				input.Binding.TreeDigest, input.CheckpointReason,
				input.Work.Gate, input.Work.Because, input.Work.Summary,
				input.Work.BlockingSummary, input.Work.Instruction, input.Work.CoverageFingerprint,
				input.Work.OwedCases, len(input.Work.BlockingCategoryNames), namesJSON,
				debtJSON, presentedJSON,
				boolInteger(input.Work.AskedForCases), boolInteger(input.Work.AskedForDocumentation),
				boolInteger(input.Work.AskedForCoverage), boolInteger(input.Work.AskedForAdversarial),
				boolInteger(input.Work.AskedForMutation), boolInteger(input.Work.AskedForFuzzTarget),
				boolInteger(input.Work.AskedForFuzzRepair), boolInteger(input.Work.AskedForProperty),
				micros, micros,
			); execErr != nil {
				return repositoryWriteError("persist semantic checkpoint frontier", execErr)
			}
			result = SemanticCheckpointFrontier{
				RunID: input.RunID, TaskID: input.TaskID, Binding: input.Binding,
				CheckpointReason: input.CheckpointReason, Work: input.Work,
				Sequence: 1, Revision: 0,
			}
			return nil
		}

		if sameSemanticCheckpointFrontier(existing, input) {
			result = existing
			return nil
		}
		if existing.Binding.RequirementRevision != input.Binding.RequirementRevision ||
			existing.Binding.GraphRevision != input.Binding.GraphRevision ||
			existing.Binding.GraphHash != input.Binding.GraphHash {
			return typedError(
				ErrConflict, "persist semantic checkpoint frontier",
				ErrSemanticCheckpointFrontierBindingChanged,
			)
		}
		if input.ExpectedRevision != existing.Revision {
			return typedError(
				ErrStaleRevision, "persist semantic checkpoint frontier",
				fmt.Errorf("expected revision %d, current revision is %d",
					input.ExpectedRevision, existing.Revision),
			)
		}

		nextSequence := existing.Sequence + 1
		nextRevision := existing.Revision + 1
		if _, execErr := transaction.sql.ExecContext(
			ctx,
			`UPDATE semantic_checkpoint_frontiers SET
				tree_digest = ?, checkpoint_reason = ?, gate = ?, because = ?,
				summary = ?, blocking_summary = ?, instruction = ?,
				coverage_fingerprint = ?, owed_cases = ?, blocking_category_count = ?,
				blocking_category_names_json = ?, blocking_category_debt_json = ?,
				presented_category_names_json = ?, asked_for_cases = ?,
				asked_for_documentation = ?, asked_for_coverage = ?,
				asked_for_adversarial = ?, asked_for_mutation = ?,
				asked_for_fuzz_target = ?, asked_for_fuzz_repair = ?,
				asked_for_property = ?, sequence = ?, revision = ?,
				updated_at_unix_micros = ?
			 WHERE run_id = ? AND revision = ?`,
			input.Binding.TreeDigest, input.CheckpointReason,
			input.Work.Gate, input.Work.Because, input.Work.Summary,
			input.Work.BlockingSummary, input.Work.Instruction, input.Work.CoverageFingerprint,
			input.Work.OwedCases, len(input.Work.BlockingCategoryNames), namesJSON,
			debtJSON, presentedJSON,
			boolInteger(input.Work.AskedForCases), boolInteger(input.Work.AskedForDocumentation),
			boolInteger(input.Work.AskedForCoverage), boolInteger(input.Work.AskedForAdversarial),
			boolInteger(input.Work.AskedForMutation), boolInteger(input.Work.AskedForFuzzTarget),
			boolInteger(input.Work.AskedForFuzzRepair), boolInteger(input.Work.AskedForProperty),
			nextSequence, nextRevision, micros,
			input.RunID, existing.Revision,
		); execErr != nil {
			return repositoryWriteError("advance semantic checkpoint frontier", execErr)
		}
		result = SemanticCheckpointFrontier{
			RunID: input.RunID, TaskID: input.TaskID, Binding: input.Binding,
			CheckpointReason: input.CheckpointReason, Work: input.Work,
			Sequence: nextSequence, Revision: nextRevision,
		}
		return nil
	})
	if err != nil {
		return SemanticCheckpointFrontier{}, err
	}
	return result, nil
}

// ResumeSemanticCheckpointFrontier returns a run's durably persisted verified
// checkpoint and complete outstanding frontier, but ONLY when observed exactly
// matches the persisted binding in every one of its four fields, and only when
// the persisted frontier itself passes the completeness check.
//
// A run with no persisted checkpoint reads back as (zero value, false, nil):
// no error, and no attempt to derive a substitute -- the same reuse-not-infer
// contract R36-SPINE-008's read side already established. A mismatched
// binding or a truncated frontier is refused with a typed error naming
// exactly what disagreed, never silently ignored and never partially
// resumed: PIPE-139m's own text is explicit that a partial resume is worse
// than no resume, because it silently drops obligations.
func (repositories *Repositories) ResumeSemanticCheckpointFrontier(
	ctx context.Context,
	runID domain.RunID,
	observed SemanticCheckpointBinding,
) (SemanticCheckpointFrontier, bool, error) {
	if runID.IsZero() {
		return SemanticCheckpointFrontier{}, false, errors.New("run ID is required")
	}
	if err := validateSemanticCheckpointBinding(observed); err != nil {
		return SemanticCheckpointFrontier{}, false, err
	}
	frontier, found, err := findSemanticCheckpointFrontier(ctx, repositories.database.sql, runID)
	if err != nil {
		return SemanticCheckpointFrontier{}, false, err
	}
	if !found {
		return SemanticCheckpointFrontier{}, false, nil
	}
	if err := semanticCheckpointFrontierComplete(frontier.Work); err != nil {
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrCorrupt, "resume semantic checkpoint frontier", err,
		)
	}
	switch {
	case frontier.Binding.RequirementRevision != observed.RequirementRevision:
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrConflict, "resume semantic checkpoint frontier",
			ErrSemanticCheckpointFrontierRequirementRevisionMismatch,
		)
	case frontier.Binding.GraphRevision != observed.GraphRevision:
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrConflict, "resume semantic checkpoint frontier",
			ErrSemanticCheckpointFrontierGraphRevisionMismatch,
		)
	case frontier.Binding.GraphHash != observed.GraphHash:
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrConflict, "resume semantic checkpoint frontier",
			ErrSemanticCheckpointFrontierGraphHashMismatch,
		)
	case frontier.Binding.TreeDigest != observed.TreeDigest:
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrConflict, "resume semantic checkpoint frontier",
			ErrSemanticCheckpointFrontierTreeDigestMismatch,
		)
	}
	return frontier, true, nil
}

func validateSemanticCheckpointBinding(binding SemanticCheckpointBinding) error {
	if binding.RequirementRevision == 0 {
		return errors.New("semantic checkpoint frontier: requirement revision must be greater than zero")
	}
	if binding.GraphRevision == 0 {
		return errors.New("semantic checkpoint frontier: graph revision must be greater than zero")
	}
	if err := validateBounded("semantic checkpoint frontier graph hash", binding.GraphHash, 255); err != nil {
		return err
	}
	return validateBounded("semantic checkpoint frontier tree digest", binding.TreeDigest, 255)
}

// validateSemanticCheckpointFrontierWork refuses, before any SQL runs, a
// frontier this package would refuse to read back anyway -- see
// semanticCheckpointFrontierComplete. This does not make the read-side check
// redundant: a test (or a future writer this package does not control)
// legitimately needs a way to persist a truncated row to prove the read side
// refuses it, and that is done in tests via a direct SQL insert that bypasses
// this function entirely.
func validateSemanticCheckpointFrontierWork(work SemanticCheckpointFrontierWork) error {
	return semanticCheckpointFrontierComplete(work)
}

// semanticCheckpointFrontierComplete is the completeness invariant a
// persisted frontier must satisfy before it may ever be resumed: every
// blocking category has exactly one debt entry, and neither collection
// names a category the other does not. A frontier that fails this either
// crashed mid-write or was corrupted after the fact; either way, resuming it
// would silently drop obligations.
func semanticCheckpointFrontierComplete(work SemanticCheckpointFrontierWork) error {
	names := map[string]bool{}
	for _, name := range work.BlockingCategoryNames {
		if names[name] {
			return fmt.Errorf(
				"semantic checkpoint frontier: blocking category %q is duplicated", name)
		}
		names[name] = true
	}
	if len(names) != len(work.BlockingCategoryDebt) {
		return fmt.Errorf(
			"%w: %d blocking category name(s) but %d debt entr(ies)",
			ErrSemanticCheckpointFrontierTruncated, len(names), len(work.BlockingCategoryDebt))
	}
	for name := range names {
		if _, ok := work.BlockingCategoryDebt[name]; !ok {
			return fmt.Errorf(
				"%w: blocking category %q has no debt entry",
				ErrSemanticCheckpointFrontierTruncated, name)
		}
	}
	for name := range work.BlockingCategoryDebt {
		if !names[name] {
			return fmt.Errorf(
				"%w: debt entry %q names no blocking category",
				ErrSemanticCheckpointFrontierTruncated, name)
		}
	}
	return nil
}

func sameSemanticCheckpointFrontier(
	existing SemanticCheckpointFrontier, input PersistSemanticCheckpointFrontier,
) bool {
	return existing.Binding == input.Binding &&
		existing.CheckpointReason == input.CheckpointReason &&
		sameSemanticCheckpointFrontierWork(existing.Work, input.Work)
}

func sameSemanticCheckpointFrontierWork(left, right SemanticCheckpointFrontierWork) bool {
	if left.Gate != right.Gate || left.Because != right.Because ||
		left.Summary != right.Summary || left.BlockingSummary != right.BlockingSummary ||
		left.Instruction != right.Instruction ||
		left.CoverageFingerprint != right.CoverageFingerprint ||
		left.OwedCases != right.OwedCases ||
		left.AskedForCases != right.AskedForCases ||
		left.AskedForDocumentation != right.AskedForDocumentation ||
		left.AskedForCoverage != right.AskedForCoverage ||
		left.AskedForAdversarial != right.AskedForAdversarial ||
		left.AskedForMutation != right.AskedForMutation ||
		left.AskedForFuzzTarget != right.AskedForFuzzTarget ||
		left.AskedForFuzzRepair != right.AskedForFuzzRepair ||
		left.AskedForProperty != right.AskedForProperty {
		return false
	}
	if !stringSlicesEqualUnordered(left.BlockingCategoryNames, right.BlockingCategoryNames) {
		return false
	}
	if !stringSlicesEqualUnordered(left.PresentedCategoryNames, right.PresentedCategoryNames) {
		return false
	}
	if len(left.BlockingCategoryDebt) != len(right.BlockingCategoryDebt) {
		return false
	}
	for name, count := range left.BlockingCategoryDebt {
		if right.BlockingCategoryDebt[name] != count {
			return false
		}
	}
	return true
}

func stringSlicesEqualUnordered(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	sortedLeft := append([]string(nil), left...)
	sortedRight := append([]string(nil), right...)
	sort.Strings(sortedLeft)
	sort.Strings(sortedRight)
	for i := range sortedLeft {
		if sortedLeft[i] != sortedRight[i] {
			return false
		}
	}
	return true
}

func marshalCategoryDebt(debt map[string]int) (string, error) {
	if debt == nil {
		debt = map[string]int{}
	}
	encoded, err := json.Marshal(debt)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func unmarshalCategoryDebt(encoded string) (map[string]int, error) {
	debt := map[string]int{}
	if err := json.Unmarshal([]byte(encoded), &debt); err != nil {
		return nil, err
	}
	return debt, nil
}

func findSemanticCheckpointFrontier(
	ctx context.Context,
	queries acceptanceQuerier,
	runID domain.RunID,
) (SemanticCheckpointFrontier, bool, error) {
	row := queries.QueryRowContext(
		ctx,
		`SELECT task_id, requirement_revision, graph_revision, graph_hash, tree_digest,
		        checkpoint_reason, gate, because, summary, blocking_summary, instruction,
		        coverage_fingerprint, owed_cases, blocking_category_names_json,
		        blocking_category_debt_json, presented_category_names_json,
		        asked_for_cases, asked_for_documentation, asked_for_coverage,
		        asked_for_adversarial, asked_for_mutation, asked_for_fuzz_target,
		        asked_for_fuzz_repair, asked_for_property, sequence, revision
		   FROM semantic_checkpoint_frontiers WHERE run_id = ?`,
		runID,
	)
	var (
		value                                                                     SemanticCheckpointFrontier
		namesJSON, debtJSON, presentedJSON                                        string
		askedCases, askedDocumentation, askedCoverage, askedAdversarial, askedMut int
		askedFuzzTarget, askedFuzzRepair, askedProperty                           int
	)
	err := row.Scan(
		&value.TaskID, &value.Binding.RequirementRevision, &value.Binding.GraphRevision,
		&value.Binding.GraphHash, &value.Binding.TreeDigest,
		&value.CheckpointReason, &value.Work.Gate, &value.Work.Because, &value.Work.Summary,
		&value.Work.BlockingSummary, &value.Work.Instruction, &value.Work.CoverageFingerprint,
		&value.Work.OwedCases, &namesJSON, &debtJSON, &presentedJSON,
		&askedCases, &askedDocumentation, &askedCoverage, &askedAdversarial, &askedMut,
		&askedFuzzTarget, &askedFuzzRepair, &askedProperty,
		&value.Sequence, &value.Revision,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return SemanticCheckpointFrontier{}, false, nil
	}
	if err != nil {
		return SemanticCheckpointFrontier{}, false, classify("get semantic checkpoint frontier", err)
	}
	value.RunID = runID
	names, unmarshalErr := unmarshalStringArray(namesJSON)
	if unmarshalErr != nil {
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrCorrupt, "parse semantic checkpoint frontier categories", unmarshalErr,
		)
	}
	value.Work.BlockingCategoryNames = names
	debt, unmarshalErr := unmarshalCategoryDebt(debtJSON)
	if unmarshalErr != nil {
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrCorrupt, "parse semantic checkpoint frontier category debt", unmarshalErr,
		)
	}
	value.Work.BlockingCategoryDebt = debt
	presented, unmarshalErr := unmarshalStringArray(presentedJSON)
	if unmarshalErr != nil {
		return SemanticCheckpointFrontier{}, false, typedError(
			ErrCorrupt, "parse semantic checkpoint frontier presented categories", unmarshalErr,
		)
	}
	value.Work.PresentedCategoryNames = presented
	value.Work.AskedForCases = askedCases != 0
	value.Work.AskedForDocumentation = askedDocumentation != 0
	value.Work.AskedForCoverage = askedCoverage != 0
	value.Work.AskedForAdversarial = askedAdversarial != 0
	value.Work.AskedForMutation = askedMut != 0
	value.Work.AskedForFuzzTarget = askedFuzzTarget != 0
	value.Work.AskedForFuzzRepair = askedFuzzRepair != 0
	value.Work.AskedForProperty = askedProperty != 0
	return value, true, nil
}
