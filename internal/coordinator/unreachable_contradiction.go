// Package coordinator: a covered line refutes the claim that nothing can
// reach it.
//
// THE RUN THAT MADE THIS NECESSARY. Ladder rung 14 (2026-08-20) produced this,
// in cmd/generated/main.go:
//
//	//codeflux:unreachable http.Server.Shutdown returns nil for the server
//	//constructed here because its handler and context are valid.
//	if runErr == nil && shutdownErr != nil {
//	        runErr = shutdownErr
//	}
//
// and, in the same run, in the same commit, this:
//
//	func TestRunReportsShutdownFailure(t *testing.T) {
//	        listener = closeFailListener{Listener: listener}
//	        if err := run(listener, http.DefaultClient, &output); err == nil {
//	                t.Fatal("shutdown failure was not returned")
//	        }
//	}
//
// The suite contains a test that drives the branch the marker says no test can
// drive, and it passes. The claim is not merely unproven -- it is disproven, by
// the run's own evidence, deterministically.
//
// Nothing noticed. markUnreachableDirectives asks whether a claim is PROVEN and
// silently drops it when it is not, which is right as far as exemption goes:
// the obligation stayed. But "unproven" and "refuted" are different findings.
// An unproven claim is a reviewer's problem. A refuted one is a false statement
// in the source, written by the model, about its own code -- and left standing
// it teaches the next run that the marker is free.
//
// WHY COVERAGE IS THE RIGHT ORACLE. The marker's claim is precisely "no test
// running in the same process executes this". The coverage profile is the
// direct measurement of that proposition over the suite that just ran. A block
// with a non-zero count is not evidence against the claim; it is the claim's
// negation, observed. There is no interpretation step and no heuristic, which
// is what makes the contradiction deterministic rather than another opinion.
//
// The check is deliberately one-directional. A zero count does NOT confirm a
// claim -- the suite may simply not have tried -- so an uncovered marker is
// left exactly where it was, unproven and non-exempting. Only execution
// refutes.
package coordinator

import (
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// refutedUnreachableClaim is one marker the suite disproved by running the
// code it describes.
type refutedUnreachableClaim struct {
	File string
	Line int
	// Reason is the claim's own text, quoted back, because the repair is
	// usually to delete a sentence that was never true rather than to change
	// any code.
	Reason string
	// ExecutedLine is the line the profile recorded running, which may be the
	// statement below the comment rather than the comment's own line.
	ExecutedLine int
	// Count is how many times it ran. Reported because "once" and "eleven
	// thousand times" read differently to someone deciding whether they
	// believe the marker was ever plausible.
	Count int
}

// Detail renders one refutation as a sentence a person can act on.
func (claim refutedUnreachableClaim) Detail() string {
	return fmt.Sprintf(
		"%s:%d claims %q, and the suite executed line %d of it %d time(s)",
		claim.File, claim.Line, claim.Reason, claim.ExecutedLine, claim.Count)
}

// refutedUnreachableClaims finds every marker the coverage profile disproves.
//
// files names the changed source the run is answerable for, in the same
// worktree-relative form attribution uses. The profile's own paths are module
// qualified, so matchingProfileFile does the reconciliation the coverage
// measurement already does -- one matcher, so a path convention change cannot
// make this check quietly stop finding anything.
func refutedUnreachableClaims(
	worktree string,
	files []string,
	blocks []coverageBlock,
) []refutedUnreachableClaim {
	if len(files) == 0 || len(blocks) == 0 {
		return nil
	}
	// Executed counts per file and line, taking the largest count when several
	// blocks cover one line: the question is whether the line ran at all, and
	// the strongest observation answers it.
	executed := map[string]map[int]int{}
	for _, block := range blocks {
		if block.Count <= 0 {
			continue
		}
		if executed[block.File] == nil {
			executed[block.File] = map[int]int{}
		}
		for line := block.StartLine; line <= block.EndLine; line++ {
			if block.Count > executed[block.File][line] {
				executed[block.File][line] = block.Count
			}
		}
	}
	coverable := map[string]map[int]bool{}
	for file, lines := range executed {
		coverable[file] = map[int]bool{}
		for line := range lines {
			coverable[file][line] = true
		}
	}

	var refuted []refutedUnreachableClaim
	for _, file := range files {
		profileFile := matchingProfileFile(coverable, file)
		if profileFile == "" {
			continue
		}
		fileSet := token.NewFileSet()
		tree, err := parser.ParseFile(fileSet,
			filepath.Join(worktree, filepath.FromSlash(file)), nil, parser.ParseComments)
		if err != nil {
			continue
		}
		for _, claim := range collectUnreachableClaims(file, fileSet, tree) {
			// The comment's own line and the line below it, matching the two
			// placements markUnreachableDirectives already accepts -- above the
			// statement, or beside it. Checking only one of them would let the
			// other placement escape the contradiction.
			for _, line := range []int{claim.Line, claim.Line + 1} {
				count := executed[profileFile][line]
				if count <= 0 {
					continue
				}
				refuted = append(refuted, refutedUnreachableClaim{
					File: claim.File, Line: claim.Line, Reason: claim.Reason,
					ExecutedLine: line, Count: count,
				})
				break
			}
		}
	}
	sort.Slice(refuted, func(i, j int) bool {
		if refuted[i].File != refuted[j].File {
			return refuted[i].File < refuted[j].File
		}
		return refuted[i].Line < refuted[j].Line
	})
	return refuted
}

// describeRefutedUnreachableClaims renders the finding for a stage that must
// fail on it, including what to do about it.
//
// The instruction is explicit about which repair is wanted, because the cheap
// repair is the wrong one: a run told only "this claim is false" can satisfy
// the gate by deleting the test. Naming the marker as the thing to remove
// closes that route.
func describeRefutedUnreachableClaims(refuted []refutedUnreachableClaim) string {
	if len(refuted) == 0 {
		return ""
	}
	rendered := make([]string, 0, len(refuted))
	for _, claim := range refuted {
		rendered = append(rendered, claim.Detail())
	}
	noun := "claim"
	if len(refuted) > 1 {
		noun = "claims"
	}
	return fmt.Sprintf(
		"%d unreachable %s in this run's own source are disproved by this run's "+
			"own tests: %s. A //codeflux:unreachable marker asserts that no test "+
			"executes the code it describes, and the coverage profile records a "+
			"test executing it. Delete the marker -- the branch is reachable and "+
			"is already covered, so the claim was never true. Do not delete or "+
			"weaken the test that reaches it.",
		len(refuted), noun, strings.Join(rendered, "; "))
}

// deleteUnreachableMarkers removes the //codeflux:unreachable marker line at
// each "file:line" location, reporting true only when EVERY named marker was
// found, verified to be a marker line, deleted, and the rewritten file still
// parses. Any miss leaves the remaining files untouched and reports false so
// the caller falls back to asking the model. The repair is host-performed
// because it is uniquely determined: the stage's own instruction is "delete
// the marker; do not delete or weaken the test", and nothing about which
// line to delete involves judgment.
func deleteUnreachableMarkers(worktree string, locations []string) bool {
	planned := make(map[string][]int)
	for _, location := range locations {
		colon := strings.LastIndex(location, ":")
		if colon <= 0 {
			return false
		}
		line, err := strconv.Atoi(location[colon+1:])
		if err != nil || line <= 0 {
			return false
		}
		planned[location[:colon]] = append(planned[location[:colon]], line)
	}
	for file, lines := range planned {
		path := filepath.Join(worktree, filepath.FromSlash(file))
		original, err := os.ReadFile(path)
		if err != nil {
			return false
		}
		content := strings.Split(string(original), "\n")
		sort.Sort(sort.Reverse(sort.IntSlice(lines)))
		for _, line := range lines {
			index := line - 1
			if index < 0 || index >= len(content) ||
				!strings.Contains(content[index], unreachableDirective) {
				return false
			}
			content = append(content[:index], content[index+1:]...)
		}
		rewritten := strings.Join(content, "\n")
		if _, parseErr := parser.ParseFile(
			token.NewFileSet(), path, rewritten, parser.ParseComments,
		); parseErr != nil {
			return false
		}
		if err := os.WriteFile(path, []byte(rewritten), 0o644); err != nil {
			return false
		}
		tracef("coverage", "deleted %d disproved %s marker(s) from %s — the "+
			"claims were false and the repair is uniquely determined",
			len(lines), unreachableDirective, file)
	}
	return true
}
