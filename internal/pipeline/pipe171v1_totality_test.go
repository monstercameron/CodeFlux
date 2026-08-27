package pipeline

import "testing"

// PIPE-171-V1. The three totality defects the fuzz target found, pinned as
// named regressions so a future edit to ParseStageEvidence fails with a
// sentence rather than with a corpus file.
//
// All three share one shape: ParseStageEvidence CONSUMED a key and then
// Flatten wrote something else, or nothing. Consumption is the parser's only
// irreversible act -- a key it leaves alone lands in Extra verbatim and always
// round-trips -- so every totality break has to be a key it claimed and could
// not give back.

// TestPIPE171V1_APlainDerivedDerivationKeySurvivesTheRoundTrip.
//
// A row carrying atoms_derivation:"derived" is real drift: CheckVocabulary
// reports it precisely because the value discloses nothing. But the vocabulary
// gate reports, it does not rewrite, and the waves are what fix the writer.
// Until then the row has to read back byte for byte, and it did not: the
// parser claimed the key into Population.Derivation and Flatten then declined
// to write it, because "derived" writes no key. Both halves are correct on
// their own; together they deleted a key from a durable row.
func TestPIPE171V1_APlainDerivedDerivationKeySurvivesTheRoundTrip(t *testing.T) {
	flat := map[string]any{"atoms_examined": 3, "atoms_derivation": "derived"}

	envelope, violations := ParseStageEvidence(flat)
	rebuilt := envelope.Flatten()

	if _, present := rebuilt["atoms_derivation"]; !present {
		t.Errorf("the round trip deleted atoms_derivation from a durable "+
			"row; rebuilt = %+v", rebuilt)
	}
	if got, want := canonicalJSON(t, rebuilt), canonicalJSON(t, flat); got != want {
		t.Errorf("round trip changed a durable row.\n before: %s\n  after: %s",
			want, got)
	}
	// The key is still drift, and reporting it is the correct response.
	reported := false
	for _, violation := range violations {
		if violation.Key == "atoms_derivation" {
			reported = true
		}
	}
	if !reported {
		t.Error("the key survived but stopped being reported as drift, so " +
			"the wave that should fix the writer has lost its prompt")
	}
}

// TestPIPE171V1_ABlankSubjectExaminedKeyIsNotSwallowed.
//
// " _examined" has a subject that is whitespace. The parser accepted it as a
// population, because it tested the subject for emptiness rather than for
// blankness; Flatten then trimmed the subject to nothing and wrote no key at
// all. The row lost a key and nothing said so.
func TestPIPE171V1_ABlankSubjectExaminedKeyIsNotSwallowed(t *testing.T) {
	for _, key := range []string{" _examined", "\t_examined", "  _examined"} {
		flat := map[string]any{key: 1}
		envelope, violations := ParseStageEvidence(flat)
		rebuilt := envelope.Flatten()

		if got, want := canonicalJSON(t, rebuilt), canonicalJSON(t, flat); got != want {
			t.Errorf("%q: round trip lost the key.\n before: %s\n  after: %s",
				key, want, got)
		}
		if envelope.Population != nil {
			t.Errorf("%q: a whitespace subject was adopted as the "+
				"population; Flatten cannot write it back", key)
		}
		named := false
		for _, violation := range violations {
			if violation.Key == key {
				named = true
			}
		}
		if !named {
			t.Errorf("%q names no subject and is not reported as a bare "+
				"examined; violations = %+v", key, violations)
		}
	}
}

// TestPIPE171V1_APaddedSubjectIsNotSilentlyRenamed.
//
// The worst of the three, because it is a rewrite rather than a loss: the
// parser took " atoms_examined", trimmed the subject on the way out, and wrote
// "atoms_examined". A reader joining on the canonical spelling would now find
// a row that never carried it, and a map holding BOTH keys would lose one to
// the collision.
func TestPIPE171V1_APaddedSubjectIsNotSilentlyRenamed(t *testing.T) {
	flat := map[string]any{" atoms_examined": 1}
	envelope, _ := ParseStageEvidence(flat)
	rebuilt := envelope.Flatten()

	if _, renamed := rebuilt["atoms_examined"]; renamed {
		t.Errorf("the round trip invented the canonical spelling from a "+
			"padded one; rebuilt = %+v", rebuilt)
	}
	if got, want := canonicalJSON(t, rebuilt), canonicalJSON(t, flat); got != want {
		t.Errorf("round trip renamed a key.\n before: %s\n  after: %s",
			want, got)
	}

	// And the collision case, which is where the rename destroys data.
	both := map[string]any{" atoms_examined": 1, "atoms_examined": 2}
	envelope, _ = ParseStageEvidence(both)
	if got, want := canonicalJSON(t, envelope.Flatten()),
		canonicalJSON(t, both); got != want {
		t.Errorf("a padded key collided with the canonical one and one count "+
			"was lost.\n before: %s\n  after: %s", want, got)
	}
}

// TestPIPE171V1_ABlankMechanismOrPopulationValueIsNotSwallowed.
//
// Found by FuzzParseStageEvidenceRoundTrip, seeded in
// testdata/fuzz/FuzzParseStageEvidenceRoundTrip/8803163b8280ca12. The fourth
// instance of the same shape, on three more keys: Flatten writes
// established_by and population only when the value survives TrimSpace, and
// the parser claimed them whenever the value was merely non-empty. A row
// carrying established_by:" " -- which a stage produces the moment a mechanism
// string is built from an empty template -- came back without the key.
//
// It matters more than it looks. established_by is one leg of the triple
// hardGateUnavailable matches, so this is the round trip quietly converting a
// malformed skip into an absent one: the evidence goes from "names a mechanism
// nobody can read" to "names no mechanism at all", and only the first is
// visible as a defect.
func TestPIPE171V1_ABlankMechanismOrPopulationValueIsNotSwallowed(t *testing.T) {
	for _, flat := range []map[string]any{
		{"0_examined": 0, "established_by": " "},
		{"atoms_examined": 3, "established_by": "\t"},
		{"established_by": " ", "skip_authority": "declared-run-profile"},
		{"skip_authority": "declared-run-profile", "population": " "},
		{
			"skip_authority": "mechanically-established-empty-population",
			"population":     "  ",
			"established_by": "  ",
		},
	} {
		envelope, _ := ParseStageEvidence(flat)
		if got, want := canonicalJSON(t, envelope.Flatten()),
			canonicalJSON(t, flat); got != want {
			t.Errorf("round trip lost a blank-valued key.\n before: %s\n  after: %s",
				want, got)
		}
	}
}

// TestPIPE171V1_ThePopulationsMechanismIsWrittenVerbatimLikeTheSkipsIs.
//
// Found by FuzzParseStageEvidenceRoundTrip, seed
// testdata/fuzz/FuzzParseStageEvidenceRoundTrip/5e300e03ba2f77ad. The fifth of
// the family and the only VALUE rewrite rather than a key loss: a row carrying
// established_by:" 0" came back as established_by:"0".
//
// The cause is that Flatten has TWO writers for established_by and they did
// not agree. Skip's writes the value verbatim, guarded by TrimSpace;
// Population's wrote the TRIMMED value. Which one runs depends on whether the
// row also carries a skip_authority, so the same mechanism string survived or
// was rewritten depending on a different key entirely.
//
// Verbatim is the correct half. established_by is one leg of the triple
// hardGateUnavailable matches, that reader already trims on read, and nothing
// downstream may rewrite a durable row to tidy it.
func TestPIPE171V1_ThePopulationsMechanismIsWrittenVerbatimLikeTheSkipsIs(t *testing.T) {
	for _, padded := range []string{" 0", " a scan", "a scan ", "\ta scan\n"} {
		withPopulation := StageEvidence{Population: &StagePopulation{
			Subject: "atoms", Examined: 1, EstablishedBy: padded,
		}}
		if got := withPopulation.Flatten()[KeyEstablishedBy]; got != padded {
			t.Errorf("a population wrote established_by as %q from %q; the "+
				"round trip rewrote a durable row to tidy it", got, padded)
		}

		withSkip := NewStageSkip(SkipAuthorityEmptyPopulation, "molecules", padded)
		if got := withSkip.Flatten()[KeyEstablishedBy]; got != padded {
			t.Errorf("a skip wrote established_by as %q from %q", got, padded)
		}

		// The two owners agree, which is the property that was missing.
		both := withSkip
		both.Population = &StagePopulation{
			Subject: "atoms", Examined: 1, EstablishedBy: padded,
		}
		if got := both.Flatten()[KeyEstablishedBy]; got != padded {
			t.Errorf("with both owners present established_by is %q, want %q",
				got, padded)
		}
	}

	// And the row round trips, which is what the fuzzer was asserting.
	for _, flat := range []map[string]any{
		{"0_examined": 0, "established_by": " 0"},
		{"atoms_examined": 3, "established_by": " a scan "},
		{
			"skip_authority": "declared-run-profile",
			"population":     " molecules ",
			"established_by": " a scan ",
		},
	} {
		envelope, _ := ParseStageEvidence(flat)
		if got, want := canonicalJSON(t, envelope.Flatten()),
			canonicalJSON(t, flat); got != want {
			t.Errorf("round trip rewrote a padded value.\n before: %s\n  after: %s",
				want, got)
		}
	}
}
