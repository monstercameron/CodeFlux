package runtranscript

import (
	"context"
	"strings"
	"testing"
)

// loadSeededTranscript seeds a run and reads it back as a transcript.
func loadSeededTranscript(t *testing.T) Transcript {
	t.Helper()
	repositories, taskID, runID := seedTranscriptFixture(t)
	transcript, err := Load(context.Background(), repositories, taskID, runID)
	if err != nil {
		t.Fatalf("load seeded transcript: %v", err)
	}
	return transcript
}

// splitByPhase separates the two halves of a transcript.
func splitByPhase(turns []TurnRecord) (planning, coding []TurnRecord) {
	for _, turn := range turns {
		switch turn.Phase {
		case PhasePlanning:
			planning = append(planning, turn)
		case PhaseCoding:
			coding = append(coding, turn)
		}
	}
	return planning, coding
}

// TestPIPE168bSeededRunLoadsBothHalvesWithTheirVerdicts drives the whole reader
// against a database seeded through the storage APIs.
//
// The retained rung-6 run cannot cover this: it accepted nothing, so the
// accepted path, the mixed-frontier path, and the attempt-to-round attribution
// across two attempts all go unexercised there.
func TestPIPE168bSeededRunLoadsBothHalvesWithTheirVerdicts(t *testing.T) {
	transcript := loadSeededTranscript(t)
	planning, coding := splitByPhase(transcript.Turns)
	if len(planning) != 3 {
		t.Fatalf("planning turns = %d, want 3", len(planning))
	}
	if len(coding) != 2 {
		t.Fatalf("coding turns = %d, want 2", len(coding))
	}

	// Ordinals are assigned across the whole run in time order, and nothing
	// else in the suite would notice them drifting.
	for index, turn := range transcript.Turns {
		if turn.Ordinal != index+1 {
			t.Fatalf("turn %d carries ordinal %d", index+1, turn.Ordinal)
		}
	}

	accepted, rejected := 0, 0
	for _, turn := range planning {
		if !turn.Prompt.Complete() || !turn.Schema.Complete() || !turn.Reply.Complete() {
			t.Fatalf("%s is missing a body: prompt=%v schema=%v reply=%v",
				turn.Ref, turn.Prompt.Kind, turn.Schema.Kind, turn.Reply.Kind)
		}
		if !strings.HasPrefix(turn.Ref, "planning_phase_turns#") {
			t.Fatalf("planning ref = %q", turn.Ref)
		}
		if turn.Verdict.Basis != BasisTurnRecord {
			t.Fatalf("%s basis = %q", turn.Ref, turn.Verdict.Basis)
		}
		switch {
		case turn.Verdict.Accepted():
			accepted++
		case strings.HasPrefix(turn.Verdict.Label, LabelRejectedPrefix):
			rejected++
			if strings.TrimSpace(turn.Verdict.Reason) == "" {
				t.Fatalf("%s was rejected with no recorded reason", turn.Ref)
			}
		default:
			t.Fatalf("%s carries verdict %q", turn.Ref, turn.Verdict.Label)
		}
	}
	if accepted != 1 || rejected != 2 {
		t.Fatalf("planning verdicts = %d accepted, %d rejected; want 1 and 2",
			accepted, rejected)
	}

	// The accepted turn must come last, or it is not the answer that resolved
	// the frontier and the preference pairing below means nothing.
	if !planning[len(planning)-1].Verdict.Accepted() {
		t.Fatal("the accepted planning turn is not the last on its frontier")
	}
	frontier := planning[0]
	for _, turn := range planning[1:] {
		if turn.GraphID != frontier.GraphID ||
			turn.PlanningPhase != frontier.PlanningPhase ||
			turn.PredecessorRevision != frontier.PredecessorRevision {
			t.Fatalf("%s sits on a different frontier from %s", turn.Ref, frontier.Ref)
		}
	}
}

// TestPIPE168bSeededCodingRoundsAttributeToTheAttemptThatWasOpen exercises the
// attempt partition across a real two-attempt run.
func TestPIPE168bSeededCodingRoundsAttributeToTheAttemptThatWasOpen(t *testing.T) {
	transcript := loadSeededTranscript(t)
	_, coding := splitByPhase(transcript.Turns)
	attempts := make(map[uint64]int, 2)
	summarized, absent := 0, 0
	for _, turn := range coding {
		if turn.Attempt == 0 {
			t.Fatalf("%s was attributed to no attempt", turn.Ref)
		}
		attempts[turn.Attempt]++
		if turn.Verdict.Accepted() {
			t.Fatalf("%s was labelled accepted; no row supports that", turn.Ref)
		}
		if !strings.HasPrefix(turn.Verdict.Label, LabelProducedWorkPrefix) {
			t.Fatalf("%s verdict = %q", turn.Ref, turn.Verdict.Label)
		}
		if turn.Verdict.Basis != BasisAttemptAdjacency {
			t.Fatalf("%s basis = %q", turn.Ref, turn.Verdict.Basis)
		}
		if len(turn.Verdict.Gates) == 0 {
			t.Fatalf("%s carries a gate verdict with no gates", turn.Ref)
		}
		switch turn.Reply.Kind {
		case BodySummary:
			summarized++
		case BodyAbsent:
			absent++
		default:
			t.Fatalf("%s reply = %v; a full coding reply cannot exist yet",
				turn.Ref, turn.Reply.Kind)
		}
	}
	if len(attempts) != 2 {
		t.Fatalf("coding rounds fell into %d attempts, want 2: %v", len(attempts), attempts)
	}
	// The fixture seeds exactly one terminal response evidence row, adjoining
	// the first projection. Linking a second would mean the injectivity rule
	// had stopped holding.
	if summarized != 1 || absent != 1 {
		t.Fatalf("linked replies = %d, unlinked = %d; want one of each", summarized, absent)
	}
	// Attempt 1 failed a gate and attempt 2 did not. The two rounds must
	// therefore carry different verdicts, and the one under attempt 1 must
	// report the failure -- a verdict that ignored the attempt it came from
	// would look identical for both.
	byAttempt := make(map[uint64]TurnRecord, 2)
	for _, turn := range coding {
		byAttempt[turn.Attempt] = turn
	}
	first, ok := byAttempt[1]
	if !ok {
		t.Fatalf("no round was attributed to attempt 1: %v", attempts)
	}
	second, ok := byAttempt[2]
	if !ok {
		t.Fatalf("no round was attributed to attempt 2: %v", attempts)
	}
	if first.Verdict.Label == second.Verdict.Label {
		t.Fatalf("both rounds carry verdict %q despite different attempt outcomes",
			first.Verdict.Label)
	}
	if !strings.Contains(first.Verdict.Label, "failed=1") {
		t.Fatalf("attempt 1's round does not report its attempt's failure: %q",
			first.Verdict.Label)
	}
	if strings.Contains(second.Verdict.Label, "failed") {
		t.Fatalf("attempt 2's round reports a failure its attempt did not have: %q",
			second.Verdict.Label)
	}
}

// TestPIPE168bSeededRunExportsTheAcceptedTurnAndItsPreferencePairs is the
// positive export case, deterministic and independent of any retained artifact.
func TestPIPE168bSeededRunExportsTheAcceptedTurnAndItsPreferencePairs(t *testing.T) {
	transcript := loadSeededTranscript(t)
	supervised, pairs, result := exportFixture(t, transcript)

	if result.SupervisedExamples != 1 || len(supervised) != 1 {
		t.Fatalf("supervised examples = %d, want exactly the accepted planning turn",
			result.SupervisedExamples)
	}
	example := supervised[0]
	if example.Meta.Verdict != LabelAccepted || example.Meta.Phase != string(PhasePlanning) {
		t.Fatalf("meta = %+v", example.Meta)
	}
	if example.Messages[len(example.Messages)-1].Role != "assistant" {
		t.Fatalf("the last message is not the reply: %+v", example.Messages)
	}

	// One acceptance behind two rejections at one frontier is two pairs: the
	// accepted reply is preferred to each refused one.
	if result.PreferencePairs != 2 || len(pairs) != 2 {
		t.Fatalf("preference pairs = %d, want 2", result.PreferencePairs)
	}
	seenRejected := make(map[string]bool, 2)
	for _, pair := range pairs {
		if pair.Chosen == pair.Rejected {
			t.Fatalf("a pair's two sides are identical: %+v", pair.Meta)
		}
		if strings.TrimSpace(pair.Prompt) == "" || strings.TrimSpace(pair.Chosen) == "" ||
			strings.TrimSpace(pair.Rejected) == "" {
			t.Fatalf("a pair carries an empty field: %+v", pair.Meta)
		}
		if !strings.HasPrefix(pair.Meta.RejectedVerdict, LabelRejectedPrefix) {
			t.Fatalf("rejected verdict = %q", pair.Meta.RejectedVerdict)
		}
		if seenRejected[pair.Meta.RejectedTurnRef] {
			t.Fatalf("the same rejection was paired twice: %s", pair.Meta.RejectedTurnRef)
		}
		seenRejected[pair.Meta.RejectedTurnRef] = true
		if pair.Meta.ChosenTurnRef != example.Meta.TurnRef {
			t.Fatalf("pair chose %s but the accepted turn is %s",
				pair.Meta.ChosenTurnRef, example.Meta.TurnRef)
		}
	}
}

// TestPIPE168bSeededRunRendersEveryTurnWithItsProvenance checks the rendered
// form of a run that has something to show, which rung 6 cannot.
func TestPIPE168bSeededRunRendersEveryTurnWithItsProvenance(t *testing.T) {
	transcript := loadSeededTranscript(t)
	var builder strings.Builder
	WriteSections(&builder, Render(transcript, DefaultBodyLineLimit))
	rendered := builder.String()
	for _, required := range []string{
		"TURN TRANSCRIPT",
		"turns: 5 (planning 3, coding 2)",
		"verdicts: accepted 1, rejected 2",
		"verdict: accepted (basis turn-record)",
		"(basis attempt-adjacency)",
		"ref: planning_phase_turns#",
		"ref: agent_prompt_projections#",
		"PROMPT [full,",
		"PROMPT [projection,",
		"REPLY [summary,",
	} {
		if !strings.Contains(rendered, required) {
			t.Fatalf("the rendered transcript omits %q:\n%s", required, rendered)
		}
	}
}
