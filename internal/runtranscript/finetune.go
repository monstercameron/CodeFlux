package runtranscript

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Message is one chat turn in a supervised fine-tuning example.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// SupervisedMeta carries the provenance of one supervised example.
//
// Every field answers a question a corpus reviewer will ask after the fact:
// which run, which row, which model, and on whose authority this example was
// called accepted. A corpus whose lines cannot be traced back to the rows that
// produced them cannot be audited, and an unauditable corpus is one nobody can
// safely retrain on.
type SupervisedMeta struct {
	Phase         string `json:"phase"`
	PlanningPhase string `json:"planning_phase,omitempty"`
	Model         string `json:"model"`
	Effort        string `json:"effort,omitempty"`
	Verdict       string `json:"verdict"`
	VerdictBasis  string `json:"verdict_basis"`
	Run           string `json:"run"`
	Task          string `json:"task"`
	TurnRef       string `json:"turn_ref"`
	PromptSHA256  string `json:"prompt_sha256,omitempty"`
	ReplySHA256   string `json:"reply_sha256,omitempty"`
}

// SupervisedExample is one sft.jsonl line.
type SupervisedExample struct {
	Messages []Message      `json:"messages"`
	Meta     SupervisedMeta `json:"meta"`
}

// PreferenceMeta carries the provenance of one preference pair.
type PreferenceMeta struct {
	Phase               string `json:"phase"`
	PlanningPhase       string `json:"planning_phase"`
	Graph               string `json:"graph"`
	PredecessorRevision uint64 `json:"predecessor_revision"`
	Model               string `json:"model"`
	Run                 string `json:"run"`
	Task                string `json:"task"`
	ChosenTurnRef       string `json:"chosen_turn_ref"`
	RejectedTurnRef     string `json:"rejected_turn_ref"`
	RejectedVerdict     string `json:"rejected_verdict"`
	RejectedReason      string `json:"rejected_reason,omitempty"`
	// PromptIdentical reports whether both replies answered byte-identical
	// prompts. They often did not: a repair turn's prompt carries the previous
	// rejection. A consumer wanting strict same-prompt pairs filters on this
	// rather than discovering the difference during training.
	PromptIdentical bool `json:"prompt_identical"`
}

// PreferencePair is one preference.jsonl line, in the shape direct preference
// optimization expects.
type PreferencePair struct {
	System   string         `json:"system,omitempty"`
	Prompt   string         `json:"prompt"`
	Chosen   string         `json:"chosen"`
	Rejected string         `json:"rejected"`
	Meta     PreferenceMeta `json:"meta"`
}

// ExportResult reports what an export wrote and what it declined to write.
type ExportResult struct {
	SupervisedExamples int
	PreferencePairs    int
	// Notes state why a corpus is smaller than a reader might expect. They are
	// the difference between "this run yielded no pairs" and "this exporter is
	// broken", and only the export itself can tell them apart.
	Notes []string
}

// Export writes the supervised and preference corpora for one transcript.
//
// Content is redacted-only throughout: every body written here came out of a
// column that was redacted before it was stored, so there is no unredacted
// form for this code to reach even by mistake.
//
// It refuses rather than substitutes. A turn the harness recorded as accepted
// but whose prompt or reply is stored empty is a contradiction in the data,
// and writing it as an empty string would teach a model to answer nothing.
// Both cases return ErrEmptyRedactedBody naming the offending row.
func Export(
	transcript Transcript,
	supervised io.Writer,
	preference io.Writer,
) (ExportResult, error) {
	var result ExportResult
	supervisedEncoder := json.NewEncoder(supervised)
	preferenceEncoder := json.NewEncoder(preference)

	codingTurns := 0
	for _, turn := range transcript.Turns {
		if turn.Phase == PhaseCoding {
			codingTurns++
		}
		if !turn.Verdict.Accepted() {
			continue
		}
		if !turn.Prompt.Complete() {
			return result, fmt.Errorf("%w: %s prompt", ErrEmptyRedactedBody, turn.Ref)
		}
		if !turn.Reply.Complete() {
			return result, fmt.Errorf("%w: %s reply", ErrEmptyRedactedBody, turn.Ref)
		}
		messages := make([]Message, 0, 3)
		if turn.Schema.Complete() {
			messages = append(messages, Message{Role: "system", Content: turn.Schema.Text})
		}
		messages = append(messages,
			Message{Role: "user", Content: turn.Prompt.Text},
			Message{Role: "assistant", Content: turn.Reply.Text},
		)
		example := SupervisedExample{
			Messages: messages,
			Meta: SupervisedMeta{
				Phase:         string(turn.Phase),
				PlanningPhase: turn.PlanningPhase,
				Model:         turn.Model,
				Effort:        turn.Effort,
				Verdict:       turn.Verdict.Label,
				VerdictBasis:  string(turn.Verdict.Basis),
				Run:           transcript.RunID,
				Task:          transcript.TaskID.String(),
				TurnRef:       turn.Ref,
				PromptSHA256:  turn.Prompt.SHA256,
				ReplySHA256:   turn.Reply.SHA256,
			},
		}
		if err := supervisedEncoder.Encode(example); err != nil {
			return result, fmt.Errorf("runtranscript: write supervised example: %w", err)
		}
		result.SupervisedExamples++
	}

	pairs, pairNotes, err := preferencePairs(transcript)
	if err != nil {
		return result, err
	}
	for _, pair := range pairs {
		if err := preferenceEncoder.Encode(pair); err != nil {
			return result, fmt.Errorf("runtranscript: write preference pair: %w", err)
		}
		result.PreferencePairs++
	}
	result.Notes = append(result.Notes, pairNotes...)
	if codingTurns > 0 {
		result.Notes = append(result.Notes, fmt.Sprintf(
			"%d coding rounds contributed no supervised example: a coding reply "+
				"survives only as a summary and a hash, and no durable row calls an "+
				"individual round accepted (PIPE-168c)", codingTurns))
	}
	if result.SupervisedExamples == 0 {
		result.Notes = append(result.Notes,
			"no turn in this run was accepted, so the supervised corpus is empty")
	}
	if result.PreferencePairs == 0 {
		result.Notes = append(result.Notes,
			"no frontier in this run holds both a rejected and a later accepted turn, "+
				"so the preference corpus is empty")
	}
	return result, nil
}

// frontierKey identifies the question a set of planning turns all answered.
//
// Two turns are comparable only when they sit on the same graph, in the same
// phase, off the same predecessor revision. Relaxing any one of the three
// would pair replies to different questions and label the difference a
// preference.
type frontierKey struct {
	Graph               string
	Phase               string
	PredecessorRevision uint64
}

// preferencePairs builds the direct-preference pairs a run supports.
//
// A pair needs a rejection and a later acceptance at the same frontier: the
// harness asked again after refusing, and the second answer was taken. Order
// matters -- an acceptance that preceded a rejection is not evidence that the
// accepted reply was better, it is a different frontier's history read
// backwards.
func preferencePairs(transcript Transcript) ([]PreferencePair, []string, error) {
	grouped := make(map[frontierKey][]TurnRecord)
	for _, turn := range transcript.Turns {
		if turn.Phase != PhasePlanning {
			continue
		}
		key := frontierKey{
			Graph:               turn.GraphID,
			Phase:               turn.PlanningPhase,
			PredecessorRevision: turn.PredecessorRevision,
		}
		grouped[key] = append(grouped[key], turn)
	}
	keys := make([]frontierKey, 0, len(grouped))
	for key := range grouped {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(first, second int) bool {
		if keys[first].Graph != keys[second].Graph {
			return keys[first].Graph < keys[second].Graph
		}
		if keys[first].Phase != keys[second].Phase {
			return keys[first].Phase < keys[second].Phase
		}
		return keys[first].PredecessorRevision < keys[second].PredecessorRevision
	})

	var pairs []PreferencePair
	var notes []string
	unusableRejections := 0
	for _, key := range keys {
		turns := grouped[key]
		sort.SliceStable(turns, func(first, second int) bool {
			return turns[first].Ordinal < turns[second].Ordinal
		})
		for _, chosen := range turns {
			if !chosen.Verdict.Accepted() {
				continue
			}
			if !chosen.Prompt.Complete() {
				return nil, nil, fmt.Errorf("%w: %s prompt", ErrEmptyRedactedBody, chosen.Ref)
			}
			if !chosen.Reply.Complete() {
				return nil, nil, fmt.Errorf("%w: %s reply", ErrEmptyRedactedBody, chosen.Ref)
			}
			for _, rejected := range turns {
				if rejected.Ordinal >= chosen.Ordinal {
					continue
				}
				if !strings.HasPrefix(rejected.Verdict.Label, LabelRejectedPrefix) {
					continue
				}
				if !rejected.Reply.Complete() {
					unusableRejections++
					continue
				}
				pairs = append(pairs, PreferencePair{
					System:   chosen.Schema.Text,
					Prompt:   chosen.Prompt.Text,
					Chosen:   chosen.Reply.Text,
					Rejected: rejected.Reply.Text,
					Meta: PreferenceMeta{
						Phase:               string(PhasePlanning),
						PlanningPhase:       key.Phase,
						Graph:               key.Graph,
						PredecessorRevision: key.PredecessorRevision,
						Model:               chosen.Model,
						Run:                 transcript.RunID,
						Task:                transcript.TaskID.String(),
						ChosenTurnRef:       chosen.Ref,
						RejectedTurnRef:     rejected.Ref,
						RejectedVerdict:     rejected.Verdict.Label,
						RejectedReason:      collapse(rejected.Verdict.Reason),
						PromptIdentical: chosen.Prompt.SHA256 != "" &&
							chosen.Prompt.SHA256 == rejected.Prompt.SHA256,
					},
				})
			}
		}
	}
	if unusableRejections > 0 {
		notes = append(notes, fmt.Sprintf(
			"%d rejected turns could not serve as a preference counterpart because "+
				"they recorded no reply", unusableRejections))
	}
	return pairs, notes, nil
}
