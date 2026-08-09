package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// ProjectLesson is one thing an earlier run in this project learned the hard
// way, ready to be put in front of the next one.
type ProjectLesson struct {
	Statement string
	Revision  domain.MemoryArtifactRevisionID
	Maturity  domain.MaturityState
	Evidence  []ProjectLessonEvidence
}

// ProjectLessonEvidence identifies the immutable workflow record offered as
// support for a lesson. Coordinator policy still has to verify that the named
// failure actually exists in that task's stage/tool logs.
type ProjectLessonEvidence struct {
	TaskID          domain.TaskID
	EvidenceType    string
	ContentHash     string
	SummaryRedacted string
}

// ListProjectLessons reads the live observation-hypothesis facts a project
// holds, newest first.
//
// This is the read half of the loop §31 describes and nothing performed. The
// write half existed — UpsertExtractedMemoryFact has worked since M21 — and
// the only production caller extracted build commands from an accepted review,
// which no run reaches, so every memory table in every run of this session was
// empty. Two different ladder rungs independently invented the same deadlock
// because nothing carried the first one's lesson to the second.
//
// Only live maturities are returned. A retired or invalidated fact is one the
// project decided against, and putting it back in front of a run would undo
// that decision silently.
func (repositories *Repositories) ListProjectLessons(
	ctx context.Context,
	projectID domain.ProjectID,
	limit int,
) ([]ProjectLesson, error) {
	if projectID.IsZero() {
		return nil, errors.New("project ID must not be empty")
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`WITH selected AS (
		 SELECT revision.id, revision.content_json, revision.maturity,
		        revision.revision_number
		   FROM memory_artifact_revisions AS revision
		   JOIN memory_artifacts AS artifact ON artifact.id = revision.artifact_id
		  WHERE artifact.project_id = ?
		    AND revision.kind = ?
		    AND revision.maturity IN ('candidate', 'validated', 'preferred-for-experiment')
		    AND NOT EXISTS (
		          SELECT 1 FROM memory_artifact_revisions AS newer
		           WHERE newer.supersedes_revision_id = revision.id
		        )
		  ORDER BY revision.revision_number DESC, revision.id DESC
		  LIMIT ?
		)
		SELECT selected.id, selected.content_json, selected.maturity,
		       evidence.task_id, evidence.evidence_type, evidence.content_hash,
		       evidence.summary_redacted
		  FROM selected
		  LEFT JOIN memory_artifact_supporting_evidence AS supporting
		    ON supporting.revision_id = selected.id
		  LEFT JOIN evidence ON evidence.id = supporting.evidence_id
		 ORDER BY selected.revision_number DESC, selected.id DESC,
		          evidence.created_at_unix_micros DESC`,
		projectID.String(),
		string(domain.MemoryArtifactKindObservationHypothesis),
		limit,
	)
	if err != nil {
		return nil, classify("list project lessons", err)
	}
	defer func() { _ = rows.Close() }()

	var lessons []ProjectLesson
	byRevision := map[string]int{}
	for rows.Next() {
		var revisionID, contentJSON, maturity string
		var taskRaw, evidenceType, contentHash, summary sql.NullString
		if err := rows.Scan(&revisionID, &contentJSON, &maturity, &taskRaw,
			&evidenceType, &contentHash, &summary); err != nil {
			return nil, classify("scan project lesson", err)
		}
		if index, seen := byRevision[revisionID]; seen {
			appendProjectLessonEvidence(&lessons[index], taskRaw, evidenceType, contentHash, summary)
			continue
		}
		var content domain.MemoryArtifactContent
		if err := json.Unmarshal([]byte(contentJSON), &content); err != nil {
			// A row this cannot read is skipped rather than failing the read.
			// Lessons are advisory: losing one costs the next run a hint, and
			// refusing them all would cost it every hint over one bad row.
			continue
		}
		if content.ObservationHypothesis == nil {
			continue
		}
		parsed, err := domain.ParseMemoryArtifactRevisionID(revisionID)
		if err != nil {
			continue
		}
		lessons = append(lessons, ProjectLesson{
			Statement: content.ObservationHypothesis.Statement,
			Revision:  parsed, Maturity: domain.MaturityState(maturity),
		})
		byRevision[revisionID] = len(lessons) - 1
		appendProjectLessonEvidence(&lessons[len(lessons)-1], taskRaw, evidenceType, contentHash, summary)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("read project lessons", err)
	}
	return lessons, nil
}

func appendProjectLessonEvidence(
	lesson *ProjectLesson,
	taskRaw, evidenceType, contentHash, summary sql.NullString,
) {
	if lesson == nil || !taskRaw.Valid {
		return
	}
	taskID, err := domain.ParseTaskID(taskRaw.String)
	if err != nil {
		return
	}
	lesson.Evidence = append(lesson.Evidence, ProjectLessonEvidence{
		TaskID: taskID, EvidenceType: evidenceType.String,
		ContentHash: contentHash.String, SummaryRedacted: summary.String,
	})
}

// HasFailedPipelineStage reports whether the workflow ledger itself contains
// the failure a lesson claims. A final pipeline stage row is one source. A
// send-back recorded while attempts are still converging is instead stored in
// episode_attempt_transitions (MEM-002), and is equally authoritative.
// Evidence metadata alone is not enough.
func (repositories *Repositories) HasFailedPipelineStage(
	ctx context.Context, taskID domain.TaskID, stageName string,
) (bool, error) {
	if taskID.IsZero() || strings.TrimSpace(stageName) == "" {
		return false, nil
	}
	var found int
	err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT EXISTS(
		 SELECT 1 FROM pipeline_stage_records
		  WHERE task_id = ? AND stage_name = ? AND state = 'failed'
		 UNION ALL
		 SELECT 1 FROM episode_attempt_transitions AS transition
		 JOIN episodes AS episode ON episode.id = transition.episode_id
		  WHERE episode.task_id = ? AND transition.gate = ?
		    AND transition.outcome != 'converged'
		 UNION ALL
		 SELECT 1 FROM episode_attempt_transitions AS transition
		 JOIN episodes AS episode ON episode.id = transition.episode_id
		 JOIN json_each(transition.progress_vector_json, '$.repair_categories') AS category
		  WHERE episode.task_id = ? AND category.value = ?
		    AND transition.outcome != 'converged'
		)`, taskID, stageName, taskID, stageName, taskID, stageName).Scan(&found)
	return found != 0, classify("audit lesson pipeline evidence", err)
}

// HasFailedToolResultContaining checks the persisted, redacted tool journal
// rather than trusting a memory's prose about what a tool returned.
func (repositories *Repositories) HasFailedToolResultContaining(
	ctx context.Context, taskID domain.TaskID, marker string,
) (bool, error) {
	if taskID.IsZero() || strings.TrimSpace(marker) == "" {
		return false, nil
	}
	var found int
	err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT EXISTS(
		 SELECT 1 FROM agent_tool_results AS result
		 JOIN agent_tool_requests AS request ON request.id = result.tool_request_id
		 WHERE request.task_id = ? AND result.state = 'failed'
		   AND instr(lower(result.result_redacted_json), lower(?)) > 0
		)`, taskID, marker).Scan(&found)
	return found != 0, classify("audit lesson tool evidence", err)
}
