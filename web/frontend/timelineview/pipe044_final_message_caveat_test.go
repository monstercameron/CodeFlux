package timelineview

import (
	"strconv"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
	"codeflux.dev/codeflux/web/frontend/timelinecard"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// pipe044SkipSummaryAtRatio builds a SkipSummary whose skip ratio is exactly
// the requested fraction of pipeline.Flow's non-audit stages, by declining
// the first declineCount stages (in flow order) and satisfying the rest.
// declineCount 0 and declineCount == len(pipeline.Flow)-1 are this helper's
// own boundary cases, exercised directly by the two boundary tests below.
func pipe044SkipSummaryAtRatio(t *testing.T, declineCount int) pipelineledger.SkipSummary {
	t.Helper()
	rows := make([]pipelineledger.StageRow, 0, len(pipeline.Flow))
	declined := 0
	for _, stage := range pipeline.Flow {
		state := pipeline.StateSatisfied
		if stage.Number != pipeline.StageSkipAudit && declined < declineCount {
			state = pipeline.StateSkipped
			declined++
		}
		rows = append(rows, pipelineledger.StageRow{Number: stage.Number, Name: stage.Name, State: state})
	}
	if declined != declineCount {
		t.Fatalf("test setup could not decline %d stages, only %d available", declineCount, declined)
	}
	return pipelineledger.ComputeSkipSummary(rows)
}

// pipe044FinalMessageCard builds the exact card shape a durable, agent-authored
// final message takes in production: role "assistant", status Complete, and a
// body carrying the real wording internal/coordinator's completionCaveat
// produces for an unverified run (agent_execution.go, PIPE-044's "final
// message" -- that function is not imported here because agent_execution.go
// is excluded from this lane's edits; the literal string is pinned instead,
// so a change to that wording would need this test updated deliberately
// rather than silently drifting apart from what a real run actually sends).
func pipe044FinalMessageCard(sequence uint64, body string) timelinecard.Card {
	return timelinecard.Card{
		Kind: timelinecard.KindMessage, StableKey: "message:pipe044-final", Sequence: sequence,
		Message: &timelinecard.Message{
			ID: "message-pipe044-final", Role: "assistant", Body: body,
			Status: timelinecard.MessageComplete,
		},
	}
}

// TestPIPE044_FinalMessageShowsBothTheUnverifiedCaveatAndTheSkipRatioHeadline
// is the ticket's own requirement read literally: a person reading the
// timeline must see BOTH what the run itself said about its own
// verification state -- the "NOT verified" wording agent_execution.go's
// completionCaveat produces, which lives in the message body -- AND the
// skip-audit's headline ratio, which the renderer appends beside it, without
// opening the pipeline ledger. Neither piece alone satisfies PIPE-044; this
// proves they coexist in the one rendered final message.
func TestPIPE044_FinalMessageShowsBothTheUnverifiedCaveatAndTheSkipRatioHeadline(t *testing.T) {
	const unverifiedWording = "The change is in this task's worktree but it is NOT verified: " +
		"treat it as a draft, not as finished work."
	body := "Finished: implementation-incomplete after 4 round(s) and 6 tool call(s). " + unverifiedWording
	summary := pipe044SkipSummaryAtRatio(t, 4)

	markup := renderNode(t, ui.CreateElement(Renderer, Props{
		Card: pipe044FinalMessageCard(70, body), Mode: testMode(), PipelineSkipSummary: &summary,
	}))

	if !strings.Contains(markup, "NOT verified") {
		t.Errorf("final message lost the run's own unverified caveat wording\n%s", markup)
	}
	if !strings.Contains(markup, `data-component="run-completion-caveat"`) {
		t.Errorf("final message is missing the skip-audit caveat beside the unverified wording\n%s", markup)
	}
	wantPercent := int(summary.SkipRatio*100 + 0.5)
	if wantPercent == 0 {
		t.Fatalf("test fixture produced a zero ratio; fix pipe044SkipSummaryAtRatio's declineCount")
	}
	if !strings.Contains(markup, `data-skip-ratio-percent="`+strconv.Itoa(wantPercent)+`"`) {
		t.Errorf("final message does not carry the headline skip-ratio-percent=%d attribute\n%s", wantPercent, markup)
	}
	// The caveat's own visible badge text must name the same percentage a
	// reader would compute from the ledger by hand, not a rounded-away or
	// placeholder figure.
	if !strings.Contains(markup, strconv.Itoa(wantPercent)+"% of stages established nothing") {
		t.Errorf("final message does not state the %d%% headline in visible text\n%s", wantPercent, markup)
	}
}

// TestPIPE044_FinalMessageHeadlineIsExplicitZeroWhenNothingWasDeclined is the
// lower boundary observed through the whole rendering path a real timeline
// uses: a verified run that declined nothing must still show "0% of stages
// established nothing" beside its final message, not silence -- silence
// there is what an uncomputed audit looks like (PIPE-042's vacuity guard),
// and a real zero-skip run must not be mistaken for one.
func TestPIPE044_FinalMessageHeadlineIsExplicitZeroWhenNothingWasDeclined(t *testing.T) {
	body := "Finished: implemented after 2 round(s) and 3 tool call(s). " +
		"The change is in this task's worktree and its tests pass."
	summary := pipe044SkipSummaryAtRatio(t, 0)
	if summary.SkipRatio != 0.0 {
		t.Fatalf("test fixture SkipRatio = %v, want 0.0", summary.SkipRatio)
	}

	markup := renderNode(t, ui.CreateElement(Renderer, Props{
		Card: pipe044FinalMessageCard(71, body), Mode: testMode(), PipelineSkipSummary: &summary,
	}))

	if !strings.Contains(markup, `data-component="run-completion-caveat"`) {
		t.Errorf("a computed zero-skip summary must still render the caveat\n%s", markup)
	}
	if !strings.Contains(markup, `data-skip-ratio-percent="0"`) {
		t.Errorf("final message must carry the explicit 0%% attribute, not omit it\n%s", markup)
	}
	if !strings.Contains(markup, "0% of stages established nothing") {
		t.Errorf("final message must state the explicit 0%% headline\n%s", markup)
	}
}

// TestPIPE044_FinalMessageHeadlineIsTheFullOneHundredPercentWhenNothingWasBuilt
// is the upper boundary: a run whose every stage declined must show 100%
// beside its final message, and the unverified wording -- which a run this
// thin would in practice always carry -- must still be present alongside it.
func TestPIPE044_FinalMessageHeadlineIsTheFullOneHundredPercentWhenNothingWasBuilt(t *testing.T) {
	const unverifiedWording = "The change is in this task's worktree but it is NOT verified: " +
		"treat it as a draft, not as finished work."
	body := "Finished: implementation-incomplete after 1 round(s) and 0 tool call(s). " + unverifiedWording
	summary := pipe044SkipSummaryAtRatio(t, len(pipeline.Flow)-1)
	if summary.SkipRatio != 1.0 {
		t.Fatalf("test fixture SkipRatio = %v, want 1.0", summary.SkipRatio)
	}

	markup := renderNode(t, ui.CreateElement(Renderer, Props{
		Card: pipe044FinalMessageCard(72, body), Mode: testMode(), PipelineSkipSummary: &summary,
	}))

	if !strings.Contains(markup, "NOT verified") {
		t.Errorf("final message lost the unverified wording on the worst-case run\n%s", markup)
	}
	if !strings.Contains(markup, `data-skip-ratio-percent="100"`) {
		t.Errorf("final message must carry the full 100%% attribute\n%s", markup)
	}
	if !strings.Contains(markup, "100% of stages established nothing") {
		t.Errorf("final message must state the full 100%% headline\n%s", markup)
	}
}
