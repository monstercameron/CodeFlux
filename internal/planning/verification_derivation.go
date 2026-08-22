package planning

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
)

// PIPE-139cr. TODOS.md names this ticket's job verbatim: "Derive the
// verification graph before construction. Trace business rules through
// program behaviors and behavior/control nodes into examples, edge cases,
// properties, failure paths, mutation classes, complexity expectations, and
// resource expectations, then compile those obligations into plan-bound
// validation work. Verification must not be rediscovered only after
// implementation."
//
// That sentence names exactly seven terminal leaf kinds -- examples, edge
// cases, properties, failure paths, mutation classes, complexity
// expectations, and resource expectations -- not eight; this file's
// VerificationLeafKind enum has seven members because the governing ticket
// text (TODOS.md, which AGENTS.md names authoritative for "what order" and,
// where source and plan disagree about intent, the plan wins) does.
//
// The trace this file walks is: business rule (an active, ClaimIntent
// Obligation -- graph.go's own representation of a business rule, reused
// rather than duplicated) -> program behavior (one BehaviorUnit inside an
// accepted BehaviorSpecification node whose ContractObligationIDs names the
// rule -- ContractObligationIDs is exactly graph.go's existing
// rule-to-behavior grounding link, not a new edge kind) -> behavior/control
// node (one SemanticRelation the unit's SemanticRelationIDs names -- the
// finest-grained control/data node graph.go's semantics phase already
// models) -> the seven leaf kinds.
//
// "BEFORE construction" is the load-bearing word in the ticket, and it is
// made structural rather than advisory: DeriveVerificationGraph refuses
// outright, returning ErrVerificationGraphAfterConstruction, the moment the
// graph it is asked to derive from already contains one accepted execution
// node. A verification graph derived after code exists can be shaped by
// that code -- exactly the independence failure the ticket exists to
// prevent -- so that ordering is refused, not merely discouraged.
//
// A business rule that grounds no behavior, or grounds a behavior with no
// resolvable semantic relation, reaches zero leaves. That is the untested
// rule this graph exists to expose, and it is surfaced by name in
// VerificationDerivation.Untested rather than silently omitted.
//
// Composition, per the wave-2 fan-out note for this ticket: the
// mutation-class leaf is produced by mutation_classification.go's
// DeriveMutationOperators over the relations grounding one program
// behavior, and the resource-expectation leaf is produced by
// resource_domain_obligations.go's CompileResourceDomainObligations over
// caller-declared limits for that same behavior. Neither is reimplemented
// here.
//
// Deliberate scope boundary: this file does not require graph.Validate()
// to succeed on its input graph. graph.go's Validate is the adaptive
// planning DAG's own closed-world node/edge invariant -- a distinct,
// independently versioned concern from tracing business rules to
// verification leaves. Requiring the former here would collapse two
// schemas that should be free to evolve independently, which is exactly the
// coupling the wave-2 REUSE guidance steers away from. Instead this file
// performs its own minimal structural checks: a graph must carry an
// identity and schema version, and must name at least one active
// ClaimIntent obligation to trace.

// VerificationLeafKind names one of the seven terminal obligation shapes
// PIPE-139cr's ticket text names verbatim.
type VerificationLeafKind string

const (
	LeafExample               VerificationLeafKind = "example"
	LeafEdgeCase              VerificationLeafKind = "edge-case"
	LeafProperty              VerificationLeafKind = "property"
	LeafFailurePath           VerificationLeafKind = "failure-path"
	LeafMutationClass         VerificationLeafKind = "mutation-class"
	LeafComplexityExpectation VerificationLeafKind = "complexity-expectation"
	LeafResourceExpectation   VerificationLeafKind = "resource-expectation"
)

// verificationLeafKindOrder fixes the seven kinds' canonical order, used by
// Valid's membership check and to keep any caller-facing enumeration
// deterministic regardless of derivation order.
var verificationLeafKindOrder = []VerificationLeafKind{
	LeafExample, LeafEdgeCase, LeafProperty, LeafFailurePath,
	LeafMutationClass, LeafComplexityExpectation, LeafResourceExpectation,
}

// Valid reports whether kind is one of the seven leaf kinds this file
// derives. Nothing in this package ever produces a value outside this set.
func (kind VerificationLeafKind) Valid() bool {
	return slices.Contains(verificationLeafKindOrder, kind)
}

// ErrVerificationGraphAfterConstruction is returned by DeriveVerificationGraph
// the moment its input graph already carries an accepted execution node.
// See this file's package doc comment for why that ordering is refused
// structurally rather than merely discouraged.
var ErrVerificationGraphAfterConstruction = errors.New(
	"planning: verification graph must be derived before construction; " +
		"the graph already contains an accepted execution node")

// ConstructionStarted reports whether graph already carries at least one
// accepted execution node -- i.e. whether implementation work has begun.
// DeriveVerificationGraph refuses to run once this is true; exported so a
// caller can check the same condition before even attempting a derivation.
func ConstructionStarted(graph Graph) bool {
	for _, node := range graph.Nodes {
		if node.Kind == NodeExecution && node.State == NodeAccepted {
			return true
		}
	}
	return false
}

// ComplexityExpectationDeclaration is one caller-declared time/space bound
// for a program behavior. Like a resource-domain limit, a complexity bound
// is a fact declared by an upstream typed artifact (architecture or
// semantics authority), not something mechanically inferable from a
// relation's free-form Kind tag -- so, mirroring
// resource_domain_obligations.go's ResourceLimitDeclaration, it arrives as
// explicit caller input rather than being guessed.
type ComplexityExpectationDeclaration struct {
	// Dimension names what is bounded: "time", "space", or a
	// caller-defined equivalent.
	Dimension string
	// Bound is the declared bound's free-text notation (for example
	// "O(n log n)").
	Bound string
	// Authority is who is making this claim, reusing the planning graph's
	// existing AuthorityClass.
	Authority AuthorityClass
	// Detail is free-text elaboration folded into the leaf's Statement.
	Detail string
}

func (declaration ComplexityExpectationDeclaration) valid() bool {
	return strings.TrimSpace(declaration.Dimension) != "" &&
		strings.TrimSpace(declaration.Bound) != "" &&
		validAuthority(declaration.Authority)
}

// LeafDeclarations is the caller-declared input for the two leaf kinds that
// cannot be mechanically invented from a relation's Kind tag alone: resource
// expectations and complexity expectations. Both are keyed by the ID of the
// accepted graph Node carrying the BehaviorSpecification the declaration
// applies to.
type LeafDeclarations struct {
	ResourceLimits         map[string][]ResourceLimitDeclaration
	ComplexityExpectations map[string][]ComplexityExpectationDeclaration
}

// VerificationLeaf is one obligation-shaped terminal produced by the trace.
// BusinessRuleID, BehaviorNodeID, and ControlNodeID are the round-trip
// path back to exactly the business rule, program behavior, and
// behavior/control node this leaf was derived from.
type VerificationLeaf struct {
	ID                    string
	Kind                  VerificationLeafKind
	BusinessRuleID        string
	BehaviorNodeID        string
	ControlNodeID         string
	Statement             string
	MutationOperator      DomainMutationOperator            // set only when Kind == LeafMutationClass
	ResourceObligation    *ResourceDomainObligation         // set only when Kind == LeafResourceExpectation
	ComplexityExpectation *ComplexityExpectationDeclaration // set only when Kind == LeafComplexityExpectation
}

// UntestedBusinessRule names one business-rule obligation whose trace
// reached zero leaves -- the defect this graph exists to expose, made
// detectable and named rather than silently absent from the output.
type UntestedBusinessRule struct {
	BusinessRuleID string
	Reason         string
}

// VerificationDerivation is DeriveVerificationGraph's result: every leaf
// reached by every traced business rule, plus every business rule whose
// trace reached none.
type VerificationDerivation struct {
	Leaves   []VerificationLeaf
	Untested []UntestedBusinessRule
}

// DeriveVerificationGraph traces every active, ClaimIntent business-rule
// obligation in graph through the program behaviors and behavior/control
// nodes that ground it into the seven leaf kinds this file derives. See the
// package doc comment above for the full trace shape, the before-
// construction refusal, and the deliberate scope boundary around
// graph.Validate().
func DeriveVerificationGraph(graph Graph, declarations LeafDeclarations) (VerificationDerivation, error) {
	if graph.SchemaVersion != GraphSchemaVersion || cleanID(graph.ID) == "" {
		return VerificationDerivation{}, errors.New("derive verification graph: graph carries no identity")
	}
	if ConstructionStarted(graph) {
		return VerificationDerivation{}, ErrVerificationGraphAfterConstruction
	}

	relations := map[string]SemanticRelation{}
	for _, node := range graph.Nodes {
		if node.State != NodeAccepted || node.Semantics == nil {
			continue
		}
		for _, relation := range node.Semantics.Relations {
			relations[relation.ID] = relation
		}
	}

	var rules []Obligation
	for _, obligation := range graph.Obligations {
		if obligation.State == ObligationActive && obligation.Claim == ClaimIntent {
			rules = append(rules, obligation)
		}
	}
	if len(rules) == 0 {
		return VerificationDerivation{}, errors.New("derive verification graph: graph names no active business-rule obligation to trace")
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })

	var behaviorNodes []Node
	for _, node := range graph.Nodes {
		if node.State == NodeAccepted && node.Behavior != nil {
			behaviorNodes = append(behaviorNodes, node)
		}
	}
	sort.Slice(behaviorNodes, func(i, j int) bool { return behaviorNodes[i].ID < behaviorNodes[j].ID })

	result := VerificationDerivation{}
	for _, rule := range rules {
		leaves, err := traceBusinessRule(rule, behaviorNodes, relations, declarations)
		if err != nil {
			return VerificationDerivation{}, err
		}
		if len(leaves) == 0 {
			result.Untested = append(result.Untested, UntestedBusinessRule{
				BusinessRuleID: rule.ID,
				Reason: "no accepted program behavior grounds this business rule in " +
					"BehaviorSpecification.ContractObligationIDs, or the grounding behavior " +
					"names no resolvable semantic relation -- this rule is untested",
			})
			continue
		}
		result.Leaves = append(result.Leaves, leaves...)
	}
	sort.Slice(result.Leaves, func(i, j int) bool { return result.Leaves[i].ID < result.Leaves[j].ID })
	sort.Slice(result.Untested, func(i, j int) bool { return result.Untested[i].BusinessRuleID < result.Untested[j].BusinessRuleID })
	return result, nil
}

// traceBusinessRule walks every accepted program behavior grounding rule
// (via ContractObligationIDs) into its behavior/control nodes (the
// SemanticRelations its units name) and the leaves each control node and
// each behavior as a whole licenses.
func traceBusinessRule(rule Obligation, behaviorNodes []Node, relations map[string]SemanticRelation, declarations LeafDeclarations) ([]VerificationLeaf, error) {
	var leaves []VerificationLeaf
	for _, behaviorNode := range behaviorNodes {
		if !slices.Contains(behaviorNode.Behavior.ContractObligationIDs, rule.ID) {
			continue
		}
		var boundRelations []SemanticRelation
		for _, unit := range behaviorNode.Behavior.Units {
			for _, relationID := range unit.SemanticRelationIDs {
				relation, ok := relations[relationID]
				if !ok {
					continue
				}
				boundRelations = append(boundRelations, relation)
				controlNodeID := behaviorNode.ID + "/" + unit.ID + "/" + relation.ID
				leaves = append(leaves, controlNodeLeaves(rule.ID, behaviorNode.ID, controlNodeID, unit, relation)...)
			}
		}
		if len(boundRelations) == 0 {
			continue
		}

		var resourceObligations []ResourceDomainObligation
		if declared := declarations.ResourceLimits[behaviorNode.ID]; len(declared) > 0 {
			compiled, err := CompileResourceDomainObligations(behaviorNode.ID, declared)
			if err != nil {
				return nil, fmt.Errorf("derive verification graph: resource expectations for %q: %w", behaviorNode.ID, err)
			}
			resourceObligations = compiled
		}
		for index := range resourceObligations {
			obligation := resourceObligations[index]
			leaves = append(leaves, VerificationLeaf{
				ID:                 verificationLeafID(rule.ID, behaviorNode.ID, LeafResourceExpectation, string(obligation.Kind)),
				Kind:               LeafResourceExpectation,
				BusinessRuleID:     rule.ID,
				BehaviorNodeID:     behaviorNode.ID,
				ControlNodeID:      behaviorNode.ID,
				Statement:          obligation.Obligation.Statement,
				ResourceObligation: &resourceObligations[index],
			})
		}

		operators := DeriveMutationOperators(boundRelations, resourceObligations)
		for _, operator := range operators {
			leaves = append(leaves, VerificationLeaf{
				ID:               verificationLeafID(rule.ID, behaviorNode.ID, LeafMutationClass, string(operator)),
				Kind:             LeafMutationClass,
				BusinessRuleID:   rule.ID,
				BehaviorNodeID:   behaviorNode.ID,
				ControlNodeID:    behaviorNode.ID,
				Statement:        fmt.Sprintf("mutation class %q is licensed by the semantic relations grounding this business rule", operator),
				MutationOperator: operator,
			})
		}

		for _, declaration := range declarations.ComplexityExpectations[behaviorNode.ID] {
			if !declaration.valid() {
				return nil, fmt.Errorf("derive verification graph: complexity expectation for %q is malformed", behaviorNode.ID)
			}
			decl := declaration
			leaves = append(leaves, VerificationLeaf{
				ID:                    verificationLeafID(rule.ID, behaviorNode.ID, LeafComplexityExpectation, declaration.Dimension),
				Kind:                  LeafComplexityExpectation,
				BusinessRuleID:        rule.ID,
				BehaviorNodeID:        behaviorNode.ID,
				ControlNodeID:         behaviorNode.ID,
				Statement:             fmt.Sprintf("%s complexity must stay within %s", declaration.Dimension, declaration.Bound),
				ComplexityExpectation: &decl,
			})
		}
	}
	return leaves, nil
}

// relationLeafKeywords maps a substring this function recognizes inside a
// SemanticRelation.Kind tag to the additional leaf kind its presence
// licenses, beyond the example and failure-path leaves every control node
// always produces. Mirrors mutation_classification.go's
// relationOperatorKeywords in spirit: a relation kind this map does not
// recognize licenses no additional leaf rather than being guessed into one.
var relationLeafKeywords = map[string]VerificationLeafKind{
	"boundary":    LeafEdgeCase,
	"threshold":   LeafEdgeCase,
	"limit":       LeafEdgeCase,
	"empty":       LeafEdgeCase,
	"zero":        LeafEdgeCase,
	"state-flow":  LeafProperty,
	"invariant":   LeafProperty,
	"objective":   LeafProperty,
	"constraint":  LeafProperty,
	"feasibility": LeafProperty,
}

// controlNodeLeaves derives the leaves one behavior/control node (relation)
// licenses on its own: an example and a failure path always, plus an edge
// case or property when the relation's Kind matches relationLeafKeywords.
func controlNodeLeaves(ruleID, behaviorNodeID, controlNodeID string, unit BehaviorUnit, relation SemanticRelation) []VerificationLeaf {
	leaves := []VerificationLeaf{
		{
			ID: verificationLeafID(ruleID, controlNodeID, LeafExample, relation.ID), Kind: LeafExample,
			BusinessRuleID: ruleID, BehaviorNodeID: behaviorNodeID, ControlNodeID: controlNodeID,
			Statement: fmt.Sprintf("behavior unit %q (%s) exercised through relation %q needs a passing worked example", unit.ID, unit.Class, relation.Kind),
		},
		{
			ID: verificationLeafID(ruleID, controlNodeID, LeafFailurePath, relation.ID), Kind: LeafFailurePath,
			BusinessRuleID: ruleID, BehaviorNodeID: behaviorNodeID, ControlNodeID: controlNodeID,
			Statement: fmt.Sprintf("behavior unit %q (%s) exercised through relation %q needs a covered failure path", unit.ID, unit.Class, relation.Kind),
		},
	}
	lowered := strings.ToLower(relation.Kind)
	seen := map[VerificationLeafKind]bool{}
	var matchedKeywords []string
	for keyword := range relationLeafKeywords {
		if strings.Contains(lowered, keyword) {
			matchedKeywords = append(matchedKeywords, keyword)
		}
	}
	sort.Strings(matchedKeywords)
	for _, keyword := range matchedKeywords {
		kind := relationLeafKeywords[keyword]
		if seen[kind] {
			continue
		}
		seen[kind] = true
		leaves = append(leaves, VerificationLeaf{
			ID: verificationLeafID(ruleID, controlNodeID, kind, relation.ID), Kind: kind,
			BusinessRuleID: ruleID, BehaviorNodeID: behaviorNodeID, ControlNodeID: controlNodeID,
			Statement: fmt.Sprintf("relation %q (%s) licenses a %s obligation on behavior unit %q", relation.ID, relation.Kind, kind, unit.ID),
		})
	}
	sort.Slice(leaves, func(i, j int) bool { return leaves[i].ID < leaves[j].ID })
	return leaves
}

// verificationLeafID derives a stable ID from what the leaf is about,
// matching the derived-not-minted identity discipline
// resourceDomainObligationID already uses: raising the same leaf twice
// collides on its own key rather than producing a second answer.
func verificationLeafID(ruleID, subjectID string, kind VerificationLeafKind, discriminator string) string {
	sum := sha256.Sum256([]byte("verify-leaf|" + ruleID + "|" + subjectID + "|" + string(kind) + "|" + discriminator))
	return "vleaf:" + hex.EncodeToString(sum[:8])
}
