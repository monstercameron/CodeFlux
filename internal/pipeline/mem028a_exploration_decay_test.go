package pipeline

import (
	"errors"
	"testing"
)

func TestMEM028a_DecayExplorationFraction_TableDriven(t *testing.T) {
	tests := []struct {
		name          string
		base          ExplorationFraction
		minimum       ExplorationFraction
		intervalWidth float64
		want          ExplorationFraction
	}{
		{
			name: "loosest interval (no evidence yet) returns the base fraction unchanged",
			base: 0.3, minimum: 0.05, intervalWidth: 1, want: 0.3,
		},
		{
			name: "tightest possible interval decays exactly to the declared minimum",
			base: 0.3, minimum: 0.05, intervalWidth: 0, want: 0.05,
		},
		{
			name: "halfway interval width sits exactly halfway between minimum and base",
			base: 0.3, minimum: 0.1, intervalWidth: 0.5, want: 0.2,
		},
		{
			name: "base equal to minimum decays to a constant regardless of interval width",
			base: 0.1, minimum: 0.1, intervalWidth: 0, want: 0.1,
		},
		{
			name: "base equal to minimum stays constant at the loose end too",
			base: 0.1, minimum: 0.1, intervalWidth: 1, want: 0.1,
		},
		{
			name: "minimum equal to base's own tiny positive floor still holds at zero width",
			base: 0.5, minimum: 0.001, intervalWidth: 0, want: 0.001,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := DecayExplorationFraction(testCase.base, testCase.minimum, testCase.intervalWidth)
			if err != nil {
				t.Fatalf("DecayExplorationFraction: %v", err)
			}
			const epsilon = 1e-9
			diff := float64(got - testCase.want)
			if diff < -epsilon || diff > epsilon {
				t.Fatalf("decayed fraction = %v, want %v", float64(got), float64(testCase.want))
			}
		})
	}
}

// TestMEM028a_DecayIsMonotoneAsTheIntervalTightens sweeps intervalWidth from
// loose to tight and asserts the decayed fraction never increases as the
// interval tightens (width decreases), and never falls below the declared
// minimum at any point on the sweep, including the tightest possible point.
func TestMEM028a_DecayIsMonotoneAsTheIntervalTightens(t *testing.T) {
	const base = ExplorationFraction(0.4)
	const minimum = ExplorationFraction(0.05)

	widths := []float64{1, 0.9, 0.75, 0.5, 0.25, 0.1, 0.01, 0}
	var previous ExplorationFraction
	for index, width := range widths {
		got, err := DecayExplorationFraction(base, minimum, width)
		if err != nil {
			t.Fatalf("DecayExplorationFraction(width=%v): %v", width, err)
		}
		if got < minimum {
			t.Fatalf("decayed fraction %v at width %v fell below the declared minimum %v",
				float64(got), width, float64(minimum))
		}
		if got > base {
			t.Fatalf("decayed fraction %v at width %v exceeded the declared base %v",
				float64(got), width, float64(base))
		}
		if index > 0 && got > previous {
			t.Fatalf("decay is not monotone: width %v (tighter) produced a HIGHER fraction %v "+
				"than width %v produced %v", width, float64(got), widths[index-1], float64(previous))
		}
		previous = got
	}
	// The tightest possible interval must land exactly on the floor, not
	// merely close to it -- a hard floor, not an asymptote.
	tightest, err := DecayExplorationFraction(base, minimum, 0)
	if err != nil {
		t.Fatalf("DecayExplorationFraction(width=0): %v", err)
	}
	if tightest != minimum {
		t.Fatalf("tightest-interval fraction = %v, want the declared minimum %v exactly",
			float64(tightest), float64(minimum))
	}
}

// TestMEM028a_WideningIntervalIncreasesTheFractionBack proves decay runs in
// both directions: evidence that makes an interval WIDER again (a key that
// stopped confirming, or fresh evidence with no history) must walk the
// fraction back up, not leave it pinned at the floor.
func TestMEM028a_WideningIntervalIncreasesTheFractionBack(t *testing.T) {
	const base = ExplorationFraction(0.3)
	const minimum = ExplorationFraction(0.05)

	tight, err := DecayExplorationFraction(base, minimum, 0.1)
	if err != nil {
		t.Fatalf("DecayExplorationFraction(tight): %v", err)
	}
	widened, err := DecayExplorationFraction(base, minimum, 0.8)
	if err != nil {
		t.Fatalf("DecayExplorationFraction(widened): %v", err)
	}
	if widened <= tight {
		t.Fatalf("widened-interval fraction %v did not increase past the tighter fraction %v",
			float64(widened), float64(tight))
	}
}

func TestMEM028a_DecayExplorationFraction_RefusesInvalidInputs(t *testing.T) {
	tests := []struct {
		name          string
		base          ExplorationFraction
		minimum       ExplorationFraction
		intervalWidth float64
		wantErr       error
	}{
		{
			name: "declared minimum of exactly zero is refused (never to zero)",
			base: 0.3, minimum: 0, intervalWidth: 0, wantErr: ErrExplorationMinimumNotPositive,
		},
		{
			name: "declared minimum below zero is refused",
			base: 0.3, minimum: -0.01, intervalWidth: 0, wantErr: ErrExplorationFractionInvalid,
		},
		{
			name: "declared minimum above the declared base is refused",
			base: 0.1, minimum: 0.2, intervalWidth: 0.5, wantErr: ErrExplorationMinimumExceedsBase,
		},
		{
			name: "base above one is refused",
			base: 1.5, minimum: 0.05, intervalWidth: 0.5, wantErr: ErrExplorationFractionInvalid,
		},
		{
			name: "interval width above one is refused",
			base: 0.3, minimum: 0.05, intervalWidth: 1.01, wantErr: ErrIntervalWidthOutOfRange,
		},
		{
			name: "interval width below zero is refused",
			base: 0.3, minimum: 0.05, intervalWidth: -0.01, wantErr: ErrIntervalWidthOutOfRange,
		},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := DecayExplorationFraction(testCase.base, testCase.minimum, testCase.intervalWidth)
			if err == nil {
				t.Fatalf("DecayExplorationFraction: want an error, got none")
			}
			if !errors.Is(err, testCase.wantErr) {
				t.Fatalf("error = %v, want wrapping %v", err, testCase.wantErr)
			}
		})
	}
}
