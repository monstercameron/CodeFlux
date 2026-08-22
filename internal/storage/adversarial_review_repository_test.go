package storage

import (
	"errors"
	"reflect"
	"sort"
	"testing"
)

// TestPIPE098_AFindingAndItsDispositionSurviveARoundTrip proves a finding
// written with every field populated reads back byte-for-byte, and that its
// disposition transitions from open to fixed in place rather than as a
// second, disconnected row.
func TestPIPE098_AFindingAndItsDispositionSurviveARoundTrip(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8300)

	if _, err := repositories.RecordAdversarialReviewPass(t.Context(),
		RecordAdversarialReviewPass{
			TaskID: taskID, Attempt: 1,
			ReviewLineage: AdversarialReviewLineageIndependentCritic,
			LineageRootID: "critic-independent:task:1",
			FindingCount:  1,
		}); err != nil {
		t.Fatalf("recording the pass: %v", err)
	}

	written := RecordAdversarialFinding{
		TaskID: taskID, Attempt: 1, FindingID: "ADV-abc123",
		FindingKind: "defect", FinderLineage: "swallowed-error",
		EvidenceLevel: "mechanical-rule",
		ReviewLineage: AdversarialReviewLineageIndependentCritic,
		LineageRootID: "critic-independent:task:1",
		InfluencedBy:  []string{"pattern-77"},
		Where:         "formatCounts",
		WhatRedacted:  "calls fmt.Fprintf, which can fail, but returns no error of its own",
		FixRedacted:   "check the write result and return it",
	}
	recorded, err := repositories.RecordAdversarialFinding(t.Context(), written)
	if err != nil {
		t.Fatalf("recording the finding: %v", err)
	}
	if recorded.Disposition != AdversarialFindingOpen {
		t.Fatalf("a fresh finding is %q, want open", recorded.Disposition)
	}

	listed, err := repositories.ListAdversarialFindings(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("listed %d findings, want 1", len(listed))
	}
	round := listed[0]
	switch {
	case round.FindingID != written.FindingID:
		t.Errorf("FindingID = %q, want %q", round.FindingID, written.FindingID)
	case round.FindingKind != written.FindingKind:
		t.Errorf("FindingKind = %q, want %q", round.FindingKind, written.FindingKind)
	case round.FinderLineage != written.FinderLineage:
		t.Errorf("FinderLineage = %q, want %q", round.FinderLineage, written.FinderLineage)
	case round.EvidenceLevel != written.EvidenceLevel:
		t.Errorf("EvidenceLevel = %q, want %q", round.EvidenceLevel, written.EvidenceLevel)
	case round.ReviewLineage != written.ReviewLineage:
		t.Errorf("ReviewLineage = %q, want %q", round.ReviewLineage, written.ReviewLineage)
	case round.LineageRootID != written.LineageRootID:
		t.Errorf("LineageRootID = %q, want %q", round.LineageRootID, written.LineageRootID)
	case !reflect.DeepEqual(round.InfluencedBy, written.InfluencedBy):
		t.Errorf("InfluencedBy = %#v, want %#v", round.InfluencedBy, written.InfluencedBy)
	case round.Where != written.Where:
		t.Errorf("Where = %q, want %q", round.Where, written.Where)
	case round.WhatRedacted != written.WhatRedacted:
		t.Errorf("WhatRedacted = %q, want %q", round.WhatRedacted, written.WhatRedacted)
	case round.FixRedacted != written.FixRedacted:
		t.Errorf("FixRedacted = %q, want %q", round.FixRedacted, written.FixRedacted)
	case round.Disposition != AdversarialFindingOpen:
		t.Errorf("Disposition = %q, want open", round.Disposition)
	case round.ResolvedAtAttempt != nil:
		t.Errorf("an open finding names a resolving attempt: %v", *round.ResolvedAtAttempt)
	case round.RaisedAt.IsZero():
		t.Error("RaisedAt was not recorded")
	}

	// A later attempt's review no longer raises it: resolve it in place.
	if err := repositories.ResolveAdversarialFinding(
		t.Context(), taskID, 1, written.FindingID, 2,
	); err != nil {
		t.Fatalf("resolving: %v", err)
	}
	listed, err = repositories.ListAdversarialFindings(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if listed[0].Disposition != AdversarialFindingFixed {
		t.Fatalf("Disposition after resolution = %q, want fixed", listed[0].Disposition)
	}
	if listed[0].ResolvedAtAttempt == nil || *listed[0].ResolvedAtAttempt != 2 {
		t.Fatalf("ResolvedAtAttempt = %v, want 2", listed[0].ResolvedAtAttempt)
	}
	if listed[0].ResolvedAt.IsZero() {
		t.Error("ResolvedAt was not recorded")
	}
	// Every other field the round trip already checked must still be intact
	// after the disposition update -- an UPDATE that touched more than the
	// disposition columns would be the defect this second read is for.
	if listed[0].WhatRedacted != written.WhatRedacted || listed[0].Where != written.Where {
		t.Error("resolving a finding altered fields that describe it")
	}
}

// TestPIPE098_AFindingFixedByTheNextAttemptIsDistinguishableFromOneThatIsNot
// covers the disposition question directly: given two findings raised in the
// same attempt, one recurring in the next attempt's review and one not, the
// ledger must tell them apart.
func TestPIPE098_AFindingFixedByTheNextAttemptIsDistinguishableFromOneThatIsNot(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8310)

	root := "critic-independent:task:1"
	for _, findingID := range []string{"ADV-fixed", "ADV-persists"} {
		if _, err := repositories.RecordAdversarialFinding(t.Context(),
			RecordAdversarialFinding{
				TaskID: taskID, Attempt: 1, FindingID: findingID,
				FindingKind: "defect", FinderLineage: "swallowed-error",
				EvidenceLevel: "mechanical-rule",
				ReviewLineage: AdversarialReviewLineageIndependentCritic,
				LineageRootID: root, Where: "f", WhatRedacted: "swallows an error",
			}); err != nil {
			t.Fatalf("recording %s: %v", findingID, err)
		}
	}

	// Attempt 2's review reconciles against attempt 1's open findings: it
	// only raises ADV-persists again, so ADV-fixed is resolved by omission.
	open, err := repositories.ListOpenAdversarialFindingsBefore(t.Context(), taskID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 2 {
		t.Fatalf("open findings before attempt 2 = %d, want 2", len(open))
	}
	currentAttemptTwo := map[string]bool{"ADV-persists": true}
	for _, finding := range open {
		if currentAttemptTwo[finding.FindingID] {
			continue
		}
		if err := repositories.ResolveAdversarialFinding(
			t.Context(), taskID, finding.Attempt, finding.FindingID, 2,
		); err != nil {
			t.Fatalf("resolving %s: %v", finding.FindingID, err)
		}
	}
	if _, err := repositories.RecordAdversarialFinding(t.Context(),
		RecordAdversarialFinding{
			TaskID: taskID, Attempt: 2, FindingID: "ADV-persists",
			FindingKind: "defect", FinderLineage: "swallowed-error",
			EvidenceLevel: "mechanical-rule",
			ReviewLineage: AdversarialReviewLineageIndependentCritic,
			LineageRootID: "critic-independent:task:2",
			Where:         "f", WhatRedacted: "swallows an error",
		}); err != nil {
		t.Fatalf("re-raising ADV-persists: %v", err)
	}

	byID := map[string]AdversarialFindingRecord{}
	attemptOne, err := repositories.ListAdversarialFindings(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range attemptOne {
		byID[finding.FindingID] = finding
	}

	fixed, ok := byID["ADV-fixed"]
	if !ok {
		t.Fatal("ADV-fixed vanished instead of being resolved")
	}
	if fixed.Disposition != AdversarialFindingFixed {
		t.Errorf("ADV-fixed disposition = %q, want fixed", fixed.Disposition)
	}
	persists, ok := byID["ADV-persists"]
	if !ok {
		t.Fatal("ADV-persists vanished")
	}
	if persists.Disposition != AdversarialFindingOpen {
		t.Errorf("ADV-persists disposition (attempt 1) = %q, want open — it recurred, "+
			"it was not fixed", persists.Disposition)
	}

	attemptTwo, err := repositories.ListAdversarialFindings(t.Context(), taskID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(attemptTwo) != 1 || attemptTwo[0].FindingID != "ADV-persists" ||
		attemptTwo[0].Disposition != AdversarialFindingOpen {
		t.Fatalf("attempt 2 findings = %+v, want exactly one open ADV-persists", attemptTwo)
	}
}

// TestPIPE101_AFindingCheckedAgainstAuthorDerivedCriteriaIsRefused covers the
// lineage-independence refusal §31 requires: a finding is only durable under
// the critic's own independent lineage.
func TestPIPE101_AFindingCheckedAgainstAuthorDerivedCriteriaIsRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8320)

	_, err := repositories.RecordAdversarialFinding(t.Context(),
		RecordAdversarialFinding{
			TaskID: taskID, Attempt: 1, FindingID: "ADV-selfgraded",
			FindingKind: "defect", FinderLineage: "swallowed-error",
			EvidenceLevel: "mechanical-rule",
			ReviewLineage: AdversarialReviewLineageAuthorDerived,
			LineageRootID: "author:task:1",
			Where:         "f", WhatRedacted: "checked against the author's own contract",
		})
	if !errors.Is(err, ErrAdversarialReviewLineageNotIndependent) {
		t.Fatalf("recording an author-derived finding = %v, want ErrAdversarialReviewLineageNotIndependent", err)
	}

	// The refusal must be total: nothing was persisted.
	listed, listErr := repositories.ListAdversarialFindings(t.Context(), taskID, 1)
	if listErr != nil {
		t.Fatal(listErr)
	}
	if len(listed) != 0 {
		t.Fatalf("a refused write still persisted %d row(s)", len(listed))
	}

	// The same refusal applies to the pass a batch of findings is attributed
	// to, for the same reason: a pass recorded under a non-independent
	// lineage would let every finding under it inherit one.
	_, passErr := repositories.RecordAdversarialReviewPass(t.Context(),
		RecordAdversarialReviewPass{
			TaskID: taskID, Attempt: 1,
			ReviewLineage: AdversarialReviewLineageAuthorDerived,
			LineageRootID: "author:task:1", FindingCount: 1,
		})
	if !errors.Is(passErr, ErrAdversarialReviewLineageNotIndependent) {
		t.Fatalf("recording an author-derived pass = %v, want ErrAdversarialReviewLineageNotIndependent", passErr)
	}
}

// TestPIPE101_TheIndependentLineageIsQueryableAndDistinctFromTheAuthorLineage
// proves the independent lineage can be read back, and that it is provably
// distinct from an author-derived one: nothing can ever occupy that lineage,
// because RecordAdversarialFinding refuses to write it (proven above) and
// the migration's CHECK constraint refuses it a second time.
func TestPIPE101_TheIndependentLineageIsQueryableAndDistinctFromTheAuthorLineage(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8330)

	if _, err := repositories.RecordAdversarialFinding(t.Context(),
		RecordAdversarialFinding{
			TaskID: taskID, Attempt: 1, FindingID: "ADV-independent",
			FindingKind: "blind-spot", FinderLineage: "boundary-coverage",
			EvidenceLevel: "mechanical-rule",
			ReviewLineage: AdversarialReviewLineageIndependentCritic,
			LineageRootID: "critic-independent:task:1",
			Where:         "the test suite", WhatRedacted: "never tries the empty string",
		}); err != nil {
		t.Fatalf("recording the independent finding: %v", err)
	}

	independent, err := repositories.ListAdversarialFindingsByLineage(
		t.Context(), taskID, AdversarialReviewLineageIndependentCritic)
	if err != nil {
		t.Fatal(err)
	}
	if len(independent) != 1 || independent[0].FindingID != "ADV-independent" {
		t.Fatalf("independent-lineage query = %+v, want exactly ADV-independent", independent)
	}

	authorDerived, err := repositories.ListAdversarialFindingsByLineage(
		t.Context(), taskID, AdversarialReviewLineageAuthorDerived)
	if err != nil {
		t.Fatal(err)
	}
	if len(authorDerived) != 0 {
		t.Fatalf("author-derived lineage query returned %d row(s), want 0 — "+
			"nothing can legitimately occupy it", len(authorDerived))
	}
}

// TestPIPE098_AnAttemptWithZeroFindingsRecordsZeroRatherThanNothing proves a
// review that ran and found nothing is distinguishable from a review that
// never ran at all.
func TestPIPE098_AnAttemptWithZeroFindingsRecordsZeroRatherThanNothing(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8340)

	// Attempt 1 never had a review pass recorded: "never ran".
	_, ranAtOne, err := repositories.GetAdversarialReviewPass(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if ranAtOne {
		t.Fatal("a pass exists before any was recorded")
	}

	// Attempt 2's review ran clean: zero findings, still recorded.
	if _, err := repositories.RecordAdversarialReviewPass(t.Context(),
		RecordAdversarialReviewPass{
			TaskID: taskID, Attempt: 2,
			ReviewLineage: AdversarialReviewLineageIndependentCritic,
			LineageRootID: "critic-independent:task:2", FindingCount: 0,
		}); err != nil {
		t.Fatalf("recording a zero-finding pass: %v", err)
	}

	pass, ranAtTwo, err := repositories.GetAdversarialReviewPass(t.Context(), taskID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !ranAtTwo {
		t.Fatal("a zero-finding pass was not recorded as having run")
	}
	if pass.FindingCount != 0 {
		t.Errorf("FindingCount = %d, want 0", pass.FindingCount)
	}
	listed, err := repositories.ListAdversarialFindings(t.Context(), taskID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("a zero-finding pass has %d finding row(s)", len(listed))
	}

	// The two attempts must still read differently: one ran, one did not.
	_, stillNotRun, err := repositories.GetAdversarialReviewPass(t.Context(), taskID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if stillNotRun {
		t.Fatal("recording attempt 2's pass fabricated one for attempt 1")
	}
}

// TestPIPE098_AnUninterpretableFindingIsRefused keeps the ledger readable.
func TestPIPE098_AnUninterpretableFindingIsRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 8350)

	base := RecordAdversarialFinding{
		TaskID: taskID, Attempt: 1, FindingID: "ADV-x",
		FindingKind: "defect", FinderLineage: "swallowed-error",
		EvidenceLevel: "mechanical-rule",
		ReviewLineage: AdversarialReviewLineageIndependentCritic,
		LineageRootID: "root", Where: "f", WhatRedacted: "something is wrong",
	}
	cases := map[string]func(*RecordAdversarialFinding){
		"no finding id":    func(r *RecordAdversarialFinding) { r.FindingID = "" },
		"unknown kind":     func(r *RecordAdversarialFinding) { r.FindingKind = "invented" },
		"unknown finder":   func(r *RecordAdversarialFinding) { r.FinderLineage = "invented" },
		"unknown evidence": func(r *RecordAdversarialFinding) { r.EvidenceLevel = "invented" },
		"no lineage root":  func(r *RecordAdversarialFinding) { r.LineageRootID = "" },
		"no where":         func(r *RecordAdversarialFinding) { r.Where = "" },
		"no what":          func(r *RecordAdversarialFinding) { r.WhatRedacted = "" },
		"no attempt":       func(r *RecordAdversarialFinding) { r.Attempt = 0 },
	}
	names := make([]string, 0, len(cases))
	for name := range cases {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			cases[name](&input)
			if _, err := repositories.RecordAdversarialFinding(t.Context(), input); err == nil {
				t.Fatal("an uninterpretable finding was stored")
			}
		})
	}
}
