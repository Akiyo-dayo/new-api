package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupVisibilityAndRatioWithUserBillingOverride(t *testing.T) {
	withGroupSettings(t,
		`{"default":"Default group","Akiyo自营AIStudio-按量":"AIStudio PayG"}`,
		`{"default":1.0,"Akiyo自营AIStudio-按量":0.5,"hidden-group-a":0.4}`,
		`{"default":{"Akiyo自营AIStudio-按量":0.45}}`,
	)
	withAutoGroups(t, `["hidden-group-a","Akiyo自营AIStudio-按量","default"]`)

	userSetting := dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			ExtraUsableGroups: []string{"hidden-group-a", "custom-personal-group"},
			GroupRatios: map[string]float64{
				"Akiyo自营AIStudio-按量":    0.27,
				"custom-personal-group": 0.18,
			},
		},
	}

	// Normal default user cannot see hidden-group-a and gets 0.45 (from GroupGroupRatio) on Akiyo自营AIStudio-按量
	normalUsable := GetUserUsableGroupsWithSetting("default", dto.UserSetting{})
	assert.NotContains(t, normalUsable, "hidden-group-a")
	rNormal, ok := EffectiveUserGroupRatio("default", "Akiyo自营AIStudio-按量", dto.UserSetting{})
	require.True(t, ok)
	assert.Equal(t, 0.45, rNormal)

	// Overridden user sees hidden-group-a and custom-personal-group, and personal ratio 0.27 wins over GroupGroupRatio 0.45 and GroupRatio 0.5
	usable := GetUserUsableGroupsWithSetting("default", userSetting)
	assert.Equal(t, "hidden-group-a", usable["hidden-group-a"])
	assert.Equal(t, "custom-personal-group", usable["custom-personal-group"])
	assert.Equal(t, "AIStudio PayG", usable["Akiyo自营AIStudio-按量"])

	rPersonal, ok := EffectiveUserGroupRatio("default", "Akiyo自营AIStudio-按量", userSetting)
	require.True(t, ok)
	assert.Equal(t, 0.27, rPersonal)

	rCustom, ok := EffectiveUserGroupRatio("default", "custom-personal-group", userSetting)
	require.True(t, ok)
	assert.Equal(t, 0.18, rCustom)
	assert.True(t, GroupHasConfiguredRatioWithSetting("default", "custom-personal-group", userSetting))

	// Ratio range selection uses personal ratios and extra usable groups
	ratioRange, isRange, err := ratio_setting.ParseTokenGroupRatioRange("ratio:0.15-0.3")
	require.NoError(t, err)
	require.True(t, isRange)
	assert.Empty(t, GetUserGroupsInRatioRangeWithSetting("default", ratioRange, dto.UserSetting{}))
	inRange := GetUserGroupsInRatioRangeWithSetting("default", ratioRange, userSetting)
	assert.Equal(t, []UserGroupRatio{
		{Group: "custom-personal-group", Ratio: 0.18},
		{Group: "Akiyo自营AIStudio-按量", Ratio: 0.27},
	}, inRange)

	// Auto groups include hidden-group-a for the overridden user, not for normal default user
	assert.Equal(t, []string{"Akiyo自营AIStudio-按量", "default"}, GetUserAutoGroupWithSetting("default", dto.UserSetting{}))
	assert.Equal(t, []string{"hidden-group-a", "Akiyo自营AIStudio-按量", "default"}, GetUserAutoGroupWithSetting("default", userSetting))

	// GetRequestAutoGroups reads ContextKeyUserSetting automatically
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	common.SetContextKey(c, constant.ContextKeyUserSetting, userSetting)
	common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"hidden-group-a", "unauthorized-group", "Akiyo自营AIStudio-按量"})
	assert.Equal(t, []string{"hidden-group-a", "Akiyo自营AIStudio-按量"}, GetRequestAutoGroups(c, "default"))

	// Expired BillingOverride immediately reverts group visibility & group ratios to public rules
	expiredSetting := dto.UserSetting{BillingOverride: userSetting.BillingOverride.Clone()}
	expiredSetting.BillingOverride.ExpiresAt = 1000
	assert.NotContains(t, GetUserUsableGroupsWithSetting("default", expiredSetting), "hidden-group-a")
	rExpired, ok := EffectiveUserGroupRatio("default", "Akiyo自营AIStudio-按量", expiredSetting)
	require.True(t, ok)
	assert.Equal(t, 0.45, rExpired)
}

func TestRecalculateTaskQuotaByTokensHonorsUserBillingOverride(t *testing.T) {
	truncate(t)

	originalModelRatio := ratio_setting.ModelRatio2JSONString()
	originalGroupRatio := ratio_setting.GroupRatio2JSONString()
	originalGroupGroup := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(originalModelRatio))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatio))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(originalGroupGroup))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"task-ratio-model":2,"task-fixed-override":2}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"premium":2}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"default":{"premium":0.5}}`))

	const userID, tokenID, channelID = 88, 88, 88
	user := model.User{
		Id:       userID,
		Username: "override_task_user",
		Group:    "default",
		Quota:    100000,
		Status:   common.UserStatusEnabled,
	}
	user.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			GroupRatios: map[string]float64{
				"premium": 0.25,
			},
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"task-ratio-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.8,
				},
				"task-fixed-override": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.01,
				},
			},
		},
	})
	require.NoError(t, model.DB.Create(&user).Error)
	seedToken(t, tokenID, userID, "sk-recalc-personal-override", 100000)
	seedChannel(t, channelID)

	// 1) Personal group ratio (0.25) * personal multiplier (0.8) = 0.2; 1000 * modelRatio(2) * 0.2 = 400
	task := makeTask(userID, channelID, 4000, tokenID, BillingSourceWallet, 0)
	task.Group = "premium"
	task.Properties.OriginModelName = "task-ratio-model"
	task.PrivateData.BillingContext.OriginModelName = "task-ratio-model"
	require.True(t, RecalculateTaskQuotaByTokens(context.Background(), task, 1000))
	assert.Equal(t, 400, task.Quota)

	// 2) Model with fixed_price override is NOT overwritten by token-ratio recalculation
	fixedTask := makeTask(userID, channelID, 5000, tokenID, BillingSourceWallet, 0)
	fixedTask.Group = "premium"
	fixedTask.Properties.OriginModelName = "task-fixed-override"
	fixedTask.PrivateData.BillingContext.OriginModelName = "task-fixed-override"
	assert.False(t, RecalculateTaskQuotaByTokens(context.Background(), fixedTask, 1000))
	assert.Equal(t, 5000, fixedTask.Quota)
}

func TestFixedPriceOverrideSkipsBuiltInToolSurchargeAndRealtimeTieredSettles(t *testing.T) {
	require.Greater(t, operation_setting.GetToolPriceForModel("web_search", "gemini-4-neon@Akiyo-AIS"), 0.0)

	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	infoFixed := &relaycommon.RelayInfo{
		OriginModelName: "gemini-4-neon@Akiyo-AIS",
		ResponsesUsageInfo: &relaycommon.ResponsesUsageInfo{
			BuiltInTools: map[string]*relaycommon.BuildInToolInfo{
				"web_search": {ToolName: "web_search", CallCount: 2},
			},
		},
		UserSetting: dto.UserSetting{
			BillingOverride: &dto.UserBillingOverride{
				ModelOverrides: map[string]dto.UserModelBillingOverride{
					"gemini-4-neon@Akiyo-AIS": {Mode: dto.UserModelOverrideFixedPrice, Value: 0},
				},
			},
		},
	}
	summary := &textQuotaSummary{ModelName: "gemini-4-neon@Akiyo-AIS", GroupRatio: 1.0}
	surcharge := calculateTextToolCallSurcharge(c, infoFixed, summary)
	assert.True(t, surcharge.IsZero(), "fixed_price override must not incur extra built-in tool surcharges")

	// Realtime WSS TokenParams separates audio/cached sub-categories when referenced by tiered expression
	exprStr := `tier("rt", p * 2 + ai * 20 + c * 4 + ao * 40)`
	usedVars := billingexpr.UsedVars(exprStr)
	rtParams := buildRealtimeTieredTokenParams(&dto.RealtimeUsage{
		InputTokens:  1000,
		OutputTokens: 500,
		TotalTokens:  1500,
		InputTokenDetails: dto.InputTokenDetails{
			TextTokens:  200,
			AudioTokens: 800,
		},
		OutputTokenDetails: dto.OutputTokenDetails{
			TextTokens:  100,
			AudioTokens: 400,
		},
	}, usedVars)
	assert.Equal(t, 200.0, rtParams.P)
	assert.Equal(t, 800.0, rtParams.AI)
	assert.Equal(t, 100.0, rtParams.C)
	assert.Equal(t, 400.0, rtParams.AO)
}
