package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// scriptedEngineModel answers with a fixed sequence of turns.
//
// The engine is what is under test here, not the model. Calling a real
// provider would make this slow, cost money on every run, and turn a
// deterministic check of the machinery into a sample of one model's mood.
// Every turn it returns is shaped exactly like a real one — an identity, a
// request identity, known usage, and an exact cost — because the loop refuses
// turns carrying less, and a fixture that skipped them would prove nothing.
type scriptedEngineModel struct {
	turns    []func(agentloop.ModelInput) agentloop.ModelTurn
	round    int
	identity providers.ModelIdentity
	effort   string
}

func (model *scriptedEngineModel) Identity() providers.ModelIdentity {
	if model.identity.Model != "" {
		return model.identity
	}
	return providers.ModelIdentity{
		Provider: providers.ProviderIdentity{
			Adapter: "scripted", AdapterVersion: "1",
			Provider: "scripted", ProviderVersion: "1",
		},
		Model: "scripted", Revision: "scripted",
	}
}

func (model *scriptedEngineModel) PreparePrompt(input agentloop.ModelInput) (agentloop.PreparedModelPrompt, error) {
	schema := ""
	if input.StructuredOutput != nil {
		schema = string(input.StructuredOutput.Schema)
	}
	return agentloop.PreparedModelPrompt{ProviderPromptRedacted: input.TaskGoal, ReplayPromptRedacted: input.TaskGoal, SchemaRedactedJSON: schema}, nil
}

func (model *scriptedEngineModel) ObserveThink(
	_ context.Context, input agentloop.ModelInput,
) (agentloop.ModelTurn, error) {
	// THE FRONTIER REVIEW IS ANSWERED HERE, NOT FROM THE SCRIPT.
	//
	// Every accepted planning frontier is now independently reviewed inside the
	// run, so a review call lands between two phase calls. A positional script
	// would hand it the next phase's reply and hand the next phase the one
	// after that, desynchronising every scripted cascade test at once — which
	// is exactly what happened, and it surfaced as "record planning phase
	// response: evidence is invalid" several turns later.
	//
	// It clears, because these fixtures exist to exercise the cascade's
	// sequencing rather than its review judgement; adaptive_planning_review_test.go
	// is where the review's own verdict logic is pinned. It is still counted in
	// model.round, because it is a real provider call and a test asserting how
	// many the cascade makes should see it.
	// EVERY MACHINERY CALL IS ANSWERED OFF-SCRIPT, NOT ONLY THE REVIEWS.
	//
	// Configuring an escalator so stage 65 has a reviewer also switches on
	// every other feature that reads execution.escalate as "a model can be
	// built": structured contract authoring, data-model authoring and
	// doc-comment authoring each make their own call. A positional script
	// hands the first of those the turn meant for the implementation, and the
	// run then spends its whole attempt budget failing to compile code it
	// never wrote — measured on AUDIT009f1, which fell from failing at 72s on
	// the stage-65 gap to dying at 13s in recovery-required after ten such
	// attempts.
	//
	// What separates a machinery call from an implementation turn is that
	// machinery asks for a structured answer against a schema and the script
	// never does: its turns are tool calls. So a structured request consumes
	// no turn. The specific ones this fixture knows how to satisfy are
	// answered properly below; anything else gets an empty object, which every
	// caller already treats as "the model returned nothing usable" and
	// degrades honestly on, exactly as it does today with no escalator at all.
	if input.StructuredOutput != nil && !scriptedReviewRequest(input) &&
		!scriptedPlanningRequest(input) {
		message := "{}"
		if scriptedIndependentReviewRequest(input) {
			// Stage 65 runs a real round through the product's own driver. The
			// scripted critic finds nothing to refute, which is the honest
			// answer for a fixture whose program is correct by construction.
			message = `{"resolved":[],"raised":[]}`
		}
		// model.round is not advanced. It is both the positional index into
		// the script and the count of calls made, and for a machinery call
		// those two want opposite things: advancing it hands the next
		// implementation attempt the turn after the one it was owed, which is
		// how attempt 1 came to request direction instead of writing the file
		// it had been scripted to write.
		return model.stampPrompt(model.stamp(agentloop.ModelTurn{
			MessageRedacted: message,
		}), input), nil
	}
	if scriptedReviewRequest(input) {
		model.round++
		return model.stampPrompt(model.stamp(agentloop.ModelTurn{
			MessageRedacted: `{"verdict":"cleared","report":"The scripted ` +
				`reviewer found nothing to refute.","findings":[]}`,
		}), input), nil
	}
	if model.round >= len(model.turns) {
		turn := model.stamp(agentloop.ModelTurn{
			Completion: agentloop.CompletionImplementationComplete,
		})
		return model.stampPrompt(turn, input), nil
	}
	turn := model.turns[model.round](input)
	model.round++
	return model.stampPrompt(model.stamp(turn), input), nil
}

func (model *scriptedEngineModel) stampPrompt(turn agentloop.ModelTurn, input agentloop.ModelInput) agentloop.ModelTurn {
	prepared, _ := model.PreparePrompt(input)
	turn.PromptEvidence.ProviderPromptRedacted = prepared.ProviderPromptRedacted
	turn.PromptEvidence.ReplayPromptRedacted = prepared.ReplayPromptRedacted
	turn.PromptEvidence.SchemaRedactedJSON = prepared.SchemaRedactedJSON
	effort := model.effort
	if effort == "" {
		effort = pipeline.EffortLow
	}
	turn.PromptProvenance = agentloop.ModelPromptProvenance{
		ProviderPromptSHA256: textSHA(prepared.ProviderPromptRedacted), ReplayPromptSHA256: textSHA(prepared.ReplayPromptRedacted),
		SchemaSHA256: textSHA(prepared.SchemaRedactedJSON), ReplySHA256: textSHA(turn.PromptEvidence.ReplyRedacted),
		Source: "provider", Effort: effort,
	}
	return turn
}

// stamp adds the accounting every turn must carry.
func (model *scriptedEngineModel) stamp(turn agentloop.ModelTurn) agentloop.ModelTurn {
	requestID, _ := domain.NewModelRequestID()
	turn.ModelRequestID = requestID
	turn.Model = model.Identity()
	turn.Usage = providers.Usage{
		Known: true, Source: providers.UsageSourceProvider,
		InputTokens: 100, OutputTokens: 20,
	}
	amount, _ := providers.NewExactAmount("USD", 1, 1000)
	turn.Cost = amount
	if turn.PromptEvidence.ReplyRedacted == "" {
		turn.PromptEvidence.ReplyRedacted = turn.MessageRedacted
	}
	if turn.PromptEvidence.ProviderEventRedacted == "" {
		turn.PromptEvidence.ProviderEventRedacted = `{"type":"scripted-response"}`
	}
	return turn
}

// writeFile is one scripted turn that edits a file.
func writeFile(path, content string) func(agentloop.ModelInput) agentloop.ModelTurn {
	return func(input agentloop.ModelInput) agentloop.ModelTurn {
		arguments, _ := json.Marshal(map[string]string{
			"path": path, "content": content,
		})
		callID, _ := domain.NewEventID()
		return agentloop.ModelTurn{ToolCalls: []agentloop.ModelToolCall{{
			Call: providers.ToolCall{
				ID: callID.String(), Name: string(executor.ToolApplyEdit),
				Arguments: arguments,
			},
			PlanStepID: stepAccepting(input, executor.ToolApplyEdit),
		}}}
	}
}

// stepAccepting names an open plan step that can accept one tool.
//
// A call attributed to a step that cannot complete with that tool is refused
// by the loop, which is the same rule a real model has to satisfy.
func stepAccepting(input agentloop.ModelInput, tool executor.ToolName) string {
	for _, step := range input.Plan.Steps {
		if step.State == agentloop.StepImplemented ||
			step.State == agentloop.StepValidated ||
			step.State == agentloop.StepSkipped {
			continue
		}
		for _, completion := range step.CompletionTools {
			if completion == tool {
				return step.ID
			}
		}
	}
	return ""
}

// TestTheEngineCarriesARequirementThroughToRealWorkOnDisk is the engine's own
// end-to-end check, with no interface anywhere in it.
//
// It drives the real booted coordinator over real SQLite — intake, forecast,
// approval, preflight binding, start, a real Git worktree, the real agent
// loop, the real tool executor, and the durable journals — then asserts on
// what is actually on disk and actually in the database. Nothing is stubbed
// except the model's answers.
func TestTheEngineCarriesARequirementThroughToRealWorkOnDisk(t *testing.T) {
	const requirement = "Create cmd/hello/main.go so the program prints a greeting."
	const program = "package main\n\nimport \"fmt\"\n\n" +
		"func main() {\n\tfmt.Println(\"hello\")\n}\n"

	engine := startEngineFixture(t, &scriptedEngineModel{
		turns: []func(agentloop.ModelInput) agentloop.ModelTurn{
			writeFile("cmd/hello/main.go", program),
		},
	})
	ctx := context.Background()

	// 1. A person asks for something, and it becomes a forecasted task.
	requestID := engine.request(t, requirement)
	created, err := engine.lifecycle.CreateTaskFromRequirement(ctx, transport.CreateTaskCommand{
		ThreadID:                 engine.threadID,
		RequestMessageID:         &requestID,
		Requirement:              requirement,
		TaskClass:                string(fingerprint.TaskClassFeature),
		RepositoryRevision:       strings.Repeat("1", 40),
		BaselineModelRevision:    "scripted-provider-fixture",
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "profile-v1",
		AffectedPackages:         []string{"cmd/hello"},
		IdempotencyKey:           "engine-requirement",
	})
	if err != nil {
		t.Fatalf("intake refused the requirement: %v", err)
	}

	// 2. A person approves it, and the exact reviewed preflight is bound.
	readyRevision := driveTaskToReady(t, engine.repositories, created.TaskID, created.Revision)
	preflight, err := engine.application.TaskPreflightService().BindExecution(
		ctx, created.TaskID, readyRevision,
		ForecastedTask{
			Policy:   storage.ExecutionPolicyRevision{Revision: created.PolicyRevision},
			Forecast: storage.EffortForecastRevision{Revision: created.ForecastRevision},
		},
		"engine-bind",
	)
	if err != nil {
		t.Fatalf("binding the approved preflight failed: %v", err)
	}

	// 3. Starting it creates the worktree and hands the work to the agent.
	if _, err := engine.lifecycle.StartPreparedTask(ctx, transport.StartTaskCommand{
		TaskID:            created.TaskID,
		ExpectedRevision:  readyRevision,
		PreflightRevision: preflight.Revision,
		IdempotencyKey:    "engine-start",
	}); err != nil {
		t.Fatalf("starting the approved task failed: %v", err)
	}
	binding, err := engine.repositories.GetWorktreeBinding(ctx, created.TaskID)
	if err != nil {
		t.Fatalf("starting a task must create its worktree: %v", err)
	}

	// The agent runs detached, so the durable record is polled rather than
	// waited on. That record is the authority: a run reporting success and
	// leaving nothing behind is exactly the failure this test exists to catch.
	written := filepath.Join(binding.WorktreePath, "cmd", "hello", "main.go")
	engine.waitFor(t, "the agent to write the file it was asked for", func() bool {
		content, err := os.ReadFile(written)
		return err == nil && string(content) == program
	})
	produced, err := os.ReadFile(written)
	if err != nil {
		t.Fatalf("the agent reported work it did not do: %v", err)
	}
	if string(produced) != program {
		t.Errorf("the file on disk is not what the tool was given:\n%s", produced)
	}

	// 4. What it did was recorded: the requirement it worked from, the context
	//    it decided against, the plan it followed, the run bound to that plan,
	//    and a diagram of the work with the operation attributed to its step.
	//    It also recorded the provider it sent the work to and every tool it
	//    asked for, which is what makes a finished run auditable rather than
	//    merely finished.
	engine.waitFor(t, "the run to draw what it did", func() bool {
		return engine.rows("graph_edges") > 0 &&
			engine.rows("agent_tool_results") > 0
	})
	// The code itself must survive the worktree. A run that wrote a file into a
	// temporary directory and recorded only that it had done so leaves the
	// database able to say a file exists and unable to say what is in it.
	stored, err := engine.repositories.ListTaskArtifacts(ctx, created.TaskID)
	if err != nil {
		t.Fatalf("reading what the run produced failed: %v", err)
	}
	if len(stored) == 0 {
		t.Fatal("the run wrote a program and stored none of it")
	}
	if string(stored[0].Content) != program {
		t.Errorf("the stored artifact is not the program that was written:\n%s",
			stored[0].Content)
	}
	if stored[0].MediaType != "text/x-go" {
		t.Errorf("a Go file was stored as %q", stored[0].MediaType)
	}

	for table, want := range map[string]int{
		"artifacts":                  1,
		"task_requirement_revisions": 1,
		"context_manifests":          1,
		"agent_plan_revisions":       1,
		"agent_plan_steps":           1,
		"run_plan_bindings":          1,
		"providers":                  1,
		"provider_logical_requests":  1,
		"agent_prompt_projections":   1,
		"agent_tool_requests":        1,
		"agent_tool_results":         1,
		"graph_nodes":                2,
		"graph_edges":                1,
		"graph_plan_bindings":        1,
		"graph_node_plan_step_links": 1,
	} {
		if got := engine.rows(table); got < want {
			t.Errorf("%s holds %d row(s), want at least %d.\nThe run said:\n%s",
				table, got, want, engine.narration())
		}
	}
}

// engineFixture is a booted coordinator with one repository and thread open.
type engineFixture struct {
	application  *Application
	repositories *storage.Repositories
	lifecycle    *TaskLifecycleAdapter
	threadID     domain.ThreadID
	// repositoryID is the opened repository's identity, kept beside its path
	// because a browser link is addressed by identity and a worktree by path.
	// Re-reading it from the store to build a link would be a query for
	// something this fixture already had.
	repositoryID domain.RepositoryID
	repository   string
}

// startEngineFixture boots the real application against a real repository.
// startEngineFixture starts the product against one pinned model.
//
// A run built this way cannot escalate, which is right for a test driving a
// scripted model: escalation would build a second model the script knows
// nothing about. Tests that need the escalation path use
// startEscalatingEngineFixture.
func startEngineFixture(t *testing.T, model agentloop.FixedModel) engineFixture {
	t.Helper()
	// STAGE 65 NEEDS A REVIEWER, AND A FIXTURE SUPPLIES ONE THE WAY THE
	// PRODUCT DOES. independent-review is a hard gate whose performer reads a
	// nil round runner as "nobody has been configured to review this", which
	// is the correct production behaviour and was, in every fixture, the
	// reason a finished run ended with the evidence bundle failing closed on a
	// blocked hard gate and the task paused rather than awaiting review.
	//
	// examineAppendedStages builds the real pipeline.IndependentReviewRoundFunc
	// from execution.escalate, so the reviewer is configured at exactly that
	// seam -- by being able to build a model by name -- and the round that runs
	// is the product's own, over the run's real change set and specification.
	// The scripted model answers the review turn itself; see ObserveThink.
	// Nothing about stage 65 is weakened: a coordinator with no escalator
	// still records that no reviewer was supplied.
	//
	// The planning cascade is held where it already sat. It defaults on and is
	// gated only by escalate being non-nil, so handing every plain fixture a
	// factory would also switch the cascade on for scripted runs whose turns
	// are positional -- the desynchronisation ObserveThink's own comment
	// describes, arriving in sixteen files at once. A test that wants the
	// cascade sets the variable itself, and an already-set value is left
	// alone; startEscalatingEngineFixture remains the fixture for runs that
	// are meant to climb the ladder.
	if strings.TrimSpace(os.Getenv(adaptivePlanningStageAuditEnvironment)) == "" {
		t.Setenv(adaptivePlanningStageAuditEnvironment, "0")
	}
	return startEngineWith(t, ApplicationOptions{
		AgentModel: model,
		AgentModelFactory: func(string) (agentloop.FixedModel, error) {
			return model, nil
		},
	})
}

// startEscalatingEngineFixture starts the product the way it ships: able to
// build any model on its ladder, and so able to climb it when a run stalls.
func startEscalatingEngineFixture(
	t *testing.T,
	factory func(named string) (agentloop.FixedModel, error),
) engineFixture {
	t.Helper()
	return startEngineWith(t, ApplicationOptions{AgentModelFactory: factory})
}

// startEscalatingEngineFixtureAt is the durable-root form used by paid ladder
// runs. Keeping the root decision outside the generic fixture lets ordinary
// deterministic tests retain t.TempDir cleanup while live evidence survives
// the test process that produced it.
func startEscalatingEngineFixtureAt(
	t *testing.T,
	factory func(named string) (agentloop.FixedModel, error),
	root string,
) engineFixture {
	t.Helper()
	return startEngineWithRoot(t, paidPipelineTuningOptions(factory), root)
}

func resumeEscalatingEngineFixtureAt(
	t *testing.T,
	factory func(named string) (agentloop.FixedModel, error),
	root string,
) engineFixture {
	t.Helper()
	return startEngineWithExistingRoot(t, paidPipelineTuningOptions(factory), root)
}

func paidPipelineTuningOptions(
	factory func(named string) (agentloop.FixedModel, error),
) ApplicationOptions {
	return ApplicationOptions{
		AgentModelFactory:                 factory,
		PipelineTuningAutoApprove:         true,
		PipelineTuningTransactionalRepair: true,
		PipelineTuningRunTimeout:          90 * time.Minute,
	}
}

// durableEngineRootEnvironment names a directory the engine fixture should
// build its project under instead of a temporary one.
//
// t.TempDir is deleted when the test ends, which is right for a suite and
// wrong for the one case where the run itself is the thing being examined: a
// ladder rung whose database somebody wants to open afterwards, inspect, or
// serve to the browser client. Without this the atoms and memories a real run
// deposits are unreachable the moment the run that deposited them returns.
const durableEngineRootEnvironment = "CODEFLUX_ENGINE_ROOT"

// durableEngineRoot is the project root for one engine fixture.
//
// It is a temporary directory unless the environment names somewhere durable,
// and it refuses a non-empty durable directory rather than running against
// whatever a previous run left there: a shared-ladder run's whole point is
// that what it finds was put there by its own earlier rungs, and silently
// inheriting an unrelated project would make the recall stage's account of
// what it searched a lie.
func durableEngineRoot(t *testing.T) string {
	t.Helper()
	named := strings.TrimSpace(os.Getenv(durableEngineRootEnvironment))
	if named == "" {
		return t.TempDir()
	}
	if err := os.MkdirAll(named, 0o755); err != nil {
		t.Fatalf("create the durable engine root: %v", err)
	}
	entries, err := os.ReadDir(named)
	if err != nil {
		t.Fatalf("read the durable engine root: %v", err)
	}
	if len(entries) > 0 {
		t.Fatalf("the durable engine root %s is not empty: %d entry(s). "+
			"Remove it first, so what this run finds is what this run put "+
			"there", named, len(entries))
	}
	t.Logf("engine root: %s, kept rather than removed, so the database this "+
		"run writes can be opened afterwards", named)
	return named
}

// startEngineWith is the shared body, given whichever model arrangement.
func startEngineWith(t *testing.T, agent ApplicationOptions) engineFixture {
	t.Helper()
	return startEngineWithRoot(t, agent, durableEngineRoot(t))
}

func startEngineWithRoot(
	t *testing.T,
	agent ApplicationOptions,
	root string,
) engineFixture {
	t.Helper()
	return startEngineAt(t, agent, root, false)
}

func startEngineWithExistingRoot(
	t *testing.T,
	agent ApplicationOptions,
	root string,
) engineFixture {
	t.Helper()
	return startEngineAt(t, agent, root, true)
}

func startEngineAt(
	t *testing.T,
	agent ApplicationOptions,
	root string,
	existing bool,
) engineFixture {
	t.Helper()
	repositoryPath := filepath.Join(root, "repo")
	if !existing {
		initializeCoordinatorGitRepository(t, repositoryPath)
	}

	// An engine run is the only place the whole flow happens for real, and it
	// has been observable only as log lines. Asking for the browser interface
	// binds a fixed address and mounts the already-built client so the run can
	// be watched while it happens; unasked, this is exactly the ephemeral,
	// headless fixture it has always been.
	observable := engineFrontendFromEnvironment(t)
	listenAddress := "127.0.0.1:0"
	if observable.Requested {
		listenAddress = observable.Address
	}

	application, err := StartApplication(t.Context(), ApplicationOptions{
		DatabasePath:    filepath.Join(root, "codeflux.sqlite3"),
		BackupDirectory: filepath.Join(root, "backups"),
		ListenAddress:   listenAddress, TaskListenAddress: "127.0.0.1:0",
		WorktreeRoot:                      filepath.Join(root, "worktrees"),
		WorkerExecutable:                  buildCoordinatorWorkerExecutable(t),
		TaskControls:                      &applicationTaskControlStub{},
		AgentModel:                        agent.AgentModel,
		AgentModelFactory:                 agent.AgentModelFactory,
		PipelineTuningAutoApprove:         agent.PipelineTuningAutoApprove,
		PipelineTuningTransactionalRepair: agent.PipelineTuningTransactionalRepair,
		PipelineTuningRunTimeout:          agent.PipelineTuningRunTimeout,
		CredentialStore:                   agent.CredentialStore,
		FrontendAssetsDirectory:           observable.Assets,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Shutdown(context.Background()) })

	// The scope is opened the way starting the product opens it, rather than by
	// inserting rows. A hand-built thread has no session, and a run resolves its
	// scope through one: assembling the pieces here would test a shape the
	// product never actually produces.
	scope, err := application.repos.EnsureLocalBootstrap(
		context.Background(), repositoryPath, strings.Repeat("f", 40), "Engine")
	if err != nil {
		t.Fatalf("opening the repository failed: %v", err)
	}
	if observable.Requested {
		// Announced only once the scope exists, so the link names the exact
		// repository and thread this run will happen in rather than an origin
		// a person then has to navigate from.
		announceEngineFrontend(
			t, application.Address(), scope.RepositoryID, scope.ThreadID)
		// A ladder takes ONE hold at the end of the whole run and this fixture
		// takes none. Without that, the isolated mode -- which builds a fixture
		// per rung and shuts it down when that rung's subtest ends -- would
		// hold after every one of two hundred and fifty rungs, turning a
		// fifteen-minute hold into sixty-two hours of waiting.
		noteObservableLadderAddress(application.Address())
		if !observableLadderOwnsTheHold() {
			// Registered after the shutdown cleanup so it runs before it:
			// t.Cleanup is last-in-first-out, and holding an application that
			// has already been shut down would hold an interface answering
			// nothing.
			t.Cleanup(func() { holdEngineFrontend(t, application.Address()) })
		}
	}
	return engineFixture{
		application: application, repositories: application.repos,
		lifecycle: application.TaskLifecycleApplication(),
		threadID:  scope.ThreadID, repositoryID: scope.RepositoryID,
		repository: repositoryPath,
	}
}

// request records what the person asked for, as a message in the conversation.
//
// A task carries the identity of the message it came from, and the run reads
// its requirement back out of that message. A task created without one runs
// against an empty requirement, plans nothing, and reports success.
func (engine engineFixture) request(
	t *testing.T,
	body string,
	ticket ...string,
) domain.MessageID {
	t.Helper()
	messageID, err := domain.NewMessageID()
	if err != nil {
		t.Fatal(err)
	}
	messageKey := "engine-request:" + shortDigest(body)
	if len(ticket) > 0 && strings.TrimSpace(ticket[0]) != "" {
		messageKey += ":" + ticket[0]
	}
	stored, err := engine.repositories.AppendMessage(
		context.Background(), storage.AppendMessage{
			ID: messageID, ThreadID: engine.threadID, Role: storage.MessageRoleUser,
			BodyRedacted: body,
			// Keyed on the request itself, not a constant.
			//
			// It was "engine-request" for every message, so the second rung of
			// a shared ladder collided with the first: "idempotency key
			// belongs to different message content", refused before the rung
			// began. Shared mode is the only mode in which atoms and lessons
			// accumulate across tasks, so the compounding-effort thesis could
			// not be exercised at all — and the recall stage's report that the
			// project held no earlier work was true because no second rung had
			// ever run.
			//
			// Hashing the body gives idempotency its actual meaning here: the
			// same request twice is one message, and two different requests
			// are two.
			IdempotencyKey: messageKey,
		},
	)
	if err != nil {
		t.Fatalf("recording the request failed: %v", err)
	}
	// An idempotent replay returns the message already stored. Returning the
	// newly minted proposal would hand intake an identity that does not exist,
	// which only shows up when a retained ladder reruns the same requirement.
	return stored.ID
}

// rows reports how many rows one table holds, reporting none on error.
func (engine engineFixture) rows(table string) int {
	count, err := engine.repositories.CountRowsForTest(table)
	if err != nil {
		return 0
	}
	return count
}

// engineRunStalledStates are the task states a run does not leave on its own.
//
// A run that reaches one of these has stopped doing work. Nothing in these
// fixtures resumes it: there is no operator waiting to answer a pause, no
// recovery decision being recorded, and a failed run does not restart. A
// condition that was not already true when the run arrived here will never
// become true, so continuing to poll only buys wall-clock time.
var engineRunStalledStates = map[domain.TaskState]struct{}{
	domain.TaskStateRecoveryRequired: {},
	domain.TaskStatePaused:           {},
	domain.TaskStateFailed:           {},
}

// stalledRunState reports the thread's most recently touched task state when
// that state is one a run does not leave on its own.
//
// The thread row already carries the newest task's identity and state, which
// is the task these fixtures are watching: one task per fixture in the usual
// case, and in a shared ladder the rung currently running is the one being
// updated. A read failure reports no stall rather than inventing one, because
// a transient database error is not evidence that a run died.
func (engine engineFixture) stalledRunState() (domain.TaskState, bool) {
	thread, err := engine.repositories.GetThread(context.Background(), engine.threadID)
	if err != nil || thread.TaskID.IsZero() {
		return "", false
	}
	if _, stalled := engineRunStalledStates[thread.TaskState]; !stalled {
		return "", false
	}
	return thread.TaskState, true
}

// waitFor polls until something the agent does in the background happens.
//
// On timeout it reports what the run itself said, because the engine narrates
// its own failures into the conversation, and that narration is far more use
// than the name of a condition that never came true.
//
// It watches the task's own state alongside the condition (PIPE-163n).
// Polling the condition alone turned every early run death into a silent
// wall-clock hang: the worker goroutine was already gone, the rows the
// condition counted would never appear, and the wait still ran to
// t.Deadline() minus two minutes. One dead run held a package sweep for
// thirty-eight minutes that way, and the message it finally printed named a
// condition rather than the death. Watching the state turns that into a fast
// failure that names the state the run stopped in and shows the transcript.
func (engine engineFixture) waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	// A run can now legitimately take much longer than it used to: it plans on
	// a high-effort model before writing anything, and a request that stalls
	// climbs four rungs with a fresh attempt allowance on each. Five minutes
	// was the budget for a single-model run with six attempts, and holding a
	// four-rung run to it would report the ladder as broken every time it did
	// the thing it was built to do.
	// BOUNDED BY THE DEADLINE THE OPERATOR ACTUALLY SET, not by a constant.
	//
	// Thirty minutes was right for a four-rung run of a single-shot planner. It
	// is not right for the phase cascade, which runs six planning phases and an
	// independent review of each before a line of code is written. Rung 151 was
	// cut at exactly 30m00s while semantics was still progressing -- revision 7,
	// 89 typed relationships -- and the harness reported the run as hung when
	// it was working.
	//
	// A larger constant would just move the cliff. The outer `go test -timeout`
	// is the operator's actual statement of how long this may take, so the wait
	// tracks it and leaves a margin for the failure message to be written. With
	// no deadline set at all the old constant still applies.
	budget := 30 * time.Minute
	if deadline, present := t.Deadline(); present {
		if remaining := time.Until(deadline) - 2*time.Minute; remaining > budget {
			budget = remaining
		}
	}
	deadline := time.Now().Add(budget)
	started := time.Now()
	for time.Now().Before(deadline) {
		if done() {
			return
		}
		if state, stalled := engine.stalledRunState(); stalled {
			// A stall is confirmed before it is reported, because the state
			// change and the narration a condition reads are two separate
			// writes and a poll can land between them. A test waiting for
			// "Finished:" would otherwise lose a race it used to win. Three
			// seconds is long enough for the other write to land and short
			// enough to cost nothing against the wall-clock hang it replaces.
			confirmed := true
			for grace := time.Now().Add(3 * time.Second); time.Now().Before(grace); {
				if done() {
					return
				}
				if _, still := engine.stalledRunState(); !still {
					confirmed = false
					break
				}
				time.Sleep(200 * time.Millisecond)
			}
			if confirmed {
				t.Fatalf("the run stopped in %s after %s, so %s will never "+
					"happen.\nThe run said:\n%s",
					state, time.Since(started).Round(time.Millisecond),
					what, engine.narration())
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("waited %s for %s.\nThe run said:\n%s",
		budget, what, engine.narration())
}

// narration is what the run reported into the conversation.
func (engine engineFixture) narration() string {
	page, err := engine.repositories.ListMessages(context.Background(), storage.ListMessages{
		ThreadID: engine.threadID, Limit: 40,
	})
	if err != nil {
		return "  (the conversation could not be read: " + err.Error() + ")"
	}
	var report strings.Builder
	for _, message := range page.Messages {
		fmt.Fprintf(&report, "  %s: %s\n", message.Role, message.BodyRedacted)
	}
	if report.Len() == 0 {
		return "  (nothing at all)"
	}
	return report.String()
}

// shortDigest is a stable identity for one request body.
func shortDigest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:8])
}

// scriptedReviewRequest recognises the hostile-review call by the context item
// the reviewer always supplies, rather than by turn position.
// scriptedIndependentReviewRequest recognises stage 65's round by the brief
// its driver attaches, the same way scriptedReviewRequest recognises the
// planning frontier's.
func scriptedIndependentReviewRequest(input agentloop.ModelInput) bool {
	for _, item := range input.RepositoryContext {
		if item.Path == "independent-review/brief" {
			return true
		}
	}
	return false
}

// scriptedPlanningRequest recognises an adaptive-planning phase call: every
// phase attaches at least one context item under planning/ (the contract, a
// projection, or a rejected-attempt echo). Planning calls are structured but
// they are NOT machinery: cascade tests script their replies positionally, so
// the {} machinery arm must not swallow them -- it decodes to zero interfaces
// with no inapplicable reason, which the interface phase rejects identically
// three times until the breaker abandons the cascade (found while the {} arm
// was landing: TestSemanticsStagePersistsOneTurnAndStopsForReview failed with
// the scripted reply at index 0 never consumed).
func scriptedPlanningRequest(input agentloop.ModelInput) bool {
	for _, item := range input.RepositoryContext {
		if strings.HasPrefix(item.Path, "planning/") {
			return true
		}
	}
	return false
}

func scriptedReviewRequest(input agentloop.ModelInput) bool {
	for _, item := range input.RepositoryContext {
		if item.Path == "review/brief" {
			return true
		}
	}
	return false
}
