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
	// The budget comes from the allocator's own parts -- stamp, separator,
	// label bound, separator, MkdirTemp suffix -- rather than from a number
	// copied here. A copied 44 was correct only while the label bound was
	// sixteen bytes; raising it to twenty, so a three-digit rung kept its
	// number, pushed the leaf to 48 and made this test fail on every run
	// without anything about the path budget having changed. Deriving it means
	// the next move of that bound is visible here as an arithmetic change, not
	// as a mystery red.
	//
	// MkdirTemp's suffix is the widest part and the one Go does not bound: it
	// formats a uint32 in decimal, so it is one to ten digits and varies per
	// call. Twenty successive allocations measured on 2026-08-27 returned
	// suffixes of eight, nine, and ten digits, which is why the budget carries
	// the ten-digit ceiling rather than a measured average.
	if len(leaf) > retainedLadderRootLeafBudget {
		t.Fatalf("retained root leaf consumes the nested worktree path budget: %s (%d bytes, budget %d)",
			leaf, len(leaf), retainedLadderRootLeafBudget)
	}
	// The leaf must actually be built from those parts. A length check alone
	// would keep passing if the stamp or the separators quietly disappeared.
	stamp, rest, split := strings.Cut(leaf, "-")
	if !split || len(stamp) != len(retainedLadderRootStampLayout) {
		t.Fatalf("retained root leaf lost its allocation stamp: %s", leaf)
	}
	suffix := rest[strings.LastIndex(rest, "-")+1:]
	if suffix == "" || len(suffix) > maximumMkdirTempSuffixBytes ||
		strings.Trim(suffix, "0123456789") != "" {
		t.Fatalf("retained root leaf lost its uniqueness suffix: %s (suffix %q)",
			leaf, suffix)
	}
}
