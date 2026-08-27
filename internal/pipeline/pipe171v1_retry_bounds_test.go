package pipeline

import (
	"strings"
	"testing"
)

// PIPE-171-V1. The retry-bound validator pushed at the entries a future
// registration would actually get wrong.
//
// The pinned conformance tests check the registry AS IT IS. What follows
// checks the VALIDATOR, over entries the registry does not contain, because
// Validate and ValidateRetryBounds are exported and the next registration is
// the thing they exist for. A validator whose only test subject is a table
// that already passes is a table with an assertion attached.

// validBound is the shape every case below perturbs one field of.
func validBound() RetryBound {
	return RetryBound{
		Name:      "maximumExampleRetries",
		Value:     3,
		Kind:      RetryBoundModelTurnRepair,
		Unit:      RetryUnitRounds,
		Rationale: "Three, because two lost an attempt on 2026-08-03.",
		Source:    "internal/agent/loop_types.go:maximumExampleRetries",
	}
}

// TestPIPE171V1_ZeroByDesignIsNotAWayToRegisterAnUnjustifiedZero.
//
// ZeroByDesign is the ONE field that switches off the boundedness invariant.
// Its own doc says the zero "means 'declines the authority entirely', never
// 'unbounded'" -- which is a claim, and the only thing standing behind the
// claim is the rationale.
//
// TestPIPE167a_NothingIsUnboundedOrZeroMeaningInfinite already refuses an
// arbitrary zero-by-design, but it refuses it IN A TEST, over the package
// variable RetryBounds. Validate, whose doc says "THE BOUNDEDNESS INVARIANT
// lives here", did not carry the rule -- so any caller validating a bound list
// that is not the global one got the exemption with no check on it. An
// invariant that only holds for one particular slice is not an invariant.
func TestPIPE171V1_ZeroByDesignIsNotAWayToRegisterAnUnjustifiedZero(t *testing.T) {
	arbitrary := validBound()
	arbitrary.Value = 0
	arbitrary.ZeroByDesign = true
	arbitrary.Rationale = "ARBITRARY: nobody has said what the zero declines."

	problems := arbitrary.Validate()
	if len(problems) == 0 {
		t.Error("a zero-by-design bound whose rationale is recorded " +
			"ARBITRARY validates clean, so the one exemption from the " +
			"boundedness invariant can be taken without justifying it")
	}
	mentioned := false
	for _, problem := range problems {
		if strings.Contains(problem, "ARBITRARY") {
			mentioned = true
		}
	}
	if len(problems) > 0 && !mentioned {
		t.Errorf("the refusal does not name the arbitrary rationale as the "+
			"reason: %v", problems)
	}

	// A zero-by-design bound that DOES say what the zero declines stays legal;
	// this rule must not close the door the field exists to open.
	justified := arbitrary
	justified.Rationale = "Zero BY DESIGN: the adapter declines retry " +
		"authority so one accountant owns provider attempts."
	if problems := justified.Validate(); len(problems) != 0 {
		t.Errorf("a justified zero-by-design bound is refused: %v", problems)
	}
}

// TestPIPE171V1_AnArbitraryRationaleIsArbitraryInAnyCasing.
//
// Justified matched the marker case-sensitively, so "Arbitrary:" and
// "arbitrary:" -- the two spellings a person types without thinking -- counted
// as justified. The audit's whole product is the distinction between "8
// because the rung-floor formula needs eight" and "8 because 8 was typed", and
// a case-sensitive marker lets the second wear the first's clothes.
func TestPIPE171V1_AnArbitraryRationaleIsArbitraryInAnyCasing(t *testing.T) {
	for _, rationale := range []string{
		"ARBITRARY: declared bare with no comment.",
		"Arbitrary: declared bare with no comment.",
		"arbitrary: declared bare with no comment.",
		"aRbItRaRy value, mechanism justified below.",
		"   ARBITRARY: leading whitespace does not launder it.",
		"\n\tARBITRARY VALUE (mechanism justified): a cap must exist.",
	} {
		bound := validBound()
		bound.Rationale = rationale
		if bound.Justified() {
			t.Errorf("%q counts as justified; the marker is the audit's "+
				"whole product and it must not depend on shift keys",
				rationale)
		}
	}

	for _, rationale := range []string{
		"Three, because two lost an attempt.",
		"Reasoned rather than measured: a run that has not taken it twice.",
		"The bound is arbitrary-looking but derived: see the rung floor.",
		"Zero BY DESIGN, which is not zero meaning unbounded.",
	} {
		bound := validBound()
		bound.Rationale = rationale
		if !bound.Justified() {
			t.Errorf("%q counts as arbitrary; the marker is a PREFIX, not a "+
				"substring, or every rationale discussing arbitrariness "+
				"becomes arbitrary", rationale)
		}
	}
}

// TestPIPE171V1_EveryStructuralDefectInOneEntryIsReportedAtOnce.
//
// Validate's contract is "not 'is this well-formed' but 'what is wrong with
// it', because a caller building evidence wants every problem at once rather
// than the first". Checked one defect at a time, and then all together, since
// a validator that short-circuits looks identical to one that does not until
// two things are wrong.
func TestPIPE171V1_EveryStructuralDefectInOneEntryIsReportedAtOnce(t *testing.T) {
	for _, test := range []struct {
		name    string
		mutate  func(*RetryBound)
		expects string
	}{
		{"no name", func(bound *RetryBound) {
			bound.Name = "   "
			bound.Source = "internal/agent/loop_types.go:   "
		}, "no name"},
		{"unknown kind", func(bound *RetryBound) {
			bound.Kind = "model-turn-repairs"
		}, "kind"},
		{"empty kind", func(bound *RetryBound) { bound.Kind = "" }, "kind"},
		{"unknown unit", func(bound *RetryBound) {
			bound.Unit = "round"
		}, "unit"},
		{"negative value", func(bound *RetryBound) {
			bound.Value = -1
		}, "negative"},
		{"bare zero", func(bound *RetryBound) { bound.Value = 0 }, "unbounded"},
		{"zero by design on a positive value", func(bound *RetryBound) {
			bound.ZeroByDesign = true
		}, "ZeroByDesign"},
		{"an ask cap with no pattern", func(bound *RetryBound) {
			bound.Kind = RetryBoundAskTeachingCap
		}, "K7"},
		{"a pattern on a kind that is not an ask cap", func(bound *RetryBound) {
			bound.Pattern = AskCapTeaching
		}, "not an ask cap"},
		{"runtime-tunable gate semantics", func(bound *RetryBound) {
			bound.RuntimeTunable = true
		}, "runtime-tunable"},
		{"no rationale", func(bound *RetryBound) {
			bound.Rationale = " \t\n "
		}, "no rationale"},
		{"source with no colon", func(bound *RetryBound) {
			bound.Source = "internal/agent/loop_types.go"
		}, "<path>:<const>"},
		{"source with no path", func(bound *RetryBound) {
			bound.Source = ":maximumExampleRetries"
		}, "<path>:<const>"},
		{"source with no constant", func(bound *RetryBound) {
			bound.Source = "internal/agent/loop_types.go:"
		}, "<path>:<const>"},
		{"source naming another constant", func(bound *RetryBound) {
			bound.Source = "internal/agent/loop_types.go:somethingElse"
		}, "the entry is named"},
		{"empty source", func(bound *RetryBound) { bound.Source = "" },
			"<path>:<const>"},
	} {
		t.Run(test.name, func(t *testing.T) {
			bound := validBound()
			test.mutate(&bound)
			problems := bound.Validate()
			if len(problems) == 0 {
				t.Fatalf("%+v validates clean", bound)
			}
			for _, problem := range problems {
				if strings.Contains(problem, test.expects) {
					return
				}
			}
			t.Errorf("no problem mentions %q; problems = %v",
				test.expects, problems)
		})
	}

	// The clean entry stays clean, or every case above proves nothing.
	if problems := validBound().Validate(); len(problems) != 0 {
		t.Fatalf("the control entry is refused: %v", problems)
	}

	// And several defects at once are all reported, not just the first.
	broken := validBound()
	broken.Kind = "invented"
	broken.Unit = "invented"
	broken.Value = -4
	broken.Rationale = ""
	broken.Source = "nonsense"
	if problems := broken.Validate(); len(problems) < 5 {
		t.Errorf("an entry with five defects reported %d problem(s): %v; a "+
			"caller fixing them one round trip at a time is the failure mode "+
			"the data-not-error shape exists to avoid", len(problems), problems)
	}
}

// TestPIPE171V1_ADuplicateRegistrationIsReportedForEveryRepeat.
//
// A name registered twice means two facts share a key, and RetryBoundNamed
// returns the first silently. The table-level check is the only thing that can
// see it, so it has to see every repeat rather than only the second.
func TestPIPE171V1_ADuplicateRegistrationIsReportedForEveryRepeat(t *testing.T) {
	first := validBound()
	second := validBound()
	second.Value = 5
	second.Source = "internal/agent/loop.go:maximumExampleRetries"
	third := validBound()
	third.Value = 9
	third.Source = "internal/coordinator/other.go:maximumExampleRetries"
	third.Kind = RetryBoundHarnessRestart
	third.Unit = RetryUnitRestarts

	problems := ValidateRetryBounds([]RetryBound{first, second, third})

	duplicates := 0
	for _, problem := range problems {
		if strings.Contains(problem, "registered twice") {
			duplicates++
		}
	}
	if duplicates != 2 {
		t.Errorf("three registrations of one name reported %d duplicate "+
			"problem(s), want 2: %v", duplicates, problems)
	}

	// Deterministic ordering: the same input must produce the same report,
	// or a diff of two runs is unreadable.
	for repeat := 0; repeat < 20; repeat++ {
		again := ValidateRetryBounds([]RetryBound{first, second, third})
		if len(again) != len(problems) {
			t.Fatalf("the report is not stable: %d then %d problems",
				len(problems), len(again))
		}
		for index := range again {
			if again[index] != problems[index] {
				t.Fatalf("the report is not stable at %d: %q then %q",
					index, problems[index], again[index])
			}
		}
	}

	// Every problem is attributed to a bound by name, so a report over a long
	// table can be read without counting positions.
	for _, problem := range problems {
		if !strings.HasPrefix(problem, first.Name+":") &&
			!strings.HasPrefix(problem, first.Name+" ") {
			t.Errorf("a problem names no bound: %q", problem)
		}
	}

	// An empty table is not a problem; a registry can be legitimately empty in
	// a package that has no bounds yet.
	if problems := ValidateRetryBounds(nil); len(problems) != 0 {
		t.Errorf("an empty table reported %v", problems)
	}
}

// TestPIPE171V1_TheRegistrySourcesAreRepositoryRelativeAndUnambiguous.
//
// SourcePath cuts Source at the FIRST colon. That is correct for the
// repository-relative paths the registry uses and wrong for anything carrying
// a Windows drive letter, which would make SourcePath return "C" and make
// Validate report a constant mismatch that is really a path format problem.
// Pinning the format is cheaper than making the parser cleverer, and it is the
// format the source scan needs anyway.
func TestPIPE171V1_TheRegistrySourcesAreRepositoryRelativeAndUnambiguous(t *testing.T) {
	for _, bound := range RetryBounds {
		path := bound.SourcePath()
		switch {
		case path == "":
			t.Errorf("%s has no source path", bound.Name)
		case strings.Contains(path, "\\"):
			t.Errorf("%s names %q with a backslash; the source scan compares "+
				"forward-slash paths", bound.Name, path)
		case strings.HasPrefix(path, "/") || strings.Contains(bound.Source, ":\\"):
			t.Errorf("%s names an absolute path %q; a registry row has to "+
				"resolve from any checkout", bound.Name, path)
		case strings.Count(bound.Source, ":") != 1:
			t.Errorf("%s has %d colon(s) in %q; SourcePath cuts at the first "+
				"one, so a second makes the path and the constant ambiguous",
				bound.Name, strings.Count(bound.Source, ":"), bound.Source)
		}
	}

	// The documented failure, stated so a reader meeting it recognises it.
	drivePath := validBound()
	drivePath.Source = "C:/repo/internal/agent/loop_types.go:maximumExampleRetries"
	if got := drivePath.SourcePath(); got != "C" {
		t.Errorf("SourcePath of a drive-lettered source is %q; this test "+
			"records that it is \"C\", and the recording is now wrong", got)
	}
	if len(drivePath.Validate()) == 0 {
		t.Error("a drive-lettered source validates clean, so the format rule " +
			"above is the only thing holding it")
	}
}

// TestPIPE171V1_TheClosedKindAndUnitSetsAreClosedAndSorted.
//
// Both sets are documented as closed and sorted, and both are consulted by
// Valid through a linear scan of the same slice -- so the two properties are
// one property: the enumeration IS the predicate, and anything the
// enumeration omits is invalid by construction.
func TestPIPE171V1_TheClosedKindAndUnitSetsAreClosedAndSorted(t *testing.T) {
	kinds := RetryBoundKinds()
	if len(kinds) != 6 {
		t.Errorf("RetryBoundKinds holds %d kind(s); the doc says six",
			len(kinds))
	}
	for index := 1; index < len(kinds); index++ {
		if kinds[index-1] >= kinds[index] {
			t.Errorf("RetryBoundKinds is not sorted at %d: %q then %q",
				index, kinds[index-1], kinds[index])
		}
	}
	for _, kind := range kinds {
		if !kind.Valid() {
			t.Errorf("%q is enumerated and not valid", kind)
		}
	}
	for _, rejected := range []RetryBoundKind{
		"", " ", "model-turn-repairs", "Model-Turn-Repair", "ask-cap",
		"provider", "storage", "MODEL-TURN-REPAIR",
	} {
		if rejected.Valid() {
			t.Errorf("%q is accepted; the kind set is not closed", rejected)
		}
	}

	units := RetryBoundUnits()
	for index := 1; index < len(units); index++ {
		if units[index-1] >= units[index] {
			t.Errorf("RetryBoundUnits is not sorted at %d: %q then %q",
				index, units[index-1], units[index])
		}
	}
	for _, unit := range units {
		if !unit.Valid() {
			t.Errorf("%q is enumerated and not valid", unit)
		}
	}
	for _, rejected := range []RetryBoundUnit{
		"", " ", "round", "attempt", "ms", "Milliseconds", "seconds",
	} {
		if rejected.Valid() {
			t.Errorf("%q is accepted; the unit set is not closed", rejected)
		}
	}

	// RetryBoundsOfKind partitions the registry: every entry lands in exactly
	// one group and none is lost.
	grouped := 0
	for _, kind := range kinds {
		grouped += len(RetryBoundsOfKind(kind))
	}
	if grouped != len(RetryBounds) {
		t.Errorf("the kind groups hold %d of %d registered bound(s), so an "+
			"entry has a kind no group collects", grouped, len(RetryBounds))
	}
	if len(RetryBoundsOfKind("invented")) != 0 {
		t.Error("an unknown kind returns members")
	}
	if _, found := RetryBoundNamed("nothingIsCalledThis"); found {
		t.Error("RetryBoundNamed found a bound that does not exist")
	}
}
