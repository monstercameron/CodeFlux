package coordinator

import (
	"context"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// TestMEM011a_DefaultPriceIsUnknown proves the production wiring's actual
// default (ExtractDeterministicFactsAtEpisodeClose calls
// defaultExtractionPrice) is itself honest: no infrastructure-cost rate
// table exists in this codebase yet, so the shipped default must be
// unknown, not an invented zero or an invented non-zero rate nobody
// configured.
func TestMEM011a_DefaultPriceIsUnknown(t *testing.T) {
	price := defaultExtractionPrice()
	if price.Known {
		t.Fatalf("defaultExtractionPrice() = %+v, want Known: false", price)
	}
}

// TestMEM011a_UnknownPriceIsRecordedUnknownNotZero is the repo's money rule
// (AGENTS.md, and agentloop.ExactCostSummary's own doc: "never serializes an
// unknown amount as zero") applied to MEM-011a's extraction cost line
// directly: with no price configured, attributeExtractionCost must come
// back Known: false, never a manufactured Numerator of 0 that would
// misreport "extraction cost nothing" as if it were a measured fact.
func TestMEM011a_UnknownPriceIsRecordedUnknownNotZero(t *testing.T) {
	cost := attributeExtractionCost(extractionPrice{}, 1)
	if cost.Known {
		t.Fatalf("cost.Known = true with no configured price, want false (unknown, not zero): %+v", cost)
	}
	if cost.Numerator != 0 {
		t.Fatalf("an unknown cost must not carry a stray non-zero numerator either: %+v", cost)
	}
}

// TestMEM011a_KnownPriceIsChargedExactPriceTimesPasses proves the priced
// side: count extraction passes at a configured price come back to exactly
// price * count, in integer minor units -- no floating point anywhere in
// the arithmetic (AGENTS.md).
func TestMEM011a_KnownPriceIsChargedExactPriceTimesPasses(t *testing.T) {
	usd := mustCurrency(t, "USD")
	// MEM-011a's own framing: five extractors over an eight-attempt episode.
	// Eight closes of ExtractDeterministicFactsAtEpisodeClose is eight
	// passes.
	cost := attributeExtractionCost(extractionPrice{Known: true, MinorUnitsPerPass: 3, Currency: usd}, 8)
	if !cost.Known {
		t.Fatalf("cost.Known = false with a configured price, want true: %+v", cost)
	}
	const want = int64(24) // 8 passes * 3 minor units.
	if cost.Numerator != want || cost.Denominator != 1 {
		t.Fatalf("cost = %d/%d, want %d/1", cost.Numerator, cost.Denominator, want)
	}
	if cost.Currency != usd {
		t.Fatalf("cost.Currency = %q, want %q", cost.Currency, usd)
	}
}

// TestMEM011a_ZeroPassesIsUnknownNotAFreeZero covers a caller that priced
// extraction but recorded no passes at all (e.g. an episode this function
// never reached) -- this must not be conflated with "zero passes ran and
// definitely cost nothing," a claim this function has no evidence for; it
// reports unknown, matching count-based cost figures nobody has facts for.
func TestMEM011a_ZeroPassesIsUnknownNotAFreeZero(t *testing.T) {
	usd := mustCurrency(t, "USD")
	cost := attributeExtractionCost(extractionPrice{Known: true, MinorUnitsPerPass: 5, Currency: usd}, 0)
	if cost.Known {
		t.Fatalf("cost.Known = true for zero passes, want false: %+v", cost)
	}
}

// TestMEM011a_OverflowGuardReturnsUnknownRatherThanWrappedInteger proves the
// exact-integer arithmetic refuses to silently wrap.
func TestMEM011a_OverflowGuardReturnsUnknownRatherThanWrappedInteger(t *testing.T) {
	usd := mustCurrency(t, "USD")
	cost := attributeExtractionCost(
		extractionPrice{Known: true, MinorUnitsPerPass: 1 << 40, Currency: usd},
		1<<40,
	)
	if cost.Known {
		t.Fatalf("an overflowing computation must report unknown rather than a wrapped value: %+v", cost)
	}
}

// TestMEM011a_ExtractDeterministicFactsAtEpisodeCloseReportsItsOwnCostLine is
// the ticket's explicit heavy-test requirement, run against the REAL
// production entry point rather than the pure pricing function alone:
// DeterministicExtractionSummary.Cost is populated (an "own line," not an
// absent field) on a real closed episode, and -- because production wires
// defaultExtractionPrice, which is unknown -- it reads unknown rather than a
// manufactured zero, exactly matching what a caller assembling the run's
// cost summary must see: extraction is unaccounted-for-price, not free.
func TestMEM011a_ExtractDeterministicFactsAtEpisodeCloseReportsItsOwnCostLine(t *testing.T) {
	fixture := newMemoryFactExtractionCoordinatorFixture(t)
	ctx := context.Background()

	closed, err := fixture.repositories.CloseEpisode(ctx, storage.CloseEpisode{
		EpisodeID: fixture.episode.ID, EndingRevision: "deadbeefcafefeed", Outcome: domain.EpisodeOutcomeAccepted,
	})
	if err != nil {
		t.Fatal(err)
	}

	summary, err := ExtractDeterministicFactsAtEpisodeClose(ctx, fixture.repositories, closed)
	if err != nil {
		t.Fatal(err)
	}

	// THE ASSERTION THAT MATTERS: the line is present -- populated by the
	// real production entry point, through defaultExtractionPrice, not
	// merely by the pure attributeExtractionCost function in isolation --
	// and reads unknown, never a manufactured zero. (Duration itself is not
	// asserted positive here: this fixture's episode has no attributable
	// validation checks to extract, so the real work done is small enough
	// that a sub-microsecond wall-clock reading is possible and would make
	// this test flaky on a fast machine; TestMEM011a_KnownPriceIsChargedExactPriceTimesPasses
	// and friends already cover the pricing arithmetic precisely.)
	if summary.Cost.Known {
		t.Fatalf("summary.Cost = %+v, want Known: false -- no infrastructure rate prices extraction yet, "+
			"and reporting Known:true here would claim a fact production does not have", summary.Cost)
	}
	if summary.Cost.Numerator != 0 {
		t.Fatalf("summary.Cost = %+v, an unknown cost must not carry a stray non-zero numerator", summary.Cost)
	}
}

// newMemoryFactExtractionCoordinatorFixture opens a real, closable episode
// through exported storage/coordinator API only, for tests that need to call
// the real ExtractDeterministicFactsAtEpisodeClose entry point rather than
// exercising attributeExtractionCost in isolation.
type memoryFactExtractionCoordinatorFixture struct {
	repositories *storage.Repositories
	episode      storage.Episode
}

func newMemoryFactExtractionCoordinatorFixture(t *testing.T) memoryFactExtractionCoordinatorFixture {
	t.Helper()
	execution, scope, taskID, path := mustOpenRunEpisodeFixture(t)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(context.Background(),
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1, FingerprintHash: repeatMEM011a("e", 64),
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateRunRow(t, path, taskID, runID)
	episode := execution.openRunEpisode(context.Background(), scope, taskID, runID, 1)
	if episode.ID.IsZero() {
		t.Fatal("expected a real episode for this fixture")
	}
	return memoryFactExtractionCoordinatorFixture{repositories: execution.repositories, episode: episode}
}

func repeatMEM011a(character string, count int) string {
	result := ""
	for len(result) < count {
		result += character
	}
	return result[:count]
}
