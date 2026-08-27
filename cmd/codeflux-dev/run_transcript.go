package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/runtranscript"
	"codeflux.dev/codeflux/internal/storage"
)

// runTranscript renders one run's ordered model turns to standard output.
//
// It is deliberately a separate command from run-report rather than another
// flag on it. The report answers "what happened in this run"; the transcript
// answers "what was the model asked, what did it say, and who judged it".
// Merging them is what produced the undifferentiated wall PIPE-168 opened
// against.
func runTranscript(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	invocation commandInvocation,
) int {
	const label = "codeflux-dev run-transcript"
	repositories, taskID, runID, code := openTranscriptRun(ctx, stderr, label, invocation)
	if code != exitSuccess {
		return code
	}
	defer repositories.close()

	bodyLineLimit := runtranscript.DefaultBodyLineLimit
	if invocation.FullBodies {
		bodyLineLimit = -1
	}
	sections, err := runtranscript.TranscriptSections(ctx, repositories.repositories,
		runtranscript.Request{TaskID: taskID, RunID: runID, BodyLineLimit: bodyLineLimit})
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	var builder strings.Builder
	runtranscript.WriteSections(&builder, sections)
	writer := bufio.NewWriter(stdout)
	if _, err := writer.WriteString(builder.String()); err != nil {
		fmt.Fprintf(stderr, "%s: write transcript: %v\n", label, err)
		return exitFailure
	}
	if err := writer.Flush(); err != nil {
		fmt.Fprintf(stderr, "%s: write transcript: %v\n", label, err)
		return exitFailure
	}
	return exitSuccess
}

// runFinetuneExport writes the supervised and preference corpora for one run.
//
// Both files are written, always, even when a run yields nothing for one of
// them. An empty sft.jsonl beside a report saying why is an answer; a missing
// file is indistinguishable from a command that failed silently.
func runFinetuneExport(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	invocation commandInvocation,
) int {
	const label = "codeflux-dev finetune-export"
	if strings.TrimSpace(invocation.Out) == "" {
		fmt.Fprintf(stderr, "%s: --out DIRECTORY is required\n", label)
		return exitUsage
	}
	outputDirectory, err := filepath.Abs(invocation.Out)
	if err != nil {
		fmt.Fprintf(stderr, "%s: resolve --out: %v\n", label, err)
		return exitUsage
	}
	if code := refuseNonArtifactRepositoryOutput(stderr, label, outputDirectory); code != exitSuccess {
		return code
	}
	repositories, taskID, runID, code := openTranscriptRun(ctx, stderr, label, invocation)
	if code != exitSuccess {
		return code
	}
	defer repositories.close()

	transcript, err := runtranscript.Load(ctx, repositories.repositories, taskID, runID)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	if err := os.MkdirAll(outputDirectory, 0o700); err != nil {
		fmt.Fprintf(stderr, "%s: create output directory: %v\n", label, err)
		return exitFailure
	}
	supervisedPath := filepath.Join(outputDirectory, "sft.jsonl")
	preferencePath := filepath.Join(outputDirectory, "preference.jsonl")
	supervisedFile, err := createExclusive(supervisedPath)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	preferenceFile, err := createExclusive(preferencePath)
	if err != nil {
		_ = supervisedFile.Close()
		_ = os.Remove(supervisedPath)
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	supervisedWriter := bufio.NewWriter(supervisedFile)
	preferenceWriter := bufio.NewWriter(preferenceFile)
	result, exportErr := runtranscript.Export(transcript, supervisedWriter, preferenceWriter)
	closeErr := errors.Join(
		supervisedWriter.Flush(), preferenceWriter.Flush(),
		supervisedFile.Close(), preferenceFile.Close(),
	)
	if exportErr != nil || closeErr != nil {
		_ = os.Remove(supervisedPath)
		_ = os.Remove(preferencePath)
		fmt.Fprintf(stderr, "%s: %v\n", label, errors.Join(exportErr, closeErr))
		return exitFailure
	}
	fmt.Fprintf(stdout, "supervised examples: %d -> %s\n",
		result.SupervisedExamples, supervisedPath)
	fmt.Fprintf(stdout, "preference pairs: %d -> %s\n",
		result.PreferencePairs, preferencePath)
	for _, note := range transcript.Notes {
		fmt.Fprintf(stdout, "note: %s\n", note)
	}
	for _, note := range result.Notes {
		fmt.Fprintf(stdout, "note: %s\n", note)
	}
	return exitSuccess
}

// transcriptRun holds the open database behind one transcript command.
type transcriptRun struct {
	database     *storage.Database
	repositories *storage.Repositories
}

func (run transcriptRun) close() {
	if run.database != nil {
		_ = run.database.Close(context.Background())
	}
}

// openTranscriptRun resolves the database, task, and run both commands need.
//
// When no task is named it takes the sole task in the database and refuses
// when there is more than one, rather than picking the first: a transcript
// silently rendered for the wrong task of a multi-task database is worse than
// an error, because nothing about the output would look wrong.
func openTranscriptRun(
	ctx context.Context,
	stderr io.Writer,
	label string,
	invocation commandInvocation,
) (transcriptRun, domain.TaskID, string, int) {
	if len(invocation.Positional) == 0 {
		fmt.Fprintf(stderr, "%s: expected <database> [task-id]\n", label)
		return transcriptRun{}, domain.TaskID{}, "", exitUsage
	}
	databasePath, err := filepath.Abs(invocation.Positional[0])
	if err != nil {
		fmt.Fprintf(stderr, "%s: resolve database: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitUsage
	}
	if info, statErr := os.Stat(databasePath); statErr != nil || info.IsDir() {
		if statErr == nil {
			statErr = errors.New("path is a directory")
		}
		fmt.Fprintf(stderr, "%s: database does not name an existing file: %v\n", label, statErr)
		return transcriptRun{}, domain.TaskID{}, "", exitUsage
	}
	requestedTask := ""
	if len(invocation.Positional) >= 2 {
		requestedTask = invocation.Positional[1]
		if _, parseErr := domain.ParseTaskID(requestedTask); parseErr != nil {
			fmt.Fprintf(stderr, "%s: task identity: %v\n", label, parseErr)
			return transcriptRun{}, domain.TaskID{}, "", exitUsage
		}
	}
	database, err := storage.Open(ctx, storage.OpenOptions{Path: databasePath})
	if err != nil {
		fmt.Fprintf(stderr, "%s: open database: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		_ = database.Close(ctx)
		fmt.Fprintf(stderr, "%s: repositories: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	run := transcriptRun{database: database, repositories: repositories}

	tasks, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectTask, ID: requestedTask, Limit: 2,
	})
	if err != nil {
		run.close()
		fmt.Fprintf(stderr, "%s: inspect task: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	if len(tasks.Rows) == 0 {
		run.close()
		fmt.Fprintf(stderr, "%s: the database contains no matching task\n", label)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	if requestedTask == "" && len(tasks.Rows) > 1 {
		run.close()
		fmt.Fprintf(stderr, "%s: the database retains more than one task; name the one to render\n", label)
		return transcriptRun{}, domain.TaskID{}, "", exitUsage
	}
	taskID, err := domain.ParseTaskID(tasks.Rows[0].Fields["id"])
	if err != nil {
		run.close()
		fmt.Fprintf(stderr, "%s: parse stored task identity: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	runs, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectRun, TaskID: taskID.String(), Limit: 1,
	})
	if err != nil {
		run.close()
		fmt.Fprintf(stderr, "%s: inspect run: %v\n", label, err)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	if len(runs.Rows) == 0 {
		run.close()
		fmt.Fprintf(stderr, "%s: the task retains no run, so it has no turns\n", label)
		return transcriptRun{}, domain.TaskID{}, "", exitFailure
	}
	return run, taskID, runs.Rows[0].Fields["id"], exitSuccess
}

// refuseNonArtifactRepositoryOutput keeps a corpus out of the tracked tree.
//
// A fine-tuning corpus is disposable derived output, and the repository has
// exactly one root for that. Writing JSONL next to the source is how a
// multi-megabyte redacted dump ends up in a commit.
func refuseNonArtifactRepositoryOutput(stderr io.Writer, label, outputPath string) int {
	repository, err := repositoryRoot()
	if err != nil {
		return exitSuccess
	}
	relative, relErr := filepath.Rel(repository, outputPath)
	insideRepository := relErr == nil && relative != ".." &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator))
	if insideRepository && !isRepositoryArtifactChild(repository, outputPath) {
		fmt.Fprintf(stderr, "%s: repository-local output must be beneath .artifacts\n", label)
		return exitUsage
	}
	return exitSuccess
}

// createExclusive refuses to overwrite an existing corpus file.
//
// Appending to a corpus from a second run would silently blend two runs'
// examples into one file with no boundary, and truncating one would discard
// work with no warning. Refusing makes the operator choose.
func createExclusive(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("%s already exists; remove it manually to regenerate", path)
		}
		return nil, fmt.Errorf("create %s: %w", path, err)
	}
	return file, nil
}
