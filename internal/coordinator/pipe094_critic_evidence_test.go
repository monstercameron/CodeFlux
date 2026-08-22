package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// --- PIPE-094: the five static finders are evidence handed to the critic,
// not the critic itself. ---
//
// judgeAdversarialEvidence's own doc comment names two things a bare
// pass-through of the finders' output (verdict.Findings = evidence,
// unconditionally) would get wrong. These tests prove each one directly, by
// constructing exactly the case that pass-through would mishandle.

func antiPatternFinding(where string) adversarialFinding {
	return adversarialFinding{
		Kind: findingDefect, Where: where, What: "a hygiene nit",
		EvidenceLevel: findingEvidenceMechanicalRule,
		Lineage:       findingLineageAntiPattern,
	}
}

func mutationSurvivorFinding(where string) adversarialFinding {
	return adversarialFinding{
		Kind: findingBlindSpot, Where: where, What: "a surviving mutant",
		EvidenceLevel: findingEvidenceMeasured,
		Lineage:       findingLineageMutationSurvivor,
	}
}

func boundaryFinding(where string) adversarialFinding {
	return adversarialFinding{
		Kind: findingBlindSpot, Where: where, What: "an untried edge",
		EvidenceLevel: findingEvidenceMechanicalRule,
		Lineage:       findingLineageBoundary,
	}
}

// TestPIPE094_FindersCleanButCriticStillHasSomethingToJudge is the "finders
// all clean" half of the discrimination case the ticket names: zero
// evidence still produces a non-empty verdict, because ScopeExamined states
// what the critic looked at independent of what it found. A version that
// literally returned the finders' output as the verdict (verdict :=
// adversarialVerdict{Findings: evidence}) would fail this -- an empty
// evidence slice would produce a completely empty verdict, with nothing
// recorded about what was actually examined.
func TestPIPE094_FindersCleanButCriticStillHasSomethingToJudge(t *testing.T) {
	for _, risk := range []domain.RiskLevel{
		domain.RiskLevelRoutine, domain.RiskLevelElevated, domain.RiskLevelProtected, "",
	} {
		plan := selectAdversarialChecks(risk)
		verdict := judgeAdversarialEvidence(nil, plan, risk)
		if len(verdict.Findings) != 0 {
			t.Errorf("risk %q: clean evidence produced Findings %+v", risk, verdict.Findings)
		}
		if len(verdict.Advisory) != 0 {
			t.Errorf("risk %q: clean evidence produced Advisory %+v", risk, verdict.Advisory)
		}
		if len(verdict.ScopeExamined) == 0 {
			t.Errorf("risk %q: verdict over clean evidence has no ScopeExamined; "+
				"the critic examined nothing distinguishable from not having run", risk)
		}
	}
}

// TestPIPE094_VerdictWithholdsUncorroboratedHygieneEvidence is the "vice
// versa" half: the finders raised something, but the critic's verdict is
// not that finding's union -- it is demoted to Advisory. A version that set
// verdict.Findings = evidence directly would fail this by putting the
// finding in Findings.
func TestPIPE094_VerdictWithholdsUncorroboratedHygieneEvidence(t *testing.T) {
	evidence := []adversarialFinding{antiPatternFinding("widget.go")}
	plan := selectAdversarialChecks(domain.RiskLevelRoutine)

	verdict := judgeAdversarialEvidence(evidence, plan, domain.RiskLevelRoutine)

	if len(verdict.Findings) != 0 {
		t.Errorf("Findings = %+v, want empty: a lone hygiene finding on routine "+
			"risk should be demoted, not required", verdict.Findings)
	}
	if len(verdict.Advisory) != 1 || verdict.Advisory[0].Where != "widget.go" {
		t.Errorf("Advisory = %+v, want the demoted finding preserved there", verdict.Advisory)
	}
}

// TestPIPE094_MeasuredEvidenceIsNeverDemoted proves the demotion rule in
// TestPIPE094_VerdictWithholdsUncorroboratedHygieneEvidence does not
// generalise into "the critic can always decline evidence": a demonstrated
// defect -- the tests were actually run against it and it survived -- stays
// in Findings on routine risk even when it is the only thing the review
// raised, because it is a fact about the code, not an opinion the critic can
// choose not to hold.
func TestPIPE094_MeasuredEvidenceIsNeverDemoted(t *testing.T) {
	evidence := []adversarialFinding{mutationSurvivorFinding("Parse")}
	plan := selectAdversarialChecks(domain.RiskLevelRoutine)

	verdict := judgeAdversarialEvidence(evidence, plan, domain.RiskLevelRoutine)

	if len(verdict.Findings) != 1 || verdict.Findings[0].Where != "Parse" {
		t.Errorf("Findings = %+v, want the measured finding required, not demoted",
			verdict.Findings)
	}
	if len(verdict.Advisory) != 0 {
		t.Errorf("Advisory = %+v, want nothing demoted", verdict.Advisory)
	}
}

// TestPIPE094_HygieneDemotionIsRoutineOnly proves the demotion is a genuine
// risk-sensitive judgement rather than a blanket rule against hygiene
// findings: the identical lone anti-pattern finding is required, not
// demoted, once risk rises above routine.
func TestPIPE094_HygieneDemotionIsRoutineOnly(t *testing.T) {
	cases := []struct {
		risk        domain.RiskLevel
		wantDemoted bool
	}{
		{domain.RiskLevelRoutine, true},
		{domain.RiskLevelElevated, false},
		{domain.RiskLevelProtected, false},
		{"", false},
	}
	for _, testCase := range cases {
		evidence := []adversarialFinding{antiPatternFinding("widget.go")}
		plan := selectAdversarialChecks(testCase.risk)
		verdict := judgeAdversarialEvidence(evidence, plan, testCase.risk)
		demoted := len(verdict.Advisory) == 1 && len(verdict.Findings) == 0
		if demoted != testCase.wantDemoted {
			t.Errorf("risk %q: demoted = %v, want %v (Findings=%+v Advisory=%+v)",
				testCase.risk, demoted, testCase.wantDemoted, verdict.Findings, verdict.Advisory)
		}
	}
}

// TestPIPE094_CorroboratedHygieneIsNotDemoted proves the demotion rule keys
// on the review having raised nothing but hygiene, not on the mere presence
// of a hygiene finding: the same anti-pattern finding, alongside unrelated
// evidence in the same review, is required rather than demoted, because the
// review as a whole did clear the "worth another attempt" bar even though
// this one item alone would not have.
func TestPIPE094_CorroboratedHygieneIsNotDemoted(t *testing.T) {
	evidence := []adversarialFinding{
		antiPatternFinding("widget.go"),
		boundaryFinding("the test suite"),
	}
	plan := selectAdversarialChecks(domain.RiskLevelRoutine)

	verdict := judgeAdversarialEvidence(evidence, plan, domain.RiskLevelRoutine)

	if len(verdict.Advisory) != 0 {
		t.Errorf("Advisory = %+v, want nothing demoted once corroborated", verdict.Advisory)
	}
	if len(verdict.Findings) != 2 {
		t.Errorf("Findings = %+v, want both findings required", verdict.Findings)
	}
}

// TestPIPE094_ScopeExaminedReflectsWhatWasActuallySelected proves
// ScopeExamined is not a constant string but tracks the same plan
// selectAdversarialChecks (PIPE-095) computed, so a reader of a verdict can
// tell what the critic actually looked at for this task's risk.
func TestPIPE094_ScopeExaminedReflectsWhatWasActuallySelected(t *testing.T) {
	routinePlan := selectAdversarialChecks(domain.RiskLevelRoutine)
	routineVerdict := judgeAdversarialEvidence(nil, routinePlan, domain.RiskLevelRoutine)
	for _, category := range routineVerdict.ScopeExamined {
		if category == "mutation-analysis" {
			t.Errorf("ScopeExamined = %v, should not claim mutation-analysis was "+
				"in scope for routine risk, which selectAdversarialChecks skips it for",
				routineVerdict.ScopeExamined)
		}
	}

	protectedPlan := selectAdversarialChecks(domain.RiskLevelProtected)
	protectedVerdict := judgeAdversarialEvidence(nil, protectedPlan, domain.RiskLevelProtected)
	found := false
	for _, category := range protectedVerdict.ScopeExamined {
		if category == "mutation-analysis" {
			found = true
		}
	}
	if !found {
		t.Errorf("ScopeExamined = %v, want mutation-analysis named for protected risk",
			protectedVerdict.ScopeExamined)
	}
}

// TestPIPE094_ReviewAdversariallyForRiskJudgedRunsAgainstARealWorktree
// exercises the whole chain -- reviewAdversariallyForRisk producing
// evidence, then judgeAdversarialEvidence turning it into a verdict -- against
// a real, if trivial, worktree, rather than only against synthetic finding
// lists. A clean fixture with no tests and no defects still produces a
// verdict whose ScopeExamined is non-empty, which is the discrimination
// case this ticket names, proven here through the real call path rather
// than only through the unit-level table above.
func TestPIPE094_ReviewAdversariallyForRiskJudgedRunsAgainstARealWorktree(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/pipe094/clean\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\nfunc Add(a, b int) int {\n\treturn a + b\n}\n",
	})
	execution := &AgentExecution{}

	verdict, err := execution.reviewAdversariallyForRiskJudged(
		t.Context(), worktree, domain.RiskLevelRoutine)
	if err != nil {
		t.Fatalf("reviewAdversariallyForRiskJudged: %v", err)
	}
	if len(verdict.ScopeExamined) == 0 {
		t.Error("verdict.ScopeExamined is empty against a real review call")
	}
}
