// PIPE-098 / PIPE-101. Bridges the adversarial review's in-memory findings
// (agent_adversarial_review.go) into the durable, queryable store
// internal/storage/adversarial_review_repository.go provides, and renders
// what it holds into the shape internal/evidence.Report's assurance report
// already speaks (PIPE-098's evidence-bundle half).
//
// Before this file, a review's findings lived for exactly as long as one
// prompt string (adversarialInstruction, further down this package) and one
// trace log line (agent_execution.go's tracef("review", ...)). Neither
// survived the attempt that produced them, so §22's assurance report could
// not say what a review found or whether the next attempt fixed it, and the
// review's own findingLedger (refinement_round.go) -- which already tracks
// addressed/verified in memory -- forgot everything the moment the process
// exited.
//
// INTEGRATION POINT, deliberately not made here. The one caller that would
// make this durable in a real run sits in agent_execution.go's attempt loop,
// immediately after `findings = selected` and before `reviewLedger.record(selected)`
// (see the PIPE-099/PIPE-100 comments already in that function): the missing
// line is
//
//	ledger.recordAdversarialFindings(ctx, findings)
//
// agent_execution.go is owned by another lane this session (see the
// concurrent-session exclusions this session was given), so that one line is
// not added here, matching the precedent pipe095_risk_selected_checks.go set
// for exactly this situation: the capability is built and tested against the
// real store below; only the call site is left, named for whoever owns that
// file next.
package coordinator

import (
	"context"
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	reportevidence "codeflux.dev/codeflux/internal/evidence"
	"codeflux.dev/codeflux/internal/storage"
)

// storageFindingKind maps a review's descriptive findingKind (long prose,
// meant for the instruction a model reads) onto the short, closed-set code
// the schema's CHECK constraint accepts. The two are kept separate
// deliberately: adversarialInstruction's prose is allowed to read well to a
// model; storage needs a stable, bounded token instead.
func storageFindingKind(kind findingKind) string {
	if kind == findingBlindSpot {
		return "blind-spot"
	}
	return "defect"
}

// adversarialReviewLineageRoot names the independent-critic lineage root one
// attempt's review belongs to (PIPE-101; plan.md §31 "Influence Lineage").
//
// It is derived from the task and attempt rather than minted, so every
// finding one review pass raises shares the same root and two different
// review passes never collide on one. The whole review is mechanical --
// every finder in reviewAdversariallyWithPlan reads the produced source, the
// tests, or a whole-suite execution, none of it the author's own derived
// acceptance criteria -- so every finding this package persists is
// legitimately independent-critic; there is no code path in this file that
// can produce an author-derived root.
func adversarialReviewLineageRoot(taskID domain.TaskID, attempt uint64) string {
	return fmt.Sprintf("critic-independent:%s:%d", taskID.String(), attempt)
}

// recordAdversarialFindings persists this attempt's review findings and
// reconciles disposition against every earlier attempt's still-open findings
// (PIPE-098): anything open before this attempt that this attempt's findings
// do not raise again is resolved as fixed, attributed to this attempt.
//
// Always records a pass, whether or not findings is empty (PIPE-098's "zero
// rather than nothing"): a review that ran and found nothing is a fact worth
// keeping, distinct from a review that never ran, and
// storage.RecordAdversarialReviewPass is the row that carries it.
//
// A ledger with no durable store attached, or with no task/attempt identity
// yet, records nothing and returns no error -- the same stance
// obligationScope.available() takes in agent_proof_obligations.go for
// exactly the same reason: a run with nothing attached still works, and a
// missing durable sink is not this attempt's failure.
func (ledger *pipelineLedger) recordAdversarialFindings(
	ctx context.Context,
	findings []adversarialFinding,
) (recorded int, resolved []string, err error) {
	if ledger == nil || ledger.repositories == nil {
		return 0, nil, nil
	}
	ledger.mutex.Lock()
	taskID, runID, attempt := ledger.taskID, ledger.runID, ledger.attempt
	ledger.mutex.Unlock()
	if taskID.IsZero() || attempt == 0 {
		return 0, nil, nil
	}
	var runIDPointer *domain.RunID
	if !runID.IsZero() {
		owned := runID
		runIDPointer = &owned
	}

	current := make(map[string]bool, len(findings))
	for _, finding := range findings {
		current[finding.ID] = true
	}
	open, listErr := ledger.repositories.ListOpenAdversarialFindingsBefore(
		ctx, taskID, attempt)
	if listErr != nil {
		return 0, nil, fmt.Errorf("read prior open findings: %w", listErr)
	}
	for _, priorFinding := range open {
		if current[priorFinding.FindingID] {
			// Still raised: still open. Reconciliation only resolves what
			// this attempt's review did NOT raise again.
			continue
		}
		resolveErr := ledger.repositories.ResolveAdversarialFinding(
			ctx, taskID, priorFinding.Attempt, priorFinding.FindingID, attempt)
		if resolveErr != nil && !errors.Is(resolveErr, storage.ErrNotFound) {
			return 0, resolved, fmt.Errorf(
				"resolve finding %s from attempt %d: %w",
				priorFinding.FindingID, priorFinding.Attempt, resolveErr)
		}
		resolved = append(resolved, priorFinding.FindingID)
	}

	lineageRoot := adversarialReviewLineageRoot(taskID, attempt)
	if _, passErr := ledger.repositories.RecordAdversarialReviewPass(ctx,
		storage.RecordAdversarialReviewPass{
			TaskID: taskID, RunID: runIDPointer, Attempt: attempt,
			ReviewLineage: storage.AdversarialReviewLineageIndependentCritic,
			LineageRootID: lineageRoot, FindingCount: len(findings),
		}); passErr != nil {
		return 0, resolved, fmt.Errorf("record review pass: %w", passErr)
	}

	for _, finding := range findings {
		if _, recordErr := ledger.repositories.RecordAdversarialFinding(ctx,
			storage.RecordAdversarialFinding{
				TaskID: taskID, RunID: runIDPointer, Attempt: attempt,
				FindingID:     finding.ID,
				FindingKind:   storageFindingKind(finding.Kind),
				FinderLineage: string(finding.Lineage),
				EvidenceLevel: string(finding.EvidenceLevel),
				ReviewLineage: storage.AdversarialReviewLineageIndependentCritic,
				LineageRootID: lineageRoot,
				Where:         finding.Where, WhatRedacted: finding.What,
				FixRedacted: finding.Fix,
			}); recordErr != nil {
			return recorded, resolved, fmt.Errorf(
				"record finding %s: %w", finding.ID, recordErr)
		}
		recorded++
	}
	return recorded, resolved, nil
}

// renderAdversarialFindingsAsValidationChecks turns durable finding records
// into the shape internal/evidence.Report.Validations already holds
// (PIPE-098's evidence-bundle half), so an assembler building a Report has a
// ready-made slice to append rather than a second, drifting copy of this
// mapping.
//
// Status mapping: a fixed finding reads as passed -- the weakness it named
// no longer reproduces. An open finding backed by measured evidence (a
// mutation the tests did not catch: a demonstrated fact, not an opinion)
// reads as failed and required, matching blockingFindings' stance elsewhere
// in this package. An open finding backed by anything else -- a mechanical
// rule or a synthesized case nothing tried -- reads as waived and not
// required, matching advisoryFindings' stance: the run may finish carrying
// it as a note rather than be blocked by a rule's opinion.
func renderAdversarialFindingsAsValidationChecks(
	records []storage.AdversarialFindingRecord,
) []reportevidence.ValidationCheck {
	checks := make([]reportevidence.ValidationCheck, 0, len(records))
	for _, record := range records {
		required := record.EvidenceLevel == "measured"
		status := reportevidence.ValidationFailed
		switch {
		case record.Disposition == storage.AdversarialFindingFixed:
			status = reportevidence.ValidationPassed
		case !required:
			status = reportevidence.ValidationWaived
		}
		checks = append(checks, reportevidence.ValidationCheck{
			CheckID:         record.FindingID,
			ValidationRunID: fmt.Sprintf("adversarial-review-attempt-%d", record.Attempt),
			Required:        required,
			Status:          status,
			Summary:         record.WhatRedacted,
			StatusReason: fmt.Sprintf(
				"%s finding from the %s finder, %s evidence, lineage %s",
				record.FindingKind, record.FinderLineage, record.EvidenceLevel,
				record.ReviewLineage),
		})
	}
	return checks
}
