package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-145al ("Record patch- and epoch-scoped memory influence"). Generic
// influence recording already exists --
// (*Repositories).RecordEpisodeMemoryInfluence (MEM-004a,
// episode_memory_influence_repository.go), wired by wave-1's PIPE-056 for
// both acceptance and rejection -- but it is scoped only to (episode,
// candidate), never to a repair epoch or the staged candidate a patch
// actually produced. This file adds that scoping as a LINKAGE over the
// existing influence event (migration 000102's
// repair_memory_influence_links, FK'd to episode_memory_influence_events),
// not a second influence-recording path: the action, justification, and
// idempotency key this ticket asks for all still come from
// RecordEpisodeMemoryInfluence unmodified.

// RecordRepairMemoryInfluenceLink is one linkage between an already-recorded
// influence event and the repair epoch, staged candidate, and (optionally)
// finding group it was exercised against.
type RecordRepairMemoryInfluenceLink struct {
	InfluenceEventID    string
	EpochID             domain.RepairEpochID
	StagedCandidateHash domain.ContentHash
	FindingGroupID      *domain.RepairGroupID
	ProvenanceHash      domain.ContentHash
}

// RepairMemoryInfluenceLink is the durable record RecordRepairMemoryInfluenceLink
// returns and RepairMemoryInfluenceLinksForEpoch reads back.
type RepairMemoryInfluenceLink struct {
	InfluenceEventID    string
	EpochID             domain.RepairEpochID
	StagedCandidateHash domain.ContentHash
	FindingGroupID      *domain.RepairGroupID
	ProvenanceHash      domain.ContentHash
	// Promoted is derived at read time from repair_staged_revisions.status
	// for StagedCandidateHash within EpochID -- never stored, because a
	// candidate that was merely 'candidate' when this link was written can
	// later become 'promoted' without this row changing (immutable
	// history), so storing a copy of that fact here would go stale exactly
	// when it mattered most.
	Promoted  bool
	CreatedAt time.Time
}

func (input RecordRepairMemoryInfluenceLink) validate() error {
	if input.InfluenceEventID == "" || input.EpochID.IsZero() || input.StagedCandidateHash.IsZero() || input.ProvenanceHash.IsZero() {
		return errors.New("repair memory influence link requires an influence event, epoch, staged candidate hash, and provenance")
	}
	return nil
}

// RecordRepairMemoryInfluenceLink binds influenceEventID (an ID already
// returned by (*Repositories).RecordEpisodeMemoryInfluence) to the repair
// epoch and staged candidate it was exercised against.
//
// Idempotent by influence_event_id (the table's primary key): recording the
// identical link twice is a no-op that returns the original row; recording
// a DIFFERENT epoch/candidate/group under the same influence event is a
// conflict, exactly the discipline RecordEpisodeMemoryInfluence itself
// already applies to its own idempotency key.
func (repositories *Repositories) RecordRepairMemoryInfluenceLink(
	ctx context.Context, input RecordRepairMemoryInfluenceLink,
) (RepairMemoryInfluenceLink, error) {
	if err := input.validate(); err != nil {
		return RepairMemoryInfluenceLink{}, fmt.Errorf("record repair memory influence link: %w", err)
	}
	now, micros := repositories.timestamp()
	var result RepairMemoryInfluenceLink
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := loadRepairMemoryInfluenceLink(ctx, transaction.sql, input.InfluenceEventID)
		if err != nil {
			return err
		}
		if found {
			if existing.EpochID != input.EpochID || existing.StagedCandidateHash != input.StagedCandidateHash ||
				!equalRepairGroupIDPointer(existing.FindingGroupID, input.FindingGroupID) {
				return typedError(ErrConflict, "record repair memory influence link",
					errors.New("influence event already linked to a different epoch, staged candidate, or finding group"))
			}
			result = existing
			return nil
		}
		var groupArgument any
		if input.FindingGroupID != nil {
			groupArgument = *input.FindingGroupID
		}
		if _, err := transaction.sql.ExecContext(ctx, `INSERT INTO repair_memory_influence_links(
				influence_event_id, epoch_id, staged_candidate_sha256, finding_group_id, provenance_sha256, created_at_unix_micros
			) VALUES (?,?,?,?,?,?)`,
			input.InfluenceEventID, input.EpochID, input.StagedCandidateHash, groupArgument, input.ProvenanceHash, micros,
		); err != nil {
			return repositoryWriteError("record repair memory influence link", err)
		}
		result = RepairMemoryInfluenceLink{
			InfluenceEventID: input.InfluenceEventID, EpochID: input.EpochID, StagedCandidateHash: input.StagedCandidateHash,
			FindingGroupID: input.FindingGroupID, ProvenanceHash: input.ProvenanceHash, CreatedAt: now,
		}
		return nil
	})
	if err != nil {
		return RepairMemoryInfluenceLink{}, err
	}
	return repositories.hydratePromoted(ctx, result)
}

// rowQuerier is the minimal surface loadRepairMemoryInfluenceLink needs,
// satisfied by both *sql.DB (repositories.database.sql) and *sql.Tx
// (transaction.sql), so the same read works inside
// RecordRepairMemoryInfluenceLink's transaction and from a plain read
// elsewhere.
type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func loadRepairMemoryInfluenceLink(ctx context.Context, executor rowQuerier, influenceEventID string) (RepairMemoryInfluenceLink, bool, error) {
	var link RepairMemoryInfluenceLink
	var epochID, stagedHash, provenanceHash string
	var groupID sql.NullString
	var createdMicros int64
	err := executor.QueryRowContext(ctx, `SELECT epoch_id, staged_candidate_sha256, finding_group_id, provenance_sha256, created_at_unix_micros
		FROM repair_memory_influence_links WHERE influence_event_id = ?`, influenceEventID,
	).Scan(&epochID, &stagedHash, &groupID, &provenanceHash, &createdMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return RepairMemoryInfluenceLink{}, false, nil
	}
	if err != nil {
		return RepairMemoryInfluenceLink{}, false, classify("load repair memory influence link", err)
	}
	parsedEpoch, err := domain.ParseRepairEpochID(epochID)
	if err != nil {
		return RepairMemoryInfluenceLink{}, false, fmt.Errorf("load repair memory influence link: %w", err)
	}
	parsedHash, err := domain.ParseContentHash(stagedHash)
	if err != nil {
		return RepairMemoryInfluenceLink{}, false, fmt.Errorf("load repair memory influence link: %w", err)
	}
	parsedProvenance, err := domain.ParseContentHash(provenanceHash)
	if err != nil {
		return RepairMemoryInfluenceLink{}, false, fmt.Errorf("load repair memory influence link: %w", err)
	}
	link = RepairMemoryInfluenceLink{
		InfluenceEventID: influenceEventID, EpochID: parsedEpoch, StagedCandidateHash: parsedHash,
		ProvenanceHash: parsedProvenance, CreatedAt: time.UnixMicro(createdMicros).UTC(),
	}
	if groupID.Valid {
		parsedGroup, err := domain.ParseRepairGroupID(groupID.String)
		if err != nil {
			return RepairMemoryInfluenceLink{}, false, fmt.Errorf("load repair memory influence link: %w", err)
		}
		link.FindingGroupID = &parsedGroup
	}
	return link, true, nil
}

func equalRepairGroupIDPointer(left, right *domain.RepairGroupID) bool {
	if left == nil || right == nil {
		return left == right
	}
	return *left == *right
}

// hydratePromoted fills link.Promoted from repair_staged_revisions.status,
// read fresh every call rather than cached, so a candidate promoted after
// its influence link was written is reported correctly without this row
// ever needing to change.
func (repositories *Repositories) hydratePromoted(ctx context.Context, link RepairMemoryInfluenceLink) (RepairMemoryInfluenceLink, error) {
	var status string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT status FROM repair_staged_revisions
		WHERE epoch_id = ? AND content_sha256 = ? ORDER BY sequence DESC LIMIT 1`,
		link.EpochID, link.StagedCandidateHash,
	).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return link, nil
	}
	if err != nil {
		return RepairMemoryInfluenceLink{}, classify("hydrate repair memory influence promoted status", err)
	}
	link.Promoted = status == "promoted"
	return link, nil
}

// RepairMemoryInfluenceLinksForEpoch lists every influence link recorded
// against one epoch, each with its live-derived Promoted status -- PIPE-145al's
// "promotion attributes only the memories actually exposed to the
// responsible patch context" reads as: filter this list to Promoted==true to
// see exactly that set.
func (repositories *Repositories) RepairMemoryInfluenceLinksForEpoch(
	ctx context.Context, epochID domain.RepairEpochID,
) ([]RepairMemoryInfluenceLink, error) {
	if epochID.IsZero() {
		return nil, errors.New("repair memory influence links: epoch ID is required")
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT influence_event_id FROM repair_memory_influence_links
		WHERE epoch_id = ? ORDER BY created_at_unix_micros ASC, influence_event_id ASC`, epochID)
	if err != nil {
		return nil, classify("list repair memory influence links", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, classify("list repair memory influence links", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list repair memory influence links", err)
	}
	links := make([]RepairMemoryInfluenceLink, 0, len(ids))
	for _, id := range ids {
		link, found, err := loadRepairMemoryInfluenceLink(ctx, repositories.database.sql, id)
		if err != nil {
			return nil, err
		}
		if !found {
			continue
		}
		hydrated, err := repositories.hydratePromoted(ctx, link)
		if err != nil {
			return nil, err
		}
		links = append(links, hydrated)
	}
	return links, nil
}
