package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-163l, Round 8's stages. These adjudicate the rest of the flow, so
// their interfaces are with the ledger itself: what shape a skip must have to
// be accepted, and which claims an adjudicating row is allowed to imply.

// TestPIPE163g_TheBundleAndTheSkipAuditJudgeOneSkipShape is the agreement the
// authority flag restored.
//
// hardGateUnavailable and the skip audit are two adjudicators of the same
// rows. The bundle refuses a skip that names no population and no mechanism;
// the audit classified every skipped row with a bound performer as a
// principled decline. A reader comparing the two got no way to tell which was
// right, and the answer -- that the bundle was right and the audit could not
// see the difference -- was invisible in both rows.
//
// They may still reach different verdicts, because they answer different
// questions: the bundle asks whether a hard gate went unestablished, the
// audit asks what kind of decline each row was. What they may not do is
// disagree about whether a given skip carried authority at all.
func TestPIPE163g_TheBundleAndTheSkipAuditJudgeOneSkipShape(t *testing.T) {
	for _, test := range []struct {
		name       string
		evidence   map[string]any
		authorized bool
	}{
		{
			"typed empty population",
			map[string]any{
				"skip_authority": "mechanically-established-empty-population",
				"population":     "molecules among the produced functions",
				"established_by": "atom/molecule classification of the parsed produced source",
			},
			true,
		},
		{
			"authority named but population missing",
			map[string]any{"skip_authority": "mechanically-established-empty-population"},
			false,
		},
		{"no evidence at all", nil, false},
		{
			"prose that only sounds authoritative",
			map[string]any{"reason": "nothing to do here"},
			false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			record := ledgerRecord(pipeline.StageMolecules, "molecules",
				pipeline.StateSkipped, "the run composed nothing", test.evidence)

			bundleAccepts := mechanicallyEmptyPopulationSkip(record) ||
				authorizedProfileSkip(record)
			entry := classifySkipAuditEntry(record, pipeline.ProfileDefault)

			if bundleAccepts != test.authorized {
				t.Fatalf("the bundle accepts=%t, want %t", bundleAccepts,
					test.authorized)
			}
			if entry.Authorized != bundleAccepts {
				t.Errorf("the audit reads this skip as authorized=%t while "+
					"the bundle reads %t: two adjudicators, one row, "+
					"different answers", entry.Authorized, bundleAccepts)
			}
			if !entry.Authorized &&
				!strings.Contains(entry.Reason, "no skip authority") {
				t.Errorf("an unauthorized skip is reported with nothing "+
					"marking it as such: %q", entry.Reason)
			}
		})
	}
}

// TestPIPE163g_ThePersonGatesAreExemptFromTheGapCountAndSayWhy pins the
// orthogonal-states row from the side that is auditable today.
//
// human-acceptance, deliver and specification-review declare MaySatisfy
// false: nothing autonomous may ever satisfy them, so a blocked row is the
// only state a correct run can leave them in. hardGateUnavailable exempts
// exactly those, which is why "awaiting a person" never counts as a gap.
//
// What this does NOT establish, and what 151c/151aw own, is the lifecycle
// question underneath: a run can carry artifact_outcome=not-review-ready in
// its final evidence while the acceptance flow says it is ready for user
// review, because those are two orthogonal state machines and neither is
// derived from the other. The blocking itself is policy; that the exemption
// is keyed on the declared authority rather than on a stage number is what
// makes it checkable.
func TestPIPE163g_ThePersonGatesAreExemptFromTheGapCountAndSayWhy(t *testing.T) {
	for _, name := range []string{
		"human-acceptance", "deliver", "specification-review",
	} {
		stage, known := pipeline.StageByName(name)
		if !known {
			t.Fatalf("the flow no longer declares %s", name)
		}
		check, bound := pipeline.CheckForName(name)
		if !bound {
			t.Fatalf("%s has no Checks entry", name)
		}
		if check.MaySatisfy {
			t.Errorf("%s now declares that something autonomous may satisfy "+
				"it, which would make a blocked row a real gap", name)
		}
		blocked := storage.PipelineStageRecord{
			Stage: stage.Number, Name: name, State: pipeline.StateBlocked,
			DetailRedacted: "awaiting a person",
		}
		if hardGateUnavailable(blocked) {
			t.Errorf("%s blocked counts as an unavailable hard gate, so every "+
				"honest run's bundle would fail on a stage nothing "+
				"autonomous may ever satisfy", name)
		}
	}
}

// TestPIPE163g_GlobalInvariantsChecksSourceNotTheLedger records what stage 30
// is, because rung 6 raised the reasonable question of why it did not catch a
// disagreement between three other stages.
//
// It never could: it reads the produced source for capability declarations it
// does not honour, unchecked integer accumulation, and required pure-package
// boundaries. It holds no ledger and compares no stage against another. The
// stage that reconciles stages is the evidence bundle, and its comparison set
// is three stages wide -- which is the gap 151ax owns, not a defect in this
// one.
func TestPIPE163g_GlobalInvariantsChecksSourceNotTheLedger(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// main prints one line.\n" +
			"func main() {\n\tfmt.Println(\"hello\")\n}\n",
	})

	outcome := checkGlobalInvariants(worktree, nil)
	if outcome.Evidence == nil {
		t.Fatalf("stage 30 recorded no evidence at all: %+v", outcome)
	}
	// Whatever it decides, it decides from source: no ledger key can appear.
	for _, ledgerKey := range []string{
		"contradictions", "compared_stages", "skip_ratio", "entries",
	} {
		if _, present := outcome.Evidence[ledgerKey]; present {
			t.Errorf("stage 30 reports %q, so it is adjudicating other "+
				"stages rather than checking source invariants", ledgerKey)
		}
	}
}
