package pipeline

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"testing"
)

func TestPIPE092_KnownTiersAreExactlyTheFourNamedInThePlan(t *testing.T) {
	want := []string{TierDirect, TierConditional, TierStructural, TierAlgorithmic}
	got := KnownTiers()
	if len(got) != len(want) {
		t.Fatalf("KnownTiers() = %v, want %v", got, want)
	}
	for index, tier := range want {
		if got[index] != tier {
			t.Fatalf("KnownTiers()[%d] = %q, want %q", index, got[index], tier)
		}
	}
}

func TestPIPE092_ValidateTierAcceptsEveryKnownTierAndRejectsAnythingElse(t *testing.T) {
	for _, tier := range KnownTiers() {
		if err := ValidateTier(tier); err != nil {
			t.Errorf("ValidateTier(%q) = %v, want nil", tier, err)
		}
	}
	for _, bad := range []string{"", "hard", "STRUCTURAL", "structural "} {
		if err := ValidateTier(bad); err == nil {
			t.Errorf("ValidateTier(%q) = nil, want an error", bad)
		}
	}
}

func TestPIPE092_SeedRungForTierResolvesEachTierToItsOrdinalRung(t *testing.T) {
	ladder := DefaultLadder()
	cases := []struct {
		tier string
		want string
	}{
		{TierDirect, ladder[0]},
		{TierConditional, ladder[1]},
		{TierStructural, ladder[2]},
		{TierAlgorithmic, ladder[3]},
	}
	for _, testCase := range cases {
		got, err := SeedRungForTier(testCase.tier, ladder)
		if err != nil {
			t.Fatalf("SeedRungForTier(%q, ...) error: %v", testCase.tier, err)
		}
		if got != testCase.want {
			t.Errorf("SeedRungForTier(%q, ladder) = %q, want %q", testCase.tier, got, testCase.want)
		}
	}
}

// TestPIPE092_SeedRungForTierClampsToTheTopOfAShorterLadder is the
// discriminating test for the clamp docs/plan.md §33 declares: "A ladder
// shorter than four rungs clamps to its top rung rather than indexing past
// it." A two-rung ladder asked to seed Algorithmic (index 3) must resolve to
// the ladder's own top rung, index 1, not panic and not silently pick index 0.
func TestPIPE092_SeedRungForTierClampsToTheTopOfAShorterLadder(t *testing.T) {
	shortLadder := DefaultLadder()[:2]
	got, err := SeedRungForTier(TierAlgorithmic, shortLadder)
	if err != nil {
		t.Fatal(err)
	}
	if got != shortLadder[len(shortLadder)-1] {
		t.Fatalf("SeedRungForTier(algorithmic, %v) = %q, want the ladder's top rung %q",
			shortLadder, got, shortLadder[len(shortLadder)-1])
	}
	if got == shortLadder[0] {
		t.Fatalf("SeedRungForTier clamped all the way to the bottom rung %q instead of the top", got)
	}
}

func TestPIPE092_SeedRungForTierRejectsAnUnknownTierAndAnEmptyLadder(t *testing.T) {
	if _, err := SeedRungForTier("hard", DefaultLadder()); err == nil {
		t.Error("SeedRungForTier with an unknown tier = nil error, want an error")
	}
	if _, err := SeedRungForTier(TierDirect, nil); err == nil {
		t.Error("SeedRungForTier against an empty ladder = nil error, want an error")
	}
}

// TestPIPE092_CodeMappingMatchesTheDocumentedTable is the test PIPE-092
// exists to make possible: it reads the tier-to-rung table docs/plan.md §33
// "The Rating" declares directly out of the plan document and fails if
// TierSeedRungIndex in code disagrees with it, so a rubric change and a cost
// change cannot drift apart without this test catching it.
func TestPIPE092_CodeMappingMatchesTheDocumentedTable(t *testing.T) {
	documented := readDocumentedTierSeedRungTable(t)
	if len(documented) == 0 {
		t.Fatal("found no tier -> rung lines in docs/plan.md §33; the table this test " +
			"binds against may have moved or been reworded")
	}
	if len(documented) != len(TierSeedRungIndex) {
		t.Fatalf("docs/plan.md §33 names %d tiers, TierSeedRungIndex names %d; they must "+
			"name the same set", len(documented), len(TierSeedRungIndex))
	}
	for tier, wantIndex := range documented {
		gotIndex, known := TierSeedRungIndex[tier]
		if !known {
			t.Errorf("docs/plan.md §33 names tier %q, which TierSeedRungIndex does not have", tier)
			continue
		}
		if gotIndex != wantIndex {
			t.Errorf("TierSeedRungIndex[%q] = %d, but docs/plan.md §33 documents rung %d",
				tier, gotIndex, wantIndex)
		}
	}
	for tier := range TierSeedRungIndex {
		if _, documented := documented[tier]; !documented {
			t.Errorf("TierSeedRungIndex names tier %q, which docs/plan.md §33's table does not document", tier)
		}
	}
}

// tierSeedRungDocLine matches one row of §33's declared mapping, e.g.
// "structural  -> rung 2".
var tierSeedRungDocLine = regexp.MustCompile(`(?m)^\s*(direct|conditional|structural|algorithmic)\s*->\s*rung\s*(\d+)\s*$`)

// readDocumentedTierSeedRungTable extracts docs/plan.md §33's tier -> rung
// table by pattern rather than by trusting a hand-copied constant, so an
// edit to the doc that changes a rung number is what this test actually
// reads -- not a second copy of the same mapping that could silently go
// stale beside it.
func readDocumentedTierSeedRungTable(t *testing.T) map[string]int {
	t.Helper()
	root := pipe092RepositoryRoot(t)
	content, err := os.ReadFile(filepath.Join(root, "docs", "plan.md"))
	if err != nil {
		t.Fatalf("reading docs/plan.md: %v", err)
	}
	matches := tierSeedRungDocLine.FindAllStringSubmatch(string(content), -1)
	table := map[string]int{}
	for _, match := range matches {
		tier := match[1]
		index, err := strconv.Atoi(match[2])
		if err != nil {
			t.Fatalf("parsing documented rung index %q for tier %q: %v", match[2], tier, err)
		}
		if _, already := table[tier]; already {
			t.Fatalf("docs/plan.md §33 names tier %q more than once in the tier -> rung table", tier)
		}
		table[tier] = index
	}
	return table
}

// pipe092RepositoryRoot resolves the repository root from this test file's
// own source location, mirroring the runtime.Caller(0) pattern already used
// by internal/retrieval/vector_database_absence_test.go's
// repositoryRootForTest and internal/pipeline's own
// pipe125_non_go_repository_profile_test.go readOwnPackageFile.
func pipe092RepositoryRoot(t *testing.T) string {
	t.Helper()
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	root, err := filepath.Abs(filepath.Join(filepath.Dir(currentFile), "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, statErr := os.Stat(filepath.Join(root, "go.mod")); statErr != nil {
		t.Fatalf("resolved repository root %q does not contain go.mod: %v", root, statErr)
	}
	return root
}
