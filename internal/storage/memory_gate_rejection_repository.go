// Package storage: reading back why the retrieval gate refused an artifact
// (MEM-039).
//
// Every rejection has carried a typed reason and a durable decision row since
// M21-072, and nothing has ever read one. "Nothing was eligible" and "five
// recipes exist and all failed the toolchain gate" are different answers to a
// person debugging why memory is not helping, and only the store could tell
// them apart.
//
// Grouped by reason rather than listed per decision: the question a reader has
// is "why does this never get used", and forty rows saying the same thing
// answer it worse than one row saying it forty times.
package storage

import (
	"context"
	"errors"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryGateRejectionGroup is one reason the retrieval gate refused an
// artifact, and how often.
type MemoryGateRejectionGroup struct {
	ReasonKind MemoryRetrievalDecisionReason
	Count      int
	// LatestAt is when the most recent refusal for this reason was decided.
	// Carried because a reason that stopped occurring after a toolchain
	// upgrade and one that fired this morning call for different responses,
	// and a count alone cannot tell them apart.
	LatestAt time.Time
	// LatestDetailRedacted is the most recent refusal's detail, already
	// redacted at write time. Empty when the decision carried none.
	LatestDetailRedacted string
}

// ListMemoryArtifactGateRejections reads why this artifact has been refused,
// grouped by reason, most frequent first.
//
// Artifact-scoped rather than revision-scoped, matching
// GetMemoryInfluenceHistory: a re-worded fact is the same claim, and a gate
// that refused revision 2 for the reason it refused revision 1 refused the
// same claim twice.
//
// Bounded by construction -- reason_kind is a closed CHECK, so the result can
// never carry more rows than the vocabulary has values.
func (repositories *Repositories) ListMemoryArtifactGateRejections(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) ([]MemoryGateRejectionGroup, error) {
	if artifactID.IsZero() {
		return nil, errors.New("memory artifact ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT decisions.reason_kind,
		        COUNT(*),
		        MAX(decisions.decided_at_unix_micros)
		 FROM memory_retrieval_decisions AS decisions
		 JOIN memory_retrieval_candidates AS candidates ON candidates.id = decisions.candidate_id
		 JOIN memory_artifact_revisions AS revisions ON revisions.id = candidates.revision_id
		 WHERE revisions.artifact_id = ? AND decisions.decision = 'rejected'
		 GROUP BY decisions.reason_kind
		 ORDER BY COUNT(*) DESC, decisions.reason_kind`,
		artifactID,
	)
	if err != nil {
		return nil, classify("list memory artifact gate rejections", err)
	}
	defer rows.Close()
	var groups []MemoryGateRejectionGroup
	for rows.Next() {
		var (
			group  MemoryGateRejectionGroup
			micros int64
		)
		if err := rows.Scan(&group.ReasonKind, &group.Count, &micros); err != nil {
			return nil, classify("scan memory artifact gate rejection", err)
		}
		group.LatestAt = time.UnixMicro(micros).UTC()
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list memory artifact gate rejections", err)
	}
	// The detail is fetched per group rather than in the aggregate, because
	// SQLite's bare-column-with-MAX behaviour is a documented quirk rather than
	// a guarantee, and a detail line attributed to the wrong decision is worse
	// than none: a reader would act on it.
	for index := range groups {
		detail, err := repositories.latestGateRejectionDetail(ctx, artifactID, groups[index].ReasonKind)
		if err != nil {
			return nil, err
		}
		groups[index].LatestDetailRedacted = detail
	}
	return groups, nil
}

func (repositories *Repositories) latestGateRejectionDetail(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	reason MemoryRetrievalDecisionReason,
) (string, error) {
	var detail *string
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT decisions.reason_detail_redacted
		 FROM memory_retrieval_decisions AS decisions
		 JOIN memory_retrieval_candidates AS candidates ON candidates.id = decisions.candidate_id
		 JOIN memory_artifact_revisions AS revisions ON revisions.id = candidates.revision_id
		 WHERE revisions.artifact_id = ? AND decisions.decision = 'rejected'
		   AND decisions.reason_kind = ?
		 ORDER BY decisions.decided_at_unix_micros DESC, decisions.id DESC
		 LIMIT 1`,
		artifactID, reason,
	).Scan(&detail)
	if err != nil {
		return "", classify("read latest gate rejection detail", err)
	}
	if detail == nil {
		return "", nil
	}
	return *detail, nil
}
