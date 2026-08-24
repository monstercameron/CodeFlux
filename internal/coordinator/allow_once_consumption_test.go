package coordinator

import (
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/executor"
	"codeflux.dev/codeflux/internal/storage"
)

// TestAllowOnceGrantIsSpentOnFirstAuthorization closes AUDIT-015's second
// half: the read side always skipped a used allow-once grant, but no
// production caller ever recorded one used — so allow-once behaved as
// allow-always. The router must durably consume the grant the moment it
// authorizes, and a second identical request must come back pending again.
func TestAllowOnceGrantIsSpentOnFirstAuthorization(t *testing.T) {
	fixture := newAUDIT009dFixture(t)
	request := executor.ToolRequest{
		SchemaVersion: executor.ToolSchemaVersion, ID: "allow-once-consumption-command",
		TaskID: fixture.taskID, RunID: fixture.runID, Name: executor.ToolRunCommand,
		Arguments:        []executor.ToolArgument{{Name: "executable", Value: "codeflux-once-command"}},
		WorkingDirectory: fixture.worktree, Timeout: time.Second,
		ClaimedAuthority:    executor.AuthorityAutomaticRead,
		ExpectedSideEffects: []executor.SideEffect{executor.EffectSubprocess},
		IdempotencyKey:      "allow-once-consumption-command", Requester: "allow-once-test",
	}

	router, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("d", 64))
	if err != nil {
		t.Fatal(err)
	}
	pending, err := router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	grant := recordAUDIT009dPermission(t, fixture, request, pending.Classification,
		domain.ApprovalRequestStateGranted, "granted", executor.GrantAllowOnce)
	if err := router.ConfigureDurableDecisions(
		[]storage.PermissionDecision{grant}); err != nil {
		t.Fatal(err)
	}
	router.ConfigureOnceConsumption(
		fixture.repositories.UseOncePermissionDecision)

	first, err := router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if first.Classification.Outcome != executor.OutcomeTaskScoped ||
		first.Classification.MatchedGrantID != grant.ID {
		t.Fatalf("the first use must be authorized by the grant: %#v",
			first.Classification)
	}

	// The consumption must be DURABLE, not an in-memory flag: a second
	// router constructed from the store alone must see the grant spent.
	decisions, err := fixture.repositories.ListPermissionDecisions(
		t.Context(), fixture.taskID)
	if err != nil {
		t.Fatal(err)
	}
	spent := false
	for _, decision := range decisions {
		if decision.ID == grant.ID && decision.Used {
			spent = true
		}
	}
	if !spent {
		t.Fatal("the allow-once grant was authorized without a durable " +
			"consumption row; allow-once is behaving as allow-always")
	}

	second, err := router.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if second.Classification.Outcome != executor.OutcomeApprovalRequired {
		t.Fatalf("the second use of an allow-once grant must come back "+
			"pending, got %#v", second.Classification)
	}

	rebuilt, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("e", 64))
	if err != nil {
		t.Fatal(err)
	}
	if err := rebuilt.ConfigureDurableDecisions(decisions); err != nil {
		t.Fatal(err)
	}
	rebuilt.ConfigureOnceConsumption(
		fixture.repositories.UseOncePermissionDecision)
	replayed, err := rebuilt.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.Classification.Outcome != executor.OutcomeApprovalRequired {
		t.Fatalf("a rebuilt router must also refuse the spent grant, got %#v",
			replayed.Classification)
	}

	// A router with no consumption writer must fail CLOSED: the grant is
	// not spent implicitly, and the request stays pending.
	unwired, err := NewPolicyAuthorityRouter(executor.PermissionPolicy{
		TaskID: fixture.taskID, WorktreePath: fixture.worktree, TaskActive: true,
	}, 1, strings.Repeat("f", 64))
	if err != nil {
		t.Fatal(err)
	}
	fresh := grant
	fresh.Used = false
	if err := unwired.ConfigureDurableDecisions(
		[]storage.PermissionDecision{fresh}); err != nil {
		t.Fatal(err)
	}
	closed, err := unwired.RouteTool(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	if closed.Classification.Outcome != executor.OutcomeApprovalRequired {
		t.Fatalf("an unwired router must not spend an allow-once grant "+
			"implicitly, got %#v", closed.Classification)
	}
}
