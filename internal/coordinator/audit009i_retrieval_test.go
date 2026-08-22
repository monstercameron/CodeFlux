package coordinator

import (
	"context"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/atomdoc"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
	"codeflux.dev/codeflux/internal/redact"
	"codeflux.dev/codeflux/internal/retrieval"
	"codeflux.dev/codeflux/internal/retrievalgate"
	"codeflux.dev/codeflux/internal/storage"
)

// TestAUDIT009i_ProductionRetrievalEligibilityAtomAdmissionAndInfluenceRejectSimilarityWithoutApplicabilityOrAssurance
// covers M07-090: the fake in-memory retrievalArtifact struct plus
// retrieveEvidence/admitAtom functions that used to live in this package are
// replaced with the real production fingerprint (internal/fingerprint),
// exact retrieval and eligibility gate (internal/retrieval.Service.
// RunPreWorkGate over internal/retrievalgate.EvaluateEligibility), atom
// admission (internal/atomdoc.AdmitSourceAtomDocumentation), and influence
// storage (internal/retrieval.Service.RecordInfluence).
//
// The vector-similarity discovery CHANNEL is deliberately not exercised
// end-to-end here: retrieval.Service.similarityHook is an unexported field
// that is nil in every production Service (internal/retrieval/service.go
// never sets it outside that package's own tests), and TestAUDIT026
// (cmd/codeflux-dev/vector_branch_test.go) fails the build if production
// code calls the embedding functions -- a docs/plan.md §0 branch gate this
// packet does not bypass. Production vector retrieval is therefore reported
// as unmeasured/gated, not routed around.
//
// What IS measured directly, against the real production
// retrievalgate.EvaluateEligibility function (not a fake), is the sharpest
// claim AUDIT-009i names: a HIGH-similarity candidate that fails
// applicability is REJECTED, because EligibilityCandidate -- the only input
// EvaluateEligibility can see -- structurally has no field capable of
// carrying a similarity score at all (see retrievalgate/eligibility.go's
// doc comment and structural_test.go). Similarity proposes; only the
// applicability/assurance gates dispose.
func TestAUDIT009i_ProductionRetrievalEligibilityAtomAdmissionAndInfluenceRejectSimilarityWithoutApplicabilityOrAssurance(t *testing.T) {
	t.Run("real exact-repository discovery finds eligible candidates and records both accepted and rejected influence", func(t *testing.T) {
		ctx := t.Context()
		repositories, retrievalService := mustOpenRetrievalRepositories(t)
		projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
		task := audit009iExactFingerprint(t, projectID, repositoryID)

		used := audit009iCreateEligibleRepositoryFact(
			t, repositories, projectID, repositoryID, "run go test ./... before committing",
		)
		rejected := audit009iCreateEligibleRepositoryFact(
			t, repositories, projectID, repositoryID, "run go vet ./... before committing",
		)

		result, err := retrievalService.RunPreWorkGate(ctx, retrieval.PreWorkGateInput{
			QueryID: "audit-009i-query", ProjectID: projectID,
			Boundary: domain.MemoryQueryProjectBoundary{Project: projectID},
			Task:     task,
		})
		if err != nil {
			t.Fatal(err)
		}
		if result.FellBack || result.Considered < 2 || len(result.Eligible) < 2 {
			t.Fatalf("pre-work gate result = %#v", result)
		}
		var usedItem, rejectedItem *retrieval.InfluentialMemoryItem
		for index := range result.Eligible {
			switch result.Eligible[index].RevisionID {
			case used:
				usedItem = &result.Eligible[index]
			case rejected:
				rejectedItem = &result.Eligible[index]
			}
		}
		if usedItem == nil || rejectedItem == nil {
			t.Fatalf("expected both fixture revisions eligible, got %#v", result.Eligible)
		}

		if err := retrievalService.RecordInfluence(
			ctx, *usedItem, retrievalgate.AgentInfluenceActionUsed,
			"matched the task's own validation command",
		); err != nil {
			t.Fatal(err)
		}
		if err := retrievalService.RecordInfluence(
			ctx, *rejectedItem, retrievalgate.AgentInfluenceActionRejected,
			"go vet already runs in CI; redundant for this task",
		); err != nil {
			t.Fatal(err)
		}
		decisions, err := repositories.CountRowsForTest("memory_retrieval_decisions")
		if err != nil {
			t.Fatal(err)
		}
		if decisions < 2 {
			t.Fatalf("durable retrieval decisions = %d, want at least one accepted and one rejected", decisions)
		}

		// The agent cannot launder influence for a candidate the gates never
		// admitted: RecordInfluence is sealed behind the exact decision
		// RunPreWorkGate itself computed, so a hand-built item cannot be used
		// to record acceptance for something ineligible.
		if err := retrievalService.RecordInfluence(
			ctx, retrieval.InfluentialMemoryItem{RevisionID: rejected, CandidateID: "forged-candidate"},
			retrievalgate.AgentInfluenceActionUsed, "trying to force acceptance",
		); err == nil {
			t.Fatal("recorded influence for a hand-built item with no computed eligibility decision")
		}
	})

	t.Run("a high-similarity candidate that fails applicability is rejected regardless of score", func(t *testing.T) {
		projectID, _ := domain.NewProjectID()
		repositoryID, _ := domain.NewRepositoryID()
		otherRepositoryID, _ := domain.NewRepositoryID()
		task := audit009iExactFingerprint(t, projectID, repositoryID)
		revisionID, err := domain.NewMemoryArtifactRevisionID()
		if err != nil {
			t.Fatal(err)
		}

		// The candidate's own applicability predicate is bound to a DIFFERENT
		// repository than the task's, so it must fail regardless of anything
		// discovery reports about it.
		candidate := retrievalgate.EligibilityCandidate{
			RevisionID: revisionID,
			Scope:      domain.MemoryProjectScope{Project: projectID, Repository: repositoryID},
			Applicability: []retrievalgate.ApplicabilityPredicate{{
				Kind:                     retrievalgate.ApplicabilityPredicateKindRepositoryMatch,
				FingerprintSchemaVersion: task.SchemaVersion,
				UnknownFieldBehavior:     retrievalgate.ApplicabilityUnknownFieldReject,
				RepositoryMatch:          otherRepositoryID,
			}},
			Maturity:                    domain.MaturityStateValidated,
			SupportingEvidenceAssurance: []domain.AssuranceLevel{domain.AssuranceLevelRuntimeOnly},
			AdmissibilityDomain:         domain.MemoryDomainCorrectness,
		}
		boundary := domain.MemoryQueryProjectBoundary{Project: projectID}
		decision, err := retrievalgate.EvaluateEligibility(candidate, boundary, task)
		if err != nil {
			t.Fatal(err)
		}
		if decision.Eligible || decision.Reason != retrievalgate.RejectionReasonApplicabilityPredicateFailed {
			t.Fatalf("eligibility decision = %#v, want an applicability rejection", decision)
		}

		// This is what "high similarity" would have looked like for the SAME
		// revision: DiscoveredCandidate is the only type in this package that
		// may carry a SimilarityScore at all, and EvaluateEligibility above
		// never accepted one as a parameter -- there is no argument through
		// which a 0.98 similarity score could have reached, let alone
		// overturned, the applicability rejection just proven.
		highSimilarity := 0.98
		discovered := retrievalgate.DiscoveredCandidate{
			RevisionID:      revisionID,
			Channels:        []retrievalgate.DiscoveryChannel{retrievalgate.DiscoveryChannelVectorSimilarity},
			SimilarityScore: &highSimilarity,
		}
		if err := discovered.Validate(); err != nil {
			t.Fatalf("high-similarity discovery result should itself be well-formed: %v", err)
		}
		if _, err := retrievalgate.NewCandidateProvenance(discovered, decision); err != nil {
			t.Fatal(err)
		}

		// Similarity cannot buy recorded influence either: an ineligible
		// decision structurally refuses to become a "used" or "adapted"
		// influence record no matter how the candidate was discovered.
		if _, err := retrievalgate.RecordAgentInfluence(
			decision, retrievalgate.AgentInfluenceActionUsed, "0.98 similarity looked promising",
		); err == nil {
			t.Fatal("recorded agent influence for a candidate the applicability gate rejected")
		}
	})

	t.Run("atom admission enforces the real documentation contract, not a heading string match", func(t *testing.T) {
		pipeline, err := redact.NewPipeline(nil, redact.Limits{
			MaximumInputBytes: 32 * 1024, MaximumOutputBytes: 16 * 1024,
		})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pipeline.Close)
		atomID, err := domain.NewAtomID()
		if err != nil {
			t.Fatal(err)
		}
		atomVersion, err := atomdoc.NewAtomVersionID(atomID, 1)
		if err != nil {
			t.Fatal(err)
		}
		contractHash, err := atomdoc.ParseContractHash(strings.Repeat("a", 64))
		if err != nil {
			t.Fatal(err)
		}

		admitted, err := atomdoc.AdmitSourceAtomDocumentation(context.Background(), atomdoc.SourceAdmissionInput{
			Candidate:                audit009iLocateSingleCandidate(t, audit009iValidAtomDocSource),
			AtomID:                   atomID,
			AtomVersion:              atomVersion,
			SourceRepositoryRevision: strings.Repeat("f", 40),
			ContractHash:             contractHash,
			RedactionPipeline:        pipeline,
		})
		if err != nil {
			t.Fatal(err)
		}
		if admitted.Status != atomdoc.AdmissionStatusAdmitted || admitted.Revision == nil {
			t.Fatalf("valid atom documentation = %#v", admitted)
		}

		// The fake this test replaces admitted anything whose lowercase-
		// hyphen name and three bare heading strings happened to appear
		// anywhere in the text. The real pipeline enforces the whole
		// field-completeness/order/None schema policy: a document that
		// only states a purpose is rejected, not admitted with gaps.
		incompleteAtomID, err := domain.NewAtomID()
		if err != nil {
			t.Fatal(err)
		}
		incompleteVersion, err := atomdoc.NewAtomVersionID(incompleteAtomID, 1)
		if err != nil {
			t.Fatal(err)
		}
		rejected, err := atomdoc.AdmitSourceAtomDocumentation(context.Background(), atomdoc.SourceAdmissionInput{
			Candidate:                audit009iLocateSingleCandidate(t, audit009iIncompleteAtomDocSource),
			AtomID:                   incompleteAtomID,
			AtomVersion:              incompleteVersion,
			SourceRepositoryRevision: strings.Repeat("f", 40),
			ContractHash:             contractHash,
			RedactionPipeline:        pipeline,
		})
		if err != nil {
			t.Fatal(err)
		}
		if rejected.Status != atomdoc.AdmissionStatusRejected || rejected.Revision != nil {
			t.Fatalf("incomplete atom documentation = %#v, want rejected", rejected)
		}
	})
}

// audit009iExactFingerprint builds a real, valid fingerprint.ExactFingerprint
// bound to projectID/repositoryID, matching the shape
// mustBuildForecastFingerprintInput uses elsewhere in this package.
func audit009iExactFingerprint(
	t *testing.T, projectID domain.ProjectID, repositoryID domain.RepositoryID,
) fingerprint.ExactFingerprint {
	t.Helper()
	exact, err := fingerprint.BuildExactFingerprint(fingerprint.ExactFingerprintInput{
		Project:           projectID,
		Repository:        repositoryID,
		BaseRevision:      domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
		TaskClass:         fingerprint.TaskClassBugFix,
		Risk:              domain.RiskLevelRoutine,
		RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	return exact
}

// audit009iCreateEligibleRepositoryFact persists a real repository-fact
// memory artifact, links real corroborated evidence at
// AssuranceLevelRuntimeOnly (matching audit009iExactFingerprint's required
// assurance), and promotes it to validated maturity -- the same three real
// production storage calls internal/retrieval's own fixtures use
// (CreateMemoryArtifact, RecordMemoryArtifactSupportingEvidence,
// TransitionMemoryArtifactMaturity) -- so the returned revision is eligible
// through the real retrievalgate.EvaluateEligibility gate, not merely
// discoverable.
func audit009iCreateEligibleRepositoryFact(
	t *testing.T,
	repositories *storage.Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	statement string,
) domain.MemoryArtifactRevisionID {
	t.Helper()
	ctx := context.Background()
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewRepositoryFactMemoryContent(domain.RepositoryFactContent{
		Repository: repositoryID, Category: domain.RepositoryFactCategoryTestCommand,
		Statement: statement, Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}

	threadID, err := domain.NewThreadID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateThread(ctx, storage.CreateThread{
		ID: threadID, ProjectID: projectID, RepositoryID: repositoryID, Title: "AUDIT-009i evidence thread",
	}); err != nil {
		t.Fatal(err)
	}
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	task, err := repositories.CreateTask(ctx, storage.CreateTask{
		ID: taskID, ThreadID: threadID, RepositoryID: repositoryID,
		PolicyPreset: domain.PolicyPresetBalanced, ReasoningEffort: domain.ReasoningEffortStandard,
		RiskLevel: domain.RiskLevelRoutine, RequiredAssurance: domain.AssuranceLevelRuntimeOnly,
		IdempotencyKey: "audit-009i-evidence-" + taskID.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	validationID, err := domain.NewValidationID()
	if err != nil {
		t.Fatal(err)
	}
	validation, err := repositories.CreateValidation(ctx, storage.CreateValidation{
		ID: validationID, TaskID: task.ID, State: domain.ValidationStatePassed,
		Severity: domain.ValidationSeverityAdvisory, ProfileName: "audit-009i-profile",
	})
	if err != nil {
		t.Fatal(err)
	}
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	evidence, err := repositories.CreateEvidence(ctx, storage.CreateEvidence{
		ID: evidenceID, ValidationID: validation.ID, TaskID: task.ID,
		AssuranceLevel: domain.AssuranceLevelRuntimeOnly, EvidenceType: "audit-009i-fixture",
		ContentHash: strings.Repeat("a", 64),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := repositories.RecordMemoryArtifactSupportingEvidence(ctx, revisionID, domain.SupportingEvidenceRecord{
		Evidence: evidence.ID, Source: domain.EvidenceSourceKindAutomatedValidationRun,
		Strength: domain.EvidenceStrengthCorroborated,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: revisionID, From: domain.MaturityStateCandidate, To: domain.MaturityStateValidated,
		IdempotencyKey: "audit-009i-promote-" + revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	return revisionID
}

// audit009iValidAtomDocSource is a complete schema-v1 atom documentation
// comment covering every heading internal/atomdoc's field-completeness
// policy requires, so AdmitSourceAtomDocumentation admits it.
const audit009iValidAtomDocSource = `package fixture

// ReserveWidgetInventoryUntilCheckoutExpires reserves a count of widget
// inventory against a checkout session without committing the sale.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Hold scarce widget inventory for one checkout session so two shoppers
//     cannot both complete a sale for the same physical unit.
//   Use when:
//     A checkout session has a stable session identity and the caller needs
//     a short-lived hold before payment capture completes.
//   Do not use when:
//     The caller wants a permanent stock decrement; use CommitWidgetSale for
//     that outcome instead, since a reservation alone never decrements stock.
//   Semantics:
//     Reserves the requested count atomically against available inventory
//     and returns a hold identity; a hold that is never captured or released
//     expires automatically after its configured lifetime.
//   Inputs:
//     - SessionID identifies the checkout session; it must be a previously
//       issued, non-expired session identity.
//     - Count is the number of physical units requested; it must be a
//       positive integer bounded by the catalog's per-order maximum.
//   Outputs:
//     - HoldID identifies the created reservation and is required by the
//       matching release or capture call.
//     - InsufficientInventory indicates the requested count exceeds the
//       currently available count; no hold is created in this case.
//   Preconditions:
//     - The checkout session must exist and must not already hold a
//       reservation for this catalog item.
//   Postconditions:
//     - On success, the reserved count is subtracted from available
//       inventory until the hold is released, captured, or expires.
//   Effects:
//     - Writes one inventory hold row scoped to the checkout session with a
//       single logical reservation identity per session and catalog item.
//   Failure semantics:
//     - InsufficientInventory is a safe, retryable outcome; a storage
//       failure before the hold is durably written is also safe to retry
//       using the same idempotency key.
//   Determinism:
//     The reservation count is deterministic given the same inventory state;
//     the generated hold identity is not deterministic across retries.
//   Idempotency and retry:
//     Logical operation identity is the pair of session identity and catalog
//     item; a retry with the same pair returns the existing hold rather than
//     creating a second one for its configured key lifetime.
//   Reconciliation and compensation:
//     An expired, uncaptured hold is reconciled by an automatic release job;
//     no manual compensation step exists for this atom.
//   Security and privacy:
//     The session identity is treated as a capability-scoped reference and
//     is never logged alongside catalog pricing details.
//   Dependencies and bindings:
//     Depends on the inventory ledger's compare-and-set primitive; behavior
//     assumes the ledger enforces per-item serializable writes.
//   Complexity and limits:
//     Bounded to the catalog's configured per-order maximum count and a
//     fixed maximum hold lifetime measured in minutes.
//   Examples:
//     - A shopper reserving three units of one catalog item during checkout
//       is the representative use.
//     - Requesting zero units is a non-example; the caller must request at
//       least one unit.
//   Verification:
//     Covered by a real-storage integration test asserting exactly one hold
//     row per session and item under concurrent reservation attempts.
//   Retrieval concepts:
//     Inventory hold, checkout reservation, stock lock, oversell prevention.
func ReserveWidgetInventoryUntilCheckoutExpires() {}
`

// audit009iIncompleteAtomDocSource states only a purpose, missing every
// other required heading -- the case the fake admitAtom this test replaces
// would have wrongly admitted, since it only checked for three bare
// substrings anywhere in the text.
const audit009iIncompleteAtomDocSource = `package fixture

// DropWidgetReservation is intentionally underdocumented.
//
//codeflux:atom
// Codeflux atom documentation (schema v1):
//   Purpose:
//     Only states a purpose and nothing else the schema requires.
func DropWidgetReservation() {}
`

func audit009iLocateSingleCandidate(t *testing.T, source string) atomdoc.SourceCandidate {
	t.Helper()
	fileSet := token.NewFileSet()
	file, err := parser.ParseFile(fileSet, "fixture.go", source, parser.ParseComments)
	if err != nil {
		t.Fatalf("parse fixture source: %v", err)
	}
	candidates, err := atomdoc.LocateAtomDeclarationCandidates(fileSet, file)
	if err != nil {
		t.Fatalf("locate atom declaration candidates: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("located %d candidates, want exactly 1", len(candidates))
	}
	return candidates[0]
}
