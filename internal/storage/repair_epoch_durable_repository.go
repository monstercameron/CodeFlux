package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/planning"
)

type EnsureCanonicalAuthorityBootstrap struct {
	Invariant domain.Invariant
	Must      domain.AuthorityItem
}

type CanonicalAuthorityBootstrap struct {
	Invariant domain.Invariant
	Must      domain.AuthorityItem
}

// EnsureCanonicalAuthorityBootstrap atomically establishes the host-owned
// requirement invariant and committed MUST record. Its durable source key
// makes caller-generated IDs harmless across process restarts.
func (repositories *Repositories) EnsureCanonicalAuthorityBootstrap(ctx context.Context, input EnsureCanonicalAuthorityBootstrap) (CanonicalAuthorityBootstrap, error) {
	invariant, err := domain.NewInvariant(input.Invariant)
	if err != nil {
		return CanonicalAuthorityBootstrap{}, err
	}
	must, err := domain.NewAuthorityItem(input.Must)
	if err != nil {
		return CanonicalAuthorityBootstrap{}, err
	}
	if must.ProjectID != invariant.ProjectID || must.Kind != domain.AuthorityKindMust || must.Status != domain.AuthorityStatusCommitted || must.SourceRevisionHash != invariant.SourceRevisionHash || !must.InvariantID.IsZero() {
		return CanonicalAuthorityBootstrap{}, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	out := CanonicalAuthorityBootstrap{Invariant: invariant, Must: must}
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var invariantID, mustID string
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT invariant_id,authority_item_id FROM repair_canonical_authority_bootstraps WHERE project_id=? AND source_revision_sha256=? AND statement_sha256=?`, invariant.ProjectID, invariant.SourceRevisionHash, invariant.StatementHash).Scan(&invariantID, &mustID)
		if scanErr == nil {
			out.Invariant.ID, _ = domain.ParseInvariantID(invariantID)
			out.Must.ID, _ = domain.ParseAuthorityItemID(mustID)
			return verifyCanonicalAuthorityBootstrap(ctx, tx, out)
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return classify("load canonical authority bootstrap", scanErr)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_invariants(id,project_id,statement_sha256,source_revision_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, invariant.ID, invariant.ProjectID, invariant.StatementHash, invariant.SourceRevisionHash, invariant.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("ensure canonical invariant", err)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_items(id,project_id,invariant_id,kind,source,recorded_by,source_revision_sha256,oracle_sha256,authority_sha256,provenance_sha256,status,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,NULL,?,?,?,?,?,?,?,'committed',?,?)`, must.ID, must.ProjectID, must.Kind, must.Source, must.RecordedBy, must.SourceRevisionHash, nil, must.AuthorityHash, must.ProvenanceHash, micros, micros); err != nil {
			return repositoryWriteError("ensure canonical must", err)
		}
		for ordinal, surface := range must.AffectedSurfaces {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_surfaces(authority_item_id,ordinal,surface) VALUES(?,?,?)`, must.ID, ordinal, surface); err != nil {
				return repositoryWriteError("ensure canonical must surface", err)
			}
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_status_history(authority_item_id,sequence,from_status,to_status,created_at_unix_micros) VALUES(?,1,NULL,'committed',?)`, must.ID, micros); err != nil {
			return repositoryWriteError("ensure canonical must state", err)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_canonical_authority_bootstraps(project_id,source_revision_sha256,statement_sha256,invariant_id,authority_item_id,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?)`, invariant.ProjectID, invariant.SourceRevisionHash, invariant.StatementHash, invariant.ID, must.ID, must.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("ensure canonical authority bootstrap", err)
		}
		return nil
	})
	return out, err
}

func verifyCanonicalAuthorityBootstrap(ctx context.Context, tx *Transaction, want CanonicalAuthorityBootstrap) error {
	var project, statement, source, provenance string
	if err := tx.sql.QueryRowContext(ctx, `SELECT project_id,statement_sha256,source_revision_sha256,provenance_sha256 FROM repair_invariants WHERE id=?`, want.Invariant.ID).Scan(&project, &statement, &source, &provenance); err != nil || project != want.Invariant.ProjectID.String() || statement != want.Invariant.StatementHash.String() || source != want.Invariant.SourceRevisionHash.String() || provenance != want.Invariant.ProvenanceHash.String() {
		return fmt.Errorf("canonical invariant changed replay: %w", ErrConflict)
	}
	var kind, itemSource, recorded, status, authority, itemProvenance string
	if err := tx.sql.QueryRowContext(ctx, `SELECT kind,source,recorded_by,status,authority_sha256,provenance_sha256 FROM repair_authority_items WHERE id=? AND project_id=? AND source_revision_sha256=?`, want.Must.ID, want.Must.ProjectID, want.Must.SourceRevisionHash).Scan(&kind, &itemSource, &recorded, &status, &authority, &itemProvenance); err != nil || kind != string(want.Must.Kind) || itemSource != string(want.Must.Source) || recorded != string(want.Must.RecordedBy) || status != string(want.Must.Status) || authority != want.Must.AuthorityHash.String() || itemProvenance != want.Must.ProvenanceHash.String() {
		return fmt.Errorf("canonical must changed replay: %w", ErrConflict)
	}
	var count int
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_authority_surfaces WHERE authority_item_id=?`, want.Must.ID).Scan(&count)
	if count != len(want.Must.AffectedSurfaces) {
		return fmt.Errorf("canonical must changed surfaces: %w", ErrConflict)
	}
	for ordinal, surface := range want.Must.AffectedSurfaces {
		var stored string
		if err := tx.sql.QueryRowContext(ctx, `SELECT surface FROM repair_authority_surfaces WHERE authority_item_id=? AND ordinal=?`, want.Must.ID, ordinal).Scan(&stored); err != nil || stored != surface {
			return fmt.Errorf("canonical must changed surface: %w", ErrConflict)
		}
	}
	return nil
}

type RecordAuthorityManifest struct {
	Manifest             domain.AuthorityManifest
	AuthorityItemIDs     []domain.AuthorityItemID
	ExpectedHeadRevision uint64
}

// RecordAuthorityManifest stores an immutable snapshot and advances the
// project freshness head by compare-and-swap. Byte-identical delivery is safe.
func (repositories *Repositories) RecordAuthorityManifest(ctx context.Context, input RecordAuthorityManifest) (domain.AuthorityManifest, error) {
	manifest, err := domain.NewAuthorityManifest(input.Manifest)
	if err != nil {
		return domain.AuthorityManifest{}, err
	}
	ids := append([]domain.AuthorityItemID(nil), input.AuthorityItemIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	for i, id := range ids {
		if id.IsZero() || (i > 0 && id == ids[i-1]) {
			return domain.AuthorityManifest{}, fmt.Errorf("record authority manifest: %w", domain.ErrInvalidRepairRecord)
		}
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existingProject, existingMust, existingGood, existingPreference, existingMemory, existingShape, existingOracle, existingHash, existingSource, existingProvenance string
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT project_id,must_sha256,good_sha256,preference_sha256,memory_sha256,shape_sha256,oracle_sha256,authority_sha256,source_revision_sha256,provenance_sha256 FROM repair_authority_manifests WHERE id=?`, manifest.ID).Scan(&existingProject, &existingMust, &existingGood, &existingPreference, &existingMemory, &existingShape, &existingOracle, &existingHash, &existingSource, &existingProvenance)
		if scanErr == nil {
			if existingProject != manifest.ProjectID.String() || existingMust != manifest.MustHash.String() || existingGood != manifest.GoodHash.String() || existingPreference != manifest.PreferenceHash.String() || existingMemory != manifest.MemoryHash.String() || existingShape != manifest.ShapeHash.String() || existingOracle != manifest.OracleHash.String() || existingHash != manifest.AuthorityHash.String() || existingSource != manifest.SourceRevisionHash.String() || existingProvenance != manifest.ProvenanceHash.String() {
				return fmt.Errorf("record authority manifest replay: %w", ErrConflict)
			}
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_authority_manifest_items WHERE manifest_id=?`, manifest.ID).Scan(&count); err != nil || count != len(ids) {
				return fmt.Errorf("record authority manifest replay items: %w", ErrConflict)
			}
			for ordinal, id := range ids {
				var storedID, storedHash string
				if err := tx.sql.QueryRowContext(ctx, `SELECT authority_item_id,authority_sha256 FROM repair_authority_manifest_items WHERE manifest_id=? AND ordinal=?`, manifest.ID, ordinal).Scan(&storedID, &storedHash); err != nil || storedID != id.String() {
					return fmt.Errorf("record authority manifest changed replay item: %w", ErrConflict)
				}
				var currentHash string
				if err := tx.sql.QueryRowContext(ctx, `SELECT authority_sha256 FROM repair_authority_items WHERE id=? AND project_id=?`, id, manifest.ProjectID).Scan(&currentHash); err != nil || storedHash != currentHash {
					return fmt.Errorf("record authority manifest changed replay hash: %w", ErrConflict)
				}
			}
		} else if !errors.Is(scanErr, sql.ErrNoRows) {
			return classify("read authority manifest replay", scanErr)
		} else {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_manifests(id,project_id,must_sha256,good_sha256,preference_sha256,memory_sha256,shape_sha256,oracle_sha256,authority_sha256,source_revision_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, manifest.ID, manifest.ProjectID, manifest.MustHash, manifest.GoodHash, manifest.PreferenceHash, manifest.MemoryHash, manifest.ShapeHash, manifest.OracleHash, manifest.AuthorityHash, manifest.SourceRevisionHash, manifest.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record authority manifest", err)
			}
			for ordinal, id := range ids {
				var itemHash string
				var kind, status string
				if err := tx.sql.QueryRowContext(ctx, `SELECT authority_sha256,kind,status FROM repair_authority_items WHERE id=? AND project_id=?`, id, manifest.ProjectID).Scan(&itemHash, &kind, &status); err != nil {
					return fmt.Errorf("record authority manifest item: %w", ErrConflict)
				}
				if (kind == "must" || kind == "good") && status != "committed" {
					return fmt.Errorf("record authority manifest inactive correctness item: %w", ErrConflict)
				}
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_authority_manifest_items(manifest_id,authority_item_id,authority_sha256,ordinal) VALUES(?,?,?,?)`, manifest.ID, id, itemHash, ordinal); err != nil {
					return repositoryWriteError("record authority manifest item", err)
				}
			}
		}
		if input.ExpectedHeadRevision == 0 {
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_project_authority_heads(project_id,manifest_id,authority_sha256,revision,updated_at_unix_micros) VALUES(?,?,?,1,?) ON CONFLICT(project_id) DO NOTHING`, manifest.ProjectID, manifest.ID, manifest.AuthorityHash, micros)
			if err != nil {
				return repositoryWriteError("create authority head", err)
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				var id, hash string
				if err := tx.sql.QueryRowContext(ctx, `SELECT manifest_id,authority_sha256 FROM repair_project_authority_heads WHERE project_id=?`, manifest.ProjectID).Scan(&id, &hash); err != nil || id != manifest.ID.String() || hash != manifest.AuthorityHash.String() {
					return fmt.Errorf("create authority head: %w", ErrStaleRevision)
				}
			}
		} else {
			result, err := tx.sql.ExecContext(ctx, `UPDATE repair_project_authority_heads SET manifest_id=?,authority_sha256=?,revision=revision+1,updated_at_unix_micros=? WHERE project_id=? AND revision=?`, manifest.ID, manifest.AuthorityHash, micros, manifest.ProjectID, input.ExpectedHeadRevision)
			if err != nil {
				return repositoryWriteError("advance authority head", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("advance authority head: %w", ErrStaleRevision)
			}
		}
		return nil
	})
	return manifest, err
}

type OpenCanonicalRepairEpoch struct {
	OpenRepairEpoch
	Authority domain.EpochAuthoritySnapshot
}

type CurrentAuthorityManifest struct {
	Manifest     domain.AuthorityManifest
	HeadRevision uint64
	Items        []CurrentAuthorityManifestItem
}

type CurrentAuthorityManifestItem struct {
	AuthorityItemID domain.AuthorityItemID
	AuthorityHash   domain.ContentHash
}

func (repositories *Repositories) GetCurrentAuthorityManifest(ctx context.Context, projectID domain.ProjectID) (CurrentAuthorityManifest, error) {
	var result CurrentAuthorityManifest
	var must, good, pref, memory, shape, oracle, authority, source, provenance string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT m.id,m.project_id,m.must_sha256,m.good_sha256,m.preference_sha256,m.memory_sha256,m.shape_sha256,m.oracle_sha256,m.authority_sha256,m.source_revision_sha256,m.provenance_sha256,h.revision FROM repair_project_authority_heads h JOIN repair_authority_manifests m ON m.id=h.manifest_id AND m.project_id=h.project_id WHERE h.project_id=?`, projectID).Scan(&result.Manifest.ID, &result.Manifest.ProjectID, &must, &good, &pref, &memory, &shape, &oracle, &authority, &source, &provenance, &result.HeadRevision)
	if errors.Is(err, sql.ErrNoRows) {
		return CurrentAuthorityManifest{}, fmt.Errorf("get current authority manifest: %w", ErrNotFound)
	}
	if err != nil {
		return CurrentAuthorityManifest{}, classify("get current authority manifest", err)
	}
	result.Manifest.MustHash, _ = domain.ParseContentHash(must)
	result.Manifest.GoodHash, _ = domain.ParseContentHash(good)
	result.Manifest.PreferenceHash, _ = domain.ParseContentHash(pref)
	result.Manifest.MemoryHash, _ = domain.ParseContentHash(memory)
	result.Manifest.ShapeHash, _ = domain.ParseContentHash(shape)
	result.Manifest.OracleHash, _ = domain.ParseContentHash(oracle)
	result.Manifest.AuthorityHash, _ = domain.ParseContentHash(authority)
	result.Manifest.SourceRevisionHash, _ = domain.ParseContentHash(source)
	result.Manifest.ProvenanceHash, _ = domain.ParseContentHash(provenance)
	if _, err := domain.NewAuthorityManifest(result.Manifest); err != nil {
		return CurrentAuthorityManifest{}, fmt.Errorf("get current authority manifest: %w", ErrCorrupt)
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT authority_item_id,authority_sha256 FROM repair_authority_manifest_items WHERE manifest_id=? ORDER BY ordinal`, result.Manifest.ID)
	if err != nil {
		return CurrentAuthorityManifest{}, classify("get current authority manifest items", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, hash string
		if err := rows.Scan(&id, &hash); err != nil {
			return CurrentAuthorityManifest{}, classify("get current authority manifest item", err)
		}
		itemID, idErr := domain.ParseAuthorityItemID(id)
		itemHash, hashErr := domain.ParseContentHash(hash)
		if idErr != nil || hashErr != nil {
			return CurrentAuthorityManifest{}, fmt.Errorf("get current authority manifest item: %w", ErrCorrupt)
		}
		result.Items = append(result.Items, CurrentAuthorityManifestItem{AuthorityItemID: itemID, AuthorityHash: itemHash})
	}
	if err := rows.Err(); err != nil {
		return CurrentAuthorityManifest{}, classify("get current authority manifest items", err)
	}
	return result, nil
}

type CanonicalRepairEpoch struct {
	Epoch           domain.RepairEpoch
	Authority       domain.EpochAuthoritySnapshot
	RootRevisionID  domain.StagedRevisionID
	FinalRevisionID *domain.StagedRevisionID
}

func (repositories *Repositories) LoadCanonicalRepairEpochByFrontier(ctx context.Context, projectID domain.ProjectID, graphID string, revision uint64) (CanonicalRepairEpoch, error) {
	return repositories.loadCanonicalRepairEpoch(ctx, `project_id=? AND graph_id=? AND frontier_revision=?`, projectID, graphID, revision)
}

func (repositories *Repositories) loadCanonicalRepairEpoch(ctx context.Context, predicate string, args ...any) (CanonicalRepairEpoch, error) {
	var result CanonicalRepairEpoch
	var state, manifestID, authority, must, good, pref, memory, shape, oracle string
	var final sql.NullString
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT id,project_id,task_id,run_id,graph_id,frontier_revision,expected_frontier_sha256,initial_candidate_sha256,state,authority_manifest_id,authority_manifest_sha256,must_manifest_sha256,good_manifest_sha256,preference_manifest_sha256,memory_snapshot_sha256,shape_snapshot_sha256,oracle_manifest_sha256,(SELECT id FROM repair_staged_revisions WHERE epoch_id=repair_epochs.id AND revision_kind='root'),final_revision_id FROM repair_epochs WHERE `+predicate+` AND authority_manifest_id IS NOT NULL`, args...).Scan(&result.Epoch.ID, &result.Epoch.ProjectID, &result.Epoch.TaskID, &result.Epoch.RunID, &result.Epoch.GraphID, &result.Epoch.FrontierRevision, &result.Epoch.ExpectedFrontierHash, &result.Epoch.InitialCandidateHash, &state, &manifestID, &authority, &must, &good, &pref, &memory, &shape, &oracle, &result.RootRevisionID, &final)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalRepairEpoch{}, fmt.Errorf("load canonical repair epoch: %w", ErrNotFound)
	}
	if err != nil {
		return CanonicalRepairEpoch{}, classify("load canonical repair epoch", err)
	}
	result.Epoch.State, _ = domain.ParseRepairEpochState(state)
	result.Authority.ManifestID, _ = domain.ParseAuthorityManifestID(manifestID)
	result.Authority.AuthorityHash, _ = domain.ParseContentHash(authority)
	result.Authority.MustHash, _ = domain.ParseContentHash(must)
	result.Authority.GoodHash, _ = domain.ParseContentHash(good)
	result.Authority.PreferenceHash, _ = domain.ParseContentHash(pref)
	result.Authority.MemoryHash, _ = domain.ParseContentHash(memory)
	result.Authority.ShapeHash, _ = domain.ParseContentHash(shape)
	result.Authority.OracleHash, _ = domain.ParseContentHash(oracle)
	if final.Valid {
		id, _ := domain.ParseStagedRevisionID(final.String)
		result.FinalRevisionID = &id
	}
	if _, err := domain.NewRepairEpoch(result.Epoch); err != nil {
		return CanonicalRepairEpoch{}, fmt.Errorf("load canonical repair epoch: %w", ErrCorrupt)
	}
	if _, err := domain.NewEpochAuthoritySnapshot(result.Authority); err != nil {
		return CanonicalRepairEpoch{}, fmt.Errorf("load canonical repair epoch: %w", ErrCorrupt)
	}
	return result, nil
}

func (repositories *Repositories) LoadCanonicalRepairEpochByID(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (CanonicalRepairEpoch, error) {
	return repositories.loadCanonicalRepairEpoch(ctx, `id=? AND project_id=?`, epochID, projectID)
}

func (repositories *Repositories) LoadCurrentCanonicalRepairEpochByGraph(ctx context.Context, projectID domain.ProjectID, graphID string) (CanonicalRepairEpoch, error) {
	if projectID.IsZero() || strings.TrimSpace(graphID) == "" {
		return CanonicalRepairEpoch{}, domain.ErrInvalidRepairRecord
	}
	var storedID sql.NullString
	var count int
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*),min(e.id) FROM repair_epochs e JOIN planning_graphs g ON g.id=e.graph_id JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision WHERE e.project_id=? AND e.graph_id=? AND e.state NOT IN ('promoted','stale-frontier') AND e.frontier_revision=g.current_revision AND e.expected_frontier_sha256=f.graph_sha256`, projectID, graphID).Scan(&count, &storedID)
	if err != nil {
		return CanonicalRepairEpoch{}, classify("load current canonical repair epoch by graph", err)
	}
	if count == 0 {
		return CanonicalRepairEpoch{}, fmt.Errorf("load current canonical repair epoch by graph: %w", ErrNotFound)
	}
	if count != 1 {
		return CanonicalRepairEpoch{}, fmt.Errorf("load current canonical repair epoch by graph: %w", ErrConflict)
	}
	epochID, err := domain.ParseRepairEpochID(storedID.String)
	if err != nil {
		return CanonicalRepairEpoch{}, fmt.Errorf("load current canonical repair epoch by graph: %w", ErrCorrupt)
	}
	return repositories.LoadCanonicalRepairEpochByID(ctx, projectID, epochID)
}

// OpenCanonicalRepairEpoch opens an epoch only against the current authority
// head and records a canonical root revision. Legacy OpenRepairEpoch remains a
// compatibility path for pre-canonical fixtures.
func (repositories *Repositories) OpenCanonicalRepairEpoch(ctx context.Context, input OpenCanonicalRepairEpoch) (domain.RepairEpoch, error) {
	epoch, err := domain.NewRepairEpoch(input.Epoch)
	if err != nil {
		return domain.RepairEpoch{}, err
	}
	snapshot, err := domain.NewEpochAuthoritySnapshot(input.Authority)
	if err != nil {
		return domain.RepairEpoch{}, err
	}
	if epoch.State != domain.RepairEpochStateOpen || epoch.InitialCandidateHash != epoch.ExpectedFrontierHash {
		return domain.RepairEpoch{}, fmt.Errorf("open canonical repair epoch: %w", domain.ErrInvalidRepairRecord)
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var currentID, currentHash string
		if err := tx.sql.QueryRowContext(ctx, `SELECT manifest_id,authority_sha256 FROM repair_project_authority_heads WHERE project_id=?`, epoch.ProjectID).Scan(&currentID, &currentHash); err != nil || currentID != snapshot.ManifestID.String() || currentHash != snapshot.AuthorityHash.String() {
			return fmt.Errorf("open canonical repair epoch: %w", domain.ErrStaleAuthority)
		}
		var existingID, existingProject, existingTask, existingRun, existingExpected, existingCandidate, existingManifest, existingAuthority, existingMust, existingGood, existingPreference, existingMemory, existingShape, existingOracle string
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT id,project_id,task_id,run_id,expected_frontier_sha256,initial_candidate_sha256,coalesce(authority_manifest_id,''),coalesce(authority_manifest_sha256,''),coalesce(must_manifest_sha256,''),coalesce(good_manifest_sha256,''),coalesce(preference_manifest_sha256,''),coalesce(memory_snapshot_sha256,''),coalesce(shape_snapshot_sha256,''),coalesce(oracle_manifest_sha256,'') FROM repair_epochs WHERE graph_id=? AND frontier_revision=?`, epoch.GraphID, epoch.FrontierRevision).Scan(&existingID, &existingProject, &existingTask, &existingRun, &existingExpected, &existingCandidate, &existingManifest, &existingAuthority, &existingMust, &existingGood, &existingPreference, &existingMemory, &existingShape, &existingOracle)
		if scanErr == nil {
			if existingProject != epoch.ProjectID.String() || existingTask != epoch.TaskID.String() || existingRun != epoch.RunID.String() || existingExpected != epoch.ExpectedFrontierHash.String() || existingCandidate != epoch.InitialCandidateHash.String() || existingManifest != snapshot.ManifestID.String() || existingAuthority != snapshot.AuthorityHash.String() || existingMust != snapshot.MustHash.String() || existingGood != snapshot.GoodHash.String() || existingPreference != snapshot.PreferenceHash.String() || existingMemory != snapshot.MemoryHash.String() || existingShape != snapshot.ShapeHash.String() || existingOracle != snapshot.OracleHash.String() {
				return fmt.Errorf("open canonical repair epoch: %w", ErrConflict)
			}
			epoch.ID, _ = domain.ParseRepairEpochID(existingID)
			return nil
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return classify("read canonical epoch replay", scanErr)
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_epochs(id,project_id,task_id,run_id,graph_id,frontier_revision,expected_frontier_sha256,initial_candidate_sha256,authority_manifest_id,authority_manifest_sha256,must_manifest_sha256,good_manifest_sha256,preference_manifest_sha256,memory_snapshot_sha256,shape_snapshot_sha256,oracle_manifest_sha256,state,created_at_unix_micros,updated_at_unix_micros)
			SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,'epoch-open',?,? WHERE EXISTS(SELECT 1 FROM planning_graphs g JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision JOIN tasks t ON t.id=g.task_id JOIN repositories r ON r.id=t.repository_id JOIN runs run ON run.id=? AND run.task_id=t.id WHERE g.id=? AND g.task_id=? AND r.project_id=? AND g.current_revision=? AND g.state='planning' AND t.state='running' AND run.state IN ('starting','running') AND f.graph_sha256=?
			AND EXISTS(SELECT 1 FROM planning_phase_reviews review JOIN planning_phase_review_seals seal ON seal.review_id=review.id JOIN planning_hostile_reviews finding ON finding.phase_review_id=review.id WHERE review.graph_id=g.id AND review.frontier_revision=g.current_revision AND review.status='blocked' AND finding.disposition='confirmed' AND finding.blocks_successors=1 AND NOT EXISTS(SELECT 1 FROM planning_hostile_review_resolutions resolution WHERE resolution.review_id=finding.id))
			AND NOT EXISTS(SELECT 1 FROM planning_phase_turns live WHERE live.graph_id=g.id AND live.predecessor_revision=g.current_revision AND live.state IN ('dispatched','responded')))`, epoch.ID, epoch.ProjectID, epoch.TaskID, epoch.RunID, epoch.GraphID, epoch.FrontierRevision, epoch.ExpectedFrontierHash, epoch.InitialCandidateHash, snapshot.ManifestID, snapshot.AuthorityHash, snapshot.MustHash, snapshot.GoodHash, snapshot.PreferenceHash, snapshot.MemoryHash, snapshot.ShapeHash, snapshot.OracleHash, micros, micros, epoch.RunID, epoch.GraphID, epoch.TaskID, epoch.ProjectID, epoch.FrontierRevision, epoch.ExpectedFrontierHash)
		if err != nil {
			return repositoryWriteError("open canonical repair epoch", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("open canonical repair epoch: %w", ErrStaleRevision)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_epoch_state_history(epoch_id,sequence,from_state,to_state,reason_sha256,created_at_unix_micros) VALUES(?,1,NULL,'epoch-open',?,?)`, epoch.ID, input.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record canonical epoch opening", err)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,epoch_root_sha256,parent_revision_id,revision_kind,origin_group_id,origin_attempt_id,canonical_final,patch_proposal_id,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,1,?,?,?,NULL,'root',NULL,NULL,0,NULL,'candidate',?,?)`, input.InitialStagedRevisionID, epoch.ID, epoch.ExpectedFrontierHash, epoch.ExpectedFrontierHash, epoch.ExpectedFrontierHash, input.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record canonical root revision", err)
		}
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'candidate',NULL,?,?)`, input.InitialStagedRevisionID, input.ProvenanceHash, micros)
		return repositoryWriteError("record canonical root status", err)
	})
	if err != nil {
		return domain.RepairEpoch{}, err
	}
	return repositories.GetRepairEpoch(ctx, epoch.ProjectID, epoch.ID)
}

type SurfaceDependency struct {
	PredecessorID, SuccessorID domain.CanonicalSurfaceID
	Relation                   domain.RepairDependencyRelation
	EvidenceHash               domain.ContentHash
}

type CanonicalFinding struct {
	SourcePhaseReviewID, SourceReviewerFindingID string
	Finding                                      domain.Finding
	SurfaceIDs                                   []domain.CanonicalSurfaceID
}

// RecordOrLoadCanonicalFindings binds reviewer-local finding identities to
// durable host identities. Redelivery with fresh random FindingIDs converges
// on the original rows; every evidence byte and canonical host surface must
// still match.
func (repositories *Repositories) RecordOrLoadCanonicalFindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, inputs []CanonicalFinding) ([]CanonicalFinding, error) {
	if projectID.IsZero() || epochID.IsZero() || len(inputs) == 0 {
		return nil, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	result := make([]CanonicalFinding, 0, len(inputs))
	err := repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		seen := map[string]struct{}{}
		for _, raw := range inputs {
			if strings.TrimSpace(raw.SourcePhaseReviewID) == "" || strings.TrimSpace(raw.SourceReviewerFindingID) == "" || len(raw.SurfaceIDs) == 0 {
				return domain.ErrInvalidRepairRecord
			}
			key := raw.SourcePhaseReviewID + "\x00" + raw.SourceReviewerFindingID
			if _, ok := seen[key]; ok {
				return domain.ErrInvalidRepairRecord
			}
			seen[key] = struct{}{}
			raw.Finding.EpochID = epochID
			raw.Finding.AffectedSurfaces = make([]string, len(raw.SurfaceIDs))
			for i, id := range raw.SurfaceIDs {
				raw.Finding.AffectedSurfaces[i] = id.String()
			}
			finding, err := domain.NewFinding(raw.Finding)
			if err != nil {
				return err
			}
			var durableID string
			scanErr := tx.sql.QueryRowContext(ctx, `SELECT id FROM repair_findings WHERE epoch_id=? AND source_phase_review_id=? AND source_reviewer_finding_id=?`, epochID, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID).Scan(&durableID)
			if scanErr == nil {
				storedID, _ := domain.ParseFindingID(durableID)
				finding.ID = storedID
				finding.AffectedSurfaces = nil
				replayErr := verifyCanonicalFindingReplay(ctx, tx, projectID, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID, finding, raw.SurfaceIDs)
				if errors.Is(replayErr, errCanonicalFindingRoutingDiverged) {
					stored, loadErr := loadCanonicalFindingSurfaceIDs(ctx, tx, finding.ID)
					if loadErr != nil {
						return loadErr
					}
					raw.SurfaceIDs = stored
					replayErr = nil
				}
				if replayErr != nil {
					return replayErr
				}
				result = append(result, CanonicalFinding{SourcePhaseReviewID: raw.SourcePhaseReviewID, SourceReviewerFindingID: raw.SourceReviewerFindingID, Finding: finding, SurfaceIDs: append([]domain.CanonicalSurfaceID(nil), raw.SurfaceIDs...)})
				continue
			}
			if !errors.Is(scanErr, sql.ErrNoRows) {
				return classify("load canonical finding", scanErr)
			}
			finding.AffectedSurfaces = nil
			var epochCount int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epochs WHERE id=? AND project_id=?`, epochID, projectID).Scan(&epochCount)
			if epochCount != 1 {
				return fmt.Errorf("record canonical finding epoch: %w", ErrConflict)
			}
			if finding.Disposition == domain.FindingDispositionResolved || finding.Disposition == domain.FindingDispositionStagedClosed || finding.Disposition == domain.FindingDispositionCommittedClosed {
				return domain.ErrInvalidRepairRecord
			}
			var reproducer, recurrence, duplicate any
			if finding.ReproducerHash != nil {
				reproducer = finding.ReproducerHash.String()
			}
			if finding.RecurrenceOf != nil {
				recurrence = finding.RecurrenceOf.String()
			}
			if finding.DuplicateOf != nil {
				duplicate = finding.DuplicateOf.String()
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_findings(id,epoch_id,invariant_id,observed_sha256,expected_sha256,counterexample_sha256,reproducer_sha256,regression_oracle_sha256,provenance_sha256,recurrence_of_id,duplicate_of_id,source_phase_review_id,source_reviewer_finding_id,confidence_millionths,disposition,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, finding.ID, epochID, finding.InvariantID, finding.ObservedHash, finding.ExpectedHash, finding.CounterexampleHash, reproducer, finding.RegressionOracleHash, finding.ProvenanceHash, recurrence, duplicate, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID, finding.ConfidenceMillionths, finding.Disposition, micros); err != nil {
				return repositoryWriteError("record canonical finding", err)
			}
			for _, id := range finding.AuthorityIDs {
				res, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_authority(finding_id,authority_item_id) SELECT ?,id FROM repair_authority_items WHERE id=? AND project_id=?`, finding.ID, id, projectID)
				if err != nil {
					return repositoryWriteError("record canonical finding authority", err)
				}
				if n, _ := res.RowsAffected(); n != 1 {
					return fmt.Errorf("record canonical finding authority: %w", ErrConflict)
				}
			}
			for ordinal, id := range raw.SurfaceIDs {
				if id.IsZero() {
					return domain.ErrInvalidRepairRecord
				}
				res, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_canonical_finding_surfaces(finding_id,ordinal,surface_id) SELECT ?,?,id FROM repair_canonical_surfaces WHERE id=? AND project_id=?`, finding.ID, ordinal, id, projectID)
				if err != nil {
					return repositoryWriteError("record canonical finding surface", err)
				}
				if n, _ := res.RowsAffected(); n != 1 {
					return fmt.Errorf("record canonical finding surface: %w", ErrConflict)
				}
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,?,?,?)`, finding.ID, finding.Disposition, finding.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record canonical finding disposition", err)
			}
			result = append(result, CanonicalFinding{SourcePhaseReviewID: raw.SourcePhaseReviewID, SourceReviewerFindingID: raw.SourceReviewerFindingID, Finding: finding, SurfaceIDs: append([]domain.CanonicalSurfaceID(nil), raw.SurfaceIDs...)})
		}
		return nil
	})
	return result, err
}

func verifyCanonicalFindingReplay(ctx context.Context, tx *Transaction, projectID domain.ProjectID, sourceReview, sourceFinding string, want domain.Finding, surfaces []domain.CanonicalSurfaceID) error {
	var epoch, invariant, observed, expected, counterexample, regression, provenance, disposition, storedReview, storedFinding string
	var reproducer, recurrence, duplicate sql.NullString
	var confidence uint32
	if err := tx.sql.QueryRowContext(ctx, `SELECT f.epoch_id,f.invariant_id,f.observed_sha256,f.expected_sha256,f.counterexample_sha256,f.reproducer_sha256,f.regression_oracle_sha256,f.provenance_sha256,f.recurrence_of_id,f.duplicate_of_id,f.confidence_millionths,f.disposition,f.source_phase_review_id,f.source_reviewer_finding_id FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id WHERE f.id=? AND e.project_id=?`, want.ID, projectID).Scan(&epoch, &invariant, &observed, &expected, &counterexample, &reproducer, &regression, &provenance, &recurrence, &duplicate, &confidence, &disposition, &storedReview, &storedFinding); err != nil {
		return fmt.Errorf("load canonical finding replay: %w", ErrConflict)
	}
	if epoch != want.EpochID.String() || invariant != want.InvariantID.String() || observed != want.ObservedHash.String() || expected != want.ExpectedHash.String() || counterexample != want.CounterexampleHash.String() || regression != want.RegressionOracleHash.String() || provenance != want.ProvenanceHash.String() || confidence != want.ConfidenceMillionths || disposition != string(want.Disposition) || storedReview != sourceReview || storedFinding != sourceFinding || nullableHash(reproducer) != pointerHash(want.ReproducerHash) || nullableHash(recurrence) != pointerFinding(want.RecurrenceOf) || nullableHash(duplicate) != pointerFinding(want.DuplicateOf) {
		return fmt.Errorf("canonical finding changed replay: %w", ErrConflict)
	}
	var count int
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_finding_authority WHERE finding_id=?`, want.ID).Scan(&count)
	if count != len(want.AuthorityIDs) {
		return fmt.Errorf("canonical finding changed authority: %w", ErrConflict)
	}
	for _, id := range want.AuthorityIDs {
		var matched int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_finding_authority WHERE finding_id=? AND authority_item_id=?`, want.ID, id).Scan(&matched)
		if matched != 1 {
			return fmt.Errorf("canonical finding changed authority: %w", ErrConflict)
		}
	}
	// Surface ROUTING is re-derived from the live frontier on every replan,
	// and a mid-epoch replan legitimately sees a moved frontier (rung 100
	// r19b: missing-required-library-interfaces recorded 10 write surfaces at
	// its first batch and re-derived 7 after interface repairs landed). The
	// stored binding is what the epoch's groups were scheduled against, so it
	// wins: the identity fields above stay strict, and the divergence is
	// surfaced as errCanonicalFindingRoutingDiverged for the caller to adopt
	// the stored routing rather than refuse the batch.
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_canonical_finding_surfaces WHERE finding_id=?`, want.ID).Scan(&count)
	if count != len(surfaces) {
		return errCanonicalFindingRoutingDiverged
	}
	for ordinal, id := range surfaces {
		var stored string
		if err := tx.sql.QueryRowContext(ctx, `SELECT surface_id FROM repair_canonical_finding_surfaces WHERE finding_id=? AND ordinal=?`, want.ID, ordinal).Scan(&stored); err != nil || stored != id.String() {
			return errCanonicalFindingRoutingDiverged
		}
	}
	return nil
}

// errCanonicalFindingRoutingDiverged marks a replayed canonical finding whose
// identity matched while its re-derived surface routing did not.
var errCanonicalFindingRoutingDiverged = errors.New("canonical finding surface routing diverged")

func nullableHash(v sql.NullString) string {
	if v.Valid {
		return v.String
	}
	return ""
}
func pointerHash(v *domain.ContentHash) string {
	if v != nil {
		return v.String()
	}
	return ""
}
func pointerFinding(v *domain.FindingID) string {
	if v != nil {
		return v.String()
	}
	return ""
}

func (repositories *Repositories) ListCanonicalFindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]CanonicalFinding, error) {
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT f.id,f.invariant_id,f.observed_sha256,f.expected_sha256,f.counterexample_sha256,f.reproducer_sha256,f.regression_oracle_sha256,f.provenance_sha256,f.recurrence_of_id,f.duplicate_of_id,f.confidence_millionths,f.disposition,f.source_phase_review_id,f.source_reviewer_finding_id FROM repair_findings f JOIN repair_epochs e ON e.id=f.epoch_id WHERE f.epoch_id=? AND e.project_id=? AND f.source_phase_review_id IS NOT NULL ORDER BY f.source_phase_review_id,f.source_reviewer_finding_id`, epochID, projectID)
	if err != nil {
		return nil, classify("list canonical findings", err)
	}
	var out []CanonicalFinding
	for rows.Next() {
		var value CanonicalFinding
		var reproducer, recurrence, duplicate sql.NullString
		var disposition string
		if err := rows.Scan(&value.Finding.ID, &value.Finding.InvariantID, &value.Finding.ObservedHash, &value.Finding.ExpectedHash, &value.Finding.CounterexampleHash, &reproducer, &value.Finding.RegressionOracleHash, &value.Finding.ProvenanceHash, &recurrence, &duplicate, &value.Finding.ConfidenceMillionths, &disposition, &value.SourcePhaseReviewID, &value.SourceReviewerFindingID); err != nil {
			return nil, err
		}
		value.Finding.EpochID = epochID
		value.Finding.Disposition, _ = domain.ParseFindingDisposition(disposition)
		if reproducer.Valid {
			h, _ := domain.ParseContentHash(reproducer.String)
			value.Finding.ReproducerHash = &h
		}
		if recurrence.Valid {
			id, _ := domain.ParseFindingID(recurrence.String)
			value.Finding.RecurrenceOf = &id
		}
		if duplicate.Valid {
			id, _ := domain.ParseFindingID(duplicate.String)
			value.Finding.DuplicateOf = &id
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// PIPE-148g. Two set-valued reads instead of two per finding. An epoch with
	// 300 canonical findings issued 601 queries; it now issues three regardless
	// of size.
	authorityByFinding, err := repositories.canonicalFindingAuthority(ctx, epochID, projectID)
	if err != nil {
		return nil, err
	}
	surfacesByFinding, err := repositories.canonicalFindingSurfaces(ctx, epochID, projectID)
	if err != nil {
		return nil, err
	}
	for index := range out {
		value := &out[index]
		value.Finding.AuthorityIDs = authorityByFinding[value.Finding.ID]
		value.SurfaceIDs = surfacesByFinding[value.Finding.ID]
	}
	return out, nil
}

// maximumCanonicalFindingRelationRows bounds one set-valued relation read.
//
// A single unbounded query is still an unbounded read -- once rather than per
// row -- so the bound is explicit, and exceeding it is an error rather than a
// truncation: a finding silently missing an authority or a surface would look
// narrower in scope than it is, which is the direction that admits a repair it
// should refuse.
const maximumCanonicalFindingRelationRows = 200_000

// canonicalFindingAuthority reads every finding-to-authority binding for one
// epoch in a single query, grouped by finding.
func (repositories *Repositories) canonicalFindingAuthority(
	ctx context.Context,
	epochID domain.RepairEpochID,
	projectID domain.ProjectID,
) (map[domain.FindingID][]domain.AuthorityItemID, error) {
	grouped := map[domain.FindingID][]domain.AuthorityItemID{}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT a.finding_id, a.authority_item_id
		   FROM repair_finding_authority AS a
		   JOIN repair_findings AS f ON f.id = a.finding_id
		   JOIN repair_epochs AS e ON e.id = f.epoch_id
		  WHERE f.epoch_id = ? AND e.project_id = ?
		  ORDER BY a.finding_id, a.authority_item_id
		  LIMIT ?`, epochID, projectID, maximumCanonicalFindingRelationRows+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var findingID domain.FindingID
		var authorityID domain.AuthorityItemID
		if err := rows.Scan(&findingID, &authorityID); err != nil {
			return nil, err
		}
		total++
		if total > maximumCanonicalFindingRelationRows {
			return nil, fmt.Errorf(
				"finding authority bindings exceed the %d-row read bound and are refused "+
					"rather than truncated", maximumCanonicalFindingRelationRows)
		}
		grouped[findingID] = append(grouped[findingID], authorityID)
	}
	return grouped, rows.Err()
}

// canonicalFindingSurfaces reads every finding-to-surface binding for one epoch
// in a single query, grouped by finding and kept in ordinal order.
func (repositories *Repositories) canonicalFindingSurfaces(
	ctx context.Context,
	epochID domain.RepairEpochID,
	projectID domain.ProjectID,
) (map[domain.FindingID][]domain.CanonicalSurfaceID, error) {
	grouped := map[domain.FindingID][]domain.CanonicalSurfaceID{}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT s.finding_id, s.surface_id
		   FROM repair_canonical_finding_surfaces AS s
		   JOIN repair_findings AS f ON f.id = s.finding_id
		   JOIN repair_epochs AS e ON e.id = f.epoch_id
		  WHERE f.epoch_id = ? AND e.project_id = ?
		  ORDER BY s.finding_id, s.ordinal
		  LIMIT ?`, epochID, projectID, maximumCanonicalFindingRelationRows+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var findingID domain.FindingID
		var surfaceID domain.CanonicalSurfaceID
		if err := rows.Scan(&findingID, &surfaceID); err != nil {
			return nil, err
		}
		total++
		if total > maximumCanonicalFindingRelationRows {
			return nil, fmt.Errorf(
				"finding surface bindings exceed the %d-row read bound and are refused "+
					"rather than truncated", maximumCanonicalFindingRelationRows)
		}
		grouped[findingID] = append(grouped[findingID], surfaceID)
	}
	return grouped, rows.Err()
}

func (repositories *Repositories) RecordCanonicalSurfaces(ctx context.Context, surfaces []domain.CanonicalSurface, dependencies []SurfaceDependency) error {
	if len(surfaces) == 0 {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		for _, raw := range surfaces {
			value, err := domain.NewCanonicalSurface(raw)
			if err != nil {
				return err
			}
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_canonical_surfaces(id,project_id,kind,revision,canonical_name_sha256,content_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, value.ID, value.ProjectID, value.Kind, value.Revision, value.CanonicalNameHash, value.ContentHash, value.ProvenanceHash, micros)
			if err != nil {
				return repositoryWriteError("record canonical surface", err)
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				var hash, provenance string
				if err := tx.sql.QueryRowContext(ctx, `SELECT content_sha256,provenance_sha256 FROM repair_canonical_surfaces WHERE id=? AND project_id=? AND kind=? AND revision=? AND canonical_name_sha256=?`, value.ID, value.ProjectID, value.Kind, value.Revision, value.CanonicalNameHash).Scan(&hash, &provenance); err != nil || hash != value.ContentHash.String() || provenance != value.ProvenanceHash.String() {
					return fmt.Errorf("record canonical surface replay: %w", ErrConflict)
				}
			}
		}
		for _, edge := range dependencies {
			if edge.PredecessorID.IsZero() || edge.SuccessorID.IsZero() || edge.PredecessorID == edge.SuccessorID || !edge.Relation.IsValid() || edge.EvidenceHash.IsZero() {
				return domain.ErrInvalidRepairRecord
			}
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_surface_dependencies(predecessor_surface_id,successor_surface_id,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?) ON CONFLICT(predecessor_surface_id,successor_surface_id) DO NOTHING`, edge.PredecessorID, edge.SuccessorID, edge.Relation, edge.EvidenceHash, micros)
			if err != nil {
				return repositoryWriteError("record surface dependency", err)
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				var relation, evidence string
				if err := tx.sql.QueryRowContext(ctx, `SELECT relation,evidence_sha256 FROM repair_surface_dependencies WHERE predecessor_surface_id=? AND successor_surface_id=?`, edge.PredecessorID, edge.SuccessorID).Scan(&relation, &evidence); err != nil || relation != string(edge.Relation) || evidence != edge.EvidenceHash.String() {
					return fmt.Errorf("record surface dependency changed replay: %w", ErrConflict)
				}
			}
		}
		return nil
	})
}

// EnsureCanonicalSurfaces assigns durable IDs by the host canonical surface
// identity, not by caller-generated IDs, and remaps dependency endpoints.
func (repositories *Repositories) EnsureCanonicalSurfaces(ctx context.Context, surfaces []domain.CanonicalSurface, dependencies []SurfaceDependency) ([]domain.CanonicalSurface, error) {
	if len(surfaces) == 0 {
		return nil, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	out := make([]domain.CanonicalSurface, len(surfaces))
	err := repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		idMap := map[domain.CanonicalSurfaceID]domain.CanonicalSurfaceID{}
		for i, raw := range surfaces {
			value, err := domain.NewCanonicalSurface(raw)
			if err != nil {
				return err
			}
			var existingID, content, provenance string
			scanErr := tx.sql.QueryRowContext(ctx, `SELECT id,content_sha256,provenance_sha256 FROM repair_canonical_surfaces WHERE project_id=? AND kind=? AND revision=? AND canonical_name_sha256=?`, value.ProjectID, value.Kind, value.Revision, value.CanonicalNameHash).Scan(&existingID, &content, &provenance)
			if scanErr == nil {
				if content != value.ContentHash.String() || provenance != value.ProvenanceHash.String() {
					return fmt.Errorf("ensure canonical surface changed replay: %w", ErrConflict)
				}
				actual, _ := domain.ParseCanonicalSurfaceID(existingID)
				idMap[value.ID] = actual
				value.ID = actual
				out[i] = value
				continue
			}
			if !errors.Is(scanErr, sql.ErrNoRows) {
				return classify("load canonical surface", scanErr)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_canonical_surfaces(id,project_id,kind,revision,canonical_name_sha256,content_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?)`, value.ID, value.ProjectID, value.Kind, value.Revision, value.CanonicalNameHash, value.ContentHash, value.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("ensure canonical surface", err)
			}
			idMap[value.ID] = value.ID
			out[i] = value
		}
		for _, edge := range dependencies {
			pre, okPre := idMap[edge.PredecessorID]
			successor, okSuccessor := idMap[edge.SuccessorID]
			if !okPre || !okSuccessor || pre == successor || !edge.Relation.IsValid() || edge.EvidenceHash.IsZero() {
				return domain.ErrInvalidRepairRecord
			}
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_surface_dependencies(predecessor_surface_id,successor_surface_id,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?) ON CONFLICT(predecessor_surface_id,successor_surface_id) DO NOTHING`, pre, successor, edge.Relation, edge.EvidenceHash, micros)
			if err != nil {
				return repositoryWriteError("ensure surface dependency", err)
			}
			if changed, _ := result.RowsAffected(); changed == 0 {
				var relation, evidence string
				if err := tx.sql.QueryRowContext(ctx, `SELECT relation,evidence_sha256 FROM repair_surface_dependencies WHERE predecessor_surface_id=? AND successor_surface_id=?`, pre, successor).Scan(&relation, &evidence); err != nil || relation != string(edge.Relation) || evidence != edge.EvidenceHash.String() {
					return fmt.Errorf("ensure surface dependency changed replay: %w", ErrConflict)
				}
			}
		}
		return nil
	})
	return out, err
}

type RepairGroupSurface struct {
	SurfaceID domain.CanonicalSurfaceID
	Access    domain.SurfaceAccess
}
type CompileRepairGroup struct {
	Group          domain.RepairGroup
	BaseRevisionID domain.StagedRevisionID
	FindingIDs     []domain.FindingID
	Surfaces       []RepairGroupSurface
}
type RepairGroupDependency struct {
	PredecessorID, SuccessorID domain.RepairGroupID
	Strength                   domain.DependencyStrength
	Relation                   domain.RepairDependencyRelation
	EvidenceHash               domain.ContentHash
}

func (repositories *Repositories) ListRepairGroupDependencies(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]RepairGroupDependency, error) {
	if projectID.IsZero() || epochID.IsZero() {
		return nil, domain.ErrInvalidRepairRecord
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT d.predecessor_group_id,d.successor_group_id,d.strength,d.relation,d.evidence_sha256
		FROM repair_group_dependencies d JOIN repair_groups predecessor ON predecessor.id=d.predecessor_group_id
		JOIN repair_groups successor ON successor.id=d.successor_group_id JOIN repair_epochs epoch ON epoch.id=predecessor.epoch_id
		WHERE predecessor.epoch_id=? AND successor.epoch_id=predecessor.epoch_id AND epoch.project_id=?
		ORDER BY d.predecessor_group_id,d.successor_group_id`, epochID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []RepairGroupDependency{}
	for rows.Next() {
		var value RepairGroupDependency
		var strength, relation, evidence string
		if err := rows.Scan(&value.PredecessorID, &value.SuccessorID, &strength, &relation, &evidence); err != nil {
			return nil, err
		}
		value.Strength = domain.DependencyStrength(strength)
		value.Relation = domain.RepairDependencyRelation(relation)
		value.EvidenceHash, err = domain.ParseContentHash(evidence)
		if err != nil || !value.Strength.IsValid() || !value.Relation.IsValid() {
			return nil, fmt.Errorf("list repair group dependencies: %w", ErrCorrupt)
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

// EnsureRepairGroupDependencies appends missing topology to an unpromoted
// epoch. It exists for recovery of batches written by the earlier sequential
// scheduler, which serialized dispatch in memory but failed to persist the
// corresponding lineage edge. Existing edges are immutable and must replay
// exactly; cross-batch, cross-epoch, completed-successor, and cyclic additions
// fail closed.
func (repositories *Repositories) EnsureRepairGroupDependencies(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, dependencies []RepairGroupDependency) error {
	if projectID.IsZero() || epochID.IsZero() || len(dependencies) == 0 {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		for _, edge := range dependencies {
			if edge.PredecessorID.IsZero() || edge.SuccessorID.IsZero() || edge.PredecessorID == edge.SuccessorID || !edge.Strength.IsValid() || !edge.Relation.IsValid() || edge.EvidenceHash.IsZero() {
				return domain.ErrInvalidRepairRecord
			}
			var strength, relation, evidence string
			err := tx.sql.QueryRowContext(ctx, `SELECT strength,relation,evidence_sha256 FROM repair_group_dependencies WHERE predecessor_group_id=? AND successor_group_id=?`, edge.PredecessorID, edge.SuccessorID).Scan(&strength, &relation, &evidence)
			if err == nil {
				if strength != string(edge.Strength) || relation != string(edge.Relation) || evidence != edge.EvidenceHash.String() {
					return fmt.Errorf("ensure repair group dependency changed replay: %w", ErrConflict)
				}
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			var scoped, reversePath int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups p JOIN repair_groups s ON s.id=? JOIN repair_epochs e ON e.id=p.epoch_id JOIN repair_batch_groups bp ON bp.group_id=p.id JOIN repair_batch_groups bs ON bs.group_id=s.id AND bs.batch_id=bp.batch_id WHERE p.id=? AND p.epoch_id=? AND s.epoch_id=p.epoch_id AND e.project_id=? AND e.state<>'promoted' AND s.state<>'complete'`, edge.SuccessorID, edge.PredecessorID, epochID, projectID).Scan(&scoped); err != nil || scoped != 1 {
				return fmt.Errorf("ensure repair group dependency scope: %w", ErrConflict)
			}
			if err := tx.sql.QueryRowContext(ctx, `WITH RECURSIVE reachable(id) AS (SELECT successor_group_id FROM repair_group_dependencies WHERE predecessor_group_id=? UNION SELECT d.successor_group_id FROM repair_group_dependencies d JOIN reachable r ON d.predecessor_group_id=r.id) SELECT count(*) FROM reachable WHERE id=?`, edge.SuccessorID, edge.PredecessorID).Scan(&reversePath); err != nil || reversePath != 0 {
				return fmt.Errorf("ensure repair group dependency cycle: %w", ErrConflict)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, edge.PredecessorID, edge.SuccessorID, edge.Strength, edge.Relation, edge.EvidenceHash, micros); err != nil {
				return repositoryWriteError("ensure repair group dependency", err)
			}
		}
		return nil
	})
}

type AppendRepairBatch struct {
	ID                            string
	ProjectID                     domain.ProjectID
	EpochID                       domain.RepairEpochID
	SourceReviewID                string
	StableKeyHash, ProvenanceHash domain.ContentHash
	BaseRevisionID                domain.StagedRevisionID
	BaseCandidateHash             domain.ContentHash
	Findings                      []CanonicalFinding
	Groups                        []CompileRepairGroup
	Dependencies                  []RepairGroupDependency
	Context                       *RepairBatchContext
}

type RepairBatchFindingContext struct {
	FindingID                                                                           domain.FindingID
	SourceReviewerFindingID                                                             string
	ArtifactSpanHash, InvariantHash, CounterexampleHash, RegressionHash                 domain.ContentHash
	ArtifactSpanRedacted, InvariantRedacted, CounterexampleRedacted, RegressionRedacted string
}

type RepairBatchContext struct {
	Phase, ReportRedacted string
	ReportHash            domain.ContentHash
	Findings              []RepairBatchFindingContext
}

type LoadedOpenRepairBatchContext struct {
	BatchID, SourceReviewID, Phase, ReportRedacted string
	ReportHash                                     domain.ContentHash
	BaseRevisionID                                 domain.StagedRevisionID
	BaseHash                                       domain.ContentHash
	BaseGraphRedactedJSON                          string
	Findings                                       []RepairBatchFindingContext
	SurfaceIDs                                     map[domain.FindingID][]domain.CanonicalSurfaceID
}

type CanonicalRepairWork struct {
	Context          LoadedOpenRepairBatchContext
	Group            CompiledRepairGroup
	CurrentAttemptID *domain.RepairAttemptID
	LiveTurnIDs      []string
	NextAttempt      uint64
	RequiresReplan   bool
}

// CanonicalRepairResume is the graph-scoped restart aggregate. NextWork is
// nil once the immutable batches are complete, while the latest closed batch
// context remains available to integration, review, and promotion stages.
type CanonicalRepairResume struct {
	Epoch              CanonicalRepairEpoch
	LatestBatchContext LoadedOpenRepairBatchContext
	NextWork           *CanonicalRepairWork
	AllGroupsComplete  bool
}

type LoadedRepairBatch struct {
	ID             string
	SourceReviewID string
	StableKeyHash  domain.ContentHash
	BaseRevisionID domain.StagedRevisionID
	BaseHash       domain.ContentHash
	ProvenanceHash domain.ContentHash
	Findings       []CanonicalFinding
	Groups         []CompiledRepairGroup
}

// AppendOrLoadRepairBatch appends one immutable review batch without
// rewriting prior complete groups. Finding identities converge first by their
// reviewer source key; group identities converge within the immutable batch by
// stable key. The ownership and epoch reopen checks are committed together.
func (repositories *Repositories) AppendOrLoadRepairBatch(ctx context.Context, input AppendRepairBatch) (LoadedRepairBatch, error) {
	if strings.TrimSpace(input.ID) == "" || input.ProjectID.IsZero() || input.EpochID.IsZero() || strings.TrimSpace(input.SourceReviewID) == "" || input.StableKeyHash.IsZero() || input.ProvenanceHash.IsZero() || input.BaseRevisionID.IsZero() || input.BaseCandidateHash.IsZero() || len(input.Findings) == 0 || len(input.Groups) == 0 {
		return LoadedRepairBatch{}, fmt.Errorf("batch identity or empty findings/groups (findings=%d groups=%d): %w", len(input.Findings), len(input.Groups), domain.ErrInvalidRepairRecord)
	}
	for _, finding := range input.Findings {
		if finding.SourcePhaseReviewID != input.SourceReviewID {
			return LoadedRepairBatch{}, fmt.Errorf("finding %q review binding: %w", finding.SourceReviewerFindingID, domain.ErrInvalidRepairRecord)
		}
	}
	if input.Context != nil {
		if strings.TrimSpace(input.Context.Phase) == "" || input.Context.ReportRedacted == "" || planningBodySHA(input.Context.ReportRedacted) != input.Context.ReportHash.String() || len(input.Context.Findings) != len(input.Findings) {
			return LoadedRepairBatch{}, fmt.Errorf("batch context shape (context=%d findings=%d): %w", len(input.Context.Findings), len(input.Findings), domain.ErrInvalidRepairRecord)
		}
		for _, finding := range input.Context.Findings {
			if finding.FindingID.IsZero() || finding.ArtifactSpanRedacted == "" || finding.InvariantRedacted == "" || finding.CounterexampleRedacted == "" || finding.RegressionRedacted == "" || planningBodySHA(finding.ArtifactSpanRedacted) != finding.ArtifactSpanHash.String() || planningBodySHA(finding.InvariantRedacted) != finding.InvariantHash.String() || planningBodySHA(finding.CounterexampleRedacted) != finding.CounterexampleHash.String() || planningBodySHA(finding.RegressionRedacted) != finding.RegressionHash.String() {
				return LoadedRepairBatch{}, fmt.Errorf("batch context finding evidence: %w", domain.ErrInvalidRepairRecord)
			}
		}
	}
	var storedFindings []CanonicalFinding
	var canonicalGroups []CompileRepairGroup
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var err error
		storedFindings, err = recordOrLoadCanonicalFindingsTx(ctx, tx, input.ProjectID, input.EpochID, input.Findings, micros)
		if err != nil {
			return err
		}
		findingIDs := make(map[domain.FindingID]domain.FindingID, len(input.Findings))
		sourceFindingIDs := make(map[domain.FindingID]string, len(input.Findings))
		for i := range input.Findings {
			findingIDs[input.Findings[i].Finding.ID] = storedFindings[i].Finding.ID
			sourceFindingIDs[input.Findings[i].Finding.ID] = input.Findings[i].SourceReviewerFindingID
		}
		var canonicalContext *RepairBatchContext
		if input.Context != nil {
			value := *input.Context
			value.Findings = append([]RepairBatchFindingContext(nil), input.Context.Findings...)
			for i := range value.Findings {
				originalID := value.Findings[i].FindingID
				stored, ok := findingIDs[value.Findings[i].FindingID]
				if !ok {
					return fmt.Errorf("append repair batch context foreign finding: %w", ErrConflict)
				}
				value.Findings[i].FindingID = stored
				value.Findings[i].SourceReviewerFindingID = sourceFindingIDs[originalID]
			}
			canonicalContext = &value
		}
		canonicalGroups = make([]CompileRepairGroup, len(input.Groups))
		for i, group := range input.Groups {
			canonicalGroups[i] = group
			canonicalGroups[i].FindingIDs = append([]domain.FindingID(nil), group.FindingIDs...)
			canonicalGroups[i].Group.EpochID = input.EpochID
			canonicalGroups[i].Group.BaseCandidateHash = input.BaseCandidateHash
			canonicalGroups[i].BaseRevisionID = input.BaseRevisionID
			for j, id := range group.FindingIDs {
				stored, ok := findingIDs[id]
				if !ok {
					return fmt.Errorf("append repair batch foreign finding: %w", ErrConflict)
				}
				canonicalGroups[i].FindingIDs[j] = stored
			}
		}
		var storedID, stable, baseRevision, baseHash, provenance string
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT id,stable_key_sha256,base_revision_id,base_candidate_sha256,provenance_sha256 FROM repair_batches WHERE epoch_id=? AND source_review_id=?`, input.EpochID, input.SourceReviewID).Scan(&storedID, &stable, &baseRevision, &baseHash, &provenance)
		if scanErr == nil {
			if stable != input.StableKeyHash.String() || baseRevision != input.BaseRevisionID.String() || baseHash != input.BaseCandidateHash.String() || provenance != input.ProvenanceHash.String() {
				return fmt.Errorf("append repair batch changed replay: %w", ErrConflict)
			}
			input.ID = storedID
			return verifyRepairBatchReplay(ctx, tx, input, canonicalGroups, storedFindings)
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		var epochState, candidate string
		if err := tx.sql.QueryRowContext(ctx, `SELECT e.state,s.content_sha256 FROM repair_epochs e JOIN repair_staged_revisions s ON s.id=? AND s.epoch_id=e.id WHERE e.id=? AND e.project_id=?`, input.BaseRevisionID, input.EpochID, input.ProjectID).Scan(&epochState, &candidate); err != nil || candidate != input.BaseCandidateHash.String() || (epochState != "epoch-open" && epochState != "reviewing" && epochState != "patching") {
			return fmt.Errorf("append repair batch base or epoch: %w", ErrConflict)
		}
		var sourceReview int
		if err := tx.sql.QueryRowContext(ctx, `SELECT
			(CASE WHEN EXISTS(SELECT 1 FROM repair_epoch_reviews r WHERE r.id=? AND r.epoch_id=? AND r.status='blocked' AND r.sealed=1) THEN 1 ELSE 0 END)+
			(CASE WHEN EXISTS(SELECT 1 FROM planning_phase_reviews r JOIN repair_epochs e ON e.graph_id=r.graph_id AND e.frontier_revision=r.frontier_revision WHERE r.id=? AND e.id=? AND r.status='blocked') THEN 1 ELSE 0 END)`, input.SourceReviewID, input.EpochID, input.SourceReviewID, input.EpochID).Scan(&sourceReview); err != nil || sourceReview != 1 {
			return fmt.Errorf("append repair batch source review: %w", ErrConflict)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_batches(id,epoch_id,source_review_id,stable_key_sha256,base_revision_id,base_candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?)`, input.ID, input.EpochID, input.SourceReviewID, input.StableKeyHash, input.BaseRevisionID, input.BaseCandidateHash, input.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("append repair batch", err)
		}
		for ordinal, finding := range storedFindings {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_batch_findings(batch_id,finding_id,ordinal) VALUES(?,?,?)`, input.ID, finding.Finding.ID, ordinal); err != nil {
				return repositoryWriteError("append repair batch finding", err)
			}
		}
		if canonicalContext != nil {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_batch_contexts(batch_id,phase,report_sha256,report_redacted,created_at_unix_micros) VALUES(?,?,?,?,?)`, input.ID, canonicalContext.Phase, canonicalContext.ReportHash, canonicalContext.ReportRedacted, micros); err != nil {
				return repositoryWriteError("append repair batch context", err)
			}
			for ordinal, finding := range canonicalContext.Findings {
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_batch_finding_contexts(batch_id,finding_id,ordinal,artifact_span_sha256,artifact_span_redacted,invariant_sha256,invariant_redacted,counterexample_sha256,counterexample_redacted,regression_sha256,regression_redacted) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, input.ID, finding.FindingID, ordinal, finding.ArtifactSpanHash, finding.ArtifactSpanRedacted, finding.InvariantHash, finding.InvariantRedacted, finding.CounterexampleHash, finding.CounterexampleRedacted, finding.RegressionHash, finding.RegressionRedacted); err != nil {
					return repositoryWriteError("append repair batch finding context", err)
				}
			}
		}
		idMap := map[domain.RepairGroupID]domain.RepairGroupID{}
		for ordinal, groupInput := range canonicalGroups {
			group, err := domain.NewRepairGroup(groupInput.Group)
			if err != nil || group.State != domain.RepairGroupPending || len(groupInput.FindingIDs) == 0 {
				return domain.ErrInvalidRepairRecord
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,current_attempt_id,revision,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'pending',NULL,1,?,?)`, group.ID, input.EpochID, group.StableKeyHash, input.BaseCandidateHash, group.ScheduledReadHash, group.ScheduledWriteHash, group.ForbiddenWriteHash, group.PatchBudgetHash, group.ProvenanceHash, micros, micros); err != nil {
				return repositoryWriteError("append repair batch group", err)
			}
			idMap[groupInput.Group.ID] = group.ID
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_batch_groups(batch_id,group_id,ordinal) VALUES(?,?,?)`, input.ID, group.ID, ordinal); err != nil {
				return repositoryWriteError("append repair batch group link", err)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'pending',?,?)`, group.ID, group.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("append repair batch group history", err)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_base_revisions(group_id,sequence,base_revision_id,candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,1,?,?,?,?)`, group.ID, input.BaseRevisionID, input.BaseCandidateHash, group.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("append repair batch group base", err)
			}
			for _, findingID := range groupInput.FindingIDs {
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_findings(group_id,epoch_id,finding_id,created_at_unix_micros) VALUES(?,?,?,?)`, group.ID, input.EpochID, findingID, micros); err != nil {
					return repositoryWriteError("append repair batch finding ownership", err)
				}
			}
			for _, surface := range groupInput.Surfaces {
				if surface.SurfaceID.IsZero() || !surface.Access.IsValid() {
					return domain.ErrInvalidRepairRecord
				}
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_surfaces(group_id,surface_id,access,created_at_unix_micros) VALUES(?,?,?,?)`, group.ID, surface.SurfaceID, surface.Access, micros); err != nil {
					return repositoryWriteError("append repair batch group surface", err)
				}
			}
		}
		for _, edge := range input.Dependencies {
			pre := edge.PredecessorID
			if mapped, ok := idMap[pre]; ok {
				pre = mapped
			}
			successor, ok := idMap[edge.SuccessorID]
			if !ok || !edge.Strength.IsValid() || !edge.Relation.IsValid() || edge.EvidenceHash.IsZero() {
				return domain.ErrInvalidRepairRecord
			}
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) SELECT ?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM repair_groups p WHERE p.id=? AND p.epoch_id=?)`, pre, successor, edge.Strength, edge.Relation, edge.EvidenceHash, micros, pre, input.EpochID)
			if err != nil {
				return repositoryWriteError("append repair batch dependency", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("append repair batch dependency scope: %w", ErrConflict)
			}
		}
		var open, owned int
		if err := tx.sql.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM repair_findings f WHERE f.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='open'),
			(SELECT count(*) FROM repair_group_findings gf JOIN repair_findings f ON f.id=gf.finding_id WHERE gf.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='open')`, input.EpochID, input.EpochID).Scan(&open, &owned); err != nil || open != owned {
			return fmt.Errorf("append repair batch incomplete ownership: %w", ErrConflict)
		}
		if epochState == "reviewing" {
			result, err := tx.sql.ExecContext(ctx, `UPDATE repair_epochs SET state='patching',updated_at_unix_micros=? WHERE id=? AND state='reviewing'`, micros, input.EpochID)
			if err != nil {
				return repositoryWriteError("reopen repair epoch batch", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("reopen repair epoch batch: %w", ErrStaleRevision)
			}
			var sequence int
			_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_epoch_state_history WHERE epoch_id=?`, input.EpochID).Scan(&sequence)
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_epoch_state_history(epoch_id,sequence,from_state,to_state,reason_sha256,created_at_unix_micros) VALUES(?,?,'reviewing','patching',?,?)`, input.EpochID, sequence, input.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record repair batch reopen", err)
			}
		}
		return nil
	})
	if err != nil {
		return LoadedRepairBatch{}, err
	}
	return repositories.loadRepairBatch(ctx, input.ProjectID, input.EpochID, input.SourceReviewID, storedFindings)
}

func recordOrLoadCanonicalFindingsTx(ctx context.Context, tx *Transaction, projectID domain.ProjectID, epochID domain.RepairEpochID, inputs []CanonicalFinding, micros int64) ([]CanonicalFinding, error) {
	result := make([]CanonicalFinding, 0, len(inputs))
	seen := map[string]struct{}{}
	for _, raw := range inputs {
		if strings.TrimSpace(raw.SourcePhaseReviewID) == "" || strings.TrimSpace(raw.SourceReviewerFindingID) == "" || len(raw.SurfaceIDs) == 0 {
			return nil, domain.ErrInvalidRepairRecord
		}
		key := raw.SourcePhaseReviewID + "\x00" + raw.SourceReviewerFindingID
		if _, ok := seen[key]; ok {
			return nil, domain.ErrInvalidRepairRecord
		}
		seen[key] = struct{}{}
		raw.Finding.EpochID = epochID
		raw.Finding.AffectedSurfaces = make([]string, len(raw.SurfaceIDs))
		for i, id := range raw.SurfaceIDs {
			raw.Finding.AffectedSurfaces[i] = id.String()
		}
		finding, err := domain.NewFinding(raw.Finding)
		if err != nil {
			return nil, err
		}
		var durableID string
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT id FROM repair_findings WHERE epoch_id=? AND source_phase_review_id=? AND source_reviewer_finding_id=?`, epochID, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID).Scan(&durableID)
		if scanErr == nil {
			storedID, _ := domain.ParseFindingID(durableID)
			finding.ID = storedID
			finding.AffectedSurfaces = nil
			replayErr := verifyCanonicalFindingReplay(ctx, tx, projectID, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID, finding, raw.SurfaceIDs)
			if errors.Is(replayErr, errCanonicalFindingRoutingDiverged) {
				stored, loadErr := loadCanonicalFindingSurfaceIDs(ctx, tx, finding.ID)
				if loadErr != nil {
					return nil, loadErr
				}
				raw.SurfaceIDs = stored
				replayErr = nil
			}
			if replayErr != nil {
				return nil, replayErr
			}
			result = append(result, CanonicalFinding{SourcePhaseReviewID: raw.SourcePhaseReviewID, SourceReviewerFindingID: raw.SourceReviewerFindingID, Finding: finding, SurfaceIDs: append([]domain.CanonicalSurfaceID(nil), raw.SurfaceIDs...)})
			continue
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return nil, classify("load canonical batch finding", scanErr)
		}
		finding.AffectedSurfaces = nil
		if finding.Disposition == domain.FindingDispositionResolved || finding.Disposition == domain.FindingDispositionStagedClosed || finding.Disposition == domain.FindingDispositionCommittedClosed {
			return nil, domain.ErrInvalidRepairRecord
		}
		var reproducer, recurrence, duplicate any
		if finding.ReproducerHash != nil {
			reproducer = finding.ReproducerHash.String()
		}
		if finding.RecurrenceOf != nil {
			recurrence = finding.RecurrenceOf.String()
		}
		if finding.DuplicateOf != nil {
			duplicate = finding.DuplicateOf.String()
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_findings(id,epoch_id,invariant_id,observed_sha256,expected_sha256,counterexample_sha256,reproducer_sha256,regression_oracle_sha256,provenance_sha256,recurrence_of_id,duplicate_of_id,source_phase_review_id,source_reviewer_finding_id,confidence_millionths,disposition,created_at_unix_micros) SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs WHERE id=? AND project_id=?)`, finding.ID, epochID, finding.InvariantID, finding.ObservedHash, finding.ExpectedHash, finding.CounterexampleHash, reproducer, finding.RegressionOracleHash, finding.ProvenanceHash, recurrence, duplicate, raw.SourcePhaseReviewID, raw.SourceReviewerFindingID, finding.ConfidenceMillionths, finding.Disposition, micros, epochID, projectID); err != nil {
			return nil, repositoryWriteError("record canonical batch finding", err)
		}
		for _, id := range finding.AuthorityIDs {
			res, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_authority(finding_id,authority_item_id) SELECT ?,id FROM repair_authority_items WHERE id=? AND project_id=?`, finding.ID, id, projectID)
			if err != nil {
				return nil, repositoryWriteError("record canonical batch finding authority", err)
			}
			if changed, _ := res.RowsAffected(); changed != 1 {
				return nil, fmt.Errorf("record canonical batch finding authority: %w", ErrConflict)
			}
		}
		for ordinal, id := range raw.SurfaceIDs {
			res, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_canonical_finding_surfaces(finding_id,ordinal,surface_id) SELECT ?,?,id FROM repair_canonical_surfaces WHERE id=? AND project_id=?`, finding.ID, ordinal, id, projectID)
			if err != nil {
				return nil, repositoryWriteError("record canonical batch finding surface", err)
			}
			if changed, _ := res.RowsAffected(); changed != 1 {
				return nil, fmt.Errorf("record canonical batch finding surface: %w", ErrConflict)
			}
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,?,?,?)`, finding.ID, finding.Disposition, finding.ProvenanceHash, micros); err != nil {
			return nil, repositoryWriteError("record canonical batch finding disposition", err)
		}
		result = append(result, CanonicalFinding{SourcePhaseReviewID: raw.SourcePhaseReviewID, SourceReviewerFindingID: raw.SourceReviewerFindingID, Finding: finding, SurfaceIDs: append([]domain.CanonicalSurfaceID(nil), raw.SurfaceIDs...)})
	}
	return result, nil
}

func verifyRepairBatchReplay(ctx context.Context, tx *Transaction, input AppendRepairBatch, groups []CompileRepairGroup, findings []CanonicalFinding) error {
	var findingCount, groupCount int
	if err := tx.sql.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM repair_batch_findings WHERE batch_id=?),(SELECT count(*) FROM repair_batch_groups WHERE batch_id=?)`, input.ID, input.ID).Scan(&findingCount, &groupCount); err != nil || findingCount != len(findings) || groupCount != len(groups) {
		return fmt.Errorf("append repair batch changed cardinality: %w", ErrConflict)
	}
	for ordinal, finding := range findings {
		var stored string
		if err := tx.sql.QueryRowContext(ctx, `SELECT finding_id FROM repair_batch_findings WHERE batch_id=? AND ordinal=?`, input.ID, ordinal).Scan(&stored); err != nil || stored != finding.Finding.ID.String() {
			return fmt.Errorf("append repair batch changed finding order: %w", ErrConflict)
		}
	}
	var contextCount int
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_batch_contexts WHERE batch_id=?`, input.ID).Scan(&contextCount)
	if (input.Context == nil && contextCount != 0) || (input.Context != nil && contextCount != 1) {
		return fmt.Errorf("append repair batch changed context presence: %w", ErrConflict)
	}
	if input.Context != nil {
		var phase, reportHash, report string
		if err := tx.sql.QueryRowContext(ctx, `SELECT phase,report_sha256,report_redacted FROM repair_batch_contexts WHERE batch_id=?`, input.ID).Scan(&phase, &reportHash, &report); err != nil || phase != input.Context.Phase || reportHash != input.Context.ReportHash.String() || report != input.Context.ReportRedacted {
			return fmt.Errorf("append repair batch changed report context: %w", ErrConflict)
		}
		for ordinal, finding := range input.Context.Findings {
			var storedFinding, artifactHash, artifact, invariantHash, invariant, counterexampleHash, counterexample, regressionHash, regression string
			if err := tx.sql.QueryRowContext(ctx, `SELECT finding_id,artifact_span_sha256,artifact_span_redacted,invariant_sha256,invariant_redacted,counterexample_sha256,counterexample_redacted,regression_sha256,regression_redacted FROM repair_batch_finding_contexts WHERE batch_id=? AND ordinal=?`, input.ID, ordinal).Scan(&storedFinding, &artifactHash, &artifact, &invariantHash, &invariant, &counterexampleHash, &counterexample, &regressionHash, &regression); err != nil || storedFinding != findings[ordinal].Finding.ID.String() || artifactHash != finding.ArtifactSpanHash.String() || artifact != finding.ArtifactSpanRedacted || invariantHash != finding.InvariantHash.String() || invariant != finding.InvariantRedacted || counterexampleHash != finding.CounterexampleHash.String() || counterexample != finding.CounterexampleRedacted || regressionHash != finding.RegressionHash.String() || regression != finding.RegressionRedacted {
				return fmt.Errorf("append repair batch changed finding context: %w", ErrConflict)
			}
		}
	}
	actualGroups := map[domain.RepairGroupID]domain.RepairGroupID{}
	for ordinal, group := range groups {
		var storedID string
		// A group's IDENTITY is its stable key (review + finding set) at the
		// batch's base candidate. Its scheduling hashes (reads, writes,
		// forbidden set, budget, provenance) are DERIVED from the live
		// frontier and legitimately differ when a replay's derivation ran
		// after repairs moved that frontier (rung 100 r19b). The stored
		// scheduling wins — it is what leases and attempts were issued
		// against; only an identity mismatch refuses.
		if err := tx.sql.QueryRowContext(ctx, `SELECT bg.group_id FROM repair_batch_groups bg JOIN repair_groups g ON g.id=bg.group_id WHERE bg.batch_id=? AND bg.ordinal=? AND g.stable_key_sha256=? AND g.base_candidate_sha256=?`, input.ID, ordinal, group.Group.StableKeyHash, input.BaseCandidateHash).Scan(&storedID); err != nil {
			return fmt.Errorf("append repair batch changed group: %w", ErrConflict)
		}
		var links int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_findings WHERE group_id=?`, storedID).Scan(&links)
		if links != len(group.FindingIDs) {
			return fmt.Errorf("append repair batch changed group findings: %w", ErrConflict)
		}
		actualID, _ := domain.ParseRepairGroupID(storedID)
		actualGroups[group.Group.ID] = actualID
		for _, findingID := range group.FindingIDs {
			var matched int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_findings WHERE group_id=? AND finding_id=?`, storedID, findingID).Scan(&matched)
			if matched != 1 {
				return fmt.Errorf("append repair batch changed group finding: %w", ErrConflict)
			}
		}
		var surfaces int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_surfaces WHERE group_id=?`, storedID).Scan(&surfaces)
		if surfaces != len(group.Surfaces) {
			return fmt.Errorf("append repair batch changed group surfaces: %w", ErrConflict)
		}
		for _, surface := range group.Surfaces {
			var matched int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_surfaces WHERE group_id=? AND surface_id=? AND access=?`, storedID, surface.SurfaceID, surface.Access).Scan(&matched)
			if matched != 1 {
				return fmt.Errorf("append repair batch changed group surface: %w", ErrConflict)
			}
		}
	}
	var dependencyCount int
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_dependencies d JOIN repair_batch_groups bg ON bg.group_id=d.successor_group_id WHERE bg.batch_id=?`, input.ID).Scan(&dependencyCount)
	if dependencyCount != len(input.Dependencies) {
		return fmt.Errorf("append repair batch changed dependencies: %w", ErrConflict)
	}
	for _, edge := range input.Dependencies {
		pre := edge.PredecessorID
		if mapped, ok := actualGroups[pre]; ok {
			pre = mapped
		}
		successor, ok := actualGroups[edge.SuccessorID]
		if !ok {
			return fmt.Errorf("append repair batch changed dependency successor: %w", ErrConflict)
		}
		var strength, relation, evidence string
		legacySequentialEvidence := planningBodySHA("planning-sequential-recovery\x00" + input.ID + "\x00" + pre.String() + "\x00" + successor.String())
		if err := tx.sql.QueryRowContext(ctx, `SELECT strength,relation,evidence_sha256 FROM repair_group_dependencies WHERE predecessor_group_id=? AND successor_group_id=?`, pre, successor).Scan(&strength, &relation, &evidence); err != nil || strength != string(edge.Strength) || relation != string(edge.Relation) || (evidence != edge.EvidenceHash.String() && evidence != legacySequentialEvidence) {
			return fmt.Errorf("append repair batch changed dependency: %w", ErrConflict)
		}
	}
	return nil
}

func (repositories *Repositories) loadRepairBatch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, sourceReviewID string, findings []CanonicalFinding) (LoadedRepairBatch, error) {
	var out LoadedRepairBatch
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT b.id,b.source_review_id,b.stable_key_sha256,b.base_revision_id,b.base_candidate_sha256,b.provenance_sha256 FROM repair_batches b JOIN repair_epochs e ON e.id=b.epoch_id WHERE b.epoch_id=? AND b.source_review_id=? AND e.project_id=?`, epochID, sourceReviewID, projectID).Scan(&out.ID, &out.SourceReviewID, &out.StableKeyHash, &out.BaseRevisionID, &out.BaseHash, &out.ProvenanceHash); err != nil {
		return LoadedRepairBatch{}, classify("load repair batch", err)
	}
	out.Findings = findings
	all, err := repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return LoadedRepairBatch{}, err
	}
	for _, group := range all {
		var owned int
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_batch_groups WHERE batch_id=? AND group_id=?`, out.ID, group.Group.ID).Scan(&owned); err != nil {
			return LoadedRepairBatch{}, err
		}
		if owned == 1 {
			out.Groups = append(out.Groups, group)
		}
	}
	return out, nil
}

func (repositories *Repositories) ListRepairBatches(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]LoadedRepairBatch, error) {
	if projectID.IsZero() || epochID.IsZero() {
		return nil, domain.ErrInvalidRepairRecord
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT b.id,b.source_review_id,b.stable_key_sha256,b.base_revision_id,b.base_candidate_sha256,b.provenance_sha256 FROM repair_batches b JOIN repair_epochs e ON e.id=b.epoch_id WHERE b.epoch_id=? AND e.project_id=? ORDER BY b.created_at_unix_micros,b.id`, epochID, projectID)
	if err != nil {
		return nil, classify("list repair batches", err)
	}
	var batches []LoadedRepairBatch
	for rows.Next() {
		var batch LoadedRepairBatch
		if err := rows.Scan(&batch.ID, &batch.SourceReviewID, &batch.StableKeyHash, &batch.BaseRevisionID, &batch.BaseHash, &batch.ProvenanceHash); err != nil {
			rows.Close()
			return nil, err
		}
		batches = append(batches, batch)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	findings, err := repositories.ListCanonicalFindings(ctx, projectID, epochID)
	if err != nil {
		return nil, err
	}
	groups, err := repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return nil, err
	}
	for i := range batches {
		for _, finding := range findings {
			if finding.SourcePhaseReviewID == batches[i].SourceReviewID {
				batches[i].Findings = append(batches[i].Findings, finding)
			}
		}
		groupByID := make(map[domain.RepairGroupID]CompiledRepairGroup, len(groups))
		for _, group := range groups {
			groupByID[group.Group.ID] = group
		}
		groupRows, err := repositories.database.sql.QueryContext(ctx, `SELECT group_id FROM repair_batch_groups WHERE batch_id=? ORDER BY ordinal`, batches[i].ID)
		if err != nil {
			return nil, err
		}
		var orderedGroupIDs []domain.RepairGroupID
		for groupRows.Next() {
			var groupID domain.RepairGroupID
			if err := groupRows.Scan(&groupID); err != nil {
				groupRows.Close()
				return nil, err
			}
			orderedGroupIDs = append(orderedGroupIDs, groupID)
		}
		if err := groupRows.Err(); err != nil {
			groupRows.Close()
			return nil, err
		}
		groupRows.Close()
		for _, groupID := range orderedGroupIDs {
			group, ok := groupByID[groupID]
			if !ok {
				return nil, fmt.Errorf("list repair batch missing group %s: %w", groupID, ErrCorrupt)
			}
			batches[i].Groups = append(batches[i].Groups, group)
		}
	}
	return batches, nil
}

func (repositories *Repositories) LoadLatestOpenRepairBatchContext(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (LoadedOpenRepairBatchContext, error) {
	return repositories.loadLatestRepairBatchContext(ctx, projectID, epochID, true)
}

func (repositories *Repositories) LoadLatestRepairBatchContext(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (LoadedOpenRepairBatchContext, error) {
	return repositories.loadLatestRepairBatchContext(ctx, projectID, epochID, false)
}

func (repositories *Repositories) loadLatestRepairBatchContext(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, requireOpen bool) (LoadedOpenRepairBatchContext, error) {
	if projectID.IsZero() || epochID.IsZero() {
		return LoadedOpenRepairBatchContext{}, domain.ErrInvalidRepairRecord
	}
	var out LoadedOpenRepairBatchContext
	var baseKind string
	query := `SELECT b.id,b.source_review_id,c.phase,c.report_sha256,c.report_redacted,b.base_revision_id,b.base_candidate_sha256,s.revision_kind
		FROM repair_batches b JOIN repair_batch_contexts c ON c.batch_id=b.id JOIN repair_epochs e ON e.id=b.epoch_id JOIN repair_staged_revisions s ON s.id=b.base_revision_id
		WHERE b.epoch_id=? AND e.project_id=?`
	if requireOpen {
		query += ` AND EXISTS(SELECT 1 FROM repair_batch_findings bf JOIN repair_finding_dispositions d ON d.finding_id=bf.finding_id WHERE bf.batch_id=b.id AND d.sequence=(SELECT max(sequence) FROM repair_finding_dispositions latest WHERE latest.finding_id=bf.finding_id) AND d.to_disposition='open')`
	}
	query += ` ORDER BY b.created_at_unix_micros DESC,b.id DESC LIMIT 1`
	err := repositories.database.sql.QueryRowContext(ctx, query, epochID, projectID).Scan(&out.BatchID, &out.SourceReviewID, &out.Phase, &out.ReportHash, &out.ReportRedacted, &out.BaseRevisionID, &out.BaseHash, &baseKind)
	if errors.Is(err, sql.ErrNoRows) {
		return LoadedOpenRepairBatchContext{}, fmt.Errorf("load latest open repair batch context: %w", ErrNotFound)
	}
	if err != nil {
		return LoadedOpenRepairBatchContext{}, classify("load latest open repair batch context", err)
	}
	if baseKind == "root" {
		err = repositories.database.sql.QueryRowContext(ctx, `SELECT f.graph_redacted_json FROM repair_epochs e JOIN planning_frontier_revisions f ON f.graph_id=e.graph_id AND f.revision=e.frontier_revision WHERE e.id=? AND e.project_id=? AND f.graph_sha256=?`, epochID, projectID, out.BaseHash).Scan(&out.BaseGraphRedactedJSON)
	} else {
		err = repositories.database.sql.QueryRowContext(ctx, `SELECT graph_redacted_json FROM repair_planning_candidate_payloads WHERE staged_revision_id=? AND content_sha256=?`, out.BaseRevisionID, out.BaseHash).Scan(&out.BaseGraphRedactedJSON)
	}
	if err != nil || planningBodySHA(out.BaseGraphRedactedJSON) != out.BaseHash.String() {
		return LoadedOpenRepairBatchContext{}, fmt.Errorf("load open repair batch base payload: %w", ErrCorrupt)
	}
	out.SurfaceIDs = map[domain.FindingID][]domain.CanonicalSurfaceID{}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT c.finding_id,f.source_reviewer_finding_id,c.artifact_span_sha256,c.artifact_span_redacted,c.invariant_sha256,c.invariant_redacted,c.counterexample_sha256,c.counterexample_redacted,c.regression_sha256,c.regression_redacted FROM repair_batch_finding_contexts c JOIN repair_findings f ON f.id=c.finding_id WHERE c.batch_id=? ORDER BY c.ordinal`, out.BatchID)
	if err != nil {
		return LoadedOpenRepairBatchContext{}, err
	}
	for rows.Next() {
		var finding RepairBatchFindingContext
		if err := rows.Scan(&finding.FindingID, &finding.SourceReviewerFindingID, &finding.ArtifactSpanHash, &finding.ArtifactSpanRedacted, &finding.InvariantHash, &finding.InvariantRedacted, &finding.CounterexampleHash, &finding.CounterexampleRedacted, &finding.RegressionHash, &finding.RegressionRedacted); err != nil {
			rows.Close()
			return LoadedOpenRepairBatchContext{}, err
		}
		out.Findings = append(out.Findings, finding)
	}
	rows.Close()
	for _, finding := range out.Findings {
		surfaceRows, err := repositories.database.sql.QueryContext(ctx, `SELECT surface_id FROM repair_canonical_finding_surfaces WHERE finding_id=? ORDER BY ordinal`, finding.FindingID)
		if err != nil {
			return LoadedOpenRepairBatchContext{}, err
		}
		for surfaceRows.Next() {
			var id domain.CanonicalSurfaceID
			if err := surfaceRows.Scan(&id); err != nil {
				surfaceRows.Close()
				return LoadedOpenRepairBatchContext{}, err
			}
			out.SurfaceIDs[finding.FindingID] = append(out.SurfaceIDs[finding.FindingID], id)
		}
		surfaceRows.Close()
	}
	return out, nil
}

// LoadNextCanonicalRepairWork reconstructs the next durable group from the
// latest open review batch. Completed groups and turns owned by consumed or
// failed attempts are deliberately excluded from redispatch authority.
func (repositories *Repositories) LoadNextCanonicalRepairWork(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (CanonicalRepairWork, error) {
	contextValue, err := repositories.LoadLatestRepairBatchContext(ctx, projectID, epochID)
	if err != nil {
		return CanonicalRepairWork{}, err
	}
	var groupID domain.RepairGroupID
	var currentAttempt sql.NullString
	err = repositories.database.sql.QueryRowContext(ctx, `SELECT g.id,g.current_attempt_id FROM repair_batch_groups bg JOIN repair_groups g ON g.id=bg.group_id
		WHERE bg.batch_id=? AND g.state IN ('pending','ready','running','patched','validating','retryable-failed','needs-replan')
		AND NOT EXISTS(SELECT 1 FROM repair_group_dependencies d JOIN repair_groups predecessor ON predecessor.id=d.predecessor_group_id WHERE d.successor_group_id=g.id AND predecessor.state<>'complete')
		ORDER BY CASE g.state
			WHEN 'running' THEN 0 WHEN 'patched' THEN 0 WHEN 'validating' THEN 0
			WHEN 'ready' THEN 1 WHEN 'retryable-failed' THEN 1 WHEN 'needs-replan' THEN 1
			ELSE 2 END,
			bg.ordinal,g.id LIMIT 1`, contextValue.BatchID).Scan(&groupID, &currentAttempt)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalRepairWork{}, fmt.Errorf("load next canonical repair work: %w", ErrNotFound)
	}
	if err != nil {
		return CanonicalRepairWork{}, classify("load next canonical repair work", err)
	}
	groups, err := repositories.ListRepairGroups(ctx, projectID, epochID)
	if err != nil {
		return CanonicalRepairWork{}, err
	}
	work := CanonicalRepairWork{Context: contextValue}
	for _, group := range groups {
		if group.Group.ID == groupID {
			work.Group = group
			break
		}
	}
	if work.Group.Group.ID.IsZero() {
		return CanonicalRepairWork{}, fmt.Errorf("load next canonical repair work group: %w", ErrCorrupt)
	}
	work.RequiresReplan = work.Group.Group.State == domain.RepairGroupNeedsReplan
	if currentAttempt.Valid {
		id, err := domain.ParseRepairAttemptID(currentAttempt.String)
		if err != nil {
			return CanonicalRepairWork{}, fmt.Errorf("load next canonical repair work attempt: %w", ErrCorrupt)
		}
		work.CurrentAttemptID = &id
	}
	if currentAttempt.Valid {
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT attempt FROM repair_group_attempts WHERE id=? AND group_id=? AND state IN ('running','result-persisted')`, currentAttempt.String, groupID).Scan(&work.NextAttempt); err != nil {
			return CanonicalRepairWork{}, fmt.Errorf("load next canonical repair work current attempt: %w", ErrCorrupt)
		}
	} else if err := repositories.database.sql.QueryRowContext(ctx, `SELECT coalesce(max(attempt),0)+1 FROM repair_group_attempts WHERE group_id=?`, groupID).Scan(&work.NextAttempt); err != nil {
		return CanonicalRepairWork{}, err
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT b.turn_id FROM repair_planning_turn_bindings b JOIN repair_group_attempts a ON a.id=b.attempt_id JOIN repair_groups g ON g.id=b.group_id JOIN planning_phase_turns turn ON turn.id=b.turn_id WHERE b.epoch_id=? AND b.group_id=? AND g.state<>'complete' AND a.state IN ('running','result-persisted') AND turn.state IN ('dispatched','responded') ORDER BY turn.created_at_unix_micros,turn.id`, epochID, groupID)
	if err != nil {
		return CanonicalRepairWork{}, err
	}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return CanonicalRepairWork{}, err
		}
		work.LiveTurnIDs = append(work.LiveTurnIDs, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return CanonicalRepairWork{}, err
	}
	rows.Close()
	return work, nil
}

func (repositories *Repositories) LoadCanonicalRepairResumeByGraph(ctx context.Context, projectID domain.ProjectID, graphID string) (CanonicalRepairResume, error) {
	epoch, err := repositories.LoadCurrentCanonicalRepairEpochByGraph(ctx, projectID, graphID)
	if err != nil {
		return CanonicalRepairResume{}, err
	}
	latest, err := repositories.LoadLatestRepairBatchContext(ctx, projectID, epoch.Epoch.ID)
	if err != nil {
		return CanonicalRepairResume{}, err
	}
	result := CanonicalRepairResume{Epoch: epoch, LatestBatchContext: latest}
	var incomplete int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups WHERE epoch_id=? AND state<>'complete'`, epoch.Epoch.ID).Scan(&incomplete); err != nil {
		return CanonicalRepairResume{}, classify("load canonical repair resume group state", err)
	}
	result.AllGroupsComplete = incomplete == 0
	if !result.AllGroupsComplete {
		work, err := repositories.LoadNextCanonicalRepairWork(ctx, projectID, epoch.Epoch.ID)
		if err != nil {
			return CanonicalRepairResume{}, err
		}
		result.NextWork = &work
	}
	return result, nil
}

// CompileRepairGroups atomically establishes exclusive finding ownership and
// conservative dependency topology. Partial ownership is never visible.
func (repositories *Repositories) CompileRepairGroups(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, groups []CompileRepairGroup, dependencies []RepairGroupDependency) error {
	if projectID.IsZero() || epochID.IsZero() || len(groups) == 0 {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existing int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups WHERE epoch_id=?`, epochID).Scan(&existing); err != nil {
			return err
		}
		if existing > 0 {
			return verifyRepairGroupReplay(ctx, tx, epochID, groups, dependencies)
		}
		for _, input := range groups {
			group, err := domain.NewRepairGroup(input.Group)
			if err != nil || group.EpochID != epochID || group.State != domain.RepairGroupPending || len(input.FindingIDs) == 0 {
				return domain.ErrInvalidRepairRecord
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_groups(id,epoch_id,stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256,state,current_attempt_id,revision,created_at_unix_micros,updated_at_unix_micros) SELECT ?,?,?,?,?,?,?,?,?, 'pending',NULL,1,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs WHERE id=? AND project_id=? AND state='epoch-open')`, group.ID, epochID, group.StableKeyHash, group.BaseCandidateHash, group.ScheduledReadHash, group.ScheduledWriteHash, group.ForbiddenWriteHash, group.PatchBudgetHash, group.ProvenanceHash, micros, micros, epochID, projectID); err != nil {
				return repositoryWriteError("compile repair group", err)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'pending',?,?)`, group.ID, group.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record repair group initial state", err)
			}
			var rootRevisionID string
			if err := tx.sql.QueryRowContext(ctx, `SELECT id FROM repair_staged_revisions WHERE epoch_id=? AND revision_kind='root' AND content_sha256=?`, epochID, group.BaseCandidateHash).Scan(&rootRevisionID); err != nil {
				return fmt.Errorf("compile repair group root base: %w", ErrConflict)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_base_revisions(group_id,sequence,base_revision_id,candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,1,?,?,?,?)`, group.ID, rootRevisionID, group.BaseCandidateHash, group.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("record repair group root base", err)
			}
			for _, findingID := range input.FindingIDs {
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_findings(group_id,epoch_id,finding_id,created_at_unix_micros) VALUES(?,?,?,?)`, group.ID, epochID, findingID, micros); err != nil {
					return repositoryWriteError("assign repair finding", err)
				}
			}
			for _, surface := range input.Surfaces {
				if surface.SurfaceID.IsZero() || !surface.Access.IsValid() {
					return domain.ErrInvalidRepairRecord
				}
				if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_surfaces(group_id,surface_id,access,created_at_unix_micros) VALUES(?,?,?,?)`, group.ID, surface.SurfaceID, surface.Access, micros); err != nil {
					return repositoryWriteError("assign repair group surface", err)
				}
			}
		}
		for _, edge := range dependencies {
			if edge.PredecessorID.IsZero() || edge.SuccessorID.IsZero() || !edge.Strength.IsValid() || !edge.Relation.IsValid() || edge.EvidenceHash.IsZero() {
				return domain.ErrInvalidRepairRecord
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_dependencies(predecessor_group_id,successor_group_id,strength,relation,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, edge.PredecessorID, edge.SuccessorID, edge.Strength, edge.Relation, edge.EvidenceHash, micros); err != nil {
				return repositoryWriteError("record repair group dependency", err)
			}
		}
		var open, owned int
		if err := tx.sql.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM repair_findings f WHERE f.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='open'),(SELECT count(*) FROM repair_group_findings WHERE epoch_id=?)`, epochID, epochID).Scan(&open, &owned); err != nil {
			return err
		}
		if open != owned {
			return fmt.Errorf("compile repair groups incomplete ownership: %w", ErrConflict)
		}
		return nil
	})
}

type CompiledRepairGroup = CompileRepairGroup

// CompileOrLoadRepairGroups gives stable group keys authority over caller IDs,
// allowing restart with regenerated IDs while authenticating the full topology.
func (repositories *Repositories) CompileOrLoadRepairGroups(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, groups []CompileRepairGroup, dependencies []RepairGroupDependency) ([]CompiledRepairGroup, error) {
	var existing int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups WHERE epoch_id=?`, epochID).Scan(&existing); err != nil {
		return nil, classify("load repair groups", err)
	}
	if existing == 0 {
		if err := repositories.CompileRepairGroups(ctx, projectID, epochID, groups, dependencies); err != nil {
			return nil, err
		}
		return repositories.ListRepairGroups(ctx, projectID, epochID)
	}
	actualByStable := map[domain.ContentHash]domain.RepairGroupID{}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT stable_key_sha256,id FROM repair_groups WHERE epoch_id=?`, epochID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var key domain.ContentHash
		var id domain.RepairGroupID
		if err := rows.Scan(&key, &id); err != nil {
			rows.Close()
			return nil, err
		}
		actualByStable[key] = id
	}
	rows.Close()
	if len(actualByStable) != len(groups) {
		return nil, fmt.Errorf("compile or load group count: %w", ErrConflict)
	}
	idMap := map[domain.RepairGroupID]domain.RepairGroupID{}
	canonical := make([]CompileRepairGroup, len(groups))
	for i, input := range groups {
		actual, ok := actualByStable[input.Group.StableKeyHash]
		if !ok {
			return nil, fmt.Errorf("compile or load stable key: %w", ErrConflict)
		}
		idMap[input.Group.ID] = actual
		canonical[i] = input
		canonical[i].Group.ID = actual
	}
	canonicalDependencies := make([]RepairGroupDependency, len(dependencies))
	for i, edge := range dependencies {
		pre, okPre := idMap[edge.PredecessorID]
		successor, okSuccessor := idMap[edge.SuccessorID]
		if !okPre || !okSuccessor {
			return nil, fmt.Errorf("compile or load dependency identity: %w", ErrConflict)
		}
		canonicalDependencies[i] = edge
		canonicalDependencies[i].PredecessorID = pre
		canonicalDependencies[i].SuccessorID = successor
	}
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		return verifyRepairGroupReplay(ctx, tx, epochID, canonical, canonicalDependencies)
	})
	if err != nil {
		return nil, err
	}
	return repositories.ListRepairGroups(ctx, projectID, epochID)
}

func (repositories *Repositories) ListRepairGroups(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]CompiledRepairGroup, error) {
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT g.id,g.stable_key_sha256,coalesce((SELECT candidate_sha256 FROM repair_group_base_revisions b WHERE b.group_id=g.id ORDER BY sequence DESC LIMIT 1),g.base_candidate_sha256),(SELECT base_revision_id FROM repair_group_base_revisions b WHERE b.group_id=g.id ORDER BY sequence DESC LIMIT 1),g.scheduled_read_sha256,g.scheduled_write_sha256,g.forbidden_write_sha256,g.patch_budget_sha256,g.provenance_sha256,g.state,g.current_attempt_id FROM repair_groups g JOIN repair_epochs e ON e.id=g.epoch_id WHERE g.epoch_id=? AND e.project_id=? ORDER BY g.stable_key_sha256`, epochID, projectID)
	if err != nil {
		return nil, classify("list repair groups", err)
	}
	var out []CompiledRepairGroup
	for rows.Next() {
		var value CompiledRepairGroup
		var state string
		var baseRevision, currentAttempt sql.NullString
		value.Group.EpochID = epochID
		if err := rows.Scan(&value.Group.ID, &value.Group.StableKeyHash, &value.Group.BaseCandidateHash, &baseRevision, &value.Group.ScheduledReadHash, &value.Group.ScheduledWriteHash, &value.Group.ForbiddenWriteHash, &value.Group.PatchBudgetHash, &value.Group.ProvenanceHash, &state, &currentAttempt); err != nil {
			return nil, err
		}
		if baseRevision.Valid {
			value.BaseRevisionID, _ = domain.ParseStagedRevisionID(baseRevision.String)
		}
		value.Group.State, _ = domain.ParseRepairGroupState(state)
		if currentAttempt.Valid {
			attemptID, parseErr := domain.ParseRepairAttemptID(currentAttempt.String)
			if parseErr != nil {
				return nil, fmt.Errorf("list repair group current attempt: %w", ErrCorrupt)
			}
			value.Group.CurrentAttemptID = &attemptID
		}
		out = append(out, value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	// PIPE-148g. Two set-valued reads instead of two per group.
	findingsByGroup, err := repositories.repairGroupFindings(ctx, epochID, projectID)
	if err != nil {
		return nil, err
	}
	surfacesByGroup, err := repositories.repairGroupSurfaces(ctx, epochID, projectID)
	if err != nil {
		return nil, err
	}
	for index := range out {
		value := &out[index]
		value.FindingIDs = findingsByGroup[value.Group.ID]
		value.Surfaces = surfacesByGroup[value.Group.ID]
	}
	return out, nil
}

// repairGroupFindings reads every group-to-finding binding for one epoch in a
// single query, grouped by group.
func (repositories *Repositories) repairGroupFindings(
	ctx context.Context,
	epochID domain.RepairEpochID,
	projectID domain.ProjectID,
) (map[domain.RepairGroupID][]domain.FindingID, error) {
	grouped := map[domain.RepairGroupID][]domain.FindingID{}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT gf.group_id, gf.finding_id
		   FROM repair_group_findings AS gf
		   JOIN repair_groups AS g ON g.id = gf.group_id
		   JOIN repair_epochs AS e ON e.id = g.epoch_id
		  WHERE g.epoch_id = ? AND e.project_id = ?
		  ORDER BY gf.group_id, gf.finding_id
		  LIMIT ?`, epochID, projectID, maximumCanonicalFindingRelationRows+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var groupID domain.RepairGroupID
		var findingID domain.FindingID
		if err := rows.Scan(&groupID, &findingID); err != nil {
			return nil, err
		}
		total++
		if total > maximumCanonicalFindingRelationRows {
			return nil, fmt.Errorf(
				"group finding bindings exceed the %d-row read bound and are refused "+
					"rather than truncated", maximumCanonicalFindingRelationRows)
		}
		grouped[groupID] = append(grouped[groupID], findingID)
	}
	return grouped, rows.Err()
}

// repairGroupSurfaces reads every group-to-surface binding for one epoch in a
// single query, preserving the (surface, access) ordering the per-group query
// used.
func (repositories *Repositories) repairGroupSurfaces(
	ctx context.Context,
	epochID domain.RepairEpochID,
	projectID domain.ProjectID,
) (map[domain.RepairGroupID][]RepairGroupSurface, error) {
	grouped := map[domain.RepairGroupID][]RepairGroupSurface{}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT gs.group_id, gs.surface_id, gs.access
		   FROM repair_group_surfaces AS gs
		   JOIN repair_groups AS g ON g.id = gs.group_id
		   JOIN repair_epochs AS e ON e.id = g.epoch_id
		  WHERE g.epoch_id = ? AND e.project_id = ?
		  ORDER BY gs.group_id, gs.surface_id, gs.access
		  LIMIT ?`, epochID, projectID, maximumCanonicalFindingRelationRows+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var groupID domain.RepairGroupID
		var surface RepairGroupSurface
		var access string
		if err := rows.Scan(&groupID, &surface.SurfaceID, &access); err != nil {
			return nil, err
		}
		total++
		if total > maximumCanonicalFindingRelationRows {
			return nil, fmt.Errorf(
				"group surface bindings exceed the %d-row read bound and are refused "+
					"rather than truncated", maximumCanonicalFindingRelationRows)
		}
		surface.Access, _ = domain.ParseSurfaceAccess(access)
		grouped[groupID] = append(grouped[groupID], surface)
	}
	return grouped, rows.Err()
}

// RebasePendingRepairGroup appends a new effective base after every hard
// predecessor has completed and its patch is present in the integration node.
func (repositories *Repositories) RebasePendingRepairGroup(ctx context.Context, projectID domain.ProjectID, groupID domain.RepairGroupID, expectedBase domain.ContentHash, newRevisionID domain.StagedRevisionID, provenance domain.ContentHash) error {
	if projectID.IsZero() || groupID.IsZero() || expectedBase.IsZero() || newRevisionID.IsZero() || provenance.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var state, epochID, currentBase, currentRevision, currentProvenance, newHash, newKind string
		var sequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT g.state,g.epoch_id,b.candidate_sha256,b.base_revision_id,b.provenance_sha256,b.sequence FROM repair_groups g JOIN repair_epochs e ON e.id=g.epoch_id JOIN repair_group_base_revisions b ON b.group_id=g.id AND b.sequence=(SELECT max(sequence) FROM repair_group_base_revisions WHERE group_id=g.id) WHERE g.id=? AND e.project_id=?`, groupID, projectID).Scan(&state, &epochID, &currentBase, &currentRevision, &currentProvenance, &sequence); err != nil {
			return fmt.Errorf("load repair group base: %w", ErrConflict)
		}
		if currentRevision == newRevisionID.String() && currentProvenance == provenance.String() {
			return nil
		}
		if (state != "pending" && state != "needs-replan") || currentBase != expectedBase.String() {
			return fmt.Errorf("rebase repair group: %w", ErrStaleRevision)
		}
		var active int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_attempts WHERE group_id=? AND state='running'`, groupID).Scan(&active)
		if active != 0 {
			return fmt.Errorf("rebase repair group active attempt: %w", ErrConflict)
		}
		// PIPE-174o. Hard dependencies only: the rebase scheduler collects
		// hard predecessors and records exactly their patches as integration
		// inputs (PIPE-149t), so demanding evidence for SOFT rows here asks
		// for inputs the scheduler is specified not to record. Rung 6's
		// fourth repair epoch had a successor with one hard and one soft
		// predecessor; the completed soft predecessor's patch was correctly
		// absent from the hard predecessor's integration, this guard counted
		// it unmet, and the cascade died on "predecessor evidence: database
		// write conflict" three promoted epochs from the finish (2026-08-27).
		var hard, unmet int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(CASE WHEN p.state<>'complete' OR NOT EXISTS(SELECT 1 FROM repair_stage_integrations i JOIN repair_stage_integration_inputs ii ON ii.integration_id=i.id JOIN repair_staged_revisions source ON source.id=ii.input_revision_id WHERE i.output_revision_id=? AND source.origin_group_id=p.id) THEN 1 ELSE 0 END),0) FROM repair_group_dependencies d JOIN repair_groups p ON p.id=d.predecessor_group_id WHERE d.successor_group_id=? AND d.strength='hard'`, newRevisionID, groupID).Scan(&hard, &unmet)
		if hard == 0 || unmet != 0 {
			return fmt.Errorf("rebase repair group predecessor evidence: %w", ErrConflict)
		}
		if err := tx.sql.QueryRowContext(ctx, `SELECT content_sha256,revision_kind FROM repair_staged_revisions WHERE id=? AND epoch_id=?`, newRevisionID, epochID).Scan(&newHash, &newKind); err != nil || newKind != "integration" {
			return fmt.Errorf("rebase repair group integration: %w", ErrConflict)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_base_revisions(group_id,sequence,base_revision_id,candidate_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, groupID, sequence+1, newRevisionID, newHash, provenance, micros); err != nil {
			return repositoryWriteError("rebase repair group", err)
		}
		return nil
	})
}

func verifyRepairGroupReplay(ctx context.Context, tx *Transaction, epochID domain.RepairEpochID, groups []CompileRepairGroup, dependencies []RepairGroupDependency) error {
	var count int
	if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups WHERE epoch_id=?`, epochID).Scan(&count); err != nil || count != len(groups) {
		return fmt.Errorf("compile repair groups replay: %w", ErrConflict)
	}
	for _, input := range groups {
		var stable, base, reads, writes, forbidden, budget, provenance string
		if err := tx.sql.QueryRowContext(ctx, `SELECT stable_key_sha256,base_candidate_sha256,scheduled_read_sha256,scheduled_write_sha256,forbidden_write_sha256,patch_budget_sha256,provenance_sha256 FROM repair_groups WHERE id=? AND epoch_id=?`, input.Group.ID, epochID).Scan(&stable, &base, &reads, &writes, &forbidden, &budget, &provenance); err != nil || stable != input.Group.StableKeyHash.String() || base != input.Group.BaseCandidateHash.String() || reads != input.Group.ScheduledReadHash.String() || writes != input.Group.ScheduledWriteHash.String() || forbidden != input.Group.ForbiddenWriteHash.String() || budget != input.Group.PatchBudgetHash.String() || provenance != input.Group.ProvenanceHash.String() {
			return fmt.Errorf("compile repair groups changed replay: %w", ErrConflict)
		}
		var findings, surfaces int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_findings WHERE group_id=?`, input.Group.ID).Scan(&findings)
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_surfaces WHERE group_id=?`, input.Group.ID).Scan(&surfaces)
		if findings != len(input.FindingIDs) || surfaces != len(input.Surfaces) {
			return fmt.Errorf("compile repair groups changed links: %w", ErrConflict)
		}
		for _, findingID := range input.FindingIDs {
			var count int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_findings WHERE group_id=? AND finding_id=?`, input.Group.ID, findingID).Scan(&count)
			if count != 1 {
				return fmt.Errorf("compile repair groups changed finding set: %w", ErrConflict)
			}
		}
		for _, surface := range input.Surfaces {
			var count int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_surfaces WHERE group_id=? AND surface_id=? AND access=?`, input.Group.ID, surface.SurfaceID, surface.Access).Scan(&count)
			if count != 1 {
				return fmt.Errorf("compile repair groups changed surface set: %w", ErrConflict)
			}
		}
	}
	var edges int
	_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_dependencies d JOIN repair_groups g ON g.id=d.predecessor_group_id WHERE g.epoch_id=?`, epochID).Scan(&edges)
	if edges != len(dependencies) {
		return fmt.Errorf("compile repair groups changed dependencies: %w", ErrConflict)
	}
	for _, edge := range dependencies {
		var strength, relation, evidence string
		if err := tx.sql.QueryRowContext(ctx, `SELECT strength,relation,evidence_sha256 FROM repair_group_dependencies WHERE predecessor_group_id=? AND successor_group_id=?`, edge.PredecessorID, edge.SuccessorID).Scan(&strength, &relation, &evidence); err != nil || strength != string(edge.Strength) || relation != string(edge.Relation) || evidence != edge.EvidenceHash.String() {
			return fmt.Errorf("compile repair groups changed dependency payload: %w", ErrConflict)
		}
	}
	return nil
}

// TransitionRepairGroup performs a durable CAS. READY additionally requires
// every hard predecessor COMPLETE; COMPLETE is independently guarded by SQL
// evidence triggers for L0-L4 and finding closure.
func (repositories *Repositories) TransitionRepairGroup(ctx context.Context, projectID domain.ProjectID, groupID domain.RepairGroupID, from, to domain.RepairGroupState, evidence domain.ContentHash) error {
	if projectID.IsZero() || groupID.IsZero() || evidence.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	if err := domain.ValidateRepairGroupTransition(from, to); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		if to == domain.RepairGroupReady {
			var blocked int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_dependencies d JOIN repair_groups p ON p.id=d.predecessor_group_id WHERE d.successor_group_id=? AND p.state<>'complete'`, groupID).Scan(&blocked); err != nil || blocked != 0 {
				return fmt.Errorf("ready repair group dependencies: %w", ErrConflict)
			}
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_groups SET state=?,revision=revision+1,updated_at_unix_micros=? WHERE id=? AND state=? AND EXISTS(SELECT 1 FROM repair_epochs e WHERE e.id=repair_groups.epoch_id AND e.project_id=? AND e.state NOT IN ('needs-replan','promoted','stale-frontier'))`, to, micros, groupID, from, projectID)
		if err != nil {
			return repositoryWriteError("transition repair group", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("transition repair group: %w", ErrStaleRevision)
		}
		var sequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_group_state_history WHERE group_id=?`, groupID).Scan(&sequence); err != nil {
			return err
		}
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, groupID, sequence, from, to, evidence, micros)
		return repositoryWriteError("record repair group transition", err)
	})
}

// StartRepairGroupAttempt atomically allocates an idempotent external-work
// identity and changes READY to RUNNING. Re-delivery returns the same attempt.
func (repositories *Repositories) LoadRepairGroupAttempt(ctx context.Context, projectID domain.ProjectID, groupID domain.RepairGroupID, ordinal uint64) (domain.RepairGroupAttempt, error) {
	if projectID.IsZero() || groupID.IsZero() || ordinal == 0 {
		return domain.RepairGroupAttempt{}, domain.ErrInvalidRepairRecord
	}
	var rawID, idempotencyKey, base, contextHash, authority, provenance, state string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT a.id,a.idempotency_key,a.base_candidate_sha256,a.context_sha256,a.authority_manifest_sha256,a.provenance_sha256,a.state
		FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_epochs e ON e.id=g.epoch_id
		WHERE a.group_id=? AND a.attempt=? AND e.project_id=?`, groupID, ordinal, projectID).Scan(&rawID, &idempotencyKey, &base, &contextHash, &authority, &provenance, &state)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.RepairGroupAttempt{}, ErrNotFound
	}
	if err != nil {
		return domain.RepairGroupAttempt{}, classify("load repair group attempt", err)
	}
	id, idErr := domain.ParseRepairAttemptID(rawID)
	baseHash, baseErr := domain.ParseContentHash(base)
	contextValue, contextErr := domain.ParseContentHash(contextHash)
	authorityHash, authorityErr := domain.ParseContentHash(authority)
	provenanceHash, provenanceErr := domain.ParseContentHash(provenance)
	attemptState, stateErr := domain.ParseRepairAttemptState(state)
	if idErr != nil || baseErr != nil || contextErr != nil || authorityErr != nil || provenanceErr != nil || stateErr != nil {
		return domain.RepairGroupAttempt{}, fmt.Errorf("load repair group attempt: %w", ErrCorrupt)
	}
	return domain.RepairGroupAttempt{ID: id, GroupID: groupID, Attempt: ordinal, IdempotencyKey: idempotencyKey, BaseCandidateHash: baseHash, ContextHash: contextValue, AuthorityManifestHash: authorityHash, ProvenanceHash: provenanceHash, State: attemptState}, nil
}

func (repositories *Repositories) StartRepairGroupAttempt(ctx context.Context, projectID domain.ProjectID, input domain.RepairGroupAttempt) (domain.RepairGroupAttempt, error) {
	attempt, err := domain.NewRepairGroupAttempt(input)
	if err != nil || attempt.State != domain.RepairAttemptRunning {
		return domain.RepairGroupAttempt{}, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existingID, base, contextHash, authority, provenance, state string
		var existingOrdinal uint64
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT id,attempt,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state FROM repair_group_attempts WHERE group_id=? AND idempotency_key=?`, attempt.GroupID, attempt.IdempotencyKey).Scan(&existingID, &existingOrdinal, &base, &contextHash, &authority, &provenance, &state)
		if scanErr == nil {
			if existingOrdinal != attempt.Attempt || base != attempt.BaseCandidateHash.String() || contextHash != attempt.ContextHash.String() || authority != attempt.AuthorityManifestHash.String() || provenance != attempt.ProvenanceHash.String() {
				return fmt.Errorf("start repair attempt replay: %w", ErrConflict)
			}
			attempt.ID, _ = domain.ParseRepairAttemptID(existingID)
			attempt.State, _ = domain.ParseRepairAttemptState(state)
			return nil
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		var groupBase, currentAuthority string
		var groupState string
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce((SELECT candidate_sha256 FROM repair_group_base_revisions b WHERE b.group_id=g.id ORDER BY sequence DESC LIMIT 1),g.base_candidate_sha256),g.state,h.authority_sha256 FROM repair_groups g JOIN repair_epochs e ON e.id=g.epoch_id JOIN repair_project_authority_heads h ON h.project_id=e.project_id WHERE g.id=? AND e.project_id=?`, attempt.GroupID, projectID).Scan(&groupBase, &groupState, &currentAuthority); err != nil || groupState != "ready" || groupBase != attempt.BaseCandidateHash.String() || currentAuthority != attempt.AuthorityManifestHash.String() {
			return fmt.Errorf("start repair attempt freshness: %w", ErrConflict)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_attempts(id,group_id,attempt,idempotency_key,base_candidate_sha256,context_sha256,authority_manifest_sha256,provenance_sha256,state,created_at_unix_micros,updated_at_unix_micros) VALUES(?,?,?,?,?,?,?,?, 'running',?,?)`, attempt.ID, attempt.GroupID, attempt.Attempt, attempt.IdempotencyKey, attempt.BaseCandidateHash, attempt.ContextHash, attempt.AuthorityManifestHash, attempt.ProvenanceHash, micros, micros); err != nil {
			return repositoryWriteError("start repair attempt", err)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_attempt_state_history(attempt_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'running',?,?)`, attempt.ID, attempt.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record repair attempt opening", err)
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_groups SET state='running',current_attempt_id=?,revision=revision+1,updated_at_unix_micros=? WHERE id=? AND state='ready'`, attempt.ID, micros, attempt.GroupID)
		if err != nil {
			return repositoryWriteError("dispatch repair group", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("dispatch repair group: %w", ErrStaleRevision)
		}
		var sequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_group_state_history WHERE group_id=?`, attempt.GroupID).Scan(&sequence)
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'ready','running',?,?)`, attempt.GroupID, sequence, attempt.ProvenanceHash, micros)
		return repositoryWriteError("record repair dispatch", err)
	})
	return attempt, err
}

func (repositories *Repositories) RecordRepairAttemptResult(ctx context.Context, projectID domain.ProjectID, attemptID domain.RepairAttemptID, resultHash domain.ContentHash) error {
	if projectID.IsZero() || attemptID.IsZero() || resultHash.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	now, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var state string
		var existing sql.NullString
		var liveLease int
		if err := tx.sql.QueryRowContext(ctx, `SELECT a.state,a.result_sha256,(SELECT count(*) FROM repair_mutation_leases lease WHERE lease.attempt_id=a.id AND lease.released_at_unix_micros IS NULL AND lease.expires_at_unix_micros>?) FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_epochs e ON e.id=g.epoch_id WHERE a.id=? AND e.project_id=?`, now.UTC().UnixMicro(), attemptID, projectID).Scan(&state, &existing, &liveLease); err != nil {
			return fmt.Errorf("record repair attempt result: %w", ErrNotFound)
		}
		if state == "result-persisted" || state == "consumed" {
			if existing.Valid && existing.String == resultHash.String() {
				return nil
			}
			return fmt.Errorf("record repair attempt result replay: %w", ErrConflict)
		}
		if state != "running" {
			return fmt.Errorf("record repair attempt result: %w", ErrStaleRevision)
		}
		if liveLease != 1 {
			return fmt.Errorf("record repair attempt result lease: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_group_attempts SET state='result-persisted',result_sha256=?,updated_at_unix_micros=? WHERE id=? AND state='running'`, resultHash, micros, attemptID)
		if err != nil {
			return repositoryWriteError("record repair attempt result", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("record repair attempt result: %w", ErrStaleRevision)
		}
		var sequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_attempt_state_history WHERE attempt_id=?`, attemptID).Scan(&sequence)
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_attempt_state_history(attempt_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'running','result-persisted',?,?)`, attemptID, sequence, resultHash, micros)
		return repositoryWriteError("record repair attempt result history", err)
	})
}

func (repositories *Repositories) FailRepairGroupAttempt(ctx context.Context, projectID domain.ProjectID, groupID domain.RepairGroupID, attemptID domain.RepairAttemptID, classification domain.RepairAttemptFailureClass, evidence domain.ContentHash) error {
	if projectID.IsZero() || groupID.IsZero() || attemptID.IsZero() || !classification.IsValid() || evidence.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	attemptTo, groupTo := domain.RepairAttemptRetryable, domain.RepairGroupRetryableFailed
	switch classification {
	case domain.RepairFailureNeedsReplan, domain.RepairFailurePatchStale, domain.RepairFailureStaleAuthority, domain.RepairFailureStaleFrontier:
		attemptTo, groupTo = domain.RepairAttemptFailed, domain.RepairGroupNeedsReplan
	case domain.RepairFailureBlocked, domain.RepairFailureOracleMutation:
		attemptTo, groupTo = domain.RepairAttemptFailed, domain.RepairGroupBlocked
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var attemptState, groupState, storedClass string
		var storedEvidence sql.NullString
		if err := tx.sql.QueryRowContext(ctx, `SELECT a.state,g.state,coalesce(a.failure_classification,''),a.failure_sha256 FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_epochs e ON e.id=g.epoch_id WHERE a.id=? AND g.id=? AND e.project_id=?`, attemptID, groupID, projectID).Scan(&attemptState, &groupState, &storedClass, &storedEvidence); err != nil {
			return fmt.Errorf("fail repair attempt ownership: %w", ErrNotFound)
		}
		if attemptState == string(attemptTo) && groupState == string(groupTo) {
			if storedClass != string(classification) || !storedEvidence.Valid || storedEvidence.String != evidence.String() {
				return fmt.Errorf("fail repair attempt changed replay: %w", ErrConflict)
			}
			return nil
		}
		if attemptState != "running" || groupState != "running" {
			return fmt.Errorf("fail repair attempt lifecycle: %w", ErrStaleRevision)
		}
		if _, err := tx.sql.ExecContext(ctx, `UPDATE repair_mutation_leases SET released_at_unix_micros=? WHERE attempt_id=? AND released_at_unix_micros IS NULL`, micros, attemptID); err != nil {
			return repositoryWriteError("release failed repair attempt lease", err)
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_group_attempts SET state=?,failure_sha256=?,failure_classification=?,updated_at_unix_micros=? WHERE id=? AND group_id=? AND state='running'`, attemptTo, evidence, classification, micros, attemptID, groupID)
		if err != nil {
			return repositoryWriteError("fail repair attempt", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("fail repair attempt: %w", ErrStaleRevision)
		}
		var attemptSequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_attempt_state_history WHERE attempt_id=?`, attemptID).Scan(&attemptSequence)
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_attempt_state_history(attempt_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'running',?,?,?)`, attemptID, attemptSequence, attemptTo, evidence, micros); err != nil {
			return repositoryWriteError("record failed repair attempt", err)
		}
		result, err = tx.sql.ExecContext(ctx, `UPDATE repair_groups SET state=?,current_attempt_id=NULL,revision=revision+1,updated_at_unix_micros=? WHERE id=? AND current_attempt_id=? AND state='running'`, groupTo, micros, groupID, attemptID)
		if err != nil {
			return repositoryWriteError("fail repair group", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("fail repair group: %w", ErrStaleRevision)
		}
		var groupSequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_group_state_history WHERE group_id=?`, groupID).Scan(&groupSequence)
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'running',?,?,?)`, groupID, groupSequence, groupTo, evidence, micros); err != nil {
			return repositoryWriteError("record failed repair group", err)
		}
		return nil
	})
}

type LeaseSurface struct {
	SurfaceID domain.CanonicalSurfaceID
	Access    domain.SurfaceAccess
}
type AcquireRepairMutationLease struct {
	Lease    domain.RepairMutationLease
	Surfaces []LeaseSurface
}

func (repositories *Repositories) AcquireRepairMutationLease(ctx context.Context, input AcquireRepairMutationLease) error {
	_, err := repositories.AcquireOrLoadRepairMutationLease(ctx, input)
	return err
}

func (repositories *Repositories) AcquireOrLoadRepairMutationLease(ctx context.Context, input AcquireRepairMutationLease) (domain.RepairMutationLease, error) {
	lease, err := domain.NewRepairMutationLease(input.Lease)
	if err != nil || len(input.Surfaces) == 0 || !lease.ExpiresAt.After(repositories.now().UTC()) {
		return domain.RepairMutationLease{}, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	err = repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existingID, manifest, provenance string
		var expiry int64
		scanErr := tx.sql.QueryRowContext(ctx, `SELECT id,surface_manifest_sha256,provenance_sha256,expires_at_unix_micros FROM repair_mutation_leases WHERE group_id=? AND attempt_id=?`, lease.GroupID, lease.AttemptID).Scan(&existingID, &manifest, &provenance, &expiry)
		if scanErr == nil {
			if manifest != lease.SurfaceManifestHash.String() || provenance != lease.ProvenanceHash.String() || expiry != lease.ExpiresAt.UTC().UnixMicro() {
				return fmt.Errorf("acquire repair lease replay: %w", ErrConflict)
			}
			lease.ID, _ = domain.ParseRepairLeaseID(existingID)
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_mutation_lease_surfaces WHERE lease_id=?`, lease.ID).Scan(&count); err != nil || count != len(input.Surfaces) {
				return fmt.Errorf("acquire repair lease replay surfaces: %w", ErrConflict)
			}
			for _, surface := range input.Surfaces {
				var matched int
				_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_mutation_lease_surfaces WHERE lease_id=? AND surface_id=? AND access=?`, lease.ID, surface.SurfaceID, surface.Access).Scan(&matched)
				if matched != 1 {
					return fmt.Errorf("acquire repair lease changed surface: %w", ErrConflict)
				}
			}
			return nil
		}
		if !errors.Is(scanErr, sql.ErrNoRows) {
			return scanErr
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_mutation_leases(id,epoch_id,group_id,attempt_id,surface_manifest_sha256,provenance_sha256,expires_at_unix_micros,released_at_unix_micros,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,NULL,?)`, lease.ID, lease.EpochID, lease.GroupID, lease.AttemptID, lease.SurfaceManifestHash, lease.ProvenanceHash, lease.ExpiresAt.UTC().UnixMicro(), micros); err != nil {
			return repositoryWriteError("acquire repair mutation lease", err)
		}
		for _, surface := range input.Surfaces {
			if surface.SurfaceID.IsZero() || !surface.Access.IsValid() {
				return domain.ErrInvalidRepairRecord
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_mutation_lease_surfaces(lease_id,surface_id,access) VALUES(?,?,?)`, lease.ID, surface.SurfaceID, surface.Access); err != nil {
				return repositoryWriteError("acquire repair lease surface", err)
			}
		}
		return nil
	})
	return lease, err
}

type LoadedRepairMutationLease struct {
	Lease    domain.RepairMutationLease
	Surfaces []LeaseSurface
	Released bool
}

func (repositories *Repositories) LoadRepairMutationLeaseByAttempt(ctx context.Context, projectID domain.ProjectID, attemptID domain.RepairAttemptID) (LoadedRepairMutationLease, error) {
	var out LoadedRepairMutationLease
	var expiry int64
	var released sql.NullInt64
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT lease.id,lease.epoch_id,lease.group_id,lease.attempt_id,lease.surface_manifest_sha256,lease.provenance_sha256,lease.expires_at_unix_micros,lease.released_at_unix_micros FROM repair_mutation_leases lease JOIN repair_epochs e ON e.id=lease.epoch_id WHERE lease.attempt_id=? AND e.project_id=?`, attemptID, projectID).Scan(&out.Lease.ID, &out.Lease.EpochID, &out.Lease.GroupID, &out.Lease.AttemptID, &out.Lease.SurfaceManifestHash, &out.Lease.ProvenanceHash, &expiry, &released)
	if errors.Is(err, sql.ErrNoRows) {
		return LoadedRepairMutationLease{}, fmt.Errorf("load repair mutation lease: %w", ErrNotFound)
	}
	if err != nil {
		return LoadedRepairMutationLease{}, classify("load repair mutation lease", err)
	}
	out.Lease.ExpiresAt = time.UnixMicro(expiry).UTC()
	out.Released = released.Valid
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT surface_id,access FROM repair_mutation_lease_surfaces WHERE lease_id=? ORDER BY surface_id,access`, out.Lease.ID)
	if err != nil {
		return LoadedRepairMutationLease{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var value LeaseSurface
		var access string
		if err := rows.Scan(&value.SurfaceID, &access); err != nil {
			return LoadedRepairMutationLease{}, err
		}
		value.Access, _ = domain.ParseSurfaceAccess(access)
		out.Surfaces = append(out.Surfaces, value)
	}
	return out, rows.Err()
}

func (repositories *Repositories) RenewRepairMutationLease(ctx context.Context, projectID domain.ProjectID, leaseID domain.RepairLeaseID, expectedExpiry, newExpiry time.Time, evidence domain.ContentHash) error {
	if projectID.IsZero() || leaseID.IsZero() || evidence.IsZero() || expectedExpiry.IsZero() || !newExpiry.After(expectedExpiry) {
		return domain.ErrInvalidRepairRecord
	}
	now, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_mutation_leases SET expires_at_unix_micros=? WHERE id=? AND expires_at_unix_micros=? AND released_at_unix_micros IS NULL AND expires_at_unix_micros>? AND EXISTS(SELECT 1 FROM repair_epochs e WHERE e.id=repair_mutation_leases.epoch_id AND e.project_id=?)`, newExpiry.UTC().UnixMicro(), leaseID, expectedExpiry.UTC().UnixMicro(), now.UTC().UnixMicro(), projectID)
		if err != nil {
			return repositoryWriteError("renew repair mutation lease", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var count int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_mutation_leases lease JOIN repair_mutation_lease_renewals renewal ON renewal.lease_id=lease.id WHERE lease.id=? AND lease.expires_at_unix_micros=? AND renewal.expected_expiry_unix_micros=? AND renewal.new_expiry_unix_micros=? AND renewal.evidence_sha256=? AND EXISTS(SELECT 1 FROM repair_epochs e WHERE e.id=lease.epoch_id AND e.project_id=?)`, leaseID, newExpiry.UTC().UnixMicro(), expectedExpiry.UTC().UnixMicro(), newExpiry.UTC().UnixMicro(), evidence, projectID).Scan(&count); err != nil || count != 1 {
				return fmt.Errorf("renew repair mutation lease: %w", ErrStaleRevision)
			}
			return nil
		}
		var sequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_mutation_lease_renewals WHERE lease_id=?`, leaseID).Scan(&sequence)
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_mutation_lease_renewals(lease_id,sequence,expected_expiry_unix_micros,new_expiry_unix_micros,evidence_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, leaseID, sequence, expectedExpiry.UTC().UnixMicro(), newExpiry.UTC().UnixMicro(), evidence, micros); err != nil {
			return repositoryWriteError("record repair mutation lease renewal", err)
		}
		return nil
	})
}

func (repositories *Repositories) ReleaseRepairMutationLease(ctx context.Context, projectID domain.ProjectID, leaseID domain.RepairLeaseID) error {
	if projectID.IsZero() || leaseID.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `UPDATE repair_mutation_leases SET released_at_unix_micros=? WHERE id=? AND released_at_unix_micros IS NULL AND EXISTS(SELECT 1 FROM repair_epochs e WHERE e.id=repair_mutation_leases.epoch_id AND e.project_id=?)`, micros, leaseID, projectID)
	if err != nil {
		return repositoryWriteError("release repair lease", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		return fmt.Errorf("release repair lease: %w", ErrStaleRevision)
	}
	return nil
}

type RepairRecoverySnapshot struct{ CompleteGroups, RetryableGroups, ResultPersistedAttempts, ExpiredLeases int }

// RecoverRepairEpoch releases expired leases and makes abandoned RUNNING work
// retryable without touching COMPLETE groups or persisted results.
func (repositories *Repositories) RecoverRepairEpoch(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (RepairRecoverySnapshot, error) {
	var snapshot RepairRecoverySnapshot
	_, micros := repositories.timestamp()
	err := repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var expected, frontierHash, epochManifest, headManifest, epochAuthority, headAuthority string
		if err := tx.sql.QueryRowContext(ctx, `SELECT e.expected_frontier_sha256,f.graph_sha256,e.authority_manifest_id,h.manifest_id,e.authority_manifest_sha256,h.authority_sha256 FROM repair_epochs e JOIN planning_graphs g ON g.id=e.graph_id AND g.current_revision=e.frontier_revision JOIN planning_frontier_revisions f ON f.graph_id=g.id AND f.revision=g.current_revision JOIN repair_project_authority_heads h ON h.project_id=e.project_id WHERE e.id=? AND e.project_id=?`, epochID, projectID).Scan(&expected, &frontierHash, &epochManifest, &headManifest, &epochAuthority, &headAuthority); err != nil || expected != frontierHash || epochManifest != headManifest || epochAuthority != headAuthority {
			return fmt.Errorf("recover repair epoch freshness: %w", domain.ErrStaleAuthority)
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_mutation_leases SET released_at_unix_micros=? WHERE epoch_id=? AND released_at_unix_micros IS NULL AND expires_at_unix_micros<=?`, micros, epochID, micros)
		if err != nil {
			return repositoryWriteError("recover expired repair leases", err)
		}
		changed, _ := result.RowsAffected()
		snapshot.ExpiredLeases = int(changed)
		rows, err := tx.sql.QueryContext(ctx, `SELECT a.id,a.group_id FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id JOIN repair_epochs e ON e.id=g.epoch_id WHERE e.id=? AND e.project_id=? AND a.state='running' AND NOT EXISTS(SELECT 1 FROM repair_mutation_leases lease WHERE lease.attempt_id=a.id AND lease.released_at_unix_micros IS NULL AND lease.expires_at_unix_micros>?)`, epochID, projectID, micros)
		if err != nil {
			return err
		}
		var abandoned [][2]string
		for rows.Next() {
			var pair [2]string
			if err := rows.Scan(&pair[0], &pair[1]); err != nil {
				rows.Close()
				return err
			}
			abandoned = append(abandoned, pair)
			// PIPE-148g. The accumulator is bounded like every other read here.
			// In practice this set is the running attempts that lost their
			// lease, which concurrency keeps small -- but "in practice small"
			// is what an unbounded read always is until the day it is not.
			if len(abandoned) > maximumAbandonedAttemptRows {
				rows.Close()
				return fmt.Errorf(
					"more than %d abandoned attempts in one epoch; recovery refuses to "+
						"process an unbounded set in a single transaction",
					maximumAbandonedAttemptRows)
			}
		}
		rows.Close()
		for _, pair := range abandoned {
			if _, err := tx.sql.ExecContext(ctx, `UPDATE repair_group_attempts SET state='retryable',failure_sha256=?,updated_at_unix_micros=? WHERE id=? AND state='running'`, strings.Repeat("0", 64), micros, pair[0]); err != nil {
				return err
			}
			if _, err := tx.sql.ExecContext(ctx, `UPDATE repair_groups SET state='retryable-failed',current_attempt_id=NULL,revision=revision+1,updated_at_unix_micros=? WHERE id=? AND state='running'`, micros, pair[1]); err != nil {
				return err
			}
			// PIPE-148g. The next sequence is derived INSIDE the insert rather
			// than fetched first. Two things improve.
			//
			// The obvious one: two fewer round trips per abandoned attempt.
			//
			// The one that matters more: the fetches discarded their errors
			// with `_ =`, so a failed lookup left the sequence at ZERO and the
			// insert then wrote history at sequence 0 -- or violated the
			// sequence constraint -- with nothing reporting why. A subquery
			// cannot fail silently; if it cannot compute, the insert fails and
			// says so.
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_attempt_state_history(attempt_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros)
				SELECT ?,coalesce(max(sequence),0)+1,'running','retryable',?,? FROM repair_attempt_state_history WHERE attempt_id=?`,
				pair[0], strings.Repeat("0", 64), micros, pair[0]); err != nil {
				return repositoryWriteError("recover repair attempt history", err)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros)
				SELECT ?,coalesce(max(sequence),0)+1,'running','retryable-failed',?,? FROM repair_group_state_history WHERE group_id=?`,
				pair[1], strings.Repeat("0", 64), micros, pair[1]); err != nil {
				return repositoryWriteError("recover repair group history", err)
			}
			snapshot.RetryableGroups++
		}
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_groups WHERE epoch_id=? AND state='complete'`, epochID).Scan(&snapshot.CompleteGroups)
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_attempts a JOIN repair_groups g ON g.id=a.group_id WHERE g.epoch_id=? AND a.state='result-persisted'`, epochID).Scan(&snapshot.ResultPersistedAttempts)
		return nil
	})
	return snapshot, err
}

type CanonicalPatchProposal struct {
	Proposal                                                                   domain.PatchProposal
	ProjectID                                                                  domain.ProjectID
	GroupID                                                                    domain.RepairGroupID
	AttemptID                                                                  domain.RepairAttemptID
	ScheduledReadHash, ScheduledWriteHash, ObservedReadHash, ObservedWriteHash domain.ContentHash
	ScopeAccepted, TopologyAccepted                                            bool
	OracleMutationAttempted                                                    bool
}

func (repositories *Repositories) RecordOrLoadCanonicalPatchProposal(ctx context.Context, input CanonicalPatchProposal) (domain.PatchProposal, error) {
	proposal, err := domain.NewPatchProposal(input.Proposal)
	if err != nil {
		return domain.PatchProposal{}, err
	}
	if input.ProjectID.IsZero() || input.GroupID.IsZero() || input.AttemptID.IsZero() || invalidStorageHashes(input.ScheduledReadHash, input.ScheduledWriteHash, input.ObservedReadHash, input.ObservedWriteHash) || !input.ScopeAccepted || !input.TopologyAccepted || input.OracleMutationAttempted {
		return domain.PatchProposal{}, domain.ErrInvalidRepairRecord
	}
	var stored string
	scanErr := repositories.database.sql.QueryRowContext(ctx, `SELECT id FROM repair_patch_proposals WHERE epoch_id=? AND group_id=? AND attempt_id=?`, proposal.EpochID, input.GroupID, input.AttemptID).Scan(&stored)
	if scanErr == nil {
		proposal.ID, _ = domain.ParsePatchProposalID(stored)
		if err := repositories.authenticateStoredCanonicalPatchProposal(ctx, proposal, input); err != nil {
			return domain.PatchProposal{}, err
		}
		return proposal, nil
	}
	if !errors.Is(scanErr, sql.ErrNoRows) {
		return domain.PatchProposal{}, classify("load canonical patch proposal", scanErr)
	}
	if err := repositories.RecordCanonicalPatchProposal(ctx, input); err != nil {
		return domain.PatchProposal{}, err
	}
	return proposal, nil
}

func (repositories *Repositories) authenticateStoredCanonicalPatchProposal(ctx context.Context, proposal domain.PatchProposal, input CanonicalPatchProposal) error {
	var epoch, group, attempt, base, predictedRead, predictedWrite, scheduledRead, scheduledWrite, observedRead, observedWrite, patch, tests, assumptions, provenance, outcome string
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT p.epoch_id,p.group_id,p.attempt_id,p.base_sha256,p.predicted_reads_sha256,p.predicted_writes_sha256,p.scheduled_reads_sha256,p.scheduled_writes_sha256,p.observed_reads_sha256,p.observed_writes_sha256,p.patch_sha256,p.tests_sha256,p.assumptions_sha256,p.provenance_sha256,p.outcome FROM repair_patch_proposals p JOIN repair_epochs e ON e.id=p.epoch_id WHERE p.id=? AND e.project_id=?`, proposal.ID, input.ProjectID).Scan(&epoch, &group, &attempt, &base, &predictedRead, &predictedWrite, &scheduledRead, &scheduledWrite, &observedRead, &observedWrite, &patch, &tests, &assumptions, &provenance, &outcome); err != nil || epoch != proposal.EpochID.String() || group != input.GroupID.String() || attempt != input.AttemptID.String() || base != proposal.BaseHash.String() || predictedRead != proposal.PredictedReadHash.String() || predictedWrite != proposal.PredictedWriteHash.String() || scheduledRead != input.ScheduledReadHash.String() || scheduledWrite != input.ScheduledWriteHash.String() || observedRead != input.ObservedReadHash.String() || observedWrite != input.ObservedWriteHash.String() || patch != proposal.PatchHash.String() || tests != proposal.TestsHash.String() || assumptions != proposal.AssumptionsHash.String() || provenance != proposal.ProvenanceHash.String() || outcome != string(proposal.Outcome) {
		return fmt.Errorf("record canonical patch changed replay: %w", ErrConflict)
	}
	var count int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_findings WHERE patch_proposal_id=?`, proposal.ID).Scan(&count); err != nil || count != len(proposal.FindingIDs) {
		return fmt.Errorf("record canonical patch replay findings: %w", ErrConflict)
	}
	for _, findingID := range proposal.FindingIDs {
		var matched int
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_findings WHERE patch_proposal_id=? AND finding_id=?`, proposal.ID, findingID).Scan(&matched); err != nil || matched != 1 {
			return fmt.Errorf("record canonical patch changed finding: %w", ErrConflict)
		}
	}
	return nil
}

// RecordCanonicalPatchProposal admits only a mechanically checked delta. A
// topology misprediction is rejected even when the broader scheduled scope
// would contain the observed write.
func (repositories *Repositories) RecordCanonicalPatchProposal(ctx context.Context, input CanonicalPatchProposal) error {
	proposal, err := domain.NewPatchProposal(input.Proposal)
	if err != nil || input.ProjectID.IsZero() || input.GroupID.IsZero() || input.AttemptID.IsZero() || invalidStorageHashes(input.ScheduledReadHash, input.ScheduledWriteHash, input.ObservedReadHash, input.ObservedWriteHash) || !input.ScopeAccepted || !input.TopologyAccepted || input.OracleMutationAttempted {
		return fmt.Errorf("record canonical patch proposal: %w", domain.ErrInvalidRepairRecord)
	}
	now, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var epochID, attemptState, groupState string
		if err := tx.sql.QueryRowContext(ctx, `SELECT g.epoch_id,g.state,a.state FROM repair_groups g JOIN repair_group_attempts a ON a.id=? AND a.group_id=g.id JOIN repair_epochs e ON e.id=g.epoch_id WHERE g.id=? AND e.project_id=? AND EXISTS(SELECT 1 FROM repair_mutation_leases lease WHERE lease.attempt_id=a.id AND lease.group_id=g.id AND lease.released_at_unix_micros IS NULL AND lease.expires_at_unix_micros>?)`, input.AttemptID, input.GroupID, input.ProjectID, now.UTC().UnixMicro()).Scan(&epochID, &groupState, &attemptState); err != nil || epochID != proposal.EpochID.String() || groupState != "running" || attemptState != "result-persisted" {
			return fmt.Errorf("record canonical patch proposal ownership: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_patch_proposals(id,epoch_id,group_id,attempt_id,base_sha256,predicted_reads_sha256,predicted_writes_sha256,scheduled_reads_sha256,scheduled_writes_sha256,observed_reads_sha256,observed_writes_sha256,patch_sha256,tests_sha256,assumptions_sha256,provenance_sha256,outcome,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, proposal.ID, proposal.EpochID, input.GroupID, input.AttemptID, proposal.BaseHash, proposal.PredictedReadHash, proposal.PredictedWriteHash, input.ScheduledReadHash, input.ScheduledWriteHash, input.ObservedReadHash, input.ObservedWriteHash, proposal.PatchHash, proposal.TestsHash, proposal.AssumptionsHash, proposal.ProvenanceHash, proposal.Outcome, micros)
		if err != nil {
			return repositoryWriteError("record canonical patch proposal", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var epoch, group, attempt, base, predictedRead, predictedWrite, scheduledRead, scheduledWrite, observedRead, observedWrite, patch, tests, assumptions, provenance, outcome string
			if err := tx.sql.QueryRowContext(ctx, `SELECT epoch_id,group_id,attempt_id,base_sha256,predicted_reads_sha256,predicted_writes_sha256,scheduled_reads_sha256,scheduled_writes_sha256,observed_reads_sha256,observed_writes_sha256,patch_sha256,tests_sha256,assumptions_sha256,provenance_sha256,outcome FROM repair_patch_proposals WHERE id=?`, proposal.ID).Scan(&epoch, &group, &attempt, &base, &predictedRead, &predictedWrite, &scheduledRead, &scheduledWrite, &observedRead, &observedWrite, &patch, &tests, &assumptions, &provenance, &outcome); err != nil || epoch != proposal.EpochID.String() || group != input.GroupID.String() || attempt != input.AttemptID.String() || base != proposal.BaseHash.String() || predictedRead != proposal.PredictedReadHash.String() || predictedWrite != proposal.PredictedWriteHash.String() || scheduledRead != input.ScheduledReadHash.String() || scheduledWrite != input.ScheduledWriteHash.String() || observedRead != input.ObservedReadHash.String() || observedWrite != input.ObservedWriteHash.String() || patch != proposal.PatchHash.String() || tests != proposal.TestsHash.String() || assumptions != proposal.AssumptionsHash.String() || provenance != proposal.ProvenanceHash.String() || outcome != string(proposal.Outcome) {
				return fmt.Errorf("record canonical patch replay: %w", ErrConflict)
			}
			var count int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_findings WHERE patch_proposal_id=?`, proposal.ID).Scan(&count)
			if count != len(proposal.FindingIDs) {
				return fmt.Errorf("record canonical patch replay findings: %w", ErrConflict)
			}
			for _, findingID := range proposal.FindingIDs {
				var matched int
				_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_findings WHERE patch_proposal_id=? AND finding_id=?`, proposal.ID, findingID).Scan(&matched)
				if matched != 1 {
					return fmt.Errorf("record canonical patch changed finding: %w", ErrConflict)
				}
			}
			return nil
		}
		for _, findingID := range proposal.FindingIDs {
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_patch_findings(patch_proposal_id,finding_id) SELECT ?,gf.finding_id FROM repair_group_findings gf WHERE gf.group_id=? AND gf.finding_id=?`, proposal.ID, input.GroupID, findingID)
			if err != nil {
				return repositoryWriteError("record canonical patch finding", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("record canonical patch finding ownership: %w", ErrConflict)
			}
		}
		return nil
	})
}

func invalidStorageHashes(values ...domain.ContentHash) bool {
	for _, value := range values {
		if value.IsZero() {
			return true
		}
		if _, err := domain.ParseContentHash(value.String()); err != nil {
			return true
		}
	}
	return false
}

type CanonicalGateResult struct {
	RepairGateResult
	GroupID   *domain.RepairGroupID
	AttemptID *domain.RepairAttemptID
	Binding   domain.RepairGateBinding
}

func (repositories *Repositories) RecordCanonicalGateResult(ctx context.Context, input CanonicalGateResult) error {
	binding, err := domain.NewRepairGateBinding(input.Binding)
	if err != nil || binding.CandidateHash != input.CandidateHash || binding.ResultHash != input.ResultHash {
		return domain.ErrInvalidRepairRecord
	}
	var group, attempt any
	if input.GroupID != nil {
		if input.GroupID.IsZero() || input.AttemptID == nil || input.AttemptID.IsZero() {
			return domain.ErrInvalidRepairRecord
		}
		group = input.GroupID.String()
		attempt = input.AttemptID.String()
	} else if input.AttemptID != nil {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	var review any
	if input.ReviewID != "" {
		review = input.ReviewID
	}
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_gate_results(id,epoch_id,group_id,attempt_id,candidate_sha256,gate_level,gate_key_sha256,result_sha256,passed,authority_manifest_sha256,oracle_manifest_sha256,validation_environment_sha256,review_id,created_at_unix_micros)
	SELECT ?,?,?,?,?,?,?,?,?,?,?,?,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs e JOIN repair_project_authority_heads h ON h.project_id=e.project_id WHERE e.id=? AND e.project_id=? AND e.authority_manifest_sha256=? AND h.authority_sha256=?) ON CONFLICT(id) DO NOTHING`, input.ID, input.EpochID, group, attempt, input.CandidateHash, input.Level, input.GateKeyHash, input.ResultHash, input.Passed, binding.AuthorityManifestHash, binding.OracleManifestHash, binding.EnvironmentHash, review, micros, input.EpochID, input.ProjectID, binding.AuthorityManifestHash, binding.AuthorityManifestHash)
	if err != nil {
		return repositoryWriteError("record canonical gate result", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		var count int
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_gate_results WHERE id=? AND epoch_id=? AND coalesce(group_id,'')=coalesce(?, '') AND coalesce(attempt_id,'')=coalesce(?, '') AND candidate_sha256=? AND gate_level=? AND gate_key_sha256=? AND result_sha256=? AND passed=? AND authority_manifest_sha256=? AND oracle_manifest_sha256=? AND validation_environment_sha256=? AND coalesce(review_id,'')=coalesce(?, '')`, input.ID, input.EpochID, group, attempt, input.CandidateHash, input.Level, input.GateKeyHash, input.ResultHash, input.Passed, binding.AuthorityManifestHash, binding.OracleManifestHash, binding.EnvironmentHash, review).Scan(&count); err != nil || count != 1 {
			return fmt.Errorf("record canonical gate replay or freshness: %w", ErrConflict)
		}
		return nil
	}
	return nil
}

// StageCloseCanonicalFindings records provisional closure after exact L4
// evidence. Promotion is the only operation that upgrades it to committed.
func (repositories *Repositories) StageCloseCanonicalFindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, groupID domain.RepairGroupID, patchID domain.PatchProposalID, gateID string, findingIDs []domain.FindingID, evidence domain.ContentHash) error {
	if projectID.IsZero() || epochID.IsZero() || groupID.IsZero() || patchID.IsZero() || strings.TrimSpace(gateID) == "" || len(findingIDs) == 0 || evidence.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var evidenceCount int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_proposals p JOIN repair_gate_results g ON g.id=? AND g.epoch_id=p.epoch_id AND g.group_id=p.group_id AND g.attempt_id=p.attempt_id AND g.gate_level=4 AND g.passed=1 JOIN repair_staged_revisions s ON s.patch_proposal_id=p.id AND s.content_sha256=g.candidate_sha256 WHERE p.id=? AND p.epoch_id=? AND p.group_id=?`, gateID, patchID, epochID, groupID).Scan(&evidenceCount); err != nil || evidenceCount != 1 {
			return fmt.Errorf("stage close finding evidence: %w", ErrConflict)
		}
		for _, findingID := range findingIDs {
			var latest string
			var sequence int
			if err := tx.sql.QueryRowContext(ctx, `SELECT d.to_disposition,d.sequence FROM repair_finding_dispositions d JOIN repair_group_findings gf ON gf.finding_id=d.finding_id JOIN repair_groups g ON g.id=gf.group_id JOIN repair_epochs e ON e.id=g.epoch_id WHERE d.finding_id=? AND gf.group_id=? AND e.id=? AND e.project_id=? ORDER BY d.sequence DESC LIMIT 1`, findingID, groupID, epochID, projectID).Scan(&latest, &sequence); err != nil {
				return fmt.Errorf("stage close finding: %w", ErrStaleRevision)
			}
			if latest == "staged-closed" {
				var count int
				if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_finding_dispositions WHERE finding_id=? AND sequence=? AND from_disposition='open' AND to_disposition='staged-closed' AND patch_proposal_id=? AND gate_result_id=? AND evidence_sha256=?`, findingID, sequence, patchID, gateID, evidence).Scan(&count); err != nil || count != 1 {
					return fmt.Errorf("stage close finding changed replay: %w", ErrConflict)
				}
				continue
			}
			if latest != "open" {
				return fmt.Errorf("stage close finding: %w", ErrStaleRevision)
			}
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,patch_proposal_id,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,'open','staged-closed',?,?,?,?)`, findingID, sequence+1, patchID, gateID, evidence, micros); err != nil {
				return repositoryWriteError("stage close finding", err)
			}
		}
		return nil
	})
}

// CompleteRepairGroupAttempt seals the local L0-L4 repair boundary. It consumes
// the persisted attempt result and completes its group in the same transaction,
// after authenticating the exact patch revision, gate bindings, and provisional
// finding closures. This removes the crash window between the two lifecycle
// transitions.
type CompleteRepairGroupAttempt struct {
	ProjectID       domain.ProjectID
	GroupID         domain.RepairGroupID
	AttemptID       domain.RepairAttemptID
	PatchRevisionID domain.StagedRevisionID
	GateResultIDs   [5]string
	EvidenceHash    domain.ContentHash
}

func (repositories *Repositories) CompleteRepairGroupAttempt(ctx context.Context, input CompleteRepairGroupAttempt) error {
	if input.ProjectID.IsZero() || input.GroupID.IsZero() || input.AttemptID.IsZero() || input.PatchRevisionID.IsZero() || input.EvidenceHash.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	for _, gateID := range input.GateResultIDs {
		if strings.TrimSpace(gateID) == "" {
			return domain.ErrInvalidRepairRecord
		}
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var groupState, attemptState, epochID, candidateHash, patchID string
		if err := tx.sql.QueryRowContext(ctx, `SELECT g.state,a.state,g.epoch_id,s.content_sha256,s.patch_proposal_id
			FROM repair_groups g
			JOIN repair_group_attempts a ON a.id=? AND a.group_id=g.id
			JOIN repair_epochs e ON e.id=g.epoch_id AND e.project_id=?
			JOIN repair_staged_revisions s ON s.id=? AND s.epoch_id=g.epoch_id AND s.revision_kind='patch' AND s.origin_group_id=g.id AND s.origin_attempt_id=a.id
			WHERE g.id=? AND g.current_attempt_id=a.id`, input.AttemptID, input.ProjectID, input.PatchRevisionID, input.GroupID).Scan(&groupState, &attemptState, &epochID, &candidateHash, &patchID); err != nil {
			return fmt.Errorf("complete repair attempt ownership: %w", ErrConflict)
		}

		// Exact duplicate delivery is successful only when both append-only
		// histories prove this same completion identity and evidence.
		if groupState == string(domain.RepairGroupComplete) && attemptState == string(domain.RepairAttemptConsumed) {
			var groupHistory, attemptHistory int
			if err := tx.sql.QueryRowContext(ctx, `SELECT
				(SELECT count(*) FROM repair_group_state_history WHERE group_id=? AND from_state='validating' AND to_state='complete' AND evidence_sha256=?),
				(SELECT count(*) FROM repair_attempt_state_history WHERE attempt_id=? AND from_state='result-persisted' AND to_state='consumed' AND evidence_sha256=?)`, input.GroupID, input.EvidenceHash, input.AttemptID, input.EvidenceHash).Scan(&groupHistory, &attemptHistory); err != nil || groupHistory != 1 || attemptHistory != 1 {
				return fmt.Errorf("complete repair attempt changed replay: %w", ErrConflict)
			}
			return authenticateRepairAttemptCompletion(ctx, tx, epochID, input, candidateHash, patchID)
		}
		if groupState != string(domain.RepairGroupValidating) || attemptState != string(domain.RepairAttemptResultPersisted) {
			return fmt.Errorf("complete repair attempt lifecycle: %w", ErrStaleRevision)
		}
		if err := authenticateRepairAttemptCompletion(ctx, tx, epochID, input, candidateHash, patchID); err != nil {
			return err
		}

		result, err := tx.sql.ExecContext(ctx, `UPDATE repair_group_attempts SET state='consumed',updated_at_unix_micros=? WHERE id=? AND state='result-persisted'`, micros, input.AttemptID)
		if err != nil {
			return repositoryWriteError("consume repair attempt", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("consume repair attempt: %w", ErrStaleRevision)
		}
		var attemptSequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_attempt_state_history WHERE attempt_id=?`, input.AttemptID).Scan(&attemptSequence); err != nil {
			return err
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_attempt_state_history(attempt_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'result-persisted','consumed',?,?)`, input.AttemptID, attemptSequence, input.EvidenceHash, micros); err != nil {
			return repositoryWriteError("record consumed repair attempt", err)
		}

		result, err = tx.sql.ExecContext(ctx, `UPDATE repair_groups SET state='complete',revision=revision+1,updated_at_unix_micros=? WHERE id=? AND current_attempt_id=? AND state='validating'`, micros, input.GroupID, input.AttemptID)
		if err != nil {
			return repositoryWriteError("complete repair group", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("complete repair group: %w", ErrStaleRevision)
		}
		var groupSequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_group_state_history WHERE group_id=?`, input.GroupID).Scan(&groupSequence); err != nil {
			return err
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_group_state_history(group_id,sequence,from_state,to_state,evidence_sha256,created_at_unix_micros) VALUES(?,?,'validating','complete',?,?)`, input.GroupID, groupSequence, input.EvidenceHash, micros); err != nil {
			return repositoryWriteError("record completed repair group", err)
		}
		return nil
	})
}

func authenticateRepairAttemptCompletion(ctx context.Context, tx *Transaction, epochID string, input CompleteRepairGroupAttempt, candidateHash, patchID string) error {
	var authorityHash, oracleHash, environmentHash string
	for level, gateID := range input.GateResultIDs {
		var authority, oracle, environment string
		if err := tx.sql.QueryRowContext(ctx, `SELECT authority_manifest_sha256,oracle_manifest_sha256,validation_environment_sha256
			FROM repair_gate_results
			WHERE id=? AND epoch_id=? AND group_id=? AND attempt_id=? AND candidate_sha256=? AND gate_level=? AND passed=1`, gateID, epochID, input.GroupID, input.AttemptID, candidateHash, level).Scan(&authority, &oracle, &environment); err != nil {
			return fmt.Errorf("complete repair attempt L%d evidence: %w", level, ErrConflict)
		}
		if level == 0 {
			authorityHash, oracleHash, environmentHash = authority, oracle, environment
		} else if authority != authorityHash || oracle != oracleHash || environment != environmentHash {
			return fmt.Errorf("complete repair attempt changed gate binding: %w", ErrConflict)
		}
	}
	var currentAuthority string
	if err := tx.sql.QueryRowContext(ctx, `SELECT h.authority_sha256 FROM repair_epochs e JOIN repair_project_authority_heads h ON h.project_id=e.project_id WHERE e.id=?`, epochID).Scan(&currentAuthority); err != nil || currentAuthority != authorityHash {
		return fmt.Errorf("complete repair attempt stale authority: %w", domain.ErrStaleAuthority)
	}
	var unclosed int
	if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_group_findings gf
		WHERE gf.group_id=? AND NOT EXISTS(
			SELECT 1 FROM repair_finding_dispositions d
			WHERE d.finding_id=gf.finding_id AND d.to_disposition='staged-closed' AND d.patch_proposal_id=? AND d.gate_result_id=?
			AND d.sequence=(SELECT max(latest.sequence) FROM repair_finding_dispositions latest WHERE latest.finding_id=gf.finding_id)
		)`, input.GroupID, patchID, input.GateResultIDs[4]).Scan(&unclosed); err != nil || unclosed != 0 {
		return fmt.Errorf("complete repair attempt findings: %w", ErrConflict)
	}
	return nil
}

func (repositories *Repositories) RecordCanonicalRepairRevision(ctx context.Context, projectID domain.ProjectID, input domain.CanonicalRepairRevision) error {
	revision, err := domain.NewCanonicalRepairRevision(input)
	if err != nil || revision.Kind == domain.StagedRevisionRoot {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var parentHash, rootHash string
		if err := tx.sql.QueryRowContext(ctx, `SELECT p.content_sha256,p.epoch_root_sha256 FROM repair_staged_revisions p JOIN repair_epochs e ON e.id=p.epoch_id WHERE p.id=? AND p.epoch_id=? AND e.project_id=?`, *revision.ParentRevisionID, revision.EpochID, projectID).Scan(&parentHash, &rootHash); err != nil || parentHash != revision.ParentHash.String() || rootHash != revision.RootHash.String() {
			return fmt.Errorf("record repair revision lineage: %w", ErrConflict)
		}
		var group, attempt any
		if revision.OriginGroupID != nil {
			group = revision.OriginGroupID.String()
		}
		if revision.OriginAttemptID != nil {
			attempt = revision.OriginAttemptID.String()
		}
		var patch any
		if revision.PatchProposalID != nil {
			patch = revision.PatchProposalID.String()
			var owned int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_patch_proposals WHERE id=? AND epoch_id=? AND group_id=? AND attempt_id=?`, *revision.PatchProposalID, revision.EpochID, group, attempt).Scan(&owned); err != nil || owned != 1 {
				return fmt.Errorf("record repair revision patch ownership: %w", ErrConflict)
			}
		}
		var sequence int
		if err := tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_staged_revisions WHERE epoch_id=?`, revision.EpochID).Scan(&sequence); err != nil {
			return err
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revisions(id,epoch_id,sequence,parent_sha256,content_sha256,epoch_root_sha256,parent_revision_id,revision_kind,origin_group_id,origin_attempt_id,canonical_final,patch_proposal_id,status,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?,?,?, 'candidate',?,?) ON CONFLICT(id) DO NOTHING`, revision.ID, revision.EpochID, sequence, revision.ParentHash, revision.CandidateHash, revision.RootHash, *revision.ParentRevisionID, revision.Kind, group, attempt, revision.CanonicalFinal, patch, revision.ProvenanceHash, micros)
		if err != nil {
			return repositoryWriteError("record canonical repair revision", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var parentHash, candidate, root, kind, provenance string
			var storedGroup, storedAttempt, storedPatch sql.NullString
			var canonicalFinal bool
			if err := tx.sql.QueryRowContext(ctx, `SELECT parent_sha256,content_sha256,epoch_root_sha256,revision_kind,provenance_sha256,origin_group_id,origin_attempt_id,patch_proposal_id,canonical_final FROM repair_staged_revisions WHERE id=? AND epoch_id=? AND parent_revision_id=?`, revision.ID, revision.EpochID, *revision.ParentRevisionID).Scan(&parentHash, &candidate, &root, &kind, &provenance, &storedGroup, &storedAttempt, &storedPatch, &canonicalFinal); err != nil || parentHash != revision.ParentHash.String() || candidate != revision.CandidateHash.String() || root != revision.RootHash.String() || kind != string(revision.Kind) || provenance != revision.ProvenanceHash.String() || canonicalFinal != revision.CanonicalFinal || nullStringValue(storedGroup) != valueString(group) || nullStringValue(storedAttempt) != valueString(attempt) || nullStringValue(storedPatch) != valueString(patch) {
				return fmt.Errorf("record repair revision replay: %w", ErrConflict)
			}
			return nil
		}
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_staged_revision_status_history(staged_revision_id,sequence,from_status,to_status,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,1,NULL,'candidate',NULL,?,?)`, revision.ID, revision.ProvenanceHash, micros)
		return repositoryWriteError("record canonical revision state", err)
	})
}

func (repositories *Repositories) RecordOrLoadCanonicalRepairRevision(ctx context.Context, projectID domain.ProjectID, input domain.CanonicalRepairRevision) (domain.CanonicalRepairRevision, error) {
	revision, err := domain.NewCanonicalRepairRevision(input)
	if err != nil {
		return domain.CanonicalRepairRevision{}, err
	}
	var stored string
	var scanErr error
	if revision.Kind == domain.StagedRevisionPatch {
		scanErr = repositories.database.sql.QueryRowContext(ctx, `SELECT id FROM repair_staged_revisions WHERE epoch_id=? AND revision_kind='patch' AND origin_attempt_id=? AND patch_proposal_id=?`, revision.EpochID, *revision.OriginAttemptID, *revision.PatchProposalID).Scan(&stored)
	} else if revision.Kind == domain.StagedRevisionIntegration {
		scanErr = repositories.database.sql.QueryRowContext(ctx, `SELECT id FROM repair_staged_revisions WHERE epoch_id=? AND revision_kind='integration' AND parent_revision_id=? AND content_sha256=?`, revision.EpochID, *revision.ParentRevisionID, revision.CandidateHash).Scan(&stored)
	} else {
		return domain.CanonicalRepairRevision{}, domain.ErrInvalidRepairRecord
	}
	if scanErr == nil {
		revision.ID, _ = domain.ParseStagedRevisionID(stored)
		if err := repositories.RecordCanonicalRepairRevision(ctx, projectID, revision); err != nil {
			return domain.CanonicalRepairRevision{}, err
		}
		return revision, nil
	}
	if !errors.Is(scanErr, sql.ErrNoRows) {
		return domain.CanonicalRepairRevision{}, classify("load canonical repair revision", scanErr)
	}
	if err := repositories.RecordCanonicalRepairRevision(ctx, projectID, revision); err != nil {
		return domain.CanonicalRepairRevision{}, err
	}
	return revision, nil
}

// ListCanonicalRepairRevisions returns the immutable epoch DAG in insertion
// order. It materializes every lineage field needed to resume patch,
// integration, and successor-group rebasing after restart.
func (repositories *Repositories) ListCanonicalRepairRevisions(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]domain.CanonicalRepairRevision, error) {
	if projectID.IsZero() || epochID.IsZero() {
		return nil, domain.ErrInvalidRepairRecord
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT s.id,s.epoch_root_sha256,s.parent_sha256,s.content_sha256,s.provenance_sha256,s.parent_revision_id,s.revision_kind,s.origin_group_id,s.origin_attempt_id,s.patch_proposal_id,s.canonical_final
		FROM repair_staged_revisions s JOIN repair_epochs e ON e.id=s.epoch_id
		WHERE s.epoch_id=? AND e.project_id=? ORDER BY s.sequence,s.id`, epochID, projectID)
	if err != nil {
		return nil, classify("list canonical repair revisions", err)
	}
	defer rows.Close()
	var revisions []domain.CanonicalRepairRevision
	for rows.Next() {
		var revision domain.CanonicalRepairRevision
		var parent, group, attempt, patch sql.NullString
		if err := rows.Scan(&revision.ID, &revision.RootHash, &revision.ParentHash, &revision.CandidateHash, &revision.ProvenanceHash, &parent, &revision.Kind, &group, &attempt, &patch, &revision.CanonicalFinal); err != nil {
			return nil, classify("scan canonical repair revision", err)
		}
		revision.EpochID = epochID
		if parent.Valid {
			value, err := domain.ParseStagedRevisionID(parent.String)
			if err != nil {
				return nil, fmt.Errorf("list canonical repair revisions parent: %w", ErrCorrupt)
			}
			revision.ParentRevisionID = &value
		}
		if group.Valid {
			value, err := domain.ParseRepairGroupID(group.String)
			if err != nil {
				return nil, fmt.Errorf("list canonical repair revisions group: %w", ErrCorrupt)
			}
			revision.OriginGroupID = &value
		}
		if attempt.Valid {
			value, err := domain.ParseRepairAttemptID(attempt.String)
			if err != nil {
				return nil, fmt.Errorf("list canonical repair revisions attempt: %w", ErrCorrupt)
			}
			revision.OriginAttemptID = &value
		}
		if patch.Valid {
			value, err := domain.ParsePatchProposalID(patch.String)
			if err != nil {
				return nil, fmt.Errorf("list canonical repair revisions patch: %w", ErrCorrupt)
			}
			revision.PatchProposalID = &value
		}
		revisions = append(revisions, revision)
	}
	if err := rows.Err(); err != nil {
		return nil, classify("list canonical repair revisions", err)
	}
	return revisions, nil
}

func nullStringValue(value sql.NullString) string {
	if value.Valid {
		return value.String
	}
	return ""
}
func valueString(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}

func (repositories *Repositories) RecordRepairIntegration(ctx context.Context, projectID domain.ProjectID, input domain.RepairIntegration) error {
	integration, err := domain.NewRepairIntegration(input)
	if err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var kind string
		if err := tx.sql.QueryRowContext(ctx, `SELECT s.revision_kind FROM repair_staged_revisions s JOIN repair_epochs e ON e.id=s.epoch_id WHERE s.id=? AND s.epoch_id=? AND e.project_id=?`, integration.OutputRevisionID, integration.EpochID, projectID).Scan(&kind); err != nil || kind != "integration" {
			return fmt.Errorf("record repair integration output: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_stage_integrations(id,epoch_id,output_revision_id,ordering_sha256,provenance_sha256,created_at_unix_micros) VALUES(?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, integration.ID, integration.EpochID, integration.OutputRevisionID, integration.OrderingHash, integration.ProvenanceHash, micros)
		if err != nil {
			return repositoryWriteError("record repair integration", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var epoch, output, ordering, provenance string
			if err := tx.sql.QueryRowContext(ctx, `SELECT epoch_id,output_revision_id,ordering_sha256,provenance_sha256 FROM repair_stage_integrations WHERE id=?`, integration.ID).Scan(&epoch, &output, &ordering, &provenance); err != nil || epoch != integration.EpochID.String() || output != integration.OutputRevisionID.String() || ordering != integration.OrderingHash.String() || provenance != integration.ProvenanceHash.String() {
				return fmt.Errorf("record repair integration replay: %w", ErrConflict)
			}
			var count int
			_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_stage_integration_inputs WHERE integration_id=?`, integration.ID).Scan(&count)
			if count != len(integration.InputRevisionIDs) {
				return fmt.Errorf("record repair integration replay inputs: %w", ErrConflict)
			}
			for ordinal, id := range integration.InputRevisionIDs {
				var stored string
				if err := tx.sql.QueryRowContext(ctx, `SELECT input_revision_id FROM repair_stage_integration_inputs WHERE integration_id=? AND ordinal=?`, integration.ID, ordinal).Scan(&stored); err != nil || stored != id.String() {
					return fmt.Errorf("record repair integration changed input: %w", ErrConflict)
				}
			}
			return nil
		}
		for ordinal, id := range integration.InputRevisionIDs {
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_stage_integration_inputs(integration_id,input_revision_id,ordinal) SELECT ?,id,? FROM repair_staged_revisions WHERE id=? AND epoch_id=?`, integration.ID, ordinal, id, integration.EpochID)
			if err != nil {
				return repositoryWriteError("record repair integration input", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("record repair integration missing input: %w", ErrConflict)
			}
		}
		return nil
	})
}

// RecordOrLoadRepairIntegration converges a regenerated integration identity
// on the immutable epoch/output-revision key after restart.
func (repositories *Repositories) RecordOrLoadRepairIntegration(ctx context.Context, projectID domain.ProjectID, input domain.RepairIntegration) (domain.RepairIntegration, error) {
	integration, err := domain.NewRepairIntegration(input)
	if err != nil || projectID.IsZero() {
		return domain.RepairIntegration{}, domain.ErrInvalidRepairRecord
	}
	var stored string
	scanErr := repositories.database.sql.QueryRowContext(ctx, `SELECT i.id FROM repair_stage_integrations i JOIN repair_epochs e ON e.id=i.epoch_id WHERE i.epoch_id=? AND i.output_revision_id=? AND e.project_id=?`, integration.EpochID, integration.OutputRevisionID, projectID).Scan(&stored)
	if scanErr == nil {
		integration.ID, _ = domain.ParseRepairIntegrationID(stored)
		if err := repositories.authenticateStoredRepairIntegration(ctx, integration); err != nil {
			return domain.RepairIntegration{}, err
		}
		return integration, nil
	}
	if !errors.Is(scanErr, sql.ErrNoRows) {
		return domain.RepairIntegration{}, classify("load repair integration", scanErr)
	}
	if err := repositories.RecordRepairIntegration(ctx, projectID, integration); err != nil {
		return domain.RepairIntegration{}, err
	}
	return integration, nil
}

func (repositories *Repositories) authenticateStoredRepairIntegration(ctx context.Context, integration domain.RepairIntegration) error {
	var epoch, output, ordering, provenance string
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT epoch_id,output_revision_id,ordering_sha256,provenance_sha256 FROM repair_stage_integrations WHERE id=?`, integration.ID).Scan(&epoch, &output, &ordering, &provenance); err != nil || epoch != integration.EpochID.String() || output != integration.OutputRevisionID.String() || ordering != integration.OrderingHash.String() || provenance != integration.ProvenanceHash.String() {
		return fmt.Errorf("record repair integration changed replay: %w", ErrConflict)
	}
	var count int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_stage_integration_inputs WHERE integration_id=?`, integration.ID).Scan(&count); err != nil || count != len(integration.InputRevisionIDs) {
		return fmt.Errorf("record repair integration replay inputs: %w", ErrConflict)
	}
	for ordinal, id := range integration.InputRevisionIDs {
		var stored string
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT input_revision_id FROM repair_stage_integration_inputs WHERE integration_id=? AND ordinal=?`, integration.ID, ordinal).Scan(&stored); err != nil || stored != id.String() {
			return fmt.Errorf("record repair integration changed input: %w", ErrConflict)
		}
	}
	return nil
}

type SealCanonicalCandidateBarrier struct {
	ID                                                                        string
	ProjectID                                                                 domain.ProjectID
	EpochID                                                                   domain.RepairEpochID
	FinalRevisionID                                                           domain.StagedRevisionID
	CandidateHash, AuthorityManifestHash, OracleManifestHash, EnvironmentHash domain.ContentHash
	Level7GateID, Level8GateID                                                string
}

func (repositories *Repositories) SealCanonicalCandidateBarrier(ctx context.Context, input SealCanonicalCandidateBarrier) error {
	if strings.TrimSpace(input.ID) == "" || input.ProjectID.IsZero() || input.EpochID.IsZero() || input.FinalRevisionID.IsZero() || invalidStorageHashes(input.CandidateHash, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash) || strings.TrimSpace(input.Level7GateID) == "" || strings.TrimSpace(input.Level8GateID) == "" {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existing, exact int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(CASE WHEN epoch_id=? AND final_revision_id=? AND candidate_sha256=? AND authority_manifest_sha256=? AND oracle_manifest_sha256=? AND validation_environment_sha256=? AND level7_gate_id=? AND level8_gate_id=? THEN 1 ELSE 0 END),0) FROM repair_candidate_barriers WHERE id=?`, input.EpochID, input.FinalRevisionID, input.CandidateHash, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash, input.Level7GateID, input.Level8GateID, input.ID).Scan(&existing, &exact); err != nil {
			return classify("authenticate canonical barrier replay", err)
		}
		if existing != 0 {
			if exact == 1 {
				return nil
			}
			return fmt.Errorf("seal canonical barrier changed replay: %w", ErrConflict)
		}
		var unmet int
		if err := tx.sql.QueryRowContext(ctx, `SELECT
	(SELECT count(*) FROM repair_groups WHERE epoch_id=? AND state<>'complete') +
	(SELECT count(*) FROM repair_mutation_leases WHERE epoch_id=? AND released_at_unix_micros IS NULL AND expires_at_unix_micros>?) +
	(SELECT count(*) FROM repair_findings f WHERE f.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='open') +
	(CASE WHEN EXISTS(SELECT 1 FROM repair_staged_revisions s JOIN repair_epochs e ON e.id=s.epoch_id JOIN repair_project_authority_heads h ON h.project_id=e.project_id WHERE s.id=? AND s.epoch_id=? AND s.content_sha256=? AND s.epoch_root_sha256=e.expected_frontier_sha256 AND e.project_id=? AND e.authority_manifest_sha256=? AND h.authority_sha256=?) THEN 0 ELSE 1 END) +
	(CASE WHEN EXISTS(SELECT 1 FROM repair_gate_results WHERE id=? AND epoch_id=? AND candidate_sha256=? AND gate_level=7 AND passed=1 AND authority_manifest_sha256=? AND oracle_manifest_sha256=? AND validation_environment_sha256=?) THEN 0 ELSE 1 END) +
	(CASE WHEN EXISTS(SELECT 1 FROM repair_gate_results WHERE id=? AND epoch_id=? AND candidate_sha256=? AND gate_level=8 AND passed=1 AND authority_manifest_sha256=? AND oracle_manifest_sha256=? AND validation_environment_sha256=?) THEN 0 ELSE 1 END)`, input.EpochID, input.EpochID, micros, input.EpochID, input.FinalRevisionID, input.EpochID, input.CandidateHash, input.ProjectID, input.AuthorityManifestHash, input.AuthorityManifestHash, input.Level7GateID, input.EpochID, input.CandidateHash, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash, input.Level8GateID, input.EpochID, input.CandidateHash, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash).Scan(&unmet); err != nil {
			return classify("check canonical candidate barrier", err)
		}
		if unmet != 0 {
			return fmt.Errorf("seal canonical candidate barrier: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_candidate_barriers(id,epoch_id,final_revision_id,candidate_sha256,authority_manifest_sha256,oracle_manifest_sha256,validation_environment_sha256,level7_gate_id,level8_gate_id,sealed_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, input.ID, input.EpochID, input.FinalRevisionID, input.CandidateHash, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash, input.Level7GateID, input.Level8GateID, micros)
		if err != nil {
			return repositoryWriteError("seal canonical candidate barrier", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var candidate string
			if err := tx.sql.QueryRowContext(ctx, `SELECT candidate_sha256 FROM repair_candidate_barriers WHERE id=? AND epoch_id=? AND final_revision_id=? AND authority_manifest_sha256=? AND oracle_manifest_sha256=? AND validation_environment_sha256=? AND level7_gate_id=? AND level8_gate_id=?`, input.ID, input.EpochID, input.FinalRevisionID, input.AuthorityManifestHash, input.OracleManifestHash, input.EnvironmentHash, input.Level7GateID, input.Level8GateID).Scan(&candidate); err != nil || candidate != input.CandidateHash.String() {
				return fmt.Errorf("seal canonical barrier replay: %w", ErrConflict)
			}
		}
		return nil
	})
}

type CanonicalEpochReview struct {
	RepairEpochReview
	AuthorityManifestHash, GoodManifestHash, ReviewerConfigurationHash, FindingsHash domain.ContentHash
}

type CanonicalEpochReviewWithPayload struct {
	Review              CanonicalEpochReview
	PayloadHash         domain.ContentHash
	PayloadRedactedJSON string
}

func (repositories *Repositories) RecordCanonicalEpochReviewWithPayload(ctx context.Context, input CanonicalEpochReviewWithPayload) error {
	if input.PayloadHash.IsZero() || !json.Valid([]byte(input.PayloadRedactedJSON)) || planningBodySHA(input.PayloadRedactedJSON) != input.PayloadHash.String() || invalidStorageHashes(input.Review.AuthorityManifestHash, input.Review.GoodManifestHash, input.Review.ReviewerConfigurationHash, input.Review.FindingsHash) {
		return domain.ErrInvalidRepairRecord
	}
	status := "blocked"
	if input.Review.Cleared {
		status = "cleared"
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var existing int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epoch_reviews WHERE id=?`, input.Review.ID).Scan(&existing)
		if existing == 0 {
			result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros)
				SELECT ?,?,?,?,?,?,?,?,?,?,1,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs e JOIN repair_project_authority_heads h ON h.project_id=e.project_id JOIN repair_candidate_barriers b ON b.epoch_id=e.id AND b.candidate_sha256=? WHERE e.id=? AND e.project_id=? AND e.state='reviewing' AND e.authority_manifest_sha256=? AND e.good_manifest_sha256=? AND h.authority_sha256=?)`, input.Review.ID, input.Review.EpochID, input.Review.CandidateHash, input.Review.ResponseHash, input.Review.DimensionsHash, input.Review.AuthorityManifestHash, input.Review.GoodManifestHash, input.Review.ReviewerConfigurationHash, input.Review.FindingsHash, status, input.Review.ProvenanceHash, micros, input.Review.CandidateHash, input.Review.EpochID, input.Review.ProjectID, input.Review.AuthorityManifestHash, input.Review.GoodManifestHash, input.Review.AuthorityManifestHash)
			if err != nil {
				return repositoryWriteError("record canonical epoch review with payload", err)
			}
			if changed, _ := result.RowsAffected(); changed != 1 {
				return fmt.Errorf("record canonical epoch review with payload freshness: %w", ErrConflict)
			}
		}
		var exact int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epoch_reviews WHERE id=? AND epoch_id=? AND candidate_sha256=? AND response_sha256=? AND dimensions_sha256=? AND authority_manifest_sha256=? AND good_manifest_sha256=? AND reviewer_configuration_sha256=? AND findings_sha256=? AND status=? AND sealed=1 AND provenance_sha256=?`, input.Review.ID, input.Review.EpochID, input.Review.CandidateHash, input.Review.ResponseHash, input.Review.DimensionsHash, input.Review.AuthorityManifestHash, input.Review.GoodManifestHash, input.Review.ReviewerConfigurationHash, input.Review.FindingsHash, status, input.Review.ProvenanceHash).Scan(&exact); err != nil || exact != 1 {
			return fmt.Errorf("record canonical epoch review payload changed replay: %w", ErrConflict)
		}
		result, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_epoch_review_payloads(review_id,payload_sha256,payload_redacted_json,created_at_unix_micros) VALUES(?,?,?,?) ON CONFLICT(review_id) DO NOTHING`, input.Review.ID, input.PayloadHash, input.PayloadRedactedJSON, micros)
		if err != nil {
			return repositoryWriteError("record canonical epoch review payload", err)
		}
		if changed, _ := result.RowsAffected(); changed == 0 {
			var hash, payload string
			if err := tx.sql.QueryRowContext(ctx, `SELECT payload_sha256,payload_redacted_json FROM repair_epoch_review_payloads WHERE review_id=?`, input.Review.ID).Scan(&hash, &payload); err != nil || hash != input.PayloadHash.String() || payload != input.PayloadRedactedJSON {
				return fmt.Errorf("record canonical epoch review payload changed replay: %w", ErrConflict)
			}
		}
		return nil
	})
}

func (repositories *Repositories) LoadPendingBlockedReviewContext(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) (CanonicalEpochReviewWithPayload, error) {
	var out CanonicalEpochReviewWithPayload
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT r.id,r.candidate_sha256,r.response_sha256,r.dimensions_sha256,r.provenance_sha256,r.authority_manifest_sha256,r.good_manifest_sha256,r.reviewer_configuration_sha256,r.findings_sha256,p.payload_sha256,p.payload_redacted_json FROM repair_epoch_reviews r JOIN repair_epoch_review_payloads p ON p.review_id=r.id JOIN repair_epochs e ON e.id=r.epoch_id WHERE r.epoch_id=? AND e.project_id=? AND r.status='blocked' AND r.sealed=1 AND NOT EXISTS(SELECT 1 FROM repair_batches b WHERE b.epoch_id=r.epoch_id AND b.source_review_id=r.id) ORDER BY r.created_at_unix_micros DESC,r.id DESC LIMIT 1`, epochID, projectID).Scan(&out.Review.ID, &out.Review.CandidateHash, &out.Review.ResponseHash, &out.Review.DimensionsHash, &out.Review.ProvenanceHash, &out.Review.AuthorityManifestHash, &out.Review.GoodManifestHash, &out.Review.ReviewerConfigurationHash, &out.Review.FindingsHash, &out.PayloadHash, &out.PayloadRedactedJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load pending blocked review context: %w", ErrNotFound)
	}
	if err != nil {
		return CanonicalEpochReviewWithPayload{}, classify("load pending blocked review context", err)
	}
	out.Review.ProjectID, out.Review.EpochID = projectID, epochID
	if !json.Valid([]byte(out.PayloadRedactedJSON)) || planningBodySHA(out.PayloadRedactedJSON) != out.PayloadHash.String() {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load pending blocked review context: %w", ErrCorrupt)
	}
	return out, nil
}

// LoadCanonicalEpochReviewWithPayloadByID restores the immutable reviewer
// payload that originated a repair batch. Batch contexts intentionally retain
// compact prose; this exact lookup restores typed artifact routing after a
// process restart without asking the reviewer again.
func (repositories *Repositories) LoadCanonicalEpochReviewWithPayloadByID(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, reviewID string) (CanonicalEpochReviewWithPayload, error) {
	if projectID.IsZero() || epochID.IsZero() || strings.TrimSpace(reviewID) == "" {
		return CanonicalEpochReviewWithPayload{}, domain.ErrInvalidRepairRecord
	}
	var out CanonicalEpochReviewWithPayload
	var status string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT r.candidate_sha256,r.response_sha256,r.dimensions_sha256,r.provenance_sha256,r.authority_manifest_sha256,r.good_manifest_sha256,r.reviewer_configuration_sha256,r.findings_sha256,r.status,p.payload_sha256,p.payload_redacted_json FROM repair_epoch_reviews r JOIN repair_epoch_review_payloads p ON p.review_id=r.id JOIN repair_epochs e ON e.id=r.epoch_id WHERE r.id=? AND r.epoch_id=? AND e.project_id=? AND r.sealed=1`, reviewID, epochID, projectID).Scan(&out.Review.CandidateHash, &out.Review.ResponseHash, &out.Review.DimensionsHash, &out.Review.ProvenanceHash, &out.Review.AuthorityManifestHash, &out.Review.GoodManifestHash, &out.Review.ReviewerConfigurationHash, &out.Review.FindingsHash, &status, &out.PayloadHash, &out.PayloadRedactedJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load canonical epoch review payload by id: %w", ErrNotFound)
	}
	if err != nil {
		return CanonicalEpochReviewWithPayload{}, classify("load canonical epoch review payload by id", err)
	}
	out.Review.ID, out.Review.ProjectID, out.Review.EpochID = reviewID, projectID, epochID
	out.Review.Cleared = status == "cleared"
	if (status != "cleared" && status != "blocked") || !json.Valid([]byte(out.PayloadRedactedJSON)) || planningBodySHA(out.PayloadRedactedJSON) != out.PayloadHash.String() {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load canonical epoch review payload by id: %w", ErrCorrupt)
	}
	return out, nil
}

// LoadLatestCanonicalEpochReviewWithPayload restores the latest sealed review
// for an exact candidate, including a cleared review after the epoch has
// advanced to promotable. This is the restart boundary before promotion.
func (repositories *Repositories) LoadLatestCanonicalEpochReviewWithPayload(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID, candidateHash domain.ContentHash) (CanonicalEpochReviewWithPayload, error) {
	if projectID.IsZero() || epochID.IsZero() || candidateHash.IsZero() {
		return CanonicalEpochReviewWithPayload{}, domain.ErrInvalidRepairRecord
	}
	var out CanonicalEpochReviewWithPayload
	var status string
	err := repositories.database.sql.QueryRowContext(ctx, `SELECT r.id,r.response_sha256,r.dimensions_sha256,r.provenance_sha256,r.authority_manifest_sha256,r.good_manifest_sha256,r.reviewer_configuration_sha256,r.findings_sha256,r.status,p.payload_sha256,p.payload_redacted_json FROM repair_epoch_reviews r JOIN repair_epoch_review_payloads p ON p.review_id=r.id JOIN repair_epochs e ON e.id=r.epoch_id WHERE r.epoch_id=? AND e.project_id=? AND r.candidate_sha256=? AND r.sealed=1 ORDER BY r.created_at_unix_micros DESC,r.id DESC LIMIT 1`, epochID, projectID, candidateHash).Scan(&out.Review.ID, &out.Review.ResponseHash, &out.Review.DimensionsHash, &out.Review.ProvenanceHash, &out.Review.AuthorityManifestHash, &out.Review.GoodManifestHash, &out.Review.ReviewerConfigurationHash, &out.Review.FindingsHash, &status, &out.PayloadHash, &out.PayloadRedactedJSON)
	if errors.Is(err, sql.ErrNoRows) {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load latest canonical epoch review payload: %w", ErrNotFound)
	}
	if err != nil {
		return CanonicalEpochReviewWithPayload{}, classify("load latest canonical epoch review payload", err)
	}
	out.Review.ProjectID, out.Review.EpochID, out.Review.CandidateHash = projectID, epochID, candidateHash
	out.Review.Cleared = status == "cleared"
	if status != "cleared" && status != "blocked" {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load latest canonical epoch review payload: %w", ErrCorrupt)
	}
	if !json.Valid([]byte(out.PayloadRedactedJSON)) || planningBodySHA(out.PayloadRedactedJSON) != out.PayloadHash.String() {
		return CanonicalEpochReviewWithPayload{}, fmt.Errorf("load latest canonical epoch review payload: %w", ErrCorrupt)
	}
	return out, nil
}

type PlanningCandidatePayload struct {
	ProjectID                   domain.ProjectID
	StagedRevisionID            domain.StagedRevisionID
	ContentHash, ProvenanceHash domain.ContentHash
	GraphRedactedJSON           string
}

type RepairPlanningTurnBinding struct {
	TurnID                 string
	ProjectID              domain.ProjectID
	EpochID                domain.RepairEpochID
	GroupID                domain.RepairGroupID
	AttemptID              domain.RepairAttemptID
	BaseStagedRevisionID   domain.StagedRevisionID
	OutputStagedRevisionID *domain.StagedRevisionID
	ProvenanceHash         domain.ContentHash
}

func (repositories *Repositories) BindOrLoadRepairPlanningTurn(ctx context.Context, input RepairPlanningTurnBinding) (RepairPlanningTurnBinding, error) {
	if strings.TrimSpace(input.TurnID) == "" || input.ProjectID.IsZero() || input.EpochID.IsZero() || input.GroupID.IsZero() || input.AttemptID.IsZero() || input.BaseStagedRevisionID.IsZero() || input.ProvenanceHash.IsZero() {
		return RepairPlanningTurnBinding{}, domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_planning_turn_bindings(turn_id,epoch_id,group_id,attempt_id,base_staged_revision_id,provenance_sha256,created_at_unix_micros)
		SELECT ?,e.id,g.id,a.id,s.id,?,? FROM repair_epochs e
		JOIN repair_groups g ON g.id=? AND g.epoch_id=e.id
		JOIN repair_group_attempts a ON a.id=? AND a.group_id=g.id
		JOIN repair_staged_revisions s ON s.id=? AND s.epoch_id=e.id AND s.content_sha256=a.base_candidate_sha256
		JOIN planning_phase_turns turn ON turn.id=? AND turn.graph_id=e.graph_id AND turn.repair_review_id IS NOT NULL
		WHERE e.id=? AND e.project_id=? ON CONFLICT(turn_id) DO NOTHING`, input.TurnID, input.ProvenanceHash, micros, input.GroupID, input.AttemptID, input.BaseStagedRevisionID, input.TurnID, input.EpochID, input.ProjectID)
	if err != nil {
		return RepairPlanningTurnBinding{}, repositoryWriteError("bind repair planning turn", err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		var epoch, group, attempt, base, provenance string
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT b.epoch_id,b.group_id,b.attempt_id,b.base_staged_revision_id,b.provenance_sha256 FROM repair_planning_turn_bindings b JOIN repair_epochs e ON e.id=b.epoch_id WHERE b.turn_id=? AND e.project_id=?`, input.TurnID, input.ProjectID).Scan(&epoch, &group, &attempt, &base, &provenance); err != nil || epoch != input.EpochID.String() || group != input.GroupID.String() || attempt != input.AttemptID.String() || base != input.BaseStagedRevisionID.String() || provenance != input.ProvenanceHash.String() {
			return RepairPlanningTurnBinding{}, fmt.Errorf("bind repair planning turn changed replay: %w", ErrConflict)
		}
	}
	if input.OutputStagedRevisionID != nil {
		if err := repositories.AttachOrLoadRepairPlanningTurnOutput(ctx, input.ProjectID, input.TurnID, *input.OutputStagedRevisionID, input.ProvenanceHash); err != nil {
			return RepairPlanningTurnBinding{}, err
		}
	}
	var output sql.NullString
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT o.output_staged_revision_id FROM repair_planning_turn_bindings b LEFT JOIN repair_planning_turn_outputs o ON o.turn_id=b.turn_id JOIN repair_epochs e ON e.id=b.epoch_id WHERE b.turn_id=? AND e.project_id=?`, input.TurnID, input.ProjectID).Scan(&output); err != nil {
		return RepairPlanningTurnBinding{}, classify("load repair planning turn binding", err)
	}
	input.OutputStagedRevisionID = nil
	if output.Valid {
		parsed, err := domain.ParseStagedRevisionID(output.String)
		if err != nil {
			return RepairPlanningTurnBinding{}, fmt.Errorf("load repair planning turn binding: %w", ErrCorrupt)
		}
		input.OutputStagedRevisionID = &parsed
	}
	return input, nil
}

func (repositories *Repositories) AttachOrLoadRepairPlanningTurnOutput(ctx context.Context, projectID domain.ProjectID, turnID string, outputID domain.StagedRevisionID, provenance domain.ContentHash) error {
	if projectID.IsZero() || strings.TrimSpace(turnID) == "" || outputID.IsZero() || provenance.IsZero() {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_planning_turn_outputs(turn_id,output_staged_revision_id,provenance_sha256,created_at_unix_micros) SELECT b.turn_id,s.id,?,? FROM repair_planning_turn_bindings b JOIN repair_epochs e ON e.id=b.epoch_id JOIN repair_staged_revisions s ON s.id=? AND s.epoch_id=b.epoch_id WHERE b.turn_id=? AND e.project_id=? ON CONFLICT(turn_id) DO NOTHING`, provenance, micros, outputID, turnID, projectID)
	if err != nil {
		return repositoryWriteError("attach repair planning turn output", err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		var stored, evidence string
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT o.output_staged_revision_id,o.provenance_sha256 FROM repair_planning_turn_outputs o JOIN repair_planning_turn_bindings b ON b.turn_id=o.turn_id JOIN repair_epochs e ON e.id=b.epoch_id WHERE o.turn_id=? AND e.project_id=?`, turnID, projectID).Scan(&stored, &evidence); err != nil || stored != outputID.String() || evidence != provenance.String() {
			return fmt.Errorf("attach repair planning turn output changed replay: %w", ErrConflict)
		}
	}
	return nil
}

func (repositories *Repositories) RecordPlanningCandidatePayload(ctx context.Context, input PlanningCandidatePayload) error {
	if input.ProjectID.IsZero() || input.StagedRevisionID.IsZero() || invalidStorageHashes(input.ContentHash, input.ProvenanceHash) || !json.Valid([]byte(input.GraphRedactedJSON)) || planningBodySHA(input.GraphRedactedJSON) != input.ContentHash.String() {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_planning_candidate_payloads(staged_revision_id,content_sha256,graph_redacted_json,provenance_sha256,created_at_unix_micros) SELECT s.id,?,?,?,? FROM repair_staged_revisions s JOIN repair_epochs e ON e.id=s.epoch_id WHERE s.id=? AND e.project_id=? AND s.content_sha256=? ON CONFLICT(staged_revision_id) DO NOTHING`, input.ContentHash, input.GraphRedactedJSON, input.ProvenanceHash, micros, input.StagedRevisionID, input.ProjectID, input.ContentHash)
	if err != nil {
		return repositoryWriteError("record planning candidate payload", err)
	}
	if changed, _ := result.RowsAffected(); changed == 0 {
		var content, payload, provenance string
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT content_sha256,graph_redacted_json,provenance_sha256 FROM repair_planning_candidate_payloads WHERE staged_revision_id=?`, input.StagedRevisionID).Scan(&content, &payload, &provenance); err != nil || content != input.ContentHash.String() || payload != input.GraphRedactedJSON || provenance != input.ProvenanceHash.String() {
			return fmt.Errorf("record planning candidate payload replay: %w", ErrConflict)
		}
	}
	return nil
}

func (repositories *Repositories) LoadPlanningCandidatePayload(ctx context.Context, projectID domain.ProjectID, revisionID domain.StagedRevisionID) (PlanningCandidatePayload, error) {
	var out PlanningCandidatePayload
	out.ProjectID = projectID
	out.StagedRevisionID = revisionID
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT p.content_sha256,p.graph_redacted_json,p.provenance_sha256 FROM repair_planning_candidate_payloads p JOIN repair_staged_revisions s ON s.id=p.staged_revision_id JOIN repair_epochs e ON e.id=s.epoch_id WHERE p.staged_revision_id=? AND e.project_id=?`, revisionID, projectID).Scan(&out.ContentHash, &out.GraphRedactedJSON, &out.ProvenanceHash); err != nil {
		return PlanningCandidatePayload{}, classify("load planning candidate payload", err)
	}
	if !json.Valid([]byte(out.GraphRedactedJSON)) || planningBodySHA(out.GraphRedactedJSON) != out.ContentHash.String() {
		return PlanningCandidatePayload{}, fmt.Errorf("load planning candidate payload: %w", ErrCorrupt)
	}
	return out, nil
}

func (repositories *Repositories) RecordCanonicalEpochReview(ctx context.Context, input CanonicalEpochReview) error {
	if invalidStorageHashes(input.AuthorityManifestHash, input.GoodManifestHash, input.ReviewerConfigurationHash, input.FindingsHash) {
		return domain.ErrInvalidRepairRecord
	}
	status := "blocked"
	if input.Cleared {
		status = "cleared"
	}
	var existing, exact int
	if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*),coalesce(sum(CASE WHEN epoch_id=? AND candidate_sha256=? AND response_sha256=? AND dimensions_sha256=? AND authority_manifest_sha256=? AND good_manifest_sha256=? AND reviewer_configuration_sha256=? AND findings_sha256=? AND status=? AND sealed=1 AND provenance_sha256=? THEN 1 ELSE 0 END),0) FROM repair_epoch_reviews WHERE id=?`, input.EpochID, input.CandidateHash, input.ResponseHash, input.DimensionsHash, input.AuthorityManifestHash, input.GoodManifestHash, input.ReviewerConfigurationHash, input.FindingsHash, status, input.ProvenanceHash, input.ID).Scan(&existing, &exact); err != nil {
		return classify("authenticate canonical epoch review replay", err)
	}
	if existing != 0 {
		if exact == 1 {
			return nil
		}
		return fmt.Errorf("record canonical epoch review changed replay: %w", ErrConflict)
	}
	_, micros := repositories.timestamp()
	result, err := repositories.database.sql.ExecContext(ctx, `INSERT INTO repair_epoch_reviews(id,epoch_id,candidate_sha256,response_sha256,dimensions_sha256,authority_manifest_sha256,good_manifest_sha256,reviewer_configuration_sha256,findings_sha256,status,sealed,provenance_sha256,created_at_unix_micros)
	SELECT ?,?,?,?,?,?,?,?,?,?,1,?,? WHERE EXISTS(SELECT 1 FROM repair_epochs e JOIN repair_project_authority_heads h ON h.project_id=e.project_id JOIN repair_candidate_barriers b ON b.epoch_id=e.id AND b.candidate_sha256=? WHERE e.id=? AND e.project_id=? AND e.state='reviewing' AND e.authority_manifest_sha256=? AND e.good_manifest_sha256=? AND h.authority_sha256=?) ON CONFLICT(id) DO NOTHING`, input.ID, input.EpochID, input.CandidateHash, input.ResponseHash, input.DimensionsHash, input.AuthorityManifestHash, input.GoodManifestHash, input.ReviewerConfigurationHash, input.FindingsHash, status, input.ProvenanceHash, micros, input.CandidateHash, input.EpochID, input.ProjectID, input.AuthorityManifestHash, input.GoodManifestHash, input.AuthorityManifestHash)
	if err != nil {
		return repositoryWriteError("record canonical epoch review", err)
	}
	if changed, _ := result.RowsAffected(); changed != 1 {
		var count int
		if err := repositories.database.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_epoch_reviews WHERE id=? AND epoch_id=? AND candidate_sha256=? AND response_sha256=? AND dimensions_sha256=? AND authority_manifest_sha256=? AND good_manifest_sha256=? AND reviewer_configuration_sha256=? AND findings_sha256=? AND status=? AND sealed=1 AND provenance_sha256=?`, input.ID, input.EpochID, input.CandidateHash, input.ResponseHash, input.DimensionsHash, input.AuthorityManifestHash, input.GoodManifestHash, input.ReviewerConfigurationHash, input.FindingsHash, status, input.ProvenanceHash).Scan(&count); err != nil || count != 1 {
			return fmt.Errorf("record canonical epoch review freshness or replay: %w", ErrConflict)
		}
	}
	return nil
}

type PromoteCanonicalRepairEpoch struct {
	ProjectID                  domain.ProjectID
	Promotion                  domain.Promotion
	FinalRevisionID            domain.StagedRevisionID
	SealedReviewID             string
	AuthorityManifestHash      domain.ContentHash
	EnvironmentHash            domain.ContentHash
	ReviewerConfigurationHash  domain.ContentHash
	FindingsHash               domain.ContentHash
	RepairPlanningTurnIDs      []string
	CandidateGraphRedactedJSON string
	CompiledPlanSHA256         string
	CompiledPlanRedactedJSON   string
	CompilePolicyID            string
	CompilePolicySHA256        string
}

func (repositories *Repositories) ListRepairPlanningTurnIDs(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]string, error) {
	bindings, err := repositories.ListRepairPlanningTurnBindings(ctx, projectID, epochID)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(bindings))
	for i := range bindings {
		// Rejected attempts remain durably bound for audit/retry identity, but
		// only accepted attempts have an authenticated staged output and can
		// participate in the promoted candidate lineage.
		if bindings[i].OutputStagedRevisionID != nil {
			ids = append(ids, bindings[i].TurnID)
		}
	}
	return ids, nil
}

func (repositories *Repositories) ListRepairPlanningTurnBindings(ctx context.Context, projectID domain.ProjectID, epochID domain.RepairEpochID) ([]RepairPlanningTurnBinding, error) {
	if projectID.IsZero() || epochID.IsZero() {
		return nil, domain.ErrInvalidRepairRecord
	}
	rows, err := repositories.database.sql.QueryContext(ctx, `SELECT b.turn_id,b.group_id,b.attempt_id,b.base_staged_revision_id,o.output_staged_revision_id,b.provenance_sha256 FROM repair_planning_turn_bindings b LEFT JOIN repair_planning_turn_outputs o ON o.turn_id=b.turn_id JOIN repair_epochs e ON e.id=b.epoch_id JOIN planning_phase_turns turn ON turn.id=b.turn_id WHERE b.epoch_id=? AND e.project_id=? ORDER BY turn.created_at_unix_micros,turn.id`, epochID, projectID)
	if err != nil {
		return nil, classify("list repair planning turns", err)
	}
	defer rows.Close()
	var bindings []RepairPlanningTurnBinding
	for rows.Next() {
		binding := RepairPlanningTurnBinding{ProjectID: projectID, EpochID: epochID}
		var output sql.NullString
		if err := rows.Scan(&binding.TurnID, &binding.GroupID, &binding.AttemptID, &binding.BaseStagedRevisionID, &output, &binding.ProvenanceHash); err != nil {
			return nil, err
		}
		if output.Valid {
			parsed, err := domain.ParseStagedRevisionID(output.String)
			if err != nil {
				return nil, fmt.Errorf("list repair planning turns: %w", ErrCorrupt)
			}
			binding.OutputStagedRevisionID = &parsed
		}
		bindings = append(bindings, binding)
	}
	return bindings, rows.Err()
}

// PromoteOrLoadCanonicalRepairEpoch converges a regenerated promotion ID on
// the immutable epoch/final-revision boundary. PromoteCanonicalRepairEpoch
// performs the full exact-binding authentication for an existing row.
func (repositories *Repositories) PromoteOrLoadCanonicalRepairEpoch(ctx context.Context, input PromoteCanonicalRepairEpoch) (domain.Promotion, error) {
	promotion, err := domain.NewPromotion(input.Promotion)
	if err != nil || input.ProjectID.IsZero() || input.FinalRevisionID.IsZero() {
		return domain.Promotion{}, domain.ErrInvalidRepairRecord
	}
	var stored string
	scanErr := repositories.database.sql.QueryRowContext(ctx, `SELECT p.id FROM repair_promotions p JOIN repair_epochs e ON e.id=p.epoch_id WHERE p.epoch_id=? AND p.final_revision_id=? AND e.project_id=?`, promotion.EpochID, input.FinalRevisionID, input.ProjectID).Scan(&stored)
	if scanErr == nil {
		promotion.ID, _ = domain.ParsePromotionID(stored)
		input.Promotion = promotion
		if err := repositories.PromoteCanonicalRepairEpoch(ctx, input); err != nil {
			return domain.Promotion{}, err
		}
		return promotion, nil
	}
	if !errors.Is(scanErr, sql.ErrNoRows) {
		return domain.Promotion{}, classify("load canonical promotion", scanErr)
	}
	if err := repositories.PromoteCanonicalRepairEpoch(ctx, input); err != nil {
		return domain.Promotion{}, err
	}
	return promotion, nil
}

// PromoteCanonicalRepairEpoch is the canonical single-transaction frontier
// authority primitive. Every manifest, group, lease, finding, lineage, gate,
// review, and frontier predicate is re-read under the same write transaction.
func (repositories *Repositories) PromoteCanonicalRepairEpoch(ctx context.Context, input PromoteCanonicalRepairEpoch) error {
	promotion, err := domain.NewPromotion(input.Promotion)
	compilationSpecified := input.CompiledPlanSHA256 != "" || input.CompiledPlanRedactedJSON != "" || input.CompilePolicyID != "" || input.CompilePolicySHA256 != ""
	compilationComplete := validPlanningSHA(input.CompiledPlanSHA256) && json.Valid([]byte(input.CompiledPlanRedactedJSON)) && cleanStorageID(input.CompilePolicyID) != "" && validPlanningSHA(input.CompilePolicySHA256)
	if err != nil || input.ProjectID.IsZero() || input.FinalRevisionID.IsZero() || strings.TrimSpace(input.SealedReviewID) == "" || invalidStorageHashes(input.AuthorityManifestHash, input.EnvironmentHash, input.ReviewerConfigurationHash, input.FindingsHash) || len(input.RepairPlanningTurnIDs) == 0 || promotion.Status != domain.PromotionStatusPromoted || (input.CandidateGraphRedactedJSON != "" && planningBodySHA(input.CandidateGraphRedactedJSON) != promotion.CandidateHash.String()) || (compilationSpecified && !compilationComplete) {
		return domain.ErrInvalidRepairRecord
	}
	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(tx *Transaction) error {
		var candidatePayload string
		if err := tx.sql.QueryRowContext(ctx, `SELECT graph_redacted_json FROM repair_planning_candidate_payloads WHERE staged_revision_id=? AND content_sha256=?`, input.FinalRevisionID, promotion.CandidateHash).Scan(&candidatePayload); err != nil || !json.Valid([]byte(candidatePayload)) || planningBodySHA(candidatePayload) != promotion.CandidateHash.String() || (input.CandidateGraphRedactedJSON != "" && input.CandidateGraphRedactedJSON != candidatePayload) {
			return fmt.Errorf("promote canonical candidate payload: %w", ErrConflict)
		}
		var replay int
		if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_promotions p JOIN repair_epochs e ON e.id=p.epoch_id JOIN repair_candidate_barriers b ON b.epoch_id=e.id AND b.final_revision_id=p.final_revision_id JOIN repair_epoch_reviews r ON r.id=p.sealed_review_id JOIN planning_graphs graph ON graph.id=e.graph_id JOIN planning_frontier_revisions frontier ON frontier.graph_id=graph.id AND frontier.revision=graph.current_revision WHERE p.id=? AND p.epoch_id=? AND p.expected_frontier_sha256=? AND p.candidate_sha256=? AND p.final_revision_id=? AND p.authority_manifest_sha256=? AND p.sealed_review_id=? AND p.cleared_review_sha256=? AND p.provenance_sha256=? AND p.status='promoted' AND e.project_id=? AND e.state='promoted' AND e.final_revision_id=p.final_revision_id AND b.validation_environment_sha256=? AND r.reviewer_configuration_sha256=? AND r.findings_sha256=? AND frontier.graph_sha256=p.candidate_sha256 AND frontier.graph_redacted_json=?`, promotion.ID, promotion.EpochID, promotion.ExpectedFrontierHash, promotion.CandidateHash, input.FinalRevisionID, input.AuthorityManifestHash, input.SealedReviewID, promotion.ClearedReviewHash, promotion.ProvenanceHash, input.ProjectID, input.EnvironmentHash, input.ReviewerConfigurationHash, input.FindingsHash, candidatePayload).Scan(&replay); err != nil {
			return classify("authenticate canonical promotion replay", err)
		}
		if replay == 1 {
			var storedTurns int
			if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_promotion_turns WHERE promotion_id=?`, promotion.ID).Scan(&storedTurns); err != nil || storedTurns != len(input.RepairPlanningTurnIDs) {
				return fmt.Errorf("authenticate canonical promotion turn replay: %w", ErrConflict)
			}
			for ordinal, turnID := range input.RepairPlanningTurnIDs {
				var matched int
				if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_promotion_turns WHERE promotion_id=? AND turn_id=? AND ordinal=?`, promotion.ID, turnID, ordinal).Scan(&matched); err != nil || matched != 1 {
					return fmt.Errorf("authenticate canonical promotion changed turn: %w", ErrConflict)
				}
			}
			if compilationSpecified {
				var matched int
				if err := tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM planning_frontier_compilations compilation
					JOIN repair_epochs epoch ON epoch.graph_id=compilation.graph_id
					JOIN repair_promotions promotion ON promotion.epoch_id=epoch.id
					WHERE promotion.id=? AND compilation.frontier_revision=(SELECT current_revision FROM planning_graphs WHERE id=epoch.graph_id)
					  AND compilation.compiled_plan_sha256=? AND compilation.compiled_plan_redacted_json=?
					  AND compilation.compile_policy_id=? AND compilation.compile_policy_sha256=?`, promotion.ID,
					input.CompiledPlanSHA256, input.CompiledPlanRedactedJSON, input.CompilePolicyID, input.CompilePolicySHA256).Scan(&matched); err != nil || matched != 1 {
					return fmt.Errorf("authenticate canonical promotion compilation replay: %w", ErrConflict)
				}
			}
			return nil
		}
		var previousPayload string
		if err := tx.sql.QueryRowContext(ctx, `SELECT graph_redacted_json FROM planning_frontier_revisions WHERE graph_id=(SELECT graph_id FROM repair_epochs WHERE id=?) AND revision=(SELECT frontier_revision FROM repair_epochs WHERE id=?)`, promotion.EpochID, promotion.EpochID).Scan(&previousPayload); err != nil {
			return fmt.Errorf("load canonical predecessor payload: %w", ErrConflict)
		}
		var candidateGraph planning.Graph
		if !json.Valid([]byte(previousPayload)) || json.Unmarshal([]byte(candidatePayload), &candidateGraph) != nil || candidateGraph.Validate() != nil {
			return fmt.Errorf("decode canonical planning transition: %w", ErrConflict)
		}
		if compilationSpecified {
			var compiled planning.CompiledPlan
			if json.Unmarshal([]byte(input.CompiledPlanRedactedJSON), &compiled) != nil {
				return fmt.Errorf("decode canonical planning compilation: %w", ErrConflict)
			}
			compiled.CanonicalJSON = []byte(input.CompiledPlanRedactedJSON)
			if compiled.PlanSHA256 != input.CompiledPlanSHA256 || compiled.CompilePolicyID != input.CompilePolicyID || compiled.CompilePolicySHA256 != input.CompilePolicySHA256 || compiled.GraphID != candidateGraph.ID || compiled.GraphRevision != candidateGraph.Revision || compiled.RepositoryRevision != candidateGraph.RepositoryRevision || planning.ValidateCompiledPlanEncoding(compiled) != nil {
				return fmt.Errorf("authenticate canonical planning compilation: %w", ErrConflict)
			}
		}
		seenTurns := map[string]struct{}{}
		for _, turnID := range input.RepairPlanningTurnIDs {
			if strings.TrimSpace(turnID) == "" {
				return domain.ErrInvalidRepairRecord
			}
			if _, ok := seenTurns[turnID]; ok {
				return domain.ErrInvalidRepairRecord
			}
			seenTurns[turnID] = struct{}{}
			var phase, baseRevisionID, baseKind, baseHash, outputRevisionID, outputHash string
			if err := tx.sql.QueryRowContext(ctx, `SELECT turn.phase,b.base_staged_revision_id,s.revision_kind,s.content_sha256,attached.output_staged_revision_id,o.content_sha256 FROM planning_phase_turns turn JOIN repair_planning_turn_bindings b ON b.turn_id=turn.id AND b.epoch_id=? JOIN repair_planning_turn_outputs attached ON attached.turn_id=b.turn_id JOIN repair_staged_revisions s ON s.id=b.base_staged_revision_id AND s.epoch_id=b.epoch_id JOIN repair_staged_revisions o ON o.id=attached.output_staged_revision_id AND o.epoch_id=b.epoch_id WHERE turn.id=? AND turn.graph_id=(SELECT graph_id FROM repair_epochs WHERE id=?) AND turn.state='responded' AND turn.decode_result='accepted' AND turn.semantic_result='accepted' AND turn.repair_review_id IS NOT NULL`, promotion.EpochID, turnID, promotion.EpochID).Scan(&phase, &baseRevisionID, &baseKind, &baseHash, &outputRevisionID, &outputHash); err != nil {
				return fmt.Errorf("authenticate repair planning turn: %w", ErrConflict)
			}
			basePayload := previousPayload
			if baseKind != "root" {
				if err := tx.sql.QueryRowContext(ctx, `SELECT graph_redacted_json FROM repair_planning_candidate_payloads WHERE staged_revision_id=? AND content_sha256=?`, baseRevisionID, baseHash).Scan(&basePayload); err != nil {
					return fmt.Errorf("load repair planning staged base: %w", ErrConflict)
				}
			}
			var baseGraph planning.Graph
			outputPayload := candidatePayload
			if outputRevisionID != input.FinalRevisionID.String() {
				if err := tx.sql.QueryRowContext(ctx, `SELECT graph_redacted_json FROM repair_planning_candidate_payloads WHERE staged_revision_id=? AND content_sha256=?`, outputRevisionID, outputHash).Scan(&outputPayload); err != nil {
					return fmt.Errorf("load repair planning staged output: %w", ErrConflict)
				}
			}
			var outputGraph planning.Graph
			if json.Unmarshal([]byte(basePayload), &baseGraph) != nil || json.Unmarshal([]byte(outputPayload), &outputGraph) != nil || planningBodySHA(basePayload) != baseHash || planningBodySHA(outputPayload) != outputHash || planning.ValidateTransition(baseGraph, outputGraph, planning.PhaseKind(phase)) != nil {
				return fmt.Errorf("validate canonical repair transition: %w", ErrConflict)
			}
			var outputInFinalLineage int
			if err := tx.sql.QueryRowContext(ctx, `WITH RECURSIVE integration_lineage(revision_id) AS (
				SELECT ?
				UNION
				SELECT inputs.input_revision_id
				FROM integration_lineage lineage
				JOIN repair_stage_integrations integration ON integration.output_revision_id=lineage.revision_id AND integration.epoch_id=?
				JOIN repair_stage_integration_inputs inputs ON inputs.integration_id=integration.id
			) SELECT count(*) FROM integration_lineage WHERE revision_id=?`, input.FinalRevisionID, promotion.EpochID, outputRevisionID).Scan(&outputInFinalLineage); err != nil || outputInFinalLineage != 1 {
				return fmt.Errorf("repair planning turn output absent from final integration lineage: %w", ErrConflict)
			}
		}
		var promotableTurns int
		_ = tx.sql.QueryRowContext(ctx, `SELECT count(*) FROM repair_planning_turn_bindings binding
			JOIN repair_planning_turn_outputs output ON output.turn_id=binding.turn_id
			JOIN planning_phase_turns turn ON turn.id=binding.turn_id
			WHERE binding.epoch_id=? AND turn.graph_id=(SELECT graph_id FROM repair_epochs WHERE id=?)
			AND turn.predecessor_revision=(SELECT frontier_revision FROM repair_epochs WHERE id=?)
			AND turn.state='responded' AND turn.decode_result='accepted' AND turn.semantic_result='accepted' AND turn.repair_review_id IS NOT NULL`, promotion.EpochID, promotion.EpochID, promotion.EpochID).Scan(&promotableTurns)
		if promotableTurns != len(input.RepairPlanningTurnIDs) {
			return fmt.Errorf("consume canonical repair planning turns: %w", ErrConflict)
		}
		var graphID string
		var frontier uint64
		var state, expected, manifestID, authority, good, oracle string
		if err := tx.sql.QueryRowContext(ctx, `SELECT graph_id,frontier_revision,state,expected_frontier_sha256,authority_manifest_id,authority_manifest_sha256,good_manifest_sha256,oracle_manifest_sha256 FROM repair_epochs WHERE id=? AND project_id=?`, promotion.EpochID, input.ProjectID).Scan(&graphID, &frontier, &state, &expected, &manifestID, &authority, &good, &oracle); err != nil || state != "promotable" || expected != promotion.ExpectedFrontierHash.String() || authority != input.AuthorityManifestHash.String() {
			return fmt.Errorf("promote canonical epoch state: %w", ErrConflict)
		}
		var currentManifest string
		if err := tx.sql.QueryRowContext(ctx, `SELECT manifest_id FROM repair_project_authority_heads WHERE project_id=? AND authority_sha256=?`, input.ProjectID, input.AuthorityManifestHash).Scan(&currentManifest); err != nil || currentManifest != manifestID {
			return fmt.Errorf("promote canonical authority freshness: %w", domain.ErrStaleAuthority)
		}
		var unmet int
		if err := tx.sql.QueryRowContext(ctx, `SELECT
	(CASE WHEN EXISTS(SELECT 1 FROM repair_project_authority_heads WHERE project_id=? AND authority_sha256=?) THEN 0 ELSE 1 END)+
	(CASE WHEN EXISTS(SELECT 1 FROM repair_groups WHERE epoch_id=?) THEN 0 ELSE 1 END)+
	(SELECT count(*) FROM repair_groups WHERE epoch_id=? AND state<>'complete')+
	(SELECT count(*) FROM repair_mutation_leases WHERE epoch_id=? AND released_at_unix_micros IS NULL)+
		(SELECT count(*) FROM repair_findings f WHERE f.epoch_id=? AND f.disposition='open' AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)<>'staged-closed')+
	(CASE WHEN EXISTS(SELECT 1 FROM repair_candidate_barriers b JOIN repair_staged_revisions s ON s.id=b.final_revision_id JOIN repair_stage_integrations i ON i.output_revision_id=s.id AND i.epoch_id=b.epoch_id WHERE b.epoch_id=? AND b.final_revision_id=? AND b.candidate_sha256=? AND b.authority_manifest_sha256=? AND b.oracle_manifest_sha256=? AND b.validation_environment_sha256=? AND s.epoch_id=b.epoch_id AND s.content_sha256=b.candidate_sha256 AND s.epoch_root_sha256=? AND s.canonical_final=1 AND s.revision_kind='integration') THEN 0 ELSE 1 END)+
	(CASE WHEN EXISTS(WITH RECURSIVE lineage(id,parent_revision_id,revision_kind) AS (SELECT id,parent_revision_id,revision_kind FROM repair_staged_revisions WHERE id=? AND epoch_id=? UNION ALL SELECT p.id,p.parent_revision_id,p.revision_kind FROM repair_staged_revisions p JOIN lineage child ON p.id=child.parent_revision_id WHERE p.epoch_id=?) SELECT 1 FROM lineage WHERE revision_kind='root' AND parent_revision_id IS NULL) THEN 0 ELSE 1 END)+
	(CASE WHEN EXISTS(SELECT 1 FROM repair_epoch_reviews r JOIN repair_gate_results g ON g.review_id=r.id JOIN repair_candidate_barriers b ON b.epoch_id=r.epoch_id AND b.candidate_sha256=r.candidate_sha256 WHERE r.id=? AND r.epoch_id=? AND r.candidate_sha256=? AND r.response_sha256=? AND r.authority_manifest_sha256=? AND r.good_manifest_sha256=? AND r.reviewer_configuration_sha256=? AND r.findings_sha256=? AND r.status='cleared' AND r.sealed=1 AND g.gate_level=9 AND g.passed=1 AND g.group_id IS NULL AND g.attempt_id IS NULL AND g.candidate_sha256=r.candidate_sha256 AND g.authority_manifest_sha256=r.authority_manifest_sha256 AND g.oracle_manifest_sha256=b.oracle_manifest_sha256 AND g.validation_environment_sha256=b.validation_environment_sha256) THEN 0 ELSE 1 END)`, input.ProjectID, input.AuthorityManifestHash, promotion.EpochID, promotion.EpochID, promotion.EpochID, promotion.EpochID, promotion.EpochID, input.FinalRevisionID, promotion.CandidateHash, input.AuthorityManifestHash, oracle, input.EnvironmentHash, promotion.ExpectedFrontierHash, input.FinalRevisionID, promotion.EpochID, promotion.EpochID, input.SealedReviewID, promotion.EpochID, promotion.CandidateHash, promotion.ClearedReviewHash, input.AuthorityManifestHash, good, input.ReviewerConfigurationHash, input.FindingsHash).Scan(&unmet); err != nil {
			return classify("check canonical promotion", err)
		}
		if unmet != 0 {
			return fmt.Errorf("promote canonical epoch barriers: %w", ErrConflict)
		}
		candidateRevision := candidateGraph.Revision
		if candidateRevision <= frontier {
			return fmt.Errorf("promote canonical candidate revision: %w", ErrConflict)
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO planning_frontier_revisions(graph_id,revision,predecessor_revision,graph_sha256,graph_redacted_json,created_at_unix_micros) VALUES(?,?,?,?,?,?)`, graphID, candidateRevision, frontier, promotion.CandidateHash, candidatePayload, micros); err != nil {
			return repositoryWriteError("record canonical promoted frontier", err)
		}
		if compilationSpecified {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO planning_frontier_compilations(
				graph_id,frontier_revision,compiled_plan_sha256,compiled_plan_redacted_json,compile_policy_id,compile_policy_sha256,created_at_unix_micros
			) VALUES(?,?,?,?,?,?,?)`, graphID, candidateRevision, input.CompiledPlanSHA256, input.CompiledPlanRedactedJSON, input.CompilePolicyID, input.CompilePolicySHA256, micros); err != nil {
				return repositoryWriteError("record canonical promoted compilation", err)
			}
		}
		nextState := "planning"
		if compilationSpecified {
			nextState = "awaiting-final-review"
		}
		result, err := tx.sql.ExecContext(ctx, `UPDATE planning_graphs SET current_revision=?,state=?,updated_at_unix_micros=? WHERE id=? AND current_revision=? AND EXISTS(SELECT 1 FROM planning_frontier_revisions WHERE graph_id=? AND revision=? AND graph_sha256=?)`, candidateRevision, nextState, micros, graphID, frontier, graphID, frontier, promotion.ExpectedFrontierHash)
		if err != nil {
			return repositoryWriteError("promote canonical frontier CAS", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("promote canonical frontier CAS: %w", ErrStaleRevision)
		}
		for _, turnID := range input.RepairPlanningTurnIDs {
			turnResult, err := tx.sql.ExecContext(ctx, `UPDATE planning_phase_turns SET state='accepted',accepted_revision=?,updated_at_unix_micros=? WHERE id=? AND graph_id=? AND predecessor_revision=? AND state='responded' AND decode_result='accepted' AND semantic_result='accepted'`, candidateRevision, micros, turnID, graphID, frontier)
			if err != nil {
				return repositoryWriteError("consume repair planning turn", err)
			}
			if changed, _ := turnResult.RowsAffected(); changed != 1 {
				return fmt.Errorf("consume repair planning turn: %w", ErrConflict)
			}
		}
		if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_promotions(id,epoch_id,expected_frontier_sha256,candidate_sha256,final_revision_id,authority_manifest_sha256,sealed_review_id,cleared_review_sha256,provenance_sha256,status,created_at_unix_micros) VALUES(?,?,?,?,?,?,?,?,?,'promoted',?)`, promotion.ID, promotion.EpochID, promotion.ExpectedFrontierHash, promotion.CandidateHash, input.FinalRevisionID, input.AuthorityManifestHash, input.SealedReviewID, promotion.ClearedReviewHash, promotion.ProvenanceHash, micros); err != nil {
			return repositoryWriteError("record canonical promotion", err)
		}
		for ordinal, turnID := range input.RepairPlanningTurnIDs {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_promotion_turns(promotion_id,turn_id,ordinal) VALUES(?,?,?)`, promotion.ID, turnID, ordinal); err != nil {
				return repositoryWriteError("record canonical promotion turn", err)
			}
		}
		rows, err := tx.sql.QueryContext(ctx, `SELECT f.id,(SELECT max(sequence) FROM repair_finding_dispositions d WHERE d.finding_id=f.id) FROM repair_findings f WHERE f.epoch_id=? AND (SELECT d.to_disposition FROM repair_finding_dispositions d WHERE d.finding_id=f.id ORDER BY d.sequence DESC LIMIT 1)='staged-closed'`, promotion.EpochID)
		if err != nil {
			return err
		}
		var closures [][2]any
		for rows.Next() {
			var id string
			var sequence int
			if err := rows.Scan(&id, &sequence); err != nil {
				rows.Close()
				return err
			}
			closures = append(closures, [2]any{id, sequence})
		}
		rows.Close()
		for _, closure := range closures {
			if _, err := tx.sql.ExecContext(ctx, `INSERT INTO repair_finding_dispositions(finding_id,sequence,from_disposition,to_disposition,patch_proposal_id,gate_result_id,evidence_sha256,created_at_unix_micros) VALUES(?,?,'staged-closed','committed-closed',NULL,NULL,?,?)`, closure[0], closure[1].(int)+1, promotion.ProvenanceHash, micros); err != nil {
				return repositoryWriteError("commit repair finding closure", err)
			}
		}
		result, err = tx.sql.ExecContext(ctx, `UPDATE repair_epochs SET state='promoted',final_revision_id=?,updated_at_unix_micros=? WHERE id=? AND state='promotable'`, input.FinalRevisionID, micros, promotion.EpochID)
		if err != nil {
			return repositoryWriteError("mark canonical epoch promoted", err)
		}
		if changed, _ := result.RowsAffected(); changed != 1 {
			return fmt.Errorf("mark canonical epoch promoted: %w", ErrStaleRevision)
		}
		var sequence int
		_ = tx.sql.QueryRowContext(ctx, `SELECT coalesce(max(sequence),0)+1 FROM repair_epoch_state_history WHERE epoch_id=?`, promotion.EpochID).Scan(&sequence)
		_, err = tx.sql.ExecContext(ctx, `INSERT INTO repair_epoch_state_history(epoch_id,sequence,from_state,to_state,reason_sha256,created_at_unix_micros) VALUES(?,?,'promotable','promoted',?,?)`, promotion.EpochID, sequence, promotion.ProvenanceHash, micros)
		return repositoryWriteError("record canonical epoch promotion state", err)
	})
}

// maximumAbandonedAttemptRows bounds how many abandoned attempts one recovery
// pass will reconcile in a single transaction (PIPE-148g).
//
// Every abandoned attempt costs four writes, all inside one transaction, so an
// unbounded set is both an unbounded read and an unbounded transaction. The
// bound is far above any plausible concurrency -- an epoch would need a
// thousand simultaneously-running attempts to reach it -- and exceeding it is
// reported rather than silently truncated, because a partial recovery that
// looked complete would leave attempts running that nothing would reconcile.
const maximumAbandonedAttemptRows = 1_000

func loadCanonicalFindingSurfaceIDs(ctx context.Context, tx *Transaction, findingID domain.FindingID) ([]domain.CanonicalSurfaceID, error) {
	rows, err := tx.sql.QueryContext(ctx, `SELECT surface_id FROM repair_canonical_finding_surfaces WHERE finding_id=? ORDER BY ordinal`, findingID)
	if err != nil {
		return nil, classify("load canonical finding surfaces", err)
	}
	defer func() { _ = rows.Close() }()
	result := []domain.CanonicalSurfaceID{}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return nil, classify("load canonical finding surfaces", err)
		}
		id, parseErr := domain.ParseCanonicalSurfaceID(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("load canonical finding surfaces: %w", ErrCorrupt)
		}
		result = append(result, id)
	}
	if len(result) == 0 {
		return nil, fmt.Errorf("load canonical finding surfaces: %w", ErrNotFound)
	}
	return result, nil
}
