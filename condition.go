package gosqlite

import (
	"errors"
	"strings"
)

// And combines conditions with AND, preserving grouped expressions.
func (condition Condition) And(other Condition) (combined Condition) {
	combined = condition.combine("AND", other)
	return
}

// Or combines conditions with OR, preserving grouped expressions.
func (condition Condition) Or(other Condition) (combined Condition) {
	combined = condition.combine("OR", other)
	return
}

func (condition Condition) combine(operator string, other Condition) (combined Condition) {
	if condition.logicalOperator == operator && len(condition.conditions) > 0 {
		combined = Condition{
			conditions:      append(append([]Condition(nil), condition.conditions...), other),
			logicalOperator: operator,
		}
		return
	}

	combined = Condition{
		conditions:      []Condition{condition, other},
		logicalOperator: operator,
	}
	return
}

// buildCondition renders a condition tree with parameterized values.
func buildCondition(condition Condition, columnSQL func(columnRef) (string, error), args *[]any) (statement string, err error) {
	if len(condition.conditions) > 0 {
		switch condition.logicalOperator {
		case "AND", "OR":
		default:
			err = errors.New("condition group requires AND or OR")
			return
		}

		var predicates []string
		for _, child := range condition.conditions {
			var predicate string
			if predicate, err = buildCondition(child, columnSQL, args); err != nil {
				return
			}

			predicates = append(predicates, predicate)
		}

		statement = "(" + strings.Join(predicates, " "+condition.logicalOperator+" ") + ")"
		return
	}

	if condition.operator == "" {
		err = errors.New("condition requires a comparison")
		return
	}

	var column string
	if column, err = columnSQL(condition.column); err != nil {
		return
	}

	if condition.column == nil {
		err = errors.New("condition requires a column")
		return
	}

	var field tableField
	if _, field, err = condition.column.columnDetails(); err != nil {
		return
	}

	if field.gobEncoded {
		err = errors.New("gob-encoded columns cannot be used in conditions")
		return
	}

	switch condition.operator {
	case "IS NULL", "IS NOT NULL":
		statement = column + " " + condition.operator
	case "IN", "NOT IN":
		var (
			values []any
			ok     bool
		)
		if values, ok = condition.value.([]any); !ok {
			err = errors.New("IN condition requires values")
			return
		}

		if len(values) == 0 {
			if condition.operator == "IN" {
				statement = "1 = 0"
			} else {
				statement = "1 = 1"
			}
			return
		}

		var placeholders []string
		for range values {
			placeholders = append(placeholders, "?")
		}

		statement = column + " " + condition.operator + " (" + strings.Join(placeholders, ", ") + ")"
		*args = append(*args, values...)
	case "BETWEEN":
		var (
			values []any
			ok     bool
		)
		if values, ok = condition.value.([]any); !ok || len(values) != 2 {
			err = errors.New("BETWEEN condition requires two values")
			return
		}

		statement = column + " BETWEEN ? AND ?"
		*args = append(*args, values...)
	case "=", "<>", ">", ">=", "<", "<=", "LIKE", "NOT LIKE":
		statement = column + " " + condition.operator + " ?"
		*args = append(*args, condition.value)
	default:
		err = errors.New("unsupported condition operator")
	}

	return
}
