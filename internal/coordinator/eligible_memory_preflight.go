package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

const (
	maximumEligibleMemoryItems        = 8
	maximumEligibleMemoryContextBytes = 16_000
)

// eligibleMemoryPreflight is the durable eligible set produced by the real
// fingerprint/applicability/evidence/assurance gate before the run existed.
// Presentation is not influence: an item remains retrieved-only until a later
// explicit used/adapted/rejected action is recorded.
type eligibleMemoryPreflight struct {
	considered int
	presented  []eligibleMemoryItem
	refused    int
	// stopReason names which bound ended presentation, or is empty when every
	// admissible candidate was shown (MEM-038). Recorded rather than inferred:
	// a reader cannot otherwise tell a list that is all of the answer from one
	// that is as much of it as fitted, and those justify different next moves.
	stopReason string
	// exposureFailures counts presented items whose MEM-033 exposure row could
	// not be written. Counted rather than swallowed: the run proceeds, because
	// memory must never fail a task that would otherwise succeed, but an
	// unrecorded exposure silently weakens a later independence check and a
	// reader has to be able to see that it happened.
	exposureFailures int
}

type eligibleMemoryItem struct {
	candidateID string
	revisionID  string
	kind        domain.MemoryArtifactKind
	content     string
}

// loadEligibleMemoryPreflight reads the durable eligible set and shapes what
// this run is shown.
//
// episode is required for MEM-033: every artifact this function actually
// PRESENTS is recorded as exposed to that episode, at injection time. A run
// that was shown an artifact can never afterwards serve as its independent
// confirmation (§31), and an exposure the system never recorded is one
// domain.ConfirmsMemoryArtifactIndependently cannot see -- so recording it
// later, at extraction, would be recording it too late to matter.
//
// Exposure is recorded for PRESENTED items only, never for merely considered
// ones. A candidate that lost to the budget was never in the run's context and
// contaminated nothing.
func (execution *AgentExecution) loadEligibleMemoryPreflight(
	ctx context.Context, taskID domain.TaskID, episode storage.Episode,
) eligibleMemoryPreflight {
	var flight eligibleMemoryPreflight
	if execution == nil || execution.repositories == nil || taskID.IsZero() {
		return flight
	}
	eligible, err := execution.repositories.ListEligibleMemoryForTask(ctx, taskID)
	if err != nil {
		return flight
	}
	flight.considered = len(eligible)

	// MEM-038: rank BEFORE truncating. Taking the query's order and stopping at
	// the first bound showed the run whichever items the database returned
	// first, which correlates with insertion order rather than usefulness.
	ranked, admissible := execution.rankEligibleMemory(ctx, eligible, execution.runBranch(ctx, taskID))
	flight.refused += len(eligible) - admissible
	sortRankedMemoryCandidates(ranked)
	ranked, cappedByKind := applyMemoryDiversityCap(ranked)
	flight.refused += cappedByKind
	if cappedByKind > 0 {
		flight.stopReason = diversityCapReason
	}

	usedBytes := 0
	for _, entry := range ranked {
		candidate, revision := entry.candidate, entry.revision
		// MEM-040 / MEM-017: rendered, not marshalled. A JSON object reads as
		// data to transform; an imperative sentence reads as something to do.
		// An empty lead means the fields do not describe an actionable claim,
		// which is a malformed memory rather than one to show anyway.
		rendered := transport.RenderMemoryItem(
			entry.candidate.CandidateID, entry.confirmations, revision.Kind, revision.Content)
		if rendered.Lead == "" {
			flight.refused++
			continue
		}
		encoded := []byte(rendered.String())
		if len(flight.presented) >= maximumEligibleMemoryItems {
			flight.refused++
			flight.stopReason = "item-bound"
			continue
		}
		if usedBytes+len(encoded) > maximumEligibleMemoryContextBytes {
			flight.refused++
			flight.stopReason = "character-bound"
			continue
		}
		usedBytes += len(encoded)
		// MEM-033: written before the item reaches a prompt, and best-effort --
		// a failure to record exposure must not fail the run, but it is the
		// conservative direction: an unrecorded exposure would let a
		// contaminated confirmation through later.
		if !episode.ID.IsZero() {
			if err := execution.repositories.RecordMemoryArtifactEpisodeExposure(
				ctx, revision.ArtifactID, episode.ID,
			); err != nil {
				flight.exposureFailures++
			}
		}
		flight.presented = append(flight.presented, eligibleMemoryItem{
			candidateID: candidate.CandidateID,
			revisionID:  candidate.RevisionID.String(),
			kind:        revision.Kind,
			content:     string(encoded),
		})
	}
	execution.recordMemoryInjectionExposure(ctx, episode, flight.presented, &flight)
	return flight
}

// recordMemoryInjectionExposure writes the MEM-060 exposure rows for one
// presented set.
//
// SEPARATE FROM THE MEM-033 ROW WRITTEN INSIDE THE LOOP, and both are needed.
// MEM-033 records that an artifact was shown in an episode, which is what the
// independence check reads. This records the TREATMENT: the surface it reached,
// the level and polarity it was shown at, the digest of the WHOLE set it was
// shown with, and the projection version. MEM-066's clean/exposed pairs key on
// the set digest -- two runs shown the same items received the same treatment
// and one shown a superset did not -- so without these rows an experiment can
// never establish that its two arms differed, and every pair voids as
// `artifact-set-differed`.
//
// After the presentation loop rather than inside it, because the digest covers
// the whole set and is not known until the last item is admitted -- and still
// before the model call, because the items only reach a prompt once this
// returns. Best-effort, for the same reason MEM-033 is: memory must never fail
// a task that would otherwise succeed.
func (execution *AgentExecution) recordMemoryInjectionExposure(
	ctx context.Context,
	episode storage.Episode,
	presented []eligibleMemoryItem,
	flight *eligibleMemoryPreflight,
) {
	if episode.ID.IsZero() || len(presented) == 0 {
		return
	}
	revisionIDs := make([]string, 0, len(presented))
	for _, item := range presented {
		revisionIDs = append(revisionIDs, item.revisionID)
	}
	digest := storage.MemoryArtifactSetDigest(revisionIDs)
	attempt := int(episode.Attempt)
	if attempt < 1 {
		attempt = 1
	}
	for _, item := range presented {
		revisionID, err := domain.ParseMemoryArtifactRevisionID(item.revisionID)
		if err != nil {
			flight.exposureFailures++
			continue
		}
		grain := storage.MemoryGrainForKind(item.kind)
		if err := execution.repositories.RecordMemoryInjectionExposure(
			ctx, storage.RecordMemoryInjectionExposure{
				EpisodeID:         episode.ID,
				AttemptNumber:     attempt,
				Surface:           memoryInjectionSurfaceEligiblePreflight,
				RevisionID:        revisionID,
				Level:             grain.Level,
				Polarity:          grain.Polarity,
				ArtifactSetSHA256: digest,
				ProjectionVersion: storage.MemoryProjectionVersion,
			},
		); err != nil {
			flight.exposureFailures++
		}
	}
}

// memoryInjectionSurfaceEligiblePreflight names where these items reached the
// run. One surface per injection point, so an exposure can be attributed to the
// path that produced it rather than to "memory" in general.
const memoryInjectionSurfaceEligiblePreflight = "eligible-memory-preflight"

// runBranch reads the branch this run's worktree is on (MEM-050).
//
// Empty on any failure, which the visibility predicate reads as "unknown
// branch" and answers with default-scoped memory only. A run whose branch
// cannot be established is not entitled to another branch's facts.
func (execution *AgentExecution) runBranch(ctx context.Context, taskID domain.TaskID) string {
	binding, err := execution.repositories.GetWorktreeBinding(ctx, taskID)
	if err != nil {
		return ""
	}
	return binding.BranchName
}

func (flight eligibleMemoryPreflight) contextItems() []agentloop.RepositoryContextItem {
	if len(flight.presented) == 0 {
		return nil
	}
	var body strings.Builder
	body.WriteString("These project-memory items passed the durable project, version, applicability, evidence, and assurance gates before this run. Use them only where applicable. Presentation alone is not influence; do not claim an item was used, adapted, or rejected unless that action actually occurred.\n\n")
	for _, item := range flight.presented {
		fmt.Fprintf(&body, "Memory candidate: %s\nRevision: %s\nKind: %s\nContent: %s\n\n",
			item.candidateID, item.revisionID, item.kind, item.content)
	}
	return []agentloop.RepositoryContextItem{
		agentContextItem("verified-project-memory", body.String()),
		agentContextItem("memory-influence-reporting", flight.reportingInstruction()),
	}
}

// reportingInstruction gives the implementation loop a closed, attributable
// way to say what it actually did with every memory item it saw. Merely
// presenting an item remains retrieved-only; no report is inferred from a
// successful build, matching source, or planner intent.
func (flight eligibleMemoryPreflight) reportingInstruction() string {
	var body strings.Builder
	body.WriteString("When you declare the work finished, include exactly one line for each memory candidate shown above. Use this exact prefix followed by one JSON object: codeflux-memory-influence ")
	body.WriteString(`{"candidate_id":"ID","action":"used|adapted|rejected","justification":"what you actually did and why"}`)
	body.WriteString(". Use used only when copied without a contract-bearing change, adapted when it materially informed changed work, and rejected when you deliberately did not apply it. Do not report an action before it occurred. Required candidate IDs:")
	for _, item := range flight.presented {
		body.WriteString(" ")
		body.WriteString(item.candidateID)
	}
	return body.String()
}

type memoryInfluenceReport struct {
	CandidateID   string `json:"candidate_id"`
	Action        string `json:"action"`
	Justification string `json:"justification"`
}

// recordReportedInfluence persists only explicit completion-turn reports for
// candidates this attempt was actually shown. Missing, malformed, duplicate,
// or foreign reports remain retrieved-only rather than being guessed.
func (execution *AgentExecution) recordReportedInfluence(
	ctx context.Context,
	episode storage.Episode,
	flight eligibleMemoryPreflight,
	completionMessage string,
) (recorded int, refused int) {
	if execution == nil || execution.repositories == nil || episode.ID.IsZero() {
		return 0, len(flight.presented)
	}
	presented := make(map[string]bool, len(flight.presented))
	for _, item := range flight.presented {
		presented[item.candidateID] = true
	}
	reports := map[string]memoryInfluenceReport{}
	const prefix = "codeflux-memory-influence "
	for _, line := range strings.Split(completionMessage, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, prefix) {
			continue
		}
		var report memoryInfluenceReport
		if err := json.Unmarshal([]byte(strings.TrimSpace(strings.TrimPrefix(line, prefix))), &report); err != nil {
			continue
		}
		report.CandidateID = strings.TrimSpace(report.CandidateID)
		report.Action = strings.TrimSpace(report.Action)
		report.Justification = strings.TrimSpace(report.Justification)
		if !presented[report.CandidateID] || report.Justification == "" || len(report.Justification) > 2048 {
			continue
		}
		if _, duplicate := reports[report.CandidateID]; duplicate {
			delete(reports, report.CandidateID)
			presented[report.CandidateID] = false
			continue
		}
		reports[report.CandidateID] = report
	}
	for _, item := range flight.presented {
		report, ok := reports[item.candidateID]
		if !ok || !presented[item.candidateID] {
			refused++
			continue
		}
		action := retrievalgate.AgentInfluenceAction(report.Action)
		if action != retrievalgate.AgentInfluenceActionUsed &&
			action != retrievalgate.AgentInfluenceActionAdapted &&
			action != retrievalgate.AgentInfluenceActionRejected {
			refused++
			continue
		}
		digest := sha256.Sum256([]byte(episode.ID.String() + "\x00" + item.candidateID))
		identity := hex.EncodeToString(digest[:])
		_, err := execution.repositories.RecordEpisodeMemoryInfluence(ctx, storage.RecordEpisodeMemoryInfluence{
			ID:                    "influence-" + identity,
			EpisodeID:             episode.ID,
			CandidateID:           item.candidateID,
			Action:                action,
			JustificationRedacted: report.Justification,
			IdempotencyKey:        "completion-report-" + identity,
		})
		if err != nil {
			refused++
			continue
		}
		recorded++
		// MEM-041: a rejection is the moment to ask whether the rejections
		// agree. Evaluated per rejected item rather than once at the end
		// because the artifact identity is what the check is about, and this
		// loop is where it is in hand.
		if action == retrievalgate.AgentInfluenceActionRejected {
			execution.reviewRejectionPattern(ctx, item.revisionID)
		}
	}
	return recorded, refused
}

// reviewRejectionPattern asks whether this artifact's rejections have started
// to agree with each other, and opens a question if they have (MEM-041).
//
// Resolving the revision to its artifact here rather than carrying the artifact
// through the preflight: a re-worded fact is the same claim, so the pattern is
// a property of the artifact, and a run rejecting revision 2 for the reason it
// rejected revision 1 is one complaint twice.
func (execution *AgentExecution) reviewRejectionPattern(ctx context.Context, revisionID string) {
	parsed, err := domain.ParseMemoryArtifactRevisionID(revisionID)
	if err != nil {
		return
	}
	revision, err := execution.repositories.GetMemoryArtifactRevision(ctx, parsed)
	if err != nil {
		return
	}
	projectID, found, err := execution.repositories.GetMemoryArtifactProject(ctx, revision.ArtifactID)
	if err != nil || !found {
		return
	}
	execution.openRejectionPatternContradiction(ctx, projectID, revision.ArtifactID)
}

func (flight eligibleMemoryPreflight) evidence() map[string]any {
	presented := make([]map[string]string, 0, len(flight.presented))
	for _, item := range flight.presented {
		presented = append(presented, map[string]string{
			"candidate_id": item.candidateID,
			"revision_id":  item.revisionID,
			"kind":         string(item.kind),
			"disposition":  "retrieved-only",
		})
	}
	if flight.exposureFailures > 0 {
		return map[string]any{
			"considered":        flight.considered,
			"presented":         presented,
			"refused":           flight.refused,
			"exposure_failures": flight.exposureFailures,
		}
	}
	return map[string]any{
		"eligible_considered": flight.considered,
		"eligible_presented":  len(flight.presented),
		"eligible_refused":    flight.refused,
		"presented":           presented,
	}
}

func (flight eligibleMemoryPreflight) summary() string {
	base := fmt.Sprintf("%d eligible candidate(s), %d presented, %d refused",
		flight.considered, len(flight.presented), flight.refused)
	if flight.exposureFailures > 0 {
		// Surfaced rather than counted quietly: an unrecorded exposure is a
		// weakened independence check later, and a reader cannot infer it from
		// the presented count.
		base += fmt.Sprintf(", %d exposure row(s) unrecorded", flight.exposureFailures)
	}
	return base
}
