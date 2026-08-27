package runtranscript

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// DefaultBodyLineLimit is how much of a prompt or reply the transcript shows
// before eliding the rest.
//
// Twelve lines is enough to see what kind of thing a body is and where it
// starts, and short enough that a run's worth of turns still reads as a
// sequence rather than as the undifferentiated wall PIPE-168 was opened
// against. The full body is one flag away, never gone.
const DefaultBodyLineLimit = 12

// Section is one titled block of the rendered transcript.
//
// It is the unit lane A's layered run report composes with: --transcript
// appends these sections between the decision tree and the ledger summary,
// without this package knowing anything about that report's surrounding
// structure.
type Section struct {
	Title string
	Lines []string
}

// Request selects and shapes one transcript rendering.
type Request struct {
	TaskID domain.TaskID
	RunID  string
	// BodyLineLimit elides prompt and reply bodies to this many lines. Zero
	// selects DefaultBodyLineLimit; negative means do not elide at all.
	BodyLineLimit int
}

// TranscriptSections loads one run's transcript and renders it as sections.
//
// This is the integration point for the layered run report (PIPE-168a): one
// call, one read-only database handle, no shared state. A caller that wants
// the records rather than the prose calls Load and Render separately.
func TranscriptSections(
	ctx context.Context,
	repositories *storage.Repositories,
	request Request,
) ([]Section, error) {
	transcript, err := Load(ctx, repositories, request.TaskID, request.RunID)
	if err != nil {
		return nil, err
	}
	return Render(transcript, request.BodyLineLimit), nil
}

// Render turns a loaded transcript into titled sections.
func Render(transcript Transcript, bodyLineLimit int) []Section {
	if bodyLineLimit == 0 {
		bodyLineLimit = DefaultBodyLineLimit
	}
	sections := []Section{overviewSection(transcript)}
	for _, turn := range transcript.Turns {
		sections = append(sections, turnSection(turn, bodyLineLimit))
	}
	return sections
}

// overviewSection states what the transcript covers and what it cannot.
func overviewSection(transcript Transcript) Section {
	planning, coding, accepted, rejected, unknown := 0, 0, 0, 0, 0
	for _, turn := range transcript.Turns {
		switch turn.Phase {
		case PhasePlanning:
			planning++
		case PhaseCoding:
			coding++
		}
		switch {
		case turn.Verdict.Accepted():
			accepted++
		case strings.HasPrefix(turn.Verdict.Label, LabelRejectedPrefix):
			rejected++
		case turn.Verdict.Label == LabelUnknown:
			unknown++
		}
	}
	lines := []string{
		fmt.Sprintf("task: %s", transcript.TaskID),
		fmt.Sprintf("run: %s", transcript.RunID),
		fmt.Sprintf("turns: %d (planning %d, coding %d)",
			len(transcript.Turns), planning, coding),
		fmt.Sprintf("verdicts: accepted %d, rejected %d, unknown %d",
			accepted, rejected, unknown),
	}
	for _, note := range transcript.Notes {
		lines = append(lines, "note: "+note)
	}
	return Section{Title: "TURN TRANSCRIPT", Lines: lines}
}

// turnSection renders one turn: a header a reader can scan, then the bodies.
func turnSection(turn TurnRecord, bodyLineLimit int) Section {
	title := fmt.Sprintf("turn %d  %s", turn.Ordinal, turn.Phase)
	switch turn.Phase {
	case PhasePlanning:
		title += fmt.Sprintf("/%s r%d", turn.PlanningPhase, turn.PredecessorRevision)
	case PhaseCoding:
		title += fmt.Sprintf("/round %d", turn.Round)
		if turn.Attempt != 0 {
			title += fmt.Sprintf(" attempt %d", turn.Attempt)
		}
	}
	lines := []string{
		fmt.Sprintf("ref: %s", turn.Ref),
		fmt.Sprintf("model: %s:%s  provider: %s",
			orUnknown(turn.Model), orUnknown(turn.Effort), orUnknown(turn.Provider)),
		fmt.Sprintf("duration: %s", renderDuration(turn.Duration())),
		fmt.Sprintf("tokens: %s", renderUsage(turn.UsageJSON)),
		fmt.Sprintf("verdict: %s (basis %s)", turn.Verdict.Label, turn.Verdict.Basis),
	}
	if strings.TrimSpace(turn.Verdict.Reason) != "" {
		lines = append(lines, "verdict reason: "+collapse(turn.Verdict.Reason))
	}
	if turn.Subject != "" {
		lines = append(lines, "subject: "+collapse(turn.Subject))
	}
	lines = append(lines, renderBody("PROMPT", turn.Prompt, bodyLineLimit)...)
	if turn.Schema.Kind != BodyAbsent {
		lines = append(lines, renderBody("SCHEMA", turn.Schema, bodyLineLimit)...)
	}
	lines = append(lines, renderBody("REPLY", turn.Reply, bodyLineLimit)...)
	return Section{Title: title, Lines: lines}
}

// renderBody prints one body with its provenance stated before its text, so a
// summary is never read as the thing it summarizes.
func renderBody(label string, body Body, bodyLineLimit int) []string {
	header := fmt.Sprintf("%s [%s, %d bytes]", label, body.Kind, body.Bytes)
	if body.SHA256 != "" {
		header += " sha256:" + shortHash(body.SHA256)
	}
	lines := []string{header}
	if body.Note != "" {
		lines = append(lines, "  ("+body.Note+")")
	}
	text := strings.TrimRight(body.Text, "\r\n")
	if strings.TrimSpace(text) == "" {
		if body.Kind != BodyAbsent {
			lines = append(lines, "  <empty>")
		}
		return lines
	}
	bodyLines := strings.Split(text, "\n")
	shown := bodyLines
	elided := 0
	if bodyLineLimit > 0 && len(bodyLines) > bodyLineLimit {
		shown = bodyLines[:bodyLineLimit]
		elided = len(bodyLines) - bodyLineLimit
	}
	for _, line := range shown {
		lines = append(lines, "  "+clipLine(strings.TrimRight(line, "\r"), bodyLineLimit > 0))
	}
	if elided > 0 {
		lines = append(lines, fmt.Sprintf(
			"  ... %d more lines elided; rerun with --full-bodies to see them", elided))
	}
	return lines
}

// WriteSections renders sections as the plain ASCII the run report uses.
func WriteSections(builder *strings.Builder, sections []Section) {
	for index, section := range sections {
		if index > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(section.Title)
		builder.WriteString("\n")
		builder.WriteString(strings.Repeat("-", len(section.Title)))
		builder.WriteString("\n")
		for _, line := range section.Lines {
			builder.WriteString(line)
			builder.WriteString("\n")
		}
	}
}

// ElidedLineWidth bounds one rendered body line while eliding.
//
// Line-based elision alone does not bound a body: a prompt projection is a
// single line of JSON tens of kilobytes long, and showing "the first twelve
// lines" of it shows all of it. Capping the width too is what makes the
// elided form actually short, which was the point.
const ElidedLineWidth = 200

func clipLine(line string, eliding bool) string {
	if !eliding {
		return line
	}
	runes := []rune(line)
	if len(runes) <= ElidedLineWidth {
		return line
	}
	return string(runes[:ElidedLineWidth]) + fmt.Sprintf(
		" ... [%d more characters on this line]", len(runes)-ElidedLineWidth)
}

func renderDuration(duration time.Duration) string {
	if duration <= 0 {
		return "not measured"
	}
	return duration.Round(time.Millisecond).String()
}

// renderUsage reduces a redacted usage document to the counts a reader wants.
//
// It reports "unknown" rather than zero for a missing document: a turn whose
// token cost was never recorded and a turn that genuinely cost nothing are
// different facts, and showing both as zero erases the difference.
func renderUsage(usageJSON string) string {
	trimmed := strings.TrimSpace(usageJSON)
	if trimmed == "" || trimmed == "null" || trimmed == "{}" {
		return "unknown"
	}
	var usage struct {
		Known           *bool   `json:"Known"`
		Source          string  `json:"Source"`
		InputTokens     *uint64 `json:"InputTokens"`
		OutputTokens    *uint64 `json:"OutputTokens"`
		ReasoningTokens *uint64 `json:"ReasoningTokens"`
	}
	if err := json.Unmarshal([]byte(trimmed), &usage); err != nil {
		return collapse(trimmed)
	}
	// An explicitly unknown usage document is reported as unknown even though
	// it carries zeros. Showing those zeros would state a cost the provider
	// never reported.
	if usage.Known != nil && !*usage.Known {
		return "unknown (not reported)"
	}
	if usage.InputTokens == nil || usage.OutputTokens == nil {
		return collapse(trimmed)
	}
	rendered := fmt.Sprintf("in %d, out %d", *usage.InputTokens, *usage.OutputTokens)
	if usage.ReasoningTokens != nil && *usage.ReasoningTokens > 0 {
		rendered += fmt.Sprintf(", reasoning %d", *usage.ReasoningTokens)
	}
	if usage.Source != "" {
		rendered += " (" + usage.Source + ")"
	}
	return rendered
}

func orUnknown(value string) string {
	if strings.TrimSpace(value) == "" {
		return "unknown"
	}
	return value
}

func shortHash(hash string) string {
	if len(hash) <= 12 {
		return hash
	}
	return hash[:12]
}

// collapse folds a value onto one line so a header stays scannable.
func collapse(value string) string {
	const limit = 200
	flattened := strings.Join(strings.Fields(value), " ")
	if len(flattened) <= limit {
		return flattened
	}
	return flattened[:limit] + "..."
}
