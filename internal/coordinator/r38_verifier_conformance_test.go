package coordinator

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestR38ComplexityDoesNotInventComparisonSort(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38complexity\n\ngo 1.26.0\n",
		"walk.go": `package walk
import "strings"
func Visit(lines []string) int {
	total := 0
	for _, line := range lines { total += len(strings.Fields(line)) }
	return total
}
`,
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name != "Visit" {
			continue
		}
		combined := function.TimeComplexity + " " + function.ComplexityBasis
		if strings.Contains(combined, "sort") || strings.Contains(combined, "log k") {
			t.Fatalf("source without a sort received sort evidence: %q", combined)
		}
		if !strings.Contains(function.ComplexityBasis, "opaque standard-library input traversal") {
			t.Fatalf("opaque traversal source was not retained: %+v", function)
		}
		return
	}
	t.Fatal("Visit was not parsed")
}

func TestR38SortSearchDoesNotMasqueradeAsComparisonSort(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38search\n\ngo 1.26.0\n",
		"search.go": `package search
import ordering "sort"
func FirstAtLeast(size int) int { return ordering.Search(size, func(index int) bool { return index >= 3 }) }
`,
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "FirstAtLeast" {
			combined := function.TimeComplexity + " " + function.ComplexityBasis
			if strings.Contains(combined, "comparison sort") {
				t.Fatalf("sort.Search received comparison-sort evidence: %q", combined)
			}
			return
		}
	}
	t.Fatal("FirstAtLeast was not parsed")
}

func TestR38ComparisonSortEvidenceNamesItsSourceCall(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38sort\n\ngo 1.26.0\n",
		"sort.go": `package ordering
import ordered "sort"
func Arrange(values []int) { ordered.Ints(values) }
`,
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "Arrange" {
			if !strings.Contains(function.ComplexityBasis, "sort.Ints") {
				t.Fatalf("comparison-sort evidence did not cite its AST call: %q", function.ComplexityBasis)
			}
			return
		}
	}
	t.Fatal("Arrange was not parsed")
}

func TestR38PrimitiveProcessCapabilitiesAreSourceBacked(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38effects\n\ngo 1.26.0\n",
		"main.go": `package main
import (
	"fmt"
	process "os"
)
func main() {
	var value string
	fmt.Fscan(process.Stdin, &value)
	fmt.Fprintln(process.Stdout, value)
	fmt.Fprintln(process.Stderr, "diagnostic")
	process.Exit(1)
}
`,
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name != "main" {
			continue
		}
		for _, want := range []string{
			"stdin.read", "stdout.write", "stderr.write", "process.exit",
		} {
			if !containsExactEffect(function.Effects, want) {
				t.Errorf("%s missing from source-backed effects: %v", want, function.Effects)
			}
		}
		if function.Pure {
			t.Error("a process-boundary function was classified as pure")
		}
		return
	}
	t.Fatal("main was not parsed")
}

func TestR38LocalNamesDoNotManufactureProcessCapabilities(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38effectnegative\n\ngo 1.26.0\n",
		"local.go": `package local
type streams struct { Stdin string; Stdout string; Stderr string }
func Names(os streams) string { return os.Stdin + os.Stdout + os.Stderr }
`,
	})

	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "Names" && len(function.Effects) != 0 {
			t.Fatalf("local selector names manufactured process capabilities: %v", function.Effects)
		}
	}
}

func TestR38MereProcessReferencesAreNotExecutedEffects(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38effectreferences\n\ngo 1.26.0\n",
		"refs.go": `package refs
import "os"
func References() { exit := os.Exit; in := os.Stdin; out := os.Stdout; errout := os.Stderr; _, _, _, _ = exit, in, out, errout }
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "References" {
			for _, unwanted := range []string{"process.exit", "stdin.read", "stdout.write", "stderr.write"} {
				if containsExactEffect(function.Effects, unwanted) {
					t.Fatalf("mere reference manufactured %s: %v", unwanted, function.Effects)
				}
			}
			return
		}
	}
	t.Fatal("References was not parsed")
}

func TestR38DirectProcessStreamMethodsAreExecutedEffects(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38directstreams\n\ngo 1.26.0\n",
		"streams.go": `package main
import "os"
func streams(buffer []byte) { _, _ = os.Stdin.Read(buffer); _, _ = os.Stdout.Write(buffer); _, _ = os.Stderr.WriteString("failure") }
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name != "streams" {
			continue
		}
		for _, want := range []string{"stdin.read", "stdout.write", "stderr.write"} {
			if !containsExactEffect(function.Effects, want) {
				t.Errorf("direct stream call missed %s: %v", want, function.Effects)
			}
		}
		return
	}
	t.Fatal("streams was not parsed")
}

func TestR38ImplicitFmtCallsNameTheirProcessStreams(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r38implicitstreams\n\ngo 1.26.0\n",
		"streams.go": `package main
import format "fmt"
func streams() { var value int; format.Scan(&value); format.Println(value) }
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "streams" && (!containsExactEffect(function.Effects, "stdin.read") || !containsExactEffect(function.Effects, "stdout.write")) {
			t.Fatalf("implicit fmt streams missing: %v", function.Effects)
		}
	}
}

func TestR39GlobalInvariantUsesSharedPrimitiveCapabilities(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39globalcapabilities\n\ngo 1.26.0\n",
		"main.go": `package main
import (
	"fmt"
	"os"
)
func main() { var value int; fmt.Fscan(os.Stdin, &value); fmt.Fprintln(os.Stdout, value); fmt.Fprintln(os.Stderr, "done"); os.Exit(1) }
`,
	})
	outcome := checkGlobalInvariants(worktree, nil)
	if !outcome.Held || strings.Contains(outcome.Detail, "nothing beyond") {
		t.Fatalf("global invariant contradicted function effects: %+v", outcome)
	}
	for _, want := range []string{"stdin.read", "stdout.write", "stderr.write", "process.exit"} {
		if !strings.Contains(outcome.Detail, want) {
			t.Errorf("global invariant omitted %s: %+v", want, outcome)
		}
	}
}

func TestR39ControlFlowDoesNotClaimBranchCompleteness(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39control\n\ngo 1.26.0\n",
		"choose.go": `package choose
func Choose(value bool) int { if value { return 1 }; return 0 }
`,
		"choose_test.go": `package choose
import "testing"
func TestChoose(t *testing.T) { if Choose(true) != 1 { t.Fatal("wrong") } }
`,
	})
	outcome := checkControlFlow(worktree)
	if !outcome.Held || !strings.Contains(outcome.Detail, "does not establish branch completeness") ||
		outcome.Evidence["branch_completeness"] != "unmeasured" {
		t.Fatalf("control-flow wording overstated evidence: %+v", outcome)
	}
}

func containsExactEffect(effects []string, want string) bool {
	for _, effect := range effects {
		if effect == want {
			return true
		}
	}
	return false
}

func TestR39AdjacencyListTraversalIsSourceBackedVPlusE(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39dag\n\ngo 1.26.0\n",
		"dag.go": `package dag
func Schedule(adjacency map[int][]int) int {
	edges := 0
	for vertex := range adjacency {
		for range adjacency[vertex] { edges++ }
	}
	return edges
}
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name != "Schedule" {
			continue
		}
		if function.TimeComplexity != "O(V + E)" ||
			!strings.Contains(function.ComplexityBasis, "range adjacency[vertex]") {
			t.Fatalf("DAG complexity did not retain its source: %+v", function)
		}
		return
	}
	t.Fatal("Schedule was not parsed")
}

func TestR39DenseMatrixTraversalRemainsQuadratic(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39matrix\n\ngo 1.26.0\n",
		"matrix.go": `package matrix
func Sum(values [][]int) int {
	total := 0
	for _, row := range values { for _, value := range row { total += value } }
	return total
}
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatal(err)
	}
	for _, function := range functions {
		if function.Name == "Sum" && function.TimeComplexity != "O(n^2)" {
			t.Fatalf("ordinary nested traversal was misclassified: %+v", function)
		}
	}
}

func TestR39StaticEmpiricalDisagreementIsExplicit(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39growth\n\ngo 1.26.0\n",
		"matrix.go": `package matrix
func Sum(values [][]int) int { total := 0; for _, row := range values { for _, value := range row { total += value } }; return total }
func BenchmarkSum() {}
`,
	})
	linear := strings.Join([]string{
		"BenchmarkSum/1-8 100 10 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/4-8 100 40 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/16-8 100 160 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 640 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 11 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/4-8 100 41 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/16-8 100 161 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 641 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/1-8 100 10 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/4-8 100 39 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/16-8 100 159 ns/op 0 B/op 0 allocs/op",
		"BenchmarkSum/64-8 100 639 ns/op 0 B/op 0 allocs/op",
	}, "\n")
	outcome := checkComplexityWithRunner(t.Context(), worktree, changeAttribution{},
		func(context.Context, string, string, []string, time.Duration) (string, bool, bool, error) {
			return linear, true, false, nil
		})
	if !outcome.Held {
		t.Fatalf("upper-bound disagreement should remain an advisory: %+v", outcome)
	}
	disagreements, ok := outcome.Evidence["static_empirical_disagreements"].([]string)
	if !ok || len(disagreements) != 1 || !strings.Contains(outcome.Detail, "disagreement") {
		t.Fatalf("static/empirical disagreement was silent: %+v", outcome)
	}
	if claim := outcome.Evidence["established_complexity_claim"]; !strings.Contains(claim.(string), "withheld") {
		t.Fatalf("complexity claim was established despite disagreement: %v", claim)
	}
}

func TestR39ReaderCasesIncludeAggregateAndDuplicateFloodBounds(t *testing.T) {
	cases := boundedCasesPerFunction(casesForType("io.Reader"))
	joined := ""
	for _, candidate := range cases {
		joined += candidate.Shape + " " + candidate.Why + "\n"
	}
	for _, want := range []string{"aggregate input limit", "duplicate dependency record", "duplicate-edge flood"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("reader resource conformance omitted %q:\n%s", want, joined)
		}
	}
}

func TestR39EquivalentMutantsSerializeAsArray(t *testing.T) {
	worktree, base := newAttributionFixture(t, map[string]string{
		"go.mod": "module codeflux.test/r39equivalent\n\ngo 1.26.0\n",
	})
	writeAttributionFile(t, worktree, "max.go", `package max
func Max(values []int) int {
	maximum := values[0]
	for _, value := range values[1:] {
		if value > maximum { maximum = value }
	}
	return maximum
}
`, true)
	writeAttributionFile(t, worktree, "max_test.go", `package max
import "testing"
func TestMax(t *testing.T) { if Max([]int{1, 3, 2}) != 3 { t.Fatal("wrong max") } }
`, true)
	outcome := (&AgentExecution{}).checkMutations(t.Context(), worktree,
		deriveChangeAttribution(t.Context(), worktree, base))
	equivalent, ok := outcome.Evidence["equivalent_mutants"].([]string)
	if !ok || equivalent == nil {
		t.Fatalf("equivalent_mutants is not a non-nil array: %#v", outcome.Evidence)
	}
	encoded, err := json.Marshal(outcome.Evidence)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"equivalent_mutants":null`) {
		t.Fatalf("equivalent mutants serialized as null: %s", encoded)
	}
}
