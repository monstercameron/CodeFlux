// Package coordinator: running the retrieval pre-work gate for a run that
// resumed instead of starting.
//
// WHY, measured across eight live rung-144 runs. `RunPreWorkGate` is called
// once, from `TaskPreflightService`, at TASK START. A run that resumes an
// already compiled graph re-enters an existing task and never comes back
// through preflight, so the gate never runs again: `memory_retrieval_queries`
// stayed at 1 across all eight runs -- the single query the original run
// recorded, before any fact existed. Memory could mint validated, discoverable
// facts and no later attempt could ever see them, which is the whole loop cut
// at its last link.
//
// So a run with no durable eligible set runs the gate itself, with the exact
// fingerprint preflight stored (migration 000076) rather than a recomputed
// near-miss: a fingerprint that came out even slightly different would silently
// change what is eligible for a run already in flight.
package coordinator

import (
	"context"
	"encoding/json"
	"strconv"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/retrieval"
)

// ensureEligibleMemoryForResumedRun runs the pre-work gate when this task has
// no eligible set yet.
//
// A NO-OP WHEN THE SET ALREADY EXISTS, which is the ordinary case: a run that
// came through preflight has one, and re-running the gate would both cost a
// second pass and record a second query for the same decision.
//
// Best-effort throughout. Memory must never be the reason a task that would
// otherwise succeed does not, so every failure here leaves the run exactly as
// it was without the gate.
func (execution *AgentExecution) ensureEligibleMemoryForResumedRun(
	ctx context.Context,
	scope agentScope,
	taskID domain.TaskID,
	attempt uint64,
) {
	if execution == nil || execution.repositories == nil || execution.retrieval == nil {
		return
	}
	if taskID.IsZero() || scope.projectID.IsZero() {
		return
	}
	existing, err := execution.repositories.ListEligibleMemoryForTask(ctx, taskID)
	if err != nil || len(existing) > 0 {
		return
	}
	binding, err := execution.repositories.GetTaskExactFingerprintBinding(ctx, taskID)
	if err != nil || binding.FingerprintJSON == "" {
		// No stored fingerprint means this task was recorded before the value
		// was kept. Refused rather than recomputed: an approximate fingerprint
		// would change eligibility for a run already under way, and a run that
		// sees nothing is the behaviour that already existed.
		return
	}
	var exact fingerprint.ExactFingerprint
	if err := json.Unmarshal([]byte(binding.FingerprintJSON), &exact); err != nil {
		return
	}
	if exact.Project != scope.projectID {
		// The stored fingerprint belongs to another project. Nothing sane
		// follows from using it, and the boundary is the one invariant this
		// subsystem never bends.
		return
	}
	// A fresh query id per attempt: RunPreWorkGate refuses a duplicate, and an
	// attempt that retrieved is a different fact from one that did not.
	queryID := "resume-retrieval:" + taskID.String() + ":" + strconv.FormatUint(attempt, 10)
	if _, err := execution.retrieval.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
		QueryID:   queryID,
		ProjectID: scope.projectID,
		TaskID:    taskID,
		Boundary:  domain.MemoryQueryProjectBoundary{Project: scope.projectID},
		Task:      exact,
	}); err != nil {
		return
	}
}

// WithRetrieval attaches the retrieval service a resumed run needs to consult
// memory for itself.
//
// Optional, like every other surface on this type: a coordinator built without
// it runs exactly as it did before, and a resumed run simply sees no memory.
func (execution *AgentExecution) WithRetrieval(service *retrieval.Service) *AgentExecution {
	if execution == nil {
		return execution
	}
	execution.retrieval = service
	return execution
}
