package main

import (
	"encoding/json"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestREPO035_BrowserVetTargetsCoverWasmOnlySourceAndNoTests states what the
// browser vet pass is for. It must reach source the host pass cannot see, and
// it must not reach the test files whose imports are why a naive
// GOOS=js GOARCH=wasm pass over ./web/... does not compile at all.
//
// The first half is the discrimination that matters: a pass listing only files
// the host already vets would satisfy every other assertion here while adding
// nothing, which is exactly the gap REPO-035 exists to close.
func TestREPO035_BrowserVetTargetsCoverWasmOnlySourceAndNoTests(t *testing.T) {
	root := repositoryRootForCommandGraph(t)

	targets, err := browserVetTargets(t.Context(), root)
	if err != nil {
		t.Fatalf("enumerate browser vet targets: %v", err)
	}
	if len(targets) == 0 {
		t.Fatal("no browser packages are vetted under the wasm target")
	}

	wasmFiles := make(map[string]struct{})
	for _, files := range targets {
		if len(files) == 0 {
			t.Fatal("a browser package was listed with no files, which vets nothing")
		}
		for _, file := range files {
			if !filepath.IsAbs(file) {
				t.Fatalf("file %q is not absolute; go vet resolves it against its own directory", file)
			}
			if strings.HasSuffix(file, "_test.go") {
				t.Fatalf("test file %q reached the wasm pass; those are why it cannot load packages", file)
			}
			wasmFiles[strings.ToLower(file)] = struct{}{}
		}
	}

	hostFiles := hostVisibleBrowserFiles(t, root)
	var wasmOnly []string
	for file := range wasmFiles {
		if _, visible := hostFiles[file]; !visible {
			wasmOnly = append(wasmOnly, file)
		}
	}
	if len(wasmOnly) == 0 {
		t.Fatal("every file in the wasm pass is already visible to the host pass; " +
			"this adds no coverage and REPO-035's gap is not closed")
	}
	t.Logf("wasm pass covers %d files the host pass cannot see", len(wasmOnly))
}

// TestREPO035_BrowserPackagesVetCleanUnderTheWasmTarget runs the pass itself.
// The enumeration test above proves the right files are named; this proves
// naming them actually works -- go vet accepts a file list as one package, and
// the wasm-only source it reaches is clean today.
func TestREPO035_BrowserPackagesVetCleanUnderTheWasmTarget(t *testing.T) {
	if testing.Short() {
		t.Skip("the wasm vet pass type-checks every browser package")
	}
	root := repositoryRootForCommandGraph(t)
	if code := runGoVetPerBuildTargetBrowserOnly(t, root); code != exitSuccess {
		t.Fatalf("browser vet pass exit = %d, want %d", code, exitSuccess)
	}
}

// runGoVetPerBuildTargetBrowserOnly runs the wasm half of the vet gate without
// the host half, which `lint` and the ordinary `go vet ./...` already cover and
// which would otherwise dominate this test's runtime.
func runGoVetPerBuildTargetBrowserOnly(t *testing.T, root string) int {
	t.Helper()
	targets, err := browserVetTargets(t.Context(), root)
	if err != nil {
		t.Fatalf("enumerate browser vet targets: %v", err)
	}
	for _, files := range targets {
		code := runCommandInWithEnvironment(
			t.Context(), root, io.Discard, io.Discard,
			[]string{"GOOS=js", "GOARCH=wasm"},
			"go", append([]string{"vet"}, files...)...,
		)
		if code != exitSuccess {
			// Re-run the failing package with its output attached, so the
			// failure names the finding rather than only the exit code.
			var report strings.Builder
			_ = runCommandInWithEnvironment(
				t.Context(), root, &report, &report,
				[]string{"GOOS=js", "GOARCH=wasm"},
				"go", append([]string{"vet"}, files...)...,
			)
			t.Errorf("vet %s: %s", filepath.Dir(files[0]), report.String())
			return code
		}
	}
	return exitSuccess
}

// hostVisibleBrowserFiles lists the browser files the host build target
// compiles, which is what the pre-existing `go vet ./...` pass covers.
func hostVisibleBrowserFiles(t *testing.T, root string) map[string]struct{} {
	t.Helper()
	command := exec.CommandContext(t.Context(), "go", "list", "-json", browserPackagePattern)
	command.Dir = root
	output, err := command.Output()
	if err != nil {
		t.Fatalf("list browser packages for the host target: %v", err)
	}
	files := make(map[string]struct{})
	decoder := json.NewDecoder(strings.NewReader(string(output)))
	for {
		var described struct {
			Dir     string
			GoFiles []string
		}
		if err := decoder.Decode(&described); err != nil {
			if err == io.EOF {
				break
			}
			t.Fatalf("decode go list output: %v", err)
		}
		for _, name := range described.GoFiles {
			files[strings.ToLower(filepath.Join(described.Dir, name))] = struct{}{}
		}
	}
	return files
}
