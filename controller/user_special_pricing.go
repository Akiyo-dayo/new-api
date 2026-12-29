package controller

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/gin-gonic/gin"
)

const (
	SpecialPricingRiskFreeZero     = "free_zero"
	SpecialPricingRiskDeepDiscount = "deep_discount"
	SpecialPricingRiskAbovePublic  = "above_public"
	SpecialPricingRiskExpired      = "expired"
	SpecialPricingRiskExpiringSoon = "expiring_soon"

	specialPricingExpiringSoonWindowSec = 259200 // 72 hours
	specialPricingDeepDiscountThreshold = 0.5
	specialPricingAbovePublicThreshold  = 1.0001
)

var canonicalRiskFlagOrder = []string{
	SpecialPricingRiskFreeZero,
	SpecialPricingRiskDeepDiscount,
	SpecialPricingRiskAbovePublic,
	SpecialPricingRiskExpired,
	SpecialPricingRiskExpiringSoon,
}

type SpecialPricingGroupRule struct {
	Source                string   `json:"source"`
	TargetGroup           string   `json:"target_group"`
	PublicRatio           float64  `json:"public_ratio"`
	PublicRatioConfigured bool     `json:"public_ratio_configured"`
	EffectiveRatio        float64  `json:"effective_ratio"`
	DiscountRatio         *float64 `json:"discount_ratio"`
	RiskFlags             []string `json:"risk_flags"`
}

type SpecialPricingExtraGroup struct {
	Source      string `json:"source"`
	Group       string `json:"group"`
	Action      string `json:"action"`
	Description string `json:"description"`
}

type SpecialPricingModelRule struct {
	ModelName        string   `json:"model_name"`
	Mode             string   `json:"mode"`
	Value            float64  `json:"value"`
	Expr             string   `json:"expr"`
	IgnoreGroupRatio bool     `json:"ignore_group_ratio"`
	PublicSummary    string   `json:"public_summary"`
	PublicFixedPrice *float64 `json:"public_fixed_price"`
	EffectiveSummary string   `json:"effective_summary"`
	DiscountRatio    *float64 `json:"discount_ratio"`
	RiskFlags        []string `json:"risk_flags"`
}

type SpecialPricingUserItem struct {
	UserID             int                        `json:"user_id"`
	Username           string                     `json:"username"`
	DisplayName        string                     `json:"display_name"`
	Status             int                        `json:"status"`
	Group              string                     `json:"group"`
	IsSpecialUserGroup bool                       `json:"is_special_user_group"`
	UserGroupBaseRatio float64                    `json:"user_group_base_ratio"`
	UserGroupHasRatio  bool                       `json:"user_group_has_ratio"`
	Quota              int                        `json:"quota"`
	UsedQuota          int                        `json:"used_quota"`
	RequestCount       int                        `json:"request_count"`
	Remark             string                     `json:"remark"`
	OverrideNote       string                     `json:"override_note"`
	ExpiresAt          int64                      `json:"expires_at"`
	IsExpired          bool                       `json:"is_expired"`
	IsExpiringSoon     bool                       `json:"is_expiring_soon"`
	RiskFlags          []string                   `json:"risk_flags"`
	GroupRules         []SpecialPricingGroupRule  `json:"group_rules"`
	ExtraGroups        []SpecialPricingExtraGroup `json:"extra_groups"`
	ModelRules         []SpecialPricingModelRule  `json:"model_rules"`
}

type SpecialPricingOverviewSummary struct {
	TotalSpecialUsers       int   `json:"total_special_users"`
	PersonalOverrideUsers   int   `json:"personal_override_users"`
	SpecialGroupUsers       int   `json:"special_group_users"`
	FreeZeroUsers           int   `json:"free_zero_users"`
	DeepDiscountUsers       int   `json:"deep_discount_users"`
	ExpiredOrExpiringUsers  int   `json:"expired_or_expiring_users"`
	TotalUsedQuota          int64 `json:"total_used_quota"`
}

type SpecialPricingOverviewData struct {
	GeneratedAt int64                         `json:"generated_at"`
	Summary     SpecialPricingOverviewSummary `json:"summary"`
	Items       []SpecialPricingUserItem      `json:"items"`
}

// GetSpecialPricingOverview returns the unified admin risk ledger across all
// non-deleted users with a personal billing_override or a non-default user group.
func GetSpecialPricingOverview(c *gin.Context) {
	users, err := model.GetSpecialPricingUsers()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	overview := buildSpecialPricingOverviewForRole(users, time.Now().Unix(), c.GetInt("role"))
	common.ApiSuccess(c, overview)
}

func buildSpecialPricingOverview(users []*model.User, nowUnix int64) SpecialPricingOverviewData {
	return buildSpecialPricingOverviewForRole(users, nowUnix, common.RoleRootUser)
}

func buildSpecialPricingOverviewForRole(users []*model.User, nowUnix int64, viewerRole int) SpecialPricingOverviewData {
	groupRatioMap := ratio_setting.GetGroupRatioCopy()
	groupRatioSetting := ratio_setting.GetGroupRatioSetting()
	usableGroupDescMap := setting.GetUserUsableGroupsCopy()

	items := make([]SpecialPricingUserItem, 0, len(users))
	summary := SpecialPricingOverviewSummary{}

	for _, u := range users {
		if u == nil {
			continue
		}
		userGroup := strings.TrimSpace(u.Group)
		if userGroup == "" {
			userGroup = "default"
		}
		isSpecialUserGroup := userGroup != "default"

		userSetting := u.GetSetting()
		bo := userSetting.BillingOverride
		hasPersonalOverride := bo != nil && !bo.IsEmpty()

		if !isSpecialUserGroup && !hasPersonalOverride {
			continue
		}

		userGroupBaseRatio, userGroupHasRatio := groupRatioMap[userGroup]
		if !userGroupHasRatio {
			userGroupBaseRatio = 1.0
		}

		overrideNote := ""
		var expiresAt int64
		isExpired := false
		isExpiringSoon := false
		if hasPersonalOverride {
			overrideNote = bo.Note
			expiresAt = bo.ExpiresAt
			isExpired = bo.IsExpiredAt(nowUnix)
			isExpiringSoon = !isExpired && expiresAt > nowUnix && (expiresAt-nowUnix) <= specialPricingExpiringSoonWindowSec
		}

		groupRules := make([]SpecialPricingGroupRule, 0)
		extraGroups := make([]SpecialPricingExtraGroup, 0)
		modelRules := make([]SpecialPricingModelRule, 0)
		userRiskSet := make(map[string]bool)

		// 1) Non-default user group rules (remain active even when personal override expires)
		if isSpecialUserGroup {
			disc := roundRatio6(userGroupBaseRatio) // compared against 1.0 default baseline
			ruleRisks := evaluateActiveGroupRuleRisks(userGroupBaseRatio, 1.0, &disc)
			for _, f := range ruleRisks {
				userRiskSet[f] = true
			}
			groupRules = append(groupRules, SpecialPricingGroupRule{
				Source:                "user_group",
				TargetGroup:           userGroup,
				PublicRatio:           1.0,
				PublicRatioConfigured: userGroupHasRatio,
				EffectiveRatio:        userGroupBaseRatio,
				DiscountRatio:         &disc,
				RiskFlags:             ruleRisks,
			})

			if groupRatioSetting.GroupGroupRatio != nil {
				if ggrMap, ok := groupRatioSetting.GroupGroupRatio.Get(userGroup); ok && len(ggrMap) > 0 {
					targetGroups := make([]string, 0, len(ggrMap))
					for tg := range ggrMap {
						targetGroups = append(targetGroups, tg)
					}
					sort.Strings(targetGroups)
					for _, tg := range targetGroups {
						effRatio := ggrMap[tg]
						pubRatio, pubConfigured := groupRatioMap[tg]
						if !pubConfigured {
							pubRatio = 1.0
						}
						discPtr := computeDiscountRatioPtr(effRatio, pubRatio)
						ggrRisks := evaluateActiveGroupRuleRisks(effRatio, pubRatio, discPtr)
						for _, f := range ggrRisks {
							userRiskSet[f] = true
						}
						groupRules = append(groupRules, SpecialPricingGroupRule{
							Source:                "group_group_ratio",
							TargetGroup:           tg,
							PublicRatio:           pubRatio,
							PublicRatioConfigured: pubConfigured,
							EffectiveRatio:        effRatio,
							DiscountRatio:         discPtr,
							RiskFlags:             ggrRisks,
						})
					}
				}
			}

			if groupRatioSetting.GroupSpecialUsableGroup != nil {
				if specialUsable, ok := groupRatioSetting.GroupSpecialUsableGroup.Get(userGroup); ok && len(specialUsable) > 0 {
					rawKeys := make([]string, 0, len(specialUsable))
					for k := range specialUsable {
						rawKeys = append(rawKeys, k)
					}
					sort.Strings(rawKeys)
					for _, rawKey := range rawKeys {
						desc := specialUsable[rawKey]
						action := "add"
						groupName := rawKey
						if after, hasRemove := strings.CutPrefix(rawKey, "-:"); hasRemove {
							action = "remove"
							groupName = after
						} else if after, hasAdd := strings.CutPrefix(rawKey, "+:"); hasAdd {
							action = "add"
							groupName = after
						}
						extraGroups = append(extraGroups, SpecialPricingExtraGroup{
							Source:      "group_special_usable",
							Group:       groupName,
							Action:      action,
							Description: desc,
						})
					}
				}
			}
		}

		// 2) Personal override rules
		if hasPersonalOverride {
			if len(bo.GroupRatios) > 0 {
				targetGroups := make([]string, 0, len(bo.GroupRatios))
				for tg := range bo.GroupRatios {
					targetGroups = append(targetGroups, tg)
				}
				sort.Strings(targetGroups)
				for _, tg := range targetGroups {
					effRatio := bo.GroupRatios[tg]
					pubRatio, pubConfigured := groupRatioMap[tg]
					if !pubConfigured {
						pubRatio = 1.0
					}
					discPtr := computeDiscountRatioPtr(effRatio, pubRatio)
					var ruleRisks []string
					if isExpired {
						ruleRisks = []string{SpecialPricingRiskExpired}
					} else {
						ruleRisks = evaluateActiveGroupRuleRisks(effRatio, pubRatio, discPtr)
						for _, f := range ruleRisks {
							userRiskSet[f] = true
						}
					}
					groupRules = append(groupRules, SpecialPricingGroupRule{
						Source:                "personal_override",
						TargetGroup:           tg,
						PublicRatio:           pubRatio,
						PublicRatioConfigured: pubConfigured,
						EffectiveRatio:        effRatio,
						DiscountRatio:         discPtr,
						RiskFlags:             ruleRisks,
					})
				}
			}

			if len(bo.ExtraUsableGroups) > 0 {
				sortedExtra := make([]string, 0, len(bo.ExtraUsableGroups))
				seenExtra := make(map[string]struct{}, len(bo.ExtraUsableGroups))
				for _, rawG := range bo.ExtraUsableGroups {
					trimmed := strings.TrimSpace(rawG)
					if trimmed == "" {
						continue
					}
					if _, dup := seenExtra[trimmed]; dup {
						continue
					}
					seenExtra[trimmed] = struct{}{}
					sortedExtra = append(sortedExtra, trimmed)
				}
				sort.Strings(sortedExtra)
				for _, g := range sortedExtra {
					extraGroups = append(extraGroups, SpecialPricingExtraGroup{
						Source:      "personal_override",
						Group:       g,
						Action:      "add",
						Description: usableGroupDescMap[g],
					})
				}
			}

			if len(bo.ModelOverrides) > 0 {
				modelNames := make([]string, 0, len(bo.ModelOverrides))
				for m := range bo.ModelOverrides {
					modelNames = append(modelNames, m)
				}
				sort.Strings(modelNames)
				for _, modelName := range modelNames {
					ov := bo.ModelOverrides[modelName]
					modelRule := buildSpecialPricingModelRule(modelName, ov, isExpired)
					if !isExpired {
						for _, f := range modelRule.RiskFlags {
							userRiskSet[f] = true
						}
					}
					modelRules = append(modelRules, modelRule)
				}
			}
		}

		if isExpired {
			userRiskSet[SpecialPricingRiskExpired] = true
		}
		if isExpiringSoon {
			userRiskSet[SpecialPricingRiskExpiringSoon] = true
		}

		userRisks := orderedRiskFlags(userRiskSet)

		remark := u.Remark
		if viewerRole > 0 && !canManageTargetRole(viewerRole, u.Role) {
			remark = ""
			overrideNote = ""
		}

		item := SpecialPricingUserItem{
			UserID:             u.Id,
			Username:           u.Username,
			DisplayName:        u.DisplayName,
			Status:             u.Status,
			Group:              userGroup,
			IsSpecialUserGroup: isSpecialUserGroup,
			UserGroupBaseRatio: userGroupBaseRatio,
			UserGroupHasRatio:  userGroupHasRatio,
			Quota:              u.Quota,
			UsedQuota:          u.UsedQuota,
			RequestCount:       u.RequestCount,
			Remark:             remark,
			OverrideNote:       overrideNote,
			ExpiresAt:          expiresAt,
			IsExpired:          isExpired,
			IsExpiringSoon:     isExpiringSoon,
			RiskFlags:          userRisks,
			GroupRules:         groupRules,
			ExtraGroups:        extraGroups,
			ModelRules:         modelRules,
		}
		items = append(items, item)

		summary.TotalSpecialUsers++
		if hasPersonalOverride {
			summary.PersonalOverrideUsers++
		}
		if isSpecialUserGroup {
			summary.SpecialGroupUsers++
		}
		if userRiskSet[SpecialPricingRiskFreeZero] {
			summary.FreeZeroUsers++
		}
		if userRiskSet[SpecialPricingRiskDeepDiscount] {
			summary.DeepDiscountUsers++
		}
		if isExpired || isExpiringSoon {
			summary.ExpiredOrExpiringUsers++
		}
		summary.TotalUsedQuota += int64(u.UsedQuota)
	}

	sort.Slice(items, func(i, j int) bool {
		pi := specialPricingUserPriority(items[i])
		pj := specialPricingUserPriority(items[j])
		if pi != pj {
			return pi > pj
		}
		if items[i].UsedQuota != items[j].UsedQuota {
			return items[i].UsedQuota > items[j].UsedQuota
		}
		return items[i].UserID < items[j].UserID
	})

	return SpecialPricingOverviewData{
		GeneratedAt: nowUnix,
		Summary:     summary,
		Items:       items,
	}
}

func buildSpecialPricingModelRule(modelName string, ov dto.UserModelBillingOverride, isExpired bool) SpecialPricingModelRule {
	pubFixedPrice, pubSummary := resolvePublicModelPricingBaseline(modelName)

	ignoreGroupRatio := ov.IgnoreGroupRatio
	effectiveSummary := "custom expr"
	var discountRatio *float64
	exprLiteralFixed, hasExprLiteralFixed := 0.0, false

	switch ov.Mode {
	case dto.UserModelOverrideFixedPrice:
		ignoreGroupRatio = true
		effectiveSummary = formatUSDPerCall(ov.Value)
		if pubFixedPrice != nil {
			discountRatio = computeDiscountRatioPtr(ov.Value, *pubFixedPrice)
		}
	case dto.UserModelOverrideMultiplier:
		ignoreGroupRatio = false
		effectiveSummary = formatCompactNumber(ov.Value) + "x"
		d := roundRatio6(ov.Value)
		discountRatio = &d
	case dto.UserModelOverrideExpr:
		effectiveSummary = "custom expr"
		if fixedVal, ok := extractLiteralFixedPriceFromExpr(ov.Expr); ok {
			exprLiteralFixed = fixedVal
			hasExprLiteralFixed = true
			if pubFixedPrice != nil {
				discountRatio = computeDiscountRatioPtr(fixedVal, *pubFixedPrice)
			}
		}
	}

	var riskFlags []string
	if isExpired {
		riskFlags = []string{SpecialPricingRiskExpired}
	} else {
		riskSet := make(map[string]bool)
		isZero := (ov.Mode == dto.UserModelOverrideFixedPrice && ov.Value == 0) ||
			(ov.Mode == dto.UserModelOverrideMultiplier && ov.Value == 0) ||
			(ov.Mode == dto.UserModelOverrideExpr && ((hasExprLiteralFixed && exprLiteralFixed == 0) || isAlwaysZeroOverrideExpr(ov.Expr)))
		if isZero {
			riskSet[SpecialPricingRiskFreeZero] = true
		} else {
			if discountRatio != nil && *discountRatio > 0 && *discountRatio < specialPricingDeepDiscountThreshold {
				riskSet[SpecialPricingRiskDeepDiscount] = true
			}
			if discountRatio != nil && *discountRatio > specialPricingAbovePublicThreshold {
				riskSet[SpecialPricingRiskAbovePublic] = true
			}
		}
		riskFlags = orderedRiskFlags(riskSet)
	}

	return SpecialPricingModelRule{
		ModelName:        modelName,
		Mode:             ov.Mode,
		Value:            ov.Value,
		Expr:             ov.Expr,
		IgnoreGroupRatio: ignoreGroupRatio,
		PublicSummary:    pubSummary,
		PublicFixedPrice: pubFixedPrice,
		EffectiveSummary: effectiveSummary,
		DiscountRatio:    discountRatio,
		RiskFlags:        riskFlags,
	}
}

func resolvePublicModelPricingBaseline(modelName string) (*float64, string) {
	candidates := publicModelPricingCandidates(modelName)
	for _, candidate := range candidates {
		if fp, summary, ok := lookupSingleModelPublicPricing(candidate); ok {
			return fp, summary
		}
	}
	return nil, "unconfigured"
}

func publicModelPricingCandidates(origin string) []string {
	candidates := []string{origin}
	if !reasoning.ParseModelModifiers(origin).HasModifiers() {
		candidates = append(candidates, ratio_setting.FormatMatchingModelName(origin))
	}
	candidates = append(candidates, hostreasoning.CanonicalBillingModelNames(origin)...)
	base := hostreasoning.BaseModelName(origin)
	if deepSeekBase, _, _, ok := reasoning.ParseDeepSeekV4ThinkingSuffix(base); ok && !model_setting.ShouldPreserveThinkingSuffix(base) {
		candidates = append(candidates, deepSeekBase)
	}
	candidates = append(candidates, base)

	seen := make(map[string]struct{}, len(candidates))
	unique := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if _, exists := seen[c]; exists {
			continue
		}
		seen[c] = struct{}{}
		unique = append(unique, c)
	}
	return unique
}

func lookupSingleModelPublicPricing(name string) (*float64, string, bool) {
	formatted := ratio_setting.FormatMatchingModelName(name)
	for _, key := range []string{name, formatted} {
		if key == "" {
			continue
		}
		if billing_setting.GetBillingMode(key) == billing_setting.BillingModeTieredExpr {
			if exprStr, ok := billing_setting.GetBillingExpr(key); ok && strings.TrimSpace(exprStr) != "" {
				if fixedPrice, isFixedLiteral := extractLiteralFixedPriceFromExpr(exprStr); isFixedLiteral {
					return &fixedPrice, formatUSDPerCall(fixedPrice), true
				}
				return nil, "tiered_expr", true
			}
		}
		if providers := jsplugin.DefaultRegistry.Generation().PluginsByModel(key); len(providers) > 0 {
			var pluginExprs []string
			for _, p := range providers {
				if p == nil {
					continue
				}
				if exprStr, found := billing_setting.GetPluginBillingExpr(p.Meta.Key, key); found && strings.TrimSpace(exprStr) != "" {
					pluginExprs = append(pluginExprs, exprStr)
				}
			}
			if len(pluginExprs) == 1 {
				if fixedPrice, isFixedLiteral := extractLiteralFixedPriceFromExpr(pluginExprs[0]); isFixedLiteral {
					return &fixedPrice, formatUSDPerCall(fixedPrice), true
				}
			}
			if len(pluginExprs) > 0 {
				return nil, "tiered_expr", true
			}
		}
	}
	if price, hasPrice := ratio_setting.GetModelPrice(formatted, false); hasPrice {
		return &price, formatUSDPerCall(price), true
	}
	if ratio_setting.HasConfiguredModelRatio(formatted) {
		ratio, _, _ := ratio_setting.GetModelRatio(formatted)
		return nil, fmt.Sprintf("ratio %sx", formatCompactNumber(ratio)), true
	}
	return nil, "", false
}

func isAlwaysZeroOverrideExpr(exprStr string) bool {
	trimmed := strings.TrimSpace(exprStr)
	if trimmed == "" {
		return false
	}
	if billingexpr.IsAlwaysZeroFixedPricing(trimmed) {
		return true
	}
	usedVars := billingexpr.UsedVars(trimmed)
	if usedVars == nil || usedVars["param"] || usedVars["header"] || usedVars["u"] {
		return false
	}
	one := 1
	probes := []billingexpr.TokenParams{
		{P: 1000, C: 1000, Len: 1000, CR: 100, CC: 100, CC1h: 100, CC12h: 100, Img: 100, ImgCR: 100, ImgO: 100, AI: 100, AO: 100},
		{P: 500_000, C: 500_000, Len: 500_000, CR: 50_000, CC: 50_000, CC1h: 50_000, CC12h: 50_000, Img: 50_000, ImgCR: 50_000, ImgO: 50_000, AI: 50_000, AO: 50_000},
	}
	for _, probe := range probes {
		cost, _, err := billingexpr.RunExprWithRequest(trimmed, probe, billingexpr.RequestInput{ImageCount: &one})
		if err != nil || cost != 0 {
			return false
		}
	}
	return true
}

// extractLiteralFixedPriceFromExpr extracts <num> when a tiered_expr is an
// unconditional literal fixed-price expression such as `tier("default", fixed(0.03))`,
// `v1:tier("default", fixed(0.03))`, `fixed(0.03)`, or `tier("default", fixed(0.03)) * image_count`.
func extractLiteralFixedPriceFromExpr(exprStr string) (float64, bool) {
	trimmed := strings.TrimSpace(exprStr)
	if trimmed == "" {
		return 0, false
	}
	_, body := billingexpr.ParseExprVersion(trimmed)
	tree, err := parser.Parse(body)
	if err != nil || tree == nil || tree.Node == nil {
		return 0, false
	}
	return extractLiteralFixedFromAST(tree.Node)
}

func extractLiteralFixedFromAST(node ast.Node) (float64, bool) {
	switch n := node.(type) {
	case *ast.BinaryNode:
		if n.Operator == "*" {
			if id, ok := n.Right.(*ast.IdentifierNode); ok && id.Value == "image_count" {
				return extractLiteralFixedFromAST(n.Left)
			}
			if id, ok := n.Left.(*ast.IdentifierNode); ok && id.Value == "image_count" {
				return extractLiteralFixedFromAST(n.Right)
			}
		}
	case *ast.CallNode:
		callee, ok := n.Callee.(*ast.IdentifierNode)
		if !ok {
			return 0, false
		}
		if callee.Value == "fixed" && len(n.Arguments) == 1 {
			return astNonNegativeLiteralNumber(n.Arguments[0])
		}
		if callee.Value == "tier" && len(n.Arguments) == 2 {
			return extractLiteralFixedFromAST(n.Arguments[1])
		}
	}
	return 0, false
}

func astNonNegativeLiteralNumber(node ast.Node) (float64, bool) {
	switch v := node.(type) {
	case *ast.IntegerNode:
		val := float64(v.Value)
		return val, val >= 0 && !math.IsNaN(val) && !math.IsInf(val, 0)
	case *ast.FloatNode:
		return v.Value, v.Value >= 0 && !math.IsNaN(v.Value) && !math.IsInf(v.Value, 0)
	case *ast.UnaryNode:
		if v.Operator == "+" {
			return astNonNegativeLiteralNumber(v.Node)
		}
	}
	return 0, false
}

func evaluateActiveGroupRuleRisks(effectiveRatio, publicRatio float64, discountRatio *float64) []string {
	riskSet := make(map[string]bool)
	if effectiveRatio == 0 {
		riskSet[SpecialPricingRiskFreeZero] = true
	} else {
		if (discountRatio != nil && *discountRatio > 0 && *discountRatio < specialPricingDeepDiscountThreshold) ||
			(publicRatio >= 1.0 && effectiveRatio > 0 && effectiveRatio < specialPricingDeepDiscountThreshold) {
			riskSet[SpecialPricingRiskDeepDiscount] = true
		}
		if discountRatio != nil && *discountRatio > specialPricingAbovePublicThreshold {
			riskSet[SpecialPricingRiskAbovePublic] = true
		}
	}
	return orderedRiskFlags(riskSet)
}

func computeDiscountRatioPtr(effective, public float64) *float64 {
	if public > 0 {
		d := roundRatio6(effective / public)
		return &d
	}
	if public == 0 && effective == 0 {
		d := 1.0
		return &d
	}
	return nil
}

func roundRatio6(v float64) float64 {
	if v == 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	rounded := math.Round(v*1_000_000) / 1_000_000
	if rounded == 0 {
		return 0
	}
	return rounded
}

func formatCompactNumber(v float64) string {
	if v == 0 {
		return "0"
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func formatUSDPerCall(v float64) string {
	return "$" + formatCompactNumber(v) + " / call"
}

func orderedRiskFlags(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for _, flag := range canonicalRiskFlagOrder {
		if set[flag] {
			out = append(out, flag)
		}
	}
	return out
}

func specialPricingUserPriority(item SpecialPricingUserItem) int {
	score := 0
	for _, flag := range item.RiskFlags {
		switch flag {
		case SpecialPricingRiskFreeZero:
			score += 64
		case SpecialPricingRiskDeepDiscount:
			score += 32
		case SpecialPricingRiskExpiringSoon:
			score += 16
		case SpecialPricingRiskExpired:
			score += 8
		case SpecialPricingRiskAbovePublic:
			score += 4
		}
	}
	return score
}
