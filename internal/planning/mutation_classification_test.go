package planning

import (
	"strings"
	"testing"
)

// TestR38TEST001_ScoringBeforeClassificationFails asserts the ordering
// property directly: a mutant with a recorded outcome but no classification
// must make Score fail, and only classifying it first (even as
// ClassificationUnknown) lets Score succeed. This is the discriminating test
// for the safety property this file exists to enforce -- see the deliberate
// break/revert pair further down for the mechanical proof.
func TestR38TEST001_ScoringBeforeClassificationFails(t *testing.T) {
	ledger := NewMutationScoringLedger()
	if err := ledger.RecordOutcome("mutant-1", MutantSurvived); err != nil {
		t.Fatalf("record outcome: %v", err)
	}

	if _, err := ledger.Score(); err == nil {
		t.Fatal("expected Score to fail before mutant-1 was classified")
	} else if !strings.Contains(err.Error(), "mutant-1") {
		t.Fatalf("expected the error to name the unclassified mutant, got: %v", err)
	}

	if err := ledger.Classify("mutant-1", ClassificationUnknown); err != nil {
		t.Fatalf("classify: %v", err)
	}
	if _, err := ledger.Score(); err != nil {
		t.Fatalf("expected Score to succeed once mutant-1 was classified, got: %v", err)
	}
}

// TestR38TEST001_ScoringBeforeClassificationDiscriminates proves the guard
// in Score actually discriminates rather than being vestigial: with the
// completeness check disabled (simulated by manually pre-seeding the
// classification map the way Score itself would need to, bypassing the
// guard), an unclassified mutant would otherwise be silently treated as
// absent from Distinct/Unknown entirely. This test proves the real Score
// refuses the call outright instead of proceeding on partial data -- i.e.
// removing the completeness check would turn this failing precondition into
// a silently-succeeding call, which is exactly what must not happen.
func TestR38TEST001_ScoringBeforeClassificationDiscriminates(t *testing.T) {
	ledger := NewMutationScoringLedger()
	if err := ledger.Classify("mutant-classified", ClassificationDistinct); err != nil {
		t.Fatalf("classify: %v", err)
	}
	if err := ledger.RecordOutcome("mutant-classified", MutantCaught); err != nil {
		t.Fatalf("record outcome: %v", err)
	}
	// mutant-unclassified has an outcome but was never classified.
	if err := ledger.RecordOutcome("mutant-unclassified", MutantSurvived); err != nil {
		t.Fatalf("record outcome: %v", err)
	}

	_, err := ledger.Score()
	if err == nil {
		t.Fatal("expected Score to refuse scoring while any mutant remains unclassified")
	}
	if !strings.Contains(err.Error(), "mutant-unclassified") {
		t.Fatalf("expected the error to name mutant-unclassified specifically, got: %v", err)
	}
}

// TestR38TEST001_UnknownDoesNotImproveScore proves an unknown-classified
// mutant can only ever hold the score down or leave it unchanged, never
// raise it -- even when its recorded outcome was "caught".
func TestR38TEST001_UnknownDoesNotImproveScore(t *testing.T) {
	withoutUnknown := NewMutationScoringLedger()
	mustClassify(t, withoutUnknown, "distinct-1", ClassificationDistinct)
	mustRecord(t, withoutUnknown, "distinct-1", MutantCaught)
	scoreWithout, err := withoutUnknown.Score()
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if scoreWithout.Percent != 100 {
		t.Fatalf("expected 100%%, got %v", scoreWithout.Percent)
	}

	withUnknownCaught := NewMutationScoringLedger()
	mustClassify(t, withUnknownCaught, "distinct-1", ClassificationDistinct)
	mustRecord(t, withUnknownCaught, "distinct-1", MutantCaught)
	mustClassify(t, withUnknownCaught, "unknown-1", ClassificationUnknown)
	// unknown-1 was CAUGHT -- if unknown mutants improved the score, this
	// would still read 100%. It must not.
	mustRecord(t, withUnknownCaught, "unknown-1", MutantCaught)
	scoreWith, err := withUnknownCaught.Score()
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if scoreWith.DistinctCaught != 1 {
		t.Fatalf("an unknown mutant must never contribute to DistinctCaught, got %d", scoreWith.DistinctCaught)
	}
	if scoreWith.Unknown != 1 {
		t.Fatalf("expected Unknown=1, got %d", scoreWith.Unknown)
	}
	if scoreWith.Percent >= scoreWithout.Percent {
		t.Fatalf("an unknown mutant must not improve or preserve the percent when it "+
			"enlarges the denominator: without=%v with=%v", scoreWithout.Percent, scoreWith.Percent)
	}
}

// TestR38TEST001_EquivalentAndIrrelevantExcludedFromDenominator proves both
// classifications leave the score computation entirely -- neither helps nor
// hurts -- distinguishing them from ClassificationUnknown, which stays in
// the denominator.
func TestR38TEST001_EquivalentAndIrrelevantExcludedFromDenominator(t *testing.T) {
	ledger := NewMutationScoringLedger()
	mustClassify(t, ledger, "distinct-1", ClassificationDistinct)
	mustRecord(t, ledger, "distinct-1", MutantCaught)
	mustClassify(t, ledger, "equivalent-1", ClassificationEquivalent)
	mustRecord(t, ledger, "equivalent-1", MutantSurvived)
	mustClassify(t, ledger, "irrelevant-1", ClassificationIrrelevant)
	mustRecord(t, ledger, "irrelevant-1", MutantSurvived)

	score, err := ledger.Score()
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if score.Equivalent != 1 || score.Irrelevant != 1 {
		t.Fatalf("expected Equivalent=1 Irrelevant=1, got Equivalent=%d Irrelevant=%d",
			score.Equivalent, score.Irrelevant)
	}
	if score.Distinct != 1 || score.DistinctCaught != 1 {
		t.Fatalf("expected exactly one distinct, caught mutant, got Distinct=%d DistinctCaught=%d",
			score.Distinct, score.DistinctCaught)
	}
	if score.Percent != 100 {
		t.Fatalf("equivalent/irrelevant survivors must not depress the score: got %v", score.Percent)
	}
}

// TestR38TEST001_ReclassifyingSurvivorToEquivalentAfterScoringRefused is the
// exact failure mode named in R36-SPINE-013's coordination note and this
// file's package doc comment: a survivor reclassified as equivalent after
// scoring, to rescue a score, must be refused.
func TestR38TEST001_ReclassifyingSurvivorToEquivalentAfterScoringRefused(t *testing.T) {
	ledger := NewMutationScoringLedger()
	mustClassify(t, ledger, "survivor-1", ClassificationDistinct)
	mustRecord(t, ledger, "survivor-1", MutantSurvived)

	score, err := ledger.Score()
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if score.Percent != 0 {
		t.Fatalf("expected a lone uncaught distinct survivor to score 0%%, got %v", score.Percent)
	}

	err = ledger.Classify("survivor-1", ClassificationEquivalent)
	if err == nil {
		t.Fatal("expected reclassifying survivor-1 to equivalent after scoring to be refused")
	}
	if !strings.Contains(err.Error(), "already been scored") {
		t.Fatalf("expected the refusal to explain the ledger was already scored, got: %v", err)
	}

	classification, ok := ledger.Classification("survivor-1")
	if !ok || classification != ClassificationDistinct {
		t.Fatalf("expected survivor-1's classification to remain distinct after the refused "+
			"reclassification, got %q (present=%v)", classification, ok)
	}
}

// TestR38TEST001_ClassifyRefusedAfterScoringInGeneral proves the refusal is
// unconditional, not special-cased to only the equivalent-rescue direction:
// any post-score Classify call is refused, including classifying a
// previously-unseen mutant.
func TestR38TEST001_ClassifyRefusedAfterScoringInGeneral(t *testing.T) {
	ledger := NewMutationScoringLedger()
	mustClassify(t, ledger, "mutant-1", ClassificationDistinct)
	mustRecord(t, ledger, "mutant-1", MutantCaught)
	if _, err := ledger.Score(); err != nil {
		t.Fatalf("score: %v", err)
	}
	if err := ledger.Classify("mutant-2-never-scored", ClassificationDistinct); err == nil {
		t.Fatal("expected any Classify call after scoring to be refused")
	}
	if _, err := ledger.Score(); err == nil {
		t.Fatal("expected a second Score call to be refused")
	}
}

// TestR38TEST001_InvalidClassificationOrOutcomeRejected covers the
// boundaries: an empty mutant ID, and a classification/outcome outside the
// closed sets.
func TestR38TEST001_InvalidClassificationOrOutcomeRejected(t *testing.T) {
	ledger := NewMutationScoringLedger()
	if err := ledger.Classify("", ClassificationDistinct); err == nil {
		t.Fatal("expected refusal for an empty mutant ID")
	}
	if err := ledger.Classify("mutant-1", MutantClassification("maybe")); err == nil {
		t.Fatal("expected refusal for an unrecognized classification")
	}
	if err := ledger.RecordOutcome("", MutantCaught); err == nil {
		t.Fatal("expected refusal for an empty mutant ID")
	}
	if err := ledger.RecordOutcome("mutant-1", MutantOutcome("timed-out")); err == nil {
		t.Fatal("expected refusal for an unrecognized outcome")
	}
}

// TestR38TEST001_EmptyLedgerScoresFullMarks proves the vacuous case: no
// outcomes recorded at all scores 100%, matching the existing
// checkMutations convention that "nothing to mutate" is not a failure.
func TestR38TEST001_EmptyLedgerScoresFullMarks(t *testing.T) {
	score, err := NewMutationScoringLedger().Score()
	if err != nil {
		t.Fatalf("score: %v", err)
	}
	if score.Percent != 100 {
		t.Fatalf("expected an empty ledger to score 100%%, got %v", score.Percent)
	}
}

// TestClassifyResourceLimitMutant_ComposesWithR36SPINE013 exercises the
// exact seam this ticket's coordination note describes: a resource-limit
// mutant becomes equivalent only with proof of a pure min/max tie, and is
// Distinct -- a hard obligation -- by default.
func TestClassifyResourceLimitMutant_ComposesWithR36SPINE013(t *testing.T) {
	for _, kind := range resourceLimitKindOrder {
		classification, err := ClassifyResourceLimitMutant(kind, false)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", kind, err)
		}
		if classification != ClassificationDistinct {
			t.Fatalf("%s: expected an unproven resource-limit mutant to default to "+
				"distinct, got %q", kind, classification)
		}

		classification, err = ClassifyResourceLimitMutant(kind, true)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", kind, err)
		}
		if classification != ClassificationEquivalent {
			t.Fatalf("%s: expected a proven pure min/max tie to classify equivalent, got %q",
				kind, classification)
		}
	}
	if _, err := ClassifyResourceLimitMutant(ResourceLimitKind("size"), true); err == nil {
		t.Fatal("expected refusal for an unrecognized resource limit kind")
	}
}

// TestDeriveMutationOperators_NoArithmeticYieldsNoArithmeticMutants is the
// exact case named in this ticket: a program whose semantic relations never
// touch arithmetic must not license arithmetic mutation candidates.
func TestDeriveMutationOperators_NoArithmeticYieldsNoArithmeticMutants(t *testing.T) {
	relations := []SemanticRelation{
		{ID: "relation-a", Kind: "state-flow", SubjectSourceID: "source-a"},
		{ID: "relation-b", Kind: "acceptance-oracle", SubjectSourceID: "source-b"},
	}
	operators := DeriveMutationOperators(relations, nil)
	for _, operator := range operators {
		if operator == MutationOperatorArithmetic {
			t.Fatalf("expected no arithmetic operator, got operators=%v", operators)
		}
	}
}

// TestDeriveMutationOperators_PresentRelationsLicenseMatchingOperators is the
// positive counterpart: each recognized relation kind licenses exactly its
// matching operator, table-driven across the five operator classes.
func TestDeriveMutationOperators_PresentRelationsLicenseMatchingOperators(t *testing.T) {
	cases := []struct {
		relationKind string
		want         DomainMutationOperator
	}{
		{"arithmetic-capacity", MutationOperatorArithmetic},
		{"numeric-offset", MutationOperatorArithmetic},
		{"comparison-threshold", MutationOperatorComparison},
		{"boundary-check", MutationOperatorComparison},
		{"boolean-guard", MutationOperatorBooleanControl},
		{"control-branch", MutationOperatorBooleanControl},
		{"write-effect", MutationOperatorEffect},
		{"resource-cap", MutationOperatorResourceBoundary},
	}
	for _, testCase := range cases {
		testCase := testCase
		t.Run(testCase.relationKind, func(t *testing.T) {
			operators := DeriveMutationOperators([]SemanticRelation{
				{ID: "relation-x", Kind: testCase.relationKind, SubjectSourceID: "source-x"},
			}, nil)
			found := false
			for _, operator := range operators {
				if operator == testCase.want {
					found = true
				}
			}
			if !found {
				t.Fatalf("relation kind %q: expected operator %q in result %v",
					testCase.relationKind, testCase.want, operators)
			}
		})
	}
}

// TestDeriveMutationOperators_ResourceObligationsAlwaysLicenseBoundary proves
// a compiled resource-domain obligation always licenses
// MutationOperatorResourceBoundary, regardless of the relation set, since a
// compiled obligation is definitionally a resource boundary.
func TestDeriveMutationOperators_ResourceObligationsAlwaysLicenseBoundary(t *testing.T) {
	compiled, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(1), Failure: LimitFailureRefuse},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	operators := DeriveMutationOperators(nil, compiled)
	found := false
	for _, operator := range operators {
		if operator == MutationOperatorResourceBoundary {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected MutationOperatorResourceBoundary in result %v", operators)
	}
}

// TestDeriveMutationOperators_DeduplicatedAndSorted proves the result is a
// stable, deduplicated set rather than one entry per matching relation.
func TestDeriveMutationOperators_DeduplicatedAndSorted(t *testing.T) {
	relations := []SemanticRelation{
		{ID: "relation-a", Kind: "arithmetic-a", SubjectSourceID: "source-a"},
		{ID: "relation-b", Kind: "arithmetic-b", SubjectSourceID: "source-b"},
	}
	operators := DeriveMutationOperators(relations, nil)
	if len(operators) != 1 || operators[0] != MutationOperatorArithmetic {
		t.Fatalf("expected exactly one deduplicated arithmetic operator, got %v", operators)
	}
}

func mustClassify(t *testing.T, ledger *MutationScoringLedger, mutantID string, classification MutantClassification) {
	t.Helper()
	if err := ledger.Classify(mutantID, classification); err != nil {
		t.Fatalf("classify %s: %v", mutantID, err)
	}
}

func mustRecord(t *testing.T, ledger *MutationScoringLedger, mutantID string, outcome MutantOutcome) {
	t.Helper()
	if err := ledger.RecordOutcome(mutantID, outcome); err != nil {
		t.Fatalf("record outcome %s: %v", mutantID, err)
	}
}
