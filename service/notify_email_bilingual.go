package service

import (
	"fmt"
	"html"
	"strings"
	"unicode"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

func isEmailNotifyType(notifyType string) bool {
	return notifyType == "" || notifyType == dto.NotifyTypeEmail
}

func resolveBilingualChineseLang(lang string) string {
	normalized := strings.ToLower(strings.TrimSpace(lang))
	normalized = strings.ReplaceAll(normalized, "_", "-")
	if strings.HasPrefix(normalized, "zh-tw") ||
		strings.HasPrefix(normalized, "zhtw") ||
		strings.HasPrefix(normalized, "zh-hk") ||
		strings.HasPrefix(normalized, "zh-hant") {
		return i18n.LangZhTW
	}
	return i18n.LangZhCN
}

// trimQuotaDisplay keeps at least two decimal digits when formatting numeric
// quota strings like "$1.500000" or "¥0.123400" so spotlight cards stay readable.
func trimQuotaDisplay(raw string) string {
	s := strings.TrimSpace(raw)
	dot := strings.IndexByte(s, '.')
	if dot < 0 {
		return s
	}
	end := dot + 1
	for end < len(s) && unicode.IsDigit(rune(s[end])) {
		end++
	}
	frac := s[dot+1 : end]
	if len(frac) <= 2 {
		return s
	}
	trimmed := strings.TrimRight(frac, "0")
	if len(trimmed) < 2 {
		trimmed = frac[:2]
	}
	return s[:dot+1] + trimmed + s[end:]
}

func quotaNotifyEmailSubject(isSubscription bool) string {
	if isSubscription {
		return "您的订阅额度即将用尽 / Subscription Quota Running Low"
	}
	return "您的额度即将用尽 / Quota Running Low"
}

func buildQuotaNotifyEmailHTML(isSubscription bool, remainingRaw string, thresholdRaw string, topUpLink string) string {
	remaining := trimQuotaDisplay(remainingRaw)
	threshold := trimQuotaDisplay(thresholdRaw)

	kindZh := "账户剩余额度"
	kindEn := "account balance"
	boxLabel := "当前剩余额度 / REMAINING BALANCE"
	if isSubscription {
		kindZh = "当前订阅剩余额度"
		kindEn = "subscription quota"
		boxLabel = "订阅剩余额度 / SUBSCRIPTION REMAINING"
	}

	thresholdLine := ""
	if threshold != "" {
		thresholdLine = fmt.Sprintf(
			`<div style="margin-top:6px;font-size:12px;color:#7a6342;">预警阈值 / Alert Threshold: <span style="font-family:ui-monospace,Consolas,monospace;font-weight:600;">%s</span></div>`,
			html.EscapeString(threshold),
		)
	}

	linkRowZh := ""
	linkRowEn := ""
	if strings.TrimSpace(topUpLink) != "" {
		escLink := html.EscapeString(strings.TrimSpace(topUpLink))
		linkRowZh = fmt.Sprintf(` 可点击下方按钮或访问 <a href="%s">%s</a> 完成充值。`, escLink, escLink)
		linkRowEn = ` Use the button below to open your wallet and top up.`
	}

	return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">您好：您的%s已低于预警阈值，为避免影响正常 API 调用，请及时充值。%s</p>
</div>
<div style="margin:18px 0;padding:18px 16px;background:#f4f0e7;border:1px dashed #cbb896;border-radius:12px;text-align:center;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.1em;color:#7a6342;text-transform:uppercase;">%s</div>
  <div style="margin-top:8px;font-family:ui-monospace,'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:32px;font-weight:700;letter-spacing:0.04em;color:#b45309;">%s</div>%s
</div>
<div style="margin-top:16px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">Hello, your %s has dropped below the configured alert threshold (%s remaining). Please top up in time to avoid interrupting your API requests.%s</p>
</div>`,
		kindZh,
		linkRowZh,
		boxLabel,
		html.EscapeString(remaining),
		thresholdLine,
		kindEn,
		html.EscapeString(remaining),
		linkRowEn,
	)
}

func translateSecurityEventZh(event string) string {
	trimmed := strings.TrimSpace(event)
	switch trimmed {
	case "Login account unlinked":
		return "已解绑第三方登录账号"
	case "Email address changed":
		return "账号绑定邮箱已变更"
	case "Email address confirmed":
		return "账号邮箱已完成验证绑定"
	case "Password updated":
		return "账号登录密码已修改"
	case "WeChat account linked":
		return "已绑定微信登录"
	case "A change of your email address was requested":
		return "收到变更账号绑定邮箱的请求"
	}
	const linkedPrefix = "Login account linked: "
	if strings.HasPrefix(trimmed, linkedPrefix) {
		provider := strings.TrimSpace(strings.TrimPrefix(trimmed, linkedPrefix))
		if provider != "" {
			return "已绑定第三方登录账号：" + provider
		}
	}
	return trimmed
}

func buildAccountSecurityEmailHTML(event string) string {
	zhEvent := translateSecurityEventZh(event)
	enEvent := strings.TrimSpace(event)
	detailLine := html.EscapeString(zhEvent)
	if enEvent != "" && enEvent != zhEvent {
		detailLine = fmt.Sprintf(`<strong>%s</strong><br><span style="font-size:12.5px;color:#5a6170;">%s</span>`, html.EscapeString(zhEvent), html.EscapeString(enEvent))
	}
	return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#991b1b;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">您好：检测到您的账号安全设置发生如下变更。如非本人操作，请立即登录控制台撤销其他登录会话、修改密码并联系管理员。</p>
</div>
<div style="margin:14px 0;padding:12px 14px;background:#fef2f2;border:1px solid #fecaca;border-radius:10px;color:#7f1d1d;font-size:13.5px;line-height:1.6;">
  %s
</div>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#991b1b;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">Your account security settings have changed: <strong>%s</strong>. If you did not make this change, open your account security settings, revoke other login sessions, and contact your administrator.</p>
</div>`,
		detailLine,
		html.EscapeString(enEvent),
	)
}

func buildAccountSecurityEmailHTMLFromI18n(lang, eventKey string, eventArgs ...map[string]any) string {
	zhLang := resolveBilingualChineseLang(lang)
	zhEvent := html.EscapeString(i18n.Translate(zhLang, eventKey, eventArgs...))
	enEvent := html.EscapeString(i18n.Translate(i18n.LangEn, eventKey, eventArgs...))
	zhChanged := i18n.Translate(zhLang, i18n.MsgEmailSecurityNoticeChanged, map[string]any{"Event": zhEvent})
	zhAdvice := i18n.Translate(zhLang, i18n.MsgEmailSecurityNoticeAdvice)
	enChanged := i18n.Translate(i18n.LangEn, i18n.MsgEmailSecurityNoticeChanged, map[string]any{"Event": enEvent})
	enAdvice := i18n.Translate(i18n.LangEn, i18n.MsgEmailSecurityNoticeAdvice)

	detailLine := fmt.Sprintf(`<strong>%s</strong>`, zhEvent)
	if enEvent != "" && enEvent != zhEvent {
		detailLine = fmt.Sprintf(`<strong>%s</strong><br><span style="font-size:12.5px;color:#5a6170;">%s</span>`, zhEvent, enEvent)
	}
	return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#991b1b;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">%s</p>
  <p style="margin:8px 0 0;color:#5a6170;font-size:13px;">%s</p>
</div>
<div style="margin:14px 0;padding:12px 14px;background:#fef2f2;border:1px solid #fecaca;border-radius:10px;color:#7f1d1d;font-size:13.5px;line-height:1.6;">
  %s
</div>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#991b1b;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">%s %s</p>
</div>`,
		zhChanged,
		zhAdvice,
		detailLine,
		enChanged,
		enAdvice,
	)
}

func buildEmailBindingCodeHTML(code string, isCurrentAddress bool) string {
	escCode := html.EscapeString(code)
	if isCurrentAddress {
		return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">您好：我们收到了更换您账号当前绑定邮箱的请求。请使用验证码 <strong>%s</strong> 确认此次操作。</p>
  <p style="margin:8px 0 0;color:#5a6170;font-size:13px;">验证码 10 分钟内有效。如非本人发起，请勿泄露此验证码并及时联系管理员。</p>
</div>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">A change to your account email address was requested. Enter verification code <strong>%s</strong> to confirm replacing your current address. Valid for 10 minutes; if you did not request this change, do not share this code and contact your administrator.</p>
</div>`, escCode, escCode)
	}
	sys := html.EscapeString(strings.TrimSpace(common.SystemName))
	return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">您好：请使用验证码 <strong>%s</strong> 确认将此邮箱绑定到您的%s账号。</p>
  <p style="margin:8px 0 0;color:#5a6170;font-size:13px;">验证码 10 分钟内有效。如非本人操作，请忽略此邮件并勿向他人透露验证码。</p>
</div>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">Please enter verification code <strong>%s</strong> to confirm linking this email address to your account. Valid for 10 minutes; if you did not request this change, do not share this code.</p>
</div>`, escCode, sys, escCode)
}

func buildEmailBindingCodeHTMLFromI18n(lang, code string, isCurrentAddress bool, validMinutes int) string {
	zhLang := resolveBilingualChineseLang(lang)
	introKey := i18n.MsgEmailBindingNewIntro
	validityKey := i18n.MsgEmailBindingNewValidity
	if isCurrentAddress {
		introKey = i18n.MsgEmailBindingOldIntro
		validityKey = i18n.MsgEmailBindingOldValidity
	}
	codeArgs := map[string]any{"Code": html.EscapeString(code)}
	minuteArgs := map[string]any{"Minutes": validMinutes}

	zhIntro := i18n.Translate(zhLang, introKey)
	zhCode := i18n.Translate(zhLang, i18n.MsgEmailBindingCode, codeArgs)
	zhValidity := i18n.Translate(zhLang, validityKey, minuteArgs)

	enIntro := i18n.Translate(i18n.LangEn, introKey)
	enCode := i18n.Translate(i18n.LangEn, i18n.MsgEmailBindingCode, codeArgs)
	enValidity := i18n.Translate(i18n.LangEn, validityKey, minuteArgs)

	return fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">中文通知</div>
  <p style="margin:0;color:#272d3b;">%s %s</p>
  <p style="margin:8px 0 0;color:#5a6170;font-size:13px;">%s</p>
</div>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;">%s %s %s</p>
</div>`,
		zhIntro,
		zhCode,
		zhValidity,
		enIntro,
		enCode,
		enValidity,
	)
}
