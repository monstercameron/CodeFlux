package coordinator

import (
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// checkDataModel is stage 44's (data-model, PIPE-022) coordinator performer.
//
// The stage's real decision logic is pipeline.ValidateDataModel, which is
// real, directly tested, and pure over a caller-supplied
// pipeline.DataModelDeclaration (see pipeline/pipe022_data_model.go and its
// own test file). What TestPIPE004a_EveryDeclaredStagePerformerExists closes
// is a narrower gap than that logic: pipeline.Checks named
// "ValidateDataModel" as this stage's Performer, which resolves against
// nothing in internal/coordinator's own declarations -- the same package
// every other established Performer in the table names, directly or through
// a thin wrapper like this one (compare checkResourceLifetime's own
// delegation to pipeline.DeclareResourcesAndEffects).
//
// declared distinguishes "a run derived a real DataModelDeclaration from its
// specification" from "nothing has yet" -- the same distinction
// AuditDependencies' budgetComputed parameter draws for stage 48's own
// budget. Calling ValidateDataModel with a fabricated or zero-value
// declaration and reporting the stage held would be exactly the failure
// mode this whole ticket set guards against: an empty declaration validates
// trivially (see ValidateDataModel's own doc comment), so a caller that
// cannot tell "empty because nothing was derived" apart from "empty because
// the specification introduces no type" must not collapse the two into one
// answer.
//
// Wiring an actual call site that adapts a run's specification into a
// DataModelDeclaration remains Unestablished (PIPE-022's own entry in
// checks.go): nothing in AgentExecution.Run, which is reserved for the
// single wiring packet, calls this function yet.
func checkDataModel(decl pipeline.DataModelDeclaration, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 44's data model has not been derived from this run's "+
				"specification yet: nothing adapts a specification into a "+
				"pipeline.DataModelDeclaration for this run, so there is "+
				"nothing pipeline.ValidateDataModel can honestly validate",
			map[string]any{"reason": "no data model declaration was supplied"})
	}
	if err := pipeline.ValidateDataModel(decl); err != nil {
		return broke(
			"the declared data model was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	return held(
		"the declared data model validated: "+strings.Join(decl.TypeNames(), ", "),
		map[string]any{
			"type_count":            len(decl.Types),
			"invariant_count":       len(decl.Invariants),
			"unrepresentable_count": len(decl.UnrepresentableStates),
		})
}
