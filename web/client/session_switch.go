package main

import (
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/web/frontend/sessionprojection"
)

// sessionSwitchRequiresReset reports whether a subscription is moving to a
// different conversation and must therefore discard everything it holds
// (FE-003).
//
// The whole risk of switching threads across repositories is interleaving: a
// projection carrying one session's events, handed a second session's stream,
// produces one timeline containing two conversations. There is no way for a
// reader to tell which line belongs to which run, and the sequence numbers do
// not collide in a way that would make it obvious.
//
// Both the session and the thread are compared, not just the session. A session
// identity is unique, so comparing it alone would be sufficient for a correct
// server; comparing the thread as well means a server that ever reused or
// mis-paired one still cannot produce a merged timeline here. The cost is one
// comparison and the benefit is that this cannot go wrong quietly.
//
// This is a plain function rather than an inline condition in the mounted
// effect so the property can be tested without a browser -- the mounted path is
// js/wasm-only, which is exactly why the condition inside it had no test.
func sessionSwitchRequiresReset(
	held sessionprojection.Projection,
	threadID domain.ThreadID,
	sessionID domain.SessionID,
) bool {
	trusted := held.Snapshot().Session
	return trusted.SessionID != sessionID || trusted.ThreadID != threadID
}
