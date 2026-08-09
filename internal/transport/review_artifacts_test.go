package transport

import (
	"context"
	"errors"
	"testing"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// taskArtifactApplicationStub answers with whatever a test hands it.
type taskArtifactApplicationStub struct {
	page       TaskArtifactPage
	content    TaskArtifactContent
	listErr    error
	getErr     error
	sawTask    domain.TaskID
	sawArtifac domain.ArtifactID
	sawCursor  string
}

func (stub *taskArtifactApplicationStub) ListTaskArtifacts(
	_ context.Context, query ListTaskArtifactsQuery,
) (TaskArtifactPage, error) {
	stub.sawTask, stub.sawCursor = query.TaskID, query.Cursor
	return stub.page, stub.listErr
}

func (stub *taskArtifactApplicationStub) GetTaskArtifact(
	_ context.Context, taskID domain.TaskID, artifactID domain.ArtifactID,
) (TaskArtifactContent, error) {
	stub.sawTask, stub.sawArtifac = taskID, artifactID
	return stub.content, stub.getErr
}

func newArtifactReviewService(t *testing.T, artifacts TaskArtifactApplication) *ReviewService {
	t.Helper()
	service, err := NewReviewService(
		&editorOpenApplicationStub{}, &reviewEvidenceApplicationStub{},
	)
	if err != nil {
		t.Fatal(err)
	}
	if artifacts != nil {
		if err := service.ConfigureTaskArtifacts(artifacts); err != nil {
			t.Fatal(err)
		}
	}
	return service
}

func newArtifactTestTaskID(t *testing.T) domain.TaskID {
	t.Helper()
	id, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func newArtifactTestArtifactID(t *testing.T) domain.ArtifactID {
	t.Helper()
	id, err := domain.NewArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestFE006cListingCarriesMetadataAndNeverContent is the property the whole
// two-RPC split exists for: a listing describes rows, it does not ship them.
//
// The generated ListTaskArtifactsResponse has no content field at all, so this
// asserts what a reader can actually observe -- that every descriptive field
// arrives intact and the response type itself cannot carry bytes.
func TestFE006cListingCarriesMetadataAndNeverContent(t *testing.T) {
	created := time.Date(2026, 8, 8, 12, 0, 0, 0, time.UTC)
	artifactID := newArtifactTestArtifactID(t)
	stub := &taskArtifactApplicationStub{page: TaskArtifactPage{
		Artifacts: []TaskArtifactSummaryRecord{{
			ArtifactID:   artifactID,
			Type:         "generated-source",
			MediaType:    "text/x-go",
			StorageClass: "permanent-semantic",
			SizeBytes:    41,
			ContentHash:  "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
			Path:         "cmd/generated/main.go",
			CreatedAt:    created,
		}},
		NextCursor: "sealed-cursor", HasMore: true,
	}}
	service := newArtifactReviewService(t, stub)
	taskID := newArtifactTestTaskID(t)

	response, err := service.ListTaskArtifacts(t.Context(), &codefluxv1.ListTaskArtifactsRequest{
		TaskId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
			Value: taskID.String(),
		},
		Page: &codefluxv1.PageRequest{Limit: 25, Cursor: "carried"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stub.sawTask != taskID || stub.sawCursor != "carried" {
		t.Fatalf("application saw task %s cursor %q, want %s and \"carried\"",
			stub.sawTask, stub.sawCursor, taskID)
	}
	if len(response.GetArtifacts()) != 1 {
		t.Fatalf("artifacts = %d, want 1", len(response.GetArtifacts()))
	}
	summary := response.GetArtifacts()[0]
	switch {
	case summary.GetArtifactId().GetValue() != artifactID.String():
		t.Fatalf("artifact id = %q", summary.GetArtifactId().GetValue())
	case summary.GetArtifactId().GetKind() != codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT:
		t.Fatalf("artifact identity kind = %v", summary.GetArtifactId().GetKind())
	case summary.GetArtifactType() != "generated-source":
		t.Fatalf("artifact type = %q", summary.GetArtifactType())
	case summary.GetStorageClass() != "permanent-semantic":
		t.Fatalf("storage class = %q -- the field the store carries, not a guess",
			summary.GetStorageClass())
	case summary.GetSizeBytes() != 41:
		t.Fatalf("size = %d, want 41", summary.GetSizeBytes())
	case summary.GetRepositoryRelativePath().GetWorkspaceRelativeSlashPath() != "cmd/generated/main.go":
		t.Fatalf("path = %q -- a listing that cannot name the file is FE-006d's defect",
			summary.GetRepositoryRelativePath().GetWorkspaceRelativeSlashPath())
	case !summary.GetCreatedAt().AsTime().Equal(created):
		t.Fatalf("created at = %v, want %v", summary.GetCreatedAt().AsTime(), created)
	}
	// The path describes a durable record, not a working tree that was never
	// consulted. Claiming existence here would be asserting something this
	// read did not check.
	if summary.GetRepositoryRelativePath().GetExists() ||
		summary.GetRepositoryRelativePath().GetDirectory() {
		t.Fatal("the summary claims working-tree facts it never established")
	}
	if response.GetPage().GetNextCursor() != "sealed-cursor" || !response.GetPage().GetHasMore() {
		t.Fatalf("page = %#v, want the application's own cursor and has-more", response.GetPage())
	}
}

// TestFE006cAnotherTasksArtifactIsRefusedAsNotFound proves the refusal reaches
// the wire unchanged, and -- the part that matters -- that it is byte-identical
// to the answer for an artifact that does not exist anywhere.
//
// If these two ever diverge, a caller can enumerate another task's output by
// guessing identities and reading the difference between two error codes.
func TestFE006cAnotherTasksArtifactIsRefusedAsNotFound(t *testing.T) {
	request := &codefluxv1.GetTaskArtifactRequest{
		TaskId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
			Value: newArtifactTestTaskID(t).String(),
		},
		ArtifactId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
			Value: newArtifactTestArtifactID(t).String(),
		},
	}

	// Both cases arrive at transport as the same error, because the store
	// refuses to distinguish them. Assert the wire answer matches too.
	crossTask := newArtifactReviewService(t,
		&taskArtifactApplicationStub{getErr: ErrTaskArtifactNotFound})
	absent := newArtifactReviewService(t,
		&taskArtifactApplicationStub{getErr: ErrTaskArtifactNotFound})

	_, crossErr := crossTask.GetTaskArtifact(t.Context(), request)
	_, absentErr := absent.GetTaskArtifact(t.Context(), request)
	if status.Code(crossErr) != codes.NotFound {
		t.Fatalf("cross-task read code = %v, want NotFound", status.Code(crossErr))
	}
	if status.Code(absentErr) != codes.NotFound {
		t.Fatalf("absent read code = %v, want NotFound", status.Code(absentErr))
	}
	if status.Convert(crossErr).Message() != status.Convert(absentErr).Message() {
		t.Fatalf("a cross-task read says %q and a missing artifact says %q; "+
			"the difference is enough to enumerate another task's output",
			status.Convert(crossErr).Message(), status.Convert(absentErr).Message())
	}
}

// TestFE006cAnUnconfiguredCoordinatorRefusesRatherThanReportingNoWork is the
// boundary that stops a wiring mistake from looking like a fact about a task.
func TestFE006cAnUnconfiguredCoordinatorRefusesRatherThanReportingNoWork(t *testing.T) {
	service := newArtifactReviewService(t, nil)
	response, err := service.ListTaskArtifacts(t.Context(), &codefluxv1.ListTaskArtifactsRequest{
		TaskId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
			Value: newArtifactTestTaskID(t).String(),
		},
	})
	if status.Code(err) != codes.Unimplemented {
		t.Fatalf("code = %v, want Unimplemented; an empty list would read as "+
			"\"this task produced nothing\", which is a different claim", status.Code(err))
	}
	if response != nil {
		t.Fatalf("response = %#v, want none alongside a refusal", response)
	}
}

// TestFE006cAnInvalidCursorIsRejectedNotIgnored keeps a forged or stale cursor
// from silently restarting the page at the beginning.
func TestFE006cAnInvalidCursorIsRejectedNotIgnored(t *testing.T) {
	service := newArtifactReviewService(t,
		&taskArtifactApplicationStub{listErr: ErrTaskArtifactInvalidCursor})
	_, err := service.ListTaskArtifacts(t.Context(), &codefluxv1.ListTaskArtifactsRequest{
		TaskId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
			Value: newArtifactTestTaskID(t).String(),
		},
		Page: &codefluxv1.PageRequest{Cursor: "forged"},
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("code = %v, want InvalidArgument", status.Code(err))
	}
}

// TestFE006cAMalformedTaskIdentityIsRefusedBeforeAnyRead stops a bad request
// reaching the store at all.
func TestFE006cAMalformedTaskIdentityIsRefusedBeforeAnyRead(t *testing.T) {
	stub := &taskArtifactApplicationStub{}
	service := newArtifactReviewService(t, stub)
	_, err := service.ListTaskArtifacts(t.Context(), &codefluxv1.ListTaskArtifactsRequest{
		TaskId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_TASK,
			Value: "not-a-task-identity",
		},
	})
	if err == nil {
		t.Fatal("a malformed task identity was accepted")
	}
	var validation *RequestValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("err = %v, want a request validation error", err)
	}
	if !stub.sawTask.IsZero() {
		t.Fatal("the application was called with a task identity that never parsed")
	}
}
