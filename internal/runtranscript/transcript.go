// Package runtranscript reconstructs the ordered model turns of one retained
// run: the prompt each turn was given, the reply it produced, and the verdict
// that judged it.
//
// It exists because the harness's process was observable only as a 7.6MB
// report that dumped every durable row at one altitude (PIPE-168). A person
// asking "what did the model see, what did it say, and why was that rejected"
// could not get an answer from it. The transcript answers exactly that
// question and nothing else.
//
// Two honesty rules govern everything here.
//
// First, content is redacted-only. Every body this package returns was
// redacted before it was persisted; there is no unredacted form for it to
// reach, so an export can quote a prompt without a second redaction pass.
//
// Second, a verdict is never invented. A planning turn carries its own decode
// and semantic results, so its verdict is a fact. A coding round carries none:
// its verdict is derived from the gate outcomes of the attempt it belongs to,
// via time adjacency, and the derivation is recorded on the record so a reader
// can see it was derived. Where adjacency cannot support a label, the label is
// unknown -- which is a real answer, and the only one available.
package runtranscript

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// ErrEmptyRedactedBody reports that a body a caller required was stored empty.
//
// Export refuses rather than substituting. A corpus line whose assistant
// content is the empty string trains a model to answer nothing, and a
// placeholder that reads like text trains it to answer the placeholder. Both
// are worse than one fewer example.
var ErrEmptyRedactedBody = errors.New("runtranscript: redacted body is empty")

// Phase distinguishes the two loops that call a model.
type Phase string

const (
	// PhasePlanning is one adaptive-planning turn: full prompt, full schema,
	// full reply, and a verdict the turn recorded about itself.
	PhasePlanning Phase = "planning"
	// PhaseCoding is one coding-loop round: a full prompt projection, and a
	// reply that survives only as a summary and a content hash until
	// PIPE-168c lands full capture.
	PhaseCoding Phase = "coding"
)

// BodyKind says what a body actually is, so a reader never mistakes a summary
// for the text it summarizes.
type BodyKind string

const (
	// BodyFull is the complete redacted text as the model sent or received it.
	BodyFull BodyKind = "full"
	// BodyProjection is the complete redacted prompt projection, which is what
	// the coding loop durably records in place of the assembled prompt string.
	BodyProjection BodyKind = "projection"
	// BodySummary is a one-line redacted description plus a content hash. It
	// is evidence that a reply arrived and how large it was, not the reply.
	BodySummary BodyKind = "summary"
	// BodyAbsent means no durable record of this body exists.
	BodyAbsent BodyKind = "absent"
)

// Body is one prompt, schema, or reply as it survives in the database.
type Body struct {
	Kind   BodyKind
	Text   string
	SHA256 string
	Bytes  int
	// Note explains a Kind other than full, in the reader's terms rather than
	// the schema's. It is empty for a full body.
	Note string
}

// Complete reports whether this body carries quotable text.
func (body Body) Complete() bool {
	return (body.Kind == BodyFull || body.Kind == BodyProjection) &&
		strings.TrimSpace(body.Text) != ""
}

// Verdict labels are the closed vocabulary this package may assign.
const (
	// LabelAccepted means the harness took the turn's work.
	LabelAccepted = "accepted"
	// LabelRejectedPrefix precedes the reason a turn was refused.
	LabelRejectedPrefix = "rejected:"
	// LabelProducedWorkPrefix precedes the gate outcomes that judged the work
	// a coding round produced. It is deliberately not "accepted": gates
	// passing on the attempt a round belongs to is not the same claim as the
	// round's own output having been accepted, and collapsing the two would
	// put unearned examples into a training corpus.
	LabelProducedWorkPrefix = "produced-work-judged-by:"
	// LabelUnknown means nothing durable judged this turn, or the adjacency
	// needed to attribute a judgement to it does not hold.
	LabelUnknown = "unknown"
)

// VerdictBasis names how a label was established.
type VerdictBasis string

const (
	// BasisTurnRecord means the turn's own row carries the verdict.
	BasisTurnRecord VerdictBasis = "turn-record"
	// BasisAttemptAdjacency means the verdict was derived from the gate
	// outcomes of the attempt whose span contains the turn.
	BasisAttemptAdjacency VerdictBasis = "attempt-adjacency"
	// BasisNone means no basis was available and the label is unknown.
	BasisNone VerdictBasis = "none"
)

// GateOutcome is one stage verdict that judged a coding round's work.
type GateOutcome struct {
	Stage          pipeline.Number
	Name           string
	State          pipeline.State
	Gate           string
	DetailRedacted string
}

// Verdict is what judged one turn, and on what authority.
type Verdict struct {
	Label string
	// Reason is the redacted rejection or gate detail, empty when the turn was
	// accepted or never judged.
	Reason string
	Basis  VerdictBasis
	// Gates is the per-stage detail behind a produced-work-judged-by label.
	Gates []GateOutcome
}

// Accepted reports whether the turn's own record says its work was taken. It
// is deliberately narrow: a coding round whose attempt passed every gate is
// not accepted by this test, because no row says the round's output was.
func (verdict Verdict) Accepted() bool { return verdict.Label == LabelAccepted }

// TurnRecord is one model turn with everything needed to read or train on it.
type TurnRecord struct {
	// Ref is the durable row this turn was read from, in the runmonitor
	// table#id convention, so any line of a transcript can be taken back to
	// the record that produced it.
	Ref     string
	Ordinal int
	Phase   Phase
	// PlanningPhase is the adaptive-planning phase name (interface,
	// semantics, ...), empty for a coding round.
	PlanningPhase string
	// Subject is the planning turn's subject line, empty for a coding round.
	Subject string
	// Round is the coding loop's round counter, zero for a planning turn. It
	// restarts at one with each attempt.
	Round uint64
	// Attempt is the pipeline attempt this turn belongs to. Zero means the
	// attempt could not be established.
	Attempt uint64
	// GraphID and PredecessorRevision locate a planning turn on its frontier.
	// Two turns sharing all three of graph, phase, and predecessor revision
	// answered the same question, which is what makes them comparable.
	GraphID             string
	PredecessorRevision uint64
	AcceptedRevision    uint64
	State               string
	Model               string
	Effort              string
	Provider            string
	Prompt              Body
	Schema              Body
	Reply               Body
	Verdict             Verdict
	UsageJSON           string
	StartedAt           time.Time
	FinishedAt          time.Time
}

// Duration reports the turn's measured span, or zero when it was not measured.
func (turn TurnRecord) Duration() time.Duration {
	if turn.StartedAt.IsZero() || turn.FinishedAt.IsZero() ||
		turn.FinishedAt.Before(turn.StartedAt) {
		return 0
	}
	return turn.FinishedAt.Sub(turn.StartedAt)
}

// Transcript is one run's ordered turns plus the caveats that apply to them.
type Transcript struct {
	TaskID domain.TaskID
	RunID  string
	Turns  []TurnRecord
	// Notes are the honest limitations of this particular transcript: how many
	// coding replies were never captured, whether a read hit its limit. They
	// are rendered with the transcript rather than kept for the code, because
	// a reader who does not see them will read absence as silence.
	Notes []string
	// Truncated reports that a read reached storage.TurnTranscriptReadLimit
	// and this transcript is therefore incomplete.
	Truncated bool
}

// codingReplyLinkWindow bounds how far before a prompt projection this package
// will look for the response evidence belonging to the same round.
//
// The coordinator writes a round's projection immediately after that round's
// terminal response evidence, so the true gap is sub-second. The window is
// generous by three orders of magnitude and still refuses the four-hour gaps
// that a nearest-preceding search finds when a round genuinely has no captured
// reply. Widening it would not recover more replies; it would attach one
// reply to many rounds, which is the exact fabrication this package refuses.
const codingReplyLinkWindow = 5 * time.Second

// Load reconstructs one run's turn transcript.
//
// It reads only. Every projection it builds comes from a durable row, and
// where a row does not exist the transcript says so rather than filling the
// gap.
func Load(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID string,
) (Transcript, error) {
	if repositories == nil {
		return Transcript{}, errors.New("runtranscript: a transcript read requires repositories")
	}
	if taskID.IsZero() || strings.TrimSpace(runID) == "" {
		return Transcript{}, errors.New("runtranscript: task and run must identify a transcript")
	}
	transcript := Transcript{TaskID: taskID, RunID: runID}

	planning, err := loadPlanningTurns(ctx, repositories, taskID, runID)
	if err != nil {
		return Transcript{}, err
	}
	attempts, err := loadAttemptSpans(ctx, repositories, taskID, runID)
	if err != nil {
		return Transcript{}, err
	}
	coding, codingNotes, err := loadCodingTurns(ctx, repositories, taskID, runID, attempts)
	if err != nil {
		return Transcript{}, err
	}

	turns := append(planning, coding...)
	sort.SliceStable(turns, func(first, second int) bool {
		if !turns[first].StartedAt.Equal(turns[second].StartedAt) {
			return turns[first].StartedAt.Before(turns[second].StartedAt)
		}
		return turns[first].Ref < turns[second].Ref
	})
	for index := range turns {
		turns[index].Ordinal = index + 1
	}
	transcript.Turns = turns
	transcript.Notes = append(transcript.Notes, codingNotes...)
	if len(planning) >= storage.TurnTranscriptReadLimit ||
		len(coding) >= storage.TurnTranscriptReadLimit {
		transcript.Truncated = true
		transcript.Notes = append(transcript.Notes,
			"a turn read reached its bound; this transcript is incomplete")
	}
	return transcript, nil
}

// loadPlanningTurns builds the planning half, where every field is a fact the
// turn's own row carries.
func loadPlanningTurns(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID string,
) ([]TurnRecord, error) {
	inspection, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectPlanningPhaseTurn,
		TaskID: taskID.String(),
		RunID:  runID,
		Limit:  storage.MaximumInspectionLimit,
	})
	if err != nil {
		return nil, fmt.Errorf("runtranscript: inspect planning turns: %w", err)
	}
	bodies, err := repositories.ListPlanningTurnBodiesForRun(ctx, taskID, runID)
	if err != nil {
		return nil, fmt.Errorf("runtranscript: read planning turn bodies: %w", err)
	}
	byTurn := make(map[string]storage.PlanningTurnBody, len(bodies))
	for _, body := range bodies {
		byTurn[body.TurnID] = body
	}

	turns := make([]TurnRecord, 0, len(inspection.Rows))
	for _, row := range inspection.Rows {
		fields := row.Fields
		identifier := fields["id"]
		body := byTurn[identifier]
		turn := TurnRecord{
			Ref:                 "planning_phase_turns#" + identifier,
			Phase:               PhasePlanning,
			PlanningPhase:       fields["phase"],
			Subject:             fields["subject"],
			GraphID:             fields["graph_id"],
			PredecessorRevision: parseUnsigned(fields["predecessor_revision"]),
			AcceptedRevision:    parseUnsigned(fields["accepted_revision"]),
			State:               fields["state"],
			Model:               fields["model_identifier"],
			Effort:              fields["model_effort"],
			Provider:            fields["producer_provider"],
			UsageJSON:           fields["usage_redacted_json"],
			StartedAt:           parseMicros(fields["created_at_unix_micros"]),
			FinishedAt:          parseMicros(fields["updated_at_unix_micros"]),
			Prompt: Body{
				Kind:   BodyFull,
				Text:   body.PromptRedacted,
				SHA256: body.PromptSHA256,
				Bytes:  len(body.PromptRedacted),
			},
			Schema: Body{
				Kind:   BodyFull,
				Text:   body.SchemaRedactedJSON,
				SHA256: body.SchemaSHA256,
				Bytes:  len(body.SchemaRedactedJSON),
			},
		}
		if strings.TrimSpace(body.ReplyRedacted) == "" {
			turn.Reply = Body{
				Kind: BodyAbsent,
				Note: "the turn recorded no reply; it was dispatched and did not return one",
			}
		} else {
			turn.Reply = Body{
				Kind:   BodyFull,
				Text:   body.ReplyRedacted,
				SHA256: body.ReplySHA256,
				Bytes:  len(body.ReplyRedacted),
			}
		}
		turn.Verdict = planningVerdict(fields)
		turns = append(turns, turn)
	}
	return turns, nil
}

// planningVerdict reads a planning turn's own judgement off its row.
//
// The state column is authoritative for whether the work was taken. The decode
// and semantic columns say which check refused it, which is the part a person
// reading a rejection actually wants and the part a preference pair needs.
func planningVerdict(fields map[string]string) Verdict {
	switch fields["state"] {
	case "accepted":
		return Verdict{Label: LabelAccepted, Basis: BasisTurnRecord}
	case "rejected":
		reason := "unspecified"
		switch {
		case fields["decode_result"] == "rejected":
			reason = "decode"
		case fields["semantic_result"] == "rejected":
			reason = "semantic"
		}
		return Verdict{
			Label:  LabelRejectedPrefix + reason,
			Reason: fields["rejection_redacted"],
			Basis:  BasisTurnRecord,
		}
	case "responded":
		return Verdict{
			Label:  LabelUnknown,
			Reason: "a reply was recorded and no accept or reject decision followed it",
			Basis:  BasisTurnRecord,
		}
	case "dispatched":
		return Verdict{
			Label:  LabelUnknown,
			Reason: "the turn was dispatched and never returned",
			Basis:  BasisTurnRecord,
		}
	default:
		return Verdict{Label: LabelUnknown, Basis: BasisNone}
	}
}

// attemptSpan is one pipeline attempt and the gate outcomes it recorded.
type attemptSpan struct {
	Attempt  uint64
	StartsAt time.Time
	Gates    []GateOutcome
}

// loadAttemptSpans reads every retained attempt of one run, oldest first.
//
// The span an attempt owns runs from its earliest recorded stage start until
// the next attempt's, because attempt numbers advance monotonically and a
// stage's own finish time says nothing about when the attempt ended. That
// partition is the whole adjacency: it is coarse, it is stated, and it never
// claims more than "this round happened while attempt N was open".
func loadAttemptSpans(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID string,
) ([]attemptSpan, error) {
	last, err := repositories.LastPipelineAttemptForRun(ctx, taskID, runID)
	if err != nil {
		return nil, fmt.Errorf("runtranscript: read last attempt: %w", err)
	}
	spans := make([]attemptSpan, 0, last)
	for attempt := uint64(1); attempt <= last; attempt++ {
		stages, err := repositories.ListPipelineStagesForRun(ctx, taskID, runID, attempt)
		if err != nil {
			return nil, fmt.Errorf("runtranscript: read attempt %d stages: %w", attempt, err)
		}
		if len(stages) == 0 {
			continue
		}
		span := attemptSpan{Attempt: attempt}
		for _, stage := range stages {
			if !stage.StartedAt.IsZero() &&
				(span.StartsAt.IsZero() || stage.StartedAt.Before(span.StartsAt)) {
				span.StartsAt = stage.StartedAt
			}
			span.Gates = append(span.Gates, GateOutcome{
				Stage:          stage.Stage,
				Name:           stage.Name,
				State:          stage.State,
				Gate:           stage.Gate,
				DetailRedacted: stage.DetailRedacted,
			})
		}
		if span.StartsAt.IsZero() {
			continue
		}
		spans = append(spans, span)
	}
	sort.SliceStable(spans, func(first, second int) bool {
		return spans[first].StartsAt.Before(spans[second].StartsAt)
	})
	return spans, nil
}

// attemptAt returns the attempt whose span contains an instant, or nil when
// the instant precedes every recorded attempt.
func attemptAt(spans []attemptSpan, at time.Time) *attemptSpan {
	var found *attemptSpan
	for index := range spans {
		if spans[index].StartsAt.After(at) {
			break
		}
		found = &spans[index]
	}
	return found
}

// loadCodingTurns builds the coding half and reports what it could not build.
func loadCodingTurns(
	ctx context.Context,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	runID string,
	spans []attemptSpan,
) ([]TurnRecord, []string, error) {
	projections, err := repositories.ListPromptProjectionsForRun(ctx, taskID, runID)
	if err != nil {
		return nil, nil, fmt.Errorf("runtranscript: read prompt projections: %w", err)
	}
	evidence, err := repositories.ListModelResponseEvidenceForRun(ctx, taskID, runID)
	if err != nil {
		return nil, nil, fmt.Errorf("runtranscript: read response evidence: %w", err)
	}
	links := linkCodingReplies(projections, evidence)

	turns := make([]TurnRecord, 0, len(projections))
	unlinked := 0
	for _, projection := range projections {
		turn := TurnRecord{
			Ref:        "agent_prompt_projections#" + projection.ID,
			Phase:      PhaseCoding,
			Round:      projection.Round,
			Model:      projection.ModelIdentifier,
			Provider:   projection.ProviderAdapter,
			StartedAt:  projection.CreatedAt,
			FinishedAt: projection.CreatedAt,
			Prompt: Body{
				Kind:   BodyProjection,
				Text:   projection.ProjectionRedactedJSON,
				SHA256: projection.ProjectionSHA256,
				Bytes:  int(projection.TotalProjectionBytes),
			},
			Schema: Body{
				Kind: BodyAbsent,
				Note: "the coding loop records no response schema beside its prompt projection",
			},
		}
		if reply, ok := links[projection.ID]; ok {
			turn.Reply = Body{
				Kind:   BodySummary,
				Text:   reply.SummaryRedacted,
				SHA256: reply.ContentSHA256,
				Bytes:  int(reply.ByteCount),
				Note: "summary and content hash only; the full redacted coding reply " +
					"is not durably captured until PIPE-168c lands",
			}
			if !reply.StartedAt.IsZero() {
				turn.StartedAt = reply.StartedAt
			}
			if !reply.CompletedAt.IsZero() {
				turn.FinishedAt = reply.CompletedAt
			}
		} else {
			unlinked++
			turn.Reply = Body{
				Kind: BodyAbsent,
				Note: "no terminal response evidence adjoins this round; the reply " +
					"was never durably recorded",
			}
		}
		if span := attemptAt(spans, turn.StartedAt); span != nil {
			turn.Attempt = span.Attempt
			turn.Verdict = codingVerdict(span.Gates)
		} else {
			turn.Verdict = Verdict{
				Label:  LabelUnknown,
				Reason: "this round precedes every recorded attempt, so no gate outcome can be attributed to it",
				Basis:  BasisNone,
			}
		}
		turns = append(turns, turn)
	}
	var notes []string
	if restarts := roundRestartsWithinAnAttempt(turns); restarts > 0 {
		notes = append(notes, fmt.Sprintf(
			"%d attempts contain more than one model invocation sequence: the round "+
				"counter restarts within an attempt, so a round number repeats there. "+
				"The projection rows carry no attempt column, so this is what the "+
				"durable record supports, not a numbering fault", restarts))
	}
	if unlinked > 0 {
		notes = append(notes, fmt.Sprintf(
			"%d of %d coding rounds have no durable reply of any kind; their replies "+
				"were never recorded and cannot be recovered (PIPE-168c)",
			unlinked, len(projections)))
	}
	if len(projections) > 0 {
		notes = append(notes,
			"every coding reply shown is a redacted summary plus a content hash, "+
				"never the text the model wrote")
	}
	return turns, notes, nil
}

// roundRestartsWithinAnAttempt counts attempts whose round counter goes
// backwards, which happens when one attempt drives the model more than once.
//
// It is reported rather than corrected. A reader who sees round 1 twice under
// attempt 3 will otherwise take it for a numbering bug and stop trusting the
// transcript, when it is a true statement about how that attempt ran.
func roundRestartsWithinAnAttempt(turns []TurnRecord) int {
	previous := make(map[uint64]uint64, len(turns))
	restarted := make(map[uint64]bool, len(turns))
	for _, turn := range turns {
		if turn.Phase != PhaseCoding || turn.Attempt == 0 {
			continue
		}
		if last, seen := previous[turn.Attempt]; seen && turn.Round <= last {
			restarted[turn.Attempt] = true
		}
		previous[turn.Attempt] = turn.Round
	}
	return len(restarted)
}

// linkCodingReplies pairs each prompt projection with the response evidence of
// its own round, and refuses every pairing it cannot make one-to-one.
//
// The rule is: same run, same model, evidence recorded at or just before the
// projection, within codingReplyLinkWindow, and each evidence row claimed by
// at most one projection. The injectivity is the load-bearing half. Without
// it a run with three hundred rounds and eighty captured responses would
// attach the same eighty replies to round after round, and every one of those
// pairs would read as a genuine record of what the model said.
func linkCodingReplies(
	projections []storage.PromptProjectionRecord,
	evidence []storage.ModelResponseEvidenceRecord,
) map[string]storage.ModelResponseEvidenceRecord {
	links := make(map[string]storage.ModelResponseEvidenceRecord)
	claimed := make(map[string]bool, len(evidence))
	for _, projection := range projections {
		var best *storage.ModelResponseEvidenceRecord
		for index := range evidence {
			candidate := &evidence[index]
			if claimed[candidate.EvidenceID] {
				continue
			}
			if candidate.ModelIdentifier != projection.ModelIdentifier {
				continue
			}
			if candidate.CreatedAt.After(projection.CreatedAt) {
				continue
			}
			if projection.CreatedAt.Sub(candidate.CreatedAt) > codingReplyLinkWindow {
				continue
			}
			if best == nil || candidate.CreatedAt.After(best.CreatedAt) {
				best = candidate
			}
		}
		if best == nil {
			continue
		}
		claimed[best.EvidenceID] = true
		links[projection.ID] = *best
	}
	return links
}

// codingVerdict summarizes the gate outcomes of the attempt a round belongs to.
//
// The label never says accepted. What the gates judged is the attempt's work,
// of which this round is one contribution among several, and no durable row
// attributes a gate outcome to an individual round. Saying "produced work
// judged by" states exactly the relationship that exists.
func codingVerdict(gates []GateOutcome) Verdict {
	if len(gates) == 0 {
		return Verdict{
			Label:  LabelUnknown,
			Reason: "the attempt containing this round recorded no stage outcome",
			Basis:  BasisAttemptAdjacency,
		}
	}
	counts := make(map[pipeline.State]int, 4)
	var firstFailure string
	for _, gate := range gates {
		counts[gate.State]++
		if gate.State == pipeline.StateFailed && firstFailure == "" {
			firstFailure = gate.Name + ": " + gate.DetailRedacted
		}
	}
	states := make([]string, 0, len(counts))
	for state := range counts {
		states = append(states, string(state))
	}
	sort.Strings(states)
	parts := make([]string, 0, len(states))
	for _, state := range states {
		parts = append(parts, fmt.Sprintf("%s=%d", state, counts[pipeline.State(state)]))
	}
	return Verdict{
		Label:  LabelProducedWorkPrefix + strings.Join(parts, ","),
		Reason: firstFailure,
		Basis:  BasisAttemptAdjacency,
		Gates:  gates,
	}
}

func parseUnsigned(value string) uint64 {
	parsed, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0
	}
	return parsed
}

func parseMicros(value string) time.Time {
	micros, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil || micros <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(micros).UTC()
}
