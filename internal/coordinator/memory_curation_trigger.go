package coordinator

// The curation trigger (MEM-062, §X.5).
//
// The curation surface is a UI, and this subsystem's dominant failure mode is
// components with no caller -- a curation surface nobody opens is that failure
// one level up. An OPEN CONTRADICTION is by construction a question the system
// cannot answer alone, which is the definition of work for a person, so it is
// the right thing to put in front of one.
//
// NEVER SURFACE A ZERO. A line that is usually empty is a line nobody reads,
// and the moment it matters it gets skipped along with all the empty ones. So
// this returns the empty string when there is nothing to say, and a caller
// appends nothing rather than appending "0 open contradictions".

import (
	"context"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MemoryCurationBacklog is what a person is being asked to look at.
type MemoryCurationBacklog struct {
	// OpenContradictions is how many questions the system cannot settle.
	OpenContradictions int
	// SuspendedNegatives is how many prohibitions this run had to lift to
	// proceed (MEM-059). Surfaced beside contradictions because it is the same
	// kind of fact -- something the system could not resolve on its own -- and
	// because a lifted safety rule that nobody reviews is exactly the silent
	// drop the suspension mechanism exists to prevent.
	SuspendedNegatives int
}

// Empty reports whether there is nothing to say.
func (backlog MemoryCurationBacklog) Empty() bool {
	return backlog.OpenContradictions == 0 && backlog.SuspendedNegatives == 0
}

// Line renders the summary line, or the EMPTY STRING when there is nothing.
//
// The empty string rather than a "nothing to report" line: the whole value of
// this line is that its presence means something, and a line that appears every
// run stops carrying information after the second one.
func (backlog MemoryCurationBacklog) Line() string {
	switch {
	case backlog.Empty():
		return ""
	case backlog.SuspendedNegatives == 0:
		return fmt.Sprintf("Memory needs review: %s open.",
			memoryPluralise(backlog.OpenContradictions, "contradiction"))
	case backlog.OpenContradictions == 0:
		return fmt.Sprintf("Memory needs review: %s suspended for this run.",
			memoryPluralise(backlog.SuspendedNegatives, "prohibition"))
	default:
		return fmt.Sprintf("Memory needs review: %s open, %s suspended for this run.",
			memoryPluralise(backlog.OpenContradictions, "contradiction"),
			memoryPluralise(backlog.SuspendedNegatives, "prohibition"))
	}
}

func memoryPluralise(count int, noun string) string {
	if count == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", count, noun)
}

// MemoryCurationBacklogReader is the storage surface this reads.
type MemoryCurationBacklogReader interface {
	CountOpenContradictions(context.Context, domain.ProjectID) (int, error)
	ListSuspendedNegativesForEpisode(
		context.Context, domain.EpisodeID,
	) ([]storage.MemoryNegativeSuspension, error)
}

// ReadMemoryCurationBacklog counts what needs a person.
//
// A read failure yields an EMPTY backlog rather than an error: this is decorated
// onto a summary the run already produces, and a memory read must never be the
// reason a run cannot report its own result. The cost of the failure mode is
// one missing line, which is the same as the common case.
func ReadMemoryCurationBacklog(
	ctx context.Context,
	reader MemoryCurationBacklogReader,
	projectID domain.ProjectID,
	episodeID domain.EpisodeID,
) MemoryCurationBacklog {
	var backlog MemoryCurationBacklog
	if reader == nil || projectID.IsZero() {
		return backlog
	}
	if open, err := reader.CountOpenContradictions(ctx, projectID); err == nil {
		backlog.OpenContradictions = open
	}
	if !episodeID.IsZero() {
		if suspended, err := reader.ListSuspendedNegativesForEpisode(ctx, episodeID); err == nil {
			backlog.SuspendedNegatives = len(suspended)
		}
	}
	return backlog
}
