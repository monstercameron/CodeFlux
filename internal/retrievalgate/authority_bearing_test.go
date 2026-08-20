package retrievalgate

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestEvaluateAuthorityBearing_AcceptsOnlyAuthorityBearingStates (MEM-031)
// walks the complete declared maturity set rather than a hand-picked sample,
// so a future state added to domain.AllMaturityStates cannot slip past this
// gate untested: the expectation is derived from IsAuthorityBearing, which is
// the same predicate the maturity machine uses to guard a transition INTO an
// authority-bearing state.
func TestEvaluateAuthorityBearing_AcceptsOnlyAuthorityBearingStates(t *testing.T) {
	for _, state := range domain.AllMaturityStates() {
		outcome, err := EvaluateAuthorityBearing(state)
		if err != nil {
			t.Fatalf("EvaluateAuthorityBearing(%q): unexpected error %v", state, err)
		}
		want := state.IsAuthorityBearing()
		if outcome.Eligible != want {
			t.Fatalf("EvaluateAuthorityBearing(%q).Eligible = %v, want %v", state, outcome.Eligible, want)
		}
		if want {
			if outcome.Reason != "" {
				t.Fatalf("EvaluateAuthorityBearing(%q): an eligible outcome must carry no reason, got %q", state, outcome.Reason)
			}
			continue
		}
		if outcome.Reason != RejectionReasonMaturityNotAuthorityBearing {
			t.Fatalf("EvaluateAuthorityBearing(%q).Reason = %q, want %q", state, outcome.Reason, RejectionReasonMaturityNotAuthorityBearing)
		}
		if outcome.Detail == "" {
			t.Fatalf("EvaluateAuthorityBearing(%q): a rejection must state which maturity caused it", state)
		}
	}
}

// TestEvaluateAuthorityBearing_RefusesUndeclaredState: an undeclared maturity
// is a caller precondition failure, never a silent rejection. Returning
// "not eligible" for a value nobody declared would hide a bug behind a
// plausible-looking decision.
func TestEvaluateAuthorityBearing_RefusesUndeclaredState(t *testing.T) {
	if _, err := EvaluateAuthorityBearing(domain.MaturityState("not-a-state")); err == nil {
		t.Fatal("EvaluateAuthorityBearing: an undeclared maturity state must be an error, not a decision")
	}
}

// TestEvaluateEligibility_RefusesNeverPromotedAndRetired is the regression
// this gate exists for (MEM-031, docs/memory-subsystem.md D1).
//
// Before it, EvaluateEligibility consulted maturity only through
// EvaluateInvalidatedEvidence, which rejects exactly quarantined and
// invalidated. A `candidate` revision -- minted but never granted authority
// -- and a `retired` one -- terminal, and reported false by
// CanReachAuthority forever -- both passed every gate and were injectable.
func TestEvaluateEligibility_RefusesNeverPromotedAndRetired(t *testing.T) {
	project := mustProjectID(t)
	repository := mustRepositoryID(t)
	task := sampleFingerprint(t, project, repository)
	boundary := domain.MemoryQueryProjectBoundary{Project: project}
	scope := domain.MemoryProjectScope{Project: project, Repository: repository}

	for _, state := range []domain.MaturityState{
		domain.MaturityStateCandidate,
		domain.MaturityStateRetired,
	} {
		candidate := eligibleCandidate(t, scope, task)
		candidate.Maturity = state

		decision, err := EvaluateEligibility(candidate, boundary, task)
		if err != nil {
			t.Fatalf("EvaluateEligibility(%q): unexpected error %v", state, err)
		}
		if decision.Eligible {
			t.Fatalf("EvaluateEligibility(%q): a non-authority-bearing revision must never be eligible", state)
		}
		if decision.Reason != RejectionReasonMaturityNotAuthorityBearing {
			t.Fatalf("EvaluateEligibility(%q).Reason = %q, want %q", state, decision.Reason, RejectionReasonMaturityNotAuthorityBearing)
		}
	}
}

// TestEvaluateEligibility_QuarantinedStillReportsInvalidatedEvidence keeps the
// two facts distinct. Both quarantined and candidate are non-authority-bearing,
// so a single merged reason would be technically true and useless: "this was
// quarantined for cause" and "this was never promoted" call for opposite next
// moves, and the ledger has to say which happened.
//
// invalidated-evidence sits earlier in the declared gate order, so it decides.
func TestEvaluateEligibility_QuarantinedStillReportsInvalidatedEvidence(t *testing.T) {
	project := mustProjectID(t)
	repository := mustRepositoryID(t)
	task := sampleFingerprint(t, project, repository)
	boundary := domain.MemoryQueryProjectBoundary{Project: project}
	scope := domain.MemoryProjectScope{Project: project, Repository: repository}

	candidate := eligibleCandidate(t, scope, task)
	candidate.Maturity = domain.MaturityStateQuarantined

	decision, err := EvaluateEligibility(candidate, boundary, task)
	if err != nil {
		t.Fatalf("EvaluateEligibility: unexpected error %v", err)
	}
	if decision.Eligible {
		t.Fatal("EvaluateEligibility: a quarantined revision must never be eligible")
	}
	if decision.Reason != RejectionReasonInvalidatedEvidence {
		t.Fatalf("EvaluateEligibility.Reason = %q, want %q: a quarantined artifact lost authority for a recorded cause, which is not the same fact as never having earned it",
			decision.Reason, RejectionReasonInvalidatedEvidence)
	}
}

// TestEvaluateEligibility_AuthorityGateStillRunsAfterAnEarlierFailure: every
// gate runs and is recorded even once one has failed (M21-072), so the audit
// trail shows the whole picture rather than stopping at the first problem.
// The authority gate must not be an exception just because it was added last.
func TestEvaluateEligibility_AuthorityGateStillRunsAfterAnEarlierFailure(t *testing.T) {
	project := mustProjectID(t)
	repository := mustRepositoryID(t)
	task := sampleFingerprint(t, project, repository)
	boundary := domain.MemoryQueryProjectBoundary{Project: mustProjectID(t)} // deliberate mismatch
	scope := domain.MemoryProjectScope{Project: project, Repository: repository}

	candidate := eligibleCandidate(t, scope, task)
	candidate.Maturity = domain.MaturityStateCandidate

	decision, err := EvaluateEligibility(candidate, boundary, task)
	if err != nil {
		t.Fatalf("EvaluateEligibility: unexpected error %v", err)
	}
	if decision.Reason != RejectionReasonProjectBoundaryMismatch {
		t.Fatalf("Reason = %q, want the FIRST failure in declared order (%q)", decision.Reason, RejectionReasonProjectBoundaryMismatch)
	}

	var found bool
	for _, gate := range decision.GateResults {
		if gate.Gate != "authority-bearing" {
			continue
		}
		found = true
		if gate.Outcome.Eligible {
			t.Fatal("authority-bearing recorded as eligible for a candidate-maturity revision")
		}
	}
	if !found {
		t.Fatalf("authority-bearing gate absent from the audit trail: %+v", decision.GateResults)
	}
}

// TestRejectionReasonMaturityNotAuthorityBearing_IsARejection: the reason must
// be classified as an outright gate failure, not left to fall through to the
// default branch of IsRejection, where it would read as an agent-influence
// outcome and be recorded against the wrong decision column.
func TestRejectionReasonMaturityNotAuthorityBearing_IsARejection(t *testing.T) {
	if !RejectionReasonMaturityNotAuthorityBearing.IsRejection() {
		t.Fatal("RejectionReasonMaturityNotAuthorityBearing.IsRejection() = false, want true")
	}
}
