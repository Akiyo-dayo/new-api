package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestParseStatsExclusionSupportsUIDsUsernamesAndFullWidthCommas(t *testing.T) {
	rule := operation_setting.ParseStatsExclusion("1， #2, akiyo; root\nakiyo", "self，internal, self")
	require.Equal(t, []int{1, 2}, rule.UserIDs)
	require.Equal(t, []string{"akiyo", "root"}, rule.Usernames)
	require.Equal(t, []string{"internal", "self"}, rule.Groups)
	require.False(t, rule.IsEmpty())
}

func resetLogSettingForStatsExcludeTest(t *testing.T) *operation_setting.LogSetting {
	t.Helper()
	ls := operation_setting.GetLogSetting()
	orig := *ls
	t.Cleanup(func() {
		*ls = orig
	})
	return ls
}

func TestLogsAndDashboardStatsExcludeSelfAndSupportOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Log{}, &model.QuotaData{}))
	model.LOG_DB = db

	ls := resetLogSettingForStatsExcludeTest(t)
	ls.StatsExcludeDefault = true
	ls.StatsExcludeUsers = "akiyo"
	ls.StatsExcludeGroups = "self-group"

	now := time.Now().Unix()

	// Create users so username -> user_id resolution is also exercised (including historical old_akiyo log row).
	require.NoError(t, db.Create(&model.User{Id: 1, Username: "akiyo", AffCode: "AFF1", Role: common.RoleRootUser, Status: common.UserStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.User{Id: 2, Username: "customer", AffCode: "AFF2", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error)
	require.NoError(t, db.Create(&model.User{Id: 3, Username: "tester", AffCode: "AFF3", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}).Error)

	// Logs:
	// 1) Akiyo current username (quota 500)
	// 2) Akiyo historical row before rename (user_id=1, username="old_akiyo", quota 300)
	// 3) Another account calling under excluded group "self-group" (quota 200)
	// 4) Normal external customer (quota 150)
	logs := []model.Log{
		{UserId: 1, Username: "akiyo", CreatedAt: now - 10, Type: model.LogTypeConsume, ModelName: "claude-opus", Quota: 500, PromptTokens: 100, CompletionTokens: 50, Group: "default"},
		{UserId: 1, Username: "old_akiyo", CreatedAt: now - 9, Type: model.LogTypeConsume, ModelName: "claude-opus", Quota: 300, PromptTokens: 60, CompletionTokens: 40, Group: "default"},
		{UserId: 3, Username: "tester", CreatedAt: now - 8, Type: model.LogTypeConsume, ModelName: "gpt-5", Quota: 200, PromptTokens: 40, CompletionTokens: 20, Group: "self-group"},
		{UserId: 2, Username: "customer", CreatedAt: now - 5, Type: model.LogTypeConsume, ModelName: "claude-sonnet", Quota: 150, PromptTokens: 30, CompletionTokens: 20, Group: "default"},
	}
	for i := range logs {
		require.NoError(t, db.Create(&logs[i]).Error)
	}

	bucket := now - (now % 3600)
	quotaRows := []model.QuotaData{
		{UserID: 1, Username: "akiyo", ModelName: "claude-opus", CreatedAt: bucket, UseGroup: "default", Count: 2, Quota: 800, TokenUsed: 250},
		{UserID: 3, Username: "tester", ModelName: "gpt-5", CreatedAt: bucket, UseGroup: "self-group", Count: 1, Quota: 200, TokenUsed: 60},
		{UserID: 2, Username: "customer", ModelName: "claude-sonnet", CreatedAt: bucket, UseGroup: "default", Count: 1, Quota: 150, TokenUsed: 50},
	}
	for i := range quotaRows {
		require.NoError(t, db.Create(&quotaRows[i]).Error)
	}

	// 1. Default GetLogsStat excludes self-use (only customer's 150 remains).
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/log/stat", nil)
		GetLogsStat(c)
		require.Equal(t, http.StatusOK, rec.Code)
		var resp struct {
			Success bool       `json:"success"`
			Data    model.Stat `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 150, resp.Data.Quota)
		require.Equal(t, 1, resp.Data.Rpm)
		require.Equal(t, 50, resp.Data.Tpm)
	}

	// 2. Passing exclude_self=false returns full site total (500+300+200+150 = 1150).
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/log/stat?exclude_self=false", nil)
		GetLogsStat(c)
		var resp struct {
			Success bool       `json:"success"`
			Data    model.Stat `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 1150, resp.Data.Quota)
	}

	// 3. Explicit positive search for excluded username (`username=akiyo`) still finds akiyo's row!
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/log/stat?username=akiyo", nil)
		GetLogsStat(c)
		var resp struct {
			Success bool       `json:"success"`
			Data    model.Stat `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 500, resp.Data.Quota)
	}

	// 4. Negation search `!customer` with exclude_self=false excludes only customer (1150 - 150 = 1000).
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/log/stat?exclude_self=false&username=!customer", nil)
		GetLogsStat(c)
		var resp struct {
			Success bool       `json:"success"`
			Data    model.Stat `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 1000, resp.Data.Quota)
	}

	// 5. GetLogsSelfStat ("Only Mine") for akiyo ALWAYS returns akiyo's own consumption!
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("id", 1)
		c.Set("username", "akiyo")
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/log/self/stat", nil)
		GetLogsSelfStat(c)
		var resp struct {
			Success bool       `json:"success"`
			Data    model.Stat `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 500, resp.Data.Quota)
	}

	// 6. Dashboard GetAllQuotaDates excludes self-use by default and includes when exclude_self=false.
	{
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Set("role", common.RoleRootUser)
		c.Request = httptest.NewRequest(http.MethodGet, "/api/data?start_timestamp=0&end_timestamp=4102444800", nil)
		GetAllQuotaDates(c)
		var resp struct {
			Success bool              `json:"success"`
			Data    []model.QuotaData `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Len(t, resp.Data, 1)
		require.Equal(t, "claude-sonnet", resp.Data[0].ModelName)
		require.Equal(t, 150, resp.Data[0].Quota)
	}

	// 7. Root user spending rankings also exclude configured self-use accounts/groups.
	{
		spending, err := service.GetUserSpendingRankingForMode("week", "rolling")
		require.NoError(t, err)
		require.Equal(t, int64(150), spending.TotalQuota)
		require.Len(t, spending.Users, 1)
		require.Equal(t, "customer", spending.Users[0].Username)
	}
}
