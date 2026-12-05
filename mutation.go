package gosqlite

import (
	"context"
	"database/sql"
	"errors"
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
	q.assignments = append(q.assignments, assignment{column: column, value: value})
	query = q
	return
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
			args = append(args, item.value)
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
