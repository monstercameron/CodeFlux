package coordinator

import (
	"context"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestLAD078_OptimizationFlagsAvoidableWorkButNotNecessaryNestedLoops(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/performance\n\ngo 1.26.0\n",
		"work.go": `package main
import sorter "sort"
func Matrix(values [][]int) int {
	total := 0
	for _, row := range values { for _, value := range row { total += value } }
	return total
}
func RepeatedSort(values []int, queries []int) {
	for range queries { sorter.Ints(values) }
}
`,
	})
	outcome := checkPerformanceOptimization(worktree, changeAttribution{})
	if outcome.Held || outcome.Skipped {
		t.Fatalf("avoidable sort-in-loop did not become repairable debt: %+v", outcome)
	}
	hotspots := outcome.Evidence["hotspots"].([]string)
	if len(hotspots) != 1 || !strings.Contains(hotspots[0], "RepeatedSort") {
		t.Fatalf("hotspots = %#v; necessary nested traversal must not be flagged", hotspots)
	}
}

func TestLAD078_PerformanceStagesKeepTheirDeclaredDependencyOrder(t *testing.T) {
	stages := []pipeline.Number{pipeline.StageAtomMutation,
		pipeline.StageAtomOptimization, pipeline.StageAtomComplexity}
	waves := pipeline.PlanWaves(pipeline.RestrictToStages(pipeline.Requirements, stages),
		pipeline.ResourceClassMap())
	positions := map[pipeline.Number]int{}
	for wave, members := range waves {
		for _, stage := range members {
			positions[stage] = wave
		}
	}
	if positions[pipeline.StageAtomMutation] >= positions[pipeline.StageAtomOptimization] ||
		positions[pipeline.StageAtomOptimization] >= positions[pipeline.StageAtomComplexity] {
		t.Fatalf("performance waves = %#v; want mutation < optimization < complexity", waves)
	}
}

func TestLAD078_ComplexityRequiresMeasuredGrowthAndRetainsAllocationEvidence(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/performance\n\ngo 1.26.0\n",
		"sum.go": `package main
func Sum(values []int) int { total := 0; for _, value := range values { total += value }; return total }
func BenchmarkSum() {}
`,
	})
	linearOutput := strings.Join([]string{
		"BenchmarkSum/1-8 100 10 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 80 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 640 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 11 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 82 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 650 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 10 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 81 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 645 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 5120 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 5180 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 5150 ns/op 0 B/op 0 allocs/op",
	}, "\n")
	runner := func(context.Context, string, string, []string, time.Duration) (string, bool, bool, error) {
		return linearOutput, true, false, nil
	}
	outcome := checkComplexityWithRunner(t.Context(), worktree, changeAttribution{}, runner)
	if !outcome.Held || outcome.Evidence["growth_measured"] != true {
		t.Fatalf("linear benchmark evidence = %+v", outcome)
	}
	measurement := outcome.Evidence["measurements"].(map[string]any)["Sum"].(map[string]any)
	if measurement["measured_space_exponent"] == nil || measurement["measured_time_exponent"] == nil {
		t.Fatalf("time/allocation growth not retained: %#v", measurement)
	}
}

func TestLAD078_MeasuredSuperlinearGrowthCannotHideBehindALinearLabel(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/performance\n\ngo 1.26.0\n",
		"sum.go": `package main
func Sum(values []int) int { total := 0; for _, value := range values { total += value }; return total }
func BenchmarkSum() {}
`,
	})
	quadratic := strings.Join([]string{
		"BenchmarkSum/1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 640 ns/op 64 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 40960 ns/op 4096 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 640 ns/op 64 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 40960 ns/op 4096 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 2621440 ns/op 262144 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 2621440 ns/op 262144 B/op 0 allocs/op",
		"BenchmarkSum/512-8 100 2621440 ns/op 262144 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSum/8-8 100 640 ns/op 64 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 40960 ns/op 4096 B/op 0 allocs/op",
	}, "\n")
	outcome := checkComplexityWithRunner(t.Context(), worktree, changeAttribution{},
		func(context.Context, string, string, []string, time.Duration) (string, bool, bool, error) {
			return quadratic, true, false, nil
		})
	if outcome.Held || !strings.Contains(outcome.Detail, "exceeds") {
		t.Fatalf("quadratic behavior escaped linear structural claim: %+v", outcome)
	}
}

func TestLAD078_ComplexityRunsARealBoundedGoBenchmark(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/performance\n\ngo 1.26.0\n",
		"sum.go": `package main
func Sum(values []int) int { total := 0; for _, value := range values { total += value }; return total }
`,
		"sum_test.go": `package main
import (
	"strconv"
	"testing"
)
var benchmarkSumSink int
func BenchmarkSum(b *testing.B) {
	for _, size := range []int{1, 8, 64, 512} {
		values := make([]int, size)
		b.Run(strconv.Itoa(size), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N { benchmarkSumSink = Sum(values) }
		})
	}
}
`,
	})
	outcome := checkComplexityWithRunner(t.Context(), worktree,
		changeAttribution{}, directVerificationStageRunner)
	if !outcome.Held {
		t.Fatalf("real benchmark did not establish complexity: %+v", outcome)
	}
}

func TestLAD078_CubicCoreUsesABoundedInputRange(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/cubic-growth\n\ngo 1.26.0\n",
		"solve.go": `package solve
func Solve(matrix [][]int) int {
	total := 0
	for i := range matrix { for j := range matrix { for k := range matrix { total += matrix[i][j] + k } } }
	return total
}
`,
		"solve_test.go": `package solve
import (
	"strconv"
	"testing"
)
func BenchmarkSolve(b *testing.B) {
	for _, size := range []int{1, 2, 4, 8} {
		matrix := make([][]int, size)
		for i := range matrix { matrix[i] = make([]int, size) }
		b.Run(strconv.Itoa(size), func(b *testing.B) { for range b.N { _ = Solve(matrix) } })
	}
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("bounded cubic benchmark reported missing: %v", missing)
	}
	output := strings.Join([]string{
		"BenchmarkSolve/1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSolve/2-8 100 80 ns/op 4 B/op 0 allocs/op",
		"BenchmarkSolve/4-8 100 640 ns/op 16 B/op 0 allocs/op",
		"BenchmarkSolve/8-8 100 5120 ns/op 64 B/op 0 allocs/op",
		"BenchmarkSolve/1-8 100 11 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSolve/2-8 100 82 ns/op 4 B/op 0 allocs/op",
		"BenchmarkSolve/4-8 100 650 ns/op 16 B/op 0 allocs/op",
		"BenchmarkSolve/8-8 100 5180 ns/op 64 B/op 0 allocs/op",
		"BenchmarkSolve/1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkSolve/2-8 100 81 ns/op 4 B/op 0 allocs/op",
		"BenchmarkSolve/4-8 100 645 ns/op 16 B/op 0 allocs/op",
		"BenchmarkSolve/8-8 100 5150 ns/op 64 B/op 0 allocs/op",
	}, "\n")
	outcome := checkComplexityWithRunner(t.Context(), worktree, changeAttribution{},
		func(context.Context, string, string, []string, time.Duration) (string, bool, bool, error) {
			return output, true, false, nil
		})
	if !outcome.Held {
		t.Fatalf("bounded cubic measurement did not hold: %+v", outcome)
	}
	if got := benchmarkSizesForExponent(3); !equalInts(got, []int{1, 2, 4, 8}) {
		t.Fatalf("cubic benchmark sizes = %v", got)
	}
}

func TestLAD078_QuadraticRepairInstructionUsesVerifierSizes(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/quadratic-growth\n\ngo 1.26.0\n",
		"diff.go": `package diff
func Diff(left, right []string) int {
	total := 0
	for range left { for range right { total++ } }
	return total
}
`,
		"diff_test.go": `package diff
import "testing"
func TestDiff(t *testing.T) { if Diff(nil, nil) != 0 { t.Fatal("nonzero") } }
`,
	})
	requirements, err := missingPerformanceBenchmarkRequirements(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(requirements) != 1 || requirements[0].Function != "Diff" ||
		!equalInts(requirements[0].Sizes, []int{1, 4, 16, 64}) {
		t.Fatalf("quadratic requirements = %#v", requirements)
	}
	instruction := performanceBenchmarkInstruction(requirements, true)
	if !strings.Contains(instruction, "Diff: 1, 4, 16, 64") {
		t.Fatalf("repair instruction disagrees with verifier: %s", instruction)
	}
	if strings.Contains(instruction, "1, 8, 64, 512") {
		t.Fatalf("quadratic repair retained linear ladder: %s", instruction)
	}
}

func TestLAD078_SizeLabelsWithoutSizedWorkAreNotGrowthEvidence(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/fake-growth\n\ngo 1.26.0\n",
		"work.go": `package growth
func Parse(input string) string { for range input { }; return input }
`,
		"work_test.go": `package growth
import "testing"
func BenchmarkParse(b *testing.B) {
	for _, size := range []int{1, 8, 64, 512} {
		b.Run(string(rune('0'+size)), func(b *testing.B) {
			for range b.N { _ = Parse("constant") }
		})
	}
}

`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "Parse" {
		t.Fatalf("constant-work size labels escaped preflight: %v", missing)
	}
}

func TestLAD078_BenchmarkAssociatesWithDirectlyCalledCore(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/association\n\ngo 1.26.0\n",
		"work.go": `package association
func Process(input string) int { total := 0; for range input { total++ }; return total }
`,
		"work_test.go": `package association
import (
    "strconv"
    "strings"
    "testing"
)
func BenchmarkCommandInput(b *testing.B) {
    for _, size := range []int{1, 8, 64, 512} {
        input := strings.Repeat("x", size)
        b.Run(strconv.Itoa(size), func(b *testing.B) {
            for range b.N { _ = Process(input) }
        })
    }
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("direct-call benchmark association was ignored: %v", missing)
	}
	files, err := attributionOrProducedFiles(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	associations, err := benchmarkAssociations(worktree, files)
	if err != nil {
		t.Fatal(err)
	}
	if !associations[".:commandinput"]["process"] || associations[".:commandinput"]["run"] {
		t.Fatalf("benchmark call associations = %#v", associations)
	}
}

func equalInts(left, right []int) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func TestLAD078_PerformanceDecisionTelemetryRetainsMeasurementBreadth(t *testing.T) {
	decision := stageDecisionTelemetry(pipeline.StageAtomComplexity,
		pipeline.StateSatisfied, "growth agreed", map[string]any{
			"benchmark_samples": 12, "scalable_atoms": 1, "growth_measured": true,
			"measurements": map[string]any{"Sum": map[string]any{"time": 1.0}},
		}, "gpt-5.6-terra:low")
	breadth := decision.Reproducibility["evidence_breadth"].(map[string]any)
	if breadth["benchmark_samples"] != 12 || breadth["measurement_count"] != 1 ||
		breadth["growth_measured"] != true {
		t.Fatalf("performance breadth = %#v", breadth)
	}
}

func TestLAD078_NumericLoopBoundIsAScalablePerformanceDomain(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/numeric-growth\n\ngo 1.26.0\n",
		"work.go": `package growth
func EmitN(n int) int {
	total := 0
	for index := 0; index < n; index++ { total += index }
	return total
}

`,
	})
	missing, err := missingPerformanceBenchmarkTargets(
		worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "EmitN" {
		t.Fatalf("missing numeric growth benchmarks = %v", missing)
	}
}

func TestLAD078_ShallowBenchmarkIsStillOutstandingBeforeFinalization(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/shallowbenchmark\n\ngo 1.26.0\n",
		"work.go": `package growth
func Sum(values []int) int { total := 0; for _, value := range values { total += value }; return total }
`,
		"work_test.go": `package growth
import "testing"
func BenchmarkSum(b *testing.B) {
	values := make([]int, 8)
	for range b.N { _ = Sum(values) }
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "Sum" {
		t.Fatalf("shallow benchmark escaped preflight: %v", missing)
	}
}

func TestLAD078_ReaderBackedComposedCoreIsScalable(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/reader-growth\n\ngo 1.26.0\n",
		"work.go": `package growth
import (
	"io"
	"sort"
)
func Process(input io.Reader) int {
	bytes, _ := io.ReadAll(input)
	values := append([]byte(nil), bytes...)
	sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
	total := 0
	for _, value := range values { total += int(value) }
	return total
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "Process" {
		t.Fatalf("reader-backed scalable core escaped benchmark preflight: %v", missing)
	}
}

func TestLAD078_ConstantOperatorStringIsNotAScalableDomain(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/operator-token\n\ngo 1.26.0\n",
		"work.go": `package operator
func Apply(operator string, left, right int) int {
	if operator == "+" { return left + right }
	return left - right
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 0 {
		t.Fatalf("constant-size operator token was called scalable: %v", missing)
	}
}

func TestLAD078_OpaqueJSONTraversalMakesAStringScalable(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/json-growth\n\ngo 1.26.0\n",
		"work.go": `package parsing
import "encoding/json"
func Parse(input string) error {
	var value any
	return json.Unmarshal([]byte(input), &value)
}

func TestLAD078_ComplexityParsesLabeledNumericSubbenchmarks(t *testing.T) {
	output := strings.Join([]string{
		"BenchmarkMatch/size=1-8 100 10 ns/op 1 B/op 0 allocs/op",
		"BenchmarkMatch/n:8-8 100 80 ns/op 8 B/op 0 allocs/op",
		"BenchmarkMatch/input/64-8 100 640 ns/op 64 B/op 0 allocs/op",
		"BenchmarkMatch/512-8 100 5120 ns/op 512 B/op 0 allocs/op",
	}, "\n")
	samples := parsePerformanceBenchmarks(output, "internal/matcher")
	if len(samples) != 4 {
		t.Fatalf("labeled benchmark samples = %#v", samples)
	}
	for index, want := range []int{1, 8, 64, 512} {
		if samples[index].Size != want {
			t.Fatalf("sample %d size = %d, want %d", index, samples[index].Size, want)
		}
	}
}
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "Parse" {
		t.Fatalf("opaque JSON traversal escaped complexity preflight: %v", missing)
	}
}

func TestLAD078_PerformanceEvidenceTargetsObservableBoundariesNotPrivateLeaves(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/boundary-growth\n\ngo 1.26.0\n",
		"work.go": `package parsing
import "strings"
func Parse(input string) []string { return parseLine(input) }
func parseLine(input string) []string { return strings.Fields(input) }
`,
	})
	missing, err := missingPerformanceBenchmarkTargets(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(missing) != 1 || missing[0] != "Parse" {
		t.Fatalf("performance targets = %v, want only observable Parse boundary", missing)
	}
}

func TestLAD078_ShiftBoundedEnumerationIsReportedAsExponential(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/state-space\n\ngo 1.26.0\n",
		"solve.go": `package search
func Satisfiable(variables int, clauses [][]int) bool {
	limit := uint64(1) << uint(variables)
	for assignment := uint64(0); assignment < limit; assignment++ {
		for _, clause := range clauses { _ = clause }
	}
	return false
}
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	var solve producedFunction
	for _, function := range functions {
		if function.Name == "Satisfiable" {
			solve = function
		}
	}
	if solve.TimeComplexity != "O(2^n * work-per-state)" ||
		solve.ExpectedTimeExponent != 8 ||
		!strings.Contains(solve.ComplexityBasis, "variable-width left shift") {
		t.Fatalf("shift-bounded complexity = %+v", solve)
	}
	requirements, err := missingPerformanceBenchmarkRequirements(worktree, changeAttribution{})
	if err != nil {
		t.Fatal(err)
	}
	if len(requirements) != 1 || requirements[0].Function != "Satisfiable" ||
		!equalInts(requirements[0].Sizes, []int{1, 2, 4, 8}) {
		t.Fatalf("exponential benchmark requirement = %#v", requirements)
	}
}
