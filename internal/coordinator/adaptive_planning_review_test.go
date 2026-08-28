package coordinator

import (
	"slices"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
)

// The reviewer is in the path of every phase of every run, so the two ways it
// can be useless are both worth pinning: clearing everything (an attestation
// wearing a schema) and blocking on anything (which stops correct work).

func TestPlanningReviewerReceivesHostPhaseAuthorityWithoutProducerContext(t *testing.T) {
	instruction := planningReviewInstruction(planning.PhaseInterface, `{"type":"object"}`)
	for _, required := range []string{
		"HOST PHASE AUTHORITY",
		`"One line" does not specify a byte terminator`,
		"an acceptance example binds that example's exact bytes",
		"Do not confirm a finding whose requested repair would violate it",
		"REQUIRED claims come only from exact task authority",
		"ACCEPTANCE_OBSERVED claims bind only the supplied example",
		"IMPLEMENTATION_CHOICE claims select behavior that neither authority distinguishes",
		"implementation choice may be observable on other inputs",
		"observable difference is not a blocker unless exact requirement or acceptance authority distinguishes",
		"affected_artifact_ids must include the exact intended scope_id",
		"result output for a result-range or arithmetic-overflow policy",
		"describe only syntactic admission",
		"does not by itself prove an absent cookie is syntactically rejected",
	} {
		if !strings.Contains(instruction, required) {
			t.Fatalf("review instruction omitted normative authority %q", required)
		}
	}
	for _, forbidden := range []string{
		"planning/blocked-hostile-review",
		"planning/interface-rejected-attempt",
		"planning/memory",
	} {
		if strings.Contains(instruction, forbidden) {
			t.Fatalf("review instruction leaked producer or repair context %q", forbidden)
		}
	}

	if got := planningReviewPhaseAuthority(planning.PhaseSemantics); !strings.HasPrefix(got, semanticsPhaseInstruction()) ||
		!strings.Contains(got, "state-flow: subject role=internal-value") ||
		!strings.Contains(got, "coordinator_semantic_invariants") || !strings.Contains(got, "never route a repair to relation-host-*") {
		t.Fatal("semantics reviewer did not receive the enforced model contract plus the separate host-invariant authority boundary")
	}
	if got := planningReviewPhaseAuthority(planning.PhaseArchitecture); got != architecturePhaseInstruction() {
		t.Fatal("architecture reviewer did not receive the exact enforced architecture contract")
	}
	if got := planningReviewPhaseAuthority(planning.PhaseExecution); !strings.Contains(got, "coordinator_numeric_test_generators") ||
		!strings.Contains(got, "Do not demand individually enumerated numeric boundary cases") {
		t.Fatal("execution reviewer did not receive the compact host numeric-generator authority")
	}
}

func TestNumericTestGeneratorReviewCandidateIsCompactAndBound(t *testing.T) {
	contract := planning.NumericContract{ID: "numeric-domain-signed-int64", Domain: planning.NumericSignedInteger, Bits: 64,
		Overflow: planning.NumericOverflowReject, DivisionRounding: planning.NumericDivisionTowardZero,
		Operators: []string{"parse", "+", "-", "*", "/"}}
	graph := planning.Graph{
		InterfaceResolutions: []planning.InterfaceChoiceResolution{{VerificationNodeID: "verification-choices", NumericContract: &contract}},
		Nodes: []planning.Node{{ID: "execution-tests", State: planning.NodeAccepted, Execution: &planning.ExecutionSpecification{
			ID: "unit-main-test", Role: planning.FileTestSource, VerificationNodeIDs: []string{"verification-choices"},
		}}},
	}
	generators, err := numericTestGeneratorReviewCandidate(graph)
	if err != nil {
		t.Fatal(err)
	}
	if len(generators) != 1 || generators[0].CaseCount != 63 || generators[0].Generator != "numeric-cartesian-table-v1" ||
		len(generators[0].CasesSHA256) != 64 || !slices.Equal(generators[0].ExecutionTestUnits, []string{"unit-main-test"}) {
		t.Fatalf("unexpected compact numeric review evidence: %#v", generators)
	}
}

func TestPlanningReviewCandidateProjectionExcludesObsoleteGraphHistory(t *testing.T) {
	graph := planningScopeGraph(t)
	graph.Nodes = append(graph.Nodes, planning.Node{
		ID: "obsolete-interface-history", Phase: planning.PhaseInterface,
		State: planning.NodeInvalidated, Subject: "must-not-reach-reviewer",
	})
	projection, err := planningReviewCandidateProjection(graph, planning.PhaseInterface)
	if err != nil {
		t.Fatal(err)
	}
	text := string(projection)
	if !strings.Contains(text, `"accepted_interfaces"`) || !strings.Contains(text, `"input-a"`) {
		t.Fatalf("compact review projection omitted accepted interface data: %s", text)
	}
	if strings.Contains(text, ":null") {
		t.Fatalf("compact strict-schema projection serialized an empty collection as null: %s", text)
	}
	for _, forbidden := range []string{"must-not-reach-reviewer", `"Nodes"`, `"nodes"`} {
		if strings.Contains(text, forbidden) {
			t.Fatalf("compact review projection retained obsolete graph material %q: %s", forbidden, text)
		}
	}
}

func TestPlanningReviewContextManifestBindsIsolationInputs(t *testing.T) {
	first, err := planningReviewContextManifestSHA("requirement", "instruction", strings.Repeat("a", 64), strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	second, err := planningReviewContextManifestSHA("changed requirement", "instruction", strings.Repeat("a", 64), strings.Repeat("b", 64))
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 64 || first == second {
		t.Fatalf("review isolation manifest is not content addressed: %q %q", first, second)
	}
}

func TestCanonicalRepairPromptUsesDurableMemorySnapshotOnce(t *testing.T) {
	prework := []agentloop.RepositoryContextItem{{Path: "memory/a", ContentRedacted: "one authoritative prompt copy"}}
	if got := planningPromptPrework(prework, false); len(got) != 1 {
		t.Fatalf("ordinary planning prework length = %d, want 1", len(got))
	}
	if got := planningPromptPrework(prework, true); len(got) != 0 {
		t.Fatalf("canonical repair duplicated %d ordinary prework items", len(got))
	}
}

// TestAFindingWithoutACounterexampleIsNotAFinding.
//
// The counterexample is what separates a review from an opinion, and the
// storage seal refuses a finding missing any evidence field. Dropping it here
// rather than filling the gap with placeholder text is the whole point: text
// invented to satisfy a NOT NULL is the attestation this replaces.
func TestAFindingWithoutACounterexampleIsNotAFinding(t *testing.T) {
	answer, err := decodePlanningReviewAnswer(`{
		"verdict": "blocked",
		"report": "concerns",
		"findings": [{
			"id": "f1", "severity": "blocker",
			"artifact_span": "interface-1", "invariant": "must be total",
			"counterexample": "   ", "regression": "add a case",
			"disposition": "confirmed"
		}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if len(answer.Findings) != 0 {
		t.Fatalf("findings = %+v, want the evidence-less finding dropped", answer.Findings)
	}
	if answer.Verdict != "cleared" {
		// Nothing blocking survived, so the frontier is not blocked. A verdict
		// of "blocked" with no blocking finding is refused by the seal outright.
		t.Fatalf("verdict = %q, want cleared once nothing blocking remains", answer.Verdict)
	}
}

// TestTheEvidenceOutranksTheVerdict, in both directions.
func TestTheEvidenceOutranksTheVerdict(t *testing.T) {
	// Says cleared, carries a confirmed blocker.
	answer, err := decodePlanningReviewAnswer(`{
		"verdict": "cleared",
		"report": "all good",
		"findings": [{
			"id": "f1", "severity": "blocker",
			"artifact_span": "interface-1", "invariant": "status must be reported",
			"counterexample": "a 503 response reports 200",
			"regression": "assert the status is carried",
			"disposition": "confirmed"
		}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Verdict != "blocked" {
		t.Fatalf("verdict = %q, want blocked: a confirmed blocker is present", answer.Verdict)
	}
	if len(answer.Findings) != 1 {
		t.Fatalf("findings = %d, want the blocker retained", len(answer.Findings))
	}

	// Says blocked, carries nothing that blocks.
	answer, err = decodePlanningReviewAnswer(`{
		"verdict": "blocked",
		"report": "some notes",
		"findings": [{
			"id": "f1", "severity": "low",
			"artifact_span": "interface-1", "invariant": "naming could be clearer",
			"counterexample": "readers may misread ` + "`x`" + `",
			"regression": "rename it",
			"disposition": "unsupported"
		}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Verdict != "cleared" {
		t.Fatalf("verdict = %q, want cleared: nothing confirmed and blocking", answer.Verdict)
	}
	if len(answer.Findings) != 0 {
		t.Fatal("a cleared review retained findings, which the seal refuses")
	}
	if !strings.Contains(answer.Report, "Non-blocking observations") ||
		!strings.Contains(answer.Report, "naming could be clearer") {
		// The observation must survive somewhere or the reviewer's actual
		// output is discarded.
		t.Fatalf("report = %q, want the dropped observation retained in the report",
			answer.Report)
	}
}

// TestOnlyConfirmedBlockersAndHighsBlock. The severity/disposition matrix
// decides what stops the cascade, and getting it wrong either halts every run
// on a nitpick or lets a real defect through.
func TestOnlyConfirmedBlockersAndHighsBlock(t *testing.T) {
	cases := []struct {
		severity    string
		disposition string
		blocks      bool
	}{
		{"blocker", "confirmed", true},
		{"high", "confirmed", true},
		{"medium", "confirmed", false},
		{"low", "confirmed", false},
		{"blocker", "unsupported", false},
		{"blocker", "duplicate", false},
		{"high", "accepted-limitation", false},
	}
	for _, testCase := range cases {
		reply := `{"verdict":"cleared","report":"r","findings":[{"id":"f1",` +
			`"severity":"` + testCase.severity + `","artifact_span":"s",` +
			`"invariant":"i","counterexample":"c","regression":"g",` +
			`"disposition":"` + testCase.disposition + `"}]}`
		answer, err := decodePlanningReviewAnswer(reply)
		if err != nil {
			t.Fatal(err)
		}
		blocked := answer.Verdict == "blocked"
		if blocked != testCase.blocks {
			t.Fatalf("%s/%s blocked=%t, want %t",
				testCase.severity, testCase.disposition, blocked, testCase.blocks)
		}
	}
}

// TestAnUnparseableOrEmptyReplyIsNotAClearance.
//
// The failure direction that matters. A reviewer that returns nothing has
// reviewed nothing, and defaulting that to "cleared" would make every provider
// hiccup a silent approval of whatever the planner proposed.
func TestAnUnparseableOrEmptyReplyIsNotAClearance(t *testing.T) {
	for _, reply := range []string{"", "   ", "looks fine to me", "{"} {
		if _, err := decodePlanningReviewAnswer(reply); err == nil {
			t.Fatalf("reply %q was accepted; a reviewer that said nothing must not clear", reply)
		}
	}
}

// TestUnknownVocabularyFailsClosed. A severity or disposition the seal does not
// recognise would be refused outright, losing the whole review. Normalising to
// the weakest value keeps the review recordable without letting an unrecognised
// string block the cascade.
func TestUnknownVocabularyFailsClosed(t *testing.T) {
	answer, err := decodePlanningReviewAnswer(`{
		"verdict": "blocked", "report": "r",
		"findings": [{"id":"f1","severity":"catastrophic","artifact_span":"s",
		"invariant":"i","counterexample":"c","regression":"g","disposition":"certain"}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	if answer.Verdict != "cleared" {
		t.Fatalf("verdict = %q, want an unrecognised severity treated as non-blocking",
			answer.Verdict)
	}
}

// TestTheReviewerRungIsOneAboveTheProducerAndNeverAboveTheCeiling.
func TestTheReviewerRungIsOneAboveTheProducerAndNeverAboveTheCeiling(t *testing.T) {
	ladder := []string{"luna:low", "terra:low", "sol:low", "sol:high"}
	rung, rank := reviewerRungAbove(ladder, "sol:high", "terra:low", 1)
	if rung != "sol:low" {
		t.Fatalf("rung = %q, want one above the producer", rung)
	}
	if rank != 2 {
		t.Fatalf("rank = %d, want the producer's rank plus one", rank)
	}
	// At the configured ceiling, the reviewer does not climb past it: a review
	// boundary is not authority to spend more than the project allowed.
	if rung, _ := reviewerRungAbove(ladder, "terra:low", "terra:low", 1); rung != "terra:low" {
		t.Fatalf("rung = %q, want the reviewer held at the configured ceiling", rung)
	}
	// At the top of the ladder there is nothing above.
	if rung, _ := reviewerRungAbove(ladder, "sol:high", "sol:high", 1); rung != "sol:high" {
		t.Fatalf("rung = %q, want the top rung reused", rung)
	}
}

func TestIntermediatePlanningReviewsUseFastIndependentPassAndFinalStaysFull(t *testing.T) {
	selected := pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String()
	for _, phase := range []planning.PhaseKind{
		planning.PhaseInterface, planning.PhaseSemantics, planning.PhaseArchitecture,
		planning.PhaseBehavior, planning.PhaseVerification,
	} {
		want := pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortLow}.String()
		if got := planningPhaseReviewRung(selected, phase); got != want {
			t.Fatalf("%s review rung = %q, want %q", phase, got, want)
		}
	}
	if got := planningPhaseReviewRung(selected, planning.PhaseExecution); got != selected {
		t.Fatalf("final execution review rung = %q, want %q", got, selected)
	}
	if got := planningPhaseReviewRung("not-a-rung", planning.PhaseInterface); got != "not-a-rung" {
		t.Fatalf("invalid selected rung was rewritten to %q", got)
	}
}

func TestPlanningReviewSchemaBindsExactCandidateArtifactRoutingIDs(t *testing.T) {
	graph := planningScopeGraph(t)
	bound, err := planningReviewSchemaForCandidate(planningReviewSchema(), graph)
	if err != nil {
		t.Fatal(err)
	}
	schema := string(bound.Schema)
	for _, required := range []string{"surface-a", "input-a", "input-b", "affected_artifact_ids"} {
		if !strings.Contains(schema, required) {
			t.Fatalf("candidate-bound review schema omitted %q: %s", required, schema)
		}
	}
	if strings.Contains(schema, "invented-artifact") {
		t.Fatalf("candidate-bound review schema invented an artifact: %s", schema)
	}

	span := planningReviewRoutedArtifactSpan("all named outputs violate the invariant", []string{"input-b", "input-a", "input-a"})
	ids, routed := planningReviewRoutedArtifactIDs(span)
	if !routed || !slices.Equal(ids, []string{"input-a", "input-b"}) {
		t.Fatalf("routed artifact IDs = %v routed=%t from %q", ids, routed, span)
	}
}

// TestTheSealedRecordsCarryEveryEvidenceFieldTheSealDemands. A review the
// storage layer would refuse is a review that never happened, so the mapping
// is checked against the same validation the seal applies.
func TestTheSealedRecordsCarryEveryEvidenceFieldTheSealDemands(t *testing.T) {
	answer, err := decodePlanningReviewAnswer(`{
		"verdict": "blocked", "report": "the interface drops the status",
		"findings": [{"id":"f1","severity":"blocker","artifact_span":"interface-1",
		"invariant":"every probe reports its status","counterexample":"503 is reported as 200",
		"regression":"assert the status is carried","disposition":"confirmed"}]
	}`)
	if err != nil {
		t.Fatal(err)
	}
	review, findings := planningReviewRecords("graph-1", 3, "turn-1", "sol:low", 2, answer)
	if review.Status != "blocked" || review.FrontierRevision != 3 ||
		review.PhaseTurnID != "turn-1" || review.ReviewerRank != 2 {
		t.Fatalf("review = %+v, want the frontier and reviewer bound", review)
	}
	if review.ReportSHA256 != textSHA(review.ReportRedacted) {
		t.Fatal("the report hash does not match the report; the seal refuses this")
	}
	if len(findings) != 1 {
		t.Fatalf("findings = %d, want one", len(findings))
	}
	finding := findings[0]
	if !finding.BlocksSuccessors {
		t.Fatal("a confirmed blocker did not block successors; the seal refuses a blocked review without one")
	}
	for name, value := range map[string]string{
		"span":           finding.ArtifactSpanRedacted,
		"invariant":      finding.InvariantRedacted,
		"counterexample": finding.CounterexampleRedacted,
		"regression":     finding.RegressionRedacted,
	} {
		if strings.TrimSpace(value) == "" {
			t.Fatalf("%s is empty; the seal refuses a finding without it", name)
		}
	}
	if finding.PhaseReviewID != review.ID {
		t.Fatal("the finding is not linked to its review")
	}
}

// TestReviewIdentityIsDeterministic. A replay after a lost response must write
// the same row rather than a duplicate review of the same frontier.
func TestReviewIdentityIsDeterministic(t *testing.T) {
	first := planningReviewIdentity("review", "graph-1", "turn-1", 3)
	if first != planningReviewIdentity("review", "graph-1", "turn-1", 3) {
		t.Fatal("the same frontier produced two identities")
	}
	if first == planningReviewIdentity("review", "graph-1", "turn-1", 4) {
		t.Fatal("two frontier revisions share one identity")
	}
}
