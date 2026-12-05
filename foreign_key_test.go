package gosqlite_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/z46-dev/gosqlite"
)

// TestForeignKeyEnforcement verifies references and delete actions.
func TestForeignKeyEnforcement(t *testing.T) {
	var (
		driver        *gosqlite.Driver
		parents       *gosqlite.Table[fkParent]
		children      *gosqlite.Table[fkChild]
		parentID      gosqlite.Column[fkParent]
		childParentID gosqlite.Column[fkChild]
		err           error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if parents, err = gosqlite.CreateTable[fkParent](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if children, err = gosqlite.CreateTable[fkChild](context.Background(), driver); err != nil {
		t.Fatal(err)
	}
	if _, err = gosqlite.CreateTable[fkChild](context.Background(), driver); err != nil {
		t.Fatalf("matching foreign-key schema was rejected: %v", err)
	}

	if parentID, err = parents.Column("ID"); err != nil {
		t.Fatal(err)
	}

	if childParentID, err = children.Column("ParentID"); err != nil {
		t.Fatal(err)
	}

	if err = children.Insert(context.Background(), nil, &fkChild{ID: 1, ParentID: 9}); err == nil {
		t.Fatal("expected an unknown foreign key to fail")
	}

	if err = parents.Insert(context.Background(), nil, &fkParent{ID: 9}); err != nil {
		t.Fatal(err)
	}

	if err = children.Insert(context.Background(), nil, &fkChild{ID: 1, ParentID: 9}); err != nil {
		t.Fatal(err)
	}

	if _, err = parents.Delete(nil).Where(parentID.Eq(9)).Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	var childrenAfterDelete []*fkChild
	if childrenAfterDelete, err = children.Select().Where(childParentID.Eq(9)).All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(childrenAfterDelete) != 0 {
		t.Fatalf("expected cascade to remove child rows, got %#v", childrenAfterDelete)
	}
}

// TestForeignKeysAreEnabledOnPooledConnections verifies connection-local PRAGMAs.
func TestForeignKeysAreEnabledOnPooledConnections(t *testing.T) {
	var (
		driver   *gosqlite.Driver
		parents  *gosqlite.Table[fkParent]
		children *gosqlite.Table[fkChild]
		openTx   chan struct{} = make(chan struct{})
		closeTx  chan struct{} = make(chan struct{})
		finished chan struct{} = make(chan struct{})
		txErr    error
		err      error
	)

	if driver, err = gosqlite.Open(filepath.Join(t.TempDir(), "foreign_keys.db")); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if parents, err = gosqlite.CreateTable[fkParent](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if children, err = gosqlite.CreateTable[fkChild](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if err = parents.Insert(context.Background(), nil, &fkParent{ID: 9}); err != nil {
		t.Fatal(err)
	}

	go func() {
		txErr = driver.Transaction(context.Background(), func(tx *gosqlite.Tx) (callbackErr error) {
			close(openTx)
			<-closeTx

			return
		})

		close(finished)
	}()

	<-openTx

	var insertErr error = children.Insert(context.Background(), nil, &fkChild{ID: 1, ParentID: 100})
	close(closeTx)
	<-finished

	if insertErr == nil {
		t.Fatal("expected the second pooled connection to enforce the foreign key")
	}

	if !strings.Contains(strings.ToLower(insertErr.Error()), "foreign key") {
		t.Fatalf("expected a foreign key constraint error, got %v", insertErr)
	}

	if txErr != nil {
		t.Fatal(txErr)
	}
}
