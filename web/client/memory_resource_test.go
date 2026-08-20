package main

import (
	"testing"
	"time"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
	"codeflux.dev/codeflux/internal/domain"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// MEM-039. The browser carries the refusals through and interprets none of
// them: the reason vocabulary is a storage CHECK constraint and the meaning of
// each value is a governance decision the coordinator owns.

func memoryDetailResponseFixture(
	rejections ...*codefluxv1.MemoryGateRejectionView,
) *codefluxv1.GetMemoryArtifactResponse {
	return &codefluxv1.GetMemoryArtifactResponse{
		Summary: &codefluxv1.MemoryArtifactSummary{
			ArtifactId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_MEMORY_ARTIFACT,
				Value: "mem_0199f2c4-1d1d-7000-8000-0000000000aa",
			},
			RevisionId: &codefluxv1.StableIdentity{
				Kind:  codefluxv1.StableIdentityKind_STABLE_IDENTITY_KIND_MEMORY_ARTIFACT_REVISION,
				Value: "mrv_0199f2c4-1d1d-7000-8000-0000000000bb",
			},
			Kind:     string(domain.MemoryArtifactKindRepositoryFact),
			Maturity: string(domain.MaturityStateValidated),
			Summary:  &codefluxv1.RedactedText{Value: "The suite runs with go test ./..."},
		},
		Lineage:        &codefluxv1.MemoryArtifactLineageView{},
		GateRejections: rejections,
	}
}

// TestDecodeMemoryArtifactDetailCarriesGateRejections is the whole client half
// of MEM-039: the phrase, the count, the date, and the detail all survive.
func TestDecodeMemoryArtifactDetailCarriesGateRejections(t *testing.T) {
	latest := time.Date(2026, 8, 18, 9, 30, 0, 0, time.UTC)
	detail, err := decodeMemoryArtifactDetail(memoryDetailResponseFixture(
		&codefluxv1.MemoryGateRejectionView{
			ReasonKind:   "toolchain-mismatch",
			ReasonPhrase: "the toolchain this memory is bound to is not the one the task uses",
			Count:        5,
			LatestAt:     timestamppb.New(latest),
			LatestDetail: &codefluxv1.RedactedText{Value: "go 1.26.0 is not go 1.25.0"},
		},
	))
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.GateRejections) != 1 {
		t.Fatalf("gate rejections = %#v, want the one group", detail.GateRejections)
	}
	rejection := detail.GateRejections[0]
	switch {
	case rejection.ReasonKind != "toolchain-mismatch":
		t.Fatalf("reason kind = %q", rejection.ReasonKind)
	case rejection.ReasonPhrase != "the toolchain this memory is bound to is not the one the task uses":
		t.Fatalf("reason phrase = %q, want the coordinator's own phrase", rejection.ReasonPhrase)
	case rejection.Count != 5:
		t.Fatalf("count = %d, want 5", rejection.Count)
	case !rejection.LatestAt.Equal(latest):
		t.Fatalf("latest = %v, want %v", rejection.LatestAt, latest)
	case rejection.LatestDetail != "go 1.26.0 is not go 1.25.0":
		t.Fatalf("latest detail = %q", rejection.LatestDetail)
	}
}

// TestDecodeMemoryArtifactDetailKeepsNeverRefusedEmpty: an artifact nothing has
// refused must decode to no rejections rather than to one empty row, which the
// surface would render as a refusal that never happened.
func TestDecodeMemoryArtifactDetailKeepsNeverRefusedEmpty(t *testing.T) {
	detail, err := decodeMemoryArtifactDetail(memoryDetailResponseFixture())
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.GateRejections) != 0 {
		t.Fatalf("gate rejections = %#v, want none", detail.GateRejections)
	}
}
