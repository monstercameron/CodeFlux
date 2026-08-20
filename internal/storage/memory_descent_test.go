package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-072. Descent is per-artifact, per-level, per-gate; refusals are recorded
// as carefully as grants, because the drill-through metric is the ratio between
// them.

type descentFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	repositoryID domain.RepositoryID
	episode      Episode
	revisionID   domain.MemoryArtifactRevisionID
	otherID      domain.MemoryArtifactRevisionID
}

func newDescentFixture(t *testing.T, seed int) *descentFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)
	read := func(artifactID domain.MemoryArtifactID) domain.MemoryArtifactRevisionID {
		revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
		if err != nil {
			t.Fatal(err)
		}
		return revision.RevisionID
	}
	return &descentFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
		episode:    episode,
		revisionID: read(createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+30)),
		otherID:    read(createMemoryArtifactFixture(t, repositories, projectID, repositoryID, seed+40)),
	}
}

func (fixture *descentFixture) request(
	revisionID domain.MemoryArtifactRevisionID, fromLevel int,
) MemoryDescentRequest {
	return MemoryDescentRequest{
		Episode: fixture.episode, AttemptNumber: 1, GateName: "end-to-end-tests",
		RevisionID: revisionID, FromLevel: fromLevel,
		Trigger: DescentTriggeredByGateFailure, RoutingKey: "bug-fix:routine",
		ProjectionVersion: "v1", CostMicros: 100, Presented: true,
	}
}

// TestGrantMemoryDescent_DescendsOneArtifactOneLevelAndLeavesTheRest is the
// ticket's own Verify.
//
// A blanket descent multiplies cost across items that were fine and destroys
// the attribution of which item actually helped -- the same attribution the
// drill-through metric is built from.
func TestGrantMemoryDescent_DescendsOneArtifactOneLevelAndLeavesTheRest(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10100)

	decision, err := fixture.repositories.GrantMemoryDescent(ctx, fixture.request(fixture.revisionID, 3))
	if err != nil {
		t.Fatal(err)
	}
	if !decision.Granted || decision.ToLevel != 2 {
		t.Fatalf("decision = %#v, want one level down", decision)
	}
	performed, err := fixture.repositories.CountAttemptDescents(ctx, fixture.episode.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if performed != 1 {
		t.Fatalf("descents = %d, want only the one artifact that was asked about", performed)
	}
}

// TestGrantMemoryDescent_RefusalsAreRecordedAsCarefullyAsGrants.
//
// The drill-through metric is the ratio of descents performed to descents
// wanted, and a refusal nobody wrote down makes the denominator invisible: a
// run whose every request was refused would report a perfect rate.
func TestGrantMemoryDescent_RefusalsAreRecordedAsCarefullyAsGrants(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10200)

	atFloor := fixture.request(fixture.revisionID, MemoryDescentFloorLevel)
	decision, err := fixture.repositories.GrantMemoryDescent(ctx, atFloor)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Granted || decision.Stop != DescentStoppedAtFloor {
		t.Fatalf("decision = %#v, want a floor refusal", decision)
	}

	notShown := fixture.request(fixture.otherID, 3)
	notShown.Presented = false
	decision, err = fixture.repositories.GrantMemoryDescent(ctx, notShown)
	if err != nil {
		t.Fatal(err)
	}
	if decision.Granted || decision.Stop != DescentStoppedNotPresented {
		t.Fatalf("decision = %#v, want a not-presented refusal", decision)
	}

	// Both were recorded, and neither counted against the budget: a run must
	// not exhaust its allowance by asking for things it was never given.
	rate, err := fixture.repositories.DrillThroughRateForRoutingKey(ctx, "bug-fix:routine", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if rate.Requests != 2 || rate.Granted != 0 {
		t.Fatalf("rate = %#v, want both refusals in the denominator and neither in the numerator", rate)
	}
	performed, err := fixture.repositories.CountAttemptDescents(ctx, fixture.episode.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if performed != 0 {
		t.Fatalf("refused descents counted %d against the budget", performed)
	}
}

// TestGrantMemoryDescent_TheAttemptBudgetBinds.
func TestGrantMemoryDescent_TheAttemptBudgetBinds(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10300)
	for index := 0; index < MaximumDescentsPerAttempt; index++ {
		artifactID := createMemoryArtifactFixture(t, fixture.repositories,
			fixture.projectID, fixture.repositoryID, 10400+index*10)
		revision, err := fixture.repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
		if err != nil {
			t.Fatal(err)
		}
		decision, err := fixture.repositories.GrantMemoryDescent(ctx, fixture.request(revision.RevisionID, 3))
		if err != nil {
			t.Fatal(err)
		}
		if !decision.Granted {
			t.Fatalf("descent %d was refused below the budget: %#v", index, decision)
		}
	}
	overflow, err := fixture.repositories.GrantMemoryDescent(ctx, fixture.request(fixture.revisionID, 3))
	if err != nil {
		t.Fatal(err)
	}
	if overflow.Granted || overflow.Stop != DescentStoppedByCountBudget {
		t.Fatalf("decision = %#v, want the count budget to bind", overflow)
	}
}

// TestDrillThroughRateForRoutingKey_AbsentIsNotZero is MEM-064 applied here.
//
// A rate over no descents read as zero would push exactly the families nobody
// has descended in toward the compressed end, which is backwards.
func TestDrillThroughRateForRoutingKey_AbsentIsNotZero(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10500)
	rate, err := fixture.repositories.DrillThroughRateForRoutingKey(ctx, "never-used", "v1")
	if err != nil {
		t.Fatal(err)
	}
	if rate.Known {
		t.Fatalf("rate = %#v, want absent rather than zero", rate)
	}
	if _, err := fixture.repositories.DrillThroughRateForRoutingKey(ctx, "", "v1"); err == nil {
		t.Fatal("a drill-through rate with no routing key was answered")
	}
}

// TestRecordMemoryInjectionExposure_IsImmutableAndPerSurface.
func TestRecordMemoryInjectionExposure_IsImmutableAndPerSurface(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10600)
	digest := MemoryArtifactSetDigest([]string{fixture.revisionID.String(), fixture.otherID.String()})

	for _, surface := range []string{"planning", "implementation"} {
		if err := fixture.repositories.RecordMemoryInjectionExposure(ctx, RecordMemoryInjectionExposure{
			EpisodeID: fixture.episode.ID, AttemptNumber: 1, Surface: surface,
			RevisionID: fixture.revisionID, Level: 2, Polarity: MemoryPolarityPositive,
			ArtifactSetSHA256: digest, ProjectionVersion: "v1",
		}); err != nil {
			t.Fatal(err)
		}
	}
	count, err := fixture.repositories.CountAttemptExposures(ctx, fixture.episode.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("exposures = %d, want one per surface: the same item on two surfaces is two exposures", count)
	}
	if _, err := fixture.repositories.database.sql.ExecContext(ctx,
		`UPDATE memory_injection_exposure_events SET level = 1`); err == nil {
		t.Fatal("an exposure was rewritten: the contamination record must not be editable after the fact")
	}
}

// TestMemoryArtifactSetDigest_IsOrderIndependent.
//
// Two runs shown the same items received the same treatment whatever order the
// renderer emitted them in, and keying on order would split one cohort into
// many.
func TestMemoryArtifactSetDigest_IsOrderIndependent(t *testing.T) {
	forward := MemoryArtifactSetDigest([]string{"a", "b", "c"})
	reverse := MemoryArtifactSetDigest([]string{"c", "b", "a"})
	if forward != reverse {
		t.Fatal("the same set in two orders produced two digests")
	}
	if forward == MemoryArtifactSetDigest([]string{"a", "b"}) {
		t.Fatal("a subset shares the whole set's digest")
	}
}

// TestGrantMemoryDescent_RefusesAnUnattributableRequest: a descent with no
// routing key calibrates nothing, and one with no gate cannot be grouped by the
// thing that triggered it.
func TestGrantMemoryDescent_RefusesAnUnattributableRequest(t *testing.T) {
	fixture := newDescentFixture(t, 10700)
	for name, mutate := range map[string]func(*MemoryDescentRequest){
		"no routing key":        func(r *MemoryDescentRequest) { r.RoutingKey = "" },
		"no gate":               func(r *MemoryDescentRequest) { r.GateName = "" },
		"no projection version": func(r *MemoryDescentRequest) { r.ProjectionVersion = "" },
		"an undeclared trigger": func(r *MemoryDescentRequest) { r.Trigger = "curiosity" },
		"no attempt":            func(r *MemoryDescentRequest) { r.AttemptNumber = 0 },
	} {
		request := fixture.request(fixture.revisionID, 3)
		mutate(&request)
		if _, err := fixture.repositories.GrantMemoryDescent(t.Context(), request); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// TestMemoryDescentEvents_ARaisedLevelIsRefusedByTrigger: descent is toward the
// evidence, and a descent that raised the level would be a compression wearing
// a descent's name.
func TestMemoryDescentEvents_ARaisedLevelIsRefusedByTrigger(t *testing.T) {
	ctx := t.Context()
	fixture := newDescentFixture(t, 10800)
	_, err := fixture.repositories.database.sql.ExecContext(ctx,
		`INSERT INTO memory_descent_events
		 (episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
		  to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
		  projection_version, recorded_at_unix_micros)
		 VALUES (?, 1, 'adversarial', ?, 2, 3, 'gate-failure', 1, NULL, 0, 'k', 'v1', 1)`,
		fixture.episode.ID, fixture.revisionID)
	if err == nil {
		t.Fatal("a granted descent moved away from the evidence")
	}
	if !strings.Contains(err.Error(), "toward the evidence") {
		t.Fatalf("error = %v", err)
	}
}
