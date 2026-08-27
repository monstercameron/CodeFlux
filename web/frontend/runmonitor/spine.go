package runmonitor

import (
	"sort"

	"codeflux.dev/codeflux/internal/pipeline"
)

// SpineGroup is one phase's complete slice of the declared flow: every stage
// in flow order, with recorded outcomes overlaid by stable stage name.
// Unrecorded counts the StageViews whose State is empty. Those views are not
// fabricated outcomes; they are declarations rendered explicitly as "not
// reached" so the monitor can show the whole flow without claiming work ran.
type SpineGroup struct {
	Phase      pipeline.Phase
	Stages     []StageView
	Unrecorded int
}

// Spine orders the monitor's stages into the flow's phases for rendering.
//
// Groups appear in pipeline.Phases order regardless of what has been
// recorded, so the spine's shape is stable while the run works. Stages
// inside a group are ordered by the current binary's declaration. A ledger
// row overlays that declaration only when its stable name matches; rows from
// a different flow revision that this binary does not declare are not
// silently dropped, but land in unphased for the component to report.
func Spine(m Monitor) (groups []SpineGroup, unphased []StageView) {
	groups = make([]SpineGroup, len(pipeline.Phases))
	type position struct {
		group int
		stage int
	}
	declared := make(map[string]position, len(pipeline.Flow))
	for i, phase := range pipeline.Phases {
		groups[i].Phase = phase
	}
	for _, stage := range pipeline.Flow {
		phase, ok := pipeline.PhaseOf(stage.Number)
		if !ok {
			continue
		}
		for i := range groups {
			if groups[i].Phase == phase {
				groups[i].Stages = append(groups[i].Stages, StageView{
					Number: stage.Number,
					Name:   stage.Name,
				})
				declared[stage.Name] = position{group: i, stage: len(groups[i].Stages) - 1}
				break
			}
		}
	}
	for name, view := range m.Stages {
		pos, ok := declared[name]
		if !ok {
			unphased = append(unphased, view)
			continue
		}
		// The current declaration owns the visible address and name. The
		// ledger owns only the outcome and measurement overlay.
		current := groups[pos.group].Stages[pos.stage]
		current.State = view.State
		current.ElapsedMeasured = view.ElapsedMeasured
		current.Elapsed = view.Elapsed
		current.History = view.History
		current.Evidence = view.Evidence
		current.Disclosure = view.Disclosure
		groups[pos.group].Stages[pos.stage] = current
	}
	// No wire reports a stage as actively executing yet. The most honest
	// frontier available to this projection is therefore the first declared
	// stage without a ledger row. Mark exactly that stage current; once every
	// declaration has a result, the completed flow has no current stage.
	for _, stage := range pipeline.Flow {
		if _, recorded := m.Stages[stage.Name]; recorded {
			continue
		}
		pos, ok := declared[stage.Name]
		if !ok {
			continue
		}
		current := groups[pos.group].Stages[pos.stage]
		current.Current = true
		groups[pos.group].Stages[pos.stage] = current
		break
	}
	for i := range groups {
		stages := groups[i].Stages
		sort.Slice(stages, func(a, b int) bool { return stages[a].Number < stages[b].Number })
		for _, stage := range stages {
			if stage.State == "" {
				groups[i].Unrecorded++
			}
		}
	}
	sort.Slice(unphased, func(a, b int) bool { return unphased[a].Number < unphased[b].Number })
	return groups, unphased
}

// DeclaredByPhase counts how many stages the flow declares per phase, using
// PhaseOf so appended registration stages file under their work phase here
// exactly as they do in Monitor.Rollups.
func DeclaredByPhase() map[pipeline.Phase]int {
	counts := map[pipeline.Phase]int{}
	for _, stage := range pipeline.Flow {
		if phase, ok := pipeline.PhaseOf(stage.Number); ok {
			counts[phase]++
		}
	}
	return counts
}
