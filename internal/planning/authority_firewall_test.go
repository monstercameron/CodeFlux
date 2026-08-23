package planning

import (
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/redact"
)

// authorityFixtureGraph reuses graph_test.go's validPlanningGraph(): two
// accepted nodes, n-intent (ClaimIntent, PhaseIntent) and n-interface
// (ClaimInterface, PhaseInterface), joined by a grounding edge. It gives
// PIPE-139de's firewall tests two distinct claim kinds to draw the readable/
// unreadable boundary across without hand-building a fresh valid graph.
func authorityFixtureGraph() Graph {
	return validPlanningGraph()
}

func TestPIPE139de_ReadableClaimsRefusalFixture(t *testing.T) {
	graph := authorityFixtureGraph()
	authority := PhaseAuthority{
		Phase:                   PhaseInterface,
		ReadableClaims:          []ClaimKind{ClaimIntent}, // deliberately excludes ClaimInterface
		ImmutablePredecessorIDs: []string{"n-interface"},
	}
	_, err := BuildPhaseProjection(graph, authority)
	if err == nil {
		t.Fatal("expected a refusal reading an artifact outside ReadableClaims")
	}
	if !errors.Is(err, ErrArtifactNotReadable) {
		t.Fatalf("error = %v, want ErrArtifactNotReadable", err)
	}
}

func TestPIPE139de_WritableClaimsRefusalFixture(t *testing.T) {
	authority := PhaseAuthority{Phase: PhaseInterface, WritableClaims: []ClaimKind{ClaimIntent}}
	err := authority.AuthorizeWrite(ClaimInterface)
	if !errors.Is(err, ErrClaimNotWritable) {
		t.Fatalf("error = %v, want ErrClaimNotWritable", err)
	}
	if err := authority.AuthorizeWrite(ClaimIntent); err != nil {
		t.Fatalf("declared writable claim was refused: %v", err)
	}
}

func TestPIPE139de_ImmutablePredecessorRefusalFixture(t *testing.T) {
	authority := PhaseAuthority{Phase: PhaseInterface, ImmutablePredecessorIDs: []string{"n-intent"}}
	err := authority.AuthorizeImmutablePredecessor("n-interface")
	if !errors.Is(err, ErrPredecessorNotDeclaredImmutable) {
		t.Fatalf("error = %v, want ErrPredecessorNotDeclaredImmutable", err)
	}
	if err := authority.AuthorizeImmutablePredecessor("n-intent"); err != nil {
		t.Fatalf("declared immutable predecessor was refused: %v", err)
	}
}

func TestPIPE139de_ResolvableObligationsRefusalFixture(t *testing.T) {
	authority := PhaseAuthority{Phase: PhaseInterface, ResolvableObligations: []ClaimKind{ClaimIntent}}
	err := authority.AuthorizeResolution(ClaimInterface)
	if !errors.Is(err, ErrObligationNotResolvable) {
		t.Fatalf("error = %v, want ErrObligationNotResolvable", err)
	}
	if err := authority.AuthorizeResolution(ClaimIntent); err != nil {
		t.Fatalf("declared resolvable obligation was refused: %v", err)
	}
}

func TestPIPE139de_AllowedExpansionsRefusalFixture(t *testing.T) {
	authority := PhaseAuthority{Phase: PhaseInterface, AllowedExpansions: []PhaseKind{PhaseSemantics}}
	err := authority.AuthorizeExpansion(PhaseArchitecture)
	if !errors.Is(err, ErrExpansionKindNotAllowed) {
		t.Fatalf("error = %v, want ErrExpansionKindNotAllowed", err)
	}
	if err := authority.AuthorizeExpansion(PhaseSemantics); err != nil {
		t.Fatalf("declared allowed expansion was refused: %v", err)
	}
}

// TestPIPE139de_PredecessorMustBeAccepted is PIPE-139ct's own refusal,
// composed through the firewall: an ImmutablePredecessorID that names a
// node which is not currently accepted is refused with a typed error
// naming the exact state found, never silently dropped from the
// projection.
func TestPIPE139de_PredecessorMustBeAccepted(t *testing.T) {
	graph := authorityFixtureGraph()
	// n-intent-2 is a second, still-proposed intent artifact: a realistic
	// "predecessor phase has not finished review yet" state that Graph.
	// Validate() accepts because nothing else in the graph is grounded
	// from it.
	graph.Nodes = append(graph.Nodes, Node{
		ID: "n-intent-2", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeProposed,
		Authority: AuthorityUser, Claim: ClaimIntent, Subject: "a second intent artifact awaiting review",
		RepositoryRevision: graph.RepositoryRevision,
	})
	if err := graph.Validate(); err != nil {
		t.Fatalf("fixture graph is not valid: %v", err)
	}

	authority := PhaseAuthority{
		Phase:                   PhaseSemantics,
		ReadableClaims:          []ClaimKind{ClaimIntent},
		ImmutablePredecessorIDs: []string{"n-intent-2"},
	}
	_, err := BuildPhaseProjection(graph, authority)
	var notAccepted *PredecessorNotAcceptedError
	if !errors.As(err, &notAccepted) {
		t.Fatalf("error = %v, want *PredecessorNotAcceptedError", err)
	}
	if notAccepted.NodeID != "n-intent-2" || notAccepted.Found != NodeProposed {
		t.Fatalf("PredecessorNotAcceptedError = %+v, want NodeID n-intent-2, Found proposed", notAccepted)
	}
	if !strings.Contains(err.Error(), "proposed") {
		t.Fatalf("error message %q does not name the found state", err.Error())
	}
}

func TestPIPE139de_ConsumeAcceptedPredecessor(t *testing.T) {
	graph := Graph{Nodes: []Node{
		{ID: "n-accepted", State: NodeAccepted},
		{ID: "n-proposed", State: NodeProposed},
		{ID: "n-invalidated", State: NodeInvalidated},
		{ID: "n-conflicting", State: NodeConflicting},
	}}

	if _, err := ConsumeAcceptedPredecessor(graph, "n-accepted"); err != nil {
		t.Fatalf("accepted predecessor was refused: %v", err)
	}

	for _, id := range []string{"n-proposed", "n-invalidated", "n-conflicting"} {
		_, err := ConsumeAcceptedPredecessor(graph, id)
		var notAccepted *PredecessorNotAcceptedError
		if !errors.As(err, &notAccepted) {
			t.Fatalf("node %q: error = %v, want *PredecessorNotAcceptedError", id, err)
		}
		if notAccepted.NodeID != id {
			t.Fatalf("node %q: NodeID = %q", id, notAccepted.NodeID)
		}
	}

	if _, err := ConsumeAcceptedPredecessor(graph, "does-not-exist"); !errors.Is(err, ErrPredecessorNotFound) {
		t.Fatalf("error = %v, want ErrPredecessorNotFound", err)
	}
}

// TestPIPE139de_PromptBuiltOnlyFromAuthorizedProjection asserts on the
// constructed prompt text itself, not on a filter: a phase authorized to
// read only ClaimIntent can never produce rendered prompt text containing
// an unauthorized ClaimInterface artifact's content, because
// RenderPromptProjection has no access to anything BuildPhaseProjection did
// not already put in the projection.
func TestPIPE139de_PromptBuiltOnlyFromAuthorizedProjection(t *testing.T) {
	graph := authorityFixtureGraph()
	authorized := PhaseAuthority{Phase: PhaseInterface, ReadableClaims: []ClaimKind{ClaimIntent}}

	projection, err := BuildPhaseProjection(graph, authorized)
	if err != nil {
		t.Fatalf("BuildPhaseProjection: %v", err)
	}
	rendered, err := RenderPromptProjection(projection)
	if err != nil {
		t.Fatalf("RenderPromptProjection: %v", err)
	}

	// n-interface's own Subject text ("stdout boundary") is the marker: it
	// must never reach a prompt built for a phase not authorized to read
	// ClaimInterface artifacts.
	unauthorizedNode := findNodeByID(t, graph, "n-interface")
	if strings.Contains(rendered, unauthorizedNode.Subject) {
		t.Fatalf("rendered prompt leaked an unauthorized artifact's content: %q", rendered)
	}
	authorizedNode := findNodeByID(t, graph, "n-intent")
	if !strings.Contains(rendered, authorizedNode.Subject) {
		t.Fatalf("rendered prompt is missing the authorized artifact's content: %q", rendered)
	}

	// Widening ReadableClaims to include ClaimInterface flips the outcome,
	// proving the earlier absence was the firewall, not an accident of
	// what the fixture happens to contain.
	widened := PhaseAuthority{Phase: PhaseInterface, ReadableClaims: []ClaimKind{ClaimIntent, ClaimInterface}}
	widenedProjection, err := BuildPhaseProjection(graph, widened)
	if err != nil {
		t.Fatalf("BuildPhaseProjection (widened): %v", err)
	}
	widenedRendered, err := RenderPromptProjection(widenedProjection)
	if err != nil {
		t.Fatalf("RenderPromptProjection (widened): %v", err)
	}
	if !strings.Contains(widenedRendered, unauthorizedNode.Subject) {
		t.Fatalf("widened authority did not surface the now-authorized artifact: %q", widenedRendered)
	}
}

// TestPIPE139de_ProjectionIsAnImmutableCopy proves the "immutable
// predecessor" guarantee survives past the moment of assembly: mutating the
// source graph after BuildPhaseProjection returns can never reach an
// already-built projection, and mutating the projection can never reach the
// source graph.
func TestPIPE139de_ProjectionIsAnImmutableCopy(t *testing.T) {
	graph := authorityFixtureGraph()
	authority := PhaseAuthority{
		Phase: PhaseInterface, ReadableClaims: []ClaimKind{ClaimIntent},
		ImmutablePredecessorIDs: []string{"n-intent"},
	}
	projection, err := BuildPhaseProjection(graph, authority)
	if err != nil {
		t.Fatalf("BuildPhaseProjection: %v", err)
	}

	// Mutate the projection's copy: the source graph must be unaffected.
	projection.Nodes[0].Subject = "mutated after the fact"
	for _, node := range graph.Nodes {
		if node.ID == "n-intent" && node.Subject == "mutated after the fact" {
			t.Fatal("mutating the projection reached back into the source graph")
		}
	}

	// Mutate the source graph's slice: a freshly rendered projection built
	// from the ORIGINAL graph value above must not have observed it, since
	// Go slices share backing arrays and a naive shallow copy would leak.
	graph.Nodes[0].Subject = "mutated after projection was built"
	rendered, err := RenderPromptProjection(projection)
	if err != nil {
		t.Fatalf("RenderPromptProjection: %v", err)
	}
	if strings.Contains(rendered, "mutated after projection was built") {
		t.Fatal("mutating the source graph reached an already-built projection")
	}
}

// TestPIPE139de_RedactedProjectionNeverLeaksRawSecret proves PIPE-139ct's
// "exact redacted prompt" requirement is met through internal/redact, the
// only redaction mechanism, using the same live-looking Anthropic API key
// shape PIPE-024's own test exercises.
func TestPIPE139de_RedactedProjectionNeverLeaksRawSecret(t *testing.T) {
	liveLookingKey := "sk-ant-" + "abcdefghijklmnopqrstuvwxyz" + "0123456789ABCDEF" // assembled so the source carries no scannable key literal (repository check)
	graph := authorityFixtureGraph()
	taintedSubject := "requested greeting, credential in the clear is " + liveLookingKey
	for index := range graph.Nodes {
		if graph.Nodes[index].ID == "n-intent" {
			graph.Nodes[index].Subject = taintedSubject
		}
	}
	for index := range graph.Obligations {
		if graph.Obligations[index].SourceNodeID == "n-intent" {
			graph.Obligations[index].Statement = taintedSubject
		}
	}
	if err := graph.Validate(); err != nil {
		t.Fatalf("fixture graph is not valid: %v", err)
	}

	authority := PhaseAuthority{Phase: PhaseInterface, ReadableClaims: []ClaimKind{ClaimIntent}}
	projection, err := BuildPhaseProjection(graph, authority)
	if err != nil {
		t.Fatalf("BuildPhaseProjection: %v", err)
	}

	pipeline, err := redact.NewPipeline(nil, redact.Limits{MaximumInputBytes: 16384, MaximumOutputBytes: 8192})
	if err != nil {
		t.Fatalf("redact.NewPipeline: %v", err)
	}
	defer pipeline.Close()

	result, err := RenderRedactedPromptProjection(pipeline, projection)
	if err != nil {
		t.Fatalf("RenderRedactedPromptProjection: %v", err)
	}
	if strings.Contains(result.Text, liveLookingKey) {
		t.Fatal("redacted prompt projection still carries the raw secret text")
	}
	if !strings.Contains(result.Text, redact.Marker) {
		t.Fatal("redacted prompt projection does not carry the redaction marker")
	}
}

func findNodeByID(t *testing.T, graph Graph, id string) Node {
	t.Helper()
	for _, node := range graph.Nodes {
		if node.ID == id {
			return node
		}
	}
	t.Fatalf("fixture graph has no node %q", id)
	return Node{}
}
