package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163l, Round 5's stages. Stages 1-6 are thin, and almost all of their
// value is definitional: they fix the populations later stages quantify over.
// The interfaces worth holding are therefore about what a population IS and
// who may re-derive it.

// TestPIPE163d_TheAcceptancePopulationHasOneParserAndOneCount pins stage 1's
// half.
//
// Three call sites read the acceptance population: the gate itself, the
// correction path that re-decides the same stage, and every acceptance stage
// downstream. They must count it the same way, and the count must be
// reconcilable with what the requirement visibly contains — which is what the
// block count adds. A run whose ledger says zero examples beside a
// requirement holding a block is a contradiction a reader cannot resolve.
func TestPIPE163d_TheAcceptancePopulationHasOneParserAndOneCount(t *testing.T) {
	for _, test := range []struct {
		name        string
		requirement string
		examples    int
		blocks      int
	}{
		{"one good block", "do it\n\n<<<ACCEPTANCE\nargs: a\nexpected: b\n>>>", 1, 1},
		{"one declined block", "do it\n\n<<<ACCEPTANCE\nargs: a\nexpected:\n>>>", 0, 1},
		{"nothing at all", "do it", 0, 0},
		{"two good blocks",
			"do it\n\n<<<ACCEPTANCE\nargs: a\nexpected: b\n>>>\n" +
				"<<<ACCEPTANCE\nargs: c\nexpected: d\n>>>", 2, 2},
	} {
		t.Run(test.name, func(t *testing.T) {
			examples := parseAcceptanceExamples(test.requirement)
			if len(examples) != test.examples {
				t.Fatalf("parsed %d example(s), want %d", len(examples), test.examples)
			}
			blocks := acceptanceBlocksPresent(test.requirement)
			if blocks != test.blocks {
				t.Fatalf("counted %d block(s), want %d", blocks, test.blocks)
			}
			if blocks < len(examples) {
				t.Errorf("more examples (%d) than blocks (%d): the two "+
					"counts cannot both be describing this requirement",
					len(examples), blocks)
			}
			// The detail a reader sees must never claim absence when the
			// requirement visibly holds a block.
			detail := acceptanceDetail(len(examples), blocks)
			if len(examples) == 0 && blocks > 0 &&
				strings.Contains(detail, "carries no executable acceptance example") {
				t.Errorf("the verdict denies a block the parser just counted: %q",
					detail)
			}
		})
	}
}

// TestPIPE163d_DeclaredContractsAndFailurePathsAreTwoPopulations records the
// divergence rung 6 tripped over, so it stays visible until 151ax closes it.
//
// Stage 5 builds its contracts evidence by reading //codeflux:atom comments
// out of the produced source. Stage 53 builds its obligations from the
// registered atom semantic contracts in SQLite, joined to implementation
// rows. Neither is wrong on its own terms; what was wrong is that both spoke
// as though they had read the same thing, so an empty registry beside a
// source-declared failure semantics field produced two verdicts a reviewer
// could not reconcile.
//
// This asserts only what is true today: the two stages name different sources
// in their own evidence. When one authoritative interface exists, this is the
// test that should start failing.
func TestPIPE163d_DeclaredContractsAndFailurePathsAreTwoPopulations(t *testing.T) {
	failurePaths := EvaluateFailurePathInjection(FailurePathInjectionReport{})
	established, _ := failurePaths.Evidence["established_by"].(string)
	if !strings.Contains(established, "registered") {
		t.Errorf("stage 53 does not name the registry as its source: %q",
			established)
	}

	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"func helper(value int) int {\n\treturn value + 1\n}\n\n" +
			"func main() {\n\tfmt.Println(helper(1))\n}\n",
	})
	contracts := describeContracts(worktree)
	if contracts.Evidence["contract_scope_policy"] != "registration-identity-v3" {
		t.Errorf("stage 5 does not name the scope policy its population "+
			"comes from: %+v", contracts.Evidence["contract_scope_policy"])
	}
	// Stage 5 reads source; stage 53 reads the registry. Until they share a
	// source, a reader needs both stages to say which one they read.
	if established == "" {
		t.Error("a reader cannot reconcile the two populations when one of " +
			"them does not say where it looked")
	}
}

// TestPIPE163d_TheRecallSkipAndTheContractSkipAgreeOnTheProducedPopulation is
// the stage 5 and stage 6 half.
//
// Both quantify over the non-test declarations this run produced, and both
// skip when there are none. They reached that conclusion independently and
// recorded it in two different shapes, one of which the evidence bundle
// refuses. One population, one shape.
func TestPIPE163d_TheRecallSkipAndTheContractSkipAgreeOnTheProducedPopulation(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"doc.go": "// Package main is documented and not yet written.\npackage main\n",
	})

	contracts := describeContracts(worktree)
	if !contracts.Skipped {
		t.Fatalf("no produced function is nothing to describe: %+v", contracts)
	}
	execution := &AgentExecution{}
	recall, _ := execution.recallKnownAtomsWithCandidates(
		t.Context(), agentScope{worktree: worktree}, worktree,
		preparedRecallCandidates{})
	if !recall.Skipped {
		t.Fatalf("no produced function is nothing to recall for: %+v", recall)
	}

	for name, outcome := range map[string]stageOutcome{
		"contracts": contracts, "recall": recall,
	} {
		if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
			t.Errorf("%s records a skip the evidence bundle fails closed on: %+v",
				name, outcome.Evidence)
		}
		population, _ := outcome.Evidence["population"].(string)
		if !strings.Contains(population, "produced") {
			t.Errorf("%s does not name the produced population it examined: %q",
				name, population)
		}
	}
}
