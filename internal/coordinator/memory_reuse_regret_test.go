package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/storage"
)

// MEM-036, coordinator half. classifyReuseRegret's output has to reach
// memory_reuse_regrets in a typed form, or the rollup measures an empty table
// and reports "unanswered" forever while the classifications are recomputed on
// every run and thrown away.
//
// The DB write itself is covered by internal/storage's tests against a real
// SQLite fixture. What is tested here is the mapping, which is where the one
// judgement lives.

func TestReuseRegretsFromEvidence_MapsBothClassifications(t *testing.T) {
	regrets := reuseRegretsFromEvidence(map[string]any{
		"reuse_regrets": map[string]string{
			"addValues": "recall-miss",
			"readArgs":  "registry-gap",
		},
	})
	if len(regrets) != 2 {
		t.Fatalf("regrets = %#v, want both classifications mapped", regrets)
	}
	if regrets["addValues"] != storage.ReuseRegretRecallMiss {
		t.Fatalf("addValues = %q, want recall-miss", regrets["addValues"])
	}
	if regrets["readArgs"] != storage.ReuseRegretRegistryGap {
		t.Fatalf("readArgs = %q, want registry-gap", regrets["readArgs"])
	}
}

// TestReuseRegretsFromEvidence_DropsRatherThanCoerces is the judgement worth
// pinning. An unrecognised classification is dropped; coercing it into one of
// the two declared values would put a guess into the measurement that exists to
// decide whether the search surface or capture is the defect.
func TestReuseRegretsFromEvidence_DropsRatherThanCoerces(t *testing.T) {
	regrets := reuseRegretsFromEvidence(map[string]any{
		"reuse_regrets": map[string]string{
			"good":      "recall-miss",
			"unknown":   "something-else",
			"":          "registry-gap",
			"alsoKnown": "registry-gap",
		},
	})
	if len(regrets) != 2 {
		t.Fatalf("regrets = %#v, want only the two recognised, named entries", regrets)
	}
	if _, present := regrets["unknown"]; present {
		t.Fatal("an unrecognised classification was coerced into a declared one")
	}
	if _, present := regrets[""]; present {
		t.Fatal("an unnamed declaration was recorded")
	}
}

// TestReuseRegretsFromEvidence_AbsentOrEmptyIsNil: a run that reused everything
// it needed has no regrets, and every shape of "nothing to record" must produce
// nothing rather than an empty write.
func TestReuseRegretsFromEvidence_AbsentOrEmptyIsNil(t *testing.T) {
	for name, evidence := range map[string]map[string]any{
		"nil evidence":       nil,
		"no key":             {},
		"empty map":          {"reuse_regrets": map[string]string{}},
		"wrong type":         {"reuse_regrets": "not-a-map"},
		"all unrecognised":   {"reuse_regrets": map[string]string{"fn": "???"}},
		"typed but unusable": {"reuse_regrets": map[string]any{"fn": "recall-miss"}},
	} {
		if regrets := reuseRegretsFromEvidence(evidence); regrets != nil {
			t.Fatalf("%s: regrets = %#v, want nil", name, regrets)
		}
	}
}
