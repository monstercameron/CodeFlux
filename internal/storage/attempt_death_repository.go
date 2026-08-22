package storage

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
)

// Attempt-death telemetry (PIPE-147i).
//
// The question this answers is "where do attempts die", and until now the only
// way to ask it was to open twenty-six retained run-report.txt files and count
// by hand. That is how the 2026-08-21 epoch established that two of twenty-six
// runs produced any verified candidate -- a number that took an afternoon and
// that nothing keeps current.
//
// The events already exist in the session journal, which is the immutable,
// ordered, per-task record of what happened. This reads them back grouped, so
// the same question is a query. It deliberately adds no table: a second store
// would need its own ordering, retention, and redaction rules, and would then
// be able to disagree with the journal about what happened.

// AttemptDeathCause is one bucket of the distribution.
//
// Phase, gate, and correction are the grouping key. Terminal is part of the key
// rather than a filter because a phase that dies ten times and converges is a
// different fact from one that dies once and ends the run, and collapsing them
// makes a noisy-but-working phase look like a fatal one.
type AttemptDeathCause struct {
	Phase      string
	Gate       string
	Correction string
	Terminal   bool
	Deaths     uint64
	// Attempts is how many distinct attempts contributed, which separates one
	// attempt dying repeatedly from many attempts dying once.
	Attempts uint64
}

// AttemptDeathDistribution is the whole answer for one task, ordered so a
// reader sees the largest bucket first and equal buckets in a stable order.
type AttemptDeathDistribution struct {
	TaskID domain.TaskID
	Causes []AttemptDeathCause
	// TotalDeaths is the sum over buckets, carried explicitly so a caller that
	// renders the top few does not have to imply the rest.
	TotalDeaths uint64
}

// AttemptDeathDistributionForTask groups every retained attempt-death event
// for one task.
//
// It reads the journal rather than a projection, so replaying a retained run
// database produces the same distribution the run produced, which is what
// makes the reconciliation against a hand tally meaningful.
func (repositories *Repositories) AttemptDeathDistributionForTask(
	ctx context.Context,
	taskID domain.TaskID,
) (AttemptDeathDistribution, error) {
	var distribution AttemptDeathDistribution
	if repositories == nil || repositories.database == nil {
		return distribution, errors.New("attempt death distribution: repository is unavailable")
	}
	if taskID.IsZero() {
		return distribution, errors.New("attempt death distribution: task is required")
	}
	distribution.TaskID = taskID

	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT
		    coalesce(json_extract(payload_json, '$.attempt_death.phase'), ''),
		    coalesce(json_extract(payload_json, '$.attempt_death.gate'), ''),
		    coalesce(json_extract(payload_json, '$.attempt_death.correction'), ''),
		    coalesce(json_extract(payload_json, '$.attempt_death.terminal'), 0),
		    coalesce(json_extract(payload_json, '$.attempt_death.attempt'), 0)
		  FROM session_events
		 WHERE task_id = ? AND kind = ?
		 ORDER BY session_id, sequence`,
		taskID, string(events.KindAttemptDeath))
	if err != nil {
		return distribution, classify("read attempt death events", err)
	}
	defer rows.Close()

	type bucketKey struct {
		phase, gate, correction string
		terminal                bool
	}
	buckets := map[bucketKey]*AttemptDeathCause{}
	contributors := map[bucketKey]map[uint32]bool{}
	for rows.Next() {
		var phase, gate, correction string
		var terminal int
		var attempt uint32
		if err := rows.Scan(&phase, &gate, &correction, &terminal, &attempt); err != nil {
			return distribution, classify("scan attempt death event", err)
		}
		key := bucketKey{phase: phase, gate: gate, correction: correction, terminal: terminal != 0}
		bucket, present := buckets[key]
		if !present {
			bucket = &AttemptDeathCause{
				Phase: phase, Gate: gate, Correction: correction, Terminal: terminal != 0,
			}
			buckets[key] = bucket
			contributors[key] = map[uint32]bool{}
		}
		bucket.Deaths++
		contributors[key][attempt] = true
		distribution.TotalDeaths++
	}
	if err := rows.Err(); err != nil {
		return distribution, classify("iterate attempt death events", err)
	}

	distribution.Causes = make([]AttemptDeathCause, 0, len(buckets))
	for key, bucket := range buckets {
		bucket.Attempts = uint64(len(contributors[key]))
		distribution.Causes = append(distribution.Causes, *bucket)
	}
	// Largest first, then a total order over the key so the output is stable
	// across runs. An unstable ordering would make two identical replays
	// produce two different reports, which is the kind of difference someone
	// then spends an hour explaining.
	sort.Slice(distribution.Causes, func(left, right int) bool {
		a, b := distribution.Causes[left], distribution.Causes[right]
		if a.Deaths != b.Deaths {
			return a.Deaths > b.Deaths
		}
		if a.Phase != b.Phase {
			return a.Phase < b.Phase
		}
		if a.Gate != b.Gate {
			return a.Gate < b.Gate
		}
		if a.Correction != b.Correction {
			return a.Correction < b.Correction
		}
		return !a.Terminal && b.Terminal
	})
	return distribution, nil
}

// AttemptDeathEvent builds the typed session event, so every writer produces
// the same shape and the distribution above can rely on the payload path.
func AttemptDeathEvent(attempt uint32, phase, gate, correction, cause string, terminal bool) events.Payload {
	if correction == "" {
		correction = "none"
	}
	return events.Payload{AttemptDeath: &events.AttemptDeath{
		Attempt:    attempt,
		Phase:      phase,
		Gate:       gate,
		Correction: correction,
		Cause:      cause,
		Terminal:   terminal,
	}}
}

// Summary renders the distribution as one line per bucket, largest first.
//
// It exists so a run report can print the distribution without every caller
// re-deciding how to format it, and so a bucket with no gate reads as "no
// gate" rather than as an empty column a reader has to interpret.
func (distribution AttemptDeathDistribution) Summary(limit int) []string {
	if len(distribution.Causes) == 0 {
		return []string{"attempt deaths: 0 recorded"}
	}
	if limit <= 0 || limit > len(distribution.Causes) {
		limit = len(distribution.Causes)
	}
	lines := make([]string, 0, limit+1)
	for _, cause := range distribution.Causes[:limit] {
		gate := cause.Gate
		if gate == "" {
			gate = "(no gate)"
		}
		correction := cause.Correction
		if correction == "" {
			correction = "none"
		}
		terminal := "retried"
		if cause.Terminal {
			terminal = "terminal"
		}
		lines = append(lines, fmt.Sprintf(
			"%d death(s) across %d attempt(s): phase=%s gate=%s correction=%s [%s]",
			cause.Deaths, cause.Attempts, cause.Phase, gate, correction, terminal,
		))
	}
	if limit < len(distribution.Causes) {
		lines = append(lines, fmt.Sprintf(
			"... %d further cause(s) not listed; %d death(s) total",
			len(distribution.Causes)-limit, distribution.TotalDeaths,
		))
	}
	return lines
}
