package planning

import (
	"fmt"
	"sort"
	"strings"
	"testing"
)

// knownDomainMutationOperators is every operator DeriveMutationOperators can
// ever return, per mutation_classification.go's five constants. The fuzz and
// adversarial tests below use it to assert DeriveMutationOperators never
// invents a sixth.
var knownDomainMutationOperators = map[DomainMutationOperator]bool{
	MutationOperatorArithmetic:       true,
	MutationOperatorComparison:       true,
	MutationOperatorBooleanControl:   true,
	MutationOperatorEffect:           true,
	MutationOperatorResourceBoundary: true,
}

// assertWellFormedOperatorSet is the shared invariant every fuzz and
// adversarial case below checks: no duplicates, ascending order, and every
// element drawn from the five recognized operators. This is exactly the
// structural contract DeriveMutationOperators's own doc comment promises
// ("The result is sorted and deduplicated"), asserted mechanically instead
// of by inspection.
func assertWellFormedOperatorSet(t *testing.T, operators []DomainMutationOperator) {
	t.Helper()
	if !sort.SliceIsSorted(operators, func(i, j int) bool { return operators[i] < operators[j] }) {
		t.Fatalf("operators not sorted: %v", operators)
	}
	seen := map[DomainMutationOperator]bool{}
	for _, operator := range operators {
		if seen[operator] {
			t.Fatalf("duplicate operator %q in %v", operator, operators)
		}
		seen[operator] = true
		if !knownDomainMutationOperators[operator] {
			t.Fatalf("unrecognized operator %q in %v", operator, operators)
		}
	}
}

// FuzzDeriveMutationOperators is R38-TEST-002's semantic fuzz invariant: for
// any relation Kind string the fuzzer can produce, DeriveMutationOperators
// must never panic and must always return a well-formed operator set (see
// assertWellFormedOperatorSet), and must always add
// MutationOperatorResourceBoundary when a resource-domain obligation is
// present, regardless of what the fuzzed Kind string says.
func FuzzDeriveMutationOperators(f *testing.F) {
	seeds := []string{
		"", "arithmetic", "ARITHMETIC", "boundary-check", "boolean_control",
		"resource-cardinality-limit", "\x00control\x00", "effect", "unrecognized-kind",
		strings.Repeat("boundary", 200),
	}
	for _, seed := range seeds {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, kind string) {
		relations := []SemanticRelation{{ID: "relation-1", Kind: kind}}

		withoutObligations := DeriveMutationOperators(relations, nil)
		assertWellFormedOperatorSet(t, withoutObligations)

		withObligation := DeriveMutationOperators(relations, []ResourceDomainObligation{{}})
		assertWellFormedOperatorSet(t, withObligation)
		found := false
		for _, operator := range withObligation {
			if operator == MutationOperatorResourceBoundary {
				found = true
			}
		}
		if !found {
			t.Fatalf("a non-empty resource obligation slice did not add resource-boundary for kind %q", kind)
		}

		// Calling twice with the same input must produce the same result:
		// DeriveMutationOperators's map-then-sort implementation must not
		// leak nondeterministic map iteration order into its output.
		again := DeriveMutationOperators(relations, nil)
		if !equalOperatorSlices(withoutObligations, again) {
			t.Fatalf("DeriveMutationOperators is nondeterministic for kind %q: %v vs %v",
				kind, withoutObligations, again)
		}
	})
}

func equalOperatorSlices(a, b []DomainMutationOperator) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------
// Metamorphic properties.
// ---------------------------------------------------------------------

// TestR38TEST002_MetamorphicPermutationInvarianceOfDerivedOperators is the
// first metamorphic property: DeriveMutationOperators reads relations as a
// set, not a sequence, so permuting the input relations must never change
// the (already-sorted) output.
func TestR38TEST002_MetamorphicPermutationInvarianceOfDerivedOperators(t *testing.T) {
	relations := []SemanticRelation{
		{ID: "r1", Kind: "arithmetic-sum"},
		{ID: "r2", Kind: "boolean-branch"},
		{ID: "r3", Kind: "effect-write"},
		{ID: "r4", Kind: "capacity-check"},
	}
	original := DeriveMutationOperators(relations, nil)

	reversed := make([]SemanticRelation, len(relations))
	for i, relation := range relations {
		reversed[len(relations)-1-i] = relation
	}
	permuted := []SemanticRelation{relations[2], relations[0], relations[3], relations[1]}

	for name, transformed := range map[string][]SemanticRelation{
		"reversed": reversed, "permuted": permuted,
	} {
		result := DeriveMutationOperators(transformed, nil)
		if !equalOperatorSlices(original, result) {
			t.Fatalf("%s relation order changed the derived operator set: %v vs %v", name, original, result)
		}
	}
}

// TestR38TEST002_MetamorphicSupersetRelationsNeverShrinkOperators is the
// second metamorphic property: adding relations to an existing set can only
// grow (or leave unchanged) the derived operator set, never shrink it --
// DeriveMutationOperators has no notion of one relation cancelling another.
func TestR38TEST002_MetamorphicSupersetRelationsNeverShrinkOperators(t *testing.T) {
	base := []SemanticRelation{{ID: "r1", Kind: "comparison-threshold"}}
	extended := append(append([]SemanticRelation{}, base...),
		SemanticRelation{ID: "r2", Kind: "arithmetic-count"},
		SemanticRelation{ID: "r3", Kind: "unrelated-noise-kind"},
	)

	baseOperators := DeriveMutationOperators(base, nil)
	extendedOperators := DeriveMutationOperators(extended, nil)

	baseSet := map[DomainMutationOperator]bool{}
	for _, operator := range baseOperators {
		baseSet[operator] = true
	}
	for operator := range baseSet {
		found := false
		for _, candidate := range extendedOperators {
			if candidate == operator {
				found = true
			}
		}
		if !found {
			t.Fatalf("operator %q present for the base relation set disappeared after only adding relations: base=%v extended=%v",
				operator, baseOperators, extendedOperators)
		}
	}
	if len(extendedOperators) < len(baseOperators) {
		t.Fatalf("extended relation set produced fewer operators than its base subset: base=%v extended=%v",
			baseOperators, extendedOperators)
	}
}

// TestR38TEST002_MetamorphicEquivalentAndIrrelevantMutantsNeverMovePercent
// is the third metamorphic property, this one over MutationScoringLedger
// rather than DeriveMutationOperators: adding any number of additional
// mutants classified Equivalent or Irrelevant -- regardless of their
// recorded outcome -- must never change Score().Percent, because
// MutationScore's own field documentation states both classifications are
// "excluded from both the numerator and the denominator entirely".
func TestR38TEST002_MetamorphicEquivalentAndIrrelevantMutantsNeverMovePercent(t *testing.T) {
	buildBaseLedger := func() *MutationScoringLedger {
		ledger := NewMutationScoringLedger()
		mustClassifyAndRecord(t, ledger, "distinct-caught", ClassificationDistinct, MutantCaught)
		mustClassifyAndRecord(t, ledger, "distinct-survived", ClassificationDistinct, MutantSurvived)
		mustClassifyAndRecord(t, ledger, "unknown-1", ClassificationUnknown, MutantSurvived)
		return ledger
	}

	baseline := buildBaseLedger()
	baseScore, err := baseline.Score()
	if err != nil {
		t.Fatalf("baseline score: %v", err)
	}

	extended := buildBaseLedger()
	mustClassifyAndRecord(t, extended, "equivalent-1", ClassificationEquivalent, MutantCaught)
	mustClassifyAndRecord(t, extended, "equivalent-2", ClassificationEquivalent, MutantSurvived)
	mustClassifyAndRecord(t, extended, "irrelevant-1", ClassificationIrrelevant, MutantCaught)
	mustClassifyAndRecord(t, extended, "irrelevant-2", ClassificationIrrelevant, MutantSurvived)
	extendedScore, err := extended.Score()
	if err != nil {
		t.Fatalf("extended score: %v", err)
	}

	if baseScore.Percent != extendedScore.Percent {
		t.Fatalf("adding only equivalent/irrelevant mutants moved Percent: %v -> %v", baseScore, extendedScore)
	}
	if baseScore.Distinct != extendedScore.Distinct || baseScore.DistinctCaught != extendedScore.DistinctCaught ||
		baseScore.Unknown != extendedScore.Unknown {
		t.Fatalf("adding only equivalent/irrelevant mutants changed a scored tally: %+v -> %+v", baseScore, extendedScore)
	}
	if extendedScore.Equivalent != 2 || extendedScore.Irrelevant != 2 {
		t.Fatalf("extended ledger did not retain its equivalent/irrelevant tallies: %+v", extendedScore)
	}
}

func mustClassifyAndRecord(t *testing.T, ledger *MutationScoringLedger, id string, classification MutantClassification, outcome MutantOutcome) {
	t.Helper()
	if err := ledger.Classify(id, classification); err != nil {
		t.Fatalf("classify %q: %v", id, err)
	}
	if err := ledger.RecordOutcome(id, outcome); err != nil {
		t.Fatalf("record outcome %q: %v", id, err)
	}
}

// ---------------------------------------------------------------------
// Bounded independent reference oracle.
// ---------------------------------------------------------------------

// TestR38TEST002_ReferenceOracleAgreesWithLedgerAcrossBoundedInputs checks
// ReferenceMutationScorePercent against MutationScoringLedger.Score across
// every combination of small tallies, proving the two independent
// implementations agree rather than merely both compiling.
func TestR38TEST002_ReferenceOracleAgreesWithLedgerAcrossBoundedInputs(t *testing.T) {
	for distinctTotal := 0; distinctTotal <= 5; distinctTotal++ {
		for distinctCaught := 0; distinctCaught <= distinctTotal; distinctCaught++ {
			for unknown := 0; unknown <= 5; unknown++ {
				ledger := NewMutationScoringLedger()
				for i := 0; i < distinctCaught; i++ {
					id := caseID("caught", i)
					mustClassifyAndRecord(t, ledger, id, ClassificationDistinct, MutantCaught)
				}
				for i := distinctCaught; i < distinctTotal; i++ {
					id := caseID("survived", i)
					mustClassifyAndRecord(t, ledger, id, ClassificationDistinct, MutantSurvived)
				}
				for i := 0; i < unknown; i++ {
					id := caseID("unknown", i)
					mustClassifyAndRecord(t, ledger, id, ClassificationUnknown, MutantSurvived)
				}
				score, err := ledger.Score()
				if err != nil {
					t.Fatalf("ledger score (caught=%d total=%d unknown=%d): %v",
						distinctCaught, distinctTotal, unknown, err)
				}
				reference, err := ReferenceMutationScorePercent(distinctCaught, distinctTotal, unknown)
				if err != nil {
					t.Fatalf("reference oracle (caught=%d total=%d unknown=%d): %v",
						distinctCaught, distinctTotal, unknown, err)
				}
				if score.Percent != reference {
					t.Fatalf("ledger and reference oracle disagree (caught=%d total=%d unknown=%d): ledger=%v reference=%v",
						distinctCaught, distinctTotal, unknown, score.Percent, reference)
				}
			}
		}
	}
}

func caseID(prefix string, index int) string {
	return prefix + "-" + string(rune('a'+index))
}

// TestR38TEST002_ReferenceOracleRejectsAboveItsBound proves the oracle is
// actually bounded rather than merely documented as such, and that the
// bound is a value a test (or any caller) can name --
// ReferenceMutationScoreMaxTotal -- rather than one it has to discover by
// trial.
func TestR38TEST002_ReferenceOracleRejectsAboveItsBound(t *testing.T) {
	if _, err := ReferenceMutationScorePercent(0, ReferenceMutationScoreMaxTotal, 0); err != nil {
		t.Fatalf("input exactly at the bound was refused: %v", err)
	}
	_, err := ReferenceMutationScorePercent(0, ReferenceMutationScoreMaxTotal+1, 0)
	if err == nil {
		t.Fatal("expected the reference oracle to refuse input one over its bound")
	}
	if !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("unexpected error for over-bound input: %v", err)
	}
}

// TestR38TEST002_ReferenceOracleRejectsInvalidTallies confirms the oracle
// refuses nonsensical inputs (a negative count, or more caught than total)
// rather than computing a meaningless percentage from them.
func TestR38TEST002_ReferenceOracleRejectsInvalidTallies(t *testing.T) {
	cases := []struct {
		name                                   string
		distinctCaught, distinctTotal, unknown int
	}{
		{"negative caught", -1, 0, 0},
		{"negative total", 0, -1, 0},
		{"negative unknown", 0, 0, -1},
		{"caught exceeds total", 3, 2, 0},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := ReferenceMutationScorePercent(
				testCase.distinctCaught, testCase.distinctTotal, testCase.unknown); err == nil {
				t.Fatalf("expected %s to be refused", testCase.name)
			}
		})
	}
}

// ---------------------------------------------------------------------
// Graph-specific adversarial cases.
// ---------------------------------------------------------------------

// TestR38TEST002_AdversarialRelationKindsNeverPanicOrMisclassify feeds
// DeriveMutationOperators the kind of SemanticRelation.Kind strings a
// hostile or malformed planning graph could actually carry: embedded NUL
// bytes, unicode, extreme length, and empty/whitespace-only kinds. None of
// these may panic, and each must still produce a well-formed operator set.
func TestR38TEST002_AdversarialRelationKindsNeverPanicOrMisclassify(t *testing.T) {
	adversarialKinds := []string{
		"",
		"   ",
		"\x00",
		"control\x00arithmetic",
		strings.Repeat("a", 100_000),
		"控制流程", // "control flow" in Chinese: outside the ASCII keyword set entirely
		"CoNtRoL",
		"ARITHMETIC-COMPARISON-BOOLEAN-EFFECT-RESOURCE-ALL-AT-ONCE",
		"decontrolled", // contains "control" as a substring of an unrelated word
	}
	for _, kind := range adversarialKinds {
		t.Run(fmt.Sprintf("kind-len-%d", len(kind)), func(t *testing.T) {
			relations := []SemanticRelation{{ID: "adversarial", Kind: kind}}
			operators := DeriveMutationOperators(relations, nil)
			assertWellFormedOperatorSet(t, operators)
		})
	}
}

// TestR38TEST002_AdversarialDuplicateAndBulkRelationsStayWellFormed proves
// a graph carrying many duplicate or bulk-generated relations -- a
// plausible product of a hostile or buggy upstream compiler stage -- still
// derives a well-formed, bounded operator set (at most five operators,
// however many thousand relations produced them) rather than growing
// unbounded output or panicking on the volume.
func TestR38TEST002_AdversarialDuplicateAndBulkRelationsStayWellFormed(t *testing.T) {
	const bulkRelationCount = 5_000
	relations := make([]SemanticRelation, 0, bulkRelationCount)
	kinds := []string{"arithmetic", "comparison", "boolean-control", "effect", "resource-limit"}
	for i := 0; i < bulkRelationCount; i++ {
		relations = append(relations, SemanticRelation{
			ID:   caseID("bulk", i%26),
			Kind: kinds[i%len(kinds)],
		})
	}
	operators := DeriveMutationOperators(relations, nil)
	assertWellFormedOperatorSet(t, operators)
	if len(operators) != len(knownDomainMutationOperators) {
		t.Fatalf("bulk relations covering every keyword category derived %d operators, want all %d",
			len(operators), len(knownDomainMutationOperators))
	}
}

// TestR38TEST002_AdversarialResourceObligationsWithoutMatchingKeywords
// confirms resource-domain obligations add MutationOperatorResourceBoundary
// on their own authority, independent of whether any relation's Kind
// mentions a resource keyword at all -- a graph could plausibly compile a
// resource obligation from a source node whose relation kinds were never
// tagged with a matching keyword, and the operator must still appear.
func TestR38TEST002_AdversarialResourceObligationsWithoutMatchingKeywords(t *testing.T) {
	relations := []SemanticRelation{{ID: "r1", Kind: "unrelated-effect-write"}}
	obligations := []ResourceDomainObligation{{}, {}, {}}
	operators := DeriveMutationOperators(relations, obligations)
	assertWellFormedOperatorSet(t, operators)
	hasResourceBoundary := false
	for _, operator := range operators {
		if operator == MutationOperatorResourceBoundary {
			hasResourceBoundary = true
		}
	}
	if !hasResourceBoundary {
		t.Fatalf("resource obligations present without a matching keyword still failed to derive resource-boundary: %v", operators)
	}
}
