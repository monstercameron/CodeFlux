package planning

import (
	"reflect"
	"strings"
	"testing"
)

// TestR36SPINE014_AncestorReadableClaimsIsDeterministicAndExcludesOwnPhase
// proves AncestorReadableClaims(PhaseArchitecture) is both stable across
// repeated calls (order and contents) and correctly draws the ancestor
// boundary: it must carry claims graph.go's own phaseAllowsClaim table
// allows an EARLIER phase to originate, and must never carry
// ClaimArchitecture itself (a phase is not its own ancestor) or a later
// phase's claim (ClaimVerification, ClaimExecution).
func TestR36SPINE014_AncestorReadableClaimsIsDeterministicAndExcludesOwnPhase(t *testing.T) {
	first := AncestorReadableClaims(PhaseArchitecture)
	second := AncestorReadableClaims(PhaseArchitecture)
	if !reflect.DeepEqual(first, second) {
		t.Fatalf("AncestorReadableClaims is not deterministic: %v vs %v", first, second)
	}

	for _, want := range []ClaimKind{ClaimIntent, ClaimInterface, ClaimState} {
		if !containsClaim(first, want) {
			t.Fatalf("AncestorReadableClaims(PhaseArchitecture) = %v, missing ancestor claim %q", first, want)
		}
	}
	for _, unwanted := range []ClaimKind{ClaimArchitecture, ClaimVerification, ClaimExecution} {
		if containsClaim(first, unwanted) {
			t.Fatalf("AncestorReadableClaims(PhaseArchitecture) = %v, must not carry %q", first, unwanted)
		}
	}

	// PhaseDepth is phaseOrder's first phase: it has no ancestor phase at
	// all, so nothing is authorized for it.
	if claims := AncestorReadableClaims(PhaseDepth); len(claims) != 0 {
		t.Fatalf("AncestorReadableClaims(PhaseDepth) = %v, want none (depth has no ancestor phase)", claims)
	}
}

func containsClaim(claims []ClaimKind, want ClaimKind) bool {
	for _, claim := range claims {
		if claim == want {
			return true
		}
	}
	return false
}

// TestR36SPINE014_ColdStartProjectionOmitsUnauthorizedAncestor is this
// ticket's core discrimination proof: BuildColdStartProjection for
// PhaseArchitecture, rendered through the SAME RenderColdStartPrompt a
// real cold-start turn would call, must never let n-verification's
// content (ClaimVerification, which AncestorReadableClaims(PhaseArchitecture)
// never authorizes) reach the constructed prompt text -- checked by
// inspecting the rendered prompt itself, not a filter step that could be
// bypassed or forgotten, per the ticket's own TESTS clause.
func TestR36SPINE014_ColdStartProjectionOmitsUnauthorizedAncestor(t *testing.T) {
	graph, err := r36spine014ColdStartFixture()
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	projection, err := BuildColdStartProjection(graph, PhaseArchitecture, []string{"n-semantics"})
	if err != nil {
		t.Fatalf("BuildColdStartProjection: %v", err)
	}
	coldStart, err := RenderColdStartPrompt(r36spine014Preamble, projection)
	if err != nil {
		t.Fatalf("RenderColdStartPrompt: %v", err)
	}

	unauthorized := findFixtureNode(t, graph, "n-verification")
	if strings.Contains(coldStart.Prefix, unauthorized.Subject) {
		t.Fatalf("architecture turn's cold-start prompt leaked verification-phase content: %q", coldStart.Prefix)
	}

	for _, authorizedID := range []string{"n-intent", "n-interface", "n-semantics"} {
		authorized := findFixtureNode(t, graph, authorizedID)
		if !strings.Contains(coldStart.Prefix, authorized.Subject) {
			t.Fatalf("architecture turn's cold-start prompt is missing authorized ancestor %q: %q", authorizedID, coldStart.Prefix)
		}
	}

	// Widening ReadableClaims to include ClaimVerification flips the
	// outcome, proving the earlier absence was AncestorReadableClaims'
	// own boundary, not an accident of what the fixture happens to
	// contain -- the same discrimination technique authority_firewall_test.go
	// uses for PIPE-139de itself.
	widened := PhaseAuthority{
		Phase:                   PhaseArchitecture,
		ReadableClaims:          append(AncestorReadableClaims(PhaseArchitecture), ClaimVerification),
		ImmutablePredecessorIDs: []string{"n-semantics"},
	}
	widenedProjection, err := BuildPhaseProjection(graph, widened)
	if err != nil {
		t.Fatalf("BuildPhaseProjection (widened): %v", err)
	}
	widenedRendered, err := RenderPromptProjection(widenedProjection)
	if err != nil {
		t.Fatalf("RenderPromptProjection (widened): %v", err)
	}
	if !strings.Contains(widenedRendered, unauthorized.Subject) {
		t.Fatalf("widened authority did not surface the now-authorized verification content: %q", widenedRendered)
	}
}

func findFixtureNode(t *testing.T, graph Graph, id string) Node {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("fixture graph has no node %q", id)
	return Node{}
}

// TestR36SPINE014_ColdStartPrefixIsByteStableAcrossRepeatedConstruction
// proves the cacheable Prefix this ticket produces is byte-identical
// across repeated construction of the same phase from the same graph --
// the property provider prompt caching depends on.
func TestR36SPINE014_ColdStartPrefixIsByteStableAcrossRepeatedConstruction(t *testing.T) {
	graph, err := r36spine014ColdStartFixture()
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}

	var previous string
	for attempt := 0; attempt < 5; attempt++ {
		projection, err := BuildColdStartProjection(graph, PhaseVerification, []string{"n-behavior"})
		if err != nil {
			t.Fatalf("attempt %d: BuildColdStartProjection: %v", attempt, err)
		}
		coldStart, err := RenderColdStartPrompt(r36spine014Preamble, projection)
		if err != nil {
			t.Fatalf("attempt %d: RenderColdStartPrompt: %v", attempt, err)
		}
		if attempt > 0 && coldStart.Prefix != previous {
			t.Fatalf("attempt %d: prefix is not byte-stable:\n--- previous ---\n%s\n--- current ---\n%s", attempt, previous, coldStart.Prefix)
		}
		previous = coldStart.Prefix
	}
}

// TestR36SPINE014_ColdStartPrefixDiscriminatesAVaryingElement proves the
// stability check above is not vacuous: a prefix built from a preamble
// that varies between otherwise-identical calls (standing in for the
// timestamp, map-iteration-order text, or freshly generated ID this
// ticket's Prefix doc comment warns against) DOES produce different
// bytes, while the real, fixed production preamble does not. That
// contrast is what makes the earlier stability test a meaningful
// discrimination rather than a tautology.
func TestR36SPINE014_ColdStartPrefixDiscriminatesAVaryingElement(t *testing.T) {
	graph, err := r36spine014ColdStartFixture()
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	projection, err := BuildColdStartProjection(graph, PhaseArchitecture, []string{"n-semantics"})
	if err != nil {
		t.Fatalf("BuildColdStartProjection: %v", err)
	}

	// A deliberately varying element folded into the preamble (standing
	// in for a per-call timestamp or freshly minted ID) -- exactly the
	// mistake this ticket's Prefix doc comment names.
	varyingA, err := RenderColdStartPrompt(r36spine014Preamble+" attempt-seed=alpha-0001", projection)
	if err != nil {
		t.Fatalf("RenderColdStartPrompt (varying A): %v", err)
	}
	varyingB, err := RenderColdStartPrompt(r36spine014Preamble+" attempt-seed=beta-0002", projection)
	if err != nil {
		t.Fatalf("RenderColdStartPrompt (varying B): %v", err)
	}
	if varyingA.Prefix == varyingB.Prefix {
		t.Fatal("expected a deliberately varying preamble to break prefix stability -- the discrimination check cannot tell a stable prefix from an unstable one")
	}

	// The real, fixed production preamble does not have this problem:
	// two otherwise-identical calls stay byte-identical, which is what
	// makes the difference above attributable to the varying element and
	// not to RenderColdStartPrompt itself.
	stableA, err := RenderColdStartPrompt(r36spine014Preamble, projection)
	if err != nil {
		t.Fatalf("RenderColdStartPrompt (stable A): %v", err)
	}
	stableB, err := RenderColdStartPrompt(r36spine014Preamble, projection)
	if err != nil {
		t.Fatalf("RenderColdStartPrompt (stable B): %v", err)
	}
	if stableA.Prefix != stableB.Prefix {
		t.Fatal("the fixed production preamble produced different prefixes across calls")
	}
}
