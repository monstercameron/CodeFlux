// Package storage: reading back what runs actually did with the memory they
// were shown (MEM-041).
//
// RecordEpisodeMemoryInfluence has written a disposition for every presented
// candidate since MEM-004a -- used, adapted, or rejected, with a justification
// -- and ListEpisodeMemoryInfluence and ListTaskMemoryInfluence have been the
// only readers, neither of which has a production consumer. The system asks the
// agent what it thought of every memory it was shown, stores the answer
// durably, and acts on none of it.
//
// This file is the artifact-scoped read the ranker and the contradiction path
// need. It computes no verdict of its own: it counts what was recorded, and
// reports whether the rejections agree with each other.
package storage

import (
	"context"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
)

// MemoryInfluenceHistory is what runs did with one artifact, across every
// episode that saw it.
type MemoryInfluenceHistory struct {
	Used     int
	Adapted  int
	Rejected int
	// ConsistentRejectionReason is the normalised justification given for
	// EVERY rejection, when there was at least one rejection and they all
	// agreed. Empty when there were no rejections, or when they disagreed.
	//
	// The distinction is the whole point (MEM-041). Rejections with varied
	// reasons say "this did not help here", which is an effectiveness signal
	// and justifies ranking down. The SAME reason repeatedly says "this is
	// wrong, and here is why", which is a truth signal arriving through an
	// effectiveness channel and justifies opening a question.
	ConsistentRejectionReason string
}

// Presented returns how many dispositions were recorded at all.
func (value MemoryInfluenceHistory) Presented() int {
	return value.Used + value.Adapted + value.Rejected
}

// Helped reports whether any run used or adapted this artifact.
func (value MemoryInfluenceHistory) Helped() bool {
	return value.Used+value.Adapted > 0
}

// RejectionPatternReached reports whether the rejections are both consistent
// and numerous enough to be a claim about the memory rather than noise.
//
// Consistency alone is not enough: one rejection is trivially "consistent" with
// itself, and acting on a single agent's single opinion would make the queue a
// transcript of whatever the last run happened to think.
func (value MemoryInfluenceHistory) RejectionPatternReached(threshold int) bool {
	return threshold > 0 && value.Rejected >= threshold && value.ConsistentRejectionReason != ""
}

// GetMemoryInfluenceHistory reads every recorded disposition for one memory
// artifact, across all of its revisions and every episode that saw them.
//
// Artifact-scoped rather than revision-scoped on purpose: a re-worded fact is
// the same claim, and a run rejecting revision 2 for the reason it rejected
// revision 1 is the same complaint twice, not two unrelated ones.
func (repositories *Repositories) GetMemoryInfluenceHistory(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (MemoryInfluenceHistory, error) {
	if artifactID.IsZero() {
		return MemoryInfluenceHistory{}, errors.New("memory artifact ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT events.action, events.justification_redacted
		 FROM episode_memory_influence_events AS events
		 JOIN memory_retrieval_candidates AS candidates ON candidates.id = events.candidate_id
		 JOIN memory_artifact_revisions AS revisions ON revisions.id = candidates.revision_id
		 WHERE revisions.artifact_id = ?
		 ORDER BY events.recorded_at_unix_micros, events.id`,
		artifactID,
	)
	if err != nil {
		return MemoryInfluenceHistory{}, classify("read memory influence history", err)
	}
	defer rows.Close()

	var (
		history    MemoryInfluenceHistory
		reasons    []string
		scanAction string
		scanReason string
	)
	for rows.Next() {
		if err := rows.Scan(&scanAction, &scanReason); err != nil {
			return MemoryInfluenceHistory{}, classify("scan memory influence history", err)
		}
		switch retrievalgate.AgentInfluenceAction(scanAction) {
		case retrievalgate.AgentInfluenceActionUsed:
			history.Used++
		case retrievalgate.AgentInfluenceActionAdapted:
			history.Adapted++
		case retrievalgate.AgentInfluenceActionRejected:
			history.Rejected++
			reasons = append(reasons, NormaliseRejectionReason(scanReason))
		}
	}
	if err := rows.Err(); err != nil {
		return MemoryInfluenceHistory{}, classify("read memory influence history", err)
	}
	history.ConsistentRejectionReason = consistentReason(reasons)
	return history, nil
}

// NormaliseRejectionReason reduces a free-text justification to the form
// consistency is judged on.
//
// Exported and deliberately crude: lowercase, collapse internal whitespace,
// trim. It is not trying to understand the reason, only to stop "Not
// applicable." and "not  applicable" from reading as two different complaints.
//
// The crudeness is the honest part. Anything smarter would be a model deciding
// whether two rejections agree, which is a judgement dressed as a
// normalisation -- and this value feeds a decision to open a question about a
// memory's truth.
func NormaliseRejectionReason(raw string) string {
	return strings.ToLower(strings.Join(strings.Fields(raw), " "))
}

// consistentReason returns the single reason shared by every rejection, or
// empty when they disagree or there were none.
func consistentReason(reasons []string) string {
	if len(reasons) == 0 {
		return ""
	}
	first := reasons[0]
	if first == "" {
		// An unexplained rejection cannot corroborate anything: it is a
		// disposition without a claim, and treating a blank as agreement would
		// let a run of silent rejections read as a repeated argument.
		return ""
	}
	for _, reason := range reasons[1:] {
		if reason != first {
			return ""
		}
	}
	return first
}
