package coordinator

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/repair"
)

func TestVerificationPhaseContractLeavesChecksToModelAndAuthorityToHost(t *testing.T) {
	schema := verificationPhaseSchema()
	if !json.Valid(schema.Schema) {
		t.Fatalf("verification phase schema is invalid JSON: %s", schema.Schema)
	}
	for _, phrase := range []string{"LLM must author the checks", "exact obligation_ids and artifact_ids", "package purity", "startup migration", "parameterized queries", "preserve every existing assertion byte-for-byte"} {
		if !strings.Contains(verificationPhaseInstruction(), phrase) {
			t.Fatalf("verification contract omitted %q", phrase)
		}
	}
	if _, err := decodeVerificationPhaseAnswer(`{"contract_assertions":[],"extra":true}`); err == nil {
		t.Fatal("verification decoder accepted an unknown or empty shape")
	}
}

func TestVerificationAssertionAuthorityKeepsRequirementAndArchitectureLayersSeparate(t *testing.T) {
	obligations := map[string]planning.Obligation{
		"intent-obligation":       {ID: "intent-obligation", Authority: planning.AuthorityUser, Claim: planning.ClaimIntent},
		"semantics-obligation-x":  {ID: "semantics-obligation-x", Authority: planning.AuthorityModel, Claim: planning.ClaimBehavior},
		"architecture-obligation": {ID: "architecture-obligation", Authority: planning.AuthorityModel, Claim: planning.ClaimArchitecture},
	}
	layer, provenance, err := verificationAssertionAuthority([]string{"intent-obligation", "semantics-obligation-x"}, obligations)
	if err != nil || layer != "requirement-semantic" || provenance != planning.ClaimRequirementFact {
		t.Fatalf("requirement semantics received %q/%q: %v", layer, provenance, err)
	}
	layer, provenance, err = verificationAssertionAuthority([]string{"architecture-obligation"}, obligations)
	if err != nil || layer != "architecture-conformance" || provenance != planning.ClaimReviewedPlanContract {
		t.Fatalf("architecture conformance received %q/%q: %v", layer, provenance, err)
	}
	if _, _, err := verificationAssertionAuthority([]string{"semantics-obligation-x", "architecture-obligation"}, obligations); err == nil {
		t.Fatal("mixed requirement-semantic and architecture-conformance assertion was accepted")
	}
}

func modelVerificationAnswer(frontier planning.Graph, id, artifact string) verificationPhaseAnswer {
	obligations := []string{}
	for _, obligation := range frontier.Obligations {
		if obligation.State == planning.ObligationActive && obligation.Authority != planning.AuthorityUser {
			obligations = append(obligations, obligation.ID)
		}
	}
	return verificationPhaseAnswer{ContractAssertions: []verificationContractAssertionAnswer{{
		ID: id, Kind: "package-boundary", Statement: "the implementation keeps the required pure package isolated from transport imports",
		TestMethod: "inspect the package import graph and fail if the pure package imports net/http", ObligationIDs: obligations, ArtifactIDs: []string{artifact},
	}}}
}

func TestModelVerificationBindsRequirementChecksAndAtomicDerivedScope(t *testing.T) {
	frontier := modelBehaviorFrontier(t)
	answer := modelVerificationAnswer(frontier, "verify-pure-package", "component-program")
	proposed, err := applyModelVerificationPhase(frontier, answer, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := proposed.Validate(); err != nil {
		t.Fatal(err)
	}
	propertyID := ""
	for _, node := range proposed.Nodes {
		if node.State == planning.NodeAccepted && node.Verification != nil && node.Verification.Strategy == "property-feasibility-optimality" {
			propertyID = node.ID
			if node.Authority != planning.AuthorityModel || node.Verification.SchemaVersion != 6 || len(node.Verification.ContractAssertions) != 1 {
				t.Fatalf("model verification authority was not retained: %+v", node)
			}
		}
	}
	if propertyID == "" {
		t.Fatal("model verification omitted property candidate")
	}
	acceptanceID, selectedPropertyID, err := planningVerificationCandidateIDs(proposed)
	if err != nil || selectedPropertyID != propertyID {
		t.Fatalf("model verification candidates are not promotable: %q %q %v", acceptanceID, selectedPropertyID, err)
	}
	promoted, err := planning.PromoteVerification(proposed, planning.TrustedEvidence{ID: "acceptance-proof", SHA256: strings.Repeat("a", 64), OracleClass: planning.OracleAcceptance, RuleID: "promote-exact-acceptance", RuleVersion: "v1", SourceNodeID: acceptanceID})
	if err != nil {
		t.Fatal(err)
	}
	promoted, err = planning.PromoteVerification(promoted, planning.TrustedEvidence{ID: "review-proof", SHA256: strings.Repeat("b", 64), OracleClass: planning.OracleIndependentReview, RuleID: "promote-independent-review", RuleVersion: "v1", SourceNodeID: propertyID})
	if err != nil {
		t.Fatal(err)
	}
	if err := promoted.Validate(); err != nil {
		t.Fatal(err)
	}

	repairedAnswer := answer
	repairedAnswer.ContractAssertions = append(repairedAnswer.ContractAssertions, verificationContractAssertionAnswer{
		ID: "verify-package-integration", Kind: "integration", Statement: "the package participates in the complete program path",
		TestMethod: "run a package-level integration test through the accepted behavior", ObligationIDs: append([]string(nil), answer.ContractAssertions[0].ObligationIDs...), ArtifactIDs: []string{"component-program"},
	})
	binding := &planningRepairDispatchBinding{ScheduledSurfaces: []repair.Surface{{Kind: repair.SurfacePackage, Name: "component-program"}}}
	repaired, err := applyModelVerificationPhase(proposed, repairedAnswer, binding)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := observePlanningRepairScope(proposed, repaired, binding.ScheduledSurfaces)
	if err != nil {
		t.Fatal(err)
	}
	if !slicesContain(observed.ChangedIDs, "verify-package-integration") {
		t.Fatalf("derived verification assertion was not observed: %v", observed.ChangedIDs)
	}
	for _, id := range observed.ChangedIDs {
		if strings.HasPrefix(id, "assert-relation-") {
			t.Fatalf("atomic requirement repair regenerated unrelated semantic assertion %q", id)
		}
	}
}

func TestModelVerificationRefusesUnscheduledGOODAndUnknownAuthority(t *testing.T) {
	frontier := modelBehaviorFrontier(t)
	answer := modelVerificationAnswer(frontier, "verify-pure-package", "component-program")
	proposed, err := applyModelVerificationPhase(frontier, answer, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := answer
	changed.ContractAssertions[0].Statement = "silently weakened check"
	binding := &planningRepairDispatchBinding{ScheduledSurfaces: []repair.Surface{{Kind: repair.SurfacePackage, Name: "some-other-component"}}}
	preserved, err := applyModelVerificationPhase(proposed, changed, binding)
	if err != nil {
		t.Fatalf("atomic merge rejected a response whose collateral GOOD mutation can be discarded: %v", err)
	}
	var retained planning.VerificationContractAssertion
	for _, node := range preserved.Nodes {
		if node.State == planning.NodeAccepted && node.Verification != nil && node.Verification.Strategy == "property-feasibility-optimality" {
			retained = node.Verification.ContractAssertions[0]
		}
	}
	if retained.Statement == changed.ContractAssertions[0].Statement {
		t.Fatalf("atomic merge admitted collateral GOOD mutation: %#v", retained)
	}
	unknown := modelVerificationAnswer(frontier, "verify-unknown", "invented-component")
	if _, err := applyModelVerificationPhase(frontier, unknown, nil); err == nil {
		t.Fatal("verification plan accepted an unknown authority artifact")
	}
}

func TestVerificationAggregateRepairAtomicallyAdmitsHostDerivedAssertions(t *testing.T) {
	frontier := modelBehaviorFrontier(t)
	answer := modelVerificationAnswer(frontier, "verify-pure-package", "component-program")
	proposed, err := applyModelVerificationPhase(frontier, answer, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, propertyID, err := planningVerificationCandidateIDs(proposed)
	if err != nil {
		t.Fatal(err)
	}
	repairAnswer := answer
	repairAnswer.ContractAssertions = append(repairAnswer.ContractAssertions, verificationContractAssertionAnswer{ID: "verify-module-identity", Kind: "package-boundary", Statement: "module identity is exact", TestMethod: "inspect go.mod", ObligationIDs: append([]string(nil), answer.ContractAssertions[0].ObligationIDs...), ArtifactIDs: append([]string(nil), answer.ContractAssertions[0].ArtifactIDs...)})
	binding := &planningRepairDispatchBinding{ScheduledSurfaces: []repair.Surface{{Kind: repair.SurfaceInvariant, Name: propertyID}}, AuthorizedArtifactIDs: []string{propertyID}}
	repaired, err := applyModelVerificationPhase(proposed, repairAnswer, binding)
	if err != nil {
		t.Fatal(err)
	}
	observed, err := observePlanningRepairScope(proposed, repaired, binding.ScheduledSurfaces)
	if err != nil {
		t.Fatalf("scheduled verification aggregate rejected its host-derived assertion closure: %v", err)
	}
	if !slicesContain(observed.ChangedIDs, "verify-module-identity") {
		t.Fatalf("module assertion was not observed: %v", observed.ChangedIDs)
	}
}

func TestVerificationLeafRepairPreservesFrozenBaseAndSiblingAssertions(t *testing.T) {
	frontier := modelBehaviorFrontier(t)
	answer := modelVerificationAnswer(frontier, "verify-first", "component-program")
	first := answer.ContractAssertions[0]
	for _, id := range []string{"verify-second", "verify-third"} {
		sibling := first
		sibling.ID = id
		sibling.Statement = "retained sibling " + id
		answer.ContractAssertions = append(answer.ContractAssertions, sibling)
	}
	proposed, err := applyModelVerificationPhase(frontier, answer, nil)
	if err != nil {
		t.Fatal(err)
	}
	repairAnswer := answer
	repairAnswer.ContractAssertions = append([]verificationContractAssertionAnswer(nil), answer.ContractAssertions...)
	repairAnswer.ContractAssertions[1].Statement = "authorized repaired statement"
	binding := &planningRepairDispatchBinding{
		ScheduledSurfaces:     []repair.Surface{{Kind: repair.SurfaceInvariant, Name: "verify-second"}},
		AuthorizedArtifactIDs: []string{"verify-second"},
	}
	repaired, err := applyModelVerificationPhase(proposed, repairAnswer, binding)
	if err != nil {
		t.Fatal(err)
	}
	// The immutable transaction base must still expose its accepted property
	// node. A shallow Graph copy used to invalidate it in place, causing the
	// scope observer to misclassify both siblings as newly added writes.
	acceptedBase := false
	for _, node := range proposed.Nodes {
		if node.State == planning.NodeAccepted && node.Verification != nil && node.Verification.Strategy == "property-feasibility-optimality" {
			acceptedBase = true
		}
	}
	if !acceptedBase {
		t.Fatal("verification leaf repair mutated its frozen base graph")
	}
	observed, err := observePlanningRepairScope(proposed, repaired, planningRepairObservedSurfaces(*binding))
	if err != nil {
		t.Fatal(err)
	}
	if !slicesContain(observed.ChangedIDs, "verify-second") || slicesContain(observed.ChangedIDs, "verify-first") || slicesContain(observed.ChangedIDs, "verify-third") {
		t.Fatalf("verification leaf repair changed the wrong closure: %v", observed.ChangedIDs)
	}
}

func slicesContain(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestVerificationRepairPromptCandidateIsCompactAndRoundTripsCurrentAssertions(t *testing.T) {
	frontier := modelBehaviorFrontier(t)
	want := modelVerificationAnswer(frontier, "verify-pure-package", "component-program")
	proposed, err := applyModelVerificationPhase(frontier, want, nil)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := verificationRepairPromptCandidate(proposed)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(want.ContractAssertions[0].ObligationIDs)
	slices.Sort(want.ContractAssertions[0].ArtifactIDs)
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(candidate) != string(wantJSON) {
		t.Fatalf("verification repair candidate = %s, want %s", candidate, wantJSON)
	}
	if strings.Contains(string(candidate), `"Nodes"`) || len(candidate) > 64<<10 {
		t.Fatalf("verification repair candidate retained the whole graph or exceeded its compact bound: %d bytes", len(candidate))
	}
}
