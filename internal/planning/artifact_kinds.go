package planning

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// PIPE-139cp. The planning DAG (graph.go, R38-DECOMP-001 and neighbors)
// already carries phase-specific specifications inside one shared Node
// union type. That union is convenient for the compiler, but it is not what
// PIPE-139cp asks for: seven authoritative artifacts, separated by
// abstraction, each with its own schema, stable IDs, explicit provenance,
// upstream obligation references, and no authority outside its own layer --
// checkable on its own terms without opening a sibling artifact's internals.
// This file is that separation. It wraps the existing phase specification
// types (InterfaceSpecification, ProgramSemanticsSpecification, ...) rather
// than re-deriving them, and adds the one artifact family the graph never
// gave its own schema: business/intent, which today lives as bare
// Obligation.Statement text.

// ArtifactKind is PIPE-139cp's closed vocabulary of planning-artifact
// abstractions. It is closed: ValidArtifactKind refuses anything not in this
// list rather than accepting arbitrary caller-supplied strings as a kind.
type ArtifactKind string

const (
	ArtifactBusinessIntent          ArtifactKind = "business-intent"
	ArtifactInteraction             ArtifactKind = "interaction"
	ArtifactProgramSemantics        ArtifactKind = "program-semantics"
	ArtifactArchitectureBoundaries  ArtifactKind = "architecture-boundaries"
	ArtifactBehaviorDecomposition   ArtifactKind = "behavior-decomposition"
	ArtifactVerificationObligations ArtifactKind = "verification-obligations"
	ArtifactExecutionRouting        ArtifactKind = "execution-routing"
)

// AllArtifactKinds enumerates the closed set in a stable order matching the
// ticket's own listing: business/intent, interaction, program semantics,
// architecture/boundaries, behavior decomposition, verification
// obligations, execution routing.
func AllArtifactKinds() []ArtifactKind {
	return []ArtifactKind{
		ArtifactBusinessIntent,
		ArtifactInteraction,
		ArtifactProgramSemantics,
		ArtifactArchitectureBoundaries,
		ArtifactBehaviorDecomposition,
		ArtifactVerificationObligations,
		ArtifactExecutionRouting,
	}
}

// Valid reports whether kind is a member of the closed vocabulary.
func (kind ArtifactKind) Valid() bool {
	return slices.Contains(AllArtifactKinds(), kind)
}

// Optional reports whether a plan may validly omit this kind entirely.
// PIPE-139cp marks interaction optional; every other kind is required on
// every plan.
func (kind ArtifactKind) Optional() bool {
	return kind == ArtifactInteraction
}

// ArtifactSchemaVersion is bumped whenever a per-kind payload's structural
// contract changes in a way that is not backward compatible.
const ArtifactSchemaVersion uint32 = 1

// ArtifactKindError is returned when a kind outside the closed vocabulary
// is presented to the planning-artifact model.
type ArtifactKindError struct {
	Kind ArtifactKind
}

func (err *ArtifactKindError) Error() string {
	return fmt.Sprintf("planning artifact: kind %q is not one of the seven authoritative abstractions", string(err.Kind))
}

// ArtifactShapeError is returned when an artifact's Payload does not agree
// with its declared Kind: either the matching typed field is unset, or a
// field belonging to a different kind is set. Business intent must not
// carry a Go implementation choice and architecture must not carry
// intent-restating prose; this is the structural half of that rule -- a
// business-intent artifact simply has no field capable of holding an
// architecture decision, and vice versa.
type ArtifactShapeError struct {
	Kind   ArtifactKind
	Detail string
}

func (err *ArtifactShapeError) Error() string {
	return fmt.Sprintf("planning artifact: kind %q payload shape is invalid: %s", string(err.Kind), err.Detail)
}

// ArtifactSelfContainmentError is returned when checking an artifact would
// require reaching into a sibling artifact's internals: the payload
// references an external ID that the artifact never declared as a source it
// depends on. PIPE-139cp requires every artifact to "stand on its own" --
// concretely, every ID an artifact's payload points at outside of what it
// mints itself must appear in that artifact's own declared
// UpstreamObligationIDs or ExternalCatalogIDs, so a checker never has to
// open another artifact's structs to know what the reference even is.
type ArtifactSelfContainmentError struct {
	ArtifactID  string
	Kind        ArtifactKind
	ReferenceID string
}

func (err *ArtifactSelfContainmentError) Error() string {
	return fmt.Sprintf("planning artifact %q (%s): reference %q is not declared in the artifact's own upstream or catalog IDs; checking it would require reaching into a sibling artifact's internals",
		err.ArtifactID, string(err.Kind), err.ReferenceID)
}

// BusinessIntentStatement is one atomic business/intent claim: what is
// wanted and why, in natural language. It has no field capable of carrying
// a Go implementation choice -- that is the point.
type BusinessIntentStatement struct {
	ID        string
	Statement string
	Rationale string
}

// BusinessIntentPayload is the ArtifactBusinessIntent schema.
type BusinessIntentPayload struct {
	Statements []BusinessIntentStatement
}

// ExecutionRoutingPayload is the ArtifactExecutionRouting schema: the
// existing per-unit ExecutionSpecification (compiler.go), gathered as one
// standalone artifact rather than scattered across execution nodes.
type ExecutionRoutingPayload struct {
	Units []ExecutionSpecification
}

// PlanningArtifactPayload is the closed, phase-specific schema union. In a
// valid artifact exactly one field is set, and it is the field named by
// Kind -- ValidatePlanningArtifact enforces both halves of that.
type PlanningArtifactPayload struct {
	BusinessIntent   *BusinessIntentPayload
	Interaction      *InterfaceSpecification
	ProgramSemantics *ProgramSemanticsSpecification
	Architecture     *ArchitectureSpecification
	Behavior         *BehaviorSpecification
	Verification     *VerificationSpecification
	Execution        *ExecutionRoutingPayload
}

// PlanningArtifact is one authoritative planning artifact at exactly one
// PIPE-139cp abstraction layer. UpstreamObligationIDs is the sanctioned
// channel by which an artifact may point at an obligation raised outside
// itself; ExternalCatalogIDs additionally declares non-obligation external
// IDs (for example interaction-phase evidence source IDs a semantics
// artifact's SourceID fields point at) that this artifact depends on but
// did not mint. Any reference the payload carries that is not covered by
// one of those two declarations, or by an ID the payload mints itself, is
// refused by ValidatePlanningArtifact as reaching into a sibling's
// internals.
type PlanningArtifact struct {
	ID                    string
	Kind                  ArtifactKind
	SchemaVersion         uint32
	Authority             AuthorityClass
	UpstreamObligationIDs []string
	ProducedObligationIDs []string
	ExternalCatalogIDs    []string
	Payload               PlanningArtifactPayload
}

var goSourceTokenPattern = regexp.MustCompile(`\b(func|package|import|struct|interface|:=|chan\s+|go\s+func)\b`)

// ValidatePlanningArtifact checks artifact entirely against its own fields:
// no other artifact needs to be loaded to run this check. That is what
// "stands on its own" means operationally.
func ValidatePlanningArtifact(artifact PlanningArtifact) error {
	if !artifact.Kind.Valid() {
		return &ArtifactKindError{Kind: artifact.Kind}
	}
	if cleanID(artifact.ID) == "" {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "artifact carries no ID"}
	}
	if artifact.SchemaVersion != ArtifactSchemaVersion {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "artifact schema version does not match the current per-kind contract"}
	}
	if !validAuthority(artifact.Authority) {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "artifact carries no valid authority class"}
	}
	if artifact.Kind != ArtifactBusinessIntent && len(artifact.UpstreamObligationIDs) == 0 {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "non-root artifact declares no upstream obligation reference"}
	}
	if hasDuplicateStrings(artifact.UpstreamObligationIDs) || hasDuplicateStrings(artifact.ProducedObligationIDs) ||
		hasDuplicateStrings(artifact.ExternalCatalogIDs) {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "artifact repeats a declared ID"}
	}

	populated := 0
	payload := artifact.Payload
	if payload.BusinessIntent != nil {
		populated++
	}
	if payload.Interaction != nil {
		populated++
	}
	if payload.ProgramSemantics != nil {
		populated++
	}
	if payload.Architecture != nil {
		populated++
	}
	if payload.Behavior != nil {
		populated++
	}
	if payload.Verification != nil {
		populated++
	}
	if payload.Execution != nil {
		populated++
	}
	if populated != 1 {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "exactly one per-kind payload field must be set"}
	}

	var matches bool
	switch artifact.Kind {
	case ArtifactBusinessIntent:
		matches = payload.BusinessIntent != nil
	case ArtifactInteraction:
		matches = payload.Interaction != nil
	case ArtifactProgramSemantics:
		matches = payload.ProgramSemantics != nil
	case ArtifactArchitectureBoundaries:
		matches = payload.Architecture != nil
	case ArtifactBehaviorDecomposition:
		matches = payload.Behavior != nil
	case ArtifactVerificationObligations:
		matches = payload.Verification != nil
	case ArtifactExecutionRouting:
		matches = payload.Execution != nil
	}
	if !matches {
		return &ArtifactShapeError{Kind: artifact.Kind, Detail: "populated payload field does not match declared kind"}
	}

	if payload.BusinessIntent != nil {
		if len(payload.BusinessIntent.Statements) == 0 {
			return &ArtifactShapeError{Kind: artifact.Kind, Detail: "business intent declares no statements"}
		}
		for _, statement := range payload.BusinessIntent.Statements {
			if cleanID(statement.ID) == "" || strings.TrimSpace(statement.Statement) == "" {
				return &ArtifactShapeError{Kind: artifact.Kind, Detail: "business intent statement is incomplete"}
			}
			if goSourceTokenPattern.MatchString(statement.Statement) || goSourceTokenPattern.MatchString(statement.Rationale) {
				return &ArtifactShapeError{Kind: artifact.Kind, Detail: "business intent statement carries a Go implementation choice"}
			}
		}
	}

	declared := declaredExternalIDs(artifact)
	minted := mintedIDs(artifact.Kind, payload)
	for _, reference := range externalReferenceIDs(artifact.Kind, payload) {
		if minted[reference] {
			continue
		}
		if declared[reference] {
			continue
		}
		return &ArtifactSelfContainmentError{ArtifactID: artifact.ID, Kind: artifact.Kind, ReferenceID: reference}
	}
	return nil
}

func declaredExternalIDs(artifact PlanningArtifact) map[string]bool {
	set := make(map[string]bool, len(artifact.UpstreamObligationIDs)+len(artifact.ExternalCatalogIDs))
	for _, id := range artifact.UpstreamObligationIDs {
		set[id] = true
	}
	for _, id := range artifact.ExternalCatalogIDs {
		set[id] = true
	}
	return set
}

// mintedIDs returns every ID a payload produces itself, so a reference to
// one of its own IDs is never mistaken for an external reference.
func mintedIDs(kind ArtifactKind, payload PlanningArtifactPayload) map[string]bool {
	set := map[string]bool{}
	switch kind {
	case ArtifactProgramSemantics:
		spec := payload.ProgramSemantics
		if spec == nil {
			return set
		}
		for _, entity := range spec.Entities {
			set[entity.ID] = true
		}
		for _, transition := range spec.Transitions {
			set[transition.ID] = true
		}
		for _, effect := range spec.Effects {
			set[effect.ID] = true
		}
		for _, invariant := range spec.Invariants {
			set[invariant.ID] = true
		}
		for _, relation := range spec.Relations {
			set[relation.ID] = true
		}
	case ArtifactArchitectureBoundaries:
		spec := payload.Architecture
		if spec == nil {
			return set
		}
		for _, component := range spec.Components {
			set[component.ID] = true
		}
		for _, boundary := range spec.Boundaries {
			set[boundary.ID] = true
		}
	case ArtifactBehaviorDecomposition:
		spec := payload.Behavior
		if spec == nil {
			return set
		}
		for _, unit := range spec.Units {
			set[unit.ID] = true
		}
	case ArtifactVerificationObligations:
		spec := payload.Verification
		if spec == nil {
			return set
		}
		for _, assertion := range spec.Assertions {
			set[assertion.ID] = true
		}
		for _, assertion := range spec.RequirementAssertions {
			set[assertion.ID] = true
		}
		for _, assertion := range spec.ChoiceAssertions {
			set[assertion.ID] = true
		}
	}
	return set
}

// externalReferenceIDs returns every ID a payload's own fields point at
// outside of what it mints itself: the fields that historically reach
// across phases (SourceID, *RelationIDs, BehaviorUnitIDs, and so on). These
// are exactly the references PIPE-139cp requires an artifact to have
// declared in UpstreamObligationIDs or ExternalCatalogIDs -- otherwise
// checking the artifact would require opening the sibling that minted them.
func externalReferenceIDs(kind ArtifactKind, payload PlanningArtifactPayload) []string {
	var refs []string
	add := func(id string) {
		if cleanID(id) != "" {
			refs = append(refs, id)
		}
	}
	addAll := func(ids []string) {
		for _, id := range ids {
			add(id)
		}
	}
	switch kind {
	case ArtifactProgramSemantics:
		spec := payload.ProgramSemantics
		if spec == nil {
			return nil
		}
		for _, entity := range spec.Entities {
			add(entity.SourceID)
		}
		for _, transition := range spec.Transitions {
			add(transition.SourceID)
		}
		for _, effect := range spec.Effects {
			add(effect.SourceID)
		}
		for _, invariant := range spec.Invariants {
			add(invariant.SourceID)
		}
		for _, relation := range spec.Relations {
			add(relation.SubjectSourceID)
			addAll(relation.SourceIDs)
		}
	case ArtifactArchitectureBoundaries:
		spec := payload.Architecture
		if spec == nil {
			return nil
		}
		for _, component := range spec.Components {
			addAll(component.SemanticRelationIDs)
		}
		for _, attachment := range spec.VerificationAttachments {
			add(attachment.RelationID)
		}
	case ArtifactBehaviorDecomposition:
		spec := payload.Behavior
		if spec == nil {
			return nil
		}
		for _, unit := range spec.Units {
			add(unit.ComponentID)
			addAll(unit.SemanticRelationIDs)
		}
		addAll(spec.BoundaryNodeIDs)
		addAll(spec.ContractObligationIDs)
	case ArtifactVerificationObligations:
		spec := payload.Verification
		if spec == nil {
			return nil
		}
		addAll(spec.BehaviorUnitIDs)
		addAll(spec.SemanticRelationIDs)
		addAll(spec.SourceIDs)
		addAll(spec.UnresolvedExclusionIDs)
		for _, binding := range spec.OracleBindings {
			add(binding.RelationID)
			add(binding.AcceptanceSourceID)
			add(binding.ProducerUnitID)
			addAll(binding.OutputSourceIDs)
		}
		for _, assertion := range spec.Assertions {
			add(assertion.SubjectRelationID)
			addAll(assertion.OperandSourceIDs)
		}
		for _, assertion := range spec.RequirementAssertions {
			addAll(assertion.ObligationIDs)
			addAll(assertion.ArtifactIDs)
		}
		for _, assertion := range spec.ChoiceAssertions {
			add(assertion.UnresolvedID)
		}
	}
	return refs
}

// Plan is the full set of PIPE-139cp planning artifacts for one task: at
// most a handful of each required kind, and zero or more of the optional
// interaction kind.
type Plan struct {
	Artifacts []PlanningArtifact
}

// PlanMissingKindError is returned when a plan omits a required (non-
// optional) artifact kind.
type PlanMissingKindError struct {
	Kind ArtifactKind
}

func (err *PlanMissingKindError) Error() string {
	return fmt.Sprintf("planning artifact: required kind %q is absent from the plan", string(err.Kind))
}

// ValidatePlan validates every artifact on its own via
// ValidatePlanningArtifact, then checks that every required (non-optional)
// kind is present at least once. A plan with no interaction artifact is
// valid: PIPE-139cp marks interaction optional, and this must not be
// treated as an omission.
func ValidatePlan(plan Plan) error {
	present := map[ArtifactKind]bool{}
	seenIDs := map[string]bool{}
	for _, artifact := range plan.Artifacts {
		if err := ValidatePlanningArtifact(artifact); err != nil {
			return err
		}
		if seenIDs[artifact.ID] {
			return &ArtifactShapeError{Kind: artifact.Kind, Detail: fmt.Sprintf("artifact ID %q is reused across the plan", artifact.ID)}
		}
		seenIDs[artifact.ID] = true
		present[artifact.Kind] = true
	}
	for _, kind := range AllArtifactKinds() {
		if kind.Optional() {
			continue
		}
		if !present[kind] {
			return &PlanMissingKindError{Kind: kind}
		}
	}
	return nil
}
