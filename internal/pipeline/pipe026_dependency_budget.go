package pipeline

import (
	"fmt"
	"strings"
)

// PIPE-026. The dependency-budget stage (48) records, for every piece of
// third-party code a produced program is allowed to use, three distinct
// facts rather than one: it is ADMITTED (may be used at all), it is PINNED
// (to a version, held by a stated enforcement mechanism), and it is
// JUSTIFIED (writing it instead would have been worse, and why). AGENTS.md
// states the repository's own default the other way — "Prefer
// standard-library facilities unless a dependency materially reduces risk
// or complexity" and "Pin tools used for generation" — so a dependency
// entry that names no justification is exactly the defect this stage exists
// to catch, not an edge case of it.
//
// The three facts are kept apart deliberately, as separate fields rather
// than one combined flag. A dependency can be admitted and pinned yet
// unjustified — a valid version is recorded, but nobody answered why
// writing it was worse — and that gap is exactly the case worth surfacing;
// collapsing the three into one field would make it indistinguishable from
// "admitted and justified but unpinned", which is a different defect with a
// different remedy.
//
// PIPE-033 (stage 55, dependency-audit) checks pinning, known
// vulnerabilities, licence compatibility, and unused dependencies against
// the budget this stage records. DependencyBudget.Entries is the named
// accessor it is asked to consume rather than re-deriving the budget
// itself.

// DependencyPin names how a dependency is held to one version.
//
// A version string alone is not proof of a pin: a version with no stated
// enforcement is a claim nothing actually holds a build to. Mechanism names
// what enforces Version at build time — "go.sum", "vendor", or an
// equivalent lockfile this repository's own tooling checks — so a reader
// can tell a real pin from an assertion.
type DependencyPin struct {
	// Version is the exact version the dependency is held to.
	Version string
	// Mechanism names what enforces Version. Empty means nothing is
	// stated to enforce it, which Pinned treats the same as no version at
	// all: a version nothing enforces is not pinned.
	Mechanism string
}

// Pinned reports whether this pin actually names both a version and what
// enforces it.
func (pin DependencyPin) Pinned() bool {
	return strings.TrimSpace(pin.Version) != "" && strings.TrimSpace(pin.Mechanism) != ""
}

// DependencyBudgetEntry records the three facts PIPE-026 asks for about one
// piece of third-party code.
type DependencyBudgetEntry struct {
	// Name identifies the dependency — an import path or package name.
	Name string
	// Admitted reports whether this dependency may be used at all. An
	// entry present in a budget with Admitted false is one that was
	// considered and refused; recording it keeps the refusal visible
	// rather than leaving it silently absent from the budget.
	Admitted bool
	// Pin is how the dependency is held to one version. Only load-bearing
	// when Admitted is true: NewDependencyBudget does not require a pin
	// on an entry that was never admitted.
	Pin DependencyPin
	// Justification states why writing this dependency's functionality
	// instead would have been worse — the "materially reduces risk or
	// complexity" AGENTS.md asks for. Empty means unjustified.
	Justification string
}

// DependencyBudget is the ordered set of dependency budget entries one run
// records, and the shape PIPE-033's dependency-audit checks against.
type DependencyBudget struct {
	entries []DependencyBudgetEntry
}

// Entries returns the budget's entries, in the order they were recorded.
//
// This is the named accessor PIPE-033 (dependency-audit) is asked to
// consume rather than re-deriving the budget from source itself.
func (budget DependencyBudget) Entries() []DependencyBudgetEntry {
	return budget.entries
}

// Empty reports whether the budget admits no dependency at all — the
// honest state for a standard-library-only program, distinct from a budget
// nobody ever computed. A budget holding only refused (Admitted: false)
// entries is still Empty in this sense: nothing third-party is actually in
// use.
func (budget DependencyBudget) Empty() bool {
	for _, entry := range budget.entries {
		if entry.Admitted {
			return false
		}
	}
	return true
}

// UnpinnedDependencyError is returned when an admitted dependency names no
// pin a build actually enforces.
type UnpinnedDependencyError struct {
	// Name is the dependency that was refused, unmodified, so the message
	// names exactly what has to be fixed.
	Name string
}

func (err *UnpinnedDependencyError) Error() string {
	return fmt.Sprintf(
		"dependency %q is admitted but not pinned to a version held by a "+
			"stated enforcement mechanism", err.Name)
}

// UnjustifiedDependencyError is returned when an admitted, pinned
// dependency states no reason writing it instead would have been worse.
//
// It is a distinct type from UnpinnedDependencyError, distinguishable with
// errors.As, because the two refusals name different remedies: a missing
// pin is repaired by naming a version and an enforcement mechanism; a
// missing justification is repaired by answering why the dependency earned
// its place, which no version string can supply. Collapsing the two into
// one error would hide which of the two facts is actually missing.
type UnjustifiedDependencyError struct {
	Name string
}

func (err *UnjustifiedDependencyError) Error() string {
	return fmt.Sprintf(
		"dependency %q is admitted and pinned but names no justification "+
			"against writing it instead", err.Name)
}

// NewDependencyBudget validates entries against PIPE-026's own rule — every
// admitted dependency must be pinned, and every admitted dependency must be
// justified — and returns the constructed budget only once every entry
// passes.
//
// Pin is checked before justification for every entry: a version with
// nothing enforcing it gives an audit nothing to act on regardless of
// whether a justification was also written, so surfacing the pin defect
// first tends to name the more actionable gap. An entry with Admitted
// false is recorded untouched by either check — a refused dependency needs
// no version, and needs no reason it was worth writing instead of using.
//
// A nil or empty entries slice is not an error: it is the honest budget of
// a standard-library-only program, and NewDependencyBudget returns it as a
// valid, empty DependencyBudget rather than refusing it as though a budget
// were missing.
func NewDependencyBudget(entries []DependencyBudgetEntry) (DependencyBudget, error) {
	for _, entry := range entries {
		if !entry.Admitted {
			continue
		}
		if !entry.Pin.Pinned() {
			return DependencyBudget{}, &UnpinnedDependencyError{Name: entry.Name}
		}
		if strings.TrimSpace(entry.Justification) == "" {
			return DependencyBudget{}, &UnjustifiedDependencyError{Name: entry.Name}
		}
	}
	return DependencyBudget{entries: append([]DependencyBudgetEntry(nil), entries...)}, nil
}
