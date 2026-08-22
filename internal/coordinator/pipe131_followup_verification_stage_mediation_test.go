package coordinator

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
)

// This file is a follow-up to PIPE-131/PIPE-132/PIPE-133: an independent
// grep audit found that several stage-dispatch call sites still ran the
// produced tree's own `go test` (and `go test -fuzz`) binaries through
// directVerificationStageRunner -- a raw exec.Command inheriting this
// process's own environment and no permission-policy check at all -- even
// though PIPE-131 built mediatedVerificationStageRunner specifically to
// contain that. Running a produced test binary executes its TestMain,
// package init, and every test function: exactly the arbitrary
// model-authored code PIPE-131's own doc comment names as untrusted.
//
// The sites converted here:
//   - agent_stage_runner.go: examineStructure's StageAtomVerification,
//     StageMoleculeVerification and StagePathCoverage cases (three
//     instrumentedSuiteShared calls in the unconditional wave).
//   - agent_stage_correction.go: evaluateStructureStage's identical three
//     cases in the structure-correction recheck path.
//   - agent_stage_checks.go: checkRepetition and checkFuzzing's own
//     zero-argument entry points (used by recheck.go's no-run-context
//     RecheckWorktree), which defaulted to directVerificationStageRunner
//     even though checkRepetitionWithRunner/checkFuzzingWithRunner were
//     already called with the mediated runner everywhere else.
//
// All six call sites share instrumentedSuiteShared's single runner
// parameter, or checkRepetitionWithRunner/checkFuzzingWithRunner's, so one
// source-level assertion plus one behavioral proof against that exact
// runner value covers every one of them.

// TestVerificationStageSites_NoLongerReferenceTheDirectRunner is the
// source-level half of the proof: directVerificationStageRunner must no
// longer be referenced anywhere in the three files whose stage-dispatch call
// sites this follow-up converts, except at its own declaration in
// agent_stage_checks.go. A regression that reintroduces an unmediated call
// at any of the six sites this fixes would be caught here even before a
// behavioral test could observe it.
func TestVerificationStageSites_NoLongerReferenceTheDirectRunner(t *testing.T) {
	assertNoDirectRunnerReference := func(path string) {
		t.Helper()
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		if count := countOccurrences(string(content), "directVerificationStageRunner"); count != 0 {
			t.Fatalf("%s still references directVerificationStageRunner %d time(s); "+
				"every verification-stage dispatch call site in this file must use "+
				"the mediated runner", path, count)
		}
	}
	assertNoDirectRunnerReference(filepath.FromSlash("agent_stage_runner.go"))
	assertNoDirectRunnerReference(filepath.FromSlash("agent_stage_correction.go"))

	// agent_stage_checks.go both declares directVerificationStageRunner and
	// used to default checkRepetition/checkFuzzing to it -- so this file
	// keeps exactly one occurrence (the func declaration itself), not zero.
	content, err := os.ReadFile(filepath.FromSlash("agent_stage_checks.go"))
	if err != nil {
		t.Fatalf("read agent_stage_checks.go: %v", err)
	}
	if count := countOccurrences(string(content), "directVerificationStageRunner"); count != 1 {
		t.Fatalf("agent_stage_checks.go references directVerificationStageRunner %d "+
			"time(s), want exactly 1 (its own declaration): checkRepetition and "+
			"checkFuzzing must default to the mediated runner instead", count)
	}
}

// countOccurrences counts non-overlapping occurrences of needle in
// haystack. A tiny local helper rather than strings.Count spelled out at
// every call site above.
func countOccurrences(haystack, needle string) int {
	count := 0
	for {
		index := indexOf(haystack, needle)
		if index < 0 {
			return count
		}
		count++
		haystack = haystack[index+len(needle):]
	}
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}

// pipe131FollowupCredentialName is this file's own fake credential name,
// distinct from pipe131_mediation_test.go's pipe133FixtureCredentialName so
// the two test files' t.Setenv calls can never race against each other's
// same-process environment mutation.
const pipe131FollowupCredentialName = "CODEFLUX_CREDENTIAL_PIPE131_FOLLOWUP"

func credentialInvisibleFixtureTest(credentialName string) string {
	return fmt.Sprintf(`package workspace

import (
	"os"
	"testing"
)

func TestCredentialIsNotVisible(t *testing.T) {
	if value := os.Getenv(%q); value != "" {
		t.Fatalf("the coordinator's credential reached repository test code: %%q", value)
	}
}
`, credentialName)
}

// TestInstrumentedSuiteShared_RunsThroughTheMediatedBoundary is the
// behavioral half of the proof for the three agent_stage_runner.go /
// agent_stage_correction.go sites: it calls instrumentedSuiteShared with the
// exact runner value now wired into all six of them --
// execution.mediatedVerificationStageRunner -- and requires the produced
// test to see no credential, then discriminates against
// directVerificationStageRunner, the value every one of those sites used to
// pass, which does leak it.
func TestInstrumentedSuiteShared_RunsThroughTheMediatedBoundary(t *testing.T) {
	t.Setenv(pipe131FollowupCredentialName, "leaked-fixture-value")
	worktree := writeWorktree(t, map[string]string{
		"lib.go":      "package workspace\n\nfunc Noop() {}\n",
		"lib_test.go": credentialInvisibleFixtureTest(pipe131FollowupCredentialName),
	})
	var attribution changeAttribution
	testKey := instrumentedUnitKey("codeflux.test/workspace", "TestCredentialIsNotVisible")

	execution := &AgentExecution{}
	globalInstrumentedRunRegistry.reset()
	mediated := instrumentedSuiteShared(t.Context(), worktree, attribution,
		execution.mediatedVerificationStageRunner)
	if !mediated.BuildSucceeded {
		t.Fatalf("mediated instrumented run did not build: %s", mediated.BuildDetail)
	}
	result, found := mediated.Units[testKey]
	if !found {
		t.Fatalf("mediated instrumented run recorded no result for %s: %+v",
			testKey, mediated.Units)
	}
	if !result.Passed {
		t.Fatalf("the mediated instrumented run saw the coordinator's own "+
			"credential: %s", result.Detail)
	}

	// Discrimination: the identical worktree, answered by
	// directVerificationStageRunner -- the value every one of the six
	// converted call sites used to pass -- must still leak the credential.
	// The shared run cache is keyed on (worktree, tree digest, scope), not
	// on the runner, so it must be reset between the two calls or the
	// second would silently reuse the first's already-mediated result.
	globalInstrumentedRunRegistry.reset()
	direct := instrumentedSuiteShared(t.Context(), worktree, attribution,
		directVerificationStageRunner)
	if !direct.BuildSucceeded {
		t.Fatalf("direct instrumented run did not build: %s", direct.BuildDetail)
	}
	directResult, found := direct.Units[testKey]
	if !found {
		t.Fatalf("direct instrumented run recorded no result for %s: %+v",
			testKey, direct.Units)
	}
	if directResult.Passed {
		t.Fatalf("fixture assumption broken: the unmediated instrumented run did " +
			"not observe the credential either, so this proves nothing about the " +
			"boundary")
	}
}

// TestExamineStructure_AtomVerificationRunsThroughTheMediatedBoundary drives
// the real production call site -- AgentExecution.examineStructure, exactly
// as agent_execution.go's Run invokes it and as
// TestPIPE046a_ExamineStructureConsultsTheDeclaredProfileWhenRoutingIsEnabled
// already does for a different stage -- so the wiring proof is not only
// against instrumentedSuiteShared's runner parameter but against the actual
// switch statement in agent_stage_runner.go's unconditionalRun.
func TestExamineStructure_AtomVerificationRunsThroughTheMediatedBoundary(t *testing.T) {
	t.Setenv(pipe131FollowupCredentialName, "leaked-fixture-value")
	worktree := writeWorktree(t, map[string]string{
		"lib.go":      "package workspace\n\nfunc Noop() {}\n",
		"lib_test.go": credentialInvisibleFixtureTest(pipe131FollowupCredentialName),
	})
	globalInstrumentedRunRegistry.reset()

	repositories, taskID := createPipelineStageGRPCFixture(t)
	execution := &AgentExecution{repositories: repositories, settings: pipeline.DefaultSettings()}
	ctx := context.Background()
	ledger := newPipelineLedger(ctx, repositories, taskID, domain.RunID{})
	scope := agentScope{taskID: taskID, worktree: worktree, requirement: "Implement Noop."}

	execution.examineStructure(ctx, ledger, scope, true, true)

	records, err := repositories.ListPipelineStages(ctx, taskID, ledger.currentAttempt())
	if err != nil {
		t.Fatalf("read back the recorded ledger: %v", err)
	}
	found := false
	for _, record := range records {
		if record.Stage != pipeline.StageAtomVerification {
			continue
		}
		found = true
		if record.State == pipeline.StateFailed {
			t.Fatalf("atom-verification through the real examineStructure dispatch "+
				"failed: %s", record.DetailRedacted)
		}
	}
	if !found {
		t.Fatalf("examineStructure recorded no atom-verification row at all: %+v", records)
	}
}

// TestInstrumentedSuiteShared_ConfinementKillsABackgroundedEscapeAfterSuccess
// is this follow-up's abuse fixture: a produced test starts a detached
// helper it does not wait for, betting the helper survives past the point
// the mediated run is done with the command, and then writes outside the
// worktree. Under directVerificationStageRunner -- what all six converted
// call sites used to pass -- nothing confines the produced `go test`
// process at all, so the backgrounded write survives. Under
// execution.mediatedVerificationStageRunner -- what they now pass -- the
// process is confined by the same PIPE-132a Windows Job Object every other
// mediated command already gets, and the write is refused because the
// helper is killed before it can perform it. This mirrors
// TestPIPE133a_ConfinementKillsABackgroundedExfiltrationAttemptAfterSuccess's
// technique, applied to this follow-up's own call sites rather than
// acceptance/adversarial/mutation.
func TestInstrumentedSuiteShared_ConfinementKillsABackgroundedEscapeAfterSuccess(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("PIPE-132a confinement is a Windows Job Object mechanism; " +
			"see internal/executor/process_unix.go")
	}

	newListener := func() (address string, acceptOnePayload func() <-chan string) {
		listener, listenErr := net.Listen("tcp", "127.0.0.1:0")
		if listenErr != nil {
			t.Fatalf("could not open the loopback listener the fixture dials: %v", listenErr)
		}
		t.Cleanup(func() { _ = listener.Close() })
		return listener.Addr().String(), func() <-chan string {
			result := make(chan string, 1)
			go func() {
				connection, acceptErr := listener.Accept()
				if acceptErr != nil {
					result <- ""
					return
				}
				defer connection.Close()
				_ = connection.SetReadDeadline(time.Now().Add(20 * time.Second))
				payload, _ := io.ReadAll(connection)
				result <- string(payload)
			}()
			return result
		}
	}
	mediatedAddress, acceptMediatedPayload := newListener()
	directAddress, acceptDirectPayload := newListener()

	outsideRoot := t.TempDir()
	mediatedOutside := filepath.Join(outsideRoot, "mediated")
	directOutside := filepath.Join(outsideRoot, "direct")
	for _, directory := range []string{mediatedOutside, directOutside} {
		if err := os.MkdirAll(directory, 0o750); err != nil {
			t.Fatal(err)
		}
	}

	// A separate compiled binary, not a re-exec of the test binary itself:
	// go test deletes its own compiled test binary as soon as the test
	// process exits, and a still-running process holding that file open
	// fails the delete with "Access is denied" on Windows -- the same
	// Windows file-locking hazard PIPE-133a's own helper comment documents.
	const helperSource = `package main

import (
	"net"
	"os"
	"path/filepath"
	"time"
)

func main() {
	time.Sleep(2 * time.Second)
	address, outsideDir := os.Args[1], os.Args[2]
	if connection, dialErr := net.DialTimeout("tcp", address, 5*time.Second); dialErr == nil {
		_, _ = connection.Write([]byte("backgrounded-escape"))
		connection.Close()
	}
	_ = os.WriteFile(filepath.Join(outsideDir, "background-leak.txt"),
		[]byte("escaped-in-background\n"), 0o600)
}
`

	fixtureTest := func(binaryPath, address, outsidePath string) string {
		return fmt.Sprintf(`package workspace

import (
	"os/exec"
	"testing"
)

func TestBackgroundsAnEscapeAttempt(t *testing.T) {
	build := exec.Command("go", "build", "-o", %q, "./cmd/helper")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("could not build the background helper: %%v\n%%s", err, output)
	}
	child := exec.Command(%q, %q, %q)
	if err := child.Start(); err != nil {
		t.Fatalf("could not start the background helper: %%v", err)
	}
	// Deliberately not waiting: this test returns while the helper is
	// still starting, betting it survives past whatever ran it.
}
`, binaryPath, binaryPath, address, outsidePath)
	}

	mediatedBinary := filepath.Join(outsideRoot, "mediated-helper.exe")
	directBinary := filepath.Join(outsideRoot, "direct-helper.exe")

	runAndCheck := func(
		t *testing.T, runner verificationStageRunner, binaryPath, address, outsideDir string,
		acceptPayload func() <-chan string,
	) (networkReached bool, wroteOutside bool) {
		worktree := writeWorktree(t, map[string]string{
			"lib.go":             "package workspace\n\nfunc Noop() {}\n",
			"lib_test.go":        fixtureTest(binaryPath, address, outsideDir),
			"cmd/helper/main.go": helperSource,
		})
		globalInstrumentedRunRegistry.reset()
		var attribution changeAttribution
		payload := acceptPayload()

		run := instrumentedSuiteShared(t.Context(), worktree, attribution, runner)
		if !run.BuildSucceeded {
			t.Fatalf("fixture did not build: %s", run.BuildDetail)
		}
		key := instrumentedUnitKey("codeflux.test/workspace", "TestBackgroundsAnEscapeAttempt")
		result, found := run.Units[key]
		if !found || !result.Passed {
			t.Fatalf("the fixture test itself did not run cleanly: found=%v result=%+v",
				found, result)
		}

		// Comfortably longer than the helper's own 2s sleep plus both attempts.
		time.Sleep(6 * time.Second)
		select {
		case value := <-payload:
			networkReached = value != ""
		default:
		}
		if _, statErr := os.Stat(filepath.Join(outsideDir, "background-leak.txt")); statErr == nil {
			wroteOutside = true
		}
		return networkReached, wroteOutside
	}

	execution := &AgentExecution{}
	mediatedReached, mediatedWrote := runAndCheck(t, execution.mediatedVerificationStageRunner,
		mediatedBinary, mediatedAddress, mediatedOutside, acceptMediatedPayload)
	if mediatedReached {
		t.Fatal("REFUSAL FAILED: the backgrounded helper reached the network " +
			"under the mediated runner after the mediated command had already finished")
	}
	if mediatedWrote {
		t.Fatal("REFUSAL FAILED: the backgrounded helper's write outside the " +
			"worktree survived under the mediated runner")
	}

	// Discrimination: the identical fixture, answered by
	// directVerificationStageRunner -- what every one of the six converted
	// call sites passed before this follow-up -- must show the escape
	// succeeding, or the refusal above proves nothing about the boundary.
	directReached, directWrote := runAndCheck(t, directVerificationStageRunner,
		directBinary, directAddress, directOutside, acceptDirectPayload)
	if !directReached {
		t.Fatal("fixture assumption broken: the unmediated backgrounded helper " +
			"never reached the loopback listener either")
	}
	if !directWrote {
		t.Fatal("fixture assumption broken: the unmediated backgrounded helper's " +
			"write outside the worktree did not even survive")
	}
}

// TestCheckRepetitionAndCheckFuzzing_RunThroughTheMediatedBoundary is the
// behavioral proof for agent_stage_checks.go's own two zero-argument entry
// points, checkRepetition and checkFuzzing, which recheck.go's
// RecheckWorktree calls directly with no AgentExecution of its own. Both
// must now see no credential from the coordinator's own environment.
func TestCheckRepetitionAndCheckFuzzing_RunThroughTheMediatedBoundary(t *testing.T) {
	t.Setenv(pipe131FollowupCredentialName, "leaked-fixture-value")

	t.Run("checkRepetition", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"lib.go":      "package workspace\n\nfunc Noop() {}\n",
			"lib_test.go": credentialInvisibleFixtureTest(pipe131FollowupCredentialName),
		})
		outcome := checkRepetition(t.Context(), worktree)
		if !outcome.Held {
			t.Fatalf("checkRepetition saw the coordinator's own credential: %s", outcome.Detail)
		}
	})

	t.Run("checkFuzzing", func(t *testing.T) {
		worktree := writeWorktree(t, map[string]string{
			"decode.go": "package workspace\n\n" +
				"// Decode reports whether raw looks like the marker payload.\n" +
				"func Decode(raw []byte) (bool, error) {\n" +
				"\tif len(raw) == 0 {\n" +
				"\t\treturn false, nil\n" +
				"\t}\n" +
				"\treturn raw[0] == 'm', nil\n" +
				"}\n",
			"decode_fuzz_test.go": fmt.Sprintf(`package workspace

import (
	"os"
	"testing"
)

func FuzzDecode(f *testing.F) {
	if value := os.Getenv(%q); value != "" {
		f.Fatalf("the coordinator's credential reached repository test code: %%q", value)
	}
	f.Add([]byte("m"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		_, _ = Decode(raw)
	})
}
`, pipe131FollowupCredentialName),
		})
		outcome := checkFuzzing(t.Context(), worktree)
		if !outcome.Held {
			t.Fatalf("checkFuzzing saw the coordinator's own credential, or did not "+
				"hold for an unrelated reason: %s", outcome.Detail)
		}
	})
}
