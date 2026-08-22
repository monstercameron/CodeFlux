package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

const (
	approvalRevision = "1111111111111111111111111111111111111111"
	approvalDigest   = "2222222222222222222222222222222222222222222222222222222222222222"
	otherDigest      = "3333333333333333333333333333333333333333333333333333333333333333"
)

// TestAUDIT011_AnApprovalResolvesOnlyForItsExactBindings covers the durable
// half of AUDIT-011.
//
// M08-049's approval was a caller-supplied path. Here every binding is part of
// the lookup, so an approval granted for one project, repository, revision,
// path, or digest cannot admit anything else.
func TestAUDIT011_AnApprovalResolvesOnlyForItsExactBindings(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6100)
	repositoryID := testRepositoryID(t, 6101)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	if _, err := repositories.GrantRepositoryInstructionApproval(t.Context(),
		GrantRepositoryInstructionApproval{
			ID: "approval-1", ProjectID: projectID, RepositoryID: repositoryID,
			RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
			ContentSHA256: approvalDigest, Scope: InstructionApprovalRevision,
			ReasonRedacted: "reviewed by the operator",
		}); err != nil {
		t.Fatalf("grant: %v", err)
	}

	// The exact bindings resolve.
	approval, found, err := repositories.FindRepositoryInstructionApproval(
		t.Context(), projectID, repositoryID, approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil || !found {
		t.Fatalf("the granted approval did not resolve: found=%v err=%v", found, err)
	}
	if !approval.Usable() {
		t.Fatal("a fresh revision-scoped approval is not usable")
	}

	for _, testCase := range []struct {
		name     string
		revision string
		path     string
		digest   string
	}{
		{"a different revision", "4444444444444444444444444444444444444444", "AGENTS.md", approvalDigest},
		{"a different path", approvalRevision, "docs/other.md", approvalDigest},
		{"different bytes", approvalRevision, "AGENTS.md", otherDigest},
	} {
		t.Run(testCase.name+" does not resolve", func(t *testing.T) {
			_, found, err := repositories.FindRepositoryInstructionApproval(
				t.Context(), projectID, repositoryID,
				testCase.revision, testCase.path, testCase.digest)
			if err != nil {
				t.Fatal(err)
			}
			if found {
				t.Fatal("an approval resolved for bindings it was not granted against")
			}
		})
	}

	// A different project never sees it, matching the project-boundary
	// predicate every other retrieval query carries.
	otherProject := testProjectID(t, 6110)
	otherRepository := testRepositoryID(t, 6111)
	mustCreateProjectRepository(t, repositories, otherProject, otherRepository)
	if _, found, err := repositories.FindRepositoryInstructionApproval(
		t.Context(), otherProject, otherRepository,
		approvalRevision, "AGENTS.md", approvalDigest,
	); err != nil || found {
		t.Fatalf("an approval crossed a project boundary: found=%v err=%v", found, err)
	}
}

// TestAUDIT011_ASingleUseApprovalCannotBeReplayed covers the consumption
// binding.
func TestAUDIT011_ASingleUseApprovalCannotBeReplayed(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6120)
	repositoryID := testRepositoryID(t, 6121)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	granted, err := repositories.GrantRepositoryInstructionApproval(t.Context(),
		GrantRepositoryInstructionApproval{
			ID: "approval-single", ProjectID: projectID, RepositoryID: repositoryID,
			RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
			ContentSHA256: approvalDigest, Scope: InstructionApprovalSingleUse,
		})
	if err != nil {
		t.Fatalf("grant: %v", err)
	}

	if err := repositories.ConsumeRepositoryInstructionApproval(
		t.Context(), "consumption-1", granted, "manifest-1"); err != nil {
		t.Fatalf("first consumption: %v", err)
	}

	spent, found, err := repositories.FindRepositoryInstructionApproval(
		t.Context(), projectID, repositoryID, approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil || !found {
		t.Fatalf("the approval vanished after consumption: found=%v err=%v", found, err)
	}
	if spent.Usable() {
		t.Fatal("a spent single-use approval is still usable")
	}
	if err := repositories.ConsumeRepositoryInstructionApproval(
		t.Context(), "consumption-2", spent, "manifest-2",
	); err == nil {
		t.Fatal("a spent single-use approval was consumed a second time")
	}
}

// TestAUDIT011_ARevokedApprovalStopsAdmittingWithoutLosingItsRecord covers the
// revocation path, which is why the grant is immutable.
func TestAUDIT011_ARevokedApprovalStopsAdmittingWithoutLosingItsRecord(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6130)
	repositoryID := testRepositoryID(t, 6131)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	if _, err := repositories.GrantRepositoryInstructionApproval(t.Context(),
		GrantRepositoryInstructionApproval{
			ID: "approval-revoked", ProjectID: projectID, RepositoryID: repositoryID,
			RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
			ContentSHA256: approvalDigest, Scope: InstructionApprovalRevision,
		}); err != nil {
		t.Fatalf("grant: %v", err)
	}
	if err := repositories.RevokeRepositoryInstructionApproval(
		t.Context(), "approval-revoked"); err != nil {
		t.Fatalf("revoke: %v", err)
	}

	revoked, found, err := repositories.FindRepositoryInstructionApproval(
		t.Context(), projectID, repositoryID, approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil || !found {
		t.Fatalf("revocation deleted the record: found=%v err=%v", found, err)
	}
	if revoked.Usable() {
		t.Fatal("a revoked approval is still usable")
	}

	// Revoking twice is a not-found rather than a silent success, so a second
	// revocation cannot be mistaken for the first.
	if err := repositories.RevokeRepositoryInstructionApproval(
		t.Context(), "approval-revoked"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second revocation = %v, want ErrNotFound", err)
	}
}

// TestAUDIT011_TheResolverRecordsConsumptionWhileAnswering proves the resolver
// cannot be used to replay by declining to record.
func TestAUDIT011_TheResolverRecordsConsumptionWhileAnswering(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6140)
	repositoryID := testRepositoryID(t, 6141)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	if _, err := repositories.GrantRepositoryInstructionApproval(t.Context(),
		GrantRepositoryInstructionApproval{
			ID: "approval-resolver", ProjectID: projectID, RepositoryID: repositoryID,
			RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
			ContentSHA256: approvalDigest, Scope: InstructionApprovalSingleUse,
		}); err != nil {
		t.Fatalf("grant: %v", err)
	}

	counter := 0
	resolver := repositories.InstructionApprovalResolverFor(
		projectID, repositoryID, "manifest-resolver")
	resolver.newID = func() (string, error) {
		counter++
		return "consumption-" + strings.Repeat("x", counter), nil
	}

	approved, err := resolver.InstructionApproved(
		t.Context(), approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil || !approved {
		t.Fatalf("first answer = %v, %v; want approved", approved, err)
	}
	// Answering spent it. A caller cannot replay by not recording, because the
	// resolver records as part of answering.
	approved, err = resolver.InstructionApproved(
		t.Context(), approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil {
		t.Fatal(err)
	}
	if approved {
		t.Fatal("the resolver approved a spent single-use approval a second time")
	}
}

// TestAUDIT011_AGrantIsValidatedBeforeItIsStored keeps an unusable approval
// out of the table rather than discovering it at resolution time.
func TestAUDIT011_AGrantIsValidatedBeforeItIsStored(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 6150)
	repositoryID := testRepositoryID(t, 6151)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	base := GrantRepositoryInstructionApproval{
		ID: "approval-invalid", ProjectID: projectID, RepositoryID: repositoryID,
		RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
		ContentSHA256: approvalDigest, Scope: InstructionApprovalRevision,
	}
	for name, mutate := range map[string]func(*GrantRepositoryInstructionApproval){
		"a short revision":     func(g *GrantRepositoryInstructionApproval) { g.RepositoryRevision = "abc" },
		"a short digest":       func(g *GrantRepositoryInstructionApproval) { g.ContentSHA256 = "abc" },
		"an absolute path":     func(g *GrantRepositoryInstructionApproval) { g.InstructionPath = "/etc/passwd" },
		"an escaping path":     func(g *GrantRepositoryInstructionApproval) { g.InstructionPath = "../outside.md" },
		"an unknown scope":     func(g *GrantRepositoryInstructionApproval) { g.Scope = "always" },
		"no project identity":  func(g *GrantRepositoryInstructionApproval) { g.ProjectID = domain.ProjectID{} },
		"no approval identity": func(g *GrantRepositoryInstructionApproval) { g.ID = "" },
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			input := base
			mutate(&input)
			if _, err := repositories.GrantRepositoryInstructionApproval(t.Context(), input); err == nil {
				t.Fatal("an invalid grant was stored")
			}
		})
	}
}

// TestAUDIT011a_GrantedApprovalSurvivesADatabaseReload proves the approval
// this ticket's success branch depends on is a durable database row, not a
// value that happens to live only as long as the process or connection that
// granted it.
//
// AUDIT-011 stores an approval as an immutable SQLite row and AUDIT-011a
// wires production context selection to read it through
// InstructionApprovalResolverFor. Both proofs so far grant and consume the
// approval on the same open *Database as the rest of the test, which would
// pass identically for a value that was only ever cached in memory. This
// test closes the database entirely after granting, reopens the same file
// path fresh (a distinct *Database, a distinct *Repositories, a distinct
// resolver instance -- nothing carried over in Go state), and shows the
// grant still resolves and admits.
func TestAUDIT011a_GrantedApprovalSurvivesADatabaseReload(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	backups := filepath.Join(t.TempDir(), "backups")

	openAndMigrate := func(t *testing.T) *Repositories {
		t.Helper()
		database, err := Open(ctx, OpenOptions{Path: path})
		if err != nil {
			t.Fatalf("open the database: %v", err)
		}
		t.Cleanup(func() {
			if err := database.Close(ctx); err != nil {
				t.Errorf("close the database: %v", err)
			}
		})
		if _, err := database.Migrate(ctx, MigrationOptions{
			ApplicationVersion: "audit011a-reload-test",
			BackupDirectory:    backups,
			AvailableBytes: func(string) (uint64, error) {
				return ^uint64(0), nil
			},
		}); err != nil {
			t.Fatalf("migrate the database: %v", err)
		}
		repositories, err := NewRepositories(database, func() time.Time {
			return time.Date(2026, 7, 30, 12, 0, 0, 0, time.UTC)
		})
		if err != nil {
			t.Fatalf("construct repositories: %v", err)
		}
		return repositories
	}

	projectID := testProjectID(t, 6160)
	repositoryID := testRepositoryID(t, 6161)

	func() {
		// The database that grants the approval is closed (via t.Cleanup on
		// this subtest) before anything below reopens the same file. If
		// durability depended on the open connection or on Go-side state,
		// closing here would lose it.
		t.Run("grant on the first connection", func(t *testing.T) {
			repositories := openAndMigrate(t)
			mustCreateProjectRepository(t, repositories, projectID, repositoryID)
			if _, err := repositories.GrantRepositoryInstructionApproval(ctx,
				GrantRepositoryInstructionApproval{
					ID: "approval-reload", ProjectID: projectID, RepositoryID: repositoryID,
					RepositoryRevision: approvalRevision, InstructionPath: "AGENTS.md",
					ContentSHA256: approvalDigest, Scope: InstructionApprovalRevision,
					ReasonRedacted: "reviewed before a reload",
				}); err != nil {
				t.Fatalf("grant on the first connection: %v", err)
			}
		})
	}()

	// A fresh *Database, *Repositories, and resolver over the same file --
	// nothing here is the object that granted the approval above.
	reopened := openAndMigrate(t)
	approval, found, err := reopened.FindRepositoryInstructionApproval(
		ctx, projectID, repositoryID, approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil {
		t.Fatalf("find after reload: %v", err)
	}
	if !found {
		t.Fatal("a granted approval did not survive closing and reopening the database")
	}
	if !approval.Usable() {
		t.Fatal("the reloaded approval is not usable")
	}

	resolver := reopened.InstructionApprovalResolverFor(projectID, repositoryID, "audit011a-reload-manifest")
	approved, err := resolver.InstructionApproved(ctx, approvalRevision, "AGENTS.md", approvalDigest)
	if err != nil {
		t.Fatalf("resolve after reload: %v", err)
	}
	if !approved {
		t.Fatal("the resolver refused a real approval that survived a database reload")
	}
}
