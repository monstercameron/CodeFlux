package release

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// AUDIT-030 (reconciling M23-057): completeArtifact, used by every other
// test in this package, sets SHA256: ComputeSHA256([]byte(platform.String()))
// -- the checksum of a platform name such as "windows-arm64", never of any
// built file -- and Signature: "fixture-detached-signature", a literal
// constant no signer ever produced. That is the exact defect the audit
// names: release tests validating synthetic artifacts.
//
// This test computes a checksum the way a release actually must: it builds
// the real `codeflux` executable for this host's own platform under the
// declared ReproducibilityFlags, reads the real bytes the linker produced,
// and hashes those. It then proves the checksum is load-bearing on real
// content, not merely well-formed, by flipping one real byte and checking
// the digest moves.
//
// It deliberately does not duplicate PIPE-034's build-twice-and-compare
// reproducibility proof (that is reused as-is against this repository's own
// binaries by TestAUDIT030_ReleaseBinariesReproduceByteIdentically in
// internal/coordinator); this test's job is narrower: prove M23-057's
// checksum plumbing runs on genuine bytes.
func TestAUDIT030_ChecksumIsComputedFromRealBuiltBytes(t *testing.T) {
	host := Platform{OS: runtime.GOOS, Arch: runtime.GOARCH}
	if !host.Supported() {
		t.Skipf("this host's platform %s is not a declared release target; "+
			"nothing to build a real artifact for here", host)
	}

	root := moduleRootForAudit030(t)
	outputPath := filepath.Join(t.TempDir(), host.ExecutableName())

	arguments := []string{"build"}
	arguments = append(arguments, ReproducibilityFlags()...)
	arguments = append(arguments, "-o", outputPath, "./cmd/codeflux")

	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	command := exec.CommandContext(ctx, "go", arguments...)
	command.Dir = root
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("build the real codeflux executable: %v\n%s", err, output)
	}

	content, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read the built executable: %v", err)
	}
	if len(content) == 0 {
		t.Fatal("the build reported success but produced an empty file")
	}

	hash := ComputeSHA256(content)
	if err := validateSHA256(hash); err != nil {
		t.Fatalf("checksum of a real built file did not validate: %v", err)
	}

	artifact := Artifact{
		Name:      host.ExecutableName(),
		Platform:  host,
		SizeBytes: int64(len(content)),
		SHA256:    hash,
	}
	manifest := Manifest{
		Version:   "audit030-real-checksum",
		Commit:    "n/a-checksum-only",
		Artifacts: []Artifact{artifact},
	}
	rendered := manifest.ChecksumFile()
	if !strings.Contains(rendered, hash) {
		t.Fatalf("rendered checksum file does not contain the real digest %q: %q", hash, rendered)
	}
	if !strings.Contains(rendered, artifact.Name) {
		t.Fatalf("rendered checksum file does not name the artifact %q: %q", artifact.Name, rendered)
	}
	t.Logf("real sha256sum-format line for the built binary: %s", strings.TrimSpace(rendered))

	// PROVE DISCRIMINATION: the checksum must be load-bearing on the real
	// bytes, not a formatted constant. Flip one real byte and confirm the
	// digest changes; a fixture like "fixture-detached-signature" could
	// never fail this because it was never derived from content at all.
	corrupted := append([]byte(nil), content...)
	corrupted[0] ^= 0xFF
	if corruptedHash := ComputeSHA256(corrupted); corruptedHash == hash {
		t.Fatal("corrupting one real byte of the built executable did not change its checksum")
	}
}

// moduleRootForAudit030 finds this repository's module root the same way
// the `go` toolchain itself would.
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
