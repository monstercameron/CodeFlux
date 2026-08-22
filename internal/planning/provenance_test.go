package planning

import (
	"errors"
	"strings"
	"testing"
)

func provenanceCtx() ProvenanceContext { return ProvenanceContext{TaskID: "task-alpha"} }

func TestR38PROV001_HonestBindingsCompileIdenticallyToDirectCompile(t *testing.T) {
	graph := compilablePlanningGraph()
	options := compileOptions()
	ctx := provenanceCtx()
	bindings, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	if len(bindings) == 0 {
		t.Fatal("no bindings were derived from a graph with obligations, a derivation, and required tests")
	}
	viaProvenance, err := CompileWithProvenance(graph, options, ctx, bindings)
	if err != nil {
		t.Fatalf("compile with provenance: %v", err)
	}
	direct, err := Compile(graph, options)
	if err != nil {
		t.Fatalf("direct compile: %v", err)
	}
	if viaProvenance.PlanSHA256 != direct.PlanSHA256 {
		t.Fatalf("provenance-gated compile diverged from direct compile: %s vs %s", viaProvenance.PlanSHA256, direct.PlanSHA256)
	}
}

func TestR38PROV001_BuiltBindingsCoverEveryArtifactFamily(t *testing.T) {
	graph := compilablePlanningGraph()
	bindings, err := BuildProvenanceBindingsFromGraph(graph, provenanceCtx())
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	seenKinds := map[ProvenanceArtifactKind]bool{}
	for _, binding := range bindings {
		seenKinds[binding.Kind] = true
	}
	if !seenKinds[ProvenanceObligation] {
		t.Fatal("no obligation binding derived from a graph with active obligations")
	}
	if !seenKinds[ProvenanceDerivation] {
		t.Fatal("no derivation binding derived from a graph whose verification node carries a CoordinatorDerivation")
	}
}

// TestR38PROV001_EachMissingComponentIsRefusedByItsOwnTypedError is the
// direct Verify from the ticket: omitting each of the five required
// provenance components independently must be refused with a typed error
// naming exactly that missing component.
func TestR38PROV001_EachMissingComponentIsRefusedByItsOwnTypedError(t *testing.T) {
	graph := compilablePlanningGraph()
	ctx := provenanceCtx()
	base, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	cases := []struct {
		name    string
		zero    func(*ProvenanceIdentity)
		wantErr ProvenanceRejectionReason
	}{
		{"task id", func(id *ProvenanceIdentity) { id.TaskID = "" }, ProvenanceMissingTaskID},
		{"requirement revision", func(id *ProvenanceIdentity) { id.RequirementRevision = 0 }, ProvenanceMissingRequirementRevision},
		{"graph id", func(id *ProvenanceIdentity) { id.GraphID = "" }, ProvenanceMissingGraphID},
		{"graph revision", func(id *ProvenanceIdentity) { id.GraphRevision = 0 }, ProvenanceMissingGraphRevision},
		{"graph hash", func(id *ProvenanceIdentity) { id.GraphHash = "" }, ProvenanceMissingGraphHash},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			bindings := append([]DerivedArtifactProvenance(nil), base...)
			testCase.zero(&bindings[0].Identity)
			err := ValidateProvenanceBeforeCompile(graph, ctx, bindings)
			var rejected *ProvenanceRejectedError
			if !errors.As(err, &rejected) {
				t.Fatalf("%s: expected a *ProvenanceRejectedError, got %v", testCase.name, err)
			}
			if rejected.Component != testCase.wantErr {
				t.Fatalf("%s: component = %q, want %q", testCase.name, rejected.Component, testCase.wantErr)
			}
		})
	}
	t.Run("source node ids", func(t *testing.T) {
		bindings := append([]DerivedArtifactProvenance(nil), base...)
		bindings[0].SourceNodeIDs = nil
		err := ValidateProvenanceBeforeCompile(graph, ctx, bindings)
		var rejected *ProvenanceRejectedError
		if !errors.As(err, &rejected) || rejected.Component != ProvenanceMissingSourceNodeIDs {
			t.Fatalf("source node ids: got %v", err)
		}
	})
}

// TestR38PROV001_ForeignOrStaleIdentityRejectedBeforeCompilation is the
// ticket's other direct Verify: a binding carrying a different task ID, a
// stale requirement revision, a mismatched graph hash, or an unknown source
// node ID is rejected before compilation.
func TestR38PROV001_ForeignOrStaleIdentityRejectedBeforeCompilation(t *testing.T) {
	graph := compilablePlanningGraph()
	ctx := provenanceCtx()
	base, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	cases := []struct {
		name    string
		mutate  func([]DerivedArtifactProvenance)
		wantErr ProvenanceRejectionReason
	}{
		{"foreign task id", func(b []DerivedArtifactProvenance) { b[0].Identity.TaskID = "task-beta" }, ProvenanceForeignTaskID},
		{"stale requirement revision", func(b []DerivedArtifactProvenance) { b[0].Identity.RequirementRevision = 999 }, ProvenanceStaleRequirementRevision},
		{"foreign graph id", func(b []DerivedArtifactProvenance) { b[0].Identity.GraphID = "plan-other" }, ProvenanceForeignGraphID},
		{"stale graph revision", func(b []DerivedArtifactProvenance) { b[0].Identity.GraphRevision = 999 }, ProvenanceStaleGraphRevision},
		{"mismatched graph hash", func(b []DerivedArtifactProvenance) {
			b[0].Identity.GraphHash = strings.Repeat("f", 64)
		}, ProvenanceMismatchedGraphHash},
		{"unknown source node id", func(b []DerivedArtifactProvenance) { b[0].SourceNodeIDs = []string{"n-does-not-exist"} }, ProvenanceUnknownSourceNodeID},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			bindings := append([]DerivedArtifactProvenance(nil), base...)
			testCase.mutate(bindings)
			err := ValidateProvenanceBeforeCompile(graph, ctx, bindings)
			var rejected *ProvenanceRejectedError
			if !errors.As(err, &rejected) {
				t.Fatalf("%s: expected a *ProvenanceRejectedError, got %v", testCase.name, err)
			}
			if rejected.Component != testCase.wantErr {
				t.Fatalf("%s: component = %q, want %q", testCase.name, rejected.Component, testCase.wantErr)
			}
		})
	}
}

// TestR38PROV001_CompilerIsNeverEnteredOnProvenanceRejection is the ticket's
// load-bearing "before": it structurally proves the real compiler function
// is never invoked when provenance is rejected, using an execution counter
// substituted for the package's compile entry point -- not merely that
// compilation would also have failed.
func TestR38PROV001_CompilerIsNeverEnteredOnProvenanceRejection(t *testing.T) {
	graph := compilablePlanningGraph()
	options := compileOptions()
	ctx := provenanceCtx()
	base, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}

	entries := 0
	realCompileFn := compileFn
	compileFn = func(g Graph, o CompileOptions) (CompiledPlan, error) {
		entries++
		return realCompileFn(g, o)
	}
	defer func() { compileFn = realCompileFn }()

	foreign := append([]DerivedArtifactProvenance(nil), base...)
	foreign[0].Identity.TaskID = "task-beta"
	if _, err := CompileWithProvenance(graph, options, ctx, foreign); err == nil {
		t.Fatal("foreign provenance was not rejected")
	}
	if entries != 0 {
		t.Fatalf("compiler was entered %d times on a provenance rejection; it must never be entered", entries)
	}

	if _, err := CompileWithProvenance(graph, options, ctx, base); err != nil {
		t.Fatalf("valid provenance failed to compile: %v", err)
	}
	if entries != 1 {
		t.Fatalf("compiler was entered %d times on valid provenance; want exactly 1", entries)
	}
}

func TestR38PROV001_NoBindingsSuppliedIsRefused(t *testing.T) {
	graph := compilablePlanningGraph()
	err := ValidateProvenanceBeforeCompile(graph, provenanceCtx(), nil)
	var rejected *ProvenanceRejectedError
	if !errors.As(err, &rejected) {
		t.Fatalf("expected a *ProvenanceRejectedError for zero bindings, got %v", err)
	}
}

func TestR38PROV001_MissingContextTaskIDIsRefused(t *testing.T) {
	graph := compilablePlanningGraph()
	bindings, err := BuildProvenanceBindingsFromGraph(graph, provenanceCtx())
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	err = ValidateProvenanceBeforeCompile(graph, ProvenanceContext{}, bindings)
	var rejected *ProvenanceRejectedError
	if !errors.As(err, &rejected) || rejected.Component != ProvenanceMissingTaskID {
		t.Fatalf("got %v", err)
	}
}

func TestR38PROV001_DuplicateBindingForSameArtifactIsRefused(t *testing.T) {
	graph := compilablePlanningGraph()
	ctx := provenanceCtx()
	bindings, err := BuildProvenanceBindingsFromGraph(graph, ctx)
	if err != nil {
		t.Fatalf("build bindings: %v", err)
	}
	bindings = append(bindings, bindings[0])
	if err := ValidateProvenanceBeforeCompile(graph, ctx, bindings); err == nil {
		t.Fatal("duplicate provenance binding for the same artifact was not rejected")
	}
}

// TestR38PROV001_DifferentGraphRevisionsProduceDifferentHashes proves the
// graph hash actually distinguishes revisions rather than being a constant
// or a function of GraphID alone -- otherwise "mismatched graph hash" could
// never fire for a same-ID, different-revision graph.
func TestR38PROV001_DifferentGraphRevisionsProduceDifferentHashes(t *testing.T) {
	first := compilablePlanningGraph()
	second := compilablePlanningGraph()
	second.Revision = 2
	firstHash, err := first.GraphProvenanceHash()
	if err != nil {
		t.Fatalf("hash first: %v", err)
	}
	secondHash, err := second.GraphProvenanceHash()
	if err != nil {
		t.Fatalf("hash second: %v", err)
	}
	if firstHash == secondHash {
		t.Fatal("distinct graph revisions produced the same provenance hash")
	}
}

func TestR38PROV001_SameGraphProducesByteIdenticalHashAcrossCalls(t *testing.T) {
	graph := compilablePlanningGraph()
	first, err := graph.GraphProvenanceHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	second, err := graph.GraphProvenanceHash()
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if first != second {
		t.Fatal("identical graph hashed differently across calls")
	}
}
