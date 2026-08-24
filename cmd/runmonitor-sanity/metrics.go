package main

import (
	"database/sql"
	"fmt"
	"math/big"
	"time"

	"codeflux.dev/codeflux/web/frontend/runmonitor"
)

// reviewMetrics reads the immutable history behind the latest stage status.
// It deliberately uses the same settled-provider-attempt and time-to-next-
// finished-stage attribution rule as internal/storage.AttributeSpend.
func (w *watchScan) reviewMetrics() (map[string]runmonitor.StageHistory, runmonitor.RunMetrics, error) {
	history := map[string]runmonitor.StageHistory{}
	rows, err := w.db.Query(`
		SELECT stage_name, count(*),
		       sum(CASE WHEN state = 'satisfied' THEN 1 ELSE 0 END),
		       sum(CASE WHEN state = 'failed' THEN 1 ELSE 0 END),
		       sum(CASE WHEN state = 'blocked' THEN 1 ELSE 0 END),
		       sum(CASE WHEN state = 'skipped' THEN 1 ELSE 0 END),
		       sum(CASE WHEN state = 'not-implemented' THEN 1 ELSE 0 END),
		       sum(elapsed_measured),
		       sum(CASE WHEN elapsed_measured = 1
		                THEN finished_at_unix_micros - started_at_unix_micros
		                ELSE 0 END)
		  FROM pipeline_stage_records
		 GROUP BY stage_name`)
	if err != nil {
		return nil, runmonitor.RunMetrics{}, fmt.Errorf("query stage history: %w", err)
	}
	for rows.Next() {
		var name string
		var item runmonitor.StageHistory
		var measured int
		var elapsedMicros int64
		if err := rows.Scan(&name, &item.Visits, &item.Satisfied, &item.Failed,
			&item.Blocked, &item.Skipped, &item.NotImplemented, &measured, &elapsedMicros); err != nil {
			rows.Close()
			return nil, runmonitor.RunMetrics{}, err
		}
		item.ElapsedMeasured = measured > 0
		item.Elapsed = time.Duration(elapsedMicros) * time.Microsecond
		history[name] = item
	}
	if err := rows.Close(); err != nil {
		return nil, runmonitor.RunMetrics{}, err
	}
	if err := rows.Err(); err != nil {
		return nil, runmonitor.RunMetrics{}, err
	}

	metrics, err := w.rungMetrics()
	if err != nil {
		return nil, runmonitor.RunMetrics{}, err
	}
	stageCosts, totalCost, err := w.attributedCosts()
	if err != nil {
		return nil, runmonitor.RunMetrics{}, err
	}
	metrics.Cost = totalCost
	for name, cost := range stageCosts {
		item := history[name]
		item.Cost = cost
		history[name] = item
	}
	return history, metrics, nil
}

func (w *watchScan) rungMetrics() (runmonitor.RunMetrics, error) {
	var metrics runmonitor.RunMetrics
	var first, last sql.NullInt64
	if err := w.db.QueryRow(`
		SELECT COALESCE(max(attempt), 0),
		       (SELECT count(*) FROM session_events WHERE kind = 'attempt-death'),
		       (SELECT min(timestamp_unix_micros) FROM session_events),
		       (SELECT max(timestamp_unix_micros) FROM session_events)
		  FROM pipeline_stage_records`).Scan(
		&metrics.Attempts, &metrics.Rejections, &first, &last,
	); err != nil {
		return runmonitor.RunMetrics{}, fmt.Errorf("query rung metrics: %w", err)
	}
	if first.Valid && last.Valid && last.Int64 >= first.Int64 {
		metrics.RecordedSpanMeasured = true
		metrics.RecordedSpan = time.Duration(last.Int64-first.Int64) * time.Microsecond
	}
	return metrics, nil
}

const attributedCostRows = `
	WITH settled AS (
		SELECT attempt_id, cost_known, cost_minor_numerator,
		       cost_minor_denominator, currency, created_at_unix_micros,
		       ROW_NUMBER() OVER (
		           PARTITION BY attempt_id ORDER BY sequence DESC
		       ) AS recency
		  FROM provider_attempt_accounting
	)
	SELECT (
	           SELECT stage.stage_name
	             FROM pipeline_stage_records AS stage
	            WHERE stage.task_id = request.task_id
	              AND stage.finished_at_unix_micros >= settled.created_at_unix_micros
	            ORDER BY stage.finished_at_unix_micros ASC, stage.stage_number ASC
	            LIMIT 1
	       ) AS stage_name,
	       settled.cost_known, settled.cost_minor_numerator,
	       settled.cost_minor_denominator, settled.currency
	  FROM settled
	  JOIN provider_request_attempts AS attempt
	    ON attempt.id = settled.attempt_id
	  JOIN provider_logical_requests AS request
	    ON request.id = attempt.logical_request_id
	 WHERE settled.recency = 1`

func (w *watchScan) attributedCosts() (map[string]runmonitor.CostSummary, runmonitor.CostSummary, error) {
	rows, err := w.db.Query(attributedCostRows)
	if err != nil {
		return nil, runmonitor.CostSummary{}, fmt.Errorf("query attributed costs: %w", err)
	}
	defer rows.Close()
	total := newCostAccumulator()
	byStage := map[string]*costAccumulator{}
	for rows.Next() {
		var stage, currency sql.NullString
		var known int
		var numerator, denominator sql.NullInt64
		if err := rows.Scan(&stage, &known, &numerator, &denominator, &currency); err != nil {
			return nil, runmonitor.CostSummary{}, err
		}
		total.add(known == 1, numerator, denominator, currency)
		if stage.Valid {
			accumulator := byStage[stage.String]
			if accumulator == nil {
				accumulator = newCostAccumulator()
				byStage[stage.String] = accumulator
			}
			accumulator.add(known == 1, numerator, denominator, currency)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, runmonitor.CostSummary{}, err
	}
	result := make(map[string]runmonitor.CostSummary, len(byStage))
	for name, accumulator := range byStage {
		result[name] = accumulator.summary()
	}
	return result, total.summary(), nil
}

type costAccumulator struct {
	total        *big.Rat
	currency     string
	mixed        bool
	calls        int
	unknownCalls int
}

func newCostAccumulator() *costAccumulator {
	return &costAccumulator{total: new(big.Rat)}
}

func (accumulator *costAccumulator) add(known bool, numerator, denominator sql.NullInt64, currency sql.NullString) {
	accumulator.calls++
	if !known || !numerator.Valid || !denominator.Valid || denominator.Int64 <= 0 || !currency.Valid {
		accumulator.unknownCalls++
		return
	}
	if accumulator.currency == "" {
		accumulator.currency = currency.String
	} else if accumulator.currency != currency.String {
		accumulator.mixed = true
	}
	accumulator.total.Add(accumulator.total, new(big.Rat).SetFrac64(numerator.Int64, denominator.Int64))
}

func (accumulator *costAccumulator) summary() runmonitor.CostSummary {
	summary := runmonitor.CostSummary{Calls: accumulator.calls, UnknownCalls: accumulator.unknownCalls}
	if accumulator.currency == "" || accumulator.mixed || !accumulator.total.Num().IsInt64() || !accumulator.total.Denom().IsInt64() {
		return summary
	}
	summary.Known = true
	summary.Numerator = accumulator.total.Num().Int64()
	summary.Denominator = accumulator.total.Denom().Int64()
	summary.Currency = accumulator.currency
	return summary
}
