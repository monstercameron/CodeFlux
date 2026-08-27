package coordinator

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163l, work item 2: the flow conformance harness.
//
// Seven rounds of vertical audits produced seven fixes of one class — a stage
// recording a skip with no authority, no population and no mechanism, which
// the evidence bundle then fails a hard gate closed on. Each round found it in
// the stages it happened to be auditing. Nothing checked the stages no round
// reached, and nothing at all checked a stage added after the round that would
// have caught it.
//
// This drives one canonical fixture worktree through every worktree-taking
// performer in the package at once and asserts the system-wide invariants
// mechanically:
//
//	(a) every skipped outcome carries the typed triple
//	    (skip_authority / population / established_by);
//	(b) every held or broke outcome records the evidence keys its own
//	    "Interface (PIPE-163l)" doc block declares, read out of the source at
//	    test time rather than copied here — so a renamed key fails against the
//	    doc that still names the old one;
//	(c) the containments the round interface tests pin hold together, on one
//	    worktree, end to end.
//
// Deliberately structured so a NEW performer or a CHANGED evidence key fails
// one named subtest rather than a wall. Every assertion runs inside
// t.Run(performer), the registry is compared against a structural sweep of the
// package's own source, and a performer nobody has documented is FLAGGED by
// name rather than guessed at.

// conformanceWorld is everything a performer might need beyond the worktree,
// built once per fixture so every performer sees the same state.
type conformanceWorld struct {
	worktree    string
	attribution changeAttribution
	scope       obligationScope
	cache       *producedFunctionCache
	runner      verificationStageRunner
}

// conformancePerformer is one worktree-taking performer under the harness.
type conformancePerformer struct {
	// name is the Go identifier, which is also the key the structural sweep
	// below compares against, so a rename shows up as one missing performer
	// rather than as a silently untested one.
	name string
	// file is where its "Interface (PIPE-163l)" doc block lives, or empty
	// when it has none — which the harness reports rather than guesses at.
	file string
	run  func(t *testing.T, world conformanceWorld) stageOutcome
}

// conformanceFixture is the one worktree every performer in the harness is
// driven through.
//
// Built so that every pure performer has a NON-EMPTY population, because a
// harness whose fixture skips everything asserts nothing: it holds three atoms
// (a parser with an error path and a branch, a collection loop, a branching
// classifier), one molecule composing them, a command boundary, a test file
// with a table-driven test per atom, and a fuzz target. Its go.mod is real, so
// a performer that shells out to the toolchain builds and runs.
func conformanceFixture(t *testing.T) string {
	t.Helper()
	return testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/conformance\n\ngo 1.26.0\n",
		"main.go": "package main\n\n" +
			"import (\n\t\"errors\"\n\t\"fmt\"\n\t\"os\"\n\t\"strconv\"\n)\n\n" +
			"// ErrNotAnAmount is returned for an operand that is not a number.\n" +
			"var ErrNotAnAmount = errors.New(\"not an amount\")\n\n" +
			"// ParseAmount converts one operand into an amount, refusing an " +
			"operand that is not a number.\n" +
			"func ParseAmount(operand string) (int, error) {\n" +
			"\tif operand == \"\" {\n\t\treturn 0, ErrNotAnAmount\n\t}\n" +
			"\tvalue, err := strconv.Atoi(operand)\n" +
			"\tif err != nil {\n\t\treturn 0, ErrNotAnAmount\n\t}\n" +
			"\treturn value, nil\n}\n\n" +
			"// SumAmounts adds every amount in the collection it is given.\n" +
			"func SumAmounts(amounts []int) int {\n\ttotal := 0\n" +
			"\tfor _, amount := range amounts {\n\t\ttotal += amount\n\t}\n" +
			"\treturn total\n}\n\n" +
			"// DescribeTotal names the sign of a total.\n" +
			"func DescribeTotal(total int) string {\n" +
			"\tif total < 0 {\n\t\treturn \"negative\"\n\t}\n" +
			"\tif total == 0 {\n\t\treturn \"zero\"\n\t}\n" +
			"\treturn \"positive\"\n}\n\n" +
			"// Report parses every operand, adds them, and describes the total.\n" +
			"func Report(operands []string) (string, error) {\n" +
			"\tamounts := make([]int, 0, len(operands))\n" +
			"\tfor _, operand := range operands {\n" +
			"\t\tamount, err := ParseAmount(operand)\n" +
			"\t\tif err != nil {\n\t\t\treturn \"\", err\n\t\t}\n" +
			"\t\tamounts = append(amounts, amount)\n\t}\n" +
			"\ttotal := SumAmounts(amounts)\n" +
			"\treturn fmt.Sprintf(\"%d is %s\", total, DescribeTotal(total)), nil\n}\n\n" +
			"// main reports the total of the operands it was given.\n" +
			"func main() {\n" +
			"\tline, err := Report(os.Args[1:])\n" +
			"\tif err != nil {\n" +
			"\t\tfmt.Fprintln(os.Stderr, err)\n\t\tos.Exit(1)\n\t}\n" +
			"\tfmt.Println(line)\n}\n",
		"main_test.go": "package main\n\n" +
			"import (\n\t\"errors\"\n\t\"math\"\n\t\"strings\"\n\t\"testing\"\n)\n\n" +
			"func TestParseAmount(t *testing.T) {\n" +
			"\tfor _, test := range []struct {\n" +
			"\t\toperand string\n\t\twant    int\n\t\trefused bool\n\t}{\n" +
			"\t\t{\"42\", 42, false},\n" +
			"\t\t{\"0\", 0, false},\n" +
			"\t\t{\"-1\", -1, false},\n" +
			"\t\t{\"\", 0, true},\n" +
			"\t\t{\"hello world\", 0, true},\n" +
			"\t\t{\" \", 0, true},\n" +
			"\t\t{\"  padded  \", 0, true},\n" +
			"\t\t{\"a\", 0, true},\n" +
			"\t\t{strings.Repeat(\"9\", 400), 0, true},\n" +
			"\t} {\n" +
			"\t\tgot, err := ParseAmount(test.operand)\n" +
			"\t\tif test.refused {\n" +
			"\t\t\tif !errors.Is(err, ErrNotAnAmount) {\n" +
			"\t\t\t\tt.Errorf(\"%q was accepted\", test.operand)\n\t\t\t}\n" +
			"\t\t\tcontinue\n\t\t}\n" +
			"\t\tif err != nil || got != test.want {\n" +
			"\t\t\tt.Errorf(\"%q gave (%d, %v)\", test.operand, got, err)\n\t\t}\n\t}\n}\n\n" +
			"func TestSumAmounts(t *testing.T) {\n" +
			"\tfor _, test := range []struct {\n" +
			"\t\tamounts []int\n\t\twant    int\n\t}{\n" +
			"\t\t{nil, 0},\n" +
			"\t\t{[]int{}, 0},\n" +
			"\t\t{[]int{1}, 1},\n" +
			"\t\t{[]int{0}, 0},\n" +
			"\t\t{[]int{1, 2, 3}, 6},\n" +
			"\t\t{[]int{1, 1, 1}, 3},\n" +
			"\t\t{[]int{3, 1}, 4},\n" +
			"\t\t{[]int{math.MinInt, math.MaxInt}, -1},\n" +
			"\t} {\n" +
			"\t\tif got := SumAmounts(test.amounts); got != test.want {\n" +
			"\t\t\tt.Errorf(\"%v gave %d, want %d\", test.amounts, got, test.want)\n\t\t}\n\t}\n}\n\n" +
			"func TestDescribeTotal(t *testing.T) {\n" +
			"\tfor _, test := range []struct {\n" +
			"\t\ttotal int\n\t\twant  string\n\t}{\n" +
			"\t\t{-1, \"negative\"},\n" +
			"\t\t{0, \"zero\"},\n" +
			"\t\t{1, \"positive\"},\n" +
			"\t\t{42, \"positive\"},\n" +
			"\t\t{math.MinInt, \"negative\"},\n" +
			"\t\t{math.MaxInt, \"positive\"},\n" +
			"\t} {\n" +
			"\t\tif got := DescribeTotal(test.total); got != test.want {\n" +
			"\t\t\tt.Errorf(\"%d gave %q, want %q\", test.total, got, test.want)\n\t\t}\n\t}\n}\n\n" +
			"func TestReport(t *testing.T) {\n" +
			"\tfor _, test := range []struct {\n" +
			"\t\toperands []string\n\t\twant     string\n\t\trefused  bool\n\t}{\n" +
			"\t\t{nil, \"0 is zero\", false},\n" +
			"\t\t{[]string{}, \"0 is zero\", false},\n" +
			"\t\t{[]string{\"1\"}, \"1 is positive\", false},\n" +
			"\t\t{[]string{\"1\", \"2\", \"3\"}, \"6 is positive\", false},\n" +
			"\t\t{[]string{\"-4\", \"1\"}, \"-3 is negative\", false},\n" +
			"\t\t{[]string{\"a\"}, \"\", true},\n" +
			"\t} {\n" +
			"\t\tgot, err := Report(test.operands)\n" +
			"\t\tif test.refused {\n" +
			"\t\t\tif err == nil {\n" +
			"\t\t\t\tt.Errorf(\"%v was accepted\", test.operands)\n\t\t\t}\n" +
			"\t\t\tcontinue\n\t\t}\n" +
			"\t\tif err != nil || got != test.want {\n" +
			"\t\t\tt.Errorf(\"%v gave (%q, %v)\", test.operands, got, err)\n\t\t}\n\t}\n}\n\n" +
			"func FuzzParseAmount(f *testing.F) {\n" +
			"\tf.Add(\"42\")\n\tf.Add(\"\")\n\tf.Add(\"not a number\")\n" +
			"\tf.Fuzz(func(t *testing.T, operand string) {\n" +
			"\t\tif _, err := ParseAmount(operand); err != nil && !errors.Is(err, ErrNotAnAmount) {\n" +
			"\t\t\tt.Fatalf(\"unexpected error %v\", err)\n\t\t}\n\t})\n}\n",
	})
}

// conformanceWorldFor builds the shared world once for one fixture worktree.
func conformanceWorldFor(t *testing.T, worktree string) conformanceWorld {
	t.Helper()
	return conformanceWorld{
		worktree: worktree,
		// Unestablished attribution, which every consumer is required to read
		// as "examine everything" rather than "examine nothing" (PIPE-111's
		// design caution). That is the setting under which a performer has
		// the widest population, which is what a conformance fixture wants.
		attribution: changeAttribution{},
		// No durable store: every obligation stage still computes and reports
		// its population before deciding it cannot record anything, which is
		// exactly the seam under test and costs no database. This is the same
		// choice pipe163b_interface_test.go makes.
		scope:  obligationScope{},
		cache:  newProducedFunctionCache(worktree),
		runner: conformanceStageRunner,
	}
}

// conformanceStageRunner is a deterministic stand-in for the toolchain, so a
// performer that takes an injectable runner is still driven through its own
// evidence-shaping code without the harness paying for a build.
//
// It reports success with empty output, which is the shape a performer must
// treat as "the command ran and said nothing", never as a finding.
func conformanceStageRunner(
	_ context.Context, _, _ string, _ []string, _ time.Duration,
) (string, bool, bool, error) {
	return "", true, false, nil
}

// conformancePerformers is the registry: every worktree-taking performer this
// harness drives, and where its Interface block lives.
//
// Kept beside conformanceExemptPerformers, which names every performer the
// structural sweep finds and this list deliberately omits, each with the
// reason. Between them the two lists must account for every performer in the
// package — that is what makes a new stage fail one named assertion.
func conformancePerformers() []conformancePerformer {
	return []conformancePerformer{
		{"checkAtoms", "agent_stage_structure.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkAtoms(w.worktree, w.cache)
			}},
		{"checkAtomTests", "agent_stage_structure.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkAtomTests(w.worktree, w.cache)
			}},
		{"checkMolecules", "agent_stage_structure.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkMolecules(w.worktree, w.cache)
			}},
		{"checkAtomDocumentation", "agent_stage_completeness.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkAtomDocumentation(w.worktree, w.cache)
			}},
		{"checkControlFlow", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkControlFlow(w.worktree)
			}},
		{"checkComplexity", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkComplexity(w.worktree, w.attribution)
			}},
		{"checkCaseCoverage", "agent_stage_cases.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkCaseCoverage(w.worktree)
			}},
		{"checkPropertyTests", "agent_stage_obligations.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkPropertyTests(w.worktree)
			}},
		{"checkControlTests", "agent_stage_obligations.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkControlTests(w.worktree)
			}},
		{"checkMoleculeTests", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkMoleculeTests(w.worktree)
			}},
		{"checkSimplification", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkSimplification(w.worktree, w.attribution)
			}},
		{"checkAntiPatterns", "agent_stage_antipatterns.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkAntiPatterns(w.worktree, w.attribution)
			}},
		{"checkPerformanceOptimization", "agent_performance.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkPerformanceOptimization(w.worktree, w.attribution)
			}},
		{"checkGlobalInvariants", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkGlobalInvariants(w.worktree, nil)
			}},
		{"describeContracts", "agent_stage_delivery.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return describeContracts(w.worktree)
			}},
		{"checkMoleculePropertyTests", "pipe027_molecule_property_tests.go",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkMoleculePropertyTests(w.worktree)
			}},
		{"difficultyRatingStageOutcome", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return difficultyRatingStageOutcome(w.worktree)
			}},
		{"compatibilityStageOutcome", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				// Empty base revision means HEAD, which is this harness's
				// hermetic case (PIPE-163j).
				return compatibilityStageOutcome(w.worktree, "")
			}},
		{"composeCompositionObligations", "agent_proof_obligations.go",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				return composeCompositionObligations(t.Context(), w.worktree, w.scope)
			}},
		{"composeControlObligations", "agent_proof_obligations.go",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				return composeControlObligations(t.Context(), w.worktree, w.scope)
			}},
		{"dischargeControlFlow", "agent_proof_obligations.go",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				return dischargeControlFlow(t.Context(), w.worktree, w.scope)
			}},
		{"dischargeMoleculeVerificationFromRun", "pipe060_shared_instrumented_run.go",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				return dischargeMoleculeVerificationFromRun(
					t.Context(), w.worktree, w.scope, instrumentedSuiteRun{})
			}},
		{"checkAtomVerificationFromRun", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkAtomVerificationFromRun(w.worktree, instrumentedSuiteRun{})
			}},
		{"checkMoleculeVerificationFromRun", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkMoleculeVerificationFromRun(w.worktree, instrumentedSuiteRun{})
			}},
		{"checkFunctionCoverageFromRun", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return checkFunctionCoverageFromRun(
					w.worktree, w.attribution, instrumentedSuiteRun{})
			}},
		{"evaluateCoverageProfileContent", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return evaluateCoverageProfileContent(w.worktree, w.attribution, "")
			}},
		{"checkRegressionWithRunner", "",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				// An uncaptured base-revision result: the one branch of this
				// stage that reaches a verdict without running a suite, and
				// therefore the only one a hermetic harness can drive.
				return checkRegressionWithRunner(t.Context(), w.worktree, "",
					pipeline.PreChangeSuiteResult{}, w.runner)
			}},
		{"checkNonFunctionalWithRunner", "agent_stage_checks.go",
			func(t *testing.T, w conformanceWorld) stageOutcome {
				// No baseline store attached, which is the third of this
				// stage's six skip paths and the only one a hermetic harness
				// reaches without measuring a real suite.
				return checkNonFunctionalWithRunner(t.Context(), w.worktree,
					nonFunctionalScope{}, w.runner)
			}},
		{"validateSkipAuditApplicability", "",
			func(_ *testing.T, w conformanceWorld) stageOutcome {
				return validateSkipAuditApplicability(w.worktree,
					skippedEmptyPopulation("nothing to do", "a population",
						"a mechanism"))
			}},
	}
}

// conformanceExemptPerformers names every worktree-taking performer the
// structural sweep finds that the registry deliberately does not drive, with
// the reason.
//
// An exemption is a recorded decision, not a hole: each of these needs
// something a hermetic unit test must not have — a provider, a live database,
// a real toolchain invocation whose cost is measured in minutes, or a
// platform-specific process tree. Adding a performer to this list is a
// deliberate act; adding one to neither list fails
// TestPIPE163l_ConformanceEveryPerformerIsDrivenOrExempt by name.
func conformanceExemptPerformers() map[string]string {
	return map[string]string{
		"checkAcceptance":                  "needs an AgentExecution with a mediated tool boundary and a built binary",
		"checkAcceptanceOracle":            "needs an AgentExecution with a mediated tool boundary and a built binary",
		"checkObservability":               "builds and drives the produced command through the mediated boundary",
		"auditDependencyStage":             "needs an AgentExecution and a resolved dependency budget",
		"recallKnownAtoms":                 "needs a live atom registry in SQLite",
		"recallKnownAtomsWithCandidates":   "needs a live atom registry in SQLite",
		"checkMutations":                   "spawns a go test process per mutant; the storage-suite budget owns it",
		"checkMutationsParallel":           "spawns a go test process per mutant; the storage-suite budget owns it",
		"checkMutationsShared":             "spawns a go test process per mutant; the storage-suite budget owns it",
		"evaluateMutationSampleSerially":   "spawns a go test process per mutant; the storage-suite budget owns it",
		"checkMoleculeMutation":            "spawns a go test process per mutant; the storage-suite budget owns it",
		"aggregateMutationOutcome":         "takes a prepared tally rather than a worktree population; pinned in pipe163a_mutation_test.go",
		"checkProgramFuzz":                 "runs the produced binary under a fuzzing budget measured in seconds",
		"checkProgramFuzzWithBudget":       "runs the produced binary under a fuzzing budget measured in seconds",
		"checkCrashRecovery":               "kills a real process tree; platform-specific and slow",
		"checkConcurrencyVerification":     "needs the race detector, unavailable on this platform",
		"checkReproducibleBuild":           "builds the module twice",
		"checkReproducibleBuildWithRunner": "builds the module twice",
		"checkResourceLifetime":            "measures growth across repeated real executions",
		"checkResourceLifetimeWithRunner":  "measures growth across repeated real executions",
		"checkPlatformMatrix":              "cross-compiles the module once per declared target",
		"checkRepetition":                  "runs the produced suite repeatedly to detect order dependence",
		"checkRepetitionWithRunner":        "runs the produced suite repeatedly to detect order dependence",
		"checkFuzzing":                     "runs go test -fuzz against the produced tree",
		"checkFuzzingWithRunner":           "runs go test -fuzz against the produced tree",
		"checkComplexityWithRunner":        "the injectable form of checkComplexity, which the registry drives directly",
		"checkAtomVerification":            "spawns one go test process per unit; checkAtomVerificationFromRun is the shared-run form the registry drives",
		"checkMoleculeVerification":        "spawns one go test process per unit; checkMoleculeVerificationFromRun is the shared-run form the registry drives",
		"checkFunctionCoverage":            "runs an instrumented suite; checkFunctionCoverageFromRun is the shared-run form the registry drives",
		"checkChangedLineCoverage":         "runs an instrumented suite; lane C owns this region",
		"describeContractsWithPlan":        "the plan-bearing form of describeContracts, which the registry drives directly",
		"checkRegression":                  "the direct-runner form of checkRegressionWithRunner, which the registry drives",
		"wholeModuleFunctionCoverage":      "shells out to go tool cover against a profile file the harness has no run to produce",
	}
}

// TestPIPE163l_ConformanceEveryPerformerIsDrivenOrExempt is what keeps this
// harness honest as the flow grows.
//
// It sweeps the package's own source for every declaration that takes a
// worktree and returns a stageOutcome, and requires each one to appear in
// exactly one of the two lists above. A stage added tomorrow therefore fails
// here, by name, with nothing else red — which is the whole point: the seven
// rounds each found the skip-shape defect only in the stages they happened to
// be auditing, and a stage added after a round was never checked by anything.
func TestPIPE163l_ConformanceEveryPerformerIsDrivenOrExempt(t *testing.T) {
	found := worktreeTakingPerformers(t)
	if len(found) < 20 {
		t.Fatalf("the structural sweep found only %d performer(s); it has "+
			"stopped seeing the package and every assertion below is vacuous",
			len(found))
	}

	driven := map[string]bool{}
	for _, performer := range conformancePerformers() {
		if driven[performer.name] {
			t.Errorf("%s is registered twice", performer.name)
		}
		driven[performer.name] = true
	}
	exempt := conformanceExemptPerformers()

	for _, name := range found {
		switch {
		case driven[name] && exempt[name] != "":
			t.Errorf("%s is both driven and exempt; one of the two lists is "+
				"stale", name)
		case driven[name] || exempt[name] != "":
		default:
			t.Errorf("%s takes a worktree and returns a stageOutcome and is "+
				"neither driven by this harness nor recorded as exempt. Add "+
				"it to conformancePerformers, or to "+
				"conformanceExemptPerformers with the reason it cannot be "+
				"driven hermetically", name)
		}
	}

	// The reverse direction: a list entry naming a performer that no longer
	// exists is a stale claim of coverage.
	present := map[string]bool{}
	for _, name := range found {
		present[name] = true
	}
	for name := range driven {
		if !present[name] {
			t.Errorf("%s is registered as driven but no longer exists in the "+
				"package", name)
		}
	}
	for name := range exempt {
		if !present[name] {
			t.Errorf("%s is recorded as exempt but no longer exists in the "+
				"package", name)
		}
	}
}

// TestPIPE163l_ConformanceEverySkipCarriesTheTypedTriple is invariant (a), the
// class that produced seven fixes in seven rounds, enforced everywhere at
// once.
//
// A skip is the one outcome that says "this gate was not performed and that is
// fine". The evidence bundle accepts it only when it names the population that
// was empty and the mechanism that established the emptiness
// (mechanicallyEmptyPopulationSkip), because a bare "nothing to do" is
// indistinguishable from a stage that silently failed to run — and a hard gate
// with a bare runtime skip fails the run closed. Prose that merely sounds
// authoritative is exactly what the bundle refuses.
func TestPIPE163l_ConformanceEverySkipCarriesTheTypedTriple(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)

	known := conformanceKnownSkipShapeGaps()

	for _, performer := range conformancePerformers() {
		t.Run(performer.name, func(t *testing.T) {
			outcome := performer.run(t, world)
			if !outcome.Skipped {
				return
			}
			var absent []string
			for _, key := range []string{
				"skip_authority", "population", "established_by",
			} {
				value, present := outcome.Evidence[key].(string)
				if !present || strings.TrimSpace(value) == "" {
					absent = append(absent, key)
				}
			}
			remedy, recorded := known[performer.name]
			switch {
			case recorded && len(absent) == 0:
				t.Errorf("this performer now carries the whole typed triple, "+
					"so the known-gap record for it is stale. Delete its "+
					"entry from conformanceKnownSkipShapeGaps. The record "+
					"said: %s", remedy)
			case recorded:
				t.Logf("KNOWN GAP, REPORTED-ONLY (absent: %v): %s", absent, remedy)
			case len(absent) > 0:
				t.Errorf("skipped with no %v, which the evidence bundle fails "+
					"a hard gate closed on. Detail: %q. Evidence: %+v",
					absent, outcome.Detail, outcome.Evidence)
			}
			// And the authority, where there is one, has to be one the bundle
			// actually accepts rather than a new spelling of it.
			if authority, _ := outcome.Evidence["skip_authority"].(string); authority != "" &&
				!conformanceAcceptedSkipAuthorities()[authority] {
				t.Errorf("skip_authority %q is not one the evidence bundle "+
					"accepts; a new authority is a governance decision, not a "+
					"spelling", authority)
			}
		})
	}
}

// conformanceKnownSkipShapeGaps records every performer whose skip does NOT
// carry the typed triple today, with the remedy.
//
// None of them is repaired here: all four live in files outside this lane's
// ownership, and a horizontal lane editing another lane's file to make its own
// harness green is exactly the working-tree hygiene AGENTS.md forbids. They
// are recorded instead, which is the same choice
// pipe163d_interface_test.go makes for the declared-contracts divergence:
// asserted to still be true, so the record cannot outlive the defect.
//
// All four share one shape and one cause. They are not empty-population skips
// at all — each is "the mechanism this stage needs was not attached", which is
// a category the typed triple has no vocabulary for. The empty-population
// authority would be a lie in every one of them (the population is non-empty;
// the compositions were counted, the branching functions were counted, the
// base revision simply was not captured), so the remedy is not to stamp
// mechanically-established-empty-population onto them. It is to give the
// bundle a second authority for a declared-unavailable mechanism, or to make
// these outcomes broke rather than skipped — which is the honest reading, since
// an obligation nothing recorded really was not raised.
//
// That is a governance decision about the bundle's accepted set, not a
// horizontal repair, so it is reported as one ticket rather than patched here.
func conformanceKnownSkipShapeGaps() map[string]string {
	const mechanismUnavailable = "agent_proof_obligations.go: skips with " +
		"durable:false when obligationScope has no store, attempt or task. " +
		"Reachable in production whenever execution.repositories is nil or " +
		"the attempt counter is zero. Population is non-empty and counted, so " +
		"the empty-population authority does not apply; needs either a " +
		"declared-unavailable-mechanism authority in the evidence bundle or a " +
		"broke verdict. REPORTED-ONLY: outside this lane's file ownership."
	return map[string]string{
		"composeCompositionObligations": mechanismUnavailable,
		"composeControlObligations":     mechanismUnavailable,
		"dischargeControlFlow":          mechanismUnavailable,
		"checkNonFunctionalWithRunner": "agent_stage_checks.go: all six of " +
			"stage 34's skip paths decline because the measurement would be " +
			"meaningless, not because a population was empty, and none " +
			"carries an authority. The timeout and failing-suite paths use " +
			"the bare skipped() helper and record no evidence at all. Same " +
			"category and same remedy as the four below; kept in this table " +
			"rather than patched because admitting a third authority is a " +
			"governance decision about the evidence bundle.",
		"checkRegressionWithRunner": "pipe039_regression.go:107 skips with " +
			"only base_available:false when no base-revision suite result was " +
			"captured (PIPE-136). Same category as the three above: a " +
			"mechanism was not attached, not a population that was empty. " +
			"The stage's second skip, at the unchanged-worktree branch, " +
			"records only base_revision and has the same gap. " +
			"REPORTED-ONLY: outside this lane's file ownership.",
	}
}

// conformanceAcceptedSkipAuthorities is the closed set of skip authorities the
// evidence bundle recognises. Read here as a literal on purpose: a new
// authority appearing in a performer must fail until it is added here AND to
// the bundle, rather than being accepted because the bundle happened to widen.
func conformanceAcceptedSkipAuthorities() map[string]bool {
	// PIPE-164a: read off the TYPE's own closed set rather than a literal
	// maintained here. The list lived in this file until the envelope existed,
	// which meant the harness, the bundle's two predicates and the stages
	// could each hold a different idea of what an authority is; now widening
	// the set is one edit in internal/pipeline and the harness follows it.
	accepted := map[string]bool{}
	for _, authority := range pipeline.SkipAuthorities() {
		accepted[string(authority)] = true
	}
	return accepted
}

// TestPIPE163l_ConformanceEveryVerdictRecordsItsDeclaredEvidenceKeys is
// invariant (b).
//
// The declared keys are read out of each performer's own "Interface
// (PIPE-163l)" doc block at test time rather than copied into this file, so
// the assertion is genuinely between the doc and the code: renaming a key
// without moving the doc fails here, naming the performer and the key.
//
// A performer with no Interface block at all is FLAGGED rather than guessed
// at — that is a real finding about the campaign's coverage and belongs in the
// report, not silently passed.
func TestPIPE163l_ConformanceEveryVerdictRecordsItsDeclaredEvidenceKeys(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)

	var undocumented, silent []string
	for _, performer := range conformancePerformers() {
		t.Run(performer.name, func(t *testing.T) {
			outcome := performer.run(t, world)
			if outcome.Skipped {
				t.Skip("skipped on this fixture; the typed triple is asserted " +
					"by the skip-shape test instead")
			}
			declared, documented := declaredEvidenceKeys(t, performer.name)
			switch {
			case !documented:
				undocumented = append(undocumented, performer.name)
				t.Skip("no Interface (PIPE-163l) block documents this " +
					"performer at all; flagged rather than guessed at")
			case len(declared) == 0:
				silent = append(silent, performer.name)
				t.Skip("its Interface block names no evidence key, so there " +
					"is nothing to hold the recorded evidence to")
			}
			recorded := map[string]bool{}
			for key := range outcome.Evidence {
				recorded[key] = true
			}
			overlap := 0
			var missing []string
			for _, key := range declared {
				if recorded[key] {
					overlap++
					continue
				}
				missing = append(missing, key)
			}
			if overlap == 0 {
				t.Errorf("this verdict records %v and its Interface block "+
					"declares %v: the two share no key at all, so the doc "+
					"describes evidence the code does not produce",
					sortedEvidenceKeys(outcome.Evidence), declared)
			}
			// A conditional key is legitimate — several blocks say "X on a
			// measured verdict, Y on the vacuous pass" — so a declared key
			// absent from this one verdict is data, not a failure. What is a
			// failure is a key recorded here that no block mentions, which is
			// the drift the vocabulary sweep exists to stop.
			for key := range recorded {
				if conformanceUniversalEvidenceKeys()[key] {
					continue
				}
				if !containsString(declared, key) {
					t.Logf("records %q, which its Interface block does not "+
						"declare (declared: %v; absent here: %v)",
						key, declared, missing)
				}
			}
		})
	}
	if len(undocumented) > 0 {
		sort.Strings(undocumented)
		t.Logf("FLAGGED, NO INTERFACE (PIPE-163l) BLOCK AT ALL (%d): %v",
			len(undocumented), undocumented)
	}
	if len(silent) > 0 {
		sort.Strings(silent)
		t.Logf("FLAGGED, INTERFACE BLOCK NAMES NO EVIDENCE KEY (%d): %v",
			len(silent), silent)
	}
}

// conformanceUniversalEvidenceKeys are recorded by the shared helpers rather
// than by any one performer, so no Interface block needs to declare them.
func conformanceUniversalEvidenceKeys() map[string]bool {
	return map[string]bool{
		"skip_authority": true, "population": true, "established_by": true,
	}
}

// TestPIPE163l_ConformanceThePinnedContainmentsHoldEndToEnd is invariant (c).
//
// Every round pinned its containment on its own fixture. This asserts the same
// relationships together, on one worktree, which is the case a real run is:
// a containment that holds on two fixtures separately can still fail on the
// one program that has to satisfy both.
func TestPIPE163l_ConformanceThePinnedContainmentsHoldEndToEnd(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing the fixture: %v", err)
	}
	atoms, molecules := atomsAndMolecules(functions)
	if len(atoms) == 0 || len(molecules) == 0 {
		t.Fatalf("the fixture is meant to hold both atoms and molecules, "+
			"found %d and %d", len(atoms), len(molecules))
	}

	t.Run("stage 10 and stage 11 count one atom population", func(t *testing.T) {
		structural := checkAtoms(worktree, world.cache)
		counted, present := structural.Evidence["atoms"].(int)
		if !present {
			t.Fatalf("stage 10 records no atom count: %+v", structural.Evidence)
		}
		if counted != len(atoms) {
			t.Errorf("stage 10 counts %d atom(s) where atomsAndMolecules "+
				"classifies %d", counted, len(atoms))
		}
		verification := checkAtomVerificationFromRun(worktree, instrumentedSuiteRun{})
		examined, recorded := verification.Evidence["atoms_examined"].(int)
		if !recorded {
			t.Fatalf("stage 11 records no examined population: %+v",
				verification.Evidence)
		}
		if examined != counted {
			t.Errorf("stage 10 reports %d atom(s) and stage 11 examined %d "+
				"over one worktree", counted, examined)
		}
	})

	t.Run("stage 20 is contained in stage 21", func(t *testing.T) {
		boundary := map[string]bool{}
		for _, molecule := range molecules {
			if needsOwnTest(molecule) {
				boundary[molecule.Name] = true
			}
		}
		structural := checkMolecules(worktree, world.cache)
		counted, present := structural.Evidence["boundary_molecules"].(int)
		if !present {
			t.Fatalf("stage 20 records no boundary count: %+v",
				structural.Evidence)
		}
		if counted != len(boundary) {
			t.Errorf("stage 20 counts %d boundary composition(s) where the "+
				"shared predicate finds %d", counted, len(boundary))
		}
		for name := range boundary {
			if name == "main" {
				t.Errorf("main is held to account as a boundary composition, "+
					"which stage 21 exempts: %v", boundary)
			}
		}
	})

	t.Run("one fuzz-target enumeration feeds stages 9 and 12", func(t *testing.T) {
		files, listErr := producedGoFiles(worktree)
		if listErr != nil {
			t.Fatalf("listing produced files: %v", listErr)
		}
		targets := fuzzTargetsInFiles(worktree, files)
		if len(targets) == 0 {
			t.Fatal("the fixture is meant to declare a fuzz target")
		}
		property := checkPropertyTests(worktree)
		counted, recorded := property.Evidence["property_bearing_fuzz_targets"].([]string)
		if !recorded {
			t.Fatalf("stage 9 records no fuzz-target list: %+v",
				property.Evidence)
		}
		if len(counted) != len(targets) {
			t.Errorf("stage 9 counted %d fuzz target(s) and fuzzTargetsInFiles "+
				"finds %d", len(counted), len(targets))
		}
	})

	t.Run("stage 8 is contained in stage 7's considered population", func(t *testing.T) {
		considered := map[string]bool{}
		for _, function := range functions {
			if !isTestScaffolding(function) && needsOwnTest(function) {
				considered[function.Name] = true
			}
		}
		examples := checkAtomTests(worktree, world.cache)
		boundaryAtoms, counted := examples.Evidence["boundary_atoms"].(int)
		if !counted {
			t.Fatalf("stage 8 records no boundary-atom count: %+v",
				examples.Evidence)
		}
		if boundaryAtoms > len(considered) {
			t.Errorf("stage 8 judges %d atom(s) from a considered population "+
				"of %d", boundaryAtoms, len(considered))
		}
	})

	t.Run("stages 22 23 and 24 count one branching population", func(t *testing.T) {
		obligations := composeControlObligations(t.Context(), worktree, world.scope)
		raised, counted := obligations.Evidence["branching_functions"].(int)
		if !counted {
			t.Fatalf("stage 22 records no branching-function count: %+v",
				obligations.Evidence)
		}
		tests := checkControlTests(worktree)
		declaring, listed := tests.Evidence["branching_functions"].([]string)
		if !listed {
			t.Fatalf("stage 23 records no branching-function list: %+v",
				tests.Evidence)
		}
		if len(declaring) != raised {
			t.Errorf("stage 22 raises %d obligation(s) and stage 23 judges "+
				"%d function(s): %v", raised, len(declaring), declaring)
		}
		discharge := dischargeControlFlow(t.Context(), worktree, world.scope)
		eligible, present := discharge.Evidence["decision_points"].(int)
		if !present {
			t.Fatalf("stage 24 records no eligible decision-point count: %+v",
				discharge.Evidence)
		}
		program, whole := discharge.Evidence["total_program_decision_points"].(int)
		if !whole {
			t.Fatalf("stage 24 records no whole-program count: %+v",
				discharge.Evidence)
		}
		if program < eligible {
			t.Errorf("stage 24 analysed %d decision point(s) while %d were "+
				"raised against it", program, eligible)
		}
	})

	t.Run("the case ask and the case gate name one corpus", func(t *testing.T) {
		owed, askErr := untriedCases(worktree)
		if askErr != nil {
			t.Fatalf("reading untried cases: %v", askErr)
		}
		outcome := checkCaseCoverage(worktree)
		if (len(owed) == 0) != outcome.Held {
			t.Fatalf("the ask says %d function(s) owe cases and the gate says "+
				"held=%t. Gate detail: %s", len(owed), outcome.Held,
				outcome.Detail)
		}
	})

	t.Run("every function owed a ladder carries variable data", func(t *testing.T) {
		varying := map[string]bool{}
		for _, name := range functionsTakingVariableData(functions) {
			varying[name] = true
		}
		for name, cases := range synthesiseCases(functions) {
			for _, candidate := range cases {
				if candidate.Class == caseWrong {
					continue
				}
				if !varying[name] {
					t.Errorf("stage 8 demands input shapes of %s while stage "+
						"9 does not count it as taking variable data", name)
				}
				break
			}
		}
	})

	t.Run("the three parses agree about this program", func(t *testing.T) {
		files, listErr := producedGoFiles(worktree)
		if listErr != nil {
			t.Fatalf("listing produced files: %v", listErr)
		}
		executable, execErr := testsNamingInFiles(worktree, files)
		if execErr != nil {
			t.Fatalf("executable projection: %v", execErr)
		}
		naming, namingErr := testsExercisingInFiles(worktree, files)
		if namingErr != nil {
			t.Fatalf("naming projection: %v", namingErr)
		}
		mentioned, mentionErr := testedNamesInFiles(worktree, files)
		if mentionErr != nil {
			t.Fatalf("mention view: %v", mentionErr)
		}
		for callee, callers := range executable {
			if len(naming[callee]) < len(callers) {
				t.Errorf("the executable projection sees more callers of %s "+
					"than the naming projection does", callee)
			}
		}
		for callee := range naming {
			if !mentioned[callee] {
				t.Errorf("%s is exercised by an entry point the mention view "+
					"does not see", callee)
			}
		}
	})
}

// worktreeTakingPerformers sweeps the package's own source for every
// declaration that takes a worktree and returns a stageOutcome.
//
// Structural, through go/ast, rather than by name convention: a performer
// named without "check" is still a performer, and the whole value of this
// sweep is that it cannot be evaded by naming.
func worktreeTakingPerformers(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package directory: %v", err)
	}
	fileSet := token.NewFileSet()
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasSuffix(name, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(fileSet, name, nil,
			parser.SkipObjectResolution)
		if parseErr != nil {
			t.Fatalf("parsing %s: %v", name, parseErr)
		}
		for _, declaration := range tree.Decls {
			function, isFunction := declaration.(*ast.FuncDecl)
			if !isFunction || function.Name == nil || function.Type == nil {
				continue
			}
			if !parameterListTakesAWorktree(function.Type.Params) ||
				!resultListReturnsAStageOutcome(function.Type.Results) {
				continue
			}
			names = append(names, function.Name.Name)
		}
	}
	sort.Strings(names)
	return names
}

func parameterListTakesAWorktree(params *ast.FieldList) bool {
	if params == nil {
		return false
	}
	for _, field := range params.List {
		identifier, isIdentifier := field.Type.(*ast.Ident)
		if !isIdentifier || identifier.Name != "string" {
			continue
		}
		for _, name := range field.Names {
			if name.Name == "worktree" {
				return true
			}
		}
	}
	return false
}

func resultListReturnsAStageOutcome(results *ast.FieldList) bool {
	if results == nil {
		return false
	}
	for _, field := range results.List {
		if identifier, isIdentifier := field.Type.(*ast.Ident); isIdentifier &&
			identifier.Name == "stageOutcome" {
			return true
		}
	}
	return false
}

// evidenceKeyPattern is what an evidence key looks like in prose: a lower-case
// snake_case identifier with at least one underscore, which is the shape every
// key in this package has and which ordinary English words do not.
var evidenceKeyPattern = regexp.MustCompile(`\b[a-z][a-z0-9]*(?:_[a-z0-9]+)+\b`)

// declaredEvidenceKeys reads the evidence keys a performer's own "Interface
// (PIPE-163l)" doc block declares, out of the source, at test time.
//
// Reading the doc rather than a copy of it is the point: an assertion against
// a list maintained here would pass while the doc rotted, which is precisely
// the failure mode the campaign found in the ledger messages.
//
// The second result distinguishes the two ways a performer can have no
// declared keys, because they are different findings: no Interface block at
// all, versus a block that documents the population and the outputs and never
// names the evidence keys.
func declaredEvidenceKeys(t *testing.T, name string) (keys []string, blockFound bool) {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package directory: %v", err)
	}
	for _, entry := range entries {
		file := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(file, ".go") ||
			strings.HasSuffix(file, "_test.go") {
			continue
		}
		source, readErr := os.ReadFile(file)
		if readErr != nil {
			t.Fatalf("reading %s: %v", file, readErr)
		}
		lines := strings.Split(string(source), "\n")
		for index, line := range lines {
			if !strings.HasPrefix(line, "func ") ||
				!declarationLineNames(line, name) {
				continue
			}
			start := index
			for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "//") {
				start--
			}
			block := strings.Join(lines[start:index], "\n")
			if !strings.Contains(block, "Interface (PIPE-163l)") {
				continue
			}
			return evidenceKeysDeclaredIn(block), true
		}
	}
	return nil, false
}

// declarationLineNames reports whether a top-level func line declares exactly
// this identifier, so checkAtoms does not match checkAtomTests.
func declarationLineNames(line, name string) bool {
	rest := strings.TrimPrefix(line, "func ")
	if strings.HasPrefix(rest, "(") {
		closing := strings.Index(rest, ")")
		if closing < 0 {
			return false
		}
		rest = strings.TrimSpace(rest[closing+1:])
	}
	return strings.HasPrefix(rest, name+"(") ||
		strings.HasPrefix(rest, name+"[")
}

// evidenceKeysDeclaredIn extracts the keys named after an "Evidence:" clause,
// stopping where the block turns to prose about what the stage cannot
// establish. Names of test files and source files are filtered out, since they
// share the snake_case shape and are not evidence keys.
func evidenceKeysDeclaredIn(block string) []string {
	marker := strings.Index(block, "Evidence:")
	if marker < 0 {
		return nil
	}
	clause := block[marker+len("Evidence:"):]
	for _, terminator := range []string{
		"Shared invariant", "WHAT THIS", "WHICH BAR", "THE POPULATION",
		"TWO KINDS", "THREE SKIPS", "WHOLE-SOURCE", "APPLICABILITY",
		"SIMULATION", "WHAT FORCED", "THE VERDICT",
	} {
		if at := strings.Index(clause, terminator); at >= 0 {
			clause = clause[:at]
		}
	}
	seen := map[string]bool{}
	var keys []string
	for _, key := range evidenceKeyPattern.FindAllString(clause, -1) {
		if seen[key] || strings.HasSuffix(key, "_test") ||
			strings.HasSuffix(key, "_test_go") ||
			strings.Contains(key, "pipe163") {
			continue
		}
		seen[key] = true
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedEvidenceKeys(evidence map[string]any) []string {
	keys := make([]string, 0, len(evidence))
	for key := range evidence {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// TestPIPE163l_ConformanceEveryOutcomeParsesIntoTheEnvelope is invariant (d),
// added by PIPE-164a.
//
// The envelope's whole claim is that it can carry what the stages already
// produce. The rung-6 corpus proves that over durable rows from one run; this
// proves it over what every driven performer produces RIGHT NOW, on a fixture
// built to give each of them a non-empty population. Between the two, a stage
// whose evidence the envelope cannot carry losslessly is caught before its
// migration wave rather than during it.
func TestPIPE163l_ConformanceEveryOutcomeParsesIntoTheEnvelope(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)

	for _, performer := range conformancePerformers() {
		t.Run(performer.name, func(t *testing.T) {
			outcome := performer.run(t, world)
			if len(outcome.Evidence) == 0 {
				return
			}
			envelope, _ := pipeline.ParseStageEvidence(outcome.Evidence)
			before := marshalEvidence(t, outcome.Evidence)
			after := marshalEvidence(t, envelope.Flatten())
			if before != after {
				t.Errorf("this performer's evidence does not survive the "+
					"envelope round trip, so its migration wave would change "+
					"what it writes.\n before: %s\n  after: %s", before, after)
			}
			// A skip the envelope reads as a skip must also be one the
			// envelope calls well formed, or the two halves of PIPE-164a
			// disagree about the same row.
			if outcome.Skipped && envelope.Skip != nil {
				if problems := envelope.Valid(); len(problems) > 0 &&
					conformanceKnownSkipShapeGaps()[performer.name] == "" {
					t.Errorf("the envelope calls this accepted skip "+
						"malformed: %v", problems)
				}
			}
		})
	}
}

// TestPIPE163l_ConformanceExtraKeysPassTheVocabularyGate is invariant (e),
// added by PIPE-164a: the rename map, enforced.
//
// The gate lives in internal/pipeline (CheckVocabulary) so the stages, the
// envelope and this harness cannot hold three different ideas of what a key
// should be called. Adopted keys — the ones with a cross-run durable reader —
// are exempt by name inside it.
//
// Pre-migration, this cannot be a hard failure everywhere: the drift it finds
// is real and the waves (PIPE-164b-e) are what drain it. So the backlog is
// PINNED. A new violation fails; a violation that has been fixed fails too,
// naming the entry to delete, so the table cannot outlive the drift.
func TestPIPE163l_ConformanceExtraKeysPassTheVocabularyGate(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)
	known := conformanceKnownVocabularyDrift()

	for _, performer := range conformancePerformers() {
		t.Run(performer.name, func(t *testing.T) {
			outcome := performer.run(t, world)
			if len(outcome.Evidence) == 0 {
				return
			}
			offending := map[string]bool{}
			for _, violation := range pipeline.CheckVocabulary(outcome.Evidence) {
				offending[violation.Key] = true
				if !known[performer.name][violation.Key] {
					t.Errorf("writes %q, which breaks the rule %q: %s. Either "+
						"rename it in this stage's migration wave, or -- if a "+
						"cross-run reader matches it -- adopt it in "+
						"internal/pipeline's adoptedKeys with the reader named",
						violation.Key, violation.Rule, violation.Detail)
				}
			}
			for key := range known[performer.name] {
				if !offending[key] {
					t.Errorf("no longer writes %q, so the recorded vocabulary "+
						"drift for it is stale. Delete it from "+
						"conformanceKnownVocabularyDrift", key)
				}
			}
		})
	}
}

// conformanceKnownVocabularyDrift is the migration backlog, per performer.
//
// Every entry is a key a driven performer writes today that breaks a rule from
// the PIPE-163 vocabulary sweep. None is fixed here: renaming a key that a
// pinned pipe163 test reads, in a lane that does not own that test, is exactly
// the change the wave tickets exist to sequence. The value of pinning the
// backlog rather than muting the gate is that the number can only go down.
func conformanceKnownVocabularyDrift() map[string]map[string]bool {
	return map[string]map[string]bool{
		// PIPE-164b drained this backlog to empty:
		// checkAtomTests, checkMolecules, checkMoleculeTests and
		// checkControlTests all migrated in wave 164b, and the last entry --
		// checkMoleculePropertyTests writing "satisfied" -- was drained by
		// another lane's concurrent wave, which the stale-record assertion
		// caught within one run of it landing. An empty map is the correct
		// state, not a missing one: it keeps the gate armed for the next
		// stage that drifts.
	}
}

// TestPIPE163l_ConformanceEveryOutcomeRendersOneStageLogRecord is invariant
// (f), added by PIPE-166a.
//
// Every stage decision emits one structured record whose attributes ARE the
// envelope's fields. The ledger test proves the "exactly one" half against a
// real database; this proves the other half across every driven performer:
// that each one's real evidence renders into attributes that read back as the
// same facts the envelope holds.
//
// A stage whose evidence renders into attributes that disagree with its own
// envelope would put the log and the ledger into exactly the contradiction the
// PIPE-163 campaign spent seven rounds removing -- with the log being the copy
// nobody reconciles.
func TestPIPE163l_ConformanceEveryOutcomeRendersOneStageLogRecord(t *testing.T) {
	worktree := conformanceFixture(t)
	world := conformanceWorldFor(t, worktree)

	for _, performer := range conformancePerformers() {
		t.Run(performer.name, func(t *testing.T) {
			outcome := performer.run(t, world)
			state := pipeline.StateSatisfied
			switch {
			case outcome.Skipped:
				state = pipeline.StateSkipped
			case !outcome.Held:
				state = pipeline.StateFailed
			}

			record, violations := pipeline.NewStageLogRecord(
				"run-conformance", "task-conformance", 1,
				pipeline.StageAtoms, state, outcome.Detail,
				outcome.Evidence, time.Second, true)
			if len(violations) != 0 {
				t.Errorf("this performer's evidence breaks the vocabulary "+
					"gate on the way into the log: %+v", violations)
			}

			attrs := map[string]any{}
			for _, attr := range record.Attrs() {
				if _, duplicate := attrs[attr.Key]; duplicate {
					t.Errorf("%q is emitted twice in one record", attr.Key)
				}
				attrs[attr.Key] = attr.Value.Any()
			}

			// Every attribute name emitted is one the schema declares and the
			// naming gate accepts. A stage cannot introduce an attribute the
			// way stages introduced 544 evidence keys.
			declared := map[string]bool{}
			for _, name := range pipeline.StageLogAttributeNames() {
				declared[name] = true
			}
			var emitted []string
			for name := range attrs {
				emitted = append(emitted, name)
				if !declared[name] {
					t.Errorf("emitted undeclared attribute %q", name)
				}
			}
			sort.Strings(emitted)
			if bad := pipeline.CheckAttributeVocabulary(emitted); len(bad) != 0 {
				t.Errorf("emitted attribute names break the naming gate: %+v", bad)
			}

			// The envelope's facts, read back off the attributes.
			envelope, _ := pipeline.ParseStageEvidence(outcome.Evidence)
			if skip := envelope.Skip; skip != nil && skip.Authority != "" {
				if attrs[pipeline.AttrSkipAuthority] != string(skip.Authority) {
					t.Errorf("%s = %v, envelope says %q",
						pipeline.AttrSkipAuthority,
						attrs[pipeline.AttrSkipAuthority], skip.Authority)
				}
			} else if _, present := attrs[pipeline.AttrSkipAuthority]; present {
				t.Errorf("a non-skipping outcome emitted %s = %v",
					pipeline.AttrSkipAuthority,
					attrs[pipeline.AttrSkipAuthority])
			}
			if population := envelope.Population; population != nil &&
				population.Subject != "" {
				if attrs[pipeline.AttrPopulationSubject] != population.Subject {
					t.Errorf("%s = %v, envelope says %q",
						pipeline.AttrPopulationSubject,
						attrs[pipeline.AttrPopulationSubject], population.Subject)
				}
				if attrs[pipeline.AttrPopulationExamined] != int64(population.Examined) {
					t.Errorf("%s = %v, envelope says %d",
						pipeline.AttrPopulationExamined,
						attrs[pipeline.AttrPopulationExamined], population.Examined)
				}
			}
			// The digest identifies this performer's evidence and nothing else.
			if attrs[pipeline.AttrEvidenceDigest] != pipeline.EvidenceDigest(envelope) {
				t.Errorf("%s does not identify the envelope it was built from",
					pipeline.AttrEvidenceDigest)
			}
		})
	}
}
