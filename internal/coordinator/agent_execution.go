package coordinator

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/codexmodel"
	"codeflux.dev/codeflux/internal/discovery"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/openaimodel"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/workspace"
)

// AgentExecution runs one started task through the real agent loop.
//
// The loop, the tools, the journal, and the checkpoints all existed; what did
// not exist was anything that assembled them when a task started. So a request
// reached a worktree and stopped, and the interface truthfully showed a running
// task doing nothing. This is the composition that was missing.
type AgentExecution struct {
	graphs       *GraphProjectionService
	repositories *storage.Repositories
	events       *events.Hub
	worktrees    worktreeBindingReader
	model        agentloop.FixedModel
	// structuredContractAuthored bounds the JSON contract-authoring sidecar
	// to one structured attempt per function per run; the prose ask remains
	// the fallback for anything it could not land.
	structuredContractAuthored map[string]bool
	// structuredDocAuthored limits structured doc-comment authoring to one
	// attempt per function per run, exactly as structuredContractAuthored
	// does for contracts.
	structuredDocAuthored map[string]bool
	// structuredDataModel caches the run's validated stage-44 declaration,
	// authored by one structured turn, so each sweep re-validates the same
	// declaration instead of re-asking; it is dropped if the produced type
	// set stops being covered by it.
	structuredDataModel *pipeline.DataModelDeclaration
	// escalate builds a model by name, so a run that has stopped making
	// progress can move up its ladder. It is nil when the coordinator was
	// handed a model directly rather than a key to build one from — a test
	// fixture, most often — and a run with no way to build another model stays
	// on the one it has instead of failing for want of an escalation it was
	// never going to need.
	escalate func(name string) (agentloop.FixedModel, error)
	redactor *redact.Pipeline
	// retrieval lets a RESUMED run consult memory for itself. Nil when the
	// coordinator was built without one, in which case a resumed run sees no
	// memory -- exactly the behaviour that existed before.
	retrieval *retrieval.Service
	// managedWorkspaceRoot is the disposable root this coordinator owns
	// (PIPE-147j). A run whose repository lives inside it is operating on the
	// coordinator's own workspace and may deliver without a person; anything
	// else is somebody's repository and never may.
	//
	// It is empty when the coordinator was constructed without one, and empty
	// means user-owned: a coordinator that cannot say what it owns owns
	// nothing, so automatic delivery is off rather than on by default.
	managedWorkspaceRoot string
	// settings are every choice the flow leaves to the person running it.
	// They were constants scattered through this package, each a reasonable
	// default and none of them visible; gathering them into one declared value
	// is what lets an interface show them and a person change them.
	settings pipeline.Settings
	// completion is what moves a finished run out of "running" into
	// "awaiting-review" (AUDIT-020). It is nil when the coordinator could not
	// construct it — no repositories or no redaction pipeline, most often a
	// test fixture — and Run leaves a task running rather than panicking over
	// a surface it was never given.
	completion *RepairCompletionService
	// completionValidations and completionGate are completion's own
	// dependencies that Run must reach into directly: the validation runner is
	// told this run's own validation already passed immediately before
	// ValidateAndRepair is called, and the gate is marked ready only once that
	// call has actually produced passing evidence.
	completionValidations *agentExecutionValidationRunner
	completionGate        *agentExecutionCompletionGate
	// pipelineTuningAutoApprove is injected only by the paid ladder fixture.
	// It records a real, exact approval binding so downstream invariants remain
	// exercised while the experiment does not pause for operator decisions.
	pipelineTuningAutoApprove bool
	// planningRepairManager turns a sealed blocked-review finding set into a
	// deterministic batch plan before another planning-phase model call. It is
	// nil for ordinary product runs while the durable epoch integration remains
	// incomplete; the paid rung fixture enables the explicit bridge.
	planningRepairManager planningRepairProjectionManager
	// loopCheckpoints is the real durable checkpoint adapter for the coding
	// loop's material-edit / before-risky / plan-approved boundaries. Nil in
	// bare fixtures; the loop then keeps its declared-absent no-op, exactly
	// like every other honestly-unwired port. Until 2026-08-27 this was
	// ALWAYS the no-op, so no engine-driven run ever held a versioned
	// checkpoint and every acceptance-repair rollback had nothing to restore
	// to (AUDIT-009f1/f4).
	loopCheckpoints *LaneACheckpointAdapter
	// mutationResultsStore backs PIPE-107's shared mutation result: the
	// critic's blind-spot finder and the structural gate's atom-mutation
	// stage both ask checkMutations the same question when they land on the
	// identical tree, and this makes them share the one whole-suite
	// execution that answers it rather than each paying for their own. Lazily
	// created by mutationResults() in pipe107_shared_mutation_result.go, so a
	// zero-value AgentExecution (most fixtures) never allocates it.
	mutationResultsStore *sharedMutationResultStore
}

// WithSettings replaces every choice the flow leaves open.
//
// An invalid value is refused rather than clamped: silently correcting one
// setting produces a run that does not do what its configuration says, which
// is worse than refusing to start.
func (execution *AgentExecution) WithSettings(
	settings pipeline.Settings,
) (*AgentExecution, error) {
	if err := settings.Validate(); err != nil {
		return nil, err
	}
	execution.settings = settings
	return execution, nil
}

// Settings reports the choices this coordinator is running with.
func (execution *AgentExecution) Settings() pipeline.Settings {
	return execution.settings
}

// ambiguityPolicy renders the configured posture in the domain's vocabulary.
func (execution *AgentExecution) ambiguityPolicy() domain.AmbiguityPolicy {
	if execution.settings.Ambiguity == pipeline.AmbiguityAssume {
		return domain.AmbiguityAssume
	}
	return domain.AmbiguityAsk
}

// platformTargets renders the configured platforms as build targets.
func (execution *AgentExecution) platformTargets() []platformTarget {
	if execution.settings.Platforms == pipeline.PlatformsPortable {
		return PortablePlatforms()
	}
	return hostPlatform()
}

// worktreeBindingReader looks up where a task's isolated copy lives.
type worktreeBindingReader interface {
	GetWorktreeBinding(context.Context, domain.TaskID) (storage.WorktreeBinding, error)
}

// NewAgentExecution builds the runner.
func NewAgentExecution(
	repositories *storage.Repositories,
	hub *events.Hub,
	worktrees worktreeBindingReader,
	model agentloop.FixedModel,
	redactor *redact.Pipeline,
	graphs *GraphProjectionService,
) (*AgentExecution, error) {
	switch {
	case repositories == nil || hub == nil || worktrees == nil:
		return nil, errors.New("agent execution needs repositories, events, and worktrees")
	case model == nil:
		return nil, errors.New("agent execution needs a model")
	case redactor == nil:
		return nil, errors.New("agent execution needs a redaction pipeline")
	}
	return &AgentExecution{
		graphs:       graphs,
		repositories: repositories, events: hub, worktrees: worktrees,
		model: model, redactor: redactor,
		settings: pipeline.DefaultSettings(),
	}, nil
}

// Run executes one task and narrates it into the session.
//
// Every step is published as it happens rather than at the end, because a
// supervision console whose timeline fills in only once the work is over is not
// supervising anything.
func (execution *AgentExecution) Run(
	ctx context.Context,
	taskID domain.TaskID,
	runID domain.RunID,
) error {
	adaptivePlanningAuditPhase, adaptivePlanningEnabled, err := adaptivePlanningStageAuditMode()
	if err != nil {
		// Configuration is authenticated before model accounting, lifecycle
		// finalizers, or provider dispatch. An unknown nonempty phase can never
		// silently select the legacy planner.
		return err
	}
	plannerOnly, err := adaptivePlanningOnlyMode()
	if err != nil {
		return err
	}
	// The cascade needs a model for every phase and for the independent review
	// of each. With no escalation configured there is nothing to ask, and the
	// single-shot path already degrades honestly to the request parser. This is
	// a capability check, not a policy one: it does not override a configured
	// preference, it declines a cascade that cannot be run.
	adaptivePlanningEnabled = adaptivePlanningEnabled && execution.escalate != nil
	if plannerOnly && (!adaptivePlanningEnabled || (adaptivePlanningAuditPhase != "" && adaptivePlanningAuditPhase != "full")) {
		return fmt.Errorf("%s requires an available full adaptive cascade", adaptivePlanningOnlyEnvironment)
	}
	modelAccounting, err := newAgentModelAccounting(
		execution.repositories, taskID, runID,
	)
	if err != nil {
		return fmt.Errorf("prepare durable model accounting: %w", err)
	}
	ctx = providers.WithModelCallLifecycle(ctx, modelAccounting)
	// One task may have only one live mutation/certification lifetime in this
	// process. The durable worker lease supplies the same exclusion across
	// processes. A duplicate waits here, then observes the frozen durable state
	// instead of racing a write against certification.
	unlockCandidate := lockCandidateExecution(taskID)
	defer unlockCandidate()

	// Awaiting review is the durable certified-candidate freeze. Re-entering
	// Run directly used to bypass the review control plane and let a later
	// worker produce a different digest. Only a recorded reopen transition
	// moves the task back to running and restores model/write authority.
	if err := requireActiveCandidate(ctx, execution.repositories, taskID); err != nil {
		// One recorded exception: a candidate frozen WITH undone required
		// work in its own newest ledger was certified prematurely, and the
		// resume-as-finisher's job is to finish it. The reopen is itself a
		// recorded transition; anything short of that keeps the freeze.
		if !errors.Is(err, ErrCertifiedCandidateFrozen) {
			return err
		}
		reopened, reopenErr := reopenPrematurelyCertifiedCandidate(
			ctx, execution.repositories, taskID)
		if reopenErr != nil || !reopened {
			return err
		}
		if err := requireActiveCandidate(ctx, execution.repositories, taskID); err != nil {
			return err
		}
	}
	scope, err := execution.resolveScope(ctx, taskID)
	if err != nil {
		return err
	}
	// The invariant, enforced rather than intended.
	//
	// When this returns, the task is terminal or explicitly recoverable — never
	// running, never validating. Every path below tries to arrange that, and
	// "every path below" is exactly the kind of claim that is true until
	// somebody adds a path. A run left running is invisible: nothing retries
	// it, nothing reports it, and whatever is waiting on it waits forever.
	//
	// So the guarantee is made where it cannot be forgotten, and it is the
	// generous ending rather than the harsh one: a run that reached here
	// without recording an outcome has produced work nobody has judged, and
	// recovery-required says that while failed does not.
	defer execution.ensureTerminal(ctx, scope, taskID, runID)
	// Durable run provenance before anything the run does can want it:
	// checkpoint capture and the sealed report's version bindings both read
	// these two rows (agent_run_provenance.go).
	execution.recordRunProvenance(ctx, scope, runID)

	execution.say(ctx, scope, events.KindMessageFinal,
		"Starting work in an isolated worktree.")

	// Every stage of the flow is written down as the run goes, and the ones
	// this build cannot perform are written down too. Without that, a run that
	// performed six of the flow's stages left the same record as one that
	// performed all of them.
	ledger := newPipelineLedger(ctx, execution.repositories, taskID, runID)
	defer ledger.close(ctx)

	// The append-only chronological record §31 assumes exists (MEM-001):
	// opened here, at the start of the run, bound to this task's real
	// pipeline attempt number (MEM-003) so a task started twice gets two
	// episodes rather than one clobbering the other's evidence. Closed by
	// the deferred call below at every return path out of this function,
	// not only the one at its end.
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, ledger.currentAttempt())
	defer execution.closeRunEpisode(ctx, episode, scope)
	// The gate requires at least one executable acceptance example (PIPE-019).
	// It used to also accept an explicit declaration that none was supplied,
	// which let a request with nothing external to check it ride through this
	// stage as satisfied — the same shape of defect the ledger exists to
	// catch, reproduced in the ledger's own first stage. That escape is gone:
	// zero examples now fails the gate rather than satisfying a weaker one.
	//
	// It was blocked on PIPE-117/PIPE-118: without a second form, requiring an
	// example would have refused every task class with no command-line
	// surface. The instructions stage counts both forms a requirement can use
	// today: a command's expected output, and a named test that must pass.
	examples := parseAcceptanceExamples(scope.requirement)
	namedExamples := parseNamedTestExamples(scope.requirement)
	totalExamples := len(examples) + len(namedExamples)
	acceptanceBlocks := acceptanceBlocksPresent(scope.requirement)
	ledger.require(ctx, pipeline.StageInstructions, totalExamples > 0,
		acceptanceDetail(totalExamples, acceptanceBlocks),
		map[string]any{
			"requirement_bytes":   len(scope.requirement),
			"acceptance_examples": len(examples),
			"named_test_examples": len(namedExamples),
			"total_examples":      totalExamples,
			// Blocks opened, admitted or not: the difference between these
			// two numbers is a malformed block nobody would otherwise see.
			"acceptance_blocks_present": acceptanceBlocks,
		})

	// The acceptance-oracle control (PIPE-020): requiring an example is not
	// the same as the example being any good. This runs before anything below
	// touches scope.worktree, which is exactly the property the check needs —
	// it proves the example(s) fail against the repository this run actually
	// received, not against some other build of it.
	retainedAdaptiveOracle := false
	if adaptivePlanningEnabled {
		graphID := "planning-" + scope.taskID.String() + "-" + runID.String()
		if _, err := execution.repositories.LoadCompiledPlanningImplementation(ctx, graphID, taskID, runID, scope.revision); err == nil {
			retainedAdaptiveOracle = true
		}
	}
	retainedRunOracle := execution.hasRetainedAcceptanceDiscrimination(
		ctx, taskID, runID, ledger.currentAttempt(),
	)
	if retainedAdaptiveOracle {
		ledger.decide(ctx, pipeline.StageAcceptanceOracle, held(
			"the sealed adaptive plan retains the original pre-synthesis acceptance discrimination evidence", map[string]any{"oracle_phase": "retained adaptive baseline"}))
	} else if retainedRunOracle {
		ledger.decide(ctx, pipeline.StageAcceptanceOracle, held(
			"this exact run retains its original pre-synthesis acceptance discrimination evidence",
			map[string]any{"oracle_phase": "retained run baseline"}))
	} else {
		ledger.decide(ctx, pipeline.StageAcceptanceOracle,
			execution.checkAcceptanceOracle(ctx, scope.worktree, scope.requirement, examples))
	}

	// A request that reads two ways is settled before anything is written. The
	// store refuses to record a plan for one that still needs an answer, so a
	// run that pressed on reached a constraint failure instead of a question,
	// and the person was shown a database error where one sentence would have
	// unblocked the work.
	if analysis, analysisErr := storage.AnalyzeTaskRequirement(
		scope.requirement,
	); analysisErr == nil {
		decision := resolveAmbiguity(analysis, execution.ambiguityPolicy())
		if decision.Blocked {
			execution.askForClarity(ctx, scope, decision.Question)
			ledger.record(ctx, pipeline.StageClarification,
				pipeline.StateBlocked,
				"the request reads two ways and the person was asked", nil)
			return nil
		}
		execution.noteAssumptions(ctx, scope, decision.Assumptions)
		ledger.satisfied(ctx, pipeline.StageClarification,
			"no material ambiguity was left unresolved",
			map[string]any{
				"policy":      string(execution.ambiguityPolicy()),
				"assumptions": len(decision.Assumptions),
			})
	} else {
		// This used to be swallowed: the stage was simply never recorded, so
		// the ledger's own close() reported it not-implemented with no way to
		// tell that from a build that genuinely performs no clarification
		// check. Recording the failure here, with the analysis error in the
		// detail, says why in the one place a reader is already looking
		// (PIPE-019a).
		ledger.failed(ctx, pipeline.StageClarification,
			fmt.Sprintf(
				"the requirement could not be analysed for ambiguity: %v",
				analysisErr,
			))
	}

	// Gather verified reusable work before planning. The planner and the coding
	// loop see the same bounded candidates, so a decomposition can preserve an
	// existing atom boundary instead of discovering reuse only after rebuilding
	// it. Advisory observations are deliberately absent here; docs/plan.md §31
	// admits those only after their indexed gate has failed.
	preflight := execution.runMemoryPreflight(ctx, scope)
	// A resumed run never came through task preflight, so it has no eligible
	// set and would see no memory at all. Run the gate for it first.
	execution.ensureEligibleMemoryForResumedRun(ctx, scope, taskID, episode.Attempt)
	verifiedMemory := execution.loadEligibleMemoryPreflight(ctx, taskID, episode)
	execution.ensurePreseededLessons(ctx, scope)
	preventiveLessons := execution.loadPreventiveLessons(ctx, scope)
	execution.recordPreventiveLessonExposure(ctx, episode, preventiveLessons)
	execution.say(ctx, scope, events.KindMessageFinal,
		"Memory preflight: "+preflight.summary()+"; "+verifiedMemory.summary()+
			"; "+preventiveLessons.summary()+".")
	// MEM-062: an open contradiction is by construction a question the system
	// cannot answer alone, which is the definition of work for a person. Said
	// only when there is something to say -- a line that appears every run
	// stops carrying information, and the moment it matters it gets skipped
	// along with all the empty ones.
	if backlog := ReadMemoryCurationBacklog(
		ctx, execution.repositories, episode.ProjectID, episode.ID,
	); !backlog.Empty() {
		execution.say(ctx, scope, events.KindMessageFinal, backlog.Line())
	}
	// Historical source is immutable for this run and independent of what the
	// model will write. Prepare final exact-contract binding concurrently with
	// planning and model work, while keeping its snapshot fixed before writes.
	recallCandidates := execution.prepareRecallCandidatesAsync(ctx, scope)

	// How the work is broken up is decided before anything is written, on the
	// rung the settings name for it and no other. It does not climb: there is
	// nothing to climb from, and a decomposition that misses a behaviour is
	// paid for on every rung, on every attempt, by work that cannot recover it.
	// MEM-043: one budget over all three lanes. Each lane bounded only itself
	// before this, so the window a run actually received was whatever the three
	// private caps happened to sum to, and no lane could tell that another had
	// already spent it.
	planningMemory := assembleMemoryContext(
		memoryContextLane{name: "reusable-atoms", items: preflight.contextItems()},
		memoryContextLane{name: "verified-project-memory", items: verifiedMemory.contextItems()},
		memoryContextLane{name: "preventive-lessons", items: preventiveLessons.contextItemsForSurface(
			memorySurfacePlanning, scope.requirement)},
	)
	preworkContext := planningMemory.items
	if planningMemory.stopReason != "" {
		execution.say(ctx, scope, events.KindMessageFinal, planningMemory.summary()+".")
	}
	// PIPE-147h. The attempt's rounds are partitioned before any of them is
	// spent, so coding and verification own a reservation planning cannot
	// reach. It is created here rather than inside the adaptive-planning branch
	// because the evidence it carries is recorded for every run, including one
	// that loads an already-compiled plan and does no planning at all -- a
	// ledger that only exists when planning ran cannot show that planning was
	// the reason coding never started.
	attemptBudget := newAttemptBudgetLedger(maximumAdaptivePlanningPhases)
	// PIPE-147f. The planning shape is chosen from the requirement before any
	// of it runs, and the three numbers it was chosen from travel with the
	// decision. It is computed unconditionally, including on a run that loads
	// an already-compiled plan, so the report can always answer "which shape
	// was this and why" rather than only when the fast path was taken.
	planningProfile := selectPlanningProfileForRisk(
		scope.requirement,
		countRequirementSurfaces(scope.requirement),
		countAcceptanceExamples(scope.requirement),
		scope.riskLevel,
	)
	var compiledImplementation *storage.CompiledPlanningImplementation
	// PIPE-149b: why the cascade stopped, when it stopped without producing a
	// compiled plan. Empty means it either was never entered or completed.
	// It is carried out of the loop rather than logged inside it because the
	// planning stage's own evidence is where a reader looks to find out which
	// planner produced the plan that reached coding.
	cascadeDegradation := ""
	if adaptivePlanningEnabled {
		graphID := "planning-" + scope.taskID.String() + "-" + runID.String()
		if compiled, loadErr := execution.repositories.LoadCompiledPlanningImplementation(ctx, graphID, taskID, runID, scope.revision); loadErr == nil {
			compiledImplementation = &compiled
			encoded, _ := json.Marshal(compiled.Plan)
			preworkContext = append(preworkContext, agentContextItem("adaptive-planning/compiled-implementation.json", string(encoded)))
		} else if planningProfile.FastPath && planningFastPathRoutingEnabled() {
			// PIPE-147f. The threshold SELECTS; it does not merely observe.
			//
			// A requirement inside all three trivial bounds does not enter the
			// six-phase cascade at all. Its planning is the requirement
			// planner's -- instructions, clarification, and the acceptance
			// oracle -- and it goes to coding from there.
			//
			// The compiled-plan load above still wins, so a resumed run that
			// already has a reviewed plan uses it rather than re-planning more
			// cheaply than it did the first time. Only a run with nothing to
			// resume takes this branch.
			//
			// It is said out loud rather than inferred from a route name,
			// because the difference between this and a hostile-reviewed
			// adaptive plan is exactly what a reader of the run needs to know.
			execution.say(ctx, scope, events.KindMessageFinal, planningProfile.Basis+
				". The six-phase cascade is declined for this requirement; planning is "+
				"the requirement planner's and is not hostile-reviewed.")
		} else {
			// PIPE-147h. Every round through this loop is charged against
			// planning's share of the attempt, and the share is a partition:
			// what is left over belongs to coding and verification before
			// planning starts, so planning cannot spend it however badly it is
			// doing. The retained 2026-08-20 cascade ended "the run wrote no
			// program" while still inside this loop, which is what an
			// unpartitioned bound produces.
			//
			// Charging at the TOP also closes a hole the old counter had: the
			// retry path below continued without incrementing anything, so a
			// phase that failed and retried forever was bounded by nothing at
			// all.
			//
			// PIPE-149c. Rounds are not the only thing planning can run out
			// of. A round is one phase dispatch, and a high-effort phase plus
			// its hostile review plus a repair epoch is minutes; the six-round
			// floor is therefore satisfiable inside a budget that has already
			// consumed the whole operational window an operator gave the run.
			// The retained rung-151 passes are all of this shape -- stopped by
			// a person at eight to fifteen minutes, still inside planning, with
			// rounds to spare. A wall-clock partition alongside the round
			// partition is the bound that actually matches the constraint.
			planningDeadline := adaptivePlanningWallClockDeadline(time.Now())
			// PIPE-151bc. The deadline used to be consulted only at the top of
			// each loop iteration, but one iteration dispatches two or three
			// provider turns (the phase, its hostile review, a repair epoch) —
			// so rung 155's 2m wall was overrun to 4m31s, and a third codex
			// turn was dispatched 87 seconds AFTER the wall had expired, paid
			// for, and its answer thrown away with the abandoned cascade. The
			// deadline now also bounds the dispatches themselves: an in-flight
			// planning turn ends at the wall instead of running to its own
			// completion, and no post-wall turn can be started at all.
			planningCtx, cancelPlanning := ctx, func() {}
			if !planningDeadline.IsZero() {
				planningCtx, cancelPlanning = context.WithDeadline(ctx, planningDeadline)
			}
			defer cancelPlanning()
			// PIPE-149ab: the identical-rejection circuit breaker. The stage
			// checks have had one for months ("the same check failed the same
			// way 2 times in a row ... this is a ceiling rather than bad
			// luck"); the planning retry loop did not, and the resumed rung-151
			// run of 2026-08-22 spent SEVENTEEN paid verification-repair turns
			// on the byte-identical rejection `verification repair added
			// assertion "verify-module-path" outside scheduled authority`. An
			// unchanged rejection is a diagnostic the model cannot act on, so
			// after three in a row the cascade is abandoned to the degradation
			// path instead of buying the same answer a fourth time. Attempt
			// numbers are stripped before comparing, or no two reports would
			// ever match.
			lastRetryReason, identicalRetries := "", 0
			for {
				if admitted, diagnostic := attemptBudget.admitPlanningRound(); !admitted {
					// A canonical repair can atomically promote a clean, independently
					// reviewed execution frontier on the final charged round. Attaching
					// its deterministic compiled projection happens on the next loop
					// edge. Do that zero-provider recovery before enforcing the round
					// ceiling, or a semantically complete plan is mislabeled exhausted
					// solely because its bookkeeping successor had no budget slot.
					analysis, analysisErr := storage.AnalyzeTaskRequirement(scope.requirement)
					if analysisErr == nil {
						requirementRevision, requirementErr := execution.ensureTaskRequirement(ctx, scope, analysis)
						if requirementErr == nil {
							promoted, promoteErr := execution.promoteRetainedReviewedExecutionFrontier(
								ctx, scope, runID, graphID, requirementRevision)
							if promoteErr == nil && promoted {
								if compiled, loadErr := execution.repositories.LoadCompiledPlanningImplementation(
									ctx, graphID, taskID, runID, scope.revision); loadErr == nil {
									compiledImplementation = &compiled
									encoded, _ := json.Marshal(compiled.Plan)
									preworkContext = append(preworkContext, agentContextItem(
										"adaptive-planning/compiled-implementation.json", string(encoded)))
									break
								}
							}
						}
					}
					execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
					// PIPE-147i: terminal for the adaptive movement, which is
					// the fact the distribution needs. The run itself continues
					// to the requirement planner.
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						"planning reached its share of the attempt", true)
					break
				}
				// PIPE-149c: the wall-clock half of the same partition,
				// checked immediately after the round charge so the round
				// firewall stays the first thing every round does. A round
				// charged and not spent is the honest accounting here: the
				// cascade did reach for another phase and was refused.
				if !planningDeadline.IsZero() && time.Now().After(planningDeadline) {
					diagnostic := adaptivePlanningWallClockDiagnostic()
					execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						diagnostic, true)
					cascadeDegradation = diagnostic
					break
				}
				report, phaseErr := execution.runAdaptivePlanningInterfacePhase(
					planningCtx, scope, runID, preworkContext)
				// PIPE-151bc: a phase ended by the wall is the wall, whatever
				// error shape carried it — never the generic "adaptive
				// planning stopped", whose cause line would blame the provider
				// for a deadline this run chose.
				if phaseErr != nil && planningCtx.Err() != nil && ctx.Err() == nil {
					diagnostic := adaptivePlanningWallClockDiagnostic()
					execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						diagnostic, true)
					cascadeDegradation = diagnostic
					break
				}
				var repairProgress *adaptivePlanningRepairProgressError
				if errors.As(phaseErr, &repairProgress) {
					execution.say(ctx, scope, events.KindMessageFinal, repairProgress.report)
					// PIPE-151aq: a "progress" report repeated verbatim is not
					// progress. This branch used to continue ABOVE the
					// identical-rejection breaker, so a repair loop emitting
					// the same report each round was invisible to it — rung
					// 154 spent eight planning provider turns re-failing one
					// interface validation with zero coordinator derivations,
					// and the breaker never saw a single repetition. Both
					// branches now feed one streak.
					if reason := digitFreePlanningRejection(repairProgress.report); reason == lastRetryReason {
						identicalRetries++
					} else {
						lastRetryReason, identicalRetries = reason, 1
					}
					// PIPE-151bo: the durable per-normalized-rejection count
					// keeps the three-strike bound across cascade re-entries
					// and interleavings the in-memory streak cannot see.
					if durable := execution.durablePlanningRejectionCount(
						ctx, graphID, repairProgress.report); durable > identicalRetries {
						identicalRetries = durable
					}
					if identicalRetries >= 3 {
						diagnostic := fmt.Sprintf(
							"Adaptive planning repeated the same repair report %d times in a row; "+
								"an unchanged report is not progress, so the cascade is abandoned "+
								"rather than paid a fourth time: %s",
							identicalRetries, repairProgress.report)
						execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
						execution.recordAttemptDeath(ctx, scope,
							attemptBudget.planningSpent, "adaptive-planning", diagnostic, true)
						cascadeDegradation = diagnostic
						break
					}
					continue
				}
				var retry *adaptivePlanningRetryError
				if errors.As(phaseErr, &retry) {
					execution.say(ctx, scope, events.KindMessageFinal, retry.report)
					// PIPE-147i: non-terminal. A phase that dies ten times and
					// converges is not the same fact as one that dies once and
					// ends the run, and the two are counted separately.
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						retry.report, false)
					if reason := digitFreePlanningRejection(retry.report); reason == lastRetryReason {
						identicalRetries++
					} else {
						lastRetryReason, identicalRetries = reason, 1
					}
					// PIPE-151bo: rung 6 re-entered this cascade three times
					// and the in-memory streak started blind each time — the
					// durable count makes the recorded history bind, so a
					// re-entered cascade pays one turn, not three. Counting
					// per normalized text also closes 151br's alternating-
					// pair evasion.
					if durable := execution.durablePlanningRejectionCount(
						ctx, graphID, retry.report); durable > identicalRetries {
						identicalRetries = durable
					}
					if identicalRetries >= 3 {
						diagnostic := fmt.Sprintf(
							"Adaptive planning was rejected identically %d times in a row; "+
								"an unchanged rejection is a diagnostic the model cannot act on, "+
								"so the cascade is abandoned rather than retried a fourth time: %s",
							identicalRetries, retry.report)
						execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
						execution.recordAttemptDeath(ctx, scope,
							attemptBudget.planningSpent, "adaptive-planning", diagnostic, true)
						cascadeDegradation = diagnostic
						break
					}
					continue
				}
				var exhausted *adaptivePlanningRetryExhaustedError
				if errors.As(phaseErr, &exhausted) {
					execution.say(ctx, scope, events.KindMessageFinal, exhausted.report)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						exhausted.report, true)
					// PIPE-149b. This used to pause the run and keep the
					// worktree for a person, which means the run ends having
					// written no program. That is the same trade PIPE-147h
					// already decided the other way for the round cap: refusing
					// to use a working planner turns a partial planning failure
					// into a total run failure. A cascade that exhausted its
					// bounded retries has failed at planning, not at delivery,
					// and the requirement planner below is the path every rung
					// through 143 was delivered on.
					cascadeDegradation = exhausted.report
					break
				}
				if phaseErr != nil {
					// A DURABLE ENDING, NOT A BARE RETURN. Returning the error
					// left the task with no recorded terminal state, and the
					// finalizer then marked it recovery-required with "this run
					// returned without recording an ending, which is a defect in
					// the run rather than in the work" -- which is true, and
					// tells nobody what actually stopped planning.
					//
					// Rung 151 ended exactly that way. The reason it stopped was
					// specific and actionable (an unimplemented repair path) and
					// it survived only in the narration.
					// withUnderlyingCause, not Error(). providers.Failure renders
					// its classification and never what it wrapped, so this line
					// read "provider retry budget exhausted: provider call the
					// model failed: transport" for two consecutive rung-151
					// deaths -- naming the bucket that every unrecognised error
					// falls into and nothing about which socket closed.
					//
					// PIPE-149b: the ending is still durable and still names
					// the cause, but it is no longer the end of the RUN. Every
					// retained rung-151 pause of this shape -- a scope
					// violation, an unimplemented repair path, a strict-schema
					// refusal -- was a defect in the cascade, and pausing threw
					// away a delivery reservation that had not been touched. The
					// cascade is abandoned for this attempt and the requirement
					// planner takes the task to coding.
					cause := withUnderlyingCause(phaseErr)
					execution.say(ctx, scope, events.KindMessageFinal,
						"Adaptive planning stopped: "+cause)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning", cause, true)
					cascadeDegradation = "adaptive planning stopped: " + cause
					break
				}
				execution.say(ctx, scope, events.KindMessageFinal, report)

				// THE CASCADE ADVANCES IN-RUN. Each phase ends accepted and
				// awaiting an independent hostile review, and until now nothing
				// in production could perform one -- so the run paused here and
				// waited for a clearance no code path produced. See
				// adaptive_planning_review.go.
				//
				// A cleared frontier lets the next iteration pick up the resume
				// and dispatch the successor phase. A blocked one lets it pick
				// up the repair. Only a review that could not be performed at
				// all falls back to the pause, which is the previous behaviour
				// and the right one when there is no reviewer to ask.
				// A NAMED PHASE IS AN AUDIT, AND AN AUDIT STOPS.
				//
				// CODEFLUX_ADAPTIVE_PLANNER_STAGE_AUDIT=semantics means "take
				// the cascade as far as semantics and let me look at it". The
				// in-run review would carry it straight past the phase the
				// operator asked to inspect, which is the opposite of what the
				// mode is for. Unset and the boolean aliases run the whole
				// cascade; "full" does too, since it already means a complete
				// attempt.
				if adaptivePlanningAuditPhase != "" && adaptivePlanningAuditPhase != "full" {
					if pauseErr := execution.pauseForAdaptivePlanningReview(ctx, scope, taskID, runID); pauseErr != nil {
						return pauseErr
					}
					return nil
				}
				cleared, reviewed, reviewErr := execution.reviewCurrentPlanningFrontier(
					planningCtx, scope, runID)
				// PIPE-151cf (operator: never restart planning from substage
				// zero on a stall). A review that died on TRANSPORT is provider
				// weather, not a review verdict — rung 158 pass 2 had four
				// hostile-cleared phases abandoned to the parser because ONE
				// review turn never answered. The review is retried in place,
				// bounded; only a review that keeps dying after the retries
				// abandons the frontier.
				for reviewRetry := 0; reviewRetry < 3 &&
					reviewErr != nil && errors.Is(reviewErr, providers.ErrTransport) &&
					planningCtx.Err() == nil; reviewRetry++ {
					execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
						"The frontier review died on transport (%d of 3 retries): the cleared phases stand and the SAME review is retried in place.",
						reviewRetry+1))
					cleared, reviewed, reviewErr = execution.reviewCurrentPlanningFrontier(
						planningCtx, scope, runID)
				}
				if (reviewErr != nil || !reviewed) &&
					planningCtx.Err() != nil && ctx.Err() == nil {
					// PIPE-151bc: a review ended by the wall is the wall, not
					// an unavailable reviewer.
					diagnostic := adaptivePlanningWallClockDiagnostic()
					execution.say(ctx, scope, events.KindMessageFinal, diagnostic)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						diagnostic, true)
					cascadeDegradation = diagnostic
					break
				}
				if reviewErr != nil || !reviewed {
					// PIPE-149b: an unavailable reviewer is a reason not to
					// TRUST the cascade's frontier, not a reason to write no
					// program. The frontier is abandoned rather than promoted
					// -- an unreviewed adaptive plan never reaches coding --
					// and the requirement planner supplies the plan instead, so
					// the run's delivery reservation is spent on delivery.
					unreviewed := "the planning frontier could not be independently reviewed, so it was abandoned unpromoted"
					if reviewErr != nil {
						unreviewed += ": " + reviewErr.Error()
					}
					execution.say(ctx, scope, events.KindMessageFinal, unreviewed)
					execution.recordAttemptDeath(ctx, scope,
						attemptBudget.planningSpent, "adaptive-planning",
						unreviewed, true)
					cascadeDegradation = unreviewed
					break
				}
				if cleared {
					// The final phase's clearance promotes the compiled plan, so
					// this is also how the cascade ends: the handoff the coding
					// stage reads becomes loadable and the run continues.
					if compiled, loadErr := execution.repositories.LoadCompiledPlanningImplementation(
						ctx, graphID, taskID, runID, scope.revision); loadErr == nil {
						compiledImplementation = &compiled
						encoded, _ := json.Marshal(compiled.Plan)
						preworkContext = append(preworkContext, agentContextItem(
							"adaptive-planning/compiled-implementation.json", string(encoded)))
						break
					}
				}
				// The bound lives at the top of the loop now (PIPE-147h). It
				// used to live here and it used to pause the run: a cascade
				// that stopped advancing would otherwise spin against a paid
				// reviewer, which is true, and pausing was the right answer
				// while "out of planning budget" and "this loop is stuck" were
				// the same event.
				//
				// The partition separates them. Reaching planning's share is
				// not a stuck loop; it is planning having had its turn, with a
				// reservation for coding and verification still untouched. The
				// run continues to the requirement planner rather than keeping
				// the worktree for a person, because refusing to use a working
				// planner turns a partial planning failure into a total run
				// failure -- and that total failure is the whole of what the
				// retained August runs produced.
			}
		}
	}
	if plannerOnly {
		if compiledImplementation == nil {
			return errors.New("planner-only run stopped without a promoted compiled plan; coding fallback is disabled")
		}
		graphID := "planning-" + scope.taskID.String() + "-" + runID.String()
		if err := execution.pauseAfterAdaptivePlanningPromotion(
			ctx, scope, taskID, runID, graphID, compiledImplementation.Plan.GraphRevision,
		); err != nil {
			return err
		}
		return nil
	}
	var steps []agentloop.PlanStep
	var planningNote string
	var selectedPlanningRoute planningRoute
	if compiledImplementation != nil {
		scope.compiledPlan = &compiledImplementation.Plan
		steps = executionStepsFromCompiledPlan(compiledImplementation.Plan)
		planningNote = fmt.Sprintf("loaded reviewed adaptive plan %s revision %d with graph sha256 %s", compiledImplementation.Plan.GraphID, compiledImplementation.Plan.GraphRevision, compiledImplementation.GraphSHA256)
		selectedPlanningRoute = planningRoute{Rung: "deterministic-compiled-handoff", ConfiguredRung: "deterministic-compiled-handoff", PolicyVersion: compiledImplementation.Plan.CompilePolicyID, Basis: "sealed-adaptive-planning-frontier", SemanticCompleteness: "typed-reviewed", TaskIntentConsistency: "reviewed", StructuralGrounding: "checked", Accepted: true}
		if len(steps) == 0 && len(compiledImplementation.Plan.Units) > 0 {
			// A compiled plan whose every unit was filtered out — a planner
			// that chose non-Go paths (rung 1 pass 5 planned main.py and
			// test_main.py) — is a plan with nothing executable in it, and
			// carrying it forward crashes recordDurablePlan on an empty
			// scope. The plan is abandoned FOR THIS RUN with the reason
			// said out loud, and the requirement planner supplies the steps,
			// exactly like a cascade degradation.
			unitPaths := make([]string, 0, len(compiledImplementation.Plan.Units))
			for _, unit := range compiledImplementation.Plan.Units {
				unitPaths = append(unitPaths, unit.Path)
			}
			execution.say(ctx, scope, events.KindMessageFinal,
				"The reviewed adaptive plan's units carry no executable Go "+
					"step ("+strings.Join(unitPaths, ", ")+"); the plan is "+
					"abandoned for this run and the requirement planner "+
					"supplies the steps instead.")
			compiledImplementation = nil
			scope.compiledPlan = nil
			steps, planningNote, selectedPlanningRoute = execution.planFromRequirement(
				ctx, scope.worktree, scope.requirement, preworkContext)
		}
	} else {
		steps, planningNote, selectedPlanningRoute = execution.planFromRequirement(ctx, scope.worktree, scope.requirement, preworkContext)
		if cascadeDegradation != "" {
			// PIPE-149b. Said in the same voice PIPE-147h uses for the round
			// cap, and for the same reason: a weaker plan reported as a weaker
			// plan is the whole difference between a firewall and a skipped
			// gate. The run delivers, and the record says the delivery was
			// planned by the requirement planner because the cascade failed.
			//
			// PIPE-149j: the abandonment must not also cost the run the
			// cascade's FILE LAYOUT. When the retained frontier carries an
			// accepted execution decomposition, its paths replace the
			// requirement planner's two-file default — the layout is the one
			// thing a structural check fails a degraded run on, and the one
			// thing the coding loop can carry without any planning authority
			// attached. Everything else about the degradation is unchanged.
			layout, digest := execution.recoverAbandonedCascade(ctx, scope, runID)
			// PIPE-151f: the findings survive independently of whether a
			// digest or layout does -- they were confirmed by the hostile
			// review, which is more authority than anything else the
			// abandoned cascade holds.
			if findings, findingsErr := execution.repositories.ListConfirmedUnresolvedPlanningFindings(
				ctx, "planning-"+scope.taskID.String()+"-"+runID.String(),
			); findingsErr == nil && len(findings) > 0 {
				scope.confirmedFindings = findings
				execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
					"%d confirmed hostile-review finding(s) survive the abandoned cascade and constrain this run.",
					len(findings)))
			}
			if digest != "" {
				// PIPE-149ae: the planner stays useful without the gate. The
				// accepted phases' knowledge rides to coding as unreviewed
				// guidance; authority stays with the acceptance example.
				scope.planningDigest = digest
			}
			layoutOrigin := "recovered from the abandoned cascade's accepted execution decomposition"
			if len(layout) == 0 {
				// The cascade died before an execution decomposition existed
				// (pass 23: interface repair). The requirement's own structure
				// prose is the next-best authority on the layout — better than
				// a hardcoded two-file default that fails a multi-package
				// requirement before any generated line is judged.
				layout = layoutFromRequirementStructure(scope.requirement)
				layoutOrigin = "derived from the requirement's own package structure prose"
			}
			if len(layout) > 0 {
				steps = agentPlanStepsForFiles(scope.worktree, scope.requirement, layout)
				planningNote += fmt.Sprintf(" (file layout %s: %d file(s))",
					layoutOrigin, len(layout))
			}
			planningNote += " (the six-phase cascade was abandoned unpromoted and " +
				"this plan is the requirement planner's, not a hostile-reviewed " +
				"adaptive frontier: " + cascadeDegradation + ")"
			selectedPlanningRoute.Basis = "requirement-planner-after-cascade-degradation"
			selectedPlanningRoute.SemanticCompleteness = "unknown-not-measured"
			selectedPlanningRoute.TaskIntentConsistency = "unknown-not-measured"
			execution.say(ctx, scope, events.KindMessageFinal, planningNote)
		}
		if attemptBudget.planningCapReached() {
			// PIPE-147h. The plan reaching coding is the requirement planner's,
			// not a reviewed adaptive plan, and the difference is stated rather
			// than left for a reader to infer from a route name. A weaker plan
			// reported as a weaker plan is the whole difference between a
			// firewall and a skipped gate.
			planningNote += " (adaptive planning reached its share of the attempt " +
				"and this plan is the requirement planner's, not a hostile-reviewed " +
				"adaptive frontier)"
			selectedPlanningRoute.Basis = "requirement-planner-after-planning-cap"
			selectedPlanningRoute.SemanticCompleteness = "unknown-not-measured"
			selectedPlanningRoute.TaskIntentConsistency = "unknown-not-measured"
			execution.say(ctx, scope, events.KindMessageFinal, planningNote)
		}
	}
	steps = initialTaskPlanSteps(steps)
	if !selectedPlanningRoute.Accepted {
		ledger.record(ctx, pipeline.StageAtomicInstructions, pipeline.StateFailed,
			planningNote, map[string]any{
				"planning_rung":              selectedPlanningRoute.Rung,
				"planning_difficulty_score":  selectedPlanningRoute.DifficultyScore,
				"planning_routing_basis":     selectedPlanningRoute.Basis,
				"planning_prompt_provenance": selectedPlanningRoute.PromptProvenance,
				"planning_usage":             selectedPlanningRoute.PlanningUsage,
				"structural_grounding":       "failed",
				"semantic_completeness":      "unknown-not-measured",
				"task_intent_consistency":    "unknown-not-measured",
			})
		return fmt.Errorf("planning gate did not hold: %s", planningNote)
	}
	planningEvidence := map[string]any{
		"planning_rung":              selectedPlanningRoute.Rung,
		"configured_planning_rung":   selectedPlanningRoute.ConfiguredRung,
		"planning_routing_policy":    selectedPlanningRoute.PolicyVersion,
		"planning_difficulty_score":  selectedPlanningRoute.DifficultyScore,
		"planning_routing_basis":     selectedPlanningRoute.Basis,
		"semantic_completeness":      selectedPlanningRoute.SemanticCompleteness,
		"task_intent_consistency":    selectedPlanningRoute.TaskIntentConsistency,
		"structural_grounding":       selectedPlanningRoute.StructuralGrounding,
		"planning_prompt_provenance": selectedPlanningRoute.PromptProvenance,
		"planning_usage":             selectedPlanningRoute.PlanningUsage,
		"planning_accepted":          selectedPlanningRoute.Accepted,
		"steps":                      len(steps),
		// PIPE-147h: the partition and its consumption, with reserved-unspent
		// kept separate from spent. Collapsed into one figure, a run that
		// finished and a run whose coding never started read the same.
		"attempt_round_budget": attemptBudget.evidence(),
		// PIPE-147f: which planning shape this run took, and the three numbers
		// that chose it. Present on both branches so a slow run can be asked
		// why it took the full cascade.
		"planning_profile_selection": planningProfile.provenance(),
		"prework_reuse":              preflight.evidence(),
		"verified_memory":            verifiedMemory.evidence(),
		"preventive_lessons":         preventiveLessons.evidenceForSurface(memorySurfacePlanning, scope.requirement),
		// MEM-043: what the three lanes jointly spent, and which lane lost
		// if any did. Each lane's own evidence reports what it selected;
		// only this reports what the window could actually carry.
		"memory_context":            planningMemory.evidence(),
		"llm_memory_surface_policy": llmMemoryPolicyEvidence(),
	}
	// The profile decision, alongside the rung it did or did not spend. Merged
	// rather than nested so a reader scanning the row for "why did this plan
	// look like that" finds the answer at the same level as the rung.
	for key, value := range planningProfileEvidence(selectedPlanningRoute) {
		planningEvidence[key] = value
	}
	// A CONFIGURED PLANNER THAT CONTRIBUTED NOTHING IS SAID OUT LOUD. Recorded
	// on the stage and spoken once, because the failure mode is silence: the
	// parser keeps producing runnable plans, the run keeps passing, and the
	// planner stays down.
	if advisory := planningDegradationAdvisory(selectedPlanningRoute); advisory != "" {
		planningEvidence["planning_degradation_advisory"] = advisory
		execution.say(ctx, scope, events.KindMessageFinal, advisory)
	}
	ledger.satisfied(ctx, pipeline.StageAtomicInstructions, planningNote,
		planningEvidence)

	// The diagram is built from the same facts the run produces, as it produces
	// them, so the panel fills in while the work happens rather than after. The
	// recorder is attached to the scope before anything copies the scope: it was
	// attached afterwards, so every tool call saw a scope with no recorder and
	// drew nothing.
	recorder := newAgentGraphRecorder(ctx, execution.graphs, execution.repositories,
		scope.projectID, taskID, scope.requirement)
	scope.graph = recorder

	// The plan is recorded before anything is drawn from it: every operation the
	// diagram shows binds to a plan revision, so a run with no durable plan can
	// draw nothing it did.
	if compiledImplementation != nil {
		if err := execution.approveCompiledDurablePlan(ctx, scope.taskID); err != nil && !errors.Is(err, storage.ErrNotFound) {
			return err
		}
	}
	plan, planErr := execution.recordDurablePlan(ctx, scope, steps, 1)
	if planErr != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"The plan could not be recorded, so this run will not be diagrammed: "+
				planErr.Error())
		ledger.failed(ctx, pipeline.StageAtomicInstructions, planErr.Error())
		return planErr
	}
	// The run then adopts the recorded plan's own step identities. Two
	// vocabularies for one plan meant every tool call, journal entry, and drawn
	// operation named a step the stored plan had never heard of, and the store
	// refused each of them.
	steps = adoptDurablePlanSteps(steps, plan)
	// R36-SPINE-008: the pre-synthesis acceptance-oracle baseline is captured
	// and durably recorded here, immediately before materializePlannedLayout
	// below makes this run's first change to the worktree -- the worktree is
	// still exactly at scope.revision with nothing uncommitted on top of it,
	// which is what CaptureBaseRevisionSuiteResult (PIPE-136) requires and
	// checks for itself. Recovery reads this back through
	// RecoveredPreSynthesisAcceptanceOracleSuite rather than re-deriving it
	// from a compiled plan or a worktree a crash may have already moved past
	// this revision.
	//
	// Best effort: a run's own regression oracle (PIPE-039) already falls
	// back honestly to "nothing to compare against" when no baseline was
	// recorded, so a capture failure here — a base revision that itself does
	// not build, a worktree this check finds already dirty — is traced and
	// the run continues rather than failing outright over an oracle a normal
	// run does not strictly require to make progress.
	if requirementAnalysis, analysisErr := storage.AnalyzeTaskRequirement(
		scope.requirement,
	); analysisErr == nil {
		if requirementRevision, revisionErr := execution.ensureTaskRequirement(
			ctx, scope, requirementAnalysis,
		); revisionErr == nil {
			if _, baselineErr := CaptureAndRecordPreSynthesisAcceptanceOracleBaseline(
				ctx, execution.repositories, execution.mediatedVerificationStageRunner,
				scope.worktree, scope.revision, taskID, runID, requirementRevision,
			); baselineErr != nil {
				tracef("baseline", "pre-synthesis acceptance-oracle baseline "+
					"could not be captured: %v", baselineErr)
			}
		}
	}
	// The files this run writes, decided once.
	//
	// Every later attempt rebuilds its steps so the step kinds can follow the
	// filesystem — attempt one creates a file, attempt three patches the file
	// attempt one wrote. What must not follow anything is which files they are.
	fileLayout, layoutErr := materializePlannedLayout(scope.worktree, steps)
	if layoutErr != nil {
		ledger.failed(ctx, pipeline.StageDecompositionCover,
			"the planned file layout could not be materialized: "+layoutErr.Error())
		return layoutErr
	}
	if planErr == nil {
		ledger.satisfied(ctx, pipeline.StageAtomicInstructions,
			"the request was split into the plan steps the run carried out",
			map[string]any{
				"steps":         len(steps),
				"plan_revision": plan.Revision,
			})
	} else {
		ledger.failed(ctx, pipeline.StageAtomicInstructions, planErr.Error())
	}
	// Every file the request named must be covered by a step, and no step may
	// name a file the request did not. The first half catches work that was
	// asked for and silently dropped; the second catches a step invented for a
	// file nobody wants, which is how a run came to write a stray file at the
	// repository root and then refuse its own writes as out of scope.
	uncovered, unasked := decompositionGaps(scope.requirement, steps)
	ledger.require(ctx, pipeline.StageDecompositionCover,
		len(uncovered) == 0 && len(unasked) == 0,
		decompositionDetail(uncovered, unasked),
		map[string]any{
			"steps": len(steps), "uncovered": uncovered, "unasked": unasked,
			"deterministic_file_layout": fileLayout.evidence(),
		})

	execution.publishPlan(ctx, scope, steps)
	recorder.declarePlan(ctx, plan, graphPlanStepsOf(steps))
	execution.reportGraphFailure(ctx, scope, recorder)

	// The run is bound to the plan it is carrying out before it does anything.
	// That binding is the execution root everything else attributes to: a tool
	// record naming an unbound run is refused, and correctly, because nothing
	// could then say which plan the tool was run for.
	if _, bindErr := execution.repositories.BindRunPlan(
		ctx, storage.BindRunPlan{
			RunID: runID, TaskID: taskID, PlanRevision: plan.Revision,
			IdempotencyKey: agentExecutionKey("agent-run-plan-", runID.String()),
		},
	); bindErr != nil {
		execution.say(ctx, scope, events.KindMessageFinal,
			"This run could not be bound to its plan, so no model or tool work "+
				"will begin: "+bindErr.Error())
		ledger.failed(ctx, pipeline.StageAtomicInstructions,
			"the run could not bind the exact plan: "+bindErr.Error())
		return bindErr
	}

	// A worker may exit after its last successful validation tool call but
	// before the post-loop gates and completion candidate are retained. On a
	// resume, the durable plan then already says every exact step is validated.
	// Sending that tree back through the coding model is both unnecessary and
	// unsafe: it gives a new turn write authority over a candidate that only
	// needs its coordinator-owned final build and test. Treat this as a
	// finalize-only continuation. The final gates below still rebuild and test
	// the exact current tree; this merely prevents another provider turn.
	finalizeOnly := execution.allPlanStepsValidated(ctx, runID, steps)

	worktreeTools, err := NewWorktreeToolExecutor(scope.worktree, execution.redactor, nil)
	if err != nil {
		return err
	}
	var tools agentloop.ToolExecutor = certifiedCandidateFreezeExecutor{
		inner: worktreeTools, states: execution.repositories, taskID: taskID,
	}
	router, err := NewPolicyAuthorityRouter(
		agentPermissionPolicy(taskID, scope.worktree), 1,
		strings.Repeat("0", 64),
	)
	if err != nil {
		return err
	}
	permissionDecisions, err := execution.repositories.ListPermissionDecisions(ctx, taskID)
	if err != nil {
		return fmt.Errorf("read durable tool authority: %w", err)
	}
	if err := router.ConfigureDurableDecisions(permissionDecisions); err != nil {
		return err
	}
	// AUDIT-015: allow-once grants are spent durably at the moment they
	// authorize. Without this the read side skips used grants that nothing
	// ever marks used, which is allow-always wearing allow-once's name.
	router.ConfigureOnceConsumption(
		execution.repositories.UseOncePermissionDecision)
	var authority agentloop.AuthorityRouter = router
	if execution.pipelineTuningAutoApprove {
		authority = pipelineTuningAuthorityRouter{inner: router}
	}
	narrator := &narratingExecutor{
		inner: tools, execution: execution, scope: scope, ctx: ctx,
		worktree: scope.worktree, layout: fileLayout,
	}
	// The loop is rebuilt rather than mutated when the run escalates: the model
	// is a dependency it is constructed with, and reaching in to swap it would
	// leave the journal naming the model that produced the earlier turns as
	// though it had produced the later ones too.
	//
	// AUDIT-020: PlanSteps is durable, not the no-op journal the loop's other
	// optional ports still use. Every step transition the loop makes is what
	// RepairCompletionService.PrepareCompletion's evidence chain later reads
	// back through ListPlanStepStates, so this is the one port here that has
	// to be real for a run to ever become reviewable.
	//
	// AgentExecutionPersistence already existed, fully implemented and tested,
	// with no production caller of its own — the same defect class as
	// PrepareCompletion itself. It also implements ToolJournal, but that half
	// is not reused here: journal (agentToolJournal, below) additionally plans
	// each tool's model request before recording the tool against it, which
	// this type does not do, so swapping the tool journal too would break
	// attribution rather than fix it. Only PersistPlanStepTransition is used,
	// through the narrower PlanStepStore port.
	var planSteps agentloop.PlanStepStore = agentNoDurableJournal{}
	if persistence, persistenceErr := NewAgentExecutionPersistence(
		execution.repositories,
	); persistenceErr == nil {
		planSteps = persistence
	}
	// The durable checkpoint boundaries, when the application wired the real
	// adapter (buildAgentExecution). Run provenance is recorded at run start
	// (agent_run_provenance.go) precisely so this capture path can read the
	// run configuration it snapshots.
	var loopCheckpointStore agentloop.CheckpointStore = agentNoDurableJournal{}
	var loopPlanApprovedStore agentloop.PlanApprovedCheckpointStore = agentNoDurableJournal{}
	if execution.loopCheckpoints != nil {
		loopCheckpointStore = execution.loopCheckpoints
		loopPlanApprovedStore = execution.loopCheckpoints
	}
	var journals []*agentToolJournal
	buildLoop := func(model agentloop.FixedModel) (*agentloop.ExecutionLoop, error) {
		// Registration and journaling belong to the selected model, not to the
		// model the run happened to start on. A rebuilt loop after escalation
		// must not write Terra/Sol actions under Luna's identity and prices.
		registration, registrationErr := execution.registerProvider(ctx, model)
		if registrationErr != nil {
			return nil, fmt.Errorf("register the run provider before model I/O: %w",
				registrationErr)
		}
		journal := newAgentToolJournal(execution.repositories, execution.redactor,
			taskID, runID, registration, model.Identity())
		journals = append(journals, journal)
		narrator.journal = journal
		return agentloop.NewExecutionLoop(agentloop.LoopDependencies{
			Model: model, Authority: authority, Tools: narrator,
			Journal: journal, PromptProjections: journal,
			TurnReplies: journal, PlanSteps: planSteps,
			Checkpoints:             loopCheckpointStore,
			PlanApprovalCheckpoints: loopPlanApprovedStore,
			Control:                 agentActiveControl{},
			Interrupts:              agentActiveControl{},
			// Re-read the files the run may change, for the rounds after one
			// of them has been written. The loop holds the context it was
			// given; only this side can read the worktree it came from.
			RefreshContext: func(context.Context) []agentloop.RepositoryContextItem {
				return patchContextItems(scope.worktree, steps)
			},
		})
	}
	implementationRung := implementationStartingRung(execution.settings, selectedPlanningRoute)
	implementationModel := execution.model
	if implementationRung != execution.settings.FirstRung() && execution.escalate != nil {
		implementationModel, err = execution.escalate(implementationRung)
		if err != nil {
			return fmt.Errorf("build the planned implementation floor %s: %w",
				implementationRung, err)
		}
	}
	var loop *agentloop.ExecutionLoop
	if !finalizeOnly {
		loop, err = buildLoop(implementationModel)
		if err != nil {
			return err
		}
	} else {
		execution.say(ctx, scope, events.KindMessageFinal,
			"All durable plan steps are already validated; resuming with final build and test only.")
	}

	maximumCost, err := providers.NewExactAmount("USD", 500, 100)
	if err != nil {
		return err
	}

	// A run gets more than one attempt. One edit step allows one write, so a
	// first attempt that writes a file and then watches its own tests fail has
	// nowhere left to fix it: it can see the failure and cannot act on it. Each
	// further attempt gets a fresh plan for the same files and is told exactly
	// what the last one broke, which is what a person would do.
	var outcome agentloop.LoopOutcome
	if finalizeOnly {
		outcome.Kind = agentloop.OutcomeValidationComplete
	}
	var assembled error
	var assemblyStarted time.Time
	// reviewed keeps the adversarial pass to one round. It asks a question no
	// gate asks, and asking it every attempt would turn a bounded loop into an
	// argument about taste.
	reviewed := false
	// casesAsked keeps the synthesised-case request to one round, for the same
	// reason the review is kept to one: it is a bounded ask, not a standard
	// nothing can ever finally meet.
	//
	// The variable was removed when three refinement passes were consolidated
	// into one review, and this comment outlived it. The stage kept reporting
	// untried cases exactly as before, so nothing looked wrong — but no run
	// could act on it, and rung 5 recorded twenty-one untried cases it was
	// never once asked about. A stage that can only accuse is worse than no
	// stage: a reader cannot tell an unfixed defect from an unaskable one.
	// The last state of the worktree that was known good, kept beside it so
	// nothing the run does can see or edit its own safety net.
	checkpoint := newVerifiedCheckpoint(scope.worktree)
	var bestOutstanding outstanding
	bestFrontierKnown := false

	caseRounds := 0
	documentationRounds := 0
	coverageRounds := 0
	coverageFingerprint := ""
	propertyRounds := 0
	// adversarialRounds is how many times this run has been shown the ways it
	// mishandles input nobody intended.
	adversarialRounds := 0
	// mutationRounds is how many times this run has been shown the deliberate
	// defects its tests did not notice.
	mutationRounds := 0
	// Target creation and executable finding repair have independent budgets:
	// spending the former is what makes the latter possible.
	fuzzTargetRounds := 0
	fuzzRepairRounds := 0
	// How many rounds have actually shown each repair category to the model,
	// so band selection rotates instead of starving everything past the first
	// two in declared order.
	repairPresentations := map[string]int{}
	// The circuit breaker's state: how many identical infrastructure failures
	// have happened in a row, against what, and whether it has opened.
	// carriedAdvisories are the criticisms this run will finish with rather
	// than keep spending attempts on. Which ones those are is decided by the
	// finding ledger below, from what has already been tried.
	var carriedAdvisories []adversarialFinding
	reviewRounds := 0
	// What has been asked for and what came of it, across attempts. Without it
	// a run resends the same prose and hopes.
	reviewLedger := newFindingLedger()
	unrecognisedLoopErrors := 0
	unjustifiedDirectionRetries := 0
	// The machinery's own allowance, separate from the work's and never
	// refunded, and the ruling that ends the run when it is spent.
	infrastructure := newInfrastructureBudget()
	var providerCircuit circuitDecision
	// Transport-failure pressure on the current rung, for the codex
	// backoff path's step-down; see the comment at its use.
	transportFailureRung := ""
	transportFailuresOnRung := 0
	// unfinished is what the run still owed when it ran out of attempts, so
	// the completion message can say so instead of claiming to be done.
	unfinished := ""
	sentBackBecause := "the tests did not pass"
	failure := ""
	// The semantic frontier is deliberately separate from the instruction the
	// next attempt reads. An attempt can fail to land a valid tool call while
	// repairing that frontier; the tool failure adds execution guidance, but it
	// must not replace the open obligation or reset its escalation history.
	activeRepairGate := ""
	activeRepairInstruction := ""
	activeRepairBecause := ""
	attempts := 0
	// The tracker watches for a run repeating itself rather than converging,
	// and moves it up the model ladder when it is. sendBack routes every way a
	// run is returned through it, so there is one place that knows a run is
	// stuck and one place that decides what to do about it.
	progress := newConvergenceAt(execution.settings, implementationRung)
	progress.rungHint = execution.lessonRungHint(ctx, scope)
	// awaitingApproval stops the loop when the ladder's next step is one this
	// machine will not take on its own.
	awaitingApproval := ""
	// sendBackInfrastructure records an attempt lost to the machinery rather
	// than to the work.
	//
	// Kept apart from sendBack on purpose, and not merely renamed. A provider
	// that would not answer used to arrive at the assembly gate — the gate that
	// means "the code does not compile" — because that was the closest name to
	// hand, and three consequences followed from the mislabelling. It counted
	// toward the stall that drives escalation, so a closed socket bought a more
	// expensive model, which is money spent on the wrong remedy. It was written
	// down as a lesson, so the project learned something about its own code
	// from an outage. And it charged an attempt, so a run two gates from
	// finished could die of a transport blip.
	//
	// None of those follow here. The worktree did not change, the model formed
	// no judgement, and there is nothing to learn.
	// Whether the review that is sending work back found only blind spots,
	// which decides whether the next attempt is a tests-only round.
	blindSpotsOnlyThisRound := false
	// The findings this send-back is about, so the scope can be derived from
	// them rather than from the gate's one word.
	var roundFindings []adversarialFinding
	// convergenceAsked overrides only the fingerprint input for a combined
	// deterministic batch. The complete instruction is still narrated,
	// learned, and sent to the model; this isolates compatible enrichment from
	// the blocking-debt identity used to decide whether work is stalled.
	convergenceAsked := ""

	// The acceptance examples every instruction carries, so a run correcting
	// one thing cannot quietly break the one thing that defines done.
	acceptanceGuard := acceptanceInvariant(
		parseAcceptanceExamples(scope.requirement))

	// One ruling per provider failure, taken before anything is said or done.
	//
	// The old shape scattered the decision: a counter here, a checkpoint test
	// there, a message printed before either had been consulted. It could say
	// "Trying again" and finalise on the next line, and it tied opening the
	// breaker to holding a checkpoint — so the case with no verified work, the
	// one where stopping matters most because there is nothing to fall back
	// on, was the case that kept going.
	sendBackInfrastructure := func(refusal error, instruction string) {
		decision := decideCircuit(
			refusal, infrastructure, checkpoint.taken, time.Now())
		// The refusal's own text goes in the line, because the classification
		// alone cannot be acted on. "retry-budget-exhausted" says the adapter
		// gave up and not what it gave up on, so a run killed by a provider is
		// indistinguishable from a run killed by a bad request until somebody
		// reproduces it — three ladder runs on 2026-08-03 died here and the
		// trace named neither a status code nor a message.
		//
		// And the text alone is still not the error. providers.Failure renders
		// as "provider <operation> failed: <kind>" and never its cause, so the
		// line said "transport" — which is also the bucket every unrecognised
		// error falls into — while the socket-level message that would say
		// whether it was a reset, a TLS failure or an EOF sat one Unwrap away.
		tracef("infra", "gate=provider-availability outcome=%s "+
			"disposition=%s worktree_changed=false budget=%d because=%s",
			providerOutcomeOf(refusal), decision.Disposition,
			infrastructure.AttemptsRemaining,
			traceOneLine(withUnderlyingCause(refusal), 320))
		failure = instruction
		sentBackBecause = "the provider did not answer"
		// The work's budget is refunded because the run learned nothing. The
		// infrastructure allowance is not, and it is the one that terminates.
		progress.refund()
		if decision.Open {
			// What this run learned about the provider is worth more than one
			// run. Twenty tasks discovering the same dead provider one full
			// timeout at a time is twenty times the wait for one fact.
			//
			// Recorded before the step-down below, so the escalation that put
			// the run here cannot immediately put it back.
			if decision.Disposition != circuitFailConfiguration {
				sharedProviderHealth.recordExhausted(
					progress.currentModel(), decision.Reason, time.Now())
			}
			// A rung the run climbed to is one it can climb back down from.
			//
			// The rung below was answering minutes ago — it is where every
			// attempt so far was made — so a provider failure on the rung above
			// says the escalation is unavailable, not that the run is. Stopping
			// here throws away a run that was still making progress because a
			// socket closed on the one request it made at the new rung. Ladder
			// rung 15 on 2026-08-04 died that way in four of five passes, each
			// on the first request after moving up.
			//
			// Only downward, and only to a rung this run has already used, so
			// this cannot become a way to spend attempts on a model the run was
			// never granted. If the run never escalated there is nowhere to go
			// and the circuit opens exactly as before.
			if stepped, why := progress.stepDown(); stepped {
				tracef("infra", "stepping back to %s — %s",
					progress.currentRung(), why)
				execution.say(ctx, scope, events.KindMessageFinal,
					"The stronger model did not answer, so I am continuing on "+
						progress.currentRung()+".")
				return
			}
			providerCircuit = decision
		}
		// The codex backoff path never opens the circuit, which also removed
		// the step-down that used to ride on it — so a run escalated to a
		// hang-prone rung sat there absorbing four-minute hangs forever. Per
		// RUNG, not consecutive: the pass-38 resume alternated a 27-second
		// write with a four-minute hang, so every success reset a
		// consecutive counter while terra stayed 4-of-5 hung. Three
		// transport failures on the same rung take the only-downward step
		// the circuit path takes, with the same guarantee: on the floor
		// rung there is nowhere to go and nothing changes.
		if !decision.Open && usesCodexExecTransport() {
			if rung := progress.currentRung(); rung != transportFailureRung {
				transportFailureRung, transportFailuresOnRung = rung, 0
			}
			transportFailuresOnRung++
			if transportFailuresOnRung >= 3 {
				if stepped, why := progress.stepDown(); stepped {
					transportFailureRung = progress.currentRung()
					transportFailuresOnRung = 0
					tracef("infra", "stepping back to %s — %s",
						progress.currentRung(), why)
					execution.say(ctx, scope, events.KindMessageFinal,
						"The stronger model keeps failing in transport, so I "+
							"am continuing on "+progress.currentRung()+".")
				}
			}
		}
		if decision.RetryAfter > 0 {
			select {
			case <-ctx.Done():
			case <-time.After(decision.RetryAfter):
			}
		}
	}

	var structuredRepairFacts map[string]any
	sendBack := func(gate string, instruction string, because string) {
		tracef("sendback", "gate=%s because=%s", gate, because)
		// What the next attempt may touch, decided from the gate rather than
		// from the prose. The prose is what the model reads; the gate is what
		// the coordinator decided, and the two can drift.
		// What the next attempt may touch, derived from what it is being asked
		// to fix. The gate is one word about a whole review: rung 6's review
		// found a real defect in main and the next attempt was restricted to
		// test files, because the rule keyed on the gate and the finding knew
		// better.
		narrator.permitted = scopeOfNextAttempt(gate, blindSpotsOnlyThisRound)
		if len(roundFindings) > 0 {
			narrator.permitted = scopeForFindings(roundFindings)
		}
		if narrator.permitted != editAnything {
			tracef("sendback", "  next attempt may edit: %s",
				narrator.permitted)
		}
		// Appended rather than woven in, so it reads as a constraint on the
		// instruction rather than as another item in it.
		if acceptanceGuard != "" && !strings.Contains(instruction, "must remain true") {
			instruction += acceptanceGuard
		}
		// Every refusal is something this project has now learned. Written
		// down here rather than at the end, because a run that dies later
		// still learned it, and a lesson only a surviving run records is a
		// lesson the worst runs never contribute.
		// The rung THIS attempt actually ran on, captured before anything
		// below might move progress to a new one for the NEXT attempt
		// (MEM-002: the transition records what happened to the attempt
		// that just ran, not what the next one will run on). The lessons
		// record it too: it is the rung this failure class was OBSERVED on,
		// which is what the smart escalation bypass reads back.
		rung := progress.currentModel()
		execution.recordRunLesson(ctx, scope, gate, because, instruction, rung)
		execution.recordFrontierLessons(ctx, scope, gate, because, instruction,
			structuredRepairFacts, rung)
		traceBlock("instruct", "what the next attempt is told:", instruction)
		failure = instruction
		sentBackBecause = because
		activeRepairGate = gate
		activeRepairInstruction = instruction
		activeRepairBecause = because
		// The stall is judged on why the work came back, not on the prose
		// telling the model about it.
		//
		// This recorded the whole combined instruction, which opens with
		// "There are N things still outstanding" and then lists whichever
		// gates are outstanding now. Its first four hundred characters — the
		// part the fingerprint keeps — therefore changed whenever the set of
		// gates changed, which is exactly what happens while a run fixes some
		// and not others. A failure that repeated every other attempt never
		// looked repeated, so the stall never reached its threshold and the
		// ladder never escalated. Ladder rung 2 asked for the same doc comment
		// six times on the lowest rung with three better ones available.
		//
		// The reason is short, stable, and is what a person would call the
		// failure: "it did not compile", "the work was not finished". Two
		// attempts that came back for the same reason are a repeat even when
		// the surrounding list has moved on.
		askedFingerprint := instruction
		if convergenceAsked != "" {
			askedFingerprint = convergenceAsked
			convergenceAsked = ""
		}
		// The durable gate names the combined verifier phase, while routing
		// follows the actual unresolved categories. A coverage/benchmark tail
		// must not inherit an expensive semantic rung merely because it was
		// discovered by deterministic-refinement.
		routingGate := routeGateForFrontier(gate, structuredRepairFacts)
		decision := progress.record(routingGate, because, askedFingerprint)
		threshold := exactFailureThreshold(gate, execution.settings.StallBeforeEscalation)
		// A gate a project has pinned to a particular rung selects it for the
		// attempt it is sending back, whatever the ladder has reached. It only
		// ever moves upward, so a pin cannot undo an escalation a run earned.
		if pinned := execution.settings.RungForStage(
			gate, progress.currentModel(),
		); pinned != progress.currentModel() && decision.Escalated == "" {
			decision.Escalated = pinned
			decision.Why = "this project pins " + gate + " to " + pinned +
				", so the next attempt runs there"
		}
		outcome := storage.EpisodeAttemptOutcomeSentBack
		nextModel := decision.Routed
		if decision.Escalated != "" {
			nextModel = decision.Escalated
		}
		for key, value := range observeAdaptiveRouting(
			execution.settings, rung, nextModel, routingGate, progress.repeats,
			structuredRepairFacts,
		) {
			if structuredRepairFacts == nil {
				structuredRepairFacts = map[string]any{}
			}
			structuredRepairFacts[key] = value
		}
		transitionTelemetry := attemptTransitionTelemetry{
			Rationale: decision.Why,
			NextRung:  nextModel,
			ProgressVector: ledger.repairProgressVector(
				gate, because, progress.repeats, threshold, structuredRepairFacts),
		}
		structuredRepairFacts = nil
		if transitionTelemetry.Rationale == "" {
			transitionTelemetry.Rationale = "the unresolved frontier remains actionable on the current model"
		}
		if transitionTelemetry.NextRung == "" {
			transitionTelemetry.NextRung = progress.currentModel()
		}
		switch {
		case nextModel != "" && execution.settings.NeedsApproval(nextModel):
			// Stopped rather than climbed. There is no resume: the run ends
			// here and is started again once the rung is allowed, which is
			// stated plainly because a person told "waiting for approval"
			// would reasonably expect it to carry on by itself.
			awaitingApproval = nextModel
			outcome = storage.EpisodeAttemptOutcomeAwaitingApproval
			execution.say(ctx, scope, events.KindMessageFinal,
				approvalRequest(nextModel, gate, instruction, progress))
		case nextModel != "" && execution.escalate != nil:
			if decision.Escalated != "" {
				outcome = storage.EpisodeAttemptOutcomeEscalated
			}
			stronger, buildErr := execution.escalate(nextModel)
			if buildErr != nil {
				transitionTelemetry.NextRung = progress.currentModel()
				transitionTelemetry.Rationale += "; the requested rung could not be constructed, so routing stayed on the current rung"
				execution.say(ctx, scope, events.KindMessageFinal,
					"This run is stuck and the stronger model could not be "+
						"built, so it continues on "+progress.currentModel()+
						": "+buildErr.Error())
				execution.recordAttemptTransitionWithTelemetry(ctx, episode, attempts, gate, instruction, rung, outcome, transitionTelemetry)
				return
			}
			rebuilt, loopErr := buildLoop(stronger)
			if loopErr != nil {
				transitionTelemetry.NextRung = progress.currentModel()
				transitionTelemetry.Rationale += "; the requested rung loop could not be constructed, so routing stayed on the current rung"
				execution.say(ctx, scope, events.KindMessageFinal,
					"This run is stuck and could not be moved to a stronger "+
						"model: "+loopErr.Error())
				execution.recordAttemptTransitionWithTelemetry(ctx, episode, attempts, gate, instruction, rung, outcome, transitionTelemetry)
				return
			}
			loop = rebuilt
			if decision.Escalated != "" {
				// A genuinely stronger model gets its asks back. The round
				// backstops exist because "a model told three times what a
				// property test is will not write one on the fourth telling" —
				// a rationale about one model's ceiling, not about the run.
				// Left unreset, a category whose backstop the cheap model
				// exhausted went permanently silent while its gate stayed hard
				// at finalization: the run escalated, spent the stronger
				// model's whole budget on other debt, and failed on work the
				// stronger model was never once asked to do.
				caseRounds, documentationRounds, propertyRounds = 0, 0, 0
				coverageRounds, adversarialRounds, mutationRounds = 0, 0, 0
				fuzzTargetRounds, fuzzRepairRounds = 0, 0
				repairPresentations = map[string]int{}
			}
			execution.say(ctx, scope, events.KindMessageFinal, decision.Why)
		case decision.Decompose:
			// The same request, cut finer. What the next attempt is shown is
			// the instruction to break the work down, ahead of the failure
			// that prompted it, because the failure alone has already been
			// tried against twice and produced this.
			outcome = storage.EpisodeAttemptOutcomeDecomposed
			failure = decompositionInstruction(scope.requirement) +
				"\n\nThe check that keeps failing:\n" + instruction
			sentBackBecause = "the request is being broken into smaller pieces"
			execution.say(ctx, scope, events.KindMessageFinal, decision.Why)
		}
		execution.recordAttemptTransitionWithTelemetry(ctx, episode, attempts, gate, instruction, rung, outcome, transitionTelemetry)
	}
	// The bound is the tracker's, not a flat count. A run that escalates or
	// decomposes is granted a fresh allowance for the new approach, because
	// the attempts already spent were spent establishing that the previous
	// one does not work; charging them to the new one gave the strong model
	// the tail of an exhausted budget and put decomposition out of reach
	// entirely on the shipped defaults.
	// Intake, clarification and planning are decided once, above this loop.
	// Sealing them here lets each later attempt carry them forward instead of
	// recording them as never performed.
	ledger.sealPreAttemptStages()
	// A no-write attempt schedules an exact-tree correction before another
	// coding-model call. The correction engine is verifier-only: immutable
	// deterministic hits are reused from durable storage and volatile stages
	// rerun. If that fresh evidence clears the root, there is nothing for a
	// model to repair and the loop proceeds directly to terminal verification.
	pendingCorrectionTree := ""
	for attempt := 1; !finalizeOnly && progress.moreAttempts() && awaitingApproval == "" &&
		!providerCircuit.Open; attempt++ {
		if pendingCorrectionTree != "" && pendingCorrectionTree == producedTreeDigest(scope.worktree) {
			if root, mapped := correctionRootForGate(activeRepairGate); mapped {
				correction, correctionErr := execution.correctUnchangedStructure(ctx, ledger, scope, root)
				if correctionErr == nil {
					if structuredRepairFacts == nil {
						structuredRepairFacts = map[string]any{}
					}
					structuredRepairFacts["stage_correction_reused"] = correction.Reused
					structuredRepairFacts["stage_correction_executed"] = correction.Executed
					if stageCorrectionClearsFrontier(correction, root) {
						execution.say(ctx, scope, events.KindMessageFinal,
							"Fresh verifier evidence cleared the unchanged repair frontier; no coding-model retry was needed.")
						activeRepairGate, activeRepairInstruction, activeRepairBecause = "", "", ""
						break
					}
				} else {
					tracef("correction", "unchanged-tree correction unavailable: %v", correctionErr)
				}
			}
			pendingCorrectionTree = ""
		}
		// Time enough to finish, or do not start.
		//
		// A model call takes as long as it takes, and finishing takes a known
		// amount: restore the checkpoint, rebuild, re-run the suite, check the
		// acceptance examples, write the terminal state. Starting a call that
		// cannot leave room for that trades a result the run already has for a
		// chance at a better one, and loses both when the deadline arrives
		// mid-call — the work is unfinalised and the record says nothing.
		//
		// Only when the caller set a deadline. A run with no deadline has
		// nothing to reserve against, and inventing one would end runs that
		// were entitled to continue.
		if short, remaining := tooLateToStartAnAttempt(ctx); short {
			providerCircuit = circuitDecision{Open: true,
				Disposition: circuitRestoreAndFinish,
				Reason:      "the time left is reserved for finishing properly"}
			tracef("deadline", "%s left, less than the %s reserved to finish; "+
				"not starting attempt %d",
				remaining.Round(time.Second), attemptStartReserve(), attempt)
			break
		}
		progress.beginAttempt()
		ledger.setCandidateModel(progress.currentModel())
		// Each attempt gets one wholesale write per file. The count is per
		// attempt rather than per run, because a run that legitimately starts
		// over on a later attempt should not be refused for what an earlier one
		// did.
		narrator.wholeFileWrites = map[string]int{}
		tracef("attempt", "%d begins on rung %s", attempt, progress.currentRung())
		// What another run has already found out about this provider, said
		// before the wait rather than after it. Advisory: this run still tries,
		// because a task that never starts because an unrelated one failed is
		// the worse mistake.
		if why, recent := sharedProviderHealth.recentlyExhausted(
			progress.currentModel(), time.Now(),
		); recent {
			tracef("infra", "another run found %s unavailable moments ago (%s); "+
				"trying anyway", progress.currentModel(), why)
		}
		if attempt > 1 {
			// The flow ledger follows the attempt loop rather than the run, so
			// each attempt's stages are recorded under their own number. See
			// pipelineLedger.beginAttempt: without this every attempt wrote
			// into attempt one, storage kept the first row, and a run that
			// converged still read as its first draft.
			ledger.beginAttempt(ctx)
		}
		attempts = attempt
		if attempt > 1 {
			// The reason is carried rather than assumed. There are four ways a
			// run is sent back now — it did not compile, its tests failed, its
			// work was incomplete, or a review found it weak — and announcing
			// the wrong one makes every later message in the timeline suspect.
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d: %s, so I am revising the files.",
				attempt, sentBackBecause))
			// The plan itself is unchanged — the same files, for the same
			// reason — so it is not recorded again. What changes is what the
			// agent knows: it is told what its last attempt broke. Recording a
			// new plan revision per attempt would claim the plan was revised
			// when only the attempt was, and would move the revision every
			// other record attributes itself to.
			//
			// Rebuilt from the layout this run already decided, not from the
			// requirement again. Re-deriving it called agentPlanSteps, which is
			// the fallback parser and answers cmd/generated/main.go for any
			// request naming no path — so a run whose planner had chosen
			// cmd/stats and stats wrote there on attempt one and was told to
			// write somewhere else on attempt two, abandoning everything it had
			// built. Rung 16 on 2026-08-04 did exactly that: the layout is
			// identical in all seven attempts' context, and the model was still
			// editing cmd/generated, asking for direction about it, and
			// rewriting package clauses to make the two reconcile. The comment
			// above already claimed the files were the same; this is what makes
			// that true.
			steps = refreshDurablePlanSteps(scope.worktree, steps)
			execution.publishPlan(ctx, scope, steps)
		}
		approvalID, approvalErr := domain.NewApprovalID()
		if approvalErr != nil {
			return approvalErr
		}
		// AUDIT-010: the first round now plans against deterministic context
		// selection with a persisted manifest, not against a directory
		// listing. The listing remains the fallback, and a run that falls back
		// says so rather than quietly planning against less.
		selection := selectAgentContext(
			ctx, execution.repositories, scope.repositoryID, scope.worktree,
			scope.revision, scope.requirement, execution.redactor,
			execution.repositories.InstructionApprovalResolverFor(
				scope.projectID, scope.repositoryID, "agent-first-round"),
		)
		if selection.Degraded {
			execution.say(ctx, scope, events.KindMessageFinal,
				"Planning against the worktree listing rather than selected "+
					"context: "+selection.Reason)
		}
		context := selection.Items
		if len(scope.confirmedFindings) > 0 {
			context = append(context, agentContextItem(
				"adaptive-planning/confirmed-findings.json",
				renderConfirmedPlanningFindings(scope.confirmedFindings)))
		}
		if scope.planningDigest != "" {
			context = append(context, agentContextItem(
				"adaptive-planning/unreviewed-plan-digest", scope.planningDigest))
		}
		context = append(context, fileLayout.contextItem())
		if ready := fileLayout.readyScaffoldContext(scope.worktree); ready.Path != "" {
			context = append(context, ready)
		}
		// What this project has already built and already got wrong, put in
		// front of the run before it plans rather than reported to it after it
		// has finished. Gathered once above; shaped here into the decision the
		// run has to make about each item.
		memorySurface := memorySurfaceImplementation
		memoryFocus := scope.requirement
		if failure != "" {
			memorySurface = memorySurfaceRepair
			memoryFocus = sentBackBecause + "\n" + failure
		}
		// MEM-043: the same one budget as planning, decided again here because
		// the lessons lane selects different statements for a repair surface
		// than it did for planning -- so the window this attempt spends is not
		// the window the planning context spent.
		attemptMemory := assembleMemoryContext(
			memoryContextLane{name: "reusable-atoms", items: preflight.contextItems()},
			memoryContextLane{name: "verified-project-memory", items: verifiedMemory.contextItems()},
			memoryContextLane{name: "preventive-lessons", items: preventiveLessons.contextItemsForSurface(
				memorySurface, memoryFocus)},
		)
		context = append(context, attemptMemory.items...)
		if attemptMemory.stopReason != "" {
			execution.say(ctx, scope, events.KindMessageFinal, attemptMemory.summary()+".")
		}
		// The files this attempt is going to change, in full, with the revision
		// a patch is written against — and the tests beside them, which are
		// what must still pass afterwards.
		//
		// Context selection reads the repository at its base revision, and on a
		// generated project that is empty: the files being refined are ones
		// this run wrote, and they were in no revision when the selection ran.
		// A patch cannot be written from memory, so offering the patch tool
		// without the file was offering a tool that could not be used.
		// Selection's excerpts of a file being patched are dropped first. It
		// offers a numbered slice, which is right for reading and wrong for
		// patching: a hunk anchored on four lines of a sixty-line file matches
		// nothing, and the whole file is about to be added below.
		context = withoutSlicesOfPatchedFiles(context, steps)
		context = append(context, patchContextItems(scope.worktree, steps)...)
		context = append(context, producedTestFilesFor(scope.worktree, steps)...)
		if failure != "" {
			// Named for what it is: the work this attempt owes.
			//
			// It was labelled "last-test-run-output", which was true when this
			// variable only ever held narrator.lastFailure. sendBack now
			// assigns every gate's instruction to it, so a gate's demand
			// reached the model under the name of a test log — informational,
			// already-happened, nothing to act on. Meanwhile what_to_do_now
			// says to work through the plan, and the plan is still the
			// original write-the-program plan, so the one thing in the prompt
			// telling the run to do something new was the one thing labelled
			// as output.
			//
			// Rung 2 on 2026-08-03, twice: told across six attempts that
			// addValues, printSum and readArguments have no test that calls
			// them directly, it patched main_test.go four times and added only
			// more end-to-end tests that shell out to the built binary. Those
			// genuinely cannot reach the cases the gate names — nil and empty
			// slices do not exist on a command line — so the gate was right
			// each time and the run never once did the thing being asked.
			// MEM-017: labelled by evidence strength/kind rather than under
			// the one shared "work-this-attempt-must-do" name every gate used
			// to write under -- a compiler diagnostic, a missing test, an
			// acceptance mismatch, and an adversarial finding are different
			// facts and now carry different, gate-derived labels
			// (RepairContextItemForGate, mem017_repair_evidence_classification.go).
			// activeRepairGate is the gate the last sendBack actually fired
			// for; empty on the first attempt, which RepairContextItemForGate
			// classifies as RepairEvidenceUnclassified rather than guessing.
			context = append(context, RepairContextItemForGate(activeRepairGate, failure))
		}
		attemptTreeBefore := producedTreeDigest(scope.worktree)
		attemptOutcome, runErr := loop.Run(ctx, agentloop.LoopInput{
			TaskID: taskID, RunID: runID, PlanApprovalID: approvalID,
			WorktreePath: scope.worktree, PolicyRevision: 1,
			PolicySHA256: strings.Repeat("0", 64),
			TaskGoal:     strings.TrimSpace(scope.requirement),
			Plan: agentloop.PlanProjection{
				Revision: plan.Revision, RepositoryRevision: scope.revision,
				Steps: steps,
			},
			RepositoryContext: context,
			// The suite is offered only when something could have changed
			// since it last ran. A round that has changed nothing would learn
			// nothing from another run, and the model cannot see that: it
			// re-ran the same command against the same bytes and each run
			// looked to it like a step forward.
			//
			// "Could have changed" includes what this attempt is about to do.
			// This is decided once per attempt and then handed to every round
			// in it, so judging only by the tree as it stands at the start
			// withheld the suite for the whole attempt from a run that was
			// sent back precisely to change files — and the moment its first
			// patch landed, the tool that would have told it whether the patch
			// held was already gone.
			//
			// It compounds through the checkpoint. A restore puts the tree
			// back to the last state that was tested, so the next attempt
			// starts byte-identical to the last test run, and the suite is
			// withheld again. Rung 2 on 2026-08-03 spent sixteen rounds with
			// only the patch tool: attempts 3 and 5 refined blind, broke the
			// tests, were restored, and attempt 7 patched three times at the
			// most expensive rung without once being able to check itself.
			//
			// A wasted call is the cheaper failure and is already handled: the
			// narrator recognises a run against unchanged bytes and says so in
			// the result rather than letting it read as progress.
			ApprovedTools: agentApprovedTools(
				narrator.lastTestFingerprint == "" ||
					// attemptTreeBefore is this same tree, digested once above:
					// nothing has written between the two reads.
					narrator.lastTestFingerprint != attemptTreeBefore ||
					anyStepWritesAFile(steps),
				time.Duration(execution.settings.SuiteBudgetSeconds)*time.Second),
			Limits: agentLoopLimits(maximumCost),
		})
		// A malformed turn is a mistake the model made, not a failure of the
		// machinery, so it costs an attempt rather than the run.
		//
		// Every loop error used to end the run. That put a model slip — two
		// writes to one file in a turn, a call attributed to a step that
		// cannot accept it — in the same category as a database that will not
		// open, and a run with five attempts left died on the first one. The
		// attempt loop exists to absorb exactly this: the next attempt is told
		// what the loop refused and why, which is information it can act on.
		if errors.Is(runErr, agentloop.ErrMalformedModelTurn) {
			// Recorded under its own name rather than as "assembly".
			//
			// assembly means the code did not compile, and it is one of the
			// regression-prone gates: failing it twice halves the stall
			// threshold, because losing a build you already had is going round
			// rather than going slowly. A malformed turn is neither of those.
			// The code may compile perfectly; what failed is the protocol —
			// two writes to one file in a turn, a call attributed to a step
			// that cannot accept it — and counting it as a lost build escalated
			// a protocol slip to a dearer model on its second occurrence, which
			// is the same mistake the infrastructure path was separated out to
			// avoid: money spent on the wrong remedy. The lesson written for
			// the project also said the build broke, which it had not.
			sendBack("model-turn", malformedTurnInstruction(runErr),
				"the loop refused a malformed turn")
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d was refused by the loop: %s. Trying again.",
				attempt, runErr.Error()))
			continue
		}
		// A provider that would not answer is the machinery failing, not the
		// work, and it is recoverable in a way "the database will not open"
		// is not: the next attempt may run on a different rung, and the
		// transport may simply be having a moment. Ending the run here threw
		// away everything the earlier attempts had already got past their
		// gates — observed on ladder rung 2, where six attempts of accepted
		// work were discarded because the seventh could not reach the
		// provider immediately after escalating.
		//
		// The retry executor has already exhausted its own budget by this
		// point, so this is not a second retry layer: it is the attempt loop
		// absorbing a failed attempt, which is what it is for. If the
		// provider stays unreachable the attempt budget ends the run anyway,
		// and it ends with the record of what did succeed intact.
		if errors.Is(runErr, providers.ErrRetryBudgetExhausted) ||
			errors.Is(runErr, providers.ErrTransport) ||
			errors.Is(runErr, providers.ErrRateLimited) {
			sendBackInfrastructure(runErr, providerFailureInstruction(runErr))
			// Said after the ruling, never before it.
			execution.say(ctx, scope, events.KindMessageFinal,
				providerCircuit.narrate(attempt))
			continue
		}
		// A plan this loop will never accept is not a model failure.
		//
		// A step whose completion tool does not match its kind fails
		// identically however good the model is, so retrying it spends
		// attempts and an escalation on coordinator metadata. A run did
		// exactly that: three attempts, an escalation to the most expensive
		// rung, zero files written, zero tests run, and a full pipeline dump
		// describing stages nothing had reached.
		if errors.Is(runErr, agentloop.ErrPlanContract) {
			execution.say(ctx, scope, events.KindMessageFinal,
				"This run cannot proceed: its plan does not satisfy the "+
					"agent loop's own contract ("+runErr.Error()+"). That is "+
					"a defect in this build rather than in the work or the "+
					"model, and no number of attempts will change it.")
			return runErr
		}
		if errors.Is(runErr, codexmodel.ErrPromptAuditBoundary) {
			execution.say(ctx, scope, events.KindMessageFinal,
				"The staged prompt audit stopped before the next unseen model "+
					"prompt. No later prompt was sent; review the retained boundary "+
					"before continuing.")
			return runErr
		}
		if runErr != nil {
			// A loop error this does not recognise costs an attempt, not the
			// run — up to a point.
			//
			// Two named errors were absorbed here and everything else ended the
			// run outright, which put "the loop refused a tool result whose
			// identity it could not match" in the same category as "the
			// database will not open". Ladder rung 3 died on exactly that,
			// having already written a working program and needing one more
			// attempt to add a missing import; thirty-seven stages were
			// recorded as never performed because of one refused turn.
			//
			// Bounded, because an error that repeats is not recoverable by
			// repetition. Past the bound the run ends with the error, which is
			// the correct outcome for a machine that is actually broken.
			unrecognisedLoopErrors++
			if unrecognisedLoopErrors <= maximumUnrecognisedLoopErrors {
				sendBack("assembly", loopRefusalInstruction(runErr),
					"the loop refused the attempt")
				execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
					"Attempt %d was refused by the loop: %s. Trying again.",
					attempt, runErr.Error()))
				continue
			}
			execution.say(ctx, scope, events.KindMessageFinal,
				"The run stopped: "+runErr.Error())
			return runErr
		}
		outcome = attemptOutcome
		// The provider answered, so the machinery's allowance renews. The
		// no-refill rule exists to guarantee termination against a DEAD
		// provider, and a dead provider never reaches this line; holding the
		// spent allowance across a successful turn made one flap early in a
		// window and one flap late kill the whole window between them —
		// rung 145 window 2 died at attempt 3 with the provider answering in
		// between. Consecutive counts identical failures in a row, and a
		// success is exactly what breaks the row.
		infrastructure.AttemptsRemaining = outerRetryAllowance()
		infrastructure.Deadline = time.Time{}
		infrastructure.Consecutive = 0
		// One digest of the post-loop tree, shared by the three unchanged-tree
		// checks below: nothing writes to the worktree between them, and each
		// walk reads every produced byte.
		attemptTreeAfter := producedTreeDigest(scope.worktree)
		// Host-derived completion (PIPE-151ab). A COMPLETE plan whose tree
		// did not change this attempt does not owe another model round: the
		// gates below re-verify everything deterministically — build, tests,
		// plan completion, acceptance — and the loop's own exit breaks when
		// nothing failed and nothing completed. Routing this case through
		// the unchanged-attempt send-backs instead demanded a model-signaled
		// completion the model reliably fumbles: the rung-153 resume looped
		// five refused identical test asks inside one attempt, re-validating
		// a tree the narrator had already validated, because every landed
		// plan step still counts as "writable" and the send-backs kept
		// intercepting a finished tree before any gate could judge it.
		planStillOpen := len(unlandedPlanFiles(scope.worktree, steps)) > 0
		if planStillOpen && retryUnchangedDirectionAttempt(
			attemptOutcome, attemptTreeBefore,
			attemptTreeAfter, steps,
		) && unjustifiedDirectionRetries < maximumUnjustifiedDirectionRetries {
			unjustifiedDirectionRetries++
			// An attempt that made no tool call and changed nothing is the
			// same economics as a provider that would not answer: the run
			// learned nothing, produced nothing, and the worktree is exactly
			// as it was. Charging it a work attempt let narrate-only rounds
			// torch half a window's budget — rung 144's windows lost six of
			// twelve attempts this way. refund() is already bounded, so a
			// model that never acts still ends the run.
			if attemptOutcome.ToolCalls == 0 {
				progress.refund()
			}
			sendBack("implementation",
				"the task was already checked for material ambiguity and has open write steps. No repository change was made, so do not ask for direction yet. Use one of the offered write tools on the first open implementation step; ask only after a concrete repository fact makes the requested outcome impossible or materially ambiguous.",
				"it requested direction before attempting an unambiguous open step")
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d requested direction before trying an open write step. Trying again.",
				attempt))
			continue
		}
		if planStillOpen && retryUnchangedLimitedAttempt(
			attemptOutcome, attemptTreeBefore,
			attemptTreeAfter, steps,
		) {
			gate, instruction, because := unchangedAttemptSendBack(
				activeRepairGate, activeRepairInstruction, activeRepairBecause,
				attemptOutcome)
			// Keep convergence keyed to the semantic obligation. Otherwise the
			// execution advisory changes the fingerprint and a stalled repair can
			// appear to be new work, losing an earned escalation.
			if activeRepairInstruction != "" {
				convergenceAsked = activeRepairInstruction
			}
			baseGate := activeRepairGate
			baseInstruction := activeRepairInstruction
			baseBecause := activeRepairBecause
			if structuredRepairFacts == nil {
				structuredRepairFacts = map[string]any{}
			}
			structuredRepairFacts["attempt_worktree_changed"] = false
			structuredRepairFacts["attempt_execution_outcome"] = "limit-reached-no-valid-change"
			structuredRepairFacts["attempt_execution_reason"] = attemptOutcome.Reason
			structuredRepairFacts["attempt_model_rounds"] = attemptOutcome.Rounds
			structuredRepairFacts["attempt_tool_calls"] = attemptOutcome.ToolCalls
			pendingCorrectionTree = attemptTreeAfter
			// Same economics as the direction-request branch above: no tool
			// call and no tree change means nothing was spent on the work,
			// and the bounded refund keeps narrate-only rounds from
			// consuming the window's whole attempt budget.
			if attemptOutcome.ToolCalls == 0 {
				progress.refund()
			}
			sendBack(gate, instruction, because)
			// sendBack stores the full next-attempt prompt. Preserve the clean
			// frontier separately so another rejected attempt does not recursively
			// grow the advisory or dilute the semantic failure.
			if baseGate != "" {
				activeRepairGate = baseGate
				activeRepairInstruction = baseInstruction
				activeRepairBecause = baseBecause
			}
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d reached its loop limit without a valid file change. Trying again.",
				attempt))
			continue
		}

		// Whatever the loop thinks, the code has to compile. Nothing checked
		// that: a run whose model wrote Go that does not build reported
		// implementation-complete, and the first person to find out was
		// whoever tried to build it. The compiler's own output is what the
		// next attempt is shown, because it names the file, the line, and the
		// mistake better than any summary of it could.
		assembled = execution.assemble(ctx, scope.worktree)
		if assembled == nil {
			// The one command this pipeline genuinely executes, observed
			// succeeding. Recorded here because nothing else records it: the
			// validation ledger memory reads carries outcomes without commands.
			execution.recordObservedCommand(ctx, scope, episode,
				domain.CommandPurposeBuild, []string{"go", "build", "./..."})
		}
		if assembled != nil {
			regression := "the code does not compile:\n" + assembled.Error()
			gate, instruction, because := resumeAfterRejectedRefinement(
				bestOutstanding, bestFrontierKnown, regression,
				discardRefinement(checkpoint, scope.worktree, narrator),
				"assembly", regression, "it did not compile")
			sendBack(gate, instruction, because)
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d produced code that does not compile. Fixing it.",
				attempt))
			continue
		}

		// Everything still owed, asked for at once.
		//
		// These were separate gates that each returned on the first thing they
		// found, and the gates fought each other: a run told only to add the
		// missing cases rewrote the test file and dropped a doc comment, was
		// told only to add the doc comment, and lost the cases again. Rung 5
		// spent six attempts oscillating between exactly those two, fixing each
		// in turn and regressing the other, and neither failure repeated often
		// enough to look like a stall.
		//
		// One instruction listing every outstanding gap is the same lesson the
		// adversarial review already learned: a run shown a third of the
		// picture fixes a third of it, and the part it is not shown is the part
		// it is free to break.
		// A concrete test failure outranks every research gate.
		//
		// go build does not compile test files, so a test calling a function
		// with the wrong number of arguments passes the assembly gate and
		// arrives here. Ladder rung 3 got exactly that — "too many arguments in
		// call to run" — listed underneath a block asking for three synthesised
		// integer cases, and spent the attempt on the cases. The compiler had
		// named the file, the line and the mistake; nothing else the run could
		// have been told was worth as much.
		//
		// Sent alone, deliberately. The argument for naming everything at once
		// holds between gaps of comparable weight, where a run fixing one is
		// free to break another. It does not hold between a broken build and a
		// missing doc comment: there is nothing to trade off, because until
		// this passes none of the other checks are measuring the program that
		// will exist.
		testsHeld, testFailure := execution.revalidateAfterWrite(ctx, scope.worktree)
		if testsHeld {
			// The suite really ran here and passed, which is the same kind of
			// observation as the build above.
			execution.recordObservedCommand(ctx, scope, episode,
				domain.CommandPurposeTest,
				[]string{"go", "test", suiteTimeout, "-count=1", "./..."})
		}
		if !testsHeld {
			regression := "the tests do not pass:\n\n" + testFailure
			gate, instruction, because := resumeAfterRejectedRefinement(
				bestOutstanding, bestFrontierKnown, regression,
				discardRefinement(checkpoint, scope.worktree, narrator),
				"integration-tests", regression, "its tests do not pass")
			sendBack(gate, instruction, because)
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d: the tests do not pass (%s). Fixing that first.",
				attempt, firstMeaningfulLine(testFailure)))
			continue
		}

		// The plan must be complete before behavior is judged (PIPE-150d).
		//
		// Every gate below this line evaluates the program the plan describes,
		// and until each planned file exists there is no such program — only
		// the prefix of one. Judging the prefix produced verdicts that were
		// unwinnable by construction (pass 30: seven acceptance rounds before
		// main.go existed), escalations against them (PIPE-150e), and one
		// request-decomposition of a requirement whose only gap was an
		// unreached step (PIPE-150f). The build and test gates above still
		// run first: they judge the files that DO exist and their feedback is
		// worth a round. This gate sends back the exact missing list instead,
		// which is the one instruction the run can act on.
		if missingPlanned := unlandedPlanFiles(scope.worktree, steps); len(missingPlanned) > 0 {
			sendBack("plan-incomplete",
				planIncompleteInstruction(missingPlanned, steps),
				"planned files do not all exist yet")
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d compiled and passed its tests, but %d planned file(s) are still missing. Continuing the plan.",
				attempt, len(missingPlanned)))
			continue
		}

		// Acceptance is next, and alone.
		//
		// A program whose tests pass and which does not do what was asked is
		// wrong in a way no amount of coverage or documentation compensates
		// for, and the failing example names the difference exactly. Listing it
		// beside three other asks invites a run to treat it as one item of
		// four, which is how a run comes to spend its attempt on doc comments
		// while the program prints the wrong thing.
		acceptanceExamples := parseAcceptanceExamples(scope.requirement)
		if _, acceptanceFailures := execution.checkAcceptance(
			ctx, scope.worktree, scope.requirement, acceptanceExamples,
		); len(acceptanceFailures) > 0 {
			regression := "it does not do what was asked:\n\n" +
				acceptanceInstruction(acceptanceExamples, acceptanceFailures)
			gate, instruction, because := resumeAfterRejectedRefinement(
				bestOutstanding, bestFrontierKnown, regression,
				discardRefinement(checkpoint, scope.worktree, narrator),
				"acceptance", regression, "it did not do what was asked")
			sendBack(gate, instruction, because)
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d: %s Fixing that first.",
				attempt, acceptanceFailures[0]))
			continue
		}
		shortcuts := acceptanceOutputShortcuts(
			scope.worktree, scope.requirement, acceptanceExamples)
		shortcuts = append(shortcuts, acceptanceInputShortcuts(
			scope.worktree, scope.requirement, acceptanceExamples)...)
		if len(shortcuts) > 0 {
			instruction := "the program hardcodes data derived from an acceptance " +
				"example instead of handling the caller's input:\n\n- " +
				strings.Join(shortcuts, "\n- ") +
				"\n\nRemove the shortcut. The same input path must compute both the " +
				"example and other valid inputs. Preserve the passing tests and " +
				"exact acceptance output."
			sendBack("acceptance-overfit", instruction,
				"it copied an acceptance answer into production output")
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d directly prints a derived acceptance answer. Removing the shortcut.",
				attempt))
			continue
		}

		// Compiles, tests pass, does what was asked. Before replacing the last
		// good checkpoint, compare the whole deterministic frontier with the
		// one that checkpoint carried. A repair is not progress when it merely
		// trades two uncovered lines for eight, or closes one category by
		// opening another.
		//
		// Every attempt edits the same worktree in place, so a run that reached
		// a good state and was then sent back for coverage could rewrite its
		// way out of it and report, six attempts later, a failure it had
		// already solved once. The copy is what makes "refine" mean refine
		// rather than gamble.
		candidateOutstanding := outstanding{}
		frontierRegression := []string(nil)
		if checkpoint.taken && bestFrontierKnown {
			candidateOutstanding = execution.outstandingWork(
				ctx, scope, caseRounds, documentationRounds, coverageRounds,
				coverageFingerprint, propertyRounds, adversarialRounds,
				mutationRounds, fuzzTargetRounds, fuzzRepairRounds,
				repairPresentations, true)
			frontierRegression = semanticFrontierRegression(
				bestOutstanding, candidateOutstanding)
		}

		if len(frontierRegression) == 0 {
			if err := checkpoint.capture(scope.worktree,
				"compiled, tests passed, acceptance matched"); err != nil {
				tracef("checkpoint", "could not capture: %v", err)
			}
		} else {
			candidateSummary := candidateOutstanding.summary
			candidateOutstanding = rejectedSemanticRefinement(
				bestOutstanding, candidateSummary, frontierRegression,
				discardRefinement(checkpoint, scope.worktree, narrator))
			tracef("checkpoint", "rejected non-monotonic refinement: %s",
				strings.Join(frontierRegression, "; "))
		}

		// Documentation is a projection of facts already measured from the
		// implementation, so synthesize it here before semantic gates inspect
		// the candidate. Leaving this until finalization made the model spend
		// repeated repair attempts writing contract prose which the coordinator
		// can derive deterministically, and allowed those edits to reopen gates
		// that were already green. enrichVerifiedWork is transactional: it
		// rebuilds, retests, rechecks acceptance, persists the exact enriched
		// bytes, advances the checkpoint, or restores the prior revision.
		if len(frontierRegression) == 0 && checkpoint.taken {
			if enriched := execution.enrichVerifiedWork(
				ctx, scope, checkpoint,
			); enriched > 0 {
				// The helper independently tested the exact tree now on disk. Keep
				// narration state aligned so final certification does not treat the
				// verified comment-only revision as an untested write.
				narrator.ranValidation = true
				narrator.validationFailed = false
				narrator.filesChangedSinceValidation = false
				narrator.writesSinceLastTest = 0
				narrator.unchangedTestsInARow = 0
				narrator.lastTestFingerprint = producedTreeDigest(scope.worktree)
				narrator.lastTestFailed = false
			}
		}

		// Finish deterministic refinement before asking the critic to judge the
		// candidate. These checks are local, repeatable, and already combined
		// into one instruction. Reviewing first spends a provider round on a tree
		// we already know cannot ship, then reviews its repair again before
		// revealing the structural debt.
		outstanding := candidateOutstanding
		if len(frontierRegression) == 0 && (!bestFrontierKnown || !outstanding.any()) {
			outstanding = execution.outstandingWork(
				ctx, scope, caseRounds, documentationRounds, coverageRounds,
				coverageFingerprint, propertyRounds, adversarialRounds,
				mutationRounds, fuzzTargetRounds, fuzzRepairRounds,
				repairPresentations, true)
		}
		if len(frontierRegression) == 0 {
			bestOutstanding = outstanding
			bestFrontierKnown = true
		}
		if outstanding.coverageFingerprint == "" {
			// Clearing the debt ends the prior streak. If a later edit
			// reintroduces the same locations, it is a regression and must be
			// shown rather than hidden behind the old streak's backstop.
			coverageFingerprint = ""
			coverageRounds = 0
		}
		if outstanding.any() && progress.lastAttempt() {
			unfinished = outstanding.summary
		}
		if outstanding.any() && !progress.lastAttempt() {
			if outstanding.askedForCases && outstanding.presented("atom-case-synthesis") {
				caseRounds++
			}
			if outstanding.askedForDocumentation && outstanding.presented("atom-documentation") {
				documentationRounds++
			}
			if outstanding.askedForCoverage && outstanding.presented("path-coverage") {
				if outstanding.coverageFingerprint != coverageFingerprint {
					coverageFingerprint = outstanding.coverageFingerprint
					coverageRounds = 0
				}
				coverageRounds++
			}
			if outstanding.askedForProperty && outstanding.presented("atom-property-tests") {
				propertyRounds++
			}
			if outstanding.askedForAdversarial && outstanding.presented("adversarial") {
				adversarialRounds++
			}
			if outstanding.askedForMutation && outstanding.presented("atom-mutation") {
				mutationRounds++
			}
			if outstanding.askedForFuzzTarget && outstanding.presented("atom-fuzz-target") {
				fuzzTargetRounds++
			}
			if outstanding.askedForFuzzRepair &&
				(outstanding.presented("atom-fuzz-repair") ||
					outstanding.presented("atom-fuzz-oracle")) {
				fuzzRepairRounds++
			}
			for _, name := range outstanding.presentedCategoryNames {
				repairPresentations[name]++
			}
			convergenceAsked = outstanding.convergenceReason()
			structuredRepairFacts = outstanding.progressFacts()
			sendBack(outstanding.convergenceGate(), outstanding.instruction,
				outstanding.convergenceReason())
			execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
				"Attempt %d: %s Going back for all of it.",
				attempt, outstanding.summary))
			continue
		}

		// Blind spots are asked for once; defects are asked for until they are
		// gone. The single round was right about taste and wrong about facts: a
		// surviving mutant is not an opinion about how the work could be
		// better, it is a demonstration that the tests cannot detect a defect
		// in a named line. Rung 5 had one found at attempt three, sent back
		// once, not fixed, and never raised again — and the run then reported
		// implementation-complete with a suite that caught nothing.
		//
		// PIPE-102: no longer gated behind execution.settings.AdversarialReview.
		// Plan.md §22 forbids trading away a required reviewer for a lower
		// cost, so a setting may scale what the critic checks -- PIPE-095's
		// risk-selected checks already do exactly that -- but it may not
		// delete the critic outright the way this flag used to.
		if !progress.lastAttempt() && !reviewed {
			// PIPE-094: the five static finders' return value is evidence, not
			// the critic's judgement over it -- judgeAdversarialEvidence
			// (pipe094_critic_evidence.go) is where §21's judgement actually
			// happens, deciding what the finders raised is worth requiring of
			// the next attempt versus merely seen. A demonstrated defect
			// (a measured mutation survivor) is never demoted; a lone
			// hygiene-only anti-pattern finding against routine-risk work,
			// with nothing else corroborating it, is.
			verdict, reviewErr := execution.reviewAdversariallyForRiskJudged(
				ctx, scope.worktree, scope.riskLevel)
			if reviewErr != nil {
				verdict = adversarialVerdict{}
			}
			findings := verdict.Findings
			// Seen, not silently dropped (plan.md §10 provenance): a finding
			// the critic examined and declined to require is exactly what
			// carriedAdvisories already exists to hold, distinct from one
			// nothing ever raised at all.
			carriedAdvisories = append(carriedAdvisories, verdict.Advisory...)
			// The working set: what is still worth an attempt, bounded to a
			// small related group, with the rest left open for the next
			// round.
			//
			// A round given ten findings makes ten changes and verifies once,
			// so a failure afterwards says only that one of ten was wrong. Two
			// changes and a verification is a bisection. Rung 6 was handed a
			// full review and rewrote its files ten and thirteen times inside
			// single attempts.
			workable, exhausted := reviewLedger.reconcile(findings)
			carriedAdvisories = append(carriedAdvisories, exhausted...)
			selected, deferred := selectRoundFindings(workable)
			tracef("review", "%s; asking for %d this round",
				reviewLedger.summary(len(workable), len(exhausted)),
				len(selected))
			// Anything not selected stays open rather than becoming an
			// advisory: it has not been tried, and calling it carried would be
			// deciding not to fix something nobody looked at.
			_ = deferred
			if reviewRounds > 0 && len(blockingFindings(selected)) == 0 &&
				len(selected) == 0 {
				carriedAdvisories = append(carriedAdvisories, workable...)
			}
			reviewLedger.record(selected)
			findings = selected
			// PIPE-098: persist this attempt's review findings and reconcile
			// disposition against every earlier attempt's still-open findings,
			// so the pipeline ledger and evidence bundle can say what the
			// critic found and whether the next attempt fixed it, rather than
			// that living for only as long as the prompt string below. Best
			// effort: a durable-record failure must not stop the review it is
			// recording from reaching the model.
			if _, _, findingErr := ledger.recordAdversarialFindings(
				ctx, findings,
			); findingErr != nil {
				tracef("review", "findings could not be persisted: %v", findingErr)
			}
			// PIPE-150g: the adversarial review is the one send-back source
			// living outside outstandingWork, so PIPE-149aa's essential-mode
			// early return never covered it — at minute 30 of pass 30's 32 it
			// sent back a byte-perfect program for one mutation-coverage test
			// and the demanded revision consumed the cap. The finding was
			// legitimate; its unbounded post-correctness timing was the
			// defect. Under essential-only refinement the review still runs
			// and its findings are still persisted above (§10 provenance) and
			// carried as advisories into the run's finish state (§22: the
			// critic is scaled, not deleted — the ladder's own external
			// checks still judge the finished binary) — but no revision is
			// demanded for them. The strict path is untouched: an
			// unconfigured run still revises.
			if len(findings) > 0 && refinementEssentialOnly() {
				carriedAdvisories = append(carriedAdvisories, findings...)
				// The review happened and its findings are recorded; running
				// it again next attempt buys the same answer for another
				// mutation-suite execution, so the round is closed.
				reviewed = true
				execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
					"Attempt %d passes every gate. A review found %d finding(s); "+
						"essential mode carries them as advisories rather than "+
						"spending a revision.",
					attempt, len(findings)))
			}
			if len(findings) > 0 && !refinementEssentialOnly() {
				reviewRounds++
				defects := 0
				for _, finding := range findings {
					if finding.Kind == findingDefect {
						defects++
					}
				}
				// Only a review that found nothing objective closes the door.
				// Blind spots alone are the bounded ask the round limit was
				// written for.
				//
				// PIPE-100: reviewed is set on this path only, which is
				// reached only when the review actually produced findings
				// that are about to be sent back below. A review that errored
				// or found nothing never reaches this assignment, so it does
				// not spend the run's one review round -- a later attempt is
				// still reviewed for real rather than the round being consumed
				// by a pass that never actually saw the code that ships.
				reviewed = defects == 0
				execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
					"Attempt %d passes every gate. A review found %d defect(s) and "+
						"%d blind spot(s) in it anyway; going back for them.",
					attempt, defects, len(findings)-defects))
				// PIPE-099: routed through sendBack exactly like every other
				// gate, so the convergence tracker sees a run repeating the
				// same review finding and can escalate or decompose on it.
				// Before this, a review finding set failure and continued
				// directly, and progress.record was never called for it, so a
				// run stuck on the same finding attempt after attempt neither
				// escalated up the model ladder nor decomposed -- the one
				// stall the rest of the loop is built to catch was invisible
				// to it from exactly this gate.
				// True, not inferred. The suite was re-run on this exact tree a
				// few lines above and passed; reading the narrator's flags here
				// instead produced an instruction telling the model its tests
				// "have not been shown to pass" in the same run whose trace
				// says a checkpoint was captured because they did.
				sendBack("adversarial-review",
					adversarialInstruction(findings, true),
					"a review found it weaker than it looks")
				continue
			}
		}

		if outcome.Kind == agentloop.OutcomeImplementationComplete ||
			outcome.Kind == agentloop.OutcomeValidationComplete {
			// MEM-002: the attempt that ends the loop by satisfying it,
			// rather than being sent back for another one.
			execution.recordConvergenceTransition(
				ctx, episode, attempt, progress.currentModel(), ledger)
			break
		}
		// Nothing failed and nothing completed: another attempt would ask the
		// same question and get the same answer.
		//
		// This used to continue whenever narrator.lastFailure was non-empty,
		// which asked "has anything ever failed in this run" rather than "does
		// this tree fail". lastFailure is sticky by design — the next attempt
		// needs to be told what broke — so a single mismatched patch hunk in
		// an early attempt kept the loop alive for every attempt after it.
		//
		// It cannot be right here in any case. Reaching this line means
		// revalidateAfterWrite held on this exact tree a few hundred lines
		// above, acceptance held, and a checkpoint was captured because both
		// did; the branch that handles tests not passing has already sent the
		// work back and continued. So the condition was reading a fact from
		// the past to contradict one established in the present, and it
		// labelled what followed "the tests did not pass" while the trace
		// beside it recorded a checkpoint saying they had.
		//
		// Ladder rung 1 on 2026-08-03: one failed hunk in attempt 2, then
		// seven further attempts over 123 seconds, every one of them reporting
		// "open 0, addressed 2, verified 2, exhausted 0; asking for 0 this
		// round" — nothing open, nothing asked for — until the attempts ran
		// out and a correct program was reported as paused.
		//
		// The same hazard is already named for the narrator's own test flags,
		// which are judged from the run of the suite that just happened rather
		// than from whether anything ever failed. This is that rule applied to
		// the loop's own exit.
		break
	}

	// The loop is over. If what it left behind is worse than something it
	// reached earlier, put the earlier state back.
	//
	// This is the whole point of the copy. A run that compiled, passed its
	// tests and matched its acceptance examples, was sent back for coverage,
	// and rewrote its way out of all three, currently reports the last state it
	// happened to stop on — which is a worse answer than one it had already
	// found and paid for. Restoring costs nothing and cannot lose work, because
	// the state being replaced is by definition one that does not pass.
	//
	// Only when the current state fails. A run that ended better than its
	// checkpoint keeps what it ended with, and one that never reached a
	// checkpoint has nothing to go back to.
	restoredFromCheckpoint := false
	if providerCircuit.Open {
		execution.say(ctx, scope, events.KindMessageFinal,
			"Refinement stopped: "+providerCircuit.Reason+".")
	}
	if checkpoint.taken {
		if held, _ := execution.revalidateAfterWrite(ctx, scope.worktree); !held {
			restoredFromCheckpoint = checkpoint.restore(scope.worktree)
			if restoredFromCheckpoint {
				// Everything the run believed about the previous tree is now
				// about a tree that no longer exists. Clearing the flags rather
				// than reasoning around them: a stale fact that survives a
				// restore is indistinguishable from a current one, and the
				// whole point of the restore is that the worktree changed.
				narrator.ranValidation = false
				narrator.validationFailed = false
				narrator.filesChangedSinceValidation = false
				narrator.lastTestFingerprint = ""
				narrator.lastFailure = ""
				assembled = execution.assemble(ctx, scope.worktree)
				if assembled == nil {
					// The one command this pipeline genuinely executes, observed
					// succeeding. Recorded here because nothing else records it: the
					// validation ledger memory reads carries outcomes without commands.
					execution.recordObservedCommand(ctx, scope, episode,
						domain.CommandPurposeBuild, []string{"go", "build", "./..."})
				}
				execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
					"The last attempts left the work failing, so it was put back "+
						"to revision %s, which %s.",
					checkpoint.digest, checkpoint.reason))
			}
		}
	}
	tracef("checkpoint", "restored=%t verified_revision=%s",
		restoredFromCheckpoint, checkpoint.digest)

	// Enrichment, after the work is verified and never before it, as a
	// transaction.
	//
	// The atom schema used to be asked of the model, which cost attempts,
	// competed with the delivery gates, and produced a worse answer than the
	// analysis already had. Deriving it is right; doing it in place was not.
	// Enrichment edited the verified worktree, revalidated, and stopped —
	// leaving the tree different from every recorded artifact and from the
	// checkpoint digest the run then reported as its verified revision. The
	// ladder read the stored bytes, found the version before enrichment, and
	// failed a run whose program was correct on disk.
	//
	// So the whole sequence commits or it does not happen: enrich, build, test,
	// re-record the artifacts, re-capture the checkpoint. Any step failing puts
	// the previous revision back.
	if checkpoint.taken && !restoredFromCheckpoint {
		if enriched := execution.enrichVerifiedWork(
			ctx, scope, checkpoint,
		); enriched > 0 {
			assembled = execution.assemble(ctx, scope.worktree)
			if assembled == nil {
				// The one command this pipeline genuinely executes, observed
				// succeeding. Recorded here because nothing else records it: the
				// validation ledger memory reads carries outcomes without commands.
				execution.recordObservedCommand(ctx, scope, episode,
					domain.CommandPurposeBuild, []string{"go", "build", "./..."})
			}
		}
	}

	// Recompute assembly from the tree that actually exists at the terminal
	// boundary. Attempt-local assembly is historical evidence: a model can fix
	// a compiler error in its final tool call after that snapshot was taken.
	// Trusting the cached value stranded a green R38 tree behind an obsolete
	// failed assembly result. The digest check also prevents a subprocess or
	// concurrent actor from changing source while certification is observing
	// it. The task-scoped execution fence is held for this whole Run.
	assemblyStarted = ledger.clock()
	assembled = execution.assembleExactTree(ctx, scope.worktree)

	// The assembly gate. A run that cannot produce something that builds has
	// not produced a program, whatever else it did, and everything downstream
	// is a claim about a thing that does not exist.
	compiles := assembled == nil
	assemblyState := pipeline.StateFailed
	if compiles {
		assemblyState = pipeline.StateSatisfied
	}
	ledger.recordMeasured(ctx, pipeline.StageAssembly, assemblyState,
		assemblyDetail(assembled),
		map[string]any{"command": "go build ./...", "attempts": attempts},
		assemblyStarted)
	// What the run produced, and what it managed to check about it. These are
	// deliberately separate: a program that exists is one claim, and a program
	// whose tests were run is another, and a build that conflates them is how
	// "implementation-complete" ends up on a program that prints the wrong
	// answer.
	ledger.record(ctx, pipeline.StageProgram, programState(compiles),
		programDetail(compiles),
		map[string]any{
			"outcome":    string(outcome.Kind),
			"rounds":     outcome.Rounds,
			"tool_calls": outcome.ToolCalls,
			"attempts":   attempts,
			// What the run cost in models, not only in attempts. A run that
			// quietly climbed to the expensive model is worse than one that
			// says so: the cost lands on a bill with nothing in the record
			// explaining which runs earned it.
			"model":        progress.currentModel(),
			"convergence":  progress.summary(),
			"model_ladder": execution.settings.ModelLadder,
		})
	// The verification gate. A run may not claim to have finished work it never
	// checked, and it may not claim to have finished work whose checks failed.
	// Both used to end the same way — "implementation-complete" — which is how
	// a program that printed the wrong answer came to be reported as done.
	//
	// When files were written after the last test run, the suite is run here
	// rather than trusting a verdict about older code. Asking the model to run
	// its tests again instead was tried and was worse: the model's last act in
	// almost every attempt is a write, so the ask fired every time and the run
	// never reached the stages past this one — twelve attempts, five stages
	// recorded, no progress. The coordinator already runs this exact command
	// in three other stages; running it once more is cheaper than a round trip
	// and cannot be forgotten.
	// Integration is an independent gate over the exact final tree. Model
	// termination labels and attempt-local narrator flags are useful history,
	// not verification evidence: always run the repository suite here after a
	// successful build. This also makes limit-reached-with-green-tests converge
	// without trusting the model's prose.
	validationHeld, validationReason := false, "the module does not build"
	if compiles {
		validationHeld, validationReason = execution.revalidateAfterWrite(ctx, scope.worktree)
		if validationHeld {
			execution.recordObservedCommand(ctx, scope, episode,
				domain.CommandPurposeTest,
				[]string{"go", "test", suiteTimeout, "-count=1", "./..."})
		}
	}
	// A restore is a write, and the verdict has to describe the tree that
	// exists.
	//
	// filesChangedSinceValidation tracks what the agent wrote, so a restore was
	// invisible to it: the run put back a revision it had verified, and then
	// read the failed verdict of the attempt that had broken it. Ladder rung 5
	// ended with "restored=true verified_revision=28c3375abe72" and "Final
	// status: failed — the work was never verified" in the same record, about
	// the same worktree.
	verified := compiles && ledger.require(ctx, pipeline.StageIntegrationTests,
		validationHeld, validationReason,
		map[string]any{"command": "go test ./...", "attempts": attempts})
	// The completion floor includes ACCEPTANCE, measured here over the exact
	// final tree. floorHeld used to be compiles && verified while its banner
	// claimed the tree "reproduces the acceptance examples" — rung 154's
	// resumes ended "floor true" over a `func main() {}` that printed
	// nothing, with only stage 29 telling the truth. A floor that a banner
	// describes is the floor the banner must have measured (PIPE-151c).
	acceptanceFloorHeld := false
	if verified {
		floorExamples := parseAcceptanceExamples(scope.requirement)
		_, floorFailures := execution.checkAcceptance(
			ctx, scope.worktree, scope.requirement, floorExamples)
		acceptanceFloorHeld = len(floorFailures) == 0
	}
	floorHeld := verified && acceptanceFloorHeld
	if !verified {
		// Only the two stages that genuinely cannot proceed are blocked here
		// (PIPE-001).
		//
		// This swept five stages, including three the run goes on to compute
		// below: the adversarial probe, the acceptance check, and the evidence
		// bundle. Stage storage is first-write-wins, so the blocked row landed
		// first and the three real verdicts were computed and then discarded.
		// A reader of a failing run's ledger saw "blocked" where the run had an
		// answer, and the evidence bundle — the thing most worth reading when
		// the news is bad — was the one most reliably lost.
		//
		// Acceptance and delivery are different: they are decisions about
		// whether to hand the work over, and an unverified run cannot reach
		// either. Those stay blocked.
		for _, stage := range []pipeline.Number{
			pipeline.StageHumanAcceptance, pipeline.StageDeliver,
		} {
			ledger.blocked(ctx, stage,
				"the run's own verification did not pass, so nothing after it "+
					"can be claimed")
		}
		outcome.Kind = agentloop.OutcomeAwaitingDirection
	}

	// The program is run, not merely built. Every command the run produced is
	// executed against input nobody intended, because a program is not correct
	// because it handles the example — it is correct when it also refuses,
	// visibly, everything it cannot handle. This was checked outside the
	// product until now, which meant the product could not tell you whether
	// what it built was robust; it could only tell you that it compiled.
	if compiles {
		survived, probed, adversarialErr := execution.probeProducedCommands(
			ctx, scope.worktree)
		ledger.require(ctx, pipeline.StageAdversarial,
			adversarialErr == nil && len(survived) == 0,
			adversarialDetail(survived, probed, adversarialErr),
			map[string]any{"commands_probed": probed, "findings": survived,
				"hostile_classes":     hostileInputClasses(),
				"hostile_class_count": len(hostileRuns),
				"probe_executions":    probed * len(hostileRuns)})
	} else {
		ledger.blocked(ctx, pipeline.StageAdversarial,
			"nothing that builds exists to probe")
	}

	acceptance, _ := execution.checkAcceptance(
		ctx, scope.worktree, scope.requirement, examples)
	ledger.decide(ctx, pipeline.StageEndToEndTests, acceptance)

	tracef("flow", "compiles=%t verified=%t — structure stages %s",
		compiles, verified,
		map[bool]string{true: "run their checks", false: "record blocked"}[compiles])
	execution.examineStructure(ctx, ledger, scope, compiles, verified)
	// Recall and registration run AFTER examineStructure on purpose
	// (2026-08-24): registration's fail-closed gate (PIPE-151bg) reads this
	// attempt's own atom-verification record, which examineStructure is what
	// writes — ordered the other way round, reVerificationHeldThisAttempt
	// found no record on every live run and registration skipped every atom
	// the run had in fact verified. The ledger keys rows by stage number, so
	// the declared flow order (recall = 6) is unaffected by when the row is
	// written.
	if compiles {
		recallStarted := time.Now()
		recalled, registration := execution.recallKnownAtomsWithCandidates(
			ctx, scope, scope.worktree, <-recallCandidates)
		if recalled.Evidence == nil {
			recalled.Evidence = map[string]any{}
		}
		recalled.Evidence["final_binding_elapsed_micros"] =
			time.Since(recallStarted).Microseconds()
		recalled.Evidence["prework_reuse"] = preflight.evidence()
		recalled.Evidence["verified_memory"] = verifiedMemory.evidence()
		recalled.Evidence["preventive_lessons"] = preventiveLessons.evidence()
		// MEM-036: the regret distribution is the direct empirical answer to
		// LAD-002 -- recall-miss says the search surface is the defect,
		// registry-gap says capture is -- and until now it lived only in this
		// per-run evidence blob, where no reader could aggregate it.
		execution.recordReuseRegrets(ctx, scope, runID, recalled.Evidence)
		ledger.decide(ctx, pipeline.StageRecall, recalled)
		// Recorded through the ledger like every other stage. These two used to
		// write their own rows directly and the ledger separately declared them
		// not-implemented, so one run's records said both that registration had
		// run and that no part of this build performs it.
		ledger.decide(ctx, pipeline.StageAtomRegistration, registration.atom)
		ledger.decide(ctx, pipeline.StageMoleculeRegistration, registration.molecule)
	} else {
		ledger.blocked(ctx, pipeline.StageRecall,
			"nothing was produced, so nothing could have been reused instead")
	}
	// The appended stages (42-65) are decided here, beside the structure
	// stages, against the same final tree — the wiring packet the 2026-08-21
	// wave reserved this file for. See agent_stage_appended.go.
	execution.examineAppendedStages(ctx, ledger, scope, runID, compiles, verified)
	ledger.beginSequentialMeasurement()
	if len(preflight.presented) > 0 {
		recorded, refused := execution.recordReportedAtomInfluence(
			ctx, episode, &preflight, outcome.CompletionMessageRedacted)
		execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
			"Atom influence: %d explicit action(s) recorded, %d left retrieved-only.",
			recorded, refused))
	}

	// The evidence is assembled last and always, because a reader deciding
	// whether to trust this work needs it most when the news is bad. Whether
	// the work may then be handed over is a separate question, and the answer
	// is no while anything is still failing.
	bundle, clean := execution.assembleEvidence(ctx, taskID, ledger.currentAttempt())
	if bundle.Evidence == nil {
		bundle.Evidence = map[string]any{}
	}
	coherence := postTerminationCoherenceEvidence(
		outcome.Kind, producedTreeDigest(scope.worktree), compiles, verified, clean)
	bundle.Evidence["worker_outcome"] = coherence["worker_outcome"]
	bundle.Evidence["artifact_outcome"] = coherence["artifact_outcome"]
	bundle.Evidence["post_termination_coherence"] = coherence
	ledger.decide(ctx, pipeline.StageEvidenceBundle, bundle)
	// A model may spend its final allowed round making a valid change and
	// return limit-reached. The coordinator still builds, tests, and checks the
	// complete pipeline, so clean+verified is the authoritative convergence
	// fact. Record it here too; the transition repository's idempotency key
	// makes this a no-op when the ordinary completion branch already wrote it.
	if clean && verified {
		execution.recordConvergenceTransition(
			ctx, episode, attempts, progress.currentModel(), ledger)
	}
	if len(verifiedMemory.presented) > 0 {
		recorded, refused := execution.recordReportedInfluence(
			ctx, episode, verifiedMemory, outcome.CompletionMessageRedacted)
		execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
			"Memory influence: %d explicit action(s) recorded, %d left retrieved-only.",
			recorded, refused))
	}
	// The completion floor and the refinement ceiling, kept apart.
	//
	// The floor is: it builds, its tests pass, and it does what was asked. A run
	// that has crossed it has produced something a person can review, and
	// telling them "the work is not ready to be looked at" because branch
	// coverage came to 84% rather than the threshold, or because an atom
	// carries no registry documentation, is untrue in the way that matters: it
	// sends a reviewable program back into the queue.
	//
	// The ceiling is everything above that — coverage thresholds, registry
	// metadata, a critic's remaining opinions. Missing it is worth saying and
	// is not worth withholding the work for.
	//
	// Delivery is unchanged either way. Nothing is handed over before a person
	// accepts it, and that is not a judgement this run is entitled to make.
	// Non-empty when the acceptance gate decided no person was needed, holding
	// the reason in the gate's own words so the review record and the ledger row
	// do not paraphrase the same policy differently.
	automaticAcceptance := ""
	switch {
	case clean && verified:
		// PIPE-151a: a protected task whose protected assurance does not
		// exist must not hand itself over. On the strict path the gap blocks
		// acceptance and delivery outright; under essential-only refinement
		// the decision proceeds but carries the gap by name — visibility,
		// never silence.
		protectedGapDetail := ""
		if scope.riskLevel == domain.RiskLevelProtected {
			gap, detail := execution.protectedProfileGap(
				ctx, scope.taskID, ledger.currentAttempt())
			if gap > 0 && !refinementEssentialOnly() {
				ledger.record(ctx, pipeline.StageHumanAcceptance,
					pipeline.StateBlocked,
					"this task is risk=protected and its protected profile "+
						"is unestablished — "+detail+" — so acceptance is "+
						"structurally unavailable at any cost", nil)
				ledger.record(ctx, pipeline.StageDeliver, pipeline.StateBlocked,
					"nothing protected is delivered while the protected "+
						"profile is unestablished", nil)
				break
			}
			if gap > 0 {
				protectedGapDetail = " PROTECTED PROFILE UNESTABLISHED, " +
					"accepted under essential-only refinement for harness " +
					"finetuning: " + detail + "."
			}
		}
		// The budget snapshot is read here rather than threaded from earlier so
		// the decision uses SETTLED spend: a reservation is what a run was
		// allowed, and what it actually cost is only known once its attempts
		// have settled.
		spend := deliverySpendAuthority{AccountingUnknown: true}
		if snapshot, snapshotErr := execution.repositories.GetBudgetSnapshot(
			ctx, scope.taskID,
		); snapshotErr == nil {
			spend = spendAuthorityFromSnapshot(snapshot)
		}
		acceptance, delivery := reviewableWorkDeliveryDecision(
			compiledImplementation != nil, spend,
			execution.deliveryWorkspaceOwnershipFor(ctx, scope),
		)
		acceptance.Detail += protectedGapDetail
		ledger.record(ctx, pipeline.StageHumanAcceptance, acceptance.State,
			acceptance.Detail, nil)
		ledger.record(ctx, pipeline.StageDeliver, delivery.State,
			delivery.Detail, nil)
		// Carried to the terminal transition below. `skipped` on this stage
		// means the gate found no person was required; leaving the task in
		// awaiting-review after saying so is the record contradicting itself.
		// See automatic_acceptance.go.
		if acceptance.State == pipeline.StateSkipped {
			automaticAcceptance = automaticAcceptanceReason(spend) +
				protectedGapDetail
		}
	case checkpoint.taken && verified:
		// "Ready with advisories" is reserved for a run whose hard gates all
		// held. Rung 6 said it while a hard property-test gate had failed and
		// the task was moving to a stopped state, which is the ledger being
		// cheerful about something it had just refused.
		ledger.record(ctx, pipeline.StageHumanAcceptance, pipeline.StateBlocked,
			"the completion floor passes on revision "+checkpoint.digest+
				" — it "+checkpoint.reason+" — but this is not ready for "+
				"review: a required gate did not hold, and what it is is "+
				"recorded above", nil)
		ledger.record(ctx, pipeline.StageDeliver, pipeline.StateBlocked,
			"nothing is delivered before a person accepts it", nil)
	default:
		ledger.record(ctx, pipeline.StageHumanAcceptance, pipeline.StateBlocked,
			"the work is not ready to be looked at: something it was checked "+
				"against did not hold", nil)
		ledger.record(ctx, pipeline.StageDeliver, pipeline.StateBlocked,
			"nothing that failed its own checks is delivered", nil)
	}

	// The skip audit reads every other stage's row, so it runs after they are
	// all written and before close() sweeps the flow. Left to the sweep it would
	// record not-implemented for itself, which is the one verdict it exists to
	// make impossible to reach by accident (PIPE-042).
	//
	// PIPE-046a: audited under the same declared profile examineStructure
	// already resolves its stage declines from (declaredRunProfileFor), rather
	// than checkSkipAudit's own hardcoded pipeline.ProfileDefault. A stage the
	// profile declined in advance now audits as declined-by-profile instead of
	// being folded into unimplemented, consistent with what examineStructure
	// actually did with it. declaredRunProfileFor stays gated behind
	// planningFastPathRoutingEnabled (off by default): selectPlanningProfile's
	// own selection is unconditional, so threading THAT directly here would
	// silently reclassify every small-requirement fixture's recorded
	// platform-matrix/etc. outcome the moment this landed, with no failing
	// assertion to say so -- the same risk declaredRunProfileFor's doc comment
	// already declined to take for examineStructure. With the toggle at its
	// default this resolves to exactly pipeline.ProfileDefault, so this call's
	// behavior is unchanged unless the toggle is set.
	skipAudit := checkSkipAuditWithProfile(
		ctx, execution.repositories, scope.taskID, ledger.currentAttempt(),
		declaredRunProfileFor(scope))
	ledger.decide(ctx, pipeline.StageSkipAudit,
		validateSkipAuditApplicability(scope.worktree, skipAudit))

	execution.reportGraphFailure(ctx, scope, recorder)
	for _, journal := range journals {
		if journalErr := journal.Failure(); journalErr != nil {
			execution.say(ctx, scope, events.KindMessageFinal,
				"The work is done, but its durable tool record is incomplete: "+
					journalErr.Error())
		}
	}
	// The ledger is completed before the run says it is finished. Left to the
	// deferred sweep it closed *after* the final message, so anything reading
	// the record the moment the run announced completion could see a partial
	// flow and conclude stages were missing when they were merely late.
	ledger.close(ctx)
	execution.publishValidation(ctx, scope, outcome)
	finishedNote := completionCaveat(verified)
	if unfinished != "" {
		finishedNote = "It ran out of attempts with work still owed: " +
			unfinished + ". " + finishedNote
	}
	execution.say(ctx, scope, events.KindMessageFinal, fmt.Sprintf(
		"Finished: %s after %d round(s) and %d tool call(s). %s",
		outcome.Kind, outcome.Rounds, outcome.ToolCalls, finishedNote))
	// AUDIT-020: the completion call site. Everything above this line already
	// existed; what did not was anything that moved a finished run out of
	// "running". This records the evidence PrepareCompletion requires from the
	// validation the run's own loop already ran — it does not run anything
	// itself — and, only if every declared plan step reached durable validated
	// state, moves the task into awaiting-review. A run whose own validation
	// did not pass, or whose code does not compile, is left running with the
	// reason said above rather than completed on a weaker check.
	finished := execution.completeRunIfPossible(
		ctx, scope, taskID, runID, plan, steps, compiles, verified, clean)
	// A run may not return with its task still running.
	//
	// Completion had fifteen bare returns in it, every one a real decision —
	// the evidence did not resolve, a required stage did not hold, the revision
	// could not be read — and every one left the task in `running` with nothing
	// recorded. The ladder then waited for a terminal state nothing was going
	// to write: rung 3 verified its work at 60 seconds, finished its checks at
	// 71, and sat there until the enclosing timeout.
	//
	// A message saying a run has ended is not an ending. The durable state is.
	if !finished.Terminal {
		// A run stopped by the machinery leaves a draft worth resuming, which
		// is a different ending from work that was checked and found wanting.
		//
		// PIPE-151am: so does a run that ran out of ATTEMPTS with real work
		// on disk. Exhausting a budget is a resource event, not a quality
		// verdict — rung 154 pass 1 spent its window on transport hangs with
		// a one-bug-from-green tree and was ended `failed`, which revokes
		// write authority and forced a full re-coding pass to fix one line.
		// A produced tree makes the ending recovery-required: resumable,
		// tree preserved. `failed` remains for runs that produced nothing —
		// there a restart genuinely starts from nothing either way.
		recoverable := (providerCircuit.Open &&
			providerCircuit.Disposition == circuitRecoveryRequired) ||
			producedTreeDigest(scope.worktree) != ""
		finished = execution.finaliseNonTerminalRun(
			ctx, scope, taskID, runID, floorHeld, recoverable,
			finished.Reason)
	}

	// P1 TERMINAL-STATE COHERENCE. A run whose acceptance gate required nobody
	// does not stop at the reviewer's door. This runs only after the task is
	// durably at awaiting-review, takes the same accept path a person takes,
	// and records itself as the actor rather than borrowing a human's name.
	// A failure leaves the task exactly where it already was.
	if automaticAcceptance != "" && finished.Terminal &&
		finished.TaskState == domain.TaskStateAwaitingReview {
		if state := execution.acceptCompletedRunWithoutAPerson(
			ctx, scope, taskID, runID, automaticAcceptance,
		); state != finished.TaskState {
			finished.TaskState = state
			finished.Reason = "every required gate held and no person was " +
				"required to accept it, so it was accepted automatically"
		}
	}

	// The terminal record, last, once the state it describes is durable.
	//
	// It used to be written before this, which made it a prediction: it named a
	// verified revision and a status while the task was still running, and the
	// two could disagree with nobody the wiser. Now it reports what the store
	// will answer if someone asks.
	report := terminalReport(terminalFacts{
		status:           string(finished.TaskState),
		reason:           finished.Reason,
		floorHeld:        floorHeld,
		gatesHeld:        clean,
		verifiedRevision: checkpoint.digest,
		verifiedBecause:  checkpoint.reason,
		currentIsVerified: checkpoint.taken && (restoredFromCheckpoint ||
			producedTreeDigest(scope.worktree) == checkpoint.digest),
		advisories:            carriedAdvisories,
		attempts:              attempts,
		infrastructureRetries: infrastructure.Consecutive,
		unresolved:            unfinished,
	})
	tracePhaseTotals()
	traceBlock("final", "how this run ended:", report)
	execution.say(ctx, scope, events.KindMessageFinal, report)
	return nil
}

func (execution *AgentExecution) recordConvergenceTransition(
	ctx context.Context,
	episode storage.Episode,
	attempt int,
	rung string,
	ledger *pipelineLedger,
) {
	execution.recordAttemptTransitionWithTelemetry(ctx, episode, attempt,
		"convergence", "", rung, storage.EpisodeAttemptOutcomeConverged,
		attemptTransitionTelemetry{
			Rationale: "all required attempt-loop gates converged",
			NextRung:  rung,
			ProgressVector: ledger.repairProgressVector("convergence", "", 0,
				execution.settings.StallBeforeEscalation, nil),
		})
}

// initialTaskPlanSteps gives a new task one bounded replacement of each file
// in its chosen layout. In a shared project the path may exist because an
// earlier task used the same conventional name for an unrelated program; file
// existence alone does not make that old content this task's patch base. Later
// attempts rebuild their steps from the files this task established and remain
// patch-only.
func initialTaskPlanSteps(steps []agentloop.PlanStep) []agentloop.PlanStep {
	initial := append([]agentloop.PlanStep(nil), steps...)
	for index := range initial {
		if initial[index].Kind != agentloop.StepKindPatch {
			continue
		}
		initial[index].Kind = agentloop.StepKindEdit
		initial[index].CompletionTools = writeToolsFor(agentloop.StepKindEdit)
	}
	return initial
}

func executionStepsFromCompiledPlan(plan planning.CompiledPlan) []agentloop.PlanStep {
	steps := make([]agentloop.PlanStep, 0, len(plan.Units)+1)
	behaviorIDs := make([]string, 0, len(plan.Implementation.BehaviorUnits))
	for _, behavior := range plan.Implementation.BehaviorUnits {
		behaviorIDs = append(behaviorIDs, behavior.ID)
	}
	sort.Strings(behaviorIDs)
	bindingInstruction := ""
	if len(behaviorIDs) > 0 {
		// The eligible declaration kinds are stated because the binder
		// enforces them: rung 144 spent a window on markers whose placement
		// the instruction had never constrained.
		bindingInstruction = "; bind each reviewed behavior unit exactly once by placing //codeflux:behavior-unit <id> in the doc comment of one production function or named-type declaration: " + strings.Join(behaviorIDs, ", ")
		// PIPE-151g: the units' host-compiled contracts ride with the
		// instruction, so synthesis writes against the planner's own
		// semantic content instead of rediscovering it from the requirement.
		// Bounded, because this is prompt space: the plan's sealed copy is
		// the authority; this rendering is the working summary.
		bindingInstruction += renderUnitContractInstruction(plan.Implementation.UnitContracts)
	}
	// PIPE-151bx: one program, one entrypoint — a compiled plan carrying
	// both a root main.go and a nested cmd main invites the rung-157 stub.
	nestedMain := false
	for _, unit := range plan.Units {
		if unit.Path != "main.go" && strings.HasSuffix(unit.Path, "/main.go") {
			nestedMain = true
			break
		}
	}
	for index, unit := range plan.Units {
		// PIPE-151bw: the coordinator owns workspace scaffolding; a planned
		// go.mod/doc unit would fail materializePlannedLayout the same way
		// the recovered-layout path crashed run 9.
		if !strings.HasSuffix(unit.Path, ".go") {
			continue
		}
		if nestedMain && unit.Path == "main.go" {
			continue
		}
		summary := fmt.Sprintf("Implement %s under reviewed adaptive plan %s revision %d", unit.Path, plan.GraphID, plan.GraphRevision)
		if unit.Role == planning.FileProductionSource {
			summary += bindingInstruction
		}
		steps = append(steps, agentloop.PlanStep{
			ID: fmt.Sprintf("compiled-%02d-%s", index+1, unit.ID), Kind: agentloop.StepKindEdit,
			SummaryRedacted: summary,
			State:           agentloop.StepPending, MaterialEdit: true, ValidationRequired: true,
			ExpectedFiles: []string{unit.Path}, CompletionTools: writeToolsFor(agentloop.StepKindEdit),
		})
	}
	return append(steps, agentloop.PlanStep{ID: "verify", Kind: agentloop.StepKindTest, SummaryRedacted: "Run the reviewed repository tests", State: agentloop.StepPending, ValidationRequired: true, CompletionTools: []executor.ToolName{executor.ToolTest}})
}

// retryUnchangedLimitedAttempt separates a model loop that completed no work
// from a candidate that is ready for the delivery pipeline. Tool transactions
// deliberately reject malformed writes without touching the tree. If every
// attempted mutation was rejected, a limit-reached outcome is evidence that
// the attempt ran out of conversation, not that the planned edit is complete.
//
// Equal empty digests are not evidence: producedTreeDigest uses an empty value
// when it cannot read a tree, and an unreadable tree must continue to the
// ordinary assembly checks rather than being mistaken for an unchanged one.
func retryUnchangedLimitedAttempt(
	outcome agentloop.LoopOutcome,
	before string,
	after string,
	steps []agentloop.PlanStep,
) bool {
	return outcome.Kind == agentloop.OutcomeLimitReached &&
		before != "" && before == after && anyStepWritesAFile(steps)
}

const unchangedAttemptGuidance = "The last attempt reached its loop limit without " +
	"landing any planned file change. Read the rejected tool results, correct their " +
	"syntax or arguments, and make one valid planned change before completing."

// unchangedAttemptSendBack keeps an already-open semantic frontier authoritative
// when the model fails at tool execution. With no frontier (the initial synthesis
// case), implementation is the honest fallback gate.
func unchangedAttemptSendBack(
	activeGate string,
	activeInstruction string,
	activeBecause string,
	outcome agentloop.LoopOutcome,
) (gate string, instruction string, because string) {
	guidance := unchangedAttemptGuidance
	if outcome.ToolCalls == 0 {
		reason := strings.TrimSpace(outcome.Reason)
		if reason == "" {
			reason = "no execution reason was recorded"
		}
		guidance = "The last attempt ended without making any tool call (" +
			reason + "). Begin with one exact planned file path and make the " +
			"smallest valid planned change before reasoning about later files."
	}
	if strings.TrimSpace(activeGate) == "" ||
		strings.TrimSpace(activeInstruction) == "" {
		gate := "implementation"
		if outcome.ToolCalls == 0 {
			gate = "implementation-no-action"
		}
		return gate, guidance,
			"it made no valid worktree change"
	}
	if strings.TrimSpace(activeBecause) == "" {
		activeBecause = "the semantic obligation remains unresolved"
	}
	return activeGate, activeInstruction + "\n\n" + guidance,
		activeBecause
}

// retryUnchangedDirectionAttempt refuses to turn a model's unsupported request
// for direction into the whole run's outcome. Clarification already ran before
// this point. With open write steps and an unchanged readable tree, one bounded
// retry is cheaper and more truthful than reporting that the user omitted a
// decision no repository fact has shown to be necessary.
func retryUnchangedDirectionAttempt(
	outcome agentloop.LoopOutcome,
	before string,
	after string,
	steps []agentloop.PlanStep,
) bool {
	return outcome.Kind == agentloop.OutcomeAwaitingDirection &&
		before != "" && before == after && anyStepWritesAFile(steps)
}

// entityRevisions counts each projected entity's own revision.
//
// The client rebuilds tool, plan, and validation state by applying updates in
// order, and it requires each entity's revision to increment by exactly one. A
// run publishing everything at revision zero produced a projection the client
// refused to build, so it never connected at all and the interface reported
// "Disconnected" while the coordinator was running an agent perfectly well.
type entityRevisions struct {
	tool       uint64
	plan       uint64
	validation uint64
}

// next returns the revision one entity's next update carries.
func (revisions *entityRevisions) next(counter *uint64) uint64 {
	*counter++
	return *counter
}

// agentScope is everything one run needs about its task.
type agentScope struct {
	revisions      *entityRevisions
	requestMessage *domain.MessageID
	repositoryID   domain.RepositoryID
	graph          *agentGraphRecorder
	projectID      domain.ProjectID
	sessionID      domain.SessionID
	threadID       domain.ThreadID
	taskID         domain.TaskID
	worktree       string
	revision       string
	requirement    string
	// planningDigest is the abandoned cascade's accepted knowledge, rendered
	// as unreviewed guidance for the coding loop (PIPE-149ae). Empty when the
	// cascade promoted (the compiled plan supersedes it) or produced nothing.
	planningDigest string
	// confirmedFindings are the abandoned cascade's confirmed, blocking,
	// never-resolved hostile-review findings (PIPE-151f). A confirmed finding
	// is knowledge about the requirement, not about the cascade -- Sol's two
	// high-severity authority findings died with rung 151's cascade and the
	// fallback plan repeated exactly what they named -- so they ride to the
	// coding loop as constraints the fallback inherits.
	confirmedFindings []storage.RecordPlanningHostileReview
	// compiledPlan is the independently reviewed semantic handoff, when this
	// run was compiled from adaptive planning. It lets post-synthesis contract
	// enrichment retain exact execution/obligation/verification identities
	// instead of rediscovering identity from source prose.
	compiledPlan *planning.CompiledPlan
	// riskLevel is the risk the task already carries.
	//
	// The requirement is analysed again here to plan the work, and that
	// analysis has its own opinion about risk. The store checks the two against
	// each other, so the task's is taken as the authority: intake decided it,
	// the person was shown it, and a run must not quietly reclassify the work
	// it was approved to do.
	riskLevel domain.RiskLevel
}

// resolveScope reads the task, its conversation, and its worktree.
func (execution *AgentExecution) resolveScope(
	ctx context.Context,
	taskID domain.TaskID,
) (agentScope, error) {
	task, err := execution.repositories.GetTask(ctx, taskID)
	if err != nil {
		return agentScope{}, fmt.Errorf("read the task: %w", err)
	}
	thread, err := execution.repositories.GetThread(ctx, task.ThreadID)
	if err != nil {
		return agentScope{}, fmt.Errorf("read the thread: %w", err)
	}
	session, err := execution.repositories.GetThreadSession(ctx, thread.ID)
	if err != nil {
		return agentScope{}, fmt.Errorf("read the session: %w", err)
	}
	binding, err := execution.worktrees.GetWorktreeBinding(ctx, taskID)
	if err != nil {
		return agentScope{}, fmt.Errorf("read the task worktree: %w", err)
	}
	repository, err := execution.repositories.GetRepository(ctx, task.RepositoryID)
	if err != nil {
		return agentScope{}, fmt.Errorf("read the repository: %w", err)
	}
	return agentScope{
		revisions:      &entityRevisions{},
		requestMessage: task.RequestMessageID,
		repositoryID:   task.RepositoryID,
		projectID:      repository.ProjectID,
		sessionID:      session.ID, threadID: thread.ID, taskID: taskID,
		riskLevel: task.RiskLevel,
		worktree:  binding.WorktreePath, revision: repository.GitIdentity,
		requirement: execution.requirementOf(ctx, task),
	}, nil
}

// requirementOf reads the request the task was created from.
func (execution *AgentExecution) requirementOf(
	ctx context.Context,
	task storage.Task,
) string {
	if task.RequestMessageID == nil {
		return ""
	}
	message, err := execution.repositories.GetMessage(ctx, *task.RequestMessageID)
	if err != nil {
		return ""
	}
	// Deliberately not trimmed here (PIPE-019a). storage.RecordTaskRequirement
	// independently re-reads this same message row and re-derives its own
	// analysis from those exact bytes, so trimming on this side alone would
	// only make this copy agree with a hand-trimmed one while the store's
	// side still read the untrimmed row. The fix is that
	// storage.AnalyzeTaskRequirement now normalizes internally before it
	// derives anything, so every caller — this one, recordDurablePlan, and
	// RecordTaskRequirement's own re-derivation — computes the same analysis
	// from the same untrimmed bytes without needing to agree on trimming
	// beforehand. See PIPE-019a.
	return message.BodyRedacted
}

// agentPermissionPolicy is what a run is allowed to do.
//
// Writes inside the task's own worktree are automatic; a subprocess is not.
// PIPE-122: the approved command is discovered from the project's own build
// tooling (internal/discovery.DiscoverGoCommands,
// executor.ApprovedCommandPatternsFromDiscoveredGoCommands) rather than
// assumed to always be `go test ./...` — a module that lives below the
// worktree root, or one whose suite needs build tags to run anything at
// all, previously had its actual command silently replaced by one that
// exercised nothing.
//
// A worktree discovery cannot yet find a module in — most notably a brand
// new project's worktree before its first `go.mod` is written — keeps the
// previous hardcoded invocation as its fallback rather than approving no
// command at all: that specific case is exactly first-write-of-a-Go-project,
// which this run must still be able to test once it exists. A discovered
// command that fails its own validation is treated the same way, so a
// malformed candidate never silently ships as an approved pattern. Everything
// else reaches the approval path rather than running.
func agentPermissionPolicy(
	taskID domain.TaskID,
	worktree string,
) executor.PermissionPolicy {
	approved := []executor.ActionPattern{{
		TaskID: taskID, Tool: executor.ToolTest,
		Arguments:        []string{"go", "test", "./..."},
		WorkingDirectory: filepath.Clean(worktree),
		Effects: []executor.SideEffect{
			executor.EffectRepositoryRead, executor.EffectSubprocess,
		},
	}}
	if discovered, discoverErr := discovery.DiscoverGoCommands(worktree); discoverErr == nil {
		if patterns, patternErr := executor.ApprovedCommandPatternsFromDiscoveredGoCommands(
			taskID, worktree, discovered,
		); patternErr == nil && len(patterns) > 0 {
			approved = patterns
		}
	}
	return executor.PermissionPolicy{
		TaskID: taskID, WorktreePath: worktree, TaskActive: true,
		ApprovedCommands: approved,
	}
}

// agentLoopLimits are the ceilings one run may not exceed.
func agentLoopLimits(maximumCost providers.ExactAmount) agentloop.LoopLimits {
	return agentloop.LoopLimits{
		MaximumRounds: 8, MaximumToolCalls: 24, MaximumToolCallsPerRound: 4,
		MaximumTokens: 600000, MaximumTokensPerRound: 150000,
		MaximumWallClock: agentLoopWallClock(), MaximumCost: maximumCost,
		MaximumIdenticalFailures: 3, MaximumContextItems: 20,
		MaximumFactualEvents: 40, MaximumContextBytes: 400000,
		MaximumResultBytes: 60000,
	}
}

// agentLoopWallClock is one attempt's whole model-loop allowance, by
// transport (PIPE-150k, the same judgment PIPE-149u applied to the per-turn
// bound). Three minutes was sized for the metered API, where a round is
// seconds and eight rounds fit with room to spare. On codex-exec one round
// is a fresh CLI process costing one to three and a half minutes, so the
// same three minutes ended every attempt after at most two rounds: rung 151
// pass 32's attempt 1 died exactly 180 seconds after it began with the
// misleading diagnosis "codex model turn exceeded 10m0s", and attempt 8's
// single terra turn spent its entire attempt. Ten minutes fits roughly four
// measured codex rounds; the round, tool-call and token ceilings still
// bound the attempt on every other axis.
// Operator directive 2026-08-22: every pipeline stage gets a five-minute
// wall budget — a stage that cannot converge in five minutes is killed and
// its logs mined instead of letting it spend the run. Ten minutes was the
// first codex sizing and pass 35 spent it narrating; five forces the
// attempt to either write or yield the evidence of why it will not.
func agentLoopWallClock() time.Duration {
	if usesCodexExecTransport() {
		return 5 * time.Minute
	}
	return 3 * time.Minute
}

// worktreeContextItems seeds the first round with what the worktree holds.
func worktreeContextItems(worktree string) []agentloop.RepositoryContextItem {
	entries, err := os.ReadDir(worktree)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.Name() == ".git" {
			continue
		}
		name := entry.Name()
		if entry.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	items := []agentloop.RepositoryContextItem{
		agentContextItem("worktree-root-listing", strings.Join(names, "\n")),
	}
	for _, candidate := range []string{"go.mod", "README.md"} {
		content, readErr := os.ReadFile(filepath.Join(worktree, candidate))
		if readErr == nil && len(content) < 8000 {
			items = append(items, agentContextItem(candidate, string(content)))
		}
	}
	return items
}

// buildAgentExecution assembles the agent when a model is available.
//
// A coordinator with no provider key returns nothing rather than failing to
// start: the rest of the product — opening a repository, recording a request,
// reviewing a diff — works without one, and refusing to boot would take all of
// that away over a key the person may be about to set.
func buildAgentExecution(
	options ApplicationOptions,
	repositories *storage.Repositories,
	hub *events.Hub,
	checkpointing applicationCheckpointing,
	graphs *GraphProjectionService,
) (*AgentExecution, error) {
	settings := settingsOrDefaults(options.Settings)
	model := options.AgentModel
	buildNamed := options.AgentModelFactory
	if buildNamed != nil && model == nil {
		built, err := buildNamed(settings.FirstRung())
		if err != nil {
			return nil, err
		}
		model = built
	}
	if model == nil {
		directory := options.AgentWorkingDirectory
		if directory == "" {
			working, err := os.Getwd()
			if err != nil {
				return nil, nil
			}
			directory = working
		}
		key := ReadProviderKey(directory)
		if key == "" && !usesCodexExecTransport() {
			return nil, nil
		}
		style := settings.CodeStyle
		promptAudit, auditErr := codexmodel.PromptAuditFromEnvironment()
		if auditErr != nil {
			return nil, auditErr
		}
		buildNamed = func(name string) (agentloop.FixedModel, error) {
			return newDefaultAgentModelWithAudit(key, name, style, promptAudit)
		}
		built, err := buildNamed(settings.FirstRung())
		if err != nil {
			return nil, err
		}
		model = built
	}
	execution, err := NewAgentExecution(
		repositories, hub, repositories, model, checkpointing.redactor, graphs,
	)
	if err != nil {
		return nil, err
	}
	execution.escalate = buildNamed
	// PIPE-147j. The coordinator's own disposable root, taken from the option
	// that already declares it. A coordinator started without one owns nothing,
	// and owning nothing means no run delivers itself -- which is the safe
	// direction: the cost is that a ladder run waits for a person, and the cost
	// of the other direction is somebody's repository handed over without them.
	execution.managedWorkspaceRoot = options.WorktreeRoot
	execution.pipelineTuningAutoApprove = options.PipelineTuningAutoApprove
	execution.loopCheckpoints = checkpointing.checkpoints
	if options.PipelineTuningTransactionalRepair {
		execution.planningRepairManager = newTransactionalPlanningRepairManager(repositories)
	}
	built, err := execution.WithSettings(settings)
	if err != nil {
		return nil, err
	}
	// AUDIT-020: constructed here, at the same site that already refuses to
	// leave the coordinator half-wired over a missing provider key above.
	// Completion is genuinely optional in the same sense a model is: a
	// coordinator built without repositories or a redaction pipeline (a bare
	// test fixture, most often) runs exactly as it did before this existed,
	// and Run reports that plainly rather than failing to start over a
	// surface most callers never touch.
	if completion, validations, gate, completionErr :=
		buildAgentExecutionCompletion(repositories, checkpointing); completionErr == nil {
		built.completion = completion
		built.completionValidations = validations
		built.completionGate = gate
	}
	return built, nil
}

// settingsOrDefaults reads the zero value as "the defaults", not "empty".
//
// A caller that says nothing about settings wants a working run, not one
// refused for values it did not know it had to supply.
func settingsOrDefaults(settings pipeline.Settings) pipeline.Settings {
	if settings.Ambiguity == "" {
		return pipeline.DefaultSettings()
	}
	return settings
}

// newDefaultAgentModel builds the model a coordinator uses when none was given.
//
// The rates are declared here rather than discovered, and they are the reason
// this is a named function: a price is an operator's fact, and burying a guess
// inside the constructor would put an invented number into every budget the
// product enforces.
func newDefaultAgentModel(
	key string,
	named string,
	style string,
) (agentloop.FixedModel, error) {
	return newDefaultAgentModelWithTimeoutAndAudit(key, named, style, 0, nil)
}

func newDefaultAgentModelWithAudit(
	key string,
	named string,
	style string,
	audit *codexmodel.PromptAudit,
) (agentloop.FixedModel, error) {
	return newDefaultAgentModelWithTimeoutAndAudit(key, named, style, 0, audit)
}

func newDefaultAgentModelWithTimeoutAndAudit(
	key string,
	named string,
	style string,
	timeout time.Duration,
	audit *codexmodel.PromptAudit,
) (agentloop.FixedModel, error) {
	rung, err := pipeline.ParseRung(named)
	if err != nil {
		return nil, err
	}
	// ONE RATE TABLE, BOTH TRANSPORTS.
	//
	// The table is built before the transport is chosen, so codex-exec and the
	// metered API price from the same numbers. That matters twice over: a
	// ladder that priced the two transports differently could not compare a
	// codex run against an API run, and -- because the unmatched arm below
	// refuses -- an unpriced tier now cannot dispatch on EITHER transport. A
	// tier nobody priced must not be shadow-priced any more than it may be
	// billed.
	//
	// For codex-exec these are SHADOW rates by operator ruling (2026-08-27):
	// the subscription is unmetered and was charged nothing per request, so
	// this is what the same turns would have cost at market/API rates, carried
	// so an invisible cost layer is still visible. It is not a claim that the
	// subscription billed per request.
	perMillionCents := func(cents int64) providers.ExactAmount {
		// cents / 100 is a USD amount PER MILLION TOKENS. The old
		// 100,000,000 denominator divided by another million in Cost and then
		// entered major units directly into a minor-unit storage field.
		amount, err := providers.NewExactAmount("USD", cents, 100)
		if err != nil {
			return providers.UnknownAmount("USD")
		}
		return amount
	}
	// Rates per model, because escalation exists to spend more and a ladder
	// that priced every rung at the cheap model's rates would report the same
	// cost whichever model ran. The budget the product enforces would then be
	// enforcing a number that stopped being true the moment a run escalated.
	//
	// Effort does not appear here: it changes how many reasoning tokens are
	// used, while changing model changes these rates. The default ladder climbs
	// all three models at low effort before raising Sol to high.
	input, cached, cacheWrite, output := int64(100), int64(10), int64(125), int64(600)
	switch rung.Model {
	case pipeline.ModelLuna:
		// Explicit, so the initializer is not also the unmatched arm. Without
		// this case Luna's rates are what every unrecognised model silently
		// gets, which is the defect below refusing to happen quietly.
	case pipeline.ModelTerra:
		input, cached, cacheWrite, output = 200, 20, 250, 1200
	case pipeline.ModelSol:
		input, cached, cacheWrite, output = 500, 50, 625, 3000
	default:
		// A known-but-unpriced model is a tier somebody added to
		// KnownModels() without rates. Pricing it at the cheapest tier is a
		// confident wrong number; refusing is the honest failure.
		return nil, fmt.Errorf(
			"model %q has no rate table entry, so its spend cannot be "+
				"priced; add its rates beside the other tiers", rung.Model)
	}
	price := providers.TokenPrice{
		UnitVersion: "usd-per-million-tokens-v1",
		EffectiveAt: time.Date(2026, time.August, 27, 0, 0, 0, 0, time.UTC),
		Source:      "operator-shadow-market-rate-card-2026-08-27",
		Input:       perMillionCents(input), CachedInput: perMillionCents(cached),
		CacheWrite: perMillionCents(cacheWrite), Output: perMillionCents(output),
		Reasoning: perMillionCents(output),
	}
	if usesCodexExecTransport() {
		model, err := codexmodel.New(codexmodel.Options{
			Model: rung.Model, Effort: rung.Effort,
			StyleDirective: styleDirectiveFor(style), Timeout: timeout,
			PromptAudit: audit, Price: price,
		})
		if err != nil {
			return nil, err
		}
		// PIPE-165e: there is no layer to select. codexmodel.New installs the
		// SchemaFlux transport itself, so this seam is a constructor call and
		// nothing else.
		return model, nil
	}
	return openaimodel.New(openaimodel.Options{
		APIKey:         key,
		Model:          rung.Model,
		Effort:         rung.Effort,
		StyleDirective: styleDirectiveFor(style),
		Timeout:        timeout,
		Price:          price,
	})
}

// ModelTransportEnvironment selects how real fixed-model turns leave the
// process. The default remains the metered Responses API; codex-exec uses the
// operator's existing Codex login and never reads the repository API key.
const ModelTransportEnvironment = "CODEFLUX_MODEL_TRANSPORT"

func usesCodexExecTransport() bool {
	return strings.EqualFold(
		strings.TrimSpace(os.Getenv(ModelTransportEnvironment)), "codex-exec")
}

// graphPlanStepsOf renders plan steps for the diagram.
func graphPlanStepsOf(steps []agentloop.PlanStep) []graphPlanStep {
	result := make([]graphPlanStep, 0, len(steps))
	for _, step := range steps {
		result = append(result, graphPlanStep{ID: step.ID, Summary: step.SummaryRedacted})
	}
	return result
}

// reportGraphFailure says once why the diagram stopped being drawn.
//
// A panel that is simply empty is indistinguishable from a run that did
// nothing, so the reason is put where a person is already looking.
func (execution *AgentExecution) reportGraphFailure(
	ctx context.Context,
	scope agentScope,
	recorder *agentGraphRecorder,
) {
	failure := recorder.Failure()
	if failure == nil || recorder.reported {
		return
	}
	recorder.reported = true
	execution.say(ctx, scope, events.KindMessageFinal,
		"The task diagram stopped updating: "+failure.Error())
}

// adoptDurablePlanSteps renames the loop's steps to the recorded plan's own.
//
// The loop and the store each had their own step identities for the same plan,
// paired only by position. Everything downstream — the tool journal, the plan
// projection, the diagram — names a step, and each of them named one the stored
// plan did not have. One vocabulary removes the whole class of mismatch rather
// than translating between them at every boundary.
func adoptDurablePlanSteps(
	steps []agentloop.PlanStep,
	plan durablePlan,
) []agentloop.PlanStep {
	if len(plan.Steps) == 0 {
		return steps
	}
	adopted := make([]agentloop.PlanStep, 0, len(steps))
	var unmapped []string
	for _, step := range steps {
		if durable, present := plan.Steps[step.ID]; present {
			step.ID = durable
			// Durable storage calls every mutation an edit, while the live plan
			// distinguishes an existing file because it must be changed by patch.
			// Keep the narrower live contract and make it explicit in the step the
			// model reads. Collapsing this to a whole-file edit let refinement
			// rewrite every source and test file, repeatedly changing signatures
			// that had already passed.
			if step.Kind == agentloop.StepKindPatch {
				step.SummaryRedacted = "Patch the existing file with apply-patch; " +
					"apply-edit cannot complete this step. One apply-patch call " +
					"changes exactly this one file; send every other file in its " +
					"own call under that file's step. " + step.SummaryRedacted
			}
			adopted = append(adopted, step)
			continue
		}
		// A step the durable plan does not know is dropped, and said so.
		//
		// It used to be kept with its local identity, which the store then
		// refuses on every read: "load plan step state: database constraint:
		// step does not belong to run plan". That arrives mid-attempt, names no
		// step, and reaches the coordinator as an unrecognised loop error —
		// which costs an attempt each time and, three times over, the run.
		// Ladder rung 18 on 2026-08-04 lost two whole passes to it and the
		// trace said only "the loop refused the attempt".
		//
		// Dropped rather than kept, because a step the plan never recorded is
		// one no tool call can be attributed to: keeping it offers the run work
		// it will be refused for doing.
		unmapped = append(unmapped, step.ID)
	}
	if len(unmapped) > 0 {
		tracef("plan", "%d step(s) are not in the recorded plan and were "+
			"dropped: %s", len(unmapped), strings.Join(unmapped, ", "))
	}
	return adopted
}

// refreshDurablePlanSteps preserves the durable identities adopted before the
// attempt loop. Rebuilding from file names creates new local IDs, which cannot
// be attributed to the recorded plan and are consequently all dropped.
func refreshDurablePlanSteps(worktree string, steps []agentloop.PlanStep) []agentloop.PlanStep {
	refreshed := append([]agentloop.PlanStep(nil), steps...)
	for index := range refreshed {
		step := &refreshed[index]
		if len(step.ExpectedFiles) != 1 || !step.MaterialEdit {
			continue
		}
		step.Kind = writeStepKindFor(worktree, step.ExpectedFiles[0])
		step.CompletionTools = writeToolsFor(step.Kind)
	}
	return refreshed
}

// pricedModel is a model that declares what it charges.
//
// The rates are an operator's fact rather than something a client discovers,
// so a model that does not declare them registers as pricing that is not
// known. That is a true statement; a zero rate would not be.
type pricedModel interface {
	Price() providers.TokenPrice
}

// registerProvider records the provider this run's model belongs to.
func (execution *AgentExecution) registerProvider(
	ctx context.Context,
	model agentloop.FixedModel,
) (storage.RegisteredProvider, error) {
	identity := model.Identity()
	registration := storage.EnsureProviderRegistration{
		DisplayName:     identity.Provider.Provider,
		ProviderType:    identity.Provider.Adapter,
		AdapterName:     identity.Provider.Adapter,
		AdapterVersion:  identity.Provider.AdapterVersion,
		ProviderVersion: identity.Provider.ProviderVersion,
		// The endpoint is the adapter's own, and it is recorded redacted
		// because a configured endpoint can carry a key in its query.
		EndpointRedacted: identity.Provider.Provider + "/" + identity.Provider.Adapter,
		CapabilitiesJSON: `{"tools":true}`,
		ModelIdentifier:  identity.Model,
		ModelVersion:     identity.Revision,
	}
	if priced, declares := model.(pricedModel); declares {
		price := priced.Price()
		registration.Currency, registration.Prices = providerPrices(price)
		registration.PricingUnitVersion, registration.PricingEffectiveAt, registration.PricingSourceRedacted = price.UnitVersion, price.EffectiveAt, price.Source
	}
	return execution.repositories.EnsureProviderRegistration(ctx, registration)
}

// providerPrices renders declared rates in the store's own vocabulary.
//
// A rate is per million tokens here and per token denominator there, and both
// are exact integers rather than a converted float, so the conversion carries
// the denominator through instead of computing a rate.
func providerPrices(
	price providers.TokenPrice,
) (domain.CurrencyCode, []storage.ProviderPriceComponent) {
	var currency domain.CurrencyCode
	var components []storage.ProviderPriceComponent
	for kind, amount := range map[string]providers.ExactAmount{
		"input": price.Input, "cached-input": price.CachedInput,
		"cache-write": price.CacheWrite, "output": price.Output,
		"reasoning": price.Reasoning,
	} {
		if !amount.Known || amount.Denominator < 1 {
			continue
		}
		parsed, err := domain.ParseCurrencyCode(amount.Currency)
		if err != nil {
			continue
		}
		currency = parsed
		components = append(components, storage.ProviderPriceComponent{
			UsageKind: kind,
			// ExactAmount is major currency per million tokens; storage is minor
			// currency units per token. Carry both factors explicitly.
			MinorNumerator: amount.Numerator * 100, TokenDenominator: amount.Denominator * 1_000_000,
		})
	}
	sort.Slice(components, func(first, second int) bool {
		return components[first].UsageKind < components[second].UsageKind
	})
	return currency, components
}

// styleDirectiveFor renders the house style a project asked for.
//
// The neutral directive states only what is true of any working program in any
// style. Everything beyond it is a preference, and a preference the engine
// applies without being asked is a bias wearing the clothes of a standard: it
// would make the pipeline produce one kind of code well and quietly penalise
// every other kind.
func styleDirectiveFor(style string) string {
	if style == pipeline.StyleFunctional {
		return neutralStyleDirective + "\n\n" + FunctionalStyleDirective
	}
	return neutralStyleDirective
}

// neutralStyleDirective is what any working program owes, whatever its shape.
//
// Each line here is a property an imperative program, an object-oriented one
// and a functional one all need. Nothing in it prefers one over another.
const neutralStyleDirective = `Write complete, working code.
- No placeholders, no TODOs, no elided bodies, no functions that return a fixed value standing in for real work.
- Report failures rather than discarding them. A caller must be able to tell a failure from a result.
- Match the conventions already in the repository: its naming, its error handling, its comment density.
- Prefer the clearest expression of the task over the shortest or the cleverest.
- Choose data structures from the operations the requirement needs. Do not repeatedly sort, compile patterns, or scan a collection for invariant membership inside a loop when that work can be performed once. Preallocate output when a trustworthy bound is already known; do not guess a large capacity.
- For every core function whose work scales with a slice, string, map, numeric loop bound, or repeated input, add Benchmark<Name> using four numeric sub-benchmarks. Keep the implied work bounded: use 1, 8, 64, 512 for near-linear work, 1, 4, 16, 64 for quadratic work, and 1, 2, 4, 8 for cubic-or-higher work. Encode labels with strconv.Itoa(size) or fmt.Sprintf("%d", size), and make size shape the prepared input; changing only the label is not growth evidence. Build inputs before the timer, call b.ReportAllocs, keep the result observable, and benchmark the core rather than process startup. The benchmark is evidence, not a target: never weaken semantics to improve it.
- Keep command integration tests fast and bounded. Build a command once per test package and reuse the binary, or test most cases through an importable core plus one representative command boundary. Do not invoke go run separately for every test case.
- Change an existing file with apply-patch, not by rewriting it. Write the patch as "*** Update File: <path>", then "@@", then the lines to remove prefixed "-", the lines to add prefixed "+", and enough unprefixed context to identify one location. One apply-patch call changes exactly one file: when production code and tests both need edits, issue a separate call for each file. Use the whole-file tool to create a file, and to replace one only when most of it is genuinely changing.

Every function you write is finished only when all three of these are true:
- It has a test that calls it directly, not merely through something else that uses it. Cover the cases where it refuses or returns nothing, not only the case where it works.
- It has a doc comment on the declaration, starting with its name, saying what it is for, what its arguments mean, what it returns, and how it works.
- It does one thing.

A function that compiles and passes a test of its caller is not finished. Write the test and the comment as you write the function, not afterwards.`

// FunctionalStyleDirective is one house style a project may ask for.
//
// It is a house style, not a rule the tools enforce, and it is stated once here
// so every run is shaped the same way rather than depending on how a particular
// request happened to be worded. The evidence for stating it: asked for a
// program with no style named, the model produced one imperative main with the
// whole computation inlined and no function boundary anywhere in it — code that
// worked and that nothing could test, because there was nothing to call. Asked
// for a pure core, the same model produced one immediately. The difference was
// the specification, not the capability.
//
// It asks for the shape rather than the vocabulary. Go has no sum types and no
// do-notation, and a directive demanding Haskell in Go would produce something
// worse than either. What transfers is: small total functions, values instead
// of mutation, effects pushed to the edge, and errors carried as data.
const FunctionalStyleDirective = `Write in a functional style.
- Build the program out of small, total functions that each do one thing and are named for what they return, not for what they do to something.
- Keep the computation pure: a function's result must depend only on its arguments. Do not read the clock, the environment, the filesystem, or global state inside it.
- Push every effect to the edge. Input, output, and failure reporting belong in main or in a thin shell around the core; the core neither prints nor reads.
- Prefer returning new values to mutating existing ones. Build and return a result rather than filling in a variable declared above.
- Carry failure as a value that flows through the computation and is handled at the edge. Never discard an error, and never let a failure exit silently.
- Compose the pipeline out of those functions rather than inlining the steps into one body.
- Give the program a testable seam and test that, not main. Put the work in a function taking an io.Reader and an io.Writer and returning an error, and let main do nothing but wire os.Stdin, os.Stdout and os.Args to it and report failure. Tests then pass a strings.Reader and a bytes.Buffer, which cannot deadlock.
- Never reassign os.Stdin or os.Stdout in a test. Swapping them for an os.Pipe and then reading to EOF blocks forever unless the write end is closed first, and a deferred close runs too late — that is a hang, not a failure, and it stops the run rather than reporting anything. The built program is already run against the acceptance examples, so a test never needs to fake standard input.
- Assert that a failure happened, not what it was called. Unless the request states the wording of an error, a test must check that an error was returned, that it is the sentinel or type the code declares, and that no plausible-looking value came back with it. Never assert the exact text of a message the request did not specify: the wording is the implementation's to choose, a test that pins it fails the next time anyone rephrases it, and it turns a correct program into a failing one for a reason nobody asked about.
- This is a house style, not a licence to invent machinery: use plain Go, and do not add abstractions the task does not need.`

// validationDetail says what the run's own verification actually did.
func validationDetail(narrator *narratingExecutor) string {
	switch {
	case !narrator.ranValidation:
		return "the run never reached its validation step, so nothing it " +
			"produced has been checked"
	case narrator.validationFailed:
		return "the project's own test command ran and did not pass"
	case narrator.filesChangedSinceValidation:
		return "files were written after the last test run, so what the run " +
			"leaves behind has not been checked as it stands"
	default:
		return "the project's own test command ran and passed in the worktree"
	}
}

// postTerminationCoherenceEvidence makes model termination and candidate
// coherence separate facts. No worker label, including implementation-complete
// or limit-reached, determines artifact readiness: only the exact post-terminal
// tree plus independent compilation, plan-bound verification, and a clean
// hard-gate bundle may make it reviewable.
func postTerminationCoherenceEvidence(
	kind agentloop.OutcomeKind,
	treeDigest string,
	compiles, verified, clean bool,
) map[string]any {
	coherent := len(treeDigest) == 64 && compiles && verified && clean
	artifactOutcome := "not-review-ready"
	candidateState := "open"
	if coherent {
		artifactOutcome = "review-ready"
		candidateState = "certified-candidate-frozen"
	}
	return map[string]any{
		"policy":                    "post-terminal-coherence-v2",
		"applicable":                true,
		"worker_outcome":            string(kind),
		"artifact_outcome":          artifactOutcome,
		"candidate_state":           candidateState,
		"current_tree_digest":       treeDigest,
		"compilation_passed":        compiles,
		"verification_passed":       verified,
		"hard_gate_bundle_clean":    clean,
		"coherent_for_human_review": coherent,
		"review_state_model":        "task awaiting-review freezes the artifact; run validating means its terminal human decision is still pending, and that decision resolves both atomically",
		"rule":                      "a model limit cannot imply completion; only the post-terminal current tree, plan-bound validation, and clean hard-gate bundle may establish review coherence",
	}
}

// completionCaveat is what a person is told about how much the result is worth.
//
// A run that verified its work and one that did not both used to end with the
// same sentence. The difference is the only thing that decides whether the
// change is ready to look at, so it is said in the message rather than left in
// a table somebody would have to go and read.
func completionCaveat(verified bool) string {
	if verified {
		return "The change is in this task's worktree and its tests pass."
	}
	return "The change is in this task's worktree but it is NOT verified: " +
		"treat it as a draft, not as finished work."
}

// assemble reports whether what the run wrote actually builds.
//
// It compiles the whole module rather than only the package the plan named. A
// change that builds in isolation and breaks its caller is still a broken
// repository, and the person who would find that out is the next one to run
// the build.
func (execution *AgentExecution) assemble(
	ctx context.Context,
	worktree string,
) error {
	build := exec.CommandContext(ctx, "go", "build", "./...")
	build.Dir = worktree
	output, err := build.CombinedOutput()
	if err == nil {
		return nil
	}
	// The compiler's own words are kept, bounded. A summary would drop the
	// file and line, which are the only parts that make the next attempt
	// cheaper than the last one.
	message := strings.TrimSpace(string(output))
	const bound = 4000
	if len(message) > bound {
		message = message[:bound] + "\n… (truncated)"
	}
	if message == "" {
		message = err.Error()
	}
	return errors.New(message)
}

// assembleExactTree rebuilds the final candidate and proves that the build
// observed the same produced bytes before and after it ran. Build artifacts
// are excluded by ProducedTreeSHA256; a changed digest therefore means source
// or another retained candidate input changed underneath certification.
func (execution *AgentExecution) assembleExactTree(
	ctx context.Context,
	worktree string,
) error {
	return assembleStableProducedTree(worktree, func() error {
		return execution.assemble(ctx, worktree)
	})
}

func assembleStableProducedTree(worktree string, assemble func() error) error {
	before, err := workspace.ProducedTreeSHA256(worktree)
	if err != nil || len(before) != 64 {
		if err == nil {
			err = errors.New("produced tree digest is not a full sha256")
		}
		return fmt.Errorf("identify tree before final assembly: %w", err)
	}
	assembled := assemble()
	after, err := workspace.ProducedTreeSHA256(worktree)
	if err != nil || len(after) != 64 {
		if err == nil {
			err = errors.New("produced tree digest is not a full sha256")
		}
		return fmt.Errorf("identify tree after final assembly: %w", err)
	}
	if before != after {
		return fmt.Errorf(
			"produced tree changed during final assembly: before %s, after %s",
			before, after,
		)
	}
	return assembled
}

// allPlanStepsValidated identifies the only safe zero-model resume: the
// durable run binding contains exactly the steps this execution adopted and
// every one already carries validated state. Any read error, stale/missing
// step, extra step, or weaker state falls back to the ordinary loop.
func (execution *AgentExecution) allPlanStepsValidated(
	ctx context.Context,
	runID domain.RunID,
	steps []agentloop.PlanStep,
) bool {
	if len(steps) == 0 {
		return false
	}
	statuses, err := execution.repositories.ListPlanStepStates(ctx, runID)
	if err != nil {
		return false
	}
	return exactValidatedStepSet(runID, steps, statuses)
}

func exactValidatedStepSet(
	runID domain.RunID,
	steps []agentloop.PlanStep,
	statuses []storage.PlanStepStatus,
) bool {
	if len(steps) == 0 || len(statuses) != len(steps) {
		return false
	}
	expected := make(map[string]struct{}, len(steps))
	for _, step := range steps {
		if step.ID == "" {
			return false
		}
		expected[step.ID] = struct{}{}
	}
	if len(expected) != len(steps) {
		return false
	}
	for _, status := range statuses {
		if status.RunID != runID || status.State != storage.PlanStepValidated {
			return false
		}
		if _, ok := expected[status.PlanStepID]; !ok {
			return false
		}
		delete(expected, status.PlanStepID)
	}
	return len(expected) == 0
}

// assemblyDetail says what the compiler found, for the record.
func assemblyDetail(assembled error) string {
	if assembled == nil {
		return "the module compiles"
	}
	return "the module does not compile: " + assembled.Error()
}

// programState reports whether a program exists, rather than whether files do.
//
// Files that do not compile are not a program. Recording this as satisfied
// because something was written is how a run comes to report that it produced
// something it did not.
func programState(compiles bool) pipeline.State {
	if compiles {
		return pipeline.StateSatisfied
	}
	return pipeline.StateFailed
}

// programDetail says what the run actually left behind.
func programDetail(compiles bool) string {
	if compiles {
		return "the run left work in the task worktree and it builds"
	}
	return "the run left files in the task worktree but they do not build, " +
		"so no program was produced"
}

// decompositionGaps compares what the request named against what the plan
// covers.
//
// It returns the files the request asked for that no step will write, and the
// files steps will write that the request never mentioned. Both are defects
// and they are different ones: the first drops work, the second invents it.
//
// A request that names no file at all is the exception, and it is the common
// case rather than a corner: "write a program that prints the sum of its
// arguments" delegates the layout to the run, which is the product's whole
// premise. Judging planned files against an empty asked-set marked every one
// of them as invented, so the gate could not be passed by any plan whatsoever
// — the model wrote correct code and the flow refused it at stage four,
// reproduced on two unrelated ladder rungs. Delegation is not invention: with
// nothing named there is no stated intent for a planned file to contradict,
// so the second arm has nothing to say and stays silent. The first arm is
// unaffected either way, because a request that named nothing cannot have
// named something a step then dropped.
func decompositionGaps(
	requirement string,
	steps []agentloop.PlanStep,
) (uncovered []string, unasked []string) {
	analysis, err := storage.AnalyzeTaskRequirement(requirement)
	if err != nil {
		return nil, nil
	}
	planned := map[string]bool{}
	for _, step := range steps {
		for _, file := range step.ExpectedFiles {
			planned[file] = true
		}
	}
	asked := map[string]bool{}
	for _, file := range analysis.ExplicitFiles {
		asked[file] = true
		if !planned[file] {
			uncovered = append(uncovered, file)
		}
	}
	// Nothing named means the layout was delegated, so there is no stated
	// intent for a planned file to contradict. See this function's own
	// comment: without this the gate is unpassable for every request that
	// describes behaviour rather than files.
	if len(asked) > 0 {
		for file := range planned {
			// A test file the run adds for a source file the request named is
			// wanted work, not invented work: the request asked for the
			// behaviour and the product requires it be tested.
			if asked[file] || asked[strings.TrimSuffix(file, "_test.go")+".go"] {
				continue
			}
			unasked = append(unasked, file)
		}
	}
	sort.Strings(uncovered)
	sort.Strings(unasked)
	return uncovered, unasked
}

// decompositionDetail says which way the decomposition failed.
func decompositionDetail(uncovered, unasked []string) string {
	switch {
	case len(uncovered) == 0 && len(unasked) == 0:
		return "every explicit path is covered, and every inferred path belongs " +
			"to the validated plan layout"
	case len(unasked) == 0:
		return "the request named files no step will write: " +
			strings.Join(uncovered, ", ")
	case len(uncovered) == 0:
		return "steps will write files the request never named: " +
			strings.Join(unasked, ", ")
	default:
		return "the request named " + strings.Join(uncovered, ", ") +
			" with no step, and steps will write " +
			strings.Join(unasked, ", ") + " which nobody asked for"
	}
}

// acceptanceDetail states what the request is judged against (PIPE-019).
func acceptanceDetail(count int, blocksPresent int) string {
	if count == 0 && blocksPresent > 0 {
		// Seen and declined, not absent. An author who wrote a block and was
		// told they wrote none has no way to tell a typo from an omission,
		// and the two have completely different repairs: close the marker, or
		// supply an expected output, versus write an example at all.
		return fmt.Sprintf(
			"the request opens %d acceptance block(s) and none of them "+
				"yields an executable example: a block must be closed with "+
				"%s and must carry a non-empty expected: output",
			blocksPresent, acceptanceClose)
	}
	if count == 0 {
		return "the request carries no executable acceptance example, so " +
			"nothing external would check whether the finished work does " +
			"what was asked"
	}
	return fmt.Sprintf("the request was recorded as a message and carries %d "+
		"executable acceptance example(s) the finished work must satisfy",
		count)
}

// revalidateAfterWrite runs the project's suite because the worktree moved
// since the last time the run ran it.
//
// The verdict this replaces was about code that no longer exists: a run that
// tested, then edited, then stopped reported "the project's own test command
// ran and passed" for a worktree that did not build. Rather than refuse such a
// run outright — which fails it for something a single command would settle —
// the command is run here and the real answer recorded.
//
// Mediated (2026-08-24, security finding 2 of the 2026-08-21 wave): this
// runs the produced module's own TestMain and init(), which is model-authored
// code, so it goes through the same PIPE-131 boundary every other
// verification stage uses rather than a raw exec.
func (execution *AgentExecution) revalidateAfterWrite(
	ctx context.Context, worktree string,
) (bool, string) {
	return revalidateAfterWriteWithRunner(
		ctx, worktree, execution.mediatedVerificationStageRunner)
}

// revalidateAfterWriteWithRunner is revalidateAfterWrite with its command
// boundary injectable, the same idiom every other runner-shaped stage uses.
func revalidateAfterWriteWithRunner(
	ctx context.Context, worktree string, runner verificationStageRunner,
) (bool, string) {
	output, succeeded, _, err := runner(
		ctx, worktree, "revalidate-after-write",
		[]string{"test", suiteTimeout, "-count=1", "./..."},
		30*time.Minute)
	if err == nil && succeeded {
		return true, "files were written after the run's own last test, so " +
			"the suite was run again here and passed"
	}
	if err != nil {
		return false, "files were written after the run's own last test, and " +
			"the mediated re-run could not be performed: " + err.Error()
	}
	return false, "files were written after the run's own last test, so the " +
		"suite was run again here and did not pass: " +
		meaningfulFailureExcerpt(output)
}

// meaningfulFailureExcerpt retains enough adjacent diagnostics to act on.
// Returning only Go's first non-status line often returned the package header
// ("# module/package") and discarded the following file:line compiler error;
// for test failures it discarded the assertion message after "--- FAIL". A
// bounded excerpt costs little context and prevents blind repair turns.
func meaningfulFailureExcerpt(output string) string {
	const maxLines = 8
	const maxBytes = 1200
	lines := make([]string, 0, maxLines)
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "?") ||
			strings.HasPrefix(trimmed, "ok ") || trimmed == "FAIL" {
			continue
		}
		lines = append(lines, trimmed)
		if len(lines) == maxLines {
			break
		}
	}
	if len(lines) == 0 {
		return "the suite reported no readable failure"
	}
	excerpt := strings.Join(lines, "\n")
	if len(excerpt) > maxBytes {
		return excerpt[:maxBytes]
	}
	return excerpt
}

// firstMeaningfulLine is the first line of command output worth quoting.
//
// Go prints package status lines before it prints what broke, so the first
// line of a failing run is routinely "? pkg [no test files]" — which reads as
// success and is why a failure once went unnoticed in a stage's own detail.
func firstMeaningfulLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "?") ||
			strings.HasPrefix(trimmed, "ok ") {
			continue
		}
		if len(trimmed) > 200 {
			return trimmed[:200]
		}
		return trimmed
	}
	return "the suite reported no readable failure"
}

// withUnderlyingCause renders an error together with the deepest cause its
// own text leaves out.
//
// providers.Failure formats as "provider <operation> failed: <kind>" and never
// mentions what it wrapped, so an infrastructure death traced as "transport" —
// which is also the bucket every unrecognised error falls into — while whether
// it was a connection reset, a TLS failure or an EOF was one Unwrap away and
// never asked for. That is the difference between a fact about the network and
// a fact about the provider, and the run that hit it is the only one that had
// the answer.
//
// Appended rather than substituted: the kind is what the circuit decided on and
// it stays first, because a line that reads as the root cause alone invites the
// opposite mistake.
func withUnderlyingCause(err error) string {
	if err == nil {
		return ""
	}
	rendered := err.Error()
	var extra []string
	seen := map[string]bool{}
	var walk func(error, int)
	walk = func(current error, depth int) {
		if current == nil || depth > 8 {
			return
		}
		// Both wrapping shapes, because the one that matters here is the tree.
		// The retry layer builds fmt.Errorf("%w: %w", …), which produces an
		// Unwrap() []error and makes errors.Unwrap return nil — so a walk that
		// followed the chain alone stopped at the top and appended nothing,
		// which is what the first version of this did.
		switch unwrapped := current.(type) {
		case interface{ Unwrap() []error }:
			for _, branch := range unwrapped.Unwrap() {
				walk(branch, depth+1)
			}
			return
		case interface{ Unwrap() error }:
			if next := unwrapped.Unwrap(); next != nil {
				walk(next, depth+1)
				return
			}
		}
		// A leaf. Worth saying only if the rendered message does not already
		// say it, which most of them do: almost everything here wraps with %w
		// and prints what it wrapped. providers.Failure is the exception this
		// exists for — it renders its kind and never its cause.
		text := strings.TrimSpace(current.Error())
		if text == "" || seen[text] || strings.Contains(rendered, text) {
			return
		}
		seen[text] = true
		extra = append(extra, text)
	}
	walk(err, 0)
	if len(extra) == 0 {
		return rendered
	}
	return rendered + " (" + strings.Join(extra, "; ") + ")"
}

// providerOutcomeOf names what the transport did, as a typed outcome rather
// than a sentence about it.
//
// The distinction is recorded because the three are not the same problem: a
// rate limit clears on its own, an exhausted retry budget means the provider
// answered and kept failing, and a transport error may be this machine's
// network. Reading any of them off console text would collapse them into one.
func providerOutcomeOf(err error) string {
	switch {
	case errors.Is(err, providers.ErrRateLimited):
		return "rate-limited"
	case errors.Is(err, providers.ErrRetryBudgetExhausted):
		return "retry-budget-exhausted"
	case errors.Is(err, providers.ErrTransport):
		return "transport-failed"
	default:
		return "unavailable"
	}
}

// terminalFacts is everything a reader needs to know how a run ended.
type terminalFacts struct {
	status string
	reason string
	// floorHeld, gatesHeld and currentIsVerified are three separate questions
	// that one boolean used to answer badly.
	//
	// Does the tree that exists now build, pass its tests and do what was
	// asked; did every required gate hold; and is this tree the one the
	// checkpoint verified. Rung 5 restored a verified revision and then
	// reported "the work was never verified" — true of the gates, false of the
	// tree, and stated as though it were both.
	floorHeld             bool
	gatesHeld             bool
	verifiedRevision      string
	verifiedBecause       string
	currentIsVerified     bool
	advisories            []adversarialFinding
	attempts              int
	infrastructureRetries int
	unresolved            string
}

// terminalReport renders the ending as something a person reads once and knows
// where they stand.
func terminalReport(facts terminalFacts) string {
	var report strings.Builder
	fmt.Fprintf(&report, "Final status: %s", facts.status)
	if facts.reason != "" {
		fmt.Fprintf(&report, " — %s", facts.reason)
	}
	report.WriteString(".\n")
	// Three facts, stated separately, because one boolean answered them badly.
	//
	// Whether the tree that exists now passes the completion floor, whether
	// every required gate held, and whether this tree is the one the checkpoint
	// verified are three different questions. Rung 5 restored a verified
	// revision and reported "the work was never verified" — true of the gates,
	// false of the tree, and said as though it were both.
	switch {
	case facts.floorHeld:
		report.WriteString(
			"The worktree builds, passes its tests, and reproduces the " +
				"acceptance examples.\n")
	case facts.verifiedRevision != "":
		report.WriteString(
			"The worktree does not currently pass the completion floor, " +
				"though a revision of this work did.\n")
	}
	if !facts.gatesHeld {
		report.WriteString(
			"Not every required gate held; what is outstanding is listed " +
				"below.\n")
	}
	if facts.verifiedRevision == "" {
		report.WriteString(
			"No revision of this work was ever verified, so there is nothing " +
				"here that is known to build, pass its tests and do what was " +
				"asked.\n")
	} else {
		fmt.Fprintf(&report,
			"Verified revision %s, which %s.\n",
			facts.verifiedRevision, facts.verifiedBecause)
		if facts.currentIsVerified {
			report.WriteString("The worktree is that revision.\n")
		} else {
			report.WriteString(
				"The worktree is NOT that revision: later work changed it and " +
					"was not verified.\n")
		}
	}
	fmt.Fprintf(&report, "Attempts: %d", facts.attempts)
	if facts.infrastructureRetries > 0 {
		fmt.Fprintf(&report, ", of which %d were lost to the provider rather "+
			"than spent on the work", facts.infrastructureRetries)
	}
	report.WriteString(".\n")
	if facts.unresolved != "" {
		fmt.Fprintf(&report, "Unresolved: %s\n", facts.unresolved)
	}
	if len(facts.advisories) > 0 {
		fmt.Fprintf(&report,
			"%d advisory finding(s), carried rather than fixed — none of them "+
				"is a demonstrated defect:\n", len(facts.advisories))
		for _, advisory := range facts.advisories {
			fmt.Fprintf(&report, "  - %s: %s\n", advisory.Where, advisory.What)
		}
	}
	return strings.TrimRight(report.String(), "\n")
}

// maximumUnrecognisedLoopErrors bounds how many times a run absorbs a loop
// error it has no name for.
//
// Two is enough to survive a transient bookkeeping mismatch and few enough that
// a genuinely broken machine still ends the run rather than spending its whole
// budget rediscovering that it is broken.
const maximumUnrecognisedLoopErrors = 2

// One unsupported direction request gets a fresh attempt with an explicit
// open-step instruction. A repeated request is allowed to surface: bounded
// persistence must not become an infinite refusal to hear a real blocker.
const maximumUnjustifiedDirectionRetries = 1

// loopRefusalInstruction is what the next attempt is told when the loop refused
// the last one for a reason of its own.
//
// It names the refusal and then says the only thing that reliably helps: do the
// same work in a plainer way. The refusals in this class are about the shape of
// a turn -- two writes to one file, a result whose identity does not match a
// call -- and the model cannot inspect that shape, so telling it the mechanism
// would be telling it something it cannot act on.
func loopRefusalInstruction(refusal error) string {
	return "The last attempt was refused before any of its work was recorded: " +
		refusal.Error() + "\n\nNothing was rolled back; every file the earlier " +
		"attempts wrote is still in the worktree exactly as they left it. " +
		"Continue from there. Make one change at a time, write each file once, " +
		"and run the tests after the write rather than alongside it."
}
