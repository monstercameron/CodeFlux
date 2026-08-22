package executor

import (
	"fmt"
	"path/filepath"

	"codeflux.dev/codeflux/internal/discovery"
	"codeflux.dev/codeflux/internal/domain"
)

// ApprovedCommandPatternsFromDiscoveredGoCommands turns a discovered
// repository build/test invocation (internal/discovery, PIPE-122,
// PIPE-123) into the exact [ActionPattern] values a task's
// [PermissionPolicy] may approve.
//
// This is the seam PIPE-122 asks for: discovering a command is not the
// same as approving it, and approval only ever happens here, by handing
// the discovered [discovery.Command] values through their own
// [discovery.Command.Argv] and [discovery.Command.Dir] validation and then
// into the same [ActionPattern] shape every other approved command uses.
// Nothing this function returns bypasses [ClassifyAuthority]: a caller
// still assigns the result to PermissionPolicy.ApprovedCommands, and every
// tool request is still classified against it exactly as
// TestApprovedProjectCommandRequiresExactArray already proves for the
// previously hardcoded invocation.
//
// A repository with no discoverable command (discovered.Found is false)
// approves nothing and returns no error: that is the explicit fallback
// PIPE-122 and PIPE-123 both ask for, not a failure to approve.
func ApprovedCommandPatternsFromDiscoveredGoCommands(
	taskID domain.TaskID,
	worktree string,
	discovered discovery.Result,
) ([]ActionPattern, error) {
	if !discovered.Found {
		return nil, nil
	}
	candidates := []struct {
		command discovery.Command
		tool    ToolName
	}{
		{discovered.Test, ToolTest},
		{discovered.Build, ToolBuild},
	}
	patterns := make([]ActionPattern, 0, len(candidates))
	for _, candidate := range candidates {
		argv, err := candidate.command.Argv()
		if err != nil {
			return nil, fmt.Errorf(
				"approve discovered %s command: %w", candidate.tool, err)
		}
		dir, err := candidate.command.Dir(worktree)
		if err != nil {
			return nil, fmt.Errorf(
				"approve discovered %s command: %w", candidate.tool, err)
		}
		patterns = append(patterns, ActionPattern{
			TaskID:           taskID,
			Tool:             candidate.tool,
			Arguments:        argv,
			WorkingDirectory: filepath.Clean(dir),
			Effects: []SideEffect{
				EffectRepositoryRead, EffectSubprocess,
			},
		})
	}
	return patterns, nil
}
