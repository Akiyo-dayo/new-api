package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func requireBotAdminIdentity(c *gin.Context, client *model.BotClient, bodyOperator string) (string, bool) {
	op := strings.TrimSpace(bodyOperator)
	if op == "" {
		op = strings.TrimSpace(c.GetHeader("X-Bot-Operator-Identity"))
	}
	if op == "" {
		op = strings.TrimSpace(c.Query("operator_identity"))
	}
	if !client.IsAdminIdentityAllowed(op) {
		c.JSON(http.StatusForbidden, gin.H{
			"success": false,
			"code":    "operator_not_allowed",
			"message": "操作人外部平台 ID 不在服务端管理员白名单中，已拒绝执行",
		})
		return "", false
	}
	return model.NormalizeBotIdentity(op), true
}

func resolveIdempotencyKey(c *gin.Context, fallback string) string {
	if k := strings.TrimSpace(c.GetHeader("X-Idempotency-Key")); k != "" {
		return k
	}
	return strings.TrimSpace(fallback)
}

func formatAuditLogDTO(l *model.BotAuditLog) gin.H {
	return gin.H{
		"id":                        l.Id,
		"op_id":                     l.OpId,
		"idempotency_key":           l.IdempotencyKey,
		"bot_id":                    l.BotId,
		"protocol":                  l.Protocol,
		"chat_scene":                l.ChatScene,
		"action":                    l.Action,
		"operator_identity":         l.OperatorIdentity,
		"target_user_id":            l.TargetUserId,
		"target_username":           l.TargetUsername,
		"peer_user_id":              l.PeerUserId,
		"peer_username":             l.PeerUsername,
		"delta_quota":               l.DeltaQuota,
		"delta_amount":              model.BotQuotaToAmount(l.DeltaQuota),
		"target_before_quota":       l.TargetBeforeQuota,
		"target_before_amount":      model.BotQuotaToAmount(l.TargetBeforeQuota),
		"target_after_quota":        l.TargetAfterQuota,
		"target_after_amount":       model.BotQuotaToAmount(l.TargetAfterQuota),
		"peer_before_quota":         l.PeerBeforeQuota,
		"peer_before_amount":        model.BotQuotaToAmount(l.PeerBeforeQuota),
		"peer_after_quota":          l.PeerAfterQuota,
		"peer_after_amount":         model.BotQuotaToAmount(l.PeerAfterQuota),
		"reason":                    l.Reason,
		"meta_json":                 l.MetaJSON,
		"status":                    l.Status,
		"reverted_at":               l.RevertedAt,
		"reverted_by_admin_id":      l.RevertedByAdminId,
		"reverted_by_username":      l.RevertedByUsername,
		"revert_reason":             l.RevertReason,
		"revert_target_after_quota": l.RevertTargetAfterQuota,
		"revert_peer_after_quota":   l.RevertPeerAfterQuota,
		"created_at":                l.CreatedAt,
	}
}

// BotOpsHealth returns Bot connectivity, effective limits, and today's remaining drop quota.
func BotOpsHealth(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	cfg := model.GetBotOpsSettings()
	globalUsed, botUsed := model.GetBotClientTodayDropUsage(client.BotId)
	globalRem := cfg.GlobalDailyDropQuota - globalUsed
	if globalRem < 0 {
		globalRem = 0
	}
	botRem := globalRem
	if client.DailyDropQuotaLimit > 0 {
		br := client.DailyDropQuotaLimit - botUsed
		if br < 0 {
			br = 0
		}
		if br < botRem {
			botRem = br
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"bot_id":                     client.BotId,
			"name":                       client.Name,
			"scopes":                     client.Scopes,
			"quota_per_unit":             common.QuotaPerUnit,
			"today_date":                 model.BotOpsTodayDate(),
			"max_single_admin_amount":    model.BotQuotaToAmount(cfg.MaxSingleAdminQuota),
			"global_daily_drop_cap":      cfg.GlobalDailyDropQuota,
			"global_daily_drop_used":     globalUsed,
			"global_daily_drop_rem":      globalRem,
			"bot_daily_drop_cap":         client.DailyDropQuotaLimit,
			"bot_daily_drop_used":        botUsed,
			"effective_drop_rem_quota":   botRem,
			"effective_drop_rem_amount":  model.BotQuotaToAmount(botRem),
			"drop_min_amount":            model.BotQuotaToAmount(cfg.DropMinQuota),
			"drop_max_amount":            model.BotQuotaToAmount(cfg.DropMaxQuota),
			"drop_user_daily_max_count":  cfg.DropUserDailyMaxCount,
			"drop_user_cooldown_seconds": cfg.DropUserCooldownSec,
		},
	})
}

// BotOpsResolveUsers resolves target users by ID, email, username, or display_name with desensitized output.
func BotOpsResolveUsers(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	if _, ok := requireBotAdminIdentity(c, client, ""); !ok {
		return
	}
	q := strings.TrimSpace(c.Query("q"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "8"))
	res, err := model.BotResolveUsers(q, limit)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_query", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

// BotOpsUserLedger returns recent desensitized Bot audit records and balance overview for a user.
func BotOpsUserLedger(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	if _, ok := requireBotAdminIdentity(c, client, ""); !ok {
		return
	}
	uid, err := strconv.Atoi(c.Param("id"))
	if err != nil || uid <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_user_id", "message": "无效的用户 ID"})
		return
	}
	var user model.User
	if err := model.DB.First(&user, uid).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "code": "user_not_found", "message": "用户不存在"})
		return
	}
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))
	if limit <= 0 || limit > 30 {
		limit = 10
	}
	items, total, err := model.ListBotAuditLogs(model.BotAuditLogFilter{
		Page:         1,
		PageSize:     limit,
		TargetUserId: uid,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "query_failed", "message": err.Error()})
		return
	}
	logs := make([]gin.H, 0, len(items))
	for _, item := range items {
		logs = append(logs, formatAuditLogDTO(item))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"user": gin.H{
				"id":           user.Id,
				"username":     user.Username,
				"display_name": user.DisplayName,
				"masked_email": model.MaskEmail(user.Email),
				"quota":        user.Quota,
				"amount":       model.BotQuotaToAmount(int64(user.Quota)),
				"used_quota":   user.UsedQuota,
				"used_amount":  model.BotQuotaToAmount(int64(user.UsedQuota)),
				"group":        user.Group,
				"status":       user.Status,
			},
			"total": total,
			"items": logs,
		},
	})
}

type botAdminAdjustReq struct {
	OperatorIdentity string  `json:"operator_identity"`
	Protocol         string  `json:"protocol"`
	ChatScene        string  `json:"chat_scene"`
	IdempotencyKey   string  `json:"idempotency_key"`
	TargetUserId     int     `json:"target_user_id"`
	Operation        string  `json:"operation"` // recharge | deduct
	Amount           float64 `json:"amount"`
	Quota            int64   `json:"quota"`
	Reason           string  `json:"reason"`
}

// BotOpsAdminAdjustQuota handles admin recharge and deduct operations.
func BotOpsAdminAdjustQuota(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botAdminAdjustReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	opIdent, ok := requireBotAdminIdentity(c, client, req.OperatorIdentity)
	if !ok {
		return
	}
	idemKey := resolveIdempotencyKey(c, req.IdempotencyKey)
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "missing_idempotency_key", "message": "缺少幂等键 X-Idempotency-Key"})
		return
	}
	quota := req.Quota
	if quota <= 0 && req.Amount > 0 {
		q, err := model.BotAmountToQuota(req.Amount)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_amount", "message": err.Error()})
			return
		}
		quota = q
	}
	if quota <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_amount", "message": "金额必须大于 0"})
		return
	}
	proto := strings.TrimSpace(req.Protocol)
	if proto == "" {
		proto = model.BotProtocolQQ
	}

	audit, idemHit, err := model.BotAdminAdjustQuota(model.BotAdjustQuotaInput{
		BotId:            client.BotId,
		Protocol:         proto,
		ChatScene:        strings.TrimSpace(req.ChatScene),
		OperatorIdentity: opIdent,
		IdempotencyKey:   idemKey,
		TargetUserId:     req.TargetUserId,
		Operation:        req.Operation,
		Quota:            quota,
		Reason:           req.Reason,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "adjust_failed"
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			status = http.StatusNotFound
			code = "user_not_found"
		case errors.Is(err, model.ErrBotQuotaLimitExceeded):
			code = "single_limit_exceeded"
		case errors.Is(err, model.ErrBotOpsDisabled):
			status = http.StatusServiceUnavailable
			code = "bot_ops_disabled"
		}
		c.JSON(status, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"idempotent_hit": idemHit,
		"data":           formatAuditLogDTO(audit),
	})
}

type botAdminTransferReq struct {
	OperatorIdentity string  `json:"operator_identity"`
	Protocol         string  `json:"protocol"`
	ChatScene        string  `json:"chat_scene"`
	IdempotencyKey   string  `json:"idempotency_key"`
	FromUserId       int     `json:"from_user_id"`
	ToUserId         int     `json:"to_user_id"`
	Amount           float64 `json:"amount"`
	Quota            int64   `json:"quota"`
	Reason           string  `json:"reason"`
}

// BotOpsAdminTransferQuota handles atomic user-to-user balance transfer.
func BotOpsAdminTransferQuota(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botAdminTransferReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	opIdent, ok := requireBotAdminIdentity(c, client, req.OperatorIdentity)
	if !ok {
		return
	}
	idemKey := resolveIdempotencyKey(c, req.IdempotencyKey)
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "missing_idempotency_key", "message": "缺少幂等键 X-Idempotency-Key"})
		return
	}
	quota := req.Quota
	if quota <= 0 && req.Amount > 0 {
		q, err := model.BotAmountToQuota(req.Amount)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_amount", "message": err.Error()})
			return
		}
		quota = q
	}
	if quota <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_amount", "message": "转账金额必须大于 0"})
		return
	}
	proto := strings.TrimSpace(req.Protocol)
	if proto == "" {
		proto = model.BotProtocolQQ
	}

	audit, idemHit, err := model.BotAdminTransferQuota(model.BotTransferQuotaInput{
		BotId:            client.BotId,
		Protocol:         proto,
		ChatScene:        strings.TrimSpace(req.ChatScene),
		OperatorIdentity: opIdent,
		IdempotencyKey:   idemKey,
		FromUserId:       req.FromUserId,
		ToUserId:         req.ToUserId,
		Quota:            quota,
		Reason:           req.Reason,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "transfer_failed"
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			status = http.StatusNotFound
			code = "user_not_found"
		case errors.Is(err, model.ErrBotInsufficientQuota):
			code = "insufficient_balance"
		case errors.Is(err, model.ErrBotSelfTransfer):
			code = "self_transfer_forbidden"
		case errors.Is(err, model.ErrBotQuotaLimitExceeded):
			code = "single_limit_exceeded"
		}
		c.JSON(status, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"idempotent_hit": idemHit,
		"data":           formatAuditLogDTO(audit),
	})
}

type botAdminDirectBindReq struct {
	OperatorIdentity string `json:"operator_identity"`
	Protocol         string `json:"protocol"`
	ChatScene        string `json:"chat_scene"`
	IdempotencyKey   string `json:"idempotency_key"`
	TargetUserId     int    `json:"target_user_id"`
	PlatformUserId   string `json:"platform_user_id"`
	ForceReplace     bool   `json:"force_replace"`
	Reason           string `json:"reason"`
}

// BotOpsAdminDirectBind lets a whitelisted Bot admin directly bind a group member's QQ/Qbob ID to a site user.
func BotOpsAdminDirectBind(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botAdminDirectBindReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	opIdent, ok := requireBotAdminIdentity(c, client, req.OperatorIdentity)
	if !ok {
		return
	}
	idemKey := resolveIdempotencyKey(c, req.IdempotencyKey)
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "missing_idempotency_key", "message": "缺少幂等键 X-Idempotency-Key"})
		return
	}
	proto := strings.TrimSpace(req.Protocol)
	if proto == "" {
		proto = model.BotProtocolQQ
	}

	res, idemHit, err := model.BotAdminDirectBind(model.BotAdminBindInput{
		BotId:            client.BotId,
		RawProtocol:      proto,
		ChatScene:        strings.TrimSpace(req.ChatScene),
		OperatorIdentity: opIdent,
		IdempotencyKey:   idemKey,
		TargetUserId:     req.TargetUserId,
		PlatformUserId:   strings.TrimSpace(req.PlatformUserId),
		ForceReplace:     req.ForceReplace,
		Reason:           req.Reason,
	})
	if err != nil {
		status := http.StatusBadRequest
		code := "admin_bind_failed"
		switch {
		case errors.Is(err, gorm.ErrRecordNotFound):
			status = http.StatusNotFound
			code = "user_not_found"
		case errors.Is(err, model.ErrBotBindAlreadyTaken):
			status = http.StatusConflict
			code = "platform_already_bound"
		case errors.Is(err, model.ErrBotBindSlotOccupied):
			status = http.StatusConflict
			code = "target_slot_occupied"
		case errors.Is(err, model.ErrBotOpsDisabled):
			status = http.StatusServiceUnavailable
			code = "bot_ops_disabled"
		}
		c.JSON(status, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"idempotent_hit": idemHit,
		"data":           res,
	})
}

type botClaimBindingReq struct {
	Protocol       string `json:"protocol"`
	PlatformUserId string `json:"platform_user_id"`
	Token          string `json:"token"`
	Email          string `json:"email"`
}

func BotOpsClaimBinding(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botClaimBindingReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	res, err := model.BotClaimBindToken(model.BotClaimBindInput{
		BotId:          client.BotId,
		Protocol:       req.Protocol,
		PlatformUserId: req.PlatformUserId,
		Token:          req.Token,
		OptionalEmail:  req.Email,
	})
	if err != nil {
		code := "bind_failed"
		switch {
		case errors.Is(err, model.ErrBotBindTokenInvalid):
			code = "token_invalid"
		case errors.Is(err, model.ErrBotBindEmailMismatch):
			code = "email_mismatch"
		case errors.Is(err, model.ErrBotBindAlreadyTaken):
			code = "platform_already_bound"
		case errors.Is(err, model.ErrBotBindCooldownActive):
			code = "rebind_cooldown"
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

type botUnbindReq struct {
	Protocol       string `json:"protocol"`
	PlatformUserId string `json:"platform_user_id"`
}

func BotOpsUnbindIdentity(c *gin.Context) {
	var req botUnbindReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	if err := model.BotUnbindByPlatform(req.Protocol, req.PlatformUserId); err != nil {
		code := "unbind_failed"
		if errors.Is(err, model.ErrBotNotBound) {
			code = "not_bound"
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已成功解除绑定"})
}

func BotOpsGetBindingMe(c *gin.Context) {
	proto := strings.TrimSpace(c.Query("protocol"))
	platformId := strings.TrimSpace(c.Query("platform_user_id"))
	binding, user, err := model.BotGetActiveBindingByPlatform(proto, platformId)
	if err != nil {
		if errors.Is(err, model.ErrBotNotBound) {
			c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"bound": false}})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_request", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"bound":        true,
			"protocol":     binding.Protocol,
			"bound_at":     binding.BoundAt,
			"user_id":      user.Id,
			"username":     user.Username,
			"display_name": user.DisplayName,
			"masked_email": model.MaskEmail(user.Email),
			"quota":        user.Quota,
			"amount":       model.BotQuotaToAmount(int64(user.Quota)),
			"used_quota":   user.UsedQuota,
			"used_amount":  model.BotQuotaToAmount(int64(user.UsedQuota)),
		},
	})
}

type botGroupCheckinReq struct {
	Protocol       string `json:"protocol"`
	ChatScene      string `json:"chat_scene"`
	PlatformUserId string `json:"platform_user_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

func BotOpsGroupCheckin(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botGroupCheckinReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	idemKey := resolveIdempotencyKey(c, req.IdempotencyKey)
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "missing_idempotency_key", "message": "缺少幂等键"})
		return
	}
	res, idemHit, err := model.BotGroupCheckin(model.BotGroupCheckinInput{
		BotId:          client.BotId,
		RawProtocol:    req.Protocol,
		ChatScene:      strings.TrimSpace(req.ChatScene),
		PlatformUserId: req.PlatformUserId,
		IdempotencyKey: idemKey,
	})
	if err != nil {
		code := "checkin_failed"
		switch {
		case errors.Is(err, model.ErrBotNotBound):
			code = "not_bound"
		case errors.Is(err, model.ErrBotAlreadyCheckedIn):
			code = "already_checked_in"
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": code, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"idempotent_hit": idemHit,
		"data":           res,
	})
}

type botRandomDropReq struct {
	Protocol             string   `json:"protocol"`
	ChatScene            string   `json:"chat_scene"`
	PlatformUserId       string   `json:"platform_user_id"`
	IdempotencyKey       string   `json:"idempotency_key"`
	Reason               string   `json:"reason"`
	PluginRemainingQuota *int64   `json:"plugin_remaining_quota"`
	PluginRemainingAmt   *float64 `json:"plugin_remaining_amount"`
}

func BotOpsRandomDrop(c *gin.Context) {
	client, _ := middleware.GetBotClientFromContext(c)
	var req botRandomDropReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "invalid_json", "message": "请求体格式错误"})
		return
	}
	idemKey := resolveIdempotencyKey(c, req.IdempotencyKey)
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "missing_idempotency_key", "message": "缺少幂等键"})
		return
	}
	var pluginRem int64
	hasPluginCap := false
	if req.PluginRemainingQuota != nil {
		pluginRem = *req.PluginRemainingQuota
		hasPluginCap = true
	} else if req.PluginRemainingAmt != nil {
		hasPluginCap = true
		if *req.PluginRemainingAmt <= 0 {
			pluginRem = 0
		} else if q, err := model.BotAmountToQuota(*req.PluginRemainingAmt); err == nil {
			pluginRem = q
		}
	}

	res, idemHit, err := model.BotRandomDrop(model.BotRandomDropInput{
		BotClient:            client,
		RawProtocol:          req.Protocol,
		ChatScene:            strings.TrimSpace(req.ChatScene),
		PlatformUserId:       req.PlatformUserId,
		IdempotencyKey:       idemKey,
		Reason:               req.Reason,
		PluginRemainingQuota: pluginRem,
		HasPluginCap:         hasPluginCap,
	})
	if err != nil {
		var dropErr *model.BotRandomDropError
		if errors.As(err, &dropErr) {
			c.JSON(http.StatusOK, gin.H{
				"success": false,
				"code":    dropErr.Code,
				"message": dropErr.Message,
			})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "random_drop_failed", "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success":        true,
		"idempotent_hit": idemHit,
		"data":           res,
	})
}
