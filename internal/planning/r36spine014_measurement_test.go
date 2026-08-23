package planning

import "testing"

// TestR36SPINE014_MeasureColdStartRecordsBaselineComparison is this
// ticket's MEASUREMENT IS THE DELIVERABLE clause: it runs MeasureColdStart
// on the R36-shaped five-turn fixture and records the before/after
// figure against the ticket's own cited baseline (106,281 uncached
// planning input tokens across five provider turns), logging every turn
// so the comparison is visible in test output rather than only asserted.
//
// The figure MeasureColdStart returns is explicitly CONSTRUCTION-SIDE --
// bytes and an estimated token count on a prompt this package renders
// locally (see MeasureColdStart's and EstimateTokensFromBytes' own doc
// comments) -- and this test's log lines say so plainly rather than
// implying a billed provider number. run-live is denied for this ticket
// and would spend money, so no real provider call is made anywhere in
// this package.
func TestR36SPINE014_MeasureColdStartRecordsBaselineComparison(t *testing.T) {
	measurement, err := MeasureColdStart()
	if err != nil {
		t.Fatalf("MeasureColdStart: %v", err)
	}
	if len(measurement.Turns) != 5 {
		t.Fatalf("measurement covers %d turns, want 5 (the R36 baseline's five provider turns)", len(measurement.Turns))
	}
	if measurement.BaselineTokens != 106281 {
		t.Fatalf("BaselineTokens = %d, want the R36 ticket's cited baseline 106281", measurement.BaselineTokens)
	}

	t.Logf("R36-SPINE-014 construction-side measurement (NOT a billed provider figure; see MeasureColdStart doc comment)")
	for _, turn := range measurement.Turns {
		if turn.NaiveBytes == 0 || turn.AfterBytes == 0 {
			t.Fatalf("phase %q has a zero-byte prompt on one side (naive=%d, after=%d) -- the fixture or the projection is empty", turn.Phase, turn.NaiveBytes, turn.AfterBytes)
		}
		if turn.AfterBytes > turn.NaiveBytes {
			t.Errorf("phase %q: authenticated-ancestors prompt (%d bytes) is LARGER than the naive whole-graph prompt (%d bytes)", turn.Phase, turn.AfterBytes, turn.NaiveBytes)
		}
		t.Logf("phase=%-12s naive=%6d bytes (%5d est. tokens)  after=%6d bytes (%5d est. tokens)", turn.Phase, turn.NaiveBytes, turn.NaiveTokens, turn.AfterBytes, turn.AfterTokens)
	}

	if measurement.TotalAfterTokens >= measurement.TotalNaiveTokens {
		t.Fatalf("total estimated tokens did not shrink: naive=%d after=%d", measurement.TotalNaiveTokens, measurement.TotalAfterTokens)
	}
	reductionPercent := 100 * float64(measurement.TotalNaiveTokens-measurement.TotalAfterTokens) / float64(measurement.TotalNaiveTokens)
	t.Logf(
		"TOTAL (construction-side, %d turns): naive=%d bytes / %d est. tokens, after=%d bytes / %d est. tokens (%.1f%% estimated-token reduction on this fixture); R36's own cited billed baseline for five real provider turns is %d input tokens -- this fixture is a smaller, synthetic analog of that shape, not a reproduction of the exact billed run",
		len(measurement.Turns),
		measurement.TotalNaiveBytes, measurement.TotalNaiveTokens,
		measurement.TotalAfterBytes, measurement.TotalAfterTokens,
		reductionPercent,
		measurement.BaselineTokens,
	)
}

// TestR36SPINE014_EstimateTokensFromBytesIsDeterministicAndMonotonic
// covers EstimateTokensFromBytes' boundary (empty input) and its basic
// shape (more bytes never yields fewer estimated tokens), since it feeds
// the headline figure the test above logs.
func TestR36SPINE014_EstimateTokensFromBytesIsDeterministicAndMonotonic(t *testing.T) {
	if got := EstimateTokensFromBytes(""); got != 0 {
		t.Fatalf("EstimateTokensFromBytes(\"\") = %d, want 0", got)
	}
	short := EstimateTokensFromBytes("abcd")
	long := EstimateTokensFromBytes("abcdabcdabcdabcd")
	if long <= short {
		t.Fatalf("EstimateTokensFromBytes did not grow with input size: short=%d long=%d", short, long)
	}
	// Compared against the earlier call's captured result, not against a
	// twin call in the same expression: the twin form was an unfailable
	// assertion (SA4000, the one real defect in DL-20260822-002's fifteen
	// findings) — the compiler evaluates both sides from the same input and
	// state, so it could never detect the nondeterminism it claimed to.
	if again := EstimateTokensFromBytes("abcd"); again != short {
		t.Fatalf("EstimateTokensFromBytes is not deterministic for identical "+
			"input: %d then %d", short, again)
	}
}
