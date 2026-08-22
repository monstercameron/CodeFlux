package coordinator

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// AUDIT-030 (reconciling M23-052 REVIEW BLOCKER RELEASE): internal/release's
// own tests (internal/release/release_test.go, completeArtifact) validate a
// SYNTHETIC artifact -- SHA256: ComputeSHA256([]byte(platform.String())) is
// the checksum of a platform NAME, not of any built file, and
// Signature: "fixture-detached-signature" is a literal constant, never
// produced or checked by any signer. That is precisely the defect the audit
// names: "current release tests validate synthetic artifacts."
//
// This test does not add a second reproducibility checker. It reuses
// checkReproducibleBuild (pipe034_reproducible_build.go, stage 56) exactly
// as PIPE-034 built it, pointed at this repository's own module root instead
// of a small synthetic fixture, so the artifacts it hashes are the actual
// `codeflux` and `codeflux-worker` executables this repository ships --
// built twice, from two distinct absolute paths, under -trimpath and
// -buildvcs=false, and compared byte-for-byte.
//
// It is gated behind CODEFLUX_RUN_RELEASE_REPRODUCIBILITY=1 rather than
// running under a bare `go test ./...`: checkReproducibleBuild copies the
// whole module tree into two isolated temporary directories and builds each
// twice, which is real work appropriate to a release verification and not to
// an ordinary unit test run.
func TestAUDIT030_ReleaseBinariesReproduceByteIdentically(t *testing.T) {
	if os.Getenv("CODEFLUX_RUN_RELEASE_REPRODUCIBILITY") == "" {
		t.Skip("set CODEFLUX_RUN_RELEASE_REPRODUCIBILITY=1 to run the real " +
			"two-build reproducibility check against this module's own " +
			"release binaries (copies the module tree twice and builds it " +
			"twice; not run by default)")
	}

	root := moduleRootForAudit030(t)

	outcome := checkReproducibleBuild(t.Context(), root)
	if outcome.Skipped {
		t.Fatalf("the reproducibility check declined rather than running: %s", outcome.Detail)
	}
	if !outcome.Held {
		t.Fatalf("this repository's own release binaries did not build "+
			"reproducibly: %s\nevidence: %v", outcome.Detail, outcome.Evidence)
	}

	artifacts, ok := outcome.Evidence["artifact_sha256"].(map[string]string)
	if !ok || len(artifacts) == 0 {
		t.Fatalf("expected a non-empty artifact_sha256 map, got %v", outcome.Evidence["artifact_sha256"])
	}

	// The two binaries M23-052 requires a release to carry. On a
	// non-Windows host these would be built without the .exe suffix, but
	// this repository's own AGENTS.md declares the target platform as
	// Windows ARM64, and go.exe's own -o directory naming follows GOOS, so
	// this check follows suit rather than hard-coding a POSIX name it would
	// never see on the box that actually runs it.
	suffix := ""
	if strings.Contains(strings.ToLower(outcome.Evidence["platform_scope"].(string)), "windows") {
		suffix = ".exe"
	}
	for _, base := range []string{"codeflux", "codeflux-worker"} {
		name := base + suffix
		hash, present := artifacts[name]
		if !present {
			t.Fatalf("release binary %q was not among the produced, hashed "+
				"artifacts: %v", name, artifacts)
		}
		if len(hash) != 64 {
			t.Fatalf("release binary %q hash %q is not a 64-character sha256 hex digest", name, hash)
		}
		t.Logf("real reproducible sha256 for %s: %s", name, hash)
	}

	if mismatched, present := outcome.Evidence["mismatched"]; present {
		t.Fatalf("no release artifact should be reported mismatched for a "+
			"reproducible build; got %v", mismatched)
	}
}

// moduleRootForAudit030 finds this repository's module root the same way the
// `go` toolchain itself would, rather than assuming a fixed number of `..`
// segments above the test's own package directory.
func moduleRootForAudit030(t *testing.T) string {
	t.Helper()
	output, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}").Output()
	if err != nil {
		t.Fatalf("locate this module's root via `go list -m`: %v", err)
	}
	root := strings.TrimSpace(string(output))
	if root == "" {
		t.Fatal("`go list -m -f {{.Dir}}` reported an empty module root")
	}
	return root
}
