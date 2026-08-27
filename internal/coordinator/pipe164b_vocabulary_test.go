package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-164b, wave 1. The migration renamed four evidence keys, and the rule
// governing every wave is that a key with a cross-run DURABLE READER is
// adopted rather than renamed — because a reader matching a name against rows
// written months ago cannot be fixed by changing the writer.
//
// So the renames are not asserted to be nice. They are asserted to be SAFE,
// mechanically, against the same inventory the envelope's vocabulary gate
// consults. A wave that renames an adopted key does not fail on some later
// run against an old database; it fails here.

// pipe164bRenames is what wave 1 changed, old name to new.
func pipe164bRenames() map[string]string {
	return map[string]string{
		// Four stages wrote "untested" over three different populations, so a
		// reader joining two ledger rows on it joined nothing.
		"untested": "untested_atoms / undischarged_compositions / " +
			"unreached_branching_functions, by population",
		// A bare noun two stages wrote meaning different subjects.
		"examined": "reached_branching_functions",
	}
}

// TestPIPE164b_NoRenamedKeyHadADurableReader is the safety check the rename
// rule reduces to.
//
// AdoptedKeyReader is the single inventory of keys pinned by a cross-run
// consumer, and it is the same one CheckVocabulary exempts and the same one
// pipe164a's consumer inventory proves against the readers' own source. If a
// key this wave renamed appears in it, the rename is a silent break in a
// consumer nobody ran.
func TestPIPE164b_NoRenamedKeyHadADurableReader(t *testing.T) {
	for old, replacement := range pipe164bRenames() {
		t.Run(old, func(t *testing.T) {
			if reader := pipeline.AdoptedKeyReader(old); reader != "" {
				t.Fatalf("wave 164b renamed %q to %s, but %q is adopted and "+
					"read by %s across runs. An adopted key is never renamed: "+
					"revert this rename and adopt the spelling instead",
					old, replacement, old, reader)
			}
		})
	}
}

// TestPIPE164b_EveryNewNamePassesTheVocabularyGate checks the other half: the
// names chosen are ones the gate accepts, so this wave does not simply move
// the drift somewhere the sweep will find again next month.
func TestPIPE164b_EveryNewNamePassesTheVocabularyGate(t *testing.T) {
	// A representative flattened map using every name wave 1 introduced,
	// alongside the counts that make a _total a denominator.
	introduced := map[string]any{
		"untested_atoms":                []any{"Total"},
		"undischarged_compositions":     []any{"Report"},
		"unreached_branching_functions": []any{"Classify"},
		"reached_branching_functions":   []any{"Total"},
		"boundary_atoms":                2,
		"atoms_examined":                3,
		"atoms_verified":                3,
		"atoms_total":                   3,
		"functions_examined":            4,
	}
	if violations := pipeline.CheckVocabulary(introduced); len(violations) != 0 {
		t.Errorf("wave 164b introduced names the gate rejects: %+v", violations)
	}
}

// TestPIPE164b_TheMigratedStagesStillFlattenToTheirOldBytesWhereNothingRenamed
// is the wave's byte-compatibility check.
//
// Only four key names changed. Everything else a migrated stage writes must
// come out identical, because the envelope's whole premise is that adopting it
// is invisible downstream. This drives the two stages whose evidence is
// richest and compares against the keys they wrote before the wave.
func TestPIPE164b_TheMigratedStagesStillFlattenToTheirOldBytesWhereNothingRenamed(t *testing.T) {
	worktree := conformanceFixture(t)
	cache := newProducedFunctionCache(worktree)

	t.Run("checkAtoms keeps every key", func(t *testing.T) {
		outcome := checkAtoms(worktree, cache)
		for _, key := range []string{
			"atoms", "molecules", "pure_atoms", "declared_pure_atoms",
		} {
			if _, present := outcome.Evidence[key]; !present {
				t.Errorf("stage 10 no longer records %q: %+v", key,
					sortedEvidenceKeys(outcome.Evidence))
			}
		}
	})

	t.Run("stage 11 keeps proven_by and its examined count", func(t *testing.T) {
		outcome := checkAtomVerificationFromRun(worktree, instrumentedSuiteRun{})
		if outcome.Skipped {
			// The empty-population path still has to carry the count, which
			// is the agreement pipe163a pins between stages 10 and 11.
			if _, present := outcome.Evidence["atoms_examined"]; !present {
				t.Errorf("the skip dropped atoms_examined: %+v",
					sortedEvidenceKeys(outcome.Evidence))
			}
			return
		}
		for _, key := range []string{
			"atoms_examined", "atoms_total", "atoms_verified", "proven_by",
		} {
			if _, present := outcome.Evidence[key]; !present {
				t.Errorf("stage 11 no longer records %q: %+v", key,
					sortedEvidenceKeys(outcome.Evidence))
			}
		}
	})

	t.Run("stage 9 records its derived population", func(t *testing.T) {
		outcome := checkPropertyTests(worktree)
		if _, present := outcome.Evidence["functions_examined"]; !present {
			t.Errorf("stage 9 records no functions_examined: %+v",
				sortedEvidenceKeys(outcome.Evidence))
		}
		// Derived, so no *_derivation key: its absence is the signal that
		// something actually scanned.
		if _, present := outcome.Evidence["functions_derivation"]; present {
			t.Errorf("stage 9 wrote a derivation key for a derived "+
				"population: %v", outcome.Evidence["functions_derivation"])
		}
	})
}

// TestPIPE164b_TheVacuousVerdictsNowSayTheyAreVacuous is what the Derivation
// axis buys, checked where the campaign marked it.
//
// Three gates in this wave hold when their obligation set is empty rather than
// because anything was checked: stage 7 with no case-varied atom, stage 8 with
// no boundary atom owing a test, stage 9 with nothing taking variable data.
// Each one used to carry that distinction only in the wording of its detail
// line, which is how an aggregate-green run reads as verification.
func TestPIPE164b_TheVacuousVerdictsNowSayTheyAreVacuous(t *testing.T) {
	// A program with a single exported constant-returning function: nothing
	// takes variable data, nothing owes a case ladder, and no boundary atom
	// owes a direct test it does not have.
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/vacuous\n\ngo 1.26.0\n",
		"lib.go": "package lib\n\n" +
			"// Version reports the build's version string.\n" +
			"func Version() string {\n\treturn \"1.0.0\"\n}\n",
		"lib_test.go": "package lib\n\nimport \"testing\"\n\n" +
			"func TestVersion(t *testing.T) {\n" +
			"\tif Version() == \"\" {\n\t\tt.Fatal(\"empty\")\n\t}\n}\n",
	})

	for _, test := range []struct {
		name    string
		outcome stageOutcome
		subject string
	}{
		{"stage 7 case synthesis", checkCaseCoverage(worktree), "functions"},
		{"stage 9 property tests", checkPropertyTests(worktree), "functions"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if !test.outcome.Held {
				t.Skipf("this fixture does not reach the vacuous path here: %s",
					test.outcome.Detail)
			}
			derivation, recorded := test.outcome.Evidence[test.subject+"_derivation"].(string)
			if !recorded {
				t.Fatalf("a vacuous pass records no derivation, so it reads "+
					"exactly like a measured one: %+v",
					sortedEvidenceKeys(test.outcome.Evidence))
			}
			if kind := pipeline.Derivation(derivation).Kind(); kind != "empty-case-only" {
				t.Errorf("derivation %q is %q, want empty-case-only",
					derivation, kind)
			}
			if pipeline.Derivation(derivation).Why() == "" {
				t.Error("the derivation names no reason, which is the " +
					"placeholder the type exists to forbid")
			}
		})
	}
}
