package retrieval

import (
	"strings"
	"time"

	"codeflux.dev/codeflux/internal/storage"
)

// RecallBudget bounds one pre-work retrieval pass.
//
// MaximumPresentedItems already bounded how MANY candidates were presented, and
// nothing bounded how much they weighed or how long finding them took. A count
// is the weakest of the three: twenty candidates carrying a line each and twenty
// carrying a page each are the same number and not the same cost, and a gate
// that runs before every task's planning has no business running for an
// unbounded time.
//
// The budget bounds presentation and time. It does not bound discovery: every
// candidate is still discovered, evaluated against the eligibility gates, and
// durably recorded, because Considered is evidence about what retrieval saw and
// a budget that quietly shrank it would corrupt the measurement EXT-003 depends
// on. What the budget decides is what is handed forward.
type RecallBudget struct {
	// MaximumPresentedItems is the count bound. Zero means the package default.
	MaximumPresentedItems int
	// MaximumCharacters bounds the presented matched text in total.
	MaximumCharacters int
	// MaximumCharactersPerItem bounds one item's matched text, so a single
	// large item cannot consume the whole allowance before anything else is
	// seen.
	MaximumCharactersPerItem int
	// MaximumDuration bounds the evaluation loop. Zero means the default.
	MaximumDuration time.Duration
}

// Budget defaults.
//
// Deliberately generous rather than tuned. There is no measurement that would
// justify a tighter number -- that is EXT-003's job -- so these are set where
// they catch a runaway and nothing else, and they are stated here rather than
// scattered so a later measurement has one place to argue with.
const (
	defaultMaximumCharacters        = 64 << 10
	defaultMaximumCharactersPerItem = 4 << 10
	defaultMaximumDuration          = 30 * time.Second
)

// TruncationMarker is appended to matched text the budget shortened.
//
// Explicit because a silently shortened string is indistinguishable from a
// short one, and a reader deciding whether a candidate matches needs to know it
// is looking at part of the answer.
const TruncationMarker = "… (truncated)"

// RecallBudgetStop names why presentation stopped early, or is empty.
//
// Recorded rather than inferred: "twenty items" and "as many as fitted" are
// different facts about a run, and a caller cannot tell them apart from the
// list alone.
type RecallBudgetStop string

const (
	// RecallBudgetStopNone means every eligible candidate was presented.
	RecallBudgetStopNone RecallBudgetStop = ""
	// RecallBudgetStopItems means the count bound was reached.
	RecallBudgetStopItems RecallBudgetStop = "items"
	// RecallBudgetStopCharacters means the total character bound was reached.
	RecallBudgetStopCharacters RecallBudgetStop = "characters"
	// RecallBudgetStopDuration means the pass ran out of time. Unlike the other
	// two this also stops evaluation, so Considered is short of what a complete
	// pass would have counted, and the caller must read it as a partial answer.
	RecallBudgetStopDuration RecallBudgetStop = "duration"
)

// withDefaults fills unset bounds. A zero field means "unset", never
// "unlimited": an unlimited budget is what this type exists to prevent.
func (budget RecallBudget) withDefaults() RecallBudget {
	if budget.MaximumPresentedItems <= 0 {
		budget.MaximumPresentedItems = MaximumPresentedItems
	}
	if budget.MaximumCharacters <= 0 {
		budget.MaximumCharacters = defaultMaximumCharacters
	}
	if budget.MaximumCharactersPerItem <= 0 {
		budget.MaximumCharactersPerItem = defaultMaximumCharactersPerItem
	}
	if budget.MaximumDuration <= 0 {
		budget.MaximumDuration = defaultMaximumDuration
	}
	return budget
}

// truncateMatchedText shortens one item's matched text to the per-item bound and
// reports the character cost of what survived.
//
// Only the matched text is ever shortened. Identity, kind, channels, and the
// eligibility decision are what make a candidate usable or refusable, and a
// truncated one of those would be a different candidate rather than a smaller
// one.
func (budget RecallBudget) truncateMatchedText(
	text map[storage.MemoryRetrievalCandidateSource]string,
) (map[storage.MemoryRetrievalCandidateSource]string, int) {
	if len(text) == 0 {
		return text, 0
	}
	truncated := make(map[storage.MemoryRetrievalCandidateSource]string, len(text))
	cost := 0
	for channel, value := range text {
		if len(value) > budget.MaximumCharactersPerItem {
			value = clipToRuneBoundary(value, budget.MaximumCharactersPerItem) +
				TruncationMarker
		}
		truncated[channel] = value
		cost += len(value)
	}
	return truncated, cost
}

// clipToRuneBoundary cuts a string at or before the limit without splitting a
// rune, so truncation cannot produce invalid UTF-8 that then travels into a
// prompt or a database column.
func clipToRuneBoundary(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	clipped := value[:limit]
	for len(clipped) > 0 && !isRuneStart(value[len(clipped)]) {
		clipped = clipped[:len(clipped)-1]
	}
	return strings.ToValidUTF8(clipped, "")
}

// isRuneStart reports whether the byte begins a UTF-8 rune.
func isRuneStart(b byte) bool { return b&0xC0 != 0x80 }
