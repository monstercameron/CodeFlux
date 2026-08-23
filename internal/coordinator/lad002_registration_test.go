package coordinator

import (
	"context"
	"testing"
)

const lad002DocumentedHelperSource = `package main

func sequence(n int) []int {
	values := make([]int, 0, max(n, 0))
	for value := 1; value <= n; value++ {
		values = append(values, value)
	}
	return values
}

// max returns the greater of a and b.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Select the greater of two integer values.
//   Use when:
//     A caller needs the maximum of two integers.
//   Do not use when:
//     More than two values must be compared without composing calls.
//   Semantics:
//     Returns a when a is greater than b; otherwise returns b.
//   Inputs:
//     - a is the first integer.
//     - b is the second integer.
//   Outputs:
//     - The greater input integer.
//   Preconditions:
//     - Inputs are representable int values.
//   Postconditions:
//     - The result is greater than or equal to both inputs.
//   Effects:
//     - None: pure atom.
//   Failure semantics:
//     - None: comparison cannot fail.
//   Determinism:
//     The same pair of inputs always produces the same result.
//   Idempotency and retry:
//     Repeating the call with the same inputs is safe.
//   Reconciliation and compensation:
//     None: no external state is changed.
//   Security and privacy:
//     No sensitive data is accessed or retained.
//   Dependencies and bindings:
//     None: only Go integer comparison is used.
//   Complexity and limits:
//     Constant time and space.
//   Examples:
//     - Calling max with 3 and 7 returns 7.
//     - Calling max with 7 and 3 returns 7.
//   Verification:
//     Unit tests cover both operand orderings.
//   Retrieval concepts:
//     integer maximum, greater value, compare integers
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
`

// TestLAD002_RungThreeDocumentedHelperReachesTheRegistry reproduces the
// registration shape emitted by live ladder rung 3: a composed function calls
// one documented, pure, value-returning helper.
func TestLAD002_RungThreeDocumentedHelperReachesTheRegistry(t *testing.T) {
	execution, scope := recallFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)
	scope.revision = "lad-002-rung-three"

	seedUnitVerificationProvenBy(t, execution, scope, "sequence", "max")
	outcome, registration := execution.recallKnownAtoms(
		context.Background(), scope, recallWorktree(t, lad002DocumentedHelperSource))
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	if !registration.atom.Held || registration.atom.Skipped {
		t.Fatalf("documented helper was not registered: %+v", registration.atom)
	}
	if got := outcome.Evidence["atoms_registered"]; got != 1 {
		t.Fatalf("atoms_registered = %v, want 1 (evidence: %+v)", got, outcome.Evidence)
	}
}
