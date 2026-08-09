package transport

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// WorkspaceApplication is the narrow surface the workspace service needs.
//
// It is an interface so the service can be exercised without a database, and
// so it cannot reach past what a workspace picker legitimately reads.
type WorkspaceApplication interface {
	ListRepositories(context.Context, int) (RepositoryPage, error)
	GetRepository(context.Context, domain.RepositoryID) (RepositoryRecord, error)
	GetWorkspaceScope(context.Context, domain.WorkspaceID) (WorkspaceRecord, error)
	// OpenWorkspace admits a directory a person durably approved (AUDIT-016a).
	// It consumes an approval; it never creates one.
	OpenWorkspace(context.Context, domain.ProjectID, string) (WorkspaceRecord, error)
	// ReadRepositoryState reports what Git says right now. The database records
	// what was true when a repository was opened, and a working tree changes
	// between one glance at the interface and the next, so a top bar drawn from
	// stored fields is a top bar that will eventually lie.
	ReadRepositoryState(context.Context, RepositoryRecord) (RepositoryGitState, error)
}

// RepositoryRecord is what this service needs to know about a repository.
//
// It is declared here rather than borrowed from the storage package because
// this is an adapter: it may depend on ports pointing inward, never on a
// sibling adapter's types. Naming its own inputs also keeps the service
// testable without a database.
type RepositoryRecord struct {
	ID            domain.RepositoryID
	CanonicalPath string
	GitIdentity   string
	Revision      uint64
}

// WorkspaceRecord is what this service needs to know about a workspace.
type WorkspaceRecord struct {
	WorkspaceID  domain.WorkspaceID
	RepositoryID domain.RepositoryID
}

// RepositoryPage is one page of repositories together with the facts this
// service needs to answer honestly: whether the requested limit was
// silently rewritten, and whether another repository exists beyond the page.
//
// It is this adapter's own type, mirroring storage.RepositoryPage, because
// this package may not depend on the storage package; the coordinator
// composition root converts between them the same way it already converts
// storage.Repository into RepositoryRecord.
type RepositoryPage struct {
	Repositories   []RepositoryRecord
	RequestedLimit int
	AppliedLimit   int
	Clamped        bool
	HasMore        bool
}

// RepositoryGitState is the working tree as Git currently reports it.
//
// A field Git declined to answer is left zero rather than guessed, so a caller
// renders it as unknown instead of as something false.
type RepositoryGitState struct {
	Branch           string
	HeadRevision     string
	Detached         bool
	Dirty            bool
	ChangedPathCount uint32
}

// ErrWorkspaceTargetNotFound reports a repository or workspace that is not
// there, so this service does not have to recognize another package's error.
var ErrWorkspaceTargetNotFound = errors.New("workspace target not found")

// WorkspaceService serves the repository and workspace surfaces.
//
// The whole service was declared in the API and never registered, so every
// call returned Unimplemented: the repository picker, the workspace state, and
// the inspection surface were unreachable against a coordinator that had the
// data for all three.
type WorkspaceService struct {
	codefluxv1.UnimplementedWorkspaceServiceServer
	application WorkspaceApplication
}

// NewWorkspaceService builds the service.
func NewWorkspaceService(application WorkspaceApplication) (*WorkspaceService, error) {
	if application == nil {
		return nil, errors.New("workspace application is required")
	}
	return &WorkspaceService{application: application}, nil
}

// ListRepositories returns the repositories a person can choose between.
func (service *WorkspaceService) ListRepositories(
	ctx context.Context,
	request *codefluxv1.ListRepositoriesRequest,
) (*codefluxv1.ListRepositoriesResponse, error) {
	limit := int(request.GetPage().GetLimit())
	page, err := service.application.ListRepositories(ctx, limit)
	if err != nil {
		return nil, status.Error(codes.Internal, "repositories could not be listed")
	}
	summaries := make([]*codefluxv1.RepositorySummary, 0, len(page.Repositories))
	for _, repository := range page.Repositories {
		summaries = append(summaries, repositorySummary(repository))
	}
	return &codefluxv1.ListRepositoriesResponse{
		Repositories: summaries,
		// There is no continuation token because the page is bounded and
		// ordered by a stable key; a caller that needs more than the bound is
		// a caller whose picker needs a search rather than a longer list.
		//
		// HasMore is the store's own answer, established by reading one row
		// past the applied limit, rather than inferred here from a full page:
		// inferring it from len(summaries) >= a local bound reported "more to
		// come" for a database holding exactly the bound and nothing past it.
		//
		// page.Clamped answers "was my requested limit silently rewritten,"
		// which storage.ListRepositories used to leave unanswered entirely and
		// which PageInfo could not carry. It carries it now (FE-009), so a
		// browser client can tell "you asked for 500 and got 200" from "there
		// are 200" instead of inferring one from the other and being wrong.
		Page: &codefluxv1.PageInfo{
			HasMore:      page.HasMore,
			AppliedLimit: uint32(page.AppliedLimit),
			LimitClamped: page.Clamped,
		},
	}, nil
}

// InspectRepository returns one repository and anything worth warning about.
func (service *WorkspaceService) InspectRepository(
	ctx context.Context,
	request *codefluxv1.InspectRepositoryRequest,
) (*codefluxv1.InspectRepositoryResponse, error) {
	id, err := RepositoryIDFromProto(request.GetRepositoryId())
	if err != nil {
		return nil, err
	}
	repository, err := service.application.GetRepository(ctx, id)
	if err != nil {
		if errors.Is(err, ErrWorkspaceTargetNotFound) {
			return nil, status.Error(codes.NotFound, "no such repository")
		}
		return nil, status.Error(codes.Internal, "the repository could not be read")
	}
	summary := repositorySummary(repository)
	warnings := repositoryWarnings(repository)
	// A working-tree read can fail for ordinary reasons — the directory moved,
	// Git is mid-operation — and none of them are a reason to refuse the whole
	// inspection. The stored identity still answers the question of which
	// repository this is; only the live fields go unanswered.
	live, liveErr := service.application.ReadRepositoryState(ctx, repository)
	if liveErr == nil {
		summary.Git = &codefluxv1.GitStateView{
			HeadRevision:     live.HeadRevision,
			Branch:           live.Branch,
			Detached:         live.Detached,
			Dirty:            live.Dirty,
			ChangedPathCount: live.ChangedPathCount,
		}
	} else {
		// Saying so is the whole point. The stored summary that stands in for
		// the live read carries dirty unset, which a caller would otherwise
		// render as a clean tree — the one claim somebody starts an agent on
		// the strength of.
		warnings = append(warnings, &codefluxv1.RedactedText{
			Value: "The working tree could not be read, so its branch and " +
				"uncommitted changes are unknown rather than clean.",
		})
	}
	return &codefluxv1.InspectRepositoryResponse{
		Repository:      summary,
		Warnings:        warnings,
		WorkingTreeRead: liveErr == nil,
	}, nil
}

// GetWorkspaceState returns one workspace.
func (service *WorkspaceService) GetWorkspaceState(
	ctx context.Context,
	request *codefluxv1.GetWorkspaceStateRequest,
) (*codefluxv1.GetWorkspaceStateResponse, error) {
	id, err := WorkspaceIDFromProto(request.GetWorkspaceId())
	if err != nil {
		return nil, err
	}
	workspace, err := service.application.GetWorkspaceScope(ctx, id)
	if err != nil {
		if errors.Is(err, ErrWorkspaceTargetNotFound) {
			return nil, status.Error(codes.NotFound, "no such workspace")
		}
		return nil, status.Error(codes.Internal, "the workspace could not be read")
	}
	return &codefluxv1.GetWorkspaceStateResponse{
		Workspace: workspaceView(workspace, time.Time{}),
	}, nil
}

// Errors OpenWorkspace maps to the wire.
//
// Three distinct values rather than one, because they need three different
// things from the person reading them: approve the path, understand that a
// one-shot grant is already spent, or fix the path. Collapsing them would make
// every failure read as "not allowed" and leave nobody able to act.
var (
	// ErrWorkspaceOpenNotApproved means no live grant admits the path.
	ErrWorkspaceOpenNotApproved = errors.New("workspace open is not approved")
	// ErrWorkspaceOpenApprovalSpent means a single-use grant was already used.
	ErrWorkspaceOpenApprovalSpent = errors.New("workspace open approval already used")
	// ErrWorkspaceOpenPathInvalid means the path is not an openable directory.
	ErrWorkspaceOpenPathInvalid = errors.New("workspace open path is not usable")
)

// OpenWorkspace admits a directory that a person has durably approved.
//
// AUDIT-016 found this handler refusing every caller, and the refusal was
// right at the time: opening a workspace grants a coordinator authority over a
// directory somebody named, and nothing recorded anybody granting it.
// AUDIT-016a supplies the missing record, so the refusal narrows from "always"
// to "unless a grant exists".
//
// What has NOT changed is who may grant. This handler only ever consumes an
// approval; there is no RPC that creates one, because a client able to mint its
// own approval would be recording that the client said so. Granting is
// `codeflux-dev approve-repository`, run by a person on their own machine --
// the same authority EnsureLocalBootstrap already relies on and says so.
func (service *WorkspaceService) OpenWorkspace(
	ctx context.Context,
	request *codefluxv1.OpenWorkspaceRequest,
) (*codefluxv1.OpenWorkspaceResponse, error) {
	projectID, err := ProjectIDFromProto(request.GetProjectId())
	if err != nil {
		return nil, err
	}
	workspace, err := service.application.OpenWorkspace(
		ctx, projectID, request.GetSelectedPath())
	if err != nil {
		switch {
		case errors.Is(err, ErrWorkspaceOpenNotApproved):
			return nil, status.Error(codes.PermissionDenied,
				"this directory has not been approved for opening. Approve it on "+
					"the machine running Codeflux with: codeflux-dev "+
					"approve-repository --path <directory>")
		case errors.Is(err, ErrWorkspaceOpenApprovalSpent):
			return nil, status.Error(codes.PermissionDenied,
				"the approval for this directory was single-use and has already "+
					"been used; approve it again to open it")
		case errors.Is(err, ErrWorkspaceOpenPathInvalid):
			// The reason is safe to return: it describes the caller's own input,
			// and it never reveals whether some other path exists.
			return nil, status.Error(codes.InvalidArgument, err.Error())
		default:
			return nil, status.Error(codes.Internal, "the workspace could not be opened")
		}
	}
	return &codefluxv1.OpenWorkspaceResponse{
		Workspace: workspaceView(workspace, time.Time{}),
	}, nil
}

// repositorySummary renders one repository for a picker.
func repositorySummary(repository RepositoryRecord) *codefluxv1.RepositorySummary {
	return &codefluxv1.RepositorySummary{
		RepositoryId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
			Value: repository.ID.String(),
		},
		// The display name is a short trailing fragment of the path rather
		// than the whole path: a picker showing four absolute paths that
		// differ only in an early segment is a picker nobody can read, and
		// leaking the whole path would hand a client something it could act
		// on. A bare directory name is not enough on its own, though -- every
		// ladder fixture repository is checked out at "<root>/repo", so the
		// base name alone renders N rows that all read "repo". Prefixing the
		// parent segment keeps the value a short relative fragment while
		// actually distinguishing them, since it is the per-fixture root that
		// varies, not the checkout's own directory name.
		DisplayName: &codefluxv1.RedactedText{
			Value: repositoryDisplayName(repository.CanonicalPath),
		},
		// The root is named by its own directory rather than by an absolute
		// path: a summary is chosen from, and a path a client could act on
		// does not belong in one.
		Root:     &codefluxv1.SafePath{WorkspaceRelativeSlashPath: ".", Exists: true, Directory: true},
		Git:      &codefluxv1.GitStateView{HeadRevision: repository.GitIdentity},
		Revision: repository.Revision,
	}
}

// repositoryDisplayName renders a repository's checkout directory alongside
// enough of its parent to disambiguate it, without exposing the absolute
// path the checkout actually lives at.
//
// filepath.Base alone collides whenever two repositories are checked out
// under directories that share a leaf name -- the common case for this
// product's own ladder fixtures, each one an independent "<root>/repo"
// checkout -- because it discards exactly the segment that varies between
// them. Prefixing the immediate parent's own base name restores that
// distinction while still handing back a short relative fragment: at most
// two path segments, never a rooted path a client could resolve or act on.
func repositoryDisplayName(canonicalPath string) string {
	base := filepath.Base(canonicalPath)
	parent := filepath.Base(filepath.Dir(canonicalPath))
	if parent == "" || parent == "." || parent == string(filepath.Separator) || parent == base {
		return base
	}
	return parent + "/" + base
}

// repositoryWarnings states anything a person should know before choosing.
func repositoryWarnings(repository RepositoryRecord) []*codefluxv1.RedactedText {
	var warnings []*codefluxv1.RedactedText
	if strings.TrimSpace(repository.GitIdentity) == "" {
		warnings = append(warnings, &codefluxv1.RedactedText{
			Value: "This repository has no recorded Git identity, so changes cannot be " +
				"bound to a base revision.",
		})
	}
	if !filepath.IsAbs(repository.CanonicalPath) {
		warnings = append(warnings, &codefluxv1.RedactedText{
			Value: "This repository's recorded path is not absolute, so it resolves " +
				"differently depending on where the coordinator was started.",
		})
	}
	return warnings
}

// workspaceView renders one workspace.
//
// The root is reported as the workspace-relative path the API's SafePath
// declares, not as an absolute one. An absolute path in a view is a path a
// client could act on, and nothing outside the coordinator is allowed to.
func workspaceView(workspace WorkspaceRecord, observed time.Time) *codefluxv1.WorkspaceView {
	view := &codefluxv1.WorkspaceView{
		WorkspaceId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_WORKSPACE,
			Value: workspace.WorkspaceID.String(),
		},
		RepositoryId: &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
			Value: workspace.RepositoryID.String(),
		},
		Root: &codefluxv1.SafePath{
			WorkspaceRelativeSlashPath: ".", Exists: true, Directory: true,
		},
	}
	if !observed.IsZero() {
		view.ObservedAt = timestamppb.New(observed)
	}
	return view
}
