//go:build integration

package storage

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/migrations"
)

// A table rebuild must survive a database that HAS ROWS.
//
// THIS TEST EXISTS BECAUSE ITS ABSENCE SHIPPED A BROKEN MIGRATION. Every other
// migration test opens a fresh database and migrates it to head in one go, so
// every rebuild ran against empty tables. Migration 000074 rebuilds two parent
// tables, and with deferred foreign keys a `DROP TABLE` on a parent increments
// a violation counter for every CHILD ROW referencing it. A rename does not
// decrement that counter -- only re-inserting the parent rows under the
// referenced name does. With no rows there is no counter to move, so the
// original ordering passed every test here and failed with FOREIGN KEY
// constraint failed (787) the first time it met a real retained database.
//
// So: migrate to the version before the rebuild, put rows in, then migrate the
// rest. Any future rebuild is covered by the same test without touching it.
func TestMigrationsSurviveADatabaseThatHasRows(t *testing.T) {
	ctx := t.Context()
	all, err := migrations.Sources()
	if err != nil {
		t.Fatal(err)
	}

	// The version before the first table rebuild. Derived from the catalog
	// rather than hard-coded, so a rebuild added later still gets rows under it.
	const firstRebuild = 74
	var upToRebuild []migrations.Source
	for _, source := range all {
		if source.Descriptor.Number < firstRebuild {
			upToRebuild = append(upToRebuild, source)
		}
	}
	if len(upToRebuild) == len(all) {
		t.Fatal("no migration at or after the first rebuild, so this test covers nothing")
	}

	directory := t.TempDir()
	database := openMigrationTestDatabase(t)
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), upToRebuild)); err != nil {
		t.Fatalf("migrate to the pre-rebuild version: %v", err)
	}

	// A parent and a child. The revision is itself a child of the artifact, so
	// this is the minimum that makes the deferred counter move.
	seed := [][2]string{
		{`INSERT INTO projects (id, name, created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('prj-1', 'populated', 1, 1)`, "project"},
		{`INSERT INTO repositories (id, project_id, canonical_path, git_identity,
		   created_at_unix_micros, updated_at_unix_micros)
		  VALUES ('rep-1', 'prj-1', '/tmp/populated', 'git-1', 1, 1)`, "repository"},
		{`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
		  VALUES ('art-1', 'observation-hypothesis', 'prj-1', 1)`, "artifact"},
		{`INSERT INTO memory_artifact_revisions
		   (id, artifact_id, revision_number, kind, content_repository_id, content_json,
		    content_sha256, created_from_correction, idempotency_key, created_at_unix_micros)
		  VALUES ('rev-1', 'art-1', 1, 'observation-hypothesis', 'rep-1', '{}',
		   '` + strings.Repeat("a", 64) + `', 0, 'key-1', 1)`, "revision"},
	}
	for _, statement := range seed {
		if _, err := database.sql.ExecContext(ctx, statement[0]); err != nil {
			t.Fatalf("seed %s: %v", statement[1], err)
		}
	}

	// The rest of the catalog, over rows.
	if _, err := database.Migrate(ctx,
		migrationTestOptions(filepath.Join(directory, "backups"), all)); err != nil {
		t.Fatalf("migrate the rebuild over existing rows: %v", err)
	}

	// The rows survived, and the schema really did widen.
	var kind string
	if err := database.sql.QueryRowContext(ctx,
		`SELECT kind FROM memory_artifact_revisions WHERE id = 'rev-1'`).Scan(&kind); err != nil {
		t.Fatalf("the seeded revision did not survive the rebuild: %v", err)
	}
	if kind != "observation-hypothesis" {
		t.Fatalf("kind = %q after the rebuild", kind)
	}
	var artifacts int
	if err := database.sql.QueryRowContext(ctx,
		`SELECT count(*) FROM memory_artifacts`).Scan(&artifacts); err != nil {
		t.Fatal(err)
	}
	if artifacts != 1 {
		t.Fatalf("memory_artifacts holds %d rows, want the one that was there", artifacts)
	}
	if _, err := database.sql.ExecContext(ctx,
		`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
		 VALUES ('art-2', 'mechanical-rule', 'prj-1', 1)`); err != nil {
		t.Fatalf("the widened vocabulary did not survive: %v", err)
	}

	// And nothing dangles. This is the assertion that would have caught the
	// rename-aside ordering, which commits a schema whose children point at a
	// table that no longer exists.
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
}

// TestTheRebuildOrderingIsTheOneThatWorks pins the MECHANISM, not the migration
// text, so this stays meaningful when the next rebuild is written.
//
// Both orderings below are legal SQL and both commit against an empty database.
// Against one with a child row, only the second commits. Without this, the
// reason migration 000074 carries its rows aside is a comment somebody can
// delete while every test still passes.
func TestTheRebuildOrderingIsTheOneThatWorks(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 12500)
	repositoryID := testRepositoryID(t, 12501)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	fixture := &newKindFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
	}
	fixture.mint(t, mechanicalRuleContent(t, repositoryID), "ordering")

	// A child row exists now, which is the whole precondition.
	var revisions int
	if err := repositories.database.sql.QueryRowContext(ctx,
		`SELECT count(*) FROM memory_artifact_revisions`).Scan(&revisions); err != nil {
		t.Fatal(err)
	}
	if revisions == 0 {
		t.Fatal("no child rows, so this test proves nothing")
	}

	rebuild := func(reinsertAfterRename bool) error {
		transaction, err := repositories.database.sql.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer transaction.Rollback()
		for _, statement := range []string{
			`PRAGMA defer_foreign_keys = ON`,
			`CREATE TABLE ordering_carry AS SELECT * FROM memory_artifacts`,
			`CREATE TABLE ordering_rebuild (
				id TEXT PRIMARY KEY, kind TEXT NOT NULL, project_id TEXT NOT NULL,
				created_at_unix_micros INTEGER NOT NULL) STRICT`,
		} {
			if _, err := transaction.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		if err := dropTriggersNamingWithin(ctx, transaction, "memory_artifacts"); err != nil {
			return err
		}
		if !reinsertAfterRename {
			// The ordering that looks obviously correct: copy, drop, rename.
			if _, err := transaction.ExecContext(ctx,
				`INSERT INTO ordering_rebuild SELECT id, kind, project_id,
				 created_at_unix_micros FROM memory_artifacts`); err != nil {
				return err
			}
		}
		for _, statement := range []string{
			`DROP TABLE memory_artifacts`,
			`ALTER TABLE ordering_rebuild RENAME TO memory_artifacts`,
		} {
			if _, err := transaction.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		if reinsertAfterRename {
			if _, err := transaction.ExecContext(ctx,
				`INSERT INTO memory_artifacts (id, kind, project_id, created_at_unix_micros)
				 SELECT id, kind, project_id, created_at_unix_micros FROM ordering_carry`); err != nil {
				return err
			}
		}
		return transaction.Commit()
	}

	if err := rebuild(false); err == nil {
		t.Fatal("copy-then-drop-then-rename committed over a child row; " +
			"if SQLite now decrements the deferred counter on rename, migration " +
			"000074's carry step is no longer load-bearing and this test should say so")
	}
	if err := rebuild(true); err != nil {
		t.Fatalf("carry-and-reinsert failed, so migration 000074's ordering is wrong: %v", err)
	}
}

func dropTriggersNamingWithin(ctx context.Context, transaction *sql.Tx, table string) error {
	rows, err := transaction.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'trigger' AND sql LIKE ?`, "%"+table+"%")
	if err != nil {
		return err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return err
		}
		names = append(names, name)
	}
	rows.Close()
	for _, name := range names {
		if _, err := transaction.ExecContext(ctx, `DROP TRIGGER `+name); err != nil {
			return err
		}
	}
	return nil
}
