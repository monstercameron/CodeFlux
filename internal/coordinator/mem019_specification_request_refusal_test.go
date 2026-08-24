package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-019. docs/plan.md §31: "Advisory patterns may not enter the
// specification request at all... no gate downstream catches a wrong
// decomposition and the error is paid on every rung of every attempt."
// TODOS.md:7154. This is a hard refusal, not a preference: the specification
// (planning) surface must never carry a learned, gate-derived observation,
// regardless of which gate it came from or what rung the run is on.
//
// The mechanism under test, contextItemsForSurface/selectedForSurface in
// run_lessons.go, takes no rung parameter at all -- planning is called once,
// before any attempt runs, with no ladder position to vary. "At any rung"
// therefore holds structurally: there is no code path by which a rung could
// select learned content into planning. This file proves that by exhausting
// the gate vocabulary a rung's StageModels override could ever pin (the four
// pipeline.ModelBearingStages()) plus a representative non-model-bearing
// gate, and confirming none of their learned lessons ever reach the
// specification surface.

// mem019RecordedLearnedLesson opens a real attempt-backed episode and records
// one genuine, evidence-linked learned lesson for the given gate -- not a
// synthetic ProjectLesson row, so this exercises exactly the same admission
// path loadPreventiveLessons uses in production.
//
// A gate with no sharpLessons entry cannot produce a learned lesson through
// this mechanism at all (lessonStatement returns ""), so ok is false: there
// is nothing that could leak for that gate, which is itself part of what
// makes the refusal hold "at any rung" -- two of the four ModelBearingStages
// gates (atom-verification, end-to-end-tests) have no sharpLessons entry
// today, and the caller must not manufacture a fixture that couldn't occur.
func mem019RecordedLearnedLesson(t *testing.T, gate string) (execution *AgentExecution, scope agentScope, statement string, ok bool) {
	t.Helper()
	ctx := t.Context()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	hash := strings.Repeat("f", 64)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1, FingerprintHash: hash,
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	if episode.ID.IsZero() {
		t.Fatal("expected an episode")
	}
	because := "the gate refused the work"
	execution.recordAttemptTransition(ctx, episode, 1, gate, because,
		"gpt-5.6-luna:low", storage.EpisodeAttemptOutcomeSentBack)
	statement = lessonStatement(gate, because, "")
	if statement == "" {
		return execution, scope, "", false
	}
	execution.recordRunLesson(ctx, scope, gate, because, "", "")
	return execution, scope, statement, true
}

func TestMEM019_ALearnedLessonNeverReachesThePlanningSurface(t *testing.T) {
	// Every gate a per-stage rung override could ever pin (the only four
	// gates that can send work back at all), plus a representative
	// non-model-bearing gate, to prove the refusal does not depend on which
	// gate produced the lesson.
	gates := append([]string{"completeness"}, pipeline.ModelBearingStages()...)
	for _, gate := range gates {
		t.Run(gate, func(t *testing.T) {
			execution, scope, statement, ok := mem019RecordedLearnedLesson(t, gate)
			if !ok {
				t.Skipf("gate %q has no sharpLessons entry, so it cannot produce a learned lesson to leak", gate)
			}
			flight := execution.loadPreventiveLessons(t.Context(), scope)
			if len(flight.presented) != 1 {
				t.Fatalf("precondition: expected the learned lesson to be admitted for SOME surface, got %#v", flight)
			}

			items := flight.contextItemsForSurface(memorySurfacePlanning, scope.requirement)
			for _, item := range items {
				if strings.Contains(item.ContentRedacted, statement) {
					t.Fatalf("gate %q: learned lesson leaked into the specification/planning surface:\n%s",
						gate, item.ContentRedacted)
				}
			}

			// The same must hold for evidenceForSurface, which is what an
			// audit trail reads: a leak that only escaped rendering but was
			// still recorded as "presented" for planning would be just as
			// real a violation.
			evidence := flight.evidenceForSurface(memorySurfacePlanning, scope.requirement)
			for _, presented := range evidence["presented"].([]map[string]string) {
				if presented["statement"] == statement {
					t.Fatalf("gate %q: learned lesson recorded as presented to the planning surface in the audit trail", gate)
				}
			}
		})
	}
}

func TestMEM019_RefusalHoldsRegardlessOfTheGateAPinnedRungWouldSelect(t *testing.T) {
	// "At any rung": simulate every rung a project's StageModels override
	// could pin a model-bearing gate to, and confirm each one's learned
	// lesson is refused identically. Settings.RungForStage plays no role in
	// contextItemsForSurface's decision at all -- this test demonstrates that
	// by varying the gate (the only axis a pin acts on) and finding the
	// refusal invariant, which is the structural reason "any rung" holds.
	for _, rung := range []string{
		pipeline.Rung{Model: pipeline.ModelLuna, Effort: pipeline.EffortLow}.String(),
		pipeline.Rung{Model: pipeline.ModelTerra, Effort: pipeline.EffortMedium}.String(),
		pipeline.Rung{Model: pipeline.ModelSol, Effort: pipeline.EffortHigh}.String(),
	} {
		t.Run(rung, func(t *testing.T) {
			for _, gate := range pipeline.ModelBearingStages() {
				execution, scope, statement, ok := mem019RecordedLearnedLesson(t, gate)
				if !ok {
					continue
				}
				settings := pipeline.DefaultSettings()
				settings.StageModels = map[string]string{gate: rung}
				if err := settings.Validate(); err != nil {
					t.Fatalf("gate %q rung %q: settings invalid: %v", gate, rung, err)
				}
				flight := execution.loadPreventiveLessons(t.Context(), scope)
				items := flight.contextItemsForSurface(memorySurfacePlanning, scope.requirement)
				for _, item := range items {
					if strings.Contains(item.ContentRedacted, statement) {
						t.Fatalf("gate %q pinned to rung %q: learned lesson reached planning", gate, rung)
					}
				}
			}
		})
	}
}

func TestMEM019_PreseededMechanicalPolicyIsUnaffectedByTheRefusal(t *testing.T) {
	// MEM-019 refuses LEARNED advisory material, not the versioned
	// mechanical-policy bootstrap pack (docs/plan.md's "Versioned Preseeded
	// Coding-Policy Memory" section: eligible on the first attempt because it
	// is a product mechanical policy, not an advisory hypothesis). A test
	// that made planning empty entirely would be over-refusing, which is its
	// own defect.
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	scope.requirement = "parse structured integer input and aggregate it safely"
	execution.ensurePreseededLessons(t.Context(), scope)
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	items := flight.contextItemsForSurface(memorySurfacePlanning, scope.requirement)
	if len(items) != 1 {
		t.Fatalf("preseeded mechanical policy did not reach planning: %#v", items)
	}
}
