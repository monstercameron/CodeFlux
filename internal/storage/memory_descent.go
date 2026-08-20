// Package storage: in-run descent, the mid-run half of retrieval (MEM-072,
// §4.8, §8.2 ③).
//
// RunPreWorkGate runs once, at forecast time. Everything after it -- the
// attempt loop, the send-backs, the repair rounds -- had no way to ask memory
// for anything, so a run that discovered mid-way that it needed the explicit
// form of something it had been shown compressed simply did without.
//
// DESCENT IS PER-ARTIFACT, PER-LEVEL, PER-GATE. Never a whole-context drop: a
// blanket descent multiplies cost across items that were fine, and destroys the
// attribution of which item actually helped -- the same attribution the
// drill-through metric and entry-depth calibration are built from.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryDescentTrigger names what asked for a descent.
//
// Five. The last two arrived with MEM-068, and the earlier note here -- that
// guessing at their shape would bake something into the data later analysis
// could not undo -- was right about the THRESHOLDS and wrong about the
// CONDITIONS. Whether an artifact has an open contradiction, and whether a
// request carries the fields a predicate requires, are both decidable from the
// store today; only the rates at which those should force a descent need the
// distribution. So the conditions ship (memory_descent_triggers.go) with their
// thresholds marked DeclaredNotFitted, and the distribution reader that will
// fit them ships beside them.
type MemoryDescentTrigger string

const (
	// DescentTriggeredByGateFailure: a gate rejected the work, and the memory
	// indexed under that gate may have more to say in its explicit form.
	DescentTriggeredByGateFailure MemoryDescentTrigger = "gate-failure"
	// DescentTriggeredByAgentRequest: the run asked. Admissible because asking
	// costs the run its own budget and the request is recorded.
	DescentTriggeredByAgentRequest MemoryDescentTrigger = "agent-request"
	// DescentTriggeredByStaleness: the artifact's binding moved under the run.
	DescentTriggeredByStaleness MemoryDescentTrigger = "staleness"
	// DescentTriggeredByContradiction: the artifact has an open contradiction,
	// so its compressed form states a claim without the dispute under way about
	// it (MEM-068).
	DescentTriggeredByContradiction MemoryDescentTrigger = "contradiction"
	// DescentTriggeredByUnderspecified: the request does not carry the fields
	// the artifact's applicability predicate needs, so whether it applies is
	// unknown rather than assumed (MEM-068).
	DescentTriggeredByUnderspecified MemoryDescentTrigger = "underspecified"
)

// AllMemoryDescentTriggers is every declared trigger.
//
// One list, for MEM-051's reason: the vocabulary is a closed CHECK in the
// schema and a switch here, and the distribution reader needs to emit a row for
// every trigger including the ones that never fire.
func AllMemoryDescentTriggers() []MemoryDescentTrigger {
	return []MemoryDescentTrigger{
		DescentTriggeredByGateFailure,
		DescentTriggeredByAgentRequest,
		DescentTriggeredByStaleness,
		DescentTriggeredByContradiction,
		DescentTriggeredByUnderspecified,
	}
}

// IsValid reports whether the trigger is declared.
func (trigger MemoryDescentTrigger) IsValid() bool {
	for _, declared := range AllMemoryDescentTriggers() {
		if trigger == declared {
			return true
		}
	}
	return false
}

// MemoryDescentStop names why a descent was refused.
type MemoryDescentStop string

const (
	// DescentStoppedAtFloor: level 1 is the deterministic-extraction layer and
	// there is nothing below it.
	DescentStoppedAtFloor MemoryDescentStop = "already-at-floor"
	// DescentStoppedByCostBudget and DescentStoppedByCountBudget are the two
	// halves of TraversalBudget, kept apart because "this run has spent its
	// tokens" and "this run has descended enough times" call for different
	// responses.
	DescentStoppedByCostBudget  MemoryDescentStop = "budget-cost"
	DescentStoppedByCountBudget MemoryDescentStop = "budget-count"
	// DescentStoppedAlreadyDescended: this artifact already went down at this
	// level in this attempt. The skip-descent check.
	DescentStoppedAlreadyDescended MemoryDescentStop = "already-descended"
	// DescentStoppedNotPresented: the run is asking to descend into something
	// it was never shown, which is a request about material it cannot have
	// noticed a gap in.
	DescentStoppedNotPresented MemoryDescentStop = "not-presented"
)

// MemoryDescentFloorLevel is where descent stops.
//
// One. L1 is deterministic extraction over evidence -- the layer that is not a
// projection of anything -- so there is nothing below it to descend into.
const MemoryDescentFloorLevel = 1

// MaximumDescentsPerAttempt bounds how many descents one attempt may perform.
//
// Four. Each descent replaces a compressed artifact with an explicit one, so
// the cost is bounded by what it displaces rather than added on top -- but an
// unbounded count would let one attempt spend its whole window re-reading
// memory instead of doing the work.
const MaximumDescentsPerAttempt = 4

// MemoryDescentRequest is one per-artifact, per-level, per-gate ask.
type MemoryDescentRequest struct {
	Episode           Episode
	AttemptNumber     int
	GateName          string
	RevisionID        domain.MemoryArtifactRevisionID
	FromLevel         int
	Trigger           MemoryDescentTrigger
	RoutingKey        string
	ProjectionVersion string
	CostMicros        int64
	// Presented says whether this artifact was actually shown to this attempt.
	// Supplied by the caller rather than read here, because the caller is the
	// only thing that knows what it put in the prompt.
	Presented bool
}

// MemoryDescentDecision is what the budget and the guards concluded.
type MemoryDescentDecision struct {
	Granted bool
	ToLevel int
	Stop    MemoryDescentStop
}

// GrantMemoryDescent decides one descent and records it, granted or not.
//
// RECORDED EITHER WAY, and that is the whole reason this table exists: the
// drill-through metric is the ratio of descents performed to descents wanted,
// and a refusal nobody wrote down makes the denominator invisible. A system
// that only recorded granted descents would report a perfect drill-through rate
// for a run whose every request was refused.
func (repositories *Repositories) GrantMemoryDescent(
	ctx context.Context,
	request MemoryDescentRequest,
) (MemoryDescentDecision, error) {
	switch {
	case request.Episode.ID.IsZero():
		return MemoryDescentDecision{}, errors.New("a descent must name its episode")
	case request.AttemptNumber < 1:
		return MemoryDescentDecision{}, errors.New("a descent must name its attempt")
	case request.RevisionID.IsZero():
		return MemoryDescentDecision{}, errors.New("a descent must name the artifact it descends into")
	case !request.Trigger.IsValid():
		return MemoryDescentDecision{}, errors.New("memory descent trigger is not declared")
	case strings.TrimSpace(request.GateName) == "":
		return MemoryDescentDecision{}, errors.New("a descent must name the gate it was triggered under")
	case strings.TrimSpace(request.RoutingKey) == "":
		return MemoryDescentDecision{}, errors.New("a descent must name its routing key, or it calibrates nothing")
	case strings.TrimSpace(request.ProjectionVersion) == "":
		return MemoryDescentDecision{}, errors.New("a descent must name its projection version")
	case request.FromLevel < MemoryDescentFloorLevel:
		return MemoryDescentDecision{}, errors.New("a descent must start at or above the floor")
	}
	decision := MemoryDescentDecision{ToLevel: request.FromLevel - 1}
	switch {
	case !request.Presented:
		decision.Stop = DescentStoppedNotPresented
	case request.FromLevel <= MemoryDescentFloorLevel:
		decision.Stop = DescentStoppedAtFloor
	default:
		performed, err := repositories.CountAttemptDescents(ctx, request.Episode.ID, request.AttemptNumber)
		if err != nil {
			return MemoryDescentDecision{}, err
		}
		if performed >= MaximumDescentsPerAttempt {
			decision.Stop = DescentStoppedByCountBudget
		} else {
			decision.Granted = true
		}
	}
	if !decision.Granted {
		decision.ToLevel = request.FromLevel
	}
	if err := repositories.recordMemoryDescent(ctx, request, decision); err != nil {
		return MemoryDescentDecision{}, err
	}
	return decision, nil
}

func (repositories *Repositories) recordMemoryDescent(
	ctx context.Context,
	request MemoryDescentRequest,
	decision MemoryDescentDecision,
) error {
	granted := 0
	var stop any
	if decision.Granted {
		granted = 1
	} else {
		stop = string(decision.Stop)
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_descent_events
		 (episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
		  to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
		  projection_version, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(episode_id, attempt_number, artifact_revision_id, from_level) DO NOTHING`,
		request.Episode.ID, request.AttemptNumber, request.GateName, request.RevisionID,
		request.FromLevel, decision.ToLevel, string(request.Trigger), granted, stop,
		request.CostMicros, request.RoutingKey, request.ProjectionVersion, micros,
	)
	return classify("record memory descent", err)
}

// CountAttemptDescents counts the descents this attempt actually PERFORMED.
//
// Granted only. Counting refusals against the budget would let a run exhaust
// its allowance by asking for things it was never given.
func (repositories *Repositories) CountAttemptDescents(
	ctx context.Context,
	episodeID domain.EpisodeID,
	attemptNumber int,
) (int, error) {
	var count int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_descent_events
		 WHERE episode_id = ? AND attempt_number = ? AND granted = 1`,
		episodeID, attemptNumber,
	).Scan(&count)
	if err != nil {
		return 0, classify("count attempt descents", err)
	}
	return count, nil
}

// MemoryDrillThroughRate is the calibration entry depth reads.
//
// Known is separate from the percentage for MEM-064's reason: a rate over no
// descents is absent, not zero, and reading it as zero would push exactly the
// families nobody has descended in toward the compressed end.
type MemoryDrillThroughRate struct {
	Known    bool
	Percent  int
	Granted  int
	Requests int
}

// MinimumDescentsForDrillThroughRate is the sample below which the rate is
// reported as absent.
const MinimumDescentsForDrillThroughRate = 10

// DrillThroughRateForRoutingKey reads how often descents in this family were
// actually performed.
func (repositories *Repositories) DrillThroughRateForRoutingKey(
	ctx context.Context,
	routingKey string,
	projectionVersion string,
) (MemoryDrillThroughRate, error) {
	if strings.TrimSpace(routingKey) == "" || strings.TrimSpace(projectionVersion) == "" {
		return MemoryDrillThroughRate{}, errors.New("a drill-through rate is per routing key and projection version")
	}
	var rate MemoryDrillThroughRate
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*), COALESCE(SUM(granted), 0)
		 FROM memory_descent_events
		 WHERE routing_key = ? AND projection_version = ?`,
		routingKey, projectionVersion,
	).Scan(&rate.Requests, &rate.Granted)
	if err != nil {
		return MemoryDrillThroughRate{}, classify("read drill-through rate", err)
	}
	if rate.Requests < MinimumDescentsForDrillThroughRate {
		return rate, nil
	}
	rate.Known = true
	rate.Percent = rate.Granted * 100 / rate.Requests
	return rate, nil
}

// RecordMemoryInjectionExposure declares one artifact reaching one prompt.
type RecordMemoryInjectionExposure struct {
	EpisodeID         domain.EpisodeID
	AttemptNumber     int
	Surface           string
	RevisionID        domain.MemoryArtifactRevisionID
	Level             int
	Polarity          MemoryPolarity
	ArtifactSetSHA256 string
	ProjectionVersion string
}

// RecordMemoryInjectionExposure writes the exposure row.
//
// CALLED BEFORE THE MODEL CALL, never after (MEM-057). Both orderings lose rows
// when the call fails, and the losses are not symmetric: over-recording costs
// one artifact its independence, while under-recording silently inflates
// measured effectiveness and is undetectable afterwards, because a missing row
// looks exactly like an exposure that never happened.
func (repositories *Repositories) RecordMemoryInjectionExposure(
	ctx context.Context,
	input RecordMemoryInjectionExposure,
) error {
	switch {
	case input.EpisodeID.IsZero():
		return errors.New("an exposure must name its episode")
	case input.AttemptNumber < 1:
		return errors.New("an exposure must name its attempt")
	case strings.TrimSpace(input.Surface) == "":
		return errors.New("an exposure must name the surface it reached")
	case input.RevisionID.IsZero():
		return errors.New("an exposure must name the revision shown")
	case input.Level < 1:
		return errors.New("an exposure must name the level it was shown at")
	case !input.Polarity.IsValid():
		return errors.New("memory polarity is not declared")
	case len(input.ArtifactSetSHA256) != 64:
		return errors.New("an exposure must name the artifact set it was part of")
	case strings.TrimSpace(input.ProjectionVersion) == "":
		return errors.New("an exposure must name its projection version")
	}
	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_injection_exposure_events
		 (episode_id, attempt_number, surface, artifact_revision_id, level,
		  polarity, artifact_set_sha256, projection_version, recorded_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(episode_id, attempt_number, surface, artifact_revision_id) DO NOTHING`,
		input.EpisodeID, input.AttemptNumber, input.Surface, input.RevisionID,
		input.Level, string(input.Polarity), input.ArtifactSetSHA256,
		input.ProjectionVersion, micros,
	)
	return classify("record memory injection exposure", err)
}

// MemoryProjectionVersion is the version every exposure and descent row is
// written under, and every efficacy cohort is read under (MEM-023).
//
// A DECLARED CONSTANT rather than a value each writer picks, because MEM-023's
// rule -- that two projection versions partition the task space differently and
// must never be blended -- can only be enforced if the writers agree on what
// version they are writing. Bump it when the projection changes shape, and
// MEM-066's cohort keys keep the two populations apart on their own.
const MemoryProjectionVersion = "v1"

// MemoryArtifactSetDigest identifies a presented set.
//
// Order-independent, because two runs shown the same items received the same
// treatment whatever order the renderer happened to emit them in -- and an
// experiment that keyed on order would split one cohort into many.
func MemoryArtifactSetDigest(revisionIDs []string) string {
	ordered := append([]string(nil), revisionIDs...)
	sort.Strings(ordered)
	sum := sha256.Sum256([]byte(strings.Join(ordered, "\x00")))
	return hex.EncodeToString(sum[:])
}

// CountAttemptExposures reads how many artifacts one attempt was shown.
func (repositories *Repositories) CountAttemptExposures(
	ctx context.Context,
	episodeID domain.EpisodeID,
	attemptNumber int,
) (int, error) {
	var count int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_injection_exposure_events
		 WHERE episode_id = ? AND attempt_number = ?`,
		episodeID, attemptNumber,
	).Scan(&count)
	if err != nil {
		return 0, classify("count attempt exposures", err)
	}
	return count, nil
}

// MemoryInjectionExposure is one recorded treatment.
type MemoryInjectionExposure struct {
	Surface           string
	RevisionID        string
	Level             int
	Polarity          MemoryPolarity
	ArtifactSetSHA256 string
	ProjectionVersion string
}

// ListAttemptExposures reads what one attempt was shown.
//
// The counterpart to CountAttemptExposures, and MEM-066 needs the rows rather
// than the count: an efficacy pair is keyed on the SET DIGEST and the
// projection version, so a reader that could only count would be able to tell
// that two runs saw some memory and never whether they saw the same memory.
func (repositories *Repositories) ListAttemptExposures(
	ctx context.Context,
	episodeID domain.EpisodeID,
	attemptNumber int,
) ([]MemoryInjectionExposure, error) {
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT surface, artifact_revision_id, level, polarity,
		        artifact_set_sha256, projection_version
		 FROM memory_injection_exposure_events
		 WHERE episode_id = ? AND attempt_number = ?
		 ORDER BY artifact_revision_id`,
		episodeID, attemptNumber,
	)
	if err != nil {
		return nil, classify("list attempt exposures", err)
	}
	defer rows.Close()
	var exposures []MemoryInjectionExposure
	for rows.Next() {
		var exposure MemoryInjectionExposure
		var polarity string
		if err := rows.Scan(&exposure.Surface, &exposure.RevisionID, &exposure.Level,
			&polarity, &exposure.ArtifactSetSHA256, &exposure.ProjectionVersion); err != nil {
			return nil, classify("scan attempt exposure", err)
		}
		exposure.Polarity = MemoryPolarity(polarity)
		exposures = append(exposures, exposure)
	}
	return exposures, classify("list attempt exposures", rows.Err())
}
