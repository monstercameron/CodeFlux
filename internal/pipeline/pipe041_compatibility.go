package pipeline

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// PIPE-041. The compatibility stage (64) states three separable claims
// about a new version's relationship to the previous one -- see
// StageCompatibility's own doc comment in stages.go for the full reasoning
// and the repository precedent each claim is grounded in. This file holds
// the pure validator, ValidateCompatibility, in the same shape
// ValidateConcurrencyModel, NewDependencyBudget, and NewThreatModel already
// use: it validates only the facts a caller already declared, parses no
// worktree file, and calls no exec.Command.

// FieldSurfaceEntry is one fact about a single wire field -- a protobuf
// message field, or an event-journal column serving the same role -- across
// the previous and current version of a produced program's contract.
type FieldSurfaceEntry struct {
	// Message names the containing message or table, so an error can name
	// exactly where the field lives.
	Message string
	// Field is the field's own name.
	Field string
	// PreviousNumber is the field's wire number in the previous version, or
	// zero if the field did not exist there at all -- a purely additive
	// field, which ValidateCompatibility never refuses regardless of what
	// number the current version gives it.
	PreviousNumber int
	// CurrentNumber is the field's wire number in the current version, or
	// zero if the current version no longer declares the field -- a
	// removal.
	CurrentNumber int
}

// RemovedFieldError is returned when a field the previous version declared
// is entirely absent from the current one -- an older peer still encoding
// that field number can no longer be decoded correctly.
type RemovedFieldError struct {
	Message string
	Field   string
	Number  int
}

func (err *RemovedFieldError) Error() string {
	return fmt.Sprintf(
		"%s.%s (field %d) was removed; an older peer still sending that field cannot be decoded correctly",
		err.Message, err.Field, err.Number)
}

// RenumberedFieldError is returned when a field survives by name but its
// wire number changed -- the more dangerous half of the same hazard
// RemovedFieldError catches, because a renumber does not merely drop data:
// it makes the current version silently misinterpret an older peer's bytes
// as a different field entirely.
type RenumberedFieldError struct {
	Message           string
	Field             string
	Previous, Current int
}

func (err *RenumberedFieldError) Error() string {
	return fmt.Sprintf(
		"%s.%s was renumbered from field %d to field %d; an older peer's bytes for field %d would be misread as whatever the current version now assigns that number",
		err.Message, err.Field, err.Previous, err.Current, err.Previous)
}

// LegacyReadEntry is one fact about how a row written under a previous
// schema version -- or before a column existed at all -- reads back under
// the current one. It generalizes the rule domain.EvidenceLevel already
// establishes for the evidence_level column: a legacy row must resolve to
// the vocabulary's own "nothing was recorded" token, never to the
// vocabulary's strongest defined value.
type LegacyReadEntry struct {
	// Column names what is being read, so an error can say which one.
	Column string
	// Legacy reports whether this row predates Column carrying a
	// meaningful value -- unset, or written by a build that predates the
	// column entirely.
	Legacy bool
	// Resolved is what the current read path actually produced for this
	// row.
	Resolved string
	// Unknown is the vocabulary's own token for "nothing was recorded" --
	// domain.EvidenceLevelUnknown.String(), for evidence_level.
	Unknown string
	// Strongest is the vocabulary's strongest defined value, named
	// separately from Unknown rather than inferred from it, so a caller
	// cannot accidentally declare a vocabulary where the two coincide and
	// have this check silently agree with a promotion it should catch.
	Strongest string
}

// LegacyValueMisreadError is returned when a legacy row resolved to
// anything other than its vocabulary's unknown token -- the sharp case
// this stage exists to catch: a row with nothing recorded silently
// promoted to a value it never earned, most dangerously the strongest one.
type LegacyValueMisreadError struct {
	Column, Resolved, Unknown string
}

func (err *LegacyValueMisreadError) Error() string {
	return fmt.Sprintf(
		"%s: a legacy row with nothing recorded resolved to %q, not this column's own unknown value %q",
		err.Column, err.Resolved, err.Unknown)
}

// MigrationDirectionEvidence names, honestly, what was actually proven
// about applying a schema change forward and about undoing one, rather
// than assuming this repository has a down-migration convention it does
// not.
type MigrationDirectionEvidence struct {
	// Forward names the evidence that applying a migration preserves prior
	// rows readably -- for example, "PIPE-045a: rows written before
	// migration 82 widened stage_number still read correctly by name
	// afterward."
	Forward string
	// Reverse states, honestly, what this repository's own reverse
	// mechanism is. migrations/doc.go: this package "embeds immutable,
	// ordered SQLite forward migrations" -- there is no per-migration down
	// script anywhere under migrations/. What Migrate (internal/storage/
	// migrate.go) actually does on failure is restore a full-database
	// backup taken immediately before the migration ran (internal/storage/
	// backup.go's Backup/Restore), which
	// TestFailedMigrationRestoresAndRefusesRepeatedMutation and
	// TestRestartAfterInterruptedMigrationRestoresBackup already exercise
	// directly. A caller must name that fact, or whatever this
	// repository's mechanism actually is at the time it is called, rather
	// than leaving this blank and having ValidateCompatibility infer an
	// inverse-script convention nothing here implements.
	Reverse string
}

// UnprovenMigrationDirectionError is returned when a compatibility
// declaration leaves either migration direction unstated. An empty
// Direction is refused rather than defaulted, because defaulting it would
// let a caller claim "both directions tested" by simply never mentioning
// the one that was not.
type UnprovenMigrationDirectionError struct {
	// Direction is "forward" or "reverse".
	Direction string
}

func (err *UnprovenMigrationDirectionError) Error() string {
	return fmt.Sprintf(
		"the %s migration direction is not stated; ValidateCompatibility refuses to assume it rather than treat an unstated direction as proven",
		err.Direction)
}

// CompatibilityDeclaration is everything PIPE-041 asks a run to state about
// its own compatibility surface: which wire fields changed, which legacy
// reads were checked, and what was actually proven about a migration's two
// directions.
type CompatibilityDeclaration struct {
	FieldSurface       []FieldSurfaceEntry
	LegacyReads        []LegacyReadEntry
	MigrationDirection MigrationDirectionEvidence
}

// ValidateCompatibility checks a declaration against PIPE-041's three
// rules and returns the declaration unchanged only once every one of them
// holds.
//
// The three checks run in this order -- field surface, then legacy reads,
// then migration direction -- because a field-level break is the most
// mechanically certain of the three (a wire number either matches or it
// does not) and is worth surfacing before the two checks that lean on a
// caller's own honesty about what was proven.
//
// A nil or empty declaration is not refused outright the way an
// unpinned dependency is: a run examining no field, reading no legacy
// column, and stating no migration exists at all has nothing to report a
// break in. It is only once a caller supplies field entries, legacy read
// entries, or a non-empty MigrationDirection that the corresponding rule
// applies -- the same "an empty budget is an honest budget" reasoning
// NewDependencyBudget's own doc comment gives.
func ValidateCompatibility(declaration CompatibilityDeclaration) (CompatibilityDeclaration, error) {
	for _, entry := range declaration.FieldSurface {
		if entry.PreviousNumber == 0 {
			// Purely additive: this field did not exist in the previous
			// version, so there is nothing an older peer could have been
			// relying on.
			continue
		}
		if entry.CurrentNumber == 0 {
			return CompatibilityDeclaration{}, &RemovedFieldError{
				Message: entry.Message, Field: entry.Field, Number: entry.PreviousNumber,
			}
		}
		if entry.CurrentNumber != entry.PreviousNumber {
			return CompatibilityDeclaration{}, &RenumberedFieldError{
				Message: entry.Message, Field: entry.Field,
				Previous: entry.PreviousNumber, Current: entry.CurrentNumber,
			}
		}
	}

	for _, entry := range declaration.LegacyReads {
		if !entry.Legacy {
			continue
		}
		if entry.Resolved != entry.Unknown {
			return CompatibilityDeclaration{}, &LegacyValueMisreadError{
				Column: entry.Column, Resolved: entry.Resolved, Unknown: entry.Unknown,
			}
		}
	}

	if declaration.MigrationDirection != (MigrationDirectionEvidence{}) {
		if strings.TrimSpace(declaration.MigrationDirection.Forward) == "" {
			return CompatibilityDeclaration{}, &UnprovenMigrationDirectionError{Direction: "forward"}
		}
		if strings.TrimSpace(declaration.MigrationDirection.Reverse) == "" {
			return CompatibilityDeclaration{}, &UnprovenMigrationDirectionError{Direction: "reverse"}
		}
	}

	return declaration, nil
}

// protoFieldLine matches one "type name = number;" field declaration line
// inside a .proto message body -- deliberately narrow: this repository's
// own api/proto/codeflux/v1 files, not a general protobuf grammar.
var protoFieldLine = regexp.MustCompile(`^\s*(?:repeated\s+|optional\s+)?[\w.]+\s+(\w+)\s*=\s*(\d+)\s*;`)

// ParseProtoMessageFields extracts every field-number pair declared
// directly inside one named message block of a .proto source, including
// fields nested inside a oneof, by counting braces to find the message's
// own matching close rather than scanning to the next "message" keyword --
// a oneof's nested braces would otherwise be mistaken for the end of the
// enclosing message.
//
// It exists so PIPE-041's own tests build FieldSurfaceEntry values from
// this repository's actual wire contract (api/proto/codeflux/v1/*.proto)
// rather than from invented field numbers nothing on disk agrees with.
func ParseProtoMessageFields(source []byte, message string) (map[string]int, error) {
	marker := []byte("message " + message)
	start := bytes.Index(source, marker)
	if start < 0 {
		return nil, fmt.Errorf("no message named %q in source", message)
	}
	rest := source[start:]
	open := bytes.IndexByte(rest, '{')
	if open < 0 {
		return nil, fmt.Errorf("message %q has no opening brace", message)
	}
	depth := 0
	end := -1
	for index := open; index < len(rest); index++ {
		switch rest[index] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				end = index
			}
		}
		if end >= 0 {
			break
		}
	}
	if end < 0 {
		return nil, fmt.Errorf("message %q has no matching closing brace", message)
	}

	fields := map[string]int{}
	for _, line := range strings.Split(string(rest[open+1:end]), "\n") {
		match := protoFieldLine.FindStringSubmatch(line)
		if match == nil {
			continue
		}
		number, err := strconv.Atoi(match[2])
		if err != nil {
			continue
		}
		fields[match[1]] = number
	}
	if len(fields) == 0 {
		return nil, fmt.Errorf("message %q parsed to zero fields", message)
	}
	return fields, nil
}
