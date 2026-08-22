package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/flock"
	"google.golang.org/grpc"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/buildinfo"
	"codeflux.dev/codeflux/internal/credentials"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/events"
	"codeflux.dev/codeflux/internal/frontendserver"
	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/review"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
	"codeflux.dev/codeflux/internal/worker"
	"codeflux.dev/codeflux/internal/workspace"
	"codeflux.dev/codeflux/migrations"
)

const defaultHeartbeatTimeout = 15 * time.Second

// WorkerController owns checkpoint-and-stop requests during shutdown.
type WorkerController interface {
	CheckpointAndStopAll(context.Context) error
}

type ApplicationOptions struct {
	DatabasePath            string
	BackupDirectory         string
	ListenAddress           string
	WorkerLimit             int
	ProviderLimits          map[string]int
	HeartbeatTimeout        time.Duration
	Now                     func() time.Time
	Random                  func([]byte) (int, error)
	Workers                 WorkerController
	ShutdownCheckpoints     GracefulShutdownCheckpointer
	TaskControls            transport.TaskControlApplication
	TaskListenAddress       string
	FrontendAssetsDirectory string
	// FrontendAssets is the resolved asset set a released executable serves
	// from inside itself. It and FrontendAssetsDirectory are alternatives;
	// supplying either mounts the browser interface.
	FrontendAssets   frontendserver.AssetSource
	EditorExecutable string
	// WorktreeRoot is where per-task Git worktrees are created. It defaults
	// to a directory beside the database, because the worktrees and the rows
	// describing them are one unit.
	WorktreeRoot string
	// WorkerExecutable is the subprocess entry point a started run spawns. It
	// defaults to codeflux-worker beside the running executable, never a PATH
	// lookup: that process receives the worktree and the coordinator endpoint.
	WorkerExecutable string
	// ContainerCommand, when set, is the user-provided command every started
	// worker is launched inside instead of launched natively (M11-033,
	// AUDIT-017). It exists for stronger isolation than the mediated
	// workspace confinement this coordinator runs under by default.
	//
	// It is off by default and takes effect only when a caller sets it here
	// explicitly; nothing infers or silently enables it. StartApplication
	// validates it before any worker can be launched, so a malformed command
	// fails at startup rather than being silently dropped, which would leave
	// every task running natively while the operator believed it was
	// contained.
	ContainerCommand []string
	// AgentModel is the model a started task's agent thinks with. When it is
	// nil the coordinator looks for a key itself; when no key is found, tasks
	// still start and reach a worktree but nothing acts in it, which is the
	// honest state rather than a silent no-op.
	AgentModel agentloop.FixedModel
	// AgentModelFactory builds a model by name, which is what lets a run that
	// has stopped making progress climb its ladder. When it is set the first
	// rung is built from it, so AgentModel need not also be given.
	//
	// Supplying only AgentModel is still valid and means a run cannot escalate:
	// there is one model and it stays on it. That is the right behaviour for a
	// caller that has pinned a model on purpose, and the wrong behaviour to
	// arrive at by accident, which is why the two are separate fields rather
	// than one that sometimes escalates.
	AgentModelFactory func(name string) (agentloop.FixedModel, error)
	// Settings are the choices the delivery flow leaves open: how many attempts
	// a run gets, which platforms it must build for, what house style it
	// writes in. The zero value means the defaults, which are deliberately
	// neutral: a preference the engine holds without being asked is a bias.
	Settings pipeline.Settings
	// PipelineTuningAutoApprove records exact plan approvals without waiting for
	// an operator. It exists only for the paid ladder harness, whose repositories
	// and databases are disposable experiment inputs. No product command or
	// environment setting exposes it; ordinary operation remains fail-closed.
	PipelineTuningAutoApprove bool
	// PipelineTuningTransactionalRepair enables the deterministic repair-plan
	// bridge only for paid ladder fixtures. It remains construction-time only
	// while the complete durable atomic epoch is not yet a product default.
	PipelineTuningTransactionalRepair bool
	// PipelineTuningRunTimeout widens the background-agent lifetime only for a
	// paid tuning fixture. The product default remains bounded at thirty
	// minutes; a live cascaded-planning rung can explicitly reserve enough time
	// for review/repair convergence without changing ordinary task behaviour.
	PipelineTuningRunTimeout time.Duration
	// AgentWorkingDirectory is where a .env holding a provider key is looked
	// for. It defaults to the process working directory.
	AgentWorkingDirectory string
	// CredentialStore resolves provider secrets. It defaults to the platform
	// store, which is the only correct choice in production.
	//
	// It is injectable because M04-G01 is a claim about what does not reach
	// SQLite after a real credential is resolved, and a hardcoded platform
	// store leaves no way to put a known canary on the resolving side of that
	// boundary. A gate that cannot be exercised is a gate nobody has checked.
	CredentialStore credentials.Store
	// RepositoryPath, RepositoryGitIdentity and RepositoryProjectName name
	// the repository this coordinator is started against (FE-001). When
	// RepositoryPath is set, StartApplication binds it through
	// EnsureLocalBootstrap before the frontend handler is built, so the
	// front door lands on this repository rather than on whichever
	// bootstrap row happened to sort first in the database.
	//
	// Git-root resolution runs in the caller (cmd/codeflux/start.go),
	// ahead of this call, because it needs `git rev-parse` against a
	// filesystem path -- a concern StartApplication itself does not
	// otherwise have. RepositoryPath must already be the resolved,
	// absolute repository root, and RepositoryGitIdentity its head
	// revision.
	RepositoryPath        string
	RepositoryGitIdentity string
	RepositoryProjectName string
}

type OrphanedWorkerCandidate struct {
	Recovery           storage.RecoveryCandidate
	Alive              bool
	Unknown            bool
	IdentityUnverified bool
}

// Application is the long-lived local coordinator dependency root.
type Application struct {
	lock                *flock.Flock
	database            *storage.Database
	repos               *storage.Repositories
	credentials         credentials.Store
	providers           ProviderDependencies
	workspace           WorkspaceDependencies
	preflight           *TaskPreflightService
	taskLifecycle       *TaskLifecycleAdapter
	events              *events.Hub
	graphProjection     *GraphProjectionService
	transport           *transport.Boundary
	scheduler           *DurableScheduler
	runtime             *WorkerRuntime
	gateway             *WorkerGateway
	supervisor          *Supervisor
	listener            net.Listener
	server              *http.Server
	taskListener        net.Listener
	taskServer          *grpc.Server
	taskServeDone       chan error
	workers             WorkerController
	secret              string
	recovery            []storage.RecoveryCandidate
	recoveryMu          sync.Mutex
	worktrees           []storage.WorktreeRecoveryCandidate
	taskRuns            []storage.UnownedTaskRunRecoveryCandidate
	recoveryAssessments []storage.RecoveryAssessmentRecord
	recoveryDecisions   *RecoveryDecisionService
	orphans             []OrphanedWorkerCandidate
	// boundRepository is the scope EnsureLocalBootstrap resolved for
	// options.RepositoryPath, if one was given. The frontend's Selected*
	// fields are read from it directly (FE-001) rather than from a scan
	// over every bootstrap in the database, which picked whichever row
	// happened to sort first -- nondeterministically, since newUUIDv7 has
	// no intra-millisecond monotonic counter.
	boundRepository storage.LocalBootstrap
	heartbeat       time.Duration
	now             func() time.Time
	monitorStop     context.CancelFunc
	monitorDone     chan struct{}
	// dispatchSignal asks the dispatch pump to look for startable work.
	// dispatchStop and dispatchDone give that goroutine an owner and a
	// cancellation path, matching the heartbeat monitor beside it.
	dispatchSignal  chan struct{}
	dispatchStop    context.CancelFunc
	dispatchDone    chan struct{}
	accepting       atomic.Bool
	serveDone       chan error
	closeOnce       sync.Once
	closeErr        error
	checkpointClose func() error
}

func StartApplication(
	ctx context.Context,
	options ApplicationOptions,
) (*Application, error) {
	if options.DatabasePath == "" || !filepath.IsAbs(options.DatabasePath) {
		return nil, errors.New("absolute database path is required")
	}
	if options.BackupDirectory == "" || !filepath.IsAbs(options.BackupDirectory) {
		return nil, errors.New("absolute migration backup directory is required")
	}
	if options.ListenAddress == "" {
		options.ListenAddress = "127.0.0.1:0"
	}
	if options.WorkerLimit == 0 {
		options.WorkerLimit = 2
	}
	if options.HeartbeatTimeout == 0 {
		options.HeartbeatTimeout = defaultHeartbeatTimeout
	}
	if options.HeartbeatTimeout < time.Second || options.HeartbeatTimeout > time.Minute {
		return nil, errors.New("heartbeat timeout is outside supported bounds")
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.Random == nil {
		options.Random = rand.Read
	}
	// The instance lock sits beside the database, so its directory must exist
	// before the lock is taken. Open would create it, but it runs after this
	// point, and locking into a directory that is not there yet fails.
	if err := storage.EnsureDatabaseDirectory(options.DatabasePath); err != nil {
		return nil, err
	}
	instanceLock := flock.New(
		options.DatabasePath+".instance.lock",
		flock.SetPermissions(0o600),
	)
	locked, err := instanceLock.TryLock()
	// A lock that could not be attempted and a lock another process holds are
	// different outcomes and must not report the same cause. Collapsing them
	// told the operator to hunt for a rival coordinator that did not exist.
	if err != nil {
		_ = instanceLock.Close()
		return nil, fmt.Errorf("acquire coordinator instance lock: %w", err)
	}
	if !locked {
		_ = instanceLock.Close()
		return nil, errors.New("another Codeflux coordinator owns this database")
	}
	cleanupLock := true
	defer func() {
		if cleanupLock {
			_ = instanceLock.Close()
		}
	}()
	database, err := storage.Open(ctx, storage.OpenOptions{Path: options.DatabasePath})
	if err != nil {
		return nil, err
	}
	cleanupDatabase := true
	defer func() {
		if cleanupDatabase {
			_ = database.Close(context.Background())
		}
	}()
	sources, err := migrations.Sources()
	if err != nil {
		return nil, err
	}
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: buildinfo.Current().Version,
		BackupDirectory:    options.BackupDirectory,
		Sources:            sources, Now: options.Now,
	}); err != nil {
		return nil, err
	}
	repositories, err := storage.NewRepositories(database, options.Now)
	if err != nil {
		return nil, err
	}
	var boundRepository storage.LocalBootstrap
	if strings.TrimSpace(options.RepositoryPath) != "" {
		// This runs here, before the frontend handler is built below, and
		// before any other service is constructed, so nothing downstream can
		// observe a bootstrap that has not been made yet. Running it after
		// StartApplication returned (the previous behaviour) meant the
		// repository named by --repository might not exist as a row when
		// the served document was first assembled.
		projectName := options.RepositoryProjectName
		if strings.TrimSpace(projectName) == "" {
			projectName = filepath.Base(options.RepositoryPath)
		}
		boundRepository, err = repositories.EnsureLocalBootstrap(
			ctx, options.RepositoryPath, options.RepositoryGitIdentity, projectName,
		)
		if err != nil {
			return nil, fmt.Errorf("bind coordinator to repository %s: %w",
				options.RepositoryPath, err)
		}
	}
	retrievalService, err := retrieval.NewService(repositories)
	if err != nil {
		return nil, err
	}
	taskPreflight, err := NewTaskPreflightService(repositories, retrievalService)
	if err != nil {
		return nil, err
	}
	credentialStore := options.CredentialStore
	if credentialStore == nil {
		credentialStore = credentials.NewPlatformStore()
	}
	providerDependencies, err := newProviderDependencies(
		credentialStore, repositories,
	)
	if err != nil {
		return nil, err
	}
	workspaceDependencies, err := newWorkspaceDependencies(repositories)
	if err != nil {
		return nil, err
	}
	memoryScheduler, err := NewScheduler(options.WorkerLimit, options.ProviderLimits)
	if err != nil {
		return nil, err
	}
	scheduler, err := NewDurableScheduler(ctx, memoryScheduler, repositories)
	if err != nil {
		return nil, err
	}
	listener, err := listenLoopback(options.ListenAddress)
	if err != nil {
		return nil, err
	}
	cleanupListener := true
	defer func() {
		if cleanupListener {
			_ = listener.Close()
		}
	}()
	secretBytes := make([]byte, 32)
	count, err := options.Random(secretBytes)
	if err != nil || count != len(secretBytes) {
		return nil, errors.New("generate browser session secret")
	}
	application := &Application{
		lock: instanceLock, database: database, repos: repositories,
		credentials: credentialStore, providers: providerDependencies,
		workspace: workspaceDependencies, preflight: taskPreflight,
		scheduler: scheduler,
		listener:  listener, workers: options.Workers,
		secret:    base64.RawURLEncoding.EncodeToString(secretBytes),
		serveDone: make(chan error, 1),
		heartbeat: options.HeartbeatTimeout, now: options.Now,
		monitorDone:     make(chan struct{}),
		dispatchSignal:  make(chan struct{}, 1),
		dispatchDone:    make(chan struct{}),
		boundRepository: boundRepository,
	}
	cleanupTaskListener := true
	cleanupCheckpointing := true
	defer func() {
		if cleanupTaskListener && application.taskListener != nil {
			_ = application.taskListener.Close()
		}
		if cleanupCheckpointing && application.checkpointClose != nil {
			_ = application.checkpointClose()
		}
	}()
	application.gateway, err = NewWorkerGateway(repositories)
	if err != nil {
		return nil, err
	}
	application.events, err = events.NewHub(repositories, 256)
	if err != nil {
		return nil, err
	}
	application.graphProjection, err = NewGraphProjectionService(
		repositories,
		application.events,
	)
	if err != nil {
		return nil, err
	}
	application.transport, err = transport.NewBoundary(transport.BoundaryOptions{
		SessionToken: application.secret,
		// The bridge request ID is trusted only when this process is also the
		// one serving the browser assets, because only then did the request
		// identity originate at a boundary this process controls.
		TrustBridgeRequestID: options.FrontendAssetsDirectory != "" || options.FrontendAssets != nil,
		Now:                  options.Now,
	})
	if err != nil {
		return nil, err
	}
	checkpointing, err := newApplicationCheckpointing(
		options.DatabasePath,
		repositories,
	)
	if err != nil {
		return nil, err
	}
	application.checkpointClose = checkpointing.close
	acceptanceObservations, err := NewAcceptanceObservationResolver(
		repositories, checkpointing.worktrees, repositories,
	)
	if err != nil {
		return nil, err
	}
	repositories.SetAcceptanceObservationSource(acceptanceObservations)
	reviewMutations, err := NewReviewMutationService(repositories, checkpointing.worktrees)
	if err != nil {
		return nil, err
	}
	application.recoveryDecisions, err = NewRecoveryDecisionService(
		repositories,
		checkpointing.worktrees,
	)
	if err != nil {
		return nil, err
	}
	compatibility, err := NewDurableRecoveryCompatibilitySource(repositories)
	if err != nil {
		return nil, err
	}
	actions, err := NewDurableRecoveryActionSource(repositories)
	if err != nil {
		return nil, err
	}
	observations, err := NewDurableRecoveryObservationSource(
		repositories,
		checkpointing.worktrees,
		compatibility,
		actions,
		workspace.ExecRunner{},
	)
	if err != nil {
		return nil, err
	}
	reconciler, err := NewRecoveryReconciliationService(
		repositories,
		observations,
		checkpointing.checkpoints,
		workspace.ExecRunner{},
	)
	if err != nil {
		return nil, err
	}
	if err := application.recoveryDecisions.ConfigureReconciliation(reconciler); err != nil {
		return nil, err
	}
	taskControls := options.TaskControls
	if application.workers == nil {
		application.supervisor, err = NewSupervisor(repositories, application.gateway)
		if err != nil {
			return nil, err
		}
		// PIPE-148p: without this the capture still happens and is dropped at
		// the boundary, because unscrubbed worker output must not reach storage.
		application.supervisor.SetWorkerDiagnosticRedactor(checkpointing.redactor)
		application.runtime, err = NewWorkerRuntime(
			application.scheduler, application.supervisor,
		)
		if err != nil {
			return nil, err
		}
		// A restored run becomes eligible the moment it is registered, and
		// registration is not a start. Without this the pump learns about it on
		// the fallback tick (AUDIT-018a).
		application.runtime.SetDispatchNotifier(application.notifyDispatch)
		// Releasing the slot and asking for the next task are two steps, and
		// only the first was wired. A run finishing freed capacity and nothing
		// looked at the queue, so a task queued beyond the limit waited until
		// some unrelated launch happened to call StartNext (AUDIT-018).
		if err := application.supervisor.SetCompletionObserver(
			func(taskID domain.TaskID, runID domain.RunID) error {
				err := application.runtime.Complete(taskID, runID)
				// The pump is signalled even when the release failed. The slot
				// may still have been freed by another path, and a spurious
				// pass costs one query.
				application.notifyDispatch()
				return err
			},
		); err != nil {
			return nil, err
		}
		shutdownCheckpoints := options.ShutdownCheckpoints
		if shutdownCheckpoints == nil {
			shutdownCheckpoints = checkpointing.checkpoints
		}
		if err := application.supervisor.
			SetGracefulShutdownCheckpointer(
				shutdownCheckpoints,
			); err != nil {
			return nil, err
		}
		if taskControls == nil {
			taskControls, err = newApplicationTaskControls(
				repositories,
				application.supervisor,
				checkpointing,
				application.notifyDispatch,
			)
			if err != nil {
				return nil, err
			}
		}
		application.workers = application.supervisor
	}

	// The lifecycle adapter is built here, after the worker runtime exists,
	// because starting a task must be able to start a worker. Building it
	// earlier is what produced a start path that recorded a run and executed
	// nothing.
	launcher, err := buildRunLauncher(options, repositories, application)
	if err != nil {
		return nil, err
	}
	application.taskLifecycle, err = NewTaskLifecycleAdapter(
		taskPreflight, repositories, launcher,
	)
	if err != nil {
		return nil, err
	}
	if err := application.taskLifecycle.setAgentRunTimeout(
		options.PipelineTuningRunTimeout,
	); err != nil {
		return nil, err
	}
	// Granting an approval unblocks the task it was blocking, which is a
	// transition the pump cannot observe for itself (AUDIT-018a).
	application.taskLifecycle.SetDispatchNotifier(application.notifyDispatch)
	// The settings surface hands a changed run configuration to the engine that
	// enforces it, so a run started after a change does what the change said
	// rather than what the process was started with. It stays nil on a
	// coordinator with no engine to hand one to, and the settings path reports
	// that rather than offering controls that would change nothing.
	var flowSettings flowSettingsApplier
	// Intake requires a base revision, a toolchain version, a validation
	// profile, and a baseline model. Every one is a fact about this machine and
	// this build rather than a decision, so the coordinator reads them here. A
	// client supplying them would be guessing, and the guess would land inside
	// the fingerprint that gates memory retrieval and routing.
	environment, err := NewTaskEnvironmentObserver(
		repositories, checkpointing.worktrees, buildinfo.Current(),
	)
	if err != nil {
		return nil, err
	}
	application.taskLifecycle.SetEnvironmentObserver(environment)
	if agent, agentErr := buildAgentExecution(
		options, repositories, application.events, checkpointing,
		application.graphProjection,
	); agentErr != nil {
		return nil, agentErr
	} else if agent != nil {
		// A resumed run never comes back through task preflight, so it has no
		// eligible memory set and would see nothing. Giving it the retrieval
		// service is what lets it run the pre-work gate for itself.
		agent.WithRetrieval(retrievalService)
		application.taskLifecycle.SetAgentExecution(agent)
		// The settings surface hands a changed configuration to this engine, so
		// a run started after the change does what the change said rather than
		// what the process was started with.
		flowSettings = flowSettingsFunc(func(settings pipeline.Settings) error {
			_, err := agent.WithSettings(settings)
			return err
		})
	}

	if taskControls == nil {
		return nil, errors.New(
			"task control service is required with a custom worker controller",
		)
	}
	if safeResumeExecutor, available := taskControls.(recoverySafeResumeExecutor); available {
		safeResume, safeResumeErr := NewRecoverySafeResumeService(
			repositories, observations, safeResumeExecutor,
		)
		if safeResumeErr != nil {
			return nil, safeResumeErr
		}
		if safeResumeErr = application.recoveryDecisions.ConfigureSafeResume(safeResume); safeResumeErr != nil {
			return nil, safeResumeErr
		}
	}
	taskAddress := options.TaskListenAddress
	if taskAddress == "" {
		taskAddress = "127.0.0.1:0"
	}
	application.taskListener, err = listenLoopback(taskAddress)
	if err != nil {
		return nil, err
	}
	taskQueries, err := NewTaskQueryService(repositories)
	if err != nil {
		return nil, err
	}
	taskBudgets, err := NewTaskBudgetService(repositories)
	if err != nil {
		return nil, err
	}
	taskService, err := transport.NewTaskServiceWithRecovery(
		taskControls, taskQueries, taskBudgets, application.recoveryDecisions,
	)
	if err != nil {
		return nil, err
	}
	projectionInvalidations, err := NewTaskProjectionInvalidationService(repositories, application.events)
	if err != nil {
		return nil, err
	}
	if err := projectionInvalidations.ReconcileStartup(ctx); err != nil {
		return nil, err
	}
	if err := taskService.ConfigureProjectionInvalidations(projectionInvalidations); err != nil {
		return nil, err
	}
	// Install the requirement-to-running-task lifecycle so CreateTask and
	// StartTask stop returning Unimplemented.
	taskService.ConfigureTaskLifecycle(application.taskLifecycle)
	threadApplication, err := NewThreadApplication(repositories, application.secret, application.events)
	if err != nil {
		return nil, err
	}
	if err := threadApplication.ConfigureGraphProjection(application.graphProjection); err != nil {
		return nil, err
	}
	threadService, err := transport.NewThreadService(threadApplication)
	if err != nil {
		return nil, err
	}
	sessionSnapshots, err := NewSessionProjectionSnapshotService(repositories, application.events)
	if err != nil {
		return nil, err
	}
	sessionService, err := transport.NewSessionService(application.events, sessionSnapshots)
	if err != nil {
		return nil, err
	}
	frontendTelemetry, err := NewFrontendTelemetryService(repositories)
	if err != nil {
		return nil, err
	}
	// The settings service answered only its telemetry calls, so a settings
	// page could report nothing about the policy governing every run, the
	// providers the coordinator has recorded, or whether a credential those
	// providers need can actually be obtained.
	settingsConfiguration, err := newSettingsApplication(repositories, credentialStore, flowSettings)
	if err != nil {
		return nil, err
	}
	settingsService, err := transport.NewSettingsService(frontendTelemetry, settingsConfiguration)
	if err != nil {
		return nil, err
	}
	graphQueries, err := NewGraphQueryService(repositories)
	if err != nil {
		return nil, err
	}
	graphService, err := transport.NewGraphService(graphQueries)
	if err != nil {
		return nil, err
	}
	memoryQueries, err := NewMemoryQueryService(repositories)
	if err != nil {
		return nil, err
	}
	memoryService, err := transport.NewMemoryService(memoryQueries)
	if err != nil {
		return nil, err
	}
	editorWorkspaces, err := NewEditorWorkspaceResolver(repositories)
	if err != nil {
		return nil, err
	}
	editorExecutable := options.EditorExecutable
	if editorExecutable == "" {
		editorExecutable = "code"
	}
	editorLauncher, err := review.NewCLIEditorLauncher(editorExecutable)
	if err != nil {
		return nil, err
	}
	editorOpens, err := review.NewEditorOpenService(editorWorkspaces, editorLauncher)
	if err != nil {
		return nil, err
	}
	reviewEvidence, err := NewReviewEvidenceService(
		repositories, checkpointing.worktrees, checkpointing.redactor,
	)
	if err != nil {
		return nil, err
	}
	reviewService, err := transport.NewReviewService(editorOpens, reviewEvidence, reviewMutations)
	if err != nil {
		return nil, err
	}
	// What a run produced was durable in SQLite and reachable by no RPC at
	// all, so the interface could render every surface the plan describes and
	// none of the work (FE-006). The reads are task-scoped, and they share the
	// coordinator secret so a page cursor cannot be forged across tasks.
	taskArtifacts, err := newTaskArtifactApplication(repositories, application.secret)
	if err != nil {
		return nil, err
	}
	if err := reviewService.ConfigureTaskArtifacts(taskArtifacts); err != nil {
		return nil, err
	}
	// The pipeline stage ledger was written by every run and readable by
	// nothing outside internal/coordinator: no RPC and no session-event kind
	// exposed a stage's number, name, state, or timing, so the flow's
	// per-stage verdicts were invisible to any interface (PIPE-006b).
	pipelineStages, err := NewPipelineStageReadService(repositories)
	if err != nil {
		return nil, err
	}
	pipelineStageService, err := transport.NewPipelineStageService(pipelineStages)
	if err != nil {
		return nil, err
	}
	application.taskServer = grpc.NewServer(
		grpc.UnaryInterceptor(
			application.transport.UnaryInterceptor(),
		),
		grpc.StreamInterceptor(
			application.transport.StreamInterceptor(),
		),
	)
	codefluxv1.RegisterTaskServiceServer(
		application.taskServer,
		taskService,
	)
	codefluxv1.RegisterThreadServiceServer(application.taskServer, threadService)
	codefluxv1.RegisterSessionServiceServer(application.taskServer, sessionService)
	codefluxv1.RegisterSettingsServiceServer(application.taskServer, settingsService)
	codefluxv1.RegisterGraphServiceServer(application.taskServer, graphService)
	codefluxv1.RegisterReviewServiceServer(application.taskServer, reviewService)
	codefluxv1.RegisterMemoryServiceServer(application.taskServer, memoryService)
	codefluxv1.RegisterPipelineStageServiceServer(application.taskServer, pipelineStageService)
	// The workspace service was declared in the API and never registered, so
	// every call to it returned Unimplemented: the repository picker, the
	// workspace state, and the inspection surface were all unreachable against
	// a coordinator that had the data for each.
	workspaceApplication, err := newWorkspaceApplication(repositories, checkpointing.worktrees)
	if err != nil {
		return nil, err
	}
	workspaceService, err := transport.NewWorkspaceService(workspaceApplication)
	if err != nil {
		return nil, err
	}
	codefluxv1.RegisterWorkspaceServiceServer(application.taskServer, workspaceService)
	// `projects` existed in the schema and nowhere in the product: no service
	// listed them, no route named one, and every repository-scoped surface
	// reached a project only by joining through a repository, so a database
	// holding several was serving whichever one sorted first (FE-004).
	projectApplication, err := newProjectApplication(repositories, application.secret)
	if err != nil {
		return nil, err
	}
	projectService, err := transport.NewProjectService(projectApplication)
	if err != nil {
		return nil, err
	}
	codefluxv1.RegisterProjectServiceServer(application.taskServer, projectService)
	// The repository map was built and tested and never called: nothing in the
	// product read a package, a declaration, or a call, so there was no way to
	// see what code a repository actually contains or which of its declarations
	// are documented atoms.
	codeCollection, err := newCodeCollectionApplication(
		repositories, checkpointing.worktrees, workspace.ExecRunner{},
	)
	if err != nil {
		return nil, err
	}
	codeCollectionService, err := transport.NewCodeCollectionService(codeCollection)
	if err != nil {
		return nil, err
	}
	codefluxv1.RegisterCodeCollectionServiceServer(application.taskServer, codeCollectionService)
	frontendRouteApplication, err := newFrontendRouteApplication(
		repositories, boundRepository.RepositoryID,
	)
	if err != nil {
		return nil, err
	}
	frontendRouteService, err := transport.NewFrontendRouteService(frontendRouteApplication)
	if err != nil {
		return nil, err
	}
	codefluxv1.RegisterFrontendRouteServiceServer(application.taskServer, frontendRouteService)
	application.taskServeDone = make(chan error, 1)
	go func() {
		application.taskServeDone <- application.taskServer.Serve(
			application.taskListener,
		)
	}()
	application.recovery, err = repositories.AbandonActiveWorkerLeasesAfterRestart(ctx)
	if err != nil {
		return nil, err
	}
	for _, candidate := range application.recovery {
		if candidate.Lease.ProcessID == nil {
			continue
		}
		alive, probeErr := worker.ProcessAlive(*candidate.Lease.ProcessID)
		if probeErr != nil || alive {
			application.orphans = append(
				application.orphans,
				OrphanedWorkerCandidate{
					Recovery: candidate, Alive: alive, Unknown: probeErr != nil,
					IdentityUnverified: true,
				},
			)
		}
	}
	application.worktrees, err = RecoverInvalidWorktrees(
		ctx, repositories, gitwork.ExecRunner{},
	)
	if err != nil {
		return nil, err
	}
	application.taskRuns, err = RecoverUnownedTaskRuns(ctx, repositories)
	if err != nil {
		return nil, err
	}
	patches, err := NewDurableRecoveryPatchLocator(
		repositories,
		workspace.ExecRunner{},
	)
	if err != nil {
		return nil, err
	}
	assessments, err := NewRecoveryAssessmentService(
		repositories,
		observations,
		patches,
	)
	if err != nil {
		return nil, err
	}
	application.recoveryAssessments, err =
		assessments.AssessIncompleteTaskRuns(
			ctx,
			maximumRecoveryCandidates,
		)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", application.health)
	mux.Handle(
		"POST /internal/worker/heartbeat",
		application.gateway.Handler(),
	)
	if options.FrontendAssetsDirectory != "" || options.FrontendAssets != nil {
		info := buildinfo.Current()
		// The construction-time payload is built by the SAME function that
		// answers each request, rather than by a second copy of the assembly
		// (FE-001). Two copies is how the served document and the per-request
		// document drifted: the shrink that made the payload constant-size had
		// to be applied twice, and applying it once was indistinguishable from
		// applying it at all.
		//
		// A failure here is fatal rather than falling back, because this value
		// IS the fallback: serving a document nobody could build would leave a
		// browser with nothing to mount against and no error saying why.
		staticBootstrap, staticErr := currentFrontendBootstrap(
			ctx, repositories, info, boundRepository.RepositoryID,
		)
		if staticErr != nil {
			return nil, staticErr
		}
		frontend, frontendErr := frontendserver.NewHandler(
			frontendserver.Options{
				Assets:          options.FrontendAssets,
				AssetsDirectory: options.FrontendAssetsDirectory,
				GRPCServer:      application.taskServer,
				SessionToken:    application.secret,
				Bootstrap:       staticBootstrap,
				// The payload is recomputed per request. Captured once, it
				// described the database as it was when the coordinator
				// started, so a browser reloading after a repository was
				// opened read a first-run answer and stayed in local preview.
				BootstrapProvider: func(requestContext context.Context) (
					frontendserver.Bootstrap, error,
				) {
					return currentFrontendBootstrap(
						requestContext, repositories, info, boundRepository.RepositoryID,
					)
				},
			},
		)
		if frontendErr != nil {
			return nil, frontendErr
		}
		mux.Handle("/", frontend)
	}
	application.server = &http.Server{
		Handler: mux, ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout: 30 * time.Second,
	}
	application.accepting.Store(true)
	go func() {
		err := application.server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		application.serveDone <- err
	}()
	monitorContext, stopMonitor := context.WithCancel(context.Background())
	application.monitorStop = stopMonitor
	go application.monitorWorkerHeartbeats(monitorContext)
	dispatchContext, stopDispatch := context.WithCancel(context.Background())
	application.dispatchStop = stopDispatch
	go application.startDispatchPump(dispatchContext)
	cleanupLock = false
	cleanupDatabase = false
	cleanupListener = false
	cleanupTaskListener = false
	cleanupCheckpointing = false
	return application, nil
}

func (application *Application) WorkerGateway() *WorkerGateway {
	return application.gateway
}

func (application *Application) EventHub() *events.Hub {
	return application.events
}

// Repositories exposes the durable store the application already owns.
//
// A harness or diagnostic that opened its own connection to the same file
// would contend with this one for SQLite's single writer and could observe
// state the application had not yet committed. Sharing the application's
// repositories is the only way to read what the application actually sees.
func (application *Application) Repositories() *storage.Repositories {
	return application.repos
}

// BoundRepository exposes the scope StartApplication bound through
// ApplicationOptions.RepositoryPath, if one was given. Its RepositoryID is
// zero when no repository was named at start (FE-001).
func (application *Application) BoundRepository() storage.LocalBootstrap {
	return application.boundRepository
}

// GraphProjectionService exposes the durable task-event projection hook to
// coordinator task producers. The service publishes only after SQLite commit.
func (application *Application) GraphProjectionService() *GraphProjectionService {
	return application.graphProjection
}

func (application *Application) ProviderDependencies() ProviderDependencies {
	return application.providers
}

func (application *Application) WorkspaceDependencies() WorkspaceDependencies {
	return application.workspace
}

// TaskLifecycleApplication exposes the requirement-to-running-task lifecycle
// the CreateTask and StartTask RPCs delegate to.
func (application *Application) TaskLifecycleApplication() *TaskLifecycleAdapter {
	return application.taskLifecycle
}

// TaskPreflightService exposes the fixed-policy preparation, start, and
// terminal outcome lifecycle to product handlers.
func (application *Application) TaskPreflightService() *TaskPreflightService {
	return application.preflight
}

func (application *Application) TransportBoundary() *transport.Boundary {
	return application.transport
}

func (application *Application) WorkerRuntime() *WorkerRuntime {
	return application.runtime
}

func (application *Application) SubmitWorker(
	ctx context.Context,
	queue storage.EnqueueTask,
	start StartWorker,
) (QueuePosition, error) {
	if !application.accepting.Load() {
		return QueuePosition{}, errors.New("coordinator is not accepting mutations")
	}
	if application.runtime == nil {
		return QueuePosition{}, errors.New("default worker runtime is unavailable")
	}
	return application.runtime.Submit(ctx, queue, start)
}

func (application *Application) StartNextWorker(
	ctx context.Context,
) (storage.WorkerLease, bool, error) {
	if !application.accepting.Load() {
		return storage.WorkerLease{}, false,
			errors.New("coordinator is not accepting mutations")
	}
	if application.runtime == nil {
		return storage.WorkerLease{}, false,
			errors.New("default worker runtime is unavailable")
	}
	return application.runtime.StartNext(ctx)
}

func (application *Application) QueueWorkerControl(
	runID domain.RunID,
	control worker.Control,
) error {
	if !application.accepting.Load() {
		return errors.New("coordinator is not accepting mutations")
	}
	if application.supervisor == nil {
		return errors.New("default worker supervisor is unavailable")
	}
	return application.supervisor.QueueControl(runID, control)
}

func (application *Application) WorkerQueuePosition(
	taskID domain.TaskID,
) (QueuePosition, error) {
	if taskID.IsZero() || application.runtime == nil {
		return QueuePosition{}, errors.New("worker queue position is unavailable")
	}
	position := application.runtime.Position(taskID)
	if position.Position == 0 {
		return QueuePosition{}, errors.New("task is not queued")
	}
	return position, nil
}

func (application *Application) health(
	writer http.ResponseWriter,
	request *http.Request,
) {
	writer.Header().Set("Content-Type", "application/json")
	writer.Header().Set("Cache-Control", "no-store")
	if !application.accepting.Load() {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(`{"status":"error","database":"unknown","migrations":"unknown"}`))
		return
	}
	if application.database == nil {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(`{"status":"error","database":"unavailable","migrations":"unknown"}`))
		return
	}
	diagnostics, err := application.database.Diagnose(request.Context())
	if err != nil {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(`{"status":"error","database":"unavailable","migrations":"unknown"}`))
		return
	}
	if diagnostics.SchemaVersion != migrations.LatestVersion() || diagnostics.FailedMigrations != 0 {
		writer.WriteHeader(http.StatusServiceUnavailable)
		_, _ = writer.Write([]byte(`{"status":"error","database":"ready","migrations":"required"}`))
		return
	}
	writer.WriteHeader(http.StatusOK)
	_, _ = writer.Write([]byte(
		`{"status":"ok","database":"ready","migrations":"current","isolation":"` + worker.DefaultIsolationLabel + `"}`,
	))
}

func (application *Application) Address() string {
	return application.listener.Addr().String()
}

func (application *Application) BrowserSessionSecret() string {
	return application.secret
}

func (application *Application) TaskControlAddress() string {
	if application.taskListener == nil {
		return ""
	}
	return application.taskListener.Addr().String()
}

func (application *Application) RecoveryCandidates() []storage.RecoveryCandidate {
	application.recoveryMu.Lock()
	defer application.recoveryMu.Unlock()
	return append([]storage.RecoveryCandidate(nil), application.recovery...)
}

func (application *Application) WorktreeRecoveryCandidates() []storage.WorktreeRecoveryCandidate {
	return append(
		[]storage.WorktreeRecoveryCandidate(nil),
		application.worktrees...,
	)
}

func (application *Application) OrphanedWorkerCandidates() []OrphanedWorkerCandidate {
	return append([]OrphanedWorkerCandidate(nil), application.orphans...)
}

func (application *Application) TaskRunRecoveryCandidates() []storage.UnownedTaskRunRecoveryCandidate {
	return append(
		[]storage.UnownedTaskRunRecoveryCandidate(nil),
		application.taskRuns...,
	)
}

// RecoveryAssessments returns the immutable startup recovery presentation
// facts. No candidate has been resumed automatically.
func (application *Application) RecoveryAssessments() []storage.RecoveryAssessmentRecord {
	return append(
		[]storage.RecoveryAssessmentRecord(nil),
		application.recoveryAssessments...,
	)
}

// RecoveryDecisionService exposes explicit user-authorized recovery actions.
func (application *Application) RecoveryDecisionService() *RecoveryDecisionService {
	return application.recoveryDecisions
}

func (application *Application) AcceptingMutations() bool {
	return application.accepting.Load()
}

func (application *Application) Shutdown(ctx context.Context) error {
	application.closeOnce.Do(func() {
		application.accepting.Store(false)
		var schedulerErr error
		if application.runtime != nil {
			schedulerErr = application.runtime.Shutdown(ctx)
		} else {
			schedulerErr = application.scheduler.Shutdown(ctx)
		}
		application.monitorStop()
		<-application.monitorDone
		if application.dispatchStop != nil {
			application.dispatchStop()
			<-application.dispatchDone
		}
		var workerErr error
		if application.workers != nil {
			workerErr = application.workers.CheckpointAndStopAll(ctx)
		}
		var checkpointResourcesErr error
		if application.checkpointClose != nil {
			checkpointResourcesErr = application.checkpointClose()
		}
		eventErr := application.events.Close()
		var taskServerErr error
		if application.taskServer != nil {
			taskServerErr = transport.StopGRPCServer(
				ctx,
				application.taskServer,
			)
			if application.taskListener != nil {
				closeErr := application.taskListener.Close()
				if !errors.Is(closeErr, net.ErrClosed) {
					taskServerErr = errors.Join(
						taskServerErr,
						closeErr,
					)
				}
			}
			serveErr := <-application.taskServeDone
			if !errors.Is(serveErr, grpc.ErrServerStopped) &&
				!errors.Is(serveErr, net.ErrClosed) {
				taskServerErr = errors.Join(
					taskServerErr,
					serveErr,
				)
			}
		}
		serverErr := application.server.Shutdown(ctx)
		if serverErr != nil {
			serverErr = errors.Join(serverErr, application.server.Close())
		}
		serveErr := <-application.serveDone
		checkpoint, checkpointErr := application.database.CheckpointWAL(ctx, true)
		if checkpointErr == nil && checkpoint.Busy {
			checkpointErr = errors.New("database WAL remained busy during shutdown")
		}
		databaseErr := application.database.Close(ctx)
		lockErr := application.lock.Close()
		application.closeErr = errors.Join(
			schedulerErr, workerErr, checkpointResourcesErr, eventErr,
			taskServerErr, serverErr,
			serveErr, checkpointErr,
			databaseErr, lockErr,
		)
	})
	return application.closeErr
}

func (application *Application) monitorWorkerHeartbeats(ctx context.Context) {
	defer close(application.monitorDone)
	interval := application.heartbeat / 3
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			candidates, err := application.repos.ExpireWorkerHeartbeats(
				ctx, application.now().Add(-application.heartbeat),
			)
			if err != nil {
				continue
			}
			for _, candidate := range candidates {
				application.gateway.Unregister(candidate.Lease.RunID)
			}
			if len(candidates) != 0 {
				application.recoveryMu.Lock()
				application.recovery = append(application.recovery, candidates...)
				application.recoveryMu.Unlock()
			}
		}
	}
}

func listenLoopback(address string) (net.Listener, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, fmt.Errorf("parse coordinator listen address: %w", err)
	}
	ip := net.ParseIP(host)
	if ip == nil || !ip.IsLoopback() {
		return nil, errors.New("coordinator must bind to a literal loopback address")
	}
	listener, err := net.Listen("tcp", address)
	if err != nil {
		// The cause is named rather than left as a bare syscall error because
		// on a fixed port it is nearly always the same one: a coordinator from
		// an earlier run that was never stopped. The previous ephemeral default
		// hid that failure mode entirely — every stale server got its own port,
		// so nothing collided and nothing was ever cleaned up.
		//
		// The in-use case is not detected separately: Windows reports
		// WSAEADDRINUSE rather than syscall.EADDRINUSE, so a portable check
		// costs more than telling the truth in one sentence.
		return nil, fmt.Errorf(
			"listen on coordinator loopback %s (if the port is in use, a "+
				"coordinator from an earlier run is probably still running; stop "+
				"it, or pass --address 127.0.0.1:PORT): %w",
			address, err)
	}
	return listener, nil
}

// currentFrontendBootstrap reads the compatibility envelope a browser needs
// right now.
//
// Everything in it changes with use: a repository opened, a thread created,
// first-run completed. Serving a payload captured at startup meant a browser
// that reloaded after any of those read a stale answer, found no workspace to
// attach a session to, and stayed in local preview with sample content and a
// composer that refused to send.
func currentFrontendBootstrap(
	ctx context.Context,
	repositories *storage.Repositories,
	info buildinfo.Info,
	boundRepositoryID domain.RepositoryID,
) (frontendserver.Bootstrap, error) {
	access, err := repositories.ReadFrontendRouteAccess(ctx)
	if err != nil {
		if errors.Is(err, storage.ErrFrontendRouteAccessBoundExceeded) {
			// Wrapped with frontendserver's own sentinel (FE-009) so the
			// handler can distinguish this from an ordinary transient read
			// failure without importing the storage package to do it.
			return frontendserver.Bootstrap{}, fmt.Errorf(
				"%w: %v", frontendserver.ErrRouteAccessBoundExceeded, err)
		}
		return frontendserver.Bootstrap{}, err
	}
	// The bound repository's own scope is resolved directly, rather than
	// trusting ReadFrontendRouteAccess's identity-order scan for which
	// session/thread/workspace to select: that scan does not merely pick
	// "the oldest row" -- it is nondeterministic across runs on identical
	// data whenever two bootstraps share a millisecond, because newUUIDv7
	// carries no intra-millisecond monotonic counter.
	if !boundRepositoryID.IsZero() {
		if scope, scopeErr := repositories.ResolveRepositoryRouteScope(
			ctx, boundRepositoryID,
		); scopeErr == nil {
			access.SelectedRepositoryID = scope.RepositoryID
			access.SelectedWorkspaceID = scope.WorkspaceID
			if scope.HasDefaultThread {
				access.SelectedThreadID = scope.DefaultThread
				access.SelectedSessionID = scope.DefaultSession
			} else {
				access.SelectedThreadID = domain.ThreadID{}
				access.SelectedSessionID = domain.SessionID{}
			}
		}
		// A resolve failure (the bound repository was deleted mid-session,
		// for instance) falls back to the scan result above rather than
		// failing the whole document -- the same "a stale answer still
		// lets the interface mount" reasoning the caller already applies
		// to a provider failure.
	}
	bootstrap := frontendserver.Bootstrap{
		ApplicationVersion: info.Version,
		APIVersion:         "codeflux.v1",
		SchemaVersion:      int(info.SchemaVersion),
		FrontendVersion:    info.FrontendVersion,
		RouteAccess: frontendserver.RouteAccess{
			FirstRunComplete: access.FirstRunComplete,
		},
	}
	// The document carries the BOUND scope and nothing else (FE-001).
	//
	// It used to embed every accessible repository and thread identity in the
	// database. At the 10,000-identity bound that is roughly 605 KiB of
	// identifiers served on every page load, growing with use, and past the
	// bound the read fails outright and the browser is served a frozen document
	// forever. Thread count, not project count, was the dominant term.
	//
	// A browser now asks FrontendRouteService about the one route it is on, and
	// merges that answer into the same allowlists route restoration has always
	// checked. Keeping the bound repository and its default thread here is what
	// makes the common case -- an ordinary single-repository install, and the
	// front door of any install -- decidable with no round trip at all.
	//
	// The size is constant: at most one repository identity and one thread
	// identity regardless of how many the database holds.
	if !access.SelectedRepositoryID.IsZero() {
		bootstrap.RouteAccess.AccessibleRepositories = []*codefluxv1.StableIdentity{{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
			Value: access.SelectedRepositoryID.String(),
		}}
	}
	if !access.SelectedThreadID.IsZero() {
		bootstrap.RouteAccess.AccessibleThreads = []*codefluxv1.StableIdentity{{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_THREAD,
			Value: access.SelectedThreadID.String(),
		}}
	}
	// ArchivedThreads is deliberately left empty. The bound thread is never
	// archived -- ResolveRepositoryRouteScope selects a non-archived one -- so
	// there is nothing constant-size to put here, and an archived thread a
	// person deep-links to is classified by the resolver on its own route.
	if !access.SelectedWorkspaceID.IsZero() {
		bootstrap.SelectedWorkspaceID = &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_WORKSPACE,
			Value: access.SelectedWorkspaceID.String(),
		}
	}
	// The session is what the browser opens a stream against. Publishing the
	// workspace without it produced an interface that had every identity it
	// needed to draw itself and no way to receive a single update.
	if !access.SelectedSessionID.IsZero() {
		bootstrap.SelectedSessionID = &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_SESSION,
			Value: access.SelectedSessionID.String(),
		}
		bootstrap.SelectedThreadID = &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_THREAD,
			Value: access.SelectedThreadID.String(),
		}
		bootstrap.SelectedRepositoryID = &codefluxv1.StableIdentity{
			Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_REPOSITORY,
			Value: access.SelectedRepositoryID.String(),
		}
	}
	return bootstrap, nil
}
