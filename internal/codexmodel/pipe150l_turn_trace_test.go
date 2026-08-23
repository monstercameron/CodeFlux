package codexmodel

import (
	"os"
	"strings"
	"testing"
	"time"

	"codeflux.dev/codeflux/internal/agent"
)

// PIPE-150l: codex turns emitted no prompt/reply trace, so console monitoring
// was decorative on this transport — pass 16 of rung 151 sat sixteen silent
// minutes inside one hung turn with no way to see it live. The trace lines
// are emitted from ObserveThink itself; these tests pin that wiring and that
// the helpers are safe to call whatever state tracing is in.

// TestPIPE150l_TheLiveTurnIsTracedAroundTheProviderCall walks the source the
// way the coordinator's ordering meta-tests do: the begin line must be
// emitted before the CLI process runs, and the end line must be deferred so
// every exit path — timeout, transport failure, malformed reply, success —
// produces its matching reply line. A prompt line with no reply line is the
// diagnosis of a hung turn, and that diagnosis only works if no path can
// skip the reply line.
func TestPIPE150l_TheLiveTurnIsTracedAroundTheProviderCall(t *testing.T) {
	source, err := os.ReadFile("model.go")
	if err != nil {
		t.Fatal(err)
	}
	body := string(source)
	begin := strings.Index(body, "traceCodexTurnBegin(model.options.Model")
	end := strings.Index(body, "traceCodexTurnEnd(model.options.Model")
	run := strings.Index(body, "runErr := command.Run()")
	if begin < 0 || end < 0 {
		t.Fatal("the codex turn trace calls are gone from ObserveThink")
	}
	if run < 0 {
		t.Fatal("the CLI invocation could not be found; if it moved, move " +
			"this meta-test's anchor with it")
	}
	if begin > run {
		t.Fatalf("the begin trace (offset %d) is emitted after the CLI runs "+
			"(offset %d), so a hung turn is invisible exactly when the line "+
			"is needed", begin, run)
	}
	deferred := strings.Index(body, "defer func() {\n\t\ttraceCodexTurnEnd(")
	if deferred < 0 {
		t.Fatal("the end trace is not deferred, so a failing exit path can " +
			"skip its reply line and a watcher cannot tell a hung turn from " +
			"a failed one")
	}
}

// TestPIPE150l_TraceHelpersAreInertWhenTracingIsOff proves the helpers cost
// nothing and touch nothing on the ordinary untraced path, whatever the turn
// or error looks like.
func TestPIPE150l_TraceHelpersAreInertWhenTracingIsOff(t *testing.T) {
	if strings.TrimSpace(os.Getenv("CODEFLUX_TRACE")) != "" {
		t.Skip("tracing is enabled in this environment")
	}
	traceCodexTurnBegin("gpt-5", "high", false, 4096)
	traceCodexTurnBegin("gpt-5", "", true, 0)
	traceCodexTurnEnd("gpt-5", 90*time.Second, agent.ModelTurn{}, nil)
	traceCodexTurnEnd("gpt-5", 0, agent.ModelTurn{}, os.ErrDeadlineExceeded)
}
