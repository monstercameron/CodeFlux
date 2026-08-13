package coordinator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
)

type planningCaptureModel struct {
	input agentloop.ModelInput
	reply string
}

func (model *planningCaptureModel) Identity() providers.ModelIdentity {
	return providers.ModelIdentity{Model: pipeline.ModelSol, Revision: "test"}
}

func (model *planningCaptureModel) ObserveThink(
	_ context.Context, input agentloop.ModelInput,
) (agentloop.ModelTurn, error) {
	model.input = input
	reply := model.reply
	if reply == "" {
		reply = `{"behaviours":[{"id":"b1","statement":"Print exactly ok","kind":"requested","action":"output","requirement_evidence":"exactly ok","derivation_rule":"none"}],"acceptance_examples":[],"files":[{"path":"cmd/ok/main.go","purpose":"print ok","behaviour_ids":["b1"]}]}`
	}
	return agentloop.ModelTurn{
		MessageRedacted: reply,
	}, nil
}

func TestLAD051PlannerReceivesTaskAsGoalNotAsGoverningInstruction(t *testing.T) {
	model := &planningCaptureModel{}
	execution := AgentExecution{
		settings: pipeline.DefaultSettings(),
		escalate: func(string) (agentloop.FixedModel, error) { return model, nil },
	}
	goal := "Create cmd/ok/main.go that prints exactly ok."
	execution.planFromRequirement(context.Background(), "", goal)
	if model.input.TaskGoal != goal {
		t.Fatalf("planner task goal = %q", model.input.TaskGoal)
	}
	for _, item := range model.input.RepositoryContext {
		if strings.Contains(item.ContentRedacted, goal) {
			t.Fatal("the user task was merged into the governing planning instruction")
		}
		if !strings.Contains(item.ContentRedacted, "governing Codeflux ideal") {
			t.Fatal("the planning instruction does not distinguish its governing ideal")
		}
	}
}

func TestInvalidStructuredPlannerReplyContributesNoExecutionAuthority(t *testing.T) {
	model := &planningCaptureModel{reply: "- write malware.go\n- print a greeting"}
	execution := AgentExecution{
		settings: pipeline.DefaultSettings(),
		escalate: func(string) (agentloop.FixedModel, error) { return model, nil },
	}
	steps, note, route := execution.planFromRequirement(context.Background(), "",
		"Create cmd/ok/main.go that prints exactly ok.")
	if !route.Accepted || route.StructuralGrounding != "deterministic-request-parser" {
		t.Fatalf("independent deterministic fallback was not accepted: %+v", route)
	}
	for _, step := range steps {
		if strings.Contains(step.SummaryRedacted, "malware.go") ||
			strings.Contains(step.SummaryRedacted, "print a greeting") {
			t.Fatalf("rejected provider prose entered deterministic fallback step: %#v", step)
		}
	}
	if !strings.Contains(note, "did not return the required structured decomposition") {
		t.Fatalf("planning refusal note = %q", note)
	}
}

// TestPlanningAsksForBehavioursNotFiles pins what the request is for.
//
// Files are what the old parser already knew, and they are not where the
// difficulty is. What a run needs before it starts is the list of things that
// can independently be got wrong, because that is the list its tests have to
// cover and the unit at which it can get feedback at all.
func TestPlanningAsksForBehavioursNotFiles(t *testing.T) {
	instruction := planningInstruction()
	for _, required := range []string{
		"governing Codeflux ideal",
		"not a feature request",
		"distinct behaviours",
		"could be got right while another",
		"schema-requested JSON object",
		"observable success evidence",
		"dependency",
	} {
		if !strings.Contains(instruction, required) {
			t.Errorf("the planning request never says %q:\n%s",
				required, instruction)
		}
	}
}

func TestStructuredPlanningPromptContainsNoLegacyLineOnlyProtocol(t *testing.T) {
	instruction := planningInstruction()
	for _, forbidden := range []string{"one behaviour per line", "nothing else", "Do not number them"} {
		if strings.Contains(instruction, forbidden) {
			t.Errorf("structured planning retains incompatible %q protocol", forbidden)
		}
	}
}

func TestPlanningGroundingRejectsInventedLimitsAndErasedInvariants(t *testing.T) {
	requirement := "Count arrangements with no two pieces attacking.\n<<<ACCEPTANCE\nargs: 10\nexpected:\n724\n>>>"
	behaviours := []plannerBehaviour{{ID: "b1", Statement: "Count arrangements with no two pieces attacking", Kind: "requested", Action: "compute", RequirementEvidence: "Count arrangements with no two pieces attacking", DerivationRule: "none"}}
	acceptance := []plannerAcceptance{{Arguments: []string{"10"}, Expected: "724"}}
	files := []plannerFileGuidance{{Path: "main.go", Purpose: "Reject unsupported sizes", BehaviourIDs: []string{"b1"}}}
	if planningAnswerGrounded(requirement, behaviours, acceptance, files) {
		t.Fatal("an invented range in file ownership passed grounding")
	}
	files[0].Purpose = "Count the requested arrangements"
	if !planningAnswerGrounded(requirement, behaviours, acceptance, files) {
		t.Fatal("exact provenance, ownership, and acceptance pairing were rejected")
	}
	acceptance[0] = plannerAcceptance{Arguments: []string{"724"}, Expected: "10"}
	if planningAnswerGrounded(requirement, behaviours, acceptance, files) {
		t.Fatal("swapped acceptance input/output passed grounding")
	}
}

func TestDuplicateStructuredBehavioursDoNotPassAtomicity(t *testing.T) {
	answer := `{"behaviours":[{"id":"b1","statement":"Print the count","kind":"requested","action":"output","requirement_evidence":"print","derivation_rule":"none"},{"id":"b2","statement":"print the count","kind":"requested","action":"output","requirement_evidence":"print","derivation_rule":"none"}],"acceptance_examples":[],"files":[]}`
	if _, _, _, ok := decodedPlanningAnswerWithAcceptance(answer); ok {
		t.Fatal("case-insensitive duplicate behaviours passed decoding")
	}
}

func TestStructuredPlanRequiresDerivedCommandArgumentFailure(t *testing.T) {
	requirement := "Write a command-line program where integer N is its first command-line argument."
	base := []plannerBehaviour{{ID: "b1", Statement: "Read N from the first command-line argument", Kind: "requested", Action: "input", RequirementEvidence: "N is its first command-line argument", DerivationRule: "none"}}
	files := []plannerFileGuidance{{Path: "main.go", Purpose: "read N", BehaviourIDs: []string{"b1"}}}
	if planningAnswerGrounded(requirement, base, nil, files) {
		t.Fatal("an argv plan omitted the necessary missing/malformed boundary")
	}
	complete := append(base, plannerBehaviour{ID: "b2", Statement: "Reject a missing command-line argument or non-integer N with nonzero exit, a stderr diagnostic, and no successful stdout", Kind: "derived-boundary", Action: "failure", RequirementEvidence: "N is its first command-line argument", DerivationRule: "required-typed-argv-boundary-v1"})
	files[0].BehaviourIDs = []string{"b1", "b2"}
	if !planningAnswerGrounded(requirement, complete, nil, files) {
		t.Fatal("a grounded argv failure boundary was rejected")
	}
}

func TestDerivedBoundaryRuleMustBeCoordinatorApplicable(t *testing.T) {
	requirement := "Print a greeting to standard output."
	behaviours := []plannerBehaviour{
		{ID: "b1", Statement: "Print a greeting", Kind: "requested", Action: "output", RequirementEvidence: "Print a greeting", DerivationRule: "none"},
		{ID: "b2", Statement: "Reject missing input with nonzero exit, stderr, and no successful stdout", Kind: "derived-boundary", Action: "failure", RequirementEvidence: "Print a greeting", DerivationRule: "required-argv-boundary-v1"},
	}
	files := []plannerFileGuidance{{Path: "main.go", Purpose: "greeting", BehaviourIDs: []string{"b1", "b2"}}}
	if planningAnswerGrounded(requirement, behaviours, nil, files) {
		t.Fatal("a model-selected argv derivation acquired authority for a non-argv task")
	}
}

func TestExplicitTestFileMustHavePlannerOwnership(t *testing.T) {
	requirement := "Implement Print in main.go and verify it in main_test.go."
	behaviours := []plannerBehaviour{{ID: "b1", Statement: "Print output", Kind: "requested", Action: "output", RequirementEvidence: "Print", DerivationRule: "none"}}
	files := []plannerFileGuidance{{Path: "main.go", Purpose: "print", BehaviourIDs: []string{"b1"}}}
	if planningAnswerGrounded(requirement, behaviours, nil, files) {
		t.Fatal("an explicitly named test file was allowed to disappear from ownership")
	}
	files = append(files, plannerFileGuidance{Path: "main_test.go", Purpose: "verify print", BehaviourIDs: []string{"b1"}})
	if !planningAnswerGrounded(requirement, behaviours, nil, files) {
		t.Fatal("explicit source and test ownership were rejected")
	}
	steps := []agentloop.PlanStep{{
		ID: "edit-1", Kind: agentloop.StepKindPatch, State: agentloop.StepPending,
		ExpectedFiles: []string{"main_test.go"}, SummaryRedacted: "Write main_test.go",
	}}
	steps = attachPlannerFileGuidance(steps, files, behaviours)
	if !strings.Contains(steps[0].SummaryRedacted,
		"verify b1: exact requested contract: Print") {
		t.Fatalf("explicit test ownership was dropped downstream: %q", steps[0].SummaryRedacted)
	}
}

func TestStructuralGroundingRejectsUnrelatedBehaviour(t *testing.T) {
	if sharesGroundingTerm("Send network telemetry", "count non-attacking arrangements") {
		t.Fatal("unrelated behavior acquired authority from an arbitrary requirement quote")
	}
	if !sharesGroundingTerm("Count non-attacking arrangements", "counts the arrangements") {
		t.Fatal("directly grounded behavior was rejected")
	}
}

func TestBehaviourAtomicitySeparatesInputComputationOutputAndFailure(t *testing.T) {
	if behaviourIsAtomic("Count arrangements using N from the first command-line argument") {
		t.Fatal("input acquisition and computation were fused")
	}
	for _, statement := range []string{
		"Read N from the first command-line argument",
		"Count non-attacking arrangements",
		"Print only the count",
		"Reject missing input with nonzero exit, stderr, and no successful stdout",
	} {
		if !behaviourIsAtomic(statement) {
			t.Errorf("atomic statement rejected: %q", statement)
		}
	}
}

func TestStructuredActionMustMatchTheStatementBoundary(t *testing.T) {
	for _, test := range []struct {
		action, statement string
		want              bool
	}{
		{"input", "Read N from the first command-line argument", true},
		{"compute", "Read N and count arrangements", false},
		{"output", "Count arrangements and print the count", false},
		{"failure", "On missing or non-integer input, exit nonzero with stderr and no successful stdout", true},
		{"interface", "Read a request", false},
		{"invented", "Count arrangements", false},
	} {
		if got := behaviourMatchesAction(test.action, test.statement); got != test.want {
			t.Errorf("%s %q match = %t, want %t", test.action, test.statement, got, test.want)
		}
	}
}

func TestCommandArgumentBoundaryRespectsCardinalityAndType(t *testing.T) {
	cases := []struct {
		requirement string
		want        commandArgumentBoundary
	}{
		{"an optional command-line argument is a label", commandArgumentBoundary{}},
		{"accept zero or more command-line arguments", commandArgumentBoundary{}},
		{"a string is its first command-line argument", commandArgumentBoundary{required: true}},
		{"integer N is its first command-line argument", commandArgumentBoundary{required: true, typed: true}},
		{"a JSON value is its first command-line argument", commandArgumentBoundary{required: true, typed: true}},
		{"an optional JSON command-line argument may be supplied", commandArgumentBoundary{typed: true}},
		{"count arrangements on an N by N board from stdin", commandArgumentBoundary{}},
		{"Count N queens on an N by N board where N is its first command-line argument", commandArgumentBoundary{required: true, typed: true}},
	}
	for _, test := range cases {
		if got := commandArgumentBoundaryOf(test.requirement); got != test.want {
			t.Errorf("%q boundary = %+v, want %+v", test.requirement, got, test.want)
		}
	}
}

func TestOptionalTypedArgumentDerivesMalformedButNotMissingFailure(t *testing.T) {
	requirement := "Accept an optional JSON command-line argument and print its value."
	behaviours := []plannerBehaviour{
		{ID: "b1", Statement: "Accept an optional JSON command-line argument", Kind: "requested", Action: "input", RequirementEvidence: "optional JSON command-line argument", DerivationRule: "none"},
		{ID: "b2", Statement: "Reject malformed JSON with nonzero exit, stderr, and no successful stdout", Kind: "derived-boundary", Action: "failure", RequirementEvidence: "optional JSON command-line argument", DerivationRule: "typed-argv-malformed-v1"},
		{ID: "b3", Statement: "Print its value", Kind: "requested", Action: "output", RequirementEvidence: "print its value", DerivationRule: "none"},
	}
	files := []plannerFileGuidance{{Path: "main.go", Purpose: "optional JSON", BehaviourIDs: []string{"b1", "b2", "b3"}}}
	if !planningAnswerGrounded(requirement, behaviours, nil, files) {
		t.Fatal("optional typed input lost its malformed-present boundary")
	}
	behaviours[1].Statement = "Reject missing or malformed JSON with nonzero exit, stderr, and no successful stdout"
	if planningAnswerGrounded(requirement, behaviours, nil, files) {
		t.Fatal("optional input acquired an invented missing-input failure")
	}
}

func TestStructuredPlanRejectsDuplicateFilesAndUnownedBehaviours(t *testing.T) {
	duplicate := `{"behaviours":[{"id":"b1","statement":"Print output","kind":"requested","action":"output","requirement_evidence":"output","derivation_rule":"none"}],"acceptance_examples":[],"files":[{"path":"main.go","purpose":"print","behaviour_ids":["b1"]},{"path":"main.go","purpose":"telemetry","behaviour_ids":["b1"]}]}`
	if _, _, _, ok := decodedPlanningAnswerWithAcceptance(duplicate); ok {
		t.Fatal("duplicate file paths passed structured decoding")
	}
	requirement := "Print output."
	behaviours := []plannerBehaviour{{ID: "b1", Statement: "Print output", Kind: "requested", Action: "output", RequirementEvidence: "Print output", DerivationRule: "none"}}
	if planningAnswerGrounded(requirement, behaviours, nil,
		[]plannerFileGuidance{{Path: "main.go", Purpose: "entry point", BehaviourIDs: []string{"b9"}}}) {
		t.Fatal("unknown ownership ID passed grounding")
	}
}

// TestADecoratedAnswerIsStillAnAnswer keeps the parser forgiving about form.
func TestADecoratedAnswerIsStillAnAnswer(t *testing.T) {
	behaviours := parseBehaviours(
		"Behaviours:\n" +
			"1. Count the lines\n" +
			"- Count the words\n" +
			"  * Count the bytes\n" +
			"\n" +
			"2) Print the three counts on one line\n")
	want := []string{
		"Count the lines", "Count the words", "Count the bytes",
		"Print the three counts on one line",
	}
	if len(behaviours) != len(want) {
		t.Fatalf("read %d behaviour(s) %v, want %d", len(behaviours),
			behaviours, len(want))
	}
	for index, expected := range want {
		if behaviours[index] != expected {
			t.Errorf("behaviour %d read as %q, want %q",
				index+1, behaviours[index], expected)
		}
	}
}

// TestAParagraphIsNotOneBehaviour is the case that would quietly ruin a plan.
//
// A model that answers with prose has not decomposed anything. Taking the
// paragraph as a single behaviour would produce a plan claiming the work is
// one unit, which is exactly the claim that sends a run into the stall the
// decomposition rung exists to break.
func TestAParagraphIsNotOneBehaviour(t *testing.T) {
	paragraph := "The program should read every line of standard input and " +
		"then it needs to count the words on each of them while also keeping " +
		"a running total of the bytes it has seen so that at the end it can " +
		"print all three of those numbers together on a single line of output."
	if got := parseBehaviours(paragraph); len(got) != 0 {
		t.Errorf("a paragraph was read as %d behaviour(s): %v", len(got), got)
	}
}

// TestAnEmptyAnswerLeavesThePlanAlone keeps a bad planning round from costing
// the run.
//
// The parsed plan is the fallback rather than the error path: a provider
// hiccup during planning should cost a worse decomposition, not the work.
func TestAnEmptyAnswerLeavesThePlanAlone(t *testing.T) {
	if got := parseBehaviours(""); len(got) != 0 {
		t.Errorf("an empty answer produced %d behaviour(s)", len(got))
	}
	if got := parseBehaviours("\n\n  \n"); len(got) != 0 {
		t.Errorf("a blank answer produced %d behaviour(s)", len(got))
	}
}

// TestEveryStepCarriesTheWholeDecomposition is what the planning call buys.
//
// One step per file is unchanged, because a step is completed by one tool call
// and a step covering two files leaves the second write with nowhere to bind.
// What changes is that a run writing one file now knows what the others owe,
// which is the thing a per-file summary could never say.
func TestEveryStepCarriesTheWholeDecomposition(t *testing.T) {
	parsed := agentPlanSteps("",
		"Create cmd/bank/main.go and cmd/bank/account.go for a ledger.")
	behaviours := []string{
		"Deposit adds to the balance",
		"Withdraw refuses to overdraw",
		"Balance prints the current total",
	}
	steps := stepsForBehaviours("", behaviours, parsed)

	edits := 0
	for _, step := range steps {
		if step.Kind != agentloop.StepKindEdit {
			continue
		}
		edits++
		if len(step.ExpectedFiles) != 1 {
			t.Errorf("%s covers %d files, so one of its writes has nowhere to "+
				"bind", step.ID, len(step.ExpectedFiles))
		}
		for _, behaviour := range behaviours {
			if !strings.Contains(step.SummaryRedacted, behaviour) {
				t.Errorf("%s does not carry %q, so a run writing this file "+
					"cannot know what the others owe", step.ID, behaviour)
			}
		}
	}
	// Four, not two: the parser pairs every named source file with its test
	// file, because a run asked for a function and not for its test writes
	// neither. Planning does not change which files exist — that is a fact
	// about the request and the repository, not something to decide.
	if edits != 4 {
		t.Errorf("%d edit step(s) for two named files and their tests", edits)
	}
	// The verify step survives: without it nothing ever runs the tests.
	last := steps[len(steps)-1]
	if last.Kind != agentloop.StepKindTest {
		t.Errorf("the plan ends with a %s step rather than a test step",
			last.Kind)
	}
}

// TestAPlanWithNoFilesFallsBackRatherThanInventingPaths keeps the model out of
// a decision it cannot make correctly.
//
// Which files exist is a fact about the request and the repository. A model
// asked to invent paths produces a plan whose steps bind to nothing on disk.
func TestAPlanWithNoFilesFallsBackRatherThanInventingPaths(t *testing.T) {
	parsed := agentPlanSteps("", "Make it faster.")
	steps := stepsForBehaviours("", []string{"Be quicker"}, parsed)
	for _, step := range steps {
		for _, file := range step.ExpectedFiles {
			if !strings.Contains(
				strings.Join(fileNamesOf(parsed), " "), file,
			) {
				t.Errorf("planning invented the path %q", file)
			}
		}
	}
}

// fileNamesOf is every file a plan expects to write.
func fileNamesOf(steps []agentloop.PlanStep) []string {
	var files []string
	for _, step := range steps {
		files = append(files, step.ExpectedFiles...)
	}
	return files
}

// TestAPlanningAnswerIsReadFromItsSchema covers the structured path.
func TestAPlanningAnswerIsReadFromItsSchema(t *testing.T) {
	behaviours, _, ok := decodedBehaviours(
		`{"behaviours":[{"id":"b1","statement":"print the greeting","kind":"requested","action":"output","requirement_evidence":"greeting","derivation_rule":"none"},{"id":"b2","statement":"reject an empty name","kind":"derived-boundary","action":"failure","requirement_evidence":"name","derivation_rule":"required-argv-boundary-v1"}],"acceptance_examples":[],"files":[]}`)
	if !ok || len(behaviours) != 2 {
		t.Fatalf("a schema-shaped answer decoded to %v (ok=%t)", behaviours, ok)
	}
	if behaviours[0] != "print the greeting" {
		t.Errorf("the first behaviour reads %q", behaviours[0])
	}
}

func TestPlannerFilePurposeReachesSourceAndDerivedTest(t *testing.T) {
	answer := `{"behaviours":[{"id":"b1","statement":"maintain LRU recency","kind":"requested","action":"state","requirement_evidence":"LRU","derivation_rule":"none"}],"acceptance_examples":[],"files":[{"path":"main.go","purpose":"own lruCache, get, and put behavior","behaviour_ids":["b1"]}]}`
	behaviours, files, ok := decodedPlanningAnswer(answer)
	if !ok || len(files) != 1 {
		t.Fatalf("structured answer = %v, %v, %t", behaviours, files, ok)
	}
	layout := layoutFromPlanner(plannerFilePaths(files))
	if len(layout) != 2 || layout[0] != "main.go" || layout[1] != "main_test.go" {
		t.Fatalf("deterministic layout = %v", layout)
	}
	steps := stepsForBehaviours(t.TempDir(), behaviours,
		agentPlanStepsForFiles(t.TempDir(), "build it", layout))
	steps = attachPlannerFileGuidance(steps, files, []plannerBehaviour{{ID: "b1", Statement: "maintain LRU recency", Kind: "requested", Action: "state", RequirementEvidence: "maintain LRU recency", DerivationRule: "none"}})
	for _, step := range steps {
		if len(step.ExpectedFiles) != 1 {
			continue
		}
		if !strings.Contains(step.SummaryRedacted, "b1: exact requested contract: maintain LRU recency") {
			t.Errorf("%s lost its planner responsibility: %s",
				step.ExpectedFiles[0], step.SummaryRedacted)
		}
		if responsibility := plannedFileResponsibility(step.SummaryRedacted); strings.Contains(responsibility, "behaviours this program must have") ||
			!strings.Contains(responsibility, "b1: exact requested contract: maintain LRU recency") {
			t.Errorf("%s responsibility was not narrowed to its planner owner: %q",
				step.ExpectedFiles[0], responsibility)
		}
	}
}

func TestStructuredOwnershipIsNotCutAtTheFreeFormPurposeLimit(t *testing.T) {
	responsibility := strings.Repeat("owned-contract; ", 30) + "b4: final-output-contract"
	got := plannedFileResponsibility("Write main.go — " + fileResponsibilityMarker + responsibility)
	if !strings.Contains(got, "b4: final-output-contract") || len(got) <= 300 {
		t.Fatalf("structured responsibility was truncated to %d bytes", len(got))
	}
}

// TestAProseAnswerFallsBackToTheLineParser keeps a model that cannot honour a
// schema working, which is why the line parser stays.
func TestAProseAnswerFallsBackToTheLineParser(t *testing.T) {
	if _, _, ok := decodedBehaviours("- print the greeting\n- refuse an empty name"); ok {
		t.Error("prose was read as a schema answer")
	}
	if got := parseBehaviours("- print the greeting\n- refuse an empty name"); len(got) != 2 {
		t.Errorf("the fallback parser found %d behaviour(s), wanted 2", len(got))
	}
}

// TestTheBehaviourSchemaIsStrictAndClosed guards the two properties the
// Responses API requires of a strict schema, and which a schema permitting
// extra fields would lose: the model could answer a different question in them.
func TestTheBehaviourSchemaIsStrictAndClosed(t *testing.T) {
	schema := behaviourSchema()
	if !schema.Strict {
		t.Error("the planning schema is not strict, so it is a suggestion")
	}
	var decoded map[string]any
	if err := json.Unmarshal(schema.Schema, &decoded); err != nil {
		t.Fatalf("the planning schema is not valid JSON: %v", err)
	}
	if extra, ok := decoded["additionalProperties"].(bool); !ok || extra {
		t.Error("the planning schema permits properties nobody asked for")
	}
	// Every property is required, which is the Responses API's own rule for a
	// strict schema: it refuses one that leaves any property optional. "files"
	// is required and may be empty, which is how a request that already says
	// where the work goes is answered.
	required, ok := decoded["required"].([]any)
	if !ok {
		t.Fatalf("the planning schema requires %v", decoded["required"])
	}
	properties, ok := decoded["properties"].(map[string]any)
	if !ok {
		t.Fatal("the planning schema declares no properties")
	}
	if len(required) != len(properties) {
		t.Errorf("a strict schema must require every property it declares: "+
			"requires %v, declares %v", required, properties)
	}
	for name := range properties {
		found := false
		for _, entry := range required {
			if entry == name {
				found = true
			}
		}
		if !found {
			t.Errorf("%q is declared and not required, which the Responses "+
				"API refuses", name)
		}
	}
}

func TestTheBehaviourSchemaUsesTheProviderSupportedSubset(t *testing.T) {
	schema := string(behaviourSchema().Schema)
	if strings.Contains(schema, `"uniqueItems"`) {
		t.Fatal("strict structured outputs reject uniqueItems; duplicates belong to the decoder gate")
	}
	for _, bound := range []string{`"maxItems": 12`, `"maxItems": 6`, `"maxLength":200`} {
		if !strings.Contains(schema, bound) {
			t.Errorf("planning schema lost supported bound %s", bound)
		}
	}
}
