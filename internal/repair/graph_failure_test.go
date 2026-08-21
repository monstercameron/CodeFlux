package repair

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func fileSet(name string) SurfaceSet {
	set, _ := NewSurfaceSet(Surface{Kind: SurfaceFile, Name: name})
	return set
}

func TestGraphCompilerCollapsesConflictsAndPreservesIndependentComponents(t *testing.T) {
	nodes := []FindingWork{
		{ID: "B", Reads: fileSet("a.go"), Writes: fileSet("b.go")}, {ID: "A", Writes: fileSet("a.go")},
		{ID: "D", Writes: fileSet("d.go"), Invariants: []string{"shared"}}, {ID: "E", Writes: fileSet("e.go"), Invariants: []string{"shared"}},
		{ID: "G", Writes: fileSet("g.go")},
	}
	graph, err := BuildDependencyGraph(nodes, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := CompileRepairPlan(graph)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups) != 4 {
		t.Fatalf("groups=%+v", plan.Groups)
	}
	var ab, de PatchGroup
	for _, g := range plan.Groups {
		if slices.Equal(g.FindingIDs, []string{"A"}) {
			ab = g
		}
		if slices.Equal(g.FindingIDs, []string{"D", "E"}) {
			de = g
		}
	}
	if ab.ID == "" || de.ID == "" {
		t.Fatalf("expected A and DE groups: %+v", plan.Groups)
	}
	var b PatchGroup
	for _, g := range plan.Groups {
		if slices.Equal(g.FindingIDs, []string{"B"}) {
			b = g
		}
	}
	if !slices.Contains(b.DependsOn, ab.ID) {
		t.Fatalf("B dependencies=%v want A group %s", b.DependsOn, ab.ID)
	}
	permuted := []FindingWork{nodes[4], nodes[2], nodes[0], nodes[3], nodes[1]}
	graph2, _ := BuildDependencyGraph(permuted, nil)
	plan2, _ := CompileRepairPlan(graph2)
	for i := range plan.Groups {
		if plan.Groups[i].ID != plan2.Groups[i].ID || !slices.Equal(plan.Groups[i].FindingIDs, plan2.Groups[i].FindingIDs) {
			t.Fatalf("input order changed plan\n%+v\n%+v", plan.Groups, plan2.Groups)
		}
	}
}

func TestHardWriteWriteCycleCollapsesButDirectedChainSchedulesByCriticalPath(t *testing.T) {
	conflict := fileSet("same.go")
	graph, err := BuildDependencyGraph([]FindingWork{{ID: "X", Writes: conflict}, {ID: "Y", Writes: conflict}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	plan, _ := CompileRepairPlan(graph)
	if len(plan.Groups) != 1 || !slices.Equal(plan.Groups[0].FindingIDs, []string{"X", "Y"}) {
		t.Fatalf("conflict groups=%+v", plan.Groups)
	}
	ids := []string{"A", "B", "C", "D", "E", "F", "G"}
	nodes := make([]FindingWork, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, FindingWork{ID: id, Provider: "p", EstimatedInputTokens: 1, EstimatedCostMicros: 1})
	}
	edges := []SemanticEdge{{"A", "B", DependencyHard}, {"B", "C", DependencyHard}, {"E", "F", DependencyHard}}
	chain, _ := BuildDependencyGraph(nodes, edges)
	compiled, _ := CompileRepairPlan(chain)
	ready := ReadyGroups(compiled, map[string]bool{}, map[string]bool{}, ScheduleCaps{Concurrency: 4, ProviderConcurrency: map[string]int{"p": 4}, AvailableTokens: 4, AvailableCostMicros: 4})
	got := []string{}
	for _, g := range ready {
		got = append(got, g.FindingIDs[0])
	}
	slices.Sort(got)
	if !slices.Equal(got, []string{"A", "D", "E", "G"}) {
		t.Fatalf("initial ready=%v", got)
	}
	completed := map[string]bool{}
	for _, g := range compiled.Groups {
		if g.FindingIDs[0] == "A" {
			completed[g.ID] = true
		}
	}
	ready = ReadyGroups(compiled, completed, map[string]bool{}, ScheduleCaps{Concurrency: 10, ProviderConcurrency: map[string]int{"p": 10}, AvailableTokens: 10, AvailableCostMicros: 10})
	got = nil
	for _, g := range ready {
		got = append(got, g.FindingIDs[0])
	}
	if !slices.Contains(got, "B") {
		t.Fatalf("B not promptly released: %v", got)
	}
}

func TestUncertainTopologySerializesWithoutMerging(t *testing.T) {
	nodes := []FindingWork{{ID: "A"}, {ID: "B"}, {ID: "C"}}
	graph, err := BuildDependencyGraph(nodes, []SemanticEdge{{From: "A", To: "B", Strength: DependencySoft}})
	if err != nil {
		t.Fatal(err)
	}
	plan, err := CompileRepairPlan(graph)
	if err != nil {
		t.Fatal(err)
	}
	if len(plan.Groups) != 3 {
		t.Fatalf("uncertain overlap merged groups: %+v", plan.Groups)
	}
	var aID string
	for _, group := range plan.Groups {
		if slices.Equal(group.FindingIDs, []string{"A"}) {
			aID = group.ID
		}
	}
	for _, group := range plan.Groups {
		if slices.Equal(group.FindingIDs, []string{"B"}) && !slices.Contains(group.DependsOn, aID) {
			t.Fatalf("uncertain B group was not serialized after A: %+v", group)
		}
	}
}

func TestAuthorityManifestDetectsAuthorityAndFrontierStaleness(t *testing.T) {
	manifest, err := NewAuthorityManifest(hashA, hashA, hashA, hashA, hashA, hashB)
	if err != nil || manifest.Hash == "" {
		t.Fatalf("manifest=%+v err=%v", manifest, err)
	}
	if err := manifest.ValidateCurrent(hashB, manifest.Hash); err != nil {
		t.Fatal(err)
	}
	if err := manifest.ValidateCurrent(hashA, manifest.Hash); err == nil || !strings.Contains(err.Error(), "STALE_FRONTIER") {
		t.Fatalf("frontier drift=%v", err)
	}
	if err := manifest.ValidateCurrent(hashB, hashA); err == nil || !strings.Contains(err.Error(), "STALE_AUTHORITY") {
		t.Fatalf("authority drift=%v", err)
	}
	tampered := manifest
	tampered.GoodHash = hashB
	if err := tampered.ValidateCurrent(hashB, tampered.Hash); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "integrity") {
		t.Fatalf("tampered manifest=%v", err)
	}
}

func TestSchedulerHonorsEveryCap(t *testing.T) {
	graph, _ := BuildDependencyGraph([]FindingWork{{ID: "A", Provider: "p", EstimatedInputTokens: 3, EstimatedCostMicros: 4}, {ID: "B", Provider: "p", EstimatedInputTokens: 3, EstimatedCostMicros: 4}, {ID: "C", Provider: "q", EstimatedInputTokens: 10, EstimatedCostMicros: 1}}, nil)
	plan, _ := CompileRepairPlan(graph)
	ready := ReadyGroups(plan, map[string]bool{}, map[string]bool{}, ScheduleCaps{Concurrency: 3, ProviderConcurrency: map[string]int{"p": 1, "q": 1}, AvailableTokens: 6, AvailableCostMicros: 8})
	if len(ready) != 1 || ready[0].Provider != "p" {
		t.Fatalf("caps selected=%+v", ready)
	}
}

func TestPredecessorProjectionIsCanonicalAndRejectsStaleBase(t *testing.T) {
	delta := DerivedPatchDelta{BeforeHash: hashA, AfterHash: hashB, FindingsResolved: []string{"B2", "B1"}, SymbolsChanged: []string{"Z", "A"}, APIsChanged: []string{"API"}, GOODAffected: []string{"G1"}}
	first, err := ProjectPredecessor("p1", hashA, delta)
	if err != nil {
		t.Fatal(err)
	}
	delta.FindingsResolved = []string{"B1", "B2"}
	delta.SymbolsChanged = []string{"A", "Z"}
	second, _ := ProjectPredecessor("p1", hashA, delta)
	if !first.EqualFacts(second) {
		t.Fatalf("noncanonical predecessor: %+v %+v", first, second)
	}
	if _, err := ProjectPredecessor("p1", hashB, delta); !errors.Is(err, ErrInvalid) {
		t.Fatalf("stale=%v", err)
	}
}

func TestFailureClassificationPolicyRetryAndRouting(t *testing.T) {
	cases := []struct {
		signal FailureSignal
		kind   FailureKind
		target RetryTarget
	}{
		{FailureSignal{ParseOrApplyFailed: true}, FailurePatchInvalid, RetryPatcher},
		{FailureSignal{ScopeViolation: true}, FailurePatchScopeViolation, RetryPatcher},
		{FailureSignal{StaleBase: true}, FailurePatchStale, RetryPatcher},
		{FailureSignal{OracleIncomplete: true}, FailurePatchIncomplete, RetryPatcher},
		{FailureSignal{GoodRegression: true}, FailurePatchRegression, RetryPatcher},
		{FailureSignal{PatchConflict: true}, FailurePatchConflict, RetryGroupCompiler},
		{FailureSignal{ContextMissing: true}, FailureContextMissing, RetryContextProjector},
		{FailureSignal{ScopeInsufficient: true}, FailureScopeInsufficient, RetryPlanner},
		{FailureSignal{RequirementConflict: true}, FailureRequirementConflict, RetryPlanner},
		{FailureSignal{ReviewGroundingFailure: true}, FailureReviewGrounding, RetryReviewer},
		{FailureSignal{UnresolvedSurface: true}, FailureUnresolvedSurface, RetryGroupCompiler},
		{FailureSignal{TopologyMisprediction: true}, FailureTopologyMisprediction, RetryGroupCompiler},
		{FailureSignal{DependencyInvalidated: true}, FailureDependencyInvalidated, RetryGroupCompiler},
		{FailureSignal{OracleMutationAttempt: true}, FailureOracleMutationAttempt, RetryPatcher},
		{FailureSignal{StaleAuthority: true}, FailureStaleAuthority, RetryPlanner},
		{FailureSignal{StaleFrontier: true}, FailureStaleFrontier, RetryPlanner},
		{FailureSignal{L9NewFinding: true}, FailureL9NewFinding, RetryPlanner},
		{FailureSignal{LeaseLost: true}, FailureLeaseLost, RetryScheduler},
	}
	for _, tc := range cases {
		kind, err := ClassifyFailure(tc.signal)
		if err != nil || kind != tc.kind {
			t.Fatalf("classify=%s %v", kind, err)
		}
		policy, _ := PolicyFor(kind)
		if policy.Target != tc.target {
			t.Fatalf("%s target=%s", kind, policy.Target)
		}
	}
	if _, err := ClassifyFailure(FailureSignal{}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown=%v", err)
	}
	if _, err := ClassifyFailure(FailureSignal{StaleBase: true, PatchConflict: true}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("ambiguous=%v", err)
	}
	retry, err := ProjectRetry(RetryProjectionInput{Kind: FailurePatchRegression, BADIDs: []string{"B2", "B1"}, PreviousPatch: "@@ delta", Rejection: "GOOD failed", AuthorityIDs: []string{"M1"}, ContextIDs: []string{"C1"}, AuthorityHash: hashA, ContextHash: hashA, LatestBaseHash: hashB, FailedGOOD: "G1 failed: exact output"})
	if err != nil || retry.Evidence == "" || retry.BaseHash != hashB {
		t.Fatalf("retry=%+v %v", retry, err)
	}
	estimates := []ModelEstimate{{Model: ModelCheapCoding, ExpectedAttempts: 1, CostPerAttemptMicros: 1, AcceptanceProbability: 1, Supports: []FailureKind{FailurePatchRegression}}, {Model: ModelStrongCoding, ExpectedAttempts: 1, CostPerAttemptMicros: 10, AcceptanceProbability: .8, Supports: []FailureKind{FailurePatchRegression}}, {Model: ModelHighestReasoning, ExpectedAttempts: 1, CostPerAttemptMicros: 100, AcceptanceProbability: 1, Supports: []FailureKind{FailurePatchRegression}}}
	decision, err := RouteModel(FailurePatchRegression, estimates)
	if err != nil || decision.Model != ModelStrongCoding {
		t.Fatalf("semantic route=%+v %v", decision, err)
	}
	decision, err = RouteModel(FailurePatchInvalid, []ModelEstimate{{Model: ModelCheapCoding, ExpectedAttempts: 4, CostPerAttemptMicros: 3, AcceptanceProbability: .5, Supports: []FailureKind{FailurePatchInvalid}}, {Model: ModelStrongCoding, ExpectedAttempts: 1, CostPerAttemptMicros: 8, AcceptanceProbability: 1, Supports: []FailureKind{FailurePatchInvalid}}})
	if err != nil || decision.Model != ModelStrongCoding {
		t.Fatalf("expected total-cost route=%+v %v", decision, err)
	}
	authority, err := RouteModel(FailureRequirementConflict, []ModelEstimate{{Model: ModelStrongCoding, ExpectedAttempts: 1, CostPerAttemptMicros: 1, AcceptanceProbability: 1, Supports: []FailureKind{FailureRequirementConflict}}, {Model: ModelHighestReasoning, ExpectedAttempts: 1, CostPerAttemptMicros: 100, AcceptanceProbability: .8, Supports: []FailureKind{FailureRequirementConflict}}})
	if err != nil || authority.Model != ModelHighestReasoning {
		t.Fatalf("authority conflict did not reach highest reasoning: %+v %v", authority, err)
	}
	if _, err := RouteModel(FailureRequirementConflict, nil); !errors.Is(err, ErrInvalid) {
		t.Fatalf("no-eligible route=%v", err)
	}
}
