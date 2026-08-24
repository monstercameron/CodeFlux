package coordinator

import (
	"bytes"
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// FailurePathObligation is one declared failure path this run's atom or
// molecule registration already persisted (PIPE-031): the atom that raises
// it, which of that atom's atomdoc.FailureCase entries it is, and the
// representation the declaration names for it. It is deliberately not a new
// fault ledger of its own -- AUDIT-027's complaint is that a generic
// RunWithFault ledger "never enters production paths"; this type instead
// names what atom registration's semantic-contract step (PIPE-048/PIPE-049,
// semanticFactsForFunction) already wrote to the durable registry.
type FailurePathObligation struct {
	AtomName       string
	CaseID         string
	Trigger        string
	Classification string
	Representation string
}

// FailurePathOutcome is what forcing one declared failure path against the
// produced program's own tests established.
type FailurePathOutcome struct {
	Obligation FailurePathObligation
	// Forceable is false when the declaring atom no longer exists in the
	// produced source, or when no produced test calls it at all. Neither is
	// "the path was not forced" -- both mean forcing it was never possible
	// with what this run produced, which is a different fact and must be
	// reported as such rather than silently counted alongside a genuine
	// pass or a genuine failure.
	Forceable bool
	// ForceableDetail names why, when Forceable is false.
	ForceableDetail string
	// Forced is whether a produced test demonstrably required the
	// declaring call to return a non-nil error -- an "err == nil fails the
	// test" shape, which cannot pass unless the call actually took the
	// failure path, as opposed to a call merely reached or an error merely
	// tolerated.
	Forced bool
	// ObligationHeld is whether the forcing test also establishes what the
	// declaration's Representation names, beyond bare non-nilness. It is
	// only meaningful when Forced is true.
	ObligationHeld bool
	// ObligationDetail names what the declaration required and what the
	// forcing test actually established, when ObligationHeld is false.
	ObligationDetail string
}

// FailurePathInjectionReport is every declared failure path this run's
// contracts raised, together with what forcing each one against the
// produced tests established.
type FailurePathInjectionReport struct {
	Outcomes []FailurePathOutcome
}

// EvaluateFailurePathInjection is PIPE-031's decision function: stage 53,
// "failure-path-injection".
//
// It is a pure decision over an already-assembled report, the same shape
// PIPE-035's EvaluateFaultInjection takes: the evidence-gathering half
// (buildFailurePathInjectionReport, declaredFailurePaths) is a separate,
// independently tested function, so a wrong verdict and a wrong observation
// fail different tests.
//
// The gate is deliberately not "some error came back". A path that cannot be
// forced -- its declaring function is gone, or nothing produced ever calls
// it -- is reported by name as exactly that, never silently counted as
// satisfied. A path that was forced but whose forcing test does not
// establish the declaration's own representation fails by name too: "an
// injected disk error that produces a wrong-but-non-empty error message has
// not satisfied its obligation" is the shape of defect this function exists
// to catch. A program that declares no failure path at all is reported
// skipped, not satisfied -- the same "nothing to fuzz is not a failed fuzz"
// vacuity guard PIPE-010 and PIPE-011 established, applied here to "nothing
// was declared" rather than "nothing was rewritten".
func EvaluateFailurePathInjection(report FailurePathInjectionReport) stageOutcome {
	if len(report.Outcomes) == 0 {
		return skippedEmptyPopulation(
			"this project declares no failure path; there is nothing to force",
			"declared failure paths",
			"read of the project's recorded atom semantic contracts")
	}

	var (
		cannotBeForced []string
		neverForced    []string
		violated       []string
		forced         []string
	)
	for _, outcome := range report.Outcomes {
		label := fmt.Sprintf("%s (%s)", outcome.Obligation.AtomName, outcome.Obligation.CaseID)
		switch {
		case !outcome.Forceable:
			cannotBeForced = append(cannotBeForced, label+": "+outcome.ForceableDetail)
		case !outcome.Forced:
			neverForced = append(neverForced, label+
				": no produced test requires this call to return a non-nil error")
		case !outcome.ObligationHeld:
			violated = append(violated, label+": "+outcome.ObligationDetail)
		default:
			forced = append(forced, label)
		}
	}
	sort.Strings(cannotBeForced)
	sort.Strings(neverForced)
	sort.Strings(violated)
	sort.Strings(forced)

	if len(cannotBeForced) > 0 || len(neverForced) > 0 || len(violated) > 0 {
		var detail strings.Builder
		fmt.Fprintf(&detail, "%d of %d declared failure path(s) were forced and matched their obligation.",
			len(forced), len(report.Outcomes))
		if len(cannotBeForced) > 0 {
			fmt.Fprintf(&detail, " Cannot be forced: %s.", strings.Join(cannotBeForced, "; "))
		}
		if len(neverForced) > 0 {
			fmt.Fprintf(&detail, " Never forced: %s.", strings.Join(neverForced, "; "))
		}
		if len(violated) > 0 {
			fmt.Fprintf(&detail, " Obligation violated: %s.", strings.Join(violated, "; "))
		}
		cause := "failure-path-never-forced"
		switch {
		case len(violated) > 0:
			cause = "failure-path-obligation-violated"
		case len(cannotBeForced) > 0 && len(neverForced) == 0:
			cause = "failure-path-cannot-be-forced"
		}
		return stageOutcome{
			Detail: detail.String(), Cause: cause,
			Evidence: map[string]any{
				"declared":            len(report.Outcomes),
				"forced":              forced,
				"cannot_be_forced":    cannotBeForced,
				"never_forced":        neverForced,
				"obligation_violated": violated,
			},
		}
	}

	return held(fmt.Sprintf(
		"%d of %d declared failure path(s) were forced and matched their obligation: %s",
		len(forced), len(report.Outcomes), strings.Join(forced, "; ")),
		map[string]any{"declared": len(report.Outcomes), "forced": forced})
}

// declaredFailurePaths reads every atomdoc.FailureCase this project's atom
// and molecule registration already persisted through
// RecordAtomSemanticContract, resolved to the produced declaration name that
// carries it via ListAtomImplementationsByProject. It adds no new storage of
// its own -- it is a read over rows PIPE-048/PIPE-049 already write.
func declaredFailurePaths(
	ctx context.Context, repositories *storage.Repositories, projectID domain.ProjectID,
) ([]FailurePathObligation, error) {
	contracts, err := repositories.ListAtomSemanticContractsByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if len(contracts) == 0 {
		return nil, nil
	}
	implementations, err := repositories.ListAtomImplementationsByProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]string, len(implementations))
	for _, implementation := range implementations {
		names[implementation.DocumentationRevisionID.String()] = implementation.DeclarationName
	}

	var obligations []FailurePathObligation
	for _, contract := range contracts {
		name := names[contract.DocumentationRevisionID.String()]
		if name == "" {
			// A semantic contract with no matching implementation row is not
			// attributable to a produced declaration this run can name; it is
			// not this stage's to force.
			continue
		}
		for _, failure := range contract.Contract.Facts.Failures.Recoverable {
			obligations = append(obligations, FailurePathObligation{
				AtomName: name, CaseID: failure.ID, Trigger: failure.Trigger,
				Classification: failure.Classification, Representation: failure.Representation,
			})
		}
		for _, failure := range contract.Contract.Facts.Failures.Unrecoverable {
			obligations = append(obligations, FailurePathObligation{
				AtomName: name, CaseID: failure.ID, Trigger: failure.Trigger,
				Classification: failure.Classification, Representation: failure.Representation,
			})
		}
	}
	return obligations, nil
}

// buildFailurePathInjectionReport turns a set of declared obligations into a
// FailurePathInjectionReport by asking, for each one, whether the produced
// worktree's own tests force it and whether what they force matches the
// declaration.
func buildFailurePathInjectionReport(
	worktree string, obligations []FailurePathObligation,
) (FailurePathInjectionReport, error) {
	if len(obligations) == 0 {
		return FailurePathInjectionReport{}, nil
	}
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return FailurePathInjectionReport{}, fmt.Errorf(
			"the produced source could not be parsed: %w", err)
	}
	declaring := make(map[string]bool, len(functions))
	for _, function := range functions {
		if !function.IsTest {
			declaring[function.Name] = true
		}
	}

	assertions, err := collectFailureForcingAssertions(worktree)
	if err != nil {
		return FailurePathInjectionReport{}, fmt.Errorf(
			"the produced tests could not be parsed: %w", err)
	}

	report := FailurePathInjectionReport{Outcomes: make([]FailurePathOutcome, 0, len(obligations))}
	for _, obligation := range obligations {
		outcome := FailurePathOutcome{Obligation: obligation}
		if !declaring[obligation.AtomName] {
			outcome.ForceableDetail = "the declaring function no longer exists in the produced source"
			report.Outcomes = append(report.Outcomes, outcome)
			continue
		}
		assertion := assertions[obligation.AtomName]
		if assertion == nil || !assertion.Called {
			outcome.ForceableDetail = "no produced test calls " + obligation.AtomName
			report.Outcomes = append(report.Outcomes, outcome)
			continue
		}
		outcome.Forceable = true
		if !assertion.Forced {
			report.Outcomes = append(report.Outcomes, outcome)
			continue
		}
		outcome.Forced = true
		identifier := representationIdentifier(obligation.Representation)
		if identifier == "" || strings.Contains(assertion.ForcingSource, identifier) {
			outcome.ObligationHeld = true
		} else {
			outcome.ObligationDetail = fmt.Sprintf(
				"forced, but the observed test never establishes the declared representation (%s)",
				identifier)
		}
		report.Outcomes = append(report.Outcomes, outcome)
	}
	return report, nil
}

// sentinelIdentifierPattern matches a Go sentinel error name (ErrXxx), the
// one shape a declared Representation can name that a bare non-nil check
// does not already establish.
var sentinelIdentifierPattern = regexp.MustCompile(`\bErr[A-Z][A-Za-z0-9_]*\b`)

// representationIdentifier extracts the sentinel error name a declared
// representation names, when it names one. "non-nil Go error" -- the only
// representation semanticFactsForFunction writes today -- names none, so a
// generic declaration only obligates non-nilness, which forcing alone
// already establishes. A representation that does name a sentinel -- an
// authored contract narrowing what shape the error takes -- must be
// established by the forcing test too, not merely a call to the function
// that produced it once.
func representationIdentifier(representation string) string {
	return sentinelIdentifierPattern.FindString(representation)
}

// failureForcingAssertion is what one produced atom's own tests were found
// to establish about its failure path.
type failureForcingAssertion struct {
	// Called is true when at least one produced test calls this atom, even
	// on the happy path only.
	Called bool
	// Forced is true when at least one produced test requires the call to
	// return a non-nil error to pass.
	Forced bool
	// ForcingSource is the source text of every test function that forces
	// this atom, concatenated, for representationIdentifier's textual
	// obligation check.
	ForcingSource string
}

// collectFailureForcingAssertions walks every produced _test.go file's test
// functions looking for the one shape that proves a failure path was forced
// rather than merely reached: a call assigned to an identifier, guarded by
// "== nil", whose true branch fails the test. That branch can only pass when
// the call actually returned a non-nil error, so a passing test run is
// itself the forcing -- unlike a bare "if err != nil { t.Fatal }" guard,
// which only protects the happy path and proves nothing about failure.
func collectFailureForcingAssertions(worktree string) (map[string]*failureForcingAssertion, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, err
	}
	result := map[string]*failureForcingAssertion{}
	fileSet := token.NewFileSet()
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(
			fileSet, filepath.Join(worktree, file), nil, parser.SkipObjectResolution)
		if parseErr != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil || function.Name == nil {
				continue
			}
			if !strings.HasPrefix(function.Name.Name, "Test") {
				continue
			}
			markFailureForcing(function.Body, functionSourceText(fileSet, function), result)
		}
	}
	return result, nil
}

// markFailureForcing records, into result, every atom one test function
// calls and every atom that test function forces into its failure path.
func markFailureForcing(
	body *ast.BlockStmt, source string, result map[string]*failureForcingAssertion,
) {
	ensure := func(name string) *failureForcingAssertion {
		entry := result[name]
		if entry == nil {
			entry = &failureForcingAssertion{}
			result[name] = entry
		}
		return entry
	}
	// lastCallee tracks, for this one test function, which atom an
	// identifier's value most recently came from -- a flat, single-scope
	// approximation deliberately looser than real block scoping, because the
	// shapes this stage looks for ("x, err := f(...)" followed later by "if
	// err == nil") do not depend on shadowing to be recognised correctly.
	lastCallee := map[string]string{}
	recordAssignment := func(assignment *ast.AssignStmt) {
		for index, right := range assignment.Rhs {
			call, isCall := right.(*ast.CallExpr)
			if !isCall {
				continue
			}
			callee := calledFunctionName(call)
			if callee == "" {
				continue
			}
			ensure(callee).Called = true
			// A single multi-value call ("x, err := f()") has one Rhs entry
			// for possibly several Lhs identifiers; a call-per-identifier
			// assignment ("x := f(); err := g()") has one of each, paired by
			// index. Either way every Lhs identifier reached from this Rhs
			// entry is attributed to this callee.
			if len(assignment.Rhs) == 1 {
				for _, left := range assignment.Lhs {
					if identifier, isIdent := left.(*ast.Ident); isIdent {
						lastCallee[identifier.Name] = callee
					}
				}
				continue
			}
			if index < len(assignment.Lhs) {
				if identifier, isIdent := assignment.Lhs[index].(*ast.Ident); isIdent {
					lastCallee[identifier.Name] = callee
				}
			}
		}
	}
	ast.Inspect(body, func(node ast.Node) bool {
		switch typed := node.(type) {
		case *ast.CallExpr:
			if callee := calledFunctionName(typed); callee != "" {
				ensure(callee).Called = true
			}
		case *ast.AssignStmt:
			recordAssignment(typed)
		case *ast.IfStmt:
			if assignment, isAssign := typed.Init.(*ast.AssignStmt); isAssign {
				recordAssignment(assignment)
			}
			identifier, comparesToNil := nilComparisonAnywhere(typed.Cond)
			if !comparesToNil || !ifBodyFailsTest(typed.Body) {
				return true
			}
			if callee := lastCallee[identifier]; callee != "" {
				entry := ensure(callee)
				entry.Forced = true
				entry.ForcingSource += source
			}
		}
		return true
	})
}

// nilComparisonAnywhere finds an identifier compared to nil anywhere inside
// a test's if-condition, not only as the whole condition. The bare shape
// (`if err == nil { t.Fatal }`) is one idiom; the table-driven idiom Go
// tests actually use — `if (err != nil) != test.err { t.Fatalf }` — buries
// the nil comparison one level down, and a matcher that refuses it fails
// runs for writing exactly the tests the rest of this flow demands
// (rung 2, 2026-08-24: sumIntegers' error rows were declared "never
// forced" while the table test failed on any wrong error behaviour). The
// failing branch requirement (ifBodyFailsTest) is unchanged: whatever the
// comparison's polarity, a test that fails when the error disagrees with
// its fixture is requiring the failure path.
func nilComparisonAnywhere(condition ast.Expr) (string, bool) {
	if identifier, direct := nilComparisonIdentifier(condition); direct {
		return identifier, true
	}
	var found string
	ast.Inspect(condition, func(node ast.Node) bool {
		if found != "" {
			return false
		}
		if expression, isExpr := node.(ast.Expr); isExpr {
			if identifier, ok := nilComparisonIdentifier(expression); ok {
				found = identifier
				return false
			}
		}
		return true
	})
	return found, found != ""
}

// nilComparisonIdentifier reports the identifier compared to nil in an
// "x == nil" condition, in either operand order.
func nilComparisonIdentifier(condition ast.Expr) (string, bool) {
	binary, isBinary := condition.(*ast.BinaryExpr)
	if !isBinary || binary.Op != token.EQL {
		return "", false
	}
	identifier, other := binary.X, binary.Y
	if !isNilIdent(other) {
		identifier, other = binary.Y, binary.X
	}
	if !isNilIdent(other) {
		return "", false
	}
	named, isIdent := identifier.(*ast.Ident)
	if !isIdent {
		return "", false
	}
	return named.Name, true
}

// isNilIdent is declared in agent_adversarial_review.go and reused here.

// testFailureMethodNames are the *testing.T/B/F methods that end a test in
// failure, the discriminating signal that an "== nil" branch is demanding
// failure rather than merely observing it.
var testFailureMethodNames = map[string]bool{
	"Fatal": true, "Fatalf": true, "Error": true, "Errorf": true,
	"FailNow": true, "Fail": true,
}

// ifBodyFailsTest reports whether a block unconditionally fails the test:
// a call to one of testFailureMethodNames, or a bare panic.
func ifBodyFailsTest(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		if selector, isSelector := call.Fun.(*ast.SelectorExpr); isSelector &&
			testFailureMethodNames[selector.Sel.Name] {
			found = true
			return false
		}
		if identifier, isIdent := call.Fun.(*ast.Ident); isIdent && identifier.Name == "panic" {
			found = true
			return false
		}
		return true
	})
	return found
}

// functionSourceText renders a declaration back to source, for the textual
// obligation check representationIdentifier feeds.
func functionSourceText(fileSet *token.FileSet, function *ast.FuncDecl) string {
	var buffer bytes.Buffer
	if err := printer.Fprint(&buffer, fileSet, function); err != nil {
		return function.Name.Name
	}
	return buffer.String()
}
