package planning

import (
	"strings"
	"testing"
)

// TestR38RESOURCE001_FiveKindsCompileDistinctObligations proves the core
// defect this file exists to refuse: declaring one limit per dimension must
// never collapse into a single generic "size" obligation. Every kind
// produces its own ResourceDomainObligation with its own Kind, Bound, and ID.
func TestR38RESOURCE001_FiveKindsCompileDistinctObligations(t *testing.T) {
	declarations := []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(4096), Failure: LimitFailureRefuse, Detail: "provider context window"},
		{Kind: ResourceLimitTotalInput, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(1 << 20), Failure: LimitFailureTruncate, Detail: "total request bytes"},
		{Kind: ResourceLimitObject, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(10_000), Failure: LimitFailureTypedError, Detail: "rows materialized"},
		{Kind: ResourceLimitEdge, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(50_000), Failure: LimitFailureRefuse, Detail: "graph edges walked"},
		{Kind: ResourceLimitRoot, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(64), Failure: LimitFailureRefuse, Detail: "recursion roots"},
	}

	obligations, err := CompileResourceDomainObligations("node-a", declarations)
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if len(obligations) != 5 {
		t.Fatalf("expected 5 distinct obligations, got %d", len(obligations))
	}

	seenKinds := make(map[ResourceLimitKind]bool)
	seenIDs := make(map[string]bool)
	for _, obligation := range obligations {
		if seenKinds[obligation.Kind] {
			t.Fatalf("kind %q appeared more than once in compiled output", obligation.Kind)
		}
		seenKinds[obligation.Kind] = true
		if seenIDs[obligation.Obligation.ID] {
			t.Fatalf("obligation ID %q reused across kinds", obligation.Obligation.ID)
		}
		seenIDs[obligation.Obligation.ID] = true
		if obligation.Obligation.Claim != ClaimBoundary {
			t.Fatalf("kind %q: expected ClaimBoundary, got %q", obligation.Kind, obligation.Obligation.Claim)
		}
		if obligation.Obligation.SourceNodeID != "node-a" {
			t.Fatalf("kind %q: source node not propagated", obligation.Kind)
		}
	}
	for _, kind := range resourceLimitKindOrder {
		if !seenKinds[kind] {
			t.Fatalf("kind %q missing from compiled output", kind)
		}
	}

	// A token obligation and an object obligation must never be
	// interchangeable or merged: their bounds are independent numbers.
	var tokenBound, objectBound ResourceLimitBound
	for _, obligation := range obligations {
		switch obligation.Kind {
		case ResourceLimitToken:
			tokenBound = obligation.Bound
		case ResourceLimitObject:
			objectBound = obligation.Bound
		}
	}
	if tokenBound.Value == objectBound.Value {
		t.Fatalf("token and object bounds coincidentally equal; strengthen the fixture")
	}
}

// TestR38RESOURCE001_MissingFailureSemanticsRefused proves that a declared
// bound with nothing declared to happen when it is exceeded is not a limit
// and is refused for every one of the five kinds, table-driven.
func TestR38RESOURCE001_MissingFailureSemanticsRefused(t *testing.T) {
	for _, kind := range resourceLimitKindOrder {
		kind := kind
		t.Run(string(kind), func(t *testing.T) {
			_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
				{Kind: kind, Authority: AuthorityCoordinator, Bound: BoundedLimit(10)},
			})
			if err == nil {
				t.Fatalf("expected refusal for %s limit with no failure semantics", kind)
			}
			if !strings.Contains(err.Error(), "no failure semantics") {
				t.Fatalf("expected 'no failure semantics' in error, got: %v", err)
			}
		})
	}
}

// TestR38RESOURCE001_UnknownFailureSemanticsRefused proves a caller cannot
// invent a failure mode this compiler does not recognize.
func TestR38RESOURCE001_UnknownFailureSemanticsRefused(t *testing.T) {
	_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(10), Failure: LimitFailureSemantics("retry-forever")},
	})
	if err == nil {
		t.Fatal("expected refusal for unrecognized failure semantics")
	}
}

// TestR38RESOURCE001_UnboundedRecordedExplicitly proves an unbounded limit is
// carried as its own explicit state rather than as a large sentinel number,
// and that it remains distinguishable from a very large but finite bound.
func TestR38RESOURCE001_UnboundedRecordedExplicitly(t *testing.T) {
	const veryLarge = int64(1) << 62
	obligations, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: UnboundedLimit(), Failure: LimitFailureRefuse},
		{Kind: ResourceLimitObject, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(veryLarge), Failure: LimitFailureRefuse},
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	var tokenObligation, objectObligation ResourceDomainObligation
	for _, obligation := range obligations {
		switch obligation.Kind {
		case ResourceLimitToken:
			tokenObligation = obligation
		case ResourceLimitObject:
			objectObligation = obligation
		}
	}
	if !tokenObligation.Bound.Unbounded {
		t.Fatal("expected the token bound to be recorded as explicitly unbounded")
	}
	if tokenObligation.Bound.Value != 0 {
		t.Fatalf("unbounded bound should not carry a numeric sentinel, got Value=%d", tokenObligation.Bound.Value)
	}
	if objectObligation.Bound.Unbounded {
		t.Fatal("a very large finite bound must not be treated as unbounded")
	}
	if objectObligation.Bound.Value != veryLarge {
		t.Fatalf("expected the finite bound preserved exactly, got %d", objectObligation.Bound.Value)
	}
	if !strings.Contains(tokenObligation.Obligation.Statement, "unbounded") {
		t.Fatalf("expected statement to say 'unbounded', got %q", tokenObligation.Obligation.Statement)
	}
	if strings.Contains(objectObligation.Obligation.Statement, "unbounded") {
		t.Fatalf("finite bound's statement should not say 'unbounded', got %q", objectObligation.Obligation.Statement)
	}
}

// TestR38RESOURCE001_InvalidKindRefused proves a generic "size" kind (or any
// other kind outside the five) is refused rather than silently accepted
// under one of the five real dimensions.
func TestR38RESOURCE001_InvalidKindRefused(t *testing.T) {
	_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitKind("size"), Authority: AuthorityCoordinator,
			Bound: BoundedLimit(10), Failure: LimitFailureRefuse},
	})
	if err == nil {
		t.Fatal("expected refusal for an unrecognized resource limit kind")
	}
	if !strings.Contains(err.Error(), "none of the five kinds") {
		t.Fatalf("expected explanation naming the five kinds, got: %v", err)
	}
}

// TestR38RESOURCE001_DuplicateKindConflationRefused proves the exact
// conflation defect named in this file's package doc: declaring the same
// dimension twice for one source node -- which would otherwise merge into
// one obligation -- is refused rather than silently accepted (last write
// wins, or summed, or averaged).
func TestR38RESOURCE001_DuplicateKindConflationRefused(t *testing.T) {
	_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(100), Failure: LimitFailureRefuse},
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(200), Failure: LimitFailureRefuse},
	})
	if err == nil {
		t.Fatal("expected refusal for the same kind declared twice")
	}
	if !strings.Contains(err.Error(), "declared twice") {
		t.Fatalf("expected 'declared twice' in error, got: %v", err)
	}
}

// TestR38RESOURCE001_InvalidBoundRefused proves a negative bound is refused:
// it does not describe anything an implementation can be held to.
func TestR38RESOURCE001_InvalidBoundRefused(t *testing.T) {
	_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator,
			Bound: BoundedLimit(-1), Failure: LimitFailureRefuse},
	})
	if err == nil {
		t.Fatal("expected refusal for a negative bound")
	}
}

// TestR38RESOURCE001_InvalidAuthorityRefused proves an authority outside the
// planning graph's own AuthorityClass set is refused rather than accepted
// blind.
func TestR38RESOURCE001_InvalidAuthorityRefused(t *testing.T) {
	_, err := CompileResourceDomainObligations("node-a", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityClass("anonymous"),
			Bound: BoundedLimit(1), Failure: LimitFailureRefuse},
	})
	if err == nil {
		t.Fatal("expected refusal for an unrecognized authority")
	}
}

// TestR38RESOURCE001_EmptySourceOrDeclarationsRefused covers the boundary
// inputs: no source node ID, and no declarations at all.
func TestR38RESOURCE001_EmptySourceOrDeclarationsRefused(t *testing.T) {
	if _, err := CompileResourceDomainObligations("", []ResourceLimitDeclaration{
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator, Bound: BoundedLimit(1), Failure: LimitFailureRefuse},
	}); err == nil {
		t.Fatal("expected refusal for an empty source node ID")
	}
	if _, err := CompileResourceDomainObligations("node-a", nil); err == nil {
		t.Fatal("expected refusal for zero declarations")
	}
}

// TestR38RESOURCE001_DeterministicOrder proves the compiled output order does
// not depend on declaration order: two calls with the same declarations in
// different order produce the same ordered result.
func TestR38RESOURCE001_DeterministicOrder(t *testing.T) {
	forward := []ResourceLimitDeclaration{
		{Kind: ResourceLimitRoot, Authority: AuthorityCoordinator, Bound: BoundedLimit(1), Failure: LimitFailureRefuse},
		{Kind: ResourceLimitToken, Authority: AuthorityCoordinator, Bound: BoundedLimit(2), Failure: LimitFailureRefuse},
	}
	reversed := []ResourceLimitDeclaration{forward[1], forward[0]}

	forwardResult, err := CompileResourceDomainObligations("node-a", forward)
	if err != nil {
		t.Fatalf("compile forward: %v", err)
	}
	reversedResult, err := CompileResourceDomainObligations("node-a", reversed)
	if err != nil {
		t.Fatalf("compile reversed: %v", err)
	}
	if len(forwardResult) != 2 || len(reversedResult) != 2 {
		t.Fatalf("expected 2 obligations in both results")
	}
	if forwardResult[0].Kind != reversedResult[0].Kind || forwardResult[1].Kind != reversedResult[1].Kind {
		t.Fatalf("compiled order depends on declaration order: forward=%v reversed=%v",
			[]ResourceLimitKind{forwardResult[0].Kind, forwardResult[1].Kind},
			[]ResourceLimitKind{reversedResult[0].Kind, reversedResult[1].Kind})
	}
	if forwardResult[0].Kind != ResourceLimitToken {
		t.Fatalf("expected token before root by the declared kind order, got %q first", forwardResult[0].Kind)
	}
}

// TestResourceLimitKind_Valid discriminates the closed set directly.
func TestResourceLimitKind_Valid(t *testing.T) {
	for _, kind := range resourceLimitKindOrder {
		if !kind.Valid() {
			t.Fatalf("expected %q to be valid", kind)
		}
	}
	for _, invalid := range []ResourceLimitKind{"", "size", "count", "TOKEN"} {
		if invalid.Valid() {
			t.Fatalf("expected %q to be invalid", invalid)
		}
	}
}

// TestLimitFailureSemantics_ZeroValueInvalid proves the zero value is never
// valid, which is what CompileResourceDomainObligations relies on to refuse
// an unset failure mode.
func TestLimitFailureSemantics_ZeroValueInvalid(t *testing.T) {
	var zero LimitFailureSemantics
	if zero != LimitFailureUnspecified {
		t.Fatalf("expected the zero value to equal LimitFailureUnspecified")
	}
	if zero.Valid() {
		t.Fatal("expected the zero value to be invalid")
	}
}

// TestResourceLimitBound_ValidAndString covers both bound shapes' rendering
// and validation.
func TestResourceLimitBound_ValidAndString(t *testing.T) {
	if !UnboundedLimit().Valid() {
		t.Fatal("unbounded should always be valid")
	}
	if UnboundedLimit().String() != "unbounded" {
		t.Fatalf("unexpected string: %q", UnboundedLimit().String())
	}
	if !BoundedLimit(0).Valid() {
		t.Fatal("zero is a valid bound")
	}
	if BoundedLimit(-1).Valid() {
		t.Fatal("a negative bound must be invalid")
	}
	if got := BoundedLimit(42).String(); got != "42" {
		t.Fatalf("unexpected string: %q", got)
	}
}
