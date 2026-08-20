// Package storage: the neg-neg deadlock (MEM-059, §4.11c).
//
// Two prohibitions are usually independent and harmless, which is why
// ClassifyMemoryCollision files nothing for a neg-neg pair. They become a
// problem only when JOINTLY EXHAUSTIVE -- every available action prohibited by
// some applicable negative -- and no pairwise check can see that. Exhaustion is
// a property of the whole set against the run's option space, so it is detected
// from run BEHAVIOUR instead.
//
// The rule that shapes everything here: NEVER SILENTLY DROP A PROHIBITION TO
// MAKE PROGRESS. That is the failure where a safety memory quietly stops
// applying and nobody notices. So the escape is a recorded suspension, scoped
// to one episode, naming which prohibition stopped applying and why.
package storage

import (
	"context"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// DefaultNegativeDeadlockThreshold is k: how many consecutive attempts on one
// collision key, each rejected by a DIFFERENT negative, count as exhaustion.
//
// Three. Two is a coincidence -- a run can easily hit two prohibitions in a row
// and still have options left. Three consecutive attempts each blocked by a
// different prohibition on one subject is the shape of a set with no legal
// answer, and waiting for four spends another whole attempt to learn nothing
// new.
const DefaultNegativeDeadlockThreshold = 3

// NegativeRejection is one attempt that a prohibition blocked.
type NegativeRejection struct {
	// CollisionKey is the subject the attempt was about. Consecutive
	// rejections only count together when they are about ONE subject: three
	// prohibitions on three different questions is a busy run, not a deadlock.
	CollisionKey string
	// ArtifactID is the prohibition that blocked this attempt.
	ArtifactID domain.MemoryArtifactID
}

// NegativeDeadlock is a detected exhaustion and the prohibitions to suspend.
type NegativeDeadlock struct {
	Detected     bool
	CollisionKey string
	// Suspend names the prohibitions to lift for this run, NEWEST FIRST.
	//
	// Newest rather than weakest: an older prohibition has survived more runs
	// without being contradicted, so suspending it is the more dangerous
	// choice. Recency is the only ordering available that does not require
	// judging which safety rule matters least.
	Suspend []domain.MemoryArtifactID
	Trigger NegativeSuspensionTrigger
}

// NegativeSuspensionTrigger names the mechanical proxy that detected the
// deadlock. Closed vocabulary: an unnamed trigger would let a caller suspend a
// prohibition for a reason nobody declared.
type NegativeSuspensionTrigger string

const (
	// SuspensionTriggerConsecutiveRejections: k consecutive attempts on one
	// collision key, each rejected by a different negative.
	SuspensionTriggerConsecutiveRejections NegativeSuspensionTrigger = "consecutive-distinct-rejections"
	// SuspensionTriggerAgentReported: the agent said explicitly that every
	// option it can see is prohibited.
	SuspensionTriggerAgentReported NegativeSuspensionTrigger = "agent-reported-exhaustion"
)

// IsValid reports whether the trigger is declared.
func (trigger NegativeSuspensionTrigger) IsValid() bool {
	return trigger == SuspensionTriggerConsecutiveRejections ||
		trigger == SuspensionTriggerAgentReported
}

// DetectNegativeDeadlock applies the consecutive-rejections proxy.
//
// rejections are in attempt order, oldest first. The window must be CONSECUTIVE
// and each rejection in it must name a DIFFERENT prohibition: the same
// prohibition blocking three attempts is one rule the run keeps hitting, which
// is the system working, not a deadlock.
func DetectNegativeDeadlock(rejections []NegativeRejection, threshold int) NegativeDeadlock {
	if threshold <= 0 {
		threshold = DefaultNegativeDeadlockThreshold
	}
	if len(rejections) < threshold {
		return NegativeDeadlock{}
	}
	// Walk backwards from the most recent attempt: a deadlock is a fact about
	// where the run is NOW, and an older window that the run already escaped
	// is not one.
	window := rejections[len(rejections)-threshold:]
	key := window[0].CollisionKey
	if strings.TrimSpace(key) == "" {
		return NegativeDeadlock{}
	}
	distinct := map[domain.MemoryArtifactID]bool{}
	for _, rejection := range window {
		if rejection.CollisionKey != key || rejection.ArtifactID.IsZero() {
			return NegativeDeadlock{}
		}
		distinct[rejection.ArtifactID] = true
	}
	if len(distinct) != threshold {
		return NegativeDeadlock{}
	}
	// Newest first, which is the order the window already carries reversed.
	suspend := make([]domain.MemoryArtifactID, 0, threshold)
	for index := len(window) - 1; index >= 0; index-- {
		suspend = append(suspend, window[index].ArtifactID)
	}
	return NegativeDeadlock{
		Detected: true, CollisionKey: key, Suspend: suspend,
		Trigger: SuspensionTriggerConsecutiveRejections,
	}
}

// SuspendNegativeForRun declares one recorded suspension.
type SuspendNegativeForRun struct {
	ID             string
	ProjectID      domain.ProjectID
	EpisodeID      domain.EpisodeID
	ArtifactID     domain.MemoryArtifactID
	CollisionKey   string
	Trigger        NegativeSuspensionTrigger
	ReasonRedacted string
}

// SuspendNegativeForRun records that one prohibition stopped applying to one
// episode, and why.
//
// The reason is REQUIRED and unbounded-by-default is refused: a suspension
// without a stated reason is exactly the silent drop this mechanism exists to
// prevent, wearing a row.
func (repositories *Repositories) SuspendNegativeForRun(
	ctx context.Context,
	input SuspendNegativeForRun,
) error {
	switch {
	case strings.TrimSpace(input.ID) == "":
		return errors.New("suspension ID must not be empty")
	case input.ProjectID.IsZero():
		return errors.New("project ID must not be empty")
	case input.EpisodeID.IsZero():
		return errors.New("episode ID must not be empty")
	case input.ArtifactID.IsZero():
		return errors.New("memory artifact ID must not be empty")
	case strings.TrimSpace(input.CollisionKey) == "":
		return errors.New("a suspension names the subject the deadlock was on")
	case !input.Trigger.IsValid():
		return errors.New("negative suspension trigger is not declared")
	case strings.TrimSpace(input.ReasonRedacted) == "":
		return errors.New("a suspended prohibition must record why it stopped applying")
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_negative_suspensions
		 (id, project_id, episode_id, artifact_id, collision_key, trigger,
		  reason_redacted, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(episode_id, artifact_id) DO NOTHING`,
		input.ID, input.ProjectID, input.EpisodeID, input.ArtifactID,
		input.CollisionKey, string(input.Trigger), input.ReasonRedacted, micros,
	)
	return classify("suspend negative for run", err)
}

// MemoryNegativeSuspension is one recorded suspension.
type MemoryNegativeSuspension struct {
	ArtifactID     domain.MemoryArtifactID
	CollisionKey   string
	Trigger        NegativeSuspensionTrigger
	ReasonRedacted string
}

// ListSuspendedNegativesForEpisode reads what this run had lifted.
//
// The retrieval path reads it to skip those prohibitions, and the run report
// reads it to SURFACE them: a run that proceeded because a safety rule was
// lifted must say so, or the suspension is a silent drop with extra steps.
func (repositories *Repositories) ListSuspendedNegativesForEpisode(
	ctx context.Context,
	episodeID domain.EpisodeID,
) ([]MemoryNegativeSuspension, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT artifact_id, collision_key, trigger, reason_redacted
		 FROM memory_negative_suspensions
		 WHERE episode_id = ?
		 ORDER BY recorded_at_unix_micros, artifact_id`,
		episodeID,
	)
	if err != nil {
		return nil, classify("list suspended negatives", err)
	}
	defer rows.Close()
	var suspensions []MemoryNegativeSuspension
	for rows.Next() {
		var suspension MemoryNegativeSuspension
		if err := rows.Scan(&suspension.ArtifactID, &suspension.CollisionKey,
			&suspension.Trigger, &suspension.ReasonRedacted); err != nil {
			return nil, classify("scan suspended negative", err)
		}
		suspensions = append(suspensions, suspension)
	}
	return suspensions, classify("list suspended negatives", rows.Err())
}
