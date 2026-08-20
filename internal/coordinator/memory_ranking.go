// Package coordinator: deterministic ranking for the memory a run is shown
// (MEM-038).
//
// Eligibility is binary and says nothing about order. Before this file,
// loadEligibleMemoryPreflight took the eligible set in whatever order the
// database returned and stopped at the first bound it hit, so a run saw an
// arbitrary prefix of what it was entitled to and the items it never saw were
// not the least useful ones -- they were the ones the query happened to return
// last. An exact-fingerprint match could sit at position twelve of eight.
//
// The order here is a TOTAL LEXICOGRAPHIC ORDER over hard keys, not a weighted
// score. A weighted score needs tuned weights, there is no data to tune them
// with (LAD-002: recall has never fired), and untuned weights produce a ranker
// whose behaviour nobody can predict or argue with. Every key below is a fact
// already recorded about the candidate, and the chain ends in the revision ID
// so the order is total.
//
// Totality is not cosmetic. Without a stable final key the order depends on map
// iteration or row order, which makes the presented set unreproducible across
// two runs holding identical memory -- and an experiment comparing two arms
// cannot tell "saw different items" from "saw the same items in a different
// order".
//
// Deliberately NOT included in this version: a value-density tier
// (score ÷ tokens). It is the one place a tuned weight creeps back in, and an
// undefined tier sitting mid-chain would make the order neither computable nor
// arguable. An imprecise order that exists beats an optimal one that does not.
package coordinator

import (
	"cmp"
	"context"
	"slices"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// maximumMemoryItemsPerKind bounds how many of the presentation slots one
// artifact kind may take.
//
// Eight slots must not go to eight near-identical reviewed commands. Half the
// budget is the starting bound: high enough that a genuinely command-heavy task
// is not starved, low enough that one kind cannot monopolise the context.
const maximumMemoryItemsPerKind = maximumEligibleMemoryItems / 2

// rankedMemoryCandidate is one eligible candidate plus the already-recorded
// facts the order reads. Nothing here is computed by a model, and nothing here
// can change whether the candidate is eligible.
type rankedMemoryCandidate struct {
	candidate storage.EligibleMemoryCandidate
	revision  storage.MemoryArtifactRevisionRecord

	// exactIdentity is T1: a prior closed episode carried this task's exact
	// fingerprint hash. The strongest reason to show something first, because
	// it is the only channel that means "this same task shape happened before"
	// rather than "something about this looked similar".
	exactIdentity bool
	// maturityRank is T2. preferred-for-experiment outranks validated: both
	// bear authority, but one has additionally been preferred.
	maturityRank int
	// assuranceRank is T3, derived from the candidate's real supporting
	// evidence, never from anything the artifact says about itself.
	assuranceRank int
	// confirmationBand is T4. Banded rather than raw, because a raw count
	// re-orders the whole set on every reconfirmation and makes the presented
	// set churn without the memory having changed.
	confirmationBand int
	// confirmations is the raw count the renderer's header reports. Kept
	// alongside the band because the band is for ordering and the count is for
	// telling a reader how many runs stood behind this claim.
	confirmations int
	// influenceRank is T5 (MEM-041): what runs actually did with this artifact
	// the last time they saw it. Sits BELOW every evidence key on purpose --
	// an agent declining to use a well-evidenced fact is a reason to show it
	// later, never a reason to show a weakly evidenced one sooner.
	influenceRank int
}

// memoryInfluenceRank orders artifacts by what runs did with them, best first.
//
// Three bands rather than a ratio: a ratio over two or three dispositions is
// noise wearing a decimal point, and the only distinctions that survive small
// numbers are "has helped", "nobody has said", and "has been declined".
func memoryInfluenceRank(history storage.MemoryInfluenceHistory) int {
	switch {
	case history.Helped():
		return 0
	case history.Rejected == 0:
		return 1
	default:
		return 2
	}
}

// memoryMaturityRank orders authority-bearing maturities, strongest first.
//
// Only authority-bearing states can reach ranking at all (MEM-031 refuses the
// rest at the gate), so an unexpected value ranks last rather than panicking:
// a surprising maturity should cost a candidate its position, not the run.
func memoryMaturityRank(maturity domain.MaturityState) int {
	switch maturity {
	case domain.MaturityStatePreferredForExperiment:
		return 0
	case domain.MaturityStateValidated:
		return 1
	default:
		return 2
	}
}

// memoryAssuranceRank orders achieved assurance, strongest first.
func memoryAssuranceRank(level domain.AssuranceLevel) int {
	switch level {
	case domain.AssuranceLevelFullyEvaluated:
		return 0
	case domain.AssuranceLevelModelVerified:
		return 1
	case domain.AssuranceLevelContractChecked:
		return 2
	case domain.AssuranceLevelRuntimeOnly:
		return 3
	default:
		// Includes AssuranceLevelInvalidated, which the evidence gate already
		// refuses. Ranked last rather than trusted.
		return 4
	}
}

// memoryConfirmationBand buckets how many distinct episodes have produced this
// fact.
//
// Banded on purpose: the exact count changes every time a fact is reconfirmed,
// and ordering on it directly would reshuffle the presented set -- and with it
// the artifact-set hash any experiment keys on -- without any memory having
// changed. The edges are part of the ordering's meaning, so moving one is a
// change to the order, not a tuning detail.
func memoryConfirmationBand(count int) int {
	switch {
	case count >= 10:
		return 0
	case count >= 3:
		return 1
	case count >= 1:
		return 2
	default:
		return 3
	}
}

// sortRankedMemoryCandidates applies the total lexicographic order in place.
//
// slices.SortFunc rather than SortStableFunc deliberately: the comparison is
// total, ending in the revision ID, so stability would be a property nothing
// depends on and its absence cannot hide a tie.
func sortRankedMemoryCandidates(candidates []rankedMemoryCandidate) {
	slices.SortFunc(candidates, func(a, b rankedMemoryCandidate) int {
		// T1: exact identity first.
		if a.exactIdentity != b.exactIdentity {
			if a.exactIdentity {
				return -1
			}
			return 1
		}
		// T2, T3, T4.
		if order := cmp.Compare(a.maturityRank, b.maturityRank); order != 0 {
			return order
		}
		if order := cmp.Compare(a.assuranceRank, b.assuranceRank); order != 0 {
			return order
		}
		if order := cmp.Compare(a.confirmationBand, b.confirmationBand); order != 0 {
			return order
		}
		if order := cmp.Compare(a.influenceRank, b.influenceRank); order != 0 {
			return order
		}
		// T6: the deterministic tiebreak that makes the order total.
		return cmp.Compare(a.candidate.RevisionID.String(), b.candidate.RevisionID.String())
	})
}

// diversityCapReason is reported when a kind's share of the slots bound
// presentation, so a reader can tell a capped list from a short one.
const diversityCapReason = "per-kind-diversity-cap"

// applyMemoryDiversityCap walks the ALREADY-SORTED list and skips a candidate
// whose kind has taken its share, returning what survives and how many were
// skipped.
//
// Walking the sorted list is the whole point, and the ordering of operations is
// the part that is easy to get backwards. Applied as a pre-filter grouped by
// kind, the cap could drop a T1 exact-fingerprint match because lower-ranked
// items of the same kind consumed the quota first -- the opposite of what the
// cap is for. Walk in rank order, skip, continue.
func applyMemoryDiversityCap(sorted []rankedMemoryCandidate) ([]rankedMemoryCandidate, int) {
	perKind := map[domain.MemoryArtifactKind]int{}
	kept := make([]rankedMemoryCandidate, 0, len(sorted))
	skipped := 0
	for _, candidate := range sorted {
		kind := candidate.revision.Kind
		if perKind[kind] >= maximumMemoryItemsPerKind {
			skipped++
			continue
		}
		perKind[kind]++
		kept = append(kept, candidate)
	}
	return kept, skipped
}

// rankEligibleMemory loads the already-recorded facts the order reads, and
// returns the admissible candidates plus how many were admissible at all
// (MEM-038).
//
// Two candidates are dropped here rather than ranked: a duplicate revision,
// and an observation-hypothesis, which docs/plan.md §31 admits only as advisory
// material after a gate has failed and never as pre-work authority.
//
// Assurance and confirmation count cost one query each per candidate. That is
// bounded by the eligible set, which the retrieval gate has already bounded,
// and it buys an order derived from real evidence rather than from row order.
func (execution *AgentExecution) rankEligibleMemory(
	ctx context.Context,
	eligible []storage.EligibleMemoryCandidate,
	runBranch string,
) ([]rankedMemoryCandidate, int) {
	ranked := make([]rankedMemoryCandidate, 0, len(eligible))
	seen := map[string]bool{}
	for _, candidate := range eligible {
		if seen[candidate.RevisionID.String()] {
			continue
		}
		revision, err := execution.repositories.GetMemoryArtifactRevision(ctx, candidate.RevisionID)
		if err != nil || revision.Kind == domain.MemoryArtifactKindObservationHypothesis {
			continue
		}
		// MEM-069: re-validate at CONSUMPTION, not only at the gate.
		//
		// RunPreWorkGate ran at forecast time and left its eligible set in
		// memory_retrieval_candidates. A curator can quarantine or delete an
		// artifact in the window between that pass and this run reading the set
		// back, and curation writes no retrieval decision -- curation is not
		// retrieval -- so nothing in the stored set knows it happened.
		//
		// The reverse window is deliberately left open: an artifact PROMOTED in
		// the same window is not picked up, because the eligible set is the
		// record of what the gate decided and re-running discovery here would
		// make the forecast's own record meaningless. Missing a newly-valid
		// item costs one run's reuse; injecting a quarantined one costs
		// correctness.
		if !execution.stillAdmissible(ctx, revision) {
			continue
		}
		// MEM-050: a fact learned on a branch that has not merged describes a
		// world only that branch is in.
		if !execution.visibleOnRunBranch(ctx, revision.ArtifactID, runBranch) {
			continue
		}
		seen[candidate.RevisionID.String()] = true
		confirmations := execution.confirmationCount(ctx, revision.ArtifactID)
		ranked = append(ranked, rankedMemoryCandidate{
			candidate:        candidate,
			revision:         revision,
			exactIdentity:    candidate.CandidateSource == storage.RetrievalCandidateExactMatch,
			maturityRank:     memoryMaturityRank(revision.Maturity),
			assuranceRank:    memoryAssuranceRank(execution.achievedAssurance(ctx, candidate.RevisionID)),
			confirmations:    confirmations,
			confirmationBand: memoryConfirmationBand(confirmations),
			influenceRank:    memoryInfluenceRank(execution.influenceHistory(ctx, revision.ArtifactID)),
		})
	}
	return ranked, len(ranked)
}

// achievedAssurance derives one candidate's assurance from its real supporting
// evidence, taking the strongest non-invalidated level present.
//
// A read failure yields the weakest level rather than the strongest: an
// assurance nobody could confirm must not rank as though it had been confirmed.
func (execution *AgentExecution) achievedAssurance(
	ctx context.Context,
	revisionID domain.MemoryArtifactRevisionID,
) domain.AssuranceLevel {
	evidence, err := execution.repositories.ListMemoryArtifactSupportingEvidence(ctx, revisionID)
	if err != nil || len(evidence) == 0 {
		return domain.AssuranceLevelRuntimeOnly
	}
	// The link row names the evidence; the assurance lives on the evidence
	// itself, so each link is resolved. Bounded by the eligible set the
	// retrieval gate already bounded.
	strongest := domain.AssuranceLevelRuntimeOnly
	for _, link := range evidence {
		level, err := execution.repositories.GetEvidenceAssuranceLevel(ctx, link.EvidenceID)
		if err != nil {
			continue
		}
		if memoryAssuranceRank(level) < memoryAssuranceRank(strongest) {
			strongest = level
		}
	}
	return strongest
}

// confirmationCount reports how many distinct episodes have PRODUCED this fact.
//
// Production, not exposure (MEM-033): being shown a fact confirms nothing, and
// ranking on exposure would promote whatever the system had most often shown
// itself.
func (execution *AgentExecution) confirmationCount(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) int {
	summary, err := execution.repositories.GetMemoryArtifactFactObservationSummary(ctx, artifactID)
	if err != nil {
		return 0
	}
	return summary.SupportingEpisodeCount
}

// influenceHistory reads what runs did with this artifact (MEM-041).
//
// A read failure yields the neutral band rather than the demoted one: a history
// nobody could read is not evidence that the memory was declined.
func (execution *AgentExecution) influenceHistory(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) storage.MemoryInfluenceHistory {
	history, err := execution.repositories.GetMemoryInfluenceHistory(ctx, artifactID)
	if err != nil {
		return storage.MemoryInfluenceHistory{}
	}
	return history
}

// visibleOnRunBranch applies the branch predicate to one artifact (MEM-050).
//
// runBranch is empty when this run has no worktree binding to read a branch
// from. That is not the same as "every branch": an unknown branch sees
// default-scoped memory only, because admitting branch-scoped facts on an
// unknown branch would admit facts from branches this run is not on.
//
// A read failure counts as invisible, matching stillAdmissible: scope that
// cannot be established must not be assumed to be the permissive one.
func (execution *AgentExecution) visibleOnRunBranch(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	runBranch string,
) bool {
	scope, branch, err := execution.repositories.GetMemoryArtifactBranchScope(ctx, artifactID)
	if err != nil {
		return false
	}
	if !storage.MemoryArtifactVisibleOnBranch(scope, branch, runBranch) {
		return false
	}
	// A project-wide fact this branch has already measured to be wrong stays
	// standing for every other run and is hidden here: the branch that
	// superseded it must not be shown the claim and its replacement together.
	superseded, err := execution.repositories.MemoryArtifactSupersededOnBranch(ctx, artifactID, runBranch)
	if err != nil {
		return false
	}
	return !superseded
}

// stillAdmissible re-checks the two facts curation can change after the gate
// ran (MEM-069).
//
// Maturity and deletion only, deliberately: those are what a curator can act on
// between forecast and run. Re-running the full gate sequence here would
// second-guess a decision the forecast already made and recorded, and would
// make the durable eligible set pointless.
//
// A read failure counts as inadmissible. An artifact whose current state cannot
// be established must not be injected on the strength of a decision made before
// it changed.
func (execution *AgentExecution) stillAdmissible(
	ctx context.Context,
	revision storage.MemoryArtifactRevisionRecord,
) bool {
	if !revision.Maturity.IsAuthorityBearing() {
		return false
	}
	deleted, err := execution.repositories.MemoryArtifactIsDeleted(ctx, revision.ArtifactID)
	if err != nil || deleted {
		return false
	}
	return true
}
