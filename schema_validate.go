package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type tableColumnSchema struct {
	name       string
	typeName   string
	notNull    int
	primaryKey int
}

type schemaQueryer interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

// validateTableSchema checks an existing SQLite table against supported struct metadata.
func validateTableSchema[T any](ctx context.Context, runner schemaQueryer, table *Table[T]) (err error) {
	var columns map[string]tableColumnSchema
	if columns, err = readTableColumns(ctx, runner, table.name); err != nil {
		return
	}

	if len(columns) != len(table.fields) {
		err = fmt.Errorf("existing table %q has %d columns; struct defines %d", table.name, len(columns), len(table.fields))
		return
	}

	var expectedUnique map[string]bool = make(map[string]bool)
	for _, field := range table.fields {
		var (
			column   tableColumnSchema
			exists   bool
			typeName string
		)
		if column, exists = columns[field.name]; !exists {
			err = fmt.Errorf("existing table %q is missing column %q", table.name, field.name)
			return
		}

		if typeName, err = sqliteType(field.typeOf); err != nil {
			return
		}
		if !strings.EqualFold(column.typeName, typeName) {
			err = fmt.Errorf("existing table %q column %q has type %q; struct requires %q", table.name, field.name, column.typeName, typeName)
			return
		}

		var expectedPrimaryKey int
		if field.primary {
			expectedPrimaryKey = 1
		}
		if column.primaryKey != expectedPrimaryKey {
			err = fmt.Errorf("existing table %q column %q has a different primary-key setting", table.name, field.name)
			return
		}

		var expectedNotNull int
		if field.notNull {
			expectedNotNull = 1
		}
		if column.notNull != expectedNotNull {
			err = fmt.Errorf("existing table %q column %q has a different NOT NULL setting", table.name, field.name)
			return
		}

		if field.unique {
			expectedUnique[field.name] = true
		}
	}

	var actualUnique map[string]bool
	if actualUnique, err = readUniqueIndexes(ctx, runner, table.name); err != nil {
		return
	}
	if !sameStringSet(expectedUnique, actualUnique) {
		err = fmt.Errorf("existing table %q has different unique constraints", table.name)
		return
	}

	var (
		expectedForeignKeys map[string]bool = make(map[string]bool)
		actualForeignKeys   map[string]bool
	)
	for _, field := range table.fields {
		if field.foreignKey == nil {
			continue
		}

		var onDelete string = strings.ToUpper(field.foreignKey.onDelete)
		if onDelete == "" {
			onDelete = "NO ACTION"
		}

		expectedForeignKeys[foreignKeySchemaKey(field.name, field.foreignKey.tableName, field.foreignKey.columnName, "NO ACTION", onDelete, "NONE")] = true
	}

	if actualForeignKeys, err = readForeignKeys(ctx, runner, table.name); err != nil {
		return
	}
	if !sameStringSet(expectedForeignKeys, actualForeignKeys) {
		err = fmt.Errorf("existing table %q has different foreign-key constraints", table.name)
		return
	}

	var expectedAutoIncr bool
	for _, field := range table.fields {
		if field.autoIncr {
			expectedAutoIncr = true
		}
	}

	var createRows *sql.Rows
	if createRows, err = runner.QueryContext(ctx, "SELECT sql FROM sqlite_master WHERE type = 'table' AND name = ?", table.name); err != nil {
		return
	}
	defer createRows.Close()

	if !createRows.Next() {
		if err = createRows.Err(); err == nil {
			err = sql.ErrNoRows
		}
		return
	}

	var createSQL string
	if err = createRows.Scan(&createSQL); err != nil {
		return
	}
	if err = createRows.Err(); err != nil {
		return
	}
	if err = createRows.Close(); err != nil {
		return
	}

	if strings.Contains(strings.ToUpper(createSQL), " AUTOINCREMENT") != expectedAutoIncr {
		err = fmt.Errorf("existing table %q has a different AUTOINCREMENT setting", table.name)
		return
	}

	return
}

func readTableColumns(ctx context.Context, runner schemaQueryer, tableName string) (columns map[string]tableColumnSchema, err error) {
	columns = make(map[string]tableColumnSchema)

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, "PRAGMA table_info("+quoteIdentifier(tableName)+")"); err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var (
			sequence     int
			column       tableColumnSchema
			defaultValue sql.NullString
		)
		if err = rows.Scan(&sequence, &column.name, &column.typeName, &column.notNull, &defaultValue, &column.primaryKey); err != nil {
			return
		}

		columns[column.name] = column
	}

	err = rows.Err()
	return
}

func readUniqueIndexes(ctx context.Context, runner schemaQueryer, tableName string) (indexes map[string]bool, err error) {
	indexes = make(map[string]bool)

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, "PRAGMA index_list("+quoteIdentifier(tableName)+")"); err != nil {
		return
	}

	var indexNames []struct {
		name    string
		partial bool
	}
	for rows.Next() {
		var (
			sequence int
			name     string
			unique   int
			origin   string
			partial  int
		)
		if err = rows.Scan(&sequence, &name, &unique, &origin, &partial); err != nil {
			err = errors.Join(err, rows.Close())
			return
		}

		if unique == 1 && origin != "pk" {
			indexNames = append(indexNames, struct {
				name    string
				partial bool
			}{name: name, partial: partial == 1})
		}
	}

	if err = rows.Err(); err != nil {
		err = errors.Join(err, rows.Close())
		return
	}
	if err = rows.Close(); err != nil {
		return
	}

	for _, index := range indexNames {
		var indexRows *sql.Rows
		if indexRows, err = runner.QueryContext(ctx, "PRAGMA index_info("+quoteIdentifier(index.name)+")"); err != nil {
			return
		}

		var columns []string
		for indexRows.Next() {
			var (
				sequence   int
				columnID   int
				columnName sql.NullString
			)
			if err = indexRows.Scan(&sequence, &columnID, &columnName); err != nil {
				err = errors.Join(err, indexRows.Close())
				return
			}

			if columnName.Valid {
				columns = append(columns, columnName.String)
			} else {
				columns = append(columns, "<expression>")
			}
		}

		if err = indexRows.Err(); err != nil {
			err = errors.Join(err, indexRows.Close())
			return
		}
		if err = indexRows.Close(); err != nil {
			return
		}

		var key string = strings.Join(columns, "\x00")
		if index.partial {
			key += "#partial"
		}
		indexes[key] = true
	}

	return
}

func readForeignKeys(ctx context.Context, runner schemaQueryer, tableName string) (keys map[string]bool, err error) {
	keys = make(map[string]bool)

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, "PRAGMA foreign_key_list("+quoteIdentifier(tableName)+")"); err != nil {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var (
			id, sequence                            int
			targetTable, sourceColumn, targetColumn string
			updateAction, deleteAction, match       string
		)
		if err = rows.Scan(&id, &sequence, &targetTable, &sourceColumn, &targetColumn, &updateAction, &deleteAction, &match); err != nil {
			return
		}

		keys[foreignKeySchemaKey(sourceColumn, targetTable, targetColumn, updateAction, deleteAction, match)] = true
	}

	err = rows.Err()
	return
}

func foreignKeySchemaKey(sourceColumn string, targetTable string, targetColumn string, updateAction string, deleteAction string, match string) (key string) {
	key = strings.Join([]string{
		sourceColumn,
		targetTable,
		targetColumn,
		strings.ToUpper(updateAction),
		strings.ToUpper(deleteAction),
		strings.ToUpper(match),
	}, "\x00")
	return
}

func sameStringSet(left map[string]bool, right map[string]bool) (same bool) {
	if len(left) != len(right) {
		return
	}

	for value := range left {
		if !right[value] {
			return
		}
	}

	same = true
	return
}
