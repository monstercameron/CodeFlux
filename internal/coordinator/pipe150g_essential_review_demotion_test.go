//go:build integration

package coordinator

import (
	"context"
	"strings"
	"testing"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
	"codeflux.dev/codeflux/internal/transport"
)

// TestPIPE150g_EssentialModeCarriesReviewFindingsWithoutSpendingARevision is
// the discriminating case for PIPE-150g: the adversarial review is the one
// send-back source outside outstandingWork, so PIPE-149aa's essential-mode
// early return never covered it — pass 30 of rung 151 had a byte-perfect
// program sent back at minute 30 of its 32 for one mutation-coverage test,
// and the demanded revision consumed the cap. Under essential-only
// refinement the review must still RUN (PIPE-102: a setting may scale the
// critic, not delete it) and its findings must still be recorded — but as
// carried advisories, without demanding a revision the window cannot afford.
func TestPIPE150g_EssentialModeCarriesReviewFindingsWithoutSpendingARevision(t *testing.T) {
	t.Setenv(refinementModeEnvironment, "essential")

	// The planted flaw is a SWALLOWED ERROR, not the PIPE-102 fixture's lone
	// package-level variable: PIPE-094's judge demotes a lone hygiene
	// anti-pattern against routine-risk work to an advisory on its own, and
	// this test needs a finding the judge REQUIRES, so that the demotion
	// being proven is PIPE-150g's and not the judge's.
	const requirement = "Create pkg/work/work.go and pkg/work/work_test.go so that Greet returns hello."
	const source = "package work\n\nimport \"os\"\n\n" +
		"// load reads the configured greeting, which can fail.\n" +
		"func load() ([]byte, error) {\n\treturn os.ReadFile(\"greeting.txt\")\n}\n\n" +
		"// Greet returns the greeting this program exists to produce.\n" +
		"func Greet() string {\n" +
		"\tdata, _ := load()\n" +
		"\tif len(data) > 0 {\n\t\treturn string(data)\n\t}\n" +
		"\treturn \"hello\"\n}\n"
	const test = "package work\n\nimport \"testing\"\n\n" +
		"func TestGreet(t *testing.T) {\n" +
		"\tif Greet() != \"hello\" {\n\t\tt.Fatalf(\"Greet() = %q\", Greet())\n\t}\n}\n"

	model := &stubbornlyFlawedModel{
		sourcePath: "pkg/work/work.go", sourceBody: source,
		testPath: "pkg/work/work_test.go", testBody: test,
	}
	engine := startEngineFixtureWithSettings(t, ApplicationOptions{
		AgentModelFactory: func(string) (agentloop.FixedModel, error) {
			return model, nil
		},
	}, pipeline.DefaultSettings())
	ctx := context.Background()

	requestID := engine.request(t, requirement)
	created, err := engine.lifecycle.CreateTaskFromRequirement(ctx, transport.CreateTaskCommand{
		ThreadID:                 engine.threadID,
		RequestMessageID:         &requestID,
		Requirement:              requirement,
		TaskClass:                string(fingerprint.TaskClassFeature),
		RepositoryRevision:       strings.Repeat("1", 40),
		BaselineModelRevision:    "scripted-provider-fixture",
		ToolConfigurationVersion: "tools-v1",
		ValidationProfileVersion: "profile-v1",
		AffectedPackages:         []string{"pkg/work"},
		IdempotencyKey:           "engine-essential-review-demotion",
	})
	if err != nil {
		t.Fatalf("intake refused the requirement: %v", err)
	}
	readyRevision := driveTaskToReady(t, engine.repositories, created.TaskID, created.Revision)
	preflight, err := engine.application.TaskPreflightService().BindExecution(
		ctx, created.TaskID, readyRevision,
		ForecastedTask{
			Policy:   storage.ExecutionPolicyRevision{Revision: created.PolicyRevision},
			Forecast: storage.EffortForecastRevision{Revision: created.ForecastRevision},
		},
		"engine-essential-review-demotion-bind",
	)
	if err != nil {
		t.Fatalf("binding the approved preflight failed: %v", err)
	}
	if _, err := engine.lifecycle.StartPreparedTask(ctx, transport.StartTaskCommand{
		TaskID:            created.TaskID,
		ExpectedRevision:  readyRevision,
		PreflightRevision: preflight.Revision,
		IdempotencyKey:    "engine-essential-review-demotion-start",
	}); err != nil {
		t.Fatalf("starting the approved task failed: %v", err)
	}
	engine.waitFor(t, "the run to finish or stop for a decision", func() bool {
		narration := engine.narration()
		return strings.Contains(narration, "Finished:") ||
			strings.Contains(narration, "moving to")
	})
	narration := engine.narration()
	t.Logf("the run reported:\n%s", narration)
	// The review ran and found something — essential mode did not delete the
	// critic, which is the PIPE-102 line this change must not cross.
	if !strings.Contains(narration, "essential mode carries them as advisories") {
		t.Fatalf("essential mode did not demote the review's findings to "+
			"carried advisories — either the review never ran, found "+
			"nothing, or still demanded a revision:\n%s", narration)
	}
	// And no revision was demanded for them: the strict path's send-back
	// message must be absent.
	if strings.Contains(narration, "going back for them") {
		t.Fatalf("essential mode still spent a revision on the review's "+
			"findings:\n%s", narration)
	}
}
