package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReviewArtifactsReadsOnlyPlanDeclaredWorktreeSource(t *testing.T) {
	root := t.TempDir()
	dbPath := filepath.Join(root, "codeflux.sqlite3")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, statement := range []string{
		`CREATE TABLE agent_plan_revisions (
			task_id TEXT, revision INTEGER, user_summary TEXT,
			created_at_unix_micros INTEGER)`,
		`CREATE TABLE agent_plan_steps (
			task_id TEXT, plan_revision INTEGER, ordinal INTEGER, step_kind TEXT,
			title TEXT, detail_redacted TEXT, expected_files_json TEXT)`,
		`INSERT INTO agent_plan_revisions VALUES
			('task-one', 3, 'Goal: make it work' || char(10) || 'Steps:' || char(10) || 'large duplicate', 7)`,
		`INSERT INTO agent_plan_steps VALUES
			('task-one', 3, 1, 'edit', 'Write app/main.go', 'Implement the entry point', '["app/main.go"]')`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	worktree := filepath.Join(root, "worktrees", "repo-one", "task-one")
	if err := os.MkdirAll(filepath.Join(worktree, "app"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(worktree, "app", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w := &watchScan{db: db, dbPath: dbPath, activeTools: map[string]string{}}
	artifacts, err := w.reviewArtifacts()
	if err != nil {
		t.Fatal(err)
	}
	if !artifacts.Plan.Present || artifacts.Plan.Revision != 3 || len(artifacts.Plan.Steps) != 1 {
		t.Fatalf("plan = %+v", artifacts.Plan)
	}
	if artifacts.Plan.Overview != "Goal: make it work" {
		t.Fatalf("overview = %q", artifacts.Plan.Overview)
	}
	if len(artifacts.Sources) != 1 || artifacts.Sources[0].Path != "app/main.go" ||
		artifacts.Sources[0].State != "written" || artifacts.Sources[0].Content != "package main\n" {
		t.Fatalf("sources = %+v", artifacts.Sources)
	}

	w.activeTools["edit-one"] = "app/main.go"
	artifacts, err = w.reviewArtifacts()
	if err != nil {
		t.Fatal(err)
	}
	if artifacts.Sources[0].State != "in progress" {
		t.Fatalf("active source state = %q", artifacts.Sources[0].State)
	}
}

func TestReadPlannedSourceRejectsTraversalAndBinary(t *testing.T) {
	worktree := t.TempDir()
	if got := readPlannedSource(worktree, "../secret.txt", false, 1024); got.State != "unreadable" || got.Content != "" {
		t.Fatalf("traversal preview = %+v", got)
	}
	if err := os.WriteFile(filepath.Join(worktree, "binary.go"), []byte{0xff, 0xfe, 0xfd}, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := readPlannedSource(worktree, "binary.go", false, 1024); got.State != "unreadable" || got.Content != "" {
		t.Fatalf("binary preview = %+v", got)
	}
	if got := readPlannedSource(worktree, "missing.go", true, 1024); got.State != "in progress" || !strings.EqualFold(got.Path, "missing.go") {
		t.Fatalf("active missing preview = %+v", got)
	}
}

func TestReadPlannedSourceRejectsSymlinkLeavingWorktree(t *testing.T) {
	root := t.TempDir()
	worktree := filepath.Join(root, "worktree")
	if err := os.Mkdir(worktree, 0o700); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(root, "outside.go")
	if err := os.WriteFile(secret, []byte("package outside\nconst Secret = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(worktree, "planned.go")
	if err := os.Symlink(secret, link); err != nil {
		t.Skipf("symlink creation unavailable: %v", err)
	}
	if got := readPlannedSource(worktree, "planned.go", false, 1024); got.State != "unreadable" || got.Content != "" {
		t.Fatalf("outside symlink preview = %+v", got)
	}
}
