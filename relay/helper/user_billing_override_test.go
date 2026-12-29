package helper

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func saveAndRestoreBillingAndRatioConfig(t *testing.T) {
	t.Helper()
	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	origGroupRatio := ratio_setting.GroupRatio2JSONString()
	origGroupGroupRatio := ratio_setting.GroupGroupRatio2JSONString()
	origModelPrice := ratio_setting.ModelPrice2JSONString()
	origModelRatio := ratio_setting.ModelRatio2JSONString()
	origCompletionRatio := ratio_setting.CompletionRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(origGroupRatio))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(origGroupGroupRatio))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(origModelPrice))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(origModelRatio))
		require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(origCompletionRatio))
	})
}

func newBillingTestGinContext() *gin.Context {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Body = nil
	req.ContentLength = 0
	req.Header.Set("Content-Type", "application/json")
	ctx.Request = req
	return ctx
}

func TestNeroUserBillingOverrideScenarioAndGlobalPriceFollow(t *testing.T) {
	saveAndRestoreBillingAndRatioConfig(t)

	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1.0,"Akiyo自营AIStudio-按量":0.5,"backup":2.0}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{
			"gemini-4-neon@Akiyo-AIS":"tiered_expr",
			"gemini-helium@Akiyo-AIS":"tiered_expr",
			"gemini-nano-banana-3@Akiyo-AIS":"tiered_expr"
		}`,
		"billing_setting.billing_expr": `{
			"gemini-4-neon@Akiyo-AIS":"tier(\"default\", p * 4 + c * 20)",
			"gemini-helium@Akiyo-AIS":"tier(\"default\", p * 1 + c * 5)",
			"gemini-nano-banana-3@Akiyo-AIS":"tier(\"default\", fixed(0.01))"
		}`,
	}))

	neroSetting := dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			GroupRatios: map[string]float64{
				"Akiyo自营AIStudio-按量": 0.27,
			},
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"gemini-4-neon@Akiyo-AIS": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.025,
				},
				"gemini-helium@Akiyo-AIS": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.008,
				},
			},
		},
	}

	// 1) gemini-4-neon@Akiyo-AIS -> fixed_price 0.025 => 12,500 quota regardless of UsingGroup ratio (0.27) or failover (2.0)
	{
		ctx := newBillingTestGinContext()
		info := &relaycommon.RelayInfo{
			OriginModelName: "gemini-4-neon@Akiyo-AIS",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     neroSetting,
		}
		priceData, err := ModelPriceHelper(ctx, info, 50000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 1.0, priceData.GroupRatioInfo.GroupRatio)
		assert.Equal(t, 1.0, priceData.GroupRatioInfo.GroupSpecialRatio)
		assert.True(t, priceData.GroupRatioInfo.HasSpecialRatio)
		assert.Equal(t, 12500, priceData.QuotaToPreConsume)
		require.NotNil(t, info.TieredBillingSnapshot)

		// Failover retry to backup (global ratio 2.0) still preserves fixed_price 1.0 -> 12,500 quota
		ctx.Set("auto_group", "backup")
		info.PriceData.GroupRatioInfo = HandleGroupRatio(ctx, info)
		assert.Equal(t, 1.0, info.PriceData.GroupRatioInfo.GroupRatio)
		assert.Equal(t, 1.0, info.TieredBillingSnapshot.GroupRatio)

		settled, err := billingexpr.ComputeTieredQuota(info.TieredBillingSnapshot, billingexpr.TokenParams{P: 50000, C: 10000})
		require.NoError(t, err)
		assert.Equal(t, 12500, settled.ActualQuotaAfterGroup)
	}

	// 2) gemini-helium@Akiyo-AIS -> fixed_price 0.008 => 4,000 quota
	{
		ctx := newBillingTestGinContext()
		info := &relaycommon.RelayInfo{
			OriginModelName: "gemini-helium@Akiyo-AIS",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     neroSetting,
		}
		priceData, err := ModelPriceHelper(ctx, info, 12000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 4000, priceData.QuotaToPreConsume)
		settled, err := billingexpr.ComputeTieredQuota(info.TieredBillingSnapshot, billingexpr.TokenParams{P: 12000, C: 4000})
		require.NoError(t, err)
		assert.Equal(t, 4000, settled.ActualQuotaAfterGroup)
	}

	// 3) Unoverridden gemini-nano-banana-3@Akiyo-AIS uses Nero's 0.27 group ratio & automatically follows global price increase fixed(0.01) -> fixed(0.02)
	{
		ctx := newBillingTestGinContext()
		info := &relaycommon.RelayInfo{
			OriginModelName: "gemini-nano-banana-3@Akiyo-AIS",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     neroSetting,
		}
		priceData, err := ModelPriceHelper(ctx, info, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 0.27, priceData.GroupRatioInfo.GroupRatio)
		// 0.01 * 500,000 * 0.27 = 1,350
		assert.Equal(t, 1350, priceData.QuotaToPreConsume)

		// Global price rises from fixed(0.01) to fixed(0.02)
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"billing_setting.billing_mode": `{"gemini-nano-banana-3@Akiyo-AIS":"tiered_expr"}`,
			"billing_setting.billing_expr": `{"gemini-nano-banana-3@Akiyo-AIS":"tier(\"default\", fixed(0.02))"}`,
		}))

		infoAfter := &relaycommon.RelayInfo{
			OriginModelName: "gemini-nano-banana-3@Akiyo-AIS",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     neroSetting,
		}
		priceAfter, err := ModelPriceHelper(newBillingTestGinContext(), infoAfter, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		// 0.02 * 500,000 * 0.27 = 2,700
		assert.Equal(t, 2700, priceAfter.QuotaToPreConsume)

		// Normal default user without override pays global group ratio 0.5 -> 0.02 * 500,000 * 0.5 = 5,000
		normalInfo := &relaycommon.RelayInfo{
			OriginModelName: "gemini-nano-banana-3@Akiyo-AIS",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
		}
		normalPrice, err := ModelPriceHelper(newBillingTestGinContext(), normalInfo, 100, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 5000, normalPrice.QuotaToPreConsume)
	}
}

func TestUserBillingOverrideMultiplierExprRealtimeAndFailover(t *testing.T) {
	saveAndRestoreBillingAndRatioConfig(t)

	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"Akiyo自营AIStudio-按量":0.5,"backup":1.0}`))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"gemini-3.6-flash":2.0}`))
	require.NoError(t, ratio_setting.UpdateCompletionRatioByJSONString(`{"gemini-3.6-flash":3.0}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"per-call-img":0.1}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{"tiered-mult":"tiered_expr"}`,
		"billing_setting.billing_expr": `{"tiered-mult":"tier(\"default\", p * 10)"}`,
	}))

	userSetting := dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			GroupRatios: map[string]float64{
				"Akiyo自营AIStudio-按量": 0.27,
			},
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"gemini-3.6-flash": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.85,
				},
				"tiered-mult": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.8,
				},
				"per-call-img": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.5,
				},
				"unconfigured-fixed": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.04,
				},
				"custom-expr-with-group": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", p * 2 + c * 10)`,
					IgnoreGroupRatio: false,
				},
				"custom-expr-ignore-group": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", p * 2 + c * 10)`,
					IgnoreGroupRatio: true,
				},
				"percall-expr-with-group": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", fixed(0.05))`,
					IgnoreGroupRatio: false,
				},
				"percall-expr-ignore-group": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", fixed((param("seconds") ?? 5) * 0.01))`,
					IgnoreGroupRatio: true,
				},
			},
		},
	}

	// 1) Multiplier compounds personal group ratio (0.27 * 0.85 = 0.2295) on ModelRatio model
	{
		info := &relaycommon.RelayInfo{
			OriginModelName: "gemini-3.6-flash",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		priceData, err := ModelPriceHelper(newBillingTestGinContext(), info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.InDelta(t, 0.27*0.85, priceData.GroupRatioInfo.GroupRatio, 1e-9)
		assert.InDelta(t, 0.27*0.85, priceData.GroupRatioInfo.GroupSpecialRatio, 1e-9)
		assert.True(t, priceData.GroupRatioInfo.HasSpecialRatio)
	}

	// 2) Multiplier on tiered_expr + cross-group failover updates snapshot GroupRatio (0.27*0.8 -> 1.0*0.8)
	{
		ctx := newBillingTestGinContext()
		info := &relaycommon.RelayInfo{
			OriginModelName: "tiered-mult",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		_, err := ModelPriceHelper(ctx, info, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		require.NotNil(t, info.TieredBillingSnapshot)
		assert.InDelta(t, 0.27*0.8, info.TieredBillingSnapshot.GroupRatio, 1e-9)

		ctx.Set("auto_group", "backup")
		info.PriceData.GroupRatioInfo = HandleGroupRatio(ctx, info)
		assert.InDelta(t, 1.0*0.8, info.TieredBillingSnapshot.GroupRatio, 1e-9)

		settled, err := billingexpr.ComputeTieredQuota(info.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000})
		require.NoError(t, err)
		// 1000 * 10 / 1e6 * 500,000 * 0.8 = 4,000
		assert.Equal(t, 4000, settled.ActualQuotaAfterGroup)
	}

	// 3) Custom expr (ignore_group_ratio: false vs true) & unconfigured global model billing
	{
		assert.False(t, HasModelBillingConfig("unconfigured-fixed"))
		assert.True(t, HasModelBillingConfigWithSetting("unconfigured-fixed", userSetting))
		assert.False(t, HasModelBillingConfig("custom-expr-with-group"))
		assert.True(t, HasModelBillingConfigWithSetting("custom-expr-with-group", userSetting))

		ctx := newBillingTestGinContext()
		infoWithGroup := &relaycommon.RelayInfo{
			OriginModelName: "custom-expr-with-group",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		_, err := ModelPriceHelper(ctx, infoWithGroup, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		settledWithGroup, err := billingexpr.ComputeTieredQuota(infoWithGroup.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000, C: 1000})
		require.NoError(t, err)
		// (1000*2 + 1000*10) / 1e6 * 500,000 * 0.27 = 6,000 * 0.27 = 1,620
		assert.Equal(t, 1620, settledWithGroup.ActualQuotaAfterGroup)

		// Failover to backup (1.0)
		ctx.Set("auto_group", "backup")
		infoWithGroup.PriceData.GroupRatioInfo = HandleGroupRatio(ctx, infoWithGroup)
		settledFailover, err := billingexpr.ComputeTieredQuota(infoWithGroup.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000, C: 1000})
		require.NoError(t, err)
		assert.Equal(t, 6000, settledFailover.ActualQuotaAfterGroup)

		// ignore_group_ratio: true ignores 0.27 and bills full 6,000
		infoIgnoreGroup := &relaycommon.RelayInfo{
			OriginModelName: "custom-expr-ignore-group",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		_, err = ModelPriceHelper(newBillingTestGinContext(), infoIgnoreGroup, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		settledIgnoreGroup, err := billingexpr.ComputeTieredQuota(infoIgnoreGroup.TieredBillingSnapshot, billingexpr.TokenParams{P: 1000, C: 1000})
		require.NoError(t, err)
		assert.Equal(t, 6000, settledIgnoreGroup.ActualQuotaAfterGroup)
	}

	// 4) OpenAI Realtime rejects fixed_price override automatically
	{
		realtimeInfo := &relaycommon.RelayInfo{
			OriginModelName: "unconfigured-fixed",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			RelayFormat:     types.RelayFormatOpenAIRealtime,
			UserSetting:     userSetting,
		}
		_, err := ModelPriceHelper(newBillingTestGinContext(), realtimeInfo, 100, &types.TokenCountMeta{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "fixed pricing is not supported for Realtime requests")
	}

	// 5) ModelPriceHelperPerCall honors fixed_price (even without global price) and multiplier
	{
		perCallFixedInfo := &relaycommon.RelayInfo{
			OriginModelName: "unconfigured-fixed",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		pdFixed, err := ModelPriceHelperPerCall(newBillingTestGinContext(), perCallFixedInfo)
		require.NoError(t, err)
		assert.True(t, pdFixed.UsePrice)
		assert.Equal(t, 0.04, pdFixed.ModelPrice)
		assert.Equal(t, 1.0, pdFixed.GroupRatioInfo.GroupRatio)
		assert.Equal(t, int(0.04*common.QuotaPerUnit), pdFixed.Quota)

		perCallMultInfo := &relaycommon.RelayInfo{
			OriginModelName: "per-call-img",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		pdMult, err := ModelPriceHelperPerCall(newBillingTestGinContext(), perCallMultInfo)
		require.NoError(t, err)
		// 0.1 * 500,000 * (0.27 * 0.5) = 6,750
		assert.Equal(t, 6750, pdMult.Quota)

		// Unconfigured global model with fixed() expr override & IgnoreGroupRatio: false -> 0.05 * 500,000 * 0.27 = 6,750
		perCallExprGroupInfo := &relaycommon.RelayInfo{
			OriginModelName: "percall-expr-with-group",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		pdExprGroup, err := ModelPriceHelperPerCall(newBillingTestGinContext(), perCallExprGroupInfo)
		require.NoError(t, err)
		assert.True(t, pdExprGroup.UsePrice)
		assert.InDelta(t, 0.05, pdExprGroup.ModelPrice, 1e-9)
		assert.InDelta(t, 0.27, pdExprGroup.GroupRatioInfo.GroupRatio, 1e-9)
		assert.Equal(t, 6750, pdExprGroup.Quota)

		// Request-param expr override with IgnoreGroupRatio: true -> 8 * 0.01 * 500,000 * 1.0 = 40,000
		paramCtx := newBillingTestGinContext()
		paramCtx.Set("task_request", map[string]any{"seconds": 8})
		perCallExprIgnoreInfo := &relaycommon.RelayInfo{
			OriginModelName: "percall-expr-ignore-group",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		pdExprIgnore, err := ModelPriceHelperPerCall(paramCtx, perCallExprIgnoreInfo)
		require.NoError(t, err)
		assert.True(t, pdExprIgnore.UsePrice)
		assert.InDelta(t, 0.08, pdExprIgnore.ModelPrice, 1e-9)
		assert.Equal(t, 1.0, pdExprIgnore.GroupRatioInfo.GroupRatio)
		assert.Equal(t, 40000, pdExprIgnore.Quota)

		// Chat-token expr override cannot price per-call/task requests (must fail closed, never bill 0 or 1.0x global)
		perCallChatExprInfo := &relaycommon.RelayInfo{
			OriginModelName: "custom-expr-ignore-group",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     userSetting,
		}
		_, err = ModelPriceHelperPerCall(newBillingTestGinContext(), perCallChatExprInfo)
		require.Error(t, err)
	}

	// 6) fixed_price: 0 yields QuotaToPreConsume = 0, and marks FreeModel = true when EnableFreeModelPreConsume is disabled
	{
		freeOverrideSetting := dto.UserSetting{
			BillingOverride: &dto.UserBillingOverride{
				ModelOverrides: map[string]dto.UserModelBillingOverride{
					"tiered-mult": {
						Mode:  dto.UserModelOverrideFixedPrice,
						Value: 0,
					},
				},
			},
		}
		freeInfoDefault := &relaycommon.RelayInfo{
			OriginModelName: "tiered-mult",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     freeOverrideSetting,
		}
		pdFreeDefault, err := ModelPriceHelper(newBillingTestGinContext(), freeInfoDefault, 2000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 0, pdFreeDefault.QuotaToPreConsume)

		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"quota_setting.enable_free_model_pre_consume": "false",
		}))
		freeInfoNoPre := &relaycommon.RelayInfo{
			OriginModelName: "tiered-mult",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     freeOverrideSetting,
		}
		pdFreeNoPre, err := ModelPriceHelper(newBillingTestGinContext(), freeInfoNoPre, 2000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.True(t, pdFreeNoPre.FreeModel)
		assert.Equal(t, 0, pdFreeNoPre.QuotaToPreConsume)
		require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
			"quota_setting.enable_free_model_pre_consume": "true",
		}))
	}

	// 7) Expired BillingOverride (ExpiresAt in the past) automatically reverts all runtime billing paths to global pricing
	{
		expiredSetting := dto.UserSetting{
			BillingOverride: userSetting.BillingOverride.Clone(),
		}
		expiredSetting.BillingOverride.ExpiresAt = 1000 // past Unix timestamp

		assert.False(t, HasModelBillingConfigWithSetting("unconfigured-fixed", expiredSetting))

		expiredChatInfo := &relaycommon.RelayInfo{
			OriginModelName: "gemini-3.6-flash",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     expiredSetting,
		}
		pdExpiredChat, err := ModelPriceHelper(newBillingTestGinContext(), expiredChatInfo, 1000, &types.TokenCountMeta{})
		require.NoError(t, err)
		assert.Equal(t, 0.5, pdExpiredChat.GroupRatioInfo.GroupRatio, "expired personal group & multiplier overrides must revert to global 0.5")
		assert.False(t, pdExpiredChat.GroupRatioInfo.HasSpecialRatio)

		expiredPerCallInfo := &relaycommon.RelayInfo{
			OriginModelName: "per-call-img",
			UserGroup:       "default",
			UsingGroup:      "Akiyo自营AIStudio-按量",
			UserSetting:     expiredSetting,
		}
		pdExpiredPerCall, err := ModelPriceHelperPerCall(newBillingTestGinContext(), expiredPerCallInfo)
		require.NoError(t, err)
		// Global 0.1 * 500,000 * global 0.5 = 25,000
		assert.Equal(t, 25000, pdExpiredPerCall.Quota)
	}
}
