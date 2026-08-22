package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Planning gate annotations (PIPE-147b, PIPE-147c).
//
// When a validator gate stops refusing -- because the host applied the exact
// correction the gate's own diagnostic named, or because the gate enforced
// prose shape and its enforcement moved to hostile review -- the thing it used
// to say has to go somewhere. If it goes nowhere, the run report reads as
// though the candidate arrived clean, and the demotion has quietly become a
// deletion.
//
// These records are that somewhere. They are written inside the acceptance
// transaction, so an accepted planning revision and the record of what the host
// changed to accept it commit together.

// PlanningGateAnnotationClass is the closed set of classes that can produce an
// annotation. A semantic-block gate refuses; it never annotates.
type PlanningGateAnnotationClass string

const (
	// PlanningGateMechanicalCorrectable records a value the host changed to
	// the one the gate's diagnostic named, instead of spending a provider turn
	// asking the model to type it.
	PlanningGateMechanicalCorrectable PlanningGateAnnotationClass = "mechanical-correctable"
	// PlanningGateAdvisoryAnnotate records a prose-shape objection that no
	// longer refuses, and whose enforcement is now hostile review's.
	PlanningGateAdvisoryAnnotate PlanningGateAnnotationClass = "advisory-annotate"
)

// Valid reports whether a class is one of the two that may be persisted.
func (class PlanningGateAnnotationClass) Valid() bool {
	return class == PlanningGateMechanicalCorrectable || class == PlanningGateAdvisoryAnnotate
}

// RecordPlanningGateAnnotation is one durable annotation. Ordinal orders the
// annotations of a single turn; the pair (turn, ordinal) is unique, which makes
// a replayed write a conflict rather than a duplicate.
type RecordPlanningGateAnnotation struct {
	ID           string
	Ordinal      uint32
	Phase        string
	Gate         string
	Class        PlanningGateAnnotationClass
	TargetID     string
	Field        string
	Before       string
	After        string
	NoteRedacted string
}

// PlanningGateAnnotation is one retained annotation as read back.
type PlanningGateAnnotation struct {
	ID           string
	GraphID      string
	Revision     uint64
	TurnID       string
	Ordinal      uint32
	Phase        string
	Gate         string
	Class        PlanningGateAnnotationClass
	TargetID     string
	Field        string
	Before       string
	After        string
	NoteRedacted string
}

const (
	maximumGateAnnotationValueBytes = 4096
	maximumGateAnnotationNoteBytes  = 2048
	// maximumGateAnnotationsPerTurn bounds one turn's evidence. A pathological
	// candidate with hundreds of outputs would otherwise write hundreds of
	// rows per accepted revision, and "avoid unbounded writes" is a repository
	// rule, not a preference. The cap is above any observed run: the worst
	// retained interface candidate carried eleven annotatable outputs.
	maximumGateAnnotationsPerTurn = 256
)

// validatePlanningGateAnnotations rejects a malformed set before any of it is
// written, so a partial batch can never reach the transaction.
func validatePlanningGateAnnotations(annotations []RecordPlanningGateAnnotation) error {
	if len(annotations) > maximumGateAnnotationsPerTurn {
		return fmt.Errorf(
			"planning gate annotations: %d exceeds the %d-per-turn bound",
			len(annotations), maximumGateAnnotationsPerTurn,
		)
	}
	ordinals := make(map[uint32]bool, len(annotations))
	identifiers := make(map[string]bool, len(annotations))
	for _, annotation := range annotations {
		if cleanStorageID(annotation.ID) == "" {
			return errors.New("planning gate annotation: identity is invalid")
		}
		if identifiers[annotation.ID] {
			return fmt.Errorf("planning gate annotation: duplicate identity %q", annotation.ID)
		}
		identifiers[annotation.ID] = true
		if ordinals[annotation.Ordinal] {
			return fmt.Errorf("planning gate annotation: duplicate ordinal %d", annotation.Ordinal)
		}
		ordinals[annotation.Ordinal] = true
		if !annotation.Class.Valid() {
			return fmt.Errorf(
				"planning gate annotation %q: class %q is not one of the two that may annotate",
				annotation.ID, annotation.Class,
			)
		}
		if strings.TrimSpace(annotation.Phase) == "" || len(annotation.Phase) > 64 {
			return fmt.Errorf("planning gate annotation %q: phase is invalid", annotation.ID)
		}
		if strings.TrimSpace(annotation.Gate) == "" || len(annotation.Gate) > 120 {
			return fmt.Errorf("planning gate annotation %q: gate is invalid", annotation.ID)
		}
		if strings.TrimSpace(annotation.Field) == "" || len(annotation.Field) > 120 {
			return fmt.Errorf("planning gate annotation %q: field is invalid", annotation.ID)
		}
		if len(annotation.TargetID) > 200 {
			return fmt.Errorf("planning gate annotation %q: target is too long", annotation.ID)
		}
		if len(annotation.Before) > maximumGateAnnotationValueBytes ||
			len(annotation.After) > maximumGateAnnotationValueBytes {
			return fmt.Errorf("planning gate annotation %q: value exceeds the retained bound", annotation.ID)
		}
		note := strings.TrimSpace(annotation.NoteRedacted)
		if note == "" || len(annotation.NoteRedacted) > maximumGateAnnotationNoteBytes {
			return fmt.Errorf("planning gate annotation %q: note is invalid", annotation.ID)
		}
		// The database enforces this too, but failing here names the offending
		// annotation instead of returning a trigger message about a batch.
		if annotation.Class == PlanningGateMechanicalCorrectable &&
			annotation.Before == annotation.After {
			return fmt.Errorf(
				"planning gate annotation %q: a mechanical correction must change the value it names",
				annotation.ID,
			)
		}
	}
	return nil
}

// insertPlanningGateAnnotations writes one turn's annotations inside an
// in-flight transaction. It is unexported on purpose: an annotation is only
// meaningful bound to an acceptance, so the only way to write one is to accept
// the revision it annotates.
func insertPlanningGateAnnotations(
	ctx context.Context,
	transaction *Transaction,
	graphID string,
	revision uint64,
	turnID string,
	micros int64,
	annotations []RecordPlanningGateAnnotation,
) error {
	for _, annotation := range annotations {
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO planning_gate_annotations (
				id, graph_id, revision, turn_id, ordinal, phase, gate, class,
				target_id, field, before_value, after_value, note_redacted,
				created_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			annotation.ID, graphID, revision, turnID, annotation.Ordinal,
			annotation.Phase, annotation.Gate, string(annotation.Class),
			annotation.TargetID, annotation.Field, annotation.Before,
			annotation.After, annotation.NoteRedacted, micros,
		); err != nil {
			return repositoryWriteError("insert planning gate annotation", err)
		}
	}
	return nil
}

// PlanningGateAnnotationsForRevision returns the annotations bound to one
// accepted planning revision, in ordinal order.
func (repositories *Repositories) PlanningGateAnnotationsForRevision(
	ctx context.Context,
	graphID string,
	revision uint64,
) ([]PlanningGateAnnotation, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("planning gate annotations: repository is unavailable")
	}
	if cleanStorageID(graphID) == "" || revision == 0 {
		return nil, errors.New("planning gate annotations: graph or revision is invalid")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT id, graph_id, revision, turn_id, ordinal, phase, gate, class,
		        target_id, field, before_value, after_value, note_redacted
		   FROM planning_gate_annotations
		  WHERE graph_id = ? AND revision = ?
		  ORDER BY ordinal`,
		graphID, revision)
	if err != nil {
		return nil, classify("read planning gate annotations", err)
	}
	defer rows.Close()
	var annotations []PlanningGateAnnotation
	for rows.Next() {
		var annotation PlanningGateAnnotation
		var class string
		if err := rows.Scan(
			&annotation.ID, &annotation.GraphID, &annotation.Revision,
			&annotation.TurnID, &annotation.Ordinal, &annotation.Phase,
			&annotation.Gate, &class, &annotation.TargetID, &annotation.Field,
			&annotation.Before, &annotation.After, &annotation.NoteRedacted,
		); err != nil {
			return nil, classify("scan planning gate annotation", err)
		}
		annotation.Class = PlanningGateAnnotationClass(class)
		annotations = append(annotations, annotation)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("iterate planning gate annotations", err)
	}
	return annotations, nil
}

// SummarizePlanningGateAnnotations renders retained annotations in the same
// one-line form the coordinator produces from its in-memory slice (PIPE-148l).
//
// WHY A SECOND IMPLEMENTATION, AND WHY IT IS TESTED AGAINST THE FIRST.
//
// The coordinator summarises annotations it is holding; this summarises the
// same annotations after a round trip through SQLite. They are separate
// packages with separate types, so there is no single function both can call
// without inventing a shared type nothing else wants.
//
// The risk that creates is drift: one format changes, the other does not, and
// a reader comparing a live phase report against a replayed run report sees two
// different renderings of the same event and cannot tell which is authoritative.
// So the equality is asserted by test over the same data rather than assumed,
// and a change to either format fails there.
//
// Matching output is also the actual verification PIPE-148l asks for: it proves
// the persistence is lossless for every field the summary reads, which is a
// stronger claim than "some row was written".
func SummarizePlanningGateAnnotations(annotations []PlanningGateAnnotation) string {
	if len(annotations) == 0 {
		return ""
	}
	const maximumListed = 5
	listed := annotations
	if len(listed) > maximumListed {
		listed = listed[:maximumListed]
	}
	parts := make([]string, 0, len(listed))
	for _, annotation := range listed {
		parts = append(parts, fmt.Sprintf("%s(%s.%s: %q->%q)",
			annotation.Gate, annotation.TargetID, annotation.Field,
			annotation.Before, annotation.After))
	}
	summary := fmt.Sprintf("%d host annotation(s): %s", len(annotations), strings.Join(parts, ", "))
	if len(annotations) > maximumListed {
		summary += ", ..."
	}
	return summary
}
