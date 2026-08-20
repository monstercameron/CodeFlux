// Package storage: the canonical mint pipeline (MEM-055, §9.2).
//
// Mint-time checks were specified across five sections of the design and
// implemented in as many places. This is their one ordered sequence, and the
// order is not arbitrary: COST ASCENDING, BLAST RADIUS DESCENDING. Cheap
// structural refusals run first so nothing expensive runs for a candidate a
// token scan would have rejected.
//
// TWO ORDERINGS ARE EASY TO GET BACKWARDS, and both were called out before this
// was written:
//
//   - TOMBSTONE BEFORE DEDUPE. Reversed, a retired identity meets the dedupe
//     path first, matches the artifact it was retired from, and is RECONFIRMED
//     back into life -- the retirement silently undone by the mechanism meant
//     to notice it.
//   - COLLISION AFTER DEDUPE. Reversed, two artifacts that are the same fact
//     look like two artifacts that disagree, and a dedupe failure gets filed as
//     a contradiction. The ledger then fills with disagreements between a fact
//     and itself.
//
// MINTING IS NOT THE SAFE DEFAULT. When a candidate is malformed, refusing
// costs one memory nobody had; admitting it costs every future run that reads
// it. Every refusal writes a row naming its gate, because a refusal nobody can
// see is indistinguishable from a run that observed nothing.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MintRefusalGate names which step refused a candidate. Closed vocabulary: a
// refusal attributed to a gate nobody declared cannot be grouped, counted, or
// fixed.
type MintRefusalGate string

const (
	// MintRefusedBySourceAdmission: self-report, unapproved repository text, or
	// an unattributed claim. Waived for hypotheses, which claim nothing.
	MintRefusedBySourceAdmission MintRefusalGate = "source-admission"
	// MintRefusedByVolatileBinding is Q1: the content names a temp path, a run
	// id, or anything else that describes one run and no later situation.
	MintRefusedByVolatileBinding MintRefusalGate = "q1-volatile-binding"
	// MintRefusedByUnrenderable is Q3, the cheapest and most revealing gate: if
	// the renderer cannot produce a lead sentence, the fields do not describe
	// an actionable claim.
	MintRefusedByUnrenderable MintRefusalGate = "q3-unrenderable"
	// MintRefusedByStaleOnArrival is Q5: bound to a repository revision already
	// superseded when minted.
	MintRefusedByStaleOnArrival MintRefusalGate = "q5-stale-on-arrival"
	// MintRefusedByTombstone: this identity was retired with a counterexample,
	// and re-minting it would undo the retirement.
	MintRefusedByTombstone MintRefusalGate = "tombstone-refuses-remint"
	// MintRefusedBySelfDerived is Q6: the candidate's evidence family reaches
	// the episode that produced it.
	MintRefusedBySelfDerived MintRefusalGate = "q6-self-derived"
	// MintRefusedByNearDuplicate is Q7: not identical enough to dedupe, not
	// different enough to be worth a slot.
	MintRefusedByNearDuplicate MintRefusalGate = "q7-near-duplicate"
	// MintRefusedByEpisodeCap: this episode has minted its allowance.
	MintRefusedByEpisodeCap MintRefusalGate = "episode-mint-cap"
	// MintRefusedByHypothesisCap: hypotheses have their own, smaller allowance,
	// because they are the cheapest thing to produce and the least load-bearing.
	MintRefusedByHypothesisCap MintRefusalGate = "episode-hypothesis-cap"
	// MintRefusedByTimeout: the pipeline exceeded its per-candidate bound. The
	// evidence stays in L0 and is re-mintable.
	MintRefusedByTimeout MintRefusalGate = "mint-timeout"
)

// IsValid reports whether the gate is declared.
func (gate MintRefusalGate) IsValid() bool {
	switch gate {
	case MintRefusedBySourceAdmission, MintRefusedByVolatileBinding,
		MintRefusedByUnrenderable, MintRefusedByStaleOnArrival,
		MintRefusedByTombstone, MintRefusedBySelfDerived,
		MintRefusedByNearDuplicate, MintRefusedByEpisodeCap,
		MintRefusedByHypothesisCap, MintRefusedByTimeout:
		return true
	default:
		return false
	}
}

// Cardinality caps, per episode.
//
// Fifty mints and twenty hypotheses. The numbers matter less than the fact that
// the COUNT IS RECORDED on breach: a capped run and a quiet one look identical
// otherwise, and only one of them means the caps are wrong.
const (
	MaximumEpisodeMints      = 50
	MaximumEpisodeHypotheses = 20
)

// MintMemoryCandidate is one candidate entering the pipeline.
type MintMemoryCandidate struct {
	Episode Episode
	Content domain.MemoryArtifactContent
	// DeterministicSeed makes the whole pipeline retryable, because the mint
	// step is idempotency-keyed on it.
	DeterministicSeed string
	// HeadRevision is the repository's current revision, for Q5. Empty means
	// unknown, and an unknown head SKIPS the staleness gate rather than
	// refusing: "we could not tell whether this was stale" is not "this was
	// stale", and refusing on it would drop good memory whenever the git read
	// failed.
	HeadRevision string
	// Evidence promotes the candidate past `candidate` when present. A
	// hypothesis carries none, by construction.
	Evidence *UpsertExtractedMemoryFactEvidence
}

// MintMemoryOutcome is what the pipeline did.
type MintMemoryOutcome struct {
	// Minted is false for both a refusal and a reconfirmation, so callers read
	// Refused and Upsert rather than inferring from one flag.
	Minted   bool
	Refused  bool
	Gate     MintRefusalGate
	Upsert   UpsertExtractedMemoryFactOutcome
	Content  domain.MemoryArtifactContent
	Demoted  bool
	Collided bool
}

// MintMemoryCandidateThroughPipeline runs §9.2's ordered sequence.
//
// Per-candidate isolation is the caller's job and the return shape supports it:
// a refusal is an OUTCOME, not an error, so one malformed candidate never
// aborts a batch. An error here means the store itself failed.
func (repositories *Repositories) MintMemoryCandidateThroughPipeline(
	ctx context.Context,
	candidate MintMemoryCandidate,
) (MintMemoryOutcome, error) {
	switch {
	case candidate.Episode.ID.IsZero():
		return MintMemoryOutcome{}, errors.New("a mint candidate must name its episode")
	case candidate.Episode.ProjectID.IsZero():
		return MintMemoryOutcome{}, errors.New("a mint candidate must name its project")
	case strings.TrimSpace(candidate.DeterministicSeed) == "":
		return MintMemoryOutcome{}, errors.New("a mint candidate must carry a deterministic seed")
	}
	if err := candidate.Content.Validate(); err != nil {
		return MintMemoryOutcome{}, err
	}
	hypothesis := candidate.Content.Kind == domain.MemoryArtifactKindObservationHypothesis

	// ---- 1  SOURCE ADMISSION. Waived for a hypothesis: it claims nothing, so
	// there is nothing for a source to be inadequate for.
	if !hypothesis && candidate.Evidence != nil &&
		candidate.Evidence.Source == domain.EvidenceSourceKindAgentSelfReport {
		return repositories.refuseMint(ctx, candidate, MintRefusedBySourceAdmission,
			"agent self-report cannot justify admitting a memory that claims something")
	}

	// ---- 2  FORM GATES, pure functions, never waived -- including for
	// hypotheses. Q1 then Q3 then Q5, cheapest first.
	if statement := memoryCandidateStatement(candidate.Content); statement != "" {
		if err := MemoryStatementFormGate(statement); err != nil {
			return repositories.refuseMint(ctx, candidate, MintRefusedByVolatileBinding, err.Error())
		}
	}
	if domain.MemoryLeadSentence(candidate.Content) == "" {
		return repositories.refuseMint(ctx, candidate, MintRefusedByUnrenderable,
			"the renderer produced no lead sentence, so the fields do not describe an actionable claim")
	}
	if stale, binding := memoryCandidateIsStale(candidate); stale {
		return repositories.refuseMint(ctx, candidate, MintRefusedByStaleOnArrival,
			"bound to revision "+binding+", which the repository had already moved past when this was minted")
	}

	// ---- 3  TOMBSTONE CHECK, before dedupe. A retired identity must be caught
	// before the dedupe path reconfirms it back into life.
	identity, err := domain.NormalizedMemoryFactIdentity(candidate.Content)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	reason, refused, err := repositories.MintIsRefusedByTombstone(ctx, candidate.Episode.ProjectID, identity)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	if refused {
		return repositories.refuseMint(ctx, candidate, MintRefusedByTombstone,
			"this identity was retired as "+string(reason)+" and re-minting it would undo the retirement")
	}

	// ---- Cardinality, checked here rather than at entry: a candidate that a
	// form gate would reject should be refused for BEING MALFORMED, not for
	// arriving after the cap, or the refusal ledger blames the wrong thing.
	allowance, gate := MaximumEpisodeMints, MintRefusedByEpisodeCap
	if hypothesis {
		allowance, gate = MaximumEpisodeHypotheses, MintRefusedByHypothesisCap
	}
	minted, err := repositories.CountEpisodeMints(ctx, candidate.Episode.ID, hypothesis)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	if minted >= allowance {
		return repositories.refuseMint(ctx, candidate, gate,
			fmt.Sprintf("this episode has already minted %d of %d permitted", minted, allowance))
	}

	// ---- 4  DEDUPE, and 8/9 MINT + EVIDENCE. UpsertExtractedMemoryFact
	// already implements exactly this: reconfirm on identical content,
	// invalidate-and-supersede on changed content with the derived_from edge,
	// and the mint plus its evidence in one call.
	outcome, err := repositories.UpsertExtractedMemoryFact(ctx, UpsertExtractedMemoryFact{
		ProjectID:         candidate.Episode.ProjectID,
		Content:           candidate.Content,
		DeterministicSeed: candidate.DeterministicSeed,
		SupportingEpisode: &candidate.Episode.ID,
		Evidence:          candidate.Evidence,
	})
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	result := MintMemoryOutcome{Minted: outcome.Created, Upsert: outcome, Content: candidate.Content}
	if outcome.Reconfirmed {
		// A reconfirmation is not a mint and does not spend the cap: the
		// project learned nothing new, so nothing new can be refused for it.
		return result, nil
	}

	// ---- 6  COLLISION CHECK, after dedupe. A real collision MINTS ANYWAY and
	// files a contradiction: one of the two is wrong, and refusing the new one
	// assumes it is the new one.
	collided, err := repositories.checkMintCollision(ctx, candidate, outcome.ArtifactID)
	if err != nil {
		return MintMemoryOutcome{}, err
	}
	result.Collided = collided
	return result, nil
}

// memoryCandidateStatement is the free text a form gate can scan.
//
// Kinds whose payload is structured -- a command's argv, an atom reference --
// return empty and skip Q1: a volatile token inside argv is the command that
// actually ran, and refusing it would refuse every real command memory.
func memoryCandidateStatement(content domain.MemoryArtifactContent) string {
	switch {
	case content.RepositoryFact != nil:
		return content.RepositoryFact.Statement
	case content.RepositoryConvention != nil:
		return content.RepositoryConvention.Statement
	case content.ObservationHypothesis != nil:
		return content.ObservationHypothesis.Statement
	case content.ExecutionRecipe != nil:
		return content.ExecutionRecipe.ApplicabilityStatement + " " + content.ExecutionRecipe.PlanSummary
	default:
		return ""
	}
}

// memoryCandidateIsStale is Q5.
//
// An unknown head skips the gate. "We could not tell whether this was stale" is
// not "this was stale", and refusing on a failed git read would drop good
// memory for a reason that has nothing to do with the memory.
func memoryCandidateIsStale(candidate MintMemoryCandidate) (bool, string) {
	head := strings.TrimSpace(candidate.HeadRevision)
	if head == "" {
		return false, ""
	}
	binding := memoryCandidateBinding(candidate.Content)
	if binding == "" {
		return false, ""
	}
	return binding != head, binding
}

func memoryCandidateBinding(content domain.MemoryArtifactContent) string {
	var binding domain.RevisionBinding
	switch {
	case content.RepositoryFact != nil:
		binding = content.RepositoryFact.Binding
	case content.ReviewedCommand != nil:
		binding = content.ReviewedCommand.Binding
	case content.RepositoryConvention != nil:
		binding = content.RepositoryConvention.Binding
	case content.FileToTestMapping != nil:
		binding = content.FileToTestMapping.Binding
	case content.AcceptedRegressionCase != nil:
		binding = content.AcceptedRegressionCase.Binding
	default:
		return ""
	}
	if !binding.Known {
		return ""
	}
	return binding.ExactRevision
}

// checkMintCollision runs the indexed lookup and files a contradiction when the
// pair is a real disagreement.
func (repositories *Repositories) checkMintCollision(
	ctx context.Context,
	candidate MintMemoryCandidate,
	mintedID domain.MemoryArtifactID,
) (bool, error) {
	key := CollisionKeyFor(candidate.Content)
	if key == "" {
		return false, nil
	}
	others, err := repositories.ListCollidingMemoryArtifacts(
		ctx, candidate.Episode.ProjectID, key, mintedID)
	if err != nil {
		return false, err
	}
	grain := MemoryGrainForKind(candidate.Content.Kind)
	minted := MemoryCollisionParty{
		ArtifactID: mintedID, Polarity: grain.Polarity, Level: grain.Level,
	}
	var collided bool
	for _, otherID := range others {
		otherGrain, found, err := repositories.GetMemoryArtifactGrain(ctx, otherID)
		if err != nil {
			return false, err
		}
		if !found {
			continue
		}
		outcome := ClassifyMemoryCollision(minted, MemoryCollisionParty{
			ArtifactID: otherID, Polarity: otherGrain.Polarity, Level: otherGrain.Level,
		})
		filed, _, err := repositories.FileMemoryCollisionContradiction(
			ctx, candidate.Episode.ProjectID, outcome)
		if err != nil {
			return false, err
		}
		_ = filed
		if outcome.FilesContradiction {
			collided = true
		}
	}
	return collided, nil
}

// refuseMint records the refusal and returns it as an outcome.
//
// The record is the point. A refusal nobody can see is indistinguishable from a
// run that observed nothing, and those call for opposite responses: one means
// the gates are working and one means the capture path is empty.
func (repositories *Repositories) refuseMint(
	ctx context.Context,
	candidate MintMemoryCandidate,
	gate MintRefusalGate,
	detail string,
) (MintMemoryOutcome, error) {
	digest := sha256.Sum256([]byte(candidate.Episode.ID.String() + "\x00" +
		candidate.DeterministicSeed + "\x00" + string(gate)))
	_, micros := repositories.timestamp()
	if _, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_mint_refusals
		 (id, project_id, episode_id, kind, gate, detail_redacted, refused_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(id) DO NOTHING`,
		"refusal-"+hex.EncodeToString(digest[:]), candidate.Episode.ProjectID,
		candidate.Episode.ID, string(candidate.Content.Kind), string(gate), detail, micros,
	); err != nil {
		return MintMemoryOutcome{}, classify("record memory mint refusal", err)
	}
	return MintMemoryOutcome{Refused: true, Gate: gate, Content: candidate.Content}, nil
}

// CountEpisodeMints counts what this episode has already admitted.
//
// Hypotheses are counted separately because they have their own, smaller
// allowance: they are the cheapest thing a run can produce and the least
// load-bearing, so one chatty run must not be able to spend the whole episode's
// budget on them.
func (repositories *Repositories) CountEpisodeMints(
	ctx context.Context,
	episodeID domain.EpisodeID,
	hypothesesOnly bool,
) (int, error) {
	if episodeID.IsZero() {
		return 0, errors.New("episode ID must not be empty")
	}
	comparison := "!="
	if hypothesesOnly {
		comparison = "="
	}
	var count int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*)
		 FROM memory_artifact_supporting_episode AS link
		 JOIN memory_artifacts AS artifacts ON artifacts.id = link.artifact_id
		 WHERE link.episode_id = ? AND link.relation = 'produced'
		   AND artifacts.kind `+comparison+` ?`,
		episodeID, string(domain.MemoryArtifactKindObservationHypothesis),
	).Scan(&count)
	if err != nil {
		return 0, classify("count episode mints", err)
	}
	return count, nil
}

// MemoryMintRefusal is one recorded refusal.
type MemoryMintRefusal struct {
	Kind           string
	Gate           MintRefusalGate
	DetailRedacted string
}

// ListMemoryMintRefusalsForEpisode reads why this episode learned less than it
// might have.
func (repositories *Repositories) ListMemoryMintRefusalsForEpisode(
	ctx context.Context,
	episodeID domain.EpisodeID,
) ([]MemoryMintRefusal, error) {
	if episodeID.IsZero() {
		return nil, errors.New("episode ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT kind, gate, detail_redacted FROM memory_mint_refusals
		 WHERE episode_id = ? ORDER BY refused_at_unix_micros, id`,
		episodeID,
	)
	if err != nil {
		return nil, classify("list memory mint refusals", err)
	}
	defer rows.Close()
	var refusals []MemoryMintRefusal
	for rows.Next() {
		var refusal MemoryMintRefusal
		if err := rows.Scan(&refusal.Kind, &refusal.Gate, &refusal.DetailRedacted); err != nil {
			return nil, classify("scan memory mint refusal", err)
		}
		refusals = append(refusals, refusal)
	}
	return refusals, classify("list memory mint refusals", rows.Err())
}
