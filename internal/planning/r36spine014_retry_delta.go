// R36-SPINE-014's second claim: a retry should carry what CHANGED since
// the prior turn's authenticated projection, not a fresh full resend of
// it. The risk named in the ticket is that a delta which drops something
// the retry needed is a correctness regression disguised as a saving, so
// every function here is built around one provable property: applying a
// RetryDelta to the prior PromptProjection it was computed against must
// reconstruct a projection that renders BYTE-IDENTICAL to building the
// current projection fresh (see r36spine014_retry_delta_test.go's
// sufficiency proof).
package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sort"
)

var (
	// ErrRetryDeltaPhaseMismatch means a delta computed for one phase was
	// applied against a projection built for a different phase.
	ErrRetryDeltaPhaseMismatch = errors.New("retry delta: phase does not match")
	// ErrRetryDeltaBaseMismatch means the projection ApplyRetryDelta was
	// given is not, byte-for-byte, the same projection ComputeRetryDelta
	// was computed against. Applying a delta to the wrong base can silently
	// reconstruct a projection that never existed, so this refuses instead
	// of guessing.
	ErrRetryDeltaBaseMismatch = errors.New("retry delta: prior projection does not match the delta's recorded base fingerprint")
	// ErrRetryDeltaUnresolvedReference means a delta names a removed node
	// or obligation ID that the prior projection did not actually carry.
	ErrRetryDeltaUnresolvedReference = errors.New("retry delta: removal references an ID absent from the prior projection")
)

// ProjectionFingerprint is a deterministic content fingerprint of
// projection, used as RetryDelta's base pointer. It is exactly the SHA-256
// of RenderPromptProjection's own deterministic output, so two projections
// fingerprint identically if and only if they would render identically --
// there is no second notion of "the same projection" for this file to
// disagree with authority_firewall.go about.
func ProjectionFingerprint(projection PromptProjection) (string, error) {
	rendered, err := RenderPromptProjection(projection)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(rendered))
	return hex.EncodeToString(sum[:]), nil
}

// RetryDelta is the compact record of what changed between a prior
// authenticated projection and a current one for the same phase: nodes
// and obligations that are new or changed, and the IDs of nodes and
// obligations the prior projection carried but the current one does not
// (because the underlying node left the authenticated ancestor set, e.g.
// its state stopped being NodeAccepted, or its claim left ReadableClaims).
// Unchanged nodes and obligations are represented by their ABSENCE, which
// is the entire compaction: a retry delta for a one-node change carries
// one node, not the whole projection.
type RetryDelta struct {
	Phase                     PhaseKind
	BaseFingerprint           string
	AddedOrChangedNodes       []Node
	RemovedNodeIDs            []string
	AddedOrChangedObligations []Obligation
	RemovedObligationIDs      []string
}

// ComputeRetryDelta computes the compact delta from prior to current, two
// projections for the SAME phase (ordinarily prior from the turn's
// original cold start and current from BuildColdStartProjection called
// again after the graph changed for a retry).
func ComputeRetryDelta(prior, current PromptProjection) (RetryDelta, error) {
	if prior.Phase != current.Phase {
		return RetryDelta{}, fmt.Errorf("%w: prior %q, current %q", ErrRetryDeltaPhaseMismatch, prior.Phase, current.Phase)
	}
	baseFingerprint, err := ProjectionFingerprint(prior)
	if err != nil {
		return RetryDelta{}, err
	}

	delta := RetryDelta{Phase: current.Phase, BaseFingerprint: baseFingerprint}

	priorNodes := make(map[string]Node, len(prior.Nodes))
	for _, node := range prior.Nodes {
		priorNodes[node.ID] = node
	}
	currentNodes := make(map[string]Node, len(current.Nodes))
	for _, node := range current.Nodes {
		currentNodes[node.ID] = node
		priorNode, existed := priorNodes[node.ID]
		if !existed || !reflect.DeepEqual(priorNode, node) {
			delta.AddedOrChangedNodes = append(delta.AddedOrChangedNodes, cloneNode(node))
		}
	}
	for id := range priorNodes {
		if _, stillPresent := currentNodes[id]; !stillPresent {
			delta.RemovedNodeIDs = append(delta.RemovedNodeIDs, id)
		}
	}

	priorObligations := make(map[string]Obligation, len(prior.Obligations))
	for _, obligation := range prior.Obligations {
		priorObligations[obligation.ID] = obligation
	}
	currentObligations := make(map[string]Obligation, len(current.Obligations))
	for _, obligation := range current.Obligations {
		currentObligations[obligation.ID] = obligation
		priorObligation, existed := priorObligations[obligation.ID]
		if !existed || !reflect.DeepEqual(priorObligation, obligation) {
			delta.AddedOrChangedObligations = append(delta.AddedOrChangedObligations, obligation)
		}
	}
	for id := range priorObligations {
		if _, stillPresent := currentObligations[id]; !stillPresent {
			delta.RemovedObligationIDs = append(delta.RemovedObligationIDs, id)
		}
	}

	sort.Slice(delta.AddedOrChangedNodes, func(i, j int) bool { return delta.AddedOrChangedNodes[i].ID < delta.AddedOrChangedNodes[j].ID })
	sort.Strings(delta.RemovedNodeIDs)
	sort.Slice(delta.AddedOrChangedObligations, func(i, j int) bool {
		return delta.AddedOrChangedObligations[i].ID < delta.AddedOrChangedObligations[j].ID
	})
	sort.Strings(delta.RemovedObligationIDs)
	return delta, nil
}

// ApplyRetryDelta reconstructs the current projection from prior and
// delta. It refuses closed rather than guessing when prior is not the
// exact base delta was computed against (ErrRetryDeltaBaseMismatch), or
// when delta names a removal ApplyRetryDelta cannot resolve against prior
// (ErrRetryDeltaUnresolvedReference) -- exactly the failure modes that
// would otherwise let a dropped delta silently reconstruct an
// under-authorized projection instead of failing loudly.
//
// The reconstructed projection's Nodes and Obligations are rebuilt with
// the identical ID-ascending sort BuildPhaseProjection itself applies, so
// a correct delta reconstructs a projection that renders byte-identical
// to the current projection it was computed from -- the sufficiency proof
// this ticket requires.
func ApplyRetryDelta(prior PromptProjection, delta RetryDelta) (PromptProjection, error) {
	if prior.Phase != delta.Phase {
		return PromptProjection{}, fmt.Errorf("%w: prior %q, delta %q", ErrRetryDeltaPhaseMismatch, prior.Phase, delta.Phase)
	}
	priorFingerprint, err := ProjectionFingerprint(prior)
	if err != nil {
		return PromptProjection{}, err
	}
	if priorFingerprint != delta.BaseFingerprint {
		return PromptProjection{}, ErrRetryDeltaBaseMismatch
	}

	nodesByID := make(map[string]Node, len(prior.Nodes)+len(delta.AddedOrChangedNodes))
	for _, node := range prior.Nodes {
		nodesByID[node.ID] = cloneNode(node)
	}
	for _, node := range delta.AddedOrChangedNodes {
		nodesByID[node.ID] = cloneNode(node)
	}
	for _, id := range delta.RemovedNodeIDs {
		if _, ok := nodesByID[id]; !ok {
			return PromptProjection{}, fmt.Errorf("%w: node %q", ErrRetryDeltaUnresolvedReference, id)
		}
		delete(nodesByID, id)
	}

	obligationsByID := make(map[string]Obligation, len(prior.Obligations)+len(delta.AddedOrChangedObligations))
	for _, obligation := range prior.Obligations {
		obligationsByID[obligation.ID] = obligation
	}
	for _, obligation := range delta.AddedOrChangedObligations {
		obligationsByID[obligation.ID] = obligation
	}
	for _, id := range delta.RemovedObligationIDs {
		if _, ok := obligationsByID[id]; !ok {
			return PromptProjection{}, fmt.Errorf("%w: obligation %q", ErrRetryDeltaUnresolvedReference, id)
		}
		delete(obligationsByID, id)
	}

	reconstructed := PromptProjection{Phase: delta.Phase}
	for _, node := range nodesByID {
		reconstructed.Nodes = append(reconstructed.Nodes, node)
	}
	for _, obligation := range obligationsByID {
		reconstructed.Obligations = append(reconstructed.Obligations, obligation)
	}
	sort.Slice(reconstructed.Nodes, func(i, j int) bool { return reconstructed.Nodes[i].ID < reconstructed.Nodes[j].ID })
	sort.Slice(reconstructed.Obligations, func(i, j int) bool { return reconstructed.Obligations[i].ID < reconstructed.Obligations[j].ID })
	return reconstructed, nil
}
