package coordinator

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// mutationBuildTimeout and mutationSuiteTimeout bound the mediated build and
// test-suite commands checkMutations runs once per sampled mutant. The
// suite gets the longer budget because a repository's full `go test ./...`
// legitimately takes far longer than compiling it.
const (
	mutationBuildTimeout        = 5 * time.Minute
	mutationSuiteTimeout        = 10 * time.Minute
	minimumMutationSuiteTimeout = 5 * time.Second
)

func adaptiveMutationSuiteTimeout(baseline time.Duration) time.Duration {
	budget := baseline*4 + 2*time.Second
	if budget < minimumMutationSuiteTimeout {
		return minimumMutationSuiteTimeout
	}
	if budget > mutationSuiteTimeout {
		return mutationSuiteTimeout
	}
	return budget
}

// operatorMutationRule names the replacement token and the plain-language
// reason for one deliberately introduced defect, keyed by the token being
// replaced.
//
// The set is the same ten mistakes the byte-level predecessor tried — an
// inverted comparison, a boundary moved in or out, the wrong arithmetic
// operator, a dropped negation of a conjunction or disjunction — because
// PIPE-128 changes *where* a mutation is allowed to land, not *what* it
// tries. Keyed by go/token.Token rather than by source text, so a match can
// only ever be a real Go operator the parser itself recognised as one: a
// go/token.Token exists only where the syntax tree says an operator does,
// never inside a string literal or a comment, both of which the parser
// represents as opaque text with no operator token at all.
type operatorMutationRule struct {
	To  token.Token
	Why string
}

var operatorMutations = map[token.Token]operatorMutationRule{
	token.EQL:  {token.NEQ, "equality inverted"},
	token.NEQ:  {token.EQL, "inequality inverted"},
	token.LSS:  {token.LEQ, "boundary moved outward"},
	token.GTR:  {token.GEQ, "boundary moved outward"},
	token.LEQ:  {token.LSS, "boundary moved inward"},
	token.GEQ:  {token.GTR, "boundary moved inward"},
	token.ADD:  {token.SUB, "addition became subtraction"},
	token.MUL:  {token.ADD, "multiplication became addition"},
	token.LAND: {token.LOR, "conjunction became disjunction"},
	token.LOR:  {token.LAND, "disjunction became conjunction"},
}

// astMutationCandidate is one place in a produced source file where the
// syntax tree — not the file's bytes — says a mutable operator sits, and
// where attribution (PIPE-114) says this run is answerable for the line it
// sits on.
//
// Offset is the byte offset of the operator token itself, inside the exact
// file content it was parsed from, which is what makes the eventual
// replacement (mutateAtOffset) surgical: one token is spliced out and its
// replacement spliced in, nothing else in the file is touched or
// reformatted.
type astMutationCandidate struct {
	File     string
	Function string
	Line     int
	Offset   int
	From     token.Token
	To       token.Token
	Why      string
	Original string
	Mutated  string
	// EquivalentReason is non-empty only for a mechanically proven structural
	// no-op. Such a candidate remains visible in evidence but is never scored
	// as a defect a black-box test could somehow be expected to detect.
	EquivalentReason string
}

// discoverASTMutationCandidates walks one produced Go source file's syntax
// tree and returns every binary-operator token PIPE-128 knows how to mutate,
// restricted to lines attribution (PIPE-114) says this run changed.
//
// Walking ast.Inspect rather than scanning file bytes is the whole of
// PIPE-128: go/parser represents a string literal as one opaque
// *ast.BasicLit token and a comment as text the parser attaches to the file
// but never wires into an expression at all, so neither can ever produce an
// *ast.BinaryExpr. A candidate returned from here is therefore never inside
// a string literal or a comment, by construction of the tree rather than by
// a rule this function has to enforce.
//
// A file that fails to parse contributes no candidates rather than failing
// the whole scan: mutation discovery is best-effort over whatever source a
// run produced, and one file with a transient syntax problem must not blind
// the check to every candidate in every other file.
func discoverASTMutationCandidates(
	worktree, file string, attribution changeAttribution,
) []astMutationCandidate {
	source, err := os.ReadFile(filepath.Join(worktree, file))
	if err != nil {
		return nil
	}
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, file, source, parser.ParseComments)
	if err != nil {
		return nil
	}
	// The same claim the coverage gate already honors. A branch under a
	// reasoned codeflux:unreachable directive is one no test can drive, and a
	// mutant whose only behavioral divergence lives inside that branch cannot
	// be killed by any test either — rung 145 planted three mutants in the
	// condition of an exempted shutdown-error branch and demanded tests for a
	// state the run had already claimed, with a reviewable reason, cannot
	// occur. One gate honoring the claim and another punishing it is the
	// contradiction; the claim stays reviewer-visible either way.
	exempted := map[string]map[int]bool{}
	markUnreachableDirectives(exempted, file, fileSet, parsed)
	var candidates []astMutationCandidate
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil || function.Name.Name == "main" ||
			function.Name.Name == "init" {
			continue
		}
		ast.Inspect(function.Body, func(node ast.Node) bool {
			binary, ok := node.(*ast.BinaryExpr)
			if !ok {
				return true
			}
			rule, known := operatorMutations[binary.Op]
			if !known {
				return true
			}
			position := fileSet.Position(binary.OpPos)
			if !attribution.TouchesLine(file, position.Line) {
				return true
			}
			equivalentReason := equivalentBoundaryMutation(function.Body, binary)
			if equivalentReason == "" {
				equivalentReason = equivalentComparatorTieMutation(parsed, function, binary)
			}
			if equivalentReason == "" && exempted[file][position.Line] {
				// `exempted` now holds only PROVEN claims -- markUnreachable
				// Directives refuses the rest -- so this says the language
				// establishes the branch cannot run, not that the model said
				// so. The directive is named in the evidence so a reviewer can
				// trace the exemption back to the claim it came from.
				equivalentReason = "the expression sits inside a " +
					unreachableDirective + " branch the language itself makes " +
					"unreachable, so no test can drive the operand state that " +
					"distinguishes the mutant"
			}
			candidates = append(candidates, astMutationCandidate{
				File: file, Function: function.Name.Name,
				Line: position.Line, Offset: position.Offset,
				From: binary.Op, To: rule.To, Why: rule.Why,
				Original: sourceLineAt(source, position.Offset),
				Mutated: mutatedSourceLineAt(
					source, position.Offset, binary.Op.String(), rule.To.String()),
				EquivalentReason: equivalentReason,
			})
			return true
		})
	}
	return candidates
}

func equivalentBoundaryMutation(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	if reason := equivalentMapCapacityHintMutation(body, binary); reason != "" {
		return reason
	}
	if reason := equivalentUnsatisfiableSiblingConjunct(body, binary); reason != "" {
		return reason
	}
	if reason := equivalentBoundaryAssignment(body, binary); reason != "" {
		return reason
	}
	if reason := equivalentMinMaxSelectionReturn(body, binary); reason != "" {
		return reason
	}
	return equivalentTerminalLoopUpdate(body, binary)
}

// equivalentMinMaxSelectionReturn extends the boundary-tie proof
// (equivalentBoundaryAssignment) to the RETURN-based shape of a two-way
// min/max selection (R36-SPINE-013):
//
//	if a < b {
//	    return a
//	}
//	return b
//
// Widening the comparison to <= only changes which branch runs when a == b;
// both branches return the same value at that tie, so no test can observe
// the difference.
//
// The proof is deliberately as narrow as equivalentBoundaryAssignment's: the
// if-branch must be exactly one `return <identifier>`, with a single result,
// immediately followed -- as the very next statement in the SAME block, with
// nothing between them -- by a second `return <identifier>` with a single
// result, and the two identifiers must be exactly the binary's own two
// operands. Anything else stays a live mutant on purpose. In particular this
// is what keeps a resource-limit check from being excused by accident: a
// guard shaped like
//
//	if count > maxAllowed {
//	    return errors.New("limit exceeded")
//	}
//	return nil
//
// fails at the very first requirement -- the returned value inside the
// if-branch is a function call, not a bare identifier equal to one of the
// compared operands -- so it is never recognized as equivalent and remains
// exactly the hard test/review obligation R36-SPINE-013 requires it to stay.
// The same refusal applies to any additional statement in either branch (a
// log call before the return, a second return value, a differently-named
// variable): each is a possible side effect or a value the tie proof cannot
// account for, so the narrower match simply does not fire.
func equivalentMinMaxSelectionReturn(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	if body == nil || binary == nil ||
		!((binary.Op == token.GTR && operatorMutations[binary.Op].To == token.GEQ) ||
			(binary.Op == token.LSS && operatorMutations[binary.Op].To == token.LEQ)) {
		return ""
	}
	left, leftOK := binary.X.(*ast.Ident)
	right, rightOK := binary.Y.(*ast.Ident)
	if !leftOK || !rightOK {
		return ""
	}
	reason := ""
	ast.Inspect(body, func(node ast.Node) bool {
		if reason != "" {
			return false
		}
		block, ok := node.(*ast.BlockStmt)
		if !ok {
			return true
		}
		for index, statement := range block.List {
			branch, ok := statement.(*ast.IfStmt)
			if !ok || branch.Cond != binary {
				continue
			}
			if branch.Else != nil || branch.Body == nil || len(branch.Body.List) != 1 {
				return false
			}
			ifReturn, ok := branch.Body.List[0].(*ast.ReturnStmt)
			if !ok || len(ifReturn.Results) != 1 {
				return false
			}
			ifIdent, ok := ifReturn.Results[0].(*ast.Ident)
			if !ok || index+1 >= len(block.List) {
				return false
			}
			fallthroughReturn, ok := block.List[index+1].(*ast.ReturnStmt)
			if !ok || len(fallthroughReturn.Results) != 1 {
				return false
			}
			fallthroughIdent, ok := fallthroughReturn.Results[0].(*ast.Ident)
			if !ok {
				return false
			}
			if (ifIdent.Name == left.Name && fallthroughIdent.Name == right.Name) ||
				(ifIdent.Name == right.Name && fallthroughIdent.Name == left.Name) {
				reason = "the widened comparison only changes which identical " +
					"tied operand is returned; both branches return the same " +
					"value when the compared operands are equal"
			}
			return false
		}
		return true
	})
	return reason
}

// equivalentMapCapacityHintMutation excludes an arithmetic change that can
// alter only a map's allocation hint. The proof is deliberately narrow: the
// candidate must be len(identifier)+1 used as make(map[K]V, hint), and the
// call must be inside a len(sameIdentifier)>0 guard. The -1 replacement is
// therefore non-negative, and Go map contents and lookup behavior do not
// depend on the implementation's chosen initial allocation.
func equivalentMapCapacityHintMutation(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	if body == nil || binary == nil || binary.Op != token.ADD ||
		operatorMutations[binary.Op].To != token.SUB || !isIntegerLiteral(binary.Y, "1") {
		return ""
	}
	name, ok := lenIdentifier(binary.X)
	if !ok {
		return ""
	}
	usedAsMapHint := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, callOK := node.(*ast.CallExpr)
		if !callOK || len(call.Args) != 2 || call.Args[1] != binary {
			return true
		}
		builtin, builtinOK := call.Fun.(*ast.Ident)
		_, mapOK := call.Args[0].(*ast.MapType)
		if builtinOK && builtin.Name == "make" && mapOK {
			usedAsMapHint = true
			return false
		}
		return true
	})
	if !usedAsMapHint {
		return ""
	}
	guarded := false
	ast.Inspect(body, func(node ast.Node) bool {
		branch, branchOK := node.(*ast.IfStmt)
		if !branchOK || !containsNode(branch.Body, binary) {
			return true
		}
		condition, conditionOK := branch.Cond.(*ast.BinaryExpr)
		if !conditionOK {
			return true
		}
		guardName, guardOK := lenIdentifier(condition.X)
		if condition.Op == token.GTR && guardOK &&
			guardName == name && isIntegerLiteral(condition.Y, "0") {
			guarded = true
			return false
		}
		return true
	})
	if !guarded {
		return ""
	}
	return "the changed expression is only a non-negative initial-capacity hint for a map; map values and lookup behavior do not depend on that hint"
}

func lenIdentifier(expression ast.Expr) (string, bool) {
	call, ok := expression.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return "", false
	}
	builtin, ok := call.Fun.(*ast.Ident)
	argument, argumentOK := call.Args[0].(*ast.Ident)
	returnName := ""
	if argumentOK {
		returnName = argument.Name
	}
	return returnName, ok && builtin.Name == "len" && argumentOK
}

func isIntegerLiteral(expression ast.Expr, value string) bool {
	literal, ok := expression.(*ast.BasicLit)
	return ok && literal.Kind == token.INT && literal.Value == value
}

func containsNode(root ast.Node, wanted ast.Node) bool {
	found := false
	ast.Inspect(root, func(node ast.Node) bool {
		if node == wanted {
			found = true
			return false
		}
		return !found
	})
	return found
}

// equivalentTerminalLoopUpdate excludes the narrow optimization guard exposed
// by Rung 31. After an unsigned-style loop counter is shifted toward zero, an
// inner `if counter > 0` may avoid computing the next local base once the outer
// loop is about to terminate. Mutating it to >= performs only one final write
// to a local value that is never read again; no value-level test can
// distinguish it. The proof requires the guarded assignment to be the loop's
// final statement and its target to be unused after the loop.
func equivalentTerminalLoopUpdate(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	counter, ok := greaterThanZeroIdentifier(binary)
	if !ok || body == nil {
		return ""
	}
	for loopIndex, statement := range body.List {
		loop, ok := statement.(*ast.ForStmt)
		if !ok || loop.Body == nil || len(loop.Body.List) < 2 {
			continue
		}
		outerCounter, outerOK := greaterThanZeroIdentifierFromExpr(loop.Cond)
		if !outerOK || outerCounter != counter {
			continue
		}
		guard, ok := loop.Body.List[len(loop.Body.List)-1].(*ast.IfStmt)
		if !ok || guard.Cond != binary || guard.Body == nil || len(guard.Body.List) != 1 {
			continue
		}
		assignment, ok := guard.Body.List[0].(*ast.AssignStmt)
		if !ok || assignment.Tok != token.ASSIGN || len(assignment.Lhs) != 1 ||
			len(assignment.Rhs) != 1 {
			continue
		}
		target, ok := assignment.Lhs[0].(*ast.Ident)
		if !ok || target.Name == counter {
			continue
		}
		movedTowardZero := false
		for _, prior := range loop.Body.List[:len(loop.Body.List)-1] {
			update, ok := prior.(*ast.AssignStmt)
			if !ok || len(update.Lhs) != 1 {
				continue
			}
			name, ok := update.Lhs[0].(*ast.Ident)
			if !ok || name.Name != counter {
				continue
			}
			switch update.Tok {
			case token.SHR_ASSIGN:
				movedTowardZero = true
			case token.QUO_ASSIGN:
				if len(update.Rhs) == 1 {
					literal, literalOK := update.Rhs[0].(*ast.BasicLit)
					divisor, parseErr := strconv.ParseUint(literalValue(literal), 0, 64)
					movedTowardZero = literalOK && literal.Kind == token.INT &&
						parseErr == nil && divisor > 1
				}
			}
		}
		if !movedTowardZero || identifierUsedInStatements(body.List[loopIndex+1:], target.Name) {
			continue
		}
		return "the added zero branch only rewrites a local value after the loop's final shift, and that value is never observed"
	}
	return ""
}

func literalValue(literal *ast.BasicLit) string {
	if literal == nil {
		return ""
	}
	return literal.Value
}

func greaterThanZeroIdentifier(binary *ast.BinaryExpr) (string, bool) {
	if binary == nil || binary.Op != token.GTR || operatorMutations[binary.Op].To != token.GEQ {
		return "", false
	}
	return identifierComparedToZero(binary.X, binary.Y)
}

func greaterThanZeroIdentifierFromExpr(expression ast.Expr) (string, bool) {
	binary, ok := expression.(*ast.BinaryExpr)
	if !ok || binary.Op != token.GTR {
		return "", false
	}
	return identifierComparedToZero(binary.X, binary.Y)
}

func identifierComparedToZero(left, right ast.Expr) (string, bool) {
	name, ok := left.(*ast.Ident)
	zero, literal := right.(*ast.BasicLit)
	returnName := ""
	if ok {
		returnName = name.Name
	}
	return returnName, ok && literal && zero.Kind == token.INT && zero.Value == "0"
}

func identifierUsedInStatements(statements []ast.Stmt, name string) bool {
	used := false
	for _, statement := range statements {
		ast.Inspect(statement, func(node ast.Node) bool {
			if identifier, ok := node.(*ast.Ident); ok && identifier.Name == name {
				used = true
				return false
			}
			return !used
		})
		if used {
			return true
		}
	}
	return false
}

// equivalentBoundaryAssignment proves the narrow boundary mutation that
// Rung 16 exposed to be observationally identical. For
//
//	if value > maximum { maximum = value }
//
// changing > to >= only enters the body when value == maximum, where the sole
// assignment stores the value already held. The same proof applies to < and
// <=. This deliberately accepts identifiers only and exactly one assignment:
// calls, indexing, additional statements, and compound assignment may carry
// effects, so they remain viable mutants rather than being guessed equivalent.
func equivalentBoundaryAssignment(body *ast.BlockStmt, binary *ast.BinaryExpr) string {
	if body == nil || binary == nil ||
		!((binary.Op == token.GTR && operatorMutations[binary.Op].To == token.GEQ) ||
			(binary.Op == token.LSS && operatorMutations[binary.Op].To == token.LEQ)) {
		return ""
	}
	left, leftOK := binary.X.(*ast.Ident)
	right, rightOK := binary.Y.(*ast.Ident)
	if !leftOK || !rightOK {
		return ""
	}
	reason := ""
	ast.Inspect(body, func(node ast.Node) bool {
		if reason != "" {
			return false
		}
		branch, ok := node.(*ast.IfStmt)
		if !ok || branch.Cond != binary || len(branch.Body.List) != 1 {
			return true
		}
		assignment, ok := branch.Body.List[0].(*ast.AssignStmt)
		if !ok || assignment.Tok != token.ASSIGN ||
			len(assignment.Lhs) != 1 || len(assignment.Rhs) != 1 {
			return false
		}
		assigned, assignedOK := assignment.Lhs[0].(*ast.Ident)
		value, valueOK := assignment.Rhs[0].(*ast.Ident)
		if !assignedOK || !valueOK {
			return false
		}
		if (assigned.Name == left.Name && value.Name == right.Name) ||
			(assigned.Name == right.Name && value.Name == left.Name) {
			reason = "the added equality branch performs only an identity assignment"
		}
		return false
	})
	return reason
}

func sourceLineAt(source []byte, offset int) string {
	if offset < 0 || offset > len(source) {
		return ""
	}
	start := bytes.LastIndexByte(source[:offset], '\n') + 1
	end := len(source)
	if relative := bytes.IndexByte(source[offset:], '\n'); relative >= 0 {
		end = offset + relative
	}
	return strings.TrimSpace(string(source[start:end]))
}

func mutatedSourceLineAt(source []byte, offset int, from, to string) string {
	if offset < 0 || offset+len(from) > len(source) ||
		string(source[offset:offset+len(from)]) != from {
		return ""
	}
	start := bytes.LastIndexByte(source[:offset], '\n') + 1
	end := len(source)
	if relative := bytes.IndexByte(source[offset:], '\n'); relative >= 0 {
		end = offset + relative
	}
	mutated := make([]byte, 0, end-start-len(from)+len(to))
	mutated = append(mutated, source[start:offset]...)
	mutated = append(mutated, to...)
	mutated = append(mutated, source[offset+len(from):end]...)
	return strings.TrimSpace(string(mutated))
}

// sampleMutationCandidatesAcrossAttributedLines picks up to budget candidates
// spread across the full ordered list rather than the first budget of them
// (PIPE-129).
//
// candidates is expected sorted by file and then position, which is what
// makes "spread across" meaningful: taking every len(candidates)/budget'th
// entry visits the start, the middle, and the end of the attributed change
// in roughly equal measure, so the sample — and therefore the score — is not
// an artifact of which file or which line happened to come first. When
// candidates already fits inside the budget, every candidate is used and no
// sampling decision is made at all.
func sampleMutationCandidatesAcrossAttributedLines(
	candidates []astMutationCandidate, budget int,
) []astMutationCandidate {
	if budget <= 0 || len(candidates) <= budget {
		return candidates
	}
	sampled := make([]astMutationCandidate, 0, budget)
	for index := 0; index < budget; index++ {
		sampled = append(sampled, candidates[index*len(candidates)/budget])
	}
	return sampled
}

// mutateAtOffset splices candidate's replacement token into path's current
// content in place of its original token, at the exact byte offset the
// candidate was discovered at, and returns the file's untouched original
// content so the caller can restore it.
//
// It re-reads the file rather than trusting content captured at discovery
// time, and re-checks that the bytes at Offset still spell the expected
// operator, because discovery and mutation are separated by every earlier
// candidate's own write-and-restore cycle; a mismatch means the file changed
// out from under this run and the candidate is refused rather than spliced
// in blind.
func mutateAtOffset(path string, candidate astMutationCandidate) (original, mutated []byte, err error) {
	original, err = os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	from := candidate.From.String()
	to := candidate.To.String()
	end := candidate.Offset + len(from)
	if end > len(original) || string(original[candidate.Offset:end]) != from {
		return nil, nil, fmt.Errorf(
			"offset %d no longer holds %q in %s", candidate.Offset, from, path)
	}
	mutated = make([]byte, 0, len(original)-len(from)+len(to))
	mutated = append(mutated, original[:candidate.Offset]...)
	mutated = append(mutated, []byte(to)...)
	mutated = append(mutated, original[end:]...)
	return original, mutated, nil
}

// checkMutations measures whether the tests can detect a defect in what this
// run changed.
//
// Every other check in the flow asks whether the tests pass. This asks the
// question underneath it: if the code were wrong, would anybody know? A
// suite that passes against deliberately broken code is not evidence of
// anything, and until this ran there was no way to tell that suite apart
// from a good one.
//
// Three defects made the score before PIPE-127/128/129 inflatable for free,
// and each is closed at a different point below:
//
//   - PIPE-127: a mutant that does not compile is discarded before the
//     suite ever runs, via worktreeBuilds, and is counted in neither
//     mutationsApplied nor mutationsCaught. A mutant that never ran proves
//     nothing about the tests, so it is not scored as if it had.
//   - PIPE-128: candidates come only from discoverASTMutationCandidates,
//     which walks the syntax tree rather than the file's bytes, so a
//     candidate can never be a string literal's contents or a comment.
//   - PIPE-129: sampleMutationCandidatesAcrossAttributedLines spreads the
//     bounded number of attempts across the whole ordered candidate list
//     rather than only its first entries.
//
// Mutations are restricted to attribution's changed line ranges (PIPE-114):
// a mutant planted in pre-existing code the run never touched measures
// whether somebody else's tests catch somebody else's defects, which is not
// this run's claim to make and not a score this run can be held to. When
// attribution could not be established, every produced source line is
// eligible, which is the prior whole-file behaviour and the correct
// fail-toward-inclusion default.
// mutationSampleThreshold is the mutation-score pass threshold both
// checkMutations and checkMutationsParallel (PIPE-061) hold their sample to.
const mutationSampleThreshold = 50.0

// maximumMutationSample bounds how many mutations reach the suite, because
// each one that does costs a full test run and the answer stops changing
// shape well before the budget is spent.
const maximumMutationSample = 12

// mutationPreparation is what checkMutations and checkMutationsParallel
// (PIPE-061) share before they diverge on HOW each sampled candidate is
// evaluated -- serially, mutating and restoring the shared worktree in
// place, or in parallel on isolated worktree copies (PIPE-061). Both must
// discover, filter and sample candidates identically and check the same
// unmutated baseline first, or a score computed one way could not be
// trusted to mean the same thing as one computed the other way.
type mutationPreparation struct {
	sample           []astMutationCandidate
	discoveredCount  int
	equivalent       []string
	baselineDuration time.Duration
	suiteBudget      time.Duration
	// early is non-nil when nothing needs to be evaluated at all -- a skip
	// or an infrastructure failure discovered before any mutant would be
	// tried. The caller returns it directly rather than evaluating anything.
	early *stageOutcome
}

// prepareMutationSample discovers this run's mutation candidates, samples
// them, and checks the unmutated baseline once -- identically for the
// serial and the isolated-parallel evaluators.
func (execution *AgentExecution) prepareMutationSample(
	ctx context.Context, worktree string, attribution changeAttribution,
) mutationPreparation {
	// Scanned from attribution's own file set when established, rather than
	// from producedGoFiles directly: producedGoFiles reads `git status`,
	// which only sees uncommitted edits and goes blind the moment a run
	// commits to its own worktree, which would otherwise report nothing
	// worth mutating instead of narrowing correctly (PIPE-111's design
	// caution).
	files, err := attributionOrProducedFiles(worktree, attribution)
	if err != nil {
		early := broke("the produced source could not be read: "+err.Error(), nil)
		return mutationPreparation{early: &early}
	}
	var sources []string
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			sources = append(sources, file)
		}
	}
	if len(sources) == 0 {
		early := skipped("the run produced no source to mutate")
		return mutationPreparation{early: &early}
	}

	var discovered []astMutationCandidate
	for _, file := range sources {
		discovered = append(discovered,
			discoverASTMutationCandidates(worktree, file, attribution)...)
	}
	sort.Slice(discovered, func(first, second int) bool {
		if discovered[first].File != discovered[second].File {
			return discovered[first].File < discovered[second].File
		}
		return discovered[first].Offset < discovered[second].Offset
	})
	var candidates []astMutationCandidate
	equivalent := make([]string, 0)
	for _, candidate := range discovered {
		if candidate.EquivalentReason == "" {
			candidates = append(candidates, candidate)
			continue
		}
		equivalent = append(equivalent, fmt.Sprintf(
			"%s:%d in %s: %s; original `%s`; mutant `%s`",
			candidate.File, candidate.Line, candidate.Function,
			candidate.EquivalentReason, candidate.Original, candidate.Mutated))
	}
	if len(candidates) == 0 {
		if len(equivalent) > 0 {
			early := skippedWith(fmt.Sprintf(
				"all %d discovered mutation(s) were mechanically proven equivalent",
				len(equivalent)), map[string]any{
				"mutations_candidates":            len(discovered),
				"mutations_equivalent_structural": len(equivalent),
				"equivalent_mutants":              equivalent,
				"mutation_policy":                 "ast-operator-sample-v2",
			})
			return mutationPreparation{early: &early}
		}
		var early stageOutcome
		if attribution.Established {
			early = skippedEnvelope(
				"none of this run's changed lines held anything worth mutating",
				pipeline.NewEmptyPopulationSkip(
					"mutation candidates in this run's changed lines",
					"mutation-candidate discovery over the parsed produced source"))
		} else {
			early = skippedEnvelope(
				"the produced source held nothing worth mutating",
				pipeline.NewEmptyPopulationSkip(
					"mutation candidates in the produced source",
					"mutation-candidate discovery over the parsed produced source"))
		}
		return mutationPreparation{early: &early}
	}

	sample := sampleMutationCandidatesAcrossAttributedLines(candidates, maximumMutationSample)
	baselineStarted := time.Now()
	if execution.suiteRejectsWithin(ctx, worktree, mutationSuiteTimeout) {
		early := broke("the unmutated baseline suite failed, so mutation evidence cannot distinguish a planted defect", nil)
		return mutationPreparation{early: &early}
	}
	baselineDuration := time.Since(baselineStarted)
	suiteBudget := adaptiveMutationSuiteTimeout(baselineDuration)

	return mutationPreparation{
		sample: sample, discoveredCount: len(discovered), equivalent: equivalent,
		baselineDuration: baselineDuration, suiteBudget: suiteBudget,
	}
}

// mutationEvaluationTally is what evaluating prep.sample -- serially or in
// parallel on isolated copies -- produced, before it is turned into a
// stageOutcome by aggregateMutationOutcome.
type mutationEvaluationTally struct {
	applied, caught, discardedUncompilable, evaluated int
	survivors                                         []string
	survivorSites                                     []string
}

// Interface (PIPE-163l).
//
// Population: AST operator candidates on the lines change attribution says
// this run wrote, minus the mechanically proven equivalents, sampled to
// maximumMutationSample. Upstream facts: attributionOrProducedFiles, the
// unmutated baseline suite. Outputs, through aggregateMutationOutcome, which
// checkMutationsParallel shares byte-for-byte: held (every viable mutant
// killed), broke (a survivor remains, or the score is below threshold), or a
// skip when nothing reached the suite. Evidence: mutations_sampled,
// mutations_reached_verdict, mutations_unrun, mutations_applied,
// mutations_caught, mutations_discarded_uncompilable, equivalent_mutants,
// score_percent, conclusive_pass, survivors, survivor_sites, and
// domain_specific_mutation_coverage, which names what the operator classes do
// not prove.
//
// Shared invariant: sampled equals reached-a-verdict plus unrun, and
// conclusive_pass says exactly that unrun is zero — agent_decision_telemetry
// grades this stage on those keys, so they must describe one plan. Pinned in
// pipe163a_interface_test.go.
func (execution *AgentExecution) checkMutations(
	ctx context.Context,
	worktree string,
	attribution changeAttribution,
) stageOutcome {
	prep := execution.prepareMutationSample(ctx, worktree, attribution)
	if prep.early != nil {
		return *prep.early
	}

	var tally mutationEvaluationTally
	for _, candidate := range prep.sample {
		tally.evaluated++
		path := filepath.Join(worktree, candidate.File)
		original, mutated, mutateErr := mutateAtOffset(path, candidate)
		if mutateErr != nil {
			continue
		}
		if writeErr := os.WriteFile(path, mutated, 0o600); writeErr != nil {
			continue
		}

		// PIPE-127: build before the suite ever runs. A mutant that does not
		// compile is discarded — never scored as caught, never scored as a
		// survivor — because a build failure is not the tests noticing
		// anything; it is the compiler refusing to hand them a program to
		// run at all.
		if !execution.worktreeBuilds(ctx, worktree) {
			tally.discardedUncompilable++
			if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
				return broke("a mutation could not be undone, so the worktree "+
					"may hold deliberately broken code: "+restoreErr.Error(), nil)
			}
			continue
		}

		tally.applied++
		if execution.suiteRejectsWithin(ctx, worktree, prep.suiteBudget) {
			tally.caught++
		} else {
			tally.survivorSites = append(tally.survivorSites,
				fmt.Sprintf("%s:%d", candidate.File, candidate.Line))
			tally.survivors = append(tally.survivors, fmt.Sprintf(
				"%s:%d in %s: %s; original `%s`; mutant `%s`",
				candidate.File, candidate.Line, candidate.Function, candidate.Why,
				candidate.Original, candidate.Mutated))
		}
		// The file is restored before the next mutation regardless of the
		// outcome. Leaving a mutation in place would ship deliberately
		// broken code, which is the one failure this check must not cause.
		if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
			return broke("a mutation could not be undone, so the worktree "+
				"may hold deliberately broken code: "+restoreErr.Error(), nil)
		}
	}

	return aggregateMutationOutcome(worktree, attribution, prep, tally)
}

// aggregateMutationOutcome turns prep + tally into the one stageOutcome
// shape both checkMutations and checkMutationsParallel (PIPE-061) report,
// byte-identically, regardless of how the sample was evaluated.
func aggregateMutationOutcome(
	worktree string,
	attribution changeAttribution,
	prep mutationPreparation,
	tally mutationEvaluationTally,
) stageOutcome {
	sample := prep.sample
	discoveredCount := prep.discoveredCount
	equivalent := prep.equivalent
	suiteBudget := prep.suiteBudget
	baselineDuration := prep.baselineDuration
	applied, caught := tally.applied, tally.caught
	discardedUncompilable, evaluated := tally.discardedUncompilable, tally.evaluated
	survivors, survivorSites := tally.survivors, tally.survivorSites
	threshold := mutationSampleThreshold

	// PIPE-171-V2: guarded because this divisor is taken before the
	// applied-is-zero branch below, so an empty sample produced NaN — and
	// encoding/json refuses NaN, which loses the whole evidence bundle rather
	// than one key. An empty sample proved nothing, and zero is what "nothing
	// proven" reads as on a percentage.
	lowerBound := 0.0
	if len(sample) > 0 {
		lowerBound = float64(caught) / float64(len(sample)) * 100
	}
	operatorCounts := make(map[string]int)
	mutationClasses := make(map[string]int)
	for _, candidate := range sample {
		operatorCounts[candidate.From.String()+"->"+candidate.To.String()]++
		mutationClasses[mutationClass(candidate.From)]++
	}
	// Counted from the mutants that reached a verdict, not from the ones an
	// evaluator started. Every evaluator increments evaluated at the top of
	// its loop -- the serial one, the fallback, and tallyMutationOutcomes over
	// a fan-out that returns exactly one outcome per sampled candidate -- so
	// evaluated always equals len(sample), which made mutations_unrun
	// structurally zero and conclusive_pass structurally true. A candidate
	// whose splice was refused, whose write failed, or that never got an
	// admission slot proves nothing and was being counted as though it had.
	// A mutant discarded for not compiling did reach a verdict (PIPE-127) and
	// stays on this side of the line.
	reachedVerdict := applied + discardedUncompilable
	conclusivePass := reachedVerdict == len(sample)
	evidenceBase := map[string]any{
		"mutations_candidates":                discoveredCount,
		"mutations_sampled":                   len(sample),
		"mutations_evaluated":                 evaluated,
		"mutations_reached_verdict":           reachedVerdict,
		"mutations_unrun":                     len(sample) - reachedVerdict,
		"mutations_applied":                   applied,
		"mutations_caught":                    caught,
		"mutations_discarded_uncompilable":    discardedUncompilable,
		"mutations_viable":                    applied,
		"mutations_equivalent_structural":     len(equivalent),
		"equivalent_mutants":                  equivalent,
		"operator_counts":                     operatorCounts,
		"mutation_classes":                    mutationClasses,
		"domain_specific_mutation_coverage":   "not-yet-implemented; operator classes do not prove schema, ordering, effect, or dependency semantics",
		"mutation_score_threshold_percent":    threshold,
		"build_timeout_seconds":               int(mutationBuildTimeout.Seconds()),
		"suite_timeout_seconds":               int(suiteBudget.Seconds()),
		"suite_timeout_ceiling_seconds":       int(mutationSuiteTimeout.Seconds()),
		"suite_baseline_milliseconds":         baselineDuration.Milliseconds(),
		"suite_adaptive_timeout_milliseconds": suiteBudget.Milliseconds(),
		"timeout_policy":                      "discard build failures; suite timeout rejects mutant",
		"mutation_policy":                     "ast-operator-sample-v2",
		"conclusive_pass":                     conclusivePass,
		"whole_plan_lower_bound_percent":      lowerBound,
		"attribution_established":             attribution.Established,
	}
	if applied == 0 {
		if discardedUncompilable > 0 {
			// Deliberately NOT an empty-population skip: candidates existed
			// and every one of them failed to build, which is a different
			// fact from having none. It keeps the untyped shape until the
			// operator rules on the mechanism-not-attached category
			// (PIPE-164f), because stamping the empty-population authority on
			// it would be a lie the evidence bundle would then accept.
			return skippedEnvelope(fmt.Sprintf(
				"every sampled mutation (%d) failed to build, so none of them "+
					"ever reached the suite", discardedUncompilable),
				pipeline.StageEvidence{Extra: evidenceBase})
		}
		if attribution.Established {
			skip := pipeline.NewEmptyPopulationSkip(
				"mutation candidates in this run's changed lines",
				"mutation-candidate discovery over the parsed produced source")
			skip.Extra = evidenceBase
			return skippedEnvelope(
				"none of this run's changed lines held anything worth mutating",
				skip)
		}
		skip := pipeline.NewEmptyPopulationSkip(
			"mutation candidates in the produced source",
			"mutation-candidate discovery over the parsed produced source")
		skip.Extra = evidenceBase
		return skippedEnvelope(
			"the produced source held nothing worth mutating", skip)
	}
	score := float64(caught) / float64(applied) * 100
	evidenceBase["score_percent"] = score
	evidenceBase["survivor_sites"] = survivorSites
	evidenceBase["survivors"] = survivors
	evidenceBase["behaviorally_distinct_survivors"] = survivors
	evidenceBase["survivor_policy"] = "mechanically equivalent candidates leave the denominator; remaining viable survivors are behavioral obligations"
	// The score measures breadth, but it cannot erase a known behavioral hole.
	// Mechanically equivalent candidates have already been removed from the
	// denominator above; every remaining survivor is therefore an unresolved
	// behavior obligation and must be killed or separately classified before
	// the implementation is ready for review.
	if score < threshold || len(survivors) > 0 {
		// The threshold is quoted only when it is the thing that was missed.
		// Every applied mutant is either caught or a survivor, so a run can
		// sit above the stated 50% and still fail on a survivor -- and being
		// told "62%; threshold 50%" alongside a failure hands it a number it
		// cannot act on, because reaching that number is not what would pass.
		// What passes is killing or classifying every viable survivor.
		bar := fmt.Sprintf("; threshold %.0f%%", threshold)
		if score >= threshold {
			bar = ""
		}
		detail := fmt.Sprintf(
			"the tests caught %d of %d deliberate defects (%.0f%%%s); "+
				"%d behaviorally distinct candidate(s) remain unresolved: %s",
			caught, applied, score, bar, len(survivors), strings.Join(survivors, "; "))
		// A MUTANT IN AN UNDRIVABLE BRANCH CANNOT BE KILLED, and telling a run
		// to write a test for one is the same impossible ask the coverage gate
		// used to make. Rung 145 met it four runs running: the survivors sit in
		// `server.Shutdown`'s error branch, and `server` is constructed inside
		// the function, so no test can make it fail. Naming the structural
		// block turns "kill this mutant" into "inject the capability first".
		if advice := uncoverableCapabilityAdvice(worktree, survivorSites); advice != "" {
			detail += ". " + advice
			evidenceBase["uncoverable_capability_advice"] = advice
		}
		return brokeEnvelope(detail, pipeline.StageEvidence{Extra: evidenceBase})
	}
	// No survivor clause: this branch is reached only when the survivor list
	// is empty, so it always rendered "0 surviving candidates remain explicit
	// review feedback" -- a sentence about a set the branch has proven empty,
	// in the detail a reviewer reads to weigh the evidence.
	return heldEnvelope(fmt.Sprintf(
		"the tests caught %d of %d viable deliberate defects (%.0f%%), leaving "+
			"no survivor, after %d of %d planned mutation(s) reached a verdict",
		caught, applied, score, reachedVerdict, len(sample)),
		pipeline.StageEvidence{Extra: evidenceBase})
}

func mutationClass(operator token.Token) string {
	switch operator {
	case token.EQL, token.NEQ:
		return "equality-semantics"
	case token.LSS, token.GTR, token.LEQ, token.GEQ:
		return "boundary-semantics"
	case token.ADD, token.MUL:
		return "arithmetic-semantics"
	case token.LAND, token.LOR:
		return "boolean-control-semantics"
	default:
		return "unclassified"
	}
}

func mutationPassIsConclusive(caught, planned int, threshold float64) bool {
	if caught <= 0 || planned <= 0 || threshold <= 0 {
		return false
	}
	return float64(caught)/float64(planned)*100 >= threshold
}

// firstAttributedLine returns the zero-based index of the first line in
// lines that both contains pattern and falls on a line attribution says this
// run changed, in line order — or -1 when no such line exists.
//
// checkMutations no longer calls this: PIPE-128 moved mutant placement to
// discoverASTMutationCandidates, which finds an operator by walking the
// syntax tree rather than by matching text, and so cannot land inside a
// string literal or a comment the way a byte-level scan can. This is kept,
// unchanged, because TestPIPE114_MutationTargetsOnlyAttributedLines exercises
// it directly as the byte-level selection rule it documents, and
// TestPIPE128 (agent_stage_mutation_test.go) calls it again deliberately, to
// show the exact false match the AST replacement does not make.
func firstAttributedLine(
	lines []string, file, pattern string, attribution changeAttribution,
) int {
	for index, line := range lines {
		lineNumber := index + 1
		if !attribution.TouchesLine(file, lineNumber) {
			continue
		}
		if strings.Contains(line, pattern) {
			return index
		}
	}
	return -1
}

// worktreeBuilds reports whether the worktree's module builds as it stands.
//
// Run before the suite (PIPE-127), never after: `go test` would also fail on
// a mutant that does not compile, but by the time it does, the test binary
// build failure and a real test failure look the same to a caller reading
// only an exit code, and today's score conflates them. Checking the build in
// isolation first is what lets checkMutations tell "never ran" apart from
// "ran and survived."
//
// PIPE-131: mediated rather than a direct exec.CommandContext call. This
// runs against a worktree that, moments earlier, checkMutations spliced a
// deliberately broken operator into -- the build itself is trusted (it is
// this package's own fixed argument array), but a mutated build can still
// trigger arbitrary compiler-directive or generated-code paths in a
// repository this run does not control the contents of, and the tests this
// step's sibling runs next are unreviewed repository code by definition.
func (execution *AgentExecution) worktreeBuilds(ctx context.Context, worktree string) bool {
	result, err := execution.runMediatedVerificationCommand(
		ctx, worktree, worktree, "mutation-build",
		[]string{"go", "build", "./..."}, "",
		mutationBuildTimeout, goToolchainEnvironmentNames)
	return err == nil && result.Succeeded
}

// suiteRejects reports whether the repository's tests fail as they stand.
//
// PIPE-131: mediated rather than a direct exec.CommandContext call. This is
// the one call in this file that runs repository test code directly --
// every TestMain, every init, every test function in the module -- against
// a worktree currently holding a deliberately introduced defect, so it gets
// the same minimal, credential-scrubbed environment every mediated
// subprocess gets rather than this coordinator's own full environment.
func (execution *AgentExecution) suiteRejects(
	ctx context.Context,
	worktree string,
) bool {
	return execution.suiteRejectsWithin(ctx, worktree, mutationSuiteTimeout)
}

func (execution *AgentExecution) suiteRejectsWithin(
	ctx context.Context,
	worktree string,
	timeout time.Duration,
) bool {
	// PIPE-126: routed through testselection, but always resolves to the
	// same `./...` command. Mutation's claim is per-defect -- did the tests
	// catch this one planted mutation -- which only needs the packages
	// whose tests can reach the mutated line, but answering that soundly
	// needs a verified reverse-dependency graph this repository does not
	// have yet. An unverified one built to save this stage's suite runs
	// would risk silently dropping the one test that would have caught the
	// planted defect, which is the exact failure mode this ticket exists to
	// prevent. See stage_test_selection.go's file doc comment.
	arguments, _ := wholeSuiteSelection(
		[]string{"test", suiteTimeout, "-count=1", "./..."})
	full := append([]string{"go"}, arguments...)
	result, err := execution.runMediatedVerificationCommand(
		ctx, worktree, worktree, "mutation-suite",
		full, "", timeout, goToolchainEnvironmentNames)
	return err != nil || !result.Succeeded
}
