package coordinator

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The shape ladder rung 14 actually produced: a //codeflux:unreachable marker
// on the shutdown-error branch, and a test in the same suite that drives it.
//
// Written to disk rather than as an AST fixture because the check reads the
// worktree, and a fixture that skipped the file read would not have caught a
// path-matching mistake -- which is the failure mode that would make this
// silently find nothing.
const shutdownMarkerSource = `package main

import "errors"

func run(fail bool) (runErr error) {
	defer func() {
		var shutdownErr error
		if fail {
			shutdownErr = errors.New("shutdown")
		}
		//codeflux:unreachable http.Server.Shutdown returns nil for the server constructed here.
		if runErr == nil && shutdownErr != nil {
			runErr = shutdownErr
		}
	}()
	return nil
}
`

func writeMarkerFixture(t *testing.T, source string) (worktree, file string) {
	t.Helper()
	worktree = t.TempDir()
	file = "cmd/generated/main.go"
	full := filepath.Join(worktree, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	return worktree, file
}

// TestATestThatDrivesTheBranchRefutesTheMarker is the P0 case: the suite
// executed the line the marker says nothing can reach, so the claim is
// disproved deterministically.
func TestATestThatDrivesTheBranchRefutesTheMarker(t *testing.T) {
	worktree, file := writeMarkerFixture(t, shutdownMarkerSource)
	// Line 12 is the `if runErr == nil && shutdownErr != nil {` beneath the
	// marker on line 11. The profile is module qualified, as a real one is.
	blocks := []coverageBlock{
		{File: "codeflux.dev/generated/" + file, StartLine: 12, EndLine: 14,
			Statements: 1, Count: 3},
	}
	refuted := refutedUnreachableClaims(worktree, []string{file}, blocks)
	if len(refuted) != 1 {
		t.Fatalf("refuted = %d claim(s), want the marker disproved", len(refuted))
	}
	if refuted[0].Count != 3 {
		t.Fatalf("count = %d, want the observed execution count", refuted[0].Count)
	}
	if !strings.Contains(refuted[0].Reason, "Shutdown returns nil") {
		t.Fatalf("reason = %q, want the claim quoted back", refuted[0].Reason)
	}
	detail := describeRefutedUnreachableClaims(refuted)
	if !strings.Contains(detail, "Delete the marker") {
		t.Fatalf("detail = %q, want it to name the repair", detail)
	}
	if !strings.Contains(detail, "Do not delete or weaken the test") {
		// A run told only that the claim is false can satisfy the gate by
		// deleting the test that proves it false. That route must be closed in
		// the instruction itself.
		t.Fatalf("detail = %q, want the cheap repair refused", detail)
	}
}

// TestAnUncoveredMarkerIsNotRefuted. The check is one-directional on purpose:
// a zero count means the suite did not try, which is not evidence the claim is
// true and must not be reported as if the marker had been confirmed.
func TestAnUncoveredMarkerIsNotRefuted(t *testing.T) {
	worktree, file := writeMarkerFixture(t, shutdownMarkerSource)
	blocks := []coverageBlock{
		{File: "codeflux.dev/generated/" + file, StartLine: 12, EndLine: 14,
			Statements: 1, Count: 0},
	}
	if refuted := refutedUnreachableClaims(worktree, []string{file}, blocks); len(refuted) != 0 {
		t.Fatalf("refuted = %d, want an unexecuted marker left alone", len(refuted))
	}
	if describeRefutedUnreachableClaims(nil) != "" {
		t.Fatal("an empty refutation set produced a finding")
	}
}

// TestTheMarkerIsFoundBesideItsStatementToo. markUnreachableDirectives accepts
// the marker above the statement or on the statement's own line, so the
// contradiction must check both placements or one of them escapes it.
func TestTheMarkerIsFoundBesideItsStatementToo(t *testing.T) {
	beside := `package main

func classify(value int) string {
	if value > 0 { //codeflux:unreachable callers never pass a positive value.
		return "positive"
	}
	return "other"
}
`
	worktree, file := writeMarkerFixture(t, beside)
	blocks := []coverageBlock{
		{File: "codeflux.dev/generated/" + file, StartLine: 4, EndLine: 6,
			Statements: 1, Count: 1},
	}
	if refuted := refutedUnreachableClaims(worktree, []string{file}, blocks); len(refuted) != 1 {
		t.Fatalf("refuted = %d, want the same-line placement caught too", len(refuted))
	}
}

// TestAMarkerWithNoReasonIsNotAClaim. collectUnreachableClaims already ignores
// a bare marker because an unexplained one was never reviewable; the
// contradiction must agree, or it would report a refutation of nothing.
func TestAMarkerWithNoReasonIsNotAClaim(t *testing.T) {
	bare := `package main

func classify(value int) string {
	//codeflux:unreachable
	if value > 0 {
		return "positive"
	}
	return "other"
}
`
	worktree, file := writeMarkerFixture(t, bare)
	blocks := []coverageBlock{
		{File: "codeflux.dev/generated/" + file, StartLine: 5, EndLine: 7,
			Statements: 1, Count: 1},
	}
	if refuted := refutedUnreachableClaims(worktree, []string{file}, blocks); len(refuted) != 0 {
		t.Fatalf("refuted = %d, want a reasonless marker treated as no claim", len(refuted))
	}
}
