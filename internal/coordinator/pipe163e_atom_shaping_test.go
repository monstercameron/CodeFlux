package coordinator

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// PIPE-163e, the atom-shaping stages. Stage 16 is the one with a measurement
// in it, and a measurement is where a stage can most easily assert more than
// it saw: rung 6 spent twenty-one seconds benchmarking a calculator, and what
// it did with the numbers afterwards is what these pin.

// complexityFixture is a core with a scalable input domain — a slice
// parameter and a loop — which is what makes stage 16 applicable at all.
func complexityFixture(t *testing.T) (string, changeAttribution) {
	t.Helper()
	worktree := testedNamesFixture(t, map[string]string{
		"main.go": "package main\n\nimport \"fmt\"\n\n" +
			"// Total adds every amount it is given.\n" +
			"func Total(amounts []int) int {\n\tsum := 0\n" +
			"\tfor _, amount := range amounts {\n\t\tsum += amount\n\t}\n" +
			"\treturn sum\n}\n\n" +
			"func main() {\n\tfmt.Println(Total([]int{1}))\n}\n",
		"main_test.go": "package main\n\nimport \"testing\"\n\n" +
			"func BenchmarkTotal(b *testing.B) {\n" +
			"\tfor _, size := range []int{1, 8, 64, 512} {\n" +
			"\t\tb.Run(fmt.Sprint(size), func(b *testing.B) {})\n\t}\n}\n",
	})
	return worktree, changeAttribution{}
}

// benchmarkRunner replays a fixed benchmark transcript instead of running the
// real thing, which is what lets these tests examine the verdict rather than
// Go's timing noise.
func benchmarkRunner(lines string) verificationStageRunner {
	return func(
		_ context.Context, _, _ string, _ []string, _ time.Duration,
	) (string, bool, bool, error) {
		return lines, true, false, nil
	}
}

// benchmarkTranscript renders one sub-benchmark line per size, three times
// over, in the shape Go prints and parsePerformanceBenchmarks reads.
func benchmarkTranscript(name string, nanosBySize map[int]float64) string {
	var builder strings.Builder
	for _, size := range []int{1, 8, 64, 512} {
		for repeat := 0; repeat < 3; repeat++ {
			fmt.Fprintf(&builder,
				"Benchmark%s/%d-8\t1000\t%.1f ns/op\t16.0 B/op\t1 allocs/op\n",
				name, size, nanosBySize[size])
		}
	}
	return builder.String()
}

// TestPIPE163e_AComplexityClaimIsNotEstablishedFromMeasurementsThatFitNothing
// is the over-benchmarking defect, at the point where the seconds turn into a
// claim.
//
// benchmarkGrowth already computes the goodness of fit of its own log-log
// regression and records it as time_fit_r_squared. Nothing reads it. So a
// sweep whose timings carry no relationship to input size at all — which is
// what fifty milliseconds of a trivial function on a shared machine produces —
// yields an arbitrary slope, and that slope is then compared against the
// structural exponent as though it meant something.
//
// The stage's own evidence says the claim is "none until static and empirical
// evidence agree within policy tolerance". Agreement with noise is not
// agreement, and this is the number that says so.
func TestPIPE163e_AComplexityClaimIsNotEstablishedFromMeasurementsThatFitNothing(t *testing.T) {
	worktree, attribution := complexityFixture(t)
	// Timings that go up, down, and sideways: no growth curve fits these.
	noise := benchmarkTranscript("Total", map[int]float64{
		1: 900, 8: 120, 64: 1500, 512: 200,
	})

	outcome := checkComplexityWithRunner(
		t.Context(), worktree, attribution, benchmarkRunner(noise))

	claim, _ := outcome.Evidence["established_complexity_claim"].(string)
	if strings.Contains(claim, "consistent") {
		t.Errorf("a complexity claim was established from measurements that "+
			"fit no growth curve: %q", claim)
	}
	if !strings.Contains(claim, "withheld") {
		t.Errorf("the stage does not record that it withheld the claim: %q", claim)
	}
	if outcome.Held && !strings.Contains(outcome.Detail, "fit") {
		t.Errorf("the verdict does not say the measurements were unusable: %q",
			outcome.Detail)
	}
}

// TestPIPE163e_NoiseDoesNotFailARunEither is the other half, and the more
// expensive one.
//
// The same arbitrary slope is compared against structural+0.75 and, when it
// lands above, fails the stage outright: "measured time growth 1.87 exceeds
// its structural O(n) expectation". A linear function failed for a regression
// through four noisy points is a correct program refused on a measurement
// that established nothing, which is the most costly form this defect takes.
func TestPIPE163e_NoiseDoesNotFailARunEither(t *testing.T) {
	worktree, attribution := complexityFixture(t)
	// A slope well above linear, produced by noise rather than by growth: the
	// middle sizes contradict the ends, so nothing fits.
	steepNoise := benchmarkTranscript("Total", map[int]float64{
		1: 10, 8: 4000, 64: 30, 512: 90000,
	})

	outcome := checkComplexityWithRunner(
		t.Context(), worktree, attribution, benchmarkRunner(steepNoise))

	if !outcome.Held && strings.Contains(outcome.Detail, "exceeds its structural") {
		t.Errorf("a correct linear function was failed on a slope no fit "+
			"supports: %q", outcome.Detail)
	}
}

// TestPIPE163e_RealSuperlinearGrowthStillFails is the control that keeps the
// fit gate from becoming a hole. Clean quadratic timings fit their curve
// closely, so the disagreement they show is real and must still fail.
func TestPIPE163e_RealSuperlinearGrowthStillFails(t *testing.T) {
	worktree, attribution := complexityFixture(t)
	// n^2 exactly: 1, 64, 4096, 262144 nanoseconds for sizes 1, 8, 64, 512.
	quadratic := benchmarkTranscript("Total", map[int]float64{
		1: 1, 8: 64, 64: 4096, 512: 262144,
	})

	outcome := checkComplexityWithRunner(
		t.Context(), worktree, attribution, benchmarkRunner(quadratic))

	if outcome.Held {
		t.Fatalf("quadratic growth against a linear structural bound is the "+
			"disagreement this stage exists to catch: %+v", outcome)
	}
	if !strings.Contains(outcome.Detail, "exceeds its structural") {
		t.Errorf("the failure does not name the measurement that exceeded "+
			"the bound: %q", outcome.Detail)
	}
}

// TestPIPE163e_TheAtomStageSkipCarriesItsEmptyPopulationAuthority and its
// documentation sibling are the bare-skip class again, at two more hard
// gates. Six of these have been repaired across this campaign; these are the
// seventh and eighth.
func TestPIPE163e_TheAtomStageSkipCarriesItsEmptyPopulationAuthority(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"doc.go": "// Package main is documented and not yet written.\npackage main\n",
	})

	outcome := checkAtoms(worktree, newProducedFunctionCache(worktree))
	if !outcome.Skipped {
		t.Fatalf("a run that produced no function has nothing to partition: %+v",
			outcome)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a hard gate skip with no typed authority fails the evidence "+
			"bundle closed: %+v", outcome.Evidence)
	}
	if outcome.Evidence["population"] == nil ||
		outcome.Evidence["established_by"] == nil {
		t.Errorf("the skip names neither population nor mechanism: %+v",
			outcome.Evidence)
	}
}

func TestPIPE163e_TheDocumentationStageSkipCarriesItsEmptyPopulationAuthority(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"doc.go": "// Package main is documented and not yet written.\npackage main\n",
	})

	outcome := checkAtomDocumentation(worktree, newProducedFunctionCache(worktree))
	if !outcome.Skipped {
		t.Fatalf("no produced function is nothing to document: %+v", outcome)
	}
	if outcome.Evidence["skip_authority"] != "mechanically-established-empty-population" {
		t.Errorf("a hard gate skip with no typed authority fails the evidence "+
			"bundle closed: %+v", outcome.Evidence)
	}
}
