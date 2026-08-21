package repair

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestDecodeReviewResponseRetainsAllFindingsAndRequiresAllDimensions(t *testing.T) {
	data := []byte(`{"findings":[{"id":"BAD-3","authority_ids":["MUST-1"],"affected_surfaces":[{"kind":"file","name":"c.go"}],"violated_invariant":"inv","observed":"bad","expected":"good","counterexample":"c","regression_oracle":"go test","dependencies":[],"confidence":0.9},{"id":"BAD-1","authority_ids":["MUST-1"],"affected_surfaces":[{"kind":"file","name":"a.go"}],"violated_invariant":"inv","observed":"bad","expected":"good","counterexample":"a","regression_oracle":"go test","dependencies":[],"confidence":1},{"id":"BAD-2","authority_ids":["MUST-1"],"affected_surfaces":[{"kind":"file","name":"b.go"}],"violated_invariant":"inv","observed":"bad","expected":"good","counterexample":"b","regression_oracle":"go test","dependencies":[{"finding_id":"BAD-1","reason":"requires fix"}],"confidence":0.7}],"dimensions":[{"dimension":"security","screened":true},{"dimension":"correctness","screened":true}]}`)
	rules := FindingValidation{KnownAuthorityIDs: map[string]struct{}{"MUST-1": {}}, AssignedAuthorityIDs: map[string]struct{}{"MUST-1": {}}, RequiredDimensions: []string{"correctness", "security"}}
	response, err := DecodeReviewResponse(data, rules)
	if err != nil {
		t.Fatal(err)
	}
	if len(response.Findings) != 3 {
		t.Fatalf("findings=%d", len(response.Findings))
	}
	bad := []byte(`{"findings":[],"dimensions":[{"dimension":"correctness","screened":true},{"dimension":"security","screened":false}]}`)
	if _, err := DecodeReviewResponse(bad, rules); err == nil {
		t.Fatal("short-circuit review accepted")
	}
}

func TestFindingDecoderRejectsNarrativeUnknownAuthorityAndIncomplete(t *testing.T) {
	rules := FindingValidation{KnownAuthorityIDs: map[string]struct{}{"MUST-1": {}}, AssignedAuthorityIDs: map[string]struct{}{"MUST-1": {}}, RequiredDimensions: []string{"correctness"}}
	cases := [][]byte{
		[]byte(`{"explanation":"looks bad"}`),
		[]byte(`{"findings":[],"dimensions":[{"dimension":"correctness","screened":false}]}`),
		[]byte(`{"findings":[{"id":"B","authority_ids":["MODEL-1"],"affected_surfaces":[{"kind":"file","name":"a"}],"violated_invariant":"i","observed":"o","expected":"e","counterexample":"c","regression_oracle":"r","dependencies":[],"confidence":1}],"dimensions":[{"dimension":"correctness","screened":true}]}`),
		[]byte(`{"findings":[{"id":"B","authority_ids":["MUST-1"],"affected_surfaces":[{"kind":"file","name":"a"}],"violated_invariant":"","observed":"o","expected":"e","counterexample":"c","regression_oracle":"r","dependencies":[],"confidence":1}],"dimensions":[{"dimension":"correctness","screened":true}]}`),
	}
	for i, data := range cases {
		if _, err := DecodeReviewResponse(data, rules); err == nil {
			t.Fatalf("case %d accepted", i)
		}
	}
}

func TestCanonicalReviewerFindingRequiresRoutingProposalsAndClosureOracle(t *testing.T) {
	rules := FindingValidation{KnownAuthorityIDs: map[string]struct{}{"MUST-1": {}}, RequiredDimensions: []string{"correctness"}, RequireSurfaceProposals: true}
	valid := []byte(`{"findings":[{"id":"BAD-1","authority_ids":["MUST-1"],"affected_surfaces":[],"proposed_reads":[{"kind":"file","name":"a.go"}],"proposed_writes":[{"kind":"file","name":"a.go"}],"atomic_invariants":["MUST-1"],"violated_invariant":"must hold","observed":"bad","expected":"good","counterexample":"x","regression_oracle":"go test","closure_oracle":"go test ./...","dependencies":[],"confidence":1}],"dimensions":[{"dimension":"correctness","screened":true}]}`)
	if _, err := DecodeReviewResponse(valid, rules); err != nil {
		t.Fatal(err)
	}
	missing := bytes.Replace(valid, []byte(`,"closure_oracle":"go test ./..."`), nil, 1)
	if _, err := DecodeReviewResponse(missing, rules); !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing closure oracle=%v", err)
	}
}

func TestPatchProposalAndBudgetFailClosed(t *testing.T) {
	writes, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "a.go"}, Surface{Kind: SurfaceSymbol, Name: "A"})
	proposal := PatchProposal{BaseHash: hashA, FindingIDs: []string{"BAD-1"}, PredictedWrites: writes, Patch: "--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new"}
	if err := proposal.Validate(ProposalRules{ExpectedBaseHash: hashA, AssignedFindingIDs: map[string]struct{}{"BAD-1": {}}, MaxPatchBytes: 1000}); err != nil {
		t.Fatal(err)
	}
	stale := proposal
	stale.BaseHash = hashB
	if err := stale.Validate(ProposalRules{ExpectedBaseHash: hashA, AssignedFindingIDs: map[string]struct{}{"BAD-1": {}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stale=%v", err)
	}
	whole := proposal
	whole.Patch = "replacement inventory"
	if err := whole.Validate(ProposalRules{ExpectedBaseHash: hashA, AssignedFindingIDs: map[string]struct{}{"BAD-1": {}}}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("whole=%v", err)
	}
	err := EvaluateBudget(PatchBudget{Revision: "budget-1", MaxFiles: 1, MaxSymbols: 1, MaxChangedLines: 3}, PatchEffects{Writes: writes, ChangedLines: 4})
	var insufficient ScopeInsufficient
	if !errors.As(err, &insufficient) || insufficient.Reason != "changed-line limit" {
		t.Fatalf("budget error=%v", err)
	}
	if _, err := WidenBudget(PatchBudget{Revision: "r1", MaxFiles: 1}, "r1", PatchBudget{MaxFiles: 2}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("same revision=%v", err)
	}
	widened, err := WidenBudget(PatchBudget{Revision: "r1", MaxFiles: 1}, "r2", PatchBudget{MaxFiles: 2})
	if err != nil || widened.Revision != "r2" {
		t.Fatalf("widened=%+v err=%v", widened, err)
	}
}

func TestPatchContractAndAuthoritativeOraclesFailClosed(t *testing.T) {
	writes := fileSet("a.go")
	contract := PatchContract{EpochRootHash: hashA, GroupID: "group-1", BaseHash: hashB, AuthorityManifestHash: hashA, OracleManifestHash: hashB, FindingIDs: []string{"BAD-1"}, ScheduledWrites: writes, BudgetRevision: "budget-1"}
	if err := contract.Validate(); err != nil {
		t.Fatal(err)
	}
	stale := contract
	stale.AuthorityManifestHash = "bad"
	if err := stale.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stale contract=%v", err)
	}
	oracles, _ := NewSurfaceSet(Surface{Kind: SurfaceOracle, Name: "oracle-1"})
	if err := CheckOracleMutation(oracles, oracles); err == nil || !strings.Contains(err.Error(), "ORACLE_MUTATION_ATTEMPT") {
		t.Fatalf("oracle mutation=%v", err)
	}
	if err := CheckOracleMutation(writes, oracles); err != nil {
		t.Fatalf("unrelated write=%v", err)
	}
}

func TestPatchDecoderAndScopeGateUseObservedWrites(t *testing.T) {
	rules := ProposalRules{ExpectedBaseHash: hashA, AssignedFindingIDs: map[string]struct{}{"BAD-1": {}}, MaxPatchBytes: 1000}
	data := []byte(`{"base_hash":"` + hashA + `","finding_ids":["BAD-1"],"predicted_reads":[],"predicted_writes":[{"kind":"file","name":"a.go"}],"patch":"--- a/a.go\n+++ b/a.go\n@@ -1 +1 @@\n-old\n+new","tests_added_or_modified":[],"assumptions":[]}`)
	proposal, err := DecodePatchProposal(data, rules)
	if err != nil {
		t.Fatal(err)
	}
	allowed, _ := NewSurfaceSet(Surface{Kind: SurfacePackage, Name: "root"}, Surface{Kind: SurfaceFile, Name: "b.go", Parent: "package:root"})
	observed, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "b.go", Parent: "package:root"})
	err = CheckPatchScope(hashA, proposal.BaseHash, observed, proposal.PredictedWrites, allowed)
	var refusal ScopeRefusal
	if !errors.As(err, &refusal) || refusal.Kind != ScopeTopology {
		t.Fatalf("topology refusal=%v", err)
	}
	predicted, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: "b.go", Parent: "package:root"})
	if err := CheckPatchScope(hashA, hashA, observed, predicted, allowed); err != nil {
		t.Fatalf("valid scope=%v", err)
	}
	forbidden := fileSet("elsewhere.go")
	if err := CheckPatchScope(hashA, hashA, observed, predicted, forbidden); !errors.As(err, &refusal) || refusal.Kind != ScopeForbidden {
		t.Fatalf("forbidden=%v", err)
	}
	if _, err := DecodePatchProposal(append(data, []byte(` {}`)...), rules); err == nil {
		t.Fatal("trailing patch narrative accepted")
	}
}

func TestPatchScopeDistinguishesForbiddenWritesFromTopologyMisprediction(t *testing.T) {
	a := Surface{Kind: SurfaceFile, Name: "a.go"}
	b := Surface{Kind: SurfaceFile, Name: "b.go"}
	scheduled, _ := NewSurfaceSet(a, b)
	predicted, _ := NewSurfaceSet(a)
	observedB, _ := NewSurfaceSet(b)
	if err := CheckPatchScope(hashA, hashA, observedB, predicted, scheduled); !errors.As(err, new(ScopeRefusal)) {
		t.Fatalf("topology mismatch=%v", err)
	} else if err.(ScopeRefusal).Kind != ScopeTopology {
		t.Fatalf("topology mismatch kind=%v", err)
	}
	outside := fileSet("outside.go")
	if err := CheckPatchScope(hashA, hashA, outside, outside, scheduled); !errors.As(err, new(ScopeRefusal)) {
		t.Fatalf("forbidden write=%v", err)
	} else if err.(ScopeRefusal).Kind != ScopeForbidden {
		t.Fatalf("forbidden kind=%v", err)
	}
}
