package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-063. The five components must sum to the total, shedding must remove
// gates before descents and never retrieval, and the payback line must read
// unmeasured rather than zero.

func costReport(budget domain.TokenCount, values map[MemoryCostComponent]domain.TokenCount) MemoryCostReport {
	report := MemoryCostReport{Components: map[MemoryCostComponent]domain.TokenCount{}, BudgetTokens: budget}
	for _, component := range MemoryCostComponents() {
		report.Components[component] = values[component]
	}
	return report
}

// TestMemoryCostReport_TheFiveComponentsSumToTheTotal: a component nobody
// declared is spend nobody can attribute, which is how a cost line becomes
// decoration.
func TestMemoryCostReport_TheFiveComponentsSumToTheTotal(t *testing.T) {
	report := costReport(100_000, map[MemoryCostComponent]domain.TokenCount{
		MemoryCostRetrieval: 100, MemoryCostRendering: 200, MemoryCostDescents: 300,
		MemoryCostModelGates: 400, MemoryCostCapture: 500,
	})
	if report.Total() != 1500 {
		t.Fatalf("total = %d, want the five components summed", report.Total())
	}
	if len(MemoryCostComponents()) != 5 {
		t.Fatalf("components = %v, want the five §X.4 declares", MemoryCostComponents())
	}
}

// TestMemoryCostReport_ThePaybackLineReadsUnmeasuredNeverZero.
//
// Zero is a claim -- "this subsystem paid nothing back" -- and it is one nobody
// has evidence for while the efficacy work is deferred.
func TestMemoryCostReport_ThePaybackLineReadsUnmeasuredNeverZero(t *testing.T) {
	line := costReport(10_000, map[MemoryCostComponent]domain.TokenCount{MemoryCostRetrieval: 100}).Line()
	if !strings.Contains(line, "payback unmeasured") {
		t.Fatalf("line = %q, want the payback stated as unmeasured", line)
	}
	// And an unrecorded budget makes the SHARE unmeasurable rather than zero.
	unmeasured := costReport(0, map[MemoryCostComponent]domain.TokenCount{MemoryCostRetrieval: 100}).Line()
	if !strings.Contains(unmeasured, "share unmeasured") {
		t.Fatalf("line = %q, want the share stated as unmeasured", unmeasured)
	}
}

// TestMemoryCostReport_ARunWithNoRecordedBudgetNeverBreaches: an unmeasurable
// fraction is not a large one, and shedding capability because the budget could
// not be read would degrade exactly the runs whose accounting is already broken.
func TestMemoryCostReport_ARunWithNoRecordedBudgetNeverBreaches(t *testing.T) {
	huge := costReport(0, map[MemoryCostComponent]domain.TokenCount{MemoryCostModelGates: 1_000_000})
	if huge.Breached() {
		t.Fatal("a run with no recorded budget was judged over its share")
	}
	if shed := ShedForBreach(huge); shed != nil {
		t.Fatalf("shed = %v, want nothing shed on an unmeasurable share", shed)
	}
}

// TestShedForBreach_RemovesGatesBeforeDescentsAndNeverRetrieval is the ticket's
// own Verify.
func TestShedForBreach_RemovesGatesBeforeDescentsAndNeverRetrieval(t *testing.T) {
	// 5% of 100,000 is 5,000, and this run spent 9,000.
	breached := costReport(100_000, map[MemoryCostComponent]domain.TokenCount{
		MemoryCostRetrieval: 1_000, MemoryCostRendering: 500,
		MemoryCostDescents: 2_500, MemoryCostModelGates: 4_000, MemoryCostCapture: 1_000,
	})
	if !breached.Breached() {
		t.Fatalf("total %d against a 5%% share of 100000 did not breach", breached.Total())
	}
	shed := ShedForBreach(breached)
	if len(shed) == 0 || shed[0] != MemoryCostModelGates {
		t.Fatalf("shed = %v, want model gates first: they are the most expensive and every one has a deterministic fallback", shed)
	}
	for _, component := range shed {
		if component == MemoryCostRetrieval || component == MemoryCostRendering {
			t.Fatalf("shed = %v, want retrieval and rendering kept: memory must degrade toward its deterministic core, not toward nothing", shed)
		}
	}
}

// TestMemoryCostComponent_RetrievalAndRenderingAreNeverSheddable.
//
// Shedding retrieval leaves a run identical to one from before memory existed;
// shedding rendering pays the whole cost of retrieval and throws the answer
// away, which is the only outcome strictly worse than not looking.
func TestMemoryCostComponent_RetrievalAndRenderingAreNeverSheddable(t *testing.T) {
	for component, want := range map[MemoryCostComponent]bool{
		MemoryCostModelGates: true, MemoryCostDescents: true,
		MemoryCostRetrieval: false, MemoryCostRendering: false, MemoryCostCapture: false,
		"invented": false,
	} {
		if got := component.IsSheddable(); got != want {
			t.Errorf("%s sheddable = %v, want %v", component, got, want)
		}
	}
}

// TestShedForBreach_StopsAsSoonAsTheRunIsInsideItsShare: shedding more than
// necessary costs capability nobody had to give up.
func TestShedForBreach_StopsAsSoonAsTheRunIsInsideItsShare(t *testing.T) {
	// 5% of 100,000 is 5,000; dropping the 4,000 of gates alone gets under it.
	report := costReport(100_000, map[MemoryCostComponent]domain.TokenCount{
		MemoryCostRetrieval: 500, MemoryCostDescents: 1_000, MemoryCostModelGates: 4_000,
	})
	shed := ShedForBreach(report)
	if len(shed) != 1 || shed[0] != MemoryCostModelGates {
		t.Fatalf("shed = %v, want only the gates: descents were not needed to get back inside", shed)
	}
}

// TestRecordMemoryCost_AccumulatesAndNeverDecreases: a run pays retrieval
// several times, and a cost line that can be edited down is one nobody has to
// answer for.
func TestRecordMemoryCost_AccumulatesAndNeverDecreases(t *testing.T) {
	ctx := t.Context()
	repositories, task := createTaskFixture(t, 9300)
	projectID := testProjectID(t, 9300)
	repositoryID := testRepositoryID(t, 9301)
	episode := mustOpenEpisode(t, repositories, 9320, projectID, repositoryID, task)

	for _, tokens := range []domain.TokenCount{120, 80} {
		if err := repositories.RecordMemoryCost(ctx, RecordMemoryCostComponent{
			EpisodeID: episode.ID, Component: MemoryCostRetrieval, Tokens: tokens,
		}); err != nil {
			t.Fatal(err)
		}
	}
	report, err := repositories.GetMemoryCostReport(ctx, episode.ID, 10_000)
	if err != nil {
		t.Fatal(err)
	}
	if report.Components[MemoryCostRetrieval] != 200 {
		t.Fatalf("retrieval = %d, want both payments accumulated", report.Components[MemoryCostRetrieval])
	}
	// Every declared component appears, at zero when nothing recorded it, so
	// "missing" and "cost nothing" are not the same reading.
	for _, component := range MemoryCostComponents() {
		if _, present := report.Components[component]; !present {
			t.Errorf("%s is absent from the report rather than zero", component)
		}
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_cost_components SET tokens = 1 WHERE episode_id = ?`, episode.ID,
	); err == nil {
		t.Fatal("a recorded cost was edited downwards")
	}
	if _, err := repositories.database.sql.ExecContext(ctx,
		`DELETE FROM memory_cost_components WHERE episode_id = ?`, episode.ID,
	); err == nil {
		t.Fatal("a recorded cost was deleted")
	}
}

// TestRecordMemoryCost_RefusesAnUndeclaredComponent.
func TestRecordMemoryCost_RefusesAnUndeclaredComponent(t *testing.T) {
	repositories, task := createTaskFixture(t, 9330)
	projectID := testProjectID(t, 9330)
	repositoryID := testRepositoryID(t, 9331)
	episode := mustOpenEpisode(t, repositories, 9350, projectID, repositoryID, task)
	if err := repositories.RecordMemoryCost(t.Context(), RecordMemoryCostComponent{
		EpisodeID: episode.ID, Component: "vibes", Tokens: 10,
	}); err == nil {
		t.Fatal("an undeclared cost component was recorded")
	}
}
