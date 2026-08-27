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
	"slices"
	"sort"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

// checkMoleculeMutation is PIPE-028's molecule-mutation performer: it shows
// that a composition's own tests detect a composition defect, not only an
// atom defect.
//
// atom-mutation (checkMutations, agent_stage_mutation.go) plants a mutant by
// replacing one operator inside a single function's own body. That proves
// the atom's tests notice a broken atom; it says nothing about whether the
// tests notice broken WIRING between atoms that individually still work. This
// check plants a mutant in the wiring itself -- an argument order swapped
// between two parameters the callee declares with the same type, a call
// dropped from a sequence, two adjacent calls whose order is swapped, or one
// composed unit substituted for another sharing its exact signature -- and
// asks whether the composition's own tests (molecule-tests, PIPE-016, and
// molecule-property-tests, PIPE-027) notice.
//
// Candidates come only from atomsAndMolecules' molecule set: a function that
// calls nothing has no wiring to perturb, so an atom contributes zero
// candidates by construction. That is what makes this stage's evidence about
// something new rather than a second measurement of atom-mutation's own
// claim -- see checkMoleculeMutationDoesNotAcceptAnAtom in this package's
// test file.
//
// This is deliberately a second, independent mutation-execution path rather
// than being routed through checkMutationsShared (PIPE-107): that store
// exists to deduplicate two callers asking the SAME question -- atom-level
// operator mutation over the same worktree content and attribution -- so the
// critic and the ledger's atom-mutation gate pay for one whole-suite
// execution rather than two. Composition mutation asks a structurally
// different question over a disjoint candidate set, which is exactly the
// case PIPE-033 and PIPE-037 already establish the precedent for: a
// dependency-audit finding and a security finding are different claims with
// different remedies and must not be collapsed into one evidence identity.
// checkMutations is not called from here, and this file adds no second
// caller of it -- only a second, distinct check, which the ticket asks for.
//
// Classification happens before scoring, structurally: every sampled
// candidate is Classify()-ed into planning.MutationScoringLedger before the
// baseline suite is even run, and the ledger refuses both a Classify call
// after Score() and a Score() call over an outcome with no classification
// (internal/planning/mutation_classification.go), which is what keeps a
// surviving mutant from ever being quietly reclassified as equivalent to
// rescue a score.
// Interface (PIPE-163l).
//
// Population: composition mutants over the wiring of the attributed
// molecules. Two different questions produce two different candidate scopes,
// and conflating them is what emptied this stage on rung 6. Call-drop and
// call-reorder ask whether the ORDER and PRESENCE of effects matter, so they
// range over bare expression statements -- the only thing that can be dropped
// or moved. Argument-swap asks whether a test would notice two same-typed
// arguments exchanged, which has nothing to do with whether the caller keeps
// the result, so it ranges over every call in the body: assigned, returned,
// or nested. Call-substitute stays with the sequence.
// Outputs: broke naming survivors, held when every viable composition mutant
// was killed, or a typed empty-population skip -- which now means what it
// says. It previously reported that none of a molecule wiring was worth
// mutating whenever the composition used its callees results, which is how
// Go compositions are normally written.
//
// Equivalence: a mutant inside a branch the language makes unreachable is
// carried as mechanically equivalent rather than as an obligation nothing
// could satisfy, the same rule atom-mutation and path-coverage apply.
func (execution *AgentExecution) checkMoleculeMutation(
	ctx context.Context,
	worktree string,
	attribution changeAttribution,
) stageOutcome {
	functions, err := attributedFunctions(worktree, attribution)
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	_, molecules := atomsAndMolecules(functions)
	if len(molecules) == 0 {
		return skippedEmptyPopulation(
			"the run produced no molecule to mutate",
			"molecules among the attributed functions",
			"atom/molecule classification of the parsed produced source")
	}

	declared := make(map[string]bool, len(functions))
	byName := make(map[string]producedFunction, len(functions))
	for _, function := range functions {
		declared[function.Name] = true
		byName[function.Name] = function
	}

	moleculesByFile := map[string][]producedFunction{}
	for _, molecule := range molecules {
		moleculesByFile[molecule.File] = append(moleculesByFile[molecule.File], molecule)
	}
	var files []string
	for file := range moleculesByFile {
		files = append(files, file)
	}
	sort.Strings(files)

	var discovered []compositionMutationCandidate
	for _, file := range files {
		discovered = append(discovered, discoverCompositionMutationCandidates(
			worktree, file, attribution, moleculesByFile[file], declared, byName)...)
	}
	sort.Slice(discovered, func(first, second int) bool {
		if discovered[first].File != discovered[second].File {
			return discovered[first].File < discovered[second].File
		}
		if discovered[first].Line != discovered[second].Line {
			return discovered[first].Line < discovered[second].Line
		}
		return discovered[first].Kind < discovered[second].Kind
	})

	var candidates []compositionMutationCandidate
	var equivalent []string
	for _, candidate := range discovered {
		if candidate.EquivalentReason == "" {
			candidates = append(candidates, candidate)
			continue
		}
		equivalent = append(equivalent, fmt.Sprintf(
			"%s:%d in %s: %s (%s); original `%s`; mutant `%s`",
			candidate.File, candidate.Line, candidate.Function,
			candidate.EquivalentReason, candidate.Kind,
			candidate.Original, candidate.Mutated))
	}
	if len(candidates) == 0 {
		if len(equivalent) > 0 {
			// LEFT BARE DELIBERATELY, and flagged. This skip is structurally
			// the same shape as the one just below -- a population the run
			// scanned and found empty (the viable, non-equivalent mutants) --
			// but only the one below carries an authority. Adding one here
			// would change whether the evidence bundle fails this row closed,
			// which is a governance decision the pending 163o ruling owns,
			// not a side effect of a mechanical migration (PIPE-164c).
			return skippedEnvelope(fmt.Sprintf(
				"all %d discovered composition mutation(s) were mechanically "+
					"proven equivalent", len(equivalent)),
				pipeline.StageEvidence{
					Population: &pipeline.StagePopulation{
						Subject:    "molecules",
						Examined:   len(molecules),
						Derivation: pipeline.DerivationDerived,
					},
					Extra: map[string]any{
						"composition_mutations_candidates":            len(discovered),
						"composition_mutations_equivalent_structural": len(equivalent),
						"equivalent_composition_mutants":              equivalent,
						"mutation_policy":                             "composition-wiring-sample-v1",
					},
				})
		}
		// Population AND Skip together -- the case evidence.go's own doc
		// comment names this stage for: the count of molecules it examined,
		// beside the authority under which it then declined.
		return skippedEnvelope("the run produced molecules but none of their "+
			"wiring was worth mutating",
			pipeline.StageEvidence{
				Population: &pipeline.StagePopulation{
					Subject:    "molecules",
					Examined:   len(molecules),
					Derivation: pipeline.DerivationDerived,
				},
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "composition mutants over the produced molecules' wiring",
					EstablishedBy: "composition-mutation candidate discovery over the parsed produced source",
				},
			})
	}

	const maximumMutations = 12
	sample := sampleCompositionCandidates(candidates, maximumMutations)

	// Classify before scoring (R38-TEST-001), and before the baseline suite
	// even runs: every sampled composition mutant is a genuine behavioral
	// obligation the moment it is chosen, not a judgment made with knowledge
	// of whether it survives.
	ledger := planning.NewMutationScoringLedger()
	ids := make([]string, len(sample))
	for index, candidate := range sample {
		id := fmt.Sprintf("%s:%d:%s:%d", candidate.File, candidate.Line, candidate.Kind, index)
		ids[index] = id
		if classifyErr := ledger.Classify(id, planning.ClassificationDistinct); classifyErr != nil {
			return broke("a composition mutant could not be classified before "+
				"scoring: "+classifyErr.Error(), nil)
		}
	}

	const threshold = 50.0
	baselineStarted := time.Now()
	if execution.suiteRejectsWithin(ctx, worktree, mutationSuiteTimeout) {
		return broke("the unmutated baseline suite failed, so composition "+
			"mutation evidence cannot distinguish a planted defect", nil)
	}
	baselineDuration := time.Since(baselineStarted)
	suiteBudget := adaptiveMutationSuiteTimeout(baselineDuration)

	applied, caught, discardedUncompilable, evaluated := 0, 0, 0, 0
	var survivors []string
	var survivorSites []string
	kindCounts := map[string]int{}
	for index, candidate := range sample {
		evaluated++
		path := filepath.Join(worktree, candidate.File)
		original, mutated, mutateErr := applyCompositionMutation(path, candidate)
		if mutateErr != nil {
			continue
		}
		if writeErr := os.WriteFile(path, mutated, 0o600); writeErr != nil {
			continue
		}

		if !execution.worktreeBuilds(ctx, worktree) {
			discardedUncompilable++
			if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
				return broke("a composition mutation could not be undone, so "+
					"the worktree may hold deliberately broken code: "+
					restoreErr.Error(), nil)
			}
			continue
		}

		applied++
		kindCounts[string(candidate.Kind)]++
		outcome := planning.MutantSurvived
		if execution.suiteRejectsWithin(ctx, worktree, suiteBudget) {
			caught++
			outcome = planning.MutantCaught
		} else {
			survivorSites = append(survivorSites,
				fmt.Sprintf("%s:%d", candidate.File, candidate.Line))
			survivors = append(survivors, fmt.Sprintf(
				"%s:%d in %s: %s (%s); original `%s`; mutant `%s`",
				candidate.File, candidate.Line, candidate.Function, candidate.Why,
				candidate.Kind, candidate.Original, candidate.Mutated))
		}
		if recordErr := ledger.RecordOutcome(ids[index], outcome); recordErr != nil {
			return broke("a composition mutant's outcome could not be "+
				"recorded: "+recordErr.Error(), nil)
		}
		if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
			return broke("a composition mutation could not be undone, so the "+
				"worktree may hold deliberately broken code: "+
				restoreErr.Error(), nil)
		}
	}

	// molecules_examined is now written by the envelope's own population
	// rather than by hand; the spelling is unchanged, which is the point of
	// flattening (PIPE-164c).
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject:    "molecules",
			Examined:   len(molecules),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "atom/molecule classification of the attributed " +
				"produced source",
		},
	}
	evidenceBase := map[string]any{
		"composition_mutations_candidates":             len(discovered),
		"composition_mutations_sampled":                len(sample),
		"composition_mutations_evaluated":              evaluated,
		"composition_mutations_unrun":                  len(sample) - evaluated,
		"composition_mutations_applied":                applied,
		"composition_mutations_caught":                 caught,
		"composition_mutations_discarded_uncompilable": discardedUncompilable,
		"composition_mutations_equivalent_structural":  len(equivalent),
		"equivalent_composition_mutants":               equivalent,
		"composition_mutation_kind_counts":             kindCounts,
		"mutation_score_threshold_percent":             threshold,
		"suite_baseline_milliseconds":                  baselineDuration.Milliseconds(),
		"suite_adaptive_timeout_milliseconds":          suiteBudget.Milliseconds(),
		"mutation_policy":                              "composition-wiring-sample-v1",
		"attribution_established":                      attribution.Established,
	}
	for key, value := range envelope.Flatten() {
		evidenceBase[key] = value
	}
	if applied == 0 {
		if discardedUncompilable > 0 {
			return skippedWith(fmt.Sprintf(
				"every sampled composition mutation (%d) failed to build, so "+
					"none of them ever reached the suite", discardedUncompilable),
				evidenceBase)
		}
		return skippedWith("none of the sampled composition mutations could "+
			"be planted", evidenceBase)
	}

	score, scoreErr := ledger.Score()
	if scoreErr != nil {
		return broke("composition mutation scoring failed: "+scoreErr.Error(), evidenceBase)
	}
	evidenceBase["score_percent"] = score.Percent
	evidenceBase["ledger_distinct"] = score.Distinct
	evidenceBase["ledger_distinct_caught"] = score.DistinctCaught
	evidenceBase["ledger_unknown"] = score.Unknown
	evidenceBase["survivor_sites"] = survivorSites
	evidenceBase["survivors"] = survivors

	if score.Percent < threshold || len(survivors) > 0 {
		detail := fmt.Sprintf(
			"the composition's own tests caught %d of %d deliberate wiring "+
				"defects (%.0f%%; threshold %.0f%%); %d behaviorally distinct "+
				"survivor(s) remain: %s",
			caught, applied, score.Percent, threshold, len(survivors),
			joinNonEmpty(survivors))
		return broke(detail, evidenceBase)
	}
	return held(fmt.Sprintf(
		"the composition's own tests caught %d of %d viable composition "+
			"mutants (%.0f%%) across %d molecule(s), meeting the %.0f%% "+
			"threshold; %d surviving candidate(s) remain explicit review "+
			"feedback", caught, applied, score.Percent, len(molecules),
		threshold, len(survivors)), evidenceBase)
}

// joinNonEmpty is strings.Join with the one separator this file needs,
// factored out only so the detail string above stays inside the line-length
// discipline the rest of this package's evidence messages follow.
func joinNonEmpty(values []string) string {
	joined := ""
	for index, value := range values {
		if index > 0 {
			joined += "; "
		}
		joined += value
	}
	return joined
}

// compositionMutationKind names one of the four ways PIPE-028 perturbs a
// molecule's own wiring, as distinct from atom-mutation's operator-level
// perturbation of a single function's body.
type compositionMutationKind string

const (
	// compositionMutationArgumentSwap swaps two of a call's arguments at
	// positions the callee's own declared parameter list gives the identical
	// type, so the swap is never merely a type error the compiler catches
	// for free.
	compositionMutationArgumentSwap compositionMutationKind = "argument-swap"
	// compositionMutationCallDrop removes one call, as a bare statement,
	// from a sequence of calls a molecule makes.
	compositionMutationCallDrop compositionMutationKind = "call-drop"
	// compositionMutationCallReorder swaps two adjacent calls in a sequence.
	compositionMutationCallReorder compositionMutationKind = "call-reorder"
	// compositionMutationCallSubstitute replaces a call to one declared,
	// receiverless function with a call to another declared in the same
	// file that shares its exact parameter and result signature.
	compositionMutationCallSubstitute compositionMutationKind = "call-substitute"
)

// compositionMutationEdit is one byte-level replacement checkMoleculeMutation
// applies against a freshly re-read copy of a produced source file.
//
// Expected is re-checked at apply time, the same discipline mutateAtOffset
// (agent_stage_mutation.go) uses for atom-mutation's single-token splices:
// discovery and application are separated by every earlier candidate's own
// write-and-restore cycle, so a mismatch means the file changed out from
// under this run and the candidate is refused rather than spliced in blind.
type compositionMutationEdit struct {
	Start, End  int
	Expected    string
	Replacement string
}

// compositionMutationCandidate is one place a molecule's wiring can be
// perturbed while every individual atom it composes is left untouched.
type compositionMutationCandidate struct {
	File     string
	Function string
	Line     int
	Kind     compositionMutationKind
	Why      string
	Edits    []compositionMutationEdit
	Original string
	Mutated  string
	// EquivalentReason is non-empty only for a mechanically proven
	// no-observable-difference candidate (see the call-reorder purity check
	// below), mirroring atom-mutation's own EquivalentReason field: the
	// candidate stays visible in evidence but is never scored as a defect a
	// black-box test could somehow be expected to detect.
	EquivalentReason string
}

// discoverCompositionMutationCandidates walks one file's molecules -- exactly
// the set atomsAndMolecules classified as composing others -- and returns
// every composition mutation PIPE-028 knows how to plant, restricted to
// lines attribution (PIPE-114) says this run changed.
//
// Candidates are drawn only from a bare-statement call sequence (an
// *ast.ExprStmt wrapping an *ast.CallExpr, its result fully discarded): that
// is what makes "a sequence" and "adjacent calls whose order matters" well
// defined without needing a full data-flow analysis, and it is a strictly
// narrower set than "every call a molecule makes," which is the safe
// direction for a gate whose claim is that something was examined.
func discoverCompositionMutationCandidates(
	worktree, file string,
	attribution changeAttribution,
	molecules []producedFunction,
	declared map[string]bool,
	byName map[string]producedFunction,
) []compositionMutationCandidate {
	source, err := os.ReadFile(filepath.Join(worktree, file))
	if err != nil {
		return nil
	}
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, file, source, parser.ParseComments)
	if err != nil {
		return nil
	}
	imports := importMap(parsed)

	// The same claim the atom-mutation and coverage gates already honor: a
	// mutant inside a branch the language itself makes unreachable cannot be
	// killed by any test, so it is carried as equivalent rather than as a
	// hard obligation nothing could ever satisfy.
	exempted := map[string]map[int]bool{}
	markUnreachableDirectives(exempted, file, fileSet, parsed)

	wanted := make(map[string]bool, len(molecules))
	for _, molecule := range molecules {
		wanted[molecule.Name] = true
	}

	var candidates []compositionMutationCandidate
	for _, declaration := range parsed.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if !ok || function.Body == nil || !wanted[function.Name.Name] {
			continue
		}
		candidates = append(candidates, discoverWithinMolecule(
			source, fileSet, file, function, attribution, declared, byName,
			imports, exempted[file])...)
	}
	return candidates
}

// allDeclaredCalls returns every call in a body whose callee resolves to a
// function this run declared, wherever it appears -- assigned, returned,
// nested in an expression, or standing alone. moleculeCallStatement above is
// the narrower sequence view the ordering mutants need.
func allDeclaredCalls(
	body *ast.BlockStmt, imports map[string]string, declared map[string]bool,
) []moleculeCallStatement {
	var found []moleculeCallStatement
	ast.Inspect(body, func(node ast.Node) bool {
		call, ok := node.(*ast.CallExpr)
		if !ok {
			return true
		}
		if callee, resolved := resolveDeclaredCallee(call, imports, declared); resolved {
			found = append(found, moleculeCallStatement{call: call, callee: callee})
		}
		return true
	})
	return found
}

// moleculeCallStatement is one bare-statement call this molecule makes to
// another declared function, in source order.
type moleculeCallStatement struct {
	stmt   *ast.ExprStmt
	call   *ast.CallExpr
	callee string
}

// discoverWithinMolecule finds every composition mutation candidate inside
// one molecule's own body.
func discoverWithinMolecule(
	source []byte,
	fileSet *token.FileSet,
	file string,
	function *ast.FuncDecl,
	attribution changeAttribution,
	declared map[string]bool,
	byName map[string]producedFunction,
	imports map[string]string,
	exemptedLines map[int]bool,
) []compositionMutationCandidate {
	var calls []moleculeCallStatement
	for _, statement := range function.Body.List {
		exprStatement, ok := statement.(*ast.ExprStmt)
		if !ok {
			continue
		}
		call, ok := exprStatement.X.(*ast.CallExpr)
		if !ok {
			continue
		}
		callee, resolved := resolveDeclaredCallee(call, imports, declared)
		if !resolved {
			continue
		}
		calls = append(calls, moleculeCallStatement{exprStatement, call, callee})
	}
	// EVERY CALL, NOT ONLY THE ONES WHOSE RESULT IS THROWN AWAY.
	//
	// The sequence above is bare expression statements, which is what
	// call-drop and call-reorder are about: those mutants ask whether the
	// ORDER and PRESENCE of effects matter, and only a statement can be
	// dropped or moved. Argument swap asks something else entirely -- whether
	// a test would notice two same-typed arguments exchanged -- and that
	// question has nothing to do with whether the caller keeps the result.
	//
	// Restricting the whole discovery to bare statements meant an idiomatic
	// Go composition produced no candidates at all: width := Span(low, high)
	// is an assignment, return format(parse(x)) is a return, and a call in an
	// if-statement initialiser is neither. Rung 6 reported "the run produced
	// molecules but none of their wiring was worth mutating" about exactly
	// that shape -- a sentence that reads as a judgment and was a syntactic
	// accident.
	swappable := allDeclaredCalls(function.Body, imports, declared)
	if len(calls) == 0 && len(swappable) == 0 {
		return nil
	}

	position := func(pos token.Pos) token.Position { return fileSet.Position(pos) }
	spanText := func(start, end int) string {
		if start < 0 || end > len(source) || start > end {
			return ""
		}
		return string(source[start:end])
	}

	var candidates []compositionMutationCandidate
	bare := make(map[*ast.CallExpr]bool, len(calls))
	for _, entry := range calls {
		bare[entry.call] = true
	}
	for _, entry := range swappable {
		if bare[entry.call] {
			// Covered by the sequence loop below, which emits the same
			// argument-swap candidate alongside this call's own drop,
			// substitute and reorder mutants.
			continue
		}
		line := position(entry.call.Pos()).Line
		if !attribution.TouchesLine(file, line) {
			continue
		}
		callee, known := byName[entry.callee]
		if !known || len(entry.call.Args) != len(callee.Parameters) {
			continue
		}
		first, second, found := compatibleArgumentPair(callee.Parameters)
		if !found {
			continue
		}
		argFirst, argSecond := entry.call.Args[first], entry.call.Args[second]
		startFirst := position(argFirst.Pos()).Offset
		endFirst := position(argFirst.End()).Offset
		startSecond := position(argSecond.Pos()).Offset
		endSecond := position(argSecond.End()).Offset
		textFirst := spanText(startFirst, endFirst)
		textSecond := spanText(startSecond, endSecond)
		if textFirst == "" || textSecond == "" || textFirst == textSecond {
			continue
		}
		candidate := compositionMutationCandidate{
			File: file, Function: function.Name.Name, Line: line,
			Kind: compositionMutationArgumentSwap,
			Why: fmt.Sprintf(
				"arguments %d and %d of the call to %s, both declared %s, "+
					"were swapped",
				first, second, entry.callee, callee.Parameters[first]),
			Edits: []compositionMutationEdit{
				{startFirst, endFirst, textFirst, textSecond},
				{startSecond, endSecond, textSecond, textFirst},
			},
			Original: fmt.Sprintf("%s(%s, %s)", entry.callee, textFirst, textSecond),
			Mutated:  fmt.Sprintf("%s(%s, %s)", entry.callee, textSecond, textFirst),
		}
		if exemptedLines[line] {
			candidate.EquivalentReason = "the call sits inside a branch the " +
				"language itself makes unreachable, so no test can drive the " +
				"state that would distinguish the mutant"
		}
		candidates = append(candidates, candidate)
	}
	for index, entry := range calls {
		line := position(entry.stmt.Pos()).Line
		if !attribution.TouchesLine(file, line) {
			continue
		}
		exempt := exemptedLines[line]

		// call-drop: the whole statement is removed.
		start, end := position(entry.stmt.Pos()).Offset, position(entry.stmt.End()).Offset
		text := spanText(start, end)
		if text != "" {
			candidate := compositionMutationCandidate{
				File: file, Function: function.Name.Name, Line: line,
				Kind: compositionMutationCallDrop,
				Why: fmt.Sprintf(
					"the call to %s was removed from the sequence", entry.callee),
				Edits:    []compositionMutationEdit{{start, end, text, ""}},
				Original: text, Mutated: "",
			}
			if exempt {
				candidate.EquivalentReason = "the statement sits inside a " +
					"branch the language itself makes unreachable, so no " +
					"test can drive the state that would distinguish the mutant"
			}
			candidates = append(candidates, candidate)
		}

		// argument-swap: two positional arguments the callee's own contract
		// declares with the identical type.
		if callee, ok := byName[entry.callee]; ok &&
			len(entry.call.Args) == len(callee.Parameters) {
			if first, second, found := compatibleArgumentPair(callee.Parameters); found {
				argFirst, argSecond := entry.call.Args[first], entry.call.Args[second]
				startFirst := position(argFirst.Pos()).Offset
				endFirst := position(argFirst.End()).Offset
				startSecond := position(argSecond.Pos()).Offset
				endSecond := position(argSecond.End()).Offset
				textFirst := spanText(startFirst, endFirst)
				textSecond := spanText(startSecond, endSecond)
				if textFirst != "" && textSecond != "" && textFirst != textSecond {
					candidates = append(candidates, compositionMutationCandidate{
						File: file, Function: function.Name.Name, Line: line,
						Kind: compositionMutationArgumentSwap,
						Why: fmt.Sprintf(
							"arguments %d and %d of the call to %s, both "+
								"declared %s, were swapped",
							first, second, entry.callee, callee.Parameters[first]),
						Edits: []compositionMutationEdit{
							{startFirst, endFirst, textFirst, textSecond},
							{startSecond, endSecond, textSecond, textFirst},
						},
						Original: fmt.Sprintf("%s(%s, %s)", entry.callee, textFirst, textSecond),
						Mutated:  fmt.Sprintf("%s(%s, %s)", entry.callee, textSecond, textFirst),
					})
				}
			}
		}

		// call-substitute: another declared, same-file, receiverless
		// function sharing the exact signature.
		if callee, ok := byName[entry.callee]; ok && callee.ReceiverType == "" {
			if substitute, found := substituteCandidate(file, entry.callee, callee, byName); found {
				if identifier, ok := entry.call.Fun.(*ast.Ident); ok {
					identStart := position(identifier.Pos()).Offset
					identEnd := position(identifier.End()).Offset
					identText := spanText(identStart, identEnd)
					if identText == entry.callee {
						candidates = append(candidates, compositionMutationCandidate{
							File: file, Function: function.Name.Name, Line: line,
							Kind: compositionMutationCallSubstitute,
							Why: fmt.Sprintf(
								"the call to %s was substituted with %s, "+
									"which declares the identical signature",
								entry.callee, substitute),
							Edits: []compositionMutationEdit{
								{identStart, identEnd, identText, substitute},
							},
							Original: identText, Mutated: substitute,
						})
					}
				}
			}
		}

		// call-reorder: this call and the very next one in the same
		// sequence.
		if index+1 < len(calls) {
			next := calls[index+1]
			nextLine := position(next.stmt.Pos()).Line
			if attribution.TouchesLine(file, nextLine) {
				startFirst := position(entry.stmt.Pos()).Offset
				endFirst := position(entry.stmt.End()).Offset
				startSecond := position(next.stmt.Pos()).Offset
				endSecond := position(next.stmt.End()).Offset
				textFirst := spanText(startFirst, endFirst)
				textSecond := spanText(startSecond, endSecond)
				if textFirst != "" && textSecond != "" {
					candidate := compositionMutationCandidate{
						File: file, Function: function.Name.Name, Line: line,
						Kind: compositionMutationCallReorder,
						Why: fmt.Sprintf(
							"the call to %s and the following call to %s "+
								"were swapped", entry.callee, next.callee),
						Edits: []compositionMutationEdit{
							{startFirst, endFirst, textFirst, textSecond},
							{startSecond, endSecond, textSecond, textFirst},
						},
						Original: textFirst + " ; " + textSecond,
						Mutated:  textSecond + " ; " + textFirst,
					}
					if firstFn, ok := byName[entry.callee]; ok {
						if secondFn, ok2 := byName[next.callee]; ok2 &&
							firstFn.Pure && secondFn.Pure {
							// Both calls are pure, both are bare statements
							// whose result is fully discarded, and neither
							// call's arguments were produced by the other
							// (a bare statement introduces no binding a
							// sibling statement could depend on) -- so no
							// test can observe which one ran first.
							candidate.EquivalentReason = "both calls are " +
								"pure, discard their results as bare " +
								"statements, and neither call's arguments " +
								"depend on the other's completion, so no " +
								"test can observe which ran first"
						}
					}
					candidates = append(candidates, candidate)
				}
			}
		}
	}
	return candidates
}

// resolveDeclaredCallee reports the produced-function name one call reaches,
// following the identical resolution rule describeBody (agent_stage_
// structure.go) already established for PIPE-009: a plain identifier, or a
// selector whose base is not a resolved import -- a method or a
// package-qualified call to an actual import is excluded, exactly as
// describeBody excludes list.New from being confused with a local
// constructor also named New.
func resolveDeclaredCallee(
	call *ast.CallExpr, imports map[string]string, declared map[string]bool,
) (string, bool) {
	var callee string
	switch target := call.Fun.(type) {
	case *ast.Ident:
		callee = target.Name
	case *ast.SelectorExpr:
		base, packageQualified := target.X.(*ast.Ident)
		if !packageQualified || imports[base.Name] == "" {
			callee = target.Sel.Name
		}
	}
	if callee == "" || !declared[callee] {
		return "", false
	}
	return callee, true
}

// compatibleArgumentPair returns the first two positions in parameters that
// declare the identical type, which is what makes an argument-swap candidate
// "compatible" rather than a type error the compiler would catch for free.
func compatibleArgumentPair(parameters []string) (first, second int, found bool) {
	for first = 0; first < len(parameters); first++ {
		for second = first + 1; second < len(parameters); second++ {
			if parameters[first] == parameters[second] {
				return first, second, true
			}
		}
	}
	return 0, 0, false
}

// substituteCandidate finds another declared, receiverless, non-test
// function in the same file as callee -- guaranteeing it is callable without
// a new import -- whose parameter and result types match callee's exactly.
// Deterministic: the lexicographically smallest matching name is returned,
// so two runs over the same tree choose the same substitute.
func substituteCandidate(
	file, calleeName string, callee producedFunction, byName map[string]producedFunction,
) (string, bool) {
	var names []string
	for name, candidate := range byName {
		if name == calleeName || candidate.File != file ||
			candidate.ReceiverType != "" || candidate.IsTest {
			continue
		}
		if slices.Equal(candidate.Parameters, callee.Parameters) &&
			slices.Equal(candidate.Results, callee.Results) {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return "", false
	}
	sort.Strings(names)
	return names[0], true
}

// sampleCompositionCandidates picks up to budget candidates spread across
// the full ordered list, the same bounded-spread algorithm
// sampleMutationCandidatesAcrossAttributedLines (agent_stage_mutation.go)
// uses for atom-mutation, applied here to a disjoint candidate type: taking
// every len(candidates)/budget'th entry visits the start, the middle, and
// the end of the discovered set in roughly equal measure, so the sample is
// not an artifact of which molecule or which file happened to come first.
func sampleCompositionCandidates(
	candidates []compositionMutationCandidate, budget int,
) []compositionMutationCandidate {
	if budget <= 0 || len(candidates) <= budget {
		return candidates
	}
	sampled := make([]compositionMutationCandidate, 0, budget)
	for index := 0; index < budget; index++ {
		sampled = append(sampled, candidates[index*len(candidates)/budget])
	}
	return sampled
}

// applyCompositionMutation splices candidate's edits into path's current
// content, verifying each edit's expected text is still exactly what is
// there before touching anything, and returns the file's untouched original
// content so the caller can restore it.
//
// Edits are applied in one pass over non-overlapping, sorted spans -- an
// argument-swap or a call-reorder candidate carries two edits that exchange
// each other's text, which is what lets a single generic apply function
// cover a removal (one edit, empty replacement), a swap (two edits), and a
// substitution (one edit, a different identifier) without three separate
// splice implementations.
func applyCompositionMutation(
	path string, candidate compositionMutationCandidate,
) (original, mutated []byte, err error) {
	original, err = os.ReadFile(path)
	if err != nil {
		return nil, nil, err
	}
	edits := append([]compositionMutationEdit(nil), candidate.Edits...)
	sort.Slice(edits, func(first, second int) bool {
		return edits[first].Start < edits[second].Start
	})
	for index := 1; index < len(edits); index++ {
		if edits[index].Start < edits[index-1].End {
			return nil, nil, fmt.Errorf(
				"overlapping composition edits in %s", path)
		}
	}
	var buffer bytes.Buffer
	cursor := 0
	for _, edit := range edits {
		if edit.Start < cursor || edit.End > len(original) ||
			string(original[edit.Start:edit.End]) != edit.Expected {
			return nil, nil, fmt.Errorf(
				"composition edit at offset %d no longer holds %q in %s",
				edit.Start, edit.Expected, path)
		}
		buffer.Write(original[cursor:edit.Start])
		buffer.WriteString(edit.Replacement)
		cursor = edit.End
	}
	buffer.Write(original[cursor:])
	mutated = buffer.Bytes()
	return original, mutated, nil
}
