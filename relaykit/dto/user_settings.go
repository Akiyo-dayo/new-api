package dto

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"strconv"
	"strings"
	"time"
)

const (
	UserModelOverrideFixedPrice = "fixed_price"
	UserModelOverrideMultiplier = "multiplier"
	UserModelOverrideExpr       = "expr"
)

type UserModelBillingOverride struct {
	Mode             string  `json:"mode"`
	Value            float64 `json:"value,omitempty"`
	Expr             string  `json:"expr,omitempty"`
	IgnoreGroupRatio bool    `json:"ignore_group_ratio,omitempty"`
}

func (m UserModelBillingOverride) MarshalJSON() ([]byte, error) {
	type wire struct {
		Mode             string   `json:"mode"`
		Value            *float64 `json:"value,omitempty"`
		Expr             string   `json:"expr,omitempty"`
		IgnoreGroupRatio bool     `json:"ignore_group_ratio,omitempty"`
	}
	out := wire{
		Mode:             m.Mode,
		Expr:             m.Expr,
		IgnoreGroupRatio: m.IgnoreGroupRatio,
	}
	if m.Mode == UserModelOverrideFixedPrice || m.Mode == UserModelOverrideMultiplier || m.Value != 0 {
		v := m.Value
		out.Value = &v
	}
	return json.Marshal(out)
}

type UserBillingOverride struct {
	Note              string                              `json:"note,omitempty"`
	ExpiresAt         int64                               `json:"expires_at,omitempty"`
	ExtraUsableGroups []string                            `json:"extra_usable_groups,omitempty"`
	GroupRatios       map[string]float64                  `json:"group_ratios,omitempty"`
	ModelOverrides    map[string]UserModelBillingOverride `json:"model_overrides,omitempty"`
}

func (o *UserBillingOverride) IsEmpty() bool {
	if o == nil {
		return true
	}
	return len(o.ExtraUsableGroups) == 0 && len(o.GroupRatios) == 0 && len(o.ModelOverrides) == 0
}

func (o *UserBillingOverride) IsExpiredAt(nowUnix int64) bool {
	return o != nil && o.ExpiresAt > 0 && nowUnix >= o.ExpiresAt
}

func (o *UserBillingOverride) IsEffectiveAt(nowUnix int64) bool {
	return o != nil && !o.IsEmpty() && !o.IsExpiredAt(nowUnix)
}

func (o *UserBillingOverride) IsEffective() bool {
	return o.IsEffectiveAt(time.Now().Unix())
}

func (o *UserBillingOverride) Clone() *UserBillingOverride {
	if o == nil {
		return nil
	}
	cloned := &UserBillingOverride{
		Note:      o.Note,
		ExpiresAt: o.ExpiresAt,
	}
	if len(o.ExtraUsableGroups) > 0 {
		cloned.ExtraUsableGroups = append([]string(nil), o.ExtraUsableGroups...)
	}
	if len(o.GroupRatios) > 0 {
		cloned.GroupRatios = make(map[string]float64, len(o.GroupRatios))
		maps.Copy(cloned.GroupRatios, o.GroupRatios)
	}
	if len(o.ModelOverrides) > 0 {
		cloned.ModelOverrides = make(map[string]UserModelBillingOverride, len(o.ModelOverrides))
		maps.Copy(cloned.ModelOverrides, o.ModelOverrides)
	}
	return cloned
}

func (o *UserBillingOverride) ResolveModelOverride(billingModelName, originModelName string) (UserModelBillingOverride, bool) {
	return o.ResolveModelOverrideAt(billingModelName, originModelName, time.Now().Unix())
}

func (o *UserBillingOverride) ResolveModelOverrideAt(billingModelName, originModelName string, nowUnix int64) (UserModelBillingOverride, bool) {
	if !o.IsEffectiveAt(nowUnix) || len(o.ModelOverrides) == 0 {
		return UserModelBillingOverride{}, false
	}
	if billingModelName != "" {
		if ov, ok := o.ModelOverrides[billingModelName]; ok {
			return ov, true
		}
	}
	if originModelName != "" && originModelName != billingModelName {
		if ov, ok := o.ModelOverrides[originModelName]; ok {
			return ov, true
		}
	}
	return UserModelBillingOverride{}, false
}

// SanitizeUserSettingForSelf strips admin-only fields (such as
// billing_override.note) from a raw users.setting JSON string before sending
// self-profile payloads to the browser, while preserving all other fields.
func SanitizeUserSettingForSelf(rawSetting string) string {
	if rawSetting == "" || !strings.Contains(strings.ToLower(rawSetting), "billing_override") {
		return rawSetting
	}
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal([]byte(rawSetting), &rawMap); err != nil {
		return "{}"
	}
	changed := false
	for topKey, boRaw := range rawMap {
		if !strings.EqualFold(topKey, "billing_override") {
			continue
		}
		trimmed := bytes.TrimSpace(boRaw)
		if len(trimmed) == 0 || string(trimmed) == "null" {
			continue
		}
		var boMap map[string]json.RawMessage
		if err := json.Unmarshal(boRaw, &boMap); err != nil {
			delete(rawMap, topKey)
			changed = true
			continue
		}
		removedNote := false
		for boKey := range boMap {
			if strings.EqualFold(boKey, "note") {
				delete(boMap, boKey)
				removedNote = true
			}
		}
		if !removedNote {
			continue
		}
		sanitizedBO, err := json.Marshal(boMap)
		if err != nil {
			return "{}"
		}
		rawMap[topKey] = sanitizedBO
		changed = true
	}
	if !changed {
		return rawSetting
	}
	sanitized, err := json.Marshal(rawMap)
	if err != nil {
		return "{}"
	}
	return string(sanitized)
}

// SyntheticFixedBillingExpr formats a user fixed-price override into a valid
// tiered_expr expression without scientific notation.
func SyntheticFixedBillingExpr(value float64) string {
	return fmt.Sprintf(`tier("user_override", fixed(%s))`, strconv.FormatFloat(value, 'f', -1, 64))
}

type UserSetting struct {
	NotifyType                       string  `json:"notify_type,omitempty"`                          // QuotaWarningType 额度预警类型
	QuotaWarningThreshold            float64 `json:"quota_warning_threshold,omitempty"`              // QuotaWarningThreshold 额度预警阈值
	QuotaWarningEnabled              *bool   `json:"quota_warning_enabled,omitempty"`                // 是否接收余额不足提醒，未设置时接收
	WebhookUrl                       string  `json:"webhook_url,omitempty"`                          // WebhookUrl webhook地址
	WebhookSecret                    string  `json:"webhook_secret,omitempty"`                       // WebhookSecret webhook密钥
	NotificationEmail                string  `json:"notification_email,omitempty"`                   // NotificationEmail 通知邮箱地址
	BarkUrl                          string  `json:"bark_url,omitempty"`                             // BarkUrl Bark推送URL
	GotifyUrl                        string  `json:"gotify_url,omitempty"`                           // GotifyUrl Gotify服务器地址
	GotifyToken                      string  `json:"gotify_token,omitempty"`                         // GotifyToken Gotify应用令牌
	GotifyPriority                   int     `json:"gotify_priority"`                                // GotifyPriority Gotify消息优先级
	UpstreamModelUpdateNotifyEnabled bool    `json:"upstream_model_update_notify_enabled,omitempty"` // 是否接收上游模型更新定时检测通知（仅管理员）
	ChannelNotifyEnabled             *bool   `json:"channel_notify_enabled,omitempty"`               // 是否接收渠道通知（仅管理员），未设置时 root 接收、其他管理员不接收
	AcceptUnsetRatioModel            bool    `json:"accept_unset_model_ratio_model,omitempty"`       // AcceptUnsetRatioModel 是否接受未设置价格的模型
	RecordIpLog                      bool    `json:"record_ip_log,omitempty"`                        // 是否记录请求和错误日志IP
	SidebarModules                   string  `json:"sidebar_modules,omitempty"`                      // SidebarModules 左侧边栏模块配置
	BillingPreference                string  `json:"billing_preference,omitempty"`                   // BillingPreference 扣费策略（订阅/钱包）
	Language                         string  `json:"language,omitempty"`                             // Language 用户语言偏好 (zh, en)
	// RPMLimit 是管理员给这个用户单独设的每分钟请求数上限，优先于分组和全局设置。
	// nil 表示没单独设置，0 表示不限。只有管理员能写，用户自己保存设置时必须原样保留。
	RPMLimit *int `json:"rpm_limit,omitempty"`
	// BillingOverride 是管理员给该用户单独设置的专属分组可见性、分组倍率与模型计费覆盖。
	// 仅管理员可写；用户自助保存个人设置时必须原样保留。
	BillingOverride *UserBillingOverride `json:"billing_override,omitempty"`
}

var (
	NotifyTypeEmail   = "email"   // Email 邮件
	NotifyTypeWebhook = "webhook" // Webhook
	NotifyTypeBark    = "bark"    // Bark 推送
	NotifyTypeGotify  = "gotify"  // Gotify 推送
)
