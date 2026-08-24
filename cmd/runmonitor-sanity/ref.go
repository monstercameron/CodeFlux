package main

import (
	"database/sql"
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"
)

// A narrated line names its own row. `-ref` reads that row back, so getting
// from the stream to the whole record is one command rather than a SQL client
// this machine may not even have installed.
//
// The table is never taken from the token as written. Only these families are
// resolvable, and the name is looked up in this map rather than interpolated,
// because the token arrives from a log file that anything could have written.
var resolvableTables = map[string]string{
	"runs":                      "the run's lifecycle: state, attempt, revision",
	"planning_phase_turns":      "one adaptive-planning turn: prompts, reply, verdicts, rejection",
	"provider_request_attempts": "one model call: state, error class, timings",
	"validations":               "one gate outcome and its redacted summary",
	"session_events":            "one event's whole payload, addressed by sequence",
}

// maximumReferenceValue bounds one column's printed value. The rows worth
// reading back are the ones carrying prompts and replies; printing a whole
// one unbounded would defeat the point of having asked for a single record.
const maximumReferenceValue = 4000

// quickReference is the map from a narrated line to the record behind it. It
// is printed by -ref-help and is deliberately short enough to read in the
// terminal that showed the line.
const quickReference = `run monitor: from a narrated line to its record

  Every diagnostic line ends with a handle. Resolve one with:

    runmonitor-sanity -db <root>/codeflux.sqlite3 -ref <handle>
    runmonitor-sanity -latest -ref <handle>          (newest ladder)

  line tag   handle in the line             record
  ---------  ----------------------------  --------------------------------
  run        ref=runs#<n>                  runs
  phase      ref=planning_phase_turns#<n>  planning_phase_turns
  provider   ref=provider_request_attempts#<n>  provider_request_attempts
  gate       ref=validations#<n>           validations
  gates      held=<count>, no handle       SELECT profile_name, summary_redacted
                                             FROM validations WHERE state='passed'
  event      seq=<n>                       session_events.sequence=<n>
  dropped    names the sequence bound       session_events below that sequence
  meta/ready the run's own description      run_review_metadata
  stage      stage name and state           pipeline_stage_records (newest attempt)

  Accepted handle forms: runs#3, ref=runs#3, seq=127, session_events#127.

  The whole run, rendered rather than queried:
    go run ./cmd/codeflux-dev run-report <root>/codeflux.sqlite3
`

// parseReference accepts the handle exactly as it appears in a narrated line,
// with or without its `ref=` prefix, and the `seq=` shorthand events use. It
// resolves to a known table or fails: an unknown name is never passed through
// to a query.
func parseReference(token string) (table string, row int64, err error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(token), "ref="))
	if trimmed == "" {
		return "", 0, fmt.Errorf("empty reference")
	}
	name, number, found := strings.Cut(trimmed, "#")
	if !found {
		if name, number, found = strings.Cut(trimmed, "="); !found {
			return "", 0, fmt.Errorf("%q is not <table>#<row> or seq=<n>", token)
		}
		if name != "seq" && name != "sequence" {
			return "", 0, fmt.Errorf("%q is not <table>#<row> or seq=<n>", token)
		}
		name = "session_events"
	}
	row, parseErr := strconv.ParseInt(strings.TrimSpace(number), 10, 64)
	if parseErr != nil || row <= 0 {
		return "", 0, fmt.Errorf("%q does not name a row", token)
	}
	if _, ok := resolvableTables[name]; !ok {
		return "", 0, fmt.Errorf("%q is not a resolvable record family; run -ref-help", name)
	}
	return name, row, nil
}

// resolveReference prints one record as key/value lines. Columns are read from
// the row itself rather than a hardcoded list, so a schema that gains a column
// shows it without this command being taught about it.
func resolveReference(db *sql.DB, out io.Writer, table string, row int64) error {
	// session_events is addressed by its own sequence, which is what the
	// stream prints; every other family is addressed by rowid.
	predicate := "rowid = ?"
	if table == "session_events" {
		predicate = "sequence = ?"
	}
	// The table name comes from resolvableTables, never from the token text.
	rows, err := db.Query(`SELECT * FROM "`+table+`" WHERE `+predicate+` LIMIT 1`, row)
	if err != nil {
		return err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return err
	}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return fmt.Errorf("%s has no row %d in this database", table, row)
	}
	cells := make([]any, len(columns))
	for index := range cells {
		cells[index] = new(sql.RawBytes)
	}
	if err := rows.Scan(cells...); err != nil {
		return err
	}

	width := 0
	for _, column := range columns {
		if len(column) > width {
			width = len(column)
		}
	}
	fmt.Fprintf(out, "%s#%d\n", table, row)
	order := make([]int, len(columns))
	for index := range order {
		order[index] = index
	}
	sort.SliceStable(order, func(a, b int) bool { return columns[order[a]] < columns[order[b]] })
	for _, index := range order {
		value := string(*(cells[index].(*sql.RawBytes)))
		if value == "" {
			value = "-"
		}
		if len(value) > maximumReferenceValue {
			value = value[:maximumReferenceValue] +
				fmt.Sprintf("... (truncated; %d bytes in the row)", len(value))
		}
		fmt.Fprintf(out, "  %-*s  %s\n", width, columns[index], strings.ReplaceAll(value, "\n", "\n  "+strings.Repeat(" ", width)))
	}
	return rows.Err()
}
