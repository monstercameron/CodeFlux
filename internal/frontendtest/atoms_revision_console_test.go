package frontendtest

import (
	"context"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/storage"
	"github.com/mxschmitt/playwright-go"
)

// TestTheAtomsPageListsAtomsRatherThanTheirDocumentationRevisions drives the
// atoms page against a project whose atoms have been re-documented.
//
// It was written from what a live ladder database actually renders. That
// project holds four atoms and seven admitted documentation revisions, and the
// page drew SEVEN rows: one atom appeared three times with three different
// promises, another twice, and the header read "7 documented atoms". Every
// duplicate carried the same identity, so the three rows were not three atoms
// -- they were one atom's revision history presented as though it were the
// registry.
//
// Three separate wrong claims came out of that, each with its own check below:
// the count, the duplication, and -- the one that actually misinforms somebody
// -- the detail pane, which answered every duplicate row with the FIRST row's
// documentation. Clicking a row promising "sortedWordCounts takes
// map[string]int and returns []wordCount" showed "Order word frequency records
// consistently" instead.
//
// Re-documenting is seeded rather than driven through a run, for the reason
// FE-010 seeds artifacts: extraction into `atom_documentation_revisions`
// happens during a task, and driving one here would add a worker, a model and
// minutes to a test whose subject is a list view. The seeding goes through
// `atomdoc.AdmitSourceAtomDocumentation` and `CreateAtomDocumentationRevision`
// -- the same admission the product uses -- so the rows are the shape the
// product actually writes, not a hand-built approximation.
func TestTheAtomsPageListsAtomsRatherThanTheirDocumentationRevisions(t *testing.T) {
	if os.Getenv(productionConsoleEnvironment) == "" {
		t.Skipf("set %s=1 to run the end-to-end console suite", productionConsoleEnvironment)
	}
	repository := writeAtomFixtureRepository(t)
	fixture := seedReDocumentedAtom(t, repository)
	console := startAtomConsole(t, repository, fixture.DatabasePath)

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

	page, problems, _ := openConsolePage(t, browser, console.URL+"atoms")
	rows := page.Locator(`[data-component="atom-row"]`)
	if err := rows.First().WaitFor(playwright.LocatorWaitForOptions{
		State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(90000),
	}); err != nil {
		t.Fatalf("the atoms page never drew a row: %v\n%s",
			err, strings.Join(*problems, "\n"))
	}
	registered := page.Locator(`[data-component="atom-row"][data-atom-kind="registered"]`)
	if err := registered.First().WaitFor(playwright.LocatorWaitForOptions{
		State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(60000),
	}); err != nil {
		t.Fatalf("the seeded registered atom never appeared: %v\n%s",
			err, strings.Join(*problems, "\n"))
	}

	t.Run("NoAtomIsListedTwice", func(t *testing.T) {
		identities := registeredAtomRowIdentities(t, page)
		if len(identities) == 0 {
			t.Fatal("no registered atom rows were readable")
		}
		seen := map[string]int{}
		for _, identity := range identities {
			seen[identity]++
		}
		for identity, times := range seen {
			if times > 1 {
				t.Fatalf("atom %s is listed %d times; those are its documentation "+
					"revisions, not %d atoms", identity, times, times)
			}
		}
	})

	t.Run("TheRowShowsTheCurrentDocumentationNotASupersededOne", func(t *testing.T) {
		// The re-documented atom must promise what it promises NOW. The
		// superseded text is still in the database and must not be what a
		// person reads: presenting a superseded promise as current is worse
		// than presenting none, because nothing marks it as history.
		body, err := page.Locator(`[data-component="atom-list"]`).InnerText()
		if err != nil {
			t.Fatal(err)
		}
		flat := strings.Join(strings.Fields(body), " ")
		if !strings.Contains(flat, currentPurposeMarker) {
			t.Fatalf("the list does not show the current documentation (%q):\n%s",
				currentPurposeMarker, flat)
		}
		if strings.Contains(flat, supersededPurposeMarker) {
			t.Fatalf("the list still shows superseded documentation (%q):\n%s",
				supersededPurposeMarker, flat)
		}
	})

	t.Run("TheCountIsOfAtomsNotOfRevisions", func(t *testing.T) {
		drawn, err := rows.Count()
		if err != nil {
			t.Fatal(err)
		}
		summary, err := page.Locator(`[data-component="atom-collection-shell"]`).InnerText()
		if err != nil {
			t.Fatal(err)
		}
		flat := strings.Join(strings.Fields(summary), " ")
		// A count taken from revisions reads "N documented atoms" for fewer
		// than N atoms, which is a number somebody acts on.
		if !strings.Contains(flat, fmt.Sprintf("%d documented atom", drawn)) {
			t.Fatalf("the header does not agree with the %d rows drawn; header "+
				"text was:\n%s", drawn, flat)
		}
	})

	t.Run("SelectingARowShowsThatRow", func(t *testing.T) {
		// The failure this replaces: several rows shared one identity, so the
		// detail lookup matched the first every time and the others answered
		// with somebody else's documentation. Every registered row is checked,
		// because a lookup returning the first match is right for the first row
		// by accident.
		count, err := registered.Count()
		if err != nil {
			t.Fatal(err)
		}
		detail := page.Locator(`[data-component="atom-detail"]`)
		for index := 0; index < count; index++ {
			row := registered.Nth(index)
			promise, promiseErr := row.Locator(`[data-component="atom-match"]`).InnerText()
			if promiseErr != nil {
				t.Fatal(promiseErr)
			}
			promise = strings.TrimSpace(strings.TrimPrefix(
				strings.Join(strings.Fields(promise), " "), "PROMISES "))
			if err := row.Click(); err != nil {
				t.Fatalf("click registered row %d: %v", index, err)
			}
			if err := detail.WaitFor(playwright.LocatorWaitForOptions{
				State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(15000),
			}); err != nil {
				t.Fatalf("the detail pane never appeared for row %d: %v", index, err)
			}
			// The pane is asynchronous for a registered atom -- it fetches the
			// full documentation rather than reusing the row's one field -- so
			// it is read until it settles rather than once. Reading immediately
			// catches "Reading the declaration" and asserts against a loading
			// state, which is a flaky test rather than a real failure.
			flat := waitForDetailText(t, detail, promise)
			if promise != "" && !strings.Contains(flat, promise) {
				t.Fatalf("registered row %d promises %q and the detail pane shows:\n%s",
					index, promise, flat)
			}
		}
	})

	t.Run("ClickingAnAtomShowsItsWholeDocumentation", func(t *testing.T) {
		// Reported from the running console: "the atom code and metadata
		// doesn't exist". It did exist -- all nineteen schema fields are
		// persisted -- and the detail pane showed exactly one of them, because
		// the listing carries a purpose only and nothing ever asked for the
		// rest.
		if err := registered.First().Click(); err != nil {
			t.Fatal(err)
		}
		detail := page.Locator(`[data-component="atom-detail"]`)
		// Lower-cased throughout: the rendered text is uppercased by CSS, so a
		// case-sensitive comparison would fail against text that is on screen.
		shown := strings.ToLower(waitForDetailText(t, detail, "Failure semantics"))
		// The fixture documents every schema-v1 field, so a pane showing only
		// Purpose is showing one of nineteen.
		for _, label := range []string{
			"purpose", "use when", "do not use when", "semantics",
			"inputs", "outputs", "preconditions", "postconditions",
			"effects", "failure semantics", "determinism",
			"idempotency and retry", "security and privacy",
			"complexity and limits", "examples", "verification",
			"retrieval concepts",
		} {
			if !strings.Contains(shown, label) {
				t.Fatalf("the detail pane does not show the %q field; a pane "+
					"showing one documented field of nineteen is what made the "+
					"documentation look absent:\n%s", label, shown)
			}
		}
	})

	t.Run("ClickingAnAtomShowsWhereItsDocumentationCameFrom", func(t *testing.T) {
		// The other half of the same report: no metadata. A registered atom has
		// no file and no declaration, so the pane drew "Package / File /
		// Declaration" with nothing beside any of them -- which reads as a
		// surface that failed to load rather than one with nothing to say --
		// while the revision, the authoring mode, the repository revision it
		// was read at and its hashes sat unshown in the database.
		detail := page.Locator(`[data-component="atom-detail"]`)
		flat := strings.ToLower(waitForDetailText(
			t, detail, "Where this documentation came from"))
		for _, label := range []string{
			"authoring", "schema version", "read at repository revision",
			"documentation revision", "contract hash", "validation status",
		} {
			if !strings.Contains(flat, label) {
				t.Fatalf("the provenance section omits %q:\n%s", label, flat)
			}
		}
		// And it does NOT draw the empty file location a registered atom has no
		// answer for. Lower-cased, because the heading renders as "WHERE IT
		// LIVES" -- a case-sensitive check here passed against a section that
		// was present, which is a test that proves nothing.
		if strings.Contains(flat, "where it lives") {
			t.Fatalf("a registered atom, which no file declares, still draws a "+
				"file location section:\n%s", flat)
		}
	})

	t.Run("AnUnnamedAtomSaysSoRatherThanWearingItsIdentityAsAName", func(t *testing.T) {
		// The seeded atom has documentation and no name, which is the state the
		// whole ladder is in (LAD-002: nothing reaches the name registry). The
		// client's own comment says such an atom is "shown by its identity and
		// said to be unnamed, rather than silently given the identity as a
		// name" -- so the surface must actually say it.
		first := registered.First()
		text, err := first.InnerText()
		if err != nil {
			t.Fatal(err)
		}
		flat := strings.Join(strings.Fields(text), " ")
		if !strings.Contains(flat, seededAtomIdentity(t, fixture)) {
			t.Fatalf("an unnamed atom does not show its identity:\n%s", flat)
		}
		if !strings.Contains(strings.ToLower(flat), "unnamed") {
			t.Fatalf("an unnamed atom is presented as though its identity were "+
				"a name, with nothing saying otherwise:\n%s", flat)
		}

		// And the detail pane explains it WITHOUT calling the atom refused.
		//
		// The first attempt at this reused the refusal block, which printed
		// "This directive was refused" over a perfectly good admitted atom --
		// a worse error than the one being corrected, and one only a browser
		// showed. This check is what keeps it out.
		if err := first.Click(); err != nil {
			t.Fatalf("open the unnamed atom: %v", err)
		}
		detail := page.Locator(`[data-component="atom-detail"]`)
		if err := detail.WaitFor(playwright.LocatorWaitForOptions{
			State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(15000),
		}); err != nil {
			t.Fatal(err)
		}
		shown, err := detail.InnerText()
		if err != nil {
			t.Fatal(err)
		}
		explanation := strings.Join(strings.Fields(shown), " ")
		if !strings.Contains(explanation, "This atom has no name") {
			t.Fatalf("the detail pane does not explain the missing name:\n%s",
				explanation)
		}
		if strings.Contains(explanation, "This directive was refused") {
			t.Fatalf("an admitted atom is reported as refused because it has no "+
				"name:\n%s", explanation)
		}
	})
}

const (
	// The two purposes differ in their opening sentence, which is the one
	// documentation field this surface renders, so the rendered row is what
	// tells the two revisions apart.
	supersededPurposeMarker = "Hold scarce stock for one checkout session"
	currentPurposeMarker    = "Reserve one unit of stock for a single checkout"
)

// reDocumentedAtomFixture is a database holding one atom with two admitted
// documentation revisions.
type reDocumentedAtomFixture struct {
	DatabasePath string
	ProjectID    domain.ProjectID
	AtomID       domain.AtomID
}

func seededAtomIdentity(t *testing.T, fixture reDocumentedAtomFixture) string {
	t.Helper()
	return fixture.AtomID.String()
}

// seedReDocumentedAtom writes one atom's documentation twice, the way a
// refinement attempt re-documents its own output.
func seedReDocumentedAtom(t *testing.T, repositoryPath string) reDocumentedAtomFixture {
	t.Helper()
	ctx := context.Background()
	// Not t.TempDir: the console process holds this file open, and on Windows
	// a directory holding an open file cannot be removed, so the automatic
	// cleanup would fail the test for an unrelated reason.
	root, err := os.MkdirTemp("", "atoms-revisions-*")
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
		ApplicationVersion: "atoms-revision-console",
		BackupDirectory:    filepath.Join(root, "backups"),
	}); err != nil {
		t.Fatal(err)
	}
	repositories, err := storage.NewRepositories(database, nil)
	if err != nil {
		t.Fatal(err)
	}

	atomID, err := domain.NewAtomID()
	if err != nil {
		t.Fatal(err)
	}
	// The project the console will bind to is the one it bootstraps for the
	// repository it is started against, so the revisions are written into that
	// same project after it exists.
	fixture := reDocumentedAtomFixture{DatabasePath: path, AtomID: atomID}
	return seedRevisionsIntoConsoleProject(t, ctx, repositories, database, fixture, repositoryPath)
}

// seedRevisionsIntoConsoleProject writes both revisions into the project the
// console will open, then closes the database so the console can lock it.
func seedRevisionsIntoConsoleProject(
	t *testing.T,
	ctx context.Context,
	repositories *storage.Repositories,
	database *storage.Database,
	fixture reDocumentedAtomFixture,
	repositoryPath string,
) reDocumentedAtomFixture {
	t.Helper()
	// The console bootstraps its own project when it opens the repository, and
	// this seeding runs first, so the project is made here under the same
	// canonical path the console will be started against. EnsureLocalBootstrap
	// is idempotent on that path, so the console finds this project rather
	// than minting a second one.
	// The path is resolved the way the coordinator resolves it, because
	// EnsureLocalBootstrap keys on the canonical path: seeding under an
	// unresolved path and starting under a resolved one would bootstrap two
	// projects, and the revisions would belong to the one nobody opens.
	resolved, err := filepath.EvalSymlinks(repositoryPath)
	if err != nil {
		t.Fatal(err)
	}
	scope, err := repositories.EnsureLocalBootstrap(
		ctx, resolved, strings.Repeat("a", 40), "atoms")
	if err != nil {
		t.Fatal(err)
	}
	fixture.ProjectID = scope.ProjectID

	for index, source := range []string{
		atomFixtureRevisionOneSource, atomFixtureRevisionTwoSource,
	} {
		revision := admittedRevisionFromSource(t, source, fixture.AtomID, uint32(index)+1)
		if _, err := repositories.CreateAtomDocumentationRevision(
			ctx, storage.CreateAtomDocumentationRevision{
				ProjectID: fixture.ProjectID, Revision: revision,
			}); err != nil {
			t.Fatalf("seed revision %d: %v", index+1, err)
		}
		// Distinct creation instants, so "the newest revision" is a question
		// with an answer. Two rows written in the same microsecond would make
		// the ordering a coin toss and the test flaky for a reason unrelated
		// to what it checks.
		time.Sleep(2 * time.Millisecond)
	}
	if err := database.Close(ctx); err != nil {
		t.Fatal(err)
	}
	return fixture
}

// admittedRevisionFromSource admits one documented declaration through the
// product's own admission path.
func admittedRevisionFromSource(
	t *testing.T,
	source string,
	atomID domain.AtomID,
	versionNumber uint32,
) atomdoc.DocumentationRevision {
	t.Helper()
	fileSet := token.NewFileSet()
	parsed, err := parser.ParseFile(fileSet, "fixture.go", source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse the fixture source: %v", err)
	}
	candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, parsed)
	if err != nil {
		t.Fatalf("locate atom candidates: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("the fixture declares %d atom candidates, want exactly 1", len(candidates))
	}
	atomVersion, err := atomdoc.NewAtomVersionID(atomID, versionNumber)
	if err != nil {
		t.Fatal(err)
	}
	contractHash, err := atomdoc.ParseContractHash(
		strings.Repeat(fmt.Sprintf("%d", versionNumber%10), 64))
	if err != nil {
		t.Fatal(err)
	}
	pipeline, err := redact.NewPipeline(nil, redact.Limits{
		MaximumInputBytes: 32 * 1024, MaximumOutputBytes: 16 * 1024,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pipeline.Close)

	result, err := atomdoc.AdmitSourceAtomDocumentation(
		context.Background(), atomdoc.SourceAdmissionInput{
			Candidate:                candidates[0],
			AtomID:                   atomID,
			AtomVersion:              atomVersion,
			SourceRepositoryRevision: strings.Repeat("f", 40),
			ContractHash:             contractHash,
			RedactionPipeline:        pipeline,
		})
	if err != nil {
		t.Fatalf("admit the fixture documentation: %v", err)
	}
	if result.Status != atomdoc.AdmissionStatusAdmitted || result.Revision == nil {
		t.Fatalf("the fixture documentation was not admitted: %#v", result)
	}
	return *result.Revision
}

// registeredAtomRowIdentities reads the identity each registered row claims.
//
// Only registered rows: the page also lists declarations read from the working
// tree, and those legitimately share nothing with this check.
func registeredAtomRowIdentities(t *testing.T, page playwright.Page) []string {
	t.Helper()
	rows := page.Locator(`[data-component="atom-row"][data-atom-kind="registered"]`)
	count, err := rows.Count()
	if err != nil {
		t.Fatal(err)
	}
	identities := make([]string, 0, count)
	for index := 0; index < count; index++ {
		identity, identityErr := rows.Nth(index).GetAttribute("data-atom-identity")
		if identityErr != nil {
			t.Fatal(identityErr)
		}
		identities = append(identities, identity)
	}
	return identities
}

// atomConsole is one running console plus the means to stop it.
type atomConsole struct {
	URL  string
	stop func()
}

// startAtomConsole runs the real executable against one repository and one
// named database, so a caller can seed the database first.
//
// startProductionConsoleForRepository always uses a fresh temporary database,
// which is the single-revision shape this test exists to stop testing against.
func startAtomConsole(t *testing.T, repositoryPath, databasePath string) atomConsole {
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
	console := atomConsole{
		URL: "http://" + address + "/",
		stop: func() {
			cancel()
			_ = command.Wait()
		},
	}
	t.Cleanup(console.stop)

	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(output.String(), "codeflux is running at") {
			return console
		}
		if command.ProcessState != nil && command.ProcessState.Exited() {
			t.Fatalf("the console exited before serving:\n%s", output.String())
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the console never announced a URL:\n%s", output.String())
	return atomConsole{}
}

// The two revisions of one declaration. They differ only in their
// documentation, which is what a refinement attempt changes about its own
// output, and the opening Purpose sentence is the field the row renders.
const atomFixtureRevisionOneSource = `package inventory

// ReserveStockUntilCheckoutExpires holds stock for one checkout session.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Hold scarce stock for one checkout session so two shoppers cannot both
//     complete a sale for the same physical unit.
//   Use when:
//     A checkout session has a stable identity and needs a short-lived hold.
//   Do not use when:
//     The caller wants a permanent stock decrement.
//   Semantics:
//     Reserves the requested count atomically against available stock.
//   Inputs:
//     - session: the checkout session the hold belongs to.
//     - count: how many units to hold.
//     - available: how many units the ledger currently has free.
//   Outputs:
//     - error: nil when the hold was taken.
//   Preconditions:
//     - The session identity is stable for the life of the hold.
//   Postconditions:
//     - On success the requested count is unavailable to other sessions.
//   Effects:
//     None: pure atom.
//   Failure semantics:
//     - Refuses a count larger than what is available. Safe to retry.
//   Determinism:
//     - The same arguments always produce the same answer.
//   Idempotency and retry:
//     - Safe to retry with the same session and count.
//   Reconciliation and compensation:
//     None: a refused hold has no effect to undo.
//   Security and privacy:
//     - Reads no credential and records no session content.
//   Dependencies and bindings:
//     Reads the caller-supplied availability figure and binds to no service.
//   Complexity and limits:
//     - Constant time; no allocation.
//   Examples:
//     - Holding two units when three are available succeeds.
//   Verification:
//     TestReserveStockRefusesMoreThanAvailable covers the refusal path.
//   Retrieval concepts:
//     stock reservation, checkout hold, oversell prevention.
func ReserveStockUntilCheckoutExpires(session string, count int, available int) error {
	return nil
}
`

const atomFixtureRevisionTwoSource = `package inventory

// ReserveStockUntilCheckoutExpires holds stock for one checkout session.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Reserve one unit of stock for a single checkout session and release it
//     when that session's hold expires.
//   Use when:
//     A checkout session has a stable identity and needs a short-lived hold.
//   Do not use when:
//     The caller wants a permanent stock decrement.
//   Semantics:
//     Reserves the requested count atomically against available stock.
//   Inputs:
//     - session: the checkout session the hold belongs to.
//     - count: how many units to hold.
//     - available: how many units the ledger currently has free.
//   Outputs:
//     - error: nil when the hold was taken.
//   Preconditions:
//     - The session identity is stable for the life of the hold.
//   Postconditions:
//     - On success the requested count is unavailable to other sessions.
//   Effects:
//     None: pure atom.
//   Failure semantics:
//     - Refuses a count larger than what is available. Safe to retry.
//   Determinism:
//     - The same arguments always produce the same answer.
//   Idempotency and retry:
//     - Safe to retry with the same session and count.
//   Reconciliation and compensation:
//     None: a refused hold has no effect to undo.
//   Security and privacy:
//     - Reads no credential and records no session content.
//   Dependencies and bindings:
//     Reads the caller-supplied availability figure and binds to no service.
//   Complexity and limits:
//     - Constant time; no allocation.
//   Examples:
//     - Holding two units when three are available succeeds.
//   Verification:
//     TestReserveStockRefusesMoreThanAvailable covers the refusal path.
//   Retrieval concepts:
//     stock reservation, checkout hold, oversell prevention.
func ReserveStockUntilCheckoutExpires(session string, count int, available int) error {
	return nil
}
`

// waitForDetailText reads the detail pane until it carries what is expected, or
// until it stops changing.
//
// The pane became asynchronous for a registered atom the moment it started
// fetching the full documentation instead of reusing the row's single field.
// Reading it once catches the loading state and turns a real assertion into a
// flaky one; failing on a timeout with the settled text is what makes a genuine
// regression readable.
func waitForDetailText(t *testing.T, detail playwright.Locator, expected string) string {
	t.Helper()
	var last string
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		text, err := detail.InnerText()
		if err != nil {
			t.Fatal(err)
		}
		last = strings.Join(strings.Fields(text), " ")
		// Case-insensitive. Section headings are uppercased by CSS and
		// InnerText returns what is RENDERED, so an exact-case wait times out
		// on text that is plainly on the page -- and, worse, a case-sensitive
		// "this must NOT be present" assertion passes against a heading that
		// is present, testing nothing at all.
		if expected == "" ||
			strings.Contains(strings.ToLower(last), strings.ToLower(expected)) {
			return last
		}
		time.Sleep(150 * time.Millisecond)
	}
	return last
}
