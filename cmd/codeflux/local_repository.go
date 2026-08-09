package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// localRepositoryTarget is the repository directory a started coordinator
// will bind to.
//
// It carries only what `git` answered, not a durable bootstrap: resolving it
// no longer touches the database (FE-001). Binding happens once, inside
// coordinator.StartApplication, before the frontend handler is built --
// resolving the target here and binding it there, in that order, is what
// lets the front door land on this repository on its very first pass rather
// than on whichever bootstrap row happened to already exist.
type localRepositoryTarget struct {
	Path string
	// Identity is the head revision Path was resolved at. Anything a started
	// coordinator records against this project must name this same revision,
	// which is why it is carried out of here rather than re-read later by a
	// second `git rev-parse` that could answer differently.
	Identity string
}

// resolveLocalRepositoryTarget locates the repository the coordinator should
// bind to and reads its head revision, without recording anything.
//
// The path defaults to the working directory, because the overwhelmingly
// common case is running the command inside the repository you mean. It is
// resolved and verified before anything is recorded: a coordinator that
// recorded a path which is not a Git repository would produce a workspace
// whose every task fails at its first command.
func resolveLocalRepositoryTarget(
	ctx context.Context,
	requested string,
) (localRepositoryTarget, error) {
	path := strings.TrimSpace(requested)
	if path == "" {
		working, err := os.Getwd()
		if err != nil {
			return localRepositoryTarget{}, errors.New(
				"no repository was named and the working directory is unavailable; " +
					"pass --repository PATH")
		}
		path = working
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return localRepositoryTarget{}, fmt.Errorf("resolve repository path %q: %w", path, err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return localRepositoryTarget{}, fmt.Errorf(
			"no directory at %s; pass --repository PATH", absolute)
	}
	if !info.IsDir() {
		return localRepositoryTarget{}, fmt.Errorf("%s is not a directory", absolute)
	}

	root, identity, err := resolveGitRepository(ctx, absolute)
	if err != nil {
		return localRepositoryTarget{}, err
	}
	return localRepositoryTarget{Path: root, Identity: identity}, nil
}

// resolveGitRepository returns the repository root and its head revision.
//
// Both come from Git rather than from the path the user typed. Somebody who
// runs the command three directories down means the repository, and a head
// revision the coordinator invented would not identify anything.
func resolveGitRepository(ctx context.Context, directory string) (string, string, error) {
	root, err := gitOutput(ctx, directory, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", "", fmt.Errorf(
			"%s is not inside a Git repository; codeflux binds every change to a base "+
				"revision, so it needs one", directory)
	}
	absoluteRoot, err := filepath.Abs(filepath.FromSlash(root))
	if err != nil {
		return "", "", fmt.Errorf("resolve repository root %q: %w", root, err)
	}
	identity, err := gitOutput(ctx, absoluteRoot, "rev-parse", "HEAD")
	if err != nil {
		// A repository with no commit has nothing to bind a change to. Saying
		// so here is better than recording it and failing at the first task.
		return "", "", fmt.Errorf(
			"%s has no commits yet; codeflux binds every change to a base revision, "+
				"so make one commit first", absoluteRoot)
	}
	return absoluteRoot, identity, nil
}

// gitOutput runs one read-only Git command.
func gitOutput(ctx context.Context, directory string, arguments ...string) (string, error) {
	command := exec.CommandContext(ctx, "git", arguments...)
	command.Dir = directory
	output, err := command.Output()
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(output))
	if value == "" {
		return "", errors.New("git returned nothing")
	}
	return value, nil
}
