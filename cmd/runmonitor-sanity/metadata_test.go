package main

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestRunReviewMetadataSupportsPreMigrationAndNewFacts(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	w := &watchScan{db: db}

	facts, err := w.runReviewMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if facts != nil {
		t.Fatalf("pre-migration facts = %+v, want nil", facts)
	}

	if _, err := db.Exec(`CREATE TABLE run_review_metadata (
		key TEXT PRIMARY KEY,
		value_redacted TEXT NOT NULL,
		created_at_unix_micros INTEGER NOT NULL
	)`); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`INSERT INTO run_review_metadata VALUES ('requirement_prompt', 'Write the program.', 1)`,
		`INSERT INTO run_review_metadata VALUES ('future_review_fact', 'preserved', 1)`,
		`INSERT INTO run_review_metadata VALUES ('friendly_name', 'Rung with context', 1)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	facts, err = w.runReviewMetadata()
	if err != nil {
		t.Fatal(err)
	}
	if len(facts) != 3 || facts[0].Key != "friendly_name" || facts[1].Key != "future_review_fact" || facts[2].Key != "requirement_prompt" {
		t.Fatalf("metadata facts = %+v", facts)
	}
}
