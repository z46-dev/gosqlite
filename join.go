package gosqlite

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
)

// Select starts a joined query that scans into fields mapped to table types or aliases.
func Select[Result any](table any) (query *JoinedQuery[Result]) {
	var (
		zero       Result
		resultType reflect.Type = reflect.TypeOf(zero)
		source     joinSource
		ok         bool
	)

	query = &JoinedQuery[Result]{}
	if source, ok = table.(joinSource); !ok {
		query.err = ErrDatabaseNotInitialized
		return
	}

	var details *tableDetails = source.joinDetails()
	if details == nil {
		query.err = ErrDatabaseNotInitialized
		return
	}

	if details.err != nil {
		query.err = details.err
		return
	}

	if details.driver == nil || details.driver.db == nil {
		query.err = ErrDatabaseNotInitialized
		return
	}

	if resultType == nil || resultType.Kind() != reflect.Struct {
		query.err = errors.New("joined query result type must be a struct")
		return
	}

	query.sources = append(query.sources, joinedSource{table: details})
	return
}

// Join adds an inner join to the query.
func (q *JoinedQuery[Result]) Join(table any, condition JoinCondition) (query *JoinedQuery[Result]) {
	query = q
	query.addJoin(table, condition, false)
	return
}

// LeftJoin adds a left outer join to the query.
func (q *JoinedQuery[Result]) LeftJoin(table any, condition JoinCondition) (query *JoinedQuery[Result]) {
	query = q
	query.addJoin(table, condition, true)
	return
}

func (q *JoinedQuery[Result]) addJoin(table any, condition JoinCondition, left bool) {
	if q == nil || q.err != nil {
		return
	}

	var (
		source joinSource
		ok     bool
	)

	if source, ok = table.(joinSource); !ok {
		q.err = errors.New("join requires a table created by this package")
		return
	}

	var details *tableDetails = source.joinDetails()
	if details == nil {
		q.err = errors.New("join requires an initialized table")
		return
	}

	if details.err != nil {
		q.err = details.err
		return
	}

	for _, existing := range q.sources {
		if existing.table.identity == details.identity || strings.EqualFold(existing.table.qualifier, details.qualifier) {
			q.err = fmt.Errorf("table %s is already part of this query", details.name)
			return
		}

		if strings.EqualFold(existing.table.name, details.name) && (existing.table.alias == "" || details.alias == "") {
			q.err = fmt.Errorf("table %s must be aliased when joined more than once", details.name)
			return
		}
	}

	if condition.left == nil || condition.right == nil {
		q.err = errors.New("join requires a column-to-column condition")
		return
	}

	var (
		leftIsExisting  bool = q.contains(condition.left.tableIdentity())
		rightIsExisting bool = q.contains(condition.right.tableIdentity())
		leftIsNew       bool = condition.left.tableIdentity() == details.identity
		rightIsNew      bool = condition.right.tableIdentity() == details.identity
	)

	if !(leftIsExisting && rightIsNew) && !(rightIsExisting && leftIsNew) {
		q.err = errors.New("join condition must compare the new table with a table already in the query")
		return
	}

	if q.sources[0].table.driver != details.driver {
		q.err = errors.New("joined tables must use the same driver")
		return
	}

	q.sources = append(q.sources, joinedSource{table: details, left: left})
	q.joins = append(q.joins, joinClause{source: details, condition: condition, left: left})
}

func (q *JoinedQuery[Result]) contains(identity any) (found bool) {
	for _, source := range q.sources {
		if source.table.identity == identity {
			found = true
			return
		}
	}

	return
}

// Where adds a value condition to the joined query.
func (q *JoinedQuery[Result]) Where(condition Condition) (query *JoinedQuery[Result]) {
	q.conditions = append(q.conditions, condition)
	query = q
	return
}

// OrderBy adds a column sort order to the joined query.
func (q *JoinedQuery[Result]) OrderBy(orders ...Order) (query *JoinedQuery[Result]) {
	q.ordering = append(q.ordering, orders...)
	query = q
	return
}

// Limit restricts the number of joined rows returned.
func (q *JoinedQuery[Result]) Limit(limit int) (query *JoinedQuery[Result]) {
	q.limit = limit
	q.hasLimit = true
	query = q
	return
}

// WithTx executes the joined query inside a transaction.
func (q *JoinedQuery[Result]) WithTx(tx *Tx) (query *JoinedQuery[Result]) {
	q.tx = tx
	query = q
	return
}

// All executes the joined query and maps rows into the caller's result struct.
