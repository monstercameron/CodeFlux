package coordinator

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// planFromRequirement decides how a request is broken into steps.
//
// Until this existed, planning was a regular expression: filenames were pulled
// out of the requirement, one edit step was emitted per file, and a verify step
// was added on the end. That plan is exactly as good as the requirement's
// phrasing. A request that named its files got a reasonable plan; one that
// described three behaviours in one file got a single step that said "write
// this file" and a run that had to hold all three in mind at once with no
// feedback until every one of them was right — which is precisely the shape
// that stalls, escalates, and ends up being decomposed four rungs later at
// several times the cost.
//
// So it is a model request now, and it is the one place a run spends the most
// up front on purpose. Planning is a handful of tokens that every later attempt
// is spent against: a decomposition that misses a behaviour is paid for on
// every rung, on every attempt, and no amount of effort further down recovers
// it. The rung it runs on does not climb, because there is nothing to climb
// from — it is at the top from the first request.
//
// The parsed plan is the fallback rather than the error path. A provider
// hiccup during planning should cost a worse decomposition, not the run.
func (execution *AgentExecution) planFromRequirement(
	ctx context.Context,
	worktree string,
	requirement string,
	additionalContext ...[]agentloop.RepositoryContextItem,
) ([]agentloop.PlanStep, string, planningRoute) {
	parsed := agentPlanSteps(worktree, requirement)
	route := choosePlanningRoute(execution.settings, requirement)
	route.Profile = selectedPlanningProfile()
	// THE DELIBERATE PATH, TAKEN FIRST. A project configured to plan
	// deterministically must not reach a provider at all -- reaching one and
	// discarding the answer would spend the money the profile exists to save,
	// and reaching one and using it would ignore the configuration.
	if route.Profile == planningProfileDeterministic {
		return parsed, "parsed from the request, which is how this project is " +
				"configured to plan", deterministicPlanningOutcome(
				route, planningFallbackChosen, "")
	}
	if execution.escalate == nil || route.Rung == "" {
		return parsed, "parsed from the request, because no planning model is " +
				"configured", deterministicPlanningOutcome(route,
				planningFallbackUnconfigured, "no planning model is configured for this project")
	}
	planner, err := execution.escalate(route.Rung)
	if err != nil {
		return parsed, "parsed from the request, because the planning model " +
				"could not be built: " + err.Error(), deterministicPlanningOutcome(route,
				planningFallbackUnavailable, "the planning model could not be built: "+err.Error())
	}
	contextItems := []agentloop.RepositoryContextItem{
		agentContextItem("planning-request", planningInstruction()),
	}
	for _, items := range additionalContext {
		contextItems = append(contextItems, items...)
	}
	turn, err := planner.ObserveThink(ctx, agentloop.ModelInput{
		TaskGoal:          strings.TrimSpace(requirement),
		RepositoryContext: contextItems,
		StructuredOutput:  behaviourSchema(),
	})
	if err != nil {
		return parsed, "parsed from the request, because the planning model " +
				"did not answer: " + err.Error(), deterministicPlanningOutcome(route,
				planningFallbackUnavailable, "the planning model did not answer: "+err.Error())
	}
	route.PromptProvenance = turn.PromptProvenance
	route.PlanningUsage = turn.Usage
	// Only the schema-constrained answer can become planning authority. The
	// legacy line parser remains available to deterministic request parsing and
	// old tests, but arbitrary provider prose never reaches execution.
	plannedBehaviours, acceptance, plannedFiles, structured := decodedPlanningAnswerWithAcceptance(turn.MessageRedacted)
	behaviours := plannerBehaviourStatements(plannedBehaviours)
	if !structured {
		return parsed, "parsed from the request, because the planning model did " +
				"not return the required structured decomposition", deterministicPlanningOutcome(
				route, planningFallbackUnusable,
				"the planning model did not return the required structured decomposition")
	}
	if len(behaviours) == 0 {
		return parsed, "parsed from the request, because the planning model " +
				"named no distinct behaviours", deterministicPlanningOutcome(
				route, planningFallbackUnusable,
				"the planning model named no distinct behaviours")
	}
	if structured && !planningAnswerGrounded(requirement, plannedBehaviours, acceptance, plannedFiles) {
		return parsed, "parsed from the request, because the planning model's " +
				"schema-valid answer did not preserve the task contracts", deterministicPlanningOutcome(
				route, planningFallbackUnusable,
				"the planning model's schema-valid answer did not preserve the task contracts")
	}
	if structured {
		route.SemanticCompleteness = "unknown-not-measured"
		route.TaskIntentConsistency = "unknown-not-measured"
		route.StructuralGrounding = "checked"
		route.Accepted = true
	}
	// The layout is the planner's only when the request did not give one.
	//
	// A path in the request is the person saying where the work goes, and it
	// outranks anything inferred; filesNamedIn already prefers it, so a request
	// that named files reaches here with those files and must keep them. What
	// is being replaced is the case where filesNamedIn had nothing to go on and
	// answered with a constant.
	layout := ""
	if requirementNamesNoFile(requirement) {
		if files := layoutFromPlanner(plannerFilePaths(plannedFiles)); len(files) > 0 {
			parsed = agentPlanStepsForFiles(worktree, requirement, files)
			layout = ", laid out in " + counted(len(files), "file")
		}
	}
	steps := stepsForBehaviours(worktree, behaviours, parsed)
	steps = attachPlannerFileGuidance(steps, plannedFiles, plannedBehaviours)
	return steps,
		"planned on " + route.Rung + ": " +
			counted(len(behaviours), "behaviour") + " named" + layout, route
}

const planningRoutingPolicyVersion = "planning-cost-risk-v1"

type planningRoute struct {
	Rung                  string
	ConfiguredRung        string
	PolicyVersion         string
	DifficultyScore       int
	Basis                 string
	SemanticCompleteness  string
	TaskIntentConsistency string
	StructuralGrounding   string
	PromptProvenance      agentloop.ModelPromptProvenance
	PlanningUsage         providers.Usage
	Accepted              bool
	// Profile is how this run intended to plan, read before anything is
	// attempted. Without it, a deterministic plan is unattributable: the same
	// three fields describe a project that plans cheaply on purpose and a
	// project whose planner is down. See planning_profile.go.
	Profile planningProfile
	// FallbackKind is why a deterministic plan is in use, and is never empty
	// when one is. "chosen" is a value rather than an absence precisely so the
	// two cases cannot be told apart by a missing field.
	FallbackKind planningFallbackKind
	// FallbackCause is the specific failure, in the words the failing path
	// used, so a degradation names which of the six causes it hit.
	FallbackCause string
	// RouteProfile is the ambiguity/state/control/I-O/resource/security/
	// architecture profile R38-ROUTE-001 derives for every route, scored or
	// fallback alike. See planning_route_profile.go.
	RouteProfile PlanningRouteProfile
}

// choosePlanningRoute spends planning capability in proportion to observable
// task shape. Protected work keeps the configured ceiling; a short routine
// request starts at the bottom instead of paying Sol-high merely because
// planning happens before generation.
func choosePlanningRoute(settings pipeline.Settings, requirement string) planningRoute {
	route := planningRoute{ConfiguredRung: settings.PlanningRung,
		PolicyVersion: planningRoutingPolicyVersion}
	route.RouteProfile = DerivePlanningRouteProfile(requirement)
	analysis, err := storage.AnalyzeTaskRequirement(requirement)
	if err != nil || len(settings.ModelLadder) == 0 {
		// R38-ROUTE-001: an unavailable structured analysis no longer floors
		// unconditionally at the configured ceiling (Sol-high by default).
		// The seven-dimension profile -- derived above from the raw text, so
		// it stays available on exactly this path -- still distinguishes a
		// requirement that carries an elevated signal (security or
		// architecture keywords) from one that is routine and merely failed
		// the analyzer's length or emptiness check. An empty ladder has no
		// bottom to start from, so that case alone keeps the ceiling.
		if len(settings.ModelLadder) == 0 || route.RouteProfile.RequiresElevatedRoute() {
			route.Rung, route.Basis = settings.PlanningRung, "analysis-unavailable"
			return route
		}
		route.Rung = settings.FirstRung()
		route.Basis = "analysis-unavailable+routine-low-risk-profile"
		return route
	}
	score := 0
	score += min(len(analysis.AcceptanceCriteria), 4)
	score += min(len(analysis.ExplicitFiles), 4)
	score += min(len(analysis.ExplicitSymbols), 4)
	score += 2 * min(len(analysis.ExplicitCommands), 3)
	score += semanticConstructionDifficulty(requirement)
	if len(requirement) > 2000 {
		score += 3
	}
	if len(requirement) > 8000 {
		score += 4
	}
	route.DifficultyScore = score
	index := 0
	switch analysis.RiskLevel {
	case domain.RiskLevelProtected:
		index = len(settings.ModelLadder) - 1
		route.Basis = "protected-risk"
	case domain.RiskLevelElevated:
		index = min(2, len(settings.ModelLadder)-1)
		route.Basis = "elevated-risk"
	default:
		switch {
		case score >= 8:
			index, route.Basis = min(2, len(settings.ModelLadder)-1), "broad-routine-shape"
		case score >= 4:
			index, route.Basis = min(1, len(settings.ModelLadder)-1), "moderate-routine-shape"
		default:
			route.Basis = "small-routine-shape"
		}
	}
	route.Rung = settings.ModelLadder[index]
	// A project may configure a lower planning ceiling. Adaptive routing never
	// silently spends above it.
	configured := -1
	for candidateIndex, rung := range settings.ModelLadder {
		if rung == settings.PlanningRung {
			configured = candidateIndex
			break
		}
	}
	if configured >= 0 && index > configured {
		route.Rung = settings.ModelLadder[configured]
		route.Basis += "+configured-ceiling"
	}
	return route
}

// implementationStartingRung carries the same task's governed planning floor
// into synthesis. Once the semantic analyzer establishes a rung in the
// ordinary ladder, implementation must not silently restart below it.
func implementationStartingRung(settings pipeline.Settings, route planningRoute) string {
	first := settings.FirstRung()
	for _, rung := range settings.ModelLadder {
		if rung == route.Rung {
			return rung
		}
	}
	return first
}

// semanticConstructionDifficulty accounts for compact requests whose byte and
// file counts hide substantial state-space. A handwritten grammar, codec, or
// canonicalizer can fit in one sentence and one file while still requiring
// recursive structure, boundary rules, and many correlated invariants. The
// score is category based so repeating synonyms cannot manufacture Sol spend.
func semanticConstructionDifficulty(requirement string) int {
	lower := strings.ToLower(requirement)
	categories := [][]string{
		{"handwritten parser", "recursive descent", "lexer", "tokenizer", "grammar"},
		{"canonical json", "canonicalize", "canonicalise", "canonical serialization", "canonical encoding"},
		{"without encoding/json", "without the standard parser", "without a parser library", "implement the parser"},
		{"state machine", "protocol implementation", "interpreter", "compiler", "bytecode"},
		{"lisp-like", "lisp interpreter", "scheme interpreter", "special forms", "language evaluator", "lexical environment"},
		{"lambda calculus", "term rewriting", "capture-avoiding", "capture avoiding", "alpha equivalence", "bound variable", "beta reduction"},
		{"exact rational", "linear system", "linear equation", "gaussian elimination", "without floating point", "no floating point"},
		{"constraint satisfaction", "boolean satisfiability", "sat solver", "conjunctive normal form", "cnf formula", "dpll", "backtracking search", "n queens", "n-queens", "non-attacking queens", "no two attacking", "row, column, or diagonal", "rows, columns, or diagonals", "pairwise row", "constrained space"},
		{"nondeterministic automaton", "deterministic automaton", "finite automaton", "subset construction", "thompson construction", "epsilon closure"},
		{"persistent immutable", "persistent data structure", "persistent map", "immutable map", "structural sharing", "earlier version", "historical version", "version snapshot", "snapshot isolation"},
	}
	score := 0
	for _, phrases := range categories {
		for _, phrase := range phrases {
			if strings.Contains(lower, phrase) {
				score += 4
				break
			}
		}
	}
	// Recognize the task shape even when the request does not use an algorithm
	// name. Counting/searching arrangements under pairwise constraints has the
	// same combinatorial planning risk whether it says queens, placements, or
	// some new domain noun.
	if constrainedArrangementShape(lower) {
		score = max(score, 4)
	}
	// Semantic shape alone starts at Terra. Sol still requires independent
	// breadth, explicit files/symbols/commands, elevated risk, or another
	// measured signal; a few technical nouns cannot buy it by themselves.
	return min(score, 4)
}

func constrainedArrangementShape(lower string) bool {
	hasEnumeration := containsAny(lower,
		"count the arrangements", "count arrangements", "number of arrangements",
		"count the placements", "count placements", "find all arrangements",
		"find all placements", "enumerate arrangements", "enumerate placements",
		"how many ways", "number of ways", "count assignments", "count schedules",
		"count colorings", "colorings", "count configurations", "cardinality of feasible",
		"count matchings", "feasible matchings", "count permutations", "subset packing")
	hasConstraint := containsAny(lower,
		"no two ", "pairwise ", "must not share", "cannot share",
		"without conflicts", "under constraints", "constrained space",
		" distinct ", "mutually exclusive", "disjoint resources",
		"different colors", "compatible with every", " feasible ", "packing")
	return hasEnumeration && hasConstraint
}

func containsAny(text string, values ...string) bool {
	for _, value := range values {
		if strings.Contains(text, value) {
			return true
		}
	}
	return false
}

// requirementNamesNoFile reports that the request left the layout open.
//
// Asked of the same extractor filesNamedIn consults, so the two cannot disagree
// about whether a request named a path. Two readers of one requirement drifting
// is how a plan came to name a file no step covered, and it is not worth
// repeating for this.
func requirementNamesNoFile(requirement string) bool {
	analysis, err := storage.AnalyzeTaskRequirement(requirement)
	return err != nil || len(analysis.ExplicitFiles) == 0
}

// planningInstruction asks for a decomposition and nothing else.
//
// It asks for behaviours rather than files because files are what the old
// parser already knew and are not where the difficulty is. What a run needs
// before it starts is the list of things that can independently be got wrong,
// since that is the list its tests have to cover and the unit at which it can
// get feedback.
func planningInstruction() string {
	var instruction strings.Builder
	instruction.WriteString(
		"Plan task_goal under the governing Codeflux ideal. The ideal defines " +
			"how the agent works; it is not a feature request and must not be " +
			"copied into the task's behaviours or files.\n\n")
	instruction.WriteString(
		"Break task_goal into the distinct behaviours it asks for. A " +
			"behaviour is distinct when it could be got right while another " +
			"is got wrong, and so needs its own observable test or check. Preserve " +
			"every explicitly named symbol, input, output, failure, invariant, and " +
			"acceptance example. Add no goals the task did not request.\n\n")
	instruction.WriteString(
		"For each behaviour, account for its normal result, important empty or " +
			"boundary input, malformed-input or dependency failure, and observable " +
			"output/error boundary when the task admits those cases. Do not list " +
			"tests, documentation, coverage, or pipeline stages as task behaviours; " +
			"use those cases to keep the behavioural decomposition complete.\n\n")
	instruction.WriteString(
		"Repository context may contain verified reusable atom candidates. They " +
			"are candidates, not additions to task_goal. When one implements an exact " +
			"requested behaviour, preserve its contract boundary in the decomposition " +
			"so implementation can use or adapt it and current verification can decide. " +
			"Ignore candidates that are not applicable; never invent a behaviour merely " +
			"because a candidate was shown.\n\n")
	instruction.WriteString(
		"Return the schema-requested JSON object only. Make each behaviour a " +
			"short imperative phrase naming what the program must do, not a file " +
			"or implementation step. Do not replace a stated rule with a label such " +
			"as valid, correct, or supported: spell out the observable rule. Never " +
			"invent a supported input range or maximum that task_goal does not state. " +
			"Give every behaviour a stable b1, b2, ... ID. Mark an explicit contract " +
			"requested; mark a logically necessary interface failure such as missing " +
			"or malformed required input derived-boundary. Use IDs consecutively in " +
			"array order. One behaviour contains one observable action: never combine " +
			"input acquisition, computation, output, or failure handling in one ID. " +
			"Classify that single boundary in action; state and interface cover tasks " +
			"that are not input/compute/output/failure operations. " +
			"Requested behaviours use derivation_rule none. A required free-form argv " +
			"input uses required-argv-boundary-v1 for its missing case; a required " +
			"typed argv input uses required-typed-argv-boundary-v1 for missing and " +
			"malformed cases. An optional typed argv input uses typed-argv-malformed-v1 " +
			"for malformed supplied input but does not reject absence. Zero-or-more " +
			"stdin with a required typed first record uses required-typed-stdin-boundary-v1 " +
			"for missing or malformed input. " +
			"opaque argv input derives neither. " +
			"A derived command failure must require nonzero exit, a concise stderr " +
			"diagnostic, and no successful stdout. For requirement_evidence, " +
			"copy the shortest exact task_goal span that grounds the entire behaviour. " +
			"If one evidence span cannot ground the whole statement, split it into " +
			"separate behaviours. In acceptance_examples, copy only explicit args:, " +
			"stdin:, expected:, and tags: fields: the ACCEPTANCE marker is not a tag, " +
			"and expected omits surrounding line breaks.\n\n")
	// The names the request uses are part of the request.
	//
	// The behaviours become the instruction a run works from — the plan step's
	// summary is the numbered list of them and nothing else — so a paraphrase
	// loses the one thing about a request that cannot be inferred. Rung 17 on
	// 2026-08-04 asks for a function called Totals and a struct called Entry;
	// the decomposition rendered those as "Aggregate amounts independently for
	// each name" and "Expose entries with a name and integer amount", and the
	// run built the right shape around a function it called Calculate. It
	// failed on the name alone, having got everything else: one package
	// reaching nothing outside itself, built, run, printing exactly what was
	// asked, surviving every hostile input.
	instruction.WriteString(
		"Where the request names something — a function, a type, a method, a " +
			"field, a flag — use that name in the behaviour, spelled exactly " +
			"as the request spells it. A name the request gives is a contract " +
			"with whoever calls it, and it is the one part of a request that " +
			"cannot be inferred from the description.\n\n")
	// The layout, because the alternative was a constant.
	//
	// Where the work goes was not anybody's decision: when the request named no
	// path, the plan was cmd/generated/main.go and its test whatever had been
	// asked for. A request whose point is that a command imports a package it
	// exports from was planned into one directory, and the run could not have
	// produced otherwise — the plan's files are the scope every write is checked
	// against, so a second package was unreachable rather than merely unplanned.
	instruction.WriteString(
		"Then say which files the work goes in, as module-relative paths " +
			"ending .go. Group it the way the request describes: code that one " +
			"part imports from another has to be in a package that part can " +
			"import, and a package cannot import a command. For every source " +
			"file give a short purpose naming only the behaviours and symbols it owns, " +
			"and list their exact behaviour IDs in behaviour_ids. Every behaviour ID " +
			"must have at least one file owner and no file may name an unknown ID. " +
			"Do not invent a _test.go path — a test file is added beside each source " +
			"deterministically — but preserve an exact _test.go path the task itself names. If the " +
			"request already says where the work goes, repeat those exact source " +
			"paths to record ownership and invent no others. Order the layout by dependency: reusable packages before their " +
			"importing commands. Before answering, verify that every task contract " +
			"maps to a behaviour and every behaviour has observable success " +
			"evidence. Preserve explicit examples in the acceptance_examples field " +
			"instead of turning them into new behaviours.\n")
	return instruction.String()
}

// parseBehaviours reads the answer back.
//
// It is deliberately forgiving about decoration and strict about length. A
// model that numbered its lines or added a heading has still answered; one
// that returned a paragraph has not, and treating a paragraph as one behaviour
// would produce a plan claiming the work is a single unit when nothing
// established that.
func parseBehaviours(answer string) []string {
	var behaviours []string
	for _, line := range strings.Split(answer, "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimLeft(line, "-*• \t")
		line = trimLeadingNumber(line)
		line = strings.TrimSpace(line)
		switch {
		case line == "":
			continue
		case strings.HasSuffix(line, ":"):
			// A heading, not a behaviour.
			continue
		case len(line) > 200:
			// Prose. A behaviour that takes two hundred characters to name is
			// more than one behaviour, and splitting it here would be guessing.
			continue
		}
		behaviours = append(behaviours, line)
		// A bound, because a plan with forty steps is not a plan. A request
		// that genuinely has forty behaviours needs to be several requests,
		// and the decomposition rung is where that gets said.
		if len(behaviours) >= 12 {
			break
		}
	}
	return behaviours
}

// trimLeadingNumber removes "1." or "1)" from the front of a line.
func trimLeadingNumber(line string) string {
	digits := 0
	for digits < len(line) && line[digits] >= '0' && line[digits] <= '9' {
		digits++
	}
	if digits == 0 || digits >= len(line) {
		return line
	}
	if line[digits] == '.' || line[digits] == ')' {
		return line[digits+1:]
	}
	return line
}

// stepsForBehaviours turns named behaviours into the steps a run executes.
//
// The files still come from the parser: which files exist is a fact about the
// request and the repository, and asking a model to invent paths would produce
// a plan whose steps cannot bind to anything on disk. What the model
// contributes is what each step is *for*, which is the part the parser could
// never know.
func stepsForBehaviours(
	worktree string,
	behaviours []string,
	parsed []agentloop.PlanStep,
) []agentloop.PlanStep {
	var files []string
	var verify agentloop.PlanStep
	for _, step := range parsed {
		if step.Kind == agentloop.StepKindTest {
			verify = step
			continue
		}
		files = append(files, step.ExpectedFiles...)
	}
	if len(files) == 0 {
		return parsed
	}
	steps := make([]agentloop.PlanStep, 0, len(files)+1)
	// One step per file still, because a step is completed by one tool call
	// and a step covering two files leaves the second write with nowhere to
	// bind. What changes is that every step now carries the whole
	// decomposition, so a run writing one file knows what the others owe.
	shared := "The behaviours this program must have, each of which needs its " +
		"own test:\n" + numbered(behaviours)
	for index, file := range files {
		kind := writeStepKindFor(worktree, file)
		step := agentloop.PlanStep{
			ID: "edit-" + itoaPlan(index+1), Kind: kind,
			State:           agentloop.StepPending,
			SummaryRedacted: "Write " + file + " — " + shared,
			MaterialEdit:    true, ValidationRequired: true,
			ExpectedFiles:   []string{file},
			CompletionTools: writeToolsFor(kind),
		}
		steps = append(steps, step)
	}
	if verify.ID != "" {
		return append(steps, verify)
	}
	return steps
}

// numbered renders the behaviours as a list a model can act on.
func numbered(behaviours []string) string {
	var list strings.Builder
	for index, behaviour := range behaviours {
		list.WriteString(itoaPlan(index + 1))
		list.WriteString(". ")
		list.WriteString(behaviour)
		list.WriteString("\n")
	}
	return strings.TrimRight(list.String(), "\n")
}

// itoaPlan renders a small positive number.
func itoaPlan(value int) string {
	if value < 10 {
		return string(rune('0' + value))
	}
	return string(rune('0'+value/10)) + string(rune('0'+value%10))
}

// behaviourSchema is the shape a planning answer must have.
//
// The former unstructured instruction asked for one behaviour per line and
// got numbered lines, bullet characters and headings often enough that
// parseBehaviours has a branch for each of them. Those branches are guesses
// about what a model meant, and the one that costs most is silent: a paragraph
// that survives the length check counts as a single behaviour, producing a plan
// that claims the work is one unit when nothing established that.
//
// A schema is not a stricter instruction. It is the difference between asking
// and constraining, and it is the reason the branches can eventually go.
//
// additionalProperties is false and every property is required, because the
// Responses API refuses a strict schema that leaves either open — and because
// a schema that permits extra fields permits the model to answer a different
// question in them.
func behaviourSchema() *providers.StructuredOutputRequirement {
	return &providers.StructuredOutputRequirement{
		Name: "decomposition",
		Description: "the distinct behaviours a request asks for, each one " +
			"something that could be got right while another is got wrong, and " +
			"the files they are written in",
		Strict: true,
		Schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "behaviours": {
      "type": "array",
      "minItems": 1,
	  "maxItems": 12,
      "items": {
		"type": "object",
		"properties": {
		  "id": {"type":"string","pattern":"^b[1-9][0-9]?$","maxLength":3},
		  "statement": {"type":"string","minLength":1,"maxLength":200},
		  "kind": {"type":"string","enum":["requested","derived-boundary"]},
		  "action": {"type":"string","enum":["input","compute","output","failure","state","interface"]},
		  "requirement_evidence": {"type":"string","minLength":1,"maxLength":300},
		  "derivation_rule": {"type":"string","enum":["none","required-argv-boundary-v1","required-typed-argv-boundary-v1","typed-argv-malformed-v1","required-typed-stdin-boundary-v1"]}
		},
		"required": ["id","statement","kind","action","requirement_evidence","derivation_rule"],
		"additionalProperties": false
      }
    },
	"acceptance_examples": {
	  "type": "array",
	  "maxItems": 12,
	  "items": {
		"type": "object",
		"properties": {
		  "arguments": {"type":"array","maxItems":32,"description":"the exact args: values in order; empty when args: is absent or empty","items":{"type":"string","maxLength":300}},
		  "stdin": {"type":"string","maxLength":4096,"description":"the exact decoded stdin: value; empty when absent"},
		  "expected": {"type":"string","minLength":1,"maxLength":4096,"description":"the exact expected output with surrounding line breaks removed; do not add a trailing newline"},
		  "tags": {"type":"string","maxLength":300,"description":"only the exact tags: value; empty when no tags: field exists—the ACCEPTANCE marker is not a tag"}
		},
		"required": ["arguments","stdin","expected","tags"],
		"additionalProperties": false
	  }
	},
    "files": {
      "type": "array",
	  "maxItems": 6,
      "items": {
        "type": "object",
        "properties": {
          "path": {
            "type": "string",
			"pattern": "^[A-Za-z0-9_./-]+[.]go$",
            "maxLength": 512,
			"description": "a module-relative path ending .go; a _test.go path is allowed only when task_goal explicitly names it"
          },
          "purpose": {
            "type": "string",
			"minLength": 1,
            "maxLength": 300,
            "description": "the requested behaviours and named symbols this source file owns"
		  },
		  "behaviour_ids": {
			"type": "array",
			"minItems": 1,
			"maxItems": 12,
			"items": {"type":"string","pattern":"^b[1-9][0-9]?$","maxLength":3}
          }
        },
		"required": ["path", "purpose", "behaviour_ids"],
        "additionalProperties": false
      }
    }
  },
  "required": ["behaviours", "acceptance_examples", "files"],
  "additionalProperties": false
}`),
	}
}

// decodedBehaviours reads a schema-constrained planning answer.
//
// Reported separately from the line parser rather than replacing it outright.
// Not every model configured here advertises structured output, and a run whose
// planner cannot honour a schema should get a worse decomposition rather than
// no plan — which is the same reasoning that makes the whole planning call a
// fallback rather than an error path.
type plannerFileGuidance struct {
	Path         string   `json:"path"`
	Purpose      string   `json:"purpose"`
	BehaviourIDs []string `json:"behaviour_ids"`
}

type plannerBehaviour struct {
	ID                  string `json:"id"`
	Statement           string `json:"statement"`
	Kind                string `json:"kind"`
	Action              string `json:"action"`
	RequirementEvidence string `json:"requirement_evidence"`
	DerivationRule      string `json:"derivation_rule"`
}

type plannerAcceptance struct {
	Arguments []string `json:"arguments"`
	Stdin     string   `json:"stdin"`
	Expected  string   `json:"expected"`
	Tags      string   `json:"tags"`
}

func decodedPlanningAnswer(answer string) ([]string, []plannerFileGuidance, bool) {
	behaviours, _, files, ok := decodedPlanningAnswerWithAcceptance(answer)
	return plannerBehaviourStatements(behaviours), files, ok
}

func decodedPlanningAnswerWithAcceptance(
	answer string,
) ([]plannerBehaviour, []plannerAcceptance, []plannerFileGuidance, bool) {
	var decoded struct {
		Behaviours         []plannerBehaviour    `json:"behaviours"`
		AcceptanceExamples []plannerAcceptance   `json:"acceptance_examples"`
		Files              []plannerFileGuidance `json:"files"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(answer)), &decoded); err != nil {
		return nil, nil, nil, false
	}
	seenIDs := map[string]bool{}
	seenStatements := map[string]bool{}
	for index, behaviour := range decoded.Behaviours {
		behaviour.ID = strings.TrimSpace(behaviour.ID)
		behaviour.Statement = strings.TrimSpace(behaviour.Statement)
		behaviour.Kind = strings.TrimSpace(behaviour.Kind)
		behaviour.Action = strings.TrimSpace(behaviour.Action)
		behaviour.RequirementEvidence = strings.TrimSpace(behaviour.RequirementEvidence)
		behaviour.DerivationRule = strings.TrimSpace(behaviour.DerivationRule)
		statementKey := strings.ToLower(behaviour.Statement)
		if behaviour.ID != "b"+itoaPlan(index+1) ||
			behaviour.Statement == "" || behaviour.RequirementEvidence == "" ||
			(behaviour.Kind != "requested" && behaviour.Kind != "derived-boundary") ||
			(behaviour.Kind == "requested" && behaviour.DerivationRule != "none") ||
			(behaviour.Kind == "derived-boundary" &&
				behaviour.DerivationRule != "required-argv-boundary-v1" &&
				behaviour.DerivationRule != "required-typed-argv-boundary-v1" &&
				behaviour.DerivationRule != "typed-argv-malformed-v1" &&
				behaviour.DerivationRule != "required-typed-stdin-boundary-v1") ||
			!behaviourMatchesAction(behaviour.Action, behaviour.Statement) ||
			seenIDs[behaviour.ID] || seenStatements[statementKey] {
			return nil, nil, nil, false
		}
		decoded.Behaviours[index] = behaviour
		seenIDs[behaviour.ID] = true
		seenStatements[statementKey] = true
	}
	seenPaths := map[string]bool{}
	seenAcceptance := map[string]bool{}
	for _, example := range decoded.AcceptanceExamples {
		encoded, _ := json.Marshal(example)
		if seenAcceptance[string(encoded)] {
			return nil, nil, nil, false
		}
		seenAcceptance[string(encoded)] = true
	}
	for index := range decoded.Files {
		decoded.Files[index].Path = strings.TrimSpace(decoded.Files[index].Path)
		decoded.Files[index].Purpose = boundedPlannerPurpose(decoded.Files[index].Purpose)
		pathKey := strings.ToLower(decoded.Files[index].Path)
		if _, valid := canonicalPlannedPath(decoded.Files[index].Path); !valid ||
			seenPaths[pathKey] || decoded.Files[index].Purpose == "" {
			return nil, nil, nil, false
		}
		seenOwned := map[string]bool{}
		for ownedIndex, id := range decoded.Files[index].BehaviourIDs {
			id = strings.TrimSpace(id)
			if !plannerBehaviourIDPattern.MatchString(id) || seenOwned[id] {
				return nil, nil, nil, false
			}
			seenOwned[id] = true
			decoded.Files[index].BehaviourIDs[ownedIndex] = id
		}
		seenPaths[pathKey] = true
	}
	return decoded.Behaviours, decoded.AcceptanceExamples, decoded.Files,
		len(decoded.Behaviours) > 0
}

var (
	plannerBehaviourIDPattern = regexp.MustCompile(`^b[1-9][0-9]?$`)
	planningWordPattern       = regexp.MustCompile(`[a-z0-9]+`)
)

func plannerBehaviourStatements(behaviours []plannerBehaviour) []string {
	statements := make([]string, 0, len(behaviours))
	for _, behaviour := range behaviours {
		statements = append(statements, behaviour.Statement)
	}
	return statements
}

func behaviourIsAtomic(statement string) bool {
	return inferredBehaviourActions(statement) <= 1
}

func behaviourMatchesAction(action, statement string) bool {
	action = strings.TrimSpace(action)
	if !slices.Contains([]string{"input", "compute", "output", "failure", "state", "interface"}, action) {
		return false
	}
	lower := strings.ToLower(strings.TrimSpace(statement))
	detected := behaviourActionSet(lower)
	for candidate := range detected {
		if candidate != action {
			return false
		}
	}
	// Operational actions must be visible in the statement. Failure statements
	// may express the boundary as missing/malformed + exit/stderr instead of an
	// imperative "reject" verb. State/interface nodes are intentionally typed
	// by their later phase schemas rather than guessed from English verbs.
	if action == "failure" && !detected[action] {
		return containsAny(lower, "missing", "malformed", "invalid", "non-integer") &&
			containsAny(lower, "nonzero", "error", "stderr", "fail")
	}
	if action == "state" || action == "interface" {
		return len(detected) == 0
	}
	return detected[action]
}

func inferredBehaviourActions(statement string) int {
	return len(behaviourActionSet(strings.ToLower(strings.TrimSpace(statement))))
}

func behaviourActionSet(lower string) map[string]bool {
	hasAction := func(verbs ...string) bool {
		for _, verb := range verbs {
			if strings.HasPrefix(lower, verb+" ") ||
				strings.Contains(lower, " and "+verb+" ") ||
				strings.Contains(lower, "; "+verb+" ") ||
				strings.Contains(lower, " then "+verb+" ") {
				return true
			}
		}
		return false
	}
	actions := map[string]bool{}
	if hasAction("read", "parse", "accept", "consume", "load") {
		actions["input"] = true
	}
	if strings.Contains(lower, "from the first command-line argument") {
		actions["input"] = true
	}
	if hasAction("count", "compute", "calculate", "solve", "transform", "enumerate", "select", "choose", "optimize", "maximise", "maximize") {
		actions["compute"] = true
	}
	if hasAction("print", "write", "render", "emit") {
		actions["output"] = true
	}
	if hasAction("reject", "fail", "return an error", "report an error") {
		actions["failure"] = true
	}
	return actions
}

// planningAnswerGrounded checks provenance, exact acceptance pairing, derived
// command boundaries, and behavior ownership. It deliberately does not claim
// general semantic completeness: that requires an independent semantic oracle,
// not lexical agreement with the source requirement.
func planningAnswerGrounded(
	requirement string,
	behaviours []plannerBehaviour,
	acceptance []plannerAcceptance,
	files []plannerFileGuidance,
) bool {
	lowerRequirement := strings.ToLower(requirement)
	if len(files) == 0 {
		return false
	}
	var projected []string
	behaviourIDs := map[string]bool{}
	owned := map[string]bool{}
	for _, behaviour := range behaviours {
		if !strings.Contains(lowerRequirement,
			strings.ToLower(behaviour.RequirementEvidence)) ||
			!sharesGroundingTerm(behaviour.Statement, behaviour.RequirementEvidence) ||
			!behaviourMatchesAction(behaviour.Action, behaviour.Statement) {
			return false
		}
		behaviourIDs[behaviour.ID] = true
		projected = append(projected, behaviour.Statement)
	}
	for _, file := range files {
		projected = append(projected, file.Purpose)
		seen := map[string]bool{}
		for _, id := range file.BehaviourIDs {
			if !behaviourIDs[id] || seen[id] {
				return false
			}
			seen[id] = true
			owned[id] = true
		}
	}
	if analysis, err := storage.AnalyzeTaskRequirement(requirement); err == nil &&
		len(analysis.ExplicitFiles) > 0 {
		guided := map[string]bool{}
		for _, file := range files {
			guided[file.Path] = true
		}
		for _, path := range analysis.ExplicitFiles {
			if strings.HasSuffix(path, ".go") && !guided[path] {
				return false
			}
		}
		for path := range guided {
			if !slices.Contains(analysis.ExplicitFiles, path) {
				return false
			}
		}
	}
	if len(files) > 0 {
		for id := range behaviourIDs {
			if !owned[id] {
				return false
			}
		}
	}
	lowerProjected := strings.ToLower(strings.Join(projected, "\n"))
	for _, invented := range []string{"unsupported", "maximum input", "maximum length", "maximum count", "max input", "limit of", "bounded to"} {
		if strings.Contains(lowerProjected, invented) &&
			!strings.Contains(lowerRequirement, invented) {
			return false
		}
	}
	boundary := commandArgumentBoundaryOf(lowerRequirement)
	applicableRules := applicablePlanningDerivationRules(boundary)
	stdinBoundary := strings.Contains(lowerRequirement, "standard input") && containsAny(lowerRequirement, "first line", "first record", "reads a ", "read a ")
	if stdinBoundary {
		applicableRules["required-typed-stdin-boundary-v1"] = true
	}
	usedRules := map[string]int{}
	for _, behaviour := range behaviours {
		switch behaviour.Kind {
		case "requested":
			if behaviour.DerivationRule != "none" {
				return false
			}
		case "derived-boundary":
			if !applicableRules[behaviour.DerivationRule] {
				return false
			}
			usedRules[behaviour.DerivationRule]++
			if usedRules[behaviour.DerivationRule] > 1 {
				return false
			}
		default:
			return false
		}
	}
	for rule := range applicableRules {
		if usedRules[rule] != 1 {
			return false
		}
	}
	if len(applicableRules) > 0 && !hasDerivedArgumentFailure(behaviours, boundary) {
		if !stdinBoundary || !hasDerivedStdinFailure(behaviours) {
			return false
		}
	}
	expected := parseAcceptanceExamples(requirement)
	if len(expected) != len(acceptance) {
		return false
	}
	for index, actual := range acceptance {
		wanted := expected[index]
		if !slices.Equal(actual.Arguments, wanted.Arguments) ||
			actual.Stdin != wanted.Stdin || actual.Expected != wanted.Expected ||
			actual.Tags != wanted.Tags {
			return false
		}
	}
	return true
}

func sharesGroundingTerm(statement, evidence string) bool {
	ignored := map[string]bool{
		"that": true, "this": true, "with": true, "from": true, "into": true,
		"only": true, "first": true, "where": true, "when": true, "must": true,
		"report": true, "failure": true, "program": true, "command": true,
	}
	evidenceTerms := map[string]bool{}
	for _, term := range planningWordPattern.FindAllString(strings.ToLower(evidence), -1) {
		if len(term) >= 3 && !ignored[term] {
			evidenceTerms[term] = true
		}
	}
	for _, term := range planningWordPattern.FindAllString(strings.ToLower(statement), -1) {
		if evidenceTerms[term] {
			return true
		}
	}
	return false
}

type planningInputDescriptor struct {
	Interface   string
	Cardinality string
	Domain      string
}

type commandArgumentBoundary struct{ required, typed bool }

func commandArgumentBoundaryOf(requirement string) commandArgumentBoundary {
	descriptor := planningInputDescriptorOf(requirement)
	if descriptor.Interface != "argv" || descriptor.Cardinality == "unspecified" {
		return commandArgumentBoundary{}
	}
	return commandArgumentBoundary{required: descriptor.Cardinality == "required-one",
		typed: descriptor.Domain != "opaque"}
}

func planningInputDescriptorOf(requirement string) planningInputDescriptor {
	lower := strings.ToLower(requirement)
	if !strings.Contains(lower, "command-line") || !strings.Contains(lower, "argument") {
		return planningInputDescriptor{}
	}
	descriptor := planningInputDescriptor{Interface: "argv", Domain: "opaque"}
	switch {
	case containsAny(lower, "zero or more command-line arguments", "command-line arguments are optional", "optional command-line argument") ||
		(strings.Contains(lower, "optional") && strings.Contains(lower, "command-line argument")):
		descriptor.Cardinality = "optional-or-many"
	case containsAny(lower, "first command-line argument", "required command-line argument", "one command-line argument"):
		descriptor.Cardinality = "required-one"
	default:
		descriptor.Cardinality = "unspecified"
	}
	switch {
	case containsAny(lower, "integer ", " integer", "numeric ", " numeric", "number argument"):
		descriptor.Domain = "integer"
	case numericDimensionArgument(lower):
		descriptor.Domain = "integer"
	case containsAny(lower, "json argument", "argument as json", "json value") ||
		(strings.Contains(lower, "json") && strings.Contains(lower, "command-line argument")):
		descriptor.Domain = "json"
	case containsAny(lower, "uuid argument", "argument is a uuid"):
		descriptor.Domain = "uuid"
	case containsAny(lower, "date argument", "argument is a date"):
		descriptor.Domain = "date"
	case containsAny(lower, "boolean argument", "argument is a boolean"):
		descriptor.Domain = "boolean"
	}
	return descriptor
}

func applicablePlanningDerivationRules(boundary commandArgumentBoundary) map[string]bool {
	rules := map[string]bool{}
	if !boundary.required && !boundary.typed {
		return rules
	}
	if !boundary.required && boundary.typed {
		rules["typed-argv-malformed-v1"] = true
		return rules
	}
	rule := "required-argv-boundary-v1"
	if boundary.typed {
		rule = "required-typed-argv-boundary-v1"
	}
	rules[rule] = true
	return rules
}

func hasDerivedArgumentFailure(behaviours []plannerBehaviour, boundary commandArgumentBoundary) bool {
	for _, behaviour := range behaviours {
		statement := strings.ToLower(behaviour.Statement)
		missing := strings.Contains(statement, "missing") ||
			strings.Contains(statement, "no argument")
		malformed := strings.Contains(statement, "malformed") ||
			strings.Contains(statement, "invalid") ||
			strings.Contains(statement, "non-integer") ||
			strings.Contains(statement, "not an integer")
		observable := strings.Contains(statement, "nonzero") &&
			strings.Contains(statement, "stderr") &&
			(strings.Contains(statement, "no successful stdout") ||
				strings.Contains(statement, "no success output"))
		rule := "required-argv-boundary-v1"
		if boundary.typed {
			rule = "required-typed-argv-boundary-v1"
		}
		if !boundary.required && boundary.typed {
			rule = "typed-argv-malformed-v1"
		}
		if !boundary.required && missing {
			continue
		}
		if behaviour.Kind == "derived-boundary" &&
			behaviour.DerivationRule == rule && (!boundary.required || missing) &&
			(!boundary.typed || malformed) && observable {
			return true
		}
	}
	return false
}

func hasDerivedStdinFailure(behaviours []plannerBehaviour) bool {
	for _, behaviour := range behaviours {
		statement := strings.ToLower(behaviour.Statement)
		if behaviour.Kind == "derived-boundary" && behaviour.DerivationRule == "required-typed-stdin-boundary-v1" &&
			containsAny(statement, "missing", "malformed", "invalid") && strings.Contains(statement, "nonzero") && strings.Contains(statement, "stderr") &&
			containsAny(statement, "no successful stdout", "no success output") {
			return true
		}
	}
	return false
}

var numericDimensionPattern = regexp.MustCompile(`\b([a-z][a-z0-9_]*)\s+by\s+([a-z][a-z0-9_]*)\b`)

func numericDimensionArgument(lower string) bool {
	if !containsAny(lower, "board", "grid", "matrix", "dimensions", "image") {
		return false
	}
	for _, match := range numericDimensionPattern.FindAllStringSubmatch(lower, -1) {
		if match[1] == match[2] &&
			strings.Contains(lower, match[1]+" is its first command-line argument") {
			return true
		}
	}
	return false
}

// decodedBehaviours remains the small compatibility seam used by callers that
// need only paths. The structured planner retains the richer responsibilities.
func decodedBehaviours(answer string) ([]string, []string, bool) {
	behaviours, files, ok := decodedPlanningAnswer(answer)
	return behaviours, plannerFilePaths(files), ok
}

func plannerFilePaths(files []plannerFileGuidance) []string {
	paths := make([]string, 0, len(files))
	for _, file := range files {
		paths = append(paths, file.Path)
	}
	return paths
}

func boundedPlannerPurpose(purpose string) string {
	const maximumPurposeBytes = 300
	purpose = strings.TrimSpace(purpose)
	if len(purpose) > maximumPurposeBytes {
		purpose = purpose[:maximumPurposeBytes]
	}
	return purpose
}

// attachPlannerFileGuidance carries architecture into generation without
// letting prose decide paths or packages. A derived test owns verification of
// the same responsibility as its source file.
func attachPlannerFileGuidance(
	steps []agentloop.PlanStep,
	files []plannerFileGuidance,
	behaviours []plannerBehaviour,
) []agentloop.PlanStep {
	statements := make(map[string]string, len(behaviours))
	for _, behaviour := range behaviours {
		var authority string
		if behaviour.Kind == "requested" {
			authority = "exact requested contract: " + behaviour.RequirementEvidence
		} else {
			authority = behaviour.DerivationRule + ": " + behaviour.Statement
		}
		statements[behaviour.ID] = authority
	}
	guidance := make(map[string]string, len(files)*2)
	for _, file := range files {
		path, ok := canonicalPlannedPath(file.Path)
		if !ok {
			continue
		}
		purpose := boundedPlannerPurpose(file.Purpose)
		if purpose == "" {
			continue
		}
		owned := make([]string, 0, len(file.BehaviourIDs))
		for _, id := range file.BehaviourIDs {
			if statement := statements[id]; statement != "" {
				owned = append(owned, id+": "+statement)
			}
		}
		// Only declared behavior IDs and their exact statements become write
		// authority. Free-form purpose helps choose a package but cannot smuggle
		// an undeclared feature into an execution step.
		responsibility := strings.Join(owned, "; ")
		if responsibility == "" {
			responsibility = purpose
		}
		if strings.HasSuffix(path, "_test.go") {
			guidance[path] = "verify " + responsibility
			continue
		}
		guidance[path] = responsibility
		guidance[strings.TrimSuffix(path, ".go")+"_test.go"] =
			"verify " + responsibility
	}
	for index := range steps {
		if len(steps[index].ExpectedFiles) != 1 {
			continue
		}
		if purpose := guidance[steps[index].ExpectedFiles[0]]; purpose != "" {
			steps[index].SummaryRedacted = "Write " + steps[index].ExpectedFiles[0] +
				" — " + fileResponsibilityMarker + purpose
		}
	}
	return steps
}

// maximumPlannedFiles bounds a layout.
//
// Six source files and their tests is already a larger program than any single
// request here describes, and a plan with thirty steps is not a plan: every one
// of them has to be written, tested and documented inside one attempt budget.
const maximumPlannedFiles = 12

// layoutFromPlanner turns the files a planner named into a plan's file list, or
// returns nothing when what it named cannot be used.
//
// The layout is asked for only when the request names no path, and it is asked
// for because the fallback was a constant: cmd/generated/main.go and its test,
// whatever was requested. A request whose whole point is that a command imports
// a package it exports from — rung 16 — was planned into one directory, and
// then every gate judged the plan and passed, because the gates check the plan
// and the plan was already wrong. Nothing downstream could have caught it: the
// loop refuses writes outside the plan's files, so a second package was not
// merely unplanned, it was unreachable.
//
// Validated hard and discarded whole. A layout is not a suggestion the run can
// partly follow — the plan's file list is the scope every write is checked
// against — so a list with one unusable path in it is not repaired here, where
// repairing means inventing the path the planner did not give. It falls back to
// the pair, which is a worse layout and a working run, and that is the same
// trade planFromRequirement already makes when the planner does not answer.
func layoutFromPlanner(named []string) []string {
	files := make([]string, 0, len(named)*2)
	seen := map[string]bool{}
	command := false
	for _, raw := range named {
		path, ok := canonicalPlannedPath(raw)
		if !ok {
			return nil
		}
		// Tests are coordinator-owned projections of source responsibility.
		// Ignore a redundant planner test path instead of allowing it to become
		// an independently planned file with no implementation owner.
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		if seen[path] {
			continue
		}
		seen[path] = true
		files = append(files, path)
		// A test file names no package of its own and cannot hold the program,
		// so it settles nothing about whether there is something to run.
		if !strings.HasSuffix(path, "_test.go") && isCommandPath(path) {
			command = true
		}
	}
	// Nothing to run is not a layout. Every request here asks for a program
	// that is built and executed, and the ladder runs the binary; a plan of
	// libraries would satisfy its own steps and produce nothing to invoke.
	if !command {
		return nil
	}
	// A test beside every source file, added rather than demanded: the gates
	// ask each function for a direct test, and a run asked for one with nowhere
	// to write it is refused for the plan's omission rather than its own.
	for _, path := range slices.Clone(files) {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		test := strings.TrimSuffix(path, ".go") + "_test.go"
		if seen[test] {
			continue
		}
		seen[test] = true
		files = append(files, test)
	}
	if len(files) > maximumPlannedFiles {
		return nil
	}
	return files
}

// canonicalPlannedPath accepts a module-relative Go source path and refuses
// anything else.
//
// canonicalRelativePath is the loop's own rule, shared rather than restated so
// a path this accepts cannot be one the plan validator later refuses. What is
// added here is that it must be Go source: the plan's files are what the write
// tools are scoped to, and a run cannot be asked to write a behaviour into a
// README.
func canonicalPlannedPath(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasSuffix(trimmed, ".go") {
		return "", false
	}
	return agentloop.CanonicalPlanPath(trimmed)
}

// isCommandPath reports whether a path is somewhere a main package lives.
//
// By convention rather than by parsing, because at planning time the file does
// not exist and there is no package clause to read. Both shapes the ladder's
// requirements produce are covered: a cmd/ directory, and a main.go at the
// module root.
func isCommandPath(path string) bool {
	return strings.HasPrefix(path, "cmd/") || path == "main.go"
}
