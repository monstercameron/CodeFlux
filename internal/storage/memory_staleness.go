// Package storage: staleness, compaction, and statement-level repair
// (MEM-061, §4.13).
//
// NEVER A PERIODIC SWEEP. A scheduled pass over the store is work proportional
// to store size, growing exactly as the store succeeds -- the subsystem would
// get more expensive the better it worked, which is the shape of a mechanism
// that eventually gets switched off. Everything here is driven by an event that
// already happens.
package storage

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryStalenessTrigger names an event that can make a memory stale.
//
// FOUR, and the list is closed. Each is something the system already observes,
// which is what makes the whole mechanism event-driven rather than scheduled: a
// fifth trigger nobody observes would need a sweep to detect, and that is the
// thing this design refuses.
type MemoryStalenessTrigger string

const (
	// StalenessRepositoryRevisionAdvanced: the repository moved past the
	// revision a memory is bound to.
	StalenessRepositoryRevisionAdvanced MemoryStalenessTrigger = "repository-revision-advanced"
	// StalenessBindingChanged: a toolchain or dependency binding a memory
	// depends on is no longer the one in use.
	StalenessBindingChanged MemoryStalenessTrigger = "binding-changed"
	// StalenessArtifactInvalidated: something this memory rests on was
	// refuted, which is the cascade's trigger read from the other direction.
	StalenessArtifactInvalidated MemoryStalenessTrigger = "artifact-invalidated"
	// StalenessDerivationRuleVersionBumped: the rule that produced a
	// projection changed, so the projection describes what the OLD rule would
	// have said.
	StalenessDerivationRuleVersionBumped MemoryStalenessTrigger = "derivation-rule-version-bumped"
)

// MemoryStalenessTriggers is the declared set.
func MemoryStalenessTriggers() []MemoryStalenessTrigger {
	return []MemoryStalenessTrigger{
		StalenessRepositoryRevisionAdvanced,
		StalenessBindingChanged,
		StalenessArtifactInvalidated,
		StalenessDerivationRuleVersionBumped,
	}
}

// IsValid reports whether the trigger is declared.
func (trigger MemoryStalenessTrigger) IsValid() bool {
	for _, declared := range MemoryStalenessTriggers() {
		if trigger == declared {
			return true
		}
	}
	return false
}

// MemoryCompactionTier names one way the store gets smaller or cheaper.
type MemoryCompactionTier string

const (
	// CompactionRetrievalExclusion is the only AUTOMATIC tier, and the one
	// that matters: a retired artifact drops out of retrieval through the
	// maturity predicate with no deletion at all.
	//
	// Retrieval cost is what a run actually pays. Bytes on disk are not, and a
	// tier that deletes rows to save a cost nobody was paying trades a real
	// risk -- losing evidence -- for an imaginary saving.
	CompactionRetrievalExclusion MemoryCompactionTier = "retrieval-exclusion"
	// CompactionContentTruncation drops the bulky fields of a retired artifact
	// while keeping its identity, lineage and tombstone. Manual.
	CompactionContentTruncation MemoryCompactionTier = "content-truncation"
	// CompactionRowDeletion removes the row. Manual, and last: it is the only
	// tier that destroys evidence, and §31 makes raw history immutable fact.
	CompactionRowDeletion MemoryCompactionTier = "row-deletion"
)

// IsAutomatic reports whether this tier happens without anybody deciding.
func (tier MemoryCompactionTier) IsAutomatic() bool {
	return tier == CompactionRetrievalExclusion
}

// MemoryRepairDecision is what a staleness check concluded about one
// projection.
type MemoryRepairDecision string

const (
	// RepairNotNeeded: every citation still names the current wording of the
	// row it rests on.
	RepairNotNeeded MemoryRepairDecision = "none"
	// RepairStatement: one or more cited rows MOVED and the citation set
	// itself is unchanged. Repair those statements in place, same artifact --
	// the projection still rests on the same sources, and re-deriving the
	// whole thing would mint a new identity for a claim that did not change.
	RepairStatement MemoryRepairDecision = "repair-statements"
	// RepairFullRederivation: the citation SET changed -- a source is gone, or
	// the projection would now cite different rows. The claim rests on
	// different evidence, so it is a different claim and needs a new identity.
	RepairFullRederivation MemoryRepairDecision = "re-derive"
)

// MemoryRepairPlan is the decision plus the statements it applies to.
type MemoryRepairPlan struct {
	Decision MemoryRepairDecision
	// StaleOrdinals names which statements moved, in ascending order. Empty
	// for every decision but RepairStatement.
	StaleOrdinals []int
	// Reason states why, in one phrase, so a reader of the record does not
	// have to re-derive the decision from the ordinals.
	Reason string
}

// PlanMemoryProjectionRepair reconciles §4.13 with Appendix A.8.
//
// The distinction is between a source that MOVED and a source set that
// CHANGED, and it is the whole of the design:
//
//   - One citation's hash moved and the rest hold: the projection still rests
//     on the same sources, so repair that statement and keep the artifact.
//     Quarantining here would destroy a correct projection because one cited
//     row was reworded.
//   - The citation set itself changed: the claim now rests on different
//     evidence, which makes it a different claim. Full re-derivation, new
//     identity.
//
// A projection with NO citations is not repairable and not broken: it predates
// the citation checker, so nothing recorded what it rests on. Reported as
// not-needed with a reason saying so, rather than as either failure.
func (repositories *Repositories) PlanMemoryProjectionRepair(
	ctx context.Context,
	projectionRevisionID domain.MemoryArtifactRevisionID,
) (MemoryRepairPlan, error) {
	if projectionRevisionID.IsZero() {
		return MemoryRepairPlan{}, errors.New("memory artifact revision ID must not be empty")
	}
	citations, err := repositories.ListStatementCitations(ctx, projectionRevisionID)
	if err != nil {
		return MemoryRepairPlan{}, err
	}
	if len(citations) == 0 {
		return MemoryRepairPlan{
			Decision: RepairNotNeeded,
			Reason:   "this projection predates the citation checker, so nothing recorded what it rests on",
		}, nil
	}
	// A cited revision that no longer exists is a changed SET, not a moved
	// row: the projection can no longer be built from what it named.
	for _, citation := range citations {
		if _, err := repositories.GetMemoryArtifactRevision(ctx, citation.CitedRevisionID); err != nil {
			if errors.Is(err, ErrNotFound) {
				return MemoryRepairPlan{
					Decision: RepairFullRederivation,
					Reason: fmt.Sprintf("statement %d cites a revision that no longer exists, so the claim rests on different evidence",
						citation.Ordinal),
				}, nil
			}
			return MemoryRepairPlan{}, err
		}
	}
	stale, err := repositories.supersededStatementCitations(ctx, citations)
	if err != nil {
		return MemoryRepairPlan{}, err
	}
	if len(stale) == 0 {
		return MemoryRepairPlan{
			Decision: RepairNotNeeded,
			Reason:   "every citation still names the current wording of the row it rests on",
		}, nil
	}
	return MemoryRepairPlan{
		Decision: RepairStatement, StaleOrdinals: stale,
		Reason: fmt.Sprintf("%d cited row(s) moved and the citation set is unchanged, so the projection rests on the same sources",
			len(stale)),
	}, nil
}

// MemoryStalenessNotice is one event's effect on one artifact.
type MemoryStalenessNotice struct {
	ArtifactID domain.MemoryArtifactID
	RevisionID domain.MemoryArtifactRevisionID
	Trigger    MemoryStalenessTrigger
	Plan       MemoryRepairPlan
}

// NoticeMemoryStalenessForRevisionAdvance is the first trigger, driven by an
// event the system already observes.
//
// Bounded by the artifacts bound to the OLD revision, not by the store: this is
// what "event-driven" buys. A sweep would examine every artifact in the project
// to find the same set.
func (repositories *Repositories) NoticeMemoryStalenessForRevisionAdvance(
	ctx context.Context,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	supersededRevision string,
) ([]MemoryStalenessNotice, error) {
	switch {
	case projectID.IsZero():
		return nil, errors.New("project ID must not be empty")
	case repositoryID.IsZero():
		return nil, errors.New("repository ID must not be empty")
	case supersededRevision == "":
		return nil, errors.New("a revision advance names the revision it moved past")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT revisions.artifact_id, revisions.id
		 FROM memory_artifact_revisions AS revisions
		 JOIN memory_artifacts AS artifacts ON artifacts.id = revisions.artifact_id
		 WHERE artifacts.project_id = ?
		   AND revisions.content_repository_id = ?
		   AND revisions.binding_known = 1
		   AND revisions.binding_exact_revision = ?
		   AND artifacts.deleted_at_unix_micros IS NULL
		   AND revisions.revision_number = (
		       SELECT MAX(revision_number) FROM memory_artifact_revisions AS latest
		       WHERE latest.artifact_id = revisions.artifact_id)
		 ORDER BY revisions.artifact_id`,
		projectID, repositoryID, supersededRevision,
	)
	if err != nil {
		return nil, classify("notice memory staleness for revision advance", err)
	}
	defer rows.Close()
	var notices []MemoryStalenessNotice
	for rows.Next() {
		var notice MemoryStalenessNotice
		if err := rows.Scan(&notice.ArtifactID, &notice.RevisionID); err != nil {
			return nil, classify("scan stale memory artifact", err)
		}
		notice.Trigger = StalenessRepositoryRevisionAdvanced
		notices = append(notices, notice)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("notice memory staleness for revision advance", err)
	}
	// The repair plan per notice, so a caller sees WHICH of the three answers
	// each artifact needs rather than a flat list of "something changed".
	for index := range notices {
		plan, err := repositories.PlanMemoryProjectionRepair(ctx, notices[index].RevisionID)
		if err != nil {
			return nil, err
		}
		notices[index].Plan = plan
	}
	return notices, nil
}

// supersededStatementCitations reports which statements rest on a wording the
// cited artifact has moved past.
//
// NOT StaleStatementCitations, which asks a different question. A citation
// names an exact REVISION and revisions are immutable, so a cited row's own
// hash can never change -- that check catches a citation that no longer
// RESOLVES. The staleness §4.13 is about is the cited artifact moving on: the
// projection still rests on real evidence, but on a superseded wording of it.
//
// This is what makes statement-level repair possible at all. Without it the
// only detectable state is "the citation broke", and the only response to that
// is re-derivation -- which is exactly the over-reaction MEM-061 exists to
// avoid.
func (repositories *Repositories) supersededStatementCitations(
	ctx context.Context,
	citations []MemoryStatementCitation,
) ([]int, error) {
	var superseded []int
	for _, citation := range citations {
		cited, err := repositories.GetMemoryArtifactRevision(ctx, citation.CitedRevisionID)
		if err != nil {
			return nil, err
		}
		latest, err := repositories.GetLatestMemoryArtifactRevision(ctx, cited.ArtifactID)
		if err != nil {
			return nil, err
		}
		if latest.RevisionID != citation.CitedRevisionID {
			superseded = append(superseded, citation.Ordinal)
		}
	}
	return superseded, nil
}
