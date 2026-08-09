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
}

type eligibleMemoryItem struct {
	candidateID string
	revisionID  string
	kind        domain.MemoryArtifactKind
	content     string
}

func (execution *AgentExecution) loadEligibleMemoryPreflight(
	ctx context.Context, taskID domain.TaskID,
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
	seen := map[string]bool{}
	usedBytes := 0
	for _, candidate := range eligible {
		if seen[candidate.RevisionID.String()] {
			flight.refused++
			continue
		}
		revision, err := execution.repositories.GetMemoryArtifactRevision(
			ctx, candidate.RevisionID)
		if err != nil || revision.Kind == domain.MemoryArtifactKindObservationHypothesis {
			flight.refused++
			continue
		}
		encoded, err := json.Marshal(revision.Content)
		if err != nil || len(encoded) == 0 ||
			len(flight.presented) >= maximumEligibleMemoryItems ||
			usedBytes+len(encoded) > maximumEligibleMemoryContextBytes {
			flight.refused++
			continue
		}
		seen[candidate.RevisionID.String()] = true
		usedBytes += len(encoded)
		flight.presented = append(flight.presented, eligibleMemoryItem{
			candidateID: candidate.CandidateID,
			revisionID:  candidate.RevisionID.String(),
			kind:        revision.Kind,
			content:     string(encoded),
		})
	}
	return flight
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
	}
	return recorded, refused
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
	return map[string]any{
		"eligible_considered": flight.considered,
		"eligible_presented":  len(flight.presented),
		"eligible_refused":    flight.refused,
		"presented":           presented,
	}
}

func (flight eligibleMemoryPreflight) summary() string {
	return fmt.Sprintf("%d eligible candidate(s), %d presented, %d refused",
		flight.considered, len(flight.presented), flight.refused)
}
