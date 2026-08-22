package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

const apiSurfaceFileA = `package a

func Foo() int { return 1 }
`

const apiSurfaceFileB = `package b

import "example.com/a"

func useFoo() int {
	return a.Foo()
}
`

const apiSurfaceFileARenamed = `package a

func FooRenamed() int { return 1 }
`

const apiSurfaceFileBUsingRenamed = `package b

import "example.com/a"

func useFoo() int {
	return a.FooRenamed()
}
`

func apiSurfaceUsedPair() []pipeline.APISurfaceFile {
	return []pipeline.APISurfaceFile{
		{Package: "example.com/a", Path: "a.go", Content: apiSurfaceFileA},
		{Package: "example.com/b", Path: "b.go", Content: apiSurfaceFileB},
	}
}

// TestPIPE040_CheckAPISurfaceMapsOutcomes proves checkAPISurface maps
// pipeline.ComputeUnusedExports and pipeline.JudgeAPISurfaceUnbroken's own
// outcomes onto stageOutcome correctly, including the case its required
// input -- a captured produced tree -- has not been supplied, which must
// report skipped, never held.
func TestPIPE040_CheckAPISurfaceMapsOutcomes(t *testing.T) {
	t.Run("not declared reports skipped, not held", func(t *testing.T) {
		outcome := checkAPISurface(apiSurfaceInput{}, false)
		if !outcome.Skipped || outcome.Held {
			t.Fatalf("checkAPISurface(zero, declared=false) = %+v, want Skipped true, Held false", outcome)
		}
		if !strings.Contains(outcome.Detail, "has not been captured") {
			t.Fatalf("skip detail %q does not name the missing input", outcome.Detail)
		}
	})

	t.Run("declared, used and unbroken holds", func(t *testing.T) {
		files := apiSurfaceUsedPair()
		input := apiSurfaceInput{Base: files, Candidate: files, Scope: pipeline.APISurfaceScopeExistingCode}
		outcome := checkAPISurface(input, true)
		if outcome.Skipped || !outcome.Held {
			t.Fatalf("checkAPISurface(used+unbroken, declared=true) = %+v, want Held true", outcome)
		}
	})

	t.Run("declared, exported but unused breaks", func(t *testing.T) {
		candidate := []pipeline.APISurfaceFile{{Package: "example.com/a", Path: "a.go", Content: apiSurfaceFileA}}
		input := apiSurfaceInput{Base: candidate, Candidate: candidate, Scope: pipeline.APISurfaceScopeExistingCode}
		outcome := checkAPISurface(input, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkAPISurface(unused, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})

	t.Run("declared, removed export breaks compatibility", func(t *testing.T) {
		base := apiSurfaceUsedPair()
		candidate := []pipeline.APISurfaceFile{
			{Package: "example.com/a", Path: "a.go", Content: apiSurfaceFileARenamed},
			{Package: "example.com/b", Path: "b.go", Content: apiSurfaceFileBUsingRenamed},
		}
		input := apiSurfaceInput{Base: base, Candidate: candidate, Scope: pipeline.APISurfaceScopeExistingCode}
		outcome := checkAPISurface(input, true)
		if outcome.Held || outcome.Skipped {
			t.Fatalf("checkAPISurface(removed export, declared=true) = %+v, want Held false, Skipped false", outcome)
		}
	})
}
