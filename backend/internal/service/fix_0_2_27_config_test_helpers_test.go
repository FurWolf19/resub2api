package service

import "reflect"

// The 0.2.27 fixes add new gateway config fields. These helpers let the
// service-package tests compile and run against the unfixed tree: when the
// field is missing they return false instead of panicking, so the test fails
// on an explicit assertion rather than a compile error.

func setBoolField(target any, name string, value bool) bool {
	field, ok := addressableField(target, name)
	if !ok || field.Kind() != reflect.Bool {
		return false
	}
	field.SetBool(value)
	return true
}

func addressableField(target any, name string) (reflect.Value, bool) {
	value := reflect.ValueOf(target)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}, false
	}
	value = value.Elem()
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	field := value.FieldByName(name)
	if !field.IsValid() || !field.CanSet() {
		return reflect.Value{}, false
	}
	return field, true
}
