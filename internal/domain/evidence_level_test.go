package domain

import (
	"errors"
	"testing"
)

// TestPIPE144_EveryEvidenceLevelRoundTrips proves every level §10 names, plus
// the distinct unknown state, survives being written and read back exactly.
func TestPIPE144_EveryEvidenceLevelRoundTrips(t *testing.T) {
	for _, level := range []AssuranceLevel{
		AssuranceLevelFullyEvaluated,
		AssuranceLevelModelVerified,
		AssuranceLevelContractChecked,
		AssuranceLevelRuntimeOnly,
	} {
		t.Run(string(level), func(t *testing.T) {
			value, err := NewEvidenceLevel(level)
			if err != nil {
				t.Fatalf("wrapping %q: %v", level, err)
			}
			rendered := value.String()
			parsed := ParseEvidenceLevel(rendered)
			if !parsed.IsKnown() {
				t.Fatalf("round trip of %q lost its level: parsed as unknown", level)
			}
			got, known := parsed.Level()
			if !known || got != level {
				t.Fatalf("round trip of %q = %q, want %q", level, got, level)
			}
		})
	}

	t.Run("unknown", func(t *testing.T) {
		rendered := EvidenceLevelUnknown.String()
		parsed := ParseEvidenceLevel(rendered)
		if parsed.IsKnown() {
			t.Fatalf("round trip of unknown produced a known level: %+v", parsed)
		}
	})
}

// TestPIPE144_RuntimeOnlyIsDistinguishableFromFullyEvaluated is the concrete
// case the ticket names: a stage satisfied at the weakest positive level must
// not read the same as one satisfied at the strongest.
func TestPIPE144_RuntimeOnlyIsDistinguishableFromFullyEvaluated(t *testing.T) {
	runtimeOnly := MustEvidenceLevel(AssuranceLevelRuntimeOnly)
	fullyEvaluated := MustEvidenceLevel(AssuranceLevelFullyEvaluated)

	if runtimeOnly == fullyEvaluated {
		t.Fatal("runtime-only and fully-evaluated compared equal")
	}
	if runtimeOnly.String() == fullyEvaluated.String() {
		t.Fatal("runtime-only and fully-evaluated rendered identically")
	}
	if runtimeOnly.AtLeast(AssuranceLevelFullyEvaluated) {
		t.Fatal("runtime-only was accepted as meeting a fully-evaluated floor")
	}
	if !fullyEvaluated.AtLeast(AssuranceLevelRuntimeOnly) {
		t.Fatal("fully-evaluated did not meet a runtime-only floor")
	}
}

// TestPIPE144_APolicyRequiringMoreThanWasRecordedIsTypedRefusal covers the
// §22 CI rule that a stage's evidence dropping below policy fails the gate,
// and that the refusal is a typed error a caller can inspect rather than a
// bare bool or string.
func TestPIPE144_APolicyRequiringMoreThanWasRecordedIsTypedRefusal(t *testing.T) {
	recorded := MustEvidenceLevel(AssuranceLevelContractChecked)

	err := RequireEvidenceLevel(recorded, AssuranceLevelFullyEvaluated)
	if err == nil {
		t.Fatal("a policy requiring more than was recorded was not refused")
	}
	var shortfall *EvidencePolicyShortfallError
	if !errors.As(err, &shortfall) {
		t.Fatalf("refusal is %T, want *EvidencePolicyShortfallError", err)
	}
	if shortfall.Required != AssuranceLevelFullyEvaluated {
		t.Errorf("shortfall.Required = %q, want fully-evaluated", shortfall.Required)
	}
	if level, known := shortfall.Recorded.Level(); !known || level != AssuranceLevelContractChecked {
		t.Errorf("shortfall.Recorded = %+v, want contract-checked", shortfall.Recorded)
	}
	if !errors.Is(err, ErrInvalidDomainValue) {
		t.Error("the shortfall does not unwrap to ErrInvalidDomainValue")
	}

	// A policy requiring exactly, or less than, what was recorded is not
	// refused.
	if err := RequireEvidenceLevel(recorded, AssuranceLevelContractChecked); err != nil {
		t.Errorf("recorded meeting the floor exactly was refused: %v", err)
	}
	if err := RequireEvidenceLevel(recorded, AssuranceLevelRuntimeOnly); err != nil {
		t.Errorf("recorded exceeding the floor was refused: %v", err)
	}
}

// TestPIPE144_AnUnknownLevelSatisfiesNoPolicy proves an unrecorded level is
// never silently accepted, even against the weakest floor.
func TestPIPE144_AnUnknownLevelSatisfiesNoPolicy(t *testing.T) {
	if err := RequireEvidenceLevel(EvidenceLevelUnknown, AssuranceLevelRuntimeOnly); err == nil {
		t.Fatal("an unknown evidence level satisfied a runtime-only policy")
	}
	if EvidenceLevelUnknown.AtLeast(AssuranceLevelRuntimeOnly) {
		t.Fatal("EvidenceLevelUnknown.AtLeast reported meeting the weakest floor")
	}
}

// TestPIPE144_LegacyReadsAreUnknownNotTheStrongestLevel is the ticket's
// explicit legacy-row requirement: a row with no recorded level -- empty
// string, or any value this build does not recognize -- must read as
// unknown, never as fully-evaluated or any other level.
func TestPIPE144_LegacyReadsAreUnknownNotTheStrongestLevel(t *testing.T) {
	for _, raw := range []string{
		"", "unknown", "garbage", "Fully-Evaluated", "fully_evaluated", "invalidated",
	} {
		t.Run("raw="+raw, func(t *testing.T) {
			parsed := ParseEvidenceLevel(raw)
			if parsed.IsKnown() {
				t.Fatalf("raw %q parsed as known level %+v, want unknown", raw, parsed)
			}
			if parsed != EvidenceLevelUnknown {
				t.Fatalf("raw %q parsed to %+v, want the unknown sentinel", raw, parsed)
			}
		})
	}
}

// TestPIPE144_NewEvidenceLevelRefusesInvalidAndInvalidatedLevels keeps the
// constructor from accepting anything outside §10's vocabulary, including
// the terminal state, which a *satisfied* stage cannot be recording.
func TestPIPE144_NewEvidenceLevelRefusesInvalidAndInvalidatedLevels(t *testing.T) {
	for _, level := range []AssuranceLevel{"", "made-up", AssuranceLevelInvalidated} {
		t.Run(string(level), func(t *testing.T) {
			if _, err := NewEvidenceLevel(level); err == nil {
				t.Fatalf("NewEvidenceLevel(%q) was accepted", level)
			}
		})
	}
}

// TestPIPE144_RequireEvidenceLevelRefusesAnUninterpretableRequiredFloor keeps
// a caller error (an invalid required level) distinct from a genuine
// shortfall.
func TestPIPE144_RequireEvidenceLevelRefusesAnUninterpretableRequiredFloor(t *testing.T) {
	recorded := MustEvidenceLevel(AssuranceLevelFullyEvaluated)
	err := RequireEvidenceLevel(recorded, "not-a-real-level")
	if err == nil {
		t.Fatal("an uninterpretable required level was accepted")
	}
	var shortfall *EvidencePolicyShortfallError
	if errors.As(err, &shortfall) {
		t.Fatal("an uninterpretable required level was reported as a shortfall rather than a caller error")
	}
}
