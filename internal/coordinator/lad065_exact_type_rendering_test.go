package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"testing"
)

// TestLAD065ContractTypesPreserveFixedArrayLengths reproduces rung 31's
// contract corruption: [2][2]big.Int was rendered as [][]big.Int, making a
// fixed matrix indistinguishable from a slice of slices in documentation and
// exact contract hashes.
func TestLAD065ContractTypesPreserveFixedArrayLengths(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "types.go", `package p
import "math/big"
func matrix(left, right [2][2]big.Int) [2][2]big.Int { panic("unused") }
func slices(value [][]big.Int) [][]big.Int { return value }
`, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	var functions []*ast.FuncDecl
	for _, declaration := range file.Decls {
		if function, ok := declaration.(*ast.FuncDecl); ok {
			functions = append(functions, function)
		}
	}
	if len(functions) != 2 {
		t.Fatalf("functions = %d, want 2", len(functions))
	}
	if got, want := fieldNames(functions[0].Type.Params), []string{"[2][2]big.Int", "[2][2]big.Int"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fixed-array parameters = %#v, want %#v", got, want)
	}
	if got, want := fieldNames(functions[0].Type.Results), []string{"[2][2]big.Int"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("fixed-array results = %#v, want %#v", got, want)
	}
	if reflect.DeepEqual(fieldNames(functions[0].Type.Params), fieldNames(functions[1].Type.Params)) {
		t.Fatal("fixed arrays and slices of slices collapsed to one contract type")
	}
}

// TestLAD065DirectlyTestedPrivateAtomContributesVerification keeps the direct
// evidence a run already has without reintroducing a requirement that every
// private helper receive its own test.
func TestLAD065DirectlyTestedPrivateAtomContributesVerification(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"calc.go": `package calc
func testedLeaf(value int) int { return value + 1 }
func untestedLeaf(value int) int { return value - 1 }
`,
		"calc_test.go": `package calc
import "testing"
func TestTestedLeaf(t *testing.T) {
	if testedLeaf(1) != 2 { t.Fatal("wrong result") }
}
`,
	})
	outcome := checkAtomVerification(t.Context(), worktree)
	if !outcome.Held || outcome.Skipped {
		t.Fatalf("atom verification = %#v", outcome)
	}
	verified, ok := outcome.Evidence["proven_by"].(map[string]any)
	if !ok || verified["testedLeaf"] == nil {
		t.Fatalf("verified atoms = %#v", outcome.Evidence["proven_by"])
	}
	if verified["untestedLeaf"] != nil {
		t.Fatalf("untested private leaf was presented as verified: %#v", verified)
	}
}
