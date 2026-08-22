package planning

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sort"

	"codeflux.dev/codeflux/internal/redact"
)

// PhaseAuthority is the per-phase authority firewall PIPE-139de requires:
// the one closed declaration a single phase turn's prompt is built FROM,
// never a filter applied to an already-assembled prompt afterward. Five
// independent projections, each enforced by its own refusal:
//
//   - ReadableClaims: which predecessor artifact claim kinds this phase's
//     projection may include at all.
//   - WritableClaims: which claim kinds this phase may produce.
//   - ImmutablePredecessorIDs: the exact retained node IDs this turn is
//     anchored to. Each must already be an ACCEPTED artifact -- PIPE-139ct's
//     "a later phase may consume only an accepted retained predecessor" --
//     and the projection carries a frozen copy of each, never a live
//     reference the graph could still mutate under the same turn.
//   - ResolvableObligations: which obligation claim kinds this phase's
//     dispositions may resolve (preserve, specialize, reconcile, mark
//     inapplicable, or supersede).
//   - AllowedExpansions: which phase kinds this phase may submit an
//     ExpansionRequest for.
//
// A phase that never declares one of the five may not act along that axis
// at all: an empty slice is a closed boundary, not an open one.
type PhaseAuthority struct {
	Phase                   PhaseKind
	ReadableClaims          []ClaimKind
	WritableClaims          []ClaimKind
	ImmutablePredecessorIDs []string
	ResolvableObligations   []ClaimKind
	AllowedExpansions       []PhaseKind
}

// Five independent refusal errors, one per PIPE-139de declaration, plus the
// PIPE-139ct predecessor-acceptance refusal every declaration composes with.
var (
	ErrArtifactNotReadable     = errors.New("authority firewall: artifact is outside this phase's readable claims")
	ErrClaimNotWritable        = errors.New("authority firewall: claim kind is outside this phase's writable claims")
	ErrPredecessorNotFound     = errors.New("authority firewall: declared predecessor artifact does not exist")
	ErrObligationNotResolvable = errors.New("authority firewall: obligation claim kind is outside this phase's resolvable obligations")
	ErrExpansionKindNotAllowed = errors.New("authority firewall: expansion phase kind is outside this phase's allowed expansions")
)

// PredecessorNotAcceptedError is PIPE-139ct's core refusal: a later phase
// tried to consume a predecessor artifact that is not, right now, an
// accepted artifact. It names the exact state found so neither a caller nor
// a test has to guess why the refusal happened.
type PredecessorNotAcceptedError struct {
	NodeID string
	Found  NodeState
}

func (err *PredecessorNotAcceptedError) Error() string {
	return fmt.Sprintf("planning replay: predecessor %q is not accepted (found state %q)", err.NodeID, err.Found)
}

// ConsumeAcceptedPredecessor is the explicit, reusable guard behind
// PIPE-139ct's refusal: any phase-construction code that wants to consume
// one specific predecessor artifact by ID calls this instead of reading
// graph.Nodes directly, so "not found" and "found but not accepted" are
// always two distinct, typed, named failures rather than a nil node a
// caller might silently treat as absent.
func ConsumeAcceptedPredecessor(graph Graph, nodeID string) (Node, error) {
	for _, node := range graph.Nodes {
		if node.ID != nodeID {
			continue
		}
		if node.State != NodeAccepted {
			return Node{}, &PredecessorNotAcceptedError{NodeID: nodeID, Found: node.State}
		}
		return node, nil
	}
	return Node{}, fmt.Errorf("%w: %q", ErrPredecessorNotFound, nodeID)
}

// Validate reports whether authority declares only recognized phase, claim,
// and expansion values, and that ImmutablePredecessorIDs names no ID twice.
func (authority PhaseAuthority) Validate() error {
	if !slices.Contains(phaseOrder, authority.Phase) {
		return fmt.Errorf("authority firewall: phase %q is not a recognized phase kind", authority.Phase)
	}
	for _, claim := range authority.ReadableClaims {
		if !validClaim(claim) {
			return fmt.Errorf("authority firewall: readable claim %q is not recognized", claim)
		}
	}
	for _, claim := range authority.WritableClaims {
		if !validClaim(claim) {
			return fmt.Errorf("authority firewall: writable claim %q is not recognized", claim)
		}
	}
	for _, claim := range authority.ResolvableObligations {
		if !validClaim(claim) {
			return fmt.Errorf("authority firewall: resolvable obligation claim %q is not recognized", claim)
		}
	}
	for _, phase := range authority.AllowedExpansions {
		if !slices.Contains(phaseOrder, phase) {
			return fmt.Errorf("authority firewall: allowed expansion phase %q is not recognized", phase)
		}
	}
	if hasDuplicateStrings(authority.ImmutablePredecessorIDs) {
		return errors.New("authority firewall: immutable predecessor IDs repeat")
	}
	return nil
}

// AuthorizeWrite refuses claim unless it is one of this phase's declared
// writable claim kinds.
func (authority PhaseAuthority) AuthorizeWrite(claim ClaimKind) error {
	if !slices.Contains(authority.WritableClaims, claim) {
		return fmt.Errorf("%w: phase %q, claim %q", ErrClaimNotWritable, authority.Phase, claim)
	}
	return nil
}

// AuthorizeResolution refuses claim unless it is one of this phase's
// declared resolvable obligation claim kinds.
func (authority PhaseAuthority) AuthorizeResolution(claim ClaimKind) error {
	if !slices.Contains(authority.ResolvableObligations, claim) {
		return fmt.Errorf("%w: phase %q, claim %q", ErrObligationNotResolvable, authority.Phase, claim)
	}
	return nil
}

// AuthorizeExpansion refuses target unless it is one of this phase's
// declared allowed expansion phase kinds.
func (authority PhaseAuthority) AuthorizeExpansion(target PhaseKind) error {
	if !slices.Contains(authority.AllowedExpansions, target) {
		return fmt.Errorf("%w: phase %q, target %q", ErrExpansionKindNotAllowed, authority.Phase, target)
	}
	return nil
}

// ErrPredecessorNotDeclaredImmutable is the fifth declaration's own
// refusal, distinct from ErrArtifactNotReadable and
// PredecessorNotAcceptedError: a node can be readable and accepted and
// still not be one of THIS phase's declared immutable predecessors, if the
// caller never named it in ImmutablePredecessorIDs.
var ErrPredecessorNotDeclaredImmutable = errors.New("authority firewall: artifact is not one of this phase's declared immutable predecessors")

// AuthorizeImmutablePredecessor refuses nodeID unless it is one of this
// phase's declared ImmutablePredecessorIDs.
func (authority PhaseAuthority) AuthorizeImmutablePredecessor(nodeID string) error {
	if !slices.Contains(authority.ImmutablePredecessorIDs, nodeID) {
		return fmt.Errorf("%w: phase %q, node %q", ErrPredecessorNotDeclaredImmutable, authority.Phase, nodeID)
	}
	return nil
}

// PromptProjection is the only data a phase's prompt may be built from. It
// is produced once, by BuildPhaseProjection, from a validated graph and an
// authority declaration; there is no later filtering step because there is
// no unfiltered form for prompt-building code to ever hold a reference to.
type PromptProjection struct {
	Phase       PhaseKind
	Nodes       []Node
	Obligations []Obligation
}

// BuildPhaseProjection assembles the one authorized projection for
// authority.Phase.
//
// It refuses, independently, on every PIPE-139de axis a caller can violate:
//   - authority itself names an unrecognized phase, claim, or expansion
//     (PhaseAuthority.Validate);
//   - a declared ImmutablePredecessorID names no node in graph at all
//     (ErrPredecessorNotFound);
//   - a declared ImmutablePredecessorID names a node that is not currently
//     accepted (*PredecessorNotAcceptedError, naming the state found);
//   - a declared ImmutablePredecessorID names a node whose claim is not in
//     ReadableClaims (ErrArtifactNotReadable) -- the immutable-predecessor
//     declaration cannot smuggle in a claim kind the readable-claims
//     declaration did not separately authorize.
//
// Every node the projection carries -- both the immutable predecessors and
// the wider readable-claim set -- is a deep, disconnected copy: mutating
// the returned PromptProjection can never reach back into graph, and a
// caller who later mutates graph can never reach a projection already built
// from it. That is what makes "immutable predecessor" durable across the
// rest of the phase turn, not merely true at the instant of assembly.
func BuildPhaseProjection(graph Graph, authority PhaseAuthority) (PromptProjection, error) {
	if err := authority.Validate(); err != nil {
		return PromptProjection{}, err
	}
	if err := graph.Validate(); err != nil {
		return PromptProjection{}, fmt.Errorf("authority firewall: source graph is invalid: %w", err)
	}

	byID := make(map[string]Node, len(graph.Nodes))
	for _, node := range graph.Nodes {
		byID[node.ID] = node
	}

	projection := PromptProjection{Phase: authority.Phase}
	included := map[string]bool{}
	addNode := func(node Node) {
		if included[node.ID] {
			return
		}
		included[node.ID] = true
		projection.Nodes = append(projection.Nodes, cloneNode(node))
	}

	// Immutable predecessors: exact IDs, must exist, must be accepted, and
	// must fall within the readable-claim boundary.
	for _, id := range authority.ImmutablePredecessorIDs {
		node, ok := byID[id]
		if !ok {
			return PromptProjection{}, fmt.Errorf("%w: %q", ErrPredecessorNotFound, id)
		}
		if node.State != NodeAccepted {
			return PromptProjection{}, &PredecessorNotAcceptedError{NodeID: id, Found: node.State}
		}
		if !slices.Contains(authority.ReadableClaims, node.Claim) {
			return PromptProjection{}, fmt.Errorf("%w: predecessor %q has claim %q", ErrArtifactNotReadable, id, node.Claim)
		}
		addNode(node)
	}

	// The wider readable-claim set: every other accepted node whose claim
	// this phase may read at all.
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted || !slices.Contains(authority.ReadableClaims, node.Claim) {
			continue
		}
		addNode(node)
	}

	obligationByID := make(map[string]Obligation, len(graph.Obligations))
	for _, obligation := range graph.Obligations {
		obligationByID[obligation.ID] = obligation
	}
	obligationIncluded := map[string]bool{}
	for _, node := range projection.Nodes {
		for _, obligationID := range node.InputObligationIDs {
			if obligationIncluded[obligationID] {
				continue
			}
			obligation, ok := obligationByID[obligationID]
			if !ok {
				continue
			}
			obligationIncluded[obligationID] = true
			projection.Obligations = append(projection.Obligations, obligation)
		}
	}

	sort.Slice(projection.Nodes, func(i, j int) bool { return projection.Nodes[i].ID < projection.Nodes[j].ID })
	sort.Slice(projection.Obligations, func(i, j int) bool { return projection.Obligations[i].ID < projection.Obligations[j].ID })
	return projection, nil
}

// cloneNode returns a deep copy of node disconnected from any graph slice
// or pointer node still references, via a JSON round-trip. That is simpler
// and far less failure-prone than hand-writing a field-by-field copy for
// every current and future specification type Node can carry, and
// correctness here is a security property (an authorized projection must
// not become a back door into a graph a phase was never given), not a
// performance-sensitive path.
func cloneNode(node Node) Node {
	clone := node
	clone.InputObligationIDs = append([]string(nil), node.InputObligationIDs...)
	clone.ProducedObligationIDs = append([]string(nil), node.ProducedObligationIDs...)
	body, err := json.Marshal(node)
	if err != nil {
		return clone
	}
	var decoded Node
	if err := json.Unmarshal(body, &decoded); err != nil {
		return clone
	}
	decoded.InputObligationIDs = clone.InputObligationIDs
	decoded.ProducedObligationIDs = clone.ProducedObligationIDs
	return decoded
}

// RenderPromptProjection deterministically serializes projection into the
// exact text a prompt is built from. It is deliberately the only function
// in this package that turns a PromptProjection into text, so a test can
// prove an unauthorized artifact never reaches a constructed prompt by
// inspecting THIS function's own output, not a filter step that could be
// bypassed or forgotten elsewhere.
func RenderPromptProjection(projection PromptProjection) (string, error) {
	body, err := json.MarshalIndent(projection, "", "  ")
	if err != nil {
		return "", fmt.Errorf("authority firewall: render projection: %w", err)
	}
	return string(body), nil
}

// RenderRedactedPromptProjection renders projection and passes the result
// through pipeline at BoundaryPromptPersistence -- the same redact.Pipeline
// production code every other prompt-persistence path in this repository
// uses, per PIPE-139ct's requirement that the exact redacted prompt is what
// gets persisted and replayed. A node's own content is untrusted data (an
// earlier phase's accepted claim can still carry a credential-shaped
// string a model typed into a field it should not have), so this pass is
// not optional even though projection already only carries authorized
// artifacts: the firewall bounds WHICH artifacts reach the prompt, not
// WHAT they contain.
func RenderRedactedPromptProjection(pipeline *redact.Pipeline, projection PromptProjection) (redact.Result, error) {
	if pipeline == nil {
		return redact.Result{}, errors.New("authority firewall: redaction pipeline is unavailable")
	}
	rendered, err := RenderPromptProjection(projection)
	if err != nil {
		return redact.Result{}, err
	}
	return pipeline.Redact(redact.BoundaryPromptPersistence, rendered)
}
