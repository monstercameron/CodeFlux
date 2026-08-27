package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// runApproveRepository grants durable permission to open one directory
// (AUDIT-016a).
//
// This is a command rather than an RPC, and that is the whole point of it.
// AUDIT-016 found WorkspaceService.OpenWorkspace refusing every caller and
// found the refusal correct: a client that could mint its own approval would be
// recording that the client said so, which is not an approval. The authority
// here is the same one EnsureLocalBootstrap already relies on and documents --
// a person, on their own machine, naming their own directory. A browser client
// cannot run it and neither can a worker, because neither has a shell on this
// machine; what they can do is consume what it recorded.
//
// It deliberately does NOT open the directory. Granting and opening are
// separate acts, so the record shows a person allowing a thing and, separately,
// the product doing it.
func runApproveRepository(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	invocation commandInvocation,
) int {
	if invocation.Help {
		fmt.Fprint(stdout, approveRepositoryHelp)
		return exitSuccess
	}
	// Root safety precedes usage refusals: a repository-local --root outside
	// .artifacts is rejected before any argument is read, the property the
	// shared gate test drives (this command returned its usage error first
	// and failed that gate from the day the gate landed).
	if code := validateCommandRoot("approve-repository", invocation, stderr); code != exitSuccess {
		return code
	}
	if len(invocation.Positional) < 2 {
		fmt.Fprintln(stderr,
			"a database path and a directory are required: "+
				"approve-repository <database> <directory> [single-use|persistent] [project-id]")
		return exitUsage
	}
	databasePath := strings.TrimSpace(invocation.Positional[0])
	selected := strings.TrimSpace(invocation.Positional[1])
	if selected == "" {
		fmt.Fprintln(stderr, "a directory is required")
		return exitUsage
	}
	requestedScope := ""
	if len(invocation.Positional) > 2 {
		requestedScope = strings.TrimSpace(invocation.Positional[2])
	}
	requestedProject := ""
	if len(invocation.Positional) > 3 {
		requestedProject = strings.TrimSpace(invocation.Positional[3])
	}

	canonical, err := canonicalDirectoryForApproval(selected)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitUsage
	}

	scope := storage.RepositoryOpenApprovalPersistent
	switch {
	case requestedScope == "" || strings.EqualFold(requestedScope, "persistent"):
	case strings.EqualFold(requestedScope, "single-use"):
		scope = storage.RepositoryOpenApprovalSingleUse
	default:
		fmt.Fprintf(stderr, "unknown scope %q: use single-use or persistent\n", requestedScope)
		return exitUsage
	}

	database, err := storage.Open(ctx, storage.OpenOptions{Path: databasePath})
	if err != nil {
		fmt.Fprintf(stderr, "the application database could not be opened: %v\n", err)
		return exitFailure
	}
	defer func() { _ = database.Close(ctx) }()
	version, err := database.SchemaVersion(ctx)
	if err != nil || version == 0 {
		fmt.Fprintf(stderr,
			"%s has no application schema yet; start Codeflux against it once "+
				"so its migrations run\n", databasePath)
		return exitFailure
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitFailure
	}

	projectID, err := resolveApprovalProject(ctx, repositories, requestedProject)
	if err != nil {
		fmt.Fprintf(stderr, "%v\n", err)
		return exitUsage
	}

	approval, err := repositories.GrantRepositoryOpenApproval(ctx,
		storage.GrantRepositoryOpenApproval{
			ID:            deriveApprovalID(projectID, canonical, scope),
			ProjectID:     projectID,
			CanonicalPath: canonical,
			Scope:         scope,
			GrantedBy:     approvalGrantedByLabel(),
		})
	if err != nil {
		fmt.Fprintf(stderr, "the approval could not be recorded: %v\n", err)
		return exitFailure
	}

	fmt.Fprintf(stdout,
		"approved %s\n  project: %s\n  scope:   %s\n  granted: %s\n\n"+
			"The browser client can now open this directory. Nothing has been "+
			"opened yet.\n",
		approval.CanonicalPath, approval.ProjectID, approval.Scope,
		approval.GrantedAt.Format("2006-01-02 15:04:05Z"))
	return exitSuccess
}

const approveRepositoryHelp = `codeflux-dev approve-repository <database> <directory> [scope] [project-id]

Grant durable permission to open one directory over the product API.

Opening a workspace gives the coordinator authority to read and change a
directory. That decision belongs to a person at a shell on this machine, not to
a client asking for it, so it is recorded here and only consumed by
WorkspaceService.OpenWorkspace. This command never opens anything: granting and
opening stay separate acts, so the record shows a person allowing a thing and,
separately, the product doing it.

  database    the application database the grant is recorded in.
  directory   the directory to approve. Made absolute and resolved through
              symlinks before it is recorded, so the grant names the directory
              that will actually be opened -- a symlink planted afterwards
              resolves somewhere else and simply stops matching.
  scope       persistent (default) admits the path until revoked;
              single-use is spent by the first open.
  project-id  the project the grant belongs to. Optional when the database holds
              exactly one; required otherwise, because a grant applies in one
              project and guessing which would record a permission nobody chose.

Re-approving the same directory in the same project and scope is the same
decision, not a second grant.
`

// canonicalDirectoryForApproval resolves the path the same way the open path
// will, so a grant cannot be recorded for a string that resolves elsewhere at
// consumption time.
func canonicalDirectoryForApproval(selected string) (string, error) {
	if !filepath.IsAbs(selected) {
		absolute, err := filepath.Abs(selected)
		if err != nil {
			return "", fmt.Errorf("%q could not be made absolute", selected)
		}
		selected = absolute
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(selected))
	if err != nil {
		return "", fmt.Errorf("%q does not exist or could not be resolved", selected)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%q is not a directory", resolved)
	}
	return resolved, nil
}

// resolveApprovalProject picks the project a grant belongs to.
//
// Refuses to guess when more than one exists. A grant recorded against the
// wrong project silently never applies, which is the most confusing possible
// outcome: the person approved it, the row exists, and the open still fails.
func resolveApprovalProject(
	ctx context.Context, repositories *storage.Repositories, requested string,
) (domain.ProjectID, error) {
	if trimmed := strings.TrimSpace(requested); trimmed != "" {
		projectID, err := domain.ParseProjectID(trimmed)
		if err != nil {
			return domain.ProjectID{}, fmt.Errorf("%q is not a project identity", trimmed)
		}
		return projectID, nil
	}
	// Projects are reached through repositories because that is the only listing
	// the store offers -- FE-004 records that `projects` exists in the schema and
	// nowhere in the product, with no service that lists one. Every project this
	// command could target owns at least one repository, since EnsureLocalBootstrap
	// mints them together, so this sees every project a grant could apply to.
	page, err := repositories.ListRepositories(ctx, 200)
	if err != nil {
		return domain.ProjectID{}, fmt.Errorf("the projects could not be read: %w", err)
	}
	distinct := make([]domain.ProjectID, 0, 2)
	for _, repository := range page.Repositories {
		if !slices.Contains(distinct, repository.ProjectID) {
			distinct = append(distinct, repository.ProjectID)
		}
	}
	switch len(distinct) {
	case 0:
		return domain.ProjectID{}, errors.New(
			"this database holds no project yet, so there is nothing to grant " +
				"against; start Codeflux once first")
	case 1:
		return distinct[0], nil
	default:
		return domain.ProjectID{}, errors.New(
			"this database holds more than one project, so --project is required: " +
				"a grant applies in exactly one, and guessing which would record a " +
				"permission nobody chose")
	}
}

// deriveApprovalID makes the grant identity a function of what it grants, so
// re-approving the same directory is the same decision rather than a new row.
func deriveApprovalID(
	projectID domain.ProjectID, canonicalPath string, scope storage.RepositoryOpenApprovalScope,
) string {
	digest := sha256.Sum256([]byte(
		projectID.String() + "\x00" + canonicalPath + "\x00" + string(scope)))
	return "openapp-" + hex.EncodeToString(digest[:])[:32]
}

// approvalGrantedByLabel names who granted it for the audit trail.
//
// The operating-system user, which is the honest answer on a single-user local
// install and is never a credential.
func approvalGrantedByLabel() string {
	if name := strings.TrimSpace(os.Getenv("USERNAME")); name != "" {
		return name
	}
	if name := strings.TrimSpace(os.Getenv("USER")); name != "" {
		return name
	}
	return "local-operator"
}
