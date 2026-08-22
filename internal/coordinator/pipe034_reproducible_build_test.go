package coordinator

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPIPE034_IdenticalInputsProduceIdenticalArtifactHashes proves the
// central claim: building the same declared inputs twice, under the
// controlled flags and from two distinct absolute paths, produces
// byte-identical artifacts.
func TestPIPE034_IdenticalInputsProduceIdenticalArtifactHashes(t *testing.T) {
	root := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nfunc main() {\n\t_ = 1\n}\n",
	})

	outcome := checkReproducibleBuild(t.Context(), root)
	if !outcome.Held {
		t.Fatalf("expected the gate to hold, got Skipped=%v Detail=%q Evidence=%v",
			outcome.Skipped, outcome.Detail, outcome.Evidence)
	}
	artifacts, ok := outcome.Evidence["artifact_sha256"].(map[string]string)
	if !ok || len(artifacts) == 0 {
		t.Fatalf("expected a non-empty artifact_sha256 map, got %v", outcome.Evidence["artifact_sha256"])
	}
	for name, hash := range artifacts {
		if len(hash) != 64 {
			t.Fatalf("artifact %q hash %q is not a 64-character sha256 hex digest", name, hash)
		}
	}
	toolchain, _ := outcome.Evidence["toolchain"].(string)
	if strings.TrimSpace(toolchain) == "" {
		t.Fatal("expected a recorded toolchain identity in the evidence")
	}
	toolchainSHA, _ := outcome.Evidence["toolchain_sha256"].(string)
	if len(toolchainSHA) != 64 {
		t.Fatalf("expected a 64-character toolchain_sha256, got %q", toolchainSHA)
	}
	if mismatched, present := outcome.Evidence["mismatched"]; present {
		t.Fatalf("no artifact should be reported mismatched for identical builds; got %v", mismatched)
	}
}

// TestPIPE034_ChangedSourceByteProducesADifferentHash proves the check
// actually discriminates: the same package, built the same controlled way,
// with a single differing source byte, must not hash the same.
func TestPIPE034_ChangedSourceByteProducesADifferentHash(t *testing.T) {
	original := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nfunc main() {\n\t_ = 1\n}\n",
	})
	changed := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nfunc main() {\n\t_ = 2\n}\n",
	})

	originalOutcome := checkReproducibleBuild(t.Context(), original)
	if !originalOutcome.Held {
		t.Fatalf("original build: expected the gate to hold, got Detail=%q", originalOutcome.Detail)
	}
	changedOutcome := checkReproducibleBuild(t.Context(), changed)
	if !changedOutcome.Held {
		t.Fatalf("changed build: expected the gate to hold, got Detail=%q", changedOutcome.Detail)
	}

	originalArtifacts := originalOutcome.Evidence["artifact_sha256"].(map[string]string)
	changedArtifacts := changedOutcome.Evidence["artifact_sha256"].(map[string]string)
	if len(originalArtifacts) != 1 || len(changedArtifacts) != 1 {
		t.Fatalf("expected exactly one produced artifact per worktree, got %d and %d",
			len(originalArtifacts), len(changedArtifacts))
	}
	var originalHash, changedHash string
	for _, hash := range originalArtifacts {
		originalHash = hash
	}
	for _, hash := range changedArtifacts {
		changedHash = hash
	}
	if originalHash == changedHash {
		t.Fatalf("a changed source byte must not produce the same artifact hash; both hashed %s", originalHash)
	}
}

// TestPIPE034_CgoModuleDeclinesWithAReasonRatherThanPassing is the "cannot
// be made reproducible" case the ticket names explicitly: a module this
// check cannot honestly claim same-platform reproducibility for (here, one
// whose `go list` reports a cgo file) must decline and say why, not pass or
// silently fail.
func TestPIPE034_CgoModuleDeclinesWithAReasonRatherThanPassing(t *testing.T) {
	root := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})

	runner := func(ctx context.Context, dir string, env []string, arguments ...string) (string, error) {
		if len(arguments) > 0 && arguments[0] == "list" {
			return "codeflux.test/workspace \n", nil
		}
		if len(arguments) > 0 && arguments[0] == "env" {
			return "go1.26.5\n", nil
		}
		t.Fatalf("unexpected command beyond cgo detection: %v", arguments)
		return "", nil
	}

	outcome := checkReproducibleBuildWithRunner(t.Context(), root, runner)
	if outcome.Held {
		t.Fatal("a cgo module must not be reported as a held reproducibility claim")
	}
	if !outcome.Skipped {
		t.Fatalf("a cgo module should decline (skip) rather than fail outright, got Detail=%q", outcome.Detail)
	}
	if !strings.Contains(outcome.Detail, "cgo") {
		t.Fatalf("the decline must name cgo as the reason, got Detail=%q", outcome.Detail)
	}
}

// TestPIPE034_BuildFailureReportsTheReasonRatherThanPassing is the other
// "cannot be made reproducible" shape: the controlled build itself fails,
// which must surface as a failed gate naming the failure, never as held.
func TestPIPE034_BuildFailureReportsTheReasonRatherThanPassing(t *testing.T) {
	root := writeWorktree(t, map[string]string{
		"main.go": "package main\n\nfunc main() {}\n",
	})

	runner := func(ctx context.Context, dir string, env []string, arguments ...string) (string, error) {
		switch {
		case len(arguments) > 0 && arguments[0] == "list":
			return "", nil
		case len(arguments) > 0 && arguments[0] == "env":
			return "go1.26.5\n", nil
		case len(arguments) > 0 && arguments[0] == "build":
			return "some compile error\n", fmt.Errorf("exit status 1")
		}
		t.Fatalf("unexpected command: %v", arguments)
		return "", nil
	}

	outcome := checkReproducibleBuildWithRunner(t.Context(), root, runner)
	if outcome.Held {
		t.Fatal("a failed controlled build must not be reported as a held reproducibility claim")
	}
	if outcome.Skipped {
		t.Fatal("a failed controlled build is a real failure, not a decline")
	}
	if !strings.Contains(outcome.Detail, "build failed") && !strings.Contains(outcome.Detail, "compile error") {
		t.Fatalf("the failure detail should name what happened, got Detail=%q", outcome.Detail)
	}
}

// TestPIPE034_RecordedToolchainIdentityChangesWithTheToolchain is the
// specific test the ticket calls for: prove the recorded toolchain identity
// actually moves when the toolchain does, rather than merely asserting that
// it should. A wave-1 packet found exactly this defect in
// computeStageEvaluationBinding's ToolchainSHA256 (agent_stage_correction.go)
// -- a hardcoded constant that could never invalidate anything -- and this
// test is what a hardcoded reproducibleBuildToolchain.ToolchainSHA256 would
// fail.
func TestPIPE034_RecordedToolchainIdentityChangesWithTheToolchain(t *testing.T) {
	root := t.TempDir()

	olderRunner := func(ctx context.Context, dir string, env []string, arguments ...string) (string, error) {
		return "go1.26.4\n", nil
	}
	newerRunner := func(ctx context.Context, dir string, env []string, arguments ...string) (string, error) {
		return "go1.26.5\n", nil
	}
	repeatOlderRunner := func(ctx context.Context, dir string, env []string, arguments ...string) (string, error) {
		return "go1.26.4\n", nil
	}

	older, err := reproducibleBuildToolchainIdentity(t.Context(), olderRunner, root, nil)
	if err != nil {
		t.Fatalf("older toolchain identity: %v", err)
	}
	newer, err := reproducibleBuildToolchainIdentity(t.Context(), newerRunner, root, nil)
	if err != nil {
		t.Fatalf("newer toolchain identity: %v", err)
	}
	repeatOlder, err := reproducibleBuildToolchainIdentity(t.Context(), repeatOlderRunner, root, nil)
	if err != nil {
		t.Fatalf("repeated older toolchain identity: %v", err)
	}

	if older.GoVersion == newer.GoVersion {
		t.Fatal("test setup error: the two fake toolchain versions must differ")
	}
	if older.ToolchainSHA256 == newer.ToolchainSHA256 {
		t.Fatalf("the recorded toolchain identity did not change when the toolchain did: "+
			"go1.26.4 and go1.26.5 both hashed to %s", older.ToolchainSHA256)
	}
	if older.ToolchainSHA256 != repeatOlder.ToolchainSHA256 {
		t.Fatalf("the same reported toolchain version must hash the same way twice; got %s and %s",
			older.ToolchainSHA256, repeatOlder.ToolchainSHA256)
	}
}

// TestPIPE034_ReproducibleBuildIsDeclaredInRefinementGates proves the
// ticket's own explicit requirement: reproducible-build has an entry in
// refinementGates (agent_refinable_test.go), so
// TestEveryStageThatCanFailIsEitherRefinableOrDeclaredReportOnly does not
// flag it as a stage that can fail with no way to say whether a run can be
// sent back for it.
func TestPIPE034_ReproducibleBuildIsDeclaredInRefinementGates(t *testing.T) {
	gate, declared := refinementGates["reproducible-build"]
	if !declared {
		t.Fatal("\"reproducible-build\" has no entry in refinementGates")
	}
	if gate != "" {
		t.Fatalf("reproducible-build is a build result about the artifact itself, not a "+
			"defect in the run's own code a send-back can fix; expected the report-only "+
			"empty gate, got %q", gate)
	}
}

// isolatedModuleCopy real-filesystem sanity: two copies of the same source
// resolve to genuinely distinct absolute paths, which is what makes the
// -trimpath control above meaningful rather than vacuous.
func TestPIPE034_IsolatedModuleCopiesUseDistinctAbsolutePaths(t *testing.T) {
	source := t.TempDir()
	if err := os.WriteFile(filepath.Join(source, "main.go"),
		[]byte("package main\n\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	first, firstCleanup, err := isolatedModuleCopy(source, "pipe034-test-a-")
	if err != nil {
		t.Fatalf("first copy: %v", err)
	}
	defer firstCleanup()
	second, secondCleanup, err := isolatedModuleCopy(source, "pipe034-test-b-")
	if err != nil {
		t.Fatalf("second copy: %v", err)
	}
	defer secondCleanup()

	if first == second {
		t.Fatal("two isolated copies must resolve to distinct absolute paths")
	}
	for _, root := range []string{first, second} {
		content, err := os.ReadFile(filepath.Join(root, "main.go"))
		if err != nil {
			t.Fatalf("read copied main.go under %s: %v", root, err)
		}
		if !strings.Contains(string(content), "func main()") {
			t.Fatalf("copied main.go under %s lost its content: %q", root, content)
		}
	}
}
