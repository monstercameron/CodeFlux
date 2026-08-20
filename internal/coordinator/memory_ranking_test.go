package coordinator

import (
	"fmt"
	"slices"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// MEM-038. Eligibility is binary; ranking is what turns a gated set into a
// decision. These tests hold the order's two load-bearing properties -- it is
// TOTAL, so the presented set is reproducible, and it is LEXICOGRAPHIC, so
// every position is explainable by one named key -- plus the diversity cap's
// walk order, which is the part most easily implemented backwards.

func rankedFixture(t *testing.T, id string, mutate func(*rankedMemoryCandidate)) rankedMemoryCandidate {
	t.Helper()
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	entry := rankedMemoryCandidate{
		candidate: storage.EligibleMemoryCandidate{CandidateID: id, RevisionID: revisionID},
		revision: storage.MemoryArtifactRevisionRecord{
			RevisionID: revisionID, Kind: domain.MemoryArtifactKindRepositoryFact,
		},
		maturityRank:     memoryMaturityRank(domain.MaturityStateValidated),
		assuranceRank:    memoryAssuranceRank(domain.AssuranceLevelRuntimeOnly),
		confirmationBand: memoryConfirmationBand(1),
	}
	if mutate != nil {
		mutate(&entry)
	}
	return entry
}

// TestSortRankedMemoryCandidates_ExactIdentityOutranksEverything is T1. An
// exact-fingerprint hit means this same task shape happened before, which is a
// categorically better reason to show something than any other signal --
// including a candidate that beats it on every remaining key.
func TestSortRankedMemoryCandidates_ExactIdentityOutranksEverything(t *testing.T) {
	strongButStructured := rankedFixture(t, "structured", func(entry *rankedMemoryCandidate) {
		entry.maturityRank = memoryMaturityRank(domain.MaturityStatePreferredForExperiment)
		entry.assuranceRank = memoryAssuranceRank(domain.AssuranceLevelFullyEvaluated)
		entry.confirmationBand = memoryConfirmationBand(50)
	})
	weakButExact := rankedFixture(t, "exact", func(entry *rankedMemoryCandidate) {
		entry.exactIdentity = true
		entry.assuranceRank = memoryAssuranceRank(domain.AssuranceLevelRuntimeOnly)
		entry.confirmationBand = memoryConfirmationBand(1)
	})

	candidates := []rankedMemoryCandidate{strongButStructured, weakButExact}
	sortRankedMemoryCandidates(candidates)
	if candidates[0].candidate.CandidateID != "exact" {
		t.Fatalf("order = %v, want the exact-identity hit first even when it loses every other key",
			candidateIDs(candidates))
	}
}

// TestSortRankedMemoryCandidates_AppliesKeysInDeclaredOrder walks each tier and
// proves it decides only when every key above it ties.
func TestSortRankedMemoryCandidates_AppliesKeysInDeclaredOrder(t *testing.T) {
	for _, testCase := range []struct {
		name     string
		stronger func(*rankedMemoryCandidate)
	}{
		{"maturity", func(entry *rankedMemoryCandidate) {
			entry.maturityRank = memoryMaturityRank(domain.MaturityStatePreferredForExperiment)
		}},
		{"assurance", func(entry *rankedMemoryCandidate) {
			entry.assuranceRank = memoryAssuranceRank(domain.AssuranceLevelFullyEvaluated)
		}},
		{"confirmation", func(entry *rankedMemoryCandidate) {
			entry.confirmationBand = memoryConfirmationBand(20)
		}},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			weak := rankedFixture(t, "weak", nil)
			strong := rankedFixture(t, "strong", testCase.stronger)
			candidates := []rankedMemoryCandidate{weak, strong}
			sortRankedMemoryCandidates(candidates)
			if candidates[0].candidate.CandidateID != "strong" {
				t.Fatalf("%s did not decide the order: %v", testCase.name, candidateIDs(candidates))
			}
		})
	}
}

// TestSortRankedMemoryCandidates_IsTotalAndReproducible is the property the
// experiment machinery depends on.
//
// Without a stable final key the order falls back to input order, so two runs
// holding identical memory can present the same items in different sequences,
// and the artifact-set hash that identifies "what this run saw" stops
// identifying anything. Shuffling the input must not change the output.
func TestSortRankedMemoryCandidates_IsTotalAndReproducible(t *testing.T) {
	var base []rankedMemoryCandidate
	for index := range 12 {
		base = append(base, rankedFixture(t, fmt.Sprintf("candidate-%02d", index), nil))
	}

	first := slices.Clone(base)
	sortRankedMemoryCandidates(first)

	// Every rotation of the same set must produce the same order. All keys but
	// the last tie by construction, so only the revision-ID tiebreak can be
	// deciding this -- which is exactly what is under test.
	for rotation := 1; rotation < len(base); rotation++ {
		shuffled := append(slices.Clone(base[rotation:]), base[:rotation]...)
		sortRankedMemoryCandidates(shuffled)
		if !slices.Equal(candidateIDs(first), candidateIDs(shuffled)) {
			t.Fatalf("rotation %d produced a different order:\n first = %v\n got   = %v",
				rotation, candidateIDs(first), candidateIDs(shuffled))
		}
	}

	// And the order really is by revision ID at the tiebreak, not incidental.
	revisions := make([]string, 0, len(first))
	for _, entry := range first {
		revisions = append(revisions, entry.candidate.RevisionID.String())
	}
	if !slices.IsSorted(revisions) {
		t.Fatalf("tiebreak did not order by revision ID: %v", revisions)
	}
}

// TestApplyMemoryDiversityCap_WalksTheSortedListRatherThanPreFiltering is the
// ordering bug this cap most easily introduces.
//
// A pre-filter grouped by kind can drop a top-ranked item because lower-ranked
// items of the same kind consumed the quota first -- the opposite of what the
// cap is for. Here the exact-identity hit is placed LAST in the input and is a
// repository-fact like the rest, so a pre-filter would discard it and a
// rank-order walk must keep it.
func TestApplyMemoryDiversityCap_WalksTheSortedListRatherThanPreFiltering(t *testing.T) {
	var candidates []rankedMemoryCandidate
	for index := range maximumMemoryItemsPerKind + 3 {
		candidates = append(candidates, rankedFixture(t, fmt.Sprintf("filler-%02d", index), nil))
	}
	candidates = append(candidates, rankedFixture(t, "exact", func(entry *rankedMemoryCandidate) {
		entry.exactIdentity = true
	}))

	sortRankedMemoryCandidates(candidates)
	kept, skipped := applyMemoryDiversityCap(candidates)

	// cap+3 fillers plus the exact hit is cap+4 candidates of one kind.
	if skipped != 4 {
		t.Fatalf("skipped = %d, want 4 over the per-kind cap", skipped)
	}
	if len(kept) != maximumMemoryItemsPerKind {
		t.Fatalf("kept = %d, want the per-kind cap of %d", len(kept), maximumMemoryItemsPerKind)
	}
	if kept[0].candidate.CandidateID != "exact" {
		t.Fatalf("the top-ranked item was dropped by the cap: %v", candidateIDs(kept))
	}
}

// TestApplyMemoryDiversityCap_CountsPerKindNotOverall: the cap exists so one
// kind cannot monopolise the context, not to shrink the budget. A set spread
// across kinds must pass through untouched.
func TestApplyMemoryDiversityCap_CountsPerKindNotOverall(t *testing.T) {
	kinds := []domain.MemoryArtifactKind{
		domain.MemoryArtifactKindRepositoryFact,
		domain.MemoryArtifactKindReviewedCommand,
		domain.MemoryArtifactKindFileToTestMapping,
		domain.MemoryArtifactKindRepositoryConvention,
	}
	var candidates []rankedMemoryCandidate
	for index, kind := range kinds {
		for copyIndex := range maximumMemoryItemsPerKind {
			candidates = append(candidates,
				rankedFixture(t, fmt.Sprintf("k%d-%d", index, copyIndex), func(entry *rankedMemoryCandidate) {
					entry.revision.Kind = kind
				}))
		}
	}

	sortRankedMemoryCandidates(candidates)
	kept, skipped := applyMemoryDiversityCap(candidates)
	if skipped != 0 {
		t.Fatalf("skipped = %d, want 0: each kind is exactly at its cap", skipped)
	}
	if len(kept) != len(candidates) {
		t.Fatalf("kept = %d, want all %d", len(kept), len(candidates))
	}
}

// TestApplyMemoryDiversityCap_IsStableUnderTheSortedOrder: the cap must not
// reorder what survives, only remove. A cap that reordered would undo the
// ranking it was applied after.
func TestApplyMemoryDiversityCap_IsStableUnderTheSortedOrder(t *testing.T) {
	var candidates []rankedMemoryCandidate
	for index := range 10 {
		candidates = append(candidates, rankedFixture(t, fmt.Sprintf("c-%02d", index), nil))
	}
	sortRankedMemoryCandidates(candidates)
	want := candidateIDs(candidates)[:maximumMemoryItemsPerKind]

	kept, _ := applyMemoryDiversityCap(candidates)
	if !slices.Equal(candidateIDs(kept), want) {
		t.Fatalf("cap reordered the survivors:\n want = %v\n got  = %v", want, candidateIDs(kept))
	}
}

// TestMemoryConfirmationBand_IsBandedNotRaw: banding is what stops the
// presented set from churning on every reconfirmation. Counts inside one band
// must be indistinguishable to the order.
func TestMemoryConfirmationBand_IsBandedNotRaw(t *testing.T) {
	if memoryConfirmationBand(3) != memoryConfirmationBand(9) {
		t.Fatal("3 and 9 confirmations landed in different bands; the order will churn on reconfirmation")
	}
	if memoryConfirmationBand(0) == memoryConfirmationBand(1) {
		t.Fatal("never-confirmed and once-confirmed must not share a band")
	}
	if memoryConfirmationBand(10) == memoryConfirmationBand(9) {
		t.Fatal("the band edge at 10 is not doing anything")
	}
}

// TestMemoryRanks_OrderStrongestFirst pins the two rank helpers against the
// domain's own vocabulary, so a reordering of either enum is caught here rather
// than silently inverting the presented order.
func TestMemoryRanks_OrderStrongestFirst(t *testing.T) {
	if memoryMaturityRank(domain.MaturityStatePreferredForExperiment) >= memoryMaturityRank(domain.MaturityStateValidated) {
		t.Fatal("preferred-for-experiment must outrank validated")
	}
	if memoryMaturityRank(domain.MaturityStateCandidate) <= memoryMaturityRank(domain.MaturityStateValidated) {
		t.Fatal("a non-authority-bearing maturity must rank last, not first")
	}
	levels := []domain.AssuranceLevel{
		domain.AssuranceLevelFullyEvaluated,
		domain.AssuranceLevelModelVerified,
		domain.AssuranceLevelContractChecked,
		domain.AssuranceLevelRuntimeOnly,
	}
	for index := 1; index < len(levels); index++ {
		if memoryAssuranceRank(levels[index-1]) >= memoryAssuranceRank(levels[index]) {
			t.Fatalf("%q must outrank %q", levels[index-1], levels[index])
		}
	}
	if memoryAssuranceRank(domain.AssuranceLevelInvalidated) <= memoryAssuranceRank(domain.AssuranceLevelRuntimeOnly) {
		t.Fatal("invalidated assurance must rank last")
	}
}

func candidateIDs(candidates []rankedMemoryCandidate) []string {
	ids := make([]string, 0, len(candidates))
	for _, entry := range candidates {
		ids = append(ids, entry.candidate.CandidateID)
	}
	return ids
}

// TestSortRankedMemoryCandidates_InfluenceDemotesButNeverOutranksEvidence is
// MEM-041's ranking half, and the placement of the key is the point.
//
// What a run did with a memory sits BELOW every evidence key: an agent
// declining to use a well-evidenced fact is a reason to show it later, never a
// reason to show a weakly evidenced one sooner. Ranking is an effectiveness
// response, and effectiveness must not outvote evidence.
func TestSortRankedMemoryCandidates_InfluenceDemotesButNeverOutranksEvidence(t *testing.T) {
	helped := rankedFixture(t, "helped", func(entry *rankedMemoryCandidate) {
		entry.influenceRank = memoryInfluenceRank(storage.MemoryInfluenceHistory{Used: 2})
	})
	declined := rankedFixture(t, "declined", func(entry *rankedMemoryCandidate) {
		entry.influenceRank = memoryInfluenceRank(storage.MemoryInfluenceHistory{Rejected: 2})
	})
	candidates := []rankedMemoryCandidate{declined, helped}
	sortRankedMemoryCandidates(candidates)
	if candidates[0].candidate.CandidateID != "helped" {
		t.Fatalf("influence did not demote: %v", candidateIDs(candidates))
	}

	// But a declined candidate with stronger evidence still comes first.
	betterEvidence := rankedFixture(t, "declined-but-proven", func(entry *rankedMemoryCandidate) {
		entry.influenceRank = memoryInfluenceRank(storage.MemoryInfluenceHistory{Rejected: 5})
		entry.assuranceRank = memoryAssuranceRank(domain.AssuranceLevelFullyEvaluated)
	})
	weakButLiked := rankedFixture(t, "unproven-but-used", func(entry *rankedMemoryCandidate) {
		entry.influenceRank = memoryInfluenceRank(storage.MemoryInfluenceHistory{Used: 9})
		entry.assuranceRank = memoryAssuranceRank(domain.AssuranceLevelRuntimeOnly)
	})
	candidates = []rankedMemoryCandidate{weakButLiked, betterEvidence}
	sortRankedMemoryCandidates(candidates)
	if candidates[0].candidate.CandidateID != "declined-but-proven" {
		t.Fatalf("popularity outranked evidence: %v", candidateIDs(candidates))
	}
}

// TestMemoryInfluenceRank_ThreeBandsNotARatio: a ratio over two or three
// dispositions is noise wearing a decimal point. The only distinctions that
// survive small numbers are has-helped, nobody-has-said, and has-been-declined.
func TestMemoryInfluenceRank_ThreeBandsNotARatio(t *testing.T) {
	helped := memoryInfluenceRank(storage.MemoryInfluenceHistory{Used: 1, Rejected: 9})
	silent := memoryInfluenceRank(storage.MemoryInfluenceHistory{})
	declined := memoryInfluenceRank(storage.MemoryInfluenceHistory{Rejected: 1})
	if !(helped < silent && silent < declined) {
		t.Fatalf("bands out of order: helped=%d silent=%d declined=%d", helped, silent, declined)
	}
	// One use outweighs nine rejections deliberately: a memory that demonstrably
	// helped once has proven it can, which no count of "not here" refutes.
	if helped != memoryInfluenceRank(storage.MemoryInfluenceHistory{Adapted: 1}) {
		t.Fatal("used and adapted must share the helped band")
	}
}
