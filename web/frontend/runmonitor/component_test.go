package runmonitor

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

func TestRunSelectorCarriesOpaqueArtifactIdentities(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(), FollowLatest: true,
		Runs: []RunRef{
			{ID: "20260823T120000Z-isolated-rung-157-1", Label: "rung 157 · 08-23 12:00"},
			{ID: "20260823T130000Z-isolated-rung-158-2", Label: "rung 158 · 08-23 13:00", Selected: true, Live: true},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-artifact-selector"`,
		`aria-label="Load a retained rung artifact for review"`,
		`value="20260823T120000Z-isolated-rung-157-1"`,
		`data-component="run-monitor-follow-latest"`,
		`aria-label="Follow latest run after this run ends"`,
		`data-state="on"`,
		`checked`,
		`Follow latest`,
		`selected`,
		`retained`,
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("selector output missing %q", required)
		}
	}
	if strings.Contains(output, `.artifacts`) || strings.Contains(output, `codeflux.sqlite3`) {
		t.Fatal("selector exposed a filesystem path")
	}
}

func TestFollowLatestToggleRendersOffWithoutClaimingItIsChecked(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
		Runs: []RunRef{{ID: "retained-rung", Label: "rung 157", Selected: true}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	start := strings.Index(output, `data-component="run-monitor-follow-latest"`)
	if start < 0 {
		t.Fatal("follow-latest toggle was not rendered")
	}
	end := strings.Index(output[start:], ">")
	if end < 0 {
		t.Fatal("follow-latest input did not have a closing bracket")
	}
	input := output[start : start+end]
	if !strings.Contains(input, `data-state="off"`) {
		t.Fatalf("off toggle missing state marker: %s", input)
	}
	if strings.Contains(input, "checked") {
		t.Fatalf("off toggle was rendered checked: %s", input)
	}
}

func TestRunMetricsRenderHistoryAndUnknownCostHonestly(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	monitor.Attempt = 3
	monitor.TaskState = "executing"
	monitor.Metrics = RunMetrics{
		Attempts:             3,
		Rejections:           2,
		RecordedSpanMeasured: true,
		RecordedSpan:         90 * time.Second,
		Cost:                 CostSummary{Calls: 2, UnknownCalls: 2},
	}
	stage := monitor.Stages["instructions"]
	stage.State = pipeline.StateSatisfied
	stage.ElapsedMeasured = true
	stage.Elapsed = 1500 * time.Millisecond
	stage.History = StageHistory{
		Visits: 3, Satisfied: 2, Failed: 1,
		ElapsedMeasured: true, Elapsed: 2500 * time.Millisecond,
		Cost: CostSummary{Known: true, Numerator: 3, Denominator: 2, Currency: "USD", Calls: 2, UnknownCalls: 1},
	}
	monitor.Stages["instructions"] = stage

	output, err := ui.RenderToString(RunMonitorCard(Props{Mode: mode, State: Ready, Monitor: monitor}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-stage-history"`,
		"3 attempts", "2 rejections", "rung span 1m30s", "2 unpriced",
		"visits 3", "loops 2", "rejected 1", "passed 2", "total 2.5s",
		"USD 0.015 known + 1 unpriced",
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("metrics output missing %q", required)
		}
	}
	if strings.Contains(output, "USD 0 + 2 unpriced") || strings.Contains(output, "USD 0.00 + 2 unpriced") {
		t.Fatal("unknown rung cost was rendered as zero")
	}
}

func TestRunContextPromotesAndGroupsRecordedMetadata(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	monitor.Metadata = []MetadataFact{
		{Key: "friendly_name", Value: "158 keeps an audit trail that shows if it was altered"},
		{Key: "harness_git_revision", Value: "06e4a09"},
		{Key: "ladder_ticket", Value: "rung-158"},
		{Key: "launched_at_utc", Value: "2026-08-23T21:42:18Z"},
		{Key: "model_transport", Value: "codex-exec"},
		{Key: "operator_name", Value: "Claude"},
		{Key: "refinement_mode", Value: "essential"},
		{Key: "requirement_prompt", Value: "Write an append-only audit trail."},
		{Key: "future_review_fact", Value: "still visible"},
	}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
		Activity: []ActivityEntry{{Sequence: 1, Kind: "thread-created", Summary: "started"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`aria-label="Run context"`,
		`data-component="run-monitor-metadata-details"`,
		"158 keeps an audit trail that shows if it was altered",
		"Ladder ticket: rung-158", "Model transport: codex-exec",
		"All recorded metadata (9 facts)",
		`group="identity"`, `group="execution"`, `group="operator"`,
		`group="specification"`, `group="additional"`,
		"Requirement prompt", "Write an append-only audit trail.",
		"Future review fact", "still visible",
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("run context output missing %q", required)
		}
	}
	if strings.Contains(output, `<details open`) {
		t.Fatal("long run metadata expanded by default")
	}
	contextIndex := strings.Index(output, `data-component="run-monitor-metadata"`)
	activityIndex := strings.Index(output, `data-component="run-monitor-activity-log"`)
	if contextIndex < 0 || activityIndex < 0 || contextIndex > activityIndex {
		t.Fatalf("run context was not promoted before activity: context=%d activity=%d", contextIndex, activityIndex)
	}
}

func TestRunContextExplainsPreMigrationArtifact(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{Mode: mode, State: Ready, Monitor: NewMonitor()}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, "predates migration 103") {
		t.Fatal("metadata-free retained rung looked like an unfinished load")
	}
}

func TestActivityLogDeclaresStickyHalfViewportContract(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
		Activity: []ActivityEntry{{Sequence: 1, Kind: "message-final", Summary: "working"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-activity-log"`,
		`data-persist-key="activity"`,
		`data-position="sticky-top"`,
		`data-max-height="50vh"`,
		`data-follow="tail"`,
		`open`,
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("sticky activity output missing %q", required)
		}
	}
}

func TestPipelineAndActivityArePersistableNativeDisclosures(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	stage := monitor.Stages["instructions"]
	stage.State = pipeline.StateSatisfied
	monitor.Stages["instructions"] = stage
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
		Activity: []ActivityEntry{{Sequence: 1, Kind: "message-final", Summary: "working"}},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-pipeline-tracker"`,
		`data-persist-key="pipeline"`,
		`aria-label="Pipeline tracker"`,
		`Pipeline tracker · 1 of 65 reached`,
		`data-component="run-monitor-pipeline-body"`,
		`data-component="run-monitor-activity-log"`,
		`data-persist-key="activity"`,
		`aria-label="Rung activity"`,
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("persistable disclosure output missing %q", required)
		}
	}
	if strings.Count(output, `<details`) < 4 {
		t.Fatal("plan, source, activity, and pipeline were not rendered as native disclosures")
	}
}

func TestStageStatusUsesGlyphWithHoverAndAccessibleName(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	stage := monitor.Stages["instructions"]
	stage.State = pipeline.StateSatisfied
	monitor.Stages["instructions"] = stage

	output, err := ui.RenderToString(RunMonitorCard(Props{Mode: mode, State: Ready, Monitor: monitor}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`data-component="run-monitor-stage-status"`,
		`data-state="satisfied"`,
		`title="Status: satisfied"`,
		`aria-label="Status: satisfied"`,
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("stage status glyph missing %q", required)
		}
	}
	if strings.Contains(output, `data-component="run-monitor-stage-status" aria-label="Status: satisfied">satisfied`) {
		t.Fatal("stage status rendered its label as visible text instead of a glyph")
	}
}

func TestPlanAndSourceReviewExposeReadableArtifacts(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
		Artifacts: ReviewArtifacts{
			Plan: PlanReview{Present: true, Revision: 4, Overview: "Goal: ship it", Steps: []PlanStepReview{{
				Ordinal: 1, Kind: "edit", Title: "Write app/main.go", Detail: "Implement the entry point.", Files: []string{"app/main.go"},
			}}},
			Sources: []SourceReview{
				{Path: "app/main.go", State: "in progress", Content: "package main\n\nvar field = \"<safe>\"\n", Bytes: 40},
				{Path: "app/main_test.go", State: "pending"},
			},
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{
		`aria-label="Plan and source review"`,
		`data-component="run-monitor-plan"`,
		"Plan · revision 4 · 1 step",
		"Goal: ship it", "Write app/main.go", "Implement the entry point.",
		`data-component="run-monitor-source"`,
		"Source · 0 written · 1 in progress · 1 pending",
		`data-component="run-monitor-source-file"`,
		`data-path="app/main.go"`, `data-state="in progress"`,
		"package main", "&lt;safe&gt;",
		"This planned file has not been written yet.",
	} {
		if !strings.Contains(output, required) {
			t.Fatalf("plan/source review missing %q", required)
		}
	}
	if strings.Contains(output, `var field = "<safe>"`) {
		t.Fatal("source content was not HTML-escaped")
	}
}

func TestLoadingStateReportsWhatItIsWaitingForWhenTheCallerKnows(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	note := "Waiting for rung 159 to start writing (launched 22:05:00)."
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Loading, Monitor: NewMonitor(), Note: note,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output, `data-component="run-monitor-loading-note"`) {
		t.Fatal("loading note region was not rendered")
	}
	if !strings.Contains(output, "Waiting for rung 159 to start writing") {
		t.Fatalf("loading output did not carry the caller's note: %s", output)
	}
	if strings.Contains(output, "Loading the flow ledger") {
		t.Fatal("the generic sentence survived beside a specific one")
	}
	if strings.Contains(output, `data-component="run-monitor-stage"`) {
		t.Fatal("an unattached monitor rendered stage rows, which would claim a ledger it does not have")
	}

	generic, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Loading, Monitor: NewMonitor(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(generic, "Loading the flow ledger") {
		t.Fatal("a caller with no note lost the loading sentence entirely")
	}
}

// TestCurrentStageCarriesAVisibleLabelNotOnlyColourAndMotion is the
// repository's "do not rely on colour alone for status" rule applied to the
// one row the spine calls current.
//
// PIPE-160j replaced the *repeated* per-stage status words with a glyph, and
// took the current marker down with them: afterwards "current" survived only
// in the status glyph's title and aria-label. That leaves a sighted user with
// an accent border, an accent light, and a pulse. The pulse is enhancement
// only and is removed for reduced-motion users by design, so at that setting
// the frontier of a 65-stage flow is distinguished by colour and nothing
// else -- which is the failure the rule names.
//
// "current" is not one of the repeated words PIPE-160j was about. Exactly one
// stage carries it, so rendering it as text costs one label on the whole
// page and is the cheapest honest fix.
func TestCurrentStageCarriesAVisibleLabelNotOnlyColourAndMotion(t *testing.T) {
	for _, reducedMotion := range []bool{false, true} {
		mode := primitives.Mode{
			Theme: design.ThemeDark, Density: design.DensityComfortable,
			ReducedMotion: reducedMotion,
		}
		// An empty monitor has recorded nothing, so the spine's frontier is
		// the first declared stage of the flow.
		output, err := ui.RenderToString(RunMonitorCard(Props{
			Mode: mode, State: Ready, Monitor: NewMonitor(),
		}))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(output, `data-current="true"`) {
			t.Fatalf("reduced-motion=%t: fixture has no current stage to check",
				reducedMotion)
		}
		if !strings.Contains(output, `data-component="run-monitor-stage-current"`) {
			t.Fatalf("reduced-motion=%t: current stage has no visible marker "+
				"element; colour and motion are carrying the status alone",
				reducedMotion)
		}
		if !strings.Contains(output, ">current<") {
			t.Fatalf("reduced-motion=%t: the current marker rendered no text; "+
				"an attribute is not visible", reducedMotion)
		}
	}
}

// TestOnlyTheCurrentStageRendersTheCurrentLabel guards the cheap way to pass
// the test above: labelling every row.
func TestOnlyTheCurrentStageRendersTheCurrentLabel(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: NewMonitor(),
	}))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(output, `data-component="run-monitor-stage-current"`); got != 1 {
		t.Fatalf("current markers = %d, want exactly 1", got)
	}
}

// TestCompletedFlowHasNoCurrentLabel: once every declaration has a ledger
// row there is no frontier, and a marker left behind would point at a stage
// nothing is working on.
func TestCompletedFlowHasNoCurrentLabel(t *testing.T) {
	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	monitor := NewMonitor()
	for _, stage := range pipeline.Flow {
		monitor.Stages[stage.Name] = StageView{
			Number: stage.Number, Name: stage.Name, State: pipeline.StateSatisfied,
		}
	}
	output, err := ui.RenderToString(RunMonitorCard(Props{
		Mode: mode, State: Ready, Monitor: monitor,
	}))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(output, `data-component="run-monitor-stage-current"`) {
		t.Fatal("a completed flow still marked a stage current")
	}
}
