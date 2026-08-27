package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/discovery"
	"codeflux.dev/codeflux/internal/pipeline"
)

// PIPE-034 (stage 56, reproducible-build). checkReproducibleBuild proves
// that building the discovered module's own inputs twice produces
// byte-identical artifacts, with the toolchain identity that produced them
// recorded rather than assumed.
//
// A Go build is not reproducible by default merely because nothing changed
// between two invocations: the compiler bakes the build directory's absolute
// path into the binary unless told not to (-trimpath), `go build` stamps VCS
// revision and dirty-state metadata into the binary unless told not to
// (-buildvcs=false), and hand-written ldflags routinely carry a build
// timestamp or commit hash that changes on every invocation. Building twice
// in the same directory, in the same second, with none of these controlled,
// proves only that nothing happened to change between two calls a moment
// apart -- it says nothing about whether the artifact would still match a
// build run from a different directory, which is the case that actually
// exercises -trimpath. This check is deliberately built to fail that easy
// version of the test: the two builds run from two isolated temporary
// directories with distinct absolute paths, so a control that were merely
// declared and not actually effective would be caught.
//
// The claim is scoped to this repository's own platform. Codeflux runs on
// Windows ARM64, and cross-platform reproducibility -- the same source
// producing the same bytes on a second GOOS/GOARCH -- is not attempted or
// claimed here; both controlled builds pin GOOS/GOARCH to the host's own.
//
// checkReproducibleBuild is real and directly tested by this file's own
// test. What is Unestablished, per its Checks entry, is the call site: it
// is not yet invoked from AgentExecution.Run (agent_execution.go), which is
// reserved for the single wiring packet.

// reproducibleBuildOutputDirName is the fixed subdirectory each isolated
// build copy writes its own executables into, so buildReproducibleArtifacts
// always knows where to look regardless of what packages a module happens
// to declare.
const reproducibleBuildOutputDirName = "reproducible-build-out"

// noMainPackagesRefusal is the toolchain's own message for a build pattern
// that reaches no main package. It is matched as a substring rather than by
// exit code because the exit code is the same one a genuine compile error
// carries, and the two must not be confused: one says this module has
// nothing executable to compare, the other says the module is broken.
const noMainPackagesRefusal = "no main packages to build"

// maximumReproducibleBuildArtifacts bounds how many produced executables one
// run compares, the same defensive cap this package applies to any
// input-sized loop (AGENTS.md: "avoid unbounded ... loops").
const maximumReproducibleBuildArtifacts = 32

// reproducibleBuildRunner executes one `go` subcommand for the
// reproducible-build check and returns its combined output.
//
// It exists so a test can substitute a `go env GOVERSION` answer that
// differs between two calls -- proving the recorded toolchain identity
// actually tracks whatever the toolchain reports, rather than a value
// pinned into this file's own source -- without depending on two real Go
// installations being present on the machine running the test, and so a
// test can substitute a canned `go list`/`go build` answer without spending
// the wall-clock time of a real compiler invocation for every case that is
// only exercising this file's own decision logic.
type reproducibleBuildRunner func(
	ctx context.Context, dir string, env []string, arguments ...string,
) (output string, err error)

// directReproducibleBuildRunner is the production runner: a real `go`
// subprocess, matching the direct exec.CommandContext pattern
// checkPlatformMatrix and checkRepetition already use for the same reason --
// this check only ever runs the trusted `go` tool itself (build, list, env),
// never a produced program's own binary, so it does not need the mediated
// permission boundary PIPE-131 built for stages that do run untrusted
// produced code.
func directReproducibleBuildRunner(
	ctx context.Context, dir string, env []string, arguments ...string,
) (string, error) {
	command := exec.CommandContext(ctx, "go", arguments...)
	command.Dir = dir
	command.Env = env
	output, err := command.CombinedOutput()
	return string(output), err
}

// reproducibleBuildToolchain is the toolchain identity a controlled build
// ran under.
type reproducibleBuildToolchain struct {
	// GoVersion is exactly what `go env GOVERSION` reported for this build
	// (for example "go1.26.5").
	GoVersion string
	// ToolchainSHA256 is derived from GoVersion on every call. It is never a
	// constant: a wave-1 packet found computeStageEvaluationBinding's own
	// ToolchainSHA256 (agent_stage_correction.go) hardcoded to a fixed
	// string that could never invalidate anything, and fixed it to derive
	// from runtime.Version(). This field is the same fix applied here from
	// the start, and TestPIPE034_RecordedToolchainIdentityChangesWithTheToolchain
	// proves it actually moves when the reported version does, rather than
	// merely asserting that it should.
	ToolchainSHA256 string
}

// reproducibleBuildToolchainIdentity asks the runner what Go version a
// build in dir, under env, would run under, and records its identity.
func reproducibleBuildToolchainIdentity(
	ctx context.Context, run reproducibleBuildRunner, dir string, env []string,
) (reproducibleBuildToolchain, error) {
	output, err := run(ctx, dir, env, "env", "GOVERSION")
	if err != nil {
		return reproducibleBuildToolchain{}, fmt.Errorf(
			"%w: %s", err, strings.TrimSpace(output))
	}
	version := strings.TrimSpace(output)
	if version == "" {
		return reproducibleBuildToolchain{}, errors.New(
			"`go env GOVERSION` reported an empty toolchain version")
	}
	return reproducibleBuildToolchain{
		GoVersion:       version,
		ToolchainSHA256: correctionSHA(version),
	}, nil
}

// checkReproducibleBuild is the production entry point.
func checkReproducibleBuild(ctx context.Context, worktree string) stageOutcome {
	return checkReproducibleBuildWithRunner(ctx, worktree, directReproducibleBuildRunner)
}

// Interface (PIPE-163l).
//
// Population: the main-package executables the discovered module's own build
// produces, hashed from two isolated copies at two distinct absolute paths.
// Upstream facts: discovery.DiscoverGoCommands for the module and its build
// tags, go list for whether any reached package uses cgo, and go env for the
// toolchain identity, all asked of the toolchain rather than reimplemented.
// Outputs: held (every artifact hashed identically), broke (a mismatch, named
// with both prefixes, or any step that could not run), or one of three skips.
// Evidence: artifacts, artifact_sha256, both build roots, the controls list,
// toolchain, toolchain_sha256 (one spelling on every path since the
// PIPE-164e closeout), platform_scope naming only the platform -- and,
// from the PIPE-164e
// envelope, artifacts_examined with established_by, artifacts_derivation on
// the vacuous library-only skip, and claims_measured / claims_unmeasured
// carrying the single-platform scope as data rather than as the
// platform_scope sentence alone.
//
// THREE SKIPS, TWO AUTHORITIES. No module beneath the worktree, and a module
// that built cleanly and emitted no executable, are both populations this run
// mechanically established empty, and both carry the typed authority the
// evidence bundle accepts -- stage 56 is a hard gate, so a bare prose skip
// failed a library-only program's run closed. The cgo skip deliberately does
// not: declining to claim reproducibility for a build whose C toolchain this
// check does not control is a judgement about applicability, not an empty
// population, and giving it empty-population authority would be exactly the
// false authority this campaign is closing.
//
// THE CLAIM IS SCOPED TO ONE PLATFORM. platform_scope names which platform;
// claims_unmeasured says a second one is unmeasured. Two keys, two facts,
// neither repeating the other: both builds pin GOOS/GOARCH to the host's
// own, so nothing here is evidence about any other.
func checkReproducibleBuildWithRunner(
	ctx context.Context, worktree string, run reproducibleBuildRunner,
) stageOutcome {
	discovered, discoverErr := discovery.DiscoverGoCommands(worktree)
	if discoverErr != nil {
		return broke("could not discover the module's build invocation: "+
			discoverErr.Error(), map[string]any{"discover_error": discoverErr.Error()})
	}
	if !discovered.Found {
		// PIPE-163i: typed, because stage 56 is a hard gate (it is not in
		// advisoryStages) and hardGateUnavailable fails a bundle closed on a
		// bare prose skip. A tree the discovery walk examined and found no
		// module in is exactly the shape mechanicallyEmptyPopulationSkip
		// accepts -- an emptiness a reader can re-establish by re-running the
		// same scan -- so a module-free tree stopped failing the run closed
		// for having nothing to build.
		return skippedEnvelope(
			"no Go module was found beneath the worktree root, so there is "+
				"no build artifact to prove reproducible: "+discovered.FallbackReason,
			pipeline.StageEvidence{
				Skip: &pipeline.StageSkip{
					Authority:     pipeline.SkipAuthorityEmptyPopulation,
					Population:    "Go modules beneath the worktree root",
					EstablishedBy: "discovery.DiscoverGoCommands' walk of the worktree",
				},
				Extra: map[string]any{"fallback_reason": discovered.FallbackReason},
			})
	}
	moduleDir, dirErr := discovered.Build.Dir(worktree)
	if dirErr != nil {
		return broke("the discovered module directory was refused: "+dirErr.Error(),
			map[string]any{"refusal": dirErr.Error()})
	}

	var tagsArguments []string
	if len(discovered.Tags) > 0 {
		tagsArguments = []string{"-tags", strings.Join(discovered.Tags, ",")}
	}

	// GOOS/GOARCH are pinned to the host's own rather than left to whatever
	// the ambient environment happens to carry, because "same inputs, same
	// platform" is this stage's whole claim (PIPE-034 is explicit that
	// cross-platform reproducibility is out of scope on this repository's
	// Windows ARM64 host) and an unpinned GOOS/GOARCH is exactly the kind
	// of uncontrolled input that would make two builds differ for a reason
	// that has nothing to do with reproducibility.
	env := append(os.Environ(),
		"GOOS="+runtime.GOOS,
		"GOARCH="+runtime.GOARCH,
	)

	usesCgo, cgoErr := reproducibleBuildUsesCgo(ctx, run, moduleDir, env, tagsArguments)
	if cgoErr != nil {
		return broke("could not determine whether the module uses cgo: "+cgoErr.Error(),
			map[string]any{"cgo_scan_error": cgoErr.Error()})
	}
	if usesCgo {
		return skippedWith(
			"this module imports \"C\": a cgo build links a host C "+
				"toolchain whose own absolute-path- and ABI-dependent "+
				"output this check does not control, so a same-platform "+
				"reproducibility claim would not be honest here; the check "+
				"declines rather than passing or failing on a fact it "+
				"cannot establish",
			map[string]any{"reason": "cgo"})
	}

	toolchain, toolchainErr := reproducibleBuildToolchainIdentity(ctx, run, moduleDir, env)
	if toolchainErr != nil {
		return broke(
			"could not determine the toolchain identity this build would "+
				"record: "+toolchainErr.Error(),
			map[string]any{"toolchain_error": toolchainErr.Error()})
	}

	firstRoot, firstCleanup, firstCopyErr := isolatedModuleCopy(moduleDir, "codeflux-reproducible-build-a-")
	if firstCopyErr != nil {
		return broke("could not create an isolated build copy: "+firstCopyErr.Error(), nil)
	}
	defer firstCleanup()
	secondRoot, secondCleanup, secondCopyErr := isolatedModuleCopy(moduleDir, "codeflux-reproducible-build-b-")
	if secondCopyErr != nil {
		return broke("could not create a second isolated build copy: "+secondCopyErr.Error(), nil)
	}
	defer secondCleanup()

	// The two copies must not share an absolute path, or -trimpath's own
	// job -- removing the build directory from the recorded bytes -- would
	// never be exercised: two builds of the very same directory prove
	// nothing about whether the flag actually works, only that nothing
	// changed between two calls a moment apart.
	if firstRoot == secondRoot {
		return broke(
			"the two isolated build copies resolved to the same path; the "+
				"reproducibility comparison requires two distinct absolute "+
				"paths", nil)
	}

	firstArtifacts, firstBuildErr := reproducibleBuildArtifacts(ctx, run, firstRoot, env, tagsArguments)
	if firstBuildErr != nil {
		return broke("the first controlled build failed: "+firstBuildErr.Error(), nil)
	}
	secondArtifacts, secondBuildErr := reproducibleBuildArtifacts(ctx, run, secondRoot, env, tagsArguments)
	if secondBuildErr != nil {
		return broke("the second controlled build failed: "+secondBuildErr.Error(), nil)
	}

	if len(firstArtifacts) == 0 {
		// PIPE-163i: typed for the same reason the no-module skip above is.
		// This is the stronger of the two emptiness claims -- the module was
		// not merely scanned, it was BUILT, with no error, and produced no
		// executable -- and a library-only program was failing the run closed
		// for it.
		return skippedEnvelope(
			"the module built with no error but produced no main-package "+
				"executable to compare (a library-only module, from this "+
				"module directory); there is nothing this check can hash",
			pipeline.StageEvidence{
				Skip: &pipeline.StageSkip{
					Authority:  pipeline.SkipAuthorityEmptyPopulation,
					Population: "main-package executables the module's own build produces",
					EstablishedBy: "a controlled go build of the discovered module, " +
						"which succeeded and emitted none",
				},
				Population: &pipeline.StagePopulation{
					Subject: "artifacts", Examined: 0,
					Derivation: pipeline.EmptyCaseOnly(
						"a library-only module: the build succeeded and produced " +
							"no executable, so the hash comparison held vacuously"),
				},
				Extra: map[string]any{
					"toolchain": toolchain.GoVersion,
					// PIPE-164e closeout: this path wrote toolchain_sha and the
					// verdict path wrote toolchain_sha256 for the identical value.
					// One digest, one spelling, and the longer one wins because it
					// says which digest.
					"toolchain_sha256": toolchain.ToolchainSHA256,
				},
			})
	}

	names := make([]string, 0, len(firstArtifacts))
	for name := range firstArtifacts {
		names = append(names, name)
	}
	sort.Strings(names)

	var mismatched []string
	for _, name := range names {
		firstHash := firstArtifacts[name]
		secondHash, present := secondArtifacts[name]
		switch {
		case !present:
			mismatched = append(mismatched, name+" (missing from the second build)")
		case firstHash != secondHash:
			mismatched = append(mismatched, fmt.Sprintf(
				"%s (%s != %s)", name, firstHash[:12], secondHash[:12]))
		}
	}
	for name := range secondArtifacts {
		if _, present := firstArtifacts[name]; !present {
			mismatched = append(mismatched, name+" (missing from the first build)")
		}
	}
	sort.Strings(mismatched)

	envelope := pipeline.StageEvidence{
		Population: &pipeline.StagePopulation{
			Subject: "artifacts", Examined: len(names),
			Derivation: pipeline.DerivationDerived,
			EstablishedBy: "two controlled builds of the discovered module from " +
				"two distinct absolute paths",
		},
		// PIPE-164e: platform_scope was a sentence a reader had to find and
		// believe. As a named unmeasured claim it is the same fact, joinable
		// with every other stage's disclosure.
		Claims: &pipeline.StageClaims{
			Measured: []string{fmt.Sprintf(
				"byte-identical rebuild of %d artifact(s) on %s/%s under %s",
				len(names), runtime.GOOS, runtime.GOARCH, toolchain.GoVersion)},
			Unmeasured: []string{
				"cross-platform reproducibility: both builds pin GOOS/GOARCH to " +
					"this host's own, so nothing here is evidence about a second " +
					"one",
			},
		},
		Extra: map[string]any{
			"artifacts":         names,
			"artifact_sha256":   firstArtifacts,
			"first_build_root":  firstRoot,
			"second_build_root": secondRoot,
			"controls": []string{
				"-trimpath", "-buildvcs=false", "-ldflags=-s -w",
				"GOOS=" + runtime.GOOS, "GOARCH=" + runtime.GOARCH,
				"two distinct absolute build directories",
			},
			"toolchain":        toolchain.GoVersion,
			"toolchain_sha256": toolchain.ToolchainSHA256,
			// The platform this comparison ran on. The "and nothing is claimed
			// about a second one" half of this sentence moved to
			// claims_unmeasured in the PIPE-164e migration; leaving it here too
			// left one disclosure in two places, which is how the two drift.
			// The key stays: it names the platform identity, which no other key
			// carries and audit030 reads to pick a binary suffix.
			"platform_scope": runtime.GOOS + "/" + runtime.GOARCH,
		},
	}
	if len(mismatched) > 0 {
		envelope.Extra["mismatched"] = mismatched
		return brokeEnvelope(fmt.Sprintf(
			"%d of %d artifact(s) built twice from byte-identical input, "+
				"under %s, did not hash identically across two builds from "+
				"distinct absolute paths: %s",
			len(mismatched), len(names), toolchain.GoVersion,
			strings.Join(mismatched, "; ")), envelope)
	}
	return heldEnvelope(fmt.Sprintf(
		"%d artifact(s) built twice from byte-identical input, from two "+
			"distinct absolute paths, under %s, hashed identically",
		len(names), toolchain.GoVersion), envelope)
}

// reproducibleBuildUsesCgo reports whether any package the module's own
// `./...` pattern reaches declares a cgo file, asked of the toolchain
// itself (`go list`) rather than reimplemented by scanning source, so it
// agrees with whatever `go build` itself would actually do under env.
func reproducibleBuildUsesCgo(
	ctx context.Context, run reproducibleBuildRunner, dir string, env []string, tagsArguments []string,
) (bool, error) {
	arguments := []string{"list", "-f", `{{if .CgoFiles}}{{.ImportPath}} {{end}}`}
	arguments = append(arguments, tagsArguments...)
	arguments = append(arguments, "./...")
	output, err := run(ctx, dir, env, arguments...)
	if err != nil {
		return false, fmt.Errorf("%w: %s", err, strings.TrimSpace(output))
	}
	return strings.TrimSpace(output) != "", nil
}

// reproducibleBuildArtifacts builds every main package the module's
// `./...` pattern reaches into root's own fixed output directory, under
// -trimpath, -buildvcs=false, and fixed ldflags, and returns each produced
// executable's SHA-256 hash keyed by its path relative to that directory.
//
// `go build -o <dir>/ ./...` is used rather than resolving individual main
// packages with `go list` first: passing a directory (trailing separator)
// as -o writes every resulting main-package executable into it and
// silently discards the object for every non-main package the pattern also
// reaches, which is exactly "build everything the module declares, keep
// only what is executable" without a second round trip through the
// toolchain to enumerate main packages by hand.
//
// PIPE-163i: with ONE exception the original form of this comment missed.
// When the pattern reaches no main package at all, the toolchain does not
// write nothing and succeed -- it refuses outright with "no main packages to
// build" and a nonzero exit. Reading that refusal as a build failure made
// checkReproducibleBuildWithRunner report a library-only module BROKE on a
// hard gate ("the first controlled build failed: exit status 1"), and left
// its own honest library-only skip, a few lines further down, unreachable.
// The refusal is the toolchain answering the applicability question, not
// failing the build, so it is returned as an empty artifact set.
func reproducibleBuildArtifacts(
	ctx context.Context, run reproducibleBuildRunner, root string, env []string, tagsArguments []string,
) (map[string]string, error) {
	outputDir := filepath.Join(root, reproducibleBuildOutputDirName)
	if err := os.MkdirAll(outputDir, 0o700); err != nil {
		return nil, err
	}
	arguments := []string{
		"build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w",
	}
	arguments = append(arguments, tagsArguments...)
	arguments = append(arguments, "-o", outputDir+string(filepath.Separator), "./...")
	output, err := run(ctx, root, env, arguments...)
	if err != nil {
		if strings.Contains(output, noMainPackagesRefusal) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("%w: %s", err, strings.TrimSpace(output))
	}

	artifacts := make(map[string]string)
	walkErr := filepath.WalkDir(outputDir, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		if len(artifacts) >= maximumReproducibleBuildArtifacts {
			return fmt.Errorf(
				"more than %d produced executables; refusing to compare an unbounded set",
				maximumReproducibleBuildArtifacts)
		}
		relative, relErr := filepath.Rel(outputDir, path)
		if relErr != nil {
			return relErr
		}
		hash, hashErr := reproducibleBuildHashFile(path)
		if hashErr != nil {
			return hashErr
		}
		artifacts[filepath.ToSlash(relative)] = hash
		return nil
	})
	if walkErr != nil {
		return nil, walkErr
	}
	return artifacts, nil
}

func reproducibleBuildHashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hasher := sha256.New()
	if _, err := io.Copy(hasher, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hasher.Sum(nil)), nil
}

// isolatedModuleCopy copies moduleDir into a fresh temporary directory
// outside the worktree and outside moduleDir itself, so a build run there
// starts from an absolute path no other build of the same source has ever
// used. The returned root is canonicalized through EvalSymlinks so two
// copies compare unequal only for a genuine difference, never for two
// spellings (a short/long Windows path form, a symlinked temp root) of the
// same directory.
func isolatedModuleCopy(moduleDir, prefix string) (root string, cleanup func(), err error) {
	created, err := os.MkdirTemp("", prefix)
	if err != nil {
		return "", nil, err
	}
	cleanup = func() { _ = os.RemoveAll(created) }
	if copyErr := copyReproducibleBuildTree(moduleDir, created); copyErr != nil {
		cleanup()
		return "", nil, copyErr
	}
	resolved, evalErr := filepath.EvalSymlinks(created)
	if evalErr != nil {
		cleanup()
		return "", nil, evalErr
	}
	return resolved, cleanup, nil
}

// reproducibleBuildExcludedDirs names directories copyReproducibleBuildTree
// never descends into: version control metadata is irrelevant to a build
// run with -buildvcs=false, and a repository-local disposable-output
// directory has no business inside a module a build is about to compile.
var reproducibleBuildExcludedDirs = map[string]bool{
	".git":         true,
	".artifacts":   true,
	"node_modules": true,
}

// copyReproducibleBuildTree copies every regular file beneath source into
// the same relative path beneath destination. Symlinks are not followed:
// a worktree this check builds from is not expected to contain one, and
// silently dereferencing one could copy content from outside source.
func copyReproducibleBuildTree(source, destination string) error {
	return filepath.WalkDir(source, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		relative, relErr := filepath.Rel(source, path)
		if relErr != nil {
			return relErr
		}
		if relative == "." {
			return nil
		}
		if entry.IsDir() {
			if reproducibleBuildExcludedDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(destination, relative), 0o700)
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return nil
		}
		return copyReproducibleBuildFile(path, filepath.Join(destination, relative))
	})
}

func copyReproducibleBuildFile(source, destination string) error {
	if err := os.MkdirAll(filepath.Dir(destination), 0o700); err != nil {
		return err
	}
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()
	output, err := os.OpenFile(destination, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer output.Close()
	_, copyErr := io.Copy(output, input)
	return copyErr
}
