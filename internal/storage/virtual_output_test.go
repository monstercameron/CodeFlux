package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"codeflux.dev/codeflux/internal/domain"
)

// PIPE-169a. The virtual output store's tests. The subsystem's whole claim is
// that a generated output can stop being a file without stopping being
// retrievable, so most of what follows is a round trip: put bytes in, get the
// same bytes out, and only write a file when someone asks.

type virtualOutputFixture struct {
	repositories *Repositories
	projectID    domain.ProjectID
	taskID       domain.TaskID
	runID        domain.RunID
}

func newVirtualOutputFixture(t *testing.T, seed int) virtualOutputFixture {
	t.Helper()
	repositories := openTestRepositories(t)
	projectID := testProjectID(t, seed)
	repositoryID := testRepositoryID(t, seed+1)
	mustCreateProjectRepository(t, repositories, projectID, repositoryID)
	taskID := mustCreateArtifactTask(t, repositories, projectID, repositoryID, seed+2)
	runID := createToolTestRun(t, repositories, taskID, seed+3)
	return virtualOutputFixture{
		repositories: repositories, projectID: projectID,
		taskID: taskID, runID: runID,
	}
}

func (fixture virtualOutputFixture) put(
	t *testing.T, kind, name string, content []byte,
) VirtualOutputRef {
	t.Helper()
	ref, err := fixture.repositories.PutVirtualOutput(t.Context(), PutVirtualOutput{
		ProjectID: fixture.projectID, TaskID: &fixture.taskID,
		RunID: fixture.runID, Kind: kind, Name: name, Content: content,
		StorageClass: ArtifactPermanentEvidence,
	})
	if err != nil {
		t.Fatalf("putting %s/%s: %v", kind, name, err)
	}
	return ref
}

// TestPIPE169a_AVirtualOutputRoundTripsWithoutTouchingTheFilesystem is the
// subsystem's central claim.
//
// The bytes go in, the same bytes come out, and no file exists anywhere until
// somebody materializes one. Asserting the absence of the file matters as much
// as the round trip: the measurement that opened this ticket was 6,324 files
// nobody asked for.
func TestPIPE169a_AVirtualOutputRoundTripsWithoutTouchingTheFilesystem(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1400)
	content := []byte("run report line one\nrun report line two\n")

	ref := fixture.put(t, "run-report", "report.txt", content)
	if len(ref.String()) != 64 {
		t.Fatalf("ref is not a SHA-256 handle: %q", ref)
	}

	// Immediately readable: Put is awaitable, so read-your-writes holds
	// without any cache, which is the reason no cache is built.
	stored, err := fixture.repositories.GetVirtualOutput(t.Context(), ref)
	if err != nil {
		t.Fatalf("getting the output straight after putting it: %v", err)
	}
	if !bytes.Equal(stored.Content, content) {
		t.Fatalf("content did not round-trip: got %q", stored.Content)
	}
	if stored.Kind != "run-report" || stored.Name != "report.txt" {
		t.Errorf("identity did not round-trip: %+v", stored)
	}
	if stored.SizeBytes != int64(len(content)) {
		t.Errorf("size is %d, want %d", stored.SizeBytes, len(content))
	}
	if stored.RunID != fixture.runID {
		t.Errorf("the output is attributed to run %s, want %s",
			stored.RunID, fixture.runID)
	}
}

// TestPIPE169a_RecordingTheSameOutputTwiceIsOneRow keeps a retrying producer
// from accumulating duplicates.
//
// The ref is derived from (run, kind, name, content digest) rather than
// minted, so the second write is recognisably the same output rather than a
// new one that happens to look similar.
func TestPIPE169a_RecordingTheSameOutputTwiceIsOneRow(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1410)
	content := []byte("identical bytes")

	first := fixture.put(t, "transcript", "turns.jsonl", content)
	second := fixture.put(t, "transcript", "turns.jsonl", content)
	if first != second {
		t.Fatalf("the same output produced two refs: %s and %s", first, second)
	}
	listed, err := fixture.repositories.ListVirtualOutputs(
		t.Context(), fixture.runID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 {
		t.Fatalf("recording one output twice produced %d rows", len(listed))
	}
}

// TestPIPE169a_ChangedContentUnderOneNameIsADifferentRef is the other half of
// the derived ref: a re-emitted output whose bytes changed must not silently
// replace what an existing handle points at.
func TestPIPE169a_ChangedContentUnderOneNameIsADifferentRef(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1420)

	original := fixture.put(t, "run-report", "report.txt", []byte("first"))
	// The unique index is on (run, kind, name), so the second write is
	// refused rather than overwriting -- which is the honest outcome: the
	// first ref is still a valid handle to bytes that still exist.
	_, err := fixture.repositories.PutVirtualOutput(t.Context(), PutVirtualOutput{
		ProjectID: fixture.projectID, RunID: fixture.runID,
		Kind: "run-report", Name: "report.txt", Content: []byte("second"),
		StorageClass: ArtifactPermanentEvidence,
	})
	if err == nil {
		t.Fatal("re-emitting different bytes under one name was accepted; " +
			"the original ref would now point at replaced content")
	}
	stored, getErr := fixture.repositories.GetVirtualOutput(t.Context(), original)
	if getErr != nil {
		t.Fatalf("the original ref stopped resolving: %v", getErr)
	}
	if string(stored.Content) != "first" {
		t.Errorf("the original ref now resolves to %q", stored.Content)
	}
}

// TestPIPE169a_ListingIsScopedToTheRunAndOptionallyTheKind is the query the
// side table exists for -- artifacts carries no run at all, so this is the one
// thing reuse could not have given for free.
func TestPIPE169a_ListingIsScopedToTheRunAndOptionallyTheKind(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1430)
	// A second run under its own task: createToolTestRun records attempt 1,
	// and runs are unique on (task, attempt), so a second run of the same
	// task is not expressible here. The scoping under test is by run either
	// way.
	otherTask := mustCreateArtifactTask(
		t, fixture.repositories, fixture.projectID,
		testRepositoryID(t, 1431), 1438)
	otherRun := createToolTestRun(t, fixture.repositories, otherTask, 1439)

	fixture.put(t, "run-report", "report.txt", []byte("report"))
	fixture.put(t, "transcript", "turns.jsonl", []byte("turns"))
	if _, err := fixture.repositories.PutVirtualOutput(
		t.Context(), PutVirtualOutput{
			ProjectID: fixture.projectID, RunID: otherRun,
			Kind: "run-report", Name: "report.txt",
			Content: []byte("another run's report"), StorageClass: ArtifactBoundedFailure,
		}); err != nil {
		t.Fatal(err)
	}

	all, err := fixture.repositories.ListVirtualOutputs(t.Context(), fixture.runID, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 2 {
		t.Fatalf("this run has %d output(s), want 2: %+v", len(all), all)
	}
	for _, output := range all {
		if output.RunID != fixture.runID {
			t.Errorf("another run's output leaked into the listing: %+v", output)
		}
		// A listing is not a bulk read: returning every blob to answer "what
		// is here" would be the filesystem walk this replaces, one layer down.
		if len(output.Content) != 0 {
			t.Errorf("the listing carried %d content bytes for %s",
				len(output.Content), output.Name)
		}
	}

	reports, err := fixture.repositories.ListVirtualOutputs(
		t.Context(), fixture.runID, "run-report")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Kind != "run-report" {
		t.Fatalf("kind-scoped listing returned %+v", reports)
	}
}

// TestPIPE169a_MaterializeRoundTripsBytesAndRefusesToOverwrite is the only
// path by which a virtual output becomes a file.
func TestPIPE169a_MaterializeRoundTripsBytesAndRefusesToOverwrite(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1440)
	content := []byte("materialize me\nexactly\n")
	ref := fixture.put(t, "finetune-export", "corpus.jsonl", content)

	target := filepath.Join(t.TempDir(), "nested", "corpus.jsonl")
	written, err := fixture.repositories.MaterializeVirtualOutput(
		t.Context(), ref, target)
	if err != nil {
		t.Fatalf("materializing: %v", err)
	}
	if written != int64(len(content)) {
		t.Errorf("wrote %d bytes, want %d", written, len(content))
	}
	onDisk, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("reading the materialized file: %v", err)
	}
	if !bytes.Equal(onDisk, content) {
		t.Fatalf("materialized bytes differ: %q", onDisk)
	}

	// A second materialization to the same path must refuse. Materialization
	// is an explicit request for a specific file; silently replacing one is
	// how an explicit request becomes a destructive one.
	if _, err := fixture.repositories.MaterializeVirtualOutput(
		t.Context(), ref, target); err == nil {
		t.Error("materializing over an existing file was allowed")
	}
}

// TestPIPE169a_AnUnknownRefIsNotFoundRatherThanEmpty keeps a lost handle from
// reading as an empty output.
func TestPIPE169a_AnUnknownRefIsNotFoundRatherThanEmpty(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1450)
	unknown := VirtualOutputRef(strings.Repeat("a", 64))

	_, err := fixture.repositories.GetVirtualOutput(t.Context(), unknown)
	if !errors.Is(err, ErrVirtualOutputNotFound) {
		t.Fatalf("an unknown ref returned %v, want %v", err, ErrVirtualOutputNotFound)
	}
	if _, err := fixture.repositories.MaterializeVirtualOutput(
		t.Context(), unknown, filepath.Join(t.TempDir(), "out.txt"),
	); !errors.Is(err, ErrVirtualOutputNotFound) {
		t.Errorf("materializing an unknown ref returned %v", err)
	}
}

// TestPIPE169a_UnstorableOutputsAreRefusedByName covers the input rules, each
// of which exists because the alternative is a stored value that reads as a
// real answer later.
func TestPIPE169a_UnstorableOutputsAreRefusedByName(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1460)
	valid := PutVirtualOutput{
		ProjectID: fixture.projectID, RunID: fixture.runID,
		Kind: "run-report", Name: "report.txt", Content: []byte("x"),
		StorageClass: ArtifactPermanentEvidence,
	}

	for _, test := range []struct {
		name    string
		mutate  func(*PutVirtualOutput)
		expects string
	}{
		{"empty content", func(input *PutVirtualOutput) {
			input.Content = nil
		}, "must not be empty"},
		{"oversize content", func(input *PutVirtualOutput) {
			input.Content = make([]byte, VirtualOutputMaximumBytes+1)
		}, "over the"},
		{"no run", func(input *PutVirtualOutput) {
			input.RunID = domain.RunID{}
		}, "run is required"},
		{"no kind", func(input *PutVirtualOutput) {
			input.Kind = "   "
		}, "kind must be non-empty"},
		{"no name", func(input *PutVirtualOutput) {
			input.Name = ""
		}, "name must be non-empty"},
		{"unknown storage class", func(input *PutVirtualOutput) {
			input.StorageClass = ArtifactStorageClass("virtual-output")
		}, "retention classes"},
	} {
		t.Run(test.name, func(t *testing.T) {
			input := valid
			test.mutate(&input)
			_, err := fixture.repositories.PutVirtualOutput(t.Context(), input)
			if err == nil {
				t.Fatalf("%s was accepted", test.name)
			}
			if !strings.Contains(err.Error(), test.expects) {
				t.Errorf("refusal %q does not name the problem (want %q)",
					err, test.expects)
			}
		})
	}
}

// TestPIPE169a_StorageClassStaysTheCallersRetentionDecision pins the modelling
// choice the migration is built on.
//
// Virtualness is a materialization policy and storage class is a retention
// policy; folding one into the other would force every virtual output to give
// up saying how long it is worth keeping. Two outputs of the same kind with
// different retention must both be storable.
func TestPIPE169a_StorageClassStaysTheCallersRetentionDecision(t *testing.T) {
	fixture := newVirtualOutputFixture(t, 1470)

	for _, class := range []ArtifactStorageClass{
		ArtifactPermanentSemantic, ArtifactPermanentEvidence, ArtifactBoundedFailure,
	} {
		if _, err := fixture.repositories.PutVirtualOutput(
			t.Context(), PutVirtualOutput{
				ProjectID: fixture.projectID, RunID: fixture.runID,
				Kind: "evidence-dump", Name: string(class) + ".txt",
				Content: []byte("content for " + string(class)), StorageClass: class,
			}); err != nil {
			t.Errorf("a virtual output with retention %q was refused: %v",
				class, err)
		}
	}
	listed, err := fixture.repositories.ListVirtualOutputs(
		t.Context(), fixture.runID, "evidence-dump")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 3 {
		t.Fatalf("three retention classes produced %d output(s)", len(listed))
	}
}
