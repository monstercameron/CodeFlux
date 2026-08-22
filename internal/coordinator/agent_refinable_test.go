package coordinator

import (
	"sort"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// refinementGates names, for every stage that can record a failure, the gate
// in the attempt loop that can send work back for it.
//
// This map is the rule that the run and the record answer the same questions.
// A stage that can record `failed` and has no gate here is a stage that can
// only accuse: it reports a defect the run was never asked to fix, so a reader
// cannot tell an unfixed defect from an unaskable one, and no number of
// attempts closes it. Rung 5 ended with four failed stages, three of which
// were exactly that.
//
// An empty gate is a deliberate declaration that a stage is report-only, and
// each one carries the reason. It is not an escape hatch: a stage listed as
// report-only is one whose finding is genuinely not the run's to fix.
var refinementGates = map[string]string{
	// Sent back through the loop.
	pipeline.StageNameAssembly:         "assembly",
	pipeline.StageNameAtomVerification: "completeness",
	"atom-documentation":               "completeness",
	"atom-optimization":                "atom-optimization",
	"atom-case-synthesis":              "atom-case-synthesis",
	pipeline.StageNameEndToEndTests:    "acceptance",
	pipeline.StageNameAdversarial:      "adversarial",
	"anti-patterns":                    "adversarial",
	"atom-mutation":                    "adversarial",
	// PIPE-028: a surviving composition mutant names a specific gap in the
	// molecule's own tests -- a swapped argument, a dropped or reordered
	// call, or a substituted composed unit the tests never noticed -- which
	// is fixed by strengthening or adding a molecule/molecule-property test,
	// the same class of finding atom-mutation's own gate already sends work
	// back for, under a different name.
	"molecule-mutation": "adversarial",
	// PIPE-037: a leaked secret or an unvalidated trust boundary is a
	// defect in the produced program a run can fix — add the missing
	// redaction, gate the untrusted input behind its validator — the same
	// class of finding "adversarial" already sends back for hostile input,
	// anti-pattern scanning, and mutation survivors.
	"security-verification": "adversarial",
	// PIPE-036: a duplicated effect or a dangling intent a restart leaves
	// behind names a specific defect in the produced program a run can fix
	// -- check the durable outcome log before repeating a step's effect,
	// finish recording an outcome for an effect already performed -- the
	// same class of finding "adversarial" already sends back for hostile
	// input, anti-pattern scanning, mutation survivors, and
	// security-verification above.
	"crash-recovery": "adversarial",
	// PIPE-032: a crash the fuzz driver finds is the identical shape of
	// finding StageAdversarial's own hostile-input probe already sends
	// work back for — both feed the built program input nobody reviewed
	// and report a defect only when classifyProbeResult calls it one
	// (PIPE-109/PIPE-110), not on every nonzero exit. It reuses
	// "adversarial" rather than naming a second gate the loop would have
	// to learn.
	"program-fuzz": "adversarial",
	// PIPE-043: a finding an independent reviewer raises against the
	// specification names a defect in the produced program a run can fix —
	// the same class of finding "adversarial" already sends work back for
	// from hostile input, anti-pattern scanning, and mutation survivors,
	// raised instead by a reviewer who did not write the code and worked
	// from the specification rather than the diff.
	"independent-review": "adversarial",
	// PIPE-038: a failure that names neither its operation nor its input, a
	// declared secret printed instead of named, or a command that collapses
	// every distinct failure onto one exit code is a defect in the produced
	// program a run can fix — add the missing message, name the redacted
	// field, choose distinct codes — the same class of finding "adversarial"
	// already sends back for hostile input, anti-pattern scanning, mutation
	// survivors, and security-verification above.
	"observability": "adversarial",
	// PIPE-040: an unused export is repaired by unexporting it or by adding
	// the missing caller, and a broken export is repaired by restoring it or
	// its signature — both are defects in the produced program a run can
	// fix, the same class of finding "adversarial" already sends back for
	// hostile input, anti-pattern scanning, mutation survivors, and
	// security-verification above.
	"api-surface": "adversarial",
	// PIPE-041: a wire field removed or reassigned to a different number,
	// and a legacy row that resolved to a value it never earned instead of
	// its column's own unknown token, are both defects in the produced
	// program a run can fix — restore the field or add a new one instead
	// of renumbering, revise the read path so an unset value resolves to
	// unknown — the same class of finding "adversarial" already sends back
	// for hostile input, anti-pattern scanning, mutation survivors,
	// security-verification, and api-surface above. An unstated migration
	// direction is the one finding this stage can raise that a run cannot
	// fix by revising code: ValidateCompatibility's
	// *UnprovenMigrationDirectionError asks for a fact to be stated, not a
	// defect to be repaired, but MaySatisfy stages are not split into two
	// gates elsewhere in this map either (StageDependencyBudget's
	// unpinned/unjustified refusals sit under the same single
	// "dependency-budget": "" report-only entry below), so compatibility's
	// three findings share this one gate rather than each inventing its
	// own.
	"compatibility": "adversarial",
	// PIPE-033: an unpinned dependency, an unused import, an incompatible
	// licence, or a dependency outside the stage-48 budget is a defect in
	// the produced program's own go.mod, go.sum, or source — repaired by
	// pinning the version, removing the unused import, or replacing the
	// offending dependency — the same class of finding "adversarial"
	// already sends back for hostile input, anti-pattern scanning,
	// mutation survivors, and security-verification above. It examines
	// the assembled program (docs/plan.md §33's refined flow files it in
	// "Phase E: The Program", immediately after assembly), not the
	// stage-48 budget declaration itself, so a finding here is revised in
	// the produced code, not by reopening dependency-budget.
	"dependency-audit": "adversarial",

	// Report-only, with the reason each one is not the run's to fix.
	"instructions":           "", // the request is the person's, not the run's
	"clarification":          "", // answered by asking, not by rewriting code
	"atomic-instructions":    "", // decided before any code exists
	"decomposition-coverage": "", // a property of the plan, not of the work
	// PIPE-022: records the types a specification introduces, their
	// invariants, and the states their construction makes unrepresentable
	// (ValidateDataModel is a pure validation with no worktree read)
	// before any atom work begins, and conceptually before contracts
	// itself — docs/plan.md §33's refined flow places data-model at stage
	// 6, contracts at stage 7. There is no code yet for a run to be sent
	// back to fix; a disagreement with a declared type, an invariant, or a
	// named unrepresentable state — including the refusal
	// NoUnrepresentableStateError raises when a declaration names types but
	// rules nothing out — is a disagreement with the specification itself,
	// revised at the declaration or at decomposition-coverage it is
	// derived from, not by refining produced code that does not exist yet.
	"data-model": "", // decided before any code exists, from the decomposed units alone
	"contracts":  "", // derived from the code that was written
	"atoms":      "", // classifies what was written; the gates act on it
	"recall":     "", // reports what a search found
	// PIPE-085: rates a contract's difficulty tier from properties the
	// contract already states (RateDifficultyFromContract is a pure
	// classification with no error return) before any atom work begins —
	// files under PhaseSpecification alongside recall and
	// atomic-instructions above. There is no code yet for a run to be sent
	// back to fix; a disagreement with the tier is a disagreement with the
	// contract, which is stage 5's to revise, not this stage's.
	"difficulty-rating": "", // decided before any code exists, from the contract alone
	// PIPE-021: a person's decision, before any code is written, on the
	// contracts, data model, and threat model — accept, reject, or ask for
	// a revision (SpecificationReviewAction,
	// internal/pipeline/pipe021_specification_review.go), the same
	// three-way authority StageHumanAcceptance's own gate already names.
	// There is no code yet for a run to be sent back to fix; a rejection or
	// a requested revision is answered by revising the specification
	// itself, at stage 5, not by refining produced code that does not
	// exist yet.
	"specification-review": "", // a person's decision, made before any code exists
	// PIPE-026: records which third-party dependencies are admitted,
	// pinned, and justified (NewDependencyBudget is a pure validation with
	// no worktree read) before any atom work begins — files under
	// PhaseSpecification alongside difficulty-rating above. There is no
	// code yet for a run to be sent back to fix; a disagreement with an
	// admitted-but-unjustified or unpinned dependency is a disagreement
	// with the declaration itself, which is revised at the declaration,
	// not by refining produced code.
	"dependency-budget": "", // decided before any code exists, from the declared entries alone
	// PIPE-023: names every resource the contracts acquire together with
	// the path on which it is released (DeclareResourcesAndEffects is a
	// pure validation with no worktree read) before any atom work begins —
	// files under PhaseSpecification alongside difficulty-rating and
	// dependency-budget above. There is no code yet for a run to be sent
	// back to fix; a resource declared with no release path is refused
	// outright by the check itself (a typed
	// *ResourceDeclaredWithoutReleasePathError), and a disagreement about
	// which resources the contracts even acquire is a disagreement with
	// the contracts, which is revised at stage 5, not by refining produced
	// code.
	"resource-and-effect-declaration": "", // decided before any code exists, from the contracts alone
	// PIPE-024: records trust boundaries, untrusted inputs, secrets, and
	// values that may never be emitted (NewThreatModel is a pure validation
	// with no worktree read) before any atom work begins — files under
	// PhaseSpecification alongside difficulty-rating and
	// resource-and-effect-declaration above. There is no code yet for a run
	// to be sent back to fix; an untrusted input naming no known trust
	// boundary is refused outright by the check itself, and a disagreement
	// about which inputs are untrusted or which secrets exist is a
	// disagreement with the contracts, which is revised at stage 5, not by
	// refining produced code.
	"threat-model": "", // decided before any code exists, from the contracts alone
	// PIPE-025: records what runs concurrently, what is shared, and what
	// ordering or atomicity that sharing requires (ValidateConcurrencyModel
	// is a pure validation with no worktree read) before any atom work
	// begins — files under PhaseSpecification alongside difficulty-rating
	// and dependency-budget above. There is no code yet for a run to be
	// sent back to fix; a disagreement with a claimed ordering or
	// atomicity requirement is a disagreement with the design itself,
	// which is revised at the declaration, not by refining produced code.
	"concurrency-model":       "", // decided before any code exists, from the declared model alone
	"atom-example-tests":      "", // subsumed by atom-verification's gate
	"atom-property-tests":     "", // subsumed by atom-case-synthesis's gate
	"atom-fuzz":               "", // skips when there is no boundary to fuzz
	"atom-complexity":         "atom-complexity",
	"composition-obligations": "", // derived from the code that was written
	"molecule-tests":          "", // subsumed by atom-verification's gate
	"molecules":               "", // subsumed by atom-verification's gate
	"molecule-verification":   "", // subsumed by atom-verification's gate
	// PIPE-027: reports which composition obligation has no property stated
	// over the composition itself; the fix is a test, so it is the same
	// finding atom-verification's gate already sends work back for, under a
	// different name.
	"molecule-property-tests": "", // subsumed by atom-verification's gate
	"control-obligations":     "", // derived from the code that was written
	"control-tests":           "", // subsumed by atom-case-synthesis's gate
	"control-flow":            "", // derived from the code that was written
	"path-coverage":           "", // subsumed by atom-case-synthesis's gate
	"program":                 "", // a consequence of assembly
	"integration-tests":       "", // the loop's own validation step
	"global-invariants":       "", // reports capabilities; only a declared restriction fails
	"repetition":              "", // a flake is not fixed by being told about it
	"platform-matrix":         "", // a build result, reported not refined
	"non-functional":          "", // a measurement against a budget
	"evidence-bundle":         "", // describes the ledger it is written into
	"human-acceptance":        "", // a person's decision
	"deliver":                 "", // the consequence of everything above
	"acceptance-oracle":       "", // decided before any code exists, from the request and the untouched worktree alone
	// Report-only for a reason worth stating rather than assuming. Every row it
	// audits is either a check that legitimately declined or a stage nobody has
	// built, and neither is something the run can repair by trying again. A
	// send-back here would ask the work to fix the flow's own gaps, and a run
	// could raise its ratio only by declining less honestly.
	"skip-audit": "",
	// PIPE-048/PIPE-049: registration writes a durable row about what
	// verification already established; a run that registered nothing did
	// so because a produced declaration carried no schema-v1
	// //codeflux:atom comment, which is atom-documentation's own gate,
	// already refinable under "completeness" above. Sending work back a
	// second time here would ask the loop to fix a defect it already has a
	// gate for, under a different name.
	"atom-registration":     "",
	"molecule-registration": "",
	// PIPE-035: unlike crash-recovery and security-verification, this
	// stage's evidence is proven against this program's OWN production
	// boundaries -- the real SQLite transaction/event-append boundary
	// (internal/storage) and the real mediated command boundary
	// (internal/executor), per AUDIT-027's demand that fault injection
	// reach production code rather than a fake seam. A failure here names
	// a defect in codeflux's own storage or executor machinery, which is
	// not code the run being evaluated wrote and not code a send-back
	// could ask that run to fix. It is codeflux's own defect to repair,
	// the same way a defect in the coordinator's ledger-writing code is
	// not something any produced-program run could be sent back to fix.
	"fault-injection": "",
	// PIPE-034: like platform-matrix, this is a build result about the
	// artifact itself -- whether the same input built twice, under a
	// controlled toolchain and flag set, hashes identically -- not a
	// defect in the run's own atoms, molecules, or control flow that a
	// send-back could ask the run to fix by writing different code. A
	// mismatch or a declined reproducibility claim (cgo in use, for
	// example) is reported, not refined.
	"reproducible-build": "",
	// PIPE-029: a violated ordering or atomicity claim names a real defect
	// in the produced program's own concurrent code, which is exactly the
	// shape of finding "adversarial" and "atom-mutation" above already send
	// work back for. It is left report-only here, not because it is
	// inherently unfixable the way a person's decision or a request-time
	// fact is, but because nothing yet calls
	// AgentExecution.checkConcurrencyVerification from the attempt loop --
	// Checks.Unestablished names the same gap, and the call site lives in
	// AgentExecution.Run (agent_execution.go, reserved for the single
	// wiring packet). Naming a send-back gate here before that wiring
	// exists would be the exact promise
	// TestEveryDeclaredGateIsOneTheLoopActuallyUses warns against: a stage
	// that reads as refinable but behaves as report-only is worse than an
	// honest report-only entry, because nobody goes looking. Revisit this
	// value once the wiring packet lands.
	"concurrency-verification": "",
	// PIPE-031: a declared failure path that cannot be forced, was never
	// forced, or was forced but contradicts its own obligation names a real
	// defect in the produced program's own tests or implementation --
	// exactly the shape of finding "atom-case-synthesis" above already
	// sends work back for ("an input this must refuse" is the same case
	// class this stage's obligation-forcing strengthens). It is left
	// report-only here, not because it is inherently unfixable, but because
	// nothing yet calls EvaluateFailurePathInjection from the attempt loop
	// -- Checks.Unestablished names the same gap, and the call site lives
	// in AgentExecution.Run (agent_execution.go, reserved for the single
	// wiring packet). Naming a send-back gate here before that wiring
	// exists would be the exact promise
	// TestEveryDeclaredGateIsOneTheLoopActuallyUses warns against: a stage
	// that reads as refinable but behaves as report-only is worse than an
	// honest report-only entry, because nobody goes looking. Revisit this
	// value once the wiring packet lands.
	"failure-path-injection": "",
	// PIPE-039: a regression failure names a real defect in the run's own
	// change -- a pre-existing test it broke -- exactly the shape of
	// finding "adversarial" and "atom-mutation" above already send work
	// back for. It is left report-only here, not because it is inherently
	// unfixable, but because nothing yet calls checkRegression from the
	// attempt loop -- Checks.Unestablished names the same gap, and the call
	// site lives in AgentExecution.Run (agent_execution.go, reserved for
	// the single wiring packet). Naming a send-back gate here before that
	// wiring exists would be the exact promise
	// TestEveryDeclaredGateIsOneTheLoopActuallyUses warns against: a stage
	// that reads as refinable but behaves as report-only is worse than an
	// honest report-only entry, because nobody goes looking. Revisit this
	// value once the wiring packet lands.
	"regression": "",
	// PIPE-039a: an uncovered changed line names a real gap in the run's
	// own tests -- the same shape of finding "completeness" above already
	// sends work back for. It is left report-only here for the identical
	// reason StageRegression's own entry above gives: nothing yet calls
	// checkChangedLineCoverage from the attempt loop, Checks.Unestablished
	// names the same gap, and the call site lives in AgentExecution.Run
	// (agent_execution.go, reserved for the single wiring packet). Revisit
	// this value once the wiring packet lands.
	"changed-line-coverage": "",
	// PIPE-030: a resource released only on some paths, or unreclaimed
	// goroutine/heap growth under repeated verification, names a real
	// defect in the produced program's own code -- add the missing
	// release, cover the leaking path, fix the leaking goroutine -- exactly
	// the shape of finding "adversarial" and "atom-mutation" above already
	// send work back for. It is left report-only here for the identical
	// reason StageConcurrencyVerification's and StageFailurePathInjection's
	// own entries above give: nothing yet calls checkResourceLifetime from
	// the attempt loop, Checks.Unestablished names the same gap, and the
	// call site lives in AgentExecution.Run (agent_execution.go, reserved
	// for the single wiring packet). Naming a send-back gate here before
	// that wiring exists would be the exact promise
	// TestEveryDeclaredGateIsOneTheLoopActuallyUses warns against. Revisit
	// this value once the wiring packet lands.
	"resource-lifetime": "",
}

// TestEveryStageThatCanFailIsEitherRefinableOrDeclaredReportOnly is the guard
// on the defect class rung 5 exposed.
//
// Three of that run's four failed stages reported gaps the loop had no way to
// raise: case synthesis had lost its send-back when three refinement passes
// were consolidated into one, verification used a stricter definition of
// "tested" than the gate did, and documentation demanded a comment on main
// that the gate was forbidden from asking for. Each looked like an ordinary
// failure in the ledger and none of them could ever be fixed.
func TestEveryStageThatCanFailIsEitherRefinableOrDeclaredReportOnly(t *testing.T) {
	for _, stage := range pipeline.Flow {
		gate, declared := refinementGates[stage.Name]
		if !declared {
			t.Errorf("%s is in the flow and this map does not say whether a "+
				"run can be sent back for it; add its gate, or declare it "+
				"report-only with the reason it is not the run's to fix",
				stage.Name)
			continue
		}
		_ = gate
	}
	// And nothing here names a stage the flow does not have, which is how a
	// renamed stage silently loses its gate.
	inFlow := map[string]bool{}
	for _, stage := range pipeline.Flow {
		inFlow[stage.Name] = true
	}
	for name := range refinementGates {
		if !inFlow[name] {
			t.Errorf("%q has a refinement gate and is not a stage of the flow",
				name)
		}
	}
}

// TestEveryDeclaredGateIsOneTheLoopActuallyUses keeps the map honest.
//
// A gate name in the map that the loop never passes to sendBack is a promise
// nothing keeps: the stage reads as refinable and behaves as report-only,
// which is worse than being listed report-only, because nobody goes looking.
func TestEveryDeclaredGateIsOneTheLoopActuallyUses(t *testing.T) {
	// The gates the attempt loop can send work back under. Kept here rather
	// than derived, because deriving it from the source would test the parser.
	// atom-optimization and atom-complexity are sent back from the
	// finalisation preflight (agent_outstanding.go's performance-hotspot and
	// benchmark-requirement asks), which set work.gate directly.
	used := map[string]bool{
		"assembly":            true,
		"completeness":        true,
		"acceptance":          true,
		"adversarial":         true,
		"atom-case-synthesis": true,
		"atom-complexity":     true,
		"atom-optimization":   true,
	}
	var missing []string
	for stage, gate := range refinementGates {
		if gate != "" && !used[gate] {
			missing = append(missing, stage+" → "+gate)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("these stages name a gate the loop never sends back under: %s",
			strings.Join(missing, ", "))
	}
}

// TestTheGateAndTheLedgerAgreeOnWhatIsTested is the specific disagreement that
// let rung 5 be told its work was finished while the record said otherwise.
//
// The gate accepted any identifier of the function's name appearing anywhere
// in a test file — including the function's own declaration, when it happened
// to be declared in one — while the verification stage required a test that
// names it. One run, two answers, and the stricter one had no voice.
func TestTheGateAndTheLedgerAgreeOnWhatIsTested(t *testing.T) {
	// A helper declared in a test file and named by nothing.
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"// Add returns the sum of two numbers.\nfunc Add(a, b int) int " +
			"{\n\treturn a + b\n}\n\n" +
			"// main prints a sum.\nfunc main() {\n\t_ = Add(1, 2)\n}\n",
		"cmd/thing/main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"// failingWriter reports an error on every write.\n" +
			"type failingWriter struct{}\n\n" +
			"func (failingWriter) Write(p []byte) (int, error) " +
			"{\n\treturn 0, nil\n}\n\n" +
			"func TestAdd(t *testing.T) {\n\tif Add(1, 2) != 3 " +
			"{\n\t\tt.Fatal(\"no\")\n\t}\n}\n",
	})

	gaps, err := findCompletenessGaps(
		worktree, pipeline.DefaultSettings(), changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	// Write is scaffolding: it lives in a test file, the suite exercises it,
	// and demanding a test for the test helper is what cost rung 5 three of
	// its six attempts.
	for _, name := range gaps.UntestedAtoms {
		if name == "Write" {
			t.Error("the gate demands a test for a helper declared in a test file")
		}
	}
	for _, name := range gaps.UndocumentedAtoms {
		if name == "Write" {
			t.Error("the gate demands a doc comment on a test helper")
		}
	}

	// And the ledger stage reaches the same verdict, which is the whole point.
	outcome := checkAtomVerification(t.Context(), worktree)
	if !outcome.Held {
		t.Errorf("the gate is satisfied and the ledger is not: %s", outcome.Detail)
	}
	documentation := checkAtomDocumentation(worktree, newProducedFunctionCache(worktree))
	if !documentation.Held {
		t.Errorf("the gate is satisfied and documentation is not: %s",
			documentation.Detail)
	}
}

// TestAnUndocumentedMainIsAskedForRatherThanOnlyReported closes the
// contradiction where one stage exempted main and another required it.
//
// The gate skipped main outright and the ledger demanded a comment on it, so
// the record reported a gap no attempt could ever close.
func TestAnUndocumentedMainIsAskedForRatherThanOnlyReported(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/thing/main.go": "package main\n\n" +
			"func main() {\n\tprintln(\"hi\")\n}\n",
	})
	gaps, err := findCompletenessGaps(
		worktree, pipeline.DefaultSettings(), changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	// Matched on the qualified name, because that is what a gap is now called.
	// A bare "main" is ambiguous exactly where it matters most: a generated
	// workspace holds a stub main.go beside the real cmd/thing/main.go, so the
	// unqualified name describes two declarations and the run has to guess. The
	// assertion kept looking for the bare name and read the qualification as
	// the gate having stopped asking at all.
	asked := false
	for _, name := range gaps.UndocumentedAtoms {
		if name == "main" || strings.HasSuffix(name, ":main") {
			asked = true
		}
	}
	if !asked {
		t.Errorf("the ledger reports an undocumented main and the gate never "+
			"asks for one, so no attempt can close it: %v",
			gaps.UndocumentedAtoms)
	}
	if checkAtomDocumentation(worktree, newProducedFunctionCache(worktree)).Held {
		t.Error("the ledger accepts an undocumented main the gate asks for, " +
			"so the two disagree in the other direction")
	}
}
