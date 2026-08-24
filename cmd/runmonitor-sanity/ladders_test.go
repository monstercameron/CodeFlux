package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestLadderByIDResolvesOnlyDiscoveredOpaqueIdentity(t *testing.T) {
	known := ladder{dir: filepath.Join(ladderRoot, "20260823T120000Z-isolated-rung-157-1")}
	got, ok := ladderByID([]ladder{known}, filepath.Base(known.dir))
	if !ok || got.dir != known.dir {
		t.Fatalf("resolved = %+v, %v", got, ok)
	}
	for _, invalid := range []string{"", "../" + filepath.Base(known.dir), known.dir, "missing"} {
		if got, ok := ladderByID([]ladder{known}, invalid); ok {
			t.Fatalf("unsafe or unknown identity %q resolved to %+v", invalid, got)
		}
	}
}

func TestEndedForFollowUsesTerminalStateAndStaleness(t *testing.T) {
	path := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE runs (state TEXT, created_at_unix_micros INTEGER)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO runs VALUES ('running', 1)`); err != nil {
		t.Fatal(err)
	}
	candidate := ladder{dbPath: path}
	if candidate.endedForFollow() {
		t.Fatal("fresh running rung was treated as ended")
	}

	for _, state := range []string{"completed", "failed", "cancelled", "recovery-required"} {
		if _, err := db.Exec(`UPDATE runs SET state = ?`, state); err != nil {
			t.Fatal(err)
		}
		if !candidate.endedForFollow() {
			t.Fatalf("terminal rung state %q was not treated as ended", state)
		}
	}

	if _, err := db.Exec(`UPDATE runs SET state = 'running'`); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-liveWindow - time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if !candidate.endedForFollow() {
		t.Fatal("stale running rung was not treated as abandoned")
	}
}

func TestRunRefsExposeIdentityNotDatabasePath(t *testing.T) {
	known := ladder{dir: filepath.Join(ladderRoot, "20260823T120000Z-isolated-rung-157-1"), dbPath: filepath.Join(ladderRoot, "20260823T120000Z-isolated-rung-157-1", "codeflux.sqlite3")}
	refs := runRefsFor([]ladder{known}, known)
	if len(refs) != 1 || refs[0].ID != filepath.Base(known.dir) || refs[0].Selected != true {
		t.Fatalf("refs = %+v", refs)
	}
	if refs[0].ID == known.dbPath {
		t.Fatal("run selector identity exposed the database path")
	}
}

func TestAttachTargetFindsOnlyItsOwnLaunchAndPrefersTheNewest(t *testing.T) {
	t.Chdir(t.TempDir())
	launch := time.Date(2026, 8, 23, 22, 0, 0, 0, time.UTC)
	for _, name := range []string{
		"20260823T215900Z-isolated-rung-159-1", // same rung, started before the launch
		"20260823T220100Z-isolated-rung-158-2", // inside the window, wrong rung
		"20260823T220200Z-isolated-rung-159-3", // the launch's own run
		"20260823T220500Z-isolated-rung-159-4", // a relaunch inside the same window
	} {
		dir := filepath.Join(ladderRoot, name)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "codeflux.sqlite3"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	target := attachTarget{rung: 159, since: launch, timeout: time.Minute}
	found, ok, err := target.find()
	if err != nil || !ok {
		t.Fatalf("find() = %+v, %v, %v", found, ok, err)
	}
	if base := filepath.Base(found.dir); base != "20260823T220500Z-isolated-rung-159-4" {
		t.Fatalf("attached to %q, which is not the newest run of this launch", base)
	}

	absent := attachTarget{rung: 160, since: launch, timeout: time.Minute}
	if found, ok, err := absent.find(); ok || err != nil {
		t.Fatalf("a rung with no run reported %+v, %v, %v", found, ok, err)
	}
}

func TestParseAttachSinceAcceptsLadderStampsAndRFC3339(t *testing.T) {
	stamped, err := parseAttachSince("20260823T220000Z")
	if err != nil || !stamped.Equal(time.Date(2026, 8, 23, 22, 0, 0, 0, time.UTC)) {
		t.Fatalf("ladder stamp parsed as %s, %v", stamped, err)
	}
	rfc, err := parseAttachSince("2026-08-23T22:00:00Z")
	if err != nil || !rfc.Equal(stamped) {
		t.Fatalf("RFC3339 parsed as %s, %v", rfc, err)
	}
	now, err := parseAttachSince("  ")
	if err != nil || time.Since(now) > time.Minute {
		t.Fatalf("empty stamp = %s, %v; it must mean now", now, err)
	}
	if _, err := parseAttachSince("last tuesday"); err == nil {
		t.Fatal("an unparseable stamp was accepted, so the monitor would attach to the wrong run")
	}
}
