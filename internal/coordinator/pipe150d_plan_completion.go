package coordinator

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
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
			if strings.HasSuffix(file, ".go") && goFileCarriesNoWork(full) {
				missing = append(missing, file)
			}
		}
	}
	return missing
}

// planIncompleteInstruction is the send-back for an attempt whose planned
// files do not all exist yet. It demands the WHOLE ordered remainder in the
// coming turn, one write-tool call per file, leading with the first missing
// file and its step's responsibility line. Two measurements shaped this:
// pass 35 showed that an unordered menu makes the model narrate until the
// token limit, so the instruction leads with one concrete file; and rung
// 153's clock audit showed attempts averaging under one landed file while
// its attempt 7 landed three ordered writes in a single turn — batches in
// dependency order are accepted by the write guard, so asking for one file
// per attempt was paying a full codex round-trip per file for no protection.
// The instruction still shrinks as files land, which keeps the convergence
// tracker honest.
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
			"In THIS turn, write every file below, in this exact order, one "+
			"write-tool call per file. Do not plan, summarize, or discuss "+
			"first. Begin with %s.", len(missing), first)
	if what := responsibility[first]; what != "" {
		instruction += " Its step: " + what + "."
	}
	instruction += "\n\nThe files, in dependency order:\n- " +
		strings.Join(missing, "\n- ")
	return instruction +
		"\n\nThe program's behavior is judged against the acceptance examples " +
		"only after every planned file exists, so landing files is the only " +
		"work this attempt owes."
}

// goFileCarriesNoWork reports whether a Go file holds nothing beyond its
// package clause, imports, and EMPTY-BODIED functions. It subsumes
// goFileIsPackageScaffold and closes the hole rung 154 shipped through: the
// seeded entrypoint stub is `package main` plus `func main() {}` — one
// declaration, so the bare-package-clause test called it landed, the plan
// read complete, and two resumes ended "floor true" over a binary that
// printed nothing. A func with an empty body is scaffolding wearing a
// declaration.
func goFileCarriesNoWork(path string) bool {
	tree, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return false
	}
	for _, decl := range tree.Decls {
		switch typed := decl.(type) {
		case *ast.GenDecl:
			if typed.Tok != token.IMPORT {
				return false
			}
		case *ast.FuncDecl:
			if typed.Body == nil || len(typed.Body.List) > 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}
