package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-036. classifyReuseRegret has always known whether the registry held a
// matching contract hash (recall-miss, so the SEARCH SURFACE is the defect) or
// did not (registry-gap, so CAPTURE is), and that distinction is the direct
// empirical answer to LAD-002. These tests hold the durable record and the
// rollup that finally makes it readable.

func TestMeasureReuseRegret_UnansweredWhenNothingRecorded(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5800)
	repositories, projectID := fixture.repositories, fixture.projectID

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.Answered() {
		t.Fatalf("Answered() = true with nothing recorded: %#v", measurement)
	}
	if _, ok := measurement.DominantClassification(); ok {
		t.Fatal("DominantClassification returned a verdict from no data; the measurement must say 'not yet' instead")
	}
}

// TestMeasureReuseRegret_CountsBothClassifications is the core rollup.
func TestMeasureReuseRegret_CountsBothClassifications(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5810)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{
			"addValues":    ReuseRegretRecallMiss,
			"printSum":     ReuseRegretRecallMiss,
			"readArgument": ReuseRegretRegistryGap,
		},
	}); err != nil {
		t.Fatal(err)
	}

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.RecallMisses != 2 || measurement.RegistryGaps != 1 {
		t.Fatalf("measurement = %#v, want 2 recall-miss and 1 registry-gap", measurement)
	}
	if measurement.Total() != 3 {
		t.Fatalf("Total() = %d, want 3", measurement.Total())
	}
	if measurement.RunsWithRegrets != 1 {
		t.Fatalf("RunsWithRegrets = %d, want 1: three declarations in one run is one run",
			measurement.RunsWithRegrets)
	}
	dominant, ok := measurement.DominantClassification()
	if !ok || dominant != ReuseRegretRecallMiss {
		t.Fatalf("DominantClassification = (%q, %v), want recall-miss", dominant, ok)
	}
}

// TestMeasureReuseRegret_RefusesToBreakATie: the measurement exists to choose
// between two different pieces of work. A coin flip dressed as a verdict is
// worse than an honest "cannot discriminate yet".
func TestMeasureReuseRegret_RefusesToBreakATie(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5820)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{
			"one": ReuseRegretRecallMiss,
			"two": ReuseRegretRegistryGap,
		},
	}); err != nil {
		t.Fatal(err)
	}

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if !measurement.Answered() {
		t.Fatal("Answered() = false with two rows recorded")
	}
	if _, ok := measurement.DominantClassification(); ok {
		t.Fatal("DominantClassification broke a tie; it must refuse")
	}
}

// TestMeasureReuseRegret_CountsOneRunOnceAcrossBatches exercises the
// COUNT(DISTINCT run_id) from the side a single fixture can reach: several
// recording calls for one run must still be one run.
//
// A rate over declarations and a rate over runs answer different questions, and
// one run that wrote many declarations must not read like many runs that each
// missed one.
func TestMeasureReuseRegret_CountsOneRunOnceAcrossBatches(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5830)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	for _, batch := range []map[string]ReuseRegretClassification{
		{"alpha": ReuseRegretRegistryGap},
		{"beta": ReuseRegretRegistryGap, "gamma": ReuseRegretRecallMiss},
	} {
		if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
			ProjectID: projectID, TaskID: fixture.taskID, RunID: runID, Regrets: batch,
		}); err != nil {
			t.Fatal(err)
		}
	}

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.Total() != 3 {
		t.Fatalf("Total() = %d, want 3 declarations", measurement.Total())
	}
	if measurement.RunsWithRegrets != 1 {
		t.Fatalf("RunsWithRegrets = %d, want 1: two batches from one run is one run", measurement.RunsWithRegrets)
	}
}

// TestRecordReuseRegrets_EmptyIsSuccess: a run that reused everything it needed
// has no regrets, and must not have to special-case its own success.
func TestRecordReuseRegrets_EmptyIsSuccess(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5840)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{},
	}); err != nil {
		t.Fatalf("an empty regret set must be a no-op success, got %v", err)
	}

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.Answered() {
		t.Fatal("an empty regret set wrote rows")
	}
}

// TestRecordReuseRegrets_RefusesAnUndeclaredClassification: the vocabulary is
// closed at the Go boundary as well as in the CHECK, so a typo fails with an
// attributable error instead of a constraint violation from inside a
// transaction.
func TestRecordReuseRegrets_RefusesAnUndeclaredClassification(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5850)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{"fn": "maybe-missed"},
	}); err == nil {
		t.Fatal("an undeclared classification must be refused before it reaches SQLite")
	}
}

// TestRecordReuseRegrets_IsIdempotentPerRun: a retried stage must not double
// the count it is trying to measure.
func TestRecordReuseRegrets_IsIdempotentPerRun(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5860)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID

	input := RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{"addValues": ReuseRegretRecallMiss},
	}
	for range 3 {
		if err := repositories.RecordReuseRegrets(ctx, input); err != nil {
			t.Fatal(err)
		}
	}

	measurement, err := repositories.MeasureReuseRegret(ctx, projectID)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.Total() != 1 {
		t.Fatalf("Total() = %d after three identical records, want 1", measurement.Total())
	}
}

// TestMeasureReuseRegret_IsProjectScoped: this measurement decides a piece of
// work per project, and blending two projects' distributions would decide it
// on a population that never existed.
func TestMeasureReuseRegret_IsProjectScoped(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5870)
	if err := fixture.repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: fixture.projectID, TaskID: fixture.taskID, RunID: fixture.runID,
		Regrets: map[string]ReuseRegretClassification{"fn": ReuseRegretRecallMiss},
	}); err != nil {
		t.Fatal(err)
	}

	other := testProjectID(t, 5880)
	otherRepository := testRepositoryID(t, 5880)
	mustCreateProjectRepository(t, fixture.repositories, other, otherRepository)

	measurement, err := fixture.repositories.MeasureReuseRegret(ctx, other)
	if err != nil {
		t.Fatal(err)
	}
	if measurement.Answered() {
		t.Fatalf("another project's regrets leaked into this one: %#v", measurement)
	}
}

// TestMemoryReuseRegrets_AreImmutable: a regret is an observation about a run
// that already happened, and an editable measurement is not a measurement.
func TestMemoryReuseRegrets_AreImmutable(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5890)
	repositories, projectID, runID := fixture.repositories, fixture.projectID, fixture.runID
	if err := repositories.RecordReuseRegrets(ctx, RecordReuseRegrets{
		ProjectID: projectID, TaskID: fixture.taskID, RunID: runID,
		Regrets: map[string]ReuseRegretClassification{"fn": ReuseRegretRecallMiss},
	}); err != nil {
		t.Fatal(err)
	}

	for name, statement := range map[string]string{
		"update": `UPDATE memory_reuse_regrets SET classification = 'registry-gap'`,
		"delete": `DELETE FROM memory_reuse_regrets`,
	} {
		if _, err := repositories.database.sql.ExecContext(ctx, statement); err == nil {
			t.Fatalf("%s on memory_reuse_regrets succeeded; the measurement is editable", name)
		}
	}
}

// regretFixture is one real project/task/run. It reuses
// createBoundAgentRunFixture rather than inserting a runs row by hand, because
// memory_reuse_regrets has a real foreign key to runs(id) and a measurement
// about a run that does not exist is not a measurement.
type regretFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	taskID       domain.TaskID
	runID        domain.RunID
}

func newRegretFixture(t *testing.T, base int) regretFixture {
	t.Helper()
	bound := createBoundAgentRunFixture(t, base)
	return regretFixture{
		repositories: bound.repositories,
		projectID:    testProjectID(t, base),
		taskID:       bound.task.ID,
		runID:        bound.runID,
	}
}
