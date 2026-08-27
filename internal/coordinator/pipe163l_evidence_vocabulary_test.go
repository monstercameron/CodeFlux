package coordinator

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// PIPE-163l, work item 3: the evidence-key vocabulary.
//
// 544 distinct evidence keys are written across this package, and several
// stages name one fact differently. The rename map is REPORTED rather than
// applied — renaming a key churns every pinned test that reads it, and the
// normalization is its own ticket — but two things are worth holding here and
// now, because both are cheap and both stop the drift getting worse.
//
// The collisions the sweep found, recorded so the future ticket has them:
//
//	POPULATION SIZE, one concept and five spellings:
//	  functions_examined   agent_stage_cases.go, agent_stage_obligations.go
//	  files_examined       agent_stage_checks.go
//	  molecules_examined   agent_stage_molecule_mutation.go
//	  atoms_examined       agent_stage_unit_verification.go (built as
//	                       kind+"s_examined", so grep for the literal finds
//	                       nothing — the one key in the package no textual
//	                       search can locate)
//	  examined             agent_stage_obligations.go (checkControlTests), a
//	                       bare noun with no subject at all
//
//	ONE KEY, THREE POPULATIONS. "untested" is recorded by checkAtomTests
//	(boundary atoms no test mentions), checkMolecules (boundary compositions
//	no test discharges) and checkControlTests (branching functions no test
//	reaches). A reader comparing two rows of a ledger cannot tell which
//	question a given "untested" answers, and a consumer reading it across
//	stages would join three different sets.
//
//	COUNT VERSUS TOTAL, no rule: 24 keys end _count and 6 end _total, and the
//	distinction is not population-versus-subset or any other consistent one —
//	stages_total (agent_stage_delivery.go) and scenario_count
//	(agent_observability.go) are the same kind of number.
//
//	AUTHORITY AND PROVENANCE, four suffixes for one idea: established_by,
//	*_derivation (secret_derivation, population_derivation, corpus_derivation,
//	entry_derivation), *_policy (contract_scope_policy) and decided_by.
//
// What is pinned below is only the part that must never drift at all: the
// typed-skip triple, which the evidence bundle matches by exact string.

// TestPIPE163l_TheTypedSkipTripleHasExactlyOneSpelling is the one vocabulary
// rule worth enforcing rather than merely recording.
//
// mechanicallyEmptyPopulationSkip unmarshals skip_authority, population and
// established_by by exact JSON tag. A stage that writes skip_reason, or
// established_via, or skipAuthority, produces a skip that LOOKS authoritative
// in the ledger and fails the bundle closed anyway, and the failure names the
// gate rather than the typo. There is no partial credit and no fuzzy match, so
// a near-miss spelling is not a style question — it is a silent gate failure.
func TestPIPE163l_TheTypedSkipTripleHasExactlyOneSpelling(t *testing.T) {
	nearMisses := regexp.MustCompile(
		`"(skip_reason|skip_authorization|skipAuthority|skip_basis|` +
			`established_via|established_from|establishedBy|` +
			`empty_population|population_name|populations)"`)

	for _, file := range coordinatorSourceFiles(t) {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		for _, match := range nearMisses.FindAllString(string(source), -1) {
			t.Errorf("%s writes %s, which is a near miss for the typed-skip "+
				"triple. The evidence bundle matches skip_authority, "+
				"population and established_by by exact string, so this skip "+
				"reads as authoritative and fails its gate closed anyway",
				file, match)
		}
	}
}

// TestPIPE163l_TheAcceptedSkipAuthoritiesAreAClosedSet keeps the authority
// VALUES as narrow as their spelling.
//
// Two are admitted: mechanically-established-empty-population, decided during
// the run by scanning the produced tree, and declared-run-profile, decided
// before it by a versioned policy. A third value appearing in a stage would
// be accepted by neither predicate, so the stage would skip and the bundle
// would fail — again naming the gate rather than the invented authority.
//
// Admitting one is a governance decision about the evidence bundle. This is
// where it has to be made deliberately, and the conformance harness's
// known-gap table records the stages that currently need one.
func TestPIPE163l_TheAcceptedSkipAuthoritiesAreAClosedSet(t *testing.T) {
	written := regexp.MustCompile(`"skip_authority"\]?\s*[:=]\s*"([a-z-]+)"`)
	accepted := conformanceAcceptedSkipAuthorities()
	found := map[string][]string{}

	for _, file := range coordinatorSourceFiles(t) {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("reading %s: %v", file, err)
		}
		for _, match := range written.FindAllStringSubmatch(string(source), -1) {
			found[match[1]] = append(found[match[1]], file)
		}
	}
	if len(found) == 0 {
		t.Fatal("no stage writes a skip authority at all; this sweep has " +
			"stopped seeing the package")
	}
	for authority, files := range found {
		if accepted[authority] {
			continue
		}
		sort.Strings(files)
		t.Errorf("%q is written by %v and accepted by neither "+
			"mechanicallyEmptyPopulationSkip nor authorizedProfileSkip, so "+
			"every skip carrying it fails its gate closed. Admit it in both "+
			"predicates, or use one of %v", authority, files,
			sortedEvidenceKeys(anyKeysOf(accepted)))
	}
}

// coordinatorSourceFiles is every non-test Go file in this package.
func coordinatorSourceFiles(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("reading the package directory: %v", err)
	}
	var files []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".go") ||
			strings.HasSuffix(name, "_test.go") {
			continue
		}
		files = append(files, name)
	}
	sort.Strings(files)
	return files
}

func anyKeysOf(set map[string]bool) map[string]any {
	out := make(map[string]any, len(set))
	for key := range set {
		out[key] = true
	}
	return out
}
