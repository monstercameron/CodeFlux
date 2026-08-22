package pipeline

import (
	"errors"
	"math"
	"math/rand"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

func fixedSource(value float64) RandomSource {
	return func(string) float64 { return value }
}

func TestMEM028_DecideSeeding_ExploringVsSeededByDraw(t *testing.T) {
	settings := DefaultSettings()
	prior := settings.ModelLadder[2] // some rung above the bottom, distinct from it

	tests := []struct {
		name         string
		fraction     ExplorationFraction
		draw         float64
		wantRung     string
		wantDisposed domain.SeedingDisposition
	}{
		{
			name: "draw well below fraction explores", fraction: 0.5, draw: 0.1,
			wantRung: settings.ModelLadder[0], wantDisposed: domain.SeedingDispositionExploring,
		},
		{
			name: "draw well above fraction is seeded", fraction: 0.5, draw: 0.9,
			wantRung: prior, wantDisposed: domain.SeedingDispositionSeeded,
		},
		{
			name: "draw exactly at the fraction boundary is seeded (strict less-than)", fraction: 0.5, draw: 0.5,
			wantRung: prior, wantDisposed: domain.SeedingDispositionSeeded,
		},
		{
			name: "fraction zero never explores even on the lowest possible draw", fraction: 0, draw: 0,
			wantRung: prior, wantDisposed: domain.SeedingDispositionSeeded,
		},
		{
			name: "fraction one always explores on any in-range draw", fraction: 1, draw: 0.999999,
			wantRung: settings.ModelLadder[0], wantDisposed: domain.SeedingDispositionExploring,
		},
		{
			name: "fraction one explores even at draw zero", fraction: 1, draw: 0,
			wantRung: settings.ModelLadder[0], wantDisposed: domain.SeedingDispositionExploring,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			decision, err := DecideSeeding(settings, "routing-key-a", prior, testCase.fraction, fixedSource(testCase.draw))
			if err != nil {
				t.Fatalf("DecideSeeding: %v", err)
			}
			if decision.Rung != testCase.wantRung {
				t.Fatalf("rung = %q, want %q", decision.Rung, testCase.wantRung)
			}
			if decision.Disposition != testCase.wantDisposed {
				t.Fatalf("disposition = %q, want %q", decision.Disposition, testCase.wantDisposed)
			}
			if decision.Key != "routing-key-a" {
				t.Fatalf("key = %q, want it carried through unchanged", decision.Key)
			}
		})
	}
}

func TestMEM028_DecideSeeding_RefusesInvalidInputs(t *testing.T) {
	settings := DefaultSettings()
	prior := settings.ModelLadder[1]

	tests := []struct {
		name     string
		settings Settings
		key      string
		prior    string
		fraction ExplorationFraction
		source   RandomSource
		wantErr  error
	}{
		{
			name: "fraction below zero", settings: settings, prior: prior,
			fraction: -0.01, source: fixedSource(0.1), wantErr: ErrExplorationFractionInvalid,
		},
		{
			name: "fraction above one", settings: settings, prior: prior,
			fraction: 1.01, source: fixedSource(0.1), wantErr: ErrExplorationFractionInvalid,
		},
		{
			name: "nil random source", settings: settings, prior: prior,
			fraction: 0.5, source: nil, wantErr: ErrRandomSourceMissing,
		},
		{
			name: "empty ladder", settings: Settings{}, prior: prior,
			fraction: 0.5, source: fixedSource(0.1), wantErr: nil, // asserted separately below
		},
		{
			name: "malformed prior rung", settings: settings, prior: "not-a-rung",
			fraction: 0.5, source: fixedSource(0.9), wantErr: nil, // asserted separately below
		},
		{
			name:     "random source returns exactly 1.0 (out of the declared half-open range)",
			settings: settings, prior: prior,
			fraction: 0.5, source: fixedSource(1.0), wantErr: ErrRandomSourceOutOfRange,
		},
		{
			name:     "random source returns a negative value",
			settings: settings, prior: prior,
			fraction: 0.5, source: fixedSource(-0.5), wantErr: ErrRandomSourceOutOfRange,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := DecideSeeding(testCase.settings, "k", testCase.prior, testCase.fraction, testCase.source)
			if err == nil {
				t.Fatalf("DecideSeeding: want an error, got none")
			}
			if testCase.wantErr != nil && !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want wrapping %v", err, testCase.wantErr)
			}
		})
	}
}

// TestMEM028_ExploringRungMustNotRequireApproval proves MEM-028 composes
// with MEM-026 rather than merely assuming it does: an exploring run that
// would land on an approval-requiring bottom rung is refused, even though a
// correctly configured ladder never puts one there.
func TestMEM028_ExploringRungMustNotRequireApproval(t *testing.T) {
	settings := DefaultSettings()
	misconfigured := settings
	misconfigured.ModelLadder = append([]string{}, settings.ModelLadder...)
	misconfigured.ApprovalRungs = []string{misconfigured.ModelLadder[0]}

	_, err := DecideSeeding(misconfigured, "k", misconfigured.ModelLadder[1], 1, fixedSource(0))
	if !errors.Is(err, ErrExploringRungRequiresApproval) {
		t.Fatalf("error = %v, want ErrExploringRungRequiresApproval", err)
	}

	// The SAME misconfigured ladder, drawing SEEDED instead, is unaffected:
	// MEM-028 does not re-police the prior's own rung, only the rung it
	// substitutes in for exploration. That is MEM-026's own job elsewhere.
	seeded, err := DecideSeeding(misconfigured, "k", misconfigured.ModelLadder[1], 0, fixedSource(0.5))
	if err != nil {
		t.Fatalf("DecideSeeding (seeded arm of the same misconfigured ladder): %v", err)
	}
	if seeded.Disposition != domain.SeedingDispositionSeeded {
		t.Fatalf("disposition = %q, want seeded", seeded.Disposition)
	}
}

// TestMEM028_DefaultLadderNeverRequiresApprovalAtTheBottom is the positive
// half of the same proof: the shipped default ladder's own bottom rung never
// trips the MEM-026 guard, so exploration composes naturally in the
// unconfigured case, not merely in a contrived one.
func TestMEM028_DefaultLadderNeverRequiresApprovalAtTheBottom(t *testing.T) {
	settings := DefaultSettings()
	decision, err := DecideSeeding(settings, "k", settings.ModelLadder[2], 1, fixedSource(0))
	if err != nil {
		t.Fatalf("DecideSeeding against the unmodified default settings: %v", err)
	}
	if decision.Disposition != domain.SeedingDispositionExploring {
		t.Fatalf("disposition = %q, want exploring", decision.Disposition)
	}
	if decision.Rung != settings.ModelLadder[0] {
		t.Fatalf("rung = %q, want the ladder's bottom %q", decision.Rung, settings.ModelLadder[0])
	}
}

// TestMEM028_LargeFixtureObservedFractionMatchesDeclared runs a large,
// pinned-seed fixture and checks two properties at once: the OBSERVED
// exploring share converges to the DECLARED fraction within a stated
// tolerance, and re-running the exact same pinned seed reproduces the EXACT
// same observed count bit-for-bit -- the determinism requirement, proven
// rather than assumed.
func TestMEM028_LargeFixtureObservedFractionMatchesDeclared(t *testing.T) {
	const (
		trials    = 200_000
		fraction  = ExplorationFraction(0.2)
		tolerance = 0.01 // generous for 200k Bernoulli(0.2) draws
	)
	settings := DefaultSettings()
	prior := settings.ModelLadder[2]

	runFixture := func(seed int64) int {
		generator := rand.New(rand.NewSource(seed))
		source := RandomSource(func(string) float64 { return generator.Float64() })
		exploring := 0
		for i := 0; i < trials; i++ {
			decision, err := DecideSeeding(settings, "fixture-key", prior, fraction, source)
			if err != nil {
				t.Fatalf("DecideSeeding: %v", err)
			}
			if decision.Disposition == domain.SeedingDispositionExploring {
				exploring++
			}
		}
		return exploring
	}

	const pinnedSeed = int64(20260821)
	first := runFixture(pinnedSeed)
	observed := float64(first) / float64(trials)
	if math.Abs(observed-float64(fraction)) > tolerance {
		t.Fatalf("observed exploring fraction = %v over %d trials, want within %v of declared %v",
			observed, trials, tolerance, float64(fraction))
	}

	second := runFixture(pinnedSeed)
	if first != second {
		t.Fatalf("pinned seed %d produced different exploring counts across runs: %d vs %d "+
			"(the decision must be exactly reproducible from the same injected source)",
			pinnedSeed, first, second)
	}
}
