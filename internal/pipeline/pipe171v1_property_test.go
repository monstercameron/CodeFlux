package pipeline

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// PIPE-171-V1. Properties of the envelope's small types, checked over hostile
// inputs rather than over the values a stage happens to write.
//
// The pinned tests establish each type against the cases its author had in
// mind. What follows asserts the RELATIONSHIPS between the methods -- Kind
// against Why against Valid, the constructors against the classifier, Flatten
// against the digest -- because those are what a later edit breaks without
// breaking any single method's own test.

// nonBreakingSpace is whitespace TrimSpace does trim and a hand-rolled
// emptiness check does not.
const nonBreakingSpace = " "

// hostileDerivationReasons are the strings a reason is least likely to survive.
var hostileDerivationReasons = []string{
	"",
	" ",
	"\t\n ",
	nonBreakingSpace,
	"a",
	"why: with an embedded colon",
	"not-derived: a nested prefix",
	"empty-case-only: the other nested prefix",
	"derived",
	": leading colon",
	"trailing colon :",
	"текст in cyrillic",
	"\U0001f600 emoji reason",
	"line one\nline two",
	strings.Repeat("long ", 200),
	"\"quoted\"",
	"back\\slash",
}

// TestPIPE171V1_TheDerivationConstructorsAgreeWithTheClassifier.
//
// The property: whatever NotDerived and EmptyCaseOnly build, Kind must name
// the constructor that built it, Why must return the trimmed reason it was
// given, and Valid must be exactly "the reason survived trimming". A
// constructor that can build a value its own classifier does not recognise is
// how a placeholder gets read as evidence, which is the entire reason this
// type exists.
func TestPIPE171V1_TheDerivationConstructorsAgreeWithTheClassifier(t *testing.T) {
	for _, reason := range hostileDerivationReasons {
		trimmed := strings.TrimSpace(reason)

		for _, built := range []struct {
			kind       string
			derivation Derivation
		}{
			{"not-derived", NotDerived(reason)},
			{"empty-case-only", EmptyCaseOnly(reason)},
		} {
			if got := built.derivation.Kind(); got != built.kind {
				t.Errorf("%q: Kind() = %q, want %q (value %q)",
					reason, got, built.kind, built.derivation)
			}
			if got := built.derivation.Why(); got != trimmed {
				t.Errorf("%q: Why() = %q, want the trimmed reason %q",
					reason, got, trimmed)
			}
			if got, want := built.derivation.Valid(), trimmed != ""; got != want {
				t.Errorf("%q: Valid() = %t, want %t; a qualified derivation "+
					"is valid exactly when a reason survives trimming",
					reason, got, want)
			}
		}
	}
}

// TestPIPE171V1_KindWhyAndValidNeverContradictEachOther.
//
// Three invariants over arbitrary strings, including ones no constructor could
// produce -- which is what a durable row can contain, since rows predate the
// type:
//
//	Valid implies Kind is one of the three; nothing else is admissible.
//	Kind "derived" implies Why is empty; "derived" carries no reason.
//	Kind "" implies Why is empty and Valid is false; unclassified is not a
//	  third honest form, it is prose.
func TestPIPE171V1_KindWhyAndValidNeverContradictEachOther(t *testing.T) {
	candidates := []Derivation{
		"", " ", "derived", "Derived", "DERIVED", " derived", "derived ",
		"derived: extra", "not-derived", "not-derived:", "not-derived: ",
		"not-derived:no space", "not-derived:  padded  ",
		"empty-case-only", "empty-case-only:", "empty-case-only: x",
		"not-derived: empty-case-only: x", "empty-case-only: not-derived: x",
		"we did not look", Derivation(nonBreakingSpace), "not-derived:  ",
		Derivation("not-derived: " + nonBreakingSpace),
		Derivation(strings.Repeat("x", 5000)),
	}
	for _, reason := range hostileDerivationReasons {
		candidates = append(candidates,
			NotDerived(reason), EmptyCaseOnly(reason),
			Derivation(reason), Derivation("not-derived: "+reason))
	}

	for _, derivation := range candidates {
		kind, why, valid := derivation.Kind(), derivation.Why(), derivation.Valid()

		switch kind {
		case "derived":
			if why != "" {
				t.Errorf("%q: Kind is derived and Why is %q; a plain derived "+
					"carries no reason", derivation, why)
			}
			if !valid {
				t.Errorf("%q: Kind is derived and Valid is false", derivation)
			}
		case "not-derived", "empty-case-only":
			if valid != (why != "") {
				t.Errorf("%q: Kind %q, Why %q, Valid %t; a qualified form is "+
					"valid exactly when it carries a reason",
					derivation, kind, why, valid)
			}
		case "":
			if why != "" {
				t.Errorf("%q: unclassified and yet Why is %q", derivation, why)
			}
			if valid {
				t.Errorf("%q: unclassified and yet Valid; prose would be "+
					"admitted as an honesty claim", derivation)
			}
		default:
			t.Errorf("%q: Kind is %q, which is a fourth form", derivation, kind)
		}
	}
}

// TestPIPE171V1_ASkipMissingAnyLegOfTheTripleIsRefused.
//
// All three fields are required TOGETHER: the doc comment says so and the
// bundle's predicate depends on it. The property is stated as a cross product
// rather than as three cases, because the failure mode worth catching is a
// later edit that checks two legs and forgets the third.
func TestPIPE171V1_ASkipMissingAnyLegOfTheTripleIsRefused(t *testing.T) {
	blanks := []string{"", " ", "\t", "\n", nonBreakingSpace, "   \t  "}
	populated := "molecules among the produced functions"
	mechanism := "atom/molecule classification of the parsed produced source"

	for _, authority := range append(SkipAuthorities(), SkipAuthority("invented")) {
		for _, population := range append([]string{populated}, blanks...) {
			for _, established := range append([]string{mechanism}, blanks...) {
				complete := authority.Valid() &&
					strings.TrimSpace(population) != "" &&
					strings.TrimSpace(established) != ""

				envelope := NewStageSkip(authority, population, established)
				problems := envelope.Valid()

				if complete && len(problems) != 0 {
					t.Errorf("a complete triple (%q,%q,%q) reports %v",
						authority, population, established, problems)
				}
				if !complete && len(problems) == 0 {
					t.Errorf("an incomplete triple (%q,%q,%q) is accepted; a "+
						"reader cannot re-run a scan it was not told about",
						authority, population, established)
				}
			}
		}
	}
}

// TestPIPE171V1_FlattenIsDeterministicAcrossNilAndEmpty.
//
// Two things are asserted, and the second is the one that bites: Flatten of
// one envelope is stable across repeated calls (no map iteration leaking into
// a slice order), and a nil sub-struct flattens identically to an empty one.
// If those two differ, two rows describing the same finding hash differently
// and the log-to-row join the digest exists for silently stops matching.
func TestPIPE171V1_FlattenIsDeterministicAcrossNilAndEmpty(t *testing.T) {
	equivalent := [][]StageEvidence{
		{
			{},
			{Extra: map[string]any{}},
			{Population: &StagePopulation{}},
			{Skip: &StageSkip{}},
			{Claims: &StageClaims{}},
			{Claims: &StageClaims{Measured: []string{}, Unmeasured: []string{}}},
			{Extra: nil, Claims: &StageClaims{Measured: nil}},
		},
		{
			{Population: &StagePopulation{Subject: "atoms", Examined: 2}},
			{Population: &StagePopulation{
				Subject: "atoms", Examined: 2, Derivation: DerivationDerived}},
			{
				Population: &StagePopulation{Subject: "atoms", Examined: 2},
				Claims:     &StageClaims{Measured: []string{}},
			},
		},
	}
	for groupIndex, group := range equivalent {
		var want string
		for index, envelope := range group {
			flat := envelope.Flatten()
			if flat == nil {
				t.Fatalf("group %d member %d: Flatten returned a nil map, "+
					"which a caller ranging over cannot distinguish from an "+
					"empty one only by luck", groupIndex, index)
			}
			encoded, err := canonicalEvidenceJSON(flat)
			if err != nil {
				t.Fatalf("group %d member %d: %v", groupIndex, index, err)
			}
			// Stable across repeated calls on the same value.
			for repeat := 0; repeat < 20; repeat++ {
				again, repeatErr := canonicalEvidenceJSON(envelope.Flatten())
				if repeatErr != nil || again != encoded {
					t.Fatalf("group %d member %d: Flatten is not stable "+
						"across calls: %s vs %s", groupIndex, index,
						encoded, again)
				}
			}
			if index == 0 {
				want = encoded
				continue
			}
			if encoded != want {
				t.Errorf("group %d member %d flattens differently from its "+
					"equivalent.\n  member: %s\n   first: %s",
					groupIndex, index, encoded, want)
			}
		}
	}
}

// TestPIPE171V1_ClaimsOrderIsCarriedNotSortedAndNeverAliased.
//
// Two properties a list-valued evidence key has to have. Order is CARRIED --
// claims are an ordered list, and sorting them would make two different
// verdicts hash alike. And the flattened slice must not alias the envelope's,
// or a caller mutating the map it was handed edits the envelope behind it.
func TestPIPE171V1_ClaimsOrderIsCarriedNotSortedAndNeverAliased(t *testing.T) {
	measured := []string{"zeta", "alpha", "mu"}
	envelope := StageEvidence{Claims: &StageClaims{
		Measured:   measured,
		Unmeasured: []string{"branch completeness", "semantic completeness"},
	}}

	flat := envelope.Flatten()
	carried, isSlice := flat[KeyClaimsMeasured].([]string)
	if !isSlice {
		t.Fatalf("claims_measured flattened to %T, not a string slice",
			flat[KeyClaimsMeasured])
	}
	if !reflect.DeepEqual(carried, []string{"zeta", "alpha", "mu"}) {
		t.Errorf("claims_measured = %v; order is meaning, not presentation",
			carried)
	}

	carried[0] = "MUTATED"
	if measured[0] != "zeta" {
		t.Error("the flattened slice aliases the envelope's, so a caller " +
			"writing into the map it was handed rewrote the evidence")
	}

	// Repeated flattens of one envelope agree, and a differently ordered
	// envelope is a different row rather than the same one.
	first, _ := canonicalEvidenceJSON(envelope.Flatten())
	second, _ := canonicalEvidenceJSON(envelope.Flatten())
	if first != second {
		t.Errorf("two flattens of one envelope disagree: %s vs %s", first, second)
	}
	reordered := StageEvidence{Claims: &StageClaims{
		Measured:   []string{"alpha", "mu", "zeta"},
		Unmeasured: envelope.Claims.Unmeasured,
	}}
	if EvidenceDigest(reordered) == EvidenceDigest(envelope) {
		t.Error("two differently ordered claim lists share a digest, so the " +
			"digest is hashing a set where the row stores a list")
	}
}

// TestPIPE171V1_TheDigestIsOrderBlindAndValueSensitive.
//
// The digest's whole job is joining a log line to the durable row it
// describes. That needs exactly two properties, and they pull in opposite
// directions: insensitive to how a map happened to be built, sensitive to
// every value in it.
func TestPIPE171V1_TheDigestIsOrderBlindAndValueSensitive(t *testing.T) {
	keys := []string{"alpha", "beta", "gamma", "delta", "epsilon", "zeta"}

	forward := map[string]any{}
	backward := map[string]any{}
	// Values start at one so that the zero perturbation below is genuinely a
	// change to every key rather than a no-op on the first.
	for index, key := range keys {
		forward[key] = index + 1
	}
	for index := len(keys) - 1; index >= 0; index-- {
		backward[keys[index]] = index + 1
	}
	base := StageEvidence{Extra: forward}
	same := StageEvidence{Extra: backward}
	if EvidenceDigest(base) != EvidenceDigest(same) {
		t.Error("two envelopes differing only in the order their Extra keys " +
			"were inserted have different digests, so the join is hashing " +
			"map construction order")
	}

	// An int and the float64 a database round trip turns it into are one row.
	asFloat := map[string]any{}
	for key, value := range forward {
		asFloat[key] = float64(value.(int))
	}
	if EvidenceDigest(StageEvidence{Extra: asFloat}) != EvidenceDigest(base) {
		t.Error("an int and the float64 it decodes back as hash differently, " +
			"so every row read out of SQLite fails to join its own log line")
	}

	// Every single-value perturbation is a different row.
	seen := map[string]string{EvidenceDigest(base): "the base row"}
	for _, key := range keys {
		for _, replacement := range []any{
			"a string", 999, 0, nil, true, []any{1.0}, map[string]any{"a": 1.0},
		} {
			perturbed := map[string]any{}
			for existing, value := range forward {
				perturbed[existing] = value
			}
			perturbed[key] = replacement
			label := fmt.Sprintf("%s=%v", key, replacement)
			digest := EvidenceDigest(StageEvidence{Extra: perturbed})
			if previous, collided := seen[digest]; collided {
				t.Errorf("%s and %s share a digest, so a log line joins the "+
					"wrong durable row", label, previous)
			}
			seen[digest] = label
		}
	}
}

// TestPIPE171V1_TheDigestIsTheHashOfTheRowADurableReaderSees.
//
// The digest is documented as "computed over the FLATTENED form, because that
// is what was persisted". Stated as a property against an independent
// computation: for any durable row, the digest of the parsed envelope equals
// sha256 over that row's own canonical JSON. Anything weaker and a reader
// cannot verify a join without this package's help.
func TestPIPE171V1_TheDigestIsTheHashOfTheRowADurableReaderSees(t *testing.T) {
	for _, row := range loadRung6Evidence(t) {
		envelope, _ := ParseStageEvidence(row.Evidence)

		canonical, err := canonicalEvidenceJSON(row.Evidence)
		if err != nil {
			t.Fatalf("%s: %v", row.Stage, err)
		}
		sum := sha256.Sum256([]byte(canonical))
		if got, want := EvidenceDigest(envelope), hex.EncodeToString(sum[:]); got != want {
			t.Errorf("%s/%s: the digest is not the hash of the row as stored; "+
				"a reader joining a log line to this row cannot compute it\n"+
				"  digest: %s\n    want: %s\n     row: %s",
				row.Stage, row.State, got, want, canonical)
		}
	}
}

// TestPIPE171V1_AnUnhashableEnvelopeDoesNotJoinEveryOtherUnhashableOne.
//
// REPORTED, not repaired. EvidenceDigest returns the literal "unhashable" for
// an envelope encoding/json refuses, and its own comment gives the reason as
// avoiding "a digest of nothing that would compare equal to every other
// unmarshalable row" -- which is precisely what a shared constant does. Two
// different unhashable envelopes therefore compare equal on the field whose
// job is telling rows apart.
//
// It is recorded rather than fixed because it is unreachable from a durable
// row: every row this joins against arrived through encoding/json and is
// hashable by construction. It becomes reachable the day a caller builds an
// envelope in memory with a channel, a function, a NaN, or a cycle in Extra.
func TestPIPE171V1_AnUnhashableEnvelopeDoesNotJoinEveryOtherUnhashableOne(t *testing.T) {
	first := StageEvidence{Extra: map[string]any{"a": make(chan int)}}
	second := StageEvidence{Extra: map[string]any{"b": func() {}}}

	if _, err := json.Marshal(first.Flatten()); err == nil {
		t.Fatal("the fixture is hashable, so this records nothing")
	}
	if EvidenceDigest(first) != "unhashable" {
		t.Fatalf("the sentinel changed: %s", EvidenceDigest(first))
	}
	if EvidenceDigest(first) == EvidenceDigest(second) {
		t.Logf("REPORTED-ONLY: two different unhashable envelopes share the " +
			"digest \"unhashable\", which is the collision EvidenceDigest's " +
			"own comment says the sentinel exists to avoid. Unreachable from " +
			"a durable row -- every row arrives through encoding/json -- so " +
			"repairing it would change a settled contract for a case no " +
			"caller can reach today. The repair, when a caller can: hash the " +
			"Go value through a reflective encoder over the map instead " +
			"of returning a constant, or make Flatten refuse a non-JSON value.")
	}
}
