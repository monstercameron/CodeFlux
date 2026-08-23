package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestPIPE050_ReuseDecisionNamesRegisteredAtomEvidenceAndVerifiedRevision
// covers PIPE-050's own wording directly: "a `reuse` decision names the
// registered atom, its evidence, and its verified revision".
//
// bindRecallDecisions alone (PIPE-051) only ever names the matching
// function and the stored artifact it was found in. This drives two real
// tasks in the same project through a real SQLite database: the first
// registers "ReserveFundsForCheckout" for real, at repository revision
// "rev-one-1111111", through the exact registerAndRecordProducedDeclarations
// path TestPIPE048 exercises; the second reuses the same contract by an
// exact contract-hash match and must additionally carry the registered
// atom's own identity, its documentation revision, and the FIRST run's
// verified repository revision -- not the second run's own, which is the
// discriminating assertion: naming the wrong revision would still pass a
// test that only checked the field is non-empty.
func TestPIPE050_ReuseDecisionNamesRegisteredAtomEvidenceAndVerifiedRevision(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)

	firstTaskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, execution.repositories, scope.projectID, scope.repositoryID, firstTaskID)
	firstScope := agentScope{
		projectID: scope.projectID, repositoryID: scope.repositoryID,
		taskID: firstTaskID, revision: "rev-one-1111111",
	}
	firstWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	seedUnitVerificationProvenBy(t, execution, firstScope, "ReserveFundsForCheckout")
	firstOutcome, _ := execution.recallKnownAtoms(context.Background(), firstScope, firstWorktree)
	if !firstOutcome.Held {
		t.Fatalf("first run's recall did not hold: %s", firstOutcome.Detail)
	}
	if registered, _ := firstOutcome.Evidence["atoms_registered"].(int); registered != 1 {
		t.Fatalf("expected the first run to register exactly one atom, got %v",
			firstOutcome.Evidence["atoms_registered"])
	}

	// The second run's own stored-source search (PIPE-051) needs its own
	// candidate independent of the registry, exactly as every other recall
	// test in this package seeds it: storeKnownArtifact records the same
	// source as the project's earlier stored source.
	storeKnownArtifact(t, execution, scope.projectID, atomRegistrationFixtureSource)
	secondWorktree := recallWorktree(t, atomRegistrationFixtureSource)
	outcome, _ := execution.recallKnownAtoms(context.Background(), scope, secondWorktree)
	if !outcome.Held {
		t.Fatalf("second run's recall did not hold: %s", outcome.Detail)
	}

	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok {
		t.Fatalf("evidence carries no decision map: %v", outcome.Evidence)
	}
	decision, ok := decisions["ReserveFundsForCheckout"]
	if !ok || decision.Decision != "reuse" {
		t.Fatalf("expected a reuse decision for ReserveFundsForCheckout, got %+v", decision)
	}

	registryBacked, ok := outcome.Evidence["registry_backed_reuse"].(map[string]registryEvidence)
	if !ok {
		t.Fatalf("evidence carries no registry_backed_reuse map: %v", outcome.Evidence)
	}
	evidence, ok := registryBacked["ReserveFundsForCheckout"]
	if !ok {
		t.Fatalf("reuse decision carries no registry evidence: %v", registryBacked)
	}
	if evidence.AtomID == "" {
		t.Fatal("registry evidence names no registered atom")
	}
	if evidence.DocumentationRevisionID == "" {
		t.Fatal("registry evidence names no documentation revision")
	}
	if evidence.VerifiedRepositoryRevision != "rev-one-1111111" {
		t.Fatalf("registry evidence names verified revision %q, want the first "+
			"run's own %q -- not the second run's own revision, and not empty",
			evidence.VerifiedRepositoryRevision, "rev-one-1111111")
	}
}

// TestPIPE050_RegistryEvidenceDoesNotLeakOntoADowngradedDecision proves the
// README's rule that reuse never skips this run's own tests, specifically
// against the new registry-evidence path added here: PIPE-052 already
// downgrades a contract-hash match to a written justification when this
// run's own atom-verification failed for that attempt. This confirms
// bindRegistryEvidenceForReuse honours that downgrade rather than
// re-admitting registry-grade evidence for a decision recall itself refused
// to trust -- naming registry evidence for a decision that is not "reuse"
// would let a caller reasonably read the presence of that evidence as an
// endorsement recall never gave.
//
// Proven to discriminate: calling bindRegistryEvidenceForReuse against the
// pre-downgrade decisions map (skipping admitReuseDecisions) reports registry
// evidence for the same atom; calling it against the actual post-downgrade
// map, as recallKnownAtomsWithCandidates does, reports none.
func TestPIPE050_RegistryEvidenceDoesNotLeakOntoADowngradedDecision(t *testing.T) {
	execution, scope, _, _ := mustOpenRunEpisodeFixture(t)
	execution.redactor = registrationTestRedactionPipeline(t)

	firstTaskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, execution.repositories, scope.projectID, scope.repositoryID, firstTaskID)
	firstScope := agentScope{
		projectID: scope.projectID, repositoryID: scope.repositoryID,
		taskID: firstTaskID, revision: "rev-one-1111111",
	}
	firstOutcome, _ := execution.recallKnownAtoms(context.Background(),
		firstScope, recallWorktree(t, atomRegistrationFixtureSource))
	if !firstOutcome.Held {
		t.Fatalf("first run's recall did not hold: %s", firstOutcome.Detail)
	}

	storeKnownArtifact(t, execution, scope.projectID, atomRegistrationFixtureSource)

	// This attempt's own atom-verification is recorded FAILED before recall
	// runs, the same seeding TestPIPE052_ReuseIsNotAdmittedWhenThisRuns
	// VerificationFailed uses.
	if _, err := execution.repositories.RecordPipelineStageResult(context.Background(),
		storage.RecordPipelineStage{
			TaskID: scope.taskID, Attempt: 1, Stage: pipeline.StageAtomVerification,
			State: pipeline.StateFailed, DetailRedacted: "a test failed this attempt",
		}); err != nil {
		t.Fatalf("seed a failing atom-verification row: %v", err)
	}

	outcome, _ := execution.recallKnownAtoms(context.Background(),
		scope, recallWorktree(t, atomRegistrationFixtureSource))
	if !outcome.Held {
		t.Fatalf("second run's recall did not hold: %s", outcome.Detail)
	}

	decisions, ok := outcome.Evidence["decisions"].(map[string]recallDecision)
	if !ok {
		t.Fatalf("evidence carries no decision map: %v", outcome.Evidence)
	}
	decision := decisions["ReserveFundsForCheckout"]
	if decision.Decision != "write" {
		t.Fatalf("expected PIPE-052 to downgrade the match to write, got %+v", decision)
	}

	registryBacked, ok := outcome.Evidence["registry_backed_reuse"].(map[string]registryEvidence)
	if !ok {
		t.Fatalf("evidence carries no registry_backed_reuse map: %v", outcome.Evidence)
	}
	if _, present := registryBacked["ReserveFundsForCheckout"]; present {
		t.Fatalf("registry evidence was reported for a decision PIPE-052 downgraded "+
			"to write: %v", registryBacked)
	}
}

// TestPIPE050_IncompleteRegistryRowRefusesTheReuseDecision covers
// bindRegistryEvidenceForReuse's own typed refusal directly.
//
// A registry row this malformed cannot be produced through the ordinary
// repository writer (storage.CreateAtomDocumentationRevision validates its
// own AtomDocumentationRevision before admitting it), so this test builds
// the row as an isolated in-memory fixture rather than attempting to corrupt
// a shared database mid-test -- the same posture AGENTS.md's testing
// guidance asks for when the defect cannot be safely reproduced against a
// file other sessions may also be using.
func TestPIPE050_IncompleteRegistryRowRefusesTheReuseDecision(t *testing.T) {
	hash := mustContractHash(t, "shape-only-hash-for-this-test")
	decisions := map[string]recallDecision{
		"Sum": {Decision: "reuse", MatchedFunction: "Sum", MatchedArtifact: "artifact-1", ContractHash: hash.String()},
	}

	cases := []struct {
		name     string
		revision storage.AtomDocumentationRevision
	}{
		{"no atom id", storage.AtomDocumentationRevision{
			RevisionID: mustDocumentationRevisionID(t), SourceRepositoryRevision: "abc123",
		}},
		{"no revision id", storage.AtomDocumentationRevision{
			AtomID: mustAtomID(t), SourceRepositoryRevision: "abc123",
		}},
		{"no repository revision", storage.AtomDocumentationRevision{
			AtomID: mustAtomID(t), RevisionID: mustDocumentationRevisionID(t),
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			registry := map[atomdoc.ContractHash]storage.AtomDocumentationRevision{hash: testCase.revision}
			evidence, err := bindRegistryEvidenceForReuse(decisions, registry)
			if err == nil {
				t.Fatalf("expected a refusal for an incomplete registry row, got evidence %v", evidence)
			}
			if !errors.Is(err, ErrRegistryEvidenceIncomplete) {
				t.Fatalf("error does not wrap ErrRegistryEvidenceIncomplete: %v", err)
			}
			if !containsSubstring(err.Error(), "Sum") {
				t.Fatalf("refusal does not name the affected contract: %v", err)
			}
		})
	}
}

// TestPIPE050_NoRegistryRowIsNotARefusal is the negative control for
// TestPIPE050_IncompleteRegistryRowRefusesTheReuseDecision: a reuse decision
// whose contract hash has no registry row at all -- the ordinary case before
// PIPE-048 populates one, or for a contract only ever found in stored source
// -- must not be refused. Only a row that DOES match and IS incomplete is a
// refusal; a decision the registry has nothing to say about is a coverage
// gap, not a defect.
func TestPIPE050_NoRegistryRowIsNotARefusal(t *testing.T) {
	hash := mustContractHash(t, "no-registry-row-for-this-hash")
	decisions := map[string]recallDecision{
		"Sum":        {Decision: "reuse", MatchedFunction: "Sum", MatchedArtifact: "artifact-1", ContractHash: hash.String()},
		"NeverBuilt": {Decision: "write", Justification: "no project function shares this contract"},
	}
	evidence, err := bindRegistryEvidenceForReuse(decisions, nil)
	if err != nil {
		t.Fatalf("an empty registry must not refuse a reuse decision: %v", err)
	}
	if len(evidence) != 0 {
		t.Fatalf("expected no registry evidence when the registry is empty, got %v", evidence)
	}
}

// pipe050HexDigest hashes label into a stable 64-character lowercase hex
// string, the payload shape every content-addressed identity type in this
// repository (atomdoc.ContractHash, DocumentationRevisionID, domain identity
// types) requires.
func pipe050HexDigest(label string) string {
	sum := sha256.Sum256([]byte(label))
	return hex.EncodeToString(sum[:])
}

// mustContractHash builds a syntactically valid atomdoc.ContractHash from an
// arbitrary label, for tests that only need a stable, distinct key and do
// not care what contract it represents.
func mustContractHash(t *testing.T, label string) atomdoc.ContractHash {
	t.Helper()
	hash, err := atomdoc.ParseContractHash(pipe050HexDigest(label))
	if err != nil {
		t.Fatalf("construct contract hash fixture: %v", err)
	}
	return hash
}

func mustAtomID(t *testing.T) domain.AtomID {
	t.Helper()
	id, err := domain.NewAtomID()
	if err != nil {
		t.Fatalf("construct atom id fixture: %v", err)
	}
	return id
}

func mustDocumentationRevisionID(t *testing.T) atomdoc.DocumentationRevisionID {
	t.Helper()
	id, err := atomdoc.ParseDocumentationRevisionID("adr_" + pipe050HexDigest("revision-fixture"))
	if err != nil {
		t.Fatalf("construct documentation revision id fixture: %v", err)
	}
	return id
}
