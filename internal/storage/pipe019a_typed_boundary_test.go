package storage

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// PIPE-019a's diagnosis (recorded in TODOS.md) found two things: (1) a
// three-way disagreement between independent computations of
// AnalyzeTaskRequirement over the same body, closed by normalizing once
// inside AnalyzeTaskRequirement itself (see pipe019a_repro_test.go in
// internal/coordinator, which proves the full-run and storage-layer
// consequences of that fix); and (2) that AnalyzeTaskRequirement's own
// refusal was silent at its only caller, surfacing several stages later as
// an opaque plan-store constraint error instead of at the point the analysis
// actually failed.
//
// This file covers what that diagnosis left unverified at the storage
// layer directly: that AnalyzeTaskRequirement's refusal is now a typed
// error any caller can recognise with errors.Is right where it occurs
// (the "analysis boundary"), and that trimming is a true no-op on the
// derived analysis -- the same downstream key (the JSON-marshaled analysis
// RecordTaskRequirement compares byte-for-byte, and hashes into
// ContentSHA256) is produced whether the caller trims first or not.

// TestPIPE019a_AnalyzeTaskRequirementRefusalIsTypedAtTheBoundary proves the
// refusal itself is now identifiable with errors.Is at the point
// AnalyzeTaskRequirement returns it, rather than only inferable later from
// an unrelated-looking downstream failure.
func TestPIPE019a_AnalyzeTaskRequirementRefusalIsTypedAtTheBoundary(t *testing.T) {
	tests := map[string]string{
		"empty body":     "   \n\t  ",
		"oversized body": strings.Repeat("x", 131_073),
	}
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			_, err := AnalyzeTaskRequirement(body)
			if err == nil {
				t.Fatalf("expected a refusal for %s", name)
			}
			if !errors.Is(err, ErrRequirementAnalysisInvalid) {
				t.Fatalf(
					"refusal for %s is not typed at the analysis boundary: %v",
					name, err)
			}
		})
	}
}

// TestPIPE019a_AnalyzeTaskRequirementRefusalDiscriminatesAgainstAGenericError
// confirms the typed-error assertion above actually discriminates: an
// AnalyzeTaskRequirement that refused with the old bare errors.New (the
// shape the code had before PIPE-019a's boundary fix) is exactly what
// errors.Is(err, ErrRequirementAnalysisInvalid) must catch as false, which
// is the failure mode this test guards against regressing to.
func TestPIPE019a_AnalyzeTaskRequirementRefusalDiscriminatesAgainstAGenericError(t *testing.T) {
	untyped := errors.New("requirement body must be non-empty and bounded")
	if errors.Is(untyped, ErrRequirementAnalysisInvalid) {
		t.Fatal(
			"a bare errors.New must not satisfy errors.Is against the typed " +
				"sentinel -- if it does, the test above proves nothing")
	}
}

// TestPIPE019a_TrimIsANoOpOnTheDerivedAnalysis proves the trim-invariance
// half of the diagnosis directly: analysing the same requirement with and
// without surrounding whitespace (the shape a trailing <<<ACCEPTANCE ...
// >>> block on its own line produces, per PIPE-019) yields byte-identical
// analyses. That is the "same downstream key" property --
// storage.RecordTaskRequirement compares the caller's analysis against its
// own re-derivation with json.Marshal equality and hashes the result into
// ContentSHA256, so if trimming changed the derived analysis at all, a
// caller that trimmed before calling would disagree with the store's own
// untrimmed re-derivation, exactly as PIPE-019a's diagnosis describes for
// the old refuse-on-whitespace behaviour.
func TestPIPE019a_TrimIsANoOpOnTheDerivedAnalysis(t *testing.T) {
	base := strings.Join([]string{
		"Create cmd/answer/main.go so the program prints the answer.",
		"",
		"<<<ACCEPTANCE",
		"args:",
		"expected: 42",
		">>>",
	}, "\n")

	untrimmed := base + "\n\n\t \n"
	trimmed := strings.TrimSpace(untrimmed)
	if untrimmed == trimmed {
		t.Fatal("test fixture is not actually exercising whitespace, fix the fixture")
	}

	fromUntrimmed, err := AnalyzeTaskRequirement(untrimmed)
	if err != nil {
		t.Fatalf("analysing the untrimmed body must not fail: %v", err)
	}
	fromTrimmed, err := AnalyzeTaskRequirement(trimmed)
	if err != nil {
		t.Fatalf("analysing the trimmed body must not fail: %v", err)
	}
	if !reflect.DeepEqual(fromUntrimmed, fromTrimmed) {
		t.Fatalf(
			"trimming changed the derived analysis, so a caller that trims "+
				"and one that does not would disagree on the same downstream "+
				"key: untrimmed=%#v trimmed=%#v", fromUntrimmed, fromTrimmed)
	}
}

// TestPIPE019a_TrimIsANoOpOnTheDerivedAnalysis_Discriminates confirms the
// invariance test above actually distinguishes two different requirements:
// it is not vacuously true because DeepEqual would pass on anything.
func TestPIPE019a_TrimIsANoOpOnTheDerivedAnalysisDiscriminates(t *testing.T) {
	first, err := AnalyzeTaskRequirement("Create cmd/one/main.go.")
	if err != nil {
		t.Fatal(err)
	}
	second, err := AnalyzeTaskRequirement("Create cmd/two/main.go.")
	if err != nil {
		t.Fatal(err)
	}
	if reflect.DeepEqual(first, second) {
		t.Fatal(
			"two different requirements produced the same analysis -- the " +
				"invariance test above would not be able to tell trimming " +
				"apart from a broken analyser that ignores its input")
	}
}
