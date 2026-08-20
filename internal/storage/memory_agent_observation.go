// Package storage: capturing the agent's own experience (MEM-054, §4.5).
//
// Narrative, tool traces and clarification questions are the largest thing a
// run produces and the only thing it produced that nothing kept. They land as
// observation-hypotheses: candidate maturity, navigation domain, evidence
// strength none -- which ObservationHypothesisContent pins structurally rather
// than by convention.
//
// THE SOURCE GATE IS WAIVED, AND THE FORM GATES ARE NOT. That asymmetry is the
// whole design. §31 refuses agent self-report as evidence because a claim
// backed only by the claimant is not evidence -- but a hypothesis CLAIMS
// NOTHING. It cannot be relied on, cannot reach a correctness gate, and cannot
// be injected on a first attempt, so admitting one costs nothing that the
// source gate was protecting. The form gates still apply in full: a hypothesis
// naming a temp path is exactly as unmatchable as a fact naming one, and
// unmatchable material is pure cost whatever its epistemic status.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MaximumAgentObservationBytes bounds one captured statement.
//
// Same bound and same reason as a gate-failure statement: the normalised text
// IS the dedupe key, so an unbounded statement makes the key unbounded, and one
// rambling narrative would crowd out every other observation.
const MaximumAgentObservationBytes = 1024

// AgentObservationSource names where an observation came from.
//
// Recorded because the three have very different base rates of being worth
// anything, and a later analysis that cannot separate them cannot learn which
// channel is worth keeping.
type AgentObservationSource string

const (
	// AgentObservationNarrative: what the run said about its own work.
	AgentObservationNarrative AgentObservationSource = "narrative"
	// AgentObservationToolTrace: what the run's tool calls revealed.
	AgentObservationToolTrace AgentObservationSource = "tool-trace"
	// AgentObservationClarification: a question the run asked about the
	// request, which is often the most useful of the three -- it names an
	// ambiguity the requester could remove permanently.
	AgentObservationClarification AgentObservationSource = "clarification"
)

// IsValid reports whether the source is declared.
func (source AgentObservationSource) IsValid() bool {
	switch source {
	case AgentObservationNarrative, AgentObservationToolTrace, AgentObservationClarification:
		return true
	default:
		return false
	}
}

// CaptureAgentObservation declares one observation to keep.
type CaptureAgentObservation struct {
	Episode   Episode
	Source    AgentObservationSource
	Statement string
}

// CaptureAgentObservation admits one thing the run noticed, as a hypothesis.
//
// Deduped by NORMALISED statement, so an agent saying the same thing in forty
// episodes produces one hypothesis with forty supporting episodes rather than
// forty artifacts. Normalisation folds WHITESPACE only -- anything cleverer
// would be a similarity judgement, and two statements that differ in substance
// must stay two observations. Case is not folded, matching every other kind;
// the cost is that one sentence in two capitalisations is two hypotheses.
//
// Returns found=false when the observation was refused by a form gate, which is
// an ordinary outcome rather than an error: most of what a run says is not
// worth keeping, and a caller looping over a narrative should not have to
// distinguish "not worth keeping" from "the store is broken".
func (repositories *Repositories) CaptureAgentObservation(
	ctx context.Context,
	input CaptureAgentObservation,
) (ExtractedMemoryFact, bool, error) {
	switch {
	case input.Episode.ID.IsZero():
		return ExtractedMemoryFact{}, false, errors.New("episode must not be empty")
	case input.Episode.ProjectID.IsZero() || input.Episode.RepositoryID.IsZero():
		return ExtractedMemoryFact{}, false, errors.New("episode must name its project and repository")
	case !input.Source.IsValid():
		return ExtractedMemoryFact{}, false, errors.New("agent observation source is not declared")
	}
	// Stored in its NORMALISED form, not as said. Identity normalisation folds
	// whitespace, but UpsertExtractedMemoryFact only RECONFIRMS when the stored
	// content is byte-identical -- a differently spaced retelling of one
	// observation would otherwise supersede the first and mint a second
	// artifact under M21-048. Storing the folded form is what makes "deduped by
	// normalised statement" true rather than nearly true.
	//
	// Case is deliberately preserved: domain.normalizeMemoryFactText is
	// case-sensitive by design, so folding it here would make this path
	// disagree with every other kind about what one claim is.
	statement := strings.Join(strings.Fields(input.Statement), " ")
	if len(statement) > MaximumAgentObservationBytes {
		statement = statement[:MaximumAgentObservationBytes]
	}
	// The form gates, in full. A hypothesis naming a temp path is as
	// unmatchable as a fact naming one.
	if err := MemoryStatementFormGate(statement); err != nil {
		return ExtractedMemoryFact{}, false, nil
	}
	content, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: input.Episode.RepositoryID,
		Statement:  statement,
		Strength:   domain.EvidenceStrengthNone,
	})
	if err != nil {
		return ExtractedMemoryFact{}, false, nil
	}
	outcome, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         input.Episode.ProjectID,
		Content:           content,
		DeterministicSeed: AgentObservationSeed(input.Episode.RepositoryID, statement),
		SupportingEpisode: &input.Episode.ID,
		// No evidence, and not because none was available: evidence is what
		// promotes a candidate to validated, and a hypothesis that promoted
		// itself by being said would be the self-report path §31 closes.
	})
	if err != nil {
		return ExtractedMemoryFact{}, false, err
	}
	return ExtractedMemoryFact{Content: content, Upsert: outcome}, true, nil
}

// AgentObservationSeed is the dedupe identity: one statement, one hypothesis,
// however many runs say it.
//
// The SOURCE is deliberately not part of the seed. The same observation
// arriving once through a narrative and once through a tool trace is one
// observation twice, and keying on the channel would mint two.
func AgentObservationSeed(repositoryID domain.RepositoryID, statement string) string {
	normalised := strings.ToLower(strings.Join(strings.Fields(statement), " "))
	digest := sha256.Sum256([]byte(repositoryID.String() + "\x00" + normalised))
	return "agent-observation:" + hex.EncodeToString(digest[:])
}
