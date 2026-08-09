package coordinator

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// OpenWorkspace admits a directory a person has durably approved (AUDIT-016a).
//
// AUDIT-016 found the transport handler refusing every caller, and found the
// refusal right: opening a workspace grants a coordinator authority to read and
// change a directory somebody named, and nothing recorded anybody granting it.
// This is the consuming half. The granting half is deliberately NOT here and
// deliberately not on the API -- see `codeflux-dev approve-repository`. A client
// that could mint its own approval would be recording that the client said so,
// which is the thing AUDIT-016 declined to do.
//
// The order below is the whole security argument, and each step is refused
// rather than repaired:
//
//  1. canonicalize the path on the SERVER, resolving symlinks, so the directory
//     that is checked is the directory that is opened. A caller-supplied string
//     is untrusted input; resolving it anywhere but here would leave a window
//     between the check and the use.
//  2. require it to be a directory that exists and is a Git repository. A path
//     that is not a checkout has no revision to bind changes to.
//  3. require a live grant for exactly this project and this canonical path.
//  4. open, then record the consumption bound to the repository that resulted,
//     so a repository in this database can be traced to the grant that admitted
//     its directory.
func (application workspaceApplication) OpenWorkspace(
	ctx context.Context,
	projectID domain.ProjectID,
	selectedPath string,
) (transport.WorkspaceRecord, error) {
	if application.repositories == nil {
		return transport.WorkspaceRecord{}, errors.New("the application is unavailable")
	}
	if projectID.IsZero() {
		return transport.WorkspaceRecord{}, transport.ErrWorkspaceOpenNotApproved
	}

	canonical, err := canonicalDirectoryForOpen(selectedPath)
	if err != nil {
		return transport.WorkspaceRecord{}, err
	}

	gitIdentity, err := application.repositoryIdentityAt(ctx, canonical)
	if err != nil {
		return transport.WorkspaceRecord{}, err
	}

	// The grant is checked BEFORE anything is created. Creating first and
	// checking after would leave a repository row behind for a path nobody
	// approved, and the row is the authority.
	approvals, err := application.repositories.ListRepositoryOpenApprovals(ctx, projectID, 200)
	if err != nil {
		return transport.WorkspaceRecord{}, err
	}
	if !anyLiveApprovalAdmits(approvals, canonical) {
		return transport.WorkspaceRecord{}, transport.ErrWorkspaceOpenNotApproved
	}

	// Into the APPROVED project, not one minted here (FE-011a). The grant was
	// checked against projectID a few lines above; creating the repository
	// under a fresh project would discard that binding at the moment it is
	// being relied on, leaving the project a grant was checked against and the
	// project the repository landed in as unrelated values.
	bootstrap, err := application.repositories.EnsureLocalBootstrapInto(
		ctx, projectID, canonical, gitIdentity)
	if err != nil {
		// A path already bootstrapped under another project is refused as
		// unapproved rather than reported as a storage failure: from the
		// caller's side that is exactly what it is -- this grant does not admit
		// this directory -- and naming the other project would disclose that
		// some other project holds it.
		if errors.Is(err, storage.ErrLocalBootstrapProjectMismatch) {
			return transport.WorkspaceRecord{}, transport.ErrWorkspaceOpenNotApproved
		}
		return transport.WorkspaceRecord{}, err
	}

	if _, err := application.repositories.ConsumeRepositoryOpenApprovalForPath(
		ctx, projectID, canonical, bootstrap.RepositoryID,
		deriveOpenConsumptionID(bootstrap.RepositoryID),
	); err != nil {
		if errors.Is(err, storage.ErrRepositoryOpenApprovalSpent) {
			return transport.WorkspaceRecord{}, transport.ErrWorkspaceOpenApprovalSpent
		}
		if errors.Is(err, storage.ErrRepositoryOpenNotApproved) {
			return transport.WorkspaceRecord{}, transport.ErrWorkspaceOpenNotApproved
		}
		return transport.WorkspaceRecord{}, err
	}

	return transport.WorkspaceRecord{
		WorkspaceID: bootstrap.WorkspaceID, RepositoryID: bootstrap.RepositoryID,
	}, nil
}

// anyLiveApprovalAdmits reports whether a grant covers exactly this path.
//
// Exact match, never a prefix. A grant for a parent directory that admitted
// everything beneath it would be a grant whose reach nobody read, and the
// person approving "my projects folder" would not have understood they were
// approving every checkout that will ever appear inside it.
func anyLiveApprovalAdmits(
	approvals []storage.RepositoryOpenApproval, canonicalPath string,
) bool {
	for _, approval := range approvals {
		if approval.Active() && approval.CanonicalPath == canonicalPath {
			return true
		}
	}
	return false
}

// canonicalDirectoryForOpen resolves a caller-supplied path to the directory
// that will actually be opened.
//
// Symlinks are resolved rather than rejected, because a person's checkout
// legitimately lives behind one often enough that refusing would be wrong. What
// matters is that the grant is compared against the RESOLVED path, so a symlink
// planted after a grant cannot redirect it somewhere else: the resolved target
// simply stops matching and the open is refused.
func canonicalDirectoryForOpen(selectedPath string) (string, error) {
	trimmed := strings.TrimSpace(selectedPath)
	if trimmed == "" {
		return "", transport.ErrWorkspaceOpenPathInvalid
	}
	if !filepath.IsAbs(trimmed) {
		return "", fmt.Errorf(
			"%w: an absolute path is required, because a relative one names a "+
				"different directory depending on where the server happens to be",
			transport.ErrWorkspaceOpenPathInvalid)
	}
	resolved, err := filepath.EvalSymlinks(filepath.Clean(trimmed))
	if err != nil {
		return "", fmt.Errorf("%w: the path could not be resolved",
			transport.ErrWorkspaceOpenPathInvalid)
	}
	info, err := os.Stat(resolved)
	if err != nil || !info.IsDir() {
		return "", fmt.Errorf("%w: the path is not a directory",
			transport.ErrWorkspaceOpenPathInvalid)
	}
	return resolved, nil
}

// repositoryIdentityAt reads the revision the directory is actually at.
//
// A directory that is not a Git checkout is refused rather than opened with an
// empty identity: every change this product records is bound to a base
// revision, and a workspace with nothing to bind to would produce evidence that
// cannot be checked against anything.
func (application workspaceApplication) repositoryIdentityAt(
	ctx context.Context, canonicalPath string,
) (string, error) {
	if application.worktrees == nil {
		return "", errors.New("no Git service is available to read the repository")
	}
	state, err := application.worktrees.ReadRepositoryState(ctx, canonicalPath)
	if err != nil || strings.TrimSpace(state.HeadRevision) == "" {
		return "", fmt.Errorf(
			"%w: the directory is not a Git repository with a readable revision",
			transport.ErrWorkspaceOpenPathInvalid)
	}
	return state.HeadRevision, nil
}

// deriveOpenConsumptionID makes the consumption identity a function of the
// repository, so re-opening an already-open repository writes the same row
// rather than a new one each time.
func deriveOpenConsumptionID(repositoryID domain.RepositoryID) string {
	return "openuse-" + repositoryID.String()
}
