package coordinator

import (
	"sort"
	"strings"
	"testing"
)

// PIPE-164: the migrated-file registry.
//
// Four lanes migrate their own file sets onto the envelope constructors
// concurrently, one wave at a time, and the tree has to stay green between
// waves. That means "has this file been migrated" is a fact several lanes need
// to agree on while none of them can see the others' work in progress.
//
// This is that fact, in one place. It replaces PIPE-164a's
// TestPIPE164a_NoStageHasBeenMigratedYet, which asserted the opposite and had
// exactly one job: stop a wave starting inside the envelope ticket. That job
// is done; the job now is to stop a wave landing half-finished, or a file
// drifting onto the helpers without anyone deciding it should.
//
// The registry is deliberately a flat sorted slice of bare file names, one per
// line, so a lane reports its list and the integration lane appends single
// lines in sorted position. No grouping, no nesting, no per-wave sublists:
// those all turn a one-line append into a merge conflict between concurrent
// lanes, which is the exact cost this shape exists to avoid.
//
// KEEP SORTED. TestPIPE164_TheMigratedFileRegistryIsSortedAndUnique enforces
// it, so an append in the wrong position fails immediately rather than making
// the next lane's diff unreadable.
//
// PROVENANCE IS A TRAILING COMMENT, not a second slice. Grouping by wave reads
// better and breaks the thing this list is for: two lanes appending to two
// different groups in one file is a merge conflict, and appending to one
// sorted list is a line. The comment carries the provenance at zero cost to
// that.
//
// "observed, lane unconfirmed" means the file was already calling the
// constructors when wave 164b measured the tree, having been migrated by
// another lane working concurrently. Lane D cannot vouch for those lists --
// it did not write them and cannot see whether they are complete. The
// integration lane replaces each such comment with the owning wave as that
// lane reports its file list. Until it does, the entry is honest about what
// is known: the call sites are in the tree, and who put them there is not
// recorded here.
var pipe164MigratedFiles = []string{
	"agent_proof_obligations.go",          // 164d, lane A
	"agent_stage_appended.go",             // 164d, lane A
	"agent_stage_cases.go",                // 164b, lane D
	"agent_stage_checks.go",               // 164b, lane D
	"agent_stage_completeness.go",         // 164b, lane D
	"agent_stage_crash_recovery.go",       // 164e, lane B
	"agent_stage_delivery.go",             // 164d, lane A
	"agent_stage_molecule_mutation.go",    // 164c, lane C
	"agent_stage_mutation.go",             // 164b, lane D
	"agent_stage_obligations.go",          // 164b, lane D
	"agent_stage_program_fuzz.go",         // 164e, lane B
	"agent_stage_recall.go",               // 164d, lane A
	"agent_stage_structure.go",            // 164b, lane D
	"agent_stage_unit_verification.go",    // 164b, lane D
	"pipe023_resource_declaration.go",     // 164d, lane A (pre-deconfliction; verified by lane B)
	"pipe024_threat_model.go",             // 164d, lane A (pre-deconfliction; verified by lane B)
	"pipe025_concurrency_model.go",        // 164d, lane A (pre-deconfliction; verified by lane B)
	"pipe026_dependency_budget.go",        // 164d, lane A (pre-deconfliction; verified by lane B)
	"pipe027_molecule_property_tests.go",  // 164c, lane C
	"pipe029_concurrency_verification.go", // 164d applicability + 164e verdict, disjoint
	"pipe030_resource_lifetime.go",        // 164e, lane B
	"pipe031_failure_path_injection.go",   // 164e, lane B
	"pipe034_reproducible_build.go",       // 164e, lane B
	"pipe035_fault_injection.go",          // 164e, lane B
	"pipe039_regression.go",               // 164c, lane C
	"pipe040_api_surface.go",              // 164c, lane C
	"pipe041_compatibility.go",            // 164d, lane A (pre-deconfliction; verified by lane C)
	"pipe043_independent_review.go",       // 164c, lane C
	"skip_audit.go",                       // 164d, lane A
}

// pipe164EnvelopeHelpers are the constructors a migrated file calls. A file
// that calls any of them has been migrated; a file that calls none has not.
var pipe164EnvelopeHelpers = []string{
	"heldEnvelope(", "brokeEnvelope(", "skippedEnvelope(",
}

// TestPIPE164_TheMigratedFileRegistryIsCompleteInBothDirections is the
// registry's whole point, and it has to hold in both directions to be worth
// anything.
//
// A file calling the helpers and NOT listed is a migration nobody declared:
// the next lane reads the registry, believes the file is untouched, and plans
// around a state that no longer exists.
//
// A file listed and NOT calling them is the more dangerous half, because it
// reads as finished work. It is what a half-landed wave looks like — a lane
// reported its file list, something reverted or was never written, and the
// registry keeps asserting coverage the tree does not have. That is the shape
// of every "the list says it is done" failure AGENTS.md has a rule about.
func TestPIPE164_TheMigratedFileRegistryIsCompleteInBothDirections(t *testing.T) {
	listed := map[string]bool{}
	for _, file := range pipe164MigratedFiles {
		listed[file] = true
	}

	calling := map[string]bool{}
	for _, file := range coordinatorSourceFiles(t) {
		source := pipe164aSourceOf(t, file)
		for _, helper := range pipe164EnvelopeHelpers {
			if containsOutsideDeclaration(source, helper) {
				calling[file] = true
				break
			}
		}
	}

	// agent_stage_checks.go declares the helpers, so it would register as a
	// caller even before its own performers moved. It is listed by this wave
	// anyway, which keeps the rule uniform: no file is exempt from having to
	// appear in the registry it satisfies.
	for file := range calling {
		if !listed[file] {
			t.Errorf("%s calls an envelope constructor and is not in "+
				"pipe164MigratedFiles. Add it in sorted position, and report "+
				"it to the integration lane with the rest of the wave's file "+
				"list", file)
		}
	}
	for file := range listed {
		if !calling[file] {
			t.Errorf("%s is registered as migrated and calls no envelope "+
				"constructor. Either the wave that listed it did not land, or "+
				"its migration was reverted; a registry that claims coverage "+
				"the tree does not have is worse than no registry", file)
		}
	}
}

// TestPIPE164_TheMigratedFileRegistryIsSortedAndUnique keeps single-line
// appends trivial for the lanes that follow.
func TestPIPE164_TheMigratedFileRegistryIsSortedAndUnique(t *testing.T) {
	if len(pipe164MigratedFiles) == 0 {
		t.Fatal("the registry is empty; every wave so far has been erased")
	}
	sorted := append([]string(nil), pipe164MigratedFiles...)
	sort.Strings(sorted)
	for index, file := range pipe164MigratedFiles {
		if sorted[index] != file {
			t.Fatalf("the registry is not sorted at position %d (%q, want "+
				"%q); an unsorted append makes the next lane's diff a merge "+
				"conflict instead of a line", index, file, sorted[index])
		}
	}
	seen := map[string]bool{}
	for _, file := range pipe164MigratedFiles {
		if seen[file] {
			t.Errorf("%s is registered twice", file)
		}
		seen[file] = true
		if strings.ContainsAny(file, `/\`) {
			t.Errorf("%s is a path; the registry holds bare file names of "+
				"this package so an append is one short line", file)
		}
		if !strings.HasSuffix(file, ".go") || strings.HasSuffix(file, "_test.go") {
			t.Errorf("%s is not a non-test source file of this package", file)
		}
	}
}

// TestPIPE164_EveryRegisteredFileStillExists stops the registry outliving the
// files it names, which a rename would otherwise do silently.
func TestPIPE164_EveryRegisteredFileStillExists(t *testing.T) {
	present := map[string]bool{}
	for _, file := range coordinatorSourceFiles(t) {
		present[file] = true
	}
	for _, file := range pipe164MigratedFiles {
		if !present[file] {
			t.Errorf("%s is registered as migrated and no longer exists in "+
				"this package", file)
		}
	}
}
