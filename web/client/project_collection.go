package main

import (
	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/routes"
	"codeflux.dev/codeflux/web/frontend/shell"
)

// projectRows renders one ProjectService page into listing rows (FE-004,
// FE-008).
//
// It is a pure function so the shaping can be tested without a browser or a
// coordinator: what a row says about a project is a claim, and claims are worth
// testing separately from the transport that fetched them.
//
// currentProjectID marks the project this session's own repository belongs to,
// and entryPaths maps a project to the route that opens it. Both are supplied
// rather than derived here, because only the caller knows which repository the
// session holds and which threads it can enter through.
func projectRows(
	response *codefluxv1.ListProjectsResponse,
	currentProjectID string,
	entryPaths map[string]string,
) []shell.ProjectRow {
	summaries := response.GetProjects()
	rows := make([]shell.ProjectRow, 0, len(summaries))
	for _, summary := range summaries {
		projectID, err := domain.ParseProjectID(summary.GetProjectId().GetValue())
		if err != nil {
			// An identity this client cannot parse is one it must not offer as
			// a destination. Dropping the row is better than rendering a
			// control that navigates nowhere.
			continue
		}
		identity := projectID.String()
		row := shell.ProjectRow{
			ProjectID: identity,
			Name:      summary.GetName().GetValue(),
			Current:   identity == currentProjectID,
			EntryPath: entryPaths[identity],
			Counts: shell.ProjectCounts{
				Repositories:    summary.GetCounts().GetRepositories(),
				Threads:         summary.GetCounts().GetThreads(),
				Tasks:           summary.GetCounts().GetTasks(),
				Artifacts:       summary.GetCounts().GetArtifacts(),
				RegisteredAtoms: summary.GetCounts().GetRegisteredAtoms(),
				MemoryArtifacts: summary.GetCounts().GetMemoryArtifacts(),
			},
		}
		// Described is read from field presence, not from the text. A project
		// somebody deliberately saved an empty description for is described;
		// one nobody has touched is not, and testing Description == "" would
		// lose exactly that distinction.
		if summary.Description != nil {
			row.Described = true
			row.Description = summary.GetDescription().GetValue()
		}
		if row.Name == "" {
			row.Name = identity
		}
		rows = append(rows, row)
	}
	return rows
}

// projectEntryPaths maps each project to the route that opens it.
//
// Only the session's own project gets an entry path, and only when the document
// names a thread to enter through. Assuming the open thread belongs to every
// listed project would send a person into another project's conversation, which
// is the same mistake selectedThreadRoutes avoids one level down.
func projectEntryPaths(
	envelope bootstrapEnvelope,
	resolved routeScopeCache,
) map[string]string {
	paths := map[string]string{}
	for _, scope := range resolved {
		if scope.ProjectID.IsZero() || scope.RepositoryID.IsZero() {
			continue
		}
		thread := scope.DefaultThread
		if thread.IsZero() {
			continue
		}
		path, err := routes.Path(routes.Route{
			Name: routes.ThreadWorkspace, RepositoryID: scope.RepositoryID,
			ThreadID: thread,
		})
		if err != nil {
			continue
		}
		paths[scope.ProjectID.String()] = path
	}
	return paths
}

// currentProjectIdentity is the project this session's repository belongs to.
//
// It comes from the resolved scope rather than from the document, because the
// document names a repository and a project is one join away -- which is
// precisely the indirection FE-004 exists to remove.
func currentProjectIdentity(
	envelope bootstrapEnvelope,
	resolved routeScopeCache,
) string {
	selected := envelope.SelectedRepositoryID
	if selected == nil {
		return ""
	}
	scope, ok := resolved[selected.GetValue()]
	if !ok || scope.ProjectID.IsZero() {
		return ""
	}
	return scope.ProjectID.String()
}

// accessibleProjectIdentities is the set route restoration may enter (FE-008).
//
// A nil result means nothing is known yet, which routes.Restore deliberately
// treats as "do not refuse": the listing is itself how a person discovers which
// projects exist, so refusing before anything is known would make the surface
// unreachable by the only route that leads to it.
func accessibleProjectIdentities(rows []shell.ProjectRow) map[string]bool {
	if len(rows) == 0 {
		return nil
	}
	accessible := make(map[string]bool, len(rows))
	for _, row := range rows {
		accessible[row.ProjectID] = true
	}
	return accessible
}

// projectSurface gives the project list its navigation.
//
// Without this the rows render and do nothing: a control that looks clickable
// and is not is worse than no control, because a person concludes the product
// is broken rather than that the feature is absent. Selecting a project is a
// route change -- /project/{id} -- so the address bar can describe where
// somebody is, which is the whole reason FE-008 added the route.
func projectSurface(
	props *shell.ProjectWorkspaceProps,
	navigate func(string),
) *shell.ProjectWorkspaceProps {
	if props == nil {
		return nil
	}
	surface := *props
	surface.OnNavigatePath = navigate
	surface.OnSelect = func(identity string) {
		if navigate == nil {
			return
		}
		projectID, err := domain.ParseProjectID(identity)
		if err != nil {
			return
		}
		path, err := routes.Path(routes.Route{Name: routes.Project, ProjectID: projectID})
		if err != nil {
			return
		}
		navigate(path)
	}
	return &surface
}
