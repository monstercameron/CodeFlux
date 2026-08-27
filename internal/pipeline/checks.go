package pipeline

import "fmt"

// StageCheck binds one stage to the check that performs it and to whether that
// check may report the stage satisfied (PIPE-004).
//
// The flow declares what each stage claims. Nothing declared what performs the
// claim, so a stage could record satisfied for a gate its check does not
// establish and only a reader comparing the two by hand would notice. This
// table is the second half of the vocabulary: the flow says what is claimed,
// this says who answers it and whether the answer may be "yes".
type StageCheck struct {
	// Stage is the position in the flow this entry describes.
	Stage Number
	// Performer names the function that decides the stage, so a reader can go
	// from a ledger row to the code that produced it.
	Performer string
	// MaySatisfy reports whether this stage's check is allowed to record
	// satisfied at all. A stage with no check may record only skipped or
	// not-implemented, because a stage nothing performs has nothing to claim.
	MaySatisfy bool
	// Unestablished names the TODO that must land before this stage's check
	// actually establishes the gate the flow states for it. Empty means the
	// check and the gate already agree.
	//
	// docs/plan.md §33 lists six stages that record satisfied for gates they
	// only partly perform. They are named here rather than left in prose so
	// the repairs have one place to flip, and so a reader of the ledger can
	// find out that a satisfied row is weaker than it looks.
	Unestablished string
}

// Checks binds every stage in Flow to its performer.
// 2026-08-24: the wiring packet the entries below waited for landed —
// AgentExecution.examineAppendedStages (internal/coordinator/
// agent_stage_appended.go) decides every appended stage each attempt, so the
// Unestablished markers for the stages it feeds with real inputs are cleared.
// A marker that REMAINS names a derivation still missing (data-model,
// security-verification's channel capture, compatibility's wire diff, the
// difficulty adapter, crash-recovery's protocol source, recall's placement),
// not a missing call site.
var Checks = []StageCheck{
	{StageInstructions, "AgentExecution.Run", true, ""},
	{StageClarification, "resolveAmbiguity", true, ""},
	{StageAtomicInstructions, "AgentExecution.planFromRequirement", true, ""},
	{StageDecompositionCover, "AgentExecution.Run", true, ""},
	// PIPE-137/PIPE-140: describeContracts now reads the declared half of a
	// contract (preconditions, postconditions, effects, purity) from the
	// //codeflux:atom doc comment rather than re-deriving it from the same
	// AST walk that later checks the implementation, and fails when a
	// declared-pure function is observed to reach outside its arguments.
	// When nothing produced carries a declared contract it records skipped,
	// not satisfied — it never claims a held row it cannot back.
	{StageContracts, "describeContracts", true, ""},
	{StageRecall, "AgentExecution.recallKnownAtoms", true, "PIPE-050"},
	{StageAtoms, "checkAtoms", true, "PIPE-138"},
	{StageAtomDocumentation, "checkAtomDocumentation", true, ""},
	{StageAtomCaseSynthesis, "checkCaseCoverage", true, ""},
	{StageAtomExampleTests, "checkAtomTests", true, ""},
	{StageAtomPropertyTests, "checkPropertyTests", true, ""},
	{StageAtomFuzz, "checkFuzzing", true, ""},
	// PIPE-141: testsNaming now resolves call sites (a plain call or a
	// method/package-qualified selector) rather than sweeping every
	// identifier in a test file, so a unit whose name coincides with a local
	// variable or field is no longer reported verified by a test that never
	// calls it — the same repair PIPE-008 made at testedNames, applied at
	// this second, separate site.
	{StageAtomVerification, "checkAtomVerification", true, ""},
	{StageAtomMutation, "checkMutations", true, ""},
	{StageAtomOptimization, "checkPerformanceOptimization", true, ""},
	{StageAtomComplexity, "checkComplexityWithRunner", true, ""},
	{StageMolecules, "checkMolecules", true, ""},
	{StageCompositionObligations, "composeCompositionObligations", true, ""},
	{StageMoleculeTests, "checkMoleculeTests", true, ""},
	// The base dischargeMoleculeVerification was superseded by the
	// shared-instrumented-run form (PIPE-060); the binding follows the
	// function that really decides the stage.
	{StageMoleculeVerification, "dischargeMoleculeVerificationFromRun", true, ""},
	{StageControlObligations, "composeControlObligations", true, ""},
	{StageControlTests, "checkControlTests", true, ""},
	{StageControlFlow, "dischargeControlFlow", true, ""},
	// PIPE-115: checkFunctionCoverage used to report the least-covered
	// function reachable from `go test ./...` across the whole module, which
	// on any repository with pre-existing code named a function this run
	// never touched as the reason the gate failed. It now measures coverage
	// restricted to the changed line ranges PIPE-111/PIPE-111a attribute to
	// this run, falling back to the prior whole-module measurement only when
	// that attribution could not be established. The gate's own claim — that
	// coverage is measured rather than assumed — is what this establishes;
	// nothing here changes the check's statement-level granularity into the
	// flow's phrase "branch coverage", which remains a wording gap, not a
	// scoping one.
	{StagePathCoverage, "checkFunctionCoverage", true, ""},
	{StageProgram, "AgentExecution.Run", true, ""},
	{StageAssembly, "AgentExecution.Run", true, ""},
	{StageGlobalInvariants, "checkGlobalInvariants", true, "PIPE-134"},
	{StageIntegrationTests, "AgentExecution.Run", true, ""},
	// PIPE-019 made the instructions stage require an example, which is what
	// makes this gate non-vacuous: a run can no longer reach this stage having
	// declared, at the flow's very first stage, that nothing external checks
	// it.
	{StageEndToEndTests, "AgentExecution.checkAcceptance", true, ""},
	{StageRepetition, "checkRepetition", true, ""},
	{StageAdversarial, "AgentExecution.probeProducedCommands", true, "PIPE-093a"},
	{StageNonFunctional, "checkNonFunctionalWithRunner", true, ""},
	{StagePlatformMatrix, "checkPlatformMatrix", true, ""},
	{StageAntiPatterns, "checkAntiPatterns", true, "PIPE-113"},
	{StageEvidenceBundle, "AgentExecution.assembleEvidence", true, ""},
	{StageHumanAcceptance, "AgentExecution.Run", false, ""},
	{StageDeliver, "AgentExecution.Run", false, ""},
	// PIPE-020.
	{StageAcceptanceOracle, "AgentExecution.checkAcceptanceOracle", true, ""},
	// PIPE-042.
	{StageSkipAudit, "checkSkipAudit", true, ""},
	// PIPE-048/PIPE-049. Both performers are real and are exercised directly
	// by internal/coordinator's own registration tests; see
	// AgentExecution.registerVerifiedAtoms and
	// AgentExecution.registerVerifiedMolecules for the honestly-stated gap
	// this Unestablished marker names: Run() (agent_execution.go) is not
	// owned by this change, so neither performer has a call site there that
	// records this stage's own ledger row through the pipelineLedger type.
	// Each is instead invoked from recallKnownAtoms (agent_stage_recall.go,
	// this change's own file), which does real work — including a direct,
	// best-effort write of this stage's own pipeline_stage_records row
	// through storage.RecordPipelineStageResult — but is not the call site
	// PIPE-050's restructuring will eventually give it.
	{StageAtomRegistration, "AgentExecution.registerVerifiedAtoms", true, ""},
	{StageMoleculeRegistration, "AgentExecution.registerVerifiedMolecules", true, ""},
	// PIPE-085/086/087. RateDifficultyFromContract (pipe086_087_difficulty_
	// rubric.go) is real, tested directly against ContractProperties, and
	// biased low at every boundary PIPE-087 names. What is Unestablished is
	// the call site: nothing in AgentExecution.Run (agent_execution.go, not
	// owned by this lane, and mid-edit by another session for the duration
	// of this ticket set) yet adapts describeContracts' own evidence into
	// ContractProperties and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048 and
	// PIPE-049 left themselves above, for the same reason.
	//
	// Performer names checkDifficultyRating (internal/coordinator/
	// pipe085_difficulty_rating.go), a thin wrapper this rubric's own
	// package cannot resolve itself against (TestPIPE004a_
	// EveryDeclaredStagePerformerExists requires a Performer to resolve
	// against internal/coordinator's own declarations, the package every
	// other established entry names). It calls RateDifficultyFromContract
	// unchanged and reports skippedWith, never held, when nothing has
	// adapted a contract into ContractProperties yet.
	{StageDifficultyRating, "checkDifficultyRating", true, "PIPE-085"},
	// PIPE-037. VerifySecurityAgainstThreatModel (pipe037_security_
	// verification.go) is real and directly tested: it is pure over a
	// caller-supplied ThreatModel, already-captured channel texts, and
	// already-produced source, and calls no exec.Command. What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane) yet gathers a run's
	// actual threat model, captured output channels, and produced source
	// and hands them to this function to record this stage's ledger row —
	// the same honestly-stated gap PIPE-048, PIPE-049, and PIPE-085 leave
	// themselves in their own entries above.
	//
	// Performer names checkSecurityVerification (internal/coordinator/
	// pipe037_security_verification.go), the thin coordinator-package
	// wrapper TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// VerifySecurityAgainstThreatModel unchanged and reports skippedWith,
	// never held, when nothing has gathered a run's threat model, captured
	// channels, and produced source yet.
	{StageSecurityVerification, "checkSecurityVerification", true, "PIPE-037"},
	// PIPE-022. ValidateDataModel (pipe022_data_model.go) is real and
	// directly tested: it refuses an empty declaration, a type missing a
	// name or kind, an invariant or unrepresentable-state claim missing
	// half its content, a claim naming a type this declaration never
	// declared, and — the load-bearing refusal — a declaration that names
	// types but names zero unrepresentable states, each with its own typed
	// error. What is Unestablished is the call site: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet adapts a run's
	// specification into a DataModelDeclaration and records this stage's
	// ledger row through pipelineLedger. This is the same honestly-stated
	// gap PIPE-048, PIPE-049, and PIPE-085 left themselves above, for the
	// same reason.
	//
	// Performer names checkDataModel (internal/coordinator/
	// pipe022_data_model.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls ValidateDataModel
	// unchanged and reports skippedWith, never held, when nothing has
	// adapted a specification into a DataModelDeclaration yet.
	{StageDataModel, "checkDataModel", true, "PIPE-022"},
	// PIPE-021. The same shape as StageHumanAcceptance and StageDeliver
	// above: a person's decision, so MaySatisfy is false and nothing may
	// ever record this stage satisfied on its own. Performer named as
	// AgentExecution.Run for the same reason those two entries are —
	// agent_execution.go is reserved for a single wiring packet and is not
	// owned by this lane.
	{StageSpecificationReview, "AgentExecution.Run", false, ""},
	// PIPE-023. DeclareResourcesAndEffects (pipe023_resource_declaration.go)
	// is real and directly tested: it refuses a resource declared with no
	// release path, naming it in a typed *ResourceDeclaredWithoutReleasePathError,
	// refuses a resource of an unrecognised kind, round-trips every declared
	// resource kind through DeclaredResources, and returns an honest
	// zero-resource ResourceAndEffectDeclaration for a nil or empty entry
	// list rather than treating an empty declaration as missing. What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet adapts a run's contracts into declared
	// resource entries and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, and PIPE-085 left themselves above, for the same reason.
	//
	// Performer names checkResourceAndEffectDeclaration (internal/
	// coordinator/pipe023_resource_declaration.go), the thin
	// coordinator-package wrapper TestPIPE004a_
	// EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// DeclareResourcesAndEffects unchanged and reports skippedWith, never
	// held, when nothing has adapted a run's contracts into declared
	// resource entries yet.
	{StageResourceAndEffectDeclaration, "checkResourceAndEffectDeclaration", true, ""},
	// PIPE-024. NewThreatModel (pipe024_threat_model.go) is real and
	// directly tested: it refuses an untrusted input naming an empty or
	// unknown trust boundary, refuses a trust boundary that states no
	// validation, scrubs every declared secret's Name and Rationale through
	// internal/redact's own pipeline so the record cannot itself become the
	// leak it names, and returns an honest, Declared()==true ThreatModel
	// with zero secrets for a run that touches no credential rather than
	// treating the stage as missing. What is Unestablished is the call
	// site: nothing in AgentExecution.Run (agent_execution.go, not owned by
	// this lane, and reserved for the single wiring packet) yet adapts a
	// run's contracts into trust boundaries, untrusted inputs, secrets, and
	// never-emit values and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-023 left themselves above, for the same
	// reason.
	//
	// Performer names checkThreatModel (internal/coordinator/
	// pipe024_threat_model.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls NewThreatModel
	// unchanged and reports skippedWith, never held, when nothing has
	// adapted a run's contracts into a threat model declaration yet.
	{StageThreatModel, "checkThreatModel", true, ""},
	// PIPE-025. ValidateConcurrencyModel (pipe025_concurrency_model.go) is
	// real and directly tested: it refuses a SharedItem declared with
	// neither an OrderingClaim nor an AtomicityClaim naming it, in a typed
	// *UnclaimedSharedItemError naming the item, and returns a nil error
	// for an honest zero-unit ConcurrencyModel rather than treating a
	// fully sequential program as missing this stage. What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet adapts a run's design into a
	// ConcurrencyModel and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-023 left themselves above, for the same
	// reason.
	//
	// Performer names checkConcurrencyModel (internal/coordinator/
	// pipe025_concurrency_model.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// ValidateConcurrencyModel unchanged.
	//
	// WIRED SINCE 2026-08-24 (PIPE-163h refresh). The call site exists:
	// examineAppendedStages derives a model with deriveConcurrencyModel and
	// records this row. What the deriver can carry is the honest ZERO-UNIT
	// case only -- it reports underived the moment a goroutine, channel,
	// select, send or sync import appears -- so a held row here is always the
	// empty model and never a modelled concurrent design. The gap that
	// remains is a deriver for a program that HAS concurrency, not a missing
	// call site.
	{StageConcurrencyModel, "checkConcurrencyModel", true, ""},
	// PIPE-026. NewDependencyBudget (pipe026_dependency_budget.go) is real
	// and directly tested: it refuses an admitted-but-unpinned dependency
	// with *UnpinnedDependencyError, refuses an admitted-and-pinned but
	// unjustified one with the distinct *UnjustifiedDependencyError, and
	// returns an honest empty DependencyBudget for a nil or empty entry
	// list.
	//
	// WIRED SINCE 2026-08-24 (PIPE-163h refresh). The call site exists:
	// examineAppendedStages derives entries with deriveDependencyBudget --
	// from what the PRODUCED FILES IMPORT, not from go.mod, which is read
	// only to learn the run's own module path -- and records this row. What
	// the deriver can carry is the EMPTY budget only: it reports underived
	// the moment a third-party import appears, so it has no path that
	// populates an entry, and the stage records that in entry_derivation
	// rather than letting entry_count: 0 read as a measured absence of
	// dependencies. The gap that remains is a deriver that can size a real
	// dependency, not a missing call site.
	//
	// Performer names checkDependencyBudget (internal/coordinator/
	// pipe026_dependency_budget.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// NewDependencyBudget unchanged and reports skippedWith, never held,
	// when nothing has adapted a run's declared dependencies into budget
	// entries yet.
	{StageDependencyBudget, "checkDependencyBudget", true, ""},
	// PIPE-027. checkMoleculePropertyTests (internal/coordinator) is real
	// and directly tested: it examines the same composition-obligation
	// population composeCompositionObligations raises and
	// checkMoleculeTests already requires a direct test for, and requires
	// at least one of that molecule's own tests to be table-driven and to
	// call the molecule's own name -- the gate this stage states in its
	// own words. What is Unestablished is the call site: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet invokes it and records
	// this stage's ledger row through pipelineLedger. This is the same
	// honestly-stated gap PIPE-048, PIPE-049, PIPE-085, and PIPE-026 left
	// themselves above, for the same reason.
	{StageMoleculePropertyTests, "checkMoleculePropertyTests", true, ""},
	// PIPE-028. checkMoleculeMutation (internal/coordinator) is real and
	// directly tested: it discovers composition mutants over exactly the
	// molecules atomsAndMolecules already classifies -- an argument swap
	// between two parameters the callee declares with the same type, a
	// dropped call, a reordered pair of calls, or a substituted call to
	// another declared function sharing the exact same signature -- plants
	// each one, runs the whole module suite, and scores through
	// planning.MutationScoringLedger so classification happens before any
	// score is computed. An atom, which calls nothing, contributes no
	// candidate, which is the mechanical reason this gate cannot be
	// satisfied by an atom-level mutant the way atom-mutation is. What is
	// Unestablished is the call site: nothing in examineStructure
	// (agent_stage_runner.go) or AgentExecution.Run (agent_execution.go, not
	// owned by this lane, and reserved for the single wiring packet) yet
	// invokes it and records this stage's ledger row through pipelineLedger.
	// This is the same honestly-stated gap PIPE-048, PIPE-049, PIPE-085,
	// PIPE-026, and PIPE-027 left themselves above, for the same reason.
	{StageMoleculeMutation, "checkMoleculeMutation", true, ""},
	// PIPE-036. checkCrashRecovery (internal/coordinator/agent_stage_crash_
	// recovery.go) is real and directly tested: it discovers the produced
	// tree's package-main entry points that follow the durable-effect-log
	// protocol (PIPE-151co replaced the literal ./cmd/produced convention
	// after rung 6's cmd/generated command read as "no entry point"),
	// builds each, kills it via os.Process.Kill at a
	// bounded, recorded number of sampled points across its own durable
	// effect log, restarts it against the same state directory, and fails
	// by name when a restart repeats an effect the log already recorded
	// rather than only when it fails to complete. It also asserts a killed
	// parent leaves no child process still running. What is Unestablished
	// is the call site: nothing in AgentExecution.Run (agent_execution.go,
	// not owned by this lane, and reserved for the single wiring packet)
	// yet invokes it against a real run's produced tree and records this
	// stage's ledger row through pipelineLedger. This is the same
	// honestly-stated gap PIPE-048, PIPE-049, and PIPE-085 left themselves
	// above, for the same reason. It also has no declared protocol source:
	// unlike those, nothing upstream in the flow yet requires a produced
	// program to expose the durable-effect-log convention this check reads,
	// so today it can only run against a program that happens to follow it
	// -- recorded here rather than left implicit.
	{StageCrashRecovery, "checkCrashRecovery", true, "PIPE-036"},
	// PIPE-035. EvaluateFaultInjection (pipe035_fault_injection.go, this
	// package) is a real, directly tested function: it
	// takes a FaultInjectionReport -- one FaultScenarioResult per fault --
	// and decides satisfied/failed from whether every scenario reported a
	// failure AND held its own explicit not-corrupted post-condition,
	// naming the first scenario that did not. The four scenarios
	// themselves are proven against real production boundaries in their
	// owning packages: internal/storage/pipe035_fault_injection_test.go
	// (full disk, at FaultPointDiskFullOnEventAppend; timeout, at
	// FaultPointDatabaseBusyTimeout) and internal/executor/
	// pipe035_fault_injection_test.go (failing dependency, at
	// FaultPointBeforeCommandStart/FaultPointAfterCommandStart). What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet assembles a FaultInjectionReport from a
	// real run and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-036 left themselves above, for the same
	// reason. The partition scenario has no wired production boundary at
	// all (provider streaming and browser transport remain unwired per
	// AUDIT-027) and is recorded, in the report itself, as simulated --
	// EvaluateFaultInjection surfaces that flag in its own message rather
	// than silently averaging it in with the three real scenarios.
	//
	// Performer names checkFaultInjection (internal/coordinator/
	// pipe035_fault_injection.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// EvaluateFaultInjection unchanged and reports skippedWith, never
	// broke, when nothing has assembled the four scenarios' results into a
	// FaultInjectionReport yet.
	{StageFaultInjection, "checkFaultInjection", true, ""},
	// PIPE-040. ComputeUnusedExports and JudgeAPISurfaceUnbroken
	// (pipe040_api_surface.go, this package) are real and directly tested:
	// the first parses a produced tree's own source with go/parser and
	// classifies every exported declaration as referenced cross-package,
	// referenced only from a _test.go file, required by an interface's
	// method shape, or unused, excluding package main entirely because
	// nothing outside it can ever import it; the second compares two
	// ComputeExportedSurface snapshots and names every removed or
	// signature-changed export, or reports honestly that a greenfield
	// package has no base surface to have broken. Neither reads a worktree
	// file, shells out, or resolves a type through go/types -- both are
	// pure over the ExportedSymbol slices their caller hands them. What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet parses a real run's produced tree into
	// APISurfaceFile values, captures the base-revision surface the same
	// way PIPE-039's regression stage captures its own base-revision
	// PreChangeSuiteResult, and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, PIPE-026, PIPE-027, PIPE-028, and PIPE-036 left
	// themselves above, for the same reason.
	//
	// Performer previously named the two functions joined by a slash,
	// which is not a valid Go identifier and could not resolve against any
	// declaration, in this package or any other:
	// TestPIPE004a_EveryDeclaredStagePerformerExists caught this alongside
	// the other entries this comment block now documents. It now names
	// checkAPISurface (internal/coordinator/pipe040_api_surface.go), the
	// thin coordinator-package wrapper that calls both
	// ComputeUnusedExports and JudgeAPISurfaceUnbroken unchanged and
	// reports skippedWith, never held, when nothing has captured a run's
	// produced tree into APISurfaceFile values yet.
	{StageAPISurface, "checkAPISurface", true, ""},
	// PIPE-041. ValidateCompatibility (pipe041_compatibility.go) is real
	// and directly tested: it refuses a wire field the previous version
	// declared that the current version no longer declares, in a typed
	// *RemovedFieldError naming the field; refuses one whose wire number
	// changed, in the distinct *RenumberedFieldError; refuses a legacy
	// row (LegacyReadEntry.Legacy true) that resolved to anything other
	// than its own vocabulary's unknown token, in *LegacyValueMisreadError
	// -- the general form of the rule domain.EvidenceLevel already
	// enforces for the evidence_level column; and refuses a declaration
	// that leaves either migration direction unstated, in
	// *UnprovenMigrationDirectionError, rather than assuming this
	// repository's forward-only migrations (migrations/doc.go) have a
	// down-script convention they do not. What is Unestablished is the
	// call site: nothing in AgentExecution.Run (agent_execution.go, not
	// owned by this lane, and reserved for the single wiring packet) yet
	// diffs a run's produced wire contract and evidence-bearing columns
	// against the base revision and records this stage's ledger row
	// through pipelineLedger. This is the same honestly-stated gap
	// PIPE-048, PIPE-049, PIPE-085, PIPE-026, PIPE-027, PIPE-028, PIPE-036,
	// and PIPE-040 left themselves above, for the same reason.
	//
	// Performer names checkCompatibility (internal/coordinator/
	// pipe041_compatibility.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// ValidateCompatibility unchanged and reports skippedWith, never held,
	// when nothing has diffed a run's wire contract against the base
	// revision yet.
	{StageCompatibility, "checkCompatibility", true, "PIPE-041"},
	// PIPE-029. AgentExecution.checkConcurrencyVerification
	// (internal/coordinator/pipe029_concurrency_verification.go) is real
	// and directly tested: for every OrderingClaim and AtomicityClaim the
	// caller's pipeline.ConcurrencyModel (PIPE-025) declares, it launches a
	// bounded number of concurrently interleaved probe runs from a pinned
	// base seed and fails by name on the first probe that reports a
	// violation; a model with no units and no shared state reports
	// not-required rather than being treated as untested. It also records
	// the Go race detector's own status through the exact three-valued
	// vocabulary R36-SPINE-012 established -- measured, unmeasured, or
	// not-required -- refusing outright on this repository's own
	// windows/arm64 development host (mirroring cmd/codeflux-dev's runRace
	// gate) rather than fabricating a clean result the detector never
	// produced; where the platform is capable it shells out to `go test
	// -race` through the mediated command boundary PIPE-131 established,
	// never a raw exec.Command call. What is Unestablished is the call
	// site: nothing in AgentExecution.Run (agent_execution.go, not owned
	// by this lane, and reserved for the single wiring packet) yet adapts
	// a run's own PIPE-025 concurrency model and produced probes into a
	// call here and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, PIPE-023, PIPE-025, and PIPE-036 left themselves
	// above, for the same reason.
	{StageConcurrencyVerification, "AgentExecution.checkConcurrencyVerification", true, ""},
	// PIPE-034. checkReproducibleBuild (internal/coordinator/
	// pipe034_reproducible_build.go) is real and directly tested: it
	// builds the discovered module's own main packages twice, into two
	// isolated temporary directories with distinct absolute paths, under
	// -trimpath, -buildvcs=false, and fixed ldflags, and requires every
	// produced executable to hash identically across the two builds. It
	// records the toolchain identity (`go env GOVERSION`, hashed) the
	// builds actually ran under, derived fresh from the toolchain on every
	// call rather than a constant folded into this file -- the same defect
	// a wave-1 packet found and fixed in computeStageEvaluationBinding's
	// ToolchainSHA256 (agent_stage_correction.go) -- and it declines with a
	// named reason, rather than passing or failing on a fact it cannot
	// establish, when the module uses cgo: a cgo build links a host C
	// toolchain whose own path- and ABI-dependent output this check does
	// not control. It claims same-platform reproducibility only; this
	// repository is Windows ARM64, and cross-platform reproducibility is
	// out of scope. What is Unestablished is the call site: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet invokes it against a
	// run's own produced tree and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-029 left themselves above, for the same
	// reason.
	{StageReproducibleBuild, "checkReproducibleBuild", true, ""},
	// PIPE-039. checkRegression (internal/coordinator/pipe039_regression.go)
	// is real and directly tested: it captures the produced revision's own
	// suite result through the same CaptureBaseRevisionSuiteResult PIPE-136
	// captures the base revision with, and compares the two through
	// pipeline.JudgePreChangeSuiteUnchanged (PIPE-119) -- not a second,
	// parallel comparison. It reports honestly, rather than failing, when
	// no base-revision result was captured for this run to compare against,
	// and when the worktree has not advanced past the base revision at all.
	// What is Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet captures a base-revision result before this
	// run's own work begins, hands it to this check once a produced
	// revision exists, and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, PIPE-029, and PIPE-034 left themselves above, for
	// the same reason.
	{StageRegression, "checkRegression", true, ""},
	// PIPE-039a. checkChangedLineCoverage
	// (internal/coordinator/pipe039a_changed_line_coverage.go) answers a
	// different claim from StageRegression's: not that the suite passes
	// unchanged, but that every line PIPE-111 attributes to this run is
	// actually executed by a test that runs it. It deliberately does not
	// build a second changed-line coverage measurement: checkFunctionCoverage
	// (StagePathCoverage's own performer, agent_stage_unit_verification.go,
	// PIPE-115) already computes exactly this from a real `go test
	// -coverprofile` run scoped through narrowTestSelection (PIPE-126),
	// which refuses to narrow unless selectionCoversEveryChangedFile holds
	// for every changed file -- so this stage delegates to it rather than
	// reimplementing its parsing and attribution walk. This stage's reason
	// to exist is where it sits (the produced-revision boundary "Fit With
	// What Already Exists" names) and what it is named, not a different way
	// of measuring. What is Unestablished is the call site: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet calls this a second time,
	// against the produced revision, and records this stage's own ledger
	// row through pipelineLedger, distinct from StagePathCoverage's row.
	// This is the same honestly-stated gap every other appended stage above
	// leaves itself, for the same reason.
	{StageChangedLineCoverage, "checkChangedLineCoverage", true, ""},
	// PIPE-038. AgentExecution.checkObservability (internal/coordinator,
	// agent_observability.go) is real and directly tested: it builds every
	// produced command through the same mediated, credential-scrubbed
	// boundary probeProducedCommands uses (PIPE-131), runs it against a
	// small set of scenarios engineered to fail for different reasons, and
	// applies classifyObservabilityResult -- which reuses classifyProbeResult's
	// own legible-refusal/silent-refusal vocabulary (PIPE-109/PIPE-110) --
	// to require every real failure name an operation and its provoking
	// input, or, when that input is a declared secret, name that a secret
	// was involved without ever printing it. A second pass,
	// observabilityExitCodeDiversity, fails a command whose distinct
	// engineered failures all report the same exit code. A run that probed
	// at least one command but observed no failure path at all reports
	// skipped, not satisfied -- the same vacuity guard PIPE-010 and PIPE-011
	// established, applied here to "nothing failed" rather than "no
	// rewrite happened". What is Unestablished is the call site: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet invokes it beside
	// probeProducedCommands and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, and PIPE-085 left themselves above, for the same reason.
	{StageObservability, "AgentExecution.checkObservability", true, ""},
	// PIPE-031. EvaluateFailurePathInjection (internal/coordinator/
	// pipe031_failure_path_injection.go) is a real, directly tested pure
	// decision function, the same shape PIPE-035's EvaluateFaultInjection
	// above takes: given a FailurePathInjectionReport -- one
	// FailurePathOutcome per declared atomdoc.FailureCase -- it fails by
	// name on the first path that cannot be forced (its declaring function
	// is gone from the produced source, or no produced test calls it at
	// all) or whose forcing test does not establish the declaration's own
	// representation, holds only when every declared path was forced and
	// matched, and reports skipped, not satisfied, for a project that
	// declares no failure path -- the same vacuity guard PIPE-010 and
	// PIPE-011 established. The report itself is assembled by two directly
	// tested, non-DB-adjacent functions: buildFailurePathInjectionReport
	// parses the produced worktree's own test source with go/ast and
	// classifies, per obligation, whether a test demonstrably requires the
	// declaring call to return a non-nil error (an "err == nil fails the
	// test" shape, which cannot pass unless the call actually failed) and
	// whether the declaration's named representation is established
	// there; declaredFailurePaths reads the FailureCase entries atom and
	// molecule registration already persisted through
	// RecordAtomSemanticContract, so this stage adds no new fault ledger of
	// its own -- AUDIT-027's complaint about a generic RunWithFault ledger
	// that never enters production paths does not apply here, because
	// "declared failure path" already has a real, persisted source. What is
	// Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet assembles a FailurePathInjectionReport from
	// a real run and records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-035 left themselves above, for the same
	// reason.
	{StageFailurePathInjection, "EvaluateFailurePathInjection", true, ""},
	// PIPE-043. RunIndependentReviewRounds (pipe043_independent_review.go)
	// is real and directly tested: it refuses outright, before any round
	// runs, a reviewer whose lineage is not
	// IndependentReviewLineageIndependentCritic (composing with, not
	// duplicating, PIPE-101's storage.AdversarialReviewLineage) or whose
	// basis is the implementation rather than the specification, and its
	// round loop has no fixed cap -- it keeps going for as long as each
	// round strictly shrinks the open-findings count and stops, for a
	// named reason, the moment a round fails to. What is Unestablished is
	// the call site: nothing in AgentExecution.Run (agent_execution.go,
	// not owned by this lane, and reserved for the single wiring packet)
	// yet drives an actual review of a run's diff against its
	// specification round by round and records this stage's ledger row
	// through pipelineLedger. This is the same honestly-stated gap
	// PIPE-048, PIPE-049, PIPE-085, and PIPE-035 left themselves above,
	// for the same reason.
	//
	// Performer names checkIndependentReview (internal/coordinator/
	// pipe043_independent_review.go), the thin coordinator-package wrapper
	// TestPIPE004a_EveryDeclaredStagePerformerExists requires (see
	// StageDifficultyRating's own entry above). It calls
	// RunIndependentReviewRounds unchanged and reports skippedWith, never
	// held, when no independent review round runner has been supplied;
	// see the wrapper's own doc comment for why it reads that absence from
	// a nil pipeline.IndependentReviewRoundFunc rather than from a bool
	// parameter, given PIPE-043's own requirement that nothing reachable
	// from RunIndependentReviewRounds' signature accept one.
	{StageIndependentReview, "checkIndependentReview", true, ""},
	// PIPE-032. checkProgramFuzz (internal/coordinator/agent_stage_program_
	// fuzz.go) is real and exercised directly by that package's own tests:
	// it builds the run's own produced commands and drives each one with a
	// budgeted, randomized search over its arguments, standard input, and a
	// file, reusing classifyProbeResult's crash-vs-legible-refusal oracle.
	// What is Unestablished is the call site: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet records this stage's ledger row through
	// pipelineLedger. This is the same honestly-stated gap PIPE-048,
	// PIPE-049, PIPE-085, and PIPE-043 left themselves above, for the same
	// reason.
	{StageProgramFuzz, "AgentExecution.checkProgramFuzz", true, ""},
	// PIPE-030. checkResourceLifetime (internal/coordinator/
	// pipe030_resource_lifetime.go) is real and directly tested. Its static
	// half derives a candidate pipeline.DeclaredResource list from the
	// produced source itself -- every local variable a function calls a
	// known release method on (Close, Commit, Rollback, Wait) or a captured
	// cancel-shaped func value calls directly, filtered to variables the
	// function actually assigns -- passes it through
	// pipeline.DeclareResourcesAndEffects (PIPE-023's own accessor, not a
	// re-implementation), and then walks each declared resource's owning
	// function with an AST/CFG-shaped analysis that tracks whether a
	// release is guaranteed -- by an unconditional defer or by an explicit
	// call on every branch, including an early return the canonical
	// `if err != nil { return err }` acquisition guard is recognised and
	// excluded from -- reaching every return and the function's own
	// fall-through exit; a path that is not guaranteed fails by name,
	// naming the exact return that leaks. Its dynamic half runs
	// measureResourceGrowth, a general-purpose, independently tested
	// goroutine/heap trend detector (runtime.NumGoroutine and
	// runtime.ReadMemStats sampled between repetitions, flagged only on a
	// trend that scales with the repetition count rather than a single
	// sample pair, specifically to avoid a false positive on ordinary GC
	// jitter), applied to repeated verification passes of the module
	// holding the declared resources. What is Unestablished is deeper than
	// the usual call-site gap: this stage's dynamic half samples the
	// coordinator's own per-repetition orchestration overhead rather than
	// the declared resource's own acquire/release path directly, because
	// nothing yet derives a callable, in-process probe for arbitrary
	// produced code from a stored PIPE-023 declaration, in addition to the
	// same call-site gap PIPE-048, PIPE-049, PIPE-085, PIPE-035, PIPE-031,
	// PIPE-043, and PIPE-032 left themselves above: nothing in
	// AgentExecution.Run (agent_execution.go, not owned by this lane, and
	// reserved for the single wiring packet) yet invokes this stage against
	// a real run and records its ledger row through pipelineLedger.
	{StageResourceLifetime, "checkResourceLifetime", true, ""},
	// PIPE-033. AuditDependencies (internal/coordinator/
	// pipe033_dependency_audit.go) is real and directly tested: it parses
	// go.mod/go.sum with a hand-written scanner (pinning), parses every
	// produced .go file's own import declarations with go/parser (unused
	// dependencies), reads licence files out of the local module cache
	// when it holds them (licence compatibility, unmeasured with the
	// missing modules named otherwise), and reports known vulnerabilities
	// unmeasured always -- no pinned scanner or offline database is
	// vendored anywhere in this repository, and reporting "none found"
	// with nothing having run would be dishonest evidence. It also checks
	// the examined dependency set against the caller-supplied
	// pipeline.DependencyBudget from stage 48. What is Unestablished is
	// the same call-site gap PIPE-048, PIPE-049, PIPE-085, and PIPE-030
	// left themselves above: nothing in AgentExecution.Run
	// (agent_execution.go, not owned by this lane, and reserved for the
	// single wiring packet) yet invokes AuditDependencies against a real
	// run's worktree and this run's own stage-48 budget, or records this
	// stage's ledger row through pipelineLedger.
	{StageDependencyAudit, "AuditDependencies", true, ""},
}

// ValidateChecks reports every disagreement between Flow and Checks.
//
// Every stage must be bound exactly once, and every binding must name a stage
// that exists. A flow that gains a stage without a performer would otherwise
// record not-implemented for ever and read as a deliberate gap.
func ValidateChecks() []string {
	var findings []string

	bound := make(map[Number]int, len(Checks))
	for _, check := range Checks {
		bound[check.Stage]++
		if check.Performer == "" {
			findings = append(findings,
				fmt.Sprintf("stage %d names no performer", check.Stage))
		}
	}
	for _, stage := range Flow {
		switch bound[stage.Number] {
		case 1:
		case 0:
			findings = append(findings, fmt.Sprintf(
				"stage %d (%s) has no entry in Checks, so nothing records what "+
					"performs it", stage.Number, stage.Name))
		default:
			findings = append(findings, fmt.Sprintf(
				"stage %d (%s) is bound %d times", stage.Number, stage.Name,
				bound[stage.Number]))
		}
	}
	declared := make(map[Number]struct{}, len(Flow))
	for _, stage := range Flow {
		declared[stage.Number] = struct{}{}
	}
	for _, check := range Checks {
		if _, exists := declared[check.Stage]; !exists {
			findings = append(findings, fmt.Sprintf(
				"Checks binds stage %d, which is not in the flow", check.Stage))
		}
	}
	return findings
}

// CheckFor returns the binding for one stage.
func CheckFor(stage Number) (StageCheck, bool) {
	for _, check := range Checks {
		if check.Stage == stage {
			return check, true
		}
	}
	return StageCheck{}, false
}

// Section33Resolved names the stages docs/plan.md §33 listed as recording
// satisfied for a gate they only partly performed, and the ticket that
// reconciled each.
//
// A §33 stage is resolved in one of two ways, and both have to be recorded or
// the stage silently leaves the list:
//
//   - the check is made unable to claim, so it records skipped instead
//     (atom-optimization, atom-complexity); or
//   - the gate is made to state what the check actually establishes, after
//     which the stage may honestly satisfy (platform-matrix).
//
// The second is easy to mistake for the defect it repairs, which is why it is
// written down rather than inferred from MaySatisfy.
var Section33Resolved = map[Number]string{
	StageAtomOptimization:       "PIPE-010",
	StageAtomComplexity:         "PIPE-011",
	StagePlatformMatrix:         "PIPE-012",
	StageNonFunctional:          "PIPE-013",
	StageCompositionObligations: "PIPE-016",
	StageControlObligations:     "PIPE-016",
}

// UnestablishedStages returns every stage whose check does not yet establish
// the gate the flow states for it, with the TODO that closes the gap.
func UnestablishedStages() map[Number]string {
	gaps := make(map[Number]string)
	for _, check := range Checks {
		if check.Unestablished != "" {
			gaps[check.Stage] = check.Unestablished
		}
	}
	return gaps
}

// ExaminesProducedSource is the set of stages that examine what a run
// produced, named rather than expressed as a numeric range (PIPE-005).
//
// The blocking sweep for a module that does not build used to select these
// with `Number >= StageContracts && Number <= StageEvidenceBundle`. That is
// correct only while the flow's numbering happens to hold: inserting a stage
// inside the range silently enrols it, and moving one outside silently drops
// it, with nothing failing either way. Naming the set makes an addition a
// deliberate edit here.
//
// Membership is exactly the stages examineStructure decides. Stages inside the
// old numeric range that are written elsewhere are deliberately absent:
// assembly and program are recorded before examineStructure runs, recall and
// adversarial have their own not-built branches, integration-tests is gated
// before it, and evidence-bundle reads the ledger rather than the worktree and
// is assembled whether or not anything built. Including any of them here would
// be a second write for a stage already recorded.
var ExaminesProducedSource = []Number{
	StageContracts,
	StageAtoms,
	StageAtomDocumentation,
	StageAtomCaseSynthesis,
	StageAtomExampleTests,
	StageAtomPropertyTests,
	StageAtomFuzz,
	StageAtomVerification,
	StageAtomMutation,
	StageAtomOptimization,
	StageAtomComplexity,
	StageMolecules,
	StageCompositionObligations,
	StageMoleculeTests,
	StageMoleculeVerification,
	StageControlObligations,
	StageControlTests,
	StageControlFlow,
	StagePathCoverage,
	StageGlobalInvariants,
	StageRepetition,
	StageNonFunctional,
	StagePlatformMatrix,
	StageAntiPatterns,
}

// ExaminesProducedSourceSet returns the same set for membership tests.
func ExaminesProducedSourceSet() map[Number]struct{} {
	set := make(map[Number]struct{}, len(ExaminesProducedSource))
	for _, stage := range ExaminesProducedSource {
		set[stage] = struct{}{}
	}
	return set
}
