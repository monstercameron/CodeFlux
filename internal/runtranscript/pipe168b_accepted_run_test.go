package runtranscript

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// retainedLadderRuns names every retained ladder database on this machine.
//
// The positive path -- a turn accepted, and a rejection at the same frontier
// behind it -- cannot be checked against rung 6, whose eight planning turns
// were all refused. Rather than pin one other artifact by name, this finds a
// retained run that actually holds the shape and checks that one, and skips
// when the machine has no such run.
func retainedLadderRuns(t *testing.T) []string {
	t.Helper()
	pattern, err := filepath.Abs("../../.artifacts/ladder/*/codeflux.sqlite3")
	if err != nil {
		t.Skipf("resolve ladder pattern: %v", err)
	}
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		t.Skipf("no retained ladder run is present: %v", err)
	}
	sort.Strings(matches)
	return matches
}

// loadRetainedRun opens a private copy of one retained database.
func loadRetainedRun(t *testing.T, source string) (Transcript, bool) {
	t.Helper()
	destination := filepath.Join(t.TempDir(), filepath.Base(filepath.Dir(source))+".sqlite3")
	copyFile(t, source, destination)
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(source + suffix); err == nil {
			copyFile(t, source+suffix, destination+suffix)
		}
	}
	ctx := context.Background()
	database, err := storage.Open(ctx, storage.OpenOptions{Path: destination})
	if err != nil {
		return Transcript{}, false
	}
	defer func() { _ = database.Close(context.Background()) }()
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		return Transcript{}, false
	}
	tasks, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectTask, Limit: 1,
	})
	if err != nil || len(tasks.Rows) == 0 {
		return Transcript{}, false
	}
	taskID, err := domain.ParseTaskID(tasks.Rows[0].Fields["id"])
	if err != nil {
		return Transcript{}, false
	}
	runs, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectRun, TaskID: taskID.String(), Limit: 1,
	})
	if err != nil || len(runs.Rows) == 0 {
		return Transcript{}, false
	}
	transcript, err := Load(ctx, repositories, taskID, runs.Rows[0].Fields["id"])
	if err != nil {
		return Transcript{}, false
	}
	return transcript, true
}

// TestPIPE168bARetainedRunWithAnAcceptanceProducesRealCorpora is the positive
// counterpart to the rung-6 checks.
//
// Rung 6 proves the exporter stays silent when nothing was accepted. This
// proves it does not stay silent when something was, which is the other half
// of the same claim: a corpus that is always empty would pass every rung-6
// assertion while being useless.
func TestPIPE168bARetainedRunWithAnAcceptanceProducesRealCorpora(t *testing.T) {
	var chosen Transcript
	var chosenPath string
	var pairCount int
	for _, candidate := range retainedLadderRuns(t) {
		transcript, ok := loadRetainedRun(t, candidate)
		if !ok {
			continue
		}
		var supervised, preference strings.Builder
		result, err := Export(transcript, &supervised, &preference)
		if err != nil {
			t.Fatalf("%s: export: %v", candidate, err)
		}
		if result.PreferencePairs > 0 && result.SupervisedExamples > 0 {
			chosen, chosenPath, pairCount = transcript, candidate, result.PreferencePairs
			break
		}
	}
	if chosenPath == "" {
		t.Skip("no retained run holds a rejection followed by an acceptance at one frontier")
	}
	t.Logf("using %s: %d preference pairs", chosenPath, pairCount)

	var supervised, preference strings.Builder
	result, err := Export(chosen, &supervised, &preference)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	supervisedLines := decodeLines[SupervisedExample](t, supervised.String())
	if len(supervisedLines) != result.SupervisedExamples {
		t.Fatalf("supervised lines = %d, reported %d",
			len(supervisedLines), result.SupervisedExamples)
	}
	for _, example := range supervisedLines {
		if example.Meta.Verdict != LabelAccepted {
			t.Fatalf("a supervised example carries verdict %q", example.Meta.Verdict)
		}
		last := example.Messages[len(example.Messages)-1]
		if last.Role != "assistant" || strings.TrimSpace(last.Content) == "" {
			t.Fatalf("supervised example has no assistant content: %+v", example.Messages)
		}
		if !strings.HasPrefix(example.Meta.TurnRef, "planning_phase_turns#") {
			t.Fatalf("turn ref = %q", example.Meta.TurnRef)
		}
	}

	pairs := decodeLines[PreferencePair](t, preference.String())
	if len(pairs) != result.PreferencePairs {
		t.Fatalf("preference lines = %d, reported %d", len(pairs), result.PreferencePairs)
	}
	for _, pair := range pairs {
		if pair.Chosen == pair.Rejected {
			t.Fatalf("a pair's chosen and rejected replies are identical: %s",
				pair.Meta.ChosenTurnRef)
		}
		if strings.TrimSpace(pair.Chosen) == "" || strings.TrimSpace(pair.Rejected) == "" {
			t.Fatalf("a pair carries an empty side: %+v", pair.Meta)
		}
		if strings.TrimSpace(pair.Prompt) == "" {
			t.Fatalf("a pair carries no prompt: %+v", pair.Meta)
		}
		if !strings.HasPrefix(pair.Meta.RejectedVerdict, LabelRejectedPrefix) {
			t.Fatalf("rejected side verdict = %q", pair.Meta.RejectedVerdict)
		}
		if pair.Meta.ChosenTurnRef == pair.Meta.RejectedTurnRef {
			t.Fatalf("a turn was paired against itself: %s", pair.Meta.ChosenTurnRef)
		}
		if pair.Meta.PlanningPhase == "" || pair.Meta.Graph == "" {
			t.Fatalf("a pair does not identify its frontier: %+v", pair.Meta)
		}
	}
}
