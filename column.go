package gosqlite

import "errors"

// Eq creates an equality condition for the column.
func (c Column[T]) Eq(value any) (condition Condition) {
	condition = Condition{column: c, operator: "=", value: value}
	return
}

// NotEq creates an inequality condition for the column.
func (c Column[T]) NotEq(value any) (condition Condition) {
	condition = Condition{column: c, operator: "<>", value: value}
	return
}

// GreaterThan creates a greater-than condition for the column.
func (c Column[T]) GreaterThan(value any) (condition Condition) {
	condition = Condition{column: c, operator: ">", value: value}
	return
}

// GreaterThanOrEqual creates a greater-than-or-equal condition for the column.
func (c Column[T]) GreaterThanOrEqual(value any) (condition Condition) {
	condition = Condition{column: c, operator: ">=", value: value}
	return
}

// LessThan creates a less-than condition for the column.
func (c Column[T]) LessThan(value any) (condition Condition) {
	condition = Condition{column: c, operator: "<", value: value}
	return
}

// LessThanOrEqual creates a less-than-or-equal condition for the column.
func (c Column[T]) LessThanOrEqual(value any) (condition Condition) {
	condition = Condition{column: c, operator: "<=", value: value}
	return
}

// Gt creates a greater-than condition.
func (c Column[T]) Gt(value any) (condition Condition) {
	condition = c.GreaterThan(value)
	return
}

// Gte creates a greater-than-or-equal condition.
func (c Column[T]) Gte(value any) (condition Condition) {
	condition = c.GreaterThanOrEqual(value)
	return
}

// Lt creates a less-than condition.
func (c Column[T]) Lt(value any) (condition Condition) {
	condition = c.LessThan(value)
	return
}

// Lte creates a less-than-or-equal condition.
func (c Column[T]) Lte(value any) (condition Condition) {
	condition = c.LessThanOrEqual(value)
	return
}

// Like creates a pattern-matching condition.
func (c Column[T]) Like(pattern any) (condition Condition) {
	condition = Condition{column: c, operator: "LIKE", value: pattern}
	return
}

// NotLike creates a negated pattern-matching condition.
func (c Column[T]) NotLike(pattern any) (condition Condition) {
	condition = Condition{column: c, operator: "NOT LIKE", value: pattern}
	return
}

// In matches values in the supplied set.
func (c Column[T]) In(values ...any) (condition Condition) {
	condition = Condition{column: c, operator: "IN", value: append([]any(nil), values...)}
	return
}

// NotIn excludes values in the supplied set.
func (c Column[T]) NotIn(values ...any) (condition Condition) {
	condition = Condition{column: c, operator: "NOT IN", value: append([]any(nil), values...)}
	return
}

// Between matches values within an inclusive range.
func (c Column[T]) Between(lower any, upper any) (condition Condition) {
	condition = Condition{column: c, operator: "BETWEEN", value: []any{lower, upper}}
	return
}

// IsNull matches rows where the column is NULL.
func (c Column[T]) IsNull() (condition Condition) {
	condition = Condition{column: c, operator: "IS NULL"}
	return
}

// IsNotNull matches rows where the column is not NULL.
func (c Column[T]) IsNotNull() (condition Condition) {
	condition = Condition{column: c, operator: "IS NOT NULL"}
	return
}

// On compares columns from different table occurrences in a join.
func On[Left any, Right any](left Column[Left], right Column[Right]) (condition JoinCondition) {
	condition = JoinCondition{left: left, right: right}
	return
}

// Asc sorts results by this column in ascending order.
func (c Column[T]) Asc() (order Order) {
	order = Order{column: c, asc: true}
	return
}

// Desc sorts results by this column in descending order.
func (c Column[T]) Desc() (order Order) {
	order = Order{column: c, asc: false}
	return
}

func (c Column[T]) columnDetails() (tableName string, field tableField, err error) {
	if c.table == nil || c.index < 0 || c.index >= len(c.table.fields) {
		err = errors.New("column is not initialized")
		return
	}

	tableName = c.qualifier
	field = c.table.fields[c.index]
	return
}

func (c Column[T]) tableIdentity() (identity any) {
	identity = c.identity
	if identity == nil {
		identity = c.table
	}

	return
}
