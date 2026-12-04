package config

import "reflect"

// Reflection helpers for gateway fields added by the 0.2.27 fixes. They keep
// the config tests compiling against the unfixed tree and fail at the explicit
// existence assertion when the field has not been added yet.

func gatewayBoolField(gateway *GatewayConfig, name string) (bool, bool) {
	field, ok := readableGatewayField(gateway, name)
	if !ok || field.Kind() != reflect.Bool {
		return false, false
	}
	return field.Bool(), true
}

func gatewayIntField(gateway *GatewayConfig, name string) (int, bool) {
	field, ok := readableGatewayField(gateway, name)
	if !ok || field.Kind() != reflect.Int {
		return 0, false
	}
	return int(field.Int()), true
}

func setGatewayIntField(gateway *GatewayConfig, name string, value int) bool {
	field, ok := addressableGatewayField(gateway, name)
	if !ok || field.Kind() != reflect.Int {
		return false
	}
	field.SetInt(int64(value))
	return true
}

func addressableGatewayField(gateway *GatewayConfig, name string) (reflect.Value, bool) {
	if gateway == nil {
		return reflect.Value{}, false
	}
	value := reflect.ValueOf(gateway)
	if value.Kind() != reflect.Pointer || value.IsNil() {
		return reflect.Value{}, false
	}
	field := value.Elem().FieldByName(name)
	if !field.IsValid() || !field.CanSet() {
		return reflect.Value{}, false
	}
	return field, true
}

func readableGatewayField(gateway *GatewayConfig, name string) (reflect.Value, bool) {
	if gateway == nil {
		return reflect.Value{}, false
	}
	value := reflect.ValueOf(gateway)
	if value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return reflect.Value{}, false
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return reflect.Value{}, false
	}
	field := value.FieldByName(name)
	if !field.IsValid() {
		return reflect.Value{}, false
	}
	return field, true
}
