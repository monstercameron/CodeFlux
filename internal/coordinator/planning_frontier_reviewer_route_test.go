package coordinator

import (
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestFrontierReviewerDerivesFromTheReviewedTurn pins the defect that killed
// rung 1's cascade on 2026-08-24: the reviewer for an accepted frontier was
// selected by re-routing the REQUIREMENT at floor 1, while the producer had
// been dispatched at the profile's risk floor. On a trivially-shaped
// requirement the recompute landed BELOW the recorded producer, the seal's
// producer_rank <= reviewer_rank guard matched zero rows, and the failure
// surfaced as "record planning phase review: database write conflict". The
// reviewer must be derived from the turn row it judges — the only record of
// who actually produced the frontier.
func TestFrontierReviewerDerivesFromTheReviewedTurn(t *testing.T) {
	settings := pipeline.Settings{
		ModelLadder:  pipeline.DefaultLadder(),
		PlanningRung: pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
	}
	cases := []struct {
		name     string
		producer storage.PlanningPhaseTurn
		wantRung string
		wantRank uint8
	}{
		{
			// The rung-1 shape: a trivial requirement whose producer was
			// floored to sol:low rank 3 by the adaptive profile. A floor-1
			// requirement recompute chose terra:low rank 2 here, which the
			// seal refuses.
			name: "profile-floored producer on a trivial requirement",
			producer: storage.PlanningPhaseTurn{
				ModelIdentifier: pipeline.ModelSol, ModelEffort: pipeline.EffortLow, ProducerRank: 3,
			},
			wantRung: pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
			wantRank: 4,
		},
		{
			name: "bottom-rung producer reviews one above",
			producer: storage.PlanningPhaseTurn{
				ModelIdentifier: pipeline.ModelLuna, ModelEffort: pipeline.EffortLow, ProducerRank: 1,
			},
			wantRung: pipeline.Rung{Model: pipeline.ModelTerra, Effort: pipeline.EffortLow}.String(),
			wantRank: 2,
		},
		{
			// At the ceiling there is no rung above; the reviewer stays on the
			// producer's rung but its rank still exceeds the recorded
			// producer_rank, which is what the seal's guard demands.
			name: "ceiling producer keeps its rung and still out-ranks",
			producer: storage.PlanningPhaseTurn{
				ModelIdentifier: pipeline.ModelSol, ModelEffort: pipeline.EffortHigh, ProducerRank: 4,
			},
			wantRung: pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
			wantRank: 5,
		},
		{
			// A coordinator-derived turn's producer is not a ladder rung.
			// The reviewer must still be a real, escalatable model — rung 1's
			// behavior phase abandoned the cascade when this string was
			// handed to the escalator verbatim — and must out-rank the
			// recorded producer.
			name: "deterministic coordinator producer reviews on the planning rung",
			producer: storage.PlanningPhaseTurn{
				ModelIdentifier: "codeflux-coordinator", ModelEffort: "deterministic", ProducerRank: 3,
			},
			wantRung: pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
			wantRank: 4,
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			rung, rank := planningFrontierReviewerRoute(settings, test.producer)
			if rung != test.wantRung || rank != test.wantRank {
				t.Fatalf("reviewer = %s rank %d, want %s rank %d",
					rung, rank, test.wantRung, test.wantRank)
			}
			if rank < test.producer.ProducerRank {
				t.Fatalf("reviewer rank %d is below the recorded producer rank %d, which the review seal refuses outright",
					rank, test.producer.ProducerRank)
			}
		})
	}
}
