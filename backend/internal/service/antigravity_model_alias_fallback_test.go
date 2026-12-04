package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

// #516: the default mapping sends the two legacy opus 4.5 aliases straight to
// claude-opus-4-6-thinking. Accounts that cannot serve 4.6 get a 404 and today
// the gateway never retries the requested alias, then reports the 404 as 502.

const (
	legacyOpus45ThinkingAlias = "claude-opus-4-5-thinking"
	legacyOpus45VersionAlias  = "claude-opus-4-5-20251101"
	legacyOpus45MappedTarget  = "claude-opus-4-6-thinking"
)

func antigravityModelNotFoundResponse() *http.Response {
	body := `{"error":{"code":404,"message":"Requested entity was not found.","status":"NOT_FOUND"}}`
	return &http.Response{
		StatusCode: http.StatusNotFound,
		Header:     http.Header{"X-Request-Id": []string{"req-model-404"}},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func newAliasFallbackService(cfg *config.Config, upstream HTTPUpstream) *AntigravityGatewayService {
	return &AntigravityGatewayService{
		settingService: NewSettingService(&antigravitySettingRepoStub{}, cfg),
		tokenProvider:  &AntigravityTokenProvider{},
		httpUpstream:   upstream,
	}
}

func newAliasFallbackConfig(aliasFallback bool) *config.Config {
	cfg := &config.Config{Gateway: config.GatewayConfig{MaxLineSize: defaultMaxLineSize}}
	// Intentionally ignore the result: on the unfixed tree the field does not
	// exist yet and the test must fail on observable behaviour, not compile.
	setBoolField(&cfg.Gateway, "AntigravityModelAliasFallback", aliasFallback)
	return cfg
}

func newAliasFallbackAccount(modelMapping map[string]any) *Account {
	credentials := map[string]any{
		"access_token": "token",
		"expires_at":   time.Now().Add(time.Hour).Format(time.RFC3339),
		"project_id":   "proj",
	}
	if modelMapping != nil {
		credentials["model_mapping"] = modelMapping
	}
	return &Account{
		ID:          517,
		Name:        "acc-alias-fallback",
		Platform:    PlatformAntigravity,
		Type:        AccountTypeOAuth,
		Status:      StatusActive,
		Schedulable: true,
		Concurrency: 1,
		Credentials: credentials,
	}
}

func newAliasFallbackContext(t *testing.T, model string) (*gin.Context, *httptest.ResponseRecorder, []byte) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]any{
			{"role": "user", "content": "hello"},
		},
		"max_tokens": 16,
		"stream":     true,
	})
	require.NoError(t, err)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", bytes.NewReader(body))
	return c, recorder, body
}

func requestModel(body []byte) string {
	return gjson.GetBytes(body, "model").String()
}

func requireErrorType(t *testing.T, recorder *httptest.ResponseRecorder, want string) {
	t.Helper()
	require.Equal(t, want, gjson.GetBytes(recorder.Body.Bytes(), "error.type").String(),
		"response body: %s", recorder.Body.String())
}

// AC-A1: with the switch on, the first upstream attempt uses the requested
// legacy alias and a success needs no fallback.
func TestAntigravityForward_LegacyOpus45AliasTriesRequestedModelFirst(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{antigravityCompatSuccessResponse()}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, _, body := newAliasFallbackContext(t, legacyOpus45ThinkingAlias)

	result, err := svc.Forward(context.Background(), c, account, body, false)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, upstream.requestBodies, 1, "a successful first attempt must not be retried")
	require.Equal(t, legacyOpus45ThinkingAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45ThinkingAlias, result.UpstreamModel,
		"a successful alias attempt must bill the requested alias, not the mapped target")
}

// AC-A2: a 404 on the requested alias retries once with the mapped target.
func TestAntigravityForward_LegacyOpus45AliasFallsBackToMappedModelOn404(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
		antigravityModelNotFoundResponse(),
		antigravityCompatSuccessResponse(),
	}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, _, body := newAliasFallbackContext(t, legacyOpus45ThinkingAlias)

	result, err := svc.Forward(context.Background(), c, account, body, false)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Len(t, upstream.requestBodies, 2)
	require.Equal(t, legacyOpus45ThinkingAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45MappedTarget, requestModel(upstream.requestBodies[1]))
}

// AC-A3: if the mapped target also returns 404, stop after the single fallback
// and surface a real 404 instead of the current 502.
func TestAntigravityForward_LegacyOpus45AliasStopsAfterFallback404(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
		antigravityModelNotFoundResponse(),
		antigravityModelNotFoundResponse(),
	}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, recorder, body := newAliasFallbackContext(t, legacyOpus45VersionAlias)

	result, err := svc.Forward(context.Background(), c, account, body, false)
	require.Error(t, err)
	require.Nil(t, result)
	require.Len(t, upstream.requestBodies, 2, "fallback must not chain a third model")
	require.Equal(t, legacyOpus45VersionAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45MappedTarget, requestModel(upstream.requestBodies[1]))
	require.Equal(t, http.StatusNotFound, recorder.Code)
	requireErrorType(t, recorder, "not_found_error")
}

// AC-A4: with the switch off the adapter keeps the old behaviour: send the
// mapped target directly, never retry, but still map 404 to 404.
func TestAntigravityForward_LegacyOpus45AliasFallbackDisabled(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{antigravityModelNotFoundResponse()}}
	svc := newAliasFallbackService(newAliasFallbackConfig(false), upstream)
	account := newAliasFallbackAccount(nil)
	c, recorder, body := newAliasFallbackContext(t, legacyOpus45ThinkingAlias)

	result, err := svc.Forward(context.Background(), c, account, body, false)
	require.Error(t, err)
	require.Nil(t, result)
	require.Len(t, upstream.requestBodies, 1)
	require.Equal(t, legacyOpus45MappedTarget, requestModel(upstream.requestBodies[0]))
	require.Equal(t, http.StatusNotFound, recorder.Code)
	requireErrorType(t, recorder, "not_found_error")
}

// AC-A5: non-legacy mappings are unchanged: no requested-model first attempt,
// no fallback, and a 404 is reported as 404.
func TestAntigravityForward_NonLegacyMappingDoesNotFallback(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{antigravityModelNotFoundResponse()}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(map[string]any{
		"claude-sonnet-4-5": "claude-sonnet-4-6",
	})
	c, recorder, body := newAliasFallbackContext(t, "claude-sonnet-4-5")

	result, err := svc.Forward(context.Background(), c, account, body, false)
	require.Error(t, err)
	require.Nil(t, result)
	require.Len(t, upstream.requestBodies, 1)
	require.Equal(t, "claude-sonnet-4-6", requestModel(upstream.requestBodies[0]))
	require.Equal(t, http.StatusNotFound, recorder.Code)
	requireErrorType(t, recorder, "not_found_error")
}

func newAliasFallbackChatContext(t *testing.T, model string) (*gin.Context, *httptest.ResponseRecorder, []byte) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	body, err := json.Marshal(map[string]any{
		"model": model,
		"messages": []map[string]any{
			{"role": "user", "content": "hello"},
		},
		"max_tokens": 16,
	})
	require.NoError(t, err)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	return c, recorder, body
}

// AC-B1: the chat/completions compat route also uses the requested legacy alias
// on its first attempt and bills the alias when that attempt succeeds.
func TestAntigravityCompatChatCompletions_LegacyOpus45AliasTriesRequestedModelFirst(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{antigravityCompatSuccessResponse()}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, recorder, body := newAliasFallbackChatContext(t, legacyOpus45ThinkingAlias)

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, upstream.requestBodies, 1, "a successful first attempt must not be retried")
	require.Equal(t, legacyOpus45ThinkingAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45ThinkingAlias, result.UpstreamModel,
		"a successful alias attempt must bill the requested alias, not the mapped target")
}

// AC-B2: a 404 on the requested alias retries once with the mapped target and
// bills the mapped target that actually served the request.
func TestAntigravityCompatChatCompletions_LegacyOpus45AliasFallsBackOn404(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
		antigravityModelNotFoundResponse(),
		antigravityCompatSuccessResponse(),
	}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, recorder, body := newAliasFallbackChatContext(t, legacyOpus45ThinkingAlias)

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Len(t, upstream.requestBodies, 2)
	require.Equal(t, legacyOpus45ThinkingAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45MappedTarget, requestModel(upstream.requestBodies[1]))
	require.Equal(t, legacyOpus45MappedTarget, result.UpstreamModel)
}

// AC-B3: if the mapped target also returns 404, stop after the single fallback
// and surface a 404 instead of chaining another model.
func TestAntigravityCompatChatCompletions_LegacyOpus45AliasStopsAfterFallback404(t *testing.T) {
	upstream := &queuedHTTPUpstreamStub{responses: []*http.Response{
		antigravityModelNotFoundResponse(),
		antigravityModelNotFoundResponse(),
	}}
	svc := newAliasFallbackService(newAliasFallbackConfig(true), upstream)
	account := newAliasFallbackAccount(nil)
	c, recorder, body := newAliasFallbackChatContext(t, legacyOpus45VersionAlias)

	result, err := svc.ForwardAsChatCompletions(context.Background(), c, account, body, nil)
	require.Error(t, err)
	require.Nil(t, result)
	require.Len(t, upstream.requestBodies, 2, "fallback must not chain a third model")
	require.Equal(t, legacyOpus45VersionAlias, requestModel(upstream.requestBodies[0]))
	require.Equal(t, legacyOpus45MappedTarget, requestModel(upstream.requestBodies[1]))
	require.Equal(t, http.StatusNotFound, recorder.Code)
}
