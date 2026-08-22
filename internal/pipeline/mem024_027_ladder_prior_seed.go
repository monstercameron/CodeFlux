package pipeline

import (
	"errors"
	"fmt"
)

// MEM-024, MEM-025, MEM-026 BLOCKER, MEM-027 BLOCKER.
//
// docs/plan.md §31 "The Prior" governs this file. PIPE-088's
// SeedRungForTier (pipe092_tier_seed_rung.go) already seeds a run's ladder
// from PIPE-086's difficulty rating -- evidence about THIS run's own
// contract, read fresh every time and carrying nothing forward. A prior is
// the other source §31 names: evidence about what runs of this SHAPE have
// actually finished on, over past runs, keyed by MEM-022's routing-key
// projection. This file does not duplicate PIPE-088's mechanism; it is the
// same "seed, do not replace" shape applied to a different evidence source,
// composed with PIPE-088's ladder and approval vocabulary (pipeline.Settings,
// pipeline.Rung, ParseRung) rather than inventing a second one.
//
// LadderPrior.RoutingKey is a bare string, exactly the shape MEM-022's
// projection will stamp once it exists (per docs/plan.md §31: "the
// projection version that produced its key"). Nothing here declares a
// second, competing routing key -- a caller supplies whatever MEM-022
// produces, or a manually-keyed value in the interim, and this file treats
// it as opaque.

// PriorEffect says what a prior changes about a run before the run starts.
//
// §31 "The Prior" states the invariant this type exists to make checkable:
// "A prior may change what a run spends and never what it knows." A prior
// may adjust COST -- which rung a run starts on, how high it may climb --
// and may never remove a CHECK -- whether a stage runs at all. That second
// kind is named here, in the closed set, only so MEM-027's refusal has a
// concrete thing to refuse: a type that could not represent a check-removal
// would need no refusal function, and telling the two apart is MEM-027's
// entire burden.
type PriorEffect string

const (
	// PriorEffectCost is the only effect SeedLadderFromPrior ever admits:
	// a recommended starting rung, a recommended climbing ceiling, or both.
	PriorEffectCost PriorEffect = "cost"
	// PriorEffectCheckRemoval names a prior that would skip a stage on the
	// strength of an earlier run's verdict about a different program. It is
	// always refused by AdmitLadderPrior. Where a stage genuinely does not
	// apply, PIPE-046's declared profile says so before the run starts, and
	// the skip audit records which of the two happened (both owned
	// elsewhere; this file only refuses the disallowed path, it does not
	// implement the admissible one).
	PriorEffectCheckRemoval PriorEffect = "check_removal"
)

// Valid reports whether the effect is one of the closed set above.
func (effect PriorEffect) Valid() bool {
	switch effect {
	case PriorEffectCost, PriorEffectCheckRemoval:
		return true
	}
	return false
}

// LadderPrior is one routing key's learned recommendation for seeding a
// run's ladder position (§31 "The Prior").
type LadderPrior struct {
	// RoutingKey identifies which learned population this prior came from,
	// for error messages and calibration records. Opaque: see the file
	// header on composing with MEM-022 rather than rivalling it.
	RoutingKey string
	// SeedRung is the rung this prior recommends starting on -- named
	// exactly as it appears in the ladder it was learned against ("model:effort").
	// Empty means the prior makes no seeding recommendation.
	SeedRung string
	// TruncateAboveRung is the highest rung this prior has ever seen this
	// shape benefit from; a run seeded from this prior may not climb past
	// it (MEM-025). Empty means the prior recommends no ceiling.
	TruncateAboveRung string
	// Effect says whether this prior may touch the ladder at all.
	// AdmitLadderPrior refuses anything but PriorEffectCost.
	Effect PriorEffect
	// CheckRemovalStage names the stage a PriorEffectCheckRemoval prior
	// would have skipped. It is meaningful only when Effect is
	// PriorEffectCheckRemoval, and exists so that refusal's error message,
	// and MEM-027's test fixtures, name something concrete rather than an
	// empty placeholder.
	CheckRemovalStage string
}

// PriorRemovesCheckError is MEM-027 BLOCKER's refusal: a prior tried to
// change what a run verifies rather than what it spends.
type PriorRemovesCheckError struct {
	RoutingKey string
	Stage      string
}

func (err *PriorRemovesCheckError) Error() string {
	return fmt.Sprintf(
		"prior %q would skip stage %q on the strength of a different "+
			"program's outcome; a prior may change what a run spends and "+
			"never what it knows -- where a stage genuinely does not apply, "+
			"a declared run profile must say so before the run starts",
		err.RoutingKey, err.Stage)
}

// ApprovalRungSeedError is MEM-026 BLOCKER's refusal: a prior tried to seed
// a run directly into a rung that requires a person's approval.
type ApprovalRungSeedError struct {
	RoutingKey string
	Rung       string
}

func (err *ApprovalRungSeedError) Error() string {
	return fmt.Sprintf(
		"prior %q would seed rung %q, which requires approval; approval "+
			"carries what was tried and what failed, and a seeded run has "+
			"failed nothing yet, so seeding there would convert a person's "+
			"decision about money into an automatic one justified by "+
			"evidence that does not exist for this run",
		err.RoutingKey, err.Rung)
}

// AdmitLadderPrior is MEM-027 BLOCKER's gate, checked before a prior is
// allowed anywhere near a ladder. It is deliberately the first thing
// SeedLadderFromPrior does, and it is exported so a caller assembling a
// prior from raw learned data can check admissibility on its own, before
// spending any work computing rungs from something that will be refused
// anyway.
func AdmitLadderPrior(prior LadderPrior) error {
	if !prior.Effect.Valid() {
		return fmt.Errorf("%q is not a known prior effect", prior.Effect)
	}
	if prior.Effect == PriorEffectCheckRemoval {
		return &PriorRemovesCheckError{
			RoutingKey: prior.RoutingKey,
			Stage:      prior.CheckRemovalStage,
		}
	}
	return nil
}

// TruncateLadderTop is MEM-025's top-truncation, applied on its own so
// SeedLadderFromPrior can prove it runs BEFORE seeding rather than after.
//
// It returns a new prefix of ladder ending at ceilingRung inclusive, or a
// clone of the whole ladder when ceilingRung is empty (no ceiling
// recommended). The returned slice is always a fresh copy: callers may
// freely mutate it without the source ladder being affected, matching
// PIPE-088's own "seed, do not replace" contract for the ladder it is given.
func TruncateLadderTop(ladder []string, ceilingRung string) ([]string, error) {
	if len(ladder) == 0 {
		return nil, errors.New("cannot truncate an empty ladder")
	}
	if ceilingRung == "" {
		return append([]string(nil), ladder...), nil
	}
	for index, rung := range ladder {
		if rung == ceilingRung {
			return append([]string(nil), ladder[:index+1]...), nil
		}
	}
	return nil, fmt.Errorf(
		"the prior's ceiling rung %q is not in the configured ladder %v",
		ceilingRung, ladder)
}

// SeedLadderFromPrior is MEM-024 through MEM-027 composed: given a prior and
// the settings a run would otherwise use, it returns the rung the run
// should start on and the effective ladder it may climb within.
//
// Order is the safety property MEM-025 names directly: truncation is
// applied to the ladder FIRST, and only then is the seed rung resolved and
// clamped within the already-truncated ladder. Seeding first and truncating
// second can produce a start rung that is not even a member of the ladder
// the run is handed to climb -- see
// TestMEM025_SeedBeforeTruncateProducesAnInconsistentStart, which exercises
// a deliberately naive reversed-order implementation to prove the two
// orders are NOT interchangeable before this function commits to the
// documented one.
//
// The returned effectiveLadder is always a genuine prefix of
// settings.ModelLadder: every rung from the returned startRung up to the
// prior's ceiling (or the ladder's own top, absent a ceiling) is present, in
// order, so a run seeded here still corrects by the ordinary climbing path
// (MEM-024) -- see NextRungWithinLadder.
func SeedLadderFromPrior(prior LadderPrior, settings Settings) (
	startRung string, effectiveLadder []string, err error,
) {
	if err := AdmitLadderPrior(prior); err != nil {
		return "", nil, err
	}
	if len(settings.ModelLadder) == 0 {
		return "", nil, errors.New("cannot seed a rung from an empty ladder")
	}

	// MEM-025: truncate the top before anything about seeding is resolved.
	effectiveLadder, err = TruncateLadderTop(settings.ModelLadder, prior.TruncateAboveRung)
	if err != nil {
		return "", nil, err
	}

	// MEM-024: seed within the already-truncated ladder, clamped to its top
	// rather than indexed past it -- the same clamp pipe092's
	// SeedRungForTier uses for a rating's seed, applied here to a prior's.
	if prior.SeedRung == "" {
		startRung = effectiveLadder[0]
	} else {
		index := indexOfRung(settings.ModelLadder, prior.SeedRung)
		if index < 0 {
			return "", nil, fmt.Errorf(
				"the prior's seed rung %q is not in the configured ladder %v",
				prior.SeedRung, settings.ModelLadder)
		}
		if index >= len(effectiveLadder) {
			index = len(effectiveLadder) - 1
		}
		startRung = effectiveLadder[index]
	}

	// MEM-026 BLOCKER: never seed directly into a rung that needs approval.
	if settings.NeedsApproval(startRung) {
		return "", nil, &ApprovalRungSeedError{
			RoutingKey: prior.RoutingKey,
			Rung:       startRung,
		}
	}

	return startRung, effectiveLadder, nil
}

// indexOfRung finds a rung's position in a ladder, or -1.
func indexOfRung(ladder []string, rung string) int {
	for index, named := range ladder {
		if named == rung {
			return index
		}
	}
	return -1
}

// NextRungWithinLadder is settings.NextRung generalised to an arbitrary
// ladder slice rather than settings.ModelLadder specifically -- the seam a
// run seeded by SeedLadderFromPrior climbs through, so that a truncated
// effective ladder actually caps how far the run can climb rather than
// merely describing where it started.
//
// Reaching the end of ladder with ok=false is not an error: it is the
// stall DescribeTruncationStall interprets, exactly as an ordinary
// exhausted settings.ModelLadder is not an error to settings.NextRung.
func NextRungWithinLadder(current string, ladder []string) (string, bool) {
	for index, named := range ladder {
		if named == current && index+1 < len(ladder) {
			return ladder[index+1], true
		}
	}
	return "", false
}

// TruncationStallReason is MEM-025's "the ledger says so in the same
// breath" made into a concrete, machine-readable value: a run stalled
// exactly at a prior's truncation ceiling, naming every rung above it that
// was consequently never tried. It is distinct from an ordinary top-of-
// ladder exhaustion (PIPE-076's decomposition path already owns that),
// because an ordinary exhaustion has nothing above it to name -- the
// difference is what makes a wrong truncation VISIBLE rather than a
// run silently accepting whatever the top of a shortened ladder produced.
type TruncationStallReason struct {
	RoutingKey      string
	CeilingRung     string
	NeverTriedRungs []string
}

// Error renders the reason as text, so a caller can attach it to a run's
// recorded failure without inventing its own wording.
func (reason TruncationStallReason) Error() string {
	return fmt.Sprintf(
		"prior %q truncated the ladder at %q; the run stalled there without "+
			"trying %v",
		reason.RoutingKey, reason.CeilingRung, reason.NeverTriedRungs)
}

// DescribeTruncationStall reports whether a run's finishing rung is
// attributable to a prior's truncation ceiling rather than to the ladder's
// own top. fullLadder is the untruncated settings.ModelLadder the prior was
// evaluated against; effectiveLadder is what SeedLadderFromPrior returned
// for it. The second return value is false whenever the run did not stall
// at a truncation ceiling: either no truncation actually shortened the
// ladder, or the run finished somewhere other than the effective ladder's
// top rung.
func DescribeTruncationStall(
	prior LadderPrior, fullLadder, effectiveLadder []string, finishingRung string,
) (*TruncationStallReason, bool) {
	if len(effectiveLadder) == 0 || len(effectiveLadder) >= len(fullLadder) {
		return nil, false
	}
	ceiling := effectiveLadder[len(effectiveLadder)-1]
	if finishingRung != ceiling {
		return nil, false
	}
	neverTried := append([]string(nil), fullLadder[len(effectiveLadder):]...)
	return &TruncationStallReason{
		RoutingKey:      prior.RoutingKey,
		CeilingRung:     ceiling,
		NeverTriedRungs: neverTried,
	}, true
}
