package coordinator

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestARunIsActuallyServedToABrowserNotOnlyAnnounced is the difference between
// mounting an interface and printing a URL.
//
// The announcement is a promise: open this address and you will see this run.
// A test that only checked the log line would pass against a coordinator
// serving 404 at that address -- which is exactly the failure the production
// console test was written for, where the executable came up, printed a URL,
// and served nothing there while every unit test passed.
//
// This asks the address the announcement names. It needs no provider and no
// browser: what it proves is that the coordinator behind the link is serving
// the document, and that the document names THIS run's repository and thread
// rather than some other row in the database.
func TestARunIsActuallyServedToABrowserNotOnlyAnnounced(t *testing.T) {
	assets := builtFrontendAssetsOrSkip(t)
	// An explicit ephemeral port rather than the fixed development one: this
	// runs in an ordinary suite, and a fixed port is exactly what makes two
	// concurrent test runs fail for reasons unrelated to what they test.
	t.Setenv(engineFrontendEnvironment, "127.0.0.1:0")
	t.Setenv(engineFrontendHoldEnvironment, "")
	_ = assets

	engine := startEngineFixture(t, engineObservabilityModel())
	address := engine.application.Address()
	if address == "" {
		t.Fatal("the observable fixture bound no address")
	}
	origin := "http://" + address

	client := &http.Client{Timeout: 20 * time.Second}
	// The deep link the announcement prints must be a path this server serves,
	// not a 404. Naming a path the product does not route is how an earlier
	// version of this announcement sent somebody to a broken page and made the
	// interface look broken when the instruction was wrong.
	link := origin + "/workspace/" + engine.repositoryID.String() +
		"/thread/" + engine.threadID.String()
	document := getObservableBody(t, client, link)
	// The mount point the client attaches to, and the WebAssembly binary that
	// does the attaching. Both, because a document carrying the div and not the
	// script is a page that renders an empty shell forever -- which is how a
	// broken mount looks identical to a slow one.
	for _, marker := range []string{`id="app"`, "main.wasm"} {
		if !strings.Contains(document, marker) {
			t.Fatalf("the announced deep link served a document with no %s:\n%s",
				marker, truncateForFailure(document))
		}
	}

	// And the bootstrap it fetches names THIS run's scope. A document that
	// mounted but described a different repository would render somebody
	// else's project at the address that promised this one.
	var envelope struct {
		SelectedRepositoryID *struct {
			Value string `json:"value"`
		} `json:"selected_repository_id"`
		SelectedThreadID *struct {
			Value string `json:"value"`
		} `json:"selected_thread_id"`
		RouteAccess struct {
			FirstRunComplete       bool `json:"first_run_complete"`
			AccessibleRepositories []struct {
				Value string `json:"value"`
			} `json:"accessible_repositories"`
		} `json:"route_access"`
	}
	body := getObservableBody(t, client, origin+"/bootstrap")
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("the served bootstrap is not JSON: %v\n%s", err, truncateForFailure(body))
	}
	if envelope.SelectedRepositoryID == nil ||
		envelope.SelectedRepositoryID.Value != engine.repositoryID.String() {
		t.Fatalf("the served document names repository %v, want this run's %s",
			envelope.SelectedRepositoryID, engine.repositoryID)
	}
	if envelope.SelectedThreadID == nil ||
		envelope.SelectedThreadID.Value != engine.threadID.String() {
		t.Fatalf("the served document names thread %v, want this run's %s",
			envelope.SelectedThreadID, engine.threadID)
	}
	if !envelope.RouteAccess.FirstRunComplete {
		t.Fatal("the served document reports first-run, so the interface would " +
			"open the setup flow instead of the run")
	}
	// Constant-size, per FE-001: the document admits the bound repository and
	// nothing else, and the resolver answers for anything further.
	if got := len(envelope.RouteAccess.AccessibleRepositories); got > 1 {
		t.Fatalf("the served document embeds %d repository identities; it must "+
			"carry the bound scope only", got)
	}
}

// builtFrontendAssetsOrSkip locates the compiled client, skipping rather than
// failing when it is absent.
//
// Building it here would add minutes to an ordinary suite, and an unbuilt
// client is a local state rather than a defect: the command that produces it
// is named in the skip so nobody has to go looking.
func builtFrontendAssetsOrSkip(t *testing.T) string {
	t.Helper()
	root, err := repositoryRootFromWorkingDirectory()
	if err != nil {
		t.Skipf("cannot locate the repository root: %v", err)
	}
	assets := filepath.Join(root, ".artifacts", "frontend")
	if _, err := os.Stat(filepath.Join(assets, "index.html")); err != nil {
		t.Skipf("the browser client is not built at %s; build it with:\n"+
			"    go run ./cmd/codeflux-dev build-frontend", assets)
	}
	return assets
}

func getObservableBody(t *testing.T, client *http.Client, url string) string {
	t.Helper()
	request, err := http.NewRequestWithContext(
		context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200:\n%s",
			url, response.StatusCode, truncateForFailure(string(body)))
	}
	return string(body)
}

func truncateForFailure(body string) string {
	const limit = 600
	if len(body) <= limit {
		return body
	}
	return body[:limit] + "…"
}

// engineObservabilityModel does nothing and says so.
//
// This test is about the interface being served, not about what a run
// produces, so it must not need a provider and must not wait for one. An empty
// scripted model reports implementation complete on its first turn, which is
// the shortest real run this package can produce.
func engineObservabilityModel() *scriptedEngineModel {
	return &scriptedEngineModel{}
}
