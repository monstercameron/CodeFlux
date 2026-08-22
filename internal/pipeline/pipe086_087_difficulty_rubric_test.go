package pipeline

import (
	"errors"
	"strings"
	"testing"
)

// TestPIPE086_NumericScoreIsRefused proves PIPE-086's central refusal: a
// bare number is never accepted as a rating, whatever its value, and the
// refusal is a distinct, matchable type rather than a generic error string a
// caller would have to string-match to act on.
func TestPIPE086_NumericScoreIsRefused(t *testing.T) {
	for _, numeric := range []string{"0", "1", "3", "7", "10", "-1", "3.5", "1e2"} {
		_, err := ParseRatedTier(numeric)
		if err == nil {
			t.Errorf("%q was accepted as a difficulty tier", numeric)
			continue
		}
		var numericErr *NumericDifficultyScoreError
		if !errors.As(err, &numericErr) {
			t.Errorf("%q was refused with %T, want *NumericDifficultyScoreError",
				numeric, err)
			continue
		}
		if numericErr.Value != numeric {
			t.Errorf("error carries value %q, want %q", numericErr.Value, numeric)
		}
	}
}

// TestPIPE086_UnknownTierNameIsRefused proves the closed set is actually
// closed: anything that is not a number and not one of the four names is
// refused too, with its own distinct type so a caller can tell "you typed a
// number" apart from "you typed something that is not a tier at all".
func TestPIPE086_UnknownTierNameIsRefused(t *testing.T) {
	for _, unknown := range []string{"moderate", "hard", "medium", "Direct", "", "  "} {
		_, err := ParseRatedTier(unknown)
		if err == nil {
			t.Errorf("%q was accepted as a difficulty tier", unknown)
			continue
		}
		var numericErr *NumericDifficultyScoreError
		if errors.As(err, &numericErr) {
			t.Errorf("%q was refused as numeric, want unknown-tier", unknown)
		}
		var unknownErr *UnknownDifficultyTierError
		if !errors.As(err, &unknownErr) {
			t.Errorf("%q was refused with %T, want *UnknownDifficultyTierError",
				unknown, err)
		}
	}
}

// TestPIPE086_KnownTierNamesAreAccepted is the discriminating counterpart to
// the two refusal tests: every name the closed set actually names must
// parse cleanly, or the refusal tests above would be vacuously true of a
// function that refuses everything.
func TestPIPE086_KnownTierNamesAreAccepted(t *testing.T) {
	for _, known := range KnownTiers() {
		got, err := ParseRatedTier(known)
		if err != nil {
			t.Errorf("%q, a real tier, was refused: %v", known, err)
		}
		if got != known {
			t.Errorf("ParseRatedTier(%q) = %q", known, got)
		}
	}
}

// TestPIPE086_EveryTierIsReachableAndCitesAContractProperty is the discrimi-
// nating counterpart to the low-bias table below: it proves all four tiers
// are actually reachable (a rubric that always returns direct would trivially
// look "biased low") and that every justification names a property of the
// CONTRACT — preconditions, postconditions, declared effects, the shape a
// postcondition builds, an invariant the contract states — never a property
// of an implementation, which does not exist yet at stage 8.
func TestPIPE086_EveryTierIsReachableAndCitesAContractProperty(t *testing.T) {
	cases := []struct {
		name  string
		props ContractProperties
		want  string
	}{
		{"no declared property at all", ContractProperties{}, TierDirect},
		{"two independent branches", ContractProperties{Branches: 2}, TierConditional},
		{"accumulates over a collection", ContractProperties{AccumulatesOverInput: true}, TierConditional},
		{"builds a runtime-only shape", ContractProperties{ShapeKnownAtRuntimeOnly: true}, TierStructural},
		{"states a non-local invariant", ContractProperties{NonLocalInvariant: "search"}, TierAlgorithmic},
	}
	seen := map[string]bool{}
	// Implementation words a stage-8 justification must never use: none of
	// them can be true yet, because stage 8 runs before any atom is built.
	implementationWords := []string{"loop", "variable", "function body", "source",
		"parsed", "compiled", "runtime error", "stack trace"}
	for _, testCase := range cases {
		tier, justification := RateDifficultyFromContract(testCase.props)
		if tier != testCase.want {
			t.Errorf("%s: rated %q, want %q", testCase.name, tier, testCase.want)
		}
		if justification == "" {
			t.Errorf("%s: no justification returned", testCase.name)
		}
		if !strings.Contains(justification, "contract") {
			t.Errorf("%s: justification %q does not cite the contract",
				testCase.name, justification)
		}
		lowered := strings.ToLower(justification)
		for _, word := range implementationWords {
			if strings.Contains(lowered, word) {
				t.Errorf("%s: justification %q cites %q, an implementation "+
					"property stage 8 cannot yet observe", testCase.name,
					justification, word)
			}
		}
		seen[tier] = true
	}
	for _, tier := range KnownTiers() {
		if !seen[tier] {
			t.Errorf("tier %q is never produced by the case table above, so "+
				"the low-bias table below cannot prove anything about it",
				tier)
		}
	}
}

// TestPIPE087_LowBiasAtEveryTierBoundary is PIPE-087's own test: for each
// pair of adjacent tiers, a contract whose properties a careless reading
// could justify at either tier rates at the LOWER one, table-driven over
// several such contracts spanning all three boundaries the closed set has.
//
// Each case is grounded directly in docs/plan.md §33 "The Rating"'s own
// tier definitions, not invented thresholds:
//
//   - Direct/Conditional: §33 says Conditional is "branches ... over input,
//     each case independent of the others" (plural). A contract naming
//     exactly one case is not yet branching — it is still the single
//     transformation §33 calls Direct with, at most, one guard around it.
//   - Conditional/Structural: §33 says Structural is "building a shape not
//     known until runtime". A flat, uniformly-typed result whose LENGTH
//     varies with the input is exactly §33's Conditional accumulation
//     case — the shape (a list) is fully named by the signature; only its
//     length is runtime-determined, which is not the topological "shape"
//     §33 means.
//   - Structural/Algorithmic: §33 names exactly four non-local-invariant
//     classes as Algorithmic evidence: search, ordering with ties,
//     concurrency, numeric stability. A contract that parses or builds a
//     deeply nested runtime shape — plainly Structural work — states NONE
//     of those four unless its postcondition actually says so, however
//     elaborate the parsing sounds.
func TestPIPE087_LowBiasAtEveryTierBoundary(t *testing.T) {
	cases := []struct {
		name          string
		naiveHighRead string
		correctLow    string
		props         ContractProperties
	}{
		{
			name:          "a contract naming exactly one case",
			naiveHighRead: TierConditional,
			correctLow:    TierDirect,
			props:         ContractProperties{Branches: 1},
		},
		{
			name:          "a contract accumulating into a variable-length flat result",
			naiveHighRead: TierStructural,
			correctLow:    TierConditional,
			props:         ContractProperties{AccumulatesOverInput: true, ShapeKnownAtRuntimeOnly: false},
		},
		{
			name:          "a contract that deeply parses a runtime shape but states no named invariant",
			naiveHighRead: TierAlgorithmic,
			correctLow:    TierStructural,
			props:         ContractProperties{ShapeKnownAtRuntimeOnly: true, NonLocalInvariant: ""},
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got, justification := RateDifficultyFromContract(testCase.props)
			if got != testCase.correctLow {
				t.Fatalf("rated %q, want the lower tier %q (the naive high "+
					"reading would have been %q); justification: %q",
					got, testCase.correctLow, testCase.naiveHighRead, justification)
			}
			if got == testCase.naiveHighRead {
				t.Fatalf("the low-biased and naive-high tiers are the same "+
					"(%q); this case proves nothing about bias", got)
			}
			if justification == "" {
				t.Fatal("no justification returned for the lower tier")
			}
		})
	}
}

// TestPIPE087_UnambiguousHardEvidenceStillWinsProves the bias is at
// boundaries only, not a blanket downgrade: when a contract states genuinely
// unambiguous evidence for the harder tier alongside a weaker signal, the
// harder tier still wins. A rubric that always took the lower tier whenever
// ANY weaker signal was also present would not be biased low, it would be
// broken — PIPE-087 asks for the lower tier only where two tiers BOTH fit,
// not wherever a lesser property happens to also be true.
func TestPIPE087_UnambiguousHardEvidenceStillWins(t *testing.T) {
	tier, justification := RateDifficultyFromContract(ContractProperties{
		Branches:          3,
		NonLocalInvariant: "ordering-with-ties",
	})
	if tier != TierAlgorithmic {
		t.Fatalf("rated %q, want algorithmic: a stated non-local invariant is "+
			"unambiguous evidence regardless of how many branches also exist; "+
			"justification: %q", tier, justification)
	}

	tier, justification = RateDifficultyFromContract(ContractProperties{
		Branches:                1,
		ShapeKnownAtRuntimeOnly: true,
	})
	if tier != TierStructural {
		t.Fatalf("rated %q, want structural: a runtime-only shape is "+
			"unambiguous Structural evidence regardless of the single case "+
			"also present; justification: %q", tier, justification)
	}
}
