package coordinator

// Stage 57's report assembly (PIPE-035): the four fault scenarios are run
// against the SAME two production boundaries their proving tests arm —
// internal/storage's transaction/event-append fault points and
// internal/executor's mediated command boundary — using a SCRATCH database
// and a scratch working directory, never the run's own. The partition
// scenario has no wired production boundary on this host (AUDIT-027) and is
// recorded as simulated rather than silently counted as the same kind of
// evidence. checkFaultInjection stays the pure decision it always was; this
// file only assembles what it decides over.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/migrations"
)

// errInjectedPipelineFault is what every armed probe returns, so a reported
// failure is distinguishable from an unrelated error by identity rather
// than by message text.
var errInjectedPipelineFault = errors.New(
	"codeflux fault-injection probe: injected fault")

// armedFaultPoint fires at exactly one named boundary point, every time it
// is consulted, until disarmed by SetFaultInjector(nil) or by dropping the
// request-scoped Faults value.
type armedFaultPoint struct{ point string }

func (fault armedFaultPoint) Check(point string) error {
	if point == fault.point {
		return errInjectedPipelineFault
	}
	return nil
}

// assembleFaultInjectionReport runs all four scenarios. Each scenario's
// setup failure is reported inside its own result — an unassemblable
// scenario is a failed scenario with the reason named, never a silently
// missing one.
func (execution *AgentExecution) assembleFaultInjectionReport(
	ctx context.Context,
) pipeline.FaultInjectionReport {
	return pipeline.FaultInjectionReport{Scenarios: []pipeline.FaultScenarioResult{
		faultScenarioFullDisk(ctx),
		faultScenarioTimeout(ctx),
		faultScenarioPartition(),
		execution.faultScenarioFailingDependency(ctx),
	}}
}

// faultScenarioTimeout arms the database-busy-timeout point every mutation
// passes through, on a scratch database, and proves no orphaned lock: a
// transaction started immediately after the faulted one succeeds normally.
func faultScenarioTimeout(ctx context.Context) pipeline.FaultScenarioResult {
	result := pipeline.FaultScenarioResult{
		Scenario: pipeline.FaultScenarioTimeout,
		PostCondition: "a transaction started immediately after the faulted " +
			"one succeeds normally, so no orphaned lock survived",
	}
	scratch, err := os.MkdirTemp("", "codeflux-fault-timeout-")
	if err != nil {
		result.Detail = "scratch directory: " + err.Error()
		return result
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(scratch, "probe.sqlite3")})
	if err != nil {
		result.Detail = "open scratch database: " + err.Error()
		return result
	}
	defer func() { _ = database.Close(context.Background()) }()

	database.SetFaultInjector(armedFaultPoint{storage.FaultPointDatabaseBusyTimeout})
	bodyRan := false
	faultedErr := database.RunInTransaction(ctx, func(*storage.Transaction) error {
		bodyRan = true
		return nil
	})
	result.Reported = errors.Is(faultedErr, errInjectedPipelineFault) && !bodyRan
	if !result.Reported {
		result.Detail = "the armed fault did not surface as the returned error"
		return result
	}
	database.SetFaultInjector(nil)
	afterErr := database.RunInTransaction(ctx, func(*storage.Transaction) error {
		return nil
	})
	result.StateIntact = afterErr == nil
	if afterErr != nil {
		result.Detail = "a transaction after the fault failed: " + afterErr.Error()
	}
	return result
}

// faultScenarioFullDisk arms the disk-full point inside the durable event
// append, against a scratch migrated database carrying one real task, and
// proves both post-conditions the storage boundary's own proving test
// names: no half-written row under the faulted idempotency key, and a
// fresh append succeeds afterwards.
func faultScenarioFullDisk(ctx context.Context) pipeline.FaultScenarioResult {
	result := pipeline.FaultScenarioResult{
		Scenario: pipeline.FaultScenarioFullDisk,
		PostCondition: "the faulted append's idempotency key resolves to no " +
			"row, and a fresh append under a new key succeeds",
	}
	fail := func(step string, err error) pipeline.FaultScenarioResult {
		result.Detail = step + ": " + err.Error()
		return result
	}
	scratch, err := os.MkdirTemp("", "codeflux-fault-fulldisk-")
	if err != nil {
		return fail("scratch directory", err)
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	database, err := storage.Open(ctx, storage.OpenOptions{
		Path: filepath.Join(scratch, "probe.sqlite3")})
	if err != nil {
		return fail("open scratch database", err)
	}
	defer func() { _ = database.Close(context.Background()) }()
	sources, err := migrations.Sources()
	if err != nil {
		return fail("read migrations", err)
	}
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: buildinfo.Current().Version,
		BackupDirectory:    scratch,
		Sources:            sources,
	}); err != nil {
		return fail("migrate scratch database", err)
	}
	repositories, err := storage.NewRepositories(database, time.Now)
	if err != nil {
		return fail("bind repositories", err)
	}
	projectID, _ := domain.NewProjectID()
	repositoryID, _ := domain.NewRepositoryID()
	threadID, _ := domain.NewThreadID()
	taskID, _ := domain.NewTaskID()
	if _, err := repositories.CreateProject(ctx, storage.CreateProject{
		ID: projectID, Name: "fault-injection probe"}); err != nil {
		return fail("create project", err)
	}
	if _, err := repositories.CreateRepository(ctx, storage.CreateRepository{
		ID: repositoryID, ProjectID: projectID,
		CanonicalPath: "/codeflux-fault-probe/" + repositoryID.String(),
		GitIdentity:   strings.Repeat("f", 40),
	}); err != nil {
		return fail("create repository", err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID,
		Title: "fault-injection probe"}); err != nil {
		return fail("create thread", err)
	}
	task, err := repositories.CreateTask(ctx, storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey:    "fault-injection-probe-task",
	})
	if err != nil {
		return fail("create task", err)
	}

	database.SetFaultInjector(armedFaultPoint{storage.FaultPointDiskFullOnEventAppend})
	faultedKey := "fault-injection-probe-faulted"
	eventID, _ := domain.NewEventID()
	_, appendErr := repositories.AppendTaskEvent(ctx, storage.AppendTaskEvent{
		ID: eventID, TaskID: task.ID, EventType: "fault.probe.full-disk",
		PayloadJSON: "{}", IdempotencyKey: faultedKey,
	})
	result.Reported = errors.Is(appendErr, errInjectedPipelineFault)
	if !result.Reported {
		result.Detail = "the armed fault did not surface as the returned error"
		return result
	}
	database.SetFaultInjector(nil)
	_, found, findErr := repositories.FindTaskEventByIdempotencyKey(
		ctx, task.ID, faultedKey)
	if findErr != nil {
		return fail("check for a half-written row", findErr)
	}
	if found {
		result.Detail = "a row exists for the faulted attempt's idempotency key"
		return result
	}
	freshID, _ := domain.NewEventID()
	if _, err := repositories.AppendTaskEvent(ctx, storage.AppendTaskEvent{
		ID: freshID, TaskID: task.ID, EventType: "fault.probe.recovered",
		PayloadJSON: "{}", IdempotencyKey: "fault-injection-probe-recovered",
	}); err != nil {
		result.Detail = "a normal append after the fault failed: " + err.Error()
		return result
	}
	result.StateIntact = true
	return result
}

// faultScenarioFailingDependency arms the before-command-start point on the
// mediated executor boundary and runs a real toolchain command through the
// same authorization path every verification stage uses. The fault fires
// after authorization and before the process exists, so the post-condition
// is that the scratch working directory holds nothing the command would
// have produced.
func (execution *AgentExecution) faultScenarioFailingDependency(
	ctx context.Context,
) pipeline.FaultScenarioResult {
	result := pipeline.FaultScenarioResult{
		Scenario: pipeline.FaultScenarioFailingDependency,
		PostCondition: "the fault fires before the process exists, so the " +
			"scratch directory holds no torn file and no process was started",
	}
	redactor, err := execution.verificationRedactor()
	if err != nil {
		result.Detail = "no redaction pipeline: " + err.Error()
		return result
	}
	scratch, err := os.MkdirTemp("", "codeflux-fault-dependency-")
	if err != nil {
		result.Detail = "scratch directory: " + err.Error()
		return result
	}
	defer func() { _ = os.RemoveAll(scratch) }()
	taskID, _ := domain.NewTaskID()
	runID, _ := domain.NewRunID()
	arguments := []string{"go", "version"}
	typedArguments := make([]executor.ToolArgument, len(arguments))
	for index, value := range arguments {
		typedArguments[index] = executor.ToolArgument{
			Name: "arg" + string(rune('0'+index)), Value: value,
		}
	}
	effects := []executor.SideEffect{executor.EffectSubprocess}
	label := "fault-injection-dependency-" + taskID.String()
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion, ID: label,
		TaskID: taskID, RunID: runID, Name: executor.ToolRunCommand,
		Arguments: typedArguments, WorkingDirectory: scratch,
		Timeout: 30 * time.Second, ClaimedAuthority: executor.AuthorityPrivileged,
		ExpectedSideEffects: effects, IdempotencyKey: label,
		Requester: "coordinator-fault-injection",
	}
	policy := executor.PermissionPolicy{
		TaskID: taskID, WorktreePath: scratch, TaskActive: true,
		Grants: []executor.PermissionGrant{{
			ID: label,
			Pattern: executor.ActionPattern{
				TaskID: taskID, Tool: executor.ToolRunCommand,
				Arguments: arguments, WorkingDirectory: scratch,
				Effects: effects,
			},
			Mode:      executor.GrantAllowOnce,
			GrantedBy: "coordinator:fault-injection",
			Reason:    "fault-injection probe command",
			GrantedAt: time.Now().UTC(),
		}},
	}
	classification, err := executor.ClassifyAuthority(request, policy)
	if err != nil {
		result.Detail = "classify probe command: " + err.Error()
		return result
	}
	if classification.Outcome != executor.OutcomeAutomatic &&
		classification.Outcome != executor.OutcomeTaskScoped {
		result.Detail = "probe command was not authorized: " + classification.Reason
		return result
	}
	_, executeErr := executor.ExecuteAuthorizedTool(ctx, executor.AuthorizedToolRequest{
		Request: request, Classification: classification,
		WorktreePath: scratch, Redactor: redactor,
		Faults: armedFaultPoint{executor.FaultPointBeforeCommandStart},
	})
	result.Reported = errors.Is(executeErr, errInjectedPipelineFault)
	if !result.Reported {
		if executeErr == nil {
			result.Detail = "the command ran despite the armed fault"
		} else {
			result.Detail = "the armed fault did not surface as the returned " +
				"error: " + executeErr.Error()
		}
		return result
	}
	leftover, err := os.ReadDir(scratch)
	if err != nil {
		result.Detail = "inspect scratch directory: " + err.Error()
		return result
	}
	if len(leftover) > 0 {
		result.Detail = "the scratch directory holds files despite the fault " +
			"firing before the process existed"
		return result
	}
	result.StateIntact = true
	return result
}

// faultScenarioPartition has no wired production boundary on this host
// (AUDIT-027: provider streaming and browser transport remain unwired, and
// no honest way exists to sever a real socket from inside this process on
// this platform), so it is armed against a fake seam and recorded as
// simulated — never counted as production coverage.
func faultScenarioPartition() pipeline.FaultScenarioResult {
	seam := armedFaultPoint{point: "partition"}
	err := seam.Check("partition")
	return pipeline.FaultScenarioResult{
		Scenario:    pipeline.FaultScenarioPartition,
		Reported:    errors.Is(err, errInjectedPipelineFault),
		StateIntact: true,
		Simulated:   true,
		PostCondition: "no production boundary exists to sever; the fake " +
			"seam reported the injected fault and no shared state was touched",
		Detail: "provider streaming and browser transport remain unwired " +
			"(AUDIT-027); recorded as simulated, not production coverage",
	}
}
