package coordinator

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

// R38-PLATFORM-001. This repository's own development host is
// windows/arm64 (AGENTS.md: "test-race is unavailable on Windows ARM64 and
// runs in the declared Ubuntu AMD64 CI job"), and until now that host's own
// build/runtime story was the only platform this repository had first-hand
// evidence for: real evidence for Linux/amd64 and Linux/arm64 existed only
// as an unstated assumption that the pure-Go module (no cgo dependency --
// modernc.org/sqlite, not a cgo SQLite driver) would cross-compile cleanly.
// An assumption is not evidence, and a repository that certifies its own
// verifier conformance should not hold its own portability to a lower
// standard than R38-VERIFY-002 holds production source.
//
// CrossPlatformEvidence and MeasureCrossPlatformBuildEvidence below add
// real build evidence for exactly those two platforms, gathered the only
// way this host honestly can: GOOS/GOARCH cross-compilation, which this
// host CAN do (checkPlatformMatrix already proves the pattern for the
// product's own portability claim; this is the same mechanism turned on
// this repository's own module). What this host categorically CANNOT do is
// execute a linux/amd64 or linux/arm64 binary, so runtime evidence for
// either is reported ResourceUnmeasured with a stated reason -- never
// ResourceMeasured, and never silently omitted. This reuses
// r36spine012_resource_measurement.go's three-valued
// ResourceMeasurementStatus/ResourceDimensionReport vocabulary rather than
// inventing a second one: "measured / unmeasured / not-required" already
// means exactly what this ticket needs it to mean.

// LinuxCrossPlatformEvidenceTargets is the exact pair R38-PLATFORM-001
// requires evidence for, in the order they should be reported.
func LinuxCrossPlatformEvidenceTargets() []platformTarget {
	return []platformTarget{
		{System: "linux", Architecture: "amd64"},
		{System: "linux", Architecture: "arm64"},
	}
}

// CrossPlatformEvidence is one target platform's build and runtime evidence
// relative to this run's own host.
type CrossPlatformEvidence struct {
	Target  platformTarget
	Build   ResourceDimensionReport
	Runtime ResourceDimensionReport
}

// Validate delegates to both dimension reports and additionally refuses a
// zero-value Target, closing the same "blank standing in for we did not
// look" gap ResourceDimensionReport.Validate closes for its own fields.
func (evidence CrossPlatformEvidence) Validate() error {
	if evidence.Target.System == "" || evidence.Target.Architecture == "" {
		return errCrossPlatformEvidenceMissingTarget
	}
	if err := evidence.Build.Validate(); err != nil {
		return err
	}
	return evidence.Runtime.Validate()
}

var errCrossPlatformEvidenceMissingTarget = crossPlatformEvidenceError("cross-platform evidence requires a named target platform")

type crossPlatformEvidenceError string

func (err crossPlatformEvidenceError) Error() string { return string(err) }

// MeasureCrossPlatformBuildEvidence gathers real GOOS/GOARCH cross-build
// evidence for target against moduleDir's Go module, and reports runtime
// evidence honestly rather than fabricating it.
//
// Three cases, each recorded with a distinct, truthful status:
//
//  1. target is this run's own host: this function declines to duplicate
//     checkPlatformMatrix's existing host build-and-test evidence, and
//     records ResourceNotRequired on both dimensions naming why.
//  2. target is a real cross-compilation target and `go build ./...`
//     against moduleDir with GOOS/GOARCH set to target succeeds: Build is
//     ResourceMeasured. Runtime is still ResourceUnmeasured -- a successful
//     cross-compile says the binary exists, not that it runs, and this host
//     has no way to execute a foreign-architecture binary to find out.
//  3. the cross-compile fails: Build is ResourceUnmeasured (a failed build
//     is not the same claim as "we did not look" -- Detail carries the
//     compiler's own first line -- but it is still not ResourceMeasured,
//     since there is no working artifact to have measured), and Runtime is
//     ResourceUnmeasured for the same reason as case 2, plus the fact that
//     there is now no binary to run regardless of host.
func MeasureCrossPlatformBuildEvidence(
	ctx context.Context, moduleDir string, target platformTarget,
) CrossPlatformEvidence {
	evidence := CrossPlatformEvidence{Target: target}
	if isHostPlatform(target) {
		evidence.Build = ResourceDimensionReport{
			Status: ResourceNotRequired,
			Detail: "target is this run's own host (" + target.String() +
				"); checkPlatformMatrix already builds and runs the suite directly for the host",
		}
		evidence.Runtime = evidence.Build
		return evidence
	}

	command := exec.CommandContext(ctx, "go", "build", "./...")
	command.Dir = moduleDir
	command.Env = append(os.Environ(),
		"GOOS="+target.System, "GOARCH="+target.Architecture)
	output, err := command.CombinedOutput()
	if err != nil {
		evidence.Build = ResourceDimensionReport{
			Status: ResourceUnmeasured,
			Detail: "cross-compilation for " + target.String() + " failed: " +
				firstLineOf(strings.TrimSpace(string(output))),
		}
	} else {
		evidence.Build = ResourceDimensionReport{
			Status: ResourceMeasured, Value: 1,
			Detail: "`go build ./...` succeeded cross-compiled for " + target.String(),
		}
	}
	evidence.Runtime = ResourceDimensionReport{
		Status: ResourceUnmeasured,
		Detail: "this run's host is " + runtime.GOOS + "/" + runtime.GOARCH +
			"; a " + target.String() + " binary cannot be executed on this host, " +
			"so runtime behavior is unmeasured here rather than passed or failed",
	}
	return evidence
}

// MeasureLinuxCrossPlatformEvidence gathers CrossPlatformEvidence for both
// LinuxCrossPlatformEvidenceTargets, in order.
func MeasureLinuxCrossPlatformEvidence(ctx context.Context, moduleDir string) []CrossPlatformEvidence {
	targets := LinuxCrossPlatformEvidenceTargets()
	evidences := make([]CrossPlatformEvidence, 0, len(targets))
	for _, target := range targets {
		evidences = append(evidences, MeasureCrossPlatformBuildEvidence(ctx, moduleDir, target))
	}
	return evidences
}
