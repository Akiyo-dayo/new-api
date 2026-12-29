package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSpecialPricingOverviewRiskLedgerContract(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupManageUserTestDB(t)
	model.InitColumnNames()

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	origUsable := setting.UserUsableGroups2JSONString()
	origGroupRatio := ratio_setting.GroupRatio2JSONString()
	origGroupGroup := ratio_setting.GroupGroupRatio2JSONString()
	origModelPrice := ratio_setting.ModelPrice2JSONString()
	origModelRatio := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(origUsable))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(origGroupRatio))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(origGroupGroup))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(origModelPrice))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(origModelRatio))
	})

	// Empty ledger returns non-null items: []
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/user/special_pricing_overview", nil)
		GetSpecialPricingOverview(c)
		require.Equal(t, http.StatusOK, rec.Code)
		assert.Contains(t, rec.Body.String(), `"items":[]`)
	}

	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","Akiyo自营AIStudio-按量":"AIStudio PayG"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{
		"default": 1.0,
		"Akiyo自营AIStudio-按量": 0.3,
		"ArNOOOO": 0,
		"partner-vip": 0.8
	}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{
		"partner-vip": {
			"Akiyo自营AIStudio-按量": 0.12
		}
	}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"group_ratio_setting.group_special_usable_group": `{
			"partner-vip": {
				"+:partner-hidden": "Partner Exclusive",
				"-:default": "Hide Default"
			}
		}`,
		"billing_setting.billing_mode": `{
			"gemini-4-neon@Akiyo-AIS": "tiered_expr",
			"gemini-helium@Akiyo-AIS": "tiered_expr",
			"custom-tiered-token": "tiered_expr"
		}`,
		"billing_setting.billing_expr": `{
			"gemini-4-neon@Akiyo-AIS": "tier(\"default\", fixed(0.03))",
			"gemini-helium@Akiyo-AIS": "v1:tier(\"default\", fixed(0.02)) * image_count",
			"custom-tiered-token": "tier(\"default\", p * 4 + c * 20)"
		}`,
	}))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"legacy-fixed-img": 0.1}`))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"claude-opus-4-7": 2.5}`))

	const fixedNow int64 = 1_800_000_000

	// 0) Normal default user without override and soft-deleted special user -> must be excluded
	normalUser := model.User{
		Username:     "ordinary",
		DisplayName:  "Ordinary",
		Status:       common.UserStatusEnabled,
		Group:        "default",
		Quota:        100000,
		UsedQuota:    9999999,
		RequestCount: 50,
		AffCode:      "ord1",
		AuthVersion:  1,
		Setting:      `{"language":"zh"}`,
	}
	require.NoError(t, db.Create(&normalUser).Error)

	deletedSpecial := model.User{
		Username:    "deleted-vip",
		DisplayName: "Deleted VIP",
		Status:      common.UserStatusEnabled,
		Group:       "ArNOOOO",
		UsedQuota:   8888888,
		AffCode:     "del1",
		AuthVersion: 1,
	}
	require.NoError(t, db.Create(&deletedSpecial).Error)
	require.NoError(t, db.Delete(&deletedSpecial).Error)

	// 1) Nero: personal override on default group (0.27 vs 0.3 => 0.9x; neon $0.025 vs $0.03 => 0.833333x; helium $0.008 vs $0.02 => 0.4x deep_discount; expiring in 48h)
	nero := model.User{
		Username:     "nero",
		DisplayName:  "Nero",
		Status:       common.UserStatusEnabled,
		Group:        "default",
		Quota:        50000000,
		UsedQuota:    12500000,
		RequestCount: 320,
		Remark:       "核心下游渠道",
		AffCode:      "sp-nero",
		AuthVersion:  1,
	}
	nero.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			Note:              "Nero下游合作价",
			ExpiresAt:         fixedNow + 172800, // +48h -> expiring_soon
			ExtraUsableGroups: []string{"隐藏分组A"},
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
					Value: 0.008, // 0.008 / 0.02 = 0.4 (< 0.5 -> deep_discount!)
				},
				"claude-opus-4-7": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.85,
				},
				"custom-tiered-token": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", p * 2 + c * 10)`,
					IgnoreGroupRatio: false,
				},
			},
		},
	})
	require.NoError(t, db.Create(&nero).Error)

	// 2) Free user group ArNOOOO (0x group ratio -> free_zero)
	freeGroupUser := model.User{
		Username:     "arno",
		DisplayName:  "ArNOOOOSponsor",
		Status:       common.UserStatusEnabled,
		Group:        "ArNOOOO",
		Quota:        1000000,
		UsedQuota:    80000000,
		RequestCount: 1500,
		AffCode:      "sp-arno",
		AuthVersion:  1,
	}
	require.NoError(t, db.Create(&freeGroupUser).Error)

	// 3) Partner VIP user group (0.8x base, GroupGroupRatio 0.12 vs 0.3 = 0.4x deep_discount, +:partner-hidden & -:default)
	//    PLUS an EXPIRED personal override with fixed_price: 0 (since expired, personal rule gets "expired", NOT active "free_zero"!)
	partnerAndExpired := model.User{
		Username:     "partner_exp",
		DisplayName:  "Partner Expired",
		Status:       common.UserStatusEnabled,
		Group:        "partner-vip",
		Quota:        2000000,
		UsedQuota:    30000000,
		RequestCount: 600,
		AffCode:      "sp-part",
		AuthVersion:  1,
	}
	partnerAndExpired.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			Note:      "短期免费试用已到期",
			ExpiresAt: fixedNow - 3600, // expired 1h ago
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"legacy-fixed-img": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0,
				},
			},
		},
	})
	require.NoError(t, db.Create(&partnerAndExpired).Error)

	// 4) Above-public personal override user (multiplier 1.2x -> above_public)
	abovePublicUser := model.User{
		Username:     "markup_user",
		DisplayName:  "Markup",
		Status:       common.UserStatusEnabled,
		Group:        "default",
		Quota:        500000,
		UsedQuota:    1000000,
		RequestCount: 25,
		AffCode:      "sp-mark",
		AuthVersion:  1,
	}
	abovePublicUser.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"legacy-fixed-img": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.15, // 0.15 / 0.10 = 1.5 -> above_public
				},
			},
		},
	})
	require.NoError(t, db.Create(&abovePublicUser).Error)

	users, err := model.GetSpecialPricingUsers()
	require.NoError(t, err)
	overview := buildSpecialPricingOverview(users, fixedNow)

	assert.Equal(t, fixedNow, overview.GeneratedAt)
	assert.Equal(t, 4, overview.Summary.TotalSpecialUsers)
	assert.Equal(t, 3, overview.Summary.PersonalOverrideUsers) // nero, partner_exp, markup_user
	assert.Equal(t, 2, overview.Summary.SpecialGroupUsers)     // arno, partner_exp
	assert.Equal(t, 1, overview.Summary.FreeZeroUsers)         // only arno (partner_exp's 0-price personal override is expired!)
	assert.Equal(t, 2, overview.Summary.DeepDiscountUsers)     // nero (0.4x helium) + partner_exp (0.4x group_group_ratio)
	assert.Equal(t, 2, overview.Summary.ExpiredOrExpiringUsers) // nero (expiring_soon) + partner_exp (expired)
	assert.Equal(t, int64(12500000+80000000+30000000+1000000), overview.Summary.TotalUsedQuota)

	// Risk priority order:
	// 1. arno (free_zero = 64)
	// 2. nero (deep_discount + expiring_soon = 32 + 16 = 48)
	// 3. partner_exp (deep_discount + expired = 32 + 8 = 40)
	// 4. markup_user (above_public = 4)
	require.Len(t, overview.Items, 4)
	assert.Equal(t, "arno", overview.Items[0].Username)
	assert.Equal(t, "nero", overview.Items[1].Username)
	assert.Equal(t, "partner_exp", overview.Items[2].Username)
	assert.Equal(t, "markup_user", overview.Items[3].Username)

	// Verify Nero details
	neroItem := overview.Items[1]
	assert.Equal(t, nero.Id, neroItem.UserID)
	assert.False(t, neroItem.IsSpecialUserGroup)
	assert.Equal(t, 1.0, neroItem.UserGroupBaseRatio)
	assert.True(t, neroItem.UserGroupHasRatio)
	assert.Equal(t, "核心下游渠道", neroItem.Remark)
	assert.Equal(t, "Nero下游合作价", neroItem.OverrideNote)
	assert.False(t, neroItem.IsExpired)
	assert.True(t, neroItem.IsExpiringSoon)
	assert.Equal(t, []string{"deep_discount", "expiring_soon"}, neroItem.RiskFlags)

	require.Len(t, neroItem.GroupRules, 1)
	assert.Equal(t, "personal_override", neroItem.GroupRules[0].Source)
	assert.Equal(t, "Akiyo自营AIStudio-按量", neroItem.GroupRules[0].TargetGroup)
	assert.Equal(t, 0.3, neroItem.GroupRules[0].PublicRatio)
	assert.True(t, neroItem.GroupRules[0].PublicRatioConfigured)
	assert.Equal(t, 0.27, neroItem.GroupRules[0].EffectiveRatio)
	require.NotNil(t, neroItem.GroupRules[0].DiscountRatio)
	assert.InDelta(t, 0.9, *neroItem.GroupRules[0].DiscountRatio, 1e-6)
	assert.Empty(t, neroItem.GroupRules[0].RiskFlags)

	require.Len(t, neroItem.ExtraGroups, 1)
	assert.Equal(t, SpecialPricingExtraGroup{
		Source:      "personal_override",
		Group:       "隐藏分组A",
		Action:      "add",
		Description: "",
	}, neroItem.ExtraGroups[0])

	neroModels := make(map[string]SpecialPricingModelRule, len(neroItem.ModelRules))
	for _, mr := range neroItem.ModelRules {
		neroModels[mr.ModelName] = mr
	}
	neonRule := neroModels["gemini-4-neon@Akiyo-AIS"]
	assert.Equal(t, "fixed_price", neonRule.Mode)
	assert.True(t, neonRule.IgnoreGroupRatio)
	assert.Equal(t, "$0.03 / call", neonRule.PublicSummary)
	require.NotNil(t, neonRule.PublicFixedPrice)
	assert.Equal(t, 0.03, *neonRule.PublicFixedPrice)
	assert.Equal(t, "$0.025 / call", neonRule.EffectiveSummary)
	require.NotNil(t, neonRule.DiscountRatio)
	assert.Equal(t, 0.833333, *neonRule.DiscountRatio)
	assert.Empty(t, neonRule.RiskFlags)

	heliumRule := neroModels["gemini-helium@Akiyo-AIS"]
	assert.Equal(t, "$0.02 / call", heliumRule.PublicSummary)
	require.NotNil(t, heliumRule.PublicFixedPrice)
	assert.Equal(t, 0.02, *heliumRule.PublicFixedPrice)
	assert.Equal(t, "$0.008 / call", heliumRule.EffectiveSummary)
	require.NotNil(t, heliumRule.DiscountRatio)
	assert.Equal(t, 0.4, *heliumRule.DiscountRatio)
	assert.Equal(t, []string{"deep_discount"}, heliumRule.RiskFlags)

	opusRule := neroModels["claude-opus-4-7"]
	assert.Equal(t, "ratio 2.5x", opusRule.PublicSummary)
	assert.Nil(t, opusRule.PublicFixedPrice)
	assert.Equal(t, "0.85x", opusRule.EffectiveSummary)
	require.NotNil(t, opusRule.DiscountRatio)
	assert.Equal(t, 0.85, *opusRule.DiscountRatio)

	exprRule := neroModels["custom-tiered-token"]
	assert.Equal(t, "tiered_expr", exprRule.PublicSummary)
	assert.Nil(t, exprRule.PublicFixedPrice)
	assert.Equal(t, "custom expr", exprRule.EffectiveSummary)
	assert.Nil(t, exprRule.DiscountRatio)

	// Verify Partner + Expired user details
	partItem := overview.Items[2]
	assert.True(t, partItem.IsSpecialUserGroup)
	assert.True(t, partItem.IsExpired)
	assert.False(t, partItem.IsExpiringSoon)
	assert.Equal(t, []string{"deep_discount", "expired"}, partItem.RiskFlags)
	require.Len(t, partItem.ModelRules, 1)
	assert.Equal(t, []string{"expired"}, partItem.ModelRules[0].RiskFlags, "expired personal 0-price rule must carry expired, not free_zero")
	require.Len(t, partItem.ExtraGroups, 2)
	assert.Equal(t, SpecialPricingExtraGroup{Source: "group_special_usable", Group: "partner-hidden", Action: "add", Description: "Partner Exclusive"}, partItem.ExtraGroups[0])
	assert.Equal(t, SpecialPricingExtraGroup{Source: "group_special_usable", Group: "default", Action: "remove", Description: "Hide Default"}, partItem.ExtraGroups[1])

	// Verify HTTP handler JSON envelope
	rec := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(rec)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/user/special_pricing_overview", nil)
	GetSpecialPricingOverview(c)
	require.Equal(t, http.StatusOK, rec.Code)

	var resp struct {
		Success bool                       `json:"success"`
		Data    SpecialPricingOverviewData `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	assert.Equal(t, 4, resp.Data.Summary.TotalSpecialUsers)

	// Role-scoped memo privacy + constant-zero token expression detection:
	// A Root user with a zero-token custom expression `tier("free", p * 0 + c * 0)` and private root memo
	// is flagged free_zero; RoleRootUser sees the memo, while RoleAdminUser sees redacted "" memo/remark!
	rootSpecial := model.User{
		Username:    "root_special",
		DisplayName: "Root Special",
		Role:        common.RoleRootUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		Remark:      "Root私密备注",
		AffCode:     "sp-root",
		AuthVersion: 1,
	}
	rootSpecial.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			Note: "Root内部成本底牌",
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"custom-tiered-token": {
					Mode: dto.UserModelOverrideExpr,
					Expr: `tier("free", p * 0 + c * 0)`,
				},
			},
		},
	})
	require.NoError(t, db.Create(&rootSpecial).Error)

	usersWithRoot, err := model.GetSpecialPricingUsers()
	require.NoError(t, err)

	rootView := buildSpecialPricingOverviewForRole(usersWithRoot, fixedNow, common.RoleRootUser)
	adminView := buildSpecialPricingOverviewForRole(usersWithRoot, fixedNow, common.RoleAdminUser)
	assert.Equal(t, 5, rootView.Summary.TotalSpecialUsers)
	assert.Equal(t, 2, rootView.Summary.FreeZeroUsers)
	assert.Equal(t, 5, adminView.Summary.TotalSpecialUsers)
	assert.Equal(t, 2, adminView.Summary.FreeZeroUsers)

	var rootInRootView, rootInAdminView SpecialPricingUserItem
	for _, it := range rootView.Items {
		if it.Username == "root_special" {
			rootInRootView = it
		}
	}
	for _, it := range adminView.Items {
		if it.Username == "root_special" {
			rootInAdminView = it
		}
	}
	assert.Equal(t, []string{"free_zero"}, rootInRootView.RiskFlags)
	assert.Equal(t, "Root内部成本底牌", rootInRootView.OverrideNote)
	assert.Equal(t, "Root私密备注", rootInRootView.Remark)
	assert.Equal(t, "", rootInAdminView.OverrideNote, "delegated RoleAdminUser must not read Root's override_note")
	assert.Equal(t, "", rootInAdminView.Remark, "delegated RoleAdminUser must not read Root's remark")
}
