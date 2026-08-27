package pipeline

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// PIPE-171-V1. The two vocabulary gates, pushed at the names most likely to
// get past them, plus the question the closed-set assertion does not answer:
// what does the person who widens the set actually have to change?

// TestPIPE171V1_TheSkipTripleNearMissTableMatchesPIPE163l.
//
// The repository holds TWO gates on the skip triple's spelling and they were
// not the same gate. pipe163l's source regex refuses ten near misses; the
// envelope's runtime check refused six of them. The four it let through --
// skipAuthority, empty_population, population_name, populations -- are the
// worst possible kind of gap, because they are exactly the spellings that read
// as authoritative to a human and are matched by neither predicate: a stage
// writing one skips, and its hard gate fails closed naming the gate rather
// than the typo.
//
// Two gates on one rule that disagree are worse than one gate, because
// whichever a reader consulted told them they were fine.
func TestPIPE171V1_TheSkipTripleNearMissTableMatchesPIPE163l(t *testing.T) {
	// Verbatim from pipe163l_evidence_vocabulary_test.go's nearMisses regex,
	// which is the repository's other statement of this rule.
	for _, nearMiss := range []string{
		"skip_reason", "skip_authorization", "skipAuthority", "skip_basis",
		"established_via", "established_from", "establishedBy",
		"empty_population", "population_name", "populations",
	} {
		violations := CheckVocabulary(map[string]any{nearMiss: "a scan"})
		reported := false
		for _, violation := range violations {
			if violation.Key == nearMiss {
				reported = true
			}
		}
		if !reported {
			t.Errorf("%q is a near miss pipe163l refuses and this gate "+
				"accepts. A stage writing it produces a skip that reads as "+
				"authoritative, is matched by neither "+
				"mechanicallyEmptyPopulationSkip nor authorizedProfileSkip, "+
				"and fails its hard gate closed", nearMiss)
		}
	}

	// Casing is not a defence: a near miss in any casing is the same near
	// miss, because the durable readers match one exact spelling.
	for _, cased := range []string{
		"SKIP_REASON", "Established_Via", "skipauthority", "Populations",
	} {
		if len(CheckVocabulary(map[string]any{cased: "x"})) == 0 {
			t.Errorf("%q is accepted; a near miss re-cased is still matched "+
				"by nothing", cased)
		}
	}

	// And the canonical three stay exempt, or the gate has eaten its own
	// vocabulary.
	canonical := map[string]any{
		KeySkipAuthority:  string(SkipAuthorityEmptyPopulation),
		KeySkipPopulation: "molecules among the produced functions",
		KeyEstablishedBy:  "atom/molecule classification",
	}
	if violations := CheckVocabulary(canonical); len(violations) != 0 {
		t.Errorf("the canonical triple is reported as drift: %+v", violations)
	}
}

// TestPIPE171V1_TheAttributeGateRejectsAdversarialNames.
//
// CheckAttributeVocabulary is thirteen names old and its whole argument is
// that gating now is free. That argument only holds if the gate actually
// catches what it claims to: OpenTelemetry's lowercase dotted snake_case, in
// the codeflux namespace, one name per fact.
func TestPIPE171V1_TheAttributeGateRejectsAdversarialNames(t *testing.T) {
	for _, refused := range []struct {
		name string
		why  string
	}{
		{"codeflux.Stage.name", "uppercase in a segment after the first dot"},
		{"codeflux.stage.Name", "uppercase in the last segment"},
		{"CODEFLUX.stage.name", "the namespace itself upper-cased"},
		{"Codeflux.stage.name", "the namespace title-cased"},
		{"codeflux.stage-name", "a dash where the convention says underscore"},
		{"codeflux.stage.duration-ms", "a dash in the last segment"},
		{"codeflux..name", "an empty segment between two dots"},
		{"codeflux.", "a trailing dot, so the last segment is empty"},
		{"codeflux.stage.name.", "a trailing dot after a real path"},
		{".codeflux.stage", "a leading dot, so the namespace is empty"},
		{"codeflux", "no namespace separator at all"},
		{"run_id", "unnamespaced, which collides with semconv"},
		{"otel.stage.name", "somebody else's namespace"},
		{"codeflux.stage._name", "a leading underscore in a segment"},
		{"codeflux.stage.name_", "a trailing underscore in a segment"},
		{"codeflux.stage.na__me", "a doubled underscore"},
		{"codeflux.stage._", "a segment that is only an underscore"},
		{"codeflux.stage.name ", "a trailing space, invisible in a grep"},
		{"codeflux. stage.name", "a leading space inside a segment"},
		{"codeflux.stage.näme", "a non-ASCII letter"},
		{"codeflux.stage.name\t", "a tab"},
		{"", "the empty name"},
	} {
		if violations := CheckAttributeVocabulary([]string{refused.name}); len(violations) == 0 {
			t.Errorf("%q is accepted (%s)", refused.name, refused.why)
		}
	}

	for _, accepted := range []string{
		"codeflux.run_id",
		"codeflux.stage.duration_ms",
		"codeflux.claims.unmeasured_count",
		"codeflux.a.b.c.d.e",
		"codeflux.stage2.number3",
	} {
		if violations := CheckAttributeVocabulary([]string{accepted}); len(violations) != 0 {
			t.Errorf("%q is refused: %+v", accepted, violations)
		}
	}

	// A duplicate is reported once per repeat, and the report names the rule
	// a reader can act on.
	duplicated := CheckAttributeVocabulary([]string{
		AttrRunID, AttrRunID, AttrRunID,
	})
	if len(duplicated) != 2 {
		t.Errorf("three declarations of one name reported %d violation(s), "+
			"want 2", len(duplicated))
	}
	for _, violation := range duplicated {
		if violation.Rule != "one name per fact" {
			t.Errorf("a duplicate reported rule %q", violation.Rule)
		}
	}

	// Observations rather than assertions: the rule as written has no length
	// ceiling and no rule against a segment starting with a digit. Both are
	// deliberate-looking gaps rather than defects, recorded so the next reader
	// does not have to rediscover them.
	for _, unruled := range []string{
		"codeflux." + strings.Repeat("a", 200),
		"codeflux.2stage.number",
	} {
		if len(CheckAttributeVocabulary([]string{unruled})) == 0 {
			t.Logf("OBSERVATION: %q passes the attribute gate. The rule "+
				"declares no segment-length ceiling and no leading-digit "+
				"rule, so neither is a defect today -- but an exporter with "+
				"an attribute-name limit would refuse the first, and the "+
				"second is not a snake_case word by OpenTelemetry's reading.",
				unruled)
		}
	}
}

// TestPIPE171V1_TheDeclaredAttributeSetHoldsEveryAttributeConstant.
//
// StageLogAttributeNames calls itself "the closed set". A closed set that is
// maintained by hand beside the constants it enumerates is closed only until
// somebody adds a constant, and the failure is silent in the direction that
// matters: the new attribute is emitted by Attrs, greppable in the log, and
// absent from the set every consumer enumerates.
//
// Checked by parsing this package's own source rather than by counting,
// because a count that has to be updated by hand is the same defect one layer
// up.
func TestPIPE171V1_TheDeclaredAttributeSetHoldsEveryAttributeConstant(t *testing.T) {
	fileSet := token.NewFileSet()
	tree, err := parser.ParseFile(fileSet, "stage_log.go", nil,
		parser.SkipObjectResolution)
	if err != nil {
		t.Fatalf("parsing stage_log.go: %v", err)
	}

	declared := map[string]string{}
	ast.Inspect(tree, func(node ast.Node) bool {
		declaration, isGenDecl := node.(*ast.GenDecl)
		if !isGenDecl || declaration.Tok != token.CONST {
			return true
		}
		for _, spec := range declaration.Specs {
			valueSpec, isValueSpec := spec.(*ast.ValueSpec)
			if !isValueSpec {
				continue
			}
			for index, identifier := range valueSpec.Names {
				if index >= len(valueSpec.Values) ||
					!strings.HasPrefix(identifier.Name, "Attr") {
					continue
				}
				literal, isLiteral := valueSpec.Values[index].(*ast.BasicLit)
				if !isLiteral || literal.Kind != token.STRING {
					continue
				}
				value, unquoteErr := strconv.Unquote(literal.Value)
				if unquoteErr == nil {
					declared[identifier.Name] = value
				}
			}
		}
		return true
	})
	if len(declared) < 10 {
		t.Fatalf("only %d Attr constant(s) found; the scan has stopped "+
			"seeing stage_log.go", len(declared))
	}

	enumerated := map[string]bool{}
	for _, name := range StageLogAttributeNames() {
		enumerated[name] = true
	}
	for identifier, value := range declared {
		if !enumerated[value] {
			t.Errorf("%s = %q is declared and not enumerated by "+
				"StageLogAttributeNames, so every consumer that enumerates "+
				"the schema is missing an attribute Attrs already emits",
				identifier, value)
		}
	}
	if len(enumerated) != len(declared) {
		t.Errorf("the set enumerates %d name(s) and the package declares %d "+
			"constant(s)", len(enumerated), len(declared))
	}
	if !sort.StringsAreSorted(StageLogAttributeNames()) {
		t.Error("StageLogAttributeNames claims to be sorted and is not")
	}
	if violations := CheckAttributeVocabulary(StageLogAttributeNames()); len(violations) != 0 {
		t.Errorf("the schema fails its own gate: %+v", violations)
	}
}

// TestPIPE171V1_WideningTheAuthoritySetNamesEveryPlaceThatMustChange.
//
// This is the question the pinned closed-set test does not answer. It fails
// when the count changes and says "widening it is a decision about what the
// evidence bundle accepts, not a spelling" -- true, and it leaves the person
// holding the decision with no list.
//
// The list is not obvious, and the type's own doc comment is optimistic about
// it: it says the conformance harness "reads this set rather than a copy of
// it, so the three cannot drift apart". The harness does. The two PREDICATES
// do not -- mechanicallyEmptyPopulationSkip and authorizedProfileSkip each
// compare against a string LITERAL, not against the exported constant, even
// though both files already import this package. So a third authority added
// here is Valid() to the envelope, accepted by the conformance harness's
// list, and refused by both predicates: every stage using it skips and fails
// its hard gate closed, naming the gate rather than the authority.
//
// So this test scans the predicates. Adding an authority now fails HERE, with
// the file, the two functions, and the reason.
func TestPIPE171V1_WideningTheAuthoritySetNamesEveryPlaceThatMustChange(t *testing.T) {
	const predicateFile = "internal/coordinator/agent_stage_delivery.go"

	root := repositoryRootForRetryScan(t)
	source, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(predicateFile)))
	if err != nil {
		t.Fatalf("reading %s: %v", predicateFile, err)
	}
	text := string(source)

	for _, predicate := range []string{
		"func mechanicallyEmptyPopulationSkip(",
		"func authorizedProfileSkip(",
	} {
		if !strings.Contains(text, predicate) {
			t.Fatalf("%s no longer declares %s; the bundle's acceptance "+
				"path has moved and this check is pointed at the wrong file",
				predicateFile, predicate)
		}
	}

	for _, authority := range SkipAuthorities() {
		if strings.Contains(text, strconv.Quote(string(authority))) {
			continue
		}
		t.Errorf("the closed set admits %q and %s matches it nowhere.\n"+
			"Widening SkipAuthorities requires FOUR edits, and this names "+
			"them because the count assertion does not:\n"+
			"  1. the const block in internal/pipeline/evidence.go\n"+
			"  2. SkipAuthorities()\n"+
			"  3. SkipAuthority.Valid()\n"+
			"  4. a predicate in %s that accepts it -- either a new one or a "+
			"widened mechanicallyEmptyPopulationSkip / authorizedProfileSkip, "+
			"each of which needs the shape of evidence the authority "+
			"promises, not just its name.\n"+
			"Without the fourth, every stage using this authority skips and "+
			"fails its hard gate closed, and the failure names the gate "+
			"rather than the authority.", authority, predicateFile,
			predicateFile)
	}

	// The literals in those predicates are the reason this scan is needed at
	// all; recorded so the finding is not mistaken for a passing check.
	if strings.Contains(text, "pipeline.SkipAuthorityEmptyPopulation") &&
		strings.Contains(text, "pipeline.SkipAuthorityDeclaredRunProfile") {
		t.Log("OBSERVATION: the predicates now reference the exported " +
			"constants, so this source scan is belt-and-braces rather than " +
			"the only tie between them.")
		return
	}
	t.Logf("REPORTED-ONLY, outside this lane's files: %s compares against "+
		"string literals rather than pipeline.SkipAuthorityEmptyPopulation "+
		"and pipeline.SkipAuthorityDeclaredRunProfile, though it already "+
		"imports the package. Substituting the constants would make the "+
		"compiler enforce what this test has to scan for. That is a "+
		"coordinator-lane edit, not a pipeline one.", predicateFile)
}
