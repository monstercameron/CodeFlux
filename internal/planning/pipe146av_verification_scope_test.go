package planning

import (
	"strings"
	"testing"
)

// PIPE-146av: a model-authored verification scope that fails to cover every
// obligation it owes must name the exact missing and extra obligation IDs
// (verificationRequirementAssertionsDefect, wired into graph.go's
// "property-feasibility-optimality" validation) rather than fail behind the
// generic "incomplete property scope" message. The sharp case named by the
// ticket -- Repairman61's plans covering architecture and interface while
// silently omitting behavior-obligation-program and
// semantics-obligation-program -- is proven by
// TestVerificationRequirementAssertionDiagnosticNamesMissingObligations.
//
// These two tests prove the companion requirement: a scope that legitimately
// covers fewer obligations, because an obligation is not currently owed by
// the node, must be distinguishable from a scope that silently shrank while
// still owing full coverage.

// TestPIPE146av_LegitimateNarrowerScopeIsNotFlagged proves that when an
// obligation is not part of the node's current input obligations -- for
// example because it was discharged before this verification revision --
// the coverage check does not demand a check for it. A verification scope
// that legitimately covers fewer obligations is accepted, not rejected as
// incomplete.
func TestPIPE146av_LegitimateNarrowerScopeIsNotFlagged(t *testing.T) {
	assertions := []VerificationRequirementAssertion{{
		ID: "verify-storage", Kind: "persistence", Statement: "state persists", TestMethod: "restart the process",
		ObligationIDs: []string{"architecture-obligation-program", "interface-obligation-inventory"},
		ArtifactIDs:   []string{"component-storage"},
	}}
	defect := verificationRequirementAssertionsDefect(
		assertions,
		[]string{"architecture-obligation-program", "interface-obligation-inventory"},
		map[string]bool{"architecture-obligation-program": true, "interface-obligation-inventory": true},
		map[string]bool{"component-storage": true},
		true,
	)
	if defect != "" {
		t.Fatalf("legitimately narrower obligation scope was rejected as incomplete: %s", defect)
	}
}

// TestPIPE146av_ShrunkScopeUnderFailureIsFlagged is the mirror case: the node
// still owes behavior and semantics obligations (they remain in
// InputObligationIDs), but the assertions omit them. This must be reported
// as a coverage defect naming exactly the missing IDs -- not silently
// accepted the way a legitimately narrower scope would be.
func TestPIPE146av_ShrunkScopeUnderFailureIsFlagged(t *testing.T) {
	assertions := []VerificationRequirementAssertion{{
		ID: "verify-storage", Kind: "persistence", Statement: "state persists", TestMethod: "restart the process",
		ObligationIDs: []string{"architecture-obligation-program", "interface-obligation-inventory"},
		ArtifactIDs:   []string{"component-storage"},
	}}
	defect := verificationRequirementAssertionsDefect(
		assertions,
		[]string{"architecture-obligation-program", "interface-obligation-inventory", "behavior-obligation-program", "semantics-obligation-program"},
		map[string]bool{"architecture-obligation-program": true, "interface-obligation-inventory": true, "behavior-obligation-program": true, "semantics-obligation-program": true},
		map[string]bool{"component-storage": true},
		true,
	)
	for _, want := range []string{"missing=[behavior-obligation-program semantics-obligation-program]", "extra=[]"} {
		if !strings.Contains(defect, want) {
			t.Fatalf("shrunk-scope diagnostic %q omitted %q", defect, want)
		}
	}
}

// TestPIPE146av_ExtraObligationCoverageIsNamed proves the diagnostic also
// names obligation coverage that exceeds what the node currently owes (an
// assertion binding an obligation no longer input to the node), so a
// verification plan cannot silently widen its claimed authority either.
func TestPIPE146av_ExtraObligationCoverageIsNamed(t *testing.T) {
	assertions := []VerificationRequirementAssertion{{
		ID: "verify-storage", Kind: "persistence", Statement: "state persists", TestMethod: "restart the process",
		ObligationIDs: []string{"architecture-obligation-program", "interface-obligation-inventory", "behavior-obligation-program"},
		ArtifactIDs:   []string{"component-storage"},
	}}
	defect := verificationRequirementAssertionsDefect(
		assertions,
		[]string{"architecture-obligation-program", "interface-obligation-inventory"},
		map[string]bool{"architecture-obligation-program": true, "interface-obligation-inventory": true, "behavior-obligation-program": true},
		map[string]bool{"component-storage": true},
		true,
	)
	for _, want := range []string{"missing=[]", "extra=[behavior-obligation-program]"} {
		if !strings.Contains(defect, want) {
			t.Fatalf("extra-coverage diagnostic %q omitted %q", defect, want)
		}
	}
}
