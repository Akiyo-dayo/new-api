package service

import (
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/stretchr/testify/require"
)

func TestTrimQuotaDisplay(t *testing.T) {
	require.Equal(t, "$1.50", trimQuotaDisplay("$1.500000"))
	require.Equal(t, "$0.00", trimQuotaDisplay("$0.000000"))
	require.Equal(t, "¥12.345", trimQuotaDisplay("¥12.345000"))
	require.Equal(t, "$9.9", trimQuotaDisplay("$9.9"))
	require.Equal(t, "100 pts", trimQuotaDisplay("100 pts"))
}

func TestBuildQuotaNotifyEmailHTML(t *testing.T) {
	htmlOut := buildQuotaNotifyEmailHTML(false, "$1.850000", "$5.000000", "https://newapi.akiyo.fun/wallet")
	require.Contains(t, htmlOut, "中文通知")
	require.Contains(t, htmlOut, "English Notice")
	require.Contains(t, htmlOut, "$1.85")
	require.Contains(t, htmlOut, "$5.00")
	require.Contains(t, htmlOut, "https://newapi.akiyo.fun/wallet")
	require.NotContains(t, htmlOut, "$1.850000")

	subOut := buildQuotaNotifyEmailHTML(true, "¥2.000000", "¥10.000000", "https://newapi.akiyo.fun/wallet")
	require.Contains(t, subOut, "SUBSCRIPTION REMAINING")
	require.Contains(t, subOut, "¥2.00")
}

func TestTranslateSecurityEventZhAndHTML(t *testing.T) {
	require.Equal(t, "账号登录密码已修改", translateSecurityEventZh("Password updated"))
	require.Equal(t, "已绑定第三方登录账号：GitHub", translateSecurityEventZh("Login account linked: GitHub"))
	out := buildAccountSecurityEmailHTML("Password updated")
	require.Contains(t, out, "账号登录密码已修改")
	require.Contains(t, out, "Password updated")

	xss := buildAccountSecurityEmailHTML("<script>alert(1)</script>")
	require.NotContains(t, xss, "<script>")
	require.Contains(t, xss, "&lt;script&gt;")
}

func TestBuildAccountSecurityEmailHTMLFromI18n(t *testing.T) {
	require.NoError(t, i18n.Init())

	out := buildAccountSecurityEmailHTMLFromI18n("zh-TW", i18n.MsgSecurityEventLoginLinked, map[string]any{"Provider": "<b>Corp</b>"})
	require.Contains(t, out, "中文通知")
	require.Contains(t, out, "English Notice")
	require.Contains(t, out, "您的帳戶安全設定有變動：已綁定登入帳號 &lt;b&gt;Corp&lt;/b&gt;。")
	require.Contains(t, out, "Your account security settings have changed: Login account linked: &lt;b&gt;Corp&lt;/b&gt;.")
	require.NotContains(t, out, "<b>Corp</b>")
}

func TestBuildEmailBindingCodeHTML(t *testing.T) {
	orig := common.SystemName
	common.SystemName = "星炬学院"
	t.Cleanup(func() { common.SystemName = orig })

	newOut := buildEmailBindingCodeHTML("123456", false)
	require.Contains(t, newOut, "<strong>123456</strong>")
	require.Contains(t, newOut, "绑定到您的星炬学院账号")
	require.Contains(t, newOut, "confirm linking")

	oldOut := buildEmailBindingCodeHTML("654321", true)
	require.Contains(t, oldOut, "<strong>654321</strong>")
	require.Contains(t, oldOut, "更换您账号当前绑定邮箱")
	require.Contains(t, oldOut, "replacing your current address")
}

func TestBuildEmailBindingCodeHTMLFromI18n(t *testing.T) {
	require.NoError(t, i18n.Init())

	newOut := buildEmailBindingCodeHTMLFromI18n("zhCN", "123456", false, 10)
	require.Contains(t, newOut, "中文通知")
	require.Contains(t, newOut, "English Notice")
	require.Contains(t, newOut, "<strong>123456</strong>")
	require.Contains(t, newOut, "请确认将此邮箱地址绑定到您的账户。")
	require.Contains(t, newOut, "Confirm linking this email address to your account.")

	oldOut := buildEmailBindingCodeHTMLFromI18n("zhCN", "654321", true, 10)
	require.Contains(t, oldOut, "<strong>654321</strong>")
	require.Contains(t, oldOut, "您的账户正在申请更换邮箱地址，请确认替换当前邮箱。")
	require.Contains(t, oldOut, "Confirm replacing your current address.")
}

func TestBuildRegistrationVerificationEmail(t *testing.T) {
	orig := common.SystemName
	common.SystemName = "星炬学院"
	t.Cleanup(func() { common.SystemName = orig })

	subject, body := BuildRegistrationVerificationEmail("zh-CN", "849261", 10)
	require.Equal(t, "星炬学院 — 注册邮箱验证 / Email Verification", subject)
	require.Contains(t, body, `data-st-spotlight="1"`)
	require.Contains(t, body, "849261")
	require.Contains(t, body, "欢迎注册")
	require.Contains(t, body, "Startorch Academy")

	rendered := common.RenderBrandedEmailHTML(subject, body)
	require.Contains(t, rendered, "邮箱验证 / VERIFICATION")
	require.Equal(t, 1, strings.Count(rendered, "849261"))
	require.Equal(t, 1, strings.Count(rendered, "VERIFICATION CODE"))

	twSubject, twBody := BuildRegistrationVerificationEmail("zh-TW", "135790", 5)
	require.Contains(t, twSubject, "註冊電子郵件驗證")
	require.Contains(t, twBody, "歡迎註冊")
	require.Contains(t, twBody, "5 分鐘")
}

func TestBuildPasswordResetEmail(t *testing.T) {
	orig := common.SystemName
	common.SystemName = "星炬学院"
	t.Cleanup(func() { common.SystemName = orig })

	link := "https://newapi.akiyo.fun/user/reset?email=test%40example.com&token=abcdef1234"
	subject, body := BuildPasswordResetEmail("zh-CN", link, 10)
	require.Equal(t, "星炬学院 — 密码重置 / Password Reset", subject)
	require.Contains(t, body, link)
	require.Contains(t, body, "English Notice")

	rendered := common.RenderBrandedEmailHTML(subject, body)
	require.Contains(t, rendered, "安全重置 / PASSWORD RESET")
	require.Contains(t, rendered, "重置密码 / Reset Password")
}
