package coordinator

import (
	"context"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/validation"
)

// -----------------------------------------------------------------------
// MEM-007: file-to-test mapping extraction, wired at AcceptChange.
// -----------------------------------------------------------------------
//
// episode_lifecycle.go's extractFileToTestMappingOnAccept is the production
// wiring: AcceptChange (review_mutations.go) is the one call site that
// carries both a real sealed evidence-report identity (whose ChangedFiles is
// the exact, real, observed changed-file set MEM-007's own extractor
// requires) and the diff identity validations actually ran against.
//
// The positive path -- reading a sealed report's ChangedFiles back and
// feeding it into ExtractAttributableFileToTestMappingFromEpisode, including
// the provenance carried on the resulting fact's supporting evidence -- is
// proven in internal/storage/memory_fact_extraction_repository_test.go's
// TestMEM007_FileToTestMappingExtractsFromSealedEvidenceReportChangedFiles,
// which reuses evidence_report_repository_test.go's own
// createGraphQueryFixture/createFinalEvidenceReportFixture rather than
// rebuilding a real graph revision, plan approval, and risk classification a
// second time in this package. An end-to-end AcceptChange run through the
// real scripted-model engine was attempted here and abandoned: it requires a
// real "go test <package>" execution the mechanical anti-pattern gate can
// send back for reasons unrelated to this wiring (observed stalling in
// TaskStateRunning past a 90s deadline on unrelated content), which would
// make this test flaky against a gate this ticket does not own.
//
// What this file proves instead is the one thing specific to this package:
// that the wiring SKIPS cleanly on every non-accept decision, since
// RequestRepair/RejectChange/RollbackTask do not carry an unambiguous
// evidence-report identity (mem007FileToTestMappingSource's own doc comment
// in episode_lifecycle.go) and must not guess.

// TestMEM007_NonAcceptDecisionsMintNoFileToTestMapping is the required
// negative test: the zero-value mem007FileToTestMappingSource -- exactly
// what RequestRepair/RejectChange/RollbackTask pass -- must skip extraction
// entirely, even with a real closed episode and a real attributable passing
// check present. Proven directly against the unexported wiring function so a
// regression that started firing on the zero value would be caught here.
func TestMEM007_NonAcceptDecisionsMintNoFileToTestMapping(t *testing.T) {
	execution, scope, taskID, path := mustOpenRunEpisodeFixture(t)
	hash := strings.Repeat("e", 64)
	ctx := context.Background()
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1, FingerprintHash: hash,
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	if episode.ID.IsZero() {
		t.Fatal("expected a real episode for this fixture")
	}
	diffIdentity := strings.Repeat("9", 64)
	mustCreateAttributableValidationRun(t, execution.repositories, episode, taskID, runID, 1,
		validation.CheckTargetedTest, []string{"go", "test", "./internal/widget/..."}, diffIdentity)
	closed, err := execution.repositories.CloseEpisode(ctx, storage.CloseEpisode{
		EpisodeID: episode.ID, EndingRevision: diffIdentity, Outcome: domain.EpisodeOutcomeRejected,
	})
	if err != nil {
		t.Fatal(err)
	}

	// The zero value -- exactly what RequestRepair/RejectChange/RollbackTask
	// pass -- must skip extraction entirely.
	extractFileToTestMappingOnAccept(ctx, execution.repositories, taskID, closed.ID, mem007FileToTestMappingSource{})

	artifacts, err := execution.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		ctx, scope.projectID, scope.repositoryID, domain.MemoryArtifactKindFileToTestMapping)
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 0 {
		t.Fatalf("artifacts = %#v, want none minted for a non-accept decision with no mapping source", artifacts)
	}
}
