package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLAD006_LadderRootsAreUniqueAndRetained(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ladder")
	first, err := allocateRetainedLadderRoot(base, "shared")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(first, "codeflux.sqlite3")
	if err := os.WriteFile(marker, []byte("first run"), 0o600); err != nil {
		t.Fatal(err)
	}
	second, err := allocateRetainedLadderRoot(base, "shared")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatalf("two runs received the same root %s", first)
	}
	if got, err := os.ReadFile(marker); err != nil || string(got) != "first run" {
		t.Fatalf("allocating the second run clobbered the first: content=%q err=%v", got, err)
	}
	if entries, err := os.ReadDir(second); err != nil || len(entries) != 0 {
		t.Fatalf("the second run inherited prior contents: entries=%v err=%v", entries, err)
	}
}

func TestLAD006_LadderRootLabelCannotEscapeArtifactRoot(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ladder")
	root, err := allocateRetainedLadderRoot(base, `..\..\outside/rung`)
	if err != nil {
		t.Fatal(err)
	}
	relative, err := filepath.Rel(base, root)
	if err != nil {
		t.Fatal(err)
	}
	if relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
		t.Fatalf("allocated root escaped artifact directory: %s", root)
	}
}

func TestLAD078_LadderRootLeavesRoomForNestedTaskWorktrees(t *testing.T) {
	base := filepath.Join(t.TempDir(), "ladder")
	root, err := allocateRetainedLadderRoot(
		base, "isolated-rung-3-r3-routing-observe-1")
	if err != nil {
		t.Fatal(err)
	}
	leaf := filepath.Base(root)
	if !strings.Contains(leaf, "isolated-rung-3") {
		t.Fatalf("retained root lost its rung identity: %s", leaf)
	}
	// timestamp + separator + 16-byte label + separator + MkdirTemp suffix.
	// Bounding the leaf, rather than one machine's absolute prefix, preserves
	// the task-worktree path budget on every checkout location.
	if len(leaf) > 44 {
		t.Fatalf("retained root leaf consumes the nested worktree path budget: %s (%d bytes)",
			leaf, len(leaf))
	}
}
