package storage

import (
	"errors"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// TestEXT015AMapIsBoundToItsRevisionSoAStaleHitIsUnrepresentable is the property
// the whole design turns on.
//
// EXT-008 measured whole-repository type-checking at 86s cold against 2s warm,
// which is only worth caching if the cache cannot answer for the wrong code. It
// cannot, and not because anything invalidates it: the revision is part of the
// lookup key, so a repository that has moved on misses. This asserts the miss
// rather than trusting the reasoning.
func TestEXT015AMapIsBoundToItsRevisionSoAStaleHitIsUnrepresentable(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 940)
	repositoryID := testRepositoryID(t, 941)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	stored, err := repositories.RecordRepositorySymbolMap(ctx, RecordRepositorySymbolMap{
		ID: "symmap-ext015-0001", RepositoryID: repositoryID,
		RepositoryRevision: "revision-one", MapRevision: "digest-one",
		Extraction: RepositorySymbolMapSyntax, DerivationDuration: 86 * time.Second,
		Symbols: []RepositorySymbolMapSymbol{
			{Name: "Greeter", Kind: "interface", Path: "service/service.go", Line: 3, Exported: true},
			{Name: "Say", Kind: "method", Receiver: "service", Path: "service/service.go", Line: 7, Exported: true},
		},
		References: []RepositorySymbolMapReference{
			{Name: "helper", Path: "service/service.go", Line: 8, ResolvedSymbol: "helper"},
			// Unresolved, and stored as such: a syntax map's reach is a fact
			// about the extractor, not an absence to hide.
			{Name: "Validate", Path: "service/service.go", Line: 9},
		},
		Implementations: []RepositorySymbolMapImplementation{
			{InterfaceName: "Greeter", ConcreteName: "service"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if stored.SymbolCount != 2 || stored.ReferenceCount != 2 || stored.ImplementationCount != 1 {
		t.Fatalf("counts = %d/%d/%d, want 2/2/1",
			stored.SymbolCount, stored.ReferenceCount, stored.ImplementationCount)
	}
	if stored.DerivationDuration != 86*time.Second {
		t.Errorf("derivation duration = %v, want the measured cost preserved",
			stored.DerivationDuration)
	}

	// The revision it was derived at hits.
	found, ok, err := repositories.GetRepositorySymbolMap(
		ctx, repositoryID, "revision-one", RepositorySymbolMapSyntax)
	if err != nil {
		t.Fatal(err)
	}
	if !ok || found.ID != stored.ID {
		t.Fatalf("lookup at the derived revision = %#v, ok=%t, want the stored map", found, ok)
	}

	// A moved revision misses. This is the assertion that makes the cache safe:
	// nothing had to notice the code changed.
	if _, ok, err = repositories.GetRepositorySymbolMap(
		ctx, repositoryID, "revision-two", RepositorySymbolMapSyntax); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("a map derived at revision-one answered for revision-two, so a " +
			"stale hit is representable and the cache can describe code that no " +
			"longer exists")
	}

	// A different precision at the same revision is also a miss: a consumer
	// asking for type-checked results must not silently receive syntax ones.
	if _, ok, err = repositories.GetRepositorySymbolMap(
		ctx, repositoryID, "revision-one", RepositorySymbolMapTypes); err != nil {
		t.Fatal(err)
	} else if ok {
		t.Fatal("a syntax map answered a request for a type-checked one")
	}

	symbols, err := repositories.ListRepositorySymbolMapSymbols(ctx, stored.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(symbols) != 2 || symbols[0].Name != "Greeter" || !symbols[0].Exported {
		t.Fatalf("symbols = %#v, want both preserved in path/line order", symbols)
	}
	if symbols[1].Receiver != "service" {
		t.Errorf("method receiver = %q, want it preserved", symbols[1].Receiver)
	}
	edges, err := repositories.ListRepositorySymbolMapImplementations(ctx, stored.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(edges) != 1 || edges[0].InterfaceName != "Greeter" || edges[0].ConcreteName != "service" {
		t.Fatalf("implementation edges = %#v, want Greeter/service", edges)
	}
}

// TestEXT015RederivingIsIdempotentButDisagreementIsRefused covers the two ways a
// second derivation at one revision can go.
//
// Agreeing is the ordinary case and must be free, so a caller can record without
// first asking whether it already did. Disagreeing means the extractor is not
// deterministic at a fixed revision, and the useful outcome is a loud failure
// where the disagreement appears rather than a cache that returns whichever ran
// last.
func TestEXT015RederivingIsIdempotentButDisagreementIsRefused(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 942)
	repositoryID := testRepositoryID(t, 943)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	first := RecordRepositorySymbolMap{
		ID: "symmap-ext015-0002", RepositoryID: repositoryID,
		RepositoryRevision: "revision-one", MapRevision: "digest-one",
		Extraction: RepositorySymbolMapSyntax,
		Symbols: []RepositorySymbolMapSymbol{
			{Name: "Say", Kind: "method", Receiver: "service", Path: "a.go", Line: 1},
		},
	}
	stored, err := repositories.RecordRepositorySymbolMap(ctx, first)
	if err != nil {
		t.Fatal(err)
	}

	// Same revision, same digest, different row identity: an idempotent hit
	// returning what is already there, not a second row.
	repeat := first
	repeat.ID = "symmap-ext015-0003"
	again, err := repositories.RecordRepositorySymbolMap(ctx, repeat)
	if err != nil {
		t.Fatalf("re-deriving an identical map must be idempotent: %v", err)
	}
	if again.ID != stored.ID {
		t.Fatalf("re-derivation produced %q, want the existing %q", again.ID, stored.ID)
	}

	// Same revision, different digest: refused.
	conflicting := first
	conflicting.ID = "symmap-ext015-0004"
	conflicting.MapRevision = "digest-two"
	if _, err = repositories.RecordRepositorySymbolMap(ctx, conflicting); err == nil {
		t.Fatal("two different maps were accepted for one revision, so the cache " +
			"can hold a derivation nobody can reproduce")
	} else if !errors.Is(err, ErrConflict) {
		t.Errorf("conflicting derivation error = %v, want ErrConflict", err)
	}
}

// TestEXT015AnUnboundedMapIsRefusedRatherThanTruncated covers the bound.
//
// AGENTS.md forbids unbounded database reads, and this is refused at the write
// instead of trimmed at the read on purpose: a map missing half its symbols
// answers "no such symbol" exactly as confidently as a complete one, and the
// caller cannot tell which it is holding.
func TestEXT015AnUnboundedMapIsRefusedRatherThanTruncated(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 944)
	repositoryID := testRepositoryID(t, 945)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	_, err := repositories.RecordRepositorySymbolMap(ctx, RecordRepositorySymbolMap{
		ID: "symmap-ext015-0005", RepositoryID: repositoryID,
		RepositoryRevision: "revision-one", MapRevision: "digest-one",
		Extraction: RepositorySymbolMapSyntax,
		Symbols:    make([]RepositorySymbolMapSymbol, MaximumRepositorySymbolMapRows+1),
	})
	if err == nil {
		t.Fatal("a map past the row bound was accepted")
	}
	if !errors.Is(err, ErrConstraint) {
		t.Errorf("oversized map error = %v, want ErrConstraint", err)
	}
}

// TestEXT015AnUnknownExtractionKindIsRefused keeps the precision vocabulary
// closed.
//
// An unknown kind reaching storage would be a consumer that cannot know what
// precision it is holding, which is the confusion the column exists to prevent.
func TestEXT015AnUnknownExtractionKindIsRefused(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 946)
	repositoryID := testRepositoryID(t, 947)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	if _, err := repositories.RecordRepositorySymbolMap(ctx, RecordRepositorySymbolMap{
		ID: "symmap-ext015-0006", RepositoryID: repositoryID,
		RepositoryRevision: "revision-one", MapRevision: "digest-one",
		Extraction: RepositorySymbolMapExtraction("guessed"),
	}); !errors.Is(err, ErrConstraint) {
		t.Errorf("unknown extraction kind error = %v, want ErrConstraint", err)
	}
	if _, _, err := repositories.GetRepositorySymbolMap(
		ctx, repositoryID, "revision-one", RepositorySymbolMapExtraction("guessed"),
	); !errors.Is(err, ErrConstraint) {
		t.Errorf("unknown extraction kind lookup error = %v, want ErrConstraint", err)
	}
	if _, _, err := repositories.GetRepositorySymbolMap(
		ctx, domain.RepositoryID{}, "revision-one", RepositorySymbolMapSyntax,
	); !errors.Is(err, ErrConstraint) {
		t.Errorf("empty repository lookup error = %v, want ErrConstraint", err)
	}
}
