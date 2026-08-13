package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/pipeline"
)

func TestPipelineStageEvaluationCanonicalIdentityIsIdempotentAndImmutable(t *testing.T) {
	repositories, task := createTaskFixture(t, 18100)
	runID := newConfigurationTestRunID(t)
	if _, err := repositories.database.sql.ExecContext(t.Context(), `INSERT INTO runs (
		id, task_id, state, attempt, task_revision, idempotency_key,
		created_at_unix_micros, updated_at_unix_micros
	) VALUES (?, ?, 'running', 1, 0, 'pipeline-evaluation-run', 1, 1)`, runID, task.ID); err != nil {
		t.Fatal(err)
	}
	input := RecordPipelineStageEvaluation{
		RunID: runID, Stage: pipeline.StageAtomVerification,
		ProducedTreeSHA256: strings.Repeat("a", 64),
		VerifierID:         "go-test", VerifierVersion: "go1.26.5/v1",
		InputManifestJSON:     []byte(`{"packages":["./..."],"race":false}`),
		DependencyResultsJSON: []byte(`[{"id":"assembly","body_sha256":"` + strings.Repeat("b", 64) + `"}]`),
		BodyJSON:              []byte(`{"state":"satisfied","tests":12}`),
	}
	recorded, err := repositories.RecordPipelineStageEvaluation(t.Context(), input)
	if err != nil {
		t.Fatal(err)
	}
	reordered := input
	reordered.InputManifestJSON = []byte("{ \"race\" : false, \"packages\" : [\"./...\"] }")
	reordered.BodyJSON = []byte(`{"tests":12,"state":"satisfied"}`)
	retried, err := repositories.RecordPipelineStageEvaluation(t.Context(), reordered)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID != recorded.ID || retried.BodyJSON != recorded.BodyJSON ||
		retried.InputManifestJSON != recorded.InputManifestJSON {
		t.Fatalf("canonical retry drifted: first=%+v retry=%+v", recorded, retried)
	}
	if recorded.BodyJSON != `{"state":"satisfied","tests":12}` ||
		recorded.BodySHA256 != testTextSHA256(recorded.BodyJSON) ||
		recorded.InputManifestSHA256 != testTextSHA256(recorded.InputManifestJSON) ||
		recorded.DependencyResultsSHA256 != testTextSHA256(recorded.DependencyResultsJSON) {
		t.Fatalf("canonical bodies/hashes are not bound: %+v", recorded)
	}
	loaded, err := repositories.GetPipelineStageEvaluation(t.Context(), recorded.ID)
	if err != nil || loaded.ID != recorded.ID || loaded.BodySHA256 != recorded.BodySHA256 {
		t.Fatalf("loaded=%+v err=%v", loaded, err)
	}
	lookup := reordered
	lookup.BodyJSON = nil
	found, err := repositories.FindPipelineStageEvaluation(t.Context(), lookup)
	if err != nil || found.ID != recorded.ID || found.BodySHA256 != recorded.BodySHA256 {
		t.Fatalf("identity lookup=%+v err=%v", found, err)
	}
	drifted := input
	drifted.BodyJSON = []byte(`{"state":"failed","tests":12}`)
	if _, err := repositories.RecordPipelineStageEvaluation(t.Context(), drifted); !errors.Is(err, ErrConflict) {
		t.Fatalf("body drift error=%v, want conflict", err)
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE pipeline_stage_evaluations SET body_json = '{}' WHERE id = ?`, recorded.ID); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("immutable update error=%v", err)
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`DELETE FROM pipeline_stage_evaluations WHERE id = ?`, recorded.ID); err == nil || !strings.Contains(err.Error(), "immutable") {
		t.Fatalf("immutable delete error=%v", err)
	}
}

func testTextSHA256(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func TestPipelineStageEvaluationIdentityIncludesEveryEvaluationInput(t *testing.T) {
	repositories, task := createTaskFixture(t, 18200)
	runID := newConfigurationTestRunID(t)
	if _, err := repositories.database.sql.ExecContext(t.Context(), `INSERT INTO runs (
		id, task_id, state, attempt, task_revision, idempotency_key,
		created_at_unix_micros, updated_at_unix_micros
	) VALUES (?, ?, 'running', 1, 0, 'pipeline-evaluation-inputs', 1, 1)`, runID, task.ID); err != nil {
		t.Fatal(err)
	}
	base := RecordPipelineStageEvaluation{
		RunID: runID, Stage: pipeline.StageControlFlow,
		ProducedTreeSHA256: strings.Repeat("c", 64),
		VerifierID:         "control-flow", VerifierVersion: "v3",
		InputManifestJSON:     []byte(`{"functions":["run"]}`),
		DependencyResultsJSON: []byte(`[{"id":"control-tests","result":"satisfied"}]`),
		BodyJSON:              []byte(`{"result":"satisfied"}`),
	}
	first, err := repositories.RecordPipelineStageEvaluation(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	changed := []RecordPipelineStageEvaluation{}
	value := base
	value.ProducedTreeSHA256 = strings.Repeat("d", 64)
	changed = append(changed, value)
	value = base
	value.Stage = pipeline.StagePathCoverage
	changed = append(changed, value)
	value = base
	value.VerifierID = "control-flow-independent"
	changed = append(changed, value)
	value = base
	value.VerifierVersion = "v4"
	changed = append(changed, value)
	value = base
	value.InputManifestJSON = []byte(`{"functions":["main","run"]}`)
	changed = append(changed, value)
	value = base
	value.DependencyResultsJSON = []byte(`[{"id":"control-tests","result":"failed"}]`)
	changed = append(changed, value)
	for index, candidate := range changed {
		recorded, recordErr := repositories.RecordPipelineStageEvaluation(t.Context(), candidate)
		if recordErr != nil {
			t.Fatalf("changed identity %d: %v", index, recordErr)
		}
		if recorded.ID == first.ID {
			t.Fatalf("changed identity %d reused %s", index, first.ID)
		}
	}
}

func TestPipelineStageEvaluationRejectsAmbiguousOrMalformedCanonicalInputs(t *testing.T) {
	input := RecordPipelineStageEvaluation{
		RunID: newConfigurationTestRunID(t), Stage: pipeline.StageInstructions,
		ProducedTreeSHA256: strings.Repeat("e", 64), VerifierID: "fixture",
		VerifierVersion: "v1", InputManifestJSON: []byte(`{"a":1,"a":2}`),
		DependencyResultsJSON: []byte(`[]`), BodyJSON: []byte(`{}`),
	}
	repositories, _ := createTaskFixture(t, 18300)
	if _, err := repositories.RecordPipelineStageEvaluation(t.Context(), input); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("duplicate-key error=%v", err)
	}
	input.InputManifestJSON = []byte(`[]`)
	if _, err := repositories.RecordPipelineStageEvaluation(t.Context(), input); err == nil || !strings.Contains(err.Error(), "top-level") {
		t.Fatalf("manifest type error=%v", err)
	}
}

func TestPipelineStageEvaluationIdentityFramingAndNULRejectionPreventBoundaryCollisions(t *testing.T) {
	runID := newConfigurationTestRunID(t)
	base := RecordPipelineStageEvaluation{
		RunID: runID, Stage: pipeline.StageInstructions,
		ProducedTreeSHA256: strings.Repeat("f", 64),
		InputManifestJSON:  []byte(`{}`), DependencyResultsJSON: []byte(`[]`),
		BodyJSON: []byte(`{}`),
	}
	first := base
	first.VerifierID, first.VerifierVersion = "a", "b\x00c"
	second := base
	second.VerifierID, second.VerifierVersion = "a\x00b", "c"
	legacyFirst := strings.Join([]string{first.VerifierID, first.VerifierVersion}, "\x00")
	legacySecond := strings.Join([]string{second.VerifierID, second.VerifierVersion}, "\x00")
	if legacyFirst != legacySecond {
		t.Fatal("collision fixture does not collide under separator framing")
	}
	if evaluationIdentityHash(first, strings.Repeat("1", 64), strings.Repeat("2", 64)) ==
		evaluationIdentityHash(second, strings.Repeat("1", 64), strings.Repeat("2", 64)) {
		t.Fatal("length-framed identities collided across field boundaries")
	}
	repositories, _ := createTaskFixture(t, 18400)
	for index, candidate := range []RecordPipelineStageEvaluation{first, second} {
		if _, err := repositories.RecordPipelineStageEvaluation(t.Context(), candidate); err == nil ||
			!strings.Contains(err.Error(), "NUL") {
			t.Fatalf("NUL candidate %d error=%v", index, err)
		}
	}
}

func TestPipelineStageEvaluationReadsReauthenticateHashesAndExactIdentity(t *testing.T) {
	repositories, task := createTaskFixture(t, 18500)
	runID := newConfigurationTestRunID(t)
	if _, err := repositories.database.sql.ExecContext(t.Context(), `INSERT INTO runs (
		id, task_id, state, attempt, task_revision, idempotency_key,
		created_at_unix_micros, updated_at_unix_micros
	) VALUES (?, ?, 'running', 1, 0, 'pipeline-evaluation-corruption', 1, 1)`, runID, task.ID); err != nil {
		t.Fatal(err)
	}
	base := RecordPipelineStageEvaluation{
		RunID: runID, Stage: pipeline.StageControlFlow,
		ProducedTreeSHA256: strings.Repeat("6", 64),
		VerifierID:         "control-flow", VerifierVersion: "v3",
		InputManifestJSON:     []byte(`{"functions":["run"]}`),
		DependencyResultsJSON: []byte(`[]`), BodyJSON: []byte(`{"state":"satisfied"}`),
	}
	first, err := repositories.RecordPipelineStageEvaluation(t.Context(), base)
	if err != nil {
		t.Fatal(err)
	}
	secondInput := base
	secondInput.ProducedTreeSHA256 = strings.Repeat("7", 64)
	second, err := repositories.RecordPipelineStageEvaluation(t.Context(), secondInput)
	if err != nil {
		t.Fatal(err)
	}
	thirdInput := base
	thirdInput.ProducedTreeSHA256 = strings.Repeat("8", 64)
	third, err := repositories.RecordPipelineStageEvaluation(t.Context(), thirdInput)
	if err != nil {
		t.Fatal(err)
	}
	fourthInput := base
	fourthInput.ProducedTreeSHA256 = strings.Repeat("9", 64)
	fourth, err := repositories.RecordPipelineStageEvaluation(t.Context(), fourthInput)
	if err != nil {
		t.Fatal(err)
	}
	for _, trigger := range []string{
		"pipeline_stage_evaluations_immutable_update",
		"pipeline_stage_evaluations_immutable_delete",
	} {
		if _, err := repositories.database.sql.ExecContext(t.Context(), "DROP TRIGGER "+trigger); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE pipeline_stage_evaluations SET body_json = '{"state":"failed"}' WHERE id = ?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE pipeline_stage_evaluations SET verifier_version = 'v4' WHERE id = ?`, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE pipeline_stage_evaluations SET input_manifest_sha256 = ? WHERE id = ?`, strings.Repeat("0", 64), third.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.database.sql.ExecContext(t.Context(),
		`UPDATE pipeline_stage_evaluations SET dependency_results_json = '[ ]' WHERE id = ?`, fourth.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := repositories.GetPipelineStageEvaluation(t.Context(), first.ID); !errors.Is(err, ErrConflict) ||
		!strings.Contains(err.Error(), "body or hash") {
		t.Fatalf("body corruption error=%v", err)
	}
	if _, err := repositories.GetPipelineStageEvaluation(t.Context(), second.ID); !errors.Is(err, ErrConflict) ||
		!strings.Contains(err.Error(), "ID disagrees") {
		t.Fatalf("identity corruption error=%v", err)
	}
	if _, err := repositories.GetPipelineStageEvaluation(t.Context(), third.ID); !errors.Is(err, ErrConflict) ||
		!strings.Contains(err.Error(), "manifest canonical body or hash") {
		t.Fatalf("manifest hash corruption error=%v", err)
	}
	if _, err := repositories.GetPipelineStageEvaluation(t.Context(), fourth.ID); !errors.Is(err, ErrConflict) ||
		!strings.Contains(err.Error(), "dependency results canonical body or hash") {
		t.Fatalf("dependency canonical corruption error=%v", err)
	}
	lookup := base
	lookup.BodyJSON = nil
	if _, err := repositories.FindPipelineStageEvaluation(t.Context(), lookup); !errors.Is(err, ErrConflict) {
		t.Fatalf("find accepted corrupt stored evaluation: %v", err)
	}
}
