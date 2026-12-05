package gosqlite

import (
	"context"
	"reflect"
	"testing"
)

type schemaValidationRecord struct {
	ID   int64  `gosqlite:"id,pKey"`
	Name string `gosqlite:"name"`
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
