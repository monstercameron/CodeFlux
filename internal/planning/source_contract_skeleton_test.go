package planning

import (
	"errors"
	"sort"
	"testing"
)

// r38spine002FixtureSemantics adds two SemanticEffect entries to the shared
// PIPE-139cr fixture graph: one grounded by "rel-boundary" (via
// SubjectSourceID "s1") and one that grounds nothing in the fixture (its
// SourceID/TargetID match no relation source), so a test can distinguish
// "grounded effect included" from "ungrounded effect excluded".
func r38spine002FixtureSemantics() ProgramSemanticsSpecification {
	return ProgramSemanticsSpecification{
		SchemaVersion: 1,
		Effects: []SemanticEffect{
			{ID: "eff-grounded", Kind: "storage-write", TargetID: "s1", SourceID: "s1"},
			{ID: "eff-ungrounded", Kind: "network-call", TargetID: "s-elsewhere", SourceID: "s-elsewhere"},
		},
	}
}

func TestR38SPINE002_SkeletonCarriesObligationsFromReviewedFrontier(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	skeletons, err := GenerateSourceContractSkeletons(graph, r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(skeletons) != 1 {
		t.Fatalf("expected exactly one skeleton from the fixture's single traced rule/behavior pair, got %d", len(skeletons))
	}
	skeleton := skeletons[0]

	if skeleton.BusinessRuleID != "o-rule-1" || skeleton.BehaviorNodeID != "n-behavior" {
		t.Fatalf("skeleton did not round-trip to its originating rule/behavior: %+v", skeleton)
	}
	if len(skeleton.UnitIDs) != 1 || skeleton.UnitIDs[0] != "unit-1" {
		t.Fatalf("expected the fixture's sole unit-1 to be named, got %v", skeleton.UnitIDs)
	}

	// Signature: one element per grounding relation (three in the fixture),
	// each carrying a LeafID round-trip back to the relation it names.
	if len(skeleton.Signature) != 3 {
		t.Fatalf("expected three signature elements (one per grounding relation), got %d: %+v",
			len(skeleton.Signature), skeleton.Signature)
	}
	wantRelations := map[string]bool{"rel-boundary": true, "rel-arith": true, "rel-state": true}
	for _, element := range skeleton.Signature {
		if !wantRelations[element.ID] || element.LeafID != element.ID {
			t.Fatalf("signature element %+v does not round-trip to a fixture relation", element)
		}
	}

	// Effects: only the grounded effect is carried, not the ungrounded one.
	if len(skeleton.Effects) != 1 || skeleton.Effects[0].ID != "eff-grounded" {
		t.Fatalf("expected exactly the grounded effect, got %+v", skeleton.Effects)
	}

	// Failure cases: every relation licenses a LeafFailurePath leaf, and
	// "rel-boundary" additionally licenses a LeafEdgeCase leaf via its
	// "boundary" keyword (see pipe139crFixtureGraph's own doc comment).
	if len(skeleton.FailureCases) < 4 {
		t.Fatalf("expected at least four failure-case elements (3 failure-path + 1 edge-case), got %d: %+v",
			len(skeleton.FailureCases), skeleton.FailureCases)
	}
	for _, element := range skeleton.FailureCases {
		if element.LeafID == "" {
			t.Fatalf("failure case %+v carries no leaf round-trip", element)
		}
	}

	// Resource limits: the fixture declares one for "n-behavior".
	if len(skeleton.ResourceLimits) != 1 || skeleton.ResourceLimits[0].LeafID == "" {
		t.Fatalf("expected exactly one resource-limit element with a leaf round-trip, got %+v", skeleton.ResourceLimits)
	}

	if err := ValidateSourceContractSkeleton(skeleton); err != nil {
		t.Fatalf("a fully populated skeleton must validate, got: %v", err)
	}
}

func TestR38SPINE002_SkeletonWithNoGroundedEffectOrDeclaredLimitCarriesExplicitNone(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	// No semantic effects at all, and no resource-limit declaration for
	// "n-behavior" -- both categories must still be non-empty, carrying an
	// explicit "None" element rather than being silently absent.
	skeletons, err := GenerateSourceContractSkeletons(graph, ProgramSemanticsSpecification{SchemaVersion: 1}, LeafDeclarations{})
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(skeletons) != 1 {
		t.Fatalf("expected one skeleton, got %d", len(skeletons))
	}
	skeleton := skeletons[0]
	if len(skeleton.Effects) != 1 || skeleton.Effects[0].LeafID != "" || skeleton.Effects[0].Statement == "" {
		t.Fatalf("expected exactly one explicit None effects element, got %+v", skeleton.Effects)
	}
	if len(skeleton.ResourceLimits) != 1 || skeleton.ResourceLimits[0].LeafID != "" || skeleton.ResourceLimits[0].Statement == "" {
		t.Fatalf("expected exactly one explicit None resource-limit element, got %+v", skeleton.ResourceLimits)
	}
	if err := ValidateSourceContractSkeleton(skeleton); err != nil {
		t.Fatalf("a skeleton whose empty categories carry an explicit None must still validate, got: %v", err)
	}
}

func TestR38SPINE002_GeneratingAfterConstructionIsRefused(t *testing.T) {
	// PROVE DISCRIMINATION: the same fixture graph, once without and once
	// with an accepted execution node, must behave oppositely.
	before, err := GenerateSourceContractSkeletons(pipe139crFixtureGraph(false), r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil || len(before) == 0 {
		t.Fatalf("expected the pre-construction graph to generate skeletons, got %d skeletons, err=%v", len(before), err)
	}

	_, err = GenerateSourceContractSkeletons(pipe139crFixtureGraph(true), r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if !errors.Is(err, ErrSkeletonAfterConstruction) {
		t.Fatalf("expected ErrSkeletonAfterConstruction once an accepted execution node exists, got %v", err)
	}
}

func TestR38SPINE002_ValidateRefusesEachMissingCategory(t *testing.T) {
	complete := SourceContractSkeleton{
		ID: "skeleton:abc", BusinessRuleID: "rule-1", BehaviorNodeID: "node-1",
		UnitIDs:        []string{"unit-1"},
		Signature:      []SkeletonElement{{ID: "r1", Statement: "s"}},
		Effects:        []SkeletonElement{{Statement: "None: nothing grounded."}},
		FailureCases:   []SkeletonElement{{ID: "f1", Statement: "s"}},
		ResourceLimits: []SkeletonElement{{Statement: "None: no limit declared."}},
	}
	if err := ValidateSourceContractSkeleton(complete); err != nil {
		t.Fatalf("the complete fixture must validate, got: %v", err)
	}

	cases := []struct {
		name    string
		mutate  func(SourceContractSkeleton) SourceContractSkeleton
		wantCat string
	}{
		{"no id", func(s SourceContractSkeleton) SourceContractSkeleton { s.ID = ""; return s }, "identity"},
		{"no rule", func(s SourceContractSkeleton) SourceContractSkeleton { s.BusinessRuleID = ""; return s }, "provenance"},
		{"no units", func(s SourceContractSkeleton) SourceContractSkeleton { s.UnitIDs = nil; return s }, "units"},
		{"empty signature", func(s SourceContractSkeleton) SourceContractSkeleton { s.Signature = nil; return s }, "signature"},
		{"empty effects", func(s SourceContractSkeleton) SourceContractSkeleton { s.Effects = nil; return s }, "effects"},
		{"empty failure cases", func(s SourceContractSkeleton) SourceContractSkeleton { s.FailureCases = nil; return s }, "failure cases"},
		{"empty resource limits", func(s SourceContractSkeleton) SourceContractSkeleton { s.ResourceLimits = nil; return s }, "resource limits"},
		{"blank statement", func(s SourceContractSkeleton) SourceContractSkeleton {
			s.Signature = []SkeletonElement{{ID: "r1", Statement: "  "}}
			return s
		}, "signature"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			mutated := testCase.mutate(complete)
			err := ValidateSourceContractSkeleton(mutated)
			var incomplete *SkeletonIncompleteError
			if !errors.As(err, &incomplete) {
				t.Fatalf("expected a SkeletonIncompleteError, got %v", err)
			}
			if incomplete.Category != testCase.wantCat {
				t.Fatalf("expected category %q, got %q (%v)", testCase.wantCat, incomplete.Category, err)
			}
		})
	}
}

// r38spine002FixtureEvidence builds ImplementedContractEvidence that exactly
// satisfies the fixture skeleton derived from pipe139crFixtureGraph +
// r38spine002FixtureSemantics + pipe139crFixtureDeclarations.
func r38spine002FixtureEvidence(skeleton SourceContractSkeleton) ImplementedContractEvidence {
	evidence := ImplementedContractEvidence{
		UnitIDs:             append([]string(nil), skeleton.UnitIDs...),
		RealizedRelationIDs: nil,
		Effects:             nil,
		Pure:                false,
	}
	for _, element := range skeleton.Signature {
		evidence.RealizedRelationIDs = append(evidence.RealizedRelationIDs, element.LeafID)
	}
	for _, element := range skeleton.Effects {
		if element.LeafID != "" {
			evidence.Effects = append(evidence.Effects, element.LeafID)
		}
	}
	for _, element := range skeleton.FailureCases {
		if element.LeafID != "" {
			evidence.AcknowledgedFailureLeafIDs = append(evidence.AcknowledgedFailureLeafIDs, element.LeafID)
		}
	}
	for _, element := range skeleton.ResourceLimits {
		if element.LeafID != "" {
			evidence.AcknowledgedResourceLeafIDs = append(evidence.AcknowledgedResourceLeafIDs, element.LeafID)
		}
	}
	return evidence
}

func TestR38SPINE002_FilledImplementationCheckedAgainstSkeleton(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	skeletons, err := GenerateSourceContractSkeletons(graph, r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil || len(skeletons) != 1 {
		t.Fatalf("generate: %v (%d skeletons)", err, len(skeletons))
	}
	skeleton := skeletons[0]
	evidence := r38spine002FixtureEvidence(skeleton)

	if err := CheckImplementationAgainstSkeleton(skeleton, evidence); err != nil {
		t.Fatalf("a fully realized implementation must be accepted, got: %v", err)
	}
}

func TestR38SPINE002_DivergentImplementationIsCaught(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	skeletons, err := GenerateSourceContractSkeletons(graph, r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil || len(skeletons) != 1 {
		t.Fatalf("generate: %v (%d skeletons)", err, len(skeletons))
	}
	skeleton := skeletons[0]

	cases := []struct {
		name   string
		mutate func(ImplementedContractEvidence) ImplementedContractEvidence
	}{
		{"missing realizing unit", func(e ImplementedContractEvidence) ImplementedContractEvidence {
			e.UnitIDs = nil
			return e
		}},
		{"missing realized relation", func(e ImplementedContractEvidence) ImplementedContractEvidence {
			e.RealizedRelationIDs = e.RealizedRelationIDs[1:]
			return e
		}},
		{"unacknowledged effect", func(e ImplementedContractEvidence) ImplementedContractEvidence {
			e.Effects = nil
			e.Pure = true
			return e
		}},
		{"unacknowledged failure case", func(e ImplementedContractEvidence) ImplementedContractEvidence {
			e.AcknowledgedFailureLeafIDs = nil
			return e
		}},
		{"unacknowledged resource limit", func(e ImplementedContractEvidence) ImplementedContractEvidence {
			e.AcknowledgedResourceLeafIDs = nil
			return e
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			evidence := testCase.mutate(r38spine002FixtureEvidence(skeleton))
			err := CheckImplementationAgainstSkeleton(skeleton, evidence)
			var divergence *SkeletonDivergenceError
			if !errors.As(err, &divergence) {
				t.Fatalf("expected a SkeletonDivergenceError for %s, got %v", testCase.name, err)
			}
		})
	}
}

func TestR38SPINE002_NoneEffectsSkeletonRefusesAnyImplementedEffect(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	skeletons, err := GenerateSourceContractSkeletons(graph, ProgramSemanticsSpecification{SchemaVersion: 1}, pipe139crFixtureDeclarations())
	if err != nil || len(skeletons) != 1 {
		t.Fatalf("generate: %v (%d skeletons)", err, len(skeletons))
	}
	skeleton := skeletons[0]
	if len(skeleton.Effects) != 1 || skeleton.Effects[0].LeafID != "" {
		t.Fatalf("expected the None-effects fixture, got %+v", skeleton.Effects)
	}
	evidence := r38spine002FixtureEvidence(skeleton)
	evidence.Effects = []string{"unexpected-effect"}
	evidence.Pure = false

	err = CheckImplementationAgainstSkeleton(skeleton, evidence)
	var divergence *SkeletonDivergenceError
	if !errors.As(err, &divergence) {
		t.Fatalf("expected a SkeletonDivergenceError when the skeleton declares no effect but the implementation reports one, got %v", err)
	}
}

func TestR38SPINE002_SkeletonOrderIsDeterministic(t *testing.T) {
	graph := pipe139crFixtureGraph(false)
	first, err := GenerateSourceContractSkeletons(graph, r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	second, err := GenerateSourceContractSkeletons(graph, r38spine002FixtureSemantics(), pipe139crFixtureDeclarations())
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("two derivations over identical input disagreed on count: %d vs %d", len(first), len(second))
	}
	for index := range first {
		if first[index].ID != second[index].ID {
			t.Fatalf("skeleton ID is not stable across identical derivations: %q vs %q", first[index].ID, second[index].ID)
		}
	}
	if !sort.IsSorted(sort.StringSlice(func() []string {
		ids := make([]string, len(first))
		for index, skeleton := range first {
			ids[index] = skeleton.BusinessRuleID + "|" + skeleton.BehaviorNodeID
		}
		return ids
	}())) {
		t.Fatalf("skeletons are not sorted by (rule, node)")
	}
}
