package transport

import (
	"context"
	"testing"

	codefluxv1 "codeflux.dev/codeflux/api/gen/codeflux/v1"
)

// TestFE009ASilentlyRewrittenLimitReachesTheWire is the last of FE-009's three
// bounds.
//
// storage.ListRepositories clamps an out-of-range limit rather than refusing
// it, and it now records that it did. What was missing was anywhere to put the
// fact: PageInfo carried only next_cursor and has_more, so a browser client
// asking for 500 was answered with 200 and could not tell a short page from a
// rewritten request. The Go layer knew; the wire could not say.
//
// The field lives on PageInfo rather than on this one response because every
// paged read in the product has the same gap, and a per-response field would
// have to be added again for each of them.
func TestFE009ASilentlyRewrittenLimitReachesTheWire(t *testing.T) {
	service, err := NewWorkspaceService(&stubWorkspaceApplication{
		page: RepositoryPage{
			RequestedLimit: 500, AppliedLimit: 200, Clamped: true, HasMore: true,
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.ListRepositories(context.Background(),
		&codefluxv1.ListRepositoriesRequest{
			Page: &codefluxv1.PageRequest{Limit: 500},
		})
	if err != nil {
		t.Fatal(err)
	}
	page := response.GetPage()
	if !page.GetLimitClamped() {
		t.Fatal("a request for 500 answered with 200 reported no clamp; the " +
			"caller cannot tell its request was rewritten")
	}
	if page.GetAppliedLimit() != 200 {
		t.Fatalf("applied_limit = %d, want the 200 actually used", page.GetAppliedLimit())
	}
}

// TestFE009AnUnspecifiedLimitIsNotAClamp is the distinction that keeps the
// flag meaningful.
//
// A caller that specified no limit asked for nothing in particular and got the
// default. Reporting that as "your request was changed" would fire on every
// unspecified read and stop meaning anything, so the two states are kept apart
// at the storage layer and must stay apart on the wire.
func TestFE009AnUnspecifiedLimitIsNotAClamp(t *testing.T) {
	service, err := NewWorkspaceService(&stubWorkspaceApplication{
		page: RepositoryPage{RequestedLimit: 0, AppliedLimit: 200, Clamped: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.ListRepositories(context.Background(),
		&codefluxv1.ListRepositoriesRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetPage().GetLimitClamped() {
		t.Fatal("an unspecified limit was reported as clamped")
	}
	if response.GetPage().GetAppliedLimit() != 200 {
		t.Fatalf("applied_limit = %d, want the default actually used",
			response.GetPage().GetAppliedLimit())
	}
}

// TestFE009AnInBoundsLimitIsReportedVerbatim: a request the server honoured is
// neither clamped nor silently rounded.
func TestFE009AnInBoundsLimitIsReportedVerbatim(t *testing.T) {
	service, err := NewWorkspaceService(&stubWorkspaceApplication{
		page: RepositoryPage{RequestedLimit: 10, AppliedLimit: 10, Clamped: false},
	})
	if err != nil {
		t.Fatal(err)
	}
	response, err := service.ListRepositories(context.Background(),
		&codefluxv1.ListRepositoriesRequest{
			Page: &codefluxv1.PageRequest{Limit: 10},
		})
	if err != nil {
		t.Fatal(err)
	}
	if response.GetPage().GetLimitClamped() {
		t.Error("an in-bounds limit was reported as clamped")
	}
	if response.GetPage().GetAppliedLimit() != 10 {
		t.Errorf("applied_limit = %d, want 10", response.GetPage().GetAppliedLimit())
	}
}
