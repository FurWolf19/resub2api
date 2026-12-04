package service

// #516: the default mapping redirects the two legacy opus 4.5 aliases to
// claude-opus-4-6-thinking. Accounts that cannot serve 4.6 answer 404, so the
// adapter tries the requested alias first and only then the mapped target.
var legacyOpus45AliasModels = map[string]struct{}{
	"claude-opus-4-5-thinking": {},
	"claude-opus-4-5-20251101": {},
}

func isLegacyOpus45AliasModel(model string) bool {
	_, ok := legacyOpus45AliasModels[model]
	return ok
}

// antigravityModelAliasFallbackEnabled defaults to true when the service or its
// config is not wired, matching the shipped configuration default.
func (s *AntigravityGatewayService) antigravityModelAliasFallbackEnabled() bool {
	if s == nil || s.settingService == nil || s.settingService.cfg == nil {
		return true
	}
	return s.settingService.cfg.Gateway.AntigravityModelAliasFallback
}

// shouldTryRequestedModelFirst reports whether the first upstream attempt should
// carry the requested alias instead of the mapped target. Only the two legacy
// opus 4.5 aliases participate; every other mapping keeps the old behaviour.
func (s *AntigravityGatewayService) shouldTryRequestedModelFirst(originalModel, mappedModel string) bool {
	if originalModel == mappedModel || !isLegacyOpus45AliasModel(originalModel) {
		return false
	}
	return s.antigravityModelAliasFallbackEnabled()
}

// antigravityAliasFirstAttempt returns the model to send on the first upstream
// attempt plus whether the "requested alias first" strategy is active. Shared by
// the /v1/messages route and the chat-completions/responses compatibility routes
// so the alias-first decision lives in one place.
func (s *AntigravityGatewayService) antigravityAliasFirstAttempt(originalModel, mappedModel string) (firstAttemptModel string, tryRequestedFirst bool) {
	firstAttemptModel = mappedModel
	tryRequestedFirst = s.shouldTryRequestedModelFirst(originalModel, mappedModel)
	if tryRequestedFirst {
		firstAttemptModel = originalModel
	}
	return firstAttemptModel, tryRequestedFirst
}

// antigravityAliasFallbackResponse reports whether a first attempt that carried
// the requested alias should be retried once with the mapped target. Any
// upstream 404 counts; callers must attempt this fallback at most once.
func antigravityAliasFallbackResponse(tryRequestedFirst bool, statusCode int, body []byte) bool {
	return tryRequestedFirst && isModelNotFoundError(statusCode, body)
}
