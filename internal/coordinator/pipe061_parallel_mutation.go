// Package coordinator: PIPE-061 runs mutation scoring's sampled candidates
// concurrently, each against its own isolated worktree copy, instead of the
// serial mutate-build-test-restore loop checkMutations (agent_stage_mutation.go)
// runs in place. Mutation is, by plan.md's own §33 accounting and this
// ticket's text, the single largest cost in a run -- up to twelve whole-suite
// executions, one per sampled candidate -- and the only check PIPE-058/059
// deliberately keep exclusive-mutating, because it is the one check that
// writes a produced source file in place. That exclusivity is exactly why it
// cannot share the worktree with anything else while it runs, including
// itself: two mutants applied to the SAME directory at the SAME time would
// each build and test a program neither of them actually describes.
//
// Isolation is real, not simulated: each candidate gets its own `git
// worktree add` checkout of a private snapshot commit (see
// snapshotMutationWorktree below), evaluated, and torn down. This mirrors
// the exact GIT_INDEX_FILE-isolated-commit technique
// internal/gitwork/checkpoint_snapshot.go's preserveCheckpointCommit already
// uses to preserve a dirty worktree's exact current state without touching
// it -- gitwork.ExecRunner (the same exported command runner gitwork.Service
// itself is built on) is reused directly for it. AGENTS.md's ban on `git
// worktree add` is stated for AGENT work in THIS repository's own tree; it
// does not apply to the product's own per-task worktree machinery, and this
// is that machinery's own technique applied to a second, narrower case
// gitwork.Service does not cover: an ephemeral, untracked, non-durable copy
// scoped to one mutation evaluation, never bound to a domain.TaskID, never
// written to storage.WorktreeBinding, and gone before this function returns.
// Service.CreateTaskWorktree was deliberately not reused directly for this:
// it checks out a specific commit assuming a clean starting point and
// persists a durable binding through storage.Repositories, neither of which
// checkMutations has (it is handed only a worktree path and an attribution,
// not a domain.TaskID or a *storage.Repositories) and neither of which an
// ephemeral mutation copy should want -- a DB row for something that is
// deleted moments later is bookkeeping with no reader.
//
// Fan-out is bounded, matching AGENTS.md's ban on unbounded goroutines and
// queues: mutationParallelism, gated through
// internal/providers.AdmissionController (this repository's own house
// pattern for a bounded concurrency gate, already used for provider request
// admission), caps how many isolated copies exist at once.
package coordinator

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/gitwork"
	"codeflux.dev/codeflux/internal/providers"
)

// mutationParallelism is the configured ceiling on how many isolated mutant
// worktree copies checkMutationsParallel evaluates concurrently.
//
// It is a package-level variable rather than a new internal/pipeline.Settings
// field: internal/pipeline/settings.go is under active concurrent edit by
// another lane in this wave (this repository's "Everyone Works in dev,
// Nobody Clobbers" rule), and adding a field to a struct another session is
// mid-editing risks exactly the collision that rule exists to prevent.
// Wiring this into the durable per-project settings (so a project can raise
// or lower it) is the natural next step once that file is not mid-edit; it
// is reported here as the deliberately deferred step rather than risked. In
// the meantime this is still a named, documented, sanely-defaulted setting a
// test or a future caller can override -- never a bare literal inlined at
// the call site.
var mutationParallelism = defaultMutationParallelism()

// defaultMutationParallelism floors at 1 (never zero, which would deadlock
// providers.NewAdmissionController) and caps at 4: each unit of parallelism
// here is a full `go build` + `go test ./...` process tree, not a
// lightweight goroutine, and this machine already runs this coordinator
// process itself alongside many concurrent sibling sessions -- unbounded
// parallelism here would trade mutation's serial cost for thrashing the
// same shared host instead.
func defaultMutationParallelism() int {
	if cpus := runtime.NumCPU(); cpus > 0 && cpus < 4 {
		return cpus
	}
	return 4
}

// mutationWorktreeSnapshot is one immutable Git commit -- reachable only
// through its own private ref -- holding the EXACT current content of a
// worktree, tracked and untracked alike, at the moment it was taken. Every
// isolated mutation copy is checked out from this single commit, so every
// candidate mutates a byte-for-byte-identical starting point regardless of
// how many run concurrently.
type mutationWorktreeSnapshot struct {
	worktree string
	commit   string
	ref      string
}

// snapshotMutationWorktree captures worktree's current state into an
// immutable commit through an isolated Git index (GIT_INDEX_FILE), the same
// technique internal/gitwork/checkpoint_snapshot.go's preserveCheckpointCommit
// uses: it never touches the real index, never moves HEAD, and never stages
// anything in the working directory a concurrent reader of this worktree
// could observe. The resulting commit is exactly what `git worktree add`
// needs to create an independent, isolated copy elsewhere.
func snapshotMutationWorktree(
	ctx context.Context, worktree string,
) (mutationWorktreeSnapshot, error) {
	runner := gitwork.ExecRunner{}
	headResult, err := runner.Run(ctx, worktree, "git", "rev-parse", "--verify", "HEAD")
	if err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("resolve worktree HEAD: %w", err)
	}
	head := strings.TrimSpace(string(headResult.Stdout))
	if err := validateMutationObjectID(head); err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("resolved worktree HEAD: %w", err)
	}

	temporary, err := os.CreateTemp(worktree, ".codeflux-mutation-index-*")
	if err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("create isolated mutation index: %w", err)
	}
	indexPath := temporary.Name()
	if closeErr := temporary.Close(); closeErr != nil {
		_ = os.Remove(indexPath)
		return mutationWorktreeSnapshot{}, fmt.Errorf("close isolated mutation index: %w", closeErr)
	}
	if removeErr := os.Remove(indexPath); removeErr != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("prepare isolated mutation index: %w", removeErr)
	}
	defer os.Remove(indexPath)

	environment := map[string]string{
		"GIT_INDEX_FILE":      indexPath,
		"GIT_AUTHOR_NAME":     "Codeflux Mutation",
		"GIT_AUTHOR_EMAIL":    "mutation@codeflux.invalid",
		"GIT_AUTHOR_DATE":     "2000-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME":  "Codeflux Mutation",
		"GIT_COMMITTER_EMAIL": "mutation@codeflux.invalid",
		"GIT_COMMITTER_DATE":  "2000-01-01T00:00:00Z",
	}
	if _, err := runner.RunEnvironment(
		ctx, worktree, "git", environment, "read-tree", head,
	); err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("seed isolated mutation index: %w", err)
	}
	if _, err := runner.RunEnvironment(
		ctx, worktree, "git", environment, "add", "-A", "--", ".",
	); err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("stage isolated mutation state: %w", err)
	}
	treeResult, err := runner.RunEnvironment(
		ctx, worktree, "git", environment, "write-tree")
	if err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("write mutation snapshot tree: %w", err)
	}
	tree := strings.TrimSpace(string(treeResult.Stdout))
	commitResult, err := runner.RunEnvironment(
		ctx, worktree, "git", environment,
		"commit-tree", tree, "-p", head, "-m", "Codeflux mutation snapshot")
	if err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("write mutation snapshot commit: %w", err)
	}
	commit := strings.TrimSpace(string(commitResult.Stdout))
	if err := validateMutationObjectID(commit); err != nil {
		return mutationWorktreeSnapshot{}, err
	}

	reference := "refs/codeflux/mutation-snapshots/" + commit
	if _, err := runner.Run(
		ctx, worktree, "git", "update-ref", reference, commit,
	); err != nil {
		return mutationWorktreeSnapshot{}, fmt.Errorf("pin mutation snapshot ref: %w", err)
	}
	return mutationWorktreeSnapshot{worktree: worktree, commit: commit, ref: reference}, nil
}

// release removes the private snapshot ref. The commit object itself is left
// for Git's own garbage collection once nothing references it -- deleting
// the ref is what makes that true, matching
// RemoveCheckpointWorktreePreservation's own "delete only the ref, not the
// object" posture.
func (snapshot mutationWorktreeSnapshot) release(ctx context.Context) {
	if snapshot.ref == "" {
		return
	}
	runner := gitwork.ExecRunner{}
	_, _ = runner.Run(ctx, snapshot.worktree, "git", "update-ref", "-d",
		snapshot.ref, snapshot.commit)
}

// mutationHooksDisabledDir is a directory `core.hooksPath` points isolated
// mutation copies at, matching gitwork.Service's own disabledHooksPath: an
// existing, empty directory with no hook scripts in it, so a repository
// hook cannot run arbitrary code as a side effect of creating a throwaway
// evaluation copy.
func mutationHooksDisabledDir() (string, error) {
	directory := filepath.Join(os.TempDir(), ".codeflux-mutation-hooks-disabled")
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return "", fmt.Errorf("prepare disabled mutation hooks directory: %w", err)
	}
	return directory, nil
}

// mutationIsolatedCopy is one throwaway `git worktree add` checkout of a
// mutationWorktreeSnapshot, alive only for the duration of evaluating one
// mutation candidate.
type mutationIsolatedCopy struct {
	path   string
	branch string
}

// createMutationIsolatedCopy checks out snapshot's commit into a fresh
// sibling directory on its own throwaway branch -- an independent working
// directory a candidate can mutate, build and test without any other
// candidate, or the original worktree, ever observing the change.
func createMutationIsolatedCopy(
	ctx context.Context, snapshot mutationWorktreeSnapshot,
) (mutationIsolatedCopy, error) {
	runner := gitwork.ExecRunner{}
	suffix, err := randomMutationSuffix()
	if err != nil {
		return mutationIsolatedCopy{}, err
	}
	branch := "codeflux/mutation/" + suffix
	path := filepath.Join(filepath.Dir(snapshot.worktree),
		filepath.Base(snapshot.worktree)+"-mutation-"+suffix)
	if _, statErr := os.Stat(path); statErr == nil {
		return mutationIsolatedCopy{}, fmt.Errorf(
			"isolated mutation copy path already exists: %s", path)
	}
	hooksDir, err := mutationHooksDisabledDir()
	if err != nil {
		return mutationIsolatedCopy{}, err
	}
	if _, err := runner.Run(ctx, snapshot.worktree, "git",
		"-c", "core.hooksPath="+hooksDir,
		// Matches gitwork.Service.createWorktree: Windows refuses paths past
		// 260 characters through the ANSI API, and an isolated mutation copy
		// path is at least as deep as the original worktree plus a suffix.
		"-c", "core.longpaths=true",
		// Correctness-critical, not cosmetic: discoverASTMutationCandidates
		// computed every candidate's byte Offset against the ORIGINAL
		// worktree's file exactly as os.ReadFile returns it. A machine with
		// core.autocrlf=true (common on Windows -- this host has it set)
		// rewrites LF to CRLF on an ordinary `git checkout`/`worktree add`,
		// shifting every offset after the file's first line and making
		// mutateAtOffset refuse every candidate as "offset no longer holds
		// the expected token". Checking the isolated copy out with autocrlf
		// disabled keeps its bytes identical to the snapshot blob -- and
		// therefore to the original worktree's own file -- which is what
		// the pre-computed offsets are valid against.
		"-c", "core.autocrlf=false",
		"worktree", "add", "-b", branch, path, snapshot.commit,
	); err != nil {
		return mutationIsolatedCopy{}, fmt.Errorf("create isolated mutation copy: %w", err)
	}
	return mutationIsolatedCopy{path: path, branch: branch}, nil
}

// release removes the isolated copy's worktree and its throwaway branch.
// Best-effort: a cleanup failure must not be allowed to fail the mutation
// evaluation whose result was already computed and is worth keeping.
func (copyInfo mutationIsolatedCopy) release(ctx context.Context, primaryWorktree string) {
	if copyInfo.path == "" {
		return
	}
	runner := gitwork.ExecRunner{}
	_, _ = runner.Run(ctx, primaryWorktree, "git", "worktree", "remove", "--force", copyInfo.path)
	_, _ = runner.Run(ctx, primaryWorktree, "git", "branch", "-D", copyInfo.branch)
}

func randomMutationSuffix() (string, error) {
	buffer := make([]byte, 8)
	if _, err := rand.Read(buffer); err != nil {
		return "", fmt.Errorf("read mutation copy entropy: %w", err)
	}
	return hex.EncodeToString(buffer), nil
}

// validateMutationObjectID requires a well-formed lowercase SHA-1/SHA-256
// hex Git object ID, the same shape gitwork.validateObjectID enforces (that
// function is unexported to package gitwork, so this is a narrow local
// restatement of the identical check) -- refusing to trust `git`'s stdout as
// an object identity without first confirming it looks like one.
func validateMutationObjectID(value string) error {
	if len(value) != 40 && len(value) != 64 {
		return errors.New("git object ID must contain 40 or 64 lowercase hexadecimal characters")
	}
	for _, character := range value {
		if (character < '0' || character > '9') && (character < 'a' || character > 'f') {
			return errors.New("git object ID must contain 40 or 64 lowercase hexadecimal characters")
		}
	}
	return nil
}

// evaluateMutationCandidateIsolated mutates, builds and tests exactly one
// candidate inside copyPath -- an isolated worktree that belongs to this
// candidate alone. Unlike the serial evaluator (checkMutations), there is no
// restore step: copyPath is torn down in its entirety by the caller
// regardless of outcome, so there is nothing to undo.
func evaluateMutationCandidateIsolated(
	ctx context.Context,
	execution *AgentExecution,
	copyPath string,
	candidate astMutationCandidate,
	suiteBudget time.Duration,
) (result mutationCandidateOutcome) {
	result.candidate = candidate
	path := filepath.Join(copyPath, candidate.File)
	_, mutated, mutateErr := mutateAtOffset(path, candidate)
	if mutateErr != nil {
		// Could not apply -- matches the serial evaluator's own handling:
		// neither applied nor caught, simply not evaluated.
		return result
	}
	if writeErr := os.WriteFile(path, mutated, 0o600); writeErr != nil {
		return result
	}
	// PIPE-127's rule, unchanged by isolation: a mutant that does not
	// compile is discarded before the suite ever runs.
	if !execution.worktreeBuilds(ctx, copyPath) {
		result.discardedUncompilable = true
		return result
	}
	result.applied = true
	if execution.suiteRejectsWithin(ctx, copyPath, suiteBudget) {
		result.caught = true
		return result
	}
	result.survivorSite = fmt.Sprintf("%s:%d", candidate.File, candidate.Line)
	result.survivorDetail = fmt.Sprintf(
		"%s:%d in %s: %s; original `%s`; mutant `%s`",
		candidate.File, candidate.Line, candidate.Function, candidate.Why,
		candidate.Original, candidate.Mutated)
	return result
}

// mutationCandidateOutcome is one isolated candidate's evaluated result,
// collected by index so a fan-out result slice can be written into
// concurrently without a shared mutex around every write (PIPE-062's shape:
// per-unit work fans out into a pre-sized, index-owned slot).
type mutationCandidateOutcome struct {
	candidate             astMutationCandidate
	applied               bool
	caught                bool
	discardedUncompilable bool
	survivorSite          string
	survivorDetail        string
	infrastructureErr     error
}

// checkMutationsParallel is checkMutations (agent_stage_mutation.go)
// evaluated on isolated worktree copies IN PARALLEL (PIPE-061) rather than
// serially in place. It shares prepareMutationSample and
// aggregateMutationOutcome with the serial evaluator, so the discovery,
// filtering, sampling and threshold logic -- and therefore the score two
// equivalent runs would report -- are identical by construction, not by
// coincidence.
//
// Isolation is refused, not assumed: if a Git snapshot of the current
// worktree cannot be taken (worktree is not a Git repository, or a Git
// operation fails for any reason), this falls back to the serial,
// already-proven checkMutations rather than ever letting two mutants share
// the live worktree. That is PIPE-061's own correctness constraint --
// "Mutants mutate source; sharing a worktree between parallel mutants
// corrupts them all" -- applied as a refusal rather than a risk.
func (execution *AgentExecution) checkMutationsParallel(
	ctx context.Context, worktree string, attribution changeAttribution,
) stageOutcome {
	prep := execution.prepareMutationSample(ctx, worktree, attribution)
	if prep.early != nil {
		return *prep.early
	}

	snapshot, snapshotErr := snapshotMutationWorktree(ctx, worktree)
	if snapshotErr != nil {
		return execution.evaluateMutationSampleSerially(ctx, worktree, prep)
	}
	defer snapshot.release(context.Background())

	admission, admissionErr := providers.NewAdmissionController(mutationParallelism)
	if admissionErr != nil {
		return execution.evaluateMutationSampleSerially(ctx, worktree, prep)
	}

	outcomes := runMutationFanOut(ctx, prep.sample, admission,
		func(candidateCtx context.Context, candidate astMutationCandidate) mutationCandidateOutcome {
			copyInfo, copyErr := createMutationIsolatedCopy(candidateCtx, snapshot)
			if copyErr != nil {
				return mutationCandidateOutcome{candidate: candidate, infrastructureErr: copyErr}
			}
			defer copyInfo.release(context.Background(), worktree)
			return evaluateMutationCandidateIsolated(
				candidateCtx, execution, copyInfo.path, candidate, prep.suiteBudget)
		})

	return aggregateMutationOutcome(worktree, attribution, prep,
		tallyMutationOutcomes(outcomes))
}

// mutationFanOutAdmission is boundedFanOutAdmission (pipe062_bounded_fanout.go)
// restated under this file's own name for callers and tests that predate
// PIPE-062's generic primitive -- kept as an alias rather than a duplicate
// definition so the two names always describe the identical interface.
type mutationFanOutAdmission = boundedFanOutAdmission

// runMutationFanOut evaluates every one of sample's candidates concurrently,
// each through evaluate, admitted one at a time through admission.
//
// PIPE-062: this is now a thin wrapper over the generic boundedFanOut
// (pipe062_bounded_fanout.go), which checkPlatformMatrix and verifyEachUnit
// also fan out through -- one bounded-concurrency mechanism instead of one
// per call site. It survives under its own name and signature because
// pipe061_parallel_mutation_test.go already exercises PIPE-061's specific
// concurrency-ceiling, cancellation and failure-isolation proofs against it
// directly, and re-pointing those at boundedFanOut's generic name would
// prove the identical thing under a less specific one.
func runMutationFanOut(
	ctx context.Context,
	sample []astMutationCandidate,
	admission mutationFanOutAdmission,
	evaluate func(context.Context, astMutationCandidate) mutationCandidateOutcome,
) []mutationCandidateOutcome {
	return boundedFanOut(ctx, sample, admission, evaluate,
		func(candidate astMutationCandidate, acquireErr error) mutationCandidateOutcome {
			// Context cancelled (or the admission gate itself refused) before
			// a slot was available: recorded as an infrastructure gap for
			// this one candidate, never silently dropped and never scored as
			// either caught or a survivor. The candidate never starts
			// evaluating, so nothing further to cancel or clean up for it.
			return mutationCandidateOutcome{candidate: candidate, infrastructureErr: acquireErr}
		})
}

// evaluateMutationSampleSerially runs prep.sample through the exact same
// in-place serial loop checkMutations uses, for the fallback path: isolation
// could not be established, so this refuses to run mutants concurrently
// against the shared worktree and instead falls back to the one evaluation
// order already proven correct.
func (execution *AgentExecution) evaluateMutationSampleSerially(
	ctx context.Context, worktree string, prep mutationPreparation,
) stageOutcome {
	var tally mutationEvaluationTally
	for _, candidate := range prep.sample {
		tally.evaluated++
		path := filepath.Join(worktree, candidate.File)
		original, mutated, mutateErr := mutateAtOffset(path, candidate)
		if mutateErr != nil {
			continue
		}
		if writeErr := os.WriteFile(path, mutated, 0o600); writeErr != nil {
			continue
		}
		if !execution.worktreeBuilds(ctx, worktree) {
			tally.discardedUncompilable++
			if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
				return broke("a mutation could not be undone, so the worktree "+
					"may hold deliberately broken code: "+restoreErr.Error(), nil)
			}
			continue
		}
		tally.applied++
		if execution.suiteRejectsWithin(ctx, worktree, prep.suiteBudget) {
			tally.caught++
		} else {
			tally.survivorSites = append(tally.survivorSites,
				fmt.Sprintf("%s:%d", candidate.File, candidate.Line))
			tally.survivors = append(tally.survivors, fmt.Sprintf(
				"%s:%d in %s: %s; original `%s`; mutant `%s`",
				candidate.File, candidate.Line, candidate.Function, candidate.Why,
				candidate.Original, candidate.Mutated))
		}
		if restoreErr := os.WriteFile(path, original, 0o600); restoreErr != nil {
			return broke("a mutation could not be undone, so the worktree "+
				"may hold deliberately broken code: "+restoreErr.Error(), nil)
		}
	}
	return aggregateMutationOutcome(worktree, changeAttribution{}, prep, tally)
}

// tallyMutationOutcomes folds a fan-out's per-candidate outcomes into the
// same mutationEvaluationTally shape the serial evaluator builds
// incrementally, so aggregateMutationOutcome cannot tell which evaluator
// produced it.
//
// evaluated counts every outcome whose candidate was actually handed to a
// goroutine that ran to completion or reported an infrastructure error --
// mirroring the serial loop's evaluated++ at the top of each iteration.
// discardedUncompilable and infrastructure failures are counted the same
// way "PIPE-127: discarded, never scored as caught or a survivor" already
// requires for a build failure.
func tallyMutationOutcomes(outcomes []mutationCandidateOutcome) mutationEvaluationTally {
	var tally mutationEvaluationTally
	for _, outcome := range outcomes {
		tally.evaluated++
		if outcome.infrastructureErr != nil {
			continue
		}
		if outcome.discardedUncompilable {
			tally.discardedUncompilable++
			continue
		}
		if !outcome.applied {
			continue
		}
		tally.applied++
		if outcome.caught {
			tally.caught++
			continue
		}
		tally.survivorSites = append(tally.survivorSites, outcome.survivorSite)
		tally.survivors = append(tally.survivors, outcome.survivorDetail)
	}
	return tally
}
