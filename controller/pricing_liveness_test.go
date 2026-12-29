package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type pricingProbeHTTPResponse struct {
	Success   bool                  `json:"success"`
	Message   string                `json:"message"`
	ErrorCode string                `json:"error_code"`
	Data      pricingModelProbeData `json:"data"`
}

func withPricingTestUsableGroups(t *testing.T, groups map[string]string) {
	t.Helper()
	prev := setting.GetUserUsableGroupsCopy()
	prevRatios := ratio_setting.GetGroupRatioCopy()
	seededRatios := ratio_setting.GetGroupRatioCopy()
	for g := range groups {
		if g == "" || g == "auto" || g == "all" {
			continue
		}
		if _, exists := seededRatios[g]; !exists {
			seededRatios[g] = 1.0
		}
	}
	setting.UpdateUserUsableGroupsByJSONString(common.GetJsonString(groups))
	_ = ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(seededRatios))
	t.Cleanup(func() {
		setting.UpdateUserUsableGroupsByJSONString(common.GetJsonString(prev))
		_ = ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(prevRatios))
	})
}

func withPricingTestNoopPreflightAndQuota(t *testing.T, remaining int) {
	t.Helper()
	origPreflight := pricingProbePreflightFn
	origQuota := pricingProbeGetUserQuotaFn
	pricingProbePreflightFn = func(caller pricingProbeCaller, group, modelName string, testableCount int) error {
		return nil
	}
	pricingProbeGetUserQuotaFn = func(userID int) (int, error) {
		return remaining, nil
	}
	t.Cleanup(func() {
		pricingProbePreflightFn = origPreflight
		pricingProbeGetUserQuotaFn = origQuota
	})
}

func invokeTestPricingModel(t *testing.T, body string, userID int, userGroup string, role int) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodPost, "/api/pricing/test", bytes.NewBufferString(body))
	c.Request.Header.Set("Content-Type", "application/json")
	if userID > 0 {
		c.Set("id", userID)
	}
	c.Set("role", role)
	common.SetContextKey(c, constant.ContextKeyUserGroup, userGroup)
	TestPricingModel(c)
	return rec
}

func TestPricingModelMultiChannelAggregationPrivacyAndNoCrossUserCache(t *testing.T) {
	resetPricingProbeState()
	t.Cleanup(resetPricingProbeState)
	withPricingTestUsableGroups(t, map[string]string{
		"default": "Default",
		"hot-mix": "Hot Mix",
	})
	withPricingTestNoopPreflightAndQuota(t, 4975)

	p10 := int64(10)
	p5 := int64(5)
	w10 := uint(10)
	w5 := uint(5)
	ch1 := &model.Channel{Id: 101, Name: "secret-upstream-1", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &p10, Weight: &w10}
	ch2 := &model.Channel{Id: 102, Name: "secret-upstream-2", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &p10, Weight: &w5}
	ch3 := &model.Channel{Id: 103, Name: "secret-upstream-3", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Priority: &p5, Weight: &w5}

	origLookup := pricingProbeChannelsLookupFn
	origProbe := pricingProbeChannelFn
	t.Cleanup(func() {
		pricingProbeChannelsLookupFn = origLookup
		pricingProbeChannelFn = origProbe
	})

	var totalChannelCalls atomic.Int32
	pricingProbeChannelsLookupFn = func(group, modelName string) ([]*model.Channel, error) {
		assert.Equal(t, "hot-mix", group)
		assert.Equal(t, "gpt-6.3-astra", modelName)
		return []*model.Channel{ch1, ch2, ch3}, nil
	}
	pricingProbeChannelFn = func(ctx context.Context, channel *model.Channel, opts channelTestOptions) testResult {
		totalChannelCalls.Add(1)
		assert.Equal(t, "hot-mix", opts.GroupOverride)
		assert.True(t, opts.BillCaller)
		assert.False(t, opts.SkipConsumeLog)
		assert.Equal(t, pricingProbeTokenName, opts.TokenName)
		assert.Equal(t, "gpt-6.3-astra", opts.TestModel)
		switch channel.Id {
		case 101:
			time.Sleep(15 * time.Millisecond)
			return testResult{chargedQuota: 25}
		case 102:
			return testResult{localErr: errors.New("HTTP 429 rate limit exceeded on https://secret.example/v1 key=sk-secret")}
		case 103:
			return testResult{localErr: errors.New("context deadline exceeded: timeout reaching upstream")}
		default:
			t.Fatalf("unexpected channel probed: %d", channel.Id)
			return testResult{}
		}
	}

	// Regular user sees degraded status, exact charged quota, sanitized reasons, never channel IDs/names/raw details.
	userRec := invokeTestPricingModel(t, `{"model":"gpt-6.3-astra","group":"hot-mix"}`, 42, "default", common.RoleCommonUser)
	require.Equal(t, http.StatusOK, userRec.Code)
	var userResp pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(userRec.Body.Bytes(), &userResp))
	require.True(t, userResp.Success)
	assert.Equal(t, pricingProbeStatusDegraded, userResp.Data.Status)
	assert.Equal(t, 3, userResp.Data.TotalChannels)
	assert.Equal(t, 3, userResp.Data.TestedChannels)
	assert.Equal(t, 1, userResp.Data.HealthyChannels)
	assert.Equal(t, 2, userResp.Data.UnhealthyChannels)
	assert.Equal(t, 25, userResp.Data.TotalQuota)
	require.NotNil(t, userResp.Data.RemainingQuota)
	assert.Equal(t, 4975, *userResp.Data.RemainingQuota)
	require.Len(t, userResp.Data.Channels, 3)

	assert.Equal(t, pricingChannelStatusHealthy, userResp.Data.Channels[0].Status)
	assert.Equal(t, 25, userResp.Data.Channels[0].Quota)
	assert.Zero(t, userResp.Data.Channels[0].ChannelID)
	assert.Empty(t, userResp.Data.Channels[0].ChannelName)

	assert.Equal(t, pricingChannelStatusUnhealthy, userResp.Data.Channels[1].Status)
	assert.Zero(t, userResp.Data.Channels[1].Quota)
	assert.Equal(t, "Upstream capacity temporarily unavailable", userResp.Data.Channels[1].Reason)
	assert.Zero(t, userResp.Data.Channels[1].ChannelID)
	assert.Empty(t, userResp.Data.Channels[1].ChannelName)
	assert.Empty(t, userResp.Data.Channels[1].Detail)
	assert.NotContains(t, userRec.Body.String(), "secret-upstream")
	assert.NotContains(t, userRec.Body.String(), "sk-secret")

	assert.Equal(t, pricingChannelStatusUnhealthy, userResp.Data.Channels[2].Status)
	assert.Equal(t, "Upstream request timed out", userResp.Data.Channels[2].Reason)
	assert.Equal(t, int32(3), totalChannelCalls.Load())

	// Admin calling next must execute a fresh probe billed to the admin (no cross-user cache),
	// and receives diagnostic channel names/details.
	adminRec := invokeTestPricingModel(t, `{"model":"gpt-6.3-astra","group":"hot-mix"}`, 1, "default", common.RoleAdminUser)
	require.Equal(t, http.StatusOK, adminRec.Code)
	var adminResp pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(adminRec.Body.Bytes(), &adminResp))
	require.True(t, adminResp.Success)
	assert.Equal(t, int32(6), totalChannelCalls.Load(), "each caller must run a fresh billed probe")
	require.Len(t, adminResp.Data.Channels, 3)
	assert.Equal(t, 101, adminResp.Data.Channels[0].ChannelID)
	assert.Equal(t, "secret-upstream-1", adminResp.Data.Channels[0].ChannelName)
	assert.Equal(t, 102, adminResp.Data.Channels[1].ChannelID)
	assert.Contains(t, adminResp.Data.Channels[1].Detail, "429")
	assert.NotContains(t, adminRec.Body.String(), "sk-secret", "even admin detail must scrub sk- keys")
	assert.NotContains(t, adminRec.Body.String(), "secret.example", "even admin detail must scrub upstream URLs")
}

func TestRedactAdminProbeDetailMasksKeysAndUpstreamDomains(t *testing.T) {
	baseURL := "https://cheap-upstream.qianye.host/v1"
	ch := &model.Channel{
		Id:      99,
		Name:    "test-ch",
		Key:     "custom-secret-token-9988\nsk-live-abcdef123456",
		BaseURL: &baseURL,
	}
	raw := `bad response status code 401, message: Invalid API key provided: sk-hidden-test and custom-secret-token-9988 (Bearer eyJhbGciOiJIUzI1NiJ9), visit https://cheap-upstream.qianye.host/topup or promo.vendor-site.com/buy (AIzaSyDUMMYKEY123456789)`

	redacted := redactAdminProbeDetail(raw, ch, nil)

	assert.NotContains(t, redacted, "sk-hidden-test")
	assert.NotContains(t, redacted, "custom-secret-token-9988")
	assert.NotContains(t, redacted, "eyJhbGciOiJIUzI1NiJ9")
	assert.NotContains(t, redacted, "AIzaSyDUMMYKEY123456789")
	assert.NotContains(t, redacted, "cheap-upstream")
	assert.NotContains(t, redacted, "qianye.host")
	assert.NotContains(t, redacted, "vendor-site.com")
	assert.Contains(t, redacted, "401")
	assert.Contains(t, redacted, "sk-***")
	assert.Contains(t, redacted, "[REDACTED_KEY]")
	assert.Contains(t, redacted, "[REDACTED_URL]")
}

func TestPricingModelSameUserDoubleClickCoalescesWhileDistinctUsersProbeIndependently(t *testing.T) {
	resetPricingProbeState()
	t.Cleanup(resetPricingProbeState)
	withPricingTestUsableGroups(t, map[string]string{"default": "Default"})
	withPricingTestNoopPreflightAndQuota(t, 9900)

	origLookup := pricingProbeChannelsLookupFn
	origProbe := pricingProbeChannelFn
	t.Cleanup(func() {
		pricingProbeChannelsLookupFn = origLookup
		pricingProbeChannelFn = origProbe
	})

	ch1 := &model.Channel{Id: 201, Name: "fast-ch", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled}
	pricingProbeChannelsLookupFn = func(group, modelName string) ([]*model.Channel, error) {
		return []*model.Channel{ch1}, nil
	}

	var callsByUser sync.Map
	started := make(chan struct{}, 4)
	release := make(chan struct{})
	pricingProbeChannelFn = func(ctx context.Context, channel *model.Channel, opts channelTestOptions) testResult {
		val, _ := callsByUser.LoadOrStore(opts.TestUserID, &atomic.Int32{})
		val.(*atomic.Int32).Add(1)
		started <- struct{}{}
		<-release
		return testResult{chargedQuota: 10}
	}

	var wg sync.WaitGroup
	// User 10 fires 3 concurrent clicks (should coalesce into 1 billed probe).
	// User 20 fires 1 concurrent click (must run independently and bill user 20).
	userIDs := []int{10, 10, 10, 20}
	for _, uid := range userIDs {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			rec := invokeTestPricingModel(t, `{"model":"claude-opus","group":"default"}`, id, "default", common.RoleCommonUser)
			require.Equal(t, http.StatusOK, rec.Code)
		}(uid)
	}

	// Expect exactly 2 probes started (1 for user 10, 1 for user 20).
	<-started
	<-started
	time.Sleep(30 * time.Millisecond)
	close(release)
	wg.Wait()

	u10, ok := callsByUser.Load(10)
	require.True(t, ok)
	assert.Equal(t, int32(1), u10.(*atomic.Int32).Load(), "same user double-click should not double-charge")
	u20, ok := callsByUser.Load(20)
	require.True(t, ok)
	assert.Equal(t, int32(1), u20.(*atomic.Int32).Load(), "distinct user must run and pay for own probe")
}

func TestPricingModelValidationAuthzUnsupportedAndTruncation(t *testing.T) {
	resetPricingProbeState()
	t.Cleanup(resetPricingProbeState)
	withPricingTestUsableGroups(t, map[string]string{
		"default": "Default",
		"public":  "Public",
	})
	withPricingTestNoopPreflightAndQuota(t, 5000)

	t.Run("rejects unauthenticated caller", func(t *testing.T) {
		rec := invokeTestPricingModel(t, `{"model":"gpt-4o","group":"default"}`, 0, "default", 0)
		assert.Equal(t, http.StatusUnauthorized, rec.Code)
	})

	t.Run("rejects empty parameters", func(t *testing.T) {
		rec := invokeTestPricingModel(t, `{"model":"","group":"default"}`, 1, "default", common.RoleCommonUser)
		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("rejects meta group all and auto", func(t *testing.T) {
		recAll := invokeTestPricingModel(t, `{"model":"gpt-4o","group":"all"}`, 1, "default", common.RoleCommonUser)
		assert.Equal(t, http.StatusBadRequest, recAll.Code)
		recAuto := invokeTestPricingModel(t, `{"model":"gpt-4o","group":"auto"}`, 1, "default", common.RoleCommonUser)
		assert.Equal(t, http.StatusBadRequest, recAuto.Code)
	})

	t.Run("rejects unauthorized group", func(t *testing.T) {
		rec := invokeTestPricingModel(t, `{"model":"gpt-4o","group":"vip-secret"}`, 1, "default", common.RoleCommonUser)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("rejects usable group without configured ratio", func(t *testing.T) {
		prevRatios := ratio_setting.GetGroupRatioCopy()
		withoutPublic := ratio_setting.GetGroupRatioCopy()
		delete(withoutPublic, "public")
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(withoutPublic)))
		t.Cleanup(func() {
			_ = ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(prevRatios))
		})
		rec := invokeTestPricingModel(t, `{"model":"gpt-4o","group":"public"}`, 1, "default", common.RoleCommonUser)
		assert.Equal(t, http.StatusForbidden, rec.Code)
	})

	t.Run("returns unsupported when all channels are unsupported types without charging", func(t *testing.T) {
		resetPricingProbeState()
		origLookup := pricingProbeChannelsLookupFn
		origProbe := pricingProbeChannelFn
		t.Cleanup(func() {
			pricingProbeChannelsLookupFn = origLookup
			pricingProbeChannelFn = origProbe
		})
		pricingProbeChannelsLookupFn = func(group, modelName string) ([]*model.Channel, error) {
			return []*model.Channel{
				{Id: 301, Name: "mj-1", Type: constant.ChannelTypeMidjourney, Status: common.ChannelStatusEnabled},
				{Id: 302, Name: "sora-1", Type: constant.ChannelTypeSora, Status: common.ChannelStatusEnabled},
			}, nil
		}
		pricingProbeChannelFn = func(ctx context.Context, channel *model.Channel, opts channelTestOptions) testResult {
			t.Fatal("unsupported channels must not invoke probe runner")
			return testResult{}
		}
		rec := invokeTestPricingModel(t, `{"model":"sora-2","group":"public"}`, 1, "default", common.RoleCommonUser)
		require.Equal(t, http.StatusOK, rec.Code)
		var resp pricingProbeHTTPResponse
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, pricingProbeStatusUnsupported, resp.Data.Status)
		assert.Equal(t, 2, resp.Data.UnsupportedChannels)
		assert.Zero(t, resp.Data.TotalQuota)
	})

	t.Run("truncates when a group has more than pricingProbeMaxChannels", func(t *testing.T) {
		resetPricingProbeState()
		origLookup := pricingProbeChannelsLookupFn
		origProbe := pricingProbeChannelFn
		t.Cleanup(func() {
			pricingProbeChannelsLookupFn = origLookup
			pricingProbeChannelFn = origProbe
		})
		channels := make([]*model.Channel, 12)
		for i := range channels {
			channels[i] = &model.Channel{
				Id:     400 + i,
				Name:   fmt.Sprintf("ch-%d", i+1),
				Type:   constant.ChannelTypeOpenAI,
				Status: common.ChannelStatusEnabled,
			}
		}
		pricingProbeChannelsLookupFn = func(group, modelName string) ([]*model.Channel, error) {
			return channels, nil
		}
		var count atomic.Int32
		pricingProbeChannelFn = func(ctx context.Context, channel *model.Channel, opts channelTestOptions) testResult {
			count.Add(1)
			return testResult{chargedQuota: 5}
		}
		rec := invokeTestPricingModel(t, `{"model":"gpt-many","group":"public"}`, 1, "default", common.RoleCommonUser)
		require.Equal(t, http.StatusOK, rec.Code)
		var resp pricingProbeHTTPResponse
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		assert.True(t, resp.Data.Truncated)
		assert.Equal(t, 12, resp.Data.TotalChannels)
		assert.Equal(t, pricingProbeMaxChannels, resp.Data.TestedChannels)
		assert.Equal(t, pricingProbeMaxChannels, resp.Data.HealthyChannels)
		assert.Equal(t, 5*pricingProbeMaxChannels, resp.Data.TotalQuota)
		assert.Equal(t, int32(pricingProbeMaxChannels), count.Load())
	})
}

func TestPricingModelEndToEndCallerBillingConsumeLogsAndRefunds(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.Option{}, &model.QuotaData{}))
	resetPricingProbeState()
	t.Cleanup(resetPricingProbeState)

	withPricingTestUsableGroups(t, map[string]string{
		"default":    "Default",
		"group-a":    "Group A",
		"group-b":    "Group B",
		"free-group": "Free Group",
	})

	prevGroupRatio := ratio_setting.GetGroupRatioCopy()
	prevModelRatio := ratio_setting.GetModelRatioCopy()
	prevCompletionRatio := ratio_setting.GetCompletionRatioCopy()
	prevGroupGroupRatioJSON := ratio_setting.GroupGroupRatio2JSONString()
	prevLogConsume := common.LogConsumeEnabled
	prevBatchUpdate := common.BatchUpdateEnabled

	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"group-a":0.5,"group-b":1,"free-group":0}`))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gpt-test-live":2}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"gpt-test-live":3}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"vip":{"group-a":0.2}}`))
	common.LogConsumeEnabled = true
	common.BatchUpdateEnabled = false

	t.Cleanup(func() {
		_ = ratio_setting.UpdateGroupRatioByJSONString(common.GetJsonString(prevGroupRatio))
		_ = ratio_setting.UpdateModelRatioByJSONString(common.GetJsonString(prevModelRatio))
		_ = ratio_setting.UpdateCompletionRatioByJSONString(common.GetJsonString(prevCompletionRatio))
		_ = ratio_setting.UpdateGroupGroupRatioByJSONString(prevGroupGroupRatioJSON)
		common.LogConsumeEnabled = prevLogConsume
		common.BatchUpdateEnabled = prevBatchUpdate
	})

	userA := &model.User{
		Username: "alice",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    10000,
		AffCode:  "alice",
	}
	userB := &model.User{
		Username: "bob-vip",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "vip",
		Quota:    10000,
		AffCode:  "bob-vip",
	}
	poorUser := &model.User{
		Username: "poor-user",
		Role:     common.RoleCommonUser,
		Status:   common.UserStatusEnabled,
		Group:    "default",
		Quota:    0,
		AffCode:  "poor-user",
	}
	for _, u := range []*model.User{userA, userB, poorUser} {
		require.NoError(t, db.Create(u).Error)
	}

	var healthyHits atomic.Int32
	healthyServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		healthyHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		// prompt=10, completion=5, completion_ratio=3 => weighted=25 tokens
		// model_ratio=2, group-a=0.5 => 25 * 2 * 0.5 = 25 quota per healthy channel
		// vip->group-a=0.2 => 25 * 2 * 0.2 = 10 quota per healthy channel
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"gpt-test-live","choices":[{"index":0,"message":{"role":"assistant","content":"hi"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`))
	}))
	defer healthyServer.Close()

	limitedServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":{"message":"Rate limit reached on upstream","type":"rate_limit_error"}}`))
	}))
	defer limitedServer.Close()

	var groupBHits atomic.Int32
	otherGroupServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		groupBHits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer otherGroupServer.Close()

	p10, p8, p5 := int64(10), int64(8), int64(5)
	hURL := healthyServer.URL
	lURL := limitedServer.URL
	oURL := otherGroupServer.URL

	ch1 := &model.Channel{Name: "ga-healthy-1", Type: constant.ChannelTypeOpenAI, Key: "sk-1", BaseURL: &hURL, Models: "gpt-test-live", Group: "group-a", Status: common.ChannelStatusEnabled, Priority: &p10}
	ch2 := &model.Channel{Name: "ga-healthy-2", Type: constant.ChannelTypeOpenAI, Key: "sk-2", BaseURL: &hURL, Models: "gpt-test-live", Group: "group-a", Status: common.ChannelStatusEnabled, Priority: &p8}
	ch3 := &model.Channel{Name: "ga-limited-3", Type: constant.ChannelTypeOpenAI, Key: "sk-3", BaseURL: &lURL, Models: "gpt-test-live", Group: "group-a", Status: common.ChannelStatusEnabled, Priority: &p5}
	chFree := &model.Channel{Name: "free-healthy", Type: constant.ChannelTypeOpenAI, Key: "sk-f", BaseURL: &hURL, Models: "gpt-test-live", Group: "free-group", Status: common.ChannelStatusEnabled, Priority: &p10}
	chOther := &model.Channel{Name: "gb-only", Type: constant.ChannelTypeOpenAI, Key: "sk-b", BaseURL: &oURL, Models: "gpt-test-live", Group: "group-b", Status: common.ChannelStatusEnabled}

	for _, ch := range []*model.Channel{ch1, ch2, ch3, chFree, chOther} {
		require.NoError(t, db.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(nil))
	}

	prevMem := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = prevMem })
	model.InitChannelCache()

	// 1. User A (alice, default group, group-a ratio 0.5) probes group-a (2 healthy + 1 failed)
	recA := invokeTestPricingModel(t, `{"model":"gpt-test-live","group":"group-a"}`, userA.Id, "default", common.RoleCommonUser)
	require.Equal(t, http.StatusOK, recA.Code)
	var respA pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(recA.Body.Bytes(), &respA))
	require.True(t, respA.Success)
	assert.Equal(t, pricingProbeStatusDegraded, respA.Data.Status)
	assert.Equal(t, 2, respA.Data.HealthyChannels)
	assert.Equal(t, 1, respA.Data.UnhealthyChannels)
	assert.Equal(t, 50, respA.Data.TotalQuota, "2 healthy channels * 25 quota; failed channel refunded (0)")
	require.NotNil(t, respA.Data.RemainingQuota)
	assert.Equal(t, 9950, *respA.Data.RemainingQuota)
	assert.Equal(t, int32(0), groupBHits.Load())

	// Check DB wallets & counters: alice deducted 50, bob untouched
	var dbAlice, dbBob model.User
	require.NoError(t, db.First(&dbAlice, userA.Id).Error)
	require.NoError(t, db.First(&dbBob, userB.Id).Error)
	assert.Equal(t, 9950, dbAlice.Quota)
	assert.Equal(t, 50, dbAlice.UsedQuota)
	assert.Equal(t, 2, dbAlice.RequestCount)
	assert.Equal(t, 10000, dbBob.Quota)
	assert.Equal(t, 0, dbBob.UsedQuota)

	// Check channel used_quota
	var dbCh1, dbCh2, dbCh3 model.Channel
	require.NoError(t, db.First(&dbCh1, ch1.Id).Error)
	require.NoError(t, db.First(&dbCh2, ch2.Id).Error)
	require.NoError(t, db.First(&dbCh3, ch3.Id).Error)
	assert.Equal(t, int64(25), dbCh1.UsedQuota)
	assert.Equal(t, int64(25), dbCh2.UsedQuota)
	assert.Equal(t, int64(0), dbCh3.UsedQuota)

	// Check consume logs recorded for alice ONLY for the 2 succeeded channels
	var aliceLogs []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", userA.Id, model.LogTypeConsume).Find(&aliceLogs).Error)
	require.Len(t, aliceLogs, 2)
	for _, entry := range aliceLogs {
		assert.Equal(t, "alice", entry.Username)
		assert.Equal(t, pricingProbeTokenName, entry.TokenName)
		assert.Equal(t, "group-a", entry.Group)
		assert.Equal(t, "gpt-test-live", entry.ModelName)
		assert.Equal(t, 25, entry.Quota)
		assert.Equal(t, 10, entry.PromptTokens)
		assert.Equal(t, 5, entry.CompletionTokens)
		assert.NotEqual(t, ch3.Id, entry.ChannelId)
	}

	// 2. User B (bob-vip, special group-group ratio 0.2) probes group-a immediately -> billed to bob at 0.2x = 10/channel = 20 total
	recB := invokeTestPricingModel(t, `{"model":"gpt-test-live","group":"group-a"}`, userB.Id, "vip", common.RoleCommonUser)
	require.Equal(t, http.StatusOK, recB.Code)
	var respB pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(recB.Body.Bytes(), &respB))
	require.True(t, respB.Success)
	assert.Equal(t, 20, respB.Data.TotalQuota, "vip 0.2x ratio: 2 healthy channels * 10 quota")
	require.NotNil(t, respB.Data.RemainingQuota)
	assert.Equal(t, 9980, *respB.Data.RemainingQuota)

	require.NoError(t, db.First(&dbAlice, userA.Id).Error)
	require.NoError(t, db.First(&dbBob, userB.Id).Error)
	assert.Equal(t, 9950, dbAlice.Quota, "alice must not be billed when bob tests")
	assert.Equal(t, 9980, dbBob.Quota)
	assert.Equal(t, 20, dbBob.UsedQuota)

	var bobLogs []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", userB.Id, model.LogTypeConsume).Find(&bobLogs).Error)
	require.Len(t, bobLogs, 2)
	for _, entry := range bobLogs {
		assert.Equal(t, "bob-vip", entry.Username)
		assert.Equal(t, 10, entry.Quota)
		assert.Equal(t, pricingProbeTokenName, entry.TokenName)
	}

	// 3. Poor user (quota = 0) trying paid group-a -> rejected upfront with 403 insufficient_user_quota, 0 upstream calls
	hitsBeforePoor := healthyHits.Load()
	recPoor := invokeTestPricingModel(t, `{"model":"gpt-test-live","group":"group-a"}`, poorUser.Id, "default", common.RoleCommonUser)
	require.Equal(t, http.StatusForbidden, recPoor.Code)
	var respPoor pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(recPoor.Body.Bytes(), &respPoor))
	assert.False(t, respPoor.Success)
	assert.Equal(t, "insufficient_user_quota", respPoor.ErrorCode)
	assert.Equal(t, hitsBeforePoor, healthyHits.Load(), "insufficient balance must block before hitting upstream")

	var poorLogsCount int64
	require.NoError(t, db.Model(&model.Log{}).Where("user_id = ?", poorUser.Id).Count(&poorLogsCount).Error)
	assert.Zero(t, poorLogsCount)

	// 4. Poor user (quota = 0) testing free-group (ratio = 0) -> succeeds, charges 0, records 0-quota consume log
	recFree := invokeTestPricingModel(t, `{"model":"gpt-test-live","group":"free-group"}`, poorUser.Id, "default", common.RoleCommonUser)
	require.Equal(t, http.StatusOK, recFree.Code)
	var respFree pricingProbeHTTPResponse
	require.NoError(t, common.Unmarshal(recFree.Body.Bytes(), &respFree))
	require.True(t, respFree.Success)
	assert.Equal(t, pricingProbeStatusHealthy, respFree.Data.Status)
	assert.Equal(t, 0, respFree.Data.TotalQuota)

	var poorFreeLogs []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", poorUser.Id, model.LogTypeConsume).Find(&poorFreeLogs).Error)
	require.Len(t, poorFreeLogs, 1)
	assert.Equal(t, 0, poorFreeLogs[0].Quota)
	assert.Equal(t, "free-group", poorFreeLogs[0].Group)
	assert.Equal(t, pricingProbeTokenName, poorFreeLogs[0].TokenName)
}
