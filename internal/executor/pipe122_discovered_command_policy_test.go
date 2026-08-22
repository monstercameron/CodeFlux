package executor

import (
	"path/filepath"
	"reflect"
	"testing"

	"codeflux.dev/codeflux/internal/discovery"
)

// TestPIPE122_DiscoveredCommandApprovalMatchesPreviousHardcodedInvocation
// proves that for an ordinary root-module repository, discovering the
// command and approving it produces the exact ActionPattern the
// previously hardcoded agentPermissionPolicy built by hand, and that a
// tool request naming that exact invocation is classified automatic —
// the same behavior the pre-existing
// TestApprovedProjectCommandRequiresExactArray asserts for the hardcoded
// version.
func TestPIPE122_DiscoveredCommandApprovalMatchesPreviousHardcodedInvocation(t *testing.T) {
	t.Parallel()
	worktree := filepath.Join(t.TempDir(), "task")
	taskID := fixtureExecutorTaskID(t, 122)
	discovered := discovery.Result{
		Found: true, ModuleDir: ".",
		Build: discovery.Command{Tool: "go", Verb: discovery.VerbBuild, ModuleDir: "."},
		Test:  discovery.Command{Tool: "go", Verb: discovery.VerbTest, ModuleDir: "."},
	}
	patterns, err := ApprovedCommandPatternsFromDiscoveredGoCommands(taskID, worktree, discovered)
	if err != nil {
		t.Fatalf("ApprovedCommandPatternsFromDiscoveredGoCommands: %v", err)
	}
	previouslyHardcoded := ActionPattern{
		TaskID: taskID, Tool: ToolTest,
		Arguments:        []string{"go", "test", "./..."},
		WorkingDirectory: filepath.Clean(worktree),
		Effects: []SideEffect{
			EffectRepositoryRead, EffectSubprocess,
		},
	}
	found := false
	for _, pattern := range patterns {
		if reflect.DeepEqual(pattern, previouslyHardcoded) {
			found = true
		}
	}
	if !found {
		t.Fatalf("patterns = %#v, want one equal to the previously hardcoded pattern %#v",
			patterns, previouslyHardcoded)
	}

	policy := PermissionPolicy{
		TaskID: taskID, WorktreePath: worktree, TaskActive: true,
		ApprovedCommands: patterns,
	}
	request := fixtureToolRequest(t, ToolTest)
	request.TaskID = taskID
	request.WorkingDirectory = worktree
	request.ClaimedAuthority = AuthorityAutomaticRead
	request.ExpectedSideEffects = []SideEffect{EffectSubprocess, EffectRepositoryRead}
	request.Arguments = []ToolArgument{
		{Name: "executable", Value: "go"},
		{Name: "argument", Value: "test"},
		{Name: "argument", Value: "./..."},
	}
	assertPolicyOutcome(t, request, policy, OutcomeAutomatic, AuthorityPrivileged)
}

// TestPIPE122_DiscoveredCommandApprovalIsCheckedNotBypassed proves the
// discovered command is subject to the same exact-match policy
// enforcement as any other approved command: a request that adds one
// argument the discovery never approved still requires approval, so
// discovering a command never becomes a way to run something wider than
// what was discovered.
func TestPIPE122_DiscoveredCommandApprovalIsCheckedNotBypassed(t *testing.T) {
	t.Parallel()
	worktree := filepath.Join(t.TempDir(), "task")
	taskID := fixtureExecutorTaskID(t, 123)
	discovered := discovery.Result{
		Found: true, ModuleDir: ".",
		Build: discovery.Command{Tool: "go", Verb: discovery.VerbBuild, ModuleDir: "."},
		Test:  discovery.Command{Tool: "go", Verb: discovery.VerbTest, ModuleDir: "."},
	}
	patterns, err := ApprovedCommandPatternsFromDiscoveredGoCommands(taskID, worktree, discovered)
	if err != nil {
		t.Fatalf("ApprovedCommandPatternsFromDiscoveredGoCommands: %v", err)
	}
	policy := PermissionPolicy{
		TaskID: taskID, WorktreePath: worktree, TaskActive: true,
		ApprovedCommands: patterns,
	}
	tampered := fixtureToolRequest(t, ToolTest)
	tampered.TaskID = taskID
	tampered.WorkingDirectory = worktree
	tampered.ClaimedAuthority = AuthorityAutomaticRead
	tampered.ExpectedSideEffects = []SideEffect{EffectSubprocess, EffectRepositoryRead}
	tampered.Arguments = []ToolArgument{
		{Name: "executable", Value: "go"},
		{Name: "argument", Value: "test"},
		{Name: "argument", Value: "./..."},
		{Name: "argument", Value: "-run=Malicious"},
	}
	assertPolicyOutcome(t, tampered, policy, OutcomeApprovalRequired, AuthorityPrivileged)

	// A request in a directory the discovered command was never approved
	// for is denied the same way.
	elsewhere := fixtureToolRequest(t, ToolTest)
	elsewhere.TaskID = taskID
	elsewhere.WorkingDirectory = filepath.Join(worktree, "other")
	elsewhere.ClaimedAuthority = AuthorityAutomaticRead
	elsewhere.ExpectedSideEffects = []SideEffect{EffectSubprocess, EffectRepositoryRead}
	elsewhere.Arguments = []ToolArgument{
		{Name: "executable", Value: "go"},
		{Name: "argument", Value: "test"},
		{Name: "argument", Value: "./..."},
	}
	assertPolicyOutcome(t, elsewhere, policy, OutcomeApprovalRequired, AuthorityPrivileged)
}

// TestPIPE122_DiscoveredCommandApprovalCoversNonRootModuleAndTags proves
// PIPE-123's two cases reach the permission policy correctly: the
// approved pattern's working directory is the module subdirectory, not
// the worktree root, and its arguments carry the discovered -tags flag.
func TestPIPE122_DiscoveredCommandApprovalCoversNonRootModuleAndTags(t *testing.T) {
	t.Parallel()
	worktree := filepath.Join(t.TempDir(), "task")
	taskID := fixtureExecutorTaskID(t, 124)
	discovered := discovery.Result{
		Found: true, ModuleDir: "server", Tags: []string{"integration"},
		Build: discovery.Command{Tool: "go", Verb: discovery.VerbBuild, ModuleDir: "server", Tags: []string{"integration"}},
		Test:  discovery.Command{Tool: "go", Verb: discovery.VerbTest, ModuleDir: "server", Tags: []string{"integration"}},
	}
	patterns, err := ApprovedCommandPatternsFromDiscoveredGoCommands(taskID, worktree, discovered)
	if err != nil {
		t.Fatalf("ApprovedCommandPatternsFromDiscoveredGoCommands: %v", err)
	}
	if len(patterns) != 2 {
		t.Fatalf("patterns = %#v, want build and test", patterns)
	}
	wantDir := filepath.Clean(filepath.Join(worktree, "server"))
	wantTestArgs := []string{"go", "test", "-tags", "integration", "./..."}
	wantBuildArgs := []string{"go", "build", "-tags", "integration", "./..."}
	var sawTest, sawBuild bool
	for _, pattern := range patterns {
		if pattern.WorkingDirectory != wantDir {
			t.Fatalf("pattern %#v has WorkingDirectory %q, want %q", pattern, pattern.WorkingDirectory, wantDir)
		}
		switch pattern.Tool {
		case ToolTest:
			sawTest = true
			if !reflect.DeepEqual(pattern.Arguments, wantTestArgs) {
				t.Fatalf("test arguments = %v, want %v", pattern.Arguments, wantTestArgs)
			}
		case ToolBuild:
			sawBuild = true
			if !reflect.DeepEqual(pattern.Arguments, wantBuildArgs) {
				t.Fatalf("build arguments = %v, want %v", pattern.Arguments, wantBuildArgs)
			}
		default:
			t.Fatalf("unexpected tool %q", pattern.Tool)
		}
	}
	if !sawTest || !sawBuild {
		t.Fatalf("patterns = %#v, want both build and test", patterns)
	}
}

// TestPIPE122_DiscoveredCommandApprovalIsNilWhenNothingWasDiscovered
// proves the explicit fallback approves nothing rather than approving a
// guessed command.
func TestPIPE122_DiscoveredCommandApprovalIsNilWhenNothingWasDiscovered(t *testing.T) {
	t.Parallel()
	worktree := filepath.Join(t.TempDir(), "task")
	taskID := fixtureExecutorTaskID(t, 125)
	discovered := discovery.Result{Found: false, FallbackReason: "no go.mod found"}
	patterns, err := ApprovedCommandPatternsFromDiscoveredGoCommands(taskID, worktree, discovered)
	if err != nil {
		t.Fatalf("ApprovedCommandPatternsFromDiscoveredGoCommands: %v", err)
	}
	if patterns != nil {
		t.Fatalf("patterns = %#v, want nil for a repository with nothing discovered", patterns)
	}
}

// TestPIPE122_DiscoveredCommandApprovalRefusesAnAdversarialResult proves
// this adapter re-validates a discovery.Result rather than trusting it:
// even if a corrupted or adversarial Result reached this function with a
// path that escapes the worktree, it is refused rather than turned into
// an approved command.
func TestPIPE122_DiscoveredCommandApprovalRefusesAnAdversarialResult(t *testing.T) {
	t.Parallel()
	worktree := filepath.Join(t.TempDir(), "task")
	taskID := fixtureExecutorTaskID(t, 126)
	discovered := discovery.Result{
		Found: true, ModuleDir: "../../escaped",
		Test: discovery.Command{Tool: "go", Verb: discovery.VerbTest, ModuleDir: "../../escaped"},
	}
	if _, err := ApprovedCommandPatternsFromDiscoveredGoCommands(taskID, worktree, discovered); err == nil {
		t.Fatal("ApprovedCommandPatternsFromDiscoveredGoCommands accepted a path escaping the worktree")
	}
}
