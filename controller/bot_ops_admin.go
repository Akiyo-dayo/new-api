package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ---------------- Logged-in User Self-Service Binding Endpoints ----------------

func UserGetBotBindingStatus(c *gin.Context) {
	userId := c.GetInt("id")
	cfg := model.GetBotOpsSettings()
	slots, err := model.BotGetUserBindingSlots(userId)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	var user model.User
	_ = model.DB.First(&user, userId).Error
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"enabled":              cfg.Enabled,
			"has_email":            strings.TrimSpace(user.Email) != "",
			"masked_email":         model.MaskEmail(user.Email),
			"rebind_cooldown_days": cfg.RebindCooldownDays,
			"token_ttl_seconds":    cfg.BindTokenTTLSeconds,
			"slots":                slots,
		},
	})
}

func UserCreateBotBindToken(c *gin.Context) {
	userId := c.GetInt("id")
	res, err := model.BotCreateBindToken(userId)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotOpsDisabled) {
			status = http.StatusServiceUnavailable
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": res})
}

func UserUnbindBotProtocol(c *gin.Context) {
	userId := c.GetInt("id")
	protocol := strings.TrimSpace(c.Param("protocol"))
	if err := model.BotUnbindByUser(userId, protocol, false); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "已解除绑定"})
}

// ---------------- Admin "智械审计台" (Bot Audit Console) Endpoints ----------------

func AdminBotOpsOverview(c *gin.Context) {
	ov, err := model.GetBotOpsOverview()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"overview":       ov,
			"quota_per_unit": common.QuotaPerUnit,
		},
	})
}

func AdminBotOpsListAuditLogs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	targetUID, _ := strconv.Atoi(c.Query("target_user_id"))
	items, total, err := model.ListBotAuditLogs(model.BotAuditLogFilter{
		Page:         page,
		PageSize:     pageSize,
		BotId:        strings.TrimSpace(c.Query("bot_id")),
		Action:       strings.TrimSpace(c.Query("action")),
		Status:       strings.TrimSpace(c.Query("status")),
		TargetUserId: targetUID,
		Keyword:      strings.TrimSpace(c.Query("keyword")),
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	out := make([]gin.H, 0, len(items))
	for _, item := range items {
		out = append(out, formatAuditLogDTO(item))
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":          out,
			"total":          total,
			"page":           page,
			"page_size":      pageSize,
			"quota_per_unit": common.QuotaPerUnit,
		},
	})
}

func AdminBotOpsRevertPreview(c *gin.Context) {
	opId := strings.TrimSpace(c.Param("op_id"))
	preview, err := model.BotPreviewRevert(opId)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotAuditNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": preview})
}

type adminBotRevertReq struct {
	Reason          string `json:"reason"`
	RefundDailyDrop *bool  `json:"refund_daily_drop"`
	ResetCheckin    bool   `json:"reset_checkin"`
}

func AdminBotOpsRevert(c *gin.Context) {
	opId := strings.TrimSpace(c.Param("op_id"))
	var req adminBotRevertReq
	_ = c.ShouldBindJSON(&req)
	refundDrop := true
	if req.RefundDailyDrop != nil {
		refundDrop = *req.RefundDailyDrop
	}
	updated, err := model.BotRevertAuditLog(model.BotRevertInput{
		OpId:            opId,
		AdminUserId:     c.GetInt("id"),
		AdminUsername:   c.GetString("username"),
		Reason:          req.Reason,
		RefundDailyDrop: refundDrop,
		ResetCheckin:    req.ResetCheckin,
	})
	if err != nil {
		status := http.StatusBadRequest
		switch {
		case errors.Is(err, model.ErrBotAuditNotFound):
			status = http.StatusNotFound
		case errors.Is(err, model.ErrBotAlreadyReverted):
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAuditFor(c, updated.TargetUserId, "bot_ops.revert", map[string]any{
		"op_id":  updated.OpId,
		"action": updated.Action,
		"quota":  updated.DeltaQuota,
		"reason": updated.RevertReason,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": formatAuditLogDTO(updated)})
}

func AdminBotOpsListClients(c *gin.Context) {
	clients, err := model.ListBotClients()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": clients})
}

func AdminBotOpsCreateClient(c *gin.Context) {
	var input model.BotClientCreateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数错误"})
		return
	}
	client, plainSecret, err := model.CreateBotClient(input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotClientExists) {
			status = http.StatusConflict
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAudit(c, "bot_ops.client_create", map[string]any{
		"bot_id": client.BotId,
		"name":   client.Name,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"client": client,
			"secret": plainSecret,
		},
	})
}

func AdminBotOpsUpdateClient(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的客户端 ID"})
		return
	}
	var input model.BotClientCreateInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求参数错误"})
		return
	}
	client, err := model.UpdateBotClient(id, input)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotClientNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAudit(c, "bot_ops.client_update", map[string]any{
		"bot_id": client.BotId,
		"name":   client.Name,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": client})
}

func AdminBotOpsRotateClientSecret(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的客户端 ID"})
		return
	}
	client, plainSecret, err := model.RotateBotClientSecret(id)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotClientNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAudit(c, "bot_ops.client_rotate_secret", map[string]any{
		"bot_id": client.BotId,
	})
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"client": client,
			"secret": plainSecret,
		},
	})
}

func AdminBotOpsDeleteClient(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的客户端 ID"})
		return
	}
	if err := model.DeleteBotClient(id); err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, model.ErrBotClientNotFound) {
			status = http.StatusNotFound
		}
		c.JSON(status, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAudit(c, "bot_ops.client_delete", map[string]any{"id": id})
	c.JSON(http.StatusOK, gin.H{"success": true})
}

func AdminBotOpsListBindings(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	rows, total, err := model.ListBotBindingsAdmin(
		page,
		pageSize,
		strings.TrimSpace(c.Query("protocol")),
		strings.TrimSpace(c.Query("status")),
		strings.TrimSpace(c.Query("keyword")),
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"items":     rows,
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
	})
}

func AdminBotOpsForceUnbind(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "无效的绑定 ID"})
		return
	}
	binding, err := model.BotForceUnbindById(id)
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAuditFor(c, binding.UserId, "bot_ops.binding_force_unbind", map[string]any{
		"binding_id": binding.Id,
		"protocol":   binding.Protocol,
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": binding})
}

func AdminBotOpsGetSettings(c *gin.Context) {
	cfg := model.GetBotOpsSettings()
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"settings":       cfg,
			"quota_per_unit": common.QuotaPerUnit,
		},
	})
}

func AdminBotOpsUpdateSettings(c *gin.Context) {
	var cfg model.BotOpsSettings
	if err := c.ShouldBindJSON(&cfg); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "配置格式错误"})
		return
	}
	saved, err := model.SaveBotOpsSettings(cfg)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	recordManageAudit(c, "bot_ops.settings_update", map[string]any{"enabled": saved.Enabled})
	c.JSON(http.StatusOK, gin.H{"success": true, "data": saved})
}
