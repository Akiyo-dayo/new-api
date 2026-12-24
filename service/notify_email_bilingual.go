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


func brandNamesForEmail() (zhName, enName string) {
	zhName = strings.TrimSpace(common.SystemName)
	if zhName == "" {
		zhName = "星炬学院"
	}
	if zhName == "星炬学院" {
		return zhName, "Startorch Academy"
	}
	return zhName, zhName
}

var emailLinkAttrSanitizer = strings.NewReplacer(
	"\r", "",
	"\n", "",
	"<", "&lt;",
	">", "&gt;",
	`"`, "&quot;",
	"'", "&#39;",
)

// BuildRegistrationVerificationEmail constructs the bilingual Startorch card
// subject and inner body HTML for sign-up email verification codes.
func BuildRegistrationVerificationEmail(lang, code string, validMinutes int) (string, string) {
	zhSys, enSys := brandNamesForEmail()
	escZhSys := html.EscapeString(zhSys)
	escEnSys := html.EscapeString(enSys)
	escCode := html.EscapeString(strings.TrimSpace(code))
	if validMinutes <= 0 {
		validMinutes = 10
	}

	zhLang := resolveBilingualChineseLang(lang)
	subject := fmt.Sprintf("%s — 注册邮箱验证 / Email Verification", zhSys)
	zhHeader := "中文通知"
	zhIntro := fmt.Sprintf(`您好，欢迎注册 <strong style="color:#151c2c;">%s</strong>！请在注册页面输入下方 6 位验证码以完成邮箱验证：`, escZhSys)
	spotLabel := "注册验证码 / VERIFICATION CODE"
	spotHintZh := fmt.Sprintf("有效期 %d 分钟 · 仅限本次注册使用，请勿向他人泄露", validMinutes)
	zhIgnore := "如非您本人发起注册，请直接忽略本邮件，您的邮箱不会被关联至任何账号。"

	if zhLang == i18n.LangZhTW {
		subject = fmt.Sprintf("%s — 註冊電子郵件驗證 / Email Verification", zhSys)
		zhHeader = "繁體中文通知"
		zhIntro = fmt.Sprintf(`您好，歡迎註冊 <strong style="color:#151c2c;">%s</strong>！請在註冊頁面輸入下方 6 位驗證碼以完成電子郵件驗證：`, escZhSys)
		spotLabel = "註冊驗證碼 / VERIFICATION CODE"
		spotHintZh = fmt.Sprintf("有效時間 %d 分鐘 · 僅限本次註冊使用，請勿向他人洩露", validMinutes)
		zhIgnore = "如非您本人發起註冊，請直接忽略本郵件，您的電子郵件不會被關聯至任何帳戶。"
	}

	content := fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">%s</div>
  <p style="margin:0;color:#272d3b;line-height:1.75;">%s</p>
</div>
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" data-st-spotlight="1" style="margin:18px 0;background-color:#f4f0e7;border:1px dashed #cbb896;border-radius:12px;">
  <tr>
    <td align="center" style="padding:20px 16px;">
      <div style="font-size:11px;font-weight:700;letter-spacing:0.12em;color:#7a6342;text-transform:uppercase;">%s</div>
      <div style="margin-top:10px;font-family:ui-monospace,'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:34px;line-height:1.2;font-weight:700;letter-spacing:0.28em;color:#151c2c;padding-left:0.28em;">%s</div>
      <div style="margin-top:10px;font-size:12px;color:#7a6342;line-height:1.6;">%s<br><span style="color:#8f7a5a;">Valid for %d minutes · Do not share this code</span></div>
    </td>
  </tr>
</table>
<p style="margin:0 0 14px;color:#5a6170;font-size:13px;line-height:1.7;">%s</p>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;line-height:1.7;">Welcome to <strong style="color:#151c2c;">%s</strong>! Enter the 6-digit verification code above on the registration page to verify your email address. This code expires in %d minutes. If you did not request this sign-up, you can safely ignore this email.</p>
</div>`,
		zhHeader,
		zhIntro,
		spotLabel,
		escCode,
		spotHintZh,
		validMinutes,
		zhIgnore,
		escEnSys,
		validMinutes,
	)
	return subject, content
}

// BuildPasswordResetEmail constructs the bilingual Startorch card subject and
// inner body HTML for password reset links.
func BuildPasswordResetEmail(lang, link string, validMinutes int) (string, string) {
	zhSys, enSys := brandNamesForEmail()
	escZhSys := html.EscapeString(zhSys)
	escEnSys := html.EscapeString(enSys)
	safeLink := emailLinkAttrSanitizer.Replace(strings.TrimSpace(link))
	if validMinutes <= 0 {
		validMinutes = 10
	}

	zhLang := resolveBilingualChineseLang(lang)
	subject := fmt.Sprintf("%s — 密码重置 / Password Reset", zhSys)
	zhHeader := "中文通知"
	zhIntro := fmt.Sprintf(`您好，我们收到了您重置 <strong style="color:#151c2c;">%s</strong> 账户密码的请求。请点击下方「重置密码」按钮继续操作：`, escZhSys)
	fallbackTitle := "备用重置链接 / FALLBACK RESET LINK"
	zhValidity := fmt.Sprintf(`重置链接 <strong style="color:#151c2c;">%d 分钟</strong>内有效且仅可使用一次。如非您本人操作，请忽略此邮件，您的当前密码不会被修改。`, validMinutes)

	if zhLang == i18n.LangZhTW {
		subject = fmt.Sprintf("%s — 密碼重設 / Password Reset", zhSys)
		zhHeader = "繁體中文通知"
		zhIntro = fmt.Sprintf(`您好，我們收到了您重設 <strong style="color:#151c2c;">%s</strong> 帳戶密碼的請求。請點擊下方「重置密碼」按鈕繼續操作：`, escZhSys)
		fallbackTitle = "備用重設連結 / FALLBACK RESET LINK"
		zhValidity = fmt.Sprintf(`重設連結 <strong style="color:#151c2c;">%d 分鐘</strong>內有效且僅可使用一次。如非您本人操作，請忽略此郵件，您目前的密碼不會被修改。`, validMinutes)
	}

	content := fmt.Sprintf(`<div style="margin-bottom:14px;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">%s</div>
  <p style="margin:0;color:#272d3b;line-height:1.75;">%s</p>
</div>
<table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="margin:16px 0;background-color:#f4f0e7;border:1px solid #dfd3bd;border-radius:10px;">
  <tr>
    <td style="padding:12px 14px;">
      <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#7a6342;text-transform:uppercase;margin-bottom:6px;">%s</div>
      <div style="font-family:ui-monospace,'SFMono-Regular',Consolas,monospace;font-size:12px;line-height:1.6;word-break:break-all;"><a href="%s" style="color:#1d4e89;text-decoration:underline;">%s</a></div>
    </td>
  </tr>
</table>
<p style="margin:0 0 14px;color:#5a6170;font-size:13px;line-height:1.7;">%s</p>
<div style="margin-top:14px;padding-top:14px;border-top:1px dashed #dfd6c7;">
  <div style="font-size:11px;font-weight:700;letter-spacing:0.08em;color:#8c6d42;text-transform:uppercase;margin-bottom:6px;">English Notice</div>
  <p style="margin:0;color:#4a5160;font-size:13.5px;line-height:1.7;">We received a request to reset the password for your <strong style="color:#151c2c;">%s</strong> account. Click the button below (or copy the link above) within %d minutes to proceed. If you did not request this, please ignore this email.</p>
</div>`,
		zhHeader,
		zhIntro,
		fallbackTitle,
		safeLink,
		safeLink,
		zhValidity,
		escEnSys,
		validMinutes,
	)
	return subject, content
}
