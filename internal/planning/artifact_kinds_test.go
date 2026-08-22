package planning

import (
	"encoding/json"
	"errors"
	"testing"
)

// validArtifactOfKind builds one minimal, self-contained, valid artifact for
// kind. Where the kind's payload references an external ID, that ID is
// declared via UpstreamObligationIDs or ExternalCatalogIDs so the artifact
// stands on its own.
func validArtifactOfKind(t *testing.T, kind ArtifactKind) PlanningArtifact {
	t.Helper()
	artifact := PlanningArtifact{
		ID:            "artifact-" + string(kind),
		Kind:          kind,
		SchemaVersion: ArtifactSchemaVersion,
		Authority:     AuthorityCoordinator,
	}
	if kind != ArtifactBusinessIntent {
		artifact.UpstreamObligationIDs = []string{"o-intent-1"}
	}
	switch kind {
	case ArtifactBusinessIntent:
		artifact.Payload.BusinessIntent = &BusinessIntentPayload{
			Statements: []BusinessIntentStatement{
				{ID: "bi-1", Statement: "the program greets the user by name", Rationale: "requested directly"},
			},
		}
	case ArtifactInteraction:
		artifact.Payload.Interaction = &InterfaceSpecification{
			ID:   "iface-1",
			Kind: "cli",
			Surfaces: []InterfaceSurface{
				{ID: "surface-1", Kind: "argv"},
			},
		}
	case ArtifactProgramSemantics:
		artifact.ExternalCatalogIDs = []string{"source-iface-1-surface-1-surface"}
		artifact.Payload.ProgramSemantics = &ProgramSemanticsSpecification{
			SchemaVersion: 1,
			Entities: []SemanticEntity{
				{ID: "entity-1", Meaning: "user name", SourceID: "source-iface-1-surface-1-surface"},
			},
		}
	case ArtifactArchitectureBoundaries:
		artifact.ExternalCatalogIDs = []string{"relation-1"}
		artifact.Payload.Architecture = &ArchitectureSpecification{
			SchemaVersion: 1,
			Components: []ArchitectureComponent{
				{ID: "component-1", Class: "handler", SemanticRelationIDs: []string{"relation-1"}},
			},
		}
	case ArtifactBehaviorDecomposition:
		artifact.ExternalCatalogIDs = []string{"component-1"}
		artifact.Payload.Behavior = &BehaviorSpecification{
			SchemaVersion: 1,
			Units: []BehaviorUnit{
				{ID: "unit-1", ComponentID: "component-1", Class: "compute"},
			},
		}
	case ArtifactVerificationObligations:
		artifact.ExternalCatalogIDs = []string{"unit-1"}
		artifact.Payload.Verification = &VerificationSpecification{
			SchemaVersion:   1,
			OracleClass:     OracleAcceptance,
			BehaviorUnitIDs: []string{"unit-1"},
			Assertions: []VerificationAssertion{
				{ID: "assert-1", Kind: "output-equals", SubjectRelationID: ""},
			},
		}
	case ArtifactExecutionRouting:
		artifact.Payload.Execution = &ExecutionRoutingPayload{
			Units: []ExecutionSpecification{
				{ID: "unit-exec-1", Order: 1, Path: "main.go", Role: FileProductionSource},
			},
		}
	}
	return artifact
}

// TestPIPE139cp_AllSevenKindsRoundTrip proves every one of the seven closed
// artifact kinds validates and survives a JSON round trip unchanged.
func TestPIPE139cp_AllSevenKindsRoundTrip(t *testing.T) {
	for _, kind := range AllArtifactKinds() {
		kind := kind
		t.Run(string(kind), func(t *testing.T) {
			artifact := validArtifactOfKind(t, kind)
			if err := ValidatePlanningArtifact(artifact); err != nil {
				t.Fatalf("valid %s artifact was refused: %v", kind, err)
			}
			encoded, err := json.Marshal(artifact)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			var decoded PlanningArtifact
			if err := json.Unmarshal(encoded, &decoded); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if err := ValidatePlanningArtifact(decoded); err != nil {
				t.Fatalf("round-tripped %s artifact was refused: %v", kind, err)
			}
			reencoded, err := json.Marshal(decoded)
			if err != nil {
				t.Fatalf("re-marshal: %v", err)
			}
			if string(reencoded) != string(encoded) {
				t.Fatalf("round trip diverged for %s:\nbefore: %s\nafter:  %s", kind, encoded, reencoded)
			}
		})
	}
	if len(AllArtifactKinds()) != 7 {
		t.Fatalf("expected exactly seven artifact kinds, got %d", len(AllArtifactKinds()))
	}
}

// TestPIPE139cp_UnknownKindIsRefused proves the vocabulary is closed.
func TestPIPE139cp_UnknownKindIsRefused(t *testing.T) {
	artifact := validArtifactOfKind(t, ArtifactBusinessIntent)
	artifact.Kind = ArtifactKind("business-model-canvas")
	err := ValidatePlanningArtifact(artifact)
	var kindErr *ArtifactKindError
	if !errors.As(err, &kindErr) {
		t.Fatalf("expected *ArtifactKindError for an unknown kind, got %v (%T)", err, err)
	}
}

// TestPIPE139cp_PlanOmittingOptionalInteractionIsValid proves interaction is
// the one kind a plan may validly omit entirely.
func TestPIPE139cp_PlanOmittingOptionalInteractionIsValid(t *testing.T) {
	var artifacts []PlanningArtifact
	for _, kind := range AllArtifactKinds() {
		if kind == ArtifactInteraction {
			continue
		}
		artifacts = append(artifacts, validArtifactOfKind(t, kind))
	}
	if err := ValidatePlan(Plan{Artifacts: artifacts}); err != nil {
		t.Fatalf("plan omitting only the optional interaction artifact was refused: %v", err)
	}
}

// TestPIPE139cp_PlanMissingARequiredKindIsRefused is the mirror of the
// optional-omission test: dropping any non-optional kind must be refused.
func TestPIPE139cp_PlanMissingARequiredKindIsRefused(t *testing.T) {
	var artifacts []PlanningArtifact
	for _, kind := range AllArtifactKinds() {
		if kind == ArtifactBusinessIntent {
			continue
		}
		artifacts = append(artifacts, validArtifactOfKind(t, kind))
	}
	err := ValidatePlan(Plan{Artifacts: artifacts})
	var missing *PlanMissingKindError
	if !errors.As(err, &missing) || missing.Kind != ArtifactBusinessIntent {
		t.Fatalf("expected *PlanMissingKindError naming business-intent, got %v (%T)", err, err)
	}
}

// TestPIPE139cp_ArtifactReachingIntoSiblingInternalsIsRefused is the direct
// Verify from the ticket packet: an artifact that cannot be checked without
// a sibling's internals is refused. A program-semantics artifact whose
// entity SourceID points at an interaction-catalog ID it never declared
// cannot be checked without opening the interaction artifact to learn what
// that ID even is.
func TestPIPE139cp_ArtifactReachingIntoSiblingInternalsIsRefused(t *testing.T) {
	artifact := validArtifactOfKind(t, ArtifactProgramSemantics)
	// Undeclare the one external catalog ID the fixture relies on.
	artifact.ExternalCatalogIDs = nil
	err := ValidatePlanningArtifact(artifact)
	var selfContained *ArtifactSelfContainmentError
	if !errors.As(err, &selfContained) {
		t.Fatalf("expected *ArtifactSelfContainmentError, got %v (%T)", err, err)
	}
	if selfContained.ReferenceID != "source-iface-1-surface-1-surface" {
		t.Fatalf("unexpected reference ID reported: %q", selfContained.ReferenceID)
	}
}

// TestPIPE139cp_BusinessIntentCannotCarryGoImplementationChoice proves the
// ticket's explicit business/architecture authority-boundary rule for the
// intent layer.
func TestPIPE139cp_BusinessIntentCannotCarryGoImplementationChoice(t *testing.T) {
	artifact := validArtifactOfKind(t, ArtifactBusinessIntent)
	artifact.Payload.BusinessIntent.Statements[0].Statement =
		"implement with a Go func in package main using a struct for state"
	err := ValidatePlanningArtifact(artifact)
	var shapeErr *ArtifactShapeError
	if !errors.As(err, &shapeErr) {
		t.Fatalf("expected *ArtifactShapeError for a Go implementation choice in business intent, got %v (%T)", err, err)
	}
}

// TestPIPE139cp_PayloadNotMatchingDeclaredKindIsRefused proves an artifact
// cannot claim one kind while carrying another kind's payload -- no
// authority outside its own layer.
func TestPIPE139cp_PayloadNotMatchingDeclaredKindIsRefused(t *testing.T) {
	artifact := validArtifactOfKind(t, ArtifactBusinessIntent)
	artifact.Kind = ArtifactArchitectureBoundaries
	err := ValidatePlanningArtifact(artifact)
	var shapeErr *ArtifactShapeError
	if !errors.As(err, &shapeErr) {
		t.Fatalf("expected *ArtifactShapeError for a kind/payload mismatch, got %v (%T)", err, err)
	}
}
