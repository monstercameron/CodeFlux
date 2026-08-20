// Package coordinator: turning a repeated rejection into a question (MEM-041).
//
// The influence report has always recorded WHY an agent rejected a memory, and
// nothing has ever read the text. That text is the cheapest truth signal in the
// subsystem and it arrives through an effectiveness channel:
//
//   - rejections with VARIED reasons say "this did not help here", which is
//     about fit. Ranking already demotes on it (memory_ranking.go) and nothing
//     more should happen.
//   - the SAME reason repeatedly says "this is wrong, and here is why". That is
//     a claim about the memory's truth, and truth failures are not settled by
//     ranking -- they are settled by a person or an oracle.
//
// Only consistency separates the two, which is why the justification text is
// stored and read rather than just the enum.
package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// memoryRejectionPatternThreshold is how many agreeing rejections make a claim.
//
// Three, not one: a single rejection is trivially consistent with itself, and
// acting on it would make the curation queue a transcript of whatever the last
// run happened to think. Three separate runs reaching the same stated
// conclusion is a pattern a person should look at.
//
// A settings value in all but name; recorded here so a later measurement has
// one place to argue with.
const memoryRejectionPatternThreshold = 3

// openRejectionPatternContradiction files a contradiction when an artifact has
// been rejected repeatedly for the same stated reason (MEM-041).
//
// Best-effort and idempotent. Best-effort because a failure to notice must
// never fail a run; idempotent because this is evaluated after every episode
// that rejected the artifact, so without a deterministic key one complaint
// would file one row per run and the queue would be unusable.
//
// The key is the normalised reason itself: the same complaint is one question
// however many times it is repeated, while a DIFFERENT consistent complaint
// later is a genuinely new question and gets its own row.
func (execution *AgentExecution) openRejectionPatternContradiction(
	ctx context.Context,
	projectID domain.ProjectID,
	artifactID domain.MemoryArtifactID,
) {
	if execution == nil || execution.repositories == nil || projectID.IsZero() || artifactID.IsZero() {
		return
	}
	history, err := execution.repositories.GetMemoryInfluenceHistory(ctx, artifactID)
	if err != nil || !history.RejectionPatternReached(memoryRejectionPatternThreshold) {
		return
	}
	// Derived, not random: the ID and the idempotency key have to agree about
	// what makes this complaint the same complaint, or a retry would insert a
	// second row that the UNIQUE(subject, key) then refuses, turning an
	// idempotent no-op into an error.
	key := "rejection-pattern:" + history.ConsistentRejectionReason
	digest := sha256.Sum256([]byte(artifactID.String() + "" + key))
	_, _ = execution.repositories.OpenMemoryContradiction(ctx, storage.OpenMemoryContradiction{
		ID:                "contradiction-" + hex.EncodeToString(digest[:16]),
		ProjectID:         projectID,
		Kind:              storage.ContradictionRejectionPattern,
		SubjectArtifactID: artifactID,
		DetailRedacted: fmt.Sprintf(
			"rejected %d times, every time for the same stated reason: %s",
			history.Rejected, history.ConsistentRejectionReason,
		),
		IdempotencyKey: key,
	})
}
