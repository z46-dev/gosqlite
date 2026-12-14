package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// CreateTable creates a table for T or returns its typed table handle.
func CreateTable[T any](ctx context.Context, driver *Driver) (table *Table[T], err error) {
	if table, err = newTable[T](driver); err != nil {
		return
	}

	var (
		createSQL string
		conn      *sql.Conn
	)
	if createSQL, err = table.createStatement(); err != nil {
		table = nil
		return
	}

	if conn, err = driver.db.Conn(ctx); err != nil {
		table = nil
		return
	}

	defer conn.Close()

	if _, err = conn.ExecContext(ctx, createSQL); err != nil {
		table = nil
		return
	}

	if err = validateTableSchema(ctx, conn, table); err != nil {
		table = nil
		return
	}

	return
}

// newTable builds validated table metadata without changing the database.
func newTable[T any](driver *Driver) (table *Table[T], err error) {
	if driver == nil || driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	var (
		zero   T
		typeOf reflect.Type = reflect.TypeOf(zero)
	)
	if typeOf == nil || typeOf.Kind() != reflect.Struct {
		err = errors.New("table type must be a struct")
		return
	}

	table = &Table[T]{
		driver: driver,
		name:   tableNameFor(typeOf),
		typeOf: typeOf,
		byName: make(map[string]int),
		key:    -1,
	}
	if err = table.readFields(); err != nil {
		table = nil
		return
	}

	return
}

func tableNameFor(typeOf reflect.Type) (name string) {
	name = typeOf.Name()
	return
}

func (t *Table[T]) readFields() (err error) {
	for field := range t.typeOf.Fields() {
		if !field.IsExported() {
			continue
		}

		var (
			column   tableField
			skip     bool
			fieldErr error
		)

		if column, skip, fieldErr = parseField(field); fieldErr != nil {
			err = fmt.Errorf("field %s: %w", field.Name, fieldErr)
			return
		}

		if skip {
			continue
		}

		var exists bool
		if _, exists = t.byName[field.Name]; exists {
			err = fmt.Errorf("duplicate field name %q", field.Name)
			return
		}

		t.byName[field.Name] = len(t.fields)
		t.fields = append(t.fields, column)

		if column.primary {
			if t.key >= 0 {
				err = errors.New("only one primary key field is supported")
				return
			}

			t.key = len(t.fields) - 1
		}
	}

	if len(t.fields) == 0 {
		err = errors.New("table struct has no exported database fields")
		return
	}

	if t.key < 0 {
		err = errors.New("table struct must define a primary key with pKey")
		return
	}

	return
}

func parseField(field reflect.StructField) (column tableField, skip bool, err error) {
	column = tableField{
		name:   field.Name,
		index:  field.Index,
		typeOf: field.Type,
	}

	var tag string = field.Tag.Get("gosqlite")
	if tag == "-" {
		skip = true
		return
	}

	var parts []string = strings.Split(tag, ",")
	var onDelete string
	if len(parts) > 0 && parts[0] != "" {
		column.name = parts[0]
	}

	for _, option := range parts[1:] {
		switch option {
		case "pKey":
			column.primary = true
		case "autoIncr":
			column.autoIncr = true
		case "unique":
			column.unique = true
		case "notNull":
			column.notNull = true
		case "":
		default:
			if strings.HasPrefix(option, "fKey:") {
				if column.foreignKey != nil {
					err = errors.New("only one fKey option is supported")
					return
				}

				var reference []string = strings.Split(strings.TrimPrefix(option, "fKey:"), ".")
				if len(reference) != 2 || reference[0] == "" || reference[1] == "" {
					err = errors.New("fKey must use the format fKey:GoType.column")
					return
				}

				column.foreignKey = &foreignKeyRef{tableName: reference[0], columnName: reference[1]}
			} else if after, ok := strings.CutPrefix(option, "onDelete:"); ok {
				onDelete = after
				if onDelete == "" {
					err = errors.New("onDelete action must not be empty")
					return
				}
			} else {
				err = fmt.Errorf("unsupported tag option %q", option)
				return
			}
		}
	}

	if onDelete != "" {
		if column.foreignKey == nil {
			err = errors.New("onDelete requires an fKey option")
			return
		}

		switch strings.ToLower(onDelete) {
		case "noaction":
			column.foreignKey.onDelete = "NO ACTION"
		case "restrict":
			column.foreignKey.onDelete = "RESTRICT"
		case "setnull":
			column.foreignKey.onDelete = "SET NULL"
		case "setdefault":
			column.foreignKey.onDelete = "SET DEFAULT"
		case "cascade":
			column.foreignKey.onDelete = "CASCADE"
		default:
			err = fmt.Errorf("unsupported onDelete action %q", onDelete)
			return
		}
	}

	if column.autoIncr && !column.primary {
		err = errors.New("autoIncr requires pKey")
		return
	}

	column.gobEncoded = fieldUsesGob(field.Type)
	if column.gobEncoded {
		if err = validateGobType(field.Type); err != nil {
			return
		}
	}

	if column.gobEncoded && (column.primary || column.unique || column.foreignKey != nil) {
		err = fmt.Errorf("gob-encoded field %s cannot be a key or foreign key", field.Name)
		return
	}

	_, err = sqliteType(field.Type)
	return
}

func (t *Table[T]) createStatement() (statement string, err error) {
	var definitions []string
	for _, field := range t.fields {
		var columnType string
		if columnType, err = sqliteType(field.typeOf); err != nil {
			return
		}

		var definition string = quoteIdentifier(field.name) + " " + columnType
		if field.primary {
			definition += " PRIMARY KEY"
			if field.autoIncr {
				if field.typeOf.Kind() != reflect.Int64 && field.typeOf.Kind() != reflect.Int {
					err = errors.New("autoIncr requires an int or int64 primary key")
					return
				}

				definition += " AUTOINCREMENT"
			}
		}

		if field.unique {
			definition += " UNIQUE"
		}

		if field.notNull {
			definition += " NOT NULL"
		}

		if field.foreignKey != nil {
			definition += " REFERENCES " + quoteIdentifier(field.foreignKey.tableName) + " (" + quoteIdentifier(field.foreignKey.columnName) + ")"
			if field.foreignKey.onDelete != "" {
				definition += " ON DELETE " + field.foreignKey.onDelete
			}
		}

		definitions = append(definitions, definition)
	}

	statement = "CREATE TABLE IF NOT EXISTS " + quoteIdentifier(t.name) + " (" + strings.Join(definitions, ", ") + ")"
	return
}

func sqliteType(typeOf reflect.Type) (name string, err error) {
	if typeOf.Kind() == reflect.Pointer {
		typeOf = typeOf.Elem()
	}

	switch typeOf.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		name = "INTEGER"
	case reflect.Bool:
		name = "INTEGER"
	case reflect.String:
		name = "TEXT"
	case reflect.Float32, reflect.Float64:
		name = "REAL"
	default:
		if typeOf == timeType {
			name = "DATETIME"
			return
		}

		if typeOf == byteSliceType || implementsSQLCodec(typeOf) || fieldUsesGob(typeOf) {
			name = "BLOB"
			return
		}

		err = fmt.Errorf("unsupported Go field type %s", typeOf)
	}

	return
}

func quoteIdentifier(identifier string) (quoted string) {
	quoted = `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
	return
}
