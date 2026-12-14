package gosqlite

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Column returns a descriptor for an exported Go field on the table.
func (t *Table[T]) Column(fieldName string) (column Column[T], err error) {
	var (
		index int
		ok    bool
	)

	if index, ok = t.byName[fieldName]; ok {
		column = Column[T]{table: t, index: index, qualifier: t.name, identity: t}
		return
	}

	err = fmt.Errorf("unknown field %q on table %s", fieldName, t.name)
	return
}

// Insert inserts one struct value using bound SQL parameters.
func (t *Table[T]) Insert(ctx context.Context, tx *Tx, value *T) (err error) {
	if t == nil || t.driver == nil || value == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	var runner queryRunner
	if runner, err = t.getRunner(tx); err != nil {
		return
	}

	var (
		columns, placeholders []string
		args                  []any
		valueOf               reflect.Value = reflect.ValueOf(value).Elem()
	)

	for _, field := range t.fields {
		var fieldValue reflect.Value = valueOf.FieldByIndex(field.index)
		if field.autoIncr && fieldValue.IsZero() {
			continue
		}

		columns = append(columns, quoteIdentifier(field.name))
		placeholders = append(placeholders, "?")

		var encoded any
		if encoded, err = encodeFieldValue(fieldValue.Interface(), field.typeOf); err != nil {
			return
		}

		args = append(args, encoded)
	}

	var statement string
	if len(columns) == 0 {
		statement = "INSERT INTO " + quoteIdentifier(t.name) + " DEFAULT VALUES"
	} else {
		statement = "INSERT INTO " + quoteIdentifier(t.name) + " (" + strings.Join(columns, ", ") + ") VALUES (" + strings.Join(placeholders, ", ") + ")"
	}

	_, err = runner.ExecContext(ctx, statement, args...)
	return
}

// Update starts an update query for the table.
func (t *Table[T]) Update(tx *Tx) (query *UpdateQuery[T]) {
	query = &UpdateQuery[T]{table: t, tx: tx}
	return
}

// Delete starts a delete query for the table.
func (t *Table[T]) Delete(tx *Tx) (query *DeleteQuery[T]) {
	query = &DeleteQuery[T]{table: t, tx: tx}
	return
}

func (t *Table[T]) getRunner(tx *Tx) (runner queryRunner, err error) {
	if t == nil || t.driver == nil || t.driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	runner = t.driver.db
	if tx != nil {
		if tx.tx == nil || tx.driver != t.driver {
			err = errors.New("transaction is not initialized")
			return
		}

		runner = tx.tx
	}

	return
}

// Select starts a typed SELECT query for the table.
func (t *Table[T]) Select() (query *SelectQuery[T]) {
	query = &SelectQuery[T]{table: t}
	return
}

func (t *Table[T]) joinDetails() (details *tableDetails) {
	if t == nil {
		return
	}

	details = &tableDetails{
		driver:    t.driver,
		identity:  t,
		name:      t.name,
		qualifier: t.name,
		typeOf:    t.typeOf,
		fields:    t.fields,
		key:       t.key,
	}

	return
}

// As returns a table occurrence with the supplied SQL alias.
func (t *Table[T]) As(alias string) (table *AliasedTable[T]) {
	table = &AliasedTable[T]{table: t, alias: alias}
	if t == nil || strings.TrimSpace(alias) == "" {
		table.err = errors.New("table alias must not be empty")
	}

	return
}

// Column returns a descriptor for an exported field on the aliased table.
func (t *AliasedTable[T]) Column(fieldName string) (column Column[T], err error) {
	if t == nil || t.table == nil || t.err != nil {
		if t != nil && t.err != nil {
			err = t.err
		} else {
			err = ErrDatabaseNotInitialized
		}

		return
	}

	if column, err = t.table.Column(fieldName); err != nil {
		return
	}

	column.qualifier = t.alias
	column.identity = t
	return
}

func (t *AliasedTable[T]) joinDetails() (details *tableDetails) {
	if t == nil || t.table == nil {
		return
	}

	details = t.table.joinDetails()
	details.identity = t
	details.alias = t.alias
	details.qualifier = t.alias
	details.err = t.err
	return
}
