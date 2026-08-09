package coordinator

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/transport"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
)

// TestStartApplicationBindsToTheNamedRepositoryRatherThanTheOldestRow proves
// the FE-001 defect is fixed: a coordinator started with RepositoryPath set
// binds to that repository specifically, not to whichever bootstrap row
// happens to sort first in the database.
func TestStartApplicationBindsToTheNamedRepositoryRatherThanTheOldestRow(t *testing.T) {
	root := t.TempDir()
	application, err := StartApplication(t.Context(), ApplicationOptions{
		DatabasePath:    filepath.Join(root, "codeflux.sqlite3"),
		BackupDirectory: filepath.Join(root, "backups"),
		ListenAddress:   "127.0.0.1:0", TaskListenAddress: "127.0.0.1:0",
		TaskControls:          &applicationTaskControlStub{},
		RepositoryPath:        filepath.Join(root, "second"),
		RepositoryGitIdentity: strings.Repeat("b", 40),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = application.Shutdown(context.Background()) })

	// A second, earlier-created repository already exists in the same
	// database (minted directly, bypassing StartApplication, to control
	// ordering). If selection still scanned for "the oldest row", this one
	// -- not the one StartApplication was actually pointed at -- would win.
	earlier, err := application.Repositories().EnsureLocalBootstrap(
		t.Context(), filepath.Join(root, "first"), strings.Repeat("a", 40), "first",
	)
	if err != nil {
		t.Fatalf("bootstrap an earlier repository: %v", err)
	}

	bound := application.BoundRepository()
	if bound.RepositoryID.IsZero() {
		t.Fatal("StartApplication with RepositoryPath left BoundRepository unset")
	}
	if bound.RepositoryID == earlier.RepositoryID {
		t.Fatal("the coordinator bound to the earlier repository, not the one it was started against")
	}

	// The RPC resolver must agree with BoundRepository() when asked with no
	// repository named.
	connection, err := grpc.NewClient(
		application.TaskControlAddress(), grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	client := codefluxv1.NewFrontendRouteServiceClient(connection)
	ctx := metadata.AppendToOutgoingContext(
		t.Context(), transport.SessionMetadataKey, application.BrowserSessionSecret(),
	)

	resolved, err := client.ResolveRouteScope(ctx, &codefluxv1.ResolveRouteScopeRequest{})
	if err != nil {
		t.Fatalf("resolve the coordinator's own bound repository: %v", err)
	}
	if resolved.GetRepositoryId().GetValue() != bound.RepositoryID.String() {
		t.Errorf("resolved repository = %s, want the coordinator's bound repository %s",
			resolved.GetRepositoryId().GetValue(), bound.RepositoryID)
	}
	if resolved.GetWorkspaceId().GetValue() != bound.WorkspaceID.String() {
		t.Errorf("resolved workspace = %s, want %s",
			resolved.GetWorkspaceId().GetValue(), bound.WorkspaceID)
	}
	if resolved.GetDefaultThreadId().GetValue() != bound.ThreadID.String() {
		t.Errorf("resolved default thread = %s, want %s",
			resolved.GetDefaultThreadId().GetValue(), bound.ThreadID)
	}

	// Resolving the earlier repository explicitly must answer for *that*
	// repository, proving the RPC is genuinely route-scoped rather than
	// always returning the coordinator's own bound scope.
	earlierResolved, err := client.ResolveRouteScope(ctx, &codefluxv1.ResolveRouteScopeRequest{
		RepositoryId: earlier.RepositoryID.String(),
	})
	if err != nil {
		t.Fatalf("resolve the earlier repository explicitly: %v", err)
	}
	if earlierResolved.GetWorkspaceId().GetValue() != earlier.WorkspaceID.String() {
		t.Errorf("resolved workspace for the earlier repository = %s, want %s",
			earlierResolved.GetWorkspaceId().GetValue(), earlier.WorkspaceID)
	}
	if earlierResolved.GetRepositoryId().GetValue() == resolved.GetRepositoryId().GetValue() {
		t.Error("resolving two different repositories returned the same repository")
	}
}
