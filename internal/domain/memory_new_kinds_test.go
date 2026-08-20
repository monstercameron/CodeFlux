package domain

import (
	"strings"
	"testing"
)

// MEM-051. The three content kinds the funnel could classify and nothing could
// store, plus the exhaustiveness spine that stops the next kind arriving half
// wired.

// TestAllMemoryArtifactKinds_IsTheOnlyListAndEveryEntryIsValid.
//
// The list is what every other site walks, so if it and IsValid could disagree
// there would be a kind that enumerates and does not validate, or the reverse.
func TestAllMemoryArtifactKinds_IsTheOnlyListAndEveryEntryIsValid(t *testing.T) {
	kinds := AllMemoryArtifactKinds()
	if len(kinds) != 11 {
		t.Fatalf("declared %d kinds, want the eleven the schema admits", len(kinds))
	}
	seen := map[MemoryArtifactKind]bool{}
	for _, kind := range kinds {
		if seen[kind] {
			t.Fatalf("%q is listed twice", kind)
		}
		seen[kind] = true
		if !kind.IsValid() {
			t.Fatalf("%q is enumerated and does not validate", kind)
		}
	}
	if MemoryArtifactKind("invented").IsValid() {
		t.Fatal("an undeclared kind validates")
	}
}

// TestEveryKindHasAFactIdentity is the exhaustiveness check that matters most,
// because the failure it catches is silent.
//
// NormalizedMemoryFactIdentity has a default arm that returns an error, so a
// kind missing from it compiles, stores, and then can never be deduplicated --
// every extraction of the same fact mints a new artifact. A kind that reaches
// this switch and falls through is the bug this test exists to make loud.
func TestEveryKindHasAFactIdentity(t *testing.T) {
	for kind, content := range oneContentOfEveryKind(t) {
		identity, err := NormalizedMemoryFactIdentity(content)
		if err != nil {
			t.Errorf("%s: %v", kind, err)
			continue
		}
		if identity == "" {
			t.Errorf("%s: empty identity", kind)
		}
	}
}

// TestMechanicalRuleCannotDeclareItsWayIntoEnforceMode.
//
// The counters ARE the promotion bar. A rule that could be flipped to enforce
// by setting a field would be one that fails other people's work on somebody's
// opinion, and the replay evidence would be decoration.
func TestMechanicalRuleCannotDeclareItsWayIntoEnforceMode(t *testing.T) {
	base := validMechanicalRule(t)
	base.Mode = MechanicalRuleModeEnforce
	base.ReplayAcceptedRevisions = 0
	base.FalsePositiveCount = 0
	if err := base.Validate(); err == nil {
		t.Fatal("a rule with no replays at all reached enforce mode")
	}

	// An unmeasured rate is not a clean one: two clean replays is a measurement
	// of nothing, and reading it as zero false positives would let a rule
	// enforce on luck.
	base.ReplayAcceptedRevisions = 2
	if err := base.Validate(); err == nil {
		t.Fatal("a rule replayed twice reached enforce mode")
	}
	if base.MayEnforce() {
		t.Fatal("MayEnforce agreed with a two-replay sample")
	}

	// At the bar: 5 % of 20 is one false positive, which is admitted; two is
	// 10 % and is not.
	base.ReplayAcceptedRevisions = MinimumMechanicalRuleReplays
	base.FalsePositiveCount = 1
	if err := base.Validate(); err != nil {
		t.Fatalf("a rule at the 5%% bar was refused: %v", err)
	}
	base.FalsePositiveCount = 2
	if err := base.Validate(); err == nil {
		t.Fatal("a rule at 10%% false positives reached enforce mode")
	}

	// Warn mode never needs the evidence -- that is the whole point of warn.
	base.Mode = MechanicalRuleModeWarn
	base.ReplayAcceptedRevisions = 0
	base.FalsePositiveCount = 0
	if err := base.Validate(); err != nil {
		t.Fatalf("a fresh rule could not start in warn mode: %v", err)
	}
}

// TestMechanicalRuleCountersMustBeCoherent: more false positives than replays
// is not a strict rule, it is a corrupt count, and admitting it would make the
// rate meaningless in the direction that flatters the rule.
func TestMechanicalRuleCountersMustBeCoherent(t *testing.T) {
	rule := validMechanicalRule(t)
	rule.ReplayAcceptedRevisions = 3
	rule.FalsePositiveCount = 4
	if err := rule.Validate(); err == nil {
		t.Fatal("a rule counted more false positives than replays")
	}
}

// TestRoutingEvidenceMustNameItsProjectionVersion.
//
// MEM-023 refuses cross-version reads, and it can only do that if the version
// is recorded. Evidence without one is a key that cannot be compared with
// anything, and its identity would silently merge two partitions of the task
// space.
func TestRoutingEvidenceMustNameItsProjectionVersion(t *testing.T) {
	evidence := validRoutingEvidence(t)
	evidence.ProjectionVersion = ""
	if err := evidence.Validate(); err == nil {
		t.Fatal("routing evidence with no projection version validated")
	}

	first := validRoutingEvidence(t)
	second := validRoutingEvidence(t)
	second.ProjectionVersion = "v2"
	firstContent, err := NewRoutingEvidenceMemoryContent(first)
	if err != nil {
		t.Fatal(err)
	}
	secondContent, err := NewRoutingEvidenceMemoryContent(second)
	if err != nil {
		t.Fatal(err)
	}
	firstID, err := NormalizedMemoryFactIdentity(firstContent)
	if err != nil {
		t.Fatal(err)
	}
	secondID, err := NormalizedMemoryFactIdentity(secondContent)
	if err != nil {
		t.Fatal(err)
	}
	if firstID == secondID {
		t.Fatal("the same routing key under two projection versions shares one identity")
	}
}

// TestAdvisoryPatternMustNameWhereItCameFrom.
//
// A pattern is the one kind that reaches an agent without ever being asked for,
// through a send-back. Its origin hypothesis and its promotion route are what
// make that traceable, and a pattern with neither is advice with no provenance.
func TestAdvisoryPatternMustNameWhereItCameFrom(t *testing.T) {
	pattern := validAdvisoryPattern(t)
	pattern.OriginHypothesis = MemoryArtifactID{}
	if err := pattern.Validate(); err == nil {
		t.Fatal("a pattern with no origin hypothesis validated")
	}

	pattern = validAdvisoryPattern(t)
	pattern.PromotedVia = AdvisoryPatternPromotedByExperiment
	pattern.CleanExposedPairs = 0
	if err := pattern.Validate(); err == nil {
		t.Fatal("an experiment-promoted pattern recorded no arms")
	}
	pattern.CleanExposedPairs = 3
	if err := pattern.Validate(); err != nil {
		t.Fatalf("an experiment-promoted pattern with arms was refused: %v", err)
	}

	// Corroboration has no arms by construction, so requiring them there would
	// make route ③ unusable.
	pattern = validAdvisoryPattern(t)
	pattern.PromotedVia = AdvisoryPatternPromotedByCorroboration
	pattern.CleanExposedPairs = 0
	if err := pattern.Validate(); err != nil {
		t.Fatalf("a corroborated pattern was made to invent arms: %v", err)
	}
}

// TestAdvisoryPatternIdentityIsPerGate: the same advice about two gates is two
// patterns, because each one only ever reaches an agent through its own gate's
// send-back, and merging them would silence one of the two.
func TestAdvisoryPatternIdentityIsPerGate(t *testing.T) {
	first := validAdvisoryPattern(t)
	second := validAdvisoryPattern(t)
	second.IndexedGate = "adversarial"
	firstContent, err := NewAdvisoryPatternMemoryContent(first)
	if err != nil {
		t.Fatal(err)
	}
	secondContent, err := NewAdvisoryPatternMemoryContent(second)
	if err != nil {
		t.Fatal(err)
	}
	firstID, _ := NormalizedMemoryFactIdentity(firstContent)
	secondID, _ := NormalizedMemoryFactIdentity(secondContent)
	if firstID == secondID {
		t.Fatal("one statement indexed against two gates shares one identity")
	}
}

// TestMemoryArtifactContentUnionStaysClosed: exactly one payload, and the kind
// must be the one that is populated. A content value carrying two payloads
// would store as one kind and render as another.
func TestMemoryArtifactContentUnionStaysClosed(t *testing.T) {
	rule := validMechanicalRule(t)
	pattern := validAdvisoryPattern(t)
	both := MemoryArtifactContent{
		Kind:           MemoryArtifactKindMechanicalRule,
		MechanicalRule: &rule,
		// A second payload beside it.
		AdvisoryPattern: &pattern,
	}
	if err := both.Validate(); err == nil {
		t.Fatal("a content value with two payloads validated")
	}

	mismatched := MemoryArtifactContent{
		Kind:            MemoryArtifactKindMechanicalRule,
		AdvisoryPattern: &pattern,
	}
	if err := mismatched.Validate(); err == nil {
		t.Fatal("a mechanical-rule kind validated with an advisory-pattern payload")
	}
}

// -----------------------------------------------------------------------
// Fixtures.
// -----------------------------------------------------------------------

func oneContentOfEveryKind(t *testing.T) map[MemoryArtifactKind]MemoryArtifactContent {
	t.Helper()
	repository := testRepositoryIdentity(t)
	binding := RevisionBinding{Known: true, ExactRevision: "0123456789abcdef"}
	byKind := map[MemoryArtifactKind]MemoryArtifactContent{}

	add := func(content MemoryArtifactContent, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		byKind[content.Kind] = content
	}
	add(NewRepositoryFactMemoryContent(RepositoryFactContent{
		Repository: repository, Category: RepositoryFactCategoryBuildCommand,
		Statement: "The build is driven by go build ./...", Binding: binding,
	}))
	add(NewReviewedCommandMemoryContent(ReviewedCommandContent{
		Repository: repository, Purpose: CommandPurposeBuild,
		Argv: []string{"go", "build", "./..."}, Binding: binding,
	}))
	add(NewFileToTestMappingMemoryContent(FileToTestMappingContent{
		Repository: repository, SourcePath: "internal/domain/memory.go",
		TestPaths: []string{"internal/domain/memory_test.go"}, Binding: binding,
	}))
	add(NewRepositoryConventionMemoryContent(RepositoryConventionContent{
		Repository: repository, Scope: "internal/domain",
		Statement: "Content types validate themselves.", Binding: binding,
	}))
	add(NewAcceptedRegressionCaseMemoryContent(AcceptedRegressionCaseContent{
		Repository: repository, Classification: RegressionClassificationSemantic,
		ReproducibleInput:   "an empty string on standard input",
		Oracle:              "the process exits non-zero and names the missing input",
		DemonstratedFailure: testEvidenceIdentity(t),
		ExpectedOutcome:     "Must exit non-zero and name the missing input.",
		Binding:             binding,
	}))
	add(NewExecutionRecipeMemoryContent(ExecutionRecipeContent{
		Repository: repository, ApplicabilityStatement: "when adding a memory kind",
		PlanSummary:               "Widen the CHECK, then the switches.",
		RequiredValidationProfile: "negative-lap",
	}))
	add(NewExecutableAtomReferenceMemoryContent(ExecutableAtomReferenceContent{
		Repository: repository, Atom: testAtomIdentity(t),
		CanonicalName: "memory.kind.roundtrip", Binding: binding,
	}))
	observation, err := NewObservationHypothesisContent(repository, "Kinds arrive half wired.")
	if err != nil {
		t.Fatal(err)
	}
	add(NewObservationHypothesisMemoryContent(observation))
	add(NewMechanicalRuleMemoryContent(validMechanicalRule(t)))
	add(NewRoutingEvidenceMemoryContent(validRoutingEvidence(t)))
	add(NewAdvisoryPatternMemoryContent(validAdvisoryPattern(t)))

	for _, kind := range AllMemoryArtifactKinds() {
		if _, ok := byKind[kind]; !ok {
			t.Fatalf("no fixture for %q, so this test cannot speak for it", kind)
		}
	}
	return byKind
}

func validMechanicalRule(t *testing.T) MechanicalRuleContent {
	t.Helper()
	return MechanicalRuleContent{
		Repository:        testRepositoryIdentity(t),
		PredicateKind:     "repository-match",
		PredicateJSON:     `{"path_glob":"internal/**"}`,
		StatementRedacted: "Every content type under internal/domain validates itself.",
		Mode:              MechanicalRuleModeWarn,
		Binding:           RevisionBinding{Known: true, ExactRevision: "0123456789abcdef"},
	}
}

func validRoutingEvidence(t *testing.T) RoutingEvidenceContent {
	t.Helper()
	return RoutingEvidenceContent{
		Repository:        testRepositoryIdentity(t),
		RoutingKey:        "schema-widening/medium",
		ProjectionVersion: "v1",
		RungObserved:      "rung-2",
		ReachedBy:         RoutingEvidenceClimbed,
		Attempts:          2,
		Accepted:          true,
	}
}

func validAdvisoryPattern(t *testing.T) AdvisoryPatternContent {
	t.Helper()
	return AdvisoryPatternContent{
		Repository:        testRepositoryIdentity(t),
		IndexedGate:       "end-to-end-tests",
		StatementRedacted: "A rebuilt table loses its triggers, and the loss is silent.",
		OriginHypothesis:  testMemoryArtifactIdentity(t),
		PromotedVia:       AdvisoryPatternPromotedByCorroboration,
	}
}

func testRepositoryIdentity(t *testing.T) RepositoryID {
	t.Helper()
	id, err := NewRepositoryID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testAtomIdentity(t *testing.T) AtomID {
	t.Helper()
	id, err := NewAtomID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testEvidenceIdentity(t *testing.T) EvidenceID {
	t.Helper()
	id, err := NewEvidenceID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func testMemoryArtifactIdentity(t *testing.T) MemoryArtifactID {
	t.Helper()
	id, err := NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

var _ = strings.TrimSpace
