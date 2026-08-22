package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

// The map's whole claim is that it cannot describe a flow the code does not
// have. These tests are what make that claim checkable rather than asserted:
// the first two pin regeneration, the middle ones pin that every declaration
// actually reaches the page — which is what makes "delete a stage and the map
// changes" true by construction rather than by hope — and the last two pin the
// two repository rules the artifact had to satisfy to exist at all.

func TestPIPE148nArchitectureMapRegeneratesByteStable(t *testing.T) {
	root := repositoryRootForTest(t)
	first, err := renderPipelineArchitectureMap(root)
	if err != nil {
		t.Fatalf("render architecture map: %v", err)
	}
	second, err := renderPipelineArchitectureMap(root)
	if err != nil {
		t.Fatalf("render architecture map again: %v", err)
	}
	if first != second {
		t.Fatal("regenerating the architecture map without changing a declaration " +
			"produced different bytes; a generated artifact that churns makes " +
			"generate-check fail on every unrelated commit and gets deleted")
	}
}

func TestPIPE148nCommittedArchitectureMapMatchesTheDeclarations(t *testing.T) {
	root := repositoryRootForTest(t)
	rendered, err := renderPipelineArchitectureMap(root)
	if err != nil {
		t.Fatalf("render architecture map: %v", err)
	}
	committed, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(architectureMapPath)))
	if err != nil {
		t.Fatalf("read committed architecture map: %v", err)
	}
	if !bytes.Equal([]byte(rendered), committed) {
		t.Fatalf("%s no longer matches the declarations it is generated from; "+
			"run `codeflux-dev generate`", architectureMapPath)
	}
}

func TestPIPE148nMapIsComparedByGenerateCheck(t *testing.T) {
	// Without this entry the map would regenerate into the staging tree and
	// nothing would ever compare it, which is precisely the failure the ticket
	// describes: a document that looks maintained and is not.
	found := false
	for _, path := range generatedRepositoryPaths {
		if path == architectureMapPath {
			found = true
		}
	}
	if !found {
		t.Fatalf("generatedRepositoryPaths does not contain %s, so generate-check "+
			"would never notice the map drifting", architectureMapPath)
	}
}

func TestPIPE148nEveryDeclaredStageReachesThePage(t *testing.T) {
	root := repositoryRootForTest(t)
	rendered, err := renderPipelineArchitectureMap(root)
	if err != nil {
		t.Fatalf("render architecture map: %v", err)
	}
	for _, stage := range pipeline.Flow {
		if !strings.Contains(rendered, "`"+stage.Name+"`") {
			t.Errorf("stage %d %q is declared in Flow and absent from the map",
				stage.Number, stage.Name)
		}
		if !strings.Contains(rendered, stage.Gate) {
			t.Errorf("stage %d %q reaches the map without its gate, so a reader "+
				"learns the stage ran and not what it established",
				stage.Number, stage.Name)
		}
	}
	for _, phase := range pipeline.Phases {
		if !strings.Contains(rendered, "### Phase: "+string(phase)) {
			t.Errorf("phase %q is declared and has no section in the map", phase)
		}
	}
	for _, profile := range pipeline.Profiles {
		if !strings.Contains(rendered, "### `"+profile.Name+"`") {
			t.Errorf("run profile %q is declared and absent from the map", profile.Name)
		}
		for _, decline := range profile.Declines {
			if !strings.Contains(rendered, decline.Reason) {
				t.Errorf("profile %q declines stage %d without its reason reaching "+
					"the map; a decline with no reason reads as a gap",
					profile.Name, decline.Stage)
			}
		}
	}
}

func TestPIPE148nRemovingADeclarationChangesTheMap(t *testing.T) {
	// The ticket asks that deleting a stage from the source flow make
	// generate-check fail until the map regenerates. The flow half is compiled
	// in, so its half of that property is what the test above establishes:
	// every declared stage reaches the page, therefore removing one changes
	// the bytes. The planning half is read from source, so it can be shown
	// directly — and is, because a source read is the half that could silently
	// stop finding anything at all.
	root := repositoryRootForTest(t)
	baseline, err := renderPipelineArchitectureMap(root)
	if err != nil {
		t.Fatalf("render baseline: %v", err)
	}
	if !strings.Contains(baseline, "`architecture`") {
		t.Fatal("the baseline map does not name the architecture phase, so this " +
			"test would pass without proving anything")
	}

	altered := copyPlanningSourcesForTest(t, root)
	rewritePlanningFileForTest(t, filepath.Join(altered, "internal", "planning", "graph.go"),
		func(source string) string {
			source = strings.Replace(source,
				"\tPhaseArchitecture PhaseKind = \"architecture\"\n", "", 1)
			return strings.Replace(source,
				"\tPhaseArchitecture, PhaseBehavior, PhaseVerification, PhaseExecution,",
				"\tPhaseBehavior, PhaseVerification, PhaseExecution,", 1)
		})
	rewritePlanningFileForTest(t, filepath.Join(altered, "internal", "planning", "depth.go"),
		func(source string) string {
			return strings.ReplaceAll(source, "PhaseArchitecture", "PhaseBehavior")
		})

	changed, err := renderPipelineArchitectureMap(altered)
	if err != nil {
		t.Fatalf("render against altered declarations: %v", err)
	}
	if changed == baseline {
		t.Fatal("removing a declared planning phase left the map byte-identical; " +
			"the map is not reading the declarations it claims to")
	}
	if strings.Contains(changed, "1. `architecture`") ||
		strings.Contains(changed, "5. `architecture`") {
		t.Fatal("the removed phase still appears in the cascade ordering")
	}
}

func TestPIPE148nRefusesAPhaseDeclaredButNeverOrdered(t *testing.T) {
	// A phase the cascade declares and never orders is invisible to phaseRank
	// and would be invisible here too. Printing the shorter order would
	// document a cascade nobody wrote; refusing says so instead.
	root := repositoryRootForTest(t)
	altered := copyPlanningSourcesForTest(t, root)
	rewritePlanningFileForTest(t, filepath.Join(altered, "internal", "planning", "graph.go"),
		func(source string) string {
			return strings.Replace(source,
				"\tPhaseArchitecture, PhaseBehavior, PhaseVerification, PhaseExecution,",
				"\tPhaseBehavior, PhaseVerification, PhaseExecution,", 1)
		})
	if _, err := renderPipelineArchitectureMap(altered); err == nil {
		t.Fatal("a phase declared and never ordered was accepted; the map would " +
			"have printed a cascade shorter than the one the package declares")
	} else if !strings.Contains(err.Error(), "phaseOrder") {
		t.Fatalf("refusal does not name the table at fault: %v", err)
	}
}

func TestPIPE148nGeneratedMarkdownHeaderIsRecognised(t *testing.T) {
	const marker = "<!-- Code generated by codeflux-dev generate. DO NOT EDIT. -->\n" +
		"<!-- Source: test; generator schema: 1. -->\n"

	declared := t.TempDir()
	writeTestFile(t, filepath.Join(declared, filepath.FromSlash(architectureMapPath)), marker)
	if err := checkGeneratedHeaders(declared, []string{architectureMapPath}); err != nil {
		t.Fatalf("the map's own generated header was rejected: %v", err)
	}

	// The point of recognising the Markdown form is that it puts generated
	// documents under the same rule as generated Go, not that it exempts them.
	undeclared := t.TempDir()
	writeTestFile(t, filepath.Join(undeclared, filepath.FromSlash("docs/invented.md")), marker)
	err := checkGeneratedHeaders(undeclared, []string{"docs/invented.md"})
	if err == nil {
		t.Fatal("a generated Markdown file at an undeclared path was accepted")
	}
	if !strings.Contains(err.Error(), "outside a declared path") {
		t.Fatalf("refusal does not say what is wrong: %v", err)
	}
}

func TestPIPE148nNoTrackedBrowserSourceSurvives(t *testing.T) {
	// The hand-maintained map was a tracked .html, which this rule forbids
	// unconditionally; it was red from the day it landed. Replacing it with a
	// generated Markdown artifact is what closes that, and this pins it shut.
	root := repositoryRootForTest(t)
	tracked, err := trackedFiles(context.Background(), root)
	if err != nil {
		t.Fatalf("trackedFiles: %v", err)
	}
	if err := checkNoTrackedBrowserSource(tracked); err != nil {
		t.Fatalf("tracked browser-language source is back: %v", err)
	}
}

func repositoryRootForTest(t *testing.T) string {
	t.Helper()
	root, err := repositoryRoot()
	if err != nil {
		t.Skipf("repository root unavailable: %v", err)
	}
	return root
}

// copyPlanningSourcesForTest builds a temporary root holding only the two
// planning files the map reads, so an altered declaration can be rendered
// without touching the repository.
func copyPlanningSourcesForTest(t *testing.T, root string) string {
	t.Helper()
	destination := t.TempDir()
	for _, name := range []string{"graph.go", "depth.go"} {
		source := filepath.Join(root, "internal", "planning", name)
		content, err := os.ReadFile(source)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		writeTestFile(t, filepath.Join(destination, "internal", "planning", name), string(content))
	}
	return destination
}

func rewritePlanningFileForTest(t *testing.T, path string, rewrite func(string) string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	updated := rewrite(string(content))
	if updated == string(content) {
		t.Fatalf("the rewrite matched nothing in %s, so the test would prove "+
			"nothing about a changed declaration", filepath.Base(path))
	}
	if err := os.WriteFile(path, []byte(updated), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestPIPE148nGenerateCheckReportsAStaleMap(t *testing.T) {
	// The ticket asks that a changed declaration make generate-check fail
	// until the map regenerates. This is that failure, produced through the
	// same two calls generate-check makes -- generateRepositorySource into a
	// staging tree, then compareGeneratedPath against the committed one -- so
	// it is the command's behaviour and not a restatement of it.
	source := t.TempDir()
	writeTestFile(t, filepath.Join(source, "migrations", "000000_bootstrap.sql"), "SELECT 1;\n")
	writeTestFile(t, filepath.Join(source, "internal", "events", "kinds.go"),
		"package events\n")
	planning := copyPlanningSourcesForTest(t, repositoryRootForTest(t))
	for _, name := range []string{"graph.go", "depth.go"} {
		content, err := os.ReadFile(filepath.Join(planning, "internal", "planning", name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		writeTestFile(t, filepath.Join(source, "internal", "planning", name), string(content))
	}

	committed := t.TempDir()
	if err := generateRepositorySource(source, committed); err != nil {
		t.Fatalf("generate the committed map: %v", err)
	}
	if err := compareGeneratedPath(committed, committed, architectureMapPath); err != nil {
		t.Fatalf("a freshly generated map already reports drift: %v", err)
	}

	// One declaration changes, and nothing regenerates the committed copy.
	rewritePlanningFileForTest(t, filepath.Join(source, "internal", "planning", "graph.go"),
		func(text string) string {
			return strings.Replace(text,
				"\tPhaseArchitecture, PhaseBehavior, PhaseVerification, PhaseExecution,",
				"\tPhaseBehavior, PhaseVerification, PhaseExecution, PhaseArchitecture,", 1)
		})
	staging := t.TempDir()
	if err := generateRepositorySource(source, staging); err != nil {
		t.Fatalf("regenerate after the change: %v", err)
	}
	err := compareGeneratedPath(committed, staging, architectureMapPath)
	if err == nil {
		t.Fatal("a reordered planning cascade left generate-check green; the map " +
			"would have gone on describing an order the package no longer declares")
	}
	if !strings.Contains(err.Error(), architectureMapPath) {
		t.Fatalf("the failure does not name the stale artifact: %v", err)
	}
}
