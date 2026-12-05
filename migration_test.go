package gosqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/z46-dev/gosqlite"
)

// TestMigrateAppliesAndRemembersVersionedChanges verifies ordered transactional migration callbacks.
func TestMigrateAppliesAndRemembersVersionedChanges(t *testing.T) {
	var (
		driver       *gosqlite.Driver
		migratedName string
		firstCalls   int
		secondCalls  int
		err          error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	var migrations []gosqlite.Migration = []gosqlite.Migration{
		{
			Version: 1,
			Name:    "create customers",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				firstCalls++
				if _, txErr = tx.ExecContext(ctx, `CREATE TABLE "customers" ("id" INTEGER PRIMARY KEY, "name" TEXT NOT NULL)`); txErr != nil {
					return
				}

				_, txErr = tx.ExecContext(ctx, `INSERT INTO "customers" ("id", "name") VALUES (?, ?)`, 1, "Ada")
				return
			},
		},
		{
			Version: 2,
			Name:    "add display name",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				secondCalls++
				if _, txErr = tx.ExecContext(ctx, `ALTER TABLE "customers" ADD COLUMN "display_name" TEXT`); txErr != nil {
					return
				}

				if _, txErr = tx.ExecContext(ctx, `UPDATE "customers" SET "display_name" = ? || "name"`, "Ms. "); txErr != nil {
					return
				}

				var rows *sql.Rows
				if rows, txErr = tx.QueryContext(ctx, `SELECT "display_name" FROM "customers" WHERE "id" = ?`, 1); txErr != nil {
					return
				}

				defer rows.Close()

				if !rows.Next() {
					txErr = errors.New("migration backfill did not return a row")
					return
				}

				if txErr = rows.Scan(&migratedName); txErr != nil {
					return
				}

				if txErr = rows.Err(); txErr != nil {
					return
				}

				txErr = rows.Close()
				return
			},
		},
	}

	if err = driver.Migrate(context.Background(), migrations[1], migrations[0]); err != nil {
		t.Fatal(err)
	}

	if err = driver.Migrate(context.Background(), migrations...); err != nil {
		t.Fatal(err)
	}

	if migratedName != "Ms. Ada" || firstCalls != 1 || secondCalls != 1 {
		t.Fatalf("unexpected migration results: name=%q first=%d second=%d", migratedName, firstCalls, secondCalls)
	}

	migrations[1].Name = "renamed applied migration"
	if err = driver.Migrate(context.Background(), migrations...); err == nil {
		t.Fatal("expected changing an applied migration name to fail")
	}

	if err = driver.Migrate(context.Background()); err == nil {
		t.Fatal("expected missing applied migrations to fail")
	}
}

// TestMigrateRollsBackFailedStep verifies schema work and history records roll back together.
func TestMigrateRollsBackFailedStep(t *testing.T) {
	var (
		driver      *gosqlite.Driver
		failSecond  bool = true
		firstCalls  int
		secondCalls int
		err         error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	var migrations []gosqlite.Migration = []gosqlite.Migration{
		{
			Version: 1,
			Name:    "create first table",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				firstCalls++
				_, txErr = tx.ExecContext(ctx, `CREATE TABLE "first_table" ("id" INTEGER PRIMARY KEY)`)
				return
			},
		},
		{
			Version: 2,
			Name:    "create second table",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				secondCalls++
				if _, txErr = tx.ExecContext(ctx, `CREATE TABLE "second_table" ("id" INTEGER PRIMARY KEY)`); txErr != nil {
					return
				}
				if failSecond {
					txErr = errors.New("planned migration failure")
				}
				return
			},
		},
	}

	if err = driver.Migrate(context.Background(), migrations...); err == nil {
		t.Fatal("expected second migration to fail")
	}

	failSecond = false
	if err = driver.Migrate(context.Background(), migrations...); err != nil {
		t.Fatal(err)
	}

	if err = driver.Migrate(context.Background(), migrations...); err != nil {
		t.Fatal(err)
	}

	if firstCalls != 1 || secondCalls != 2 {
		t.Fatalf("migration callbacks ran unexpected number of times: first=%d second=%d", firstCalls, secondCalls)
	}
}
