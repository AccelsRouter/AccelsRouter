package controller

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
)

// The context key under which FetchUpstreamRatios hands each upstream's price
// list to a func(name string, data map[string]any).
const customUpstreamPriceSinkKey = "custom_upstream_price_sink"

// customChannelListPriceSource stands for the catalog's resolved price of a
// model: each vendor's own list price, a manual entry first.
const customChannelListPriceSource = "*"

// baiduInternationalChannelPrice returns verified prices from Baidu's
// international BC, BG, BO, BO-CHAT and BS tables, in USD per million tokens.
func baiduInternationalChannelPrice(host, name string, at time.Time) (customVendorPrice, bool) {
	if !strings.HasSuffix(host, ".aigc.exp.bcevod.com") {
		return customVendorPrice{}, false
	}
	if slices.Contains(customOpenAIImageModels, name) {
		price := customOpenAIImagePrice()
		price.Provider = "Baidu VOD international BO"
		return price, true
	}
	if rate, ok := baiduInternationalClaudePrices[name]; ok {
		tier := customVendorTier{Input: rate[0], Output: &rate[1], CacheRead: &rate[2]}
		tiers := []customVendorTier{tier}
		if name == "claude-haiku-5-5" {
			highOutput, highCache := 2.5, 0.05
			tiers[0].Upper = 100000
			tiers = append(tiers, customVendorTier{Input: 0.50, Output: &highOutput, CacheRead: &highCache})
		}
		return customVendorPrice{
			Provider: "Baidu VOD international BC", Input: tier.Input,
			Output: tier.Output, CacheRead: tier.CacheRead, Tiers: tiers,
		}, true
	}
	if strings.HasPrefix(name, "gemini-") {
		return baiduInternationalGeminiPrice(name, at)
	}
	if rates, ok := baiduInternationalChatPrices[name]; ok {
		// The 6.2 table's 12-hour write price is twice the 30-minute
		// price, which is also the engine's default for GPT models.
		tiers := make([]customVendorTier, 0, len(rates))
		for _, rate := range rates {
			input, cache, write, output := rate[0], rate[1], rate[2], rate[3]
			tiers = append(tiers, customVendorTier{Input: input, Output: &output, CacheRead: &cache, CacheWrite: &write})
		}
		tiers[0].Upper = 272000
		return customVendorPrice{
			Provider: "Baidu VOD international BO-CHAT", Input: tiers[0].Input,
			Output: tiers[0].Output, CacheRead: tiers[0].CacheRead, Tiers: tiers,
		}, true
	}
	switch name {
	case "doubao-seedance-2-5-260628", "doubao-seedance-2-0-260128":
		// International BS pricing table. It lists no 4K rate.
		// https://tcnxnzs113h4.feishu.cn/wiki/TWrnwIs84i1Cthk3USuc1p36nlb
		standard, standardWithVideo, hd, hdWithVideo := 12.84, 7.68, 14.04, 8.4
		if name == "doubao-seedance-2-0-260128" {
			standard, standardWithVideo, hd, hdWithVideo = 8.4, 5.16, 9.24, 5.64
		}
		tiers := customArkVideoTiers([]string{"480p", "720p"}, "none", standard)
		tiers = append(tiers, customArkVideoTiers([]string{"480p", "720p"}, "video", standardWithVideo)...)
		tiers = append(tiers, customArkVideoTiers([]string{"1080p"}, "none", hd)...)
		tiers = append(tiers, customArkVideoTiers([]string{"1080p"}, "video", hdWithVideo)...)
		return customArkUsagePrice("Baidu VOD international BS", tiers, 1, "tokens")
	default:
		return customVendorPrice{}, false
	}
}

// customChannelVendorSource names the vendor price catalog source that lists
// what a channel pointed at a vendor's own API is charged, or "" for a channel
// of another kind. Baidu's model service (the AIGC endpoints of its VOD
// product) does not expose a machine-readable pricing endpoint. Its verified regional
// rates take precedence over the general vendor catalog.
func customChannelVendorSource(baseURL string) string {
	parsed, err := url.Parse(baseURL)
	if err != nil {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	switch {
	case strings.HasSuffix(host, ".bytepluses.com"):
		return "byteplus"
	case strings.HasSuffix(host, ".volces.com"):
		return "volcengine"
	case isCustomMioRouterHost(host):
		return "miorouter"
	case strings.HasSuffix(host, ".bcevod.com"), strings.HasPrefix(host, "vod") && strings.HasSuffix(host, ".baidubce.com"):
		return customChannelListPriceSource
	}
	return ""
}

// recordCustomChannelPrices records what every enabled channel charges for
// the models it serves, under the names the upstream knows them by, and
// returns how many prices changed. A channel's own price list is read the way
// the price sync reads it. For Baidu VOD international it uses the documented
// regional prices or manual overrides. A channel whose list cannot be read
// keeps its recorded prices.
func recordCustomChannelPrices(ctx context.Context) (int, error) {
	// Platform channels only: a BYOK channel's address is its owner's choice
	// and its price list says nothing about what the platform pays.
	channels, err := model.GetPlatformChannels()
	if err != nil {
		return 0, err
	}
	var upstreams []dto.UpstreamDTO
	for _, channel := range channels {
		if channel.Status != common.ChannelStatusEnabled || !strings.HasPrefix(channel.GetBaseURL(), "http") {
			continue
		}
		// Baidu's model service and MioRouter expose no upstream
		// /api/pricing endpoint to ask for.
		vendorSource := customChannelVendorSource(channel.GetBaseURL())
		if vendorSource == customChannelListPriceSource || vendorSource == "miorouter" {
			continue
		}
		upstream := dto.UpstreamDTO{ID: channel.Id, Name: channel.Name, BaseURL: channel.GetBaseURL()}
		if channel.Type == constant.ChannelTypeOpenRouter {
			upstream.Endpoint = "openrouter"
		}
		upstreams = append(upstreams, upstream)
	}
	lists := make(map[string]map[string]any)
	if len(upstreams) > 0 {
		body, err := common.Marshal(map[string]any{"upstreams": upstreams, "timeout": 30})
		if err != nil {
			return 0, err
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, "/", bytes.NewReader(body))
		if err != nil {
			return 0, err
		}
		request.Header.Set("Content-Type", "application/json")
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = request
		c.Set(customUpstreamPriceSinkKey, func(name string, data map[string]any) { lists[name] = data })
		FetchUpstreamRatios(c)
	}
	var catalog []model.CustomVendorPrice
	if err := model.DB.Where("source IN ?", []string{"byteplus", "volcengine", "miorouter"}).Find(&catalog).Error; err != nil {
		return 0, err
	}
	listed := make(map[string]customVendorPrice, len(catalog))
	for _, row := range catalog {
		listed[row.Source+"\n"+row.ModelName] = customVendorPriceFromRow(row)
	}
	for name, price := range fetchCustomMioRouterVendorPrices() {
		key := "miorouter\n" + name
		if _, exists := listed[key]; !exists {
			listed[key] = price
		}
	}
	resolved, manual, err := resolveCustomVendorPrices()
	if err != nil {
		return 0, err
	}
	now := common.GetTimestamp()
	changed := 0
	for _, channel := range channels {
		if channel.Status != common.ChannelStatusEnabled {
			continue
		}
		mapping := map[string]string{}
		if text := channel.GetModelMapping(); text != "" && text != "{}" {
			_ = common.UnmarshalJsonStr(text, &mapping)
		}
		list, read := lists[fmt.Sprintf("%s(%d)", channel.Name, channel.Id)]
		source := customChannelVendorSource(channel.GetBaseURL())
		baseURL, _ := url.Parse(channel.GetBaseURL())
		prices := make(map[string]map[string]any)
		for _, served := range channel.GetModels() {
			name := served
			if mapped := mapping[served]; mapped != "" {
				name = mapped
			}
			candidate := modelPricingSyncValues(list, name)
			_, hasRatio := candidate["model_ratio"]
			_, hasPrice := candidate["model_price"]
			_, hasExpression := candidate[billing_setting.BillingExprField]
			if hasRatio || hasPrice || hasExpression {
				prices[name] = candidate
				continue
			}
			var row customVendorPrice
			var found bool
			if source == customChannelListPriceSource && baseURL != nil {
				row, found = baiduChannelListPrice(strings.ToLower(baseURL.Hostname()), name, time.Unix(now, 0), resolved, manual)
			} else {
				// ByteDance lists a model family once; a dated snapshot costs the same.
				row, found = listed[source+"\n"+name]
				if !found {
					row, found = listed[source+"\n"+customArkSnapshotDate.ReplaceAllString(name, "")]
				}
			}
			if !found {
				continue
			}
			if expr, ok := customVendorSyncExpr(name, row); ok {
				prices[name] = map[string]any{
					billing_setting.BillingModeField: billing_setting.BillingModeTieredExpr,
					billing_setting.BillingExprField: expr,
				}
			}
		}
		internationalBaidu := source == customChannelListPriceSource && baseURL != nil &&
			strings.HasSuffix(strings.ToLower(baseURL.Hostname()), ".aigc.exp.bcevod.com")
		if len(prices) == 0 && !internationalBaidu {
			continue
		}
		// Withdraw stale estimates from international channels when the
		// documented rates cannot price their configured models.
		added, err := model.RecordCustomChannelPrices(channel.Id, prices, read || internationalBaidu, now)
		if err != nil {
			return changed, err
		}
		changed += added
	}
	return changed, nil
}

// ListCustomChannelPrices returns the recorded prices of the channels, newest
// first: every price a channel charged for a model and when it took effect.
// channel_id narrows it to one channel.
func ListCustomChannelPrices(c *gin.Context) {
	query := model.DB.Model(&model.CustomChannelPrice{}).Order("effective_at desc, id desc").Limit(2000)
	if id, err := strconv.Atoi(c.Query("channel_id")); err == nil && id > 0 {
		query = query.Where("channel_id = ?", id)
	}
	var rows []model.CustomChannelPrice
	if err := query.Find(&rows).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": rows})
}
