package coordinator

import (
	"sort"
	"testing"
)

// PIPE-163l, Round 2's stage and its neighbours. Stage 8 shares two
// interfaces worth pinning: the one it has with the sendback that asks on its
// behalf, and the one it has with stage 9 over what counts as an input worth
// varying.

// TestPIPE163k_TheCaseAskAndTheCaseGateAgreeOnWhatIsOwed forbids the loop
// shape where a run satisfies the ask and still fails the gate.
//
// The sendback reads untriedCases and the ledger reads checkCaseCoverage. They
// are two entry points onto one corpus today — synthesiseCases filtered by
// caseIsTried — and nothing but this stops that from drifting. If it ever
// does, a run is told exactly what to write, writes it, and fails anyway with
// no way to tell which of the two was lying.
func TestPIPE163k_TheCaseAskAndTheCaseGateAgreeOnWhatIsOwed(t *testing.T) {
	for _, test := range []struct {
		name     string
		worktree func(*testing.T) string
	}{
		{"the frozen audit program", auditReviewProgramFixture},
		{"a suite that tries one shape of many", func(t *testing.T) string {
			return testedNamesFixture(t, map[string]string{
				"main.go": "package main\n\nimport \"fmt\"\n\n" +
					"// Total adds every amount it is given.\n" +
					"func Total(amounts []int) int {\n\tsum := 0\n" +
					"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
					"\treturn sum\n}\n\n" +
					"func main() {\n\tfmt.Println(Total([]int{1}))\n}\n",
				"main_test.go": "package main\n\nimport \"testing\"\n\n" +
					"func TestTotal(t *testing.T) {\n" +
					"\tif Total([]int{1}) != 1 {\n\t\tt.Fatal(\"wrong\")\n\t}\n}\n",
			})
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			worktree := test.worktree(t)
			owed, err := untriedCases(worktree)
			if err != nil {
				t.Fatalf("reading untried cases: %v", err)
			}
			outcome := checkCaseCoverage(worktree)
			if (len(owed) == 0) != outcome.Held {
				t.Fatalf("the ask says %d function(s) owe cases and the gate "+
					"says held=%t: a run cannot satisfy both. Gate detail: %s",
					len(owed), outcome.Held, outcome.Detail)
			}
		})
	}
}

// TestPIPE163k_AFunctionOwedACaseLadderCarriesVariableDataToStage9 is the
// containment between the two stages that judge a function's inputs.
//
// They ask different questions on purpose, and the difference is documented at
// both ends: stage 9 asks whether a property can be stated over a set of
// inputs, so an injected sink is a destination rather than an input space;
// stage 8 asks what is worth trying, so a failure arriving through that same
// sink is still a case. The direction that must hold anyway is this one — a
// function stage 8 demands a ladder of input shapes from is a function stage 9
// must count as taking variable data.
//
// Its violation is exactly the rung-156 contradiction: stage 8 demanding case
// coverage for seventeen functions while stage 9 recorded that none of them
// carried variable data. Both stages were reading the same source and only one
// of them could be right.
//
// Cases drawn from the error obligation rather than from a parameter are
// excluded, because those are the deliberate difference rather than a break.
func TestPIPE163k_AFunctionOwedACaseLadderCarriesVariableDataToStage9(t *testing.T) {
	worktree := interfaceAgreementFixture(t)

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("parsing: %v", err)
	}
	varying := map[string]bool{}
	for _, name := range functionsTakingVariableData(functions) {
		varying[name] = true
	}

	var owedALadder []string
	for name, cases := range synthesiseCases(functions) {
		for _, candidate := range cases {
			if candidate.Class != caseWrong {
				owedALadder = append(owedALadder, name)
				break
			}
		}
	}
	sort.Strings(owedALadder)
	if len(owedALadder) == 0 {
		t.Fatal("the fixture is meant to owe at least one input ladder")
	}
	for _, name := range owedALadder {
		if !varying[name] {
			t.Errorf("stage 8 demands input shapes of %s while stage 9 "+
				"records that nothing produced takes variable data; one of "+
				"them is wrong about the same source", name)
		}
	}
}

// TestPIPE163k_TheCaseLadderAndItsMatcherReadOneShapeAlphabet documents a
// divergence this round did not close.
//
// synthesiseCases distinguishes questions caseIsTried cannot: cardinalityOf
// reads every count above one as "many", so a shape asking for several
// ordinary values and a shape asking for order-sensitive behaviour reach the
// matcher identically. One test clears both, which is harmless to the verdict
// and misleading in the ask — an instruction can spend two of its six slots on
// one question.
//
// Deduplicating by the matcher's signature was tried and reverted: LAD-014 and
// LAD-016 deliberately require the order-sensitive case to exist with an exact
// contract, so collapsing the two is a policy change those tickets own rather
// than a defect to repair here. This records the divergence so it stays
// visible, and asserts only what is true today: the matcher's alphabet is
// coarser than the synthesiser's, never finer.
func TestPIPE163k_TheCaseLadderAndItsMatcherReadOneShapeAlphabet(t *testing.T) {
	shapes := []string{
		`[]string{"a", "b", "c"}`,
		`[]string{"c", "a"}`,
		`[]string{"a", "a", "a"}`,
		`[]string{"a"}`,
		`[]string{}`,
	}
	signatures := map[compositeShape][]string{}
	for _, shape := range shapes {
		signature, isComposite := compositeShapeSignature(shape)
		if !isComposite {
			t.Fatalf("%q is not read as a composite shape", shape)
		}
		signatures[signature] = append(signatures[signature], shape)
	}
	// Coarser, not finer: every distinct signature must be reachable by at
	// least one synthesised shape, and a signature covering several shapes is
	// the known divergence rather than a new one.
	if len(signatures) >= len(shapes) {
		t.Fatalf("the matcher now separates every shape; the ask and the "+
			"verdict have converged and this record is stale: %v", signatures)
	}
	collapsed := 0
	for _, sharing := range signatures {
		if len(sharing) > 1 {
			collapsed += len(sharing)
		}
	}
	if collapsed == 0 {
		t.Error("no shapes collapse, so the documented divergence is gone")
	}
}
