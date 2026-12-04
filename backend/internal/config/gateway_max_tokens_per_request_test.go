package config

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

// #6066 adds a per-request usage token ceiling so a single absurd usage report
// cannot drive the wallet balance to a huge negative number.
func TestGatewayConfigHasMaxTokensPerRequest(t *testing.T) {
	field, ok := reflect.TypeOf(GatewayConfig{}).FieldByName("MaxTokensPerRequest")
	require.True(t, ok, "GatewayConfig must define MaxTokensPerRequest")
	require.Equal(t, reflect.Int, field.Type.Kind(), "MaxTokensPerRequest must be an int")
	require.Equal(t, "max_tokens_per_request", field.Tag.Get("mapstructure"))
}

func TestLoadMaxTokensPerRequestDefault(t *testing.T) {
	resetViperWithJWTSecret(t)

	cfg, err := Load()
	require.NoError(t, err)

	limit, ok := gatewayIntField(&cfg.Gateway, "MaxTokensPerRequest")
	require.True(t, ok, "GatewayConfig must define MaxTokensPerRequest")
	require.Equal(t, 5_000_000, limit, "gateway.max_tokens_per_request must default to 5000000")
}

func TestLoadMaxTokensPerRequestFromEnv(t *testing.T) {
	resetViperWithJWTSecret(t)
	t.Setenv("GATEWAY_MAX_TOKENS_PER_REQUEST", "12345")

	cfg, err := Load()
	require.NoError(t, err)

	limit, ok := gatewayIntField(&cfg.Gateway, "MaxTokensPerRequest")
	require.True(t, ok, "GatewayConfig must define MaxTokensPerRequest")
	require.Equal(t, 12_345, limit)
}

func TestValidateMaxTokensPerRequestNonNegative(t *testing.T) {
	resetViperWithJWTSecret(t)
	cfg, err := Load()
	require.NoError(t, err)
	require.NoError(t, cfg.Validate(), "default config must validate before mutating the field")

	require.True(t, setGatewayIntField(&cfg.Gateway, "MaxTokensPerRequest", -1),
		"GatewayConfig must define MaxTokensPerRequest so it can be validated")
	err = cfg.Validate()
	require.Error(t, err)
	require.Contains(t, err.Error(), "gateway.max_tokens_per_request")

	require.True(t, setGatewayIntField(&cfg.Gateway, "MaxTokensPerRequest", 0))
	require.NoError(t, cfg.Validate(), "0 must disable the ceiling and remain valid")
}
