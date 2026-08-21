package coordinator

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

type capturedRepairGateRecorder struct{ values []storage.RepairGateResult }

func (recorder *capturedRepairGateRecorder) RecordRepairGateResult(_ context.Context, value storage.RepairGateResult) error {
	recorder.values = append(recorder.values, value)
	return nil
}

func TestPatchValidationStopsBeforeHigherCostLevels(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evidence := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	called := []string{}
	checks := make([]repairValidationCheck, 0, 5)
	for level := repairValidationApply; level <= repairValidationAffectedGOOD; level++ {
		level := level
		id := string(rune('0' + level))
		checks = append(checks, repairValidationCheck{ID: id, Level: level, Run: func(context.Context, string) (string, error) {
			called = append(called, id)
			if level == repairValidationFocusedTests {
				return evidence, errors.New("focused regression")
			}
			return evidence, nil
		}})
	}
	run, err := runPatchValidation(t.Context(), candidate, checks)
	if err != nil {
		t.Fatal(err)
	}
	if run.Passed || !reflect.DeepEqual(called, []string{"0", "1", "2", "3"}) {
		t.Fatalf("run=%+v called=%v", run, called)
	}
}

func TestStageValidationRejectsIntegratedConflict(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evidence := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	run, err := runStageValidation(t.Context(), candidate, []repairValidationCheck{
		{ID: "compile", Level: repairValidationIntegrationCompile, Run: func(context.Context, string) (string, error) { return evidence, nil }},
		{ID: "neighbors", Level: repairValidationNeighborhoodRegression, Run: func(context.Context, string) (string, error) {
			return evidence, errors.New("patches disagree on shared API")
		}},
	})
	if err != nil || run.Passed || len(run.Results) != 2 {
		t.Fatalf("run=%+v err=%v", run, err)
	}
}

func TestEpochBarrierFailedGOODBlocksReview(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evidence := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	reviewCalled := false
	checks := []repairValidationCheck{
		{ID: "suite", Level: repairValidationCompleteSuite, Run: func(context.Context, string) (string, error) { return evidence, nil }},
		{ID: "GOOD-19", Level: repairValidationAllGOOD, Run: func(context.Context, string) (string, error) {
			return evidence, errors.New("known-good oracle regressed")
		}},
		{ID: "review", Level: repairValidationAdversarialReview, Run: func(context.Context, string) (string, error) { reviewCalled = true; return evidence, nil }},
	}
	run, err := runEpochBarrier(t.Context(), candidate, checks)
	if err != nil || run.Passed || reviewCalled {
		t.Fatalf("run=%+v reviewCalled=%v err=%v", run, reviewCalled, err)
	}
}

func TestEpochBarrierCannotOmitAnApplicableGOOD(t *testing.T) {
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evidence := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	checks := []repairValidationCheck{{ID: "suite", Level: repairValidationCompleteSuite, Run: func(context.Context, string) (string, error) { return evidence, nil }}, {ID: "GOOD-1", Level: repairValidationAllGOOD, Run: func(context.Context, string) (string, error) { return evidence, nil }}}
	if _, err := runEpochBarrierForGOOD(t.Context(), candidate, checks, []string{"GOOD-1", "GOOD-2"}); err == nil {
		t.Fatal("barrier omitted applicable GOOD-2")
	}
	run, err := runEpochBarrierForGOOD(t.Context(), candidate, checks, []string{"GOOD-1"})
	if err != nil || !run.Passed {
		t.Fatalf("complete barrier=%+v err=%v", run, err)
	}
}

func TestExecutedValidationLevelsPersistAgainstExactCandidate(t *testing.T) {
	projectID, _ := domain.ParseProjectID("prj_018f0c12-3456-7abc-8def-0123456789ab")
	epochID, _ := domain.ParseRepairEpochID("rep_018f0c12-3456-7abc-8def-0123456789ac")
	candidate := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	recorder := &capturedRepairGateRecorder{}
	run := repairValidationRun{CandidateHash: candidate, Results: []repairValidationResult{
		{CheckID: "compile", Level: repairValidationAffectedCompile, CandidateHash: candidate, EvidenceHash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Passed: true},
		{CheckID: "focused", Level: repairValidationFocusedTests, CandidateHash: candidate, EvidenceHash: "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc", Passed: false, Failure: "failed"},
	}}
	if err := persistRepairValidationRun(t.Context(), recorder, projectID, epochID, run); err != nil {
		t.Fatal(err)
	}
	if len(recorder.values) != 2 || recorder.values[0].CandidateHash.String() != candidate || recorder.values[0].Level != 2 || recorder.values[1].Passed {
		t.Fatalf("persisted=%+v", recorder.values)
	}
}

func TestCanonicalRepairValidationBindsAuthorityOracleAndEnvironment(t *testing.T) {
	hash := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	binding := repairValidationBinding{CandidateHash: hash, AuthorityManifestHash: hash, OracleManifestHash: hash, EnvironmentHash: hash}
	check := repairValidationCheck{ID: "apply", Level: repairValidationApply, Run: func(context.Context, string) (string, error) { return hash, nil }}
	run, err := runBoundRepairValidationRange(t.Context(), binding, repairValidationApply, repairValidationApply, []repairValidationCheck{check})
	if err != nil || len(run.Results) != 1 {
		t.Fatalf("run=%+v err=%v", run, err)
	}
	result := run.Results[0]
	if result.AuthorityManifestHash != hash || result.OracleManifestHash != hash || result.EnvironmentHash != hash {
		t.Fatalf("unbound result=%+v", result)
	}
	binding.AuthorityManifestHash = ""
	if _, err := runBoundRepairValidationRange(t.Context(), binding, repairValidationApply, repairValidationApply, []repairValidationCheck{check}); err == nil {
		t.Fatal("stale authority binding accepted")
	}
}
