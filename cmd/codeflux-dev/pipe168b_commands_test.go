package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// rung6LadderDatabase names the retained isolated rung-6 ladder run, which is
// a disposable artifact these checks skip over when it is absent.
const rung6LadderDatabase = "../../.artifacts/ladder/" +
	"20260824T155346Z-isolated-rung-6-1005401659/codeflux.sqlite3"

// copyRung6Database returns a private copy, or skips.
//
// Opening a SQLite database writes journal files beside it, and the original
// is retained ladder evidence. A check that mutates its own subject is not a
// read-only check.
func copyRung6Database(t *testing.T) string {
	t.Helper()
	source, err := filepath.Abs(rung6LadderDatabase)
	if err != nil {
		t.Skipf("resolve rung-6 database: %v", err)
	}
	if _, err := os.Stat(source); err != nil {
		t.Skipf("the retained rung-6 database is not present: %v", err)
	}
	destination := filepath.Join(t.TempDir(), "codeflux.sqlite3")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if _, statErr := os.Stat(source + suffix); statErr != nil {
			continue
		}
		input, openErr := os.Open(source + suffix)
		if openErr != nil {
			t.Fatalf("open %s: %v", source+suffix, openErr)
		}
		output, createErr := os.Create(destination + suffix)
		if createErr != nil {
			_ = input.Close()
			t.Fatalf("create %s: %v", destination+suffix, createErr)
		}
		_, copyErr := io.Copy(output, input)
		closeErr := output.Close()
		_ = input.Close()
		if copyErr != nil || closeErr != nil {
			t.Fatalf("copy %s: %v %v", source+suffix, copyErr, closeErr)
		}
	}
	return destination
}

// TestPIPE168bTranscriptCommandsRejectMisplacedOptions keeps each new flag on
// the one command that means anything by it.
func TestPIPE168bTranscriptCommandsRejectMisplacedOptions(t *testing.T) {
	for _, testCase := range []struct {
		name    string
		args    []string
		wantMsg string
	}{
		{
			name:    "full-bodies elsewhere",
			args:    []string{"run-report", "--full-bodies"},
			wantMsg: "--full-bodies is only valid for run-transcript",
		},
		{
			name:    "out elsewhere",
			args:    []string{"run-transcript", "--out", "somewhere"},
			wantMsg: "--out is only valid for finetune-export",
		},
		{
			name:    "run-transcript without a database",
			args:    []string{"run-transcript"},
			wantMsg: "expected <database>",
		},
		{
			name:    "finetune-export without an output directory",
			args:    []string{"finetune-export", "database.sqlite3"},
			wantMsg: "--out DIRECTORY is required",
		},
		{
			name:    "too many positionals",
			args:    []string{"run-transcript", "a", "b", "c"},
			wantMsg: "unexpected positional arguments",
		},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(context.Background(), &stdout, &stderr, testCase.args)
			if code != exitUsage {
				t.Fatalf("exit = %d, want %d; stderr=%q", code, exitUsage, stderr.String())
			}
			if !strings.Contains(stderr.String(), testCase.wantMsg) {
				t.Fatalf("stderr = %q, want it to contain %q", stderr.String(), testCase.wantMsg)
			}
		})
	}
}

// TestPIPE168bFinetuneExportRefusesRepositoryLocalOutputOutsideArtifacts keeps
// a redacted multi-megabyte corpus out of the tracked tree.
func TestPIPE168bFinetuneExportRefusesRepositoryLocalOutputOutsideArtifacts(t *testing.T) {
	repository, err := repositoryRoot()
	if err != nil {
		t.Skipf("repository root: %v", err)
	}
	unsafe := filepath.Join(repository, "pipe168b-synthetic-corpus")
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), &stdout, &stderr,
		[]string{"finetune-export", "database.sqlite3", "--out", unsafe})
	if code != exitUsage {
		t.Fatalf("exit = %d, want %d; stderr=%q", code, exitUsage, stderr.String())
	}
	if !strings.Contains(stderr.String(), "beneath .artifacts") {
		t.Fatalf("stderr = %q", stderr.String())
	}
	if _, statErr := os.Stat(unsafe); !os.IsNotExist(statErr) {
		t.Fatalf("the refused path was created anyway: %v", statErr)
	}
}

// TestPIPE168bRunTranscriptRendersTheRetainedLadderRun drives the command the
// way an operator does and reads what came out.
func TestPIPE168bRunTranscriptRendersTheRetainedLadderRun(t *testing.T) {
	databasePath := copyRung6Database(t)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), &stdout, &stderr,
		[]string{"run-transcript", databasePath})
	if code != exitSuccess {
		t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
	}
	rendered := stdout.String()
	for _, required := range []string{
		"TURN TRANSCRIPT",
		"turns: 388 (planning 8, coding 380)",
		"verdicts: accepted 0, rejected 8, unknown 0",
		"planning/interface r2",
		"verdict: rejected:semantic (basis turn-record)",
		"REPLY [summary,",
		"PIPE-168c",
		"ref: planning_phase_turns#",
		"ref: agent_prompt_projections#",
	} {
		if !strings.Contains(rendered, required) {
			t.Fatalf("the transcript omits %q", required)
		}
	}
	if !strings.Contains(rendered, "more characters on this line") {
		t.Fatal("the default rendering did not elide a long body")
	}

	var fullStdout, fullStderr bytes.Buffer
	fullCode := run(context.Background(), &fullStdout, &fullStderr,
		[]string{"run-transcript", databasePath, "--full-bodies"})
	if fullCode != exitSuccess {
		t.Fatalf("exit = %d; stderr=%q", fullCode, fullStderr.String())
	}
	if strings.Contains(fullStdout.String(), "more characters on this line") {
		t.Fatal("--full-bodies still elided a body")
	}
	if fullStdout.Len() <= stdout.Len() {
		t.Fatalf("--full-bodies (%d bytes) did not exceed the default (%d bytes)",
			fullStdout.Len(), stdout.Len())
	}
}

// TestPIPE168bFinetuneExportWritesBothCorporaAndExplainsEmptyOnes covers the
// rung-6 shape end to end: an all-rejected run yields two empty files and the
// reasons they are empty, never a silent absence.
func TestPIPE168bFinetuneExportWritesBothCorporaAndExplainsEmptyOnes(t *testing.T) {
	databasePath := copyRung6Database(t)
	outputDirectory := filepath.Join(t.TempDir(), "corpus")
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), &stdout, &stderr,
		[]string{"finetune-export", databasePath, "--out", outputDirectory})
	if code != exitSuccess {
		t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
	}
	supervisedPath := filepath.Join(outputDirectory, "sft.jsonl")
	preferencePath := filepath.Join(outputDirectory, "preference.jsonl")
	for _, path := range []string{supervisedPath, preferencePath} {
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if len(content) != 0 {
			t.Fatalf("%s is not empty; rung 6 accepted nothing:\n%s", path, content)
		}
	}
	reported := stdout.String()
	for _, required := range []string{
		"supervised examples: 0",
		"preference pairs: 0",
		"no turn in this run was accepted",
		"no frontier in this run holds both",
		"PIPE-168c",
	} {
		if !strings.Contains(reported, required) {
			t.Fatalf("the export did not report %q:\n%s", required, reported)
		}
	}

	t.Run("a second export refuses to overwrite the first", func(t *testing.T) {
		var secondStdout, secondStderr bytes.Buffer
		secondCode := run(context.Background(), &secondStdout, &secondStderr,
			[]string{"finetune-export", databasePath, "--out", outputDirectory})
		if secondCode != exitFailure {
			t.Fatalf("exit = %d, want %d; stderr=%q",
				secondCode, exitFailure, secondStderr.String())
		}
		if !strings.Contains(secondStderr.String(), "already exists") {
			t.Fatalf("stderr = %q", secondStderr.String())
		}
	})
}

// TestPIPE168bExportedCorpusLinesAreValidJSONL guards the file format itself,
// which nothing else in the suite would notice breaking.
func TestPIPE168bExportedCorpusLinesAreValidJSONL(t *testing.T) {
	databasePath := copyRung6Database(t)
	outputDirectory := filepath.Join(t.TempDir(), "corpus")
	var stdout, stderr bytes.Buffer
	if code := run(context.Background(), &stdout, &stderr,
		[]string{"finetune-export", databasePath, "--out", outputDirectory}); code != exitSuccess {
		t.Fatalf("exit = %d; stderr=%q", code, stderr.String())
	}
	for _, name := range []string{"sft.jsonl", "preference.jsonl"} {
		content, err := os.ReadFile(filepath.Join(outputDirectory, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		for index, line := range strings.Split(strings.TrimSpace(string(content)), "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			var decoded map[string]any
			if err := json.Unmarshal([]byte(line), &decoded); err != nil {
				t.Fatalf("%s line %d is not JSON: %v", name, index+1, err)
			}
		}
	}
}
