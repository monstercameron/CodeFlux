package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateRepositorySourceIsDeterministicAndComplete(t *testing.T) {
	source := t.TempDir()
	writeTestFile(t, filepath.Join(source, "migrations", "000000_bootstrap.sql"), "SELECT 1;\n")
	writeTestFile(t, filepath.Join(source, "web", "assets", "static", "client.wasm"), "\x00asm")
	writeTestFile(t, filepath.Join(source, "internal", "events", "kinds.go"), "package events\n\n//codeflux:event task.started\n")
	// PIPE-148n. The architecture map reads the planning declarations, so the
	// fixture carries a minimal conforming pair. It is written out rather than
	// copied from internal/planning so that this test pins what the generator
	// REQUIRES of that package, not what the package happens to contain today.
	writeTestFile(t, filepath.Join(source, "internal", "planning", "graph.go"),
		`package planning

type PhaseKind string

const (
	PhaseDepth  PhaseKind = "depth"
	PhaseIntent PhaseKind = "intent"
)

var phaseOrder = []PhaseKind{PhaseDepth, PhaseIntent}

type NodeKind string

const (
	NodeArtifact NodeKind = "artifact"
)

type NodeState string

const (
	NodeProposed NodeState = "proposed"
)

type AuthorityClass string

const (
	AuthorityUser AuthorityClass = "user"
)

type ClaimKind string

const (
	ClaimIntent ClaimKind = "intent"
)

type EdgeKind string

const (
	EdgeGroundedIn EdgeKind = "grounded-in"
)
`)
	writeTestFile(t, filepath.Join(source, "internal", "planning", "depth.go"),
		`package planning

type RiskDimension string

const (
	RiskAmbiguity RiskDimension = "ambiguity"
)

var allRiskDimensions = []RiskDimension{RiskAmbiguity}

func BuildPlanningProfile() PlanningProfile {
	return PlanningProfile{RequiredPhases: []PhaseKind{PhaseDepth}}
}
`)
	first := t.TempDir()
	second := t.TempDir()

	if err := generateRepositorySource(source, first); err != nil {
		t.Fatalf("first generation: %v", err)
	}
	if err := generateRepositorySource(source, second); err != nil {
		t.Fatalf("second generation: %v", err)
	}
	if err := compareDirectoryTrees(first, second); err != nil {
		t.Fatalf("deterministic generation: %v", err)
	}
	for _, fixture := range []struct {
		path string
		want string
	}{
		{path: "migrations/catalog_gen.go", want: "000000_bootstrap.sql"},
		{path: "web/assets/manifest_gen.go", want: "static/client.wasm"},
		{path: "internal/events/registry_gen.go", want: "task.started"},
		{path: "internal/buildinfo/versions_gen.go", want: "generatedFrontendVersion"},
	} {
		content, err := os.ReadFile(filepath.Join(first, filepath.FromSlash(fixture.path)))
		if err != nil {
			t.Fatalf("read %s: %v", fixture.path, err)
		}
		if !strings.HasPrefix(string(content), "// Code generated ") ||
			!strings.Contains(string(content), fixture.want) {
			t.Errorf("generated %s lacks header or %q:\n%s", fixture.path, fixture.want, content)
		}
	}

	// The map is generated beside the Go outputs and must carry the Markdown
	// comment form of the marker; the Go form would render as body text.
	mapContent, err := os.ReadFile(filepath.Join(first, filepath.FromSlash(architectureMapPath)))
	if err != nil {
		t.Fatalf("read generated architecture map: %v", err)
	}
	if !strings.HasPrefix(string(mapContent), "<!-- Code generated ") {
		t.Errorf("generated %s lacks the Markdown generated-file marker", architectureMapPath)
	}
	if !strings.Contains(string(mapContent), "`depth`") {
		t.Errorf("generated %s does not name the planning phases the fixture declares",
			architectureMapPath)
	}
}

func TestFrontendAssetDescriptorsAllowNoPreSpikeAssets(t *testing.T) {
	descriptors, version, err := frontendAssetDescriptors(t.TempDir())
	if err != nil {
		t.Fatalf("empty frontend assets: %v", err)
	}
	if len(descriptors) != 0 {
		t.Fatalf("descriptors = %#v, want none", descriptors)
	}
	if version != "assets-e3b0c44298fc" {
		t.Fatalf("version = %q, want empty-set digest", version)
	}
}

func TestEventKindNamesRejectsDuplicateDirective(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "internal", "events", "first.go"), "package events\n\n//codeflux:event task.started\n")
	writeTestFile(t, filepath.Join(root, "internal", "events", "second.go"), "package events\n\n//codeflux:event task.started\n")

	if _, err := eventKindNames(root); err == nil || !strings.Contains(err.Error(), "duplicated") {
		t.Fatalf("duplicate event error = %v", err)
	}
}
