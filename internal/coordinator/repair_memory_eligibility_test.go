package coordinator

import (
	"slices"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
	"codeflux.dev/codeflux/internal/pipeline"
	"codeflux.dev/codeflux/internal/repair"
	"codeflux.dev/codeflux/internal/storage"
)

func repairMemoryTestRequest(gateFailures uint64) RepairMemoryEligibilityRequest {
	surfaces, _ := repair.NewSurfaceSet(repair.Surface{Kind: repair.SurfaceFile, Name: "main.go"})
	episodeID, _ := domain.ParseEpisodeID("epi_018f0c12-3456-7abc-8def-0123456789ab")
	return RepairMemoryEligibilityRequest{
		ProjectID: "project-1", RelevantSurfaces: surfaces,
		SendBackGate: pipeline.StageNameAdversarial, GateFailureCount: gateFailures, EpisodeID: episodeID,
	}
}

func admissibleRepairMemoryCandidate() RepairMemoryCandidate {
	return RepairMemoryCandidate{
		CandidateID: "candidate-1", RevisionID: "revision-1", ContentHash: strings.Repeat("a", 64),
		ArtifactProjectID: "project-1", Kind: domain.MemoryArtifactKindAdvisoryPattern, IndexedGate: pipeline.StageNameAdversarial,
	}
}

// TestPIPE145akDecideRepairMemoryEligibilityRefusesEveryInadmissibleSource
// proves DecideRepairMemoryEligibility refuses each disqualifying condition
// independently, per the ticket's own Verify clause: "candidate/quarantined/
// foreign/stale memory is refused". A candidate admissible on every OTHER
// axis must still be refused the moment exactly one axis fails.
func TestPIPE145akDecideRepairMemoryEligibilityRefusesEveryInadmissibleSource(t *testing.T) {
	request := repairMemoryTestRequest(2)

	t.Run("authority-bearing kind never reaches repair context", func(t *testing.T) {
		candidate := admissibleRepairMemoryCandidate()
		candidate.Kind = domain.MemoryArtifactKindRepositoryFact
		decision := DecideRepairMemoryEligibility(candidate, request)
		if decision.Admit {
			t.Fatal("non-advisory-pattern memory admitted into repair context")
		}
		if !strings.Contains(decision.Reason, "advisory-pattern") {
			t.Fatalf("reason = %q, want it to name the kind restriction", decision.Reason)
		}
	})

	t.Run("foreign project is refused", func(t *testing.T) {
		candidate := admissibleRepairMemoryCandidate()
		candidate.ArtifactProjectID = "another-project"
		decision := DecideRepairMemoryEligibility(candidate, request)
		if decision.Admit {
			t.Fatal("cross-project memory admitted into repair context")
		}
	})

	t.Run("empty project on either side is refused, not treated as a wildcard match", func(t *testing.T) {
		candidate := admissibleRepairMemoryCandidate()
		candidate.ArtifactProjectID = ""
		if DecideRepairMemoryEligibility(candidate, request).Admit {
			t.Fatal("candidate with empty project ID admitted")
		}
		emptyRequest := request
		emptyRequest.ProjectID = ""
		if DecideRepairMemoryEligibility(admissibleRepairMemoryCandidate(), emptyRequest).Admit {
			t.Fatal("empty request project ID treated as matching every candidate")
		}
	})

	t.Run("wrong indexed gate is refused (MEM-018)", func(t *testing.T) {
		candidate := admissibleRepairMemoryCandidate()
		candidate.IndexedGate = pipeline.StageNameAssembly
		decision := DecideRepairMemoryEligibility(candidate, request)
		if decision.Admit {
			t.Fatal("pattern indexed under a different gate admitted through this send-back")
		}
	})

	t.Run("gate that has not failed yet is refused -- the clean arm (MEM-018)", func(t *testing.T) {
		decision := DecideRepairMemoryEligibility(admissibleRepairMemoryCandidate(), repairMemoryTestRequest(0))
		if decision.Admit {
			t.Fatal("advisory admitted before its gate ever failed in this run")
		}
	})

	t.Run("gate's first failure is still the clean arm and stays refused (MEM-018)", func(t *testing.T) {
		decision := DecideRepairMemoryEligibility(admissibleRepairMemoryCandidate(), repairMemoryTestRequest(1))
		if decision.Admit {
			t.Fatal("advisory admitted on the gate's first failure, contaminating the clean arm")
		}
	})

	t.Run("stale gate name that is not model-bearing is refused", func(t *testing.T) {
		candidate := admissibleRepairMemoryCandidate()
		candidate.IndexedGate = "quarantined-nonexistent-gate"
		if DecideRepairMemoryEligibility(candidate, request).Admit {
			t.Fatal("candidate indexed under an unrecognised gate was admitted")
		}
	})
}

// TestPIPE145akDecideRepairMemoryEligibilityAdmitsWhenEveryAxisAgrees is the
// happy path: same project, advisory-pattern kind, indexed gate matches the
// send-back gate, and that gate has already failed more than once in this
// run.
func TestPIPE145akDecideRepairMemoryEligibilityAdmitsWhenEveryAxisAgrees(t *testing.T) {
	decision := DecideRepairMemoryEligibility(admissibleRepairMemoryCandidate(), repairMemoryTestRequest(3))
	if !decision.Admit {
		t.Fatalf("admissible candidate refused: %s", decision.Reason)
	}
}

// TestPIPE145akEligibleRepairMemoryContextExcludesRefusedRatherThanFlagging
// is the failure mode the ticket names directly: repair context must never
// quietly carry memory that was never eligible. A refused candidate must be
// entirely absent from the output, not present with Eligible=false.
func TestPIPE145akEligibleRepairMemoryContextExcludesRefusedRatherThanFlagging(t *testing.T) {
	request := repairMemoryTestRequest(2)
	admissible := admissibleRepairMemoryCandidate()
	foreign := admissibleRepairMemoryCandidate()
	foreign.CandidateID, foreign.ArtifactProjectID = "candidate-foreign", "another-project"
	authorityBearing := admissibleRepairMemoryCandidate()
	authorityBearing.CandidateID, authorityBearing.Kind = "candidate-authority", domain.MemoryArtifactKindRepositoryFact

	admitted, refused := EligibleRepairMemoryContext([]RepairMemoryCandidate{admissible, foreign, authorityBearing}, request)
	if refused != 2 {
		t.Fatalf("refused = %d, want 2", refused)
	}
	if len(admitted) != 1 || admitted[0].ID != "candidate-1" {
		t.Fatalf("admitted = %+v, want exactly candidate-1", admitted)
	}
	for _, item := range admitted {
		if !item.Eligible || !item.AdvisoryOnly {
			t.Fatalf("admitted item not marked eligible/advisory: %+v", item)
		}
		if item.ExposureID == "" {
			t.Fatal("admitted item carries no exposure ID")
		}
	}
	// Neither refused candidate's ID appears anywhere in the admitted set --
	// proving exclusion, not a flag a downstream reader could ignore.
	for _, id := range []string{"candidate-foreign", "candidate-authority"} {
		if slices.ContainsFunc(admitted, func(item repair.MemoryContext) bool { return item.ID == id }) {
			t.Fatalf("refused candidate %s leaked into the admitted set", id)
		}
	}
}

// TestPIPE145akEligibleMemoryComposesEndToEndWithSlicePatchContext proves the
// seam actually closes the loop this ticket exists to close: feeding
// EligibleRepairMemoryContext's output straight into
// repair.ContextInput.Memory and calling repair.SlicePatchContext succeeds
// and the admitted memory reaches the prompt projection -- context.go's own
// eligibility check has a real, correctly-shaped producer to consume from
// now, not just a hand-built test fixture.
func TestPIPE145akEligibleMemoryComposesEndToEndWithSlicePatchContext(t *testing.T) {
	request := repairMemoryTestRequest(2)
	admitted, refused := EligibleRepairMemoryContext([]RepairMemoryCandidate{admissibleRepairMemoryCandidate()}, request)
	if refused != 0 || len(admitted) != 1 {
		t.Fatalf("admitted=%+v refused=%d", admitted, refused)
	}

	surface := repair.Surface{Kind: repair.SurfaceFile, Name: "main.go"}
	set, _ := repair.NewSurfaceSet(surface)
	base := strings.Repeat("b", 64)
	input := repair.ContextInput{
		ProjectID: "project-1", BaseHash: base,
		Findings: []repair.Finding{{ID: "BAD-1", AffectedSurfaces: []repair.Surface{surface}}},
		Allowed:  set, Memory: admitted,
	}
	projection, err := repair.SlicePatchContext(input)
	if err != nil {
		t.Fatalf("eligible memory this seam admitted was refused by SlicePatchContext: %v", err)
	}
	if !slices.Equal(projection.Prompt.MEMORYRelevant, []string{"candidate-1@revision-1"}) {
		t.Fatalf("prompt memory = %v, want the admitted candidate", projection.Prompt.MEMORYRelevant)
	}
	if len(projection.Prompt.MemoryExposureIDs) != 1 || projection.Prompt.MemoryExposureIDs[0] != admitted[0].ExposureID {
		t.Fatalf("prompt exposure IDs = %v", projection.Prompt.MemoryExposureIDs)
	}
}

// TestPIPE145akRepairMemoryExposureIDIsDeterministicAndDistinguishesIdentity
// backs PIPE-145al's dependency on this ID being stable: the same
// episode/candidate pair must always produce the same ID, and either input
// changing must change it.
func TestPIPE145akRepairMemoryExposureIDIsDeterministicAndDistinguishesIdentity(t *testing.T) {
	episodeA, _ := domain.ParseEpisodeID("epi_018f0c12-3456-7abc-8def-0123456789ab")
	episodeB, _ := domain.ParseEpisodeID("epi_018f0c12-3456-7abc-8def-0123456789ac")
	first := RepairMemoryExposureID(episodeA, "candidate-1")
	second := RepairMemoryExposureID(episodeA, "candidate-1")
	if first != second {
		t.Fatalf("exposure ID not deterministic: %q vs %q", first, second)
	}
	if RepairMemoryExposureID(episodeA, "candidate-2") == first {
		t.Fatal("different candidate produced the same exposure ID")
	}
	if RepairMemoryExposureID(episodeB, "candidate-1") == first {
		t.Fatal("different episode produced the same exposure ID")
	}
}

// -----------------------------------------------------------------------
// Real-SQLite proof for the storage-composing half.

func mustCreateAdvisoryPatternMemoryFixture(
	t *testing.T, repositories *storage.Repositories, projectID domain.ProjectID, repositoryID domain.RepositoryID, taskID domain.TaskID, indexedGate string,
) (domain.MemoryArtifactID, domain.MemoryArtifactRevisionID, string) {
	t.Helper()
	ctx := t.Context()
	artifactID, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	revisionID, err := domain.NewMemoryArtifactRevisionID()
	if err != nil {
		t.Fatal(err)
	}
	origin, err := domain.NewMemoryArtifactID()
	if err != nil {
		t.Fatal(err)
	}
	content, err := domain.NewAdvisoryPatternMemoryContent(domain.AdvisoryPatternContent{
		Repository: repositoryID, IndexedGate: indexedGate,
		StatementRedacted: "prefer returning a typed error over panicking (PIPE-145ak fixture)",
		OriginHypothesis:  origin, PromotedVia: domain.AdvisoryPatternPromotedByCorroboration,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.CreateMemoryArtifact(ctx, storage.CreateMemoryArtifact{
		ArtifactID: artifactID, RevisionID: revisionID, ProjectID: projectID,
		Content: content, IdempotencyKey: revisionID.String(),
	}); err != nil {
		t.Fatal(err)
	}
	mustPromoteFixtureArtifactToValidated(t, repositories, taskID, revisionID)

	queryID := "pipe145ak-query-" + taskID.String()
	if err := repositories.CreateMemoryRetrievalQuery(ctx, storage.CreateMemoryRetrievalQuery{
		ID: queryID, ProjectID: projectID, TaskID: &taskID, FingerprintSchemaVersion: 1,
		QueryKind: storage.RetrievalQueryExactIdentity,
	}); err != nil {
		t.Fatal(err)
	}
	candidateID := "pipe145ak-candidate-" + taskID.String()
	if err := repositories.CreateMemoryRetrievalCandidate(ctx, storage.CreateMemoryRetrievalCandidate{
		ID: candidateID, QueryID: queryID, RevisionID: revisionID,
		Rank: 1, Channels: []storage.MemoryRetrievalCandidateSource{storage.RetrievalCandidateExactMatch},
	}); err != nil {
		t.Fatal(err)
	}
	return artifactID, revisionID, candidateID
}

// TestPIPE145akLoadEligibleRepairMemoryCandidatesResolvesRealArtifacts is
// the real-SQLite proof for LoadEligibleRepairMemoryCandidates: a durable,
// eligible, advisory-pattern artifact round-trips into the resolved
// RepairMemoryCandidate shape DecideRepairMemoryEligibility needs, with its
// real content hash, project, kind, and indexed gate -- not a caller-typed
// literal.
func TestPIPE145akLoadEligibleRepairMemoryCandidatesResolvesRealArtifacts(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)

	_, revisionID, candidateID := mustCreateAdvisoryPatternMemoryFixture(t, repositories, projectID, repositoryID, taskID, pipeline.StageNameAdversarial)

	candidates, err := LoadEligibleRepairMemoryCandidates(t.Context(), repositories, taskID)
	if err != nil {
		t.Fatal(err)
	}
	index := slices.IndexFunc(candidates, func(c RepairMemoryCandidate) bool { return c.CandidateID == candidateID })
	if index < 0 {
		t.Fatalf("fixture candidate missing from resolved set: %+v", candidates)
	}
	resolved := candidates[index]
	if resolved.RevisionID != revisionID.String() {
		t.Fatalf("revision ID = %q, want %q", resolved.RevisionID, revisionID.String())
	}
	if resolved.ArtifactProjectID != projectID.String() {
		t.Fatalf("artifact project = %q, want %q", resolved.ArtifactProjectID, projectID.String())
	}
	if resolved.Kind != domain.MemoryArtifactKindAdvisoryPattern {
		t.Fatalf("kind = %q, want advisory-pattern", resolved.Kind)
	}
	if resolved.IndexedGate != pipeline.StageNameAdversarial {
		t.Fatalf("indexed gate = %q, want %q", resolved.IndexedGate, pipeline.StageNameAdversarial)
	}
	if len(resolved.ContentHash) != 64 {
		t.Fatalf("content hash = %q, want a 64-char sha256", resolved.ContentHash)
	}

	// End to end: this resolved candidate, run through the eligibility
	// decision for a matching send-back, is admitted -- and refused for a
	// project it does not belong to.
	request := RepairMemoryEligibilityRequest{
		ProjectID: projectID.String(), SendBackGate: pipeline.StageNameAdversarial, GateFailureCount: 2,
	}
	if decision := DecideRepairMemoryEligibility(resolved, request); !decision.Admit {
		t.Fatalf("real resolved candidate refused: %s", decision.Reason)
	}
	foreignRequest := request
	foreignRequest.ProjectID = "some-other-project"
	if decision := DecideRepairMemoryEligibility(resolved, foreignRequest); decision.Admit {
		t.Fatal("real resolved candidate admitted into a foreign project's repair context")
	}
}

// TestPIPE145akRecordEligibleRepairMemoryExposureWritesTheMEM033Relation
// proves the exposure half: an admitted candidate's exposure to the episode
// it was shown to is durably recorded (MEM-033), the same guarantee
// eligible_memory_preflight.go's loadEligibleMemoryPreflight already gives
// the general run.
func TestPIPE145akRecordEligibleRepairMemoryExposureWritesTheMEM033Relation(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	projectID, repositoryID := mustCreateForecastFixtureProjectAndRepository(t, repositories)
	taskID, err := domain.NewTaskID()
	if err != nil {
		t.Fatal(err)
	}
	mustCreateForecastFixtureTask(t, repositories, projectID, repositoryID, taskID)
	artifactID, revisionID, _ := mustCreateAdvisoryPatternMemoryFixture(t, repositories, projectID, repositoryID, taskID, pipeline.StageNameAdversarial)
	episode := mustOpenExposureEpisode(t, repositories, projectID, repositoryID, taskID, 145021)

	admitted := []repair.MemoryContext{{
		ID: "candidate-x", RevisionID: revisionID.String(), Hash: strings.Repeat("a", 64),
		ExposureID: RepairMemoryExposureID(episode.ID, "candidate-x"), ProjectID: projectID.String(),
		Eligible: true, AdvisoryOnly: true,
	}}

	if failures := RecordEligibleRepairMemoryExposure(t.Context(), repositories, admitted, episode.ID); failures != 0 {
		t.Fatalf("exposure failures = %d, want 0", failures)
	}

	lineage, err := repositories.GetMemoryArtifactLineage(t.Context(), artifactID)
	if err != nil {
		t.Fatal(err)
	}
	if len(lineage.SupportingEpisodes) != 1 || lineage.SupportingEpisodes[0] != episode.ID {
		t.Fatalf("exposure not recorded: SupportingEpisodes = %v, want [%v]", lineage.SupportingEpisodes, episode.ID)
	}
}

// TestPIPE145akRecordEligibleRepairMemoryExposureZeroEpisodeCountsAsFailure
// mirrors loadEligibleMemoryPreflight's own zero-episode handling in
// reverse: unlike presentation (which must still show memory with nothing to
// attribute to), an exposure record with no episode to attach to cannot
// honestly be written, so every admitted item counts as an unrecorded
// exposure rather than silently succeeding.
func TestPIPE145akRecordEligibleRepairMemoryExposureZeroEpisodeCountsAsFailure(t *testing.T) {
	repositories, _ := mustOpenRetrievalRepositories(t)
	admitted := []repair.MemoryContext{
		{ID: "a", RevisionID: "revision-1"}, {ID: "b", RevisionID: "revision-2"},
	}
	if failures := RecordEligibleRepairMemoryExposure(t.Context(), repositories, admitted, domain.EpisodeID{}); failures != 2 {
		t.Fatalf("failures = %d, want 2 (one per admitted item, zero episode)", failures)
	}
}
