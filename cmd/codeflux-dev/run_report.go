package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

const (
	runReportTransitionLimit  = 500
	runReportSourceFileLimit  = 512 << 10
	runReportSourceTotalLimit = 2 << 20
)

type runReportTask struct {
	ID        domain.TaskID
	State     string
	RiskLevel string
	CreatedAt time.Time
}

type runReportRun struct {
	ID        string
	State     string
	CreatedAt time.Time
}

type runReportAttempt struct {
	Number uint64
	Stages []storage.PipelineStageRecord
}

type runReportTransition struct {
	Attempt            uint64
	Ordinal            uint64
	Gate               string
	Failure            string
	Rung               string
	Outcome            string
	NextRung           string
	RoutingActor       string
	RoutingRationale   string
	ProgressVectorJSON string
	RecordedAt         time.Time
}

type runReportSource struct {
	Path      string
	Content   string
	SizeBytes int
}

type runReportToolResult struct {
	ID             string
	PlanRevision   string
	PlanStepID     string
	ModelRequestID string
	ToolName       string
	SchemaVersion  string
	ArgumentsJSON  string
	State          string
	ResultJSON     string
	RecordedAt     time.Time
}

type runReportData struct {
	DatabasePath string
	SourceRoot   string
	Task         runReportTask
	Run          runReportRun
	Attempts     []runReportAttempt
	Transitions  []runReportTransition
	ToolResults  []runReportToolResult
	Sources      []runReportSource
	SourceNotes  []string
}

// runReport materializes a read-only projection of one retained run. SQLite
// remains authoritative; the text file exists only so repeated human review
// does not need a model to reconstruct the same workflow narration.
func runReport(
	ctx context.Context,
	stdout io.Writer,
	stderr io.Writer,
	invocation commandInvocation,
) int {
	const label = "codeflux-dev run-report"
	if len(invocation.Positional) == 0 {
		fmt.Fprintf(stderr, "%s: expected <database> [task-id] [source-root] [output]\n", label)
		return exitUsage
	}
	databasePath, err := filepath.Abs(invocation.Positional[0])
	if err != nil {
		fmt.Fprintf(stderr, "%s: resolve database: %v\n", label, err)
		return exitUsage
	}
	if info, statErr := os.Stat(databasePath); statErr != nil || info.IsDir() {
		if statErr == nil {
			statErr = errors.New("path is a directory")
		}
		fmt.Fprintf(stderr, "%s: database does not name an existing file: %v\n", label, statErr)
		return exitUsage
	}
	var requestedTask string
	if len(invocation.Positional) >= 2 {
		requestedTask = invocation.Positional[1]
		if _, parseErr := domain.ParseTaskID(requestedTask); parseErr != nil {
			fmt.Fprintf(stderr, "%s: task identity: %v\n", label, parseErr)
			return exitUsage
		}
	}

	database, err := storage.Open(ctx, storage.OpenOptions{Path: databasePath})
	if err != nil {
		fmt.Fprintf(stderr, "%s: open database: %v\n", label, err)
		return exitFailure
	}
	defer func() { _ = database.Close(ctx) }()
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		fmt.Fprintf(stderr, "%s: repositories: %v\n", label, err)
		return exitFailure
	}

	data, err := loadRunReportData(ctx, repositories, databasePath, requestedTask)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %v\n", label, err)
		return exitFailure
	}
	if len(invocation.Positional) >= 3 {
		data.SourceRoot, err = filepath.Abs(invocation.Positional[2])
	} else {
		data.SourceRoot, err = discoverRunReportSourceRoot(filepath.Dir(databasePath), data.Task.ID.String())
	}
	if err != nil {
		fmt.Fprintf(stderr, "%s: source root: %v\n", label, err)
		return exitFailure
	}
	data.Sources, data.SourceNotes, err = collectRunReportSources(data.SourceRoot)
	if err != nil {
		fmt.Fprintf(stderr, "%s: collect generated source: %v\n", label, err)
		return exitFailure
	}

	outputPath := filepath.Join(filepath.Dir(databasePath), "run-report.txt")
	if len(invocation.Positional) >= 4 {
		outputPath, err = filepath.Abs(invocation.Positional[3])
		if err != nil {
			fmt.Fprintf(stderr, "%s: resolve output: %v\n", label, err)
			return exitUsage
		}
	}
	if repository, rootErr := repositoryRoot(); rootErr == nil {
		relative, relErr := filepath.Rel(repository, outputPath)
		insideRepository := relErr == nil && relative != ".." &&
			!strings.HasPrefix(relative, ".."+string(filepath.Separator))
		if insideRepository && !isRepositoryArtifactChild(repository, outputPath) {
			fmt.Fprintf(stderr, "%s: repository-local output must be beneath .artifacts\n", label)
			return exitUsage
		}
	}
	file, err := os.OpenFile(outputPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			fmt.Fprintf(stderr, "%s: %s already exists; remove it manually to regenerate\n", label, outputPath)
			return exitFailure
		}
		fmt.Fprintf(stderr, "%s: create report: %v\n", label, err)
		return exitFailure
	}
	writer := bufio.NewWriter(file)
	renderErr := writeRunReport(writer, data)
	flushErr := writer.Flush()
	closeErr := file.Close()
	if renderErr != nil || flushErr != nil || closeErr != nil {
		_ = os.Remove(outputPath)
		fmt.Fprintf(stderr, "%s: write report: %v\n", label, errors.Join(renderErr, flushErr, closeErr))
		return exitFailure
	}
	fmt.Fprintf(stdout, "run report: %s\n", outputPath)
	fmt.Fprintf(stdout, "task: %s (%s), attempts: %d, source files: %d\n",
		data.Task.ID, data.Task.State, len(data.Attempts), len(data.Sources))
	return exitSuccess
}

func loadRunReportData(
	ctx context.Context,
	repositories *storage.Repositories,
	databasePath, requestedTask string,
) (runReportData, error) {
	tasks, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectTask, ID: requestedTask, Limit: 1,
	})
	if err != nil {
		return runReportData{}, fmt.Errorf("inspect task: %w", err)
	}
	if len(tasks.Rows) == 0 {
		return runReportData{}, errors.New("the database contains no matching task")
	}
	fields := tasks.Rows[0].Fields
	taskID, err := domain.ParseTaskID(fields["id"])
	if err != nil {
		return runReportData{}, fmt.Errorf("parse stored task identity: %w", err)
	}
	createdAt, err := parseReportMicros(fields["created_at_unix_micros"])
	if err != nil {
		return runReportData{}, fmt.Errorf("parse task creation time: %w", err)
	}
	data := runReportData{
		DatabasePath: databasePath,
		Task:         runReportTask{ID: taskID, State: fields["state"], RiskLevel: fields["risk_level"], CreatedAt: createdAt},
	}
	runs, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectRun, TaskID: taskID.String(), Limit: 1,
	})
	if err != nil {
		return runReportData{}, fmt.Errorf("inspect run: %w", err)
	}
	if len(runs.Rows) != 0 {
		runCreatedAt, parseErr := parseReportMicros(runs.Rows[0].Fields["created_at_unix_micros"])
		if parseErr != nil {
			return runReportData{}, fmt.Errorf("parse run creation time: %w", parseErr)
		}
		data.Run = runReportRun{ID: runs.Rows[0].Fields["id"], State: runs.Rows[0].Fields["state"], CreatedAt: runCreatedAt}
	}
	nextAttempt, err := repositories.NextPipelineAttempt(ctx, taskID)
	if err != nil {
		return runReportData{}, fmt.Errorf("read attempts: %w", err)
	}
	for attempt := uint64(1); attempt < nextAttempt; attempt++ {
		stages, listErr := repositories.ListPipelineStages(ctx, taskID, attempt)
		if listErr != nil {
			return runReportData{}, fmt.Errorf("read attempt %d stages: %w", attempt, listErr)
		}
		if len(stages) != 0 {
			data.Attempts = append(data.Attempts, runReportAttempt{Number: attempt, Stages: stages})
		}
	}
	transitions, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectAttemptTransition, TaskID: taskID.String(), Limit: runReportTransitionLimit,
	})
	if err != nil {
		return runReportData{}, fmt.Errorf("inspect attempt transitions: %w", err)
	}
	if transitions.Truncated {
		return runReportData{}, fmt.Errorf("attempt transition count exceeds report bound %d", runReportTransitionLimit)
	}
	for _, row := range transitions.Rows {
		transition, parseErr := parseRunReportTransition(row.Fields)
		if parseErr != nil {
			return runReportData{}, parseErr
		}
		data.Transitions = append(data.Transitions, transition)
	}
	sort.Slice(data.Transitions, func(i, j int) bool {
		if data.Transitions[i].Attempt != data.Transitions[j].Attempt {
			return data.Transitions[i].Attempt < data.Transitions[j].Attempt
		}
		return data.Transitions[i].Ordinal < data.Transitions[j].Ordinal
	})
	tools, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectAgentToolResult, TaskID: taskID.String(),
		Limit: runReportTransitionLimit,
	})
	if err != nil {
		return runReportData{}, fmt.Errorf("inspect agent tool results: %w", err)
	}
	if tools.Truncated {
		return runReportData{}, fmt.Errorf(
			"agent tool result count exceeds report bound %d",
			runReportTransitionLimit)
	}
	for _, row := range tools.Rows {
		tool, parseErr := parseRunReportToolResult(row.Fields)
		if parseErr != nil {
			return runReportData{}, parseErr
		}
		data.ToolResults = append(data.ToolResults, tool)
	}
	return data, nil
}

func parseRunReportToolResult(fields map[string]string) (runReportToolResult, error) {
	recordedAt, err := parseReportMicros(fields["created_at_unix_micros"])
	if err != nil {
		return runReportToolResult{}, fmt.Errorf("parse agent tool result time: %w", err)
	}
	return runReportToolResult{
		ID: fields["id"], PlanRevision: fields["plan_revision"],
		PlanStepID: fields["plan_step_id"], ModelRequestID: fields["model_request_id"],
		ToolName: fields["tool_name"], SchemaVersion: fields["tool_schema_version"],
		ArgumentsJSON: fields["arguments_redacted_json"], State: fields["state"],
		ResultJSON: fields["result_redacted_json"], RecordedAt: recordedAt,
	}, nil
}

func parseRunReportTransition(fields map[string]string) (runReportTransition, error) {
	attempt, err := strconv.ParseUint(fields["attempt"], 10, 64)
	if err != nil {
		return runReportTransition{}, fmt.Errorf("parse transition attempt: %w", err)
	}
	ordinal, err := strconv.ParseUint(fields["ordinal"], 10, 64)
	if err != nil {
		return runReportTransition{}, fmt.Errorf("parse transition ordinal: %w", err)
	}
	recordedAt, err := parseReportMicros(fields["recorded_at_unix_micros"])
	if err != nil {
		return runReportTransition{}, fmt.Errorf("parse transition time: %w", err)
	}
	failure := fields["normalized_failure"]
	if failure == "(null)" {
		failure = ""
	}
	return runReportTransition{
		Attempt: attempt, Ordinal: ordinal, Gate: fields["gate"], Failure: failure,
		Rung: fields["rung"], Outcome: fields["outcome"], NextRung: fields["next_rung"],
		RoutingActor: fields["routing_actor"], RoutingRationale: fields["routing_rationale_redacted"],
		ProgressVectorJSON: fields["progress_vector_json"], RecordedAt: recordedAt,
	}, nil
}

func parseReportMicros(value string) (time.Time, error) {
	micros, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMicro(micros).UTC(), nil
}

func discoverRunReportSourceRoot(runRoot, taskID string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(runRoot, "worktrees", "*", taskID+"*"))
	if err != nil {
		return "", err
	}
	for _, suffix := range []string{"", ".verified", ".discarded"} {
		var preferred []string
		for _, match := range matches {
			if filepath.Base(match) == taskID+suffix {
				preferred = append(preferred, match)
			}
		}
		if len(preferred) == 1 {
			return preferred[0], nil
		}
		if len(preferred) > 1 {
			return "", fmt.Errorf("found %d retained %s worktrees for task %s", len(preferred), valueOrDash(suffix), taskID)
		}
	}
	fallback := filepath.Join(runRoot, "repo")
	if info, statErr := os.Stat(fallback); statErr == nil && info.IsDir() {
		return fallback, nil
	}
	return "", fmt.Errorf("no retained worktree or repository found for task %s", taskID)
}

func collectRunReportSources(root string) ([]runReportSource, []string, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, nil, err
	}
	if !info.IsDir() {
		return nil, nil, errors.New("source root is not a directory")
	}
	var sources []runReportSource
	var notes []string
	total := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && (entry.Name() == ".git" || strings.HasPrefix(entry.Name(), ".codeflux-")) {
				return filepath.SkipDir
			}
			return nil
		}
		extension := strings.ToLower(filepath.Ext(entry.Name()))
		if extension != ".go" && entry.Name() != "go.mod" && entry.Name() != "go.sum" {
			return nil
		}
		fileInfo, infoErr := entry.Info()
		if infoErr != nil {
			return infoErr
		}
		relative, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		if fileInfo.Size() > runReportSourceFileLimit {
			notes = append(notes, fmt.Sprintf("%s omitted: %d bytes exceeds per-file bound %d", filepath.ToSlash(relative), fileInfo.Size(), runReportSourceFileLimit))
			return nil
		}
		if total+int(fileInfo.Size()) > runReportSourceTotalLimit {
			notes = append(notes, fmt.Sprintf("%s omitted: report source total would exceed %d bytes", filepath.ToSlash(relative), runReportSourceTotalLimit))
			return nil
		}
		content, readErr := os.ReadFile(path)
		if readErr != nil {
			return readErr
		}
		total += len(content)
		sources = append(sources, runReportSource{Path: filepath.ToSlash(relative), Content: string(content), SizeBytes: len(content)})
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	sort.Slice(sources, func(i, j int) bool { return sources[i].Path < sources[j].Path })
	sort.Strings(notes)
	return sources, notes, nil
}

func writeRunReport(output io.Writer, data runReportData) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}
	if err := write("CODEFLUX DETERMINISTIC RUN REPORT\n=================================\n"); err != nil {
		return err
	}
	if err := write("database:    %s\ntask:        %s\ntask state:  %s\nrisk:        %s\ntask created: %s\nrun:         %s\nrun state:   %s\nrun created: %s\nsource root: %s\nattempts:    %d\n\n",
		data.DatabasePath, data.Task.ID, data.Task.State, data.Task.RiskLevel,
		data.Task.CreatedAt.Format(time.RFC3339Nano), valueOrDash(data.Run.ID), valueOrDash(data.Run.State),
		formatReportTime(data.Run.CreatedAt), data.SourceRoot, len(data.Attempts)); err != nil {
		return err
	}

	if err := write("ASCII WORKFLOW\n--------------\n[task %s]\n", data.Task.ID); err != nil {
		return err
	}
	transitionsByAttempt := make(map[uint64][]runReportTransition)
	for _, transition := range data.Transitions {
		transitionsByAttempt[transition.Attempt] = append(transitionsByAttempt[transition.Attempt], transition)
	}
	for index, attempt := range data.Attempts {
		counts := stageStateCounts(attempt.Stages)
		model := attemptModel(attempt.Stages)
		if err := write("  |\n  +-- attempt %02d  model=%s  stages=%d  satisfied=%d failed=%d blocked=%d skipped=%d\n",
			attempt.Number, model, len(attempt.Stages), counts[pipeline.StateSatisfied], counts[pipeline.StateFailed],
			counts[pipeline.StateBlocked], counts[pipeline.StateSkipped]+counts[pipeline.StateNotImplemented]); err != nil {
			return err
		}
		for _, transition := range transitionsByAttempt[attempt.Number] {
			if err := write("  |     +-- gate=%s -> %s  rung=%s", transition.Gate, transition.Outcome, transition.Rung); err != nil {
				return err
			}
			if transition.NextRung != "" {
				if err := write("  next=%s", transition.NextRung); err != nil {
					return err
				}
			}
			if err := write("\n"); err != nil {
				return err
			}
		}
		if index == len(data.Attempts)-1 {
			if err := write("  |\n  +-- terminal task state: %s\n", data.Task.State); err != nil {
				return err
			}
		}
	}

	if err := write("\nATTEMPT AND STAGE DATA\n----------------------\n"); err != nil {
		return err
	}
	for _, attempt := range data.Attempts {
		if err := write("\n+ ATTEMPT %02d\n", attempt.Number); err != nil {
			return err
		}
		for _, transition := range transitionsByAttempt[attempt.Number] {
			if err := write("| transition[%d]: gate=%s outcome=%s rung=%s next=%s at=%s\n|   routing actor: %s\n|   routing rationale: %s\n",
				transition.Ordinal, transition.Gate, transition.Outcome, transition.Rung, valueOrDash(transition.NextRung),
				transition.RecordedAt.Format(time.RFC3339Nano), transition.RoutingActor, transition.RoutingRationale); err != nil {
				return err
			}
			if transition.Failure != "" {
				if err := write("|   failure: %s\n", transition.Failure); err != nil {
					return err
				}
			}
			if err := write("|   progress: %s\n", canonicalReportJSON(transition.ProgressVectorJSON)); err != nil {
				return err
			}
		}
		for _, stage := range attempt.Stages {
			duration := "unmeasured"
			if stage.ElapsedMeasured {
				duration = stage.Duration().Round(time.Microsecond).String()
			}
			if err := write("|\n+-- %02d %-26s [%s]\n|   duration: %s\n|   model: %s\n|   method/source: %s / %s\n|   assurance/independence: %s / %s\n|   rationale code: %s\n|   detail: %s\n|   decision: %s\n|   claims: %s\n|   evidence: %s\n",
				stage.Stage, stage.Name, strings.ToUpper(string(stage.State)), duration,
				valueOrDash(stage.Decision.CandidateModel), stage.Decision.VerificationMethod,
				stage.Decision.EvidenceSource, stage.Decision.AssuranceStrength, stage.Decision.Independence,
				stage.Decision.RationaleCode, valueOrDash(stage.DetailRedacted),
				stage.Decision.RationaleRedacted, strings.Join(stage.Decision.Claims, ", "),
				canonicalReportJSON(stage.EvidenceJSON)); err != nil {
				return err
			}
		}
	}

	if err := write("\nTOOL JOURNAL\n------------\nEvery model-originated tool result is shown in durable chronological order.\n"); err != nil {
		return err
	}
	if len(data.ToolResults) == 0 {
		if err := write("(no completed tool calls recorded)\n"); err != nil {
			return err
		}
	}
	for index, tool := range data.ToolResults {
		if err := write("\n+-- tool %03d  %s  [%s]\n|   at: %s\n|   plan: revision %s step %s\n|   model request: %s\n|   schema: %s\n|   arguments: %s\n|   result: %s\n",
			index+1, tool.ToolName, strings.ToUpper(tool.State),
			tool.RecordedAt.Format(time.RFC3339Nano), tool.PlanRevision,
			tool.PlanStepID, tool.ModelRequestID, tool.SchemaVersion,
			canonicalReportJSON(tool.ArgumentsJSON),
			canonicalReportJSON(tool.ResultJSON)); err != nil {
			return err
		}
	}

	if err := write("\nGENERATED SOURCE\n----------------\nFiles are line-numbered and reproduced from the retained candidate worktree.\n"); err != nil {
		return err
	}
	for _, note := range data.SourceNotes {
		if err := write("NOTE: %s\n", note); err != nil {
			return err
		}
	}
	for _, source := range data.Sources {
		if err := write("\n+-- %s (%d bytes)\n", source.Path, source.SizeBytes); err != nil {
			return err
		}
		lines := strings.Split(strings.ReplaceAll(source.Content, "\r\n", "\n"), "\n")
		for index, line := range lines {
			if index == len(lines)-1 && line == "" {
				continue
			}
			if err := write("%5d | %s\n", index+1, line); err != nil {
				return err
			}
		}
	}
	return nil
}

func stageStateCounts(stages []storage.PipelineStageRecord) map[pipeline.State]int {
	counts := make(map[pipeline.State]int)
	for _, stage := range stages {
		counts[stage.State]++
	}
	return counts
}

func attemptModel(stages []storage.PipelineStageRecord) string {
	models := make(map[string]struct{})
	for _, stage := range stages {
		if stage.Decision.CandidateModel != "" {
			models[stage.Decision.CandidateModel] = struct{}{}
		}
	}
	values := make([]string, 0, len(models))
	for model := range models {
		values = append(values, model)
	}
	sort.Strings(values)
	if len(values) == 0 {
		return "-"
	}
	return strings.Join(values, ",")
}

func canonicalReportJSON(raw string) string {
	if raw == "" || raw == "(null)" {
		return "{}"
	}
	var value any
	if err := json.Unmarshal([]byte(raw), &value); err != nil {
		return raw
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return raw
	}
	return string(encoded)
}

func valueOrDash(value string) string {
	if strings.TrimSpace(value) == "" || value == "(null)" {
		return "-"
	}
	return value
}

func formatReportTime(value time.Time) string {
	if value.IsZero() {
		return "-"
	}
	return value.Format(time.RFC3339Nano)
}
