package main

// PIPE-168a, second half: rendering the decision stream, and the layering that
// makes it the report's front page.
//
// The layering rule is that no altitude loses anything another altitude had.
// --full still emits today's dump byte-for-byte, so archaeology that depends
// on it keeps working; the default simply stops being that dump. Nothing is
// deleted here, only re-ordered by how often a human needs it.

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// reportLayers selects which altitudes one rendering emits.
//
// They are independent rather than ordered because they answer different
// questions: --transcript adds what the models said, --full adds every
// stage's evidence, and an operator debugging a specific turn legitimately
// wants both. The decision tree is in every layer -- it is the spine, not a
// mode.
type reportLayers struct {
	// Transcript appends the turn transcript once PIPE-168b's view lands.
	Transcript bool
	// Full appends the pre-168a report body verbatim.
	Full bool
}

// reportSection is one titled block of already-rendered text.
type reportSection struct {
	Title string
	Body  string
}

// transcriptResolver produces the turn-transcript sections --transcript
// appends. PIPE-168b landed that view as internal/runtranscript, so this is a
// value the command hands in rather than a package global: the report composes
// with the transcript, it does not own it, and nothing here has to be mutated
// to install or replace it.
//
// A nil resolver means this build has no transcript view. --transcript then
// says exactly that, instead of printing an empty section -- which would read
// as "this run had no model turns", a false claim about a run whose whole
// subject is model turns.
type transcriptResolver func(ctx context.Context) ([]reportSection, error)

const (
	// decisionSubjectWidth aligns the subject column so the outcome column
	// can be scanned vertically. Subjects longer than this are not cut --
	// alignment is worth less than the name of the thing that decided.
	decisionSubjectWidth = 38
	// treeIndent is one causal level.
	treeIndent = "    "
)

// writeDecisionTree renders the stream as the run's decision tree.
func writeDecisionTree(output io.Writer, data runReportData) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}
	if err := write("DECISION TREE\n-------------\n" +
		"One line per decision; indentation is causality (attempt > what fired\n" +
		"inside it > the consequence). Stage verdicts that held are counted on\n" +
		"their attempt's line and not listed individually -- a stage that held\n" +
		"adjudicated nothing -- so every listed verdict is one that did not.\n" +
		"Each line ends with the row behind it, as ref=<table>#<rowid>.\n" +
		"runmonitor-sanity resolves some of those families by name:\n" +
		"  go run ./cmd/runmonitor-sanity -db <database> -ref <handle>\n" +
		"It does not accept all of them -- run it with -ref-help for the list\n" +
		"it does. A handle it refuses is still a direct row address, and the\n" +
		"rowid resolves every one of them:\n" +
		"  sqlite3 <database> 'SELECT * FROM <table> WHERE rowid = <rowid>'\n" +
		"A `rows=` handle names the query behind a derived line rather than a\n" +
		"single row, so a summary is never mistaken for a record.\n\n"); err != nil {
		return err
	}
	stream := data.Decisions
	for _, note := range stream.Notes {
		if err := write("NOTE: %s\n", wrapReportNote(note)); err != nil {
			return err
		}
	}
	if len(stream.Notes) != 0 {
		if err := write("\n"); err != nil {
			return err
		}
	}
	if err := write("[task %s]  [run %s]\n", data.Task.ID,
		valueOrDash(data.Run.ID)); err != nil {
		return err
	}
	if len(stream.Events) == 0 {
		if err := write("(no decisions are derivable from the retained rows)\n"); err != nil {
			return err
		}
	}
	for _, event := range stream.Events {
		if err := write("%s\n", renderDecisionLine(event)); err != nil {
			return err
		}
	}
	return write("%sterminal task state: %s\n", treeIndent, valueOrDash(data.Task.State))
}

// renderDecisionLine renders one decision. Columns are subject, outcome, then
// the optional facts that were actually recorded -- an unrecorded rung or an
// unmeasured duration is named as such and never filled in with a plausible
// default.
func renderDecisionLine(event decisionEvent) string {
	indent := strings.Repeat(treeIndent, event.Depth)
	subject := sanitizeReportText(
		indent + decisionGlyph(event.Kind) + event.Subject)
	// Pad by runes, not bytes. A stage named in a non-ASCII script is not
	// wider than an ASCII one of the same length, and padding it by byte count
	// pushes the outcome column left by exactly the number of continuation
	// bytes -- which destroys the vertical scan this column exists for.
	padding := decisionSubjectWidth - utf8.RuneCountInString(subject)
	if padding < 1 {
		padding = 1
	}
	line := subject + strings.Repeat(" ", padding) + event.Outcome
	if event.Measured {
		line += "  " + shortReportDuration(event.Duration)
	} else if event.Kind == decisionAttempt || event.Kind == decisionStage {
		line += "  unmeasured"
	}
	if event.Rung != "" {
		line += "  rung=" + event.Rung
	}
	if event.NextRung != "" && event.NextRung != event.Rung {
		line += "  next=" + event.NextRung
	}
	if detail := condenseReportDetail(event.Detail); detail != "" {
		line += "  " + detail
	}
	if event.Ref != "" {
		line += "  " + event.Ref
	}
	return sanitizeReportText(line)
}

// sanitizeReportText neutralises control characters in text the report did not
// author.
//
// Every subject, outcome, rung and detail on a decision line arrives from a
// durable column, and those columns hold model and tool output, which
// AGENTS.md classifies as untrusted data. The schema bounds their length and
// says nothing about their content: migrations/000030_pipeline_stage_ledger.sql
// admits any bytes into stage_name and detail_redacted. So a stored
// "\x1b[2J\x1b[1;31m" is a value a run can really retain, and a report that
// copies it through is a file that clears and repaints an operator's terminal
// when they read it -- days later, from a text file, with no process involved.
//
// The rule is one control character to one U+FFFD. It is deliberately lossy
// and deliberately width-preserving. Lossy is affordable because the ref=
// handle on the same line recovers the untruncated original from the row,
// which is the trade the whole runmonitor convention exists to make: short
// lines, nothing lost. The alternative of escaping to a readable form
// ("\\x1b") was rejected because it is longer than what it replaces, so a
// crafted detail could still push the ref off a terminal line, and because a
// stored literal backslash-x-1-b would then be indistinguishable from a real
// escape -- the report would have invented an ambiguity the row did not have.
//
// strings.Map decodes as it goes, so an invalid UTF-8 byte becomes U+FFFD by
// the same rule rather than by a second one. The output is always valid UTF-8.
func sanitizeReportText(text string) string {
	return strings.Map(func(character rune) rune {
		if unicode.IsControl(character) {
			return '�'
		}
		return character
	}, text)
}

// decisionGlyph marks what kind of decision a line reports without spending a
// column on the word. The tree is read top-to-bottom far more often than any
// single line is read carefully, and the glyph is what makes the scan work.
func decisionGlyph(kind decisionKind) string {
	switch kind {
	case decisionAttempt, decisionPlanningTop:
		return "+ "
	case decisionCompletion:
		return "= "
	case decisionStage:
		return "! "
	case decisionGate:
		return "> "
	case decisionRouted:
		return "-> "
	case decisionAskRaised:
		return "? "
	case decisionAskCleared:
		return "ok "
	case decisionAskOpen:
		return "!! "
	case decisionPlanning:
		return "~ "
	case decisionTerminal:
		return "= "
	default:
		return "  "
	}
}

// condenseReportDetail puts one durable detail on one line. Newlines become
// spaces because a multi-line detail would break the tree's one-line-per-
// decision contract, and the text is bounded because the ref on the same line
// recovers all of it.
func condenseReportDetail(detail string) string {
	condensed := strings.Join(strings.Fields(strings.TrimSpace(detail)), " ")
	if condensed == "" {
		return ""
	}
	// Bound by runes, not bytes. Cutting a UTF-8 string at a byte offset
	// splits whatever rune spans it, and the report stops being a valid UTF-8
	// document -- which breaks every reader of it, including the terminal that
	// was supposed to display it, for a detail that merely happened to be long.
	if utf8.RuneCountInString(condensed) > decisionDetailWidth {
		condensed = string([]rune(condensed)[:decisionDetailWidth]) + "..."
	}
	return condensed
}

// wrapReportNote keeps a long honesty note readable without hiding it.
func wrapReportNote(note string) string {
	const width = 74
	words := strings.Fields(note)
	if len(words) == 0 {
		return ""
	}
	var lines []string
	current := words[0]
	for _, word := range words[1:] {
		if len(current)+1+len(word) > width {
			lines = append(lines, current)
			current = word
			continue
		}
		current += " " + word
	}
	lines = append(lines, current)
	return strings.Join(lines, "\n      ")
}

// shortReportDuration renders a duration at a precision a human reads rather
// than at nanosecond precision nobody does.
func shortReportDuration(duration time.Duration) string {
	switch {
	case duration >= time.Minute:
		return duration.Round(time.Second).String()
	case duration >= time.Second:
		return duration.Round(10 * time.Millisecond).String()
	default:
		return duration.Round(time.Millisecond).String()
	}
}

// writeFinalLedgerSummary closes the default report with the counted shape of
// what the tree just showed. It is the answer to "so what happened", for a
// reader who does not want to count 213 lines.
func writeFinalLedgerSummary(output io.Writer, data runReportData) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}
	totals := data.Decisions.Totals
	if err := write("\nFINAL LEDGER SUMMARY\n--------------------\n"); err != nil {
		return err
	}
	if err := write("attempts: %d\n", totals.Attempts); err != nil {
		return err
	}
	if err := write("stage verdicts: %s\n",
		renderCountedStates(totals.StageStates)); err != nil {
		return err
	}
	if err := write("gate outcomes: %s\n",
		renderCountedStates(totals.GateOutcomes)); err != nil {
		return err
	}
	if err := write("planning turns: %s\n",
		renderCountedStates(totals.PlanningStates)); err != nil {
		return err
	}
	if err := write("asks: %d raised, %d discharged, %d still open\n",
		totals.AsksRaised, totals.AsksDischarged, totals.AsksOpen); err != nil {
		return err
	}
	// An open ask is an answer the run owed and never gave. Naming them is the
	// difference between a summary and an audit: the count alone lets a run
	// end owing eighteen answers without anyone having to read which.
	// These subjects carry gate_failure_obligations.cause, which is untrusted
	// like every other stored string the tree renders. The ledger is below the
	// tree, not outside it, so it obeys the same sanitization rule.
	for _, subject := range dedupeReportSubjects(totals.OpenAskSubjects) {
		if err := write("  still open: %s\n", sanitizeReportText(subject)); err != nil {
			return err
		}
	}
	if totals.RunUnboundRows != 0 {
		if err := write("run-unbound stage rows: %d (omitted by the run-scoped reader; see NOTE above)\n",
			totals.RunUnboundRows); err != nil {
			return err
		}
	}
	verified := "none"
	if data.VerifiedCandidate != nil {
		verified = fmt.Sprintf("revision=%d diff-sha256=%s",
			data.VerifiedCandidate.Revision, data.VerifiedCandidate.DiffSHA256)
	}
	return write("task state: %s\nrun state: %s\nverified candidate: %s\n",
		valueOrDash(data.Task.State), valueOrDash(data.Run.State), verified)
}

func renderCountedStates(counts map[string]int) string {
	if len(counts) == 0 {
		return "none recorded"
	}
	names := make([]string, 0, len(counts))
	for name := range counts {
		names = append(names, name)
	}
	sort.Strings(names)
	rendered := make([]string, 0, len(names))
	for _, name := range names {
		rendered = append(rendered, fmt.Sprintf("%s %d", name, counts[name]))
	}
	return strings.Join(rendered, ", ")
}

// dedupeReportSubjects collapses the repeats an obligation raised once per
// attempt produces, keeping the first occurrence's wording and counting the
// rest, so nine identical open asks read as one fact with a count.
func dedupeReportSubjects(subjects []string) []string {
	seen := map[string]int{}
	var order []string
	for _, subject := range subjects {
		trimmed := subjectWithoutAttempt(subject)
		if seen[trimmed] == 0 {
			order = append(order, trimmed)
		}
		seen[trimmed]++
	}
	rendered := make([]string, 0, len(order))
	for _, subject := range order {
		if seen[subject] == 1 {
			rendered = append(rendered, subject)
			continue
		}
		rendered = append(rendered,
			fmt.Sprintf("%s (raised again on %d attempts)", subject, seen[subject]))
	}
	return rendered
}

func subjectWithoutAttempt(subject string) string {
	if index := strings.Index(subject, " (attempt "); index >= 0 {
		return subject[:index]
	}
	return subject
}

// writeTranscriptLayer appends PIPE-168b's turn transcript, or says plainly
// that this build has no transcript view. It never renders an empty section.
func writeTranscriptLayer(
	ctx context.Context, output io.Writer, resolve transcriptResolver,
) error {
	if resolve == nil {
		_, err := fmt.Fprint(output,
			"\nTURN TRANSCRIPT\n---------------\n"+
				"This build has no turn-transcript view installed (PIPE-168b).\n"+
				"The decision tree above is complete; the model prompts and\n"+
				"replies behind it are not rendered here.\n")
		return err
	}
	sections, err := resolve(ctx)
	if err != nil {
		return fmt.Errorf("render turn transcript: %w", err)
	}
	for _, section := range sections {
		if _, err := fmt.Fprintf(output, "\n%s\n%s\n%s\n",
			section.Title, strings.Repeat("-", len(section.Title)),
			section.Body); err != nil {
			return err
		}
	}
	return nil
}
