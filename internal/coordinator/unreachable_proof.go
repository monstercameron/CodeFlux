// Package coordinator: proving an unreachable claim instead of believing it.
//
// WHAT WAS WRONG. `//codeflux:unreachable <reason>` exempted a statement from
// the coverage obligation AND marked every mutant inside it equivalent, on the
// strength of free text the model wrote about its own code. Two gates, both
// suppressed, by an assertion from the party the gates exist to check. Rung 145
// shipped exactly that: a `//codeflux:unreachable` above `main`'s error branch,
// and the obligation vanished.
//
// A reason is worth keeping -- a reviewer can disagree with it -- but it is not
// evidence. So the claim now has to be PROVEN independently, and the default
// when it cannot be is to RETAIN the obligation rather than drop it.
//
// WHAT COUNTS AS PROOF HERE. Only statements the language itself makes
// unreachable: code following an unconditional terminating call in the same
// block. `os.Exit`, `panic`, and `log.Fatal*` do not return, so nothing after
// them in that block can execute, and no test could drive it however it were
// written. That is narrow on purpose. Every other claim -- "this error cannot
// happen", "this state is impossible" -- is a hypothesis about runtime, and the
// honest answer is to keep the obligation and let the reason be reviewed.
package coordinator

import (
	"go/ast"
	"go/token"
	"strconv"
	"strings"
)

// unreachableClaim is one directive and what became of it.
type unreachableClaim struct {
	File string
	Line int
	// Reason is the model's own words, retained whether or not the claim was
	// proven, because a reviewer needs to see what was asserted.
	Reason string
	// Proof names the mechanical ground for the exemption, empty when none was
	// found.
	Proof string
}

// Proven reports whether this claim earned its exemption.
func (claim unreachableClaim) Proven() bool { return claim.Proof != "" }

// proveUnreachableStatement looks for a mechanical reason the statement at a
// line cannot execute.
//
// Returns the proof, or empty when there is none. Empty is the common answer
// and it is not a failure: it means the obligation stands.
func proveUnreachableStatement(
	fileSet *token.FileSet,
	tree *ast.File,
	line int,
) string {
	var proof string
	ast.Inspect(tree, func(node ast.Node) bool {
		if proof != "" {
			return false
		}
		block, ok := node.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for index, statement := range block.List {
			if fileSet.Position(statement.Pos()).Line < line {
				continue
			}
			if fileSet.Position(statement.Pos()).Line > line {
				break
			}
			// This is the claimed statement. Everything before it in the same
			// block decides whether control can arrive here at all.
			for _, earlier := range block.List[:index] {
				if terminator := unconditionalTerminator(earlier); terminator != "" {
					proof = "control cannot reach this statement: " + terminator +
						" earlier in the same block does not return"
					return false
				}
			}
		}
		return true
	})
	return proof
}

// unconditionalTerminator names the call when a statement unconditionally ends
// the goroutine, or returns empty.
//
// Deliberately syntactic and short. A deeper analysis would admit more claims
// and would also be a place for a subtle wrong answer to hide, and a wrong
// answer here silently deletes a correctness obligation.
func unconditionalTerminator(statement ast.Stmt) string {
	expression, ok := statement.(*ast.ExprStmt)
	if !ok {
		return ""
	}
	call, ok := expression.X.(*ast.CallExpr)
	if !ok {
		return ""
	}
	switch function := call.Fun.(type) {
	case *ast.Ident:
		if function.Name == "panic" {
			return "panic"
		}
	case *ast.SelectorExpr:
		pkg, ok := function.X.(*ast.Ident)
		if !ok {
			return ""
		}
		name := pkg.Name + "." + function.Sel.Name
		switch name {
		case "os.Exit", "log.Fatal", "log.Fatalf", "log.Fatalln", "log.Panic",
			"log.Panicf", "log.Panicln", "runtime.Goexit":
			return name
		}
	}
	return ""
}

// collectUnreachableClaims reads every directive in a file and decides which
// ones are proven.
//
// It returns the claims rather than a set of exempt lines, because the unproven
// ones are the interesting output: they are obligations the run still owes, and
// a caller that could only see the exempt set would have no way to say so.
func collectUnreachableClaims(
	file string,
	fileSet *token.FileSet,
	tree *ast.File,
) []unreachableClaim {
	var claims []unreachableClaim
	for _, group := range tree.Comments {
		for _, comment := range group.List {
			if !strings.Contains(comment.Text, unreachableDirective) {
				continue
			}
			reason := strings.TrimSpace(strings.SplitN(
				comment.Text, unreachableDirective, 2)[1])
			reason = strings.TrimPrefix(reason, ":")
			reason = strings.TrimSpace(reason)
			if reason == "" {
				// Unchanged: a marker with no reason was never reviewable and
				// still exempts nothing.
				continue
			}
			line := fileSet.Position(comment.Pos()).Line
			claims = append(claims, unreachableClaim{
				File: file, Line: line, Reason: reason,
				Proof: proveUnreachableStatementNear(fileSet, tree, line),
			})
		}
	}
	return claims
}

// proveUnreachableStatementNear tries the comment's own line and the line after
// it, because the directive sits above the statement it describes as often as
// beside it.
func proveUnreachableStatementNear(
	fileSet *token.FileSet,
	tree *ast.File,
	line int,
) string {
	if proof := proveUnreachableStatement(fileSet, tree, line); proof != "" {
		return proof
	}
	return proveUnreachableStatement(fileSet, tree, line+1)
}

// describeUnprovenUnreachableClaims renders what a run still owes.
func describeUnprovenUnreachableClaims(claims []unreachableClaim) string {
	var unproven []string
	for _, claim := range claims {
		if claim.Proven() {
			continue
		}
		unproven = append(unproven, claim.File+":"+strconv.Itoa(claim.Line)+
			" claimed unreachable because \""+claim.Reason+
			"\", which nothing independently establishes, so the obligation stands")
	}
	if len(unproven) == 0 {
		return ""
	}
	return strings.Join(unproven, "; ")
}
