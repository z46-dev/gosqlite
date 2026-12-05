package gosqlite

import (
	"context"
	"database/sql"
	"reflect"
	"testing"
)

type schemaValidationRecord struct {
	ID   int64  `gosqlite:"id,pKey"`
	Name string `gosqlite:"name"`
}

type autoMigrateRollbackRecord struct {
	ID    int64   `gosqlite:"id,pKey"`
	Name  string  `gosqlite:"name"`
	Added *string `gosqlite:"added"`
}

// TestCreateTableRejectsExistingSchemaMismatch ensures stale tables fail clearly.
func TestCreateTableRejectsExistingSchemaMismatch(t *testing.T) {
	var (
		driver *Driver
		err    error
	)

	if driver, err = Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if _, err = CreateTable[schemaValidationRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if _, err = driver.db.ExecContext(context.Background(), `ALTER TABLE "schemaValidationRecord" RENAME COLUMN "name" TO "renamed"`); err != nil {
		t.Fatal(err)
	}

	if _, err = CreateTable[schemaValidationRecord](context.Background(), driver); err == nil {
		t.Fatal("expected existing table schema mismatch to fail")
	}
}

// TestCreateTableRejectsUnexpectedUniqueConstraints detects constraints absent from the struct.
func TestCreateTableRejectsUnexpectedUniqueConstraints(t *testing.T) {
	var (
		driver *Driver
		err    error
	)

	if driver, err = Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if _, err = CreateTable[schemaValidationRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if _, err = driver.db.ExecContext(context.Background(), `CREATE UNIQUE INDEX "extra_unique_name" ON "schemaValidationRecord" ("name")`); err != nil {
		t.Fatal(err)
	}

	if _, err = CreateTable[schemaValidationRecord](context.Background(), driver); err == nil {
		t.Fatal("expected an unmodeled unique constraint to fail")
	}
}

// TestAssignJoinedUnsignedValuesRejectsOverflow protects signed-to-unsigned mapping.
func TestAssignJoinedUnsignedValuesRejectsOverflow(t *testing.T) {
	var value uint8
	var destination reflect.Value = reflect.ValueOf(&value).Elem()
	var err error

	if err = assignJoinedValue(destination, int64(200)); err != nil {
		t.Fatal(err)
	}
	if value != 200 {
		t.Fatalf("expected value 200, got %d", value)
	}

	if err = assignJoinedValue(destination, int64(-1)); err == nil {
		t.Fatal("expected negative input to fail unsigned conversion")
	}
	if err = assignJoinedValue(destination, int64(256)); err == nil {
		t.Fatal("expected overflowing input to fail unsigned conversion")
	}
}

// TestAutoMigrateRollsBackAdditionsOnSchemaMismatch keeps failed changes atomic.
func TestAutoMigrateRollsBackAdditionsOnSchemaMismatch(t *testing.T) {
	var (
		driver *Driver
		err    error
	)

	if driver, err = Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if _, err = driver.db.ExecContext(context.Background(), `CREATE TABLE "autoMigrateRollbackRecord" ("id" INTEGER PRIMARY KEY, "name" INTEGER)`); err != nil {
		t.Fatal(err)
	}

	if _, _, err = AutoMigrate[autoMigrateRollbackRecord](context.Background(), driver); err == nil {
		t.Fatal("expected existing column type mismatch to fail")
	}

	var (
		rows        *sql.Rows
		columnCount int
	)
	if rows, err = driver.db.QueryContext(context.Background(), `PRAGMA table_info("autoMigrateRollbackRecord")`); err != nil {
		t.Fatal(err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			sequence            int
			name, typeName      string
			notNull, primaryKey int
			defaultValue        sql.NullString
		)
		if err = rows.Scan(&sequence, &name, &typeName, &notNull, &defaultValue, &primaryKey); err != nil {
			t.Fatal(err)
		}
		columnCount++
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}

	if columnCount != 2 {
		t.Fatalf("failed auto-migration left %d columns, expected 2", columnCount)
	}
}
