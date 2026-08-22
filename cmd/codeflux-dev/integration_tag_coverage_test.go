package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// PIPE-147q and PIPE-147t. The `integration` build tag was a separation that
// existed only on paper: nineteen test files carried it -- including the
// full-schema internal/storage/migrate_test.go and the recovery suites -- and
// no workflow ever compiled the tag, so none of them ran in CI anywhere. The
// pre-commit hook meanwhile carried a comment asserting that no file used the
// tag at all, which had been false for a long time.
//
// Both halves are the same failure: a claim about the suite that nothing
// checked. These tests check it. They deliberately count the files rather than
// asserting a fixed list, so adding a tagged file keeps the claims honest
// instead of quietly widening the gap again.

// selectsIntegrationTag reports whether a Go source file carries a real
// `//go:build integration` constraint.
//
// It reads only the header -- everything before the package clause -- because
// a build constraint is only a constraint there. This file itself is the
// reason: it mentions the directive inside a string literal, and a naive
// substring search over the whole source counts it, which is a miscount that
// then fails the very claim the search exists to verify.
func selectsIntegrationTag(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "package ") {
			return false
		}
		if !strings.HasPrefix(trimmed, "//go:build") {
			continue
		}
		for _, term := range strings.Fields(strings.TrimPrefix(trimmed, "//go:build")) {
			if term == "integration" {
				return true
			}
		}
	}
	return false
}

// countIntegrationTaggedFiles counts TRACKED Go files whose build constraint
// selects the `integration` tag.
//
// Tracked, not "every file on disk", and the distinction is the whole point.
// The comment this count backs describes what CI compiles, and CI compiles the
// commit — so an untracked file another lane happens to have in its worktree is
// not part of the number. Counting the worktree instead made the comment true
// only on the machine that wrote it: a commit scoped to this ticket's own paths
// landed the count two too high, because two of the files it had counted were
// somebody else's in-flight work that was never going to be in the commit.
//
// It also made this test fail for any lane that merely CREATED a tagged file,
// which is how a check that nobody caused and nobody can fix gets deleted.
func countIntegrationTaggedFiles(t *testing.T, root string) int {
	t.Helper()
	tracked, err := trackedFiles(context.Background(), root)
	if err != nil {
		t.Fatalf("list tracked files: %v", err)
	}
	count := 0
	for _, relative := range tracked {
		if !strings.HasSuffix(relative, ".go") {
			continue
		}
		source, err := os.ReadFile(filepath.Join(root, relative))
		if err != nil {
			// A tracked path that cannot be read is a broken worktree, not a
			// file to skip quietly: skipping would undercount and the comment
			// would be "corrected" to a number that is wrong.
			t.Fatalf("read tracked %s: %v", relative, err)
		}
		if selectsIntegrationTag(string(source)) {
			count++
		}
	}
	return count
}

// TestPIPE147q_TheIntegrationTagIsCompiledBySomeWorkflow is the substance of
// the ticket: it does not care which workflow runs the tagged suite, only that
// one does. Deleting the dev-pass step without adding an equivalent elsewhere
// fails here.
func TestPIPE147q_TheIntegrationTagIsCompiledBySomeWorkflow(t *testing.T) {
	root := repositoryRootForCommandGraph(t)
	workflows, err := os.ReadDir(filepath.Join(root, ".github", "workflows"))
	if err != nil {
		t.Fatalf("read workflows: %v", err)
	}
	var running []string
	for _, entry := range workflows {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".yml") {
			continue
		}
		source, err := os.ReadFile(filepath.Join(root, ".github", "workflows", entry.Name()))
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		if strings.Contains(string(source), "codeflux-dev test-integration") {
			running = append(running, entry.Name())
		}
	}
	if len(running) == 0 {
		t.Fatalf("no workflow runs `codeflux-dev test-integration`; the %d files behind "+
			"`//go:build integration` are compiled nowhere automatic",
			countIntegrationTaggedFiles(t, root))
	}
}

// TestPIPE147q_TheTaggedSuiteRunsSeparatelyFromTheDefaultSuite holds the shape
// the M22 gate constrains. The default suite must stay a plain `./...`, which
// is exactly why the tagged files need a step of their own; folding the tag
// into test-fast would satisfy this ticket by breaking that gate.
func TestPIPE147q_TheTaggedSuiteRunsSeparatelyFromTheDefaultSuite(t *testing.T) {
	root := repositoryRootForCommandGraph(t)
	commands, err := os.ReadFile(filepath.Join(root, "cmd", "codeflux-dev", "test_commands.go"))
	if err != nil {
		t.Fatalf("read test commands: %v", err)
	}
	if !strings.Contains(string(commands), `"test", "-tags=integration", "./..."`) {
		t.Fatal("test-integration no longer selects the integration tag")
	}
	main, err := os.ReadFile(filepath.Join(root, "cmd", "codeflux-dev", "main.go"))
	if err != nil {
		t.Fatalf("read dispatch: %v", err)
	}
	if !strings.Contains(string(main), `case "test-integration":`) {
		t.Fatal("codeflux-dev no longer dispatches test-integration")
	}
	// And the default suite is still tagless, so the two really are different
	// selections rather than the same one run twice under two names.
	if strings.Contains(string(commands), `"test-fast"`) &&
		strings.Contains(string(commands), `"test-fast", "-tags=integration"`) {
		t.Fatal("test-fast now carries the integration tag; the M22 gate requires it to stay plain")
	}
}

// TestPIPE147t_ThePreCommitCommentCountsTheTaggedFilesCorrectly is the whole
// of PIPE-147t, made permanent. The hook's behaviour is unchanged; the claim
// in its comment is what was wrong, and a comment nothing checks is how it got
// that way.
func TestPIPE147t_ThePreCommitCommentCountsTheTaggedFilesCorrectly(t *testing.T) {
	root := repositoryRootForCommandGraph(t)
	hook, err := os.ReadFile(filepath.Join(root, ".githooks", "pre-commit"))
	if err != nil {
		t.Fatalf("read .githooks/pre-commit: %v", err)
	}
	source := string(hook)

	// The superseded claim must not come back.
	for _, stale := range []string{
		"no file currently carries that tag",
		"no file carries that tag",
	} {
		if strings.Contains(strings.ToLower(source), stale) {
			t.Fatalf("the pre-commit comment still claims %q", stale)
		}
	}

	match := regexp.MustCompile(`(?i)\b(nineteen|twenty|twenty-one|twenty-two|[0-9]+) test files?\s*\n?#?\s*carry that tag`).FindStringSubmatch(source)
	if match == nil {
		t.Fatal("the pre-commit comment no longer states how many files carry the integration tag")
	}
	words := map[string]int{
		"nineteen": 19, "twenty": 20, "twenty-one": 21, "twenty-two": 22,
	}
	claimed, ok := words[strings.ToLower(match[1])]
	if !ok {
		parsed, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatalf("cannot read the claimed count %q", match[1])
		}
		claimed = parsed
	}
	actual := countIntegrationTaggedFiles(t, root)
	if claimed != actual {
		t.Fatalf(
			"the pre-commit comment claims %d files carry `//go:build integration` but %d do; "+
				"correct the comment (hook behaviour is unaffected)",
			claimed, actual,
		)
	}
}
