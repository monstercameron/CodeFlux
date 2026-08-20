package storage

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestEpisodeOrigin(t *testing.T) {
	path := strings.TrimSpace(os.Getenv("EP_DB"))
	if path == "" {
		t.Skip("set EP_DB")
	}
	handle, err := sql.Open("sqlite", "file:"+path+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer handle.Close()
	rows, err := handle.QueryContext(t.Context(),
		`SELECT id, attempt, status, coalesce(outcome,'-'), started_at_unix_micros
		 FROM episodes ORDER BY started_at_unix_micros`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var id, status, outcome string
		var attempt int
		var opened int64
		_ = rows.Scan(&id, &attempt, &status, &outcome, &opened)
		t.Logf("episode %s attempt=%d status=%s outcome=%s opened=%d", id, attempt, status, outcome, opened)
	}
	var maxStage int64
	_ = handle.QueryRowContext(t.Context(),
		`SELECT max(created_at_unix_micros) FROM pipeline_stage_records`).Scan(&maxStage)
	var minStage int64
	_ = handle.QueryRowContext(t.Context(),
		`SELECT min(created_at_unix_micros) FROM pipeline_stage_records`).Scan(&minStage)
	t.Logf("pipeline stage window: %d .. %d", minStage, maxStage)
}
