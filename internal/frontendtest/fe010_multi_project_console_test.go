package frontendtest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
	"github.com/mxschmitt/playwright-go"
)

// fe010ProjectCount is how many synthetic projects the fixture seeds beside
// the one the console is started against.
//
// Deliberately more than one and far fewer than 250. FE-010 says the fixture
// must not require a ladder pass -- 250 live model runs to test a list view is
// a test nobody will run -- and every defect this section covers is already
// visible at "more than one": the boot document served whichever project
// sorted first, and one is the shape that hides that.
const fe010ProjectCount = 11

// TestFE010TheConsoleWorksAgainstManyProjects is FE-010's browser half.
//
// The browser matrix has one populated thread to look at, which is exactly the
// shape that hides every defect in this section: with one project the boot
// document's "first row" IS the right row, the workspace scalar IS the right
// workspace, and an unbounded allowlist IS small. This drives a database
// holding twelve.
//
// The three claims are FE-010's own: the list renders completely and
// distinguishably, two different projects can be entered in one page session,
// and one run's produced artifact can be read.
func TestFE010TheConsoleWorksAgainstManyProjects(t *testing.T) {
	if os.Getenv(productionConsoleEnvironment) == "" {
		t.Skipf("set %s=1 to run the end-to-end console suite", productionConsoleEnvironment)
	}
	repository := writeAtomFixtureRepository(t)
	fixture := seedMultiProjectConsoleDatabase(t)
	console := startProductionConsoleAgainstDatabase(t, repository, fixture.DatabasePath)

	pw, err := playwright.Run()
	if err != nil {
		t.Fatalf("start playwright: %v", err)
	}
	t.Cleanup(func() { _ = pw.Stop() })
	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{
		Headless: playwright.Bool(true),
	})
	if err != nil {
		t.Fatalf("launch chromium: %v", err)
	}
	t.Cleanup(func() { _ = browser.Close() })

	page, problems, _ := openConsolePage(t, browser, console.URL+"projects")
	list := page.Locator(`[data-component="project-list"]`)
	if err := list.WaitFor(playwright.LocatorWaitForOptions{
		State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(90000),
	}); err != nil {
		t.Fatalf("the projects page never drew a list: %v\n%s",
			err, strings.Join(*problems, "\n"))
	}

	t.Run("TheListRendersEveryProjectCompletely", func(t *testing.T) {
		rows := page.Locator(`[data-component="project-row"]`)
		count, countErr := rows.Count()
		if countErr != nil {
			t.Fatal(countErr)
		}
		// The seeded projects plus the one the console was started against.
		want := fe010ProjectCount + 1
		if count != want {
			t.Fatalf("the list drew %d projects, want %d; a bounded or "+
				"first-row-only listing is exactly what this fixture exists to "+
				"catch", count, want)
		}
	})

	t.Run("EveryRowIsDistinguishableFromEveryOther", func(t *testing.T) {
		// Every seeded project is deliberately named the same thing, the way
		// every ladder fixture passes the literal name "Engine". If the rows
		// are told apart it is by what they hold, which is the claim.
		labels := projectRowLabels(t, page)
		if len(labels) == 0 {
			t.Fatal("no project rows were readable")
		}
		seen := map[string]int{}
		for _, label := range labels {
			seen[label]++
		}
		for label, times := range seen {
			if times > 1 {
				t.Fatalf("%d projects render identically as %q; a person cannot "+
					"tell them apart", times, label)
			}
		}
	})

	t.Run("TwoProjectsCanBeEnteredInOnePageSession", func(t *testing.T) {
		first, second := fixture.Projects[0], fixture.Projects[1]
		if _, err := page.Goto(console.URL + "project/" + first.String()); err != nil {
			t.Fatalf("navigate to the first project: %v", err)
		}
		if err := waitForSelectedProject(page, first.String()); err != nil {
			t.Fatalf("the first project never became selected: %v\n%s",
				err, strings.Join(*problems, "\n"))
		}
		// The second navigation is a client route change, not a reload: the
		// whole point of FE-002 is that a page session can move between
		// projects without starting over.
		if err := clickProjectRow(page, second.String()); err != nil {
			t.Fatalf("select the second project: %v", err)
		}
		if err := waitForSelectedProject(page, second.String()); err != nil {
			t.Fatalf("the second project never became selected in the same page "+
				"session: %v\n%s", err, strings.Join(*problems, "\n"))
		}
	})

	t.Run("OneRunsProducedArtifactCanBeRead", func(t *testing.T) {
		path, err := page.Goto(console.URL + "workspace/" +
			fixture.ArtifactRepository.String() + "/thread/" +
			fixture.ArtifactThread.String())
		if err != nil {
			t.Fatalf("navigate to the task that produced work: %v (%v)", err, path)
		}
		panel := page.Locator(`[data-component="produced-work"]`)
		if err := panel.WaitFor(playwright.LocatorWaitForOptions{
			State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(90000),
		}); err != nil {
			t.Fatalf("the produced-work panel never appeared: %v\n%s",
				err, strings.Join(*problems, "\n"))
		}
		file := page.Locator(`[data-component="produced-work-file"]`).First()
		if err := file.WaitFor(playwright.LocatorWaitForOptions{
			State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(30000),
		}); err != nil {
			// The panel's own state and count are reported, because "no file
			// appeared" has three very different causes -- no task selected, a
			// failed read, and a task that genuinely produced nothing -- and a
			// bare timeout cannot tell them apart. Diagnosing this once already
			// cost a full browser run: the panel read "No task selected", which
			// is what pointed at the rail's authorization rather than at the
			// artifact read.
			state, _ := panel.GetAttribute("data-state")
			count, _ := panel.GetAttribute("data-file-count")
			body, _ := panel.InnerText()
			t.Fatalf("no produced file was listed: %v (panel state %q, count %q)\n%s",
				err, state, count, body)
		}
		label, err := file.InnerText()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(label, fe010ArtifactPath) {
			t.Fatalf("the produced file reads %q, want it to name %q",
				label, fe010ArtifactPath)
		}
		if err := file.Click(); err != nil {
			t.Fatalf("open the produced file: %v", err)
		}
		content := page.Locator(`[data-component="produced-work-content"]`)
		if err := content.WaitFor(playwright.LocatorWaitForOptions{
			State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(30000),
		}); err != nil {
			t.Fatalf("the produced file never opened for reading: %v\n%s",
				err, strings.Join(*problems, "\n"))
		}
		text, err := content.InnerText()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(text, fe010ArtifactMarker) {
			t.Fatalf("the reader shows %q, want the recorded content", text)
		}
	})
}

const (
	fe010ArtifactPath   = "cmd/generated/main.go"
	fe010ArtifactMarker = "FE010_PRODUCED_MARKER"
)

// multiProjectConsoleFixture is a database a console can be started against.
type multiProjectConsoleFixture struct {
	DatabasePath       string
	Projects           []domain.ProjectID
	ArtifactRepository domain.RepositoryID
	ArtifactThread     domain.ThreadID
}

// seedMultiProjectConsoleDatabase builds the fixture FE-010 specifies.
//
// From synthetic bootstraps at distinct canonical paths -- no filesystem, git,
// worker or model involvement -- exactly as the ticket's own constraint
// requires. Every project is given the SAME name on purpose, mirroring the
// ladder fixtures that all pass "Engine": a list that can tell these apart can
// tell any list apart.
//
// The produced artifact is recorded directly rather than by driving a run. What
// a run records is proven by FE-006's own coordinator tests, against the real
// production path; what THIS test proves is that a browser can read those rows
// back at multi-project scale, which is a different claim and does not need a
// model. Driving a scripted run here would add a worker build and ninety
// seconds to a test whose subject is a list view.
func seedMultiProjectConsoleDatabase(t *testing.T) multiProjectConsoleFixture {
	t.Helper()
	ctx := context.Background()
	// Not t.TempDir: the console process opens this file and keeps it open,
	// and on Windows a directory holding an open file cannot be removed, so
	// the automatic cleanup would fail the test for an unrelated reason.
	root, err := os.MkdirTemp("", "fe010-console-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(root) })

	path := filepath.Join(root, "codeflux.sqlite3")
	database, err := storage.Open(ctx, storage.OpenOptions{Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := database.Migrate(ctx, storage.MigrationOptions{
		ApplicationVersion: "fe010-multi-project-console",
		BackupDirectory:    filepath.Join(root, "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}

	fixture := multiProjectConsoleFixture{DatabasePath: path}
	for index := 0; index < fe010ProjectCount; index++ {
		scope, seedErr := repositories.EnsureLocalBootstrap(
			ctx,
			filepath.Join(root, fmt.Sprintf("checkout-%03d", index)),
			strings.Repeat(fmt.Sprintf("%x", index%16), 40),
			// The same name for every one, deliberately.
			"Engine",
		)
		if seedErr != nil {
			t.Fatal(seedErr)
		}
		fixture.Projects = append(fixture.Projects, scope.ProjectID)
		if index == 0 {
			fixture.ArtifactRepository = scope.RepositoryID
			fixture.ArtifactThread = scope.ThreadID
			seedProducedArtifact(t, repositories, scope)
		}
	}
	// Closed before the console opens it: SQLite allows one writer, and a
	// second connection held open here would contend with the process under
	// test for reasons that have nothing to do with what is being tested.
	if err := database.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// seedProducedArtifact records one task and one file it produced.
func seedProducedArtifact(
	t *testing.T,
	repositories *storage.Repositories,
	scope storage.LocalBootstrap,
) {
	t.Helper()
	ctx := context.Background()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	approval := "fe010-console-review"
	revision, err := repositories.CreateSettingsRevision(ctx, storage.CreateSettingsRevision{
		Scope:             storage.SettingsScopeRepository,
		RepositoryID:      &scope.RepositoryID,
		ConfigurationJSON: `{"policy_preset":"balanced","request_timeout_ms":90000}`,
		ApprovalReference: &approval,
		IdempotencyKey:    "fe010-console-settings",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateTask(ctx, storage.CreateTask{
		ID:                taskID,
		ThreadID:          scope.ThreadID,
		RepositoryID:      scope.RepositoryID,
		PolicyPreset:      domain.PolicyPresetBalanced,
		ReasoningEffort:   domain.ReasoningEffortStandard,
		RiskLevel:         domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		SettingsRevision:  revision.Revision,
		IdempotencyKey:    "fe010-console-task",
	}); err != nil {
		t.Fatal(err)
	}
	repositoryID := scope.RepositoryID
	boundTask := taskID
	content := "package main\n\n// " + fe010ArtifactMarker + "\nfunc main() {}\n"
	if _, err := repositories.RecordProducedArtifact(ctx, storage.RecordArtifact{
		ProjectID: scope.ProjectID, RepositoryID: &repositoryID, TaskID: &boundTask,
		Type: "generated-source", Path: fe010ArtifactPath,
		Content:      []byte(content),
		MediaType:    storage.ArtifactMediaType(fe010ArtifactPath),
		StorageClass: storage.ArtifactPermanentSemantic,
	}); err != nil {
		t.Fatal(err)
	}
}

// startProductionConsoleAgainstDatabase is startProductionConsoleForRepository
// with a database the caller has already seeded.
//
// The existing helper always starts on an empty database, which is precisely
// the single-project shape FE-010 exists to stop testing against.
func startProductionConsoleAgainstDatabase(
	t *testing.T,
	repositoryPath string,
	databasePath string,
) productionConsole {
	t.Helper()
	root := repositoryRootForConsole(t)

	build := exec.CommandContext(t.Context(),
		"go", "run", "./cmd/codeflux-dev", "build-frontend")
	build.Dir = root
	if output, err := build.CombinedOutput(); err != nil {
		t.Skipf("cannot build the browser assets in this environment: %v\n%s", err, output)
	}
	name := "codeflux"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	executable := filepath.Join(t.TempDir(), name)
	compile := exec.CommandContext(t.Context(), "go", "build", "-o", executable, "./cmd/codeflux")
	compile.Dir = root
	if output, err := compile.CombinedOutput(); err != nil {
		t.Skipf("cannot build the executable in this environment: %v\n%s", err, output)
	}

	address := fmt.Sprintf("127.0.0.1:%d", freeLoopbackPort(t))
	ctx, cancel := context.WithCancel(context.Background())
	command := exec.CommandContext(ctx, executable,
		"start", "--no-browser",
		"--database", databasePath,
		"--address", address,
		"--assets", filepath.Join(root, ".artifacts", "frontend"),
		"--repository", repositoryPath,
	)
	output := &syncBuffer{}
	command.Stdout = output
	command.Stderr = output
	if err := command.Start(); err != nil {
		cancel()
		t.Fatalf("start the console: %v", err)
	}
	t.Cleanup(func() {
		cancel()
		_ = command.Wait()
	})

	url := "http://" + address + "/"
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(output.String(), "codeflux is running at") {
			return productionConsole{URL: url, Output: output.String}
		}
		if command.ProcessState != nil && command.ProcessState.Exited() {
			t.Fatalf("the console exited before serving:\n%s", output.String())
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the console never announced a URL:\n%s", output.String())
	return productionConsole{}
}

// projectRowLabels reads what each row actually says, name and counts
// together, which is what a person distinguishes them by.
func projectRowLabels(t *testing.T, page playwright.Page) []string {
	t.Helper()
	rows := page.Locator(`[data-component="project-row"]`)
	count, err := rows.Count()
	if err != nil {
		t.Fatal(err)
	}
	labels := make([]string, 0, count)
	for index := 0; index < count; index++ {
		text, textErr := rows.Nth(index).InnerText()
		if textErr != nil {
			t.Fatal(textErr)
		}
		labels = append(labels, strings.Join(strings.Fields(text), " "))
	}
	return labels
}

func waitForSelectedProject(page playwright.Page, projectID string) error {
	return page.Locator(
		`[data-component="project-row"][data-project-id="` + projectID +
			`"][data-selected="true"]`,
	).WaitFor(playwright.LocatorWaitForOptions{
		State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(30000),
	})
}

func clickProjectRow(page playwright.Page, projectID string) error {
	return page.Locator(
		`[data-component="project-row"][data-project-id="` + projectID + `"]`,
	).Click()
}
