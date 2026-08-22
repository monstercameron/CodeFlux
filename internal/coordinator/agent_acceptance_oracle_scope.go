package coordinator

import (
	"os"
	"path/filepath"
	"strings"
)

// AcceptanceOracleScope names which baseline the acceptance-oracle gate
// (PIPE-020, checkAcceptanceOracle) is entitled to claim it checked an
// example against (PIPE-120).
//
// docs/plan.md's original design describes stage 3 as "every example runs
// and fails against an empty program." That sentence was written before
// repository work existed (§27's Go-first repository profile, PIPE-046
// onward) and is not the claim this code can honestly make for a task
// received against an existing, populated repository: an example that
// already passes against a populated base revision proves nothing about the
// change, and an example that fails against a populated base revision is
// checkable and the stronger claim -- which is exactly PIPE-120's restated
// gate.
//
// checkAcceptanceOracle runs the identical check function for both cases and
// always hands it scope.worktree exactly as the run received it -- it never
// substitutes a synthetic empty directory. The two claims above happen to
// both be true of that one code path only because of what is actually inside
// the worktree each task class starts with: a brand-new program the run is
// about to write from nothing genuinely has no pre-existing source, and a
// repository task genuinely does. Without something naming which case
// applies, that agreement is an accident of which worktree each task class
// happens to receive, not a decision this code states. This type, and
// classifyAcceptanceOracleScope below, are that decision made explicit.
type AcceptanceOracleScope string

const (
	// OracleScopeEmptyProgram is docs/plan.md's original stage-3 claim, and
	// it is correct exactly when the worktree this run received holds no
	// pre-existing Go source at all: the greenfield case, a program the run
	// is about to write from nothing.
	OracleScopeEmptyProgram AcceptanceOracleScope = "empty-program"

	// OracleScopeRepository is PIPE-120's restated gate: the example is
	// checked against the BASE REVISION -- the repository exactly as this
	// run received it, unmodified by this run's own work -- not against an
	// empty program. "Empty program" is not even a coherent description of
	// what a populated repository is compared to.
	OracleScopeRepository AcceptanceOracleScope = "repository-base-revision"
)

// classifyAcceptanceOracleScope decides, from the worktree's own actual
// content, which of the two claims above checkAcceptanceOracle is entitled
// to make -- computed rather than assumed, so a repository task and a
// greenfield task are told apart on purpose rather than by which one happens
// to start with files already in it.
//
// A worktree is OracleScopeEmptyProgram only when it holds no tracked Go
// source. Anything else -- one file, a minimal frozen scaffold, a large
// repository -- is repository work: its base revision is not empty, and the
// oracle's claim has to be stated as "the base revision" rather than "an
// empty program". The walk does not descend into a directory beginning with
// "." (.git, and this pipeline's own .codeflux-* scratch directories),
// matching moduleRootIn's convention elsewhere in this package.
func classifyAcceptanceOracleScope(worktree string) AcceptanceOracleScope {
	hasSource := false
	_ = filepath.WalkDir(worktree, func(path string, entry os.DirEntry, err error) error {
		if err != nil || hasSource {
			return nil
		}
		if entry.IsDir() {
			if path != worktree && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(entry.Name(), ".go") {
			hasSource = true
		}
		return nil
	})
	if hasSource {
		return OracleScopeRepository
	}
	return OracleScopeEmptyProgram
}

// baselineDescription states, in one sentence, what an oracle at this scope
// is checked against -- the restatement PIPE-120 requires exist in code
// rather than only in commentary, or in docs/plan.md's now-superseded
// stage-3 row.
func (scope AcceptanceOracleScope) baselineDescription() string {
	switch scope {
	case OracleScopeRepository:
		return "the base revision: the repository exactly as this run " +
			"received it, before any of this run's own work"
	case OracleScopeEmptyProgram:
		return "an empty program: no pre-existing Go source exists in the " +
			"worktree this run received"
	default:
		return "an unrecognised oracle scope"
	}
}
