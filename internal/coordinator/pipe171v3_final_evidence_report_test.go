package coordinator

import (
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

// PIPE-171v3. An adversarial pass over PIPE-148z's final evidence report by a
// lane that did not author it.

// TestPIPE171v3_AFailedRequiredValidationCannotBeReportedAsContractChecked is
// the report's own headline refusal, applied to the field a machine reads.
//
// completionClaim decides the claim's Guarantee from the citable set alone: it
// collects every check that passed and carries a durable validation-run
// identity, and if that set is non-empty it stamps the completion claim
// contract-checked. Nothing in that decision consults whether a REQUIRED check
// failed. The required/passed counters exist a dozen lines below but feed only
// the prose Statement.
//
// So a run with one required check failed and one required check passed and
// citable produces a claim whose Statement honestly reads "1 of 2 required
// validation command(s) ... completed as passed" while its Guarantee -- the
// typed enum, the field a gate is written against -- says contract-checked,
// with the reason "every cited validation run is recorded as passed". Each
// sentence is true in isolation and the composite claim is false: the
// completion is not contract-checked, because a required gate did not pass.
//
// The honest level is the one the file already reaches for when it cannot
// support the stronger claim: runtime-only. The commands ran and their
// outcomes are recorded; that is what a reviewer may rely on.
func TestPIPE171v3_AFailedRequiredValidationCannotBeReportedAsContractChecked(
	t *testing.T,
) {
	provenance := completeProvenance(t)

	failed := passedExecution(t, "go-build")
	failed.State = domain.ValidationStateFailed
	citable := passedExecution(t, "go-test")

	provenance.Validation = agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{failed, citable},
	}
	// Only the passing run is citable, which is exactly the state that makes
	// the citable set non-empty while a required gate is still red.
	provenance.CitableValidationRuns = map[string]bool{
		citable.ValidationID.String(): true,
	}

	report, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("assembling a report with one failed required check: %v", err)
	}
	if len(report.Claims) != 1 {
		t.Fatalf("the report carries %d claims, want the single completion claim",
			len(report.Claims))
	}
	claim := report.Claims[0]
	if claim.Guarantee == domain.AssuranceLevelContractChecked {
		t.Fatalf("a run whose required check %q failed was reported as "+
			"contract-checked (%q); a gate reading Guarantee would accept a "+
			"completion the run did not earn. Statement was: %s",
			failed.CommandID, claim.GuaranteeReason, claim.Statement)
	}
	if claim.Guarantee != domain.AssuranceLevelRuntimeOnly {
		t.Fatalf("assurance level is %v, want runtime-only", claim.Guarantee)
	}
	// The downgrade must say why, so a reviewer is not left to infer it from
	// the absence of the stronger word.
	if claim.GuaranteeReason == "" {
		t.Error("the downgraded guarantee carries no reason")
	}
}

// TestPIPE171v3_EveryRequiredValidationPassingStillEarnsContractChecked is the
// other side of the same boundary, so the fix above is a correction rather
// than a blanket downgrade.
//
// When every required check passed and at least one is citable, the stronger
// level is exactly what the evidence supports and must still be reported.
func TestPIPE171v3_EveryRequiredValidationPassingStillEarnsContractChecked(
	t *testing.T,
) {
	provenance := completeProvenance(t)
	first := passedExecution(t, "go-build")
	second := passedExecution(t, "go-test")
	provenance.Validation = agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{first, second},
	}
	provenance.CitableValidationRuns = map[string]bool{
		first.ValidationID.String():  true,
		second.ValidationID.String(): true,
	}

	report, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("assembling a fully passing report: %v", err)
	}
	claim := report.Claims[0]
	if claim.Guarantee != domain.AssuranceLevelContractChecked {
		t.Fatalf("every required check passed and was citable, but the claim "+
			"was downgraded to %v (%s)", claim.Guarantee, claim.GuaranteeReason)
	}
	if len(claim.ValidationRunIDs) != 2 {
		t.Errorf("the claim cites %d validation runs, want both",
			len(claim.ValidationRunIDs))
	}
}

// TestPIPE171v3_AnOptionalFailureDoesNotDowngradeTheClaim keeps the correction
// scoped to what the claim actually asserts.
//
// The claim's Statement is about REQUIRED validation commands. An optional
// check that failed is not a required gate, so it must not pull the guarantee
// down; it is disclosed through Limitations, which is what Limitations is for.
func TestPIPE171v3_AnOptionalFailureDoesNotDowngradeTheClaim(t *testing.T) {
	provenance := completeProvenance(t)
	required := passedExecution(t, "go-test")
	optional := passedExecution(t, "go-vet")
	optional.Required = false
	optional.State = domain.ValidationStateFailed

	provenance.Validation = agentloop.ValidationReport{
		Executions: []agentloop.ValidationExecution{required, optional},
	}
	provenance.CitableValidationRuns = map[string]bool{
		required.ValidationID.String(): true,
	}

	report, err := assembleFinalEvidenceReport(provenance)
	if err != nil {
		t.Fatalf("assembling a report with a failed optional check: %v", err)
	}
	claim := report.Claims[0]
	if claim.Guarantee != domain.AssuranceLevelContractChecked {
		t.Fatalf("a failed OPTIONAL check downgraded the claim to %v; only a "+
			"required gate bounds what the completion claim may assert",
			claim.Guarantee)
	}
	// The failure is still disclosed rather than dropped.
	disclosed := false
	for _, limitation := range report.Limitations {
		if limitation != "" {
			disclosed = true
		}
	}
	if !disclosed {
		t.Error("a failed optional check was neither claimed nor disclosed")
	}
	_ = reportevidence.ValidationPassed
}
