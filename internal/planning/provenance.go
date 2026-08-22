package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// R38-PROV-001. A planning graph accumulates derived obligations, required
// tests, interface-choice resolutions, and coordinator derivations across
// many transitions. Nothing today asserts that a given derived artifact was
// actually produced against the graph, task, and requirement revision a
// caller is about to compile -- an artifact carried forward from a different
// task, a stale graph revision, or a graph that has since been edited would
// compile as if it belonged. This file binds every such artifact to its
// producing identity and refuses the mismatch before Compile ever runs.

// ProvenanceContext is the caller-declared identity of the task compiling a
// graph right now. The graph itself is authoritative for its own ID,
// revision, requirement revision, and content hash -- those are read
// directly off the graph being compiled, never off caller input, so a
// binding cannot be laundered by relabelling the context. TaskID is the one
// fact the graph cannot supply about itself, because planning graphs are not
// task-scoped types; the coordinator boundary that owns task identity
// supplies it here.
type ProvenanceContext struct {
	TaskID string
}

// ProvenanceIdentity is the exact identity a derived artifact was produced
// under: which task, against which requirement revision, from which
// planning graph at which revision and content hash. Two identities are
// equal only when every field matches; a single differing field makes the
// artifact foreign to the graph now being compiled.
type ProvenanceIdentity struct {
	TaskID              string
	RequirementRevision uint64
	GraphID             string
	GraphRevision       uint64
	GraphHash           string
}

// ProvenanceArtifactKind names which of the four provenance-bearing artifact
// families a DerivedArtifactProvenance binds: a derived obligation, a
// required test named on an execution unit, an interface-choice resolution,
// or a coordinator deterministic derivation.
type ProvenanceArtifactKind string

const (
	ProvenanceObligation   ProvenanceArtifactKind = "obligation"
	ProvenanceRequiredTest ProvenanceArtifactKind = "required-test"
	ProvenanceResolution   ProvenanceArtifactKind = "resolution"
	ProvenanceDerivation   ProvenanceArtifactKind = "derivation"
)

// DerivedArtifactProvenance binds one derived obligation, required test,
// resolution, or deterministic derivation to the identity it was produced
// under and the planning-graph node IDs it derives from. SourceNodeIDs is
// never empty: a derived artifact with no source is not derived from
// anything, and that is refused rather than treated as vacuously provenanced.
type DerivedArtifactProvenance struct {
	ArtifactID    string
	Kind          ProvenanceArtifactKind
	Identity      ProvenanceIdentity
	SourceNodeIDs []string
}

// ProvenanceRejectionReason names exactly which required binding caused a
// derived artifact to be refused, so a caller is told what to fix rather
// than merely that compilation did not happen.
type ProvenanceRejectionReason string

const (
	ProvenanceMissingTaskID              ProvenanceRejectionReason = "missing-task-id"
	ProvenanceMissingRequirementRevision ProvenanceRejectionReason = "missing-requirement-revision"
	ProvenanceMissingGraphID             ProvenanceRejectionReason = "missing-graph-id"
	ProvenanceMissingGraphRevision       ProvenanceRejectionReason = "missing-graph-revision"
	ProvenanceMissingGraphHash           ProvenanceRejectionReason = "missing-graph-hash"
	ProvenanceMissingSourceNodeIDs       ProvenanceRejectionReason = "missing-source-node-ids"
	ProvenanceForeignTaskID              ProvenanceRejectionReason = "foreign-task-id"
	ProvenanceStaleRequirementRevision   ProvenanceRejectionReason = "stale-requirement-revision"
	ProvenanceForeignGraphID             ProvenanceRejectionReason = "foreign-graph-id"
	ProvenanceStaleGraphRevision         ProvenanceRejectionReason = "stale-graph-revision"
	ProvenanceMismatchedGraphHash        ProvenanceRejectionReason = "mismatched-graph-hash"
	ProvenanceUnknownSourceNodeID        ProvenanceRejectionReason = "unknown-source-node-id"
)

// ProvenanceRejectedError is returned when a derived artifact's provenance
// binding is refused before the compiler is entered. Component names the
// exact required field (task ID, requirement revision, graph ID, graph
// revision, graph hash, or a source node ID) that caused the rejection.
type ProvenanceRejectedError struct {
	ArtifactID string
	Component  ProvenanceRejectionReason
	Detail     string
}

func (err *ProvenanceRejectedError) Error() string {
	return fmt.Sprintf("planning provenance: artifact %q rejected: %s: %s", err.ArtifactID, err.Component, err.Detail)
}

// GraphProvenanceHash is the reproducible content hash of a graph's
// canonical encoding. It is the "graph hash" half of graph ID/revision/hash:
// a graph can keep its ID and bump nothing yet still change content through
// an in-place correction path, and the hash is what actually distinguishes
// that case from an untouched graph at the same revision.
func (graph Graph) GraphProvenanceHash() (string, error) {
	canonicalJSON, err := graph.CanonicalJSON()
	if err != nil {
		return "", fmt.Errorf("planning provenance: hash graph: %w", err)
	}
	sum := sha256.Sum256(canonicalJSON)
	return hex.EncodeToString(sum[:]), nil
}

// CurrentProvenanceIdentity is the identity a derived artifact must carry to
// be admitted into a compile of graph under ctx: read directly off the graph
// being compiled plus the caller's task context, never off any input that a
// binding could be crafted to agree with.
func CurrentProvenanceIdentity(graph Graph, ctx ProvenanceContext) (ProvenanceIdentity, error) {
	hash, err := graph.GraphProvenanceHash()
	if err != nil {
		return ProvenanceIdentity{}, err
	}
	return ProvenanceIdentity{
		TaskID:              ctx.TaskID,
		RequirementRevision: graph.RequirementRevision,
		GraphID:             graph.ID,
		GraphRevision:       graph.Revision,
		GraphHash:           hash,
	}, nil
}

// BuildProvenanceBindingsFromGraph derives the full provenance ledger for
// graph's own obligations, required tests, interface-choice resolutions, and
// coordinator derivations, stamped with the graph's current identity under
// ctx. This is the honest-path builder: bindings constructed here always
// match the graph they were built from, by construction. The rejection path
// this file exists for is exercised when a binding arrives from somewhere
// else -- a prior revision, another task, a persisted ledger -- and no
// longer agrees with the graph now being compiled.
func BuildProvenanceBindingsFromGraph(graph Graph, ctx ProvenanceContext) ([]DerivedArtifactProvenance, error) {
	if err := graph.Validate(); err != nil {
		return nil, fmt.Errorf("planning provenance: build bindings: %w", err)
	}
	identity, err := CurrentProvenanceIdentity(graph, ctx)
	if err != nil {
		return nil, err
	}
	var bindings []DerivedArtifactProvenance
	for _, obligation := range graph.Obligations {
		bindings = append(bindings, DerivedArtifactProvenance{
			ArtifactID: obligation.ID, Kind: ProvenanceObligation, Identity: identity,
			SourceNodeIDs: []string{obligation.SourceNodeID},
		})
	}
	for _, node := range graph.Nodes {
		if node.Execution != nil {
			for _, test := range node.Execution.RequiredTests {
				bindings = append(bindings, DerivedArtifactProvenance{
					ArtifactID: node.ID + "/" + test, Kind: ProvenanceRequiredTest, Identity: identity,
					SourceNodeIDs: []string{node.ID},
				})
			}
		}
		if node.Derivation != nil {
			bindings = append(bindings, DerivedArtifactProvenance{
				ArtifactID: node.ID, Kind: ProvenanceDerivation, Identity: identity,
				SourceNodeIDs: []string{node.Derivation.SourceNodeID},
			})
		}
	}
	for _, resolution := range graph.InterfaceResolutions {
		sources := []string{}
		for _, id := range []string{resolution.ExecutionNodeID, resolution.VerificationNodeID} {
			if cleanID(id) != "" {
				sources = append(sources, id)
			}
		}
		bindings = append(bindings, DerivedArtifactProvenance{
			ArtifactID: resolution.ID, Kind: ProvenanceResolution, Identity: identity,
			SourceNodeIDs: sources,
		})
	}
	slices.SortFunc(bindings, func(a, b DerivedArtifactProvenance) int {
		return strings.Compare(string(a.Kind)+"\x00"+a.ArtifactID, string(b.Kind)+"\x00"+b.ArtifactID)
	})
	return bindings, nil
}

// ValidateProvenanceBeforeCompile refuses every binding that does not carry
// the exact identity graph is about to be compiled under, and every binding
// naming a source node ID absent from graph. It reads the graph and ctx
// only to compute the identity bindings are checked against; it never
// mutates or compiles anything, so a caller can run it as a pure precheck.
func ValidateProvenanceBeforeCompile(graph Graph, ctx ProvenanceContext, bindings []DerivedArtifactProvenance) error {
	if cleanID(ctx.TaskID) == "" {
		return &ProvenanceRejectedError{Component: ProvenanceMissingTaskID, Detail: "compile context names no task"}
	}
	current, err := CurrentProvenanceIdentity(graph, ctx)
	if err != nil {
		return err
	}
	if len(bindings) == 0 {
		return &ProvenanceRejectedError{Component: ProvenanceMissingSourceNodeIDs, Detail: "no derived-artifact provenance bindings were supplied"}
	}
	nodeIDs := make(map[string]bool, len(graph.Nodes))
	for _, node := range graph.Nodes {
		nodeIDs[node.ID] = true
	}
	seen := map[string]bool{}
	for _, binding := range bindings {
		if cleanID(binding.ArtifactID) == "" {
			return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingSourceNodeIDs, Detail: "binding names no artifact"}
		}
		key := string(binding.Kind) + "\x00" + binding.ArtifactID
		if seen[key] {
			return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingSourceNodeIDs, Detail: "duplicate provenance binding for the same artifact"}
		}
		seen[key] = true
		if err := validateOneBinding(binding, current, nodeIDs); err != nil {
			return err
		}
	}
	return nil
}

func validateOneBinding(binding DerivedArtifactProvenance, current ProvenanceIdentity, nodeIDs map[string]bool) error {
	identity := binding.Identity
	switch {
	case cleanID(identity.TaskID) == "":
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingTaskID, Detail: "binding carries no task ID"}
	case identity.RequirementRevision == 0:
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingRequirementRevision, Detail: "binding carries no requirement revision"}
	case cleanID(identity.GraphID) == "":
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingGraphID, Detail: "binding carries no graph ID"}
	case identity.GraphRevision == 0:
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingGraphRevision, Detail: "binding carries no graph revision"}
	case len(identity.GraphHash) != 64:
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingGraphHash, Detail: "binding carries no graph hash"}
	case len(binding.SourceNodeIDs) == 0:
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMissingSourceNodeIDs, Detail: "binding names no source node"}
	}
	if identity.TaskID != current.TaskID {
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceForeignTaskID,
			Detail: fmt.Sprintf("binding task %q does not match compiling task %q", identity.TaskID, current.TaskID)}
	}
	if identity.RequirementRevision != current.RequirementRevision {
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceStaleRequirementRevision,
			Detail: fmt.Sprintf("binding requirement revision %d does not match current revision %d", identity.RequirementRevision, current.RequirementRevision)}
	}
	if identity.GraphID != current.GraphID {
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceForeignGraphID,
			Detail: fmt.Sprintf("binding graph %q does not match compiling graph %q", identity.GraphID, current.GraphID)}
	}
	if identity.GraphRevision != current.GraphRevision {
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceStaleGraphRevision,
			Detail: fmt.Sprintf("binding graph revision %d does not match current revision %d", identity.GraphRevision, current.GraphRevision)}
	}
	if identity.GraphHash != current.GraphHash {
		return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceMismatchedGraphHash,
			Detail: "binding graph hash does not match the graph's current content hash"}
	}
	for _, sourceID := range binding.SourceNodeIDs {
		if !nodeIDs[sourceID] {
			return &ProvenanceRejectedError{ArtifactID: binding.ArtifactID, Component: ProvenanceUnknownSourceNodeID,
				Detail: fmt.Sprintf("source node %q is not present in the graph being compiled", sourceID)}
		}
	}
	return nil
}

// compileFn is the compiler entry point CompileWithProvenance calls once
// provenance passes. It is a package variable rather than a direct call to
// Compile so a test can substitute a counting stub and prove, structurally,
// that a provenance rejection never reaches the real compiler -- not merely
// that Compile would have failed too.
var compileFn = Compile

// CompileWithProvenance rejects foreign provenance before compilation: it
// validates every binding in bindings against graph and ctx and returns
// without calling the compiler at all when any binding is missing, foreign,
// or stale. Only a fully validated set reaches Compile.
func CompileWithProvenance(graph Graph, options CompileOptions, ctx ProvenanceContext, bindings []DerivedArtifactProvenance) (CompiledPlan, error) {
	if err := ValidateProvenanceBeforeCompile(graph, ctx, bindings); err != nil {
		return CompiledPlan{}, err
	}
	return compileFn(graph, options)
}
