package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/kitutil"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

const (
	pricingProbeStatusHealthy     = "healthy"
	pricingProbeStatusDegraded    = "degraded"
	pricingProbeStatusUnavailable = "unavailable"
	pricingProbeStatusUnsupported = "unsupported"

	pricingChannelStatusHealthy     = "healthy"
	pricingChannelStatusUnhealthy   = "unhealthy"
	pricingChannelStatusUnsupported = "unsupported"

	pricingProbeMaxChannels    = 10
	pricingProbeMaxConcurrency = 4
	pricingProbeDetailMaxRunes = 240

	pricingProbeTokenName = "Model liveness test"
)

var (
	pricingProbePerChannelTimeout = 20 * time.Second
	pricingProbeOverallTimeout    = 35 * time.Second
)

// pricingProbeChannelFn executes one channel probe and is swappable in tests.
var pricingProbeChannelFn = func(ctx context.Context, channel *model.Channel, opts channelTestOptions) testResult {
	return testChannelWithOptions(ctx, channel, opts)
}

// pricingProbeChannelsLookupFn resolves enabled channels for (group, model) and is swappable in tests.
var pricingProbeChannelsLookupFn = model.GetEnabledChannelsForGroupModel

// pricingProbePreflightFn validates model pricing and caller wallet balance before probing.
var pricingProbePreflightFn = preflightPricingProbeBilling

// pricingProbeGetUserQuotaFn fetches the caller's remaining wallet quota after probing.
var pricingProbeGetUserQuotaFn = func(userID int) (int, error) {
	if model.DB == nil {
		return 0, errors.New("database not initialized")
	}
	return model.GetUserQuota(userID, false)
}

type pricingModelTestRequest struct {
	Model string `json:"model"`
	Group string `json:"group"`
}

type pricingModelChannelProbe struct {
	Index       int    `json:"index"`
	Status      string `json:"status"`
	LatencyMs   int64  `json:"latency_ms"`
	Quota       int    `json:"quota"`
	Reason      string `json:"reason,omitempty"`
	ChannelID   int    `json:"channel_id,omitempty"`
	ChannelName string `json:"channel_name,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

type pricingModelProbeData struct {
	Model               string                     `json:"model"`
	Group               string                     `json:"group"`
	Status              string                     `json:"status"`
	TotalChannels       int                        `json:"total_channels"`
	TestedChannels      int                        `json:"tested_channels"`
	HealthyChannels     int                        `json:"healthy_channels"`
	UnhealthyChannels   int                        `json:"unhealthy_channels"`
	UnsupportedChannels int                        `json:"unsupported_channels"`
	Truncated           bool                       `json:"truncated"`
	MinLatencyMs        int64                      `json:"min_latency_ms,omitempty"`
	AvgLatencyMs        int64                      `json:"avg_latency_ms,omitempty"`
	TotalQuota          int                        `json:"total_quota"`
	RemainingQuota      *int                       `json:"remaining_quota,omitempty"`
	CheckedAt           int64                      `json:"checked_at"`
	Channels            []pricingModelChannelProbe `json:"channels"`
}

type pricingProbeError struct {
	statusCode int
	errorCode  string
	message    string
}

func (e *pricingProbeError) Error() string {
	return e.message
}

type pricingProbeInFlight struct {
	done chan struct{}
	data pricingModelProbeData
	err  error
}

var (
	pricingProbeMu          sync.Mutex
	pricingProbeInFlightMap = make(map[string]*pricingProbeInFlight)
)

// resetPricingProbeState clears in-flight tracking (for tests).
func resetPricingProbeState() {
	pricingProbeMu.Lock()
	defer pricingProbeMu.Unlock()
	pricingProbeInFlightMap = make(map[string]*pricingProbeInFlight)
}

// TestPricingModel probes live availability for a model under a specific usable
// group on the Model Square. Every probe bills the authenticated caller's own
// wallet for each succeeded channel check (failed/unsupported channels are not
// charged) and records consume logs under that caller. Multiple enabled
// channels backing the same (group, model) are tested concurrently (up to
// pricingProbeMaxChannels, ordered by priority DESC, weight DESC, id ASC).
func TestPricingModel(c *gin.Context) {
	callerUserID := c.GetInt("id")
	if callerUserID <= 0 {
		common.ApiErrorStatus(c, http.StatusUnauthorized, common.NewMessage("Please sign in to test model liveness"))
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8<<10)
	var req pricingModelTestRequest
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid test request"))
		return
	}

	modelName := strings.TrimSpace(req.Model)
	group := strings.TrimSpace(req.Group)
	if modelName == "" || group == "" {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Model and group are required"))
		return
	}
	if group == "all" || group == "auto" {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Please select a specific group to test"))
		return
	}

	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	if userGroup == "" && model.DB != nil {
		if userCache, err := model.GetUserCache(callerUserID); err == nil && userCache != nil {
			userGroup = userCache.Group
		}
	}
	userSetting := service.GetContextUserSetting(c)
	usableGroup := service.GetUserUsableGroupsWithSetting(userGroup, userSetting)
	if _, ok := usableGroup[group]; !ok || !service.GroupHasConfiguredRatioWithSetting(userGroup, group, userSetting) {
		common.ApiErrorStatus(c, http.StatusForbidden, common.NewMessage("Group is not available"))
		return
	}

	callerReqID := c.GetString(common.RequestIdKey)
	callerIP := c.ClientIP()

	data, err := runUserPricingModelProbe(c.Request.Context(), pricingProbeCaller{
		UserID:    callerUserID,
		UserGroup: userGroup,
		RequestID: callerReqID,
		ClientIP:  callerIP,
	}, group, modelName)
	if err != nil {
		var probeErr *pricingProbeError
		if errors.As(err, &probeErr) {
			extra := gin.H{}
			if probeErr.errorCode != "" {
				extra["error_code"] = probeErr.errorCode
			}
			common.ApiErrorStatus(c, probeErr.statusCode, common.NewMessage(probeErr.message), extra)
			return
		}
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			common.ApiErrorStatus(c, http.StatusRequestTimeout, common.NewMessage("Upstream request timed out"))
			return
		}
		common.ApiError(c, err)
		return
	}

	isAdmin := c.GetInt("role") >= common.RoleAdminUser
	common.ApiSuccess(c, projectPricingProbeForRole(data, isAdmin))
}

type pricingProbeCaller struct {
	UserID    int
	UserGroup string
	RequestID string
	ClientIP  string
}

func pricingProbeUserKey(userID int, group, modelName string) string {
	return fmt.Sprintf("%d\x00%s\x00%s", userID, group, modelName)
}

// runUserPricingModelProbe deduplicates accidental concurrent double-clicks by
// the SAME user on the same (group, model), while never sharing results or
// charges across different users.
func runUserPricingModelProbe(ctx context.Context, caller pricingProbeCaller, group, modelName string) (pricingModelProbeData, error) {
	key := pricingProbeUserKey(caller.UserID, group, modelName)

	pricingProbeMu.Lock()
	if flight, ok := pricingProbeInFlightMap[key]; ok {
		pricingProbeMu.Unlock()
		select {
		case <-flight.done:
			if flight.err != nil {
				return pricingModelProbeData{}, flight.err
			}
			return clonePricingProbeData(flight.data), nil
		case <-ctx.Done():
			return pricingModelProbeData{}, ctx.Err()
		}
	}

	flight := &pricingProbeInFlight{done: make(chan struct{})}
	pricingProbeInFlightMap[key] = flight
	pricingProbeMu.Unlock()

	go func() {
		probeCtx, cancel := context.WithTimeout(context.Background(), pricingProbeOverallTimeout)
		defer cancel()

		data, err := executePricingModelProbe(probeCtx, caller, group, modelName)
		flight.data = data
		flight.err = err

		pricingProbeMu.Lock()
		delete(pricingProbeInFlightMap, key)
		pricingProbeMu.Unlock()
		close(flight.done)
	}()

	select {
	case <-flight.done:
		if flight.err != nil {
			return pricingModelProbeData{}, flight.err
		}
		return clonePricingProbeData(flight.data), nil
	case <-ctx.Done():
		return pricingModelProbeData{}, ctx.Err()
	}
}

func preflightPricingProbeBilling(caller pricingProbeCaller, group, modelName string, testableCount int) error {
	if testableCount <= 0 {
		return nil
	}
	if model.DB == nil {
		return nil
	}

	cache, err := model.GetUserCache(caller.UserID)
	if err != nil {
		return err
	}

	w := httptest.NewRecorder()
	probeCtx, _ := gin.CreateTestContext(w)
	probeCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	cache.WriteContext(probeCtx)
	probeCtx.Set("id", caller.UserID)
	probeCtx.Set("group", group)
	probeCtx.Set("original_model", modelName)

	testReq := buildTestRequest(modelName, "", nil, false)
	info, err := relaycommon.GenRelayInfo(probeCtx, types.RelayFormatOpenAI, testReq, nil)
	if err != nil {
		return err
	}
	if err := attachTestBillingRequestInput(info, testReq); err != nil {
		return err
	}

	priceData, err := helper.ModelPriceHelper(probeCtx, info, pricingProbeEstimatedPromptTokens, testReq.GetTokenCountMeta())
	if err != nil {
		return &pricingProbeError{
			statusCode: http.StatusBadRequest,
			errorCode:  string(types.ErrorCodeModelPriceError),
			message:    err.Error(),
		}
	}

	perChannelReserve := resolveBillableTestReserveQuota(info, priceData)
	if perChannelReserve <= 0 {
		return nil
	}

	userQuota, err := model.GetUserQuota(caller.UserID, false)
	if err != nil {
		return err
	}
	requiredQuota := perChannelReserve * testableCount
	if userQuota < requiredQuota {
		return &pricingProbeError{
			statusCode: http.StatusForbidden,
			errorCode:  string(types.ErrorCodeInsufficientUserQuota),
			message:    "Insufficient balance to run model liveness check",
		}
	}
	return nil
}

func executePricingModelProbe(ctx context.Context, caller pricingProbeCaller, group, modelName string) (pricingModelProbeData, error) {
	channels, err := pricingProbeChannelsLookupFn(group, modelName)
	if err != nil {
		return pricingModelProbeData{}, err
	}

	totalChannels := len(channels)
	if totalChannels == 0 {
		return pricingModelProbeData{
			Model:          modelName,
			Group:          group,
			Status:         pricingProbeStatusUnavailable,
			TotalChannels:  0,
			TestedChannels: 0,
			CheckedAt:      time.Now().Unix(),
			Channels:       []pricingModelChannelProbe{},
		}, nil
	}

	truncated := false
	targetChannels := channels
	if len(targetChannels) > pricingProbeMaxChannels {
		targetChannels = targetChannels[:pricingProbeMaxChannels]
		truncated = true
	}

	testableCount := 0
	for _, ch := range targetChannels {
		if !isUnsupportedPricingProbeChannel(ch) {
			testableCount++
		}
	}

	if err := pricingProbePreflightFn(caller, group, modelName, testableCount); err != nil {
		return pricingModelProbeData{}, err
	}

	results := make([]pricingModelChannelProbe, len(targetChannels))
	sem := make(chan struct{}, min(pricingProbeMaxConcurrency, len(targetChannels)))
	var wg sync.WaitGroup

	for i, ch := range targetChannels {
		wg.Add(1)
		go func(idx int, channel *model.Channel) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[idx] = pricingModelChannelProbe{
					Index:       idx + 1,
					Status:      pricingChannelStatusUnhealthy,
					Reason:      "Upstream request timed out",
					ChannelID:   channel.Id,
					ChannelName: channel.Name,
					Detail:      truncateProbeDetail(ctx.Err().Error()),
				}
				return
			}
			results[idx] = probeSingleChannelForPricing(ctx, idx+1, channel, caller, group, modelName)
		}(i, ch)
	}
	wg.Wait()

	var (
		healthyCount     int
		unhealthyCount   int
		unsupportedCount int
		minLatencyMs     int64
		latencySumMs     int64
		totalQuota       int
	)

	for _, item := range results {
		totalQuota += item.Quota
		switch item.Status {
		case pricingChannelStatusHealthy:
			healthyCount++
			latencySumMs += item.LatencyMs
			if minLatencyMs == 0 || item.LatencyMs < minLatencyMs {
				minLatencyMs = item.LatencyMs
			}
		case pricingChannelStatusUnsupported:
			unsupportedCount++
		default:
			unhealthyCount++
		}
	}

	testedCount := healthyCount + unhealthyCount
	overallStatus := pricingProbeStatusUnavailable
	switch {
	case testedCount == 0 && unsupportedCount > 0:
		overallStatus = pricingProbeStatusUnsupported
	case healthyCount > 0 && unhealthyCount == 0:
		overallStatus = pricingProbeStatusHealthy
	case healthyCount > 0 && unhealthyCount > 0:
		overallStatus = pricingProbeStatusDegraded
	default:
		overallStatus = pricingProbeStatusUnavailable
	}

	var avgLatencyMs int64
	if healthyCount > 0 {
		avgLatencyMs = latencySumMs / int64(healthyCount)
	}

	var remainingQuota *int
	if currentQuota, qErr := pricingProbeGetUserQuotaFn(caller.UserID); qErr == nil {
		remainingQuota = &currentQuota
	}

	common.SysLog(common.LogText(
		"pricing model probe completed: user_id=%d group=%s model=%s status=%s total=%d tested=%d healthy=%d unhealthy=%d unsupported=%d quota=%d",
		caller.UserID, group, modelName, overallStatus, totalChannels, len(targetChannels), healthyCount, unhealthyCount, unsupportedCount, totalQuota,
	))

	return pricingModelProbeData{
		Model:               modelName,
		Group:               group,
		Status:              overallStatus,
		TotalChannels:       totalChannels,
		TestedChannels:      len(targetChannels),
		HealthyChannels:     healthyCount,
		UnhealthyChannels:   unhealthyCount,
		UnsupportedChannels: unsupportedCount,
		Truncated:           truncated,
		MinLatencyMs:        minLatencyMs,
		AvgLatencyMs:        avgLatencyMs,
		TotalQuota:          totalQuota,
		RemainingQuota:      remainingQuota,
		CheckedAt:           time.Now().Unix(),
		Channels:            results,
	}, nil
}

func isUnsupportedPricingProbeChannel(channel *model.Channel) bool {
	if channel == nil {
		return true
	}
	switch channel.Type {
	case constant.ChannelTypeMidjourney,
		constant.ChannelTypeMidjourneyPlus,
		constant.ChannelTypeSunoAPI,
		constant.ChannelTypeKling,
		constant.ChannelTypeJimeng,
		constant.ChannelTypeDoubaoVideo,
		constant.ChannelTypeVidu,
		constant.ChannelTypeSora:
		return true
	case constant.ChannelTypeTaskPlugin:
		plugin, bound := service.PluginOfChannel(channel)
		return !(bound && plugin.Meta.HasProviderPart())
	default:
		return false
	}
}

func resolvePricingProbeSpec(channel *model.Channel, modelName string) (endpointType string, isStream bool) {
	isStream = shouldUseStreamForAutomaticChannelTest(channel)
	if channel == nil {
		return "", isStream
	}
	switch channel.Type {
	case constant.ChannelTypeCodex:
		return string(constant.EndpointTypeOpenAIResponse), true
	case constant.ChannelTypeJina:
		return string(constant.EndpointTypeJinaRerank), false
	}
	if common.IsOpenAIResponseOnlyModel(modelName) {
		return string(constant.EndpointTypeOpenAIResponse), isStream
	}
	return "", isStream
}

func probeSingleChannelForPricing(
	ctx context.Context,
	index int,
	channel *model.Channel,
	caller pricingProbeCaller,
	group string,
	modelName string,
) pricingModelChannelProbe {
	if isUnsupportedPricingProbeChannel(channel) {
		return pricingModelChannelProbe{
			Index:       index,
			Status:      pricingChannelStatusUnsupported,
			LatencyMs:   0,
			Quota:       0,
			Reason:      "Channel type does not support live test",
			ChannelID:   channel.Id,
			ChannelName: channel.Name,
		}
	}

	endpointType, isStream := resolvePricingProbeSpec(channel, modelName)
	chCtx, cancel := context.WithTimeout(ctx, pricingProbePerChannelTimeout)
	defer cancel()

	start := time.Now()
	result := pricingProbeChannelFn(chCtx, channel, channelTestOptions{
		TestUserID:      caller.UserID,
		TestModel:       modelName,
		EndpointType:    endpointType,
		IsStream:        isStream,
		GroupOverride:   group,
		SkipConsumeLog:  false,
		BillCaller:      true,
		TokenName:       pricingProbeTokenName,
		LogContent:      pricingProbeTokenName,
		CallerRequestID: caller.RequestID,
		CallerClientIP:  caller.ClientIP,
	})
	latencyMs := max(int64(1), time.Since(start).Milliseconds())

	var rawErr error
	if result.localErr != nil {
		rawErr = result.localErr
	} else if result.newAPIError != nil {
		rawErr = result.newAPIError
	}

	if rawErr != nil {
		rawMsg := rawErr.Error()
		redactedDetail := redactAdminProbeDetail(rawMsg, channel, result.context)
		if errors.Is(rawErr, service.ErrInsufficientWalletQuota) ||
			(result.newAPIError != nil && result.newAPIError.GetErrorCode() == types.ErrorCodeInsufficientUserQuota) {
			return pricingModelChannelProbe{
				Index:       index,
				Status:      pricingChannelStatusUnhealthy,
				LatencyMs:   latencyMs,
				Quota:       0,
				Reason:      "Insufficient balance to run model liveness check",
				ChannelID:   channel.Id,
				ChannelName: channel.Name,
				Detail:      redactedDetail,
			}
		}
		if errors.Is(chCtx.Err(), context.DeadlineExceeded) {
			rawMsg = "timeout: " + rawMsg
			redactedDetail = redactAdminProbeDetail(rawMsg, channel, result.context)
		}
		if strings.Contains(strings.ToLower(rawMsg), "channel test is not supported") {
			return pricingModelChannelProbe{
				Index:       index,
				Status:      pricingChannelStatusUnsupported,
				LatencyMs:   latencyMs,
				Quota:       0,
				Reason:      "Channel type does not support live test",
				ChannelID:   channel.Id,
				ChannelName: channel.Name,
				Detail:      redactedDetail,
			}
		}
		return pricingModelChannelProbe{
			Index:       index,
			Status:      pricingChannelStatusUnhealthy,
			LatencyMs:   latencyMs,
			Quota:       0,
			Reason:      sanitizePricingProbeError(rawMsg),
			ChannelID:   channel.Id,
			ChannelName: channel.Name,
			Detail:      redactedDetail,
		}
	}

	return pricingModelChannelProbe{
		Index:       index,
		Status:      pricingChannelStatusHealthy,
		LatencyMs:   latencyMs,
		Quota:       result.chargedQuota,
		ChannelID:   channel.Id,
		ChannelName: channel.Name,
	}
}

// sanitizePricingProbeError collapses raw upstream/channel errors into safe,
// non-leaking public messages matching controller/availability.go conventions.
func sanitizePricingProbeError(raw string) string {
	lower := strings.ToLower(raw)
	switch {
	case strings.Contains(lower, "timeout"),
		strings.Contains(lower, "timed out"),
		strings.Contains(lower, "deadline exceeded"):
		return "Upstream request timed out"
	case strings.Contains(lower, "429"),
		strings.Contains(lower, "rate limit"),
		strings.Contains(lower, "rate_limit"),
		strings.Contains(lower, "too many requests"),
		strings.Contains(lower, "quota"),
		strings.Contains(lower, "overloaded"),
		strings.Contains(lower, "insufficient"):
		return "Upstream capacity temporarily unavailable"
	case strings.Contains(lower, "401"),
		strings.Contains(lower, "403"),
		strings.Contains(lower, "unauthorized"),
		strings.Contains(lower, "forbidden"),
		strings.Contains(lower, "invalid api key"),
		strings.Contains(lower, "invalid_api_key"),
		strings.Contains(lower, "authentication"),
		strings.Contains(lower, "permission"):
		return "Upstream access temporarily unavailable"
	case strings.Contains(lower, "model not found"),
		strings.Contains(lower, "model_not_found"),
		strings.Contains(lower, "unknown model"),
		strings.Contains(lower, "unknown provider"),
		strings.Contains(lower, "does not exist"),
		strings.Contains(lower, "no such model"),
		strings.Contains(lower, "unsupported model"):
		return "Requested model temporarily unavailable"
	default:
		return "Upstream request failed"
	}
}

var (
	probeKeyPrefixPattern   = regexp.MustCompile(`(?i)\b(sk|pk|rk|ak|gsk|xai|nvapi|hf|ghp|gho)-[A-Za-z0-9._-]{4,}`)
	probeGoogleKeyPattern   = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{10,}\b`)
	probeBearerPattern      = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/=-]{6,}`)
	probeKeyParamPattern    = regexp.MustCompile(`(?i)\b(api[_-]?key|access[_-]?token|secret[_-]?key|x-api-key|authorization)\s*([:=])\s*(['"]?)[^\s'",;}]{4,}(['"]?)`)
	probeAnyURLPattern      = regexp.MustCompile(`(?i)(?:https?|wss?)://[^\s"'<>()\[\]{}]+`)
	probeDomainAfterPattern = regexp.MustCompile(`(?i)\b(?:https?://)?(?:[a-z0-9-]+\.)+(?:com|cn|net|org|io|ai|dev|app|fun|work|host|top|xyz|me|co|cc|vip|pro|cloud|site|online|tech|store|shop|icu|gg|uk|jp|de|fr)(?:/[^\s"'<>()\[\]{}]*)?`)
)

// redactAdminProbeDetail strips API keys, channel credentials, upstream hosts,
// and external URLs even from admin diagnostic details so screenshots or
// delegated admin views never leak upstream keys or upstream vendor websites.
func redactAdminProbeDetail(raw string, channel *model.Channel, probeCtx *gin.Context) string {
	masked := raw

	// 1. Collect upstream addresses from synthetic probe context & channel config.
	var upstreamAddrs []string
	if probeCtx != nil {
		upstreamAddrs = append(upstreamAddrs, common.UpstreamAddresses(probeCtx)...)
	}
	if channel != nil {
		if baseURL := strings.TrimSpace(channel.GetBaseURL()); baseURL != "" {
			upstreamAddrs = append(upstreamAddrs, baseURL)
		}
		if proxy := strings.TrimSpace(channel.GetSetting().Proxy); proxy != "" {
			upstreamAddrs = append(upstreamAddrs, proxy)
		}
		// 2. Scrub the channel's own configured API key(s) verbatim.
		for _, k := range channel.GetKeys() {
			trimmed := strings.TrimSpace(k)
			if len(trimmed) >= 4 {
				masked = strings.ReplaceAll(masked, trimmed, "[REDACTED_KEY]")
			}
		}
		if rawKey := strings.TrimSpace(channel.Key); len(rawKey) >= 4 && !strings.Contains(rawKey, "\n") {
			masked = strings.ReplaceAll(masked, rawKey, "[REDACTED_KEY]")
		}
	}

	// 3. Apply NewAPI's built-in upstream host, IP, and URL query/userinfo masking.
	masked = kitutil.MaskSensitiveInfo(masked, upstreamAddrs...)

	// 4. Scrub any remaining API key / Bearer token / URL / domain patterns.
	masked = probeBearerPattern.ReplaceAllString(masked, "Bearer ***")
	masked = probeKeyParamPattern.ReplaceAllString(masked, "${1}${2}${3}***${4}")
	masked = probeKeyPrefixPattern.ReplaceAllString(masked, "${1}-***")
	masked = probeGoogleKeyPattern.ReplaceAllString(masked, "AIza***")
	masked = probeAnyURLPattern.ReplaceAllString(masked, "[REDACTED_URL]")
	masked = probeDomainAfterPattern.ReplaceAllString(masked, "[REDACTED_HOST]")

	return truncateProbeDetail(masked)
}

func truncateProbeDetail(raw string) string {
	clean := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(raw, "\r", " "), "\n", " "))
	if utf8.RuneCountInString(clean) <= pricingProbeDetailMaxRunes {
		return clean
	}
	runes := []rune(clean)
	return string(runes[:pricingProbeDetailMaxRunes]) + "…"
}

func clonePricingProbeData(src pricingModelProbeData) pricingModelProbeData {
	dst := src
	if src.RemainingQuota != nil {
		rem := *src.RemainingQuota
		dst.RemainingQuota = &rem
	}
	if src.Channels != nil {
		dst.Channels = make([]pricingModelChannelProbe, len(src.Channels))
		copy(dst.Channels, src.Channels)
	}
	return dst
}

func projectPricingProbeForRole(src pricingModelProbeData, isAdmin bool) pricingModelProbeData {
	dst := clonePricingProbeData(src)
	if isAdmin {
		return dst
	}
	for i := range dst.Channels {
		dst.Channels[i].ChannelID = 0
		dst.Channels[i].ChannelName = ""
		dst.Channels[i].Detail = ""
	}
	return dst
}
