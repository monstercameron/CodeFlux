package storage

import "testing"

// R38-DECOMP-001's Verify requires all six unit kinds to round-trip through
// ONE graph via real SQLite. This fixture builds one of each kind plus a
// fusion record and confirms LoadSemanticUnitGraph reads back exactly what
// RecordSemanticUnitGraph wrote.
func TestR38DECOMP001_AllSixUnitKindsRoundTripThroughRealSQLite(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5900)
	repositories, projectID, taskID, runID := fixture.repositories, fixture.projectID, fixture.taskID, fixture.runID

	input := RecordSemanticUnitGraph{
		ProjectID: projectID, TaskID: taskID, RunID: runID,
		Units: []SemanticUnitRecord{
			{UnitID: "atom:addValues", Kind: SemanticUnitAtom, Name: "addValues",
				PlannedUnitIDs: []string{"bu-0"}},
			{UnitID: "molecule:formatSum", Kind: SemanticUnitMolecule, Name: "formatSum",
				DependsOn: []string{"atom:addValues"}, PlannedUnitIDs: []string{"bu-1", "bu-2", "bu-3"}},
			{UnitID: "composition:formatSum", Kind: SemanticUnitComposition, Name: "formatSum",
				DependsOn: []string{"molecule:formatSum", "atom:addValues"}},
			{UnitID: "control:formatSum", Kind: SemanticUnitControl, Name: "formatSum",
				DependsOn: []string{"molecule:formatSum"}},
			{UnitID: "registration:addValues", Kind: SemanticUnitRegistration, Name: "addValues",
				DependsOn: []string{"atom:addValues"}},
			{UnitID: "reuse:addValues", Kind: SemanticUnitReuse, Name: "addValues",
				DependsOn: []string{"atom:addValues"}},
		},
		Fusions: []SemanticUnitFusionRecord{
			{DeclarationName: "formatSum", UnitID: "molecule:formatSum",
				PlannedUnitIDs: []string{"bu-1", "bu-2", "bu-3"}},
		},
	}
	if err := repositories.RecordSemanticUnitGraph(ctx, input); err != nil {
		t.Fatal(err)
	}

	snapshot, err := repositories.LoadSemanticUnitGraph(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}

	if len(snapshot.Units) != 6 {
		t.Fatalf("len(snapshot.Units) = %d, want 6 (one of every kind)", len(snapshot.Units))
	}
	seenKinds := map[SemanticUnitKind]bool{}
	for _, unit := range snapshot.Units {
		seenKinds[unit.Kind] = true
	}
	for _, kind := range []SemanticUnitKind{
		SemanticUnitAtom, SemanticUnitMolecule, SemanticUnitComposition,
		SemanticUnitControl, SemanticUnitRegistration, SemanticUnitReuse,
	} {
		if !seenKinds[kind] {
			t.Errorf("round-tripped graph is missing kind %q", kind)
		}
	}

	moleculeUnit := findSemanticUnit(t, snapshot, "molecule:formatSum")
	if len(moleculeUnit.DependsOn) != 1 || moleculeUnit.DependsOn[0] != "atom:addValues" {
		t.Errorf("molecule:formatSum.DependsOn = %v, want [atom:addValues]", moleculeUnit.DependsOn)
	}
	wantPlanned := []string{"bu-1", "bu-2", "bu-3"}
	if !stringSlicesEqual(moleculeUnit.PlannedUnitIDs, wantPlanned) {
		t.Errorf("molecule:formatSum.PlannedUnitIDs = %v, want %v", moleculeUnit.PlannedUnitIDs, wantPlanned)
	}

	compositionUnit := findSemanticUnit(t, snapshot, "composition:formatSum")
	if len(compositionUnit.DependsOn) != 2 {
		t.Errorf("composition:formatSum.DependsOn = %v, want 2 entries", compositionUnit.DependsOn)
	}

	if len(snapshot.Fusions) != 1 {
		t.Fatalf("len(snapshot.Fusions) = %d, want exactly 1", len(snapshot.Fusions))
	}
	fusion := snapshot.Fusions[0]
	if fusion.DeclarationName != "formatSum" || fusion.UnitID != "molecule:formatSum" {
		t.Errorf("fusion = %#v, want DeclarationName=formatSum UnitID=molecule:formatSum", fusion)
	}
	if !stringSlicesEqual(fusion.PlannedUnitIDs, wantPlanned) {
		t.Errorf("fusion.PlannedUnitIDs = %v, want %v", fusion.PlannedUnitIDs, wantPlanned)
	}
}

func TestR38DECOMP001_RecordSemanticUnitGraphRefusesInvalidKind(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5910)
	repositories, projectID, taskID, runID := fixture.repositories, fixture.projectID, fixture.taskID, fixture.runID

	err := repositories.RecordSemanticUnitGraph(ctx, RecordSemanticUnitGraph{
		ProjectID: projectID, TaskID: taskID, RunID: runID,
		Units: []SemanticUnitRecord{
			{UnitID: "atom:x", Kind: SemanticUnitKind("not-a-real-kind"), Name: "x"},
		},
	})
	if err == nil {
		t.Fatal("expected an error refusing an unrecognized unit kind, got nil")
	}
}

func TestR38DECOMP001_RecordSemanticUnitGraphRefusesFusionWithFewerThanTwoPlannedUnits(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5920)
	repositories, projectID, taskID, runID := fixture.repositories, fixture.projectID, fixture.taskID, fixture.runID

	err := repositories.RecordSemanticUnitGraph(ctx, RecordSemanticUnitGraph{
		ProjectID: projectID, TaskID: taskID, RunID: runID,
		Units: []SemanticUnitRecord{
			{UnitID: "atom:x", Kind: SemanticUnitAtom, Name: "x"},
		},
		Fusions: []SemanticUnitFusionRecord{
			{DeclarationName: "x", UnitID: "atom:x", PlannedUnitIDs: []string{"bu-1"}},
		},
	})
	if err == nil {
		t.Fatal("expected an error refusing a fusion record naming fewer than two planned units, got nil")
	}
}

func TestR38DECOMP001_RecordSemanticUnitGraphIsIdempotentUnderRetry(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5930)
	repositories, projectID, taskID, runID := fixture.repositories, fixture.projectID, fixture.taskID, fixture.runID

	input := RecordSemanticUnitGraph{
		ProjectID: projectID, TaskID: taskID, RunID: runID,
		Units: []SemanticUnitRecord{{UnitID: "atom:x", Kind: SemanticUnitAtom, Name: "x"}},
	}
	if err := repositories.RecordSemanticUnitGraph(ctx, input); err != nil {
		t.Fatal(err)
	}
	if err := repositories.RecordSemanticUnitGraph(ctx, input); err != nil {
		t.Fatalf("retrying an identical record must be idempotent, got: %v", err)
	}
	snapshot, err := repositories.LoadSemanticUnitGraph(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Units) != 1 {
		t.Fatalf("len(snapshot.Units) = %d after retrying an identical write, want 1", len(snapshot.Units))
	}
}

func TestR38DECOMP001_LoadSemanticUnitGraphEmptyForUnknownRun(t *testing.T) {
	ctx := t.Context()
	fixture := newRegretFixture(t, 5940)

	snapshot, err := fixture.repositories.LoadSemanticUnitGraph(ctx, fixture.runID)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshot.Units) != 0 || len(snapshot.Fusions) != 0 {
		t.Fatalf("expected an empty snapshot for a run with nothing recorded, got %#v", snapshot)
	}
}

func findSemanticUnit(t *testing.T, snapshot SemanticUnitGraphSnapshot, unitID string) SemanticUnitRecord {
	t.Helper()
	for _, unit := range snapshot.Units {
		if unit.UnitID == unitID {
			return unit
		}
	}
	t.Fatalf("unit %q not found in snapshot", unitID)
	return SemanticUnitRecord{}
}
