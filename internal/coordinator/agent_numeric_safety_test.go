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
