package runtranscript

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// planningTurnFixture builds one complete planning turn record.
func planningTurnFixture(ordinal int, identifier string, verdict Verdict) TurnRecord {
	return TurnRecord{
		Ref:                 "planning_phase_turns#" + identifier,
		Ordinal:             ordinal,
		Phase:               PhasePlanning,
		PlanningPhase:       "interface",
		GraphID:             "graph-1",
		PredecessorRevision: 2,
		Model:               "gpt-fixture",
		Effort:              "high",
		Verdict:             verdict,
		Prompt: Body{
			Kind: BodyFull, Text: "prompt for " + identifier,
			SHA256: strings.Repeat("a", 64), Bytes: 20,
		},
		Schema: Body{Kind: BodyFull, Text: `{"type":"object"}`, Bytes: 17},
		Reply: Body{
			Kind: BodyFull, Text: "reply from " + identifier,
			SHA256: strings.Repeat("b", 64), Bytes: 20,
		},
	}
}

func rejectedVerdict(reason string) Verdict {
	return Verdict{Label: "rejected:semantic", Reason: reason, Basis: BasisTurnRecord}
}

func acceptedVerdict() Verdict {
	return Verdict{Label: LabelAccepted, Basis: BasisTurnRecord}
}

// exportFixture runs Export and returns the decoded lines of both corpora.
func exportFixture(t *testing.T, transcript Transcript) ([]SupervisedExample, []PreferencePair, ExportResult) {
	t.Helper()
	var supervised, preference strings.Builder
	result, err := Export(transcript, &supervised, &preference)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	return decodeLines[SupervisedExample](t, supervised.String()),
		decodeLines[PreferencePair](t, preference.String()), result
}

func decodeLines[T any](t *testing.T, payload string) []T {
	t.Helper()
	var decoded []T
	for _, line := range strings.Split(strings.TrimSpace(payload), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var value T
		if err := json.Unmarshal([]byte(line), &value); err != nil {
			t.Fatalf("decode %q: %v", line, err)
		}
		decoded = append(decoded, value)
	}
	return decoded
}

// TestPIPE168bSupervisedCorpusCarriesOnlyAcceptedTurns checks the SFT shape and
// the provenance every line must carry.
func TestPIPE168bSupervisedCorpusCarriesOnlyAcceptedTurns(t *testing.T) {
	transcript := Transcript{
		RunID: "run-1",
		Turns: []TurnRecord{
			planningTurnFixture(1, "turn-rejected", rejectedVerdict("contract violation")),
			planningTurnFixture(2, "turn-accepted", acceptedVerdict()),
		},
	}
	supervised, _, result := exportFixture(t, transcript)
	if result.SupervisedExamples != 1 || len(supervised) != 1 {
		t.Fatalf("supervised examples = %d (%d lines), want exactly the accepted turn",
			result.SupervisedExamples, len(supervised))
	}
	example := supervised[0]
	if len(example.Messages) != 3 {
		t.Fatalf("messages = %d, want schema, prompt, reply", len(example.Messages))
	}
	if example.Messages[0].Role != "system" ||
		example.Messages[1].Role != "user" ||
		example.Messages[2].Role != "assistant" {
		t.Fatalf("roles = %v", example.Messages)
	}
	if example.Messages[1].Content != "prompt for turn-accepted" {
		t.Fatalf("user content = %q", example.Messages[1].Content)
	}
	if example.Messages[2].Content != "reply from turn-accepted" {
		t.Fatalf("assistant content = %q", example.Messages[2].Content)
	}
	if example.Meta.Verdict != LabelAccepted || example.Meta.Run != "run-1" {
		t.Fatalf("meta = %+v", example.Meta)
	}
	if example.Meta.TurnRef != "planning_phase_turns#turn-accepted" {
		t.Fatalf("turn ref = %q, want the durable row it came from", example.Meta.TurnRef)
	}
}

// TestPIPE168bPreferencePairsNeedARejectionThenALaterAcceptance covers the DPO
// shape and, critically, the rung-6 case where a frontier holds only
// rejections and must therefore yield nothing.
func TestPIPE168bPreferencePairsNeedARejectionThenALaterAcceptance(t *testing.T) {
	t.Run("rejection then acceptance yields one pair", func(t *testing.T) {
		transcript := Transcript{
			RunID: "run-1",
			Turns: []TurnRecord{
				planningTurnFixture(1, "turn-rejected", rejectedVerdict("contract violation")),
				planningTurnFixture(2, "turn-accepted", acceptedVerdict()),
			},
		}
		_, pairs, result := exportFixture(t, transcript)
		if result.PreferencePairs != 1 || len(pairs) != 1 {
			t.Fatalf("pairs = %d (%d lines), want one", result.PreferencePairs, len(pairs))
		}
		pair := pairs[0]
		if pair.Chosen != "reply from turn-accepted" {
			t.Fatalf("chosen = %q", pair.Chosen)
		}
		if pair.Rejected != "reply from turn-rejected" {
			t.Fatalf("rejected = %q", pair.Rejected)
		}
		if pair.Meta.RejectedReason != "contract violation" {
			t.Fatalf("rejected reason = %q", pair.Meta.RejectedReason)
		}
		if pair.Meta.PredecessorRevision != 2 || pair.Meta.PlanningPhase != "interface" {
			t.Fatalf("frontier meta = %+v", pair.Meta)
		}
	})

	t.Run("every turn rejected yields nothing", func(t *testing.T) {
		transcript := Transcript{
			RunID: "run-6",
			Turns: []TurnRecord{
				planningTurnFixture(1, "turn-a", rejectedVerdict("contract violation")),
				planningTurnFixture(2, "turn-b", rejectedVerdict("contract violation")),
				planningTurnFixture(3, "turn-c", rejectedVerdict("contract violation")),
			},
		}
		supervised, pairs, result := exportFixture(t, transcript)
		if result.PreferencePairs != 0 || len(pairs) != 0 {
			t.Fatalf("pairs = %d, want none when nothing was accepted", result.PreferencePairs)
		}
		if result.SupervisedExamples != 0 || len(supervised) != 0 {
			t.Fatalf("supervised = %d, want none", result.SupervisedExamples)
		}
		if !containsSubstring(result.Notes, "no frontier in this run holds both") {
			t.Fatalf("notes did not explain the empty corpus: %v", result.Notes)
		}
	})

	t.Run("an acceptance before a rejection is not a pair", func(t *testing.T) {
		transcript := Transcript{
			RunID: "run-1",
			Turns: []TurnRecord{
				planningTurnFixture(1, "turn-accepted", acceptedVerdict()),
				planningTurnFixture(2, "turn-rejected", rejectedVerdict("later refusal")),
			},
		}
		_, pairs, _ := exportFixture(t, transcript)
		if len(pairs) != 0 {
			t.Fatalf("pairs = %d, want none; history was read backwards", len(pairs))
		}
	})

	t.Run("a different frontier is never paired", func(t *testing.T) {
		other := planningTurnFixture(2, "turn-accepted", acceptedVerdict())
		other.PredecessorRevision = 7
		transcript := Transcript{
			RunID: "run-1",
			Turns: []TurnRecord{
				planningTurnFixture(1, "turn-rejected", rejectedVerdict("contract violation")),
				other,
			},
		}
		_, pairs, _ := exportFixture(t, transcript)
		if len(pairs) != 0 {
			t.Fatalf("pairs = %d, want none across frontiers", len(pairs))
		}
	})
}

// TestPIPE168bExportRefusesAnAcceptedTurnWithAnEmptyBody is the substitution
// refusal: an empty assistant message is worse than one fewer example.
func TestPIPE168bExportRefusesAnAcceptedTurnWithAnEmptyBody(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		mutate  func(*TurnRecord)
		wantRef string
	}{
		{
			name:    "empty reply",
			mutate:  func(turn *TurnRecord) { turn.Reply = Body{Kind: BodyFull, Text: ""} },
			wantRef: "reply",
		},
		{
			name:    "absent reply",
			mutate:  func(turn *TurnRecord) { turn.Reply = Body{Kind: BodyAbsent} },
			wantRef: "reply",
		},
		{
			name:    "whitespace prompt",
			mutate:  func(turn *TurnRecord) { turn.Prompt = Body{Kind: BodyFull, Text: "   \n"} },
			wantRef: "prompt",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			turn := planningTurnFixture(1, "turn-accepted", acceptedVerdict())
			testCase.mutate(&turn)
			var supervised, preference strings.Builder
			_, err := Export(Transcript{RunID: "run-1", Turns: []TurnRecord{turn}},
				&supervised, &preference)
			if !errors.Is(err, ErrEmptyRedactedBody) {
				t.Fatalf("error = %v, want ErrEmptyRedactedBody", err)
			}
			if !strings.Contains(err.Error(), testCase.wantRef) {
				t.Fatalf("error = %v, want it to name the %s", err, testCase.wantRef)
			}
			if !strings.Contains(err.Error(), "turn-accepted") {
				t.Fatalf("error = %v, want it to name the offending row", err)
			}
		})
	}
}

// TestPIPE168bCodingRoundsNeverEnterTheSupervisedCorpus states the PIPE-168c
// boundary as an assertion rather than as a comment.
func TestPIPE168bCodingRoundsNeverEnterTheSupervisedCorpus(t *testing.T) {
	coding := TurnRecord{
		Ref: "agent_prompt_projections#projection-1", Ordinal: 1, Phase: PhaseCoding,
		Round: 1, Attempt: 1, Model: "gpt-fixture",
		Prompt:  Body{Kind: BodyProjection, Text: `{"round":1}`, Bytes: 11},
		Reply:   Body{Kind: BodySummary, Text: "redacted terminal model response observed"},
		Verdict: codingVerdict([]GateOutcome{{Stage: 1, Name: "checks", State: "satisfied"}}),
	}
	supervised, pairs, result := exportFixture(t, Transcript{
		RunID: "run-1", Turns: []TurnRecord{coding},
	})
	if len(supervised) != 0 || result.SupervisedExamples != 0 {
		t.Fatalf("supervised = %d, want none from a coding round", result.SupervisedExamples)
	}
	if len(pairs) != 0 {
		t.Fatalf("pairs = %d, want none from a coding round", len(pairs))
	}
	if !containsSubstring(result.Notes, "PIPE-168c") {
		t.Fatalf("notes did not name the capture gap: %v", result.Notes)
	}
}

// TestPIPE168bPreferenceMetaReportsWhetherThePromptsMatched preserves the
// distinction a consumer needs: a repair prompt is not the rejected turn's
// prompt, and silently pretending otherwise would mislabel the pair.
func TestPIPE168bPreferenceMetaReportsWhetherThePromptsMatched(t *testing.T) {
	rejected := planningTurnFixture(1, "turn-rejected", rejectedVerdict("contract violation"))
	accepted := planningTurnFixture(2, "turn-accepted", acceptedVerdict())
	accepted.Prompt.SHA256 = strings.Repeat("c", 64)
	_, pairs, _ := exportFixture(t, Transcript{
		RunID: "run-1", Turns: []TurnRecord{rejected, accepted},
	})
	if len(pairs) != 1 {
		t.Fatalf("pairs = %d, want one", len(pairs))
	}
	if pairs[0].Meta.PromptIdentical {
		t.Fatal("differing prompts were reported as identical")
	}

	accepted.Prompt.SHA256 = rejected.Prompt.SHA256
	_, samePairs, _ := exportFixture(t, Transcript{
		RunID: "run-1", Turns: []TurnRecord{rejected, accepted},
	})
	if len(samePairs) != 1 || !samePairs[0].Meta.PromptIdentical {
		t.Fatalf("identical prompts were not reported as such: %+v", samePairs)
	}
}

func containsSubstring(values []string, want string) bool {
	for _, value := range values {
		if strings.Contains(value, want) {
			return true
		}
	}
	return false
}
