// Package codexmodel implements the agent model boundary through the local
// Codex CLI. It deliberately consumes the CLI's existing interactive login
// instead of copying its credentials into CodeFlux or sending an API key.
package codexmodel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/tracing"
)

const (
	DefaultExecutable = "codex"
	defaultTimeout    = 5 * time.Minute
	cancellationDrain = time.Second
	maximumReplyBytes = 8 << 20
	// workingTurnBound caps a tool-proposing turn regardless of the
	// configured timeout (PIPE-150k). Three minutes, tightened from four on
	// rung 153's clock audit: every real working turn across passes 31-153
	// finished inside 2m35s, while three 4-minute hangs cost that one pass
	// twelve minutes. A hang must cost less than the stage it sits in, and
	// as little as the evidence allows.
	workingTurnBound = 3 * time.Minute
)

// Options configure one local Codex CLI model boundary.
type Options struct {
	Executable     string
	Model          string
	Effort         string
	StyleDirective string
	Timeout        time.Duration
	PromptAudit    *PromptAudit
	// Price is the rate table this model's turns are accounted at. The codex
	// subscription itself is unmetered, but the operator ruled (2026-08-27)
	// that subscription turns are tracked at the model's market/API rates so
	// a run's spend is comparable across transports -- an invisible cost
	// layer is still a cost. The caller states the rates because this
	// package must not hold a second copy of the tier table. Left zero, the
	// price stays UnknownAmount: a bare model nobody priced reports unknown,
	// never a confident zero and never invented rates (tier-pricing audit
	// F2: 309 rung-6 rows carried cost_known=1 at $0.00 beside 221k output
	// tokens).
	Price providers.TokenPrice
}

// Model invokes an isolated, read-only Codex process for each model turn.
// CodeFlux remains the only component allowed to execute proposed tools.
type Model struct {
	options  Options
	identity providers.ModelIdentity
	price    providers.TokenPrice
	audit    *PromptAudit
	// dispatch is the transport one turn rides. Nil means the direct
	// codex-exec shell-out, which is every existing caller. The SchemaFlux
	// layer (PIPE-165b) sets it, and setting it is the ONLY thing that layer
	// changes -- rendering, the prompt audit, the lifecycle accounting and
	// the provenance attestation above and below the dispatch stay exactly
	// where they are, so a flagged turn and a direct turn cannot diverge in
	// evidence or produce different numbers of accounting rows.
	dispatch turnDispatch
	// engine is the BOTTOM of the chain: the codex-exec shell-out that
	// CodexExecProvider.Complete drives. It is a separate field from
	// dispatch on purpose (PIPE-165e).
	//
	// dispatch is the SchemaFlux chain a turn rides; engine is what sits
	// underneath that chain. Collapsing them into one resolved transport is
	// what made the provider able to call itself: Complete would resolve the
	// dispatch, get the SchemaFlux chain, and re-enter its own bottom. Two
	// fields with two names cannot make that mistake.
	//
	// Nil means dispatchCodexTurn, which is what production always uses --
	// New never sets it. It exists so an in-package test can script the
	// shell-out and drive the whole real chain above it hermetically.
	engine turnDispatch
}

// turnDispatch delivers already-rendered bytes and returns what the turn was.
type turnDispatch func(
	ctx context.Context, prompt, schema []byte, structured bool,
) (reply []byte, events []byte, usage providers.Usage, err error)

// New constructs a model that uses the current user's Codex login.
func New(options Options) (*Model, error) {
	if strings.TrimSpace(options.Model) == "" {
		return nil, errors.New("a Codex model name is required")
	}
	if strings.TrimSpace(options.Executable) == "" {
		options.Executable = DefaultExecutable
	}
	if options.Timeout <= 0 {
		options.Timeout = defaultTimeout
	}
	if _, err := exec.LookPath(options.Executable); err != nil {
		return nil, fmt.Errorf("find the Codex CLI: %w", err)
	}
	// The caller's rate table, or unknown -- never a confident zero. The
	// subscription is unmetered, so any price here is the operator's ruled
	// shadow price (market/API rates, stated by the caller); a bare model
	// nobody priced reports UnknownAmount, which a report cannot render as
	// $0.00 beside real token counts. (Tier-pricing audit F2, 2026-08-27:
	// 309 rung-6 rows carried cost_known=1 at $0 beside 221k output tokens.)
	price := options.Price
	statedByCaller := price.Input.Known || price.CachedInput.Known ||
		price.CacheWrite.Known || price.Output.Known || price.Reasoning.Known
	if !statedByCaller {
		unknown := providers.UnknownAmount("USD")
		price = providers.TokenPrice{
			Input: unknown, CachedInput: unknown, CacheWrite: unknown,
			Output: unknown, Reasoning: unknown,
		}
	}
	model := &Model{
		options: options,
		identity: providers.ModelIdentity{
			Provider: providers.ProviderIdentity{
				Adapter: "codex-cli", AdapterVersion: "1",
				Provider: "openai-codex", ProviderVersion: "chatgpt-auth",
			},
			Model: options.Model, Revision: options.Model,
		},
		price: price,
		audit: options.PromptAudit,
	}
	noteRetiredModelLayerIfSet()
	// PIPE-165e: the SchemaFlux dispatch is installed HERE, by the only
	// constructor, so no caller can build a model that bypasses it. The
	// layer used to be a second construction step a call site had to
	// remember, guarded by an environment variable; both are gone.
	return withSchemaFluxDispatch(model)
}

func (model *Model) Identity() providers.ModelIdentity { return model.identity }

// Price is zero because this transport does not make a metered API-key call.
// The Codex subscription may still impose usage limits; those are quota, not a
// per-request dollar charge that CodeFlux can truthfully calculate.
func (model *Model) Price() providers.TokenPrice { return model.price }

// ObserveThink obtains one structured decision from Codex. The child process
// runs in a fresh empty directory, with read-only sandboxing and project rules
// disabled. It can propose CodeFlux tools but cannot mutate the actual repo.
func (model *Model) ObserveThink(
	ctx context.Context,
	input agent.ModelInput,
) (turn agent.ModelTurn, err error) {
	requestID, err := domain.NewModelRequestID()
	if err != nil {
		return agent.ModelTurn{}, err
	}
	schema, structured, err := outputSchema(input)
	if err != nil {
		return agent.ModelTurn{}, err
	}
	prompt, err := model.prompt(input, structured)
	if err != nil {
		return agent.ModelTurn{}, fmt.Errorf("encode Codex observation: %w", err)
	}
	if reply, events, usage, providerPromptSHA, found := model.audit.load(
		prompt, schema, model.options.Model, model.options.Effort,
	); found {
		// A replayed turn still gets its trace line (PIPE-150l): a watcher
		// seeing no prompt line for a turn that happened is the exact
		// blindness these lines exist to end.
		tracing.Printf("prompt", "→ codex %s replayed from the prompt audit",
			model.options.Model)
		turn, turnErr := model.turnFromReply(requestID, input, reply, usage, structured)
		return model.withPromptProvenance(turn, prompt, schema, reply, events,
			providerPromptSHA, "prompt-audit-replay"), turnErr
	}
	if !model.audit.reserve() {
		return agent.ModelTurn{}, ErrPromptAuditBoundary
	}
	promptSum := sha256.Sum256(prompt)
	identity := providers.RequestIdentity{
		ModelRequestID: requestID, Provider: model.identity.Provider,
		Model: model.identity, IdempotencyKey: requestID.String(),
		RequestHash: hex.EncodeToString(promptSum[:]),
	}
	lifecycle := providers.ModelCallLifecycleFromContext(ctx)
	var physical providers.PhysicalAttempt
	if lifecycle != nil {
		if beginErr := lifecycle.BeginLogicalRequest(ctx, identity, model.price); beginErr != nil {
			return agent.ModelTurn{}, fmt.Errorf("persist model request before provider I/O: %w", beginErr)
		}
		// R36-SPINE-011: record what THIS invocation actually had, not what
		// the adapter is generally capable of. A structured decision carries
		// no ApprovedTools -- that is exactly what "structured planning"
		// means here -- so this records tools=false for it, and the exact
		// approved set for an ordinary tool-bearing turn.
		if recorder, ok := lifecycle.(providers.InvocationCapabilityRecorder); ok {
			capabilities := providers.InvocationCapabilitiesFromApprovedTools(input.ApprovedTools)
			if capErr := recorder.RecordInvocationCapabilities(ctx, requestID, capabilities); capErr != nil {
				return agent.ModelTurn{}, fmt.Errorf("persist invocation capabilities before provider I/O: %w", capErr)
			}
		}
		physical = providers.PhysicalAttempt{Identity: identity, Number: 1, StartedAt: time.Now().UTC()}
		if prepareErr := lifecycle.PrepareProviderAttempt(ctx, physical); prepareErr != nil {
			wrapped := fmt.Errorf("persist model attempt before provider I/O: %w", prepareErr)
			settleErr := lifecycle.CompleteLogicalRequest(
				context.WithoutCancel(ctx), providers.ModelCallCompletion{
					Identity: identity, Err: wrapped,
				})
			return agent.ModelTurn{}, errors.Join(wrapped, settleErr)
		}
		defer func() {
			disposition := providers.AttemptSucceeded
			if err != nil {
				disposition = providers.AttemptFailed
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					disposition = providers.AttemptCanceled
				}
			}
			recordErr := lifecycle.CompleteProviderAttempt(
				context.WithoutCancel(ctx), providers.AttemptRecord{
					PhysicalAttempt: physical, FinishedAt: time.Now().UTC(),
					Disposition: disposition, Err: err,
				})
			settleErr := lifecycle.CompleteLogicalRequest(
				context.WithoutCancel(ctx), providers.ModelCallCompletion{
					Identity: identity, Usage: turn.Usage, Cost: turn.Cost,
					EvidenceRedacted: turn.PromptEvidence.ProviderEventRedacted,
					Err:              err,
				})
			err = errors.Join(err, recordErr, settleErr)
		}()
	}

	turnStarted := time.Now()
	traceCodexTurnBegin(model.options.Model, model.options.Effort,
		structured, len(prompt))
	defer func() {
		traceCodexTurnEnd(model.options.Model, time.Since(turnStarted), turn, err)
	}()
	if model.dispatch == nil {
		err = ErrNoTransportInstalled
		return agent.ModelTurn{}, err
	}
	reply, events, usage, dispatchErr := model.dispatch(
		ctx, prompt, schema, structured)
	if dispatchErr != nil {
		err = dispatchErr
		return agent.ModelTurn{}, err
	}
	turn, turnErr := model.turnFromReply(requestID, input, reply, usage, structured)
	return model.withPromptProvenance(turn, prompt, schema, reply, events, "", "provider"), turnErr
}

// codexEngine resolves the bottom of the chain. Production is always
// dispatchCodexTurn; an in-package test may script it.
func (model *Model) codexEngine() turnDispatch {
	if model.engine != nil {
		return model.engine
	}
	return model.dispatchCodexTurn
}

// ErrNoTransportInstalled reports a Model that reached dispatch without one.
//
// It replaces the nil-means-direct fallback PIPE-165e retired. That fallback
// was a second production path wearing a zero value: a model built any way
// other than through New silently shelled out to codex-exec while every doc
// comment in the package said turns ride SchemaFlux. New always installs the
// dispatch, so nil here means a Model literal built inside this package, and
// saying so loudly beats dispatching a turn nobody meant to dispatch.
var ErrNoTransportInstalled = errors.New(
	"codex model has no transport installed; build it with New")

// dispatchCodexTurn is the transport: one isolated codex-exec invocation that
// turns already-rendered prompt and schema bytes into a reply, the raw JSONL
// event stream, and the usage the CLI reported.
//
// PIPE-165e: THIS IS NOW CodexExecProvider'S PRIVATE ENGINE AND NOTHING
// ELSE'S. It is called from exactly one place, CodexExecProvider.Complete,
// which is the bottom of the SchemaFlux chain -- so a turn goes ObserveThink
// -> model.dispatch -> SchemaFlux -> the provider -> here, and there is no
// longer any route that reaches it without passing through SchemaFlux.
//
// It must NOT be reached through model.dispatch. That would be a cycle: the
// dispatch IS the SchemaFlux chain whose bottom is the provider that calls
// this. Complete therefore names this method directly rather than resolving
// a transport, which is what keeps the recursion structurally impossible
// rather than merely untested.
//
// Everything above this function stays where it was. The lifecycle accounting,
// the prompt audit, the request identity and the settle defer are ObserveThink's
// and remain ObserveThink's -- the transport is the only part that varies, and
// the one accountant is the part that does not.
func (model *Model) dispatchCodexTurn(
	ctx context.Context, prompt, schema []byte, structured bool,
) (reply []byte, events []byte, usage providers.Usage, err error) {
	temporary, err := os.MkdirTemp("", "codeflux-codex-model-")
	if err != nil {
		return nil, nil, usage, fmt.Errorf("create isolated Codex directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(temporary) }()
	schemaPath := filepath.Join(temporary, "output.schema.json")
	replyPath := filepath.Join(temporary, "reply.json")
	if err := os.WriteFile(schemaPath, schema, 0o600); err != nil {
		return nil, nil, usage, fmt.Errorf("write Codex output schema: %w", err)
	}

	// PIPE-150k: the turn bound splits by turn kind. The tension PIPE-149u
	// recorded — a five-minute bound killed a legitimately slow review while
	// a ten-minute bound let one hang eat pass 16's whole window — dissolves
	// once the two cases are told apart: the slow-but-real turns are the
	// STRUCTURED planning and review turns, while every measured working
	// turn that produced anything finished inside 3m30s. Rung 151 pass 33's
	// attempt 4 lost its entire ten-minute attempt to a single hung working
	// turn that the shorter bound would have cut at half cost. Structured
	// turns keep the configured bound; a working turn gets at most five
	// minutes of it.
	bound := model.options.Timeout
	if !structured && bound > workingTurnBound {
		bound = workingTurnBound
	}
	turnCtx, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	arguments := []string{
		"exec", "--ephemeral", "--ignore-user-config", "--ignore-rules",
		"--sandbox", "read-only", "--skip-git-repo-check", "--json",
		"--model", model.options.Model,
		"--output-schema", schemaPath, "-o", replyPath, "-",
	}
	if effort := strings.TrimSpace(model.options.Effort); effort != "" {
		arguments = append(arguments[:len(arguments)-1],
			"-c", fmt.Sprintf("model_reasoning_effort=%q", effort), "-")
	}
	command := exec.CommandContext(turnCtx, model.options.Executable, arguments...)
	// CommandContext kills the direct CLI process when turnCtx ends, but Wait
	// can otherwise keep blocking while a descendant holds an inherited
	// stdout/stderr pipe open. Bound that drain so the model and run deadlines
	// regain control even when the CLI's process tree does not exit together.
	command.WaitDelay = cancellationDrain
	command.Dir = temporary
	command.Stdin = bytes.NewReader(prompt)
	command.Env = environmentWithoutAPIKeys(os.Environ())
	var stdout bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &boundedBuffer{maximum: 64 << 10}
	// PIPE-150l: codex turns emitted no prompt/reply trace at all, so console
	// monitoring was decorative on this transport — the only live signal was
	// the run database. One line out, one line back, same categories as the
	// API adapter, so a watcher can see a turn begin, see it end, and read
	// the gap between the two as the turn's real cost.
	runErr := command.Run()
	var completed bool
	usage, completed = usageFromJSONL(stdout.Bytes())
	failure := failureFromJSONL(stdout.Bytes())
	var readErr error
	reply, readErr = readBounded(replyPath, maximumReplyBytes)
	_ = model.audit.store(context.WithoutCancel(ctx), prompt, schema, reply,
		stdout.Bytes(), model.options.Model, model.options.Effort, usage,
		readErr == nil && completed && runErr == nil)
	if turnCtx.Err() != nil {
		// Blame the right clock. turnCtx wraps the caller's context, so when
		// THAT expires this branch fires too — and saying "exceeded 10m0s"
		// about a turn the attempt's own wall clock ended at 59 seconds sent
		// rung 151 pass 32's diagnosis to the wrong limit entirely
		// (PIPE-150n: reports must not misattribute).
		if ctx.Err() != nil {
			return nil, nil, usage, fmt.Errorf(
				"codex model turn ended by the caller's deadline, not the "+
					"%s turn bound: %w", bound, ctx.Err())
		}
		// A hang is the provider failing, not the work (PIPE-150k). Typed as
		// ErrTransport so the coordinator's infrastructure path rules on it:
		// the attempt is refunded, the dud budget — not the stall counter —
		// absorbs it, and a budget-opening streak steps the run back down
		// the model ladder instead of ending it. Untyped, each hang cost a
		// full work attempt and fed the stall counter, which is how rung 151
		// pass 34 escalated to a rung that then hung three straight times
		// for fifteen of its twenty-five coding minutes.
		return nil, nil, usage, fmt.Errorf(
			"%w: codex model turn exceeded %s: %v",
			providers.ErrTransport, bound, turnCtx.Err())
	}
	if readErr != nil || !completed {
		if runErr != nil {
			// An incomplete turn from a CLI that exited nonzero is the
			// provider failing, not the model: a stream disconnect, a
			// server-side "error occurred while processing your request", a
			// killed subprocess. Transient failures are typed as ErrTransport so
			// the coordinator's
			// infrastructure path (refund, circuit, rung step-down) rules on
			// it — untyped, it fell to the unrecognized-loop-error path,
			// which charged an attempt per disconnect and had a bounded
			// tolerance; rung 144's window 12 burned attempts on exactly
			// this while OpenAI's stream flapped. Invalid structured-output
			// requests are non-retryable: resending an identical rejected schema
			// cannot succeed and must not create an attempt loop.
			if failure != "" {
				return nil, nil, usage, fmt.Errorf(
					"%w: Codex CLI ended before a completed structured turn: %v: %s",
					codexFailureCause(failure), runErr, failure)
			}
			return nil, nil, usage, fmt.Errorf(
				"%w: Codex CLI ended before a completed structured turn: %v",
				providers.ErrTransport, runErr)
		}
		if readErr != nil {
			return nil, nil, usage, fmt.Errorf("read Codex structured reply: %w", readErr)
		}
		return nil, nil, usage, fmt.Errorf(
			"%w: Codex CLI returned no completed turn event", providers.ErrTransport)
	}
	return reply, stdout.Bytes(), usage, nil
}

// PreparePrompt returns the exact redacted request boundary ObserveThink will
// use, allowing a durable phase dispatch to be committed before provider I/O.
func (model *Model) PreparePrompt(input agent.ModelInput) (agent.PreparedModelPrompt, error) {
	schema, structured, err := outputSchema(input)
	if err != nil {
		return agent.PreparedModelPrompt{}, err
	}
	prompt, err := model.prompt(input, structured)
	if err != nil {
		return agent.PreparedModelPrompt{}, err
	}
	return agent.PreparedModelPrompt{ProviderPromptRedacted: string(prompt),
		ReplayPromptRedacted: string(prompt), SchemaRedactedJSON: string(schema)}, nil
}

func (model *Model) withPromptProvenance(
	turn agent.ModelTurn, prompt, schema, reply, events []byte,
	providerPromptSHA, source string,
) agent.ModelTurn {
	digest := func(value []byte) string {
		sum := sha256.Sum256(value)
		return hex.EncodeToString(sum[:])
	}
	replayPromptSHA := digest(prompt)
	if providerPromptSHA == "" {
		providerPromptSHA = replayPromptSHA
	}
	turn.PromptProvenance = agent.ModelPromptProvenance{
		ProviderPromptSHA256: providerPromptSHA,
		ReplayPromptSHA256:   replayPromptSHA, SchemaSHA256: digest(schema),
		ReplySHA256: digest(reply), Source: source, Effort: model.options.Effort,
	}
	turn.PromptEvidence = agent.ModelPromptEvidence{
		ProviderPromptRedacted: string(prompt), ReplayPromptRedacted: string(prompt),
		SchemaRedactedJSON: string(schema), ReplyRedacted: string(reply),
		ProviderEventRedacted: string(events),
	}
	if model.audit != nil {
		turn.PromptProvenance.CaptureKey = model.audit.key(
			prompt, schema, model.options.Model, model.options.Effort)
	}
	return turn
}

func (model *Model) turnFromReply(
	requestID domain.ModelRequestID,
	input agent.ModelInput,
	reply []byte,
	usage providers.Usage,
	structured bool,
) (agent.ModelTurn, error) {
	if structured {
		if !json.Valid(reply) {
			return agent.ModelTurn{}, errors.New("codex structured reply is not valid JSON")
		}
		return agent.ModelTurn{
			ModelRequestID: requestID, Model: model.identity,
			MessageRedacted: string(reply),
			Completion:      agent.CompletionImplementationComplete,
			Usage:           usage, Cost: zeroCost(),
		}, nil
	}
	return model.decodeWorkingTurn(requestID, input, reply, usage)
}

type promptEnvelope struct {
	TaskGoal          string                                 `json:"task_goal"`
	RepositoryContext []agent.RepositoryContextItem          `json:"repository_context"`
	Plan              agent.PlanProjection                   `json:"plan"`
	FactualEvents     []agent.FactualEvent                   `json:"factual_events"`
	ApprovedTools     []providers.ToolDeclaration            `json:"approved_tools"`
	PreviousResults   []agent.ToolFeedback                   `json:"previous_results"`
	StructuredOutput  *providers.StructuredOutputRequirement `json:"structured_output,omitempty"`
}

func (model *Model) prompt(input agent.ModelInput, structured bool) ([]byte, error) {
	tools := availableTools(input)
	envelope, err := json.Marshal(promptEnvelope{
		TaskGoal: input.TaskGoal, RepositoryContext: input.RepositoryContext,
		Plan: input.Plan, FactualEvents: input.FactualEvents,
		ApprovedTools: tools, PreviousResults: input.PreviousResults,
		StructuredOutput: input.StructuredOutput,
	})
	if err != nil {
		return nil, err
	}
	var instruction string
	if structured {
		instruction = "Return only the requested structured result. Do not use tools."
	} else {
		instruction = "Return one decision object. Propose only approved CodeFlux tools; " +
			"put each tool's arguments directly in the schema-typed arguments object. " +
			"repository_context is refreshed after every successful write; patch its exact current text. " +
			"For apply-patch, path is authoritative, each hunk must contain a real + or - change, and a redundant file header may be omitted. " +
			"After a coherent write, use the approved focused test when feedback would guide the next edit. " +
			"A test before the last write is diagnostic only: rerun validation after every later write. " +
			"An empty tool_calls array means you consider implementation complete. Do not use your own tools."
	}
	// Structured planning cannot edit files or run benchmarks. Feeding it the
	// implementation style sheet adds tool, patch, test, and benchmark rules
	// that contradict "Do not use tools" and cannot fit its output schema.
	if !structured {
		if style := strings.TrimSpace(model.options.StyleDirective); style != "" {
			instruction += " Repository code style: " + style
		}
	}
	return []byte(instruction + "\n\nCODEFLUX_OBSERVATION_JSON:\n" + string(envelope)), nil
}

type workingReply struct {
	MessageRedacted string `json:"message_redacted"`
	ToolCalls       []struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"tool_calls"`
}

func (model *Model) decodeWorkingTurn(
	requestID domain.ModelRequestID,
	input agent.ModelInput,
	reply []byte,
	usage providers.Usage,
) (agent.ModelTurn, error) {
	var decoded workingReply
	if err := json.Unmarshal(reply, &decoded); err != nil {
		return agent.ModelTurn{}, fmt.Errorf("decode Codex working decision: %w", err)
	}
	turn := agent.ModelTurn{
		ModelRequestID: requestID, Model: model.identity,
		MessageRedacted: decoded.MessageRedacted, Usage: usage, Cost: zeroCost(),
	}
	claimed := map[string]bool{}
	for index, proposed := range decoded.ToolCalls {
		arguments := proposed.Arguments
		if !json.Valid(arguments) {
			return agent.ModelTurn{}, fmt.Errorf(
				"decode Codex tool call %d: arguments is not valid JSON", index+1)
		}
		stepID := planStepFor(input, proposed.Name, arguments, claimed)
		if stepID == "" {
			return agent.ModelTurn{}, fmt.Errorf(
				"codex proposed %q for path %q, but no open plan step accepts that tool",
				proposed.Name, pathArgumentOf(arguments))
		}
		if stepID != "" {
			claimed[stepID] = true
		}
		turn.ToolCalls = append(turn.ToolCalls, agent.ModelToolCall{
			Call: providers.ToolCall{
				ID:   fmt.Sprintf("codex-%s-%d", requestID.String(), index+1),
				Name: proposed.Name, Arguments: arguments,
			},
			PlanStepID: stepID,
		})
	}
	if len(turn.ToolCalls) == 0 {
		turn.Completion = completionOf(decoded.MessageRedacted)
	}
	return turn, nil
}

func outputSchema(input agent.ModelInput) ([]byte, bool, error) {
	if input.StructuredOutput != nil {
		if !json.Valid(input.StructuredOutput.Schema) {
			return nil, false, errors.New("structured-output schema is not valid JSON")
		}
		return append([]byte(nil), input.StructuredOutput.Schema...), true, nil
	}
	tools := availableTools(input)
	variants := make([]any, 0, len(tools))
	for _, tool := range tools {
		var argumentsSchema any
		if err := json.Unmarshal(tool.InputSchema, &argumentsSchema); err != nil {
			return nil, false, fmt.Errorf(
				"approved tool %q has an invalid input schema: %w", tool.Name, err)
		}
		argumentsSchema = constrainPathToOpenSteps(argumentsSchema, input, tool.Name)
		argumentsSchema = constrainPatchToMaterialChange(argumentsSchema, tool.Name)
		variants = append(variants, map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{
				"name":      map[string]any{"type": "string", "const": tool.Name},
				"arguments": argumentsSchema,
			},
			"required": []string{"name", "arguments"},
		})
	}
	toolCalls := map[string]any{"type": "array"}
	if len(variants) == 0 {
		toolCalls["items"] = map[string]any{
			"type": "object", "additionalProperties": false,
			"properties": map[string]any{}, "required": []string{},
		}
		toolCalls["maxItems"] = 0
	} else {
		toolCalls["items"] = map[string]any{"anyOf": variants}
		toolCalls["minItems"] = 1
	}
	schema := map[string]any{
		"type": "object", "additionalProperties": false,
		"properties": map[string]any{
			"message_redacted": map[string]any{"type": "string"},
			"tool_calls":       toolCalls,
		},
		"required": []string{"message_redacted", "tool_calls"},
	}
	encoded, err := json.Marshal(schema)
	return encoded, false, err
}

func constrainPatchToMaterialChange(schema any, toolName string) any {
	if toolName != string(executor.ToolApplyPatch) {
		return schema
	}
	object, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	properties, ok := object["properties"].(map[string]any)
	if !ok {
		return schema
	}
	patch, ok := properties["patch"].(map[string]any)
	if !ok {
		return schema
	}
	// Apply-patch's native envelope uses *** Update File, so a line beginning
	// with + or - is a real change rather than transport decoration. Rejecting
	// context-only proposals in the structured-output grammar saves the model
	// and tool round; ParsePatch retains the same defense at execution time.
	patch["pattern"] = `(?m)^[+-]`
	return object
}

func constrainPathToOpenSteps(schema any, input agent.ModelInput, toolName string) any {
	paths := acceptedPaths(input, toolName)
	if len(paths) == 0 {
		return schema
	}
	object, ok := schema.(map[string]any)
	if !ok {
		return schema
	}
	properties, ok := object["properties"].(map[string]any)
	if !ok {
		return schema
	}
	pathProperty, ok := properties["path"].(map[string]any)
	if !ok {
		return schema
	}
	pathProperty["enum"] = paths
	return object
}

func acceptedPaths(input agent.ModelInput, toolName string) []string {
	if toolName == string(executor.ToolApplyEdit) {
		if initial := initialEditPaths(input); len(initial) > 0 {
			return initial
		}
	}
	materialOpen := false
	for _, step := range input.Plan.Steps {
		if agent.StepMayAcceptAnotherCall(step.State) && step.MaterialEdit {
			materialOpen = true
			break
		}
	}
	seen := map[string]bool{}
	var paths []string
	for _, step := range input.Plan.Steps {
		if !agent.StepMayAcceptAnotherCall(step.State) || materialOpen && !step.MaterialEdit {
			continue
		}
		accepts := false
		for _, completion := range step.CompletionTools {
			accepts = accepts || string(completion) == toolName
		}
		if !accepts {
			continue
		}
		for _, candidate := range step.ExpectedFiles {
			if candidate != "" && !seen[candidate] {
				seen[candidate] = true
				paths = append(paths, candidate)
			}
		}
	}
	return paths
}

func initialEditPaths(input agent.ModelInput) []string {
	contextByPath := make(map[string]string, len(input.RepositoryContext))
	for _, item := range input.RepositoryContext {
		contextByPath[path.Clean(filepath.ToSlash(item.Path))] = item.ContentRedacted
	}
	seen := map[string]bool{}
	var result []string
	for _, step := range input.Plan.Steps {
		if !agent.StepMayAcceptAnotherCall(step.State) || !step.MaterialEdit {
			continue
		}
		acceptsEdit := false
		for _, completion := range step.CompletionTools {
			acceptsEdit = acceptsEdit || completion == executor.ToolApplyEdit
		}
		if !acceptsEdit {
			continue
		}
		for _, expected := range step.ExpectedFiles {
			canonical := path.Clean(filepath.ToSlash(expected))
			content, exists := contextByPath[canonical]
			if exists && !isSeedStub(content) {
				continue
			}
			if !seen[expected] {
				seen[expected] = true
				result = append(result, expected)
			}
		}
	}
	return result
}

func isSeedStub(content string) bool {
	normalized := strings.Join(strings.Fields(content), " ")
	if normalized == "package main func main() {}" {
		return true
	}
	// Deterministic layout materialization creates a package-only file so
	// source and test ownership is concrete before synthesis. It is a seed,
	// not an existing implementation: keep the initial whole-file write route
	// available so the first model turn can replace it atomically.
	fields := strings.Fields(normalized)
	return len(fields) == 2 && fields[0] == "package"
}

func availableTools(input agent.ModelInput) []providers.ToolDeclaration {
	open := make([]agent.PlanStep, 0, len(input.Plan.Steps))
	materialOpen := false
	initialPaths := initialEditPaths(input)
	initialEditOpen := len(initialPaths) > 0
	initialSet := make(map[string]bool, len(initialPaths))
	for _, candidate := range initialPaths {
		initialSet[candidate] = true
	}
	patchHasNonInitialTarget := false
	hasExpectedEditPath := false
	for _, step := range input.Plan.Steps {
		if !agent.StepMayAcceptAnotherCall(step.State) {
			continue
		}
		open = append(open, step)
		materialOpen = materialOpen || step.MaterialEdit
		for _, completion := range step.CompletionTools {
			if completion == executor.ToolApplyEdit && len(step.ExpectedFiles) > 0 {
				hasExpectedEditPath = true
			}
			if completion == executor.ToolApplyPatch {
				for _, expected := range step.ExpectedFiles {
					patchHasNonInitialTarget = patchHasNonInitialTarget || !initialSet[expected]
				}
			}
		}
	}
	accepted := map[string]bool{}
	for _, step := range open {
		// Focused validation is useful evidence between coherent edit batches.
		// Keep unrelated non-material completion work behind material work, but
		// offer validation throughout. The agent loop's writesSinceLastTest gate
		// still requires a passing validation after the final successful write.
		if materialOpen && !step.MaterialEdit && !step.ValidationRequired {
			continue
		}
		for _, tool := range step.CompletionTools {
			accepted[string(tool)] = true
		}
	}
	result := make([]providers.ToolDeclaration, 0, len(input.ApprovedTools))
	for _, tool := range input.ApprovedTools {
		if initialEditOpen && !patchHasNonInitialTarget &&
			tool.Name == string(executor.ToolApplyPatch) {
			continue
		}
		if !initialEditOpen && hasExpectedEditPath &&
			tool.Name == string(executor.ToolApplyEdit) {
			continue
		}
		if accepted[tool.Name] {
			result = append(result, tool)
		}
	}
	return result
}

func usageFromJSONL(output []byte) (providers.Usage, bool) {
	var usage providers.Usage
	completed := false
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 64<<10), maximumReplyBytes)
	for scanner.Scan() {
		var event struct {
			Type  string `json:"type"`
			Usage struct {
				InputTokens       int64 `json:"input_tokens"`
				CachedInputTokens int64 `json:"cached_input_tokens"`
				OutputTokens      int64 `json:"output_tokens"`
				ReasoningTokens   int64 `json:"reasoning_output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Type != "turn.completed" {
			continue
		}
		completed = true
		usage = providers.Usage{
			Known: true, Source: providers.UsageSourceProvider,
			InputTokens:       event.Usage.InputTokens,
			CachedInputTokens: event.Usage.CachedInputTokens,
			OutputTokens:      event.Usage.OutputTokens,
			ReasoningTokens:   event.Usage.ReasoningTokens,
		}
	}
	return usage, completed
}

func failureFromJSONL(output []byte) string {
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 64<<10), maximumReplyBytes)
	for scanner.Scan() {
		var event struct {
			Type  string `json:"type"`
			Error struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(scanner.Bytes(), &event) == nil && event.Type == "turn.failed" {
			return strings.TrimSpace(event.Error.Message)
		}
	}
	return ""
}

func codexFailureCause(message string) error {
	normalized := strings.ToLower(strings.TrimSpace(message))
	if strings.Contains(normalized, "invalid_request_error") ||
		strings.Contains(normalized, "invalid_json_schema") {
		return providers.ErrInvalidRequest
	}
	return providers.ErrTransport
}

func environmentWithoutAPIKeys(environment []string) []string {
	blocked := map[string]bool{
		"OPENAI_API_KEY": true, "OPENAI_KEY": true, "CODEX_API_KEY": true,
	}
	result := make([]string, 0, len(environment))
	for _, entry := range environment {
		name, _, _ := strings.Cut(entry, "=")
		if !blocked[strings.ToUpper(name)] {
			result = append(result, entry)
		}
	}
	return result
}

func readBounded(filename string, limit int64) ([]byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	information, err := file.Stat()
	if err != nil {
		return nil, err
	}
	if information.Size() > limit {
		return nil, fmt.Errorf("reply is %d bytes; maximum is %d", information.Size(), limit)
	}
	return os.ReadFile(filename)
}

type boundedBuffer struct {
	buffer  bytes.Buffer
	maximum int
}

func (buffer *boundedBuffer) Write(value []byte) (int, error) {
	original := len(value)
	remaining := buffer.maximum - buffer.buffer.Len()
	if remaining > 0 {
		if len(value) > remaining {
			value = value[:remaining]
		}
		_, _ = buffer.buffer.Write(value)
	}
	return original, nil
}

func completionOf(narration string) agent.CompletionSignal {
	lowered := strings.ToLower(narration)
	switch {
	case strings.Contains(lowered, "needs direction"),
		strings.Contains(lowered, "cannot proceed"),
		strings.Contains(lowered, "need more information"):
		return agent.CompletionNeedsDirection
	case narration == "":
		return agent.CompletionNone
	default:
		return agent.CompletionImplementationComplete
	}
}

func planStepFor(
	input agent.ModelInput,
	tool string,
	arguments json.RawMessage,
	claimed map[string]bool,
) string {
	requested := pathArgumentOf(arguments)
	var toolMatch string
	for _, step := range input.Plan.Steps {
		if !agent.StepMayAcceptAnotherCall(step.State) {
			continue
		}
		accepts := false
		for _, completion := range step.CompletionTools {
			if string(completion) == tool {
				accepts = true
				break
			}
		}
		if !accepts {
			continue
		}
		if requested != "" {
			for _, expected := range step.ExpectedFiles {
				if expected == requested {
					// Exact path ownership stays unambiguous when an earlier
					// call in this turn used the same step. The agent loop permits
					// sequential corrections to a plan-owned file.
					return step.ID
				}
			}
		}
		if claimed[step.ID] {
			continue
		}
		if toolMatch == "" {
			toolMatch = step.ID
		}
	}
	return toolMatch
}

func pathArgumentOf(arguments json.RawMessage) string {
	var fields map[string]any
	if json.Unmarshal(arguments, &fields) != nil {
		return ""
	}
	for _, key := range []string{"path", "file", "directory"} {
		value, ok := fields[key].(string)
		if !ok {
			continue
		}
		canonical := path.Clean(strings.TrimSpace(strings.ReplaceAll(value, "\\", "/")))
		if canonical != "." && canonical != ".." &&
			!strings.HasPrefix(canonical, "../") && !strings.HasPrefix(canonical, "/") {
			return canonical
		}
	}
	return ""
}

func zeroCost() providers.ExactAmount {
	amount, _ := providers.NewExactAmount("USD", 0, 1)
	return amount
}

// traceCodexTurnBegin writes the outgoing side of one codex turn (PIPE-150l).
//
// The prompt itself is not excerpted here the way the API adapter's is: a
// codex turn's envelope is the same repository context a reader already
// knows, and the categories are what matter — a `prompt` line with no
// matching `reply` line IS the diagnosis of a hung turn, which took sixteen
// silent minutes to infer from a progress ticker in pass 16.
func traceCodexTurnBegin(modelName, effort string, structured bool, promptBytes int) {
	if !tracing.Enabled() {
		return
	}
	kind := "working"
	if structured {
		kind = "structured"
	}
	suffix := ""
	if strings.TrimSpace(effort) != "" {
		suffix = " effort=" + effort
	}
	tracing.Printf("prompt", "→ codex %s%s %s turn, %d prompt byte(s)",
		modelName, suffix, kind, promptBytes)
}

// traceCodexTurnEnd writes the returning side, with the turn's real duration
// — the number the turn-bound tuning question (PIPE-150k) has been missing
// live evidence for.
func traceCodexTurnEnd(modelName string, took time.Duration, turn agent.ModelTurn, err error) {
	if !tracing.Enabled() {
		return
	}
	if err != nil {
		tracing.Printf("reply", "← codex %s failed after %s: %s",
			modelName, took.Round(time.Second), err.Error())
		return
	}
	tracing.Printf("reply", "← codex %s answered in %s: %d tool call(s), %d token(s) out",
		modelName, took.Round(time.Second), len(turn.ToolCalls), turn.Usage.OutputTokens)
	for _, call := range turn.ToolCalls {
		tracing.Printf("reply", "  calls %s(%s)", call.Call.Name,
			tracing.OneLine(string(call.Call.Arguments), 160))
	}
}
