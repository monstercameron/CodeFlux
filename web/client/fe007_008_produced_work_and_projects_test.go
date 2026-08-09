package main

import (
	"strings"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/producedwork"
	"codeflux.dev/codeflux/web/frontend/routes"
	"codeflux.dev/codeflux/web/frontend/shell"
)

func newTestArtifactID(t *testing.T) domain.ArtifactID {
	t.Helper()
	id, err := domain.NewArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// TestFE007ProducedFilesCarryTheNameARunWroteThem is the claim FE-007's panel
// exists to make: a person can see which files a run wrote.
//
// A listing keyed only on artifact type and content hash shows N rows reading
// "generated-source" distinguished by nothing a reader can use, which is the
// defect FE-006d filed and this surface would otherwise inherit.
func TestFE007ProducedFilesCarryTheNameARunWroteThem(t *testing.T) {
	first, second := newTestArtifactID(t), newTestArtifactID(t)
	files := producedWorkFiles(&codefluxv1.ListTaskArtifactsResponse{
		Artifacts: []*codefluxv1.TaskArtifactSummary{
			{
				ArtifactId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
					Value: first.String(),
				},
				ArtifactType: "generated-source", MediaType: "text/x-go",
				SizeBytes:   412,
				ContentHash: strings.Repeat("a", 64),
				RepositoryRelativePath: &codefluxv1.SafePath{
					WorkspaceRelativeSlashPath: "cmd/generated/main.go",
				},
			},
			{
				ArtifactId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
					Value: second.String(),
				},
				ArtifactType: "generated-source", SizeBytes: 120,
				ContentHash: strings.Repeat("b", 64),
			},
		},
	})
	if len(files) != 2 {
		t.Fatalf("shaped %d files, want 2", len(files))
	}
	if got := producedwork.FileLabel(files[0]); got != "cmd/generated/main.go" {
		t.Errorf("named file label = %q, want its path", got)
	}
	// A row with no recorded path says so and falls back to its identity, which
	// is the only thing that distinguishes it from the next row. Rendering an
	// empty label would give two rows the same name.
	unnamed := producedwork.FileLabel(files[1])
	if !strings.Contains(unnamed, "path not recorded") {
		t.Errorf("unnamed file label = %q, want it to say the path is not recorded", unnamed)
	}
	if !strings.Contains(unnamed, second.String()) {
		t.Errorf("unnamed file label = %q, want it to fall back to the identity", unnamed)
	}
	if producedwork.FileLabel(files[0]) == unnamed {
		t.Error("a named and an unnamed file render the same label")
	}
}

// TestFE007AnUnparsableArtifactIdentityIsDroppedRatherThanOffered: a row whose
// identity cannot be parsed cannot be read back, so offering it would offer a
// control that always fails.
func TestFE007AnUnparsableArtifactIdentityIsDroppedRatherThanOffered(t *testing.T) {
	files := producedWorkFiles(&codefluxv1.ListTaskArtifactsResponse{
		Artifacts: []*codefluxv1.TaskArtifactSummary{{
			ArtifactId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_ARTIFACT,
				Value: "not-an-artifact-identity",
			},
			ArtifactType: "generated-source",
		}},
	})
	if len(files) != 0 {
		t.Fatalf("an unparsable identity produced %d rows, want none", len(files))
	}
}

// TestFE007ALongFileIsCutOnARuneBoundaryAndSaysSo.
//
// A file quietly shown in part is a file somebody reads the end of and
// believes. The cut must also not split a character, or a long file renders as
// a malformed one.
func TestFE007ALongFileIsCutOnARuneBoundaryAndSaysSo(t *testing.T) {
	artifactID := newTestArtifactID(t).String()

	short := producedWorkContent(&codefluxv1.GetTaskArtifactResponse{
		Content: &codefluxv1.RedactedText{Value: "package main\n"},
	}, artifactID)
	if short.Truncated {
		t.Error("a short file was reported as truncated")
	}
	if short.Text != "package main\n" {
		t.Errorf("short content = %q", short.Text)
	}

	// Multi-byte runes across the whole file, so a naive byte cut lands inside
	// one with overwhelming probability.
	long := strings.Repeat("é", producedWorkReaderLimit)
	cut := producedWorkContent(&codefluxv1.GetTaskArtifactResponse{
		Content: &codefluxv1.RedactedText{Value: long},
	}, artifactID)
	if !cut.Truncated {
		t.Fatal("a file over the reader limit was not reported as truncated")
	}
	if len(cut.Text) > producedWorkReaderLimit {
		t.Fatalf("truncated text is %d bytes, over the %d limit",
			len(cut.Text), producedWorkReaderLimit)
	}
	if !isValidUTF8(cut.Text) {
		t.Fatal("the cut landed inside a character, so a long file renders as a " +
			"malformed one")
	}
}

func isValidUTF8(value string) bool {
	for _, r := range value {
		if r == '�' {
			return false
		}
	}
	return true
}

// TestFE007ASelectionFromAnotherTaskIsDropped: an artifact identity from a
// previous task is refused by the server, and that refusal is
// indistinguishable from a missing file to somebody reading the surface.
func TestFE007ASelectionFromAnotherTaskIsDropped(t *testing.T) {
	held := newTestArtifactID(t).String()
	other := newTestArtifactID(t).String()
	files := []producedwork.File{{ArtifactID: held}}

	if !producedWorkHasArtifact(files, held) {
		t.Error("a selection present in the listing was dropped")
	}
	if producedWorkHasArtifact(files, other) {
		t.Error("a selection absent from the listing was kept")
	}
	if producedWorkHasArtifact(files, "") {
		t.Error("an empty selection was reported as present")
	}
}

// TestFE007TheSurfaceDoesNotDescribeItselfAsComplete is FE-006e's standing
// limitation, honoured where a person can see it.
//
// For artifacts recorded before migration 000041, content a second task
// produced that an earlier task had already stored was never attributed to it
// and cannot be recovered. A panel that said "these are the files this run
// wrote" would be confidently wrong on exactly the project shape the ladder
// produces.
func TestFE007TheSurfaceDoesNotDescribeItselfAsComplete(t *testing.T) {
	line := producedwork.SummaryLine(producedwork.Props{
		State:      producedwork.StateReady,
		Files:      []producedwork.File{{ArtifactID: "art_1"}, {ArtifactID: "art_2"}},
		Incomplete: true,
	})
	if !strings.Contains(line, "2 files") {
		t.Errorf("summary = %q, want it to count the files", line)
	}
	if !strings.Contains(line, "may be missing") {
		t.Errorf("summary = %q, want it to state that the listing may be "+
			"incomplete for artifacts predating attribution", line)
	}

	// And an empty run says it recorded nothing rather than counting zero
	// files, because "0 files" reads as a measurement and this is a state.
	empty := producedwork.SummaryLine(producedwork.Props{State: producedwork.StateReady})
	if !strings.Contains(empty, "no files") {
		t.Errorf("empty summary = %q", empty)
	}
}

// TestFE008ProjectRowsAreDistinguishableAtLadderScale is the collision FE-005
// filed, seen from the surface.
//
// Every ladder fixture passes the literal name "Engine", so 250 projects render
// 250 rows reading "Engine" against 250 repositories reading "repo". The counts
// are what tell them apart.
func TestFE008ProjectRowsAreDistinguishableAtLadderScale(t *testing.T) {
	first, second := newTestProjectID(t), newTestProjectID(t)
	description := "the rungs that produced atoms"
	rows := projectRows(&codefluxv1.ListProjectsResponse{
		Projects: []*codefluxv1.ProjectSummary{
			{
				ProjectId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
					Value: first.String(),
				},
				Name:        &codefluxv1.RedactedText{Value: "Engine"},
				Description: &codefluxv1.RedactedText{Value: description},
				Counts: &codefluxv1.ProjectCounts{
					Repositories: 1, Threads: 3, Tasks: 48, Artifacts: 96,
					RegisteredAtoms: 15, MemoryArtifacts: 2,
				},
			},
			{
				ProjectId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
					Value: second.String(),
				},
				Name:   &codefluxv1.RedactedText{Value: "Engine"},
				Counts: &codefluxv1.ProjectCounts{Repositories: 1},
			},
		},
	}, first.String(), map[string]string{})

	if len(rows) != 2 {
		t.Fatalf("shaped %d rows, want 2", len(rows))
	}
	if rows[0].Name != rows[1].Name {
		t.Fatal("the fixture no longer reproduces the colliding-name case")
	}
	if shell.ProjectRowMetaLine(rows[0]) == shell.ProjectRowMetaLine(rows[1]) {
		t.Fatalf("two projects named %q render identically: %q", rows[0].Name,
			shell.ProjectRowMetaLine(rows[0]))
	}
	if !rows[0].Current {
		t.Error("the session's own project was not marked current")
	}
	if rows[1].Current {
		t.Error("a project this session is not in was marked current")
	}

	// Every count is stated including zero: an omitted zero reads as "not
	// measured", which is a different claim.
	meta := shell.ProjectRowMetaLine(rows[1])
	for _, expected := range []string{"1 repository", "0 threads", "0 tasks", "0 atoms"} {
		if !strings.Contains(meta, expected) {
			t.Errorf("meta line %q is missing %q", meta, expected)
		}
	}
}

// TestFE008DescriptionPresenceSurvivesToTheRow keeps "never described" and
// "described as nothing" apart, which is the whole reason the column is
// nullable.
func TestFE008DescriptionPresenceSurvivesToTheRow(t *testing.T) {
	undescribed, empty := newTestProjectID(t), newTestProjectID(t)
	blank := ""
	rows := projectRows(&codefluxv1.ListProjectsResponse{
		Projects: []*codefluxv1.ProjectSummary{
			{
				ProjectId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
					Value: undescribed.String(),
				},
				Name: &codefluxv1.RedactedText{Value: "never described"},
			},
			{
				ProjectId: &codefluxv1.StableIdentity{
					Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_PROJECT,
					Value: empty.String(),
				},
				Name:        &codefluxv1.RedactedText{Value: "described as nothing"},
				Description: &codefluxv1.RedactedText{Value: blank},
			},
		},
	}, "", map[string]string{})
	if len(rows) != 2 {
		t.Fatalf("shaped %d rows, want 2", len(rows))
	}
	if rows[0].Described {
		t.Error("a project nobody described was reported as described")
	}
	if !rows[1].Described {
		t.Error("a project described as the empty string was reported as never " +
			"described; the two are different facts and the row lost one")
	}
}

// TestFE008AProjectListingAdmitsItsOwnRoutes ties the listing to route
// restoration: /project/{id} is checked against what the listing found.
func TestFE008AProjectListingAdmitsItsOwnRoutes(t *testing.T) {
	listed, stranger := newTestProjectID(t), newTestProjectID(t)
	rows := []shell.ProjectRow{{ProjectID: listed.String(), Name: "listed"}}
	accessible := accessibleProjectIdentities(rows)

	base := routes.RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
		AccessibleProjects: accessible,
	}
	admitted := routes.Restore(mustPath(t, routes.Route{
		Name: routes.Project, ProjectID: listed,
	}), base)
	if admitted.Reason != routes.RestoreAccepted {
		t.Fatalf("a listed project was refused: %q", admitted.Reason)
	}
	refused := routes.Restore(mustPath(t, routes.Route{
		Name: routes.Project, ProjectID: stranger,
	}), base)
	if refused.Reason != routes.RestoreProjectUnavailable {
		t.Fatalf("an unlisted project = %q, want project-unavailable", refused.Reason)
	}
	if refused.Route.Name != routes.Projects {
		t.Fatalf("a refused project route went to %v, want the project list",
			refused.Route.Name)
	}
}

// TestFE008NothingKnownDoesNotRefuseTheListing guards the state that would make
// the surface unreachable by the only route that leads to it.
func TestFE008NothingKnownDoesNotRefuseTheListing(t *testing.T) {
	if accessibleProjectIdentities(nil) != nil {
		t.Fatal("an empty listing published a restriction; nothing known and " +
			"nothing permitted are different claims")
	}
	unknown := routes.RestorationContext{
		CoordinatorAvailable: true, Compatible: true,
		Authenticated: true, FirstRunComplete: true,
	}
	restored := routes.Restore(mustPath(t, routes.Route{
		Name: routes.Project, ProjectID: newTestProjectID(t),
	}), unknown)
	if restored.Reason == routes.RestoreProjectUnavailable {
		t.Fatal("a project route was refused before anything was known about " +
			"projects, which makes the listing unreachable")
	}
}

func newTestProjectID(t *testing.T) domain.ProjectID {
	t.Helper()
	id, err := domain.NewProjectID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}
