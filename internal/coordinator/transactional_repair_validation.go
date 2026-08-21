package coordinator

import (
	"context"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

type repairValidationLevel uint8

const (
	repairValidationApply repairValidationLevel = iota
	repairValidationScope
	repairValidationAffectedCompile
	repairValidationFocusedTests
	repairValidationAffectedGOOD
	repairValidationIntegrationCompile
	repairValidationNeighborhoodRegression
	repairValidationCompleteSuite
	repairValidationAllGOOD
	repairValidationAdversarialReview
)

type repairValidationCheck struct {
	ID    string
	Level repairValidationLevel
	Run   func(context.Context, string) (string, error)
}

type repairValidationResult struct {
	CheckID               string
	Level                 repairValidationLevel
	CandidateHash         string
	EvidenceHash          string
	Passed                bool
	Failure               string
	AuthorityManifestHash string
	OracleManifestHash    string
	EnvironmentHash       string
}

type repairValidationRun struct {
	CandidateHash string
	Results       []repairValidationResult
	HighestPassed repairValidationLevel
	Passed        bool
}

type repairValidationBinding struct {
	CandidateHash, AuthorityManifestHash, OracleManifestHash, EnvironmentHash string
}

func (binding repairValidationBinding) validate() error {
	for _, hash := range []string{binding.CandidateHash, binding.AuthorityManifestHash, binding.OracleManifestHash, binding.EnvironmentHash} {
		if !isCanonicalSHA256(hash) {
			return fmt.Errorf("invalid repair validation freshness binding")
		}
	}
	return nil
}

func runBoundRepairValidationRange(ctx context.Context, binding repairValidationBinding, first, last repairValidationLevel, checks []repairValidationCheck) (repairValidationRun, error) {
	if err := binding.validate(); err != nil {
		return repairValidationRun{}, err
	}
	run, err := runRepairValidationRange(ctx, binding.CandidateHash, first, last, checks)
	if err != nil {
		return repairValidationRun{}, err
	}
	for index := range run.Results {
		run.Results[index].AuthorityManifestHash = binding.AuthorityManifestHash
		run.Results[index].OracleManifestHash = binding.OracleManifestHash
		run.Results[index].EnvironmentHash = binding.EnvironmentHash
	}
	return run, nil
}

func runRepairValidationRange(ctx context.Context, candidateHash string, first, last repairValidationLevel, checks []repairValidationCheck) (repairValidationRun, error) {
	if !isCanonicalSHA256(candidateHash) || first > last || last > repairValidationAdversarialReview {
		return repairValidationRun{}, fmt.Errorf("invalid repair validation boundary")
	}
	selected := make([]repairValidationCheck, 0, len(checks))
	seen := map[string]bool{}
	for _, check := range checks {
		if check.Level < first || check.Level > last {
			continue
		}
		if check.ID == "" || check.Run == nil || seen[check.ID] {
			return repairValidationRun{}, fmt.Errorf("invalid or duplicate repair validation check %q", check.ID)
		}
		seen[check.ID] = true
		selected = append(selected, check)
	}
	sort.SliceStable(selected, func(i, j int) bool {
		if selected[i].Level == selected[j].Level {
			return selected[i].ID < selected[j].ID
		}
		return selected[i].Level < selected[j].Level
	})
	run := repairValidationRun{CandidateHash: candidateHash, Passed: true}
	for _, check := range selected {
		evidenceHash, err := check.Run(ctx, candidateHash)
		result := repairValidationResult{CheckID: check.ID, Level: check.Level, CandidateHash: candidateHash, EvidenceHash: evidenceHash, Passed: err == nil}
		if err != nil {
			result.Failure = err.Error()
			if !isCanonicalSHA256(result.EvidenceHash) {
				result.EvidenceHash = textSHA(result.Failure)
			}
			run.Results = append(run.Results, result)
			run.Passed = false
			return run, nil
		}
		if !isCanonicalSHA256(evidenceHash) {
			return repairValidationRun{}, fmt.Errorf("validation %s returned invalid evidence hash", check.ID)
		}
		run.Results = append(run.Results, result)
		run.HighestPassed = check.Level
	}
	if len(selected) == 0 {
		return repairValidationRun{}, fmt.Errorf("repair validation range %d-%d has no checks", first, last)
	}
	return run, nil
}

type repairGateRecorder interface {
	RecordRepairGateResult(context.Context, storage.RepairGateResult) error
}

// persistRepairValidationRun retains every executed level against the exact
// candidate. A failed run remains evidence; it never records levels the
// fail-fast runner did not execute.
func persistRepairValidationRun(ctx context.Context, recorder repairGateRecorder, projectID domain.ProjectID, epochID domain.RepairEpochID, run repairValidationRun) error {
	if recorder == nil || projectID.IsZero() || epochID.IsZero() || !isCanonicalSHA256(run.CandidateHash) {
		return fmt.Errorf("persist repair validation: invalid scope")
	}
	for _, result := range run.Results {
		candidate, _ := domain.ParseContentHash(result.CandidateHash)
		gateKey, _ := domain.ParseContentHash(textSHA(result.CheckID))
		resultHash, _ := domain.ParseContentHash(result.EvidenceHash)
		id := "repair-gate-" + textSHA(epochID.String() + "\x00" + result.CheckID + "\x00" + result.CandidateHash)[:24]
		if err := recorder.RecordRepairGateResult(ctx, storage.RepairGateResult{ID: id, ProjectID: projectID, EpochID: epochID, CandidateHash: candidate, Level: uint8(result.Level), GateKeyHash: gateKey, ResultHash: resultHash, Passed: result.Passed}); err != nil {
			return err
		}
	}
	return nil
}

func runPatchValidation(ctx context.Context, candidateHash string, checks []repairValidationCheck) (repairValidationRun, error) {
	return runRepairValidationRange(ctx, candidateHash, repairValidationApply, repairValidationAffectedGOOD, checks)
}

func runStageValidation(ctx context.Context, candidateHash string, checks []repairValidationCheck) (repairValidationRun, error) {
	return runRepairValidationRange(ctx, candidateHash, repairValidationIntegrationCompile, repairValidationNeighborhoodRegression, checks)
}

func runEpochBarrier(ctx context.Context, candidateHash string, checks []repairValidationCheck) (repairValidationRun, error) {
	return runRepairValidationRange(ctx, candidateHash, repairValidationCompleteSuite, repairValidationAllGOOD, checks)
}

func runEpochBarrierForGOOD(ctx context.Context, candidateHash string, checks []repairValidationCheck, applicableGOODIDs []string) (repairValidationRun, error) {
	required := make(map[string]bool, len(applicableGOODIDs))
	for _, id := range applicableGOODIDs {
		if id == "" || required[id] {
			return repairValidationRun{}, fmt.Errorf("epoch barrier has invalid applicable GOOD set")
		}
		required[id] = true
	}
	hasSuite := false
	for _, check := range checks {
		if check.Level == repairValidationCompleteSuite {
			hasSuite = true
		}
		if check.Level == repairValidationAllGOOD {
			delete(required, check.ID)
		}
	}
	if !hasSuite || len(required) != 0 {
		return repairValidationRun{}, fmt.Errorf("epoch barrier omitted complete suite or %d applicable GOOD oracle(s)", len(required))
	}
	return runEpochBarrier(ctx, candidateHash, checks)
}
