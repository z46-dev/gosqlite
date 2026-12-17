# gosqlite

`gosqlite` turns Go structs into optimized, safe, easy-to-use SQLite databases. Define your data as structs, then work with it through a clear Go API that generates parameterized SQL.

## Example API shape

The driver, typed tables, inserts, selects, updates, deletes, transactions, foreign keys, and inner/left joins are implemented.

Open a driver, then derive typed tables from it:

```go
var (
    driver *gosqlite.Driver
    err  error
)

if driver, err = gosqlite.Open("app.db"); err != nil {
	return
}

defer driver.Close()

type User struct {
	ID    int64  `gosqlite:"id,pKey,autoIncr"`
	Name  string `gosqlite:"name,notNull"`
	Email string `gosqlite:"email,unique"`
}

type Order struct {
	ID     int64   `gosqlite:"id,pKey,autoIncr"`
	UserID int64   `gosqlite:"user_id,fKey:User.id,onDelete:cascade"`
	Total  float64 `gosqlite:"total,notNull"`
}

var (
    users *gosqlite.Table[User]
    orders *gosqlite.Table[Order]
)

if users, err = gosqlite.CreateTable[User](ctx, driver); err != nil {
    return
}

if orders, err = gosqlite.CreateTable[Order](ctx, driver); err != nil {
    return
}
```

`fKey:User.id` references the `id` SQL column on the `User` table; optional `onDelete` actions are `cascade`, `restrict`, `setNull`, `setDefault`, and `noAction`.

`CreateTable` uses its context for table creation and checks that an existing table matches the columns and constraints described by the struct.

Query a table with conditions and bound values:

```go
var (
    recentUsers []*User
    nameColumn, idColumn gosqlite.Column[User]
)

if nameColumn, err = users.Column("Name"); err != nil {
	return
}

if idColumn, err = users.Column("ID"); err != nil {
	return
}

if recentUsers, err = users.Select().Where(nameColumn.Eq("Ada")).OrderBy(idColumn.Asc()).Limit(20).All(ctx); err != nil {
    return
}
```

Compose operations across tables:

```go
type UserWithOrder struct {
    User *User
    Order *Order
}

var (
    rows []*UserWithOrder
    userIDColumn, orderUserIDColumn gosqlite.Column[User]
    orderTotalColumn gosqlite.Column[Order]
)

if userIDColumn, err = users.Column("ID"); err != nil {
    return
}

if orderUserIDColumn, err = orders.Column("UserID"); err != nil {
    return
}

if orderTotalColumn, err = orders.Column("Total"); err != nil {
    return
}

if rows, err = gosqlite.Select[UserWithOrder](users).
    Join(orders, gosqlite.On(userIDColumn, orderUserIDColumn)).
    Where(orderTotalColumn.GreaterThan(100)).All(ctx); err != nil {
    return
}
```

The result struct can contain a field for each joined table, named after its Go type; use pointers for tables added with `LeftJoin` so missing rows are represented by `nil`. `gosqlite.On` compares columns in the join condition, and you can chain joins across any number of distinct tables.

Given an `employeeTable`, alias table occurrences to join a table to itself or use the same table more than once. Map each alias to an exported result field with a matching `gosqlite` tag:

```go
type EmployeeHierarchy struct {
	Employee *Employee `gosqlite:"employee"`
	Manager  *Employee `gosqlite:"manager"`
}

var (
	employees         *gosqlite.AliasedTable[Employee]
	managers          *gosqlite.AliasedTable[Employee]
	employeeManagerID gosqlite.Column[Employee]
	managerID         gosqlite.Column[Employee]
	hierarchy         []*EmployeeHierarchy
	err               error
)

employees = employeeTable.As("employee")
managers = employeeTable.As("manager")
if employeeManagerID, err = employees.Column("ManagerID"); err != nil {
	return
}
if managerID, err = managers.Column("ID"); err != nil {
	return
}
if hierarchy, err = gosqlite.Select[EmployeeHierarchy](employees).
	LeftJoin(managers, gosqlite.On(employeeManagerID, managerID)).
	All(ctx); err != nil {
	return
}
```

Run related changes in a transaction:

```go
if err = driver.Transaction(ctx, func(tx *gosqlite.Tx) (txerr error) {
    if txerr = users.Insert(ctx, tx, user); txerr != nil {
        return
    }

    txerr = users.Update(tx).Where(idColumn.Eq(user.ID)).Set(nameColumn, "Ada Lovelace").Exec(ctx)
    return
}); err != nil {
    return
}
```

For whole-row updates, `Update(tx).Where(condition).SetRow(&row)` assigns every mapped non-primary-key field, including zero values and nil pointers. `SetRow` replaces earlier `Set` assignments, and a later `Set` overrides its field; updates still require an explicit `Where` condition.

## Core features

- **Struct-backed tables:** Map Go structs and fields to SQLite tables and columns.
- **Safe queries:** Build SQL with bound parameters so values are not concatenated into query strings.
- **CRUD operations:** Insert, select, update, and delete records through typed table APIs.
- **Filters and ordering:** Compose grouped `AND`/`OR` conditions, compare values, match ranges and patterns, check `NULL`, use `IN` lists, sort results, and limit rows.
- **Joins:** Combine tables with inner and left joins, including aliased self joins.
- **Schema constraints:** Describe primary keys, uniqueness, nullability, and foreign-key references with delete actions.
- **Transactions:** Group related database operations so they commit or roll back together.

## Migrations

Use immutable, ordered `Migration` values with `driver.Migrate(ctx, migrations...)`. Each pending `Up` callback runs in its own transaction, and its version and name are recorded atomically; callbacks can use `tx.ExecContext` and `tx.QueryContext` for parameterized schema changes and backfills. Keep applied migrations in the list and add new versions instead of editing old ones; applied callback bodies are not checksummed. `CreateTable` verifies the struct schema but does not migrate it automatically.

`driver.CreateAutoMigrationStrategy(ctx, User{}, Order{})` inspects the database and returns a strategy plus an `AutoMigrationReport` for all supplied row structs. The report lists tables to create, nullable pointer columns to add, unconstrained value columns to add with their Go zero value as the existing-row default, unmanaged existing tables, and changes that need manual migrations. Review the report, then accept the safe plan with `driver.ApplyAutoMigrationStrategy(ctx, strategy)`; discard the strategy to reject it. Applying is atomic and is blocked when the report contains manual migration issues. Unmanaged tables are preserved. After running explicit migrations for reported issues, create a fresh strategy. The older `AutoMigrate[T]` helper remains available for planning and immediately applying one table.

## Supported field types and tags

| Go field type | SQLite type | Notes |
| --- | --- | --- |
| `string` | `TEXT` | Named types with this underlying kind are supported. |
| `bool` | `INTEGER` | Stored as SQLite integer booleans. |
| `int`, `int8`–`int64` | `INTEGER` | SQLite integers are signed 64-bit values. |
| `uint`, `uint8`–`uint64` | `INTEGER` | Values above `math.MaxInt64` cannot be stored. |
| `float32`, `float64` | `REAL` | Named types with these underlying kinds are supported. |
| `time.Time` | `DATETIME` | Uses the database driver's native time encoding. |
| `[]byte` | `BLOB` | Stored directly without gob encoding. |
| Type implementing `driver.Valuer` and `sql.Scanner` | Driver-selected | Uses the type's SQL conversion methods. |
| Struct, map, slice, or array | `BLOB` | Encoded and decoded with Go's `encoding/gob`. |
| Pointer to a supported type | Same as pointed-to type | `nil` stores `NULL`; non-nil stores the pointed-to value. |

Gob-backed fields are opaque values: they can be inserted, selected, and updated, but cannot be used in conditions, ordering, joins, or keys. Gob only encodes exported struct fields; interface fields need their concrete types registered with `gob.Register`. Types gob cannot encode, such as channels and functions, are rejected. Non-pointer zero values are stored as SQL values, except a zero auto-increment key is omitted; use a pointer for nullable values and `notNull` for required columns. Reading SQL `NULL` into a non-pointer field returns an error.

| Tag | Effect |
| --- | --- |
| First item, such as `name` | Renames the column; an empty item keeps the Go field name. |
| `-` | Skips the field. |
| `pKey` | Marks the table's required, single primary-key field. |
| `autoIncr` | Enables SQLite auto-increment; requires an `int` or `int64` primary key. |
| `unique` | Adds a unique constraint for the column. |
| `notNull` | Adds a `NOT NULL` constraint. |
| `fKey:Type.column` | References the named SQL column on the named Go type's table. |
| `onDelete:action` | Sets the foreign-key delete action; requires `fKey`. Actions: `cascade`, `restrict`, `setNull`, `setDefault`, `noAction`. |

`CreateTable` checks existing columns, declared SQLite types, primary keys, nullability, unique constraints, foreign keys, and auto-increment. It does not compare unsupported schema details such as defaults, checks, or non-unique indexes.

Conditions can be grouped where they are combined; values stay bound parameters:

```go
users.Select().Where(
    nameColumn.Eq("Ada").And(idColumn.Gt(1).Or(idColumn.Lt(1))),
)
```

## Planned features

- **Query pagination:** Add offsets to limited queries.
- **Projections and aggregates:** Select chosen fields and calculate counts, sums, averages, minima, and maxima.
- **Grouping:** Group results and filter groups with `GROUP BY` and `HAVING`.
- **Batch writes:** Insert or update multiple records efficiently.
- **Conflict handling:** Choose explicit behavior when writes encounter constraint conflicts.
- **Schema migrations:** Evolve tables and indexes safely as applications change.
- **Indexes and advanced constraints:** Define indexes, composite keys, defaults, and checks.
- **SQL expressions:** Support arithmetic updates and reusable SQL expressions.
- **Returning rows:** Retrieve rows affected by insert, update, or delete operations where SQLite supports it.
- **Raw SQL escape hatch:** Allow custom SQL for advanced cases while keeping parameters bound safely.
- **SQLite extensions:** Provide access to features such as common table expressions, window functions, and JSON functions.
