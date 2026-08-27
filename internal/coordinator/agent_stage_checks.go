package coordinator

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	pathpkg "path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/discovery"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// stageOutcome is what one performed check found.
//
// Held is whether the gate held; Detail is what a person reads; Evidence is
// what a later comparison uses. Skipped is separate from a failed gate: a
// program with nothing to fuzz has not failed fuzzing, and recording it as a
// failure would make the ledger useless for the case it exists to describe.
type stageOutcome struct {
	Held    bool
	Skipped bool
	Detail  string
	// Cause is an optional stable classifier for a gate failure (PIPE-143),
	// distinct from Detail's free-text prose. Two failures of the same
	// stage with different causes must not be tracked as one obligation;
	// left empty, every failure of one stage shares one coarser identity
	// rather than a fabricated distinction. See NewGateFailureIdentity.
	Cause string
	// EvidenceLevel is the §10 guarantee-provenance level a Held outcome
	// carries (PIPE-144). Zero value is domain.EvidenceLevelUnknown, which
	// is what a check that has not adopted this field records -- never a
	// positive claim by default.
	EvidenceLevel domain.EvidenceLevel
	Evidence      map[string]any
}

// verificationStageRunner gives deep checks an outer wall-clock/process-tree
// boundary. Go's -timeout flag starts only after the test binary starts and
// cannot bound a stuck build or go-command parent; raw exec.CommandContext on
// Windows also leaves descendant-held pipes capable of blocking Wait forever.
type verificationStageRunner func(
	context.Context, string, string, []string, time.Duration,
) (output string, succeeded bool, timedOut bool, err error)

func directVerificationStageRunner(
	ctx context.Context, worktree, _ string, arguments []string, timeout time.Duration,
) (string, bool, bool, error) {
	deadline, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	command := exec.CommandContext(deadline, "go", arguments...)
	command.Dir = worktree
	output, err := command.CombinedOutput()
	return string(output), err == nil, errors.Is(deadline.Err(), context.DeadlineExceeded), nil
}

func (execution *AgentExecution) mediatedVerificationStageRunner(
	ctx context.Context, worktree, stage string, arguments []string, timeout time.Duration,
) (string, bool, bool, error) {
	command := append([]string{"go"}, arguments...)
	result, err := execution.runMediatedVerificationCommand(
		ctx, worktree, worktree, stage, command, "", timeout,
		goToolchainEnvironmentNames)
	return result.Combined, result.Succeeded, result.TimedOut, err
}

// held builds a satisfied outcome.
func held(detail string, evidence map[string]any) stageOutcome {
	if evidence == nil {
		evidence = map[string]any{}
	}
	return stageOutcome{Held: true, Detail: detail, Evidence: evidence}
}

// broke builds a failed outcome.
func broke(detail string, evidence map[string]any) stageOutcome {
	if evidence == nil {
		evidence = map[string]any{}
	}
	return stageOutcome{Detail: detail, Evidence: evidence}
}

// skipped builds an outcome for a stage this run had no need of.
func skipped(detail string) stageOutcome {
	return stageOutcome{Skipped: true, Detail: detail}
}

// skippedWith records a stage the run declined to claim, keeping what it
// found while declining to call it a pass.
//
// A check that examines the code and then cannot perform the gate's action has
// two things to say: that the action did not happen, and what the examination
// turned up. Reporting only the first throws away the useful half.
// skippedEmptyPopulation records a skip whose gate quantifies over a
// population the run itself established to be empty — zero molecules, zero
// declared resources, a zero-unit concurrency model — naming the population
// and the mechanism that established the emptiness in typed evidence. The
// evidence bundle accepts exactly this shape (mechanicallyEmptyPopulationSkip)
// where a bare runtime "nothing to do" skip fails closed: a universally
// quantified gate over a mechanically empty population holds vacuously, and
// the typed fields let a reader re-run the same scan and get the same set.
// PIPE-164a: this is now the StageSkip constructor rather than a hand-written
// map, and its output is byte-identical to the map it replaced -- proven
// against real durable rows in
// internal/pipeline/pipe164a_envelope_test.go and against this function
// specifically in pipe164a_outcome_helpers_test.go. The three key spellings
// are the evidence bundle's matching contract, so they live in the pipeline
// package's canonical constants and nowhere else.
func skippedEmptyPopulation(detail, population, establishedBy string) stageOutcome {
	return skippedEnvelope(detail,
		pipeline.NewEmptyPopulationSkip(population, establishedBy))
}

// heldEnvelope, brokeEnvelope and skippedEnvelope are the envelope-taking
// forms of held, broke and skippedWith (PIPE-164a).
//
// Additive on purpose. The map-taking helpers keep their exact signatures and
// behaviour, because migrating 65 stages in one change is how a tree stays red
// for a week: the waves (PIPE-164b-e) move one stage family at a time, and
// until a family moves, its helper call is untouched. A stage that has moved
// and a stage that has not produce the same JSON, so nothing downstream can
// tell which is which -- which is the property that makes the waves
// independently landable.
func heldEnvelope(detail string, evidence pipeline.StageEvidence) stageOutcome {
	return held(detail, evidence.Flatten())
}

func brokeEnvelope(detail string, evidence pipeline.StageEvidence) stageOutcome {
	return broke(detail, evidence.Flatten())
}

func skippedEnvelope(detail string, evidence pipeline.StageEvidence) stageOutcome {
	return skippedWith(detail, evidence.Flatten())
}

func skippedWith(detail string, evidence map[string]any) stageOutcome {
	if evidence == nil {
		evidence = map[string]any{}
	}
	return stageOutcome{Skipped: true, Detail: detail, Evidence: evidence}
}

// skipCarriesAcceptedAuthority reports whether a skipped row carries one of
// the two authorities this flow accepts (PIPE-163l).
//
// The one definition of "an acceptable skip". It is asked in two places that
// answer different questions about the same row -- hardGateUnavailable
// (agent_stage_delivery.go) asks whether a hard gate went unestablished, and
// SkipAuditEntry.Authorized (skip_audit.go) asks what kind of decline each row
// was -- and the two got the disjunction right independently. That is exactly
// the arrangement that drifts: the day a third authority is admitted, or the
// day one consumer adds a condition, they stop agreeing and no test says so,
// because each one is individually correct against its own copy.
//
// The two accepted authorities are deliberately narrow and deliberately
// different in kind. mechanically-established-empty-population is decided
// during the run, by scanning the produced tree and finding no member of the
// population; declared-run-profile is decided before the run starts, by a
// versioned applicability policy. Everything else -- a bare runtime "nothing
// to do", however confidently worded -- fails closed, because it is
// indistinguishable from a stage that silently did not run.
//
// Pinned in pipe163l_shared_predicates_test.go, which asserts this is exactly
// the disjunction both consumers compute today, so pointing them at it is a
// refactor with no behaviour in it.
func skipCarriesAcceptedAuthority(record storage.PipelineStageRecord) bool {
	return mechanicallyEmptyPopulationSkip(record) || authorizedProfileSkip(record)
}

// platformTarget is one system and architecture a program claims to run on.
type platformTarget struct {
	System       string
	Architecture string
}

// String names the target the way Go does.
func (target platformTarget) String() string {
	return target.System + "/" + target.Architecture
}

// hostPlatform is the one platform every run can check for free.
//
// It is the default because most work is written and run in one place, and
// cross-compiling to systems nobody is targeting costs time on every run to
// answer a question nobody asked. Declaring more is a choice, not the norm.
func hostPlatform() []platformTarget {
	return []platformTarget{{System: runtime.GOOS, Architecture: runtime.GOARCH}}
}

// PortablePlatforms is the matrix a program that claims portability owes.
//
// It is exported so a caller can ask for it by name rather than assembling the
// list themselves and getting a different one each time.
func PortablePlatforms() []platformTarget {
	return []platformTarget{
		{System: "linux", Architecture: "amd64"},
		// R38-PLATFORM-001: linux/arm64 was missing from the portability
		// matrix even though this repository's own development host is
		// windows/arm64 and its module has no cgo dependency (see
		// r38platform001_cross_platform_evidence.go), so there was no
		// architectural reason a program claiming portability was never
		// asked to prove itself here.
		{System: "linux", Architecture: "arm64"},
		{System: "darwin", Architecture: "arm64"},
		{System: "windows", Architecture: "amd64"},
	}
}

// checkPlatformMatrix builds for every platform the program claims to support.
//
// A program is only portable if it has been built for the platforms it says it
// supports, and compiling for the host alone proves the one platform nobody
// was in doubt about. But the claim is the caller's to make: a program written
// for one machine is not less correct for failing to cross-compile, so the
// default is the host and anything more is declared.
func checkPlatformMatrix(
	ctx context.Context,
	worktree string,
	targets []platformTarget,
	runner verificationStageRunner,
) stageOutcome {
	if len(targets) == 0 {
		targets = hostPlatform()
	}

	// PIPE-122/PIPE-123: the module is not assumed to sit at the worktree
	// root, and its suite is not assumed to run untagged. A repository with
	// no discoverable module records that explicitly, as a skip with a
	// reason, rather than letting `go test ./...` fail against an empty
	// worktree root and reporting that as a gate failure for a repository
	// that in fact builds correctly elsewhere in its own tree.
	discovered, discoverErr := discovery.DiscoverGoCommands(worktree)
	if discoverErr != nil {
		return broke("could not discover the module's build and test invocation: "+
			discoverErr.Error(), map[string]any{"discover_error": discoverErr.Error()})
	}
	if !discovered.Found {
		return skippedWith(
			"no Go module was found beneath the worktree root, so the platform "+
				"matrix has no build or test invocation to run: "+discovered.FallbackReason,
			map[string]any{"fallback_reason": discovered.FallbackReason})
	}
	moduleDir, dirErr := discovered.Test.Dir(worktree)
	if dirErr != nil {
		return broke("the discovered module directory was refused: "+dirErr.Error(),
			map[string]any{"refusal": dirErr.Error()})
	}
	// discovered.Tags already passed discovery.Command.Validate inside
	// DiscoverGoCommands before Found was set true, so it is safe to splice
	// directly into the hand-built argument lists below without
	// re-validating here.
	var tagsArguments []string
	if len(discovered.Tags) > 0 {
		tagsArguments = []string{"-tags", strings.Join(discovered.Tags, ",")}
	}

	// The gate used to say the program passes everywhere it claims to run,
	// and the check only compiled. Compiling for a platform says nothing
	// about whether the program works there, and a cross-compiled binary
	// cannot be executed by this host at all, so the two claims are recorded
	// separately and each target says which one it answered (PIPE-012).
	//
	// PIPE-062: every declared target is independent of every other -- the
	// host runs the suite, every cross target only compiles, and neither
	// writes to the shared worktree -- so they are evaluated concurrently,
	// bounded by platformMatrixParallelism, through fanOutPlatformTargets
	// (pipe062_platform_and_unit_fanout.go) rather than one at a time.
	scratchRoot, scratchErr := os.MkdirTemp("", "codeflux-platform-matrix-*")
	if scratchErr != nil {
		return broke("could not prepare isolated build output directories for "+
			"the platform matrix: "+scratchErr.Error(), nil)
	}
	defer os.RemoveAll(scratchRoot)
	ran, compiled, failures := fanOutPlatformTargets(
		ctx, moduleDir, scratchRoot, tagsArguments, targets, runner)

	names := make([]string, 0, len(targets))
	for _, target := range targets {
		names = append(names, target.String())
	}
	evidence := map[string]any{
		"declared": names,
		// Kept apart on purpose: a reader counting "built" would otherwise
		// read a compile as a pass.
		"ran_suite":     ran,
		"compiled_only": compiled,
		"failures":      failures,
		"host":          runtime.GOOS + "/" + runtime.GOARCH,
		"module_dir":    discovered.ModuleDir,
		"tags":          discovered.Tags,
		"claim_per_target": "the host platform answers by running the suite; " +
			"a cross target answers only that it compiles, because this host " +
			"cannot execute it",
	}
	if len(failures) > 0 {
		return broke("the module does not hold everywhere it claims to run: "+
			strings.Join(failures, "; "), evidence)
	}
	switch {
	case len(ran) == 0:
		// Nothing was executed anywhere. Compiling for every declared target
		// is a real result and is not the gate's result, so this is a skip
		// rather than a pass.
		return skippedWith(fmt.Sprintf(
			"the module compiles for %d declared platform(s) (%s) and the suite "+
				"was run on none of them, so no platform is known to work",
			len(compiled), strings.Join(compiled, ", ")), evidence)
	case len(compiled) == 0:
		return held(fmt.Sprintf(
			"the suite passes on %s, the only platform this run claims",
			strings.Join(ran, ", ")), evidence)
	default:
		return held(fmt.Sprintf(
			"the suite passes on %s; %d further platform(s) compile but were not "+
				"run, because this host cannot execute them: %s",
			strings.Join(ran, ", "), len(compiled), strings.Join(compiled, ", ")),
			evidence)
	}
}

// isHostPlatform reports whether a target is the machine this run is on, and
// so whether its suite can actually be executed.
func isHostPlatform(target platformTarget) bool {
	return target.System == runtime.GOOS && target.Architecture == runtime.GOARCH
}

// checkRepetition runs the suite repeatedly and requires the same answer.
//
// A suite run once cannot tell a correct program from an intermittently
// correct one, and intermittent is the harder failure to find later. Repeating
// it is the cheapest way to turn "the tests passed" into "the tests pass".
func checkRepetition(ctx context.Context, worktree string) stageOutcome {
	// PIPE-131 follow-up: this repeats `go test ./...` over the produced
	// tree, i.e. runs a produced TestMain/init/test repeatedly, so it goes
	// through the mediated boundary rather than a direct exec.Command. There
	// is no run-scoped AgentExecution here -- this is recheck.go's
	// no-run-context diagnostic path -- so a bare *AgentExecution is used
	// only for its mediated routing, exactly the fallback
	// verificationRedactor documents for a fixture built the same way.
	return checkRepetitionWithRunner(ctx, worktree,
		(&AgentExecution{}).mediatedVerificationStageRunner)
}

func checkRepetitionWithRunner(
	ctx context.Context, worktree string, runner verificationStageRunner,
) stageOutcome {
	const runs = 3
	// PIPE-126: routed through testselection, but always resolves to the
	// same `./...` command -- flake detection is a property of the suite as
	// a whole, not of coverage for a particular changed line, so narrowing
	// it would change what is being measured (see stage_test_selection.go).
	arguments, selection := wholeSuiteSelection(
		[]string{"test", suiteTimeout, "-count=1", "./..."})
	outcomes := make([]bool, 0, runs)
	timeouts := 0
	for attempt := range runs {
		// Each repetition is forced to actually run rather than be served from
		// the build cache, which would make every repeat after the first a
		// reading of the first one's answer.
		_, succeeded, timedOut, err := runner(ctx, worktree, "repetition",
			arguments, 75*time.Second)
		outcomes = append(outcomes, err == nil && succeeded)
		if timedOut {
			timeouts++
		}
		_ = attempt
	}
	passes := 0
	for _, ok := range outcomes {
		if ok {
			passes++
		}
	}
	evidence := map[string]any{
		"runs": runs, "passes": passes, "timeouts": timeouts,
		"test_selection_policy_version": selection.PolicyVersion,
		"test_selection_scope":          "whole-suite: flake detection is a suite-wide property (PIPE-126)",
	}
	if timeouts > 0 {
		return broke(fmt.Sprintf(
			"%d of %d suite repetition(s) exceeded the 75s outer wall-clock bound",
			timeouts, runs), evidence)
	}
	switch passes {
	case runs:
		return held(fmt.Sprintf("the suite passed all %d runs", runs), evidence)
	case 0:
		return broke(fmt.Sprintf("the suite failed all %d runs", runs), evidence)
	default:
		return broke(fmt.Sprintf(
			"the suite passed %d of %d runs, so it is flaky and its result "+
				"means nothing", passes, runs), evidence)
	}
}

// capabilityOfImport is which standard-library packages grant what.
//
// The names on the right are pipeline's, not this file's, so a restriction
// somebody sets on a settings page is the same word this check enforces. Two
// vocabularies would mean a limit that reads as set and is never applied.
var capabilityOfImport = map[string]string{
	// net/url and path/filepath are deliberately absent: both are string
	// manipulation and neither touches anything. Counting them would report a
	// capability on almost every program and make the report worthless.
	"net":      pipeline.CapabilityNetwork,
	"net/http": pipeline.CapabilityNetwork,
	"os/exec":  pipeline.CapabilityProcesses,
	// io/ioutil is deprecated (PIPE-134); its functions are documented
	// aliases for their modern replacements -- ReadFile/WriteFile/ReadDir/
	// ReadAll/TempFile/TempDir now live on os and io. Every one of those
	// modern equivalents is a filesystem operation, so this entry maps
	// io/ioutil to its modern equivalent's capability rather than to a
	// capability derived from ioutil's own (deprecated) name.
	"io/ioutil": pipeline.CapabilityFilesystem,
	"syscall":   pipeline.CapabilitySyscalls,
	"unsafe":    pipeline.CapabilityUnsafe,
	"plugin":    pipeline.CapabilityUnsafe,
	// PIPE-134 completes this table with io/fs, net/rpc, database/sql,
	// os/user and runtime/debug, merged in from pipe134_capability_map.go's
	// init() rather than listed here directly -- see that file's package
	// comment for why an init-time merge and not a literal edit in this map.
}

// capabilityMeaning says what taking a capability lets a program do, in the
// terms of somebody reading the report rather than the import list.
var capabilityMeaning = map[string]string{
	pipeline.CapabilityNetwork:    "reaches the network",
	pipeline.CapabilityProcesses:  "starts other processes",
	pipeline.CapabilityFilesystem: "reads its environment and the filesystem",
	pipeline.CapabilitySyscalls:   "calls the operating system directly",
	pipeline.CapabilityUnsafe:     "steps outside the type system",
}

// checkGlobalInvariants reports what the whole program can reach for.
//
// It used to forbid a fixed list — the network, other processes, the operating
// system — which encoded an assumption that every program is a filter reading
// input and writing output. A program asked to serve HTTP would have failed a
// gate for doing exactly what it was asked. What generalises is not a
// prohibition but a report: here is what this program can now do, stated where
// somebody reviewing it will see it.
//
// A caller who does have a restriction declares it, and only then is exceeding
// it a failure.
func checkGlobalInvariants(
	worktree string,
	forbidden []string,
	requirement ...string,
) stageOutcome {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	if len(files) == 0 {
		return skipped("the run produced no Go source to examine")
	}
	// Imports are read from the parse tree, not searched for as text. A path
	// mentioned in a doc comment or a string literal is not an import, and
	// counting one as a capability would fail a run for describing what it
	// deliberately does not do.
	taken := map[string][]string{}
	primitiveTaken := map[string][]string{}
	// PIPE-151q: the same two maps again, for capabilities reached only by the
	// suite. They are kept and reported rather than discarded -- a suite that
	// starts processes is a real fact -- but they are not folded into what the
	// PROGRAM can do, because the standard way to cover a main that exits is to
	// re-execute the test binary, and that made a program which only prints
	// report that it "starts other processes".
	testTaken := map[string][]string{}
	testPrimitiveTaken := map[string][]string{}
	// Kept for the whole-program pass below. A per-function scan cannot see a
	// capability that is named in one function and used in another, which is
	// the shape dependency injection produces and the shape this project asks
	// runs to write. See capability_propagation.go.
	parsedFiles := map[string]*ast.File{}
	fileImports := map[string]map[string]string{}
	for _, file := range files {
		parsed, parseErr := parser.ParseFile(token.NewFileSet(),
			filepath.Join(worktree, file), nil, 0)
		if parseErr != nil {
			continue
		}
		imports := importMap(parsed)
		// PIPE-151q: propagation answers "what does the program exercise", so
		// it is resolved over production files only. A test file entering here
		// would let a capability the suite injects propagate into the
		// program's own report.
		isTest := isProducedTestFile(file)
		importsTaken, primitives := taken, primitiveTaken
		if isTest {
			importsTaken, primitives = testTaken, testPrimitiveTaken
		} else {
			parsedFiles[file] = parsed
			fileImports[file] = imports
		}
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok {
				continue
			}
			for _, capability := range primitiveProcessCapabilities(function, imports) {
				primitives[capability] = append(primitives[capability], file)
			}
		}
		for _, imported := range parsed.Imports {
			path, quoteErr := strconv.Unquote(imported.Path.Value)
			if quoteErr != nil {
				continue
			}
			if capability, ok := capabilityOfImport[path]; ok {
				importsTaken[capability] = append(importsTaken[capability], file)
			}
			if path == "os" && fileUsesOSFilesystem(parsed) {
				importsTaken[pipeline.CapabilityFilesystem] = append(importsTaken[pipeline.CapabilityFilesystem], file)
			}
			// PIPE-134: os.Args is read separately from fileUsesOSFilesystem so
			// a program that only reads its own arguments is never reported as
			// touching the filesystem, and a program that touches the
			// filesystem is never reported as merely reading arguments -- see
			// fileUsesOSArguments in pipe134_capability_map.go.
			if path == "os" && fileUsesOSArguments(parsed) {
				importsTaken[pipeline.CapabilityArguments] = append(importsTaken[pipeline.CapabilityArguments], file)
			}
		}
	}
	// The whole-program resolution, folded into the same primitive set the
	// per-function scan produces. A capability the program genuinely exercises
	// belongs in the report whether the write and the stream are in the same
	// function or six calls apart.
	propagated := resolveProcessStreamCapabilities(parsedFiles, fileImports)
	for _, binding := range propagated {
		if _, already := primitiveTaken[binding.Capability]; already {
			continue
		}
		primitiveTaken[binding.Capability] = []string{
			binding.Concrete + " -> " + binding.Function + "(" + binding.Parameter + ")",
		}
	}

	var named []string
	for capability := range taken {
		named = append(named, capabilityMeaning[capability])
	}
	for capability := range primitiveTaken {
		named = append(named, capability)
	}
	sort.Strings(named)

	// PIPE-151q: what the suite reaches and the program does not. Stated in
	// the same vocabulary, kept separate from `named`, and reported both in
	// the evidence and in the detail sentence, so the separation makes the
	// report more precise rather than quieter.
	programNames := map[string]bool{}
	for _, name := range named {
		programNames[name] = true
	}
	testOnlyNames := map[string]bool{}
	for capability := range testTaken {
		if meaning := capabilityMeaning[capability]; !programNames[meaning] {
			testOnlyNames[meaning] = true
		}
	}
	for capability := range testPrimitiveTaken {
		if !programNames[capability] {
			testOnlyNames[capability] = true
		}
	}
	testOnlyNamed := make([]string, 0, len(testOnlyNames))
	for name := range testOnlyNames {
		testOnlyNamed = append(testOnlyNamed, name)
	}
	sort.Strings(testOnlyNamed)

	var exceeded []string
	for _, restriction := range forbidden {
		if where, ok := taken[restriction]; ok {
			exceeded = append(exceeded, fmt.Sprintf("%s — %s (%s)",
				restriction, capabilityMeaning[restriction],
				strings.Join(where, ", ")))
		}
	}
	sort.Strings(exceeded)
	evidence := map[string]any{
		"files_examined": len(files), "capabilities": named,
		"declared_forbidden": forbidden, "exceeded": exceeded,
		"primitive_process_capabilities": primitiveTaken,
		"propagated_capability_bindings": describePropagatedCapabilities(propagated),
		// PIPE-151q: the suite's own reach, named separately from the
		// program's. `capabilities` above is now a claim about the program
		// alone; these two say what the test scaffolding adds and where.
		"test_only_capabilities":              testOnlyNamed,
		"test_capability_sources":             testTaken,
		"test_primitive_process_capabilities": testPrimitiveTaken,
		"capability_scope": "capabilities describe production source; " +
			"_test.go reach is reported separately and does not exceed a " +
			"declared program restriction (PIPE-151q)",
	}
	hazards, hazardErr := uncheckedIntegerAccumulations(worktree)
	if hazardErr != nil {
		return broke("arithmetic safety could not be inspected: "+hazardErr.Error(), evidence)
	}
	evidence["unchecked_integer_accumulations"] = hazards
	if len(hazards) > 0 {
		return broke(fmt.Sprintf(
			"%d signed-integer accumulation(s) have no visible overflow classification",
			len(hazards)), evidence)
	}
	if len(requirement) > 0 && requiredPurePackageMinimum(requirement[0]) > 0 {
		purity, purityErr := inspectRequiredPurePackages(worktree, requirement[0])
		if purityErr != nil {
			return broke("the required pure-package boundary could not be inspected: "+
				purityErr.Error(), evidence)
		}
		for key, value := range purity.evidence() {
			evidence[key] = value
		}
		if !purity.held() {
			return broke(purity.failureDetail(), evidence)
		}
	}
	if len(exceeded) > 0 {
		return broke("the program takes capabilities this run declared it "+
			"would not: "+strings.Join(exceeded, "; "), evidence)
	}
	// PIPE-151q: the suite's extra reach is appended rather than merged, so a
	// reader sees both what the program does and what only its tests do, and
	// cannot mistake one for the other.
	suiteReach := ""
	if len(testOnlyNamed) > 0 {
		suiteReach = fmt.Sprintf("; its tests additionally %s",
			strings.Join(testOnlyNamed, ", "))
	}
	if len(named) == 0 {
		return held(fmt.Sprintf(
			"%d produced file(s) reach for nothing beyond their own arguments%s",
			len(files), suiteReach), evidence)
	}
	return held(fmt.Sprintf("%d produced file(s); the program %s%s",
		len(files), strings.Join(named, ", "), suiteReach), evidence)
}

// fileUsesOSFilesystem distinguishes process adapters such as os.Stdin,
// os.Stdout, os.Stderr and os.Exit from actual filesystem/environment access.
// Importing os is not itself a capability claim.
func fileUsesOSFilesystem(file *ast.File) bool {
	filesystem := map[string]bool{
		"Chdir": true, "Chmod": true, "Chown": true, "Create": true,
		"CreateTemp": true, "Environ": true, "Getenv": true, "Lstat": true,
		"Mkdir": true, "MkdirAll": true, "MkdirTemp": true, "Open": true,
		"OpenFile": true, "ReadDir": true, "ReadFile": true, "Readlink": true,
		"Remove": true, "RemoveAll": true, "Rename": true, "Setenv": true,
		"Stat": true, "Symlink": true, "TempDir": true, "Truncate": true,
		"Unsetenv": true, "UserCacheDir": true, "UserConfigDir": true,
		"UserHomeDir": true, "WriteFile": true,
	}
	used := false
	ast.Inspect(file, func(node ast.Node) bool {
		selector, ok := node.(*ast.SelectorExpr)
		if !ok || !filesystem[selector.Sel.Name] {
			return !used
		}
		identifier, ok := selector.X.(*ast.Ident)
		if ok && identifier.Name == "os" {
			used = true
			return false
		}
		return true
	})
	return used
}

// checkNonFunctional times the suite against a budget.
//
// The budget is generous and fixed rather than compared against a stored
// baseline, because no baseline exists yet and inventing one would produce a
// number that looks measured. What it catches today is the honest extreme: a
// program or suite that has become slow enough to be a different kind of
// problem.
// nonFunctionalBaselines is the durable comparison point a run measures
// against (PIPE-013).
//
// It is an interface so this check keeps working with nothing attached: a run
// with no store records its measurement and says it had nothing to compare
// with, rather than falling back on a number nobody chose.
type nonFunctionalBaselines interface {
	NonFunctionalBaselineFor(
		context.Context, domain.RepositoryID,
	) (storage.NonFunctionalBaseline, bool, error)
	RecordNonFunctionalBaseline(
		context.Context, storage.RecordNonFunctionalBaseline,
	) (storage.NonFunctionalBaseline, error)
}

// nonFunctionalTolerance is how much slower than its baseline a suite may run
// before the stage reports a regression.
//
// Half again is deliberately loose. The measurement is wall clock on a
// developer machine, where a background build or a thermal limit moves the
// number more than most changes do, and a check that cries wolf at ten percent
// is a check people learn to ignore.
const nonFunctionalTolerance = 1.5

// nonFunctionalFloor is the absolute slack a suite gets on top of the ratio.
//
// A ratio alone measures noise when the baseline is small. A generated
// program's suite runs in a few hundred milliseconds, and at that scale a
// background process, a cold file cache or a thermal step moves the number by
// more than half — ladder rung 2 failed this gate at 591ms against a 372ms
// baseline, which is not a regression, it is Tuesday.
//
// The limit is therefore the larger of the ratio and a flat allowance. On a
// suite that takes a minute the ratio dominates and this changes nothing; on a
// suite that takes a third of a second the allowance dominates and the gate
// stops reporting weather as a defect.
const nonFunctionalFloor = time.Second

// nonFunctionalLimit is how long a suite may take before it counts as slower.
func nonFunctionalLimit(baseline time.Duration) time.Duration {
	scaled := time.Duration(float64(baseline) * nonFunctionalTolerance)
	if floor := baseline + nonFunctionalFloor; floor > scaled {
		return floor
	}
	return scaled
}

// Interface (PIPE-163l). Stage 34, written from lane A's Round 8 findings.
//
// Population: ONE whole-suite duration, never narrowed. PIPE-126 routes this
// through test selection like every other suite-running stage and then always
// resolves to `./...`, because the baseline it is judged against was
// calibrated on the whole suite: a narrowed subset runs faster for reasons
// that have nothing to do with a regression, so narrowing here would not make
// the gate stricter, it would make it blind while still reporting a verdict.
//
// Upstream facts: the recorded baseline for this repository, the measured
// wall-clock duration of the run, and nonFunctionalLimit's two-part bound.
//
// THE BASELINE IS WRITTEN ONCE AND NEVER RATCHETED. The first run for a
// repository establishes it; no later run may raise it. That asymmetry is the
// whole gate -- a limit a slow run is allowed to move is a limit that reports
// nothing, because every regression becomes the new normal one run after it
// lands, and the ledger would record a passing stage for a suite that had
// doubled.
//
// The effective limit is the LARGER of 1.5x the baseline and one second of
// absolute slack (nonFunctionalTolerance, nonFunctionalFloor). Ratio alone
// measures noise at small scale: ladder rung 2 failed at 591ms against a
// 372ms baseline, which is a thermal step rather than a defect. On a suite
// taking a minute the ratio dominates and the floor changes nothing.
//
// Outputs: held when the measured duration is within the limit, broke naming
// the measured duration and the limit it exceeded, or one of SIX skips -- each
// of which means the measurement itself is meaningless rather than favourable:
//
//   - the suite timed out, so no duration was measured;
//   - the suite failed, so the duration is of a different program;
//   - no baseline store is attached;
//   - the baseline could not be read;
//   - this is the first run for the repository, which WRITES the baseline
//     rather than being judged against one (two variants, according to
//     whether the write itself succeeded);
//   - the baseline was recorded on another host, so the two numbers were
//     produced by different hardware and comparing them measures the
//     machines.
//
// Evidence: suite_selection and elapsed_ms wherever a duration was measured;
// baseline_available on every baseline-aware path; baseline_ms,
// baseline_revision, baseline_host, tolerance, absolute_floor_ms and limit_ms
// once a comparable baseline exists; baseline_recorded_ms on the first run.
//
// Shared invariant: every one of those six is a "the mechanism was not
// available" decline rather than an empty population, and none of them may
// read as a pass. NONE of them carries a skip authority today, and the first
// two carry no evidence at all -- they use the bare skipped() helper. That is
// the same category gap agent_proof_obligations.go and pipe039_regression.go
// have, and it is reported as one ticket rather than patched per stage,
// because the remedy is a THIRD accepted authority for a declared-unavailable
// mechanism and admitting one is a governance decision about the evidence
// bundle, not a horizontal repair. Recorded, and held from widening, in
// pipe163l_conformance_test.go's known-gap table.
func checkNonFunctionalWithRunner(
	ctx context.Context,
	worktree string,
	scope nonFunctionalScope,
	runner verificationStageRunner,
) stageOutcome {
	// PIPE-126: routed through testselection, but always resolves to the
	// same `./...` command -- duration is compared against a baseline
	// calibrated on the whole suite, and a narrowed subset almost always
	// runs faster for reasons unrelated to any regression, which would make
	// this gate silently blind (see stage_test_selection.go).
	arguments, selection := wholeSuiteSelection(
		[]string{"test", suiteTimeout, "-count=1", "./..."})
	started := time.Now()
	_, succeeded, timedOut, err := runner(ctx, worktree, "non-functional",
		arguments, 75*time.Second)
	elapsed := time.Since(started)

	host := runtime.GOOS + "/" + runtime.GOARCH
	evidence := map[string]any{
		"elapsed_ms":                    elapsed.Milliseconds(),
		"host":                          host,
		"test_selection_policy_version": selection.PolicyVersion,
		"test_selection_scope":          "whole-suite: duration is a suite-wide property compared against a whole-suite baseline (PIPE-126)",
	}
	if timedOut {
		return skipped("the suite exceeded the 75s outer wall-clock bound, so its duration measures a timeout rather than performance")
	}
	if err != nil || !succeeded {
		return skipped("the suite did not pass, so its duration measures nothing")
	}

	if scope.Baselines == nil || scope.RepositoryID.IsZero() {
		evidence["baseline_available"] = false
		return skippedWith(fmt.Sprintf(
			"the suite completed in %s; no baseline store is attached, so there "+
				"is nothing to compare it with",
			elapsed.Round(time.Millisecond)), evidence)
	}

	baseline, found, baselineErr := scope.Baselines.NonFunctionalBaselineFor(
		ctx, scope.RepositoryID)
	if baselineErr != nil {
		evidence["baseline_available"] = false
		return skippedWith(fmt.Sprintf(
			"the suite completed in %s; the baseline could not be read: %s",
			elapsed.Round(time.Millisecond), baselineErr.Error()), evidence)
	}

	if !found {
		// First run: there is nothing to compare with, so the measurement
		// becomes the comparison point rather than a verdict. Reporting a pass
		// here would be claiming a comparison that could not have happened.
		if _, recordErr := scope.Baselines.RecordNonFunctionalBaseline(
			ctx, storage.RecordNonFunctionalBaseline{
				ProjectID: scope.ProjectID, RepositoryID: scope.RepositoryID,
				Elapsed: elapsed, RepositoryRevision: scope.RepositoryRevision,
				HostPlatform: host,
			},
		); recordErr != nil {
			evidence["baseline_available"] = false
			return skippedWith(fmt.Sprintf(
				"the suite completed in %s and the baseline could not be "+
					"recorded: %s", elapsed.Round(time.Millisecond),
				recordErr.Error()), evidence)
		}
		evidence["baseline_available"] = false
		evidence["baseline_recorded_ms"] = elapsed.Milliseconds()
		return skippedWith(fmt.Sprintf(
			"the suite completed in %s, which is now this repository's baseline; "+
				"there was nothing to compare this run against",
			elapsed.Round(time.Millisecond)), evidence)
	}

	evidence["baseline_available"] = true
	evidence["baseline_ms"] = baseline.Elapsed.Milliseconds()
	evidence["baseline_revision"] = baseline.RepositoryRevision
	evidence["baseline_host"] = baseline.HostPlatform
	evidence["tolerance"] = nonFunctionalTolerance
	evidence["absolute_floor_ms"] = nonFunctionalFloor.Milliseconds()

	// A baseline measured elsewhere compares two machines rather than two
	// revisions, so it is reported and not enforced.
	if baseline.HostPlatform != host {
		return skippedWith(fmt.Sprintf(
			"the suite completed in %s against a baseline of %s measured on %s "+
				"rather than %s; comparing them would measure the two machines",
			elapsed.Round(time.Millisecond),
			baseline.Elapsed.Round(time.Millisecond),
			baseline.HostPlatform, host), evidence)
	}

	limit := nonFunctionalLimit(baseline.Elapsed)
	evidence["limit_ms"] = limit.Milliseconds()
	if elapsed > limit {
		return broke(fmt.Sprintf(
			"the suite took %s against a baseline of %s, past the effective %s "+
				"limit (the larger of %.1fx and %s absolute slack)",
			elapsed.Round(time.Millisecond),
			baseline.Elapsed.Round(time.Millisecond), limit.Round(time.Millisecond),
			nonFunctionalTolerance, nonFunctionalFloor),
			evidence)
	}
	return held(fmt.Sprintf(
		"the suite completed in %s against a baseline of %s, within the effective "+
			"%s limit (the larger of %.1fx and %s absolute slack)",
		elapsed.Round(time.Millisecond), baseline.Elapsed.Round(time.Millisecond),
		limit.Round(time.Millisecond), nonFunctionalTolerance, nonFunctionalFloor),
		evidence)
}

// nonFunctionalScope is what the check needs to find and update a baseline.
type nonFunctionalScope struct {
	Baselines          nonFunctionalBaselines
	ProjectID          domain.ProjectID
	RepositoryID       domain.RepositoryID
	RepositoryRevision string
}

// checkFuzzing runs Go's own fuzzing over any fuzz target the run wrote.
//
// A program with no parsing boundary has nothing to fuzz and is skipped rather
// than failed. One that has a boundary and no fuzz target has a gap, and the
// gate says so instead of quietly passing.
func checkFuzzing(ctx context.Context, worktree string) stageOutcome {
	// PIPE-131 follow-up: `go test -fuzz=...` runs the produced tree's own
	// fuzz target -- produced code -- against generated input, so this goes
	// through the mediated boundary. See checkRepetition's identical note on
	// why a bare *AgentExecution is used here rather than a run-scoped one.
	return checkFuzzingWithRunner(ctx, worktree,
		(&AgentExecution{}).mediatedVerificationStageRunner)
}

// Interface (PIPE-163l).
//
// Population: fuzzTargetsInFiles over the produced files — the same
// enumeration stage 9 counts as discharging a property obligation — against
// decodingBoundaries' classification of what is worth fuzzing. Upstream facts:
// producedGoFiles, the boundary signals (a decoding verb, raw input yielding a
// value alongside an error, or a recognised decoder call). Outputs: held
// (every target ran clean), broke (boundaries with no target, a reproducible
// finding, or a fuzzer that could not run — each distinguished, because a
// fuzzer that never ran has found nothing), or a typed empty-population skip
// when there is neither a boundary nor a target. Evidence:
// decoding_boundaries, decoding_boundary_count, fuzz_targets, fuzz_result,
// fuzz_retries, fuzz_transient_failures, boundary_fuzz_coverage.
//
// Shared invariants: the target enumeration is one function, so a target
// counted as a property by stage 9 is a target this stage runs; and no target
// is mapped to the boundary it exercises, so a held verdict means every target
// ran clean and never that every boundary was fuzzed. Pinned in
// pipe163a_interface_test.go.
func checkFuzzingWithRunner(
	ctx context.Context, worktree string, runner verificationStageRunner,
) stageOutcome {
	files, err := producedGoFiles(worktree)
	if err != nil {
		return broke("the produced source could not be read: "+err.Error(), nil)
	}
	targets := fuzzTargetsInFiles(worktree, files)
	// Skipping whenever no target exists made the cheapest way to satisfy this
	// stage writing no fuzzing at all, and no decoding boundary was ever
	// enumerated (PIPE-014). The absence of a target is only a non-question
	// when there is nothing to fuzz; otherwise it is the gap.
	boundaries, boundaryErr := decodingBoundaries(worktree)
	if boundaryErr != nil {
		return broke("the produced source could not be examined for decoding "+
			"boundaries: "+boundaryErr.Error(), nil)
	}
	boundaryEvidence := map[string]any{
		"decoding_boundaries":     boundaries,
		"decoding_boundary_count": len(boundaries),
		"fuzz_targets":            len(targets),
		"fuzz_worker_limit":       fuzzWorkerLimit,
		"boundary_detection_rule": "a case-insensitive decoding verb, a string/[]byte parameter with an error result, or a recognized decoder call",
	}
	// Only when there is also nothing to run. A run that wrote a fuzz target
	// has produced evidence worth gathering whether or not the boundary
	// classifier recognised what it fuzzes, and skipping past it threw away a
	// real measurement on the strength of a signature heuristic's opinion.
	if len(boundaries) == 0 && len(targets) == 0 {
		skip := pipeline.NewEmptyPopulationSkip(
			"decoding boundaries in the produced source",
			"go/ast scan of every produced function against the boundary "+
				"detection rule")
		skip.Extra = boundaryEvidence
		return skippedEnvelope(
			"no decoding boundary was found in the produced source, so there "+
				"is nothing for fuzzing to examine", skip)
	}
	if len(targets) == 0 {
		return brokeEnvelope(fmt.Sprintf(
			"%d decoding boundary(ies) were produced and no fuzz target was "+
				"written for any of them: %s",
			len(boundaries), strings.Join(boundaries, ", ")),
			pipeline.StageEvidence{Extra: boundaryEvidence})
	}
	// One package per run of the fuzzer, because Go refuses to fuzz several at
	// once — and every package that has a target, because there is no basis to
	// pick between them.
	//
	// "go test -fuzz=. ./..." fails with "cannot use -fuzz flag with multiple
	// packages" on any module holding more than one, which every generated
	// workspace does. That was fixed by naming the single package holding the
	// targets, and by reporting a refusal as a refusal rather than as
	// "fuzzing found a failing input", which accuses the program of a defect
	// the fuzzer never looked for.
	//
	// It left the case it had named and not handled: when several packages
	// declare targets, the helper returned nothing "because that is a choice
	// this has no basis to make", and the caller then fell back to ./... —
	// which is the one argument guaranteed to be refused. There is no choice to
	// make. Every package with a target gets fuzzed. Ladder rung 16 on
	// 2026-08-04 was blocked here with a correct program: it built, ran,
	// printed exactly what was asked and survived every hostile input, and the
	// only stage that did not hold was this one, refusing to run at all.
	packages := packagesHoldingFuzzTargets(worktree, files)
	// The time budget is shared out rather than multiplied. Fuzzing every
	// package for the full twenty seconds would make this stage's cost scale
	// with a layout the run was encouraged to choose.
	each := fuzzSecondsEach(len(targets))
	retried := 0
	recovered := 0
	for _, target := range targets {
		arguments := fuzzArguments(target, each)
		output, succeeded, timedOut, err := runner(ctx, worktree, "atom-fuzz",
			arguments, time.Duration(each+10)*time.Second)
		if err == nil && succeeded {
			continue
		}
		if timedOut {
			boundaryEvidence["fuzz_result"] = "timeout"
			return broke("fuzzing could not be run for "+target.Name+" in "+
				target.Package+": the go command exceeded its outer wall-clock bound",
				boundaryEvidence)
		}
		if err != nil {
			boundaryEvidence["fuzz_result"] = "runner-error"
			return broke("fuzzing could not be run for "+target.Name+" in "+
				target.Package+": "+err.Error(), boundaryEvidence)
		}
		// A fuzzer that could not run has found nothing, and saying it did
		// sends a run looking for a defect that was never reported. The two are
		// different outcomes and the ledger has to tell them apart.
		if why := fuzzingCouldNotRun(output); why != "" {
			boundaryEvidence["fuzz_result"] = "execution-refusal"
			return broke("fuzzing could not be run for "+target.Name+" in "+
				target.Package+": "+why,
				boundaryEvidence)
		}

		// Go fuzzing is itself a multi-process workload. On a busy Windows
		// host a worker can disappear while the coordinator is gathering or
		// minimizing a corpus input, leaving behind a testdata/fuzz entry that
		// passes when replayed. Treating that one nonzero process exit as a
		// stable program defect strands a correct run; ignoring it would hide a
		// real flaky property. Resolve the ambiguity with one full-budget,
		// single-worker replay. A real finding is now part of the seed corpus
		// and fails during baseline collection; only a target that exercises
		// the saved corpus and then completes another fuzz interval may recover.
		retried++
		retryOutput, retrySucceeded, retryTimedOut, retryErr := runner(
			ctx, worktree, "atom-fuzz-replay",
			fuzzArgumentsWithParallelism(target, each, 1),
			time.Duration(each+10)*time.Second)
		if retryErr == nil && retrySucceeded {
			recovered++
			continue
		}
		boundaryEvidence["fuzz_retries"] = retried
		boundaryEvidence["fuzz_transient_failures"] = recovered
		if retryTimedOut {
			boundaryEvidence["fuzz_result"] = "timeout"
			return broke("fuzzing replay exceeded its outer wall-clock bound for "+
				target.Name+" in "+target.Package, boundaryEvidence)
		}
		if retryErr != nil {
			boundaryEvidence["fuzz_result"] = "runner-error"
			return broke("fuzzing replay could not be run for "+target.Name+" in "+
				target.Package+": "+retryErr.Error(), boundaryEvidence)
		}
		if why := fuzzingCouldNotRun(retryOutput); why != "" {
			boundaryEvidence["fuzz_result"] = "execution-refusal"
			return broke("fuzzing replay could not be run for "+target.Name+" in "+
				target.Package+": "+why, boundaryEvidence)
		}
		boundaryEvidence["fuzz_result"] = "reproducible-finding"
		return broke("fuzzing found a failing input in "+target.Name+" in "+
			target.Package+" and the isolated replay reproduced it: "+
			fuzzFailureSummary(retryOutput), boundaryEvidence)
	}
	boundaryEvidence["fuzz_retries"] = retried
	boundaryEvidence["fuzz_transient_failures"] = recovered
	boundaryEvidence["fuzz_result"] = "passed"
	// Counted, not claimed as coverage. One target satisfies this gate and
	// nothing here maps a target onto the boundaries it exercises, so
	// "N target(s) covering M boundary(ies)" recorded that a run with one
	// target had fuzzed all seven of them. Reporting both counts and naming
	// the gap is what the retained §10 evidence can actually support.
	boundaryEvidence["boundary_fuzz_coverage"] = "not-measured; no target is " +
		"mapped to the boundary it exercises, so a held verdict means every " +
		"target ran clean, never that every boundary was fuzzed"
	return held(fmt.Sprintf(
		"%d fuzz target(s) ran for %ds across %d package(s) without a "+
			"reproducible failing input, alongside %d classified decoding "+
			"boundary(ies); %d transient failure(s) recovered by isolated replay",
		len(targets), each, len(packages), len(boundaries), recovered),
		boundaryEvidence)
}

// fuzzWorkerLimit bounds the subprocess fan-out of Go's fuzz driver. The Go
// default is GOMAXPROCS, which is eighteen on the retained ladder host; that
// multiplies again when the deep scheduler runs independent suite-read gates
// beside fuzzing. Four preserves parallel input exploration without turning a
// twenty-second correctness check into a process-capacity stress test.
const fuzzWorkerLimit = 4

func fuzzArguments(target fuzzTarget, seconds int) []string {
	return fuzzArgumentsWithParallelism(target, seconds, fuzzWorkerLimit)
}

func fuzzArgumentsWithParallelism(
	target fuzzTarget, seconds int, parallelism int,
) []string {
	if parallelism < 1 {
		parallelism = 1
	}
	return []string{"test", "-run=^$",
		"-fuzz=^" + regexp.QuoteMeta(target.Name) + "$",
		fmt.Sprintf("-fuzztime=%ds", seconds),
		fmt.Sprintf("-parallel=%d", parallelism), target.Package}
}

// fuzzFailureSummary preserves the useful end of a redacted Go fuzz
// transcript instead of reporting its first progress line (normally merely
// "gathering baseline coverage"). Stage details are bounded again by storage,
// but keeping this helper small makes logs useful before they reach that bound.
func fuzzFailureSummary(output string) string {
	const (
		maximumLines = 8
		maximumBytes = 1800
	)
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && (strings.Contains(line, "panic:") ||
			strings.Contains(line, "fatal error:") ||
			strings.Contains(line, "runtime error:") ||
			(strings.Contains(line, ".go:") &&
				!strings.Contains(filepath.ToSlash(line), "/Program Files/Go/src/")) ||
			strings.HasPrefix(line, "--- FAIL:") ||
			strings.HasPrefix(line, "FAIL")) {
			lines = append(lines, line)
		}
	}
	if len(lines) == 0 {
		for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				lines = append(lines, line)
			}
		}
	}
	if len(lines) > maximumLines {
		lines = lines[len(lines)-maximumLines:]
	}
	summary := strings.Join(lines, " | ")
	if len(summary) > maximumBytes {
		summary = summary[:maximumBytes]
	}
	if summary == "" {
		return "the fuzz command exited nonzero without diagnostic output"
	}
	return summary
}

// fuzzSecondsEach shares one fuzzing budget across the packages that have
// targets.
//
// Twenty seconds when there is one package, and never below five: a fuzzer
// given less than a few seconds reports that it found nothing, which is true
// and worthless, and this stage would then hold on evidence it did not gather.
func fuzzSecondsEach(packages int) int {
	if packages <= 1 {
		return 20
	}
	each := 20 / packages
	if each < 5 {
		return 5
	}
	return each
}

// producedGoFiles lists the Go source this run actually wrote.
//
// It asks Git rather than walking the tree. Walking meant every Go file in the
// module counted as the run's work, so a run in a real repository would be
// held to code it never touched — asked to write tests for functions that
// existed before it started and to answer for anti-patterns somebody else
// introduced. The first version papered over that by excluding one filename
// the test fixture happened to use, which worked for the fixture and for
// nothing else.
//
// The worktree is a Git worktree, so the set of files that differ from the
// commit it was created at is exactly the set this run is answerable for.
func producedGoFiles(worktree string) ([]string, error) {
	changed := exec.Command("git", "status", "--porcelain=v1", "--untracked-files=all")
	changed.Dir = worktree
	output, err := changed.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("the produced files could not be listed: %s",
			strings.TrimSpace(string(output)))
	}
	var files []string
	for _, line := range strings.Split(string(output), "\n") {
		// Porcelain v1 puts a two-character status in the first columns and the
		// path from the third onward. A rename carries both paths; the one
		// after the arrow is where the content is now.
		if len(line) < 4 {
			continue
		}
		path := strings.TrimSpace(line[2:])
		if index := strings.Index(path, " -> "); index >= 0 {
			path = path[index+4:]
		}
		path = strings.Trim(path, `"`)
		if !strings.HasSuffix(path, ".go") {
			continue
		}
		if strings.HasPrefix(path, ".codeflux") {
			continue
		}
		files = append(files, filepath.ToSlash(path))
	}
	sort.Strings(files)
	return files, nil
}

// packagesHoldingFuzzTargets names every package directory whose tests declare
// a fuzz target, as relative patterns go test accepts.
//
// Empty when nothing declares one, which is nothing to fuzz. Several is not an
// ambiguity to resolve: each of them has a target and each of them gets fuzzed,
// one go test invocation at a time, because that is the only way Go accepts.
func packagesHoldingFuzzTargets(worktree string, files []string) []string {
	holding := map[string]bool{}
	for _, target := range fuzzTargetsInFiles(worktree, files) {
		holding[target.Package] = true
	}
	patterns := make([]string, 0, len(holding))
	for pattern := range holding {
		patterns = append(patterns, pattern)
	}
	// Sorted, so the stage reports the same thing twice for the same worktree
	// and a failure names a package a reader can find again.
	sort.Strings(patterns)
	return patterns
}

type fuzzTarget struct {
	Package string
	Name    string
}

// fuzzTargetsInFiles returns real Go fuzz entry points, not textual mentions.
// Go requires one target per -fuzz invocation when a package declares more
// than one, so package identity alone is not enough to schedule the stage.
func fuzzTargetsInFiles(worktree string, files []string) []fuzzTarget {
	var targets []fuzzTarget
	for _, file := range files {
		if !strings.HasSuffix(file, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(),
			filepath.Join(worktree, file), nil, 0)
		if err != nil {
			continue
		}
		directory := pathpkg.Dir(filepath.ToSlash(file))
		pattern := "."
		if directory != "." && directory != "" {
			pattern = "./" + directory
		}
		for _, declaration := range parsed.Decls {
			function, ok := declaration.(*ast.FuncDecl)
			if !ok || function.Recv != nil || function.Name == nil ||
				!strings.HasPrefix(function.Name.Name, "Fuzz") ||
				function.Type == nil || function.Type.Params == nil ||
				len(function.Type.Params.List) != 1 {
				continue
			}
			star, ok := function.Type.Params.List[0].Type.(*ast.StarExpr)
			if !ok {
				continue
			}
			selector, selectorOK := star.X.(*ast.SelectorExpr)
			if !selectorOK {
				continue
			}
			packageName, packageOK := selector.X.(*ast.Ident)
			if !packageOK || packageName.Name != "testing" ||
				selector.Sel == nil || selector.Sel.Name != "F" {
				continue
			}
			targets = append(targets, fuzzTarget{Package: pattern, Name: function.Name.Name})
		}
	}
	sort.Slice(targets, func(first, second int) bool {
		if targets[first].Package != targets[second].Package {
			return targets[first].Package < targets[second].Package
		}
		return targets[first].Name < targets[second].Name
	})
	return targets
}

// fuzzingCouldNotRun reports why the fuzzer never examined anything, or empty
// when it ran and had something to say.
//
// Only the refusals go/test itself emits before running. Anything else is a
// finding and is reported as one.
func fuzzingCouldNotRun(output string) string {
	for _, refusal := range []string{
		"cannot use -fuzz flag with multiple packages",
		"no fuzz tests to run",
		"will not fuzz, -fuzztime",
		"build failed",
		"no required module provides package",
	} {
		if strings.Contains(output, refusal) {
			return refusal
		}
	}
	return ""
}
