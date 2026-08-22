package storage

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// mem029TestUSD is the currency every MEM-029 fixture cost is denominated
// in, parsed once per test the same way createBudgetLedgerFixture does.
func mem029TestUSD(t *testing.T) domain.CurrencyCode {
	t.Helper()
	usd, err := domain.ParseCurrencyCode("USD")
	if err != nil {
		t.Fatal(err)
	}
	return usd
}

// recordMEM029Run inserts one real run and its rung-ladder progression row
// with the given seeding disposition, exactly the way PIPE-084's own
// repository is exercised elsewhere in this package.
func recordMEM029Run(
	t *testing.T,
	repositories *Repositories,
	taskID domain.TaskID,
	idempotencyKey string,
	disposition domain.SeedingDisposition,
) domain.RunID {
	t.Helper()
	runID := createPIPE084TestRun(t, repositories, taskID, idempotencyKey)
	rung := pipeline.DefaultLadder()[0]
	_, err := repositories.RecordRungLadderProgression(context.Background(), RecordRungLadderProgression{
		RunID: runID, TaskID: taskID,
		PredictedRung: rung, SeededRung: rung, FinishingRung: rung,
		Outcome:            domain.RungLadderOutcomeSucceeded,
		SeedingDisposition: disposition,
	})
	if err != nil {
		t.Fatalf("RecordRungLadderProgression: %v", err)
	}
	return runID
}

// TestMEM029_CostSummary_SeededAndExploringPopulationsSumToOverall is the
// central invariant: over a real SQLite fixture mixing seeded, exploring,
// and unclassified runs with a mix of known and unknown prices, the three
// population lines sum EXACTLY (run count and exact minor-unit cost, no
// floating point) to Overall.
func TestMEM029_CostSummary_SeededAndExploringPopulationsSumToOverall(t *testing.T) {
	repositories, task := createTaskFixture(t, 902_800)
	usd := mem029TestUSD(t)

	type fixtureRun struct {
		disposition domain.SeedingDisposition
		cost        *ExactMinorCost // nil = unknown price
	}
	fixture := []fixtureRun{
		{domain.SeedingDispositionSeeded, &ExactMinorCost{Numerator: 500, Denominator: 1, Currency: usd}},
		{domain.SeedingDispositionSeeded, &ExactMinorCost{Numerator: 250, Denominator: 1, Currency: usd}},
		{domain.SeedingDispositionSeeded, nil}, // unknown price
		{domain.SeedingDispositionExploring, &ExactMinorCost{Numerator: 100, Denominator: 1, Currency: usd}},
		{domain.SeedingDispositionExploring, &ExactMinorCost{Numerator: 1, Denominator: 3, Currency: usd}}, // exact fraction, no float rounding
		{domain.SeedingDispositionUnknown, &ExactMinorCost{Numerator: 42, Denominator: 1, Currency: usd}},
	}

	costs := map[domain.RunID]*ExactMinorCost{}
	for index, run := range fixture {
		runID := recordMEM029Run(t, repositories, task.ID,
			"mem029-sum-"+string(rune('a'+index)), run.disposition)
		costs[runID] = run.cost
	}

	summary, err := repositories.ReportSeedingCostSummary(context.Background(),
		func(runID domain.RunID) *ExactMinorCost { return costs[runID] })
	if err != nil {
		t.Fatalf("ReportSeedingCostSummary: %v", err)
	}

	if summary.Seeded.RunCount != 3 {
		t.Fatalf("seeded run count = %d, want 3", summary.Seeded.RunCount)
	}
	if summary.Seeded.UnknownCostRunCount != 1 {
		t.Fatalf("seeded unknown-cost run count = %d, want 1", summary.Seeded.UnknownCostRunCount)
	}
	if summary.Exploring.RunCount != 2 {
		t.Fatalf("exploring run count = %d, want 2", summary.Exploring.RunCount)
	}
	if summary.Unclassified.RunCount != 1 {
		t.Fatalf("unclassified run count = %d, want 1", summary.Unclassified.RunCount)
	}
	if summary.Overall.RunCount != 6 {
		t.Fatalf("overall run count = %d, want 6", summary.Overall.RunCount)
	}
	if summary.Overall.RunCount != summary.Seeded.RunCount+summary.Exploring.RunCount+summary.Unclassified.RunCount {
		t.Fatalf("run counts do not sum exactly: seeded=%d exploring=%d unclassified=%d overall=%d",
			summary.Seeded.RunCount, summary.Exploring.RunCount, summary.Unclassified.RunCount, summary.Overall.RunCount)
	}
	if summary.Overall.UnknownCostRunCount != summary.Seeded.UnknownCostRunCount+
		summary.Exploring.UnknownCostRunCount+summary.Unclassified.UnknownCostRunCount {
		t.Fatalf("unknown-cost run counts do not sum exactly")
	}

	// EXACT cost sum, not float-approximate: 500 + 250 = 750 seeded;
	// 100 + 1/3 = 301/3 exploring; 42 unclassified; 750 + 301/3 + 42 =
	// (2250 + 301 + 126)/3 = 2677/3 overall.
	requireExactCost(t, summary.Seeded.KnownCost, 750, 1, usd)
	requireExactCost(t, summary.Exploring.KnownCost, 301, 3, usd)
	requireExactCost(t, summary.Unclassified.KnownCost, 42, 1, usd)
	requireExactCost(t, summary.Overall.KnownCost, 2677, 3, usd)

	// The exact-sum invariant, checked by arithmetic rather than by trusting
	// the four assertions above agree with each other by construction.
	sum, err := addExactCosts(*summary.Seeded.KnownCost, *summary.Exploring.KnownCost)
	if err != nil {
		t.Fatalf("addExactCosts(seeded, exploring): %v", err)
	}
	sum, err = addExactCosts(sum, *summary.Unclassified.KnownCost)
	if err != nil {
		t.Fatalf("addExactCosts(+unclassified): %v", err)
	}
	if compareExactCosts(sum, *summary.Overall.KnownCost) != 0 {
		t.Fatalf("seeded + exploring + unclassified = %#v, want exactly overall %#v",
			sum, *summary.Overall.KnownCost)
	}

	// Observed exploration fraction over CLASSIFIED runs only (unclassified
	// excluded, matching MEM-028's own vocabulary): 2 exploring of 5
	// classified (3 seeded + 2 exploring).
	if !summary.ObservedExplorationFractionKnown {
		t.Fatalf("observed exploration fraction should be known")
	}
	const want = 2.0 / 5.0
	if diff := summary.ObservedExplorationFraction - want; diff < -1e-9 || diff > 1e-9 {
		t.Fatalf("observed exploration fraction = %v, want %v", summary.ObservedExplorationFraction, want)
	}
}

func requireExactCost(t *testing.T, got *ExactMinorCost, wantNumerator, wantDenominator int64, wantCurrency domain.CurrencyCode) {
	t.Helper()
	if got == nil {
		t.Fatalf("known cost is nil, want %d/%d %s", wantNumerator, wantDenominator, wantCurrency)
	}
	want := ExactMinorCost{Numerator: wantNumerator, Denominator: wantDenominator, Currency: wantCurrency}
	if compareExactCosts(*got, want) != 0 {
		t.Fatalf("known cost = %#v, want exactly %#v", *got, want)
	}
}

// TestMEM029_CostSummary_ZeroExploringRunsReportsZeroLine is the ticket's
// literal wording: "a run with zero exploring runs reports zero rather than
// omitting the line." Every fixture run here is seeded; Exploring must still
// be present in the summary with RunCount == 0, not an absent/omitted field.
func TestMEM029_CostSummary_ZeroExploringRunsReportsZeroLine(t *testing.T) {
	repositories, task := createTaskFixture(t, 902_810)
	usd := mem029TestUSD(t)

	costs := map[domain.RunID]*ExactMinorCost{}
	for index := 0; index < 3; index++ {
		runID := recordMEM029Run(t, repositories, task.ID,
			"mem029-allzero-"+string(rune('a'+index)), domain.SeedingDispositionSeeded)
		costs[runID] = &ExactMinorCost{Numerator: 10, Denominator: 1, Currency: usd}
	}

	summary, err := repositories.ReportSeedingCostSummary(context.Background(),
		func(runID domain.RunID) *ExactMinorCost { return costs[runID] })
	if err != nil {
		t.Fatalf("ReportSeedingCostSummary: %v", err)
	}

	if summary.Exploring.RunCount != 0 {
		t.Fatalf("exploring run count = %d, want 0", summary.Exploring.RunCount)
	}
	if summary.Exploring.KnownCost != nil {
		t.Fatalf("exploring known cost = %#v, want nil (never a fabricated zero)", summary.Exploring.KnownCost)
	}
	if summary.Exploring.UnknownCostRunCount != 0 {
		t.Fatalf("exploring unknown-cost run count = %d, want 0", summary.Exploring.UnknownCostRunCount)
	}
	// Seeded still carries the whole exact total: 3 runs at 10 each.
	requireExactCost(t, summary.Seeded.KnownCost, 30, 1, usd)
	if summary.Overall.RunCount != 3 {
		t.Fatalf("overall run count = %d, want 3", summary.Overall.RunCount)
	}
	// Only 3 seeded, 0 exploring classified: fraction is 0, not unknown.
	if !summary.ObservedExplorationFractionKnown {
		t.Fatalf("observed exploration fraction should be known when there are classified runs")
	}
	if summary.ObservedExplorationFraction != 0 {
		t.Fatalf("observed exploration fraction = %v, want 0", summary.ObservedExplorationFraction)
	}
}

// TestMEM029_CostSummary_EmptyLedgerReportsNoFraction confirms the summary
// never fabricates a fraction from a zero denominator: with no recorded
// runs, ObservedExplorationFractionKnown is false rather than defaulting to
// a misleading zero.
func TestMEM029_CostSummary_EmptyLedgerReportsNoFraction(t *testing.T) {
	repositories, _ := createTaskFixture(t, 902_820)
	summary, err := repositories.ReportSeedingCostSummary(context.Background(),
		func(domain.RunID) *ExactMinorCost { return nil })
	if err != nil {
		t.Fatalf("ReportSeedingCostSummary: %v", err)
	}
	if summary.ObservedExplorationFractionKnown {
		t.Fatalf("empty ledger should not report a known exploration fraction")
	}
	if summary.Overall.RunCount != 0 || summary.Seeded.RunCount != 0 || summary.Exploring.RunCount != 0 {
		t.Fatalf("empty ledger summary = %#v, want every population at zero runs", summary)
	}
}

// TestMEM029_CostSummary_UnknownPriceNeverCountsAsZero is AGENTS.md's money
// rule applied directly: a run whose price is unknown must not silently
// contribute a zero to the population's known cost, and the population must
// still report a nonzero known cost from its OTHER, priced runs.
func TestMEM029_CostSummary_UnknownPriceNeverCountsAsZero(t *testing.T) {
	repositories, task := createTaskFixture(t, 902_830)
	usd := mem029TestUSD(t)

	pricedRun := recordMEM029Run(t, repositories, task.ID, "mem029-unknown-priced", domain.SeedingDispositionExploring)
	unpricedRun := recordMEM029Run(t, repositories, task.ID, "mem029-unknown-unpriced", domain.SeedingDispositionExploring)

	costs := map[domain.RunID]*ExactMinorCost{
		pricedRun:   {Numerator: 7, Denominator: 1, Currency: usd},
		unpricedRun: nil,
	}
	summary, err := repositories.ReportSeedingCostSummary(context.Background(),
		func(runID domain.RunID) *ExactMinorCost { return costs[runID] })
	if err != nil {
		t.Fatalf("ReportSeedingCostSummary: %v", err)
	}

	if summary.Exploring.RunCount != 2 {
		t.Fatalf("exploring run count = %d, want 2", summary.Exploring.RunCount)
	}
	if summary.Exploring.UnknownCostRunCount != 1 {
		t.Fatalf("exploring unknown-cost run count = %d, want 1 (the unpriced run, never folded in as zero)",
			summary.Exploring.UnknownCostRunCount)
	}
	// The known total reflects ONLY the priced run: 7, not 3.5 (an average
	// that would silently treat the unpriced run as free).
	requireExactCost(t, summary.Exploring.KnownCost, 7, 1, usd)
}

// TestMEM029_CostSummary_RefusesWithoutACostLookup proves the lookup seam is
// mandatory: a caller cannot silently get an all-zero summary by omitting it.
func TestMEM029_CostSummary_RefusesWithoutACostLookup(t *testing.T) {
	repositories, _ := createTaskFixture(t, 902_840)
	_, err := repositories.ReportSeedingCostSummary(context.Background(), nil)
	if err == nil {
		t.Fatalf("ReportSeedingCostSummary(nil lookup): want an error, got none")
	}
}

// TestMEM029_CostSummary_MixedCurrenciesAreRefused proves an exact sum
// across two currencies is refused rather than silently summed as though
// they were the same unit.
func TestMEM029_CostSummary_MixedCurrenciesAreRefused(t *testing.T) {
	repositories, task := createTaskFixture(t, 902_850)
	usd := mem029TestUSD(t)
	eur, err := domain.ParseCurrencyCode("EUR")
	if err != nil {
		t.Fatal(err)
	}

	usdRun := recordMEM029Run(t, repositories, task.ID, "mem029-currency-usd", domain.SeedingDispositionSeeded)
	eurRun := recordMEM029Run(t, repositories, task.ID, "mem029-currency-eur", domain.SeedingDispositionSeeded)
	costs := map[domain.RunID]*ExactMinorCost{
		usdRun: {Numerator: 5, Denominator: 1, Currency: usd},
		eurRun: {Numerator: 5, Denominator: 1, Currency: eur},
	}

	_, err = repositories.ReportSeedingCostSummary(context.Background(),
		func(runID domain.RunID) *ExactMinorCost { return costs[runID] })
	if err == nil {
		t.Fatalf("ReportSeedingCostSummary with mixed currencies: want an error, got none")
	}
}
