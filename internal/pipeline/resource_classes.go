package pipeline

import "fmt"

// ResourceClass names what a stage's check needs from the worktree while it
// runs, which is what actually forces serialisation, not the dependency
// graph (PIPE-059). Two checks that both only read source may run side by
// side no matter what Requirements says about them; one check that rewrites
// source in place may not run beside anything that reads it, even a stage
// Requirements does not connect it to at all.
type ResourceClass string

const (
	// ResourceClassPureAST performs no external process and mutates nothing:
	// it parses already-written source with go/parser, reads the run's own
	// durable records, or reasons about the request text, and computes its
	// verdict from that alone. It never shells out to `go build` or `go
	// test`, so it never contends with the module's build cache, a test
	// binary, or a produced source file. Every stage whose performer touches
	// the worktree only by parsing it — or touches no worktree file at all,
	// because it decides something about the request or the run's own
	// ledger instead — belongs here. It is also the default for a stage
	// this table cannot verify against its own performer's source (see
	// StageResourceClass.Reason): the weakest resource claim is the safest
	// one to default an unverified entry to, because it never licenses
	// running that stage beside an exclusive-mutating one on a false
	// assumption of safety — it only ever under-parallelizes an unverified
	// stage, never corrupts one.
	ResourceClassPureAST ResourceClass = "pure-ast"
	// ResourceClassBuildOnly compiles the module — `go build` — without
	// executing anything it produces. Compiling reads the worktree's source
	// and writes only to the Go build cache (`go build ./...` against
	// multiple packages discards its link output rather than writing a
	// binary into the worktree), so a build-only check may run concurrently
	// with a pure-ast one or another build-only one.
	ResourceClassBuildOnly ResourceClass = "build-only"
	// ResourceClassSuiteRead runs the module's tests, its fuzz targets, or
	// its own built binary — `go test`, `go test -fuzz`, or executing a
	// produced command. It reads the worktree's source and may write a
	// transient, check-owned artifact outside the produced source a run is
	// answerable for (a coverage profile at a fixed, check-owned path; a
	// fuzz corpus entry under testdata/fuzz), but it never rewrites a
	// produced source file, so it may still run concurrently with anything
	// except an exclusive-mutating check.
	ResourceClassSuiteRead ResourceClass = "suite-read"
	// ResourceClassExclusiveMutating writes a produced source file in place
	// and restores it afterward. Mutation testing (StageAtomMutation, and
	// StageMoleculeMutation over a disjoint composition-level candidate set)
	// is what the flow performs this way, deliberately: PIPE-127/128/129
	// splice a replacement operator into a produced file's bytes, build and
	// test against the mutant, and restore the original content before the
	// next candidate. While a mutant sits on disk, a concurrent read of that
	// file — another check's parse, another check's `go test` — sees a
	// deliberately broken program and may report a false defect against it;
	// a concurrent write races the restore that must return the file to
	// what the run actually produced, and losing that race is how a
	// deliberately broken file ships. A stage of this class may not share a
	// scheduling wave with any other stage, of any class, including another
	// exclusive-mutating one.
	ResourceClassExclusiveMutating ResourceClass = "exclusive-mutating"
)

// Valid reports whether a value is one of the four declared classes.
func (class ResourceClass) Valid() bool {
	switch class {
	case ResourceClassPureAST, ResourceClassBuildOnly, ResourceClassSuiteRead,
		ResourceClassExclusiveMutating:
		return true
	default:
		return false
	}
}

// Exclusive reports whether a stage of this class must run alone: nothing
// else may share its scheduling wave (PIPE-059).
func (class ResourceClass) Exclusive() bool {
	return class == ResourceClassExclusiveMutating
}

// StageResourceClass binds one stage to the resource class its check needs.
type StageResourceClass struct {
	// Stage is the position in the flow this entry describes.
	Stage Number
	// Class is the resource class PIPE-059 schedules this stage's check
	// under.
	Class ResourceClass
	// Reason records what was actually read in the check's own source to
	// justify the classification — which exec.Command calls it makes, if
	// any, and whether it ever calls os.WriteFile against a produced
	// source path — or, for a stage whose performer lives in a file this
	// lane does not own (agent_execution.go, skip_audit.go), names that
	// boundary explicitly and says the entry is inferred from the stage's
	// own gate and Checks.Performer rather than confirmed against the
	// implementation, so a later lane touching that file knows to
	// re-verify it before relying on it.
	Reason string
}

// ResourceClasses binds every stage in Flow to the resource class its check
// needs (PIPE-059).
//
// Every entry for a stage whose performer lives in this lane's owned files —
// internal/pipeline and internal/coordinator's agent_stage_*.go /
// agent_proof_obligations.go / agent_stage_delivery.go files — was
// classified by reading that performer's body for exec.Command and
// os.WriteFile calls, not guessed from the stage's name or its Requirements
// entry: a stage that reads the worktree only through go/parser is
// pure-ast even where its declared gate sounds like it should be heavier
// (StageGlobalInvariants, for example, only parses import declarations),
// and a stage that shells out to `go test` is suite-read even where its
// gate sounds purely structural (StageMoleculeVerification's discharge
// calls checkMoleculeVerification, which runs each molecule's own tests).
//
// checkMutations (StageAtomMutation) and checkMoleculeMutation
// (StageMoleculeMutation) are the only entries classified exclusive-mutating:
// the only two checkers in the whole flow that call os.WriteFile against a
// path under the worktree's produced source, each over its own disjoint
// candidate set (operator-level for the former, composition-wiring for the
// latter).
var ResourceClasses = []StageResourceClass{
	// Phase A — intake and specification. None of these read the worktree at
	// all: they reason about the request text, or about a plan derived from
	// it, entirely inside AgentExecution.Run (agent_execution.go, not owned
	// by this lane). No exec.Command call names them.
	{StageInstructions, ResourceClassPureAST,
		"performed in AgentExecution.Run (agent_execution.go); records the " +
			"request and its acceptance examples, touching no worktree file"},
	{StageClarification, ResourceClassPureAST,
		"performed by resolveAmbiguity (agent_execution.go); reasons about " +
			"the request text, not the worktree"},
	{StageAtomicInstructions, ResourceClassPureAST,
		"performed by AgentExecution.planFromRequirement (agent_execution.go); " +
			"splits the request into units, touching no worktree file"},
	{StageDecompositionCover, ResourceClassPureAST,
		"performed in AgentExecution.Run (agent_execution.go); compares " +
			"units against acceptance criteria, touching no worktree file"},
	{StageContracts, ResourceClassPureAST,
		"describeContracts (agent_stage_delivery.go) calls only " +
			"readProducedFunctions, which parses with go/parser; no " +
			"exec.Command"},
	{StageRecall, ResourceClassPureAST,
		"performed by AgentExecution.recallKnownAtoms (agent_stage_recall.go, " +
			"not owned by this lane); matches a contract against a durable " +
			"registry, not the worktree"},

	// Phase B — atoms.
	{StageAtomCaseSynthesis, ResourceClassPureAST,
		"checkCaseCoverage (agent_stage_cases.go) calls readProducedFunctions " +
			"and testsNaming, both go/parser only; no exec.Command"},
	{StageAtomExampleTests, ResourceClassPureAST,
		"checkAtomTests (agent_stage_structure.go) reads the shared " +
			"producedFunctionCache, which only ever parses; no exec.Command"},
	{StageAtomPropertyTests, ResourceClassPureAST,
		"checkPropertyTests (agent_stage_unit_verification.go) parses test " +
			"files for a for/range loop with go/parser; no exec.Command"},
	{StageAtoms, ResourceClassPureAST,
		"checkAtoms (agent_stage_structure.go) reads the shared " +
			"producedFunctionCache, which only ever parses; no exec.Command"},
	{StageAtomVerification, ResourceClassSuiteRead,
		"checkAtomVerification (agent_stage_unit_verification.go) calls " +
			"runNamedTests, which runs `go test -run <pattern> ./...`"},
	{StageAtomFuzz, ResourceClassSuiteRead,
		"checkFuzzing (agent_stage_checks.go) runs " +
			"`go test -run=^$ -fuzz=. ./...`, which may write new corpus " +
			"entries under testdata/fuzz but never rewrites produced source"},
	{StageAtomMutation, ResourceClassExclusiveMutating,
		"checkMutations (agent_stage_mutation.go) calls os.WriteFile against " +
			"the exact produced-source path it is scoring, runs `go build` " +
			"and `go test` against the mutated file, then writes the " +
			"original bytes back before the next candidate — the only " +
			"checker in the flow that rewrites produced source in place"},
	{StageAntiPatterns, ResourceClassPureAST,
		"checkAntiPatterns (agent_stage_antipatterns.go) parses produced " +
			"source with go/parser and looks for syntactic patterns; no " +
			"exec.Command"},
	{StageAtomOptimization, ResourceClassPureAST,
		"checkPerformanceOptimization parses attributed source and recognizes a bounded set of avoidable hot-loop costs; it does not mutate files or start a process"},
	{StageAtomComplexity, ResourceClassSuiteRead,
		"checkComplexityWithRunner executes bounded Go benchmarks through the mediated verification runner and parses time/allocation growth"},
	{StageAtomDocumentation, ResourceClassPureAST,
		"checkAtomDocumentation (agent_stage_structure.go, via " +
			"documentedNamesCached) reads the shared producedFunctionCache, " +
			"which only ever parses; no exec.Command"},

	// Phase C — molecules.
	{StageCompositionObligations, ResourceClassPureAST,
		"composeCompositionObligations (agent_proof_obligations.go) parses " +
			"produced source and writes to the durable obligation store, not " +
			"the worktree; no exec.Command"},
	{StageMoleculeTests, ResourceClassPureAST,
		"checkMoleculeTests (agent_stage_obligations.go) calls " +
			"readProducedFunctions and testsNaming, both go/parser only; no " +
			"exec.Command"},
	{StageMolecules, ResourceClassPureAST,
		"checkMolecules (agent_stage_structure.go) reads the shared " +
			"producedFunctionCache, which only ever parses; no exec.Command"},
	{StageMoleculeVerification, ResourceClassSuiteRead,
		"dischargeMoleculeVerification (agent_proof_obligations.go) calls " +
			"checkMoleculeVerification, whose verifyEachUnit runs " +
			"`go test -run <pattern> ./...` per molecule"},

	// Phase D — control flow.
	{StageControlObligations, ResourceClassPureAST,
		"composeControlObligations (agent_proof_obligations.go) parses " +
			"produced source and writes to the durable obligation store, not " +
			"the worktree; no exec.Command"},
	{StageControlTests, ResourceClassPureAST,
		"checkControlTests (agent_stage_obligations.go) calls " +
			"readProducedFunctions and testedNames, both go/parser only; no " +
			"exec.Command"},
	{StageControlFlow, ResourceClassPureAST,
		"dischargeControlFlow (agent_proof_obligations.go) calls " +
			"checkControlFlow, which counts branches from the parsed tree; " +
			"no exec.Command"},
	{StagePathCoverage, ResourceClassSuiteRead,
		"checkFunctionCoverage (agent_stage_unit_verification.go) runs " +
			"`go test -coverprofile=<worktree>/.codeflux-coverage.out ./...`"},

	// Phase E — the program.
	{StageAssembly, ResourceClassBuildOnly,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); the flow's own gate says the pieces are 'wired into " +
			"a module that compiles, checked before anything is run', which " +
			"names compiling and nothing heavier — not verified against the " +
			"implementation"},
	{StageProgram, ResourceClassBuildOnly,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); the flow's own gate is only 'a build artifact " +
			"exists' — not verified against the implementation"},
	{StageIntegrationTests, ResourceClassSuiteRead,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); the flow's own gate is 'components are exercised " +
			"together, with nothing mocked', which means running the built " +
			"program — not verified against the implementation"},
	{StageEndToEndTests, ResourceClassSuiteRead,
		"performed by AgentExecution.checkAcceptance (agent_execution.go, not " +
			"owned by this lane); the flow's own gate is 'the built " +
			"executable reproduces every acceptance example exactly', which " +
			"means running the built binary — not verified against the " +
			"implementation"},

	// Phase F — verification depth.
	{StageGlobalInvariants, ResourceClassPureAST,
		"checkGlobalInvariants (agent_stage_checks.go) parses only import " +
			"declarations with parser.ImportsOnly; no exec.Command"},
	{StageAdversarial, ResourceClassSuiteRead,
		"performed by AgentExecution.probeProducedCommands (agent_execution.go, " +
			"not owned by this lane); the flow's own gate is about feeding " +
			"'hostile input' to the program, which means running the built " +
			"binary — not verified against the implementation"},
	{StageRepetition, ResourceClassSuiteRead,
		"checkRepetition (agent_stage_checks.go) runs `go test -count=1 " +
			"./...` three times"},
	{StagePlatformMatrix, ResourceClassSuiteRead,
		"checkPlatformMatrix (agent_stage_checks.go) runs `go test ./...` on " +
			"the host platform and `go build ./...` for each declared cross " +
			"target; classified by the heavier of the two calls it makes"},
	{StageNonFunctional, ResourceClassSuiteRead,
		"checkNonFunctional (agent_stage_checks.go) runs `go test -count=1 " +
			"./...` once, timed"},

	// Phase G — delivery. None of these read the worktree's source: the
	// bundle and the acceptance decision are both about the run's own
	// ledger, which lives in durable storage rather than the worktree.
	{StageEvidenceBundle, ResourceClassPureAST,
		"AgentExecution.assembleEvidence (agent_stage_delivery.go) reads " +
			"ListPipelineStages from durable storage, not the worktree"},
	{StageHumanAcceptance, ResourceClassPureAST,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); a person's decision, recorded, touching no " +
			"worktree file"},
	{StageDeliver, ResourceClassPureAST,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); the flow's own gate is about handing over the " +
			"accepted change and its evidence — not verified against the " +
			"implementation"},

	// PIPE-020/PIPE-042 stages, appended additively at the numeric end of
	// the flow; see their own doc comments in stages.go for why their
	// number does not match their conceptual position.
	{StageAcceptanceOracle, ResourceClassSuiteRead,
		"performed by AgentExecution.checkAcceptanceOracle (agent_execution.go, " +
			"not owned by this lane); the flow's own gate is about running " +
			"'every declared acceptance example' against the repository, " +
			"which means executing the built program — not verified against " +
			"the implementation"},
	{StageSkipAudit, ResourceClassPureAST,
		"checkSkipAudit (skip_audit.go, not owned by this lane) classifies " +
			"this run's own ledger rows, which live in durable storage, not " +
			"the worktree"},

	// PIPE-048/PIPE-049 stages, appended additively at the numeric end of
	// the flow for the same reason StageAcceptanceOracle/StageSkipAudit
	// were; see their own doc comments in stages.go.
	{StageAtomRegistration, ResourceClassPureAST,
		"AgentExecution.registerVerifiedAtoms (agent_stage_registration.go) " +
			"parses produced source with go/parser to locate a schema-v1 " +
			"//codeflux:atom comment and writes only to SQLite through " +
			"storage.CreateAtomDocumentationRevision; no exec.Command, no " +
			"os.WriteFile against the worktree"},
	{StageMoleculeRegistration, ResourceClassPureAST,
		"AgentExecution.registerVerifiedMolecules (agent_stage_registration.go) " +
			"is the same registerProducedDeclarations core as atom-registration, " +
			"over the produced functions that compose others; no exec.Command, " +
			"no os.WriteFile against the worktree"},

	// PIPE-085 stage, appended additively at the numeric end of the flow for
	// the same reason StageAcceptanceOracle/StageSkipAudit/StageAtomRegistration
	// were; see StageDifficultyRating's own doc comment in stages.go.
	{StageDifficultyRating, ResourceClassPureAST,
		"RateDifficultyFromContract (pipe086_087_difficulty_rubric.go) reads " +
			"only the ContractProperties its caller derived from " +
			"describeContracts' own evidence; it parses nothing itself, calls " +
			"no exec.Command, and writes nothing"},

	// PIPE-037 stage, appended additively at the numeric end of the flow for
	// the same reason StageAcceptanceOracle/StageSkipAudit/StageAtomRegistration/
	// StageDifficultyRating were; see StageSecurityVerification's own doc
	// comment in stages.go.
	{StageSecurityVerification, ResourceClassPureAST,
		"VerifySecurityAgainstThreatModel (pipe037_security_verification.go) " +
			"parses caller-supplied source with go/parser and compares " +
			"caller-captured channel text against caller-declared secret " +
			"bytes; it never runs the produced program itself, calls no " +
			"exec.Command, and writes nothing"},

	// PIPE-022 stage, appended additively at the numeric end of the flow for
	// the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageDataModel's own doc comment in stages.go.
	{StageDataModel, ResourceClassPureAST,
		"ValidateDataModel (pipe022_data_model.go) validates only the " +
			"already-declared DataModelDeclaration value its caller passes " +
			"it; it parses nothing, calls no exec.Command, and writes nothing"},

	// PIPE-021 stage, appended additively at the numeric end of the flow for
	// the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageSpecificationReview's own doc comment in stages.go.
	{StageSpecificationReview, ResourceClassPureAST,
		"performed in AgentExecution.Run (agent_execution.go, not owned by " +
			"this lane); a person's decision on the contracts, data model, " +
			"and threat model, recorded before any code exists, touching no " +
			"worktree file"},

	// PIPE-023 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageResourceAndEffectDeclaration's own doc comment in stages.go.
	{StageResourceAndEffectDeclaration, ResourceClassPureAST,
		"DeclareResourcesAndEffects (pipe023_resource_declaration.go) " +
			"validates only the already-declared DeclaredResource values its " +
			"caller passes it; it parses nothing, calls no exec.Command, and " +
			"writes nothing"},

	// PIPE-024 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageThreatModel's own doc comment in stages.go.
	{StageThreatModel, ResourceClassPureAST,
		"NewThreatModel (pipe024_threat_model.go) validates only the " +
			"already-declared TrustBoundary/UntrustedInput/DeclaredSecret/" +
			"NeverEmitValue values its caller passes it, and its own secret " +
			"scrub runs an in-memory redact.Pipeline over short label " +
			"strings; it parses no worktree file, calls no exec.Command, and " +
			"writes nothing to the worktree"},

	// PIPE-025 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageConcurrencyModel's own doc comment in stages.go.
	{StageConcurrencyModel, ResourceClassPureAST,
		"ValidateConcurrencyModel (pipe025_concurrency_model.go) validates " +
			"only the already-declared ConcurrencyModel value its caller " +
			"passes it; it parses nothing, calls no exec.Command, and " +
			"writes nothing"},

	// PIPE-026 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageDependencyBudget's own doc comment in stages.go.
	{StageDependencyBudget, ResourceClassPureAST,
		"NewDependencyBudget (pipe026_dependency_budget.go) validates only " +
			"the already-declared DependencyBudgetEntry values its caller " +
			"passes it; it parses nothing, calls no exec.Command, and " +
			"writes nothing"},

	// PIPE-027 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating/StageDependencyBudget
	// were; see StageMoleculePropertyTests' own doc comment in stages.go.
	{StageMoleculePropertyTests, ResourceClassPureAST,
		"checkMoleculePropertyTests (pipe027_molecule_property_tests.go) " +
			"parses only produced test files with go/parser to find, per " +
			"molecule, a table-driven test that calls the molecule's own " +
			"name; no exec.Command, no os.WriteFile"},

	// PIPE-028 stage, appended additively at the numeric end of the flow for
	// the same reason StageMoleculePropertyTests above was; see
	// StageMoleculeMutation's own doc comment in stages.go.
	{StageMoleculeMutation, ResourceClassExclusiveMutating,
		"checkMoleculeMutation (agent_stage_molecule_mutation.go) calls " +
			"os.WriteFile against the exact produced-source path holding the " +
			"molecule it is planting a composition mutant into, runs `go " +
			"build` and `go test ./...` against the mutant, then writes the " +
			"original bytes back before the next candidate -- the same " +
			"write-build-test-restore shape StageAtomMutation's own entry " +
			"above documents, over a disjoint candidate set"},

	// PIPE-036 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageCrashRecovery's own doc comment in stages.go.
	{StageCrashRecovery, ResourceClassSuiteRead,
		"checkCrashRecovery (internal/coordinator/agent_stage_crash_" +
			"recovery.go) builds and repeatedly executes the produced " +
			"tree's discovered durable-effect-log entry points and kills " +
			"them with os.Process.Kill; it reads " +
			"the worktree's source to build it and writes only to a check-" +
			"owned temporary state directory outside the produced tree, " +
			"never rewriting a produced source file, so it may run " +
			"concurrently with anything except an exclusive-mutating check"},

	// PIPE-035 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating/StageCrashRecovery were;
	// see StageFaultInjection's own doc comment in stages.go.
	{StageFaultInjection, ResourceClassPureAST,
		"EvaluateFaultInjection (pipe035_fault_injection.go, this " +
			"package) is pure over a caller-assembled " +
			"FaultInjectionReport; it parses nothing and calls no " +
			"exec.Command itself. The report's own evidence -- proven in " +
			"internal/storage/pipe035_fault_injection_test.go and " +
			"internal/executor/pipe035_fault_injection_test.go -- opens a " +
			"check-owned temporary SQLite database and spawns a self-exec " +
			"helper subprocess of the test binary, neither of which is the " +
			"module's worktree, the module's build cache, or a produced " +
			"source file, so it never contends with anything this table " +
			"exists to serialise; classified PureAST rather than a stronger " +
			"class per this file's own default-to-the-weakest-claim rule"},

	// PIPE-029 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating/StageCrashRecovery/
	// StageFaultInjection were; see StageConcurrencyVerification's own doc
	// comment in stages.go.
	{StageConcurrencyVerification, ResourceClassSuiteRead,
		"AgentExecution.checkConcurrencyVerification (internal/coordinator/" +
			"pipe029_concurrency_verification.go) launches concurrent " +
			"interleaving probes against the produced program's own " +
			"code and, on a platform the Go race detector supports, " +
			"shells out to `go test -race` through the mediated command " +
			"boundary (PIPE-131) -- both read the worktree's source and " +
			"the module's build cache the same way StageAtomVerification's " +
			"own `go test` runs do, and neither rewrites a produced source " +
			"file, so it may run concurrently with anything except an " +
			"exclusive-mutating check"},

	// PIPE-034 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageReproducibleBuild's own doc comment in stages.go.
	{StageReproducibleBuild, ResourceClassBuildOnly,
		"checkReproducibleBuild (internal/coordinator/pipe034_reproducible_" +
			"build.go) copies the discovered module into two isolated " +
			"temporary directories outside the worktree and runs `go build` " +
			"against each; it never executes a produced binary and never " +
			"rewrites a file inside the worktree itself -- only the two " +
			"disposable copies it made and cleans up -- so it may run " +
			"concurrently with a pure-ast or another build-only check, the " +
			"same class StageProgram's own entry above documents"},

	// PIPE-039 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating/StageReproducibleBuild
	// were; see StageRegression's own doc comment in stages.go.
	{StageRegression, ResourceClassSuiteRead,
		"checkRegression (internal/coordinator/pipe039_regression.go) runs " +
			"`go build ./...` and `go test -json ./...` against the " +
			"produced revision through CaptureBaseRevisionSuiteResult " +
			"(PIPE-136); it reads the worktree's source and the module's " +
			"build cache, and never rewrites a produced source file, so it " +
			"may run concurrently with anything except an " +
			"exclusive-mutating check"},

	// PIPE-039a stage, appended additively at the numeric end of the flow
	// for the same reason StageRegression's own entry above was; see
	// StageChangedLineCoverage's own doc comment in stages.go.
	{StageChangedLineCoverage, ResourceClassSuiteRead,
		"checkChangedLineCoverage (internal/coordinator/" +
			"pipe039a_changed_line_coverage.go) delegates to " +
			"checkFunctionCoverage (StagePathCoverage's own performer), " +
			"which runs `go test -coverprofile=<worktree>/.codeflux-" +
			"coverage.out ./...`; same resource claim as StagePathCoverage's " +
			"own entry above for the same reason"},

	// PIPE-038 stage, appended additively at the numeric end of the flow
	// for the same reason StageAcceptanceOracle/StageSkipAudit/
	// StageAtomRegistration/StageDifficultyRating were; see
	// StageObservability's own doc comment in stages.go.
	{StageObservability, ResourceClassSuiteRead,
		"AgentExecution.probeObservability (internal/coordinator/" +
			"agent_observability.go) builds every produced command into a " +
			"check-owned, cleaned-up path outside the produced source " +
			"(.codeflux-observability-probe/, the same convention " +
			"probeProducedCommands' own .codeflux-probe/ uses) and then " +
			"runs the built binary against each engineered scenario; it " +
			"reads the worktree's source and never rewrites a produced " +
			"source file, so it may run concurrently with anything except " +
			"an exclusive-mutating check -- the same classification " +
			"StageAdversarial's own entry above gives for the identical " +
			"build-then-run shape"},

	// PIPE-040 stage, appended additively at the numeric end of the flow for
	// the same reason StageObservability's own entry above was; see
	// StageAPISurface's own doc comment in stages.go.
	{StageAPISurface, ResourceClassPureAST,
		"ComputeUnusedExports and JudgeAPISurfaceUnbroken " +
			"(pipe040_api_surface.go) parse already-written Go source with " +
			"go/parser and reason over the resulting ast.File values and " +
			"the ExportedSymbol slices a caller passes in; unlike " +
			"StageRegression and StageChangedLineCoverage's own entries " +
			"above, neither calls exec.Command -- there is no `go build` or " +
			"`go test` here, only a parse and a comparison -- and neither " +
			"calls os.WriteFile against a produced source path, so this is " +
			"the same pure-ast classification StageFailurePathInjection's " +
			"own entry below gives for an identical parse-then-decide shape"},

	// PIPE-041 stage, appended additively at the numeric end of the flow
	// for the same reason StageAPISurface's own entry above was; see
	// StageCompatibility's own doc comment in stages.go.
	{StageCompatibility, ResourceClassPureAST,
		"ValidateCompatibility (pipe041_compatibility.go) is a pure " +
			"decision over caller-supplied FieldSurfaceEntry, " +
			"LegacyReadEntry, and MigrationDirectionEvidence values; it " +
			"parses nothing, calls no exec.Command, and writes nothing -- " +
			"the same pure-ast classification StageAPISurface's own entry " +
			"above gives for a caller-supplied-facts validator. " +
			"ParseProtoMessageFields, which reads a real .proto file to " +
			"build a FieldSurfaceEntry in this stage's own tests, is not " +
			"the performer this table classifies"},

	// PIPE-031 stage, appended additively at the numeric end of the flow for
	// the same reason StageFaultInjection's own entry above was; see
	// StageFailurePathInjection's own doc comment in stages.go.
	{StageFailurePathInjection, ResourceClassPureAST,
		"EvaluateFailurePathInjection (internal/coordinator/" +
			"pipe031_failure_path_injection.go) is a pure decision over an " +
			"already-assembled report; the report itself comes from " +
			"buildFailurePathInjectionReport, which parses the worktree's " +
			"own test source with go/parser and go/ast, and from " +
			"declaredFailurePaths, which reads already-persisted registry " +
			"rows through the repository -- neither calls exec.Command or " +
			"os.WriteFile against a produced source path, so this is the " +
			"same pure-ast classification StageFaultInjection's own entry " +
			"above gives for the identical shape: real evidence gathered " +
			"without a build or a test run"},

	// PIPE-043 stage, appended additively at the numeric end of the flow
	// for the same reason StageFailurePathInjection's own entry above was;
	// see StageIndependentReview's own doc comment in stages.go.
	{StageIndependentReview, ResourceClassPureAST,
		"RunIndependentReviewRounds (pipe043_independent_review.go) is a " +
			"pure decision over caller-supplied round results and a " +
			"caller-supplied reviewer identity; it parses nothing, calls " +
			"no exec.Command, and writes nothing -- the review that " +
			"produces those round results is durable-registry work " +
			"(reading and writing adversarial_review_findings rows " +
			"through internal/storage), the same volatile, not-tree-local " +
			"shape recordAdversarialFindings already has, not a second " +
			"worktree read this classification would need to account for"},

	// PIPE-032 stage, appended additively at the numeric end of the flow
	// for the same reason StageIndependentReview's own entry above was; see
	// StageProgramFuzz's own doc comment in stages.go.
	{StageProgramFuzz, ResourceClassSuiteRead,
		"checkProgramFuzz (internal/coordinator/agent_stage_program_fuzz.go) " +
			"builds the run's own produced commands with `go build` and " +
			"executes each built binary against a budgeted, randomized set " +
			"of arguments, standard input, and files, exactly as " +
			"probeProducedCommands does for a fixed set; it never rewrites " +
			"produced source"},

	// PIPE-033 stage, appended additively at the numeric end of the flow
	// for the same reason StageProgramFuzz's own entry above was; see
	// StageDependencyAudit's own doc comment in stages.go.
	{StageDependencyAudit, ResourceClassPureAST,
		"AuditDependencies (internal/coordinator/pipe033_dependency_audit.go) " +
			"parses go.mod/go.sum with a hand-written line scanner and " +
			"every produced .go file's own import declarations with " +
			"go/parser, and reads licence files from the local module " +
			"cache -- a read outside the worktree, but still no " +
			"exec.Command and no os.WriteFile against a produced source " +
			"path, the same read-only shape that keeps it from contending " +
			"with a build cache or a test binary. It reads GOMODCACHE " +
			"content that can change independently of the worktree's own " +
			"immutable bytes, which is why it is not also listed in " +
			"deterministicTreeLocalStages (descriptors.go): its verdict is " +
			"not a pure function of produced-tree bytes alone"},

	// PIPE-030 stage, appended additively at the numeric end of the flow;
	// see StageResourceLifetime's own doc comment in stages.go.
	{StageResourceLifetime, ResourceClassSuiteRead,
		"checkResourceLifetime (internal/coordinator/pipe030_resource_" +
			"lifetime.go) parses produced source with go/parser for its " +
			"static half, and for its dynamic half shells out to `go test " +
			"-run ^$ -count=1 ./...` repeatedly through the mediated " +
			"verification runner, the same class checkRepetition and " +
			"checkAtomVerification classify their own `go test` calls " +
			"under; it never rewrites produced source"},
}

// ResourceClassFor returns the declared resource class for one stage.
func ResourceClassFor(stage Number) (ResourceClass, bool) {
	for _, entry := range ResourceClasses {
		if entry.Stage == stage {
			return entry.Class, true
		}
	}
	return "", false
}

// ResourceClassMap renders ResourceClasses as a lookup table, which is the
// shape a scheduler actually wants: one map read per stage rather than a
// linear scan of the declaration order every time.
func ResourceClassMap() map[Number]ResourceClass {
	classes := make(map[Number]ResourceClass, len(ResourceClasses))
	for _, entry := range ResourceClasses {
		classes[entry.Stage] = entry.Class
	}
	return classes
}

// ValidateResourceClasses reports every disagreement it can find between
// Flow and ResourceClasses, following the same shape
// ValidateRequirementsTable and ValidateChecks already established: every
// stage bound exactly once, every binding naming a real stage, and every
// binding using one of the four declared classes.
func ValidateResourceClasses() []string {
	return ValidateResourceClassesTable(ResourceClasses)
}

// ValidateResourceClassesTable is ValidateResourceClasses against an
// explicit table, so a test can feed a deliberately broken one and prove
// each check actually discriminates.
func ValidateResourceClassesTable(classes []StageResourceClass) []string {
	var findings []string

	bound := make(map[Number]int, len(classes))
	for _, entry := range classes {
		bound[entry.Stage]++
	}
	for _, stage := range Flow {
		switch bound[stage.Number] {
		case 1:
		case 0:
			findings = append(findings, fmt.Sprintf(
				"stage %d (%s) has no entry in ResourceClasses, so it cannot "+
					"be scheduled", stage.Number, stage.Name))
		default:
			findings = append(findings, fmt.Sprintf(
				"stage %d (%s) is bound %d times in ResourceClasses",
				stage.Number, stage.Name, bound[stage.Number]))
		}
	}

	declared := make(map[Number]struct{}, len(Flow))
	for _, stage := range Flow {
		declared[stage.Number] = struct{}{}
	}
	for _, entry := range classes {
		if _, exists := declared[entry.Stage]; !exists {
			findings = append(findings, fmt.Sprintf(
				"ResourceClasses binds stage %d, which is not in the flow",
				entry.Stage))
			continue
		}
		if !entry.Class.Valid() {
			findings = append(findings, fmt.Sprintf(
				"stage %d declares resource class %q, which is none of the "+
					"four PIPE-059 defines", entry.Stage, entry.Class))
		}
		if entry.Reason == "" {
			findings = append(findings, fmt.Sprintf(
				"stage %d declares a resource class with no reason recorded",
				entry.Stage))
		}
	}
	return findings
}
