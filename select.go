package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"strings"
)

// Where adds a predicate to the query.
func (q *SelectQuery[T]) Where(condition Condition) (query *SelectQuery[T]) {
	q.conditions = append(q.conditions, condition)
	query = q
	return
}

// OrderBy adds a column sort order to the query.
func (q *SelectQuery[T]) OrderBy(orders ...Order) (query *SelectQuery[T]) {
	q.ordering = append(q.ordering, orders...)
	query = q
	return
}

// WithTx runs the select using a transaction.
func (q *SelectQuery[T]) WithTx(tx *Tx) (query *SelectQuery[T]) {
	q.tx = tx
	query = q
	return
}

// Limit restricts the maximum number of returned rows.
func (q *SelectQuery[T]) Limit(limit int) (query *SelectQuery[T]) {
	q.limit = limit
	q.hasLimit = true
	query = q
	return
}

// All executes the query and returns all matching rows.
func (q *SelectQuery[T]) All(ctx context.Context) (results []*T, err error) {
	if q == nil || q.table == nil || q.table.driver == nil || q.table.driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	var (
		statement string
		args      []any
	)

	if statement, args, err = q.build(); err != nil {
		return
	}

	var runner queryRunner
	if runner, err = q.table.getRunner(q.tx); err != nil {
		return
	}

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, statement, args...); err != nil {
		return
	}

	defer rows.Close()

	for rows.Next() {
		var (
			item         T
			destinations []any
			valueOf      reflect.Value = reflect.ValueOf(&item).Elem()
		)

		for _, field := range q.table.fields {
			var fieldValue reflect.Value = valueOf.FieldByIndex(field.index)
			if field.gobEncoded {
				destinations = append(destinations, &gobFieldScanner{destination: fieldValue})
			} else {
				destinations = append(destinations, fieldValue.Addr().Interface())
			}
		}

		if err = rows.Scan(destinations...); err != nil {
			return
		}

		results = append(results, &item)
	}

	err = rows.Err()
	return
}

// First returns the first matching row or sql.ErrNoRows.
func (q *SelectQuery[T]) First(ctx context.Context) (result *T, err error) {
	if q == nil {
		err = ErrDatabaseNotInitialized

		return
	}

	var limitedQuery SelectQuery[T] = *q
	limitedQuery.limit = 1
	limitedQuery.hasLimit = true

	var results []*T
	if results, err = limitedQuery.All(ctx); err != nil {
		return
	}

	if len(results) == 0 {
		err = sql.ErrNoRows
		return
	}

	result = results[0]
	return
}

func (q *SelectQuery[T]) build() (statement string, args []any, err error) {
	var fields []string
	for _, field := range q.table.fields {
		fields = append(fields, quoteIdentifier(field.name))
	}

	statement = "SELECT " + strings.Join(fields, ", ") + " FROM " + quoteIdentifier(q.table.name)
	if len(q.conditions) > 0 {
		var (
			whereClause string
			whereArgs   []any
		)

		if whereClause, whereArgs, err = q.table.buildWhere(q.conditions); err != nil {
			return
		}

		statement += " WHERE " + whereClause
		args = append(args, whereArgs...)
	}

	if len(q.ordering) > 0 {
		var clauses []string
		for _, order := range q.ordering {
			if order.column == nil {
				err = errors.New("ordering requires an initialized column")
				return
			}

			var (
				tableName string
				field     tableField
				orderErr  error
			)

			if tableName, field, orderErr = order.column.columnDetails(); orderErr != nil {
				err = orderErr
				return
			}

			if tableName != q.table.name {
				err = errors.New("ordering column belongs to another table")
				return
			}

			if field.gobEncoded {
				err = errors.New("gob-encoded columns cannot be used for ordering")
				return
			}

			var direction string = "DESC"
			if order.asc {
				direction = "ASC"
			}

			clauses = append(clauses, quoteIdentifier(field.name)+" "+direction)
		}

		statement += " ORDER BY " + strings.Join(clauses, ", ")
	}

	if q.hasLimit {
		if q.limit < 0 {
			err = errors.New("limit must not be negative")
			return
		}

		statement += " LIMIT ?"
		args = append(args, q.limit)
	}

	return
}

func (t *Table[T]) buildWhere(conditions []Condition) (whereClause string, args []any, err error) {
	var predicates []string
	for _, condition := range conditions {
		var predicate string
		if predicate, err = buildCondition(condition, func(column columnRef) (sql string, columnErr error) {
			if column == nil {
				columnErr = errors.New("condition requires an initialized column")
				return
			}

			var (
				tableName string
				field     tableField
			)
			if tableName, field, columnErr = column.columnDetails(); columnErr != nil {
				return
			}

			if tableName != t.name {
				columnErr = errors.New("condition column belongs to another table")
				return
			}

			sql = quoteIdentifier(field.name)
			return
		}, &args); err != nil {
			return
		}

		predicates = append(predicates, predicate)
	}

	whereClause = strings.Join(predicates, " AND ")
	return
}

// Count returns the number of rows matching this query's conditions.
func (q *SelectQuery[T]) Count(ctx context.Context) (count int64, err error) {
	if q == nil || q.table == nil || q.table.driver == nil || q.table.driver.db == nil {
		err = ErrDatabaseNotInitialized
		return
	}

	var (
		statement string = "SELECT COUNT(*) FROM " + quoteIdentifier(q.table.name)
		args      []any
	)

	if len(q.conditions) > 0 {
		var whereClause string
		if whereClause, args, err = q.table.buildWhere(q.conditions); err != nil {
			return
		}

		statement += " WHERE " + whereClause
	}

	var runner queryRunner
	if runner, err = q.table.getRunner(q.tx); err != nil {
		return
	}

	err = runner.QueryRowContext(ctx, statement, args...).Scan(&count)
	return
}

// String returns the SQL generated by the query for debugging.
func (q *SelectQuery[T]) String() (statement string, err error) {
	if q == nil {
		err = errors.New("query is nil")
		return
	}

	statement, _, err = q.build()
	return
}
