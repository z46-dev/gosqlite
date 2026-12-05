package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Migration is an immutable, versioned change to the database schema or data.
type Migration struct {
	Version int64
	Name    string
	Up      func(ctx context.Context, tx *Tx) (err error)
}

// Migrate applies unapplied migrations in ascending version order.
func (d *Driver) Migrate(ctx context.Context, migrations ...Migration) (err error) {
	if d == nil || d.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	d.schemaLock.Lock()
	defer d.schemaLock.Unlock()

	var (
		ordered             []Migration         = append([]Migration(nil), migrations...)
		migrationsByVersion map[int64]Migration = make(map[int64]Migration, len(migrations))
	)

	sort.Slice(ordered, func(left int, right int) (less bool) {
		less = ordered[left].Version < ordered[right].Version
		return
	})

	for _, migration := range ordered {
		if migration.Version <= 0 {
			err = errors.New("migration version must be positive")
			return
		}

		if strings.TrimSpace(migration.Name) == "" {
			err = fmt.Errorf("migration %d must have a name", migration.Version)
			return
		}

		if migration.Up == nil {
			err = fmt.Errorf("migration %d must have an up function", migration.Version)
			return
		}

		if _, exists := migrationsByVersion[migration.Version]; exists {
			err = fmt.Errorf("duplicate migration version %d", migration.Version)
			return
		}

		migrationsByVersion[migration.Version] = migration
	}

	if _, err = d.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS "__gosqlite_migrations" (
		"version" INTEGER PRIMARY KEY,
		"name" TEXT NOT NULL,
		"applied_at" TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	)`); err != nil {
		return
	}

	var (
		rows    *sql.Rows
		applied map[int64]string = make(map[int64]string)
		latest  int64
	)

	if rows, err = d.db.QueryContext(ctx, `SELECT "version", "name" FROM "__gosqlite_migrations" ORDER BY "version"`); err != nil {
		return
	}

	defer rows.Close()

	for rows.Next() {
		var (
			version int64
			name    string
		)

		if err = rows.Scan(&version, &name); err != nil {
			err = errors.Join(err, rows.Close())
			return
		}

		applied[version] = name
		if version > latest {
			latest = version
		}
	}

	if err = rows.Err(); err != nil {
		err = errors.Join(err, rows.Close())
		return
	}

	if err = rows.Close(); err != nil {
		return
	}

	for version, appliedName := range applied {
		var (
			migration Migration
			exists    bool
		)

		if migration, exists = migrationsByVersion[version]; !exists {
			err = fmt.Errorf("applied migration %d %q is missing from the migration list", version, appliedName)
			return
		}

		if migration.Name != appliedName {
			err = fmt.Errorf("migration %d name changed from %q to %q", version, appliedName, migration.Name)
			return
		}
	}

	for _, migration := range ordered {
		if _, exists := applied[migration.Version]; exists {
			continue
		}

		if migration.Version <= latest {
			err = fmt.Errorf("migration %d is older than the latest applied migration %d", migration.Version, latest)
			return
		}

		if err = d.Transaction(ctx, func(tx *Tx) (txErr error) {
			if txErr = migration.Up(ctx, tx); txErr != nil {
				return
			}

			_, txErr = tx.ExecContext(ctx, `INSERT INTO "__gosqlite_migrations" ("version", "name") VALUES (?, ?)`, migration.Version, migration.Name)
			return
		}); err != nil {
			err = fmt.Errorf("apply migration %d %q: %w", migration.Version, migration.Name, err)
			return
		}

		latest = migration.Version
	}

	return
}

// ExecContext executes a parameterized statement within the transaction.
func (tx *Tx) ExecContext(ctx context.Context, statement string, args ...any) (result sql.Result, err error) {
	if tx == nil || tx.tx == nil {
		err = errors.New("transaction is not initialized")
		return
	}

	result, err = tx.tx.ExecContext(ctx, statement, args...)
	return
}

// QueryContext runs a parameterized query within the transaction.
func (tx *Tx) QueryContext(ctx context.Context, statement string, args ...any) (rows *sql.Rows, err error) {
	if tx == nil || tx.tx == nil {
		err = errors.New("transaction is not initialized")
		return
	}

	rows, err = tx.tx.QueryContext(ctx, statement, args...)
	return
}
