package helper

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	hostreasoning "github.com/QuantumNous/new-api/setting/reasoning"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
)

func modelPriceNotConfiguredError(c *gin.Context, modelName string, userId int) error {
	key := i18n.MsgRelayModelPriceNotConfigured
	if model.IsAdmin(userId) {
		key = i18n.MsgRelayModelPriceNotConfiguredAdmin
	}
	return errors.New(i18n.T(c, key, map[string]any{"Model": modelName}))
}

func syntheticFixedExpr(value float64) string {
	return dto.SyntheticFixedBillingExpr(value)
}

// HandleGroupRatio checks for "auto_group" in the context and updates the group ratio and relayInfo.UsingGroup if present
func HandleGroupRatio(ctx *gin.Context, relayInfo *relaycommon.RelayInfo) hosttypes.GroupRatioInfo {
	groupRatioInfo := hosttypes.GroupRatioInfo{
		GroupRatio:        1.0, // default ratio
		GroupSpecialRatio: -1,
	}
	if relayInfo == nil {
		return groupRatioInfo
	}

	// check auto group
	if ctx != nil {
		autoGroup, exists := ctx.Get("auto_group")
		if exists {
			logger.LogDebug(ctx, "final group: %s", autoGroup)
			relayInfo.UsingGroup = autoGroup.(string)
		}
	}

	// Priority: 1) User personal group_ratios -> 2) GroupGroupRatio -> 3) GroupRatio
	var personalGroupRatio float64
	hasPersonalGroupRatio := false
	if relayInfo.UserSetting.BillingOverride.IsEffective() && relayInfo.UserSetting.BillingOverride.GroupRatios != nil {
		personalGroupRatio, hasPersonalGroupRatio = relayInfo.UserSetting.BillingOverride.GroupRatios[relayInfo.UsingGroup]
	}
	if hasPersonalGroupRatio {
		groupRatioInfo.GroupSpecialRatio = personalGroupRatio
		groupRatioInfo.GroupRatio = personalGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else if userGroupRatio, ok := ratio_setting.GetGroupGroupRatio(relayInfo.UserGroup, relayInfo.UsingGroup); ok {
		// user group special ratio
		groupRatioInfo.GroupSpecialRatio = userGroupRatio
		groupRatioInfo.GroupRatio = userGroupRatio
		groupRatioInfo.HasSpecialRatio = true
	} else {
		// normal group ratio
		groupRatioInfo.GroupRatio = ratio_setting.GetGroupRatio(relayInfo.UsingGroup)
	}

	// Apply per-user model override adjustments to effective GroupRatio
	if ov, ok := relayInfo.UserSetting.BillingOverride.ResolveModelOverride(relayInfo.GetBillingModelName(), relayInfo.GetOriginModelName()); ok {
		switch ov.Mode {
		case dto.UserModelOverrideFixedPrice:
			groupRatioInfo.GroupRatio = 1.0
			groupRatioInfo.GroupSpecialRatio = 1.0
			groupRatioInfo.HasSpecialRatio = true
		case dto.UserModelOverrideExpr:
			if ov.IgnoreGroupRatio {
				groupRatioInfo.GroupRatio = 1.0
				groupRatioInfo.GroupSpecialRatio = 1.0
				groupRatioInfo.HasSpecialRatio = true
			}
		case dto.UserModelOverrideMultiplier:
			groupRatioInfo.GroupRatio *= ov.Value
			groupRatioInfo.GroupSpecialRatio = groupRatioInfo.GroupRatio
			groupRatioInfo.HasSpecialRatio = true
		}
	}

	// 阶梯计费结算读的是冻结在快照里的那份分组倍率（billingexpr.ComputeTieredQuota），
	// 不是 PriceData 上这份。auto / 倍率区间令牌会在一次请求里跨分组降级重选，
	// controller/relay.go 每次重选都会回来刷新分组倍率——快照必须跟着走，
	// 否则实际扣的是降级前那个分组的倍率，日志记的却是降级后的，二者对不上账。
	// Estimated* 那几个字段是预扣费时刻的事实，不跟着改。
	if relayInfo.TieredBillingSnapshot != nil {
		relayInfo.TieredBillingSnapshot.GroupRatio = groupRatioInfo.GroupRatio
	}

	return groupRatioInfo
}

func ModelPriceHelper(c *gin.Context, info *relaycommon.RelayInfo, promptTokens int, meta *types.TokenCountMeta) (hosttypes.PriceData, error) {
	if meta == nil {
		meta = &types.TokenCountMeta{}
	}
	if info != nil {
		if matched := resolveBillingModelNameWithSetting(info.GetOriginModelName(), info.UserSetting); matched != "" && matched != info.OriginModelName {
			info.BillingModelName = matched
		}
	}
	billingModelName := info.GetBillingModelName()
	modelPrice, usePrice := ratio_setting.GetModelPrice(billingModelName, false)

	groupRatioInfo := HandleGroupRatio(c, info)

	// Check per-user model billing override first
	if info != nil {
		if ov, ok := info.UserSetting.BillingOverride.ResolveModelOverride(billingModelName, info.GetOriginModelName()); ok {
			switch ov.Mode {
			case dto.UserModelOverrideFixedPrice:
				return modelPriceHelperTieredWithExpr(c, info, billingModelName, syntheticFixedExpr(ov.Value), promptTokens, groupRatioInfo)
			case dto.UserModelOverrideExpr:
				return modelPriceHelperTieredWithExpr(c, info, billingModelName, ov.Expr, promptTokens, groupRatioInfo)
			case dto.UserModelOverrideMultiplier:
				// groupRatioInfo.GroupRatio was already scaled by ov.Value in HandleGroupRatio;
				// fall through to standard global tiered_expr / ModelPrice / ModelRatio billing.
			}
		}
	}

	// Check if this model uses tiered_expr billing
	if billing_setting.GetBillingMode(billingModelName) == billing_setting.BillingModeTieredExpr {
		return modelPriceHelperTiered(c, info, billingModelName, promptTokens, groupRatioInfo)
	}

	var preConsumedQuota int
	var modelRatio float64
	var completionRatio float64
	var cacheRatio float64
	var imageRatio float64
	var cacheCreationRatio float64
	var cacheCreationRatio5m float64
	var cacheCreationRatio1h float64
	var cacheCreationRatio12h float64
	var audioRatio float64
	var audioCompletionRatio float64
	var freeModel bool
	if !usePrice {
		preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedTokens := float64(promptTokens) * preConsumeMultiplier
		var success bool
		var matchName string
		modelRatio, success, matchName = ratio_setting.GetModelRatio(billingModelName)
		if !success {
			acceptUnsetRatio := false
			if info.UserSetting.AcceptUnsetRatioModel {
				acceptUnsetRatio = true
			}
			if !acceptUnsetRatio {
				return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
			}
		}
		completionRatio = ratio_setting.GetCompletionRatio(billingModelName)
		cacheRatio, _ = ratio_setting.GetCacheRatio(billingModelName)
		cacheCreationRatio, _ = ratio_setting.GetCreateCacheRatio(billingModelName)
		cacheCreationRatio5m = cacheCreationRatio
		// 固定1h和5min缓存写入价格的比例
		cacheCreationRatio1h = cacheCreationRatio * hosttypes.ClaudeCacheCreation1hMultiplier
		cacheCreationRatio12h = cacheCreationRatio * hosttypes.OpenAICacheCreation12hMultiplier
		imageRatio, _ = ratio_setting.GetImageRatio(billingModelName)
		audioRatio = ratio_setting.GetAudioRatio(billingModelName)
		audioCompletionRatio = ratio_setting.GetAudioCompletionRatio(billingModelName)
		ratio := modelRatio * groupRatioInfo.GroupRatio
		quota, err := common.QuotaFromFloatStrict(preConsumedTokens * ratio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		preConsumedQuota = quota
		if _, image := info.Request.(*dto.ImageRequest); image {
			info.ImageQuotaBeforeGroup = preConsumedTokens * modelRatio
		}
	} else {
		if meta.ImagePriceRatio != 0 {
			modelPrice = modelPrice * meta.ImagePriceRatio
		}
		if _, image := info.Request.(*dto.ImageRequest); image {
			info.ImageQuotaBeforeGroup = modelPrice * common.QuotaPerUnit
		}
	}

	// check if free model pre-consume is disabled
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		// if model price or ratio is 0, do not pre-consume quota
		if groupRatioInfo.GroupRatio == 0 {
			preConsumedQuota = 0
			freeModel = true
		} else if usePrice {
			if modelPrice == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		} else {
			if modelRatio == 0 {
				preConsumedQuota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:             freeModel,
		ModelPrice:            modelPrice,
		ModelRatio:            modelRatio,
		CompletionRatio:       completionRatio,
		GroupRatioInfo:        groupRatioInfo,
		UsePrice:              usePrice,
		CacheRatio:            cacheRatio,
		ImageRatio:            imageRatio,
		AudioRatio:            audioRatio,
		AudioCompletionRatio:  audioCompletionRatio,
		CacheCreationRatio:    cacheCreationRatio,
		CacheCreation5mRatio:  cacheCreationRatio5m,
		CacheCreation1hRatio:  cacheCreationRatio1h,
		CacheCreation12hRatio: cacheCreationRatio12h,
		QuotaToPreConsume:     preConsumedQuota,
	}
	if usePrice {
		for name, ratio := range meta.BillingRatios {
			priceData.AddOtherRatio(name, ratio)
		}
	}
	if request, image := info.Request.(*dto.ImageRequest); image {
		count, err := request.ImageCount(false)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if usePrice {
			priceData.AddOtherRatio("n", float64(count))
		}
		if !usePrice {
			quota, err := common.QuotaFromFloatStrict(priceData.ApplyOtherRatiosToFloat(info.ImageQuotaBeforeGroup * groupRatioInfo.GroupRatio))
			if err != nil {
				return hosttypes.PriceData{}, err
			}
			priceData.QuotaToPreConsume = quota
		}
	}
	if usePrice {
		quotaToPreConsume := priceData.ApplyOtherRatiosToFloat(modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		quota, err := common.QuotaFromFloatStrict(quotaToPreConsume)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		priceData.QuotaToPreConsume = quota
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "model_price_helper result: %s", priceData.ToSetting())
	}
	info.PriceData = priceData
	return priceData, nil
}

func evalPerCallBillingOverrideExpr(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, exprStr string) (float64, error) {
	if strings.TrimSpace(exprStr) == "" {
		return 0, fmt.Errorf("model %s has an empty billing override expression", billingModelName)
	}
	exprHash := billingexpr.ExprHashString(exprStr)
	if _, err := billingexpr.CompileFromCacheByHash(exprStr, exprHash); err != nil {
		return 0, err
	}
	usedVars := billingexpr.UsedVarsByHash(exprStr, exprHash)
	if usedVars["u"] {
		return 0, errors.New(i18n.T(c, i18n.MsgRelayTaskUsagePriceUnsupported, map[string]any{"Model": billingModelName}))
	}
	if billingexpr.UsesChatQuantities(exprStr) {
		return 0, fmt.Errorf("model %s billing override expression uses token or image_count quantities and cannot price per-call or task requests", billingModelName)
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info, usedVars["param"])
	if err != nil {
		return 0, err
	}
	if usedVars["param"] && len(requestInput.Body) == 0 && c != nil {
		if taskReq, exists := c.Get("task_request"); exists && taskReq != nil {
			if raw, ok := taskReq.([]byte); ok {
				requestInput.Body = raw
			} else if encoded, marshalErr := common.Marshal(taskReq); marshalErr == nil {
				requestInput.Body = encoded
			}
		}
	}
	if exprUsesNAIFacts(exprStr) {
		requestInput, err = withNAIFacts(c, requestInput)
		if err != nil {
			return 0, err
		}
	}

	rawCost, _, err := billingexpr.RunExprByHashWithRequest(exprStr, exprHash, billingexpr.TokenParams{}, requestInput)
	if err != nil {
		return 0, fmt.Errorf("model %s billing override expr run failed: %w", billingModelName, err)
	}
	if rawCost < 0 || math.IsNaN(rawCost) || math.IsInf(rawCost, 0) {
		return 0, fmt.Errorf("model %s billing override expr returned invalid cost: %v", billingModelName, rawCost)
	}
	return rawCost / 1_000_000, nil
}

// ModelPriceHelperPerCall 按次/按量计费的 PriceHelper (MJ、Task)
func ModelPriceHelperPerCall(c *gin.Context, info *relaycommon.RelayInfo) (hosttypes.PriceData, error) {
	groupRatioInfo := HandleGroupRatio(c, info)

	var modelPrice float64
	var usePrice bool
	var modelRatio float64
	isUserDirectPriceOverride := false

	var ov dto.UserModelBillingOverride
	var hasOverride bool
	if info != nil {
		ov, hasOverride = info.UserSetting.BillingOverride.ResolveModelOverride(info.GetBillingModelName(), info.GetOriginModelName())
	}
	if hasOverride && ov.Mode == dto.UserModelOverrideFixedPrice {
		modelPrice = ov.Value
		usePrice = true
		isUserDirectPriceOverride = true
		groupRatioInfo.GroupRatio = 1.0
		groupRatioInfo.GroupSpecialRatio = 1.0
		groupRatioInfo.HasSpecialRatio = true
	} else if hasOverride && ov.Mode == dto.UserModelOverrideExpr {
		billingModelName := ""
		if info != nil {
			billingModelName = info.GetBillingModelName()
		}
		exprPrice, err := evalPerCallBillingOverrideExpr(c, info, billingModelName, ov.Expr)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		modelPrice = exprPrice
		usePrice = true
		isUserDirectPriceOverride = true
	} else {
		var success bool
		modelPrice, success = ratio_setting.GetModelPrice(info.OriginModelName, true)
		usePrice = success
		if !success {
			defaultPrice, ok := ratio_setting.GetDefaultModelPriceMap()[info.OriginModelName]
			if ok {
				modelPrice = defaultPrice
				usePrice = true
			} else {
				var ratioSuccess bool
				var matchName string
				modelRatio, ratioSuccess, matchName = ratio_setting.GetModelRatio(info.OriginModelName)
				acceptUnsetRatio := false
				if info.UserSetting.AcceptUnsetRatioModel {
					acceptUnsetRatio = true
				}
				if !ratioSuccess && !acceptUnsetRatio {
					return hosttypes.PriceData{}, modelPriceNotConfiguredError(c, matchName, info.UserId)
				}
			}
		}
	}

	var quota int
	freeModel := false

	if usePrice {
		var err error
		rawQuota := modelPrice * common.QuotaPerUnit * groupRatioInfo.GroupRatio
		if isUserDirectPriceOverride {
			quota, err = billingexpr.QuotaRoundStrict(rawQuota)
		} else {
			quota, err = common.QuotaFromFloatStrict(rawQuota)
		}
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelPrice == 0 {
				quota = 0
				freeModel = true
			}
		}
	} else {
		// 按量计费：以模型倍率的一半作为预扣额度
		var err error
		quota, err = common.QuotaFromFloatStrict(modelRatio / 2 * common.QuotaPerUnit * groupRatioInfo.GroupRatio)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
		modelPrice = -1
		if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
			if groupRatioInfo.GroupRatio == 0 || modelRatio == 0 {
				quota = 0
				freeModel = true
			}
		}
	}

	priceData := hosttypes.PriceData{
		FreeModel:      freeModel,
		ModelPrice:     modelPrice,
		ModelRatio:     modelRatio,
		UsePrice:       usePrice,
		Quota:          quota,
		GroupRatioInfo: groupRatioInfo,
	}
	return priceData, nil
}

func HasModelBillingConfig(modelName string) bool {
	return HasModelBillingConfigWithSetting(modelName, dto.UserSetting{})
}

func HasModelBillingConfigWithSetting(modelName string, userSetting dto.UserSetting) bool {
	if ov, ok := userSetting.BillingOverride.ResolveModelOverride(modelName, ""); ok {
		switch ov.Mode {
		case dto.UserModelOverrideFixedPrice:
			return true
		case dto.UserModelOverrideExpr:
			return strings.TrimSpace(ov.Expr) != ""
		}
	}
	if _, ok := ratio_setting.GetModelPrice(modelName, false); ok {
		return true
	}
	if _, ok, _ := ratio_setting.GetModelRatio(modelName); ok {
		return true
	}
	if billing_setting.GetBillingMode(modelName) != billing_setting.BillingModeTieredExpr {
		return false
	}
	expr, ok := billing_setting.GetBillingExpr(modelName)
	return ok && strings.TrimSpace(expr) != ""
}

// HasPriceOrRatioEntry reports whether name has a configured price, ratio, or
// tiered billing-mode entry after a single wildcard normalization. Self-use
// fallback does not count as a configured ratio.
func HasPriceOrRatioEntry(name string) bool {
	return HasPriceOrRatioEntryWithSetting(name, dto.UserSetting{})
}

func HasPriceOrRatioEntryWithSetting(name string, userSetting dto.UserSetting) bool {
	formatted := ratio_setting.FormatMatchingModelName(name)
	if ov, ok := userSetting.BillingOverride.ResolveModelOverride(formatted, name); ok {
		switch ov.Mode {
		case dto.UserModelOverrideFixedPrice:
			return true
		case dto.UserModelOverrideExpr:
			return strings.TrimSpace(ov.Expr) != ""
		}
	}
	if _, ok := ratio_setting.GetModelPrice(formatted, false); ok {
		return true
	}
	if ratio_setting.HasConfiguredModelRatio(formatted) {
		return true
	}
	return billing_setting.GetBillingMode(formatted) == billing_setting.BillingModeTieredExpr
}

func resolveBillingModelName(origin string) string {
	return resolveBillingModelNameWithSetting(origin, dto.UserSetting{})
}

func resolveBillingModelNameWithSetting(origin string, userSetting dto.UserSetting) string {
	var candidates []string
	if !reasoning.ParseModelModifiers(origin).HasModifiers() {
		candidates = append(candidates, origin)
	}
	candidates = append(candidates, hostreasoning.CanonicalBillingModelNames(origin)...)
	base := hostreasoning.BaseModelName(origin)
	// DeepSeek thinking tails (-none/-low/-max) bill at the base model's price,
	// with or without @ modifiers after them.
	if deepSeekBase, _, _, ok := reasoning.ParseDeepSeekV4ThinkingSuffix(base); ok && !model_setting.ShouldPreserveThinkingSuffix(base) {
		candidates = append(candidates, deepSeekBase)
	}
	candidates = append(candidates, base)

	seen := make(map[string]struct{}, len(candidates))
	matched := ""
	for _, name := range candidates {
		if name == "" {
			continue
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if HasPriceOrRatioEntryWithSetting(name, userSetting) {
			matched = name
			break
		}
	}
	if matched == "" {
		matched = base
	}
	return matched
}

func modelPriceHelperTiered(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, promptTokens int, groupRatioInfo hosttypes.GroupRatioInfo) (hosttypes.PriceData, error) {
	exprStr, ok := billing_setting.GetBillingExpr(billingModelName)
	if !ok {
		return hosttypes.PriceData{}, fmt.Errorf("model %s is configured as tiered_expr but has no billing expression", billingModelName)
	}
	return modelPriceHelperTieredWithExpr(c, info, billingModelName, exprStr, promptTokens, groupRatioInfo)
}

func modelPriceHelperTieredWithExpr(c *gin.Context, info *relaycommon.RelayInfo, billingModelName string, exprStr string, promptTokens int, groupRatioInfo hosttypes.GroupRatioInfo) (hosttypes.PriceData, error) {
	exprHash := billingexpr.ExprHashString(exprStr)
	usedVars := billingexpr.UsedVarsByHash(exprStr, exprHash)
	if usedVars["u"] {
		return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelayTaskUsagePriceUnsupported, map[string]any{"Model": billingModelName}))
	}
	fixedPricing := billingexpr.UsesFixedPricingByHash(exprStr, exprHash)
	value, _ := c.Get(jsplugin.ContextKeyRelayEndpoint)
	if endpoint, ok := value.(jsplugin.PinnedEndpoint); ok && !fixedPricing {
		for _, candidate := range endpoint.Candidates {
			pluginKey := candidate.Plugin.Meta.Key
			if _, overridden := billing_setting.GetPluginBillingExpr(pluginKey, endpoint.Model); overridden {
				continue
			}
			if _, overridden := billing_setting.GetPluginBillingExpr(pluginKey, endpoint.MappedModel); endpoint.MappedModel != "" && overridden {
				continue
			}
			taskBillingModel := endpoint.Model
			if billing_setting.GetBillingMode(taskBillingModel) != billing_setting.BillingModeTieredExpr {
				taskBillingModel = endpoint.MappedModel
			}
			// Task expressions return USD; ordinary expressions return USD *
			// 1M. Even a constant without u() cannot safely serve both contracts.
			if taskBillingModel == billingModelName {
				return hosttypes.PriceData{}, errors.New(i18n.T(c, i18n.MsgRelaySharedTaskPriceNeedsOverride, map[string]any{"Model": billingModelName, "Plugin": pluginKey}))
			}
		}
	}
	if info.RelayFormat == types.RelayFormatOpenAIRealtime && fixedPricing {
		return hosttypes.PriceData{}, fmt.Errorf("fixed pricing is not supported for Realtime requests")
	}

	preConsumeMultiplier, err := operation_setting.InputPreConsumeMultiplier()
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	requestInput, err := ResolveIncomingBillingExprRequestInput(c, info, usedVars["param"])
	if err != nil {
		return hosttypes.PriceData{}, err
	}
	if usedVars["image_count"] {
		requestInput, err = ResolveImageBillingRequestInput(c, info, requestInput)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}
	if exprUsesNAIFacts(exprStr) {
		requestInput, err = withNAIFacts(c, requestInput)
		if err != nil {
			return hosttypes.PriceData{}, err
		}
	}

	rawCost, trace, err := billingexpr.RunExprByHashWithRequest(exprStr, exprHash, billingexpr.TokenParams{
		P:   float64(promptTokens),
		C:   0,
		Len: float64(promptTokens),
	}, requestInput)
	if err != nil {
		return hosttypes.PriceData{}, fmt.Errorf("model %s tiered expr run failed: %w", billingModelName, err)
	}

	// Expression coefficients are $/1M tokens prices; convert to quota the same way per-call billing does.
	quotaBeforeGroup := rawCost / 1_000_000 * common.QuotaPerUnit
	// Scale the reservation, preserving the expression's context-length tier
	// and leaving actual settlement and fixed request prices unchanged.
	if trace.BillingUnit != billingexpr.BillingUnitRequest {
		quotaBeforeGroup *= preConsumeMultiplier
	}
	preConsumedQuota, err := billingexpr.QuotaRoundStrict(quotaBeforeGroup * groupRatioInfo.GroupRatio)
	if err != nil {
		return hosttypes.PriceData{}, err
	}

	unconditionalZeroFixed := trace.BillingUnit == billingexpr.BillingUnitRequest &&
		quotaBeforeGroup == 0 &&
		billingexpr.IsAlwaysZeroFixedPricingByHash(exprStr, exprHash)
	freeModel := false
	if !operation_setting.GetQuotaSetting().EnableFreeModelPreConsume {
		if groupRatioInfo.GroupRatio == 0 || unconditionalZeroFixed {
			preConsumedQuota = 0
			freeModel = true
		}
	}

	snapshot := &billingexpr.BillingSnapshot{
		EstimatedImageCount:       trace.ImageCount,
		BillingMode:               billing_setting.BillingModeTieredExpr,
		ModelName:                 billingModelName,
		ExprString:                exprStr,
		ExprHash:                  exprHash,
		GroupRatio:                groupRatioInfo.GroupRatio,
		EstimatedPromptTokens:     promptTokens,
		EstimatedCompletionTokens: 0,
		PreConsumeMultiplier:      preConsumeMultiplier,
		EstimatedQuotaBeforeGroup: quotaBeforeGroup,
		EstimatedQuotaAfterGroup:  preConsumedQuota,
		EstimatedTier:             trace.MatchedTier,
		EstimatedBillingUnit:      trace.BillingUnit,
		EstimatedFixedPrice:       trace.FixedPrice,
		QuotaPerUnit:              common.QuotaPerUnit,
		ExprVersion:               billingexpr.ExprVersion(exprStr),
	}
	info.TieredBillingSnapshot = snapshot
	info.BillingRequestInput = &requestInput

	priceData := hosttypes.PriceData{
		FreeModel:         freeModel,
		GroupRatioInfo:    groupRatioInfo,
		QuotaToPreConsume: preConsumedQuota,
	}

	logger.LogDebug(c, "model_price_helper_tiered result: model=%s preConsume=%d quotaBeforeGroup=%.2f groupRatio=%.2f tier=%s", billingModelName, preConsumedQuota, quotaBeforeGroup, groupRatioInfo.GroupRatio, trace.MatchedTier)

	info.PriceData = priceData
	return priceData, nil
}
