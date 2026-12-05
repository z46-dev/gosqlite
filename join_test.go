package gosqlite_test

import (
	"context"
	"errors"
	"testing"

	"github.com/z46-dev/gosqlite"
)

// TestJoinsMapRowsIntoCallerTypes tests joins without generated types.
func TestJoinsMapRowsIntoCallerTypes(t *testing.T) {
	var (
		driver        *gosqlite.Driver
		users         *gosqlite.Table[User]
		orders        *gosqlite.Table[Order]
		profiles      *gosqlite.Table[Profile]
		userID        gosqlite.Column[User]
		orderUserID   gosqlite.Column[Order]
		profileUserID gosqlite.Column[Profile]
		orderTotal    gosqlite.Column[Order]
		err           error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if users, err = gosqlite.CreateTable[User](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if orders, err = gosqlite.CreateTable[Order](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if profiles, err = gosqlite.CreateTable[Profile](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if userID, err = users.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if orderUserID, err = orders.Column("UserID"); err != nil {
		t.Fatal(err)
	}

	if profileUserID, err = profiles.Column("UserID"); err != nil {
		t.Fatal(err)
	}

	if orderTotal, err = orders.Column("Total"); err != nil {
		t.Fatal(err)
	}

	if err = users.Insert(context.Background(), nil, &User{Name: "Ada", Email: "ada@example.test", Active: true}); err != nil {
		t.Fatal(err)
	}

	if err = users.Insert(context.Background(), nil, &User{Name: "Grace", Email: "grace@example.test"}); err != nil {
		t.Fatal(err)
	}

	if err = orders.Insert(context.Background(), nil, &Order{ID: 1, UserID: 1, Total: 120}); err != nil {
		t.Fatal(err)
	}

	if err = orders.Insert(context.Background(), nil, &Order{ID: 2, UserID: 1, Total: 75}); err != nil {
		t.Fatal(err)
	}

	if err = profiles.Insert(context.Background(), nil, &Profile{ID: 1, UserID: 1, Bio: "mathematician"}); err != nil {
		t.Fatal(err)
	}

	var innerRows []*testUserOrderProfile
	if innerRows, err = gosqlite.Select[testUserOrderProfile](users).
		Join(orders, gosqlite.On(userID, orderUserID)).
		Join(profiles, gosqlite.On(userID, profileUserID)).
		Where(orderTotal.GreaterThan(100)).
		All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(innerRows) != 1 || innerRows[0].User.Name != "Ada" || !innerRows[0].User.Active || innerRows[0].Order.Total != 120 || innerRows[0].Profile.Bio != "mathematician" {
		t.Fatalf("unexpected inner join results: %#v", innerRows)
	}

	var combinedRows []*testUserOrderProfile
	if combinedRows, err = gosqlite.Select[testUserOrderProfile](users).
		Join(orders, gosqlite.On(userID, orderUserID)).
		Join(profiles, gosqlite.On(userID, profileUserID)).
		Where(orderTotal.GreaterThan(100).Or(orderTotal.LessThan(80))).
		All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(combinedRows) != 2 {
		t.Fatalf("joined OR condition returned %d rows, expected 2", len(combinedRows))
	}

	var leftRows []*testUserOrderProfile
	if leftRows, err = gosqlite.Select[testUserOrderProfile](users).
		LeftJoin(orders, gosqlite.On(userID, orderUserID)).
		LeftJoin(profiles, gosqlite.On(userID, profileUserID)).
		OrderBy(userID.Asc(), orderTotal.Asc()).
		All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(leftRows) != 3 || leftRows[0].Order == nil || leftRows[1].Order == nil || leftRows[0].Profile == nil || leftRows[0].Profile.Nickname != nil || leftRows[2].Order != nil || leftRows[2].Profile != nil {
		t.Fatalf("unexpected left join results: %#v", leftRows)
	}

	var transactionalRows []*testUserOrderProfile
	if err = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (txerr error) {
		if transactionalRows, txerr = gosqlite.Select[testUserOrderProfile](users).
			Join(orders, gosqlite.On(userID, orderUserID)).
			WithTx(tx).
			All(context.Background()); txerr != nil {
			return
		}

		if len(transactionalRows) != 2 {
			txerr = errors.New("transactional join did not return both matching orders")
		}

		return
	}); err != nil {
		t.Fatal(err)
	}
}

// TestAliasedSelfJoinMapsExplicitResultFields verifies aliases support self joins.
func TestAliasedSelfJoinMapsExplicitResultFields(t *testing.T) {
	var (
		driver            *gosqlite.Driver
		table             *gosqlite.Table[Employee]
		employees         *gosqlite.AliasedTable[Employee]
		managers          *gosqlite.AliasedTable[Employee]
		employeeID        gosqlite.Column[Employee]
		employeeManagerID gosqlite.Column[Employee]
		managerID         gosqlite.Column[Employee]
		rows              []*EmployeeHierarchy
		err               error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[Employee](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	employees = table.As("employee")
	managers = table.As("manager")

	if employeeID, err = employees.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if employeeManagerID, err = employees.Column("ManagerID"); err != nil {
		t.Fatal(err)
	}

	if managerID, err = managers.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if err = table.Insert(context.Background(), nil, &Employee{ID: 1, Name: "Ada"}); err != nil {
		t.Fatal(err)
	}

	var adaID int64 = 1
	if err = table.Insert(context.Background(), nil, &Employee{ID: 2, Name: "Grace", ManagerID: &adaID}); err != nil {
		t.Fatal(err)
	}

	if rows, err = gosqlite.Select[EmployeeHierarchy](employees).
		LeftJoin(managers, gosqlite.On(employeeManagerID, managerID)).
		OrderBy(employeeID.Asc()).
		All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 2 || rows[0].Manager != nil || rows[1].Manager == nil || rows[1].Manager.Name != "Ada" {
		t.Fatalf("unexpected aliased self-join results: %#v", rows)
	}

	if _, err = gosqlite.Select[InvalidEmployeeHierarchy](employees).
		LeftJoin(managers, gosqlite.On(employeeManagerID, managerID)).
		All(context.Background()); err == nil {
		t.Fatal("expected missing result mappings to fail")
	}

	if _, err = gosqlite.Select[InvalidLeftEmployeeHierarchy](employees).
		LeftJoin(managers, gosqlite.On(employeeManagerID, managerID)).
		All(context.Background()); err == nil {
		t.Fatal("expected a left-joined result field to require a pointer")
	}

	if _, err = gosqlite.Select[WrongEmployeeHierarchy](employees).
		LeftJoin(managers, gosqlite.On(employeeManagerID, managerID)).
		All(context.Background()); err == nil {
		t.Fatal("expected an incompatible result field type to fail")
	}
}
