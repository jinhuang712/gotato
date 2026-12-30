package storetest

import (
	"bytes"
	"fmt"
	"reflect"
	"time"
)

var timeType = reflect.TypeFor[time.Time]()

// fieldsPerValue is more fields than any value that filled fills, so that no two
// writes give one field the same number.
const fieldsPerValue = 1000

// filled returns a T whose every exported field, found by reflection, has a
// value of its own that is also unlike the one it has for any other write. So a
// store that drops a field, or keeps the one of an earlier write, is caught by
// every check that compares what it reads, also for a field added after the check
// was written. It panics on a type of field it does not know, which fails the
// check it is called in, so a new one is never skipped quietly.
func filled[T any](write uint64) T {
	var value T
	f := filler{write: write}
	f.fill(reflect.ValueOf(&value).Elem(), reflect.TypeFor[T]().Name())
	return value
}

// filler numbers the fields of one write.
type filler struct {
	write  uint64
	fields uint64
}

// next is a number that no other field of any write has.
func (f *filler) next() uint64 {
	f.fields++
	return f.write*fieldsPerValue + f.fields
}

func (f *filler) fill(v reflect.Value, path string) {
	switch v.Kind() {
	case reflect.Struct:
		f.fillStruct(v, path)
	case reflect.Map:
		f.fillMap(v, path)
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		f.fill(v.Index(0), path+"[0]")
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		f.fill(v.Elem(), path)
	case reflect.String:
		v.SetString(fmt.Sprintf("%s-%d", path, f.next()))
	case reflect.Bool:
		// A bool has two values, so it differs between a write and the next.
		v.SetBool(f.write%2 == 1)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		v.SetInt(int64(f.next()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		v.SetUint(f.next())
	case reflect.Float32, reflect.Float64:
		v.SetFloat(float64(f.next()) + 0.5)
	default:
		panic(cannotFill(v, path))
	}
}

// fillStruct fills a time as a whole, and any other struct by its exported
// fields.
func (f *filler) fillStruct(v reflect.Value, path string) {
	if v.Type() == timeType {
		v.Set(reflect.ValueOf(at(int(f.next())).Add(123 * time.Millisecond)))
		return
	}
	for i := range v.NumField() {
		if field := v.Type().Field(i); field.IsExported() {
			f.fill(v.Field(i), path+"."+field.Name)
		}
	}
}

// fillMap gives a map of strings one key and one value.
func (f *filler) fillMap(v reflect.Value, path string) {
	if v.Type().Key().Kind() != reflect.String || v.Type().Elem().Kind() != reflect.String {
		panic(cannotFill(v, path))
	}
	key, value := reflect.New(v.Type().Key()).Elem(), reflect.New(v.Type().Elem()).Elem()
	f.fill(key, path+".key")
	f.fill(value, path+".value")
	v.Set(reflect.MakeMap(v.Type()))
	v.SetMapIndex(key, value)
}

func cannotFill(v reflect.Value, path string) string {
	return fmt.Sprintf("storetest: the field %s is a %s, which the suite cannot fill: teach it, so that the new field is checked", path, v.Type())
}

// differ names the first field in which got differs from want, or returns "".
// Times are equal when they are the same instant.
func differ(path string, got, want any) string {
	return differValue(reflect.ValueOf(got), reflect.ValueOf(want), path)
}

func differValue(got, want reflect.Value, path string) string {
	switch want.Kind() {
	case reflect.Struct:
		return differStruct(got, want, path)
	case reflect.Slice:
		return differSlice(got, want, path)
	case reflect.Map:
		return differMap(got, want, path)
	case reflect.Pointer:
		if got.IsNil() != want.IsNil() {
			return fmt.Sprintf("%s = %v, want %v", path, got.Interface(), want.Interface())
		}
		if !want.IsNil() {
			return differValue(got.Elem(), want.Elem(), path)
		}
	default:
		if !reflect.DeepEqual(got.Interface(), want.Interface()) {
			return fmt.Sprintf("%s = %v, want %v", path, got.Interface(), want.Interface())
		}
	}
	return ""
}

// differStruct is differValue for a struct: a time by its instant, any other
// struct by its exported fields in order.
func differStruct(got, want reflect.Value, path string) string {
	if want.Type() == timeType {
		gotAt, _ := reflect.TypeAssert[time.Time](got)
		if wantAt, _ := reflect.TypeAssert[time.Time](want); !gotAt.Equal(wantAt) {
			return fmt.Sprintf("%s = %v, want %v", path, gotAt, wantAt)
		}
		return ""
	}
	for i := range want.NumField() {
		if !want.Type().Field(i).IsExported() {
			continue
		}
		if diff := differValue(got.Field(i), want.Field(i), path+"."+want.Type().Field(i).Name); diff != "" {
			return diff
		}
	}
	return ""
}

// differSlice is differValue for a slice: its length, then each item in order.
// Bytes that are equal are compared at once, since an Entry can hold a megabyte.
func differSlice(got, want reflect.Value, path string) string {
	if got.Len() != want.Len() {
		return fmt.Sprintf("%s has %d items, want %d", path, got.Len(), want.Len())
	}
	if want.Type().Elem().Kind() == reflect.Uint8 && bytes.Equal(got.Bytes(), want.Bytes()) {
		return ""
	}
	for i := range want.Len() {
		if diff := differValue(got.Index(i), want.Index(i), fmt.Sprintf("%s[%d]", path, i)); diff != "" {
			return diff
		}
	}
	return ""
}

// differMap is differValue for a map: its length, then each key of want.
func differMap(got, want reflect.Value, path string) string {
	if got.Len() != want.Len() {
		return fmt.Sprintf("%s has %d items, want %d", path, got.Len(), want.Len())
	}
	for _, key := range want.MapKeys() {
		if !got.MapIndex(key).IsValid() || !reflect.DeepEqual(got.MapIndex(key).Interface(), want.MapIndex(key).Interface()) {
			return fmt.Sprintf("%s lost the key %v", path, key)
		}
	}
	return ""
}
