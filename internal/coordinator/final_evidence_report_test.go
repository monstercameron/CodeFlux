package coordinator

import (
	"errors"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

// PIPE-148z. The report writer's own tests. The ticket's warning is the thing
// under test as much as the code is: an assembly that fabricates a field to
// get past Validate() is the defect, so most of what follows asserts a
// REFUSAL and asserts that the refusal names the missing piece.

func mustValidationID(t *testing.T) domain.ValidationID {
	t.Helper()
	id, err := domain.NewValidationID()
	if err != nil {
		t.Fatalf("minting a validation identity: %v", err)
	}
	return id
}

func passedExecution(t *testing.T, commandID string) agentloop.ValidationExecution {
	t.Helper()
	return agentloop.ValidationExecution{
		ValidationID:       mustValidationID(t),
		CommandID:          commandID,
		CommandFingerprint: strings.Repeat("a", 64),
		Required:           true,
		State:              domain.ValidationStatePassed,
	}
}

// TestPIPE148z_AnUnsettledValidationRefusesRatherThanCoercing is the mapping
// gap that would otherwise reach the reviewer as a lie.
//
// domain.ValidationState carries "pending" and "running"; the report's
// vocabulary has no word for either. The repository converts one to the other
// with a direct cast, so an unsettled run would arrive at Validate() as the
// invalid status "running" and fail with a message about the report's shape
// rather than about the run's state. Refusing here names the real condition.
func TestPIPE148z_AnUnsettledValidationRefusesRatherThanCoercing(t *testing.T) {
	for _, state := range []domain.ValidationState{
		domain.ValidationStatePending, domain.ValidationStateRunning,
	} {
		status, err := validationStatusFromState(state)
		if err == nil {
			t.Fatalf("state %q mapped to status %q instead of refusing",
				state, status)
		}
		var missing *missingFinalEvidenceProvenance
		if !errors.As(err, &missing) {
			t.Fatalf("state %q refused with an untyped error: %v", state, err)
		}
		if !strings.Contains(err.Error(), string(state)) {
			t.Errorf("the refusal does not name the unsettled state: %v", err)
		}
	}
}

// TestPIPE148z_EverySettledValidationStateHasAReportWord is the other half:
// the mapping must not refuse an outcome the run legitimately produced, or a
// perfectly good completion would be reported as unassemblable.
func TestPIPE148z_EverySettledValidationStateHasAReportWord(t *testing.T) {
	for _, state := range []domain.ValidationState{
		domain.ValidationStatePassed, domain.ValidationStateFailed,
		domain.ValidationStateWaived, domain.ValidationStateSkipped,
		domain.ValidationStateCancelled, domain.ValidationStateInvalidated,
	} {
		status, err := validationStatusFromState(state)
		if err != nil {
			t.Fatalf("settled state %q was refused: %v", state, err)
		}
		if string(status) != string(state) {
			t.Errorf("state %q mapped to %q; the two vocabularies agree on "+
				"the settled words and this mapping has drifted", state, status)
		}
	}
}

// TestPIPE148z_ValidationChecksCarryTheRunsOwnProvenance pins that the checks
// are transcribed from the run's executions rather than composed.
//
// Each field matters to a different reader: the repository re-verifies
// CheckID, Required and CommandDigest against validation_run_intents before
// the write commits, and Validate() requires DiffIdentity to equal the
// report's own diff. A value invented here does not merely mislead -- it
// fails the write with an opaque constraint error.
func TestPIPE148z_ValidationChecksCarryTheRunsOwnProvenance(t *testing.T) {
	diff := strings.Repeat("d", 64)
	execution := passedExecution(t, "go-test")
	report := agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{execution},
	}

	checks, err := validationChecksFromReport(report, diff,
		map[string]bool{execution.ValidationID.String(): true})
	if err != nil {
		t.Fatalf("assembling checks: %v", err)
	}
	if len(checks) != 1 {
		t.Fatalf("one execution produced %d check(s)", len(checks))
	}
	check := checks[0]
	if check.CheckID != execution.CommandID ||
		check.ValidationRunID != execution.ValidationID.String() ||
		check.Required != execution.Required ||
		check.CommandDigest != execution.CommandFingerprint {
		t.Errorf("the check does not transcribe the execution: %#v", check)
	}
	if check.DiffIdentity != diff {
		t.Errorf("the check is not bound to the report's diff: %q", check.DiffIdentity)
	}
	if check.Status != reportevidence.ValidationPassed {
		t.Errorf("a passed execution produced status %q", check.Status)
	}
	if check.StatusReason != "" {
		t.Errorf("a passed check carries a status reason it does not need: %q",
			check.StatusReason)
	}
}

// TestPIPE148z_ANonPassedCheckAlwaysCarriesAReason follows Validate()'s own
// rule, which exists so a reviewer is never shown a failure with no account
// of it. The reason must come from the execution where one was recorded, and
// must still be true when none was.
func TestPIPE148z_ANonPassedCheckAlwaysCarriesAReason(t *testing.T) {
	diff := strings.Repeat("d", 64)
	recorded := passedExecution(t, "recorded")
	recorded.State = domain.ValidationStateFailed
	recorded.Failure = &agentloop.ValidationFailure{
		SummaryRedacted: "the acceptance example printed nothing",
	}
	silent := passedExecution(t, "silent")
	silent.State = domain.ValidationStateSkipped

	checks, err := validationChecksFromReport(agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{recorded, silent},
	}, diff, nil)
	if err != nil {
		t.Fatalf("assembling checks: %v", err)
	}
	for _, check := range checks {
		if strings.TrimSpace(check.StatusReason) == "" {
			t.Errorf("check %q is %q with no reason; Validate() requires one",
				check.CheckID, check.Status)
		}
	}
	if !strings.Contains(checks[0].StatusReason, "printed nothing") {
		t.Errorf("the recorded failure was not carried through: %q",
			checks[0].StatusReason)
	}
	if !strings.Contains(checks[1].StatusReason, string(domain.ValidationStateSkipped)) {
		t.Errorf("a check with no recorded failure must still say what is "+
			"known, which is its state: %q", checks[1].StatusReason)
	}
}

// TestPIPE148z_AnExecutionWithoutADurableIdentityIsRefused covers the case
// that would otherwise produce a report citing a validation nobody can look
// up -- the exact abuse the ticket names.
func TestPIPE148z_AnExecutionWithoutADurableIdentityIsRefused(t *testing.T) {
	anonymous := agentloop.ValidationExecution{
		CommandID: "go-test", State: domain.ValidationStatePassed,
		CommandFingerprint: strings.Repeat("a", 64),
	}
	_, err := validationChecksFromReport(agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{anonymous},
	}, strings.Repeat("d", 64), nil)
	if err == nil {
		t.Fatal("an execution with no validation identity was accepted")
	}
	var missing *missingFinalEvidenceProvenance
	if !errors.As(err, &missing) || missing.Field != "validations.run_id" {
		t.Fatalf("refusal does not name the missing identity: %v", err)
	}
}

// TestPIPE148z_AnEmptyValidationReportIsRefused is the boundary Validate()
// also enforces, caught earlier so the message names the run rather than the
// report shape.
func TestPIPE148z_AnEmptyValidationReportIsRefused(t *testing.T) {
	_, err := validationChecksFromReport(
		agentloop.ValidationReport{}, strings.Repeat("d", 64), nil)
	var missing *missingFinalEvidenceProvenance
	if !errors.As(err, &missing) || missing.Field != "validations" {
		t.Fatalf("an empty validation report was not refused by name: %v", err)
	}
}

// TestPIPE148z_TheReportIdentityIsDerivedFromWhatItSeals is what makes a
// re-transition replay instead of conflict.
//
// The repository refuses an idempotency key that belongs to a different
// report ID. A random identity would therefore turn a harmless second
// transition over the same tree into a hard conflict -- so the identity is a
// digest of the facts, and re-assembling the same completion must reproduce
// it exactly.
func TestPIPE148z_TheReportIdentityIsDerivedFromWhatItSeals(t *testing.T) {
	task, err := domain.NewTaskID()
	if err != nil {
		t.Fatalf("minting a task identity: %v", err)
	}
	diff := strings.Repeat("d", 64)
	runs := []string{"validation-b", "validation-a"}

	first := finalEvidenceReportID(task, diff, 3, runs)
	// Same facts, different order: the identity must not depend on the order
	// the executions happened to be reported in.
	second := finalEvidenceReportID(task, diff, 3,
		[]string{"validation-a", "validation-b"})
	if first != second {
		t.Fatalf("the identity depends on validation ordering: %s vs %s",
			first, second)
	}
	if len(first) != 64 {
		t.Fatalf("the identity is not a SHA-256 hex digest: %q", first)
	}

	// A different diff is a different report, or a reviewer reading the
	// sealed report would be reading it against the wrong tree.
	if other := finalEvidenceReportID(task, strings.Repeat("e", 64), 3, runs); other == first {
		t.Error("two different diffs produced one report identity")
	}
	if other := finalEvidenceReportID(task, diff, 4, runs); other == first {
		t.Error("two different plan revisions produced one report identity")
	}
}

// TestPIPE148z_TheIdempotencyKeyIsStablePerDiffAndPlan pairs with the identity
// above: both must be stable together, since the repository checks them as a
// pair.
func TestPIPE148z_TheIdempotencyKeyIsStablePerDiffAndPlan(t *testing.T) {
	diff := strings.Repeat("d", 64)
	first := finalEvidenceIdempotencyKey(diff, 2)
	second := finalEvidenceIdempotencyKey(diff, 2)
	if first != second {
		t.Fatal("the idempotency key is not stable for one diff and plan")
	}
	if finalEvidenceIdempotencyKey(diff, 2) == finalEvidenceIdempotencyKey(diff, 3) {
		t.Error("two plan revisions share one idempotency key")
	}
	if len(finalEvidenceIdempotencyKey(diff, 2)) > 255 {
		t.Error("the idempotency key exceeds the durable 255-byte bound")
	}
}

// TestPIPE148z_BoundedTextNeverCutsARuneInHalf guards the one place this file
// truncates. A summary carrying a multi-byte rune at the boundary would
// otherwise reach SQLite as invalid UTF-8.
func TestPIPE148z_BoundedTextNeverCutsARuneInHalf(t *testing.T) {
	long := strings.Repeat("é", 800) // 1600 bytes, boundary lands mid-rune
	bounded := boundedReportText(long)
	if len(bounded) > 1000 {
		t.Fatalf("bounded text is %d bytes, over the limit", len(bounded))
	}
	if !utf8ValidString(bounded) {
		t.Fatal("bounded text is not valid UTF-8")
	}
	if short := boundedReportText("  fine  "); short != "fine" {
		t.Errorf("short text was altered beyond trimming: %q", short)
	}
}

func utf8ValidString(value string) bool {
	for _, r := range value {
		if r == '�' {
			return false
		}
	}
	return true
}
