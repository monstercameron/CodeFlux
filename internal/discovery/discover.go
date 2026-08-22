package discovery

import "fmt"

// Result is the complete outcome of discovering a repository's Go build
// and test invocation.
//
// Found distinguishes "this repository has no discoverable Go module" from
// every other outcome. When Found is false, Build and Test are zero and
// FallbackReason explains why, so a caller records an explicit fallback
// rather than treating an absent module as an opaque gate failure
// (PIPE-122, PIPE-123). FallbackReason is also set, with Found still true,
// when the module was located but a candidate build tag failed
// [Command.Validate]: discovery refuses to guess past a rejected tag, and
// records the refusal instead of discovering a command that would only be
// refused again later.
type Result struct {
	Found          bool
	ModuleDir      string
	Tags           []string
	Build          Command
	Test           Command
	FallbackReason string
}

// DiscoverGoCommands finds the Go module nearest the root of worktreeRoot
// (supporting a module that is not at the worktree root, PIPE-123),
// determines whether its test suite needs build tags to run anything at
// all (also PIPE-123), and returns the validated [Command] values a caller
// may submit for permission-policy approval (PIPE-122).
//
// It performs no execution and no I/O beyond reading the worktree's own
// files; approving or running the returned commands is entirely the
// caller's decision, made through the mediated permission policy.
func DiscoverGoCommands(worktreeRoot string) (Result, error) {
	moduleDir, found, err := FindModuleDir(worktreeRoot)
	if err != nil {
		return Result{}, fmt.Errorf("discovery: locate go module beneath %q: %w", worktreeRoot, err)
	}
	if !found {
		return Result{
			Found: false,
			FallbackReason: "no go.mod was found beneath the worktree root; " +
				"falling back to no discoverable Go build or test command",
		}, nil
	}
	tags, tagErr := DiscoverRequiredTestTags(worktreeRoot, moduleDir)
	if tagErr != nil {
		return Result{
			Found:     true,
			ModuleDir: moduleDir,
			FallbackReason: fmt.Sprintf(
				"module found at %q, but build-tag discovery refused a candidate "+
					"rather than guess past it: %v", moduleDir, tagErr),
		}, nil
	}
	build := Command{Tool: goExecutable, Verb: VerbBuild, ModuleDir: moduleDir, Tags: tags}
	test := Command{Tool: goExecutable, Verb: VerbTest, ModuleDir: moduleDir, Tags: tags}
	if err := build.Validate(); err != nil {
		return Result{
			Found: true, ModuleDir: moduleDir,
			FallbackReason: fmt.Sprintf("discovered build command was refused: %v", err),
		}, nil
	}
	if err := test.Validate(); err != nil {
		return Result{
			Found: true, ModuleDir: moduleDir,
			FallbackReason: fmt.Sprintf("discovered test command was refused: %v", err),
		}, nil
	}
	return Result{
		Found: true, ModuleDir: moduleDir, Tags: tags,
		Build: build, Test: test,
	}, nil
}
