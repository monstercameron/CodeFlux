package coordinator

import (
	"os"
	"path/filepath"
	"testing"
)

// A parsed entry point, not only a hand-built producedFunction fixture, must
// retain os.Exit as evidence that it reports failure to its caller.
func TestParsedMainWithOSExitClearsFailureHandlingDebt(t *testing.T) {
	directory := t.TempDir()
	source := `package main

import (
	"fmt"
	"os"
)

func run() error { return fmt.Errorf("failed") }

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
`
	if err := os.WriteFile(filepath.Join(directory, "main.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	functions, err := parseProducedFunctions(directory, []string{"main.go"})
	if err != nil {
		t.Fatal(err)
	}
	for _, finding := range findUnhandledFailures(functions) {
		if finding.Where == "main" {
			t.Fatalf("parsed main that reports and exits was faulted: %+v", finding)
		}
	}
}
