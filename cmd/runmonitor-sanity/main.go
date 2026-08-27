// Command runmonitor-sanity exercises the runmonitor projection and its GWC
// rendering end to end without a browser: it feeds a fixed sequence of
// updates (or a JSON ledger file) through runmonitor.Reduce, logs every
// step, renders RunMonitorCard to HTML, checks the output for the markers a
// reader needs, and writes the page under .artifacts for inspection.
//
// It is a sanity tool: no server, no gRPC, no database -- the same updates
// the wired surface will receive are applied by hand here so regressions in
// reduction or rendering fail loudly before they reach the shell.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/web/frontend/design"
	"codeflux.dev/codeflux/web/frontend/pipelineledger"
	"codeflux.dev/codeflux/web/frontend/primitives"
	"codeflux.dev/codeflux/web/frontend/runmonitor"

	"github.com/monstercameron/GoWebComponents/v5/css"
	"github.com/monstercameron/GoWebComponents/v5/ui"
)

type ledgerEntry struct {
	Number int    `json:"number"`
	Name   string `json:"name"`
	State  string `json:"state"`
}

func main() {
	log.SetPrefix("runmonitor-sanity: ")
	log.SetFlags(log.Ltime)

	outFlag := flag.String("out", filepath.Join(".artifacts", "runmonitor"), "output directory under .artifacts")
	ledgerFlag := flag.String("ledger", "", "optional JSON file of ledger rows: [{number,name,state}]")
	lightFlag := flag.Bool("light", false, "render in light mode instead of dark")
	failFlag := flag.Bool("expect-failed-gate", true, "fail the check if no failed gate appears in the output")
	dbFlag := flag.String("db", "", "watch a live run's SQLite database (read-only) instead of replaying fixtures")
	onceFlag := flag.Bool("once", false, "with -db: poll once and exit instead of watching")
	pollFlag := flag.Duration("poll", 750*time.Millisecond, "with -db: how often to scan for updates")
	listFlag := flag.Bool("list", false, "list every ladder under .artifacts/ladder and exit")
	latestFlag := flag.Bool("latest", false, "auto-select the newest ladder database instead of replaying fixtures")
	httpFlag := flag.String("http", "", "serve the live monitor page on this loopback address while watching (e.g. 127.0.0.1:47390)")
	attachRungFlag := flag.Int("attach-rung", 0, "wait for the run a launcher is starting for this rung and watch it as soon as it exists")
	attachSinceFlag := flag.String("attach-since", "", "with -attach-rung: ignore runs started before this stamp (20060102T150405Z or RFC3339; default: now)")
	attachTimeoutFlag := flag.Duration("attach-timeout", 15*time.Minute, "with -attach-rung: give up if no matching run appears within this long")
	refFlag := flag.String("ref", "", "print the record a narrated line names (e.g. -ref validations#37, -ref seq=127) and exit")
	refHelpFlag := flag.Bool("ref-help", false, "print the map from narrated lines to their records and exit")
	flag.Parse()

	if *refHelpFlag {
		fmt.Print(quickReference)
		return
	}

	var attach *attachTarget
	if *attachRungFlag > 0 {
		if *dbFlag != "" || *latestFlag {
			log.Fatal("-attach-rung names the run to wait for; do not combine it with -db or -latest")
		}
		if *onceFlag {
			log.Fatal("-attach-rung must wait for a run, so it cannot be combined with -once")
		}
		since, err := parseAttachSince(*attachSinceFlag)
		if err != nil {
			log.Fatalf("parse -attach-since: %v", err)
		}
		attach = &attachTarget{rung: *attachRungFlag, since: since, timeout: *attachTimeoutFlag}
	}

	// Serving implies watching, and watching without an explicit database
	// means the newest ladder -- so -http alone does what a tester expects.
	// An attach target is an explicit choice of run and outranks that default.
	if *httpFlag != "" && *dbFlag == "" && *attachRungFlag == 0 {
		*latestFlag = true
	}

	if *refFlag != "" {
		table, row, err := parseReference(*refFlag)
		if err != nil {
			log.Fatalf("read reference: %v", err)
		}
		if *dbFlag == "" {
			ladders, discoverErr := discoverLadders()
			if discoverErr != nil {
				log.Fatalf("discover ladders: %v", discoverErr)
			}
			if len(ladders) == 0 {
				log.Fatal("no -db given and no ladders found under .artifacts/ladder")
			}
			*dbFlag = ladders[len(ladders)-1].dbPath
			log.Printf("resolving against the newest ladder: %s", *dbFlag)
		}
		watch, openErr := openWatch(*dbFlag)
		if openErr != nil {
			log.Fatalf("open %s: %v", *dbFlag, openErr)
		}
		defer watch.close()
		if err := resolveReference(watch.db, os.Stdout, table, row); err != nil {
			log.Fatalf("resolve %s#%d: %v", table, row, err)
		}
		return
	}

	if *listFlag {
		if err := listLadders(); err != nil {
			log.Fatalf("list ladders: %v", err)
		}
		return
	}

	var runs []runmonitor.RunRef
	// Whether the run being watched was picked by this tool or named by the
	// operator. Only the first may be re-picked later: an explicit -db is a
	// request to watch THAT run, including after it finishes.
	chosenByLatest := false
	if *dbFlag == "" && *latestFlag {
		chosenByLatest = true
		ladders, err := discoverLadders()
		if err != nil {
			log.Fatalf("discover ladders: %v", err)
		}
		if len(ladders) == 0 {
			log.Fatal("no ladders found under .artifacts/ladder")
		}
		newest := ladders[len(ladders)-1]
		*dbFlag = newest.dbPath
		log.Printf("auto-selected newest of %d ladders: rung %d started %s",
			len(ladders), newest.rung, newest.started.Format(time.RFC3339))
		runs = runRefsFor(ladders, newest)
	}

	if *dbFlag != "" || attach != nil {
		// Follow only when the run was chosen for the operator rather than by
		// them: an explicit -db names one run and must keep showing it, and an
		// attached launch names the run it is about to create.
		follow := chosenByLatest && !*onceFlag
		runWatchMode(*dbFlag, *onceFlag, *pollFlag, *outFlag, modeFlags(*lightFlag), runs, *httpFlag, follow, attach)
		return
	}

	steps := 0
	step := func(format string, args ...any) {
		steps++
		log.Printf("step %02d %s", steps, fmt.Sprintf(format, args...))
	}

	outDir := *outFlag
	if !strings.Contains(filepath.Clean(outDir), ".artifacts") {
		log.Fatalf("refusing output outside .artifacts: %s", outDir)
	}
	if err := os.MkdirAll(outDir, 0o700); err != nil {
		log.Fatalf("create output directory: %v", err)
	}
	step("output directory ready: %s", outDir)

	mode := primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
	if *lightFlag {
		mode = primitives.Mode{Theme: design.ThemeLight, Density: design.DensityComfortable}
	}

	updates, err := buildUpdates(*ledgerFlag)
	if err != nil {
		log.Fatalf("build updates: %v", err)
	}
	step("built %d updates (%s)", len(updates), updateSource(*ledgerFlag))

	monitor := runmonitor.NewMonitor()
	for i, u := range updates {
		before := len(monitor.Transitions)
		monitor = runmonitor.Reduce(monitor, u)
		if u.Kind == runmonitor.UpdateAttemptDeath && len(monitor.Transitions) == before {
			step("update %02d %s seq=%d REDelivered -> absorbed", i+1, u.Kind, u.Seq)
			continue
		}
		satisfied, failed, blocked, declined, unrecorded := monitor.Counts()
		step("update %02d %-14s seq=%d -> satisfied=%d failed=%d blocked=%d declined=%d unrecorded=%d transitions=%d",
			i+1, u.Kind, u.Seq, satisfied, failed, blocked, declined, unrecorded, len(monitor.Transitions))
	}

	groups, unphased := runmonitor.Spine(monitor)
	for _, group := range groups {
		step("spine phase %-14s declared=%d not-reached=%d", group.Phase, len(group.Stages), group.Unrecorded)
	}
	if len(unphased) > 0 {
		log.Fatalf("fixture produced %d unphased stages: reduction must place every row", len(unphased))
	}

	css.Preflight()
	css.Global("body",
		css.Bg(css.Hex(string(mode.Tokens().Colors.Surface1))),
		css.TextColor(css.Hex(string(mode.Tokens().Colors.TextPrimary))),
		css.Padding(css.Px(mode.Tokens().Spacing.LG)),
		css.Font(css.FontStackOf("system-ui", "sans-serif")),
	)
	card := runmonitor.RunMonitorCard(props(mode, monitor))
	output, err := ui.RenderToString(card)
	if err != nil {
		log.Fatalf("render: %v", err)
	}
	step("rendered RunMonitorCard: %d bytes of HTML", len(output))
	styles := css.StyleBlock()
	searchOutput := output + styles

	var problems []string
	checks := []struct{ name, needle string }{
		{"component marker", `data-component="run-monitor"`},
		{"rung activity log", `data-component="run-monitor-activity-log"`},
		{"rung activity row", `data-component="run-monitor-activity-row"`},
		{"redacted activity", "apply-patch succeeded"},
		{"vertical stage row", `data-component="run-monitor-stage"`},
		{"current-stage marker", `data-current="true"`},
		{"visible current-stage label", `data-component="run-monitor-stage-current"`},
		{"pulsing-stage keyframes", "run-monitor-current-stage"},
		{"attempt header", "attempt"},
		{"failed badge", "failed"},
		{"satisfied badge", "satisfied"},
		{"not-reached badge", "not reached"},
		{"unreached declared stage", "molecule-tests · not reached"},
		{"transitions log", "Transitions"},
		{"attempt death cause", "planned files do not all exist yet"},
	}
	for _, check := range checks {
		if strings.Contains(searchOutput, check.needle) {
			step(`contains %-22q ok`, check.needle)
			continue
		}
		problems = append(problems, fmt.Sprintf("missing %s (wanted %q)", check.name, check.needle))
	}
	firstActivity := strings.Index(output, ">#1<")
	secondActivity := strings.Index(output, ">#2<")
	if firstActivity < 0 || secondActivity < 0 || firstActivity >= secondActivity {
		problems = append(problems, "activity rows are not rendered in chronological order")
	} else {
		step("activity rows append chronologically ok")
	}
	if *failFlag && !strings.Contains(output, "contracts") {
		problems = append(problems, "expected the failed contracts gate to appear by name")
	}
	if len(problems) > 0 {
		for _, problem := range problems {
			log.Printf("PROBLEM: %s", problem)
		}
		log.Fatalf("%d sanity problems found", len(problems))
	}

	page := "<!DOCTYPE html>\n<html>\n<head>\n<meta charset=\"utf-8\">\n<title>runmonitor sanity</title>\n" +
		styles +
		"</head>\n<body>\n" + output + "\n</body>\n</html>"
	outPath := filepath.Join(outDir, "monitor.html")
	if err := os.WriteFile(outPath, []byte(page), 0o600); err != nil {
		log.Fatalf("write output: %v", err)
	}

	snapshot := struct {
		Attempt         uint64   `json:"attempt"`
		TaskState       string   `json:"task_state"`
		LastSeq         uint64   `json:"last_seq"`
		Stages          int      `json:"stages_recorded"`
		Satisfied       int      `json:"satisfied"`
		Failed          int      `json:"failed"`
		Blocked         int      `json:"blocked"`
		Declined        int      `json:"declined"`
		Unrecorded      int      `json:"unrecorded"`
		Transitions     int      `json:"transitions"`
		FailedGateNames []string `json:"failed_gate_names"`
	}{}
	snapshot.Attempt = monitor.Attempt
	snapshot.TaskState = monitor.TaskState
	snapshot.LastSeq = monitor.LastSeq
	snapshot.Stages = len(monitor.Stages)
	snapshot.Satisfied, snapshot.Failed, snapshot.Blocked, snapshot.Declined, snapshot.Unrecorded = monitor.Counts()
	snapshot.Transitions = len(monitor.Transitions)
	for _, view := range monitor.Stages {
		if view.State == pipeline.StateFailed {
			snapshot.FailedGateNames = append(snapshot.FailedGateNames, view.Name)
		}
	}
	summary, err := json.MarshalIndent(snapshot, "", "  ")
	if err != nil {
		log.Fatalf("marshal summary: %v", err)
	}
	summaryPath := filepath.Join(outDir, "summary.json")
	if err := os.WriteFile(summaryPath, summary, 0o600); err != nil {
		log.Fatalf("write summary: %v", err)
	}

	step("wrote %s and %s", outPath, summaryPath)
	log.Printf("SANITY OK: %d steps, %d recorded stages, %d transitions", steps, snapshot.Stages, snapshot.Transitions)
}

func updateSource(ledgerPath string) string {
	if ledgerPath != "" {
		return "ledger file " + ledgerPath
	}
	return "built-in rung-155-shaped fixture"
}

// modeFlags resolves the theme flags for watch mode, whose loop lives in
// watch.go and only needs the finished Mode value.
func modeFlags(light bool) primitives.Mode {
	if light {
		return primitives.Mode{Theme: design.ThemeLight, Density: design.DensityComfortable}
	}
	return primitives.Mode{Theme: design.ThemeDark, Density: design.DensityComfortable}
}

func props(mode primitives.Mode, monitor runmonitor.Monitor) runmonitor.Props {
	return runmonitor.Props{
		Mode:    mode,
		State:   runmonitor.Ready,
		Monitor: monitor,
		Activity: []runmonitor.ActivityEntry{
			{Sequence: 1, At: time.Date(2026, 8, 23, 7, 1, 0, 0, time.UTC), Kind: "thread-created", Summary: "thread created: fixture"},
			{Sequence: 2, At: time.Date(2026, 8, 23, 7, 2, 0, 0, time.UTC), Kind: "tool-completed", Summary: "apply-patch succeeded -- app/app.go patched"},
		},
	}
}

// buildUpdates assembles the update sequence: either rows read from a JSON
// ledger file, or the built-in fixture shaped like ladder rung 155 attempt
// 11 -- specification mostly satisfied with contracts failed, the atom-phase
// cascade blocked behind it, program phases satisfied, delivery paused.
func buildUpdates(ledgerPath string) ([]runmonitor.Update, error) {
	rows := defaultFixtureRows()
	if ledgerPath != "" {
		raw, err := os.ReadFile(ledgerPath)
		if err != nil {
			return nil, err
		}
		var entries []ledgerEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, fmt.Errorf("parse %s: %w", ledgerPath, err)
		}
		rows = rows[:0]
		for _, entry := range entries {
			state := pipeline.State(entry.State)
			if !state.Valid() {
				return nil, fmt.Errorf("entry %q has invalid state %q", entry.Name, entry.State)
			}
			rows = append(rows, pipelineledger.StageRow{
				Number: pipeline.Number(entry.Number),
				Name:   entry.Name,
				State:  state,
			})
		}
	}

	at := func(minute int) time.Time { return time.Date(2026, 8, 23, 7, minute, 0, 0, time.UTC) }
	updates := []runmonitor.Update{
		{Kind: runmonitor.UpdateTaskState, Seq: 10, AT: at(0),
			TaskState: runmonitor.TaskStateChanged{From: "", To: "working"}},
		{Kind: runmonitor.UpdateLedger,
			Ledger: runmonitor.LedgerUpdate{Attempt: 11, Rows: rows}},
		{Kind: runmonitor.UpdateAttemptDeath, Seq: 41, AT: at(4),
			Attempt: events.AttemptDeath{Attempt: 3, Phase: "planning", Gate: "plan-incomplete",
				Cause: "planned files do not all exist yet"}},
		// Redelivery of the same event: must be absorbed, not double-logged.
		{Kind: runmonitor.UpdateAttemptDeath, Seq: 41, AT: at(4),
			Attempt: events.AttemptDeath{Attempt: 3, Phase: "planning", Gate: "plan-incomplete",
				Cause: "planned files do not all exist yet"}},
		{Kind: runmonitor.UpdateTaskState, Seq: 77, AT: at(30),
			TaskState: runmonitor.TaskStateChanged{From: "working", To: "paused"}},
	}
	return updates, nil
}

func defaultFixtureRows() []pipelineledger.StageRow {
	row := func(number pipeline.Number, name string, state pipeline.State) pipelineledger.StageRow {
		return pipelineledger.StageRow{Number: number, Name: name, State: state}
	}
	return []pipelineledger.StageRow{
		row(pipeline.StageInstructions, "instructions", pipeline.StateSatisfied),
		row(pipeline.StageClarification, "clarification", pipeline.StateSatisfied),
		row(pipeline.StageAtomicInstructions, "atomic-instructions", pipeline.StateSatisfied),
		row(pipeline.StageDecompositionCover, "decomposition-coverage", pipeline.StateSatisfied),
		row(pipeline.StageContracts, "contracts", pipeline.StateFailed),
		row(pipeline.StageRecall, "recall", pipeline.StateSatisfied),
		row(pipeline.StageAtomCaseSynthesis, "atom-case-synthesis", pipeline.StateBlocked),
		row(pipeline.StageAtomExampleTests, "atom-example-tests", pipeline.StateBlocked),
		row(pipeline.StageAtomVerification, "atom-verification", pipeline.StateBlocked),
		row(pipeline.StageAtomFuzz, "atom-fuzz", pipeline.StateFailed),
		row(pipeline.StageAtomMutation, "atom-mutation", pipeline.StateSatisfied),
		row(pipeline.StageAssembly, "assembly", pipeline.StateSatisfied),
		row(pipeline.StageProgram, "program", pipeline.StateSatisfied),
		row(pipeline.StageIntegrationTests, "integration-tests", pipeline.StateSatisfied),
		row(pipeline.StageEndToEndTests, "end-to-end-tests", pipeline.StateSatisfied),
		row(pipeline.StageGlobalInvariants, "global-invariants", pipeline.StateSatisfied),
		row(pipeline.StageAdversarial, "adversarial", pipeline.StateSatisfied),
		row(pipeline.StageRepetition, "repetition", pipeline.StateSatisfied),
		row(pipeline.StagePlatformMatrix, "platform-matrix", pipeline.StateSatisfied),
		row(pipeline.StageEvidenceBundle, "evidence-bundle", pipeline.StateSatisfied),
		row(pipeline.StageHumanAcceptance, "human-acceptance", pipeline.StateBlocked),
		row(pipeline.StageDeliver, "deliver", pipeline.StateBlocked),
		row(pipeline.StageAcceptanceOracle, "acceptance-oracle", pipeline.StateSatisfied),
		row(pipeline.StageSkipAudit, "skip-audit", pipeline.StateSatisfied),
		row(pipeline.StageDifficultyRating, "difficulty-rating", pipeline.StateNotImplemented),
		row(pipeline.StageIndependentReview, "independent-review", pipeline.StateNotImplemented),
	}
}
