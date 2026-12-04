//go:build unit

package service

import "reflect"

// setIntField mirrors setBoolField for integer gateway config fields. It lives
// in a unit-tagged file because only the unit-tagged tests set integer fields,
// while the untagged helper file must stay in the default test build for the
// antigravity tests.

func setIntField(target any, name string, value int) bool {
	field, ok := addressableField(target, name)
	if !ok || field.Kind() != reflect.Int {
		return false
	}
	field.SetInt(int64(value))
	return true
}
