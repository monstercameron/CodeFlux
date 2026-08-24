package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// TestUnsatisfiableSiblingMutantIsEquivalent pins the rung-2 impossibility:
// flipping `value > 0` outward in an int64 overflow guard adds only the case
// value == 0, where the sibling conjunct demands total > MaxInt64 — so the
// mutant is behaviorally identical and must leave the survivor set, instead
// of grinding model attempts against an unkillable obligation.
func TestUnsatisfiableSiblingMutantIsEquivalent(t *testing.T) {
	source := `package main
import "fmt"
func sumIntegers(values []int64) (int64, error) {
	var total int64
	for _, value := range values {
		if (value > 0 && total > int64(^uint64(0)>>1)-value) ||
			(value < 0 && total < -int64(^uint64(0)>>1)-1-value) {
			return 0, fmt.Errorf("integer sum overflows int64")
		}
		total += value
	}
	return total, nil
}`
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, "main.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	function := tree.Decls[1].(*ast.FuncDecl)
	var flips []*ast.BinaryExpr
	ast.Inspect(function.Body, func(node ast.Node) bool {
		binary, isBinary := node.(*ast.BinaryExpr)
		if isBinary && (binary.Op == token.GTR || binary.Op == token.LSS) {
			if _, _, ok := boundaryFlipPoint(binary); ok {
				flips = append(flips, binary)
			}
		}
		return true
	})
	if len(flips) != 2 {
		t.Fatalf("expected the two sign guards, found %d flip sites", len(flips))
	}
	for index, flip := range flips {
		reason := equivalentUnsatisfiableSiblingConjunct(function.Body, flip)
		if reason == "" {
			t.Errorf("guard %d: the unkillable boundary mutant was not "+
				"classified equivalent", index)
		} else if !strings.Contains(reason, "range limit") {
			t.Errorf("guard %d: reason does not explain the proof: %s", index, reason)
		}
	}
}

// TestUnsatisfiableSiblingViaMathConstants pins the refactored spelling the
// model produced mid-run: math.MaxInt64/math.MinInt64 instead of the
// bit-twiddled idiom, same dead point, same required classification.
func TestUnsatisfiableSiblingViaMathConstants(t *testing.T) {
	source := `package main
import (
	"fmt"
	"math"
)
func sumIntegers(values []int64) (int64, error) {
	var total int64
	for _, value := range values {
		if (value > 0 && total > math.MaxInt64-value) ||
			(value < 0 && total < math.MinInt64-value) {
			return 0, fmt.Errorf("integer sum overflows int64")
		}
		total += value
	}
	return total, nil
}`
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, "main.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	function := tree.Decls[1].(*ast.FuncDecl)
	classified := 0
	ast.Inspect(function.Body, func(node ast.Node) bool {
		binary, isBinary := node.(*ast.BinaryExpr)
		if isBinary && (binary.Op == token.GTR || binary.Op == token.LSS) {
			if name, _, ok := boundaryFlipPoint(binary); ok && name == "value" {
				if equivalentUnsatisfiableSiblingConjunct(function.Body, binary) != "" {
					classified++
				}
			}
		}
		return true
	})
	if classified != 2 {
		t.Fatalf("classified %d of the 2 math-constant guards equivalent", classified)
	}
}

// TestKillableBoundaryMutantStaysASurvivor is the control: the same shape
// against an ORDINARY constant bound is genuinely killable (the boundary
// point satisfies the sibling), and must never be classified equivalent.
func TestKillableBoundaryMutantStaysASurvivor(t *testing.T) {
	source := `package main
func guard(value, total int64) bool {
	if value > 0 && total > 100-value {
		return true
	}
	return false
}`
	fset := token.NewFileSet()
	tree, err := parser.ParseFile(fset, "main.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	function := tree.Decls[0].(*ast.FuncDecl)
	var flip *ast.BinaryExpr
	ast.Inspect(function.Body, func(node ast.Node) bool {
		binary, isBinary := node.(*ast.BinaryExpr)
		if isBinary && binary.Op == token.GTR {
			if name, _, ok := boundaryFlipPoint(binary); ok && name == "value" {
				flip = binary
				return false
			}
		}
		return true
	})
	if flip == nil {
		t.Fatal("the value > 0 comparison was not found")
	}
	if reason := equivalentUnsatisfiableSiblingConjunct(function.Body, flip); reason != "" {
		t.Fatalf("a killable mutant was classified equivalent: %s", reason)
	}
}
