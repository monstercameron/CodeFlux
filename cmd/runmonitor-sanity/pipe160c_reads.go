package main

import (
	"encoding/json"
	"fmt"
	"time"

	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

// PIPE-160c read side. Rung transitions, from the ledger field that already
// carries them.
//
// The ticket allows "an event kind (or ledger field)". The ledger field
// exists: episode_attempt_transitions has recorded gate, rung, outcome and
// next_rung since migration 35, and migration 46 added the routing rationale,
// the routing actor and the progress vector that carries the fingerprint
// repeat count and the shadow router's observation. Nothing new has to be
// written for escalation to become visible -- it only has to be read, which
// is why this is a read-side change and touches no production emission path.
//
// What is NOT here, and cannot be: per-rung budget deltas. The attempt
// allowance a rung was granted and how much of it was spent live on the
// coordinator's in-memory convergence tracker and are not persisted anywhere.
// Rendering them would require a durable write from the coordinator, which is
// a separate change on a hot path; this read reports the five facts that are
// durable rather than inventing the sixth.

// maximumScannedRungTransitions bounds the scan. A run that escalates more
// than this in one watch window has a different problem, and the watermark
// means a long run is read incrementally rather than re-scanned.
const maximumScannedRungTransitions = 200

// rungTransitions reads durable rung movements newer than the watermark.
//
// Ordered by recorded_at then rowid so a batch written inside one microsecond
// still has a stable order, and the watermark advances by rowid rather than
// timestamp for the same reason: two rows sharing a timestamp must not let
// the second be skipped.
func (w *watchScan) rungTransitions() ([]runmonitor.RungTransition, error) {
	present, err := tablePresent(w.db, "episode_attempt_transitions")
	if err != nil {
		return nil, err
	}
	if !present {
		return nil, nil
	}
	rows, err := w.db.Query(`
		SELECT rowid, attempt, gate, rung, outcome, next_rung,
		       routing_actor, progress_vector_json, recorded_at_unix_micros
		  FROM episode_attempt_transitions
		 WHERE rowid > ?
		 ORDER BY recorded_at_unix_micros ASC, rowid ASC
		 LIMIT ?`, w.lastRungRowID, maximumScannedRungTransitions)
	if err != nil {
		return nil, fmt.Errorf("list rung transitions: %w", err)
	}
	defer rows.Close()

	var transitions []runmonitor.RungTransition
	highest := w.lastRungRowID
	for rows.Next() {
		var handle uint64
		var attempt int64
		var gate, rung, outcome, nextRung, actor, vector string
		var recorded int64
		if err := rows.Scan(&handle, &attempt, &gate, &rung, &outcome,
			&nextRung, &actor, &vector, &recorded); err != nil {
			return nil, err
		}
		transition := runmonitor.RungTransition{
			At:           time.UnixMicro(recorded).UTC(),
			Attempt:      uint32(attempt),
			Gate:         gate,
			From:         rung,
			To:           nextRung,
			Outcome:      outcome,
			RoutingActor: actor,
			Ref:          reference("episode_attempt_transitions", handle),
		}
		// next_rung defaults to the empty string for rows written before
		// migration 46. An empty destination is not a move to nowhere; it
		// means the row does not say, and treating it as a move would report
		// every historical send-back as an escalation off the ladder.
		if transition.To == "" {
			transition.To = transition.From
		}
		applyProgressVector(&transition, vector)
		transitions = append(transitions, transition)
		if handle > highest {
			highest = handle
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	w.lastRungRowID = highest
	return transitions, nil
}

// applyProgressVector pulls the routing facts out of the transition's
// progress vector.
//
// The vector is an untyped map by design upstream, so this reads the three
// keys it needs and ignores the other twenty-nine rather than modelling a
// blob whose shape is not this package's to fix. Missing keys leave their
// fields zero, and ShadowKnown stays false unless the shadow router actually
// recorded an observation -- an absent observation must never render as
// agreement.
func applyProgressVector(transition *runmonitor.RungTransition, vector string) {
	if vector == "" || vector == "{}" {
		return
	}
	var facts struct {
		RepeatCount         *int    `json:"repeat_count"`
		EscalationThreshold *int    `json:"escalation_threshold"`
		ShadowAgreed        *bool   `json:"smart_routing_agreed"`
		ShadowRecommended   *string `json:"smart_routing_recommendation"`
	}
	if err := json.Unmarshal([]byte(vector), &facts); err != nil {
		return
	}
	if facts.RepeatCount != nil {
		transition.RepeatCount = *facts.RepeatCount
	}
	if facts.EscalationThreshold != nil {
		transition.EscalationThreshold = *facts.EscalationThreshold
	}
	if facts.ShadowAgreed != nil {
		transition.ShadowKnown = true
		transition.ShadowAgreed = *facts.ShadowAgreed
	}
	if facts.ShadowRecommended != nil {
		transition.ShadowRecommendation = *facts.ShadowRecommended
	}
}
