package storage

import (
	"context"
	"fmt"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/fingerprint"
)

// MEM-023 (docs/plan.md "Routing Evidence Keys", docs/memory-subsystem.md
// §4.18). RoutingEvidenceContent (internal/domain/memory_new_kinds.go) has
// carried a RoutingKey and a ProjectionVersion since MEM-051 widened the
// memory-artifact kind vocabulary, and every write already round-trips
// through the ordinary CreateMemoryArtifact / GetLatestMemoryArtifactRevision
// path (memory_artifact_repository.go, unmodified by this file). What did
// not exist is a reader that refuses a row recorded under a projection
// version other than fingerprint.RoutingKeyProjectionVersion -- until this
// file, GetLatestMemoryArtifactRevision would hand back routing evidence
// from ANY projection version with no signal that its RoutingKey describes a
// different, incomparable partition of the task space.
//
// This is the seam MEM-024..MEM-030's rung-seeding lane should read routing
// evidence through: call GetRoutingEvidenceForCurrentProjection rather than
// GetLatestMemoryArtifactRevision followed by an unchecked read of
// revision.Content.RoutingEvidence.

// ErrMemoryArtifactNotRoutingEvidence is returned when the artifact resolved
// by GetRoutingEvidenceForCurrentProjection is not, in fact, a routing
// evidence artifact.
var ErrMemoryArtifactNotRoutingEvidence = fmt.Errorf("memory artifact is not routing evidence")

// GetRoutingEvidenceForCurrentProjection reads the latest revision of a
// routing-evidence memory artifact and applies MEM-023's refusal before
// returning it: a revision whose RoutingEvidenceContent.ProjectionVersion is
// not exactly fingerprint.RoutingKeyProjectionVersion is refused with
// *fingerprint.RoutingKeyProjectionVersionMismatchError rather than handed
// back, including a legacy row whose ProjectionVersion is empty. There is no
// best-effort path: a caller that receives a nil error has a routing key
// produced under the exact projection version it asked for, and a caller
// that receives the typed error can name both versions to a person or a
// quarantine path without guessing at their meaning.
func (repositories *Repositories) GetRoutingEvidenceForCurrentProjection(
	ctx context.Context,
	artifactID domain.MemoryArtifactID,
) (domain.RoutingEvidenceContent, error) {
	revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
	if err != nil {
		return domain.RoutingEvidenceContent{}, err
	}
	if revision.Content.Kind != domain.MemoryArtifactKindRoutingEvidence || revision.Content.RoutingEvidence == nil {
		return domain.RoutingEvidenceContent{}, fmt.Errorf(
			"%w: %s is %q", ErrMemoryArtifactNotRoutingEvidence, artifactID, revision.Content.Kind)
	}
	routing := *revision.Content.RoutingEvidence
	if err := fingerprint.RequireCurrentRoutingKeyProjectionVersion(routing.ProjectionVersion); err != nil {
		return domain.RoutingEvidenceContent{}, err
	}
	return routing, nil
}
