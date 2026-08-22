package pipeline

import (
	"errors"
	"strings"
	"testing"
)

// TestPIPE023_ResourceWithReleasePathIsAccepted is the happy path: a
// resource named with a real release path is accepted and read back
// unchanged through the named accessor PIPE-030 is asked to consume.
func TestPIPE023_ResourceWithReleasePathIsAccepted(t *testing.T) {
	declaration, err := DeclareResourcesAndEffects([]DeclaredResource{
		{Name: "configFile", Kind: ResourceKindFileHandle,
			ReleasePath: "deferred Close in loadConfig"},
	})
	if err != nil {
		t.Fatalf("unexpected refusal: %v", err)
	}
	got := declaration.DeclaredResources()
	if len(got) != 1 {
		t.Fatalf("got %d resources, want 1", len(got))
	}
	if got[0].Name != "configFile" || got[0].ReleasePath != "deferred Close in loadConfig" {
		t.Fatalf("resource round-tripped as %#v", got[0])
	}
}

// TestPIPE023_ResourceWithoutReleasePathIsRefused is the ticket's own
// design note made a test: a declared resource with no release path is the
// defect this stage exists to catch, so it must be a refusal, not a
// warning that lets a declaration through with the gap silently recorded.
func TestPIPE023_ResourceWithoutReleasePathIsRefused(t *testing.T) {
	_, err := DeclareResourcesAndEffects([]DeclaredResource{
		{Name: "watcherGoroutine", Kind: ResourceKindGoroutine, ReleasePath: ""},
	})
	if err == nil {
		t.Fatal("a resource with no release path was accepted")
	}
	var refusal *ResourceDeclaredWithoutReleasePathError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is %T, want *ResourceDeclaredWithoutReleasePathError", err)
	}
	if refusal.Name != "watcherGoroutine" {
		t.Fatalf("refusal names %q, want the resource watcherGoroutine", refusal.Name)
	}
	if !strings.Contains(err.Error(), "watcherGoroutine") {
		t.Errorf("error message does not name the resource: %v", err)
	}

	// A release path that is only whitespace is not a release path either.
	_, err = DeclareResourcesAndEffects([]DeclaredResource{
		{Name: "listener", Kind: ResourceKindNetworkConnection, ReleasePath: "   "},
	})
	if !errors.As(err, &refusal) {
		t.Fatalf("a whitespace-only release path was accepted: %v", err)
	}
}

// TestPIPE023_ResourceWithUnrecognisedKindIsRefused proves the closed set
// of kinds actually gates: a kind outside ResourceKind.Valid is refused
// with its own typed error naming the resource, distinct from the missing
// release path refusal so a reader knows which fact to repair.
func TestPIPE023_ResourceWithUnrecognisedKindIsRefused(t *testing.T) {
	_, err := DeclareResourcesAndEffects([]DeclaredResource{
		{Name: "mystery", Kind: ResourceKind("timer"), ReleasePath: "stop() in Close"},
	})
	if err == nil {
		t.Fatal("a resource of an unrecognised kind was accepted")
	}
	var refusal *UnrecognisedResourceKindError
	if !errors.As(err, &refusal) {
		t.Fatalf("refusal is %T, want *UnrecognisedResourceKindError", err)
	}
	if refusal.Name != "mystery" {
		t.Fatalf("refusal names %q, want mystery", refusal.Name)
	}
}

// TestPIPE023_EveryResourceKindRoundTrips covers the vocabulary AGENTS.md
// requires: file handles, goroutines, database transactions, network
// connections, and subprocesses must each be nameable, not only a file
// handle. Every one of the closed set is valid and survives declaration
// and read-back unchanged.
func TestPIPE023_EveryResourceKindRoundTrips(t *testing.T) {
	kinds := []ResourceKind{
		ResourceKindFileHandle,
		ResourceKindGoroutine,
		ResourceKindDatabaseTransaction,
		ResourceKindNetworkConnection,
		ResourceKindSubprocess,
	}
	for _, kind := range kinds {
		kind := kind
		t.Run(string(kind), func(t *testing.T) {
			if !kind.Valid() {
				t.Fatalf("%q is not reported valid", kind)
			}
			declaration, err := DeclareResourcesAndEffects([]DeclaredResource{
				{Name: "r", Kind: kind, ReleasePath: "release path for " + string(kind)},
			})
			if err != nil {
				t.Fatalf("%q was refused: %v", kind, err)
			}
			got := declaration.DeclaredResources()
			if len(got) != 1 || got[0].Kind != kind {
				t.Fatalf("kind %q round-tripped as %#v", kind, got)
			}
		})
	}
	if ResourceKind("timer").Valid() {
		t.Fatal("a kind outside the closed set reports valid")
	}
}

// TestPIPE023_ZeroResourcesIsHonestlyRecordedNotMissing is the ticket's own
// distinction: a unit whose contracts acquire nothing has an honest
// zero-resource declaration, which DeclareResourcesAndEffects must accept
// rather than refuse as though a declaration were never made — the same
// distinction NewDependencyBudget draws for an empty budget.
func TestPIPE023_ZeroResourcesIsHonestlyRecordedNotMissing(t *testing.T) {
	declaration, err := DeclareResourcesAndEffects(nil)
	if err != nil {
		t.Fatalf("an empty declaration was refused: %v", err)
	}
	got := declaration.DeclaredResources()
	if got == nil {
		t.Fatal("DeclaredResources returned nil, not an honest empty slice")
	}
	if len(got) != 0 {
		t.Fatalf("got %d resources for a nil declaration, want 0", len(got))
	}

	declaration, err = DeclareResourcesAndEffects([]DeclaredResource{})
	if err != nil {
		t.Fatalf("an explicitly empty declaration was refused: %v", err)
	}
	if len(declaration.DeclaredResources()) != 0 {
		t.Fatal("an explicitly empty declaration recorded resources")
	}
}

// TestPIPE023_StageIsWiredEverywhereAStageHasToBe mirrors
// pipe085_stage_position_test.go's own proof for StageDifficultyRating:
// Flow, Checks, Requirements, ResourceClasses, and the capture index all
// agree StageResourceAndEffectDeclaration exists exactly once.
func TestPIPE023_StageIsWiredEverywhereAStageHasToBe(t *testing.T) {
	stage, found := StageByName("resource-and-effect-declaration")
	if !found {
		t.Fatal("no stage named resource-and-effect-declaration is in Flow")
	}
	if stage.Number != StageResourceAndEffectDeclaration {
		t.Fatalf("resource-and-effect-declaration is stage %d, want %d",
			stage.Number, StageResourceAndEffectDeclaration)
	}
	if stage.Gate == "" {
		t.Fatal("resource-and-effect-declaration states no gate")
	}

	if _, bound := CheckFor(StageResourceAndEffectDeclaration); !bound {
		t.Fatal("resource-and-effect-declaration has no entry in Checks")
	}
	if _, bound := RequirementFor(StageResourceAndEffectDeclaration); !bound {
		t.Fatal("resource-and-effect-declaration has no entry in Requirements")
	}
	if _, bound := ResourceClassFor(StageResourceAndEffectDeclaration); !bound {
		t.Fatal("resource-and-effect-declaration has no entry in ResourceClasses")
	}
	if _, bound := CaptureClassFor(StageResourceAndEffectDeclaration); !bound {
		t.Fatal("resource-and-effect-declaration has no entry in the capture index")
	}
	if _, found := DescriptorFor(StageResourceAndEffectDeclaration); !found {
		t.Fatal("resource-and-effect-declaration has no entry in Descriptors")
	}
}

// TestPIPE023_SitsAfterContractsInsidePhaseSpecification pins the position
// the ticket implies — a resource declaration follows the contracts it
// names resources from — the same way TestPIPE085_SitsAfterContractsIn...
// pins difficulty-rating's position: through Requirements (a real
// dependency edge) and Phase (which movement of the flow's cost this
// stage's spend is attributed to), the two tables whose meaning survives
// the append-only numbering.
func TestPIPE023_SitsAfterContractsInsidePhaseSpecification(t *testing.T) {
	requirement, found := RequirementFor(StageResourceAndEffectDeclaration)
	if !found {
		t.Fatal("resource-and-effect-declaration has no Requirements entry")
	}
	if len(requirement.Requires) != 1 || requirement.Requires[0] != StageContracts {
		t.Fatalf("resource-and-effect-declaration requires %v, want exactly [StageContracts]",
			requirement.Requires)
	}

	phase, found := PhaseOf(StageResourceAndEffectDeclaration)
	if !found {
		t.Fatal("resource-and-effect-declaration has no phase")
	}
	if phase != PhaseSpecification {
		t.Fatalf("resource-and-effect-declaration files under phase %q, want %q",
			phase, PhaseSpecification)
	}
}

// TestPIPE023_GateNamesTheReleasePath pins the wording the evidence-bundle
// stage reads verbatim, matching docs/plan.md §33's own stage 9 gate text.
func TestPIPE023_GateNamesTheReleasePath(t *testing.T) {
	stage, found := StageByName("resource-and-effect-declaration")
	if !found {
		t.Fatal("no stage named resource-and-effect-declaration is in Flow")
	}
	for _, want := range []string{"resource", "path", "released"} {
		if !strings.Contains(stage.Gate, want) {
			t.Errorf("resource-and-effect-declaration's gate does not mention %q: %q",
				want, stage.Gate)
		}
	}
}
