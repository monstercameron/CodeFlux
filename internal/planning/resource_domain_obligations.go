package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// R38-RESOURCE-001. §34.4.11 admits a "resource fact and its verification
// obligation" to schema v2 but leaves `complexity_and_limits` as prose
// evidence with no compiled shape. This file gives that prose a compiled
// shape: a declared cardinality, allocation, or arithmetic limit becomes a
// ResourceDomainObligation, carried on the planning graph's own Obligation
// representation (see graph.go's Obligation, Claim, and validClaim) rather
// than a parallel type, exactly as the coordination note for this ticket
// asks.
//
// The defect this compiles against is conflation: a single generic "size"
// limit that silently stands in for several independently-scaling
// dimensions. §36-SPINE-012 (uncommitted at the time this file was written)
// names the shape directly -- "independent scalable input dimensions ... and
// explicit input limits" -- and this file is the compiled form of that:
// five kinds, never merged into one.

// ResourceLimitKind names one of the five independently-scaling dimensions a
// declared limit can bound. Each measures a different thing and exhausts on
// a different code path, so a check against one proves nothing about the
// others:
//
//   - ResourceLimitToken is a cardinality limit on tokens consumed or
//     produced by one exchange (a provider call's context window, a
//     streamed response).
//   - ResourceLimitTotalInput is an allocation limit on the total size of
//     everything handed to one operation, independent of how many discrete
//     items it is split across.
//   - ResourceLimitObject is a cardinality limit on how many distinct
//     objects (rows, nodes, records) one operation may materialize.
//   - ResourceLimitEdge is a cardinality limit on graph edges -- relevant
//     wherever this repository's own planning or program graphs are walked,
//     since edge count and object count grow independently (a dense graph
//     can hold few objects and many edges, or the reverse).
//   - ResourceLimitRoot is a cardinality limit on root positions -- entry
//     points a traversal must start from independently of how large any one
//     reachable component is (recursion roots, GC roots, graph roots with no
//     inbound edge).
//
// A caller that reaches for "size" instead of one of these five is
// conflating dimensions that scale independently, which is exactly the
// defect CompileResourceDomainObligations refuses: ResourceLimitKind is a
// closed set, and Valid rejects anything outside it.
type ResourceLimitKind string

const (
	ResourceLimitToken      ResourceLimitKind = "token"
	ResourceLimitTotalInput ResourceLimitKind = "total-input"
	ResourceLimitObject     ResourceLimitKind = "object"
	ResourceLimitEdge       ResourceLimitKind = "edge"
	ResourceLimitRoot       ResourceLimitKind = "root"
)

// resourceLimitKindOrder fixes a deterministic order for the five kinds, used
// both for Valid's membership check and for sorting compiled obligations so
// output order never depends on map iteration or declaration order.
var resourceLimitKindOrder = []ResourceLimitKind{
	ResourceLimitToken, ResourceLimitTotalInput, ResourceLimitObject,
	ResourceLimitEdge, ResourceLimitRoot,
}

// Valid reports whether kind is one of the five resource-domain dimensions
// R38-RESOURCE-001 distinguishes. Anything else -- including a generic
// "size" -- is refused by CompileResourceDomainObligations rather than
// silently accepted under one of the five.
func (kind ResourceLimitKind) Valid() bool {
	for _, candidate := range resourceLimitKindOrder {
		if candidate == kind {
			return true
		}
	}
	return false
}

// LimitFailureSemantics names what happens when a declared bound is
// exceeded. The zero value, LimitFailureUnspecified, is deliberately never
// valid: a bound with nothing declared to happen when it is crossed is not a
// limit, it is a number with no enforcement behind it, and
// CompileResourceDomainObligations refuses it rather than silently
// defaulting to any one behavior.
type LimitFailureSemantics string

const (
	// LimitFailureUnspecified is the zero value. Never valid.
	LimitFailureUnspecified LimitFailureSemantics = ""
	// LimitFailureRefuse means the operation that would cross the bound is
	// refused before it starts or before the crossing step executes.
	LimitFailureRefuse LimitFailureSemantics = "refuse"
	// LimitFailureTruncate means the input or output is cut to the bound and
	// the operation proceeds on the truncated form.
	LimitFailureTruncate LimitFailureSemantics = "truncate"
	// LimitFailureTypedError means the operation returns a typed error
	// naming the exceeded bound, distinct from a generic failure.
	LimitFailureTypedError LimitFailureSemantics = "typed-error"
)

var validLimitFailureSemantics = []LimitFailureSemantics{
	LimitFailureRefuse, LimitFailureTruncate, LimitFailureTypedError,
}

// Valid reports whether failure is one of the declared failure semantics.
// The zero value is never valid: see LimitFailureUnspecified's doc comment.
func (failure LimitFailureSemantics) Valid() bool {
	for _, candidate := range validLimitFailureSemantics {
		if candidate == failure {
			return true
		}
	}
	return false
}

// ResourceLimitBound is a declared bound's value.
//
// Unbounded is its own explicit field rather than being represented as a
// very large Value. A limit recorded as "9223372036854775807 objects" reads
// as a real, deliberately chosen ceiling to anything that later inspects the
// obligation, when what was actually meant was "no bound is declared here."
// Those are different claims -- one is evidence a ceiling was considered and
// set; the other is evidence none was -- and collapsing them into the same
// large integer erases which one is true.
type ResourceLimitBound struct {
	Unbounded bool
	Value     int64
}

// BoundedLimit declares a concrete, finite bound.
func BoundedLimit(value int64) ResourceLimitBound {
	return ResourceLimitBound{Value: value}
}

// UnboundedLimit declares that no bound is set for this dimension,
// explicitly rather than by omission.
func UnboundedLimit() ResourceLimitBound {
	return ResourceLimitBound{Unbounded: true}
}

// Valid reports whether bound is well-formed: an unbounded declaration is
// always valid, and a bounded declaration must be non-negative (a limit of
// fewer than zero tokens, objects, edges, or roots does not describe
// anything an implementation can be held to).
func (bound ResourceLimitBound) Valid() bool {
	if bound.Unbounded {
		return true
	}
	return bound.Value >= 0
}

// String renders bound for use inside a compiled obligation's Statement.
func (bound ResourceLimitBound) String() string {
	if bound.Unbounded {
		return "unbounded"
	}
	return fmt.Sprintf("%d", bound.Value)
}

// ResourceLimitDeclaration is one caller-declared cardinality, allocation, or
// arithmetic limit, before CompileResourceDomainObligations turns it into a
// durable ResourceDomainObligation.
type ResourceLimitDeclaration struct {
	// Kind names which of the five dimensions this declaration bounds.
	Kind ResourceLimitKind
	// Authority is who is making this claim, reusing the planning graph's
	// own AuthorityClass rather than inventing a second notion of who gets
	// to declare a limit.
	Authority AuthorityClass
	// Bound is the declared limit, explicitly bounded or explicitly
	// unbounded.
	Bound ResourceLimitBound
	// Failure names what happens when Bound is exceeded. Required: see
	// LimitFailureUnspecified.
	Failure LimitFailureSemantics
	// Detail is free-text elaboration folded into the compiled obligation's
	// Statement (what is being counted, and why this bound).
	Detail string
}

// ResourceDomainObligation binds one resource-limit declaration to the
// planning graph's existing Obligation representation (graph.go), adding
// exactly the typed structure that representation's plain Statement string
// cannot carry on its own: which of the five resource dimensions this
// bounds, the bound itself, and the failure semantics that make the bound
// enforceable rather than merely descriptive.
//
// Obligation.Claim is always ClaimBoundary: a resource limit is a cardinality
// or size boundary in exactly the sense §14 and graph.go already use that
// word for, so this reuses the existing claim kind rather than adding a
// sixth one that every other consumer of ClaimKind would need to learn
// about.
type ResourceDomainObligation struct {
	Obligation Obligation
	Kind       ResourceLimitKind
	Bound      ResourceLimitBound
	Failure    LimitFailureSemantics
}

// CompileResourceDomainObligations compiles a source node's declared
// resource limits into distinct, durable-obligation-shaped claims.
//
// Three refusals enforce the properties R38-RESOURCE-001 exists for:
//
//   - A Kind outside the five declared dimensions is refused (never silently
//     folded into an existing kind).
//   - The same Kind declared twice for one source node is refused: that is
//     exactly the conflation this compiler exists to prevent, whether the
//     caller meant to declare two competing bounds for one dimension or
//     meant one bound and wrote it twice.
//   - A declaration with no failure semantics is refused: see
//     LimitFailureUnspecified.
//
// The returned slice holds one ResourceDomainObligation per valid
// declaration -- never merged, never summed, never reduced to a single
// generic "size" entry -- sorted by Kind so the result is deterministic
// regardless of declaration order.
func CompileResourceDomainObligations(
	sourceNodeID string,
	declarations []ResourceLimitDeclaration,
) ([]ResourceDomainObligation, error) {
	if strings.TrimSpace(sourceNodeID) == "" {
		return nil, errors.New("resource-domain obligations require a source node ID")
	}
	if len(declarations) == 0 {
		return nil, errors.New("no resource-limit declarations were supplied to compile")
	}

	seen := make(map[ResourceLimitKind]bool, len(declarations))
	compiled := make([]ResourceDomainObligation, 0, len(declarations))
	for _, declaration := range declarations {
		if !declaration.Kind.Valid() {
			return nil, fmt.Errorf(
				"resource-domain obligation for %q names %q, which is none "+
					"of the five kinds R38-RESOURCE-001 distinguishes "+
					"(token, total-input, object, edge, root)",
				sourceNodeID, declaration.Kind)
		}
		if seen[declaration.Kind] {
			return nil, fmt.Errorf(
				"resource-domain kind %q is declared twice for %q; "+
					"conflating two %s limits into one obligation is the "+
					"defect this compiler refuses",
				declaration.Kind, sourceNodeID, declaration.Kind)
		}
		seen[declaration.Kind] = true

		if !declaration.Bound.Valid() {
			return nil, fmt.Errorf(
				"resource-domain %s limit for %q declares an invalid bound",
				declaration.Kind, sourceNodeID)
		}
		if declaration.Failure == LimitFailureUnspecified {
			return nil, fmt.Errorf(
				"resource-domain %s limit for %q has no failure semantics "+
					"and is refused: a bound with nothing declared to "+
					"happen when it is exceeded is not a limit",
				declaration.Kind, sourceNodeID)
		}
		if !declaration.Failure.Valid() {
			return nil, fmt.Errorf(
				"resource-domain %s limit for %q names failure semantics "+
					"%q, which this compiler does not recognize",
				declaration.Kind, sourceNodeID, declaration.Failure)
		}
		if !validAuthority(declaration.Authority) {
			return nil, fmt.Errorf(
				"resource-domain %s limit for %q names authority %q, which "+
					"is not a recognized AuthorityClass",
				declaration.Kind, sourceNodeID, declaration.Authority)
		}

		compiled = append(compiled, ResourceDomainObligation{
			Obligation: Obligation{
				ID:           resourceDomainObligationID(sourceNodeID, declaration.Kind),
				Claim:        ClaimBoundary,
				Statement:    resourceDomainObligationStatement(declaration),
				Authority:    declaration.Authority,
				SourceNodeID: sourceNodeID,
				State:        ObligationActive,
			},
			Kind:    declaration.Kind,
			Bound:   declaration.Bound,
			Failure: declaration.Failure,
		})
	}

	sort.Slice(compiled, func(first, second int) bool {
		return resourceLimitKindRank(compiled[first].Kind) <
			resourceLimitKindRank(compiled[second].Kind)
	})
	return compiled, nil
}

func resourceLimitKindRank(kind ResourceLimitKind) int {
	for index, candidate := range resourceLimitKindOrder {
		if candidate == kind {
			return index
		}
	}
	return len(resourceLimitKindOrder)
}

func resourceDomainObligationStatement(declaration ResourceLimitDeclaration) string {
	statement := fmt.Sprintf("%s limit is %s; on exceeding it, %s",
		declaration.Kind, declaration.Bound.String(), declaration.Failure)
	if strings.TrimSpace(declaration.Detail) != "" {
		statement += ": " + strings.TrimSpace(declaration.Detail)
	}
	return statement
}

// resourceDomainObligationID derives a stable ID from what the obligation is
// about, matching the derived-not-minted identity discipline
// digestOfObligation already uses in the storage package: raising the same
// claim twice collides on its own key rather than producing a second answer.
func resourceDomainObligationID(sourceNodeID string, kind ResourceLimitKind) string {
	sum := sha256.Sum256([]byte(sourceNodeID + "|resource-limit|" + string(kind)))
	return "res:" + hex.EncodeToString(sum[:8])
}
