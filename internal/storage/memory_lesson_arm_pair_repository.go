// Package storage: recording §31's Advisory Lesson Failure investigation
// (MEM-021, docs/plan.md §31 "Injection Surfaces and Timing",
// docs/memory-subsystem.md §4.11a).
//
// Attempt N is the clean arm and attempt N+1 the exposed arm, against the
// same starting revision and the same rung, at no cost beyond the attempt the
// run was going to spend anyway. This file is where that pairing becomes a
// durable, queryable fact.
//
// WHY VOIDING IS THE COMMON CASE. Escalation triggers on the same gate
// failing repeatedly, which is exactly when an advisory is admitted through
// the send-back for that gate (MEM-018), so the two mechanisms collide by
// construction. The run is never delayed to protect the measurement, so a
// pair whose rung moved between its two arms is recorded -- both arms, in
// full -- and marked void rather than silently dropped or quietly treated as
// a single-arm observation. VoidReason is computed from the two rungs at
// write time, never asserted freely, and the migration's own trigger refuses
// a row where the two disagree.
//
// WHY THE CONFIRMATION QUERY LIVES HERE. A void pair proves nothing about the
// advisory it names, and "excluded from confirming" has to be enforced at the
// one place every later consumer reads from -- CountConfirmingMemoryLessonArmPairs
// -- rather than trusted to every caller to re-check the flag. That count is
// what domain.AdvisoryPatternContent.CleanExposedPairs is minted from.
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// LessonArmPairVoidReason mirrors the one reason this table decides for
// itself. The wider vocabulary (fingerprint, artifact revision, base hash,
// projection version, artifact set) belongs to MemoryEfficacyVoidReason and
// is decided where a pair is MEASURED, not where it is recorded -- this table
// only ever needs the one reason available at record time.
type LessonArmPairVoidReason string

const (
	// LessonArmPairValid means the two arms ran at the same rung.
	LessonArmPairValid LessonArmPairVoidReason = ""
	// LessonArmPairVoidRungChanged mirrors storage.EfficacyVoidRungChanged's
	// value deliberately, so a pair recorded here and later folded into a
	// MemoryEfficacyPair for measurement carries the same reason string.
	LessonArmPairVoidRungChanged LessonArmPairVoidReason = "rung-changed"
)

// ErrLessonArmPairMissingInheritance is refused at record time: MEM-021a
// requires every pair to record what attempt N+1 inherited from N, and a pair
// missing either half has not recorded the shared basis the comparison
// isolates the advisory against.
var ErrLessonArmPairMissingInheritance = errors.New(
	"a lesson arm pair must record both the inherited edits and the inherited failure output")

// MemoryLessonArm is one attempt -- clean or exposed -- in a §31
// investigation pair: which attempt it was, and the rung it ran at.
type MemoryLessonArm struct {
	AttemptNumber uint64
	Rung          string
}

func (arm MemoryLessonArm) validate(label string) error {
	switch {
	case arm.AttemptNumber == 0:
		return fmt.Errorf("%s attempt number must not be zero", label)
	case strings.TrimSpace(arm.Rung) == "":
		return fmt.Errorf("%s rung must not be empty", label)
	default:
		return nil
	}
}

// RecordMemoryLessonArmPair declares one §31 investigation pair: the clean
// attempt and the exposed attempt it inherits from, both stamped with the
// rung they ran at.
type RecordMemoryLessonArmPair struct {
	EpisodeID domain.EpisodeID
	// GateName is the send-back gate this pair is indexed under (MEM-018,
	// MEM-020): the exposed arm's advisory entered only through this gate's
	// send-back, after it had already failed once, clean.
	GateName string
	// ArtifactRevisionID is the advisory pattern revision the exposed arm's
	// send-back actually carried.
	ArtifactRevisionID domain.MemoryArtifactRevisionID
	Clean              MemoryLessonArm
	Exposed            MemoryLessonArm
	// InheritedEditsDigestSHA256 and InheritedFailureOutputDigestSHA256 are
	// what attempt N+1 carried forward from N -- the shared basis the pair
	// isolates the advisory against. Both required (MEM-021a).
	InheritedEditsDigestSHA256         string
	InheritedFailureOutputDigestSHA256 string
	IdempotencyKey                     string
}

func validSHA256Hex(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// RecordMemoryLessonArmPair writes one §31 investigation pair.
//
// Recorded whatever the void status, including a void one: a run whose
// escalation collided with an advisory admission is exactly the common case
// §31 describes, and a pair this repository silently dropped would be
// indistinguishable from a run nobody ever recorded, which is the opposite
// finding. The void reason is computed here, from the two arms actually
// recorded, rather than accepted as a caller-supplied claim.
func (repositories *Repositories) RecordMemoryLessonArmPair(
	ctx context.Context,
	input RecordMemoryLessonArmPair,
) error {
	switch {
	case input.EpisodeID.IsZero():
		return errors.New("a lesson arm pair must name the episode both arms ran in")
	case strings.TrimSpace(input.GateName) == "":
		return errors.New("a lesson arm pair must name the gate it is indexed under")
	case input.ArtifactRevisionID.IsZero():
		return errors.New("a lesson arm pair must name the advisory revision the exposed arm carried")
	case strings.TrimSpace(input.IdempotencyKey) == "":
		return errors.New("a lesson arm pair must carry an idempotency key")
	}
	if err := input.Clean.validate("the clean arm's"); err != nil {
		return err
	}
	if err := input.Exposed.validate("the exposed arm's"); err != nil {
		return err
	}
	if input.Exposed.AttemptNumber != input.Clean.AttemptNumber+1 {
		return fmt.Errorf(
			"the exposed arm (attempt %d) must be the attempt immediately after the clean arm (attempt %d)",
			input.Exposed.AttemptNumber, input.Clean.AttemptNumber)
	}
	if !validSHA256Hex(input.InheritedEditsDigestSHA256) ||
		!validSHA256Hex(input.InheritedFailureOutputDigestSHA256) {
		return ErrLessonArmPairMissingInheritance
	}

	voidReason := LessonArmPairValid
	if input.Clean.Rung != input.Exposed.Rung {
		voidReason = LessonArmPairVoidRungChanged
	}
	var voidReasonColumn any
	if voidReason != LessonArmPairValid {
		voidReasonColumn = string(voidReason)
	}

	_, micros := repositories.timestamp()
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_lesson_arm_pairs (
			episode_id, gate_name, clean_attempt_number, clean_rung,
			exposed_attempt_number, exposed_rung, artifact_revision_id,
			inherited_edits_digest_sha256, inherited_failure_output_digest_sha256,
			void_reason, recorded_at_unix_micros, idempotency_key
		 ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(episode_id, gate_name, clean_attempt_number) DO NOTHING`,
		input.EpisodeID, input.GateName, input.Clean.AttemptNumber, input.Clean.Rung,
		input.Exposed.AttemptNumber, input.Exposed.Rung, input.ArtifactRevisionID,
		input.InheritedEditsDigestSHA256, input.InheritedFailureOutputDigestSHA256,
		voidReasonColumn, micros, input.IdempotencyKey,
	)
	return classify("record memory lesson arm pair", err)
}

// MemoryLessonArmPair is one recorded §31 investigation pair, read back.
type MemoryLessonArmPair struct {
	EpisodeID                          domain.EpisodeID
	GateName                           string
	ArtifactRevisionID                 domain.MemoryArtifactRevisionID
	Clean                              MemoryLessonArm
	Exposed                            MemoryLessonArm
	InheritedEditsDigestSHA256         string
	InheritedFailureOutputDigestSHA256 string
	VoidReason                         LessonArmPairVoidReason
}

// Void reports whether this pair is excluded from confirming anything.
func (pair MemoryLessonArmPair) Void() bool {
	return pair.VoidReason != LessonArmPairValid
}

// ListMemoryLessonArmPairs reads every pair recorded for one advisory
// revision, oldest first, void and valid alike -- the full, honest record a
// void pair does not disappear from.
func (repositories *Repositories) ListMemoryLessonArmPairs(
	ctx context.Context,
	artifactRevisionID domain.MemoryArtifactRevisionID,
) ([]MemoryLessonArmPair, error) {
	if artifactRevisionID.IsZero() {
		return nil, errors.New("an advisory revision ID must not be empty")
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT episode_id, gate_name, clean_attempt_number, clean_rung,
		        exposed_attempt_number, exposed_rung,
		        inherited_edits_digest_sha256, inherited_failure_output_digest_sha256,
		        void_reason
		 FROM memory_lesson_arm_pairs
		 WHERE artifact_revision_id = ?
		 ORDER BY recorded_at_unix_micros, episode_id, gate_name, clean_attempt_number`,
		artifactRevisionID,
	)
	if err != nil {
		return nil, classify("list memory lesson arm pairs", err)
	}
	defer rows.Close()
	var pairs []MemoryLessonArmPair
	for rows.Next() {
		pair := MemoryLessonArmPair{ArtifactRevisionID: artifactRevisionID}
		var voidReason sql.NullString
		if err := rows.Scan(
			&pair.EpisodeID, &pair.GateName, &pair.Clean.AttemptNumber, &pair.Clean.Rung,
			&pair.Exposed.AttemptNumber, &pair.Exposed.Rung,
			&pair.InheritedEditsDigestSHA256, &pair.InheritedFailureOutputDigestSHA256,
			&voidReason,
		); err != nil {
			return nil, classify("scan memory lesson arm pair", err)
		}
		if voidReason.Valid {
			pair.VoidReason = LessonArmPairVoidReason(voidReason.String)
		}
		pairs = append(pairs, pair)
	}
	return pairs, classify("list memory lesson arm pairs", rows.Err())
}

// CountConfirmingMemoryLessonArmPairs is §31's confirmation site: how many of
// the pairs recorded for this advisory revision actually confirm it.
//
// A void pair is not a weak confirmation, it is not a confirmation at all
// (MEM-021a), so it is excluded by the WHERE clause here rather than counted
// and down-weighted later. This is the count domain.AdvisoryPatternContent's
// CleanExposedPairs is minted from, and an advisory whose only recorded pairs
// are void reads zero here, exactly as an advisory nobody ever measured would.
func (repositories *Repositories) CountConfirmingMemoryLessonArmPairs(
	ctx context.Context,
	artifactRevisionID domain.MemoryArtifactRevisionID,
) (int, error) {
	if artifactRevisionID.IsZero() {
		return 0, errors.New("an advisory revision ID must not be empty")
	}
	var count int
	err := repositories.database.sql.QueryRowContext(
		ctx,
		`SELECT COUNT(*) FROM memory_lesson_arm_pairs
		 WHERE artifact_revision_id = ? AND void_reason IS NULL`,
		artifactRevisionID,
	).Scan(&count)
	if err != nil {
		return 0, classify("count confirming memory lesson arm pairs", err)
	}
	return count, nil
}

// MemoryLessonArmPairsConfirm reports whether at least one valid pair
// confirms this advisory revision. An advisory confirmed only by void pairs
// answers false here, the same as an advisory nobody ever measured.
func (repositories *Repositories) MemoryLessonArmPairsConfirm(
	ctx context.Context,
	artifactRevisionID domain.MemoryArtifactRevisionID,
) (bool, error) {
	count, err := repositories.CountConfirmingMemoryLessonArmPairs(ctx, artifactRevisionID)
	if err != nil {
		return false, err
	}
	return count > 0, nil
}
