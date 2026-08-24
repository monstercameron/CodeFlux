package main

import (
	"database/sql"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestReviewMetricsAggregatesHistoryAndSettledCost(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	for _, statement := range []string{
		`CREATE TABLE pipeline_stage_records (task_id TEXT, attempt INTEGER, stage_number INTEGER, stage_name TEXT, state TEXT, elapsed_measured INTEGER, started_at_unix_micros INTEGER, finished_at_unix_micros INTEGER)`,
		`CREATE TABLE session_events (kind TEXT, timestamp_unix_micros INTEGER)`,
		`CREATE TABLE provider_logical_requests (id TEXT, task_id TEXT)`,
		`CREATE TABLE provider_request_attempts (id TEXT, logical_request_id TEXT)`,
		`CREATE TABLE provider_attempt_accounting (attempt_id TEXT, sequence INTEGER, cost_known INTEGER, cost_minor_numerator INTEGER, cost_minor_denominator INTEGER, currency TEXT, created_at_unix_micros INTEGER)`,
		`INSERT INTO pipeline_stage_records VALUES ('task-1', 1, 1, 'instructions', 'failed', 1, 100, 200)`,
		`INSERT INTO pipeline_stage_records VALUES ('task-1', 2, 1, 'instructions', 'satisfied', 1, 300, 500)`,
		`INSERT INTO pipeline_stage_records VALUES ('task-1', 2, 2, 'clarification', 'blocked', 0, 500, 600)`,
		`INSERT INTO session_events VALUES ('task-created', 1000)`,
		`INSERT INTO session_events VALUES ('attempt-death', 2000)`,
		`INSERT INTO session_events VALUES ('task-state-changed', 5001000)`,
		`INSERT INTO provider_logical_requests VALUES ('request-1', 'task-1')`,
		`INSERT INTO provider_request_attempts VALUES ('attempt-1', 'request-1')`,
		`INSERT INTO provider_request_attempts VALUES ('attempt-2', 'request-1')`,
		`INSERT INTO provider_attempt_accounting VALUES ('attempt-1', 1, 1, 1, 1, 'USD', 150)`,
		`INSERT INTO provider_attempt_accounting VALUES ('attempt-1', 2, 1, 3, 2, 'USD', 160)`,
		`INSERT INTO provider_attempt_accounting VALUES ('attempt-2', 1, 0, NULL, NULL, NULL, 550)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("exec %q: %v", statement, err)
		}
	}

	history, metrics, err := (&watchScan{db: db}).reviewMetrics()
	if err != nil {
		t.Fatal(err)
	}
	instructions := history["instructions"]
	if instructions.Visits != 2 || instructions.Satisfied != 1 || instructions.Failed != 1 {
		t.Fatalf("instructions outcomes = %+v", instructions)
	}
	if !instructions.ElapsedMeasured || instructions.Elapsed != 300*time.Microsecond {
		t.Fatalf("instructions elapsed = %v measured=%t", instructions.Elapsed, instructions.ElapsedMeasured)
	}
	if !instructions.Cost.Known || instructions.Cost.Numerator != 3 || instructions.Cost.Denominator != 2 || instructions.Cost.Calls != 1 {
		t.Fatalf("instructions cost = %+v", instructions.Cost)
	}
	clarification := history["clarification"]
	if clarification.Blocked != 1 || clarification.ElapsedMeasured || clarification.Cost.UnknownCalls != 1 {
		t.Fatalf("clarification history = %+v", clarification)
	}
	if metrics.Attempts != 2 || metrics.Rejections != 1 || !metrics.RecordedSpanMeasured || metrics.RecordedSpan != 5*time.Second {
		t.Fatalf("rung metrics = %+v", metrics)
	}
	if !metrics.Cost.Known || metrics.Cost.Numerator != 3 || metrics.Cost.Denominator != 2 || metrics.Cost.Calls != 2 || metrics.Cost.UnknownCalls != 1 {
		t.Fatalf("rung cost = %+v", metrics.Cost)
	}
}
