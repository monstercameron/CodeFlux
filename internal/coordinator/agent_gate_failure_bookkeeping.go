package coordinator

import (
	"context"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// heldAt builds a satisfied outcome carrying an explicit §10 evidence level
// (PIPE-144), for a check that can say how it established what it found. A
// check that has not adopted this yet keeps calling held, which leaves
// EvidenceLevel at domain.EvidenceLevelUnknown rather than any positive
// claim -- exactly the reading a legacy stage record gets back too.
func heldAt(level domain.EvidenceLevel, detail string, evidence map[string]any) stageOutcome {
	outcome := held(detail, evidence)
	outcome.EvidenceLevel = level
	return outcome
}

// brokeWithCause builds a failed outcome carrying a stable cause code
// (PIPE-143), distinct from detail's free-text prose, so the failure can be
// raised as a proof obligation with an identity that survives the prose
// changing between attempts and that differs from a same-stage failure with
// a different cause even when their detail strings happen to match.
func brokeWithCause(cause, detail string, evidence map[string]any) stageOutcome {
	outcome := broke(detail, evidence)
	outcome.Cause = cause
	return outcome
}

// evidenceLevelBookkeepingKey and gateFailureCauseBookkeepingKey are
// reserved Evidence map keys a stageOutcome's EvidenceLevel and Cause travel
// under from decide/satisfied/require down to recordMeasured, without
// widening the signature of every ledger method between them -- most of
// which are also called directly by callers this ticket's siblings own and
// must not have to change. recordMeasured strips both keys before the
// evidence map reaches storage, so neither leaks into the persisted
// evidence_json blob a reader would otherwise have to know to ignore.
const (
	evidenceLevelBookkeepingKey    = "pipe144_evidence_level"
	gateFailureCauseBookkeepingKey = "pipe143_gate_failure_cause"
)

// withEvidenceLevelBookkeeping returns a copy of evidence carrying level's
// rendering under the reserved key, or evidence unchanged when level is
// unknown -- an unknown level needs no bookkeeping, since that is what
// recordMeasured already defaults to when the key is absent.
func withEvidenceLevelBookkeeping(evidence map[string]any, level domain.EvidenceLevel) map[string]any {
	if !level.IsKnown() {
		return evidence
	}
	return withBookkeepingKey(evidence, evidenceLevelBookkeepingKey, level.String())
}

// withGateFailureCauseBookkeeping is withEvidenceLevelBookkeeping's
// counterpart for a stageOutcome's Cause.
func withGateFailureCauseBookkeeping(evidence map[string]any, cause string) map[string]any {
	if cause == "" {
		return evidence
	}
	return withBookkeepingKey(evidence, gateFailureCauseBookkeepingKey, cause)
}

// withBookkeepingKey copies evidence (never mutating the caller's map, which
// may be held elsewhere) and sets one reserved key on the copy.
func withBookkeepingKey(evidence map[string]any, key string, value string) map[string]any {
	copied := make(map[string]any, len(evidence)+1)
	for existingKey, existingValue := range evidence {
		copied[existingKey] = existingValue
	}
	copied[key] = value
	return copied
}

// extractGateFailureBookkeeping reads and strips both reserved keys from
// evidence, returning the evidence level, the cause, and a clean copy of
// evidence with neither key present. It never mutates its argument.
func extractGateFailureBookkeeping(
	evidence map[string]any,
) (level domain.EvidenceLevel, cause string, cleaned map[string]any) {
	level = domain.EvidenceLevelUnknown
	if evidence == nil {
		return level, "", nil
	}
	cleaned = make(map[string]any, len(evidence))
	for key, value := range evidence {
		switch key {
		case evidenceLevelBookkeepingKey:
			if raw, ok := value.(string); ok {
				level = domain.ParseEvidenceLevel(raw)
			}
		case gateFailureCauseBookkeepingKey:
			if raw, ok := value.(string); ok {
				cause = raw
			}
		default:
			cleaned[key] = value
		}
	}
	return level, cause, cleaned
}

// recordGateFailureObligation raises PIPE-143's durable obligation for one
// gate failure using this ledger's own task and attempt, and reports whether
// it was raised for a test to assert on.
//
// It never affects whether the stage itself recorded failed: an obligation
// that could not be made durable is a gap in the durable record, not a
// reason to hide or alter the failure that produced it. That mirrors the
// existing obligationStore discipline in agent_proof_obligations.go, whose
// doc comment states the same stance for composition and control-path
// obligations.
func (ledger *pipelineLedger) recordGateFailureObligation(
	ctx context.Context,
	stage pipeline.Number,
	cause, detail string,
) (storage.GateFailureObligation, bool) {
	if ledger == nil || ledger.repositories == nil ||
		ledger.taskID.IsZero() || ledger.attempt == 0 {
		return storage.GateFailureObligation{}, false
	}
	obligation, err := ledger.repositories.RaiseGateFailureObligation(ctx,
		storage.RaiseGateFailureObligation{
			TaskID: ledger.taskID, Attempt: ledger.attempt, Stage: stage,
			Cause: cause, DetailRedacted: detail,
		})
	if err != nil {
		return storage.GateFailureObligation{}, false
	}
	return obligation, true
}

// dischargeGateFailureObligations resolves every earlier attempt's still-open
// gate failure for this ledger's task and stage, now that this attempt's
// stage held. See storage.DischargeGateFailureObligationsForStage: this is
// what keeps a genuinely fixed failure from merely disappearing between
// attempts -- the case docs/plan.md §22 requires CI to detect -- by giving
// it an explicit, positive resolution instead of silence.
func (ledger *pipelineLedger) dischargeGateFailureObligations(
	ctx context.Context,
	stage pipeline.Number,
	detail string,
) {
	if ledger == nil || ledger.repositories == nil ||
		ledger.taskID.IsZero() || ledger.attempt == 0 {
		return
	}
	_, _ = ledger.repositories.DischargeGateFailureObligationsForStage(
		ctx, ledger.taskID, ledger.attempt, stage, detail)
}
