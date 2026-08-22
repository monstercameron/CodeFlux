package domain

import "testing"

// TestR36SPINE010_TheFiveDeclaredKindsAreValidAndUnknownIsNot proves the
// closed creation vocabulary: exactly the five named kinds are assertable at
// creation, and PipelineEpochKindUnknown -- the read-side default for
// absence -- is deliberately NOT one of them.
func TestR36SPINE010_TheFiveDeclaredKindsAreValidAndUnknownIsNot(t *testing.T) {
	want := []PipelineEpochKind{
		PipelineEpochKindPlanningBoundary, PipelineEpochKindCodingModel,
		PipelineEpochKindValidation, PipelineEpochKindRepair, PipelineEpochKindRecovery,
	}
	all := AllPipelineEpochKinds()
	if len(all) != len(want) {
		t.Fatalf("AllPipelineEpochKinds() = %v, want %v", all, want)
	}
	for _, kind := range want {
		if !kind.IsValid() {
			t.Errorf("%q.IsValid() = false, want true", kind)
		}
	}
	if PipelineEpochKindUnknown.IsValid() {
		t.Error("PipelineEpochKindUnknown.IsValid() = true, want false: unknown must never be assertable at creation")
	}
	if PipelineEpochKind("invented").IsValid() {
		t.Error("an unrecognised kind validated")
	}
}

// TestR36SPINE010_TheFiveDeclaredSubjectKindsAreValid mirrors the same
// closed-set discipline for the subject-kind dimension.
func TestR36SPINE010_TheFiveDeclaredSubjectKindsAreValid(t *testing.T) {
	want := []PipelineEpochSubjectKind{
		PipelineEpochSubjectRun, PipelineEpochSubjectRepairEpoch,
		PipelineEpochSubjectPlanningGraph, PipelineEpochSubjectValidationRun,
		PipelineEpochSubjectRecoveryAssessment,
	}
	all := AllPipelineEpochSubjectKinds()
	if len(all) != len(want) {
		t.Fatalf("AllPipelineEpochSubjectKinds() = %v, want %v", all, want)
	}
	for _, kind := range want {
		if !kind.IsValid() {
			t.Errorf("%q.IsValid() = false, want true", kind)
		}
	}
	if PipelineEpochSubjectKind("invented").IsValid() {
		t.Error("an unrecognised subject kind validated")
	}
}
