package coordinator

import (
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

	"codeflux.dev/codeflux/internal/pipeline"
)

// outstanding is everything a run still owes, gathered before it is asked for.
//
// The gates used to be asked one at a time, each returning on the first thing
// it found. That is what made them fight: a run told only to add the missing
// cases rewrote its test file and dropped a doc comment, was then told only
// about the doc comment, and lost the cases again. Rung 5 spent six attempts
// oscillating between those two, fixing each in turn and regressing the other,
// and because the two failures alternated neither ever looked like a stall.
//
// Naming everything at once costs nothing — the checks all run anyway — and it
// is the only version where a run can be right about the whole of its work at
// the same time.
type outstanding struct {
	gate    string
	because string
	summary string
	// blockingSummary excludes compatible one-time enrichment. Convergence
	// uses it so clearing registry prose cannot hide correctness debt that did
	// not move; summary remains the complete instruction narration.
	blockingSummary       string
	blockingCategories    int
	blockingCategoryNames []string
	// blockingCategoryDebt is the structured number of unresolved findings in
	// each category. Category names alone cannot distinguish a repair that
	// halves two concrete findings from a sideways edit. Keep this primitive
	// beside the prose so convergence never has to infer progress by parsing an
	// instruction intended for a model.
	blockingCategoryDebt map[string]int
	instruction          string
	// presentedCategoryNames is the bounded compatible slice the next model
	// attempt actually sees. blockingCategoryNames remains the complete
	// monotonicity and routing frontier.
	presentedCategoryNames []string
	// askedForCases records whether this instruction included synthesised
	// cases, so the caller can count the round it has spent.
	askedForCases bool
	// askedForDocumentation records whether this instruction asked for the
	// atom schema, which is asked at most once per run.
	askedForDocumentation bool
	// askedForCoverage records whether this instruction named uncovered lines,
	// so the caller can count the round it has spent.
	askedForCoverage bool
	// coverageFingerprint identifies the normalized uncovered file/line set
	// observed by this pass. It lets the caller bound repeated asks for the
	// same debt without withholding a newly introduced or shrinking set.
	coverageFingerprint string
	// askedForAdversarial records whether this instruction named hostile-input
	// failures, so the caller can count the round it has spent.
	askedForAdversarial bool
	// askedForMutation records whether this instruction named defects the
	// tests did not notice, so the caller can count the round it has spent.
	askedForMutation bool
	// askedForFuzzTarget and askedForFuzzRepair are separate budgets. Creating
	// the executable probe must not consume every chance to act on what that
	// probe subsequently discovers.
	askedForFuzzTarget bool
	askedForFuzzRepair bool
	// askedForProperty records whether this instruction asked for a property
	// test, which is asked at most once per run.
	askedForProperty bool
	// owedCases is how many synthesised cases were still untried when this was
	// computed, so the next round can tell whether the run is closing the gap
	// or standing still. See the case ladder in outstandingWork.
	owedCases int
}

// repairFailureClass says who can act on one failed verifier result. Only a
// candidate defect belongs in a coding-model prompt. An infrastructure
// failure is a coordinator concern, while a blocked result says its own check
// never ran and therefore carries no independent repair authority.
type repairFailureClass string

const (
	repairFailureCandidateDefect repairFailureClass = "candidate-defect"
	repairFailureInfrastructure  repairFailureClass = "infrastructure"
	repairFailureBlocked         repairFailureClass = "blocked"
	repairFailureNotApplicable   repairFailureClass = "not-applicable"
	repairFailureNone            repairFailureClass = "none"
)

// repairFrontierNode is the small typed boundary between verifier findings
// and model feedback. Requires names other findings whose failed result makes
// this node a descendant rather than a root cause.
type repairFrontierNode struct {
	Name     string
	Class    repairFailureClass
	Failed   bool
	Requires []string
}

// candidateDefectRootFrontier returns only actionable failed roots, preserving
// input order. Blocked and infrastructure results never enter a model prompt,
// and an actionable failure is withheld while any transitive actionable
// prerequisite is also failed. Unknown prerequisites are not invented as
// failures: a caller may supply a bounded projection of a larger graph.
func candidateDefectRootFrontier(nodes []repairFrontierNode) []int {
	byName := make(map[string]int, len(nodes))
	duplicate := map[string]bool{}
	for index, node := range nodes {
		if node.Name == "" {
			continue
		}
		if _, exists := byName[node.Name]; exists {
			duplicate[node.Name] = true
			continue
		}
		byName[node.Name] = index
	}

	var roots []int
	for index, node := range nodes {
		if node.Name == "" || duplicate[node.Name] || !node.Failed ||
			node.Class != repairFailureCandidateDefect {
			continue
		}
		visiting := map[string]bool{node.Name: true}
		memo := map[string]bool{}
		var hasFailedAncestor func(string) bool
		hasFailedAncestor = func(name string) bool {
			if result, done := memo[name]; done {
				return result
			}
			ancestorIndex, known := byName[name]
			if !known {
				return false
			}
			// An ambiguous identity or dependency cycle cannot establish that
			// this node is a root. Fail closed and withhold it from the prompt.
			if duplicate[name] || visiting[name] {
				return true
			}
			visiting[name] = true
			defer delete(visiting, name)
			ancestor := nodes[ancestorIndex]
			// Any failed prerequisite makes this result non-root. In particular,
			// an infrastructure prerequisite means the downstream verifier had
			// no sound basis for blaming the candidate.
			if ancestor.Failed {
				memo[name] = true
				return true
			}
			for _, required := range ancestor.Requires {
				if hasFailedAncestor(required) {
					memo[name] = true
					return true
				}
			}
			memo[name] = false
			return false
		}
		blockedByRoot := false
		for _, required := range node.Requires {
			if hasFailedAncestor(required) {
				blockedByRoot = true
				break
			}
		}
		if !blockedByRoot {
			roots = append(roots, index)
		}
	}
	return roots
}

// repairCategoryRequirements projects the dependencies among the categories
// outstandingWork can report together. It deliberately names only real
// prerequisite relationships; unrelated failures remain independent roots.
var repairCategoryStages = map[string]pipeline.Number{
	"contracts":           pipeline.StageContracts,
	"atom-case-synthesis": pipeline.StageAtomCaseSynthesis,
	"atom-property-tests": pipeline.StageAtomPropertyTests,
	"atom-fuzz-target":    pipeline.StageAtomFuzz,
	"atom-fuzz-repair":    pipeline.StageAtomFuzz,
	"atom-fuzz-oracle":    pipeline.StageAtomFuzz,
	"atom-mutation":       pipeline.StageAtomMutation,
	"atom-optimization":   pipeline.StageAtomOptimization,
	"atom-complexity":     pipeline.StageAtomComplexity,
	"path-coverage":       pipeline.StagePathCoverage,
	"global-invariants":   pipeline.StageGlobalInvariants,
	"adversarial":         pipeline.StageAdversarial,
	"anti-patterns":       pipeline.StageAntiPatterns,
}

func candidateRepairCategoryRoots(categories []string) []int {
	nodes := make([]repairFrontierNode, 0, len(categories))
	for _, category := range categories {
		var requires []string
		stage, staged := repairCategoryStages[category]
		if staged {
			for _, possibleAncestor := range categories {
				ancestorStage, known := repairCategoryStages[possibleAncestor]
				if known && ancestorStage != stage &&
					pipelineStageDependsOn(stage, ancestorStage) {
					requires = append(requires, possibleAncestor)
				}
			}
		}
		nodes = append(nodes, repairFrontierNode{
			Name: category, Class: repairFailureCandidateDefect, Failed: true,
			Requires: requires,
		})
	}
	return candidateDefectRootFrontier(nodes)
}

func pipelineStageDependsOn(stage, ancestor pipeline.Number) bool {
	requires := map[pipeline.Number][]pipeline.Number{}
	for _, requirement := range pipeline.Requirements {
		requires[requirement.Stage] = requirement.Requires
	}
	seen := map[pipeline.Number]bool{}
	var visit func(pipeline.Number) bool
	visit = func(candidate pipeline.Number) bool {
		if seen[candidate] {
			return false
		}
		seen[candidate] = true
		for _, dependency := range requires[candidate] {
			if dependency == ancestor || visit(dependency) {
				return true
			}
		}
		return false
	}
	return visit(stage)
}

// any reports whether the run owes anything.
func (work outstanding) any() bool { return work.instruction != "" }

// essentialDocumentationDebt is the docs-only outstanding inventory essential
// mode still owes once the tests pass. It mirrors the atom-documentation
// stage's own scope via undocumentedProducedFunctions, names each declaration
// with its file (the rung-5 lesson: a bare "main" describes two files), and is
// asked at most once — a run told exactly which comments to write and did not
// will not on the second telling either.
func essentialDocumentationDebt(worktree string, documentationRounds int) outstanding {
	if documentationRounds >= 1 {
		return outstanding{}
	}
	missing, _, err := undocumentedProducedFunctions(newProducedFunctionCache(worktree))
	if err != nil || len(missing) == 0 {
		return outstanding{}
	}
	names := make([]string, 0, len(missing))
	for _, function := range missing {
		names = append(names, qualifiedFunctionName(function))
	}
	sort.Strings(names)
	summary := fmt.Sprintf("%d function(s) carry no doc comment", len(names))
	return outstanding{
		gate:                  "atom-documentation",
		because:               "every produced function owes a doc comment on its declaration",
		summary:               summary,
		blockingSummary:       summary,
		blockingCategories:    1,
		blockingCategoryNames: []string{"atom-documentation"},
		blockingCategoryDebt:  map[string]int{"atom-documentation": len(names)},
		instruction: "The tests pass and nothing else is outstanding; one " +
			"mechanical obligation remains. These functions have no doc " +
			"comment: " + strings.Join(names, ", ") + ". Give each one a " +
			"comment on its own declaration, starting with its name, that " +
			"says what it is for, what its arguments mean, what it returns, " +
			"and how it works — the algorithm, not a restatement of the " +
			"signature. Change nothing else.",
		presentedCategoryNames: []string{"atom-documentation"},
		askedForDocumentation:  true,
	}
}

func (work outstanding) presented(category string) bool {
	for _, name := range work.presentedCategoryNames {
		if name == category {
			return true
		}
	}
	return false
}

// semanticFrontierRegression compares proof obligations as a set, not as the
// last gate name. A candidate may replace the checkpoint only when it
// preserves every closed category and makes strict progress on at least one
// frontier dimension. Exact changed-line subset reduction is preferred. A
// candidate may replace uncovered locations without increasing their count
// when it also permanently closes an obligation category; rejecting that
// Pareto improvement made Rung 16 roll back four closed semantic categories
// merely because two newly documented lines replaced two old uncovered lines.
// A sideways coverage-only edit is still rejected, as is any category reopen.
func semanticFrontierRegression(previous, candidate outstanding) []string {
	if !previous.any() {
		if candidate.any() {
			return []string{"a fully closed deterministic frontier was reopened"}
		}
		return nil
	}
	if !candidate.any() {
		return nil
	}
	var reasons []string
	priorCategories := map[string]bool{}
	for _, category := range previous.blockingCategoryNames {
		priorCategories[category] = true
	}
	// The new-declaration lifecycle: adding a function opens its test,
	// contract, and synthesized-case debts in the same round, and no
	// single-round repair can close all three — the contract and doc
	// comment are host-authored a sweep later, the test is the next
	// round's work. Rung 6 (2026-08-24) could never fix its exit-code
	// finding: every attempt introduced the fixing function, the guard
	// read "new obligation category completeness; contracts; untried
	// cases grew" and restored the tree without it, forever. These debts
	// cannot be walked away from — the rung cannot go green while any of
	// them is open — so keeping the work and the debts beats discarding
	// both.
	expansionLifecycle := map[string]bool{
		"completeness": true, "contracts": true, "atom-case-synthesis": true,
		// A repair that adds parsing code creates a decoding boundary, and
		// the fuzz-target ask surfacing for it is the same lifecycle: rung 7
		// (2026-08-24) had its tabular-parser repairs vetoed twice for
		// "new obligation category atom-fuzz-target".
		"atom-fuzz-target": true,
		// New production lines are momentarily uncovered by definition, and
		// their coverage is the NEXT round's work: rung 6's exit-code repair
		// passed the whole suite and was still reverted for "new obligation
		// category path-coverage" — the lines it had just added (2026-08-24,
		// the fourth lifecycle veto of the day). A hard gate no run can
		// finish around keeps the pressure; discarding passing work does not.
		"path-coverage": true,
	}
	disallowedNew := 0
	for _, category := range candidate.blockingCategoryNames {
		if !priorCategories[category] && !expansionLifecycle[category] &&
			!evidenceStrengtheningTransition(previous, candidate, category) {
			disallowedNew++
			reasons = append(reasons, "new obligation category "+category)
		}
	}
	// The count rule fires only when the per-category rule found genuinely
	// disallowed novelty. Category count can only grow through new names,
	// and every new name is judged above with its strengthening escapes; a
	// raw count comparison on top of that re-branded sanctioned growth as
	// regression — rung 144's model closed contracts by writing all three
	// demanded doc blocks plus the fuzz target, the newly examinable work
	// surfaced two downstream categories, "grew from 1 to 3" discarded the
	// lot, and the run rewrote the same compliance forever.
	if candidate.blockingCategories > previous.blockingCategories && disallowedNew > 0 {
		reasons = append(reasons, fmt.Sprintf(
			"blocking categories grew from %d to %d",
			previous.blockingCategories, candidate.blockingCategories))
	}
	// Case growth alone is the same lifecycle: synthesis derives cases from
	// whatever declarations exist, so sanctioned expansion grows the case
	// ledger by construction. It counts as regression only alongside
	// genuinely disallowed novelty.
	if candidate.owedCases > previous.owedCases && disallowedNew > 0 {
		reasons = append(reasons, fmt.Sprintf(
			"untried cases grew from %d to %d", previous.owedCases,
			candidate.owedCases))
	}
	debtReduced := false
	for category, priorDebt := range previous.blockingCategoryDebt {
		candidateDebt, present := candidate.blockingCategoryDebt[category]
		if !present {
			continue
		}
		if candidateDebt > priorDebt {
			reasons = append(reasons, fmt.Sprintf(
				"%s debt grew from %d to %d", category, priorDebt,
				candidateDebt))
		}
		if candidateDebt < priorDebt {
			debtReduced = true
		}
	}
	if previous.coverageFingerprint != "" &&
		!fingerprintSubset(candidate.coverageFingerprint,
			previous.coverageFingerprint) &&
		!((closedObligationCategory(previous, candidate) || debtReduced) &&
			fingerprintCardinality(candidate.coverageFingerprint) <=
				fingerprintCardinality(previous.coverageFingerprint)) {
		reasons = append(reasons,
			"changed-line coverage debt did not shrink as a set")
	}
	return reasons
}

func closedObligationCategory(previous, candidate outstanding) bool {
	prior := stringSet(previous.blockingCategoryNames)
	current := stringSet(candidate.blockingCategoryNames)
	for category := range current {
		if !prior[category] &&
			!evidenceStrengtheningTransition(previous, candidate, category) {
			return false
		}
	}
	closed := false
	for category := range prior {
		if current[category] {
			continue
		}
		// A missing fuzz target did not close when the executable target found
		// a defect; it became stronger evidence. Other categories that vanished
		// in the same candidate really did close and should still authorize a
		// Pareto improvement with line-shifted coverage locations.
		if category == "atom-fuzz-target" && current["atom-fuzz-repair"] {
			continue
		}
		closed = true
	}
	return closed
}

func fingerprintCardinality(fingerprint string) int {
	count := 0
	for _, item := range strings.Split(fingerprint, "\x00") {
		if item != "" {
			count++
		}
	}
	return count
}

// evidenceStrengtheningTransition distinguishes a reopened obligation from a
// verifier becoming executable and discovering a concrete defect. Rolling the
// latter back discards stronger evidence: Rung 13 added its required fuzz
// target, found a reproducible failure, and monotonicity restored the old tree
// solely because "repair" was a new category.
//
// Fuzz repair may replace (not accompany) the prior missing-target obligation.
// Mutation is intentionally deferred until cheaper debt is closed, so its first
// executable result may replace the prior frontier as the sole newly discovered
// category. Other new categories remain regressions; in particular, a fuzz
// failure with no preceding target obligation means an already-green verifier
// was broken by the candidate.
func evidenceStrengtheningTransition(
	previous outstanding,
	candidate outstanding,
	category string,
) bool {
	prior := stringSet(previous.blockingCategoryNames)
	current := stringSet(candidate.blockingCategoryNames)
	switch category {
	case "atom-fuzz-repair":
		return prior["atom-fuzz-target"] && !current["atom-fuzz-target"]
	case "atom-mutation", "molecule-property-tests", "observability":
		// The three asks outstandingWork defers behind len(parts) == 0: each
		// is raised only once every other debt is clear, so its first
		// appearance PROVES the repair closed everything that came before
		// it. Rung 6 (2026-08-24) looped forever on the missing entries
		// here: the model killed both surviving mutants, the deferred
		// observability ask surfaced in the now-empty queue, the guard read
		// "new obligation category observability" as regression, and the
		// restore threw the kills away — progress itself triggered the
		// veto, every cycle.
		for priorCategory := range prior {
			if current[priorCategory] {
				return false
			}
		}
		return len(prior) > 0
	default:
		// Fixing a failed root can make its previously blocked descendant
		// executable. That descendant is stronger evidence, not a regression.
		// Without this rule root-only feedback would restore the broken parent
		// the first time its child honestly ran and found another defect.
		for priorCategory := range prior {
			if !current[priorCategory] &&
				repairCategoryDependsOn(category, priorCategory) {
				return true
			}
		}
		return false
	}
}

func repairCategoryDependsOn(category, ancestor string) bool {
	stage, staged := repairCategoryStages[category]
	ancestorStage, ancestorStaged := repairCategoryStages[ancestor]
	return category != "" && ancestor != "" && staged && ancestorStaged &&
		stage != ancestorStage && pipelineStageDependsOn(stage, ancestorStage)
}

func stringSet(values []string) map[string]bool {
	set := make(map[string]bool, len(values))
	for _, value := range values {
		set[value] = true
	}
	return set
}

func fingerprintSubset(candidate, previous string) bool {
	if candidate == "" {
		return true
	}
	prior := map[string]bool{}
	for _, item := range strings.Split(previous, "\x00") {
		if item != "" {
			prior[item] = true
		}
	}
	for _, item := range strings.Split(candidate, "\x00") {
		if item != "" && !prior[item] {
			return false
		}
	}
	return true
}

func semanticFrontierRegressionInstruction(
	reasons []string, candidateSummary, preservedInstruction string,
) string {
	return "The last repair was rejected because it was non-monotonic: " +
		strings.Join(reasons, "; ") + ". It left this frontier: " +
		candidateSummary +
		"\n\nThe prior verified frontier has been restored. Fix that complete " +
		"preserved obligation set without reopening a green gate or increasing " +
		"the uncovered-location set:\n\n" + preservedInstruction
}

// rejectedSemanticRefinement restores the obligation that still exists on the
// restored checkpoint. The rejected candidate's expanded frontier is negative
// evidence and prompt context, not a new gate: routing it as
// "frontier-regression" used to discard the real convergence history and could
// move a repair from Terra back to Luna immediately after a costly rejection.
func rejectedSemanticRefinement(
	best outstanding,
	candidateSummary string,
	reasons []string,
	restoreNote string,
) outstanding {
	preserved := best
	preserved.instruction = semanticFrontierRegressionInstruction(
		reasons, candidateSummary, best.instruction) + restoreNote
	return preserved
}

// convergenceReason identifies the combined batch, not merely the last check
// that appended to it. Counts and categories changing means the candidate is
// changing; an identical summary means the same locally proven debt remains.
func (work outstanding) convergenceReason() string {
	if work.blockingSummary != "" {
		return work.blockingSummary
	}
	if work.summary != "" {
		return work.summary
	}
	return work.because
}

// convergenceGate prevents the first category's special escalation policy
// from governing a multi-category correctness batch. Completeness alone is
// text a stronger model cannot type better; completeness plus failure
// handling, cases, properties, or coverage is reasoning across interacting
// constraints and may escalate at the configured threshold.
func (work outstanding) convergenceGate() string {
	if work.blockingCategories > 1 {
		return "deterministic-refinement"
	}
	return work.gate
}

// progressFacts is the machine-readable counterpart of the repair prose. It
// retains primitive category facts only; it does not infer semantic distance
// or claim a defect count the underlying checks did not expose.
func (work outstanding) progressFacts() map[string]any {
	categorySet := map[string]bool{}
	add := func(applies bool, name string) {
		if applies {
			categorySet[name] = true
		}
	}
	for _, name := range work.blockingCategoryNames {
		add(true, name)
	}
	add(work.askedForCases, "case-synthesis")
	add(work.askedForDocumentation, "documentation")
	add(work.askedForCoverage, "coverage")
	add(work.askedForAdversarial, "adversarial")
	add(work.askedForMutation, "mutation")
	add(work.askedForFuzzTarget, "fuzz-target")
	add(work.askedForFuzzRepair, "fuzz-repair")
	add(work.askedForProperty, "test-structure")
	if work.gate != "" {
		add(true, work.gate)
	}
	categories := make([]string, 0, len(categorySet))
	for name := range categorySet {
		categories = append(categories, name)
	}
	sort.Strings(categories)
	return map[string]any{
		"repair_categories":    categories,
		"blocking_categories":  work.blockingCategories,
		"owed_cases":           work.owedCases,
		"coverage_fingerprint": work.coverageFingerprint,
	}
}

// fuzzOutcomeNeedsModelRepair distinguishes a stable program finding from an
// executor refusal. Only the former is actionable in an implementation turn;
// the latter remains visible to the final hard gate and must be repaired in
// the pipeline rather than blamed on generated code.
func fuzzOutcomeNeedsModelRepair(outcome stageOutcome) bool {
	result, _ := outcome.Evidence["fuzz_result"].(string)
	return !outcome.Held && !outcome.Skipped && result == "reproducible-finding"
}

func reproducibleFuzzFailureInstruction(detail, oracleIssue string) string {
	if strings.TrimSpace(oracleIssue) != "" {
		return "A Go fuzz target found a replayable assertion failure, but a " +
			"deterministic oracle audit found that the failing assertion adds a " +
			"semantic rule the task did not require: " + oracleIssue + ". This is " +
			"test-oracle debt, not an established production root cause. Keep the " +
			"fuzz target and saved testdata/fuzz input, but replace only the " +
			"unsupported assertion with a property derived from the task and rerun " +
			"the ordinary suite. Do not change production merely to satisfy the " +
			"invented rule.\n\nReproducible finding:\n\n" + detail
	}
	return "A Go fuzz target found a failure and an isolated single-worker " +
		"replay reproduced it. The minimized input is now part of the package's " +
		"testdata/fuzz corpus, so run the ordinary suite to replay it, then fix " +
		"the production root cause. Keep the fuzz target, saved regression input, " +
		"and its assertion intact; do not make the gate pass by deleting or " +
		"weakening evidence.\n\nReproducible finding:\n\n" + detail
}

func unsupportedFuzzOracleInstruction(oracleIssue string) string {
	return "A deterministic oracle audit found a fuzz assertion that adds a " +
		"semantic rule the task did not require: " + oracleIssue + ". Repair the " +
		"test oracle before executing the fuzzer. Keep the fuzz target, replace " +
		"only the unsupported assertion with a property derived from the task, " +
		"and do not change production to satisfy the invented rule."
}

// unsupportedFuzzOracleReason recognizes a narrow, mechanically demonstrable
// oracle overreach: requiring a parsed decimal integer to reproduce the exact
// input spelling. Parsing "00" as zero is valid unless the task separately
// requires canonical numeric text. A reproducible assertion is strong evidence
// that the assertion fired; it is not evidence that the assertion is sound.
func unsupportedFuzzOracleReason(worktree, requirement, detail string) string {
	lowerRequirement := strings.ToLower(requirement)
	for _, authorization := range []string{
		"canonical", "normalized numeric", "normalised numeric", "leading zero",
		"exact numeric spelling", "minimal decimal",
	} {
		if strings.Contains(lowerRequirement, authorization) {
			return ""
		}
	}
	files, err := producedGoFiles(worktree)
	if err != nil {
		return ""
	}
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		tree, parseErr := parser.ParseFile(token.NewFileSet(),
			filepath.Join(worktree, filepath.FromSlash(file)), nil, 0)
		if parseErr != nil {
			continue
		}
		for _, declaration := range tree.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Body == nil ||
				!strings.HasPrefix(function.Name.Name, "Fuzz") ||
				(strings.TrimSpace(detail) != "" &&
					!strings.Contains(strings.ToLower(detail), strings.ToLower(function.Name.Name))) {
				continue
			}
			unsupported := false
			ast.Inspect(function.Body, func(node ast.Node) bool {
				comparison, ok := node.(*ast.BinaryExpr)
				if !ok || (comparison.Op != token.EQL && comparison.Op != token.NEQ) {
					return true
				}
				if canonicalNumericCallComparedToInput(comparison.X, comparison.Y) ||
					canonicalNumericCallComparedToInput(comparison.Y, comparison.X) {
					unsupported = true
					return false
				}
				return true
			})
			if unsupported {
				return "it requires successful decimal parsing to round-trip to the " +
					"identical input text, which rejects equivalent spellings such as leading zeros"
			}
		}
	}
	return ""
}

func canonicalNumericCallComparedToInput(formatted, original ast.Expr) bool {
	input, ok := original.(*ast.Ident)
	if !ok || (input.Name != "input" && input.Name != "text" && input.Name != "encoded") {
		return false
	}
	call, ok := formatted.(*ast.CallExpr)
	if !ok {
		return false
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	base, ok := selector.X.(*ast.Ident)
	if !ok || base.Name != "strconv" {
		return false
	}
	switch selector.Sel.Name {
	case "FormatInt", "FormatUint", "Itoa":
		return true
	default:
		return false
	}
}

// outstandingWork collects every gap that can be described to the next attempt.
//
// Acceptance comes first and dominates the naming, because a program that does
// not do what was asked is wrong in a way that no amount of documentation and
// no number of test cases can compensate for — but the rest is still included,
// since a run rewriting the program anyway may as well carry the other work
// with it rather than regress it.
// propertyRoundBackstop bounds how many times one run is asked for a property
// test.
//
// More than once, because atom-property-tests is a hard gate and a demand
// raised early gets buried. Rung 18 on 2026-08-04 was asked at attempt four,
// spent five more attempts on other gates, was never reminded, and failed the
// run on this two hundred seconds later — having been told in that same message
// that "every one of these is checked again, together, on the next attempt",
// which was true of the checking and false of the asking.
//
// Not unboundedly: a run told three times what a property test is, and given
// the shape wanted in plain Go, will not write one on the fourth telling.
const propertyRoundBackstop = 3

// caseRoundBackstop bounds how many times one run is taught the case ladder.
// Hoisted here from outstandingWork so decideCaseRefinement can read it; its
// rationale stays at the block that applies it.
const caseRoundBackstop = 8
const coverageRoundBackstop = 3
const fuzzRoundBackstop = 2

// coverageRefinement says how the next attempt is told about lines nothing
// executes. It is caseRefinement's shape at stage 25, for the same reason and
// with one difference already present here: a debt set that changed is new
// work and always earns the full instruction, so ordinary progress is never
// silenced. Only the identical uncovered set, three rounds running, reaches
// the cap -- and past it the gate was going unmentioned while continuing to
// fail the rung, which is the bounded-ask/unbounded-gate defect K7 named.
type coverageRefinement uint8

const (
	coverageRefinementNone coverageRefinement = iota
	coverageRefinementInstruct
	coverageRefinementRemind
)

// decideCoverageRefinement bounds the teaching rather than the debt.
func decideCoverageRefinement(
	uncovered int, coverageRounds int, previousFingerprint, currentFingerprint string,
) coverageRefinement {
	if uncovered <= 0 || currentFingerprint == "" {
		return coverageRefinementNone
	}
	if currentFingerprint != previousFingerprint ||
		coverageRefinementAvailable(false, coverageRounds) {
		return coverageRefinementInstruct
	}
	return coverageRefinementRemind
}

// caseRefinement says how the next attempt is told about inputs nothing tries.
type caseRefinement uint8

const (
	caseRefinementNone caseRefinement = iota
	caseRefinementInstruct
	caseRefinementRemind
)

// decideCaseRefinement keeps a bounded ask from becoming silence in front of
// an unbounded gate.
//
// atom-case-synthesis is hard: untried cases fail the rung whether or not
// anything ever mentioned them. The round cap is still right about its own
// risk -- a run that oscillates must not spend its whole ceiling on this one
// category -- but removing the ask entirely reintroduced exactly what the cap
// was added to prevent. Past the cap the debt left the instruction, and with
// no other debt outstanding the attempt loop has nothing to send back at all
// (outstandingWork returns early on an empty part list), so the run declares
// itself finished with the stage still failing. That is the ledger and the
// run disagreeing about one fact, which is the rung-2 defect this constant's
// own comment records as the wrong answer.
//
// So the ask is bounded and the debt is not. Past the cap the gate is named
// and not re-taught: the ladder instruction a run has already been shown
// eight times is replaced by one line saying which gate is still unsatisfied
// and where. The run keeps being told what it still fails, the convergence
// tracker keeps seeing the category, and neither pays for the instruction
// again.
func decideCaseRefinement(owed int, caseRounds int) caseRefinement {
	if owed <= 0 {
		return caseRefinementNone
	}
	if caseRounds < caseRoundBackstop {
		return caseRefinementInstruct
	}
	return caseRefinementRemind
}

type fuzzRefinementDecision uint8

const (
	fuzzRefinementNone fuzzRefinementDecision = iota
	fuzzRefinementCreateTarget
	fuzzRefinementRunTarget
)

// decideFuzzRefinement keeps target-creation and executable-repair allowances
// independent. Rung 45 spent two creation asks and then skipped execution
// entirely when both were represented by one counter.
func decideFuzzRefinement(
	missing []string, targetRounds int, repairRounds int,
) fuzzRefinementDecision {
	if len(missing) > 0 {
		if targetRounds < fuzzRoundBackstop {
			return fuzzRefinementCreateTarget
		}
		return fuzzRefinementNone
	}
	if repairRounds < fuzzRoundBackstop {
		return fuzzRefinementRunTarget
	}
	return fuzzRefinementNone
}

func (execution *AgentExecution) outstandingWork(
	ctx context.Context,
	scope agentScope,
	caseRounds int,
	// documentationRounds is how many times this run has already been asked
	// for the atom schema. It is asked once; see the block that uses it.
	documentationRounds int,
	// coverageRounds is how many times this run has already been shown its
	// current unchanged set of uncovered lines.
	coverageRounds int,
	// coverageFingerprint identifies the set those rounds were spent on.
	coverageFingerprint string,
	// propertyRounds is how many times this run has already been asked for a
	// property test.
	propertyRounds int,
	// adversarialRounds is how many times this run has already been shown the
	// ways it mishandles input nobody intended.
	adversarialRounds int,
	// mutationRounds is how many times this run has already been shown the
	// deliberate defects its tests did not notice.
	mutationRounds int,
	// fuzzTargetRounds is how many times this run has been asked to add a fuzz
	// target. fuzzRepairRounds independently counts reproducible findings.
	fuzzTargetRounds int,
	fuzzRepairRounds int,
	// repairPresentations counts, per category, how many rounds have actually
	// shown it to the model, so band selection can rotate instead of starving
	// everything past the first two in declared order. Nil reads as
	// never-presented for every category.
	repairPresentations map[string]int,
	// testsPassed is whether the run's own suite is actually known to have
	// passed. Three instruction builders used to assert that it had, whether or
	// not anything established it — see validationPreamble.
	testsPassed bool,
) outstanding {
	var work outstanding
	var parts []string
	var summaries []string
	var categoryNames []string
	var partCategories []string
	categoryDebt := map[string]int{}
	// satisfied is what this attempt has already established, carried into the
	// instruction so the next one is told what its edit must not cost. Reaching
	// here at all means the package built: outstandingWork is only asked after
	// the assembly gate held.
	satisfied := []string{"The package compiles."}
	if testsPassed {
		satisfied = append(satisfied, "The project's own test suite passes.")
	}

	// Acceptance is not asked for here. It is checked and sent back on its own
	// before this is reached, because a program that does not do what was asked
	// is wrong in a way no amount of coverage compensates for, and listing it
	// beside three other asks invites a run to treat it as one item of four.
	// It appears below only as an invariant the next attempt must not break.
	if len(parseAcceptanceExamples(scope.requirement)) > 0 {
		satisfied = append(satisfied,
			"The acceptance examples match exactly, byte for byte.")
	}

	// PIPE-149aa, widened after the operator asked for the full inventory: in
	// essential mode, a run whose ESSENTIALS hold owes nothing more. Reaching
	// this function at all means the package built; testsPassed means the
	// project's own suite is green; and the acceptance examples are checked
	// and sent back upstream of here, so a run standing at this line with
	// passing tests has already matched them byte for byte. Every category
	// below -- completeness, contracts, failure-handling, anti-patterns,
	// arithmetic-safety, global-invariants, the atom pipeline, path-coverage,
	// adversarial, fuzz -- is quality polish over a program the rung's own
	// external checks will still judge, and each was one more round the
	// measured runs spent after the transcript was already exact. One early
	// return replaces fourteen per-site guards, so the inventory cannot leak
	// one category at a time.
	if refinementEssentialOnly() && testsPassed {
		// One carve-out from the essential early return: doc comments. The
		// atom-documentation stage runs and records its verdict whatever the
		// refinement mode (demotion is to advisory, never to silence), and a
		// run whose only remaining debt is a missing comment fails its own
		// flow ledger over work that is typing, not reasoning — rung 1 on
		// 2026-08-24 delivered a byte-exact, adversarially robust program and
		// failed the rung on `main`'s absent comment, because this return
		// swallowed the ask along with the fourteen genuinely expensive
		// categories. One bounded round, only when everything else is green,
		// only for the exact declarations the stage itself will judge.
		return essentialDocumentationDebt(scope.worktree, documentationRounds)
	}

	attribution := execution.resolveAttribution(ctx, scope)
	gaps, gapsErr := findCompletenessGaps(
		scope.worktree, execution.settings, attribution)
	if gapsErr == nil && len(gaps.UndocumentedAtoms) > 0 {
		// STRUCTURED FIRST (operator directive 2026-08-24): a missing doc
		// comment is authored as schema-validated JSON and PLACED by the
		// host — rung 4 spent four attempts writing main's comment inside
		// the function body, correct substance in the wrong position every
		// time, and placement is formatting. Once per function per run; the
		// prose ask below remains the fallback.
		if authored := execution.authorDocCommentsStructured(
			ctx, scope, gaps.UndocumentedAtoms); authored > 0 {
			if regaps, reErr := findCompletenessGaps(
				scope.worktree, execution.settings, attribution); reErr == nil {
				gaps = regaps
			}
		}
	}
	if err := gapsErr; err == nil && !gaps.Empty() {
		if work.gate == "" {
			work.gate = "completeness"
			work.because = "the work was not finished"
		}
		parts = append(parts, gaps.Instruction(testsPassed))
		summaries = append(summaries, fmt.Sprintf(
			"%d function(s) have no test, %d have no doc comment, %d are doing "+
				"too much",
			len(gaps.UntestedAtoms), len(gaps.UndocumentedAtoms),
			len(gaps.TangledFunctions)))
		categoryNames = append(categoryNames, "completeness")
		categoryDebt["completeness"] = len(gaps.UntestedAtoms) +
			len(gaps.UndocumentedAtoms) + len(gaps.TangledFunctions)
	} else if err == nil {
		satisfied = append(satisfied,
			"Every function has a test that names it and a doc comment.")
	}

	if outcome := describeContractsWithPlan(scope.worktree, scope.compiledPlan); !outcome.Held && !outcome.Skipped {
		// STRUCTURED FIRST (operator directive 2026-08-24): missing contracts
		// are authored as schema-validated JSON and rendered to the exact
		// comment bytes by the host, instead of spending coding-loop rounds
		// on byte-exact comment formatting through apply-patch. Once per
		// function per run; anything the structured path could not land
		// falls through to the prose ask exactly as before.
		if missingNames, _ := outcome.Evidence["required_undeclared"].([]string); len(missingNames) > 0 {
			if authored := execution.authorContractsStructured(
				ctx, scope, missingNames); authored > 0 {
				outcome = describeContractsWithPlan(scope.worktree, scope.compiledPlan)
			}
		}
		if !outcome.Held && !outcome.Skipped {
			if work.gate == "" {
				work.gate = "contracts"
				work.because = "source-declared semantic contracts are missing or contradicted"
			}
			parts = append(parts, contractRepairInstruction(outcome, testsPassed))
			summaries = append(summaries, outcome.Detail)
			categoryNames = append(categoryNames, "contracts")
			categoryDebt["contracts"] = 1
		}
	}

	// Failure handling that syntax can prove is deterministic debt, not a
	// critic opinion. Keeping it only in the later review lets a run spend its
	// attempt budget on coverage/documentation and reach the last-attempt guard
	// without ever checking whether main exits successfully after a failure.
	if instruction, count := mechanicalFailureHandlingDebt(
		scope.worktree, testsPassed,
	); count > 0 {
		if work.gate == "" {
			work.gate = "failure-handling"
			work.because = "a failure can disappear or report success"
		}
		parts = append(parts, instruction)
		summaries = append(summaries, fmt.Sprintf(
			"%d mechanically proven failure-handling defect(s)", count))
		categoryNames = append(categoryNames, "failure-handling")
		categoryDebt["failure-handling"] = count
	}

	// Anti-patterns are a hard final gate, so their attributed deterministic
	// findings must be actionable before the model loop closes. Rung 30 reached
	// finalization with a diagnostic-write discard that no prior attempt had
	// ever been shown; a gate first revealed after the last repair is only an
	// accusation, not a verification workflow.
	if outcome := checkAntiPatterns(scope.worktree, attribution); !outcome.Held &&
		!outcome.Skipped {
		count, _ := outcome.Evidence["count"].(int)
		if count < 1 {
			count = 1
		}
		if work.gate == "" {
			work.gate = "anti-patterns"
			work.because = "a deterministic source defect remains"
		}
		parts = append(parts, antiPatternRepairInstruction(outcome, testsPassed))
		summaries = append(summaries, outcome.Detail)
		categoryNames = append(categoryNames, "anti-patterns")
		categoryDebt["anti-patterns"] = count
	}

	if hazards, err := uncheckedIntegerAccumulations(scope.worktree); err == nil && len(hazards) > 0 {
		if work.gate == "" {
			work.gate = "arithmetic-safety"
			work.because = "numeric accumulation can silently overflow"
		}
		parts = append(parts, arithmeticSafetyInstruction(hazards, testsPassed))
		summaries = append(summaries, fmt.Sprintf(
			"%d unchecked signed-integer accumulation(s)", len(hazards)))
		categoryNames = append(categoryNames, "arithmetic-safety")
		categoryDebt["arithmetic-safety"] = len(hazards)
	} else if err == nil {
		satisfied = append(satisfied,
			"No mechanically visible signed-integer accumulation remains unchecked.")
	}

	if purity, err := inspectRequiredPurePackages(
		scope.worktree, scope.requirement,
	); err == nil && purity.required > 0 && !purity.held() {
		if work.gate == "" {
			work.gate = "global-invariants"
			work.because = "the required pure-package boundary does not hold"
		}
		parts = append(parts, purePackageInstruction(purity))
		summaries = append(summaries, fmt.Sprintf(
			"%d of %d required pure package(s) exist",
			len(purity.pure), purity.required))
		categoryNames = append(categoryNames, "global-invariants")
		categoryDebt["global-invariants"] = purity.required - len(purity.pure)
	} else if err == nil && purity.required > 0 {
		satisfied = append(satisfied, fmt.Sprintf(
			"At least %d non-command package(s) reach nothing outside themselves.",
			purity.required))
	}

	// The case ladder is bounded by the run's own attempt budget, not by a
	// round count of its own.
	//
	// It used to stop after two rounds, on the reasoning that every input is
	// derived from a signature so the ask could never end. That was right
	// about the risk and wrong about the remedy: the run then declared itself
	// complete with the case stage still failing, which is the ledger and the
	// run disagreeing about the same fact. Observed on ladder rung 2, where
	// three cases stayed untried and the run finished anyway.
	//
	// Bounding it by whether the debt is still falling was the next wrong
	// answer, and it was wrong in an instructive way: a run that plateaus is
	// exactly the run the model ladder exists for, and refusing to ask again
	// meant the escalation that would have brought a stronger model was never
	// reached. The ask now continues while the run has attempts left, and the
	// convergence tracker decides whether to escalate, decompose, or stop —
	// one mechanism for "this is not getting anywhere" instead of two that
	// disagree.
	//
	// The backstop is a cap on rounds rather than on progress, so a run that
	// oscillates cannot spend its whole ceiling here alone. It caps the
	// teaching, not the debt: see decideCaseRefinement, which keeps naming the
	// gate past the cap so a bounded ask cannot leave an unbounded hard gate
	// unmentioned. The constant itself now sits beside the other backstops.
	if owed, err := untriedCases(scope.worktree); err == nil && len(owed) == 0 {
		satisfied = append(satisfied,
			"Every input case derived from a signature is tried by a test.")
	} else if err == nil && len(owed) > 0 {
		owedNow := 0
		for _, cases := range owed {
			owedNow += len(cases)
		}
		if decision := decideCaseRefinement(
			owedNow, caseRounds); decision != caseRefinementNone {
			if work.gate == "" {
				work.gate = "atom-case-synthesis"
				work.because = "inputs it was meant to try were never tried"
			}
			if decision == caseRefinementInstruct {
				parts = append(parts, untriedCaseInstruction(owed, testsPassed))
			} else {
				parts = append(parts, untriedCaseReminder(owed))
			}
			summaries = append(summaries, fmt.Sprintf(
				"%d function(s) have inputs nothing tries", len(owed)))
			categoryNames = append(categoryNames, "atom-case-synthesis")
			categoryDebt["atom-case-synthesis"] = owedNow
			work.askedForCases = true
		}
		work.owedCases = owedNow
	}

	// Atoms nobody can register are atoms nobody can reuse.
	//
	// Registration refuses a declaration with no //codeflux:atom schema
	// comment, and nothing asked for one, so the registry stayed empty and the
	// recall stage searched an empty project on every run of this session.
	// That is the compounding-effort thesis unstarted rather than unproven: a
	// run cannot reuse what no run ever registered.
	//
	// Asked last, and only for leaf functions, because it is the most
	// expensive instruction in the set — nineteen fields per atom — and a run
	// still failing to compile has more urgent problems than being findable.
	// A property over a set of inputs, while there are still attempts to add
	// one.
	//
	// This was measured only after the loop. Ladder rung 6 ended on
	// "atom-property-tests failed" having never once been asked for a property
	// test: the gate was hard, the run had attempts left, and nothing told it.
	// That is the same late-gate defect path coverage had, in a second place.
	//
	// Bounded like the coverage ladder rather than asked exactly once.
	//
	// Once was the rule, on the reasoning that a run told this precisely and
	// not doing it will not do it on the third telling. That holds when the
	// tellings are consecutive. It does not hold when the demand is raised and
	// then buried: rung 18 on 2026-08-04 was asked at attempt four, spent
	// attempts five through nine on integration-tests, path-coverage and
	// atom-documentation, was never reminded, and failed the run on this gate
	// two hundred seconds later. The instruction it had been given says "every
	// one of these is checked again, together, on the next attempt" — which is
	// true of the checking and was not true of the asking.
	//
	// Still bounded, and still only when nothing else is outstanding, so it
	// cannot crowd out work that has to happen first.
	// Asked alongside whatever else is outstanding, for the same reason the
	// hostile-input probe is.
	//
	// It waited for nothing else to be outstanding, which is right for a
	// refinement and wrong for a hard gate: a run that never states a property
	// fails the rung whatever else is true of it. Deferring it meant it could
	// go unasked entirely. Rung 19 on 2026-08-04 spent six sendbacks on other
	// gates, was never once told about this, and then failed on it with a
	// program that built, ran, printed exactly what was asked and survived
	// every hostile input.
	//
	// Still bounded, and the instruction says whether the tests currently pass,
	// because being asked for a property while the build is broken should read
	// as the second job it is.
	if propertyRounds < propertyRoundBackstop {
		if outcome := checkPropertyTests(scope.worktree); !outcome.Held &&
			!outcome.Skipped {
			if work.gate == "" {
				work.gate = "atom-property-tests"
				work.because = "nothing states a property over a set of inputs"
			}
			work.askedForProperty = true
			parts = append(parts,
				propertyTestInstruction(outcome.Detail, testsPassed))
			summaries = append(summaries,
				"no test states a property over a set of inputs")
			categoryNames = append(categoryNames, "atom-property-tests")
			categoryDebt["atom-property-tests"] = 1
		} else if outcome.Held {
			satisfied = append(satisfied,
				"At least one test examines a set of inputs rather than one "+
					"example.")
		}
	}

	// Performance is shaped before finalization. The final complexity stage
	// executes the benchmarks; this cheap preflight makes sure the model is
	// told to create the evidence while it can still act on the request.
	if hotspots, hotspotErr := performanceHotspots(scope.worktree, attribution); hotspotErr == nil && len(hotspots) > 0 {
		if work.gate == "" {
			work.gate = "atom-optimization"
			work.because = "avoidable work remains inside a hot loop"
		}
		parts = append(parts, performanceHotspotInstruction(hotspots, testsPassed))
		summaries = append(summaries, fmt.Sprintf(
			"%d mechanically demonstrated avoidable hot-loop cost(s)", len(hotspots)))
		categoryNames = append(categoryNames, "atom-optimization")
		categoryDebt["atom-optimization"] = len(hotspots)
	}
	if missing, benchmarkErr := missingPerformanceBenchmarkRequirements(scope.worktree, attribution); benchmarkErr == nil && len(missing) > 0 {
		if work.gate == "" {
			work.gate = "atom-complexity"
			work.because = "scalable code has no bounded growth measurement"
		}
		parts = append(parts, performanceBenchmarkInstruction(missing, testsPassed))
		summaries = append(summaries, fmt.Sprintf(
			"%d scalable core function(s) have no multi-size benchmark", len(missing)))
		categoryNames = append(categoryNames, "atom-complexity")
		categoryDebt["atom-complexity"] = len(missing)
	}

	// Uncovered changed lines, while there are still attempts to fix them.
	//
	// This was measured only after the loop, in examineStructure, so a run
	// converged, finished, and was then told that five of its thirty-nine
	// changed lines are executed by nothing. Rung 2 did exactly that. A
	// repairable failure discovered during finalisation is the one shape of
	// failure the refinement loop exists to prevent, and it had no way of
	// knowing: nothing asked.
	//
	// Bounded like the case ladder, and for the same reason. Coverage of
	// generated code has a floor below which the remaining lines are error
	// branches nothing can reach without contorting the program, and a run that
	// has spent three rounds on it is not going to find the fourth.
	//
	// This joins the deterministic batch even when another local check already
	// contributed debt. Withholding it behind len(parts) == 0 serialized
	// coverage after completeness, cases, properties, hostile input, and fuzz:
	// the model repaired code first and only learned in a later attempt which
	// changed branches needed tests. Named uncovered lines are compatible with
	// those asks and let one edit repair behavior and its evidence together.
	uncovered, refutedClaims, coverageHeld := uncoveredChangedLines(ctx, scope.worktree, attribution)
	if refutedClaims != "" {
		if work.gate == "" {
			work.gate = "path-coverage"
			work.because = "an unreachable claim is disproved by the run's own tests"
		}
		parts = append(parts, refutedClaims)
		summaries = append(summaries, "a //codeflux:unreachable claim is disproved")
		categoryNames = append(categoryNames, "unreachable-claims")
		categoryDebt["unreachable-claims"] = 1
	}
	// Identity is the line's content, not its number, so an insertion above
	// an uncovered line — a demanded doc comment most of all — does not
	// change what the debt IS and cannot read as a regression.
	coverageIdentities := coverageDebtIdentity(scope.worktree, uncovered)
	work.coverageFingerprint = coverageDebtFingerprint(coverageIdentities)
	if decision := decideCoverageRefinement(
		len(uncovered), coverageRounds, coverageFingerprint,
		work.coverageFingerprint,
	); decision != coverageRefinementNone {
		work.gate = "path-coverage"
		work.because = "some of what it wrote is executed by nothing"
		work.askedForCoverage = true
		if decision == coverageRefinementInstruct {
			parts = append(parts, uncoveredLineInstruction(uncovered))
		} else {
			parts = append(parts, uncoveredLineReminder(uncovered))
		}
		summaries = append(summaries, fmt.Sprintf(
			"%d changed line(s) no test executes", len(uncovered)))
		categoryNames = append(categoryNames, "path-coverage")
		categoryDebt["path-coverage"] = len(uncovered)
	} else if len(uncovered) == 0 && coverageHeld {
		// Asserted only when the gate held. A failed gate with nothing
		// itemized used to land here and tell every attempt the invariant
		// was already true.
		satisfied = append(satisfied,
			"Every line this run wrote is executed by a test.")
	}

	// Hostile input, while there are still attempts to answer it.
	//
	// The probe runs every produced command against input nobody intended, and
	// it is a hard gate: a program that accepts nothing at all and exits zero
	// fails the rung. It was measured only after the loop, in
	// examineStructure, so a run converged, finished, and was then failed for
	// something it was never asked about.
	//
	// Ladder rung 4 on 2026-08-03 lost every pass to this. The stage failed at
	// 254 seconds with "given nothing at all: accepted it, printed nothing, and
	// exited zero"; the last send-back had happened at 250 seconds, for
	// something else. Six attempts, none of them told.
	//
	// Rechecked after every changed attempt. A fixed round backstop used to
	// make this unrepairable when a later coverage, review, or documentation
	// edit regressed behavior that had already held. The convergence tracker
	// and overall attempt ceiling bound repeated failures instead.
	// Asked alongside whatever else is outstanding, not after it.
	//
	// The neighbouring checks defer themselves behind len(parts) == 0 because
	// they are refinements: a run with a broken build does not need to hear
	// about an untried empty slice yet. This one is not a refinement. It is a
	// hard gate, and a program that accepts input nobody intended and exits
	// zero fails the rung whatever else is true of it.
	//
	// Deferring it meant it was never reached: rung 4 on 2026-08-03 always had
	// something softer outstanding — completeness, then property tests — so
	// the probe went unasked for six attempts and then failed the run at 203
	// seconds for a defect nothing had ever mentioned.
	if shouldAskForAdversarialRepair(adversarialRounds) {
		if findings, probed, probeErr := execution.probeProducedCommands(
			ctx, scope.worktree,
		); probeErr == nil && probed > 0 && len(findings) > 0 {
			if work.gate == "" {
				work.gate = "adversarial"
				work.because = "it mishandles input nobody intended"
			}
			work.askedForAdversarial = true
			parts = append(parts, hostileInputInstruction(findings, testsPassed))
			summaries = append(summaries, fmt.Sprintf(
				"%d way(s) it mishandles unintended input", len(findings)))
			categoryNames = append(categoryNames, "adversarial")
			categoryDebt["adversarial"] = len(findings)
		} else if probeErr == nil && probed > 0 {
			satisfied = append(satisfied,
				"Every produced command survives input nobody intended.")
		}
	}

	// A decoding boundary with nothing fuzzing it, or a target with a
	// reproducible finding, while attempts remain.
	//
	// atom-fuzz is a hard gate and it was measured only after the loop, so a
	// run was failed for a fuzz target nobody had asked it to write. Ladder
	// rung 6 on 2026-08-03 ended on "1 decoding boundary(ies) were produced and
	// no fuzz target was written for any of them", first said at 159 seconds
	// with the last send-back at 93.
	//
	// Asked alongside the rest rather than deferred, because the question here
	// is only whether a FuzzXxx function exists — a scan of the produced
	// sources. The expensive part of that stage, running the fuzzer, is reached
	// only once a target exists, and this asks before there is one.
	// Rung 44 exposed the other half: once the target existed, executable fuzz
	// feedback was still deferred until after the final model attempt. The
	// check below now supplies that feedback during refinement; the final hard
	// gate still reruns it independently before delivery.
	missing := boundariesWithoutFuzzTargets(scope.worktree)
	oracleIssue := ""
	if len(missing) == 0 {
		oracleIssue = unsupportedFuzzOracleReason(
			scope.worktree, scope.requirement, "")
	}
	if oracleIssue != "" {
		if work.gate == "" {
			work.gate = "atom-fuzz"
			work.because = "a fuzz target contains an unsupported oracle"
		}
		work.askedForFuzzRepair = true
		parts = append(parts, unsupportedFuzzOracleInstruction(oracleIssue))
		summaries = append(summaries, "a fuzz target contains an unsupported oracle")
		categoryNames = append(categoryNames, "atom-fuzz-oracle")
		categoryDebt["atom-fuzz-oracle"] = 1
	} else {
		switch decideFuzzRefinement(missing, fuzzTargetRounds, fuzzRepairRounds) {
		case fuzzRefinementCreateTarget:
			work.gate = "atom-fuzz"
			work.because = "a decoding boundary has nothing fuzzing it"
			work.askedForFuzzTarget = true
			parts = append(parts, fuzzTargetInstruction(missing, testsPassed))
			summaries = append(summaries, fmt.Sprintf(
				"%d decoding boundary(ies) with no fuzz target", len(missing)))
			categoryNames = append(categoryNames, "atom-fuzz-target")
			categoryDebt["atom-fuzz-target"] = len(missing)
		case fuzzRefinementRunTarget:
			outcome := checkFuzzingWithRunner(
				ctx, scope.worktree, execution.mediatedVerificationStageRunner)
			if fuzzOutcomeNeedsModelRepair(outcome) {
				if work.gate == "" {
					work.gate = "atom-fuzz"
					work.because = "a fuzz target found a reproducible defect"
				}
				work.askedForFuzzRepair = true
				oracleIssue := unsupportedFuzzOracleReason(
					scope.worktree, scope.requirement, outcome.Detail)
				parts = append(parts,
					reproducibleFuzzFailureInstruction(outcome.Detail, oracleIssue))
				summaries = append(summaries,
					"a fuzz target found a reproducible defect")
				categoryNames = append(categoryNames, "atom-fuzz-repair")
				categoryDebt["atom-fuzz-repair"] = 1
			} else if outcome.Held {
				satisfied = append(satisfied,
					"Every produced fuzz target completed without a reproducible finding.")
			}
		}
	}

	// Tests that cannot detect a defect, once everything else holds.
	//
	// The mutation stage plants deliberate defects and asks whether the suite
	// notices. It is a hard gate — a suite that catches three of eight fails
	// the rung — and like the hostile-input probe it was measured only after
	// the loop, so a run was failed for a suite nobody had told it was weak.
	// Ladder rung 4 on 2026-08-03: "the tests caught 3 of 8 deliberate defects
	// (43%)", first mentioned at 237 seconds, with the last send-back at 141.
	//
	// Deferred behind everything else, unlike the probe, and for a reason the
	// probe does not share: this costs a whole suite execution per planted
	// defect, ten seconds where the probe costs one. A run with a broken build
	// or an untried empty slice has cheaper things to fix first, and the
	// measurement would be answering a question about a suite that is about to
	// change anyway.
	// Three, not two (2026-08-24): the two-round bound assumed every round
	// is a telling, and under codex weather a presented round whose attempt
	// dies on transport is not one — rung 2's resume spent its whole
	// mutation budget on rounds the model never completed and then failed
	// the rung on survivors it was still capable of killing.
	const mutationRoundBackstop = 3
	if len(parts) == 0 && mutationRounds < mutationRoundBackstop {
		outcome := execution.checkMutations(ctx, scope.worktree, attribution)
		if survivors, present := outcome.Evidence["survivors"].([]string); present &&
			!outcome.Held && len(survivors) > 0 {
			work.gate = "atom-mutation"
			work.because = "its tests cannot detect a defect"
			work.askedForMutation = true
			parts = append(parts, survivingDefectInstruction(survivors, testsPassed))
			summaries = append(summaries, fmt.Sprintf(
				"%d deliberate defect(s) its tests did not notice", len(survivors)))
			categoryNames = append(categoryNames, "atom-mutation")
			categoryDebt["atom-mutation"] = len(survivors)
		} else if outcome.Held {
			satisfied = append(satisfied,
				"The tests notice a deliberate defect in what this run wrote.")
		}
	}

	// The appended verification stages (49 molecule-property-tests, 60
	// observability) fail honestly at the final sweep, but until 2026-08-24
	// NOTHING asked the coding model to clear their debt — rung 2's resume
	// paused with both failed and ten attempts spent on gates that were
	// never presented. Asked like the mutation gate above: only when nothing
	// cheaper is outstanding, so they cannot crowd out work that has to
	// happen first; bounded by the attempt budget and the convergence
	// no-progress machinery like every other hard gate.
	if len(parts) == 0 {
		if outcome := checkMoleculePropertyTests(scope.worktree); !outcome.Held && !outcome.Skipped {
			work.gate = "molecule-property-tests"
			work.because = "a composition has no property stated over the composition itself"
			// The exact required shape, per open molecule, because rung 3
			// spent three rounds strengthening the ATOM's table while the
			// gate wanted the COMPOSITION's: the matcher accepts only a
			// table-driven test (a row slice ranged with t.Run) whose
			// subtests call the molecule itself by name.
			instruction := "A composition owes a property stated over the " +
				"composition itself, not only over its parts: " + outcome.Detail + "."
			if open, _ := outcome.Evidence["open"].([]string); len(open) > 0 {
				for _, molecule := range open {
					instruction += " Write Test" + strings.ToUpper(molecule[:1]) +
						molecule[1:] + "Properties in the same package: declare " +
						"a []struct row table with several rows, range it with " +
						"t.Run, and inside each subtest call " + molecule +
						"(...) DIRECTLY and assert a property of its combined " +
						"behaviour. A sequential test without the row table, or " +
						"a table over a helper " + molecule + " merely uses, " +
						"does not satisfy this gate."
				}
			} else {
				instruction += " Write one table-driven test (a row slice " +
					"ranged with t.Run) whose subtests call the named " +
					"composition directly."
			}
			parts = append(parts, instruction)
			summaries = append(summaries, outcome.Detail)
			categoryNames = append(categoryNames, "molecule-property-tests")
			categoryDebt["molecule-property-tests"] = 1
		}
	}
	if len(parts) == 0 {
		if outcome := execution.checkObservability(ctx, scope.worktree); !outcome.Held && !outcome.Skipped {
			work.gate = "observability"
			work.because = "a failure does not name what failed and with what input"
			parts = append(parts, "Every failure the program reports must "+
				"name what failed and with what provoking input, and two "+
				"deliberately distinct failure scenarios must be "+
				"distinguishable from each other in the program's own "+
				"output or exit codes: "+outcome.Detail+". Make each "+
				"failure message name the operation and the input that "+
				"provoked it (never printing a declared secret), and give "+
				"distinct failure classes distinct messages. When the "+
				"finding is that distinguishable diagnostics all share one "+
				"exit code, the WHOLE repair is the exit mapping: match the "+
				"existing sentinel errors or existing message prefixes to "+
				"distinct codes in the process boundary, do not reword any "+
				"diagnostic while doing it, and update any test that asserts "+
				"an exit code or exact message in the same change — six "+
				"attempts on one rung died rewording messages their own "+
				"tests asserted (2026-08-24).")
			summaries = append(summaries, outcome.Detail)
			categoryNames = append(categoryNames, "observability")
			categoryDebt["observability"] = 1
		}
	}

	// A verifier cascade is one defect, not one prompt item per downstream
	// stage. Keep only actionable candidate-defect roots before convergence,
	// routing, and compatible-slice selection observe the frontier. The
	// verifier helpers above already decline infrastructure errors rather than
	// appending them; the typed selector is the final backstop that prevents a
	// future caller from turning one into coding-model feedback.
	rootIndices := candidateRepairCategoryRoots(categoryNames)
	rootParts := make([]string, 0, len(rootIndices))
	rootSummaries := make([]string, 0, len(rootIndices))
	rootCategories := make([]string, 0, len(rootIndices))
	rootDebt := make(map[string]int, len(rootIndices))
	for _, index := range rootIndices {
		rootParts = append(rootParts, parts[index])
		rootSummaries = append(rootSummaries, summaries[index])
		category := categoryNames[index]
		rootCategories = append(rootCategories, category)
		rootDebt[category] = categoryDebt[category]
	}
	parts, summaries, categoryNames, categoryDebt =
		rootParts, rootSummaries, rootCategories, rootDebt

	// Capture the blocking batch before compatible one-time enrichment is
	// appended. The model still receives both together, while convergence can
	// tell whether correctness moved independently of registry prose.
	work.blockingSummary = strings.Join(summaries, "; ")
	work.blockingCategories = len(summaries)
	work.blockingCategoryNames = append([]string(nil), categoryNames...)
	work.blockingCategoryDebt = categoryDebt
	partCategories = append(partCategories, categoryNames...)

	// Only once per run, alongside everything else.
	//
	// This used to be asked alongside the delivery gates, and the two fought:
	// ladder rung 2 alternated atom-documentation, completeness, completeness,
	// atom-documentation on the lowest rung, fixing each in turn and regressing
	// the other. Neither is a reason a program cannot be reviewed — a correct,
	// tested, accepted program with no registry row is deliverable; an
	// unreviewable one with a perfect registry row is not — so enrichment
	// belongs after readiness rather than in competition with it.
	//
	// Asked once because it is a write of a comment, not a repair of a defect.
	// A run that was told exactly which atoms and exactly which nineteen fields
	// and did not do it will not do it on the fourth telling either, and the
	// run has somewhere better to spend the attempt.
	if documentationRefinementAvailable(len(parts) > 0, documentationRounds) {
		if produced, err := readProducedFunctions(scope.worktree); err == nil {
			if undocumented := atomsWithoutRegistrableDocumentation(
				scope.worktree, produced,
			); len(undocumented) > 0 {
				work.gate = "atom-documentation"
				work.because = "its atoms cannot be found by a later task"
				work.askedForDocumentation = true
				parts = append(parts, atomDocumentationInstruction(undocumented))
				summaries = append(summaries, fmt.Sprintf(
					"%d atom(s) carry no registrable documentation",
					len(undocumented)))
				partCategories = append(partCategories, "atom-documentation")
			}
		}
	}

	if len(parts) == 0 {
		return work
	}
	selected := selectCompatibleRepairParts(partCategories, repairPresentations)
	selectedParts := make([]string, 0, len(selected))
	work.presentedCategoryNames = make([]string, 0, len(selected))
	for _, index := range selected {
		selectedParts = append(selectedParts, parts[index])
		work.presentedCategoryNames = append(
			work.presentedCategoryNames, partCategories[index])
	}
	parts = selectedParts
	// Numbered, because a run handed three unlabelled blocks of prose treats
	// them as one thing to have an opinion about rather than three things to
	// do, and finishes the first.
	var instruction strings.Builder
	instruction.WriteString(fmt.Sprintf(
		"There %s %s at the actionable root of the failed verification frontier. Fix only this bounded root set; do not re-plan or rewrite unrelated behavior. "+
			"not undo work already done to satisfy the others — every one of "+
			"CodeFlux will rerun these stages and only their declared dependents.\n\n",
		wasOrWere(len(parts)), counted(len(parts), "thing")))
	for index, part := range parts {
		fmt.Fprintf(&instruction, "%d. %s\n\n", index+1, part)
	}
	instruction.WriteString(
		"Blocked descendants are intentionally omitted because they carry no independent repair authority. " +
			"Infrastructure failures are coordinator work and are never coding instructions. " +
			"Other independent root defects remain durable and will be presented later; " +
			"do not reopen behavior already listed as true below.\n\n")
	instruction.WriteString(invariantBlock(satisfied))
	work.instruction = strings.TrimRight(instruction.String(), "\n")
	work.summary = strings.Join(summaries, "; ") + "."
	return work
}

const maximumCompatibleRepairCategories = 2

// selectCompatibleRepairParts prioritizes observable semantic correctness,
// then behavioral evidence, coverage, performance, and enrichment. One
// compatibility band per attempt keeps benchmark construction from competing
// with failure semantics or hostile-input behavior.
//
// Within the winning band, the categories presented the fewest times so far
// go first, ties broken by list order. Fixed order alone starved everything
// past the first two: eight categories share band zero, and a run whose
// first two kept regenerating fresh instances re-selected them every round —
// a later category was re-collected, never once presented, and its
// round-gated backstops never engaged, so the run exhausted its ceiling on a
// defect it had known about since attempt one.
func selectCompatibleRepairParts(categories []string, presented map[string]int) []int {
	if len(categories) == 0 {
		return nil
	}
	bestBand := repairCategoryBand(categories[0])
	for _, category := range categories[1:] {
		bestBand = min(bestBand, repairCategoryBand(category))
	}
	band := make([]int, 0, len(categories))
	for index, category := range categories {
		if repairCategoryBand(category) == bestBand {
			band = append(band, index)
		}
	}
	sort.SliceStable(band, func(first, second int) bool {
		return presented[categories[band[first]]] < presented[categories[band[second]]]
	})
	if len(band) > maximumCompatibleRepairCategories {
		band = band[:maximumCompatibleRepairCategories]
	}
	// Presentation order in the instruction stays the band's declared order,
	// whatever the rotation picked: the reader sees priorities, not fairness
	// bookkeeping.
	sort.Ints(band)
	return band
}

func repairCategoryBand(category string) int {
	switch category {
	case "contracts", "failure-handling", "anti-patterns", "arithmetic-safety",
		"global-invariants", "adversarial", "atom-fuzz-oracle", "atom-fuzz-repair":
		return 0
	case "completeness", "atom-case-synthesis", "atom-property-tests",
		"atom-fuzz-target", "atom-mutation":
		return 1
	case "path-coverage":
		return 2
	case "atom-optimization", "atom-complexity":
		return 3
	default:
		return 4
	}
}

func antiPatternRepairInstruction(outcome stageOutcome, testsPassed bool) string {
	return validationPreamble(testsPassed) + " " + outcome.Detail +
		". Repair each exact attributed location without suppressing the check or " +
		"dropping already-satisfied behavior, tests, contracts, or error propagation." +
		"\n\nChoose the repair per discarded value, cheapest sound form first — a " +
		"repair that adds error branches no test executes will be rejected as a " +
		"coverage regression, so prefer forms that add no new lines: (1) when the " +
		"failure is one the caller cannot act on — a best-effort write to an " +
		"http.ResponseWriter whose peer may be gone — call the function as a bare " +
		"statement with no assignment at all; that is deliberate, idiomatic, and " +
		"repairs the discard without a new branch. (2) When the write itself is " +
		"forbidden by the requirement (output to a stream the task says must stay " +
		"empty), delete the write instead of handling its error. (3) Only when the " +
		"error genuinely changes behavior, handle it — and add the test that " +
		"executes the new branch in this same attempt, because an unexecuted " +
		"branch is a rejection."
}

// documentationRefinementAvailable keeps registry enrichment bounded to one
// fallback ask, after correctness work is closed.
//
// Documentation is normally projected mechanically from a verified candidate
// by enrichVerifiedWork. Asking for it while behavioral, test, fuzz, or
// coverage debt is still open makes a repair needlessly rewrite large comment
// blocks and increases the surface on which an otherwise useful patch can be
// rejected. Keep the LLM path only as a fallback when mechanical enrichment
// left documentation as the sole remaining debt.
func documentationRefinementAvailable(hasBlockingDebt bool, documentationRounds int) bool {
	return !hasBlockingDebt && documentationRounds == 0
}

// coverageRefinementAvailable states the ordering invariant explicitly:
// existing deterministic debt does not suppress coverage. The boolean is kept
// in the signature because that is the fact this rule must continue to ignore;
// only the coverage-specific backstop bounds the check.
func coverageRefinementAvailable(_ bool, coverageRounds int) bool {
	return coverageRounds < coverageRoundBackstop
}

// coverageRefinementAvailableForDebt applies the coverage backstop to one
// unchanged uncovered-line set. A later edit that removes lines or introduces
// different ones presents different work and receives its own bounded chance;
// the attempt ceiling still bounds the run as a whole.
func coverageRefinementAvailableForDebt(
	coverageRounds int, previousFingerprint string, uncovered []string,
) bool {
	current := coverageDebtFingerprint(uncovered)
	if current == "" {
		return false
	}
	return current != previousFingerprint ||
		coverageRefinementAvailable(false, coverageRounds)
}

// coverageDebtIdentity resolves each uncovered file:line location to the
// line's own source text, so a debt entry's identity survives insertions
// above it.
//
// Keyed on file:line alone, adding the doc comments the contracts gate
// itself demanded shifted every uncovered location below them; the shifted
// set read as "changed-line coverage debt did not shrink as a set", the
// monotonicity rule classified the compliant refinement as a regression,
// and discardRefinement silently reverted it — rung 144's doc blocks died
// to that line arithmetic across seven paid windows. A location that cannot
// be parsed or read keeps its raw form rather than being dropped.
func coverageDebtIdentity(worktree string, uncovered []string) []string {
	identities := make([]string, 0, len(uncovered))
	lineCache := map[string][]string{}
	for _, location := range uncovered {
		identities = append(identities,
			resolveCoverageIdentity(worktree, lineCache, location))
	}
	return identities
}

func resolveCoverageIdentity(
	worktree string, lineCache map[string][]string, location string,
) string {
	file, remainder, found := strings.Cut(location, ":")
	if !found {
		return location
	}
	lineText, _, _ := strings.Cut(remainder, ":")
	lineNumber, err := strconv.Atoi(strings.TrimSpace(lineText))
	if err != nil || lineNumber < 1 {
		return location
	}
	lines, cached := lineCache[file]
	if !cached {
		body, readErr := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(file)))
		if readErr != nil {
			lineCache[file] = nil
			return location
		}
		lines = strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n")
		lineCache[file] = lines
	}
	if lines == nil || lineNumber > len(lines) {
		return location
	}
	content := strings.TrimSpace(lines[lineNumber-1])
	if content == "" {
		return location
	}
	return file + "\x01" + content
}

// coverageDebtFingerprint normalizes uncovered locations as a set so command
// output ordering and duplicate measurements cannot manufacture progress.
func coverageDebtFingerprint(uncovered []string) string {
	if len(uncovered) == 0 {
		return ""
	}
	locations := append([]string(nil), uncovered...)
	sort.Strings(locations)
	unique := locations[:0]
	for _, location := range locations {
		if len(unique) == 0 || unique[len(unique)-1] != location {
			unique = append(unique, location)
		}
	}
	return strings.Join(unique, "\x00")
}

func mechanicalFailureHandlingDebt(
	worktree string, testsPassed bool,
) (string, int) {
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		return "", 0
	}
	findings := findUnhandledFailures(functions)
	if len(findings) == 0 {
		return "", 0
	}
	return adversarialInstruction(findings, testsPassed), len(findings)
}

func shouldAskForAdversarialRepair(_ int) bool {
	return true
}

// invariantBlock names what the next attempt must not break.
//
// A run told to add three test cases rewrites the test file, and nothing in
// what it was told says the acceptance output still has to match afterwards.
// The gates all run again, so the regression is caught -- and caught costs an
// attempt, which a sentence would have saved. Rung 5 spent six attempts fixing
// two things in turn and regressing the other each time.
//
// Only obligations already established are listed. Naming one the run has not
// met yet would read as a fourth thing to do, hidden in the section that says
// it is not asking for anything.
func invariantBlock(satisfied []string) string {
	if len(satisfied) == 0 {
		return ""
	}
	var block strings.Builder
	block.WriteString(
		"These are already true and must stay true. They are not work; they " +
			"are what the work above must not cost:\n")
	for _, held := range satisfied {
		fmt.Fprintf(&block, "  - %s\n", held)
	}
	return block.String()
}

// wasOrWere keeps the sentence grammatical, because a message that reads as
// broken makes a reader doubt the numbers in it.
func wasOrWere(count int) string {
	if count == 1 {
		return "is"
	}
	return "are"
}

// uncoveredChangedLines names the lines this run wrote that nothing executes.
//
// It reuses the stage's own measurement rather than a second one of its own,
// so the refinement loop and the terminal ledger cannot disagree about what is
// covered — which is the failure mode that put this check after the loop in the
// first place.
// uncoveredChangedLines reports the coverage gate's itemized debt and,
// separately, whether the gate actually held. The two used to be conflated:
// a nil debt list read as "covered", so a whole-module fallback (attribution
// unestablished, evidence under never_executed instead of
// uncovered_changed_lines) or a failed coverage suite run raised no ask,
// asserted "every line is executed" as an invariant every attempt, and then
// failed the terminal StagePathCoverage gate on functions the run was never
// once told about.
func uncoveredChangedLines(
	ctx context.Context, worktree string, attribution changeAttribution,
) (uncovered []string, refutedClaims string, held bool) {
	outcome := checkFunctionCoverage(ctx, worktree, attribution)
	if outcome.Held || outcome.Skipped {
		return nil, "", true
	}
	if outcome.Evidence != nil {
		// A disproved //codeflux:unreachable claim fails the stage before
		// any line is measured, and the outcome's own detail already
		// carries the exact repair ("delete the marker; do not delete the
		// test"). Swallowing it here left rung 5 (2026-08-24) failing the
		// two coverage stages across four resumes with NO sendback ever
		// naming the claims — a permanent red nothing was instructing.
		if raw, present := outcome.Evidence["refuted_claim_locations"]; present {
			if locations, ok := raw.([]string); ok && len(locations) > 0 {
				// The repair is uniquely determined — the stage's own text
				// says "delete the marker; do not delete the test" — so the
				// host performs it, exactly as it places doc comments. Rung
				// 5 (2026-08-24) received the delete instruction eighteen
				// times across a weather-starved cycle without landing a
				// two-line deletion. If every marker deletes, the coverage
				// question is re-asked against the repaired tree; any
				// deletion failure falls back to the model ask.
				if deleteUnreachableMarkers(worktree, locations) {
					return uncoveredChangedLines(ctx, worktree, attribution)
				}
				return nil, outcome.Detail, false
			}
		}
		if raw, present := outcome.Evidence["uncovered_changed_lines"]; present {
			if lines, ok := raw.([]string); ok && len(lines) > 0 {
				return lines, "", false
			}
		}
		if raw, present := outcome.Evidence["never_executed"]; present {
			if names, ok := raw.([]string); ok && len(names) > 0 {
				return names, "", false
			}
		}
	}
	// Failed with nothing itemized — the coverage suite run itself broke.
	// There is no line to name, but the gate did not hold and the caller
	// must not say it did.
	return nil, "", false
}

// uncoveredLineInstruction asks for a test that reaches each line.
//
// It names the lines rather than the percentage. A run told "coverage is 87%"
// has to work out which lines the number is about before it can do anything;
// a run told "main.go:41 is executed by nothing" already knows.
func uncoveredLineInstruction(uncovered []string) string {
	return fmt.Sprintf(
		"These lines were written by this run and are executed by no test: "+
			"%s.\n\nMost such lines are error branches, and error branches are "+
			"closed one of exactly two ways — decide per line, do not refactor "+
			"around them. (1) Make the failure happen in a test: pass a closed "+
			"or half-closed net.Pipe end so reads, writes, encodes, and decodes "+
			"fail; pass a writer whose Write returns an error; call the "+
			"function with the invalid argument its guard checks; for an "+
			"*http.Client parameter, pass a Client whose Transport is a fake "+
			"RoundTripper returning a response built to fail. Any fake reader "+
			"must terminate its stream — return io.EOF at the end of its "+
			"content — or io.ReadAll on it spins forever and the whole suite "+
			"times out, which rejects the attempt. (2) When the "+
			"failure genuinely cannot be produced — net.Listen on loopback "+
			"port 0, an OS fault no test can inject — use the unreachable "+
			"marker described below rather than spending another attempt "+
			"trying.\n\nFor each line, first decide whether its behavior is required "+
			"by the request, a declared contract, or a real caller. Preserve and "+
			"test required behavior, making an error happen when the error is part "+
			"of that behavior. Remove or simplify accidental branches and helpers "+
			"that serve no requirement or caller; do not add tests merely to preserve "+
			"complexity this change did not need. "+
			"If a line genuinely cannot be reached — a defensive check for a "+
			"state the types forbid — write \"//codeflux:unreachable <why>\" "+
			"on the line above it and leave the branch alone. The reason is "+
			"required and is read by a person, not matched: say what makes the "+
			"state impossible. A marker with nothing after it exempts "+
			"nothing. Put the marker immediately before the specific branch "+
			"it justifies. Each separate impossible branch needs its own marker; "+
			"a marker on one error check does not exempt a later or earlier one.",
		strings.Join(uncovered, ", "))
}

// propertyTestInstruction asks for one test that states a relationship.
//
// It says what a property is in terms of the code rather than in terms of
// testing vocabulary. A run told "add a property-based test" reaches for a
// fuzzing library it does not have; a run told "write one table over several
// inputs and assert the relationship that holds for all of them" writes the
// thing that was wanted, in plain Go, in ten lines.
func propertyTestInstruction(detail string, testsPassed bool) string {
	return validationPreamble(testsPassed) +
		"no test states a property over a set of inputs — every test " +
		"checks one example and its one expected answer. " + detail +
		"\n\nAdd one test that asserts a relationship which must hold across " +
		"a range of inputs, rather than a value for a single input. Write it " +
		"as an ordinary table in plain Go over a handful of chosen inputs; no " +
		"fuzzing library is needed or wanted.\n\n" +
		"A property is a statement that stays true as the input varies: that " +
		"a decoded value round-trips to what encoded it, that a sorted result " +
		"holds the same elements as its input, that a total equals the sum of " +
		"its parts, that an operation on two values agrees with the operator " +
		"it implements. Keep the values small enough that overflow is not the " +
		"thing under test.\n\n" +
		// The shape, not only the idea.
		//
		// Described and not shown, this was read and not acted on. Ladder rung
		// 18 on 2026-08-04 was told twice, in exactly the words above, and
		// wrote twenty-two tests without a loop in any of them — on a rung
		// whose requirement asks for the monad laws, which are properties in
		// the only sense this gate means. What was missing was the five lines
		// that say what an answer looks like.
		"The shape wanted, which is all it has to be:\n\n" +
		"\tfor _, in := range []int{0, 1, 2, 7, 50} {\n" +
		"\t\tif got := Decode(Encode(in)); got != in {\n" +
		"\t\t\tt.Errorf(\"round trip of %d gave %d\", in, got)\n" +
		"\t\t}\n" +
		"\t}\n\n" +
		"One loop, several inputs, one relationship asserted for every one of " +
		"them. The relationship is the part to think about; the loop is not."
}

func contractRepairInstruction(outcome stageOutcome, testsPassed bool) string {
	missing, _ := outcome.Evidence["required_undeclared"].([]string)
	var target string
	if len(missing) > 0 {
		target = " The functions requiring declarations are: " + strings.Join(missing, ", ") + "."
	}
	return validationPreamble(testsPassed) + outcome.Detail + "." + target +
		"\n\n" + atomDocumentationInstruction(missing) +
		"\n\nWithin that exact schema, record primitive semantic facts: accepted input domain and ownership, preconditions, postconditions, observable reads/writes and capability effects, failure behavior, arithmetic boundaries, portability, resource growth, and verification obligations. Put arithmetic, portability, and resource facts under the canonical Complexity and limits or other applicable canonical field; do not invent extra field labels. Do not independently assert derived properties such as purity, retry safety, memoizability, or parallel safety; make them derivable from the primitive facts. Do not claim that implementation agreement proves the contract is complete or matches user intent. Preserve behavior and run the full suite after documentation changes."
}

func performanceHotspotInstruction(findings []performanceHotspot, testsPassed bool) string {
	var lines []string
	for _, finding := range findings {
		lines = append(lines, fmt.Sprintf("  %s:%d %s in %s — %s",
			finding.File, finding.Line, finding.Kind, finding.Function, finding.Detail))
	}
	return validationPreamble(testsPassed) +
		"the implementation repeats avoidable work inside a hot loop:\n\n" +
		strings.Join(lines, "\n") +
		"\n\nRemove the repeated work without changing ordering, duplicate, error, or output semantics. Keep the existing tests and benchmark the shipped core; a faster result is not acceptable if any semantic evidence is weakened."
}

func performanceBenchmarkInstruction(requirements []performanceBenchmarkRequirement, testsPassed bool) string {
	functions := make([]string, 0, len(requirements))
	var ladders []string
	for _, requirement := range requirements {
		functions = append(functions, requirement.Function)
		formatted := make([]string, 0, len(requirement.Sizes))
		for _, size := range requirement.Sizes {
			formatted = append(formatted, strconv.Itoa(size))
		}
		ladders = append(ladders, "  "+requirement.Function+": "+strings.Join(formatted, ", "))
	}
	return validationPreamble(testsPassed) +
		"these scalable core functions have no executable growth evidence: " +
		strings.Join(functions, ", ") + ".\n\nUse these exponent-bounded numeric sub-benchmark sizes:\n" +
		strings.Join(ladders, "\n") +
		"\n\nFor each, add Benchmark<Name> in its package. Encode the size numerically with strconv.Itoa(size) or fmt.Sprintf(\"%d\", size), and make that size actually shape the prepared input; changing only the label is not growth evidence. Build inputs before the timed loop, call b.ReportAllocs, use b.ResetTimer after setup, call the real core in the timed loop, and keep its result observable. Do not benchmark process startup or replace correctness tests with benchmarks."
}

// hostileInputInstruction is what a run is told about input it mishandles.
//
// The findings name the command and what it did, which is the actionable part:
// "given nothing at all: accepted it, printed nothing, and exited zero" says
// both the input and the wrong behaviour, and a run told that can decide what
// the right behaviour is. A run told only "it is not robust" cannot.
func hostileInputInstruction(findings []string, testsPassed bool) string {
	var instruction strings.Builder
	instruction.WriteString(validationPreamble(testsPassed) +
		"the program mishandles input nobody intended. Each of these is the " +
		"built command actually run against that input:\n\n")
	for _, finding := range findings {
		instruction.WriteString("  " + finding + "\n")
	}
	instruction.WriteString(
		"\nDecide what each case should do and make it do that. Refusing an " +
			"input is a correct answer and so is handling it; accepting it " +
			"silently and exiting zero is not, because a caller cannot tell " +
			"that from success. This is an obligation of the built command, " +
			"not automatically a new contract for every helper it calls. If " +
			"a passing test has already decided that a lower-level helper " +
			"accepts one of these inputs, preserve that helper contract unless " +
			"the requirement contradicts it; add the stricter validation, " +
			"reporting, or exit behavior at the executable boundary instead. " +
			"Run the whole suite after that boundary change. Do not change what " +
			"the acceptance examples already produce.")
	return instruction.String()
}

// survivingDefectInstruction is what a run is told about defects its tests
// missed.
//
// Each survivor names the file and the change that was made to it, which is the
// actionable part: a run told "the tests caught three of eight" knows only that
// it scored badly, and a run told which line was altered without anything
// noticing knows what to assert.
func survivingDefectInstruction(survivors []string, testsPassed bool) string {
	var instruction strings.Builder
	instruction.WriteString(validationPreamble(testsPassed) +
		"a deliberate defect was planted in what this run wrote and the tests " +
		"did not notice. Each of these was changed, the suite was run, and it " +
		"still passed:\n\n")
	for _, survivor := range survivors {
		instruction.WriteString("  " + survivor + "\n")
	}
	instruction.WriteString(
		"\nAdd or strengthen a test so each one would fail. Assert the value " +
			"the code produces, not merely that it produced something: a test " +
			"that runs a function and checks nothing about the answer passes " +
			"whatever the function does. Derive the smallest distinguishing " +
			"input from the original and mutated expressions: for a boolean " +
			"operator, make exactly the operand truth values that cause those " +
			"expressions to disagree; for a boundary or arithmetic operator, " +
			"use the nearest value whose result differs. Stay on that named " +
			"survivor instead of adding coverage for unrelated inputs. Exercise " +
			"the public behavior that the " +
			"mutated expression affects. Do not read the implementation source, " +
			"search for the original expression, or assert an exact code/token " +
			"shape: those tests overfit this mutant without proving semantics. " +
			"One exception is not overfitting: when the original and mutated " +
			"paths BOTH produce an error — an inverted err check inside an " +
			"error-classification block, or a mutated value inside an error " +
			"message — the only observable difference is WHICH error comes " +
			"out, so assert the exact refusal text or classified kind the " +
			"correct path produces; a test that only checks err != nil " +
			"passes under both and kills nothing. " +
			"Do not change the production code to suit a test. If probing a " +
			"survivor's boundary convinces you the CURRENT production " +
			"behaviour is itself wrong there — an overflow, a misplaced " +
			"bound — do not edit production in this round and do not " +
			"abandon the survivor: write the test that demonstrates the " +
			"defect, asserting the behaviour you believe correct, and run " +
			"it. Its failure is the recorded evidence that opens production " +
			"edits in the next round, and the same test kills the mutant " +
			"once the fix lands.")
	return instruction.String()
}

// boundariesWithoutFuzzTargets names the decoding boundaries this run produced
// when nothing fuzzes any of them.
//
// All or nothing, deliberately, because that is what the gate measures: it
// fails when there are boundaries and no target at all, and once one target
// exists it moves on to running the fuzzer. Naming every boundary when the
// count is zero tells the run what the targets would be for; naming them once
// one exists would be asking for work the gate is not waiting on.
func boundariesWithoutFuzzTargets(worktree string) []string {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil
	}
	// The same AST detection the hard gate uses, never a textual count. The
	// text `func Fuzz` in a comment, a helper name, or a wrong-signature
	// draft used to satisfy this pre-check while fuzzTargetsInFiles still
	// found nothing: the creation ask went permanently silent and the gate
	// failed only at the terminal ledger, with no corrective instruction —
	// the exact suppressed-ask shape that cost rung 144 a paid window.
	if len(fuzzTargetsInFiles(worktree, files)) > 0 {
		return nil
	}
	boundaries, err := decodingBoundaries(worktree)
	if err != nil {
		return nil
	}
	return boundaries
}

// untriedCaseReminder names the unsatisfied gate without teaching it again.
//
// What a run needs past the ask backstop is not the ladder a second time; it
// is the fact that a hard gate is still unsatisfied and which functions carry
// it. The full instruction stays available to the rounds before the cap.
func untriedCaseReminder(owed map[string][]atomCase) string {
	names := make([]string, 0, len(owed))
	for name, cases := range owed {
		names = append(names, fmt.Sprintf("%s (%d)", name, len(cases)))
	}
	sort.Strings(names)
	return "atom-case-synthesis is still unsatisfied, and it is a hard gate: " +
		"inputs these functions were meant to try are still untried — " +
		strings.Join(names, ", ") + ". The ladder itself was given earlier " +
		"in this run and is not repeated here; what is missing has not " +
		"changed since it was."
}

// uncoveredLineReminder names the unsatisfied gate without teaching it again.
//
// Past the ask backstop a run does not need the instruction a fourth time; it
// needs to know a hard gate is still unsatisfied and which lines carry it.
func uncoveredLineReminder(uncovered []string) string {
	shown := uncovered
	const most = 12
	suffix := ""
	if len(shown) > most {
		shown = shown[:most]
		suffix = fmt.Sprintf(", and %d more", len(uncovered)-most)
	}
	return fmt.Sprintf(
		"path-coverage is still unsatisfied, and it is a hard gate: %d changed "+
			"line(s) are executed by no test — %s%s. The instruction for this "+
			"was given earlier in this run and is not repeated; the same lines "+
			"are still the ones nothing runs.",
		len(uncovered), strings.Join(shown, ", "), suffix)
}

// fuzzTargetInstruction asks for a fuzz target over each decoding boundary.
func fuzzTargetInstruction(boundaries []string, testsPassed bool) string {
	var instruction strings.Builder
	instruction.WriteString(validationPreamble(testsPassed) +
		"these functions decode input and nothing fuzzes them:\n\n")
	for _, boundary := range boundaries {
		instruction.WriteString("  " + boundary + "\n")
	}
	instruction.WriteString(
		"\nWrite a Go fuzz target — func FuzzXxx(f *testing.F), with " +
			"f.Add for a seed or two and f.Fuzz for the body. Put it in a " +
			"_test.go file (the file tool refuses Fuzz-shaped functions in " +
			"production files), in the same package as the boundary it " +
			"exercises, since an unexported boundary is only callable there. " +
			"One valid target satisfies this gate; cover further boundaries " +
			"when a target for each is cheap. Assert that it " +
			"does not panic and that whatever it returns is self-consistent; a " +
			"decoder is allowed to refuse input, so a returned error is a pass, " +
			"not a failure. When the boundary compiles or parses one language and " +
			"the target then executes its output, keep compile-time invariants " +
			"separate from runtime semantics: a valid program may still produce a " +
			"declared runtime error such as division by zero. Treat that runtime " +
			"error as an allowed outcome unless the language contract explicitly " +
			"forbids it; do not call every execution error malformed compiler " +
			"output. Do not change the decoder to make fuzzing easier.\n\n" +
			// The shape, not only the description.
			//
			// A fuzz target is fiddly in a way prose hides: the closure's
			// parameters after *testing.T must match the arity and types of every
			// f.Add, and getting that wrong is a compile error rather than a weak
			// test. This is the same remedy that took atom-property-tests from
			// nothing to satisfied on rung 18 — describing the shape was read and
			// not acted on, and five lines of it were acted on immediately.
			"The shape wanted:\n\n" +
			"\tfunc FuzzParse(f *testing.F) {\n" +
			"\t\tf.Add(\"1,2\")\n" +
			"\t\tf.Fuzz(func(t *testing.T, in string) {\n" +
			"\t\t\tgot, err := Parse(in)\n" +
			"\t\t\tif err != nil {\n" +
			"\t\t\t\treturn // refusing bad input is correct, not a finding\n" +
			"\t\t\t}\n" +
			"\t\t\tif len(got) == 0 {\n" +
			"\t\t\t\tt.Errorf(\"parsed %q to nothing without an error\", in)\n" +
			"\t\t\t}\n" +
			"\t\t})\n" +
			"\t}\n\n" +
			"Every parameter after *testing.T must match what f.Add supplies, " +
			"in the same order and the same types; a mismatch is a compile " +
			"error rather than a weak test.")
	return instruction.String()
}
