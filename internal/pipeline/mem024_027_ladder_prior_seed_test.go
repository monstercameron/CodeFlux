package pipeline

import (
	"errors"
	"slices"
	"testing"
)

// TestMEM024_SeedingLeavesEveryRungAboveTheSeedIntact mirrors PIPE-088's own
// gate (pipe088_089_seed_and_hardest_unit_test.go) for a prior instead of a
// rating: the ladder itself is untouched, and every rung above the seed is
// still reachable, in order, through NextRungWithinLadder.
func TestMEM024_SeedingLeavesEveryRungAboveTheSeedIntact(t *testing.T) {
	settings := DefaultSettings()
	original := slices.Clone(settings.ModelLadder)
	prior := LadderPrior{
		RoutingKey: "shape-a", SeedRung: original[1], Effect: PriorEffectCost,
	}

	startRung, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if !slices.Equal(settings.ModelLadder, original) {
		t.Fatalf("settings.ModelLadder changed: got %v, want %v", settings.ModelLadder, original)
	}
	if startRung != original[1] {
		t.Fatalf("start rung = %q, want %q", startRung, original[1])
	}
	if !slices.Equal(effectiveLadder, original) {
		t.Fatalf("effective ladder = %v, want the full ladder %v (no ceiling was set)", effectiveLadder, original)
	}

	current := startRung
	var climbed []string
	for {
		next, ok := NextRungWithinLadder(current, effectiveLadder)
		if !ok {
			break
		}
		climbed = append(climbed, next)
		current = next
	}
	if !slices.Equal(climbed, original[2:]) {
		t.Fatalf("climbed %v above the seed, want %v", climbed, original[2:])
	}
}

// TestMEM024_AWrongPriorStillCorrectsByClimbing is MEM-024's literal claim:
// a prior that under-seeds (recommends the cheapest rung when the work
// actually needs the top) does not trap the run there -- it climbs the
// identical sequence an unseeded run would, all the way to the top.
func TestMEM024_AWrongPriorStillCorrectsByClimbing(t *testing.T) {
	settings := DefaultSettings()
	prior := LadderPrior{RoutingKey: "shape-b", SeedRung: settings.ModelLadder[0], Effect: PriorEffectCost}

	startRung, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if startRung != settings.FirstRung() {
		t.Fatalf("start rung = %q, want the unseeded first rung %q", startRung, settings.FirstRung())
	}

	seededClimb := []string{startRung}
	current := startRung
	for {
		next, ok := NextRungWithinLadder(current, effectiveLadder)
		if !ok {
			break
		}
		seededClimb = append(seededClimb, next)
		current = next
	}

	unseededClimb := []string{settings.FirstRung()}
	current = settings.FirstRung()
	for {
		next, ok := settings.NextRung(current)
		if !ok {
			break
		}
		unseededClimb = append(unseededClimb, next)
		current = next
	}

	if !slices.Equal(seededClimb, unseededClimb) {
		t.Fatalf("a prior-seeded climb %v differed from the unseeded climb %v", seededClimb, unseededClimb)
	}
	if !slices.Equal(seededClimb, settings.ModelLadder) {
		t.Fatalf("the climb %v did not reach every rung of the ladder %v", seededClimb, settings.ModelLadder)
	}
}

// TestMEM024_EmptySeedRungStartsAtTheLadderBottom keeps a prior with no
// seeding opinion from being treated as a parse error.
func TestMEM024_EmptySeedRungStartsAtTheLadderBottom(t *testing.T) {
	settings := DefaultSettings()
	prior := LadderPrior{RoutingKey: "shape-c", Effect: PriorEffectCost}

	startRung, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if startRung != settings.ModelLadder[0] {
		t.Fatalf("start rung = %q, want the ladder's own first rung %q", startRung, settings.ModelLadder[0])
	}
	if !slices.Equal(effectiveLadder, settings.ModelLadder) {
		t.Fatalf("effective ladder = %v, want the full ladder", effectiveLadder)
	}
}

// TestMEM024_UnknownSeedRungIsRefused keeps a mistyped rung name from
// silently seeding at the bottom instead of failing loudly.
func TestMEM024_UnknownSeedRungIsRefused(t *testing.T) {
	settings := DefaultSettings()
	prior := LadderPrior{RoutingKey: "shape-d", SeedRung: "not-a-real-rung", Effect: PriorEffectCost}
	if _, _, err := SeedLadderFromPrior(prior, settings); err == nil {
		t.Fatal("a seed rung outside the configured ladder was accepted")
	}
}

// TestMEM025_TruncationIsAppliedBeforeSeeding is the ordering property
// stated directly: with a ceiling below the seed the prior names, the
// resolved start rung must land AT the ceiling (the top of the already-
// truncated ladder), never above it and never at the un-truncated seed.
func TestMEM025_TruncationIsAppliedBeforeSeeding(t *testing.T) {
	settings := DefaultSettings()
	ladder := settings.ModelLadder // luna:low, terra:low, sol:low, sol:high
	prior := LadderPrior{
		RoutingKey:        "shape-e",
		SeedRung:          ladder[2], // sol:low -- above the ceiling below
		TruncateAboveRung: ladder[1], // terra:low
		Effect:            PriorEffectCost,
	}

	startRung, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	wantLadder := ladder[:2]
	if !slices.Equal(effectiveLadder, wantLadder) {
		t.Fatalf("effective ladder = %v, want the truncated prefix %v", effectiveLadder, wantLadder)
	}
	if startRung != ladder[1] {
		t.Fatalf("start rung = %q, want the ceiling rung %q (truncation clamps the "+
			"seed, since it ran first)", startRung, ladder[1])
	}
	// The run seeded here has nowhere left to climb: the ceiling IS the top
	// of its effective ladder.
	if _, ok := NextRungWithinLadder(startRung, effectiveLadder); ok {
		t.Fatal("a rung above the ceiling was reachable; truncation did not cap the effective ladder")
	}
}

// naiveSeedThenTruncate is a deliberately WRONG alternative implementation
// that resolves the seed against the FULL ladder first and only afterward
// shortens the ladder for climbing -- the reversed order MEM-025 says must
// not be used. It exists solely so
// TestMEM025_SeedBeforeTruncateProducesAnInconsistentStart can prove the
// order this ticket bakes into SeedLadderFromPrior actually matters, rather
// than asserting a property that would hold either way.
func naiveSeedThenTruncate(prior LadderPrior, settings Settings) (startRung string, effectiveLadder []string, err error) {
	if err := AdmitLadderPrior(prior); err != nil {
		return "", nil, err
	}
	// Seed first, against the untouched ladder.
	if prior.SeedRung == "" {
		startRung = settings.ModelLadder[0]
	} else {
		index := indexOfRung(settings.ModelLadder, prior.SeedRung)
		if index < 0 {
			return "", nil, errors.New("seed rung not in ladder")
		}
		startRung = settings.ModelLadder[index]
	}
	// Truncate second, without ever reconciling the already-chosen start
	// rung against the shortened ladder -- the bug this file's real
	// implementation refuses to have.
	effectiveLadder, err = TruncateLadderTop(settings.ModelLadder, prior.TruncateAboveRung)
	if err != nil {
		return "", nil, err
	}
	return startRung, effectiveLadder, nil
}

// TestMEM025_SeedBeforeTruncateProducesAnInconsistentStart is requirement
// (c): it proves the two orders are not interchangeable by running the same
// fixture through both, and shows the naive (wrong) order produces a start
// rung that is not even a member of the ladder the run would be handed to
// climb, while SeedLadderFromPrior's real, documented order (truncate
// first) always produces a start rung inside its own effective ladder.
func TestMEM025_SeedBeforeTruncateProducesAnInconsistentStart(t *testing.T) {
	settings := DefaultSettings()
	ladder := settings.ModelLadder
	prior := LadderPrior{
		RoutingKey:        "shape-f",
		SeedRung:          ladder[2], // sol:low
		TruncateAboveRung: ladder[1], // terra:low
		Effect:            PriorEffectCost,
	}

	correctStart, correctLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	naiveStart, naiveLadder, err := naiveSeedThenTruncate(prior, settings)
	if err != nil {
		t.Fatalf("naiveSeedThenTruncate: %v", err)
	}

	if !slices.Contains(correctLadder, correctStart) {
		t.Fatalf("truncate-then-seed produced start %q not in its own effective ladder %v",
			correctStart, correctLadder)
	}
	if slices.Contains(naiveLadder, naiveStart) {
		t.Fatalf("expected the naive seed-then-truncate order to produce a start rung "+
			"OUTSIDE its own effective ladder (demonstrating why order matters), but "+
			"%q was found in %v", naiveStart, naiveLadder)
	}
	if correctStart == naiveStart {
		t.Fatalf("the two orders produced the same start rung %q; this fixture does not "+
			"discriminate between them", correctStart)
	}
	if naiveStart != ladder[2] {
		t.Fatalf("naive start = %q, want the un-truncated seed %q (proving it never "+
			"reconciled against the ceiling)", naiveStart, ladder[2])
	}
}

// TestMEM025_WrongTruncationStallsVisiblyWithARecordedReason is the other
// half of MEM-025's stated asymmetry: when a truncation ceiling turns out
// to be wrong, the run stalls at the top of its shortened ladder, and
// DescribeTruncationStall names exactly what was never tried -- as opposed
// to silently accepting the ceiling's answer.
func TestMEM025_WrongTruncationStallsVisiblyWithARecordedReason(t *testing.T) {
	settings := DefaultSettings()
	ladder := settings.ModelLadder
	prior := LadderPrior{
		RoutingKey:        "shape-g",
		TruncateAboveRung: ladder[0], // wrong: the work actually needs sol:high
		Effect:            PriorEffectCost,
	}

	startRung, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}

	// Simulate the run climbing to the top of its (wrongly) truncated
	// ladder and stalling there.
	current := startRung
	for {
		next, ok := NextRungWithinLadder(current, effectiveLadder)
		if !ok {
			break
		}
		current = next
	}
	finishingRung := current
	if finishingRung != ladder[0] {
		t.Fatalf("finishing rung = %q, want the ceiling %q", finishingRung, ladder[0])
	}

	reason, stalled := DescribeTruncationStall(prior, ladder, effectiveLadder, finishingRung)
	if !stalled {
		t.Fatal("a run that finished exactly at a truncation ceiling was not reported as a truncation stall")
	}
	if reason.CeilingRung != ladder[0] {
		t.Fatalf("reason.CeilingRung = %q, want %q", reason.CeilingRung, ladder[0])
	}
	wantNeverTried := ladder[1:]
	if !slices.Equal(reason.NeverTriedRungs, wantNeverTried) {
		t.Fatalf("reason.NeverTriedRungs = %v, want %v", reason.NeverTriedRungs, wantNeverTried)
	}
	if reason.Error() == "" {
		t.Fatal("a truncation stall reason rendered no text")
	}
}

// TestMEM025_OrdinaryTopOfLadderIsNotMisreportedAsATruncationStall keeps an
// un-truncated, ordinary exhaustion (no ceiling recommended at all) from
// being reported as though a prior's ceiling caused it -- PIPE-076's
// decomposition path already owns that case, and misattributing it would
// make truncation look wrong when it was never applied.
func TestMEM025_OrdinaryTopOfLadderIsNotMisreportedAsATruncationStall(t *testing.T) {
	settings := DefaultSettings()
	ladder := settings.ModelLadder
	prior := LadderPrior{RoutingKey: "shape-h", Effect: PriorEffectCost}

	_, effectiveLadder, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	top := ladder[len(ladder)-1]
	if _, stalled := DescribeTruncationStall(prior, ladder, effectiveLadder, top); stalled {
		t.Fatal("an ordinary, un-truncated top-of-ladder stall was reported as a truncation stall")
	}
}

// TestMEM026_SeedingIntoAnApprovalRungIsRefused is table-driven over every
// approval-requiring rung a settings fixture names, not just the single
// default one, per SHARED.md's requirement.
func TestMEM026_SeedingIntoAnApprovalRungIsRefused(t *testing.T) {
	settings := DefaultSettings()
	settings.ApprovalRungs = []string{
		Rung{Model: ModelSol, Effort: EffortHigh}.String(),
		Rung{Model: ModelSol, Effort: EffortMax}.String(),
		Rung{Model: ModelTerra, Effort: EffortMax}.String(),
	}
	// ModelLadder must actually contain the rungs under test, or
	// SeedLadderFromPrior would refuse them for being outside the ladder
	// rather than for needing approval, which would test the wrong thing.
	settings.ModelLadder = []string{
		Rung{Model: ModelLuna, Effort: EffortLow}.String(),
		Rung{Model: ModelTerra, Effort: EffortLow}.String(),
		Rung{Model: ModelTerra, Effort: EffortMax}.String(),
		Rung{Model: ModelSol, Effort: EffortHigh}.String(),
		Rung{Model: ModelSol, Effort: EffortMax}.String(),
	}

	for _, approvalRung := range settings.ApprovalRungs {
		t.Run(approvalRung, func(t *testing.T) {
			prior := LadderPrior{
				RoutingKey: "shape-approval-" + approvalRung,
				SeedRung:   approvalRung,
				Effect:     PriorEffectCost,
			}
			_, _, err := SeedLadderFromPrior(prior, settings)
			if err == nil {
				t.Fatalf("seeding into approval rung %q was accepted", approvalRung)
			}
			var approvalErr *ApprovalRungSeedError
			if !errors.As(err, &approvalErr) {
				t.Fatalf("refused with %T, want *ApprovalRungSeedError", err)
			}
			if approvalErr.Rung != approvalRung {
				t.Fatalf("error names rung %q, want %q", approvalErr.Rung, approvalRung)
			}
		})
	}
}

// TestMEM026_SeedingBelowAnApprovalRungIsUnaffected keeps the approval
// refusal from being overzealous: a prior seeding a rung that is NOT one of
// the configured approval rungs must succeed normally.
func TestMEM026_SeedingBelowAnApprovalRungIsUnaffected(t *testing.T) {
	settings := DefaultSettings() // approval rung is sol:max, off the default ladder entirely
	prior := LadderPrior{RoutingKey: "shape-i", SeedRung: settings.ModelLadder[2], Effect: PriorEffectCost}
	startRung, _, err := SeedLadderFromPrior(prior, settings)
	if err != nil {
		t.Fatalf("SeedLadderFromPrior: %v", err)
	}
	if startRung != settings.ModelLadder[2] {
		t.Fatalf("start rung = %q, want %q", startRung, settings.ModelLadder[2])
	}
}

// TestMEM027_APriorThatOnlyLowersCostIsAdmitted and
// TestMEM027_APriorThatRemovesACheckIsRefused are deliberately paired: the
// entire ticket is telling these two fixtures apart, so both are built and
// asserted against the same admission function.
func TestMEM027_APriorThatOnlyLowersCostIsAdmitted(t *testing.T) {
	settings := DefaultSettings()
	prior := LadderPrior{
		RoutingKey:        "shape-cost",
		SeedRung:          settings.ModelLadder[0],
		TruncateAboveRung: settings.ModelLadder[2],
		Effect:            PriorEffectCost,
	}
	if err := AdmitLadderPrior(prior); err != nil {
		t.Fatalf("a cost-only prior was refused: %v", err)
	}
	if _, _, err := SeedLadderFromPrior(prior, settings); err != nil {
		t.Fatalf("SeedLadderFromPrior refused a cost-only prior: %v", err)
	}
}

func TestMEM027_APriorThatRemovesACheckIsRefused(t *testing.T) {
	settings := DefaultSettings()
	prior := LadderPrior{
		RoutingKey:        "shape-check",
		SeedRung:          settings.ModelLadder[0],
		Effect:            PriorEffectCheckRemoval,
		CheckRemovalStage: StageNameAdversarial,
	}
	err := AdmitLadderPrior(prior)
	if err == nil {
		t.Fatal("a prior claiming to skip a stage was admitted")
	}
	var checkErr *PriorRemovesCheckError
	if !errors.As(err, &checkErr) {
		t.Fatalf("refused with %T, want *PriorRemovesCheckError", err)
	}
	if checkErr.Stage != StageNameAdversarial {
		t.Fatalf("error names stage %q, want %q", checkErr.Stage, StageNameAdversarial)
	}

	// SeedLadderFromPrior must refuse identically -- AdmitLadderPrior is not
	// merely advisory, it gates the seeding entry point too.
	if _, _, err := SeedLadderFromPrior(prior, settings); err == nil {
		t.Fatal("SeedLadderFromPrior admitted a check-removing prior")
	}
}

// TestMEM027_UnknownPriorEffectIsRefused keeps a construction bug (an
// effect that is neither of the two named values) from silently being
// treated as admissible.
func TestMEM027_UnknownPriorEffectIsRefused(t *testing.T) {
	prior := LadderPrior{RoutingKey: "shape-j", Effect: "gives-more-tokens"}
	if err := AdmitLadderPrior(prior); err == nil {
		t.Fatal("an unrecognised prior effect was admitted")
	}
}
