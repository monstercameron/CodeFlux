package pipeline

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
)

// PIPE-164a. The envelope's contract is byte compatibility, so the tests that
// matter are the ones that read evidence this package did not write.
//
// testdata/rung6_stage_evidence.tsv holds 71 rows lifted from the rung-6
// ladder run of 2026-08-24 — one representative row per (stage, state) pair,
// reassembled whole from pipeline_stage_records.evidence_json. They are real
// durable rows: nothing in this package produced them, no test fixture shaped
// them, and no migration can rewrite them. If the envelope cannot read those
// and write them back unchanged, it is not byte compatible, whatever a
// hand-written fixture says.

// rung6Row is one real durable evidence row.
type rung6Row struct {
	Stage    string
	State    string
	Raw      string
	Evidence map[string]any
}

// loadRung6Evidence reads the corpus. Every line is <stage>|<state> TAB json.
func loadRung6Evidence(t *testing.T) []rung6Row {
	t.Helper()
	content, err := os.ReadFile("testdata/rung6_stage_evidence.tsv")
	if err != nil {
		t.Fatalf("reading the rung-6 corpus: %v", err)
	}
	var rows []rung6Row
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			t.Fatalf("malformed corpus line: %.80s", line)
		}
		identity := strings.SplitN(parts[0], "|", 2)
		if len(identity) != 2 {
			t.Fatalf("malformed corpus identity: %q", parts[0])
		}
		var evidence map[string]any
		if err := json.Unmarshal([]byte(parts[1]), &evidence); err != nil {
			t.Fatalf("corpus row %s is not a JSON object: %v", parts[0], err)
		}
		rows = append(rows, rung6Row{
			Stage: identity[0], State: identity[1],
			Raw: parts[1], Evidence: evidence,
		})
	}
	if len(rows) < 60 {
		t.Fatalf("the corpus holds %d row(s); it has been truncated and every "+
			"byte-compatibility claim below is now vacuous", len(rows))
	}
	return rows
}

// TestPIPE164a_EveryRealDurableRowParsesLosslessly is the byte-compatibility
// proof, in the direction that matters most: old rows in, identical rows out.
//
// A parser that could only read what it wrote would be worthless here — the
// whole reason the envelope flattens instead of introducing a schema is that
// run databases full of these rows already exist and nothing may rewrite them.
// So this asserts the round trip over every real row, comparing canonical JSON
// rather than Go values, because JSON is what the durable readers see.
func TestPIPE164a_EveryRealDurableRowParsesLosslessly(t *testing.T) {
	for _, row := range loadRung6Evidence(t) {
		t.Run(row.Stage+"/"+row.State, func(t *testing.T) {
			envelope, _ := ParseStageEvidence(row.Evidence)
			rebuilt := envelope.Flatten()

			before := canonicalJSON(t, row.Evidence)
			after := canonicalJSON(t, rebuilt)
			if before != after {
				t.Errorf("the round trip changed a real durable row.\n"+
					" before: %s\n  after: %s", before, after)
			}
		})
	}
}

// TestPIPE164a_TheSkipTripleSerializesByteIdenticallyToTodaysHelper is the
// hard constraint stated as an assertion.
//
// hardGateUnavailable and the skip audit both match skip_authority,
// population and established_by by exact JSON tag, against rows written months
// ago. The envelope's skip constructor has to produce those three bytes for
// byte and nothing else, or every run in every existing database becomes a
// bundle failure the moment a stage adopts the type.
func TestPIPE164a_TheSkipTripleSerializesByteIdenticallyToTodaysHelper(t *testing.T) {
	const population = "molecules among the produced functions"
	const mechanism = "atom/molecule classification of the parsed produced source"

	// Exactly what skippedEmptyPopulation writes today, by hand.
	todaysHelper := map[string]any{
		"skip_authority": "mechanically-established-empty-population",
		"population":     population,
		"established_by": mechanism,
	}
	envelope := NewEmptyPopulationSkip(population, mechanism)

	if got, want := canonicalJSON(t, envelope.Flatten()),
		canonicalJSON(t, todaysHelper); got != want {
		t.Fatalf("the typed skip does not serialize to today's triple.\n"+
			"  typed: %s\n  today: %s", got, want)
	}
	if problems := envelope.Valid(); len(problems) != 0 {
		t.Errorf("a complete skip reports problems: %v", problems)
	}
}

// TestPIPE164a_EveryRealSkipRowIsReadAsASkipByTheEnvelope checks the same
// thing from the other end: the envelope must RECOGNISE the skips already in
// the database, not merely fail to corrupt them.
func TestPIPE164a_EveryRealSkipRowIsReadAsASkipByTheEnvelope(t *testing.T) {
	recognised := 0
	for _, row := range loadRung6Evidence(t) {
		if _, carries := row.Evidence["skip_authority"]; !carries {
			continue
		}
		envelope, _ := ParseStageEvidence(row.Evidence)
		if envelope.Skip == nil {
			t.Errorf("%s/%s carries a skip_authority the envelope did not "+
				"read as a skip: %s", row.Stage, row.State, row.Raw)
			continue
		}
		if !envelope.Skip.Authority.Valid() {
			t.Errorf("%s/%s carries authority %q, which the closed set does "+
				"not admit; a real run wrote it, so either the run was wrong "+
				"or the set is", row.Stage, row.State, envelope.Skip.Authority)
		}
		if problems := envelope.Valid(); len(problems) != 0 {
			t.Errorf("%s/%s is a real accepted skip the envelope calls "+
				"malformed: %v\n  row: %s", row.Stage, row.State, problems,
				row.Raw)
		}
		recognised++
	}
	if recognised == 0 {
		t.Fatal("no real skip row was examined; the corpus no longer holds " +
			"one and this proves nothing")
	}
	t.Logf("recognised %d real skip row(s)", recognised)
}

// TestPIPE164a_APopulationBesideASkipWritesOneEstablishedBy pins the
// precedence rule, which is the one place the flattening could plausibly
// double-write a durable key.
//
// Real rows do carry both: molecule-mutation skipped with molecules_examined
// beside the triple, resource-lifetime with functions_scanned. Skip owns
// established_by because Skip's spelling is what the durable readers match.
func TestPIPE164a_APopulationBesideASkipWritesOneEstablishedBy(t *testing.T) {
	const mechanism = "composition-mutation candidate discovery"
	envelope := NewEmptyPopulationSkip("composition mutants", mechanism)
	envelope.Population = &StagePopulation{
		Subject: "molecules", Examined: 2, EstablishedBy: mechanism,
	}

	flat := envelope.Flatten()
	if got := flat[KeyEstablishedBy]; got != mechanism {
		t.Errorf("established_by = %v, want the skip's mechanism", got)
	}
	if got := flat["molecules_examined"]; got != 2 {
		t.Errorf("molecules_examined = %v, want 2", got)
	}
	if problems := envelope.Valid(); len(problems) != 0 {
		t.Errorf("a skip carrying its counted population is malformed: %v",
			problems)
	}

	// And when the two disagree, that is reported rather than silently
	// resolved: one of them is about to be dropped on write.
	envelope.Population.EstablishedBy = "a different scan entirely"
	problems := envelope.Valid()
	if len(problems) == 0 {
		t.Error("a population and a skip naming different mechanisms is " +
			"accepted, so one mechanism is dropped on write with nothing " +
			"saying so")
	}
}

// TestPIPE164a_TheDerivationAxisIsStructuralNotRemembered pins the honesty
// axis, including the part that is easy to get wrong: "derived" writes no key.
func TestPIPE164a_TheDerivationAxisIsStructuralNotRemembered(t *testing.T) {
	for _, test := range []struct {
		name       string
		derivation Derivation
		kind       string
		why        string
		valid      bool
		writesKey  bool
	}{
		{"derived", DerivationDerived, "derived", "", true, false},
		{"not derived", NotDerived("nothing scans source for secrets"),
			"not-derived", "nothing scans source for secrets", true, true},
		{"empty case only", EmptyCaseOnly("the partition was empty"),
			"empty-case-only", "the partition was empty", true, true},
		{"a reason nobody gave", Derivation("not-derived: "), "not-derived",
			"", false, true},
		{"prose that is not a derivation", Derivation("we did not look"),
			"", "", false, true},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := test.derivation.Kind(); got != test.kind {
				t.Errorf("Kind() = %q, want %q", got, test.kind)
			}
			if got := test.derivation.Why(); got != test.why {
				t.Errorf("Why() = %q, want %q", got, test.why)
			}
			if got := test.derivation.Valid(); got != test.valid {
				t.Errorf("Valid() = %t, want %t", got, test.valid)
			}
			envelope := StageEvidence{Population: &StagePopulation{
				Subject: "secrets", Examined: 0, Derivation: test.derivation,
			}}
			_, writes := envelope.Flatten()["secrets_derivation"]
			if writes != test.writesKey {
				t.Errorf("writes secrets_derivation = %t, want %t; a "+
					"\"derived\" value must write nothing, so the key's "+
					"presence always means there is a gap", writes,
					test.writesKey)
			}
		})
	}
}

// TestPIPE164a_TheClosedAuthoritySetIsClosed keeps the set from widening by
// accident. Admitting a third authority is a governance decision; this is
// where it has to be made deliberately.
func TestPIPE164a_TheClosedAuthoritySetIsClosed(t *testing.T) {
	if got := len(SkipAuthorities()); got != 2 {
		t.Errorf("the closed set holds %d authority/authorities; widening it "+
			"is a decision about what the evidence bundle accepts, not a "+
			"spelling", got)
	}
	for _, authority := range SkipAuthorities() {
		if !authority.Valid() {
			t.Errorf("%q is enumerated and not valid", authority)
		}
	}
	for _, rejected := range []SkipAuthority{
		"", "profile-authorized", "declared-unavailable-mechanism",
		"mechanically established empty population", "nothing to do",
	} {
		if rejected.Valid() {
			t.Errorf("%q is accepted; the set is not closed", rejected)
		}
	}
}

// TestPIPE164a_TheVocabularyGateCatchesTheDriftTheSweepFound is the rename map
// executed as a predicate.
//
// Each case is a real finding from the PIPE-163 sweep, not an invented one:
// the bare "examined" two stages write with different subjects, the "untested"
// four stages write over three populations, a _total with no numerator beside
// it, and a _derivation whose value discloses nothing.
func TestPIPE164a_TheVocabularyGateCatchesTheDriftTheSweepFound(t *testing.T) {
	for _, test := range []struct {
		name      string
		flat      map[string]any
		violating string
	}{
		{"a bare examined names no subject",
			map[string]any{"examined": 4}, "examined"},
		{"a subject-qualified examined is fine",
			map[string]any{"atoms_examined": 4}, ""},
		{"untested cannot be joined across stages",
			map[string]any{"untested": []any{"Total"}}, "untested"},
		{"a total with no numerator is a count",
			map[string]any{"stages_total": 65}, "stages_total"},
		{"a total beside a numerator is a denominator",
			map[string]any{"stages_total": 65, "stages_recorded": 60}, ""},
		{"a derivation disclosing nothing",
			map[string]any{"secrets_derivation": "derived"}, "secrets_derivation"},
		{"a derivation disclosing an absence",
			map[string]any{"secrets_derivation": "not-derived: nothing scans for them"}, ""},
		{"an established_by near miss",
			map[string]any{"established_via": "a scan"}, "established_via"},
		{"the adopted triple is exempt",
			map[string]any{
				"skip_authority": "mechanically-established-empty-population",
				"population":     "molecules",
				"established_by": "a scan",
			}, ""},
		{"an adopted key breaking a rule keeps its spelling",
			map[string]any{"proven_by": map[string]any{"Total": nil}}, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			violations := CheckVocabulary(test.flat)
			if test.violating == "" {
				if len(violations) != 0 {
					t.Errorf("clean map reported %+v", violations)
				}
				return
			}
			for _, violation := range violations {
				if violation.Key == test.violating {
					return
				}
			}
			t.Errorf("%q was not reported; violations = %+v", test.violating,
				violations)
		})
	}
}

// TestPIPE164a_EveryAdoptedKeyNamesTheReaderThatPinsIt keeps the exemption
// list from becoming a place to hide a key nobody wants to rename.
//
// An adopted key is exempt from the vocabulary rules because a cross-run
// reader matches it against rows nobody can rewrite. That is a strong reason
// and a checkable one: the entry has to name the reader. "It is inconvenient"
// is not a reader.
func TestPIPE164a_EveryAdoptedKeyNamesTheReaderThatPinsIt(t *testing.T) {
	adopted := adoptedKeys()
	if len(adopted) < 20 {
		t.Fatalf("only %d adopted key(s); the inventory has been emptied",
			len(adopted))
	}
	for _, key := range sortedStrings(adopted) {
		if strings.TrimSpace(adopted[key]) == "" {
			t.Errorf("%q is exempt from the vocabulary rules and names no "+
				"reader that pins it", key)
		}
		if AdoptedKeyReader(key) != adopted[key] {
			t.Errorf("AdoptedKeyReader(%q) disagrees with the inventory", key)
		}
	}
	if AdoptedKeyReader("atoms_examined") != "" {
		t.Error("a key the envelope itself produces is listed as adopted, " +
			"which would exempt the envelope from its own rules")
	}
}

// TestPIPE164a_ParsingNeverDropsAnUnknownKey is the totality property stated
// directly, over shapes the corpus does not happen to contain.
func TestPIPE164a_ParsingNeverDropsAnUnknownKey(t *testing.T) {
	for _, flat := range []map[string]any{
		{},
		{"something_nobody_has_written_yet": "a value"},
		{"population": "a population with no authority beside it"},
		{"established_by": "a mechanism with nothing to establish"},
		{"atoms_examined": "not a number at all"},
		{"atoms_examined": 3, "molecules_examined": 4},
		{"claims_measured": []any{"a"}, "claims_unmeasured": []any{"b"}},
		{"nested": map[string]any{"deep": []any{1.0, "two"}}},
	} {
		envelope, _ := ParseStageEvidence(flat)
		if got, want := canonicalJSON(t, envelope.Flatten()),
			canonicalJSON(t, flat); got != want {
			t.Errorf("round trip lost or changed a key.\n before: %s\n  after: %s",
				want, got)
		}
	}
}

// TestPIPE164a_TwoSubjectsKeepBothCounts pins the one place the envelope's
// single Population could silently drop data.
func TestPIPE164a_TwoSubjectsKeepBothCounts(t *testing.T) {
	flat := map[string]any{"atoms_examined": 3, "molecules_examined": 4}
	envelope, _ := ParseStageEvidence(flat)
	if envelope.Population == nil || envelope.Population.Subject != "atoms" {
		t.Fatalf("the first subject in sorted order is not the population: %+v",
			envelope.Population)
	}
	if envelope.Extra["molecules_examined"] != 4 {
		t.Errorf("the second subject's count was dropped rather than kept in "+
			"Extra: %+v", envelope.Extra)
	}
}

// TestPIPE164a_RealRowsSurviveTheReportEncoder pins run_report.go's whole
// contract on stage evidence, which is narrower than the others: it canonical-
// ises the raw string through encoding/json and prints it. Anything that
// round-trips through json.Unmarshal and json.Marshal satisfies it.
func TestPIPE164a_RealRowsSurviveTheReportEncoder(t *testing.T) {
	for _, row := range loadRung6Evidence(t) {
		envelope, _ := ParseStageEvidence(row.Evidence)
		encoded, err := json.Marshal(envelope.Flatten())
		if err != nil {
			t.Errorf("%s/%s: envelope-emitted evidence cannot be marshalled, "+
				"so the run report would print the raw string unchanged: %v",
				row.Stage, row.State, err)
			continue
		}
		var decoded any
		if err := json.Unmarshal(encoded, &decoded); err != nil {
			t.Errorf("%s/%s: envelope-emitted evidence does not decode: %v",
				row.Stage, row.State, err)
		}
	}
}

// TestPIPE164a_TheCorpusStillHoldsTheShapesTheseTestsRelyOn guards against a
// silently narrowed corpus, which would leave every assertion above passing
// and proving nothing.
func TestPIPE164a_TheCorpusStillHoldsTheShapesTheseTestsRelyOn(t *testing.T) {
	rows := loadRung6Evidence(t)
	shapes := map[string]bool{}
	for _, row := range rows {
		for key := range row.Evidence {
			shapes[key] = true
		}
	}
	for _, required := range []string{
		"skip_authority", "population", "established_by",
		"proven_by", "atoms_total", "untested", "examined",
		"semantic_completeness", "decision_points",
	} {
		if !shapes[required] {
			t.Errorf("the corpus no longer contains a row carrying %q, so "+
				"the byte-compatibility claim for it is untested", required)
		}
	}
	states := map[string]bool{}
	for _, row := range rows {
		states[row.State] = true
	}
	for _, required := range []string{"satisfied", "skipped", "failed"} {
		if !states[required] {
			t.Errorf("the corpus holds no %s row", required)
		}
	}
}

// TestPIPE164a_RealRowsShowTheDriftTheWavesWillFix records what the corpus
// says about the vocabulary today, so the waves have a measured starting point
// rather than an estimate.
//
// This asserts the drift is still THERE. When a wave lands and a stage stops
// writing a violating key, this fails and names it, which is the prompt to
// move the count down rather than let the record rot.
func TestPIPE164a_RealRowsShowTheDriftTheWavesWillFix(t *testing.T) {
	offenders := map[string]map[string]bool{}
	for _, row := range loadRung6Evidence(t) {
		for _, violation := range CheckVocabulary(row.Evidence) {
			if offenders[violation.Key] == nil {
				offenders[violation.Key] = map[string]bool{}
			}
			offenders[violation.Key][row.Stage] = true
		}
	}
	for _, expected := range []string{"examined", "untested"} {
		if len(offenders[expected]) == 0 {
			t.Errorf("no real row violates the rule for %q any more; the "+
				"wave that fixed it should remove this expectation", expected)
		}
	}
	for key, stages := range offenders {
		t.Logf("VOCABULARY DRIFT IN REAL ROWS: %-28s %v",
			key, sortedStrings(setToMap(stages)))
	}
}

func canonicalJSON(t *testing.T, value map[string]any) string {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshalling: %v", err)
	}
	// Re-decode and re-encode so an int 2 and a float64 2 compare equal, which
	// is what a durable reader sees after a database round trip.
	var normalized any
	if err := json.Unmarshal(encoded, &normalized); err != nil {
		t.Fatalf("normalizing: %v", err)
	}
	again, err := json.Marshal(normalized)
	if err != nil {
		t.Fatalf("re-marshalling: %v", err)
	}
	return string(again)
}

func sortedStrings(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func setToMap(set map[string]bool) map[string]string {
	out := make(map[string]string, len(set))
	for key := range set {
		out[key] = ""
	}
	return out
}
