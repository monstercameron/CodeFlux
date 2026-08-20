package planning

import (
	"strings"
	"testing"
)

// MEM-073. Memory recommends a WHOLE DECLARED PROFILE and nothing else: a
// profile is reviewed as a unit with a human-written justification per decline,
// while recommending one skip is the check-removal MEM-027 forbids.

func profileStats(name string, runs, accepted, laterNeeded int) ProfileOutcomeStatistics {
	return ProfileOutcomeStatistics{
		ProfileName: name, Runs: runs, Accepted: accepted,
		DeclinedStagesLaterNeeded: laterNeeded,
	}
}

// TestRecommendProfile_SaysNothingWithoutEnoughHistory.
//
// Below the threshold an acceptance rate is a coin flip with a decimal point,
// and a recommendation is worse than silence: silence leaves the existing
// decision alone, while a bad recommendation moves it.
func TestRecommendProfile_SaysNothingWithoutEnoughHistory(t *testing.T) {
	recommendation, err := RecommendProfile([]ProfileOutcomeStatistics{
		profileStats("fast", MinimumRunsForProfileRecommendation-1, 18, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !recommendation.Abstained || recommendation.ProfileName != "" {
		t.Fatalf("recommendation = %#v, want silence", recommendation)
	}

	none, err := RecommendProfile(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !none.Abstained {
		t.Fatalf("recommendation = %#v, want silence with no history at all", none)
	}
}

// TestRecommendProfile_ADeclinedStageLaterNeededIsAVetoNotAPenalty.
//
// The acceptance rate measures how often the work was good enough; this
// measures how often the profile hid a reason it was not. No acceptance rate
// offsets a check that turned out to matter.
func TestRecommendProfile_ADeclinedStageLaterNeededIsAVetoNotAPenalty(t *testing.T) {
	recommendation, err := RecommendProfile([]ProfileOutcomeStatistics{
		profileStats("risky", 200, 200, 1),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !recommendation.Abstained {
		t.Fatalf("recommendation = %#v, want a veto: a declined stage turned out to be needed", recommendation)
	}
	if recommendation.ProfileName != "" {
		t.Fatal("a profile that removed a check that mattered was still recommended")
	}
}

// TestRecommendProfile_RecommendsTheBestSupportedProfile.
func TestRecommendProfile_RecommendsTheBestSupportedProfile(t *testing.T) {
	recommendation, err := RecommendProfile([]ProfileOutcomeStatistics{
		profileStats("thorough", 40, 30, 0),
		profileStats("fast", 40, 38, 0),
		profileStats("untested", 5, 5, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if recommendation.Abstained || recommendation.ProfileName != "fast" {
		t.Fatalf("recommendation = %#v, want the best-supported profile", recommendation)
	}
	for _, want := range []string{"38", "40", "fast"} {
		if !strings.Contains(recommendation.Evidence, want) {
			t.Fatalf("evidence = %q, want the counts it rests on so a reader can weigh it", recommendation.Evidence)
		}
	}
}

// TestRecommendProfile_ATieIsNotAWinner: recommending one of two
// indistinguishable profiles would present a coin flip as evidence.
func TestRecommendProfile_ATieIsNotAWinner(t *testing.T) {
	recommendation, err := RecommendProfile([]ProfileOutcomeStatistics{
		profileStats("left", 40, 36, 0),
		profileStats("right", 40, 36, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !recommendation.Abstained {
		t.Fatalf("recommendation = %#v, want silence on a tie", recommendation)
	}
	if !strings.Contains(recommendation.Evidence, "indistinguishable") {
		t.Fatalf("evidence = %q", recommendation.Evidence)
	}
}

// TestRecommendProfile_IsDeterministic: a recommendation that varied with input
// order would give two identical projects different advice.
func TestRecommendProfile_IsDeterministic(t *testing.T) {
	forward := []ProfileOutcomeStatistics{
		profileStats("alpha", 40, 30, 0),
		profileStats("beta", 60, 30, 0),
	}
	reverse := []ProfileOutcomeStatistics{forward[1], forward[0]}

	first, err := RecommendProfile(forward)
	if err != nil {
		t.Fatal(err)
	}
	second, err := RecommendProfile(reverse)
	if err != nil {
		t.Fatal(err)
	}
	if first.ProfileName != second.ProfileName || first.Abstained != second.Abstained {
		t.Fatalf("input order changed the advice: %#v vs %#v", first, second)
	}
}

// TestRecommendProfile_RefusesIncoherentStatistics: a profile accepted more
// often than it ran is a broken counter, and recommending from it would carry
// the break forward as advice.
func TestRecommendProfile_RefusesIncoherentStatistics(t *testing.T) {
	for name, statistic := range map[string]ProfileOutcomeStatistics{
		"accepted more often than it ran": profileStats("impossible", 10, 11, 0),
		"a negative count":                profileStats("negative", -1, 0, 0),
		"an unnamed profile":              profileStats("", 40, 40, 0),
	} {
		if _, err := RecommendProfile([]ProfileOutcomeStatistics{statistic}); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestProfileSelectionAttribution_SeparatesTheThreeWaysAProfileIsChosen.
//
// A skip-audit ratio computed across all three blends a decision a person made
// with one a prior suggested and one nobody made at all.
func TestProfileSelectionAttribution_SeparatesTheThreeWaysAProfileIsChosen(t *testing.T) {
	for _, attribution := range []ProfileSelectionAttribution{
		ProfileChosenExplicitly, ProfileMemoryRecommended, ProfileDefaulted,
	} {
		if !attribution.IsValid() {
			t.Errorf("declared attribution %q reports itself undeclared", attribution)
		}
	}
	if ProfileSelectionAttribution("guessed").IsValid() {
		t.Fatal("an undeclared attribution was accepted")
	}
	if ProfileChosenExplicitly == ProfileDefaulted {
		t.Fatal("choosing the default and nobody choosing are the same value")
	}
}
