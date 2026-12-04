package repository

import (
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/stretchr/testify/require"
)

// #4248 keeps the existing OpenAI/Codex response-header-timeout semantics:
// a non-positive configured value disables the local header timeout, a positive
// value is applied verbatim. This is a regression guard; the behaviour already
// holds on the unfixed tree. The failing evidence for B is the documentation
// assertion in the config package.
func TestApplyProfilePoolSettings_OpenAIHeaderTimeoutHonorsNonPositiveConfig(t *testing.T) {
	tests := []struct {
		name   string
		config int
		want   time.Duration
	}{
		{name: "zero disables", config: 0, want: 0},
		{name: "positive applies", config: 90, want: 90 * time.Second},
		{name: "negative disables", config: -1, want: 0},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc := &httpUpstreamService{cfg: &config.Config{Gateway: config.GatewayConfig{
				OpenAIResponseHeaderTimeout: tc.config,
			}}}

			settings := svc.applyProfilePoolSettings(poolSettings{}, service.HTTPUpstreamProfileOpenAI)
			require.Equal(t, tc.want, settings.responseHeaderTimeout)
		})
	}
}
