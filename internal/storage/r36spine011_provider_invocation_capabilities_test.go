package storage

import (
	"context"
	"errors"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// TestR36SPINE011_StructuredPlanningCallRecordsToolsFalse proves the exact
// requirement in the ticket's own words: a structured planning call -- one
// that carries no approved tools -- durably records tools_approved=0 and no
// approved-tool list, not the adapter's general capability standing in for
// what this specific invocation actually had.
func TestR36SPINE011_StructuredPlanningCallRecordsToolsFalse(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8100)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8101)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8102)

	recorded, err := repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: false,
	})
	if err != nil {
		t.Fatal(err)
	}
	if recorded.ToolsApproved {
		t.Fatalf("structured planning call recorded ToolsApproved=true, want false")
	}
	if len(recorded.ApprovedToolNames) != 0 {
		t.Fatalf("structured planning call recorded tool names %v, want none", recorded.ApprovedToolNames)
	}

	read, found, err := repositories.GetProviderInvocationCapabilities(ctx, request.ID)
	if err != nil || !found {
		t.Fatalf("read back = found=%v err=%v", found, err)
	}
	if read.ToolsApproved || len(read.ApprovedToolNames) != 0 {
		t.Fatalf("read back capabilities = %#v, want tools=false and no names", read)
	}
}

// TestR36SPINE011_ToolBearingCallRecordsExactApprovedSet proves the mirror
// requirement: an ordinary tool-bearing call records the exact approved tool
// set it actually had, sorted and deduplicated, not merely "tools=true".
func TestR36SPINE011_ToolBearingCallRecordsExactApprovedSet(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8110)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8111)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8112)

	recorded, err := repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: true,
		ApprovedToolNames: []string{"read-file", "patch", "search-text"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"patch", "read-file", "search-text"}
	if !recorded.ToolsApproved || len(recorded.ApprovedToolNames) != len(want) {
		t.Fatalf("recorded capabilities = %#v", recorded)
	}
	for index, name := range want {
		if recorded.ApprovedToolNames[index] != name {
			t.Fatalf("approved tool names = %v, want sorted %v", recorded.ApprovedToolNames, want)
		}
	}
}

// TestR36SPINE011_ACapabilityNotActuallyHeldIsNeverRecordedAsPresent is the
// negative half of the ticket's own Verify condition: recording an EMPTY
// approved-tool list while claiming ToolsApproved=true -- exactly the shape
// of a caller falsely upgrading "no tools" to "tools present" -- is refused
// rather than silently accepted with a capability the invocation never had.
func TestR36SPINE011_ACapabilityNotActuallyHeldIsNeverRecordedAsPresent(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8120)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8121)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8122)

	_, err := repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: true, ApprovedToolNames: nil,
	})
	if err == nil {
		t.Fatal("claiming tools approved with no named tool was accepted, want refused")
	}

	_, err = repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: false,
		ApprovedToolNames: []string{"read-file"},
	})
	if err == nil {
		t.Fatal("claiming tools not approved while naming a tool was accepted, want refused")
	}

	_, found, err := repositories.GetProviderInvocationCapabilities(ctx, request.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("an invalid recording attempt left a row behind, want none")
	}
}

// TestR36SPINE011_RecordingIsIdempotentByLogicalRequest proves a retry of the
// same capability facts against the same logical request is a no-op read
// rather than a duplicate write.
func TestR36SPINE011_RecordingIsIdempotentByLogicalRequest(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8130)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8131)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8132)
	input := RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: true,
		ApprovedToolNames: []string{"build", "test"},
	}

	first, err := repositories.RecordProviderInvocationCapabilities(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := repositories.RecordProviderInvocationCapabilities(ctx, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.RecordedAt != second.RecordedAt || len(second.ApprovedToolNames) != 2 {
		t.Fatalf("idempotent retries diverged: %#v vs %#v", first, second)
	}
}

// TestR36SPINE011_DisagreeingRetryIsRefusedNotSilentlyOverwritten proves the
// immutability half: a second call against the SAME logical request with
// DIFFERENT capability facts is refused as a conflict, rather than quietly
// replacing what was actually recorded for that invocation with whatever
// call happened to run last.
func TestR36SPINE011_DisagreeingRetryIsRefusedNotSilentlyOverwritten(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8140)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8141)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8142)

	if _, err := repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: false,
	}); err != nil {
		t.Fatal(err)
	}
	_, err := repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: request.ID, ToolsApproved: true,
		ApprovedToolNames: []string{"read-file"},
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("disagreeing retry error = %v, want ErrConflict", err)
	}

	read, found, err := repositories.GetProviderInvocationCapabilities(ctx, request.ID)
	if err != nil || !found || read.ToolsApproved {
		t.Fatalf("original recording was overwritten: found=%v read=%#v err=%v", found, read, err)
	}
}

// TestR36SPINE011_UnknownLogicalRequestIsRefused proves the FK-backed guard:
// capabilities cannot be recorded against a logical request that was never
// planned.
func TestR36SPINE011_UnknownLogicalRequestIsRefused(t *testing.T) {
	ctx := context.Background()
	repositories := openTestRepositories(t)
	unknownID, err := domain.NewModelRequestID()
	if err != nil {
		t.Fatal(err)
	}
	_, err = repositories.RecordProviderInvocationCapabilities(ctx, RecordProviderInvocationCapabilities{
		LogicalRequestID: unknownID, ToolsApproved: false,
	})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("error = %v, want ErrNotFound", err)
	}
}

// TestR36SPINE011_LegacyRequestWithNoCapabilitiesRowReadsCleanly is the
// legacy-read requirement: a logical request recorded before this feature
// existed has no row in provider_invocation_capabilities at all, and reading
// it back must say so plainly rather than erroring.
func TestR36SPINE011_LegacyRequestWithNoCapabilitiesRowReadsCleanly(t *testing.T) {
	ctx := context.Background()
	repositories, task := createTaskFixture(t, 8150)
	providerID, configuration, pricing := seedProviderRequestDependencies(t, repositories, 8151)
	request := planAndStartProviderRequest(t, repositories, task.ID, providerID, configuration, pricing, 8152)

	value, found, err := repositories.GetProviderInvocationCapabilities(ctx, request.ID)
	if err != nil {
		t.Fatalf("legacy read error = %v, want nil", err)
	}
	if found {
		t.Fatalf("legacy logical request reported recorded capabilities: %#v", value)
	}
	if !value.LogicalRequestID.IsZero() || value.ToolsApproved ||
		len(value.ApprovedToolNames) != 0 || !value.RecordedAt.IsZero() {
		t.Fatalf("legacy read = %#v, want zero value", value)
	}
}
