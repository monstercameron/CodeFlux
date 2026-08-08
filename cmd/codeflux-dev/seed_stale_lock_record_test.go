package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSeedServeLockIsWritableBeforeAnythingCreatesTheRoot covers the window the
// sweep exists for. The record is a sibling of root so it survives the
// os.RemoveAll(root) that precedes every run, which also means it is written
// into a directory nothing has created yet on a clean checkout. A run that
// could not record its own PID is exactly the run whose orphans nothing can
// reclaim afterwards.
func TestSeedServeLockIsWritableBeforeAnythingCreatesTheRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "never-created", "seed")
	workerPath := deterministicSeedWorkerPath(root, seedWorkerExecutableName())

	if err := writeSeedServeLock(root, workerPath); err != nil {
		t.Fatalf("write the lock before the root exists: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("writing the lock created root itself: %v", err)
	}

	body, err := os.ReadFile(seedServeLockPath(root))
	if err != nil {
		t.Fatal(err)
	}
	var record seedServeLockRecord
	if err := json.Unmarshal(body, &record); err != nil {
		t.Fatal(err)
	}
	if record.CoordinatorPID != os.Getpid() {
		t.Fatalf("recorded pid = %d, want this process %d", record.CoordinatorPID, os.Getpid())
	}
	if record.WorkerExecutablePath != workerPath {
		t.Fatalf("recorded worker path = %q, want %q", record.WorkerExecutablePath, workerPath)
	}

	// The sweep must read back what was just written and remove it, so a later
	// run does not act on the same record twice.
	//
	// This is also the discrimination for the self-PID guard: the record names
	// this test process, running this test binary, which is the one shape the
	// executable-path check cannot reject. Without the guard the sweep
	// taskkills the test process itself and the run reports a bare FAIL with no
	// output, which is how this was found.
	sweepStaleSeedLock(io.Discard, root)
	if _, err := os.Stat(seedServeLockPath(root)); !os.IsNotExist(err) {
		t.Fatalf("sweep left the record behind: %v", err)
	}
}

// TestSeedServeIsRecordedBeforeTheRunIsDriven guards the ordering rather than
// the record's contents. The record was previously written only after
// StartMountedThread returned, which left the build-and-drive window -- the
// longest part of the command and the likeliest moment for the hard kill this
// ticket is about -- with nothing to reclaim. That is invisible to a test of
// writeSeedServeLock itself, because the defect is where it is called from.
func TestSeedServeIsRecordedBeforeTheRunIsDriven(t *testing.T) {
	source, err := os.ReadFile("devtools.go")
	if err != nil {
		t.Fatal(err)
	}
	text := string(source)

	offsets := map[string]int{
		"sweepStaleSeedLock(": strings.Index(text, "sweepStaleSeedLock("),
		"os.RemoveAll(root)":  strings.Index(text, "os.RemoveAll(root)"),
		"writeSeedServeLock(": strings.Index(text, "writeSeedServeLock("),
		"StartMountedThread(": strings.Index(text, "testharness.StartMountedThread("),
		"clearSeedServeLock(": strings.Index(text, "clearSeedServeLock("),
	}
	for call, offset := range offsets {
		if offset < 0 {
			t.Fatalf("%s is no longer called from devtools.go", call)
		}
	}
	if bytes.Count(source, []byte("writeSeedServeLock(")) != 1 {
		t.Fatal("writeSeedServeLock is called more than once; the ordering below proves nothing")
	}

	ordered := []string{
		"sweepStaleSeedLock(",
		"os.RemoveAll(root)",
		"writeSeedServeLock(",
		"StartMountedThread(",
		"clearSeedServeLock(",
	}
	for index := 1; index < len(ordered); index++ {
		if offsets[ordered[index-1]] >= offsets[ordered[index]] {
			t.Fatalf("%s must come before %s", ordered[index-1], ordered[index])
		}
	}
}
