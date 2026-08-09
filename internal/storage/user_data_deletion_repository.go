package storage

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"

	"codeflux.dev/codeflux/internal/domain"
)

// TombstoneUserData records exact user authority and hides the target before
// any irreversible row is removed.
func (repositories *Repositories) TombstoneUserData(
	ctx context.Context,
	input RequestUserDataDeletion,
) (UserDataDeletion, error) {
	if err := input.Authority.Validate(); err != nil {
		return UserDataDeletion{}, err
	}
	if err := validateBounded("deletion reason", input.ReasonRedacted, 2048); err != nil {
		return UserDataDeletion{}, err
	}
	now, micros := repositories.timestamp()
	digest := deletionConfirmationDigest(input.Authority.Confirmation)
	result := UserDataDeletion{
		Authority: input.Authority, Reason: input.ReasonRedacted,
		RequestedAt: now, TombstonedAt: now,
	}
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		if err := ensureDeletionTargetIsQuiescent(ctx, transaction.sql, input.Authority.Target); err != nil {
			return err
		}
		table, err := deletionTargetTable(input.Authority.Target.Kind())
		if err != nil {
			return err
		}
		updated, err := transaction.sql.ExecContext(ctx,
			fmt.Sprintf(`UPDATE %s SET deleted_at_unix_micros = ? WHERE id = ? AND deleted_at_unix_micros IS NULL`, table),
			micros, input.Authority.Target.ID())
		if err != nil {
			return err
		}
		affected, err := updated.RowsAffected()
		if err != nil {
			return err
		}
		if affected != 1 {
			return sql.ErrNoRows
		}
		if input.Authority.Target.Kind() == domain.UserDataDeletionProject {
			if _, err := transaction.sql.ExecContext(ctx,
				`UPDATE repositories SET deleted_at_unix_micros = ? WHERE project_id = ? AND deleted_at_unix_micros IS NULL`,
				micros, input.Authority.Target.ID()); err != nil {
				return err
			}
			if _, err := transaction.sql.ExecContext(ctx,
				`UPDATE threads SET deleted_at_unix_micros = ? WHERE project_id = ? AND deleted_at_unix_micros IS NULL`,
				micros, input.Authority.Target.ID()); err != nil {
				return err
			}
		}
		_, err = transaction.sql.ExecContext(ctx,
			`INSERT INTO user_data_deletions (
				id, target_kind, target_id, confirmation_sha256, reason_redacted,
				requested_at_unix_micros, tombstoned_at_unix_micros
			) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			input.Authority.ID, input.Authority.Target.Kind(), input.Authority.Target.ID(),
			digest, input.ReasonRedacted, micros, micros)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return UserDataDeletion{}, typedError(ErrNotFound, "tombstone user data", err)
	}
	if err != nil {
		return UserDataDeletion{}, repositoryWriteError("tombstone user data", err)
	}
	return result, nil
}

// PurgeUserData irreversibly erases exactly the tombstoned lineage bound to
// authority. Immutable-history delete guards are suspended only inside this
// transaction and are restored before its orphan check and commit.
func (repositories *Repositories) PurgeUserData(
	ctx context.Context,
	authority domain.UserDataDeletionAuthority,
) (UserDataDeletion, error) {
	if err := authority.Validate(); err != nil {
		return UserDataDeletion{}, err
	}
	var result UserDataDeletion
	err := repositories.database.RunInTransaction(ctx, func(transaction *Transaction) error {
		stored, err := readUserDataDeletion(ctx, transaction.sql, authority.ID)
		if err != nil {
			return err
		}
		if stored.Authority.Target != authority.Target ||
			deletionConfirmationDigest(authority.Confirmation) != deletionConfirmationDigest(stored.Authority.Confirmation) {
			return errors.New("deletion authority does not match the tombstoned target")
		}
		if stored.PurgedAt != nil {
			return errors.New("user data has already been purged")
		}
		table, err := deletionTargetTable(authority.Target.Kind())
		if err != nil {
			return err
		}
		var tombstoned int64
		if err := transaction.sql.QueryRowContext(ctx,
			fmt.Sprintf(`SELECT deleted_at_unix_micros FROM %s WHERE id = ?`, table),
			authority.Target.ID()).Scan(&tombstoned); err != nil {
			return err
		}
		triggers, err := suspendDeleteGuards(ctx, transaction.sql)
		if err != nil {
			return err
		}
		if _, err := transaction.sql.ExecContext(ctx, `PRAGMA defer_foreign_keys = ON`); err != nil {
			return err
		}
		if _, err := transaction.sql.ExecContext(ctx,
			fmt.Sprintf(`DELETE FROM %s WHERE id = ?`, table), authority.Target.ID()); err != nil {
			return err
		}
		if err := removeForeignKeyOrphans(ctx, transaction.sql); err != nil {
			return err
		}
		if err := restoreDeleteGuards(ctx, transaction.sql, triggers); err != nil {
			return err
		}
		_, micros := repositories.timestamp()
		if _, err := transaction.sql.ExecContext(ctx,
			`UPDATE user_data_deletions SET purged_at_unix_micros = ? WHERE id = ? AND purged_at_unix_micros IS NULL`,
			micros, authority.ID); err != nil {
			return err
		}
		if err := ensureNoForeignKeyViolations(ctx, transaction.sql); err != nil {
			return err
		}
		purged := repositoryTime(micros)
		stored.PurgedAt = &purged
		result = stored
		return nil
	})
	if err != nil {
		return UserDataDeletion{}, repositoryWriteError("purge user data", err)
	}
	return result, nil
}

type storedDeleteTrigger struct {
	name string
	sql  string
}

type deletionSQL interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func suspendDeleteGuards(ctx context.Context, queryer deletionSQL) ([]storedDeleteTrigger, error) {
	rows, err := queryer.QueryContext(ctx,
		`SELECT name, sql FROM sqlite_schema
		 WHERE type = 'trigger' AND sql IS NOT NULL
		   AND lower(sql) LIKE '%before delete%'
		   AND tbl_name != 'user_data_deletions'
		 ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var triggers []storedDeleteTrigger
	for rows.Next() {
		var trigger storedDeleteTrigger
		if err := rows.Scan(&trigger.name, &trigger.sql); err != nil {
			return nil, err
		}
		triggers = append(triggers, trigger)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, trigger := range triggers {
		if _, err := queryer.ExecContext(ctx, `DROP TRIGGER `+quoteSQLiteIdentifier(trigger.name)); err != nil {
			return nil, err
		}
	}
	return triggers, nil
}

func restoreDeleteGuards(ctx context.Context, queryer deletionSQL, triggers []storedDeleteTrigger) error {
	for _, trigger := range triggers {
		if _, err := queryer.ExecContext(ctx, trigger.sql); err != nil {
			return fmt.Errorf("restore delete guard %s: %w", trigger.name, err)
		}
	}
	return nil
}

type foreignKeyRelation struct {
	child, parent string
	from, to      []string
}

func removeForeignKeyOrphans(ctx context.Context, queryer deletionSQL) error {
	relations, err := loadForeignKeyRelations(ctx, queryer)
	if err != nil {
		return err
	}
	for pass := 0; pass <= len(relations); pass++ {
		removed := int64(0)
		for _, relation := range relations {
			var present, join []string
			for index := range relation.from {
				child := "c." + quoteSQLiteIdentifier(relation.from[index])
				parent := "p." + quoteSQLiteIdentifier(relation.to[index])
				present = append(present, child+" IS NOT NULL")
				join = append(join, parent+" = "+child)
			}
			statement := fmt.Sprintf(
				`DELETE FROM %s AS c WHERE %s AND NOT EXISTS (SELECT 1 FROM %s AS p WHERE %s)`,
				quoteSQLiteIdentifier(relation.child), strings.Join(present, " AND "),
				quoteSQLiteIdentifier(relation.parent), strings.Join(join, " AND "))
			outcome, err := queryer.ExecContext(ctx, statement)
			if err != nil {
				return fmt.Errorf("purge orphaned rows from %s: %w", relation.child, err)
			}
			count, err := outcome.RowsAffected()
			if err != nil {
				return err
			}
			removed += count
		}
		if removed == 0 {
			return ensureNoForeignKeyViolations(ctx, queryer)
		}
	}
	return errors.New("foreign-key lineage purge did not converge")
}

func loadForeignKeyRelations(ctx context.Context, queryer deletionSQL) ([]foreignKeyRelation, error) {
	rows, err := queryer.QueryContext(ctx,
		`SELECT name FROM sqlite_schema WHERE type = 'table' AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			rows.Close()
			return nil, err
		}
		tables = append(tables, table)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	var relations []foreignKeyRelation
	for _, table := range tables {
		foreignRows, err := queryer.QueryContext(ctx, `PRAGMA foreign_key_list(`+quoteSQLiteIdentifier(table)+`)`)
		if err != nil {
			return nil, err
		}
		byID := map[int]*foreignKeyRelation{}
		var order []int
		for foreignRows.Next() {
			var id, sequence int
			var parent, from, to, onUpdate, onDelete, match string
			if err := foreignRows.Scan(&id, &sequence, &parent, &from, &to, &onUpdate, &onDelete, &match); err != nil {
				foreignRows.Close()
				return nil, err
			}
			relation := byID[id]
			if relation == nil {
				relation = &foreignKeyRelation{child: table, parent: parent}
				byID[id] = relation
				order = append(order, id)
			}
			relation.from = append(relation.from, from)
			relation.to = append(relation.to, to)
		}
		if err := foreignRows.Close(); err != nil {
			return nil, err
		}
		sort.Ints(order)
		for _, id := range order {
			relations = append(relations, *byID[id])
		}
	}
	return relations, nil
}

func ensureNoForeignKeyViolations(ctx context.Context, queryer deletionSQL) error {
	rows, err := queryer.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		var table, parent string
		var rowID sql.NullInt64
		var foreignKey int
		if err := rows.Scan(&table, &rowID, &parent, &foreignKey); err != nil {
			return err
		}
		return fmt.Errorf("foreign-key violation remains in %s referencing %s", table, parent)
	}
	return rows.Err()
}

func readUserDataDeletion(ctx context.Context, queryer deletionSQL, id string) (UserDataDeletion, error) {
	var (
		result                         UserDataDeletion
		kind, targetID, digest, reason string
		requested, tombstoned          int64
		purged                         sql.NullInt64
	)
	err := queryer.QueryRowContext(ctx,
		`SELECT target_kind, target_id, confirmation_sha256, reason_redacted,
		        requested_at_unix_micros, tombstoned_at_unix_micros, purged_at_unix_micros
		 FROM user_data_deletions WHERE id = ?`, id).Scan(
		&kind, &targetID, &digest, &reason, &requested, &tombstoned, &purged)
	if err != nil {
		return UserDataDeletion{}, err
	}
	var target domain.UserDataDeletionTarget
	switch domain.UserDataDeletionTargetKind(kind) {
	case domain.UserDataDeletionProject:
		id, parseErr := domain.ParseProjectID(targetID)
		if parseErr != nil {
			return UserDataDeletion{}, parseErr
		}
		target = domain.ProjectUserDataDeletionTarget(id)
	case domain.UserDataDeletionThread:
		id, parseErr := domain.ParseThreadID(targetID)
		if parseErr != nil {
			return UserDataDeletion{}, parseErr
		}
		target = domain.ThreadUserDataDeletionTarget(id)
	default:
		return UserDataDeletion{}, errors.New("stored deletion target kind is invalid")
	}
	confirmation := target.ConfirmationText()
	if deletionConfirmationDigest(confirmation) != digest {
		return UserDataDeletion{}, errors.New("stored deletion confirmation digest is invalid")
	}
	result = UserDataDeletion{
		Authority: domain.UserDataDeletionAuthority{ID: id, Target: target, Confirmation: confirmation},
		Reason:    reason, RequestedAt: repositoryTime(requested), TombstonedAt: repositoryTime(tombstoned),
	}
	if purged.Valid {
		value := repositoryTime(purged.Int64)
		result.PurgedAt = &value
	}
	return result, nil
}

func ensureDeletionTargetIsQuiescent(ctx context.Context, queryer deletionSQL, target domain.UserDataDeletionTarget) error {
	var predicate string
	switch target.Kind() {
	case domain.UserDataDeletionProject:
		predicate = `threads.project_id = ?`
	case domain.UserDataDeletionThread:
		predicate = `threads.id = ?`
	default:
		return fmt.Errorf("unsupported deletion target kind %q", target.Kind())
	}
	var active int
	err := queryer.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM tasks JOIN threads ON threads.id = tasks.thread_id
		 WHERE `+predicate+`
		   AND tasks.state NOT IN ('completed', 'failed', 'cancelled', 'rolled-back')`,
		target.ID()).Scan(&active)
	if err != nil {
		return err
	}
	if active != 0 {
		return errors.New("cannot delete user data while its tasks are active")
	}
	return nil
}

func deletionTargetTable(kind domain.UserDataDeletionTargetKind) (string, error) {
	switch kind {
	case domain.UserDataDeletionProject:
		return "projects", nil
	case domain.UserDataDeletionThread:
		return "threads", nil
	default:
		return "", fmt.Errorf("unsupported deletion target kind %q", kind)
	}
}

func deletionConfirmationDigest(confirmation string) string {
	digest := sha256.Sum256([]byte(confirmation))
	return hex.EncodeToString(digest[:])
}

func quoteSQLiteIdentifier(value string) string {
	return `"` + strings.ReplaceAll(value, `"`, `""`) + `"`
}

// Keep the compile-time assertion close to the implementation: every method
// in the authority-bearing contract must remain implemented by Repositories.
var _ UserDataDeletionOperations = (*Repositories)(nil)
