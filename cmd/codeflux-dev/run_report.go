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
	"codeflux.dev/codeflux/internal/runtranscript"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/workspace"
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

type runReportPlanningGraph struct {
	ID, RunID, State, RepositoryRevision string
	RequirementRevision, CurrentRevision uint64
	CreatedAt, UpdatedAt                 time.Time
}

type runReportPlanningTurn struct {
	ID, GraphID, Phase, Subject, State, DispatchKey, RepairReviewID string
	Model, Provider, Lineage, Effort, RouteBasis                    string
	PromptSHA, ReplayPromptSHA, SchemaSHA                           string
	ReplySHA, EventSHA, UsageJSON                                   string
	DecodeResult, SemanticResult, Rejection                         string
	TurnSource, DerivationRuleID, DerivationRuleVersion             string
	ProducerRank, PredecessorRevision, AcceptedRevision             uint64
	CreatedAt, UpdatedAt                                            time.Time
}

type runReportPlanningReview struct {
	ID, GraphID, TurnID, Reviewer, Provider, Lineage, Status, ReportSHA, Report string
	FrontierRevision, ReviewerRank                                              uint64
	CreatedAt                                                                   time.Time
}

type runReportPlanningFinding struct {
	ID, GraphID, TurnID, ReviewID, FindingID, Severity, Span, Invariant string
	Counterexample, Regression, Disposition                             string
	FrontierRevision                                                    uint64
	BlocksSuccessors                                                    bool
	CreatedAt                                                           time.Time
}

type runReportPlanningResolution struct {
	ReviewID, GraphID, ResolverTurnID, Evidence string
	ResolvedFrontierRevision                    uint64
	CreatedAt                                   time.Time
}

// runReportPlanningAnnotation is one host-side correction or demoted-gate note
// retained with an accepted planning revision (PIPE-147b, PIPE-147c).
//
// It appears in the journal beneath the turn that produced it. Without it the
// report shows a candidate that was accepted and says nothing about the two
// gates that stopped refusing to accept it, which reads as a clean answer.
type runReportPlanningAnnotation struct {
	ID, GraphID, TurnID            string
	Phase, Gate, Class             string
	TargetID, Field, Before, After string
	Note                           string
	Revision, Ordinal              uint64
	CreatedAt                      time.Time
}

type runReportData struct {
	DatabasePath string
	// ReviewMetadata is the run's own self-description (operator directive
	// 2026-08-23): friendly name, prompt, operator identity, harness
	// revision, launch configuration.
	ReviewMetadata             []storage.RunReviewMetadataEntry
	SourceRoot                 string
	Task                       runReportTask
	Run                        runReportRun
	Attempts                   []runReportAttempt
	Transitions                []runReportTransition
	ToolResults                []runReportToolResult
	PlanningGraphs             []runReportPlanningGraph
	PlanningTurns              []runReportPlanningTurn
	PlanningReviews            []runReportPlanningReview
	PlanningFindings           []runReportPlanningFinding
	PlanningResolutions        []runReportPlanningResolution
	PlanningAnnotations        []runReportPlanningAnnotation
	ProviderAttemptAttribution []storage.PlanningProviderAttemptAttribution
	Sources                    []runReportSource
	SourceNotes                []string
	VerifiedCandidate          *runReportVerifiedCandidate
	// Decisions is the run's decision tree (PIPE-168a): the ordered stream
	// of what this run decided, derived from the same durable rows the rest
	// of this struct renders at full depth.
	Decisions decisionStream
}

type runReportVerifiedCandidate struct {
	RunID      string
	Revision   uint64
	DiffSHA256 string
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
	requestedSourceRoot := ""
	if len(invocation.Positional) >= 3 {
		requestedSourceRoot = invocation.Positional[2]
	}
	if err := bindRunReportVerifiedSources(
		ctx, repositories, &data, requestedSourceRoot,
	); err != nil {
		fmt.Fprintf(stderr, "%s: bind generated source: %v\n", label, err)
		return exitFailure
	}
	// The decision stream is the default report's spine, so a run whose
	// decisions cannot be derived is a failure to report, not a report with a
	// missing section.
	decisions, err := loadDecisionStream(
		ctx, databasePath, data.Task.ID.String(), data.Run.ID)
	if err != nil {
		fmt.Fprintf(stderr, "%s: derive decisions: %v\n", label, err)
		return exitFailure
	}
	data.Decisions = decisions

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
	// PIPE-168b's view is composed in here rather than reached for inside the
	// renderer: the report is a caller of the transcript, not its owner, and
	// the repositories handle it needs is already open on this path.
	transcript := func(ctx context.Context) ([]reportSection, error) {
		sections, err := runtranscript.TranscriptSections(
			ctx, repositories, runtranscript.Request{
				TaskID: data.Task.ID, RunID: data.Run.ID,
			})
		if err != nil {
			return nil, err
		}
		rendered := make([]reportSection, 0, len(sections))
		for _, section := range sections {
			rendered = append(rendered, reportSection{
				Title: section.Title,
				Body:  strings.Join(section.Lines, "\n"),
			})
		}
		return rendered, nil
	}
	renderErr := writeRunReport(ctx, writer, data,
		reportLayers{Transcript: invocation.Transcript, Full: invocation.Full},
		transcript)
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
	if metadata, metadataErr := repositories.ListRunReviewMetadata(ctx); metadataErr == nil {
		data.ReviewMetadata = metadata
	}
	candidate, candidateErr := repositories.GetLatestCompletionCandidateForTask(ctx, taskID)
	if candidateErr != nil && !errors.Is(candidateErr, storage.ErrNotFound) {
		return runReportData{}, fmt.Errorf("read verified completion candidate: %w", candidateErr)
	}
	runID := ""
	if candidateErr == nil {
		runID = candidate.RunID.String()
	}
	runs, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectRun, TaskID: taskID.String(), RunID: runID, Limit: 1,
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
	if data.Run.ID != "" {
		if err := loadRunReportPlanningJournal(ctx, repositories, &data); err != nil {
			return runReportData{}, err
		}
		attribution, attributionErr := repositories.ListPlanningProviderAttemptAttribution(ctx, data.Run.ID)
		if attributionErr != nil {
			return runReportData{}, fmt.Errorf("read planning provider attempt attribution: %w", attributionErr)
		}
		data.ProviderAttemptAttribution = attribution
	}
	if candidateErr == nil {
		data.VerifiedCandidate = &runReportVerifiedCandidate{
			RunID: candidate.RunID.String(), Revision: candidate.Revision,
			DiffSHA256: candidate.DiffSHA256,
		}
	}
	lastAttempt, err := repositories.LastPipelineAttemptForRun(ctx, taskID, data.Run.ID)
	if err != nil {
		return runReportData{}, fmt.Errorf("read attempts: %w", err)
	}
	for attempt := uint64(1); attempt <= lastAttempt; attempt++ {
		stages, listErr := repositories.ListPipelineStagesForRun(ctx, taskID, data.Run.ID, attempt)
		if listErr != nil {
			return runReportData{}, fmt.Errorf("read attempt %d stages: %w", attempt, listErr)
		}
		if len(stages) != 0 {
			data.Attempts = append(data.Attempts, runReportAttempt{Number: attempt, Stages: stages})
		}
	}
	transitions, err := repositories.Inspect(ctx, storage.InspectionQuery{
		Entity: storage.InspectAttemptTransition, TaskID: taskID.String(), RunID: data.Run.ID, Limit: runReportTransitionLimit,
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
		Entity: storage.InspectAgentToolResult, TaskID: taskID.String(), RunID: data.Run.ID,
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

// bindRunReportVerifiedSources binds every rendered byte to the immutable
// completion candidate and the task's durable canonical worktree. Intermediate
// runs remain reportable, but their live source is deliberately omitted: a
// passing stage or an in-memory checkpoint is not a completion candidate.
func bindRunReportVerifiedSources(
	ctx context.Context,
	repositories *storage.Repositories,
	data *runReportData,
	requestedRoot string,
) error {
	if data.VerifiedCandidate == nil {
		// PIPE-150h: a run that converged behaviorally but was never
		// promoted used to be indistinguishable from one that wrote nothing
		// — pass 38 of rung 151 had a byte-exact program in its retained
		// worktree while its report said "source files: 0". The worktree's
		// source is now rendered anyway, under a label that says exactly
		// what it is and is not: the digest below is computed by this report
		// at reading time, not by a promotion record, so the binding is to
		// the moment of reporting rather than to a verified candidate.
		binding, err := repositories.GetWorktreeBinding(ctx, data.Task.ID)
		if err != nil {
			data.SourceNotes = append(data.SourceNotes,
				"generated source omitted: this run has no verified completion "+
					"candidate and no canonical worktree binding could be read: "+
					err.Error())
			return nil
		}
		selected, err := selectRunReportSourceRoot(
			binding.WorktreePath, requestedRoot,
		)
		if err != nil {
			return err
		}
		digest, err := workspace.ProducedTreeSHA256(selected)
		if err != nil {
			data.SourceNotes = append(data.SourceNotes,
				"generated source omitted: this run has no verified completion "+
					"candidate and the retained worktree could not be digested: "+
					err.Error())
			return nil
		}
		sources, notes, err := collectRunReportSources(selected)
		if err != nil {
			return fmt.Errorf("collect unpromoted generated source: %w", err)
		}
		data.SourceNotes = append(data.SourceNotes,
			"UNPROMOTED WORKTREE SOURCE: no verified completion candidate "+
				"exists, so the files below are the retained worktree as found "+
				"at reporting time, digest sha256 "+digest+" computed by this "+
				"report rather than by a promotion record")
		data.SourceNotes = append(data.SourceNotes, notes...)
		data.SourceRoot, data.Sources = selected, sources
		return nil
	}
	binding, err := repositories.GetWorktreeBinding(ctx, data.Task.ID)
	if err != nil {
		return fmt.Errorf("read canonical worktree binding: %w", err)
	}
	selected, err := selectRunReportSourceRoot(
		binding.WorktreePath, requestedRoot,
	)
	if err != nil {
		return err
	}
	if err := requireRunReportDiff(ctx, selected, data.VerifiedCandidate.DiffSHA256); err != nil {
		return err
	}
	sources, notes, err := collectRunReportSources(selected)
	if err != nil {
		return fmt.Errorf("collect generated source: %w", err)
	}
	// Check again after reading. A worktree changing during collection must not
	// produce a mixed snapshot with a previously-valid digest.
	if err := requireRunReportDiff(ctx, selected, data.VerifiedCandidate.DiffSHA256); err != nil {
		return fmt.Errorf("source changed while report was collected: %w", err)
	}
	data.SourceRoot, data.Sources = selected, sources
	data.SourceNotes = append(data.SourceNotes, notes...)
	return nil
}

func selectRunReportSourceRoot(bindingRoot, requestedRoot string) (string, error) {
	canonical, err := canonicalReportPath(bindingRoot)
	if err != nil {
		return "", fmt.Errorf("resolve canonical worktree binding: %w", err)
	}
	if strings.TrimSpace(requestedRoot) == "" {
		return canonical, nil
	}
	selected, err := canonicalReportPath(requestedRoot)
	if err != nil {
		return "", fmt.Errorf("resolve requested source root: %w", err)
	}
	if !sameReportPath(selected, canonical) {
		return "", fmt.Errorf(
			"requested source root %s is not the candidate's canonical worktree %s",
			selected, canonical,
		)
	}
	return selected, nil
}

func canonicalReportPath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(absolute)
}

func sameReportPath(left, right string) bool {
	return strings.EqualFold(filepath.Clean(left), filepath.Clean(right))
}

func requireRunReportDiff(ctx context.Context, root, expected string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	actual, err := workspace.ProducedTreeSHA256(root)
	if err != nil {
		return fmt.Errorf("identify candidate worktree: %w", err)
	}
	if actual != expected {
		return fmt.Errorf(
			"candidate diff sha256 mismatch: retained worktree has %s, verified candidate requires %s",
			actual, expected,
		)
	}
	return nil
}

func loadRunReportPlanningJournal(ctx context.Context, repositories *storage.Repositories, data *runReportData) error {
	queries := []struct {
		entity storage.InspectionEntity
		name   string
		load   func(map[string]string) error
	}{
		{storage.InspectPlanningGraph, "planning graphs", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			updated, err := parseReportMicros(f["updated_at_unix_micros"])
			if err != nil {
				return err
			}
			requirement, err := parseReportUint(f["requirement_revision"])
			if err != nil {
				return err
			}
			current, err := parseReportUint(f["current_revision"])
			if err != nil {
				return err
			}
			data.PlanningGraphs = append(data.PlanningGraphs, runReportPlanningGraph{ID: f["id"], RunID: f["run_id"], State: f["state"], RepositoryRevision: f["repository_revision"], RequirementRevision: requirement, CurrentRevision: current, CreatedAt: created, UpdatedAt: updated})
			return nil
		}},
		{storage.InspectPlanningPhaseTurn, "planning phase turns", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			updated, err := parseReportMicros(f["updated_at_unix_micros"])
			if err != nil {
				return err
			}
			predecessor, err := parseReportUint(f["predecessor_revision"])
			if err != nil {
				return err
			}
			accepted, err := parseNullableReportUint(f["accepted_revision"])
			if err != nil {
				return err
			}
			rank, err := parseReportUint(f["producer_rank"])
			if err != nil {
				return err
			}
			data.PlanningTurns = append(data.PlanningTurns, runReportPlanningTurn{ID: f["id"], GraphID: f["graph_id"], Phase: f["phase"], Subject: f["subject"], State: f["state"], DispatchKey: f["dispatch_key"], RepairReviewID: nullableReportText(f["repair_review_id"]), Model: f["model_identifier"], Provider: f["producer_provider"], Lineage: f["producer_lineage"], Effort: f["model_effort"], RouteBasis: f["route_basis_redacted"], PromptSHA: f["provider_prompt_sha256"], ReplayPromptSHA: f["replay_prompt_sha256"], SchemaSHA: f["schema_sha256"], ReplySHA: nullableReportText(f["reply_sha256"]), EventSHA: nullableReportText(f["event_sha256"]), UsageJSON: nullableReportText(f["usage_redacted_json"]), DecodeResult: nullableReportText(f["decode_result"]), SemanticResult: nullableReportText(f["semantic_result"]), Rejection: nullableReportText(f["rejection_redacted"]), TurnSource: f["turn_source"], DerivationRuleID: nullableReportText(f["derivation_rule_id"]), DerivationRuleVersion: nullableReportText(f["derivation_rule_version"]), ProducerRank: rank, PredecessorRevision: predecessor, AcceptedRevision: accepted, CreatedAt: created, UpdatedAt: updated})
			return nil
		}},
		{storage.InspectPlanningGateAnnotation, "planning gate annotations", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			revision, err := parseReportUint(f["revision"])
			if err != nil {
				return err
			}
			ordinal, err := parseReportUint(f["ordinal"])
			if err != nil {
				return err
			}
			data.PlanningAnnotations = append(data.PlanningAnnotations, runReportPlanningAnnotation{ID: f["id"], GraphID: f["graph_id"], TurnID: f["turn_id"], Phase: f["phase"], Gate: f["gate"], Class: f["class"], TargetID: f["target_id"], Field: f["field"], Before: f["before_value"], After: f["after_value"], Note: f["note_redacted"], Revision: revision, Ordinal: ordinal, CreatedAt: created})
			return nil
		}},
		{storage.InspectPlanningPhaseReview, "planning phase reviews", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			frontier, err := parseReportUint(f["frontier_revision"])
			if err != nil {
				return err
			}
			rank, err := parseReportUint(f["reviewer_rank"])
			if err != nil {
				return err
			}
			data.PlanningReviews = append(data.PlanningReviews, runReportPlanningReview{ID: f["id"], GraphID: f["graph_id"], TurnID: f["phase_turn_id"], Reviewer: f["reviewer_identifier"], Provider: f["reviewer_provider"], Lineage: f["reviewer_lineage"], Status: f["status"], ReportSHA: f["report_sha256"], Report: f["report_redacted"], FrontierRevision: frontier, ReviewerRank: rank, CreatedAt: created})
			return nil
		}},
		{storage.InspectPlanningHostileReview, "planning hostile findings", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			frontier, err := parseReportUint(f["frontier_revision"])
			if err != nil {
				return err
			}
			data.PlanningFindings = append(data.PlanningFindings, runReportPlanningFinding{ID: f["id"], GraphID: f["graph_id"], TurnID: f["phase_turn_id"], ReviewID: f["phase_review_id"], FindingID: f["finding_id"], Severity: f["severity"], Span: f["artifact_span_redacted"], Invariant: f["invariant_redacted"], Counterexample: f["counterexample_redacted"], Regression: f["regression_redacted"], Disposition: f["disposition"], FrontierRevision: frontier, BlocksSuccessors: f["blocks_successors"] == "1", CreatedAt: created})
			return nil
		}},
		{storage.InspectPlanningReviewResolution, "planning review resolutions", func(f map[string]string) error {
			created, err := parseReportMicros(f["created_at_unix_micros"])
			if err != nil {
				return err
			}
			frontier, err := parseReportUint(f["resolved_frontier_revision"])
			if err != nil {
				return err
			}
			data.PlanningResolutions = append(data.PlanningResolutions, runReportPlanningResolution{ReviewID: f["review_id"], GraphID: f["graph_id"], ResolverTurnID: f["resolver_turn_id"], Evidence: f["evidence_redacted"], ResolvedFrontierRevision: frontier, CreatedAt: created})
			return nil
		}},
	}
	for _, query := range queries {
		result, err := repositories.Inspect(ctx, storage.InspectionQuery{Entity: query.entity, TaskID: data.Task.ID.String(), RunID: data.Run.ID, Limit: runReportTransitionLimit})
		if err != nil {
			return fmt.Errorf("inspect %s: %w", query.name, err)
		}
		if result.Truncated {
			return fmt.Errorf("%s count exceeds report bound %d", query.name, runReportTransitionLimit)
		}
		for _, row := range result.Rows {
			if err := query.load(row.Fields); err != nil {
				return fmt.Errorf("parse %s: %w", query.name, err)
			}
		}
	}
	return nil
}

func parseReportUint(value string) (uint64, error) { return strconv.ParseUint(value, 10, 64) }
func parseNullableReportUint(value string) (uint64, error) {
	if value == "" || value == "(null)" {
		return 0, nil
	}
	return parseReportUint(value)
}
func nullableReportText(value string) string {
	if value == "(null)" {
		return ""
	}
	return value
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

// writeRunReport renders one run at the requested altitudes.
//
// PIPE-168a moved the layer boundary, not the content. The default is now the
// header, the decision tree, and the final ledger -- a converged rung reads in
// a few hundred lines. Everything the report used to print unconditionally is
// still printed, verbatim, under --full; the operator directive was that the
// 7.6MB wall stop being the front page, not that it stop existing.
func writeRunReport(
	ctx context.Context,
	output io.Writer,
	data runReportData,
	layers reportLayers,
	transcript transcriptResolver,
) error {
	if err := writeRunReportHeader(output, data); err != nil {
		return err
	}
	if err := writeDecisionTree(output, data); err != nil {
		return err
	}
	if err := writeFinalLedgerSummary(output, data); err != nil {
		return err
	}
	if layers.Transcript {
		if err := writeTranscriptLayer(ctx, output, transcript); err != nil {
			return err
		}
	}
	if layers.Full {
		return writeFullRunReportBody(output, data)
	}
	return nil
}

func writeRunReportHeader(output io.Writer, data runReportData) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}
	if err := write("CODEFLUX DETERMINISTIC RUN REPORT\n=================================\n"); err != nil {
		return err
	}
	planningProviderTurns, planningDerivations, planningRepairs := 0, 0, 0
	for _, turn := range data.PlanningTurns {
		if turn.TurnSource == "coordinator-derivation" {
			planningDerivations++
		} else {
			planningProviderTurns++
		}
		if turn.RepairReviewID != "" {
			planningRepairs++
		}
	}
	verifiedCandidate := "none"
	if data.VerifiedCandidate != nil {
		verifiedCandidate = fmt.Sprintf("revision=%d diff-sha256=%s",
			data.VerifiedCandidate.Revision, data.VerifiedCandidate.DiffSHA256)
	}
	if err := write("database:    %s\ntask:        %s\ntask state:  %s\nrisk:        %s\ntask created: %s\nrun:         %s\nrun state:   %s\nrun created: %s\nsource root: %s\nverified candidate: %s\nexecution/verification snapshots: %d\nplanning provider turns: %d\nplanning coordinator derivations: %d\nplanning repair turns: %d\n\n",
		data.DatabasePath, data.Task.ID, data.Task.State, data.Task.RiskLevel,
		data.Task.CreatedAt.Format(time.RFC3339Nano), valueOrDash(data.Run.ID), valueOrDash(data.Run.State),
		formatReportTime(data.Run.CreatedAt), valueOrDash(data.SourceRoot), verifiedCandidate,
		len(data.Attempts), planningProviderTurns, planningDerivations, planningRepairs); err != nil {
		return err
	}
	if len(data.ProviderAttemptAttribution) > 0 {
		if err := write("PHYSICAL PROVIDER ATTEMPT ATTRIBUTION\n-------------------------------------\n"); err != nil {
			return err
		}
		for _, item := range data.ProviderAttemptAttribution {
			if err := write("%-28s %d\n", item.Category, item.Count); err != nil {
				return err
			}
		}
		if err := write("\n"); err != nil {
			return err
		}
	}
	repairCategories := planningRepairReasonCategories(data)
	if len(repairCategories) > 0 {
		if err := write("PLANNING REPAIR FINDING CATEGORIES\n----------------------------------\n"); err != nil {
			return err
		}
		for _, item := range repairCategories {
			if err := write("%-28s %d\n", item.Category, item.Count); err != nil {
				return err
			}
		}
		if err := write("\n"); err != nil {
			return err
		}
	}

	if len(data.ReviewMetadata) > 0 {
		if err := write("RUN METADATA\n------------\n"); err != nil {
			return err
		}
		for _, entry := range data.ReviewMetadata {
			value := strings.ReplaceAll(entry.Value, "\n", "\n  | ")
			if err := write("%s: %s\n", entry.Key, value); err != nil {
				return err
			}
		}
		if err := write("\n"); err != nil {
			return err
		}
	}
	return nil
}

type runReportAttributionCount struct {
	Category string
	Count    int
}

func planningRepairReasonCategories(data runReportData) []runReportAttributionCount {
	repairedReviews := map[string]bool{}
	for _, turn := range data.PlanningTurns {
		if turn.RepairReviewID != "" {
			repairedReviews[turn.RepairReviewID] = true
		}
	}
	counts := map[string]int{}
	for _, finding := range data.PlanningFindings {
		if !repairedReviews[finding.ReviewID] {
			continue
		}
		text := strings.ToLower(finding.Invariant + " " + finding.Counterexample + " " + finding.Regression)
		category := "other-semantic"
		switch {
		case strings.Contains(text, "authority") || strings.Contains(text, "requirement"):
			category = "authority-or-requirement"
		case strings.Contains(text, "schema") || strings.Contains(text, "shape") || strings.Contains(text, "field"):
			category = "schema-or-shape"
		case strings.Contains(text, "provenance") || strings.Contains(text, "source") || strings.Contains(text, "digest"):
			category = "provenance-or-identity"
		case strings.Contains(text, "coverage") || strings.Contains(text, "assert") || strings.Contains(text, "test"):
			category = "verification-coverage"
		case strings.Contains(text, "depend") || strings.Contains(text, "cycle") || strings.Contains(text, "topolog") || strings.Contains(text, "port"):
			category = "topology-or-typed-flow"
		case strings.Contains(text, "execution") || strings.Contains(text, "unit") || strings.Contains(text, "file"):
			category = "execution-decomposition"
		case strings.Contains(text, "lifecycle") || strings.Contains(text, "revision") || strings.Contains(text, "stale"):
			category = "lifecycle-or-transaction"
		}
		counts[category]++
	}
	result := make([]runReportAttributionCount, 0, len(counts))
	for category, count := range counts {
		result = append(result, runReportAttributionCount{Category: category, Count: count})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Category < result[j].Category })
	return result
}

// writeFullRunReportBody is the pre-168a report body, unchanged. It is kept
// byte-for-byte so that archaeology written against the old default -- and the
// tests that pin it -- keep reading the same text; only the layer it lives at
// moved.
func writeFullRunReportBody(output io.Writer, data runReportData) error {
	write := func(format string, args ...any) error {
		_, err := fmt.Fprintf(output, format, args...)
		return err
	}

	if err := write("\nASCII WORKFLOW\n--------------\n[task %s]\n", data.Task.ID); err != nil {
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

	// PIPE-139cn: a retained attempt-transition whose attempt has no
	// matching retained pipeline-stage attempt (e.g. a route that recorded
	// episode transitions without ever recording a pipeline_stage_records
	// row for that attempt) was previously invisible here -- the loops
	// above only ever walk data.Attempts, so transitionsByAttempt entries
	// for an unknown attempt number were silently dropped from the
	// rendered report while still sitting, unrendered, in data.Transitions.
	// A hostile reviewer reading only the text would never learn they
	// existed. This makes that case an explicit, labeled section instead
	// of a silent gap.
	knownReportAttempts := make(map[uint64]bool, len(data.Attempts))
	for _, attempt := range data.Attempts {
		knownReportAttempts[attempt.Number] = true
	}
	var unstagedReportAttempts []uint64
	for attempt := range transitionsByAttempt {
		if !knownReportAttempts[attempt] {
			unstagedReportAttempts = append(unstagedReportAttempts, attempt)
		}
	}
	sort.Slice(unstagedReportAttempts, func(i, j int) bool { return unstagedReportAttempts[i] < unstagedReportAttempts[j] })
	if len(unstagedReportAttempts) != 0 {
		if err := write("\nUNSTAGED ATTEMPT-TRANSITIONS\n----------------------------\nRetained attempt-transitions with no matching retained pipeline-stage attempt. Listed here so they are never silently absent from the report.\n"); err != nil {
			return err
		}
		for _, attempt := range unstagedReportAttempts {
			if err := write("\n+ ATTEMPT %02d (no retained pipeline stages)\n", attempt); err != nil {
				return err
			}
			for _, transition := range transitionsByAttempt[attempt] {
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
		}
	}

	if err := write("\nADAPTIVE PLANNING JOURNAL\n-------------------------\nThese records belong to run %s. They are not pipeline attempts; pipeline attempt: unrecorded.\n", valueOrDash(data.Run.ID)); err != nil {
		return err
	}
	if len(data.PlanningGraphs) == 0 {
		if err := write("(no adaptive planning records retained for selected run)\n"); err != nil {
			return err
		}
	}
	reviewsByTurn := make(map[string][]runReportPlanningReview)
	for _, review := range data.PlanningReviews {
		reviewsByTurn[review.TurnID] = append(reviewsByTurn[review.TurnID], review)
	}
	findingsByReview := make(map[string][]runReportPlanningFinding)
	for _, finding := range data.PlanningFindings {
		findingsByReview[finding.ReviewID] = append(findingsByReview[finding.ReviewID], finding)
	}
	resolutionsByFinding := make(map[string][]runReportPlanningResolution)
	for _, resolution := range data.PlanningResolutions {
		resolutionsByFinding[resolution.ReviewID] = append(resolutionsByFinding[resolution.ReviewID], resolution)
	}
	if err := validateRunReportPlanningLinks(data); err != nil {
		return err
	}
	turnsByGraph := make(map[string][]runReportPlanningTurn)
	for _, turn := range data.PlanningTurns {
		turnsByGraph[turn.GraphID] = append(turnsByGraph[turn.GraphID], turn)
	}
	annotationsByTurn := make(map[string][]runReportPlanningAnnotation)
	for _, annotation := range data.PlanningAnnotations {
		annotationsByTurn[annotation.TurnID] = append(annotationsByTurn[annotation.TurnID], annotation)
	}
	for _, graph := range data.PlanningGraphs {
		if err := write("\n+ GRAPH %s [%s]\n| run: %s\n| repository revision: %s\n| requirement revision: %d\n| frontier: %d\n| created/updated: %s / %s\n| frontier provenance: phase acceptance is linked below; other revision origins are unrecorded by schema\n",
			graph.ID, strings.ToUpper(graph.State), graph.RunID, graph.RepositoryRevision,
			graph.RequirementRevision, graph.CurrentRevision,
			graph.CreatedAt.Format(time.RFC3339Nano), graph.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
			return err
		}
		for _, turn := range turnsByGraph[graph.ID] {
			sourceLine := "response source: unrecorded"
			if turn.TurnSource == "provider" {
				sourceLine = "response source: provider (retained turn source)"
			}
			resultLabels := fmt.Sprintf("decode/semantic: %s / %s", valueOrDash(turn.DecodeResult), valueOrDash(turn.SemanticResult))
			if turn.TurnSource == "coordinator-derivation" {
				sourceLine = fmt.Sprintf("source: coordinator derivation rule=%s version=%s (zero provider usage)", valueOrDash(turn.DerivationRuleID), valueOrDash(turn.DerivationRuleVersion))
				resultLabels = fmt.Sprintf("derivation result: %s", map[bool]string{true: "derived-and-validated", false: valueOrDash(turn.SemanticResult)}[turn.SemanticResult == "accepted"])
			}
			if err := write("|\n+-- TURN %s  phase=%s [%s]\n|   subject: %s\n|   predecessor/accepted revision: %d / %s\n|   dispatch key: %s\n|   repair of review: %s\n|   dispatch route: model=%s provider=%s lineage=%s rank=%d effort=%s\n|   route basis: %s\n|   provider/replay/schema sha256: %s / %s / %s\n|   %s\n|   reply/event sha256: %s / %s\n|   usage: %s\n|   %s\n|   rejection: %s\n|   created/updated: %s / %s\n",
				turn.ID, turn.Phase, strings.ToUpper(turn.State), turn.Subject,
				turn.PredecessorRevision, reportOptionalRevision(turn.AcceptedRevision), turn.DispatchKey,
				valueOrDash(turn.RepairReviewID), turn.Model, turn.Provider, turn.Lineage,
				turn.ProducerRank, turn.Effort, turn.RouteBasis, turn.PromptSHA,
				turn.ReplayPromptSHA, turn.SchemaSHA, sourceLine, valueOrDash(turn.ReplySHA), valueOrDash(turn.EventSHA), canonicalReportJSON(turn.UsageJSON), resultLabels,
				valueOrDash(turn.Rejection),
				turn.CreatedAt.Format(time.RFC3339Nano), turn.UpdatedAt.Format(time.RFC3339Nano)); err != nil {
				return err
			}
			// PIPE-147b/147c. The gates that stopped refusing say here what they
			// would have said, bound to the turn whose acceptance they annotate.
			// A turn with none states none rather than omitting the line: absence
			// and silence have to be distinguishable, and the whole point of a
			// demotion is that it leaves a record.
			annotations := annotationsByTurn[turn.ID]
			if turn.AcceptedRevision != 0 {
				if err := write("|   host gate annotations: %d\n", len(annotations)); err != nil {
					return err
				}
			}
			for _, annotation := range annotations {
				if err := write("|   +-- ANNOTATION %s [%s] revision=%d\n|       gate: %s\n|       target/field: %s / %s\n|       before -> after: %q -> %q\n|       note: %s\n|       at: %s\n",
					annotation.ID, strings.ToUpper(annotation.Class), annotation.Revision,
					annotation.Gate, valueOrDash(annotation.TargetID), annotation.Field,
					annotation.Before, annotation.After, annotation.Note,
					annotation.CreatedAt.Format(time.RFC3339Nano)); err != nil {
					return err
				}
			}
			for _, review := range reviewsByTurn[turn.ID] {
				if err := write("|   +-- REVIEW %s [%s] frontier=%d\n|       reviewer: %s provider=%s lineage=%s rank=%d\n|       report sha256: %s\n|       report: %s\n|       at: %s\n",
					review.ID, strings.ToUpper(review.Status), review.FrontierRevision,
					review.Reviewer, review.Provider, review.Lineage, review.ReviewerRank,
					review.ReportSHA, review.Report, review.CreatedAt.Format(time.RFC3339Nano)); err != nil {
					return err
				}
				findings := findingsByReview[review.ID]
				if len(findings) == 0 {
					if err := write("|       hostile findings retained: 0\n"); err != nil {
						return err
					}
				}
				for _, finding := range findings {
					if err := write("|       +-- FINDING %s (%s) [%s] blocks-successors=%t\n|           span: %s\n|           invariant: %s\n|           counterexample: %s\n|           regression: %s\n|           at: %s\n",
						finding.FindingID, finding.Severity, finding.Disposition, finding.BlocksSuccessors,
						finding.Span, finding.Invariant, finding.Counterexample, finding.Regression,
						finding.CreatedAt.Format(time.RFC3339Nano)); err != nil {
						return err
					}
					for _, resolution := range resolutionsByFinding[finding.ID] {
						if err := write("|           +-- RESOLUTION by turn=%s frontier=%d at=%s\n|               evidence: %s\n",
							resolution.ResolverTurnID, resolution.ResolvedFrontierRevision,
							resolution.CreatedAt.Format(time.RFC3339Nano), resolution.Evidence); err != nil {
							return err
						}
					}
				}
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

	if err := write("\nGENERATED SOURCE\n----------------\nFiles are line-numbered and reproduced only from the digest-bound verified candidate worktree.\n"); err != nil {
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

func validateRunReportPlanningLinks(data runReportData) error {
	graphs := make(map[string]struct{}, len(data.PlanningGraphs))
	turns := make(map[string]runReportPlanningTurn, len(data.PlanningTurns))
	reviews := make(map[string]runReportPlanningReview, len(data.PlanningReviews))
	findings := make(map[string]runReportPlanningFinding, len(data.PlanningFindings))
	for _, graph := range data.PlanningGraphs {
		graphs[graph.ID] = struct{}{}
	}
	for _, turn := range data.PlanningTurns {
		if _, ok := graphs[turn.GraphID]; !ok {
			return fmt.Errorf("planning turn %q references absent graph %q", turn.ID, turn.GraphID)
		}
		turns[turn.ID] = turn
	}
	for _, review := range data.PlanningReviews {
		turn, ok := turns[review.TurnID]
		if !ok || turn.GraphID != review.GraphID {
			return fmt.Errorf("planning review %q has inconsistent turn/graph linkage", review.ID)
		}
		reviews[review.ID] = review
	}
	for _, finding := range data.PlanningFindings {
		review, ok := reviews[finding.ReviewID]
		if !ok || review.GraphID != finding.GraphID || review.TurnID != finding.TurnID {
			return fmt.Errorf("planning finding %q has inconsistent review/turn/graph linkage", finding.ID)
		}
		findings[finding.ID] = finding
	}
	for _, resolution := range data.PlanningResolutions {
		finding, ok := findings[resolution.ReviewID]
		resolver, resolverOK := turns[resolution.ResolverTurnID]
		if !ok || !resolverOK || finding.GraphID != resolution.GraphID || resolver.GraphID != resolution.GraphID {
			return fmt.Errorf("planning resolution for %q has inconsistent finding/resolver/graph linkage", resolution.ReviewID)
		}
	}
	// PIPE-147b. An annotation whose turn did not accept the revision it names
	// would attribute a host correction to the wrong model answer. The schema
	// forbids it with a trigger; the report refuses to render it either way,
	// because a report that quietly draws a mis-linked record is how a schema
	// regression gets read as evidence.
	for _, annotation := range data.PlanningAnnotations {
		turn, ok := turns[annotation.TurnID]
		if !ok || turn.GraphID != annotation.GraphID || turn.AcceptedRevision != annotation.Revision {
			return fmt.Errorf(
				"planning gate annotation %q has inconsistent turn/graph/revision linkage",
				annotation.ID,
			)
		}
	}
	return nil
}

func reportOptionalRevision(revision uint64) string {
	if revision == 0 {
		return "-"
	}
	return strconv.FormatUint(revision, 10)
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
