package coordinator

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/checkpoint"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

func TestAUDIT009e2_ProviderFailureRecoveryUsesDurableAttemptBoundaries(
	t *testing.T,
) {
	for _, boundary := range []string{
		"before-intent",
		"after-intent",
		"after-effect",
		"after-outcome",
	} {
		t.Run(boundary, func(t *testing.T) {
			fixture := newAUDIT009dFixtureWithSettings(t, true)
			checkpointing, err := newApplicationCheckpointing(
				filepath.Join(t.TempDir(), "codeflux.sqlite3"),
				fixture.repositories,
			)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := checkpointing.close(); err != nil {
					t.Errorf("close checkpointing: %v", err)
				}
			})
			fixture = prepareAUDIT009eWorktree(t, fixture, checkpointing)
			provider := seedAUDIT009eProviderBoundary(t, fixture, boundary)

			checkpointID, err := checkpointing.checkpoints.CapturePauseCheckpoint(
				t.Context(), storage.TaskControlSnapshot{
					TaskID: fixture.taskID, RunID: fixture.runID,
				},
				"audit-009e2-"+boundary+"-checkpoint",
			)
			if err != nil {
				t.Fatal(err)
			}
			persisted, err := fixture.repositories.LatestCheckpoint(
				t.Context(), fixture.taskID, fixture.runID,
			)
			if err != nil {
				t.Fatal(err)
			}
			if persisted.ID != checkpointID {
				t.Fatalf("latest checkpoint = %s, captured = %s", persisted.ID, checkpointID)
			}
			canonical, err := checkpoint.DecodeCanonicalState(
				persisted.StateJSON, persisted.StateSHA256,
			)
			if err != nil {
				t.Fatal(err)
			}
			actions, err := fixture.repositories.ReadRecoveryActionObservation(
				t.Context(), fixture.taskID, fixture.runID,
				persisted.CheckpointEventSequence,
			)
			if err != nil {
				t.Fatal(err)
			}
			assessment, err := ClassifyCheckpointRecovery(
				RecoveryClassificationInput{
					CheckpointID:            checkpointID,
					CheckpointEventSequence: persisted.CheckpointEventSequence,
					Checkpoint:              canonical.Snapshot,
					Observation: audit009eRecoveryObservation(
						canonical.Snapshot,
						persisted.CheckpointEventSequence,
						persisted.PreservedRef,
						actions,
					),
				},
			)
			if err != nil {
				t.Fatal(err)
			}
			wantAmbiguous := boundary == "after-intent" || boundary == "after-effect"
			if canonical.Snapshot.ExternalOutcomeAmbiguous != wantAmbiguous {
				t.Fatalf(
					"%s checkpoint ambiguity = %t, want %t",
					boundary,
					canonical.Snapshot.ExternalOutcomeAmbiguous,
					wantAmbiguous,
				)
			}
			if wantAmbiguous {
				if assessment.Classification != RecoveryReconcileRequired ||
					len(assessment.ActionsThatMustNotBeRepeated) != 1 ||
					!hasRecoveryFinding(
						assessment.Findings,
						RecoveryFindingAmbiguousExternalAction,
					) {
					t.Fatalf("%s recovery assessment = %#v", boundary, assessment)
				}
			} else if assessment.Classification != RecoverySafeResume ||
				len(assessment.ActionsThatMustNotBeRepeated) != 0 {
				t.Fatalf("%s recovery assessment = %#v", boundary, assessment)
			}

			reconcileAUDIT009eProviderBoundary(t, fixture, boundary, provider)
		})
	}
}

type audit009eProviderBoundary struct {
	request  storage.ProviderLogicalRequest
	recorder *ProviderAttemptRecorder
	physical providers.PhysicalAttempt
}

func seedAUDIT009eProviderBoundary(
	t *testing.T,
	fixture audit009dFixture,
	boundary string,
) audit009eProviderBoundary {
	t.Helper()
	if boundary == "before-intent" {
		return audit009eProviderBoundary{}
	}
	modelRequestID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	if err := fixture.journal.recordModelRequest(t.Context(), modelRequestID); err != nil {
		t.Fatal(err)
	}
	request, err := fixture.repositories.GetProviderLogicalRequest(
		t.Context(), modelRequestID,
	)
	if err != nil {
		t.Fatal(err)
	}
	result := audit009eProviderBoundary{request: request}
	if boundary == "after-intent" {
		return result
	}
	request, err = fixture.repositories.TransitionProviderLogicalRequest(
		t.Context(), storage.TransitionProviderLogicalRequest{
			ID: request.ID, ExpectedRevision: request.Revision,
			From:             storage.ProviderLogicalRequestPlanned,
			To:               storage.ProviderLogicalRequestInFlight,
			AccountingStatus: storage.ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := NewProviderAttemptRecorder(fixture.repositories)
	if err != nil {
		t.Fatal(err)
	}
	physical := providers.PhysicalAttempt{
		Identity: providers.RequestIdentity{
			ModelRequestID: modelRequestID,
			Provider:       fixture.journal.model.Provider,
			Model:          fixture.journal.model,
			RequestHash:    request.RequestSHA256,
		},
		Number: 1, StartedAt: time.Now().UTC(),
	}
	if err := recorder.PrepareProviderAttempt(t.Context(), physical); err != nil {
		t.Fatal(err)
	}
	result = audit009eProviderBoundary{
		request: request, recorder: recorder, physical: physical,
	}
	if boundary == "after-effect" {
		return result
	}
	completeAUDIT009eProviderAttempt(
		t,
		recorder,
		physical,
		providers.AttemptFailed,
		nil,
	)
	request, err = fixture.repositories.TransitionProviderLogicalRequest(
		t.Context(), storage.TransitionProviderLogicalRequest{
			ID: request.ID, ExpectedRevision: request.Revision,
			From:             storage.ProviderLogicalRequestInFlight,
			To:               storage.ProviderLogicalRequestFailed,
			AccountingStatus: storage.ProviderAccountingUnknown,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	result.request = request
	return result
}

func reconcileAUDIT009eProviderBoundary(
	t *testing.T,
	fixture audit009dFixture,
	boundary string,
	provider audit009eProviderBoundary,
) {
	t.Helper()
	switch boundary {
	case "before-intent":
		if rows, err := fixture.repositories.CountRowsForTest(
			"provider_logical_requests",
		); err != nil || rows != 0 {
			t.Fatalf("before-intent provider rows = %d, %v", rows, err)
		}
	case "after-intent":
		cancelled, err := fixture.repositories.TransitionProviderLogicalRequest(
			t.Context(), storage.TransitionProviderLogicalRequest{
				ID:               provider.request.ID,
				ExpectedRevision: provider.request.Revision,
				From:             storage.ProviderLogicalRequestPlanned,
				To:               storage.ProviderLogicalRequestCancelled,
				AccountingStatus: storage.ProviderAccountingUnknown,
			},
		)
		if err != nil || cancelled.State != storage.ProviderLogicalRequestCancelled {
			t.Fatalf("pre-I/O reconciliation = %#v, %v", cancelled, err)
		}
	case "after-effect":
		completeAUDIT009eProviderAttempt(
			t,
			provider.recorder,
			provider.physical,
			providers.AttemptRetryUnsafePartial,
			&providers.PartialEffectEvidence{
				ProviderAck: true, StreamedOutput: true,
			},
		)
		unknown, err := fixture.repositories.TransitionProviderLogicalRequest(
			t.Context(), storage.TransitionProviderLogicalRequest{
				ID:               provider.request.ID,
				ExpectedRevision: provider.request.Revision,
				From:             storage.ProviderLogicalRequestInFlight,
				To:               storage.ProviderLogicalRequestOutcomeUnknown,
				AccountingStatus: storage.ProviderAccountingUnknown,
			},
		)
		if err != nil || unknown.State != storage.ProviderLogicalRequestOutcomeUnknown {
			t.Fatalf("ambiguous reconciliation = %#v, %v", unknown, err)
		}
	case "after-outcome":
		attribution, err := fixture.repositories.GetProviderRequestAttribution(
			t.Context(), provider.request.ID,
		)
		if err != nil {
			t.Fatal(err)
		}
		if attribution.Request.State != storage.ProviderLogicalRequestFailed ||
			len(attribution.Attempts) != 1 ||
			attribution.Attempts[0].Attempt.State != storage.ProviderRequestAttemptFailed ||
			attribution.Attempts[0].Accounting == nil {
			t.Fatalf("known provider outcome attribution = %#v", attribution)
		}
	}
}

func completeAUDIT009eProviderAttempt(
	t *testing.T,
	recorder *ProviderAttemptRecorder,
	physical providers.PhysicalAttempt,
	disposition providers.AttemptDisposition,
	partial *providers.PartialEffectEvidence,
) {
	t.Helper()
	failure := &providers.Failure{
		Kind:      providers.FailureUnavailable,
		Retryable: true,
		Cause:     errors.Join(providers.ErrUnavailable, providers.ErrTransport),
	}
	if err := recorder.CompleteProviderAttempt(
		t.Context(), providers.AttemptRecord{
			PhysicalAttempt: physical,
			FinishedAt:      physical.StartedAt.Add(time.Millisecond),
			Disposition:     disposition,
			Err:             failure,
			PartialEvidence: partial,
		},
	); err != nil {
		t.Fatal(err)
	}
}

func audit009eRecoveryObservation(
	snapshot checkpoint.Snapshot,
	eventSequence uint64,
	preservedRef string,
	actions storage.RecoveryActionObservation,
) RecoveryObservation {
	return RecoveryObservation{
		RepositoryPathMatches:     true,
		RepositoryIdentityMatches: true,
		BaseRevisionAvailable:     true,
		WorktreeExists:            true,
		WorktreeOwned:             true,
		WorktreeBindingRevision:   snapshot.WorktreeBindingRevision,
		WorktreeHead:              snapshot.WorktreeHead,
		DirtyFiles:                append([]checkpoint.DirtyFileHash(nil), snapshot.DirtyFiles...),
		DiffSHA256:                snapshot.DiffSHA256,
		PolicyCompatible:          true,
		ProviderCompatible:        true,
		ToolsCompatible:           true,
		DurableEventSequence:      eventSequence,
		CompletedActionIDs:        append([]string(nil), actions.CompletedActionIDs...),
		AmbiguousExternalActions: append(
			[]checkpoint.AmbiguousExternalAction(nil),
			actions.AmbiguousExternalActions...,
		),
		PatchAvailable: true,
		PatchLocator:   preservedRef,
	}
}
