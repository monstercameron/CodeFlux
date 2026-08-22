package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/frontendtest"
)

func TestBrowserCommandIsHonestlyUnavailableWithoutRunningFrontend(t *testing.T) {
	t.Setenv(frontendURLEnvironment, "")
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := runBrowserTests(
		context.Background(),
		&stdout,
		&stderr,
		commandInvocation{JSON: true, Root: t.TempDir()},
	)

	if code != exitUnavailable {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stdout.String(), `"status":"unavailable"`) ||
		!strings.Contains(stdout.String(), frontendURLEnvironment) {
		t.Fatalf("unavailable JSON=%q", stdout.String())
	}
}

func TestBrowserCommandRejectsNonLoopbackURLBeforeRunner(t *testing.T) {
	t.Setenv(frontendURLEnvironment, "https://example.com:443")
	original := runFrontendSuite
	runFrontendSuite = func(context.Context, frontendtest.Config) (frontendtest.Result, error) {
		t.Fatal("runner called for non-loopback URL")
		return frontendtest.Result{}, nil
	}
	t.Cleanup(func() {
		runFrontendSuite = original
	})
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := runBrowserTests(
		context.Background(),
		&stdout,
		&stderr,
		commandInvocation{Root: t.TempDir()},
	)

	if code != exitUsage || !strings.Contains(stderr.String(), "loopback") {
		t.Fatalf("exit=%d stderr=%q", code, stderr.String())
	}
}

func TestBrowserCommandReportsPassingMachineResult(t *testing.T) {
	t.Setenv(frontendURLEnvironment, "http://127.0.0.1:49152")
	original := runFrontendSuite
	runFrontendSuite = func(_ context.Context, config frontendtest.Config) (frontendtest.Result, error) {
		if config.BaseURL != os.Getenv(frontendURLEnvironment) {
			t.Fatalf("base URL=%q", config.BaseURL)
		}
		return frontendtest.Result{
			SchemaVersion: 1,
			Status:        "passed",
			BaseURL:       config.BaseURL,
			Checks:        []frontendtest.CheckResult{{ID: "fixture", Passed: true}},
		}, nil
	}
	t.Cleanup(func() {
		runFrontendSuite = original
	})
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := runBrowserTests(
		context.Background(),
		&stdout,
		&stderr,
		commandInvocation{JSON: true, Root: t.TempDir()},
	)

	if code != exitSuccess || !strings.Contains(stdout.String(), `"status":"passed"`) {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestBrowserCommandMapsMissingBrowserToUnavailable(t *testing.T) {
	t.Setenv(frontendURLEnvironment, "http://127.0.0.1:49152")
	original := runFrontendSuite
	runFrontendSuite = func(_ context.Context, config frontendtest.Config) (frontendtest.Result, error) {
		return frontendtest.Result{
			SchemaVersion: 1,
			Status:        "unavailable",
			BaseURL:       config.BaseURL,
		}, frontendtest.ErrBrowserUnavailable
	}
	t.Cleanup(func() {
		runFrontendSuite = original
	})
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	code := runBrowserTests(
		context.Background(),
		&stdout,
		&stderr,
		commandInvocation{JSON: true, Root: t.TempDir()},
	)

	if code != exitUnavailable || !strings.Contains(stdout.String(), `"status":"unavailable"`) {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

// TestPIPE147r_CaptureEnvironmentReachesTheSuiteConfig proves the workflow's
// variable actually changes what the run does. A variable set in CI that never
// reaches Config would leave the scheduled run capturing nothing on a green
// pass, which is the state PIPE-147r exists to end.
func TestPIPE147r_CaptureEnvironmentReachesTheSuiteConfig(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		value string
		want  bool
	}{
		{name: "unset stays failure-only", value: "", want: false},
		{name: "set captures every viewport", value: "1", want: true},
		// Any non-empty value opts in. The workflow sets "1"; a person
		// exporting "true" should not silently get the default back.
		{name: "any non-empty value opts in", value: "true", want: true},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(frontendURLEnvironment, "http://127.0.0.1:49152")
			t.Setenv(captureScreenshotsEnvironment, testCase.value)
			var captured bool
			original := runFrontendSuite
			runFrontendSuite = func(_ context.Context, config frontendtest.Config) (frontendtest.Result, error) {
				captured = config.CaptureEveryViewport
				return frontendtest.Result{
					SchemaVersion: 1,
					Status:        "passed",
					BaseURL:       config.BaseURL,
					Checks:        []frontendtest.CheckResult{{ID: "fixture", Passed: true}},
				}, nil
			}
			t.Cleanup(func() { runFrontendSuite = original })

			var stdout, stderr bytes.Buffer
			if code := runBrowserTests(
				context.Background(), &stdout, &stderr,
				commandInvocation{Root: t.TempDir()},
			); code != exitSuccess {
				t.Fatalf("exit=%d stderr=%q", code, stderr.String())
			}
			if captured != testCase.want {
				t.Fatalf("CaptureEveryViewport=%v, want %v for %s=%q",
					captured, testCase.want, captureScreenshotsEnvironment, testCase.value)
			}
		})
	}
}

// TestPIPE147r_APassingRunNamesTheScreenshotsItWrote closes the reporting half.
// AGENTS.md rule 5 says a screenshot nobody opened is not evidence, and a
// screenshot nobody was told about cannot be opened.
func TestPIPE147r_APassingRunNamesTheScreenshotsItWrote(t *testing.T) {
	t.Setenv(frontendURLEnvironment, "http://127.0.0.1:49152")
	original := runFrontendSuite
	runFrontendSuite = func(_ context.Context, config frontendtest.Config) (frontendtest.Result, error) {
		return frontendtest.Result{
			SchemaVersion: 1,
			Status:        "passed",
			BaseURL:       config.BaseURL,
			Checks:        []frontendtest.CheckResult{{ID: "fixture", Passed: true}},
			Screenshots: []string{
				"/artifacts/browser/viewport-wide.png",
				"/artifacts/browser/viewport-minimum.png",
			},
		}, nil
	}
	t.Cleanup(func() { runFrontendSuite = original })

	var stdout, stderr bytes.Buffer
	if code := runBrowserTests(
		context.Background(), &stdout, &stderr,
		commandInvocation{Root: t.TempDir()},
	); code != exitSuccess {
		t.Fatalf("exit=%d stderr=%q", code, stderr.String())
	}
	for _, expected := range []string{"viewport-wide.png", "viewport-minimum.png"} {
		if !strings.Contains(stdout.String(), expected) {
			t.Fatalf("a passing run did not name %s: %q", expected, stdout.String())
		}
	}
}
