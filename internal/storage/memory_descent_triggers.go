// Package storage: the contradiction and underspecified descent triggers, and
// the distribution reader the rest of MEM-068 waits on (§4.8, §4.19).
//
// MEM-068 has three parts and they are not equally blocked, which the original
// note flattened into one DEFER:
//
//	contradiction trigger   -- the CONDITION is decidable from the store today
//	                           (an artifact has an open contradiction or it does
//	                           not). Only its RATE is unknown.
//	underspecified trigger  -- the same: the request either carries the fields
//	                           the predicate requires or it does not.
//	learned ranker          -- genuinely blocked. There is nothing to train on
//	                           and no way to evaluate a candidate ranker against
//	                           the lexicographic one without runs.
//
// So the two triggers ship with their conditions implemented and their
// thresholds DECLARED RATHER THAN FITTED, and MemoryDescentDistribution is the
// reader that turns the recorded events into the numbers that would fit them.
// Building the measurement before the thing it measures is the same order
// MEM-066 uses and for the same reason: a threshold chosen while looking at the
// first week of data is a threshold fitted to that week.
package storage

import (
	"context"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryDescentTriggerCalibration marks a threshold that has been declared from
// first principles and never fitted to observed data.
//
// A named type rather than a comment, so a fitted threshold and a guessed one
// are distinguishable in code review. Every constant below carries it, and none
// of them should still carry it after MEM-068's data arrives.
type MemoryDescentTriggerCalibration string

// DeclaredNotFitted is the only value there is, today.
const DeclaredNotFitted MemoryDescentTriggerCalibration = "declared-not-fitted"

// MemoryDescentTriggerDecision is one trigger's answer for one presented item.
type MemoryDescentTriggerDecision struct {
	// Trigger is the reason to descend, empty when there is none.
	Trigger MemoryDescentTrigger
	// Reason is what a reader needs to act on it.
	Reason string
	// Calibration says whether the rule that produced this was fitted.
	Calibration MemoryDescentTriggerCalibration
}

// ShouldDescend reports whether a descent was triggered.
func (decision MemoryDescentTriggerDecision) ShouldDescend() bool {
	return decision.Trigger != ""
}

// EvaluateContradictionDescentTrigger decides whether an open contradiction on
// a presented artifact should pull the run down to the explicit form.
//
// WHY DESCEND RATHER THAN WITHHOLD. An artifact under an open contradiction has
// not been shown wrong -- that is what "open" means -- so withholding it would
// answer the question by deletion, which §4.11b already refuses for
// auto-retirement. But presenting the COMPRESSED form is worse than either: a
// projection states the claim and shows neither the dispute nor the evidence,
// so the run acts on a summary of something under active question. Descending
// shows the claim and its base together.
func EvaluateContradictionDescentTrigger(
	openContradictions int,
	currentLevel int,
) MemoryDescentTriggerDecision {
	decision := MemoryDescentTriggerDecision{Calibration: DeclaredNotFitted}
	switch {
	case openContradictions <= 0:
		return decision
	case currentLevel <= MemoryDescentFloorLevel:
		// Already at the base. There is nothing more explicit to show, and
		// firing here would record a descent that could never be granted.
		return decision
	default:
		decision.Trigger = DescentTriggeredByContradiction
		decision.Reason = "the artifact has an open contradiction, so its compressed form " +
			"states a claim without the dispute that is under way about it"
		return decision
	}
}

// EvaluateUnderspecifiedDescentTrigger decides whether a request that does not
// carry the fields an artifact's applicability predicate needs should descend.
//
// The alternative to descending here is assuming, and the assumption runs in
// the dangerous direction: a predicate whose required field is absent is not
// "satisfied by default", it is UNKNOWN, and treating unknown as applicable is
// how a memory bound to one situation gets applied to another. Descending is
// how the run finds out instead.
func EvaluateUnderspecifiedDescentTrigger(
	requiredFields []string,
	presentFields map[string]bool,
	currentLevel int,
) MemoryDescentTriggerDecision {
	decision := MemoryDescentTriggerDecision{Calibration: DeclaredNotFitted}
	if currentLevel <= MemoryDescentFloorLevel {
		return decision
	}
	var missing []string
	for _, field := range requiredFields {
		if strings.TrimSpace(field) == "" {
			continue
		}
		if !presentFields[field] {
			missing = append(missing, field)
		}
	}
	if len(missing) == 0 {
		return decision
	}
	decision.Trigger = DescentTriggeredByUnderspecified
	decision.Reason = "the request does not carry " + strings.Join(missing, ", ") +
		", so whether this artifact applies is unknown rather than assumed"
	return decision
}

// MemoryDescentTriggerObservation is one trigger's recorded behaviour.
type MemoryDescentTriggerObservation struct {
	Trigger MemoryDescentTrigger
	Fired   int
	Granted int
	Refused int
	// RefusedBy names which bound stopped the refused ones, which is the part
	// that decides whether a trigger is firing too often or the budget is too
	// tight. Those look identical in a bare refusal count and call for opposite
	// fixes.
	RefusedBy map[MemoryDescentStop]int
}

// GrantRate is the share of firings that were granted, or -1 when too few to
// say -- MEM-064 again, because a trigger that fired twice and was refused both
// times is not a trigger with a 0 % grant rate.
func (observation MemoryDescentTriggerObservation) GrantRate() float64 {
	if observation.Fired < MinimumDescentFiringsForARate {
		return -1
	}
	return float64(observation.Granted) / float64(observation.Fired)
}

// MinimumDescentFiringsForARate is the sample below which a grant rate says
// nothing.
const MinimumDescentFiringsForARate = 20

// MemoryDescentDistribution is what MEM-068's three parts all wait on.
//
// The learned ranker needs it as training signal, and the two triggers need it
// to turn their declared thresholds into fitted ones. It is computable from
// events that already exist, so it is built now and simply reports an empty
// distribution until runs have produced any.
type MemoryDescentDistribution struct {
	// ByTrigger is every trigger that has ever fired, including the ones this
	// file adds, so a trigger that never fires is visible as a zero row rather
	// than as an absent one.
	ByTrigger map[MemoryDescentTrigger]MemoryDescentTriggerObservation
	// TotalEvents is every recorded descent decision.
	TotalEvents int
	// DistinctRoutingKeys is how many partitions of the task space contributed.
	// A distribution drawn from one routing key is a distribution about that
	// key, and a ranker fitted to it would be a ranker for that one shape of
	// task.
	DistinctRoutingKeys int
}

// SufficientForFitting reports whether the distribution can justify a threshold
// or train a ranker.
//
// Two conditions, and the second is the one that is easy to skip: enough events
// AND enough distinct routing keys. A thousand descents from one routing key is
// a large sample of a single situation, and fitting to it produces a rule that
// looks well supported and generalises to nothing.
func (distribution MemoryDescentDistribution) SufficientForFitting() bool {
	return distribution.TotalEvents >= MinimumDescentEventsForFitting &&
		distribution.DistinctRoutingKeys >= MinimumRoutingKeysForFitting
}

// MinimumDescentEventsForFitting and MinimumRoutingKeysForFitting are the bar
// below which MEM-068's remaining work stays blocked.
//
// Stated as constants so "there is not enough data yet" is a computed answer
// rather than a standing assumption somebody eventually stops re-checking.
const (
	MinimumDescentEventsForFitting = 500
	MinimumRoutingKeysForFitting   = 10
)

// ReadMemoryDescentDistribution computes the distribution from recorded events.
func (repositories *Repositories) ReadMemoryDescentDistribution(
	ctx context.Context,
	projectID domain.ProjectID,
	projectionVersion string,
) (MemoryDescentDistribution, error) {
	if projectID.IsZero() {
		return MemoryDescentDistribution{}, errors.New("a descent distribution is per project")
	}
	if strings.TrimSpace(projectionVersion) == "" {
		// Refused rather than defaulted: MEM-023's rule is that two projection
		// versions partition the task space differently, so a distribution
		// spanning versions is a blend of populations that were never
		// comparable -- exactly what MEM-066's cohort keys exist to prevent.
		return MemoryDescentDistribution{}, errors.New(
			"a descent distribution names the projection version it was drawn under")
	}
	distribution := MemoryDescentDistribution{
		ByTrigger: map[MemoryDescentTrigger]MemoryDescentTriggerObservation{},
	}
	// Every declared trigger gets a row, so one that never fires is visible.
	for _, trigger := range AllMemoryDescentTriggers() {
		distribution.ByTrigger[trigger] = MemoryDescentTriggerObservation{
			Trigger: trigger, RefusedBy: map[MemoryDescentStop]int{},
		}
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT descent.reason_code, descent.granted, descent.stop_reason, descent.routing_key
		 FROM memory_descent_events AS descent
		 JOIN episodes AS episode ON episode.id = descent.episode_id
		 WHERE episode.project_id = ? AND descent.projection_version = ?`,
		projectID, projectionVersion,
	)
	if err != nil {
		return MemoryDescentDistribution{}, classify("read descent distribution", err)
	}
	defer rows.Close()
	routingKeys := map[string]bool{}
	for rows.Next() {
		var (
			reason     string
			granted    int
			stopReason *string
			routingKey string
		)
		if err := rows.Scan(&reason, &granted, &stopReason, &routingKey); err != nil {
			return MemoryDescentDistribution{}, classify("scan descent event", err)
		}
		distribution.TotalEvents++
		routingKeys[routingKey] = true
		trigger := MemoryDescentTrigger(reason)
		observation, ok := distribution.ByTrigger[trigger]
		if !ok {
			observation = MemoryDescentTriggerObservation{
				Trigger: trigger, RefusedBy: map[MemoryDescentStop]int{},
			}
		}
		observation.Fired++
		if granted == 1 {
			observation.Granted++
		} else {
			observation.Refused++
			if stopReason != nil {
				observation.RefusedBy[MemoryDescentStop(*stopReason)]++
			}
		}
		distribution.ByTrigger[trigger] = observation
	}
	distribution.DistinctRoutingKeys = len(routingKeys)
	return distribution, classify("read descent distribution", rows.Err())
}
