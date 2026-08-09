package coordinator

import (
	"errors"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// engineFrontendEnvironment mounts the browser interface on an engine run so a
// person can watch it happen.
//
// A ladder rung is the only place in this repository where the whole flow runs
// end to end for real -- decomposition, contracts, atoms, verification,
// delivery -- and it has been observable only as test log lines and as rows
// left in a database afterwards. The surfaces that would explain it already
// exist and are already wired: the conversation timeline, the task graph, and
// the pipeline ledger at web/frontend/pipelineledger. What was missing is that
// startEngineWith mounts no frontend, so nothing serves them while the run is
// happening.
//
// It is opt-in and off by default for the same reason durableEngineRoot is:
// the suite must stay hermetic and must not bind a fixed port, because a fixed
// port is exactly what makes two concurrent test runs fail for reasons
// unrelated to what they are testing.
//
// Set it to a listen address, or to "1" for the coordinator's own fixed
// development port:
//
//	CODEFLUX_ENGINE_FRONTEND=1 go test ./internal/coordinator/ -run TestX
//	CODEFLUX_ENGINE_FRONTEND=127.0.0.1:47500 go test ...
const engineFrontendEnvironment = "CODEFLUX_ENGINE_FRONTEND"

// engineFrontendHoldEnvironment keeps the interface serving after the run ends.
//
// Without it the application is shut down the moment the test returns, which
// for a run lasting a couple of minutes means the page a person is reading
// goes dead underneath them. It accepts a Go duration, or "forever" to hold
// until interrupted.
//
//	CODEFLUX_ENGINE_FRONTEND_HOLD=15m
//	CODEFLUX_ENGINE_FRONTEND_HOLD=forever
const engineFrontendHoldEnvironment = "CODEFLUX_ENGINE_FRONTEND_HOLD"

// defaultEngineFrontendAddress is the coordinator's own development port.
//
// It matches the address AGENTS.md fixes for the dev server, so the same
// bookmark works and so two of these cannot be up at once -- the bind error is
// the point, not an inconvenience.
const defaultEngineFrontendAddress = "127.0.0.1:47311"

// engineFrontendRequest is what the environment asked for.
type engineFrontendRequest struct {
	// Requested reports whether observation was asked for at all. When it is
	// false the fixture behaves exactly as it always has: an ephemeral port
	// and no browser interface.
	Requested bool
	Address   string
	Assets    string
}

// engineFrontendFromEnvironment reads the request, refusing loudly rather than
// serving something that will not work.
//
// A test that silently declined to mount the interface would leave a person
// staring at a browser tab waiting for a run they cannot see, with the actual
// reason -- unbuilt assets -- reported nowhere. So a request that cannot be
// honoured fails the test with the exact command that fixes it.
func engineFrontendFromEnvironment(t *testing.T) engineFrontendRequest {
	t.Helper()
	named := strings.TrimSpace(os.Getenv(engineFrontendEnvironment))
	if named == "" {
		return engineFrontendRequest{}
	}
	address := named
	switch strings.ToLower(named) {
	case "1", "true", "on", "yes":
		address = defaultEngineFrontendAddress
	}
	if !strings.Contains(address, ":") {
		t.Fatalf("%s = %q is not a listen address; use \"1\" for %s or an "+
			"explicit host:port", engineFrontendEnvironment, named,
			defaultEngineFrontendAddress)
	}
	return engineFrontendRequest{
		Requested: true, Address: address, Assets: engineFrontendAssets(t),
	}
}

// engineFrontendAssets locates the compiled browser client.
//
// The assets are a build product under .artifacts, not something a test may
// produce: compiling the WebAssembly client inside a test would add minutes to
// a run whose whole purpose is to be watched, and would rebuild it for every
// rung. So this locates what codeflux-dev already builds and refuses with the
// command to build it when it is absent.
func engineFrontendAssets(t *testing.T) string {
	t.Helper()
	root, err := repositoryRootFromWorkingDirectory()
	if err != nil {
		t.Fatalf("locate the repository root for the browser assets: %v", err)
	}
	assets := filepath.Join(root, ".artifacts", "frontend")
	entry, err := os.Stat(assets)
	if err != nil || !entry.IsDir() {
		t.Fatalf("%s was requested but the browser client is not built at %s.\n"+
			"Build it first:\n\n    go run ./cmd/codeflux-dev build-frontend\n",
			engineFrontendEnvironment, assets)
	}
	if _, err := os.Stat(filepath.Join(assets, "index.html")); err != nil {
		t.Fatalf("%s holds no index.html, so it is not a built client; "+
			"rebuild it with: go run ./cmd/codeflux-dev build-frontend", assets)
	}
	return assets
}

// repositoryRootFromWorkingDirectory walks up to the module root.
//
// A test's working directory is its own package directory, so the artifact
// root is two levels up from internal/coordinator -- but hardcoding "../.."
// breaks the moment a caller runs from somewhere else, and a wrong path here
// surfaces as "assets not built" rather than as "looked in the wrong place".
func repositoryRootFromWorkingDirectory() (string, error) {
	directory, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(directory, "go.mod")); err == nil {
			return directory, nil
		}
		parent := filepath.Dir(directory)
		if parent == directory {
			return "", errors.New("no go.mod above the working directory")
		}
		directory = parent
	}
}

// announceEngineFrontend tells a person exactly where to look.
//
// It prints the deep link rather than the origin, because the fixture knows
// the repository and thread the run will happen in and a person should not
// have to find them. There is no top-level /tasks or /pipeline path in this
// product -- the conversation, the graph and the pipeline ledger all render
// inside the thread workspace at /workspace/{repository}/thread/{thread} --
// so naming those paths would have sent somebody to a 404 and made the
// interface look broken when it was the instruction that was wrong.
func announceEngineFrontend(
	t *testing.T,
	address string,
	repositoryID domain.RepositoryID,
	threadID domain.ThreadID,
) {
	t.Helper()
	origin := "http://" + address
	t.Logf("\n"+
		"  ┌─ watch this run ─────────────────────────────────────────────\n"+
		"  │  %s/workspace/%s/thread/%s\n"+
		"  │\n"+
		"  │  That one page carries the whole run: the conversation as it\n"+
		"  │  happens, the task graph, and the per-stage pipeline ledger\n"+
		"  │  with each stage's verdict and elapsed time in flow order.\n"+
		"  │\n"+
		"  │  What the run writes:  %s/workspace/%s/code\n"+
		"  │  What it registered:   %s/workspace/%s/atoms\n"+
		"  │\n"+
		"  │  The session cookie is set on first load; nothing to paste.\n"+
		"  │  Set %s to keep this up after the run ends.\n"+
		"  └──────────────────────────────────────────────────────────────",
		origin, repositoryID, threadID,
		origin, repositoryID,
		origin, repositoryID,
		engineFrontendHoldEnvironment)
}

// holdEngineFrontend keeps the interface serving after the run has finished.
//
// It is registered as a cleanup AFTER the shutdown cleanup, so it runs BEFORE
// it: t.Cleanup is last-in-first-out, and holding after the application has
// already been shut down would hold an interface that answers nothing.
func holdEngineFrontend(t *testing.T, address string) {
	t.Helper()
	named := strings.TrimSpace(os.Getenv(engineFrontendHoldEnvironment))
	if named == "" {
		return
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)

	if strings.EqualFold(named, "forever") {
		t.Logf("the run has finished; http://%s/ stays up until you press "+
			"Ctrl-C", address)
		<-interrupted
		t.Log("interrupted; shutting the interface down")
		return
	}
	hold, err := time.ParseDuration(named)
	if err != nil {
		t.Fatalf("%s = %q is not a duration or \"forever\"",
			engineFrontendHoldEnvironment, named)
	}
	t.Logf("the run has finished; http://%s/ stays up for %s, or until you "+
		"press Ctrl-C", address, hold)
	timer := time.NewTimer(hold)
	defer timer.Stop()
	select {
	case <-timer.C:
		t.Logf("the %s hold elapsed; shutting the interface down", hold)
	case <-interrupted:
		t.Log("interrupted; shutting the interface down")
	}
}
