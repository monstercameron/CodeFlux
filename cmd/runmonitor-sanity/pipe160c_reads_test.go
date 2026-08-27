package main

import (
	"testing"
)

// rungFixture adds the transitions table to a structures fixture.
func rungFixture(t *testing.T) *watchScan {
	t.Helper()
	watch := structuresFixture(t, structuresFixtureOptions{})
	if _, err := watch.db.Exec(`CREATE TABLE episode_attempt_transitions (
		id TEXT PRIMARY KEY, episode_id TEXT, attempt INTEGER, ordinal INTEGER,
		gate TEXT, normalized_failure TEXT, rung TEXT, outcome TEXT,
		idempotency_key TEXT, recorded_at_unix_micros INTEGER,
		routing_rationale_redacted TEXT, routing_actor TEXT, next_rung TEXT,
		progress_vector_json TEXT, telemetry_schema_version INTEGER)`); err != nil {
		t.Fatal(err)
	}
	return watch
}

// TestRungTransitionsReadEveryFactTheTicketNames, minus the one that is not
// durable anywhere: per-rung budget deltas live only on the coordinator's
// in-memory tracker.
func TestRungTransitionsReadEveryFactTheTicketNames(t *testing.T) {
	watch := rungFixture(t)
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_1','ep_1',8,1,'plan-incomplete','fingerprint','gpt-5.6-luna:low','escalated',
		 'key_1',1000,'rationale','mechanical','gpt-5.6-terra:low',
		 '{"repeat_count":3,"escalation_threshold":3,"smart_routing_agreed":false,` +
		`"smart_routing_recommendation":"gpt-5.6-sol:low"}',1)`); err != nil {
		t.Fatal(err)
	}
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 {
		t.Fatalf("read %d transitions, want 1", len(moves))
	}
	move := moves[0]
	if move.From != "gpt-5.6-luna:low" || move.To != "gpt-5.6-terra:low" {
		t.Fatalf("from/to = %q -> %q", move.From, move.To)
	}
	if move.Gate != "plan-incomplete" || move.Outcome != "escalated" || move.Attempt != 8 {
		t.Fatalf("move = %+v", move)
	}
	if move.RepeatCount != 3 || move.EscalationThreshold != 3 {
		t.Fatalf("fingerprint repeat counts lost: %+v", move)
	}
	if !move.ShadowKnown || move.ShadowAgreed {
		t.Fatalf("shadow observation lost: %+v", move)
	}
	if move.ShadowRecommendation != "gpt-5.6-sol:low" {
		t.Fatalf("shadow recommendation lost: %+v", move)
	}
	if move.RoutingActor != "mechanical" {
		t.Fatalf("routing actor lost: %+v", move)
	}
	if move.Ref != "ref=episode_attempt_transitions#1" {
		t.Fatalf("ref = %q, want the table#rowid handle", move.Ref)
	}
	if !move.Escalated() {
		t.Fatal("a rung change did not report as an escalation")
	}
}

// TestTheWatermarkAdvancesSoAPollDoesNotReReadTransitions.
func TestTheWatermarkAdvancesSoAPollDoesNotReReadTransitions(t *testing.T) {
	watch := rungFixture(t)
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_1','ep_1',1,1,'implementation','f','luna','sent-back','k1',1000,'r','mechanical','luna','{}',1)`); err != nil {
		t.Fatal(err)
	}
	if moves, err := watch.rungTransitions(); err != nil || len(moves) != 1 {
		t.Fatalf("first read: %d moves, err %v", len(moves), err)
	}
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 0 {
		t.Fatalf("an unchanged table was re-read as %d new transitions", len(moves))
	}
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_2','ep_1',2,2,'implementation','f','luna','escalated','k2',2000,'r','mechanical','terra','{}',1)`); err != nil {
		t.Fatal(err)
	}
	moves, err = watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 || moves[0].Outcome != "escalated" {
		t.Fatalf("a new transition was missed: %+v", moves)
	}
}

// TestAnEmptyNextRungIsNotReportedAsAMoveOffTheLadder: rows written before
// migration 46 default next_rung to the empty string, and treating that as a
// destination would report every historical send-back as an escalation.
func TestAnEmptyNextRungIsNotReportedAsAMoveOffTheLadder(t *testing.T) {
	watch := rungFixture(t)
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_1','ep_1',1,1,'implementation','f','luna','sent-back','k1',1000,'r','unknown','','{}',0)`); err != nil {
		t.Fatal(err)
	}
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if moves[0].To != "luna" {
		t.Fatalf("to = %q, want the rung it stayed on", moves[0].To)
	}
	if moves[0].Escalated() {
		t.Fatal("a historical row with no next_rung reported as an escalation")
	}
}

// TestAnAbsentShadowObservationIsNotReportedAsAgreement is the honesty rule
// at the read boundary: smart_routing_agreed missing from the vector must
// leave ShadowKnown false, not ShadowAgreed false-and-known.
func TestAnAbsentShadowObservationIsNotReportedAsAgreement(t *testing.T) {
	watch := rungFixture(t)
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_1','ep_1',1,1,'implementation','f','luna','escalated','k1',1000,'r','mechanical','terra',
		 '{"repeat_count":2}',1)`); err != nil {
		t.Fatal(err)
	}
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if moves[0].ShadowKnown {
		t.Fatalf("an absent shadow observation read as known: %+v", moves[0])
	}
	if moves[0].RepeatCount != 2 {
		t.Fatalf("repeat count lost alongside the absent shadow key: %+v", moves[0])
	}
}

// TestAnAbsentTransitionsTableIsNotAFailure: retained runs predating
// migration 35 have no such table.
func TestAnAbsentTransitionsTableIsNotAFailure(t *testing.T) {
	watch := structuresFixture(t, structuresFixtureOptions{})
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatalf("an absent table reported as a failure: %v", err)
	}
	if len(moves) != 0 {
		t.Fatalf("read %d transitions from a table that does not exist", len(moves))
	}
}

// TestAMalformedProgressVectorDoesNotLoseTheTransition: the vector is an
// untyped blob upstream. A row whose vector will not parse still carries the
// rung move itself, which is the fact that matters.
func TestAMalformedProgressVectorDoesNotLoseTheTransition(t *testing.T) {
	watch := rungFixture(t)
	if _, err := watch.db.Exec(`INSERT INTO episode_attempt_transitions VALUES
		('t_1','ep_1',1,1,'implementation','f','luna','escalated','k1',1000,'r','mechanical','terra',
		 'not json',1)`); err != nil {
		t.Fatal(err)
	}
	moves, err := watch.rungTransitions()
	if err != nil {
		t.Fatal(err)
	}
	if len(moves) != 1 || !moves[0].Escalated() {
		t.Fatalf("a malformed vector lost the movement: %+v", moves)
	}
	if moves[0].RepeatCount != 0 || moves[0].ShadowKnown {
		t.Fatalf("a malformed vector produced invented facts: %+v", moves[0])
	}
}
