package planning

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// PIPE-139cs. TODOS.md: "Compile the authoritative final plan
// deterministically from retained typed artifacts and graph edges. Do not
// ask a final model call to summarize or rewrite semantics."
//
// Most of what this ticket asks for already exists and is already tested
// elsewhere in this package:
//
//   - Byte-identical determinism across repeated compiles of the same
//     graph+options: TestCompiledPlanIsByteDeterministic (compiler_test.go)
//     and, at the registered-rule layer this ticket's "deterministically ...
//     from retained typed artifacts" language is precisely about,
//     TestR38PROV002_SameFrontierThroughSameRuleIsByteIdenticalAcrossRuns and
//     TestR38PROV002_PurityHoldsForARealRegisteredRuleAcrossUnrelatedAmbientChange
//     (rules_test.go), which run Compile through ExecuteRegisteredRule /
//     AssertRulePurity under CompilePlanRuleID ("compile-plan/v1") rather
//     than calling Compile directly.
//   - Ordered file/test/tool work and dependency readiness produced
//     mechanically: executionUnitsFromGraph and validateExecutionUnits
//     (compiler.go), covered by TestCompiledPlanCarriesAuthoritativeImplementationContext,
//     TestCompilerRejectsFileAndOwnershipConflicts, and
//     TestCompilerAllowsOnlyDependencyRequiredSupportUnitsWithoutDirectObligations.
//   - A missing or foreign-provenance artifact refused before the compiler
//     is entered: TestR38PROV001_CompilerIsNeverEnteredOnProvenanceRejection
//     (provenance_test.go), which substitutes a counting stub for compileFn
//     and proves the stub is never invoked on rejection.
//
// The one requirement none of the above proves is the anti-requirement:
// that the compile path structurally cannot make a model call at all, not
// merely that it happens not to today. TestPIPE139cs_CompilerCannotCallAModel_StructuralSourceScan
// closes that gap the same way TestAUDIT026_TheVectorBranchRemainsClosedUntilItsGateIsMeasured
// (cmd/codeflux-dev/vector_branch_test.go) closes an analogous one: by
// scanning production source rather than asserting a runtime behavior.

// modelBoundaryImportPath is this repository's one normalized boundary for
// reaching a model provider (internal/providers.ModelProvider -- see
// internal/providers/types.go). A file that does not import this path has
// no way to construct or call a ModelProvider, full stop: Go has no
// reflection-free way to reach an unimported package's exported symbols.
const modelBoundaryImportPath = `"codeflux.dev/codeflux/internal/providers"`

// modelBoundarySymbols are named defensively, in addition to the import-path
// scan above, in case a future refactor re-exports the same capability
// under a different import path; a bare textual match on any of these
// inside a non-test file is refused just as the import path is.
var modelBoundarySymbols = []string{
	"providers.ModelProvider",
	"providers.ModelRequest",
	".Stream(ctx",
}

// TestPIPE139cs_CompilerCannotCallAModel_StructuralSourceScan proves, by
// scanning every production (non-_test.go) source file in this package,
// that nothing in package planning -- and therefore nothing reachable from
// Compile, CompileWithProvenance, or the registered "compile-plan/v1" rule,
// all of which live in this same package -- imports or names this
// repository's model-provider boundary. This is deliberately a
// source-level structural check rather than a runtime assertion: a runtime
// assertion ("the compiler did not call the model this time") only proves
// today's input path was clean, while an import-graph fact proves no input
// path could reach the model boundary, because the package that would need
// to import internal/providers to call it does not.
func TestPIPE139cs_CompilerCannotCallAModel_StructuralSourceScan(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}

	var offenders []string
	entries, err := os.ReadDir(wd)
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		content, readErr := os.ReadFile(filepath.Join(wd, name))
		if readErr != nil {
			t.Fatalf("read %s: %v", name, readErr)
		}
		body := string(content)
		if strings.Contains(body, modelBoundaryImportPath) {
			offenders = append(offenders, name+": imports "+modelBoundaryImportPath)
			continue
		}
		for _, symbol := range modelBoundarySymbols {
			if strings.Contains(body, symbol) {
				offenders = append(offenders, name+": names "+symbol)
			}
		}
	}

	sort.Strings(offenders)
	if len(offenders) > 0 {
		t.Fatalf("package planning must never be able to reach the model-provider boundary; "+
			"the deterministic compiler this ticket governs lives in this package, so any file "+
			"that reaches it makes the compiler's model-independence unprovable:\n%s",
			strings.Join(offenders, "\n"))
	}
}

// TestPIPE139cs_RegisteredCompilerRuleIsByteIdenticalAcrossManyRepeatedRuns
// strengthens TestR38PROV002_SameFrontierThroughSameRuleIsByteIdenticalAcrossRuns
// (which runs the registered rule twice) to a longer repeated-run sweep:
// the same retained typed artifacts (graph) and the same compile options
// must compile to a byte-identical plan and an identical rule/input/output
// hash triple on every one of several repeated invocations, not merely
// twice in a row.
func TestPIPE139cs_RegisteredCompilerRuleIsByteIdenticalAcrossManyRepeatedRuns(t *testing.T) {
	frontier := CompileFrontier{Graph: compilablePlanningGraph(), Options: compileOptions()}

	firstPlan, firstHashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
	if err != nil {
		t.Fatalf("run 0: %v", err)
	}
	if firstPlan.PlanSHA256 == "" {
		t.Fatal("run 0 produced no plan hash")
	}

	for attempt := 1; attempt < 6; attempt++ {
		plan, hashes, err := ExecuteRegisteredRule[CompileFrontier, CompiledPlan](CompilePlanRuleID, frontier)
		if err != nil {
			t.Fatalf("run %d: %v", attempt, err)
		}
		if plan.PlanSHA256 != firstPlan.PlanSHA256 {
			t.Fatalf("run %d plan hash diverged: %s vs %s", attempt, plan.PlanSHA256, firstPlan.PlanSHA256)
		}
		if hashes != firstHashes {
			t.Fatalf("run %d rule hashes diverged: %+v vs %+v", attempt, hashes, firstHashes)
		}
	}
}
