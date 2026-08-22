//go:build integration

package storage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/migrations"
)

// TestPIPE045a_PipelineStageWidenMigrationSurvivesRowsFromTheOldNumbering is
// the heavy migration test PIPE-045a's ticket asks for: rows written under
// the OLD stage_number bound, before migration 000082 widens it, must still
// read correctly -- by name -- once the migration has run.
//
// It follows the same shape TestMigrationsSurviveADatabaseThatHasRows
// established for table rebuilds: migrate to the version immediately before
// the rebuild, seed real rows with raw SQL matching that exact schema, then
// migrate the rest and prove the rows survived. This test additionally
// closes the loop PIPE-045's own retro identified as the actual hazard: it
// is not enough for the ROW to survive a rebuild; pipeline.ClassifyDecline
// reading that surviving row by its NAME must still agree with what the
// stage has always meant, even when the row's persisted NUMBER is
// simulated as stale (as it would be after a real renumber).
func TestPIPE045a_PipelineStageWidenMigrationSurvivesRowsFromTheOldNumbering(t *testing.T) {
	ctx := t.Context()
	all, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}
	const widenMigration = 82
	if len(all) <= widenMigration ||
		all[widenMigration].Descriptor.Name != "000082_pipeline_stage_records_widen_for_renumber.sql" {
		t.Fatalf("migration %d is not the pipeline stage widen migration this test covers: %#v",
			widenMigration, all)
	}
	var upToWiden []migrations.Source
	for _, source := range all {
		if source.Descriptor.Number < widenMigration {
			upToWiden = append(upToWiden, source)
		}
	}
	if len(upToWiden) != widenMigration {
		t.Fatalf("expected exactly %d migrations before the widen, got %d", widenMigration, len(upToWiden))
	}

	directory := t.TempDir()
	database := openMigrationTestDatabase(t)
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), upToWiden)); err != nil {
		t.Fatalf("migrate to immediately before the widen: %v", err)
	}

	// A real, validly-formed task id: domain.TaskID rejects an arbitrary
	// string (ParseTaskID enforces the "tsk_" + UUIDv7 shape), so every SQL
	// literal below is built from this generated id's own text rather than a
	// hand-written placeholder that the Go-side read at the end of this test
	// could not be constructed from.
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatalf("generate a task id: %v", err)
	}
	taskIDText := taskID.String()

	// Minimum parent chain a pipeline_stage_records row's task_id FK needs,
	// under the OLD (pre-widen) schema this migration is about to rebuild.
	seed := [][2]string{
		{`INSERT INTO projects (id, name, created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('prj-pipe045a', 'pipe045a', 1, 1)`, "project"},
		{`INSERT INTO repositories (id, project_id, canonical_path, git_identity,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('rep-pipe045a', 'prj-pipe045a', '/tmp/pipe045a', 'git-pipe045a', 1, 1)`, "repository"},
		{`INSERT INTO threads (id, project_id, repository_id, title,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('thr-pipe045a', 'prj-pipe045a', 'rep-pipe045a', 'pipe045a', 1, 1)`, "thread"},
		{fmt.Sprintf(`INSERT INTO tasks (id, thread_id, repository_id, state, policy_preset,
		   reasoning_effort, risk_level, required_assurance, idempotency_key,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('%s', 'thr-pipe045a', 'rep-pipe045a', 'draft', 'correctness',
		   'standard', 'routine', 'contract-checked', 'idem-pipe045a', 1, 1)`, taskIDText), "task"},
		// The row this test is about: written as if under an OLD numbering
		// where "atom-optimization" was recorded under stage_number 7. Under
		// the flow's CURRENT numbering, 7 belongs to a different stage
		// entirely (atom-case-synthesis) -- exactly what a real renumber
		// does to a persisted number, simulated here without touching Flow
		// itself. The NAME is what RecordPipelineStageResult would have
		// baked onto this row at write time, and it never changes.
		{fmt.Sprintf(`INSERT INTO pipeline_stage_records (
		    id, task_id, run_id, attempt, stage_number, stage_name, state,
		    gate_redacted, detail_redacted, evidence_json,
		    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
		    rationale_code, decision_rationale_redacted, decision_actor,
		    candidate_model, verification_method, evidence_source,
		    assurance_strength, independence, claims_json,
		    reproducibility_json, telemetry_schema_version
		  ) VALUES (
		    'stg-pipe045a-old', '%s', NULL, 1, 7, 'atom-optimization', 'skipped',
		    'the shipped atom carries a time and space bound', 'no rewrite performed', '{}',
		    1000, 2000, 1,
		    'historical-unknown', 'no rewrite is performed on this run', 'unknown',
		    '', 'unknown', 'unknown',
		    'none', 'unknown', '[]',
		    '{}', 0
		  )`, taskIDText), "pre-widen pipeline stage row"},
	}
	for _, statement := range seed {
		if _, err := database.sql.ExecContext(ctx, statement[0]); err != nil {
			t.Fatalf("seed %s: %v", statement[1], err)
		}
	}

	// The old bound is still enforced immediately before the widen: a
	// stage_number past 64 must still be refused, or this test is not
	// actually exercising a widen at all.
	if _, err := database.sql.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO pipeline_stage_records (
		    id, task_id, run_id, attempt, stage_number, stage_name, state,
		    gate_redacted, detail_redacted, evidence_json,
		    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
		    rationale_code, decision_rationale_redacted, decision_actor,
		    candidate_model, verification_method, evidence_source,
		    assurance_strength, independence, claims_json,
		    reproducibility_json, telemetry_schema_version
		  ) VALUES (
		    'stg-pipe045a-toolarge', '%s', NULL, 1, 100, 'future-stage', 'skipped',
		    'gate', 'detail', '{}', 1000, 2000, 1,
		    'historical-unknown', 'detail', 'unknown', '', 'unknown', 'unknown',
		    'none', 'unknown', '[]', '{}', 0
		  )`, taskIDText)); err == nil {
		t.Fatal("stage_number 100 was accepted before the widen migration ran; " +
			"fixture assumption broke")
	}

	// The rest of the catalog, over rows -- specifically, migration 82 itself.
	var throughWiden []migrations.Source
	for _, source := range all {
		if source.Descriptor.Number <= widenMigration {
			throughWiden = append(throughWiden, source)
		}
	}
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), throughWiden)); err != nil {
		t.Fatalf("migrate the widen over an existing row: %v", err)
	}

	// The row survived the rebuild, unchanged.
	var stageNumber int
	var stageName, state, decisionRationale string
	if err := database.sql.QueryRowContext(ctx, `
		SELECT stage_number, stage_name, state, decision_rationale_redacted
		FROM pipeline_stage_records WHERE id = 'stg-pipe045a-old'`,
	).Scan(&stageNumber, &stageName, &state, &decisionRationale); err != nil {
		t.Fatalf("the seeded row did not survive the widen migration: %v", err)
	}
	if stageNumber != 7 || stageName != "atom-optimization" || state != "skipped" {
		t.Fatalf("row after migration = (stage_number=%d, stage_name=%q, state=%q), "+
			"want (7, %q, %q) unchanged", stageNumber, stageName, state,
			"atom-optimization", "skipped")
	}
	if decisionRationale != "no rewrite is performed on this run" {
		t.Fatalf("decision_rationale_redacted after migration = %q, unchanged column lost its value",
			decisionRationale)
	}

	// The bound genuinely widened: a stage_number the old 1-64 CHECK would
	// have refused is now accepted, and a number far outside even the new
	// bound is still refused (the constraint still bounds SOMETHING).
	if _, err := database.sql.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO pipeline_stage_records (
		    id, task_id, run_id, attempt, stage_number, stage_name, state,
		    gate_redacted, detail_redacted, evidence_json,
		    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
		    rationale_code, decision_rationale_redacted, decision_actor,
		    candidate_model, verification_method, evidence_source,
		    assurance_strength, independence, claims_json,
		    reproducibility_json, telemetry_schema_version
		  ) VALUES (
		    'stg-pipe045a-widened', '%s', NULL, 2, 100, 'future-stage', 'skipped',
		    'gate', 'detail', '{}', 1000, 2000, 1,
		    'historical-unknown', 'detail', 'unknown', '', 'unknown', 'unknown',
		    'none', 'unknown', '[]', '{}', 0
		  )`, taskIDText)); err != nil {
		t.Fatalf("stage_number 100 was refused after the widen migration ran: %v", err)
	}
	if _, err := database.sql.ExecContext(ctx, fmt.Sprintf(`
		INSERT INTO pipeline_stage_records (
		    id, task_id, run_id, attempt, stage_number, stage_name, state,
		    gate_redacted, detail_redacted, evidence_json,
		    started_at_unix_micros, finished_at_unix_micros, elapsed_measured,
		    rationale_code, decision_rationale_redacted, decision_actor,
		    candidate_model, verification_method, evidence_source,
		    assurance_strength, independence, claims_json,
		    reproducibility_json, telemetry_schema_version
		  ) VALUES (
		    'stg-pipe045a-toobig', '%s', NULL, 3, 999, 'nonexistent', 'skipped',
		    'gate', 'detail', '{}', 1000, 2000, 1,
		    'historical-unknown', 'detail', 'unknown', '', 'unknown', 'unknown',
		    'none', 'unknown', '[]', '{}', 0
		  )`, taskIDText)); err == nil {
		t.Fatal("stage_number 999 was accepted after the widen migration ran; " +
			"the CHECK constraint no longer bounds anything")
	}

	// The immutability guard the migration rebuilt survived it too: an
	// UPDATE against the surviving row must still abort.
	if _, err := database.sql.ExecContext(ctx, `
		UPDATE pipeline_stage_records SET state = 'satisfied' WHERE id = 'stg-pipe045a-old'`,
	); err == nil {
		t.Fatal("an UPDATE against a pipeline stage row succeeded after the widen " +
			"migration; the immutable_update trigger did not survive the rebuild")
	}

	// Bring the schema the rest of the way to head before using the real
	// repository API below: later migrations (e.g. 000086's evidence_level
	// column) are columns ListPipelineStages' own SELECT names
	// unconditionally, so reading through it against a database frozen at
	// 82 -- correct for the widen assertions above, which only ever touched
	// columns migration 82 itself owns -- would fail on a column that
	// simply does not exist yet at that version. The row under test is
	// untouched by any of these later migrations (none of them rewrite
	// pipeline_stage_records rows), so this does not weaken anything the
	// widen-specific assertions above already proved.
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), all)); err != nil {
		t.Fatalf("migrate the rest of the catalog after the widen: %v", err)
	}

	// THE ACTUAL POINT: read the surviving row back through the real
	// repository API, exactly as classifySkipAuditEntry does in production,
	// and classify it BY NAME. The row's persisted stage_number (7) means a
	// different stage entirely under the flow's current numbering -- if
	// anything downstream still classified by number, this would either
	// silently disagree with the row's own name or misresolve to
	// atom-case-synthesis's classification instead of atom-optimization's.
	repositories, err := NewRepositories(database, func() time.Time { return time.Unix(0, 0).UTC() })
	if err != nil {
		t.Fatalf("build repositories over the migrated database: %v", err)
	}
	records, err := repositories.ListPipelineStages(ctx, taskID, 1)
	if err != nil {
		t.Fatalf("list pipeline stages: %v", err)
	}
	var found *PipelineStageRecord
	for index := range records {
		if records[index].Name == "atom-optimization" {
			found = &records[index]
			break
		}
	}
	if found == nil {
		t.Fatalf("the migrated row was not returned by ListPipelineStages: %#v", records)
	}
	if found.Stage != 7 {
		t.Fatalf("the row's persisted stage number changed across the migration: got %d, want 7",
			found.Stage)
	}

	class, ticket := pipeline.ClassifyDecline(found.Name, found.State)
	if class != pipeline.DeclinePrincipled {
		t.Fatalf("ClassifyDecline(%q, %q) = %q, want %q -- the rekey by name must "+
			"give atom-optimization's real classification regardless of its stale "+
			"persisted stage_number", found.Name, found.State, class, pipeline.DeclinePrincipled)
	}
	if ticket != "PIPE-010" {
		t.Fatalf("ClassifyDecline(%q, %q) ticket = %q, want %q", found.Name, found.State, ticket, "PIPE-010")
	}

	// Contrast: had a reader classified this row by its STALE persisted
	// number (7) against today's table instead of by name, it would have
	// resolved to a completely different stage (atom-case-synthesis, which
	// carries no principled-decline ticket of its own) -- reproducing
	// exactly the "name and reason disagree" hazard PIPE-045a exists to
	// close. This is asserted directly, against the real Checks table, so a
	// regression that goes back to keying by number would fail this
	// assertion rather than only failing to notice a discrepancy.
	imposterStage, ok := pipeline.StageByNumber(pipeline.Number(found.Stage))
	if !ok {
		t.Fatalf("stage number %d is not declared in the current flow; fixture assumption broke", found.Stage)
	}
	if imposterStage.Name == found.Name {
		t.Fatalf("fixture assumption broke: stage number %d still means %q today, "+
			"so this no longer simulates a renumber", found.Stage, found.Name)
	}
	imposterClass, imposterTicket := pipeline.ClassifyDecline(imposterStage.Name, found.State)
	if imposterClass == class && imposterTicket == ticket {
		t.Fatalf("the imposter stage %q classified identically to %q (%q, %q); "+
			"this fixture no longer demonstrates a disagreement a number-keyed "+
			"reader would have produced", imposterStage.Name, found.Name, imposterClass, imposterTicket)
	}
}
