package coordinator

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

func TestInterfacePhasePromptIsNarrowAndRungAgnostic(t *testing.T) {
	instruction := interfacePhaseInstruction()
	for _, prohibited := range []string{"N queens", "rung 33"} {
		if strings.Contains(strings.ToLower(instruction), strings.ToLower(prohibited)) {
			t.Fatalf("interface instruction contains rung/implementation detail %q", prohibited)
		}
	}
	for _, boundary := range []string{"Do not design algorithms", "files", "implementation steps", "never splice the clause prefix to one later list member"} {
		if !strings.Contains(instruction, boundary) {
			t.Fatalf("interface instruction omits scope boundary %q", boundary)
		}
	}
	if !json.Valid(interfacePhaseSchema().Schema) {
		t.Fatal("interface phase schema is not valid JSON")
	}
	if !strings.Contains(string(interfacePhaseSchema().Schema), `"preserved-freedom"`) || !strings.Contains(interfacePhaseInstruction(), "Use preserved-freedom") {
		t.Fatal("interface phase cannot represent requirement-silent preserved freedom")
	}
}

func TestSemanticHostInvariantsCompileOperatorSetAndConnectivity(t *testing.T) {
	input := planning.InterfaceInput{ID: "in-expression", Domain: planning.DomainOther,
		Constraints: []string{"signed integer or operator + - * /"}}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	catalog := map[string]planning.SemanticSource{
		"source-input":      {ID: "source-input", Role: "input", Text: string(raw), InterfaceNodeID: "if-1", SurfaceID: "cli"},
		"source-internal":   {ID: "source-internal", Role: "internal-value", Type: "result<integer,eval-failure>", OriginalID: "value-out-result", InterfaceNodeID: "if-1", SurfaceID: "cli"},
		"source-result":     {ID: "source-result", Role: "output", Text: `{"Domain":"integer"}`, OriginalID: "out-result", InterfaceNodeID: "if-1", SurfaceID: "cli"},
		"source-acceptance": {ID: "source-acceptance", Role: "acceptance", Text: "sample", RelatedIDs: []string{"source-result"}},
	}
	relations := []planning.SemanticRelation{
		{ID: "relation-supported-operators", Kind: "constraint", SubjectSourceID: "source-input", SourceIDs: []string{"source-input"}},
		{ID: "relation-host-supported-operators-v2", Kind: "constraint", SubjectSourceID: "source-input", SourceIDs: []string{"source-input"}},
		{ID: "relation-rpn", Kind: "constraint", SubjectSourceID: "source-input", SourceIDs: []string{"source-input"}},
		{ID: "relation-state", Kind: "state-flow", SubjectSourceID: "source-internal", SourceIDs: []string{"source-input"}, RelationIDs: []string{"relation-host-supported-operators-v2"}},
		{ID: "relation-output", Kind: "output-binding", SubjectSourceID: "source-result"},
		{ID: "relation-acceptance", Kind: "acceptance-oracle", SubjectSourceID: "source-acceptance", SourceIDs: []string{"source-result"}},
	}
	got := compileSemanticHostInvariants(catalog, relations)
	byID := map[string]planning.SemanticRelation{}
	for _, relation := range got {
		byID[relation.ID] = relation
	}
	operators := byID["relation-supported-operators"]
	if operators.Kind != "supported-operators" || !slices.Equal(operators.Operators, []string{"*", "+", "-", "/"}) {
		t.Fatalf("operator support was not retained as first-class semantic IR: %#v", operators)
	}
	if _, exists := byID["relation-host-supported-operators-v2"]; exists || slices.Contains(byID["relation-state"].RelationIDs, "relation-host-supported-operators-v2") {
		t.Fatalf("model-authored host namespace survived deterministic admission: %#v", got)
	}
	if !slices.Contains(byID["relation-state"].RelationIDs, "relation-supported-operators") {
		t.Fatalf("legacy operator dependency was not rewritten to the canonical fact: %#v", byID["relation-state"])
	}
	for relationID, dependencyID := range map[string]string{
		"relation-state": "relation-rpn", "relation-output": "relation-state", "relation-acceptance": "relation-output",
	} {
		if !slices.Contains(byID[relationID].RelationIDs, dependencyID) {
			t.Errorf("host failed to compile %s -> %s: %#v", dependencyID, relationID, byID[relationID])
		}
	}
}

func TestBlockedReviewProjectionExcludesNarrativeAndRetainsBlockingEvidence(t *testing.T) {
	projection := string(blockedReviewProjection(storage.BlockedPlanningRepair{
		ReviewID: "review-1", Phase: planning.PhaseInterface, Subject: "interface inventory",
		Report: "non-blocking narrative that must not direct a repair",
		Findings: []storage.RecordPlanningHostileReview{{
			FindingID: "finding-1", Severity: "high", Disposition: "confirmed", BlocksSuccessors: true,
			ArtifactSpanRedacted: "login status conditions", InvariantRedacted: "one request has one outcome",
			CounterexampleRedacted: "one request matches 401 and 403", RegressionRedacted: "assert one status",
		}},
	}))
	for _, required := range []string{"Only the structured confirmed blocking findings", "finding-1", "one request has one outcome"} {
		if !strings.Contains(projection, required) {
			t.Fatalf("blocked review projection omitted %q: %s", required, projection)
		}
	}
	if strings.Contains(projection, "non-blocking narrative") {
		t.Fatalf("blocked review projection retained narrative report: %s", projection)
	}
}

type recordingPlanningRepairManager struct {
	called     int
	projection []byte
	err        error
}

func (manager *recordingPlanningRepairManager) BuildProjection(context.Context, planningRepairRequest) ([]byte, error) {
	manager.called++
	return manager.projection, manager.err
}

func TestBlockedPlanningRepairProjectionUsesConfiguredManager(t *testing.T) {
	manager := &recordingPlanningRepairManager{projection: []byte(`{"manager":"transactional"}`)}
	execution := &AgentExecution{planningRepairManager: manager}

	projection, err := execution.blockedPlanningRepairProjection(t.Context(), agentScope{}, domain.RunID{}, storage.BlockedPlanningRepair{ReviewID: "review-1"})
	if err != nil {
		t.Fatal(err)
	}
	if manager.called != 1 || string(projection) != `{"manager":"transactional"}` {
		t.Fatalf("manager calls=%d projection=%s", manager.called, projection)
	}
}

func TestTransactionalPlanningRepairManagerBatchesEveryFindingExactlyOnce(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-9", Phase: planning.PhaseInterface, Subject: "interface inventory",
		Graph:  planning.Graph{Revision: 4},
		Report: "narrative must not enter repair context",
		Findings: []storage.RecordPlanningHostileReview{
			{FindingID: "finding-a", Severity: "high", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "stdout contract", InvariantRedacted: "one final terminator", CounterexampleRedacted: "two terminators", RegressionRedacted: "assert one terminator"},
			{FindingID: "finding-b", Severity: "high", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "stdout contract", InvariantRedacted: "bounded output", CounterexampleRedacted: "unbounded output", RegressionRedacted: "assert bound"},
			{FindingID: "finding-c", Severity: "high", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "sqlite store", InvariantRedacted: "durable state", CounterexampleRedacted: "state disappears", RegressionRedacted: "restart fixture"},
		},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Mode      string `json:"mode"`
		Atomicity string `json:"atomicity"`
		Groups    []struct {
			FindingIDs []string `json:"finding_ids"`
		} `json:"groups"`
		ReadyGroupIDs []string `json:"ready_group_ids"`
		ActiveGroup   *struct {
			FindingIDs []string `json:"finding_ids"`
		} `json:"active_group"`
		DeferredGroupIDs  []string                 `json:"deferred_group_ids"`
		AuthorityManifest repair.AuthorityManifest `json:"authority_manifest"`
		Authority         string                   `json:"authority"`
		Review            json.RawMessage          `json:"review"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Mode != "transactional-repair-epoch-canonical-v1" || len(decoded.Groups) != 1 || len(decoded.ReadyGroupIDs) != 1 {
		t.Fatalf("unexpected manager projection: %s", projection)
	}
	if decoded.AuthorityManifest.Hash == "" || strings.Contains(decoded.Atomicity, "whole-phase replacement") {
		t.Fatalf("projection is not candidate/authority-bound delta repair: %s", projection)
	}
	if decoded.ActiveGroup == nil || len(decoded.ActiveGroup.FindingIDs) != 3 || len(decoded.DeferredGroupIDs) != 0 || !strings.Contains(decoded.Authority, "omitted candidate items") {
		t.Fatalf("projection did not isolate one active group with preservation context: %s", projection)
	}
	counts := map[string]int{}
	for _, group := range decoded.Groups {
		for _, id := range group.FindingIDs {
			counts[id]++
		}
	}
	for _, id := range []string{"finding-a", "finding-b", "finding-c"} {
		if counts[id] != 1 {
			t.Fatalf("finding %s appears %d times: %s", id, counts[id], projection)
		}
	}
	if strings.Contains(string(decoded.Review), "narrative must not enter repair context") {
		t.Fatalf("manager retained narrative review: %s", projection)
	}
}

func TestTransactionalPlanningRepairManagerFailsClosedOnMalformedFindingSet(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	for _, repair := range []storage.BlockedPlanningRepair{
		{ReviewID: "review-empty", Phase: planning.PhaseInterface},
		{ReviewID: "review-open", Phase: planning.PhaseInterface, Findings: []storage.RecordPlanningHostileReview{{FindingID: "finding-1", Disposition: "suggested", BlocksSuccessors: true}}},
		{ReviewID: "review-duplicate", Phase: planning.PhaseInterface, Findings: []storage.RecordPlanningHostileReview{{FindingID: "finding-1", Disposition: "confirmed", BlocksSuccessors: true}, {FindingID: "finding-1", Disposition: "confirmed", BlocksSuccessors: true}}},
	} {
		if _, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: repair}); err == nil {
			t.Fatalf("malformed finding set for %s was accepted", repair.ReviewID)
		}
	}
}

func TestTransactionalPlanningRepairManagerCoalescesRepeatedFindingAcrossReviews(t *testing.T) {
	manager := newTransactionalPlanningRepairManager()
	base := storage.RecordPlanningHostileReview{FindingID: "missing-store-library-interface", Disposition: "confirmed", BlocksSuccessors: true, ArtifactSpanRedacted: "planning-frontier", InvariantRedacted: "required library boundary exists"}
	first, second := base, base
	first.ID, first.PhaseReviewID = "finding-row-a", "review-a"
	second.ID, second.PhaseReviewID = "finding-row-b", "review-b"
	projection, err := manager.BuildProjection(t.Context(), planningRepairRequest{Blocked: storage.BlockedPlanningRepair{
		ReviewID: "review-b", Phase: planning.PhaseInterface, Graph: planning.Graph{Revision: 6}, Findings: []storage.RecordPlanningHostileReview{first, second},
	}})
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Groups []struct {
			FindingIDs []string `json:"finding_ids"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(projection, &decoded); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, group := range decoded.Groups {
		for _, id := range group.FindingIDs {
			if id == base.FindingID {
				count++
			}
		}
	}
	if count != 1 {
		t.Fatalf("same semantic finding was not coalesced: %s", projection)
	}
}

func TestR38AcceptanceOnlyDelimiterWitnessDoesNotChooseGlobalGrammar(t *testing.T) {
	got := acceptanceOnlyFieldWitness("1 3", 2, false)
	if !slices.Equal(got, []string{"1", "3"}) {
		t.Fatalf("single-space acceptance witness = %v", got)
	}
	if got := acceptanceOnlyFieldWitness("1::3", 2, false); got != nil {
		t.Fatalf("ambiguous or malformed witness = %v, want nil", got)
	}
}

func TestInterfacePhaseAnswerConservesIntentIntoTypedBoundary(t *testing.T) {
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "graph", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "read one integer argument and print its square",
		RequirementSHA256: textSHA("read one integer argument and print its square")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State = planning.EvidenceAbsent
		updates[index].Screened = true
		updates[index].Confidence = 100
		updates[index].Evidence = "test screening establishes absence"
		updates[index].ContentSHA256 = textSHA(updates[index].Evidence)
		updates[index].RuleVersion = "coordinator-test-screen-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{
		Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
			Inputs: []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0,
				Cardinality: "required-one", Domain: "integer", MissingPolicy: "rejected", MalformedPolicy: "rejected", Evidence: []string{"one integer argument"}}},
			Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"print its square"}}}}},
		Evidence: "the requirement says one integer argument and print",
	})
	if err != nil {
		t.Fatal(err)
	}
	if proposed.Revision != frontier.Revision+1 || len(proposed.Dispositions) != 1 ||
		proposed.Nodes[len(proposed.Nodes)-1].Interface.Surfaces[0].Inputs[0].Transport != planning.TransportArgv {
		t.Fatalf("unexpected interface frontier: %+v", proposed)
	}
	corrected, err := applyInterfacePhaseAnswer(proposed, interfacePhaseAnswer{
		Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
			Inputs: []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0,
				Cardinality: "required-one", Domain: "integer", MissingPolicy: "rejected", MalformedPolicy: "rejected", Evidence: []string{"one integer argument"}}},
			Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"print its square"}}}}},
		Evidence: "the requirement says one integer argument and print",
	})
	if err != nil {
		t.Fatalf("correct interface proposal: %v", err)
	}
	if corrected.Nodes[len(corrected.Nodes)-2].State != planning.NodeInvalidated ||
		corrected.Obligations[len(corrected.Obligations)-2].State != planning.ObligationSuperseded ||
		len(corrected.Nodes[len(corrected.Nodes)-1].InputObligationIDs) != 2 {
		t.Fatalf("interface correction did not supersede the refused artifact: %+v", corrected)
	}
}

func TestAdaptivePlanningRouteHonorsProfileFloor(t *testing.T) {
	settings := pipeline.DefaultSettings()
	route, rank, err := adaptivePlanningRoute(settings, "rename a helper", 3)
	if err != nil || rank < 3 || route.Rung != settings.ModelLadder[2] {
		t.Fatalf("adaptive route = %+v rank=%d err=%v", route, rank, err)
	}
}

func TestAdaptivePlanningActivationModesAgree(t *testing.T) {
	for _, test := range []struct {
		value       string
		enabled     bool
		fullAttempt bool
	}{
		// Unset selects the cascaded planner. An explicit false value retains
		// the single-shot control arm for comparisons and recovery.
		{"", true, false},
		{"0", false, false}, {"false", false, false}, {"no", false, false},
		{"off", false, false}, {"1", true, false},
		{"true", true, false}, {"yes", true, false},
		{"interface", true, false}, {"semantics", true, false}, {"architecture", true, false},
		{"behavior", true, false}, {"verification", true, false}, {"execution", true, false}, {"full", true, true},
		{" FULL ", true, true},
	} {
		t.Run(strings.TrimSpace(test.value), func(t *testing.T) {
			t.Setenv(adaptivePlanningStageAuditEnvironment, test.value)
			if got := adaptivePlanningStageAuditEnabled(); got != test.enabled {
				t.Fatalf("enabled = %t, want %t for %q", got, test.enabled, test.value)
			}
			if got := adaptivePlanningFullAttemptEnabled(); got != test.fullAttempt {
				t.Fatalf("full = %t, want %t for %q", got, test.fullAttempt, test.value)
			}
			if adaptivePlanningFullAttemptEnabled() && !adaptivePlanningStageAuditEnabled() {
				t.Fatal("full-attempt mode bypasses adaptive planning activation")
			}
		})
	}
}

func TestAdaptivePlanningActivationRejectsUnknownNonemptyMode(t *testing.T) {
	t.Setenv(adaptivePlanningStageAuditEnvironment, "archtecture")
	if _, enabled, err := adaptivePlanningStageAuditMode(); err == nil || enabled || !strings.Contains(err.Error(), "unsupported phase") {
		t.Fatalf("unknown mode parsed as enabled=%t err=%v", enabled, err)
	}
	if adaptivePlanningStageAuditEnabled() {
		t.Fatal("unknown mode silently enabled or selected a fallback")
	}
}

func TestAdaptivePlanningBooleanAliasesDoNotAssertAPhase(t *testing.T) {
	for _, value := range []string{"1", "true", "yes"} {
		t.Run(value, func(t *testing.T) {
			t.Setenv(adaptivePlanningStageAuditEnvironment, value)
			mode, enabled, err := adaptivePlanningStageAuditMode()
			if err != nil || !enabled || mode != "" {
				t.Fatalf("mode=%q enabled=%t err=%v; want enabled with no phase assertion", mode, enabled, err)
			}
		})
	}
}

func TestAdaptivePlanningOnlyModeIsAnExplicitBoolean(t *testing.T) {
	for _, test := range []struct {
		value string
		want  bool
	}{
		{"", false}, {"0", false}, {"off", false},
		{"1", true}, {"true", true}, {" ON ", true},
	} {
		t.Run(strings.TrimSpace(test.value), func(t *testing.T) {
			t.Setenv(adaptivePlanningOnlyEnvironment, test.value)
			got, err := adaptivePlanningOnlyMode()
			if err != nil || got != test.want {
				t.Fatalf("planner-only=%t err=%v, want %t for %q", got, err, test.want, test.value)
			}
		})
	}
	t.Setenv(adaptivePlanningOnlyEnvironment, "sometimes")
	if _, err := adaptivePlanningOnlyMode(); err == nil {
		t.Fatal("unknown planner-only boolean was accepted")
	}
}

func TestPlanningProviderDispatchSplitsModelAndEffort(t *testing.T) {
	identity := providers.ModelIdentity{Model: pipeline.ModelSol}
	rung, err := planningProviderDispatch(planningRoute{Rung: pipeline.ModelSol + ":low"}, identity)
	if err != nil || rung.Model != pipeline.ModelSol || rung.Effort != pipeline.EffortLow {
		t.Fatalf("dispatch rung=%+v err=%v", rung, err)
	}
	if _, err := planningProviderDispatch(planningRoute{Rung: pipeline.ModelSol + ":low"}, providers.ModelIdentity{Model: pipeline.ModelTerra}); err == nil {
		t.Fatal("provider model drift was accepted")
	}
	for _, invalid := range []string{pipeline.ModelSol, pipeline.ModelSol + ":LOW", " " + pipeline.ModelSol + ":low", pipeline.ModelSol + ":low:extra"} {
		if _, err := planningProviderDispatch(planningRoute{Rung: invalid}, identity); err == nil {
			t.Fatalf("invalid rung %q was accepted", invalid)
		}
	}
}

func TestAuthenticatePlanningProviderTurnRejectsProvenanceDrift(t *testing.T) {
	identity := providers.ModelIdentity{Provider: providers.ProviderIdentity{Adapter: "codex-exec", Provider: "openai-codex"}, Model: pipeline.ModelSol, Revision: "rev"}
	prepared := agentloop.PreparedModelPrompt{ProviderPromptRedacted: "provider", ReplayPromptRedacted: "replay", SchemaRedactedJSON: `{"type":"object"}`}
	reply := `{"ok":true}`
	turn := agentloop.ModelTurn{
		Model: identity, MessageRedacted: reply,
		PromptEvidence:   agentloop.ModelPromptEvidence{ProviderPromptRedacted: prepared.ProviderPromptRedacted, ReplayPromptRedacted: prepared.ReplayPromptRedacted, SchemaRedactedJSON: prepared.SchemaRedactedJSON, ReplyRedacted: reply, ProviderEventRedacted: `{"type":"turn.completed"}`},
		PromptProvenance: agentloop.ModelPromptProvenance{ProviderPromptSHA256: textSHA(prepared.ProviderPromptRedacted), ReplayPromptSHA256: textSHA(prepared.ReplayPromptRedacted), SchemaSHA256: textSHA(prepared.SchemaRedactedJSON), ReplySHA256: textSHA(reply), Source: "provider", Effort: pipeline.EffortLow},
	}
	rung := pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortLow}
	if err := authenticatePlanningProviderTurn(turn, prepared, identity, rung); err != nil {
		t.Fatalf("valid provenance rejected: %v", err)
	}
	tests := []struct {
		name string
		edit func(*agentloop.ModelTurn)
	}{
		{"effort", func(v *agentloop.ModelTurn) { v.PromptProvenance.Effort = pipeline.EffortHigh }},
		{"model", func(v *agentloop.ModelTurn) { v.Model.Model = pipeline.ModelTerra }},
		{"source", func(v *agentloop.ModelTurn) { v.PromptProvenance.Source = "invented" }},
		{"prompt-body", func(v *agentloop.ModelTurn) { v.PromptEvidence.ProviderPromptRedacted = "drift" }},
		{"reply-hash", func(v *agentloop.ModelTurn) { v.PromptProvenance.ReplySHA256 = strings.Repeat("0", 64) }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			candidate := turn
			test.edit(&candidate)
			if err := authenticatePlanningProviderTurn(candidate, prepared, identity, rung); err == nil {
				t.Fatal("provenance drift was accepted")
			}
		})
	}
	replay := turn
	replay.PromptProvenance.Source = "prompt-audit-replay"
	if err := authenticatePlanningProviderTurn(replay, prepared, identity, rung); err == nil {
		t.Fatal("replay without capture key was accepted")
	}
	replay.PromptProvenance.CaptureKey = strings.Repeat("a", 64)
	if err := authenticatePlanningProviderTurn(replay, prepared, identity, rung); err != nil {
		t.Fatalf("authenticated replay rejected: %v", err)
	}
}

func TestInterfaceSchemaRepresentsMultipleSurfacesAndRejectsUnknownFields(t *testing.T) {
	raw := `{"interfaces":[{"id":"if-api","kind":"api","inputs":[{"id":"in-id","name":"id","transport":"api-field","position":-1,"key":"id","cardinality":"required-one","domain":"uuid","constraints":[],"missing_policy":"unspecified","malformed_policy":"unspecified","evidence":["id field"]}],"outputs":[{"id":"out-body","channel":"http-body","domain":"json","cardinality":"required-one","framing":"one response","condition":"success","additional_output_policy":"unspecified","terminator_policy":"unspecified","constraints":[],"evidence":["JSON response"]}],"statuses":[{"id":"status-ok","condition":"success","policy":"200","evidence":["returns 200"]}],"unresolved":[]},{"id":"if-event","kind":"event","inputs":[],"outputs":[],"statuses":[],"unresolved":[{"id":"unresolved-failure","field":"failure policy","class":"implementation-choice","constraint":"must not contradict requested event behavior"}]}],"evidence":"API and event are explicit","inapplicable_reason":""}`
	answer, err := decodeInterfacePhaseAnswer(raw)
	if err != nil || len(answer.Interfaces) != 2 {
		t.Fatalf("multi-interface decode = %+v err=%v", answer, err)
	}
	if _, err := decodeInterfacePhaseAnswer(strings.Replace(raw, `"inapplicable_reason":""`, `"inapplicable_reason":"","surprise":true`, 1)); err == nil {
		t.Fatal("unknown field accepted")
	}
}

func TestInterfaceEvidenceRequiresExactFragmentsAndExplicitCLICoverage(t *testing.T) {
	requirement := "N is its first command-line argument. Print only the count on one line.\n\n<<<ACCEPTANCE\nargs: 10\nexpected:\n724\n>>>"
	answer := interfacePhaseAnswer{Evidence: "read a header on the first line", Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-n", Name: "N", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", Constraints: []string{"acceptance args: 10"}, MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"first command-line argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-count", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "only one line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Constraints: []string{"10 maps to 724"}, Evidence: []string{"Print only the count on one line"}}}}}}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatal(err)
	}
	answer.Interfaces[0].Inputs[0].Evidence = []string{`"first command-line argument"`}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("quoted exact evidence rejected: %v", err)
	}
	answer.Interfaces[0].Inputs[0].Evidence = []string{`args: 10\nexpected:\n724`}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("escaped exact multiline evidence rejected: %v", err)
	}
	answer.Interfaces[0].Inputs[0].Evidence = []string{"an integer flag"}
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("invented evidence accepted")
	}
}

func TestRequiredInputDoesNotAuthorizeMissingInputRejection(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-n", Name: "N", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "rejected", MalformedPolicy: "unspecified", Evidence: []string{"N is its first command-line argument"}}}}}}
	normalized := normalizeInterfaceUncertainty("N is its first command-line argument", answer)
	if normalized.Interfaces[0].Inputs[0].MissingPolicy != "unspecified" {
		t.Fatal("required successful input authorized missing-input rejection")
	}
	if !cliCategoryCovered(normalized.Interfaces[0], "missing") {
		t.Fatal("missing-input implementation choice was not retained")
	}
}

func TestUnsupportedPolicyCanDecodeBeforeCoordinatorNormalization(t *testing.T) {
	raw := `{"interfaces":[{"id":"if-cli","kind":"cli","inputs":[{"id":"in-capacity","name":"capacity","transport":"stdin","position":-1,"key":"first line","cardinality":"required-one","domain":"integer","constraints":[],"missing_policy":"rejected","malformed_policy":"unspecified","evidence":["reads a capacity on the first line"]}],"outputs":[],"statuses":[],"unresolved":[{"id":"unresolved-malformed-input","field":"malformed input behavior","class":"implementation-choice","constraint":"must not contradict requested behavior"},{"id":"unresolved-range","field":"range and sign constraints","class":"implementation-choice","constraint":"must not contradict requested behavior"},{"id":"unresolved-extra-arguments","field":"extra argument behavior","class":"implementation-choice","constraint":"must not contradict requested behavior"},{"id":"unresolved-error-channel","field":"error channel behavior","class":"implementation-choice","constraint":"must not contradict requested behavior"},{"id":"unresolved-exit-status","field":"exit status behavior","class":"implementation-choice","constraint":"must not contradict requested behavior"}]}],"evidence":"stdin capacity","inapplicable_reason":""}`
	answer, err := decodeInterfacePhaseAnswer(raw)
	if err != nil {
		t.Fatalf("structurally valid proposal was rejected before normalization: %v", err)
	}
	answer = normalizeInterfaceUncertainty("reads a capacity on the first line", answer)
	if got := answer.Interfaces[0].Inputs[0].MissingPolicy; got != "unspecified" {
		t.Fatalf("unsupported missing policy survived normalization: %q", got)
	}
	if err := validateInterfaceEvidence("reads a capacity on the first line", answer); err != nil {
		t.Fatalf("normalized proposal was rejected: %v", err)
	}
}

func TestStdinAcceptanceBindsRawPayloadAndCoupledRecordGrammar(t *testing.T) {
	requirement := "read a header on the first line and then one record per line as an integer and a name separated by a space; print only the result on one line\n\n<<<ACCEPTANCE\nstdin: 2\\n7 a\\n8 b\\n\nexpected:\n15\n>>>"
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "graph-stdin", RepositoryRevision: "repo", RequirementRevision: 1, RequirementBody: requirement, RequirementSHA256: textSHA(requirement)})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for i := range updates {
		updates[i].State = planning.EvidenceAbsent
		updates[i].Screened = true
		updates[i].Confidence = 100
		updates[i].Evidence = "test screening establishes absence"
		updates[i].ContentSHA256 = textSHA(updates[i].Evidence)
		updates[i].RuleVersion = "test"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	answer := interfacePhaseAnswer{Evidence: "read a header on the first line", Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-header", Name: "header", Transport: "stdin", Position: -1, Key: "first line", Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"a header on the first line"}},
			{ID: "in-number", Name: "number", Transport: "stdin", Position: -1, Key: "record field 1", Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"integer and a name separated by a space"}},
			{ID: "in-name", Name: "name", Transport: "stdin", Position: -1, Key: "record field 2", Cardinality: "repeated", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"integer and a name separated by a space"}},
		},
		Outputs: []interfaceOutputAnswer{{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print only the result on one line"}}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{"first line and then one record per line"}, Segments: []interfaceGrammarSegmentAnswer{
			{ID: "segment-header", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-header"}, FieldDelimiter: "none", RecordDelimiter: "line", Evidence: []string{"header on the first line"}},
			{ID: "segment-records", Order: 1, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-number", "in-name"}, FieldDelimiter: "space", RecordDelimiter: "line", Evidence: []string{"one record per line as an integer and a name separated by a space"}},
		}}},
	}}}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	proposed, err := applyInterfacePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	spec := proposed.Nodes[len(proposed.Nodes)-1].Interface
	if len(spec.AcceptanceVectors) != 1 || spec.AcceptanceVectors[0].RawInput == nil || spec.AcceptanceVectors[0].RawInput.Value != "2\n7 a\n8 b\n" {
		t.Fatalf("raw stdin binding = %+v", spec.AcceptanceVectors)
	}
	if got := spec.AcceptanceVectors[0].OutputBindings[0].Value; got != "15" {
		t.Fatalf("exact output = %q", got)
	}
	segment := spec.Surfaces[0].Grammars[0].Segments[1]
	if !slices.Equal(segment.InputIDs, []string{"in-number", "in-name"}) || segment.FieldDelimiter != "space" {
		t.Fatalf("coupled record = %+v", segment)
	}
	catalog := planning.InterfaceSemanticCatalog("if-inventory", *spec)
	relations := []semanticRelationAnswer{}
	for id, source := range catalog {
		if source.Role == "segment" && len(source.RelatedIDs) > 1 {
			relations = append(relations, semanticRelationAnswer{ID: "relation-record-fields", Kind: "coupled-record", SubjectSourceID: id, SourceIDs: append([]string(nil), source.RelatedIDs...)})
		}
		if source.Role == "acceptance" {
			for outputID, output := range catalog {
				if output.Role == "output" {
					inputID := ""
					for candidateID, candidate := range catalog {
						if candidate.Role == "input" {
							inputID = candidateID
							break
						}
					}
					relations = append(relations,
						semanticRelationAnswer{ID: "relation-output", Kind: "state-flow", SubjectSourceID: outputID, SourceIDs: []string{inputID}},
						semanticRelationAnswer{ID: "relation-output-binding", Kind: "output-binding", SubjectSourceID: outputID, RelationIDs: []string{"relation-output"}},
						semanticRelationAnswer{ID: "relation-acceptance-output", Kind: "acceptance-oracle", SubjectSourceID: id, SourceIDs: []string{outputID}, RelationIDs: []string{"relation-output-binding"}})
					break
				}
			}
		}
	}
	semantics, err := applySemanticsPhaseAnswer(proposed, semanticsPhaseAnswer{Relations: relations})
	if err != nil {
		t.Fatal(err)
	}
	semanticSpec := semantics.Nodes[len(semantics.Nodes)-1].Semantics
	for index := range semanticSpec.Transitions {
		if strings.Contains(semanticSpec.Transitions[index].SourceID, "segment-segment-records") {
			semanticSpec.Transitions[index].Reads[0], semanticSpec.Transitions[index].Reads[1] = semanticSpec.Transitions[index].Reads[1], semanticSpec.Transitions[index].Reads[0]
		}
	}
	if err := semantics.Validate(); err == nil {
		t.Fatal("persisted semantics accepted reversed coupled-field reads")
	}
}

func TestRepeatedRecordEvidenceDoesNotLeakIntoFixedHeader(t *testing.T) {
	requirement := "The first line holds the number of tasks. Then one dependency per line as two task numbers separated by a space."
	answer := interfacePhaseAnswer{Evidence: requirement, Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-count", Name: "number of tasks", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"The first line holds the number of tasks."}},
			{ID: "in-first", Name: "first task number", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one dependency per line as two task numbers separated by a space"}},
			{ID: "in-second", Name: "second task number", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one dependency per line as two task numbers separated by a space"}},
		},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", LineEndingPolicy: "unspecified", FinalTerminatorPolicy: "unspecified", Evidence: []string{requirement}, Segments: []interfaceGrammarSegmentAnswer{
			{ID: "segment-count", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Packing: "fields-once", InputIDs: []string{"in-count"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed", Evidence: []string{"The first line holds the number of tasks."}},
			{ID: "segment-dependencies", Order: 1, Cardinality: "repeated", OccurrencePolicy: "unspecified", Packing: "fields-once", InputIDs: []string{"in-first", "in-second"}, FieldDelimiter: "space", RecordDelimiter: "line", Termination: "eof", Evidence: []string{"one dependency per line as two task numbers separated by a space"}},
		}}},
	}}}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("later repeated-record evidence leaked into fixed header: %v", err)
	}
}

func TestAggregateInterfacePoliciesYieldToCanonicalLeafScopes(t *testing.T) {
	surface := interfaceAnswer{ID: "if-cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-first"}, {ID: "in-second"},
		},
		Outputs: []interfaceOutputAnswer{
			{ID: "out-first"}, {ID: "out-second"},
		},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-pair", InputIDs: []string{"in-first", "in-second"}}}}},
		Unresolved: []interfaceUnresolvedAnswer{
			{ID: "aggregate-range", ScopeID: "segment-pair", PolicyKind: "range"},
			{ID: "first-range", ScopeID: "in-first", PolicyKind: "range"},
			{ID: "second-range", ScopeID: "in-second", PolicyKind: "range"},
			{ID: "aggregate-output", ScopeID: "if-cli", PolicyKind: "output-terminator"},
			{ID: "first-output", ScopeID: "out-first", PolicyKind: "output-terminator"},
			{ID: "second-output", ScopeID: "out-second", PolicyKind: "output-terminator"},
		},
	}
	removeShadowedAggregateInterfacePolicies(&surface)
	if len(surface.Unresolved) != 4 {
		t.Fatalf("unresolved = %+v, want only exact per-field/per-output leaves", surface.Unresolved)
	}
	for _, value := range surface.Unresolved {
		if value.ScopeID == "segment-pair" || value.ScopeID == "if-cli" {
			t.Fatalf("aggregate policy survived canonical leaves: %+v", value)
		}
	}
}

func TestStdinGrammarGroundsQualifiedFieldNamesAndRepetition(t *testing.T) {
	requirement := "one item per line as a weight and a value separated by a space"
	base := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-weight", Name: "item weight", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"a weight"}},
		{ID: "in-value", Name: "item value", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"a value"}},
	}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{requirement}, Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-items", Order: 0, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-weight", "in-value"}, FieldDelimiter: "space", RecordDelimiter: "line", Evidence: []string{requirement}}}}}}}}
	if err := validateInterfaceEvidence(requirement, base); err != nil {
		t.Fatalf("qualified faithful names rejected: %v", err)
	}
	reversed := base
	reversed.Interfaces = append([]interfaceAnswer(nil), base.Interfaces...)
	reversed.Interfaces[0].Grammars = []interfaceGrammarAnswer{base.Interfaces[0].Grammars[0]}
	reversed.Interfaces[0].Grammars[0].Segments = []interfaceGrammarSegmentAnswer{base.Interfaces[0].Grammars[0].Segments[0]}
	reversed.Interfaces[0].Grammars[0].Segments[0].InputIDs = []string{"in-value", "in-weight"}
	if err := validateInterfaceEvidence(requirement, reversed); err == nil {
		t.Fatal("reversed field order accepted")
	}
	nonrepeated := base
	nonrepeated.Interfaces = append([]interfaceAnswer(nil), base.Interfaces...)
	nonrepeated.Interfaces[0].Grammars = []interfaceGrammarAnswer{base.Interfaces[0].Grammars[0]}
	nonrepeated.Interfaces[0].Grammars[0].Segments = []interfaceGrammarSegmentAnswer{base.Interfaces[0].Grammars[0].Segments[0]}
	nonrepeated.Interfaces[0].Grammars[0].Segments[0].Cardinality = "required-one"
	if err := validateInterfaceEvidence(requirement, nonrepeated); err == nil {
		t.Fatal("one-record-per-line evidence accepted required-one cardinality")
	}
}

func TestInterfaceFieldOrderAllowsOnlyNeutralOrdinalSlotsForUnnamedTuple(t *testing.T) {
	evidence := "describes one reference as two object numbers separated by a space"
	ids := []string{"in-first", "in-second"}
	if !interfaceFieldOrderGrounded(ids, map[string]string{
		"in-first": "first object number", "in-second": "second object number",
	}, evidence) {
		t.Fatal("neutral ordinal slots did not preserve the requirement's physical tuple order")
	}
	if interfaceFieldOrderGrounded(ids, map[string]string{
		"in-first": "referencing object number", "in-second": "referenced object number",
	}, evidence) {
		t.Fatal("ungrounded source/target semantics were accepted as physical tuple order")
	}
}

func TestFirstLineEvidenceDoesNotBleedAcrossGrammarSegments(t *testing.T) {
	surface := interfaceAnswer{Inputs: []interfaceInputAnswer{
		{ID: "in-count", Evidence: []string{"The first line holds the number of objects"}},
		{ID: "in-reference", Evidence: []string{"Each following line describes one reference"}},
	}}
	count := interfaceGrammarSegmentAnswer{InputIDs: []string{"in-count"}, Evidence: []string{"The first line holds the number of objects"}}
	reference := interfaceGrammarSegmentAnswer{InputIDs: []string{"in-reference"}, Evidence: []string{"Each following line describes one reference"}}
	if !strings.Contains(interfaceSegmentLocalEvidence(surface, count), "first line") {
		t.Fatal("count segment lost its local position evidence")
	}
	if strings.Contains(interfaceSegmentLocalEvidence(surface, reference), "first line") {
		t.Fatal("first-line authority leaked into a later segment")
	}
}

func TestCanonicalPolicyCollisionPreservesUnrelatedLeaves(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:   []interfaceInputAnswer{{ID: "in-value", Transport: "stdin", Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified"}},
		Statuses: []interfaceStatusAnswer{{ID: "status-completion"}},
		Unresolved: []interfaceUnresolvedAnswer{
			{ID: "provider-exit", ScopeID: "status-completion", PolicyKind: "exit-status", Class: "blocking-ambiguity", Constraint: "provider prose"},
			{ID: "reference-direction", ScopeID: "in-value", PolicyKind: "other", Class: "implementation-choice", Constraint: "preserve acceptance"},
		},
	}}}
	normalized := normalizeInterfaceUncertainty("", answer).Interfaces[0].Unresolved
	if slices.ContainsFunc(normalized, func(value interfaceUnresolvedAnswer) bool { return value.ID == "unresolved-overflow" }) {
		t.Fatal("canonical collision was misreported as overflow")
	}
	if !slices.ContainsFunc(normalized, func(value interfaceUnresolvedAnswer) bool { return value.ID == "reference-direction" }) {
		t.Fatal("unrelated unresolved policy was erased")
	}
	got := 0
	for _, value := range normalized {
		if value.ScopeID == "if-cli" && value.PolicyKind == "exit-status" {
			got++
		}
	}
	if got != 1 {
		t.Fatalf("canonical exit-status leaves=%d, want 1", got)
	}
}

func TestAcceptanceConstrainedInterpretationAndOccurrenceDoNotBlockUser(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Unresolved: []interfaceUnresolvedAnswer{
		{ID: "direction", ScopeID: "segment-pair", PolicyKind: "other", Class: "blocking-ambiguity", Constraint: "interpretation must produce the retained acceptance result"},
		{ID: "empty-values", ScopeID: "in-values", PolicyKind: "occurrence", Class: "blocking-ambiguity", Constraint: "the acceptance contains one value"},
	}}}}
	values := normalizeInterfaceUncertainty("", answer).Interfaces[0].Unresolved
	for _, id := range []string{"direction", "empty-values"} {
		found := false
		for _, candidate := range values {
			if candidate.ID == id {
				found = true
				if candidate.Class != "implementation-choice" {
					t.Fatalf("%s class=%s", id, candidate.Class)
				}
			}
		}
		if !found {
			t.Fatalf("missing %s", id)
		}
	}
}

func TestNeutralReferenceTupleRetainsOneDirectionChoice(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{
			ID: "segment-references", InputIDs: []string{"in-first", "in-second"},
			Evidence: []string{"describes one reference as two object numbers separated by a space"},
		}}}},
	}}}
	values := normalizeInterfaceUncertainty("", answer).Interfaces[0].Unresolved
	count := 0
	for _, value := range values {
		if value.ID == "unresolved-reference-direction" {
			count++
			if value.ScopeID != "segment-references" || value.Class != "implementation-choice" {
				t.Fatalf("direction choice = %+v", value)
			}
		}
	}
	if count != 1 {
		t.Fatalf("direction choices=%d, want 1: %+v", count, values)
	}
}

func TestExplicitReferenceDirectionNeedsNoChoice(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{
			ID: "segment-references", InputIDs: []string{"in-first", "in-second"},
			Evidence: []string{"one reference as two task numbers meaning the first must finish before the second starts"},
		}}}},
	}}}
	values := normalizeInterfaceUncertainty("", answer).Interfaces[0].Unresolved
	if slices.ContainsFunc(values, func(value interfaceUnresolvedAnswer) bool { return value.ID == "unresolved-reference-direction" }) {
		t.Fatalf("explicit direction acquired an unresolved choice: %+v", values)
	}
}

func TestExecutionRequiresDirectionDiscriminatingReferenceTest(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
		Surfaces: []planning.InterfaceSurface{{Unresolved: []planning.InterfaceUnresolved{{ID: "unresolved-reference-direction"}}}},
		AcceptanceVectors: []planning.InterfaceAcceptanceVector{{RawInput: &planning.InterfaceAcceptanceRawInput{Value: "6\n1 2\n2 3\n4 5\n?\n1\n"}, RawOutput: &planning.InterfaceAcceptanceRawOutput{
			// PIPE-148u. Channel and ExactOracle are not decoration here.
			// planning.validInterfaceSpecification REFUSES a vector whose
			// RawOutput lacks either one, so a value-only raw output cannot
			// exist in any frontier the system would store; only a hand-built
			// struct can carry that shape. The fixture was the thing that was
			// wrong, not executionRequiredTests -- relaxing the guard would
			// have made it bind a transcript from a shape nothing can produce.
			Channel: "stdout", Value: "3 3", Bytes: "3 3", Terminator: "none", ExactOracle: true,
		}}},
	}}}}
	tests := executionRequiredTests(frontier)
	if !slices.Contains(tests, "stdin \"2\\n1 2\\n?\\n1\\n\" must produce stdout \"2 0\"") {
		t.Fatalf("direction-discriminating required test missing: %v", tests)
	}
	if len(tests) != 2 {
		t.Fatalf("required tests = %v, want acceptance plus direction discriminator", tests)
	}
}

func TestR38SingleOutputAcceptanceBecomesAnExecutionRequiredTest(t *testing.T) {
	answer := interfaceAnswer{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-count", Transport: "stdin", Domain: "integer"}},
		Outputs: []interfaceOutputAnswer{{ID: "out-time", Channel: "stdout", Domain: "integer"}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{
			ID: "segment-count", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one",
			RecordDelimiter: "line", FieldDelimiter: "none", Packing: "fields-once", Termination: "fixed",
			InputIDs: []string{"in-count"},
		}}}},
	}
	vector, ok := acceptanceCandidate(acceptanceExample{Stdin: "4\n", Expected: "8"}, answer)
	if !ok || vector.RawOutput == nil || vector.RawOutput.Value != "8" || !vector.RawOutput.ExactOracle {
		t.Fatalf("single-output acceptance omitted exact raw stdout: ok=%v vector=%+v", ok, vector)
	}
	frontier := planning.Graph{Nodes: []planning.Node{{State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
		AcceptanceVectors: []planning.InterfaceAcceptanceVector{vector},
	}}}}
	tests := executionRequiredTests(frontier)
	if !slices.Contains(tests, "stdin \"4\\n\" must produce stdout \"8\"") {
		t.Fatalf("R38 acceptance required test missing: %v", tests)
	}
}

func TestR38LegacySingleOutputBindingStillBecomesARequiredTest(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
		AcceptanceVectors: []planning.InterfaceAcceptanceVector{{
			RawInput:       &planning.InterfaceAcceptanceRawInput{Value: "4\n"},
			OutputBindings: []planning.InterfaceAcceptanceOutput{{OutputID: "out-time", Value: "8"}},
		}},
	}}}}
	tests := executionRequiredTests(frontier)
	if !slices.Contains(tests, "stdin \"4\\n\" must produce stdout \"8\"") {
		t.Fatalf("legacy R38 acceptance required test missing: %v", tests)
	}
}

func TestR38ExecutionChoicesAndRequiredTestsAreConcrete(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{State: planning.NodeAccepted, Semantics: &planning.ProgramSemanticsSpecification{
		Relations: []planning.SemanticRelation{
			{ID: "relation-task-duration", Kind: "coupled-record"},
			{ID: "relation-dependency-order", Kind: "constraint"},
			{ID: "relation-earliest-completion", Kind: "objective"},
		},
	}}}}
	for _, test := range []struct {
		choice planning.InterfaceUnresolved
		want   string
	}{
		{planning.InterfaceUnresolved{ID: "unresolved-task-duration-domain", ScopeID: "in-task-duration", PolicyKind: "other"}, "nonnegative base-10 signed-64"},
		{planning.InterfaceUnresolved{ID: "unresolved-task-duration-malformed", ScopeID: "in-task-duration", PolicyKind: "malformed"}, "closed range 0 through MaxInt64"},
		{planning.InterfaceUnresolved{ID: "unresolved-task-number-range", ScopeID: "in-task-number", PolicyKind: "range"}, "1 through the declared task count"},
		{planning.InterfaceUnresolved{ID: "unresolved-task-record-delimiter", ScopeID: "segment-task-records", PolicyKind: "field-delimiter"}, "exactly one ASCII space"},
		{planning.InterfaceUnresolved{ID: "unresolved-dependency-slot-semantics", ScopeID: "segment-dependencies", PolicyKind: "other"}, "first task endpoint"},
		{planning.InterfaceUnresolved{ID: "unresolved-task-record-occurrence", ScopeID: "segment-task-records", PolicyKind: "occurrence"}, "exactly the declared task count"},
	} {
		if got := implementationChoiceDecision(frontier, test.choice); !strings.Contains(got, test.want) {
			t.Errorf("decision for %s = %q, want %q", test.choice.ID, got, test.want)
		}
	}
	tests := executionRequiredTests(frontier)
	for _, want := range []string{"disconnected longest task", "malformed duration", "negative duration", "task-count parse overflow", "task identifier parse overflow", "critical-path accumulation overflow"} {
		if !slices.ContainsFunc(tests, func(test string) bool { return strings.Contains(test, want) }) {
			t.Errorf("R38 required tests omit %q: %v", want, tests)
		}
	}
}

func TestStdinGrammarMayGroundRecordDelimiterInItsScopedInputEvidence(t *testing.T) {
	requirement := "read two blocks of lines from standard input separated by a line holding exactly three hyphens; print only the answer on one line"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{
		ID: "if-cli", Kind: "cli",
		Inputs: []interfaceInputAnswer{{
			ID: "in-first-block-line", Name: "first block", Transport: "stdin", Position: -1,
			Cardinality: "repeated", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified",
			Evidence: []string{"two blocks of lines"},
		}},
		Outputs: []interfaceOutputAnswer{{
			ID: "out-answer", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line",
			Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified",
			Evidence: []string{"print only the answer on one line"},
		}},
		Grammars: []interfaceGrammarAnswer{{
			ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified",
			Evidence: []string{"read two blocks"},
			Segments: []interfaceGrammarSegmentAnswer{{
				ID: "segment-first-block-lines", Order: 0, Cardinality: "repeated", OccurrencePolicy: "unspecified",
				InputIDs: []string{"in-first-block-line"}, FieldDelimiter: "none", RecordDelimiter: "line",
				Evidence: []string{"two blocks"},
			}},
		}},
	}}}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("scoped logical-line evidence rejected newline records: %v", err)
	}

	answer.Interfaces[0].Inputs[0].Evidence = []string{"first block"}
	answer.Interfaces[0].Grammars[0].Evidence = []string{"read two blocks"}
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("stdout line evidence laundered an ungrounded stdin record delimiter")
	}
}

func TestStdinAcceptancePartitionsVariableBlocksAroundAuthenticatedLiteral(t *testing.T) {
	surface := interfaceAnswer{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-before", Name: "first block", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "opaque-string", Literal: ""},
		{ID: "in-separator", Name: "separator", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "enum", Literal: "---", Evidence: []string{"line holding exactly three hyphens"}},
		{ID: "in-after", Name: "second block", Transport: "stdin", Position: -1, Cardinality: "repeated", Domain: "opaque-string", Literal: ""},
	}, Grammars: []interfaceGrammarAnswer{{
		ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", LineEndingPolicy: "unspecified", FinalTerminatorPolicy: "optional",
		Segments: []interfaceGrammarSegmentAnswer{
			{ID: "segment-before", Order: 0, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-before"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "before-literal-input", TerminatorInputID: "in-separator"},
			{ID: "segment-separator", Order: 1, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-separator"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"},
			{ID: "segment-after", Order: 2, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-after"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "eof"},
		},
	}}}
	records, err := parseStdinAcceptance("a\nb\nc\nd\n---\na\nc\nd\ne\n", surface)
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, record := range records {
		counts[record.SegmentID]++
	}
	if counts["segment-before"] != 4 || counts["segment-separator"] != 1 || counts["segment-after"] != 4 {
		t.Fatalf("sentinel partition = %+v", counts)
	}
	for _, raw := range []string{
		"a\nb\nc",               // missing sentinel
		"a\n----\nb",            // near miss
		"a\nprefix---suffix\nb", // embedded sentinel
	} {
		if _, err := parseStdinAcceptance(raw, surface); err == nil {
			t.Fatalf("invalid sentinel stream accepted: %q", raw)
		}
	}
	if _, err := parseStdinAcceptance("a\r\n---\r\nb\r\n", surface); err != nil {
		t.Fatalf("unspecified line ending rejected exact CRLF vector: %v", err)
	}
	surface.Grammars[0].LineEndingPolicy = "lf"
	if _, err := parseStdinAcceptance("a\r\n---\r\nb\r\n", surface); err == nil {
		t.Fatal("LF-only policy accepted CRLF")
	}
}

func TestStdinAcceptanceParsesOneRecordWithRepeatedFields(t *testing.T) {
	surface := interfaceAnswer{ID: "if-cli", Inputs: []interfaceInputAnswer{
		{ID: "in-roots", Transport: "stdin", Cardinality: "variadic", Domain: "integer"},
	}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", LineEndingPolicy: "unspecified", FinalTerminatorPolicy: "optional", Segments: []interfaceGrammarSegmentAnswer{
		{ID: "segment-roots", Order: 0, Cardinality: "variadic", OccurrencePolicy: "exactly-one", Packing: "single-record-repeated-field", InputIDs: []string{"in-roots"}, FieldDelimiter: "space", RecordDelimiter: "line", Termination: "fixed"},
	}}}}
	records, err := parseStdinAcceptance("1 4 6\n", surface)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 1 || len(records[0].Fields) != 3 {
		t.Fatalf("repeated-field record = %+v", records)
	}
	for index, want := range []string{"1", "4", "6"} {
		if records[0].Fields[index].InputID != "in-roots" || records[0].Fields[index].Value != want {
			t.Fatalf("field %d = %+v, want repeated root %s", index, records[0].Fields[index], want)
		}
	}
	if _, err := parseStdinAcceptance("1\n4 6\n", surface); err == nil {
		t.Fatal("roots split across records were accepted as one repeated-field record")
	}
}

func TestAcceptanceCandidateBindsOrdinalMultiOutputAlongsideRawOracle(t *testing.T) {
	item := interfaceAnswer{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-value", Transport: "stdin"}}, Grammars: []interfaceGrammarAnswer{{ID: "grammar", Transport: "stdin", Framing: "ordered-records", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", Packing: "fields-once", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"}}}}, Outputs: []interfaceOutputAnswer{
		{ID: "out-first", Channel: "stdout", Domain: "integer", Framing: "first value on one line"},
		{ID: "out-second", Channel: "stdout", Domain: "integer", Framing: "second value on one line"},
	}}
	vector, ok := acceptanceCandidate(acceptanceExample{Stdin: "1\n", Expected: "3 3"}, item)
	if !ok || vector.RawOutput == nil || len(vector.OutputBindings) != 2 || vector.OutputBindings[0].Value != "3" || vector.OutputBindings[1].Value != "3" {
		t.Fatalf("ordinal multi-output vector = %+v ok=%t", vector, ok)
	}
}

func TestAcceptanceCandidateBindsNoInputLabeledOutputLinesWithoutInventingTerminators(t *testing.T) {
	item := interfaceAnswer{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-delivered", Channel: "stdout", Domain: "integer", Framing: `line framed as "delivered <integer>"`, TerminatorPolicy: "unspecified", Evidence: []string{"delivered 3"}},
		{ID: "out-accepted", Channel: "stdout", Domain: "integer", Framing: `line framed as "accepted <integer>"`, TerminatorPolicy: "unspecified", Evidence: []string{"accepted 3"}},
		{ID: "out-redelivered", Channel: "stdout", Domain: "integer", Framing: `line framed as "redelivered <integer>"`, TerminatorPolicy: "unspecified", Evidence: []string{"redelivered 3"}},
		{ID: "out-duplicates", Channel: "stdout", Domain: "integer", Framing: `line framed as "duplicates <integer>"`, TerminatorPolicy: "unspecified", Evidence: []string{"duplicates 3"}},
		{ID: "out-distinct", Channel: "stdout", Domain: "integer", Framing: "a line containing only the integer", TerminatorPolicy: "unspecified", Evidence: []string{"3"}},
	}}
	expected := "delivered 3\naccepted 3\nredelivered 3\nduplicates 3\n3"
	vector, ok := acceptanceCandidate(acceptanceExample{Expected: expected}, item)
	if !ok || vector.RawOutput == nil || vector.RawOutput.Value != expected || len(vector.OutputBindings) != 5 {
		t.Fatalf("no-input multiline acceptance = %+v ok=%t", vector, ok)
	}
	for index, binding := range vector.OutputBindings {
		if binding.Value != "3" {
			t.Fatalf("binding %d = %+v, want semantic integer 3", index, binding)
		}
		if item.Outputs[index].TerminatorPolicy != "unspecified" {
			t.Fatalf("acceptance witness changed output terminator: %+v", item.Outputs[index])
		}
	}
}

func TestAcceptanceCandidateRejectsMissingOrAmbiguousMultilineEvidence(t *testing.T) {
	base := interfaceAnswer{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-a", Channel: "stdout", Domain: "integer", Framing: "label a", Evidence: []string{"a 1"}},
		{ID: "out-b", Channel: "stdout", Domain: "integer", Framing: "label b", Evidence: []string{"b 2"}},
	}}
	missing := base
	missing.Outputs = append([]interfaceOutputAnswer(nil), base.Outputs...)
	missing.Outputs[0].Evidence = []string{"some other example"}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "a 1\nb 2"}, missing); ok {
		t.Fatal("multiline output without exact per-record evidence was accepted")
	}
	ambiguous := base
	ambiguous.Outputs = append([]interfaceOutputAnswer(nil), base.Outputs...)
	ambiguous.Outputs[1].Evidence = []string{"a 1", "b 2"}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "a 1\nb 2"}, ambiguous); ok {
		t.Fatal("multiline record claimed by multiple outputs was accepted")
	}
	// Since rung 150 r10, declaration order is not identity: repairs append
	// outputs, so the array position an output happens to hold is an accident
	// of edit history, and binding by it made the acceptance oracle's
	// definitional source order contradict the requirement unwinnably. The
	// per-record evidence each output is required to quote is the
	// authenticated identity anchor -- as everywhere else, authority comes
	// from evidence, prose labels are navigation -- so both swapped forms now
	// bind by ownership, in acceptance-record order.
	swapped := base
	swapped.Outputs = []interfaceOutputAnswer{base.Outputs[1], base.Outputs[0]}
	vector, ok := acceptanceCandidate(acceptanceExample{Expected: "a 1\nb 2"}, swapped)
	if !ok || len(vector.OutputBindings) != 2 ||
		vector.OutputBindings[0].OutputID != "out-a" || vector.OutputBindings[1].OutputID != "out-b" {
		t.Fatalf("declaration-swapped outputs did not bind by record ownership: %+v ok=%t", vector, ok)
	}
	swappedEvidence := base
	swappedEvidence.Outputs = append([]interfaceOutputAnswer(nil), base.Outputs...)
	swappedEvidence.Outputs[0].Evidence, swappedEvidence.Outputs[1].Evidence =
		swappedEvidence.Outputs[1].Evidence, swappedEvidence.Outputs[0].Evidence
	vector, ok = acceptanceCandidate(acceptanceExample{Expected: "a 1\nb 2"}, swappedEvidence)
	if !ok || len(vector.OutputBindings) != 2 ||
		vector.OutputBindings[0].OutputID != "out-b" || vector.OutputBindings[1].OutputID != "out-a" {
		t.Fatalf("evidence ownership did not decide the crossed bindings: %+v ok=%t", vector, ok)
	}
	twoScalars := base
	twoScalars.Outputs = append([]interfaceOutputAnswer(nil), base.Outputs...)
	twoScalars.Outputs[0].Evidence = []string{"a 1 2"}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "a 1 2\nb 2"}, twoScalars); ok {
		t.Fatal("multiline record with two candidate scalar values was accepted")
	}
}

func TestMultilineOutputEvidenceMatchesOnlyCompleteNormalizedLines(t *testing.T) {
	for _, fragment := range []string{
		"expected:\ndelivered 3",
		"expected:\r\ndelivered 3",
		"\"expected:\ndelivered 3\"",
	} {
		if !evidenceContainsExactRecordLine(fragment, "delivered 3") {
			t.Errorf("exact record line not found in %q", fragment)
		}
	}
	for _, fragment := range []string{
		"expected: delivered 3",
		"prefix delivered 3 suffix",
		"expected:\ndelivered 3 suffix",
		"expected:\n delivered 3",
		"expected:\rdelivered 3",
	} {
		if evidenceContainsExactRecordLine(fragment, "delivered 3") {
			t.Errorf("non-exact record evidence accepted: %q", fragment)
		}
	}
	item := interfaceAnswer{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-delivered", Channel: "stdout", Domain: "integer", Framing: "delivered line", Evidence: []string{"expected:\ndelivered 3"}},
		{ID: "out-accepted", Channel: "stdout", Domain: "integer", Framing: "accepted line", Evidence: []string{"accepted 3"}},
	}}
	if vector, ok := acceptanceCandidate(acceptanceExample{Expected: "delivered 3\naccepted 3"}, item); !ok || len(vector.OutputBindings) != 2 {
		t.Fatalf("header-prefixed exact acceptance line rejected: %+v ok=%t", vector, ok)
	}
	item.Outputs[1].Evidence = []string{"notes:\ndelivered 3\naccepted 3"}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "delivered 3\naccepted 3"}, item); ok {
		t.Fatal("record line owned by multiple outputs was accepted")
	}
}

func TestInterfaceEvidenceRejectsCollapsedFixedOnePerLineOutputs(t *testing.T) {
	requirement := "Print 'delivered' and its count, 'accepted' and its count, and finally the distinct count, one per line.\n<<<ACCEPTANCE\nexpected:\ndelivered 3\naccepted 3\n3\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{{
		ID: "out-all", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "three lines",
		Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified",
		Evidence: []string{"Print 'delivered' and its count, 'accepted' and its count, and finally the distinct count, one per line."},
	}}}}}
	if err := validateInterfaceEvidence(requirement, answer); err == nil || !strings.Contains(err.Error(), "not separately evidence-bound") {
		t.Fatalf("fixed aggregate output validation = %v, want collapsed-output rejection", err)
	}
	plainDocument := strings.ReplaceAll(requirement, "one per line", "as a report")
	answer.Interfaces[0].Outputs[0].Evidence = []string{"Print 'delivered' and its count, 'accepted' and its count, and finally the distinct count, as a report."}
	if err := validateInterfaceEvidence(plainDocument, answer); err != nil {
		t.Fatalf("ordinary multiline document was forcibly decomposed: %v", err)
	}
	homogeneous := "Print each word, one per line.\n<<<ACCEPTANCE\nexpected:\na\nb\n>>>"
	answer.Interfaces[0].Outputs[0].Evidence = []string{"Print each word, one per line."}
	if err := validateInterfaceEvidence(homogeneous, answer); err != nil {
		t.Fatalf("homogeneous unlabeled list was forcibly decomposed: %v", err)
	}
	answer.Interfaces[0].Outputs = []interfaceOutputAnswer{
		{ID: "out-delivered", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "delivered line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"delivered 3"}},
		{ID: "out-accepted", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "accepted line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"accepted 3"}},
		{ID: "out-final", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "final line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"3"}},
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("separately evidence-bound logical outputs were rejected: %v", err)
	}
	prefixed := "Print each word, one per line. " + requirement
	if err := validateInterfaceEvidence(prefixed, answer); err != nil {
		t.Fatalf("earlier homogeneous clause hid a later labeled inventory: %v", err)
	}
	answer.Interfaces = append(answer.Interfaces, interfaceAnswer{
		ID: "if-admin", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-admin", Name: "admin", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"Print"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-admin", Channel: "stdout", Domain: "opaque-string", Cardinality: "required-one", Framing: "admin result", Condition: "admin", AdditionalOutputPolicy: "unspecified", TerminatorPolicy: "unspecified", Evidence: []string{"Print"}}},
	})
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("unrelated secondary CLI was forced to duplicate accepted outputs: %v", err)
	}
	ambiguous := answer
	ambiguous.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
	second := answer.Interfaces[0]
	second.ID = "if-cli-copy"
	ambiguous.Interfaces = append(ambiguous.Interfaces, second)
	if err := validateInterfaceEvidence(requirement, ambiguous); err == nil || !strings.Contains(err.Error(), "exactly one CLI") {
		t.Fatalf("two acceptance-matching CLIs were not rejected: %v", err)
	}
}

func TestAcceptanceInputCompatibilityIsExactAndOutputIndependent(t *testing.T) {
	zero := interfaceAnswer{ID: "if-cli", Kind: "cli"}
	if !acceptanceInputCompatible(acceptanceExample{Expected: "ok"}, zero) {
		t.Fatal("exact zero-input CLI was not selected")
	}
	zero.Outputs = []interfaceOutputAnswer{{ID: "out-a", Channel: "stdout", Evidence: []string{"full\nblock"}}}
	if !acceptanceInputCompatible(acceptanceExample{Expected: "different"}, zero) {
		t.Fatal("output evidence contaminated input-only selection")
	}
	if acceptanceInputCompatible(acceptanceExample{Expected: "ok"}, interfaceAnswer{ID: "if-api", Kind: "api"}) {
		t.Fatal("non-CLI surface was selected")
	}

	argv := interfaceAnswer{ID: "if-argv", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-a", Transport: "argv", Position: 0}, {ID: "in-b", Transport: "argv", Position: 1},
	}}
	if !acceptanceInputCompatible(acceptanceExample{Arguments: []string{"a", "b"}}, argv) {
		t.Fatal("exact argv surface was not selected")
	}
	for _, invalid := range []interfaceAnswer{
		{ID: "if-empty", Kind: "cli"},
		{ID: "if-wrong", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-a", Transport: "argv", Position: 1}}},
		{ID: "if-duplicate", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-a", Transport: "argv", Position: 0}, {ID: "in-b", Transport: "argv", Position: 0}}},
		{ID: "if-extra", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-a", Transport: "argv", Position: 0}, {ID: "in-env", Transport: "environment", Position: -1}}},
	} {
		if acceptanceInputCompatible(acceptanceExample{Arguments: []string{"a"}}, invalid) {
			t.Fatalf("inexact argv surface selected: %+v", invalid)
		}
	}

	stdin := interfaceAnswer{ID: "if-stdin", Kind: "cli",
		Inputs:   []interfaceInputAnswer{{ID: "in-value", Transport: "stdin", Domain: "integer", Cardinality: "required-one"}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"}}}},
	}
	if !acceptanceInputCompatible(acceptanceExample{Stdin: "3\n"}, stdin) {
		t.Fatal("fully consumed stdin surface was not selected")
	}
	if acceptanceInputCompatible(acceptanceExample{Stdin: "bad\n"}, stdin) {
		t.Fatal("malformed stdin selected a typed integer surface")
	}
	stdin.Grammars[0].Segments = append(stdin.Grammars[0].Segments, interfaceGrammarSegmentAnswer{ID: "extra", Order: 1, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"})
	if acceptanceInputCompatible(acceptanceExample{Stdin: "3\n"}, stdin) {
		t.Fatal("unconsumed or structurally invalid stdin grammar was selected")
	}
}

func TestLogicalOutputInventoryReportsOwnershipAfterInputOnlyCLISelection(t *testing.T) {
	requirement := "Print 'a' and its count, 'b' and its count, and finally the total, one per line.\n<<<ACCEPTANCE\nexpected:\na 1\nb 2\n3\n>>>"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-a", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "a line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"expected:\na 1\nb 2\n3"}},
		{ID: "out-b", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "b line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"expected:\na 1\nb 2\n3"}},
		{ID: "out-total", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "total line", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"expected:\na 1\nb 2\n3"}},
	}}}}
	err := validateInterfaceEvidence(requirement, answer)
	// A whole-block quote matches every record and discriminates none, so the
	// diagnostic is the actionable unowned-record repair, not a claim of
	// ambiguity between outputs that never individually bound anything.
	if err == nil || !strings.Contains(err.Error(), "not separately evidence-bound") ||
		!strings.Contains(err.Error(), "quote exactly this record's own line") {
		t.Fatalf("masked output ambiguity = %v, want the actionable "+
			"unowned-record diagnostic", err)
	}

	// Per-record quotes converge: each output binds exactly its own line.
	for index, fragment := range []string{"a 1", "b 2", "3"} {
		answer.Interfaces[0].Outputs[index].Evidence = []string{fragment}
	}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("separately bound records were refused: %v", err)
	}

	// Two outputs each discriminately quoting the same record is the real
	// ambiguity, and the diagnostic names both claimants.
	answer.Interfaces[0].Outputs[1].Evidence = []string{"a 1"}
	err = validateInterfaceEvidence(requirement, answer)
	if err == nil || !strings.Contains(err.Error(), "claimed by both") ||
		!strings.Contains(err.Error(), "out-a") || !strings.Contains(err.Error(), "out-b") {
		t.Fatalf("true ambiguity = %v, want both claimants named", err)
	}
}

func TestUniqueAcceptanceCLIRequiresOneSurfaceCompatibleWithEveryExample(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{
		{ID: "if-zero", Kind: "cli"},
		{ID: "if-argv", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-value", Transport: "argv", Position: 0}}},
	}}
	requirement := "Run the command.\n<<<ACCEPTANCE\nexpected:\nok\n>>>\n<<<ACCEPTANCE\nargs: x\nexpected:\nok\n>>>"
	if _, ok := uniqueAcceptanceCLI(requirement, answer); ok {
		t.Fatal("two CLIs each matching only one acceptance example selected an owner")
	}
	one := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-flex", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-required", Transport: "argv", Position: 0, Cardinality: "required-one"},
		{ID: "in-optional", Transport: "argv", Position: 1, Cardinality: "optional-one"},
	}}}}
	optionalRequirement := "Run the command.\n<<<ACCEPTANCE\nargs: x\nexpected:\nok\n>>>\n<<<ACCEPTANCE\nargs: x y\nexpected:\nok\n>>>"
	if selected, ok := uniqueAcceptanceCLI(optionalRequirement, one); !ok || selected.ID != "if-flex" {
		t.Fatalf("one optional-arity CLI did not own both examples: %+v ok=%t", selected, ok)
	}
	one.Interfaces[0].Inputs[1].Cardinality = "required-one"
	if _, ok := uniqueAcceptanceCLI(optionalRequirement, one); ok {
		t.Fatal("required extra argv input was silently absent in the shorter example")
	}
}

func TestAcceptanceInputCompatibilityHandlesOptionalAndMixedChannels(t *testing.T) {
	optionalStdin := interfaceAnswer{ID: "if-optional", Kind: "cli",
		Inputs:   []interfaceInputAnswer{{ID: "in-value", Transport: "stdin", Cardinality: "optional-one", Domain: "integer"}},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment", Order: 0, Cardinality: "optional-one", OccurrencePolicy: "zero-or-one", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "eof"}}}},
	}
	if !acceptanceInputCompatible(acceptanceExample{}, optionalStdin) {
		t.Fatal("absent optional stdin was rejected")
	}
	optionalStdin.Inputs[0].Cardinality = "required-one"
	if acceptanceInputCompatible(acceptanceExample{}, optionalStdin) {
		t.Fatal("absent required stdin was accepted")
	}

	mixed := interfaceAnswer{ID: "if-mixed", Kind: "cli",
		Inputs: []interfaceInputAnswer{
			{ID: "in-arg", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "opaque-string"},
			{ID: "in-value", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "integer"},
		},
		Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"}}}},
	}
	if !acceptanceInputCompatible(acceptanceExample{Arguments: []string{"x"}, Stdin: "3\n"}, mixed) {
		t.Fatal("valid mixed argv+stdin invocation was rejected")
	}
	if acceptanceInputCompatible(acceptanceExample{Arguments: []string{"x"}, Stdin: "bad\n"}, mixed) {
		t.Fatal("mixed invocation with malformed stdin was accepted")
	}
	if acceptanceInputCompatible(acceptanceExample{Stdin: "3\n"}, mixed) {
		t.Fatal("mixed invocation with missing required argv was accepted")
	}
}

func TestInterfaceEvidenceRequiresExplicitRejectedStderrBoundary(t *testing.T) {
	requirement := "Print the result. Nothing may be written to standard error."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{{
		ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value",
		Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Print the result."},
	}}}}}
	if err := validateInterfaceEvidence(requirement, answer); err == nil || !strings.Contains(err.Error(), "no-stderr") {
		t.Fatalf("missing stderr boundary validation = %v", err)
	}
	answer.Interfaces[0].Outputs = append(answer.Interfaces[0].Outputs, interfaceOutputAnswer{
		ID: "out-stderr", Channel: "stderr", Domain: "bytes", Cardinality: "optional-one", Framing: "no bytes",
		Condition: "all executions", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified",
		Evidence: []string{"Nothing may be written to standard error."},
	})
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("explicit rejected stderr boundary was rejected: %v", err)
	}
	misplaced := answer
	misplaced.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
	stderr := misplaced.Interfaces[0].Outputs[1]
	misplaced.Interfaces[0].Outputs = misplaced.Interfaces[0].Outputs[:1]
	misplaced.Interfaces = append(misplaced.Interfaces, interfaceAnswer{
		ID: "if-receiver", Kind: "event",
		Inputs:  []interfaceInputAnswer{{ID: "in-event", Name: "event", Transport: "event", Position: -1, Key: "event", Cardinality: "required-one", Domain: "other", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"Print"}}},
		Outputs: []interfaceOutputAnswer{stderr},
	})
	if err := validateInterfaceEvidence(requirement, misplaced); err == nil || !strings.Contains(err.Error(), "no-stderr") {
		t.Fatalf("receiver-owned stderr boundary covered process prohibition: %v", err)
	}
	answer.Interfaces[0].Outputs[1].AdditionalOutputPolicy = "unspecified"
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("unspecified stderr policy covered an explicit prohibition")
	}
	for _, nonProhibition := range []string{
		"Print the result. Stderr may be empty.",
		"Print the result. Do not require stderr to be empty.",
		"Print the result. No stderr contract is required.",
		"Print the text 'Nothing may be written to standard error'.",
	} {
		withoutStderr := answer
		withoutStderr.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
		withoutStderr.Interfaces[0].Outputs = withoutStderr.Interfaces[0].Outputs[:1]
		firstClause := strings.TrimSpace(strings.Split(nonProhibition, ".")[0]) + "."
		withoutStderr.Interfaces[0].Outputs[0].Evidence = []string{firstClause}
		if err := validateInterfaceEvidence(nonProhibition, withoutStderr); err != nil {
			t.Errorf("non-prohibition %q required stderr boundary: %v", nonProhibition, err)
		}
	}
}

func TestNoStderrNormalizationOnlyDowncastsAuthenticatedProhibitedStream(t *testing.T) {
	requirement := "Print the result. Nothing may be written to standard error."
	makeAnswer := func(policy, additional string) interfacePhaseAnswer {
		return interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
			{ID: "out-result", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value", Condition: "success", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"Print the result."}},
			{ID: "out-stderr", Channel: "stderr", Domain: "bytes", Cardinality: "optional-one", Framing: "no bytes", Condition: "all executions", AdditionalOutputPolicy: additional, TerminatorPolicy: policy, Evidence: []string{"Nothing may be written to standard error."}},
		}, Unresolved: []interfaceUnresolvedAnswer{
			{ID: "unresolved-stderr-terminator", ScopeID: "out-stderr", PolicyKind: "output-terminator", Field: "stderr terminator", Class: "implementation-choice", Constraint: "choose"},
			{ID: "unresolved-output-terminator", ScopeID: "if-cli", PolicyKind: "output-terminator", Field: "output terminator", Class: "implementation-choice", Constraint: "choose"},
		}}}}
	}
	for _, policy := range []string{"newline", "no-newline"} {
		normalized := normalizeInterfaceUncertainty(requirement, makeAnswer(policy, "rejected"))
		stderr := normalized.Interfaces[0].Outputs[1]
		if stderr.TerminatorPolicy != "unspecified" {
			t.Fatalf("prohibited stderr %q was not downcast: %+v", policy, stderr)
		}
		if slices.ContainsFunc(normalized.Interfaces[0].Unresolved, func(value interfaceUnresolvedAnswer) bool {
			return value.PolicyKind == "output-terminator" && (value.ScopeID == "out-stderr" || value.ScopeID == "if-cli")
		}) {
			t.Fatalf("prohibited stderr retained terminator authority: %+v", normalized.Interfaces[0].Unresolved)
		}
	}

	nonRejected := normalizeInterfaceUncertainty(requirement, makeAnswer("no-newline", "unspecified"))
	if nonRejected.Interfaces[0].Outputs[1].TerminatorPolicy != "unspecified" {
		t.Fatal("non-rejected stderr without byte authority was not normalized")
	}
	wrongEvidence := makeAnswer("no-newline", "rejected")
	wrongEvidence.Interfaces[0].Outputs[1].Evidence = []string{"stderr stream"}
	wrongEvidence = normalizeInterfaceUncertainty(requirement, wrongEvidence)
	if wrongEvidence.Interfaces[0].Outputs[1].TerminatorPolicy != "unspecified" {
		t.Fatal("stderr without byte authority was not normalized")
	}
	stdout := makeAnswer("unspecified", "rejected")
	stdout.Interfaces[0].Outputs[0].TerminatorPolicy = "newline"
	stdout.Interfaces[0].Outputs[0].Evidence = []string{"Nothing may be written to standard error."}
	stdout = normalizeInterfaceUncertainty(requirement, stdout)
	if stdout.Interfaces[0].Outputs[0].TerminatorPolicy != "unspecified" {
		t.Fatal("stdout terminator without byte authority was not normalized")
	}
}

func TestUnauthorizedOutputTerminatorDiagnosticNamesFieldAndValue(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{{
		ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success",
		AdditionalOutputPolicy: "rejected", TerminatorPolicy: "no-newline", Evidence: []string{"Print one line."},
	}}}}}
	err := validateInterfaceEvidence("Print one line.", answer)
	if err == nil || !strings.Contains(err.Error(), `output "out-value"`) || !strings.Contains(err.Error(), `terminator_policy "no-newline"`) || !strings.Contains(err.Error(), "set terminator_policy=unspecified") {
		t.Fatalf("imprecise terminator diagnostic: %v", err)
	}
}

func TestInterfaceUncertaintyNormalizesUnsupportedOutputTerminatorWithoutModelRetry(t *testing.T) {
	requirement := "Print one line."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{{
		ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "success",
		AdditionalOutputPolicy: "rejected", TerminatorPolicy: "no-newline", Evidence: []string{"Print one line."},
	}}}}}

	normalized := normalizeInterfaceUncertainty(requirement, answer)
	output := normalized.Interfaces[0].Outputs[0]
	if output.TerminatorPolicy != "unspecified" {
		t.Fatalf("unsupported byte policy survived normalization: %+v", output)
	}
	if !slices.ContainsFunc(normalized.Interfaces[0].Unresolved, func(value interfaceUnresolvedAnswer) bool {
		return value.ScopeID == output.ID && value.PolicyKind == "output-terminator"
	}) {
		t.Fatalf("normalization dropped unresolved authority: %+v", normalized.Interfaces[0].Unresolved)
	}
	if err := validateInterfaceEvidence(requirement, normalized); err != nil {
		t.Fatalf("host-normalized uncertainty still forced a model retry: %v", err)
	}

	for _, authorized := range []struct {
		requirement string
		policy      string
	}{
		{requirement: "Print the result followed by a newline.", policy: "newline"},
		{requirement: "Print the result with no newline.", policy: "no-newline"},
	} {
		candidate := answer
		candidate.Interfaces = append([]interfaceAnswer(nil), answer.Interfaces...)
		candidate.Interfaces[0].Outputs = append([]interfaceOutputAnswer(nil), answer.Interfaces[0].Outputs...)
		candidate.Interfaces[0].Outputs[0].TerminatorPolicy = authorized.policy
		candidate.Interfaces[0].Outputs[0].Evidence = []string{authorized.requirement}
		got := normalizeInterfaceUncertainty(authorized.requirement, candidate).Interfaces[0].Outputs[0].TerminatorPolicy
		if got != authorized.policy {
			t.Fatalf("explicit %q authority was normalized to %q", authorized.policy, got)
		}
	}
}

func TestInterfaceUncertaintyEnrichesBareLiteralEvidenceFromExactRequirementSpan(t *testing.T) {
	requirement := "The service exposes POST /signup for account creation."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-http", Kind: "http", Inputs: []interfaceInputAnswer{{
		ID: "in-signup-route", Name: "signup route", Transport: "http", Position: -1, Key: "route", Literal: "/signup",
		Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"/signup"},
	}}}}}

	normalized := normalizeInterfaceUncertainty(requirement, answer)
	evidence := normalized.Interfaces[0].Inputs[0].Evidence
	if len(evidence) < 2 || evidence[len(evidence)-1] == "/signup" || !strings.Contains(requirement, evidence[len(evidence)-1]) {
		t.Fatalf("host did not append an exact contextual requirement span: %#v", evidence)
	}
	if err := validateInterfaceEvidence(requirement, normalized); err != nil {
		t.Fatalf("host-grounded literal still forced a model retry: %v", err)
	}

	for _, unsafe := range []string{
		"The service must not expose /signup.",
		"The service exposes only /signup-v2.",
	} {
		candidate := normalizeInterfaceUncertainty(unsafe, answer)
		if err := validateInterfaceEvidence(unsafe, candidate); err == nil {
			t.Fatalf("requirement %q manufactured literal authority", unsafe)
		}
	}
}

func TestAtomicInterfaceEvidenceAuthenticatesOnlyChosenLiteralAndUnsupportedPolicies(t *testing.T) {
	requirement := "The service exposes POST /signup for account creation."
	unrelatedEvidence := []string{"The service exposes POST /signup for account creation."}
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{
		{ID: "if-existing", Kind: "http", Inputs: []interfaceInputAnswer{{
			ID: "in-existing", Name: "existing route", Transport: "http", Position: -1, Key: "route", Literal: "/signup",
			Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: append([]string(nil), unrelatedEvidence...),
		}}},
		{ID: "if-repair", Kind: "http", Inputs: []interfaceInputAnswer{{
			ID: "in-signup-http-method", Name: "HTTP method", Transport: "http", Position: -1, Key: "method", Literal: "POST",
			Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "rejected", MalformedPolicy: "rejected", Evidence: []string{"POST"},
		}}},
	}}

	normalized := normalizeAtomicInterfaceEvidence(requirement, answer)
	repaired := normalized.Interfaces[1].Inputs[0]
	if repaired.MissingPolicy != "unspecified" || repaired.MalformedPolicy != "unspecified" {
		t.Fatalf("unsupported policies survived atomic authentication: missing=%q malformed=%q", repaired.MissingPolicy, repaired.MalformedPolicy)
	}
	if len(repaired.Evidence) < 2 || repaired.Evidence[len(repaired.Evidence)-1] == "POST" || !strings.Contains(requirement, repaired.Evidence[len(repaired.Evidence)-1]) {
		t.Fatalf("atomic authentication did not append exact contextual evidence: %#v", repaired.Evidence)
	}
	if got := normalized.Interfaces[0].Inputs[0]; got.MissingPolicy != "unspecified" || got.MalformedPolicy != "unspecified" || !slices.Equal(got.Evidence, unrelatedEvidence) {
		t.Fatalf("unrelated accepted input changed: %+v", got)
	}
	if len(normalized.Interfaces[0].Unresolved) != 0 || len(normalized.Interfaces[1].Unresolved) != 0 {
		t.Fatalf("atomic authentication synthesized unresolved leaves: %#v", normalized.Interfaces)
	}
	if err := validateInterfaceEvidence(requirement, normalized); err != nil {
		t.Fatalf("authenticated atomic repair was rejected: %v", err)
	}
}

func TestAtomicInterfaceEvidenceDoesNotInventLiteralAuthority(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-http", Kind: "http", Inputs: []interfaceInputAnswer{{
		ID: "in-route", Name: "route", Transport: "http", Position: -1, Key: "route", Literal: "/signup",
		Cardinality: "required-one", Domain: "opaque-string", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"/signup"},
	}}}}}
	for _, requirement := range []string{"The service exposes /signup-v2.", "The service must not expose /signup."} {
		normalized := normalizeAtomicInterfaceEvidence(requirement, answer)
		if len(normalized.Interfaces[0].Inputs[0].Evidence) != 1 {
			t.Fatalf("requirement %q manufactured literal authority: %#v", requirement, normalized.Interfaces[0].Inputs[0].Evidence)
		}
		// PIPE-147c: the gate no longer REFUSES an ungrounded literal, it
		// annotates one and hands the judgement to hostile review. So the
		// assertion moved with the enforcement: what must still be true is
		// that the objection survives, not that it blocks.
		//
		// The first assertion above is the one this test is really about and
		// is unchanged: atomic normalization must not manufacture authority
		// the requirement never gave. That is a different property from what
		// the validator does with an unauthorised literal afterwards.
		annotations, err := validateInterfaceEvidenceWithAnnotations(requirement, normalized)
		if err != nil {
			t.Fatalf("requirement %q refused after the demotion: %v", requirement, err)
		}
		grounded := false
		for _, annotation := range annotations {
			if annotation.Gate == "literal-grounding" && annotation.TargetID == "in-route" {
				grounded = true
				break
			}
		}
		if !grounded {
			t.Fatalf("requirement %q left the ungrounded literal unannotated, so the "+
				"objection vanished rather than moving to review: %#v", requirement, annotations)
		}
	}
}

func TestAcceptanceCandidateStillRequiresOrdinalsForSameLineTokens(t *testing.T) {
	item := interfaceAnswer{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-value", Transport: "stdin"}}, Grammars: []interfaceGrammarAnswer{{ID: "grammar", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-value"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"}}}}, Outputs: []interfaceOutputAnswer{
		{ID: "out-a", Channel: "stdout", Domain: "integer", Framing: "a value"},
		{ID: "out-b", Channel: "stdout", Domain: "integer", Framing: "another value"},
	}}
	if _, ok := acceptanceCandidate(acceptanceExample{Stdin: "1\n", Expected: "3 3"}, item); ok {
		t.Fatal("same-line multi-output vector without ordinal framing was accepted")
	}
}

func TestAcceptanceCandidateDoesNotLetNonCLISurfaceStealNoInputProcessVector(t *testing.T) {
	item := interfaceAnswer{ID: "if-api", Kind: "api", Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer"}}}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "3"}, item); ok {
		t.Fatal("zero-input non-CLI surface stole a process acceptance vector")
	}
}

func TestAcceptanceCandidateRejectsWrongOrSwappedLabeledOutputRecords(t *testing.T) {
	for _, domain := range []string{"integer", "opaque-string"} {
		item := interfaceAnswer{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
			{ID: "out-delivered", Channel: "stdout", Domain: domain, Framing: "first output line", Evidence: []string{"delivered 3"}},
			{ID: "out-accepted", Channel: "stdout", Domain: domain, Framing: "second output line", Evidence: []string{"accepted 3"}},
		}}
		for _, expected := range []string{"wrong 3\naccepted 3", "accepted 3\ndelivered 3"} {
			if _, ok := acceptanceCandidate(acceptanceExample{Expected: expected}, item); ok {
				t.Fatalf("%s mislabeled output records accepted: %q", domain, expected)
			}
		}
	}
}

func TestAcceptanceCandidateRejectsWrongMultilineOutputArity(t *testing.T) {
	item := interfaceAnswer{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{
		{ID: "out-first", Channel: "stdout", Domain: "integer", Framing: "first output line"},
		{ID: "out-second", Channel: "stdout", Domain: "integer", Framing: "second output line"},
	}}
	if _, ok := acceptanceCandidate(acceptanceExample{Expected: "first 1\nsecond 2\nextra 3"}, item); ok {
		t.Fatal("acceptance with an extra output record was accepted")
	}
}

func TestInterfaceLiteralGroundingRecognizesClosedCountedCharacterPhrases(t *testing.T) {
	for _, test := range []struct {
		literal, evidence string
		want              bool
	}{
		{"---", "a line holding exactly three hyphens", true},
		{"---", "separated by a line holding exactly three hyphens", true},
		{"?", "a line holding exactly one question mark", true},
		{"?", "a line holding a single question mark", true},
		{"?", "Each following line until a line holding a single question mark describes one reference", true},
		{"---", "a line holding two hyphens", false},
		{"abc", "three letters", false},
		{"---", "the literal is `---`", true},
		{"---", "must not equal '---'", false},
		{"---", "example '---' followed by x", false},
		{"---", "a line holding not exactly three hyphens", false},
		{"?", "a line holding not a single question mark", false},
		{"?", "not a line holding a single question mark", false},
		{"---", "a line holding exactly three hyphens followed by x", false},
		{".", "ordinary sentence.", false},
	} {
		if got := interfaceLiteralGrounded(test.literal, test.evidence); got != test.want {
			t.Fatalf("literal %q evidence %q grounded=%t want=%t", test.literal, test.evidence, got, test.want)
		}
	}
}

func TestFixedSingletonSegmentAuthorizesExactlyOneWithoutInventedCardinalityProse(t *testing.T) {
	segment := interfaceGrammarSegmentAnswer{OccurrencePolicy: "exactly-one", Termination: "fixed", Cardinality: "required-one", InputIDs: []string{"in-separator"}}
	if !segmentOccurrenceGrounded(segment, "separated by a line holding exactly three hyphens") {
		t.Fatal("fixed singleton should mechanically authorize exactly-one")
	}
	segment.InputIDs = append(segment.InputIDs, "in-extra")
	if segmentOccurrenceGrounded(segment, "separated by a line holding exactly three hyphens") {
		t.Fatal("a multi-field segment must not inherit singleton occurrence authority")
	}
}

func TestStdinAcceptanceParsesAbsentAndPresentOptionalRecordByLiteralLookahead(t *testing.T) {
	surface := interfaceAnswer{ID: "if-cli", Inputs: []interfaceInputAnswer{
		{ID: "in-optional", Transport: "stdin", Cardinality: "optional-one", Domain: "opaque-string"},
		{ID: "in-stop", Transport: "stdin", Cardinality: "required-one", Domain: "enum", Literal: "---"},
	}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", LineEndingPolicy: "unspecified", FinalTerminatorPolicy: "optional", Segments: []interfaceGrammarSegmentAnswer{
		{ID: "segment-optional", Order: 0, Cardinality: "optional-one", OccurrencePolicy: "zero-or-one", InputIDs: []string{"in-optional"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "before-literal-input", TerminatorInputID: "in-stop"},
		{ID: "segment-stop", Order: 1, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-stop"}, FieldDelimiter: "none", RecordDelimiter: "line", Termination: "fixed"},
	}}}}
	for raw, want := range map[string]int{"---\n": 1, "value\n---\n": 2} {
		records, err := parseStdinAcceptance(raw, surface)
		if err != nil || len(records) != want {
			t.Fatalf("optional parse %q = %d records, %v; want %d", raw, len(records), err, want)
		}
	}
	if _, err := parseStdinAcceptance("one\ntwo\n---\n", surface); err == nil {
		t.Fatal("optional segment accepted two records")
	}
}

func TestStdinAcceptanceParserRejectsCorruptRecords(t *testing.T) {
	surface := interfaceAnswer{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-header", Transport: "stdin", Cardinality: "required-one", Domain: "integer"},
		{ID: "in-left", Transport: "stdin", Cardinality: "repeated", Domain: "integer"},
		{ID: "in-right", Transport: "stdin", Cardinality: "repeated", Domain: "integer"},
	}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Segments: []interfaceGrammarSegmentAnswer{
		{ID: "segment-header", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-header"}, FieldDelimiter: "none", RecordDelimiter: "line"},
		{ID: "segment-pairs", Order: 1, Cardinality: "repeated", OccurrencePolicy: "unspecified", InputIDs: []string{"in-left", "in-right"}, FieldDelimiter: "space", RecordDelimiter: "line"},
	}}}}
	for _, raw := range []string{"x\n1 2\n", "2\n1\n", "2\n1 2 3\n", "2\n\n1 2\n", "2\n1 x\n"} {
		if _, err := parseStdinAcceptance(raw, surface); err == nil {
			t.Fatalf("corrupt stdin accepted: %q", raw)
		}
	}
	records, err := parseStdinAcceptance("2\n1 3\n4 5\n", surface)
	if err != nil || len(records) != 3 || records[1].Fields[0].Value != "1" || records[1].Fields[1].Value != "3" {
		t.Fatalf("faithful stdin parse = %#v, %v", records, err)
	}
}

func TestStdinAcceptanceParserEnforcesOrderAndTerminators(t *testing.T) {
	base := interfaceAnswer{ID: "if-cli", Inputs: []interfaceInputAnswer{{ID: "in-a", Domain: "integer"}, {ID: "in-b", Domain: "integer"}}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", FinalTerminatorPolicy: "unspecified", Segments: []interfaceGrammarSegmentAnswer{
		{ID: "segment-a", Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-a"}, FieldDelimiter: "none", RecordDelimiter: "line"},
		{ID: "segment-b", Order: 1, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-b"}, FieldDelimiter: "none", RecordDelimiter: "line"},
	}}}}
	reversed := base
	reversed.Grammars = []interfaceGrammarAnswer{base.Grammars[0]}
	reversed.Grammars[0].Segments = []interfaceGrammarSegmentAnswer{base.Grammars[0].Segments[1], base.Grammars[0].Segments[0]}
	if _, err := parseStdinAcceptance("1\n2\n", reversed); err == nil {
		t.Fatal("slice order overrode declared order")
	}
	required := base
	required.Grammars = []interfaceGrammarAnswer{base.Grammars[0]}
	required.Grammars[0].FinalTerminatorPolicy = "required"
	if _, err := parseStdinAcceptance("1\n2", required); err == nil {
		t.Fatal("required final terminator omitted")
	}
	forbidden := base
	forbidden.Grammars = []interfaceGrammarAnswer{base.Grammars[0]}
	forbidden.Grammars[0].FinalTerminatorPolicy = "forbidden"
	if _, err := parseStdinAcceptance("1\n2\n", forbidden); err == nil {
		t.Fatal("forbidden final terminator accepted")
	}
	crlf := base
	crlf.Grammars = []interfaceGrammarAnswer{base.Grammars[0]}
	crlf.Grammars[0].LineEndingPolicy = "crlf"
	if _, err := parseStdinAcceptance("1\n2\n", crlf); err == nil {
		t.Fatal("LF accepted by CRLF grammar")
	}
}

func TestInterfaceEvidenceRejectsInventedDelimiterAuthority(t *testing.T) {
	requirement := "read two values from stdin"
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{
		{ID: "in-a", Name: "value", Transport: "stdin", Position: -1, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"two values"}},
	}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Transport: "stdin", Framing: "ordered-records", FinalTerminatorPolicy: "unspecified", Evidence: []string{requirement}, Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-a", Order: 0, Cardinality: "required-one", OccurrencePolicy: "unspecified", InputIDs: []string{"in-a"}, FieldDelimiter: "none", RecordDelimiter: "line", Evidence: []string{requirement}}}}}}}}
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("ungrounded CRLF accepted")
	}
	answer.Interfaces[0].Grammars[0].Segments[0].RecordDelimiter = "unspecified"
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("honest unknown delimiter rejected: %v", err)
	}
	answer = normalizeInterfaceUncertainty(requirement, answer)
	if !slices.ContainsFunc(answer.Interfaces[0].Unresolved, func(value interfaceUnresolvedAnswer) bool {
		return value.ScopeID == "segment-a" && value.PolicyKind == "record-delimiter"
	}) {
		t.Fatal("unknown record delimiter has no resolution leaf")
	}
}

func TestAcceptanceCompatibilityExposesAmbiguousSurfaces(t *testing.T) {
	example := acceptanceExample{Stdin: "1\n", Expected: "1"}
	makeSurface := func(suffix string) interfaceAnswer {
		return interfaceAnswer{ID: "if-" + suffix, Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-" + suffix, Transport: "stdin", Domain: "integer"}}, Outputs: []interfaceOutputAnswer{{ID: "out-" + suffix, Channel: "stdout", Domain: "integer"}}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-" + suffix, FinalTerminatorPolicy: "unspecified", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-" + suffix, Order: 0, Cardinality: "required-one", OccurrencePolicy: "exactly-one", InputIDs: []string{"in-" + suffix}, FieldDelimiter: "none", RecordDelimiter: "line"}}}}}
	}
	compatible := 0
	for _, item := range []interfaceAnswer{makeSurface("one"), makeSurface("two")} {
		if _, ok := acceptanceCandidate(example, item); ok {
			compatible++
		}
	}
	if compatible != 2 {
		t.Fatalf("ambiguity setup matched %d surfaces", compatible)
	}
}

func TestDeferredSemanticParaphraseCannotStrengthenAuthority(t *testing.T) {
	requirement := "Each item may be taken at most once."
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-limit", Statement: "Every record is globally unique and selected exactly once.", Evidence: []string{requirement}}}}}}
	if err := validateInterfaceEvidence(requirement, answer); err != nil {
		t.Fatalf("grounded evidence with navigation paraphrase rejected: %v", err)
	}
	answer.Interfaces[0].DeferredSemantics[0].Evidence = []string{"Items are unique."}
	if err := validateInterfaceEvidence(requirement, answer); err == nil {
		t.Fatal("invented semantic evidence accepted")
	}
	acceptanceOnly := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", DeferredSemantics: []interfaceDeferredSemanticAnswer{{ID: "semantic-example", Statement: "the example returns 7", Evidence: []string{"expected:\n7"}}}}}}
	if err := validateInterfaceEvidence("expected:\n7", acceptanceOnly); err == nil {
		t.Fatal("acceptance-only deferred semantic accepted")
	}
}

func TestCanonicalUnresolvedRejectsConflictingPolicyOverlap(t *testing.T) {
	values := []interfaceUnresolvedAnswer{
		{ID: "unresolved-a", ScopeID: "in-a", PolicyKind: "range", Field: "range", Class: "implementation-choice", Constraint: "A"},
		{ID: "unresolved-b", ScopeID: "in-a", PolicyKind: "range", Field: "integer limits", Class: "blocking-ambiguity", Constraint: "B"},
	}
	if _, ok := canonicalizeInterfaceUnresolved(values); ok {
		t.Fatal("conflicting authoritative leaves were accepted")
	}
}

func TestNormalizerOwnsOutputTerminatorAndCanonicalPolicyScopes(t *testing.T) {
	answer := interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Outputs: []interfaceOutputAnswer{{ID: "out-result", TerminatorPolicy: "unspecified"}}, Grammars: []interfaceGrammarAnswer{{ID: "grammar-stdin", Segments: []interfaceGrammarSegmentAnswer{{ID: "segment-items", Cardinality: "repeated"}}}}, Unresolved: []interfaceUnresolvedAnswer{
		{ID: "unresolved-provider-blank", ScopeID: "if-cli", PolicyKind: "blank-line", Field: "blank", Class: "implementation-choice", Constraint: "preserve acceptance"},
		{ID: "unresolved-provider-incomplete", ScopeID: "if-cli", PolicyKind: "incomplete-record", Field: "incomplete", Class: "implementation-choice", Constraint: "preserve acceptance"},
	}}}}
	answer = normalizeInterfaceUncertainty("cli", answer)
	counts := map[string]int{}
	for _, leaf := range answer.Interfaces[0].Unresolved {
		counts[leaf.ScopeID+"/"+leaf.PolicyKind]++
	}
	for _, key := range []string{"out-result/output-terminator", "grammar-stdin/blank-line", "segment-items/incomplete-record"} {
		if counts[key] != 1 {
			t.Fatalf("canonical leaf %q count = %d; all=%#v", key, counts[key], answer.Interfaces[0].Unresolved)
		}
	}
}

func TestSemanticsRejectsUnknownOrDuplicateRelationSources(t *testing.T) {
	allowed := map[string]bool{"source-a": true, "source-b": true}
	for _, raw := range []string{
		`{"relations":[{"id":"relation-x","kind":"state-relation","source_ids":["source-a","invented"]}]}`,
		`{"relations":[{"id":"relation-x","kind":"state-relation","source_ids":["source-a","source-a"]}]}`,
		`{"relations":[{"id":"relation bad","kind":"state-relation","source_ids":["source-a","source-b"]}]}`,
		`{"relations":[]}`,
	} {
		if _, err := decodeSemanticsPhaseAnswer(raw, allowed); err == nil {
			t.Fatalf("invalid relation accepted: %s", raw)
		}
	}
	if _, err := decodeSemanticsPhaseAnswer(`{"relations":[{"id":"relation-x","kind":"state-flow","subject_source_id":"source-b","source_ids":["source-a"],"relation_ids":[]}]}`, allowed); err != nil {
		t.Fatalf("valid relation rejected: %v", err)
	}
}

func TestCompiledSemanticsReadsNonGrammarInputsAndDropsModelLabels(t *testing.T) {
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "semantic-argv", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "read one integer argument and print it",
		RequirementSHA256: textSHA("read one integer argument and print it")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened = planning.EvidenceAbsent, true
		updates[index].Confidence, updates[index].Evidence = 100, "test screening"
		updates[index].ContentSHA256, updates[index].RuleVersion = textSHA(updates[index].Evidence), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one line", Condition: "print it", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print it"}}}}}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{{ID: "relation-value-output", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-cli-output-out-value", SourceIDs: []string{"source-if-inventory-if-cli-input-in-value"}}}})
	if err != nil {
		t.Fatal(err)
	}
	spec := proposed.Nodes[len(proposed.Nodes)-1].Semantics
	if !slices.ContainsFunc(spec.Effects, func(effect planning.SemanticEffect) bool {
		return effect.Kind == "read" && effect.SourceID == "source-if-inventory-if-cli-input-in-value"
	}) {
		t.Fatalf("compiled semantics omitted authenticated argv read: %#v", spec.Effects)
	}
	encoded, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "network") || strings.Contains(string(encoded), "greedy") {
		t.Fatalf("navigation label leaked into authoritative semantics: %s", encoded)
	}
}

func TestBlockedSemanticsRepairSupersedesAcceptedArtifact(t *testing.T) {
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "semantic-repair", RepositoryRevision: "repo",
		RequirementRevision: 1, RequirementBody: "read one integer argument and print it",
		RequirementSHA256: textSHA("read one integer argument and print it")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened = planning.EvidenceAbsent, true
		updates[index].Confidence, updates[index].Evidence = 100, "test screening"
		updates[index].ContentSHA256, updates[index].RuleVersion = textSHA(updates[index].Evidence), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli",
		Inputs:  []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer argument"}}},
		Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value", Condition: "print it", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print it"}}}}}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	relation := semanticRelationAnswer{ID: "relation-input-output", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-cli-output-out-value", SourceIDs: []string{
		"source-if-inventory-if-cli-input-in-value"}}
	accepted, err := applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{relation}})
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := applySemanticsPhaseRepair(accepted, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{relation}})
	if err != nil {
		t.Fatal(err)
	}
	old, replacement := accepted.Nodes[len(accepted.Nodes)-1], repaired.Nodes[len(repaired.Nodes)-1]
	if repaired.Revision != accepted.Revision+1 || repaired.Nodes[len(frontier.Nodes)].State != planning.NodeInvalidated ||
		replacement.ID == old.ID || repaired.Obligations[len(frontier.Obligations)].State != planning.ObligationSuperseded ||
		repaired.Obligations[len(frontier.Obligations)].SupersededByID != replacement.ProducedObligationIDs[0] {
		t.Fatalf("semantics correction did not supersede exact prior artifact: old=%+v new=%+v", old, replacement)
	}
	priorProvenance := map[string]planning.ClaimProvenanceClass{}
	for _, item := range old.Semantics.Relations {
		priorProvenance[item.ID] = item.Provenance
	}
	for _, item := range replacement.Semantics.Relations {
		if prior, exists := priorProvenance[item.ID]; exists && item.Provenance != prior {
			t.Fatalf("repair laundered unchanged relation %q provenance from %q to %q", item.ID, prior, item.Provenance)
		}
	}
}

func TestArchitecturePartitionDerivesDeterministicExactEdges(t *testing.T) {
	frontier := semanticsFrontierForArchitectureTest(t)
	answer := architecturePhaseAnswer{Components: []architectureComponentAnswer{
		{ID: "component-input", SemanticRelationIDs: []string{"relation-input-output"}},
	}}
	first, err := applyArchitecturePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	second, err := applyArchitecturePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	left, _ := first.CanonicalJSON()
	right, _ := second.CanonicalJSON()
	if string(left) != string(right) {
		t.Fatal("identical architecture partition was not deterministic")
	}
	if strings.Contains(string(left), "network") || strings.Contains(string(left), "postgres") {
		t.Fatal("model prose leaked into architecture authority")
	}
}

func TestBlockedArchitectureRepairSupersedesExactArtifact(t *testing.T) {
	frontier := semanticsFrontierForArchitectureTest(t)
	answer := architecturePhaseAnswer{Components: []architectureComponentAnswer{{ID: "component-flow", SemanticRelationIDs: []string{"relation-input-output"}}}}
	accepted, err := applyArchitecturePhaseAnswer(frontier, answer)
	if err != nil {
		t.Fatal(err)
	}
	repaired, err := applyArchitecturePhaseRepair(accepted, answer)
	if err != nil {
		t.Fatal(err)
	}
	old := accepted.Nodes[len(accepted.Nodes)-1]
	newNode := repaired.Nodes[len(repaired.Nodes)-1]
	if repaired.Revision != accepted.Revision+1 || repaired.Nodes[len(frontier.Nodes)].State != planning.NodeInvalidated || newNode.ID == old.ID {
		t.Fatalf("architecture correction did not invalidate and replace exact artifact: old=%+v new=%+v", old, newNode)
	}
	oldObligation := accepted.Obligations[len(accepted.Obligations)-1]
	var retained planning.Obligation
	for _, obligation := range repaired.Obligations {
		if obligation.ID == oldObligation.ID {
			retained = obligation
		}
	}
	if retained.State != planning.ObligationSuperseded || retained.SupersededByID != newNode.ProducedObligationIDs[0] {
		t.Fatalf("architecture correction did not supersede exact obligation: %+v", retained)
	}
	for _, obligation := range accepted.Obligations {
		if obligation.ID != oldObligation.ID && obligation.State == planning.ObligationActive {
			found := false
			for _, input := range newNode.InputObligationIDs {
				found = found || input == obligation.ID
			}
			if !found {
				t.Fatalf("repair dropped unrelated active obligation %q", obligation.ID)
			}
		}
	}
}

func TestRepairDeltasPreserveUntouchedKnownGoodPlanningItems(t *testing.T) {
	semantics := mergeSemanticsRepairDelta([]planning.SemanticRelation{
		{ID: "relation-good", Kind: "constraint", SubjectSourceID: "source-good"},
		{ID: "relation-bad", Kind: "constraint", SubjectSourceID: "source-old"},
	}, []semanticRelationAnswer{{ID: "relation-bad", Kind: "constraint", SubjectSourceID: "source-fixed"}})
	if len(semantics) != 2 || semantics[0].ID != "relation-bad" || semantics[0].SubjectSourceID != "source-fixed" || semantics[1].ID != "relation-good" {
		t.Fatalf("semantic delta clobbered known-good relation: %+v", semantics)
	}
	architecture := mergeArchitectureRepairDelta([]planning.ArchitectureComponent{
		{ID: "component-good", SemanticRelationIDs: []string{"relation-good"}},
		{ID: "component-old", SemanticRelationIDs: []string{"relation-bad"}},
	}, []architectureComponentAnswer{{ID: "component-fixed", SemanticRelationIDs: []string{"relation-bad"}}})
	if len(architecture) != 2 || architecture[0].ID != "component-fixed" || architecture[1].ID != "component-good" {
		t.Fatalf("architecture delta clobbered known-good component: %+v", architecture)
	}
	frontier := planning.Graph{Nodes: []planning.Node{{ID: "accepted-interface", State: planning.NodeAccepted, Interface: &planning.InterfaceSpecification{
		EvidenceRecords: []planning.InterfaceEvidence{{ID: "e1", Fragment: "one input"}, {ID: "e2", Fragment: "one output"}},
		Surfaces: []planning.InterfaceSurface{
			{ID: "if-good", Kind: "cli", Inputs: []planning.InterfaceInput{{ID: "in-good", Name: "good", Transport: planning.TransportArgv, Position: 0, Cardinality: planning.CardinalityRequiredOne, Domain: planning.DomainInteger, MissingPolicy: planning.PolicyUnspecified, MalformedPolicy: planning.PolicyUnspecified, EvidenceIDs: []string{"e1"}}}},
			{ID: "if-bad", Kind: "cli", Outputs: []planning.InterfaceOutput{{ID: "out-old", Channel: "stdout", Domain: planning.DomainInteger, Cardinality: planning.CardinalityRequiredOne, EvidenceIDs: []string{"e2"}}}},
		},
	}}}}
	merged, err := mergeInterfaceRepairDelta(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-bad", Kind: "cli", Outputs: []interfaceOutputAnswer{{ID: "out-fixed", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value", Condition: "always", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"one output"}}}}}})
	if err != nil || len(merged.Interfaces) != 2 || merged.Interfaces[0].ID != "if-bad" || merged.Interfaces[1].ID != "if-good" || merged.Interfaces[1].Inputs[0].ID != "in-good" {
		t.Fatalf("interface delta clobbered known-good surface: %+v err=%v", merged.Interfaces, err)
	}
}

func TestArchitectureRepairDecoderAcceptsBoundedPartialPartition(t *testing.T) {
	allowed := map[string]bool{"relation-a": true, "relation-b": true}
	raw := `{"components":[{"id":"component-fixed","semantic_relation_ids":["relation-a"]}]}`
	if _, err := decodeArchitecturePhaseRepairDelta(raw, allowed); err != nil {
		t.Fatalf("bounded architecture delta=%v", err)
	}
	if _, err := decodeArchitecturePhaseAnswer(raw, allowed); err == nil {
		t.Fatal("initial architecture accepted an incomplete partition")
	}
}

func TestArchitectureResponseRecoveryRejectsHashMismatch(t *testing.T) {
	frontier := semanticsFrontierForArchitectureTest(t)
	execution := &AgentExecution{}
	turn := storage.PlanningPhaseTurn{ReplyRedacted: `{"components":[]}`, ReplySHA256: textSHA("different"), ProviderPromptRedacted: "p", ProviderPromptSHA256: textSHA("p"), ReplayPromptRedacted: "r", ReplayPromptSHA256: textSHA("r"), SchemaRedactedJSON: `{}`, SchemaSHA256: textSHA(`{}`), EventRedacted: `{}`, EventSHA256: textSHA(`{}`)}
	if _, err := execution.recoverAdaptivePlanningArchitectureResponse(t.Context(), frontier, turn); err == nil || !strings.Contains(err.Error(), "hash mismatch") {
		t.Fatalf("corrupt retained architecture response was not rejected: %v", err)
	}
}

func TestBehaviorUnitsStayInsideArchitectureAndDeriveDependencies(t *testing.T) {
	frontier := semanticsFrontierForArchitectureTest(t)
	architecture, err := applyArchitecturePhaseAnswer(frontier, architecturePhaseAnswer{Components: []architectureComponentAnswer{{ID: "component-flow", SemanticRelationIDs: []string{"relation-input-output"}}}})
	if err != nil {
		t.Fatal(err)
	}
	proposed, err := applyDeterministicBehaviorPhase(architecture)
	if err != nil {
		t.Fatal(err)
	}
	spec := proposed.Nodes[len(proposed.Nodes)-1].Behavior
	if spec.SchemaVersion != 2 || len(spec.Units) != 1 || spec.Units[0].Class != "atom" || len(spec.Dependencies) != 0 {
		t.Fatalf("unexpected behavior spec: %+v", spec)
	}
	for _, edge := range proposed.Edges {
		if edge.From == "intent-1" && edge.To == "behavior-program" && edge.Kind != planning.EdgeGroundedIn {
			t.Fatalf("coordinator behavior launders user authority through %q", edge.Kind)
		}
	}
	bad := proposed
	bad.Nodes[len(bad.Nodes)-1].Behavior.Units[0].ComponentID = "component-other"
	if err := bad.Validate(); err == nil {
		t.Fatal("corrupted cross-component behavior unit passed")
	}
}

func TestBehaviorRecoveryAuthenticatesEveryLocalIdentityField(t *testing.T) {
	base := storage.PlanningPhaseTurn{Phase: planning.PhaseBehavior, TurnSource: "coordinator-derivation", DerivationRuleID: "behavior-from-architecture", DerivationRuleVersion: "v1", ModelIdentifier: "codeflux-coordinator", ProducerProvider: "deterministic-local", ProducerLineage: "behavior-from-architecture-v1", ProducerRank: 1, ModelEffort: "deterministic"}
	if !authenticatedBehaviorDerivationTurn(base) {
		t.Fatal("valid local derivation identity rejected")
	}
	mutations := []func(*storage.PlanningPhaseTurn){
		func(v *storage.PlanningPhaseTurn) { v.Phase = planning.PhaseArchitecture },
		func(v *storage.PlanningPhaseTurn) { v.TurnSource = "provider" },
		func(v *storage.PlanningPhaseTurn) { v.DerivationRuleID = "other" },
		func(v *storage.PlanningPhaseTurn) { v.DerivationRuleVersion = "v2" },
		func(v *storage.PlanningPhaseTurn) { v.ModelIdentifier = "model" },
		func(v *storage.PlanningPhaseTurn) { v.ProducerProvider = "provider" },
		func(v *storage.PlanningPhaseTurn) { v.ProducerLineage = "other" },
		func(v *storage.PlanningPhaseTurn) { v.ProducerRank = 2 },
		func(v *storage.PlanningPhaseTurn) { v.ModelEffort = "low" },
	}
	for index, mutate := range mutations {
		candidate := base
		mutate(&candidate)
		if authenticatedBehaviorDerivationTurn(candidate) {
			t.Fatalf("identity mutation %d passed", index)
		}
	}
}

func TestPlanningVerificationCandidateIDsSelectExactPromotionPair(t *testing.T) {
	graph := planning.Graph{Nodes: []planning.Node{
		{ID: "verification-acceptance", Phase: planning.PhaseVerification, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{OracleClass: planning.OracleImplementationCandidate, Strategy: "exact-acceptance"}},
		{ID: "verification-properties", Phase: planning.PhaseVerification, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{OracleClass: planning.OracleImplementationCandidate, Strategy: "property-feasibility-optimality"}},
		{ID: "unrelated", Phase: planning.PhaseVerification, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{OracleClass: planning.OracleImplementationCandidate, Strategy: "other"}},
	}}
	acceptance, property, err := planningVerificationCandidateIDs(graph)
	if err != nil || acceptance != "verification-acceptance" || property != "verification-properties" {
		t.Fatalf("promotion candidates = %q, %q, %v", acceptance, property, err)
	}
	graph.Nodes = append(graph.Nodes, planning.Node{ID: "duplicate", Phase: planning.PhaseVerification, State: planning.NodeAccepted, Verification: &planning.VerificationSpecification{OracleClass: planning.OracleImplementationCandidate, Strategy: "exact-acceptance"}})
	if _, _, err := planningVerificationCandidateIDs(graph); err == nil {
		t.Fatal("duplicate exact-acceptance candidate was accepted")
	}
}

func TestAdaptivePlanningExecutionDerivationReplyExcludesAccumulatedGraph(t *testing.T) {
	frontier := planning.Graph{Nodes: []planning.Node{{ID: "semantics-large", Phase: planning.PhaseSemantics, Subject: strings.Repeat("retained-upstream-", 20)}}}
	proposed := frontier
	proposed.Nodes = append([]planning.Node(nil), frontier.Nodes...)
	proposed.Nodes = append(proposed.Nodes,
		planning.Node{ID: "execution-main", Phase: planning.PhaseExecution, Execution: &planning.ExecutionSpecification{ID: "unit-main"}},
		planning.Node{ID: "verification-interface-choices", Phase: planning.PhaseExecution, Verification: &planning.VerificationSpecification{SchemaVersion: 5}},
	)
	reply, err := adaptivePlanningExecutionDerivationReply(frontier, proposed)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(reply, "semantics-large") || strings.Contains(reply, "retained-upstream") {
		t.Fatalf("execution evidence duplicated accumulated graph: %s", reply)
	}
	if !strings.Contains(reply, "execution-main") || !strings.Contains(reply, "verification-interface-choices") {
		t.Fatalf("execution evidence omitted created nodes: %s", reply)
	}
}

func semanticsFrontierForArchitectureTest(t *testing.T) planning.Graph {
	t.Helper()
	seed, err := planning.NewSeed(planning.SeedInput{GraphID: "architecture-test", RepositoryRevision: "repo", RequirementRevision: 1, RequirementBody: "read one integer argument and print it", RequirementSHA256: textSHA("read one integer argument and print it")})
	if err != nil {
		t.Fatal(err)
	}
	updates := append([]planning.FeatureEvidence(nil), seed.Profile.Features...)
	for index := range updates {
		updates[index].State, updates[index].Screened, updates[index].Confidence, updates[index].Evidence, updates[index].ContentSHA256, updates[index].RuleVersion = planning.EvidenceAbsent, true, 100, "test screening", textSHA("test screening"), "test-v1"
	}
	frontier, err := planning.ApplyTrustedScreenings(seed, updates)
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applyInterfacePhaseAnswer(frontier, interfacePhaseAnswer{Interfaces: []interfaceAnswer{{ID: "if-cli", Kind: "cli", Inputs: []interfaceInputAnswer{{ID: "in-value", Name: "value", Transport: "argv", Position: 0, Cardinality: "required-one", Domain: "integer", MissingPolicy: "unspecified", MalformedPolicy: "unspecified", Evidence: []string{"one integer argument"}}}, Outputs: []interfaceOutputAnswer{{ID: "out-value", Channel: "stdout", Domain: "integer", Cardinality: "required-one", Framing: "one value", Condition: "print it", AdditionalOutputPolicy: "rejected", TerminatorPolicy: "unspecified", Evidence: []string{"print it"}}}}}, Evidence: "exact interface"})
	if err != nil {
		t.Fatal(err)
	}
	frontier, err = applySemanticsPhaseAnswer(frontier, semanticsPhaseAnswer{Relations: []semanticRelationAnswer{{ID: "relation-input-output", Kind: "state-flow", SubjectSourceID: "source-if-inventory-if-cli-output-out-value", SourceIDs: []string{"source-if-inventory-if-cli-input-in-value"}}}})
	if err != nil {
		t.Fatal(err)
	}
	return frontier
}

func TestArchitectureCoLocationDiagnosticBatchesEveryViolation(t *testing.T) {
	relations := map[string]planning.SemanticRelation{
		"relation-input":  {ID: "relation-input", Kind: "state-flow"},
		"relation-output": {ID: "relation-output", Kind: "output-binding", RelationIDs: []string{"relation-input"}},
		"relation-other":  {ID: "relation-other", Kind: "output-binding"},
		"relation-oracle": {ID: "relation-oracle", Kind: "acceptance-oracle", RelationIDs: []string{"relation-output", "relation-other"}},
	}
	components := map[string]string{
		"relation-input": "component-a", "relation-output": "component-b",
		"relation-other": "component-c",
	}
	violations := architectureCoLocationViolations(relations, components, map[string]string{})
	if len(violations) != 1 {
		t.Fatalf("violations=%v, want only the verification producer constraint; state-flow to output-binding is the typed domain-to-output cut", violations)
	}
	rendered := strings.Join(violations, "\n")
	for _, required := range []string{
		`verification relation "relation-oracle" output producers "relation-other", "relation-output"`,
	} {
		if !strings.Contains(rendered, required) {
			t.Fatalf("batched diagnostic omitted %q: %s", required, rendered)
		}
	}
}

func TestArchitecturePartitionDiagnosticNamesEveryMissingRelation(t *testing.T) {
	_, err := decodeArchitecturePhaseAnswer(
		`{"components":[{"id":"component-a","semantic_relation_ids":["relation-a"]}]}`,
		map[string]bool{"relation-a": true, "relation-b": true, "relation-c": true},
	)
	if err == nil || !strings.Contains(err.Error(), `missing relation_ids: "relation-b", "relation-c"`) {
		t.Fatalf("partition diagnostic did not name every missing relation: %v", err)
	}
}

func TestSemanticsStagePersistsOneTurnAndStopsForReview(t *testing.T) {
	t.Setenv(adaptivePlanningStageAuditEnvironment, "semantics")
	const requirement = "Create a CLI that reads one integer command-line argument and prints it on stdout."
	model := &scriptedEngineModel{turns: []func(agentloop.ModelInput) agentloop.ModelTurn{
		func(input agentloop.ModelInput) agentloop.ModelTurn {
			// The newline terminator lacks byte authority in this requirement.
			// PIPE-147b: the host corrects it mechanically and accepts, so one
			// scripted interface turn reaches the frontier without a retry.
			return agentloop.ModelTurn{MessageRedacted: `{"interfaces":[{"id":"if-cli","kind":"cli","inputs":[{"id":"in-value","name":"integer","transport":"argv","position":0,"key":"","cardinality":"required-one","domain":"integer","constraints":[],"missing_policy":"unspecified","malformed_policy":"unspecified","evidence":["one integer command-line argument"]}],"outputs":[{"id":"out-value","channel":"stdout","domain":"integer","cardinality":"required-one","framing":"one value","condition":"prints it","additional_output_policy":"unspecified","terminator_policy":"newline","constraints":[],"evidence":["prints it on stdout"]}],"statuses":[],"grammars":[],"deferred_semantics":[],"unresolved":[]}],"evidence":"one integer command-line argument and prints it on stdout","inapplicable_reason":""}`}
		},
		func(input agentloop.ModelInput) agentloop.ModelTurn {
			var projection struct {
				Sources map[string]planning.SemanticSource `json:"required_source_catalog"`
			}
			for _, context := range input.RepositoryContext {
				if context.Path == "planning/accepted-interface-projection" {
					_ = json.Unmarshal([]byte(context.ContentRedacted), &projection)
				}
			}
			var segment, acceptance, output, inputSource string
			var related []string
			for id, source := range projection.Sources {
				switch source.Role {
				case "segment":
					if len(source.RelatedIDs) > 1 {
						segment, related = id, source.RelatedIDs
					}
				case "acceptance":
					acceptance = id
				case "output":
					output = id
				case "input":
					inputSource = id
				}
			}
			relations := []semanticRelationAnswer{}
			if segment != "" {
				relations = append(relations, semanticRelationAnswer{ID: "relation-record", Kind: "coupled-record", SubjectSourceID: segment, SourceIDs: append([]string(nil), related...)})
			}
			if acceptance != "" && output != "" {
				relations = append(relations, semanticRelationAnswer{ID: "relation-oracle", Kind: "acceptance-oracle", SubjectSourceID: acceptance, SourceIDs: []string{output}, RelationIDs: []string{"relation-record"}})
			}
			if len(relations) == 0 && inputSource != "" && output != "" {
				relations = append(relations, semanticRelationAnswer{ID: "relation-input-output", Kind: "state-flow", SubjectSourceID: output, SourceIDs: []string{inputSource}})
			}
			body, _ := json.Marshal(semanticsPhaseAnswer{Relations: relations})
			return agentloop.ModelTurn{MessageRedacted: string(body)}
		},
	}}
	engine := startEscalatingEngineFixture(t, func(named string) (agentloop.FixedModel, error) {
		rung, err := pipeline.ParseRung(named)
		if err != nil {
			return nil, err
		}
		model.identity = providers.ModelIdentity{Provider: providers.ProviderIdentity{Adapter: "scripted", Provider: "scripted"}, Model: rung.Model, Revision: "scripted"}
		model.effort = rung.Effort
		return model, nil
	})
	ctx := context.Background()
	requestID := engine.request(t, requirement)
	created, err := engine.lifecycle.CreateTaskFromRequirement(ctx, transport.CreateTaskCommand{ThreadID: engine.threadID, RequestMessageID: &requestID, Requirement: requirement, TaskClass: string(fingerprint.TaskClassFeature), RepositoryRevision: strings.Repeat("1", 40), BaselineModelRevision: "scripted", ToolConfigurationVersion: "tools-v1", ValidationProfileVersion: "profile-v1", AffectedPackages: []string{"cmd/demo"}, IdempotencyKey: "adaptive-semantics-intake"})
	if err != nil {
		t.Fatal(err)
	}
	ready := driveTaskToReady(t, engine.repositories, created.TaskID, created.Revision)
	preflight, err := engine.application.TaskPreflightService().BindExecution(ctx, created.TaskID, ready, ForecastedTask{Policy: storage.ExecutionPolicyRevision{Revision: created.PolicyRevision}, Forecast: storage.EffortForecastRevision{Revision: created.ForecastRevision}}, "adaptive-semantics-bind")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.lifecycle.StartPreparedTask(ctx, transport.StartTaskCommand{TaskID: created.TaskID, ExpectedRevision: ready, PreflightRevision: preflight.Revision, IdempotencyKey: "adaptive-semantics-start"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) && !(engine.rows("planning_phase_turns") == 1 && strings.Contains(engine.narration(), "durably paused")) {
		time.Sleep(100 * time.Millisecond)
	}
	if engine.rows("planning_phase_turns") != 1 || !strings.Contains(engine.narration(), "durably paused") {
		t.Fatalf("stage did not stop after one durable turn: model=%d turns=%d frontiers=%d plans=%d\n%s", model.round, engine.rows("planning_phase_turns"), engine.rows("planning_frontier_revisions"), engine.rows("agent_plan_revisions"), engine.narration())
	}
	// One provider turn. A named-phase audit stops at the phase the operator
	// asked to inspect, so the in-run frontier review -- which would otherwise
	// carry the cascade straight past it -- does not run here. See
	// agent_execution.go.
	if model.round != 1 {
		t.Fatalf("provider turns=%d, want host-corrected interface accepted on the first turn (PIPE-147b: no provider retry for a mechanical fix)", model.round)
	}
	if got := engine.rows("agent_plan_revisions"); got != 0 {
		t.Fatalf("legacy planner ran after semantics boundary: %d plan revisions", got)
	}
	if got := engine.rows("planning_frontier_revisions"); got != 3 {
		t.Fatalf("frontier revisions=%d, want durable seed/screen/interface", got)
	}
	for _, fragment := range []string{"interface revision", "hostile review", "durably paused"} {
		if !strings.Contains(engine.narration(), fragment) {
			t.Fatalf("stage report omitted %q:\n%s", fragment, engine.narration())
		}
	}
	graphs, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectPlanningGraph, TaskID: created.TaskID.String(), Limit: 2})
	if err != nil || len(graphs.Rows) != 1 {
		t.Fatalf("planning graph inspection = %#v, %v", graphs, err)
	}
	graphID, runText := graphs.Rows[0].Fields["id"], graphs.Rows[0].Fields["run_id"]
	runID, err := domain.ParseRunID(runText)
	if err != nil {
		t.Fatal(err)
	}
	turns, err := engine.repositories.Inspect(ctx, storage.InspectionQuery{Entity: storage.InspectPlanningPhaseTurn, TaskID: created.TaskID.String(), RunID: runText, Limit: 2})
	if err != nil || len(turns.Rows) != 1 {
		t.Fatalf("planning turn inspection = %#v, %v", turns, err)
	}
	acceptedTurnID := ""
	for _, row := range turns.Rows {
		if row.Fields["state"] == "accepted" {
			acceptedTurnID = row.Fields["id"]
		}
	}
	if acceptedTurnID == "" {
		t.Fatal("bounded retry did not retain an accepted interface turn")
	}
	report := "independent hostile review cleared the exact interface frontier"
	if err := engine.repositories.RecordSealedPlanningPhaseReview(ctx, storage.RecordSealedPlanningPhaseReview{Review: storage.RecordPlanningPhaseReview{ID: "review-interface-cleared", GraphID: graphID, FrontierRevision: 3, PhaseTurnID: acceptedTurnID, ReviewerIdentifier: "carson", ReviewerProvider: "independent", ReviewerLineage: "hostile-audit", ReviewerRank: 3, Status: "cleared", ReportSHA256: textSHA(report), ReportRedacted: report}}); err != nil {
		t.Fatal(err)
	}
	paused, err := engine.repositories.ReadTaskControl(ctx, created.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	resumeEvent, err := domain.NewEventID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := engine.repositories.ResumeControlledTask(ctx, storage.ResumeControlledTask{EventID: resumeEvent, TaskID: created.TaskID, RunID: runID, ExpectedTaskRevision: paused.TaskRevision, ExpectedRunRevision: paused.RunRevision, NonOverlappingFiles: []string{}, IdempotencyKey: "resume-reviewed-interface"}); err != nil {
		t.Fatal(err)
	}
	agent, ok := engine.lifecycle.agent.(*AgentExecution)
	if !ok {
		t.Fatal("engine did not retain the adaptive agent execution")
	}
	scope, err := agent.resolveScope(ctx, created.TaskID)
	if err != nil {
		t.Fatal(err)
	}
	resumedReport, err := agent.runAdaptivePlanningInterfacePhase(ctx, scope, runID, nil)
	if err != nil {
		t.Fatalf("reviewed semantics resume failed: %v", err)
	}
	if err := agent.pauseForAdaptivePlanningReview(ctx, scope, created.TaskID, runID); err != nil {
		t.Fatalf("semantics review pause failed: %v", err)
	}
	if err := agent.pauseForAdaptivePlanningReview(ctx, scope, created.TaskID, runID); err != nil {
		t.Fatalf("lost-response pause replay failed: %v", err)
	}
	if model.round != 2 || engine.rows("planning_phase_turns") != 2 || engine.rows("planning_graphs") != 1 || engine.rows("agent_plan_revisions") != 0 || !strings.Contains(resumedReport, "semantics revision") {
		t.Fatalf("reviewed resume model=%d turns=%d graphs=%d plans=%d report=%q", model.round, engine.rows("planning_phase_turns"), engine.rows("planning_graphs"), engine.rows("agent_plan_revisions"), resumedReport)
	}
}

// TestPlanningRungFloorRisesWithRejectedAttempts pins the stall-then-escalate
// shape for rejected planning retries: attempts one and two keep the
// profile's floor, each further pair raises it one rung, and the configured
// planning ceiling caps the climb. Rung 144's second run spent five
// interface attempts — three rejected identically — on the rung the profile
// chose first, with the stronger configured rung never tried.
func TestPlanningRungFloorRisesWithRejectedAttempts(t *testing.T) {
	settings := pipeline.DefaultSettings()
	ladder := len(settings.ModelLadder)
	if ladder < 2 {
		t.Fatalf("the default ladder holds %d rung(s); this test needs 2+", ladder)
	}
	for _, testCase := range []struct {
		attempt uint32
		floor   uint8
		want    uint8
	}{
		{0, 1, 1},
		{1, 1, 1},
		{2, 1, 1},
		{3, 1, 2},
		{4, 1, 2},
		{5, 1, 3},
		{7, 1, 4},
	} {
		got := planningRungFloorForAttempt(settings, testCase.floor, testCase.attempt)
		want := testCase.want
		// The configured ceiling caps the climb whatever the attempt count.
		ceiling := slices.Index(settings.ModelLadder, settings.PlanningRung)
		limit := ladder
		if ceiling >= 0 && ceiling+1 < limit {
			limit = ceiling + 1
		}
		if int(want) > limit {
			want = uint8(limit)
		}
		if got != want {
			t.Errorf("attempt %d with profile floor %d: floor = %d, want %d",
				testCase.attempt, testCase.floor, got, want)
		}
	}
	// A profile floor already at the ceiling never climbs past it.
	top := planningRungFloorForAttempt(settings, uint8(ladder), 9)
	if int(top) > ladder {
		t.Errorf("floor climbed past the ladder: %d of %d rungs", top, ladder)
	}
}

func TestBoundedPlanningPhaseStartsLowAndRetainedRejectionsEarnHighEffort(t *testing.T) {
	settings := pipeline.DefaultSettings()
	high := pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String()
	low := pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortLow}.String()
	lowRank := uint8(slices.Index(settings.ModelLadder, low) + 1)
	base := planningRoute{Rung: high, Basis: "protected-risk"}
	for _, attempt := range []uint32{0, 1, 2} {
		got, rank := planningPhaseSynthesisRoute(settings, base, 4, planning.PhaseInterface, attempt)
		if got.Rung != low || rank != lowRank || !strings.Contains(got.Basis, "bounded-interface-first-pass") {
			t.Fatalf("attempt %d route=%+v rank=%d, want %q rank %d", attempt, got, rank, low, lowRank)
		}
	}
	got, rank := planningPhaseSynthesisRoute(settings, base, 4, planning.PhaseInterface, 3)
	if got.Rung != high || rank != 4 || got.Basis != base.Basis {
		t.Fatalf("third attempt route=%+v rank=%d, want retained high route", got, rank)
	}

	withoutLow := settings
	withoutLow.ModelLadder = []string{high}
	got, rank = planningPhaseSynthesisRoute(withoutLow, base, 1, planning.PhaseInterface, 1)
	if got.Rung != base.Rung || got.Basis != base.Basis || rank != 1 {
		t.Fatalf("route invented an unconfigured rung: %+v rank=%d", got, rank)
	}
}
