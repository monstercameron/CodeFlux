package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-163l, the shared-predicate extraction lane A handed over in Round 8.
//
// "Is this an acceptable skip" is asked in two places that answer different
// questions about the same row: hardGateUnavailable (agent_stage_delivery.go)
// asks whether a hard gate went unestablished, and SkipAuditEntry.Authorized
// (skip_audit.go) asks what kind of decline each row was. Both computed the
// disjunction mechanicallyEmptyPopulationSkip || authorizedProfileSkip
// independently, and both got it right — which is exactly the arrangement that
// drifts, because each copy is individually correct against itself and no test
// compares them.
//
// skipCarriesAcceptedAuthority (agent_stage_checks.go) is the one definition.
// These pin that it is exactly what both consumers compute TODAY, so pointing
// them at it is a refactor with no behaviour in it — which is what makes the
// two one-line consumer patches safe to sequence separately, in the files
// their own lane owns.

// acceptedSkipAuthorityCases is the table both halves below read, so the two
// consumers are never compared on different rows.
func acceptedSkipAuthorityCases() []struct {
	name     string
	evidence map[string]any
	accepted bool
} {
	return []struct {
		name     string
		evidence map[string]any
		accepted bool
	}{
		{
			"a typed empty population",
			map[string]any{
				"skip_authority": "mechanically-established-empty-population",
				"population":     "molecules among the produced functions",
				"established_by": "atom/molecule classification of the parsed produced source",
			},
			true,
		},
		{
			"the authority named and the population missing",
			map[string]any{
				"skip_authority": "mechanically-established-empty-population",
				"established_by": "a mechanism",
			},
			false,
		},
		{
			"the authority named and the mechanism missing",
			map[string]any{
				"skip_authority": "mechanically-established-empty-population",
				"population":     "a population",
			},
			false,
		},
		{
			"a population and a mechanism with no authority at all",
			map[string]any{
				"population":     "a population",
				"established_by": "a mechanism",
			},
			false,
		},
		{
			"an authority nobody admitted",
			map[string]any{
				"skip_authority": "declared-unavailable-mechanism",
				"population":     "a population",
				"established_by": "a mechanism",
			},
			false,
		},
		{"no evidence at all", nil, false},
		{
			"prose that only sounds authoritative",
			map[string]any{"reason": "nothing to do here"},
			false,
		},
		{
			"counts without an authority, which is what the obligation stages record",
			map[string]any{"compositions": 1, "durable": false},
			false,
		},
	}
}

// TestPIPE163l_OneDefinitionOfAnAcceptableSkip pins the extraction itself.
func TestPIPE163l_OneDefinitionOfAnAcceptableSkip(t *testing.T) {
	for _, test := range acceptedSkipAuthorityCases() {
		t.Run(test.name, func(t *testing.T) {
			record := ledgerRecord(pipeline.StageMolecules, "molecules",
				pipeline.StateSkipped, "the run composed nothing", test.evidence)

			shared := skipCarriesAcceptedAuthority(record)
			disjunction := mechanicallyEmptyPopulationSkip(record) ||
				authorizedProfileSkip(record)

			if shared != disjunction {
				t.Fatalf("the shared predicate says %t and the disjunction it "+
					"replaces says %t: the extraction changed behaviour",
					shared, disjunction)
			}
			if shared != test.accepted {
				t.Errorf("an acceptable skip is %t here, want %t", shared,
					test.accepted)
			}
		})
	}
}

// TestPIPE163l_BothSkipAdjudicatorsComputeTheSharedPredicate is what makes the
// two consumer patches safe to land later, and separately.
//
// Each consumer is checked against the shared predicate rather than against
// the other, so a failure names which one drifted. hardGateUnavailable is
// inverted on the skipped path by construction — a skip carrying an accepted
// authority is not an unavailable gate — and the audit reads the same fact
// directly.
func TestPIPE163l_BothSkipAdjudicatorsComputeTheSharedPredicate(t *testing.T) {
	for _, test := range acceptedSkipAuthorityCases() {
		t.Run(test.name, func(t *testing.T) {
			record := ledgerRecord(pipeline.StageMolecules, "molecules",
				pipeline.StateSkipped, "the run composed nothing", test.evidence)
			shared := skipCarriesAcceptedAuthority(record)

			if unavailable := hardGateUnavailable(record); unavailable == shared {
				t.Errorf("the bundle reads this skip as an unavailable hard "+
					"gate=%t while the shared predicate accepts it=%t; on a "+
					"skipped row the two are exact opposites", unavailable,
					shared)
			}

			entry := classifySkipAuditEntry(record, pipeline.ProfileDefault)
			if entry.Authorized != shared {
				t.Errorf("the audit reads this skip as authorized=%t while "+
					"the shared predicate says %t: two adjudicators, one row, "+
					"different answers", entry.Authorized, shared)
			}
		})
	}
}

// TestPIPE163l_ANonSkippedRowIsNeverJudgedByTheSkipPredicate keeps the
// extraction from being read as wider than it is.
//
// skipCarriesAcceptedAuthority answers a question about a SKIPPED row and
// nothing else. Both consumers guard it with a state check of their own — the
// audit authorizes every non-skipped row outright, and the bundle asks about
// blocked and not-implemented separately — so a caller that reached for this
// predicate on a held row would be asking it something it does not answer.
func TestPIPE163l_ANonSkippedRowIsNeverJudgedByTheSkipPredicate(t *testing.T) {
	authoritative := map[string]any{
		"skip_authority": "mechanically-established-empty-population",
		"population":     "a population",
		"established_by": "a mechanism",
	}
	for _, state := range []pipeline.State{
		pipeline.StateSatisfied, pipeline.StateFailed,
	} {
		record := ledgerRecord(pipeline.StageMolecules, "molecules", state,
			"a verdict was reached", authoritative)
		if !classifySkipAuditEntry(record, pipeline.ProfileDefault).Authorized {
			t.Errorf("a %s row is not authorized, so the audit is judging a "+
				"row that did not decline at all", state)
		}
	}
}
