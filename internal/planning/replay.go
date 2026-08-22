package planning

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
)

// RecordKind is the closed vocabulary PIPE-139ct's append-only planning
// ledger replays. Six of the ticket's eight named record types round-trip
// here because they are exactly Graph's own field types: planning profile,
// phase artifact (Node), graph edge (Edge), obligation frontier
// (Obligation), obligation disposition (Disposition), and expansion
// decision (ExpansionRequest). The other two the ticket names -- phase
// route and the exact redacted prompt/schema/reply -- already have durable,
// non-duplicated homes elsewhere: phase route selection is persisted
// alongside each phase dispatch in the planning-graph session's own
// storage, and the exact redacted prompt/schema/reply triple is persisted
// by migration 000095's prompt_audit_boundaries (PIPE-139cl/cm). See
// migrations/000099_planning_frontier_records.sql's file comment for the
// full account of why this ledger does not re-model either.
//
// A record's Kind is never guessed from its shape: an unrecognized value
// fails ReplayFrontier closed, exactly like R36-SPINE-010's typed pipeline
// epoch kinds refuse to infer an unknown legacy row.
type RecordKind string

const (
	RecordPlanningProfile       RecordKind = "planning-profile"
	RecordPhaseArtifact         RecordKind = "phase-artifact"
	RecordGraphEdge             RecordKind = "graph-edge"
	RecordObligationFrontier    RecordKind = "obligation-frontier"
	RecordObligationDisposition RecordKind = "obligation-disposition"
	RecordExpansionDecision     RecordKind = "expansion-decision"
)

// ValidRecordKind reports whether kind is one of the six closed values.
func ValidRecordKind(kind RecordKind) bool {
	switch kind {
	case RecordPlanningProfile, RecordPhaseArtifact, RecordGraphEdge,
		RecordObligationFrontier, RecordObligationDisposition, RecordExpansionDecision:
		return true
	default:
		return false
	}
}

// PlanningRecord is one entry of the append-only ledger, as persisted and
// read back by internal/storage's planning_frontier_records table.
type PlanningRecord struct {
	Kind                 RecordKind
	SequenceNo           uint64
	RecordedAtUnixMicros int64
	PayloadJSON          []byte
}

// GraphReplayHeader is the fixed identity ReplayFrontier folds records onto.
// It is not itself a ledger record: exactly like NewSeed's own inputs, it is
// the graph's binding to its task/run/repository revision, decided once at
// creation and never replayed as a mutation.
type GraphReplayHeader struct {
	SchemaVersion       uint32
	ID                  string
	RepositoryRevision  string
	RequirementRevision uint64
	MaxPhaseNodes       uint32
}

var (
	// ErrUnknownRecordKind means a ledger record's kind is not one of the
	// six closed values. Never guessed at; always a hard refusal.
	ErrUnknownRecordKind = errors.New("planning replay: record kind is not recognized")
	// ErrDuplicateSequenceNo means two records in one replay batch claimed
	// the same sequence number, so no deterministic order exists.
	ErrDuplicateSequenceNo = errors.New("planning replay: duplicate sequence number")
	// ErrRecordDecodeFailed means a record's payload could not be decoded
	// as the type its Kind promises.
	ErrRecordDecodeFailed = errors.New("planning replay: record payload could not be decoded")
	// ErrReplayHeaderInvalid means GraphReplayHeader itself is malformed.
	ErrReplayHeaderInvalid = errors.New("planning replay: header is invalid")
)

// ReplayFrontier deterministically reconstructs a Graph from an append-only
// ledger of typed mutation records.
//
// Records are folded in ascending (RecordedAtUnixMicros, SequenceNo) order
// regardless of the order they are passed in or the order storage returned
// them: SequenceNo is the tie-break for equal timestamps, so two records
// recorded in the same microsecond replay in exactly one order every time,
// on every call. An unrecognized kind, a duplicate sequence number, or a
// payload that fails to decode fails closed -- replay never guesses a
// record's meaning and never emits a partial frontier for a batch it could
// not fully make sense of. The folded result is passed through
// Graph.Validate() before it is returned, so a stale or inconsistent replay
// (a record set that could not have come from one coherent, monotonically
// conserved run) fails closed too.
func ReplayFrontier(header GraphReplayHeader, records []PlanningRecord) (Graph, error) {
	if cleanID(header.ID) == "" || cleanID(header.RepositoryRevision) == "" ||
		header.SchemaVersion != GraphSchemaVersion || header.RequirementRevision == 0 {
		return Graph{}, ErrReplayHeaderInvalid
	}

	ordered := append([]PlanningRecord(nil), records...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].RecordedAtUnixMicros != ordered[j].RecordedAtUnixMicros {
			return ordered[i].RecordedAtUnixMicros < ordered[j].RecordedAtUnixMicros
		}
		return ordered[i].SequenceNo < ordered[j].SequenceNo
	})

	graph := Graph{
		SchemaVersion: header.SchemaVersion, ID: header.ID, Revision: 1,
		RepositoryRevision: header.RepositoryRevision, RequirementRevision: header.RequirementRevision,
		MaxPhaseNodes: header.MaxPhaseNodes,
	}

	seen := make(map[uint64]bool, len(ordered))
	for _, record := range ordered {
		if seen[record.SequenceNo] {
			return Graph{}, fmt.Errorf("%w: sequence %d", ErrDuplicateSequenceNo, record.SequenceNo)
		}
		seen[record.SequenceNo] = true

		switch record.Kind {
		case RecordPlanningProfile:
			var profile PlanningProfile
			if err := json.Unmarshal(record.PayloadJSON, &profile); err != nil {
				return Graph{}, fmt.Errorf("%w: profile record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Profile = &profile
		case RecordPhaseArtifact:
			var node Node
			if err := json.Unmarshal(record.PayloadJSON, &node); err != nil {
				return Graph{}, fmt.Errorf("%w: artifact record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Nodes = append(graph.Nodes, node)
		case RecordGraphEdge:
			var edge Edge
			if err := json.Unmarshal(record.PayloadJSON, &edge); err != nil {
				return Graph{}, fmt.Errorf("%w: edge record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Edges = append(graph.Edges, edge)
		case RecordObligationFrontier:
			var obligation Obligation
			if err := json.Unmarshal(record.PayloadJSON, &obligation); err != nil {
				return Graph{}, fmt.Errorf("%w: obligation record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Obligations = append(graph.Obligations, obligation)
		case RecordObligationDisposition:
			var disposition Disposition
			if err := json.Unmarshal(record.PayloadJSON, &disposition); err != nil {
				return Graph{}, fmt.Errorf("%w: disposition record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Dispositions = append(graph.Dispositions, disposition)
		case RecordExpansionDecision:
			var expansion ExpansionRequest
			if err := json.Unmarshal(record.PayloadJSON, &expansion); err != nil {
				return Graph{}, fmt.Errorf("%w: expansion record %d: %v", ErrRecordDecodeFailed, record.SequenceNo, err)
			}
			graph.Expansions = append(graph.Expansions, expansion)
		default:
			return Graph{}, fmt.Errorf("%w: %q at sequence %d", ErrUnknownRecordKind, record.Kind, record.SequenceNo)
		}
	}

	if err := graph.Validate(); err != nil {
		return Graph{}, fmt.Errorf("planning replay: reconstructed frontier is invalid: %w", err)
	}
	return graph, nil
}

// DecomposeGraph is ReplayFrontier's inverse: it produces the ordered
// ledger records an already-valid graph would replay from, with sequence
// numbers assigned but RecordedAtUnixMicros left zero for the caller
// (ordinarily a storage layer assigning its own commit timestamp) to fill
// in. Round-tripping a graph through DecomposeGraph then ReplayFrontier and
// comparing CanonicalJSON is this package's own proof that the ledger
// replays the same frontier the original run had.
//
// Graph.InterfaceResolutions is not one of PIPE-139ct's eight named record
// types and is deliberately not decomposed here; a graph carrying interface
// choice resolutions round-trips its other seven kinds but will not compare
// byte-identical on that field. That is a known, narrow limitation, not an
// oversight: closing it is a ninth record kind for a future ticket, not a
// silent partial replay of this one.
func DecomposeGraph(graph Graph) ([]PlanningRecord, error) {
	if err := graph.Validate(); err != nil {
		return nil, err
	}
	var records []PlanningRecord
	var sequence uint64
	next := func(kind RecordKind, payload any) error {
		sequence++
		body, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("planning replay: encode %s record: %w", kind, err)
		}
		records = append(records, PlanningRecord{Kind: kind, SequenceNo: sequence, PayloadJSON: body})
		return nil
	}
	if graph.Profile != nil {
		if err := next(RecordPlanningProfile, *graph.Profile); err != nil {
			return nil, err
		}
	}
	for _, node := range graph.Nodes {
		if err := next(RecordPhaseArtifact, node); err != nil {
			return nil, err
		}
	}
	for _, edge := range graph.Edges {
		if err := next(RecordGraphEdge, edge); err != nil {
			return nil, err
		}
	}
	for _, obligation := range graph.Obligations {
		if err := next(RecordObligationFrontier, obligation); err != nil {
			return nil, err
		}
	}
	for _, disposition := range graph.Dispositions {
		if err := next(RecordObligationDisposition, disposition); err != nil {
			return nil, err
		}
	}
	for _, expansion := range graph.Expansions {
		if err := next(RecordExpansionDecision, expansion); err != nil {
			return nil, err
		}
	}
	return records, nil
}
