package pipeline

// RetryBounds is the registry: every retry-shaped bound in the harness, with
// the reason for its number or an explicit record that nobody has one.
//
// HOW TO READ A RATIONALE. An entry whose rationale begins with ARBITRARY is
// not a defect and not a bug report -- it is a bound that works, that nothing
// has argued for, and that no one should quietly re-derive from the fact that
// it has been there a while. PIPE-167a's audit deliberately does not change
// any value: what number a gate-adjacent bound should be is an operator
// decision, and the audit's job is to hand over a decision sheet rather than
// to pick for them. The distinction the table makes is between "8 because the
// rung-floor formula needs eight" and "8 because 8 was typed", and those two
// eights should never again look alike to a reader.
//
// A MECHANISM CAN BE JUSTIFIED WHILE ITS NUMBER IS NOT, and several here are.
// caseRoundBackstop has a real story for why a cap must exist and why it must
// be a teaching-cap; it has no story at all for eight. Those entries say
// ARBITRARY VALUE and then give the mechanism, because reading only the story
// would leave a reader believing the number was measured.
var RetryBounds = []RetryBound{
	// ---------------------------------------------------------------
	// model-turn-repair: bounds on repairing ONE model turn.
	// ---------------------------------------------------------------
	{
		Name: "maximumUnverifiedCompletionRefusals", Value: 3,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "One was tried first and left a hole: a run claimed " +
			"completion, was refused, fixed the cause, and reclaimed with its " +
			"only refusal already spent. Three covers test-fix-test and stays " +
			"far short of the 16-round budget (ae366b1).",
		Source: "internal/agent/loop_types.go:maximumUnverifiedCompletionRefusals",
	},
	{
		Name: "maximumEmptyTurnRetries", Value: 4,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "Rung 4 on 2026-08-03 produced three empty turns in a row " +
			"twice; a bound of two would have lost the attempt on the third. " +
			"Four is affordable because a round costs about four seconds " +
			"against an attempt's thirty to eighty (ae366b1).",
		Source: "internal/agent/loop_types.go:maximumEmptyTurnRetries",
	},
	{
		Name: "maximumOutOfScopeRetries", Value: 2,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "Reasoned rather than measured: a run that has not taken " +
			"the scope correction twice will not take it a fourth time " +
			"(ae366b1).",
		Source: "internal/agent/loop_types.go:maximumOutOfScopeRetries",
	},
	{
		Name: "maximumBatchingRetries", Value: 3,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "Reasoned rather than measured: three tellings with the " +
			"exact numbers shown distinguishes a model that is disagreeing " +
			"from one that is slipping (ae366b1).",
		Source: "internal/agent/loop_types.go:maximumBatchingRetries",
	},

	{
		Name: "DefaultNoValidMutationRetryCeiling", Value: 3,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "Three, matching the other attempt-costing retries in the " +
			"same file: a rejection whose exact syntax problem was described " +
			"in the tool result and not corrected after three attempts is not " +
			"a run about to correct it on the fourth. Its own comment names " +
			"AGENTS.md's no-unbounded-retry rule as the reason it exists.",
		Source: "internal/agent/loop_types.go:DefaultNoValidMutationRetryCeiling",
	},
	{
		Name: "maximumConsecutivePatchRepairFailures", Value: 3,
		Kind: RetryBoundModelTurnRepair, Unit: RetryUnitRounds,
		Rationale: "ARBITRARY: declared bare with no comment. It sits beside " +
			"three other model-turn repair ceilings that are also three, so " +
			"it is at least consistent with its neighbours -- but consistency " +
			"with an unjustified number is not a justification.",
		Source: "internal/agent/loop.go:maximumConsecutivePatchRepairFailures",
	},

	// ---------------------------------------------------------------
	// ask-teaching-cap: the K7 family. Pattern is the load-bearing field.
	// ---------------------------------------------------------------
	{
		Name: "propertyRoundBackstop", Value: 3,
		Kind: RetryBoundAskTeachingCap, Unit: RetryUnitRounds,
		Pattern: AskCapDebt,
		Rationale: "Rung 18 on 2026-08-04 was asked at attempt four, spent " +
			"five more attempts on other gates, was never reminded, and " +
			"failed the run on this -- so more than once; and not " +
			"unboundedly, because a run told three times what a property " +
			"test is will not write one on the fourth telling (4c2a1bd).",
		Source: "internal/coordinator/agent_outstanding.go:propertyRoundBackstop",
	},
	{
		Name: "caseRoundBackstop", Value: 8,
		Kind: RetryBoundAskTeachingCap, Unit: RetryUnitRounds,
		Pattern: AskCapTeaching,
		Rationale: "ARBITRARY VALUE (mechanism justified): a cap must exist " +
			"because a run that oscillates must not spend its whole ceiling " +
			"on one category, and it must be a teaching-cap because removing " +
			"the ask entirely reproduced the rung-2 false-complete it was " +
			"added to prevent (aa8a0ae). Nothing anywhere derives eight.",
		Source: "internal/coordinator/agent_outstanding.go:caseRoundBackstop",
	},
	{
		Name: "coverageRoundBackstop", Value: 3,
		Kind: RetryBoundAskTeachingCap, Unit: RetryUnitRounds,
		Pattern: AskCapTeaching,
		Rationale: "ARBITRARY: declared with no comment of its own and never " +
			"revisited. Its teaching-cap behaviour is justified -- an " +
			"identical uncovered set three rounds running reaches the cap and " +
			"the gate is still named past it -- but three is undocumented.",
		Source: "internal/coordinator/agent_outstanding.go:coverageRoundBackstop",
	},
	{
		Name: "fuzzRoundBackstop", Value: 2,
		Kind: RetryBoundAskTeachingCap, Unit: RetryUnitRounds,
		Pattern: AskCapDebt,
		Rationale: "ARBITRARY: rung 6 on 2026-08-03 ended on a fuzz target " +
			"nobody had asked for, which justifies having a bound (a965e8b); " +
			"no text anywhere contrasts two with propertyRoundBackstop's " +
			"three, and the value has never been revisited.",
		Source: "internal/coordinator/agent_outstanding.go:fuzzRoundBackstop",
	},
	{
		Name: "mutationRoundBackstop", Value: 3,
		Kind: RetryBoundAskTeachingCap, Unit: RetryUnitRounds,
		Pattern: AskCapDebt,
		Rationale: "Three, not two (2026-08-24): the two-round bound assumed " +
			"every round is a telling, and under codex weather a presented " +
			"round whose attempt dies on transport is not one -- rung 2's " +
			"resume spent its whole mutation budget on rounds the model never " +
			"completed and then failed on survivors it could have killed " +
			"(53c6c99).",
		Source: "internal/coordinator/agent_outstanding.go:mutationRoundBackstop",
	},

	// ---------------------------------------------------------------
	// harness-restart-bound: the harness retrying its own action.
	// ---------------------------------------------------------------
	{
		Name: "crashRecoveryMaxRestarts", Value: 5,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRestarts,
		Rationale: "ARBITRARY: introduced whole-cloth (dcbb425) with a " +
			"comment saying only that it is generous headroom against a slow " +
			"host and not licence for an unbounded loop. A single sampled " +
			"kill should need exactly one restart, so five is headroom of an " +
			"unstated size.",
		Source: "internal/coordinator/agent_stage_crash_recovery.go:crashRecoveryMaxRestarts",
	},
	{
		Name: "maximumUnjustifiedDirectionRetries", Value: 1,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRounds,
		Rationale: "Reasoned by design rather than measured: one unsupported " +
			"direction earns a fresh attempt, and a second must surface to a " +
			"human rather than loop (112dc01).",
		Source: "internal/coordinator/agent_execution.go:maximumUnjustifiedDirectionRetries",
	},
	{
		Name: "maximumBudgetReleaseRevisionRetries", Value: 8,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRevisions,
		Rationale: "ARBITRARY: dropped in bare with no comment as part of a " +
			"larger routing and budget change (494f366) and never touched " +
			"since. No CHANGELOG or DEVLOG entry mentions the number.",
		Source: "internal/coordinator/provider_budget_execution.go:maximumBudgetReleaseRevisionRetries",
	},

	{
		Name: "maximumUnrecognisedLoopErrors", Value: 2,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRounds,
		Rationale: "Two is enough to survive a transient bookkeeping mismatch " +
			"and few enough that a genuinely broken machine ends the run " +
			"rather than spending its whole budget rediscovering that it is " +
			"broken.",
		Source: "internal/coordinator/agent_execution.go:maximumUnrecognisedLoopErrors",
	},
	{
		Name: "maximumUnchangedSuiteAnswers", Value: 2,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRounds,
		Rationale: "Two: the first is the run checking, which is reasonable " +
			"because it may not have known; the second is the note being read " +
			"and acted on anyway, which happens; the third is a loop, and a " +
			"loop here costs a model turn per round and buys nothing because " +
			"the answer is a copy of one the run already has.",
		Source: "internal/coordinator/agent_narration.go:maximumUnchangedSuiteAnswers",
	},
	{
		Name: "maximumValidationDiffRerunRounds", Value: 4,
		Kind: RetryBoundHarnessRestart, Unit: RetryUnitRounds,
		Rationale: "ARBITRARY: declared bare with no comment and no commit " +
			"message naming the number.",
		Source: "internal/coordinator/validation_review_workflow.go:maximumValidationDiffRerunRounds",
	},

	// ---------------------------------------------------------------
	// planning-retry.
	// ---------------------------------------------------------------
	{
		Name: "planningRejectedRetryBudget", Value: 8,
		Kind: RetryBoundPlanningRetry, Unit: RetryUnitAttempts,
		Rationale: "Eight, not five: planningRungFloorForAttempt raises the " +
			"routing floor one rung per pair of rejections from the third " +
			"attempt on, so the budget has to leave room to actually reach " +
			"the configured ceiling (a9037bd, 2026-08-19). The only bound " +
			"here whose number is tied to a formula rather than to judgement.",
		Source: "internal/storage/planning_graph_repository.go:planningRejectedRetryBudget",
	},

	// ---------------------------------------------------------------
	// storage-guard: bounded work inside a repository call.
	// ---------------------------------------------------------------
	{
		Name: "MaximumMemoryRetryAttempts", Value: 3,
		Kind: RetryBoundStorageGuard, Unit: RetryUnitAttempts,
		Rationale: "Three, then record and continue. The bound exists because " +
			"a memory operation must never be the reason a run does not " +
			"finish: memory is what makes the NEXT run cheaper, and spending " +
			"this one on it inverts the trade.",
		Source: "internal/storage/memory_operational_guards.go:MaximumMemoryRetryAttempts",
	},
	{
		Name: "MaximumDescentsPerAttempt", Value: 4,
		Kind: RetryBoundStorageGuard, Unit: RetryUnitRounds,
		Rationale: "Four. Each descent replaces a compressed artifact with an " +
			"explicit one, so its cost is bounded by what it displaces rather " +
			"than added on top -- but an unbounded count would let one " +
			"attempt spend its whole window re-reading memory instead of " +
			"doing the work.",
		Source: "internal/storage/memory_descent.go:MaximumDescentsPerAttempt",
	},
	{
		Name: "DefaultNegativeDeadlockThreshold", Value: 3,
		Kind: RetryBoundStorageGuard, Unit: RetryUnitAttempts,
		Rationale: "Three. Two is a coincidence -- a run can hit two " +
			"prohibitions in a row and still have options -- while three " +
			"consecutive attempts each blocked by a DIFFERENT prohibition on " +
			"one subject is the shape of a set with no legal answer, and " +
			"waiting for four spends another whole attempt to learn nothing.",
		Source: "internal/storage/memory_negative_deadlock.go:DefaultNegativeDeadlockThreshold",
	},
	{
		Name: "maximumProviderRequestAttempts", Value: 32,
		Kind: RetryBoundStorageGuard, Unit: RetryUnitAttempts,
		Rationale: "ARBITRARY: declared in a bare block of query caps with no " +
			"comment. It bounds how many physical attempt rows one logical " +
			"request may accumulate, which makes it the durable backstop " +
			"behind defaultMaximumProviderAttempts -- a relationship no text " +
			"anywhere states, and 32 is ten times that default for no " +
			"recorded reason.",
		Source: "internal/storage/provider_accounting_repository.go:maximumProviderRequestAttempts",
	},

	// ---------------------------------------------------------------
	// provider-attempt: the transport layer.
	// ---------------------------------------------------------------
	{
		Name: "defaultMaximumProviderAttempts", Value: 3,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitAttempts,
		Rationale: "ARBITRARY: introduced with the normalized provider " +
			"abstraction (cd6d91e, 2026-07-30). Its CHANGELOG and DEVLOG " +
			"entries are extensive on architecture and silent on why three; " +
			"a separate runtime bound admits one to ten attempts, which " +
			"brackets the value without anchoring it.",
		Source: "internal/providers/retry.go:defaultMaximumProviderAttempts",
	},
	{
		Name: "defaultProviderRetryDelay", Value: 250,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitMilliseconds,
		Rationale: "ARBITRARY: the first backoff step, introduced alongside " +
			"the attempt ceiling (cd6d91e) with no recorded derivation.",
		Source: "internal/providers/retry.go:defaultProviderRetryDelay",
	},
	{
		Name: "defaultMaximumProviderBackoff", Value: 5000,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitMilliseconds,
		RuntimeTunable: true,
		Rationale: "ARBITRARY: introduced with the provider abstraction " +
			"(cd6d91e) with no recorded derivation. This is the ONE bound the " +
			"ticket marks operational rather than semantic -- a backoff " +
			"ceiling changes latency and cost, not which gates pass -- so it " +
			"is the only member an operator may tune at run time.",
		Source: "internal/providers/retry.go:defaultMaximumProviderBackoff",
	},
	{
		Name: "defaultMaximumProviderRetryWait", Value: 15000,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitMilliseconds,
		Rationale: "ARBITRARY: the cumulative wait ceiling across a logical " +
			"request's attempts, introduced with the provider abstraction " +
			"(cd6d91e) with no recorded derivation. It is three times the " +
			"per-step backoff ceiling, which is consistent with a three-" +
			"attempt default but is not stated as the reason anywhere.",
		Source: "internal/providers/retry.go:defaultMaximumProviderRetryWait",
	},
	{
		Name: "maximumProviderRetryAfter", Value: 86400000,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitMilliseconds,
		Rationale: "The ceiling on a provider-supplied Retry-After, so a " +
			"hostile or broken header cannot park an attempt indefinitely. " +
			"Twenty-four hours is a sanity clamp on someone else's number " +
			"rather than a tuned bound; it exists to be finite.",
		Source: "internal/providers/transport.go:maximumProviderRetryAfter",
	},
	{
		Name: "RetryPolicy", Value: 0,
		Kind: RetryBoundProviderAttempt, Unit: RetryUnitAttempts,
		ZeroByDesign: true,
		Rationale: "Zero BY DESIGN, which is not zero meaning unbounded. The " +
			"codex adapter declines retry authority entirely because " +
			"CodeFlux's own RetryExecutor is the one accountant for provider " +
			"attempts: a second retrier underneath it would spend budget " +
			"nothing recorded and produce attempts no ledger row describes. " +
			"Pinned independently by PIPE-165b.",
		Source: "internal/codexmodel/schemaflux_provider.go:RetryPolicy",
	},
}
