package coordinator

import (
	"context"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// PIPE-163i, Round 8's robustness stages (51-58). These are the defect
// proofs: each one fails against the behaviour the audit found and passes
// against the behaviour the stage should have. The interface agreements the
// same round pins live in pipe163i_interface_test.go.

// scaffoldedWorktree lays out a module the way a ladder workspace actually
// reaches a robustness stage: some files were already there before this run
// started (committed, so `git status` reports nothing for them) and some are
// this run's own work (uncommitted). Every other fixture helper in this
// package commits nothing, so every file it writes reads as produced -- which
// is exactly the case that cannot tell a produced-tree scan from a
// whole-module one apart.
//
// scaffold is written and committed first; produced is written afterwards and
// left uncommitted.
func scaffoldedWorktree(t *testing.T, scaffold, produced map[string]string) string {
	t.Helper()
	root := t.TempDir()

	write := func(files map[string]string) {
		for relative, body := range files {
			full := filepath.Join(root, filepath.FromSlash(relative))
			if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	git := func(arguments ...string) {
		t.Helper()
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = root
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(arguments, " "), err, output)
		}
	}

	write(map[string]string{"go.mod": "module codeflux.test/workspace\n\ngo 1.26.0\n"})
	write(scaffold)
	git("init")
	// Committing needs an identity, and the ambient one must not be relied on:
	// a machine with no global user.email fails `git commit` outright, which
	// would read as a broken fixture rather than a missing configuration.
	git("config", "user.email", "fixture@codeflux.test")
	git("config", "user.name", "codeflux fixture")
	git("add", ".")
	git("commit", "-m", "scaffold")
	write(produced)
	return root
}

// producedDirectories is the produced-file scoping every gate in this package
// is supposed to share, expressed as the set of worktree-relative directories
// this run wrote a Go file in. It is the same derivation producedCommands
// (agent_adversarial.go) applies before it will call a main package one of
// this run's commands.
func producedDirectories(t *testing.T, worktree string) map[string]bool {
	t.Helper()
	files, err := producedGoFiles(worktree)
	if err != nil {
		t.Fatalf("the produced files could not be listed: %v", err)
	}
	directories := map[string]bool{}
	for _, file := range files {
		directories[path.Dir(file)] = true
	}
	return directories
}

// TestPIPE163i_CrashRecoveryScansOnlyThisRunsProducedTree is stage 58's
// population defect.
//
// checkCrashRecovery's skip and its verdict both say "this run's produced
// tree", and discoverCrashRecoveryEntrypoints walked the whole module: every
// package-main directory in the repository, whether this run wrote it or not.
// producedCommands' own doc comment already settled the rule for stage 54 --
// "the produced-file scoping that makes every other gate fair has to apply
// here too, or the adversarial stage reports the state of the repository
// instead of the state of the work" -- and stage 58 was the gate that did not
// apply it.
//
// The consequence is not cosmetic. A scaffold main that happens to carry the
// protocol markers is killed, restarted, and reported satisfied under a
// sentence claiming this run produced it, while the program this run actually
// wrote is never driven at all.
func TestPIPE163i_CrashRecoveryScansOnlyThisRunsProducedTree(t *testing.T) {
	worktree := scaffoldedWorktree(t,
		map[string]string{"cmd/scaffold/main.go": crashRecoveryFixtureSource},
		map[string]string{"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n"})

	produced := producedDirectories(t, worktree)
	if produced["cmd/scaffold"] {
		t.Fatal("the fixture did not commit the scaffold: it reads as produced, " +
			"so this test cannot tell the two scans apart")
	}

	_, mains, err := discoverCrashRecoveryEntrypoints(worktree, worktree)
	if err != nil {
		t.Fatalf("discovery errored: %v", err)
	}
	for _, main := range mains {
		relative := strings.TrimPrefix(main, "./")
		if !produced[relative] {
			t.Errorf("stage 58 counts %q as a package-main entry point in "+
				"this run's produced tree, but this run wrote no Go file in "+
				"that directory: the scan is over the whole module and the "+
				"claim is about the produced tree", main)
		}
	}

	outcome := checkCrashRecovery(t.Context(), worktree)
	if outcome.Held {
		t.Fatalf("a run whose only protocol-following main is pre-existing "+
			"scaffold was held satisfied on that scaffold's behaviour: %s",
			outcome.Detail)
	}
	if !outcome.Skipped {
		t.Fatalf("expected a skip naming an empty produced population, got: %s",
			outcome.Detail)
	}
	if strings.Contains(outcome.Detail, "./cmd/scaffold") {
		t.Errorf("the skip names a scaffold entry point as this run's "+
			"produced work: %s", outcome.Detail)
	}
}

// TestPIPE163i_CrashRecoveryStillDrivesAProducedEntryPoint is the other half
// of the discrimination pair: scoping the scan must not stop stage 58 from
// finding the entry point this run really did write, which is the whole
// reason PIPE-151co widened discovery past ./cmd/produced in the first place.
func TestPIPE163i_CrashRecoveryStillDrivesAProducedEntryPoint(t *testing.T) {
	worktree := scaffoldedWorktree(t,
		map[string]string{"doc.go": "package workspace\n"},
		map[string]string{"cmd/generated/main.go": crashRecoveryFixtureSource})

	outcome := checkCrashRecovery(t.Context(), worktree)
	if !outcome.Held {
		t.Fatalf("the entry point this run produced was not driven: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "./cmd/generated") {
		t.Fatalf("the verdict does not name the produced entry point: %s", outcome.Detail)
	}
}

// TestPIPE163i_ConcurrencyVerificationReadsTheRaceDetectorsFinding is stage
// 51's verdict defect.
//
// runRaceDetector classifies `go test -race` three ways -- a reported data
// race, a failure that is not a race, and a clean run -- and
// checkConcurrencyVerification recorded the status beside the verdict without
// ever consulting it. A run on a host where the detector actually runs, whose
// output carries WARNING: DATA RACE, was reported held: "N claim(s) held
// across every interleaving run (race detector: measured)". The word
// "measured" reads as reassurance for the one result that should have failed
// the stage outright.
//
// The claims half is deliberately clean in every case here, so the only thing
// separating the outcomes is what the detector found.
func TestPIPE163i_ConcurrencyVerificationReadsTheRaceDetectorsFinding(t *testing.T) {
	tests := []struct {
		name      string
		report    ResourceDimensionReport
		wantHeld  bool
		wantSkip  bool
		wantInDet string
	}{
		{
			name: "a reported data race fails the stage",
			report: ResourceDimensionReport{
				Status: ResourceMeasured,
				Detail: raceDetectorRaceDetail + "WARNING: DATA RACE",
			},
			wantHeld: false, wantSkip: false, wantInDet: "data race",
		},
		{
			name: "a clean detector run holds",
			report: ResourceDimensionReport{
				Status: ResourceMeasured,
				Detail: raceDetectorCleanDetail,
			},
			wantHeld: true, wantSkip: false, wantInDet: "no-data-race-reported",
		},
		{
			name: "a detector that never ran holds on the claims alone",
			report: ResourceDimensionReport{
				Status: ResourceUnmeasured,
				Detail: "go test -race is unavailable on windows/arm64 (this host)",
			},
			wantHeld: true, wantSkip: false, wantInDet: "unmeasured",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			claims := []ClaimOutcome{{
				Kind: "atomicity", Shared: "counter",
				Requirement: "recording must happen at most once",
				Evidence:    ResourceDimensionReport{Status: ResourceMeasured, Detail: "held across 8 interleavings"},
				Held:        true, Iterations: 8,
			}}
			outcome := concurrencyVerificationVerdict(claims, test.report)

			if outcome.Held != test.wantHeld {
				t.Fatalf("Held = %v, want %v: %s", outcome.Held, test.wantHeld, outcome.Detail)
			}
			if outcome.Skipped != test.wantSkip {
				t.Fatalf("Skipped = %v, want %v: %s", outcome.Skipped, test.wantSkip, outcome.Detail)
			}
			finding, recorded := outcome.Evidence["race_detector_finding"].(string)
			if !recorded {
				t.Fatalf("the verdict records no typed race-detector finding: %#v",
					outcome.Evidence)
			}
			if !strings.Contains(outcome.Detail+" "+finding, test.wantInDet) {
				t.Fatalf("detail %q / finding %q says nothing about %q",
					outcome.Detail, finding, test.wantInDet)
			}
		})
	}
}

// TestPIPE163i_ResourceLifetimeSkipDoesNotClaimTheProgramHasNoResource is
// stage 52's population defect.
//
// The population is keyed on the RELEASE, not the acquisition:
// candidateResourceReleases only records a candidate once it has found a
// Close/Commit/Rollback/Wait call (or a directly-called cancel/release/stop)
// on a locally assigned variable. A program that opens a file and never
// closes it therefore produces no candidate at all -- the single worst case
// this stage exists to catch is the one case it declares to have no
// population -- and the skip then said "there is no declared resource this
// stage can verify the lifetime of", which is a claim about the program made
// from a read of its release calls.
//
// The scan cannot be turned around inside this ticket: nothing derives a
// PIPE-023 declaration from acquisitions, which is this stage's own
// Unestablished entry. What the skip must not do is convert its own
// blindness into a fact about the program.
func TestPIPE163i_ResourceLifetimeSkipDoesNotClaimTheProgramHasNoResource(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "os"

// leak opens a file and never releases it on any path at all.
func leak(name string) *os.File {
	f, err := os.Open(name)
	if err != nil {
		return nil
	}
	return f
}
`,
	})

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, noopVerificationRunner, noGrowthStub)

	if outcome.Held {
		t.Fatalf("a program that releases nothing was held: %s", outcome.Detail)
	}
	if !outcome.Skipped {
		t.Fatalf("expected a skip, got: %s", outcome.Detail)
	}
	if strings.Contains(outcome.Detail, "there is no declared resource") {
		t.Errorf("the skip states as fact that the program has no resource, "+
			"from a scan that can only see resources that ARE released: %s",
			outcome.Detail)
	}
	// PIPE-164e renamed this writer-local key onto the Derivation axis:
	// the subject is the resources, so it flattens as resources_derivation
	// and its value is now the typed "not-derived: <why>" form.
	derivation, recorded := outcome.Evidence["resources_derivation"].(string)
	if !recorded {
		t.Fatalf("the skip records no derivation provenance for its empty "+
			"population: %#v", outcome.Evidence)
	}
	if !strings.HasPrefix(derivation, "not-derived: ") {
		t.Errorf("the derivation is not on the typed honesty axis: %q", derivation)
	}
	if !strings.Contains(derivation, "release") {
		t.Errorf("the recorded derivation does not say the scan is keyed on "+
			"the release call: %q", derivation)
	}
	// The typed authority the evidence bundle accepts must survive the
	// correction: this is still a mechanically established empty population,
	// it is just an empty population of a narrower thing than the old prose
	// claimed.
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("the skip lost its typed authority and now fails the bundle "+
			"closed: %#v", outcome.Evidence)
	}
}

// TestPIPE163i_ResourceLifetimeDoesNotCreditAnActionThatNeverRan is stage
// 52's dynamic-half defect.
//
// The growth measurement repeats an action that shells out to `go test -run
// ^$ ./...` and discards all four of its results -- output, success, timeout,
// and error alike. A module that does not compile fails that command twenty
// times in a row, allocates almost nothing doing so, and produces exactly the
// flat goroutine and heap trace a clean program produces. The stage then
// reported "20 repeated verification passes show no unreclaimed goroutine or
// heap growth", crediting twenty passes that never ran.
func TestPIPE163i_ResourceLifetimeDoesNotCreditAnActionThatNeverRan(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"lib.go": `package lib

import "os"

func readAll(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return nil, nil
}
`,
	})

	failingRunner := func(
		context.Context, string, string, []string, time.Duration,
	) (string, bool, bool, error) {
		return "lib.go:1:1: syntax error", false, false, nil
	}

	outcome := checkResourceLifetimeWithRunner(
		t.Context(), worktree, failingRunner, measureResourceGrowth)

	// Held on the static half, which really did examine every release path.
	// Failing here would fail a correct produced program because the harness
	// could not run, which is the opposite error.
	if !outcome.Held {
		t.Fatalf("the static half's real result was discarded because the "+
			"dynamic half could not run: %s", outcome.Detail)
	}
	if strings.Contains(outcome.Detail, "passes show no unreclaimed") {
		t.Errorf("the verdict credits repeated verification passes that "+
			"never once succeeded: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "unmeasured") {
		t.Errorf("the verdict does not say the repetition half is "+
			"unmeasured: %s", outcome.Detail)
	}
	status, recorded := outcome.Evidence["growth_status"].(string)
	if !recorded {
		t.Fatalf("the dynamic half records no measurement status: %#v", outcome.Evidence)
	}
	if status != string(ResourceUnmeasured) {
		t.Errorf("growth_status = %q, want %q when no repetition succeeded",
			status, ResourceUnmeasured)
	}
}

// TestPIPE163i_ProgramFuzzDepthIsPerCommandNotASum is stage 54's evidence
// defect.
//
// The audit rows require bounded evidence to be labelled by the depth that
// produced it. checkProgramFuzzWithBudget summed iterations across every
// command into one number and kept only the LAST command's
// budget_exhausted_by, so a run where one command was cut off by the time
// budget after two iterations and another ran its full twenty-four reported
// "2 command(s) survived 26 fuzzed execution(s) within the 24-iteration
// budget", with budget_exhausted_by naming whichever command happened to be
// last. Neither number describes either command.
func TestPIPE163i_ProgramFuzzDepthIsPerCommandNotASum(t *testing.T) {
	depths := []programFuzzDepth{
		{Command: "./cmd/deep", Attempted: 24, ExhaustedBy: "iteration-budget"},
		{Command: "./cmd/shallow", Attempted: 2, ExhaustedBy: "time-budget"},
	}

	outcome := programFuzzVerdict(depths, nil, 24, map[string]any{})

	if !outcome.Held {
		t.Fatalf("two clean commands did not hold: %s", outcome.Detail)
	}
	recorded, present := outcome.Evidence["depth_per_command"].([]programFuzzDepth)
	if !present {
		t.Fatalf("the evidence carries no per-command depth: %#v", outcome.Evidence)
	}
	if len(recorded) != 2 {
		t.Fatalf("depth_per_command holds %d entries, want 2", len(recorded))
	}
	if !strings.Contains(outcome.Detail, "./cmd/shallow") ||
		!strings.Contains(outcome.Detail, "time-budget") {
		t.Errorf("the verdict does not say that a command was cut short by "+
			"the time budget, so its shallow depth reads as the full one: %s",
			outcome.Detail)
	}
}

// TestPIPE163i_ProgramFuzzNeverCallsZeroExecutionsSurvival is the other half
// of stage 54's defect: a command that was built and then fuzzed zero times
// -- the context was cancelled before the first iteration -- was reported
// with the same word, "survived", as one that ran its whole budget.
func TestPIPE163i_ProgramFuzzNeverCallsZeroExecutionsSurvival(t *testing.T) {
	depths := []programFuzzDepth{
		{Command: "./cmd/produced", Attempted: 0, ExhaustedBy: "context-cancelled"},
	}

	outcome := programFuzzVerdict(depths, nil, 24, map[string]any{})

	if outcome.Held {
		t.Fatalf("a command nothing was ever run against was held as having "+
			"survived: %s", outcome.Detail)
	}
	if !outcome.Skipped {
		t.Fatalf("expected an unmeasured skip, got: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "./cmd/produced") {
		t.Errorf("the skip does not name the command nothing was run "+
			"against: %s", outcome.Detail)
	}
}

// TestPIPE163i_ReproducibleBuildEmptyPopulationSkipsAreTyped is stage 56's
// evidence-bundle defect.
//
// Stage 56 is a hard gate -- it is not in advisoryStages -- and
// hardGateUnavailable fails a bundle closed on a bare prose skip. Two of the
// stage's three skips are exactly the shape mechanicallyEmptyPopulationSkip
// accepts: a population the run itself established to be empty by scanning
// the produced tree (no Go module at all) or by building it (no main-package
// executable). Both carried prose only, so a library-only program failed the
// run closed for having nothing to hash.
//
// The cgo skip is deliberately NOT included: declining to claim
// reproducibility for a build whose C toolchain this check does not control
// is a principled decline about applicability, not an empty population, and
// dressing it in the empty-population authority would be the false-authority
// shape this campaign is closing.
func TestPIPE163i_ReproducibleBuildEmptyPopulationSkipsAreTyped(t *testing.T) {
	t.Run("no module at all", func(t *testing.T) {
		root := t.TempDir()
		outcome := checkReproducibleBuild(t.Context(), root)
		if !outcome.Skipped {
			t.Fatalf("expected a skip for a tree with no module: %s", outcome.Detail)
		}
		assertEmptyPopulationAuthority(t, outcome)
	})

	t.Run("library-only module", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n",
		})
		outcome := checkReproducibleBuild(t.Context(), worktree)
		if !outcome.Skipped {
			t.Fatalf("expected a skip for a module with no executable: %s", outcome.Detail)
		}
		assertEmptyPopulationAuthority(t, outcome)
	})
}

// assertEmptyPopulationAuthority checks the exact three fields
// mechanicallyEmptyPopulationSkip (agent_stage_delivery.go) requires before
// the run's own evidence bundle will accept a hard gate's skip.
func assertEmptyPopulationAuthority(t *testing.T, outcome stageOutcome) {
	t.Helper()
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("skip_authority = %v, want the typed authority the bundle "+
			"accepts: %#v", outcome.Evidence["skip_authority"], outcome.Evidence)
	}
	if population, _ := outcome.Evidence["population"].(string); strings.TrimSpace(population) == "" {
		t.Errorf("the skip names no population: %#v", outcome.Evidence)
	}
	if mechanism, _ := outcome.Evidence["established_by"].(string); strings.TrimSpace(mechanism) == "" {
		t.Errorf("the skip names no mechanism a reader could re-run: %#v", outcome.Evidence)
	}
}
