package pipeline

import (
	"errors"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-028 (docs/plan.md §31, docs/memory-subsystem.md §4.18). A prior seeds
// a run's starting rung, and an unexplored prior is unfalsifiable: if every
// run always trusts the prior, nothing ever tests whether a cheaper rung
// would have done. MEM-028 forces a DECLARED FRACTION of runs to explore the
// bottom of the ladder regardless of what the prior said, and records, per
// run, whether it was SEEDED (trusted the prior) or EXPLORING (bypassed it).
//
// DecideSeeding is the whole mechanism: it does not compute the prior --
// that is MEM-024/MEM-025/MEM-026's seeding path, built elsewhere -- it only
// decides, once per run, whether THIS run trusts that prior or explores
// instead.

// ExplorationFraction is a declared probability in [0, 1]: the share of runs
// MEM-028 sends to the bottom of the ladder regardless of the prior.
type ExplorationFraction float64

// Valid reports whether the fraction is a probability.
func (fraction ExplorationFraction) Valid() bool {
	return fraction >= 0 && fraction <= 1
}

// RandomSource draws one value in [0, 1) that decides whether a single run
// explores, keyed by the routing key the decision is being made for.
//
// It is an injected seam, not a package-level global: production wires a
// real source (seeded from the run's own identity, never from wall-clock
// time -- Date.now()-style nondeterminism has bitten this repository
// before), and a test pins an exact source so the decision is reproducible
// and testable. DecideSeeding calls it exactly once per decision.
type RandomSource func(key string) float64

// SeedingDecision is MEM-028's resolved outcome for one run: the rung the
// run actually starts on, and whether that choice came from the prior
// (SEEDED) or was forced to the ladder's bottom regardless of the prior
// (EXPLORING).
type SeedingDecision struct {
	Key         string
	Rung        string
	Disposition domain.SeedingDisposition
}

var (
	// ErrExplorationFractionInvalid is refused when a declared fraction is
	// outside [0, 1]: a fraction is a probability, and one outside that
	// range is not a declared policy, it is a bug.
	ErrExplorationFractionInvalid = errors.New(
		"exploration fraction must be between 0 and 1 inclusive")
	// ErrRandomSourceMissing is refused when no randomness seam was
	// injected. A nil source would force a caller back onto a package-level
	// global or a silent constant, both of which this ticket forbids.
	ErrRandomSourceMissing = errors.New(
		"a random source must be injected to decide exploration")
	// ErrRandomSourceOutOfRange is refused when the injected source returns
	// a value outside [0, 1): trusting it anyway would make the observed
	// exploring fraction whatever the source happens to emit rather than
	// the fraction that was declared.
	ErrRandomSourceOutOfRange = errors.New(
		"random source must return a value in [0, 1)")
	// ErrExploringRungRequiresApproval is refused when the ladder's bottom
	// rung -- where every exploring run lands -- is itself an approval
	// rung. MEM-026 forbids seeding into a rung requiring approval; an
	// exploring run has failed nothing and carries no justification a
	// person could review, so it must obey the same refusal a seeded run
	// does, even though the bottom of a correctly configured ladder is
	// never an approval rung by construction (DefaultApprovalRungs is kept
	// off DefaultLadder for exactly this reason). This guard proves that
	// invariant rather than assuming it holds for every configured ladder.
	ErrExploringRungRequiresApproval = errors.New(
		"the ladder's bottom rung requires approval; MEM-028 cannot send an exploring run there")
)

// DecideSeeding applies MEM-028's declared exploration fraction to one run.
//
// It is a pure function of the routing key, the prior's seeded rung, and the
// injected source: the same inputs always produce the same decision, which
// is what lets a test pin an exact source and assert an exact outcome. It
// takes no wall-clock time and no package-level randomness.
//
// A single draw from source(key) decides the run: a draw below fraction
// sends the run EXPLORING at the ladder's bottom rung
// (settings.ModelLadder[0]), regardless of what the prior predicted.
// Otherwise the run is SEEDED at priorSeededRung, exactly the rung
// MEM-024/MEM-025/MEM-026 already computed -- DecideSeeding does not
// recompute or re-validate that rung's provenance, only whether this run
// bypasses it.
func DecideSeeding(
	settings Settings,
	key string,
	priorSeededRung string,
	fraction ExplorationFraction,
	source RandomSource,
) (SeedingDecision, error) {
	if !fraction.Valid() {
		return SeedingDecision{}, fmt.Errorf(
			"%w: got %v", ErrExplorationFractionInvalid, float64(fraction))
	}
	if len(settings.ModelLadder) == 0 {
		return SeedingDecision{}, errors.New(
			"cannot decide seeding against an empty model ladder")
	}
	if source == nil {
		return SeedingDecision{}, ErrRandomSourceMissing
	}
	if _, err := ParseRung(priorSeededRung); err != nil {
		return SeedingDecision{}, fmt.Errorf("prior seeded rung: %w", err)
	}

	draw := source(key)
	if draw < 0 || draw >= 1 {
		return SeedingDecision{}, fmt.Errorf(
			"%w: got %v", ErrRandomSourceOutOfRange, draw)
	}

	if draw < float64(fraction) {
		bottom := settings.ModelLadder[0]
		if settings.NeedsApproval(bottom) {
			return SeedingDecision{}, ErrExploringRungRequiresApproval
		}
		return SeedingDecision{
			Key: key, Rung: bottom, Disposition: domain.SeedingDispositionExploring,
		}, nil
	}
	return SeedingDecision{
		Key: key, Rung: priorSeededRung, Disposition: domain.SeedingDispositionSeeded,
	}, nil
}
