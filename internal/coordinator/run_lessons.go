package coordinator

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	agentloop "codeflux.dev/codeflux/internal/agent"
	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/storage"
)

// maximumLessonsInContext bounds how many past lessons a run is shown.
//
// A run handed forty accumulated hints reads none of them, and the ones it
// skips are not the ones it judged least important — they are the ones at the
// bottom of a long list. The same reasoning already bounds the synthesised
// case ladder.
const maximumLessonsInContext = 4
const preventiveLessonClassifierVersion = "preventive-lesson-v2"

// preventiveLessonPreflight is the deliberately narrow read side of run
// lessons. Observation-hypothesis is an untrusted tier in general, so merely
// having that kind never admits a row here. A statement is presented before
// planning only when it is byte-for-byte one of the instructions produced by
// a deterministic gate or tool-failure classifier in this binary.
//
// This distinction lets a mechanically observed mistake prevent its next
// occurrence without turning arbitrary failure prose or an agent explanation
// into authority. Unknown observations remain stored and quarantined.
type preventiveLessonPreflight struct {
	considered int
	presented  []storage.ProjectLesson
	refused    int
	audit      []preventiveLessonAudit
}

type preventiveLessonAudit struct {
	Revision string `json:"revision_id"`
	State    string `json:"state"`
	Reason   string `json:"reason"`
}

// recordPreventiveLessonExposure binds presentation to the episode's
// write-once clean/exposed cohort. Presentation is not claimed as influence;
// it records only the fact that the run saw advisory preventive knowledge.
func (execution *AgentExecution) recordPreventiveLessonExposure(
	ctx context.Context,
	episode storage.Episode,
	flight preventiveLessonPreflight,
) bool {
	if execution == nil || execution.repositories == nil || episode.ID.IsZero() ||
		len(flight.presented) == 0 {
		return false
	}
	_, err := execution.repositories.RecordEpisodeAdvisoryExposure(ctx, episode.ID)
	return err == nil
}

func (execution *AgentExecution) loadPreventiveLessons(
	ctx context.Context,
	scope agentScope,
) preventiveLessonPreflight {
	var flight preventiveLessonPreflight
	if execution == nil || execution.repositories == nil || scope.projectID.IsZero() {
		return flight
	}
	lessons, err := execution.repositories.ListProjectLessons(ctx, scope.projectID, 64)
	if err != nil {
		return flight
	}
	flight.considered = len(lessons)
	trusted := preventiveLessonStatements()
	seen := map[string]bool{}
	var admitted []storage.ProjectLesson
	for _, lesson := range lessons {
		statement := strings.TrimSpace(lesson.Statement)
		if !trusted[statement] {
			flight.refused++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "quarantined",
				Reason: "text is not an exact deterministic classifier output",
			})
			execution.quarantineUnauditedLesson(ctx, lesson,
				"the lesson text is not an exact deterministic classifier output")
			continue
		}
		verified, reason := execution.lessonMatchesWorkflow(ctx, lesson)
		if !verified {
			flight.refused++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "quarantined", Reason: reason,
			})
			execution.quarantineUnauditedLesson(ctx, lesson, reason)
			continue
		}
		if seen[statement] {
			flight.refused++
			flight.audit = append(flight.audit, preventiveLessonAudit{
				Revision: lesson.Revision.String(), State: "deduplicated",
				Reason: "an evidence-backed lesson with identical text is already selected",
			})
			continue
		}
		seen[statement] = true
		admitted = append(admitted, lesson)
		flight.audit = append(flight.audit, preventiveLessonAudit{
			Revision: lesson.Revision.String(), State: "admitted",
			Reason: "exact classifier text is supported by its persisted workflow log",
		})
	}
	admitted = rankLessonsForRequirement(admitted, scope.requirement)
	if len(admitted) > maximumLessonsInContext {
		flight.refused += len(admitted) - maximumLessonsInContext
		admitted = admitted[:maximumLessonsInContext]
	}
	flight.presented = admitted
	return flight
}

func (execution *AgentExecution) lessonMatchesWorkflow(
	ctx context.Context, lesson storage.ProjectLesson,
) (bool, string) {
	kind, key, marker, ok := preventiveLessonOrigin(strings.TrimSpace(lesson.Statement))
	if !ok {
		return false, "no deterministic classifier owns this text"
	}
	if len(lesson.Evidence) == 0 {
		return false, "no supporting workflow evidence is linked to this memory revision"
	}
	wantType := kind + "/" + key
	for _, evidence := range lesson.Evidence {
		if evidence.EvidenceType != wantType || len(evidence.ContentHash) != 64 {
			continue
		}
		var matched bool
		var err error
		if kind == "pipeline-stage-refusal" {
			matched, err = execution.repositories.HasFailedPipelineStage(ctx, evidence.TaskID, key)
		} else {
			for _, candidate := range toolLessonMarkers(key, marker) {
				matched, err = execution.repositories.HasFailedToolResultContaining(ctx, evidence.TaskID, candidate)
				if err != nil || matched {
					break
				}
			}
		}
		if err == nil && matched {
			return true, ""
		}
	}
	return false, "linked evidence does not match the claimed failure in the persisted workflow log"
}

// toolLessonMarkers returns every refusal spelling normalized to one lesson
// key. Several patch refusals intentionally teach the same instruction; an
// audit must not reject evidence merely because map ownership happened to
// select a different spelling of that same deterministic classifier family.
func toolLessonMarkers(key, first string) []string {
	markers := make([]string, 0, 2)
	seen := map[string]bool{}
	if first != "" {
		markers = append(markers, first)
		seen[first] = true
	}
	for _, lesson := range toolFailureLessons {
		if lesson.key == key && !seen[lesson.marker] {
			markers = append(markers, lesson.marker)
			seen[lesson.marker] = true
		}
	}
	return markers
}

func preventiveLessonOrigin(statement string) (kind, key, marker string, ok bool) {
	for gate, candidate := range sharpLessons {
		if strings.TrimSpace(candidate) == statement {
			return "pipeline-stage-refusal", gate, "", true
		}
	}
	for _, candidate := range toolFailureLessons {
		if strings.TrimSpace(candidate.statement) == statement {
			return "agent-tool-refusal", candidate.key, candidate.marker, true
		}
	}
	return "", "", "", false
}

func (execution *AgentExecution) quarantineUnauditedLesson(
	ctx context.Context, lesson storage.ProjectLesson, reason string,
) {
	if execution == nil || execution.repositories == nil ||
		!lesson.Maturity.CanReachAuthority() {
		return
	}
	_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx,
		storage.TransitionMemoryArtifactMaturity{
			RevisionID: lesson.Revision, From: lesson.Maturity,
			To:             domain.MaturityStateQuarantined,
			ReasonKind:     storage.MemoryArtifactInvalidationReasonEvidenceAmbiguous,
			DetailRedacted: traceOneLine(reason, 512),
			IdempotencyKey: "automatic-workflow-memory-audit:" + lesson.Revision.String(),
		})
}

func preventiveLessonStatements() map[string]bool {
	statements := make(map[string]bool, len(sharpLessons)+len(toolFailureLessons))
	for _, statement := range sharpLessons {
		statements[strings.TrimSpace(statement)] = true
	}
	for _, lesson := range toolFailureLessons {
		statements[strings.TrimSpace(lesson.statement)] = true
	}
	return statements
}

func (flight preventiveLessonPreflight) contextItems() []agentloop.RepositoryContextItem {
	if len(flight.presented) == 0 {
		return nil
	}
	var body strings.Builder
	body.WriteString("Preventive constraints learned from deterministic validation or tool refusals in earlier runs follow. These are exact classifier outputs, not agent explanations or arbitrary stored observations. Apply each relevant constraint before the first write; current requirements and verification remain authoritative.\n\n")
	for _, lesson := range flight.presented {
		fmt.Fprintf(&body, "- %s (memory revision %s)\n", lesson.Statement, lesson.Revision)
	}
	return []agentloop.RepositoryContextItem{
		agentContextItem("verified-preventive-constraints", body.String()),
	}
}

func (flight preventiveLessonPreflight) summary() string {
	return fmt.Sprintf("%d preventive lesson(s) considered, %d presented, %d quarantined",
		flight.considered, len(flight.presented), flight.refused)
}

func (flight preventiveLessonPreflight) evidence() map[string]any {
	presented := make([]map[string]string, 0, len(flight.presented))
	for _, lesson := range flight.presented {
		presented = append(presented, map[string]string{
			"revision_id": lesson.Revision.String(),
			"statement":   lesson.Statement,
			"basis":       "exact-deterministic-classifier-output",
		})
	}
	return map[string]any{
		"considered":  flight.considered,
		"presented":   presented,
		"quarantined": flight.refused,
		"audit":       flight.audit,
	}
}

// recordRunLesson writes down what went wrong so a later run is told before it
// repeats it.
//
// This is the write half of the loop §31 describes, at the moment the run
// actually learns something: a gate refused the work and said why. It is
// recorded as an observation rather than a rule, with evidence strength fixed
// at none by the domain constructor, because one run failing one way is not
// yet a law about this project — it is a thing that happened, which is exactly
// what the observation tier is for.
//
// The evidence source is the automated validation run, not the agent. A gate
// failing is something the platform observed; the agent's own account of it
// would be self-report, which UpsertExtractedMemoryFact refuses outright and
// should.
//
// Failures here are swallowed. A run that could not write down its lesson has
// still done its work, and losing the lesson must not lose the run.
func (execution *AgentExecution) recordRunLesson(
	ctx context.Context,
	scope agentScope,
	gate string,
	because string,
	detail string,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	statement := lessonStatement(gate, because, detail)
	if statement == "" {
		return
	}
	// The seed is what makes the same lesson from two runs one fact rather than
	// two. It is the gate and the reason, not the detail, because the detail
	// carries file names and line numbers that differ between runs of the same
	// mistake.
	execution.storeLesson(ctx, scope,
		"run-lesson:"+gate+":"+strings.ToLower(strings.TrimSpace(because)),
		statement, "pipeline-stage-refusal/"+gate,
		gate+"\x00"+because+"\x00"+detail,
		traceOneLine(gate+": "+because, 512))
}

// recordFrontierLessons preserves each mechanically classified category in a
// combined repair batch. The aggregate gate remains useful for routing, while
// the categories are the reusable knowledge a later run can act on.
func (execution *AgentExecution) recordFrontierLessons(
	ctx context.Context,
	scope agentScope,
	aggregateGate, because, detail string,
	facts map[string]any,
) {
	for _, category := range repairCategoryNames(facts) {
		if category == aggregateGate {
			continue
		}
		execution.recordRunLesson(ctx, scope, category, because, detail)
	}
}

// recordToolLesson writes down a mistake a tool refused, as distinct from one a
// gate refused.
//
// Gates see a finished attempt; tools see the mistake as it is made, and some
// of the most repeated ones never reach a gate at all. Ladder rung 3 had two
// writes refused for wrapping Go source in markdown, a call left with the wrong
// number of arguments after a signature changed, and a use of strings with no
// import — four attempts spent on four things a sentence apiece would have
// prevented, none of which the gate vocabulary has a word for.
//
// Only recognised shapes are recorded. A lesson invented from arbitrary
// compiler output carries the file and line it happened at, so it never merges
// with the same mistake made elsewhere, and a lessons list that grows by one
// per failure is the context bloat that makes a run skip the section.
func (execution *AgentExecution) recordToolLesson(
	ctx context.Context,
	scope agentScope,
	output string,
) {
	if execution == nil || execution.repositories == nil {
		return
	}
	key, statement, recognised := toolLessonFor(output)
	if !recognised {
		return
	}
	execution.storeLesson(ctx, scope, "tool-lesson:"+key, statement,
		"agent-tool-refusal/"+key, output,
		traceOneLine("tool refusal: "+key, 512))
}

// toolLessonFor names the mistake behind a tool's output, if it is one this
// recognises.
func toolLessonFor(output string) (key, statement string, ok bool) {
	lower := strings.ToLower(output)
	for _, known := range toolFailureLessons {
		if strings.Contains(lower, known.marker) {
			return known.key, known.statement, true
		}
	}
	return "", "", false
}

// toolFailureLessons is the imperative behind each mistake a tool refuses.
//
// Ordered most specific first: a markdown-wrapped file also fails to compile,
// and telling a run to check its imports when what it actually did was paste a
// fenced block would send it looking in the wrong place.
var toolFailureLessons = []struct {
	marker    string
	key       string
	statement string
}{
	{"carries no context", "patch-context-drift",
		"Read the current complete target file immediately before patching it, " +
			"then copy exact surrounding lines into each hunk. Never invent line " +
			"numbers or submit a context-free patch."},
	{"does not match anything", "patch-context-drift",
		"Read the current complete target file immediately before patching it, " +
			"then copy exact surrounding lines into each hunk. Never invent line " +
			"numbers or submit a context-free patch."},
	{"does not parse as go", "unparsable-write",
		"Write a Go file's source exactly, with no prose, markdown fence, " +
			"diff marker or heading around it. The file is the file, not a " +
			"message about the file."},
	{"arguments in call to", "signature-drift",
		"When a function's signature changes, change every call to it in the " +
			"same edit. A caller left behind does not compile."},
	{"undefined:", "missing-import",
		"Add the import a new call needs in the same edit that introduces the " +
			"call, and remove one when its last use goes."},
	{"declared and not used", "unused-declaration",
		"Remove a variable in the same edit that removes its last use. Go " +
			"refuses to compile one that is left behind."},
}

// storeLesson records one statement as a project observation.
//
// It is recorded as an observation rather than a rule, with evidence strength
// fixed at none by the domain constructor, because one run failing one way is
// not yet a law about this project -- it is a thing that happened, which is
// exactly what the observation tier is for.
//
// The evidence source is the automated validation run, not the agent. A refusal
// is something the platform observed; the agent's own account of it would be
// self-report, which UpsertExtractedMemoryFact refuses outright and should.
func (execution *AgentExecution) storeLesson(
	ctx context.Context,
	scope agentScope,
	seed string,
	statement string,
	evidenceType string,
	evidenceText string,
	evidenceSummary string,
) {
	content, err := domain.NewObservationHypothesisContent(
		scope.repositoryID, statement)
	if err != nil {
		return
	}
	digest := sha256.Sum256([]byte(evidenceText))
	prior, priorFound, _ := execution.repositories.LatestProjectLessonKeyObservation(
		ctx, scope.projectID, evidenceType)
	outcome, upsertErr := execution.repositories.UpsertExtractedMemoryFact(ctx,
		storage.UpsertExtractedMemoryFact{
			ProjectID: scope.projectID,
			Content: domain.MemoryArtifactContent{
				Kind:                  domain.MemoryArtifactKindObservationHypothesis,
				ObservationHypothesis: &content,
			},
			DeterministicSeed: seed,
			Evidence: &storage.UpsertExtractedMemoryFactEvidence{
				Source:          domain.EvidenceSourceKindAutomatedValidationRun,
				TaskID:          scope.taskID,
				ContentHash:     hex.EncodeToString(digest[:]),
				EvidenceType:    evidenceType,
				SummaryRedacted: evidenceSummary,
			},
		})
	if upsertErr != nil {
		return
	}
	action := "created"
	if priorFound {
		action = "reconfirmed"
		if prior.MemoryRevision != outcome.RevisionID {
			action = "reformulated"
			if previous, previousErr := execution.repositories.GetMemoryArtifactRevision(
				ctx, prior.MemoryRevision); previousErr == nil && previous.Maturity.CanReachAuthority() {
				_, _ = execution.repositories.TransitionMemoryArtifactMaturity(ctx,
					storage.TransitionMemoryArtifactMaturity{
						RevisionID: prior.MemoryRevision, From: previous.Maturity,
						To:             domain.MaturityStateInvalidated,
						ReasonKind:     storage.MemoryArtifactInvalidationReasonBindingChanged,
						DetailRedacted: "the stable preventive classifier key now carries a revised formulation",
						IdempotencyKey: "lesson-reformulation:" + evidenceType + ":" + prior.MemoryRevision.String(),
					})
			}
		}
	}
	statementDigest := sha256.Sum256([]byte(strings.TrimSpace(statement)))
	observationID, idErr := domain.NewEvidenceID()
	if idErr != nil {
		return
	}
	_, _ = execution.repositories.RecordProjectLessonKeyObservation(ctx,
		storage.RecordProjectLessonKeyObservation{
			ID: observationID.String(), ProjectID: scope.projectID,
			LessonKey: evidenceType, MemoryRevision: outcome.RevisionID,
			ClassifierVersion: preventiveLessonClassifierVersion,
			StatementHash:     hex.EncodeToString(statementDigest[:]), TaskID: scope.taskID,
			Action: action,
		})
}

// lessonStatement renders one failure as a single thing to do differently.
//
// Sharp and atomic, not a narration. "An earlier run was sent back at the
// assembly gate because it did not compile" tells the next run nothing it can
// act on; "Compile the package before reporting the work finished" does. One
// lesson is one instruction, so two lessons cannot half-overlap into a
// paragraph nobody reads.
//
// Known failure shapes get a written rule. Anything else stays in the durable
// workflow log but is not promoted into the small preventive-memory index.
func lessonStatement(gate, because, detail string) string {
	gate = strings.TrimSpace(gate)
	because = strings.TrimSpace(because)
	if gate == "" || because == "" {
		return ""
	}
	if rule, known := sharpLessons[gate]; known {
		return rule
	}
	// The workflow ledger already retains an unknown refusal for diagnosis.
	// Do not copy arbitrary prose into the deliberately small project-memory
	// index: reusable preventive guidance requires an explicit deterministic
	// classifier above.
	return ""
}

// sharpLessons is the imperative each gate's refusal actually means.
//
// Keyed by gate rather than by the failure text, because the text carries file
// names and line numbers that differ between runs of the same mistake, and a
// lesson that differs per run is a lesson that never merges and fills the
// context with restatements of one idea.
var sharpLessons = map[string]string{
	"assembly": "Build the package before reporting the work finished. A run " +
		"that does not compile has produced nothing.",
	"acceptance": "Reproduce the acceptance examples exactly, byte for byte, " +
		"including spacing and the final line. Fix the program, never the " +
		"example.",
	"integration-tests": "Run the tests again after the last edit. A suite " +
		"result from before a write describes code that no longer exists.",
	"completeness": "Give every function a doc comment starting with its own " +
		"name, and a test that calls it by name.",
	"atom-case-synthesis": "Test the empty input, the single-element input " +
		"and the repeated-element input, not only the ordinary one.",
	"adversarial-review": "Never discard an error. A function that ignores " +
		"what a call returns hides the failure it was meant to report.",
	"failure-handling": "Propagate every operation error to the command boundary, " +
		"report it, exit nonzero, and test the failure path with an injected " +
		"failing dependency.",
	"path-coverage": "Treat an uncovered changed branch as an unverified claim: " +
		"add a discriminating test or retain a narrowly scoped proof that the " +
		"branch is unreachable.",
	"atom-mutation": "Strengthen tests around each surviving semantic mutation; " +
		"executing the line is insufficient when a deliberately wrong result " +
		"still passes.",
	"atom-property-tests": "State behavior over a varied input set and assert the " +
		"invariant for every case; a list of examples is closure evidence, not a " +
		"general property proof.",
	"atom-fuzz": "Keep a bounded fuzz target at every decoding boundary and turn " +
		"each reproducible minimized input into a permanent regression case.",
	"global-invariants": "Preserve declared capability and purity boundaries in " +
		"the implementation and test the boundary independently of happy-path output.",
	"atom-optimization": "Move loop-invariant compilation, sorting, and lookup " +
		"preparation outside hot loops only when their inputs are invariant; preserve " +
		"ordering, duplicate, error, and output semantics.",
	"atom-complexity": "Benchmark each scalable core across numeric input sizes " +
		"with setup outside the timer and allocations reported; structural labels do " +
		"not substitute for measured growth.",
}

// rankLessonsForRequirement puts the lessons most likely to matter to this
// request first.
//
// The match is deliberately fuzzy and deliberately cheap: shared meaningful
// words between the lesson and the requirement. A run asked to parse JSON
// should be shown what went wrong the last time something parsed JSON here
// before it is shown a lesson about doc comments, and neither this nor any
// available index can do better than word overlap without a model call, which
// is not worth making to sort a list of eight.
//
// Recency breaks ties rather than driving the order. Newest-first alone put
// whatever failed most recently in front of a run it may have nothing to do
// with, and a list a run learns to skip is worse than no list, because it
// costs context on every attempt and teaches the run to ignore the section.
//
// Lessons that share no words are kept, at the back. Several are general
// enough to apply to anything -- build before you claim to be finished, never
// discard an error -- and dropping them for scoring zero would lose exactly
// the ones that are always true.
func rankLessonsForRequirement(
	lessons []storage.ProjectLesson, requirement string,
) []storage.ProjectLesson {
	wanted := meaningfulWords(requirement)
	if len(wanted) == 0 || len(lessons) < 2 {
		return lessons
	}
	type scored struct {
		lesson storage.ProjectLesson
		score  int
		order  int
	}
	ranked := make([]scored, 0, len(lessons))
	for index, lesson := range lessons {
		overlap := 0
		for word := range meaningfulWords(lesson.Statement) {
			if wanted[word] {
				overlap++
			}
		}
		ranked = append(ranked, scored{lesson: lesson, score: overlap, order: index})
	}
	sort.SliceStable(ranked, func(first, second int) bool {
		if ranked[first].score != ranked[second].score {
			return ranked[first].score > ranked[second].score
		}
		return ranked[first].order < ranked[second].order
	})
	out := make([]storage.ProjectLesson, 0, len(ranked))
	for _, item := range ranked {
		out = append(out, item.lesson)
	}
	return out
}

// meaningfulWords reduces text to the words worth matching on.
//
// Short words and the handful that appear in every requirement carry no
// signal, and counting them would score every lesson equally, which is the
// same as not ranking at all.
func meaningfulWords(text string) map[string]bool {
	skip := map[string]bool{
		"the": true, "and": true, "that": true, "this": true, "with": true,
		"from": true, "into": true, "for": true, "not": true, "its": true,
		"which": true, "when": true, "what": true, "each": true, "every": true,
		"than": true, "then": true, "them": true, "they": true, "have": true,
		"has": true, "was": true, "are": true, "one": true, "run": true,
		"code": true, "test": true, "tests": true, "write": true,
	}
	words := map[string]bool{}
	for _, raw := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		if len(raw) < 4 || skip[raw] {
			continue
		}
		words[raw] = true
	}
	return words
}
