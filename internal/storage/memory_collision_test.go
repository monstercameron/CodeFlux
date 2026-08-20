package storage

import (
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// MEM-058. Two of the six disagreement shapes are not collisions at all, two
// positives are usually alternatives, and precedence unblocks the run without
// ever settling the question.

func collisionParty(
	t *testing.T, seed int, polarity MemoryPolarity, mutate func(*MemoryCollisionParty),
) MemoryCollisionParty {
	t.Helper()
	party := MemoryCollisionParty{
		ArtifactID: testMemoryArtifactID(t, seed),
		RevisionID: testMemoryArtifactRevisionID(t, seed+1),
		Polarity:   polarity,
		Level:      1,
		Assurance:  domain.AssuranceLevelRuntimeOnly,
	}
	if mutate != nil {
		mutate(&party)
	}
	return party
}

// TestClassifyMemoryCollision_TwoPositivesAreAlternativesNotAContradiction is
// the most common case and the one most damaging to get wrong.
//
// "Build with `go build ./...`" and "build with `make build`" can both be true.
// Flagging that would fill the ledger with noise and train everyone to ignore
// it.
func TestClassifyMemoryCollision_TwoPositivesAreAlternativesNotAContradiction(t *testing.T) {
	first := collisionParty(t, 7800, MemoryPolarityPositive, nil)
	second := collisionParty(t, 7810, MemoryPolarityPositive, nil)

	outcome := ClassifyMemoryCollision(first, second)
	if outcome.FilesContradiction {
		t.Fatal("two positives filed a contradiction: they are alternatives until one is falsified")
	}
	// Presented both, ranked -- so a winner is still named for the run.
	if outcome.Winner.ArtifactID.IsZero() || outcome.Winner.ArtifactID == outcome.Loser.ArtifactID {
		t.Fatalf("outcome = %#v, want a deterministic order over both", outcome)
	}
}

// TestClassifyMemoryCollision_TwoPositivesFileWhenOneIsFalsifiedAndBothApply.
func TestClassifyMemoryCollision_TwoPositivesFileWhenOneIsFalsifiedAndBothApply(t *testing.T) {
	first := collisionParty(t, 7820, MemoryPolarityPositive, nil)
	second := collisionParty(t, 7830, MemoryPolarityPositive, func(party *MemoryCollisionParty) {
		party.Falsified = true
	})
	if !ClassifyMemoryCollision(first, second).FilesContradiction {
		t.Fatal("a falsified positive against an unqualified one filed nothing")
	}

	// Disjoint applicability: each carries its own predicates, so they do not
	// contest the same situation even though one has been falsified.
	narrowed := collisionParty(t, 7840, MemoryPolarityPositive, func(party *MemoryCollisionParty) {
		party.PredicateCount = 2
	})
	alsoNarrowed := collisionParty(t, 7850, MemoryPolarityPositive, func(party *MemoryCollisionParty) {
		party.PredicateCount = 2
		party.Falsified = true
	})
	if ClassifyMemoryCollision(narrowed, alsoNarrowed).FilesContradiction {
		t.Fatal("two positives with declared predicates filed a contradiction: they need not overlap")
	}
}

// TestClassifyMemoryCollision_TheNegativeWinsTheRunAndFilesTheQuestion is the
// pos-vs-neg case: a genuine contradiction, resolved fail-safe.
func TestClassifyMemoryCollision_TheNegativeWinsTheRunAndFilesTheQuestion(t *testing.T) {
	positive := collisionParty(t, 7860, MemoryPolarityPositive, nil)
	negative := collisionParty(t, 7870, MemoryPolarityNegative, nil)

	outcome := ClassifyMemoryCollision(positive, negative)
	if outcome.Winner.ArtifactID != negative.ArtifactID {
		t.Fatal("the positive outranked the prohibition: a wrongly blocked run is recoverable, a wrongly permitted one may not be")
	}
	if !outcome.FilesContradiction {
		t.Fatal("use-X against do-not-use-X settled silently")
	}
	if outcome.Reason != "polarity" {
		t.Fatalf("reason = %q, want the ladder rung that decided", outcome.Reason)
	}
}

// TestClassifyMemoryCollision_TwoProhibitionsAreHarmlessPairwise: they are only
// a problem when jointly exhaustive, which no pairwise check can see. That is
// MEM-059's deadlock, detected from run behaviour instead.
func TestClassifyMemoryCollision_TwoProhibitionsAreHarmlessPairwise(t *testing.T) {
	if ClassifyMemoryCollision(
		collisionParty(t, 7880, MemoryPolarityNegative, nil),
		collisionParty(t, 7890, MemoryPolarityNegative, nil),
	).FilesContradiction {
		t.Fatal("two independent prohibitions filed a contradiction")
	}
}

// TestClassifyMemoryCollision_AConstraintOutranksEverything.
func TestClassifyMemoryCollision_AConstraintOutranksEverything(t *testing.T) {
	for _, other := range []MemoryPolarity{MemoryPolarityPositive, MemoryPolarityNegative} {
		constraint := collisionParty(t, 7900, MemoryPolarityConstraint, nil)
		outcome := ClassifyMemoryCollision(collisionParty(t, 7910, other, nil), constraint)
		if outcome.Winner.ArtifactID != constraint.ArtifactID {
			t.Fatalf("%s outranked an invariant", other)
		}
		if !outcome.FilesContradiction {
			t.Fatalf("a %s violating an invariant filed nothing", other)
		}
	}
	// Two constraints about one subject are not a violation of each other.
	if ClassifyMemoryCollision(
		collisionParty(t, 7920, MemoryPolarityConstraint, nil),
		collisionParty(t, 7930, MemoryPolarityConstraint, nil),
	).FilesContradiction {
		t.Fatal("two invariants filed a contradiction against each other")
	}
}

// TestApplyMemoryPrecedence_WalksTheLadderInOrder proves each rung decides only
// when every rung above it ties.
func TestApplyMemoryPrecedence_WalksTheLadderInOrder(t *testing.T) {
	for name, stronger := range map[string]func(*MemoryCollisionParty){
		"specificity": func(party *MemoryCollisionParty) { party.PredicateCount = 3 },
		"level":       func(party *MemoryCollisionParty) { party.Level = 1 },
		"assurance":   func(party *MemoryCollisionParty) { party.Assurance = domain.AssuranceLevelFullyEvaluated },
	} {
		weak := collisionParty(t, 7940, MemoryPolarityPositive, func(party *MemoryCollisionParty) {
			party.Level = 3
			party.Assurance = domain.AssuranceLevelRuntimeOnly
		})
		strong := collisionParty(t, 7950, MemoryPolarityPositive, func(party *MemoryCollisionParty) {
			party.Level = 3
			party.Assurance = domain.AssuranceLevelRuntimeOnly
			stronger(party)
		})
		outcome := ClassifyMemoryCollision(weak, strong)
		if outcome.Winner.ArtifactID != strong.ArtifactID {
			t.Errorf("%s did not decide: winner = %s", name, outcome.Winner.ArtifactID)
		}
		if outcome.Reason != name {
			t.Errorf("%s decided but reported %q", name, outcome.Reason)
		}
	}
}

// TestApplyMemoryPrecedence_IsDeterministicWhenEverythingTies: the same pair
// must always resolve the same way, or a run's presented set depends on row
// order.
func TestApplyMemoryPrecedence_IsDeterministicWhenEverythingTies(t *testing.T) {
	first := collisionParty(t, 7960, MemoryPolarityPositive, nil)
	second := collisionParty(t, 7970, MemoryPolarityPositive, nil)

	forward := ClassifyMemoryCollision(first, second)
	reverse := ClassifyMemoryCollision(second, first)
	if forward.Winner.ArtifactID != reverse.Winner.ArtifactID {
		t.Fatalf("argument order changed the winner: %s vs %s",
			forward.Winner.ArtifactID, reverse.Winner.ArtifactID)
	}
	if forward.Reason != "artifact-id" {
		t.Fatalf("reason = %q, want the deterministic tiebreak", forward.Reason)
	}
}

// TestCollisionKeyFor_GroupsOneSubjectAndSeparatesTwo.
func TestCollisionKeyFor_GroupsOneSubjectAndSeparatesTwo(t *testing.T) {
	repositoryID := testRepositoryID(t, 7980)
	other := testRepositoryID(t, 7990)

	build := mustReviewedCommandContent(t, repositoryID, domain.CommandPurposeBuild, []string{"go", "build", "./..."})
	make := mustReviewedCommandContent(t, repositoryID, domain.CommandPurposeBuild, []string{"make", "build"})
	test := mustReviewedCommandContent(t, repositoryID, domain.CommandPurposeTest, []string{"go", "test", "./..."})
	elsewhere := mustReviewedCommandContent(t, other, domain.CommandPurposeBuild, []string{"go", "build", "./..."})

	if CollisionKeyFor(build) != CollisionKeyFor(make) {
		t.Fatal("two commands claiming how this project builds got different keys")
	}
	if CollisionKeyFor(build) == CollisionKeyFor(test) {
		t.Fatal("building and testing were grouped as one subject")
	}
	if CollisionKeyFor(build) == CollisionKeyFor(elsewhere) {
		t.Fatal("two repositories were grouped as one subject")
	}
}

// TestCollisionKeyFor_KindsWithNoContestedSubjectGetNoKey: a regression case is
// about one demonstrated failure and a hypothesis claims nothing, so nothing
// can contradict either. An empty key collides with nothing, which is the
// fail-safe direction.
func TestCollisionKeyFor_KindsWithNoContestedSubjectGetNoKey(t *testing.T) {
	hypothesis, err := domain.NewObservationHypothesisMemoryContent(domain.ObservationHypothesisContent{
		Repository: testRepositoryID(t, 8000), Statement: "something looked odd",
		Strength: domain.EvidenceStrengthNone,
	})
	if err != nil {
		t.Fatal(err)
	}
	if CollisionKeyFor(hypothesis) != "" {
		t.Fatal("a hypothesis was given a collision key: nothing can contradict a claim that claims nothing")
	}
}

// TestDetectCoRetrievedCollisions_IsBoundedAndRefusesRatherThanTruncates.
//
// Truncating would silently check some pairs and not others, and a reader could
// not tell which -- worse than not checking, because it looks like coverage.
func TestDetectCoRetrievedCollisions_IsBoundedAndRefusesRatherThanTruncates(t *testing.T) {
	var presented []MemoryCollisionParty
	keys := map[domain.MemoryArtifactID]string{}
	for index := 0; index < 9; index++ {
		party := collisionParty(t, 8010+index*10, MemoryPolarityPositive, nil)
		presented = append(presented, party)
		keys[party.ArtifactID] = "shared"
	}
	if _, err := DetectCoRetrievedCollisions(presented, keys); err == nil {
		t.Fatalf("a %d-item set (%d pairs) was accepted above the declared bound",
			len(presented), len(presented)*(len(presented)-1)/2)
	}

	// Eight items is exactly twenty-eight pairs and must be accepted.
	if _, err := DetectCoRetrievedCollisions(presented[:8], keys); err != nil {
		t.Fatalf("the declared bound itself was refused: %v", err)
	}
}

// TestDetectCoRetrievedCollisions_OnlyComparesOneSubject.
func TestDetectCoRetrievedCollisions_OnlyComparesOneSubject(t *testing.T) {
	positive := collisionParty(t, 8200, MemoryPolarityPositive, nil)
	negative := collisionParty(t, 8210, MemoryPolarityNegative, nil)
	unrelated := collisionParty(t, 8220, MemoryPolarityNegative, nil)
	keyless := collisionParty(t, 8230, MemoryPolarityNegative, nil)

	outcomes, err := DetectCoRetrievedCollisions(
		[]MemoryCollisionParty{positive, negative, unrelated, keyless},
		map[domain.MemoryArtifactID]string{
			positive.ArtifactID:  "build",
			negative.ArtifactID:  "build",
			unrelated.ArtifactID: "test",
			keyless.ArtifactID:   "",
		})
	if err != nil {
		t.Fatal(err)
	}
	if len(outcomes) != 1 {
		t.Fatalf("outcomes = %#v, want only the pair about one subject", outcomes)
	}
	if outcomes[0].Winner.ArtifactID != negative.ArtifactID {
		t.Fatalf("winner = %s, want the prohibition", outcomes[0].Winner.ArtifactID)
	}
}

// TestFileMemoryCollisionContradiction_IsOracleSixAndIdempotent.
//
// Two memories that cannot both be true prove at least one is false without
// running anything -- but not WHICH, so it opens a question and never
// quarantines on its own. The same pair colliding in ten runs is one question.
func TestFileMemoryCollisionContradiction_IsOracleSixAndIdempotent(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8300)
	repositoryID := testRepositoryID(t, 8301)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	positiveID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 8302)
	negativeID := createMemoryArtifactFixture(t, repositories, projectID, repositoryID, 8304)

	outcome := ClassifyMemoryCollision(
		MemoryCollisionParty{ArtifactID: positiveID, Polarity: MemoryPolarityPositive},
		MemoryCollisionParty{ArtifactID: negativeID, Polarity: MemoryPolarityNegative},
	)
	first, filed, err := repositories.FileMemoryCollisionContradiction(ctx, projectID, outcome)
	if err != nil {
		t.Fatal(err)
	}
	if !filed {
		t.Fatal("a pos/neg collision filed nothing")
	}

	// The same pair, discovered the other way round in a later run.
	reversed := ClassifyMemoryCollision(
		MemoryCollisionParty{ArtifactID: negativeID, Polarity: MemoryPolarityNegative},
		MemoryCollisionParty{ArtifactID: positiveID, Polarity: MemoryPolarityPositive},
	)
	second, filed, err := repositories.FileMemoryCollisionContradiction(ctx, projectID, reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !filed || second.ID != first.ID {
		t.Fatalf("the same pair opened a second question: %s vs %s", second.ID, first.ID)
	}

	// Neither side was quarantined: the oracle proves one is wrong, not which.
	for _, artifactID := range []domain.MemoryArtifactID{positiveID, negativeID} {
		revision, err := repositories.GetLatestMemoryArtifactRevision(ctx, artifactID)
		if err != nil {
			t.Fatal(err)
		}
		if revision.Maturity == domain.MaturityStateQuarantined {
			t.Fatalf("%s was quarantined by a collision alone", artifactID)
		}
	}
}

// TestFileMemoryCollisionContradiction_FilesNothingForAlternatives.
func TestFileMemoryCollisionContradiction_FilesNothingForAlternatives(t *testing.T) {
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8400)
	_, filed, err := repositories.FileMemoryCollisionContradiction(t.Context(), projectID,
		MemoryCollisionOutcome{FilesContradiction: false})
	if err != nil {
		t.Fatal(err)
	}
	if filed {
		t.Fatal("two alternatives opened a question")
	}
}

// TestCreateMemoryArtifact_ComputesTheCollisionKeyAtMint wires the key to the
// only place it can be computed once: creation.
func TestCreateMemoryArtifact_ComputesTheCollisionKeyAtMint(t *testing.T) {
	ctx := t.Context()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, 8500)
	repositoryID := testRepositoryID(t, 8501)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)

	first := mustCreateCollisionArtifact(t, repositories, projectID, repositoryID,
		domain.CommandPurposeBuild, []string{"go", "build", "./..."}, "first")
	second := mustCreateCollisionArtifact(t, repositories, projectID, repositoryID,
		domain.CommandPurposeBuild, []string{"make", "build"}, "second")
	unrelated := mustCreateCollisionArtifact(t, repositories, projectID, repositoryID,
		domain.CommandPurposeTest, []string{"go", "test", "./..."}, "unrelated")

	key := CollisionKeyFor(mustReviewedCommandContent(t, repositoryID, domain.CommandPurposeBuild,
		[]string{"go", "build", "./..."}))
	colliding, err := repositories.ListCollidingMemoryArtifacts(ctx, projectID, key, first)
	if err != nil {
		t.Fatal(err)
	}
	if len(colliding) != 1 || colliding[0] != second {
		t.Fatalf("colliding = %v, want the other claim about how this project builds (not %s)",
			colliding, unrelated)
	}

	// An empty key matches nothing rather than every other empty one.
	empty, err := repositories.ListCollidingMemoryArtifacts(ctx, projectID, "", first)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("an empty key matched %v: no subject is not a subject two memories share", empty)
	}
}

func mustReviewedCommandContent(
	t *testing.T, repositoryID domain.RepositoryID, purpose domain.CommandPurpose, argv []string,
) domain.MemoryArtifactContent {
	t.Helper()
	content, err := domain.NewReviewedCommandMemoryContent(domain.ReviewedCommandContent{
		Repository: repositoryID, Purpose: purpose, Argv: argv, WorkingDirectory: ".",
		Binding: domain.RevisionBinding{Known: true, ExactRevision: "deadbeefcafefeed"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func mustCreateCollisionArtifact(
	t *testing.T,
	repositories *Repositories,
	projectID domain.ProjectID,
	repositoryID domain.RepositoryID,
	purpose domain.CommandPurpose,
	argv []string,
	key string,
) domain.MemoryArtifactID {
	t.Helper()
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(t.Context(), CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content:        mustReviewedCommandContent(t, repositoryID, purpose, argv),
		IdempotencyKey: "collision-" + key,
	}); err != nil {
		t.Fatal(err)
	}
	return artifactID
}
