package gosqlite_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/z46-dev/gosqlite"
)

type customText string

type compoundValue struct {
	Label string
	Count int
}

type compoundFields struct {
	ID       int64          `gosqlite:"id,pKey,autoIncr"`
	Metadata map[string]int `gosqlite:"metadata"`
	Details  compoundValue  `gosqlite:"details"`
	Tags     []string       `gosqlite:"tags"`
	Optional *compoundValue `gosqlite:"optional"`
	Created  time.Time      `gosqlite:"created_at"`
	Raw      []byte         `gosqlite:"raw"`
}

type primitiveFields struct {
	ID             int64      `gosqlite:"id,pKey,autoIncr"`
	Text           string     `gosqlite:"text,notNull"`
	Flag           bool       `gosqlite:"flag"`
	SignedInt      int        `gosqlite:"signed_int"`
	Signed8        int8       `gosqlite:"signed_8"`
	Signed         int16      `gosqlite:"signed"`
	Signed32       int32      `gosqlite:"signed_32"`
	Signed64       int64      `gosqlite:"signed_64"`
	UnsignedInt    uint       `gosqlite:"unsigned_int"`
	Unsigned8      uint8      `gosqlite:"unsigned_8"`
	Unsigned16     uint16     `gosqlite:"unsigned_16"`
	Unsigned       uint32     `gosqlite:"unsigned"`
	Unsigned64     uint64     `gosqlite:"unsigned_64"`
	Decimal32      float32    `gosqlite:"decimal_32"`
	Decimal64      float64    `gosqlite:"decimal_64"`
	Custom         customText `gosqlite:"custom"`
	OptionalText   *string    `gosqlite:"optional_text"`
	OptionalNumber *int64     `gosqlite:"optional_number"`
	Ignored        chan int   `gosqlite:"-"`
}

// TestPrimitiveAndNullableFields verifies primitive mappings, zero values, and NULL pointers.
func TestPrimitiveAndNullableFields(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[primitiveFields]
		rows   []*primitiveFields
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[primitiveFields](context.Background(), driver); err != nil {
		t.Fatal(err)
	}
	if _, err = gosqlite.CreateTable[primitiveFields](context.Background(), driver); err != nil {
		t.Fatalf("matching existing schema was rejected: %v", err)
	}

	if err = table.Insert(context.Background(), nil, &primitiveFields{}); err != nil {
		t.Fatal(err)
	}

	var (
		textValue   string          = "optional"
		numberValue int64           = 42
		second      primitiveFields = primitiveFields{
			Text:           "value",
			Flag:           true,
			SignedInt:      -2,
			Signed8:        -3,
			Signed:         -12,
			Signed32:       -32,
			Signed64:       -64,
			UnsignedInt:    2,
			Unsigned8:      3,
			Unsigned16:     16,
			Unsigned:       24,
			Unsigned64:     64,
			Decimal32:      3.5,
			Decimal64:      64.5,
			Custom:         "named primitive",
			OptionalText:   &textValue,
			OptionalNumber: &numberValue,
		}
	)
	if err = table.Insert(context.Background(), nil, &second); err != nil {
		t.Fatal(err)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 2 {
		t.Fatalf("expected 2 rows, got %d", len(rows))
	}

	if !reflect.DeepEqual(rows[0], &primitiveFields{ID: 1}) {
		t.Fatalf("zero and nil fields were not preserved: %#v", rows[0])
	}

	second.ID = 2
	if !reflect.DeepEqual(rows[1], &second) {
		t.Fatalf("primitive or nullable fields were not preserved: %#v", rows[1])
	}
}

// TestGobAndNativeCompoundFields verifies gob-backed values and native special types round-trip.
func TestGobAndNativeCompoundFields(t *testing.T) {
	var (
		driver  *gosqlite.Driver
		table   *gosqlite.Table[compoundFields]
		rows    []*compoundFields
		updated int64
		err     error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	if table, err = gosqlite.CreateTable[compoundFields](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	var expected compoundFields = compoundFields{
		Metadata: map[string]int{"score": 7, "visits": 2},
		Details:  compoundValue{Label: "Ada", Count: 3},
		Tags:     []string{"sql", "go"},
		Optional: &compoundValue{Label: "nested", Count: 9},
		Created:  time.Date(2025, time.March, 4, 5, 6, 7, 0, time.UTC),
		Raw:      []byte{0, 1, 2},
	}

	if err = table.Insert(context.Background(), nil, &expected); err != nil {
		t.Fatal(err)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if len(rows) != 1 {
		t.Fatalf("expected 1 row, got %d", len(rows))
	}

	expected.ID = 1
	if !reflect.DeepEqual(rows[0], &expected) {
		t.Fatalf("compound values were not preserved: %#v", rows[0])
	}

	expected.Metadata = map[string]int{"score": 10}
	if updated, err = table.Update(nil).Where(mustColumn[compoundFields](t, table, "ID").Eq(expected.ID)).SetRow(&expected).Exec(context.Background()); err != nil {
		t.Fatal(err)
	}

	if updated != 1 {
		t.Fatalf("expected 1 updated row, got %d", updated)
	}

	if rows, err = table.Select().All(context.Background()); err != nil {
		t.Fatal(err)
	}

	if !reflect.DeepEqual(rows[0], &expected) {
		t.Fatalf("updated compound values were not preserved: %#v", rows[0])
	}
}

func mustColumn[T any](t *testing.T, table *gosqlite.Table[T], field string) (column gosqlite.Column[T]) {
	t.Helper()
	var err error
	if column, err = table.Column(field); err != nil {
		t.Fatal(err)
	}

	return
}

// TestCreateTableHonorsContext verifies canceled table creation does not proceed.
func TestCreateTableHonorsContext(t *testing.T) {
	var (
		driver *gosqlite.Driver
		table  *gosqlite.Table[primitiveFields]
		err    error
	)

	if driver, err = gosqlite.Open(":memory:"); err != nil {
		t.Fatal(err)
	}

	defer driver.Close()

	var (
		ctx    context.Context
		cancel context.CancelFunc
	)

	ctx, cancel = context.WithCancel(context.Background())
	cancel()

	if _, err = gosqlite.CreateTable[primitiveFields](ctx, driver); err == nil {
		t.Fatal("expected canceled context to stop table creation")
	}

	if table, err = gosqlite.CreateTable[primitiveFields](context.Background(), driver); err != nil {
		t.Fatal(err)
	}

	if err = table.Insert(ctx, nil, &primitiveFields{}); err == nil {
		t.Fatal("expected canceled context to stop insert")
	}

	var count int64
	if count, err = table.Select().Count(context.Background()); err != nil {
		t.Fatal(err)
	}

	if count != 0 {
		t.Fatalf("canceled insert wrote %d rows", count)
	}

	ctx, cancel = context.WithCancel(context.Background())
	if err = driver.Transaction(ctx, func(tx *gosqlite.Tx) (txErr error) {
		cancel()
		return
	}); err == nil {
		t.Fatal("expected canceled transaction context to prevent commit")
	}
}
