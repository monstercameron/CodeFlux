package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

func TestPlannedLayoutCreatesColocatedPackageScaffolds(t *testing.T) {
	worktree := t.TempDir()
	steps := []agentloop.PlanStep{
		{ID: "source", Kind: agentloop.StepKindEdit, SummaryRedacted: "implement LRU behavior", ExpectedFiles: []string{"cmd/lru/main.go"}},
		{ID: "tests", Kind: agentloop.StepKindEdit, SummaryRedacted: "verify LRU behavior", ExpectedFiles: []string{"cmd/lru/main_test.go"}},
		{ID: "verify", Kind: agentloop.StepKindTest},
	}
	layout, err := materializePlannedLayout(worktree, steps)
	if err != nil {
		t.Fatal(err)
	}
	if len(layout.Files) != 2 || layout.Files[0].Package != "main" || layout.Files[1].Package != "main" {
		t.Fatalf("layout = %+v", layout)
	}
	for _, path := range []string{"cmd/lru/main.go", "cmd/lru/main_test.go"} {
		content, readErr := os.ReadFile(filepath.Join(worktree, filepath.FromSlash(path)))
		if readErr != nil || string(content) != "package main\n" {
			t.Fatalf("%s scaffold = %q, %v", path, content, readErr)
		}
	}
	context := layout.contextItem().ContentRedacted
	for _, wanted := range []string{"cmd/lru/main.go", "cmd/lru/main_test.go", "package main", "implement LRU behavior"} {
		if !strings.Contains(context, wanted) {
			t.Fatalf("layout context omitted %q: %s", wanted, context)
		}
	}
}

func TestPlannedLayoutUsesExistingPackageAsAuthority(t *testing.T) {
	worktree := t.TempDir()
	directory := filepath.Join(worktree, "internal", "cache")
	if err := os.MkdirAll(directory, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "cache.go"), []byte("package store\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	layout, err := materializePlannedLayout(worktree, []agentloop.PlanStep{{
		ID: "test", Kind: agentloop.StepKindEdit,
		ExpectedFiles: []string{"internal/cache/cache_test.go"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if layout.Files[0].Package != "store" {
		t.Fatalf("existing package was not authoritative: %+v", layout.Files[0])
	}
}

func TestPlannedLayoutInjectsOnlyBoundedFileResponsibility(t *testing.T) {
	worktree := t.TempDir()
	steps := []agentloop.PlanStep{{
		ID: "source", Kind: agentloop.StepKindEdit,
		SummaryRedacted: "Write main.go — every program behavior:\n1. first\n2. second\n" +
			fileResponsibilityMarker + "own the command boundary",
		ExpectedFiles: []string{"main.go"},
	}}
	layout, err := materializePlannedLayout(worktree, steps)
	if err != nil {
		t.Fatal(err)
	}
	if got := layout.Files[0].Guidance; got != "own the command boundary" {
		t.Fatalf("layout guidance repeated the whole plan: %q", got)
	}
	if strings.Contains(layout.contextItem().ContentRedacted, "every program behavior") {
		t.Fatal("layout context duplicated the behavior plan")
	}
}

func TestPlannedLayoutPreservesDependencyOrder(t *testing.T) {
	worktree := t.TempDir()
	steps := []agentloop.PlanStep{
		{ID: "library", Kind: agentloop.StepKindEdit, SummaryRedacted: "implement reusable result", ExpectedFiles: []string{"fp/result.go"}},
		{ID: "domain", Kind: agentloop.StepKindEdit, SummaryRedacted: "implement statistics", ExpectedFiles: []string{"stats/mean.go"}},
		{ID: "command", Kind: agentloop.StepKindEdit, SummaryRedacted: "compose the command", ExpectedFiles: []string{"cmd/mean/main.go"}},
	}
	layout, err := materializePlannedLayout(worktree, steps)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"fp/result.go", "stats/mean.go", "cmd/mean/main.go"}
	for index, path := range want {
		if layout.Files[index].Path != path {
			t.Fatalf("layout order = %+v, want dependency order %v", layout.Files, want)
		}
	}
	context := layout.contextItem().ContentRedacted
	if strings.Index(context, "fp/result.go") > strings.Index(context, "cmd/mean/main.go") {
		t.Fatalf("context reordered consumer before dependency:\n%s", context)
	}
}
