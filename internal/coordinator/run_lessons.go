package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// maximumLessonsInContext bounds how many past lessons a run is shown.
//
// A run handed forty accumulated hints reads none of them, and the ones it
// skips are not the ones it judged least important — they are the ones at the
// bottom of a long list. The same reasoning already bounds the synthesised
// case ladder.
// Raised 4 -> 10 (operator, 2026-08-23): the pack grew to 19 with the
// coding-policy-v16 security/flow lessons, and rung 157 violated two
// lessons that a 4-slot window had ranked out. Ten keeps the whole
// relevant half of the pack in reach while the byte budget below still
// bounds what the prompt actually carries.
const maximumLessonsInContext = 10
const preventiveLessonClassifierVersion = "preventive-lesson-v3"
const preseededLessonPackVersion = "coding-policy-v19"

type preseededPreventiveLesson struct {
	key       string
	statement string
}

// preseededPreventiveLessons is the small built-in level-setting pack. These
// are cross-project constraints repeatedly demonstrated by verifier failures,
// not solutions to ladder examples. They remain advisory prompt context and
// cannot discharge a contract, test, or acceptance gate.
var preseededPreventiveLessons = []preseededPreventiveLesson{
	{"mutation-boundary-kill", "To kill a surviving comparison or boundary mutant, construct the input that lands EXACTLY on the boundary constant, because that is the only case where the original and mutated operators disagree: for a guard comparing x > C against a mutant x >= C, only x == C distinguishes them. For an accumulated value, work backward from the boundary -- to hit an int64 overflow guard exactly, sum MaxInt64-k and k so the total equals MaxInt64, and separately the first value past it, MaxInt64 and 1, which must be rejected. Assert the exact produced value or the exact classified error on each side of the boundary, one focused test per survivor; a test near but not on the boundary kills nothing. Two shapes need more than a non-nil check: when BOTH sides of a mutated condition return an error -- err == nil inverted inside an error-classification block -- the two paths differ only in WHICH error, so the test must assert the exact message or classified kind of each path, never merely that an error occurred. And for a mutant flipping || to && (or inverting one equality inside a disjunction), write one test per disjunct where THAT disjunct alone is true; a case satisfying both sides distinguishes nothing."},
	{"diagnostic-input-echo", "When a failure is provoked by specific input bytes or an argument, the diagnostic must reproduce that provoking input verbatim -- standard-library decode errors do NOT echo the offending text on their own, so wrap them: read the input through a mechanism that retains its leading bytes and produce fmt.Errorf(\"decode input %q: %w\", snippet, err) with a bounded snippet (the first ~40 bytes is enough). An argument-provoked failure quotes the argument with %q. The one exception is a declared secret: name it or show its redaction, never print its value. Add the echo at the boundary where the input is known; do not reword unrelated diagnostics while doing it."},
	{"capability-effects", "Treat reader, writer, clock, random, filesystem, network, and similar capability arguments as observable effects. Derive purity, retry, memoization, and parallel safety only after modeling how those capabilities are consumed."},
	{"credential-comparison-timing", "For any credential, token, or secret check: fetch or compute WITHOUT branching on existence first, then compare fixed-length digests with a constant-time comparison. A lookup that answers 'not found' before the comparison runs leaks existence by timing however constant the comparison is; on a miss, compare against a dummy digest so both paths do the same work. Hash both sides to fixed length before comparing so work does not depend on stored-secret length."},
	{"bounded-external-reads-and-flow-abort", "Bound every read from an external peer: wrap response and request bodies in a limited reader with an explicit maximum before io.ReadAll or a decoder touches them. And a demonstration or command flow must STOP at its first failed step with a nonzero exit -- a helper that prints an error and returns void lets the transcript keep rendering after the operation failed, which converts a failure into plausible-looking success output."},
	{"checked-integer-arithmetic", "For integer or exact rational arithmetic that must avoid floating point, including a sum, mean, average, accumulation, aggregation, mathematical sequence, combinatorial count, matrix exponentiation, or language primitive, choosing int64 or uint64 makes the numeric domain stable but does not prevent overflow. For an unbounded mathematical result, use arbitrary precision or declare and enforce the maximum accepted input before arithmetic. Check bounded signed arithmetic before it occurs; for multiplication use a sign-correct checked operation rather than one unsigned-style division bound. Exercise zero, both sign quadrants where applicable, negative-by-negative, MinInt multiplied by -1, accepted boundaries, and the first rejected value. Normalize fractions when relevant and return a classified error."},
	{"independent-adversaries", "Exercise independent hostile-input classes in separate probes. One early rejection must not mask newline injection, reserved-record collision, empty identifiers, schema errors, or another later obligation."},
	{"opaque-complexity", "Include opaque library work such as sorting, decoding, regular expressions, and hashing in complexity claims. Loop nesting alone is not an algorithmic bound."},
	{"contract-scope", "Keep implementation-to-contract agreement separate from contract-to-intent soundness and completeness. Never promote a green agreement check into proof that no obligation was omitted."},
	{"multi-file-first-action", "For a planned multi-file program, act before narrating: make one valid tool call against an exact planned file path. Implement dependency source files before consumers and their tests, then validate the whole plan; do not spend an implementation turn restating the plan."},
	{"command-error-exit", "At a command boundary, never discard an error returned by the program runner. Write a concise diagnostic to stderr and exit nonzero; keep successful stdout limited to the requested output, and test both the failure status and output channel."},
	{"command-capability-injection", "For a command that reads input or writes output, make the testable runner accept explicit reader and writer capabilities; accept only capabilities the runner actually uses. Return failures to the thin main adapter, which alone binds os.Stdin, os.Stdout, and os.Stderr; do not pass a diagnostic writer that is merely reserved or validated but never used. Test with in-memory capabilities instead of mutating process-global streams, and compile each test file before stacking later edits."},
	{"failing-dependency-injection", "Every error branch you write must be reachable by a test. If a branch tests an error produced by something the function CONSTRUCTS -- a server it started, a listener it opened, a client it built, a package call such as net.Listen -- no caller can make that call fail and the branch is dead weight no test can cover or mutate. Accept those as parameters on the testable runner, exactly as you already do for readers and writers, so a test can pass one that fails; let the thin main adapter construct the real ones. Never reach for `_ =` to make an unreachable branch go away: discarding the error is the anti-pattern this project already refuses, and it trades a coverage gap for a silently swallowed failure."},
	{"repeat-safe-tests", "The suite is run more than once and must pass every time. Do not bind a fixed port, reuse a fixed temporary path, depend on another test having run first, or leave a server, listener, goroutine or file alive at the end of a test. Ask the operating system for port zero and read back the address, use t.TempDir, and close what you opened before the test returns. A suite that passes once and fails on the second run is a failing suite."},
	{"protocol-preconditions", "For a method or callback implementing a library, framework, or interface protocol, preserve the protocol's caller-guaranteed preconditions instead of inventing behavior for impossible direct calls. Verify it through the protocol and boundary-valid cases; classify values the protocol forbids as programmer error unless the task explicitly widens the contract."},
	{"import-shadowing", "Before adding or using an imported package, inspect parameters, receivers, and local variables for the same identifier. Rename the local capability or value instead of shadowing the package, then compile immediately after import edits before stacking further patches."},
	{"semantic-equivalence-tests", "When results admit multiple equivalent representations, such as alpha-renamed binders, unordered collections, or generated identifiers, test the semantic equivalence relation or a deterministic canonical form instead of one arbitrary spelling or order. Validate the equivalence or canonicalization independently; never change correct behavior merely to satisfy a representation-specific expected string."},
	{"bounded-combinatorial-search", "For combinatorial search, keep the worst-case state space explicit and generate assignments incrementally with early contradiction checks or domain-appropriate pruning instead of blindly enumerating every complete state. Do not claim a polynomial bound for exponential work. Define a task-compatible cancellation or resource limit when available, and benchmark adversarial unsatisfiable inputs by the dimension that grows the search space, not only by a fixed state space with more records."},
	{"language-evaluation-semantics", "For a programming-language evaluator, represent lexical environments and closures explicitly. Evaluate special forms with their own arity and evaluation rules instead of eager primitive dispatch; make recursive definitions observe the intended environment; return classified parse, unbound-name, arity, type, and arithmetic failures. Test lexical capture, recursion, untaken branches, malformed syntax, and wrong primitive operands independently."},
	{"automata-construction-semantics", "For a finite-automaton compiler, define the pattern grammar and precedence explicitly, build concatenation, alternation, repetition, and grouping without conflating syntax with literal input, and reject malformed patterns deterministically. Compute epsilon closure at the initial and every transition boundary; canonicalize each NFA-state subset before interning DFA states so equivalent subsets share one state. State whether matching consumes the whole input or searches within it. Test empty-language and empty-string distinctions, precedence, nested repetition, malformed syntax, dead transitions, and overlapping closures; use a trusted differential oracle where its semantics overlap, and measure pattern-driven state growth separately from input scanning."},
	{"persistent-state-history", "For persistent or versioned state, distinguish any internal empty root from externally visible version numbering: if the first update must produce version 1, do not expose an internal root as version 1. Define whether each update extends the latest version or an explicitly selected base, and whether branching is allowed. Never mutate storage reachable from an earlier version; verify cross-version isolation by changing the same key and adding a different key after a snapshot, then reading every affected historical version. Choose copying, structural sharing, a tree, or a log according to measured update, lookup, and retained-history growth rather than calling a mutable container immutable."},
}

// preventiveLessonPreflight is the deliberately narrow read side of run
// lessons. Observation-hypothesis is an untrusted tier in general, so merely
// having that kind never admits a row here. A statement is presented before
// planning only when it is byte-for-byte one of the instructions produced by
// a deterministic gate or tool-failure classifier in this binary.
//
// This distinction lets a mechanically observed mistake prevent its next
// occurrence without turning arbitrary failure prose or an agent explanation
// into authority. Unknown observations remain stored and quarantined.
type preventiveLessonPreflight struct {
	considered     int
	eligible       []storage.ProjectLesson
	presented      []storage.ProjectLesson
	refused        int
	quarantined    int
	deduplicated   int
	omittedByLimit int
	audit          []preventiveLessonAudit
}

// llmMemorySurface names the reason an LLM is receiving project memory. The
// policy is intentionally explicit: synthesis benefits from prior lessons,
// while a supposedly independent judge must not inherit the candidate's
// assumptions and correlated mistakes.
type llmMemorySurface string

const (
	memorySurfacePlanning       llmMemorySurface = "planning"
	memorySurfaceImplementation llmMemorySurface = "implementation"
	memorySurfaceRepair         llmMemorySurface = "repair"
	memorySurfaceRouting        llmMemorySurface = "routing"
	memorySurfaceIndependent    llmMemorySurface = "independent-verification"
)

type llmMemoryPolicy struct {
	Inject               bool
	PreserveIndependence bool
	Purpose              string
}

var llmMemoryPolicies = map[llmMemorySurface]llmMemoryPolicy{
	memorySurfacePlanning:       {Inject: true, Purpose: "intent, contract, decomposition, and cost-shape mistakes"},
	memorySurfaceImplementation: {Inject: true, Purpose: "construction constraints relevant to the requested program"},
	memorySurfaceRepair:         {Inject: true, Purpose: "lessons reranked against the active gate and repair instruction"},
	memorySurfaceRouting:        {Inject: false, Purpose: "routing consumes structured progress evidence, not advisory prose"},
	memorySurfaceIndependent:    {Inject: false, PreserveIndependence: true, Purpose: "keep oracle and reviewer errors independent from synthesis context"},
}

func llmMemoryPolicyEvidence() map[string]map[string]any {
	evidence := make(map[string]map[string]any, len(llmMemoryPolicies))
	for surface, policy := range llmMemoryPolicies {
		evidence[string(surface)] = map[string]any{
			"inject":                policy.Inject,
			"preserve_independence": policy.PreserveIndependence,
			"purpose":               policy.Purpose,
		}
	}
	return evidence
}

type preventiveLessonAudit struct {
	Revision string `json:"revision_id"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
}

// recordPreventiveLessonExposure binds presentation to the episode's
// write-once clean/exposed cohort. Presentation is not claimed as influence;
// it records only the fact that the run saw advisory preventive knowledge.
func (execution *AgentExecution) recordPreventiveLessonExposure(
	ctx context.Context,
	episode storage.Episode,
	flight preventiveLessonPreflight,
) bool {
	if execution == nil || execution.repositories == nil || episode.ID.IsZero() ||
		len(flight.presented) == 0 {
		return false
	}
	_, err := execution.repositories.RecordEpisodeAdvisoryExposure(ctx, episode.ID)
	return err == nil
}

func (execution *AgentExecution) loadPreventiveLessons(
	ctx context.Context,
	scope agentScope,
) preventiveLessonPreflight {
	var flight preventiveLessonPreflight
	if execution == nil || execution.repositories == nil || scope.projectID.IsZero() {
		return flight
	}
	lessons, err := execution.repositories.ListProjectLessons(ctx, scope.projectID, 64)
	if err != nil {
		return flight
	}
	flight.considered = len(lessons)
	trusted := preventiveLessonStatements()
	seen := map[string]bool{}
	var admitted []storage.ProjectLesson
	for _, lesson := range lessons {
		statement := strings.TrimSpace(lesson.Statement)
		if !trusted[statement] {
			flight.refused++
			flight.quarantined++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "quarantined",
				Reason: "text is not an exact deterministic classifier output",
			})
			execution.quarantineUnauditedLesson(ctx, lesson,
				"the lesson text is not an exact deterministic classifier output")
			continue
		}
		verified, reason := execution.lessonMatchesWorkflow(ctx, lesson)
		if !verified {
			flight.refused++
			flight.quarantined++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "quarantined", Reason: reason,
			})
			execution.quarantineUnauditedLesson(ctx, lesson, reason)
			continue
		}
		if seen[statement] {
			flight.refused++
			flight.deduplicated++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "deduplicated",
				Reason: "an evidence-backed lesson with identical text is already selected",
			})
			continue
		}
		seen[statement] = true
		admitted = append(admitted, lesson)
		origin, _, _, _ := preventiveLessonOrigin(statement)
		basis := "exact classifier text is supported by its persisted workflow log"
		if origin != "" && strings.HasPrefix(origin, "preseeded-coding-policy/") {
			basis = "exact versioned preseed text is bound to its manifest hash"
		}
		flight.audit = append(flight.audit, preventiveLessonAudit{
			Revision: lesson.Revision.String(), State: "admitted",
			Reason: basis,
		})
	}
	admitted = rankLessonsForRequirement(admitted, scope.requirement)
	flight.eligible = append([]storage.ProjectLesson(nil), admitted...)
	if len(admitted) > maximumLessonsInContext {
		omitted := admitted[maximumLessonsInContext:]
		flight.omittedByLimit = len(omitted)
		flight.refused += flight.omittedByLimit
		for _, lesson := range omitted {
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "context-limit-omission",
				Reason: "admitted but ranked below the bounded prompt context limit",
			})
		}
		admitted = admitted[:maximumLessonsInContext]
	}
	flight.presented = admitted
	return flight
}

func (execution *AgentExecution) lessonMatchesWorkflow(
	ctx context.Context, lesson storage.ProjectLesson,
) (bool, string) {
	kind, key, marker, ok := preventiveLessonOrigin(strings.TrimSpace(lesson.Statement))
	if !ok {
		return false, "no deterministic classifier owns this text"
	}
	if len(lesson.Evidence) == 0 {
		return false, "no supporting workflow evidence is linked to this memory revision"
	}
	wantType := kind + "/" + key
	for _, evidence := range lesson.Evidence {
		if evidence.EvidenceType != wantType || len(evidence.ContentHash) != 64 {
			continue
		}
		if kind == "preseeded-coding-policy" {
			if evidence.ContentHash == preseededLessonDigest(key, lesson.Statement) {
				return true, ""
			}
			continue
		}
		var matched bool
		var err error
		if kind == "pipeline-stage-refusal" {
			matched, err = execution.repositories.HasFailedPipelineStage(ctx, evidence.TaskID, key)
		} else {
			for _, candidate := range toolLessonMarkers(key, marker) {
				matched, err = execution.repositories.HasFailedToolResultContaining(ctx, evidence.TaskID, candidate)
				if err != nil || matched {
					break
				}
			}
		}
		if err == nil && matched {
			return true, ""
		}
	}
	return false, "linked evidence does not match the claimed failure in the persisted workflow log"
}

// toolLessonMarkers returns every refusal spelling normalized to one lesson
// key. Several patch refusals intentionally teach the same instruction; an
// audit must not reject evidence merely because map ownership happened to
// select a different spelling of that same deterministic classifier family.
func toolLessonMarkers(key, first string) []string {
	markers := make([]string, 0, 2)
	seen := map[string]bool{}
	if first != "" {
		markers = append(markers, first)
		seen[first] = true
	}
	for _, lesson := range toolFailureLessons {
		if lesson.key == key && !seen[lesson.marker] {
			markers = append(markers, lesson.marker)
			seen[lesson.marker] = true
		}
	}
	return markers
}

func preventiveLessonOrigin(statement string) (kind, key, marker string, ok bool) {
	for _, candidate := range preseededPreventiveLessons {
		if strings.TrimSpace(candidate.statement) == statement {
			return "preseeded-coding-policy", candidate.key,
				"preseeded-coding-policy/" + candidate.key, true
		}
	}
	for gate, candidate := range sharpLessons {
		if strings.TrimSpace(candidate) == statement {
			return "pipeline-stage-refusal", gate, "", true
		}
	}
	for _, candidate := range toolFailureLessons {
		if strings.TrimSpace(candidate.statement) == statement {
			return "agent-tool-refusal", candidate.key, candidate.marker, true
		}
	}
	return "", "", "", false
}

func (execution *AgentExecution) quarantineUnauditedLesson(
	ctx context.Context, lesson storage.ProjectLesson, reason string,
) {
	if execution == nil || execution.repositories == nil ||
		!lesson.Maturity.CanReachAuthority() {
		return
	}
	_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx,
		storage.TransitionMemoryArtifactMaturity{
			RevisionID: lesson.Revision, From: lesson.Maturity,
			To:             domain.MaturityStateQuarantined,
			ReasonKind:     storage.MemoryArtifactInvalidationReasonEvidenceAmbiguous,
			DetailRedacted: traceOneLine(reason, 512),
			IdempotencyKey: "automatic-workflow-memory-audit:" + lesson.Revision.String(),
		})
}

func preventiveLessonStatements() map[string]bool {
	statements := make(map[string]bool, len(sharpLessons)+len(toolFailureLessons)+len(preseededPreventiveLessons))
	for _, lesson := range preseededPreventiveLessons {
		statements[strings.TrimSpace(lesson.statement)] = true
	}
	for _, statement := range sharpLessons {
		statements[strings.TrimSpace(statement)] = true
	}
	for _, lesson := range toolFailureLessons {
		statements[strings.TrimSpace(lesson.statement)] = true
	}
	return statements
}

func (flight preventiveLessonPreflight) contextItems() []agentloop.RepositoryContextItem {
	items := flight.contextItemsForSurface(memorySurfaceImplementation, "")
	if len(items) == 1 {
		// Retain the historical generic path for callers that have not selected
		// an LLM surface. Production prompt construction always selects one.
		items[0].Path = "verified-preventive-constraints"
	}
	return items
}

// contextItemsForSurface selects memory at the point of use. In particular,
// repair rounds are not stuck with the four lessons selected for the original
// requirement: the failing gate and its exact instruction become the ranking
// query. The context path records the exposure surface in the normal prompt
// manifest, making later workflow audits able to distinguish planning advice
// from repair advice.
func (flight preventiveLessonPreflight) contextItemsForSurface(
	surface llmMemorySurface, focus string,
) []agentloop.RepositoryContextItem {
	policy, known := llmMemoryPolicies[surface]
	if !known || !policy.Inject {
		return nil
	}
	selected := flight.selectedForSurface(surface, focus)
	if len(selected) == 0 {
		return nil
	}
	var body strings.Builder
	fmt.Fprintf(&body, "Memory exposure surface: %s. Purpose: %s.\n", surface, policy.Purpose)
	body.WriteString("Preventive constraints learned from deterministic validation or tool refusals in earlier runs follow. Planning receives a bounded contract-level projection; implementation and repair receive the full construction rule. Current requirements and verification remain authoritative.\n\n")
	for _, lesson := range selected {
		statement := lesson.Statement
		if surface == memorySurfacePlanning {
			statement = planningLessonProjection(statement)
		}
		fmt.Fprintf(&body, "- %s (memory revision %s)\n", statement, lesson.Revision)
	}
	return []agentloop.RepositoryContextItem{
		agentContextItem("verified-preventive-constraints/"+string(surface), body.String()),
	}
}

func planningLessonProjection(statement string) string {
	_, key, _, ok := preventiveLessonOrigin(strings.TrimSpace(statement))
	if !ok {
		return statement
	}
	switch key {
	case "command-error-exit":
		return "A command's success output and its missing or malformed input failure status/channel are distinct observable boundaries; include both when the requested interface admits them."
	case "bounded-combinatorial-search":
		return "Constrained enumeration may have an exponential state space; preserve the exact constraints and the input dimension that governs search cost in the task contracts."
	case "command-capability-injection":
		return "Preserve only the input and output capabilities the requested command actually uses; do not invent a stream boundary for argv-only input."
	default:
		return statement
	}
}

func (flight preventiveLessonPreflight) selectedForSurface(
	surface llmMemorySurface, focus string,
) []storage.ProjectLesson {
	policy, known := llmMemoryPolicies[surface]
	if !known || !policy.Inject {
		return nil
	}
	selected := flight.eligible
	if len(selected) == 0 {
		selected = flight.presented
	}
	// Learned advisory observations require a contested gate before exposure.
	// Only the versioned mechanical bootstrap pack is eligible while planning
	// or constructing the clean first attempt.
	if surface == memorySurfacePlanning || surface == memorySurfaceImplementation {
		preseeded := make([]storage.ProjectLesson, 0, len(selected))
		for _, lesson := range selected {
			kind, _, _, ok := preventiveLessonOrigin(strings.TrimSpace(lesson.Statement))
			if ok && kind == "preseeded-coding-policy" {
				preseeded = append(preseeded, lesson)
			}
		}
		selected = preseeded
	}
	if strings.TrimSpace(focus) != "" {
		applicable := make([]storage.ProjectLesson, 0, len(selected))
		for _, lesson := range selected {
			if preventivePreseedApplicable(lesson, focus) {
				applicable = append(applicable, lesson)
			}
		}
		selected = applicable
	}
	if strings.TrimSpace(focus) != "" {
		selected = rankLessonsForRequirement(
			append([]storage.ProjectLesson(nil), selected...), focus)
	}
	if len(selected) > maximumLessonsInContext {
		selected = selected[:maximumLessonsInContext]
	}
	return selected
}

// preventivePreseedApplicable applies a coarse governed topic gate before
// fuzzy ranking. Word overlap is useful within a semantic family, but generic
// words such as first, value, or package let specialized advice displace a
// relevant lesson on unrelated work. Learned observations are not filtered
// here; only the versioned bootstrap keys have deterministic topic rules.
func preventivePreseedApplicable(lesson storage.ProjectLesson, focus string) bool {
	kind, key, _, ok := preventiveLessonOrigin(strings.TrimSpace(lesson.Statement))
	if !ok || kind != "preseeded-coding-policy" {
		return true
	}
	lower := strings.ToLower(focus)
	has := func(phrases ...string) bool {
		for _, phrase := range phrases {
			if strings.Contains(lower, phrase) {
				return true
			}
		}
		return false
	}
	switch key {
	case "multi-file-first-action":
		return has("multi-file", "multiple files", "more than one file", "package and command", "across packages", "real import", "cmd/", "internal/")
	case "command-error-exit":
		return has("command", "standard input", "standard output", "stdin", "stdout", "reader", "writer")
	case "command-capability-injection":
		// argv-only commands need an output boundary, not a fictional input
		// reader. Admit stream capability advice only when the task has a stream.
		return has("standard input", "standard output", "stdin", "stdout", "reader", "writer", "stream")
	case "checked-integer-arithmetic":
		return has("integer", "int64", "uint64", "rational", "fraction", "arithmetic", "overflow", "underflow", "sum", "total", "mean", "average", "aggregate", "accumulate", "coefficient", "floating point", "linear system", "linear equation", "fibonacci", "factorial", "mathematical sequence", "combinatorial count", "matrix exponentiation", "repeated squaring")
	case "protocol-preconditions":
		return has("protocol", "interface", "callback", "framework", "heap.", "implements")
	case "import-shadowing":
		return has("import", "compiler", "compile error", "undefined", "not used", "shadow", "package identifier")
	case "opaque-complexity":
		return has("complexity", "performance", "benchmark", "sorting", "sort.", "decoding", "decoder", "regular expression", "regexp", "hashing", "hot loop")
	case "capability-effects":
		return has("reader", "writer", "clock", "random", "filesystem", "network", "database", "capability", "stream")
	case "contract-scope":
		return has("contract", "obligation", "semantic", "atom", "reuse", "intent", "specification")
	case "independent-adversaries":
		return has("hostile", "adversarial", "security", "injection", "malformed", "invalid input", "schema", "collision")
	case "semantic-equivalence-tests":
		return has("equivalent", "equivalence", "alpha", "binder", "bound variable", "lambda calculus", "capture", "canonical", "unordered", "generated identifier", "fresh name")
	case "bounded-combinatorial-search":
		return has("constraint satisfaction", "satisfiability", "sat solver", "cnf", "dpll", "backtracking", "combinatorial search", "assignment", "state space", "arrangements", "placements", "no two", "pairwise constraint", "constrained space")
	case "language-evaluation-semantics":
		return has("lisp", "scheme", "interpreter", "language evaluator", "special form", "lambda", "lexical environment", "closure", "unbound name", "arity")
	case "automata-construction-semantics":
		return has("automaton", "automata", "nfa", "dfa", "subset construction", "thompson construction", "epsilon closure", "regular expression compiler", "compile a pattern")
	case "persistent-state-history":
		return has("persistent", "immutable map", "immutable state", "versioned", "earlier version", "historical version", "version history", "snapshot", "structural sharing")
	default:
		return true
	}
}

func (flight preventiveLessonPreflight) summary() string {
	return fmt.Sprintf("%d preventive lesson(s) considered, %d presented, %d quarantined, %d deduplicated, %d omitted by context limit",
		flight.considered, len(flight.presented), flight.quarantined,
		flight.deduplicated, flight.omittedByLimit)
}

func (flight preventiveLessonPreflight) evidence() map[string]any {
	return flight.evidenceWithPresented(flight.presented)
}

func (flight preventiveLessonPreflight) evidenceForSurface(
	surface llmMemorySurface, focus string,
) map[string]any {
	selected := flight.selectedForSurface(surface, focus)
	if surface == memorySurfacePlanning {
		selected = append([]storage.ProjectLesson(nil), selected...)
		for index := range selected {
			selected[index].Statement = planningLessonProjection(selected[index].Statement)
		}
	}
	evidence := flight.evidenceWithPresented(selected)
	evidence["selection_surface"] = string(surface)
	evidence["selection_focus_bytes"] = len(strings.TrimSpace(focus))
	return evidence
}

func (flight preventiveLessonPreflight) evidenceWithPresented(
	lessons []storage.ProjectLesson,
) map[string]any {
	presented := make([]map[string]string, 0, len(lessons))
	for _, lesson := range lessons {
		basis := "exact-deterministic-classifier-output"
		if kind, _, _, ok := preventiveLessonOrigin(strings.TrimSpace(lesson.Statement)); ok &&
			kind == "preseeded-coding-policy" {
			basis = "versioned-preseeded-coding-policy"
		}
		presented = append(presented, map[string]string{
			"revision_id": lesson.Revision.String(),
			"statement":   lesson.Statement,
			"basis":       basis,
		})
	}
	return map[string]any{
		"considered":               flight.considered,
		"presented":                presented,
		"refused_total":            flight.refused,
		"quarantined":              flight.quarantined,
		"deduplicated":             flight.deduplicated,
		"omitted_by_context_limit": flight.omittedByLimit,
		"audit":                    flight.audit,
	}
}

func preseededLessonDigest(key, statement string) string {
	digest := sha256.Sum256([]byte(preseededLessonPackVersion + "\x00" + key + "\x00" + strings.TrimSpace(statement)))
	return hex.EncodeToString(digest[:])
}

// ensurePreseededLessons materializes the versioned built-in pack in each
// project through the ordinary memory upsert/key-observation machinery. A
// changed formulation creates a new revision and invalidates the prior key;
// unchanged startup is a reconfirmation rather than a duplicate.
func (execution *AgentExecution) ensurePreseededLessons(
	ctx context.Context,
	scope agentScope,
) {
	if execution == nil || execution.repositories == nil || scope.projectID.IsZero() ||
		scope.repositoryID.IsZero() || scope.taskID.IsZero() {
		return
	}
	for _, lesson := range preseededPreventiveLessons {
		content, err := domain.NewObservationHypothesisContent(scope.repositoryID, lesson.statement)
		if err != nil {
			continue
		}
		evidenceType := "preseeded-coding-policy/" + lesson.key
		prior, priorFound, _ := execution.repositories.LatestProjectLessonKeyObservation(
			ctx, scope.projectID, evidenceType)
		outcome, err := execution.repositories.UpsertExtractedMemoryFact(ctx,
			storage.UpsertExtractedMemoryFact{
				ProjectID: scope.projectID,
				Content: domain.MemoryArtifactContent{
					Kind:                  domain.MemoryArtifactKindObservationHypothesis,
					ObservationHypothesis: &content,
				},
				DeterministicSeed: "preseeded:" + preseededLessonPackVersion + ":" + lesson.key,
				Evidence: &storage.UpsertExtractedMemoryFactEvidence{
					Source: domain.EvidenceSourceKindMechanicalRuleCheck,
					TaskID: scope.taskID, ContentHash: preseededLessonDigest(lesson.key, lesson.statement),
					EvidenceType:    evidenceType,
					SummaryRedacted: "versioned built-in coding-policy memory " + lesson.key,
				},
			})
		if err != nil {
			continue
		}
		action := "created"
		if priorFound {
			action = "reconfirmed"
			if prior.MemoryRevision != outcome.RevisionID {
				action = "reformulated"
				if previous, getErr := execution.repositories.GetMemoryArtifactRevision(
					ctx, prior.MemoryRevision); getErr == nil && previous.Maturity.CanReachAuthority() {
					_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx,
						storage.TransitionMemoryArtifactMaturity{
							RevisionID: prior.MemoryRevision, From: previous.Maturity,
							To:             domain.MaturityStateInvalidated,
							ReasonKind:     storage.MemoryArtifactInvalidationReasonBindingChanged,
							DetailRedacted: "the versioned preseeded coding-policy formulation changed",
							IdempotencyKey: "preseed-reformulation:" + evidenceType + ":" + prior.MemoryRevision.String(),
						})
				}
			}
		}
		statementDigest := sha256.Sum256([]byte(strings.TrimSpace(lesson.statement)))
		observationID, idErr := domain.NewEvidenceID()
		if idErr != nil {
			continue
		}
		_, _ = execution.repositories.RecordProjectLessonKeyObservation(ctx,
			storage.RecordProjectLessonKeyObservation{
				ID: observationID.String(), ProjectID: scope.projectID,
				LessonKey: evidenceType, MemoryRevision: outcome.RevisionID,
				ClassifierVersion: preseededLessonPackVersion,
				StatementHash:     hex.EncodeToString(statementDigest[:]), TaskID: scope.taskID,
				Action: action,
			})
	}
}

// recordRunLesson writes down what went wrong so a later run is told before it
// repeats it.
//
// This is the write half of the loop §31 describes, at the moment the run
// actually learns something: a gate refused the work and said why. It is
// recorded as an observation rather than a rule, with evidence strength fixed
// at none by the domain constructor, because one run failing one way is not
// yet a law about this project — it is a thing that happened, which is exactly
// what the observation tier is for.
//
// The evidence source is the automated validation run, not the agent. A gate
// failing is something the platform observed; the agent's own account of it
// would be self-report, which UpsertExtractedMemoryFact refuses outright and
// should.
//
// Failures here are swallowed. A run that could not write down its lesson has
// still done its work, and losing the lesson must not lose the run.
func (execution *AgentExecution) recordRunLesson(
	ctx context.Context,
	scope agentScope,
	gate string,
	because string,
	detail string,
	observedRung string,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	statement := lessonStatement(gate, because, detail)
	if statement == "" {
		return
	}
	// The seed is what makes the same lesson from two runs one fact rather than
	// two. It is the gate and the reason, not the detail, because the detail
	// carries file names and line numbers that differ between runs of the same
	// mistake.
	execution.storeLesson(ctx, scope,
		"run-lesson:"+gate+":"+strings.ToLower(strings.TrimSpace(because)),
		statement, "pipeline-stage-refusal/"+gate,
		gate+"\x00"+because+"\x00"+detail,
		traceOneLine(gate+": "+because, 512), observedRung)
}

// recordFrontierLessons preserves each mechanically classified category in a
// combined repair batch. The aggregate gate remains useful for routing, while
// the categories are the reusable knowledge a later run can act on.
func (execution *AgentExecution) recordFrontierLessons(
	ctx context.Context,
	scope agentScope,
	aggregateGate, because, detail string,
	facts map[string]any,
	observedRung string,
) {
	for _, category := range repairCategoryNames(facts) {
		if category == aggregateGate {
			continue
		}
		execution.recordRunLesson(ctx, scope, category, because, detail, observedRung)
	}
}

// recordToolLesson writes down a mistake a tool refused, as distinct from one a
// gate refused.
//
// Gates see a finished attempt; tools see the mistake as it is made, and some
// of the most repeated ones never reach a gate at all. Ladder rung 3 had two
// writes refused for wrapping Go source in markdown, a call left with the wrong
// number of arguments after a signature changed, and a use of strings with no
// import — four attempts spent on four things a sentence apiece would have
// prevented, none of which the gate vocabulary has a word for.
//
// Only recognised shapes are recorded. A lesson invented from arbitrary
// compiler output carries the file and line it happened at, so it never merges
// with the same mistake made elsewhere, and a lessons list that grows by one
// per failure is the context bloat that makes a run skip the section.
func (execution *AgentExecution) recordToolLesson(
	ctx context.Context,
	scope agentScope,
	output string,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	key, statement, recognised := toolLessonFor(output)
	if !recognised {
		return
	}
	// Tool refusals are mistakes of mechanics, not of capability; no rung is
	// recorded because a stronger model is not the remedy for them.
	execution.storeLesson(ctx, scope, "tool-lesson:"+key, statement,
		"agent-tool-refusal/"+key, output,
		traceOneLine("tool refusal: "+key, 512), "")
}

// toolLessonFor names the mistake behind a tool's output, if it is one this
// recognises.
func toolLessonFor(output string) (key, statement string, ok bool) {
	lower := strings.ToLower(output)
	for _, known := range toolFailureLessons {
		if strings.Contains(lower, known.marker) {
			return known.key, known.statement, true
		}
	}
	return "", "", false
}

// toolFailureLessons is the imperative behind each mistake a tool refuses.
//
// Ordered most specific first: a markdown-wrapped file also fails to compile,
// and telling a run to check its imports when what it actually did was paste a
// fenced block would send it looking in the wrong place.
var toolFailureLessons = []struct {
	marker    string
	key       string
	statement string
}{
	{"carries no context", "patch-context-drift",
		"Read the current complete target file immediately before patching it, " +
			"then copy exact surrounding lines into each hunk. Never invent line " +
			"numbers or submit a context-free patch."},
	{"does not match anything", "patch-context-drift",
		"Read the current complete target file immediately before patching it, " +
			"then copy exact surrounding lines into each hunk. Never invent line " +
			"numbers or submit a context-free patch."},
	{"does not parse as go", "unparsable-write",
		"Write a Go file's source exactly, with no prose, markdown fence, " +
			"diff marker or heading around it. The file is the file, not a " +
			"message about the file."},
	{"arguments in call to", "signature-drift",
		"When a function's signature changes, change every call to it in the " +
			"same edit. A caller left behind does not compile."},
	{"undefined:", "missing-import",
		"Add the import a new call needs in the same edit that introduces the " +
			"call, and remove one when its last use goes."},
	{"declared and not used", "unused-declaration",
		"Remove a variable in the same edit that removes its last use. Go " +
			"refuses to compile one that is left behind."},
}

// storeLesson records one statement as a project observation.
//
// It is recorded as an observation rather than a rule, with evidence strength
// fixed at none by the domain constructor, because one run failing one way is
// not yet a law about this project -- it is a thing that happened, which is
// exactly what the observation tier is for.
//
// The evidence source is the automated validation run, not the agent. A refusal
// is something the platform observed; the agent's own account of it would be
// self-report, which UpsertExtractedMemoryFact refuses outright and should.
func (execution *AgentExecution) storeLesson(
	ctx context.Context,
	scope agentScope,
	seed string,
	statement string,
	evidenceType string,
	evidenceText string,
	evidenceSummary string,
	observedRung string,
) {
	content, err := domain.NewObservationHypothesisContent(
		scope.repositoryID, statement)
	if err != nil {
		return
	}
	digest := sha256.Sum256([]byte(evidenceText))
	prior, priorFound, _ := execution.repositories.LatestProjectLessonKeyObservation(
		ctx, scope.projectID, evidenceType)
	outcome, upsertErr := execution.repositories.UpsertExtractedMemoryFact(ctx,
		storage.UpsertExtractedMemoryFact{
			ProjectID: scope.projectID,
			Content: domain.MemoryArtifactContent{
				Kind:                  domain.MemoryArtifactKindObservationHypothesis,
				ObservationHypothesis: &content,
			},
			DeterministicSeed: seed,
			Evidence: &storage.UpsertExtractedMemoryFactEvidence{
				Source:          domain.EvidenceSourceKindAutomatedValidationRun,
				TaskID:          scope.taskID,
				ContentHash:     hex.EncodeToString(digest[:]),
				EvidenceType:    evidenceType,
				SummaryRedacted: evidenceSummary,
			},
		})
	if upsertErr != nil {
		return
	}
	action := "created"
	if priorFound {
		action = "reconfirmed"
		if prior.MemoryRevision != outcome.RevisionID {
			action = "reformulated"
			if previous, previousErr := execution.repositories.GetMemoryArtifactRevision(
				ctx, prior.MemoryRevision); previousErr == nil && previous.Maturity.CanReachAuthority() {
				_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx,
					storage.TransitionMemoryArtifactMaturity{
						RevisionID: prior.MemoryRevision, From: previous.Maturity,
						To:             domain.MaturityStateInvalidated,
						ReasonKind:     storage.MemoryArtifactInvalidationReasonBindingChanged,
						DetailRedacted: "the stable preventive classifier key now carries a revised formulation",
						IdempotencyKey: "lesson-reformulation:" + evidenceType + ":" + prior.MemoryRevision.String(),
					})
			}
		}
	}
	statementDigest := sha256.Sum256([]byte(strings.TrimSpace(statement)))
	observationID, idErr := domain.NewEvidenceID()
	if idErr != nil {
		return
	}
	_, _ = execution.repositories.RecordProjectLessonKeyObservation(ctx,
		storage.RecordProjectLessonKeyObservation{
			ID: observationID.String(), ProjectID: scope.projectID,
			LessonKey: evidenceType, MemoryRevision: outcome.RevisionID,
			ClassifierVersion: preventiveLessonClassifierVersion,
			StatementHash:     hex.EncodeToString(statementDigest[:]), TaskID: scope.taskID,
			Action: action, ObservedRung: observedRung,
		})
}

// lessonStatement renders one failure as a single thing to do differently.
//
// Sharp and atomic, not a narration. "An earlier run was sent back at the
// assembly gate because it did not compile" tells the next run nothing it can
// act on; "Compile the package before reporting the work finished" does. One
// lesson is one instruction, so two lessons cannot half-overlap into a
// paragraph nobody reads.
//
// Known failure shapes get a written rule. Anything else stays in the durable
// workflow log but is not promoted into the small preventive-memory index.
func lessonStatement(gate, because, detail string) string {
	gate = strings.TrimSpace(gate)
	because = strings.TrimSpace(because)
	if gate == "" || because == "" {
		return ""
	}
	if rule, known := sharpLessons[gate]; known {
		return rule
	}
	// The workflow ledger already retains an unknown refusal for diagnosis.
	// Do not copy arbitrary prose into the deliberately small project-memory
	// index: reusable preventive guidance requires an explicit deterministic
	// classifier above.
	return ""
}

// sharpLessons is the imperative each gate's refusal actually means.
//
// Keyed by gate rather than by the failure text, because the text carries file
// names and line numbers that differ between runs of the same mistake, and a
// lesson that differs per run is a lesson that never merges and fills the
// context with restatements of one idea.
var sharpLessons = map[string]string{
	"observability": "Give each distinct failure class its own exit code at the process boundary by matching EXISTING sentinel errors or message prefixes; never reword a diagnostic while remapping codes, and update any test asserting an exact code or message in the same change. A failure message must name the operation and the provoking input, naming but never printing a declared secret.",
	"contracts":     "Declare primitive semantic facts for every produced core function in its source atom contract. Keep implementation agreement separate from task-intent soundness and completeness, and derive purity, retry, parallelism, and memoization instead of asserting them independently.",
	"assembly": "Build the package before reporting the work finished. A run " +
		"that does not compile has produced nothing.",
	"acceptance": "Reproduce the acceptance examples exactly, byte for byte, " +
		"including spacing and the final line. Fix the program, never the " +
		"example.",
	"integration-tests": "Run the tests again after the last edit. A suite " +
		"result from before a write describes code that no longer exists.",
	"completeness": "Give every function a doc comment starting with its own " +
		"name, and a test that calls it by name.",
	"atom-case-synthesis": "Test the empty input, the single-element input " +
		"and the repeated-element input, not only the ordinary one.",
	"adversarial-review": "Never discard an error. A function that ignores " +
		"what a call returns hides the failure it was meant to report.",
	"adversarial": "Bound and validate every externally supplied input before " +
		"acting on it: hostile input must produce an orderly refusal, never a " +
		"panic, a hang, or a sensitive value in the output.",
	"anti-patterns": "Do not swallow an error, shadow a name, keep " +
		"package-level mutable state, or leave a type assertion unchecked; " +
		"write the handling the pattern was hiding.",
	"arithmetic-safety": "Guard every arithmetic step whose inputs can " +
		"overflow, wrap, truncate, or divide by zero, and test the exact " +
		"boundary value that would break it.",
	"atom-documentation": "Give every verified atom its schema-v1 doc comment " +
		"— purpose, inputs, outputs, and algorithm — in the same change as the " +
		"atom, so a later run can find and reuse it instead of rebuilding it.",
	"failure-handling": "Propagate every operation error to the command boundary, " +
		"report it, exit nonzero, and test the failure path with an injected " +
		"failing dependency.",
	"path-coverage": "Treat an uncovered changed branch as an unverified claim: " +
		"add a discriminating test or retain a narrowly scoped proof that the " +
		"branch is unreachable.",
	"atom-mutation": "Strengthen tests around each surviving semantic mutation; " +
		"executing the line is insufficient when a deliberately wrong result " +
		"still passes. Kill mutants through observable behavior, never by reading " +
		"source text or asserting the implementation's exact token shape.",
	"atom-property-tests": "State behavior over a varied input set and assert the " +
		"invariant for every case; a list of examples is closure evidence, not a " +
		"general property proof.",
	"atom-fuzz": "Keep a bounded fuzz target at every decoding boundary and turn " +
		"each reproducible minimized input into a permanent regression case.",
	"global-invariants": "Preserve declared capability and purity boundaries in " +
		"the implementation and test the boundary independently of happy-path output.",
	"atom-optimization": "Move loop-invariant compilation, sorting, and lookup " +
		"preparation outside hot loops only when their inputs are invariant; preserve " +
		"ordering, duplicate, error, and output semantics.",
	"atom-complexity": "Benchmark each scalable core across numeric input sizes " +
		"with setup outside the timer and allocations reported; structural labels do " +
		"not substitute for measured growth.",
}

// rankLessonsForRequirement puts the lessons most likely to matter to this
// request first.
//
// The match is deliberately fuzzy and deliberately cheap: shared meaningful
// words between the lesson and the requirement. A run asked to parse JSON
// should be shown what went wrong the last time something parsed JSON here
// before it is shown a lesson about doc comments, and neither this nor any
// available index can do better than word overlap without a model call, which
// is not worth making to sort a list of eight.
//
// Recency breaks ties rather than driving the order. Newest-first alone put
// whatever failed most recently in front of a run it may have nothing to do
// with, and a list a run learns to skip is worse than no list, because it
// costs context on every attempt and teaches the run to ignore the section.
//
// Lessons that share no words are kept, at the back. Several are general
// enough to apply to anything -- build before you claim to be finished, never
// discard an error -- and dropping them for scoring zero would lose exactly
// the ones that are always true.
func rankLessonsForRequirement(
	lessons []storage.ProjectLesson, requirement string,
) []storage.ProjectLesson {
	wanted := meaningfulWords(requirement)
	if len(wanted) == 0 || len(lessons) < 2 {
		return lessons
	}
	type scored struct {
		lesson storage.ProjectLesson
		score  int
		order  int
	}
	ranked := make([]scored, 0, len(lessons))
	for index, lesson := range lessons {
		overlap := 0
		for word := range meaningfulWords(lesson.Statement) {
			if wanted[word] {
				overlap++
			}
		}
		ranked = append(ranked, scored{lesson: lesson, score: overlap, order: index})
	}
	sort.SliceStable(ranked, func(first, second int) bool {
		if ranked[first].score != ranked[second].score {
			return ranked[first].score > ranked[second].score
		}
		return ranked[first].order < ranked[second].order
	})
	out := make([]storage.ProjectLesson, 0, len(ranked))
	for _, item := range ranked {
		out = append(out, item.lesson)
	}
	return out
}

// meaningfulWords reduces text to the words worth matching on.
//
// Short words and the handful that appear in every requirement carry no
// signal, and counting them would score every lesson equally, which is the
// same as not ranking at all.
func meaningfulWords(text string) map[string]bool {
	skip := map[string]bool{
		"the": true, "and": true, "that": true, "this": true, "with": true,
		"from": true, "into": true, "for": true, "not": true, "its": true,
		"which": true, "when": true, "what": true, "each": true, "every": true,
		"than": true, "then": true, "them": true, "they": true, "have": true,
		"has": true, "was": true, "are": true, "one": true, "run": true,
		"code": true, "test": true, "tests": true, "write": true,
	}
	words := map[string]bool{}
	for _, raw := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		if len(raw) < 4 || skip[raw] {
			continue
		}
		words[raw] = true
		if concept := preventiveLessonConcept(raw); concept != "" {
			words[concept] = true
		}
	}
	return words
}

// preventiveLessonConcept supplies a deliberately small semantic bridge for
// vocabulary families whose ordinary inflections defeated literal overlap.
// It is not a general stemmer: each family corresponds to one governed policy
// whose retrieval failure has durable ladder evidence. Keeping the original
// word as well as the concept preserves precise matches and makes this an
// additive ranking signal rather than a replacement language model.
func preventiveLessonConcept(word string) string {
	switch word {
	case "sum", "sums", "summed", "summing",
		"total", "totals", "totaled", "totaling", "totalled", "totalling",
		"aggregate", "aggregates", "aggregated", "aggregating", "aggregation",
		"accumulate", "accumulates", "accumulated", "accumulating", "accumulation":
		return "integer-aggregation"
	case "mean", "means", "average", "averages", "averaged", "averaging":
		return "arithmetic-average"
	default:
		return ""
	}
}

// lessonRungHint builds the smart-escalation-bypass lookup: for a gate, the
// rung the latest recorded lesson observed that gate's failure class failing
// on, or empty when nothing is recorded. Cached per run — the answer only
// moves when this run itself records a new observation, and by then the
// bypass has already fired or been passed.
func (execution *AgentExecution) lessonRungHint(
	ctx context.Context, scope agentScope,
) func(gate string) string {
	cache := map[string]string{}
	return func(gate string) string {
		if hint, seen := cache[gate]; seen {
			return hint
		}
		hint := ""
		if execution != nil && execution.repositories != nil &&
			!scope.projectID.IsZero() {
			if observation, found, err := execution.repositories.LatestProjectLessonKeyObservation(
				ctx, scope.projectID, "pipeline-stage-refusal/"+gate,
			); err == nil && found {
				hint = observation.ObservedRung
			}
		}
		cache[gate] = hint
		return hint
	}
}
