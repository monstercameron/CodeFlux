// Package storage: collisions -- when two memories disagree (MEM-058,
// docs/memory-subsystem.md §4.11c).
//
// Two of the six disagreement shapes are dissolved before any of this runs, and
// treating them as contradictions is how a resolver becomes a mess:
//
//   - CROSS-DOMAIN is not a disagreement. `correctness` says "do X" and `spend`
//     says "X is expensive"; the domain axis already forbids spend from
//     informing a correctness decision (MEM-030), so the resolution is
//     structural and needs no rule here.
//   - CROSS-LEVEL is a descent trigger, not a contradiction. An L3 rule saying
//     "always X" against an L1 fact recording X failing here means the
//     projection is lossy, and the durable answer is narrowing the rule
//     (MEM-060), not choosing between them.
//
// DETECTION IS DELIBERATELY INCOMPLETE, and that is the design rather than a
// gap in it. Two points only -- at mint (one indexed lookup) and at
// co-retrieval (pairwise within one presented set, at most 8 items so at most
// 28 pairs). There is NO global scan: all-pairs is O(n^2) in store size, which
// AGENTS.md forbids and which would grow precisely as memory succeeds. The
// honest consequence is that two contradictory memories which never co-occur
// stay undetected indefinitely. That is recorded here as a limitation rather
// than presented as coverage.
package storage

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// CollisionKeyVersion stamps the grouping rules below.
//
// Versioned exactly like MEM-022's routing key and for the same reason: a key
// whose grouping changed is a different key wearing the same value, and a
// reader comparing two keys computed under different rules would conclude two
// unrelated memories are about the same subject.
const CollisionKeyVersion = 1

// CollisionKeyFor groups claims that could be about the same subject.
//
// COARSER than the normalised identity used for dedupe, which must be exact,
// but fine enough that two claims sharing a key are plausibly about one thing.
// Getting this wrong in either direction has a cost: too coarse files
// contradictions between unrelated memories, too fine files none at all.
//
// An empty key means "this kind has no subject two memories could share", and
// detection treats it as colliding with nothing. That is the fail-safe
// direction: a missed collision costs a contradiction nobody filed, while a
// spurious one costs a false accusation against a memory that is fine.
func CollisionKeyFor(content domain.MemoryArtifactContent) string {
	var subject string
	switch {
	case content.ReviewedCommand != nil:
		// (repository, purpose): "how this project builds" is one subject, and
		// two commands claiming it are the case §4.11c calls most common.
		subject = "reviewed-command:" + content.ReviewedCommand.Repository.String() +
			":" + string(content.ReviewedCommand.Purpose)

	case content.RepositoryConvention != nil:
		// The rule target. Two conventions about formatting are about one
		// thing; a formatting one and a static-analysis one are not.
		subject = "repository-convention:" + content.RepositoryConvention.Repository.String() +
			":" + normaliseCollisionSubject(content.RepositoryConvention.Scope)

	case content.RepositoryFact != nil:
		subject = "repository-fact:" + content.RepositoryFact.Repository.String() +
			":" + string(content.RepositoryFact.Category)

	case content.ExecutionRecipe != nil:
		// The applicability class. Two recipes for the same situation compete;
		// two for different situations do not.
		subject = "execution-recipe:" +
			normaliseCollisionSubject(content.ExecutionRecipe.ApplicabilityStatement)

	case content.FileToTestMapping != nil:
		subject = "file-to-test-mapping:" + content.FileToTestMapping.Repository.String() +
			":" + normaliseCollisionSubject(content.FileToTestMapping.SourcePath)

	default:
		// Regression cases, atom references and hypotheses have no subject two
		// of them could contest. A regression case is about one demonstrated
		// failure, an atom reference points at one atom, and a hypothesis
		// claims nothing -- so nothing can contradict it.
		return ""
	}
	digest := sha256.Sum256([]byte(subject))
	return hex.EncodeToString(digest[:])
}

// normaliseCollisionSubject folds the incidental differences that would
// otherwise split one subject into two keys.
//
// Case and surrounding whitespace only. Anything cleverer -- stemming,
// synonyms, token overlap -- would be a similarity judgement, and similarity
// may discover candidates but never establishes that two claims are about the
// same thing.
func normaliseCollisionSubject(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(value), " "))
}

// SetMemoryArtifactCollisionKey records the key for one artifact.
//
// Write-once: the key is a property of an immutable claim, and recomputing one
// in place would move an artifact into a different collision group without
// anything recording that it moved. A trigger enforces the same rule.
func (repositories *Repositories) SetMemoryArtifactCollisionKey(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
	key string,
) error {
	if artifactID.IsZero() {
		return errors.New("memory artifact ID must not be empty")
	}
	version := CollisionKeyVersion
	if key == "" {
		// An empty key is "no subject", which carries no version: stamping one
		// would claim a grouping was applied when none was.
		version = 0
	}
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`UPDATE memory_artifacts SET collision_key = ?, collision_key_version = ? WHERE id = ?`,
		key, version, artifactID,
	)
	return classify("set memory artifact collision key", err)
}

// MemoryCollisionParty is one side of a collision, with everything the
// precedence ladder reads.
type MemoryCollisionParty struct {
	ArtifactID domain.MemoryArtifactID
	RevisionID domain.MemoryArtifactRevisionID
	Polarity   MemoryPolarity
	Level      int
	Assurance  domain.AssuranceLevel
	// PredicateCount stands in for applicability specificity: a memory with
	// more declared predicates applies in strictly fewer situations, which is
	// what "more specific" means mechanically. A judgement about which
	// predicate is narrower would be a similarity call.
	PredicateCount int
	// LastConfirmedMicros orders staleness.
	LastConfirmedMicros int64
	// Falsified marks a party with a recorded counterexample, which is what
	// turns two positives from alternatives into a contradiction.
	Falsified bool
}

// MemoryCollisionOutcome is what a detected collision decided.
type MemoryCollisionOutcome struct {
	// Winner is what the RUN sees. Precedence unblocks the run; it never
	// settles the question.
	Winner MemoryCollisionParty
	Loser  MemoryCollisionParty
	// FilesContradiction says whether this pair is a real disagreement rather
	// than two compatible alternatives.
	FilesContradiction bool
	// Reason names the ladder rung that decided, so a reader can see WHY one
	// memory outranked another rather than inferring it.
	Reason string
}

// ClassifyMemoryCollision applies §4.11c's four cases and the precedence
// ladder.
//
// POS VS POS IS THE MOST COMMON AND THE LEAST DANGEROUS, which is why it must
// not be treated as an error: "build with `go build ./...`" and "build with
// `make build`" can both be true. It files a contradiction only when their
// applicability overlaps AND one carries a falsification. Flagging every pair
// would fill the ledger with noise and train everyone to ignore it.
func ClassifyMemoryCollision(first, second MemoryCollisionParty) MemoryCollisionOutcome {
	winner, loser, reason := applyMemoryPrecedence(first, second)
	outcome := MemoryCollisionOutcome{Winner: winner, Loser: loser, Reason: reason}

	switch {
	case first.Polarity == MemoryPolarityConstraint || second.Polarity == MemoryPolarityConstraint:
		// Anything against a constraint: the constraint outranks, and a claim
		// violating an invariant is a genuine disagreement.
		outcome.FilesContradiction = first.Polarity != second.Polarity

	case first.Polarity == MemoryPolarityNegative && second.Polarity == MemoryPolarityNegative:
		// Two prohibitions are usually independent and harmless. They are only
		// a problem when jointly exhaustive, which no pairwise check can see --
		// that is MEM-059's deadlock, detected from run behaviour instead.
		outcome.FilesContradiction = false

	case first.Polarity == MemoryPolarityNegative || second.Polarity == MemoryPolarityNegative:
		// "Use X" and "do not use X": at least one is false, or neither carries
		// the predicate that separates them.
		outcome.FilesContradiction = true

	default:
		// Two positives: alternatives unless their applicability overlaps and
		// one has been falsified.
		overlapping := first.PredicateCount == 0 && second.PredicateCount == 0
		outcome.FilesContradiction = overlapping && (first.Falsified || second.Falsified)
	}
	return outcome
}

// applyMemoryPrecedence walks the ladder in order and names the rung that
// decided.
//
// Rung 1 is fail-safe rather than arbitrary: a wrongly blocked run is
// recoverable and a wrongly permitted one may not be, so constraint outranks
// negative outranks positive.
func applyMemoryPrecedence(
	first, second MemoryCollisionParty,
) (winner, loser MemoryCollisionParty, reason string) {
	for _, rung := range []struct {
		name  string
		score func(MemoryCollisionParty) int
	}{
		{"polarity", func(party MemoryCollisionParty) int { return memoryPolarityPrecedence(party.Polarity) }},
		{"specificity", func(party MemoryCollisionParty) int { return -party.PredicateCount }},
		{"level", func(party MemoryCollisionParty) int { return party.Level }},
		{"assurance", func(party MemoryCollisionParty) int { return memoryAssurancePrecedence(party.Assurance) }},
		{"recency", func(party MemoryCollisionParty) int {
			// Negated so that lower is better throughout the ladder, which
			// keeps every rung readable the same way.
			if party.LastConfirmedMicros > 0 {
				return -1
			}
			return 0
		}},
	} {
		firstScore, secondScore := rung.score(first), rung.score(second)
		if firstScore != secondScore {
			if firstScore < secondScore {
				return first, second, rung.name
			}
			return second, first, rung.name
		}
	}
	// Recency by actual timestamp, then artifact id ascending: deterministic,
	// as always, so the same pair always resolves the same way.
	if first.LastConfirmedMicros != second.LastConfirmedMicros {
		if first.LastConfirmedMicros > second.LastConfirmedMicros {
			return first, second, "recency"
		}
		return second, first, "recency"
	}
	if first.ArtifactID.String() < second.ArtifactID.String() {
		return first, second, "artifact-id"
	}
	return second, first, "artifact-id"
}

func memoryPolarityPrecedence(polarity MemoryPolarity) int {
	switch polarity {
	case MemoryPolarityConstraint:
		return 0
	case MemoryPolarityNegative:
		return 1
	case MemoryPolarityPositive:
		return 2
	default:
		return 3
	}
}

func memoryAssurancePrecedence(level domain.AssuranceLevel) int {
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
		return 4
	}
}

// ListCollidingMemoryArtifacts is the mint-time detection point: one indexed
// lookup of live artifacts sharing a key, inside one project.
//
// Version-matched, because a key computed under different grouping rules is a
// different key. An empty key returns nothing rather than matching every other
// empty one -- "no subject" is not a subject two memories share.
func (repositories *Repositories) ListCollidingMemoryArtifacts(
	ctx context.Context,
	projectID domain.ProjectID,
	key string,
	exclude domain.MemoryArtifactID,
) ([]domain.MemoryArtifactID, error) {
	if projectID.IsZero() {
		return nil, errors.New("project ID must not be empty")
	}
	if key == "" {
		return nil, nil
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id FROM memory_artifacts
		 WHERE project_id = ? AND collision_key = ? AND collision_key_version = ?
		   AND deleted_at_unix_micros IS NULL AND id != ?
		 ORDER BY id`,
		projectID, key, CollisionKeyVersion, exclude,
	)
	if err != nil {
		return nil, classify("list colliding memory artifacts", err)
	}
	defer rows.Close()
	var ids []domain.MemoryArtifactID
	for rows.Next() {
		var id domain.MemoryArtifactID
		if err := rows.Scan(&id); err != nil {
			return nil, classify("scan colliding memory artifact", err)
		}
		ids = append(ids, id)
	}
	return ids, classify("list colliding memory artifacts", rows.Err())
}

// MaximumCoRetrievalPairs bounds the second detection point.
//
// Eight presented items give twenty-eight pairs. The bound is stated rather
// than assumed because the presentation cap and this one have to move together:
// raising the first without the second turns a trivial check into a quadratic
// one.
const MaximumCoRetrievalPairs = 28

// DetectCoRetrievedCollisions is the co-retrieval detection point: pairwise
// within ONE presented set.
//
// Bounded by construction and refuses rather than truncates when the set is too
// large. Truncating would silently check some pairs and not others, and a
// reader could not tell which -- worse than not checking at all, because it
// looks like coverage.
func DetectCoRetrievedCollisions(
	presented []MemoryCollisionParty,
	keys map[domain.MemoryArtifactID]string,
) ([]MemoryCollisionOutcome, error) {
	pairs := len(presented) * (len(presented) - 1) / 2
	if pairs > MaximumCoRetrievalPairs {
		return nil, fmt.Errorf(
			"a presented set of %d items gives %d pairs, above the declared bound of %d",
			len(presented), pairs, MaximumCoRetrievalPairs)
	}
	var outcomes []MemoryCollisionOutcome
	for i := 0; i < len(presented); i++ {
		for j := i + 1; j < len(presented); j++ {
			first, second := presented[i], presented[j]
			key := keys[first.ArtifactID]
			if key == "" || key != keys[second.ArtifactID] {
				continue
			}
			outcomes = append(outcomes, ClassifyMemoryCollision(first, second))
		}
	}
	sort.SliceStable(outcomes, func(i, j int) bool {
		return outcomes[i].Winner.ArtifactID.String() < outcomes[j].Winner.ArtifactID.String()
	})
	return outcomes, nil
}

// FileMemoryCollisionContradiction records what a collision proved.
//
// ORACLE ⑥, and its one honest limit: two memories that cannot both be true
// prove at least one is false WITHOUT RUNNING ANYTHING -- but not WHICH. So it
// opens a contradiction and hands it to an oracle that can discriminate;
// re-execution usually can, and cheaply. It never quarantines on its own.
//
// Idempotent on the pair: the same two memories colliding in ten runs is one
// open question, not ten.
func (repositories *Repositories) FileMemoryCollisionContradiction(
	ctx context.Context,
	projectID domain.ProjectID,
	outcome MemoryCollisionOutcome,
) (MemoryContradiction, bool, error) {
	if !outcome.FilesContradiction {
		return MemoryContradiction{}, false, nil
	}
	// The identity is the unordered pair, so which side happened to win
	// precedence this run does not mint a second question.
	left, right := outcome.Winner.ArtifactID, outcome.Loser.ArtifactID
	if left.String() > right.String() {
		left, right = right, left
	}
	digest := sha256.Sum256([]byte(left.String() + "\x00" + right.String()))
	identity := "collision-" + hex.EncodeToString(digest[:])
	counterpart := outcome.Loser.ArtifactID
	contradiction, err := repositories.OpenMemoryContradiction(ctx, OpenMemoryContradiction{
		ID: identity, ProjectID: projectID, Kind: ContradictionCollision,
		SubjectArtifactID:     outcome.Winner.ArtifactID,
		CounterpartArtifactID: &counterpart,
		DetailRedacted: "two memories about one subject cannot both be true; " +
			outcome.Reason + " decided which the run sees, and settles nothing",
		IdempotencyKey: identity,
	})
	if err != nil {
		return MemoryContradiction{}, false, err
	}
	return contradiction, true, nil
}
