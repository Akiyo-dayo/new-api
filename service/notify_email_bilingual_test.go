package service

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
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
