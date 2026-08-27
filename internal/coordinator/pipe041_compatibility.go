package coordinator

import (
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/pipeline"
)

// checkCompatibility is stage 64's (compatibility, PIPE-041) coordinator
// performer.
//
// pipeline.ValidateCompatibility is real, directly tested, and pure over a
// caller-supplied pipeline.CompatibilityDeclaration (pipeline/
// pipe041_compatibility.go). This wrapper closes the same narrow gap the
// other declaration-shaped wrappers above do: the Performer named the
// pipeline-package validator itself, which does not resolve against
// internal/coordinator's own declarations.
//
// declared distinguishes a run that actually diffed its wire contract and
// evidence-bearing columns against the base revision from one that has
// not. ValidateCompatibility's own doc comment is explicit that "a nil or
// empty declaration is not refused outright ... a run examining no field,
// reading no legacy column, and stating no migration exists at all has
// nothing to report a break in" -- which is exactly why this wrapper cannot
// infer absence from a zero-value CompatibilityDeclaration: an empty
// declaration validates trivially, so calling ValidateCompatibility on one
// nothing derived and reporting the stage held would fabricate a comparison
// this run never performed.
//
// The call site that diffs a run's produced wire contract and
// evidence-bearing columns against the base revision remains Unestablished
// (PIPE-041's own checks.go entry): agent_execution.go is reserved for the
// single wiring packet and is not touched here.
//
// Interface (PIPE-163l/PIPE-163j).
//
// Population: three separable claims, of which exactly one is ever derived
// on a real run. deriveCompatibilityDeclaration
// (agent_compatibility_derive.go) builds FieldSurface entries from
// wireFieldsInSource and nothing else, so ValidateCompatibility's
// legacy-read loop and its migration-direction check have no population to
// run over -- LegacyReads and MigrationDirection reach it zero-valued every
// time. That is stated in the verdict rather than left to be inferred from a
// count of zero (PIPE-163j).
//
// Consumed upstream facts: compatibilityStageOutcome's two-prong
// applicability scan -- a go/ast scan for json/xml/yaml/protobuf struct tags,
// and an import scan for database/sql, encoding/gob, anything containing
// "sqlite", and google.golang.org/protobuf -- and the previous version of
// each produced file, read as `git show HEAD:<file>`.
//
// Produced states: skippedEmptyPopulation, typed, when the applicability
// scan finds no wire surface at all; skippedWith, bare, when nothing was
// derived; broke naming a RemovedFieldError, RenumberedFieldError,
// LegacyValueMisreadError, or UnprovenMigrationDirectionError; held naming
// which of the three rules had a population. Evidence (PIPE-164 envelope):
// claims_measured/claims_unmeasured carry the three-rule split that was
// rules_without_a_population, beside the Extra keys field_surface_count,
// legacy_read_count, migration_direction_declared, error.
//
// Adjacent-stage invariants, pinned in pipe163j_interface_test.go: the
// "previous version" this stage compares against is HEAD, while stage 63's
// is the task's base revision. They coincide only while the run has not
// committed; once it has, HEAD is the run's own produced revision and this
// stage compares the tree against itself.
func checkCompatibility(declaration pipeline.CompatibilityDeclaration, declared bool) stageOutcome {
	if !declared {
		return skippedWith(
			"stage 64's compatibility declaration has not been derived "+
				"from this run's wire contract yet: nothing diffs a run's "+
				"produced wire contract and evidence-bearing columns "+
				"against the base revision, so there is nothing "+
				"pipeline.ValidateCompatibility can honestly validate",
			map[string]any{"reason": "no compatibility declaration was supplied"})
	}
	validated, err := pipeline.ValidateCompatibility(declaration)
	if err != nil {
		return broke(
			"the declared compatibility was refused: "+err.Error(),
			map[string]any{"error": err.Error()})
	}
	// AN UNDERIVED POPULATION IS NOT A POPULATION EXAMINED AND FOUND EMPTY.
	// PIPE-041 states three separable claims -- the wire field surface, the
	// legacy read, and the migration's two directions -- and
	// ValidateCompatibility applies each rule only once the corresponding
	// half of the declaration is non-empty. "The declared compatibility
	// validated", with legacy_read_count: 0 beside it, read as three rules
	// checked and one of them counting zero rows.
	//
	// It is not: deriveCompatibilityDeclaration
	// (agent_compatibility_derive.go) builds FieldSurface entries and
	// nothing else, so on a real run the legacy-read loop and the
	// migration-direction check never execute at all. Stage 59 already
	// recorded this same lesson about its own threat model; this says it for
	// stage 64 (PIPE-163j).
	claims := []string{fmt.Sprintf(
		"%d wire field(s) checked against the previous version",
		len(validated.FieldSurface))}
	var unpopulated []string
	if len(validated.LegacyReads) == 0 {
		unpopulated = append(unpopulated, "legacy-read")
		claims = append(claims, "no legacy read was declared, so that rule "+
			"had nothing to check")
	} else {
		claims = append(claims, fmt.Sprintf(
			"%d legacy read(s) resolved to their column's unknown value",
			len(validated.LegacyReads)))
	}
	if validated.MigrationDirection == (pipeline.MigrationDirectionEvidence{}) {
		unpopulated = append(unpopulated, "migration-direction")
		claims = append(claims, "no migration-direction evidence was "+
			"declared, so that rule had nothing to check")
	} else {
		claims = append(claims, "both migration directions were stated")
	}
	// The three rules as a measured/unmeasured split (PIPE-164d): what was
	// rules_without_a_population is now StageClaims.Unmeasured, and the rules
	// that did have something to check are named beside it rather than left
	// implicit in the prose.
	measured := make([]string, 0, 3)
	for _, rule := range []string{"field-surface", "legacy-read", "migration-direction"} {
		unpopulatedRule := false
		for _, name := range unpopulated {
			if name == rule {
				unpopulatedRule = true
			}
		}
		if !unpopulatedRule {
			measured = append(measured, rule)
		}
	}
	return heldEnvelope(
		strings.Join(claims, "; "),
		pipeline.StageEvidence{
			Claims: &pipeline.StageClaims{Measured: measured, Unmeasured: unpopulated},
			Extra: map[string]any{
				"field_surface_count":          len(validated.FieldSurface),
				"legacy_read_count":            len(validated.LegacyReads),
				"migration_direction_declared": validated.MigrationDirection != (pipeline.MigrationDirectionEvidence{}),
			},
		})
}
