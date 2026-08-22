package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// mirrorRegisteredAtomAsMemoryReference is PIPE-056's registration-time
// half: it bridges one atom-registry admission (PIPE-048/049,
// atom_documentation_revisions, written by
// agent_stage_registration.go's persistPreparedRegistration) into the
// general project-memory substrate internal/retrieval.Service.RunPreWorkGate
// actually searches.
//
// Why this is necessary, not merely tidy: RunPreWorkGate's own discovery
// (discoverByKind and discoverByAtomName, M21-067/M21-167/168) only ever
// finds domain.MemoryArtifactKindExecutableAtomReference memory-artifact
// revisions -- a substrate nothing wrote into before this change existed
// (grep the repository: NewExecutableAtomReferenceMemoryContent had zero
// production callers). So a registered atom could never legitimately become
// a retrieval.InfluentialMemoryItem, and its reuse could never honestly
// reach the sealed retrieval.Service.RecordInfluence path PIPE-056 requires
// (see internal/retrieval/atom_recall_influence.go's doc comment for the
// other half: what the recall stage does with the mirror this writes).
//
// Promotion to Validated maturity (authority-bearing, MEM-031) reuses this
// run's own PIPE-052 re-verification as its corroborating evidence:
// registerAndRecordProducedDeclarations (agent_stage_recall.go) only ever
// calls into this file once this run's atom-verification held AND its
// mutation score held -- see that function's own doc comment ("tests that
// cannot detect a planted defect cannot vouch for reuse"). Recording an
// EvidenceSourceKindAutomatedValidationRun evidence link is therefore not a
// fabricated claim manufactured to clear the maturity gate; it is the exact
// fact that already gated registration itself, given a durable evidence
// shape a later eligibility check can read back. It is corroborated, not
// agent self-report, so domain.AuthorizeMemoryArtifactMaturityGrant's
// non-self-report requirement is satisfied honestly rather than bypassed.
//
// Best-effort throughout, matching every other registration write in this
// package's posture (see registerAndRecordProducedDeclarations's own doc
// comment): a mirror that could not be written or promoted must never fail
// atom registration itself, which already happened and is the stronger,
// already-recorded fact.
//
// Known, stated limitation: a retried registration of the SAME atom-
// documentation revision mints a second memory-artifact identity rather
// than reusing the first, because domain identities must be valid UUIDv7s
// and cannot be derived deterministically from the atom-documentation
// revision ID the way this package's SHA-256-keyed idempotency keys
// elsewhere are. A harmless duplicate mirror is not a correctness defect
// recall or eligibility act on -- discovery returns every matching revision
// it finds, and recall's own lookup (findAtomReferenceMemoryRevision) takes
// the first one -- but it is not perfectly idempotent, and this says so
// rather than implying otherwise.
func (execution *AgentExecution) mirrorRegisteredAtomAsMemoryReference(
	ctx context.Context,
	scope agentScope,
	documentation storage.AtomDocumentationRevision,
	canonicalName string,
) {
	if execution == nil || execution.repositories == nil ||
		scope.projectID.IsZero() || scope.repositoryID.IsZero() ||
		documentation.AtomID.IsZero() {
		return
	}
	if canonicalName == "" {
		canonicalName = documentation.AtomID.String()
	}
	content, err := domain.NewExecutableAtomReferenceMemoryContent(domain.ExecutableAtomReferenceContent{
		Repository:    scope.repositoryID,
		Atom:          documentation.AtomID,
		CanonicalName: canonicalName,
		Binding: domain.RevisionBinding{
			Known: true, ExactRevision: scope.revision,
		},
	})
	if err != nil {
		tracef("memory", "atom reference memory content invalid for atom %s: %s",
			documentation.AtomID, err)
		return
	}
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		return
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		return
	}
	created, err := execution.repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: scope.projectID,
		ScopeRepositoryID: &scope.repositoryID, Content: content,
		IdempotencyKey: "atom-reference:" + documentation.RevisionID.String() + ":" + artifactID.String(),
	})
	if err != nil {
		tracef("memory", "atom reference memory artifact could not be created for atom %s: %s",
			documentation.AtomID, err)
		return
	}
	execution.promoteAtomReferenceEvidence(ctx, scope, created.ArtifactID, created.RevisionID)
}

// promoteAtomReferenceEvidence records this run's own atom re-verification
// as corroborated, non-self-report evidence for one freshly mirrored
// ExecutableAtomReference revision, and attempts the Candidate->Validated
// maturity transition it authorizes. Best-effort: a failure at any step
// leaves the mirror at Candidate maturity, honestly undiscoverable by
// RunPreWorkGate (domain.MaturityState.DiscoverableForRetrieval), rather
// than fabricating authority it did not earn.
func (execution *AgentExecution) promoteAtomReferenceEvidence(
	ctx context.Context,
	scope agentScope,
	artifactID domain.MemoryArtifactID,
	revisionID domain.MemoryArtifactRevisionID,
) {
	if scope.taskID.IsZero() {
		return
	}
	validationID, err := domain.NewValidationID()
	if err != nil {
		return
	}
	summary := "this run's own PIPE-052 case-synthesis re-verification and mutation score held for this atom before registration"
	if _, err := execution.repositories.CreateValidation(ctx, storage.CreateValidation{
		ID: validationID, TaskID: scope.taskID,
		State: domain.ValidationStatePassed, Severity: domain.ValidationSeverityAdvisory,
		ProfileName:     "atom-reuse-registration",
		SummaryRedacted: &summary,
	}); err != nil {
		return
	}
	evidenceID, err := domain.NewEvidenceID()
	if err != nil {
		return
	}
	contentDigest := sha256.Sum256([]byte("atom-reuse-registration:" + revisionID.String()))
	if _, err := execution.repositories.CreateEvidence(ctx, storage.CreateEvidence{
		ID: evidenceID, ValidationID: validationID, TaskID: scope.taskID,
		AssuranceLevel:  domain.AssuranceLevelRuntimeOnly,
		EvidenceType:    "atom-verification",
		ContentHash:     hex.EncodeToString(contentDigest[:]),
		SummaryRedacted: summary,
	}); err != nil {
		return
	}
	if err := execution.repositories.RecordMemoryArtifactSupportingEvidence(ctx, revisionID, domain.SupportingEvidenceRecord{
		Evidence: evidenceID, Source: domain.EvidenceSourceKindAutomatedValidationRun,
		Strength: domain.EvidenceStrengthCorroborated,
	}); err != nil {
		return
	}
	_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx, storage.TransitionMemoryArtifactMaturity{
		RevisionID: revisionID, From: domain.MaturityStateCandidate, To: domain.MaturityStateValidated,
		IdempotencyKey: "atom-reference-validate:" + revisionID.String(),
	})
}
