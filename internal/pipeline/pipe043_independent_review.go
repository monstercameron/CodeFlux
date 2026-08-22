package pipeline

import (
	"errors"
	"fmt"
)

// PIPE-043. The independent-review stage (conceptually beside adversarial,
// stage 31, "Phase F: verification depth"; appended as 65 — see
// StageIndependentReview's own comment in stages.go) requires a reviewer
// with no hand in writing the code to evaluate the diff against the
// specification rather than against the implementation, with three
// properties this file makes structural rather than merely documented:
//
//  1. The reviewer's LINEAGE must be independent of the diff's own
//     authorship. This composes directly with the lineage machinery
//     PIPE-098/PIPE-101 already built in
//     internal/storage/adversarial_review_repository.go rather than
//     declaring a second, competing notion of independence — see
//     IndependentReviewLineage's own doc comment below for why this
//     package cannot import that one directly and how the two are kept
//     from drifting apart anyway.
//  2. The reviewer's BASIS must be the specification, not the
//     implementation. A reviewer that judges the diff against itself — its
//     own comments, its own derived helper functions' behaviour — has
//     nothing independent to compare against and cannot discover that the
//     implementation itself is what is wrong. See IndependentReviewBasis.
//  3. The round loop that resolves findings has NO ROUND CAP. See
//     RunIndependentReviewRounds' own doc comment for the design this
//     resolves against AGENTS.md's ban on unbounded retries: rounds are
//     bounded by PROGRESS — findings actually closing — not by a fixed
//     count, and a round that closes nothing terminates immediately for a
//     stated reason rather than looping forever or being cut off early by
//     an arbitrary limit.
//
// A fourth property is deliberately absent from this file rather than
// enforced by it: there is no setting anywhere in this package, or in
// Settings (settings.go), that can turn stage 65 off. docs/plan.md §22 is
// explicit that "the router... may not trade away a required test,
// reviewer, obligation, or security check for lower cost", and PIPE-102 is
// separately removing AdversarialReview as exactly that kind of switch for
// exactly that reason. The repository's own stated preference is to make a
// wrong state UNREPRESENTABLE rather than to validate a field that could
// hold it — so RunIndependentReviewRounds below takes no Settings value, no
// boolean toggle, and no override of any kind: there is no field to set
// that could reach it, which is a stronger guarantee than a check that
// would refuse a false one.

// IndependentReviewLineage names where an independent review's criteria
// came from (PIPE-043; docs/plan.md §31 "Influence Lineage": "descendants
// of a pattern do not independently confirm their ancestor... independent
// confirmation must come from episodes never exposed to that lineage").
//
// This carries the identical two string values internal/storage's
// AdversarialReviewLineage already declares
// (adversarial_review_repository.go, PIPE-101) rather than inventing a
// second lineage vocabulary. internal/pipeline cannot import
// internal/storage to reuse that type directly — storage already imports
// pipeline (for Number and the stage vocabulary), and Go refuses the
// resulting import cycle — so the correspondence is proven by a test that
// can see both packages, TestPIPE043_LineageStringsMatchStorage in
// internal/coordinator, rather than merely asserted in this comment.
type IndependentReviewLineage string

const (
	// IndependentReviewLineageIndependentCritic is the only lineage this
	// stage accepts: a reviewer whose criteria were derived from the
	// specification and the diff, not from the same run's own
	// implementer.
	IndependentReviewLineageIndependentCritic IndependentReviewLineage = "independent-critic"
	// IndependentReviewLineageAuthorDerived is refused. Its own named
	// constant exists for the same reason
	// storage.AdversarialReviewLineageAuthorDerived's does: the refusal
	// needs something concrete to say no to, rather than merely omitting a
	// value nobody would think to pass anyway.
	IndependentReviewLineageAuthorDerived IndependentReviewLineage = "author-derived"
)

// IndependentReviewBasis names what an independent review actually
// evaluated the diff against.
type IndependentReviewBasis string

const (
	// IndependentReviewBasisSpecification is the PIPE-043-required basis:
	// the review reads the specification's own artifacts — contracts
	// (stage 5), data model (stage 44), threat model (stage 46) — and the
	// diff, and judges the diff against what the specification promised.
	IndependentReviewBasisSpecification IndependentReviewBasis = "specification"
	// IndependentReviewBasisImplementation is refused: a review that reads
	// the implementation as its own ground truth cannot discover that the
	// implementation itself disagrees with what was asked for.
	IndependentReviewBasisImplementation IndependentReviewBasis = "implementation"
)

// ErrIndependentReviewLineageNotIndependent is returned when a review's
// lineage is not IndependentReviewLineageIndependentCritic — a reviewer
// whose criteria trace back to the diff's own author.
//
// A distinct sentinel from ErrIndependentReviewNotFromSpecification below,
// deliberately: the two name different, independently reproducible
// failures (who judged it, versus what they judged it against), and a
// caller needs to tell them apart to report which requirement PIPE-043
// actually failed.
var ErrIndependentReviewLineageNotIndependent = errors.New(
	"a review whose lineage traces to the diff's own author is not an " +
		"independent review and cannot satisfy stage 65")

// ErrIndependentReviewNotFromSpecification is returned when a review's
// basis is IndependentReviewBasisImplementation rather than
// IndependentReviewBasisSpecification — a reviewer judging the diff against
// itself rather than against what was specified.
var ErrIndependentReviewNotFromSpecification = errors.New(
	"a review that evaluates the diff against the implementation rather " +
		"than the specification cannot satisfy stage 65")

// IndependentReviewer identifies who is performing one review and how, both
// properties fixed for the whole review rather than re-declared per round:
// a reviewer that starts reading the specification and switches to reading
// the implementation partway through is not doing this stage's job for any
// of its rounds, and a reviewer's authorship does not change between one
// round and the next.
type IndependentReviewer struct {
	Lineage IndependentReviewLineage
	Basis   IndependentReviewBasis
}

// IndependentReviewRoundResult is what one round of review established: how
// many findings remain open once this round's raising and resolving are
// accounted for, and — purely informational, not read by the stop decision
// below — how many new findings this round raised.
type IndependentReviewRoundResult struct {
	// StillOpen is the count of findings open after this round: raised by
	// this round or any earlier one, and not yet resolved.
	StillOpen int
	// Raised is how many findings this round raised, kept for the caller's
	// own evidence and reporting; RunIndependentReviewRounds' progress
	// decision is made from StillOpen alone.
	Raised int
}

// IndependentReviewRoundFunc runs one round of independent review, numbered
// from 1, and reports what that round established.
type IndependentReviewRoundFunc func(round int) (IndependentReviewRoundResult, error)

// IndependentReviewStopReason names why the round loop stopped, so a
// caller — and a reader of the evidence this stage produces — can tell
// "finished because it succeeded" from "finished because it stalled" rather
// than seeing only that the loop, eventually, stopped.
type IndependentReviewStopReason string

const (
	// IndependentReviewStopAllResolved: every finding the review raised,
	// across every round, is now resolved. The unconditional case docs/
	// plan.md §22 states: "every finding... resolved".
	IndependentReviewStopAllResolved IndependentReviewStopReason = "every finding is resolved"
	// IndependentReviewStopNoProgress: a round left at least as many
	// findings open as the round before it — no fixed count was reached;
	// the round genuinely closed nothing. This is the honest resolution of
	// AGENTS.md's ban on unbounded retries: the loop does not stop because
	// it ran out of attempts, it stops because the attempt it just made
	// accomplished nothing, which is a fact about the work rather than
	// about a counter.
	IndependentReviewStopNoProgress IndependentReviewStopReason = "a round resolved nothing while findings remained open"
)

// IndependentReviewRound is one round's recorded outcome, kept alongside
// its number so the full round-by-round history can be reported as
// evidence rather than collapsed into only the final count.
type IndependentReviewRound struct {
	Number    int
	StillOpen int
	Raised    int
}

// IndependentReviewResult is what running the round loop to a stop
// produced.
type IndependentReviewResult struct {
	Rounds []IndependentReviewRound
	Stop   IndependentReviewStopReason
}

// RunIndependentReviewRounds performs PIPE-043's stage: it refuses a
// reviewer whose lineage or basis disqualifies it before any round runs,
// then runs round after round with NO ROUND CAP, calling run(1), run(2),
// run(3)... for as long as each round leaves strictly fewer findings open
// than the round before it left. It stops — always for a stated reason,
// never silently — the moment every finding is resolved
// (IndependentReviewStopAllResolved) or a round fails to shrink the
// open-findings count at all (IndependentReviewStopNoProgress).
//
// This function takes no Settings value and no boolean toggle of any kind
// (PIPE-043's third requirement, "no setting that removes it"): there is no
// parameter through which an existing or future configuration field could
// reach in and skip a round, lower the loop's bound, or turn the stage off.
// TestPIPE043_NoSettingCanDisableIndependentReview
// (internal/coordinator) is the sharp version of that claim: it enumerates
// every field Settings actually declares and this function's own parameter
// list, and fails if either ever gains a path to gating this stage.
//
// reviewer's lineage and basis are validated once, up front, rather than
// re-checked every round: both are fixed properties of who is reviewing and
// what they are reviewing against, not something a round could legitimately
// change mid-review (see IndependentReviewer's own doc comment).
func RunIndependentReviewRounds(
	reviewer IndependentReviewer,
	run IndependentReviewRoundFunc,
) (IndependentReviewResult, error) {
	if reviewer.Lineage != IndependentReviewLineageIndependentCritic {
		return IndependentReviewResult{}, ErrIndependentReviewLineageNotIndependent
	}
	if reviewer.Basis != IndependentReviewBasisSpecification {
		return IndependentReviewResult{}, ErrIndependentReviewNotFromSpecification
	}

	var rounds []IndependentReviewRound
	previousOpen := -1 // sentinel: no round has run yet, nothing to compare against
	for number := 1; ; number++ {
		outcome, err := run(number)
		if err != nil {
			return IndependentReviewResult{Rounds: rounds}, fmt.Errorf(
				"independent review round %d: %w", number, err)
		}
		rounds = append(rounds, IndependentReviewRound{
			Number: number, StillOpen: outcome.StillOpen, Raised: outcome.Raised,
		})

		if outcome.StillOpen == 0 {
			return IndependentReviewResult{
				Rounds: rounds, Stop: IndependentReviewStopAllResolved,
			}, nil
		}
		if previousOpen != -1 && outcome.StillOpen >= previousOpen {
			return IndependentReviewResult{
				Rounds: rounds, Stop: IndependentReviewStopNoProgress,
			}, nil
		}
		previousOpen = outcome.StillOpen
		// Otherwise: findings remain open, but this round strictly reduced
		// their count relative to the round before it (or this was the
		// first round, which always continues unless it already resolved
		// everything). Progress was made, so another round runs — with no
		// cap on how many rounds that can take.
	}
}
