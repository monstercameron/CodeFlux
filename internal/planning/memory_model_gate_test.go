package planning

import (
	"strings"
	"testing"
)

// MEM-070 and MEM-071. The registry makes a verdict replayable; the gate makes
// a wrong verdict harmless.

// TestPromptTemplateFor_AnUnregisteredTemplateIsRefused, and refused with the
// registered ids named -- a caller misconfiguring one needs to know what exists.
func TestPromptTemplateFor_AnUnregisteredTemplateIsRefused(t *testing.T) {
	if _, err := PromptTemplateFor("invented", "v1"); err == nil {
		t.Fatal("an unregistered template id resolved")
	} else if !strings.Contains(err.Error(), "memory-discovery-proposal") {
		t.Fatalf("error = %v, want the registered ids named", err)
	}
	if _, err := PromptTemplateFor("memory-discovery-proposal", "v99"); err == nil {
		t.Fatal("an unregistered version resolved")
	}
	if err := ValidatePromptTemplateReference("memory-discovery-proposal", "v1"); err != nil {
		t.Fatalf("a registered template failed the settings-time check: %v", err)
	}
}

// TestValidateRegisteredPromptTemplates_HoldsTheRegistryItself: a template with
// no body, no purpose, or an undeclared shape is a configuration error in this
// codebase, and the only honest time to find it is before anything depends on it.
func TestValidateRegisteredPromptTemplates_HoldsTheRegistryItself(t *testing.T) {
	if err := ValidateRegisteredPromptTemplates(); err != nil {
		t.Fatalf("the shipped registry is invalid: %v", err)
	}
	if len(RegisteredPromptTemplateIDs()) == 0 {
		t.Fatal("the registry is empty, so no gate can be configured at all")
	}
}

// TestPromptTemplate_DigestCatchesAnEditedTemplate.
//
// A version number alone silently misses an edit, because nothing stops
// somebody changing a template without bumping it. The digest is what makes a
// recorded verdict checkable against the template it names.
func TestPromptTemplate_DigestCatchesAnEditedTemplate(t *testing.T) {
	original := PromptTemplate{Body: "ask the question"}
	edited := PromptTemplate{Body: "ask the question differently"}
	if original.Digest() == edited.Digest() {
		t.Fatal("two different templates share a digest")
	}
	if original.Digest() != (PromptTemplate{Body: "ask the question"}).Digest() {
		t.Fatal("the digest is not a function of the body alone")
	}
}

func gateRequest(mode ModelGateMode, candidates ...string) ModelGateRequest {
	return ModelGateRequest{
		Stage: ModelGateApplicabilityVeto, Mode: mode,
		PromptTemplateID: "memory-applicability-veto", PromptTemplateVersion: "v1",
		ModelID: "gpt-5.6-terra", ModelVersion: "2026-08-01",
		Candidates: candidates,
	}
}

// TestApplyModelGate_AnInventedIdIsRefusedEntirely.
//
// Filtering it out would be treating a gate that invents as a gate that made
// one mistake. It is not: nothing about the rest of that answer is more
// trustworthy than the part that was fabricated.
func TestApplyModelGate_AnInventedIdIsRefusedEntirely(t *testing.T) {
	_, err := ApplyModelGate(gateRequest(ModelGateLive, "a", "b"),
		ModelGateAnswer{Keep: []string{"a", "invented"}})
	if err == nil {
		t.Fatal("a gate that returned an id nobody offered was accepted")
	}
	if !strings.Contains(err.Error(), "invented") {
		t.Fatalf("error = %v, want it to name the fabricated id", err)
	}
}

// TestApplyModelGate_IsMonotoneBySignature: a live subtractive gate can remove
// and never add.
func TestApplyModelGate_IsMonotoneBySignature(t *testing.T) {
	offered := []string{"a", "b", "c"}
	verdict, err := ApplyModelGate(gateRequest(ModelGateLive, offered...),
		ModelGateAnswer{Keep: []string{"a", "c"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(verdict.Keep) != 2 {
		t.Fatalf("keep = %v, want the subset the gate chose", verdict.Keep)
	}
	if !verdict.IsMonotone(offered) {
		t.Fatalf("keep = %v is not a subset of %v", verdict.Keep, offered)
	}
	// Everything a replay needs is stamped, because any one alone is
	// insufficient: the model can change under a fixed prompt, the prompt under
	// a fixed version, and the input under both.
	switch {
	case verdict.ModelID == "" || verdict.ModelVersion == "":
		t.Fatal("the verdict does not name the model that produced it")
	case verdict.PromptDigest == "":
		t.Fatal("the verdict does not name the exact template that produced it")
	case verdict.InputSHA256 == "":
		t.Fatal("the verdict does not name the input it answered about")
	case verdict.Temperature != GreedyTemperature:
		t.Fatalf("temperature = %v, want greedy: a sampled gate describes one roll rather than the gate", verdict.Temperature)
	}
}

// TestApplyModelGate_ShadowAndAdvisoryRecordAndDoNotDecide.
//
// Recorded rather than skipped: measuring the false-veto rate is the only way a
// gate ever earns live mode.
func TestApplyModelGate_ShadowAndAdvisoryRecordAndDoNotDecide(t *testing.T) {
	offered := []string{"a", "b", "c"}
	for _, mode := range []ModelGateMode{ModelGateShadow, ModelGateAdvisory} {
		verdict, err := ApplyModelGate(gateRequest(mode, offered...),
			ModelGateAnswer{Keep: []string{"a"}})
		if err != nil {
			t.Fatal(err)
		}
		if len(verdict.Keep) != len(offered) {
			t.Fatalf("%s mode dropped candidates: keep = %v", mode, verdict.Keep)
		}
		if verdict.PromptDigest == "" {
			t.Fatalf("%s mode recorded no replay identity, so the rate can never be measured", mode)
		}
	}
}

// TestApplyModelGate_AbstainIsFirstClassAndResolvesToTheDefault.
func TestApplyModelGate_AbstainIsFirstClassAndResolvesToTheDefault(t *testing.T) {
	offered := []string{"a", "b"}
	verdict, err := ApplyModelGate(gateRequest(ModelGateLive, offered...),
		ModelGateAnswer{Abstained: true, AbstainReason: "the task description does not say which applies"})
	if err != nil {
		t.Fatal(err)
	}
	if !verdict.Abstained || len(verdict.Keep) != len(offered) {
		t.Fatalf("verdict = %#v, want an abstention resolving to the deterministic default", verdict)
	}
	// An abstention nobody explained cannot be told from a broken gate.
	if _, err := ApplyModelGate(gateRequest(ModelGateLive, offered...),
		ModelGateAnswer{Abstained: true}); err == nil {
		t.Fatal("an abstention with no reason was accepted")
	}
}

// TestApplyModelGate_RefusesAnUndeclaredStageModeOrTemplate.
func TestApplyModelGate_RefusesAnUndeclaredStageModeOrTemplate(t *testing.T) {
	base := gateRequest(ModelGateLive, "a")
	for name, mutate := range map[string]func(*ModelGateRequest){
		"an undeclared stage":    func(r *ModelGateRequest) { r.Stage = "guessing" },
		"an undeclared mode":     func(r *ModelGateRequest) { r.Mode = "sort-of-live" },
		"an unregistered prompt": func(r *ModelGateRequest) { r.PromptTemplateID = "invented" },
		"no model named":         func(r *ModelGateRequest) { r.ModelID = "" },
		"no model version named": func(r *ModelGateRequest) { r.ModelVersion = "" },
	} {
		request := base
		mutate(&request)
		if _, err := ApplyModelGate(request, ModelGateAnswer{Keep: []string{"a"}}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestShouldDemoteModelGate_NeedsARateNotAnIncident.
//
// A gate that is wrong once is a gate; one wrong five percent of the time is a
// liability. And a false veto is invisible to the run that pays it -- the run
// never learns what it lost -- so the bar has to be enforced by measurement.
func TestShouldDemoteModelGate_NeedsARateNotAnIncident(t *testing.T) {
	if demote, reason := ShouldDemoteModelGate(5, 5); demote {
		t.Fatalf("demoted on %s: five vetoes is not a rate", reason)
	}
	if demote, _ := ShouldDemoteModelGate(100, 6); !demote {
		t.Fatal("a 6% false-veto rate survived a 5% bar")
	}
	if demote, _ := ShouldDemoteModelGate(100, 5); demote {
		t.Fatal("a rate exactly at the bar was demoted")
	}
	// Incoherent counters demote: a gate that cannot be shown to be safe is not
	// left live on the strength of a broken measurement.
	if demote, _ := ShouldDemoteModelGate(3, 9); !demote {
		t.Fatal("incoherent counters left the gate live")
	}
}

// TestModelGateStages_AreTheSevenInsertionPoints.
func TestModelGateStages_AreTheSevenInsertionPoints(t *testing.T) {
	if len(ModelGateStages()) != 7 {
		t.Fatalf("stages = %v, want the seven §4.10 lists", ModelGateStages())
	}
	if ModelGateStage("somewhere-else").IsValid() {
		t.Fatal("an undeclared insertion point was accepted")
	}
	if ModelGateShadow.Decides() || ModelGateAdvisory.Decides() {
		t.Fatal("a gate that has not earned live mode decides something")
	}
	if !ModelGateLive.Decides() {
		t.Fatal("a live gate decides nothing")
	}
}
