package coordinator

import (
	"strings"
	"testing"
)

// TestLAD014_ConcreteMemoryWriterIsNotCalledAFallibleOutput proves the critic
// retains call-site evidence instead of treating every fmt.Fprintf call as the
// same possible I/O failure. An unknown io.Writer remains fallible; a concrete
// strings.Builder does not acquire a failure mode merely through io.Writer.
func TestLAD014_ConcreteMemoryWriterIsNotCalledAFallibleOutput(t *testing.T) {
	worktree := testedNamesFixture(t, map[string]string{
		"go.mod": "module codeflux.test/lad014/writers\n\ngo 1.26.0\n",
		"render.go": `package render

import (
	"fmt"
	"io"
	"strings"
)

func render(value string) string {
	var result strings.Builder
	fmt.Fprintf(&result, "%s", value)
	return result.String()
}

func write(output io.Writer, value string) {
	fmt.Fprintf(output, "%s", value)
}
`,
	})
	functions, err := readProducedFunctions(worktree)
	if err != nil {
		t.Fatalf("reading produced functions: %v", err)
	}

	foundUnknownWriter := false
	for _, finding := range findUnhandledFailures(functions) {
		switch finding.Where {
		case "render":
			t.Errorf("an infallible strings.Builder was called fallible: %s",
				finding.What)
		case "write":
			foundUnknownWriter = true
		}
	}
	if !foundUnknownWriter {
		t.Error("discarding fmt.Fprintf's result for an unknown io.Writer was not reported")
	}
}

// TestLAD014_ASliceCaseDoesNotInventSorting keeps a generic collection probe
// neutral about the function's ordering contract. It may preserve, sort,
// reverse, filter, or aggregate; the test must establish which, not demand one.
func TestLAD014_ASliceCaseDoesNotInventSorting(t *testing.T) {
	cases := casesForType("[]string")
	joined := make([]string, 0, len(cases)*2)
	for _, candidate := range cases {
		joined = append(joined, candidate.Shape, candidate.Why)
	}
	report := strings.Join(joined, "\n")
	if strings.Contains(report, "re-sort") ||
		strings.Contains(report, "wrong order") {
		t.Fatalf("the generic case invented a sorting contract:\n%s", report)
	}
	if !strings.Contains(report, "function's contract") {
		t.Fatalf("the order-sensitive input no longer asks for an exact contract:\n%s", report)
	}
}
