package failurerationale

// INSTRUMENTATION GAPS: the refusal reasons that reach no durable row.
//
// PIPE-170a is derivation-first, so the honest question is not "where could we
// instrument" but "what genuinely cannot be derived". This is the answer,
// recorded rather than acted on, because two of the three gaps sit in files
// another lane owns this session and the third is a schema change.
//
// The inventory that produced it checked the repair tables first, as the
// ticket required. Most judgment sites turned out to be covered already:
// planning decode and semantic refusals write the real error text to
// planning_phase_turns.rejection_redacted; adversarial findings including
// mutation survivors carry what_redacted and fix_redacted; stage verdicts
// carry detail_redacted and decision_rationale_redacted; obligations carry
// cause and detail_redacted; and a finding's origin prose is durable in
// repair_batch_finding_contexts. Those are derived, not instrumented.

// InstrumentationGap is one judgment whose reasoning is discarded.
type InstrumentationGap struct {
	// Site is where the refusal is decided.
	Site string
	// Lost states what is thrown away.
	Lost string
	// Evidence is how the gap was established.
	Evidence string
	// SmallestFix is the narrowest change that would close it.
	SmallestFix string
	// Owner records why this ticket did not close it.
	Owner string
}

// InstrumentationGaps is the reported-only inventory.
var InstrumentationGaps = []InstrumentationGap{
	{
		Site: "internal/coordinator/transactional_repair_staging.go:stageRepairPatch",
		Lost: "the entire internal/repair refusal vocabulary: ScopeRefusal " +
			"(UNDECLARED_WRITE, FORBIDDEN_WRITE, STALE_BASE, " +
			"TOPOLOGY_MISPREDICTION), ScopeInsufficient (file, package, " +
			"symbol, changed-line, public-API, schema, dependency, " +
			"authoritative-oracle), and every PatchProposal.Validate and " +
			"DecodePatchProposal message",
		Evidence: "stageRepairPatch returns the error to its caller and performs " +
			"ZERO database writes on every refusal branch; it reaches " +
			"RecordPatchProposal only after all checks pass, hardcoded to " +
			"PatchOutcomeApplied. Nothing downstream converts one of these " +
			"errors into a FailRepairGroupAttempt call",
		SmallestFix: "record the refusal before returning: one " +
			"FailRepairGroupAttempt call carrying the refusal's own class and " +
			"its message, redacted at redact.BoundaryLogPersistence -- the " +
			"boundary stage details already cross -- rather than the synthetic " +
			"ID hash the existing call sites pass as evidence",
		Owner: "REPORTED ONLY: internal/coordinator is another lane's this " +
			"session, and this is a behaviour change on the repair path rather " +
			"than an observability addition",
	},
	{
		Site: "internal/storage/repair_epoch_durable_repository.go:FailRepairGroupAttempt",
		Lost: "the prose behind a classified repair-attempt failure. The " +
			"category is durable in repair_group_attempts.failure_classification; " +
			"the reason is not, because the evidence column takes a hash of a " +
			"synthetic ID string, not a hash of any text, and no sibling prose " +
			"column exists on the table",
		Evidence: "the call sites pass planningHash of an assembled id, e.g. " +
			"planningHash(\"planning-successor-stale-base\\x00\"+groupID+...)",
		SmallestFix: "add a bounded failure_reason_redacted column beside " +
			"failure_classification, written from the same string the caller " +
			"already has",
		Owner: "REPORTED ONLY: requires a forward migration, which is its own " +
			"reviewable change",
	},
	{
		Site: "internal/storage/repair_epoch_durable_repository.go:StageCloseCanonicalFindings",
		Lost: "why a finding changed disposition. The transition is durable in " +
			"repair_finding_dispositions; the reason for it is not, only " +
			"patch_proposal_id, gate_result_id and evidence_sha256",
		Evidence: "reading the function: no reason string is accepted or stored " +
			"on the transition",
		SmallestFix: "carry the deciding gate's own detail into the transition " +
			"row, which is already redacted where it comes from",
		Owner: "REPORTED ONLY: same file and migration constraint as above",
	},
}

// ReportedOnlyFinding is a defect this ticket observed and did not fix.
type ReportedOnlyFinding struct {
	Subject  string
	Finding  string
	Evidence string
	Impact   string
}

// ReportedOnly are defects found while building this package, recorded here
// because reporting a defect and silently working around it are different
// acts, and only one of them is honest.
var ReportedOnly = []ReportedOnlyFinding{
	{
		Subject: "internal/coordinator/agent_gate_failure_bookkeeping.go:brokeWithCause",
		Finding: "gate-failure obligations are raised with a coarse per-stage " +
			"cause in practice, because brokeWithCause -- the only way a stage " +
			"supplies a specific one -- has no production caller",
		Evidence: "grep finds brokeWithCause called only from " +
			"pipe143_pipe144_ledger_wiring_test.go. Confirmed in the data: " +
			"every cause in rung 6's 48 obligations is the generated " +
			"stage-N-gate form, so all failures of one stage share one identity",
		Impact: "obligation identity cannot distinguish two different failures " +
			"of the same stage, which is exactly the discrimination the " +
			"identity column was added to provide",
	},
	{
		Subject: "internal/coordinator/agent_execution.go:579 and :617",
		Finding: "the identical-rejection breaker's threshold of 3 is a bare " +
			"literal, written twice, with no named constant and no entry in " +
			"the PIPE-167a registry",
		Evidence: "both branches of the cascade loop compare identicalRetries " +
			">= 3 independently; RetryBoundNamed finds no registration",
		Impact: "a bound that participates in gate behaviour can be changed in " +
			"one branch and not the other, and the registry that exists to make " +
			"every such bound reviewable does not know about it",
	},
	{
		Subject: "internal/repair/failure.go:ClassifyFailure and PolicyFor",
		Finding: "a complete, typed repair-failure taxonomy with retry policy " +
			"has no production caller at all",
		Evidence: "no call sites under internal/coordinator; exercised only by " +
			"internal/repair's own unit tests",
		Impact: "the live repair path classifies failures through separate, " +
			"coarser, hand-picked logic that never consults it, so the two " +
			"vocabularies can drift without any test noticing",
	},
}

// VirtualOutputIntegration records where pattern findings should be persisted
// once PIPE-169a is settled, and why this ticket did not wire it.
//
// The API exists in the working tree -- storage.PutVirtualOutput, with
// storage.PutVirtualOutput's input struct, the virtual_outputs side table on
// migration 000105, and a bounded queued writer behind it -- and it builds.
// It is also UNCOMMITTED: virtual_output.go, queued_writer.go and the
// migration are all untracked. Binding this package to an untracked API means
// this package stops compiling if that lane reshapes or reverts it, and a
// diagnostic tool that cannot build is worse than one that writes somewhere
// duller.
//
// So findings go to the slog stream today, through this package's own Emitter,
// which is the fallback the ticket named and which needs nothing from another
// lane. The integration is one function: for each Finding, one PutVirtualOutput
// with Kind "rationale-pattern", Name the run identity, and the JSON payload
// codeflux-dev patterns --json already produces. Doing it after 169a commits
// costs less than doing it now and unpicking it if the API moves.
const VirtualOutputIntegration = "pattern findings are emitted to the stage-log " +
	"slog stream; persisting them as virtual outputs is one PutVirtualOutput " +
	"call per finding, deferred until PIPE-169a's API is committed rather than " +
	"untracked"
