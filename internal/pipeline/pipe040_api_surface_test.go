package pipeline

import (
	"errors"
	"testing"
)

// TestPIPE040_StageSitsAt63 asserts against the real Flow/Requires table, not
// a literal, per the fan-out coordination note that 19 concurrent lanes are
// adding sibling stages at the same time.
func TestPIPE040_StageSitsAt63(t *testing.T) {
	if StageAPISurface != 63 {
		t.Fatalf("StageAPISurface = %d, want 63", StageAPISurface)
	}
	stage, ok := StageByNumber(63)
	if !ok {
		t.Fatal("no stage recorded at number 63")
	}
	if stage.Name != "api-surface" {
		t.Fatalf("stage 63 is named %q, want %q", stage.Name, "api-surface")
	}
}

func TestPIPE040_DeclaredInCheckIndexes(t *testing.T) {
	if _, ok := CheckFor(StageAPISurface); !ok {
		t.Error("StageAPISurface has no entry in Checks")
	}
	if _, ok := CaptureClassFor(StageAPISurface); !ok {
		t.Error("StageAPISurface has no entry in CaptureIndex")
	}
	if _, ok := RequirementFor(StageAPISurface); !ok {
		t.Error("StageAPISurface has no entry in Requirements")
	}
	if phase, ok := PhaseOf(StageAPISurface); !ok || phase != PhaseVerification {
		t.Errorf("PhaseOf(StageAPISurface) = %q, %v; want %q, true", phase, ok, PhaseVerification)
	}
}

func TestPIPE040_UnusedExportIsReported(t *testing.T) {
	files := []APISurfaceFile{
		{Package: "example.com/a", Path: "a/a.go", Content: `package a

// Foo is never referenced from anywhere outside this package.
func Foo() int { return 1 }
`},
	}
	result, err := ComputeUnusedExports(files)
	if err != nil {
		t.Fatalf("ComputeUnusedExports: %v", err)
	}
	if !containsSymbol(result.Unused, "example.com/a", "Foo") {
		t.Errorf("expected Foo to be reported unused, got %+v", result)
	}
	if containsSymbol(result.TestOnly, "example.com/a", "Foo") ||
		containsSymbol(result.InterfaceRequired, "example.com/a", "Foo") {
		t.Errorf("Foo should be classified only as Unused, got %+v", result)
	}
}

func TestPIPE040_CrossPackageUsedExportIsNotReported(t *testing.T) {
	files := []APISurfaceFile{
		{Package: "example.com/a", Path: "a/a.go", Content: `package a

func Bar() int { return 2 }
`},
		{Package: "example.com/b", Path: "b/b.go", Content: `package b

import "example.com/a"

func UseBar() int { return a.Bar() }
`},
	}
	result, err := ComputeUnusedExports(files)
	if err != nil {
		t.Fatalf("ComputeUnusedExports: %v", err)
	}
	if containsSymbol(result.Unused, "example.com/a", "Bar") {
		t.Errorf("Bar is used cross-package and must not be reported unused, got %+v", result.Unused)
	}
	if containsSymbol(result.TestOnly, "example.com/a", "Bar") {
		t.Errorf("Bar has a non-test cross-package caller and must not be TestOnly, got %+v", result.TestOnly)
	}
}

func TestPIPE040_TestOnlyUserIsClassifiedSeparately(t *testing.T) {
	files := []APISurfaceFile{
		{Package: "example.com/a", Path: "a/a.go", Content: `package a

func Baz() int { return 3 }
`},
		{Package: "example.com/b", Path: "b/b_test.go", Content: `package b

import (
	"testing"

	"example.com/a"
)

func TestUsesBaz(t *testing.T) {
	if a.Baz() != 3 {
		t.Fatal("no")
	}
}
`},
	}
	result, err := ComputeUnusedExports(files)
	if err != nil {
		t.Fatalf("ComputeUnusedExports: %v", err)
	}
	// The decision this stage makes: a _test.go-only user is neither
	// silently treated as ordinary use (it is doing real work for this
	// repository's own suite, so it earns its own bucket) nor silently
	// folded into Unused (removing it would break that test).
	if !containsSymbol(result.TestOnly, "example.com/a", "Baz") {
		t.Errorf("Baz is used only from a _test.go file and must be classified TestOnly, got %+v", result)
	}
	if containsSymbol(result.Unused, "example.com/a", "Baz") {
		t.Errorf("Baz must not also be reported Unused, got %+v", result.Unused)
	}
}

func TestPIPE040_InterfaceRequiredMethodIsExempt(t *testing.T) {
	files := []APISurfaceFile{
		{Package: "example.com/a", Path: "a/a.go", Content: `package a

// Runner is implemented by Impl below; nothing ever calls Impl.Run directly
// by name, only through this interface.
type Runner interface {
	Run() error
}

type Impl struct{}

func (Impl) Run() error { return nil }
`},
	}
	result, err := ComputeUnusedExports(files)
	if err != nil {
		t.Fatalf("ComputeUnusedExports: %v", err)
	}
	if !containsSymbol(result.InterfaceRequired, "example.com/a", "Impl.Run") {
		t.Errorf("Impl.Run's shape matches Runner.Run and must be exempted as InterfaceRequired, got %+v", result)
	}
	if containsSymbol(result.Unused, "example.com/a", "Impl.Run") {
		t.Errorf("Impl.Run must not also be reported Unused, got %+v", result.Unused)
	}
}

func TestPIPE040_MainPackageIsExcludedFromTheSurface(t *testing.T) {
	files := []APISurfaceFile{
		{Package: "example.com/cmd/thing", Path: "cmd/thing/main.go", Content: `package main

// Helper is exported but package main is never imported by anything, so
// this must never be reported as a dead export.
func Helper() int { return 4 }

func main() { _ = Helper() }
`},
	}
	surface, err := ComputeExportedSurface(files)
	if err != nil {
		t.Fatalf("ComputeExportedSurface: %v", err)
	}
	if len(surface) != 0 {
		t.Errorf("package main should contribute nothing to the exported surface, got %+v", surface)
	}
	result, err := ComputeUnusedExports(files)
	if err != nil {
		t.Fatalf("ComputeUnusedExports: %v", err)
	}
	if len(result.Unused) != 0 || len(result.TestOnly) != 0 || len(result.InterfaceRequired) != 0 {
		t.Errorf("package main must not appear in any classification bucket, got %+v", result)
	}
}

func TestPIPE040_RemovedExportFailsAsABreak(t *testing.T) {
	base := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func() int"},
	}
	var candidate []ExportedSymbol

	_, err := JudgeAPISurfaceUnbroken(APISurfaceScopeExistingCode, base, candidate)
	if err == nil {
		t.Fatal("expected a break error for a removed export, got nil")
	}
	var breakErr *APISurfaceBreakError
	if !errors.As(err, &breakErr) {
		t.Fatalf("expected *APISurfaceBreakError, got %T: %v", err, err)
	}
	if len(breakErr.Breaks) != 1 || breakErr.Breaks[0].Kind != APISurfaceBreakRemoved ||
		breakErr.Breaks[0].Name != "Foo" {
		t.Errorf("expected exactly one Removed break for Foo, got %+v", breakErr.Breaks)
	}
}

func TestPIPE040_ChangedSignatureFailsAsABreak(t *testing.T) {
	base := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func(int) string"},
	}
	candidate := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func(int, int) string"},
	}

	_, err := JudgeAPISurfaceUnbroken(APISurfaceScopeExistingCode, base, candidate)
	if err == nil {
		t.Fatal("expected a break error for a changed signature, got nil")
	}
	var breakErr *APISurfaceBreakError
	if !errors.As(err, &breakErr) {
		t.Fatalf("expected *APISurfaceBreakError, got %T: %v", err, err)
	}
	if len(breakErr.Breaks) != 1 || breakErr.Breaks[0].Kind != APISurfaceBreakSignatureChanged ||
		breakErr.Breaks[0].Name != "Foo" {
		t.Errorf("expected exactly one SignatureChanged break for Foo, got %+v", breakErr.Breaks)
	}
}

func TestPIPE040_UnchangedExistingCodeSurfaceIsNotABreak(t *testing.T) {
	base := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func() int"},
	}
	candidate := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func() int"},
		{Package: "example.com/a", Name: "Bar", Kind: APISurfaceKindFunc, Signature: "func() int"},
	}

	result, err := JudgeAPISurfaceUnbroken(APISurfaceScopeExistingCode, base, candidate)
	if err != nil {
		t.Fatalf("expected no break, got %v", err)
	}
	if !result.Compared {
		t.Error("an existing-code comparison that ran must report Compared true")
	}
}

func TestPIPE040_GreenfieldReportsHonestlyRatherThanFailing(t *testing.T) {
	// A brand-new package has no base revision at all -- an empty slice --
	// and one existing-code case is also asserted here to show the honest
	// report is driven by the declared scope, not merely by an empty base
	// slice happening to produce no diff.
	base := []ExportedSymbol{
		{Package: "example.com/a", Name: "Foo", Kind: APISurfaceKindFunc, Signature: "func() int"},
	}
	candidate := []ExportedSymbol{}

	result, err := JudgeAPISurfaceUnbroken(APISurfaceScopeGreenfield, base, candidate)
	if err != nil {
		t.Fatalf("greenfield must never fail, got %v", err)
	}
	if result.Compared {
		t.Error("greenfield must report Compared false: there is no base surface to have broken")
	}
	if result.Scope != APISurfaceScopeGreenfield {
		t.Errorf("result.Scope = %q, want %q", result.Scope, APISurfaceScopeGreenfield)
	}
}

func containsSymbol(symbols []ExportedSymbol, pkg, name string) bool {
	for _, sym := range symbols {
		if sym.Package == pkg && sym.Name == name {
			return true
		}
	}
	return false
}
