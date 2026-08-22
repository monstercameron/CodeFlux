//go:build integration

package storage

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"codeflux.dev/codeflux/migrations"
)

// PIPE-147s. STRICT is a repository convention, and until migration 000079 it
// was a convention with two silent exceptions: atom_implementations (000044)
// and project_lesson_key_observations (000047). Both store content-addressed
// identity and immutable history, so a silently coerced value there is the
// most expensive kind.
//
// These tests do three separate jobs, and the separation is deliberate:
//
//   - the convention test enumerates the schema so a table added WITHOUT
//     STRICT fails here rather than becoming the third exception;
//   - the upgrade test proves the rebuild preserves rows, including the
//     self-referencing supersedes chain, which is the case an empty database
//     cannot exercise;
//   - the behaviour tests prove the rebuilt tables kept the triggers that went
//     down with them, including the one on ANOTHER table that names
//     atom_implementations.

// declaredStrict reports whether one stored CREATE TABLE statement carries the
// STRICT table option.
//
// The option list sits after the table's closing parenthesis, and it is the
// only part of the statement that may contain the keyword as an option rather
// than as, say, a column name or a comment. The table's closing parenthesis is
// the last one in the statement, because the options that may follow it --
// STRICT and WITHOUT ROWID, in either order -- contain no parentheses of their
// own. Matching the tail rather than the whole statement is what keeps
// `STRICT, WITHOUT ROWID` and a stray mention inside a CHECK from being
// confused with each other.
func declaredStrict(ddl string) bool {
	closing := strings.LastIndex(ddl, ")")
	if closing < 0 {
		return false
	}
	for _, option := range strings.Split(strings.ToUpper(ddl[closing+1:]), ",") {
		if strings.TrimSpace(strings.TrimRight(strings.TrimSpace(option), ";")) == "STRICT" {
			return true
		}
	}
	return false
}

// nonStrictApplicationTables returns the names of every application table in
// an already-migrated database whose stored DDL is not STRICT, sorted.
//
// sqlite_schema.sql preserves the exact CREATE statement, so the STRICT
// keyword is observable there; SQLite exposes no pragma that reports it.
func nonStrictApplicationTables(t *testing.T, database *Database) []string {
	t.Helper()
	rows, err := database.sql.QueryContext(
		context.Background(),
		`SELECT name, sql FROM sqlite_schema
		  WHERE type = 'table'
		    AND name NOT LIKE 'sqlite_%'
		  ORDER BY name`,
	)
	if err != nil {
		t.Fatalf("read schema: %v", err)
	}
	defer rows.Close()
	var lax []string
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			t.Fatalf("scan schema row: %v", err)
		}
		if !declaredStrict(ddl) {
			lax = append(lax, name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("iterate schema: %v", err)
	}
	sort.Strings(lax)
	return lax
}

func migrateToHead(t *testing.T) *Database {
	t.Helper()
	database := openMigrationTestDatabase(t)
	if _, err := database.Migrate(
		context.Background(),
		migrationTestOptions(filepath.Join(t.TempDir(), "backups"), nil),
	); err != nil {
		t.Fatalf("migrate to head: %v", err)
	}
	return database
}

// TestPIPE147s_EveryApplicationTableIsStrict is the convention ratchet. It
// names no table, so it keeps holding as the schema grows.
func TestPIPE147s_EveryApplicationTableIsStrict(t *testing.T) {
	lax := nonStrictApplicationTables(t, migrateToHead(t))
	if len(lax) != 0 {
		t.Fatalf("tables without STRICT: %v\n"+
			"Every application table must be STRICT. Migration 000079 removed the "+
			"last two exceptions; add the keyword to the new table, or rebuild it "+
			"the way 000079 does if it already shipped.", lax)
	}
}

// TestPIPE147s_TheTwoNamedTablesReportStrict asserts the specific claim the
// ticket makes, so the ratchet above cannot pass vacuously if the enumeration
// query ever stops returning rows.
func TestPIPE147s_TheTwoNamedTablesReportStrict(t *testing.T) {
	database := migrateToHead(t)
	for _, table := range []string{"atom_implementations", "project_lesson_key_observations"} {
		var ddl string
		if err := database.sql.QueryRowContext(
			context.Background(),
			`SELECT sql FROM sqlite_schema WHERE type = 'table' AND name = ?`,
			table,
		).Scan(&ddl); err != nil {
			t.Fatalf("read %s DDL: %v", table, err)
		}
		if !declaredStrict(ddl) {
			t.Fatalf("%s is not STRICT:\n%s", table, ddl)
		}
	}
}

// strictRebuildSeed is the minimum row graph that puts a row in each rebuilt
// table, including a two-link supersedes chain so the self-referencing foreign
// key is actually exercised by the rebuild.
func strictRebuildSeed() []struct{ statement, what string } {
	const (
		hexA           = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		hexB           = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
		hexC           = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		documentation  = "adr_" + hexA
		implementation = "aim_" + hexB
		atom           = "atm_" + "000000000000000000000000000000000000"
	)
	return []struct{ statement, what string }{
		{`INSERT INTO projects (id, name, created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('prj-strict', 'strict rebuild', 1, 1)`, "project"},
		{`INSERT INTO repositories (id, project_id, canonical_path, git_identity,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('rep-strict', 'prj-strict', '/tmp/strict', 'git-strict', 1, 1)`, "repository"},
		{`INSERT INTO threads (id, project_id, repository_id, title,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('thr-strict', 'prj-strict', 'rep-strict', 'strict', 1, 1)`, "thread"},
		{`INSERT INTO tasks (id, thread_id, repository_id, state, policy_preset,
		   reasoning_effort, risk_level, required_assurance, idempotency_key,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('tsk-strict', 'thr-strict', 'rep-strict', 'draft', 'correctness',
		   'standard', 'routine', 'contract-checked', 'idem-strict', 1, 1)`, "task"},
		{`INSERT INTO artifacts (id, project_id, artifact_type, immutable_version,
		   content_hash, media_type, storage_class, created_at_unix_micros)
		  VALUES ('atf-strict', 'prj-strict', 'produced-source', 1, '` + hexC + `',
		   'text/plain', 'permanent-semantic', 1)`, "artifact"},
		{`INSERT INTO atom_documentation_revisions (id, project_id, atom_id,
		   atom_version_number, schema_version, authoring, source_repository_revision,
		   source_comment_hash, normalized_input_hash, contract_hash,
		   dependency_bindings_json, created_at_unix_micros)
		  VALUES ('` + documentation + `', 'prj-strict', '` + atom + `', 1, 1,
		   'source-authored', 'rev-1', '` + hexA + `', '` + hexB + `', '` + hexC + `',
		   '[]', 1)`, "documentation revision"},
		{`INSERT INTO atom_implementations (id, project_id, documentation_revision_id,
		   atom_id, atom_version_number, source_artifact_id, declaration_name,
		   language, implementation_hash, implementation_text, created_at_unix_micros)
		  VALUES ('` + implementation + `', 'prj-strict', '` + documentation + `',
		   '` + atom + `', 1, 'atf-strict', 'DerivePaymentAttemptIdempotencyKey',
		   'go', '` + hexC + `', 'func DerivePaymentAttemptIdempotencyKey() {}', 1)`,
			"atom implementation"},
		{`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
		  VALUES ('mar-strict', 'observation-hypothesis', 'prj-strict', 1)`, "memory artifact"},
		{`INSERT INTO memory_artifact_revisions
		   (id, artifact_id, revision_number, kind, content_repository_id, content_json,
		    content_sha256, created_from_correction, idempotency_key, created_at_unix_micros)
		  VALUES ('mrv-strict', 'mar-strict', 1, 'observation-hypothesis', 'rep-strict',
		   '{}', '` + hexA + `', 0, 'key-strict', 1)`, "memory revision"},
		// Ordinal 1 has no predecessor; ordinal 2 supersedes it. The second row
		// is the self-referencing child the rebuild has to carry.
		{`INSERT INTO project_lesson_key_observations (id, project_id, lesson_key,
		   memory_revision_id, classifier_version, statement_hash, task_id, action,
		   ordinal, supersedes_observation_id, created_at_unix_micros)
		  VALUES ('plko-1', 'prj-strict', 'lesson-key', 'mrv-strict', 'v1',
		   '` + hexB + `', 'tsk-strict', 'created', 1, NULL, 1)`, "first observation"},
		{`INSERT INTO project_lesson_key_observations (id, project_id, lesson_key,
		   memory_revision_id, classifier_version, statement_hash, task_id, action,
		   ordinal, supersedes_observation_id, created_at_unix_micros)
		  VALUES ('plko-2', 'prj-strict', 'lesson-key', 'mrv-strict', 'v1',
		   '` + hexC + `', 'tsk-strict', 'reformulated', 2, 'plko-1', 2)`, "superseding observation"},
	}
}

// TestPIPE147s_TheRebuildPreservesRowsIncludingTheSupersedesChain migrates to
// the version before the rebuild, seeds both tables, and then migrates the
// rest. Migration 000074 shipped broken precisely because no test did this.
func TestPIPE147s_TheRebuildPreservesRowsIncludingTheSupersedesChain(t *testing.T) {
	ctx := t.Context()
	all, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}

	// The version immediately before the STRICT rebuild, derived rather than
	// assumed, so this keeps working when later migrations are added.
	const strictRebuild = 79
	var before []migrations.Source
	for _, source := range all {
		if source.Descriptor.Number < strictRebuild {
			before = append(before, source)
		}
	}
	if len(before) == len(all) {
		t.Fatalf("migration %d is not in the catalog; this test covers nothing", strictRebuild)
	}

	directory := t.TempDir()
	database := openMigrationTestDatabase(t)
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), before)); err != nil {
		t.Fatalf("migrate to the pre-rebuild version: %v", err)
	}
	for _, seed := range strictRebuildSeed() {
		if _, err := database.sql.ExecContext(ctx, seed.statement); err != nil {
			t.Fatalf("seed %s: %v", seed.what, err)
		}
	}

	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), all)); err != nil {
		t.Fatalf("run the STRICT rebuild over existing rows: %v", err)
	}

	// Every row survived, and the self-reference still points where it did.
	var declaration string
	if err := database.sql.QueryRowContext(ctx,
		`SELECT declaration_name FROM atom_implementations`).Scan(&declaration); err != nil {
		t.Fatalf("the seeded implementation did not survive: %v", err)
	}
	if declaration != "DerivePaymentAttemptIdempotencyKey" {
		t.Fatalf("declaration_name = %q after the rebuild", declaration)
	}
	var supersedes string
	if err := database.sql.QueryRowContext(ctx,
		`SELECT supersedes_observation_id FROM project_lesson_key_observations
		  WHERE id = 'plko-2'`).Scan(&supersedes); err != nil {
		t.Fatalf("the superseding observation did not survive: %v", err)
	}
	if supersedes != "plko-1" {
		t.Fatalf("supersedes_observation_id = %q after the rebuild", supersedes)
	}
	var observations int
	if err := database.sql.QueryRowContext(ctx,
		`SELECT count(*) FROM project_lesson_key_observations`).Scan(&observations); err != nil {
		t.Fatal(err)
	}
	if observations != 2 {
		t.Fatalf("project_lesson_key_observations holds %d rows, want 2", observations)
	}

	// The rebuilt self-reference names the FINAL table, not the temporary one
	// the migration created it under. If ALTER TABLE ... RENAME stopped
	// rewriting references, this is where it would show.
	var ddl string
	if err := database.sql.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_schema WHERE type = 'table'
		  AND name = 'project_lesson_key_observations'`).Scan(&ddl); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(ddl, "pipe147s") {
		t.Fatalf("the self-reference still names a scaffolding table:\n%s", ddl)
	}
	if !strings.Contains(ddl, "REFERENCES \"project_lesson_key_observations\"") &&
		!strings.Contains(ddl, "REFERENCES project_lesson_key_observations") {
		t.Fatalf("the self-reference was lost by the rebuild:\n%s", ddl)
	}

	// Nothing dangles, and no scaffolding table was left behind.
	rows, err := database.sql.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	violations := 0
	for rows.Next() {
		violations++
	}
	if violations != 0 {
		t.Fatalf("%d foreign key violations after the rebuild", violations)
	}
	var scaffolding int
	if err := database.sql.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_schema WHERE name LIKE '%pipe147s%'`).Scan(&scaffolding); err != nil {
		t.Fatal(err)
	}
	if scaffolding != 0 {
		t.Fatalf("%d scaffolding objects survived the migration", scaffolding)
	}
	if lax := nonStrictApplicationTables(t, database); len(lax) != 0 {
		t.Fatalf("upgraded database still holds non-strict tables: %v", lax)
	}
}

// TestPIPE147s_TheRebuiltTablesKeptTheirTriggers proves the rebuild restored
// behaviour, not just shape. A table's triggers go down with it, and the
// 000045 trigger on atom_semantic_contracts names atom_implementations, so it
// had to be dropped and recreated around the rename.
func TestPIPE147s_TheRebuiltTablesKeptTheirTriggers(t *testing.T) {
	ctx := t.Context()
	database := migrateToHead(t)
	for _, seed := range strictRebuildSeed() {
		if _, err := database.sql.ExecContext(ctx, seed.statement); err != nil {
			t.Fatalf("seed %s at head: %v", seed.what, err)
		}
	}

	// atom_implementations is immutable in both directions.
	if _, err := database.sql.ExecContext(ctx,
		`UPDATE atom_implementations SET declaration_name = 'Renamed'`); err == nil {
		t.Fatal("the immutability trigger did not survive the rebuild: update succeeded")
	}
	if _, err := database.sql.ExecContext(ctx,
		`DELETE FROM atom_implementations`); err == nil {
		t.Fatal("the immutability trigger did not survive the rebuild: delete succeeded")
	}

	// project_lesson_key_observations refuses an update.
	if _, err := database.sql.ExecContext(ctx,
		`UPDATE project_lesson_key_observations SET classifier_version = 'v2'`); err == nil {
		t.Fatal("the lesson observation immutability trigger did not survive the rebuild")
	}

	// The trigger on the OTHER table still sees atom_implementations. Every
	// column is supplied so the only thing that can refuse this row is the
	// binding trigger itself: the implementation_hash names an implementation
	// that does not exist. A hash that DOES match is inserted afterwards, so
	// the trigger is shown to discriminate rather than to refuse everything.
	const (
		documentationRevision = "adr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
		matchingHash          = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
		unmatchedHash         = "dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd"
	)
	insertContract := func(implementationHash string) error {
		_, err := database.sql.ExecContext(ctx,
			`INSERT INTO atom_semantic_contracts (documentation_revision_id, project_id,
			  source_artifact_id, implementation_hash, schema_version, facts_json,
			  facts_hash, derived_properties_json, derived_properties_hash,
			  derivation_algorithm_version, created_at_unix_micros)
			 VALUES (?, 'prj-strict', 'atf-strict', ?, 2, '{}', ?, '{}', ?, 1, 1)`,
			documentationRevision, implementationHash, matchingHash, matchingHash)
		return err
	}
	err := insertContract(unmatchedHash)
	if err == nil {
		t.Fatal("atom_semantic_contracts_implementation_binding did not survive the rebuild")
	}
	if !strings.Contains(err.Error(), "not bound to the persisted implementation") {
		t.Fatalf("refusal came from somewhere else: %v", err)
	}
	if err := insertContract(matchingHash); err != nil {
		t.Fatalf("the recreated trigger refuses a correctly bound contract: %v", err)
	}

	// And the type discipline STRICT exists for is now real.
	//
	// The value has to be one STRICT genuinely rejects. STRICT still accepts a
	// LOSSLESS conversion, so an integer into a TEXT column is admitted in
	// both worlds and proves nothing. Text into an INTEGER column is the real
	// discriminator -- and note that the column's own CHECK does not catch it,
	// because SQLite orders text above every integer, so `'later' >= 1` is
	// true. Before the rebuild this row was stored with a string ordinal.
	if _, err := database.sql.ExecContext(ctx,
		`INSERT INTO project_lesson_key_observations (id, project_id, lesson_key,
		  memory_revision_id, classifier_version, statement_hash, task_id, action,
		  ordinal, supersedes_observation_id, created_at_unix_micros)
		 VALUES ('plko-3', 'prj-strict', 'lesson-key', 'mrv-strict', 'v1',
		  'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
		  'tsk-strict', 'created', 'later', 'plko-2', 3)`); err == nil {
		t.Fatal("a text ordinal was accepted into an INTEGER column; STRICT is not in force")
	}
	if _, err := database.sql.ExecContext(ctx,
		`INSERT INTO atom_implementations (id, project_id, documentation_revision_id,
		  atom_id, atom_version_number, source_artifact_id, declaration_name,
		  language, implementation_hash, implementation_text, created_at_unix_micros)
		 VALUES ('aim_dddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddddd',
		  'prj-strict', 'adr_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
		  'atm_000000000000000000000000000000000000', 1, 'atf-strict', 'Name', 'go',
		  'cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc',
		  'func Name() {}', 'whenever')`); err == nil {
		t.Fatal("a text timestamp was accepted into an INTEGER column; STRICT is not in force")
	}
}
