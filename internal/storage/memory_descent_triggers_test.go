package storage

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-068. The two triggers whose CONDITIONS are decidable today, and the
// distribution reader that the rest of the ticket -- the learned ranker, and
// fitting these two thresholds -- actually waits on.

// TestEvaluateContradictionDescentTrigger_FiresOnAnOpenContradiction.
func TestEvaluateContradictionDescentTrigger_FiresOnAnOpenContradiction(t *testing.T) {
	decision := EvaluateContradictionDescentTrigger(1, 3)
	if !decision.ShouldDescend() {
		t.Fatal("an artifact with an open contradiction was presented compressed")
	}
	if decision.Trigger != DescentTriggeredByContradiction {
		t.Fatalf("trigger = %q", decision.Trigger)
	}
	if decision.Calibration != DeclaredNotFitted {
		t.Fatal("the threshold claims to be fitted, and no data has fitted it")
	}

	if EvaluateContradictionDescentTrigger(0, 3).ShouldDescend() {
		t.Fatal("an uncontradicted artifact triggered a descent")
	}
}

// TestEvaluateContradictionDescentTrigger_NeverFiresAtTheFloor.
//
// There is nothing below level 1, so firing here would record a descent that
// could only ever be refused -- and a trigger whose firings are all refusals
// corrupts the grant rate that MEM-068's own fitting will read.
func TestEvaluateContradictionDescentTrigger_NeverFiresAtTheFloor(t *testing.T) {
	if EvaluateContradictionDescentTrigger(3, MemoryDescentFloorLevel).ShouldDescend() {
		t.Fatal("a descent was triggered from the floor")
	}
}

// TestEvaluateUnderspecifiedDescentTrigger_UnknownIsNotSatisfied.
//
// The assumption this trigger exists to prevent runs in the dangerous
// direction: a required field that is absent makes applicability UNKNOWN, and
// treating unknown as applicable is how a memory bound to one situation gets
// applied to another.
func TestEvaluateUnderspecifiedDescentTrigger_UnknownIsNotSatisfied(t *testing.T) {
	decision := EvaluateUnderspecifiedDescentTrigger(
		[]string{"language", "build-system"},
		map[string]bool{"language": true},
		3)
	if !decision.ShouldDescend() {
		t.Fatal("a request missing a required field was assumed to satisfy the predicate")
	}
	if !strings.Contains(decision.Reason, "build-system") {
		t.Fatalf("the reason does not name what is missing: %q", decision.Reason)
	}
	if decision.Trigger != DescentTriggeredByUnderspecified {
		t.Fatalf("trigger = %q", decision.Trigger)
	}

	satisfied := EvaluateUnderspecifiedDescentTrigger(
		[]string{"language", "build-system"},
		map[string]bool{"language": true, "build-system": true},
		3)
	if satisfied.ShouldDescend() {
		t.Fatal("a fully specified request triggered a descent")
	}

	// No requirements is not the same as unsatisfied requirements.
	if EvaluateUnderspecifiedDescentTrigger(nil, nil, 3).ShouldDescend() {
		t.Fatal("an artifact requiring nothing triggered a descent")
	}
	// A blank entry in the requirement list is not a requirement.
	if EvaluateUnderspecifiedDescentTrigger([]string{"  "}, nil, 3).ShouldDescend() {
		t.Fatal("an empty required-field name was treated as a missing field")
	}
}

// TestAllMemoryDescentTriggers_MatchesTheSchemaVocabulary.
//
// The Go list and the CHECK are two closed vocabularies that must agree, and
// the failure is asymmetric: a trigger Go knows and the schema does not fails
// at INSERT time in production, long after the code that produced it looked
// correct. Driven against real SQLite for that reason.
func TestAllMemoryDescentTriggers_MatchesTheSchemaVocabulary(t *testing.T) {
	fixture := newDescentDistributionFixture(t, 12400)
	for _, trigger := range AllMemoryDescentTriggers() {
		if !trigger.IsValid() {
			t.Errorf("%q is listed and does not validate", trigger)
		}
		fixture.record(t, trigger, true, "", "key-1")
	}
	if MemoryDescentTrigger("invented").IsValid() {
		t.Fatal("an undeclared trigger validates")
	}
	// And the schema refuses one Go does not declare.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO memory_descent_events
		 (episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
		  to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
		  projection_version, recorded_at_unix_micros)
		 VALUES (?, 1, 'g', ?, 3, 2, 'invented', 1, NULL, 0, 'key-1', 'v1', 1)`,
		fixture.episode.ID, fixture.revisionID); err == nil {
		t.Fatal("the rebuilt table admitted an undeclared reason code")
	}
}

// TestReadMemoryDescentDistribution_ReportsATriggerThatNeverFired.
//
// A zero row rather than an absent one, because "this trigger has never fired"
// and "this trigger does not exist" are different findings and only the first
// tells anybody the trigger may be misconfigured.
func TestReadMemoryDescentDistribution_ReportsATriggerThatNeverFired(t *testing.T) {
	fixture := newDescentDistributionFixture(t, 12410)
	fixture.record(t, DescentTriggeredByGateFailure, true, "", "key-1")

	distribution, err := fixture.repositories.ReadMemoryDescentDistribution(
		t.Context(), fixture.projectID, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if len(distribution.ByTrigger) != len(AllMemoryDescentTriggers()) {
		t.Fatalf("reported %d triggers, want a row for every declared one", len(distribution.ByTrigger))
	}
	never := distribution.ByTrigger[DescentTriggeredByContradiction]
	if never.Fired != 0 {
		t.Fatalf("a trigger that never fired reported %d firings", never.Fired)
	}
	if never.GrantRate() != -1 {
		t.Fatal("a trigger that never fired reported a grant rate, so it reads as one that is always refused")
	}
}

// TestReadMemoryDescentDistribution_SeparatesRefusalsByWhatStoppedThem.
//
// A trigger firing too often and a budget set too tight look identical in a
// bare refusal count and call for opposite fixes.
func TestReadMemoryDescentDistribution_SeparatesRefusalsByWhatStoppedThem(t *testing.T) {
	fixture := newDescentDistributionFixture(t, 12420)
	fixture.record(t, DescentTriggeredByContradiction, true, "", "key-1")
	fixture.record(t, DescentTriggeredByContradiction, false, string(DescentStoppedByCostBudget), "key-2")
	fixture.record(t, DescentTriggeredByContradiction, false, string(DescentStoppedByCostBudget), "key-3")
	fixture.record(t, DescentTriggeredByContradiction, false, string(DescentStoppedAtFloor), "key-4")

	distribution, err := fixture.repositories.ReadMemoryDescentDistribution(
		t.Context(), fixture.projectID, "v1")
	if err != nil {
		t.Fatal(err)
	}
	observed := distribution.ByTrigger[DescentTriggeredByContradiction]
	if observed.Fired != 4 || observed.Granted != 1 || observed.Refused != 3 {
		t.Fatalf("observation = %+v, want 4 fired / 1 granted / 3 refused", observed)
	}
	if observed.RefusedBy[DescentStoppedByCostBudget] != 2 {
		t.Fatalf("refusedBy = %v, want two budget refusals", observed.RefusedBy)
	}
	if observed.RefusedBy[DescentStoppedAtFloor] != 1 {
		t.Fatalf("refusedBy = %v, want one floor refusal", observed.RefusedBy)
	}
}

// TestReadMemoryDescentDistribution_RefusesToSpanProjectionVersions.
//
// MEM-023's rule reaching MEM-068: two projection versions partition the task
// space differently, so a distribution drawn across them blends populations
// that were never comparable -- and a ranker fitted to that blend is fitted to
// an artefact of the mixing.
func TestReadMemoryDescentDistribution_RefusesToSpanProjectionVersions(t *testing.T) {
	fixture := newDescentDistributionFixture(t, 12430)
	if _, err := fixture.repositories.ReadMemoryDescentDistribution(
		t.Context(), fixture.projectID, ""); err == nil {
		t.Fatal("a distribution was computed without naming a projection version")
	}
	if _, err := fixture.repositories.ReadMemoryDescentDistribution(
		t.Context(), domain.ProjectID{}, "v1"); err == nil {
		t.Fatal("a distribution was computed without naming a project")
	}
}

// TestMemoryDescentDistribution_SufficientForFitting_NeedsBreadthNotJustVolume.
//
// The condition that is easiest to skip: a thousand descents from one routing
// key is a large sample of a single situation, and a threshold fitted to it
// looks well supported and generalises to nothing. This is what keeps MEM-068's
// remaining half honestly blocked instead of unblocked by a big number.
func TestMemoryDescentDistribution_SufficientForFitting_NeedsBreadthNotJustVolume(t *testing.T) {
	deep := MemoryDescentDistribution{TotalEvents: 5000, DistinctRoutingKeys: 1}
	if deep.SufficientForFitting() {
		t.Fatal("five thousand descents from one routing key were enough to fit a threshold")
	}
	broad := MemoryDescentDistribution{TotalEvents: 12, DistinctRoutingKeys: 40}
	if broad.SufficientForFitting() {
		t.Fatal("twelve descents were enough to fit a threshold")
	}
	enough := MemoryDescentDistribution{
		TotalEvents:         MinimumDescentEventsForFitting,
		DistinctRoutingKeys: MinimumRoutingKeysForFitting,
	}
	if !enough.SufficientForFitting() {
		t.Fatal("the declared bar cannot be cleared, so it would never unblock")
	}
	if (MemoryDescentDistribution{}).SufficientForFitting() {
		t.Fatal("an empty distribution was sufficient")
	}
}

// -----------------------------------------------------------------------
// Fixture.
// -----------------------------------------------------------------------

type descentDistributionFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	episode      Episode
	revisionID   domain.MemoryArtifactRevisionID
	recorded     int
}

func newDescentDistributionFixture(t *testing.T, seed int) *descentDistributionFixture {
	t.Helper()
	repositories, task := createTaskFixture(t, seed)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	episode := mustOpenEpisode(t, repositories, seed+20, projectID, repositoryID, task)

	kindFixture := &newKindFixture{
		repositories: repositories, projectID: projectID, repositoryID: repositoryID,
	}
	artifactID := kindFixture.mint(t, mechanicalRuleContent(t, repositoryID), "descent")
	revision, err := repositories.GetLatestMemoryArtifactRevision(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	return &descentDistributionFixture{
		repositories: repositories, projectID: projectID,
		episode: episode, revisionID: revision.RevisionID,
	}
}

func (fixture *descentDistributionFixture) record(
	t *testing.T, trigger MemoryDescentTrigger, granted bool, stop string, routingKey string,
) {
	t.Helper()
	fixture.recorded++
	grantedValue := 0
	var stopValue any
	if granted {
		grantedValue = 1
	} else {
		stopValue = stop
	}
	// Written directly rather than through GrantMemoryDescent, because the
	// primary key is (episode, attempt, revision, from_level) and this fixture
	// needs many rows for one artifact -- varying from_level is what gives each
	// row its own identity.
	if _, err := fixture.repositories.database.sql.ExecContext(t.Context(),
		`INSERT INTO memory_descent_events
		 (episode_id, attempt_number, gate_name, artifact_revision_id, from_level,
		  to_level, reason_code, granted, stop_reason, cost_micros, routing_key,
		  projection_version, recorded_at_unix_micros)
		 VALUES (?, 1, 'end-to-end-tests', ?, ?, 1, ?, ?, ?, 0, ?, 'v1', 1)`,
		fixture.episode.ID, fixture.revisionID, fixture.recorded+1,
		string(trigger), grantedValue, stopValue, routingKey); err != nil {
		t.Fatalf("record %s: %v", trigger, err)
	}
}
