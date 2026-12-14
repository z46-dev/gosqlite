package gosqlite_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/z46-dev/gosqlite"
)

// TestValuesAreBound ensures condition values never become SQL text.
func TestValuesAreBound(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[User]
		name   gosqlite.Column[User]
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

	if err = table.Insert(context.Background(), nil, &User{Name: "Ada' OR 1=1 --", Email: "ada@example.test"}); err != nil {
		t.Fatal(err)
	}

	var users []*User
	if users, err = table.Select().Where(name.Eq("' OR 1=1 --")).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 0 {
		t.Fatalf("bound condition unexpectedly matched rows: %#v", users)
	}
}

// TestSetRowUpdatesWholeStruct verifies row replacement includes zero and nil values.
func TestSetRowUpdatesWholeStruct(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[Profile]
		id     gosqlite.Column[Profile]
		bio    gosqlite.Column[Profile]
		rows   []*Profile
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[Profile](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if id, err = table.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if bio, err = table.Column("Bio"); err != nil {
		t.Fatal(err)
	}

	var nickname string = "old nickname"
	if err = table.Insert(context.Background(), nil, &Profile{ID: 1, UserID: 7, Bio: "old bio", Nickname: &nickname}); err != nil {
		t.Fatal(err)
	}

	var (
		replacement Profile = Profile{ID: 1}
		affected    int64
	)

	if affected, err = table.Update(nil).Where(id.Eq(replacement.ID)).Set(bio, "discarded").SetRow(&replacement).Set(bio, "explicit bio").Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	if affected != 1 {
		t.Fatalf("expected one row to update, got %d", affected)
	}

	if rows, err = table.Select().Where(id.Eq(1)).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 || rows[0].ID != 1 || rows[0].UserID != 0 || rows[0].Bio != "explicit bio" || rows[0].Nickname != nil {
		t.Fatalf("row replacement did not preserve the primary key and zero/nil fields: %#v", rows)
	}

	if _, err = table.Update(nil).Where(id.Eq(1)).SetRow(nil).Exec(context.Background()); err == nil {
		t.Fatal("expected SetRow with a nil row to fail")
	}
}

// TestWhereExpressions verifies grouped conditions and common SQL predicates.
func TestWhereExpressions(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[User]
		id     gosqlite.Column[User]
		name   gosqlite.Column[User]
		active gosqlite.Column[User]
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[User](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if id, err = table.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if name, err = table.Column("Name"); err != nil {
		t.Fatal(err)
	}

	if active, err = table.Column("Active"); err != nil {
		t.Fatal(err)
	}

	for _, user := range []User{
		{Name: "Ada", Email: "ada1@example.test", Active: true},
		{Name: "Ada", Email: "ada2@example.test"},
		{Name: "Grace", Email: "grace@example.test", Active: true},
	} {
		if err = table.Insert(context.Background(), nil, &user); err != nil {
			t.Fatal(err)
		}
	}

	var users []*User
	if users, err = table.Select().Where(name.Eq("Ada").And(id.Gt(1).Or(active.Eq(true)))).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 2 || users[0].Name != "Ada" || users[1].Name != "Ada" {
		t.Fatalf("grouped condition returned unexpected rows: %#v", users)
	}

	if users, err = table.Select().Where(id.In(2, 3).And(id.Between(2, 3))).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 2 {
		t.Fatalf("IN and BETWEEN returned %d rows, expected 2", len(users))
	}

	if users, err = table.Select().Where(name.Like("Ad%").And(id.NotIn(1))).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 1 || users[0].ID != 2 {
		t.Fatalf("LIKE and NOT IN returned unexpected rows: %#v", users)
	}

	if users, err = table.Select().Where(name.NotLike("Ad%")).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 1 || users[0].Name != "Grace" {
		t.Fatalf("NOT LIKE returned unexpected rows: %#v", users)
	}

	if users, err = table.Select().Where(name.IsNotNull()).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 3 {
		t.Fatalf("IS NOT NULL returned %d rows, expected 3", len(users))
	}

	if users, err = table.Select().Where(name.IsNull()).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 0 {
		t.Fatalf("IS NULL matched non-null fields: %#v", users)
	}

	if users, err = table.Select().Where(id.In()).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 0 {
		t.Fatalf("empty IN matched rows: %#v", users)
	}

	if users, err = table.Select().Where(id.NotIn()).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 3 {
		t.Fatalf("empty NOT IN returned %d rows, expected 3", len(users))
	}

	var count int64
	if count, err = table.Select().Where(id.In(1, 2, 3)).Limit(1).Count(context.Background()); err != nil {
		t.Fatal(err)
	}

	if count != 3 {
		t.Fatalf("count with a multi-value condition returned %d, expected 3", count)
	}

	var statement string
	if statement, err = table.Select().Where(name.IsNull().Or(name.IsNotNull())).String(); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(statement, `("name" IS NULL OR "name" IS NOT NULL)`) {
		t.Fatalf("null checks were not grouped in SQL: %s", statement)
	}
}

// TestUpdateAndDelete verifies mutations stay limited to matching rows.
func TestUpdateAndDelete(t *testing.T) {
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

	if _, err = table.Update(nil).Set(name, "Ada Lovelace").Exec(context.Background()); err == nil {
		t.Fatal("expected an update without a condition to fail")
	}

	var affected int64
	if affected, err = table.Update(nil).Where(id.Eq(1)).Set(name, "Ada Lovelace").Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	if affected != 1 {
		t.Fatalf("expected one updated row, got %d", affected)
	}

	var users []*User
	if users, err = table.Select().Where(id.Eq(1)).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(users) != 1 || users[0].Name != "Ada Lovelace" {
		t.Fatalf("unexpected updated row: %#v", users)
	}

	if _, err = table.Delete(nil).Exec(context.Background()); err == nil {
		t.Fatal("expected a delete without a condition to fail")
	}

	if affected, err = table.Delete(nil).Where(id.Eq(1)).Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	if affected != 1 {
		t.Fatalf("expected one deleted row, got %d", affected)
	}

	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txerr error) {
		var deleted int64
		if deleted, txerr = table.Delete(tx).Where(id.Eq(2)).Exec(context.Background()); txerr != nil {
			return
		}

		if deleted != 1 {
			txerr = errors.New("transaction did not delete the selected row")
		}

		return
	}); err != nil {
		t.Fatal(err)
	}

	var count int64
	if count, err = table.Select().Count(context.Background()); err != nil {
		t.Fatal(err)
	} else if count != 0 {
		t.Fatalf("expected no remaining rows, got %d", count)
	}
}
