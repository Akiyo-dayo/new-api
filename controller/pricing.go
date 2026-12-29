package controller

import (
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func filterPricingByUsableGroups(pricing []model.Pricing, usableGroup map[string]string) []model.Pricing {
	if len(pricing) == 0 || len(usableGroup) == 0 {
		return []model.Pricing{}
	}

	filtered := make([]model.Pricing, 0, len(pricing))
	for _, item := range pricing {
		// The pricing cache is shared by all viewers.
		groups := make([]string, 0, len(item.EnableGroup))
		for _, group := range item.EnableGroup {
			if _, ok := usableGroup[group]; ok || group == "all" {
				groups = append(groups, group)
			}
		}
		if len(groups) > 0 {
			item.EnableGroup = groups
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func filterModelStatsByPricing(stats map[string]service.ModelSquareStat, pricing []model.Pricing) map[string]service.ModelSquareStat {
	filtered := make(map[string]service.ModelSquareStat, len(pricing))
	for _, item := range pricing {
		if stat, ok := stats[item.ModelName]; ok {
			filtered[item.ModelName] = stat
		}
	}
	return filtered
}

func applyUserModelOverridesToPricing(pricing []model.Pricing, override *dto.UserBillingOverride) []model.Pricing {
	if !override.IsEffective() || len(override.ModelOverrides) == 0 || len(pricing) == 0 {
		return pricing
	}
	for i := range pricing {
		ov, ok := override.ModelOverrides[pricing[i].ModelName]
		if !ok {
			continue
		}
		ovCopy := ov
		switch ov.Mode {
		case dto.UserModelOverrideFixedPrice:
			pricing[i].QuotaType = 1
			pricing[i].ModelPrice = ov.Value
			pricing[i].BillingMode = "tiered_expr"
			pricing[i].BillingExpr = dto.SyntheticFixedBillingExpr(ov.Value)
			pricing[i].BillingPluginVariants = nil
			pricing[i].OrdinaryPricing = false
			pricing[i].PriceConfigured = true
			pricing[i].UserOverride = &ovCopy
		case dto.UserModelOverrideExpr:
			pricing[i].BillingMode = "tiered_expr"
			pricing[i].BillingExpr = ov.Expr
			pricing[i].BillingPluginVariants = nil
			pricing[i].OrdinaryPricing = false
			pricing[i].PriceConfigured = true
			pricing[i].UserOverride = &ovCopy
		case dto.UserModelOverrideMultiplier:
			if len(pricing[i].BillingPluginVariants) > 0 {
				clonedVariants := make([]model.PricingPluginVariant, len(pricing[i].BillingPluginVariants))
				copy(clonedVariants, pricing[i].BillingPluginVariants)
				for j := range clonedVariants {
					if clonedVariants[j].BillingMode == "tiered_expr" && clonedVariants[j].BillingExpr != "" {
						if scaledVariantExpr, err := billingexpr.ScaleExprByMultiplier(clonedVariants[j].BillingExpr, ov.Value); err == nil {
							clonedVariants[j].BillingExpr = scaledVariantExpr
						}
					}
				}
				pricing[i].BillingPluginVariants = clonedVariants
			}
			if pricing[i].BillingMode == "tiered_expr" && pricing[i].BillingExpr != "" {
				if scaledExpr, err := billingexpr.ScaleExprByMultiplier(pricing[i].BillingExpr, ov.Value); err == nil {
					pricing[i].BillingExpr = scaledExpr
				}
			} else if pricing[i].QuotaType == 1 {
				pricing[i].ModelPrice *= ov.Value
			} else {
				pricing[i].ModelRatio *= ov.Value
			}
			pricing[i].UserOverride = &ovCopy
		}
	}
	return pricing
}

func GetPricing(c *gin.Context) {
	userGroup := common.GetContextKeyString(c, constant.ContextKeyUserGroup)
	if userGroup == "" {
		if id := c.GetInt("id"); id > 0 && model.DB != nil {
			if userCache, err := model.GetUserCache(id); err == nil && userCache != nil {
				userGroup = userCache.Group
			}
		}
	}
	userSetting := service.GetContextUserSetting(c)
	usableGroup := service.GetUserUsableGroupsWithSetting(userGroup, userSetting)
	pricing := filterPricingByUsableGroups(model.GetPricing(), usableGroup)
	pricing = applyUserModelOverridesToPricing(pricing, userSetting.BillingOverride)
	groupRatio := ratio_setting.GetGroupRatioCopy()
	for group := range groupRatio {
		if _, ok := usableGroup[group]; !ok {
			delete(groupRatio, group)
			continue
		}
		if userGroup != "" {
			if ratio, ok := ratio_setting.GetGroupGroupRatio(userGroup, group); ok {
				groupRatio[group] = ratio
			}
		}
	}
	if userSetting.BillingOverride.IsEffective() {
		for group, ratio := range userSetting.BillingOverride.GroupRatios {
			if _, ok := usableGroup[group]; ok {
				groupRatio[group] = ratio
			}
		}
	}

	c.JSON(200, gin.H{
		"success":            true,
		"data":               pricing,
		"vendors":            model.GetVendors(),
		"group_ratio":        groupRatio,
		"usable_group":       usableGroup,
		"supported_endpoint": model.GetSupportedEndpointMap(),
		"auto_groups":        service.GetUserAutoGroupWithSetting(userGroup, userSetting),
		"group_display":      service.ResolveGroupDisplay(groupRatio),
		"model_stats":        filterModelStatsByPricing(service.GetModelSquareStats(), pricing),
		"rate_limit":         service.ResolveRateLimitDisplay(usableGroup),
		"model_order":        service.BuildModelSquareOrder(pricing),
		"pricing_version":    "a42d372ccf0b5dd13ecf71203521f9d2",
	})
}

type modelSquareUsage struct {
	ModelName  string `json:"model_name"`
	Icon       string `json:"icon,omitempty"`
	VendorName string `json:"vendor_name,omitempty"`
	VendorIcon string `json:"vendor_icon,omitempty"`
	Requests   int64  `json:"requests"`
	Tokens     int64  `json:"tokens"`
}

// GetModelSquareUsage lists every model of the model square, whichever group
// can see it, with its usage for the order preview.
func GetModelSquareUsage(c *gin.Context) {
	days := c.DefaultQuery("days", "7")
	if err := operation_setting.ValidateModelSquareOption("model_square_setting.sort_days", days); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, err)
		return
	}
	dayCount, _ := strconv.Atoi(days)
	totals, err := service.GetModelUsageTotals(dayCount)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	usage := make(map[string]model.ModelUsageTotal, len(totals))
	for _, total := range totals {
		usage[total.ModelName] = total
	}
	pricing := model.GetPricing()
	vendors := make(map[int]model.PricingVendor)
	for _, vendor := range model.GetVendors() {
		vendors[vendor.ID] = vendor
	}
	rows := make([]modelSquareUsage, 0, len(pricing))
	for _, item := range pricing {
		vendor := vendors[item.VendorID]
		total := usage[item.ModelName]
		rows = append(rows, modelSquareUsage{
			ModelName:  item.ModelName,
			Icon:       item.Icon,
			VendorName: vendor.Name,
			VendorIcon: vendor.Icon,
			Requests:   total.Requests,
			Tokens:     total.Tokens,
		})
	}
	common.ApiSuccess(c, rows)
}

func ResetModelRatio(c *gin.Context) {
	defaultStr := ratio_setting.DefaultModelRatio2JSONString()
	err := model.UpdateOption("ModelRatio", defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	err = ratio_setting.UpdateModelRatioByJSONString(defaultStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccessT(c, "Model ratios reset", nil)
}
