package storage

import (
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestR36SPINE010_KindIsRecordedOnceAndRoundTrips proves every one of the
// five declared kinds is recordable and reads back exactly as recorded.
func TestR36SPINE010_KindIsRecordedOnceAndRoundTrips(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 9401)

	for _, kind := range domain.AllPipelineEpochKinds() {
		t.Run(string(kind), func(t *testing.T) {
			subjectID := "run_" + string(kind)
			recorded, err := repositories.RecordPipelineEpochKind(t.Context(), RecordPipelineEpochKind{
				SubjectKind: domain.PipelineEpochSubjectRun, SubjectID: subjectID,
				TaskID: taskID, Kind: kind,
			})
			if err != nil {
				t.Fatalf("recording kind %q: %v", kind, err)
			}
			if recorded.Kind != kind {
				t.Fatalf("recorded kind = %q, want %q", recorded.Kind, kind)
			}
			got, found, err := repositories.GetPipelineEpochKind(
				t.Context(), domain.PipelineEpochSubjectRun, subjectID,
			)
			if err != nil {
				t.Fatalf("reading kind: %v", err)
			}
			if !found {
				t.Fatal("a recorded kind was not found")
			}
			if got != kind {
				t.Fatalf("round-tripped kind = %q, want %q", got, kind)
			}
		})
	}
}

// TestR36SPINE010_ARetryWithTheSameKindIsIdempotent proves the write-once-
// at-creation contract tolerates a benign retry.
func TestR36SPINE010_ARetryWithTheSameKindIsIdempotent(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 9410)

	input := RecordPipelineEpochKind{
		SubjectKind: domain.PipelineEpochSubjectRepairEpoch, SubjectID: "rep_abc",
		TaskID: taskID, Kind: domain.PipelineEpochKindRepair,
	}
	first, err := repositories.RecordPipelineEpochKind(t.Context(), input)
	if err != nil {
		t.Fatalf("first record: %v", err)
	}
	second, err := repositories.RecordPipelineEpochKind(t.Context(), input)
	if err != nil {
		t.Fatalf("identical retry was refused rather than treated as idempotent: %v", err)
	}
	if first.RecordedAt != second.RecordedAt {
		t.Fatalf("idempotent retry returned a different row: first=%+v second=%+v", first, second)
	}
}

// TestR36SPINE010_ARetryWithADisagreeingKindIsRefused is the ticket's core
// guarantee: a kind fixed at creation must never be silently reclassified.
func TestR36SPINE010_ARetryWithADisagreeingKindIsRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 9420)

	input := RecordPipelineEpochKind{
		SubjectKind: domain.PipelineEpochSubjectValidationRun, SubjectID: "val_xyz",
		TaskID: taskID, Kind: domain.PipelineEpochKindValidation,
	}
	if _, err := repositories.RecordPipelineEpochKind(t.Context(), input); err != nil {
		t.Fatalf("first record: %v", err)
	}
	reclassified := input
	reclassified.Kind = domain.PipelineEpochKindRepair
	_, err := repositories.RecordPipelineEpochKind(t.Context(), reclassified)
	if err == nil {
		t.Fatal("a disagreeing reclassification was accepted rather than refused")
	}
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("error = %v, want ErrConflict", err)
	}
}

// TestR36SPINE010_ALegacySubjectReadsAsUnknownNotGuessed is the ticket's
// other named requirement: a subject nobody has recorded a kind for -- every
// row minted before this seam existed -- reads back as
// PipelineEpochKindUnknown with found=false, never as an inferred value.
func TestR36SPINE010_ALegacySubjectReadsAsUnknownNotGuessed(t *testing.T) {
	repositories := openTestRepositories(t)
	kind, found, err := repositories.GetPipelineEpochKind(
		t.Context(), domain.PipelineEpochSubjectPlanningGraph, "pg_never_recorded",
	)
	if err != nil {
		t.Fatalf("reading an unrecorded subject returned an error: %v", err)
	}
	if found {
		t.Fatal("an unrecorded subject was reported found")
	}
	if kind != domain.PipelineEpochKindUnknown {
		t.Fatalf("kind = %q, want PipelineEpochKindUnknown", kind)
	}
}

// TestR36SPINE010_UnknownMayNeverBeAssertedAtCreation proves the read-side
// default cannot be smuggled in as a caller-asserted kind.
func TestR36SPINE010_UnknownMayNeverBeAssertedAtCreation(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 9430)
	_, err := repositories.RecordPipelineEpochKind(t.Context(), RecordPipelineEpochKind{
		SubjectKind: domain.PipelineEpochSubjectRecoveryAssessment, SubjectID: "rec_1",
		TaskID: taskID, Kind: domain.PipelineEpochKindUnknown,
	})
	if err == nil {
		t.Fatal("PipelineEpochKindUnknown was accepted as a creation kind")
	}
}

// TestR36SPINE010_InvalidInputIsRefused covers the remaining boundary
// refusals: an unrecognised subject kind, a blank subject ID, and no task.
func TestR36SPINE010_InvalidInputIsRefused(t *testing.T) {
	repositories := openTestRepositories(t)
	taskID := seedObligationTask(t, repositories, 9440)
	base := RecordPipelineEpochKind{
		SubjectKind: domain.PipelineEpochSubjectRun, SubjectID: "run_ok",
		TaskID: taskID, Kind: domain.PipelineEpochKindCodingModel,
	}
	for name, mutate := range map[string]func(*RecordPipelineEpochKind){
		"unrecognised subject kind": func(r *RecordPipelineEpochKind) {
			r.SubjectKind = domain.PipelineEpochSubjectKind("invented")
		},
		"blank subject id": func(r *RecordPipelineEpochKind) { r.SubjectID = "" },
		"no task":          func(r *RecordPipelineEpochKind) { r.TaskID = domain.TaskID{} },
		"unrecognised kind": func(r *RecordPipelineEpochKind) {
			r.Kind = domain.PipelineEpochKind("invented")
		},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			mutate(&input)
			if _, err := repositories.RecordPipelineEpochKind(t.Context(), input); err == nil {
				t.Fatal("invalid pipeline epoch kind input was recorded")
			}
		})
	}
}
