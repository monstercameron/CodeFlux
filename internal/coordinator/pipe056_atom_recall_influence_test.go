package coordinator

import (
	"context"
	"encoding/json"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// pipe056Fixture builds a real, migrated database, a real *retrieval.Service
// (AgentExecution.retrieval is nil in every other recall fixture, matching
// production's "resumed run only" posture -- see AgentExecution's own doc
// comment), a real repositories(id) row (the memory-artifact schema's
// content_repository_id/scope_repository_id both carry a REFERENCES
// repositories(id) foreign key), a real thread+task row for its first task
// (mustCreateForecastFixtureTask's own doc comment explains why: RunPreWorkGate
// and this bridge's own retrieval writes reference tasks(id)), and a
// redaction pipeline (registration refuses to run without one). Reuses
// task_preflight_test.go's own fixture helpers rather than recallFixture's
// bare agentScope, which predates this ticket and never created a task row.
func pipe056Fixture(t *testing.T) (*AgentExecution, agentScope) {
	t.Helper()
	repositories, service := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)

	execution := &AgentExecution{
		repositories: repositories, retrieval: service,
		redactor: registrationTestRedactionPipeline(t),
	}
	scope := agentScope{
		projectID: projectID, repositoryID: repositoryID, taskID: taskID,
		revision: "pipe056-base-revision",
	}
	return execution, scope
}

// pipe056NewTask mints a fresh task ID and persists its own thread+task row
// (see pipe056Fixture's doc comment for why), for a test that needs a
// second or third task scoped to the same fixture project/repository.
func pipe056NewTask(t *testing.T, execution *AgentExecution, scope agentScope) domain.TaskID {
	t.Helper()
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, execution.repositories, scope.projectID, scope.repositoryID, taskID)
	return taskID
}

// bindExactFingerprint records a durable exact-fingerprint binding for
// taskID (MEM-001's carry table), the way TaskPreflightService.ForecastTask
// does in production before a run's episode ever opens. recordRecalledAtomInfluence
// reads this back to build the fingerprint.ExactFingerprint every eligibility
// check requires; without one, it correctly records nothing (a task
// preflighted before MEM-001, or any fixture that never calls this, is
// exactly the "no binding" best-effort no-op path
// TestPIPE056_NoFingerprintBindingRecordsNothing below covers directly).
func bindExactFingerprint(
	t *testing.T, execution *AgentExecution, scope agentScope,
) fingerprint.ExactFingerprint {
	t.Helper()
	exact, err := fingerprint.BuildExactFingerprint(fingerprint.ExactFingerprintInput{
		Project: scope.projectID, Repository: scope.repositoryID,
		BaseRevision: domain.RevisionBinding{Known: true, ExactRevision: scope.revision},
		TaskClass:    fingerprint.TaskClassFeature,
		Risk:         domain.RiskLevelRoutine,
		// RuntimeOnly matches exactly what promoteAtomReferenceEvidence
		// (pipe056_atom_memory_bridge.go) records as the mirrored atom's own
		// achieved assurance -- a fingerprint that demanded more than that
		// would legitimately, honestly refuse eligibility, which is the
		// behaviour TestPIPE056_UnpromotedMirrorIsNotYetEligible below
		// exercises on purpose.
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
	})
	if err != nil {
		t.Fatalf("build exact fingerprint: %v", err)
	}
	encoded, err := json.Marshal(exact)
	if err != nil {
		t.Fatalf("marshal exact fingerprint: %v", err)
	}
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(context.Background(),
		storage.RecordTaskExactFingerprintBinding{
			TaskID: scope.taskID, FingerprintSchemaVersion: exact.SchemaVersion,
			FingerprintHash: mustHashFingerprint(t, exact), FingerprintJSON: string(encoded),
		}); err != nil {
		t.Fatalf("record exact fingerprint binding: %v", err)
	}
	return exact
}

func mustHashFingerprint(t *testing.T, exact fingerprint.ExactFingerprint) string {
	t.Helper()
	hash, err := exact.Hash()
	if err != nil {
		t.Fatalf("hash exact fingerprint: %v", err)
	}
	return hash
}

// candidateAndDecisionForQuery is a small test-only read helper: it lists
// every candidate PIPE-056's recall-influence bridge logged for queryID and
// reads back each one's decision, so a test can assert on the durable
// audit trail (memory_retrieval_candidates/memory_retrieval_decisions)
// exactly as a real reader (ListMemoryRetrievalQueriesByTask +
// ListMemoryRetrievalCandidatesForQuery + GetMemoryRetrievalDecision) would.
func candidateAndDecisionForQuery(
	t *testing.T, execution *AgentExecution, queryID string,
) []storage.MemoryRetrievalDecisionRecord {
	t.Helper()
	candidates, err := execution.repositories.ListMemoryRetrievalCandidatesForQuery(
		context.Background(), queryID)
	if err != nil {
		t.Fatalf("list memory retrieval candidates: %v", err)
	}
	var decisions []storage.MemoryRetrievalDecisionRecord
	for _, candidate := range candidates {
		decision, found, err := execution.repositories.GetMemoryRetrievalDecision(
			context.Background(), candidate.ID)
		if err != nil {
			t.Fatalf("get memory retrieval decision: %v", err)
		}
		if found {
			decisions = append(decisions, decision)
		}
	}
	return decisions
}

// TestPIPE056_MirrorPromotesAtomToValidatedMaturity covers
// mirrorRegisteredAtomAsMemoryReference and promoteAtomReferenceEvidence
// (pipe056_atom_memory_bridge.go) directly: once registerAndRecordProducedDeclarations
// admits an atom, a domain.MemoryArtifactKindExecutableAtomReference memory-
// artifact revision must exist for it, scoped to the right project and
// repository, and must have been promoted to Validated (authority-bearing,
// MEM-031) on the strength of this run's own re-verification evidence --
// otherwise RunPreWorkGate's own DiscoverableForRetrieval filter would never
// surface it at all, and PIPE-056's entire bridge would be inert.
//
// Proven to discriminate: before this ticket, NewExecutableAtomReferenceMemoryContent
// had zero production callers (grep the repository) and
// ListMemoryArtifactRevisionsByRepositoryAndKind for
// MemoryArtifactKindExecutableAtomReference always returned zero rows for
// every project; this test fails against that code and passes against this
// change.
func TestPIPE056_MirrorPromotesAtomToValidatedMaturity(t *testing.T) {
	execution, scope := pipe056Fixture(t)
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	seedUnitVerificationProvenBy(t, execution, scope, "ReserveFundsForCheckout")
	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	registered, _ := outcome.Evidence["atoms_registered"].(int)
	if registered != 1 {
		t.Fatalf("expected one atom registered, got %v", outcome.Evidence["atoms_registered"])
	}
	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), scope.projectID, 10)
	if err != nil || len(revisions) != 1 {
		t.Fatalf("list registered atom documentation revisions: %v (%d)", err, len(revisions))
	}
	atomID := revisions[0].AtomID

	mirrors, err := execution.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		context.Background(), scope.projectID, scope.repositoryID,
		domain.MemoryArtifactKindExecutableAtomReference)
	if err != nil {
		t.Fatalf("list mirrored memory artifact revisions: %v", err)
	}
	var mirror storage.MemoryArtifactRevisionRecord
	found := false
	for _, candidate := range mirrors {
		if candidate.Content.AtomReference != nil && candidate.Content.AtomReference.Atom == atomID {
			mirror = candidate
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("no ExecutableAtomReference mirror was written for atom %s (mirrors: %#v)", atomID, mirrors)
	}
	if mirror.Content.AtomReference.CanonicalName != "ReserveFundsForCheckout" {
		t.Fatalf("mirror canonical name = %q, want ReserveFundsForCheckout",
			mirror.Content.AtomReference.CanonicalName)
	}
	if mirror.Maturity != domain.MaturityStateValidated {
		t.Fatalf("mirror maturity = %q, want validated (authority-bearing) so RunPreWorkGate's "+
			"own DiscoverableForRetrieval filter would surface it", mirror.Maturity)
	}
	if !mirror.Maturity.IsAuthorityBearing() {
		t.Fatal("mirror maturity is not authority-bearing")
	}
}

// TestPIPE056_AcceptingARecalledAtomRecordsInfluence covers the "accepted"
// half of the ticket's Verify clause: when a later run's recall stage
// reuses an earlier run's exact contract-hash match, AND that match is also
// present in the atom registry (so a mirrored, promoted memory-artifact
// revision exists for it), the reuse must be recorded through
// retrieval.Service.RecordInfluence as "used" -- durably, auditable via the
// same memory_retrieval_candidates/memory_retrieval_decisions tables a
// general memory item's influence lands in.
func TestPIPE056_AcceptingARecalledAtomRecordsInfluence(t *testing.T) {
	execution, seedScope := pipe056Fixture(t)

	// First run: register the atom (mirrors + promotes it), and separately
	// deposit a full, standalone, PARSEABLE Go file carrying the same exact
	// contract as prior project work, the same way
	// TestPIPE051_RecallFindsARenameTheOldSubstringMatchMissed does --
	// registration's own internal artifact write stores only the bare
	// function body (no package clause) and is never parseable by the
	// artifact-based search, so this second write is what makes the second
	// run's OWN artifact search (not only the registry) find a match.
	seedWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, seedScope, "ReserveFundsForCheckout")
	seedOutcome, _ := execution.recallKnownAtoms(context.Background(), seedScope, seedWorktree)
	if !seedOutcome.Held {
		t.Fatalf("seed recall did not hold: %s", seedOutcome.Detail)
	}
	if registered, _ := seedOutcome.Evidence["atoms_registered"].(int); registered != 1 {
		t.Fatalf("expected the seed run to register one atom, got %v", seedOutcome.Evidence["atoms_registered"])
	}
	storeKnownArtifact(t, execution, seedScope.projectID, atomRegistrationFixtureSource)

	secondScope := seedScope
	secondScope.taskID = pipe056NewTask(t, execution, seedScope)
	secondScope.revision = "pipe056-second-revision"
	bindExactFingerprint(t, execution, secondScope)

	secondWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	outcome, _ := execution.recallKnownAtoms(context.Background(), secondScope, secondWorktree)
	if !outcome.Held {
		t.Fatalf("second recall did not hold: %s", outcome.Detail)
	}
	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok || decisions["ReserveFundsForCheckout"].Decision != "reuse" {
		t.Fatalf("expected a reuse decision for ReserveFundsForCheckout, got %+v (evidence: %v)",
			decisions["ReserveFundsForCheckout"], outcome.Evidence)
	}

	queryID := "atom-recall-influence:" + secondScope.taskID.String() + ":" + secondScope.revision
	recorded := candidateAndDecisionForQuery(t, execution, queryID)
	if len(recorded) != 1 {
		t.Fatalf("expected exactly one recorded retrieval decision for %s, got %d: %#v",
			queryID, len(recorded), recorded)
	}
	if recorded[0].Decision != "accepted" {
		t.Fatalf("recorded decision = %q, want accepted", recorded[0].Decision)
	}
}

// TestPIPE056_RejectingARecalledAtomRecordsInfluence covers the ticket's
// explicitly named "auditable" half: a registry-backed candidate that
// recall's OWN write decision did not reuse must ALSO record influence --
// as "rejected" -- because a candidate that was available and was not
// reused is exactly the fact this ticket says must not go unrecorded.
//
// This forces the write decision through PIPE-052's own downgrade path
// (admitReuseDecisions) rather than through a missed artifact-search match:
// a seeded failing StageAtomVerification row for the second task's own
// attempt 1 downgrades what would otherwise be an admitted reuse decision
// to write, exactly as TestPIPE052_ReuseIsNotAdmittedWhenThisRunsVerification
// Failed proves. That downgrade is deliberately independent of recall's own
// artifact-search/registry-search boundary (which other lanes are actively
// widening -- see PIPE-050/PIPE-051c in TODOS.md), so this test's outcome
// does not depend on which search found the candidate, only on the fact
// that a registry-backed candidate existed and this run did not reuse it.
func TestPIPE056_RejectingARecalledAtomRecordsInfluence(t *testing.T) {
	execution, seedScope := pipe056Fixture(t)

	seedWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, seedScope, "ReserveFundsForCheckout")
	seedOutcome, _ := execution.recallKnownAtoms(context.Background(), seedScope, seedWorktree)
	if !seedOutcome.Held {
		t.Fatalf("seed recall did not hold: %s", seedOutcome.Detail)
	}
	if registered, _ := seedOutcome.Evidence["atoms_registered"].(int); registered != 1 {
		t.Fatalf("expected the seed run to register one atom, got %v", seedOutcome.Evidence["atoms_registered"])
	}
	storeKnownArtifact(t, execution, seedScope.projectID, atomRegistrationFixtureSource)

	secondScope := seedScope
	secondScope.taskID = pipe056NewTask(t, execution, seedScope)
	secondScope.revision = "pipe056-rejected-revision"
	bindExactFingerprint(t, execution, secondScope)

	// Attempt 1's own atom-verification is recorded failed, before recall
	// runs, exactly the order Run() (agent_execution.go) uses.
	if _, err := execution.repositories.RecordPipelineStageResult(context.Background(),
		storage.RecordPipelineStage{
			TaskID: secondScope.taskID, Attempt: 1, Stage: pipeline.StageAtomVerification,
			State: pipeline.StateFailed, DetailRedacted: "pipe056 test: this attempt's verification failed",
		}); err != nil {
		t.Fatalf("seed a failing atom-verification row: %v", err)
	}

	worktree := recallWorktree(t, atomRegistrationFixtureSource)
	outcome, _ := execution.recallKnownAtoms(context.Background(), secondScope, worktree)
	if !outcome.Held {
		t.Fatalf("recall did not hold: %s", outcome.Detail)
	}
	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok {
		t.Fatalf("evidence carries no decision map: %v", outcome.Evidence)
	}
	decision := decisions["ReserveFundsForCheckout"]
	if decision.Decision != "write" {
		t.Fatalf("expected the PIPE-052 downgrade to leave a write decision, got %+v", decision)
	}
	if !containsSubstring(decision.Justification, "PIPE-052") {
		t.Fatalf("write justification does not explain the PIPE-052 downgrade: %q", decision.Justification)
	}

	queryID := "atom-recall-influence:" + secondScope.taskID.String() + ":" + secondScope.revision
	recorded := candidateAndDecisionForQuery(t, execution, queryID)
	if len(recorded) != 1 {
		t.Fatalf("expected exactly one recorded retrieval decision for %s, got %d: %#v",
			queryID, len(recorded), recorded)
	}
	if recorded[0].Decision != "rejected" {
		t.Fatalf("recorded decision = %q, want rejected", recorded[0].Decision)
	}
}

// TestPIPE056_DoubleRecordIsIdempotent covers the ticket's idempotency
// requirement directly: recording influence twice for the SAME decision
// (same query, same candidate revision, same outcome) must not double-count
// -- the second call's underlying storage writes collide on their
// deterministically derived IDs and are treated as "already recorded," and
// exactly one decision row exists afterward.
func TestPIPE056_DoubleRecordIsIdempotent(t *testing.T) {
	execution, seedScope := pipe056Fixture(t)
	seedWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, seedScope, "ReserveFundsForCheckout")
	if outcome, _ := execution.recallKnownAtoms(context.Background(), seedScope, seedWorktree); !outcome.Held {
		t.Fatalf("seed recall did not hold: %s", outcome.Detail)
	}
	storeKnownArtifact(t, execution, seedScope.projectID, atomRegistrationFixtureSource)

	secondScope := seedScope
	secondScope.taskID = pipe056NewTask(t, execution, seedScope)
	secondScope.revision = "pipe056-idempotent-revision"
	bindExactFingerprint(t, execution, secondScope)
	worktree := recallWorktree(t, atomRegistrationFixtureSource)

	// Call recall TWICE against the identical second-run scope. Both calls
	// compute the identical deterministic queryID
	// ("atom-recall-influence:"+taskID+":"+revision) and the identical
	// candidate/decision IDs derived from it, so the second call's writes
	// must collide harmlessly rather than double-count.
	for attempt := 0; attempt < 2; attempt++ {
		outcome, _ := execution.recallKnownAtoms(context.Background(), secondScope, worktree)
		if !outcome.Held {
			t.Fatalf("recall attempt %d did not hold: %s", attempt, outcome.Detail)
		}
	}

	queryID := "atom-recall-influence:" + secondScope.taskID.String() + ":" + secondScope.revision
	candidates, err := execution.repositories.ListMemoryRetrievalCandidatesForQuery(
		context.Background(), queryID)
	if err != nil {
		t.Fatalf("list memory retrieval candidates: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected exactly one candidate row after two recall passes, got %d: %#v",
			len(candidates), candidates)
	}
	recorded := candidateAndDecisionForQuery(t, execution, queryID)
	if len(recorded) != 1 {
		t.Fatalf("expected exactly one decision row after two recall passes, got %d: %#v",
			len(recorded), recorded)
	}
	if recorded[0].Decision != "accepted" {
		t.Fatalf("recorded decision = %q, want accepted", recorded[0].Decision)
	}
}

// TestPIPE056_InvalidatedAtomInfluenceChainIsWalkable covers §31's
// transitive re-derivation requirement: once influence is recorded for a
// mirrored atom, invalidating the UNDERLYING memory-artifact revision
// (exactly the mechanism a real Artifact Failure Protocol quarantine uses,
// domain.MaturityStateQuarantined) must (a) leave the already-recorded
// decision durably readable -- an invalidation must never erase what
// already happened -- and (b) cause a SUBSEQUENT recall pass against the
// same revision to honestly refuse eligibility rather than recording
// another "accepted" influence for a claim that no longer holds, which is
// what makes the chain re-derivable rather than silently stale.
func TestPIPE056_InvalidatedAtomInfluenceChainIsWalkable(t *testing.T) {
	execution, seedScope := pipe056Fixture(t)
	seedWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, seedScope, "ReserveFundsForCheckout")
	if outcome, _ := execution.recallKnownAtoms(context.Background(), seedScope, seedWorktree); !outcome.Held {
		t.Fatalf("seed recall did not hold: %s", outcome.Detail)
	}
	storeKnownArtifact(t, execution, seedScope.projectID, atomRegistrationFixtureSource)

	revisions, err := execution.repositories.ListAtomDocumentationRevisionsByProject(
		context.Background(), seedScope.projectID, 10)
	if err != nil || len(revisions) != 1 {
		t.Fatalf("list registered atom documentation revisions: %v (%d)", err, len(revisions))
	}
	atomID := revisions[0].AtomID

	secondScope := seedScope
	secondScope.taskID = pipe056NewTask(t, execution, seedScope)
	secondScope.revision = "pipe056-transitive-revision"
	bindExactFingerprint(t, execution, secondScope)
	worktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, secondScope, "ReserveFundsForCheckout")
	if outcome, _ := execution.recallKnownAtoms(context.Background(), secondScope, worktree); !outcome.Held {
		t.Fatalf("second recall did not hold: %s", outcome.Detail)
	}
	firstQueryID := "atom-recall-influence:" + secondScope.taskID.String() + ":" + secondScope.revision
	before := candidateAndDecisionForQuery(t, execution, firstQueryID)
	if len(before) != 1 || before[0].Decision != "accepted" {
		t.Fatalf("expected one accepted decision before invalidation, got %#v", before)
	}

	allMirrors, err := execution.repositories.ListMemoryArtifactRevisionsByRepositoryAndKind(
		context.Background(), seedScope.projectID, seedScope.repositoryID,
		domain.MemoryArtifactKindExecutableAtomReference)
	if err != nil {
		t.Fatalf("list mirrored memory artifact revisions: %v", err)
	}
	// Both the seed run and the second run's OWN registration
	// (registerAndRecordProducedDeclarations registers every wanted
	// declaration, including one recall itself just decided to reuse) mint
	// a revision of the SAME atom identity, and each mints its own mirror
	// (pipe056_atom_memory_bridge.go's stated, known non-idempotency
	// limitation). Every mirror referencing this atom is quarantined below,
	// so the third pass cannot accidentally pick a still-Validated one and
	// hide the invalidation.
	var mirrors []storage.MemoryArtifactRevisionRecord
	for _, candidate := range allMirrors {
		if candidate.Content.AtomReference != nil && candidate.Content.AtomReference.Atom == atomID {
			mirrors = append(mirrors, candidate)
		}
	}
	if len(mirrors) == 0 {
		t.Fatalf("no mirror references the registered atom %s: %#v", atomID, allMirrors)
	}

	for _, candidate := range mirrors {
		if _, err := execution.repositories.TransitionMemoryArtifactMaturity(context.Background(),
			storage.TransitionMemoryArtifactMaturity{
				RevisionID: candidate.RevisionID, From: domain.MaturityStateValidated,
				To: domain.MaturityStateQuarantined, ReasonKind: storage.MemoryArtifactInvalidationReasonEvidenceAmbiguous,
				DetailRedacted: "pipe056 transitive-walkability test invalidation",
				IdempotencyKey: "pipe056-quarantine:" + candidate.RevisionID.String(),
			}); err != nil {
			t.Fatalf("quarantine mirror %s: %v", candidate.RevisionID, err)
		}
	}
	// The already-recorded decision is untouched: influence recorded before
	// invalidation is a historical fact, not something invalidation erases.
	after := candidateAndDecisionForQuery(t, execution, firstQueryID)
	if len(after) != 1 || after[0].Decision != before[0].Decision || after[0].ID != before[0].ID {
		t.Fatalf("the already-recorded decision changed after invalidation: before=%#v after=%#v",
			before, after)
	}

	// A THIRD run reaching the same registry match must not record a fresh
	// "accepted" influence against a revision that is now quarantined: the
	// chain is walkable precisely because a reader can join decision ->
	// candidate -> revision and see, today, that the revision backing an
	// old "accepted" decision no longer bears authority.
	thirdScope := seedScope
	thirdScope.taskID = pipe056NewTask(t, execution, seedScope)
	thirdScope.revision = "pipe056-transitive-revision-3"
	bindExactFingerprint(t, execution, thirdScope)
	thirdWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, thirdScope, "ReserveFundsForCheckout")
	if outcome, _ := execution.recallKnownAtoms(context.Background(), thirdScope, thirdWorktree); !outcome.Held {
		t.Fatalf("third recall did not hold: %s", outcome.Detail)
	}
	thirdQueryID := "atom-recall-influence:" + thirdScope.taskID.String() + ":" + thirdScope.revision
	thirdCandidates, err := execution.repositories.ListMemoryRetrievalCandidatesForQuery(
		context.Background(), thirdQueryID)
	if err != nil {
		t.Fatalf("list third-pass candidates: %v", err)
	}
	if len(thirdCandidates) != 1 {
		t.Fatalf("expected the third pass to still log the candidate, got %d", len(thirdCandidates))
	}
	thirdDecision, found, err := execution.repositories.GetMemoryRetrievalDecision(
		context.Background(), thirdCandidates[0].ID)
	if err != nil {
		t.Fatalf("get third-pass decision: %v", err)
	}
	if !found {
		t.Fatal("expected a durably recorded rejection for the quarantined candidate, found nothing")
	}
	if thirdDecision.Decision != "rejected" {
		t.Fatalf("third-pass decision = %q, want rejected (the revision is quarantined and must not "+
			"be re-admitted as accepted influence)", thirdDecision.Decision)
	}
	if thirdDecision.ReasonKind != "invalidated-evidence" {
		t.Fatalf("third-pass rejection reason = %q, want invalidated-evidence", thirdDecision.ReasonKind)
	}
}
