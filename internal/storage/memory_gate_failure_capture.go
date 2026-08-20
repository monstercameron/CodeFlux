// Package storage: learning from the runs nobody accepted (MEM-053).
//
// Extraction fired only on `status = closed AND outcome = accepted`, and
// EpisodeOutcome has four values, so three of four taught nothing -- and even
// inside an accepted episode the failed attempts were discarded.
//
// The existing rule is RIGHT that a non-accepted episode establishes no
// positive: nobody accepted the work, so nothing about it is known to be good.
// Treating that as "nothing at all" is the bug. A gate that failed is a fact
// about the world regardless of what a person later decided about the run as a
// whole, and it is the cheapest fact this system throws away.
//
// # WHAT IS MINTED, AND WHAT DELIBERATELY IS NOT
//
// Only observation-hypotheses: navigation domain, candidate maturity, evidence
// strength none, which ObservationHypothesisContent pins structurally. A
// hypothesis claims nothing, which is exactly the right claim to make about a
// gate failure at capture time.
//
// NOT a regression case, even though MEM-014's promotion ladder ends there.
// Three of its four conditions are satisfied at capture -- the stage names a
// reproducible input and a stable oracle, and the failure was demonstrated --
// but the fourth, an expected outcome, is not known until somebody says what
// the program should have done instead. Minting one anyway would put an
// unowned claim into the correctness domain.
//
// NOT a mechanical rule or an advisory pattern either: those content types do
// not exist yet (MEM-051), which is recorded rather than worked around.
package storage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// gateFailureCaptureStages are the stages MEM-053 starts with.
//
// All three fail with a reproducible input and a stable oracle, which is what
// makes their failures worth keeping: a reader can re-run them and get the same
// answer. Stages whose failure is a matter of degree or of judgement are
// deliberately absent -- MEM-074 maps the remaining thirty-eight, and adding
// one here without its oracle would mint an unfalsifiable claim.
var gateFailureCaptureStages = map[pipeline.Number]bool{
	pipeline.StageAtomVerification: true,
	pipeline.StageEndToEndTests:    true,
	pipeline.StageAdversarial:      true,
}

// MaximumGateFailureStatementBytes bounds one captured statement.
//
// A stage detail is already redacted at write time (AGENTS.md: redaction
// happens before persistence), so this bounds size rather than sensitivity: an
// unbounded statement would make the normalised-identity dedupe key unbounded
// too, and one enormous failure would crowd out every other hypothesis.
const MaximumGateFailureStatementBytes = 1024

// ExtractGateFailureHypothesesFromEpisode captures what an episode's failed
// gates observed, whatever the episode's outcome turned out to be.
//
// Deliberately NOT gated on acceptance. It is gated on the episode being
// CLOSED, because a stage that is still running has not failed yet, and on the
// stage having actually failed.
//
// Deduped by normalised statement through UpsertExtractedMemoryFact, so an
// agent hitting the same wall in forty episodes produces one hypothesis with
// forty supporting episodes rather than forty artifacts.
func (repositories *Repositories) ExtractGateFailureHypothesesFromEpisode(
	ctx context.Context,
	episodeID domain.EpisodeID,
) ([]ExtractedMemoryFact, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	episode, err := repositories.GetEpisode(ctx, episodeID)
	if err != nil {
		return nil, err
	}
	if episode.Status != domain.EpisodeStatusClosed {
		return nil, fmt.Errorf("%w: episode %s", ErrMemoryFactExtractionEpisodeNotClosed, episode.ID)
	}
	stages, err := repositories.ListPipelineStages(ctx, episode.TaskID, episode.Attempt)
	if err != nil {
		return nil, err
	}
	extracted := make([]ExtractedMemoryFact, 0, len(gateFailureCaptureStages))
	for _, stage := range stages {
		if !gateFailureCaptureStages[stage.Stage] || stage.State != pipeline.StateFailed {
			continue
		}
		statement := gateFailureStatement(stage)
		if statement == "" {
			// A failed stage that recorded no detail describes nothing a later
			// run could act on. Skipped rather than minted as an empty claim.
			continue
		}
		if err := MemoryStatementFormGate(statement); err != nil {
			// Unmatchable, so it would never help a later run and would sit in
			// the store forever being counted. Dropped at capture rather than
			// filtered at retrieval, where the cost is already paid.
			continue
		}
		content, err := domain.NewObservationHypothesisMemoryContent(
			domain.ObservationHypothesisContent{
				Repository: episode.RepositoryID,
				Statement:  statement,
				Strength:   domain.EvidenceStrengthNone,
			})
		if err != nil {
			continue
		}
		outcome, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
			ProjectID: episode.ProjectID,
			Content:   content,
			// The seed is the STAGE and the repository, not the episode: two
			// episodes hitting the same wall are the same observation, and a
			// per-episode seed would mint one artifact per run.
			DeterministicSeed: "gate-failure:" + episode.RepositoryID.String() + ":" + stage.Name,
			SupportingEpisode: &episode.ID,
			// No evidence, deliberately. Evidence is what promotes a candidate
			// to validated, and a gate failure is an observation rather than a
			// corroborated fact. Passing any here would launder "something went
			// wrong once" into project memory as an established truth.
		})
		if err != nil {
			return nil, err
		}
		extracted = append(extracted, ExtractedMemoryFact{Content: content, Upsert: outcome})
	}
	return extracted, nil
}

// gateFailureStatement renders one failed stage as a claim a later run could
// recognise.
//
// It names the stage and its gate, because "end-to-end-tests failed" without
// the gate is unactionable, and it carries the already-redacted detail so the
// specific failure is recoverable. Truncated rather than dropped when long: the
// first kilobyte of a failure is where the useful part is.
func gateFailureStatement(stage PipelineStageRecord) string {
	detail := strings.TrimSpace(stage.DetailRedacted)
	if detail == "" {
		return ""
	}
	statement := fmt.Sprintf("The %s gate failed: %s", stage.Name, detail)
	if gate := strings.TrimSpace(stage.Gate); gate != "" {
		statement = fmt.Sprintf("The %s gate (%s) failed: %s", stage.Name, gate, detail)
	}
	if len(statement) > MaximumGateFailureStatementBytes {
		statement = statement[:MaximumGateFailureStatementBytes]
	}
	return statement
}

// MemoryStatementFormGate refuses a statement no later run could match.
//
// The FORM gate, as distinct from the source gate: it asks nothing about where
// a claim came from or how well evidenced it is, only whether the claim is
// still true of anything after the run that produced it ends.
//
// A statement naming a temporary directory, an absolute path from one machine,
// or one run's own identifiers is unmatchable by construction. It is not merely
// ugly -- it can never apply to a later situation, so it would occupy a slot,
// be counted in every effectiveness measurement, and help nobody. Dropping it
// at capture is cheaper than filtering it at retrieval, where the cost of
// storing and ranking it has already been paid.
//
// Deliberately crude, and bounded to markers that are unambiguous. A gate that
// tried to judge whether prose was "general enough" would refuse real claims,
// and a false refusal here loses a memory silently.
func MemoryStatementFormGate(statement string) error {
	trimmed := strings.TrimSpace(statement)
	if trimmed == "" {
		return errors.New("a memory statement must not be empty")
	}
	lowered := strings.ToLower(trimmed)
	for _, marker := range []string{
		`appdata\local\temp`, "/tmp/", `\temp\`, "/var/folders/",
		`c:\users\`, "/users/", "/home/",
	} {
		if strings.Contains(lowered, marker) {
			return fmt.Errorf("a memory statement naming %q is unmatchable by a later run", marker)
		}
	}
	// One run's own identifiers name that run and nothing else. The prefixes
	// are this codebase's declared ID grammar, so matching them is exact rather
	// than a guess about what looks like an identifier.
	for _, prefix := range []string{"run_", "tsk_", "epi_", "mrv_", "mem_", "evd_", "wsp_"} {
		if strings.Contains(lowered, prefix) {
			return fmt.Errorf("a memory statement naming a %s identifier describes one run only", prefix)
		}
	}
	return nil
}
