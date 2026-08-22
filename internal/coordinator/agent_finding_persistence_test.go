package coordinator

import (
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/storage"
)

// findingWith builds a minimal adversarialFinding with a stable obligation
// ID, mirroring what reviewAdversariallyWithPlan does for every finding it
// returns.
func findingWith(kind findingKind, lineage findingLineage, level findingEvidenceLevel, where, what string) adversarialFinding {
	finding := adversarialFinding{
		Kind: kind, Lineage: lineage, EvidenceLevel: level,
		Where: where, What: what,
	}
	finding.ID = findingObligationID(finding)
	return finding
}

// TestPIPE098_LedgerRecordsFindingsAndReconcilesDispositionAcrossAttempts
// covers PIPE-098's core claim at the pipelineLedger's own surface: findings
// persist, and a finding the next attempt's review no longer raises is
// distinguishable from one that keeps recurring.
func TestPIPE098_LedgerRecordsFindingsAndReconcilesDispositionAcrossAttempts(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, runID := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, runID)

	willBeFixed := findingWith(findingDefect, findingLineageSwallowedError,
		findingEvidenceMechanicalRule, "formatCounts", "swallows fmt.Fprintf's error")
	willPersist := findingWith(findingBlindSpot, findingLineageBoundary,
		findingEvidenceMechanicalRule, "the test suite", "never tries the empty string")

	recorded, resolved, err := ledger.recordAdversarialFindings(
		t.Context(), []adversarialFinding{willBeFixed, willPersist})
	if err != nil {
		t.Fatalf("attempt 1 recording: %v", err)
	}
	if recorded != 2 {
		t.Fatalf("recorded = %d, want 2", recorded)
	}
	if len(resolved) != 0 {
		t.Fatalf("attempt 1 resolved %v, want none -- nothing preceded it", resolved)
	}

	// Attempt 2's review only raises willPersist again.
	ledger.mutex.Lock()
	ledger.attempt = 2
	ledger.mutex.Unlock()
	recorded, resolved, err = ledger.recordAdversarialFindings(
		t.Context(), []adversarialFinding{willPersist})
	if err != nil {
		t.Fatalf("attempt 2 recording: %v", err)
	}
	if recorded != 1 {
		t.Fatalf("attempt 2 recorded = %d, want 1", recorded)
	}
	if len(resolved) != 1 || resolved[0] != willBeFixed.ID {
		t.Fatalf("attempt 2 resolved = %v, want [%s]", resolved, willBeFixed.ID)
	}

	attemptOne, err := repositories.ListAdversarialFindings(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]storage.AdversarialFindingRecord{}
	for _, record := range attemptOne {
		byID[record.FindingID] = record
	}
	if byID[willBeFixed.ID].Disposition != storage.AdversarialFindingFixed {
		t.Errorf("willBeFixed disposition = %q, want fixed", byID[willBeFixed.ID].Disposition)
	}
	if byID[willBeFixed.ID].ResolvedAtAttempt == nil || *byID[willBeFixed.ID].ResolvedAtAttempt != 2 {
		t.Errorf("willBeFixed resolved at attempt = %v, want 2", byID[willBeFixed.ID].ResolvedAtAttempt)
	}
	if byID[willPersist.ID].Disposition != storage.AdversarialFindingOpen {
		t.Errorf("willPersist disposition (attempt 1) = %q, want open — it recurred",
			byID[willPersist.ID].Disposition)
	}

	attemptTwo, err := repositories.ListAdversarialFindings(t.Context(), taskID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(attemptTwo) != 1 || attemptTwo[0].FindingID != willPersist.ID ||
		attemptTwo[0].Disposition != storage.AdversarialFindingOpen {
		t.Fatalf("attempt 2 findings = %+v, want exactly one open %s", attemptTwo, willPersist.ID)
	}
}

// TestPIPE098_LedgerRecordsZeroFindingsAsZero covers the ticket's explicit
// zero-findings requirement at the ledger surface: an attempt whose review
// found nothing still records a pass, distinct from an attempt with no
// review at all.
func TestPIPE098_LedgerRecordsZeroFindingsAsZero(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, runID := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, runID)

	recorded, resolved, err := ledger.recordAdversarialFindings(t.Context(), nil)
	if err != nil {
		t.Fatalf("recording zero findings: %v", err)
	}
	if recorded != 0 || len(resolved) != 0 {
		t.Fatalf("recorded=%d resolved=%v, want 0 and none", recorded, resolved)
	}

	pass, ran, err := repositories.GetAdversarialReviewPass(t.Context(), taskID, ledger.currentAttempt())
	if err != nil {
		t.Fatal(err)
	}
	if !ran {
		t.Fatal("a zero-finding review was not recorded as having run")
	}
	if pass.FindingCount != 0 {
		t.Errorf("FindingCount = %d, want 0", pass.FindingCount)
	}

	// A never-reviewed attempt must still read as never having run.
	_, neverRan, err := repositories.GetAdversarialReviewPass(t.Context(), taskID, ledger.currentAttempt()+1)
	if err != nil {
		t.Fatal(err)
	}
	if neverRan {
		t.Fatal("an attempt that was never reviewed reads as though it was")
	}
}

// TestPIPE098_EvidenceBundleRendersTheSameSetTheLedgerHolds proves
// renderAdversarialFindingsAsValidationChecks produces exactly the set the
// durable store holds: same identities, and a status that reflects each
// finding's actual disposition and evidence strength.
func TestPIPE098_EvidenceBundleRendersTheSameSetTheLedgerHolds(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, runID := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, runID)

	measuredDefect := findingWith(findingBlindSpot, findingLineageMutationSurvivor,
		findingEvidenceMeasured, "Compute", "a deliberate defect survived every test")
	advisory := findingWith(findingBlindSpot, findingLineageSynthesizedCase,
		findingEvidenceSynthesizedCase, "Compute", "is never given a negative number")

	if _, _, err := ledger.recordAdversarialFindings(
		t.Context(), []adversarialFinding{measuredDefect, advisory}); err != nil {
		t.Fatalf("recording: %v", err)
	}

	held, err := repositories.ListAdversarialFindings(t.Context(), taskID, ledger.currentAttempt())
	if err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 {
		t.Fatalf("ledger holds %d findings, want 2", len(held))
	}

	rendered := renderAdversarialFindingsAsValidationChecks(held)
	if len(rendered) != len(held) {
		t.Fatalf("rendered %d checks, ledger holds %d", len(rendered), len(held))
	}
	byCheckID := map[string]bool{}
	for _, check := range rendered {
		byCheckID[check.CheckID] = true
	}
	for _, record := range held {
		if !byCheckID[record.FindingID] {
			t.Errorf("the evidence bundle is missing %s, which the ledger holds", record.FindingID)
		}
	}

	var measuredCheck, advisoryCheck *bool
	for _, check := range rendered {
		switch check.CheckID {
		case measuredDefect.ID:
			if !check.Required {
				t.Error("a measured finding rendered as not required")
			}
			if check.Status != "failed" {
				t.Errorf("an open measured finding rendered as %q, want failed", check.Status)
			}
			value := true
			measuredCheck = &value
		case advisory.ID:
			if check.Required {
				t.Error("a synthesized-case finding rendered as required")
			}
			if check.Status != "waived" {
				t.Errorf("an open advisory finding rendered as %q, want waived", check.Status)
			}
			value := true
			advisoryCheck = &value
		}
	}
	if measuredCheck == nil || advisoryCheck == nil {
		t.Fatal("one or both findings were not found in the rendered set by ID")
	}
}

// TestPIPE101_LedgerOnlyEverPersistsTheIndependentLineage proves the ledger's
// integration point always attributes findings to the independent-critic
// lineage, and that the lineage is queryable and distinct from an
// author-derived one nothing here can ever produce.
func TestPIPE101_LedgerOnlyEverPersistsTheIndependentLineage(t *testing.T) {
	clock := func() time.Time { return time.Date(2026, 8, 21, 12, 0, 0, 0, time.UTC) }
	repositories := pipelineAttemptRepositoriesWithClock(t, clock)
	taskID, runID := pipelineAttemptScope(t, repositories)
	ledger := newPipelineLedger(t.Context(), repositories, taskID, runID)

	finding := findingWith(findingDefect, findingLineageAntiPattern,
		findingEvidenceMechanicalRule, "main", "an anti-pattern was found")
	if _, _, err := ledger.recordAdversarialFindings(
		t.Context(), []adversarialFinding{finding}); err != nil {
		t.Fatalf("recording: %v", err)
	}

	independent, err := repositories.ListAdversarialFindingsByLineage(
		t.Context(), taskID, storage.AdversarialReviewLineageIndependentCritic)
	if err != nil {
		t.Fatal(err)
	}
	if len(independent) != 1 || independent[0].FindingID != finding.ID {
		t.Fatalf("independent-lineage query = %+v, want exactly %s", independent, finding.ID)
	}

	authorDerived, err := repositories.ListAdversarialFindingsByLineage(
		t.Context(), taskID, storage.AdversarialReviewLineageAuthorDerived)
	if err != nil {
		t.Fatal(err)
	}
	if len(authorDerived) != 0 {
		t.Fatalf("author-derived lineage query returned %d row(s), want 0", len(authorDerived))
	}
}
