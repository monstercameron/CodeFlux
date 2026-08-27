package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163l, Round 8's stages (51-58). Two jobs here: pin the facts two of
// these stages are supposed to agree about, and record -- rather than paper
// over -- the divergences this round found and did not own the files to fix.
// The defect proofs live in pipe163i_robustness_test.go.

// TestPIPE163i_StagesFiftyFourAndFiftyEightScopeToOneProducedTree is the
// agreement that was missing.
//
// Both stages answer the same question -- which runnable programs did this
// run produce -- and both then do something drastic with the answer: stage 54
// builds each one and fuzzes it, stage 58 builds each one and kills it six
// times. Stage 54 has always scoped that answer to the directories this run
// wrote a Go file in (producedCommands). Stage 58 walked the whole module, so
// the two could name different programs for the same run, and stage 58's own
// prose -- "in this run's produced tree" -- described stage 54's scoping, not
// its own.
//
// The invariant is one-directional on purpose: stage 58 additionally requires
// the durable-effect-log protocol, so its set is a SUBSET of the produced
// main packages, never a superset. A superset is the defect.
func TestPIPE163i_StagesFiftyFourAndFiftyEightScopeToOneProducedTree(t *testing.T) {
	tests := []struct {
		name     string
		scaffold map[string]string
		produced map[string]string
	}{
		{
			name:     "a scaffold main this run never touched",
			scaffold: map[string]string{"cmd/scaffold/main.go": crashRecoveryFixtureSource},
			produced: map[string]string{"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n"},
		},
		{
			name:     "a produced main beside a scaffold one",
			scaffold: map[string]string{"cmd/scaffold/main.go": crashRecoveryFixtureSource},
			produced: map[string]string{"cmd/generated/main.go": crashRecoveryFixtureSource},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			worktree := scaffoldedWorktree(t, test.scaffold, test.produced)
			produced := producedDirectories(t, worktree)

			protocol, mains, err := discoverCrashRecoveryEntrypoints(worktree, worktree)
			if err != nil {
				t.Fatalf("stage 58's discovery errored: %v", err)
			}
			for _, directory := range append(append([]string{}, protocol...), mains...) {
				relative := strings.TrimPrefix(directory, "./")
				if !produced[relative] {
					t.Errorf("stage 58 counts %q as this run's work while the "+
						"produced-file scoping stage 54 applies does not: the "+
						"two stages are verifying two different programs",
						directory)
				}
			}
			for _, driven := range protocol {
				found := false
				for _, main := range mains {
					if main == driven {
						found = true
					}
				}
				if !found {
					t.Errorf("stage 58 drives %q without counting it among the "+
						"package-main directories it found", driven)
				}
			}
		})
	}
}

// TestPIPE163i_ConcurrencyDerivationTellsItsThreeAbsencesApart is the CLOSED
// form of a gap this lane reported and another lane fixed.
//
// It was: deriveConcurrencyModel returned the identical (zero model, false)
// for two facts that are not remotely the same -- a produced program that
// USES concurrency and has no model derived for it, and a tree whose Go files
// could not be listed or parsed at all -- and the stage-51 call site rendered
// the second as a sentence about the first ("the produced source uses
// concurrency constructs..."), which is a claim about the program read out of
// a failure to read the program.
//
// The deriver now returns a third value and the call site branches on it, so
// the three cases are distinct. This pin guards that, because a fixed defect
// whose test still describes the defect is how a fix silently regresses.
func TestPIPE163i_ConcurrencyDerivationTellsItsThreeAbsencesApart(t *testing.T) {
	tests := []struct {
		name           string
		worktree       func(t *testing.T) string
		wantDerived    bool
		wantConcurrent bool
	}{
		{
			name: "a sequential program is an honest zero-unit model",
			worktree: func(t *testing.T) string {
				return writeWorktree(t, map[string]string{
					"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n",
				})
			},
			wantDerived: true, wantConcurrent: false,
		},
		{
			name: "a program using concurrency is underived and says which",
			worktree: func(t *testing.T) string {
				return writeWorktree(t, map[string]string{
					"lib.go": "package lib\n\nfunc run() { go func() {}() }\n",
				})
			},
			wantDerived: false, wantConcurrent: true,
		},
		{
			// No Git repository, so producedGoFiles refuses and nothing about
			// this program was read at all. Reporting concurrent here would be
			// the original defect.
			name:        "a tree that could not be read claims nothing about the program",
			worktree:    func(t *testing.T) string { return t.TempDir() },
			wantDerived: false, wantConcurrent: false,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			model, derived, concurrent := deriveConcurrencyModel(test.worktree(t))
			if derived != test.wantDerived {
				t.Errorf("derived = %v, want %v (model %+v)",
					derived, test.wantDerived, model)
			}
			if concurrent != test.wantConcurrent {
				t.Errorf("concurrent = %v, want %v: the two absences are being "+
					"reported as one again", concurrent, test.wantConcurrent)
			}
			if len(model.Units) != 0 || len(model.Shared) != 0 {
				t.Errorf("nothing derives a populated model yet, but got %+v", model)
			}
		})
	}
}

// TestPIPE163i_ConcurrencyVerificationSkipNamesWhoseEmptinessItIs is the
// repaired form of this lane's provenance pin (PIPE-163i, closed in the
// closeout round).
//
// The empty-population skip named "the concurrency model derived from a
// go/ast scan of the produced source" as what established its emptiness, and
// the performer had no way to know whether any scan had run: it took no
// derived flag the way checkSecurityVerification takes declared. A zero-unit
// model reaches it from two unrelated places -- a scan that read the source
// and found no concurrency, and the zero VALUE of a model nothing derived --
// and only the first established anything.
//
// It now takes the flag, so the two are told apart: the derived case keeps
// the empty-population authority the evidence bundle accepts, and the
// underived case records that its emptiness is undetermined rather than
// claiming a scan that never ran.
func TestPIPE163i_ConcurrencyVerificationSkipNamesWhoseEmptinessItIs(t *testing.T) {
	execution := &AgentExecution{}

	derived := execution.checkConcurrencyVerification(
		t.Context(), t.TempDir(), pipeline.ConcurrencyModel{}, nil, 0, 0, true, nil)
	if !derived.Skipped {
		t.Fatalf("a derived zero-unit model must skip, not decide: %s", derived.Detail)
	}
	if derived.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a scan that read the source and found no concurrency is an "+
			"examined-empty population: %+v", derived.Evidence)
	}
	established, _ := derived.Evidence["established_by"].(string)
	if !strings.Contains(established, "derived") {
		t.Errorf("the derived skip names no derivation as its basis: %q", established)
	}

	underived := execution.checkConcurrencyVerification(
		t.Context(), t.TempDir(), pipeline.ConcurrencyModel{}, nil, 0, 0, false, nil)
	if !underived.Skipped {
		t.Fatalf("an underived model must skip, not decide: %s", underived.Detail)
	}
	if underived.Evidence["skip_authority"] != nil {
		t.Errorf("an underived model claims an authority no scan earned: %+v",
			underived.Evidence)
	}
	provenance, recorded := underived.Evidence["model_derivation"].(string)
	if !recorded || !strings.Contains(provenance, "not-derived") {
		t.Errorf("the underived skip does not record that its emptiness is "+
			"undetermined: %+v", underived.Evidence)
	}
}

func TestPIPE163i_FailurePathInjectionSkipNamesTheStoreNotTheProgram(t *testing.T) {
	outcome := EvaluateFailurePathInjection(FailurePathInjectionReport{})

	if !outcome.Skipped {
		t.Fatalf("an empty obligation set must skip, never satisfy: %s", outcome.Detail)
	}
	if outcome.Held {
		t.Fatalf("an unexamined population was reported held: %s", outcome.Detail)
	}
	population, _ := outcome.Evidence["population"].(string)
	established, _ := outcome.Evidence["established_by"].(string)
	if !strings.Contains(population, "registered atom semantic contracts") {
		t.Errorf("the skip does not name the registry as its population: %q", population)
	}
	if !strings.Contains(established, "registered atom semantic contracts") {
		t.Errorf("the skip does not name the store it read: %q", established)
	}
	if !strings.Contains(outcome.Detail, "source comments") {
		t.Errorf("the skip does not say the source-comment failure semantics "+
			"are a separate set it did not read: %s", outcome.Detail)
	}
}

// TestPIPE163i_FailurePathInjectionForcesNothingAtRuntime pins what the stage
// actually establishes, against what its name and its verdict prose say.
//
// "N of M declared failure path(s) were forced" describes a static search of
// the produced test source for an assertion shape that cannot pass unless the
// call returned an error. Nothing is injected, no test is executed, and the
// claim is therefore conditional on those tests passing -- which is another
// stage's verdict entirely. A report can be assembled, decided, and held
// without a single line of the produced program running.
func TestPIPE163i_FailurePathInjectionForcesNothingAtRuntime(t *testing.T) {
	report := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{{
		Obligation: FailurePathObligation{
			AtomName: "ParseLedgerAmount", CaseID: "malformed-amount",
			Representation: "non-nil Go error",
		},
		Forceable: true, Forced: true, ObligationHeld: true,
	}}}

	outcome := EvaluateFailurePathInjection(report)
	if !outcome.Held {
		t.Fatalf("a fully forced obligation set did not hold: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "forced") {
		t.Fatalf("the verdict does not use the word this pin is about: %s", outcome.Detail)
	}
	// The decision is pure over an already-assembled report: no worktree, no
	// process, no test run. Whatever "forced" is worth, it is worth exactly
	// what the produced test suite's own passing verdict is worth.
	t.Log("stage 53 decides `forced` from a static read of test source; its " +
		"claim is conditional on the produced test suite passing, which this " +
		"stage neither runs nor records")
}

// TestPIPE163i_DependencyAuditGreenOverAnUnmeasuredDimension records the
// stage-55 defect this round could not fix from the files it owns.
//
// The five checks are kept scrupulously apart inside AuditDependencies, each
// with its own three-valued status, and known-vulnerabilities is unmeasured on
// EVERY run by construction: no pinned scanner and no offline database exist
// in this repository. auditDependencyStage then reports the stage SATISFIED
// whenever no MEASURED check failed, with the unmeasured dimensions appended
// to the detail prose. Rung 6's row -- "9 dependencies examined; every
// measured check passed; unmeasured: known-vulnerabilities" -- is a green
// stage over a dimension nothing looked at.
//
// The dimensional honesty reaches the per-check evidence keys and the prose
// and stops before the state. REPORTED-ONLY: auditDependencyStage lives in
// agent_stage_appended.go.
func TestPIPE163i_DependencyAuditGreenOverAnUnmeasuredDimension(t *testing.T) {
	// A dependency-carrying module, deliberately: with no dependency at all
	// every check reports not-required and the aggregate this pin is about
	// never arises.
	worktree := scaffoldInheritedModuleWorktree(t)

	report, err := AuditDependencies(worktree, pipeline.DependencyBudget{}, false)
	if err != nil {
		t.Fatalf("the audit could not run: %v", err)
	}
	if report.KnownVulnerabilities.Passed {
		t.Fatal("a check that never ran reports Passed, which its own " +
			"Validate is supposed to refuse")
	}
	if err := report.KnownVulnerabilities.Validate(); err != nil {
		t.Fatalf("the known-vulnerabilities result fails its own Validate: %v", err)
	}

	outcome := (&AgentExecution{}).auditDependencyStage(worktree, nil, false)
	status, recorded := outcome.Evidence["known-vulnerabilities"].(string)
	if !recorded {
		t.Fatalf("the stage records no per-dimension status: %#v", outcome.Evidence)
	}
	// Today's honest claim, pinned so a later fix is a deliberate change and
	// not a surprise: the dimension's status is visible, and the verdict does
	// not read it.
	if status != string(DependencyUnmeasured) {
		t.Fatalf("this pin needs known-vulnerabilities unmeasured against a "+
			"dependency-carrying module; it reported %q", status)
	}
	if !outcome.Held {
		t.Fatalf("this pin records that the stage is SATISFIED over an "+
			"unmeasured dimension; it no longer is, which is the fix landing "+
			"in auditDependencyStage: %s", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "unmeasured") {
		t.Errorf("the satisfied detail does not carry the unmeasured "+
			"dimensions at all: %s", outcome.Detail)
	}
	t.Logf("stage 55 records known-vulnerabilities=%q and still reports the "+
		"stage satisfied; the unmeasured dimension reaches the evidence and "+
		"the detail and never the state", status)
}

// TestPIPE163i_FaultInjectionSimulationIsRecordedButNotDecisive pins today's
// honest claim for stage 57.
//
// partition is armed against a fake seam whose Check returns the error it was
// constructed to return, and its StateIntact is asserted rather than
// observed, so the scenario cannot fail. That is recorded -- Simulated on the
// result, simulated_scenarios in the evidence, and a clause in the detail
// sentence -- and it is not decisive: a report whose scenarios are ALL
// simulated still records SATISFIED, and nothing counts how many reached a
// production boundary.
//
// Building the production/simulation taxonomy into the verdict is its own
// ticket. This pin exists so the gap is a recorded fact rather than a thing
// the next reader has to rediscover from the prose.
func TestPIPE163i_FaultInjectionSimulationIsRecordedButNotDecisive(t *testing.T) {
	everySimulated := pipeline.FaultInjectionReport{}
	for _, name := range []pipeline.FaultScenarioName{
		pipeline.FaultScenarioFullDisk, pipeline.FaultScenarioTimeout,
		pipeline.FaultScenarioPartition, pipeline.FaultScenarioFailingDependency,
	} {
		everySimulated.Scenarios = append(everySimulated.Scenarios,
			pipeline.FaultScenarioResult{
				Scenario: name, Reported: true, StateIntact: true, Simulated: true,
				PostCondition: "a fake seam reported the fault it was built to report",
			})
	}

	outcome := checkFaultInjection(everySimulated, true)
	if !outcome.Held {
		t.Fatalf("this pin records that an all-simulated report still holds; "+
			"it no longer does, which is a deliberate change to record: %s",
			outcome.Detail)
	}
	simulated, recorded := outcome.Evidence["simulated_scenarios"].([]string)
	if !recorded {
		t.Fatalf("the only signal distinguishing simulated from production "+
			"evidence is missing from the evidence: %#v", outcome.Evidence)
	}
	if len(simulated) != 4 {
		t.Fatalf("simulated_scenarios names %d of 4 simulated scenarios: %v",
			len(simulated), simulated)
	}
	if !strings.Contains(outcome.Detail, "simulated seam") {
		t.Errorf("the detail does not say the evidence is simulated: %s", outcome.Detail)
	}

	// The real assembled partition scenario, for the same reason: it reports
	// a fault it armed itself, and asserts an intact state it never checked.
	partition := faultScenarioPartition()
	if !partition.Simulated {
		t.Fatal("the partition scenario stopped declaring itself simulated")
	}
	if !partition.Sound() {
		t.Fatal("this pin assumes the tautological scenario counts as sound; " +
			"it no longer does, which is the taxonomy fix landing")
	}
}

// TestPIPE163i_ProgramFuzzAndCrashRecoveryBothLabelTheirBoundedDepth is the
// shared rule these two stages now keep: a stage that samples a bounded
// number of points states that bound in its own evidence, as a number a
// reader can compare across runs, rather than letting the verdict's pass
// stand in for coverage.
//
// Stage 58 has recorded kill_points_examined since PIPE-036 (as
// kill_points_sampled until the PIPE-164e closeout renamed it onto the one
// <subject>_examined spelling). Stage 54 recorded a SUM across commands and
// the last command's stopping reason, which is not the same kind of number at
// all; depth_per_command is, and is now the only one it keeps.
func TestPIPE163i_ProgramFuzzAndCrashRecoveryBothLabelTheirBoundedDepth(t *testing.T) {
	fuzz := programFuzzVerdict(
		[]programFuzzDepth{{Command: "./cmd/generated", Attempted: 24, ExhaustedBy: "iteration-budget"}},
		nil, 24, map[string]any{})
	if _, recorded := fuzz.Evidence["depth_per_command"]; !recorded {
		t.Errorf("stage 54 records no per-command depth: %#v", fuzz.Evidence)
	}
	if !strings.Contains(fuzz.Detail, "budget") {
		t.Errorf("stage 54's held verdict does not name its budget: %s", fuzz.Detail)
	}

	worktree := writeWorktree(t, map[string]string{
		"cmd/generated/main.go": crashRecoveryFixtureSource,
	})
	crash := checkCrashRecovery(t.Context(), worktree)
	if !crash.Held {
		t.Fatalf("the protocol fixture did not hold: %s", crash.Detail)
	}
	sampled, recorded := crash.Evidence["kill_points_examined"].(int)
	if !recorded || sampled != len(crashRecoveryKillPoints) {
		t.Errorf("stage 58 records kill_points_examined = %v, want %d",
			crash.Evidence["kill_points_examined"], len(crashRecoveryKillPoints))
	}
}

// TestPIPE163i_DependencyAuditAppliesItsScopeToTwoChecksOfFive pins the
// stage-55 scope separation the audit asked about, including where it stops.
//
// A ladder workspace's go.mod carries the scaffold's own inherited indirect
// modules that no produced line touches. Two of the five checks know that:
// unused-dependencies judges direct requirements only, and budget-membership
// classifies an unimported indirect requirement as scaffold-inherited rather
// than as an unbudgeted dependency choice (rung 1 pass 6 failed every ladder
// workspace before it did). Pinning, licence compatibility, and known
// vulnerabilities are still asked of the whole require list, and so is the
// Examined count the stage detail quotes -- so a module the work never chose
// can leave licence-compatibility unmeasured, and the headline number
// describes a set wider than the work.
func TestPIPE163i_DependencyAuditAppliesItsScopeToTwoChecksOfFive(t *testing.T) {
	worktree := scaffoldInheritedModuleWorktree(t)

	report, err := AuditDependencies(worktree, pipeline.DependencyBudget{}, true)
	if err != nil {
		t.Fatalf("the audit could not run: %v", err)
	}

	// Scoped: the produced source imports nothing, so an indirect module it
	// never touches is not the work's own dependency choice.
	if report.BudgetMembership.Status == DependencyMeasured &&
		!report.BudgetMembership.Passed {
		t.Errorf("budget-membership judged a scaffold-inherited indirect "+
			"module as an unbudgeted dependency choice: %v",
			report.BudgetMembership.Findings)
	}
	if report.UnusedDependencies.Status == DependencyMeasured &&
		!report.UnusedDependencies.Passed {
		t.Errorf("unused-dependencies judged an indirect requirement: %v",
			report.UnusedDependencies.Findings)
	}

	// Unscoped: the same module is examined, and its absent licence renders
	// the licence check unmeasured for a dependency the work never chose.
	found := false
	for _, module := range report.Examined {
		if module == "example.com/scaffoldonly" {
			found = true
		}
	}
	if !found {
		t.Fatalf("this pin assumes Examined is the unscoped require list; it "+
			"holds %v", report.Examined)
	}
	if report.LicenceCompatibility.Status != DependencyUnmeasured {
		t.Errorf("licence compatibility reported %q for a module the produced "+
			"source never imports; this pin assumes the unscoped licence read",
			report.LicenceCompatibility.Status)
	}
	t.Log("stage 55 applies the introduced/touched scope to " +
		"unused-dependencies and budget-membership, and asks pinning, " +
		"licence compatibility, known vulnerabilities and the Examined " +
		"count of the whole go.mod")
}

// scaffoldInheritedModuleWorktree is a module whose go.mod requires one
// indirect third-party module the produced source never imports -- the
// ordinary shape of a ladder workspace -- pinned in go.sum so the pinning
// check passes and the unmeasured dimensions are the only thing left to
// look at.
func scaffoldInheritedModuleWorktree(t *testing.T) string {
	t.Helper()
	return writeWorktree(t, map[string]string{
		"go.mod": "module codeflux.test/workspace\n\ngo 1.26.0\n\n" +
			"require example.com/scaffoldonly v1.2.3 // indirect\n",
		"go.sum": "example.com/scaffoldonly v1.2.3 h1:0000000000000000000000000000000000000000000=\n" +
			"example.com/scaffoldonly v1.2.3/go.mod h1:0000000000000000000000000000000000000000000=\n",
		"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n",
	})
}

// TestPIPE164e_EveryRobustnessVerdictSurvivesTheEnvelopeRoundTrip is wave
// 164e's own conformance check.
//
// The central harness (pipe163l) enforces this for every performer it DRIVES,
// and all eight of this wave's performers are recorded exempt there: they kill
// real process trees, build modules twice, or need a race detector this host
// does not have. Exempt from being driven is not exempt from the invariant, so
// the pure verdict functions -- the parts that actually build evidence -- are
// checked here against the same three rules the harness applies:
//
//  1. Flatten(Parse(evidence)) reproduces evidence, so the migration changed
//     no byte a durable reader sees;
//  2. no Extra key breaks the vocabulary gate;
//  3. a skip the envelope reads as a skip is one the envelope calls valid.
func TestPIPE164e_EveryRobustnessVerdictSurvivesTheEnvelopeRoundTrip(t *testing.T) {
	cleanRace := ResourceDimensionReport{
		Status: ResourceMeasured, Detail: raceDetectorCleanDetail,
	}
	heldClaim := []ClaimOutcome{{
		Kind: "atomicity", Shared: "counter", Requirement: "at most once",
		Evidence: ResourceDimensionReport{
			Status: ResourceMeasured, Detail: "held across 8 interleavings"},
		Held: true, Iterations: 8,
	}}
	unprobedClaim := []ClaimOutcome{{
		Kind: "ordering", Shared: "file", Requirement: "write before read",
		Evidence: ResourceDimensionReport{
			Status: ResourceUnmeasured, Detail: "no interleaving probe is registered"},
	}}

	soundFaults := pipeline.FaultInjectionReport{}
	for _, name := range []pipeline.FaultScenarioName{
		pipeline.FaultScenarioFullDisk, pipeline.FaultScenarioTimeout,
		pipeline.FaultScenarioFailingDependency,
	} {
		soundFaults.Scenarios = append(soundFaults.Scenarios,
			pipeline.FaultScenarioResult{
				Scenario: name, Reported: true, StateIntact: true,
				PostCondition: "state intact against a production boundary",
			})
	}
	soundFaults.Scenarios = append(soundFaults.Scenarios, faultScenarioPartition())

	forcedPath := FailurePathInjectionReport{Outcomes: []FailurePathOutcome{
		{
			Obligation: FailurePathObligation{
				AtomName: "ParseAmount", CaseID: "malformed",
				Representation: "non-nil Go error"},
			Forceable: true, Forced: true, ObligationHeld: true,
		},
		{
			Obligation: FailurePathObligation{
				AtomName: "WriteLedger", CaseID: "disk-full"},
			ForceableDetail: "no produced test calls WriteLedger",
		},
	}}

	worktree := writeWorktree(t, map[string]string{
		"lib.go": "package lib\n\nfunc Add(a, b int) int { return a + b }\n",
	})
	releasing := writeWorktree(t, map[string]string{
		"lib.go": "package lib\n\nimport \"os\"\n\n" +
			"func readAll(name string) error {\n" +
			"\tf, err := os.Open(name)\n\tif err != nil {\n\t\treturn err\n\t}\n" +
			"\tdefer f.Close()\n\treturn nil\n}\n",
	})

	cases := []struct {
		name    string
		outcome stageOutcome
	}{
		{"51 held", concurrencyVerificationVerdict(heldClaim, cleanRace)},
		{"51 unmeasured skip", concurrencyVerificationVerdict(unprobedClaim, cleanRace)},
		// Lane A's half of this file (wave 164d): the underived-model skip
		// deliberately carries NO Skip field, so the anti-laundering rule is
		// checked here too -- an envelope with a Population and no authority
		// must still round-trip and still pass the vocabulary gate.
		{"51 derived empty skip", (&AgentExecution{}).checkConcurrencyVerification(
			t.Context(), t.TempDir(), pipeline.ConcurrencyModel{}, nil, 0, 0, true, nil)},
		{"51 underived skip", (&AgentExecution{}).checkConcurrencyVerification(
			t.Context(), t.TempDir(), pipeline.ConcurrencyModel{}, nil, 0, 0, false, nil)},
		{"51 data race", concurrencyVerificationVerdict(heldClaim,
			ResourceDimensionReport{Status: ResourceMeasured,
				Detail: raceDetectorRaceDetail + "WARNING: DATA RACE"})},
		{"52 empty-population skip", checkResourceLifetimeWithRunner(
			t.Context(), worktree, noopVerificationRunner, noGrowthStub)},
		{"52 held", checkResourceLifetimeWithRunner(
			t.Context(), releasing, noopVerificationRunner, noGrowthStub)},
		{"53 held", EvaluateFailurePathInjection(FailurePathInjectionReport{
			Outcomes: forcedPath.Outcomes[:1]})},
		{"53 unforceable", EvaluateFailurePathInjection(forcedPath)},
		{"53 empty-population skip", EvaluateFailurePathInjection(
			FailurePathInjectionReport{})},
		{"54 held", programFuzzVerdict(
			[]programFuzzDepth{{Command: "./cmd/a", Attempted: 24,
				ExhaustedBy: "iteration-budget"}}, nil, 24,
			map[string]any{"commands_probed": 1})},
		{"54 unfuzzed skip", programFuzzVerdict(
			[]programFuzzDepth{{Command: "./cmd/a", Attempted: 0,
				ExhaustedBy: "context-cancelled"}}, nil, 24,
			map[string]any{"commands_probed": 1})},
		{"56 library-only skip", checkReproducibleBuild(t.Context(), worktree)},
		{"57 held", checkFaultInjection(soundFaults, true)},
		{"57 unassembled skip", checkFaultInjection(
			pipeline.FaultInjectionReport{}, false)},
		{"58 empty-population skip", checkCrashRecovery(t.Context(), worktree)},
	}

	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			if len(test.outcome.Evidence) == 0 {
				t.Skip("this outcome carries no evidence to round-trip")
			}
			envelope, _ := pipeline.ParseStageEvidence(test.outcome.Evidence)
			before := marshalEvidence(t, test.outcome.Evidence)
			after := marshalEvidence(t, envelope.Flatten())
			if before != after {
				t.Errorf("evidence does not survive the envelope round trip, "+
					"so this migration changed what the stage writes.\n"+
					" before: %s\n  after: %s", before, after)
			}
			for _, violation := range pipeline.CheckVocabulary(test.outcome.Evidence) {
				t.Errorf("writes %q, which breaks the rule %q: %s",
					violation.Key, violation.Rule, violation.Detail)
			}
			if test.outcome.Skipped && envelope.Skip != nil {
				if problems := envelope.Valid(); len(problems) > 0 {
					t.Errorf("the envelope calls this accepted skip "+
						"malformed: %v", problems)
				}
			}
		})
	}
}

// TestPIPE164e_TheUnmeasuredAxisCarriesWhatTheProseUsedTo is the wave's own
// point, checked rather than asserted in a doc comment.
//
// Each of these three stages carried a disclaimer in its detail prose that a
// reader had to find and believe: stage 51's "(race detector: unmeasured)",
// stage 55's "unmeasured: known-vulnerabilities", stage 57's "reached only a
// simulated seam". A run could satisfy all three while measuring none of the
// things they disclaim, and nothing joined the three disclosures. They are one
// key now.
func TestPIPE164e_TheUnmeasuredAxisCarriesWhatTheProseUsedTo(t *testing.T) {
	// 51: the detector is unmeasured on this host, and says so as data.
	unmeasuredDetector := concurrencyVerificationVerdict(
		[]ClaimOutcome{{
			Kind: "atomicity", Shared: "counter",
			Evidence: ResourceDimensionReport{
				Status: ResourceMeasured, Detail: "held"},
			Held: true,
		}},
		ResourceDimensionReport{Status: ResourceUnmeasured,
			Detail: "go test -race is unavailable on windows/arm64 (this host)"})
	if !unmeasuredDetector.Held {
		t.Fatalf("an unmeasured detector must still hold on the claims: %s",
			unmeasuredDetector.Detail)
	}
	assertUnmeasuredNames(t, "51", unmeasuredDetector, "race detector")

	// 55: the dimension nothing looked at, from the report rather than prose.
	claims := DependencyAuditReport{
		Examined:             []string{"example.com/only"},
		Pinning:              DependencyCheckResult{Status: DependencyMeasured, Passed: true},
		KnownVulnerabilities: DependencyCheckResult{Status: DependencyUnmeasured, Reason: "no scanner is pinned"},
	}.Claims()
	joined := strings.Join(claims.Unmeasured, " | ")
	if !strings.Contains(joined, "known-vulnerabilities") {
		t.Errorf("stage 55's unmeasured dimension is not on the axis: %q", joined)
	}
	if !strings.Contains(joined, "introduced/touched scope") {
		t.Errorf("stage 55's scope split is not on the axis: %q", joined)
	}
	if len(claims.Measured) != 1 || claims.Measured[0] != "pinning" {
		t.Errorf("stage 55 measured = %v, want just pinning", claims.Measured)
	}

	// 57: simulated evidence, counted rather than described.
	report := pipeline.FaultInjectionReport{Scenarios: []pipeline.FaultScenarioResult{
		{Scenario: pipeline.FaultScenarioFullDisk, Reported: true,
			StateIntact: true, PostCondition: "no half-written row"},
		faultScenarioPartition(),
	}}
	assertUnmeasuredNames(t, "57", checkFaultInjection(report, true), "partition")
}

// assertUnmeasuredNames checks that a stage's claims_unmeasured names a fact,
// which is the whole difference between this and a sentence in a detail line.
func assertUnmeasuredNames(t *testing.T, stage string, outcome stageOutcome, want string) {
	t.Helper()
	unmeasured, recorded := outcome.Evidence[pipeline.KeyClaimsUnmeasured].([]string)
	if !recorded {
		t.Fatalf("stage %s records no claims_unmeasured at all: %#v",
			stage, outcome.Evidence)
	}
	if !strings.Contains(strings.Join(unmeasured, " | "), want) {
		t.Errorf("stage %s's claims_unmeasured does not name %q: %v",
			stage, want, unmeasured)
	}
}
