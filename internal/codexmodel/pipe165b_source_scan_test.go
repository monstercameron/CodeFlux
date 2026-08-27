package codexmodel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// packageSourceMentions returns every non-test file in this package whose
// source mentions the given text.
//
// A source scan rather than a type-level assertion because what is being
// forbidden is a CALL that does not exist yet. There is no symbol to assert
// against: the rule is that nobody adds one, and the only thing that can hold
// that line is something reading the package the way a reviewer would.
func packageSourceMentions(t *testing.T, text string) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read the package directory: %v", err)
	}
	var hits []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasSuffix(name, "_test.go") {
			continue
		}
		source, readErr := os.ReadFile(filepath.Join(".", name))
		if readErr != nil {
			t.Fatalf("read %s: %v", name, readErr)
		}
		// Comments are where this package EXPLAINS the rule, so a mention
		// inside one is the rule being documented rather than broken. Only
		// code counts.
		for _, line := range strings.Split(string(source), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(line, text) {
				hits = append(hits, name)
				break
			}
		}
	}
	return hits
}
