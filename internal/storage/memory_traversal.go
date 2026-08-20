// Package storage: the memory traversal API (MEM-048, docs/memory-subsystem.md
// §4.15).
//
// A run does not always arrive holding a tidy rule. It may be holding an
// evidence row from a failing test, an episode id from the ledger, one
// statement inside a projection it was shown, or an artifact it found by name.
// Traversal works from all of those or callers grow their own one-off lookups
// and the budget stops meaning anything.
//
// Two properties carry the design:
//
//   - RESULTS ARE ADDRESSES, NEVER CONTENT. The caller pays separately to
//     materialise any of them, which is what stops a fan-out from becoming a
//     context flood: a lateral returning forty siblings costs forty ids, and
//     only the ones actually read cost anything more. `Cite` returning evidence
//     ADDRESSES rather than evidence bytes is enforceable precisely because the
//     return type cannot carry bytes.
//   - FAN-OUT IS BOUNDED BEFORE THE QUERY RUNS, not discovered by running it.
//     AGENTS.md forbids unbounded graph reads, and an ascent from a widely
//     cited fact is exactly that shape. This codebase already had to retrofit
//     one such cap after an unbounded lineage load.
package storage

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// MemoryAddressKind names one grain in the typed address space.
type MemoryAddressKind string

const (
	// MemoryAddressEvidence names one evidence row. Level 0: the floor.
	MemoryAddressEvidence MemoryAddressKind = "evidence"
	// MemoryAddressEpisode names a run, and everything it exposed or produced.
	// A container rather than a node in the derivation graph.
	MemoryAddressEpisode MemoryAddressKind = "episode"
	// MemoryAddressArtifact names a fact's identity.
	MemoryAddressArtifact MemoryAddressKind = "artifact"
	// MemoryAddressRevision names one immutable wording of a fact.
	MemoryAddressRevision MemoryAddressKind = "revision"
	// MemoryAddressStatement names one cited claim inside a projection.
	MemoryAddressStatement MemoryAddressKind = "statement"
)

// MemoryAddress is one node in the traversal space.
//
// Ordinal is meaningful only for a statement address, where it names which
// claim inside the revision is meant.
type MemoryAddress struct {
	Kind    MemoryAddressKind
	ID      string
	Ordinal int
}

// String renders the address in the §4.15 grammar.
func (address MemoryAddress) String() string {
	if address.Kind == MemoryAddressStatement {
		return fmt.Sprintf("statement:%s#%d", address.ID, address.Ordinal)
	}
	return string(address.Kind) + ":" + address.ID
}

// Validate reports whether the address is well formed.
func (address MemoryAddress) Validate() error {
	switch address.Kind {
	case MemoryAddressEvidence, MemoryAddressEpisode, MemoryAddressArtifact, MemoryAddressRevision:
		if address.Ordinal != 0 {
			return errors.New("only a statement address carries an ordinal")
		}
	case MemoryAddressStatement:
		if address.Ordinal < 0 {
			return errors.New("statement ordinal must not be negative")
		}
	default:
		return errors.New("memory address kind is not declared")
	}
	if strings.TrimSpace(address.ID) == "" {
		return errors.New("memory address ID must not be empty")
	}
	return nil
}

// ParseMemoryAddress reads one address back from its rendered form.
//
// Round-tripping matters because the address is what memory_traversal_events
// stores: an address a reader cannot parse back is a log line nobody can act
// on.
func ParseMemoryAddress(value string) (MemoryAddress, error) {
	kindText, rest, found := strings.Cut(value, ":")
	if !found {
		return MemoryAddress{}, errors.New("memory address must be <kind>:<id>")
	}
	kind := MemoryAddressKind(kindText)
	if kind != MemoryAddressStatement {
		address := MemoryAddress{Kind: kind, ID: rest}
		return address, address.Validate()
	}
	revision, ordinalText, hasOrdinal := strings.Cut(rest, "#")
	if !hasOrdinal {
		return MemoryAddress{}, errors.New("a statement address must name its ordinal")
	}
	ordinal, err := strconv.Atoi(ordinalText)
	if err != nil {
		return MemoryAddress{}, errors.New("statement ordinal is not a number")
	}
	address := MemoryAddress{Kind: MemoryAddressStatement, ID: revision, Ordinal: ordinal}
	return address, address.Validate()
}

// MemoryTraversalOperation is one of the four directions.
type MemoryTraversalOperation string

const (
	// MemoryTraversalDescend walks toward the evidence: child to parents.
	MemoryTraversalDescend MemoryTraversalOperation = "descend"
	// MemoryTraversalAscend walks toward what was built on this: parent to
	// children.
	MemoryTraversalAscend MemoryTraversalOperation = "ascend"
	// MemoryTraversalLateral walks to the other children of my parents.
	MemoryTraversalLateral MemoryTraversalOperation = "lateral"
	// MemoryTraversalCite returns the evidence addresses backing this node.
	MemoryTraversalCite MemoryTraversalOperation = "cite"
)

// IsValid reports whether the operation is declared.
func (operation MemoryTraversalOperation) IsValid() bool {
	switch operation {
	case MemoryTraversalDescend, MemoryTraversalAscend,
		MemoryTraversalLateral, MemoryTraversalCite:
		return true
	default:
		return false
	}
}

// MemoryTraversalStop names what ended a traversal, or is empty when nothing
// did.
//
// Empty rather than a "none" value: "no bound fired" is the absence of a
// reason, and giving it a spelling invites a reader to treat it as one.
type MemoryTraversalStop string

const (
	// MemoryTraversalStopAtFloor: evidence is level 0 and cannot descend. A
	// typed refusal rather than an empty success, because "there is nothing
	// below this" and "nothing matched" are different answers.
	MemoryTraversalStopAtFloor MemoryTraversalStop = "already-at-floor"
	// MemoryTraversalStopNotApplicable: this operation has no meaning from this
	// address -- an episode is a container, not a node in the derivation graph.
	MemoryTraversalStopNotApplicable MemoryTraversalStop = "not-applicable-for-this-address"
	// MemoryTraversalStopFanOut: the neighbourhood is larger than the bound.
	// Results carry the first FanOut of them, in deterministic order.
	MemoryTraversalStopFanOut MemoryTraversalStop = "fan-out-limit"
	// MemoryTraversalStopCrossProject: the address resolves into another
	// project.
	MemoryTraversalStopCrossProject MemoryTraversalStop = "cross-project-refused"
)

// MemoryTraversalBudget bounds one traversal before it runs.
type MemoryTraversalBudget struct {
	// FanOut bounds how many addresses one operation may return. Zero takes
	// DefaultMemoryTraversalFanOut; it never means unlimited.
	FanOut int
	// IncludeInfluencedBy widens descent and ascent to contextual exposure
	// edges as well as semantic ones.
	//
	// An explicit flag with its own consequences, never a default: derived_from
	// is acyclic by the level invariant and needs no visited set, while
	// influenced_by needs both a visited set and a depth bound. The two edges
	// also mean different things -- semantic dependency versus contextual
	// exposure -- and a caller that conflates them is asking a question it
	// cannot interpret.
	IncludeInfluencedBy bool
}

// DefaultMemoryTraversalFanOut bounds a traversal whose caller named no bound.
//
// Thirty-two: large enough that an ordinary neighbourhood arrives whole, small
// enough that a widely cited fact reports fan-out-limit rather than returning a
// thousand ids nobody asked for.
const DefaultMemoryTraversalFanOut = 32

func (budget MemoryTraversalBudget) fanOut() int {
	if budget.FanOut <= 0 {
		return DefaultMemoryTraversalFanOut
	}
	return budget.FanOut
}

// MemoryTraversalResult is what one traversal returns: addresses and a reason,
// never content.
type MemoryTraversalResult struct {
	Results []MemoryAddress
	Stop    MemoryTraversalStop
}

// TraverseMemory answers "show me the neighbourhood of this node".
//
// The operations never branch on where the caller started, only on the level
// and the edges available from it.
func (repositories *Repositories) TraverseMemory(
	ctx context.Context,
	from MemoryAddress,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	if err := from.Validate(); err != nil {
		return MemoryTraversalResult{}, err
	}
	if !operation.IsValid() {
		return MemoryTraversalResult{}, errors.New("memory traversal operation is not declared")
	}
	switch from.Kind {
	case MemoryAddressEvidence:
		return repositories.traverseFromEvidence(ctx, from, operation, budget)
	case MemoryAddressEpisode:
		return repositories.traverseFromEpisode(ctx, from, operation, budget)
	case MemoryAddressStatement:
		return repositories.traverseFromStatement(ctx, from, operation, budget)
	case MemoryAddressRevision:
		return repositories.traverseFromRevision(ctx, from, operation, budget)
	default:
		return repositories.traverseFromArtifact(ctx, from.ID, operation, budget)
	}
}

func (repositories *Repositories) traverseFromEvidence(
	ctx context.Context,
	from MemoryAddress,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	switch operation {
	case MemoryTraversalDescend:
		// L0 is the floor of the graph as well as of the budget.
		return MemoryTraversalResult{Stop: MemoryTraversalStopAtFloor}, nil
	case MemoryTraversalCite:
		// Evidence is its own citation. Returning itself would be a hop that
		// teaches nothing; refusing says so.
		return MemoryTraversalResult{Stop: MemoryTraversalStopNotApplicable}, nil
	case MemoryTraversalLateral:
		return MemoryTraversalResult{Stop: MemoryTraversalStopNotApplicable}, nil
	default:
		// Ascend: what did this test result end up justifying?
		return repositories.addressQuery(ctx, budget, MemoryAddressRevision,
			`SELECT revision_id FROM memory_artifact_supporting_evidence
			 WHERE evidence_id = ? ORDER BY revision_id`, from.ID)
	}
}

func (repositories *Repositories) traverseFromEpisode(
	ctx context.Context,
	from MemoryAddress,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	if operation != MemoryTraversalAscend {
		// An episode is a container, not a node in the derivation graph. Say so
		// with a typed refusal rather than returning nothing.
		return MemoryTraversalResult{Stop: MemoryTraversalStopNotApplicable}, nil
	}
	// This run went badly -- what did it teach the system? Both relations, on
	// purpose: a person asking that question means "everything this run
	// touched", and the produced/exposed split is a fact about confirmation
	// independence rather than about neighbourhood.
	return repositories.addressQuery(ctx, budget, MemoryAddressArtifact,
		`SELECT DISTINCT artifact_id FROM memory_artifact_supporting_episode
		 WHERE episode_id = ? ORDER BY artifact_id`, from.ID)
}

func (repositories *Repositories) traverseFromStatement(
	ctx context.Context,
	from MemoryAddress,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	switch operation {
	case MemoryTraversalDescend, MemoryTraversalCite:
		// A statement descends to ITS citation, not to its revision's base set.
		// That is the whole point of statement-grained citations: a reader who
		// disagrees with one line drills into that line's row, not into
		// everything the projection was built from.
		return repositories.addressQuery(ctx, budget, MemoryAddressRevision,
			`SELECT cited_revision_id FROM memory_artifact_statement_citations
			 WHERE revision_id = ? AND statement_ordinal = ?`, from.ID, from.Ordinal)
	case MemoryTraversalAscend:
		// A statement ascends to its containing revision first; the caller
		// continues from there through the normal artifact ascent.
		return MemoryTraversalResult{
			Results: []MemoryAddress{{Kind: MemoryAddressRevision, ID: from.ID}},
		}, nil
	default:
		return MemoryTraversalResult{Stop: MemoryTraversalStopNotApplicable}, nil
	}
}

func (repositories *Repositories) traverseFromRevision(
	ctx context.Context,
	from MemoryAddress,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	if operation == MemoryTraversalCite {
		// Cite returns EVIDENCE addresses and never evidence content. An
		// evidence bundle wants provenance links and a person wants a clickable
		// row; neither wants the bytes in a run's context.
		return repositories.addressQuery(ctx, budget, MemoryAddressEvidence,
			`SELECT evidence_id FROM memory_artifact_supporting_evidence
			 WHERE revision_id = ? ORDER BY evidence_id`, from.ID)
	}
	// Every other operation is a property of the CLAIM rather than of one
	// wording of it, so the revision resolves to its artifact first.
	revisionID, err := domain.ParseMemoryArtifactRevisionID(from.ID)
	if err != nil {
		return MemoryTraversalResult{}, err
	}
	record, err := repositories.GetMemoryArtifactRevision(ctx, revisionID)
	if err != nil {
		return MemoryTraversalResult{}, err
	}
	return repositories.traverseFromArtifact(ctx, record.ArtifactID.String(), operation, budget)
}

func (repositories *Repositories) traverseFromArtifact(
	ctx context.Context,
	artifactID string,
	operation MemoryTraversalOperation,
	budget MemoryTraversalBudget,
) (MemoryTraversalResult, error) {
	switch operation {
	case MemoryTraversalDescend:
		return repositories.addressQuery(ctx, budget, MemoryAddressArtifact,
			edgeQuery("SELECT ancestor_artifact_id FROM %s WHERE artifact_id = ?",
				budget.IncludeInfluencedBy)+" ORDER BY 1",
			artifactRepeated(artifactID, budget.IncludeInfluencedBy)...)

	case MemoryTraversalAscend:
		return repositories.addressQuery(ctx, budget, MemoryAddressArtifact,
			edgeQuery("SELECT artifact_id FROM %s WHERE ancestor_artifact_id = ?",
				budget.IncludeInfluencedBy)+" ORDER BY 1",
			artifactRepeated(artifactID, budget.IncludeInfluencedBy)...)

	case MemoryTraversalLateral:
		// Other children of my parents: two hops on indexes that already exist.
		// From an artifact with no parents this is empty-and-known, not
		// unknown, so it returns no results and no stop reason.
		return repositories.addressQuery(ctx, budget, MemoryAddressArtifact,
			`SELECT DISTINCT sibling.artifact_id
			   FROM memory_artifact_derived_from AS mine
			   JOIN memory_artifact_derived_from AS sibling
			     ON sibling.ancestor_artifact_id = mine.ancestor_artifact_id
			  WHERE mine.artifact_id = ? AND sibling.artifact_id != ?
			  ORDER BY sibling.artifact_id`, artifactID, artifactID)

	default:
		// Cite from an artifact means the citations of its CURRENT revision:
		// what this claim rests on now, not what every wording of it ever
		// rested on.
		return repositories.addressQuery(ctx, budget, MemoryAddressEvidence,
			`SELECT evidence.evidence_id
			   FROM memory_artifact_supporting_evidence AS evidence
			   JOIN memory_artifact_revisions AS revisions ON revisions.id = evidence.revision_id
			  WHERE revisions.artifact_id = ?
			    AND revisions.revision_number = (
			        SELECT MAX(revision_number) FROM memory_artifact_revisions AS latest
			        WHERE latest.artifact_id = revisions.artifact_id)
			  ORDER BY evidence.evidence_id`, artifactID)
	}
}

// edgeQuery builds the derived_from-only or both-edges form of one query.
//
// Textual rather than parameterised because a table name cannot be a bind
// parameter, and the two names are constants in this file rather than anything
// a caller supplies.
func edgeQuery(shape string, includeInfluencedBy bool) string {
	derived := fmt.Sprintf(shape, "memory_artifact_derived_from")
	if !includeInfluencedBy {
		return derived
	}
	return derived + " UNION " + fmt.Sprintf(shape, "memory_artifact_influenced_by")
}

func artifactRepeated(artifactID string, includeInfluencedBy bool) []any {
	if includeInfluencedBy {
		return []any{artifactID, artifactID}
	}
	return []any{artifactID}
}

// addressQuery runs one bounded query and returns its rows as addresses.
//
// The bound is applied by reading ONE row past it rather than by a SQL LIMIT:
// the caller has to be able to tell "this is the whole neighbourhood" from
// "this is as much of it as fitted", and a LIMIT that returns exactly the bound
// makes those two indistinguishable.
func (repositories *Repositories) addressQuery(
	ctx context.Context,
	budget MemoryTraversalBudget,
	kind MemoryAddressKind,
	query string,
	arguments ...any,
) (MemoryTraversalResult, error) {
	rows, err := repositories.database.sql.QueryContext(ctx, query, arguments...)
	if err != nil {
		return MemoryTraversalResult{}, classify("traverse memory", err)
	}
	defer rows.Close()
	limit := budget.fanOut()
	var result MemoryTraversalResult
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return MemoryTraversalResult{}, classify("scan memory traversal address", err)
		}
		if len(result.Results) == limit {
			result.Stop = MemoryTraversalStopFanOut
			break
		}
		result.Results = append(result.Results, MemoryAddress{Kind: kind, ID: id})
	}
	if err := rows.Err(); err != nil {
		return MemoryTraversalResult{}, classify("traverse memory", err)
	}
	return result, nil
}

// RecordMemoryTraversal declares one traversal input.
type RecordMemoryTraversal struct {
	ID                  string
	ProjectID           domain.ProjectID
	TaskID              *domain.TaskID
	EpisodeID           *domain.EpisodeID
	From                MemoryAddress
	Operation           MemoryTraversalOperation
	IncludeInfluencedBy bool
	ResultCount         int
	Stop                MemoryTraversalStop
	CostMicros          int64
}

// RecordMemoryTraversal writes the event that makes traversal measurable.
//
// Separate from performing it, because a caller that traverses and then fails
// to record has still traversed, and a write failure must not undo a read.
func (repositories *Repositories) RecordMemoryTraversal(
	ctx context.Context,
	input RecordMemoryTraversal,
) error {
	switch {
	case strings.TrimSpace(input.ID) == "":
		return errors.New("memory traversal event ID must not be empty")
	case input.ProjectID.IsZero():
		return errors.New("project ID must not be empty")
	case !input.Operation.IsValid():
		return errors.New("memory traversal operation is not declared")
	case input.ResultCount < 0:
		return errors.New("memory traversal result count must not be negative")
	case input.CostMicros < 0:
		return errors.New("memory traversal cost must not be negative")
	}
	if err := input.From.Validate(); err != nil {
		return err
	}
	_, micros := repositories.timestamp()
	var stop any
	if input.Stop != "" {
		stop = string(input.Stop)
	}
	_, err := repositories.database.sql.ExecContext(
		ctx,
		`INSERT INTO memory_traversal_events
		 (id, project_id, task_id, episode_id, from_address, operation,
		  include_influenced_by, result_count, stop_reason, cost_micros,
		  requested_at_unix_micros)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		input.ID, input.ProjectID, nullableTaskID(input.TaskID), nullableEpisodeID(input.EpisodeID),
		input.From.String(), string(input.Operation), boolToInt(input.IncludeInfluencedBy),
		input.ResultCount, stop, input.CostMicros, micros,
	)
	return classify("record memory traversal", err)
}

// MemoryTraversalEvent is one recorded traversal.
type MemoryTraversalEvent struct {
	ID                  string
	FromAddress         string
	Operation           MemoryTraversalOperation
	IncludeInfluencedBy bool
	ResultCount         int
	Stop                MemoryTraversalStop
	CostMicros          int64
}

// ListMemoryTraversalsForProject reads the recorded traversals, newest first.
func (repositories *Repositories) ListMemoryTraversalsForProject(
	ctx context.Context,
	projectID domain.ProjectID,
	limit int,
) ([]MemoryTraversalEvent, error) {
	if projectID.IsZero() {
		return nil, errors.New("project ID must not be empty")
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := repositories.database.sql.QueryContext(
		ctx,
		`SELECT id, from_address, operation, include_influenced_by,
		        result_count, stop_reason, cost_micros
		 FROM memory_traversal_events
		 WHERE project_id = ?
		 ORDER BY requested_at_unix_micros DESC, id DESC
		 LIMIT ?`,
		projectID, limit,
	)
	if err != nil {
		return nil, classify("list memory traversals", err)
	}
	defer rows.Close()
	var events []MemoryTraversalEvent
	for rows.Next() {
		var (
			event    MemoryTraversalEvent
			included int
			stop     *string
		)
		if err := rows.Scan(&event.ID, &event.FromAddress, &event.Operation,
			&included, &event.ResultCount, &stop, &event.CostMicros); err != nil {
			return nil, classify("scan memory traversal", err)
		}
		event.IncludeInfluencedBy = included == 1
		if stop != nil {
			event.Stop = MemoryTraversalStop(*stop)
		}
		events = append(events, event)
	}
	return events, classify("list memory traversals", rows.Err())
}

func nullableEpisodeID(value *domain.EpisodeID) any {
	if value == nil || value.IsZero() {
		return nil
	}
	return *value
}
