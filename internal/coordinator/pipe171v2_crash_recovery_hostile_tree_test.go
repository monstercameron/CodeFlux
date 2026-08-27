package coordinator

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// PIPE-171-V2 adversarial pass over PIPE-151co/PIPE-163i discovery.
//
// Discovery decides two things that a produced run's whole crash-recovery
// verdict rests on: which package-main directories are THIS RUN's work, and
// which of those carry the durable-effect-log protocol. Both answers come
// from convention rather than from a declaration — a git-status scoping at
// DIRECTORY granularity and a substring scan of file bytes — so the shapes
// that decide them wrongly are the ones worth pinning explicitly.

// pipe171v2Discover runs discovery the way checkCrashRecovery does, with the
// worktree doubling as the module root.
func pipe171v2Discover(t *testing.T, files map[string]string) (protocol, mains []string, worktree string) {
	t.Helper()
	worktree = writeWorktree(t, files)
	moduleRoot, err := moduleRootIn(worktree)
	if err != nil {
		t.Fatalf("locate module root: %v", err)
	}
	protocol, mains, err = discoverCrashRecoveryEntrypoints(worktree, moduleRoot)
	if err != nil {
		t.Fatalf("discover entry points: %v", err)
	}
	return protocol, mains, worktree
}

// TestPIPE171V2MarkersAreUnionedAcrossOneDirectorysFiles pins the semantics
// of a package main split across files: the markers are collected per
// directory, not per file, so a package carrying `state-dir` in one file and
// `effects.log` in another qualifies even though neither file carries both.
// That is the right reading — the protocol is a property of the program, not
// of one source file — but it is a decision nothing else states.
func TestPIPE171V2MarkersAreUnionedAcrossOneDirectorysFiles(t *testing.T) {
	protocol, mains, _ := pipe171v2Discover(t, map[string]string{
		"cmd/split/main.go": "package main\n\n" +
			"// launched with a state-dir flag\n" +
			"func main() { run() }\n",
		"cmd/split/effects.go": "package main\n\n" +
			"// appends to effects.log\n" +
			"func run() {}\n",
	})
	if !slices.Contains(mains, "./cmd/split") {
		t.Fatalf("the package main was not inventoried: %v", mains)
	}
	if !slices.Contains(protocol, "./cmd/split") {
		t.Fatalf("markers split across two files of one package did not qualify: %v", protocol)
	}
}

// TestPIPE171V2MarkersInsideCommentsAndStringsQualify pins the limitation the
// stage's own population row declares as not-derived: applicability is a
// substring scan of file bytes, so a program that only MENTIONS the markers
// in a comment or an unrelated string literal is driven as though it followed
// the protocol. The trial then fails or times out on a program that never
// claimed to recover. Pinned rather than endorsed.
func TestPIPE171V2MarkersInsideCommentsAndStringsQualify(t *testing.T) {
	protocol, _, _ := pipe171v2Discover(t, map[string]string{
		"cmd/mentions/main.go": "package main\n\n" +
			"import \"fmt\"\n\n" +
			"// This program does not implement a state-dir flag.\n" +
			"const unrelated = \"we deliberately do not write effects.log\"\n\n" +
			"func main() { fmt.Println(unrelated) }\n",
	})
	if !slices.Contains(protocol, "./cmd/mentions") {
		t.Fatalf("the substring convention changed; discovery no longer counts "+
			"markers in comments and strings, so this pin is stale: %v", protocol)
	}
}

// TestPIPE171V2NestedModuleAtAProducedDirectoryIsInvisible covers the module
// boundary landing exactly on a produced entry point. The walk refuses to
// descend into any directory carrying its own go.mod, so the entry point is
// absent from BOTH the protocol list and the package-main inventory — the
// skip then says "no package-main entry point at all" rather than naming what
// it found and could not drive. Refusing to drive it is right: `go build
// ./cmd/nested` from the outer module root would not resolve it. Its absence
// from the inventory is the part a reader of the skip cannot see.
func TestPIPE171V2NestedModuleAtAProducedDirectoryIsInvisible(t *testing.T) {
	protocol, mains, _ := pipe171v2Discover(t, map[string]string{
		"cmd/nested/go.mod":  "module codeflux.test/nested\n\ngo 1.26.0\n",
		"cmd/nested/main.go": crashRecoveryFixtureSource,
	})
	if slices.Contains(protocol, "./cmd/nested") {
		t.Fatalf("an entry point inside a nested module was selected for a trial: %v", protocol)
	}
	if slices.Contains(mains, "./cmd/nested") {
		t.Fatalf("a nested module's main is now inventoried; the skip message "+
			"can name it and this pin is stale: %v", mains)
	}
}

// TestPIPE171V2ProducedScopingIsDirectoryGranular is the one that matters for
// PIPE-163i's own stated purpose. The produced set is keyed by DIRECTORY, and
// the marker scan reads every main file in a qualifying directory — including
// files this run did not write. So one produced Go file beside a pre-existing
// scaffold main is enough to have the scaffold driven and reported as this
// run's work, which is the confusion PIPE-163i set out to remove.
func TestPIPE171V2ProducedScopingIsDirectoryGranular(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/scaffold/main.go": crashRecoveryFixtureSource,
	})
	// Commit the scaffold so git no longer reports it as produced.
	pipe171v2CommitAll(t, worktree)

	protocol, mains, err := pipe171v2DiscoverIn(t, worktree)
	if err != nil {
		t.Fatal(err)
	}
	if len(protocol) != 0 || len(mains) != 0 {
		t.Fatalf("a committed scaffold main is not this run's work: protocol=%v mains=%v",
			protocol, mains)
	}

	// This run now writes one unrelated, non-main Go file into that same
	// directory. Nothing about the scaffold changed.
	helper := filepath.Join(worktree, "cmd", "scaffold", "helper.go")
	if err := os.WriteFile(helper,
		[]byte("package main\n\nfunc helper() int { return 7 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	protocol, mains, err = pipe171v2DiscoverIn(t, worktree)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(protocol, "./cmd/scaffold") {
		t.Fatalf("scoping became file-granular; this pin on the directory-granular "+
			"reading is stale: protocol=%v mains=%v", protocol, mains)
	}
}

// TestPIPE171V2AProducedFileDeletedAfterGitSawItStillScopesItsDirectory is
// the deletion race in its observable form. Git reports a staged-then-deleted
// path, producedGoFiles keeps it, and its directory therefore stays in the
// produced set even though the file this run wrote is gone. Whatever else
// lives in that directory is driven as this run's work.
func TestPIPE171V2AProducedFileDeletedAfterGitSawItStillScopesItsDirectory(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"cmd/vanished/main.go": crashRecoveryFixtureSource,
	})
	pipe171v2CommitAll(t, worktree)

	produced := filepath.Join(worktree, "cmd", "vanished", "produced.go")
	if err := os.WriteFile(produced,
		[]byte("package main\n\nfunc produced() int { return 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stage := exec.CommandContext(t.Context(), "git", "add", "cmd/vanished/produced.go")
	stage.Dir = worktree
	if output, err := stage.CombinedOutput(); err != nil {
		t.Fatalf("git add: %v\n%s", err, output)
	}
	if err := os.Remove(produced); err != nil {
		t.Fatal(err)
	}

	protocol, _, err := pipe171v2DiscoverIn(t, worktree)
	if err != nil {
		t.Fatalf("a deleted produced file must not error discovery: %v", err)
	}
	if !slices.Contains(protocol, "./cmd/vanished") {
		t.Fatalf("deleted-produced-file scoping changed; this pin is stale: %v", protocol)
	}
}

// TestPIPE171V2SymlinkedProducedDirectoryIsNotFollowed pins that discovery
// never descends a symlinked directory, so an entry point reachable only
// through one is silently outside the population. Refusing to follow is the
// right security posture; the silence is the part worth knowing about.
func TestPIPE171V2SymlinkedProducedDirectoryIsNotFollowed(t *testing.T) {
	worktree := writeWorktree(t, map[string]string{
		"real/generated/main.go": crashRecoveryFixtureSource,
	})
	link := filepath.Join(worktree, "cmd")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(worktree, "real"), link); err != nil {
		t.Skipf("this host does not permit symlink creation: %v", err)
	}

	protocol, _, err := pipe171v2DiscoverIn(t, worktree)
	if err != nil {
		t.Fatalf("a symlinked directory must not error discovery: %v", err)
	}
	for _, entry := range protocol {
		if strings.HasPrefix(entry, "./cmd") {
			t.Fatalf("discovery followed a symlinked directory: %v", protocol)
		}
	}
	if !slices.Contains(protocol, "./real/generated") {
		t.Fatalf("the real directory was lost: %v", protocol)
	}
}

func pipe171v2DiscoverIn(t *testing.T, worktree string) (protocol, mains []string, err error) {
	t.Helper()
	moduleRoot, rootErr := moduleRootIn(worktree)
	if rootErr != nil {
		return nil, nil, rootErr
	}
	return discoverCrashRecoveryEntrypoints(worktree, moduleRoot)
}

func pipe171v2CommitAll(t *testing.T, worktree string) {
	t.Helper()
	for _, arguments := range [][]string{
		{"config", "user.email", "fixture@codeflux.test"},
		{"config", "user.name", "Codeflux Fixture"},
		{"add", "-A"},
		{"commit", "-m", "scaffold"},
	} {
		command := exec.CommandContext(t.Context(), "git", arguments...)
		command.Dir = worktree
		if output, err := command.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", arguments, err, output)
		}
	}
}
