package pipeline

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// PIPE-167a, the both-directions conformance test.
//
// A registry that only checks itself is a document. This one is checked
// against the source in both directions, because each direction catches a
// different failure:
//
//   - REGISTRY -> SOURCE catches drift. Someone changes caseRoundBackstop from
//     8 to 5 and the registry still says 8, so the table now lies about the
//     harness it claims to describe.
//   - SOURCE -> REGISTRY catches growth. Someone adds a seventeenth bound and
//     nobody registers it, which is how the first sixteen got here.
//
// The scan is over source text rather than over compiled symbols for a
// structural reason: internal/coordinator imports internal/pipeline, so this
// package cannot import it back, and every one of these constants is
// unexported anyway. A check that could only see exported symbols in packages
// below this one would cover almost none of the registry.

// retryBoundCoveredPackages are the package directories the source scan reads,
// relative to the repository root.
//
// internal/codexmodel is included even though the ticket's covered set names
// four packages: the registry carries the codex adapter's zero-retry entry, and
// a registered bound whose source nothing scans is a bound whose drift nothing
// would catch.
var retryBoundCoveredPackages = []string{
	"internal/agent",
	"internal/coordinator",
	"internal/providers",
	"internal/storage",
	"internal/codexmodel",
}

// retryShapedName is the naming heuristic. It is deliberately broad -- a false
// positive costs one exemption line with a reason, and a false negative is an
// unregistered bound, which is the thing this test exists to prevent.
var retryShapedName = regexp.MustCompile(
	`(?i)(retr|restart|backstop|backoff|attempt|refusal|rerun|failure|round|deadlock|reask|resend|redeliver)`)

// resourceShapedName is the resource registry's heuristic (PIPE-171).
//
// It keys on the CONCEPTS the four resource kinds name -- capacity, batch,
// in-flight, shutdown, queue, blob -- rather than on generic words like
// bytes or timeout. That is deliberate and it is a scoping decision worth
// stating: a broader regex would sweep in every payload-size ceiling and
// per-request deadline in these five packages, each of which is currently
// exempted from the RETRY scan on the grounds that it is a size limit and
// not a retry count. Those grounds no longer settle the question now that a
// size limit is representable, so they are follow-up work rather than
// something this pass quietly decides. Recorded in
// boundsRuledOutOfScanScope so the next auditor finds the decision instead
// of re-deriving it.
var resourceShapedName = regexp.MustCompile(
	`(?i)(capacity|batch|inflight|in_flight|shutdown|queued|blob)`)

// resourceBoundExplicitlyScanned names resource bounds whose identifiers
// carry none of the heuristic's concept words.
var resourceBoundExplicitlyScanned = map[string]bool{
	"MaximumTurnReplyBytes":     true,
	"VirtualOutputMaximumBytes": true,
}

// resourceBoundScanExemptions are names the resource heuristic matches that
// are not resource bounds, each with the reason.
var resourceBoundScanExemptions = map[string]string{}

// boundsRuledOutOfScanScope records bounds an operator or a lane ruled are
// NOT registry members, where the scan cannot see them to exempt them.
//
// It is separate from the two scan-exemption maps on purpose. Those hold
// names the scan DOES find and must keep finding -- an entry that stops
// matching fails, so the list cannot outlive the code it excuses. This one
// holds rulings about constants outside the scanned packages, where there is
// nothing to keep finding; putting them in the same map would make every
// entry here a permanent failure.
var boundsRuledOutOfScanScope = map[string]string{
	"failurerationale detector window (64) and period (<=8)": "PIPE-170, " +
		"ruled EXEMPT on the maximumRetrievalMeasurementWindow precedent: a " +
		"window is the SIZE OF A SAMPLE a statistic is computed over, not a " +
		"count of anything repeated after failing and not a quantity of " +
		"resource held. internal/failurerationale is also outside the five " +
		"covered packages, so the scan could not see it either way",
}

// retryBoundExplicitlyScanned names constants the heuristic does not catch but
// that are retry bounds anyway, so the scan sees them.
//
// Empty today and kept because the heuristic is the fragile half: the first
// bound named "rounds" or "passes" or "tries" without any of the heuristic's
// words belongs here rather than silently outside the scan.
var retryBoundExplicitlyScanned = map[string]bool{
	// Bounds on repeated work whose names carry none of the heuristic's words.
	// Both were found by an inventory sweep the heuristic had missed, which is
	// the whole reason this list exists rather than trusting the regex.
	"maximumUnrecognisedLoopErrors": true,
	"maximumUnchangedSuiteAnswers":  true,
}

// retryBoundScanExemptions are names the heuristic matches that are NOT retry
// bounds, each with the reason it is not.
//
// The conformanceExempt pattern: an exemption is a recorded judgement, not a
// mute button, and an exemption for a constant that no longer exists fails
// this test so the list cannot outlive the code it excuses.
var retryBoundScanExemptions = map[string]string{
	"defaultAttemptObserverTimeout": "how long the executor waits for an " +
		"attempt observer to record an outcome; a callback deadline, and " +
		"exceeding it does not cause a retry",
	"MaximumCoRetrievalPairs": "matched on the substring retr inside " +
		"CoRetrieval; it bounds pairwise comparisons in one collision pass " +
		"and refuses rather than retrying when exceeded",
	"DefaultRetrievalTimeout": "a deadline on one retrieval, which bounds how " +
		"long an operation may take rather than how many times it is tried",
	"maximumRetrievalMeasurementWindow": "the size of the measurement window " +
		"recall statistics are computed over, not a count of attempts",
	"maximumAbandonedAttemptRows": "the number of rows one recovery " +
		"transaction reconciles; a batch-scan cap, not attempts a caller makes",
	"maximumProviderEvidencePerAttempt": "bytes of evidence retained per " +
		"attempt; a size ceiling that happens to be scoped per attempt",
	"MinimumPromotionAttemptsBeforeExpiry": "a FLOOR, not a ceiling: it " +
		"requires at least four routes to have been tried before a hypothesis " +
		"may expire. Registering a floor beside a table of ceilings would " +
		"invite exactly the misreading this registry exists to prevent",
	"minimumReservedRounds": "a floor beneath a budget fraction, not a " +
		"ceiling on repetition",
	"minimumPlanningRounds": "a floor keeping the budget partition from " +
		"starving planning, not a ceiling on repetition",
	"absoluteMaximumRounds": "a configuration-validation ceiling: the largest " +
		"round budget an operator may configure, not the bound any loop " +
		"actually runs to",
	"absoluteMaximumIdenticalFailures": "a configuration-validation ceiling " +
		"on a configurable identical-failure limit, not the operative bound",
	"maximumFindingsPerRound": "how many findings are handed to one attempt; " +
		"a batch size, not a count of rounds",
	"ExactReuseFailureInterimReviewTaskCount": "a task count at which a " +
		"reuse experiment takes an interim reading; an experiment stopping " +
		"rule, not a bound on repeating a failed operation",
	"ExactReuseFailureStopTaskCount": "the task count at which the same reuse " +
		"experiment stops; a stopping rule, not a retry ceiling",
	"ExactReuseFailureMinimumReusePercent": "a percentage threshold in that " +
		"experiment's decision, not a count of anything retried",
	"MaximumGateFailureStatementBytes": "a payload size ceiling on a captured " +
		"gate-failure statement, matched only on the word failure",
	"maximumFailureSummaryBytes": "a payload size ceiling on the failure " +
		"summary rendered into a repair prompt, matched only on the word " +
		"failure. It became visible when PIPE-171 taught the evaluator to " +
		"read shift expressions; written 4 << 10, it had been skipped " +
		"silently by a scan that could only evaluate literals and " +
		"durations. Whether it belongs in ResourceBounds is the " +
		"size-ceiling sweep resourceShapedName records as follow-up",
	"absoluteMaximumToolCallsPerRound": "a per-round rate ceiling for " +
		"configuration validation; it bounds width within one round rather " +
		"than how many rounds may happen",
}

// scannedConstant is one const declaration the scan recognised.
type scannedConstant struct {
	Name  string
	Value int64
	// Unit is milliseconds for a duration expression and empty for a plain
	// integer, so the comparison against a registered bound can be exact
	// rather than approximate.
	Unit RetryBoundUnit
	File string
	Line int
}

// TestPIPE167a_TheRegistryIsStructurallySound checks the table against its own
// invariants before either direction of the source comparison, so a malformed
// entry reports as a malformed entry rather than as a phantom mismatch.
func TestPIPE167a_TheRegistryIsStructurallySound(t *testing.T) {
	if len(RetryBounds) == 0 {
		t.Fatal("the retry-bound registry is empty")
	}
	for _, problem := range ValidateRetryBounds(RetryBounds) {
		t.Error(problem)
	}
}

// TestPIPE167a_NothingIsUnboundedOrZeroMeaningInfinite is AGENTS.md's
// no-unbounded-retry rule, made checkable for retries specifically.
//
// Separated from the structural test because it is the invariant the operator
// asked for by name, and a reader looking for "is anything unbounded" should
// find a test called that rather than one assertion inside a validator.
func TestPIPE167a_NothingIsUnboundedOrZeroMeaningInfinite(t *testing.T) {
	for _, bound := range RetryBounds {
		switch {
		case bound.Value < 0:
			t.Errorf("%s is negative (%d): a bound that can never be reached "+
				"is an unbounded loop wearing a ceiling", bound.Name, bound.Value)
		case bound.Value == 0 && !bound.ZeroByDesign:
			t.Errorf("%s is zero without ZeroByDesign, which is "+
				"indistinguishable from unbounded", bound.Name)
		case bound.Value == 0 && bound.ZeroByDesign:
			// The one legal zero. It has to say why in its own rationale,
			// because "zero by design" with no design recorded is the same
			// unfalsifiable claim in a typed field.
			if bound.Justified() {
				continue
			}
			t.Errorf("%s is zero by design but its rationale is arbitrary; a "+
				"deliberate zero must say what makes it deliberate", bound.Name)
		}
	}
}

// TestPIPE167a_EveryRegisteredBoundMatchesItsSourceConstant is the
// registry-to-source direction: drift.
func TestPIPE167a_EveryRegisteredBoundMatchesItsSourceConstant(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanRetryShapedConstants(t, root)

	for _, bound := range RetryBounds {
		if bound.ZeroByDesign {
			// A zero-by-design entry mirrors a method's return value rather
			// than a const declaration, so there is no literal to match. Its
			// pin lives with the adapter (PIPE-165b); what this registry owes
			// is that the source file it names still exists.
			if _, err := os.Stat(filepath.Join(root, bound.SourcePath())); err != nil {
				t.Errorf("%s names source file %s, which cannot be read: %v",
					bound.Name, bound.SourcePath(), err)
			}
			continue
		}
		found, present := scanned[bound.Name]
		if !present {
			t.Errorf("%s is registered from %s but the scan found no such "+
				"constant; either it was renamed or removed, or it moved out "+
				"of the covered packages", bound.Name, bound.Source)
			continue
		}
		if found.Value != bound.Value {
			t.Errorf("%s: the registry says %d and %s:%d says %d. The registry "+
				"is describing a harness that no longer exists",
				bound.Name, bound.Value, found.File, found.Line, found.Value)
		}
		if found.Unit == RetryUnitMilliseconds && bound.Unit != RetryUnitMilliseconds {
			t.Errorf("%s is a duration in source but is registered as %q",
				bound.Name, bound.Unit)
		}
		wantPath := filepath.ToSlash(bound.SourcePath())
		if gotPath := filepath.ToSlash(found.File); gotPath != wantPath {
			t.Errorf("%s is registered at %s but was found at %s",
				bound.Name, wantPath, gotPath)
		}
	}
}

// TestPIPE167a_EveryRetryShapedConstantIsRegistered is the source-to-registry
// direction: growth.
func TestPIPE167a_EveryRetryShapedConstantIsRegistered(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanRetryShapedConstants(t, root)

	names := make([]string, 0, len(scanned))
	for name := range scanned {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if _, exempt := retryBoundScanExemptions[name]; exempt {
			continue
		}
		if _, registered := RetryBoundNamed(name); registered {
			continue
		}
		found := scanned[name]
		t.Errorf("%s:%d declares %s = %d, which is retry-shaped and "+
			"unregistered. Add it to RetryBounds with a rationale, or record "+
			"it in retryBoundScanExemptions with the reason it is not a retry "+
			"bound", found.File, found.Line, name, found.Value)
	}
}

// TestPIPE167a_NoExemptionOutlivesItsConstant keeps the exemption list from
// becoming a graveyard, the same discipline the conformance harness applies to
// its own known-drift table.
func TestPIPE167a_NoExemptionOutlivesItsConstant(t *testing.T) {
	root := repositoryRootForRetryScan(t)
	scanned := scanRetryShapedConstants(t, root)

	names := make([]string, 0, len(retryBoundScanExemptions))
	for name := range retryBoundScanExemptions {
		names = append(names, name)
	}
	sort.Strings(names)

	for _, name := range names {
		if _, present := scanned[name]; !present {
			t.Errorf("%s is recorded as a scan exemption (%q) but the scan no "+
				"longer finds it; delete the exemption", name,
				retryBoundScanExemptions[name])
		}
		if reason := strings.TrimSpace(retryBoundScanExemptions[name]); reason == "" {
			t.Errorf("%s is exempted with no reason, which is a mute button "+
				"rather than a judgement", name)
		}
	}
}

// TestPIPE167a_EveryAskCapDeclaresItsPattern is rule 4: the K7 cross-check.
//
// The five ask backstops are the family the K7 defect was found in, and what
// separates a safe one from a repeat of that bug is entirely what happens past
// the cap. This asserts the registry has an opinion on that for every one of
// them, and reports the split so a reader sees the inconsistency rather than
// having to reconstruct it from five call sites.
func TestPIPE167a_EveryAskCapDeclaresItsPattern(t *testing.T) {
	caps := RetryBoundsOfKind(RetryBoundAskTeachingCap)
	if len(caps) == 0 {
		t.Fatal("no ask caps are registered; the K7 family is the reason this " +
			"kind exists")
	}
	var teaching, debt []string
	for _, bound := range caps {
		switch bound.Pattern {
		case AskCapTeaching:
			teaching = append(teaching, bound.Name)
		case AskCapDebt:
			debt = append(debt, bound.Name)
		default:
			t.Errorf("%s is an ask cap with no declared pattern; whether the "+
				"gate is still named past the cap is the K7 question",
				bound.Name)
		}
	}
	sort.Strings(teaching)
	sort.Strings(debt)
	t.Logf("ask caps by pattern: teaching-cap=%v debt-cap=%v", teaching, debt)
	if len(debt) > 0 {
		t.Logf("REGISTRY INCONSISTENCY, REPORTED-ONLY: %v bound the debt as "+
			"well as the teaching, so past the cap the category goes "+
			"unmentioned while its gate keeps failing. That is the shape K7 "+
			"named and decideCaseRefinement/decideCoverageRefinement were "+
			"repaired to avoid. Converting them is a behaviour change and an "+
			"operator decision, not a PIPE-167a value edit", debt)
	}
}

// repositoryRootForRetryScan walks up from this package to the module root.
func repositoryRootForRetryScan(t *testing.T) string {
	t.Helper()
	directory, err := os.Getwd()
	if err != nil {
		t.Fatalf("working directory: %v", err)
	}
	for depth := 0; depth < 8; depth++ {
		if _, statErr := os.Stat(filepath.Join(directory, "go.mod")); statErr == nil {
			return directory
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	t.Fatal("no go.mod found above this package; the source scan has no root")
	return ""
}

// scanRetryShapedConstants parses every non-test Go file in the covered
// packages and returns the retry-shaped constants it recognises, keyed by name.
//
// Function-local consts are included deliberately: mutationRoundBackstop is
// declared inside outstandingWork, and a scan that only saw package-level
// declarations would have missed one of the five ask caps -- which is exactly
// the kind of gap that let sixteen bounds accumulate unregistered.
func scanRetryShapedConstants(t *testing.T, root string) map[string]scannedConstant {
	return scanBoundConstants(t, root, func(name string) bool {
		return retryShapedName.MatchString(name) ||
			retryBoundExplicitlyScanned[name]
	})
}

// scanResourceShapedConstants is the same pass over the same packages with
// the resource vocabulary's own predicate (PIPE-171).
func scanResourceShapedConstants(t *testing.T, root string) map[string]scannedConstant {
	return scanBoundConstants(t, root, func(name string) bool {
		return resourceShapedName.MatchString(name) ||
			resourceBoundExplicitlyScanned[name]
	})
}

// scanBoundConstants parses every non-test Go file in the covered packages
// and returns the constants whose names the predicate accepts.
func scanBoundConstants(
	t *testing.T, root string, matches func(string) bool,
) map[string]scannedConstant {
	t.Helper()
	found := map[string]scannedConstant{}
	fileSet := token.NewFileSet()

	for _, packageDirectory := range retryBoundCoveredPackages {
		absolute := filepath.Join(root, filepath.FromSlash(packageDirectory))
		entries, err := os.ReadDir(absolute)
		if err != nil {
			t.Fatalf("covered package %s cannot be read: %v", packageDirectory, err)
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".go") ||
				strings.HasSuffix(name, "_test.go") {
				continue
			}
			path := filepath.Join(absolute, name)
			tree, parseErr := parser.ParseFile(fileSet, path, nil, parser.SkipObjectResolution)
			if parseErr != nil {
				// A file mid-edit by another lane is not this test's finding
				// to make; the packages here are shared.
				continue
			}
			relative := packageDirectory + "/" + name
			collectBoundConstants(tree, fileSet, relative, matches, found)
		}
	}
	return found
}

// collectBoundConstants walks one file for const declarations at any depth.
func collectBoundConstants(
	tree *ast.File, fileSet *token.FileSet, relative string,
	matches func(string) bool, found map[string]scannedConstant,
) {
	ast.Inspect(tree, func(node ast.Node) bool {
		declaration, isGenDecl := node.(*ast.GenDecl)
		if !isGenDecl || declaration.Tok != token.CONST {
			return true
		}
		for _, spec := range declaration.Specs {
			valueSpec, isValueSpec := spec.(*ast.ValueSpec)
			if !isValueSpec {
				continue
			}
			for index, identifier := range valueSpec.Names {
				if index >= len(valueSpec.Values) {
					continue
				}
				name := identifier.Name
				if !matches(name) {
					continue
				}
				value, unit, evaluated := evaluateBoundExpression(valueSpec.Values[index])
				if !evaluated {
					continue
				}
				found[name] = scannedConstant{
					Name: name, Value: value, Unit: unit,
					File: relative,
					Line: fileSet.Position(identifier.Pos()).Line,
				}
			}
		}
		return true
	})
}

// millisecondsPerTimeUnit maps time package units onto the registry's one
// duration unit, so a duration bound is comparable to a registered number
// without a second field saying which kind of number it is.
var millisecondsPerTimeUnit = map[string]int64{
	"Millisecond": 1,
	"Second":      1000,
	"Minute":      60 * 1000,
	"Hour":        60 * 60 * 1000,
}

// evaluateBoundExpression reads the small set of expression shapes a bound is
// written in: an integer literal, or "<n> * time.<Unit>".
//
// Anything else -- a shift, an arithmetic expression over other constants, a
// reference to another identifier -- reports not-evaluated and is skipped
// rather than guessed at. A scan that guessed would compare the registry
// against a number it invented.
func evaluateBoundExpression(expression ast.Expr) (int64, RetryBoundUnit, bool) {
	switch typed := expression.(type) {
	case *ast.BasicLit:
		if typed.Kind != token.INT {
			return 0, "", false
		}
		value, err := strconv.ParseInt(typed.Value, 0, 64)
		if err != nil {
			return 0, "", false
		}
		return value, "", true
	case *ast.BinaryExpr:
		// A shift is how a byte ceiling is written: 64 << 10, 16 << 20.
		// Without this the two durable-capture bounds evaluate to nothing
		// and the scan skips them SILENTLY, which is the one failure mode a
		// both-directions check must not have (PIPE-171).
		if typed.Op == token.SHL {
			left, leftOK := integerLiteral(typed.X)
			right, rightOK := integerLiteral(typed.Y)
			if !leftOK || !rightOK || right < 0 || right > 62 {
				return 0, "", false
			}
			return left << uint(right), "", true
		}
		if typed.Op != token.MUL {
			return 0, "", false
		}
		literal, literalFound := binaryOperandInteger(typed)
		unitName, unitFound := binaryOperandTimeUnit(typed)
		if !literalFound || !unitFound {
			return 0, "", false
		}
		perUnit, known := millisecondsPerTimeUnit[unitName]
		if !known {
			return 0, "", false
		}
		return literal * perUnit, RetryUnitMilliseconds, true
	default:
		return 0, "", false
	}
}

// integerLiteral reads one integer literal operand.
func integerLiteral(expression ast.Expr) (int64, bool) {
	literal, isLiteral := expression.(*ast.BasicLit)
	if !isLiteral || literal.Kind != token.INT {
		return 0, false
	}
	value, err := strconv.ParseInt(literal.Value, 0, 64)
	return value, err == nil
}

func binaryOperandInteger(expression *ast.BinaryExpr) (int64, bool) {
	for _, operand := range []ast.Expr{expression.X, expression.Y} {
		literal, isLiteral := operand.(*ast.BasicLit)
		if !isLiteral || literal.Kind != token.INT {
			continue
		}
		value, err := strconv.ParseInt(literal.Value, 0, 64)
		if err == nil {
			return value, true
		}
	}
	return 0, false
}

func binaryOperandTimeUnit(expression *ast.BinaryExpr) (string, bool) {
	for _, operand := range []ast.Expr{expression.X, expression.Y} {
		selector, isSelector := operand.(*ast.SelectorExpr)
		if !isSelector {
			continue
		}
		packageIdentifier, isIdentifier := selector.X.(*ast.Ident)
		if !isIdentifier || packageIdentifier.Name != "time" {
			continue
		}
		return selector.Sel.Name, true
	}
	return "", false
}
