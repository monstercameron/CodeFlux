package coordinator

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// P2: resolve a generic capability to what is actually bound to it.
//
// `io.Writer.emit` says a function writes somewhere. What a run needs when a
// branch is uncovered is whether the capability can be SUBSTITUTED, because
// that decides whether "write a test" is possible at all.

func bindingsOf(t *testing.T, source, name string) []capabilityBinding {
	t.Helper()
	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(fileSet, "main.go", source, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	for _, declaration := range tree.Decls {
		function, ok := declaration.(*ast.FuncDecl)
		if ok && function.Name.Name == name {
			return resolveCapabilityBindings(function)
		}
	}
	t.Fatalf("no function %q", name)
	return nil
}

// TestRung145sShutdownBranchIsNotDrivable is the case that cost 89 minutes.
//
// `server` is constructed inside `run`, so no caller can make Shutdown fail and
// no test can reach the error branch. Every attempt that tried to cover it was
// spending on an impossible ask.
func TestRung145sShutdownBranchIsNotDrivable(t *testing.T) {
	bindings := bindingsOf(t, `package main

import (
	"context"
	"io"
	"net/http"
)

func run(output io.Writer) error {
	server := &http.Server{}
	if _, err := output.Write(nil); err != nil {
		return err
	}
	if err := server.Shutdown(context.Background()); err != nil {
		return err
	}
	return nil
}
`, "run")

	origins := map[string]capabilityOrigin{}
	for _, binding := range bindings {
		origins[binding.Name] = binding.Origin
	}
	if origins["output"] != capabilityInjected {
		t.Fatalf("output = %q, want injected: it is a parameter", origins["output"])
	}
	if origins["server"] != capabilityConstructed {
		t.Fatalf("server = %q, want constructed: it is built inside run", origins["server"])
	}

	advice := describeUncoverableCapability(bindings)
	if !strings.Contains(advice, "server") {
		t.Fatalf("advice = %q, want it to name the value that cannot be substituted", advice)
	}
	if !strings.Contains(advice, "capability the caller supplies") {
		t.Fatalf("advice = %q, want it to say what to change", advice)
	}
	if strings.Contains(advice, "output") {
		t.Fatalf("advice = %q, want it to leave the injectable capability alone", advice)
	}
}

// TestAFullyInjectedFunctionGetsNoAdvice.
//
// A hint that fires on every function stops being read. When every capability
// is substitutable, an uncovered branch is an ordinary missing test and the
// analysis has nothing to add.
func TestAFullyInjectedFunctionGetsNoAdvice(t *testing.T) {
	bindings := bindingsOf(t, `package main

import "io"

func emit(output io.Writer, source io.Reader) error {
	if _, err := source.Read(nil); err != nil {
		return err
	}
	_, err := output.Write(nil)
	return err
}
`, "emit")
	if len(bindings) != 2 {
		t.Fatalf("bindings = %#v, want both parameters", bindings)
	}
	for _, binding := range bindings {
		if !binding.Substitutable() {
			t.Errorf("%s is not substitutable, but it is a parameter", binding.Name)
		}
	}
	if advice := describeUncoverableCapability(bindings); advice != "" {
		t.Fatalf("advice = %q, want silence when everything can be substituted", advice)
	}
}

// TestAPackageLevelCapabilityIsAlsoFixed: os.Stdout is the same problem wearing
// a different shape -- every caller gets the same one.
func TestAPackageLevelCapabilityIsAlsoFixed(t *testing.T) {
	bindings := bindingsOf(t, `package main

import "os"

func emit() error {
	_, err := os.Stdout.Write(nil)
	return err
}
`, "emit")
	if len(bindings) != 1 || bindings[0].Origin != capabilityPackageLevel {
		t.Fatalf("bindings = %#v, want one package-level capability", bindings)
	}
	if bindings[0].Substitutable() {
		t.Fatal("os.Stdout was reported substitutable")
	}
	if advice := describeUncoverableCapability(bindings); advice == "" {
		t.Fatal("a package-level capability produced no advice")
	}
}

// TestAdviceNamesOnlyCapabilitiesOnTheUncoveredLines.
//
// The first version reported every non-parameter receiver anywhere in a file
// that had an uncovered line. On rung 145 it produced "mux (http.NewServeMux)
// in newServer, response.Body in request" — neither related to the uncovered
// branches. A hint that names the wrong value is worse than silence: it asks
// the model to restructure working code and spends an attempt doing it.
func TestAdviceNamesOnlyCapabilitiesOnTheUncoveredLines(t *testing.T) {
	worktree := t.TempDir()
	source := `package main

import (
	"context"
	"net/http"
)

func newServer() *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("/", nil)
	return mux
}

func stop(server *http.Server) error {
	if err := server.Shutdown(context.Background()); err != nil {
		return err
	}
	return nil
}
`
	writeCapabilityFixture(t, worktree, "main.go", source)

	// Only the Shutdown line is uncovered. `mux` is a non-parameter receiver in
	// the same file and must not be mentioned.
	advice := uncoverableCapabilityAdvice(worktree, []string{"main.go:15"})
	if strings.Contains(advice, "mux") {
		t.Fatalf("advice = %q, want it silent about a capability on a covered line", advice)
	}

	// And a file whose uncovered line touches no fixed capability says nothing.
	if quiet := uncoverableCapabilityAdvice(worktree, []string{"main.go:10"}); quiet != "" {
		if strings.Contains(quiet, "server") {
			t.Fatalf("advice = %q, want no mention of an unrelated function", quiet)
		}
	}
}

func writeCapabilityFixture(t *testing.T, directory, name, source string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(directory, name), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
}
