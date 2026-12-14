package gosqlite

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"encoding/gob"
	"errors"
	"fmt"
	"reflect"
	"time"
)

var (
	timeType      reflect.Type = reflect.TypeOf(time.Time{})
	byteSliceType reflect.Type = reflect.TypeOf([]byte(nil))
	valuerType    reflect.Type = reflect.TypeOf((*driver.Valuer)(nil)).Elem()
	scannerType   reflect.Type = reflect.TypeOf((*sql.Scanner)(nil)).Elem()
)

func fieldUsesGob(typeOf reflect.Type) (usesGob bool) {
	if typeOf.Kind() == reflect.Pointer {
		typeOf = typeOf.Elem()
	}

	if typeOf == timeType || typeOf == byteSliceType {
		return
	}

	switch typeOf.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Bool, reflect.String, reflect.Float32, reflect.Float64:
		return
	}

	if implementsSQLCodec(typeOf) {
		return
	}

	usesGob = true
	return
}

func validateGobType(typeOf reflect.Type) (err error) {
	if typeOf.Kind() == reflect.Pointer {
		typeOf = typeOf.Elem()
	}

	if typeOf.Kind() == reflect.Interface {
		return
	}

	var buffer bytes.Buffer
	if err = gob.NewEncoder(&buffer).Encode(reflect.New(typeOf).Elem().Interface()); err != nil {
		err = fmt.Errorf("Go field type %s cannot be encoded with gob: %w", typeOf, err)
	}

	return
}

func implementsSQLCodec(typeOf reflect.Type) (implements bool) {
	var pointerType reflect.Type
	if typeOf.Kind() == reflect.Pointer {
		pointerType = typeOf
		typeOf = typeOf.Elem()
	} else {
		pointerType = reflect.PointerTo(typeOf)
	}

	implements = (typeOf.Implements(valuerType) || pointerType.Implements(valuerType)) && (typeOf.Implements(scannerType) || pointerType.Implements(scannerType))
	return
}

func encodeFieldValue(value any, fieldType reflect.Type) (encoded any, err error) {
	if value == nil {
		encoded = value
		return
	}

	if !fieldUsesGob(fieldType) {
		encoded = value
		if fieldType.Kind() != reflect.Pointer && !fieldType.Implements(valuerType) && reflect.PointerTo(fieldType).Implements(valuerType) {
			var pointerValue reflect.Value = reflect.New(fieldType)
			pointerValue.Elem().Set(reflect.ValueOf(value))
			encoded = pointerValue.Interface()
		}

		return
	}

	var reflectedValue reflect.Value = reflect.ValueOf(value)
	if (reflectedValue.Kind() == reflect.Pointer || reflectedValue.Kind() == reflect.Interface) && reflectedValue.IsNil() {
		return
	}

	var buffer bytes.Buffer
	if err = gob.NewEncoder(&buffer).Encode(value); err != nil {
		err = fmt.Errorf("encode %s with gob: %w", fieldType, err)
		return
	}

	encoded = buffer.Bytes()
	return
}

func decodeGobField(destination reflect.Value, source any) (err error) {
	if source == nil {
		if destination.Kind() == reflect.Pointer || destination.Kind() == reflect.Interface {
			destination.SetZero()
			return
		}

		err = errors.New("database NULL cannot be assigned to a non-pointer Go field")
		return
	}

	var data []byte
	switch value := source.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		err = fmt.Errorf("gob column returned unsupported SQLite value %T", source)
		return
	}

	var target reflect.Value
	if destination.Kind() == reflect.Pointer {
		target = reflect.New(destination.Type().Elem())
	} else {
		target = reflect.New(destination.Type())
	}

	if err = gob.NewDecoder(bytes.NewReader(data)).Decode(target.Interface()); err != nil {
		err = fmt.Errorf("decode gob into %s: %w", destination.Type(), err)
		return
	}

	if destination.Kind() == reflect.Pointer {
		destination.Set(target)
	} else {
		destination.Set(target.Elem())
	}

	return
}

type gobFieldScanner struct {
	destination reflect.Value
}

func (scanner *gobFieldScanner) Scan(source any) (err error) {
	err = decodeGobField(scanner.destination, source)
	return
}
