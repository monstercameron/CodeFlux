package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
)

// MEM-023, against real SQLite. RoutingEvidenceContent's write path
// (CreateMemoryArtifact) and read path (GetLatestMemoryArtifactRevision) are
// MEM-051's, unmodified here; this file only adds the guarded reader,
// GetRoutingEvidenceForCurrentProjection, and exercises it end to end.

func mem023RoutingEvidenceFixture(t *testing.T) (*Repositories, domain.ProjectID, domain.RepositoryID) {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 22300)
	repositoryID := testRepositoryID(t, 22301)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	return repositories, projectID, repositoryID
}

func mem023MintRoutingEvidence(
	t *testing.T,
	repositories *Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	projectionVersion string,
	idempotencyKey string,
) domain.MemoryArtifactID {
	t.Helper()
	content, err := domain.NewRoutingEvidenceMemoryContent(domain.RoutingEvidenceContent{
		Repository:        repositoryID,
		RoutingKey:        "mem023-fixture-key",
		ProjectionVersion: projectionVersion,
		RungObserved:      "rung-1",
		ReachedBy:         domain.RoutingEvidenceClimbed,
		Attempts:          1,
		Accepted:          true,
	})
	if err != nil {
		t.Fatalf("build routing evidence content: %v", err)
	}
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(t.Context(), CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: idempotencyKey,
	}); err != nil {
		t.Fatalf("mint routing evidence: %v", err)
	}
	return artifactID
}

// TestMEM023_ReadUnderTheCurrentProjectionVersionSucceeds is the positive
// control: a routing-evidence row written under exactly
// fingerprint.RoutingKeyProjectionVersion round-trips through the guarded
// reader with no refusal. Without this passing, the refusal tests below
// would prove nothing -- a reader that refuses everything looks identical to
// a reader that correctly refuses only version mismatches.
func TestMEM023_ReadUnderTheCurrentProjectionVersionSucceeds(t *testing.T) {
	ctx := t.Context()
	repositories, projectID, repositoryID := mem023RoutingEvidenceFixture(t)
	artifactID := mem023MintRoutingEvidence(
		t, repositories, projectID, repositoryID, fingerprint.RoutingKeyProjectionVersion, "current-version")

	routing, err := repositories.GetRoutingEvidenceForCurrentProjection(ctx, artifactID)
	if err != nil {
		t.Fatalf("a current-projection-version row was refused, so the refusal tests below prove nothing: %v", err)
	}
	if routing.RoutingKey != "mem023-fixture-key" {
		t.Fatalf("routing key = %q", routing.RoutingKey)
	}
	if routing.ProjectionVersion != fingerprint.RoutingKeyProjectionVersion {
		t.Fatalf("projection version = %q", routing.ProjectionVersion)
	}
}

// TestMEM023_ReadUnderAnOlderProjectionVersionIsRefused writes a row under a
// projection version one bump older than current (simulating a row written
// before a band edge moved) and asserts the guarded reader refuses it with
// the typed error naming both versions.
func TestMEM023_ReadUnderAnOlderProjectionVersionIsRefused(t *testing.T) {
	ctx := t.Context()
	repositories, projectID, repositoryID := mem023RoutingEvidenceFixture(t)
	const olderVersion = "routing-key-v0"
	artifactID := mem023MintRoutingEvidence(t, repositories, projectID, repositoryID, olderVersion, "older-version")

	_, err := repositories.GetRoutingEvidenceForCurrentProjection(ctx, artifactID)
	if err == nil {
		t.Fatal("a row written under an older projection version was read as current")
	}
	var mismatch *fingerprint.RoutingKeyProjectionVersionMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("error is not *fingerprint.RoutingKeyProjectionVersionMismatchError: %v (%T)", err, err)
	}
	if mismatch.RecordVersion != olderVersion {
		t.Fatalf("mismatch.RecordVersion = %q, want %q", mismatch.RecordVersion, olderVersion)
	}
	if mismatch.CurrentVersion != fingerprint.RoutingKeyProjectionVersion {
		t.Fatalf("mismatch.CurrentVersion = %q, want %q", mismatch.CurrentVersion, fingerprint.RoutingKeyProjectionVersion)
	}
}

// TestMEM023_UnversionedLegacyRowIsRefusedNeverReadAsCurrent simulates a row
// that predates projection versioning entirely: RoutingEvidenceContent.
// Validate refuses an empty ProjectionVersion at write time (MEM-051), so no
// ordinary caller can produce this row through CreateMemoryArtifact -- which
// is exactly why it has to be forced in directly against the stored JSON,
// the way this package's other adversarial-row tests already reach past the
// Go-level write path to prove a REAL legacy artifact, from before this
// field existed, is refused rather than silently read as current.
func TestMEM023_UnversionedLegacyRowIsRefusedNeverReadAsCurrent(t *testing.T) {
	ctx := t.Context()
	repositories, projectID, repositoryID := mem023RoutingEvidenceFixture(t)
	artifactID := mem023MintRoutingEvidence(
		t, repositories, projectID, repositoryID, fingerprint.RoutingKeyProjectionVersion, "will-be-superseded")

	firstRevision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		t.Fatal(err)
	}

	// memory_artifact_revisions_immutable_content (migrations/000025, carried
	// through the MEM-051 rebuild in 000074) refuses an UPDATE of content_json
	// on any existing row, so a genuine legacy row -- one written before
	// MEM-023's ProjectionVersion field was ever required to be non-empty --
	// cannot be simulated by editing revision 1 in place. It is simulated the
	// way MEM-060's correction path actually produces a second revision:
	// insertMemoryArtifactRevision directly (memory_artifact_repository.go,
	// unmodified), reaching past domain.RoutingEvidenceContent.Validate the
	// same way CreateMemoryArtifact would refuse to -- because Validate
	// requires a non-empty ProjectionVersion and so no ordinary caller could
	// ever produce this row through the Go write path. GetLatestMemoryArtifactRevision
	// orders by revision_number DESC, so this becomes "latest" once inserted.
	legacyContent := map[string]any{
		"kind": "routing-evidence",
		"routing_evidence": map[string]any{
			"repository":         repositoryID.String(),
			"routing_key":        "mem023-fixture-key",
			"projection_version": "",
			"rung_observed":      "rung-1",
			"reached_by":         "climbed",
			"attempts":           1,
			"accepted":           true,
		},
	}
	encodedContent, err := json.Marshal(legacyContent)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(encodedContent)
	legacyRevisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		return insertMemoryArtifactRevision(ctx, transaction, memoryArtifactRevisionInsert{
			RevisionID:            legacyRevisionID,
			ArtifactID:            artifactID,
			RevisionNumber:        2,
			Kind:                  domain.MemoryArtifactKindRoutingEvidence,
			ContentRepositoryID:   repositoryID,
			ContentJSON:           string(encodedContent),
			ContentSHA256:         hex.EncodeToString(sum[:]),
			Binding:               nil, // exempt kind, same as the first revision
			SupersedesRevisionID:  &firstRevision.RevisionID,
			CreatedFromCorrection: true,
			IdempotencyKey:        "legacy-unversioned-row",
			CreatedAtMicros:       1,
		})
	}); err != nil {
		t.Fatalf("insert legacy unversioned revision: %v", err)
	}

	_, err = repositories.GetRoutingEvidenceForCurrentProjection(ctx, artifactID)
	if err == nil {
		t.Fatal("an unversioned legacy routing-evidence row was read as the current projection version")
	}
	var mismatch *fingerprint.RoutingKeyProjectionVersionMismatchError
	if !errors.As(err, &mismatch) {
		t.Fatalf("error is not *fingerprint.RoutingKeyProjectionVersionMismatchError: %v (%T)", err, err)
	}
	if mismatch.RecordVersion != "" {
		t.Fatalf("mismatch.RecordVersion = %q, want empty (unversioned)", mismatch.RecordVersion)
	}
}

// TestMEM023_ReadGuardRefusesANonRoutingEvidenceArtifact asserts the guard's
// other refusal: an artifact ID that resolves to some other memory-artifact
// kind is refused rather than silently returning a zero-value routing key
// that would compare equal to nothing meaningful.
func TestMEM023_ReadGuardRefusesANonRoutingEvidenceArtifact(t *testing.T) {
	ctx := t.Context()
	repositories, projectID, repositoryID := mem023RoutingEvidenceFixture(t)

	payload, err := domain.NewObservationHypothesisContent(repositoryID, "mem023 fixture: not routing evidence")
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewObservationHypothesisMemoryContent(payload)
	if err != nil {
		t.Fatal(err)
	}
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: "not-routing-evidence",
	}); err != nil {
		t.Fatalf("mint non-routing-evidence artifact: %v", err)
	}

	_, err = repositories.GetRoutingEvidenceForCurrentProjection(ctx, artifactID)
	if err == nil {
		t.Fatal("a non-routing-evidence artifact was read as routing evidence")
	}
	if !errors.Is(err, ErrMemoryArtifactNotRoutingEvidence) {
		t.Fatalf("error is not ErrMemoryArtifactNotRoutingEvidence: %v", err)
	}
}
