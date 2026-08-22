package assurance

import (
	"context"
	"path/filepath"
	"testing"

	"codeflux.dev/codeflux/internal/coordinator"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/planning"
	"codeflux.dev/codeflux/internal/storage"
)

// assuranceFixture builds a real, migrated SQLite database and one task to
// record pipeline stages against -- the same real-database discipline
// AGENTS.md's Testing and Verification section requires, exercised the way
// internal/coordinator's own tests build one (see
// internal/coordinator/agent_stage_recall_test.go's recallFixture), since
// this package deliberately does not import internal/storage from its
// non-test files and so has no test-only opener of its own to reuse.
func assuranceFixture(t *testing.T) (*storage.Repositories, domain.TaskID) {
	t.Helper()
	root := t.TempDir()
	database, err := storage.Open(context.Background(), storage.OpenOptions{
		Path: filepath.Join(root, "codeflux.sqlite3"),
	})
	if err != nil {
		t.Fatalf("open fixture database: %v", err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if _, err := database.Migrate(context.Background(), storage.MigrationOptions{
		ApplicationVersion: "lad078-assurance-test",
	}); err != nil {
		t.Fatalf("migrate fixture database: %v", err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatalf("build fixture repositories: %v", err)
	}

	projectID, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateProject(context.Background(), storage.CreateProject{
		ID: projectID, Name: "lad078-assurance-fixture",
	}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	repositoryID, err := domain.NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateRepository(context.Background(), storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: "/fixture/lad078", GitIdentity: "git-lad078",
	}); err != nil {
		t.Fatalf("create repository: %v", err)
	}
	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(context.Background(), storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "LAD-078 assurance fixture",
	}); err != nil {
		t.Fatalf("create thread: %v", err)
	}
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(context.Background(), storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelContractChecked,
		SettingsRevision:  0,
		IdempotencyKey:    "lad078-assurance-task",
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	return repositories, taskID
}

// recordSatisfiedStage writes one satisfied stage at the given evidence
// level and returns nothing -- test helper, real SQLite write.
func recordSatisfiedStage(
	t *testing.T,
	repositories *storage.Repositories,
	taskID domain.TaskID,
	stage pipeline.Number,
	level domain.AssuranceLevel,
) {
	t.Helper()
	if _, err := repositories.RecordPipelineStageResult(context.Background(), storage.RecordPipelineStage{
		TaskID: taskID, Attempt: 1, Stage: stage, State: pipeline.StateSatisfied,
		DetailRedacted: "fixture stage",
		EvidenceLevel:  domain.MustEvidenceLevel(level),
	}); err != nil {
		t.Fatalf("record stage %d: %v", stage, err)
	}
}

func stageFactsFromRecords(records []storage.PipelineStageRecord) []StageEvidenceFact {
	facts := make([]StageEvidenceFact, 0, len(records))
	for _, record := range records {
		facts = append(facts, StageEvidenceFact{
			Stage: record.Stage, Name: record.Name, State: record.State,
			EvidenceLevel: record.EvidenceLevel,
		})
	}
	return facts
}

// TestLAD078_FullyGreenRuntimeOnlyRunReportsWeaklyAssuredNotAssured is the
// ticket's headline case: a run where every stage is satisfied -- the
// "green stage name" reading -- but every satisfied stage's evidence is
// AssuranceLevelRuntimeOnly, the weakest of §10's four positive levels. The
// task's own RequiredAssurance (recorded on the real fixture task,
// contract-checked) is never met. LAD-078 exists precisely so this reports
// as weakly-assured, not as assured, from the retained evidence-level
// column rather than the stage state column alone.
func TestLAD078_FullyGreenRuntimeOnlyRunReportsWeaklyAssuredNotAssured(t *testing.T) {
	repositories, taskID := assuranceFixture(t)

	stages := []pipeline.Number{
		pipeline.StageAtoms, pipeline.StageMolecules, pipeline.StageControlFlow,
		pipeline.StageEndToEndTests,
	}
	for _, stage := range stages {
		recordSatisfiedStage(t, repositories, taskID, stage, domain.AssuranceLevelRuntimeOnly)
	}

	records, err := repositories.ListPipelineStages(context.Background(), taskID, 1)
	if err != nil {
		t.Fatalf("list pipeline stages: %v", err)
	}
	if len(records) != len(stages) {
		t.Fatalf("fixture wrote %d stages, read back %d", len(stages), len(records))
	}

	report := CalibrateRunAssurance(RunAssuranceInput{
		Stages:            stageFactsFromRecords(records),
		RequiredAssurance: domain.AssuranceLevelContractChecked,
	})

	if !report.FullyGreen {
		t.Fatalf("expected every stage satisfied to read as fully green, report: %+v", report)
	}
	if !report.WeaklyAssured {
		t.Fatalf("a fully green run whose evidence never rose above runtime-only must report weakly-assured; report: %+v", report)
	}
	if report.Assured {
		t.Fatal("a fully green, runtime-only-evidence run must never report as fully Assured")
	}
	if report.Agreement.EvidenceFloor != domain.AssuranceLevelRuntimeOnly || !report.Agreement.EvidenceFloorKnown {
		t.Fatalf("expected the run's evidence floor to read as runtime-only, got %+v known=%v",
			report.Agreement.EvidenceFloor, report.Agreement.EvidenceFloorKnown)
	}
	if len(report.Agreement.WeakEvidence) != len(stages) {
		t.Fatalf("expected all %d satisfied stages named as weak evidence, got %d: %+v",
			len(stages), len(report.Agreement.WeakEvidence), report.Agreement.WeakEvidence)
	}
}

// TestLAD078_AgreementAndSoundnessAreSeparateFiguresOneHighOneLow proves the
// ticket's core split: contract-to-implementation AGREEMENT (does the code
// do what the contract says) and contract-to-intent SOUNDNESS/COMPLETENESS
// (does the contract say what the requirement meant) are reported as two
// distinct numbers. Neither run below has anything wrong with its stage
// evidence, yet one is soundness-clean and the other is not, in both
// directions, so neither figure can be read as a proxy for the other.
func TestLAD078_AgreementAndSoundnessAreSeparateFiguresOneHighOneLow(t *testing.T) {
	strongStages := []StageEvidenceFact{
		{Stage: pipeline.StageAtoms, Name: "atoms", State: pipeline.StateSatisfied,
			EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelFullyEvaluated)},
		{Stage: pipeline.StageControlFlow, Name: "control-flow", State: pipeline.StateSatisfied,
			EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelFullyEvaluated)},
	}
	cleanObligations := []planning.Obligation{
		{ID: "ob-1", State: planning.ObligationActive},
	}
	cleanClaims := []planning.RefinementClaim{
		{ArtifactID: "artifact-1", ObligationID: "ob-1", Resolution: "covered"},
	}
	cleanCompleteness := coordinator.CompletenessReport{
		Mapped: []coordinator.ObligationSubject{{Kind: coordinator.SubjectDependency, Name: "a->b"}},
	}
	dirtyObligations := []planning.Obligation{
		{ID: "ob-1", State: planning.ObligationActive},
	}
	dirtyClaims := []planning.RefinementClaim{
		// Names an obligation absent from upstream: untraceable.
		{ArtifactID: "artifact-1", ObligationID: "ghost-obligation", Resolution: "covered"},
	}
	dirtyCompleteness := coordinator.CompletenessReport{
		Unmapped: []coordinator.ObligationSubject{{Kind: coordinator.SubjectBoundary, Name: "Decide"}},
	}

	t.Run("agreement high, soundness low", func(t *testing.T) {
		report := CalibrateRunAssurance(RunAssuranceInput{
			Stages: strongStages, RequiredAssurance: domain.AssuranceLevelContractChecked,
			UpstreamObligations: dirtyObligations, RefinementClaims: dirtyClaims,
			Completeness: dirtyCompleteness,
		})
		if !report.Agreement.MeetsRequiredAssurance() || report.Agreement.Percent != 100 {
			t.Fatalf("expected perfect agreement, got %+v", report.Agreement)
		}
		if report.Soundness.Percent >= 100 {
			t.Fatalf("expected soundness below 100 with an untraceable obligation and an unmapped boundary, got %.2f",
				report.Soundness.Percent)
		}
		if report.Assured {
			t.Fatal("a run with named soundness gaps must not report Assured")
		}
	})

	t.Run("soundness high, agreement low", func(t *testing.T) {
		weakStages := []StageEvidenceFact{
			{Stage: pipeline.StageAtoms, Name: "atoms", State: pipeline.StateSatisfied,
				EvidenceLevel: domain.MustEvidenceLevel(domain.AssuranceLevelRuntimeOnly)},
		}
		report := CalibrateRunAssurance(RunAssuranceInput{
			Stages: weakStages, RequiredAssurance: domain.AssuranceLevelFullyEvaluated,
			UpstreamObligations: cleanObligations, RefinementClaims: cleanClaims,
			Completeness: cleanCompleteness,
		})
		if report.Soundness.Percent != 100 {
			t.Fatalf("expected perfect soundness with no gaps, got %.2f (%v)",
				report.Soundness.Percent, report.Soundness.NamedGaps)
		}
		if report.Agreement.MeetsRequiredAssurance() {
			t.Fatal("expected agreement to report the evidence shortfall against the required floor")
		}
	})
}

// TestLAD078_UntraceableObligationAndUnmappedDependencyLowerAndNameTheGap
// proves both of PIPE-078's named soundness gaps independently: adding
// either an untraceable obligation or an unmapped dependency lowers
// MeasureContractIntentSoundness's Percent from a clean baseline, and each
// is named in NamedGaps rather than only reflected in the number.
func TestLAD078_UntraceableObligationAndUnmappedDependencyLowerAndNameTheGap(t *testing.T) {
	upstream := []planning.Obligation{{ID: "ob-clean", State: planning.ObligationActive}}
	claims := []planning.RefinementClaim{
		{ArtifactID: "artifact-1", ObligationID: "ob-clean", Resolution: "covered"},
	}
	baselineCompleteness := coordinator.CompletenessReport{
		Mapped: []coordinator.ObligationSubject{{Kind: coordinator.SubjectDependency, Name: "a->b"}},
	}
	baselineCoverage := ComputeObligationCoverage(upstream, claims)
	baseline := MeasureContractIntentSoundness(baselineCoverage, baselineCompleteness)
	if baseline.Percent != 100 {
		t.Fatalf("expected a clean baseline to report 100, got %.2f (%v)", baseline.Percent, baseline.NamedGaps)
	}
	if len(baseline.NamedGaps) != 0 {
		t.Fatalf("expected no named gaps in the clean baseline, got %v", baseline.NamedGaps)
	}

	t.Run("untraceable obligation", func(t *testing.T) {
		claimsWithGhost := append(append([]planning.RefinementClaim{}, claims...),
			planning.RefinementClaim{ArtifactID: "artifact-2", ObligationID: "ghost", Resolution: "covered"})
		coverage := ComputeObligationCoverage(upstream, claimsWithGhost)
		figure := MeasureContractIntentSoundness(coverage, baselineCompleteness)
		if figure.Percent >= baseline.Percent {
			t.Fatalf("an untraceable obligation must lower the figure: baseline %.2f, got %.2f",
				baseline.Percent, figure.Percent)
		}
		if !containsSubstring(figure.NamedGaps, "untraceable obligation: ghost") {
			t.Fatalf("expected the untraceable obligation named in NamedGaps, got %v", figure.NamedGaps)
		}
	})

	t.Run("unmapped dependency", func(t *testing.T) {
		completenessWithGap := coordinator.CompletenessReport{
			Mapped:   baselineCompleteness.Mapped,
			Unmapped: []coordinator.ObligationSubject{{Kind: coordinator.SubjectDependency, Name: "c->d"}},
		}
		figure := MeasureContractIntentSoundness(baselineCoverage, completenessWithGap)
		if figure.Percent >= baseline.Percent {
			t.Fatalf("an unmapped dependency must lower the figure: baseline %.2f, got %.2f",
				baseline.Percent, figure.Percent)
		}
		if !containsSubstring(figure.NamedGaps, "unmapped dependency: c->d") {
			t.Fatalf("expected the unmapped dependency named in NamedGaps, got %v", figure.NamedGaps)
		}
	})
}

func containsSubstring(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

// TestLAD078_SurvivingDistinctMutantLowersAssuranceEvenWhenEveryStageGreen
// proves the mutation half of the ticket: a surviving DISTINCT mutant is
// evidence the tests are blind, and it must lower assurance regardless of
// how many pipeline stages recorded satisfied. This is real SQLite for the
// stage side, so the "every stage green" half is the same retained,
// migrated record the headline test reads back, not an in-memory stand-in.
func TestLAD078_SurvivingDistinctMutantLowersAssuranceEvenWhenEveryStageGreen(t *testing.T) {
	repositories, taskID := assuranceFixture(t)
	recordSatisfiedStage(t, repositories, taskID, pipeline.StageAtoms, domain.AssuranceLevelFullyEvaluated)
	recordSatisfiedStage(t, repositories, taskID, pipeline.StageControlFlow, domain.AssuranceLevelFullyEvaluated)

	records, err := repositories.ListPipelineStages(context.Background(), taskID, 1)
	if err != nil {
		t.Fatalf("list pipeline stages: %v", err)
	}

	mutants := []MutantRecord{
		{ID: "mutant-1", Classification: planning.ClassificationDistinct, Outcome: planning.MutantCaught},
		{ID: "mutant-2", Classification: planning.ClassificationDistinct, Outcome: planning.MutantSurvived},
	}

	report := CalibrateRunAssurance(RunAssuranceInput{
		Stages:            stageFactsFromRecords(records),
		RequiredAssurance: domain.AssuranceLevelContractChecked,
		MutationRecords:   mutants,
	})

	if !report.FullyGreen {
		t.Fatalf("expected both fixture stages satisfied to read as fully green, report: %+v", report)
	}
	if !report.Mutation.AnySurvivingDistinctMutant() {
		t.Fatalf("expected the surviving distinct mutant to be detected, mutation: %+v", report.Mutation)
	}
	if report.Assured {
		t.Fatal("a run with a surviving distinct mutant must never report Assured, even fully green")
	}
	if !containsSubstring(report.NamedGaps, "surviving distinct mutant: mutant-2") {
		t.Fatalf("expected the surviving mutant named in NamedGaps, got %v", report.NamedGaps)
	}
	if report.Mutation.StrongAssurance {
		t.Fatal("a run with a surviving distinct mutant must never report StrongAssurance")
	}
}

// TestLAD078_ObservationLayerNeverFailsARun proves LAD-078's non-negotiable
// design constraint two ways: structurally, CalibrateRunAssurance has no
// error return at all, which the assignment below asserts at compile time;
// and defensively, a battery of malformed and adversarial retained-fact
// inputs -- nil slices, dangling claim references, duplicate mutant IDs,
// unrecognized classifications, empty everything -- must never panic.
func TestLAD078_ObservationLayerNeverFailsARun(t *testing.T) {
	// Compile-time proof CalibrateRunAssurance cannot return an error: this
	// line fails to compile if the signature ever grows one.
	var _ func(RunAssuranceInput) RunAssuranceReport = CalibrateRunAssurance

	adversarialInputs := []RunAssuranceInput{
		{},
		{Stages: nil, RequiredAssurance: ""},
		{
			Stages: []StageEvidenceFact{{Stage: 0, Name: "", State: "", EvidenceLevel: domain.EvidenceLevelUnknown}},
		},
		{
			// Claims referencing an obligation that does not exist at all.
			RefinementClaims: []planning.RefinementClaim{
				{ArtifactID: "a", ObligationID: "missing-upstream", Resolution: "x"},
				{ArtifactID: "", ObligationID: "", Resolution: ""},
			},
		},
		{
			// Two artifacts claiming the same obligation: duplicated.
			UpstreamObligations: []planning.Obligation{{ID: "dup", State: planning.ObligationActive}},
			RefinementClaims: []planning.RefinementClaim{
				{ArtifactID: "a", ObligationID: "dup", Resolution: "x"},
				{ArtifactID: "b", ObligationID: "dup", Resolution: "y"},
			},
		},
		{
			MutationRecords: []MutantRecord{
				{ID: "", Classification: planning.ClassificationDistinct, Outcome: planning.MutantSurvived},
				{ID: "same", Classification: "not-a-real-classification", Outcome: planning.MutantCaught},
				{ID: "same", Classification: planning.ClassificationDistinct, Outcome: "not-a-real-outcome"},
				{ID: "same", Classification: planning.ClassificationDistinct, Outcome: planning.MutantCaught},
				{ID: "same", Classification: planning.ClassificationEquivalent, Outcome: planning.MutantSurvived},
			},
		},
		{
			Completeness: coordinator.CompletenessReport{
				Unmapped: []coordinator.ObligationSubject{{}, {Kind: "", Name: ""}},
			},
		},
	}

	for index, input := range adversarialInputs {
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					t.Fatalf("adversarial input %d panicked: %v", index, recovered)
				}
			}()
			report := CalibrateRunAssurance(input)
			// The report itself must be internally coherent even on garbage
			// input: no negative counts, no NaN percentages.
			if report.Agreement.Percent < 0 || report.Agreement.Percent > 100 {
				t.Fatalf("adversarial input %d produced an out-of-range agreement percent: %v",
					index, report.Agreement.Percent)
			}
			if report.Soundness.Percent < 0 || report.Soundness.Percent > 100 {
				t.Fatalf("adversarial input %d produced an out-of-range soundness percent: %v",
					index, report.Soundness.Percent)
			}
		}()
	}
}
