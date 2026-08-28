package planning

import (
	"slices"
	"testing"
)

func TestCompileNumericContractTestsDerivesSigned64BoundaryClosure(t *testing.T) {
	contract := NumericContract{ID: "numeric-rpn", Domain: NumericSignedInteger, Bits: 64, Overflow: NumericOverflowReject, DivisionRounding: NumericDivisionTowardZero, Operators: []string{"parse", "+", "-", "*", "/"}}
	tests, err := CompileNumericContractTests(contract)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"parse 9223372036854775807 must succeed",
		"parse -9223372036854775808 must succeed",
		"parse 9223372036854775808 must be rejected",
		"9223372036854775807 + 1 must be rejected",
		"-9223372036854775808 - 1 must be rejected",
		"9223372036854775807 * 2 must be rejected",
		"9223372036854775807 * -2 must be rejected",
		"-9223372036854775808 * 2 must be rejected",
		"-9223372036854775808 * -1 must be rejected",
		"0 * -9223372036854775808 must produce 0",
		"-9223372036854775808 * 0 must produce 0",
		"-9223372036854775808 / -1 must be rejected",
		"-7 / 2 must produce -3",
		"7 / -2 must produce -3",
	} {
		if !slices.Contains(tests, want) {
			t.Errorf("missing mechanically derived test %q\nall=%v", want, tests)
		}
	}
}

func TestCompileNumericContractTestsRejectsUnstructuredOrPartialContract(t *testing.T) {
	for _, contract := range []NumericContract{
		{ID: "numeric", Domain: NumericSignedInteger, Bits: 0, Overflow: NumericOverflowReject, Operators: []string{"+"}},
		{ID: "numeric", Domain: NumericSignedInteger, Bits: 64, Overflow: "unspecified", Operators: []string{"+"}},
		{ID: "numeric", Domain: NumericSignedInteger, Bits: 64, Overflow: NumericOverflowReject, DivisionRounding: "floor", Operators: []string{"/"}},
	} {
		if _, err := CompileNumericContractTests(contract); err == nil {
			t.Fatalf("partial contract accepted: %+v", contract)
		}
	}
}
