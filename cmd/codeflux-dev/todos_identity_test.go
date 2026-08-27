package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// todoCheckboxPattern matches a task's own definition line in TODOS.md -- a
// top-level checkbox introducing an identifier -- and nothing else. Evidence
// bullets, prose, and cross-references all name identifiers too, and none of
// them declares one.
// The suffix admits the identifier shapes the file actually uses: single
// letters (PIPE-147k), double letters (PIPE-139aa, PIPE-151bg), and
// letter-digit-letter (PIPE-171v2f). The old single-optional-letter grammar
// truncated PIPE-139aa to PIPE-139a and reported 27 phantom duplicates.
var todoCheckboxPattern = regexp.MustCompile("^- \\[[ xX]\\] `([A-Za-z0-9]+-[0-9]+[a-z0-9]*)")

// TestREPO050_EveryTaskIdentifierIsDeclaredExactlyOnce is the ratchet for the
// drift REPO-050 repaired. Two shapes of it had accumulated, and neither is
// visible from any single entry:
//
// One ticket declared twice -- once open with its diagnosis, once closed with
// its resolution -- so the same work read as both finished and not started, and
// anything counting open tickets overstated by three.
//
// Two different tickets declared under one identifier, so a cross-reference to
// it ("superseded by", "sequenced behind") could not be resolved to a single
// piece of work at all.
//
// Both are cheap to introduce by appending a resolution rather than checking a
// box in place, which is exactly how they arose, and neither is visible to a
// reviewer reading the diff of one entry.
func TestREPO050_EveryTaskIdentifierIsDeclaredExactlyOnce(t *testing.T) {
	root := repositoryRootForCommandGraph(t)
	source, err := os.ReadFile(filepath.Join(root, "TODOS.md"))
	if err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(string(source), "\n")
	declarations := make(map[string][]int)
	for number, line := range lines {
		if match := todoCheckboxPattern.FindStringSubmatch(line); match != nil {
			declarations[match[1]] = append(declarations[match[1]], number+1)
		}
	}
	if len(declarations) == 0 {
		t.Fatal("no task identifiers were found; this check is examining nothing")
	}

	var repeated []string
	for identifier, at := range declarations {
		if len(at) > 1 {
			repeated = append(repeated, fmt.Sprintf("%s declared %d times, at lines %v",
				identifier, len(at), at))
		}
	}
	if len(repeated) != 0 {
		sort.Strings(repeated)
		t.Fatalf("TODOS.md declares an identifier more than once:\n  %s\n"+
			"Close a task by checking its box in place. Appending a second entry with the "+
			"resolution leaves the first one open, and reusing an identifier for different "+
			"work makes every reference to it ambiguous.",
			strings.Join(repeated, "\n  "))
	}
}
