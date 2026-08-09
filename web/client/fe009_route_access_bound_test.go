package main

import (
	"testing"

	"codeflux.dev/codeflux/web/frontend/sessionprojection"
)

// TestFE009TheBoundReachesTheDiagnosticsSurface is what makes the server's
// distinction observable to a person rather than only to a Go caller.
//
// frontendserver marks the served document when the accessible-identity
// allowlist could not be computed, instead of silently reusing the
// transient-failure fallback. That mark is worth nothing if the client drops
// it: the person still sees a frozen interface with no explanation, which is
// the FE-009 defect exactly.
func TestFE009TheBoundReachesTheDiagnosticsSurface(t *testing.T) {
	view := diagnosticsViewForSessionProjection(
		sessionprojection.Diagnostics{LastAppliedSequence: 12},
		sessionprojection.ConnectionProjection{State: sessionprojection.ConnectionLive},
		true,
		routeAccessBoundFromBootstrap(bootstrapEnvelope{
			RouteAccessBoundExceeded: true,
			RouteAccessError:         "frontend route access exceeds bounded identity limit",
		}),
	)
	if !view.RouteAccessBoundExceeded {
		t.Fatal("the served document reported a permanent route-access bound " +
			"and the diagnostics surface did not")
	}
	if view.RouteAccessDetail == "" {
		t.Fatal("the bound is reported with no detail, so a person is told " +
			"something is wrong and not what")
	}
	// A live session and a permanent bound coexist: the stream is fine, the
	// allowlist is not. Reporting one as the other is the confusion this
	// separation exists to prevent.
	if !view.SessionLive {
		t.Fatal("the bound suppressed an otherwise live session's own state")
	}
}

// TestFE009AnUnaffectedDocumentReportsNoBound guards against the surface
// claiming a bound on every load.
func TestFE009AnUnaffectedDocumentReportsNoBound(t *testing.T) {
	view := diagnosticsViewForSessionProjection(
		sessionprojection.Diagnostics{},
		sessionprojection.ConnectionProjection{State: sessionprojection.ConnectionLive},
		true,
		routeAccessBoundFromBootstrap(bootstrapEnvelope{}),
	)
	if view.RouteAccessBoundExceeded || view.RouteAccessDetail != "" {
		t.Fatalf("a healthy document reported a bound: %+v", view)
	}
}

// TestFE009ADetailWithoutTheFlagIsNotRendered: a server that sent an
// explanation without setting the flag is reporting something this view cannot
// classify, and rendering it would put an error on a healthy page.
func TestFE009ADetailWithoutTheFlagIsNotRendered(t *testing.T) {
	state := routeAccessBoundFromBootstrap(bootstrapEnvelope{
		RouteAccessError: "something happened",
	})
	if state.Exceeded || state.Detail != "" {
		t.Fatalf("a detail with no flag produced %+v", state)
	}
}

// TestFE009TheBoundIsCarriedIntoRouteRestoration ties the document to the
// routing decision, so the two cannot drift: a marked document must produce a
// restoration context that knows it.
func TestFE009TheBoundIsCarriedIntoRouteRestoration(t *testing.T) {
	context, err := restorationContext(bootstrapEnvelope{
		RouteAccessBoundExceeded: true,
	}, true)
	if err != nil {
		t.Fatal(err)
	}
	if !context.RouteAccessBoundExceeded {
		t.Fatal("the bound did not reach the restoration context, so route " +
			"restoration would run against an allowlist it cannot trust")
	}
}
