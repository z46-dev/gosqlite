package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	_ "modernc.org/sqlite"
)

// Open opens a SQLite database and configures foreign key enforcement.
func Open(path string) (driver *Driver, err error) {
	if strings.TrimSpace(path) == "" {
		err = errors.New("database path must not be empty")
		return
	}

	var dsn string = path
	if strings.Contains(dsn, "?") {
		dsn += "&_foreign_keys=on"
	} else {
		dsn += "?_foreign_keys=on"
	}

	var db *sql.DB
	if db, err = sql.Open("sqlite", dsn); err != nil {
		return
	}

	driver = &Driver{db: db}
	return
}

// Close closes the database connection pool.
func (d *Driver) Close() (err error) {
	if d == nil || d.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	err = d.db.Close()
	return
}

// Transaction runs fn atomically and rolls back if it returns an error.
func (d *Driver) Transaction(ctx context.Context, fn func(tx *Tx) (txErr error)) (err error) {
	if d == nil || d.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	if fn == nil {
		err = errors.New("transaction callback must not be nil")
		return
	}

	var tx *sql.Tx
	if tx, err = d.db.BeginTx(ctx, nil); err != nil {
		return
	}

	defer tx.Rollback()

	if err = fn(&Tx{driver: d, tx: tx}); err != nil {
		var rollbackErr error
		if rollbackErr = tx.Rollback(); rollbackErr != nil && !errors.Is(rollbackErr, sql.ErrTxDone) {
			err = fmt.Errorf("%w (rollback: %v)", err, rollbackErr)
		}

		return
	}

	err = tx.Commit()
	return
}
