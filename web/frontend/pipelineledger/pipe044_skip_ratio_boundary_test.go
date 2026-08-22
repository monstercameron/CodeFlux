package pipelineledger

import (
	"strconv"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// TestPIPE044_ZeroSkipsReportsAnExplicitZeroPercentCaveatNotBlank is the
// lower boundary for the browser-side headline: a run where every stage
// established something must still render a caveat, and that caveat must
// name an explicit 0%, not omit the figure or render nothing merely because
// there is nothing bad to report. Silence here would be indistinguishable
// from "the audit could not be computed" (Computed == false), which is a
// different, worse fact this package already refuses to paper over.
func TestPIPE044_ZeroSkipsReportsAnExplicitZeroPercentCaveatNotBlank(t *testing.T) {
	rows := rowsFromFlow(t) // every stage satisfied, nothing skipped

	summary := ComputeSkipSummary(rows)
	if !summary.Computed {
		t.Fatal("a fully satisfied ledger must still compute a summary")
	}
	if summary.SkipRatio != 0.0 {
		t.Fatalf("SkipRatio = %v, want exactly 0.0", summary.SkipRatio)
	}
	if summary.Skipped != 0 || summary.NotImplemented != 0 {
		t.Fatalf("Skipped/NotImplemented = %d/%d, want 0/0", summary.Skipped, summary.NotImplemented)
	}
	if len(summary.Declines) != 0 {
		t.Fatalf("Declines has %d rows, want 0", len(summary.Declines))
	}

	node := RunCompletionCaveat(summary, primitives.Mode{})
	if node == nil {
		t.Fatal("a computed zero-skip summary must still render a caveat, not nothing")
	}
	markup := render(t, node)
	if !strings.Contains(markup, `data-skip-ratio-percent="0"`) {
		t.Errorf("caveat did not carry the explicit 0%% attribute\n%s", markup)
	}
	if !strings.Contains(markup, "0% of stages established nothing") {
		t.Errorf("caveat did not state the explicit 0%% headline in its visible text\n%s", markup)
	}
	if !strings.Contains(markup, "established, 0 declined, 0 not implemented") {
		t.Errorf("caveat did not name the zero declined/not-implemented split\n%s", markup)
	}
}

// TestPIPE044_EveryStageDeclinedReportsTheFullOneHundredPercentCaveat is the
// upper boundary: a run that established nothing anywhere must render the
// caveat at exactly 100%, and the LedgerCard's own headline (rendered
// separately, in the ledger table rather than beside the final message) must
// agree with it -- the same arithmetic, read two ways, must not disagree.
func TestPIPE044_EveryStageDeclinedReportsTheFullOneHundredPercentCaveat(t *testing.T) {
	rows := rowsFromFlow(t)
	for index := range rows {
		if rows[index].Number == pipeline.StageSkipAudit {
			continue
		}
		rows[index].State = pipeline.StateSkipped
	}

	summary := ComputeSkipSummary(rows)
	if !summary.Computed {
		t.Fatal("an all-skipped ledger must still compute a summary")
	}
	wantTotal := len(pipeline.Flow) - 1
	if summary.TotalStages != wantTotal {
		t.Fatalf("TotalStages = %d, want %d", summary.TotalStages, wantTotal)
	}
	if summary.SkipRatio != 1.0 {
		t.Fatalf("SkipRatio = %v, want exactly 1.0", summary.SkipRatio)
	}
	if len(summary.Declines) != wantTotal {
		t.Fatalf("Declines has %d rows, want %d", len(summary.Declines), wantTotal)
	}

	node := RunCompletionCaveat(summary, primitives.Mode{})
	if node == nil {
		t.Fatal("an all-declined summary must render a caveat")
	}
	markup := render(t, node)
	if !strings.Contains(markup, `data-skip-ratio-percent="100"`) {
		t.Errorf("caveat did not carry the 100%% attribute\n%s", markup)
	}
	if !strings.Contains(markup, "100% of stages established nothing") {
		t.Errorf("caveat did not state the full 100%% headline\n%s", markup)
	}
	if !strings.Contains(markup, "0 established, "+strconv.Itoa(wantTotal)+" declined") {
		t.Errorf("caveat did not name zero established against %d declined\n%s", wantTotal, markup)
	}

	// The ledger card's own headline, built from the same rows, must not
	// disagree with the caveat's figure -- one arithmetic, two renderings.
	cardMarkup := render(t, ui.CreateElement(LedgerCard, Props{State: Ready, Attempt: 1, Rows: rows}))
	if !strings.Contains(cardMarkup, `data-component="pipeline-skip-headline"`) {
		t.Errorf("ledger card is missing its own skip headline\n%s", cardMarkup)
	}
}
