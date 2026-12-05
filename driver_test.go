package gosqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	"github.com/z46-dev/gosqlite"
)

type User struct {
	ID     int64  `gosqlite:"id,pKey,autoIncr"`
	Name   string `gosqlite:"name,notNull"`
	Email  string `gosqlite:"email,unique"`
	Active bool   `gosqlite:"active,notNull"`
}

type invalidTable struct {
	Value chan int `gosqlite:"value"`
}

type missingKeyTable struct {
	Name string `gosqlite:"name"`
}

type sequence struct {
	ID int64 `gosqlite:"id,pKey,autoIncr"`
}

type fkParent struct {
	ID int64 `gosqlite:"id,pKey"`
}

type fkChild struct {
	ID       int64 `gosqlite:"id,pKey"`
	ParentID int64 `gosqlite:"parent_id,fKey:fkParent.id,onDelete:cascade"`
}

type Order struct {
	ID     int64   `gosqlite:"id,pKey"`
	UserID int64   `gosqlite:"user_id"`
	Total  float64 `gosqlite:"total"`
}

type Profile struct {
	ID       int64   `gosqlite:"id,pKey"`
	UserID   int64   `gosqlite:"user_id"`
	Bio      string  `gosqlite:"bio"`
	Nickname *string `gosqlite:"nickname"`
}

type testUserOrderProfile struct {
	User    *User
	Order   *Order
	Profile *Profile
}

type Employee struct {
	ID        int64  `gosqlite:"id,pKey"`
	Name      string `gosqlite:"name"`
	ManagerID *int64 `gosqlite:"manager_id"`
}

type EmployeeHierarchy struct {
	Employee *Employee `gosqlite:"employee"`
	Manager  *Employee `gosqlite:"manager"`
}

type InvalidEmployeeHierarchy struct {
	Worker *Employee
	Boss   *Employee
}

type InvalidLeftEmployeeHierarchy struct {
	Employee *Employee `gosqlite:"employee"`
	Manager  Employee  `gosqlite:"manager"`
}

type WrongEmployeeHierarchy struct {
	Employee string    `gosqlite:"employee"`
	Manager  *Employee `gosqlite:"manager"`
}

// TestDriverTableAndQueries covers table creation, inserts, and safe typed selection.
func TestDriverTableAndQueries(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		table    *gosqlite.Table[User]
		id, name gosqlite.Column[User]
		err      error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[User](context.Background(), driver); err != nil {
		t.Fatal(err)
	}
	if _, err = gosqlite.CreateTable[User](context.Background(), driver); err != nil {
		t.Fatalf("matching table schema was rejected: %v", err)
	}

	if id, err = table.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if name, err = table.Column("Name"); err != nil {
		t.Fatal(err)
	}

	if err = table.Insert(context.Background(), nil, &User{Name: "Ada", Email: "ada@example.test"}); err != nil {
		t.Fatal(err)
	}

	if err = table.Insert(context.Background(), nil, &User{Name: "Grace", Email: "grace@example.test"}); err != nil {
		t.Fatal(err)
	}

	var users []*User
	if users, err = table.Select().Where(name.Eq("Ada")).OrderBy(id.Desc()).Limit(1).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 1 || users[0].Name != "Ada" || users[0].ID != 1 {
		t.Fatalf("unexpected query results: %#v", users)
	}

	var firstUser *User
	if firstUser, err = table.Select().Where(name.Eq("Ada")).First(context.Background()); err != nil {
		t.Fatal(err)
	}

	if firstUser.Name != "Ada" {
		t.Fatalf("unexpected first row: %#v", firstUser)
	}

	if users, err = table.Select().Where(name.Eq("Ada")).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 1 {
		t.Fatalf("First changed the reusable query limit: %#v", users)
	}

	if _, err = table.Select().Where(name.Eq("Nobody")).First(context.Background()); err != sql.ErrNoRows {
		t.Fatalf("expected sql.ErrNoRows, got %v", err)
	}

	var count int64
	if count, err = table.Select().Where(name.Eq("Ada")).Count(context.Background()); err != nil {
		t.Fatal(err)
	}

	if count != 1 {
		t.Fatalf("expected count 1, got %d", count)
	}

	if count, err = table.Select().Limit(1).Count(context.Background()); err != nil {
		t.Fatal(err)
	}

	if count != 2 {
		t.Fatalf("expected unfiltered count 2, got %d", count)
	}

	if _, err = table.Select().Limit(-1).All(context.Background()); err == nil {
		t.Fatal("expected a negative limit to fail")
	}
}

// TestTransactionRollback verifies callback errors roll back inserted rows.
func TestTransactionRollback(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[User]
		name   gosqlite.Column[User]
		txUser []*User
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[User](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if name, err = table.Column("Name"); err != nil {
		t.Fatal(err)
	}

	var wantErr error = errors.New("rollback")
	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txerr error) {
		if txerr = table.Insert(context.Background(), tx, &User{Name: "Ada", Email: "ada@example.test"}); txerr != nil {
			return
		}

		if _, txerr = table.Update(tx).Where(name.Eq("Ada")).Set(name, "Ada Lovelace").Exec(context.Background()); txerr != nil {
			return
		}

		if txUser, txerr = table.Select().WithTx(tx).Where(name.Eq("Ada Lovelace")).All(context.Background()); txerr != nil {
			return
		}

		if len(txUser) != 1 {
			txerr = errors.New("transaction could not read its inserted row")
			return
		}

		txerr = wantErr
		return
	}); !errors.Is(err, wantErr) {
		t.Fatalf("expected callback error %v, got %v", wantErr, err)
	}

	var users []*User
	if users, err = table.Select().Where(name.Eq("Ada")).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 0 {
		t.Fatalf("expected rollback to remove inserted row, got %#v", users)
	}
}

// TestCreateTableValidation rejects unsupported structs before creating SQL.
func TestCreateTableValidation(t *testing.T) {
	var (
		driver *gosqlite.Driver
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if _, err = gosqlite.CreateTable[invalidTable](context.Background(), driver); err == nil {
		t.Fatal("expected unsupported field type to fail")
	}

	if _, err = gosqlite.CreateTable[missingKeyTable](context.Background(), driver); err == nil {
		t.Fatal("expected missing primary key to fail")
	}
}

// TestAutoIncrementOnlyTable supports inserting default rows.
func TestAutoIncrementOnlyTable(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[sequence]
		rows   []*sequence
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[sequence](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if err = table.Insert(context.Background(), nil, &sequence{}); err != nil {
		t.Fatal(err)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || rows[0].ID != 1 {
		t.Fatalf("unexpected auto-increment row: %#v", rows)
	}
}
