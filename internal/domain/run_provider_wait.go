package domain

// PIPE-072. A throttled run is not a stalled one. RunState alone cannot say
// so without a migration that rebuilds `runs`, a table too many other tables
// reference by foreign key to rebuild safely from one ticket -- so this file
// adds a second, small, independently validated state machine that overlays
// RunState rather than replacing a value in it: whether the run is currently
// paused on the PROVIDER's own backpressure signal (a scheduled retry after a
// 429 or an overload response), as distinct from the run doing ordinary work
// and from the run being blocked because something upstream did not happen.
//
// The two machines stay separate on purpose. RunState answers "what is this
// run's own lifecycle doing" and continues to say "running" the entire time a
// provider wait is open -- the run has not stalled, is not paused, and has
// not failed. RunProviderWaitState answers a narrower question layered on
// top: "is this running run, right now, waiting on the provider to answer."
// Collapsing the two into one value would force a choice between losing the
// lifecycle fact (the run really is running) and losing the wait fact (a
// throttled run reading identically to an ordinary one), which is exactly the
// ambiguity the ticket exists to remove.

// RunProviderWaitID identifies one provider-backpressure wait period recorded
// against a run. A run may have several over its lifetime -- one per retry
// episode -- so the wait period, not the run, carries its own identity.
type RunProviderWaitID struct{ typedID[runProviderWaitIDKind] }

type runProviderWaitIDKind struct{}

func (runProviderWaitIDKind) prefix() string { return "rpw" }
func (runProviderWaitIDKind) label() string  { return "run provider wait" }

// ParseRunProviderWaitID parses a canonical run-provider-wait identity.
func ParseRunProviderWaitID(raw string) (RunProviderWaitID, error) {
	value, err := parseTypedID[runProviderWaitIDKind](raw)
	return RunProviderWaitID{value}, err
}

// NewRunProviderWaitID generates a locally unique, time-sortable identity.
func NewRunProviderWaitID() (RunProviderWaitID, error) {
	value, err := newTypedID[runProviderWaitIDKind]()
	return RunProviderWaitID{value}, err
}

// RunProviderWaitState describes one provider-backpressure wait period,
// tracked independently from the run's own RunState.
type RunProviderWaitState string

const (
	// RunProviderWaitStateWaiting means the run is currently paused on the
	// provider's own backpressure signal while a retry is scheduled. This is
	// the state the run timeline renders in place of "working" or "blocked".
	RunProviderWaitStateWaiting RunProviderWaitState = "waiting-on-provider"
	// RunProviderWaitStateResumed means the provider answered and the run's
	// own attempt resumed ordinary work.
	RunProviderWaitStateResumed RunProviderWaitState = "resumed"
	// RunProviderWaitStateAbandoned means the wait ended without a successful
	// retry: the retry budget was exhausted or the run stopped while waiting.
	RunProviderWaitStateAbandoned RunProviderWaitState = "abandoned"
)

var runProviderWaitStates = []RunProviderWaitState{
	RunProviderWaitStateWaiting,
	RunProviderWaitStateResumed,
	RunProviderWaitStateAbandoned,
}

// A wait period is entered directly into RunProviderWaitStateWaiting (there is
// no prior wait state to transition from -- see ValidateRunProviderWaitEntry)
// and leaves it exactly once, into whichever of the two terminal states
// matches what actually happened.
var runProviderWaitTransitions = transitions(
	[2]RunProviderWaitState{RunProviderWaitStateWaiting, RunProviderWaitStateResumed},
	[2]RunProviderWaitState{RunProviderWaitStateWaiting, RunProviderWaitStateAbandoned},
)

// AllRunProviderWaitStates returns the complete declared state set.
func AllRunProviderWaitStates() []RunProviderWaitState {
	return append([]RunProviderWaitState(nil), runProviderWaitStates...)
}

func (state RunProviderWaitState) IsValid() bool {
	return containsState(runProviderWaitStates, state)
}

func (state RunProviderWaitState) IsTerminal() bool {
	return state == RunProviderWaitStateResumed || state == RunProviderWaitStateAbandoned
}

// ValidateRunProviderWaitTransition validates one wait-period exit. Entry has
// no "from" state and is validated separately by ValidateRunProviderWaitEntry.
func ValidateRunProviderWaitTransition(from, to RunProviderWaitState) error {
	return validateTransition(
		"run provider wait",
		from,
		to,
		RunProviderWaitState.IsValid,
		runProviderWaitTransitions,
	)
}

// ValidateRunProviderWaitEntry validates that a wait period may begin for a
// run currently in the given RunState. A wait is only meaningful while the
// run's own lifecycle is actively running: a paused, completed, failed,
// cancelled, or already-recovering run is not "waiting on the provider" in
// the sense this state exists to show, and entering the wait there would
// misrepresent which of the two machines actually stalled.
func ValidateRunProviderWaitEntry(runState RunState) error {
	if !runState.IsValid() {
		return &TransitionError{
			Machine: "run provider wait entry",
			From:    string(runState),
			To:      string(RunProviderWaitStateWaiting),
			Cause:   ErrUnknownState,
		}
	}
	if runState != RunStateRunning {
		return &TransitionError{
			Machine: "run provider wait entry",
			From:    string(runState),
			To:      string(RunProviderWaitStateWaiting),
			Cause:   ErrInvalidTransition,
		}
	}
	return nil
}
