package pipeline

import (
	"sort"
	"strings"
)

// PIPE-164a: the typed evidence envelope.
//
// The PIPE-163 campaign documented every stage's interface and, in doing so,
// counted 544 free-form evidence keys with five spellings of "examined", one
// key ("untested") carrying three different populations across four stages,
// and no rule at all separating _count from _total. Every one of those is a
// reader's problem: a consumer joining two stages on a shared key joins two
// different sets and cannot tell.
//
// This file gives those interfaces one shape. It is deliberately a SHAPE and
// not a schema migration: StageEvidence FLATTENS to exactly the JSON keys
// stages write today, so a durable row in a run database from August and a row
// written tomorrow read identically. There is no stored-data migration and no
// dual-read path, which is what makes the waves that follow (PIPE-164b-e) safe
// to land one stage family at a time.
//
// THE RENAME RULE, which is the whole reason this is byte-compatible: a key
// with a cross-run DURABLE READER is ADOPTED as canonical and never renamed.
// The skip triple is read by hardGateUnavailable and the skip audit; proven_by
// is read by reVerificationHeldThisAttempt across attempts; the telemetry keys
// are graded by agent_decision_telemetry; evidence_consistency reconciles
// counts by name. Renaming any of those silently breaks a reader against rows
// nobody can rewrite. Only WRITER-LOCAL drift — a key no cross-run consumer
// reads — is a candidate for renaming, and that happens in the waves, not
// here.

// SkipAuthority is the closed set of authorities under which a stage may
// decline to perform its gate and still be read as honest.
//
// Closed on purpose, and closed HERE rather than in a test's literal list,
// which is where it lived until now. The two members are deliberately
// different in kind: one is decided during the run by scanning the produced
// tree and finding no member of the population, the other before the run by a
// versioned applicability policy. Anything else — a bare runtime "nothing to
// do", however confidently worded — is indistinguishable from a stage that
// silently failed to run, so the evidence bundle fails it closed.
//
// Admitting a third member is a governance decision about what the bundle
// accepts. It is one edit here plus one in each of the two predicates
// (mechanicallyEmptyPopulationSkip, authorizedProfileSkip), and the
// conformance harness reads this set rather than a copy of it, so the three
// cannot drift apart.
type SkipAuthority string

const (
	// SkipAuthorityEmptyPopulation is established during the run, by a scan
	// of the produced tree that found no member of the population. Its
	// serialized form is load-bearing: hardGateUnavailable and the skip audit
	// both match this exact string against rows written months ago.
	SkipAuthorityEmptyPopulation SkipAuthority = "mechanically-established-empty-population"
	// SkipAuthorityDeclaredRunProfile is established before the run, by a
	// versioned applicability policy naming the profile and the reason.
	SkipAuthorityDeclaredRunProfile SkipAuthority = "declared-run-profile"
)

// SkipAuthorities returns the closed set, sorted, for a caller that needs to
// enumerate rather than test one value.
func SkipAuthorities() []SkipAuthority {
	return []SkipAuthority{
		SkipAuthorityDeclaredRunProfile,
		SkipAuthorityEmptyPopulation,
	}
}

// Valid reports whether this authority is one the evidence bundle accepts.
func (authority SkipAuthority) Valid() bool {
	switch authority {
	case SkipAuthorityEmptyPopulation, SkipAuthorityDeclaredRunProfile:
		return true
	default:
		return false
	}
}

// Derivation is the campaign's honesty axis, made structural.
//
// Round 4 found stage 46 reporting secret_count: 0 from a derivation that has
// no secret path at all — a number that was structurally zero for every run
// there had ever been, and read as "we looked and found none". The repair was
// prose in one stage's evidence. This is that repair as a type, so the
// distinction cannot be forgotten by the next stage that needs it:
//
//	derived                    something scanned, and this is what it found
//	not-derived: <why>         nothing derives this; the number is an absence
//	empty-case-only: <why>     the population was empty, so the gate held
//	                           vacuously and measured nothing
//
// A count carrying "derived" is evidence. The same count carrying
// "not-derived" is a placeholder, and a reader who cannot tell the two apart
// will read the second as the first every time.
type Derivation string

// DerivationDerived is the only unqualified value: something actually scanned.
const DerivationDerived Derivation = "derived"

const (
	derivationNotDerivedPrefix    = "not-derived: "
	derivationEmptyCaseOnlyPrefix = "empty-case-only: "
)

// NotDerived builds the honest form of a number nothing computes.
func NotDerived(why string) Derivation {
	return Derivation(derivationNotDerivedPrefix + strings.TrimSpace(why))
}

// EmptyCaseOnly builds the honest form of a gate that held vacuously.
func EmptyCaseOnly(why string) Derivation {
	return Derivation(derivationEmptyCaseOnlyPrefix + strings.TrimSpace(why))
}

// Kind reports which of the three forms this is, or empty when the value is
// not a well-formed derivation.
func (derivation Derivation) Kind() string {
	switch {
	case derivation == DerivationDerived:
		return "derived"
	case strings.HasPrefix(string(derivation), derivationNotDerivedPrefix):
		return "not-derived"
	case strings.HasPrefix(string(derivation), derivationEmptyCaseOnlyPrefix):
		return "empty-case-only"
	default:
		return ""
	}
}

// Why is the reason a qualified derivation carries, empty for "derived".
func (derivation Derivation) Why() string {
	for _, prefix := range []string{
		derivationNotDerivedPrefix, derivationEmptyCaseOnlyPrefix,
	} {
		if strings.HasPrefix(string(derivation), prefix) {
			return strings.TrimSpace(strings.TrimPrefix(string(derivation), prefix))
		}
	}
	return ""
}

// Valid reports whether this is one of the three forms, with a reason where a
// reason is required. A bare "not-derived:" with nothing after it is exactly
// the placeholder this type exists to forbid.
func (derivation Derivation) Valid() bool {
	switch derivation.Kind() {
	case "derived":
		return true
	case "not-derived", "empty-case-only":
		return derivation.Why() != ""
	default:
		return false
	}
}

// StagePopulation is what a stage quantified over, and how it knows.
//
// Subject names the thing counted — "atoms", "molecules", "functions" — and is
// what makes the flattened key self-describing: atoms_examined rather than the
// bare "examined" two stages write today with two different subjects in mind.
type StagePopulation struct {
	Subject       string
	Examined      int
	Derivation    Derivation
	EstablishedBy string
}

// StageSkip is a decline the evidence bundle can accept.
//
// All three fields are required together. The bundle's predicate refuses a
// skip naming an authority with no population and no mechanism, because a
// reader has to be able to re-run the same scan and get the same empty set;
// an authority alone is a claim, not evidence.
type StageSkip struct {
	Authority     SkipAuthority
	Population    string
	EstablishedBy string
}

// StageClaims is the aggregate-green killer: what a verdict measured, and what
// it did not, as data rather than prose.
//
// Stages 18, 21, 55 and 64 each carry a disclaimer today — "semantic
// completeness unmeasured", "obligation generation completeness
// unknown-not-measured", "this aggregate check does not establish branch
// completeness" — in three different key shapes and one free-text detail line.
// A run that satisfied every stage while measuring none of those things reads
// green, and the only thing standing between a reader and that misreading is
// remembering which sentence was in which detail.
//
// Unmeasured is deliberately the field with teeth. An empty Measured list is
// unremarkable; a verdict that names nothing it failed to measure is claiming
// completeness it almost certainly did not establish.
type StageClaims struct {
	Measured   []string
	Unmeasured []string
}

// StageEvidence is the envelope every stage's evidence flattens to and parses
// back from.
//
// Population and Skip may BOTH be present, and legitimately: a stage that
// counted two molecules and then declined because none of them owed anything
// records both the count it took and the authority under which it declined —
// molecule-mutation and resource-lifetime both do exactly this in the rung-6
// ladder database. When both are present they share one established_by, which
// is written from Skip because that is the field the durable readers match.
//
// Extra holds stage-specific keys. It is not an escape hatch: it is
// vocabulary-gated, and the gate is what stops the next 544 keys accumulating
// the way the first 544 did.
type StageEvidence struct {
	Population *StagePopulation
	Skip       *StageSkip
	Claims     *StageClaims
	Extra      map[string]any
}

// Canonical key names. These strings are the byte-compatibility contract; a
// change to any of them breaks a durable reader against rows nobody can
// rewrite.
const (
	KeySkipAuthority    = "skip_authority"
	KeySkipPopulation   = "population"
	KeyEstablishedBy    = "established_by"
	KeyClaimsMeasured   = "claims_measured"
	KeyClaimsUnmeasured = "claims_unmeasured"

	suffixExamined   = "_examined"
	suffixDerivation = "_derivation"
)

// Flatten renders the envelope as the canonical JSON-ready map.
//
// The ordering of the writes below is the precedence rule: Skip owns
// established_by when both it and Population carry one, because Skip's
// spelling is the one hardGateUnavailable matches. Population's own
// established_by is written only when there is no Skip to own it.
//
// A derivation of "derived" writes NO key. That is the honesty axis working:
// the *_derivation key appears exactly when there is a gap to disclose, so its
// presence in a row is a signal rather than boilerplate a reader learns to
// skip past.
func (evidence StageEvidence) Flatten() map[string]any {
	flat := map[string]any{}
	for key, value := range evidence.Extra {
		flat[key] = value
	}
	if population := evidence.Population; population != nil {
		if subject := strings.TrimSpace(population.Subject); subject != "" {
			flat[subject+suffixExamined] = population.Examined
			if population.Derivation != "" &&
				population.Derivation != DerivationDerived {
				flat[subject+suffixDerivation] = string(population.Derivation)
			}
		}
		// Written VERBATIM, trimmed only for the emptiness test, because the
		// Skip writer below does exactly that and the two must agree: which
		// of them runs depends on whether the row also carries a
		// skip_authority, so a divergence rewrote the same mechanism string
		// or preserved it according to a different key entirely.
		if strings.TrimSpace(population.EstablishedBy) != "" {
			flat[KeyEstablishedBy] = population.EstablishedBy
		}
	}
	if skip := evidence.Skip; skip != nil {
		if skip.Authority != "" {
			flat[KeySkipAuthority] = string(skip.Authority)
		}
		if strings.TrimSpace(skip.Population) != "" {
			flat[KeySkipPopulation] = skip.Population
		}
		if strings.TrimSpace(skip.EstablishedBy) != "" {
			flat[KeyEstablishedBy] = skip.EstablishedBy
		}
	}
	if claims := evidence.Claims; claims != nil {
		if len(claims.Measured) > 0 {
			flat[KeyClaimsMeasured] = append([]string(nil), claims.Measured...)
		}
		if len(claims.Unmeasured) > 0 {
			flat[KeyClaimsUnmeasured] = append([]string(nil), claims.Unmeasured...)
		}
	}
	return flat
}

// NewStageSkip builds the skip shape the evidence bundle accepts. It is the
// typed form of the skippedEmptyPopulation helper the coordinator has been
// writing by hand, and it serializes byte-identically to it.
func NewStageSkip(authority SkipAuthority, population, establishedBy string) StageEvidence {
	return StageEvidence{Skip: &StageSkip{
		Authority: authority, Population: population, EstablishedBy: establishedBy,
	}}
}

// NewEmptyPopulationSkip is the common case: a population this run scanned and
// found empty.
func NewEmptyPopulationSkip(population, establishedBy string) StageEvidence {
	return NewStageSkip(SkipAuthorityEmptyPopulation, population, establishedBy)
}

// VocabularyViolation is one key that does not obey the naming rules, reported
// as data rather than raised as an error.
//
// Data, because this package cannot fix it: the key is written by a stage, the
// stage is migrated in one of the waves, and until its wave lands the
// violation is a fact about the tree rather than a reason to fail a run. The
// conformance harness is what holds the backlog from growing.
type VocabularyViolation struct {
	Key    string
	Rule   string
	Detail string
}

// adoptedKeys are the keys with a cross-run durable reader. They are canonical
// BY ADOPTION — several of them break the naming rules, and they keep their
// spellings anyway, because a reader matching them against rows written months
// ago cannot be fixed by renaming the writer.
//
// Each entry names the reader that pins it. Removing one requires proving that
// reader is gone, not that the name is ugly.
func adoptedKeys() map[string]string {
	return map[string]string{
		// hardGateUnavailable (agent_stage_delivery.go) and the skip audit
		// (skip_audit.go), matched by exact JSON tag against durable rows.
		KeySkipAuthority:               "hardGateUnavailable, skip audit",
		KeySkipPopulation:              "hardGateUnavailable, skip audit",
		KeyEstablishedBy:               "hardGateUnavailable, skip audit",
		"profile":                      "authorizedProfileSkip",
		"reason":                       "authorizedProfileSkip",
		"applicability_policy_version": "authorizedProfileSkip",
		// reVerificationHeldThisAttempt (agent_stage_recall.go) reads this
		// map across attempts to decide atom admission.
		"proven_by": "reVerificationHeldThisAttempt",
		// evidence_consistency.go reconciles these by name across stages.
		"decision_points":         "evidence_consistency",
		"branching_functions":     "evidence_consistency",
		"branches":                "evidence_consistency",
		"control_flow_detail":     "evidence_consistency",
		"changed_coverable_lines": "evidence_consistency",
		"changed_covered_lines":   "evidence_consistency",
		"uncovered_changed_lines": "evidence_consistency",
		"contradictions":          "evidence_consistency",
		"checked":                 "evidence_consistency",
		// agent_decision_telemetry grades evidence strength on these.
		"semantic_completeness":              "agent_decision_telemetry",
		"task_intent_consistency":            "agent_decision_telemetry",
		"obligation_generation_completeness": "agent_decision_telemetry",
		"mutations_unrun":                    "agent_decision_telemetry",
		"mutations_viable":                   "agent_decision_telemetry",
		"operator_counts":                    "agent_decision_telemetry",
		"score_percent":                      "agent_decision_telemetry",
		"whole_plan_lower_bound_percent":     "agent_decision_telemetry",
		"survivors":                          "agent_decision_telemetry",
		"declared_count":                     "agent_decision_telemetry",
		"undeclared_count":                   "agent_decision_telemetry",
		"hotspot_count":                      "agent_decision_telemetry",
		"structured_fact_count":              "agent_decision_telemetry",
		"commands_probed":                    "agent_decision_telemetry",
		"discharged":                         "agent_decision_telemetry",
		"raised":                             "agent_decision_telemetry",
		"left_open":                          "agent_decision_telemetry",
		"discharged_by":                      "agent_decision_telemetry",
		"growth_measured":                    "agent_decision_telemetry",
		"measurement_count":                  "agent_decision_telemetry",
		"example_count":                      "agent_decision_telemetry",
		"acceptance_examples":                "agent_decision_telemetry",
		"planning_rung":                      "agent_decision_telemetry",
		"network_policy":                     "agent_decision_telemetry",
		"telemetry_policy":                   "agent_decision_telemetry",
		"evidence_breadth":                   "agent_decision_telemetry",
	}
}

// AdoptedKeyReader names the durable reader that pins a key's spelling, or
// empty when the key is not adopted.
func AdoptedKeyReader(key string) string { return adoptedKeys()[key] }

// CheckVocabulary reports every key in a flattened evidence map that breaks
// the naming rules the PIPE-163 vocabulary sweep produced.
//
// The rules, and what each one is for:
//
//	<subject>_examined  A bare "examined" is written by two stages today with
//	                    two different subjects in mind, so a reader joining
//	                    them joins nothing. The subject is not decoration.
//	_total              Only as a denominator, which means only beside a
//	                    numeric key that is not itself a total. "stages_total"
//	                    beside satisfied/failed/advisory is a denominator;
//	                    "stages_total" alone is a count wearing the wrong
//	                    suffix.
//	_derivation         Only to disclose the ABSENCE of a deriver. A key whose
//	                    value is plain "derived" is boilerplate, and
//	                    boilerplate is what teaches a reader to skip the field
//	                    that matters.
//	established_by      The one spelling. *_via, *_from and friends are near
//	                    misses that read as authoritative and satisfy nothing.
//	collision names     "untested" is written by four stages over three
//	                    different populations. Names that cannot be joined
//	                    must not look joinable.
//
// Adopted keys are exempt, by name, with their reader recorded.
func CheckVocabulary(flat map[string]any) []VocabularyViolation {
	adopted := adoptedKeys()
	var violations []VocabularyViolation
	for _, key := range sortedKeys(flat) {
		if _, isAdopted := adopted[key]; isAdopted {
			continue
		}
		switch {
		case key == "examined" || (strings.HasSuffix(key, suffixExamined) &&
			strings.TrimSpace(strings.TrimSuffix(key, suffixExamined)) == ""):
			violations = append(violations, VocabularyViolation{
				Key: key, Rule: "<subject>_examined",
				Detail: "a bare examined names no subject, and two stages " +
					"write it today meaning different populations",
			})
		case collisionKeys()[key] != "":
			violations = append(violations, VocabularyViolation{
				Key: key, Rule: "no un-joinable collision names",
				Detail: collisionKeys()[key],
			})
		case strings.HasSuffix(key, "_total") && !hasNumerator(flat, key):
			violations = append(violations, VocabularyViolation{
				Key: key, Rule: "_total only as a denominator",
				Detail: "no numeric key beside it to be the numerator; this " +
					"is a count, and _count is the suffix for a count",
			})
		case strings.HasSuffix(key, suffixDerivation):
			if text, isText := flat[key].(string); isText &&
				Derivation(text).Kind() == "derived" {
				violations = append(violations, VocabularyViolation{
					Key: key, Rule: "_derivation discloses an absence",
					Detail: "the value is plain \"derived\", so the key " +
						"discloses nothing and trains readers to skip it",
				})
			}
		case skipTripleNearMiss(key) != "":
			violations = append(violations, VocabularyViolation{
				Key: key, Rule: skipTripleNearMiss(key) + " is the one spelling",
				Detail: "a near miss reads as authoritative and is matched " +
					"by nothing",
			})
		}
	}
	return violations
}

// collisionKeys are names that look joinable across stages and are not. The
// value is what the key should become, which is the wave tickets' input.
func collisionKeys() map[string]string {
	return map[string]string{
		"untested": "written by four stages over three populations " +
			"(boundary atoms, boundary compositions, branching functions); " +
			"split into untested_atoms / undischarged_compositions / " +
			"unreached_branching_functions",
		"satisfied": "written as both a stage count and a per-obligation " +
			"list; name the subject",
		"failures": "written as both a count and a list; name the subject",
	}
}

// skipTripleNearMiss names the canonical key a near-miss spelling is reaching
// for, or empty when the key is not one.
//
// The list is pipe163l's, verbatim, and that is the point: the repository had
// TWO gates on the skip triple's spelling and they were not the same gate.
// pipe163l's source regex refused ten spellings; this runtime check refused
// six of them, so skipAuthority, empty_population, population_name and
// populations passed here and failed there. Two gates on one rule that
// disagree are worse than one gate, because whichever a reader consulted told
// them they were fine.
//
// Every entry is matched case-insensitively for the same reason the canonical
// keys are matched exactly: the durable readers unmarshal one spelling, so a
// re-cased near miss is still matched by nothing.
func skipTripleNearMiss(key string) string {
	for canonical, misses := range map[string][]string{
		KeySkipAuthority: {
			"skipauthority", "skip_reason", "skip_basis", "skip_authorization",
		},
		KeySkipPopulation: {
			"empty_population", "population_name", "populations",
		},
		KeyEstablishedBy: {
			"established_via", "established_from", "establishedby",
		},
	} {
		for _, miss := range misses {
			if strings.EqualFold(key, miss) {
				return canonical
			}
		}
	}
	return ""
}

// hasNumerator reports whether some other numeric key sits beside a _total, so
// the total is a denominator rather than a count.
func hasNumerator(flat map[string]any, total string) bool {
	for key, value := range flat {
		if key == total || strings.HasSuffix(key, "_total") {
			continue
		}
		if isNumber(value) {
			return true
		}
	}
	return false
}

func isNumber(value any) bool {
	switch value.(type) {
	case int, int8, int16, int32, int64, float32, float64:
		return true
	default:
		return false
	}
}

// ParseStageEvidence classifies a flattened evidence map back into the
// envelope, and reports vocabulary violations as data.
//
// TOTAL, by construction: it never returns an error and never drops a key.
// Every key it does not recognize lands in Extra verbatim, so
// Flatten(ParseStageEvidence(m)) reproduces m. That is not a nicety — the
// point of this parser is to read rows written before the envelope existed,
// and a parser that rejected an unfamiliar key would be a parser that could
// only read rows it wrote itself.
func ParseStageEvidence(flat map[string]any) (StageEvidence, []VocabularyViolation) {
	evidence := StageEvidence{Extra: map[string]any{}}
	consumed := map[string]bool{}

	authority, hasAuthority := stringValue(flat, KeySkipAuthority)
	if hasAuthority {
		skip := &StageSkip{Authority: SkipAuthority(authority)}
		consumed[KeySkipAuthority] = true
		if population, present := nonBlankStringValue(flat, KeySkipPopulation); present {
			skip.Population = population
			consumed[KeySkipPopulation] = true
		}
		if established, present := nonBlankStringValue(flat, KeyEstablishedBy); present {
			skip.EstablishedBy = established
			consumed[KeyEstablishedBy] = true
		}
		evidence.Skip = skip
	}

	// The first subject in sorted order becomes the envelope's population; a
	// map naming two subjects keeps the rest in Extra rather than losing one.
	for _, key := range sortedKeys(flat) {
		if !strings.HasSuffix(key, suffixExamined) {
			continue
		}
		// The subject has to be exactly what Flatten will write back. A blank
		// subject flattens to no key at all, and a padded one flattens to the
		// canonical spelling -- which can collide with a real row already
		// carrying it. Adopting either would let this parser rewrite a durable
		// row it cannot reproduce, so neither is adopted: the key falls
		// through to Extra verbatim and CheckVocabulary reports it.
		subject := strings.TrimSuffix(key, suffixExamined)
		if subject == "" || strings.TrimSpace(subject) != subject {
			continue
		}
		count, isCount := intValue(flat[key])
		if !isCount {
			continue
		}
		population := &StagePopulation{Subject: subject, Examined: count}
		consumed[key] = true
		if derivation, present := stringValue(flat, subject+suffixDerivation); present {
			population.Derivation = Derivation(derivation)
			// A plain "derived" is deliberately NOT claimed. Flatten writes no
			// key for it, so that the key's presence in a row always means
			// there is a gap; claiming it here would therefore delete it from
			// every durable row that carries one. Unclaimed, it survives in
			// Extra verbatim and CheckVocabulary still reports it as drift.
			if population.Derivation != DerivationDerived {
				consumed[subject+suffixDerivation] = true
			}
		}
		if established, present := nonBlankStringValue(flat, KeyEstablishedBy); present {
			population.EstablishedBy = established
			// Only claimed here when no Skip already owns it, so Flatten
			// writes the key exactly once from exactly one owner.
			if evidence.Skip == nil {
				consumed[KeyEstablishedBy] = true
			}
		}
		evidence.Population = population
		break
	}

	claims := &StageClaims{}
	if measured, present := stringSliceValue(flat, KeyClaimsMeasured); present {
		claims.Measured = measured
		consumed[KeyClaimsMeasured] = true
	}
	if unmeasured, present := stringSliceValue(flat, KeyClaimsUnmeasured); present {
		claims.Unmeasured = unmeasured
		consumed[KeyClaimsUnmeasured] = true
	}
	if len(claims.Measured) > 0 || len(claims.Unmeasured) > 0 {
		evidence.Claims = claims
	}

	for key, value := range flat {
		if !consumed[key] {
			evidence.Extra[key] = value
		}
	}
	if len(evidence.Extra) == 0 {
		evidence.Extra = nil
	}
	return evidence, CheckVocabulary(flat)
}

// Valid reports the structural problems in an envelope, as data.
//
// Not "is this well-formed" but "what is wrong with it", because a caller
// building evidence wants every problem at once rather than the first.
func (evidence StageEvidence) Valid() []string {
	var problems []string
	if skip := evidence.Skip; skip != nil {
		if !skip.Authority.Valid() {
			problems = append(problems, "skip authority "+
				string(skip.Authority)+" is not one the evidence bundle accepts")
		}
		if strings.TrimSpace(skip.Population) == "" {
			problems = append(problems, "a skip naming no population cannot "+
				"be re-checked by a reader")
		}
		if strings.TrimSpace(skip.EstablishedBy) == "" {
			problems = append(problems, "a skip naming no mechanism cannot "+
				"be re-checked by a reader")
		}
	}
	if population := evidence.Population; population != nil {
		if strings.TrimSpace(population.Subject) == "" {
			problems = append(problems, "a population with no subject "+
				"flattens to a bare examined, which names nothing")
		}
		if population.Derivation != "" && !population.Derivation.Valid() {
			problems = append(problems, "derivation "+
				string(population.Derivation)+" is not derived, "+
				"not-derived: <why>, or empty-case-only: <why>")
		}
		if evidence.Skip != nil &&
			strings.TrimSpace(population.EstablishedBy) != "" &&
			strings.TrimSpace(evidence.Skip.EstablishedBy) != "" &&
			population.EstablishedBy != evidence.Skip.EstablishedBy {
			problems = append(problems, "the population and the skip name "+
				"different mechanisms, and only one can be written")
		}
	}
	return problems
}

func stringValue(flat map[string]any, key string) (string, bool) {
	text, isText := flat[key].(string)
	return text, isText && text != ""
}

// nonBlankStringValue is stringValue for the keys Flatten guards with
// TrimSpace: established_by, and the skip's population.
//
// The parser may only CLAIM a value Flatten can write back. Those two keys are
// written only when the value survives trimming, so claiming a blank one --
// established_by: " ", which a stage produces the moment a mechanism string is
// built from an empty template -- deleted the key from the durable row on the
// way out. Left unclaimed it lands in Extra verbatim and the row is unchanged,
// which is also the honest reading: a mechanism nobody can read is not a
// mechanism this envelope should adopt.
//
// Found by FuzzParseStageEvidenceRoundTrip; seed
// testdata/fuzz/FuzzParseStageEvidenceRoundTrip/8803163b8280ca12.
func nonBlankStringValue(flat map[string]any, key string) (string, bool) {
	text, isText := flat[key].(string)
	return text, isText && strings.TrimSpace(text) != ""
}

func intValue(value any) (int, bool) {
	switch number := value.(type) {
	case int:
		return number, true
	case int64:
		return int(number), true
	case float64:
		if number == float64(int(number)) {
			return int(number), true
		}
	}
	return 0, false
}

func stringSliceValue(flat map[string]any, key string) ([]string, bool) {
	switch values := flat[key].(type) {
	case []string:
		return append([]string(nil), values...), len(values) > 0
	case []any:
		texts := make([]string, 0, len(values))
		for _, value := range values {
			text, isText := value.(string)
			if !isText {
				return nil, false
			}
			texts = append(texts, text)
		}
		return texts, len(texts) > 0
	}
	return nil, false
}

func sortedKeys(flat map[string]any) []string {
	keys := make([]string, 0, len(flat))
	for key := range flat {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
