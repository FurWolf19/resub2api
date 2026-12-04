//go:build unit

package service

import (
	"bytes"
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

func captureWarnLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buffer bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &buffer
}

// #6066: a single usage report above gateway.max_tokens_per_request must not
// reach billing, must still be written as a zero-cost usage row, and must leave
// an audit trail. The gateway request itself is treated as successful.
func TestGatewayServiceRecordUsage_MaxTokensPerRequestSkipsBillingAndAudits(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, userRepo, &openAIRecordUsageSubRepoStub{})

	setIntField(&svc.cfg.Gateway, "MaxTokensPerRequest", 5_000_000)
	logs := captureWarnLogs(t)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_max_tokens_skip",
			Usage: ClaudeUsage{
				InputTokens:  5_000_000,
				OutputTokens: 11,
			},
			Model:    "claude-sonnet-4",
			Duration: time.Second,
		},
		APIKey:  &APIKey{ID: 501, Quota: 100},
		User:    &User{ID: 601},
		Account: &Account{ID: 701},
	})
	require.NoError(t, err, "an over-limit usage report must not fail the request")
	require.Equal(t, 0, billingRepo.calls, "over-limit usage must not reach the billing repository")
	require.Equal(t, 0, userRepo.deductCalls, "over-limit usage must not deduct the wallet balance")

	require.Equal(t, 1, usageRepo.calls, "the usage row must still be written for observability")
	require.NotNil(t, usageRepo.lastLog)
	require.Zero(t, usageRepo.lastLog.ActualCost, "the over-limit usage row must be zero-cost")
	require.Equal(t, 5_000_011, usageRepo.lastLog.TotalTokens(), "the real token count must be preserved")

	audit := logs.String()
	require.Contains(t, audit, "max_tokens_per_request", "a warn audit log must name the ceiling")
	require.Contains(t, audit, "account_id=701")
	require.Contains(t, audit, "user_id=601")
	require.Contains(t, audit, "request_id=gateway_max_tokens_skip")
	require.Contains(t, audit, "tokens=5000011")
	require.Contains(t, audit, "limit=5000000")
}

// AC-D5: usage under the ceiling still bills normally.
func TestGatewayServiceRecordUsage_WithinMaxTokensPerRequestStillBills(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})

	setIntField(&svc.cfg.Gateway, "MaxTokensPerRequest", 5_000_000)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_max_tokens_within",
			Usage: ClaudeUsage{
				InputTokens:  10,
				OutputTokens: 6,
			},
			Model:    "claude-sonnet-4",
			Duration: time.Second,
		},
		APIKey:  &APIKey{ID: 501, Quota: 100},
		User:    &User{ID: 601},
		Account: &Account{ID: 701},
	})
	require.NoError(t, err)
	require.Equal(t, 1, billingRepo.calls, "usage under the ceiling must still bill")
	require.Equal(t, 1, usageRepo.calls)
}

// AC-D6: limit 0 disables the ceiling entirely.
func TestGatewayServiceRecordUsage_ZeroMaxTokensPerRequestDisablesGuard(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	svc := newGatewayRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{})

	setIntField(&svc.cfg.Gateway, "MaxTokensPerRequest", 0)

	err := svc.RecordUsage(context.Background(), &RecordUsageInput{
		Result: &ForwardResult{
			RequestID: "gateway_max_tokens_disabled",
			Usage: ClaudeUsage{
				InputTokens:  5_000_000,
				OutputTokens: 11,
			},
			Model:    "claude-sonnet-4",
			Duration: time.Second,
		},
		APIKey:  &APIKey{ID: 501, Quota: 100},
		User:    &User{ID: 601},
		Account: &Account{ID: 701},
	})
	require.NoError(t, err)
	require.Equal(t, 1, billingRepo.calls, "max_tokens_per_request=0 must disable the ceiling")
}

// F5: the ceiling must also zero the precomputed account-stats cost so a runaway
// token report cannot be recorded as a huge cost on the account dimension.
func TestEnforceMaxTokensPerRequest_ZeroesAccountStatsCost(t *testing.T) {
	statsCost := 42.5
	usageLog := &UsageLog{
		InputTokens:      5_000_000,
		OutputTokens:     11,
		ActualCost:       9.5,
		AccountStatsCost: &statsCost,
	}
	cfg := &config.Config{}
	require.True(t, setIntField(&cfg.Gateway, "MaxTokensPerRequest", 5_000_000))

	require.True(t, enforceMaxTokensPerRequest(cfg, "service.gateway", usageLog))
	require.Zero(t, usageLog.ActualCost)
	require.NotNil(t, usageLog.AccountStatsCost)
	require.Zero(t, *usageLog.AccountStatsCost, "account stats cost must be zeroed with the actual cost")
}

// F6: the OpenAI standalone RecordUsage path has its own ceiling check and must
// skip billing plus write the audit row without failing the request.
func TestOpenAIGatewayServiceRecordUsage_MaxTokensPerRequestSkipsBillingAndAudits(t *testing.T) {
	usageRepo := &openAIRecordUsageLogRepoStub{inserted: true}
	billingRepo := &openAIRecordUsageBillingRepoStub{result: &UsageBillingApplyResult{Applied: true}}
	userRepo := &openAIRecordUsageUserRepoStub{}
	svc := newOpenAIRecordUsageServiceWithBillingRepoForTest(usageRepo, billingRepo, userRepo, &openAIRecordUsageSubRepoStub{}, nil)
	require.True(t, setIntField(&svc.cfg.Gateway, "MaxTokensPerRequest", 5_000_000))
	logs := captureWarnLogs(t)

	err := svc.RecordUsage(context.Background(), &OpenAIRecordUsageInput{
		Result: &OpenAIForwardResult{
			RequestID: "openai_max_tokens_skip",
			Usage:     OpenAIUsage{InputTokens: 5_000_000, OutputTokens: 11},
			Model:     "gpt-5.1",
			Duration:  time.Second,
		},
		APIKey:  &APIKey{ID: 502, Quota: 100, Group: &Group{RateMultiplier: 1}},
		User:    &User{ID: 602},
		Account: &Account{ID: 702, Type: AccountTypeAPIKey},
	})
	require.NoError(t, err, "an over-limit OpenAI usage report must not fail the request")
	require.Equal(t, 0, billingRepo.calls, "over-limit OpenAI usage must not reach billing")
	require.Equal(t, 0, userRepo.deductCalls)
	require.Equal(t, 1, usageRepo.calls)
	require.NotNil(t, usageRepo.lastLog)
	require.Zero(t, usageRepo.lastLog.ActualCost)
	require.Equal(t, 5_000_011, usageRepo.lastLog.TotalTokens())

	audit := logs.String()
	require.Contains(t, audit, "max_tokens_per_request")
	require.Contains(t, audit, "account_id=702")
	require.Contains(t, audit, "user_id=602")
	require.Contains(t, audit, "request_id=openai_max_tokens_skip")
}
