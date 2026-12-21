package relay

import (
	"errors"
	"fmt"
	"math"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
)

// Fork: check the selected route on every attempt, including free groups.
func CheckDistributorRisk(c *gin.Context, info *relaycommon.RelayInfo, task bool) *types.NewAPIError {
	if info.ResellerOrgId == 0 {
		if !info.PriceData.FreeModel || info.TokenId <= 0 {
			return nil
		}
		owner, err := model.GetWorkspaceBillingInfo(info.TokenId)
		if err != nil {
			return types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		if owner == nil || owner.OrgType != model.OrgTypeReseller && owner.ResellerOrgId == 0 {
			return nil
		}
	}
	channel := common.GetContextKeyInt(c, constant.ContextKeyChannelId)
	name := info.OriginModelName
	if task && info.GetUpstreamModelName() != "" {
		name = info.GetUpstreamModelName()
	} else {
		mapped := &relaycommon.RelayInfo{OriginModelName: name, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: name}}
		if err := helper.ModelMappedHelper(c, mapped, nil); err != nil {
			return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry())
		}
		name = mapped.UpstreamModelName
	}
	pricing, err := model.ChannelPurchasePrice(channel, name, common.GetTimestamp())
	if err != nil {
		return types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	below, known := belowPurchasePrice(info, pricing)
	if below {
		logger.LogWarn(c, fmt.Sprintf("Distributor price below cost: channel=%d model=%q", channel, name))
		return types.NewErrorWithStatusCode(errors.New(i18n.T(c, i18n.MsgDistributorPrice)), types.ErrorCodeModelPriceError, http.StatusForbidden, types.ErrOptionWithSkipRetry())
	}
	if !known {
		logger.LogWarn(c, fmt.Sprintf("Distributor purchase price unavailable: channel=%d model=%q", channel, name))
	}
	if task || info.Billing == nil || info.PriceData.FreeModel {
		return nil
	}
	target, err := distributionReserve(info)
	if err != nil {
		return types.NewError(err, types.ErrorCodeModelPriceError, types.ErrOptionWithSkipRetry())
	}
	return service.PreConsumeBilling(c, target, info)
}

// Compare the platform's share before rounding. A direct-funded secondary
// has no parent charge. Customer-paid commissions leave the same net price.
func belowPurchasePrice(info *relaycommon.RelayInfo, price map[string]any) (bool, bool) {
	pd := info.PriceData
	ratio := info.OrgWholesaleRatio
	if info.ParentResellerId > 0 {
		ratio = info.ParentRatio
	}
	if info.OrgDirectPay && info.OrgDiscountRatio > 0 {
		ratio = min(ratio, info.OrgDiscountRatio)
	}
	scale := ratio * pd.GroupRatioInfo.GroupRatio
	if pd.FreeModel {
		scale = 0
	}
	snap := info.TieredBillingSnapshot
	expr, _ := price[billing_setting.BillingExprField].(string)
	if price[billing_setting.BillingModeField] != billing_setting.BillingModeTieredExpr {
		expr = ""
	}
	call, perCall := price["model_price"].(float64)
	input, byToken := price["model_ratio"].(float64)
	perCall = perCall && call >= 0
	if expr == "" && !perCall && (!byToken || input < 0) {
		return false, false
	}
	if pd.FreeModel && expr == "" {
		return call > 0 || !perCall && input > 0, true
	}
	if snap != nil && snap.TaskUsageBilling {
		cost := call
		if expr != "" {
			var err error
			cost, _, err = billingexpr.RunExprWithRequest(expr, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: snap.UsageFacts})
			if err != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
				return false, false
			}
		} else if !perCall {
			return false, false
		}
		return snap.EstimatedQuotaBeforeGroup*scale < cost*snap.QuotaPerUnit, cost >= 0
	}
	req := billingexpr.RequestInput{}
	if info.BillingRequestInput != nil {
		req = *info.BillingRequestInput
	}
	if expr != "" && billingexpr.UsesFixedPricing(expr) {
		cost, trace, err := billingexpr.RunExprWithRequest(expr, billingexpr.TokenParams{Len: float64(info.GetEstimatePromptTokens())}, req)
		if err != nil || trace.FixedPrice == nil || cost < 0 || math.IsInf(cost, 0) || math.IsNaN(cost) {
			return false, false
		}
		expr, call, perCall = "", cost/1e6, true
	}
	if expr == "" && perCall {
		if scale == 0 {
			return call > 0, true
		}
		if pd.UsePrice {
			return pd.ModelPrice*scale < call, true
		}
		if snap != nil && snap.EstimatedFixedPrice != nil {
			return snap.EstimatedQuotaBeforeGroup*scale < call*snap.QuotaPerUnit, true
		}
		return false, false
	}
	if pd.UsePrice || snap != nil && snap.EstimatedFixedPrice != nil || expr != "" && len(billingexpr.UsedUsageKeys(expr)) > 0 {
		return false, false
	}
	completion, ok := price["completion_ratio"].(float64)
	if !ok {
		completion = 1
	}
	cache, hasCache := price["cache_ratio"].(float64)
	// Probe each billable unit independently at the request's context length.
	// Use settlement normalization when the two expressions price different
	// token subsets (for example cached tokens included in the input price).
	var used, local map[string]bool
	if expr != "" {
		used = billingexpr.UsedVars(expr)
	}
	if snap != nil {
		local = billingexpr.UsedVars(snap.ExprString)
	}
	type unit struct {
		key              string
		usage            dto.Usage
		upstream, retail float64
	}
	probes := []unit{
		{"p", dto.Usage{PromptTokens: 1}, 1, 1},
		{"c", dto.Usage{CompletionTokens: 1}, completion, pd.CompletionRatio},
		{"cr", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 1}}, cache, pd.CacheRatio},
		{"cc", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 1}}, 0, pd.CacheCreationRatio},
		{"cc1h", dto.Usage{UsageSemantic: "anthropic", ClaudeCacheCreation1hTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CachedCreationTokens: 1}}, 0, pd.CacheCreation1hRatio},
		{"cc12h", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 1, CacheWriteTokensDetails: &dto.CacheWriteTokenDetails{TTL12hTokens: 1}}}, 0, pd.CacheCreation12hRatio},
		{"img", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{ImageTokens: 1}}, 0, pd.ImageRatio},
		{"img_o", dto.Usage{CompletionTokens: 1, CompletionTokenDetails: dto.OutputTokenDetails{ImageTokens: 1}}, 0, pd.CompletionRatio},
		{"ai", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{AudioTokens: 1}}, 0, pd.AudioRatio},
		{"ao", dto.Usage{CompletionTokens: 1, CompletionTokenDetails: dto.OutputTokenDetails{AudioTokens: 1}}, 0, pd.AudioRatio * pd.AudioCompletionRatio},
	}
	for _, probe := range probes {
		if probe.key != "p" && probe.key != "c" && !used[probe.key] && !(probe.key == "cr" && hasCache && expr == "") {
			continue
		}
		buy := input * 2 * probe.upstream
		sell := pd.ModelRatio * 1e6 / common.QuotaPerUnit * probe.retail
		claude := probe.usage.UsageSemantic == "anthropic"
		if expr != "" {
			params := service.BuildTieredTokenParams(&probe.usage, claude, used)
			params.Len = float64(info.GetEstimatePromptTokens())
			v, _, err := billingexpr.RunExprWithRequest(expr, params, req)
			if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				return false, false
			}
			buy = v
		}
		if snap != nil {
			params := service.BuildTieredTokenParams(&probe.usage, claude, local)
			params.Len = float64(info.GetEstimatePromptTokens())
			v, _, err := billingexpr.RunExprWithRequest(snap.ExprString, params, req)
			if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
				return false, false
			}
			sell = v
		}
		if sell*scale < buy {
			return true, true
		}
	}
	return false, true
}

// Reserve requested output in addition to estimated input. For requests
// without a ceiling use the Claude model default or an 8K risk estimate.
// No client parameters or final settlement quantities are changed.
func distributionReserve(info *relaycommon.RelayInfo) (int, error) {
	pd := info.PriceData
	if pd.UsePrice {
		return pd.QuotaToPreConsume, nil
	}
	var limit uint
	n := 1
	switch r := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		limit = max(lo.FromPtr(r.MaxTokens), lo.FromPtr(r.MaxCompletionTokens))
		n = max(1, lo.FromPtr(r.N))
	case *dto.OpenAIResponsesRequest:
		limit = lo.FromPtr(r.MaxOutputTokens)
	case *dto.ClaudeRequest:
		limit = max(lo.FromPtr(r.MaxTokens), lo.FromPtr(r.MaxTokensToSample))
	case *dto.GeminiChatRequest:
		limit = lo.FromPtr(r.GenerationConfig.MaxOutputTokens)
		n = max(1, lo.FromPtr(r.GenerationConfig.CandidateCount))
	default:
		return max(pd.QuotaToPreConsume, 1), nil
	}
	if limit == 0 {
		limit = 8192
		if _, claude := info.Request.(*dto.ClaudeRequest); claude {
			limit = uint(max(1, model_setting.GetClaudeSettings().GetDefaultMaxTokens(info.OriginModelName)))
		}
	}
	output := float64(limit) * float64(n)
	input := float64(info.GetEstimatePromptTokens())
	amount := (input + output*pd.CompletionRatio) * pd.ModelRatio * pd.GroupRatioInfo.GroupRatio
	if snap := info.TieredBillingSnapshot; snap != nil {
		req := billingexpr.RequestInput{}
		if info.BillingRequestInput != nil {
			req = *info.BillingRequestInput
		}
		result, err := billingexpr.ComputeTieredQuotaWithRequest(snap, billingexpr.TokenParams{P: input, Len: input, C: output}, req)
		if err != nil {
			return 0, err
		}
		if result.Clamp != nil {
			return 0, result.Clamp
		}
		amount = result.ActualQuotaBeforeGroup * snap.GroupRatio
	}
	target, err := common.QuotaRoundStrict(math.Ceil(amount))
	return max(1, target, pd.QuotaToPreConsume), err
}
