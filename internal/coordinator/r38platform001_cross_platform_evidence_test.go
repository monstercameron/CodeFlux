package coordinator

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestR38PLATFORM001_PortablePlatformsIncludesLinuxArm64 proves the
// portability matrix's missing target is now present alongside the
// linux/amd64 entry it always had, rather than replacing it.
func TestR38PLATFORM001_PortablePlatformsIncludesLinuxArm64(t *testing.T) {
	targets := PortablePlatforms()
	hasLinuxAMD64, hasLinuxARM64 := false, false
	for _, target := range targets {
		if target.System == "linux" && target.Architecture == "amd64" {
			hasLinuxAMD64 = true
		}
		if target.System == "linux" && target.Architecture == "arm64" {
			hasLinuxARM64 = true
		}
	}
	if !hasLinuxAMD64 {
		t.Fatal("PortablePlatforms lost its existing linux/amd64 entry")
	}
	if !hasLinuxARM64 {
		t.Fatal("PortablePlatforms is still missing linux/arm64")
	}
}

// TestR38PLATFORM001_LinuxAmd64AndArm64CrossBuildsSucceedWithUnmeasuredRuntime
// is the real, unmocked evidence this ticket exists to produce: this
// repository's own module actually cross-compiles for both Linux targets
// from this windows/arm64 host (Build == ResourceMeasured for each), and
// runtime evidence for each is reported ResourceUnmeasured with a stated
// reason -- never ResourceMeasured, and never silently omitted, because
// this host cannot execute either binary.
func TestR38PLATFORM001_LinuxAmd64AndArm64CrossBuildsSucceedWithUnmeasuredRuntime(t *testing.T) {
	if testing.Short() {
		t.Skip("real GOOS/GOARCH cross-compilation of the whole module is slow; skipped under -short")
	}
	moduleDir := repositoryRootForCoordinatorTest(t)
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()

	evidences := MeasureLinuxCrossPlatformEvidence(ctx, moduleDir)
	if len(evidences) != 2 {
		t.Fatalf("expected evidence for exactly 2 targets, got %d", len(evidences))
	}
	seen := map[string]CrossPlatformEvidence{}
	for _, evidence := range evidences {
		if err := evidence.Validate(); err != nil {
			t.Fatalf("evidence for %s failed validation: %v", evidence.Target, err)
		}
		seen[evidence.Target.String()] = evidence
	}
	for _, name := range []string{"linux/amd64", "linux/arm64"} {
		evidence, ok := seen[name]
		if !ok {
			t.Fatalf("no evidence recorded for %s", name)
		}
		if evidence.Build.Status != ResourceMeasured {
			t.Fatalf("%s: build status = %q, want %q (detail: %s)",
				name, evidence.Build.Status, ResourceMeasured, evidence.Build.Detail)
		}
		if evidence.Runtime.Status != ResourceUnmeasured {
			t.Fatalf("%s: runtime status = %q, want %q -- runtime must never be reported as passed/measured on a host that cannot execute the binary",
				name, evidence.Runtime.Status, ResourceUnmeasured)
		}
		if strings.TrimSpace(evidence.Runtime.Detail) == "" {
			t.Fatalf("%s: runtime evidence carries no reason", name)
		}
		if !strings.Contains(evidence.Runtime.Detail, runtime.GOOS+"/"+runtime.GOARCH) {
			t.Fatalf("%s: runtime reason does not name this run's actual host: %q", name, evidence.Runtime.Detail)
		}
	}
}

// TestR38PLATFORM001_HostTargetDeclinesToDuplicateEvidence confirms asking
// for evidence about this run's own host records ResourceNotRequired rather
// than either fabricating a redundant measurement or silently returning
// nothing.
func TestR38PLATFORM001_HostTargetDeclinesToDuplicateEvidence(t *testing.T) {
	host := platformTarget{System: runtime.GOOS, Architecture: runtime.GOARCH}
	evidence := MeasureCrossPlatformBuildEvidence(context.Background(), t.TempDir(), host)
	if err := evidence.Validate(); err != nil {
		t.Fatalf("host evidence failed validation: %v", err)
	}
	if evidence.Build.Status != ResourceNotRequired || evidence.Runtime.Status != ResourceNotRequired {
		t.Fatalf("host target evidence = %+v, want ResourceNotRequired on both dimensions", evidence)
	}
}

// TestR38PLATFORM001_FailedCrossBuildReportsUnmeasuredNeverPassed proves a
// genuine cross-compilation failure is reported ResourceUnmeasured rather
// than silently promoted to ResourceMeasured, using a deliberately broken
// synthetic module so the failure is real rather than simulated by mocking
// the exec call.
func TestR38PLATFORM001_FailedCrossBuildReportsUnmeasuredNeverPassed(t *testing.T) {
	brokenModule := t.TempDir()
	if err := os.WriteFile(filepath.Join(brokenModule, "go.mod"),
		[]byte("module r38platform001brokenfixture\n\ngo 1.21\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(brokenModule, "main.go"),
		[]byte("package main\n\nfunc main( this is not valid Go {\n"), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}

	target := platformTarget{System: "linux", Architecture: "amd64"}
	if isHostPlatform(target) {
		t.Skip("this host is linux/amd64, which exercises the host branch instead of the branch this test targets")
	}
	evidence := MeasureCrossPlatformBuildEvidence(context.Background(), brokenModule, target)
	if err := evidence.Validate(); err != nil {
		t.Fatalf("evidence for a failed build must still validate structurally: %v", err)
	}
	if evidence.Build.Status != ResourceUnmeasured {
		t.Fatalf("broken module build status = %q, want %q", evidence.Build.Status, ResourceUnmeasured)
	}
	if evidence.Runtime.Status != ResourceUnmeasured {
		t.Fatalf("broken module runtime status = %q, want %q", evidence.Runtime.Status, ResourceUnmeasured)
	}
	if !strings.Contains(evidence.Build.Detail, "failed") {
		t.Fatalf("build detail does not report the failure: %q", evidence.Build.Detail)
	}
}

// TestR38PLATFORM001_ValidateRejectsAMissingTarget confirms the zero-value
// guard Validate adds on top of ResourceDimensionReport.Validate.
func TestR38PLATFORM001_ValidateRejectsAMissingTarget(t *testing.T) {
	evidence := CrossPlatformEvidence{
		Build:   ResourceDimensionReport{Status: ResourceNotRequired, Detail: "n/a"},
		Runtime: ResourceDimensionReport{Status: ResourceNotRequired, Detail: "n/a"},
	}
	if err := evidence.Validate(); err == nil {
		t.Fatal("expected evidence with a zero-value target to be refused")
	}
}
