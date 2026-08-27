package coordinator

import (
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/storage"
)

// TestALessonIsAnInstructionNotANarration is what makes a lesson worth the
// context it costs.
//
// "An earlier run was sent back at the assembly gate because it did not
// compile" tells the next run nothing it can act on. One lesson is one thing
// to do differently, so two lessons cannot half-overlap into a paragraph
// nobody reads.
func TestALessonIsAnInstructionNotANarration(t *testing.T) {
	statement := lessonStatement("assembly", "it did not compile", "some detail")
	if strings.Contains(statement, "earlier run") ||
		strings.Contains(statement, "was sent back") {
		t.Errorf("a lesson must say what to do, not what happened: %q", statement)
	}
	if !strings.Contains(statement, "compile") {
		t.Errorf("the lesson should name the thing to do: %q", statement)
	}
}

// TestTheSameMistakeFromTwoRunsIsOneLesson is what keeps the context from
// filling with restatements of one idea.
//
// The lesson is keyed on the gate, not on the failure text, because the text
// carries file names and line numbers that differ between runs of the same
// mistake. Two runs failing to compile must produce one lesson.
func TestTheSameMistakeFromTwoRunsIsOneLesson(t *testing.T) {
	first := lessonStatement("assembly", "it did not compile",
		"cmd/a/main.go:12: undefined: foo")
	second := lessonStatement("assembly", "it did not compile",
		"cmd/b/other.go:98: undefined: bar")
	if first != second {
		t.Errorf("the same mistake must render as one lesson, got:\n%q\n%q",
			first, second)
	}
}

// TestAnUnrecognisedGateIsNotPromotedToMemory is the control.
//
// Inventing an imperative for a failure this does not recognise would be
// guessing at a fix, and a confident wrong rule is worse in a prompt than a
// plain observation. The workflow ledger retains the event without polluting
// the bounded preventive-memory context.
func TestAnUnrecognisedGateIsNotPromotedToMemory(t *testing.T) {
	statement := lessonStatement("some-future-gate", "the widget was blue", "")
	if statement != "" {
		t.Fatalf("unrecognised gate produced project memory %q", statement)
	}
}

// TestALessonWithNothingToSayIsNotRecorded pins the empty case.
//
// A refusal with no gate and no reason is not a lesson, and writing it down
// would spend a slot in every later run's context on nothing.
func TestALessonWithNothingToSayIsNotRecorded(t *testing.T) {
	for _, testCase := range []struct{ gate, because string }{
		{"", "something"}, {"assembly", ""}, {"", ""}, {"  ", "  "},
	} {
		if got := lessonStatement(testCase.gate, testCase.because, ""); got != "" {
			t.Errorf("gate=%q because=%q should record nothing, got %q",
				testCase.gate, testCase.because, got)
		}
	}
}

// TestAToolRefusalBecomesALesson covers the mistakes that never reach a gate.
//
// Ladder rung 3 made all four of these and the gate vocabulary has a word for
// none of them: the run fixed each one and arrived at the gate clean, so
// nothing downstream would ever have seen them.
func TestAToolRefusalBecomesALesson(t *testing.T) {
	for _, want := range []struct {
		output string
		key    string
	}{
		{"this is a .go file and the content does not parse as Go: " +
			"main.go:1:1: expected 'package', found '*'", "unparsable-write"},
		{"cmd/generated/main_test.go:72:23: too many arguments in call to run",
			"signature-drift"},
		{"cmd/generated/main.go:85:13: undefined: strings", "missing-import"},
		{"main.go:12:2: declared and not used: total", "unused-declaration"},
		{"main.go — hunk 1 carries no context, so there is nothing to locate it by", "patch-context-drift"},
		{"main.go — hunk 1 does not match anything in main.go", "patch-context-drift"},
	} {
		key, statement, ok := toolLessonFor(want.output)
		if !ok {
			t.Errorf("no lesson was drawn from %q", want.output)
			continue
		}
		if key != want.key {
			t.Errorf("%q was read as %s, wanted %s", want.output, key, want.key)
		}
		if statement == "" {
			t.Errorf("%s produced an empty lesson", key)
		}
	}
}

func TestEveryRefusalSpellingForOneToolLessonIsAudited(t *testing.T) {
	markers := toolLessonMarkers("patch-context-drift", "carries no context")
	if len(markers) != 2 || markers[0] != "carries no context" ||
		markers[1] != "does not match anything" {
		t.Fatalf("patch-context markers = %#v", markers)
	}
}

func TestOnlyDeterministicClassifierLessonsEnterPreventiveContext(t *testing.T) {
	trusted := toolFailureLessons[0].statement
	lessons := []storage.ProjectLesson{
		{Statement: trusted},
		{Statement: "A model guessed that this project prefers global mutable state."},
	}
	allowed := preventiveLessonStatements()
	var presented []storage.ProjectLesson
	for _, lesson := range lessons {
		if allowed[strings.TrimSpace(lesson.Statement)] {
			presented = append(presented, lesson)
		}
	}
	if len(presented) != 1 || presented[0].Statement != trusted {
		t.Fatalf("preventive lessons = %#v, want only exact classifier output", presented)
	}
	flight := preventiveLessonPreflight{considered: 2, presented: presented, refused: 1}
	// Learned classifier lessons no longer inject on the clean first
	// attempt: planning and implementation admit only the versioned
	// bootstrap pack (selectedForSurface), and a learned observation enters
	// through the REPAIR surface once a gate is actually contested. The
	// property this test owns is unchanged there: exact classifier output
	// enters, an invented preference never does.
	if first := flight.contextItemsForSurface(memorySurfaceImplementation, ""); len(first) != 0 {
		t.Fatalf("a learned lesson entered the clean first attempt: %#v", first)
	}
	items := flight.contextItemsForSurface(memorySurfaceRepair, "")
	if len(items) != 1 || items[0].Path != "verified-preventive-constraints/repair" ||
		!strings.Contains(items[0].ContentRedacted, trusted) ||
		strings.Contains(items[0].ContentRedacted, "global mutable state") {
		t.Fatalf("preventive repair context = %#v", items)
	}
}

func TestPreventiveLessonPreflightQuarantinesTextWithoutWorkflowEvidence(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	trusted := toolFailureLessons[0].statement
	for index, statement := range []string{
		trusted,
		"A model guessed that this project prefers global mutable state.",
	} {
		observation, err := domain.NewObservationHypothesisContent(repositoryID, statement)
		if err != nil {
			t.Fatal(err)
		}
		content, err := domain.NewObservationHypothesisMemoryContent(observation)
		if err != nil {
			t.Fatal(err)
		}
		artifactID, err := domain.NewMemoryArtifactID()
		if err != nil {
			t.Fatal(err)
		}
		revisionID, err := domain.NewMemoryArtifactRevisionID()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := repositories.CreateMemoryArtifact(t.Context(), storage.CreateMemoryArtifact{
			ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
			Content: content, IdempotencyKey: "preventive-lesson-" + string(rune('a'+index)),
		}); err != nil {
			t.Fatal(err)
		}
	}
	execution := AgentExecution{repositories: repositories}
	flight := execution.loadPreventiveLessons(t.Context(), agentScope{
		projectID: projectID, repositoryID: repositoryID,
		requirement: "change a Go file safely",
	})
	if flight.considered != 2 || len(flight.presented) != 0 || flight.refused != 2 {
		t.Fatalf("preventive preflight = %#v", flight)
	}
	if len(flight.audit) != 2 {
		t.Fatalf("memory audit = %#v, want both unsupported rows reviewed", flight.audit)
	}
}

func TestPreventiveLessonPreflightRequiresMatchingPersistedWorkflowLog(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	if _, err := repositories.RecordPipelineStageResult(t.Context(), storage.RecordPipelineStage{
		TaskID: taskID, Attempt: 1, Stage: pipeline.StageAssembly,
		State: pipeline.StateFailed, DetailRedacted: "the package did not compile",
	}); err != nil {
		t.Fatal(err)
	}
	execution := AgentExecution{repositories: repositories}
	scope := agentScope{projectID: projectID, repositoryID: repositoryID, taskID: taskID,
		requirement: "build a Go package"}
	execution.recordRunLesson(t.Context(), scope, "assembly", "the package did not compile", "", "")
	flight := execution.loadPreventiveLessons(t.Context(), scope)
	if flight.considered != 1 || len(flight.presented) != 1 || flight.refused != 0 {
		t.Fatalf("evidence-backed preventive preflight = %#v", flight)
	}
	if got := flight.presented[0].Statement; got != sharpLessons["assembly"] {
		t.Fatalf("presented lesson = %q, want %q", got, sharpLessons["assembly"])
	}
}

func TestPreventiveLessonPreflightAcceptsAnAttemptSendBack(t *testing.T) {
	ctx := t.Context()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	hash := strings.Repeat("e", 64)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1, FingerprintHash: hash,
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	if episode.ID.IsZero() {
		t.Fatal("expected an episode")
	}
	execution.recordAttemptTransition(ctx, episode, 1, "assembly",
		"the package did not compile", "gpt-5.6-luna:low",
		storage.EpisodeAttemptOutcomeSentBack)
	execution.recordRunLesson(ctx, scope, "assembly", "the package did not compile", "", "")

	flight := execution.loadPreventiveLessons(ctx, scope)
	if flight.considered != 1 || len(flight.presented) != 1 || flight.refused != 0 {
		t.Fatalf("attempt-backed preventive preflight = %#v", flight)
	}
}

func TestLAD078_CombinedRepairExtractsAndAuditsEachClassifiedLesson(t *testing.T) {
	ctx := t.Context()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1,
			FingerprintHash: strings.Repeat("f", 64),
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	execution.recordAttemptTransitionWithTelemetry(ctx, episode, 1,
		"deterministic-refinement", "two classified debts remain",
		"gpt-5.6-luna:low", storage.EpisodeAttemptOutcomeSentBack,
		attemptTransitionTelemetry{
			Rationale: "the combined frontier remains open",
			NextRung:  "gpt-5.6-terra:low",
			ProgressVector: map[string]any{
				"repair_categories": []string{"completeness", "failure-handling"},
			},
		})
	execution.recordFrontierLessons(ctx, scope, "deterministic-refinement",
		"two classified debts remain", "repair both",
		map[string]any{"repair_categories": []string{"completeness", "failure-handling"}}, "")
	flight := execution.loadPreventiveLessons(ctx, scope)
	if flight.considered != 2 || len(flight.presented) != 2 || flight.refused != 0 {
		t.Fatalf("combined lesson preflight = %#v", flight)
	}
}

func TestLAD078_PreventivePresentationMarksTheEpisodeExposed(t *testing.T) {
	ctx := t.Context()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	if _, err := execution.repositories.RecordTaskExactFingerprintBinding(ctx,
		storage.RecordTaskExactFingerprintBinding{
			TaskID: taskID, FingerprintSchemaVersion: 1,
			FingerprintHash: strings.Repeat("a", 64),
		}); err != nil {
		t.Fatal(err)
	}
	runID, err := domain.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	episode := execution.openRunEpisode(ctx, scope, taskID, runID, 1)
	if !execution.recordPreventiveLessonExposure(ctx, episode,
		preventiveLessonPreflight{presented: []storage.ProjectLesson{{Statement: "verified"}}}) {
		t.Fatal("preventive presentation was not recorded")
	}
	stored, err := execution.repositories.GetEpisode(ctx, episode.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.AdvisoryExposure != domain.EpisodeAdvisoryExposureExposed {
		t.Fatalf("episode exposure = %s", stored.AdvisoryExposure)
	}
}

func TestLAD078_LessonKeyReconfirmsThenSupersedesAReformulation(t *testing.T) {
	ctx := t.Context()
	execution, scope, taskID, _ := mustOpenRunEpisodeFixture(t)
	if _, err := execution.repositories.RecordPipelineStageResult(ctx,
		storage.RecordPipelineStage{
			TaskID: taskID, Attempt: 1, Stage: pipeline.StageAssembly,
			State: pipeline.StateFailed, DetailRedacted: "build failed",
		}); err != nil {
		t.Fatal(err)
	}
	execution.recordRunLesson(ctx, scope, "assembly", "build failed", "first", "gpt-5.6-luna:low")
	first, found, err := execution.repositories.LatestProjectLessonKeyObservation(
		ctx, scope.projectID, "pipeline-stage-refusal/assembly")
	if err != nil || !found || first.Action != "created" {
		t.Fatalf("first key observation = %+v, found=%t, err=%v", first, found, err)
	}
	execution.recordRunLesson(ctx, scope, "assembly", "build failed", "second", "gpt-5.6-terra:low")
	second, found, err := execution.repositories.LatestProjectLessonKeyObservation(
		ctx, scope.projectID, "pipeline-stage-refusal/assembly")
	if err != nil || !found || second.Action != "reconfirmed" ||
		second.MemoryRevision != first.MemoryRevision || second.Ordinal != 2 {
		t.Fatalf("reconfirmation = %+v, found=%t, err=%v", second, found, err)
	}
	execution.storeLesson(ctx, scope, "run-lesson:assembly:revised",
		"Build and test the complete package before declaring it finished.",
		"pipeline-stage-refusal/assembly", "revised evidence", "revised",
		"gpt-5.6-sol:low")
	third, found, err := execution.repositories.LatestProjectLessonKeyObservation(
		ctx, scope.projectID, "pipeline-stage-refusal/assembly")
	if err != nil || !found || third.Action != "reformulated" ||
		third.MemoryRevision == first.MemoryRevision || third.Ordinal != 3 {
		t.Fatalf("reformulation = %+v, found=%t, err=%v", third, found, err)
	}
	prior, err := execution.repositories.GetMemoryArtifactRevision(ctx, first.MemoryRevision)
	if err != nil {
		t.Fatal(err)
	}
	if prior.Maturity != domain.MaturityStateInvalidated {
		t.Fatalf("superseded lesson maturity = %s", prior.Maturity)
	}
}

// TestAnUnrecognisedFailureTeachesNothing guards against the bloat: a lesson
// invented from arbitrary output carries the file and line it happened at, so
// it never merges with the same mistake made elsewhere.
func TestAnUnrecognisedFailureTeachesNothing(t *testing.T) {
	if _, _, ok := toolLessonFor(
		"main.go:41:9: cannot use x (variable of type int) as string value",
	); ok {
		t.Error("a failure this does not recognise produced a lesson anyway")
	}
}

// TestAMarkdownFenceIsReadBeforeAMissingImport covers the ordering: a
// markdown-wrapped file also fails to compile, and telling a run to check its
// imports would send it looking in the wrong place.
func TestAMarkdownFenceIsReadBeforeAMissingImport(t *testing.T) {
	key, _, ok := toolLessonFor(
		"does not parse as Go: undefined: strings")
	if !ok || key != "unparsable-write" {
		t.Errorf("an unparsable write was read as %q", key)
	}
}
