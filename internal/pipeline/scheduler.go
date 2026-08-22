package pipeline

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"
)

// RestrictToStages narrows a requirements table to exactly the given stages,
// dropping any Requires entry that names a stage outside the set (PIPE-058a).
//
// A caller scheduling only part of the flow — examineStructure decides a
// fixed subset of Flow, never the whole thing in one pass — needs a graph
// that is self-contained over exactly what it is about to run. Requirements
// itself is written against the whole flow: an entry like
// StageAtomDocumentation's names StageAtomFuzz and StageAtomMutation, which
// belong to a later pass the caller has not reached yet. Left in, those
// edges would never be satisfiable inside this call and the stage would
// never become ready; the caller does not want that stricter answer, it
// wants the graph restricted to what it actually controls, on the
// understanding that anything pruned away was already decided (or will be,
// by a later call) outside this one.
//
// A dependency that survives the restriction is kept exactly as
// Requirements declared it, in whatever order the caller's stage list
// named it, and the returned table is not itself validated: the caller is
// expected to run it straight through RunConcurrently, which validates the
// shape it actually needs (every requirement present, no forward edge)
// rather than the acyclic/reachable properties ValidateRequirementsTable
// checks for the unrestricted, whole-flow table.
func RestrictToStages(requirements []Requirement, stages []Number) []Requirement {
	included := make(map[Number]bool, len(stages))
	for _, stage := range stages {
		included[stage] = true
	}
	byStage := make(map[Number][]Number, len(requirements))
	for _, requirement := range requirements {
		byStage[requirement.Stage] = requirement.Requires
	}
	restricted := make([]Requirement, 0, len(stages))
	for _, stage := range stages {
		var kept []Number
		for _, dependency := range byStage[stage] {
			if included[dependency] {
				kept = append(kept, dependency)
			}
		}
		restricted = append(restricted, Requirement{Stage: stage, Requires: kept})
	}
	return restricted
}

// Runner performs one stage's check and reports its outcome in the ledger's
// own vocabulary — a State and the detail a person reads — so
// RunConcurrently can decide whether the stage's dependents may proceed
// (PIPE-063) without knowing anything about what the check actually
// examined. Evidence is returned separately so a Runner that has none is not
// forced to allocate an empty map.
type Runner func(ctx context.Context, stage Number) (state State, detail string, evidence map[string]any)

// Decision is one stage's outcome from a concurrent run, carrying its own
// measured span so a caller's ledger can stamp a real per-check start
// rather than inferring one from when a neighbouring stage happened to
// finish. That inference is what PIPE-006 originally did and is exactly
// what stops being correct the moment stages run concurrently: "the
// previous stage's finish" is not well defined for a stage that started
// before its sibling in the same wave recorded anything.
type Decision struct {
	Stage      Number
	State      State
	Detail     string
	Evidence   map[string]any
	StartedAt  time.Time
	FinishedAt time.Time
	// Measured is true for every stage RunConcurrently actually invoked: its
	// Runner call is individually timed, immediately around the call, by
	// this function rather than inferred from a neighbour. It is false only
	// for a stage this call marked Blocked without ever calling Runner
	// (PIPE-063) — there is no span to report for work that never ran, and
	// reporting StartedAt==FinishedAt for it would be exactly the fabricated
	// instant PIPE-006 exists to refuse.
	Measured bool
}

// ScheduleOptions configures one RunConcurrently call.
type ScheduleOptions struct {
	// MaxWorkers bounds how many goroutines run at once inside one wave;
	// zero or negative means unbounded, limited only by the wave's own
	// width, which is itself bounded by the number of stages the caller
	// restricted the graph to. It exists so a test can pin it to one and
	// compare the result against an unbounded run (PIPE-064): the same
	// requirements, the same classes, and a Runner with no hidden shared
	// state must produce identical Decisions either way, because a stage's
	// verdict must not depend on how many stages happened to be in flight
	// beside it.
	MaxWorkers int
	// OnWave, when set, is called once per wave with the stages about to run
	// concurrently in it, before any of their Runner calls start. It exists
	// for observability — a caller or a test measuring how wide the
	// scheduler's frontier actually gets against the real tables — and it is
	// never required for correctness: RunConcurrently's own result does not
	// depend on it being set.
	OnWave func(wave []Number)
	// PrerequisiteResults supplies authenticated results for dependencies that
	// are intentionally outside this invocation's correction frontier. They
	// participate in readiness and blocking but are never returned as newly
	// evaluated decisions. This is the safe alternative to deleting external
	// dependency edges with RestrictToStages when performing a correction.
	PrerequisiteResults map[Number]Decision
}

// RunConcurrently executes every stage named in requirements, honoring each
// stage's declared dependency edges and resource class, and reports one
// Decision per stage (PIPE-058a/PIPE-059).
//
// Ready stages are launched as capacity becomes available. Completion of one
// prerequisite immediately unlocks its dependents; they do not wait for an
// unrelated slow sibling from the same launch batch. OnWave observes each
// launch batch, retained under its historical name for wire compatibility.
//
// A stage becomes ready once every stage it Requires has a Decision. A
// stage whose Requires names one whose Decision.State is StateFailed or
// StateBlocked is never given to Runner at all: it is recorded StateBlocked,
// with a detail naming the unmet requirement, and that Blocked state
// propagates to its own dependents the same way in a later round — a chain
// of unmet preconditions blocks all the way down rather than only its
// immediate child (PIPE-063). Skipped and not-implemented dependencies do
// not block: a stage this run had no need of, or cannot perform, is a
// recorded fact its dependents may still build on, the same distinction
// pipelineLedger.blocked already draws from pipelineLedger.record for every
// other state.
//
// Within one wave, at most one exclusive-mutating stage ever runs, and it
// never shares a wave with any other stage of any class: when a wave's
// ready set would otherwise mix an exclusive-mutating stage with others,
// the exclusive-mutating stage (the lowest-numbered, for determinism) is
// run alone and the rest wait for the wave after (PIPE-059).
//
// requirements must not point at a stage requirements itself does not
// declare and PrerequisiteResults does not supply — RestrictToStages
// guarantees this for its own output, and a caller building a table by hand
// must too, because a Requires entry naming an unknown stage can never be
// decided. RunConcurrently refuses to stall on that case: the stage is
// recorded StateBlocked with a detail naming the undecidable requirement,
// and that Blocked state propagates to its dependents like any other
// (PIPE-063), so a malformed table shows up in the ledger instead of as a
// stage that silently vanished from the results.
func RunConcurrently(
	ctx context.Context,
	requirements []Requirement,
	classes map[Number]ResourceClass,
	run Runner,
	options ScheduleOptions,
) []Decision {
	requiresOf := make(map[Number][]Number, len(requirements))
	pending := make(map[Number]bool, len(requirements))
	declared := make(map[Number]bool, len(requirements))
	for _, requirement := range requirements {
		requiresOf[requirement.Stage] = requirement.Requires
		pending[requirement.Stage] = true
		declared[requirement.Stage] = true
	}

	decisions := make(map[Number]Decision, len(requirements))
	for stage, decision := range options.PrerequisiteResults {
		if declared[stage] {
			continue
		}
		decision.Stage = stage
		decisions[stage] = decision
	}
	// A dependency is decidable when this call itself will decide it or a
	// prerequisite result already has. A Requires entry naming anything else
	// can never be satisfied, and the stage carrying it is blocked up front
	// rather than left to vanish from the results.
	decidable := make(map[Number]bool, len(requirements)+len(decisions))
	for stage := range declared {
		decidable[stage] = true
	}
	for stage := range decisions {
		decidable[stage] = true
	}
	running := make(map[Number]bool, len(requirements))
	completed := make(chan Decision, len(requirements))
	for len(pending) > 0 || len(running) > 0 {
		ready, blocked := nextRoundStages(pending, requiresOf, decisions, decidable)
		if len(ready) == 0 && len(blocked) == 0 && len(running) == 0 {
			// Every stage requirements declared has been decided.
			break
		}

		for _, stage := range blocked {
			detail := blockedDetail(stage, requiresOf[stage], decisions, decidable)
			decisions[stage] = Decision{
				Stage: stage, State: StateBlocked, Detail: detail,
				Evidence: map[string]any{}, Measured: false,
			}
			delete(pending, stage)
		}

		launch := make([]Number, 0, len(ready))
		exclusiveRunning := false
		for stage := range running {
			if classes[stage].Exclusive() {
				exclusiveRunning = true
				break
			}
		}
		if !exclusiveRunning {
			if exclusive := lowestExclusive(ready, classes); exclusive != 0 {
				// Once an exclusive stage becomes ready, allow existing readers
				// to drain and run it before admitting more work. This preserves
				// mutation isolation and prevents starvation.
				if len(running) == 0 {
					launch = append(launch, exclusive)
				}
			} else {
				capacity := len(ready)
				if options.MaxWorkers > 0 {
					capacity = options.MaxWorkers - len(running)
				}
				if capacity > len(ready) {
					capacity = len(ready)
				}
				if capacity > 0 {
					launch = append(launch, ready[:capacity]...)
				}
			}
		}
		if len(launch) > 0 && options.OnWave != nil {
			options.OnWave(append([]Number(nil), launch...))
		}
		for _, stage := range launch {
			delete(pending, stage)
			running[stage] = true
			go func(stage Number) {
				started := time.Now()
				state, detail, evidence := run(ctx, stage)
				finished := time.Now()
				if evidence == nil {
					evidence = map[string]any{}
				}
				completed <- Decision{
					Stage: stage, State: state, Detail: detail, Evidence: evidence,
					StartedAt: started, FinishedAt: finished, Measured: true,
				}
			}(stage)
		}
		if len(running) > 0 {
			decision := <-completed
			delete(running, decision.Stage)
			decisions[decision.Stage] = decision
		}
	}

	// PIPE-148e. THE SWEEP THAT KEEPS THE CONTRACT TRUE.
	//
	// A stage whose requirements are decidable-but-never-decided is neither
	// ready nor blocked: nextRoundStages leaves it in neither list, on the
	// reasonable assumption that a later round will decide its dependency. In a
	// CYCLE no later round ever does. The loop then exits with nothing runnable
	// and the stage still pending -- so it was never given a Decision and
	// silently vanished from the results.
	//
	// That contradicts this function's own documented contract directly: a
	// malformed table is supposed to "show up in the ledger instead of as a
	// stage that silently vanished from the results". Vanishing is the one
	// outcome the contract rules out, and it was the outcome.
	//
	// RestrictToStages cannot produce a cycle today, so this is unreachable
	// through the ordinary path -- but PlanWaves reports the same hole, and a
	// caller building a table by hand is explicitly supported. A stage that
	// disappears is worse than one recorded blocked: a reader counting stages
	// finds the count short and has nothing to attribute it to.
	//
	// The details are computed for EVERY swept stage before any of them is
	// written. Writing as it goes would make each stage's diagnostic depend on
	// map iteration order: the second stage of a two-stage cycle would find its
	// dependency already decided by the sweep itself and report "no requirement
	// remained undecided", which is both untrue and unreproducible between
	// runs. What each stage describes is the state at the moment the loop gave
	// up, which is the same state for all of them.
	swept := make(map[Number]string, len(pending))
	for stage := range pending {
		swept[stage] = cyclicDetail(stage, requiresOf[stage], decisions)
	}
	for stage, detail := range swept {
		decisions[stage] = Decision{
			Stage: stage, State: StateBlocked, Detail: detail,
			Evidence: map[string]any{}, Measured: false,
		}
	}

	results := make([]Decision, 0, len(decisions))
	for stage, decision := range decisions {
		if !declared[stage] {
			continue
		}
		results = append(results, decision)
	}
	sort.Slice(results, func(first, second int) bool {
		return results[first].Stage < results[second].Stage
	})
	return results
}

// nextRoundStages splits every still-pending stage into the ones ready to
// run now and the ones an unmet requirement rules out — one that failed,
// was itself blocked, or names a stage nothing in this call can ever
// decide — leaving every other pending stage, one still waiting on a
// requirement that has not been decided yet, in neither list, to be
// reconsidered on a later round.
func nextRoundStages(
	pending map[Number]bool,
	requiresOf map[Number][]Number,
	decisions map[Number]Decision,
	decidable map[Number]bool,
) (ready, blocked []Number) {
	for stage := range pending {
		satisfied := true
		unmet := false
		for _, dependency := range requiresOf[stage] {
			decision, decided := decisions[dependency]
			if !decided {
				if !decidable[dependency] {
					unmet = true
					break
				}
				satisfied = false
				break
			}
			if decision.State == StateFailed || decision.State == StateBlocked {
				unmet = true
				break
			}
		}
		switch {
		case unmet:
			blocked = append(blocked, stage)
		case satisfied:
			ready = append(ready, stage)
		}
	}
	sort.Slice(ready, func(first, second int) bool { return ready[first] < ready[second] })
	sort.Slice(blocked, func(first, second int) bool { return blocked[first] < blocked[second] })
	return ready, blocked
}

// blockedDetail names the first unmet requirement a stage was blocked on, in
// requirement-declaration order, so the message points at one concrete
// cause rather than listing every requirement whether or not it was the
// problem.
func blockedDetail(
	stage Number,
	requires []Number,
	decisions map[Number]Decision,
	decidable map[Number]bool,
) string {
	for _, dependency := range requires {
		decision, decided := decisions[dependency]
		if !decided {
			if !decidable[dependency] {
				name := fmt.Sprintf("stage %d", dependency)
				if described, found := StageByNumber(dependency); found {
					name = fmt.Sprintf("%d (%s)", dependency, described.Name)
				}
				return fmt.Sprintf(
					"blocked: this stage requires %s, which this table neither "+
						"declares nor supplies a prerequisite result for, so it "+
						"can never be decided; the requirement table is malformed",
					name)
			}
			continue
		}
		if decision.State != StateFailed && decision.State != StateBlocked {
			continue
		}
		name := fmt.Sprintf("stage %d", dependency)
		if described, found := StageByNumber(dependency); found {
			name = fmt.Sprintf("%d (%s)", dependency, described.Name)
		}
		verb := "failed"
		if decision.State == StateBlocked {
			verb = "was itself blocked"
		}
		return fmt.Sprintf(
			"blocked: this stage requires %s, which %s, so running this "+
				"stage's check would be wasted work computed over a known-"+
				"broken precondition", name, verb)
	}
	return fmt.Sprintf(
		"blocked: stage %d requires a stage that did not hold, but the "+
			"specific one could not be identified", stage)
}

// lowestExclusive returns the lowest-numbered exclusive-mutating stage in a
// ready set, or zero when none of them is exclusive. wave is expected
// sorted, which nextRoundStages already guarantees, so "lowest" and "first"
// agree without a second sort here.
func lowestExclusive(wave []Number, classes map[Number]ResourceClass) Number {
	for _, stage := range wave {
		if classes[stage].Exclusive() {
			return stage
		}
	}
	return 0
}

// PlanWaves computes the wave partition RunConcurrently would produce if
// every stage held, without running anything.
//
// It exists so a caller — or a test measuring this table's actual
// concurrency, such as the widest frontier PIPE-058 reports — can ask "how
// wide does this get" without a Runner or a worktree, and so RunConcurrently
// itself never needs to expose its internal round loop for that purpose.
// The answer can differ from a real run's actual waves whenever a stage
// fails: a failure blocks its dependents immediately, in the same round it
// is decided, which removes them from every later wave PlanWaves would
// otherwise have placed them in. PlanWaves is therefore the schedule's best
// case, not a prediction of every run.
func PlanWaves(
	requirements []Requirement,
	classes map[Number]ResourceClass,
) [][]Number {
	var waves [][]Number
	options := ScheduleOptions{
		OnWave: func(wave []Number) {
			waves = append(waves, wave)
		},
	}
	holdEverything := func(_ context.Context, _ Number) (State, string, map[string]any) {
		return StateSatisfied, "", nil
	}
	RunConcurrently(context.Background(), requirements, classes, holdEverything, options)
	return waves
}

// cyclicDetail names why a stage was still pending when nothing was left to
// run (PIPE-148e).
//
// It names the undecided requirements rather than asserting "cycle", because
// the sweep cannot distinguish a true cycle from a requirement whose decider
// was removed from the table -- and a detail that claims the wrong cause sends
// the reader looking for the wrong thing. What it can say for certain is which
// dependencies never got decided, which is the fact that actually points at the
// defect.
func cyclicDetail(stage Number, requires []Number, decisions map[Number]Decision) string {
	undecided := make([]string, 0, len(requires))
	for _, dependency := range requires {
		if _, decided := decisions[dependency]; !decided {
			named, found := StageByNumber(dependency)
			if found {
				undecided = append(undecided, fmt.Sprintf("%d (%s)", dependency, named.Name))
				continue
			}
			undecided = append(undecided, fmt.Sprintf("%d", dependency))
		}
	}
	if len(undecided) == 0 {
		// Reachable only if a dependency was decided after the readiness pass
		// that left this stage pending, which the single-threaded sweep makes
		// impossible today. Saying so is better than an empty detail.
		return "stage never became runnable and no requirement remained undecided; " +
			"the requirements table is malformed in a way this diagnostic cannot name"
	}
	return fmt.Sprintf(
		"stage never became runnable: requirement(s) %s were never decided, which is "+
			"a dependency cycle or a requirement naming a stage nothing decides",
		strings.Join(undecided, ", "))
}
