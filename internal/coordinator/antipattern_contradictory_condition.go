package coordinator

// findContradictoryConditions catches a boolean conjunction that can never be
// true: the same identifier constrained by integer-literal comparisons whose
// ranges do not intersect, joined by &&. Rung 2 (2026-08-24) produced exactly
// this — an overflow guard reading `value > 0 && ... && value < 0 && ...` —
// and every downstream gate then fought a branch no input can enter: the
// contract promised a rejection the dead branch could never perform, mutation
// planted unkillable mutants inside it, and the tests-only repair scope
// refused the production fix the model correctly kept proposing. A statically
// contradictory guard is a defect the parser can prove, so it belongs here,
// in the anti-patterns stage, where the finding arrives BEFORE mutation and
// with production-edit authority.
//
// Deliberately conservative: only comparisons of one identifier against an
// integer literal (optionally negated) participate, only within one && chain,
// and only a provably empty intersection is reported. A constraint this
// analysis cannot read (a call, a shifted constant, a different variable)
// widens the interval to everything, never narrows it — so it can only
// prevent a finding, never invent one.

import (
	"go/ast"
	"go/token"
	"math"
	"strconv"
)

// contradictionInterval is one identifier's satisfiable range under the
// literal comparisons seen so far in a single && chain.
type contradictionInterval struct {
	low, high         int64
	lowOpen, highOpen bool
	impossible        bool
}

func newContradictionInterval() contradictionInterval {
	return contradictionInterval{low: math.MinInt64, high: math.MaxInt64}
}

func (interval *contradictionInterval) constrainAtLeast(bound int64, open bool) {
	if bound > interval.low || (bound == interval.low && open && !interval.lowOpen) {
		interval.low, interval.lowOpen = bound, open
	}
	interval.settle()
}

func (interval *contradictionInterval) constrainAtMost(bound int64, open bool) {
	if bound < interval.high || (bound == interval.high && open && !interval.highOpen) {
		interval.high, interval.highOpen = bound, open
	}
	interval.settle()
}

func (interval *contradictionInterval) settle() {
	if interval.low > interval.high {
		interval.impossible = true
	}
	if interval.low == interval.high && (interval.lowOpen || interval.highOpen) {
		interval.impossible = true
	}
}

// literalIntOperand reads an integer literal, tolerating one leading minus.
func literalIntOperand(expression ast.Expr) (int64, bool) {
	negate := false
	if unary, isUnary := expression.(*ast.UnaryExpr); isUnary && unary.Op == token.SUB {
		expression = unary.X
		negate = true
	}
	literal, isLiteral := expression.(*ast.BasicLit)
	if !isLiteral || literal.Kind != token.INT {
		return 0, false
	}
	value, err := strconv.ParseInt(literal.Value, 0, 64)
	if err != nil {
		return 0, false
	}
	if negate {
		value = -value
	}
	return value, true
}

// flattenConjunction collects every leaf of a && chain.
func flattenConjunction(expression ast.Expr, leaves *[]ast.Expr) {
	if binary, isBinary := expression.(*ast.BinaryExpr); isBinary && binary.Op == token.LAND {
		flattenConjunction(binary.X, leaves)
		flattenConjunction(binary.Y, leaves)
		return
	}
	if parenthesised, isParen := expression.(*ast.ParenExpr); isParen {
		flattenConjunction(parenthesised.X, leaves)
		return
	}
	*leaves = append(*leaves, expression)
}

// applyComparisonConstraint narrows intervals from one `ident CMP literal`
// (or reversed) leaf. Anything else is ignored, which widens, never narrows.
func applyComparisonConstraint(
	leaf ast.Expr, intervals map[string]*contradictionInterval,
) {
	comparison, isComparison := leaf.(*ast.BinaryExpr)
	if !isComparison {
		return
	}
	identifier, identFirst := comparison.X.(*ast.Ident)
	operator := comparison.Op
	var bound int64
	var boundKnown bool
	if identFirst {
		bound, boundKnown = literalIntOperand(comparison.Y)
	} else if reversed, isIdent := comparison.Y.(*ast.Ident); isIdent {
		identifier = reversed
		bound, boundKnown = literalIntOperand(comparison.X)
		// literal CMP ident is ident CMP-mirrored literal.
		switch operator {
		case token.LSS:
			operator = token.GTR
		case token.LEQ:
			operator = token.GEQ
		case token.GTR:
			operator = token.LSS
		case token.GEQ:
			operator = token.LEQ
		}
	}
	if identifier == nil || !boundKnown {
		return
	}
	interval, tracked := intervals[identifier.Name]
	if !tracked {
		fresh := newContradictionInterval()
		interval = &fresh
		intervals[identifier.Name] = interval
	}
	switch operator {
	case token.GTR:
		interval.constrainAtLeast(bound, true)
	case token.GEQ:
		interval.constrainAtLeast(bound, false)
	case token.LSS:
		interval.constrainAtMost(bound, true)
	case token.LEQ:
		interval.constrainAtMost(bound, false)
	case token.EQL:
		interval.constrainAtLeast(bound, false)
		interval.constrainAtMost(bound, false)
	}
}

func findContradictoryConditions(
	tree *ast.File, at func(ast.Node) findingLocation,
) []antiPattern {
	var found []antiPattern
	ast.Inspect(tree, func(node ast.Node) bool {
		conjunction, isBinary := node.(*ast.BinaryExpr)
		if !isBinary || conjunction.Op != token.LAND {
			return true
		}
		// Only the OUTERMOST && of a chain is examined; its children were
		// flattened into it, and reporting them again would duplicate the
		// finding at every level of the same expression.
		var leaves []ast.Expr
		flattenConjunction(conjunction, &leaves)
		intervals := map[string]*contradictionInterval{}
		for _, leaf := range leaves {
			applyComparisonConstraint(leaf, intervals)
		}
		for name, interval := range intervals {
			if interval.impossible {
				location := at(conjunction)
				found = append(found, antiPattern{
					Where: location.Where, File: location.File, Line: location.Line,
					What: "a && condition constrains " + name + " to an empty " +
						"range, so the branch can never run — the guard it " +
						"was written to be silently does nothing (a || was " +
						"probably intended)",
				})
				break
			}
		}
		// Children of this && were already flattened; do not descend into
		// them looking for nested && chains of the same expression.
		return false
	})
	return found
}
