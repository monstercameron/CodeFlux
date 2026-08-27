package coordinator

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// PIPE-164a, the consumer inventory.
//
// The envelope's value is entirely in what READS it. A typed shape that
// serializes to something hardGateUnavailable rejects, or that drops the key
// reVerificationHeldThisAttempt joins attempts on, is not an improvement — it
// is a silent regression in the one part of this system whose whole job is to
// notice silent regressions.
//
// So every durable consumer gets an entry here, and each entry proves the same
// thing: the consumer's read is SATISFIED by envelope-emitted JSON. Not that
// the consumer compiles, not that the key exists — that the actual predicate
// the actual consumer computes returns the answer it returned before.
//
// Three of the six consumers live in files this lane may not edit
// (agent_stage_delivery.go and skip_audit.go are lane A's;
// agent_decision_telemetry.go and cmd/codeflux-dev/run_report.go are
// unowned). They are pinned from here without being touched, which is the
// point of pinning from the test side: a consumer that needs a code change
// gets a REPORTED-ONLY patch rather than an edit from a lane that does not own
// it.

// envelopeLedgerRecord renders an envelope the way a stage would, through the
// same ledger path a real row takes, so what the consumers below read is what
// they would read from the database.
func envelopeLedgerRecord(
	t *testing.T, stage pipeline.Number, name string, state pipeline.State,
	detail string, evidence pipeline.StageEvidence,
) storage.PipelineStageRecord {
	t.Helper()
	return ledgerRecord(stage, name, state, detail, evidence.Flatten())
}

// TestPIPE164a_HardGateUnavailableAcceptsAnEnvelopeEmittedSkip is consumer 1.
//
// This is the load-bearing one. hardGateUnavailable decides whether a run's
// evidence bundle fails closed, and it decides it by unmarshalling the exact
// JSON tags skip_authority, population and established_by. An envelope skip
// that it rejects would fail every run that adopted the type.
func TestPIPE164a_HardGateUnavailableAcceptsAnEnvelopeEmittedSkip(t *testing.T) {
	for _, test := range []struct {
		name      string
		evidence  pipeline.StageEvidence
		available bool
	}{
		{
			"a complete empty-population skip",
			pipeline.NewEmptyPopulationSkip(
				"molecules among the produced functions",
				"atom/molecule classification of the parsed produced source"),
			true,
		},
		{
			"a skip carrying its counted population beside the triple",
			func() pipeline.StageEvidence {
				evidence := pipeline.NewEmptyPopulationSkip(
					"composition mutants over the produced molecules' wiring",
					"composition-mutation candidate discovery")
				evidence.Population = &pipeline.StagePopulation{
					Subject: "molecules", Examined: 2,
				}
				return evidence
			}(),
			true,
		},
		{
			"a skip missing its mechanism",
			pipeline.StageEvidence{Skip: &pipeline.StageSkip{
				Authority:  pipeline.SkipAuthorityEmptyPopulation,
				Population: "molecules",
			}},
			false,
		},
		{
			"an authority the closed set does not admit",
			pipeline.StageEvidence{Skip: &pipeline.StageSkip{
				Authority:     "declared-unavailable-mechanism",
				Population:    "obligations",
				EstablishedBy: "the obligation store was not attached",
			}},
			false,
		},
		{
			"no skip at all, only stage-specific keys",
			pipeline.StageEvidence{Extra: map[string]any{"molecules": 2}},
			false,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			record := envelopeLedgerRecord(t, pipeline.StageMolecules,
				"molecules", pipeline.StateSkipped, "the run composed nothing",
				test.evidence)

			accepted := !hardGateUnavailable(record)
			if accepted != test.available {
				t.Errorf("hardGateUnavailable accepts this envelope skip=%t, "+
					"want %t. Emitted JSON: %s", accepted, test.available,
					record.EvidenceJSON)
			}
			// The shared predicate and the bundle must agree, which is the
			// PIPE-163l extraction still holding under envelope-emitted rows.
			if shared := skipCarriesAcceptedAuthority(record); shared != accepted {
				t.Errorf("the shared predicate says %t and the bundle says "+
					"%t about one envelope-emitted row", shared, accepted)
			}
		})
	}
}

// TestPIPE164a_TheSkipAuditReadsAnEnvelopeEmittedSkipTheSameWay is consumer 2.
//
// The audit answers a different question from the bundle — what KIND of
// decline this was — but it must not disagree about whether the skip carried
// authority at all. That agreement is PIPE-163g's, re-asserted here over rows
// the envelope produced rather than rows a test hand-wrote.
func TestPIPE164a_TheSkipAuditReadsAnEnvelopeEmittedSkipTheSameWay(t *testing.T) {
	for _, evidence := range []pipeline.StageEvidence{
		pipeline.NewEmptyPopulationSkip("molecules", "a go/ast scan"),
		{Skip: &pipeline.StageSkip{
			Authority: pipeline.SkipAuthorityEmptyPopulation, Population: "molecules",
		}},
		{Extra: map[string]any{"reason": "nothing to do here"}},
	} {
		record := envelopeLedgerRecord(t, pipeline.StageMolecules, "molecules",
			pipeline.StateSkipped, "the run composed nothing", evidence)

		entry := classifySkipAuditEntry(record, pipeline.ProfileDefault)
		bundle := !hardGateUnavailable(record)
		if entry.Authorized != bundle {
			t.Errorf("the audit reads authorized=%t and the bundle reads "+
				"%t for one envelope-emitted row: %s", entry.Authorized,
				bundle, record.EvidenceJSON)
		}
	}
}

// TestPIPE164a_EvidenceConsistencyReconcilesEnvelopeEmittedCounts is
// consumer 3.
//
// evidence_consistency.go joins stages on decision_points,
// branching_functions and the coverage counts BY NAME, across records. Those
// names are adopted rather than renamed for exactly this reason, and this
// proves the adoption works: a contradiction it would have found in
// hand-written evidence, it still finds in envelope-emitted evidence, and a
// consistent pair still reads as consistent.
func TestPIPE164a_EvidenceConsistencyReconcilesEnvelopeEmittedCounts(t *testing.T) {
	build := func(obligationPoints, flowPoints int) []storage.PipelineStageRecord {
		obligations := pipeline.StageEvidence{Extra: map[string]any{
			"branching_functions": 4,
			"decision_points":     obligationPoints,
		}}
		flow := pipeline.StageEvidence{Extra: map[string]any{
			"decision_points":               flowPoints,
			"total_program_decision_points": 8,
			"control_flow_detail":           "the program takes 8 decision(s)",
		}}
		return []storage.PipelineStageRecord{
			envelopeLedgerRecord(t, pipeline.StageControlObligations,
				"control-obligations", pipeline.StateSatisfied, "raised",
				obligations),
			envelopeLedgerRecord(t, pipeline.StageControlFlow, "control-flow",
				pipeline.StateSatisfied, "discharged", flow),
		}
	}

	if findings := pipelineEvidenceContradictions(build(7, 7)); len(findings) != 0 {
		t.Errorf("consistent envelope-emitted counts read as a contradiction: %v",
			findings)
	}
	// And the checker is still capable of finding one, so the clean result
	// above is a measurement rather than a blind spot.
	if findings := pipelineEvidenceContradictions(build(7, 3)); len(findings) == 0 {
		t.Error("a real disagreement between two envelope-emitted rows was " +
			"not found, so this consumer has gone blind to the envelope")
	}
}

// TestPIPE164a_DecisionTelemetryGradesEnvelopeEmittedEvidence is consumer 4.
//
// agent_decision_telemetry demotes a stage's evidence strength on specific
// keys — semantic_completeness, task_intent_consistency,
// obligation_generation_completeness, mutations_unrun. Those are adopted
// spellings. This proves the grading still moves when the evidence comes out
// of the envelope, in both directions, so a "strong" grade is still earned.
func TestPIPE164a_DecisionTelemetryGradesEnvelopeEmittedEvidence(t *testing.T) {
	conclusive := pipeline.StageEvidence{Extra: map[string]any{
		"mutations_sampled":         6,
		"mutations_reached_verdict": 6,
		"mutations_unrun":           0,
		"mutations_viable":          6,
		"score_percent":             100.0,
		"survivors":                 []any{},
		"operator_counts": map[string]any{
			"comparison": 3, "arithmetic": 3,
		},
	}}
	inconclusive := pipeline.StageEvidence{Extra: map[string]any{
		"mutations_sampled":         6,
		"mutations_reached_verdict": 3,
		"mutations_unrun":           3,
		"mutations_viable":          6,
		"score_percent":             50.0,
		"survivors":                 []any{"a survivor"},
	}}

	strong := stageDecisionTelemetry(pipeline.StageAtomMutation,
		pipeline.StateSatisfied, "every mutant was caught",
		conclusive.Flatten(), "")
	weak := stageDecisionTelemetry(pipeline.StageAtomMutation,
		pipeline.StateSatisfied, "some mutants never ran",
		inconclusive.Flatten(), "")

	if strong.AssuranceStrength == weak.AssuranceStrength {
		t.Errorf("telemetry grades a conclusive and an inconclusive "+
			"envelope-emitted mutation run identically (%q), so the keys it "+
			"demotes on are no longer reaching it",
			strong.AssuranceStrength)
	}
}

// TestPIPE164a_ReVerificationStillJoinsAttemptsOnProvenBy is consumer 5.
//
// reVerificationHeldThisAttempt unmarshals a stage row into a struct whose
// field is tagged `json:"proven_by"` and decides atom admission from it. It
// needs a live database, so what is pinned here is the READ, replicated
// exactly, plus a check that the source still declares that tag — so the
// replica cannot quietly stop describing the real consumer.
func TestPIPE164a_ReVerificationStillJoinsAttemptsOnProvenBy(t *testing.T) {
	source, err := os.ReadFile("agent_stage_recall.go")
	if err != nil {
		t.Fatalf("reading the consumer: %v", err)
	}
	if !strings.Contains(string(source), "`json:\"proven_by\"`") {
		t.Fatal("reVerificationHeldThisAttempt no longer joins on a " +
			"proven_by tag; this pin now describes a consumer that does not " +
			"exist, and the adopted-key entry for proven_by is stale")
	}

	evidence := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{Subject: "atoms", Examined: 2},
		Extra: map[string]any{
			"atoms_verified": 2,
			"atoms_total":    2,
			"proven_by": map[string]any{
				"ParseAmount": []any{"TestParseAmount"},
				"SumAmounts":  []any{"TestSumAmounts"},
			},
		},
	}
	record := envelopeLedgerRecord(t, pipeline.StageAtomVerification,
		"atom-verification", pipeline.StateSatisfied, "every atom passed",
		evidence)

	// The consumer's read, replicated.
	var read struct {
		Verified map[string]any `json:"proven_by"`
	}
	if err := json.Unmarshal([]byte(record.EvidenceJSON), &read); err != nil {
		t.Fatalf("the consumer's own unmarshal fails on envelope-emitted "+
			"evidence: %v", err)
	}
	if len(read.Verified) != 2 {
		t.Errorf("the consumer reads %d verified atom(s) from an envelope "+
			"that recorded 2: %s", len(read.Verified), record.EvidenceJSON)
	}
}

// TestPIPE164a_TheAdoptedKeysAreTheKeysTheConsumersActuallyRead closes the
// loop between the envelope's exemption list and the consumers above.
//
// An adopted key is exempt from the vocabulary rules on the strength of a
// named reader. If that reader's source no longer mentions the key, the
// exemption is unearned and the key should be renamed by a wave instead. This
// checks the claim against the readers' own source, so the list cannot rot
// into a wish list.
func TestPIPE164a_TheAdoptedKeysAreTheKeysTheConsumersActuallyRead(t *testing.T) {
	readers := map[string][]string{
		"hardGateUnavailable, skip audit": {
			"agent_stage_delivery.go", "skip_audit.go",
		},
		"authorizedProfileSkip":         {"agent_stage_delivery.go"},
		"reVerificationHeldThisAttempt": {"agent_stage_recall.go"},
		"evidence_consistency":          {"evidence_consistency.go"},
		"agent_decision_telemetry":      {"agent_decision_telemetry.go"},
	}
	sources := map[string]string{}
	for _, files := range readers {
		for _, file := range files {
			if _, loaded := sources[file]; loaded {
				continue
			}
			content, err := os.ReadFile(file)
			if err != nil {
				t.Fatalf("reading %s: %v", file, err)
			}
			sources[file] = string(content)
		}
	}

	for _, key := range []string{
		"skip_authority", "population", "established_by", "profile", "reason",
		"applicability_policy_version", "proven_by", "decision_points",
		"branching_functions", "control_flow_detail", "uncovered_changed_lines",
		"semantic_completeness", "task_intent_consistency",
		"obligation_generation_completeness", "mutations_unrun",
		"score_percent", "declared_count", "commands_probed",
	} {
		reader := pipeline.AdoptedKeyReader(key)
		if reader == "" {
			t.Errorf("%q is read by a durable consumer and is not adopted, so "+
				"a wave is free to rename it out from under that reader", key)
			continue
		}
		files, known := readers[reader]
		if !known {
			t.Errorf("%q names reader %q, which this inventory cannot locate",
				key, reader)
			continue
		}
		found := false
		for _, file := range files {
			if strings.Contains(sources[file], "\""+key+"\"") {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%q is exempt from the vocabulary rules on the strength "+
				"of %s, whose source does not mention it; the exemption is "+
				"unearned and the key belongs in a rename wave", key, reader)
		}
	}
}
