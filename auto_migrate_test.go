package gosqlite_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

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
	Age  int64  `gosqlite:"age,notNull"`
}

type autoStrategyExisting struct {
	ID   int64   `gosqlite:"id,pKey"`
	Name string  `gosqlite:"name,notNull"`
	Note *string `gosqlite:"note"`
}

type autoStrategyNew struct {
	ID int64 `gosqlite:"id,pKey"`
}

type autoStrategyManual struct {
	ID   int64  `gosqlite:"id,pKey"`
	Name string `gosqlite:"name"`
	Age  int64  `gosqlite:"age,notNull"`
}

type autoMigrateTimeRecord struct {
	ID        int64     `gosqlite:"id,pKey"`
	Name      string    `gosqlite:"name"`
	CreatedAt time.Time `gosqlite:"created_at"`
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

// TestAutoMigrationStrategyPlansThenAppliesAllTables verifies review precedes atomic application.
func TestAutoMigrationStrategyPlansThenAppliesAllTables(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		strategy *gosqlite.AutoMigrationStrategy
		report   gosqlite.AutoMigrationReport
		err      error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txErr error) {
		_, txErr = tx.ExecContext(context.Background(), `CREATE TABLE "autoStrategyExisting" ("id" INTEGER PRIMARY KEY, "name" TEXT NOT NULL)`)
		return
	}); err != nil {
		t.Fatal(err)
	}

	if strategy, report, err = driver.CreateAutoMigrationStrategy(context.Background(), autoStrategyExisting{}, autoStrategyNew{}); err != nil {
		t.Fatal(err)
	}

	if !report.CanApply() || len(report.Tables) != 2 || report.Tables[0].Table != "autoStrategyExisting" || len(report.Tables[0].AddedColumns) != 1 || report.Tables[0].AddedColumns[0] != "note" || !report.Tables[1].Created {
		t.Fatalf("unexpected strategy report: %#v", report)
	}

	var tableCount int
	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txErr error) {
		var rows *sql.Rows
		if rows, txErr = tx.QueryContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name IN (?, ?)`, "autoStrategyExisting", "autoStrategyNew"); txErr != nil {
			return
		}

		defer rows.Close()
		if !rows.Next() {
			txErr = rows.Err()
			return
		}

		txErr = rows.Scan(&tableCount)
		return
	}); err != nil {
		t.Fatal(err)
	}

	if tableCount != 1 {
		t.Fatalf("planning changed the database; found %d managed tables", tableCount)
	}

	if err = driver.ApplyAutoMigrationStrategy(context.Background(), strategy); err != nil {
		t.Fatal(err)
	}

	if _, err = gosqlite.CreateTable[autoStrategyExisting](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if _, err = gosqlite.CreateTable[autoStrategyNew](context.Background(), driver); err != nil {
		t.Fatal(err)
	}
}

// TestAutoMigrationStrategyBlocksManualChanges verifies unresolved schema changes block every operation.
func TestAutoMigrationStrategyBlocksManualChanges(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		strategy *gosqlite.AutoMigrationStrategy
		report   gosqlite.AutoMigrationReport
		err      error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txErr error) {
		_, txErr = tx.ExecContext(context.Background(), `CREATE TABLE "autoStrategyManual" ("id" INTEGER PRIMARY KEY, "name" TEXT)`)
		return
	}); err != nil {
		t.Fatal(err)
	}

	if strategy, report, err = driver.CreateAutoMigrationStrategy(context.Background(), autoStrategyManual{}, autoStrategyNew{}); err != nil {
		t.Fatal(err)
	}

	if report.CanApply() || len(report.ManualMigrations) != 1 || !report.Tables[1].Created {
		t.Fatalf("expected a manual issue and a planned new table: %#v", report)
	}

	if err = driver.ApplyAutoMigrationStrategy(context.Background(), strategy); err == nil {
		t.Fatal("expected strategy with manual issues to be rejected")
	}
}

// TestAutoMigrationStrategyRejectsStalePlans verifies schema drift requires replanning.
func TestAutoMigrationStrategyRejectsStalePlans(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		strategy *gosqlite.AutoMigrationStrategy
		err      error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if strategy, _, err = driver.CreateAutoMigrationStrategy(context.Background(), autoStrategyNew{}); err != nil {
		t.Fatal(err)
	}

	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txErr error) {
		_, txErr = tx.ExecContext(context.Background(), `CREATE TABLE "externalChange" ("id" INTEGER)`)
		return
	}); err != nil {
		t.Fatal(err)
	}

	if err = driver.ApplyAutoMigrationStrategy(context.Background(), strategy); err == nil {
		t.Fatal("expected schema drift to reject the stale strategy")
	}
}

// TestAutoMigrationAddsTimeValue verifies old rows receive the zero time value.
func TestAutoMigrationAddsTimeValue(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		strategy *gosqlite.AutoMigrationStrategy
		report   gosqlite.AutoMigrationReport
		table    *gosqlite.Table[autoMigrateTimeRecord]
		rows     []*autoMigrateTimeRecord
		err      error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txErr error) {
		if _, txErr = tx.ExecContext(context.Background(), `CREATE TABLE "autoMigrateTimeRecord" ("id" INTEGER PRIMARY KEY, "name" TEXT)`); txErr != nil {
			return
		}
		_, txErr = tx.ExecContext(context.Background(), `INSERT INTO "autoMigrateTimeRecord" ("id", "name") VALUES (?, ?)`, 1, "existing")
		return
	}); err != nil {
		t.Fatal(err)
	}

	if strategy, report, err = driver.CreateAutoMigrationStrategy(context.Background(), autoMigrateTimeRecord{}); err != nil {
		t.Fatal(err)
	}

	if !report.CanApply() || len(report.ManualMigrations) != 0 || len(report.Tables) != 1 || len(report.Tables[0].AddedColumns) != 1 || report.Tables[0].AddedColumns[0] != "created_at" {
		t.Fatalf("time.Time addition should be safe: %#v", report)
	}

	if err = driver.ApplyAutoMigrationStrategy(context.Background(), strategy); err != nil {
		t.Fatal(err)
	}

	if table, err = gosqlite.CreateTable[autoMigrateTimeRecord](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || rows[0].Name != "existing" || !rows[0].CreatedAt.IsZero() {
		t.Fatalf("old row did not receive the zero time value: %#v", rows)
	}
}
