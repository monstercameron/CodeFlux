package coordinator

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLAD008_ResumeRootMustBeCompleteAndConfined(t *testing.T) {
	base := filepath.Join(t.TempDir(), "artifacts", "ladder")
	if err := os.MkdirAll(base, 0o755); err != nil {
		t.Fatal(err)
	}
	complete := filepath.Join(base, "retained-run")
	if err := os.MkdirAll(filepath.Join(complete, "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(complete, "codeflux.sqlite3"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	resolved, err := validateRetainedLadderRoot(base, complete)
	if err != nil {
		t.Fatalf("complete retained root was refused: %v", err)
	}
	if resolved != complete {
		t.Fatalf("resolved root = %s, want %s", resolved, complete)
	}

	outside := filepath.Join(filepath.Dir(base), "outside")
	if err := os.MkdirAll(filepath.Join(outside, "repo", ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "codeflux.sqlite3"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := validateRetainedLadderRoot(base, outside); err == nil {
		t.Fatal("an out-of-root resume directory was accepted")
	}

	incomplete := filepath.Join(base, "incomplete")
	if err := os.MkdirAll(incomplete, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := validateRetainedLadderRoot(base, incomplete); err == nil {
		t.Fatal("a retained root without its database and Git repository was accepted")
	}
}
