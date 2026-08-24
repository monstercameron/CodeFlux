package coordinator

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// pipe123Fixture writes a plain worktree with exactly the files given,
// unlike testedNamesFixture, which always seeds a root go.mod and never
// exercises "no module here" or "the module lives in a subdirectory."
func pipe123Fixture(t *testing.T, files map[string]string) string {
	t.Helper()
	worktree := t.TempDir()
	for name, content := range files {
		path := filepath.Join(worktree, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return worktree
}

// TestPIPE123_PlatformMatrixBuildsModuleNotAtWorktreeRoot covers PIPE-123.
//
// Before discovery, checkPlatformMatrix always ran `go build`/`go test`
// with Dir set to the worktree root. A worktree whose module lives in a
// subdirectory has no go.mod at that root at all, so the old behavior
// would fail with "go.mod file not found" — a gate failure for a
// repository that builds correctly, just not from the directory the gate
// assumed.
func TestPIPE123_PlatformMatrixBuildsModuleNotAtWorktreeRoot(t *testing.T) {
	worktree := pipe123Fixture(t, map[string]string{
		"README.md":     "# monorepo\n",
		"server/go.mod": "module codeflux.test/server\n\ngo 1.26.0\n",
		"server/main.go": `package main

func Answer() int { return 42 }

func main() {}
`,
		"server/main_test.go": `package main

import "testing"

func TestAnswer(t *testing.T) {
	if Answer() != 42 {
		t.Fatal("no")
	}
}
`,
	})

	outcome := checkPlatformMatrix(context.Background(), worktree, hostPlatform(), directVerificationStageRunner)
	if !outcome.Held {
		t.Fatalf("a module in a subdirectory did not hold: %+v", outcome)
	}
	moduleDir, _ := outcome.Evidence["module_dir"].(string)
	if moduleDir != "server" {
		t.Errorf("evidence module_dir = %q, want %q: %+v", moduleDir, "server", outcome.Evidence)
	}
	ran, _ := outcome.Evidence["ran_suite"].([]string)
	if len(ran) != 1 {
		t.Errorf("the host is not recorded as having run the suite: %+v", outcome.Evidence)
	}
}

// TestPIPE123_PlatformMatrixAppliesDiscoveredBuildTagsRatherThanFailing
// covers PIPE-123's other case: a suite that needs build tags to build
// anything at all.
//
// The fixture below is a real, empirically confirmed gate failure without
// applying its build tag: a module whose only .go file is a _test.go file
// gated behind `//go:build integration` has zero buildable Go files under
// the empty tag set, and `go test ./...` refuses with "no packages to
// test" and a non-zero exit — verified directly against the `go` toolchain
// before this test was written, independently of anything in this
// package. With the tag applied it builds and passes. Before discovery,
// checkPlatformMatrix always ran `go test ./...` untagged, so this exact
// fixture would have been recorded as `broke`, a gate failure for a
// repository that in fact builds and tests correctly once discovery
// supplies the tag its own suite declares it needs.
func TestPIPE123_PlatformMatrixAppliesDiscoveredBuildTagsRatherThanFailing(t *testing.T) {
	worktree := pipe123Fixture(t, map[string]string{
		"go.mod": "module codeflux.test/tagged\n\ngo 1.26.0\n",
		"lib_test.go": `//go:build integration

package tagged

import "testing"

func value() int { return 2 }

func TestValue(t *testing.T) {
	if value() != 2 {
		t.Fatal("no")
	}
}
`,
	})

	outcome := checkPlatformMatrix(context.Background(), worktree, hostPlatform(), directVerificationStageRunner)
	if !outcome.Held {
		t.Fatalf("a suite that needs -tags integration to build anything was not held: %+v", outcome)
	}
	tags, _ := outcome.Evidence["tags"].([]string)
	if len(tags) != 1 || tags[0] != "integration" {
		t.Errorf("evidence tags = %v, want [integration]: %+v", tags, outcome.Evidence)
	}
	ran, _ := outcome.Evidence["ran_suite"].([]string)
	if len(ran) != 1 {
		t.Errorf("the host is not recorded as having run the suite: %+v", outcome.Evidence)
	}
}

// TestPIPE123_PlatformMatrixFallsBackExplicitlyWhenNoModuleIsDiscoverable
// covers the PIPE-122/PIPE-123 fallback requirement: a repository with no
// discoverable Go module records why, as a skip, rather than letting `go
// build`/`go test` fail against an empty worktree root and reporting that
// opaquely as a broken gate.
func TestPIPE123_PlatformMatrixFallsBackExplicitlyWhenNoModuleIsDiscoverable(t *testing.T) {
	worktree := pipe123Fixture(t, map[string]string{
		"README.md": "# not a go repository\n",
	})

	outcome := checkPlatformMatrix(context.Background(), worktree, hostPlatform(), directVerificationStageRunner)
	if outcome.Held {
		t.Fatalf("a repository with no go.mod anywhere held: %+v", outcome)
	}
	if !outcome.Skipped {
		t.Fatalf("a repository with no discoverable module is neither held nor skipped: %+v", outcome)
	}
	reason, _ := outcome.Evidence["fallback_reason"].(string)
	if reason == "" {
		t.Error("fallback_reason is empty; the gate must record why rather than failing opaquely")
	}
}
