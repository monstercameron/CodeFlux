package coordinator

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-164a, step 4: the envelope reaches the stages through the outcome
// helpers, and reaches them WITHOUT moving any stage yet.
//
// That restraint is the design. Migrating 65 stages in one change is how a
// shared tree stays red for a week; the waves (PIPE-164b-e) move one family at
// a time, and until a family moves its helper call is byte-for-byte what it
// was. These tests are what let the waves land independently: they prove a
// migrated stage and an unmigrated stage are indistinguishable downstream.

// TestPIPE164a_TheTypedSkipConstructorChangedNoBytes is the refactor's proof.
//
// skippedEmptyPopulation now builds pipeline.NewEmptyPopulationSkip instead of
// a hand-written map. This is a pure refactor, so the discipline is not
// failing-test-first — there is no behaviour to fail — it is showing that the
// bytes are identical to the literal the function used to contain, which is
// what every durable reader matches on.
func TestPIPE164a_TheTypedSkipConstructorChangedNoBytes(t *testing.T) {
	const population = "molecules among the produced functions"
	const mechanism = "atom/molecule classification of the parsed produced source"

	// The map the function contained before PIPE-164a, verbatim.
	before := map[string]any{
		"skip_authority": "mechanically-established-empty-population",
		"population":     population,
		"established_by": mechanism,
	}
	after := skippedEmptyPopulation("the run composed nothing", population, mechanism)

	if !after.Skipped {
		t.Fatal("the typed constructor no longer produces a skipped outcome")
	}
	if got, want := marshalEvidence(t, after.Evidence), marshalEvidence(t, before); got != want {
		t.Fatalf("the typed constructor changed the bytes every durable "+
			"reader matches.\n  after: %s\n before: %s", got, want)
	}
	if after.Detail != "the run composed nothing" {
		t.Errorf("detail = %q", after.Detail)
	}
}

// TestPIPE164a_TheMapTakingHelpersKeepWorkingUnchanged is the mid-transition
// guarantee.
//
// Every one of the 65 stages calls held, broke or skippedWith with a map
// today. If adding the envelope-taking forms had changed any of those, the
// tree would need all 65 stages migrated in one commit — which is exactly the
// change this ticket is shaped to avoid.
func TestPIPE164a_TheMapTakingHelpersKeepWorkingUnchanged(t *testing.T) {
	evidence := map[string]any{"atoms": 3, "molecules": 1}

	satisfied := held("every atom is named by a test", evidence)
	if !satisfied.Held || satisfied.Skipped {
		t.Errorf("held no longer produces a held outcome: %+v", satisfied)
	}
	failed := broke("two atoms are untested", evidence)
	if failed.Held || failed.Skipped {
		t.Errorf("broke no longer produces a failed outcome: %+v", failed)
	}
	declined := skippedWith("nothing to do", evidence)
	if !declined.Skipped {
		t.Errorf("skippedWith no longer produces a skipped outcome: %+v", declined)
	}
	for name, outcome := range map[string]stageOutcome{
		"held": satisfied, "broke": failed, "skippedWith": declined,
	} {
		if got := marshalEvidence(t, outcome.Evidence); got != marshalEvidence(t, evidence) {
			t.Errorf("%s changed the evidence map it was given: %s", name, got)
		}
	}
	// A nil map still becomes an empty one rather than a nil map, which is
	// what keeps every stage's evidence marshalable.
	if held("detail", nil).Evidence == nil {
		t.Error("held(nil) now yields nil evidence, which marshals to null " +
			"rather than {} and breaks the run report's canonicaliser")
	}
}

// TestPIPE164a_TheEnvelopeHelpersProduceTheSameOutcomeShape pins the additive
// half: a stage that HAS migrated produces an outcome indistinguishable from
// one that has not.
func TestPIPE164a_TheEnvelopeHelpersProduceTheSameOutcomeShape(t *testing.T) {
	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject: "atoms", Examined: 3,
			Derivation:    pipeline.DerivationDerived,
			EstablishedBy: "go/ast parse of every produced file",
		},
		Claims: &pipeline.StageClaims{
			Unmeasured: []string{"semantic completeness of each contract"},
		},
		Extra: map[string]any{"atoms_verified": 3},
	}

	migrated := heldEnvelope("every atom passed its own tests", envelope)
	unmigrated := held("every atom passed its own tests", map[string]any{
		"atoms_examined":    3,
		"established_by":    "go/ast parse of every produced file",
		"atoms_verified":    3,
		"claims_unmeasured": []string{"semantic completeness of each contract"},
	})

	if got, want := marshalEvidence(t, migrated.Evidence),
		marshalEvidence(t, unmigrated.Evidence); got != want {
		t.Errorf("a migrated stage and an unmigrated one are "+
			"distinguishable downstream.\n  migrated: %s\nunmigrated: %s",
			got, want)
	}
	if migrated.Held != unmigrated.Held || migrated.Detail != unmigrated.Detail {
		t.Error("the envelope helper changed the outcome's verdict or detail")
	}

	// A "derived" derivation writes no key, so the honesty axis stays a
	// signal rather than boilerplate.
	if _, present := migrated.Evidence["atoms_derivation"]; present {
		t.Error("a derived population wrote a derivation key, which trains " +
			"readers to skip the field that matters")
	}

	failed := brokeEnvelope("one atom is unproven", envelope)
	if failed.Held || failed.Skipped {
		t.Errorf("brokeEnvelope did not produce a failed outcome: %+v", failed)
	}
	declined := skippedEnvelope("nothing to verify",
		pipeline.NewEmptyPopulationSkip("atoms", "a go/ast parse"))
	if !declined.Skipped {
		t.Errorf("skippedEnvelope did not produce a skipped outcome: %+v", declined)
	}
}

func marshalEvidence(t *testing.T, evidence map[string]any) string {
	t.Helper()
	encoded, err := json.Marshal(evidence)
	if err != nil {
		t.Fatalf("marshalling evidence: %v", err)
	}
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		t.Fatalf("normalizing evidence: %v", err)
	}
	again, err := json.Marshal(normalized)
	if err != nil {
		t.Fatalf("re-marshalling evidence: %v", err)
	}
	return string(again)
}

// pipe164aSourceOf reads one non-test source file of this package.
func pipe164aSourceOf(t *testing.T, file string) string {
	t.Helper()
	content, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("reading %s: %v", file, err)
	}
	return string(content)
}

// containsOutsideDeclaration reports whether the source calls the helper
// somewhere other than in its own func declaration line.
func containsOutsideDeclaration(source, helper string) bool {
	for _, line := range strings.Split(source, "\n") {
		if !strings.Contains(line, helper) {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "func "+helper) ||
			strings.HasPrefix(strings.TrimSpace(line), "//") {
			continue
		}
		return true
	}
	return false
}
