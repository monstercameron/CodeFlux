package pipeline

import "strings"

// PIPE-170a: the normalized failure signature.
//
// Two failures are "the same failure" when the only thing separating their
// prose is bookkeeping: the attempt counter that incremented, the temporary
// worktree the run happened to be given. A signature is what remains once
// that bookkeeping is removed, and it is the key every PIPE-170b detection
// groups by.

const (
	// FailureSignatureMaximumBytes bounds one signature.
	//
	// The storage layer already bounds a durable normalized failure at 2048
	// bytes (episode_attempt_transitions), so a signature derived from one
	// cannot usefully be longer, and a signature derived from unbounded prose
	// (a test log, a compiler dump) must not be allowed to grow without limit
	// just because it arrived through a different door. Truncation is applied
	// AFTER normalization so the bound cuts signal rather than bookkeeping.
	FailureSignatureMaximumBytes = 2048

	// failureSignaturePathTailSegments is how much of a canonicalized path
	// survives. Three keeps "cmd/generated/main.go" whole -- the shape almost
	// every path in a run report actually has -- while discarding the
	// per-run temporary root above it, which is the volatile half.
	failureSignaturePathTailSegments = 3

	// failureSignatureElidedPathPrefix marks a path that lost leading
	// segments, so a reader can tell a shortened path from a genuinely
	// relative one rather than believing the run wrote to a different place.
	failureSignatureElidedPathPrefix = ".../"
)

// NormalizeFailureSignature reduces one already-redacted failure text to the
// canonical form two occurrences of the same failure share.
//
// DERIVED FROM A PROVEN RULE, WIDENED BY ONE AXIS. The digit half is
// digitFreePlanningRejection (internal/coordinator/planning_wall_clock.go)
// exactly: strip every ASCII digit, keep everything else. That rule has been
// the identical-rejection breaker's comparison since PIPE-149ab, and its
// reasoning holds generally -- an attempt counter is the one part of an
// otherwise unchanged rejection that moves. Measured on rung 6's retained
// database, it takes 825 narration messages from 320 distinct texts to 91:
// the counter, not the content, is what most "different" failures differ by.
//
// The path half is new. digitFreePlanningRejection is digit-free only, and
// PIPE-170a asks for path-free too, because a failure naming an absolute path
// inside a per-run worktree cannot match the same failure from another run.
// Canonicalizing rather than deleting keeps the identifying tail: the file a
// reader needs is "cmd/generated/main.go", not the temporary directory above
// it. Identifiers are deliberately untouched -- a symbol name is the signal,
// not noise, and two failures about different functions are different
// failures.
//
// Order matters: paths are canonicalized BEFORE digits are stripped, because
// the volatile part of a temporary root ("codeflux-run-4187") is digits, and
// removing them first would leave two different roots looking alike for the
// wrong reason.
//
// Honest limitation, measured rather than assumed: in rung 6 the path axis is
// nearly inert -- exactly one message carries a volume-qualified path and two
// carry a backslash at all, because the run's own prose reports repository-
// relative paths already. It is carried for the cross-machine and
// cross-worktree comparisons the digit axis cannot serve, not because it does
// work on today's corpus.
func NormalizeFailureSignature(text string) string {
	if text == "" {
		return ""
	}
	// Per field rather than over the whole string, so a field that was
	// nothing but a number disappears instead of leaving a gap. Stripping
	// digits from "0 of 1 produced" in one pass yields " of  produced", whose
	// doubled spaces are both ugly to read and one more thing two otherwise
	// identical failures can differ by.
	fields := strings.Fields(text)
	kept := make([]string, 0, len(fields))
	for _, field := range fields {
		canonical := stripSignatureDigits(canonicalizeSignaturePathToken(field))
		if canonical == "" {
			continue
		}
		kept = append(kept, canonical)
	}
	signature := strings.Join(kept, " ")
	if len(signature) > FailureSignatureMaximumBytes {
		signature = signature[:validSignaturePrefix(signature, FailureSignatureMaximumBytes)]
	}
	return signature
}

// stripSignatureDigits is digitFreePlanningRejection's rule, unchanged.
func stripSignatureDigits(text string) string {
	var builder strings.Builder
	builder.Grow(len(text))
	for _, character := range text {
		if character < '0' || character > '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

// canonicalizeSignaturePathToken rewrites one whitespace-delimited token when
// it looks like a filesystem path, and returns it untouched when it does not.
//
// A token is treated as a path only when it carries a separator, so ordinary
// prose, symbol names, and package paths written without one are left exactly
// as they are.
func canonicalizeSignaturePathToken(token string) string {
	if !strings.ContainsAny(token, `/\`) {
		return token
	}
	// Punctuation that ends a sentence is not part of the path, and keeping
	// it attached would make the same path compare unequal to itself.
	trailing := ""
	for len(token) > 0 {
		last := token[len(token)-1]
		if last == '.' || last == ',' || last == ';' || last == ':' || last == ')' {
			trailing = string(last) + trailing
			token = token[:len(token)-1]
			continue
		}
		break
	}
	if token == "" {
		return trailing
	}
	canonical := strings.ReplaceAll(token, `\`, "/")
	// A Windows volume is machine identity, never failure identity.
	if len(canonical) > 1 && canonical[1] == ':' {
		canonical = canonical[2:]
	}
	segments := strings.Split(strings.TrimPrefix(canonical, "/"), "/")
	kept := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment != "" {
			kept = append(kept, segment)
		}
	}
	if len(kept) == 0 {
		return trailing
	}
	if len(kept) <= failureSignaturePathTailSegments {
		return strings.Join(kept, "/") + trailing
	}
	return failureSignatureElidedPathPrefix +
		strings.Join(kept[len(kept)-failureSignaturePathTailSegments:], "/") + trailing
}

// validSignaturePrefix is the largest cut at or below maximum that does not
// split a multi-byte rune, so a truncated signature stays valid UTF-8 and
// stays comparable to itself.
func validSignaturePrefix(text string, maximum int) int {
	if maximum >= len(text) {
		return len(text)
	}
	cut := maximum
	for cut > 0 && !isSignatureRuneStart(text[cut]) {
		cut--
	}
	return cut
}

func isSignatureRuneStart(character byte) bool {
	return character&0xC0 != 0x80
}
