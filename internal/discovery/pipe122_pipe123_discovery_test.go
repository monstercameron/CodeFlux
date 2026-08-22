package discovery

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// --- PIPE-122: discovery replaces the assumed go build/test ./... ---

func TestPIPE122_DiscoversRootModuleMatchingPreviousHardcodedInvocation(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/root\n\ngo 1.26\n")
	writeFile(t, worktree, "main.go", "package main\n\nfunc main() {}\n")
	writeFile(t, worktree, "main_test.go", "package main\n\nimport \"testing\"\n\nfunc TestOne(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if !result.Found || result.ModuleDir != "." || len(result.Tags) != 0 {
		t.Fatalf("result = %#v, want root module with no tags", result)
	}
	argv, err := result.Test.Argv()
	if err != nil {
		t.Fatalf("Argv: %v", err)
	}
	want := []string{"go", "test", "./..."}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("test argv = %v, want %v (the previously hardcoded invocation)", argv, want)
	}
	dir, err := result.Test.Dir(worktree)
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	if filepath.Clean(dir) != filepath.Clean(worktree) {
		t.Fatalf("dir = %q, want worktree root %q", dir, worktree)
	}
}

func TestPIPE122_FallsBackExplicitlyWhenNoGoModuleIsDiscoverable(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "README.md", "# not a go repository\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if result.Found {
		t.Fatalf("result.Found = true, want false for a repository with no go.mod")
	}
	if result.FallbackReason == "" {
		t.Fatal("FallbackReason is empty; a repository with no discoverable command must record why, not fail opaquely")
	}
}

// --- PIPE-123: module not at the worktree root ---

func TestPIPE123_DiscoversModuleNotAtWorktreeRoot(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "README.md", "# monorepo\n")
	writeFile(t, worktree, "server/go.mod", "module example.test/server\n\ngo 1.26\n")
	writeFile(t, worktree, "server/main.go", "package main\n\nfunc main() {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if !result.Found {
		t.Fatalf("result.Found = false, want true: %s", result.FallbackReason)
	}
	if result.ModuleDir != "server" {
		t.Fatalf("ModuleDir = %q, want %q", result.ModuleDir, "server")
	}
	dir, err := result.Build.Dir(worktree)
	if err != nil {
		t.Fatalf("Dir: %v", err)
	}
	wantDir := filepath.Join(worktree, "server")
	if filepath.Clean(dir) != filepath.Clean(wantDir) {
		t.Fatalf("build dir = %q, want %q", dir, wantDir)
	}
}

func TestPIPE123_RootModuleWinsOverNestedGoMod(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/root\n\ngo 1.26\n")
	writeFile(t, worktree, "tools/go.mod", "module example.test/tools\n\ngo 1.26\n")

	moduleDir, found, err := FindModuleDir(worktree)
	if err != nil {
		t.Fatalf("FindModuleDir: %v", err)
	}
	if !found || moduleDir != "." {
		t.Fatalf("moduleDir = %q found=%v, want root module to win", moduleDir, found)
	}
}

// --- PIPE-123: suite needs build tags ---

func TestPIPE123_DiscoversRequiredBuildTagsWhenEverySuiteFileIsGated(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/tagged\n\ngo 1.26\n")
	writeFile(t, worktree, "lib.go", "package lib\n\nfunc Add(a, b int) int { return a + b }\n")
	writeFile(t, worktree, "lib_test.go",
		"//go:build integration\n\npackage lib\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if !result.Found {
		t.Fatalf("result.Found = false: %s", result.FallbackReason)
	}
	if !reflect.DeepEqual(result.Tags, []string{"integration"}) {
		t.Fatalf("Tags = %v, want [integration]", result.Tags)
	}
	argv, err := result.Test.Argv()
	if err != nil {
		t.Fatalf("Argv: %v", err)
	}
	want := []string{"go", "test", "-tags", "integration", "./..."}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("test argv = %v, want %v", argv, want)
	}
}

func TestPIPE123_DoesNotRequireTagsWhenAnyTestFileIsUnconstrained(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/mixed\n\ngo 1.26\n")
	writeFile(t, worktree, "lib.go", "package lib\n\nfunc Add(a, b int) int { return a + b }\n")
	writeFile(t, worktree, "lib_test.go", "package lib\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) {}\n")
	writeFile(t, worktree, "extra_test.go",
		"//go:build integration\n\npackage lib\n\nimport \"testing\"\n\nfunc TestExtra(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if len(result.Tags) != 0 {
		t.Fatalf("Tags = %v, want none: at least one test file already builds untagged", result.Tags)
	}
}

func TestPIPE123_LegacyPlusBuildLineIsHonoredWhenNoGoBuildLinePresent(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/legacy\n\ngo 1.26\n")
	writeFile(t, worktree, "lib.go", "package lib\n")
	writeFile(t, worktree, "lib_test.go",
		"// +build integration\n\npackage lib\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if !reflect.DeepEqual(result.Tags, []string{"integration"}) {
		t.Fatalf("Tags = %v, want [integration] from the legacy +build line", result.Tags)
	}
}

func TestPIPE123_PlatformTagsAreNeverTreatedAsProjectDefinedTags(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/platform\n\ngo 1.26\n")
	writeFile(t, worktree, "lib_linux_test.go",
		"//go:build linux\n\npackage lib\n\nimport \"testing\"\n\nfunc TestLinux(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands: %v", err)
	}
	if len(result.Tags) != 0 {
		t.Fatalf("Tags = %v, want none: a GOOS constraint is not a project-defined build tag", result.Tags)
	}
}

func TestPIPE123_InvalidBuildConstraintSyntaxFallsBackRatherThanFailingOpaquely(t *testing.T) {
	t.Parallel()
	worktree := t.TempDir()
	writeFile(t, worktree, "go.mod", "module example.test/invalidtag\n\ngo 1.26\n")
	writeFile(t, worktree, "lib_test.go",
		"//go:build ((unterminated\n\npackage lib\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) {}\n")

	result, err := DiscoverGoCommands(worktree)
	if err != nil {
		t.Fatalf("DiscoverGoCommands returned an error instead of an explicit fallback: %v", err)
	}
	if !result.Found {
		t.Fatal("result.Found = false, want true: the module itself was located fine")
	}
	if result.FallbackReason == "" {
		t.Fatal("FallbackReason is empty; a refused build-tag candidate must be recorded, not silently dropped")
	}
}

// --- Adversarial: a discovered/candidate Command is refused, not executed ---

func TestPIPE122_AdversarialCommandsAreRefusedWithATypedError(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		command Command
		reason  RefusalReason
	}{
		{
			name:    "shell metacharacter in module dir",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: "pkg; rm -rf /"},
			reason:  ReasonShellMetacharacter,
		},
		{
			name:    "absolute posix path",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: "/etc/passwd"},
			reason:  ReasonAbsoluteModulePath,
		},
		{
			name:    "absolute windows drive path",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: `C:\Windows\System32`},
			reason:  ReasonAbsoluteModulePath,
		},
		{
			name:    "path escapes the worktree",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: "../../outside"},
			reason:  ReasonPathEscapesWorktree,
		},
		{
			name:    "extra flag smuggled in as a build tag",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: ".", Tags: []string{"-run=Malicious"}},
			reason:  ReasonDisallowedFlag,
		},
		{
			name:    "different binary",
			command: Command{Tool: "bash", Verb: VerbTest, ModuleDir: "."},
			reason:  ReasonDisallowedBinary,
		},
		{
			name:    "environment variable expansion in module dir (posix)",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: "$HOME/pkg"},
			reason:  ReasonEnvironmentExpansion,
		},
		{
			name:    "environment variable expansion in module dir (windows)",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: `%APPDATA%\pkg`},
			reason:  ReasonEnvironmentExpansion,
		},
		{
			name:    "environment variable expansion in a build tag",
			command: Command{Tool: "go", Verb: VerbTest, ModuleDir: ".", Tags: []string{"${TAG}"}},
			reason:  ReasonEnvironmentExpansion,
		},
		{
			name:    "disallowed verb",
			command: Command{Tool: "go", Verb: Verb("vet"), ModuleDir: "."},
			reason:  ReasonDisallowedVerb,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			err := testCase.command.Validate()
			if err == nil {
				t.Fatal("Validate() = nil, want a refusal")
			}
			if !errors.Is(err, ErrRefusedCommand) {
				t.Fatalf("errors.Is(err, ErrRefusedCommand) = false for %v", err)
			}
			var refused *RefusedCommandError
			if !errors.As(err, &refused) {
				t.Fatalf("error is not a *RefusedCommandError: %v", err)
			}
			if refused.Reason != testCase.reason {
				t.Fatalf("Reason = %q, want %q", refused.Reason, testCase.reason)
			}
			if _, err := testCase.command.Argv(); err == nil {
				t.Fatal("Argv() succeeded for a refused command")
			}
			if _, err := testCase.command.Dir(t.TempDir()); err == nil {
				t.Fatal("Dir() succeeded for a refused command")
			}
		})
	}
}

func TestPIPE122_ValidCommandIsAccepted(t *testing.T) {
	t.Parallel()
	command := Command{Tool: "go", Verb: VerbBuild, ModuleDir: ".", Tags: []string{"integration", "slow"}}
	if err := command.Validate(); err != nil {
		t.Fatalf("Validate: %v", err)
	}
	argv, err := command.Argv()
	if err != nil {
		t.Fatalf("Argv: %v", err)
	}
	want := []string{"go", "build", "-tags", "integration,slow", "./..."}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv = %v, want %v", argv, want)
	}
}

func TestPIPE122_ArgvSortsAndDeduplicatesTags(t *testing.T) {
	t.Parallel()
	command := Command{Tool: "go", Verb: VerbTest, ModuleDir: ".", Tags: []string{"slow", "integration", "slow"}}
	argv, err := command.Argv()
	if err != nil {
		t.Fatalf("Argv: %v", err)
	}
	want := []string{"go", "test", "-tags", "integration,slow", "./..."}
	if !reflect.DeepEqual(argv, want) {
		t.Fatalf("argv = %v, want %v", argv, want)
	}
}

func writeFile(t *testing.T, root, relativePath, contents string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(relativePath))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(full, []byte(contents), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
}
