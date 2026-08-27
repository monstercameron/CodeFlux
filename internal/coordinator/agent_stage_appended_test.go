package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// TestAppendedStageDerivations pins the honest-derivation rules the 42-65
// wiring packet (agent_stage_appended.go) rests on: a program that reads
// nothing gets honest zero models, a program that reads its process inputs
// gets those inputs declared, and a program using constructs the derivers
// cannot yet model is reported underived rather than half-declared.
func TestAppendedStageDerivations(t *testing.T) {
	hermetic := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// main prints a fixed line.\n" +
			"func main() { fmt.Println(\"hi\") }\n",
	})

	if _, derived := deriveProcessBoundaryThreatModel(hermetic); !derived {
		t.Error("a program reading nothing must yield an honest zero-boundary threat model")
	}
	if _, modeled, _ := deriveConcurrencyModel(hermetic); !modeled {
		t.Error("a sequential program must yield an honest zero-unit concurrency model")
	}
	if entries, derived := deriveDependencyBudget(hermetic); !derived || len(entries) != 0 {
		t.Errorf("a dependency-free module must yield an honest empty budget, got derived=%t entries=%d",
			derived, len(entries))
	}

	reading := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import (\n\t\"fmt\"\n\t\"os\"\n)\n\n" +
			"// main echoes its arguments.\n" +
			"func main() { fmt.Println(os.Args[1:]) }\n",
	})
	threat, derived := deriveProcessBoundaryThreatModel(reading)
	if !derived {
		t.Fatal("an argv-reading program must yield a derived threat model")
	}
	if len(threat.Boundaries) != 1 || len(threat.Inputs) != 1 ||
		threat.Inputs[0].Name != "process-arguments" {
		t.Fatalf("argv must be declared as an untrusted crossing of the "+
			"process boundary, got %+v", threat)
	}
	if _, err := pipeline.NewThreatModel(threat.Boundaries, threat.Inputs,
		threat.Secrets, threat.NeverEmit); err != nil {
		t.Fatalf("the derived declaration must construct without refusal: %v", err)
	}

	concurrent := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"// main races two goroutines.\n" +
			"func main() { done := make(chan bool); go func() { done <- true }(); <-done }\n",
	})
	if _, modeled, _ := deriveConcurrencyModel(concurrent); modeled {
		t.Error("a concurrent program must be reported underived, not " +
			"given a fabricated zero-unit model")
	}

	networked := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"net\"\n\n" +
			"// main dials out.\n" +
			"func main() { conn, _ := net.Dial(\"tcp\", \"example.com:80\"); _ = conn }\n",
	})
	if _, derived := deriveProcessBoundaryThreatModel(networked); derived {
		t.Error("a networked program's crossings have no bound validator " +
			"yet and must be reported underived")
	}
}

// TestGoImportPathFor pins the module-path join the API-surface loader uses.
func TestGoImportPathFor(t *testing.T) {
	cases := []struct{ module, file, want string }{
		{"workspace", "cmd/generated/main.go", "workspace/cmd/generated"},
		{"workspace", "main.go", "workspace"},
		{"", "pkg/a/a.go", "pkg/a"},
	}
	for _, test := range cases {
		if got := goImportPathFor(test.module, test.file); got != test.want {
			t.Errorf("goImportPathFor(%q, %q) = %q, want %q",
				test.module, test.file, got, test.want)
		}
	}
}

// TestAppendedSweepWorktreeStages drives the worktree-derivable appended
// checks against a rung-1-shaped tree and pins that none of them reports
// failed: a correct hermetic program must leave stages 45-48 satisfied and
// the molecule stages honestly skipped, because a failed row fails the rung.
func TestAppendedSweepWorktreeStages(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod": "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// main prints a fixed line.\n" +
			"func main() { fmt.Println(\"hi\") }\n",
	})

	threat, derived := deriveProcessBoundaryThreatModel(worktree)
	if outcome := checkThreatModel(threat, derived); !outcome.Held {
		t.Errorf("threat-model: %s", outcome.Detail)
	}
	model, modeled, _ := deriveConcurrencyModel(worktree)
	if outcome := checkConcurrencyModel(model, modeled); !outcome.Held {
		t.Errorf("concurrency-model: %s", outcome.Detail)
	}
	entries, budgetDerived := deriveDependencyBudget(worktree)
	if outcome := checkDependencyBudget(entries, budgetDerived); !outcome.Held {
		t.Errorf("dependency-budget: %s", outcome.Detail)
	}
	if analysis, err := analyzeResourceLifetime(worktree); err != nil {
		t.Errorf("resource analysis: %v", err)
	} else if outcome := checkResourceAndEffectDeclaration(
		analysis.Declaration.DeclaredResources(), true); !outcome.Held {
		t.Errorf("resource-and-effect-declaration: %s", outcome.Detail)
	}
	if outcome := checkMoleculePropertyTests(worktree); !outcome.Skipped {
		t.Errorf("molecule-property-tests should skip with no molecule: held=%t %s",
			outcome.Held, outcome.Detail)
	}
	if outcome := (&AgentExecution{}).auditDependencyStage(
		worktree, entries, budgetDerived); !outcome.Held {
		t.Errorf("dependency-audit: %s", outcome.Detail)
	}
	if !strings.Contains(strings.ToLower(
		(&AgentExecution{}).auditDependencyStage(worktree, entries, budgetDerived).Detail),
		"examined") {
		t.Error("dependency-audit detail should carry the examined count")
	}
}

// TestFaultInjectionReportAssemblesAgainstRealBoundaries drives stage 57's
// assembler end to end on scratch state: the storage scenarios must reach
// their real fault points and hold their post-conditions, the executor
// scenario must refuse before a process exists, and only the partition
// scenario may be simulated.
func TestFaultInjectionReportAssemblesAgainstRealBoundaries(t *testing.T) {
	execution := &AgentExecution{}
	report := execution.assembleFaultInjectionReport(t.Context())
	if missing := report.MissingFaultScenarios(); len(missing) > 0 {
		t.Fatalf("scenarios missing from the report: %v", missing)
	}
	for _, scenario := range report.Scenarios {
		if !scenario.Reported || !scenario.StateIntact {
			t.Errorf("%s: reported=%t intact=%t detail=%s",
				scenario.Scenario, scenario.Reported, scenario.StateIntact,
				scenario.Detail)
		}
		if scenario.Simulated && scenario.Scenario != "partition" {
			t.Errorf("%s is simulated; only partition may be", scenario.Scenario)
		}
	}
	outcome := checkFaultInjection(report, true)
	if !outcome.Held {
		t.Fatalf("the assembled report did not satisfy the stage: %s", outcome.Detail)
	}
}

// TestDifficultyRatingRatesDeclaredContracts pins stage 42's adapter: a tree
// with a declared contract rates it (biased low), never skips.
func TestDifficultyRatingRatesDeclaredContracts(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"go.mod":                "module workspace\n\ngo 1.26\n",
		"cmd/generated/main.go": "package main\n\nimport \"fmt\"\n\n// double doubles one integer for the demonstration below.\n//\n//codeflux:atom\n// Codeflux atom documentation (schema v1):\n//   Purpose:\n//     Double one integer so the caller gets twice its value.\n//   Use when:\n//     A caller needs exactly twice an integer value.\n//   Do not use when:\n//     Overflow behaviour near the integer bounds matters to the caller.\n//   Semantics:\n//     Returns the input multiplied by two, nothing else.\n//   Inputs:\n//     - n is the integer value to double; any int is accepted.\n//   Outputs:\n//     - The result is exactly twice n.\n//   Preconditions:\n//     None: any int is accepted.\n//   Postconditions:\n//     - The result equals n multiplied by two.\n//   Effects:\n//     None: pure atom.\n//   Failure semantics:\n//     None: the computation cannot fail.\n//   Determinism:\n//     Deterministic for every input.\n//   Idempotency and retry:\n//     Idempotent; the same input always returns the same value.\n//   Reconciliation and compensation:\n//     None: the atom has no effects to reconcile.\n//   Security and privacy:\n//     None: no sensitive data is touched.\n//   Dependencies and bindings:\n//     Standard library only; no external binding.\n//   Complexity and limits:\n//     Constant time and space for every input.\n//   Examples:\n//     - double(2) returns 4, the representative use.\n//     - double(0) returns 0, the degenerate case.\n//   Verification:\n//     Covered by TestDouble asserting doubling across representative inputs.\n//   Retrieval concepts:\n//     Double, twice, multiply by two, scale integer.\nfunc double(n int) int { return n * 2 }\n\n// main prints a doubled value.\nfunc main() { fmt.Println(double(2)) }\n",
	})
	outcome := difficultyRatingStageOutcome(worktree)
	if outcome.Skipped {
		t.Fatalf("a declared contract must be rated, not skipped: %s", outcome.Detail)
	}
	if !outcome.Held {
		t.Fatalf("the adapter did not rate the contract: %s", outcome.Detail)
	}
	rated, ok := outcome.Evidence["double"].(map[string]any)
	if !ok {
		t.Fatalf("no rating recorded for double: %+v", outcome.Evidence)
	}
	if rated["tier"] != pipeline.TierDirect {
		t.Errorf("a no-failure-case contract must rate Direct (biased low), got %v", rated["tier"])
	}
}
