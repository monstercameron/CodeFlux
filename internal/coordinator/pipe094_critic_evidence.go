package coordinator

import (
	"context"

	"codeflux.dev/codeflux/internal/domain"
)

// adversarialVerdict is the critic's judgement over evidence the five static
// finders raised (PIPE-094; plan.md §21).
//
// Today, `findings, reviewErr := execution.reviewAdversariallyForRisk(...)`
// in agent_execution.go treats the finders' return value directly as the
// thing sent back to the next attempt: the mechanical check and §21's
// judgement are the same value. A finder answers what the code looks like --
// a swallowed error, an untried edge, a surviving mutant. §21's critic exists
// to answer what the next attempt is required to do about it, which is a
// different question with a different answer, and judgeAdversarialEvidence
// is where that second question gets asked. This type is its answer.
type adversarialVerdict struct {
	// Findings are what the critic is requiring of the next attempt.
	Findings []adversarialFinding
	// Advisory is evidence the critic examined and chose not to require.
	// Seen, not silently dropped: still available to a caller that wants to
	// record what was considered, distinct from a finding that was never
	// raised at all (plan.md §10 provenance).
	Advisory []adversarialFinding
	// ScopeExamined names which of §21's selector categories this verdict
	// actually applied when it judged the evidence, independent of whether
	// any finder produced something under them. It is never empty for a
	// call with a resolved risk level, which is what lets a verdict carry
	// content even when every finder came back clean.
	ScopeExamined []string
}

// judgeAdversarialEvidence turns finder evidence -- reviewAdversariallyWithPlan's
// (or reviewAdversariallyForRisk's) return value -- into the critic's
// verdict (PIPE-094), so the mechanical checks stop being read as the
// critic's judgement themselves.
//
// Two things separate a verdict from evidence's raw union, which is what
// this ticket names as today's conflation, and which the tests beside this
// function each demonstrate directly:
//
//  1. Judgement can withhold evidence a finder raised. §21 says the critic
//     "should not apply a universal ever-growing checklist" and is "invoked
//     when task risk, uncertainty, or expected defect cost justifies its
//     expense." A lone hygiene-only anti-pattern finding -- raised with
//     nothing else in the same review corroborating it -- against
//     routine-risk work does not clear that bar on its own, so it is
//     demoted into Advisory instead of Findings even though the finder did
//     raise it. A demonstrated defect (EvidenceLevel measured, i.e. a
//     mutation survivor) is never demoted regardless of risk: it is not an
//     opinion a critic can decline to hold, it is a fact about what the
//     tests failed to catch.
//  2. Judgement has content evidence does not carry at all. ScopeExamined
//     states which selector categories this run's risk actually put in
//     scope -- true and worth recording even when every finder returned
//     nothing. A verdict over zero evidence is therefore not itself empty,
//     the way a bare pass-through of the finders' output would be.
//
// Because of (1) and (2), the verdict cannot be recovered from the evidence,
// nor the evidence from the verdict, by an operation simpler than calling
// this function -- which is the sense in which it is provably not merely
// evidence's union.
func judgeAdversarialEvidence(
	evidence []adversarialFinding,
	plan adversarialCheckPlan,
	risk domain.RiskLevel,
) adversarialVerdict {
	verdict := adversarialVerdict{ScopeExamined: scopeExaminedFor(plan, risk)}

	onlyHygiene := len(evidence) > 0
	for _, finding := range evidence {
		if finding.Lineage != findingLineageAntiPattern {
			onlyHygiene = false
			break
		}
	}

	for _, finding := range evidence {
		if risk == domain.RiskLevelRoutine && onlyHygiene &&
			finding.Lineage == findingLineageAntiPattern {
			verdict.Advisory = append(verdict.Advisory, finding)
			continue
		}
		verdict.Findings = append(verdict.Findings, finding)
	}
	return verdict
}

// scopeExaminedFor names the §21 selector categories a verdict actually
// applied, derived from the same inputs selectAdversarialChecks (PIPE-095)
// already reads -- so a verdict always says what it looked at, even about a
// review whose evidence was entirely clean.
func scopeExaminedFor(plan adversarialCheckPlan, risk domain.RiskLevel) []string {
	scope := []string{"task-risk"}
	if plan.MutationAnalysis {
		scope = append(scope, "mutation-analysis")
	}
	if risk == domain.RiskLevelRoutine {
		scope = append(scope, "hygiene-only-corroboration")
	}
	return scope
}

// reviewAdversariallyForRiskJudged is reviewAdversariallyForRisk with its
// evidence passed through the critic's judgement (PIPE-094) rather than
// returned as if the evidence were the verdict.
//
// Not yet reached from the pipeline. agent_execution.go's call site reads
// `findings, reviewErr := execution.reviewAdversariallyForRisk(ctx,
// scope.worktree, scope.riskLevel)` and sends `findings` back directly --
// exactly the evidence-as-critic conflation this ticket names. Wiring this
// in means that call site using verdict.Findings as what it currently calls
// `findings`, and, where a caller wants them, verdict.Advisory (seen, not
// required) and verdict.ScopeExamined (for evidence reporting) alongside it.
// agent_execution.go is owned by another lane this session and is mid-edit
// wiring PIPE-099/PIPE-100/PIPE-102's sendBack routing through the same
// block, so that change is not made here -- the same constraint
// reviewAdversariallyForRisk itself documented on its own call site before
// PIPE-095's risk half was wired in.
func (execution *AgentExecution) reviewAdversariallyForRiskJudged(
	ctx context.Context,
	worktree string,
	risk domain.RiskLevel,
) (adversarialVerdict, error) {
	evidence, err := execution.reviewAdversariallyForRisk(ctx, worktree, risk)
	if err != nil {
		return adversarialVerdict{}, err
	}
	return judgeAdversarialEvidence(evidence, selectAdversarialChecks(risk), risk), nil
}
