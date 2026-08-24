package runmonitortransport

import (
	"context"
	"encoding/json"
	"testing"

	"google.golang.org/protobuf/types/known/wrapperspb"
)

func TestSnapshotPollReturnsOnlyNewRevisions(t *testing.T) {
	service := &Service{}
	empty, err := service.GetSnapshot(context.Background(), wrapperspb.UInt64(0))
	if err != nil || len(empty.GetValue()) != 0 {
		t.Fatalf("empty poll = %d bytes, %v", len(empty.GetValue()), err)
	}
	if err := service.Publish("<main>one</main>", "style-one"); err != nil {
		t.Fatal(err)
	}
	first, err := service.GetSnapshot(context.Background(), wrapperspb.UInt64(0))
	if err != nil {
		t.Fatal(err)
	}
	var snapshot Snapshot
	if err := json.Unmarshal(first.GetValue(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 1 || snapshot.HTML != "<main>one</main>" {
		t.Fatalf("first snapshot = %+v", snapshot)
	}
	unchanged, err := service.GetSnapshot(context.Background(), wrapperspb.UInt64(1))
	if err != nil || len(unchanged.GetValue()) != 0 {
		t.Fatalf("unchanged poll = %d bytes, %v", len(unchanged.GetValue()), err)
	}
	if err := service.Publish("<main>one</main>", "style-one"); err != nil {
		t.Fatal(err)
	}
	stillUnchanged, _ := service.GetSnapshot(context.Background(), wrapperspb.UInt64(1))
	if len(stillUnchanged.GetValue()) != 0 {
		t.Fatal("identical publish advanced the revision")
	}
	if err := service.Publish("<main>two</main>", "style-two"); err != nil {
		t.Fatal(err)
	}
	second, _ := service.GetSnapshot(context.Background(), wrapperspb.UInt64(1))
	if err := json.Unmarshal(second.GetValue(), &snapshot); err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != 2 || snapshot.HTML != "<main>two</main>" {
		t.Fatalf("second snapshot = %+v", snapshot)
	}
}

func TestSelectRunDelegatesOnlyOpaqueIdentity(t *testing.T) {
	called := ""
	service := &Service{OnSelect: func(_ context.Context, identity string) error {
		called = identity
		return nil
	}}
	if _, err := service.SelectRun(context.Background(), wrapperspb.String("retained-rung-id")); err != nil {
		t.Fatal(err)
	}
	if called != "retained-rung-id" {
		t.Fatalf("selected identity = %q", called)
	}
	if _, err := service.SelectRun(context.Background(), wrapperspb.String("")); err == nil {
		t.Fatal("empty retained-run identity was accepted")
	}
}

func TestSetFollowLatestDelegatesBothStates(t *testing.T) {
	var called []bool
	service := &Service{OnFollow: func(_ context.Context, enabled bool) error {
		called = append(called, enabled)
		return nil
	}}
	for _, enabled := range []bool{true, false} {
		if _, err := service.SetFollowLatest(context.Background(), wrapperspb.Bool(enabled)); err != nil {
			t.Fatal(err)
		}
	}
	if len(called) != 2 || !called[0] || called[1] {
		t.Fatalf("follow states = %v, want [true false]", called)
	}
	if _, err := (&Service{}).SetFollowLatest(context.Background(), wrapperspb.Bool(true)); err == nil {
		t.Fatal("service without a follow handler accepted the request")
	}
}
