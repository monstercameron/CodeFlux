package storage

import (
	"context"
	"errors"
	"sort"
	"strings"
)

// Run review metadata (operator directive 2026-08-23): each retained
// ladder root's database carries the facts a later reviewer needs without
// reconstructing them from launcher logs — the friendly rung name, the
// exact prompt, the operator identity, the harness revision, and the
// launch configuration. Key/value on purpose: a new reviewable fact is a
// new row, not a schema change.

// RunReviewMetadataEntry is one recorded fact.
type RunReviewMetadataEntry struct {
	Key   string
	Value string
}

// RecordRunReviewMetadata upserts the given facts. Empty values are
// recorded as the literal empty marker rather than skipped, so a reviewer
// can distinguish "unset at launch" from "never recorded".
func (repositories *Repositories) RecordRunReviewMetadata(
	ctx context.Context,
	entries map[string]string,
) error {
	if repositories == nil || repositories.database == nil {
		return errors.New("repositories are unavailable")
	}
	_, micros := repositories.timestamp()
	keys := make([]string, 0, len(entries))
	for key := range entries {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		for _, key := range keys {
			cleaned := strings.TrimSpace(key)
			if cleaned == "" || len(cleaned) > 120 {
				return errors.New("run review metadata: key is invalid: " + key)
			}
			value := entries[key]
			if value == "" {
				value = "(unset)"
			}
			const bound = 16384
			if len(value) > bound {
				value = value[:bound]
			}
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT INTO run_review_metadata (key, value_redacted, created_at_unix_micros)
				 VALUES (?, ?, ?)
				 ON CONFLICT(key) DO UPDATE SET value_redacted=excluded.value_redacted`,
				cleaned, value, micros); err != nil {
				return repositoryWriteError("record run review metadata", err)
			}
		}
		return nil
	})
}

// ListRunReviewMetadata returns every recorded fact, key-sorted.
func (repositories *Repositories) ListRunReviewMetadata(
	ctx context.Context,
) ([]RunReviewMetadataEntry, error) {
	if repositories == nil || repositories.database == nil {
		return nil, errors.New("repositories are unavailable")
	}
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT key, value_redacted FROM run_review_metadata ORDER BY key`)
	if err != nil {
		return nil, classify("list run review metadata", err)
	}
	defer rows.Close()
	var entries []RunReviewMetadataEntry
	for rows.Next() {
		var entry RunReviewMetadataEntry
		if err := rows.Scan(&entry.Key, &entry.Value); err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}
