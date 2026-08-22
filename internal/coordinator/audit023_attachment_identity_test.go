package coordinator

import (
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// TestAUDIT023_SendMessageThroughGeneratedThreadClientDistinguishesArtifactAndAtomIdentity
// covers AUDIT-023, reconciling M17-085.
//
// The composer's repository file/symbol picker (web/frontend/composer/model.go's
// RepositoryAttachment) models a file attachment as carrying a
// domain.ArtifactID and a symbol attachment as carrying a domain.AtomID, and
// composer.RepositoryAttachment.Validate() already refuses to build either
// value with the other kind's identity or with no identity at all. That is a
// client-side, in-memory guarantee. This test proves the SAME discrimination
// holds at the actual authority boundary: the generated ThreadServiceClient's
// SendMessage RPC, driven against the real, production ThreadService
// (internal/coordinator/thread_service.go) backed by real SQLite, not a local
// stub or a fake.
//
// SendMessageRequest.attachment_ids is a repeated StableIdentity -- a generic
// envelope, not an artifact-typed field -- so nothing at the wire syntax level
// stops a caller from putting an atom identity where a file attachment
// belongs. What stops it is internal/transport.ArtifactIDFromProto, which
// checks the envelope's declared Kind before parsing the value
// (internal/transport/identity.go, internal/transport/boundary.go). This
// proves that check is live in the real service: a genuine ARTIFACT-kind
// identity is accepted and stored, and an ATOM-kind identity in the exact
// same field is refused as InvalidArgument -- never silently reinterpreted as
// an artifact -- which is the "cannot be substituted for one another" AUDIT-023
// asks for.
//
// PIPE-051c gave atoms an exact semantic-contract identity distinct from a
// file path; domain.ArtifactID (prefix "art") and domain.AtomID (prefix
// "atm") are the two identity schemes that contract separated, and this is
// where a client-facing RPC is shown to keep them separated too.
func TestAUDIT023_SendMessageThroughGeneratedThreadClientDistinguishesArtifactAndAtomIdentity(t *testing.T) {
	engine := startEngineFixture(t, &scriptedEngineModel{})

	connection, err := grpc.NewClient(
		engine.application.TaskControlAddress(),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	ctx := metadata.AppendToOutgoingContext(
		t.Context(), transport.SessionMetadataKey, engine.application.BrowserSessionSecret(),
	)
	client := codefluxv1.NewThreadServiceClient(connection)

	threadID, err := transport.ThreadIDToProto(engine.threadID)
	if err != nil {
		t.Fatal(err)
	}

	// A genuine, server-shaped ARTIFACT identity in the file-attachment slot
	// is accepted: this is composer.NewFileAttachment's identity, presented
	// the way the real wire carries it. message_attachments.artifact_id is a
	// real foreign key into artifacts(id) (migrations/000016), so the fixture
	// records one real artifact row rather than minting a bare identity --
	// exactly the "no path from a repository file to a real ArtifactID today"
	// gap AUDIT-023 also surfaces: only a task-produced artifact gets a row.
	repository, err := engine.repositories.GetRepository(t.Context(), engine.repositoryID)
	if err != nil {
		t.Fatal(err)
	}
	artifact, err := engine.repositories.RecordProducedArtifact(t.Context(), storage.RecordArtifact{
		ProjectID: repository.ProjectID, RepositoryID: &engine.repositoryID,
		Type: "generated-source", Path: "cmd/auditreview/main.go",
		Content: []byte("package main\n"), MediaType: "text/plain",
		StorageClass: storage.ArtifactPermanentSemantic,
	})
	if err != nil {
		t.Fatal(err)
	}
	artifactID := artifact.ID
	artifactIdentity, err := transport.ArtifactIDToProto(artifactID)
	if err != nil {
		t.Fatal(err)
	}
	accepted, err := client.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control: &codefluxv1.MutationControl{
			IdempotencyKey:   "audit-023-artifact-attachment",
			ExpectedRevision: currentThreadRevision(t, engine),
		},
		ThreadId:      threadID,
		Body:          "See the attached file.",
		AttachmentIds: []*codefluxv1.StableIdentity{artifactIdentity},
	})
	if err != nil {
		t.Fatalf("SendMessage with a genuine artifact attachment = %v", err)
	}
	gotAttachments := accepted.GetMessage().GetAttachmentIds()
	if len(gotAttachments) != 1 ||
		gotAttachments[0].GetKind() != codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT ||
		gotAttachments[0].GetValue() != artifactID.String() {
		t.Fatalf("stored attachment identity = %#v, want the artifact identity round-tripped", gotAttachments)
	}

	// composer.NewSymbolAttachment's identity -- a real, well-formed ATOM
	// identity -- presented in the SAME field. This is the substitution
	// AUDIT-023 asks to prove cannot happen: an atom identity must not be
	// silently accepted or coerced into an artifact attachment.
	atomID, err := domain.NewAtomID()
	if err != nil {
		t.Fatal(err)
	}
	atomIdentity, err := transport.AtomIDToProto(atomID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.SendMessage(ctx, &codefluxv1.SendMessageRequest{
		Control: &codefluxv1.MutationControl{
			IdempotencyKey:   "audit-023-atom-as-attachment",
			ExpectedRevision: currentThreadRevision(t, engine),
		},
		ThreadId:      threadID,
		Body:          "An atom identity where a file attachment belongs.",
		AttachmentIds: []*codefluxv1.StableIdentity{atomIdentity},
	})
	// internal/transport.MapError deliberately generalizes every
	// RequestValidationError's message to "The request contains an invalid
	// value." before it crosses the wire (internal/transport/boundary.go) --
	// a repository-wide convention that keeps validation detail out of
	// client-visible text, not something specific to attachments. The field
	// name (ArtifactIDFromProto's "attachment_ids has an invalid typed
	// identity: ...") is asserted directly against the untranslated error in
	// TestArtifactIDFromProtoRejectsAnAtomIdentity below; what this call
	// proves is that the real service actually reaches that refusal rather
	// than accepting or reinterpreting the atom identity.
	if status.Code(err) != codes.InvalidArgument {
		t.Fatalf("SendMessage with an atom identity as attachment: code = %v (%v), want InvalidArgument", status.Code(err), err)
	}

	// The refused message must not have been recorded: a rejected attachment
	// cannot leave a partial or reinterpreted trace.
	page, err := client.GetThreadPage(ctx, &codefluxv1.GetThreadPageRequest{
		ThreadId: threadID, Page: &codefluxv1.PageRequest{Limit: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, message := range page.GetMessages() {
		if message.GetBody().GetValue() == "An atom identity where a file attachment belongs." {
			t.Fatalf("a message with a refused atom attachment was nonetheless stored: %#v", message)
		}
	}
}

// currentThreadRevision reads the exact thread revision SendMessage's
// optimistic control must carry, straight from the same repository the
// production RPC reads it from.
func currentThreadRevision(t *testing.T, engine engineFixture) *uint64 {
	t.Helper()
	thread, err := engine.repositories.GetThread(t.Context(), engine.threadID)
	if err != nil {
		t.Fatal(err)
	}
	revision := thread.Revision
	return &revision
}
