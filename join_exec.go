package gosqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

func (q *JoinedQuery[Result]) All(ctx context.Context) (results []*Result, err error) {
	if q == nil {
		err = errors.New("joined query is nil")
		return
	}

	if q.err != nil {
		err = q.err
		return
	}

	if len(q.joins) == 0 {
		err = errors.New("joined query requires at least one join")
		return
	}

	var (
		statement string
		args      []any
	)

	if statement, args, err = q.build(); err != nil {
		return
	}

	var (
		outputFields  []int
		pointerFields []bool
	)

	for _, source := range q.sources {
		var (
			fieldIndex int
			pointer    bool
		)

		if fieldIndex, pointer, err = resultFieldIndex(reflect.TypeOf((*Result)(nil)).Elem(), source); err != nil {
			return
		}

		if source.left && !pointer {
			err = fmt.Errorf("left joined result field %s must be a pointer", source.table.qualifier)
			return
		}

		outputFields = append(outputFields, fieldIndex)
		pointerFields = append(pointerFields, pointer)
	}

	var (
		driver *Driver     = q.sources[0].table.driver
		runner queryRunner = driver.db
	)

	if q.tx != nil {
		if q.tx.tx == nil || q.tx.driver != driver {
			err = errors.New("transaction does not belong to the joined tables' driver")
			return
		}

		runner = q.tx.tx
	}

	var rows *sql.Rows
	if rows, err = runner.QueryContext(ctx, statement, args...); err != nil {
		return
	}

	defer rows.Close()

	for rows.Next() {
		var (
			item        Result
			columnCount int
		)

		for _, source := range q.sources {
			columnCount += len(source.table.fields)
		}

		var (
			scanned      []sql.Null[any] = make([]sql.Null[any], columnCount)
			destinations []any           = make([]any, columnCount)
		)

		for index := range scanned {
			destinations[index] = &scanned[index]
		}

		if err = rows.Scan(destinations...); err != nil {
			return
		}

		var (
			itemValue    reflect.Value = reflect.ValueOf(&item).Elem()
			columnOffset int
		)

		for sourceIndex, source := range q.sources {
			var (
				resultField reflect.Value = itemValue.Field(outputFields[sourceIndex])
				keyValid    bool          = scanned[columnOffset+source.table.key].Valid
			)

			if !keyValid && source.left {
				resultField.SetZero()
				columnOffset += len(source.table.fields)
				continue
			}

			if !keyValid {
				err = fmt.Errorf("joined row has a null primary key for table %s", source.table.name)
				return
			}

			if pointerFields[sourceIndex] {
				resultField.Set(reflect.New(resultField.Type().Elem()))
				resultField = resultField.Elem()
			}

			for fieldIndex, field := range source.table.fields {
				if err = assignJoinedValue(resultField.FieldByIndex(field.index), scanned[columnOffset+fieldIndex].V); err != nil {
					err = fmt.Errorf("scan %s.%s: %w", source.table.name, field.name, err)
					return
				}
			}

			columnOffset += len(source.table.fields)
		}

		results = append(results, &item)
	}

	err = rows.Err()
	return
}

func resultFieldIndex(resultType reflect.Type, source joinedSource) (index int, isPointer bool, err error) {
	var (
		matchedField reflect.StructField
		found        bool
		expectedName string = source.table.typeOf.Name()
	)

	if source.table.alias != "" {
		expectedName = source.table.alias
	}

	for fieldIndex := range resultType.NumField() {
		var field reflect.StructField = resultType.Field(fieldIndex)
		if field.Name != expectedName && !strings.EqualFold(field.Name, expectedName) && field.Tag.Get("gosqlite") != expectedName {
			continue
		}

		if found {
			err = fmt.Errorf("result mapping for %s is ambiguous", expectedName)
			return
		}

		matchedField = field
		index = fieldIndex
		found = true
	}

	if !found {
		err = fmt.Errorf("result struct must have an exported field named %s or tagged gosqlite:%q", expectedName, expectedName)
		return
	}

	if !matchedField.IsExported() {
		err = fmt.Errorf("result field %s must be exported", matchedField.Name)
		return
	}

	if matchedField.Type == source.table.typeOf {
		return
	}

	if matchedField.Type.Kind() == reflect.Pointer && matchedField.Type.Elem() == source.table.typeOf {
		isPointer = true
		return
	}

	err = fmt.Errorf("result field %s must have type %s or *%s", matchedField.Name, source.table.typeOf, source.table.typeOf)
	return
}

func assignJoinedValue(destination reflect.Value, value any) (err error) {
	if fieldUsesGob(destination.Type()) {
		err = decodeGobField(destination, value)
		return
	}

	if destination.Kind() == reflect.Pointer {
		if value == nil {
			destination.SetZero()
			return
		}

		destination.Set(reflect.New(destination.Type().Elem()))
		err = assignJoinedValue(destination.Elem(), value)
		return
	}

	if value == nil {
		err = errors.New("database NULL cannot be assigned to a non-pointer Go field")
		return
	}

	var source reflect.Value = reflect.ValueOf(value)
	if source.Type().AssignableTo(destination.Type()) {
		destination.Set(source)
		return
	}

	if destination.Kind() == reflect.String && source.Kind() == reflect.Slice && source.Type().Elem().Kind() == reflect.Uint8 {
		destination.SetString(string(source.Bytes()))
		return
	}

	if destination.Kind() == reflect.String {
		destination.SetString(fmt.Sprint(value))
		return
	}

	if destination.Kind() == reflect.Bool {
		switch source.Kind() {
		case reflect.Bool:
			destination.SetBool(source.Bool())
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			destination.SetBool(source.Int() != 0)
		default:
			err = fmt.Errorf("cannot assign %s to bool", source.Type())
		}

		return
	}

	switch destination.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		if source.Kind() >= reflect.Int && source.Kind() <= reflect.Int64 {
			if destination.OverflowInt(source.Int()) {
				err = fmt.Errorf("value overflows %s", destination.Type())
				return
			}

			destination.SetInt(source.Int())
			return
		}
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		if source.Kind() >= reflect.Int && source.Kind() <= reflect.Int64 {
			var sourceInt int64 = source.Int()
			if sourceInt < 0 {
				err = fmt.Errorf("value overflows %s", destination.Type())
				return
			}

			var sourceUint uint64 = uint64(sourceInt) // #nosec G115 -- negative values are rejected above.
			if destination.OverflowUint(sourceUint) {
				err = fmt.Errorf("value overflows %s", destination.Type())
				return
			}

			destination.SetUint(sourceUint)
			return
		}

		if source.Kind() >= reflect.Uint && source.Kind() <= reflect.Uint64 {
			if destination.OverflowUint(source.Uint()) {
				err = fmt.Errorf("value overflows %s", destination.Type())
				return
			}

			destination.SetUint(source.Uint())
			return
		}
	case reflect.Float32, reflect.Float64:
		if source.Kind() >= reflect.Int && source.Kind() <= reflect.Int64 {
			destination.SetFloat(float64(source.Int()))
			return
		}

		if source.Kind() >= reflect.Uint && source.Kind() <= reflect.Uint64 {
			destination.SetFloat(float64(source.Uint()))
			return
		}

		if source.Kind() == reflect.Float32 || source.Kind() == reflect.Float64 {
			if destination.OverflowFloat(source.Float()) {
				err = fmt.Errorf("value overflows %s", destination.Type())
				return
			}

			destination.SetFloat(source.Float())
			return
		}
	}

	err = fmt.Errorf("cannot assign %s to %s", source.Type(), destination.Type())
	return
}
