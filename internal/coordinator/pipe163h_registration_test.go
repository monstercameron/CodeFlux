package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163h, the declaration stages. Stages 44, 45, 47 and 48 all take the
// same shape — a deriver hands a declaration to a constructor, and the
// constructor's refusal is the gate — so the question worth asking of each is
// what its derived path can actually carry.

// TestPIPE163h_TheDependencyBudgetSaysItsDerivedPathIsTheEmptyCase is the C3
// pattern at stage 48.
//
// deriveDependencyBudget returns an entry list that is always empty, and
// reports underived the moment a produced file imports anything outside the
// run's own module and the standard library. So the only budget any run has
// ever been judged on is the empty one, and entry_count: 0 read as a measured
// absence of dependencies rather than as the reach of the deriver.
func TestPIPE163h_TheDependencyBudgetSaysItsDerivedPathIsTheEmptyCase(t *testing.T) {
	outcome := checkDependencyBudget([]pipeline.DependencyBudgetEntry{}, true)
	if !outcome.Held {
		t.Fatalf("an empty budget constructs without refusal: %+v", outcome)
	}
	provenance, recorded := outcome.Evidence["entry_derivation"].(string)
	if !recorded {
		t.Fatalf("the stage does not say where its entry count came from: %+v",
			outcome.Evidence)
	}
	if !strings.Contains(provenance, "empty-case-only") {
		t.Errorf("entry_count reads as a measured budget when only the empty "+
			"case is derivable: %q", provenance)
	}
}

// TestPIPE163h_TheDependencyBudgetDerivesFromProducedImportsNotGoMod pins the
// 8/24 rule, which the call-site comment had misnamed as go.mod.
//
// A module whose produced files import only the standard library and their
// own packages derives an empty budget; one that imports a fetched module
// reports underived rather than inventing an entry for it. go.mod is read
// only to learn the run's own module path, so a self-import is not counted as
// a dependency.
func TestPIPE163h_TheDependencyBudgetDerivesFromProducedImportsNotGoMod(t *testing.T) {
	standardOnly := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// main prints one line.\n" +
			"func main() {\n\tfmt.Println(\"hi\")\n}\n",
	})
	entries, derived := deriveDependencyBudget(standardOnly)
	if !derived {
		t.Errorf("a program importing only the standard library has a "+
			"derivable budget, got underived (%v)", entries)
	}
	if len(entries) != 0 {
		t.Errorf("the deriver produced %d entry/entries; it has no path that "+
			"can populate one", len(entries))
	}

	thirdParty := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport (\n\t\"fmt\"\n\t\"rsc.io/quote\"\n)\n\n" +
			"// main prints a quote.\n" +
			"func main() {\n\tfmt.Println(quote.Hello())\n}\n",
	})
	if _, derived := deriveDependencyBudget(thirdParty); derived {
		t.Error("a produced file importing a fetched module has no derivable " +
			"budget, and claiming one would declare a dependency nothing sized")
	}
}

// TestPIPE163h_TheConcurrencyModelSaysItsHeldRowIsTheEmptyCase is the same
// shape at stage 47: deriveConcurrencyModel reports underived the moment a
// goroutine, channel, select, send or sync import appears, so a held row is
// always the honest zero-unit model rather than a modelled design.
func TestPIPE163h_TheConcurrencyModelSaysItsHeldRowIsTheEmptyCase(t *testing.T) {
	sequential := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// main prints one line.\n" +
			"func main() {\n\tfmt.Println(\"hi\")\n}\n",
	})
	model, modeled, _ := deriveConcurrencyModel(sequential)
	if !modeled {
		t.Fatal("a sequential program has an honest zero-unit model")
	}
	if len(model.Units) != 0 {
		t.Errorf("the deriver produced %d unit(s); it has no path that can "+
			"populate one", len(model.Units))
	}

	concurrent := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// main prints from a goroutine.\n" +
			"func main() {\n\tdone := make(chan bool)\n" +
			"\tgo func() {\n\t\tfmt.Println(\"hi\")\n\t\tdone <- true\n\t}()\n" +
			"\t<-done\n}\n",
	})
	if _, modeled, _ := deriveConcurrencyModel(concurrent); modeled {
		t.Error("a program using goroutines and channels has no derived " +
			"model, and reporting one would declare an interleaving nothing " +
			"analysed")
	}
}

// TestPIPE163h_ARegistrationSkipDistinguishesNothingToDoFromRefusal is the
// agreement with stage 39's Authorized predicate.
//
// Both cases record StateSkipped: a run that produced no candidate, and a run
// whose candidates were every one refused. Only the first is a mechanically
// established empty population. Until the authority was recorded, the skip
// audit could not tell them apart — it saw two skips carrying no authority
// and marked both as establishing nothing, which is right about the refusals
// and wrong about the empty run.
func TestPIPE163h_ARegistrationSkipDistinguishesNothingToDoFromRefusal(t *testing.T) {
	nothing := map[string]any{
		"candidates": 0, "registered": []string{},
		"skip_authority": "mechanically-established-empty-population",
		"population":     "produced atom declarations eligible for registration",
		"established_by": "atom/molecule classification of this run's own parsed produced source",
	}
	refused := map[string]any{
		"candidates": 3, "registered": []string{},
		"skip_reasons": map[string]int{"the sanitizer could not parse it": 3},
	}

	empty := ledgerRecord(pipeline.StageAtomRegistration, "atom-registration",
		pipeline.StateSkipped, "this run produced no candidate atom", nothing)
	declined := ledgerRecord(pipeline.StageAtomRegistration, "atom-registration",
		pipeline.StateSkipped,
		registrationSkipDetail("atom", 3, map[string]int{
			"the sanitizer could not parse it": 3,
		}), refused)

	emptyEntry := classifySkipAuditEntry(empty, pipeline.ProfileDefault)
	declinedEntry := classifySkipAuditEntry(declined, pipeline.ProfileDefault)

	if !emptyEntry.Authorized {
		t.Error("a run that produced no candidate has an examined-empty " +
			"population, and the audit reads it as establishing nothing")
	}
	if declinedEntry.Authorized {
		t.Error("three refused candidates established nothing, and the audit " +
			"reads the skip as authorized")
	}
	if !strings.Contains(declinedEntry.Reason, "sanitizer") {
		t.Errorf("the refusal reason did not survive into the audit, which is "+
			"the whole of PIPE-151cn: %q", declinedEntry.Reason)
	}
}

// TestPIPE163h_TheRegistrationSkipDetailNamesEveryRefusalDeterministically
// pins 151cn's repair: the detail line is what the skip audit and the run
// report surface, so the reasons have to be in it, ordered the same way twice.
func TestPIPE163h_TheRegistrationSkipDetailNamesEveryRefusalDeterministically(t *testing.T) {
	reasons := map[string]int{
		"the sanitizer could not parse it":    2,
		"its effects are error-only":          1,
		"no verification record this attempt": 1,
	}
	first := registrationSkipDetail("atom", 4, reasons)
	second := registrationSkipDetail("atom", 4, reasons)
	if first != second {
		t.Fatalf("two renderings of one refusal set differ:\n%s\n%s", first, second)
	}
	for reason := range reasons {
		if !strings.Contains(first, reason) {
			t.Errorf("the detail omits %q, so the audit chases documentation "+
				"shape for a defect that is not about documentation: %q",
				reason, first)
		}
	}
	if !strings.Contains(first, "(x2)") {
		t.Errorf("a reason refusing two candidates does not say so: %q", first)
	}
	if empty := registrationSkipDetail("atom", 2, nil); !strings.Contains(
		empty, "no skip reason was recorded") {
		t.Errorf("a skip with no recorded reason must say that rather than "+
			"implying documentation shape: %q", empty)
	}
}
