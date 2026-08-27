package runmonitor

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

// PIPE-160d. The campaign grew four durable structures the monitor could not
// see, and one it could see only after the run was over. These tests fix the
// contract for each: what the reducer accepts, what it refuses to carry, and
// what the surface must render.

// TestLedgerUpdateCarriesTheTypedEvidenceEnvelope: evidence reaches the
// projection already parsed by pipeline.ParseStageEvidence. The reducer must
// carry the typed envelope through unchanged rather than re-deriving it, and
// the component must render population, skip authority, and the
// measured/unmeasured split -- the three facts an operator opens the database
// for today.
func TestLedgerUpdateCarriesTheTypedEvidenceEnvelope(t *testing.T) {
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{
			Attempt: 4,
			Rows: []pipelineledger.StageRow{
				{Number: 1, Name: "instructions", State: pipeline.StateSatisfied},
			},
			Evidence: map[string]StageEvidenceView{
				"instructions": {
					Parsed:               true,
					PopulationPresent:    true,
					PopulationSubject:    "declared instructions",
					PopulationExamined:   12,
					PopulationDerivation: "enumerated",
					Measured:             []string{"every instruction has a source"},
					Unmeasured:           []string{"instructions are complete"},
				},
			},
		},
	})
	stage, ok := monitor.Stages["instructions"]
	if !ok {
		t.Fatal("stage row did not survive the ledger update")
	}
	if !stage.Evidence.Parsed {
		t.Fatal("evidence envelope did not reach the stage view")
	}
	if stage.Evidence.PopulationExamined != 12 {
		t.Fatalf("examined = %d, want 12", stage.Evidence.PopulationExamined)
	}
	if len(stage.Evidence.Measured) != 1 || len(stage.Evidence.Unmeasured) != 1 {
		t.Fatalf("measured/unmeasured split lost: %+v", stage.Evidence)
	}
}

// TestEvidenceEnvelopeIsNotAliasedIntoTheMonitor keeps Reduce's value
// discipline: the caller's slices must not be reachable from the reduced
// monitor, or a later poll mutating its own buffer would mutate rendered
// state.
func TestEvidenceEnvelopeIsNotAliasedIntoTheMonitor(t *testing.T) {
	measured := []string{"first"}
	evidence := map[string]StageEvidenceView{
		"instructions": {Parsed: true, Measured: measured},
	}
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{
			Rows:     []pipelineledger.StageRow{{Number: 1, Name: "instructions"}},
			Evidence: evidence,
		},
	})
	measured[0] = "mutated"
	delete(evidence, "instructions")
	if got := monitor.Stages["instructions"].Evidence.Measured[0]; got != "first" {
		t.Fatalf("measured claim aliased the caller's slice: %q", got)
	}
}

// TestObligationsReduceIntoRaisedDischargedAndOutstanding is the rung-6
// class: 18 obligations were raised and never discharged, and nothing said so
// while the run was going. The counts must be reducible independently of the
// ledger, because obligations outlive the attempt that raised them.
func TestObligationsReduceIntoRaisedDischargedAndOutstanding(t *testing.T) {
	raised := time.Date(2026, 8, 27, 4, 0, 0, 0, time.UTC)
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateObligations,
		Obligations: ObligationLedger{
			Raised: 3, Discharged: 1,
			Outstanding: []ObligationView{
				{Identity: "atom-contract", Stage: 44, Attempt: 2, Cause: "unproven postcondition", RaisedAt: raised, Ref: "gate_failure_obligations#7"},
				{Identity: "molecule-property", Stage: 51, Attempt: 2, Cause: "no property test", RaisedAt: raised, Ref: "gate_failure_obligations#8"},
			},
		},
	})
	if monitor.Obligations.Raised != 3 || monitor.Obligations.Discharged != 1 {
		t.Fatalf("obligation counts = %+v", monitor.Obligations)
	}
	if got := monitor.Obligations.Undischarged(); got != 2 {
		t.Fatalf("undischarged = %d, want 2", got)
	}
	if len(monitor.Obligations.Outstanding) != 2 {
		t.Fatalf("outstanding entries = %d, want 2", len(monitor.Obligations.Outstanding))
	}
}

// TestUndischargedNeverGoesNegative: raised and discharged come from two
// counts over the same table, and a discharge recorded for an obligation
// raised before the watch began would otherwise render as a negative
// backlog, which reads as a bug in the run rather than in the window.
func TestUndischargedNeverGoesNegative(t *testing.T) {
	ledger := ObligationLedger{Raised: 1, Discharged: 4}
	if got := ledger.Undischarged(); got != 0 {
		t.Fatalf("undischarged = %d, want 0", got)
	}
}

// TestObligationLedgerIsNotAliased: same value discipline as the evidence
// envelope.
func TestObligationLedgerIsNotAliased(t *testing.T) {
	outstanding := []ObligationView{{Identity: "atom-contract"}}
	monitor := Reduce(NewMonitor(), Update{
		Kind:        UpdateObligations,
		Obligations: ObligationLedger{Raised: 1, Outstanding: outstanding},
	})
	outstanding[0].Identity = "mutated"
	if got := monitor.Obligations.Outstanding[0].Identity; got != "atom-contract" {
		t.Fatalf("outstanding entries aliased the caller's slice: %q", got)
	}
}

// TestPlanningRejectionStreakCarriesCountsAndNeverText is the redaction
// boundary. The identical-rejection breaker already normalizes rejection
// reports with digitFreePlanningRejection and counts repeats; the operator
// needs the COUNT live. Rejection bytes are not the monitor's to carry, so
// the type has nowhere to put them.
func TestPlanningRejectionStreakCarriesCountsAndNeverText(t *testing.T) {
	monitor := Reduce(NewMonitor(), Update{
		Kind:     UpdatePlanningRejections,
		Planning: PlanningRejectionStreak{Rejections: 5, Streak: 3, Distinct: 2},
	})
	if monitor.Planning.Rejections != 5 || monitor.Planning.Streak != 3 {
		t.Fatalf("planning streak = %+v", monitor.Planning)
	}
	if !monitor.Planning.Repeating() {
		t.Fatal("a streak of 3 identical rejections did not report as repeating")
	}
	if (PlanningRejectionStreak{Rejections: 2, Streak: 1, Distinct: 2}).Repeating() {
		t.Fatal("distinct rejections reported as repeating")
	}
}

// TestVirtualOutputsListWithoutMaterializing is PIPE-169's whole point: the
// monitor lists what a run produced and materializes nothing on its own.
func TestVirtualOutputsListWithoutMaterializing(t *testing.T) {
	created := time.Date(2026, 8, 27, 5, 0, 0, 0, time.UTC)
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateVirtualOutputs,
		VirtualOutputs: []VirtualOutputView{
			{Ref: strings.Repeat("a", 64), Kind: "run-report", Name: "run-report.txt", SizeBytes: 7655337, CreatedAt: created},
		},
	})
	if len(monitor.VirtualOutputs) != 1 {
		t.Fatalf("virtual outputs = %d, want 1", len(monitor.VirtualOutputs))
	}
	if monitor.VirtualOutputs[0].Materialized {
		t.Fatal("listing an output reported it as already written to disk")
	}
}

// TestStageDisclosureReportsAvailabilityNotContent: the monitor says whether
// a rationale and a stage log CAN be read, and does not carry either. A
// surface that inlined them would put unbounded redacted prose on a page
// polled every 750ms.
func TestStageDisclosureReportsAvailabilityNotContent(t *testing.T) {
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{
			Rows: []pipelineledger.StageRow{{Number: 1, Name: "instructions", State: pipeline.StateSatisfied}},
			Disclosure: map[string]StageDisclosure{
				"instructions": {
					RationaleAvailable: true,
					RationaleCode:      "gate-satisfied",
					RationaleActor:     "harness",
					LogAvailable:       true,
				},
			},
		},
	})
	stage := monitor.Stages["instructions"]
	if !stage.Disclosure.RationaleAvailable || stage.Disclosure.RationaleCode != "gate-satisfied" {
		t.Fatalf("disclosure = %+v", stage.Disclosure)
	}
	if !stage.Disclosure.LogAvailable {
		t.Fatal("stage log availability was lost")
	}
}

// TestHistoricalRationaleIsNotReportedAsAvailable: the ledger backfills
// rationale_code with 'historical-unknown' and a placeholder sentence for
// every row written before the column existed. Reporting those as an
// available rationale would send an operator to open a record that says
// nothing, which is worse than saying there is none.
func TestHistoricalRationaleIsNotReportedAsAvailable(t *testing.T) {
	if RationaleIsAvailable("historical-unknown", "harness") {
		t.Fatal("a historical placeholder was reported as an available rationale")
	}
	if RationaleIsAvailable("", "harness") {
		t.Fatal("an empty rationale code was reported as available")
	}
	if !RationaleIsAvailable("gate-satisfied", "harness") {
		t.Fatal("a real rationale code was reported as unavailable")
	}
}

// TestNewStructuresRenderOnTheSurface closes the loop: a reducer that carries
// facts nothing renders has not made them visible, which is the whole
// complaint the ticket opens with.
func TestNewStructuresRenderOnTheSurface(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	monitor = Reduce(monitor, Update{
		Kind: UpdateLedger,
		Ledger: LedgerUpdate{
			Attempt: 2,
			Rows:    []pipelineledger.StageRow{{Number: 1, Name: "instructions", State: pipeline.StateSatisfied}},
			Evidence: map[string]StageEvidenceView{"instructions": {
				Parsed: true, PopulationPresent: true,
				PopulationSubject: "declared instructions", PopulationExamined: 12,
				Measured: []string{"sourced"}, Unmeasured: []string{"complete"},
			}},
			Disclosure: map[string]StageDisclosure{"instructions": {
				RationaleAvailable: true, RationaleCode: "gate-satisfied", LogAvailable: true,
			}},
		},
	})
	monitor = Reduce(monitor, Update{
		Kind: UpdateObligations,
		Obligations: ObligationLedger{Raised: 18, Discharged: 0, Outstanding: []ObligationView{
			{Identity: "atom-contract", Stage: 44, Cause: "unproven postcondition", Ref: "gate_failure_obligations#7"},
		}},
	})
	monitor = Reduce(monitor, Update{
		Kind:     UpdatePlanningRejections,
		Planning: PlanningRejectionStreak{Rejections: 5, Streak: 3, Distinct: 2},
	})
	monitor = Reduce(monitor, Update{
		Kind: UpdateVirtualOutputs,
		VirtualOutputs: []VirtualOutputView{
			{Ref: strings.Repeat("a", 64), Kind: "run-report", Name: "run-report.txt", SizeBytes: 2048},
		},
	})

	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-obligations"`,
		"18 raised", "0 discharged", "18 undischarged",
		"gate_failure_obligations#7",
		`data-component="run-monitor-planning-rejections"`,
		"3 identical in a row",
		`data-component="run-monitor-virtual-outputs"`,
		"run-report.txt",
		`data-component="run-monitor-virtual-output-materialize"`,
		`data-component="run-monitor-stage-evidence"`,
		"examined 12",
		"1 measured", "1 unmeasured",
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("surface is missing %q", required)
		}
	}
}

// TestUndischargedObligationsAreNotConveyedByColourAlone: the backlog is the
// headline number of this whole ticket, so it must read as a number and a
// word, not as a red pill.
func TestUndischargedObligationsAreNotConveyedByColourAlone(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := Reduce(NewMonitor(), Update{
		Kind:        UpdateObligations,
		Obligations: ObligationLedger{Raised: 18, Discharged: 0},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{Mode: mode, State: Ready, Monitor: monitor}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "18 undischarged") {
		t.Fatal("the undischarged backlog rendered without its count in words")
	}
}

// TestEmptyStructuresSayNothingRatherThanZero: a run that raised no
// obligations and a watch that has not read them yet are different states,
// and rendering "0 undischarged" for the second is a false all-clear.
func TestEmptyStructuresSayNothingRatherThanZero(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, "undischarged") {
		t.Fatal("an unread obligation ledger rendered as an all-clear")
	}
	if strings.Contains(output, `data-component="run-monitor-virtual-outputs"`) {
		t.Fatal("an unread virtual-output listing rendered as an empty listing")
	}
}

// TestSpineCarriesTheEvidenceOverlay is a regression test for the way Spine
// composes a stage view: it rebuilds every row from the CURRENT binary's flow
// declaration and overlays only the ledger-owned fields by name. Each new
// per-stage fact therefore has to be added to that overlay explicitly, and
// one that is not silently renders as absent -- which looks exactly like a
// stage that recorded nothing, the one reading this surface must never get
// wrong.
func TestSpineCarriesTheEvidenceOverlay(t *testing.T) {
	first := pipeline.Flow[0]
	monitor := NewMonitor()
	monitor.Stages[first.Name] = StageView{
		Number: first.Number, Name: first.Name, State: pipeline.StateSatisfied,
		Evidence:   StageEvidenceView{Parsed: true, PopulationExamined: 9},
		Disclosure: StageDisclosure{RationaleAvailable: true, RationaleCode: "gate-satisfied"},
	}
	groups, unphased := Spine(monitor)
	if len(unphased) != 0 {
		t.Fatalf("declared stage landed in unphased: %+v", unphased)
	}
	for _, group := range groups {
		for _, stage := range group.Stages {
			if stage.Name != first.Name {
				continue
			}
			if !stage.Evidence.Parsed || stage.Evidence.PopulationExamined != 9 {
				t.Fatalf("evidence envelope dropped by Spine: %+v", stage.Evidence)
			}
			if !stage.Disclosure.RationaleAvailable {
				t.Fatalf("disclosure dropped by Spine: %+v", stage.Disclosure)
			}
			return
		}
	}
	t.Fatalf("stage %q never appeared in the spine", first.Name)
}

// TestMaterializeControlIsHonestWhenNoHostCanPerformIt.
//
// The standalone watcher renders this surface while holding a read-only
// connection, so it supplies no OnMaterialize handler. A control that looked
// live and did nothing would teach a reader to distrust the panel; a control
// that says why it cannot act is the honest state, and the repository
// requires every data-owning component to have one.
func TestMaterializeControlIsHonestWhenNoHostCanPerformIt(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateVirtualOutputs,
		VirtualOutputs: []VirtualOutputView{
			{Ref: strings.Repeat("a", 64), Kind: "run-report", Name: "run-report.txt", SizeBytes: 2048},
		},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `data-enabled="false"`) {
		t.Fatal("a host with no handler rendered a live materialize control")
	}
	if !strings.Contains(output, "read-only connection") {
		t.Fatal("the disabled control did not say why it cannot act")
	}
	if !strings.Contains(output, "disabled") {
		t.Fatal("the control was not actually disabled")
	}
}

// TestMaterializeControlActivatesWhenAHostCanPerformIt: the seam is real, so
// a host that CAN write a file gets a live control by supplying one function.
func TestMaterializeControlActivatesWhenAHostCanPerformIt(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	ref := strings.Repeat("a", 64)
	monitor := Reduce(NewMonitor(), Update{
		Kind:           UpdateVirtualOutputs,
		VirtualOutputs: []VirtualOutputView{{Ref: ref, Kind: "run-report", Name: "run-report.txt"}},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
		OnMaterialize: func(string) {},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `data-enabled="true"`) {
		t.Fatal("a host with a handler did not get a live materialize control")
	}
}

// TestAlreadyMaterializedOutputDoesNotOfferToWriteAgain: materialization
// refuses to overwrite by contract, so offering the action again would only
// produce a failure a reader cannot act on.
func TestAlreadyMaterializedOutputDoesNotOfferToWriteAgain(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := Reduce(NewMonitor(), Update{
		Kind: UpdateVirtualOutputs,
		VirtualOutputs: []VirtualOutputView{{
			Ref: strings.Repeat("a", 64), Name: "run-report.txt",
			Materialized: true, MaterializedPath: ".artifacts/run-report.txt",
		}},
	})
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
		OnMaterialize: func(string) {},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, `data-enabled="true"`) {
		t.Fatal("an already-materialized output still offered to be written")
	}
	if !strings.Contains(output, ".artifacts/run-report.txt") {
		t.Fatal("a materialized output did not say where it was written")
	}
}
