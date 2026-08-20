package coordinator

import (
	"strings"
	"testing"
)

func TestUncheckedIntegerAccumulationsFindsRungFiveShape(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/numeric\n\ngo 1.26.0\n",
		"main.go": `package main
type entry struct { Name string; Amount int }
func summarize(entries []entry) int {
	totals := make(map[string]int)
	grandTotal := 0
	for _, item := range entries {
		totals[item.Name] += item.Amount
		grandTotal += item.Amount
	}
	return grandTotal
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 2 {
		t.Fatalf("got %d hazards, want both accumulations: %+v", len(hazards), hazards)
	}
	if instruction := arithmeticSafetyInstruction(hazards, true); !strings.Contains(instruction, "explicit-width") {
		t.Fatalf("repair instruction omits the domain remedy: %s", instruction)
	}
}

func TestCheckedHelperDoesNotLookLikeUncheckedCompoundArithmetic(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/numericsafe\n\ngo 1.26.0\n",
		"main.go": `package main
import "math"
func checkedAdd(left, right int64) (int64, bool) {
	if right > 0 && left > math.MaxInt64-right { return 0, false }
	return left + right, true
}

`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 0 {
		t.Fatalf("checked explicit-width arithmetic was rejected: %+v", hazards)
	}
}

func TestUncheckedInt64AccumulationStillRequiresOverflowClassification(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/int64overflow\n\ngo 1.26.0\n",
		"main.go": `package main
type entry struct { Amount int64 }
func aggregate(entries []entry) int64 {
	var total int64
	for _, item := range entries { total += item.Amount }
	return total
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 1 {
		t.Fatalf("int64 overflow escaped: %+v", hazards)
	}
}

func TestIndexedIntegerSliceAccumulationRequiresOverflowClassification(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/digits\n\ngo 1.26.0\n",
		"main.go": `package main
func multiplyDigits(left, right string) []int {
	result := make([]int, len(left)+len(right))
	for i := range left {
		for j := range right {
			result[i+j] += int(left[i]-'0') * int(right[j]-'0')
		}
	}
	return result
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 1 || hazards[0].Function != "multiplyDigits" {
		t.Fatalf("indexed integer-slice accumulation hazards = %+v", hazards)
	}
}

func TestRPNStackArithmeticRequiresOverflowClassification(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/rpn\n\ngo 1.26.0\n",
		"main.go": `package main
func Evaluate() int {
	stack := make([]int, 2)
	left := stack[0]
	right := stack[1]
	var result int
	switch "operator" {
	case "+": result = left + right
	case "-": result = left - right
	case "*": result = left * right
	}
	return result
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 3 || !strings.Contains(hazards[0].Detail, "binary arithmetic") {
		t.Fatalf("RPN arithmetic hazards = %+v", hazards)
	}
}

func TestSignedMultiplyDivisionGuardMustPartitionTheDivisorBySign(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/mulguard\n\ngo 1.26.0\n",
		"main.go": `package main
import "math"
func operations() any {
	return func(a, b int64) (int64, error) {
		if a != 0 && b != 0 && (a > math.MaxInt64/b || a < math.MinInt64/b) {
			return 0, nil
		}
		return a * b, nil
	}
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 1 || !strings.Contains(hazards[0].Detail, "partitioning the divisor by sign") {
		t.Fatalf("invalid signed multiply guard hazards = %+v", hazards)
	}
}

func TestSignedMultiplyDivisionGuardAllowsVisibleSignPartition(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/mulguardsafe\n\ngo 1.26.0\n",
		"main.go": `package main
import "math"
func operations() any {
	return func(a, b int64) (int64, error) {
		if b > 0 && (a > math.MaxInt64/b || a < math.MinInt64/b) { return 0, nil }
		if b < 0 && (a < math.MaxInt64/b || a > math.MinInt64/b) { return 0, nil }
		return a * b, nil
	}
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 0 {
		t.Fatalf("sign-partitioned multiply guard was rejected: %+v", hazards)
	}
}

// TestBoundedCompoundAccumulationIsNotReflagged pins the satisfiability fix:
// a function that checks explicit integer bounds before its compound
// accumulation — exactly what arithmeticSafetyInstruction demands — must not
// have the same `m[k] += x.Field` line re-flagged every round. Unsuppressed,
// this debt could never shrink and a compliant candidate burned its ceiling.
func TestBoundedCompoundAccumulationIsNotReflagged(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/numericbounded\n\ngo 1.26.0\n",
		"main.go": `package main
import (
	"errors"
	"math"
)
type entry struct { Name string; Amount int }
func summarize(entries []entry) (map[string]int, error) {
	totals := make(map[string]int)
	for _, item := range entries {
		if item.Amount > 0 && totals[item.Name] > math.MaxInt-item.Amount {
			return nil, errors.New("total overflows")
		}
		if item.Amount < 0 && totals[item.Name] < math.MinInt-item.Amount {
			return nil, errors.New("total underflows")
		}
		totals[item.Name] += item.Amount
	}
	return totals, nil
}
`,
	})
	hazards, err := uncheckedIntegerAccumulations(worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(hazards) != 0 {
		t.Fatalf("bounds-checked compound accumulation was re-flagged: %+v", hazards)
	}
}

// TestAcceptLoopShutdownIsNotASwallowedError pins the void-function carve-out
// in the swallowed-error finder: inside a zero-result function — the
// accept-loop goroutine idiom above all — a bare return on error is the only
// possible exit, not a swallow; the same shape in an error-returning
// function is still a finding.
func TestAcceptLoopShutdownIsNotASwallowedError(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/acceptloop\n\ngo 1.26.0\n",
		"main.go": `package main

import "net"

func startReceiver() (net.Listener, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			_ = conn
		}
	}()
	return listener, nil
}

func swallow() (int, error) {
	_, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, nil
	}
	return 1, nil
}

func realSwallow() error {
	_, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil
	}
	return nil
}

func main() {}
`,
	})
	files, err := producedGoFiles(worktree)
	if err != nil {
		t.Fatal(err)
	}
	found, err := findAntiPatternsInFiles(worktree, files)
	if err != nil {
		t.Fatal(err)
	}
	for _, pattern := range found {
		if pattern.Line >= 10 && pattern.Line <= 17 &&
			pattern.What == "an error is noticed and the function returns without it" {
			t.Fatalf("the accept-loop shutdown idiom was flagged: %+v", pattern)
		}
	}
}
