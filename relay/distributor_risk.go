package relay

import (
	"fmt"
	"maps"
	"math"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	appdto "github.com/QuantumNous/new-api/dto"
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
	"github.com/shopspring/decimal"
)

type distributorCostError struct{ message string }

func (e *distributorCostError) Error() string { return e.message }

// RetryDistributorCost never relaxes a pin or counts a local price decision
// as a provider failure. The caller owns the attempt budget.
func RetryDistributorCost(c *gin.Context, err error, channel int, name string, remaining int) bool {
	if _, ok := err.(*distributorCostError); !ok || remaining <= 0 || service.ShouldSkipRetryAfterChannelAffinityFailure(c) {
		return false
	}
	constraints := service.GetChannelConstraints(c)
	if _, pinned, _ := constraints.ResolvedPin(); pinned {
		return false
	}
	constraints.AddFilter(appdto.ChannelFilter{Kind: appdto.FilterDistributorCost, CostChannel: channel, CostModel: name})
	return true
}

// Fork: check the selected route on every attempt, including free groups.
func CheckDistributorRisk(c *gin.Context, info *relaycommon.RelayInfo, task bool) *types.NewAPIError {
	if info.PriceData.FreeModel && info.TokenId > 0 && info.Billing == nil {
		if apiErr := service.ValidateFreeOrgRequest(c, info); apiErr != nil {
			return apiErr
		}
	}
	if info.ResellerOrgId == 0 {
		return nil
	}
	if _, _, err := distributionOutput(info); err != nil {
		return types.NewErrorWithStatusCode(fmt.Errorf("%s", i18n.T(c, i18n.MsgDistributorInvalidRequest, map[string]any{"Error": err.Error()})), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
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
	if allowed, apiErr := service.ApplyDistributorChannelRate(c, info, channel); apiErr != nil {
		return apiErr
	} else if !allowed {
		return types.NewErrorWithStatusCode(&distributorCostError{i18n.T(c, i18n.MsgDistributorPrice)}, types.ErrorCodeModelPriceError, http.StatusForbidden, types.ErrOptionWithSkipRetry())
	}
	pricing, err := model.ChannelPurchasePrice(channel, name, common.GetTimestamp())
	if err != nil {
		return types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	below, known := belowPurchasePrice(info, pricing)
	if below {
		logger.LogWarn(c, fmt.Sprintf("Distributor price below cost: channel=%d model=%q", channel, name))
		return types.NewErrorWithStatusCode(&distributorCostError{i18n.T(c, i18n.MsgDistributorPrice)}, types.ErrorCodeModelPriceError, http.StatusForbidden, types.ErrOptionWithSkipRetry())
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

// Decimal multiplication preserves negotiated percentages. Expression
// evaluation and unit conversions may already have introduced float noise.
func belowCost(sell float64, scale decimal.Decimal, buy float64) bool {
	if math.IsNaN(sell) || math.IsInf(sell, 0) || math.IsNaN(buy) || math.IsInf(buy, 0) {
		return true
	}
	cost := decimal.NewFromFloat(buy)
	gap := cost.Sub(decimal.NewFromFloat(sell).Mul(scale))
	return gap.GreaterThan(cost.Shift(-14))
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
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || math.IsNaN(pd.GroupRatioInfo.GroupRatio) || math.IsInf(pd.GroupRatioInfo.GroupRatio, 0) {
		return true, true
	}
	scale := decimal.NewFromFloat(ratio).Mul(decimal.NewFromFloat(pd.GroupRatioInfo.GroupRatio))
	if pd.FreeModel {
		scale = decimal.Zero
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
		return taskPurchaseBelow(snap, expr, perCall, call, scale)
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
		return fixedPurchaseBelow(info, req, call, scale)
	}
	if expr != "" && len(billingexpr.UsedUsageKeys(expr)) > 0 {
		return false, false
	}
	if pd.UsePrice || snap != nil && snap.EstimatedFixedPrice != nil {
		// Bound token cost using the same output quantity as the reservation.
		sell := pd.ModelPrice
		if snap != nil {
			sell = snap.EstimatedQuotaBeforeGroup / snap.QuotaPerUnit
		}
		limit, explicit, err := distributionOutput(info)
		if err != nil {
			return true, true
		}
		p := float64(info.GetEstimatePromptTokens())
		if !explicit {
			limit = 0
		}
		completion, cache := model.PurchaseTokenRatios(price)
		cost := input * 2 * (p*max(1, cache) + limit*completion)
		if expr != "" {
			_, high, ok := mixedTokenRange(expr, p, limit, req)
			if !ok {
				return high >= 0 && belowCost(sell, scale, high/1e6), false
			}
			cost = high
		}
		if belowCost(sell, scale, cost/1e6) {
			return true, true
		}
		return false, explicit
	}
	return tokenPriceBelow(info, price, scale, expr, input, req)
}

func taskPurchaseBelow(snap *billingexpr.BillingSnapshot, expr string, perCall bool, call float64, scale decimal.Decimal) (bool, bool) {
	cost := call
	for key := range billingexpr.UsedUsageKeys(expr) {
		if _, exists := snap.UsageFacts[key]; !exists {
			return false, false
		}
	}
	if expr != "" {
		var err error
		cost, _, err = billingexpr.RunExprWithRequest(expr, billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: snap.UsageFacts})
		if err != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
			return false, false
		}
	} else if !perCall {
		return false, false
	}
	return belowCost(snap.EstimatedQuotaBeforeGroup, scale, cost*snap.QuotaPerUnit), true
}

func fixedPurchaseBelow(info *relaycommon.RelayInfo, req billingexpr.RequestInput, call float64, scale decimal.Decimal) (bool, bool) {
	pd, snap := info.PriceData, info.TieredBillingSnapshot

	if scale.IsZero() {
		return call > 0, true
	}
	if pd.UsePrice {
		return belowCost(pd.ModelPrice, scale, call), true
	}
	if snap != nil && snap.EstimatedFixedPrice != nil {
		return belowCost(snap.EstimatedQuotaBeforeGroup, scale, call*snap.QuotaPerUnit), true
	}
	// Token retail against a fixed upstream price: only input is guaranteed.
	input := float64(info.GetEstimatePromptTokens())
	revenue := input * pd.ModelRatio * min(1, pd.CacheRatio) / common.QuotaPerUnit
	if snap != nil {
		low, _, ok := mixedTokenRange(snap.ExprString, input, 0, req)
		if !ok {
			return low >= 0 && belowCost(low/1e6, scale, call), false
		}
		revenue = low / 1e6
	}
	return belowCost(revenue, scale, call), true
}

// Before dispatch cache hits are unknown. Check both uncached and fully
// cached input, using the same token normalization as the settlement path.
func mixedTokenRange(expr string, input, output float64, req billingexpr.RequestInput) (float64, float64, bool) {
	low, high := math.Inf(1), -1.0
	scenarios := distributorScenarios(input, output, expr)
	complete := scenarios.evaluate(input, billingexpr.UsedVars(expr), func(p billingexpr.TokenParams) bool {
		v, _, err := billingexpr.RunExprWithRequest(expr, p, req)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
			return false
		}
		low, high = min(low, v), max(high, v)
		return true
	})
	if high < 0 {
		return -1, -1, false
	}
	return low, high, complete
}

type tokenCostProbe struct {
	key              string
	usage            dto.Usage
	upstream, retail float64
}

func tokenCostProbes(info *relaycommon.RelayInfo, completion, cache float64) []tokenCostProbe {
	pd := info.PriceData
	return []tokenCostProbe{
		{"p", dto.Usage{PromptTokens: 1}, 1, 1},
		{"c", dto.Usage{CompletionTokens: 1}, completion, pd.CompletionRatio},
		{"cr", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 1}}, cache, pd.CacheRatio},
		{"cc", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 1}}, 0, pd.CacheCreationRatio},
		{"cc1h", dto.Usage{UsageSemantic: "anthropic", ClaudeCacheCreation1hTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CachedCreationTokens: 1}}, 0, pd.CacheCreation1hRatio},
		{"cc12h", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CacheWriteTokens: 1, CacheWriteTokensDetails: &dto.CacheWriteTokenDetails{TTL12hTokens: 1}}}, 0, pd.CacheCreation12hRatio},
		{"img", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{ImageTokens: 1}}, 0, pd.ImageRatio},
		{"img_cr", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 1, ImageTokens: 1, CachedTokensDetails: &dto.CachedTokenDetails{ImageTokens: common.GetPointer(1)}}}, cache, pd.CacheRatio},
		{"img_o", dto.Usage{CompletionTokens: 1, CompletionTokenDetails: dto.OutputTokenDetails{ImageTokens: 1}}, 0, pd.CompletionRatio},
		{"ai", dto.Usage{PromptTokens: 1, PromptTokensDetails: dto.InputTokenDetails{AudioTokens: 1}}, 0, pd.AudioRatio},
		{"ao", dto.Usage{CompletionTokens: 1, CompletionTokenDetails: dto.OutputTokenDetails{AudioTokens: 1}}, 0, pd.AudioRatio * pd.AudioCompletionRatio},
	}
}

func tokenPriceBelow(info *relaycommon.RelayInfo, price map[string]any, scale decimal.Decimal, expr string, input float64, req billingexpr.RequestInput) (bool, bool) {
	pd, snap := info.PriceData, info.TieredBillingSnapshot
	completion, cache := model.PurchaseTokenRatios(price)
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
	for _, probe := range tokenCostProbes(info, completion, cache) {
		if probe.key != "p" && probe.key != "c" && !used[probe.key] && !local[probe.key] && probe.key != "cr" {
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
		if belowCost(sell, scale, buy) {
			return true, true
		}
	}
	if expr == "" && snap == nil {
		return false, true
	}
	var localExpr string
	if snap != nil {
		localExpr = snap.ExprString
	}
	prompt := float64(info.GetEstimatePromptTokens())
	output, explicit, err := distributionOutput(info)
	if err != nil {
		return true, true
	}
	scenarios := distributorScenarios(prompt, output, expr, localExpr)
	if !scenarios.conditional && len(scenarios.lengths) == 1 && len(scenarios.outputs) <= 2 && len(scenarios.hits) <= 2 && scenarios.complete {
		return false, true
	}
	// Evaluate the same physical usage on both sides of a threshold.
	loss := false
	categories := map[string]bool{"cr": true}
	maps.Copy(categories, used)
	maps.Copy(categories, local)
	complete := scenarios.evaluate(prompt, categories, func(p billingexpr.TokenParams) bool {
		usage := distributorSampleUsage(p)
		claude := usage.UsageSemantic == "anthropic"
		cost := input * 2 * (p.P + cache*(p.CR+p.ImgCR) + completion*p.C)
		sale := pd.ModelRatio * 1e6 / common.QuotaPerUnit * (p.P + pd.CacheRatio*(p.CR+p.ImgCR) + pd.CompletionRatio*(p.C+p.ImgO) +
			pd.CacheCreationRatio*p.CC + pd.CacheCreation1hRatio*p.CC1h + pd.CacheCreation12hRatio*p.CC12h +
			pd.ImageRatio*p.Img + pd.AudioRatio*(p.AI+pd.AudioCompletionRatio*p.AO))
		if expr != "" {
			q := service.BuildTieredTokenParams(&usage, claude, used)
			cost, _, err = billingexpr.RunExprWithRequest(expr, q, req)
			if err != nil || cost < 0 || math.IsNaN(cost) || math.IsInf(cost, 0) {
				return false
			}
		}
		if snap != nil {
			q := service.BuildTieredTokenParams(&usage, claude, local)
			sale, _, err = billingexpr.RunExprWithRequest(localExpr, q, req)
			if err != nil || sale < 0 || math.IsNaN(sale) || math.IsInf(sale, 0) {
				return false
			}
		}
		loss = belowCost(sale, scale, cost)
		return !loss
	})
	return loss, loss || complete && (explicit || !scenarios.outputTier)
}

// Reserve requested output in addition to estimated input. For requests
// without a ceiling use the Claude model default or an 8K risk estimate.
// No client parameters or final settlement quantities are changed.
func distributionReserve(info *relaycommon.RelayInfo) (int, error) {
	pd := info.PriceData
	if pd.UsePrice {
		return pd.QuotaToPreConsume, nil
	}
	output, _, err := distributionOutput(info)
	if err != nil {
		return 0, err
	}
	if output == 0 {
		return max(pd.QuotaToPreConsume, 1), nil
	}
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

func distributionOutput(info *relaycommon.RelayInfo) (float64, bool, error) {
	var limit uint
	n := 1
	switch r := info.Request.(type) {
	case *dto.GeneralOpenAIRequest:
		limit = max(lo.FromPtr(r.MaxTokens), lo.FromPtr(r.MaxCompletionTokens))
		n = lo.FromPtrOr(r.N, 1)
	case *dto.OpenAIResponsesRequest:
		limit = lo.FromPtr(r.MaxOutputTokens)
	case *dto.ClaudeRequest:
		limit = max(lo.FromPtr(r.MaxTokens), lo.FromPtr(r.MaxTokensToSample))
	case *dto.GeminiChatRequest:
		limit = lo.FromPtr(r.GenerationConfig.MaxOutputTokens)
		n = lo.FromPtrOr(r.GenerationConfig.CandidateCount, 1)
	default:
		return 0, false, nil
	}
	explicit := limit > 0
	if limit == 0 {
		limit = 8192
		if _, claude := info.Request.(*dto.ClaudeRequest); claude {
			limit = uint(max(1, model_setting.GetClaudeSettings().GetDefaultMaxTokens(info.OriginModelName)))
		}
	}
	// Bound the combined quantity before multiplication, including default ceilings.
	if n < 1 || uint(n) > common.MaxQuota/limit {
		return 0, false, fmt.Errorf("n ≥ 1, candidateCount ≥ 1, n × max_tokens ≤ %d, candidateCount × maxOutputTokens ≤ %d", common.MaxQuota, common.MaxQuota)
	}
	return float64(limit * uint(n)), explicit, nil
}
