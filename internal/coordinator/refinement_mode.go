package coordinator

import (
	"os"
	"strings"
)

// Essential-only refinement (PIPE-149aa).
//
// WHAT THIS CHANGES. With CODEFLUX_REFINEMENT=essential, the refinement loop
// stops asking for the two quality categories that are pure code-shape:
// completeness (a test naming every function, a doc comment on every function,
// tangle splitting) and contracts (a source-declared semantic contract on
// every produced function). Everything that establishes the program IS RIGHT
// is untouched: the build, the project's own test suite, the acceptance
// examples' byte-exact match, regression rejection between attempts, and every
// check the ladder applies to the finished binary.
//
// WHY. Both categories were measured stalling programs that were already
// correct. On 2026-08-22, runs 25 and 26 of rung 151 each produced a five-
// package program whose binary printed the exact eleven-line transcript with
// zero stderr and whose every package's tests passed -- and then spent attempt
// after attempt (26 reached attempt 12 and an escalation to Sol-high) being
// sent back for "1 function(s) have no test ... 11 produced non-entrypoint
// function(s) have no source-declared semantic contract: NewHandler, Run,
// ServeHTTP, login...". Neither run reached a terminal state before the
// operational window closed; the correct program was thrown away with the
// attempt both times. The operator's direction is explicit that this is the
// trade: the pipeline must not stall on polish -- "later we will work on
// perfection".
//
// WHAT IS LOST, SAID PLAINLY. Programs delivered under this setting may carry
// undocumented and individually-untested functions. That is deferred quality,
// not deferred correctness, and it is a setting rather than a default so the
// strict path is what an unconfigured run gets.
const refinementModeEnvironment = "CODEFLUX_REFINEMENT"

// refinementEssentialOnly reports whether the quality categories are skipped.
// Anything other than an explicit "essential" keeps them, including a typo:
// misconfiguration must fall into the strict path.
func refinementEssentialOnly() bool {
	return strings.EqualFold(
		strings.TrimSpace(os.Getenv(refinementModeEnvironment)), "essential")
}
