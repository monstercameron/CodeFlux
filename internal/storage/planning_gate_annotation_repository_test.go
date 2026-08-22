package storage

import (
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

// PIPE-147b. These tests hold the property the demotions depend on: an
// accepted planning revision and the record of what the host changed to accept
// it exist together or not at all.

// acceptedAnnotationFixture drives a graph to the point of acceptance and
// returns everything needed to accept it, so each test can vary only the
// annotations.
type acceptedAnnotationFixture struct {
	repositories *Repositories
	dispatch     RecordPlanningPhaseDispatch
	seed         planning.Graph
	phaseGraph   planning.Graph
}

func newAcceptedAnnotationFixture(t *testing.T, seedValue int) acceptedAnnotationFixture {
	t.Helper()
	fixture := createBoundAgentRunFixture(t, seedValue)
	if err := fixture.repositories.CreatePlanningGraph(t.Context(), CreatePlanningGraph{
		TaskID: fixture.task.ID, RunID: fixture.runID, GraphID: "planning-graph",
		RepositoryRevision: "repo-rev", RequirementRevision: fixture.requirement.Revision,
	}); err != nil {
		t.Fatal(err)
	}
	seed, err := planning.NewSeed(planning.SeedInput{
		GraphID: "planning-graph", RepositoryRevision: "repo-rev",
		RequirementRevision: fixture.requirement.Revision,
		RequirementBody:     fixture.message.BodyRedacted,
		RequirementSHA256:   fixture.requirement.OriginalBodySHA256,
	})
	if err != nil {
		t.Fatal(err)
	}
	seed = clearSeedScreenings(t, fixture.repositories, seed)
	phaseGraph := planningInterfaceFromSeed(seed)

	dispatch := planningDispatch()
	dispatch.PredecessorRevision = seed.Revision
	if err := fixture.repositories.RecordPlanningPhaseDispatch(t.Context(), dispatch); err != nil {
		t.Fatal(err)
	}
	reply, event := `{"interface":"stdout"}`, `{"type":"turn.completed"}`
	if err := fixture.repositories.RecordPlanningPhaseResponse(t.Context(), RecordPlanningPhaseResponse{
		ID: dispatch.ID, ReplySHA256: planningBodySHA(reply), ReplyRedacted: reply,
		EventSHA256: planningBodySHA(event), EventRedacted: event,
		UsageRedactedJSON: `{"input_tokens":10}`, DecodeAccepted: true, SemanticAccepted: true,
	}); err != nil {
		t.Fatal(err)
	}
	return acceptedAnnotationFixture{
		repositories: fixture.repositories, dispatch: dispatch,
		seed: seed, phaseGraph: phaseGraph,
	}
}

func mechanicalAnnotation(ordinal uint32) RecordPlanningGateAnnotation {
	return RecordPlanningGateAnnotation{
		ID: "turn-interface#gate-" + string(rune('0'+ordinal)), Ordinal: ordinal,
		Phase: "interface", Gate: "unauthorized-byte-terminator",
		Class: PlanningGateMechanicalCorrectable, TargetID: "out-value",
		Field: "terminator_policy", Before: "newline", After: "unspecified",
		NoteRedacted: "the requirement states a line, not which bytes end it",
	}
}

func advisoryAnnotation(ordinal uint32) RecordPlanningGateAnnotation {
	return RecordPlanningGateAnnotation{
		ID: "turn-interface#advisory-" + string(rune('0'+ordinal)), Ordinal: ordinal,
		Phase: "interface", Gate: "literal-grounding",
		Class: PlanningGateAdvisoryAnnotate, TargetID: "in-separator",
		Field: "evidence", Before: "---", After: "---",
		NoteRedacted: "literal is not grounded by an exact requirement fragment; hostile review decides",
	}
}

func TestPIPE147b_AcceptanceRetainsItsGateAnnotations(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 82_400)
	annotations := []RecordPlanningGateAnnotation{
		mechanicalAnnotation(0),
		advisoryAnnotation(1),
	}
	if err := fixture.repositories.AcceptPlanningPhaseWithAnnotations(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil, annotations,
	); err != nil {
		t.Fatalf("accept with annotations: %v", err)
	}

	retained, err := fixture.repositories.PlanningGateAnnotationsForRevision(
		t.Context(), fixture.dispatch.GraphID, fixture.phaseGraph.Revision)
	if err != nil {
		t.Fatalf("read annotations: %v", err)
	}
	if len(retained) != 2 {
		t.Fatalf("retained %d annotations, want 2: %#v", len(retained), retained)
	}
	if retained[0].Class != PlanningGateMechanicalCorrectable ||
		retained[0].Before != "newline" || retained[0].After != "unspecified" {
		t.Fatalf("mechanical annotation = %#v", retained[0])
	}
	if retained[1].Class != PlanningGateAdvisoryAnnotate || retained[1].Gate != "literal-grounding" {
		t.Fatalf("advisory annotation = %#v", retained[1])
	}
	// Ordinal order, not insertion luck.
	if retained[0].Ordinal != 0 || retained[1].Ordinal != 1 {
		t.Fatalf("annotations came back out of order: %#v", retained)
	}
	// And the binding is to the exact revision, not merely the graph.
	for _, annotation := range retained {
		if annotation.Revision != fixture.phaseGraph.Revision ||
			annotation.TurnID != fixture.dispatch.ID {
			t.Fatalf("annotation is not bound to the accepting turn/revision: %#v", annotation)
		}
	}
}

// TestPIPE147b_AnnotationsAndAcceptanceCommitTogether is the atomicity claim.
//
// A rejected annotation must take the whole acceptance down with it. The
// alternative -- accept, then fail to record -- leaves a revision that reads as
// though nothing was corrected, which is exactly the silence PIPE-147c was
// forbidden to create.
func TestPIPE147b_AnnotationsAndAcceptanceCommitTogether(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 82_401)
	// A mechanical correction that changes nothing. The schema trigger refuses
	// it, which must roll the acceptance back rather than leave it standing.
	broken := mechanicalAnnotation(0)
	broken.After = broken.Before

	err := fixture.repositories.AcceptPlanningPhaseWithAnnotations(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
		[]RecordPlanningGateAnnotation{broken},
	)
	if err == nil {
		t.Fatal("a mechanical correction that changes nothing was accepted")
	}
	if !strings.Contains(err.Error(), "must change the value it names") {
		t.Fatalf("refusal came from somewhere else: %v", err)
	}

	// The frontier did not move.
	var current uint64
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT current_revision FROM planning_graphs WHERE id = ?`,
		fixture.dispatch.GraphID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	if current != fixture.seed.Revision {
		t.Fatalf("frontier advanced to %d despite the refused annotation", current)
	}
	var annotations int
	if err := fixture.repositories.database.sql.QueryRowContext(t.Context(),
		`SELECT count(*) FROM planning_gate_annotations`).Scan(&annotations); err != nil {
		t.Fatal(err)
	}
	if annotations != 0 {
		t.Fatalf("%d annotations survived the rolled-back acceptance", annotations)
	}

	// And the same turn still accepts cleanly afterwards, so the refusal cost
	// the run nothing beyond the malformed batch.
	if err := fixture.repositories.AcceptPlanningPhaseWithAnnotations(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
		[]RecordPlanningGateAnnotation{mechanicalAnnotation(0)},
	); err != nil {
		t.Fatalf("acceptance after a refused batch: %v", err)
	}
}

// TestPIPE147b_AnnotationsAreImmutableEvidence. They are a record of what the
// host did, so nothing may edit or erase them afterwards.
func TestPIPE147b_AnnotationsAreImmutableEvidence(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 82_402)
	if err := fixture.repositories.AcceptPlanningPhaseWithAnnotations(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
		[]RecordPlanningGateAnnotation{mechanicalAnnotation(0)},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`UPDATE planning_gate_annotations SET note_redacted = 'rewritten'`); err == nil {
		t.Fatal("a planning gate annotation was rewritten")
	}
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`DELETE FROM planning_gate_annotations`); err == nil {
		t.Fatal("a planning gate annotation was deleted")
	}
}

// TestPIPE147b_AnnotationCannotBeAttachedToAnotherTurnsRevision. Misattributing
// a host correction to a model answer that never contained it would make the
// journal actively misleading, which is worse than omitting the record.
func TestPIPE147b_AnnotationCannotBeAttachedToAnotherTurnsRevision(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 82_403)
	if err := fixture.repositories.AcceptPlanningPhaseWithAnnotations(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil, nil,
	); err != nil {
		t.Fatal(err)
	}
	// Hand-write a row claiming a turn that did not accept this revision.
	_, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO planning_gate_annotations (
			id, graph_id, revision, turn_id, ordinal, phase, gate, class,
			target_id, field, before_value, after_value, note_redacted,
			created_at_unix_micros
		) VALUES ('forged', ?, ?, 'turn-that-does-not-exist', 0, 'interface',
			'literal-grounding', 'advisory-annotate', 'in-x', 'evidence', 'a', 'a',
			'forged', 1)`,
		fixture.dispatch.GraphID, fixture.phaseGraph.Revision)
	if err == nil {
		t.Fatal("an annotation was attached to a turn that did not accept its revision")
	}
}

// TestPIPE147b_MalformedAnnotationsAreRefusedBeforeAnyWrite. The batch is
// validated up front so a partial write can never reach the transaction, and
// so the diagnostic names the offending annotation rather than a trigger.
func TestPIPE147b_MalformedAnnotationsAreRefusedBeforeAnyWrite(t *testing.T) {
	duplicateOrdinal := []RecordPlanningGateAnnotation{
		mechanicalAnnotation(0),
		func() RecordPlanningGateAnnotation {
			second := advisoryAnnotation(1)
			second.Ordinal = 0
			return second
		}(),
	}
	duplicateIdentity := []RecordPlanningGateAnnotation{
		mechanicalAnnotation(0),
		func() RecordPlanningGateAnnotation {
			second := mechanicalAnnotation(0)
			second.Ordinal = 1
			return second
		}(),
	}
	for _, testCase := range []struct {
		name        string
		annotations []RecordPlanningGateAnnotation
		want        string
	}{
		{
			name:        "unclassifiable class",
			annotations: []RecordPlanningGateAnnotation{{ID: "a", Class: "semantic-block", Phase: "interface", Gate: "g", Field: "f", NoteRedacted: "n"}},
			want:        "not one of the two that may annotate",
		},
		{
			name:        "empty identity",
			annotations: []RecordPlanningGateAnnotation{{Class: PlanningGateAdvisoryAnnotate, Phase: "interface", Gate: "g", Field: "f", NoteRedacted: "n"}},
			want:        "identity is invalid",
		},
		{name: "duplicate ordinal", annotations: duplicateOrdinal, want: "duplicate ordinal"},
		{name: "duplicate identity", annotations: duplicateIdentity, want: "duplicate identity"},
		{
			name: "empty note",
			annotations: []RecordPlanningGateAnnotation{{
				ID: "a", Ordinal: 0, Class: PlanningGateAdvisoryAnnotate,
				Phase: "interface", Gate: "g", Field: "f", NoteRedacted: "   ",
			}},
			want: "note is invalid",
		},
		{
			name: "over the per-turn bound",
			annotations: func() []RecordPlanningGateAnnotation {
				many := make([]RecordPlanningGateAnnotation, 0, maximumGateAnnotationsPerTurn+1)
				for index := 0; index <= maximumGateAnnotationsPerTurn; index++ {
					many = append(many, RecordPlanningGateAnnotation{
						ID: "a", Ordinal: uint32(index), Class: PlanningGateAdvisoryAnnotate,
						Phase: "interface", Gate: "g", Field: "f", NoteRedacted: "n",
					})
				}
				return many
			}(),
			want: "exceeds the",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			err := validatePlanningGateAnnotations(testCase.annotations)
			if err == nil {
				t.Fatalf("malformed annotation batch was accepted: %#v", testCase.annotations)
			}
			if !strings.Contains(err.Error(), testCase.want) {
				t.Fatalf("error %q does not mention %q", err, testCase.want)
			}
		})
	}
}

// TestPIPE147b_AcceptPlanningPhaseStillWorksWithoutAnnotations keeps the
// eleven acceptance sites that produce none from paying for this at all.
func TestPIPE147b_AcceptPlanningPhaseStillWorksWithoutAnnotations(t *testing.T) {
	fixture := newAcceptedAnnotationFixture(t, 82_404)
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
	); err != nil {
		t.Fatalf("acceptance without annotations: %v", err)
	}
	retained, err := fixture.repositories.PlanningGateAnnotationsForRevision(
		t.Context(), fixture.dispatch.GraphID, fixture.phaseGraph.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if len(retained) != 0 {
		t.Fatalf("an acceptance with no annotations retained %d", len(retained))
	}
	// A second acceptance still conflicts, so the delegation did not weaken the
	// compare-and-swap.
	if err := fixture.repositories.AcceptPlanningPhase(
		t.Context(), fixture.dispatch.ID, fixture.seed.Revision, fixture.phaseGraph, nil,
	); !errors.Is(err, ErrConflict) {
		t.Fatalf("double acceptance error = %v", err)
	}
}
