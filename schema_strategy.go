package gosqlite

import (
	"context"
	"database/sql"
	sqldriver "database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

// AutoMigrationTableReport describes the planned changes for one managed table.
type AutoMigrationTableReport struct {
	Table        string
	Created      bool
	AddedColumns []string
}

// AutoMigrationIssue describes a change that needs a manual migration.
type AutoMigrationIssue struct {
	Table  string
	Reason string
}

// AutoMigrationStrategy holds a reviewed database-wide additive migration plan.
type AutoMigrationStrategy struct {
	driver        *Driver
	tables        []*Table[any]
	changes       []autoMigrationChange
	report        AutoMigrationReport
	schemaVersion int
	applied       bool
}

type autoMigrationChange struct {
	table      *Table[any]
	create     bool
	addColumns []tableField
}

// CreateAutoMigrationStrategy plans safe changes for the supplied row structs.
func (d *Driver) CreateAutoMigrationStrategy(ctx context.Context, models ...any) (strategy *AutoMigrationStrategy, report AutoMigrationReport, err error) {
	if d == nil || d.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	if len(models) == 0 {
		err = errors.New("auto-migration strategy requires at least one model struct")
		return
	}

	strategy = &AutoMigrationStrategy{driver: d}
	var modelNames map[string]bool = make(map[string]bool, len(models))
	for _, model := range models {
		var table *Table[any]
		if table, err = newDynamicTable(d, model); err != nil {
			strategy = nil
			return
		}

		if modelNames[table.name] {
			err = fmt.Errorf("multiple models map to table %q", table.name)
			strategy = nil
			return
		}

		modelNames[table.name] = true
		strategy.tables = append(strategy.tables, table)
	}

	d.schemaLock.Lock()
	defer d.schemaLock.Unlock()

	err = d.Transaction(ctx, func(tx *Tx) (txErr error) {
		if strategy.schemaVersion, txErr = readSchemaVersion(ctx, tx); txErr != nil {
			return
		}

		var existingTables map[string]bool
		if existingTables, txErr = readUserTables(ctx, tx); txErr != nil {
			return
		}

		for tableName := range existingTables {
			if !modelNames[tableName] {
				strategy.report.UnmanagedTables = append(strategy.report.UnmanagedTables, tableName)
			}
		}

		for _, table := range strategy.tables {
			var tableReport AutoMigrationTableReport = AutoMigrationTableReport{Table: table.name}
			if !existingTables[table.name] {
				tableReport.Created = true
				strategy.changes = append(strategy.changes, autoMigrationChange{table: table, create: true})
				strategy.report.Tables = append(strategy.report.Tables, tableReport)
				continue
			}

			var columns map[string]tableColumnSchema
			if columns, txErr = readTableColumns(ctx, tx, table.name); txErr != nil {
				return
			}

			var (
				manualIssues []string
				addColumns   []tableField
				existing     []tableField
				expected     map[string]bool = make(map[string]bool, len(table.fields))
			)

			for _, field := range table.fields {
				expected[field.name] = true
			}

			for name := range columns {
				if !expected[name] {
					manualIssues = append(manualIssues, fmt.Sprintf("existing column %q is not in the model; rename or remove it with an explicit migration", name))
				}
			}

			for _, field := range table.fields {
				column, exists := columns[field.name]
				if !exists {
					if !isSafeAutoMigrationAddition(field) {
						manualIssues = append(manualIssues, fmt.Sprintf("new column %q is required or constrained and needs a manual migration", field.name))
						continue
					}

					addColumns = append(addColumns, field)
					tableReport.AddedColumns = append(tableReport.AddedColumns, field.name)
					continue
				}

				existing = append(existing, field)

				var expectedType string
				if expectedType, txErr = sqliteType(field.typeOf); txErr != nil {
					return
				}

				if !strings.EqualFold(column.typeName, expectedType) {
					manualIssues = append(manualIssues, fmt.Sprintf("column %q has type %q; model requires %q", field.name, column.typeName, expectedType))
				}

				var expectedPrimaryKey int
				if field.primary {
					expectedPrimaryKey = 1
				}

				if column.primaryKey != expectedPrimaryKey {
					manualIssues = append(manualIssues, fmt.Sprintf("column %q has a different primary-key setting", field.name))
				}

				var expectedNotNull int
				if field.notNull {
					expectedNotNull = 1
				}

				if column.notNull != expectedNotNull {
					manualIssues = append(manualIssues, fmt.Sprintf("column %q has a different NOT NULL setting", field.name))
				}
			}

			if len(manualIssues) == 0 && len(existing) == len(columns) {
				var existingTable *Table[any] = &Table[any]{
					driver: table.driver,
					name:   table.name,
					typeOf: table.typeOf,
					fields: existing,
					byName: table.byName,
					key:    table.key,
				}

				var validationErr error
				if validationErr = validateTableSchema(ctx, tx, existingTable); validationErr != nil {
					manualIssues = append(manualIssues, validationErr.Error())
				}
			}

			for _, reason := range manualIssues {
				strategy.report.ManualMigrations = append(strategy.report.ManualMigrations, AutoMigrationIssue{Table: table.name, Reason: reason})
			}

			if len(addColumns) > 0 {
				strategy.changes = append(strategy.changes, autoMigrationChange{table: table, addColumns: addColumns})
			}

			sort.Strings(tableReport.AddedColumns)
			strategy.report.Tables = append(strategy.report.Tables, tableReport)
		}

		if len(strategy.report.Tables) == 1 {
			strategy.report.Table = strategy.report.Tables[0].Table
			strategy.report.Created = strategy.report.Tables[0].Created
			strategy.report.AddedColumns = append(strategy.report.AddedColumns, strategy.report.Tables[0].AddedColumns...)
		}

		return
	})

	if err != nil {
		strategy = nil
		return
	}

	sort.Strings(strategy.report.UnmanagedTables)
	strategy.report.ManualMigrations = sortAutoMigrationIssues(strategy.report.ManualMigrations)
	report = cloneAutoMigrationReport(strategy.report)
	return
}

// ApplyAutoMigrationStrategy accepts and applies a safe, current strategy atomically.
func (d *Driver) ApplyAutoMigrationStrategy(ctx context.Context, strategy *AutoMigrationStrategy) (err error) {
	if d == nil || d.db == nil || strategy == nil || strategy.driver != d {
		err = ErrDatabaseNotInitialized
		return
	}

	if len(strategy.report.ManualMigrations) > 0 {
		err = errors.New("auto-migration strategy has manual migration issues")
		return
	}

	d.schemaLock.Lock()
	defer d.schemaLock.Unlock()
	if strategy.applied {
		err = errors.New("auto-migration strategy has already been applied")
		return
	}

	err = d.Transaction(ctx, func(tx *Tx) (txErr error) {
		var currentSchemaVersion int
		if currentSchemaVersion, txErr = readSchemaVersion(ctx, tx); txErr != nil {
			return
		}

		if currentSchemaVersion != strategy.schemaVersion {
			txErr = errors.New("database schema changed after the auto-migration strategy was created; create a new strategy")
			return
		}

		for _, change := range strategy.changes {
			if change.create {
				var statement string
				if statement, txErr = change.table.createStatement(); txErr != nil {
					return
				}

				if _, txErr = tx.ExecContext(ctx, statement); txErr != nil {
					txErr = fmt.Errorf("create table %q: %w", change.table.name, txErr)
					return
				}

				continue
			}

			for _, field := range change.addColumns {
				var columnType string
				if columnType, txErr = sqliteType(field.typeOf); txErr != nil {
					return
				}

				var statement string = "ALTER TABLE " + quoteIdentifier(change.table.name) + " ADD COLUMN " + quoteIdentifier(field.name) + " " + columnType
				if field.typeOf.Kind() != reflect.Pointer {
					var defaultValue string
					if defaultValue, txErr = autoMigrationDefault(field); txErr != nil {
						return
					}

					statement += " DEFAULT " + defaultValue
				}

				if _, txErr = tx.ExecContext(ctx, statement); txErr != nil {
					txErr = fmt.Errorf("add %s.%s: %w", change.table.name, field.name, txErr)
					return
				}
			}
		}

		for _, table := range strategy.tables {
			if txErr = validateTableSchema(ctx, tx, table); txErr != nil {
				return
			}
		}

		return
	})
	if err == nil {
		strategy.applied = true
	}

	return
}

// CanApply reports whether the strategy contains only automatic changes.
func (report AutoMigrationReport) CanApply() (canApply bool) {
	canApply = len(report.ManualMigrations) == 0
	return
}

// newDynamicTable builds table metadata from a runtime struct value.
func newDynamicTable(driver *Driver, model any) (table *Table[any], err error) {
	if model == nil {
		err = errors.New("auto-migration model must be a struct value or pointer")
		return
	}

	var typeOf reflect.Type = reflect.TypeOf(model)
	for typeOf.Kind() == reflect.Pointer {
		typeOf = typeOf.Elem()
	}

	if typeOf.Kind() != reflect.Struct {
		err = errors.New("auto-migration model must be a struct value or pointer")
		return
	}

	if typeOf.Name() == "" {
		err = errors.New("auto-migration model struct must have a name")
		return
	}

	table = &Table[any]{
		driver: driver,
		name:   tableNameFor(typeOf),
		typeOf: typeOf,
		byName: make(map[string]int),
		key:    -1,
	}

	if err = table.readFields(); err != nil {
		table = nil
	}

	return
}

// readSchemaVersion reads SQLite's schema version for stale-plan detection.
func readSchemaVersion(ctx context.Context, runner schemaQueryer) (version int, err error) {
	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, "PRAGMA schema_version"); err != nil {
		return
	}

	defer func() {
		err = errors.Join(err, rows.Close())
	}()

	if !rows.Next() {
		if err = rows.Err(); err == nil {
			err = errors.New("SQLite did not return a schema version")
		}

		return
	}

	if err = rows.Scan(&version); err != nil {
		return
	}

	err = rows.Err()
	return
}

// readUserTables lists application tables while excluding SQLite and gosqlite internals.
func readUserTables(ctx context.Context, runner schemaQueryer) (tables map[string]bool, err error) {
	tables = make(map[string]bool)

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name != ?", "__gosqlite_migrations"); err != nil {
		return
	}

	defer func() {
		err = errors.Join(err, rows.Close())
	}()

	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			return
		}

		tables[name] = true
	}

	err = rows.Err()
	return
}

// sortAutoMigrationIssues makes manual migration reports deterministic.
func sortAutoMigrationIssues(issues []AutoMigrationIssue) (sorted []AutoMigrationIssue) {
	sorted = append(sorted, issues...)
	sort.Slice(sorted, func(left, right int) (less bool) {
		if sorted[left].Table == sorted[right].Table {
			less = sorted[left].Reason < sorted[right].Reason
			return
		}

		less = sorted[left].Table < sorted[right].Table
		return
	})

	return
}

// cloneAutoMigrationReport separates the returned report from the strategy's internal copy.
func cloneAutoMigrationReport(report AutoMigrationReport) (cloned AutoMigrationReport) {
	cloned = report
	cloned.AddedColumns = append([]string(nil), report.AddedColumns...)
	cloned.UnmanagedTables = append([]string(nil), report.UnmanagedTables...)
	cloned.ManualMigrations = append([]AutoMigrationIssue(nil), report.ManualMigrations...)
	cloned.Tables = append([]AutoMigrationTableReport(nil), report.Tables...)
	for index := range cloned.Tables {
		cloned.Tables[index].AddedColumns = append([]string(nil), report.Tables[index].AddedColumns...)
	}

	return
}

// autoMigrationDefault returns a SQL literal for an unconstrained field's Go zero value.
func autoMigrationDefault(field tableField) (literal string, err error) {
	var value any = reflect.Zero(field.typeOf).Interface()
	if value, err = encodeFieldValue(value, field.typeOf); err != nil {
		return
	}

	if valuer, ok := value.(sqldriver.Valuer); ok {
		if value, err = valuer.Value(); err != nil {
			err = fmt.Errorf("get SQL zero value for field %q: %w", field.name, err)
			return
		}
	}

	var converted sqldriver.Value
	if converted, err = sqldriver.DefaultParameterConverter.ConvertValue(value); err != nil {
		err = fmt.Errorf("convert zero value for field %q: %w", field.name, err)
		return
	}

	switch typed := converted.(type) {
	case nil:
		literal = "NULL"
	case int64:
		literal = strconv.FormatInt(typed, 10)
	case float64:
		literal = strconv.FormatFloat(typed, 'g', -1, 64)
	case bool:
		if typed {
			literal = "1"
		} else {
			literal = "0"
		}
	case []byte:
		if typed == nil {
			literal = "NULL"
		} else {
			literal = "X'" + hex.EncodeToString(typed) + "'"
		}
	case string:
		literal = "'" + strings.ReplaceAll(typed, "'", "''") + "'"
	case time.Time:
		literal = "'" + strings.ReplaceAll(typed.String(), "'", "''") + "'"
	default:
		err = fmt.Errorf("field %q has unsupported zero-value SQL type %T", field.name, converted)
	}

	return
}
