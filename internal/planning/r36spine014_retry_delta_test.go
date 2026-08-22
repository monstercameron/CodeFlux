package planning

import (
	"encoding/json"
	"errors"
	"testing"
)

// TestR36SPINE014_RetryDeltaReconstructsByteIdenticalToFullResend is the
// ticket's sufficiency proof: a compact delta plus the prior projection
// must reconstruct a projection that renders BYTE-IDENTICAL to building
// the current projection fresh, across an added node, a changed node, and
// a removed node in the same delta -- the exact shape a retry can carry
// all three kinds of change in at once.
func TestR36SPINE014_RetryDeltaReconstructsByteIdenticalToFullResend(t *testing.T) {
	prior := PromptProjection{
		Phase: PhaseArchitecture,
		Nodes: []Node{
			{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "unchanged intent"},
			{ID: "n-b", Kind: NodeArtifact, Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimInterface, RepositoryRevision: "repo-1", Subject: "original interface text"},
			{ID: "n-c", Kind: NodeArtifact, Phase: PhaseSemantics, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimState, RepositoryRevision: "repo-1", Subject: "will be dropped on retry"},
		},
		Obligations: []Obligation{
			{ID: "o-a", Claim: ClaimIntent, Statement: "unchanged", Authority: AuthorityUser, SourceNodeID: "n-a", State: ObligationActive},
			{ID: "o-b", Claim: ClaimInterface, Statement: "original", Authority: AuthorityModel, SourceNodeID: "n-b", State: ObligationActive},
		},
	}

	// current = prior with: n-a UNCHANGED, n-b CHANGED (corrected text),
	// n-c REMOVED (dropped out of the authorized set), and n-d ADDED (new
	// content that arrived for the retry).
	current := PromptProjection{
		Phase: PhaseArchitecture,
		Nodes: []Node{
			{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "unchanged intent"},
			{ID: "n-b", Kind: NodeArtifact, Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimInterface, RepositoryRevision: "repo-1", Subject: "corrected interface text"},
			{ID: "n-d", Kind: NodeArtifact, Phase: PhaseSemantics, State: NodeAccepted, Authority: AuthorityCoordinator, Claim: ClaimState, RepositoryRevision: "repo-1", Subject: "new content for the retry"},
		},
		Obligations: []Obligation{
			{ID: "o-a", Claim: ClaimIntent, Statement: "unchanged", Authority: AuthorityUser, SourceNodeID: "n-a", State: ObligationActive},
			{ID: "o-b", Claim: ClaimInterface, Statement: "corrected", Authority: AuthorityModel, SourceNodeID: "n-b", State: ObligationActive},
		},
	}

	delta, err := ComputeRetryDelta(prior, current)
	if err != nil {
		t.Fatalf("ComputeRetryDelta: %v", err)
	}

	// Compactness: only the two changed/added nodes travel in the delta,
	// not the unchanged n-a.
	if len(delta.AddedOrChangedNodes) != 2 {
		t.Fatalf("AddedOrChangedNodes = %v, want exactly n-b and n-d", delta.AddedOrChangedNodes)
	}
	if len(delta.RemovedNodeIDs) != 1 || delta.RemovedNodeIDs[0] != "n-c" {
		t.Fatalf("RemovedNodeIDs = %v, want [n-c]", delta.RemovedNodeIDs)
	}

	reconstructed, err := ApplyRetryDelta(prior, delta)
	if err != nil {
		t.Fatalf("ApplyRetryDelta: %v", err)
	}

	reconstructedRendered, err := RenderPromptProjection(reconstructed)
	if err != nil {
		t.Fatalf("RenderPromptProjection (reconstructed): %v", err)
	}
	currentRendered, err := RenderPromptProjection(current)
	if err != nil {
		t.Fatalf("RenderPromptProjection (current): %v", err)
	}
	if reconstructedRendered != currentRendered {
		t.Fatalf("delta-reconstructed projection is not byte-identical to a full resend:\n--- reconstructed ---\n%s\n--- full resend ---\n%s", reconstructedRendered, currentRendered)
	}

	// The delta itself must be smaller than a full resend of current: that
	// is the entire point of "compact". n-a's larger, unchanged content
	// dominates current's rendering but never appears in the delta.
	deltaBytes, err := json.Marshal(delta)
	if err != nil {
		t.Fatalf("marshal delta: %v", err)
	}
	if len(deltaBytes) >= len(currentRendered) {
		t.Fatalf("retry delta (%d bytes) is not smaller than a full resend (%d bytes)", len(deltaBytes), len(currentRendered))
	}
}

// TestR36SPINE014_ApplyRetryDeltaRefusesWrongBase proves ApplyRetryDelta
// fails closed, rather than silently reconstructing a wrong projection,
// when the prior projection it is given is not the exact base the delta
// was computed against.
func TestR36SPINE014_ApplyRetryDeltaRefusesWrongBase(t *testing.T) {
	priorA := PromptProjection{Phase: PhaseInterface, Nodes: []Node{
		{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "A"},
	}}
	priorB := PromptProjection{Phase: PhaseInterface, Nodes: []Node{
		{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "B (different content, same IDs)"},
	}}
	current := PromptProjection{Phase: PhaseInterface, Nodes: []Node{
		{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "A"},
		{ID: "n-b", Kind: NodeArtifact, Phase: PhaseInterface, State: NodeAccepted, Authority: AuthorityModel, Claim: ClaimInterface, RepositoryRevision: "repo-1", Subject: "new"},
	}}

	delta, err := ComputeRetryDelta(priorA, current)
	if err != nil {
		t.Fatalf("ComputeRetryDelta: %v", err)
	}

	if _, err := ApplyRetryDelta(priorB, delta); !errors.Is(err, ErrRetryDeltaBaseMismatch) {
		t.Fatalf("ApplyRetryDelta(wrong base) error = %v, want ErrRetryDeltaBaseMismatch", err)
	}

	// The correct base still reconstructs cleanly, proving the refusal
	// above was the base check, not a broken delta.
	if _, err := ApplyRetryDelta(priorA, delta); err != nil {
		t.Fatalf("ApplyRetryDelta(correct base): %v", err)
	}
}

// TestR36SPINE014_ApplyRetryDeltaRefusesUnresolvedRemoval proves a delta
// naming a removal ApplyRetryDelta cannot resolve against the prior
// projection it was given fails closed instead of silently no-op-ing the
// removal (which would otherwise let a stale reference smuggle content
// through that neither prior nor delta actually accounts for).
func TestR36SPINE014_ApplyRetryDeltaRefusesUnresolvedRemoval(t *testing.T) {
	prior := PromptProjection{Phase: PhaseInterface, Nodes: []Node{
		{ID: "n-a", Kind: NodeArtifact, Phase: PhaseIntent, State: NodeAccepted, Authority: AuthorityUser, Claim: ClaimIntent, RepositoryRevision: "repo-1", Subject: "A"},
	}}
	baseFingerprint, err := ProjectionFingerprint(prior)
	if err != nil {
		t.Fatalf("ProjectionFingerprint: %v", err)
	}
	delta := RetryDelta{Phase: PhaseInterface, BaseFingerprint: baseFingerprint, RemovedNodeIDs: []string{"n-does-not-exist"}}

	if _, err := ApplyRetryDelta(prior, delta); !errors.Is(err, ErrRetryDeltaUnresolvedReference) {
		t.Fatalf("ApplyRetryDelta(unresolved removal) error = %v, want ErrRetryDeltaUnresolvedReference", err)
	}
}

// TestR36SPINE014_ComputeRetryDeltaRefusesPhaseMismatch proves
// ComputeRetryDelta refuses two projections built for different phases
// rather than producing a delta that would reconstruct the wrong phase's
// authorized content.
func TestR36SPINE014_ComputeRetryDeltaRefusesPhaseMismatch(t *testing.T) {
	prior := PromptProjection{Phase: PhaseInterface}
	current := PromptProjection{Phase: PhaseArchitecture}
	if _, err := ComputeRetryDelta(prior, current); !errors.Is(err, ErrRetryDeltaPhaseMismatch) {
		t.Fatalf("ComputeRetryDelta(phase mismatch) error = %v, want ErrRetryDeltaPhaseMismatch", err)
	}
}

// TestR36SPINE014_RetryDeltaFromRealColdStartProjectionsIsSufficient
// repeats the sufficiency proof one level closer to production: prior and
// current are both built through BuildColdStartProjection from real
// (Graph.Validate-passing) fixture graphs, so the delta and its
// reconstruction compose with the authority firewall itself, not just
// with hand-built PromptProjection values.
func TestR36SPINE014_RetryDeltaFromRealColdStartProjectionsIsSufficient(t *testing.T) {
	graph, err := r36spine014ColdStartFixture()
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	prior, err := BuildColdStartProjection(graph, PhaseVerification, []string{"n-behavior"})
	if err != nil {
		t.Fatalf("BuildColdStartProjection (prior): %v", err)
	}

	// A retry correction: n-behavior's Subject is revised, nothing else in
	// the graph changes.
	retried := graph
	retried.Nodes = append([]Node(nil), graph.Nodes...)
	for index, node := range retried.Nodes {
		if node.ID == "n-behavior" {
			node.Subject = r36spine014Subject("behavior", "REVISED on retry: the observable behavior units the architecture's components must exhibit, now naming the exact exit code and stream")
			retried.Nodes[index] = node
		}
	}
	if err := retried.Validate(); err != nil {
		t.Fatalf("retried graph: %v", err)
	}

	current, err := BuildColdStartProjection(retried, PhaseVerification, []string{"n-behavior"})
	if err != nil {
		t.Fatalf("BuildColdStartProjection (current): %v", err)
	}

	delta, err := ComputeRetryDelta(prior, current)
	if err != nil {
		t.Fatalf("ComputeRetryDelta: %v", err)
	}
	if len(delta.AddedOrChangedNodes) != 1 || delta.AddedOrChangedNodes[0].ID != "n-behavior" {
		t.Fatalf("AddedOrChangedNodes = %v, want exactly n-behavior", delta.AddedOrChangedNodes)
	}

	reconstructed, err := ApplyRetryDelta(prior, delta)
	if err != nil {
		t.Fatalf("ApplyRetryDelta: %v", err)
	}
	reconstructedRendered, err := RenderPromptProjection(reconstructed)
	if err != nil {
		t.Fatalf("RenderPromptProjection (reconstructed): %v", err)
	}
	currentRendered, err := RenderPromptProjection(current)
	if err != nil {
		t.Fatalf("RenderPromptProjection (current): %v", err)
	}
	if reconstructedRendered != currentRendered {
		t.Fatalf("delta-reconstructed projection is not byte-identical to a full resend:\n--- reconstructed ---\n%s\n--- full resend ---\n%s", reconstructedRendered, currentRendered)
	}
}
