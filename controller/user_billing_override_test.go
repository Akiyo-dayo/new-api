package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/config"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserBillingOverrideAdminCRUDValidationSelfProtectionAndSearch(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupManageUserTestDB(t)
	require.NoError(t, authz.Init(db))
	createQuotaTestOperator(t, db, common.RoleRootUser)

	target := model.User{
		Username:    "nero",
		DisplayName: "Nero",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "nero-aff",
		AuthVersion: 1,
		Setting:     `{"language":"zh"}`,
	}
	normal := model.User{
		Username:    "normaluser",
		DisplayName: "Normal",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "norm-aff",
		AuthVersion: 1,
		Setting:     `{"language":"en"}`,
	}
	require.NoError(t, db.Create(&target).Error)
	require.NoError(t, db.Create(&normal).Error)

	adminUpdate := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/user/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", 9999)
		c.Set("role", common.RoleRootUser)
		UpdateUser(c)
		return rec
	}
	loadTarget := func() *model.User {
		var u model.User
		require.NoError(t, db.First(&u, target.Id).Error)
		return &u
	}

	// 1) Simultaneous rpm_limit + billing_override (with note & expires_at) in one UpdateUser request
	rec := adminUpdate(fmt.Sprintf(`{
		"id": %d,
		"username": "nero",
		"display_name": "Nero",
		"group": "default",
		"rpm_limit": 120,
		"billing_override": {
			"note": "  Nero下游合作价，成本底线 $0.006  ",
			"expires_at": 4102444800,
			"extra_usable_groups": [" hidden-b ", "hidden-a", "hidden-b", "  "],
			"group_ratios": {
				" Akiyo自营AIStudio-按量 ": 0.27
			},
			"model_overrides": {
				" gemini-4-neon@Akiyo-AIS ": {
					"mode": "fixed_price",
					"value": 0.025
				},
				"gemini-3.6-flash": {
					"mode": "multiplier",
					"value": 0.85
				},
				"custom-tiered-model": {
					"mode": "expr",
					"expr": " tier(\"vip\", p * 2 + c * 10) ",
					"ignore_group_ratio": false
				}
			}
		}
	}`, target.Id))
	require.Contains(t, rec.Body.String(), `"success":true`, rec.Body.String())

	stored := loadTarget()
	st := stored.GetSetting()
	assert.Equal(t, "zh", st.Language)
	require.NotNil(t, st.RPMLimit)
	assert.Equal(t, 120, *st.RPMLimit)
	require.NotNil(t, st.BillingOverride)
	assert.Equal(t, "Nero下游合作价，成本底线 $0.006", st.BillingOverride.Note)
	assert.Equal(t, int64(4102444800), st.BillingOverride.ExpiresAt)
	assert.Equal(t, []string{"hidden-a", "hidden-b"}, st.BillingOverride.ExtraUsableGroups)
	assert.Equal(t, map[string]float64{"Akiyo自营AIStudio-按量": 0.27}, st.BillingOverride.GroupRatios)
	assert.Equal(t, dto.UserModelBillingOverride{Mode: "fixed_price", Value: 0.025}, st.BillingOverride.ModelOverrides["gemini-4-neon@Akiyo-AIS"])
	assert.Equal(t, dto.UserModelBillingOverride{Mode: "multiplier", Value: 0.85}, st.BillingOverride.ModelOverrides["gemini-3.6-flash"])
	assert.Equal(t, dto.UserModelBillingOverride{Mode: "expr", Expr: `tier("vip", p * 2 + c * 10)`, IgnoreGroupRatio: false}, st.BillingOverride.ModelOverrides["custom-tiered-model"])

	// 2) Partial update omitting billing_override leaves it intact (even while changing rpm_limit)
	rec = adminUpdate(fmt.Sprintf(`{"id":%d,"username":"nero","display_name":"Nero Updated","group":"default","rpm_limit":240}`, target.Id))
	require.Contains(t, rec.Body.String(), `"success":true`)
	stored = loadTarget()
	assert.Equal(t, "Nero Updated", stored.DisplayName)
	require.NotNil(t, stored.GetSetting().RPMLimit)
	assert.Equal(t, 240, *stored.GetSetting().RPMLimit)
	assert.Equal(t, st.BillingOverride, stored.GetSetting().BillingOverride)

	// 3) Invalid updates are rejected without mutating DB
	for _, badBody := range []string{
		// Invalid SmokeTestExpr syntax
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"model_overrides":{"m":{"mode":"expr","expr":"invalid_func(123)"}}}}`, target.Id),
		// Empty expr
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"model_overrides":{"m":{"mode":"expr","expr":"   "}}}}`, target.Id),
		// Negative group ratio
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"group_ratios":{"vip":-0.1}}}`, target.Id),
		// Negative model price
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"model_overrides":{"m":{"mode":"fixed_price","value":-1}}}}`, target.Id),
		// Exceeds upper bound
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"group_ratios":{"vip":1000001}}}`, target.Id),
		// Empty group key
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"group_ratios":{"   ":0.5}}}`, target.Id),
		// Unknown mode
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"model_overrides":{"m":{"mode":"magic","value":1}}}}`, target.Id),
		// Note > 255 runes
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"note":"%s","group_ratios":{"vip":0.5}}}`, target.Id, strings.Repeat("喵", 256)),
		// Negative expires_at
		fmt.Sprintf(`{"id":%d,"username":"nero","group":"default","billing_override":{"expires_at":-1,"group_ratios":{"vip":0.5}}}`, target.Id),
	} {
		badRec := adminUpdate(badBody)
		assert.Contains(t, badRec.Body.String(), `"success":false`, "expected rejection for: %s", badBody)
	}
	assert.Equal(t, st.BillingOverride, loadTarget().GetSetting().BillingOverride)

	// 4) Self-service PUT /api/user/setting and PUT /api/user/self cannot clear or overwrite billing_override
	{
		selfSettingRec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(selfSettingRec)
		c.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(`{"notify_type":"email","quota_warning_threshold":10,"billing_override":{}}`))
		c.Request.Header.Set("Content-Type", "application/json")
		c.Set("id", target.Id)
		UpdateUserSetting(c)
		require.Contains(t, selfSettingRec.Body.String(), `"success":true`)
		assert.Equal(t, st.BillingOverride, loadTarget().GetSetting().BillingOverride)

		selfProfileRec := httptest.NewRecorder()
		c2, _ := gin.CreateTestContext(selfProfileRec)
		c2.Request = httptest.NewRequest(http.MethodPut, "/api/user/self", strings.NewReader(`{"username":"nero","display_name":"Nero Self","setting":"{}","billing_override":{}}`))
		c2.Request.Header.Set("Content-Type", "application/json")
		c2.Set("id", target.Id)
		UpdateSelf(c2)
		require.Contains(t, selfProfileRec.Body.String(), `"success":true`)
		assert.Equal(t, "Nero Self", loadTarget().DisplayName)
		assert.Equal(t, st.BillingOverride, loadTarget().GetSetting().BillingOverride)
	}

	// 4.5) Customer privacy redaction: GET /api/user/self, setupLogin, AND RefreshAuth strip billing_override.note, while admin GET /api/user/:id & list keep it!
	{
		require.NoError(t, db.AutoMigrate(&model.UserSession{}, &model.TwoFA{}, &model.PasskeyCredential{}, &model.AuditLog{}))

		selfGetRec := httptest.NewRecorder()
		cs, _ := gin.CreateTestContext(selfGetRec)
		cs.Request = httptest.NewRequest(http.MethodGet, "/api/user/self", nil)
		cs.Set("id", target.Id)
		cs.Set("role", common.RoleCommonUser)
		GetSelf(cs)
		require.Equal(t, http.StatusOK, selfGetRec.Code)
		assert.NotContains(t, selfGetRec.Body.String(), "Nero下游合作价", "self endpoint must never leak admin billing_override.note")
		assert.Contains(t, selfGetRec.Body.String(), "4102444800", "self endpoint still keeps non-secret override fields")

		// setupLogin redaction check
		loginRec := httptest.NewRecorder()
		cl, _ := gin.CreateTestContext(loginRec)
		cl.Request = httptest.NewRequest(http.MethodPost, "/api/user/login", nil)
		loginTarget := loadTarget()
		setupLogin(loginTarget, nil, cl)
		require.Equal(t, http.StatusOK, loginRec.Code, loginRec.Body.String())
		assert.NotContains(t, loginRec.Body.String(), "Nero下游合作价", "setupLogin must never leak admin billing_override.note")
		assert.Contains(t, loginRec.Body.String(), "4102444800")

		// RefreshAuth redaction check using the refresh cookie issued by setupLogin
		cookies := loginRec.Result().Cookies()
		require.NotEmpty(t, cookies)
		refreshRec := httptest.NewRecorder()
		cr, _ := gin.CreateTestContext(refreshRec)
		cr.Request = httptest.NewRequest(http.MethodPost, "/api/user/auth/refresh", nil)
		for _, ck := range cookies {
			cr.Request.AddCookie(ck)
		}
		RefreshAuth(cr)
		require.Equal(t, http.StatusOK, refreshRec.Code, refreshRec.Body.String())
		assert.NotContains(t, refreshRec.Body.String(), "Nero下游合作价", "RefreshAuth must never leak admin billing_override.note")
		assert.Contains(t, refreshRec.Body.String(), "4102444800")

		adminGetRec := httptest.NewRecorder()
		ca, _ := gin.CreateTestContext(adminGetRec)
		ca.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/user/%d", target.Id), nil)
		ca.Params = gin.Params{{Key: "id", Value: fmt.Sprintf("%d", target.Id)}}
		ca.Set("id", 9999)
		ca.Set("role", common.RoleRootUser)
		GetUser(ca)
		require.Equal(t, http.StatusOK, adminGetRec.Code)
		assert.Contains(t, adminGetRec.Body.String(), "Nero下游合作价", "admin GetUser must preserve full billing_override.note")
	}

	// 4.6) Adversarial user-controlled strings in users.setting cannot hide a real override or spoof a fake one!
	{
		advSelfRec := httptest.NewRecorder()
		cAdv, _ := gin.CreateTestContext(advSelfRec)
		cAdv.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(`{
			"notify_type":"webhook",
			"quota_warning_threshold":10,
			"webhook_url":"https://example.com/hook?x=,\"billing_override\":{}",
			"webhook_secret":"evade\"billing_override\":null"
		}`))
		cAdv.Request.Header.Set("Content-Type", "application/json")
		cAdv.Set("id", target.Id)
		UpdateUserSetting(cAdv)
		require.Contains(t, advSelfRec.Body.String(), `"success":true`)

		spoofNormRec := httptest.NewRecorder()
		cSpoof, _ := gin.CreateTestContext(spoofNormRec)
		cSpoof.Request = httptest.NewRequest(http.MethodPut, "/api/user/setting", strings.NewReader(`{
			"notify_type":"webhook",
			"quota_warning_threshold":10,
			"webhook_url":"https://example.com/hook",
			"webhook_secret":",\"billing_override\":{\"group_ratios\":{\"vip\":0}}"
		}`))
		cSpoof.Request.Header.Set("Content-Type", "application/json")
		cSpoof.Set("id", normal.Id)
		UpdateUserSetting(cSpoof)
		require.Contains(t, spoofNormRec.Body.String(), `"success":true`)
	}

	// 5) Admin user list & search filter has_billing_override=true / 1
	listUsers := func(path string) ([]model.User, int) {
		r := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(r)
		c.Request = httptest.NewRequest(http.MethodGet, path, nil)
		c.Set("id", 9999)
		c.Set("role", common.RoleRootUser)
		if strings.HasPrefix(path, "/api/user/search") {
			SearchUsers(c)
		} else {
			GetAllUsers(c)
		}
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				Items []model.User `json:"items"`
				Total int          `json:"total"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal(r.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		return resp.Data.Items, resp.Data.Total
	}

	items, total := listUsers("/api/user/?has_billing_override=true")
	assert.Equal(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, target.Id, items[0].Id)

	searchItems, searchTotal := listUsers("/api/user/search?keyword=&has_billing_override=1")
	assert.Equal(t, 1, searchTotal)
	require.Len(t, searchItems, 1)
	assert.Equal(t, target.Id, searchItems[0].Id)

	// 6) Clearing all rules while leaving note/expires_at normalizes the whole billing_override to nil (no ghost override!)
	rec = adminUpdate(fmt.Sprintf(`{"id":%d,"username":"nero","display_name":"Nero Self","group":"default","billing_override":{"note":"leftover memo","expires_at":4102444800}}`, target.Id))
	require.Contains(t, rec.Body.String(), `"success":true`)
	cleared := loadTarget()
	assert.Nil(t, cleared.GetSetting().BillingOverride)
	assert.NotContains(t, cleared.Setting, `"billing_override"`)
	assert.NotContains(t, cleared.Setting, "leftover memo")
	require.NotNil(t, cleared.GetSetting().RPMLimit, "clearing billing_override must not drop rpm_limit")
	assert.Equal(t, 240, *cleared.GetSetting().RPMLimit)

	itemsAfterClear, totalAfterClear := listUsers("/api/user/?has_billing_override=true")
	assert.Equal(t, 0, totalAfterClear)
	assert.Empty(t, itemsAfterClear)
}

func TestGetPricingPersonalizesWithoutMutatingGlobalCache(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}, &model.Model{}, &model.Vendor{}, &model.Log{}))

	saved := map[string]string{}
	require.NoError(t, config.GlobalConfig.SaveToDB(func(key, value string) error {
		saved[key] = value
		return nil
	}))
	origUsable := setting.UserUsableGroups2JSONString()
	origAutoGroups := setting.AutoGroups2JsonString()
	origGroupRatio := ratio_setting.GroupRatio2JSONString()
	origGroupGroup := ratio_setting.GroupGroupRatio2JSONString()
	origModelPrice := ratio_setting.ModelPrice2JSONString()
	origModelRatio := ratio_setting.ModelRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, config.GlobalConfig.LoadFromDB(saved))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(origUsable))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(origAutoGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(origGroupRatio))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(origGroupGroup))
		require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(origModelPrice))
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(origModelRatio))
		model.InvalidatePricingCache()
	})

	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","Akiyo自营AIStudio-按量":"AIStudio PayG","auto":"Auto"}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["hidden-group-a","Akiyo自营AIStudio-按量","default"]`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1.0,"Akiyo自营AIStudio-按量":0.5,"hidden-group-a":0.3}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"per-call-model":0.2}`))
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"ratio-model":4.0}`))
	require.NoError(t, config.GlobalConfig.LoadFromDB(map[string]string{
		"billing_setting.billing_mode": `{
			"gemini-4-neon@Akiyo-AIS":"tiered_expr",
			"v1-tiered-model":"tiered_expr",
			"fixed-tiered-model":"tiered_expr",
			"computed-fixed-tiered-model":"tiered_expr",
			"custom-tiered-model":"tiered_expr"
		}`,
		"billing_setting.billing_expr": `{
			"gemini-4-neon@Akiyo-AIS":"tier(\"default\", p * 4 + c * 20)",
			"v1-tiered-model":"v1:tier(\"default\", p * 10 + c * 30)",
			"fixed-tiered-model":"tier(\"default\", fixed(0.01))",
			"computed-fixed-tiered-model":"((param(\"nai.anlas_v5\") ?? 0) <= 0 ? tier(\"free\", fixed(0.03)) : tier(\"anlas\", fixed((param(\"nai.anlas_v5\") ?? 0) * 0.0045))) * image_count",
			"custom-tiered-model":"tier(\"default\", p * 5 + c * 25)"
		}`,
	}))

	chMain := model.Channel{Name: "main-ch", Type: 1, Key: "sk-test", Status: common.ChannelStatusEnabled, Group: "Akiyo自营AIStudio-按量", Models: "gemini-4-neon@Akiyo-AIS,v1-tiered-model,fixed-tiered-model,computed-fixed-tiered-model,per-call-model,ratio-model,custom-tiered-model"}
	chHidden := model.Channel{Name: "hidden-ch", Type: 1, Key: "sk-hidden", Status: common.ChannelStatusEnabled, Group: "hidden-group-a", Models: "hidden-secret-model"}
	require.NoError(t, db.Create(&chMain).Error)
	require.NoError(t, db.Create(&chHidden).Error)
	for _, m := range []string{"gemini-4-neon@Akiyo-AIS", "v1-tiered-model", "fixed-tiered-model", "computed-fixed-tiered-model", "per-call-model", "ratio-model", "custom-tiered-model"} {
		require.NoError(t, db.Create(&model.Ability{Group: "Akiyo自营AIStudio-按量", Model: m, ChannelId: chMain.Id, Enabled: true}).Error)
	}
	require.NoError(t, db.Create(&model.Ability{Group: "hidden-group-a", Model: "hidden-secret-model", ChannelId: chHidden.Id, Enabled: true}).Error)
	model.InvalidatePricingCache()

	neroUser := model.User{
		Username:    "nero-pricing",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "np-aff",
		AuthVersion: 1,
	}
	neroUser.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			ExtraUsableGroups: []string{"hidden-group-a"},
			GroupRatios: map[string]float64{
				"Akiyo自营AIStudio-按量": 0.27,
			},
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"gemini-4-neon@Akiyo-AIS": {
					Mode:  dto.UserModelOverrideFixedPrice,
					Value: 0.025,
				},
				"v1-tiered-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.85,
				},
				"fixed-tiered-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.85,
				},
				"computed-fixed-tiered-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.8,
				},
				"per-call-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.5,
				},
				"ratio-model": {
					Mode:  dto.UserModelOverrideMultiplier,
					Value: 0.75,
				},
				"custom-tiered-model": {
					Mode:             dto.UserModelOverrideExpr,
					Expr:             `tier("vip", p * 2 + c * 10)`,
					IgnoreGroupRatio: false,
				},
			},
		},
	})
	normalUser := model.User{
		Username:    "normal-pricing",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "normp-aff",
		AuthVersion: 1,
	}
	require.NoError(t, db.Create(&neroUser).Error)
	require.NoError(t, db.Create(&normalUser).Error)

	type pricingResponse struct {
		Success     bool               `json:"success"`
		Data        []model.Pricing    `json:"data"`
		GroupRatio  map[string]float64 `json:"group_ratio"`
		UsableGroup map[string]string  `json:"usable_group"`
		AutoGroups  []string           `json:"auto_groups"`
	}
	callGetPricing := func(u model.User) pricingResponse {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/pricing", nil)
		u.ToBaseUser().WriteContext(c)
		c.Set("id", u.Id)
		GetPricing(c)
		var out pricingResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &out))
		require.True(t, out.Success)
		return out
	}

	// 1) Nero gets personalized group_ratio, hidden group + model, and model overrides
	neroResp := callGetPricing(neroUser)
	assert.Equal(t, 0.27, neroResp.GroupRatio["Akiyo自营AIStudio-按量"])
	assert.Equal(t, 0.3, neroResp.GroupRatio["hidden-group-a"])
	assert.Contains(t, neroResp.UsableGroup, "hidden-group-a")
	assert.Equal(t, []string{"hidden-group-a", "Akiyo自营AIStudio-按量", "default"}, neroResp.AutoGroups)

	neroByModel := make(map[string]model.Pricing, len(neroResp.Data))
	for _, p := range neroResp.Data {
		neroByModel[p.ModelName] = p
	}
	assert.Contains(t, neroByModel, "hidden-secret-model")

	neon := neroByModel["gemini-4-neon@Akiyo-AIS"]
	assert.Equal(t, 1, neon.QuotaType)
	assert.Equal(t, 0.025, neon.ModelPrice)
	assert.Equal(t, "tiered_expr", neon.BillingMode)
	assert.Equal(t, `tier("user_override", fixed(0.025))`, neon.BillingExpr)
	assert.True(t, neon.PriceConfigured)
	require.NotNil(t, neon.UserOverride)
	assert.Equal(t, dto.UserModelOverrideFixedPrice, neon.UserOverride.Mode)

	v1Tiered := neroByModel["v1-tiered-model"]
	assert.Equal(t, `v1:(tier("default", p * 10 + c * 30)) * 0.85`, v1Tiered.BillingExpr)
	require.NotNil(t, v1Tiered.UserOverride)

	fixedTiered := neroByModel["fixed-tiered-model"]
	assert.Equal(t, `tier("default", fixed(0.0085))`, fixedTiered.BillingExpr)
	assert.True(t, billingexpr.UsesFixedPricing(fixedTiered.BillingExpr))
	require.NotNil(t, fixedTiered.UserOverride)

	computedFixedTiered := neroByModel["computed-fixed-tiered-model"]
	assert.Equal(t, `((param("nai.anlas_v5") ?? 0) <= 0 ? tier("free", fixed(0.024)) : tier("anlas", fixed(((param("nai.anlas_v5") ?? 0) * 0.0045) * 0.8))) * image_count`, computedFixedTiered.BillingExpr)
	assert.True(t, billingexpr.UsesFixedPricing(computedFixedTiered.BillingExpr))
	require.NotNil(t, computedFixedTiered.UserOverride)

	for _, item := range neroResp.Data {
		if item.BillingMode == "tiered_expr" && item.BillingExpr != "" {
			_, err := billingexpr.CompileFromCache(item.BillingExpr)
			assert.NoError(t, err, "expected compilable billing_expr for %s: %s", item.ModelName, item.BillingExpr)
		}
	}

	perCall := neroByModel["per-call-model"]
	assert.InDelta(t, 0.1, perCall.ModelPrice, 1e-9)
	require.NotNil(t, perCall.UserOverride)

	ratioItem := neroByModel["ratio-model"]
	assert.InDelta(t, 3.0, ratioItem.ModelRatio, 1e-9)
	require.NotNil(t, ratioItem.UserOverride)

	customExpr := neroByModel["custom-tiered-model"]
	assert.Equal(t, "tiered_expr", customExpr.BillingMode)
	assert.Equal(t, `tier("vip", p * 2 + c * 10)`, customExpr.BillingExpr)
	assert.True(t, customExpr.PriceConfigured)
	require.NotNil(t, customExpr.UserOverride)

	// 2) Subsequent request for normal default user is 100% untouched (zero cache pollution!)
	normalResp := callGetPricing(normalUser)
	assert.Equal(t, 0.5, normalResp.GroupRatio["Akiyo自营AIStudio-按量"])
	assert.NotContains(t, normalResp.GroupRatio, "hidden-group-a")
	assert.NotContains(t, normalResp.UsableGroup, "hidden-group-a")
	assert.Equal(t, []string{"Akiyo自营AIStudio-按量", "default"}, normalResp.AutoGroups)

	normalByModel := make(map[string]model.Pricing, len(normalResp.Data))
	for _, p := range normalResp.Data {
		normalByModel[p.ModelName] = p
		assert.Nil(t, p.UserOverride, "normal user must never see user_override on %s", p.ModelName)
	}
	assert.NotContains(t, normalByModel, "hidden-secret-model")
	assert.Equal(t, `tier("default", p * 4 + c * 20)`, normalByModel["gemini-4-neon@Akiyo-AIS"].BillingExpr)
	assert.Equal(t, 0, normalByModel["gemini-4-neon@Akiyo-AIS"].QuotaType)
	assert.Equal(t, `v1:tier("default", p * 10 + c * 30)`, normalByModel["v1-tiered-model"].BillingExpr)
	assert.Equal(t, 0.2, normalByModel["per-call-model"].ModelPrice)
	assert.Equal(t, 4.0, normalByModel["ratio-model"].ModelRatio)
	assert.Equal(t, `tier("default", p * 5 + c * 25)`, normalByModel["custom-tiered-model"].BillingExpr)

	// 3) Token creation & /api/user/self/groups also honor session fallback via GetContextUserSetting
	{
		groupsRec := httptest.NewRecorder()
		gc, _ := gin.CreateTestContext(groupsRec)
		gc.Request = httptest.NewRequest(http.MethodGet, "/api/user/self/groups", nil)
		gc.Set("id", neroUser.Id) // session-style context without WriteContext
		GetUserGroups(gc)
		assert.Contains(t, groupsRec.Body.String(), `"hidden-group-a"`)
		assert.Contains(t, groupsRec.Body.String(), `0.27`)

		require.NoError(t, validateTokenGroup(neroUser.Id, "hidden-group-a"))
		assert.Error(t, validateTokenGroup(normalUser.Id, "hidden-group-a"))
	}

	// 4) Once expires_at is in the past, GetPricing automatically reverts the user to public pricing while keeping stored JSON intact
	{
		expiredSetting := neroUser.GetSetting()
		expiredSetting.BillingOverride.ExpiresAt = 1000 // expired in past
		neroUser.SetSetting(expiredSetting)
		require.NoError(t, db.Model(&model.User{}).Where("id = ?", neroUser.Id).Update("setting", neroUser.Setting).Error)

		expiredResp := callGetPricing(neroUser)
		assert.Equal(t, 0.5, expiredResp.GroupRatio["Akiyo自营AIStudio-按量"])
		assert.NotContains(t, expiredResp.UsableGroup, "hidden-group-a")
		for _, p := range expiredResp.Data {
			assert.Nil(t, p.UserOverride, "expired override must not apply on %s", p.ModelName)
		}
		// Stored setting in DB still has the expired override for admin inspection
		var fromDB model.User
		require.NoError(t, db.First(&fromDB, neroUser.Id).Error)
		require.NotNil(t, fromDB.GetSetting().BillingOverride)
		assert.Equal(t, int64(1000), fromDB.GetSetting().BillingOverride.ExpiresAt)
	}

	// 5) applyUserModelOverridesToPricing clones & scales BillingPluginVariants without mutating shared slices, and clears them for fixed_price/expr
	{
		sharedVariants := []model.PricingPluginVariant{
			{PluginKey: "p1", PluginName: "P1", BillingMode: "tiered_expr", BillingExpr: `tier("default", fixed(0.1))`},
		}
		src := []model.Pricing{
			{ModelName: "m-mult", BillingMode: "tiered_expr", BillingExpr: `tier("default", fixed(0.1))`, BillingPluginVariants: sharedVariants, OrdinaryPricing: true},
			{ModelName: "m-fixed", BillingMode: "tiered_expr", BillingExpr: `tier("default", fixed(0.1))`, BillingPluginVariants: sharedVariants, OrdinaryPricing: true},
		}
		out := applyUserModelOverridesToPricing(src, &dto.UserBillingOverride{
			ModelOverrides: map[string]dto.UserModelBillingOverride{
				"m-mult":  {Mode: dto.UserModelOverrideMultiplier, Value: 0.5},
				"m-fixed": {Mode: dto.UserModelOverrideFixedPrice, Value: 0.03},
			},
		})
		require.Len(t, out[0].BillingPluginVariants, 1)
		assert.Equal(t, `tier("default", fixed(0.05))`, out[0].BillingPluginVariants[0].BillingExpr)
		assert.Equal(t, `tier("default", fixed(0.1))`, sharedVariants[0].BillingExpr, "shared plugin variants slice must never be mutated in place")
		assert.Nil(t, out[1].BillingPluginVariants)
	}
}
