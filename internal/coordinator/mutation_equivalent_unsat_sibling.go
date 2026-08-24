package coordinator

// equivalentUnsatisfiableSiblingConjunct proves a boundary mutant equivalent
// when the single input point the flip adds or removes cannot satisfy the
// rest of its own && chain. Rung 2 (2026-08-24) ground four runs against two
// such survivors: flipping `value > 0` to `value >= 0` only adds the case
// value == 0, and at that point the sibling conjunct reads
// `total > int64(^uint64(0)>>1) - 0` — total greater than MaxInt64, which no
// int64 can satisfy — so the mutant's behaviour is identical on EVERY input
// and no test can ever kill it. The models were being asked for the
// impossible; the classification, not the model, was wrong.
//
// The proof is deliberately narrow, in this file's siblings' own tradition:
// the mutated comparison must be `ident REL intLiteral` (either operand
// order), the flip must move that one boundary point, the chain joining it
// must be pure &&, and a sibling is accepted as unsatisfiable only when its
// constant side folds — through literals, ^, shifts, +, -, and explicit
// int64/uint64 casts, with the mutated identifier substituted at the
// boundary value — to exactly MaxInt64 under > (or MinInt64 under <)
// against a free int64 expression. Anything the folder cannot read makes
// the proof FAIL, never succeed.

import (
	"go/ast"
	"go/token"
	"math"
	"strconv"
)

// foldedConstant is one constant the tiny folder produced: the raw bits and
// whether an explicit int64 cast anchored their signed reading.
type foldedConstant struct {
	bits        uint64
	sawInt64    bool
	substituted bool
}

// foldConstantExpr evaluates the closed constant grammar above. name/value
// substitute the mutated identifier at the boundary point.
func foldConstantExpr(expression ast.Expr, name string, value int64) (foldedConstant, bool) {
	switch typed := expression.(type) {
	case *ast.ParenExpr:
		return foldConstantExpr(typed.X, name, value)
	case *ast.BasicLit:
		if typed.Kind != token.INT {
			return foldedConstant{}, false
		}
		parsed, err := strconv.ParseUint(typed.Value, 0, 64)
		if err != nil {
			return foldedConstant{}, false
		}
		return foldedConstant{bits: parsed}, true
	case *ast.Ident:
		if typed.Name != name {
			return foldedConstant{}, false
		}
		return foldedConstant{bits: uint64(value), substituted: true}, true
	case *ast.UnaryExpr:
		inner, ok := foldConstantExpr(typed.X, name, value)
		if !ok {
			return foldedConstant{}, false
		}
		switch typed.Op {
		case token.SUB:
			inner.bits = -inner.bits
			return inner, true
		case token.XOR:
			inner.bits = ^inner.bits
			return inner, true
		}
		return foldedConstant{}, false
	case *ast.SelectorExpr:
		// The named int64 range limits, which are the exact constants this
		// proof's unsatisfiability rests on — a model refactoring the
		// bit-twiddled idiom into math.MaxInt64 kept the same dead point
		// and escaped the first folder (rung 2 resume 6, 2026-08-24).
		base, isIdent := typed.X.(*ast.Ident)
		if !isIdent || base.Name != "math" {
			return foldedConstant{}, false
		}
		switch typed.Sel.Name {
		case "MaxInt64":
			return foldedConstant{bits: uint64(math.MaxInt64), sawInt64: true}, true
		case "MinInt64":
			// MinInt64 as raw bits: the constant conversion overflows uint64,
			// so the sign-bit pattern is written directly.
			return foldedConstant{bits: 1 << 63, sawInt64: true}, true
		}
		return foldedConstant{}, false
	case *ast.CallExpr:
		// Only the two explicit conversions the idiom needs; a call to
		// anything else is not a constant this folder can read.
		castName, isIdent := typed.Fun.(*ast.Ident)
		if !isIdent || len(typed.Args) != 1 {
			return foldedConstant{}, false
		}
		inner, ok := foldConstantExpr(typed.Args[0], name, value)
		if !ok {
			return foldedConstant{}, false
		}
		switch castName.Name {
		case "int64":
			inner.sawInt64 = true
			return inner, true
		case "uint64":
			return inner, true
		}
		return foldedConstant{}, false
	case *ast.BinaryExpr:
		left, okLeft := foldConstantExpr(typed.X, name, value)
		right, okRight := foldConstantExpr(typed.Y, name, value)
		if !okLeft || !okRight {
			return foldedConstant{}, false
		}
		merged := foldedConstant{
			sawInt64:    left.sawInt64 || right.sawInt64,
			substituted: left.substituted || right.substituted,
		}
		switch typed.Op {
		case token.ADD:
			merged.bits = left.bits + right.bits
		case token.SUB:
			merged.bits = left.bits - right.bits
		case token.SHR:
			merged.bits = left.bits >> right.bits
		case token.SHL:
			merged.bits = left.bits << right.bits
		default:
			return foldedConstant{}, false
		}
		return merged, true
	}
	return foldedConstant{}, false
}

// boundaryFlipPoint reads the mutated comparison and names the single input
// point the outward or inward flip adds or removes.
func boundaryFlipPoint(binary *ast.BinaryExpr) (name string, point int64, ok bool) {
	relational := map[token.Token]bool{
		token.GTR: true, token.LSS: true, token.GEQ: true, token.LEQ: true,
	}
	if !relational[binary.Op] {
		return "", 0, false
	}
	if identifier, isIdent := binary.X.(*ast.Ident); isIdent {
		if literal, literalOK := literalIntOperand(binary.Y); literalOK {
			return identifier.Name, literal, true
		}
	}
	if identifier, isIdent := binary.Y.(*ast.Ident); isIdent {
		if literal, literalOK := literalIntOperand(binary.X); literalOK {
			return identifier.Name, literal, true
		}
	}
	return "", 0, false
}

// siblingUnsatisfiableAt reports whether one sibling conjunct is provably
// false for every int64 value of its free side once the mutated identifier
// is pinned at the boundary point.
func siblingUnsatisfiableAt(sibling ast.Expr, name string, point int64) bool {
	comparison, isComparison := sibling.(*ast.BinaryExpr)
	if !isComparison {
		return false
	}
	check := func(op token.Token, constant ast.Expr) bool {
		folded, ok := foldConstantExpr(constant, name, point)
		if !ok || !folded.sawInt64 {
			return false
		}
		signed := int64(folded.bits)
		// X > MaxInt64 and X < MinInt64 are the two comparisons no int64
		// can satisfy. The int64 cast seen during folding is what anchors
		// the typing this parser-only proof cannot otherwise establish.
		return (op == token.GTR && signed == math.MaxInt64) ||
			(op == token.LSS && signed == math.MinInt64)
	}
	switch comparison.Op {
	case token.GTR, token.LSS:
		if check(comparison.Op, comparison.Y) {
			return true
		}
		// Mirrored operand order: `MaxInt64 < X` is `X > MaxInt64`.
		mirrored := token.GTR
		if comparison.Op == token.GTR {
			mirrored = token.LSS
		}
		return check(mirrored, comparison.X)
	}
	return false
}

// equivalentUnsatisfiableSiblingConjunct is the entry the equivalence
// classifier calls. It locates the pure && chain enclosing the mutated
// comparison inside body and applies the proof above.
func equivalentUnsatisfiableSiblingConjunct(
	body *ast.BlockStmt, binary *ast.BinaryExpr,
) string {
	name, point, ok := boundaryFlipPoint(binary)
	if !ok {
		return ""
	}
	var chain *ast.BinaryExpr
	ast.Inspect(body, func(node ast.Node) bool {
		candidate, isBinary := node.(*ast.BinaryExpr)
		if !isBinary || candidate.Op != token.LAND {
			return true
		}
		var leaves []ast.Expr
		flattenConjunction(candidate, &leaves)
		for _, leaf := range leaves {
			if leaf == ast.Expr(binary) {
				chain = candidate
				return false
			}
		}
		return true
	})
	if chain == nil {
		return ""
	}
	var leaves []ast.Expr
	flattenConjunction(chain, &leaves)
	for _, leaf := range leaves {
		if leaf == ast.Expr(binary) {
			continue
		}
		if siblingUnsatisfiableAt(leaf, name, point) {
			return "the flip is observable only when " + name + " equals " +
				strconv.FormatInt(point, 10) + ", and at that point a " +
				"sibling conjunct in the same && chain compares an int64 " +
				"against its own type's range limit and can never hold — " +
				"the guard behaves identically on every input, so no test " +
				"can distinguish the mutant"
		}
	}
	return ""
}
