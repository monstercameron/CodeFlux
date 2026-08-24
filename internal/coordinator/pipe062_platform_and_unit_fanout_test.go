package coordinator

import (
	"context"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestPIPE062_BoundedFanOutNeverExceedsItsCeiling is boundedFanOut's own
// concurrency-ceiling proof, the generic primitive PIPE-061's mutation
// fan-out, checkPlatformMatrix and verifyEachUnit all now share: eight items
// fanned out through a ceiling of two must never have more than two evaluate
// calls in flight, and must genuinely reach two -- so this cannot pass by
// silently staying serial.
func TestPIPE062_BoundedFanOutNeverExceedsItsCeiling(t *testing.T) {
	const ceiling = 2
	const itemCount = 8
	admission := newFakeMutationAdmission(ceiling)
	var current, peak int32
	release := make(chan struct{})
	evaluate := func(ctx context.Context, item int) int {
		now := atomic.AddInt32(&current, 1)
		for {
			old := atomic.LoadInt32(&peak)
			if now <= old || atomic.CompareAndSwapInt32(&peak, old, now) {
				break
			}
		}
		<-release
		atomic.AddInt32(&current, -1)
		return item
	}
	items := make([]int, itemCount)
	for index := range items {
		items[index] = index
	}

	done := make(chan []int, 1)
	go func() {
		done <- boundedFanOut(context.Background(), items, admission, evaluate,
			func(item int, _ error) int { return -1 })
	}()

	deadline := time.Now().Add(2 * time.Second)
	for atomic.LoadInt32(&current) < ceiling && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if got := atomic.LoadInt32(&current); got != ceiling {
		t.Fatalf("in-flight = %d, want exactly the ceiling %d", got, ceiling)
	}
	close(release)

	select {
	case results := <-done:
		if len(results) != itemCount {
			t.Fatalf("got %d results, want %d", len(results), itemCount)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("boundedFanOut did not return")
	}
	if got := atomic.LoadInt32(&peak); got > ceiling {
		t.Fatalf("peak concurrency = %d, exceeded the ceiling %d", got, ceiling)
	} else if got != ceiling {
		t.Fatalf("peak concurrency = %d, want exactly %d", got, ceiling)
	}
}

// TestPIPE062_PlatformTargetsBuildConcurrentlyWithoutOutputCollision is the
// platform-matrix fan-out's own correctness proof: two non-host targets
// whose default `go build` output would carry no distinguishing suffix
// (neither linux nor darwin appends one the way windows' `.exe` does) must
// each compile successfully when evaluated concurrently, because
// evaluatePlatformTarget gives each its own scratch output directory.
// Before that, running these two targets at the same time against the
// module directory with no -o at all could race on the identical output
// filename.
func TestPIPE062_PlatformTargetsBuildConcurrentlyWithoutOutputCollision(t *testing.T) {
	worktree := pipe123Fixture(t, map[string]string{
		"go.mod": "module codeflux.test/platformfanout\n\ngo 1.26.0\n",
		"main.go": `package main

func Answer() int { return 42 }

func main() {}
`,
	})
	targets := []platformTarget{
		{System: "linux", Architecture: "amd64"},
		{System: "darwin", Architecture: "amd64"},
	}
	outcome := checkPlatformMatrix(context.Background(), worktree, targets, directVerificationStageRunner)
	compiled, _ := outcome.Evidence["compiled_only"].([]string)
	failures, _ := outcome.Evidence["failures"].([]string)
	if len(failures) != 0 {
		t.Fatalf("cross-compiling two non-Windows targets concurrently failed: "+
			"failures=%v evidence=%+v", failures, outcome.Evidence)
	}
	if len(compiled) != 2 {
		t.Fatalf("want both targets compiled, got %v: evidence=%+v", compiled, outcome.Evidence)
	}
}

// TestPIPE062_FanOutPlatformTargetsFallsBackWhenAdmissionCannotBeBuilt
// forces newPlatformFanOutAdmission's documented-unreachable failure branch
// (an invalid, non-positive ceiling) and proves fanOutPlatformTargets still
// evaluates every target -- one at a time -- rather than silently dropping
// all of them.
func TestPIPE062_FanOutPlatformTargetsFallsBackWhenAdmissionCannotBeBuilt(t *testing.T) {
	worktree := pipe123Fixture(t, map[string]string{
		"go.mod": "module codeflux.test/platformfallback\n\ngo 1.26.0\n",
		"main.go": `package main

func main() {}
`,
	})
	scratchRoot, err := os.MkdirTemp("", "codeflux-platform-fallback-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(scratchRoot)

	original := platformMatrixParallelism
	platformMatrixParallelism = 0 // providers.NewAdmissionController refuses < 1
	defer func() { platformMatrixParallelism = original }()

	targets := []platformTarget{{System: "linux", Architecture: "arm64"}}
	ran, compiled, failures := fanOutPlatformTargets(
		context.Background(), worktree, scratchRoot, nil, targets, directVerificationStageRunner)
	if len(ran) != 0 || len(failures) != 0 || len(compiled) != 1 {
		t.Fatalf("want exactly one compiled target and nothing else, got "+
			"ran=%v compiled=%v failures=%v", ran, compiled, failures)
	}
}

// TestPIPE062_SanitizePlatformTargetNameHasNoPathSeparator proves
// sanitizePlatformTargetName never returns a slash: platformTarget.String()
// always contains one ("os/arch"), and using it as a single path component
// under platformTargetScratchDir would create or address a nested directory
// instead of the intended per-target one.
func TestPIPE062_SanitizePlatformTargetNameHasNoPathSeparator(t *testing.T) {
	for _, target := range []platformTarget{
		{System: "linux", Architecture: "amd64"},
		{System: "windows", Architecture: "arm64"},
		{System: "darwin", Architecture: "arm64"},
	} {
		name := sanitizePlatformTargetName(target)
		for _, character := range name {
			if character == '/' || character == '\\' {
				t.Fatalf("sanitizePlatformTargetName(%v) = %q contains a path separator",
					target, name)
			}
		}
	}
}

// TestPIPE062_VerifyEachUnitFanOutProducesCorrectPerUnitVerdicts is the
// per-atom fan-out's correctness proof: three atoms, one thoroughly tested,
// one deliberately tested with a wrong expectation, and one with no test at
// all, must each get the exact right verdict when their own named tests run
// concurrently rather than one at a time.
func TestPIPE062_VerifyEachUnitFanOutProducesCorrectPerUnitVerdicts(t *testing.T) {
	worktree, base := newAttributionFixture(t, nil)
	writeAttributionFile(t, worktree, "lib.go", "package lib\n\n"+
		"func Double(value int) int {\n\treturn value * 2\n}\n\n"+
		"func Increment(value int) int {\n\treturn value + 1\n}\n\n"+
		"func Untested(value int) int {\n\treturn value - 1\n}\n", false)
	writeAttributionFile(t, worktree, "lib_test.go",
		"package lib\n\nimport \"testing\"\n\n"+
			"func TestDouble(t *testing.T) {\n\tif Double(3) != 6 {\n\t\tt.Fatal(\"want 6\")\n\t}\n}\n\n"+
			"func TestIncrement(t *testing.T) {\n\tif Increment(3) != 5 {\n\t\tt.Fatal(\"deliberately wrong expectation\")\n\t}\n}\n", false)
	_ = base

	outcome := checkAtomVerification(context.Background(), worktree)
	if outcome.Held {
		t.Fatalf("Increment's own test deliberately asserts the wrong value and "+
			"Untested has no test at all -- this must not hold: %+v", outcome)
	}
	proven, _ := outcome.Evidence["proven_by"].(map[string]any)
	if _, ok := proven["Double"]; !ok {
		t.Fatalf("Double's own thorough test must be recorded as proving it: %+v", outcome.Evidence)
	}
	unproven, _ := outcome.Evidence["unproven"].([]string)
	foundIncrement, foundUntested := false, false
	for _, entry := range unproven {
		if strings.HasPrefix(entry, "Increment") {
			foundIncrement = true
		}
		if strings.HasPrefix(entry, "Untested") {
			foundUntested = true
		}
	}
	if !foundIncrement {
		t.Errorf("Increment's own failing test must be reported unproven: %+v", outcome.Evidence)
	}
	if !foundUntested {
		t.Errorf("Untested, with no test at all, must be reported unproven: %+v", outcome.Evidence)
	}
}
