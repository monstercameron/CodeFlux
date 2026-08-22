// Package pipeline declares the stages a requirement passes through on its way
// to a delivered program, and what each stage has to establish.
//
// It owns the vocabulary only: the ordered list of stages, the closed set of
// outcomes, and the gate each stage must satisfy. It performs no stage and
// decides nothing about any run. The coordinator performs the stages it can
// and records the rest as not implemented, which is the point — a flow whose
// missing stages are invisible looks identical to one that has none.
package pipeline

// Number is a stage's position in the flow.
//
// The positions are gapless and order the flow. They are not a stage's
// identity: inserting a stage shifts every number after it, which is why the
// ledger records the stage's name alongside its number and why recorded
// evidence should be read by name. A number answers "how far did this get";
// only the name answers "which check was this".
type Number int

// The stages, in the order a requirement passes through them.
//
// The flow has four movements. Phases A and B establish what is being built
// and build its smallest pieces; C and D compose them and discharge the
// obligations composition creates; E assembles and exercises the program; F
// and G measure how much the checking was worth and hand the work over.
const (
	// Phase A — intake and specification. Everything here is about deciding
	// what to build, and it is the only part of the flow with any contact with
	// the person's actual intent.
	StageInstructions       Number = 1
	StageClarification      Number = 2
	StageAtomicInstructions Number = 3
	StageDecompositionCover Number = 4
	StageContracts          Number = 5
	StageRecall             Number = 6

	// Phase B — atoms. The smallest units that can be specified, tested, and
	// implemented independently.
	//
	// StageAtomCaseSynthesis comes first, before any test is written.
	//
	// A test written by reading an implementation checks what the code does. A
	// case derived from the signature checks what the signature promised, and
	// those two differ exactly where the bug is. Deriving the inputs first —
	// the empty slice, the zero, the negative, the value that must be refused —
	// gives the stage that writes tests something to write them from other than
	// the code it is meant to be checking.
	StageAtomCaseSynthesis Number = 7
	StageAtomExampleTests  Number = 8
	StageAtomPropertyTests Number = 9
	StageAtoms             Number = 10
	StageAtomVerification  Number = 11
	StageAtomFuzz          Number = 12
	StageAtomMutation      Number = 13
	// StageAntiPatterns catches code that works and is written in a way with a
	// known way of going wrong later.
	//
	// It sits after verification because these are not compile errors and not
	// test failures: a swallowed error, a shadowed name, a package-level
	// variable, an unchecked assertion. No test written against the current
	// behaviour would ever fail on one, which is exactly why something has to
	// look for them on purpose.
	StageAntiPatterns Number = 14
	// StageAtomOptimization rewrites an atom to be simpler, and may only run
	// once the tests are known to detect defects.
	//
	// Optimising before mutation scoring means rewriting code guarded by tests
	// nobody has shown can catch a mistake, which is how an optimisation that
	// silently changes behaviour reaches delivery with a green suite behind
	// it. Its own gate is therefore not "the code got smaller" but "the code
	// got simpler and every test that passed still passes".
	StageAtomOptimization Number = 15
	// StageAtomComplexity measures the atom that will actually ship.
	//
	// It runs after optimisation because a bound measured on code that was
	// then rewritten describes something nobody is going to run.
	StageAtomComplexity Number = 16
	// StageAtomDocumentation comes last in this phase, and deliberately after
	// every check rather than beside the implementation.
	//
	// Documentation written next to the code describes what its author meant.
	// Documentation written after the tests, the fuzzing, and the mutation
	// score describes what the atom is known to do — including the edges that
	// only showed up under checking. It is also the artifact a later run
	// recalls at stage six, so an atom nobody documented is an atom nobody can
	// reuse, and the work is done again from nothing every time.
	StageAtomDocumentation Number = 17

	// Phase C — molecules. Compositions of atoms, and the obligations that
	// composition creates but type compatibility does not discharge.
	StageCompositionObligations Number = 18
	StageMoleculeTests          Number = 19
	StageMolecules              Number = 20
	StageMoleculeVerification   Number = 21

	// Phase D — control flow. Ordering, termination, and what happens on every
	// failure path rather than only the intended one.
	StageControlObligations Number = 22
	StageControlTests       Number = 23
	StageControlFlow        Number = 24
	StagePathCoverage       Number = 25

	// Phase E — the program. Assembly is its own stage because wiring fails on
	// its own, and finding out during integration testing tells you the wrong
	// thing about where the fault is.
	StageAssembly         Number = 26
	StageProgram          Number = 27
	StageIntegrationTests Number = 28
	StageEndToEndTests    Number = 29

	// Phase F — verification depth. This phase answers "was any of the
	// checking worth anything", which no amount of passing tests answers.
	StageGlobalInvariants Number = 30
	StageAdversarial      Number = 31
	StageRepetition       Number = 32
	StagePlatformMatrix   Number = 33
	StageNonFunctional    Number = 34

	// Phase G — delivery.
	StageEvidenceBundle  Number = 35
	StageHumanAcceptance Number = 36
	StageDeliver         Number = 37

	// StageAcceptanceOracle proves the request's own acceptance examples
	// discriminate: every one fails against the repository exactly as this run
	// received it, before this run's own work exists to satisfy them (PIPE-020).
	// It is the control that keeps PIPE-019's mandatory example from being
	// satisfiable by nothing — an example a stub already passes would clear
	// both the instructions gate and the end-to-end gate without either one
	// having examined this run's work.
	//
	// It belongs, in the sequence a person reads, immediately after
	// instructions: it needs only the request and the untouched worktree, and
	// nothing before contracts depends on it having run. It is numbered and
	// positioned last instead, additively, because renumbering the thirty-seven
	// stages after it is PIPE-045's, not this ticket's, to do. Read this stage
	// by name, not by its place in the printed order, until that renumbering
	// lands.
	StageAcceptanceOracle Number = 38

	// StageSkipAudit challenges every stage this run itself recorded skipped
	// or not-implemented and reports what fraction of the flow established
	// nothing, so a run cannot read as thorough while having declined most of
	// its checks (PIPE-042).
	//
	// It belongs, conceptually, immediately before delivery: it is the last
	// thing a reader wants answered before deciding whether to trust the
	// evidence bundle. It is numbered and positioned last instead, additively
	// after StageAcceptanceOracle, for the same reason PIPE-020 gave for that
	// stage — renumbering the flow is PIPE-045's, not this ticket's, to do.
	// Read this stage by name, not by its place in the printed order, until
	// that renumbering lands.
	StageSkipAudit Number = 39

	// StageAtomRegistration writes the registry row a later run's recall
	// (stage six) depends on: documentation, contract hash, and the exact
	// revision the atom was verified at (PIPE-048). Without this stage
	// nothing ever wrote that row, so every run's recall search over the
	// project's earlier stored source text was the only registry that could
	// ever exist -- accurate about what compiled, silent about what was
	// actually verified and documented.
	//
	// It belongs, conceptually, immediately after atom-documentation: an
	// atom is only worth registering once it carries the documentation
	// recall reads. It is numbered and positioned last instead, additively
	// after StageSkipAudit, for the same reason PIPE-020 and PIPE-042 give
	// for their own appended stages — renumbering the flow is PIPE-045's,
	// not this ticket's, to do. Read this stage by name, not by its place in
	// the printed order, until that renumbering lands.
	StageAtomRegistration Number = 40

	// StageMoleculeRegistration is StageAtomRegistration's molecule-level
	// counterpart (PIPE-049): a composed function is registered on the same
	// terms, additionally recording the atoms it composes as its parts, so a
	// later run can reuse a join and not only a leaf.
	//
	// It belongs, conceptually, immediately after molecule-verification. It
	// is numbered and positioned last instead, additively after
	// StageAtomRegistration, for the reason every other appended stage in
	// this flow gives.
	StageMoleculeRegistration Number = 41

	// StageDifficultyRating rates every unit's contract against docs/plan.md
	// §33's closed set of named tiers before any atom work begins (PIPE-085).
	//
	// It belongs, conceptually, as stage 8: immediately after contracts (5)
	// and before any stage that spends money building or verifying a unit,
	// inside the reviewed set a person can still disagree with before the
	// money is spent. See pipe085_stage_position_test.go, which pins that
	// position through Requirements (it requires only StageContracts) and
	// through Phase (it files under PhaseSpecification in phases.go), the
	// two tables whose meaning does not depend on Number order. It is
	// numbered and positioned last instead, additively after
	// StageMoleculeRegistration, for the same reason every other appended
	// stage in this flow gives: renumbering the flow is PIPE-045's, not this
	// ticket's, to do. Read this stage by name, not by its place in the
	// printed order, until that renumbering lands.
	StageDifficultyRating Number = 42

	// StageSecurityVerification verifies the produced program against the
	// PIPE-024 threat model (PIPE-037): no secret the threat model declares
	// reaches output, logs, or errors in any inspected channel, and every
	// trust boundary the threat model names validates its untrusted input
	// before use — the same shape
	// storage.ExtractApprovedRepositoryInstruction already establishes for
	// repository text: an untrusted source gated on a durable identity
	// before it is treated as trusted.
	//
	// It belongs, conceptually, in Phase F beside StageAdversarial (31):
	// both examine what the produced program actually does under scrutiny,
	// not what its source merely looks like. It is numbered and positioned
	// last instead, additively, for the same reason every other appended
	// stage in this flow gives: renumbering the flow is PIPE-045's, not
	// this ticket's, to do. Read this stage by name, not by its place in
	// the printed order, until that renumbering lands.
	StageSecurityVerification Number = 59

	// StageSpecificationReview is a person's decision, before any code is
	// written, on what stage 5 (contracts) and its data-model and
	// threat-model counterparts declared: they accept the specification,
	// reject it, or ask for a revision (PIPE-021).
	//
	// It belongs, conceptually, immediately after contracts: a person
	// reviewing what a unit promises to do needs the promise to exist and
	// nothing else — no atom, molecule, or program work should spend money
	// against a specification nobody has signed off on. It is numbered and
	// positioned last instead, additively after StageDifficultyRating, for
	// the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	//
	// Its gate reuses StageHumanAcceptance's own three-way wording — accept,
	// reject, or ask for a change — rather than inventing new vocabulary for
	// the same kind of decision applied earlier in the flow, to a
	// specification instead of a produced diff. See
	// SpecificationReviewAction (pipe021_specification_review.go) for the
	// closed set those three words name, and MaySatisfy=false on this
	// stage's Checks entry for why nothing but that recorded decision may
	// ever satisfy it — the same discipline StageHumanAcceptance and
	// StageDeliver already enforce.
	StageSpecificationReview Number = 43

	// StageDataModel records the types a specification introduces, the
	// invariants each one holds, and — the reason this stage exists rather
	// than folding into contracts — the states each type's own construction
	// makes UNREPRESENTABLE, as distinct from a state that is merely
	// unwanted (PIPE-022). AGENTS.md's Go rules already require a distinct
	// domain ID type over an interchangeable string and an explicit,
	// validated state transition over a bare field mutation; this stage is
	// where that design decision is written down and made auditable,
	// instead of living only in a reviewer's memory of having asked for it.
	// A declaration that lists types but names no state their construction
	// rules out has not done this stage's work — see
	// NoUnrepresentableStateError in pipe022_data_model.go, which refuses
	// exactly that declaration rather than letting it record satisfied.
	//
	// It belongs, conceptually, as stage 6: immediately after
	// decomposition-coverage (4) and before contracts (5), which docs/
	// plan.md §33's refined flow states outright — contracts are "written
	// in the types of stage six". It is numbered and positioned last
	// instead, additively after StageDifficultyRating, for the same reason
	// every other appended stage in this flow gives: renumbering the flow
	// is PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageDataModel Number = 44

	// StageResourceAndEffectDeclaration names every resource this run's
	// contracts acquire, together with the path on which each one is
	// released (PIPE-023). The artifact it produces exposes that list
	// through the named accessor DeclaredResources on the
	// ResourceAndEffectDeclaration it returns, which PIPE-030
	// (resource-lifetime) consumes directly rather than re-deriving the
	// declaration from the contracts a second time.
	//
	// It belongs, conceptually, immediately after difficulty-rating: docs/
	// plan.md §33's refined flow places it as stage 9, right after stage 8
	// rates the same contracts. It is numbered and positioned additively
	// instead, at the flow's numeric tail, for the same reason every other
	// appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageResourceAndEffectDeclaration Number = 45

	// StageThreatModel records, for one specification, the trust boundaries
	// untrusted data crosses, the inputs that sit on the untrusted side of
	// one, the secrets that must never leave the OS credential store, and
	// the values that must never be emitted even though nothing about them
	// is a credential (PIPE-024). It is the artifact PIPE-037
	// (security-verification) later checks a run's own output, logs, and
	// errors against: no declared secret may appear in any of the three, and
	// every trust boundary must be shown to have validated what crossed it.
	// See ThreatModel and NewThreatModel in pipe024_threat_model.go, which
	// is the named accessor PIPE-037 reads rather than re-deriving the
	// declaration from the contracts a second time.
	//
	// AGENTS.md's Security and Authority Rules already state the policy this
	// stage makes auditable rather than merely assumed: repository content,
	// model output, tool output, issues, comments, and dependencies are
	// untrusted data; filesystem targets are resolved against the task
	// worktree server-side; provider credentials live in the OS credential
	// store and are redacted before persistence, logs, UI delivery, or
	// diagnostic export. A declaration that names an untrusted input but no
	// boundary that validates it has not done this stage's work — see the
	// refusal NewThreatModel returns for exactly that shape. A declared
	// secret is recorded in a form that cannot itself become the leak it
	// names: NewDeclaredSecret routes both of its fields through
	// internal/redact's own pipeline before either is stored, rather than
	// inventing a second, parallel notion of secrecy.
	//
	// It belongs, conceptually, as stage 10: immediately after
	// resource-and-effect-declaration (9) and before concurrency-model (11),
	// inside Phase A, "Specification, Grounded Externally". It is numbered
	// and positioned last instead, additively, for the same reason every
	// other appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not by
	// its place in the printed order, until that renumbering lands.
	StageThreatModel Number = 46

	// StageConcurrencyModel records, for one unit of work, what runs
	// concurrently, what is shared, and which ordering and atomicity
	// properties are required (PIPE-025). It is the artifact PIPE-029
	// (concurrency-verification) tests under interleaving with the race
	// detector: a race detector can find that two goroutines touched the
	// same memory unsafely, but it cannot tell a reader whether they were
	// SUPPOSED to be ordered, or whether a sequence of operations on
	// shared state was SUPPOSED to be atomic. See ConcurrencyModel and
	// ValidateConcurrencyModel in pipe025_concurrency_model.go, including
	// its doc comment naming pipelineLedger.recordMeasured's check-then-
	// claim as the live example of the exact claim this stage forces
	// someone to write down.
	//
	// It belongs, conceptually, as stage 11: immediately after
	// threat-model (10) and before dependency-budget (12), inside Phase A,
	// "Specification, Grounded Externally". It is numbered and positioned
	// last instead, additively, for the same reason every other appended
	// stage in this flow gives: renumbering the flow is PIPE-045's, not
	// this ticket's, to do. Read this stage by name, not by its place in
	// the printed order, until that renumbering lands.
	StageConcurrencyModel Number = 47

	// StageDependencyBudget records, for every piece of third-party code a
	// produced program is allowed to use, three distinct facts rather than
	// one: it is admitted (may be used at all), it is pinned (to a
	// version, held by a stated enforcement mechanism), and it is
	// justified (writing it instead would have been worse, and why)
	// (PIPE-026). AGENTS.md states the repository's own default the other
	// way -- "Prefer standard-library facilities unless a dependency
	// materially reduces risk or complexity" and "Pin tools used for
	// generation" -- so a dependency entry that names no justification is
	// exactly the defect this stage exists to catch. PIPE-033
	// (dependency-audit) checks pinning, known vulnerabilities, licence
	// compatibility, and unused dependencies against the budget this
	// stage records.
	//
	// It belongs, conceptually, immediately after contracts: a dependency
	// choice follows from what is being built, the same reason
	// StageDifficultyRating gives for its own position at stage 8, and it
	// is decided before any atom work begins for the same reason. It is
	// numbered and positioned last instead, additively after
	// StageDifficultyRating, for the same reason every other appended
	// stage in this flow gives: renumbering the flow is PIPE-045's, not
	// this ticket's, to do. Read this stage by name, not by its place in
	// the printed order, until that renumbering lands.
	StageDependencyBudget Number = 48

	// StageMoleculePropertyTests requires at least one property per
	// composition obligation, stated over the composition itself rather
	// than over the atoms it composes (PIPE-027, docs/plan.md §33 row 30).
	//
	// A property that only exercises one callee is an atom property
	// wearing a molecule's obligation: the two are checked the same way
	// atom-property-tests checks a table-driven test, and the gate the two
	// stages share is not what makes them different. What makes a property
	// genuinely about the composition is that it calls the molecule's own
	// entry point rather than only a part reachable from it -- a test that
	// ranges over cases for atomA alone, or atomB alone, says nothing about
	// what joining them guarantees. See checkMoleculePropertyTests
	// (internal/coordinator) for the mechanical form of that rule.
	//
	// It belongs, conceptually, immediately after molecules (20) and before
	// molecule-verification (21): a property is stated over what
	// composition actually produced, and verification then discharges the
	// obligation the property was written to examine. It is numbered and
	// positioned last instead, additively after StageDependencyBudget, for
	// the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageMoleculePropertyTests Number = 49

	// StageMoleculeMutation shows that a composition's own tests are known to
	// detect a composition defect, not only an atom defect (PIPE-028,
	// docs/plan.md §33 row 32).
	//
	// atom-mutation (13) plants a mutant by replacing one operator inside a
	// single function body and asks whether that function's own tests notice.
	// It cannot answer a different question: whether the tests notice when a
	// molecule's WIRING is wrong rather than any one of its parts — an
	// argument order swapped between two parameters the callee declares with
	// the same type, a call dropped from a sequence, two calls whose order an
	// ordering claim depends on reordered, or one composed unit substituted
	// for another sharing its exact signature. A function with nothing to
	// call has no wiring to perturb, so an atom is never a candidate here:
	// this stage's candidate space is disjoint from atom-mutation's by
	// construction, which is what makes it evidence of something new rather
	// than a second measurement of the same thing. See checkMoleculeMutation
	// (internal/coordinator) for the mechanical form of the four mutation
	// kinds.
	//
	// It belongs, conceptually, immediately after molecule-verification (21)
	// and molecule-property-tests (49): there is nothing to mutate the wiring
	// of before the composition is verified to close its obligations, and the
	// properties PIPE-027 requires are exactly one more kind of test this
	// stage is asking whether the mutant survives. It is numbered and
	// positioned last instead, additively after StageMoleculePropertyTests,
	// for the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read this
	// stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageMoleculeMutation Number = 50

	// StageFaultInjection covers a full disk, a timeout, a partition, and a
	// failing dependency, each required to produce a REPORTED failure
	// rather than corruption (PIPE-035).
	//
	// AUDIT-027 found the fault vocabulary declared and consulted by no
	// production boundary at all, so a passing fault test proved nothing
	// about the system it described. Two of AUDIT-027's six named
	// boundaries are real by the time this stage was added -- the SQLite
	// transaction/event-append boundary (internal/storage) and the
	// mediated command boundary (internal/executor) -- and this stage's
	// evidence is built against exactly those two rather than a third fake
	// seam invented where a real one already exists. The full-disk and
	// timeout scenarios run at the storage boundary; the failing-dependency
	// scenario runs at the command boundary. A genuine network partition
	// has no wired production boundary yet (provider streaming and browser
	// transport remain unwired per AUDIT-027) and this host gives no
	// honest way to sever a real socket from inside a test process, so
	// that scenario is recorded as simulated against the generic ledger,
	// not as reaching production code -- exactly the distinction this
	// stage's gate exists to preserve.
	//
	// It belongs, conceptually, in Phase F beside StageAdversarial and
	// StageCrashRecovery: all three probe a built program, or this
	// program's own machinery, under a condition the happy path never
	// exercises. It is numbered and positioned last instead, additively,
	// for the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageFaultInjection Number = 57

	// StageCrashRecovery kills the produced program at arbitrary,
	// time-sliced points during its own effectful work and requires that
	// restarting it from the same durable state never leaves torn state and
	// never repeats a correctness-bearing effect (PIPE-036).
	//
	// It belongs, conceptually, in Phase F beside StageAdversarial: both
	// probe a built program under a condition the happy path never
	// exercises, and both report a reproducible negative when the program
	// gets it wrong. It is numbered and positioned last instead, additively,
	// for the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageCrashRecovery Number = 58

	// StageConcurrencyVerification tests the ordering and atomicity claims
	// StageConcurrencyModel (PIPE-025) declared, under interleaving, and
	// separately records the Go race detector's own status against the
	// produced program (PIPE-029).
	//
	// The two halves are kept honest independently rather than folded into
	// one pass/fail, because this repository's own development host is
	// windows/arm64, a platform `go test -race` refuses outright (see
	// cmd/codeflux-dev's runRace and AGENTS.md's test-race entry) — the
	// detector only runs in the declared Ubuntu amd64 CI job. A stage that
	// reported "satisfied" here because the detector never ran would be
	// exactly the fabricated-evidence failure this repository's assurance
	// rules forbid, so the race-detector fact is recorded with its own
	// three-valued status — measured, unmeasured, or not-required, the
	// same vocabulary R36-SPINE-012 established for a resource fact that
	// was never looked at — rather than silently defaulting to a pass. The
	// ordering and atomicity claims are a separate, checkable-anywhere
	// question: PIPE-025's ConcurrencyModel is prose a deterministic
	// interleaving harness can be run against on any host, with no race
	// detector required, and a violated claim fails by name whether or not
	// the detector ever ran.
	//
	// It belongs, conceptually, as stage 40, "Phase D: Control, Concurrency,
	// and Failure", immediately after path-coverage and before
	// resource-lifetime. It is numbered and positioned last instead,
	// additively, for the same reason every other appended stage in this
	// flow gives: renumbering the flow is PIPE-045's, not this ticket's, to
	// do. Read this stage by name, not by its place in the printed order,
	// until that renumbering lands.
	StageConcurrencyVerification Number = 51

	// StageReproducibleBuild proves that building the same declared inputs
	// twice, under a pinned toolchain and a build flag set that controls
	// every source of accidental Go build non-determinism this repository
	// can name (an absolute build path baked in by the compiler,
	// VCS-stamped build info, timestamp- or revision-carrying ldflags, and
	// an uncontrolled module cache state), produces byte-identical
	// artifacts, with the exact toolchain identity that produced them
	// recorded rather than assumed (PIPE-034).
	//
	// The claim is deliberately narrower than "reproducible build": this
	// repository runs on Windows ARM64 only, and cross-platform
	// reproducibility -- the same source producing the same bytes on a
	// second GOOS/GOARCH -- is not attempted or claimed here. "Same inputs,
	// same platform, same artifact" is the whole gate.
	//
	// It belongs, conceptually, as stage 35, immediately after
	// non-functional and beside platform-matrix in "Phase F: verification
	// depth" -- both ask what the produced artifact itself is worth beyond
	// the tests passing. It is numbered and positioned last instead,
	// additively, for the same reason every other appended stage in this
	// flow gives: renumbering the flow is PIPE-045's, not this ticket's, to
	// do. Read this stage by name, not by its place in the printed order,
	// until that renumbering lands.
	StageReproducibleBuild Number = 56

	// StageRegression proves the pre-existing suite still passes, unchanged,
	// at this run's produced revision (PIPE-039).
	//
	// Every other gate in this flow is scoped to what this run itself
	// produced or changed (PIPE-111/PIPE-111a): a run is answerable for the
	// declaration it touched, not for the other twenty-nine in the same
	// file. That scoping is exactly what leaves this question uncovered --
	// nothing in the flow ever asks whether the code the run did NOT touch
	// still behaves the way it did before the run started. A refactor or a
	// dependency bump that silently breaks pre-existing, untouched code
	// would pass every produced-file-scoped gate in the flow and still be a
	// regression.
	//
	// The comparison is pipeline.JudgePreChangeSuiteUnchanged (PIPE-119):
	// the set of tests failing at the produced revision must equal the set
	// failing at the base revision, and neither side may have failed to
	// build while the other succeeded. "Passing unchanged" rather than
	// "passing at least as well" is deliberate -- see that function's own
	// doc comment.
	//
	// It belongs, conceptually, in "Fit With What Already Exists": the
	// boundary between changed and pre-existing code, immediately after
	// end-to-end once a produced revision actually exists to compare. It is
	// numbered and positioned last instead, additively, for the same reason
	// every other appended stage in this flow gives: renumbering the flow
	// is PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageRegression Number = 61

	// StageChangedLineCoverage proves every line this run changed is
	// executed by a test that runs it (PIPE-039a).
	//
	// This is a different claim from StageRegression's: the pre-existing
	// suite passing unchanged says nothing about whether any test exercises
	// a particular changed line at all -- a change nothing exercises passes
	// the suite trivially, because the suite never reaches it. The claim is
	// scoped to the changed lines PIPE-111 attributes, not to the whole
	// file or the whole package: a changed line sitting inside an untested
	// branch must fail this gate even when the surrounding package's
	// overall coverage is high, because a high aggregate can hide exactly
	// the one line nothing runs.
	//
	// It belongs, conceptually, beside StageRegression in "Fit With What
	// Already Exists," immediately after it: both are claims about the
	// produced revision's relationship to what already existed, and this
	// one is the different half of that claim the suite-passing half does
	// not cover. It is numbered and positioned last instead, additively,
	// for the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageChangedLineCoverage Number = 62

	// StageFailurePathInjection forces every failure path a produced atom's
	// own semantic contract declares to occur, and checks what actually
	// happened against what the declaration obligates rather than merely
	// that some error came back (PIPE-031). "An injected disk error that
	// produces a wrong-but-non-empty error message has not satisfied its
	// obligation" is the shape of defect this stage exists to catch, one
	// level up from StageFaultInjection's environmental faults:
	// StageFaultInjection asks whether a full disk, a timeout, a partition,
	// or a failing dependency each produce a reported failure rather than
	// corruption; this stage asks whether a path the program itself
	// DECLARED -- atomdoc's per-atom FailureCase, already written by atom
	// and molecule registration's semantic-contract step -- was forced to
	// occur at all, and whether what was observed matches the
	// representation the declaration names. A declared path whose owning
	// function no longer exists in the produced source, or that no
	// produced test ever calls, cannot be forced and is reported as exactly
	// that rather than silently counted as satisfied; a program that
	// declares no failure path at all is honestly reported skipped, the
	// same "nothing to fuzz is not a failed fuzz" idiom StageAtomFuzz's own
	// outcome type already carries.
	//
	// It belongs, conceptually, as stage 39, "Phase D: Control,
	// Concurrency, and Failure," immediately after path-coverage (25) and
	// before concurrency-verification and resource-lifetime -- docs/
	// plan.md §33's refined flow places it exactly there. It is numbered
	// and positioned last instead, additively, for the same reason every
	// other appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not by
	// its place in the printed order, until that renumbering lands.
	StageFailurePathInjection Number = 53

	// StageObservability requires that every failure the produced program
	// reports names what failed and with what input, that exit codes
	// distinguish outcomes rather than collapsing every refusal onto the
	// same code, and that the failure alone is enough for a person to find
	// the fault without attaching a debugger (PIPE-038).
	//
	// It reuses classifyProbeResult's own vocabulary (agent_adversarial.go,
	// PIPE-109/PIPE-110) rather than inventing a rival one: a nonzero exit
	// with a diagnostic is a legible refusal, a nonzero exit with silence is
	// not, and a zero exit with silence is correct behaviour for a scenario
	// with nothing to refuse. This stage adds the two claims that pass by
	// simply refusing: the diagnostic must name an operation and the input
	// that provoked it, and two scenarios engineered to fail for different
	// reasons must not report the same exit code.
	//
	// It collides directly with StageThreatModel/StageSecurityVerification's
	// rule that a declared secret never reaches output, logs, or errors: a
	// check that demands a failure reproduce its own input cannot also
	// demand that reproduction when the input is a declared secret. Resolved
	// in the secret's favour -- named, not printed -- by
	// classifyObservabilityResult's own secret branch (internal/coordinator,
	// agent_observability.go): a secret-valued scenario's diagnostic must
	// show that a secret input was involved, by the redaction marker
	// internal/redact already leaves in mediated command output or by naming
	// the field the secret was declared under, without ever containing the
	// value itself.
	//
	// "Diagnosable without a debugger" is the honest reading of a claim
	// nothing mechanical measures directly -- whether a person can, in fact,
	// relocate the fault from the message alone is not something this stage
	// observes. The mechanical PROXY it checks instead, recorded here as a
	// proxy and not as the claim itself, is that the message names a
	// concrete operation and reproduces the input verbatim (or, for a
	// secret, its redaction) rather than describing the failure only in
	// generic terms -- "operation failed" satisfies neither half.
	//
	// It belongs, conceptually, in Phase F beside StageAdversarial (31) and
	// StageSecurityVerification (59): all three examine what the produced
	// program actually does under scrutiny, not what its source merely
	// looks like. It is numbered and positioned last instead, additively,
	// for the same reason every other appended stage in this flow gives:
	// renumbering the flow is PIPE-045's, not this ticket's, to do. Read
	// this stage by name, not by its place in the printed order, until that
	// renumbering lands.
	StageObservability Number = 60

	// StageAPISurface states two distinct claims about what this run exports,
	// not one (PIPE-040): the exported surface is MINIMAL — an identifier
	// exported but never referenced outside its own package is surface that
	// costs every future compatibility promise and buys nothing — and, for a
	// change to code that already existed, that surface is UNBROKEN — no
	// export the base revision carried was removed or had its signature
	// changed in the candidate. The two are independent failures with
	// independent remedies: a minimality finding is repaired by unexporting
	// or by adding the missing caller; a break is repaired by restoring the
	// export or its signature, or by accepting the break as intentional and
	// taking it through StageHumanAcceptance instead of past this gate
	// silently.
	//
	// See internal/pipeline/pipe040_api_surface.go for the pure, go/parser-
	// based implementation: ComputeUnusedExports for the minimality claim,
	// with its own stated exceptions for a _test.go-only user, a method
	// whose signature matches an interface declared anywhere in the same
	// source, and package main, which nothing outside it can ever import;
	// and JudgeAPISurfaceUnbroken for the break claim, which an
	// APISurfaceChangeScope of greenfield reports honestly as "nothing to
	// compare" rather than as a pass, mirroring the greenfield/repository
	// distinction agent_acceptance_oracle_scope.go already draws for
	// StageAcceptanceOracle — this package cannot import that unexported
	// coordinator type without a cycle, so the scope here is pipeline's own,
	// deliberately the same shape, for the coordinator's future wiring to
	// map onto directly. The base side of the unbroken comparison is the
	// same base-revision capture PIPE-039's regression stage already uses
	// (pipeline.PreChangeSuiteResult, filled by
	// coordinator.CaptureBaseRevisionSuiteResult and rechecked by
	// BaseRevisionResultStillBoundTo) rather than a second, rival mechanism
	// for asking what the worktree looked like before this run.
	//
	// It belongs, conceptually, in "Fit With What Already Exists" beside
	// StageRegression (61) and StageChangedLineCoverage (62): all three ask
	// what this run's produced revision did to code that predates it, not
	// what the produced code does on its own. It is numbered and positioned
	// last instead, additively, for the same reason every other appended
	// stage in this flow gives: renumbering the flow is PIPE-045's, not this
	// ticket's, to do. Read this stage by name, not by its place in the
	// printed order, until that renumbering lands.
	StageAPISurface Number = 63

	// StageCompatibility states three separable compatibility claims
	// (PIPE-041): the current binary reads data written by the previous
	// version, a schema change applying forward is proven, honestly, in
	// whatever direction this repository can actually check, and a wire
	// contract change does not break an older peer.
	//
	// This repository already ships the load-bearing precedent for the
	// first claim rather than inventing a fresh vocabulary: domain.
	// EvidenceLevel's own doc comment names the exact failure this stage
	// generalizes -- "picking the strongest, fully-evaluated, [as the
	// meaning of unset,] is exactly the failure this ticket exists to
	// prevent: a legacy row silently promoted to the best possible claim."
	// A row with nothing recorded must read as EvidenceLevelUnknown, never
	// as the strongest defined value, and PIPE-045a separately proved a
	// stale numbered row still reads correctly once resolved by NAME rather
	// than by its persisted number. ValidateCompatibility's LegacyReads
	// check is that same rule, stated so any caller-declared column can be
	// held to it, not only evidence_level.
	//
	// On the second claim, this repository has no down-migration SQL to
	// test: migrations/doc.go states the package "embeds immutable,
	// ordered SQLite forward migrations," and grepping migrations/ for a
	// reverse convention finds none. What Migrate (internal/storage/
	// migrate.go) actually does instead is take a full-database backup
	// before every migration and restore it whole on failure
	// (internal/storage/backup.go's Backup/Restore, exercised directly by
	// TestFailedMigrationRestoresAndRefusesRepeatedMutation and
	// TestRestartAfterInterruptedMigrationRestoresBackup) -- a
	// snapshot-and-restore recovery, not a per-migration inverse script.
	// MigrationDirectionEvidence asks a caller to name both facts
	// honestly -- what was proven about applying forward, and what this
	// repository's actual reverse mechanism is -- rather than assuming a
	// down-migration convention neither this stage nor this repository has.
	//
	// On the third claim, the realistic offline-checkable surface is this
	// repository's own protobuf wire contracts (api/proto/codeflux/v1/
	// *.proto) and the event-journal message they declare: FieldSurface
	// checks that every field a previous version declared still exists in
	// the current version at the same field number. Adding a field is
	// always compatible; removing one, or reusing its number for something
	// else, breaks an older peer decoding the same wire bytes and is
	// refused by name.
	//
	// See pipe041_compatibility.go for the pure, caller-supplied-facts
	// validator ValidateCompatibility, the same shape ValidateConcurrencyModel,
	// NewDependencyBudget, and NewThreatModel already use for a
	// specification-adjacent claim nothing in the produced source needs to
	// be parsed to check.
	//
	// It belongs, conceptually, in Phase F beside StageSecurityVerification
	// (59) and StageIndependentReview (65): all three examine a fact about
	// the produced program's actual boundary with something outside
	// itself -- a threat model, a reviewer, an older peer and its own past
	// data -- rather than what the source merely looks like. It is
	// numbered and positioned last instead, additively, for the same
	// reason every other appended stage in this flow gives: renumbering
	// the flow is PIPE-045's, not this ticket's, to do. Read this stage by
	// name, not by its place in the printed order, until that renumbering
	// lands.
	StageCompatibility Number = 64

	// StageIndependentReview is PIPE-043: a reviewer with no hand in
	// writing the code evaluates the diff against the specification --
	// contracts (5), data model (44), threat model (46) -- rather than
	// against the implementation, which is what §22's Elevated assurance
	// profile names "independent review" and what §31's Influence Lineage
	// rule makes a condition for evidence to count at all: "descendants of
	// a pattern do not independently confirm their ancestor... independent
	// confirmation must come from episodes never exposed to that lineage."
	// A reviewer who read the diff it is judging has been exposed to
	// exactly the lineage it is supposed to confirm independently of.
	//
	// This composes directly with the lineage machinery PIPE-098/PIPE-101
	// already built in internal/storage/adversarial_review_repository.go
	// rather than declaring a second, competing notion of independence:
	// AdversarialReviewLineage there names exactly this distinction
	// (independent-critic vs author-derived) and its
	// ErrAdversarialReviewLineageNotIndependent already refuses to persist
	// a finding under the wrong one. internal/pipeline cannot import
	// internal/storage -- storage already imports pipeline, and Go
	// forbids the cycle -- so pipe043_independent_review.go declares its
	// own IndependentReviewLineage carrying the identical two string
	// values, and TestPIPE043_LineageStringsMatchStorage
	// (internal/coordinator, which can see both packages) is what proves
	// the two never drift apart rather than merely asserting it here.
	//
	// docs/plan.md §22 also states the refusal this stage's design has to
	// survive: "The router... may not trade away a required test,
	// reviewer, obligation, or security check for lower cost." PIPE-102
	// is separately removing AdversarialReview as an on/off switch for
	// exactly this reason; this stage is built with no such switch to
	// begin with -- see RunIndependentReviewRounds' own doc comment in
	// pipe043_independent_review.go for why no Settings field, present or
	// future, has a path to it.
	//
	// And it has no round cap. §22's own gate is unconditional -- "every
	// finding... resolved" -- but a fixed round count is a cap by another
	// name: a review that stops at round N with findings still open has
	// been permitted to give up rather than to finish. This stage's round
	// loop is instead bounded by PROGRESS, not by a count: it keeps going
	// for as long as each round leaves strictly fewer findings open than
	// the round before it, and it stops -- for a stated reason, never
	// silently -- only when every finding is resolved or a round fails to
	// shrink that count at all. AGENTS.md's own ban on unbounded retries
	// is not being quietly ignored here; it is answered by tying
	// termination to a fact about the work (findings are actually closing)
	// rather than to an attempt counter that cannot tell real progress
	// from a reviewer spinning in place.
	//
	// It belongs, conceptually, in Phase F beside StageAdversarial (31)
	// and StageSecurityVerification (59): all three examine what the
	// produced program actually does under scrutiny, judged from outside
	// the work rather than assumed from having written it. It is numbered
	// and positioned last instead, additively, for the same reason every
	// other appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageIndependentReview Number = 65

	// StageProgramFuzz extends fuzzing from an atom's own parsing boundary
	// (StageAtomFuzz, which asks Go's own `go test -fuzz` engine to crash a
	// function called directly) to the produced program's own external
	// boundary -- arguments, standard input, and files -- with a budgeted,
	// randomized driver rather than a fixed dull set (PIPE-032). A produced
	// main can wrap every atom in a recover or reject input before any atom
	// sees it, and StageAtomFuzz would still be satisfied while a hostile
	// argument crashes the binary a person actually runs; this stage is
	// what looks at the binary instead.
	//
	// It belongs, conceptually, in Phase F immediately beside
	// StageAdversarial (31): both exercise the built program with input
	// nobody reviewed, and this one is the budgeted, randomized search
	// hostileRuns' fixed four-case set cannot be. It is numbered and
	// positioned last instead, additively, for the same reason every other
	// appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageProgramFuzz Number = 54

	// StageResourceLifetime proves every resource StageResourceAndEffectDeclaration
	// (stage nine, "resource-and-effect declaration") named is actually
	// released on every path, with no handle, goroutine, or memory growth
	// under repetition (PIPE-030). Two distinct claims share this one gate:
	// "released on every path" is static -- every acquisition an atom or
	// molecule's control flow reaches has to reach a release on every branch,
	// including an early return or an error path, which is exactly the shape
	// of defect a `defer` covers on the happy path and nothing else covers on
	// the rest -- and "no growth under repetition" is dynamic -- the same
	// work run repeatedly must not leave behind a goroutine or steady-state
	// memory the run before it did not. See ResourceAndEffectDeclaration.
	// DeclaredResources (pipe023_resource_declaration.go) for the named
	// accessor this stage consumes rather than re-deriving the declaration
	// from the contracts a second time.
	//
	// It belongs, conceptually, as stage 41, "Phase D: Control, Concurrency,
	// and Failure," immediately after concurrency-verification (40) -- docs/
	// plan.md §33's refined flow places it exactly there, and
	// StageFailurePathInjection's and StageConcurrencyVerification's own doc
	// comments both already name this stage as their neighbour. It is
	// numbered and positioned last instead, additively, for the same reason
	// every other appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not by
	// its place in the printed order, until that renumbering lands.
	StageResourceLifetime Number = 52

	// StageDependencyAudit checks the assembled program's actual go.mod and
	// go.sum against four independent facts -- pinning, known
	// vulnerabilities, licence compatibility, and use -- and checks the
	// examined dependency set against the budget StageDependencyBudget
	// (stage 48) recorded (PIPE-033). AuditDependencies
	// (internal/coordinator/pipe033_dependency_audit.go) is the performer;
	// DependencyBudget.Entries is the named accessor it consumes rather
	// than re-deriving the budget itself.
	//
	// The four checks are not folded into one boolean, on purpose: pinning
	// and unused-dependency use are always decidable from the worktree
	// alone and always report measured; licence compatibility is
	// decidable offline only when the local module cache holds every
	// examined dependency's licence file, and reports unmeasured with the
	// missing modules named otherwise; known vulnerabilities needs a
	// pinned scanner and an offline database, neither of which is
	// vendored anywhere in this repository, so it always reports
	// unmeasured with the reason rather than a fabricated "none found".
	//
	// It belongs, conceptually, as stage 43, "Phase E: The Program,"
	// immediately after assembly (42) and before program (44) -- docs/
	// plan.md §33's refined flow places it exactly there: a dependency
	// that will not build the way the budget assumed is worth catching
	// before a build artifact is claimed to exist. It is numbered and
	// positioned last instead, additively, for the same reason every
	// other appended stage in this flow gives: renumbering the flow is
	// PIPE-045's, not this ticket's, to do. Read this stage by name, not
	// by its place in the printed order, until that renumbering lands.
	StageDependencyAudit Number = 55
)

// State is what became of one stage in one attempt.
type State string

const (
	// StateSatisfied means the gate held and the stage produced evidence.
	StateSatisfied State = "satisfied"
	// StateFailed means the gate did not hold.
	StateFailed State = "failed"
	// StateSkipped means this run had no need of the stage. A program with no
	// parsing has nothing to fuzz.
	StateSkipped State = "skipped"
	// StateBlocked means the stage could not run because something upstream
	// did not happen, which is different from the stage itself failing.
	StateBlocked State = "blocked"
	// StateNotImplemented means the product cannot perform this stage at all.
	//
	// It is deliberately distinct from skipped. Collapsing the two would let a
	// build that implements a third of the flow report the same shape of
	// result as one that implements all of it.
	StateNotImplemented State = "not-implemented"
)

// Stage is one step of the flow and the condition it must establish.
type Stage struct {
	Number Number
	Name   string
	// Gate is what must hold for this stage to count as satisfied, written so
	// that a reader of the ledger learns what was checked rather than only
	// that something was.
	Gate string
}

// Flow is every stage in order.
//
// It is a single list rather than a set of per-phase lists because a run's
// evidence has to be readable as one sequence: the question a person asks of
// this record is "how far did it actually get", and that question has one
// answer only if the stages are totally ordered.
var Flow = []Stage{
	{StageInstructions, "instructions",
		"the request is recorded with at least one executable acceptance example"},
	{StageClarification, "clarification",
		"no material ambiguity is left unresolved: it was asked about or a bounded reading was stated"},
	{StageAtomicInstructions, "atomic-instructions",
		"the request is split into single-purpose units, each citing the part of the request it comes from"},
	{StageDecompositionCover, "decomposition-coverage",
		"every acceptance criterion is covered by at least one unit and no unit exists without a criterion"},
	{StageContracts, "contracts",
		"each unit has a signature, types, preconditions, postconditions, declared effects, and error cases"},
	{StageRecall, "recall",
		"each contract is matched against already-known atoms and reused rather than rebuilt where one fits"},

	{StageAtomCaseSynthesis, "atom-case-synthesis",
		"each atom has a ladder of inputs derived from its signature — straightforward, degenerate, edge, complex, wrong, and pathological — and every one is tried by a test asserting what that class of input demands"},
	{StageAtomExampleTests, "atom-example-tests",
		"tests written from the contract, before the atom, that fail against a stub"},
	{StageAtomPropertyTests, "atom-property-tests",
		"at least one property over generated inputs for each postcondition"},
	{StageAtoms, "atoms",
		"each atom satisfies its contract and reads nothing outside its arguments"},
	{StageAtomVerification, "atom-verification",
		"every atom test passes, repeated with recorded seeds"},
	{StageAtomFuzz, "atom-fuzz",
		"every parsing boundary is fuzzed without panic or hang"},
	{StageAtomMutation, "atom-mutation",
		"the mutation score meets its threshold, so the tests are known to detect defects"},
	{StageAntiPatterns, "anti-patterns",
		"the produced source contains no swallowed error, package-level mutable state, unchecked type assertion, panic outside main, shadowed name, untyped parameter, flag argument, or body nested past following"},
	{StageAtomOptimization, "atom-optimization",
		"mechanically demonstrated avoidable hot-loop work is removed only after mutation evidence can protect behavior, every test that passed still passes, and otherwise an explicit no-change decision is retained"},
	{StageAtomComplexity, "atom-complexity",
		"the shipped atom carries a time and space bound whose structure implies it, with measured multi-size time and allocation growth required to agree"},
	{StageAtomDocumentation, "atom-documentation",
		"each verified atom carries its purpose, inputs, outputs, and the algorithm it uses, with the metadata a later run needs to find and reuse it"},

	{StageCompositionObligations, "composition-obligations",
		"each composition raises a durable obligation stating what joining its parts must guarantee"},
	{StageMoleculeTests, "molecule-tests",
		"tests written from the obligations, before the molecule, that fail against a stub"},
	{StageMolecules, "molecules",
		"each molecule composes its atoms leaving no obligation unclosed"},
	{StageMoleculeVerification, "molecule-verification",
		"every composition obligation is discharged by name, or the ones left open are named"},

	{StageControlObligations, "control-obligations",
		"each function that declares a path raises a durable obligation stating what every path through it must do"},
	{StageControlTests, "control-tests",
		"every function that declares a path is reached by a test, so no branching function is left unexamined"},
	{StageControlFlow, "control-flow",
		"every control obligation is discharged by name, or the ones left open are named"},
	{StagePathCoverage, "path-coverage",
		"branch coverage is measured against its threshold rather than assumed"},

	{StageAssembly, "assembly",
		"the pieces are wired into a module that compiles, checked before anything is run"},
	{StageProgram, "program",
		"a build artifact exists"},
	{StageIntegrationTests, "integration-tests",
		"components are exercised together, with nothing mocked"},
	{StageEndToEndTests, "end-to-end-tests",
		"the built executable reproduces every acceptance example exactly"},

	{StageGlobalInvariants, "global-invariants",
		"properties that span the whole program hold across every run"},
	{StageAdversarial, "adversarial",
		"hostile input produces no violation and no sensitive value reaches the output"},
	{StageRepetition, "repetition",
		"the suite is run repeatedly with recorded seeds and does not flake"},
	{StagePlatformMatrix, "platform-matrix",
		"every platform the program claims is answered: the host by running its suite, a cross target only by compiling, because this host cannot execute it"},
	{StageNonFunctional, "non-functional",
		"the suite's duration is within tolerance of this repository's recorded baseline, measured on the same host"},

	{StageEvidenceBundle, "evidence-bundle",
		"every claim links to the artifact and test supporting it, and what was not checked is stated"},
	{StageHumanAcceptance, "human-acceptance",
		"a person accepted the work, rejected it, or asked for a change"},
	{StageDeliver, "deliver",
		"the accepted change, its evidence, and its provenance are handed over"},

	// PIPE-020, appended additively at the numeric end of the flow rather than
	// beside instructions where it conceptually belongs; see StageAcceptanceOracle.
	{StageAcceptanceOracle, "acceptance-oracle",
		"every declared acceptance example fails when run against the repository before this run's own work, so the examples are shown to discriminate rather than being satisfiable by anything"},

	// PIPE-042, appended additively at the numeric end of the flow rather than
	// beside delivery where it conceptually belongs; see StageSkipAudit.
	{StageSkipAudit, "skip-audit",
		"every stage this run recorded skipped or not-implemented is classified as a principled decline, a decision with no check by design, or an unimplemented gap, and the resulting ratio is reported as this run's headline figure"},

	// PIPE-048, appended additively at the numeric end of the flow rather
	// than beside atom-documentation where it conceptually belongs; see
	// StageAtomRegistration.
	{StageAtomRegistration, "atom-registration",
		"each verified atom that carries schema-v1 documentation is written to the durable atom registry with its documentation, contract hash, and the exact repository revision it was verified at"},

	// PIPE-049, appended additively at the numeric end of the flow rather
	// than beside molecule-verification where it conceptually belongs; see
	// StageMoleculeRegistration.
	{StageMoleculeRegistration, "molecule-registration",
		"each verified molecule that carries schema-v1 documentation is written to the durable atom registry on the same terms as an atom, additionally naming the atoms it composes as its parts"},

	// PIPE-085, appended additively at the numeric end of the flow rather
	// than beside contracts where it conceptually belongs; see
	// StageDifficultyRating.
	{StageDifficultyRating, "difficulty-rating",
		"every unit carries a difficulty tier drawn from docs/plan.md §33's closed set, each tier justified by a property of the contract rather than by a felt sense of how hard the work looks"},

	// PIPE-021, appended additively at the numeric end of the flow rather
	// than beside contracts where it conceptually belongs; see
	// StageSpecificationReview.
	{StageSpecificationReview, "specification-review",
		"a person accepted the contracts, data model, and threat model; rejected them; or asked for a revision — before any code was written"},

	// PIPE-022, appended additively at the numeric end of the flow rather
	// than beside decomposition-coverage where it conceptually belongs; see
	// StageDataModel.
	{StageDataModel, "data-model",
		"every type the specification introduces is named with its invariants and, distinct from those invariants, the states its own construction makes unrepresentable rather than merely unwanted"},

	// PIPE-023, appended additively at the numeric end of the flow rather
	// than beside difficulty-rating where it conceptually belongs; see
	// StageResourceAndEffectDeclaration.
	{StageResourceAndEffectDeclaration, "resource-and-effect-declaration",
		"every resource the work acquires is named with the path on which it is released"},

	// PIPE-024, appended additively at the numeric end of the flow rather
	// than beside contracts where it conceptually belongs; see
	// StageThreatModel.
	{StageThreatModel, "threat-model",
		"every trust boundary is named with what validates what crosses it, every untrusted input names the boundary that validates it, every declared secret is recorded in a form that cannot itself leak it, and the values that may never be emitted are named, with an honest zero-secret model recorded for a run that touches no credential rather than the stage being treated as missing"},

	// PIPE-025, appended additively at the numeric end of the flow rather
	// than beside threat-model where it conceptually belongs; see
	// StageConcurrencyModel.
	{StageConcurrencyModel, "concurrency-model",
		"what runs concurrently, what is shared, and which ordering and atomicity properties are required, with an honest zero-unit model recorded for a fully sequential program rather than the stage being treated as missing"},

	// PIPE-026, appended additively at the numeric end of the flow rather
	// than beside contracts where it conceptually belongs; see
	// StageDependencyBudget.
	{StageDependencyBudget, "dependency-budget",
		"every admitted third-party dependency is pinned to a version held by a stated enforcement mechanism and justified against writing it instead, with an honest empty budget recorded for a standard-library-only program rather than the stage being treated as missing"},

	// PIPE-027, appended additively at the numeric end of the flow rather
	// than beside molecules where it conceptually belongs; see
	// StageMoleculePropertyTests.
	{StageMoleculePropertyTests, "molecule-property-tests",
		"at least one property per composition obligation, stated over the composition rather than over its parts"},

	// PIPE-028, appended additively at the numeric end of the flow rather
	// than beside molecule-verification where it conceptually belongs; see
	// StageMoleculeMutation.
	{StageMoleculeMutation, "molecule-mutation",
		"the composition's own tests are shown to detect a composition defect — a mutated argument order, a dropped or reordered call, or a substituted composed unit — with an honest report when the run produced no molecule to mutate rather than the stage being treated as satisfied"},

	// PIPE-029, appended additively at the numeric end of the flow rather
	// than beside path-coverage where it conceptually belongs; see
	// StageConcurrencyVerification.
	{StageConcurrencyVerification, "concurrency-verification",
		"every ordering and atomicity claim the concurrency model declares is exercised under interleaving and either holds or is failed by name, and the race detector's own status is recorded as measured-clean, unmeasured with a stated reason, or not-required for a sequential program — never a silent pass for a platform where it did not run"},

	// PIPE-030, appended additively at the numeric end of the flow rather
	// than beside concurrency-verification (40) where it conceptually
	// belongs; see StageResourceLifetime.
	{StageResourceLifetime, "resource-lifetime",
		"every resource stage nine (resource-and-effect-declaration) named is released on every path this stage's static analysis reaches, including an early return and an error path, and repeated verification of the same work shows no unreclaimed goroutine or heap growth; a program with no declared resource reports honestly rather than failing"},

	// PIPE-031, appended additively at the numeric end of the flow rather
	// than beside path-coverage where it conceptually belongs; see
	// StageFailurePathInjection.
	{StageFailurePathInjection, "failure-path-injection",
		"every declared failure path is forced to occur and behaves as its obligation says"},

	// PIPE-032, appended additively at the numeric end of the flow rather
	// than beside adversarial (31) where it conceptually belongs; see
	// StageProgramFuzz.
	{StageProgramFuzz, "program-fuzz",
		"the produced program is fuzzed at its own external boundary -- arguments, standard input, and files -- within a recorded iteration and time budget, and any input that crashes it without a diagnostic is reported with the reproducing input; a clean run reports no failure found within the budget, never that no failure exists"},

	// PIPE-033, appended additively at the numeric end of the flow rather
	// than beside assembly (26) where it conceptually belongs; see
	// StageDependencyAudit.
	{StageDependencyAudit, "dependency-audit",
		"every examined dependency is checked for pinning, known vulnerabilities, licence compatibility, and use, each reported measured, unmeasured, or not-required rather than folded into one pass/fail, and every dependency outside the stage-48 budget is named"},

	// PIPE-034, appended additively at the numeric end of the flow rather
	// than beside non-functional where it conceptually belongs; see
	// StageReproducibleBuild.
	{StageReproducibleBuild, "reproducible-build",
		"building the declared inputs twice, under a pinned toolchain and explicitly controlled build flags, produces byte-identical artifacts on this platform, with the exact toolchain identity recorded, or the reason the build cannot honestly claim reproducibility is reported instead of a pass"},

	// PIPE-035, appended additively at the numeric end of the flow rather
	// than beside adversarial where it conceptually belongs; see
	// StageFaultInjection.
	{StageFaultInjection, "fault-injection",
		"a full disk, a timeout, a partition, and a failing dependency each produce a reported failure with an explicit post-condition showing no torn file, no half-written row, no orphaned lock, and no lost prior state, with any scenario only reachable at a fake seam recorded as simulated rather than implied as production coverage"},

	// PIPE-036, appended additively at the numeric end of the flow rather
	// than beside adversarial where it conceptually belongs; see
	// StageCrashRecovery.
	{StageCrashRecovery, "crash-recovery",
		"the produced program is killed at a bounded, recorded number of sampled points during its own effectful work, and restarting it from the same durable state establishes no torn state and repeats no correctness-bearing effect"},

	// PIPE-037, appended additively at the numeric end of the flow rather
	// than beside adversarial where it conceptually belongs; see
	// StageSecurityVerification.
	{StageSecurityVerification, "security-verification",
		"no secret the PIPE-024 threat model declares reaches output, logs, or errors in any inspected channel, and every trust boundary the threat model names validates its untrusted input before use"},

	// PIPE-038, appended additively at the numeric end of the flow rather
	// than beside adversarial where it conceptually belongs; see
	// StageObservability.
	{StageObservability, "observability",
		"every failure the produced program reports names what failed and with what input (a declared secret named but never printed), two scenarios engineered to fail for different reasons never report the same exit code, and a run that observed no failure path reports that honestly rather than as a pass"},

	// PIPE-039, appended additively at the numeric end of the flow rather
	// than beside end-to-end where it conceptually belongs; see
	// StageRegression.
	{StageRegression, "regression",
		"the pre-existing suite's set of failing tests at the produced revision equals its set of failing tests at the base revision, and neither revision failed to build while the other succeeded"},

	// PIPE-039a, appended additively at the numeric end of the flow rather
	// than beside StageRegression where it conceptually belongs; see
	// StageChangedLineCoverage.
	{StageChangedLineCoverage, "changed-line-coverage",
		"every line PIPE-111 attributes to this run is executed by a test that runs it, measured directly rather than inferred from the suite passing or from whole-package coverage"},

	// PIPE-040, appended additively at the numeric end of the flow rather
	// than beside StageRegression/StageChangedLineCoverage in "Fit With What
	// Already Exists" where it conceptually belongs; see StageAPISurface.
	{StageAPISurface, "api-surface",
		"every exported identifier is referenced outside its own package, a _test.go-only user or an interface-required method exempted and named rather than silently counted as used, and package main excluded because nothing can ever import it; and, for a change to code that already existed, no export the base revision carried was removed or had its signature changed, with a brand-new package honestly reporting it has no base surface to have broken rather than a claimed pass"},

	// PIPE-041, appended additively at the numeric end of the flow rather
	// than beside StageSecurityVerification in Phase F where it
	// conceptually belongs; see StageCompatibility.
	{StageCompatibility, "compatibility",
		"the current binary reads data a previous version wrote -- a row with nothing recorded for a column resolves to that column's own unknown value and never to its strongest defined value -- a schema change's forward direction is proven and its actual reverse mechanism in this repository is stated rather than an invented down-migration being assumed, and no wire field a previous version declared is removed or reassigned to a different number in the current one"},

	// PIPE-043, appended additively at the numeric end of the flow rather
	// than beside adversarial where it conceptually belongs; see
	// StageIndependentReview.
	{StageIndependentReview, "independent-review",
		"a reviewer who did not write the code evaluates the diff against the specification rather than the implementation, and every finding it raises is resolved -- the round loop bounded by progress rather than by a fixed count, and no setting able to skip the stage"},
}

// StageByNumber returns one stage of the flow.
func StageByNumber(number Number) (Stage, bool) {
	for _, stage := range Flow {
		if stage.Number == number {
			return stage, true
		}
	}
	return Stage{}, false
}

// Valid reports whether a state is one the ledger accepts.
func (value State) Valid() bool {
	switch value {
	case StateSatisfied, StateFailed, StateSkipped, StateBlocked,
		StateNotImplemented:
		return true
	default:
		return false
	}
}
