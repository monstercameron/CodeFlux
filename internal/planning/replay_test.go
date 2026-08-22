package planning

import (
	"errors"
	"math/rand"
	"testing"
)

func replayFixtureHeader(graph Graph) GraphReplayHeader {
	return GraphReplayHeader{
		SchemaVersion: graph.SchemaVersion, ID: graph.ID,
		RepositoryRevision: graph.RepositoryRevision, RequirementRevision: graph.RequirementRevision,
		MaxPhaseNodes: graph.MaxPhaseNodes,
	}
}

// TestPIPE139ct_EveryRecordKindRoundTripsAndReplaysDeterministically covers
// the ticket's Verify clause directly: every record type this ledger
// carries round-trips, and replay reconstructs the same frontier the
// original run had, even when two records share a recorded timestamp.
func TestPIPE139ct_EveryRecordKindRoundTripsAndReplaysDeterministically(t *testing.T) {
	original := validPlanningGraph()
	records, err := DecomposeGraph(original)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}

	seenKinds := map[RecordKind]bool{}
	for i := range records {
		// Every record shares ONE recorded timestamp: this is the "equal
		// timestamps" fixture the ticket's Verify clause names.
		// SequenceNo, already assigned in causal order by DecomposeGraph,
		// is the only thing left to break the tie.
		records[i].RecordedAtUnixMicros = 1_700_000_000_000_000
		seenKinds[records[i].Kind] = true
	}
	for _, kind := range []RecordKind{
		RecordPlanningProfile, RecordPhaseArtifact, RecordGraphEdge,
		RecordObligationFrontier, RecordObligationDisposition,
	} {
		if !seenKinds[kind] {
			t.Errorf("fixture graph produced no %q record; round trip does not cover it", kind)
		}
	}

	header := replayFixtureHeader(original)
	replayed, err := ReplayFrontier(header, records)
	if err != nil {
		t.Fatalf("ReplayFrontier: %v", err)
	}

	wantJSON, err := original.CanonicalJSON()
	if err != nil {
		t.Fatalf("original.CanonicalJSON: %v", err)
	}
	gotJSON, err := replayed.CanonicalJSON()
	if err != nil {
		t.Fatalf("replayed.CanonicalJSON: %v", err)
	}
	if string(gotJSON) != string(wantJSON) {
		t.Fatalf("replayed frontier differs from the original:\n got:  %s\n want: %s", gotJSON, wantJSON)
	}

	// Determinism under equal timestamps: replay from a shuffled physical
	// order (simulating a storage read that does not preserve insertion
	// order) some number of times and confirm every replay lands on the
	// exact same canonical bytes -- the sequence-number tie-break, not
	// argument order, decides the result.
	source := rand.New(rand.NewSource(139139))
	for attempt := 0; attempt < 5; attempt++ {
		shuffled := append([]PlanningRecord(nil), records...)
		source.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		replayedAgain, err := ReplayFrontier(header, shuffled)
		if err != nil {
			t.Fatalf("attempt %d: ReplayFrontier: %v", attempt, err)
		}
		gotAgain, err := replayedAgain.CanonicalJSON()
		if err != nil {
			t.Fatalf("attempt %d: CanonicalJSON: %v", attempt, err)
		}
		if string(gotAgain) != string(wantJSON) {
			t.Fatalf("attempt %d: shuffled replay is not deterministic:\n got:  %s\n want: %s", attempt, gotAgain, wantJSON)
		}
	}
}

func TestPIPE139ct_UnknownRecordKindFailsClosed(t *testing.T) {
	original := validPlanningGraph()
	records, err := DecomposeGraph(original)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}
	records = append(records, PlanningRecord{
		Kind:       RecordKind("some-future-kind-nobody-registered"),
		SequenceNo: uint64(len(records)) + 1, PayloadJSON: []byte(`{}`),
	})

	_, err = ReplayFrontier(replayFixtureHeader(original), records)
	if !errors.Is(err, ErrUnknownRecordKind) {
		t.Fatalf("error = %v, want ErrUnknownRecordKind", err)
	}
}

func TestPIPE139ct_DuplicateSequenceNoFailsClosed(t *testing.T) {
	original := validPlanningGraph()
	records, err := DecomposeGraph(original)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}
	if len(records) < 2 {
		t.Fatalf("fixture graph decomposed into only %d records", len(records))
	}
	records[1].SequenceNo = records[0].SequenceNo

	_, err = ReplayFrontier(replayFixtureHeader(original), records)
	if !errors.Is(err, ErrDuplicateSequenceNo) {
		t.Fatalf("error = %v, want ErrDuplicateSequenceNo", err)
	}
}

// TestPIPE139ct_StaleReplayFailsClosed feeds ReplayFrontier a record batch
// that individually decodes fine but, once folded, is not a graph any run
// could actually have produced: an interface artifact grounded in an
// intent artifact the batch never included. Replay must refuse the whole
// batch, not return the partial frontier it could parse.
func TestPIPE139ct_StaleReplayFailsClosed(t *testing.T) {
	original := validPlanningGraph()
	records, err := DecomposeGraph(original)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}
	var pruned []PlanningRecord
	for _, record := range records {
		if record.Kind == RecordPhaseArtifact {
			continue // drop every artifact, including n-intent
		}
		pruned = append(pruned, record)
	}

	_, err = ReplayFrontier(replayFixtureHeader(original), pruned)
	if err == nil {
		t.Fatal("expected a stale/inconsistent replay to fail closed")
	}
}

func TestPIPE139ct_InvalidHeaderFailsClosed(t *testing.T) {
	_, err := ReplayFrontier(GraphReplayHeader{}, nil)
	if !errors.Is(err, ErrReplayHeaderInvalid) {
		t.Fatalf("error = %v, want ErrReplayHeaderInvalid", err)
	}
}

func TestPIPE139ct_RecordPayloadDecodeFailureFailsClosed(t *testing.T) {
	original := validPlanningGraph()
	records, err := DecomposeGraph(original)
	if err != nil {
		t.Fatalf("DecomposeGraph: %v", err)
	}
	records[0].PayloadJSON = []byte(`{not valid json`)

	_, err = ReplayFrontier(replayFixtureHeader(original), records)
	if !errors.Is(err, ErrRecordDecodeFailed) {
		t.Fatalf("error = %v, want ErrRecordDecodeFailed", err)
	}
}
