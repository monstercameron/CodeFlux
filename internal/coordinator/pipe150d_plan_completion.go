package coordinator

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
)

// Plan completion before behavioral judgment (PIPE-150d).
//
// The acceptance gate used to judge every attempt regardless of whether the
// plan's files existed yet. Under a degraded sequential plan whose entrypoint
// is emitted last, that made every acceptance verdict before the last step
// unwinnable by construction: pass 30 of rung 151 spent seven acceptance
// verdicts over ~17 minutes before main.go existed, and the first patch after
// reaching the duty-bearing step produced the exact transcript. Each of those
// verdicts also spent a full provider round telling the model its output was
// wrong when the true gap was a file the plan had not reached.
//
// So acceptance is deferred until every planned write step has landed once —
// meaning every file a material-edit step declares exists in the worktree.
// Until then the attempt is sent back with the exact missing list, which is
// the instruction the run can actually act on. Step order stops mattering to
// acceptance at all, which is why this supersedes reordering the plan
// (PIPE-150a): a fix at the judgment is total where a fix at the emission
// still depends on every emitter agreeing.
//
// "Landed once" means the file exists AND is more than a package scaffold.
// Existence alone is not landing: materializePlannedLayout seeds every
// planned Go file as a package-clause-only scaffold before the first model
// turn — rung 151 pass 31's stage audit showed a binary that built and
// printed nothing, because a stub main "exists" from minute zero. The
// scaffold test is goFileIsPackageScaffold, the same judgment the write
// guard's unmaterializedPrerequisite refusal already uses, so "landed" here
// and "still only a package scaffold" there cannot drift apart. A non-Go
// planned file has no scaffold form, so for it existence is landing. A file
// that was written and later rewritten is still landed; the assembly and
// test gates still run first on every attempt, because a compiler diagnostic
// about a file that does exist is feedback worth having before the next file
// is written.

// unlandedPlanFiles names every file a material-edit plan step declares that
// has not landed in the worktree yet, in plan order, without duplicates.
func unlandedPlanFiles(worktree string, steps []agentloop.PlanStep) []string {
	var missing []string
	seen := map[string]bool{}
	for _, step := range steps {
		if !step.MaterialEdit {
			continue
		}
		for _, file := range step.ExpectedFiles {
			if seen[file] {
				continue
			}
			seen[file] = true
			full := filepath.Join(worktree, filepath.FromSlash(file))
			if _, err := os.Stat(full); err != nil {
				missing = append(missing, file)
				continue
			}
			if strings.HasSuffix(file, ".go") && goFileIsPackageScaffold(full) {
				missing = append(missing, file)
			}
		}
	}
	return missing
}

// planIncompleteInstruction is the send-back for an attempt whose planned
// files do not all exist yet. It names ONE file to write in the next turn —
// the first unlanded one, with its step's own responsibility line — and
// lists the rest as later work. Pass 35's log decided that shape: handed
// the whole missing list, the model narrated plans until the per-round
// token limit ended the attempt, twice, while every turn that named itself
// a single concrete file wrote it successfully. The instruction still
// shrinks as files land, which keeps the convergence tracker honest: a run
// making progress produces a changing instruction, a run writing nothing
// repeats it verbatim and earns its escalation.
func planIncompleteInstruction(missing []string, steps []agentloop.PlanStep) string {
	responsibility := map[string]string{}
	for _, step := range steps {
		for _, file := range step.ExpectedFiles {
			if responsibility[file] == "" {
				responsibility[file] = strings.TrimSpace(step.SummaryRedacted)
			}
		}
	}
	first := missing[0]
	instruction := fmt.Sprintf(
		"the plan is not complete yet: %d planned file(s) are missing or are "+
			"still empty package scaffolds.\n\n"+
			"Write %s NOW, in this turn, as one write-tool call carrying its "+
			"complete content. Do not plan, summarize, or discuss other files "+
			"first.", len(missing), first)
	if what := responsibility[first]; what != "" {
		instruction += " Its step: " + what + "."
	}
	if len(missing) > 1 {
		instruction += "\n\nAfter it lands, the remaining files in order:\n- " +
			strings.Join(missing[1:], "\n- ")
	}
	return instruction +
		"\n\nThe program's behavior is judged against the acceptance examples " +
		"only after every planned file exists, so landing files is the only " +
		"work this attempt owes."
}
