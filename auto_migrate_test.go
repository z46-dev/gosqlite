package gosqlite_test

import (
	"context"
	"testing"

	"github.com/z46-dev/gosqlite"
)

type autoMigrateRecord struct {
	ID       int64   `gosqlite:"id,pKey"`
	Name     string  `gosqlite:"name,notNull"`
	Optional *string `gosqlite:"optional"`
}

type autoMigrateUnsafe struct {
	ID   int64  `gosqlite:"id,pKey"`
	Name string `gosqlite:"name"`
	Age  int64  `gosqlite:"age"`
}

// TestAutoMigrateAddsNullableColumnsPreservingRows verifies safe additive updates.
func TestAutoMigrateAddsNullableColumnsPreservingRows(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[autoMigrateRecord]
		rows   []*autoMigrateRecord
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	var migrations []gosqlite.Migration = []gosqlite.Migration{
		{
			Version: 1,
			Name:    "create auto migrate record table",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				if _, txErr = tx.ExecContext(ctx, `CREATE TABLE "autoMigrateRecord" ("id" INTEGER PRIMARY KEY, "name" TEXT NOT NULL)`); txErr != nil {
					return
				}

				_, txErr = tx.ExecContext(ctx, `INSERT INTO "autoMigrateRecord" ("id", "name") VALUES (?, ?)`, 1, "Ada")
				return
			},
		},
	}

	if err = driver.Migrate(context.Background(), migrations...); err != nil {
		t.Fatal(err)
	}

	var report gosqlite.AutoMigrationReport
	if table, report, err = gosqlite.AutoMigrate[autoMigrateRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if report.Created || len(report.AddedColumns) != 1 || report.AddedColumns[0] != "optional" {
		t.Fatalf("unexpected auto-migration report: %#v", report)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || rows[0].ID != 1 || rows[0].Name != "Ada" || rows[0].Optional != nil {
		t.Fatalf("existing row was not preserved with a NULL new field: %#v", rows)
	}

	var optional string = "present"
	if err = table.Insert(context.Background(), nil, &autoMigrateRecord{ID: 2, Name: "Grace", Optional: &optional}); err != nil {
		t.Fatal(err)
	}

	if _, report, err = gosqlite.AutoMigrate[autoMigrateRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if report.Created || len(report.AddedColumns) != 0 {
		t.Fatalf("unchanged schema reported changes: %#v", report)
	}
}

// TestAutoMigrateCreatesMissingTables verifies initial table creation and reporting.
func TestAutoMigrateCreatesMissingTables(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[autoMigrateRecord]
		report gosqlite.AutoMigrationReport
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, report, err = gosqlite.AutoMigrate[autoMigrateRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if table == nil || report.Table != "autoMigrateRecord" || !report.Created || len(report.AddedColumns) != 0 {
		t.Fatalf("unexpected create report: %#v", report)
	}
}

// TestAutoMigrateRejectsUnsafeColumns leaves required backfills to explicit migrations.
func TestAutoMigrateRejectsUnsafeColumns(t *testing.T) {
	var (
		driver *gosqlite.Driver
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	var migrations []gosqlite.Migration = []gosqlite.Migration{
		{
			Version: 1,
			Name:    "create auto migrate unsafe table",
			Up: func(ctx context.Context, tx *gosqlite.Tx) (txErr error) {
				_, txErr = tx.ExecContext(ctx, `CREATE TABLE "autoMigrateUnsafe" ("id" INTEGER PRIMARY KEY, "name" TEXT)`)
				return
			},
		},
	}

	if err = driver.Migrate(context.Background(), migrations...); err != nil {
		t.Fatal(err)
	}

	if _, _, err = gosqlite.AutoMigrate[autoMigrateUnsafe](context.Background(), driver); err == nil {
		t.Fatal("expected a non-pointer addition to require an explicit migration")
	}
}
