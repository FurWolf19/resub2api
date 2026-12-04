package config

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// #516 requires a new gateway switch that controls whether legacy opus 4.5
// aliases try the requested model before falling back to the mapped target.
func TestGatewayConfigHasAntigravityModelAliasFallback(t *testing.T) {
	field, ok := reflect.TypeOf(GatewayConfig{}).FieldByName("AntigravityModelAliasFallback")
	require.True(t, ok, "GatewayConfig must define AntigravityModelAliasFallback")
	require.Equal(t, reflect.Bool, field.Type.Kind(), "AntigravityModelAliasFallback must be a bool")
	require.Equal(t, "antigravity_model_alias_fallback", field.Tag.Get("mapstructure"))
}

func TestLoadDefaultAntigravityModelAliasFallback(t *testing.T) {
	resetViperWithJWTSecret(t)

	cfg, err := Load()
	require.NoError(t, err)

	value, ok := gatewayBoolField(&cfg.Gateway, "AntigravityModelAliasFallback")
	require.True(t, ok, "GatewayConfig must define AntigravityModelAliasFallback")
	require.True(t, value, "gateway.antigravity_model_alias_fallback must default to true")
}

func TestLoadAntigravityModelAliasFallbackFromEnv(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_ANTIGRAVITY_MODEL_ALIAS_FALLBACK", "false")

	cfg, err := Load()
	require.NoError(t, err)

	value, ok := gatewayBoolField(&cfg.Gateway, "AntigravityModelAliasFallback")
	require.True(t, ok, "GatewayConfig must define AntigravityModelAliasFallback")
	require.False(t, value, "GATEWAY_ANTIGRAVITY_MODEL_ALIAS_FALLBACK=false must disable the switch")
}
