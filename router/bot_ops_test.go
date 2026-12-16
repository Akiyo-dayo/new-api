package router

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupBotOpsTestEnv(t *testing.T) (*gin.Engine, *model.BotClient, string, []model.User) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	dsn := fmt.Sprintf("file:botops_test_%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)

	origDB := model.DB
	origLogDB := model.LOG_DB
	origRedis := common.RedisEnabled
	origCrypto := common.CryptoSecret
	origQPU := common.QuotaPerUnit

	model.DB = db
	model.LOG_DB = db
	common.RedisEnabled = false
	common.CryptoSecret = "unit-test-crypto-secret-32bytes!"
	common.QuotaPerUnit = 500000
	model.InvalidateBotOpsSettingsCache()
	middleware.ResetBotNonceMemory()

	t.Cleanup(func() {
		model.DB = origDB
		model.LOG_DB = origLogDB
		common.RedisEnabled = origRedis
		common.CryptoSecret = origCrypto
		common.QuotaPerUnit = origQPU
		model.InvalidateBotOpsSettingsCache()
		middleware.ResetBotNonceMemory()
	})

	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Option{}, &model.Checkin{}, &model.Log{}, &model.AuditLog{}))
	require.NoError(t, model.MigrateBotOpsWithDB(db))

	users := []model.User{
		{Id: 1, Username: "root", DisplayName: "Root", Email: "root@star.local", Password: "hashedpassword", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Quota: 100_000_000, AffCode: "AFF001"},
		{Id: 2, Username: "bzm_xiao", DisplayName: "不知名啸", Email: "xiao12345@qq.com", Password: "hashedpassword", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 10_000_000, AffCode: "AFF002"},
		{Id: 3, Username: "ming_a", DisplayName: "小明", Email: "ming_a@example.com", Password: "hashedpassword", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 25_000_000, AffCode: "AFF003"},
		{Id: 4, Username: "ming_b", DisplayName: "小明", Email: "ming_b@example.com", Password: "hashedpassword", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 5_000_000, AffCode: "AFF004"},
	}
	for i := range users {
		require.NoError(t, db.Create(&users[i]).Error)
	}

	client, plainSecret, err := model.CreateBotClient(model.BotClientCreateInput{
		BotId:                  "gz-kolo-8021",
		Name:                   "广州可洛主实例",
		Scopes:                 []string{model.BotScopeAdminQuota, model.BotScopeGroupCheckin, model.BotScopeRandomDrop},
		AllowedAdminIdentities: []string{"qq:2638412579", "qbob:102030:987654321012345"},
		DailyDropQuotaLimit:    5_000_000, // ¥10 per bot/day
	})
	require.NoError(t, err)
	require.NotEmpty(t, plainSecret)

	engine := gin.New()
	SetBotOpsRouter(engine)
	return engine, client, plainSecret, users
}

var testNonceSeq atomic.Int64

func doSignedBotRequest(t *testing.T, engine *gin.Engine, botId, secret, method, path string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		require.NoError(t, err)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(raw))
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := fmt.Sprintf("nonce_%d_%d", time.Now().UnixNano(), testNonceSeq.Add(1))
	sig := middleware.ComputeBotOpsSignature(secret, method, req.URL.RequestURI(), ts, nonce, raw)
	req.Header.Set("X-Bot-Id", botId)
	req.Header.Set("X-Bot-Timestamp", ts)
	req.Header.Set("X-Bot-Nonce", nonce)
	req.Header.Set("X-Bot-Signature", sig)
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, req)
	return rec
}

func TestBotOps_HMACSecurityAndWhitelist(t *testing.T) {
	engine, client, secret, _ := setupBotOpsTestEnv(t)

	// 1. Missing headers -> 401
	rec := httptest.NewRecorder()
	engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/bot-ops/v1/health", nil))
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// 2. Valid signed health -> 200
	rec = doSignedBotRequest(t, engine, client.BotId, secret, http.MethodGet, "/api/bot-ops/v1/health", nil, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	// 3. Wrong signature -> 401
	rec = doSignedBotRequest(t, engine, client.BotId, "wrong-secret", http.MethodGet, "/api/bot-ops/v1/health", nil, nil)
	require.Equal(t, http.StatusUnauthorized, rec.Code)

	// 4. Replay exact same nonce -> 401
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	fixedNonce := "replay_nonce_12345678"
	req1 := httptest.NewRequest(http.MethodGet, "/api/bot-ops/v1/health", nil)
	sig := middleware.ComputeBotOpsSignature(secret, http.MethodGet, "/api/bot-ops/v1/health", ts, fixedNonce, nil)
	for _, attempt := range []int{1, 2} {
		r := httptest.NewRequest(http.MethodGet, "/api/bot-ops/v1/health", nil)
		r.Header.Set("X-Bot-Id", client.BotId)
		r.Header.Set("X-Bot-Timestamp", ts)
		r.Header.Set("X-Bot-Nonce", fixedNonce)
		r.Header.Set("X-Bot-Signature", sig)
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if attempt == 1 {
			require.Equal(t, http.StatusOK, w.Code)
		} else {
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Contains(t, w.Body.String(), "nonce_replayed")
		}
	}
	_ = req1

	// 5. Non-whitelisted operator identity -> 403 even with valid HMAC!
	rec = doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/quota/adjust", map[string]any{
		"operator_identity": "qq:999999999",
		"protocol":          "napcat",
		"target_user_id":    2,
		"operation":         "recharge",
		"amount":            10,
		"reason":            "unauthorized attempt",
	}, map[string]string{"X-Idempotency-Key": "unauth-1"})
	require.Equal(t, http.StatusForbidden, rec.Code)
	require.Contains(t, rec.Body.String(), "operator_not_allowed")
}

func TestBotOps_ResolveAdjustTransferAndForcedNegativeRollback(t *testing.T) {
	engine, client, secret, _ := setupBotOpsTestEnv(t)

	// 1. Ambiguous display_name ("小明") returns 2 candidates with masked email
	rec := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodGet, "/api/bot-ops/v1/admin/users/resolve?q=%E5%B0%8F%E6%98%8E", nil, map[string]string{
		"X-Bot-Operator-Identity": "qq:2638412579",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	var resolveResp struct {
		Success bool                   `json:"success"`
		Data    model.BotResolveResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resolveResp))
	require.True(t, resolveResp.Success)
	require.True(t, resolveResp.Data.Ambiguous)
	require.False(t, resolveResp.Data.ExactMatch)
	require.Len(t, resolveResp.Data.Candidates, 2)
	require.Contains(t, resolveResp.Data.Candidates[0].MaskedEmail, "***@")

	// 2. Unique display_name ("不知名啸") resolves exactly
	rec = doSignedBotRequest(t, engine, client.BotId, secret, http.MethodGet, "/api/bot-ops/v1/admin/users/resolve?q=%E4%B8%8D%E7%9F%A5%E5%90%8D%E5%95%B8", nil, map[string]string{
		"X-Bot-Operator-Identity": "qbob:102030:987654321012345",
	})
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resolveResp))
	require.True(t, resolveResp.Data.ExactMatch)
	require.Equal(t, 2, resolveResp.Data.Candidates[0].Id)

	// 3. Recharge ¥50 to UID 2 (initial ¥20 -> ¥70) + idempotent retry does NOT double charge
	body := map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "snowluma",
		"chat_scene":        "group:123***456",
		"target_user_id":    2,
		"operation":         "recharge",
		"amount":            50,
		"reason":            "QQ站外转账充值",
	}
	rec1 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/quota/adjust", body, map[string]string{"X-Idempotency-Key": "idem-recharge-1"})
	require.Equal(t, http.StatusOK, rec1.Code)
	var adjResp struct {
		Success       bool `json:"success"`
		IdempotentHit bool `json:"idempotent_hit"`
		Data          struct {
			OpId             string  `json:"op_id"`
			DeltaQuota       int64   `json:"delta_quota"`
			TargetAfterQuota int64   `json:"target_after_quota"`
			TargetAfterAmt   float64 `json:"target_after_amount"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec1.Body.Bytes(), &adjResp))
	require.True(t, adjResp.Success)
	require.False(t, adjResp.IdempotentHit)
	require.Equal(t, int64(25_000_000), adjResp.Data.DeltaQuota)
	require.Equal(t, int64(35_000_000), adjResp.Data.TargetAfterQuota)

	rec2 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/quota/adjust", body, map[string]string{"X-Idempotency-Key": "idem-recharge-1"})
	require.Equal(t, http.StatusOK, rec2.Code)
	require.NoError(t, json.Unmarshal(rec2.Body.Bytes(), &adjResp))
	require.True(t, adjResp.IdempotentHit)

	// 4. Simulate user spending ¥60 (balance drops to ¥10 = 5,000,000), then preview & execute forced-negative rollback!
	require.NoError(t, model.DB.Model(&model.User{}).Where("id = ?", 2).Update("quota", 5_000_000).Error)
	preview, err := model.BotPreviewRevert(adjResp.Data.OpId)
	require.NoError(t, err)
	require.True(t, preview.CanRevert)
	require.True(t, preview.TargetWillBeNegative)
	require.Equal(t, int64(-20_000_000), preview.TargetProjectedQuota)

	reverted, err := model.BotRevertAuditLog(model.BotRevertInput{
		OpId:          adjResp.Data.OpId,
		AdminUserId:   1,
		AdminUsername: "root",
		Reason:        "充错对象，强制冲正",
	})
	require.NoError(t, err)
	require.Equal(t, model.BotAuditStatusReverted, reverted.Status)
	require.Equal(t, int64(-20_000_000), reverted.RevertTargetAfterQuota)

	var u2 model.User
	require.NoError(t, model.DB.First(&u2, 2).Error)
	require.Equal(t, -20_000_000, u2.Quota)

	// Re-reverting must fail with ErrBotAlreadyReverted
	_, err = model.BotRevertAuditLog(model.BotRevertInput{OpId: adjResp.Data.OpId, AdminUserId: 1, AdminUsername: "root"})
	require.ErrorIs(t, err, model.ErrBotAlreadyReverted)

	// 5. Balance transfer from UID 3 (¥50) to UID 4 (¥10) of ¥20, then revert transfer
	recT := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/quota/transfer", map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "napcat",
		"from_user_id":      3,
		"to_user_id":        4,
		"amount":            20,
		"reason":            "余额互转测试",
	}, map[string]string{"X-Idempotency-Key": "idem-transfer-1"})
	require.Equal(t, http.StatusOK, recT.Code)
	require.NoError(t, json.Unmarshal(recT.Body.Bytes(), &adjResp))

	var u3, u4 model.User
	require.NoError(t, model.DB.First(&u3, 3).Error)
	require.NoError(t, model.DB.First(&u4, 4).Error)
	require.Equal(t, 15_000_000, u3.Quota)
	require.Equal(t, 15_000_000, u4.Quota)

	_, err = model.BotRevertAuditLog(model.BotRevertInput{OpId: adjResp.Data.OpId, AdminUserId: 1, AdminUsername: "root", Reason: "撤销互转"})
	require.NoError(t, err)
	require.NoError(t, model.DB.First(&u3, 3).Error)
	require.NoError(t, model.DB.First(&u4, 4).Error)
	require.Equal(t, 25_000_000, u3.Quota)
	require.Equal(t, 5_000_000, u4.Quota)
}

func TestBotOps_BindingsCheckinAndThreeTierRandomDrop(t *testing.T) {
	engine, client, secret, _ := setupBotOpsTestEnv(t)

	// Configure predictable tight drop settings for 3-tier cap verification
	_, err := model.SaveBotOpsSettings(model.BotOpsSettings{
		Enabled:                true,
		MaxSingleAdminQuota:    5_000_000_000,
		GlobalDailyDropQuota:   2_000_000, // ¥4 global
		DropMinQuota:           500_000,   // ¥1 min
		DropMaxQuota:           1_000_000, // ¥2 max
		DropUserDailyMaxCount:  3,
		DropUserCooldownSec:    0,
		DropGroupCooldownSec:   0,
		GroupCheckinFollowSite: false,
		GroupCheckinMinQuota:   250_000, // ¥0.50
		GroupCheckinMaxQuota:   250_000, // ¥0.50
		RebindCooldownDays:     7,
		BindTokenTTLSeconds:    600,
	})
	require.NoError(t, err)

	// 1. Issue one-time bind token for UID 2 and claim via QQ (no email exposed!)
	tok1, err := model.BotCreateBindToken(2)
	require.NoError(t, err)
	rec := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/bindings/claim", map[string]any{
		"protocol":         "napcat",
		"platform_user_id": "11223344",
		"token":            tok1.Token,
	}, nil)
	require.Equal(t, http.StatusOK, rec.Code)

	// Token is single-use
	recReuse := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/bindings/claim", map[string]any{
		"protocol":         "napcat",
		"platform_user_id": "11223344",
		"token":            tok1.Token,
	}, nil)
	require.Equal(t, http.StatusBadRequest, recReuse.Code)

	// 2. Cross-protocol coexistence: SAME UID 2 can ALSO bind a Qbob 15-digit virtual ID!
	tok2, err := model.BotCreateBindToken(2)
	require.NoError(t, err)
	recQbob := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/bindings/claim", map[string]any{
		"protocol":         "qbob",
		"platform_user_id": "102030:999888777666555",
		"token":            tok2.Token,
		"email":            "xiao12345@qq.com",
	}, nil)
	require.Equal(t, http.StatusOK, recQbob.Code)

	slots, err := model.BotGetUserBindingSlots(2)
	require.NoError(t, err)
	require.True(t, slots[0].Bound) // qq
	require.True(t, slots[1].Bound) // qbob

	// 3. Rebind cooldown blocks changing QQ within 7 days, until admin force-unbind clears it
	tok3, err := model.BotCreateBindToken(2)
	require.NoError(t, err)
	recCool := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/bindings/claim", map[string]any{
		"protocol":         "qq",
		"platform_user_id": "55667788",
		"token":            tok3.Token,
	}, nil)
	require.Equal(t, http.StatusBadRequest, recCool.Code)
	require.Contains(t, recCool.Body.String(), "rebind_cooldown")

	_, err = model.BotForceUnbindById(slots[0].BindingId)
	require.NoError(t, err)
	recAfterForce := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/bindings/claim", map[string]any{
		"protocol":         "qq",
		"platform_user_id": "55667788",
		"token":            tok3.Token,
	}, nil)
	require.Equal(t, http.StatusOK, recAfterForce.Code)

	// 4. Group check-in shares daily cooldown with web check-in
	recChk1 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/users/checkin", map[string]any{
		"protocol":         "snowluma",
		"chat_scene":       "group:888***999",
		"platform_user_id": "55667788",
	}, map[string]string{"X-Idempotency-Key": "chk-1"})
	require.Equal(t, http.StatusOK, recChk1.Code)

	checkedToday, err := model.HasCheckedInToday(2)
	require.NoError(t, err)
	require.True(t, checkedToday)

	// Trying again via Qbob for the SAME user on the SAME day must be blocked!
	recChk2 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/users/checkin", map[string]any{
		"protocol":         "qbob",
		"chat_scene":       "group:qbob_1",
		"platform_user_id": "102030:999888777666555",
	}, map[string]string{"X-Idempotency-Key": "chk-2"})
	require.Equal(t, http.StatusBadRequest, recChk2.Code)
	require.Contains(t, recChk2.Body.String(), "already_checked_in")

	// 5. Random drop respects plugin remaining quota tighter than global/bot cap!
	recDrop1 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/rewards/random-drop", map[string]any{
		"protocol":               "qq",
		"chat_scene":             "group:888***999",
		"platform_user_id":       "55667788",
		"reason":                 "群友夸猫猫可爱",
		"plugin_remaining_quota": 600_000, // tighter than DropMaxQuota (1,000,000)
	}, map[string]string{"X-Idempotency-Key": "drop-1"})
	require.Equal(t, http.StatusOK, recDrop1.Code)
	var dropResp struct {
		Success bool                     `json:"success"`
		Code    string                   `json:"code"`
		Data    model.BotRandomDropResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recDrop1.Body.Bytes(), &dropResp))
	require.True(t, dropResp.Success)
	require.GreaterOrEqual(t, dropResp.Data.QuotaAwarded, int64(500_000))
	require.LessOrEqual(t, dropResp.Data.QuotaAwarded, int64(600_000))

	// Plugin cap exhausted -> blocked cleanly
	recDrop2 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/rewards/random-drop", map[string]any{
		"protocol":               "qq",
		"chat_scene":             "group:888***999",
		"platform_user_id":       "55667788",
		"reason":                 "继续尝试掉落",
		"plugin_remaining_quota": 100_000, // below min_drop 500,000
	}, map[string]string{"X-Idempotency-Key": "drop-2"})
	require.Equal(t, http.StatusOK, recDrop2.Code)
	require.NoError(t, json.Unmarshal(recDrop2.Body.Bytes(), &dropResp))
	require.False(t, dropResp.Success)
	require.Equal(t, "daily_quota_exhausted", dropResp.Code)
}

func TestBotOps_AdminDirectBindConflictForceAndRevert(t *testing.T) {
	engine, client, secret, _ := setupBotOpsTestEnv(t)

	// 1. Whitelisted admin binds QQ 66667777 directly to UID #3 (no user token needed)
	rec1 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/bindings/bind", map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "qq",
		"chat_scene":        "group:123***456",
		"target_user_id":    3,
		"platform_user_id":  "66667777",
		"reason":            "群内帮群友A绑定UID3",
	}, map[string]string{"X-Idempotency-Key": "abind-1"})
	require.Equal(t, http.StatusOK, rec1.Code, rec1.Body.String())
	var bindResp struct {
		Success bool                     `json:"success"`
		Data    model.BotAdminBindResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(rec1.Body.Bytes(), &bindResp))
	require.True(t, bindResp.Success)
	require.Equal(t, 3, bindResp.Data.UserId)
	require.NotEmpty(t, bindResp.Data.OpId)

	// 2. Trying to bind SAME QQ 66667777 to UID #2 without force_replace -> 409 platform_already_bound
	recConflict1 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/bindings/bind", map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "qq",
		"target_user_id":    2,
		"platform_user_id":  "66667777",
	}, map[string]string{"X-Idempotency-Key": "abind-conflict-1"})
	require.Equal(t, http.StatusConflict, recConflict1.Code)
	require.Contains(t, recConflict1.Body.String(), "platform_already_bound")

	// 3. Trying to bind ANOTHER QQ 88889999 to UID #3 without force_replace -> 409 target_slot_occupied
	recConflict2 := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/bindings/bind", map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "qq",
		"target_user_id":    3,
		"platform_user_id":  "88889999",
	}, map[string]string{"X-Idempotency-Key": "abind-conflict-2"})
	require.Equal(t, http.StatusConflict, recConflict2.Code)
	require.Contains(t, recConflict2.Body.String(), "target_slot_occupied")

	// 4. With force_replace=true, admin overwrites UID #3's QQ slot to 88889999
	recForce := doSignedBotRequest(t, engine, client.BotId, secret, http.MethodPost, "/api/bot-ops/v1/admin/bindings/bind", map[string]any{
		"operator_identity": "qq:2638412579",
		"protocol":          "qq",
		"target_user_id":    3,
		"platform_user_id":  "88889999",
		"force_replace":     true,
		"reason":            "强制换绑群友B",
	}, map[string]string{"X-Idempotency-Key": "abind-force-1"})
	require.Equal(t, http.StatusOK, recForce.Code, recForce.Body.String())
	var forceResp struct {
		Success bool                     `json:"success"`
		Data    model.BotAdminBindResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(recForce.Body.Bytes(), &forceResp))
	require.Equal(t, 1, forceResp.Data.ReplacedCount)

	// 5. Preview & Revert admin_bind audit log -> unbinds 88889999 cleanly without changing balance!
	preview, err := model.BotPreviewRevert(forceResp.Data.OpId)
	require.NoError(t, err)
	require.True(t, preview.IsAdminBind)
	require.Equal(t, "qq", preview.BindingProtocol)

	_, err = model.BotRevertAuditLog(model.BotRevertInput{
		OpId:          forceResp.Data.OpId,
		AdminUserId:   1,
		AdminUsername: "root",
		Reason:        "绑错群友撤销",
	})
	require.NoError(t, err)

	_, _, err = model.BotGetActiveBindingByPlatform("qq", "88889999")
	require.ErrorIs(t, err, model.ErrBotNotBound)
}
