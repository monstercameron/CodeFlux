package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/failurerationale"
)

// runPatterns renders one retained run's failure rationale and the loop
// patterns detected over it (PIPE-170b).
//
// READ-ONLY AT THE DRIVER, not merely "does not run migrations". inspect-db
// opens with storage.Open, which skips migrations but leaves a writable
// connection; this command exists to be pointed at retained evidence, often
// the only copy of a run nobody can reproduce, so it opens with mode=ro and
// is incapable of modifying what it reads. The DSN follows the one already
// used for reading a prior database in planning_frontier_import.go.
func runPatterns(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	invocation commandInvocation,
) int {
	const label = "codeflux-dev patterns"

	// Root safety precedes every other refusal, usage included: a repository-
	// local --root outside .artifacts must be rejected before anything is
	// parsed or written, the property the shared gate test drives.
	if code := validateCommandRoot("patterns", invocation, stderr); code != exitSuccess {
		return code
	}
	if len(invocation.Positional) != 1 {
		fmt.Fprintf(stderr, "%s: expected <database>\n", label)
		return exitUsage
	}
	path := invocation.Positional[0]

	database, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=ro")
	if err != nil {
		fmt.Fprintf(stderr, "%s: open database read-only: %v\n", label, err)
		return exitFailure
	}
	defer func() { _ = database.Close() }()
	if err := database.PingContext(ctx); err != nil {
		fmt.Fprintf(stderr, "%s: %s cannot be read: %v\n", label, path, err)
		return exitFailure
	}

	// An unmigrated database is a state, not a defect. Saying so beats
	// reporting every source as a missing table.
	var stageTables int
	if err := database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table'
		   AND name IN ('pipeline_stage_records','planning_phase_turns','gate_failure_obligations')`,
	).Scan(&stageTables); err != nil {
		fmt.Fprintf(stderr, "%s: read schema: %v\n", label, err)
		return exitFailure
	}
	if stageTables == 0 {
		fmt.Fprintf(stderr,
			"%s: %s carries no run tables, so there is nothing to analyse; "+
				"point this at a retained run database\n", label, path)
		return exitFailure
	}

	derivation, err := failurerationale.DeriveFromDatabase(ctx, database)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	findings := failurerationale.Detect(derivation.Records)

	if invocation.JSON {
		return writeCommandJSON(stdout, stderr, label, patternsPayload{
			Database:  path,
			Records:   len(derivation.Records),
			Notes:     derivation.Notes,
			Findings:  findings,
			Silence:   derivation.Silence,
			ClassSpan: classCounts(derivation.Records),
		})
	}
	renderPatterns(stdout, path, derivation, findings)
	return exitSuccess
}

type patternsPayload struct {
	Database  string                        `json:"database"`
	Records   int                           `json:"rationale_records"`
	Notes     []string                      `json:"notes,omitempty"`
	Findings  []failurerationale.Finding    `json:"findings"`
	Silence   []failurerationale.AskSilence `json:"silence_after_cap,omitempty"`
	ClassSpan map[string]int                `json:"records_by_failure_class"`
}

func classCounts(records []failurerationale.Record) map[string]int {
	counts := map[string]int{}
	for _, record := range records {
		counts[string(record.FailureClass)]++
	}
	return counts
}

// renderPatterns writes the human view: what was judged, what kind of failure
// it was, and which loops the run was in.
//
// Signatures are truncated on the line and reachable in full through the row
// handle beside them, the same trade the runmonitor ref convention exists to
// make: short lines, nothing lost.
func renderPatterns(
	stdout io.Writer,
	path string,
	derivation failurerationale.Derivation,
	findings []failurerationale.Finding,
) {
	const signatureWidth = 88

	fmt.Fprintf(stdout, "run: %s\n", path)
	fmt.Fprintf(stdout, "rationale records: %d\n", len(derivation.Records))

	counts := classCounts(derivation.Records)
	classes := make([]string, 0, len(counts))
	for class := range counts {
		classes = append(classes, class)
	}
	sort.Slice(classes, func(i, j int) bool {
		if counts[classes[i]] != counts[classes[j]] {
			return counts[classes[i]] > counts[classes[j]]
		}
		return classes[i] < classes[j]
	})
	if len(classes) > 0 {
		fmt.Fprintln(stdout, "\nby failure class:")
		for _, class := range classes {
			fmt.Fprintf(stdout, "  %-28s %d\n", class, counts[class])
		}
	}

	if len(findings) == 0 {
		fmt.Fprintln(stdout, "\npatterns: none detected")
	} else {
		fmt.Fprintf(stdout, "\npatterns: %d\n", len(findings))
		for _, finding := range findings {
			// An unknown attempt is reported as unknown, never as zero.
			// Narration rows carry no attempt number, and printing 0..0
			// would assert they all happened at the start of the run.
			span := "attempt unrecorded"
			if finding.LastAttempt > 0 || finding.FirstAttempt > 0 {
				span = fmt.Sprintf("attempts %d..%d",
					finding.FirstAttempt, finding.LastAttempt)
			}
			fmt.Fprintf(stdout, "  [%s] %s, count %d\n",
				finding.Kind, span, finding.Count)
			if finding.Judge != "" {
				fmt.Fprintf(stdout, "      judge: %s\n", finding.Judge)
			}
			if finding.Class != "" {
				fmt.Fprintf(stdout, "      class: %s\n", finding.Class)
			}
			for _, signature := range finding.Signatures {
				fmt.Fprintf(stdout, "      sig:   %s\n", clip(signature, signatureWidth))
			}
			if finding.Detail != "" {
				fmt.Fprintf(stdout, "      %s\n", finding.Detail)
			}
			if len(finding.Refs) > 0 {
				fmt.Fprintf(stdout, "      refs:  %s\n", strings.Join(finding.Refs, " "))
			}
		}
	}

	if len(derivation.Silence) > 0 {
		fmt.Fprintln(stdout, "\nsilence after cap:")
		for _, silence := range derivation.Silence {
			// The pattern is the whole point of the line: a teaching-cap
			// falling silent is legal, a debt-cap falling silent in front of
			// a still-failing hard gate is the K7 defect.
			fmt.Fprintf(stdout, "  %-24s category=%s pattern=%s\n",
				silence.Judge, silence.Category, silence.Pattern)
			fmt.Fprintf(stdout,
				"      last ask at attempt %d, then %d further failure(s) across %d..%d\n",
				silence.LastAskAttempt, silence.SilentFailures,
				silence.FirstSilent, silence.LastSilent)
		}
	}

	// Notes last and never omitted when present: a reader who cannot tell a
	// complete analysis from a clipped one cannot use it as evidence.
	if len(derivation.Notes) > 0 {
		fmt.Fprintln(stdout, "\nnotes:")
		for _, note := range derivation.Notes {
			fmt.Fprintf(stdout, "  %s\n", note)
		}
	}
}

func clip(text string, width int) string {
	if len(text) <= width {
		return text
	}
	return text[:width] + "..."
}
