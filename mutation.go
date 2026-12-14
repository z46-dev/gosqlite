package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
)

// Where adds a predicate to an update.
func (q *UpdateQuery[T]) Where(condition Condition) (query *UpdateQuery[T]) {
	q.conditions = append(q.conditions, condition)
	query = q
	return
}

// Set assigns a value to a column in an update.
func (q *UpdateQuery[T]) Set(column Column[T], value any) (query *UpdateQuery[T]) {
	q.set(column, value)
	query = q
	return
}

// SetRow assigns every non-primary-key field from a row to the update.
func (q *UpdateQuery[T]) SetRow(value *T) (query *UpdateQuery[T]) {
	if q == nil {
		return
	}

	if q.table == nil {
		q.err = ErrDatabaseNotInitialized
		query = q
		return
	}

	if value == nil {
		q.err = errors.New("row to set must not be nil")
		query = q
		return
	}

	q.assignments = nil
	var valueOf reflect.Value = reflect.ValueOf(value).Elem()
	for index, field := range q.table.fields {
		if field.primary {
			continue
		}

		q.set(Column[T]{table: q.table, index: index, qualifier: q.table.name, identity: q.table}, valueOf.FieldByIndex(field.index).Interface())
	}

	query = q
	return
}

func (q *UpdateQuery[T]) set(column Column[T], value any) {
	for index, item := range q.assignments {
		if existing, ok := item.column.(Column[T]); ok && existing.table == column.table && existing.index == column.index {
			q.assignments[index].value = value
			return
		}
	}

	q.assignments = append(q.assignments, assignment{column: column, value: value})
}

// Where adds a predicate to a delete.
func (q *DeleteQuery[T]) Where(condition Condition) (query *DeleteQuery[T]) {
	q.conditions = append(q.conditions, condition)
	query = q
	return
}

// Exec applies the update and returns the number of affected rows.
func (q *UpdateQuery[T]) Exec(ctx context.Context) (rowsAffected int64, err error) {
	if q == nil || q.table == nil || q.table.driver == nil || q.table.driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	if q.err != nil {
		err = q.err
		return
	}

	if len(q.conditions) == 0 {
		err = errors.New("update requires at least one condition")
		return
	}

	if len(q.assignments) == 0 {
		err = errors.New("update requires at least one assigned value")
		return
	}

	var (
		setClauses []string
		args       []any
	)

	for _, item := range q.assignments {
		if column, ok := item.column.(Column[T]); ok && column.table == q.table {
			setClauses = append(setClauses, quoteIdentifier(q.table.fields[column.index].name)+" = ?")
			var encoded any
			if encoded, err = encodeFieldValue(item.value, q.table.fields[column.index].typeOf); err != nil {
				return
			}

			args = append(args, encoded)
		} else {
			err = errors.New("update column belongs to another table")
			return
		}
	}

	var (
		whereClause string
		whereArgs   []any
	)

	if whereClause, whereArgs, err = q.table.buildWhere(q.conditions); err != nil {
		return
	}

	args = append(args, whereArgs...)

	var (
		statement string = "UPDATE " + quoteIdentifier(q.table.name) + " SET " + strings.Join(setClauses, ", ") + " WHERE " + whereClause
		runner    queryRunner
	)

	if runner, err = q.table.getRunner(q.tx); err != nil {
		return
	}

	var result sql.Result
	if result, err = runner.ExecContext(ctx, statement, args...); err != nil {
		return
	}

	if rowsAffected, err = result.RowsAffected(); err != nil {
		return
	}

	return
}

// Exec applies the delete and returns the number of affected rows.
func (q *DeleteQuery[T]) Exec(ctx context.Context) (rowsAffected int64, err error) {
	if q == nil || q.table == nil || q.table.driver == nil || q.table.driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	if len(q.conditions) == 0 {
		err = errors.New("delete requires at least one condition")
		return
	}

	var (
		whereClause string
		args        []any
	)

	if whereClause, args, err = q.table.buildWhere(q.conditions); err != nil {
		return
	}

	var (
		statement string = "DELETE FROM " + quoteIdentifier(q.table.name) + " WHERE " + whereClause
		runner    queryRunner
	)

	if runner, err = q.table.getRunner(q.tx); err != nil {
		return
	}

	var result sql.Result
	if result, err = runner.ExecContext(ctx, statement, args...); err != nil {
		return
	}

	rowsAffected, err = result.RowsAffected()
	return
}
