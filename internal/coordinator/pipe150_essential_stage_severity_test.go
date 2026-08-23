package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// Essential-only refinement extends to certification severity: rung 151
// pass 38 produced a program the harness itself verified byte-exact and
// adversarially robust, and still ended paused because the quality stages
// the coding loop deliberately stopped asking for (contracts, fuzz targets,
// per-atom tests) failed by construction. Under essential mode those stages
// are advisory — recorded, never silent — while the correctness spine stays
// hard, and the strict path defers nothing.
func TestEssentialModeDefersQualityStagesToAdvisory(t *testing.T) {
	t.Setenv(refinementModeEnvironment, "essential")
	for _, stage := range []pipeline.Number{
		pipeline.StageContracts, pipeline.StageAtomFuzz,
		pipeline.StageAtomMutation, pipeline.StageAntiPatterns,
		pipeline.StagePathCoverage,
	} {
		if !stageIsAdvisory(stage) {
			t.Fatalf("stage %d must be advisory under essential mode", stage)
		}
	}
	for _, stage := range []pipeline.Number{
		pipeline.StageAssembly, pipeline.StageProgram,
		pipeline.StageIntegrationTests, pipeline.StageEndToEndTests,
		pipeline.StageAdversarial, pipeline.StageAcceptanceOracle,
		pipeline.StageEvidenceBundle, pipeline.StageDeliver,
	} {
		if stageIsAdvisory(stage) {
			t.Fatalf("stage %d is part of the correctness spine and must "+
				"stay hard even under essential mode", stage)
		}
	}
}

func TestStrictModeDefersNoQualityStage(t *testing.T) {
	t.Setenv(refinementModeEnvironment, "")
	for _, stage := range []pipeline.Number{
		pipeline.StageContracts, pipeline.StageAtomFuzz,
		pipeline.StageAtomMutation,
	} {
		if stageIsAdvisory(stage) {
			t.Fatalf("stage %d went advisory on the strict path — essential "+
				"mode must be an explicit choice", stage)
		}
	}
}
