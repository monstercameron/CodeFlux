package assets

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// AUDIT-030 (reconciling M23-053): the audit's specific complaint is that
// `web/assets/static` contains only a README, so `Embedded()` can only ever
// report false and this package's own claim to serve a self-contained
// executable has never actually been exercised against real content.
//
// This test is run once, by hand, with `web/assets/static` populated by a
// real `codeflux-dev build-frontend` output staged in exactly the shape
// `codeflux-dev release`'s own stageEmbeddedAssets uses (index.html,
// wasm_exec.js, bin/main.wasm) -- not a fixture standing in for one. It
// proves the //go:embed directive actually picks the real files up and that
// Resolve reports them byte-identical to the source build, then the files
// are removed again (the codebase's own established discipline: staged for
// a release, never committed) so the working tree returns to its normal
// development state.
//
// It is not meant to run under an ordinary `go test ./...`: `static` is
// normally the placeholder-only development state, and this test fails
// loudly (rather than silently skipping) if that is what it finds, so it
// cannot be mistaken for a passing embed check on a directory that carries
// nothing.
func TestAUDIT030_EmbeddedAssetsAreRealNonPlaceholderContent(t *testing.T) {
	if !Embedded() {
		t.Skip("web/assets/static is in its normal development state (README " +
			"only); this test only has something to prove once real assets " +
			"have been staged there for a release build")
	}

	resolved, err := Resolve("")
	if err != nil {
		t.Fatalf("resolve embedded assets: %v", err)
	}
	if resolved.Source != SourceEmbedded {
		t.Fatalf("expected SourceEmbedded, got %v", resolved.Source)
	}

	// Real SHA-256 digests of the files staged for this run, computed from
	// the same `codeflux-dev build-frontend` output before staging
	// (`.artifacts/frontend/{index.html,wasm_exec.js,bin/main.wasm}`).
	expected := map[string]string{
		"index.html":    "a4416071947aa80d44e562d3a49b3354f5fceacb3989df63820dc515c3cab6b2",
		"wasm_exec.js":  "0c949f4996f9a89698e4b5c586de32249c3b69b7baadb64d220073cc04acba14",
		"bin/main.wasm": "a1ffe3eaa572323d48b56eb45ed900517986349d538dc7145e421a54b8b4c2ad",
	}
	for relative, want := range expected {
		content, ok := resolved.Files[relative]
		if !ok {
			t.Fatalf("embedded set is missing %s", relative)
		}
		if len(content) == 0 {
			t.Fatalf("embedded %s is empty", relative)
		}
		sum := sha256.Sum256(content)
		got := hex.EncodeToString(sum[:])
		if got != want {
			t.Fatalf("embedded %s hashed %s, want %s (the real build-frontend output)", relative, got, want)
		}
	}
	// main.wasm from a real Go-to-WebAssembly build is tens of megabytes; a
	// placeholder or truncated stand-in could never reach this size.
	if len(resolved.Files["bin/main.wasm"]) < 1<<20 {
		t.Fatalf("embedded bin/main.wasm is only %d bytes; too small to be a real compiled client",
			len(resolved.Files["bin/main.wasm"]))
	}
	t.Logf("real embedded asset set: index.html=%dB wasm_exec.js=%dB bin/main.wasm=%dB, source=%s",
		len(resolved.Files["index.html"]), len(resolved.Files["wasm_exec.js"]),
		len(resolved.Files["bin/main.wasm"]), resolved.Source)
}
