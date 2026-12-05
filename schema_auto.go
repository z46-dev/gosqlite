package gosqlite

import (
	"context"
	"fmt"
	"reflect"
	"sort"
)

// AutoMigrationReport describes additive schema changes applied by AutoMigrate.
type AutoMigrationReport struct {
	Table        string
	Created      bool
	AddedColumns []string
}

// AutoMigrate creates a missing table or adds only nullable pointer columns.
func AutoMigrate[T any](ctx context.Context, driver *Driver) (table *Table[T], report AutoMigrationReport, err error) {
	if table, err = newTable[T](driver); err != nil {
		return
	}

	report.Table = table.name
	driver.schemaLock.Lock()
	defer driver.schemaLock.Unlock()

	err = driver.Transaction(ctx, func(tx *Tx) (txErr error) {
		var columns map[string]tableColumnSchema
		if columns, txErr = readTableColumns(ctx, tx, table.name); txErr != nil {
			return
		}

		if len(columns) == 0 {
			var statement string
			if statement, txErr = table.createStatement(); txErr != nil {
				return
			}

			if _, txErr = tx.ExecContext(ctx, statement); txErr != nil {
				return
			}

			report.Created = true
		} else {
			var expectedColumns map[string]bool = make(map[string]bool, len(table.fields))
			for _, field := range table.fields {
				expectedColumns[field.name] = true
			}

			for name := range columns {
				if !expectedColumns[name] {
					txErr = fmt.Errorf("existing table %q has unknown column %q; use an explicit migration to remove or rename it", table.name, name)
					return
				}
			}

			for _, field := range table.fields {
				if _, exists := columns[field.name]; exists {
					continue
				}

				if !isSafeAutoMigrationAddition(field) {
					txErr = fmt.Errorf("column %q cannot be added automatically; use an explicit migration for required or constrained columns", field.name)
					return
				}

				var columnType string
				if columnType, txErr = sqliteType(field.typeOf); txErr != nil {
					return
				}

				var statement string = "ALTER TABLE " + quoteIdentifier(table.name) + " ADD COLUMN " + quoteIdentifier(field.name) + " " + columnType
				if _, txErr = tx.ExecContext(ctx, statement); txErr != nil {
					return
				}

				report.AddedColumns = append(report.AddedColumns, field.name)
			}
		}

		txErr = validateTableSchema(ctx, tx, table)
		return
	})

	if err != nil {
		table = nil
		report = AutoMigrationReport{}
		return
	}

	sort.Strings(report.AddedColumns)
	return
}

func isSafeAutoMigrationAddition(field tableField) (safe bool) {
	safe = field.typeOf.Kind() == reflect.Pointer && !field.primary && !field.autoIncr && !field.unique && !field.notNull && field.foreignKey == nil
	return
}
