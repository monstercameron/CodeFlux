//go:build js && wasm

package main

import (
	"context"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/web/frontend/sessionclient"
	"codeflux.dev/codeflux/web/frontend/shell"
	"codeflux.dev/codeflux/web/frontend/state"
	"github.com/monstercameron/GoGRPCBridge/pkg/grpctunnel"
	"github.com/monstercameron/GoWebComponents/v5/fetch"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
)

// projectListingTimeout bounds the listing call, matching the repository
// chooser's: a coordinator that has not answered in this long is one to report
// rather than to keep waiting on.
const projectListingTimeout = 15 * time.Second

// projectListingLimit is what one page asks for.
//
// The store refuses an out-of-range limit rather than clamping it, so this must
// stay inside the declared 1-100 bound. It is deliberately below the maximum:
// a first page is a list somebody reads, not an export.
const projectListingLimit = 50

// mountedProjectSource is what the root reads from the listing.
type mountedProjectSource struct {
	Props  *shell.ProjectWorkspaceProps
	Rows   []shell.ProjectRow
	Reload func()
}

// useMountedProjects asks the coordinator which projects it holds (FE-004,
// FE-008).
//
// `projects` existed in the schema and nowhere in the product. This is the call
// that makes them addressable, and it is deliberately bounded and paged: a
// database holding 250 of them -- which the ladder produces -- must not be a
// page that grows the longer somebody has used the product.
func useMountedProjects(
	envelope bootstrapEnvelope,
	resolved routeScopeCache,
) mountedProjectSource {
	// Keyed on the session's own project so the listing is re-asked when the
	// scope changes and not on every unrelated render.
	dependency := "projects|" + currentProjectIdentity(envelope, resolved)
	resource := fetch.UseResource(func(parent context.Context) (mountedProjectAnswer, error) {
		ctx, cancel := context.WithTimeout(parent, projectListingTimeout)
		defer cancel()
		connection, err := grpctunnel.DialContext(
			ctx, sessionclient.BridgePath,
			grpc.WithTransportCredentials(insecure.NewCredentials()),
		)
		if err != nil {
			return mountedProjectAnswer{}, err
		}
		defer func() { _ = connection.Close() }()
		listed, err := codefluxv1.NewProjectServiceClient(connection).ListProjects(
			ctx, &codefluxv1.ListProjectsRequest{
				Page: &codefluxv1.PageRequest{Limit: projectListingLimit},
			})
		if err != nil {
			return mountedProjectAnswer{}, err
		}
		return mountedProjectAnswer{
			Rows: projectRows(
				listed,
				currentProjectIdentity(envelope, resolved),
				projectEntryPaths(envelope, resolved),
			),
			// Carried rather than inferred from a full page: a database holding
			// exactly the limit fills the page without there being anything
			// more (FE-009).
			HasMore: listed.GetPage().GetHasMore(),
		}, nil
	}, dependency)

	current := resource.Get()
	props := shell.ProjectWorkspaceProps{OnRetry: resource.Reload}
	switch {
	case current.Error != nil:
		props.State, props.ErrorMessage = shell.SurfaceFailed, current.Error.Error()
	case current.Loading || !current.Ready:
		props.State = shell.SurfaceLoading
	default:
		props.State = shell.SurfaceReady
		props.Rows, props.HasMore = current.Value.Rows, current.Value.HasMore
	}
	_ = state.DataReady
	return mountedProjectSource{
		Props: &props, Rows: props.Rows, Reload: resource.Reload,
	}
}

// mountedProjectAnswer is one coordinator answer about the projects.
type mountedProjectAnswer struct {
	Rows    []shell.ProjectRow
	HasMore bool
}
