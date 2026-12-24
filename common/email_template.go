package common

import (
	"encoding/base64"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	htmlTagPattern         = regexp.MustCompile(`(?i)<\s*(?:p|div|br|table|ul|ol|li|a|strong|b|em|i|code|pre|span|h[1-6])\b`)
	taggedCodePattern      = regexp.MustCompile(`(?i)<\s*(?:strong|b|code)[^>]*>\s*([0-9A-Za-z]{4,8})\s*<\s*/\s*(?:strong|b|code)\s*>`)
	labeledCodePattern     = regexp.MustCompile(`(?i)(?:验证码|verification\s+code|confirm(?:ation)?\s+code|code|コード)[^0-9A-Za-z<]{1,14}(\d{6})\b`)
	resetLinkPattern       = regexp.MustCompile(`https?://[^\s"'<>]+/user/reset\?[^\s"'<>]+`)
	walletLinkPattern      = regexp.MustCompile(`https?://[^\s"'<>]+/wallet\b[^\s"'<>]*`)
	headerCRLFReplacer     = strings.NewReplacer("\r", "", "\n", "")
	startorchDefaultDomain = "newapi.akiyo.fun"
	cloudSiblingDomain     = "cloud.akiyo.fun"
)

type emailVisualMeta struct {
	badge   string
	accent  string
	isCode  bool
	isLink  bool
	isQuota bool
}

func formatMIMEHeaderPhrase(name string) string {
	clean := strings.TrimSpace(headerCRLFReplacer.Replace(name))
	if clean == "" {
		return "Startorch Academy"
	}
	for i := 0; i < len(clean); i++ {
		if clean[i] >= 0x80 || clean[i] == '"' || clean[i] == '\\' {
			return fmt.Sprintf("=?UTF-8?B?%s?=", base64.StdEncoding.EncodeToString([]byte(clean)))
		}
	}
	return clean
}

func getConfiguredServerAddress() string {
	OptionMapRWMutex.RLock()
	addr := ""
	if OptionMap != nil {
		addr = OptionMap["ServerAddress"]
	}
	OptionMapRWMutex.RUnlock()
	addr = strings.TrimSpace(headerCRLFReplacer.Replace(addr))
	if addr == "" {
		return ""
	}
	u, err := url.Parse(addr)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.TrimRight(u.String(), "/")
}

func classifyEmailVisual(subject, rawContent string) emailVisualMeta {
	combined := strings.ToLower(subject + "\n" + rawContent)
	switch {
	case strings.Contains(combined, "password reset") ||
		strings.Contains(combined, "reset password") ||
		strings.Contains(combined, "/user/reset") ||
		strings.Contains(combined, "重置密码") ||
		strings.Contains(combined, "密码重置") ||
		strings.Contains(combined, "重設密碼") ||
		strings.Contains(combined, "密碼重設"):
		return emailVisualMeta{badge: "安全重置 / PASSWORD RESET", accent: "#c87a28", isLink: true}
	case strings.Contains(combined, "verification") ||
		strings.Contains(combined, "verify") ||
		strings.Contains(combined, "confirm your email") ||
		strings.Contains(combined, "email address") ||
		strings.Contains(combined, "验证码") ||
		strings.Contains(combined, "驗證碼") ||
		strings.Contains(combined, "邮箱验证") ||
		strings.Contains(combined, "電子郵件驗證") ||
		strings.Contains(combined, "郵箱驗證") ||
		strings.Contains(combined, "绑定邮箱") ||
		strings.Contains(combined, "綁定郵箱"):
		return emailVisualMeta{badge: "邮箱验证 / VERIFICATION", accent: "#d4943a", isCode: true}
	case strings.Contains(combined, "quota") ||
		strings.Contains(combined, "balance") ||
		strings.Contains(combined, "credit") ||
		strings.Contains(combined, "额度") ||
		strings.Contains(combined, "額度") ||
		strings.Contains(combined, "余额") ||
		strings.Contains(combined, "餘額") ||
		strings.Contains(combined, "充值") ||
		strings.Contains(combined, "儲值"):
		return emailVisualMeta{badge: "额度提醒 / QUOTA NOTICE", accent: "#d97706", isQuota: true}
	case strings.Contains(combined, "security") ||
		strings.Contains(combined, "安全") ||
		strings.Contains(combined, "告警") ||
		strings.Contains(combined, "alert") ||
		strings.Contains(combined, "异常") ||
		strings.Contains(combined, "異常") ||
		strings.Contains(combined, "禁用") ||
		strings.Contains(combined, "停用") ||
		strings.Contains(combined, "disabled") ||
		strings.Contains(combined, "unavailable"):
		return emailVisualMeta{badge: "安全与状态告警 / SECURITY ALERT", accent: "#dc2626"}
	case strings.Contains(combined, "测试") || strings.Contains(combined, "[test"):
		return emailVisualMeta{badge: "测试通知 / TEST NOTICE", accent: "#3b82f6"}
	default:
		return emailVisualMeta{badge: "系统通知 / NOTIFICATION", accent: "#4b7bec"}
	}
}

func extractVerificationCode(rawContent string) string {
	for _, m := range taggedCodePattern.FindAllStringSubmatch(rawContent, 4) {
		cand := strings.TrimSpace(m[1])
		hasDigit := false
		for i := 0; i < len(cand); i++ {
			if cand[i] >= '0' && cand[i] <= '9' {
				hasDigit = true
				break
			}
		}
		if hasDigit {
			return cand
		}
	}
	if m := labeledCodePattern.FindStringSubmatch(rawContent); len(m) == 2 {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func extractMatchedURL(rawContent string, pattern *regexp.Regexp) string {
	raw := pattern.FindString(rawContent)
	if raw == "" {
		return ""
	}
	decoded := html.UnescapeString(strings.TrimRight(raw, ".,;:)"))
	u, err := url.Parse(decoded)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

func extractResetLink(rawContent string) string {
	return extractMatchedURL(rawContent, resetLinkPattern)
}

func extractWalletLink(rawContent string) string {
	return extractMatchedURL(rawContent, walletLinkPattern)
}

func formatEmailBodyFragment(rawContent string) string {
	trimmed := strings.TrimSpace(rawContent)
	if trimmed == "" {
		return ""
	}
	if htmlTagPattern.MatchString(trimmed) {
		// Keep existing HTML fragments verbatim so localized markup and links remain intact.
		return trimmed
	}
	normalized := strings.ReplaceAll(trimmed, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	blocks := strings.Split(normalized, "\n\n")
	parts := make([]string, 0, len(blocks))
	for _, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		escaped := html.EscapeString(block)
		escaped = strings.ReplaceAll(escaped, "\n", "<br>")
		parts = append(parts, fmt.Sprintf(`<p style="margin:0 0 12px;">%s</p>`, escaped))
	}
	return strings.Join(parts, "\n")
}

// RenderBrandedEmailHTML wraps HTML fragments or plain text inside a unified
// Starlight/Startorch card layout that stays visually distinct from sibling
// cloud VM notices (cloud.akiyo.fun). Full HTML documents are passed through.
func RenderBrandedEmailHTML(subject, rawContent string) string {
	trimmed := strings.TrimSpace(rawContent)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<!doctype html") || strings.HasPrefix(lower, "<html") {
		return rawContent
	}

	sysName := strings.TrimSpace(headerCRLFReplacer.Replace(SystemName))
	if sysName == "" {
		sysName = "星炬学院"
	}
	cleanSubject := strings.TrimSpace(headerCRLFReplacer.Replace(subject))
	if cleanSubject == "" {
		cleanSubject = sysName
	}

	serverURL := getConfiguredServerAddress()
	hostLabel := ""
	if serverURL != "" {
		if u, err := url.Parse(serverURL); err == nil {
			hostLabel = u.Host
		}
	}

	eyebrowParts := []string{"✦ " + sysName}
	isStartorch := sysName == "星炬学院" || strings.EqualFold(hostLabel, startorchDefaultDomain)
	if isStartorch && !strings.Contains(strings.ToLower(sysName), "startorch") {
		eyebrowParts = append(eyebrowParts, "Startorch Academy")
	}
	if hostLabel != "" {
		eyebrowParts = append(eyebrowParts, hostLabel)
	}
	eyebrow := strings.Join(eyebrowParts, " · ")

	meta := classifyEmailVisual(cleanSubject, trimmed)

	var spotlightBlock string
	if meta.isCode && !strings.Contains(trimmed, `data-st-spotlight="1"`) {
		if code := extractVerificationCode(trimmed); code != "" {
			spotlightBlock = fmt.Sprintf(`
      <div style="margin:18px 0 4px;padding:18px 16px;background:#f4f0e7;border:1px dashed #cbb896;border-radius:12px;text-align:center;">
        <div style="font-size:11px;font-weight:700;letter-spacing:0.12em;color:#7a6342;text-transform:uppercase;">验证码 / VERIFICATION CODE</div>
        <div style="margin-top:8px;font-family:ui-monospace,'SFMono-Regular',Consolas,'Liberation Mono',Menlo,monospace;font-size:32px;font-weight:700;letter-spacing:0.28em;color:#151c2c;padding-left:0.28em;">%s</div>
      </div>`, html.EscapeString(code))
		}
	}

	var ctaBlock string
	if meta.isLink {
		if link := extractResetLink(trimmed); link != "" {
			ctaBlock = fmt.Sprintf(`
      <div style="margin-top:22px;text-align:center;">
        <a href="%s" style="display:inline-block;padding:11px 26px;border-radius:10px;background:#151c2c;color:#f9f4ea;text-decoration:none;font-size:13.5px;font-weight:600;border:1px solid #d4943a;">重置密码 / Reset Password</a>
      </div>`, html.EscapeString(link))
		}
	}
	if ctaBlock == "" && meta.isQuota {
		walletURL := extractWalletLink(trimmed)
		if walletURL == "" && serverURL != "" {
			walletURL = serverURL + "/wallet"
		}
		if walletURL != "" {
			ctaBlock = fmt.Sprintf(`
      <div style="margin-top:22px;text-align:center;">
        <a href="%s" style="display:inline-block;padding:11px 26px;border-radius:10px;background:#151c2c;color:#f9f4ea;text-decoration:none;font-size:13.5px;font-weight:600;border:1px solid #d4943a;">立即前往充值 / Top Up Now</a>
      </div>`, html.EscapeString(walletURL))
		}
	}
	if ctaBlock == "" && serverURL != "" {
		ctaLabel := "前往控制台 / Open Console"
		if isStartorch {
			ctaLabel = "前往星炬学院控制台 / Open Console"
		}
		ctaBlock = fmt.Sprintf(`
      <div style="margin-top:22px;text-align:center;">
        <a href="%s" style="display:inline-block;padding:10px 24px;border-radius:10px;background:#151c2c;color:#f9f4ea;text-decoration:none;font-size:13.5px;font-weight:600;border:1px solid #d4943a;">%s</a>
      </div>`, html.EscapeString(serverURL), html.EscapeString(ctaLabel))
	}

	hostSuffixZh := ""
	hostSuffixEn := ""
	if hostLabel != "" {
		hostSuffixZh = fmt.Sprintf("（%s）", html.EscapeString(hostLabel))
		hostSuffixEn = fmt.Sprintf(" (%s)", html.EscapeString(hostLabel))
	}
	siblingNote := ""
	if isStartorch {
		siblingNote = fmt.Sprintf(`<br><span style="display:inline-block;margin-top:4px;font-size:11px;color:#8e867c;">AI API 接口服务平台通知 · 与云主机管理平台（%s）账号及余额相互独立。<br>AI API service notice · Separate from cloud VM accounts and billing on %s.</span>`,
			cloudSiblingDomain, cloudSiblingDomain)
	}

	bodyHTML := formatEmailBodyFragment(rawContent)

	return fmt.Sprintf(`<!doctype html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width,initial-scale=1">
  <style>
    .st-body p { margin: 0 0 12px; }
    .st-body p:last-child { margin-bottom: 0; }
    .st-body a { color: #1d4e89; text-decoration: underline; word-break: break-all; }
    .st-body strong { color: #151c2c; }
    .st-body code { padding: 1px 6px; border-radius: 5px; background: #efeae0; font-family: ui-monospace, Consolas, monospace; font-size: 13px; color: #151c2c; }
  </style>
</head>
<body style="margin:0;padding:0;background-color:#f4f1ec;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,'PingFang SC','Hiragino Sans GB','Microsoft YaHei',sans-serif;color:#1d2230;-webkit-font-smoothing:antialiased;">
  <table role="presentation" width="100%%" cellpadding="0" cellspacing="0" border="0" style="width:100%%;background-color:#f4f1ec;padding:28px 14px;">
    <tr>
      <td align="center" style="padding:0;">
        <table role="presentation" width="600" cellpadding="0" cellspacing="0" border="0" style="max-width:600px;width:100%%;background-color:#ffffff;border:1px solid #e3ddd3;border-radius:16px;overflow:hidden;box-shadow:0 10px 28px rgba(21,28,44,0.08);">
          <tr>
            <td style="padding:26px 28px 24px;background-color:#151c2c;background-image:linear-gradient(135deg,#151c2c 0%%,#1f2a42 100%%);color:#f7f3eb;border-bottom:2px solid #d4943a;text-align:left;">
              <div style="font-size:12px;letter-spacing:0.06em;color:#e6cfa8;">%s</div>
              <div style="margin-top:12px;display:inline-block;padding:4px 12px;border-radius:999px;background-color:%s;color:#ffffff;font-size:11.5px;font-weight:600;letter-spacing:0.04em;">%s</div>
              <h1 style="margin:12px 0 0;font-size:20px;line-height:1.4;font-weight:700;color:#ffffff;">%s</h1>
            </td>
          </tr>
          <tr>
            <td style="padding:24px 28px;text-align:left;">
              <div class="st-body" style="padding:20px 22px;background-color:#faf8f4;border:1px solid #eae3d8;border-radius:12px;font-size:14px;line-height:1.75;color:#272d3b;word-break:break-word;">
                %s
              </div>%s%s
            </td>
          </tr>
          <tr>
            <td style="padding:16px 28px;background-color:#f8f5ef;border-top:1px solid #e9e2d7;font-size:11.5px;color:#736c63;text-align:center;line-height:1.7;">
              此邮件由 <strong style="color:#4a443d;">%s</strong>%s 自动发送，请勿直接回复。<br>
              Automated notification from <strong style="color:#4a443d;">%s</strong>%s. Please do not reply directly.%s
            </td>
          </tr>
        </table>
      </td>
    </tr>
  </table>
</body>
</html>`,
		html.EscapeString(eyebrow),
		meta.accent,
		html.EscapeString(meta.badge),
		html.EscapeString(cleanSubject),
		bodyHTML,
		spotlightBlock,
		ctaBlock,
		html.EscapeString(sysName),
		hostSuffixZh,
		html.EscapeString(sysName),
		hostSuffixEn,
		siblingNote,
	)
}
