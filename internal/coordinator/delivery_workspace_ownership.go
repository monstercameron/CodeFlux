package coordinator

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// Delivery workspace ownership (PIPE-147j).
//
// THE HOLE THIS CLOSES. Automatic acceptance already existed, gated on spend
// alone: a run whose settled cost was under the threshold accepted and released
// its own work. That is defensible for a ladder run against a workspace the
// coordinator generated for itself. It is not defensible for a person's own
// repository, where the same policy hands the user's code over on the strength
// of the run having been cheap.
//
// So ownership is now a NECESSARY condition, not an additional convenience.
// Auto-accept requires a coordinator-owned workspace AND a spend under the
// threshold; a user repository is never auto-accepted, at any price.
//
// IT IS DERIVED, NOT DECLARED. The ticket's wording is exact and worth keeping:
// "restricted by workspace ownership, not by a flag a request can set." A
// boolean on a request is a boolean an attacker sets. Ownership is computed
// from where the repository actually lives, against a root the coordinator was
// configured with at startup, and there is no input on the path from a task
// request to this decision.
//
// IT FAILS CLOSED, IN EVERY DIRECTION. An unset root, an unresolvable path, a
// path that resolves outside the root, a root that IS the path -- all of them
// return user-owned. The consequence of a false "user-owned" is that a ladder
// run waits for a person, which is a delay. The consequence of a false
// "coordinator-owned" is that somebody's repository is delivered without them,
// which is not recoverable by noticing later.

// workspaceOwnership says whose workspace a run is operating in.
type workspaceOwnership string

const (
	// workspaceCoordinatorOwned means the repository lives inside the
	// disposable root the coordinator manages for its own runs. Nobody's work
	// but the coordinator's is there.
	workspaceCoordinatorOwned workspaceOwnership = "coordinator-owned"
	// workspaceUserOwned means anything else, including "could not tell".
	workspaceUserOwned workspaceOwnership = "user-owned"
)

// permitsAutomaticDelivery reports whether this ownership may deliver without a
// person. Only one value does, and it is stated as a method so a caller cannot
// get the polarity wrong by comparing against the wrong constant.
func (ownership workspaceOwnership) permitsAutomaticDelivery() bool {
	return ownership == workspaceCoordinatorOwned
}

// deliveryWorkspaceOwnership decides ownership from paths alone.
//
// managedRoot is the coordinator's own disposable root, configured at startup.
// repositoryPath is where the run's repository actually is.
//
// Both are resolved to absolute, cleaned, symlink-free paths before comparison,
// because the interesting inputs are the ones that only look like they are
// inside the root: "root/../../etc", a symlink from inside the root to outside
// it, and "root-sibling" whose string prefix matches "root".
func deliveryWorkspaceOwnership(repositoryPath, managedRoot string) workspaceOwnership {
	if strings.TrimSpace(repositoryPath) == "" || strings.TrimSpace(managedRoot) == "" {
		return workspaceUserOwned
	}
	resolvedRoot, err := resolveOwnershipPath(managedRoot)
	if err != nil {
		return workspaceUserOwned
	}
	resolvedRepository, err := resolveOwnershipPath(repositoryPath)
	if err != nil {
		return workspaceUserOwned
	}
	relative, err := filepath.Rel(resolvedRoot, resolvedRepository)
	if err != nil {
		return workspaceUserOwned
	}
	// filepath.Rel answers "." when the two are the same path and something
	// beginning ".." when the target is outside. Both are refused: a repository
	// that IS the managed root is not a run's private workspace, it is the root
	// every run shares, and treating it as owned would let one run deliver over
	// the whole of it.
	if relative == "." || relative == ".." ||
		strings.HasPrefix(relative, ".."+string(os.PathSeparator)) ||
		strings.HasPrefix(relative, "../") {
		return workspaceUserOwned
	}
	// An absolute answer means the two are on different volumes, which on
	// Windows is how a path outside the root most often presents.
	if filepath.IsAbs(relative) {
		return workspaceUserOwned
	}
	return workspaceCoordinatorOwned
}

// resolveOwnershipPath makes one path comparable: absolute, cleaned, and with
// symlinks followed where the path exists.
//
// A path that does not exist yet is still resolved lexically rather than
// refused, because a workspace can be decided before its directory is created;
// what must never happen is comparing a raw string against a resolved one,
// which is how "looks inside the root" and "is inside the root" diverge.
func resolveOwnershipPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		absolute = resolved
	}
	return filepath.Clean(absolute), nil
}

// deliveryWorkspaceOwnershipFor resolves the run's ownership from the durable
// repository record rather than from anything the run carries (PIPE-147j).
//
// The repository row's canonical path is the authority. scope.worktree is not:
// a worktree is created per task under a root the coordinator chooses, so every
// run's worktree looks coordinator-owned regardless of whose repository it was
// checked out from. Asking the worktree would therefore answer "yes" for a
// user's repository, which is the precise mistake this function exists to avoid.
func (execution *AgentExecution) deliveryWorkspaceOwnershipFor(
	ctx context.Context,
	scope agentScope,
) workspaceOwnership {
	if execution == nil || execution.repositories == nil {
		return workspaceUserOwned
	}
	if strings.TrimSpace(execution.managedWorkspaceRoot) == "" {
		return workspaceUserOwned
	}
	repository, err := execution.repositories.GetRepository(ctx, scope.repositoryID)
	if err != nil {
		// A repository the coordinator cannot read is a repository it cannot
		// claim to own.
		return workspaceUserOwned
	}
	return deliveryWorkspaceOwnership(repository.CanonicalPath, execution.managedWorkspaceRoot)
}
