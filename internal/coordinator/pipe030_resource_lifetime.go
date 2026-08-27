package coordinator

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-030 (stage 52, resource-lifetime) proves every resource
// StageResourceAndEffectDeclaration (PIPE-023, stage 45) names is released
// on every path, with no handle, goroutine, or memory growth under
// repetition.
//
// Two distinct claims share this one gate and need different techniques.
// "Released on every path" is static: every acquisition this stage finds has
// to reach a release on every branch its control flow reaches, including an
// early return or an error path -- Go's own `defer` makes the common case
// easy to recognise, and an acquisition released only on the happy path is
// exactly the defect a linear read of the source misses. checkResourceLifetime
// walks each declared resource's owning function statement by statement,
// tracking whether a release is guaranteed -- an unconditional defer, or an
// explicit release call reached on every branch that can fall through to a
// return -- and fails by name on the first return it cannot prove covered.
//
// "No handle, goroutine, or memory growth under repetition" is dynamic:
// measureResourceGrowth runs an action repeatedly in this process and
// samples runtime.NumGoroutine and runtime.ReadMemStats between repetitions,
// flagging only a trend that scales with the repetition count rather than a
// single noisy sample pair, so ordinary GC jitter does not false-positive.
//
// This stage's own dynamic half applies that detector to repeated
// verification passes of the module holding the declared resources, sampling
// the coordinator's own goroutines and heap between passes -- a real signal
// about the orchestration path itself, honestly short of sampling a declared
// resource's own acquire/release code directly, which needs either a stored
// PIPE-023 declaration this stage can call into or a generated harness,
// neither of which exists yet (see this stage's Unestablished entry in
// internal/pipeline/checks.go).
//
// The accessor this stage consumes: PIPE-023's own doc comment in
// pipe023_resource_declaration.go names ResourceAndEffectDeclaration.
// DeclaredResources as what PIPE-030 is asked to consume rather than
// re-deriving the declaration a second time. Nothing yet derives a
// []pipeline.DeclaredResource from a real run's contracts (PIPE-023's own
// call site is itself Unestablished), so analyzeResourceLifetime below
// builds a candidate list heuristically from the produced source and passes
// it through pipeline.DeclareResourcesAndEffects -- the real accessor,
// exercising its own validation -- rather than fabricating a private
// declaration shape.

// resourceReleaseMethods is the closed, known vocabulary of method names
// this stage recognizes as releasing a resource named by a variable. It is
// deliberately narrow: a name outside this set is not treated as evidence of
// an acquisition, so this stage under-detects rather than invents a false
// resource out of an unrelated method that happens to share a name.
var resourceReleaseMethods = map[string]bool{
	"Close": true, "Commit": true, "Rollback": true, "Wait": true,
}

// resourceCallDirect marks a resource released by calling the variable
// itself -- a captured func value, such as a context.CancelFunc -- rather
// than a method on it.
const resourceCallDirect = "(direct call)"

// resourceReleaseIdentifiers is the same vocabulary for a directly-called
// local variable, matched by the variable's own name (case-insensitively)
// rather than a method, because the call is `cancel()`, not `x.Cancel()`.
var resourceReleaseIdentifiers = map[string]bool{
	"cancel": true, "release": true, "stop": true,
}

// resourceCandidate is the internal detail behind one pipeline.DeclaredResource
// this stage derives: which function acquires it, which variable holds it,
// and which release this stage looked for. It is index-aligned with the
// []pipeline.DeclaredResource pipeline.DeclareResourcesAndEffects returns,
// since that function preserves the order it was given.
type resourceCandidate struct {
	Function string
	Variable string
	Release  string
}

// resourceKindFor guesses PIPE-023's closed ResourceKind for one candidate
// from the release this stage matched and, for a plain Close, the package
// the acquiring call belongs to when acquiringPackageQualifier can resolve
// it.
func resourceKindFor(release, acquiringPackage string) pipeline.ResourceKind {
	switch release {
	case "Commit", "Rollback":
		return pipeline.ResourceKindDatabaseTransaction
	case "Wait":
		return pipeline.ResourceKindSubprocess
	case resourceCallDirect:
		return pipeline.ResourceKindGoroutine
	default: // "Close" and anything else this vocabulary still recognizes.
		switch acquiringPackage {
		case "net", "http":
			return pipeline.ResourceKindNetworkConnection
		default:
			return pipeline.ResourceKindFileHandle
		}
	}
}

// parseProducedGoFiles parses every non-test .go file this run produced, via
// producedGoFiles' git-status view -- the same source of truth every other
// structural check in this package reads from. A file that fails to parse is
// skipped rather than failing this stage: a syntax error is assembly's own
// claim to make, not this one's.
func parseProducedGoFiles(worktree string) (*token.FileSet, map[string]*ast.File, error) {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return nil, nil, err
	}
	fset := token.NewFileSet()
	parsed := make(map[string]*ast.File, len(files))
	for _, relative := range files {
		if strings.HasSuffix(relative, "_test.go") {
			continue
		}
		full := filepath.Join(worktree, filepath.FromSlash(relative))
		file, parseErr := parser.ParseFile(fset, full, nil, 0)
		if parseErr != nil {
			continue
		}
		parsed[relative] = file
	}
	return fset, parsed, nil
}

// isLocallyAssigned reports whether a function's body assigns the named
// variable somewhere -- the guard that keeps a release-shaped call on a
// package-level function or an imported identifier from being mistaken for
// a locally-acquired resource.
func isLocallyAssigned(decl *ast.FuncDecl, variable string) bool {
	if decl.Body == nil {
		return false
	}
	found := false
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		if found {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for _, lhs := range assign.Lhs {
			if ident, ok := lhs.(*ast.Ident); ok && ident.Name == variable {
				found = true
			}
		}
		return true
	})
	return found
}

// candidateResourceReleases finds every locally-assigned variable inside one
// function whose body calls a known release method on it, or calls it
// directly under a release-shaped name -- the heuristic default this stage
// uses in place of a stored PIPE-023 declaration (see this file's own
// package doc comment).
func candidateResourceReleases(decl *ast.FuncDecl) []resourceCandidate {
	if decl.Body == nil {
		return nil
	}
	seen := map[string]resourceCandidate{}
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		switch fun := call.Fun.(type) {
		case *ast.SelectorExpr:
			receiver, ok := fun.X.(*ast.Ident)
			if !ok || !resourceReleaseMethods[fun.Sel.Name] {
				return true
			}
			key := receiver.Name + "." + fun.Sel.Name
			seen[key] = resourceCandidate{
				Function: decl.Name.Name, Variable: receiver.Name, Release: fun.Sel.Name,
			}
		case *ast.Ident:
			if resourceReleaseIdentifiers[strings.ToLower(fun.Name)] {
				key := fun.Name + "." + resourceCallDirect
				seen[key] = resourceCandidate{
					Function: decl.Name.Name, Variable: fun.Name, Release: resourceCallDirect,
				}
			}
		}
		return true
	})
	var candidates []resourceCandidate
	for _, candidate := range seen {
		if isLocallyAssigned(decl, candidate.Variable) {
			candidates = append(candidates, candidate)
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Function != candidates[j].Function {
			return candidates[i].Function < candidates[j].Function
		}
		return candidates[i].Variable < candidates[j].Variable
	})
	return candidates
}

// acquiringPackageQualifier looks for the package qualifier of the call that
// first assigns the named variable, used only to refine resourceKindFor's
// guess between a file handle and a network connection -- cosmetic
// classification, not load-bearing for the release-path analysis below.
func acquiringPackageQualifier(decl *ast.FuncDecl, variable string) string {
	if decl.Body == nil {
		return ""
	}
	qualifier := ""
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		if qualifier != "" {
			return false
		}
		assign, ok := node.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for index, lhs := range assign.Lhs {
			ident, ok := lhs.(*ast.Ident)
			if !ok || ident.Name != variable {
				continue
			}
			var rhs ast.Expr
			switch {
			case len(assign.Rhs) == len(assign.Lhs) && index < len(assign.Rhs):
				rhs = assign.Rhs[index]
			case len(assign.Rhs) == 1:
				rhs = assign.Rhs[0]
			default:
				continue
			}
			call, ok := rhs.(*ast.CallExpr)
			if !ok {
				continue
			}
			if selector, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := selector.X.(*ast.Ident); ok {
					qualifier = pkg.Name
				}
			}
		}
		return true
	})
	return qualifier
}

// callReleases reports whether one call expression releases the candidate's
// resource: a method call matching its release method, or, for a direct-call
// candidate, an invocation of the variable itself.
func callReleases(call *ast.CallExpr, candidate resourceCandidate) bool {
	if candidate.Release == resourceCallDirect {
		ident, ok := call.Fun.(*ast.Ident)
		return ok && ident.Name == candidate.Variable
	}
	selector, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	receiver, ok := selector.X.(*ast.Ident)
	return ok && receiver.Name == candidate.Variable && selector.Sel.Name == candidate.Release
}

// releaseLabel is the human-readable release call, for a release-path
// description.
func releaseLabel(candidate resourceCandidate) string {
	if candidate.Release == resourceCallDirect {
		return "()"
	}
	return candidate.Release + "()"
}

// describeReleasePath finds the first statement that releases one
// candidate's resource and describes it, for pipeline.DeclaredResource's own
// ReleasePath field -- "a defer statement, a context-cancellation path, a
// done channel, or an explicit Close/Rollback call site" is exactly what
// DeclaredResource.ReleasePath's own doc comment asks for.
func describeReleasePath(fset *token.FileSet, decl *ast.FuncDecl, candidate resourceCandidate) string {
	description := ""
	ast.Inspect(decl.Body, func(node ast.Node) bool {
		if description != "" {
			return false
		}
		switch stmt := node.(type) {
		case *ast.DeferStmt:
			if callReleases(stmt.Call, candidate) {
				description = fmt.Sprintf("deferred %s%s at %s",
					candidate.Variable, releaseLabel(candidate), fset.Position(stmt.Pos()))
			}
		case *ast.ExprStmt:
			if call, ok := stmt.X.(*ast.CallExpr); ok && callReleases(call, candidate) {
				description = fmt.Sprintf("explicit %s%s call at %s",
					candidate.Variable, releaseLabel(candidate), fset.Position(call.Pos()))
			}
		}
		return true
	})
	return description
}

// releaseState tracks, along one linear execution path through a function,
// whether a specific resource has been acquired and whether its release is
// already guaranteed from this point onward -- either because an explicit
// release call has already executed on this path, or because a defer has
// already been registered, which fires regardless of how the function later
// returns (including a panic).
type releaseState struct {
	acquired bool
	released bool
	deferred bool
}

// mergeReleaseState combines two branches' end states where control can fall
// through either one: acquired is true if either branch acquired the
// resource; released and deferred require both branches to guarantee it,
// because only that is true no matter which branch actually ran.
func mergeReleaseState(a, b releaseState) releaseState {
	return releaseState{
		acquired: a.acquired || b.acquired,
		released: a.released && b.released,
		deferred: a.deferred && b.deferred,
	}
}

// assignsIdent reports whether an assignment's left-hand side names the
// given identifier.
func assignsIdent(assign *ast.AssignStmt, name string) bool {
	for _, lhs := range assign.Lhs {
		if ident, ok := lhs.(*ast.Ident); ok && ident.Name == name {
			return true
		}
	}
	return false
}

// isErrNilGuard reports whether an if-statement's condition is exactly
// `err != nil`, the canonical Go acquisition guard.
func isErrNilGuard(guard *ast.IfStmt) bool {
	binary, ok := guard.Cond.(*ast.BinaryExpr)
	if !ok || binary.Op != token.NEQ {
		return false
	}
	left, ok := binary.X.(*ast.Ident)
	if !ok || left.Name != "err" {
		return false
	}
	right, ok := binary.Y.(*ast.Ident)
	return ok && right.Name == "nil"
}

// guardTerminates reports whether a block's last statement is a return --
// the shape `if err != nil { ...; return ... }` takes, which is what makes
// the guard's return path safe to exempt: a successful acquisition (the
// branch this stage's linear scan continues on) leaves err nil, so the
// guarded return can only be reached when the resource was never actually
// acquired.
func guardTerminates(body *ast.BlockStmt) bool {
	if len(body.List) == 0 {
		return false
	}
	_, ok := body.List[len(body.List)-1].(*ast.ReturnStmt)
	return ok
}

// resourceViolation is one path this stage's static analysis found leaves a
// declared resource unreleased.
type resourceViolation struct {
	Resource string
	Path     string
}

// walkResourceBlock is the CFG-shaped core of the static claim: it walks one
// statement list in order, tracking releaseState, and recurses into an
// if-statement's branches so a return nested inside one is checked against
// the state that actually reaches it rather than the state at the top of the
// function. It returns every violation found, the state execution leaves
// this block in when it falls through the end (rather than returning), and
// whether every path through this block already returned -- which is what
// lets the caller decide whether code after an if is reachable at all.
func walkResourceBlock(
	fset *token.FileSet, stmts []ast.Stmt, candidate resourceCandidate, state releaseState,
) (violations []resourceViolation, end releaseState, terminated bool) {
	for index := 0; index < len(stmts); index++ {
		switch node := stmts[index].(type) {
		case *ast.AssignStmt:
			if assignsIdent(node, candidate.Variable) {
				state = releaseState{acquired: true}
				// The canonical `x, err := acquire(); if err != nil { return
				// err }` guard: a successful acquisition leaves err nil, so
				// this specific return path never actually held the
				// resource and is exempted rather than reported.
				if index+1 < len(stmts) {
					if guard, ok := stmts[index+1].(*ast.IfStmt); ok &&
						isErrNilGuard(guard) && guardTerminates(guard.Body) {
						index++
						continue
					}
				}
			}
		case *ast.DeferStmt:
			if callReleases(node.Call, candidate) {
				state.deferred = true
			}
		case *ast.ExprStmt:
			if call, ok := node.X.(*ast.CallExpr); ok && callReleases(call, candidate) {
				state.released = true
			}
		case *ast.ReturnStmt:
			if state.acquired && !state.released && !state.deferred {
				violations = append(violations, resourceViolation{
					Resource: candidate.Function + "." + candidate.Variable,
					Path: fmt.Sprintf("the return at %s leaves %s unreleased",
						fset.Position(node.Pos()), candidate.Variable),
				})
			}
			return violations, state, true
		case *ast.IfStmt:
			thenViolations, thenEnd, thenTerm := walkResourceBlock(fset, node.Body.List, candidate, state)
			violations = append(violations, thenViolations...)
			elseEnd, elseTerm, hasElse := state, false, node.Else != nil
			if hasElse {
				var elseStmts []ast.Stmt
				if block, ok := node.Else.(*ast.BlockStmt); ok {
					elseStmts = block.List
				} else {
					elseStmts = []ast.Stmt{node.Else}
				}
				var elseViolations []resourceViolation
				elseViolations, elseEnd, elseTerm = walkResourceBlock(fset, elseStmts, candidate, state)
				violations = append(violations, elseViolations...)
			}
			switch {
			case thenTerm && elseTerm:
				// Both branches always return; nothing after this if, in
				// this block, is reachable.
				return violations, state, true
			case !hasElse:
				// The "if false" case never entered the body at all, so
				// only a then-branch that can fall through contributes to
				// what continues after the if.
				if !thenTerm {
					state = mergeReleaseState(state, thenEnd)
				}
			case thenTerm:
				state = elseEnd
			case elseTerm:
				state = thenEnd
			default:
				state = mergeReleaseState(thenEnd, elseEnd)
			}
		}
	}
	return violations, state, false
}

// resourceViolationsIn runs the static analysis for one declared resource
// against its owning function, additionally checking the function's own
// fall-through exit -- a function with no trailing return still exits, and a
// resource still held there is exactly as unreleased as one lost on an
// explicit return.
func resourceViolationsIn(fset *token.FileSet, decl *ast.FuncDecl, candidate resourceCandidate) []resourceViolation {
	if decl.Body == nil {
		return nil
	}
	violations, end, terminated := walkResourceBlock(fset, decl.Body.List, candidate, releaseState{})
	if !terminated && end.acquired && !end.released && !end.deferred {
		violations = append(violations, resourceViolation{
			Resource: candidate.Function + "." + candidate.Variable,
			Path: fmt.Sprintf("%s falls off the end of %s (at %s) without releasing it",
				candidate.Variable, candidate.Function, fset.Position(decl.Body.Rbrace)),
		})
	}
	return violations
}

// resourceLifetimeAnalysis is what analyzeResourceLifetime derives from one
// worktree: the validated declaration this stage verifies against, the
// internal detail needed to re-walk each resource's owning function, and how
// much of the produced source was actually scanned, so a zero-resource
// report can say so honestly rather than looking identical to a parse
// failure.
type resourceLifetimeAnalysis struct {
	FunctionsScanned int
	Declaration      pipeline.ResourceAndEffectDeclaration
	Candidates       []resourceCandidate
	ByFunction       map[string]*ast.FuncDecl
	FileSet          *token.FileSet
}

// analyzeResourceLifetime derives a candidate resource declaration from the
// produced source and validates it through pipeline.DeclareResourcesAndEffects
// -- PIPE-023's own accessor -- rather than fabricating a private shape (see
// this file's own package doc comment for why a derivation is needed at all:
// nothing yet stores a real PIPE-023 declaration for this stage to read).
func analyzeResourceLifetime(worktree string) (resourceLifetimeAnalysis, error) {
	fset, files, err := parseProducedGoFiles(worktree)
	if err != nil {
		return resourceLifetimeAnalysis{}, err
	}

	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)

	functionsScanned := 0
	byFunction := map[string]*ast.FuncDecl{}
	var candidates []resourceCandidate
	var declared []pipeline.DeclaredResource
	for _, name := range names {
		for _, decl := range files[name].Decls {
			function, ok := decl.(*ast.FuncDecl)
			if !ok || function.Body == nil {
				continue
			}
			functionsScanned++
			byFunction[function.Name.Name] = function
			for _, candidate := range candidateResourceReleases(function) {
				path := describeReleasePath(fset, function, candidate)
				if path == "" {
					// candidateResourceReleases only returns a candidate
					// after finding a release call for it, so this should
					// not happen; skip defensively rather than declaring a
					// resource with no release path, which
					// DeclareResourcesAndEffects would refuse outright.
					continue
				}
				candidates = append(candidates, candidate)
				declared = append(declared, pipeline.DeclaredResource{
					Name: candidate.Function + "." + candidate.Variable,
					Kind: resourceKindFor(candidate.Release,
						acquiringPackageQualifier(function, candidate.Variable)),
					ReleasePath: path,
				})
			}
		}
	}

	declaration, err := pipeline.DeclareResourcesAndEffects(declared)
	if err != nil {
		return resourceLifetimeAnalysis{}, err
	}
	return resourceLifetimeAnalysis{
		FunctionsScanned: functionsScanned,
		Declaration:      declaration,
		Candidates:       candidates,
		ByFunction:       byFunction,
		FileSet:          fset,
	}, nil
}

// resourceGrowthSample is one measurement taken between repetitions of a
// resource-acquiring action.
type resourceGrowthSample struct {
	Goroutines int
	HeapAlloc  uint64
}

// resourceGrowthReport summarizes measureResourceGrowth's repeated
// measurement of one action.
type resourceGrowthReport struct {
	Samples          []resourceGrowthSample
	GoroutineGrowth  int
	HeapGrowthRatio  float64
	GoroutineGrowing bool
	HeapGrowing      bool
	Detail           string
}

// measureResourceGrowth runs action() a warm-up pass plus `iterations` times
// in this process, forcing a GC before each sample, and reports whether
// either goroutines or heap show a genuine trend across the measured
// repetitions rather than the noise a single pair of samples carries.
//
// A monotone-growth test rather than an absolute threshold, per this
// ticket's own design note: an absolute goroutine or byte count depends on
// what else this process is doing (the test framework's own goroutines,
// the garbage collector's background workers), which makes any fixed number
// either too loose to catch a slow leak or too tight to survive an
// unrelated process's own churn. What a leak actually looks like under
// repetition is growth that scales with the repetition count and does not
// give back: goroutines that never return to their post-warmup floor, or
// more of them every few iterations; heap that trends upward across a
// majority of the measured steps and never settles back down after a forced
// GC. Ordinary allocation churn frees back to the floor on every step and
// does not qualify -- see TestPIPE030_GrowthThresholdDoesNotFalsePositiveOnGCJitter.
func measureResourceGrowth(iterations int, action func()) resourceGrowthReport {
	if iterations < 1 {
		iterations = 1
	}
	const warmup = 2

	sample := func() resourceGrowthSample {
		runtime.GC()
		runtime.Gosched()
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		return resourceGrowthSample{Goroutines: runtime.NumGoroutine(), HeapAlloc: stats.HeapAlloc}
	}

	for range warmup {
		action()
	}
	_ = sample() // settle after warm-up, before the measured floor is taken

	samples := make([]resourceGrowthSample, 0, iterations)
	for range iterations {
		action()
		samples = append(samples, sample())
	}

	floor, final := samples[0], samples[len(samples)-1]
	goroutineGrowth := final.Goroutines - floor.Goroutines
	// A genuine per-repetition leak scales with the repetition count; one
	// or two incidental extra goroutines left by the runtime or a test
	// harness do not. Requiring growth to reach half the iteration count is
	// what makes this a trend test rather than an absolute count.
	goroutineGrowing := goroutineGrowth > 0 && goroutineGrowth >= (iterations+1)/2

	heapGrowthRatio := 0.0
	switch {
	case floor.HeapAlloc > 0:
		heapGrowthRatio = float64(int64(final.HeapAlloc)-int64(floor.HeapAlloc)) / float64(floor.HeapAlloc)
	case final.HeapAlloc > 0:
		heapGrowthRatio = 1
	}
	nonDecreasing := 0
	for i := 1; i < len(samples); i++ {
		if samples[i].HeapAlloc >= samples[i-1].HeapAlloc {
			nonDecreasing++
		}
	}
	// A majority of consecutive steps must fail to give memory back, and the
	// net change across the whole run must clear a real threshold, so a
	// single GC-timing blip cannot flip the verdict on its own.
	trending := len(samples) < 2 || float64(nonDecreasing) >= float64(len(samples)-1)*0.75
	heapGrowing := trending && heapGrowthRatio >= 0.25 && final.HeapAlloc > floor.HeapAlloc

	report := resourceGrowthReport{
		Samples: samples, GoroutineGrowth: goroutineGrowth, HeapGrowthRatio: heapGrowthRatio,
		GoroutineGrowing: goroutineGrowing, HeapGrowing: heapGrowing,
	}
	report.Detail = fmt.Sprintf(
		"goroutines %d -> %d over %d repetition(s) (growth %d, flagged=%v); "+
			"heap %d -> %d bytes (ratio %.2f, flagged=%v)",
		floor.Goroutines, final.Goroutines, iterations, goroutineGrowth, goroutineGrowing,
		floor.HeapAlloc, final.HeapAlloc, heapGrowthRatio, heapGrowing)
	return report
}

// resourceNames renders a declaration's resources for evidence, one line per
// resource naming its kind and the release path this stage found for it.
func resourceNames(resources []pipeline.DeclaredResource) []string {
	names := make([]string, 0, len(resources))
	for _, resource := range resources {
		names = append(names, fmt.Sprintf("%s (%s) via %s",
			resource.Name, resource.Kind, resource.ReleasePath))
	}
	return names
}

// checkResourceLifetimeWithRunner is checkResourceLifetime with its
// subprocess runner and its growth measurer both injectable, so a test can
// exercise the static half without shelling out to `go test` at all, and can
// prove the dynamic half is never even consulted once the static half has
// already failed.
// checkResourceLifetime is the stage's production form: the WithRunner
// variant with the real growth detector, named exactly as the Checks table
// declares it so a reader chasing the ledger row lands on the function that
// decided it.
func checkResourceLifetime(
	ctx context.Context, worktree string, runner verificationStageRunner,
) stageOutcome {
	return checkResourceLifetimeWithRunner(ctx, worktree, runner, measureResourceGrowth)
}

// Interface (PIPE-163l).
//
// Population: produced non-test functions containing a locally assigned
// variable that some statement RELEASES through the closed vocabulary
// (Close, Commit, Rollback, Wait, or a directly-called cancel/release/stop),
// validated through pipeline.DeclareResourcesAndEffects. Upstream facts:
// producedGoFiles' git-status view of what this run wrote, and PIPE-023's
// accessor for the declaration shape. Outputs: held (every candidate
// releases on every path the static walk reaches, plus the repetition half's
// own separately-statused result), broke (a path leaves a resource
// unreleased, or measured unreclaimed growth), or a typed empty-population
// Evidence (PIPE-164e envelope): population resources_examined with
// established_by, carrying resources_derivation on the skip -- the typed
// "not-derived: <why>" form of the release-keyed blindness below;
// claims_measured / claims_unmeasured naming the static half as measured and
// both the coordinator-not-produced-program sampling and the never-released
// resource as unmeasured; Extra keeps functions_examined and, on the verdict
// paths, resources, repetitions, repetitions_succeeded, growth,
// growth_status and measures. resources_declared and a bare "violations"
// were collapsed away in the PIPE-164e closeout: the first duplicated
// resources_examined exactly, and the second is now resource_violations,
// which names the subject a reader would otherwise have to guess. Both
// were confirmed unadopted through pipeline.AdoptedKeyReader, pinned in
// pipe163i_key_adoption_test.go.
//
// THE POPULATION IS KEYED ON THE RELEASE, WHICH IS THE BLIND SPOT. A
// resource acquired and never released anywhere produces no candidate, so
// the worst case this stage names is the one case it cannot see. The skip
// says what the scan read rather than asserting the program has no resource,
// and records that inversion in population_derivation; closing it needs the
// acquisition-side PIPE-023 declaration this stage's Unestablished entry in
// internal/pipeline/checks.go already names.
//
// THE TWO HALVES MEASURE DIFFERENT SUBJECTS. The static half is about the
// produced source. The dynamic half samples THIS process's goroutines and
// heap across repeated verification passes of the module -- stated in the
// measures key, not implied -- and growth_status says whether those passes
// actually ran, because an action that failed every time leaves the same
// flat trace a clean one does.
func checkResourceLifetimeWithRunner(
	ctx context.Context,
	worktree string,
	runner verificationStageRunner,
	growth func(iterations int, action func()) resourceGrowthReport,
) stageOutcome {
	analysis, err := analyzeResourceLifetime(worktree)
	if err != nil {
		return broke("the produced source could not be parsed: "+err.Error(), nil)
	}
	resources := analysis.Declaration.DeclaredResources()
	if len(resources) == 0 {
		// PIPE-163i. What this scan establishes is narrower than what the
		// skip used to claim. candidateResourceReleases only records a
		// candidate once it has already found a release call on a locally
		// assigned variable, so the population is keyed on the RELEASE, not
		// on the acquisition: a program that opens a file and never closes it
		// anywhere produces no candidate at all. The single worst case this
		// stage exists to catch is the one case its own scan cannot see, and
		// saying "there is no declared resource" converted that blindness
		// into a fact about the program. It says what it read instead, and
		// records the derivation beside it, the same way stage 46 records
		// that its secret count is the absence of a deriver (PIPE-163c).
		//
		// Turning the scan around needs an acquisition-side derivation
		// nothing provides -- PIPE-023's declarations are not stored for this
		// stage to read, which is this stage's own Unestablished entry in
		// internal/pipeline/checks.go. The typed authority stays: an empty
		// population of released variables IS mechanically established, and
		// the population field now names which population that is.
		return skippedEnvelope(fmt.Sprintf(
			"scanned %d produced function(s) and found no variable released "+
				"through the known vocabulary (Close, Commit, Rollback, Wait, "+
				"or a directly-called cancel/release/stop func value), so this "+
				"stage has no release path to verify; a resource this program "+
				"acquires and never releases at all produces no candidate for "+
				"this scan and is not covered by that",
			analysis.FunctionsScanned),
			pipeline.StageEvidence{
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "produced variables released through the known release vocabulary",
					EstablishedBy: "release-vocabulary scan of every produced function",
				},
				// PIPE-164e: the blindness this skip discloses is exactly what
				// the Derivation axis is for, so it stops being prose under a
				// writer-local key and becomes the typed "not-derived: <why>"
				// form. The subject is the RESOURCES -- the population the gate
				// quantifies over -- not the functions, which really were
				// scanned and are reported beside it.
				Population: &pipeline.StagePopulation{
					Subject: "resources", Examined: 0,
					Derivation: pipeline.NotDerived(
						"keyed on the release call, not the acquisition; " +
							"nothing derives a PIPE-023 resource declaration " +
							"for this stage to read, so an acquired-and-never-" +
							"released resource is invisible to this population"),
				},
				Extra: map[string]any{
					"functions_examined": analysis.FunctionsScanned,
				},
			})
	}

	var violations []resourceViolation
	for _, candidate := range analysis.Candidates {
		function, ok := analysis.ByFunction[candidate.Function]
		if !ok {
			continue
		}
		violations = append(violations,
			resourceViolationsIn(analysis.FileSet, function, candidate)...)
	}
	if len(violations) > 0 {
		details := make([]string, 0, len(violations))
		for _, violation := range violations {
			details = append(details, fmt.Sprintf("%s: %s", violation.Resource, violation.Path))
		}
		sort.Strings(details)
		return brokeEnvelope(fmt.Sprintf(
			"%d of %d declared resource(s) are not released on every path: %s",
			len(violations), len(resources), strings.Join(details, "; ")),
			pipeline.StageEvidence{
				Population: &pipeline.StagePopulation{
					Subject: "resources", Examined: len(resources),
					Derivation:    pipeline.DerivationDerived,
					EstablishedBy: "release-vocabulary scan of every produced function",
				},
				Extra: map[string]any{
					// PIPE-164e closeout: resources_declared was the same integer
					// as resources_examined, which the population already writes.
					// resource_violations names its subject, because a bare
					// "violations" is the shape the vocabulary sweep flagged on
					// "failures": a name two stages could write over two different
					// populations, which a reader would then join to nothing.
					"resource_violations": details,
				},
			})
	}

	const repetitions = 20
	// PIPE-163i: the repeated action's own outcome was discarded -- all four
	// return values, success and error alike. A module that does not compile
	// fails this command twenty times in a row, allocates almost nothing
	// doing so, and leaves exactly the flat goroutine and heap trace a clean
	// program leaves; the stage then credited "20 repeated verification
	// passes show no unreclaimed growth" to twenty passes that never ran.
	// Counting them is what lets the verdict say whether the trend it
	// measured was a trend across anything at all.
	attempted, succeeded := 0, 0
	report := growth(repetitions, func() {
		attempted++
		_, ok, _, runErr := runner(ctx, worktree, "resource-lifetime",
			[]string{"test", "-run", "^$", "-count=1", "./..."}, 20*time.Second)
		if ok && runErr == nil {
			succeeded++
		}
	})
	// Only a measurement this function actually drove is downgraded. A
	// caller-injected growth measurer that never invokes the action at all
	// is supplying its own evidence, and second-guessing it from a
	// repetition count this function never observed would be inventing a
	// fact rather than reading one.
	growthStatus := ResourceMeasured
	if attempted > 0 && succeeded == 0 {
		growthStatus = ResourceUnmeasured
	}
	// PIPE-164e. The two halves land in the claims ledger as what they are:
	// the static release-path analysis really did examine every produced
	// function, and the repetition half measures THIS process rather than the
	// produced program -- a disclaimer that lived in the "measures" prose and
	// is now a named unmeasured claim, joinable across stages.
	claims := &pipeline.StageClaims{
		Measured: []string{fmt.Sprintf(
			"release on every path the static analysis reaches, for %d "+
				"declared resource(s)", len(resources))},
		Unmeasured: []string{
			"the produced program's own process: the repetition half samples " +
				"the coordinator's goroutines and heap, not the produced " +
				"program's -- see this stage's Unestablished entry in " +
				"internal/pipeline/checks.go",
			"resources this program acquires and never releases: the " +
				"population is keyed on the release call",
		},
	}
	if growthStatus == ResourceMeasured {
		claims.Measured = append(claims.Measured, fmt.Sprintf(
			"goroutine and heap growth across %d of %d repeated verification "+
				"passes", succeeded, repetitions))
	} else {
		claims.Unmeasured = append(claims.Unmeasured, fmt.Sprintf(
			"goroutine and heap growth under repetition: none of the %d "+
				"verification passes succeeded", repetitions))
	}
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject: "resources", Examined: len(resources),
			Derivation:    pipeline.DerivationDerived,
			EstablishedBy: "release-vocabulary scan of every produced function",
		},
		Claims: claims,
		Extra: map[string]any{
			"resources":             resourceNames(resources),
			"repetitions":           repetitions,
			"repetitions_succeeded": succeeded,
			"growth":                report.Detail,
			"growth_status":         string(growthStatus),
			"measures": fmt.Sprintf(
				"the coordinator's own goroutines and heap across %d repeated "+
					"verification passes of the module holding these resources, "+
					"not yet the produced program's own process directly -- see "+
					"this stage's Unestablished entry in internal/pipeline/checks.go",
				repetitions),
		},
	}
	if growthStatus == ResourceUnmeasured {
		// Held on the static half alone, which really did examine every
		// release path, and explicitly NOT on the dynamic half. Failing here
		// would fail a correct produced program for a harness that could not
		// run; claiming the passes happened is what this fix exists to stop.
		return heldEnvelope(fmt.Sprintf(
			"%d resource(s) release on every path this stage's static "+
				"analysis reaches; the repetition half is unmeasured -- none "+
				"of the %d verification passes it repeats actually "+
				"succeeded, so its flat goroutine and heap trace says "+
				"nothing about this program", len(resources), repetitions),
			envelope)
	}
	if report.GoroutineGrowing || report.HeapGrowing {
		return brokeEnvelope(fmt.Sprintf(
			"%d resource(s) release on every path this stage's static "+
				"analysis reaches, but %d of %d repeated verification passes "+
				"show unreclaimed growth: %s",
			len(resources), succeeded, repetitions, report.Detail), envelope)
	}
	return heldEnvelope(fmt.Sprintf(
		"%d resource(s) release on every path this stage's static analysis "+
			"reaches, and %d of %d repeated verification passes show no "+
			"unreclaimed goroutine or heap growth",
		len(resources), succeeded, repetitions), envelope)
}
