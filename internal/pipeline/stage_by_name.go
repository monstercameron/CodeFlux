package pipeline

// StageByName returns the stage in Flow carrying this name (PIPE-045a).
//
// A stage's number orders the flow and shifts when a stage is inserted; its
// name is what a historical ledger row keeps meaning across that shift,
// because RecordPipelineStageResult bakes the name onto the row once, at
// write time, from whatever Flow declared then. A reader reconciling an old
// row against the CURRENT binary's vocabulary -- which is exactly what
// ClassifyDecline does -- must resolve through the name, not the row's own
// persisted number: the number answers "what did the flow look like when
// this was written", and only the name still answers "which stage was this".
func StageByName(name string) (Stage, bool) {
	for _, stage := range Flow {
		if stage.Name == name {
			return stage, true
		}
	}
	return Stage{}, false
}

// CheckForName is CheckFor, keyed by the stage's name rather than its number
// (PIPE-045a), for the identical reason StageByName exists: a historical
// row's classification has to be re-derived against the check the CURRENT
// binary binds to that stage's NAME, not against whatever check its stale
// persisted Number happens to name in today's table after a renumber.
//
// CheckFor itself is left untouched and keeps its own callers (in
// particular internal/coordinator/stage_correction_scheduler.go, which
// reasons about the stage a run is deciding RIGHT NOW, under the flow's
// current numbering, where the row does not yet exist to have gone stale).
// This is a second entry point into the same Checks table, not a
// replacement for the first.
func CheckForName(name string) (StageCheck, bool) {
	for _, check := range Checks {
		stage, ok := StageByNumber(check.Stage)
		if ok && stage.Name == name {
			return check, true
		}
	}
	return StageCheck{}, false
}
