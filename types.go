package gosqlite

import (
	"context"
	"database/sql"
	"reflect"
	"sync"
)

// Driver owns the SQLite connection pool used by tables.
type Driver struct {
	db         *sql.DB
	schemaLock sync.Mutex
}

// Tx represents a database transaction.
type Tx struct {
	driver *Driver
	tx     *sql.Tx
}

// Table maps a Go struct type to a SQLite table.
type Table[T any] struct {
	driver *Driver
	name   string
	typeOf reflect.Type
	fields []tableField
	byName map[string]int
	key    int
}

// AliasedTable gives a table occurrence a distinct name in a joined query.
type AliasedTable[T any] struct {
	table *Table[T]
	alias string
	err   error
}

type tableField struct {
	name       string
	index      []int
	typeOf     reflect.Type
	gobEncoded bool
	primary    bool
	autoIncr   bool
	unique     bool
	notNull    bool
	foreignKey *foreignKeyRef
}

type foreignKeyRef struct {
	tableName  string
	columnName string
	onDelete   string
}

type tableDetails struct {
	driver    *Driver
	identity  any
	name      string
	alias     string
	qualifier string
	typeOf    reflect.Type
	fields    []tableField
	key       int
	err       error
}

type joinSource interface {
	joinDetails() *tableDetails
}

// Column identifies a column on a typed table.
type Column[T any] struct {
	table     *Table[T]
	index     int
	qualifier string
	identity  any
}

// Condition describes a parameterized SQL predicate.
type Condition struct {
	column          columnRef
	operator        string
	value           any
	conditions      []Condition
	logicalOperator string
}

type columnRef interface {
	columnDetails() (tableName string, field tableField, err error)
	tableIdentity() any
}

// JoinCondition compares columns belonging to two tables.
type JoinCondition struct {
	left  columnRef
	right columnRef
}

type joinedSource struct {
	table *tableDetails
	left  bool
}

// SelectQuery builds a SELECT query for one table.
type SelectQuery[T any] struct {
	table      *Table[T]
	tx         *Tx
	conditions []Condition
	ordering   []Order
	limit      int
	hasLimit   bool
}

// JoinedQuery selects joined tables into a caller-defined struct.
type JoinedQuery[T any] struct {
	sources    []joinedSource
	joins      []joinClause
	conditions []Condition
	ordering   []Order
	tx         *Tx
	limit      int
	hasLimit   bool
	err        error
}

type joinClause struct {
	source    *tableDetails
	condition JoinCondition
	left      bool
}

// UpdateQuery builds an UPDATE statement for one table.
type UpdateQuery[T any] struct {
	table       *Table[T]
	tx          *Tx
	conditions  []Condition
	assignments []assignment
	err         error
}

// DeleteQuery builds a DELETE statement for one table.
type DeleteQuery[T any] struct {
	table      *Table[T]
	tx         *Tx
	conditions []Condition
}

type assignment struct {
	column columnRef
	value  any
}

// Order describes a column sort direction.
type Order struct {
	column columnRef
	asc    bool
}

type queryRunner interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}
