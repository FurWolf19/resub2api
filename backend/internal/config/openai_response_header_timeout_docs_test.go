package config

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// #4248: the timeout itself is already implemented, but operators were never
// told that a short value causes account switches while the request may still
// have produced upstream usage. The docs must carry that risk and a safe range.
func TestOpenAIResponseHeaderTimeoutDocsDescribeFailoverBillingRisk(t *testing.T) {
	configSource, err := os.ReadFile("config.go")
	require.NoError(t, err)
	configBlock := commentBlockBefore(string(configSource), `mapstructure:"openai_response_header_timeout"`)
	require.NotEmpty(t, configBlock, "config.go must keep the OpenAIResponseHeaderTimeout comment block")
	assertHeaderTimeoutRiskDoc(t, "config.go", configBlock)

	exampleSource, err := os.ReadFile("../../../deploy/config.example.yaml")
	require.NoError(t, err)
	exampleBlock := hashCommentBlockBefore(string(exampleSource), "openai_response_header_timeout:")
	require.NotEmpty(t, exampleBlock, "deploy/config.example.yaml must keep the openai_response_header_timeout comment block")
	assertHeaderTimeoutRiskDoc(t, "deploy/config.example.yaml", exampleBlock)
}

func assertHeaderTimeoutRiskDoc(t *testing.T, where, block string) {
	t.Helper()
	require.Contains(t, block, "换号", "%s must warn that a short timeout switches accounts", where)
	require.Contains(t, block, "重复计费", "%s must warn that switching accounts can bill twice", where)

	normalized := strings.NewReplacer(
		" ", "", "\t", "",
		"–", "-", "—", "-", "－", "-",
		"~", "-", "～", "-", "至", "-", "到", "-",
	).Replace(block)
	require.Contains(t, normalized, "60-120", "%s must recommend 60-120 seconds", where)
}

// commentBlockBefore collects the contiguous // comment lines immediately above
// the first line containing marker.
func commentBlockBefore(source, marker string) string {
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		if !strings.Contains(line, marker) {
			continue
		}
		var block []string
		for j := i - 1; j >= 0; j-- {
			trimmed := strings.TrimSpace(lines[j])
			if !strings.HasPrefix(trimmed, "//") {
				break
			}
			block = append([]string{trimmed}, block...)
		}
		return strings.Join(block, "\n")
	}
	return ""
}

// hashCommentBlockBefore is the YAML counterpart of commentBlockBefore.
func hashCommentBlockBefore(source, marker string) string {
	lines := strings.Split(source, "\n")
	for i, line := range lines {
		if !strings.Contains(line, marker) {
			continue
		}
		var block []string
		for j := i - 1; j >= 0; j-- {
			trimmed := strings.TrimSpace(lines[j])
			if !strings.HasPrefix(trimmed, "#") {
				break
			}
			block = append([]string{trimmed}, block...)
		}
		return strings.Join(block, "\n")
	}
	return ""
}
