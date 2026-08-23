package storage

import (
	"context"
	"path/filepath"
	"testing"
)

// Run review metadata (operator directive 2026-08-23): each retained root
// self-describes for later review. These pin the upsert semantics and the
// unset marker.

func TestRunReviewMetadataRoundTrip(t *testing.T) {
	database, err := Open(context.Background(), OpenOptions{
		Path: filepath.Join(t.TempDir(), "codeflux.sqlite3"),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close(context.Background()) })
	if _, err := database.Migrate(context.Background(), MigrationOptions{
		ApplicationVersion: "run-review-metadata-test",
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repositories.RecordRunReviewMetadata(context.Background(), map[string]string{
		"friendly_name":   "158 keeps an audit trail that shows if it was altered",
		"operator_email":  "",
		"model_transport": "codex-exec",
	}); err != nil {
		t.Fatal(err)
	}
	// Upsert: a re-record replaces, never duplicates.
	if err := repositories.RecordRunReviewMetadata(context.Background(), map[string]string{
		"model_transport": "api",
	}); err != nil {
		t.Fatal(err)
	}
	entries, err := repositories.ListRunReviewMetadata(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, entry := range entries {
		got[entry.Key] = entry.Value
	}
	if len(entries) != 3 || got["model_transport"] != "api" {
		t.Fatalf("upsert failed: %v", got)
	}
	if got["operator_email"] != "(unset)" {
		t.Fatalf("unset marker missing: %q", got["operator_email"])
	}
	if got["friendly_name"] == "" {
		t.Fatalf("friendly name lost: %v", got)
	}
}
