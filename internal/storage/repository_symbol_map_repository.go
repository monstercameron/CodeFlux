package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"codeflux.dev/codeflux/internal/domain"
)

// RepositorySymbolMapExtraction is how a stored map was derived.
//
// A consumer must be able to tell which it received. EXT-008 measured 22.0% of
// this repository's declared names as ambiguous to the syntax-only resolver, so
// a syntax map and a type-checked map answer the same question with materially
// different precision, and one silently standing in for the other would make the
// precise answer no more useful than the imprecise one.
type RepositorySymbolMapExtraction string

const (
	// RepositorySymbolMapSyntax is go/ast extraction: references resolve only
	// for globally unique names, and implementation edges compare signatures
	// but cannot resolve cross-package identity.
	RepositorySymbolMapSyntax RepositorySymbolMapExtraction = "syntax"
	// RepositorySymbolMapTypes is type-checked extraction. Nothing produces one
	// yet; the value exists so the first producer needs no migration.
	RepositorySymbolMapTypes RepositorySymbolMapExtraction = "types"
)

func (value RepositorySymbolMapExtraction) valid() bool {
	switch value {
	case RepositorySymbolMapSyntax, RepositorySymbolMapTypes:
		return true
	default:
		return false
	}
}

// MaximumRepositorySymbolMapRows bounds one map's row count per table.
//
// AGENTS.md forbids unbounded database reads, and a symbol map is exactly the
// shape that grows without anyone deciding it should: a large repository, a
// generated package, a vendored tree. Refused at the write rather than truncated
// at the read, because a map silently missing half its symbols would answer
// "no such symbol" with the same confidence as a complete one.
const MaximumRepositorySymbolMapRows = 500_000

// RepositorySymbolMapSymbol is one declaration in a stored map.
type RepositorySymbolMapSymbol struct {
	Name     string
	Kind     string
	Receiver string
	Path     string
	Line     int
	Exported bool
}

// RepositorySymbolMapReference is one use of a name.
//
// ResolvedSymbol is empty when the extractor could not resolve it, which is a
// fact about the extractor's reach rather than an absence worth hiding.
type RepositorySymbolMapReference struct {
	Name           string
	Path           string
	Line           int
	ResolvedSymbol string
}

// RepositorySymbolMapImplementation is one interface-to-type edge.
type RepositorySymbolMapImplementation struct {
	InterfaceName string
	ConcreteName  string
}

// RecordRepositorySymbolMap is one derivation to store.
type RecordRepositorySymbolMap struct {
	ID                 string
	RepositoryID       domain.RepositoryID
	RepositoryRevision string
	MapRevision        string
	Extraction         RepositorySymbolMapExtraction
	DerivationDuration time.Duration
	Symbols            []RepositorySymbolMapSymbol
	References         []RepositorySymbolMapReference
	Implementations    []RepositorySymbolMapImplementation
}

// RepositorySymbolMap is a stored derivation's header.
type RepositorySymbolMap struct {
	ID                  string
	RepositoryID        domain.RepositoryID
	RepositoryRevision  string
	MapRevision         string
	Extraction          RepositorySymbolMapExtraction
	SymbolCount         int
	ReferenceCount      int
	ImplementationCount int
	DerivationDuration  time.Duration
	CreatedAt           time.Time
}

// RecordRepositorySymbolMap stores one derivation, or returns the one already
// stored for the same repository, revision, and extraction kind.
//
// Idempotent by that triple so a caller may record unconditionally rather than
// asking first, which is the pattern that makes a cache usable from a path that
// does not know whether it is the first to arrive.
//
// A second derivation at the same revision that disagrees about the map's own
// content digest is refused as a conflict rather than merged or overwritten.
// Two extractions of one revision must agree; if they do not, the extractor is
// non-deterministic, and the useful outcome is a loud failure at the moment the
// disagreement appears rather than a cache that returns whichever ran last.
func (repositories *Repositories) RecordRepositorySymbolMap(
	ctx context.Context,
	input RecordRepositorySymbolMap,
) (RepositorySymbolMap, error) {
	if err := validateRecordRepositorySymbolMap(input); err != nil {
		return RepositorySymbolMap{}, err
	}
	var value RepositorySymbolMap
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		existing, found, err := findRepositorySymbolMap(
			ctx, transaction.sql,
			input.RepositoryID, input.RepositoryRevision, input.Extraction,
		)
		if err != nil {
			return err
		}
		if found {
			if existing.MapRevision != input.MapRevision {
				return typedError(
					ErrConflict, "record repository symbol map",
					fmt.Errorf(
						"revision %s already has a %s map with content digest %s, "+
							"and this derivation produced %s: the extractor is not "+
							"deterministic at one revision",
						input.RepositoryRevision, input.Extraction,
						existing.MapRevision, input.MapRevision),
				)
			}
			value = existing
			return nil
		}

		createdAt, createdMicros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(ctx,
			`INSERT INTO repository_symbol_maps (
                id, repository_id, repository_revision, map_revision,
                extraction_kind, symbol_count, reference_count,
                implementation_count, derivation_millis, created_at_unix_micros
             ) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			input.ID, input.RepositoryID.String(), input.RepositoryRevision,
			input.MapRevision, string(input.Extraction),
			len(input.Symbols), len(input.References), len(input.Implementations),
			input.DerivationDuration.Milliseconds(), createdMicros,
		); err != nil {
			return typedError(ErrConflict, "record repository symbol map", err)
		}

		for _, symbol := range input.Symbols {
			exported := 0
			if symbol.Exported {
				exported = 1
			}
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT OR IGNORE INTO repository_symbol_map_symbols (
                    map_id, name, kind, receiver, path, line, exported
                 ) VALUES (?, ?, ?, ?, ?, ?, ?)`,
				input.ID, symbol.Name, symbol.Kind, symbol.Receiver,
				symbol.Path, symbol.Line, exported,
			); err != nil {
				return typedError(ErrConflict, "record repository symbol", err)
			}
		}
		for _, reference := range input.References {
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT OR IGNORE INTO repository_symbol_map_references (
                    map_id, name, path, line, resolved_symbol
                 ) VALUES (?, ?, ?, ?, ?)`,
				input.ID, reference.Name, reference.Path, reference.Line,
				reference.ResolvedSymbol,
			); err != nil {
				return typedError(ErrConflict, "record repository symbol reference", err)
			}
		}
		for _, implementation := range input.Implementations {
			if _, err := transaction.sql.ExecContext(ctx,
				`INSERT OR IGNORE INTO repository_symbol_map_implementations (
                    map_id, interface_name, concrete_name
                 ) VALUES (?, ?, ?)`,
				input.ID, implementation.InterfaceName, implementation.ConcreteName,
			); err != nil {
				return typedError(ErrConflict, "record repository implementation", err)
			}
		}

		value = RepositorySymbolMap{
			ID: input.ID, RepositoryID: input.RepositoryID,
			RepositoryRevision: input.RepositoryRevision,
			MapRevision:        input.MapRevision, Extraction: input.Extraction,
			SymbolCount: len(input.Symbols), ReferenceCount: len(input.References),
			ImplementationCount: len(input.Implementations),
			DerivationDuration:  input.DerivationDuration, CreatedAt: createdAt,
		}
		return nil
	})
	if err != nil {
		return RepositorySymbolMap{}, err
	}
	return value, nil
}

// GetRepositorySymbolMap returns the stored map for exactly this repository,
// revision, and extraction kind.
//
// There is no invalidation to perform and none to get wrong: the revision is
// part of the key, so a repository that has moved on simply misses. A stale hit
// is not unlikely here, it is unrepresentable.
func (repositories *Repositories) GetRepositorySymbolMap(
	ctx context.Context,
	repositoryID domain.RepositoryID,
	repositoryRevision string,
	extraction RepositorySymbolMapExtraction,
) (RepositorySymbolMap, bool, error) {
	if repositoryID.IsZero() {
		return RepositorySymbolMap{}, false, typedError(
			ErrConstraint, "get repository symbol map",
			errors.New("repository ID must not be empty"))
	}
	if !extraction.valid() {
		return RepositorySymbolMap{}, false, typedError(
			ErrConstraint, "get repository symbol map",
			fmt.Errorf("unknown extraction kind %q", extraction))
	}
	value, found, err := findRepositorySymbolMap(
		ctx, repositories.database.sql, repositoryID, repositoryRevision, extraction)
	if err != nil {
		return RepositorySymbolMap{}, false, err
	}
	return value, found, nil
}

// ListRepositorySymbolMapSymbols returns one map's declarations, ordered.
func (repositories *Repositories) ListRepositorySymbolMapSymbols(
	ctx context.Context, mapID string,
) ([]RepositorySymbolMapSymbol, error) {
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT name, kind, receiver, path, line, exported
           FROM repository_symbol_map_symbols
          WHERE map_id = ?
          ORDER BY path, line, name
          LIMIT ?`, mapID, MaximumRepositorySymbolMapRows)
	if err != nil {
		return nil, typedError(ErrUnreadable, "list repository symbols", err)
	}
	defer rows.Close()
	var values []RepositorySymbolMapSymbol
	for rows.Next() {
		var value RepositorySymbolMapSymbol
		var exported int
		if err := rows.Scan(&value.Name, &value.Kind, &value.Receiver,
			&value.Path, &value.Line, &exported); err != nil {
			return nil, typedError(ErrUnreadable, "read repository symbol", err)
		}
		value.Exported = exported == 1
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, typedError(ErrUnreadable, "read repository symbols", err)
	}
	return values, nil
}

// ListRepositorySymbolMapImplementations returns one map's interface edges.
func (repositories *Repositories) ListRepositorySymbolMapImplementations(
	ctx context.Context, mapID string,
) ([]RepositorySymbolMapImplementation, error) {
	rows, err := repositories.database.sql.QueryContext(ctx,
		`SELECT interface_name, concrete_name
           FROM repository_symbol_map_implementations
          WHERE map_id = ?
          ORDER BY interface_name, concrete_name
          LIMIT ?`, mapID, MaximumRepositorySymbolMapRows)
	if err != nil {
		return nil, typedError(ErrUnreadable, "list repository implementations", err)
	}
	defer rows.Close()
	var values []RepositorySymbolMapImplementation
	for rows.Next() {
		var value RepositorySymbolMapImplementation
		if err := rows.Scan(&value.InterfaceName, &value.ConcreteName); err != nil {
			return nil, typedError(ErrUnreadable, "read repository implementation", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		return nil, typedError(ErrUnreadable, "read repository implementations", err)
	}
	return values, nil
}

func findRepositorySymbolMap(
	ctx context.Context,
	queryer interface {
		QueryRowContext(context.Context, string, ...any) *sql.Row
	},
	repositoryID domain.RepositoryID,
	repositoryRevision string,
	extraction RepositorySymbolMapExtraction,
) (RepositorySymbolMap, bool, error) {
	var value RepositorySymbolMap
	var extractionKind string
	var derivationMillis, createdMicros int64
	err := queryer.QueryRowContext(ctx,
		`SELECT id, repository_revision, map_revision, extraction_kind,
                symbol_count, reference_count, implementation_count,
                derivation_millis, created_at_unix_micros
           FROM repository_symbol_maps
          WHERE repository_id = ? AND repository_revision = ?
                AND extraction_kind = ?`,
		repositoryID.String(), repositoryRevision, string(extraction),
	).Scan(&value.ID, &value.RepositoryRevision, &value.MapRevision,
		&extractionKind, &value.SymbolCount, &value.ReferenceCount,
		&value.ImplementationCount, &derivationMillis, &createdMicros)
	if errors.Is(err, sql.ErrNoRows) {
		return RepositorySymbolMap{}, false, nil
	}
	if err != nil {
		return RepositorySymbolMap{}, false, typedError(
			ErrUnreadable, "find repository symbol map", err)
	}
	value.RepositoryID = repositoryID
	value.Extraction = RepositorySymbolMapExtraction(extractionKind)
	value.DerivationDuration = time.Duration(derivationMillis) * time.Millisecond
	value.CreatedAt = time.UnixMicro(createdMicros).UTC()
	return value, true, nil
}

func validateRecordRepositorySymbolMap(input RecordRepositorySymbolMap) error {
	fail := func(err error) error {
		return typedError(ErrConstraint, "record repository symbol map", err)
	}
	switch {
	case len(input.ID) < 8 || len(input.ID) > 128:
		return fail(errors.New("map ID must be between 8 and 128 characters"))
	case input.RepositoryID.IsZero():
		return fail(errors.New("repository ID must not be empty"))
	case input.RepositoryRevision == "":
		return fail(errors.New("repository revision must not be empty"))
	case input.MapRevision == "":
		return fail(errors.New("map revision must not be empty"))
	case !input.Extraction.valid():
		return fail(fmt.Errorf("unknown extraction kind %q", input.Extraction))
	case input.DerivationDuration < 0:
		return fail(errors.New("derivation duration must not be negative"))
	case len(input.Symbols) > MaximumRepositorySymbolMapRows,
		len(input.References) > MaximumRepositorySymbolMapRows,
		len(input.Implementations) > MaximumRepositorySymbolMapRows:
		return fail(fmt.Errorf(
			"a map may carry at most %d rows per kind; refused rather than "+
				"truncated, because a map missing half its symbols answers "+
				"\"no such symbol\" as confidently as a complete one",
			MaximumRepositorySymbolMapRows))
	}
	return nil
}
