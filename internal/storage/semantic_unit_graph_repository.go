// Package storage: the durable record of R38-DECOMP-001's one authoritative
// semantic-unit graph and R38-DECOMP-002's obligation-completeness
// measurement.
//
// internal/coordinator.BuildSemanticUnitGraph already decides everything
// this file persists -- kind, name, dependency edges, fusion -- from facts
// that were already decided elsewhere in that package (see that file's own
// doc comment for the six sources it unifies). This repository adds no new
// decision: it is round-trip storage, and its own types are deliberately
// this package's plain strings rather than an import of
// internal/coordinator's typed UnitKind, because internal/coordinator
// already imports internal/storage and the dependency must not run both
// ways.
package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"codeflux.dev/codeflux/internal/domain"
)

// SemanticUnitKind mirrors internal/coordinator.UnitKind's six closed
// values. Kept as this package's own type -- see the package doc comment for
// why -- but the set of values is not this package's to decide a second
// time; a value here that internal/coordinator's UnitKind does not also
// define is a schema this repository accepted and no reader can produce.
type SemanticUnitKind string

const (
	SemanticUnitAtom         SemanticUnitKind = "atom"
	SemanticUnitMolecule     SemanticUnitKind = "molecule"
	SemanticUnitComposition  SemanticUnitKind = "composition"
	SemanticUnitControl      SemanticUnitKind = "control"
	SemanticUnitRegistration SemanticUnitKind = "registration"
	SemanticUnitReuse        SemanticUnitKind = "reuse"
)

// IsValid reports whether kind is one of the six closed values.
func (kind SemanticUnitKind) IsValid() bool {
	switch kind {
	case SemanticUnitAtom, SemanticUnitMolecule, SemanticUnitComposition,
		SemanticUnitControl, SemanticUnitRegistration, SemanticUnitReuse:
		return true
	default:
		return false
	}
}

// SemanticUnitRecord is one node of the graph as this package persists it.
type SemanticUnitRecord struct {
	UnitID string
	Kind   SemanticUnitKind
	Name   string
	// DependsOn are the UnitIDs of every unit this one depends on, within
	// the same graph.
	DependsOn []string
	// PlannedUnitIDs are the //codeflux:behavior-unit marker IDs bound to
	// this declaration. Empty for every kind except atom and molecule.
	PlannedUnitIDs []string
}

// SemanticUnitFusionRecord is one declaration that realizes more than one
// planned unit.
type SemanticUnitFusionRecord struct {
	DeclarationName string
	UnitID          string
	// PlannedUnitIDs holds at least two entries; RecordSemanticUnitGraph
	// refuses a fusion row with fewer.
	PlannedUnitIDs []string
}

// RecordSemanticUnitGraph is one run's complete graph, ready to persist.
type RecordSemanticUnitGraph struct {
	ProjectID domain.ProjectID
	TaskID    domain.TaskID
	RunID     domain.RunID
	Units     []SemanticUnitRecord
	Fusions   []SemanticUnitFusionRecord
}

// SemanticUnitGraphSnapshot is one run's graph as LoadSemanticUnitGraph
// reads it back, deterministically ordered by unit ID and declaration name
// so a round-trip comparison never depends on map iteration order.
type SemanticUnitGraphSnapshot struct {
	Units   []SemanticUnitRecord
	Fusions []SemanticUnitFusionRecord
}

// RecordSemanticUnitGraph durably persists one run's semantic-unit graph.
//
// It is idempotent under retry (INSERT OR IGNORE, keyed by run_id and the
// row's own identity, exactly like memory_reuse_regrets and every other
// per-run evidence table in this schema) and refuses, before any SQL runs,
// a unit whose kind is unrecognized or a fusion whose PlannedUnitIDs cannot
// possibly be a fusion.
func (repositories *Repositories) RecordSemanticUnitGraph(
	ctx context.Context,
	input RecordSemanticUnitGraph,
) error {
	switch {
	case input.ProjectID.IsZero():
		return errors.New("semantic unit graph: project ID must not be empty")
	case input.TaskID.IsZero():
		return errors.New("semantic unit graph: task ID must not be empty")
	case input.RunID.IsZero():
		return errors.New("semantic unit graph: run ID must not be empty")
	}
	knownUnitIDs := make(map[string]bool, len(input.Units))
	for _, unit := range input.Units {
		if unit.UnitID == "" || unit.Name == "" {
			return errors.New("semantic unit graph: a unit has no ID or name")
		}
		if !unit.Kind.IsValid() {
			return fmt.Errorf("semantic unit graph: unit %q has an invalid kind %q", unit.UnitID, unit.Kind)
		}
		if knownUnitIDs[unit.UnitID] {
			return fmt.Errorf("semantic unit graph: unit %q is not unique in this graph", unit.UnitID)
		}
		knownUnitIDs[unit.UnitID] = true
	}
	for _, fusion := range input.Fusions {
		if fusion.DeclarationName == "" || fusion.UnitID == "" {
			return errors.New("semantic unit graph: a fusion record has no declaration name or unit ID")
		}
		if len(fusion.PlannedUnitIDs) < 2 {
			return fmt.Errorf(
				"semantic unit graph: fusion for %q names fewer than two planned units",
				fusion.DeclarationName)
		}
	}

	_, micros := repositories.timestamp()
	return repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		for _, unit := range input.Units {
			dependsOnJSON, err := marshalStringArray(unit.DependsOn)
			if err != nil {
				return fmt.Errorf("encode semantic unit depends_on: %w", err)
			}
			plannedJSON, err := marshalStringArray(unit.PlannedUnitIDs)
			if err != nil {
				return fmt.Errorf("encode semantic unit planned_unit_ids: %w", err)
			}
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO semantic_unit_graph_units
				 (project_id, task_id, run_id, unit_id, kind, name,
				  depends_on_json, planned_unit_ids_json, recorded_at_unix_micros)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				input.ProjectID, input.TaskID, input.RunID, unit.UnitID,
				string(unit.Kind), unit.Name, dependsOnJSON, plannedJSON, micros,
			); err != nil {
				return repositoryWriteError("record semantic unit", err)
			}
		}
		for _, fusion := range input.Fusions {
			plannedJSON, err := marshalStringArray(fusion.PlannedUnitIDs)
			if err != nil {
				return fmt.Errorf("encode semantic unit fusion planned_unit_ids: %w", err)
			}
			if _, err := transaction.sql.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO semantic_unit_graph_fusions
				 (project_id, task_id, run_id, declaration_name, unit_id,
				  planned_unit_ids_json, recorded_at_unix_micros)
				 VALUES (?, ?, ?, ?, ?, ?, ?)`,
				input.ProjectID, input.TaskID, input.RunID, fusion.DeclarationName,
				fusion.UnitID, plannedJSON, micros,
			); err != nil {
				return repositoryWriteError("record semantic unit fusion", err)
			}
		}
		return nil
	})
}

// LoadSemanticUnitGraph reads one run's complete graph back.
func (repositories *Repositories) LoadSemanticUnitGraph(
	ctx context.Context,
	runID domain.RunID,
) (SemanticUnitGraphSnapshot, error) {
	if runID.IsZero() {
		return SemanticUnitGraphSnapshot{}, errors.New("semantic unit graph: run ID must not be empty")
	}
	unitRows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT unit_id, kind, name, depends_on_json, planned_unit_ids_json
		   FROM semantic_unit_graph_units WHERE run_id = ? ORDER BY unit_id`,
		runID,
	)
	if err != nil {
		return SemanticUnitGraphSnapshot{}, classify("load semantic unit graph units", err)
	}
	defer func() { _ = unitRows.Close() }()

	var snapshot SemanticUnitGraphSnapshot
	for unitRows.Next() {
		var (
			record        SemanticUnitRecord
			kind          string
			dependsOnJSON string
			plannedJSON   string
		)
		if err := unitRows.Scan(&record.UnitID, &kind, &record.Name, &dependsOnJSON, &plannedJSON); err != nil {
			return SemanticUnitGraphSnapshot{}, classify("scan semantic unit", err)
		}
		record.Kind = SemanticUnitKind(kind)
		if record.DependsOn, err = unmarshalStringArray(dependsOnJSON); err != nil {
			return SemanticUnitGraphSnapshot{}, classify("decode semantic unit depends_on", err)
		}
		if record.PlannedUnitIDs, err = unmarshalStringArray(plannedJSON); err != nil {
			return SemanticUnitGraphSnapshot{}, classify("decode semantic unit planned_unit_ids", err)
		}
		snapshot.Units = append(snapshot.Units, record)
	}
	if err := unitRows.Err(); err != nil {
		return SemanticUnitGraphSnapshot{}, classify("iterate semantic units", err)
	}

	fusionRows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT declaration_name, unit_id, planned_unit_ids_json
		   FROM semantic_unit_graph_fusions WHERE run_id = ? ORDER BY declaration_name`,
		runID,
	)
	if err != nil {
		return SemanticUnitGraphSnapshot{}, classify("load semantic unit graph fusions", err)
	}
	defer func() { _ = fusionRows.Close() }()

	for fusionRows.Next() {
		var (
			record      SemanticUnitFusionRecord
			plannedJSON string
		)
		if err := fusionRows.Scan(&record.DeclarationName, &record.UnitID, &plannedJSON); err != nil {
			return SemanticUnitGraphSnapshot{}, classify("scan semantic unit fusion", err)
		}
		if record.PlannedUnitIDs, err = unmarshalStringArray(plannedJSON); err != nil {
			return SemanticUnitGraphSnapshot{}, classify("decode semantic unit fusion planned_unit_ids", err)
		}
		snapshot.Fusions = append(snapshot.Fusions, record)
	}
	if err := fusionRows.Err(); err != nil {
		return SemanticUnitGraphSnapshot{}, classify("iterate semantic unit fusions", err)
	}
	return snapshot, nil
}

// marshalStringArray always encodes a JSON array, never `null`, so the
// migration's json_type(...) = 'array' constraint holds for an
// intentionally empty list.
func marshalStringArray(values []string) (string, error) {
	if values == nil {
		values = []string{}
	}
	encoded, err := json.Marshal(values)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func unmarshalStringArray(encoded string) ([]string, error) {
	var values []string
	if err := json.Unmarshal([]byte(encoded), &values); err != nil {
		return nil, err
	}
	sort.Strings(values)
	return values, nil
}
