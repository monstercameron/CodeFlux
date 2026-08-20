package planning

// Profile-selection memory (MEM-073, §4.17).
//
// The feature people ask for is memory-driven STAGE SKIPPING. The admissible
// form is narrower, and the difference is the whole ticket.
//
// MEM-027 forbids any prior that removes a CHECK rather than a COST. A
// recommendation to skip one stage is exactly that: it takes a check out of a
// run on the strength of a statistical prior, and nobody reviews it. A
// PROFILE is different in kind -- it is reviewed as a unit, every decline in it
// carries a human-written justification, and it is declared BEFORE the run
// starts. Recommending a whole profile moves a decision a person already makes
// onto better evidence; recommending one skip invents a decision nobody made.
//
// So: memory surfaces the evidence for a whole declared profile, a person or
// settings still chooses it, and the skip audit records that the profile was
// memory-recommended -- which is what lets its headline ratio be split by
// recommended versus explicitly chosen, and a recommendation that turns out to
// be bad be seen as bad.

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ProfileSelectionAttribution says how a run's profile came to be chosen.
//
// Recorded rather than inferred: a skip-audit ratio computed across both
// populations blends a decision a person made with one a prior suggested, and
// those are the two things anybody evaluating this feature needs told apart.
type ProfileSelectionAttribution string

const (
	// ProfileChosenExplicitly: a person or a settings file named it.
	ProfileChosenExplicitly ProfileSelectionAttribution = "explicitly-chosen"
	// ProfileMemoryRecommended: memory surfaced the evidence and the choice
	// followed it. Still a choice -- nothing here selects a profile.
	ProfileMemoryRecommended ProfileSelectionAttribution = "memory-recommended"
	// ProfileDefaulted: nothing chose, so the default applied. Distinct from
	// explicitly-chosen because "nobody decided" and "somebody decided on the
	// default" are different facts about how much review the run received.
	ProfileDefaulted ProfileSelectionAttribution = "defaulted"
)

// IsValid reports whether the attribution is declared.
func (attribution ProfileSelectionAttribution) IsValid() bool {
	switch attribution {
	case ProfileChosenExplicitly, ProfileMemoryRecommended, ProfileDefaulted:
		return true
	default:
		return false
	}
}

// ProfileOutcomeStatistics is what memory knows about one profile on one
// routing key.
//
// Counts only, and the reason is MEM-064's: a rate over a handful of runs is
// noise wearing a decimal point, and this feature's failure mode is
// recommending a profile off three lucky runs.
type ProfileOutcomeStatistics struct {
	ProfileName string
	// Runs is how many runs on this routing key declared this profile.
	Runs int
	// Accepted is how many of them a person accepted.
	Accepted int
	// DeclinedStagesLaterNeeded counts runs where a stage the profile declined
	// turned out to be needed -- a send-back that named it, a defect it would
	// have caught. This is the term that must be able to VETO, because it is
	// the only one that measures the risk the recommendation carries.
	DeclinedStagesLaterNeeded int
}

// MinimumRunsForProfileRecommendation is how much history a profile needs
// before memory will say anything about it.
//
// Twenty. Below that the acceptance rate is a coin flip with a decimal point,
// and a recommendation is worse than silence: silence leaves the existing
// decision alone, while a bad recommendation moves it.
const MinimumRunsForProfileRecommendation = 20

// ProfileRecommendation is what memory offers, and nothing more.
type ProfileRecommendation struct {
	// ProfileName is the profile the evidence favours, or empty when memory
	// has nothing to say. Empty is the common and correct answer.
	ProfileName string
	// Evidence states the counts the recommendation rests on, so a reader
	// weighs it rather than trusting it.
	Evidence string
	// Abstained is true when memory declined to recommend, with Evidence
	// saying why. Distinct from "recommended the default": abstaining is
	// silence, and silence must not read as a positive vote for anything.
	Abstained bool
}

// RecommendProfile surfaces the evidence for a whole declared profile.
//
// It never returns a profile assembled from parts, and there is no code path
// through which it could: the input is a list of profiles that already exist
// and the output is one of their names. A recommendation that composed its own
// decline set would be recommending an unreviewed profile, which is the
// check-removal MEM-027 forbids wearing a profile's clothes.
//
// It abstains whenever the evidence is thin, contested, or names a risk. Every
// abstention is silence rather than a vote for the default, because a run whose
// memory said nothing and a run whose memory endorsed the default received
// different amounts of evidence and must not be counted together.
func RecommendProfile(candidates []ProfileOutcomeStatistics) (ProfileRecommendation, error) {
	if len(candidates) == 0 {
		return ProfileRecommendation{
			Abstained: true,
			Evidence:  "no profile has any recorded history on this routing key",
		}, nil
	}
	eligible := make([]ProfileOutcomeStatistics, 0, len(candidates))
	for _, candidate := range candidates {
		if strings.TrimSpace(candidate.ProfileName) == "" {
			return ProfileRecommendation{}, errors.New("a profile statistic must name its profile")
		}
		switch {
		case candidate.Runs < 0 || candidate.Accepted < 0 || candidate.DeclinedStagesLaterNeeded < 0:
			return ProfileRecommendation{}, errors.New("profile statistics must not be negative")
		case candidate.Accepted > candidate.Runs:
			return ProfileRecommendation{}, errors.New("a profile cannot be accepted more often than it ran")
		case candidate.Runs < MinimumRunsForProfileRecommendation:
			continue
		case candidate.DeclinedStagesLaterNeeded > 0:
			// VETO, not a penalty. A profile whose declined stage turned out to
			// be needed has already removed a check that mattered, and no
			// acceptance rate offsets that: the acceptance rate measures how
			// often the work was good enough, and this measures how often the
			// profile hid a reason it was not.
			continue
		}
		eligible = append(eligible, candidate)
	}
	if len(eligible) == 0 {
		return ProfileRecommendation{
			Abstained: true,
			Evidence: fmt.Sprintf("no profile has %d clean runs on this routing key",
				MinimumRunsForProfileRecommendation),
		}, nil
	}
	// Deterministic: acceptance rate, then run count, then name. A
	// recommendation that varied with map order would make two identical
	// projects get different advice.
	sort.SliceStable(eligible, func(i, j int) bool {
		left, right := eligible[i], eligible[j]
		leftRate := left.Accepted * 100 / left.Runs
		rightRate := right.Accepted * 100 / right.Runs
		if leftRate != rightRate {
			return leftRate > rightRate
		}
		if left.Runs != right.Runs {
			return left.Runs > right.Runs
		}
		return left.ProfileName < right.ProfileName
	})
	best := eligible[0]
	if len(eligible) > 1 {
		runnerUp := eligible[1]
		if best.Accepted*100/best.Runs == runnerUp.Accepted*100/runnerUp.Runs {
			// A tie is not a winner. Recommending one of two indistinguishable
			// profiles would present a coin flip as evidence.
			return ProfileRecommendation{
				Abstained: true,
				Evidence: fmt.Sprintf("%s and %s are indistinguishable on this routing key",
					best.ProfileName, runnerUp.ProfileName),
			}, nil
		}
	}
	return ProfileRecommendation{
		ProfileName: best.ProfileName,
		Evidence: fmt.Sprintf("%d of %d runs on this routing key were accepted under %s, with no declined stage later needed",
			best.Accepted, best.Runs, best.ProfileName),
	}, nil
}
