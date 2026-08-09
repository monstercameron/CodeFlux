package main

import (
	"codeflux.dev/codeflux/web/frontend/sessionprojection"
	frontendstate "codeflux.dev/codeflux/web/frontend/state"
)

// routeAccessBoundState is what the served document said about whether the
// accessible-identity allowlist could be computed at all (FE-009).
//
// It is its own type rather than two loose parameters so a caller cannot pass
// the detail without the flag, which would render an explanation for a
// condition the view does not believe is happening.
type routeAccessBoundState struct {
	Exceeded bool
	Detail   string
}

// routeAccessBoundFromBootstrap reads that state off the served document.
//
// The detail is only carried when the flag is set. A server that sent an
// explanation without the flag is reporting something this view has no way to
// classify, and rendering it would put an error on a healthy diagnostics page.
func routeAccessBoundFromBootstrap(envelope bootstrapEnvelope) routeAccessBoundState {
	if !envelope.RouteAccessBoundExceeded {
		return routeAccessBoundState{}
	}
	return routeAccessBoundState{
		Exceeded: true, Detail: envelope.RouteAccessError,
	}
}

// diagnosticsViewForSessionProjection exposes only the durable cursor and its
// content-free delivery classification. A zero cursor is meaningful only when
// an authoritative mounted projection is present; otherwise it remains unknown.
//
// It also carries the route-access bound (FE-009), which is not a session fact
// at all but belongs on the same surface: it is the one condition that sends a
// person here and that no amount of reconnecting will clear, so reporting it
// beside the connection state is what stops it reading as a connection
// problem. It is set before the not-known early return, because the bound is
// established by the server at load and does not depend on a session
// projection existing.
func diagnosticsViewForSessionProjection(
	diagnostics sessionprojection.Diagnostics,
	connection sessionprojection.ConnectionProjection,
	known bool,
	routeAccess routeAccessBoundState,
) frontendstate.DiagnosticsView {
	view := frontendstate.DiagnosticsView{
		State:                    frontendstate.DataReady,
		LastAppliedSequence:      diagnostics.LastAppliedSequence,
		LastAppliedSequenceKnown: known,
		RouteAccessBoundExceeded: routeAccess.Exceeded,
		RouteAccessDetail:        routeAccess.Detail,
	}
	if !known {
		view.LastAppliedSequence = 0
		return view
	}
	view.SessionGapRepairRequired = diagnostics.Repair != nil
	if view.SessionGapRepairRequired {
		return view
	}
	view.SessionReplayActive = connection.State == sessionprojection.ConnectionReplaying
	view.SessionLive = connection.State == sessionprojection.ConnectionLive
	return view
}
