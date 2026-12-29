package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTokenAuthHonorsUserBillingOverrideGroupsAndRatioRange(t *testing.T) {
	gin.SetMode(gin.TestMode)
	require.NoError(t, i18n.Init())
	setupDashboardAuthMiddlewareTest(t)
	model.InitColumnNames()
	require.NoError(t, model.DB.AutoMigrate(&model.Token{}))

	origUsable := setting.UserUsableGroups2JSONString()
	origAuto := setting.AutoGroups2JsonString()
	origGroupRatio := ratio_setting.GroupRatio2JSONString()
	origGroupGroup := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(origUsable))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(origAuto))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(origGroupRatio))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(origGroupGroup))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","Akiyo自营AIStudio-按量":"AIStudio PayG","auto":"Auto"}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["Akiyo自营AIStudio-按量","default"]`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1.0,"Akiyo自营AIStudio-按量":0.5,"hidden-group-a":0.4}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{}`))

	nero := model.User{
		Username:    "nero-token-auth",
		Password:    "12345678",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "nta1",
		AuthVersion: 1,
	}
	nero.SetSetting(dto.UserSetting{
		BillingOverride: &dto.UserBillingOverride{
			ExtraUsableGroups: []string{"hidden-group-a"},
			GroupRatios: map[string]float64{
				"Akiyo自营AIStudio-按量": 0.27,
			},
		},
	})
	normal := model.User{
		Username:    "norm-token-auth",
		Password:    "12345678",
		Role:        common.RoleCommonUser,
		Status:      common.UserStatusEnabled,
		Group:       "default",
		AffCode:     "nta2",
		AuthVersion: 1,
	}
	require.NoError(t, model.DB.Create(&nero).Error)
	require.NoError(t, model.DB.Create(&normal).Error)

	mkToken := func(uid int, key, grp string) {
		require.NoError(t, model.DB.Create(&model.Token{
			UserId:         uid,
			Key:            key,
			Name:           key,
			Status:         common.TokenStatusEnabled,
			ExpiredTime:    -1,
			UnlimitedQuota: true,
			Group:          grp,
		}).Error)
	}
	mkToken(nero.Id, "neroextra000000000000000000000000000000000000001", "hidden-group-a")
	mkToken(normal.Id, "normextra000000000000000000000000000000000000001", "hidden-group-a")
	mkToken(nero.Id, "nerorange000000000000000000000000000000000000001", "ratio:0.2-0.3")
	mkToken(normal.Id, "normrange000000000000000000000000000000000000001", "ratio:0.2-0.3")

	router := gin.New()
	router.POST("/v1/chat/completions", TokenAuth(), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"using_group": common.GetContextKeyString(c, constant.ContextKeyUsingGroup),
		})
	})

	call := func(key string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
		req.Header.Set("Authorization", "Bearer sk-"+key)
		router.ServeHTTP(rec, req)
		return rec
	}

	// Nero can use hidden-group-a and ratio:0.2-0.3 (via personal 0.27 ratio), normal user is rejected (403) for both
	assert.Equal(t, http.StatusOK, call("neroextra000000000000000000000000000000000000001").Code)
	assert.Equal(t, http.StatusForbidden, call("normextra000000000000000000000000000000000000001").Code)
	assert.Equal(t, http.StatusOK, call("nerorange000000000000000000000000000000000000001").Code)
	assert.Equal(t, http.StatusForbidden, call("normrange000000000000000000000000000000000000001").Code)

	// PlaygroundContext hydrates RelayInfo.UserSetting & RelayInfo.IsPlayground cleanly for session-authenticated requests
	pgEngine := gin.New()
	pgEngine.POST("/pg/chat/completions", func(c *gin.Context) {
		c.Set("id", nero.Id)
		c.Set("session_id", "pg-sess")
		c.Set("auth_version", int64(1))
		c.Set("session_version", int64(1))
		c.Set("role", common.RoleCommonUser)
	}, PlaygroundContext(), func(c *gin.Context) {
		info, err := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: "gpt-4o"}, nil)
		require.NoError(t, err)
		assert.True(t, info.IsPlayground)
		require.NotNil(t, info.UserSetting.BillingOverride)
		assert.Equal(t, 0.27, info.UserSetting.BillingOverride.GroupRatios["Akiyo自营AIStudio-按量"])
		assert.NotEmpty(t, info.UsingGroup)
		c.Status(http.StatusNoContent)
	})
	for _, pgGrp := range []string{"hidden-group-a", "auto", "ratio:0.2-0.3"} {
		pgRec := httptest.NewRecorder()
		pgReq := httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(`{"model":"gpt-4o","group":"`+pgGrp+`"}`))
		pgReq.Header.Set("Content-Type", "application/json")
		pgEngine.ServeHTTP(pgRec, pgReq)
		assert.Equal(t, http.StatusNoContent, pgRec.Code, "expected Playground group %q to succeed: %s", pgGrp, pgRec.Body.String())
	}

	// Once Nero's BillingOverride expires, TokenAuth & PlaygroundContext immediately reject hidden-group-a
	expiredSetting := nero.GetSetting()
	expiredSetting.BillingOverride.ExpiresAt = 1000
	nero.SetSetting(expiredSetting)
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", nero.Id).Update("setting", nero.Setting).Error)

	assert.Equal(t, http.StatusForbidden, call("neroextra000000000000000000000000000000000000001").Code)
	assert.Equal(t, http.StatusForbidden, call("nerorange000000000000000000000000000000000000001").Code)

	pgRecExpired := httptest.NewRecorder()
	pgReqExpired := httptest.NewRequest(http.MethodPost, "/pg/chat/completions", strings.NewReader(`{"model":"gpt-4o","group":"hidden-group-a"}`))
	pgReqExpired.Header.Set("Content-Type", "application/json")
	pgEngine.ServeHTTP(pgRecExpired, pgReqExpired)
	assert.Equal(t, http.StatusForbidden, pgRecExpired.Code)
}
