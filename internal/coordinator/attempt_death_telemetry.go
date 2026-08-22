package coordinator

import (
	"context"
	"strings"

	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/storage"
)

// Attempt-death telemetry (PIPE-147i).
//
// Where attempts die was archaeology: twenty-six retained run-report.txt files,
// read by hand, to establish that two of twenty-six runs produced any verified
// candidate. Nothing kept that current, and nothing could answer the follow-up
// question the epoch actually needed -- whether attempts were dying on checks
// that have since been demoted, or on checks that were finding real defects.
//
// So the death is recorded where it happens, with the three dimensions that
// distinguish those cases: the phase that was running, the gate that refused,
// and what the host's policy says about that gate. The event rides the session
// journal, which already orders and retains per-task history.

// recordAttemptDeath publishes one attempt-death event.
//
// It is deliberately best-effort in the same way execution.say is: telemetry
// that can fail a run is worse than telemetry that is occasionally missing, and
// the caller is on a path that is already failing. What it must never do is
// invent a cause -- an unattributable death is recorded with no gate rather
// than with a fabricated one, because a distribution is only worth querying if
// its categories are real.
func (execution *AgentExecution) recordAttemptDeath(
	ctx context.Context,
	scope agentScope,
	attempt uint32,
	phase string,
	cause string,
	terminal bool,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	if attempt == 0 {
		attempt = 1
	}
	phase = strings.TrimSpace(phase)
	if phase == "" {
		phase = "unattributed"
	}
	cause = strings.TrimSpace(cause)
	if cause == "" {
		cause = "no cause recorded"
	}
	gate, correction := attributeAttemptDeathToGate(cause)
	execution.publish(ctx, scope, events.NewSessionEvent{
		Kind:           events.KindAttemptDeath,
		PayloadVersion: 1,
		Payload: storage.AttemptDeathEvent(
			attempt, phase, gate, correction, boundAttemptDeathCause(cause), terminal),
	})
}

// attributeAttemptDeathToGate matches a refusal diagnostic against the recorded
// interface-gate policy, returning the gate's name and class.
//
// This is the join that makes the distribution answer the epoch's question. A
// death matched to a gate classified advisory-annotate is a death on a check
// the host has since stopped enforcing, and counting those separately from
// deaths on semantic blocks is the difference between "planning is expensive"
// and "planning is expensive for a reason we removed".
//
// An unmatched cause returns no gate and the explicit class "none". It does not
// guess: a wrong attribution is worse than an absent one, because it moves a
// death into a bucket whose size is being used to make a decision.
func attributeAttemptDeathToGate(cause string) (string, string) {
	policy, matched := interfaceGateClassFor(cause)
	if !matched {
		return "", "none"
	}
	return policy.Name, string(policy.Class)
}

// boundAttemptDeathCause keeps one cause inside the payload's retained size.
//
// Truncation is marked. A silently shortened diagnostic read later as complete
// is how a reader concludes the wrong thing about why a run stopped.
func boundAttemptDeathCause(cause string) string {
	const bound = 1024
	if len(cause) <= bound {
		return cause
	}
	const marker = "...[truncated]"
	return cause[:bound-len(marker)] + marker
}
