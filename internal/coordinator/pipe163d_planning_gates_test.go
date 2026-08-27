package coordinator

import (
	"strings"
	"testing"
)

// PIPE-163d, the planning-adjacent stages 1-6. These are thin gates, and what
// they mostly do is DEFINE populations everything downstream consumes: the
// acceptance examples stage 1 admits, and the contracts stage 5 declares. A
// thin gate that quietly drops a member of its own population is worse than a
// thick one that fails loudly, because nothing downstream can tell the
// difference between "the author supplied none" and "we did not keep it".

// TestPIPE163d_AnAcceptanceBlockThatWasSeenIsNotReportedAsNeverSupplied is the
// stage-1 misattribution.
//
// parseOneExample admits a block only when it carries a non-empty expected
// output, and parseAcceptanceExamples abandons an unterminated block without
// a word. Both are defensible readings. What is not defensible is the verdict
// built on them: "the request carries no executable acceptance example",
// which tells the author they supplied nothing when they supplied a block
// this parser looked at and declined.
//
// Stage 1 is the flow's first gate and the population it admits is what
// end-to-end-tests, the acceptance oracle, and every repair instruction read.
// A dropped block there is invisible everywhere downstream.
func TestPIPE163d_AnAcceptanceBlockThatWasSeenIsNotReportedAsNeverSupplied(t *testing.T) {
	for _, test := range []struct {
		name        string
		requirement string
	}{
		{
			"a block whose expected output is empty",
			"Create cmd/quiet/main.go that prints nothing.\n\n" +
				"<<<ACCEPTANCE\nargs: --silent\nexpected:\n>>>",
		},
		{
			"a block nobody closed",
			"Create cmd/report/main.go that prints a line.\n\n" +
				"<<<ACCEPTANCE\nargs: world\nexpected:\nreview: world\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			examples := parseAcceptanceExamples(test.requirement)
			if len(examples) != 0 {
				t.Fatalf("the fixture is meant to be declined, got %d", len(examples))
			}
			blocks := acceptanceBlocksPresent(test.requirement)
			if blocks != 1 {
				t.Fatalf("the requirement opens one acceptance block, counted %d",
					blocks)
			}
			detail := acceptanceDetail(0, blocks)
			if strings.Contains(detail, "carries no executable acceptance example") &&
				!strings.Contains(detail, "block") {
				t.Errorf("the failure tells the author they supplied nothing "+
					"when a block was read and declined: %q", detail)
			}
			if !strings.Contains(detail, "1") {
				t.Errorf("the failure does not say how many blocks were "+
					"seen, so the author cannot tell a typo from an "+
					"omission: %q", detail)
			}
		})
	}
}

// TestPIPE163d_ARequirementWithNoBlockAtAllStillSaysSo is the control: when
// nothing was supplied, the original wording is the correct one and must not
// be replaced by a report about zero blocks.
func TestPIPE163d_ARequirementWithNoBlockAtAllStillSaysSo(t *testing.T) {
	requirement := "Create cmd/report/main.go that prints a review line."
	if blocks := acceptanceBlocksPresent(requirement); blocks != 0 {
		t.Fatalf("no block is present, counted %d", blocks)
	}
	detail := acceptanceDetail(0, 0)
	if !strings.Contains(detail, "carries no executable acceptance example") {
		t.Errorf("a requirement with nothing to read must still be told "+
			"exactly that: %q", detail)
	}
}

// TestPIPE163d_AdmittedExamplesAreStillAdmitted keeps the counting change from
// touching what the gate accepts. Multiple blocks, quoted arguments, escaped
// standard input and an inline expected value all parse exactly as before.
func TestPIPE163d_AdmittedExamplesAreStillAdmitted(t *testing.T) {
	requirement := "Create cmd/greet/main.go.\n\n" +
		"<<<ACCEPTANCE\nargs: \"Jane Doe\"\nexpected: hello Jane Doe\n>>>\n" +
		"<<<ACCEPTANCE\nstdin: 2\\n3\\n\nexpected:\n5\n>>>"

	examples := parseAcceptanceExamples(requirement)
	if len(examples) != 2 {
		t.Fatalf("two blocks were supplied, parsed %d", len(examples))
	}
	if len(examples[0].Arguments) != 1 || examples[0].Arguments[0] != "Jane Doe" {
		t.Errorf("a quoted argument stopped being one argument: %v",
			examples[0].Arguments)
	}
	if examples[1].Stdin != "2\n3\n" {
		t.Errorf("escaped standard input did not unescape: %q", examples[1].Stdin)
	}
	if examples[0].Expected != "hello Jane Doe" || examples[1].Expected != "5" {
		t.Errorf("expected outputs changed: %q and %q",
			examples[0].Expected, examples[1].Expected)
	}
	if blocks := acceptanceBlocksPresent(requirement); blocks != 2 {
		t.Errorf("counted %d blocks for two admitted examples", blocks)
	}
}

// TestPIPE163d_TheContractStageSkipCarriesItsEmptyPopulationAuthority and its
// recall sibling are the fail-closed shape again, at two more hard gates.
//
// hardGateUnavailable accepts a skip only when its evidence names the
// population and the mechanism that established it empty. Both of these
// recorded a bare prose skip, so a run that legitimately produced no function
// to describe, or needed no atom to recall, failed its own evidence bundle.
func TestPIPE163d_TheContractStageSkipCarriesItsEmptyPopulationAuthority(t *testing.T) {
	// A worktree whose only produced Go file declares no function at all.
	worktree := testedNamesFixture(t, map[string]string{
		"doc.go": "// Package main documents a program that is not written yet.\npackage main\n",
	})

	outcome := describeContracts(worktree)
	if !outcome.Skipped {
		t.Fatalf("no function was produced, so there is nothing to describe: %+v",
			outcome)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a hard gate skip with no typed authority fails the bundle "+
			"closed: %+v", outcome.Evidence)
	}
	if outcome.Evidence["population"] == nil ||
		outcome.Evidence["established_by"] == nil {
		t.Errorf("the skip names neither the population nor the mechanism: %+v",
			outcome.Evidence)
	}
}

// TestPIPE163d_TheContractStageSaysExactlyWhatItsSatisfiedVerdictClaims is the
// tested baseline 151bi's verdict split needs before it changes anything.
//
// Today a held contracts stage claims ONE thing: every declared contract
// agrees with the body the check just read. It does not claim the contract
// matches the task's intent, and it does not claim the declared set is
// complete. Both are recorded as not-checked, the held detail says so in
// words, and agent_decision_telemetry demotes the stage's evidence strength
// to closure on exactly those two keys.
//
// Pinned rather than changed: when the verdict is split, this is the
// before-picture it has to be split away from, and a split that quietly
// starts claiming either of these without measuring it would pass unnoticed
// otherwise.
func TestPIPE163d_TheContractStageSaysExactlyWhatItsSatisfiedVerdictClaims(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Greet returns the greeting line for name.\n" +
			"//\n" +
			"//codeflux:atom\n" +
			"// Codeflux atom documentation (schema v1):\n" +
			"//   Purpose:\n" +
			"//     Formats the one greeting line this program prints.\n" +
			"//   Use when:\n" +
			"//     The caller holds a name and wants the greeting text for it.\n" +
			"//   Do not use when:\n" +
			"//     The caller already holds formatted text; print it directly.\n" +
			"//   Semantics:\n" +
			"//     Returns the word hello, a space, and name, unmodified.\n" +
			"//   Inputs:\n" +
			"//     - name: the person to greet; any text, including empty.\n" +
			"//   Outputs:\n" +
			"//     - string: the greeting, always beginning with the word hello.\n" +
			"//   Preconditions:\n" +
			"//     None: every string is accepted.\n" +
			"//   Postconditions:\n" +
			"//     - The result ends with name exactly.\n" +
			"//   Effects:\n" +
			"//     None: pure atom.\n" +
			"//   Failure semantics:\n" +
			"//     None: this atom cannot fail.\n" +
			"//   Determinism:\n" +
			"//     Fully deterministic; depends only on name.\n" +
			"//   Idempotency and retry:\n" +
			"//     Idempotent; the same name always formats the same way.\n" +
			"//   Reconciliation and compensation:\n" +
			"//     None: nothing is written, so nothing needs correcting.\n" +
			"//   Security and privacy:\n" +
			"//     Echoes the callers own text; carries no secret.\n" +
			"//   Dependencies and bindings:\n" +
			"//     None beyond the language itself.\n" +
			"//   Complexity and limits:\n" +
			"//     Linear in the length of name; one allocation.\n" +
			"//   Examples:\n" +
			"//     - Greeting world returns hello world.\n" +
			"//     - Greeting the empty string returns hello and a trailing space.\n" +
			"//   Verification:\n" +
			"//     TestGreet covers the ordinary and empty cases.\n" +
			"//   Retrieval concepts:\n" +
			"//     format greeting, greeting line\n" +
			"func Greet(name string) string {\n\treturn \"hello \" + name\n}\n\n" +
			"func main() {\n\tfmt.Println(Greet(\"world\"))\n}\n",
	})

	outcome := describeContracts(worktree)
	if outcome.Skipped {
		t.Fatalf("a produced function is something to describe: %+v", outcome)
	}
	if checked, _ := outcome.Evidence["implementation_agreement_checked"].(bool); !checked {
		t.Errorf("the one thing this stage does check is not recorded as "+
			"checked: %+v", outcome.Evidence)
	}
	for _, unproved := range []string{"task_intent_consistency", "semantic_completeness"} {
		if outcome.Evidence[unproved] != "not-checked" {
			t.Errorf("%s reads %v; today this stage measures neither, and a "+
				"verdict split has to start from that being said out loud",
				unproved, outcome.Evidence[unproved])
		}
	}
	if !outcome.Held {
		t.Fatalf("a declared contract that agrees with its body holds: %s",
			outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "remain unproved") {
		t.Errorf("the held detail does not say what it leaves unproved: %q",
			outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "implementation-agreement") {
		t.Errorf("the held detail does not name the one closure it is: %q",
			outcome.Detail)
	}
}

// TestPIPE163d_TheFailurePathSkipNamesTheRegistryItActuallyRead is the
// stage-5-to-stage-53 contradiction, from the side that can be fixed today.
//
// Stage 5 declares failure semantics by reading //codeflux:atom comments out
// of the produced source. Stage 53 builds its population from
// ListAtomSemanticContractsByProject — the SQLite registry — and needs a
// matching implementation row to attribute a name at all. They are two
// different sources for one question, and when the registry is empty stage 53
// reports "this project declares no failure path" beside a stage-5 evidence
// map holding declared writer failures. That is rung 6's contradiction.
//
// Reconciling the two sources is 151ax. Saying which source was read is not.
func TestPIPE163d_TheFailurePathSkipNamesTheRegistryItActuallyRead(t *testing.T) {
	outcome := EvaluateFailurePathInjection(FailurePathInjectionReport{})
	if !outcome.Skipped {
		t.Fatalf("an empty report is a skip: %+v", outcome)
	}
	if strings.Contains(outcome.Detail, "this project declares no failure path") {
		t.Errorf("the skip makes a claim about the project when it read the "+
			"registered contracts: source-declared failure semantics are a "+
			"different set, and saying otherwise is what contradicted stage "+
			"5 on rung 6: %q", outcome.Detail)
	}
	established, _ := outcome.Evidence["established_by"].(string)
	if !strings.Contains(established, "registered") &&
		!strings.Contains(established, "registry") {
		t.Errorf("the skip does not name the store it read: %q", established)
	}
}
