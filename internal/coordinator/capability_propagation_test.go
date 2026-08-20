package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"
)

// P2: resolve a generic io.Writer through to the concrete capability the
// program binds to it.
//
// The fixture is rung 14's actual shape, three hops long, because that is what
// defeated the per-function scan: main names os.Stdout and does not write, run
// neither names nor writes, writeProbe writes through a parameter.

func parseCapabilityFixture(t *testing.T, source string) (map[string]*ast.File, map[string]map[string]string) {
	t.Helper()
	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(fileSet, "main.go", source, 0)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]*ast.File{"main.go": tree},
		map[string]map[string]string{"main.go": importMap(tree)}
}

const threeHopStdoutProgram = `package main

import (
	"fmt"
	"io"
	"os"
)

func writeProbe(output io.Writer, status int, body string) error {
	line := fmt.Sprintf("%d %s\n", status, body)
	_, err := output.Write([]byte(line))
	return err
}

func run(output io.Writer) error {
	return writeProbe(output, 200, "ok")
}

func main() {
	if err := run(os.Stdout); err != nil {
		os.Exit(1)
	}
}
`

// TestAnInjectedWriterResolvesToStdoutThreeCallsAway is the P2 case.
func TestAnInjectedWriterResolvesToStdoutThreeCallsAway(t *testing.T) {
	files, imports := parseCapabilityFixture(t, threeHopStdoutProgram)
	resolved := resolveProcessStreamCapabilities(files, imports)
	if len(resolved) != 1 {
		t.Fatalf("resolved = %+v, want the stdout binding found", resolved)
	}
	binding := resolved[0]
	if binding.Capability != "stdout.write" {
		t.Fatalf("capability = %q, want stdout.write", binding.Capability)
	}
	if binding.Concrete != "os.Stdout" {
		t.Fatalf("concrete = %q, want os.Stdout", binding.Concrete)
	}
	if binding.Function != "run" || binding.Parameter != "output" {
		t.Fatalf("binding lands at %s(%s), want run(output)", binding.Function, binding.Parameter)
	}
	described := describePropagatedCapabilities(resolved)
	if len(described) != 1 || !strings.Contains(described[0], "os.Stdout") ||
		!strings.Contains(described[0], "run") {
		// The reader needs to be told where the write actually is; the whole
		// point is that it is not next to os.Stdout.
		t.Fatalf("described = %v, want it to name the concrete value and where it lands", described)
	}
}

// TestTheFixpointIsWhatCarriesItThroughTheMiddleHop.
//
// Seeding alone finds writeProbe's parameter. Without propagation, run's
// parameter is never marked, and main's os.Stdout binds to nothing — which is
// exactly the state the report was in before.
func TestTheFixpointIsWhatCarriesItThroughTheMiddleHop(t *testing.T) {
	files, imports := parseCapabilityFixture(t, threeHopStdoutProgram)
	uses := parameterCapabilityUses(files, imports)
	if uses[parameterPosition{Function: "writeProbe", Index: 0}] != capabilityUsedForWrite {
		t.Fatal("the direct use was not seeded")
	}
	if uses[parameterPosition{Function: "run", Index: 0}] != capabilityUsedForWrite {
		t.Fatal("the middle hop was not propagated; the fixpoint is not running")
	}
}

// TestStderrAndStdinResolveSeparately. Three primitives, not one: a program
// that writes diagnostics is doing something different from one that writes
// output, and the report has to keep them apart.
func TestStderrAndStdinResolveSeparately(t *testing.T) {
	source := `package main

import (
	"fmt"
	"io"
	"os"
)

func emit(w io.Writer, message string) { fmt.Fprintln(w, message) }

func consume(r io.Reader) ([]byte, error) { return io.ReadAll(r) }

func main() {
	emit(os.Stderr, "starting")
	if _, err := consume(os.Stdin); err != nil {
		os.Exit(1)
	}
}
`
	files, imports := parseCapabilityFixture(t, source)
	found := map[string]bool{}
	for _, binding := range resolveProcessStreamCapabilities(files, imports) {
		found[binding.Capability] = true
	}
	if !found["stderr.write"] {
		t.Fatal("a writer bound to os.Stderr was not resolved")
	}
	if !found["stdin.read"] {
		t.Fatal("a reader bound to os.Stdin was not resolved")
	}
	if found["stdout.write"] {
		t.Fatal("a capability the program does not have was reported")
	}
}

// TestAMismatchedUseIsNotACapability. os.Stdout arriving where the callee
// reads is more likely a defect than a capability, and reporting it as one
// would put a write on a program that never writes.
func TestAMismatchedUseIsNotACapability(t *testing.T) {
	source := `package main

import (
	"io"
	"os"
)

func consume(r io.Reader) ([]byte, error) { return io.ReadAll(r) }

func main() {
	if _, err := consume(os.Stdout); err != nil {
		os.Exit(1)
	}
}
`
	files, imports := parseCapabilityFixture(t, source)
	if resolved := resolveProcessStreamCapabilities(files, imports); len(resolved) != 0 {
		t.Fatalf("resolved = %+v, want a read of os.Stdout reported as nothing", resolved)
	}
}

// TestNothingIsInventedWithoutASyntacticPath. The analysis is allowed to miss
// a binding; it is not allowed to fabricate one. A parameter nothing is bound
// to, and a stream nothing is passed to, must both come back empty.
func TestNothingIsInventedWithoutASyntacticPath(t *testing.T) {
	source := `package main

import (
	"fmt"
	"io"
	"os"
)

func emit(w io.Writer, message string) { fmt.Fprintln(w, message) }

func main() {
	var buffer io.Writer
	emit(buffer, "nothing concrete here")
	_ = os.Stdout
}
`
	files, imports := parseCapabilityFixture(t, source)
	if resolved := resolveProcessStreamCapabilities(files, imports); len(resolved) != 0 {
		t.Fatalf("resolved = %+v, want no capability without a binding", resolved)
	}
}

// TestPositionalParametersAreCountedOneByOne. `func f(a, b io.Writer, c int)`
// is three positions, not two. Getting this wrong binds an argument to the
// wrong parameter, which is how a correct analysis reports a wrong answer.
func TestPositionalParametersAreCountedOneByOne(t *testing.T) {
	source := `package main

import (
	"fmt"
	"io"
	"os"
)

func pair(first, second io.Writer, count int) {
	fmt.Fprintln(second, count)
}

func main() {
	pair(nil, os.Stdout, 1)
}
`
	files, imports := parseCapabilityFixture(t, source)
	uses := parameterCapabilityUses(files, imports)
	if _, seeded := uses[parameterPosition{Function: "pair", Index: 0}]; seeded {
		t.Fatal("the unused first parameter was marked as a capability")
	}
	if uses[parameterPosition{Function: "pair", Index: 1}] != capabilityUsedForWrite {
		t.Fatal("the second of two names in one field was not counted as its own position")
	}
	resolved := resolveProcessStreamCapabilities(files, imports)
	if len(resolved) != 1 || resolved[0].Parameter != "second" {
		t.Fatalf("resolved = %+v, want os.Stdout bound to `second`", resolved)
	}
}
