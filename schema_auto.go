package gosqlite

import (
	"context"
	"errors"
	"reflect"
)

// AutoMigrationReport describes proposed changes and any manual migration requirements.
type AutoMigrationReport struct {
	Table            string
	Created          bool
	AddedColumns     []string
	Tables           []AutoMigrationTableReport
	UnmanagedTables  []string
	ManualMigrations []AutoMigrationIssue
}

// AutoMigrate plans and immediately applies safe changes for one table.
func AutoMigrate[T any](ctx context.Context, driver *Driver) (table *Table[T], report AutoMigrationReport, err error) {
	if table, err = newTable[T](driver); err != nil {
		return
	}

	var (
		model    T
		strategy *AutoMigrationStrategy
	)

	if strategy, report, err = driver.CreateAutoMigrationStrategy(ctx, model); err != nil {
		table = nil
		return
	}

	if !report.CanApply() {
		err = errors.New("auto-migration requires an explicit migration")
		table = nil
		return
	}

	if err = driver.ApplyAutoMigrationStrategy(ctx, strategy); err != nil {
		table = nil
	}

	return
}

func isSafeAutoMigrationAddition(field tableField) (safe bool) {
	if field.primary || field.autoIncr || field.unique || field.notNull || field.foreignKey != nil {
		return
	}

	if field.typeOf.Kind() == reflect.Pointer {
		safe = true
		return
	}

	if _, err := autoMigrationDefault(field); err == nil {
		safe = true
	}

	return
}
