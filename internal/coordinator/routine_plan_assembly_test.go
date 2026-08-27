package coordinator

// The assembly half of the routine-plan seal fix (2026-08-27): a provenance
// whose accepted plan revision required no approval assembles a sealed-ready
// report with no approval cited, and a plan that REQUIRED one still refuses
// its absence. The mounted drive measured the defect: every fast-path
// routine run said "plan_approval_id is not available" and reached review
// with no report, which then broke the acceptance path that reads the report
// back (AUDIT-009f2/f3).

import (
	"strings"
	"testing"
	"time"

	reportevidence "codeflux.dev/codeflux/internal/evidence"
)

func routineProvenance(t *testing.T) finalEvidenceProvenance {
	t.Helper()
	provenance := completeProvenance(t)
	provenance.PlanApprovalRequired = false
	provenance.PlanApproval = reportevidence.ApprovalUse{}
	return provenance
}

func TestRoutinePlanProvenanceAssemblesAValidReport(t *testing.T) {
	report, err := assembleFinalEvidenceReport(routineProvenance(t))
	if err != nil {
		t.Fatalf("a routine plan's report was refused: %v", err)
	}
	if report.PlanApprovalRequired || !report.PlanApprovalID.IsZero() {
		t.Fatalf("the routine report claims an approval it does not hold: required=%v id=%v",
			report.PlanApprovalRequired, report.PlanApprovalID)
	}
	for _, approval := range report.Approvals {
		if approval.ApprovalID.IsZero() {
			t.Fatal("an empty approval entry was invented for the authority history")
		}
	}
	report.CreatedAt = time.Now().UTC()
	if err := report.Validate(); err != nil {
		t.Fatalf("the assembled routine report does not validate: %v", err)
	}
}

func TestRequiredApprovalProvenanceStillRefusesAbsence(t *testing.T) {
	provenance := routineProvenance(t)
	provenance.PlanApprovalRequired = true
	_, err := assembleFinalEvidenceReport(provenance)
	if err == nil {
		t.Fatal("a plan that required approval assembled a report without one")
	}
	if !strings.Contains(err.Error(), "plan_approval_id") {
		t.Fatalf("the refusal does not name what is missing: %v", err)
	}
}

func TestCitedUngrantedApprovalStillRefuses(t *testing.T) {
	provenance := completeProvenance(t)
	provenance.PlanApproval.State = "pending"
	provenance.PlanApproval.AuthorityUsed = ""
	if _, err := assembleFinalEvidenceReport(provenance); err == nil {
		t.Fatal("a pending approval was reported as the authority the work proceeded under")
	}
}
