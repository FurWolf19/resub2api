package service

import (
	"log/slog"

	"github.com/Wei-Shaw/sub2api/internal/config"
)

// enforceMaxTokensPerRequest applies gateway.max_tokens_per_request to a fully
// built usage row. It returns true when the row exceeds the ceiling: the cost is
// zeroed so the caller skips billing, the real token counters stay intact, and a
// warn audit log records who reported the impossible count.
func enforceMaxTokensPerRequest(cfg *config.Config, component string, usageLog *UsageLog) bool {
	if usageLog == nil {
		return false
	}
	limit := 0
	if cfg != nil {
		limit = cfg.Gateway.MaxTokensPerRequest
	}
	if limit <= 0 {
		return false
	}
	tokens := usageLog.TotalTokens()
	if tokens <= limit {
		return false
	}
	usageLog.ActualCost = 0
	// 账号统计成本同样清零，避免账号维度把这条异常用量记成一笔巨额成本。
	zeroCost := 0.0
	usageLog.AccountStatsCost = &zeroCost
	slog.Warn("gateway.max_tokens_per_request exceeded; billing skipped",
		"component", component,
		"account_id", usageLog.AccountID,
		"user_id", usageLog.UserID,
		"request_id", usageLog.RequestID,
		"tokens", tokens,
		"limit", limit,
	)
	return true
}
