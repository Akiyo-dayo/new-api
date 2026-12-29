package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserBillingOverrideHelpersAndJSON(t *testing.T) {
	var nilOverride *UserBillingOverride
	assert.True(t, nilOverride.IsEmpty())
	assert.Nil(t, nilOverride.Clone())
	_, ok := nilOverride.ResolveModelOverride("gpt-4o", "gpt-4o")
	assert.False(t, ok)

	emptyOverride := &UserBillingOverride{}
	assert.True(t, emptyOverride.IsEmpty())

	orig := &UserBillingOverride{
		Note:              "Nero下游合作价",
		ExpiresAt:         4102444800, // 2100-01-01
		ExtraUsableGroups: []string{"hidden-group-a"},
		GroupRatios: map[string]float64{
			"Akiyo自营AIStudio-按量": 0.27,
		},
		ModelOverrides: map[string]UserModelBillingOverride{
			"gemini-4-neon@Akiyo-AIS": {
				Mode:  UserModelOverrideFixedPrice,
				Value: 0.025,
			},
			"free-model": {
				Mode:  UserModelOverrideFixedPrice,
				Value: 0,
			},
			"custom-expr": {
				Mode:             UserModelOverrideExpr,
				Expr:             `tier("vip", p * 2 + c * 10)`,
				IgnoreGroupRatio: true,
			},
		},
	}
	assert.False(t, orig.IsEmpty())
	assert.False(t, orig.IsExpiredAt(1800000000))
	assert.True(t, orig.IsEffectiveAt(1800000000))
	assert.True(t, orig.IsExpiredAt(4102444800))
	assert.False(t, orig.IsEffectiveAt(4102444800))

	// Note/ExpiresAt alone without rules still counts as IsEmpty() == true and IsEffective() == false
	noteOnly := &UserBillingOverride{Note: "ghost memo", ExpiresAt: 4102444800}
	assert.True(t, noteOnly.IsEmpty())
	assert.False(t, noteOnly.IsEffective())

	// Clone must deep-copy all slices and maps
	cloned := orig.Clone()
	require.NotNil(t, cloned)
	assert.Equal(t, orig, cloned)
	cloned.ExtraUsableGroups[0] = "mutated"
	cloned.GroupRatios["Akiyo自营AIStudio-按量"] = 0.99
	cloned.ModelOverrides["gemini-4-neon@Akiyo-AIS"] = UserModelBillingOverride{Mode: UserModelOverrideMultiplier, Value: 2}
	assert.Equal(t, "hidden-group-a", orig.ExtraUsableGroups[0])
	assert.Equal(t, 0.27, orig.GroupRatios["Akiyo自营AIStudio-按量"])
	assert.Equal(t, 0.025, orig.ModelOverrides["gemini-4-neon@Akiyo-AIS"].Value)

	// ResolveModelOverride checks billingModelName first, then originModelName
	orig.ModelOverrides["base-model"] = UserModelBillingOverride{Mode: UserModelOverrideMultiplier, Value: 0.8}
	orig.ModelOverrides["base-model@thinking:high"] = UserModelBillingOverride{Mode: UserModelOverrideFixedPrice, Value: 0.05}

	ov, found := orig.ResolveModelOverride("base-model", "base-model@thinking:high")
	require.True(t, found)
	assert.Equal(t, UserModelOverrideMultiplier, ov.Mode)
	assert.Equal(t, 0.8, ov.Value)

	ovOriginOnly, found := orig.ResolveModelOverride("unmatched-billing-name", "base-model@thinking:high")
	require.True(t, found)
	assert.Equal(t, UserModelOverrideFixedPrice, ovOriginOnly.Mode)
	assert.Equal(t, 0.05, ovOriginOnly.Value)

	// SyntheticFixedBillingExpr avoids scientific notation
	assert.Equal(t, `tier("user_override", fixed(0.025))`, SyntheticFixedBillingExpr(0.025))
	assert.Equal(t, `tier("user_override", fixed(0.000001))`, SyntheticFixedBillingExpr(1e-6))
	assert.Equal(t, `tier("user_override", fixed(0))`, SyntheticFixedBillingExpr(0))

	// JSON round-trip preserves "value":0 on fixed_price while omitting "value" on expr
	rawJSON, err := json.Marshal(UserSetting{BillingOverride: orig})
	require.NoError(t, err)
	jsonStr := string(rawJSON)
	assert.Contains(t, jsonStr, `"free-model":{"mode":"fixed_price","value":0}`)
	assert.Contains(t, jsonStr, `"custom-expr":{"mode":"expr","expr":"tier(\"vip\", p * 2 + c * 10)","ignore_group_ratio":true}`)

	var decoded UserSetting
	require.NoError(t, json.Unmarshal(rawJSON, &decoded))
	assert.Equal(t, orig, decoded.BillingOverride)

	// Expired override returns false on ResolveModelOverrideAt / ResolveModelOverride
	_, foundWhenExpired := orig.ResolveModelOverrideAt("base-model", "base-model@thinking:high", 4102444800)
	assert.False(t, foundWhenExpired)
	expiredCopy := orig.Clone()
	expiredCopy.ExpiresAt = 1
	assert.False(t, expiredCopy.IsEffective())
	_, foundRuntime := expiredCopy.ResolveModelOverride("base-model", "base-model@thinking:high")
	assert.False(t, foundRuntime)

	// SanitizeUserSettingForSelf strips billing_override.note while preserving expires_at, rules, and sibling fields
	sanitized := SanitizeUserSettingForSelf(jsonStr)
	assert.NotContains(t, sanitized, "Nero下游合作价")
	assert.NotContains(t, sanitized, `"note"`)
	var sanitizedDecoded UserSetting
	require.NoError(t, json.Unmarshal([]byte(sanitized), &sanitizedDecoded))
	require.NotNil(t, sanitizedDecoded.BillingOverride)
	assert.Equal(t, "", sanitizedDecoded.BillingOverride.Note)
	assert.Equal(t, orig.ExpiresAt, sanitizedDecoded.BillingOverride.ExpiresAt)
	assert.Equal(t, orig.GroupRatios, sanitizedDecoded.BillingOverride.GroupRatios)
	assert.Equal(t, orig.ModelOverrides, sanitizedDecoded.BillingOverride.ModelOverrides)

	// Case-insensitive "Note" / "Billing_Override" keys must also be stripped
	mixedCase := `{"language":"zh","Billing_Override":{"Note":"Secret Memo","NOTE":"Secret 2","expires_at":1900000000,"group_ratios":{"vip":0.5}}}`
	sanitizedMixed := SanitizeUserSettingForSelf(mixedCase)
	assert.NotContains(t, sanitizedMixed, "Secret Memo")
	assert.NotContains(t, sanitizedMixed, "Secret 2")
	var decodedMixed UserSetting
	require.NoError(t, json.Unmarshal([]byte(sanitizedMixed), &decodedMixed))
	require.NotNil(t, decodedMixed.BillingOverride)
	assert.Equal(t, "", decodedMixed.BillingOverride.Note)
	assert.Equal(t, int64(1900000000), decodedMixed.BillingOverride.ExpiresAt)
}
