package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// comparatorTieFixture parses source, returns the named function and the
// first relational comparison on the given line.
func comparatorTieFixture(
	t *testing.T, source, functionName string, line int,
) (*ast.File, *ast.FuncDecl, *ast.BinaryExpr) {
	t.Helper()
	fset := token.NewFileSet()
	parsed, err := parser.ParseFile(fset, "fixture.go", source, 0)
	if err != nil {
		t.Fatalf("fixture does not parse: %v", err)
	}
	var function *ast.FuncDecl
	for _, declaration := range parsed.Decls {
		if candidate, ok := declaration.(*ast.FuncDecl); ok &&
			candidate.Name.Name == functionName {
			function = candidate
		}
	}
	if function == nil {
		t.Fatalf("fixture has no function %q", functionName)
	}
	var target *ast.BinaryExpr
	ast.Inspect(function.Body, func(node ast.Node) bool {
		binary, ok := node.(*ast.BinaryExpr)
		if !ok || target != nil {
			return target == nil
		}
		switch binary.Op {
		case token.GTR, token.LSS, token.GEQ, token.LEQ:
			if fset.Position(binary.OpPos).Line == line {
				target = binary
				return false
			}
		}
		return true
	})
	if target == nil {
		t.Fatalf("fixture has no relational comparison on line %d", line)
	}
	return parsed, function, target
}

// The rung-4 comparator, verbatim in shape: both of its surviving mutants
// must be recognized as equivalent (2026-08-24).
const rung4Comparator = `package main

import "sort"

type wordCount struct {
	word  string
	count int
}

func run(words []wordCount) {
	words = make([]wordCount, 0, 4)
	sort.Slice(words, func(i, j int) bool {
		if words[i].count != words[j].count {
			return words[i].count > words[j].count
		}
		return words[i].word < words[j].word
	})
}
`

func TestGuardedTiePointProvesTheGuardedComparisonEquivalent(t *testing.T) {
	file, function, binary := comparatorTieFixture(t, rung4Comparator, "run", 14)
	reason := equivalentComparatorTieMutation(file, function, binary)
	if !strings.Contains(reason, "requires those same operands to differ") {
		t.Fatalf("the count comparison inside its own difference guard must "+
			"be equivalent; got %q", reason)
	}
}

func TestIdenticalElementsProveTheFinalTieBreakEquivalent(t *testing.T) {
	file, function, binary := comparatorTieFixture(t, rung4Comparator, "run", 16)
	reason := equivalentComparatorTieMutation(file, function, binary)
	if !strings.Contains(reason, "identical values") {
		t.Fatalf("the final tie-break over a fully-compared element must be "+
			"equivalent; got %q", reason)
	}
}

func TestGuardedTiePointRefusesADifferentOperandPair(t *testing.T) {
	source := `package main

func run(limit, used, other int) bool {
	if limit != other {
		return used > limit
	}
	return false
}
`
	file, function, binary := comparatorTieFixture(t, source, "run", 5)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("a guard over a DIFFERENT pair proves nothing; got %q", reason)
	}
}

func TestGuardedTiePointRefusesAMutatingGuardBody(t *testing.T) {
	source := `package main

func run(a, b int) bool {
	if a != b {
		a = a - 1
		return a > b
	}
	return false
}
`
	file, function, binary := comparatorTieFixture(t, source, "run", 6)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("an assignment between guard and comparison breaks the "+
			"proof; got %q", reason)
	}
}

func TestGuardedTiePointRefusesAnEscapingClosure(t *testing.T) {
	source := `package main

func run(a, b int) func() bool {
	if a != b {
		return func() bool { return a > b }
	}
	return nil
}
`
	file, function, binary := comparatorTieFixture(t, source, "run", 5)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("a comparison carried out of the guard by a closure is not "+
			"protected by it; got %q", reason)
	}
}

func TestIdenticalElementsRefuseAnUncomparedField(t *testing.T) {
	// A third field the comparator never compares means tied elements are
	// NOT identical — their order is observable through that field.
	source := `package main

import "sort"

type entry struct {
	word  string
	count int
	seen  int
}

func run(entries []entry) {
	entries = make([]entry, 0, 4)
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].count != entries[j].count {
			return entries[i].count > entries[j].count
		}
		return entries[i].word < entries[j].word
	})
}
`
	file, function, binary := comparatorTieFixture(t, source, "run", 17)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("an element with an uncompared field is observable at the "+
			"tie; got %q", reason)
	}
}

func TestIdenticalElementsRefuseANonGuardStatementBeforeTheTieBreak(t *testing.T) {
	source := `package main

import "sort"

type wordCount struct {
	word  string
	count int
}

func run(words []wordCount) {
	words = make([]wordCount, 0, 4)
	sort.Slice(words, func(i, j int) bool {
		less := words[i].count > words[j].count
		_ = less
		return words[i].word < words[j].word
	})
}
`
	file, function, binary := comparatorTieFixture(t, source, "run", 15)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("a body that is not guard-return shaped pins nothing; got %q",
			reason)
	}
}

// Rung 5's aggregate, in shape: the comparator's single key is a map-range
// key, so no two elements can tie on it even though Amount is uncompared.
const rung5Aggregate = `package main

import "sort"

type entry struct {
	Name   string
	Amount int64
}

func aggregate(totals map[string]int64) []entry {
	result := make([]entry, 0, len(totals))
	for name, amount := range totals {
		result = append(result, entry{Name: name, Amount: amount})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}
`

func TestUniqueMapKeyComparatorTieIsEquivalent(t *testing.T) {
	file, function, binary := comparatorTieFixture(t, rung5Aggregate, "aggregate", 15)
	reason := equivalentComparatorTieMutation(file, function, binary)
	if !strings.Contains(reason, "map keys are pairwise distinct") {
		t.Fatalf("a comparator over a map-key field can never tie; got %q", reason)
	}
}

func TestUniqueMapKeyProofRefusesASecondAppend(t *testing.T) {
	source := `package main

import "sort"

type entry struct {
	Name   string
	Amount int64
}

func aggregate(totals map[string]int64) []entry {
	result := make([]entry, 0, len(totals))
	for name, amount := range totals {
		result = append(result, entry{Name: name, Amount: amount})
	}
	result = append(result, entry{Name: "total", Amount: 0})
	sort.Slice(result, func(i, j int) bool { return result[i].Name < result[j].Name })
	return result
}
`
	file, function, binary := comparatorTieFixture(t, source, "aggregate", 16)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("a second append can duplicate the key; got %q", reason)
	}
}

func TestUniqueMapKeyProofRefusesANonKeyField(t *testing.T) {
	source := `package main

import "sort"

type entry struct {
	Name   string
	Amount int64
}

func aggregate(totals map[string]int64) []entry {
	result := make([]entry, 0, len(totals))
	for name, amount := range totals {
		result = append(result, entry{Name: name, Amount: amount})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Amount < result[j].Amount })
	return result
}
`
	file, function, binary := comparatorTieFixture(t, source, "aggregate", 15)
	if reason := equivalentComparatorTieMutation(file, function, binary); reason != "" {
		t.Fatalf("amounts are range VALUES and can collide; got %q", reason)
	}
}
