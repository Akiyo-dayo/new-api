package common

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRenderBrandedEmailHTML_VerificationSpotlightAndPreservesMarkup(t *testing.T) {
	origName := SystemName
	origMap := OptionMap
	t.Cleanup(func() {
		SystemName = origName
		OptionMapRWMutex.Lock()
		OptionMap = origMap
		OptionMapRWMutex.Unlock()
	})

	SystemName = "星炬学院"
	OptionMapRWMutex.Lock()
	OptionMap = map[string]string{"ServerAddress": "https://newapi.akiyo.fun"}
	OptionMapRWMutex.Unlock()

	raw := "<p>您好，感谢您注册星炬学院。</p><p>您的邮箱验证码为：<strong>849261</strong></p>"
	out := RenderBrandedEmailHTML("星炬学院邮箱验证", raw)

	require.True(t, strings.HasPrefix(out, "<!doctype html>"))
	require.Contains(t, out, raw)
	require.Contains(t, out, "邮箱验证 / VERIFICATION")
	require.Contains(t, out, "849261")
	require.Contains(t, out, "VERIFICATION CODE")
	require.Contains(t, out, "Startorch Academy")
	require.Contains(t, out, "newapi.akiyo.fun")
	require.Contains(t, out, "cloud.akiyo.fun")
}

func TestRenderBrandedEmailHTML_PasswordResetCTA(t *testing.T) {
	raw := `<p>Click to reset:</p><p><a href="https://newapi.akiyo.fun/user/reset?email=a@b.com&amp;token=tok123">Reset</a></p>`
	out := RenderBrandedEmailHTML("密码重置 / Password Reset", raw)

	require.Contains(t, out, "安全重置 / PASSWORD RESET")
	require.Contains(t, out, "重置密码 / Reset Password")
	require.Contains(t, out, "https://newapi.akiyo.fun/user/reset?email=a@b.com&amp;token=tok123")
}

func TestRenderBrandedEmailHTML_PlainTextEscaped(t *testing.T) {
	out := RenderBrandedEmailHTML("额度告警", "剩余额度不足 <script>alert(1)</script>\n\n请及时充值")

	require.Contains(t, out, "额度提醒 / QUOTA NOTICE")
	require.NotContains(t, out, "<script>")
	require.Contains(t, out, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestRenderBrandedEmailHTML_PassthroughFullDocument(t *testing.T) {
	doc := "<!DOCTYPE html><html><body>custom</body></html>"
	require.Equal(t, doc, RenderBrandedEmailHTML("Custom", doc))
}

func TestFormatMIMEHeaderPhrase(t *testing.T) {
	require.Equal(t, "Starlight", formatMIMEHeaderPhrase("Starlight"))
	encoded := formatMIMEHeaderPhrase("星炬学院")
	require.True(t, strings.HasPrefix(encoded, "=?UTF-8?B?"))
	require.True(t, strings.HasSuffix(encoded, "?="))
}

func TestRenderBrandedEmailHTML_QuotaWalletCTA(t *testing.T) {
	raw := `<p>您的额度即将用尽</p><p><a href="https://newapi.akiyo.fun/wallet">https://newapi.akiyo.fun/wallet</a></p>`
	out := RenderBrandedEmailHTML("您的额度即将用尽 / Quota Running Low", raw)

	require.Contains(t, out, "额度提醒 / QUOTA NOTICE")
	require.Contains(t, out, "立即前往充值 / Top Up Now")
	require.Contains(t, out, "https://newapi.akiyo.fun/wallet")
}

func TestRenderBrandedEmailHTML_InlineSpotlightDoesNotDuplicateAndMatchesZhTW(t *testing.T) {
	raw := `<table data-st-spotlight="1"><tr><td><div>849261</div></td></tr></table>`
	out := RenderBrandedEmailHTML("星炬學院 — 註冊電子郵件驗證 / Email Verification", raw)

	require.Contains(t, out, "邮箱验证 / VERIFICATION")
	require.Equal(t, 1, strings.Count(out, "849261"))
	require.Equal(t, 1, strings.Count(out, `data-st-spotlight="1"`))
}
