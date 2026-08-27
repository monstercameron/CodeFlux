package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/coordinator"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/providers"
	"codeflux.dev/codeflux/internal/storage"
)

// liveSmokeFixtureIdentity is what buildLiveSmokeTaskRunFixture captures out
// of one real, offline `run-live` invocation: a genuine task+run+project+
// repository quadruple durably persisted in real SQLite, with no network
// call and no spend (liveTestProvider/liveTestCredentialStore are the same
// offline fakes TestRunLiveGateExecutesOneAttributedContentFreeSmoke already
// uses). This is the database-backed fixture PIPE-139cn/PIPE-139ds ask for,
// built from the repository's own already-reviewed machinery rather than
// raw SQL cmd/codeflux-dev cannot reach (internal/storage's fields are
// private across the package boundary) or a hand-rolled fake.
type liveSmokeFixtureIdentity struct {
	TaskID       domain.TaskID
	RunID        domain.RunID
	ProjectID    domain.ProjectID
	RepositoryID domain.RepositoryID
}

// buildLiveSmokeTaskRunFixture drives one real, offline run-live invocation
// against databasePath and returns the task/run/project/repository it
// durably created. tag distinguishes the credential reference across
// multiple calls against the same database so each call mints its own task
// (the live gate's idempotency key is otherwise random per call regardless,
// but a distinct tag keeps failures readable).
func buildLiveSmokeTaskRunFixture(t *testing.T, databasePath, tag string) liveSmokeFixtureIdentity {
	t.Helper()
	var stdout, stderr bytes.Buffer
	var identity liveSmokeFixtureIdentity
	code := runLiveGateWithRuntime(
		context.Background(), &stdout, &stderr,
		commandInvocation{
			JSON: true, Provider: "openai",
			// Model/ModelRevision feed liveRequestHash, which does not fold
			// in CredentialRef -- two fixtures sharing a model+revision would
			// hash identically and collide on the request's content-derived
			// identity, so each tag gets its own. CredentialRef, in
			// contrast, must stay FIXED across every call against the same
			// database: PrepareLiveProviderSmokeRequest binds one openai
			// provider row to exactly one credential reference and refuses
			// ("provider is already bound to a different credential
			// reference") a second call naming a different one -- found by
			// running this fixture with a per-tag CredentialRef first.
			Model: "fixture-model-" + tag, ModelRevision: "fixture-revision-" + tag,
			CredentialRef: "os://openai/two-run-fixture",
			Database:      databasePath,
		},
		liveRuntime{
			credentialStore: liveTestCredentialStore{secret: []byte("test-secret-never-print")},
			pricing:         liveKnownPricing(time.Now()),
			providerFactory: func(
				_ *coordinator.ProviderCredentialSource,
				fixture storage.LiveProviderSmokeRequest,
				model providers.ModelIdentity,
				_ providers.ModelCapabilities,
			) (providers.ModelProvider, error) {
				identity = liveSmokeFixtureIdentity{
					TaskID: fixture.TaskID, RunID: fixture.RunID,
					ProjectID: fixture.ProjectID, RepositoryID: fixture.RepositoryID,
				}
				usage := providers.Usage{Known: true, Source: providers.UsageSourceProvider, InputTokens: 5, OutputTokens: 1}
				return &liveTestProvider{
					identity: model.Provider,
					events: []providers.StreamEvent{
						{Sequence: 1, Kind: providers.StreamEventMetadata, Metadata: &providers.RedactedProviderMetadata{
							RequestID: fixture.Request.ID.String(), ResponseID: "fixture-response-" + tag,
							Fields: map[string]string{"request_status": "accepted"},
						}},
						{Sequence: 2, Kind: providers.StreamEventTextDelta, Text: "OK"},
						{Sequence: 3, Kind: providers.StreamEventUsage, Usage: &usage},
						{Sequence: 4, Kind: providers.StreamEventFinal, Final: &providers.FinalResponse{
							Identity: model, StopReason: providers.StopReasonCompleted, Usage: usage,
							Metadata: providers.RedactedProviderMetadata{
								RequestID: fixture.Request.ID.String(), ResponseID: "fixture-response-" + tag,
								Fields: map[string]string{"request_status": "accepted"},
							},
							PartialEffect: providers.PartialEffectEvidence{ProviderAck: true, StreamedOutput: true, LastSequence: 3},
						}},
					},
				}, nil
			},
			now: time.Now,
		},
	)
	if code != exitSuccess {
		t.Fatalf("build live-smoke fixture %q: run-live exit = %d, stdout=%q stderr=%q", tag, code, stdout.String(), stderr.String())
	}
	if identity.TaskID.IsZero() || identity.RunID.IsZero() {
		t.Fatalf("build live-smoke fixture %q: provider factory never ran; stdout=%q", tag, stdout.String())
	}
	return identity
}

// openReportTestRepositories opens the same real, already-migrated database
// buildLiveSmokeTaskRunFixture just wrote to, with an explicit clock the
// test controls -- used below to force genuinely tied
// recorded_at_unix_micros values, the scenario the DESC-only ORDER BY this
// package's Inspect layer used to get wrong (see
// TestPIPE139cn_AttemptTransitionInspectionOrdersEqualTimestampsDeterministically
// in internal/storage for the direct proof of that fix).
func openReportTestRepositories(t *testing.T, databasePath string, clock func() time.Time) *storage.Repositories {
	t.Helper()
	database, err := storage.Open(context.Background(), storage.OpenOptions{Path: databasePath})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := database.Close(closeCtx); err != nil {
			t.Errorf("close report test database: %v", err)
		}
	})
	repositories, err := storage.NewRepositories(database, clock)
	if err != nil {
		t.Fatal(err)
	}
	return repositories
}

// mustOpenReportFixtureEpisode opens a real episode for one live-smoke
// fixture's task via the exported OpenEpisode path, the only door
// cmd/codeflux-dev has into the episodes table.
func mustOpenReportFixtureEpisode(t *testing.T, repositories *storage.Repositories, fixture liveSmokeFixtureIdentity, label string) storage.Episode {
	t.Helper()
	episodeID, err := domain.NewEpisodeID()
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256([]byte("run-report-fixture-" + label))
	episode, err := repositories.OpenEpisode(context.Background(), storage.OpenEpisode{
		ID: episodeID, ProjectID: fixture.ProjectID, RepositoryID: fixture.RepositoryID, TaskID: fixture.TaskID,
		Attempt: 1, FingerprintSchemaVersion: 1, FingerprintHash: hex.EncodeToString(digest[:]),
		StartingRevision: "deadbeefcafefeed", IdempotencyKey: "episode-open-" + label,
	})
	if err != nil {
		t.Fatal(err)
	}
	return episode
}

// TestPIPE139cn_RunReportAssemblyIsolatesTwoRealRuns builds two genuinely
// separate task/run pairs in ONE real SQLite database (PIPE-139ds's
// "database-backed two-run fixtures"), attaches distinctly-labelled attempt
// transitions to each, and proves loadRunReportData for one run's task never
// surfaces the other's facts. Every existing unit test for writeRunReport
// hands it an already-assembled runReportData literal; none of them can
// prove isolation, because isolation is a property of the SQL Inspect scope
// loadRunReportData relies on, not of the renderer.
func TestPIPE139cn_RunReportAssemblyIsolatesTwoRealRuns(t *testing.T) {
	ctx := context.Background()
	databasePath := t.TempDir() + "/two-run-isolation.sqlite3"

	runA := buildLiveSmokeTaskRunFixture(t, databasePath, "a")
	runB := buildLiveSmokeTaskRunFixture(t, databasePath, "b")
	if runA.TaskID == runB.TaskID || runA.RunID == runB.RunID {
		t.Fatalf("fixtures were not independent: A=%#v B=%#v", runA, runB)
	}

	repositories := openReportTestRepositories(t, databasePath, time.Now)
	episodeA := mustOpenReportFixtureEpisode(t, repositories, runA, "run-a")
	episodeB := mustOpenReportFixtureEpisode(t, repositories, runB, "run-b")

	failure := "isolation fixture failure"
	for attempt := uint64(1); attempt <= 3; attempt++ {
		if _, err := repositories.RecordEpisodeAttemptTransition(ctx, storage.RecordEpisodeAttemptTransition{
			ID: fmt.Sprintf("transition-a-%d", attempt), EpisodeID: episodeA.ID, Attempt: attempt,
			Gate: fmt.Sprintf("gate-A-%d", attempt), NormalizedFailure: &failure,
			Rung: "gpt-5.6-luna/standard", Outcome: storage.EpisodeAttemptOutcomeSentBack,
			IdempotencyKey: fmt.Sprintf("transition-a-%d-key", attempt),
		}); err != nil {
			t.Fatal(err)
		}
	}
	for attempt := uint64(1); attempt <= 2; attempt++ {
		if _, err := repositories.RecordEpisodeAttemptTransition(ctx, storage.RecordEpisodeAttemptTransition{
			ID: fmt.Sprintf("transition-b-%d", attempt), EpisodeID: episodeB.ID, Attempt: attempt,
			Gate: fmt.Sprintf("gate-B-%d", attempt), NormalizedFailure: &failure,
			Rung: "gpt-5.6-luna/standard", Outcome: storage.EpisodeAttemptOutcomeSentBack,
			IdempotencyKey: fmt.Sprintf("transition-b-%d-key", attempt),
		}); err != nil {
			t.Fatal(err)
		}
	}

	dataA, err := loadRunReportData(ctx, repositories, databasePath, runA.TaskID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(dataA.Transitions) != 3 {
		t.Fatalf("run A transitions = %d, want 3: %#v", len(dataA.Transitions), dataA.Transitions)
	}
	for _, transition := range dataA.Transitions {
		if !strings.HasPrefix(transition.Gate, "gate-A-") {
			t.Fatalf("run A report leaked a foreign transition: %#v", transition)
		}
	}

	dataB, err := loadRunReportData(ctx, repositories, databasePath, runB.TaskID.String())
	if err != nil {
		t.Fatal(err)
	}
	if len(dataB.Transitions) != 2 {
		t.Fatalf("run B transitions = %d, want 2: %#v", len(dataB.Transitions), dataB.Transitions)
	}
	for _, transition := range dataB.Transitions {
		if !strings.HasPrefix(transition.Gate, "gate-B-") {
			t.Fatalf("run B report leaked a foreign transition: %#v", transition)
		}
	}

	// Render both and cross-check the rendered text too, not only the typed
	// struct: a renderer bug could still leak one run's text into the other's
	// report even with correctly isolated data.
	var reportA, reportB bytes.Buffer
	if err := writeRunReport(context.Background(), &reportA, dataA, reportLayers{Full: true}, nil); err != nil {
		t.Fatal(err)
	}
	if err := writeRunReport(context.Background(), &reportB, dataB, reportLayers{Full: true}, nil); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(reportA.String(), "gate-B-") {
		t.Fatalf("rendered run-A report leaked run B's gate:\n%s", reportA.String())
	}
	if strings.Contains(reportB.String(), "gate-A-") {
		t.Fatalf("rendered run-B report leaked run A's gate:\n%s", reportB.String())
	}
}

// TestPIPE139cn_RunReportAssemblyRefusesTruncatedAttemptTransitionHistory
// proves loadRunReportData detects a truncated attempt-transition history
// rather than silently rendering a partial one as complete -- the exact
// property SHARED2's test bar and PIPE-139ds both name. It inserts one more
// transition than runReportTransitionLimit allows through the real
// repository path and real SQLite, then confirms assembly refuses by name
// rather than returning a short, seemingly-complete report.
func TestPIPE139cn_RunReportAssemblyRefusesTruncatedAttemptTransitionHistory(t *testing.T) {
	if testing.Short() {
		t.Skip("inserts 501 real rows; skipped under -short")
	}
	ctx := context.Background()
	databasePath := t.TempDir() + "/truncation.sqlite3"
	run := buildLiveSmokeTaskRunFixture(t, databasePath, "trunc")
	repositories := openReportTestRepositories(t, databasePath, time.Now)
	episode := mustOpenReportFixtureEpisode(t, repositories, run, "trunc")

	failure := "truncation fixture failure"
	total := runReportTransitionLimit + 1
	for attempt := uint64(1); attempt <= uint64(total); attempt++ {
		if _, err := repositories.RecordEpisodeAttemptTransition(ctx, storage.RecordEpisodeAttemptTransition{
			ID: fmt.Sprintf("transition-%d", attempt), EpisodeID: episode.ID, Attempt: attempt,
			Gate: "gate", NormalizedFailure: &failure, Rung: "gpt-5.6-luna/standard",
			Outcome:        storage.EpisodeAttemptOutcomeSentBack,
			IdempotencyKey: fmt.Sprintf("transition-%d-key", attempt),
		}); err != nil {
			t.Fatalf("record transition %d: %v", attempt, err)
		}
	}

	if _, err := loadRunReportData(ctx, repositories, databasePath, run.TaskID.String()); err == nil {
		t.Fatal("expected loadRunReportData to refuse a truncated attempt-transition history, got nil error")
	} else if !strings.Contains(err.Error(), fmt.Sprintf("attempt transition count exceeds report bound %d", runReportTransitionLimit)) {
		t.Fatalf("refusal did not name the bound: %v", err)
	}
}

// TestPIPE139cn_RunReportAssemblyOrdersTiedTransitionsDeterministically
// forces every attempt transition in one run to share the exact same
// recorded_at_unix_micros (a frozen clock, injected the same legitimate way
// the repository's own tests control time), then proves loadRunReportData
// plus writeRunReport render the same byte-identical, attempt-ordered report
// across repeated fresh loads. Before the internal/storage tie-break fix
// this test was written to accompany, SQLite was free to return tied rows in
// either order, and while run_report.go's own re-sort papers over that for
// any row that survives the query, an unstable tie order at the exact
// truncation boundary could silently select a different subset of rows on
// different reads of the identical retained history -- this proves the
// full assembled-and-rendered report is stable end to end, not merely that
// the renderer sorts what it was given.
func TestPIPE139cn_RunReportAssemblyOrdersTiedTransitionsDeterministically(t *testing.T) {
	ctx := context.Background()
	databasePath := t.TempDir() + "/tied-order.sqlite3"
	run := buildLiveSmokeTaskRunFixture(t, databasePath, "tied")

	frozen := time.Date(2026, 8, 21, 9, 0, 0, 0, time.UTC)
	writer := openReportTestRepositories(t, databasePath, func() time.Time { return frozen })
	episode := mustOpenReportFixtureEpisode(t, writer, run, "tied")

	failure := "tied timestamp fixture failure"
	const transitionCount = 8
	for attempt := uint64(1); attempt <= transitionCount; attempt++ {
		if _, err := writer.RecordEpisodeAttemptTransition(ctx, storage.RecordEpisodeAttemptTransition{
			ID: fmt.Sprintf("tied-transition-%d", attempt), EpisodeID: episode.ID, Attempt: attempt,
			Gate: fmt.Sprintf("gate-%d", attempt), NormalizedFailure: &failure,
			Rung: "gpt-5.6-luna/standard", Outcome: storage.EpisodeAttemptOutcomeSentBack,
			IdempotencyKey: fmt.Sprintf("tied-transition-%d-key", attempt),
		}); err != nil {
			t.Fatal(err)
		}
	}

	reader := openReportTestRepositories(t, databasePath, time.Now)
	var rendered []string
	for pass := 0; pass < 5; pass++ {
		data, err := loadRunReportData(ctx, reader, databasePath, run.TaskID.String())
		if err != nil {
			t.Fatal(err)
		}
		if len(data.Transitions) != transitionCount {
			t.Fatalf("pass %d: transitions = %d, want %d", pass, len(data.Transitions), transitionCount)
		}
		var report bytes.Buffer
		if err := writeRunReport(context.Background(), &report, data, reportLayers{Full: true}, nil); err != nil {
			t.Fatal(err)
		}
		rendered = append(rendered, report.String())
	}
	for pass := 1; pass < len(rendered); pass++ {
		if rendered[pass] != rendered[0] {
			t.Fatalf("run report is not deterministic under tied timestamps across independent loads (pass 0 vs pass %d differ)", pass)
		}
	}
	// And the deterministic order is the meaningful one: ascending attempt,
	// which is what a reviewer replaying the run's history expects.
	order := extractRunReportGateAttemptOrder(t, rendered[0], transitionCount)
	for index := 1; index < len(order); index++ {
		if order[index] < order[index-1] {
			t.Fatalf("tied-timestamp transitions rendered out of attempt order: %v\n%s", order, rendered[0])
		}
	}
}

var runReportGateMarkerPattern = regexp.MustCompile(`gate-(\d+)`)

// extractRunReportGateAttemptOrder pulls every "gate-N" occurrence out of a
// rendered run report in the order it appears in the text, returning each N.
// It exists only so the determinism test above can assert render order
// without depending on writeRunReport's exact column layout.
func extractRunReportGateAttemptOrder(t *testing.T, report string, expected int) []int {
	t.Helper()
	matches := runReportGateMarkerPattern.FindAllStringSubmatch(report, -1)
	if len(matches) != expected {
		t.Fatalf("found %d of %d gate markers in report:\n%s", len(matches), expected, report)
	}
	order := make([]int, len(matches))
	for index, match := range matches {
		attempt, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatal(err)
		}
		order[index] = attempt
	}
	return order
}
