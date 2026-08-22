package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// R38-SPINE-002. TODOS.md: "Generate structured source-contract skeletons
// from the reviewed frontier before synthesis; implementation must
// fill/realize them rather than receive post-hoc generic prose."
//
// "before synthesis" is this ticket's load-bearing word, exactly as "before
// construction" is PIPE-139cr's (verification_derivation.go). This file
// reuses that discipline directly rather than re-deriving it:
// GenerateSourceContractSkeletons refuses outright, via
// ErrSkeletonAfterConstruction, the moment ConstructionStarted(graph) is
// true -- the same predicate PIPE-139cr's DeriveVerificationGraph already
// refuses on. A skeleton generated once an accepted execution node exists
// could be shaped by the code that already exists, which is exactly the
// "post-hoc generic prose" failure mode this ticket exists to rule out. The
// refusal is structural (a typed sentinel error), not advisory.
//
// The frontier this file skeletonizes is DeriveVerificationGraph's own
// output: the seven-leaf-kind trace from a reviewed business rule through a
// reviewed program behavior into examples, edge cases, properties, failure
// paths, mutation classes, complexity expectations, and resource
// expectations. Nothing here re-derives that trace; GenerateSourceContractSkeletons
// calls DeriveVerificationGraph and reshapes its leaves.
//
// A skeleton is deliberately not "// TODO: implement" -- that is prose with
// a different shape, and prose is exactly what R38-SPINE-002 refuses to
// accept as a substitute for a skeleton. Instead every
// SourceContractSkeleton carries four non-empty obligation categories --
// Signature, Effects, FailureCases, ResourceLimits -- each either a
// concrete, provenance-carrying element traced back to a specific relation
// or verification leaf, or (when the reviewed frontier genuinely declares
// none) an explicit "None: <reason>" element. ValidateSourceContractSkeleton
// enforces that every category is non-empty; a category silently left empty
// is refused rather than treated as "not applicable" by omission. That
// mirrors atomdoc's own discipline (internal/atomdoc/semantic_contract.go's
// Fact: "unknown" is a first-class state, never a silent favorable default)
// applied one layer earlier, before any Go source exists to observe facts
// from.
//
// CheckImplementationAgainstSkeleton is the other half the ticket asks for:
// "implementation must fill/realize them". It compares a skeleton against
// ImplementedContractEvidence -- the minimal shape a synthesized
// declaration's own realized-relation/effect/acknowledgement facts can
// supply -- and returns a typed SkeletonDivergenceError naming exactly which
// obligation the implementation failed to realize. This package
// deliberately does not import internal/coordinator's producedFunction type
// (that would invert the planning/coordinator dependency direction); a
// coordinator-side caller constructs ImplementedContractEvidence from its
// own measured facts.

// SkeletonElement is one obligation-shaped item inside a
// SourceContractSkeleton category. LeafID is the round-trip back to the
// DeriveVerificationGraph leaf or semantic-effect ID this element was
// traced from; it is empty only for an explicit "None: ..." placeholder,
// which CheckImplementationAgainstSkeleton treats as requiring nothing of
// the implementation.
type SkeletonElement struct {
	ID        string
	Statement string
	LeafID    string
}

// SourceContractSkeleton is one behavior node's structured, pre-synthesis
// contract: the reviewed frontier's own obligations, shaped so a filled
// implementation can be checked against them rather than merely described
// by them.
type SourceContractSkeleton struct {
	ID             string
	BusinessRuleID string
	BehaviorNodeID string
	// UnitIDs is every BehaviorUnit within BehaviorNodeID that this skeleton
	// requires an implementation to realize -- the units whose declared
	// semantic relations actually resolved during the trace.
	UnitIDs []string
	// Signature is the frontier's declared shape for this behavior: one
	// element per grounding semantic relation. This is deliberately not a Go
	// type vector -- a concrete parameter/result type is exactly what does
	// not exist yet before synthesis -- it is the declared relation identity
	// an implementation's signature must be built to realize.
	Signature []SkeletonElement
	// Effects is the frontier's declared semantic effects reachable from
	// this behavior's grounding relations, or an explicit "None" element
	// when the reviewed frontier grounds no effect here.
	Effects []SkeletonElement
	// FailureCases is every LeafFailurePath and LeafEdgeCase leaf the trace
	// reached for this behavior.
	FailureCases []SkeletonElement
	// ResourceLimits is every LeafResourceExpectation leaf the trace reached
	// for this behavior, or an explicit "None" element when no resource
	// limit was declared for it.
	ResourceLimits []SkeletonElement
}

// ErrSkeletonAfterConstruction is returned by GenerateSourceContractSkeletons
// the moment its input graph already carries an accepted execution node. See
// the package doc comment above for why this ordering is refused
// structurally rather than merely discouraged.
var ErrSkeletonAfterConstruction = errors.New(
	"planning: source-contract skeletons must be generated before synthesis; " +
		"the graph already contains an accepted execution node")

// SkeletonIncompleteError is returned when a skeleton is missing one of its
// four required obligation categories, or when a category carries an
// element with no statement. A skeleton missing an obligation category is
// refused rather than silently treated as "nothing to say" -- see the
// package doc comment.
type SkeletonIncompleteError struct {
	SkeletonID string
	Category   string
	Detail     string
}

func (err *SkeletonIncompleteError) Error() string {
	return fmt.Sprintf("source-contract skeleton %q: %s: %s", err.SkeletonID, err.Category, err.Detail)
}

// ValidateSourceContractSkeleton enforces that skeleton carries an identity
// and at least one realizing unit, and that every one of its four
// obligation categories is non-empty with every element carrying a
// non-blank statement. It does not require every element to carry a
// LeafID: an explicit "None: ..." placeholder is a valid, complete answer
// for a category the reviewed frontier genuinely has nothing to say about.
func ValidateSourceContractSkeleton(skeleton SourceContractSkeleton) error {
	if cleanID(skeleton.ID) == "" {
		return &SkeletonIncompleteError{SkeletonID: skeleton.ID, Category: "identity", Detail: "skeleton carries no ID"}
	}
	if cleanID(skeleton.BusinessRuleID) == "" || cleanID(skeleton.BehaviorNodeID) == "" {
		return &SkeletonIncompleteError{SkeletonID: skeleton.ID, Category: "provenance",
			Detail: "skeleton names no business rule or no behavior node it was derived from"}
	}
	if len(skeleton.UnitIDs) == 0 {
		return &SkeletonIncompleteError{SkeletonID: skeleton.ID, Category: "units",
			Detail: "skeleton names no realizing behavior unit"}
	}
	categories := []struct {
		label    string
		elements []SkeletonElement
	}{
		{"signature", skeleton.Signature},
		{"effects", skeleton.Effects},
		{"failure cases", skeleton.FailureCases},
		{"resource limits", skeleton.ResourceLimits},
	}
	for _, category := range categories {
		if len(category.elements) == 0 {
			return &SkeletonIncompleteError{SkeletonID: skeleton.ID, Category: category.label,
				Detail: "category is empty; the reviewed frontier must state an obligation or an explicit None"}
		}
		for _, element := range category.elements {
			if strings.TrimSpace(element.Statement) == "" {
				return &SkeletonIncompleteError{SkeletonID: skeleton.ID, Category: category.label,
					Detail: "an element carries no statement"}
			}
		}
	}
	return nil
}

// GenerateSourceContractSkeletons derives one SourceContractSkeleton per
// (business rule, behavior node) pair DeriveVerificationGraph's trace
// reaches, refusing outright when construction has already started. See the
// package doc comment for the full discipline.
func GenerateSourceContractSkeletons(
	graph Graph, semantics ProgramSemanticsSpecification, declarations LeafDeclarations,
) ([]SourceContractSkeleton, error) {
	if ConstructionStarted(graph) {
		return nil, ErrSkeletonAfterConstruction
	}
	derivation, err := DeriveVerificationGraph(graph, declarations)
	if err != nil {
		return nil, err
	}

	type groupKey struct{ rule, node string }
	groups := map[groupKey][]VerificationLeaf{}
	var order []groupKey
	for _, leaf := range derivation.Leaves {
		key := groupKey{leaf.BusinessRuleID, leaf.BehaviorNodeID}
		if _, seen := groups[key]; !seen {
			order = append(order, key)
		}
		groups[key] = append(groups[key], leaf)
	}
	sort.Slice(order, func(i, j int) bool {
		if order[i].rule != order[j].rule {
			return order[i].rule < order[j].rule
		}
		return order[i].node < order[j].node
	})

	nodesByID := map[string]Node{}
	for _, node := range graph.Nodes {
		nodesByID[node.ID] = node
	}
	relationsByID := map[string]SemanticRelation{}
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted || node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			relationsByID[relation.ID] = relation
		}
	}

	var skeletons []SourceContractSkeleton
	for _, key := range order {
		node, ok := nodesByID[key.node]
		if !ok || node.Behavior == nil {
			continue
		}

		var unitIDs []string
		var signature []SkeletonElement
		relationsBound := map[string]bool{}
		for _, unit := range node.Behavior.Units {
			boundAny := false
			for _, relationID := range unit.SemanticRelationIDs {
				relation, resolved := relationsByID[relationID]
				if !resolved {
					continue
				}
				boundAny = true
				if !relationsBound[relation.ID] {
					relationsBound[relation.ID] = true
					signature = append(signature, SkeletonElement{
						ID: relation.ID,
						Statement: fmt.Sprintf(
							"behavior unit %q must realize relation %q (%s)",
							unit.ID, relation.ID, relation.Kind),
						LeafID: relation.ID,
					})
				}
			}
			if boundAny {
				unitIDs = append(unitIDs, unit.ID)
			}
		}
		if len(unitIDs) == 0 {
			// This business rule reached no resolvable relation at this node;
			// DeriveVerificationGraph already names it in derivation.Untested.
			// A skeleton with no realizing unit would fail
			// ValidateSourceContractSkeleton immediately, so it is not worth
			// constructing one -- there is nothing yet to fill.
			continue
		}
		sort.Strings(unitIDs)
		sort.Slice(signature, func(i, j int) bool { return signature[i].ID < signature[j].ID })

		sourceIDs := map[string]bool{}
		for relationID := range relationsBound {
			relation := relationsByID[relationID]
			if relation.SubjectSourceID != "" {
				sourceIDs[relation.SubjectSourceID] = true
			}
			for _, sourceID := range relation.SourceIDs {
				sourceIDs[sourceID] = true
			}
		}
		var effects []SkeletonElement
		for _, effect := range semantics.Effects {
			if sourceIDs[effect.SourceID] || sourceIDs[effect.TargetID] {
				effects = append(effects, SkeletonElement{
					ID: effect.ID,
					Statement: fmt.Sprintf(
						"grounding relation(s) license semantic effect %q (%s) on %q",
						effect.ID, effect.Kind, effect.TargetID),
					LeafID: effect.ID,
				})
			}
		}
		if len(effects) == 0 {
			effects = []SkeletonElement{{
				Statement: "None: no declared semantic effect is grounded by this behavior's relations.",
			}}
		} else {
			sort.Slice(effects, func(i, j int) bool { return effects[i].ID < effects[j].ID })
		}

		var failureCases, resourceLimits []SkeletonElement
		for _, leaf := range groups[key] {
			switch leaf.Kind {
			case LeafFailurePath, LeafEdgeCase:
				failureCases = append(failureCases, SkeletonElement{ID: leaf.ID, Statement: leaf.Statement, LeafID: leaf.ID})
			case LeafResourceExpectation:
				resourceLimits = append(resourceLimits, SkeletonElement{ID: leaf.ID, Statement: leaf.Statement, LeafID: leaf.ID})
			}
		}
		sort.Slice(failureCases, func(i, j int) bool { return failureCases[i].ID < failureCases[j].ID })
		sort.Slice(resourceLimits, func(i, j int) bool { return resourceLimits[i].ID < resourceLimits[j].ID })
		if len(failureCases) == 0 {
			// controlNodeLeaves emits a failure-path leaf for every resolved
			// relation, so this is defensive rather than reachable from the
			// trace as it exists today; stated explicitly rather than left to
			// ValidateSourceContractSkeleton's opaque refusal.
			failureCases = []SkeletonElement{{Statement: "None: no failure-path leaf was derived for this behavior."}}
		}
		if len(resourceLimits) == 0 {
			resourceLimits = []SkeletonElement{{
				Statement: "None: no resource-limit declaration was supplied for this behavior node; " +
					"declare one via LeafDeclarations.ResourceLimits before implementation if a bound applies.",
			}}
		}

		skeleton := SourceContractSkeleton{
			ID:             skeletonID(key.rule, key.node),
			BusinessRuleID: key.rule,
			BehaviorNodeID: key.node,
			UnitIDs:        unitIDs,
			Signature:      signature,
			Effects:        effects,
			FailureCases:   failureCases,
			ResourceLimits: resourceLimits,
		}
		if err := ValidateSourceContractSkeleton(skeleton); err != nil {
			return nil, err
		}
		skeletons = append(skeletons, skeleton)
	}
	return skeletons, nil
}

func skeletonID(businessRuleID, behaviorNodeID string) string {
	sum := sha256.Sum256([]byte("source-contract-skeleton|" + businessRuleID + "|" + behaviorNodeID))
	return "skeleton:" + hex.EncodeToString(sum[:8])
}

// ImplementedContractEvidence is the minimal shape of what a synthesized
// declaration's measured facts can supply about a skeleton it claims to
// fill. A caller (typically internal/coordinator, over its own
// producedFunction/marker facts) constructs this without this package
// needing to import coordinator types.
type ImplementedContractEvidence struct {
	// UnitIDs is every behavior-unit ID the implementation's own
	// //codeflux:behavior-unit markers (R38-SPINE-001) bind to.
	UnitIDs []string
	// RealizedRelationIDs is every semantic-relation ID the implementation
	// claims to realize.
	RealizedRelationIDs []string
	// Effects is the effect tokens the implementation was observed to
	// reach.
	Effects []string
	Pure    bool
	// AcknowledgedFailureLeafIDs and AcknowledgedResourceLeafIDs are the
	// verification-leaf IDs the implementation (or its accompanying tests)
	// declares it has addressed.
	AcknowledgedFailureLeafIDs  []string
	AcknowledgedResourceLeafIDs []string
}

// SkeletonDivergenceError is returned by CheckImplementationAgainstSkeleton
// naming exactly which obligation the implementation failed to realize.
type SkeletonDivergenceError struct {
	SkeletonID string
	Detail     string
}

func (err *SkeletonDivergenceError) Error() string {
	return fmt.Sprintf("implementation diverges from source-contract skeleton %q: %s", err.SkeletonID, err.Detail)
}

// CheckImplementationAgainstSkeleton checks evidence -- what a synthesized
// implementation claims about itself -- against every obligation skeleton
// carries. It is the "fill/realize" half of R38-SPINE-002: a skeleton is
// worth generating only if a filled implementation can be checked against
// it and a divergent one caught, and this is that check.
func CheckImplementationAgainstSkeleton(skeleton SourceContractSkeleton, evidence ImplementedContractEvidence) error {
	if err := ValidateSourceContractSkeleton(skeleton); err != nil {
		return err
	}
	for _, unitID := range skeleton.UnitIDs {
		if !containsString(evidence.UnitIDs, unitID) {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"behavior unit %q is required by the skeleton but the implementation names no realizing unit", unitID)}
		}
	}
	for _, element := range skeleton.Signature {
		if element.LeafID == "" {
			continue
		}
		if !containsString(evidence.RealizedRelationIDs, element.LeafID) {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"relation %q is named by the skeleton's signature but the implementation does not claim to realize it", element.LeafID)}
		}
	}

	effectsDeclaredNone := len(skeleton.Effects) == 1 && skeleton.Effects[0].LeafID == ""
	if effectsDeclaredNone {
		if len(evidence.Effects) > 0 || !evidence.Pure {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"skeleton declares no grounded effect but the implementation reports effect(s) %v (pure=%t)",
				evidence.Effects, evidence.Pure)}
		}
	} else {
		if len(evidence.Effects) == 0 {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"skeleton declares %d grounded effect obligation(s) but the implementation reports none",
				len(skeleton.Effects))}
		}
	}

	for _, element := range skeleton.FailureCases {
		if element.LeafID == "" {
			continue
		}
		if !containsString(evidence.AcknowledgedFailureLeafIDs, element.LeafID) {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"failure case %q is required by the skeleton but is not acknowledged by the implementation or its tests", element.LeafID)}
		}
	}
	for _, element := range skeleton.ResourceLimits {
		if element.LeafID == "" {
			continue
		}
		if !containsString(evidence.AcknowledgedResourceLeafIDs, element.LeafID) {
			return &SkeletonDivergenceError{SkeletonID: skeleton.ID, Detail: fmt.Sprintf(
				"resource limit %q is required by the skeleton but is not acknowledged by the implementation or its tests", element.LeafID)}
		}
	}
	return nil
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
