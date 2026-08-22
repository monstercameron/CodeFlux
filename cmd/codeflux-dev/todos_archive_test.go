package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// PIPE-148o. The Active sections exist so a session can find the next piece of
// open work by reading the top of the file. That stops being true the moment
// completed items are left interleaved with open ones: the first-incomplete
// rule then means reading past hundreds of closed entries, and it is how an
// identifier got re-derived while its chain still owned it.
//
// These tests hold the arrangement shut. They read TODOS.md rather than any
// source, so they fail on the document drifting, which is the only way it ever
// drifts.

const completedChainsHeading = "## Completed Chains"

var (
	todoTopHeading     = regexp.MustCompile(`^#{1,2} `)
	todoCheckedItem    = regexp.MustCompile(`^\s*- \[x\] `)
	todoArchiveHeading = regexp.MustCompile(`^### Archived from (.+)$`)
	todoIdentifier     = regexp.MustCompile("`([A-Z]+-[0-9]+[a-z]*)[^`]*`")
)

func todoLines(t *testing.T) []string {
	t.Helper()
	root := repositoryRootForTest(t)
	content, err := os.ReadFile(filepath.Join(root, "TODOS.md"))
	if err != nil {
		t.Fatalf("read TODOS.md: %v", err)
	}
	lines := strings.Split(string(content), "\n")
	for index := range lines {
		lines[index] = strings.TrimRight(lines[index], "\r")
	}
	return lines
}

// todoSections splits the document at its top-level headings.
func todoSections(lines []string) map[string][]string {
	sections := map[string][]string{}
	current := ""
	for _, line := range lines {
		if todoTopHeading.MatchString(line) {
			current = line
			sections[current] = nil
			continue
		}
		if current != "" {
			sections[current] = append(sections[current], line)
		}
	}
	return sections
}

func TestPIPE148oActiveSectionsHoldOnlyOpenItems(t *testing.T) {
	sections := todoSections(todoLines(t))
	active := 0
	for heading, body := range sections {
		if !strings.HasPrefix(heading, "## Active") {
			continue
		}
		active++
		for _, line := range body {
			if todoCheckedItem.MatchString(line) {
				t.Errorf("%q still holds a completed item, so the first incomplete "+
					"task cannot be found by reading the top of the section:\n  %s",
					heading, strings.TrimSpace(line))
			}
		}
	}
	if active == 0 {
		t.Fatal("no Active section was found, so this test would pass vacuously")
	}
}

func TestPIPE148oCompletedWorkIsArchivedRatherThanDeleted(t *testing.T) {
	sections := todoSections(todoLines(t))
	body, found := sections[completedChainsHeading]
	if !found {
		t.Fatalf("%q is missing; the Active sections were emptied with nowhere "+
			"for the completed work to have gone", completedChainsHeading)
	}
	completed := 0
	for _, line := range body {
		if todoCheckedItem.MatchString(line) {
			completed++
		}
	}
	if completed == 0 {
		t.Fatal("the archive holds no completed items, which means either nothing " +
			"was archived or the move dropped it")
	}
}

func TestPIPE148oEveryArchiveNamesARealActiveSection(t *testing.T) {
	lines := todoLines(t)
	sections := todoSections(lines)
	archives := 0
	for _, line := range lines {
		match := todoArchiveHeading.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		archives++
		// The archive heading names the section by title; the Active section
		// itself may carry a parenthetical the archive heading truncates, so
		// the match is by prefix in the direction that cannot pass by accident.
		matched := false
		for heading := range sections {
			if !strings.HasPrefix(heading, "## Active") {
				continue
			}
			if strings.HasPrefix(strings.TrimPrefix(heading, "## "), match[1]) {
				matched = true
			}
		}
		if !matched {
			t.Errorf("archive %q names no Active section that still exists; a "+
				"reader following it back finds nothing", match[1])
		}
	}
	if archives == 0 {
		t.Fatal("no archive heading was found under the Completed Chains section")
	}
}

func TestPIPE148oTheTraceabilityIndexNamesEachArchive(t *testing.T) {
	lines := todoLines(t)
	index, found := todoSections(lines)["## Plan Traceability Index"]
	if !found {
		t.Fatal("the Plan Traceability Index is missing")
	}
	indexText := strings.Join(index, "\n")
	for _, line := range lines {
		match := todoArchiveHeading.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		// The index names the Active section and where its completed work went.
		// Naming the section is what a reader follows; naming the exact heading
		// text would make the index churn on every wording change.
		if !strings.Contains(indexText, match[1]) {
			t.Errorf("the Plan Traceability Index does not name the archive for %q, "+
				"so nothing tells a reader where that section's completed work went",
				match[1])
		}
	}
}

func TestPIPE148oArchivingRelocatedRatherThanCopied(t *testing.T) {
	// A move that copied rather than moved would leave the same identifier
	// declared both in the archive and in the Active section it came from,
	// which is the exact ambiguity this arrangement exists to prevent.
	//
	// The comparison is deliberately between those two places rather than
	// across the whole document. TODOS.md carries pre-existing duplicate
	// declarations elsewhere -- REPO050 is the check that owns those -- and a
	// test that failed on them would be reporting somebody else's defect while
	// saying nothing about whether this move was clean.
	lines := todoLines(t)
	sections := todoSections(lines)
	declared := func(body []string) map[string]bool {
		found := map[string]bool{}
		for _, line := range body {
			trimmed := strings.TrimSpace(line)
			if !strings.HasPrefix(trimmed, "- [x] `") && !strings.HasPrefix(trimmed, "- [ ] `") {
				continue
			}
			if match := todoIdentifier.FindStringSubmatch(trimmed); match != nil {
				found[match[1]] = true
			}
		}
		return found
	}
	archived := declared(sections[completedChainsHeading])
	if len(archived) == 0 {
		t.Fatal("the archive declares no identifier, so this test would prove nothing")
	}
	for heading, body := range sections {
		if !strings.HasPrefix(heading, "## Active") {
			continue
		}
		for identifier := range declared(body) {
			if archived[identifier] {
				t.Errorf("%s is declared both in %q and in the archive; the move must "+
					"relocate an item, never copy it", identifier, heading)
			}
		}
	}
}
