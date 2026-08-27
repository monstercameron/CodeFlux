package evidence

// A routine-risk plan requires no operator approval by design, and a final
// evidence report must be able to say so instead of refusing to exist
// (2026-08-27; the mounted drive's "plan_approval_id is not available" seal
// refusals). These pin the schema's two-sided honesty: an absent approval is
// valid exactly when none was required, and a cited approval keeps every
// prior rule.

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// routineReport clones the package's valid fixture into the routine shape:
// no approval required, none cited, empty authority history.
func routineReport(t *testing.T) Report {
	t.Helper()
	report := validReport(t)
	report.PlanApprovalRequired = false
	report.PlanApprovalID = domain.ApprovalID{}
	report.Approvals = nil
	return report
}

func TestRoutinePlanReportValidatesWithoutAnApproval(t *testing.T) {
	if err := routineReport(t).Validate(); err != nil {
		t.Fatalf("a routine plan's report was refused: %v", err)
	}
}

func TestRequiredApprovalStillRefusesAbsence(t *testing.T) {
	report := routineReport(t)
	report.PlanApprovalRequired = true
	err := report.Validate()
	if err == nil {
		t.Fatal("a plan that required approval sealed a report without one")
	}
	if !strings.Contains(err.Error(), "plan_approval_id") {
		t.Fatalf("the refusal does not name the missing field: %v", err)
	}
}

func TestCitedApprovalMustStillBeGrantedAndListed(t *testing.T) {
	// The relaxation must not have widened anything for reports that DO cite
	// an approval: the granted-in-list rule stands.
	report := validReport(t)
	report.Approvals = nil
	if err := report.Validate(); err == nil {
		t.Fatal("a cited approval with an empty authority history validated")
	}
}
