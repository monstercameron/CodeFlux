package frontendtest

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// PIPE-147r. Every Playwright suite in this package is opt-in behind an
// environment variable, and for as long as no workflow set one, the rule that
// frontend changes are driven in a browser was enforced nowhere automatic. The
// suites skipped themselves and CI reported green -- the worst available
// combination, because it looks like coverage.
//
// .github/workflows/browser-pass.yml now sets the gates. These tests keep the
// workflow and the code from drifting apart, which is the only way the gap
// reopens: rename a constant, and the workflow keeps setting a variable
// nothing reads while every suite skips again.

// browserGateConstant matches a gate constant declaration: a name bound to a
// "CODEFLUX_RUN_SOMETHING" string.
var browserGateConstant = regexp.MustCompile(`"(CODEFLUX_RUN_[A-Z0-9_]+)"`)

func repositoryRootForGates(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("resolve repository root: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("repository root %q has no go.mod: %v", root, err)
	}
	return root
}

// declaredBrowserGates returns every CODEFLUX_RUN_* variable this package's
// tests actually gate themselves on, sorted.
func declaredBrowserGates(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatalf("read package directory: %v", err)
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".go") {
			continue
		}
		// Skip the scanner's own source. It spells an example gate name in a
		// comment, and counting that as a declaration makes this test demand
		// that the workflow set a variable nothing reads -- a false failure
		// produced by the search rather than by the code.
		if entry.Name() == "browser_workflow_gates_test.go" {
			continue
		}
		source, err := os.ReadFile(entry.Name())
		if err != nil {
			t.Fatalf("read %s: %v", entry.Name(), err)
		}
		for _, match := range browserGateConstant.FindAllStringSubmatch(string(source), -1) {
			seen[match[1]] = true
		}
	}
	gates := make([]string, 0, len(seen))
	for gate := range seen {
		gates = append(gates, gate)
	}
	sort.Strings(gates)
	return gates
}

// TestPIPE147r_TheBrowserWorkflowSetsEveryGateThisPackageReads is the durable
// half of the ticket. Adding a twelfth suite behind a new gate fails here
// until the workflow sets it, so a gate can never again be added and then
// quietly never run.
func TestPIPE147r_TheBrowserWorkflowSetsEveryGateThisPackageReads(t *testing.T) {
	root := repositoryRootForGates(t)
	workflowPath := filepath.Join(root, ".github", "workflows", "browser-pass.yml")
	workflow, err := os.ReadFile(workflowPath)
	if err != nil {
		t.Fatalf("read the browser workflow: %v", err)
	}
	gates := declaredBrowserGates(t)
	if len(gates) == 0 {
		t.Fatal("no CODEFLUX_RUN_* gate was found; the scan is broken, not the workflow")
	}
	for _, gate := range gates {
		if !strings.Contains(string(workflow), gate+": ") {
			t.Fatalf(
				"internal/frontendtest gates a suite on %s but .github/workflows/browser-pass.yml "+
					"does not set it; the suite will skip itself and the run will report green",
				gate,
			)
		}
	}
}

// TestPIPE147r_TheWorkflowAsksForScreenshotsAndUploadsThem holds the half of
// the ticket that a passing suite cannot establish. AGENTS.md rule 5 is
// explicit that a screenshot nobody opened is not evidence; a run that
// captures none gives nobody the chance.
func TestPIPE147r_TheWorkflowAsksForScreenshotsAndUploadsThem(t *testing.T) {
	root := repositoryRootForGates(t)
	workflow, err := os.ReadFile(filepath.Join(root, ".github", "workflows", "browser-pass.yml"))
	if err != nil {
		t.Fatalf("read the browser workflow: %v", err)
	}
	source := string(workflow)
	for _, required := range []struct{ fragment, why string }{
		{"CODEFLUX_CAPTURE_BROWSER_SCREENSHOTS", "without it the run captures images only on failure, so a green run uploads nothing"},
		{"upload-artifact", "captured images that are not uploaded cannot be opened by anybody"},
		{".artifacts/**/*.png", "the upload has to name the images"},
	} {
		if !strings.Contains(source, required.fragment) {
			t.Fatalf("browser-pass.yml no longer contains %q: %s", required.fragment, required.why)
		}
	}
}

// TestPIPE147r_CaptureEveryViewportIsReadFromTheEnvironment ties the workflow's
// variable to the code path it is supposed to switch on. Setting a variable
// nothing reads is the same silence in a different place.
func TestPIPE147r_CaptureEveryViewportIsReadFromTheEnvironment(t *testing.T) {
	root := repositoryRootForGates(t)
	command, err := os.ReadFile(filepath.Join(root, "cmd", "codeflux-dev", "frontend_browser.go"))
	if err != nil {
		t.Fatalf("read the browser command: %v", err)
	}
	source := string(command)
	if !strings.Contains(source, `"CODEFLUX_CAPTURE_BROWSER_SCREENSHOTS"`) {
		t.Fatal("codeflux-dev no longer reads CODEFLUX_CAPTURE_BROWSER_SCREENSHOTS")
	}
	if !strings.Contains(source, "CaptureEveryViewport:") {
		t.Fatal("the capture variable is read but never reaches frontendtest.Config")
	}
}
