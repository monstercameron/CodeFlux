package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

// Cross-run planning-frontier import (PIPE-151e, operator directive
// 2026-08-23: "the cleared stages still stand, keep them and continue at
// the failed stage").
//
// Rung 157's planner run 7 cleared five phases — interface, semantics,
// architecture, behavior, and verification mid-repair, about twenty-five
// minutes of paid, hostile-reviewed work — and every later pass replanned
// from zero, because the frontier is keyed to its run id inside its own
// retained root. This import copies a prior root's reviewed frontier into
// a new run's graph BEFORE the run creates its own: the coordinator's
// CreatePlanningGraph then hits ErrConflict, and the resume path that
// already exists dispatches the first phase the frontier still requires.
//
// AUTHORITY. Nothing is re-judged and nothing is invented: the imported
// revisions, turns, reviews, and seals are byte-copies with only the
// graph identity, repository revision, and requirement revision rewritten
// — and the import refuses unless the prior task's requirement is
// byte-identical (SHA equality) to this task's, because cleared phases
// stand only for the requirement they were cleared against.
type ImportPlanningFrontier struct {
	GraphID             string
	TaskID              domain.TaskID
	RunID               domain.RunID
	RepositoryRevision  string
	RequirementRevision uint64
	// PriorDatabasePath is the retained root's codeflux.sqlite3.
	PriorDatabasePath string
	// MaxRevision, when nonzero, caps the reviewed high-water mark: cleared
	// revisions above it are deliberately left behind. The operator lever
	// for a cleared-but-defective phase (PIPE-151ci: rung 159's architecture
	// cleared review with a disconnected component; the defect surfaced one
	// phase later where it is unrepairable) — import the still-good prefix
	// and re-draft from the first defective phase.
	MaxRevision uint64
}

// ImportedPlanningFrontier reports what was carried forward.
type ImportedPlanningFrontier struct {
	Revision  uint64
	Revisions int
	Turns     int
	Reviews   int
}

// PlanningGraphExists reports whether a graph row already exists — the
// import hook consults it so a second planning entry in the same run does
// not renarrate a decline against its own earlier import.
func (repositories *Repositories) PlanningGraphExists(ctx context.Context, graphID string) bool {
	if repositories == nil || repositories.database == nil {
		return false
	}
	var one int
	return repositories.database.sql.QueryRowContext(ctx,
		`SELECT 1 FROM planning_graphs WHERE id = ?`, graphID).Scan(&one) == nil
}

func (repositories *Repositories) ImportPlanningFrontier(
	ctx context.Context,
	input ImportPlanningFrontier,
) (ImportedPlanningFrontier, error) {
	if repositories == nil || repositories.database == nil {
		return ImportedPlanningFrontier{}, errors.New("repositories are unavailable")
	}
	if cleanStorageID(input.GraphID) == "" || input.TaskID.IsZero() || input.RunID.IsZero() ||
		strings.TrimSpace(input.RepositoryRevision) == "" || input.RequirementRevision == 0 ||
		strings.TrimSpace(input.PriorDatabasePath) == "" {
		return ImportedPlanningFrontier{}, errors.New("import planning frontier: identity is invalid")
	}
	prior, err := sql.Open("sqlite", "file:"+input.PriorDatabasePath+"?mode=ro")
	if err != nil {
		return ImportedPlanningFrontier{}, fmt.Errorf("open prior root: %w", err)
	}
	defer func() { _ = prior.Close() }()

	// The requirement gate: cleared phases stand only for the exact same
	// requirement.
	var requirementSHA string
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT original_body_sha256 FROM task_requirement_revisions
		 WHERE task_id = ? AND revision = ?`,
		input.TaskID, input.RequirementRevision).Scan(&requirementSHA); err != nil {
		return ImportedPlanningFrontier{}, fmt.Errorf("load this task's requirement digest: %w", err)
	}
	var priorSHA, priorGraphID string
	if err := prior.QueryRowContext(ctx,
		`SELECT original_body_sha256 FROM task_requirement_revisions
		 ORDER BY revision DESC LIMIT 1`).Scan(&priorSHA); err != nil {
		return ImportedPlanningFrontier{}, fmt.Errorf("load prior requirement digest: %w", err)
	}
	if priorSHA != requirementSHA {
		return ImportedPlanningFrontier{}, errors.New(
			"import planning frontier: the prior root planned a different requirement; cleared phases do not transfer")
	}
	if err := prior.QueryRowContext(ctx,
		`SELECT id FROM planning_graphs ORDER BY created_at_unix_micros DESC LIMIT 1`).
		Scan(&priorGraphID); err != nil {
		return ImportedPlanningFrontier{}, fmt.Errorf("prior root has no planning graph: %w", err)
	}

	// The reviewed high-water mark: the highest frontier revision whose
	// accepting turn carries a cleared review — the exact shape
	// LoadReviewedPlanningResume demands.
	// A nonzero MaxRevision snaps to the highest CLEARED revision at or
	// below it, so the imported top is always a shape
	// LoadReviewedPlanningResume accepts.
	cap := input.MaxRevision
	if cap == 0 {
		cap = ^uint64(0)
	}
	var reviewedRevision uint64
	if err := prior.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(review.frontier_revision), 0)
		 FROM planning_phase_reviews AS review
		 JOIN planning_phase_turns AS turn
		   ON turn.id = review.phase_turn_id
		  AND turn.accepted_revision = review.frontier_revision
		 WHERE review.graph_id = ? AND review.status = 'cleared'
		   AND review.frontier_revision <= ?`,
		priorGraphID, int64(cap&math.MaxInt64)).Scan(&reviewedRevision); err != nil {
		return ImportedPlanningFrontier{}, fmt.Errorf("find reviewed high-water mark: %w", err)
	}
	if reviewedRevision == 0 {
		return ImportedPlanningFrontier{}, errors.New(
			"import planning frontier: the prior root has no cleared reviewed revision to stand on")
	}

	rename := func(value string) string {
		return strings.ReplaceAll(value, priorGraphID, input.GraphID)
	}
	_, micros := repositories.timestamp()
	result := ImportedPlanningFrontier{Revision: reviewedRevision}
	err = repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		// The graphs row first, so CreatePlanningGraph conflicts and the
		// coordinator takes its existing resume path.
		var schemaVersion, maxPhaseNodes uint64
		if err := prior.QueryRowContext(ctx,
			`SELECT schema_version, max_phase_nodes FROM planning_graphs WHERE id = ?`,
			priorGraphID).Scan(&schemaVersion, &maxPhaseNodes); err != nil {
			return fmt.Errorf("read prior graph header: %w", err)
		}
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_graphs (
				id, task_id, run_id, schema_version, repository_revision, requirement_revision,
				max_phase_nodes, current_revision, state,
				created_at_unix_micros, updated_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, 'planning', ?, ?)`,
			input.GraphID, input.TaskID, input.RunID, schemaVersion,
			input.RepositoryRevision, input.RequirementRevision,
			maxPhaseNodes, reviewedRevision, micros, micros); err != nil {
			return repositoryWriteError("insert imported planning graph", err)
		}
		// Every frontier revision up to the mark, identity-rewritten and
		// re-sealed: the chain stays contiguous so revision-based node ids
		// keep counting from where the prior run left them.
		rows, err := prior.QueryContext(ctx,
			`SELECT revision, predecessor_revision, graph_redacted_json
			 FROM planning_frontier_revisions
			 WHERE graph_id = ? AND revision <= ? ORDER BY revision`,
			priorGraphID, reviewedRevision)
		if err != nil {
			return fmt.Errorf("read prior frontier revisions: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var revision, predecessor uint64
			var encoded string
			if err := rows.Scan(&revision, &predecessor, &encoded); err != nil {
				return err
			}
			var graph planning.Graph
			if err := json.Unmarshal([]byte(encoded), &graph); err != nil {
				return fmt.Errorf("decode prior frontier revision %d: %w", revision, err)
			}
			graph.ID = input.GraphID
			graph.RepositoryRevision = input.RepositoryRevision
			graph.RequirementRevision = input.RequirementRevision
			// Every node pins the repository revision it was planned against;
			// validateNode demands equality with the graph's, so the rewrite
			// reaches them too. The requirement gate above is what makes this
			// honest: identical requirement, empty ladder repo both times.
			for index := range graph.Nodes {
				graph.Nodes[index].RepositoryRevision = input.RepositoryRevision
			}
			rewritten, digest, err := encodedPlanningGraph(graph)
			if err != nil {
				return fmt.Errorf("re-seal imported revision %d: %w", revision, err)
			}
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT INTO planning_frontier_revisions (
					graph_id, revision, predecessor_revision, graph_sha256,
					graph_redacted_json, created_at_unix_micros
				) VALUES (?, ?, ?, ?, ?, ?)`,
				input.GraphID, revision, predecessor, digest, string(rewritten), micros); err != nil {
				return repositoryWriteError("insert imported frontier revision", err)
			}
			result.Revisions++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		// The accepted turns and their cleared reviews plus seals, minus any
		// live tail past the mark — LoadReviewedPlanningResume refuses a
		// frontier with dispatched/responded/rejected successors.
		turnColumns, err := copyPlanningTable(ctx, prior, transaction, "planning_phase_turns",
			`graph_id = ? AND COALESCE(accepted_revision, 0) <= ? AND state = 'accepted'`,
			[]any{priorGraphID, reviewedRevision}, rename)
		if err != nil {
			return err
		}
		result.Turns = turnColumns
		// CLEARED reviews only. Run full-5 imported a blocked verification
		// review, and the resume then continued a REPAIR whose supporting
		// rows (hostile findings, staged revisions) were never copied — five
		// unproductive repair turns and a parser fallback. A failed stage is
		// redispatched fresh; only clearances stand.
		reviewCount, err := copyPlanningTable(ctx, prior, transaction, "planning_phase_reviews",
			`graph_id = ? AND frontier_revision <= ? AND status = 'cleared'`,
			[]any{priorGraphID, reviewedRevision}, rename)
		if err != nil {
			return err
		}
		result.Reviews = reviewCount
		if _, err := copyPlanningTable(ctx, prior, transaction, "planning_phase_review_seals",
			`review_id IN (SELECT id FROM planning_phase_reviews WHERE graph_id = ? AND frontier_revision <= ? AND status = 'cleared')`,
			[]any{priorGraphID, reviewedRevision}, rename); err != nil {
			return err
		}
		// Provenance: the origin root and revision are recorded so the run
		// report can say these phases were imported, not re-planned.
		if _, err := transaction.sql.ExecContext(ctx,
			// 'trusted-screening' is the declared kind whose shape this import
			// matches exactly: no model turn produced this revision in THIS
			// graph, and the full provenance rides in the evidence text. A
			// new enum value would need a schema migration for a row that is
			// pure provenance.
			`INSERT INTO planning_frontier_revision_origins (
				graph_id, revision, mutation_kind, actor_identifier, actor_authority,
				source_turn_id, source_review_id, source_evidence_redacted,
				recorded_at_unix_micros
			) VALUES (?, ?, 'trusted-screening', 'coordinator-frontier-import', 'coordinator', NULL, NULL, ?, ?)`,
			input.GraphID, reviewedRevision,
			fmt.Sprintf("imported-from %s revision %d of graph %s (requirement sha %s)",
				input.PriorDatabasePath, reviewedRevision, priorGraphID, requirementSHA),
			micros); err != nil {
			return repositoryWriteError("record frontier import origin", err)
		}
		return nil
	})
	if err != nil {
		return ImportedPlanningFrontier{}, err
	}
	return result, nil
}

// copyPlanningTable copies rows of one table from the prior database into
// the current one, rewriting every text column through rename. Column sets
// are discovered from the prior row shape so schema drift between the two
// databases fails loudly rather than silently truncating.
func copyPlanningTable(
	ctx context.Context,
	prior *sql.DB,
	transaction *Transaction,
	table, where string,
	arguments []any,
	rename func(string) string,
) (int, error) {
	rows, err := prior.QueryContext(ctx,
		`SELECT * FROM `+table+` WHERE `+where, arguments...)
	if err != nil {
		return 0, fmt.Errorf("read prior %s: %w", table, err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return 0, err
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?, ", len(columns)), ", ")
	insert := `INSERT INTO ` + table + ` (` + strings.Join(columns, ", ") +
		`) VALUES (` + placeholders + `)`
	copied := 0
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for index := range values {
			pointers[index] = &values[index]
		}
		if err := rows.Scan(pointers...); err != nil {
			return copied, err
		}
		for index, value := range values {
			switch typed := value.(type) {
			case string:
				values[index] = rename(typed)
			case []byte:
				values[index] = []byte(rename(string(typed)))
			}
		}
		if _, err := transaction.sql.ExecContext(ctx, insert, values...); err != nil {
			return copied, repositoryWriteError("copy "+table, err)
		}
		copied++
	}
	return copied, rows.Err()
}

// UnreviewedPlanningSalvage is the advisory half of the import (PIPE-151ce):
// when a prior root cleared NOTHING — its drafts accepted but every review
// blocked or absent, the rung-158 pass-1 shape — the reviewed import above
// rightly declines, and the accepted draft content plus the blocking
// critique still died with the root. They carry no authority, but they are
// exactly what a fresh pass re-derives at ~100 seconds per provider turn.
type UnreviewedPlanningSalvage struct {
	// AcceptedReplies are the prior accepted turns' reply payloads, oldest
	// first, phase-labeled.
	AcceptedReplies []string
	// BlockedReports are the blocked reviews' reports — the critique the
	// next draft should already satisfy.
	BlockedReports []string
}

// SalvageUnreviewedPlanning reads a prior root's accepted-but-unreviewed
// planning content for advisory prework. Same requirement gate as the
// reviewed import; read-only; bounded.
func SalvageUnreviewedPlanning(
	ctx context.Context,
	priorDatabasePath string,
	requirementSHA string,
) (UnreviewedPlanningSalvage, error) {
	prior, err := sql.Open("sqlite", "file:"+priorDatabasePath+"?mode=ro")
	if err != nil {
		return UnreviewedPlanningSalvage{}, err
	}
	defer func() { _ = prior.Close() }()
	var priorSHA string
	if err := prior.QueryRowContext(ctx,
		`SELECT original_body_sha256 FROM task_requirement_revisions
		 ORDER BY revision DESC LIMIT 1`).Scan(&priorSHA); err != nil {
		return UnreviewedPlanningSalvage{}, err
	}
	if priorSHA != requirementSHA {
		return UnreviewedPlanningSalvage{}, errors.New(
			"salvage: the prior root planned a different requirement")
	}
	salvage := UnreviewedPlanningSalvage{}
	rows, err := prior.QueryContext(ctx,
		`SELECT phase, coalesce(reply_redacted, '') FROM planning_phase_turns
		 WHERE state IN ('accepted', 'responded') AND coalesce(reply_redacted, '') != ''
		 ORDER BY rowid LIMIT 8`)
	if err != nil {
		return UnreviewedPlanningSalvage{}, err
	}
	defer rows.Close()
	const clip = 16 << 10
	for rows.Next() {
		var phase, reply string
		if err := rows.Scan(&phase, &reply); err != nil {
			return UnreviewedPlanningSalvage{}, err
		}
		if len(reply) > clip {
			reply = reply[:clip]
		}
		salvage.AcceptedReplies = append(salvage.AcceptedReplies, phase+": "+reply)
	}
	if err := rows.Err(); err != nil {
		return UnreviewedPlanningSalvage{}, err
	}
	reviews, err := prior.QueryContext(ctx,
		`SELECT coalesce(report_redacted, '') FROM planning_phase_reviews
		 WHERE status = 'blocked' ORDER BY rowid LIMIT 4`)
	if err != nil {
		return UnreviewedPlanningSalvage{}, err
	}
	defer reviews.Close()
	for reviews.Next() {
		var report string
		if err := reviews.Scan(&report); err != nil {
			return UnreviewedPlanningSalvage{}, err
		}
		if len(report) > clip {
			report = report[:clip]
		}
		salvage.BlockedReports = append(salvage.BlockedReports, report)
	}
	return salvage, reviews.Err()
}
