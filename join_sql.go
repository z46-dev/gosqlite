package gosqlite

import (
	"errors"
	"strings"
)

func (q *JoinedQuery[Result]) build() (statement string, args []any, err error) {
	if q.limit < 0 && q.hasLimit {
		err = errors.New("limit must not be negative")
		return
	}

	var selections []string
	for _, source := range q.sources {
		for _, field := range source.table.fields {
			selections = append(selections, qualifiedColumn(source.table.qualifier, field.name))
		}
	}

	statement = "SELECT " + strings.Join(selections, ", ") + " FROM " + tableSourceSQL(q.sources[0].table)
	for _, join := range q.joins {
		var (
			leftTable, rightTable string
			leftField, rightField tableField
		)

		if leftTable, leftField, err = join.condition.left.columnDetails(); err != nil {
			return
		}

		if rightTable, rightField, err = join.condition.right.columnDetails(); err != nil {
			return
		}

		if leftField.gobEncoded || rightField.gobEncoded {
			err = errors.New("gob-encoded columns cannot be used as join keys")
			return
		}

		var joinType string = "INNER JOIN"
		if join.left {
			joinType = "LEFT JOIN"
		}

		statement += " " + joinType + " " + tableSourceSQL(join.source) + " ON " + qualifiedColumn(leftTable, leftField.name) + " = " + qualifiedColumn(rightTable, rightField.name)
	}

	if len(q.conditions) > 0 {
		var predicates []string
		for _, condition := range q.conditions {
			var predicate string
			if predicate, err = buildCondition(condition, func(column columnRef) (sql string, columnErr error) {
				if column == nil || q.sourceFor(column) == nil {
					columnErr = errors.New("where condition requires a column from a joined table")
					return
				}

				var (
					tableName string
					field     tableField
				)
				if tableName, field, columnErr = column.columnDetails(); columnErr != nil {
					return
				}

				sql = qualifiedColumn(tableName, field.name)
				return
			}, &args); err != nil {
				return
			}

			predicates = append(predicates, predicate)
		}

		statement += " WHERE " + strings.Join(predicates, " AND ")
	}

	if len(q.ordering) > 0 {
		var clauses []string
		for _, order := range q.ordering {
			if order.column == nil || q.sourceFor(order.column) == nil {
				err = errors.New("ordering requires a column from a joined table")
				return
			}

			var (
				tableName string
				field     tableField
			)

			if tableName, field, err = order.column.columnDetails(); err != nil {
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

			clauses = append(clauses, qualifiedColumn(tableName, field.name)+" "+direction)
		}

		statement += " ORDER BY " + strings.Join(clauses, ", ")
	}

	if q.hasLimit {
		statement += " LIMIT ?"
		args = append(args, q.limit)
	}

	return
}

func (q *JoinedQuery[Result]) sourceFor(column columnRef) (source *tableDetails) {
	if column == nil {
		return
	}

	for _, item := range q.sources {
		if item.table.identity == column.tableIdentity() {
			source = item.table
			return
		}
	}

	return
}

func qualifiedColumn(tableName string, columnName string) (identifier string) {
	identifier = quoteIdentifier(tableName) + "." + quoteIdentifier(columnName)
	return
}

func tableSourceSQL(source *tableDetails) (sql string) {
	sql = quoteIdentifier(source.name)
	if source.alias != "" {
		sql += " AS " + quoteIdentifier(source.alias)
	}

	return
}
