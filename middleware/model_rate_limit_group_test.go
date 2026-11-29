package middleware

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// RPM 限流的端到端行为，内存和 Redis 两种后端都要一致：
// 分组限额按「每个用户」计；别的分组、别的用户不受影响；用户单独设置优先于分组；
// 旧的窗口限流开关关着也照样生效；超限返回 429 + Retry-After + 说明上限的提示。
func TestModelRequestRPMLimit(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	previousDefault, previousEnabled := setting.ModelRequestRPMDefault, setting.ModelRequestRateLimitEnabled
	previousGroups := setting.ModelRequestRPMGroup2JSONString()
	t.Cleanup(func() {
		setting.ModelRequestRPMDefault, setting.ModelRequestRateLimitEnabled = previousDefault, previousEnabled
		require.NoError(t, setting.UpdateModelRequestRPMGroupByJSONString(previousGroups))
	})
	setting.ModelRequestRateLimitEnabled = false
	setting.ModelRequestRPMDefault = 0
	require.NoError(t, setting.UpdateModelRequestRPMGroupByJSONString(`{"Akiyo自有反重力-网关": 2}`))

	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			if backend == "redis" {
				useRateLimitMiniRedis(t)
			} else {
				previousRedisEnabled := common.RedisEnabled
				common.RedisEnabled = false
				t.Cleanup(func() { common.RedisEnabled = previousRedisEnabled })
			}
			base := 7300000 + int(modelRateLimitTestUsers.Add(10))
			one, unlimited := 1, 0
			router := gin.New()
			router.GET("/", func(c *gin.Context) {
				userID, _ := strconv.Atoi(c.Query("user"))
				c.Set("id", userID)
				common.SetContextKey(c, constant.ContextKeyTokenGroup, c.Query("group"))
				common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
				userSetting := dto.UserSetting{}
				switch c.Query("override") {
				case "one":
					userSetting.RPMLimit = &one
				case "unlimited":
					userSetting.RPMLimit = &unlimited
				}
				common.SetContextKey(c, constant.ContextKeyUserSetting, userSetting)
			}, ModelRequestRateLimit(), func(c *gin.Context) { c.Status(http.StatusOK) })
			request := func(user int, group, override string) *httptest.ResponseRecorder {
				return performRateLimitRequest(router, "/?user="+strconv.Itoa(user)+"&group="+group+"&override="+override, "127.0.0.1:1000")
			}
			const gateway = "Akiyo%E8%87%AA%E6%9C%89%E5%8F%8D%E9%87%8D%E5%8A%9B-%E7%BD%91%E5%85%B3"

			alice, bob, carol, dave := base+1, base+2, base+3, base+4
			assert.Equal(t, http.StatusOK, request(alice, gateway, "").Code)
			assert.Equal(t, http.StatusOK, request(alice, gateway, "").Code)
			limited := request(alice, gateway, "")
			assert.Equal(t, http.StatusTooManyRequests, limited.Code)
			assert.NotEmpty(t, limited.Header().Get("Retry-After"))
			assert.Contains(t, limited.Body.String(), i18n.Translate("", i18n.MsgRateLimitRPMReached, map[string]any{"Max": 2}))

			assert.Equal(t, http.StatusOK, request(alice, "other", "").Code, "groups without an RPM rule are not limited")
			assert.Equal(t, http.StatusOK, request(bob, gateway, "").Code, "the group limit is per user, not shared")

			for range 5 {
				assert.Equal(t, http.StatusOK, request(carol, gateway, "unlimited").Code, "a per-user 0 lifts the group limit")
			}
			assert.Equal(t, http.StatusOK, request(dave, "other", "one").Code)
			assert.Equal(t, http.StatusTooManyRequests, request(dave, "other", "one").Code, "a per-user limit applies in every group")
		})
	}
}

// 分组限流靠 GetGroupRateLimit(分组名) 查配置，伪分组名永远查不到 —— 那等于 auto 与
// 倍率区间令牌只受全局限流约束。本中间件跑在选路之前，真实分组还不存在，
// 只能回落到用户自己的分组；回落一旦丢掉，这类令牌就绕过了分组限流。
func TestRateLimitGroupFallsBackForPseudoGroups(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cases := []struct {
		name       string
		tokenGroup string
		userGroup  string
		want       string
	}{
		{"倍率区间令牌回落到用户分组", "ratio:0.1-0.3", "vip", "vip"},
		{"区间上下界相同也是伪分组", "ratio:0.18-0.18", "vip", "vip"},
		{"写法非法的区间同样不能当真实分组", "ratio:abc-0.3", "vip", "vip"},
		{"auto 令牌回落到用户分组", "auto", "vip", "vip"},
		{"没绑分组回落到用户分组", "", "vip", "vip"},
		{"绑了真实分组就用它", "premium", "vip", "premium"},
		{"分组名恰好以 ratio 开头但不是前缀写法", "ratiometer", "vip", "ratiometer"},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(ctx, constant.ContextKeyTokenGroup, testCase.tokenGroup)
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, testCase.userGroup)

			assert.Equal(t, testCase.want, rateLimitGroup(ctx))
		})
	}
}
