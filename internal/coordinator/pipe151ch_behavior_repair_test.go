package coordinator

// PIPE-151ch: a deterministic behavior repair used to invalidate the
// blocked-but-accepted behavior artifact in the CALLER's frontier before
// deriving. That corrupted the shared node slice and made the transition's
// previous-frontier validation fail with "planning obligation
// 'behavior-obligation-program' has no active source" -- rung 159's first
// cascade died exactly there (2026-08-24, root 20260824T021655Z) and
// degraded to the requirement parser, which produced a single-package
// transcript-gamer the minPackages gate then killed.
//
// The fixture is that run's real revision-6 frontier: interface, semantics
// and architecture cleared by hostile review, plus the model-authored
// behavior artifact the review blocked.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/planning"
)

func TestPIPE151ch_BehaviorRepairSupersedesBlockedArtifact(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "pipe151ch_rung159_rev6_frontier.json"))
	if err != nil {
		t.Fatalf("fixture: %v", err)
	}
	var frontier planning.Graph
	if err := json.Unmarshal(raw, &frontier); err != nil {
		t.Fatalf("decode fixture: %v", err)
	}
	if err := frontier.Validate(); err != nil {
		t.Fatalf("the persisted revision-6 frontier must be valid on its own: %v", err)
	}

	proposed, _, _, reply, _, err := deterministicBehaviorEvidence(frontier)
	if err != nil {
		t.Fatalf("repair derivation on the blocked frontier: %v", err)
	}

	// The caller's frontier stays untouched: the correction exists only in
	// the proposed graph, never as a mutation of the shared node slice.
	for _, node := range frontier.Nodes {
		if node.Phase == planning.PhaseBehavior && node.State != planning.NodeAccepted {
			t.Fatalf("derivation mutated the caller's frontier: %s became %s", node.ID, node.State)
		}
	}

	var oldInvalidated, newAccepted bool
	newNodeID := ""
	for _, node := range proposed.Nodes {
		if node.ID == "behavior-program" && node.State == planning.NodeInvalidated {
			oldInvalidated = true
		}
		if strings.HasPrefix(node.ID, "behavior-program-r") && node.State == planning.NodeAccepted {
			newAccepted, newNodeID = true, node.ID
		}
	}
	if !oldInvalidated || !newAccepted {
		t.Fatalf("proposal must invalidate the blocked artifact and accept a suffixed replacement (invalidated=%v accepted=%v)", oldInvalidated, newAccepted)
	}

	var supersededToward string
	for _, obligation := range proposed.Obligations {
		if obligation.ID == "behavior-obligation-program" {
			if obligation.State != planning.ObligationSuperseded {
				t.Fatalf("prior obligation must be superseded, is %s", obligation.State)
			}
			supersededToward = obligation.SupersededByID
		}
	}
	if !strings.HasPrefix(supersededToward, "behavior-obligation-program-r") {
		t.Fatalf("prior obligation must name the replacement as successor, names %q", supersededToward)
	}

	// Phase conservation: the replacement consumes the superseded prior
	// obligation with the one disposition allowed to consume an inactive one.
	var consumedSuperseded bool
	for _, disposition := range proposed.Dispositions {
		if disposition.PhaseNodeID == newNodeID &&
			disposition.InputObligationID == "behavior-obligation-program" &&
			disposition.Kind == planning.DispositionSuperseded {
			consumedSuperseded = true
		}
	}
	if !consumedSuperseded {
		t.Fatal("replacement must consume the prior obligation with DispositionSuperseded")
	}

	if err := planning.ValidateTransition(frontier, proposed, planning.PhaseBehavior); err != nil {
		t.Fatalf("the repair transition must validate against the untouched frontier: %v", err)
	}
	if strings.TrimSpace(reply) == "" {
		t.Fatal("derivation evidence reply must not be empty")
	}
}
