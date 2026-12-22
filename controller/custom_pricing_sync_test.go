package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConvertCustomAlibabaModelsToBillingExpr(t *testing.T) {
	tokenTier := func(rangeName, in, out string) customAlibabaPriceTier {
		return customAlibabaPriceTier{RangeName: rangeName, Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: in, PriceUnit: "per million tokens"},
			{Type: "output_token", Price: out, PriceUnit: "per million tokens"},
		}}
	}
	models := []customAlibabaModel{
		{Model: "flat", Prices: []customAlibabaPriceTier{tokenTier("Default", "2", "8")}},
		{Model: "tiered", Prices: []customAlibabaPriceTier{tokenTier("128k<Input<=256k", "1.2", "6"), tokenTier("Input<=32k", "0.4", "1.6"), tokenTier("32k<Input<=128k", "0.8", "3.2")}},
		{Model: "image", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{{Type: "image_number", Price: "0.03", PriceUnit: "per image"}}}}},
		{Model: "cache-item", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: "1", PriceUnit: "per million tokens"},
			{Type: "output_token", Price: "2", PriceUnit: "per million tokens"},
			{Type: "cached_token", Price: "0.1", PriceUnit: "per million tokens"},
		}}}},
		{Model: "odd-range", Prices: []customAlibabaPriceTier{tokenTier("Default", "1", "2"), tokenTier("Input<=32k", "1", "2")}},
		{Model: "negative", Prices: []customAlibabaPriceTier{tokenTier("Default", "-1", "2")}},
		{Model: "no-prices"},
	}

	got := convertCustomAlibabaModelsToBillingExpr(models)
	require.NotNil(t, got)
	exprs := got["billing_expr"].(map[string]string)
	modes := got["billing_mode"].(map[string]string)

	assert.Equal(t, map[string]string{
		"flat":   `tier("base", p * 2 + c * 8)`,
		"tiered": `len <= 32768 ? tier("le32k", p * 0.4 + c * 1.6) : len <= 131072 ? tier("le128k", p * 0.8 + c * 3.2) : tier("le256k", p * 1.2 + c * 6)`,
		"image":  `tier("image", fixed(0.03)) * image_count`,
	}, exprs)
	for name := range exprs {
		assert.Equal(t, "tiered_expr", modes[name])
	}
	assert.Equal(t, map[string]string{
		"cache-item": "unsupported price item cached_token (per million tokens, standard)",
		"odd-range":  `unreadable input range "Default"`,
		"negative":   "unreadable price of input_token",
		"no-prices":  "Model Studio lists no price",
	}, got[customPricingSkippedField])
	assert.Nil(t, convertCustomAlibabaModelsToBillingExpr(models[3:]))
}

func TestCustomPricingSyncHostMatching(t *testing.T) {
	assert.True(t, isCustomAlibabaIntlBaseURL("https://dashscope-intl.aliyuncs.com"))
	assert.True(t, isCustomAlibabaIntlBaseURL("https://DashScope-Intl.aliyuncs.com/compatible-mode"))
	assert.False(t, isCustomAlibabaIntlBaseURL("https://dashscope.aliyuncs.com"))
	assert.False(t, isCustomAlibabaIntlBaseURL("https://dashscope-intl.aliyuncs.com.evil.example"))

	assert.True(t, isCustomBytePlusBaseURL("https://ark.ap-southeast.bytepluses.com/api/v3"))
	assert.False(t, isCustomBytePlusBaseURL("https://ark.cn-beijing.volces.com"))
	assert.False(t, isCustomBytePlusBaseURL("https://bytepluses.com.evil.example"))
}

func TestFetchCustomAlibabaModelsPaginatesWithBearerKey(t *testing.T) {
	prevDelay, prevBase := customAlibabaPageDelay, customAlibabaRetryBase
	customAlibabaPageDelay, customAlibabaRetryBase = 0, time.Millisecond
	t.Cleanup(func() {
		customAlibabaPageDelay, customAlibabaRetryBase = prevDelay, prevBase
	})

	pages := map[string]string{
		"1": `{"success":true,"output":{"total":3,"models":[{"model":"a"},{"model":"b"}]}}`,
		"2": `{"success":true,"output":{"total":3,"models":[{"model":"c"}]}}`,
	}
	page2Calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/api/v1/models", r.URL.Path)
		assert.Equal(t, "Bearer sk-test", r.Header.Get("Authorization"))
		pageNo := r.URL.Query().Get("page_no")
		if pageNo == "2" {
			page2Calls++
			if page2Calls == 1 {
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(http.StatusTooManyRequests)
				return
			}
		}
		_, _ = w.Write([]byte(pages[pageNo]))
	}))
	defer server.Close()

	models, err := fetchCustomAlibabaModels(t.Context(), server.Client(), server.URL, "sk-test")
	require.NoError(t, err)
	require.Len(t, models, 3)
	assert.Equal(t, "c", models[2].Model)
	assert.Equal(t, 2, page2Calls)
}

func TestConvertCustomBytePlusPricesToBillingExpr(t *testing.T) {
	token := func(typ string, price float64) customBytePlusChargeItem {
		return customBytePlusChargeItem{Type: typ, OriginalPrice: price, UnitCode: "K tokens"}
	}
	piece := func(typ string, price float64) customBytePlusChargeItem {
		return customBytePlusChargeItem{Type: typ, OriginalPrice: price, UnitCode: "Piece"}
	}
	models := []customBytePlusModelPrice{
		{FoundationModelName: "flat", ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.0005), token("InferenceCompletion", 0.0025), token("ContextSessionHit", 0.0001), token("BatchInferencePrompt", 0.00025)}},
		{FoundationModelName: "tiered", MultiChargeItems: []customBytePlusPriceTier{
			{MaxPromptTokens: 0, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.0005), token("InferenceCompletion", 0.004)}},
			{MaxPromptTokens: 131072, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.00025), token("InferenceCompletion", 0.002), token("AudioPrompt", 0.00375)}},
		}},
		{FoundationModelName: "image", ChargeItems: []customBytePlusChargeItem{piece("Inference", 1), piece("T2ICompletion", 0.04), piece("I2ICompletion", 0.04)}},
		{FoundationModelName: "image-sizes", ChargeItems: []customBytePlusChargeItem{piece("ToICompletion", 0.045), piece("ToILargeCompletion", 0.09)}},
		{FoundationModelName: "video", ChargeItems: []customBytePlusChargeItem{token("V2VCompletion", 0.0043)}},
		{FoundationModelName: "no-completion", ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.1)}},
		{FoundationModelName: "inverted-tiers", MultiChargeItems: []customBytePlusPriceTier{
			{MaxPromptTokens: 0, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 1), token("InferenceCompletion", 2)}},
			{MaxPromptTokens: 0, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 1), token("InferenceCompletion", 2)}},
		}},
		{FoundationModelName: "single-tier", MultiChargeItems: []customBytePlusPriceTier{
			{MaxPromptTokens: 128000, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.001), token("InferenceCompletion", 0.002)}},
		}},
		{FoundationModelName: "bounded-tiers", MultiChargeItems: []customBytePlusPriceTier{
			{MaxPromptTokens: 256000, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.001), token("InferenceCompletion", 0.003)}},
			{MaxPromptTokens: 128000, ChargeItems: []customBytePlusChargeItem{token("InferencePrompt", 0.0005), token("InferenceCompletion", 0.002)}},
		}},
	}

	got := convertCustomBytePlusPricesToBillingExpr(models, nil)
	require.NotNil(t, got)
	assert.Equal(t, map[string]string{
		"flat":          `tier("base", p * 0.5 + c * 2.5 + cr * 0.1)`,
		"tiered":        `len <= 131072 ? tier("le131072", p * 0.25 + c * 2 + ai * 3.75) : tier("top", p * 0.5 + c * 4)`,
		"image":         `tier("image", fixed(0.04)) * image_count`,
		"single-tier":   `tier("base", p * 1 + c * 2)`,
		"bounded-tiers": `len <= 128000 ? tier("le128000", p * 0.5 + c * 2) : tier("top", p * 1 + c * 3)`,
	}, got["billing_expr"])
	assert.Nil(t, convertCustomBytePlusPricesToBillingExpr(models[3:7], nil))

	listPrices, err := parseCustomBytePlusVendorPricing(customVendorFixture(t, "byteplus.md"))
	require.NoError(t, err)
	listPrices["flat"] = customVendorTestPrice(99, 99)
	seedream := customBytePlusModelPrice{FoundationModelName: "dola-seedream-5-0-pro-260628",
		ChargeItems: []customBytePlusChargeItem{piece("T2ICompletion", 0.09)}}
	got = convertCustomBytePlusPricesToBillingExpr(append(models, seedream), listPrices)
	exprs := got[billing_setting.BillingExprField].(map[string]string)
	assert.Equal(t, `tier("base", p * 0.5 + c * 2.5 + cr * 0.1)`, exprs["flat"])
	assert.Contains(t, exprs["dreamina-seedance-2-0-fast-260128"], `u("video_input")`)
	assert.Contains(t, exprs["dola-seedream-5-0-pro-260628"], `u("layer_decomposition")`)
	assert.Contains(t, exprs["skylark-embedding-vision"], "img * 0.325")
}

func TestBytePlusSeedanceOnlineVideoPrices(t *testing.T) {
	// Separate 480p and 720p columns push 4K to the fourth online column.
	// A repeated resolution in the offline column must not override its price.
	const page = `**Input without video**

|Model |<br>Online inference<br> ||||Offline inference |
|---|---|---|---|---|---|
| |480p |720p |1080p |<br>4K<br> |720p |
|dreamina\-seedance\-2\-5\-flash\-261115 |$7.00 |$7.00 |Not supported |Not supported |$1 |
|dreamina-seedance-2-6-261215 |Not supported |$11.70 |$12.80 |$5.20 |$1 |
|dreamina-seedance-2-6-flash-261215 |Not supported |$4.70 |$4.20 |Not supported |$1 |

**Input with video**

|Model |Online inference ||||Offline inference |
|---|---|---|---|---|---|
| |480p |720p |1080p |4K |720p |
|dreamina-seedance-2-5-flash-261115 |$4.30 |$4.30 |Not supported |Not supported |$1 |
|dreamina-seedance-2-6-261215 |Not supported |$7.00 |$7.70 |$3.20 |$1 |
|dreamina-seedance-2-6-flash-261215 |Not supported |$2.80 |$2.50 |Not supported |$1 |`
	prices, err := parseCustomBytePlusVendorPricing([]byte(page))
	require.NoError(t, err)
	syncData := convertCustomBytePlusPricesToBillingExpr(nil, prices)
	require.NotNil(t, syncData)
	exprs := syncData[billing_setting.BillingExprField].(map[string]string)
	for _, tc := range []struct {
		model, resolution string
		none, video       float64
	}{
		{"dreamina-seedance-2-5-flash-261115", "480p", 7, 4.3},
		{"dreamina-seedance-2-5-flash-261115", "720p", 7, 4.3},
		{"dreamina-seedance-2-6-261215", "720p", 11.7, 7},
		{"dreamina-seedance-2-6-261215", "1080p", 12.8, 7.7},
		{"dreamina-seedance-2-6-261215", "4k", 5.2, 3.2},
		{"dreamina-seedance-2-6-flash-261215", "720p", 4.7, 2.8},
		{"dreamina-seedance-2-6-flash-261215", "1080p", 4.2, 2.5},
	} {
		require.Contains(t, exprs, tc.model)
		for input, want := range map[string]float64{"none": tc.none, "video": tc.video} {
			facts := map[string]any{"tokens": 1_000_000.0, "resolution": tc.resolution, "video_input": input}
			cost, trace, err := billingexpr.RunExprWithRequest(exprs[tc.model], billingexpr.TokenParams{}, billingexpr.RequestInput{Usage: facts})
			require.NoError(t, err)
			assert.Equal(t, tc.resolution+"·"+input, trace.MatchedTier, tc.model)
			assert.InDelta(t, want, cost, 1e-9, "%s %s %s", tc.model, tc.resolution, input)
		}
	}

	incomplete, err := parseCustomBytePlusVendorPricing([]byte(strings.Replace(page, "$3.20", "-", 1)))
	require.NoError(t, err)
	partial := convertCustomBytePlusPricesToBillingExpr(nil, incomplete)
	require.NotNil(t, partial)
	assert.NotContains(t, partial[billing_setting.BillingExprField], "dreamina-seedance-2-6-261215", "do not offer an incomplete 4K price")
}

func TestFetchCustomBytePlusPricesFollowsReportedTotal(t *testing.T) {
	for _, truncated := range []bool{false, true} {
		t.Run(map[bool]string{false: "short intermediate page", true: "premature empty page"}[truncated], func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body struct{ PageNumber int }
				if !assert.NoError(t, common.DecodeJson(r.Body, &body)) {
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				var page customBytePlusPricingPage
				page.Result.TotalCount = 2
				switch body.PageNumber {
				case 1:
					page.Result.Items = []customBytePlusModelPrice{{FoundationModelName: "first"}}
				case 2:
					if !truncated {
						page.Result.Items = []customBytePlusModelPrice{{FoundationModelName: "second"}}
					}
				default:
					t.Error("unexpected additional page")
				}
				data, err := common.Marshal(page)
				assert.NoError(t, err)
				_, _ = w.Write(data)
			}))
			t.Cleanup(server.Close)
			prices, err := fetchCustomBytePlusModelPrices(t.Context(), server.Client(), server.URL, "access", "secret")
			if truncated {
				require.ErrorContains(t, err, "stopped at 1 of 2 entries")
				assert.Nil(t, prices)
				return
			}
			require.NoError(t, err)
			require.Len(t, prices, 2)
			assert.Equal(t, "second", prices[1].FoundationModelName)
		})
	}
}

func TestCustomBytePlusRequestSigning(t *testing.T) {
	req, err := http.NewRequest(http.MethodPost, "https://"+customBytePlusPricingHost+"/?"+customBytePlusPricingQuery, nil)
	require.NoError(t, err)
	signCustomBytePlusRequest(req, []byte(`{}`), "AKTEST", "secret", time.Date(2026, 10, 29, 9, 0, 0, 0, time.UTC))
	assert.Equal(t, "20261029T090000Z", req.Header.Get("X-Date"))
	assert.Contains(t, req.Header.Get("Authorization"), "HMAC-SHA256 Credential=AKTEST/20261029/ap-southeast-1/ark/request, SignedHeaders=content-type;host;x-content-sha256;x-date, Signature=")
}

func TestConvertCustomAlibabaModelsRealResponseShape(t *testing.T) {
	const body = `{"success":true,"output":{"models":[
{"model":"qwen3.8-max","prices":[{"range_name":"Default","prices":[
{"type":"input_token","price":"2","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"output_token","price":"6","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"input_token_cache","price":"0.25","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"input_token_batch","price":"1","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"output_token_batch","price":"3","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"input_token_cache_creation_5m","price":"2.5","price_unit":"Per 1M tokens","time_band":"standard"},
{"type":"input_token_cache_read","price":"0.17","price_unit":"Per 1M tokens","time_band":"standard"}]}]},
{"model":"peaky","prices":[{"range_name":"Default","prices":[
{"type":"input_token","price":"1","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"output_token","price":"2","price_unit":"Per 1M tokens","time_band":"peak"}]}]},
{"model":"deepseek-v4.1-flash","provider":"deepseek","prices":[{"range_name":"Default","prices":[
{"type":"input_token","price":"0.44","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"output_token","price":"1.32","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"input_token_cache","price":"0.044","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"input_token","price":"0.22","price_unit":"Per 1M tokens","time_band":"off_peak"},
{"type":"output_token","price":"0.66","price_unit":"Per 1M tokens","time_band":"off_peak"},
{"type":"input_token_cache","price":"0.022","price_unit":"Per 1M tokens","time_band":"off_peak"}]}]},
{"model":"qwen-timed","provider":"qwen","prices":[{"range_name":"Default","prices":[
{"type":"input_token","price":"1","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"output_token","price":"2","price_unit":"Per 1M tokens","time_band":"peak"},
{"type":"input_token","price":"0.5","price_unit":"Per 1M tokens","time_band":"off_peak"},
{"type":"output_token","price":"1","price_unit":"Per 1M tokens","time_band":"off_peak"}]}]},
{"model":"wan2.7-image","provider":"wan","prices":[{"range_name":"Default","prices":[
{"type":"image_number","price":"0.03","price_unit":"Per image","time_band":"standard"}]}]},
{"model":"wan3.0-video","provider":"wan","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio_480p","price":"0.05","price_unit":"Per second","time_band":"standard"},
{"type":"video_ratio_720p","price":"0.1","price_unit":"Per second","time_band":"standard"},
{"type":"video_ratio_1080p","price":"0.2","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"wanx2.1-t2v-plus","provider":"wan","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio","price":"0.1","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"wan2.7-t2v","provider":"wan","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio_720p","price":"0.1","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"wan2.6-i2v-flash","provider":"wan","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio_720p","price":"0.05","price_unit":"Per second","time_band":"standard"},
{"type":"video_ratio_1080p","price":"0.075","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"happyhorse-1.0-t2v","provider":"happyhorse","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio_720p","price":"0.14","price_unit":"Per second","time_band":"standard"},
{"type":"video_ratio_1080p","price":"0.24","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"unserved-video-1","provider":"happyhorse","prices":[{"range_name":"Default","prices":[
{"type":"video_ratio_720p","price":"0.14","price_unit":"Per second","time_band":"standard"}]}]},
{"model":"free-input-only","prices":[{"range_name":"Default","prices":[
{"type":"input_token","price":"0","price_unit":"Per 1M tokens","time_band":null}]}]}]}}`
	var page customAlibabaModelsPage
	require.NoError(t, common.Unmarshal([]byte(body), &page))
	got := convertCustomAlibabaModelsToBillingExpr(page.Output.Models)
	exprs := got[billing_setting.BillingExprField].(map[string]string)
	assert.Equal(t, `tier("base", p * 2 + c * 6 + cr * 0.25 + cc * 2.5)`, exprs["qwen3.8-max"])
	// DeepSeek models priced by time of day charge the peak price 08:00-22:00 Beijing time.
	timed := `hour("Asia/Shanghai") >= 8 && hour("Asia/Shanghai") < 22 ? tier("peak", p * 0.44 + c * 1.32 + cr * 0.044) : tier("off_peak", p * 0.22 + c * 0.66 + cr * 0.022)`
	assert.Equal(t, timed, exprs["deepseek-v4.1-flash"])
	assert.NoError(t, billing_setting.SmokeTestExpr(timed))
	// The alibaba task plugin serves this model, so its price reads the plugin's image_count fact.
	assert.Equal(t, `tier("image", u("image_count") * 0.03)`, exprs["wan2.7-image"])
	assert.Empty(t, customBillingExprError("wan2.7-image", exprs["wan2.7-image"]))
	// A video model is billed per second at the price of each resolution its plugin declares.
	video := `u("resolution") == "480P" ? tier("480P", u("seconds") * 0.05) : u("resolution") == "720P" ? tier("720P", u("seconds") * 0.1) : tier("1080P", u("seconds") * 0.2)`
	assert.Equal(t, video, exprs["wan3.0-video"])
	assert.Empty(t, customBillingExprError("wan3.0-video", video))
	assert.Equal(t, `tier("base", u("seconds") * 0.1)`, exprs["wanx2.1-t2v-plus"])
	// The vod-baidu-task plugin serves HappyHorse and meters its seconds by resolution.
	assert.Equal(t, `u("resolution") == "720P" ? tier("720P", u("seconds") * 0.14) : tier("1080P", u("seconds") * 0.24)`, exprs["happyhorse-1.0-t2v"])
	assert.Equal(t, map[string]string{
		"peaky":            "time-of-day prices without both a peak and an off-peak input and output price",
		"qwen-timed":       "priced by time of day, and the peak hours are only known for DeepSeek models",
		"free-input-only":  "no input and output token price",
		"wan2.7-t2v":       "Model Studio lists no per-second price for 1080P",
		"wan2.6-i2v-flash": "the plugin also prices this model by audio, and Model Studio lists per-second prices by resolution only",
		"unserved-video-1": "priced per second of video, and no task plugin on this gateway meters the seconds of this model",
	}, got[customPricingSkippedField])
}

func TestCustomRemoveChannelModels(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	channel := &model.Channel{Name: "expensive", Key: "k", Status: common.ChannelStatusEnabled, Models: "a,b,c", Group: "default"}
	require.NoError(t, db.Create(channel).Error)
	require.NoError(t, channel.AddAbilities(nil))

	var response struct {
		Success bool
		Message string
	}
	body := map[string]any{"items": []map[string]any{{"channel_id": channel.Id, "models": []string{"b", "missing"}}}}
	modelManagementRequest(t, CustomRemoveChannelModels, http.MethodPost, "/api/channel/remove_models", body, &response)
	require.True(t, response.Success, response.Message)

	var stored model.Channel
	require.NoError(t, db.First(&stored, channel.Id).Error)
	assert.Equal(t, "a,c", stored.Models)
	// The removed model is ignored by the upstream model sync, which would add it back.
	ignored := stored.GetOtherSettings().UpstreamModelUpdateIgnoredModels
	assert.Equal(t, []string{"b"}, ignored)
	pendingAdd, _ := collectPendingUpstreamModelChangesFromModels(stored.GetModels(), []string{"a", "b", "c", "d"}, ignored, nil)
	assert.Equal(t, []string{"d"}, pendingAdd)
	var abilities int64
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ? AND model = ?", channel.Id, "b").Count(&abilities).Error)
	assert.Zero(t, abilities)

	body["items"] = []map[string]any{{"channel_id": 0, "models": []string{"a"}}}
	modelManagementRequest(t, CustomRemoveChannelModels, http.MethodPost, "/api/channel/remove_models", body, &response)
	assert.False(t, response.Success)
}

// ByteDance's two pricing pages: the international one in USD under dated
// model IDs, the mainland China one in CNY under family names. Only the
// standard online inference table counts, only ByteDance's own models, and a
// model priced by time of day is left out.
func TestParseCustomByteDancePricing(t *testing.T) {
	value := func(v float64) *float64 { return &v }

	byteplus, err := parseCustomBytePlusVendorPricing(customVendorFixture(t, "byteplus.md"))
	require.NoError(t, err)
	assert.Equal(t, customVendorPrice{Provider: customVendorBytePlusProvider, Input: 0.5, Output: value(2.5), CacheRead: value(0.1)}, byteplus["dola-seed-2-1-turbo"])
	pro := customVendorPrice{Provider: customVendorBytePlusProvider, Input: 0.5, Output: value(3), CacheRead: value(0.1), Tiers: []customVendorTier{
		{Upper: 128000, Input: 0.5, Output: value(3), CacheRead: value(0.1)},
		{Input: 1, Output: value(6), CacheRead: value(0.2)},
	}}
	assert.Equal(t, pro, byteplus["seed-2-0-pro-260328"])
	assert.Equal(t, pro, byteplus["seed-2-0-pro"], "a model ID also answers without its snapshot date")
	// Audio input is priced in a table of its own.
	expr, ok := customVendorSyncExpr("seed-2-0-lite-260428", byteplus["seed-2-0-lite-260428"])
	require.True(t, ok)
	assert.Equal(t, `len <= 128000 ? tier("base", p * 0.25 + c * 2 + cr * 0.05 + ai * 3.75) : tier("tier_2", p * 0.5 + c * 4 + cr * 0.1 + ai * 7.5)`, expr)
	assert.Equal(t, customVendorPrice{Provider: customVendorBytePlusProvider, Input: 1.32, Output: value(3.96), CacheRead: value(0.044)}, byteplus["deepseek-v4-pro-ga-260813"])
	assert.Equal(t, customVendorPrice{Provider: customVendorBytePlusProvider, Input: 1.4, Output: value(4.4), CacheRead: value(0.26)}, byteplus["glm-5-2-260617"])
	assert.Equal(t, customVendorPrice{Provider: customVendorBytePlusProvider, Input: 0.15, Output: value(0.5), CacheRead: value(0.03)}, byteplus["glm-5-3-flash-260828"])
	economyExpr, ok := customVendorSyncExpr("deepseek-v4-1-flash-economy-261017", byteplus["deepseek-v4-1-flash-economy-261017"])
	require.True(t, ok)
	assert.Equal(t, customVendorDeepSeekPeak+` ? tier("peak", p * 0.24 + cr * 0.005 + c * 0.96) : tier("off_peak", p * 0.12 + cr * 0.002 + c * 0.48)`, economyExpr)

	changedWindow := strings.ReplaceAll(string(customVendorFixture(t, "byteplus.md")), "09:00\\-12:00", "10:00\\-12:00")
	peakOnly, err := parseCustomBytePlusVendorPricing([]byte(changedWindow))
	require.NoError(t, err)
	assert.Nil(t, peakOnly["deepseek-v4-1-flash-economy-261017"].Tiers)
	assert.Equal(t, 0.24, peakOnly["deepseek-v4-1-flash-economy-261017"].Input)

	missingOffPeakOutput := strings.Replace(string(customVendorFixture(t, "byteplus.md")), "|$0.12 |$0.002 |$0.0083 |$0.48 |", "|$0.12 |$0.002 |$0.0083 |- |", 1)
	droppedMissingOutput, err := parseCustomBytePlusVendorPricing([]byte(missingOffPeakOutput))
	require.NoError(t, err)
	assert.NotContains(t, droppedMissingOutput, "deepseek-v4-1-flash-economy-261017")
	const hitem, hyper = "hitem3d-2-0-251223", "hyper3d-gen2-260112"
	assert.Equal(t, []customVendorTier{
		{When: map[string]string{"generation_mode": "high-precision_textured_model"}, Usage: map[string]float64{customArk3DOutput: 1.8}},
		{When: map[string]string{"generation_mode": "high-precision_white_model"}, Usage: map[string]float64{customArk3DOutput: 1.2}},
		{When: map[string]string{"generation_mode": "standard_textured_model"}, Usage: map[string]float64{customArk3DOutput: 1.4}},
		{When: map[string]string{"generation_mode": "standard_white_model"}, Usage: map[string]float64{customArk3DOutput: 0.8}},
	}, byteplus[hitem].Tiers)
	assert.Equal(t, []customVendorTier{{Usage: map[string]float64{customArk3DOutput: 0.399}}}, byteplus[hyper].Tiers)
	synced := convertCustomBytePlusPricesToBillingExpr(nil, byteplus)
	for _, name := range []string{hitem, hyper} {
		assert.NotContains(t, synced["billing_expr"], name)
		assert.Contains(t, synced[customPricingSkippedField], name)
	}
	// Video, image and embedding models: the price sync offers each as the
	// expression the task plugin serving that name can charge.
	syncExpr := func(prices map[string]customVendorPrice, listed, served string) string {
		t.Helper()
		require.Contains(t, prices, listed)
		expr, ok := customVendorSyncExpr(served, prices[listed])
		require.True(t, ok, served)
		return expr
	}
	assert.Equal(t, `tier("base", u("tokens") * 2.5 / 1000000)`, syncExpr(byteplus, "seedance-1-0-pro-250528", "seedance-1-0-pro-250528"))
	assert.Equal(t, `u("resolution") == "480p" && u("video_input") == "none" ? tier("480p·none", u("tokens") * 5.6 / 1000000) : `+
		`u("resolution") == "480p" && u("video_input") == "video" ? tier("480p·video", u("tokens") * 3.3 / 1000000) : `+
		`u("resolution") == "720p" && u("video_input") == "none" ? tier("720p·none", u("tokens") * 5.6 / 1000000) : `+
		`tier("720p·video", u("tokens") * 3.3 / 1000000)`, syncExpr(byteplus, "dreamina-seedance-2-0-fast-260128", "dreamina-seedance-2-0-fast-260128"))
	assert.Equal(t, `u("layer_decomposition") == true ? `+
		`tier("layer_decomposition", u("images_above_1_5k") * 0.045 + u("images_up_to_1_5k") * 0.0225 + max(u("input_images") - 1, 0) * 0.003) : `+
		`tier("base", u("images_above_1_5k") * 0.09 + u("images_up_to_1_5k") * 0.045 + max(u("input_images") - 1, 0) * 0.003)`,
		syncExpr(byteplus, "dola-seedream-5-0-pro-260628", "dola-seedream-5-0-pro-260628"))
	// This model only outputs images above 1.5K, so its plugin has no lower tier.
	assert.Equal(t, `tier("base", u("images_above_1_5k") * 0.04)`, syncExpr(byteplus, "seedream-4-5-251128", "seedream-4-5-251128"))
	assert.Equal(t, `tier("base", p * 0.125 + c * 0 + img * 0.325)`, syncExpr(byteplus, "skylark-embedding-vision", "skylark-embedding-vision"))
	// The billing examples further down the page are not prices.
	assert.NotContains(t, byteplus, "1080p")
	assert.NotContains(t, byteplus, "dreamina")

	setRate := func(value string) {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		if common.OptionMap == nil {
			common.OptionMap = make(map[string]string)
		}
		common.OptionMap[customVendorCNYPerUSDOption] = value
	}
	t.Cleanup(func() { setRate("") })
	setRate("8")
	volcengine, err := parseCustomVolcenginePricing(customVendorFixture(t, "volcengine.md"))
	require.NoError(t, err)
	provider := customVendorVolcengineProvider + " (CNY at 8 per USD)"
	assert.Equal(t, customVendorPrice{Provider: provider, Input: 0.75, Output: value(3.75), CacheRead: value(0.15)}, volcengine["doubao-seed-2.1-pro"])
	assert.Equal(t, volcengine["doubao-seed-2.1-pro"], volcengine["doubao-seed-2-1-pro"], "model IDs write the version with dashes")
	assert.Equal(t, customVendorPrice{Provider: provider, Input: 0.4, Output: value(2), CacheRead: value(0.08), Tiers: []customVendorTier{
		{Upper: 32000, Input: 0.4, Output: value(2), CacheRead: value(0.08)},
		{Upper: 128000, Input: 0.6, Output: value(3), CacheRead: value(0.12)},
		{Input: 1.2, Output: value(6), CacheRead: value(0.24)},
	}}, volcengine["doubao-seed-2.0-pro"])
	assert.Equal(t, customVendorPrice{Provider: provider, Input: 0.1, Output: value(0.3375), CacheRead: value(0.02), Tiers: []customVendorTier{
		{Input: 0.1, Output: value(0.3375), CacheRead: value(0.02), AudioInput: value(1.5)},
	}}, volcengine["doubao-seed-2.1-lite"], "the low-latency table below does not replace the standard price")
	assert.Equal(t, customVendorPrice{Provider: provider, Input: 0.15, Output: value(0.45)}, volcengine["doubao-seed-translation"])
	for name := range volcengine {
		assert.True(t, strings.HasPrefix(name, "doubao-"), name)
	}
	// A family price is charged under the dated name this gateway serves.
	assert.Equal(t, `tier("base", u("tokens") * 1.875 / 1000000)`, syncExpr(volcengine, "doubao-seedance-1-0-pro", "doubao-seedance-1-0-pro-250528"))
	assert.Equal(t, `u("resolution") == "480p" && u("video_input") == "none" ? tier("480p·none", u("tokens") * 4.625 / 1000000) : `+
		`u("resolution") == "480p" && u("video_input") == "video" ? tier("480p·video", u("tokens") * 2.75 / 1000000) : `+
		`u("resolution") == "720p" && u("video_input") == "none" ? tier("720p·none", u("tokens") * 4.625 / 1000000) : `+
		`tier("720p·video", u("tokens") * 2.75 / 1000000)`, syncExpr(volcengine, "doubao-seedance-2-0-fast", "doubao-seedance-2-0-fast-260128"))
	assert.Equal(t, `u("layer_decomposition") == true ? `+
		`tier("layer_decomposition", u("images_above_1_5k") * 0.0375 + u("images_up_to_1_5k") * 0.01875 + max(u("input_images") - 1, 0) * 0.0025) : `+
		`tier("base", u("images_above_1_5k") * 0.075 + u("images_up_to_1_5k") * 0.0375 + max(u("input_images") - 1, 0) * 0.0025)`,
		syncExpr(volcengine, "doubao-seedream-5-0-pro", "doubao-seedream-5-0-pro-260628"))
	assert.Equal(t, `tier("base", p * 0.0875 + c * 0 + img * 0.225)`, syncExpr(volcengine, "doubao-embedding-vision", "doubao-embedding-vision"))
	// The family name itself is no model a plugin serves.
	_, ok = customVendorSyncExpr("doubao-seedance-2-0-fast", volcengine["doubao-seedance-2-0-fast"])
	assert.False(t, ok)

	current, err := parseCustomVolcenginePricing([]byte(`
|模型名称|条件|输入<br><br>非音频<br>元/M token|输入<br>音频|缓存命中<br>非音频|缓存命中<br>音频|输出|
|---|---|---|---|---|---|---|
|Doubao-Seed-2.1-lite|输入长度 [0, 1024]|0.80|12|0.16|2.40|2.70|

|模型|输出视频分辨率|在线推理单价<br>输入不含视频|在线推理单价<br>输入包含视频|
|---|---|---|---|
|Doubao-Seedance-2.0-fast|480p、720p|37.00|22.00|
|Doubao-Seedance-2.5|480p、720p|70|42|
||1080p|77|-|
`))
	require.NoError(t, err)
	for _, name := range []string{"doubao-seed-2-1-lite", "doubao-seedance-2-0-fast"} {
		require.Contains(t, current, name)
		assert.Equal(t, volcengine[name], current[name])
	}
	assert.NotContains(t, current, "doubao-seedance-2-5", "a missing tier must not silently change the model price")

	// Without the rate nothing is read: the payment exchange rate is no substitute.
	setRate("")
	_, err = parseCustomVolcenginePricing(customVendorFixture(t, "volcengine.md"))
	assert.ErrorContains(t, err, "CNY per USD")
}

// Tencent's page prices every vendor TokenHub hosts, in CNY and once per
// region: only Tencent's own models are read, at the first region's price and
// with the limited-time discount the page announces while it runs.
func TestParseCustomTencentPricing(t *testing.T) {
	value := func(v float64) *float64 { return &v }
	setRate := func(rate string) {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		if common.OptionMap == nil {
			common.OptionMap = make(map[string]string)
		}
		common.OptionMap[customVendorCNYPerUSDOption] = rate
	}
	t.Cleanup(func() { setRate("") })
	setRate("8")
	beijing := time.FixedZone("UTC+8", 8*3600)
	page := customVendorFixture(t, "tencent.html")

	prices, err := parseCustomTencentPricing(page, time.Date(2026, 11, 24, 22, 0, 0, 0, beijing))
	require.NoError(t, err)
	list := customVendorTencentProvider + " (CNY at 8 per USD)"
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.125, Output: value(0.5), CacheRead: value(0.03125)}, prices["hy3"])
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.75, Output: value(2.25), CacheRead: value(0.0375)}, prices["hy4-preview"])
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.0625, Output: value(0.25)}, prices["hy-mt2-pro"], "no cache price is listed")
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.3, Output: value(1.2)}, prices["hunyuan-role-latest"])
	assert.Equal(t, customVendorPrice{
		Provider: customVendorTencentProvider + " (CNY at 8 per USD, 50% of the list price until 2026-12-31 23:59 UTC+8)",
		Input:    0.375, Output: value(1.125), CacheRead: value(0.01875),
	}, prices["hy4"])
	assert.Equal(t, customVendorPrice{
		Provider: customVendorTencentProvider + " (CNY at 8 per USD, 50% of the list price until 2026-11-30 12:00 UTC+8)",
		Input:    0.03125, Output: value(0.125), CacheRead: value(0.00125),
	}, prices["hy4-flash"])
	assert.Len(t, prices, 9)
	for name := range prices {
		assert.True(t, strings.HasPrefix(name, "hy") || strings.HasPrefix(name, "hunyuan"), "%s is another vendor's model", name)
	}
	expr, ok := customVendorSyncExpr("hy4", prices["hy4"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 0.375 + c * 1.125 + cr * 0.01875)`, expr)

	// A discount ends at the time the page states, each model's on its own.
	prices, err = parseCustomTencentPricing(page, time.Date(2026, 11, 30, 12, 0, 0, 0, beijing))
	require.NoError(t, err)
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.0625, Output: value(0.25), CacheRead: value(0.0025)}, prices["hy4-flash"])
	assert.Equal(t, 0.375, prices["hy4"].Input)
	prices, err = parseCustomTencentPricing(page, time.Date(2027, 1, 1, 0, 0, 0, 0, beijing))
	require.NoError(t, err)
	assert.Equal(t, customVendorPrice{Provider: list, Input: 0.75, Output: value(2.25), CacheRead: value(0.0375)}, prices["hy4"])

	setRate("")
	_, err = parseCustomTencentPricing(page, time.Now())
	assert.ErrorContains(t, err, "CNY per USD")
}

func customVendorFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/vendor_pages/" + name)
	require.NoError(t, err)
	return data
}

func assertCustomVendorPrice(t *testing.T, prices map[string]customVendorPrice, model string, input, output float64) {
	t.Helper()
	price, ok := prices[model]
	require.True(t, ok, "missing %s", model)
	assert.InDelta(t, input, price.Input, 1e-9, model)
	require.NotNil(t, price.Output, model)
	assert.InDelta(t, output, *price.Output, 1e-9, model)
}

func TestCustomGoogleHTMLPricing(t *testing.T) {
	page := "## Pro\n*[`gemini-3.1-pro-preview`](/docs/models/pro)*\n" + `
<table>
<tr><th>Feature</th><th>Free Tier</th><th>Paid Tier, per 1M tokens in USD</th></tr>
<tr><th>Input price</th><th>Free</th><th>$2.00, prompts <= 200k tokens<br>$4.00, prompts > 200k tokens</th></tr>
<tr><td>Output price (including thinking tokens)</td><td>Free</td><td>$12, prompts &lt;= 200k<br>$18, prompts &gt; 200k</td></tr>
<tr><td>Context caching price</td><td>Free</td><td>$0.20, prompts <= 200k<br>$0.40, prompts > 200k</td></tr>
</table>
Batch
<table><tr><th>Input price</th><th>Free</th><th>$1</th></tr></table>`
	prices, err := parseCustomGooglePricing([]byte(page), time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assertCustomVendorPrice(t, prices, "gemini-3.1-pro-preview", 2, 12)
	tiers := prices["gemini-3.1-pro-preview"].Tiers
	require.Len(t, tiers, 2)
	assert.Equal(t, 200000.0, tiers[0].Upper)
	assert.Equal(t, 4.0, tiers[1].Input)
	require.NotNil(t, tiers[1].Output)
	assert.Equal(t, 18.0, *tiers[1].Output)
	require.NotNil(t, tiers[1].CacheRead)
	assert.Equal(t, 0.4, *tiers[1].CacheRead)
}

func TestCustomVendorPageParsers(t *testing.T) {
	zai, err := parseCustomZaiPricing(customVendorFixture(t, "zai.md"))
	require.NoError(t, err)
	assertCustomVendorPrice(t, zai, "glm-5.3", 1.4, 4.4)
	assertCustomVendorPrice(t, zai, "glm-5.1", 1.4, 4.4)
	assertCustomVendorPrice(t, zai, "glm-5.3-flash", 0.15, 0.5)
	assert.NotContains(t, zai, "glm-4.7-flash", "free models are not priced")
	require.NotNil(t, zai["glm-5.3"].CacheRead)
	assert.InDelta(t, 0.26, *zai["glm-5.3"].CacheRead, 1e-9)

	deepseek, err := parseCustomDeepSeekPricing(customVendorFixture(t, "deepseek.md"))
	require.NoError(t, err)
	assertCustomVendorPrice(t, deepseek, "deepseek-v4-pro", 1.32, 3.96)
	assertCustomVendorPrice(t, deepseek, "deepseek-v4-pro-0813", 1.32, 3.96)
	assertCustomVendorPrice(t, deepseek, "deepseek-flash", 0.3, 1.2)
	assertCustomVendorPrice(t, deepseek, "deepseek-v4-flash", 0.3, 1.2)
	assertCustomVendorPrice(t, deepseek, "deepseek-v4.1-flash-1017", 0.3, 1.2)

	kimi, err := parseCustomKimiPricing(customVendorFixture(t, "kimi.html"))
	require.NoError(t, err)
	assertCustomVendorPrice(t, kimi, "kimi-k3", 3, 15)
	assertCustomVendorPrice(t, kimi, "kimi-k3.1-pro", 2, 10)
	assertCustomVendorPrice(t, kimi, "kimi-k2.7-code", 0.95, 4)

	claude, err := parseCustomClaudePricing(customVendorFixture(t, "claude.md"))
	require.NoError(t, err)
	assertCustomVendorPrice(t, claude, "claude-opus-5-5", 4, 20)
	assertCustomVendorPrice(t, claude, "claude-sonnet-4-6", 3, 15)
	assertCustomVendorPrice(t, claude, "claude-haiku-5-5", 0.1, 0.5)

	xai, err := parseCustomXAIPricing(customVendorFixture(t, "xai.md"))
	require.NoError(t, err)
	assertCustomVendorPrice(t, xai, "grok-4.7", 2, 6)
	assertCustomVendorPrice(t, xai, "grok-4.3", 1.25, 2.5)
	require.Len(t, xai["grok-4.7"].Tiers, 2)
	assert.Equal(t, 200000.0, xai["grok-4.7"].Tiers[0].Upper)
	assert.Equal(t, 2.0, xai["grok-4.7"].Tiers[0].Input)
	assert.Equal(t, 0.0, xai["grok-4.7"].Tiers[1].Upper)
	assert.Equal(t, 4.0, xai["grok-4.7"].Tiers[1].Input)
	require.NotNil(t, xai["grok-4.7"].Tiers[1].Output)
	assert.Equal(t, 12.0, *xai["grok-4.7"].Tiers[1].Output)
	require.Len(t, claude["claude-haiku-5-5"].Tiers, 2)
	assert.Equal(t, 100000.0, claude["claude-haiku-5-5"].Tiers[0].Upper)
	assert.Equal(t, 0.5, claude["claude-haiku-5-5"].Tiers[1].Input)
	assert.Empty(t, claude["claude-opus-5-5"].Tiers, "untiered models carry no tier list")

	// DeepSeek charges half off-peak; both prices are kept as time bands.
	require.Len(t, deepseek["deepseek-v4-pro"].Tiers, 2)
	assert.Equal(t, "peak", deepseek["deepseek-v4-pro"].Tiers[0].Band)
	assert.Equal(t, "off_peak", deepseek["deepseek-v4-pro"].Tiers[1].Band)
	assert.Equal(t, 0.66, deepseek["deepseek-v4-pro"].Tiers[1].Input)
	require.NotNil(t, deepseek["deepseek-flash"].Tiers[1].CacheRead)
	assert.Equal(t, 0.003, *deepseek["deepseek-flash"].Tiers[1].CacheRead)
	assertCustomVendorPrice(t, deepseek, "deepseek-v4-flash-vision-exp", 0.3, 1.2)

	// Gemini: a price with an effective date follows the date, prompt-length
	// tiers, a separate audio input price and a separate image output price
	// are kept, and models priced per minute, per image or by audio output are
	// left out.
	google, err := parseCustomGooglePricing(customVendorFixture(t, "google.md"), time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assertCustomVendorPrice(t, google, "gemini-4-argon", 2, 10)
	require.NotNil(t, google["gemini-4-argon"].CacheRead)
	assert.Equal(t, 0.1, *google["gemini-4-argon"].CacheRead)
	assertCustomVendorPrice(t, google, "gemini-2.5-pro", 1.25, 10)
	require.Len(t, google["gemini-2.5-pro"].Tiers, 2)
	assert.Equal(t, 200000.0, google["gemini-2.5-pro"].Tiers[0].Upper)
	assert.Equal(t, 2.5, google["gemini-2.5-pro"].Tiers[1].Input)
	assert.Equal(t, 15.0, *google["gemini-2.5-pro"].Tiers[1].Output)
	assert.Equal(t, 0.25, *google["gemini-2.5-pro"].Tiers[1].CacheRead)
	assertCustomVendorPrice(t, google, "gemini-2.5-flash", 0.3, 2.5)
	require.Len(t, google["gemini-2.5-flash"].Tiers, 1)
	assert.Equal(t, 1.0, *google["gemini-2.5-flash"].Tiers[0].AudioInput)
	assertCustomVendorPrice(t, google, "gemini-3.1-flash-image", 0.5, 3)
	require.Len(t, google["gemini-3.1-flash-image"].Tiers, 1)
	require.NotNil(t, google["gemini-3.1-flash-image"].Tiers[0].ImageOutput)
	assert.Equal(t, 60.0, *google["gemini-3.1-flash-image"].Tiers[0].ImageOutput)
	imageExpr, offered := customVendorSyncExpr("gemini-3.1-flash-image", google["gemini-3.1-flash-image"])
	require.True(t, offered)
	assert.Equal(t, `tier("base", p * 0.5 + c * 3 + img_o * 60)`, imageExpr)
	for _, name := range []string{"gemini-3.1-flash-tts-preview", "gemini-3.5-transcribe", "gemini-embedding-001"} {
		assert.NotContains(t, google, name)
	}
	// One model is written as its API resource name; it is catalogued by its id.
	assertCustomVendorPrice(t, google, "genie-4", 1.5, 9)
	assert.NotContains(t, google, "models/genie-4")
	later, err := parseCustomGooglePricing(customVendorFixture(t, "google.md"), time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	assertCustomVendorPrice(t, later, "gemini-4-argon", 4, 20)

	// OpenAI's own models from OpenRouter's list: long-prompt overrides become
	// tiers and the cache write price is kept; batch variants, gpt-oss, models
	// with audio prices and other providers are left out.
	openai, err := parseCustomOpenAIPricing(customVendorFixture(t, "openrouter.json"))
	require.NoError(t, err)
	assert.Len(t, openai, 3)
	assertCustomVendorPrice(t, openai, "gpt-5", 1.25, 10)
	assert.Empty(t, openai["gpt-5"].Tiers)
	assertCustomVendorPrice(t, openai, "gpt-6.1-sol", 2, 10)
	require.Len(t, openai["gpt-6.1-sol"].Tiers, 2)
	assert.Equal(t, 272000.0, openai["gpt-6.1-sol"].Tiers[0].Upper)
	assert.Equal(t, 2.5, *openai["gpt-6.1-sol"].Tiers[0].CacheWrite)
	assert.Equal(t, 4.0, openai["gpt-6.1-sol"].Tiers[1].Input)
	assert.Equal(t, 15.0, *openai["gpt-6.1-sol"].Tiers[1].Output)
	assert.Contains(t, openai, "gpt-5.4")

	// The model list carries one price per model, which can be another host's
	// regional endpoint. Each model takes the price of OpenAI's own standard
	// endpoint: not flex or priority processing, not a regional reseller. A
	// model OpenAI does not serve keeps the listed price, and one whose
	// endpoints cannot be read is left out.
	router := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		regional := `{"prompt":"0.0000044","completion":"0.000022","input_cache_read":"0.00000044","overrides":[{"min_prompt_tokens":272000,"prompt":"0.0000088","completion":"0.000033"}]}`
		standard := `{"prompt":"0.000004","completion":"0.00002","input_cache_read":"0.0000004","overrides":[{"min_prompt_tokens":272000,"prompt":"0.000008","completion":"0.00003"}]}`
		switch r.URL.Path {
		case "/models":
			_, _ = w.Write([]byte(`{"data":[{"id":"openai/gpt-x","pricing":` + regional + `},{"id":"openai/gpt-azure-only","pricing":` + regional + `},{"id":"openai/gpt-unread","pricing":` + regional + `}]}`))
		case "/models/openai/gpt-x/endpoints":
			_, _ = w.Write([]byte(`{"data":{"endpoints":[
{"provider_name":"Azure","service_tier":null,"pricing":` + regional + `},
{"provider_name":"OpenAI","service_tier":"flex","pricing":{"prompt":"0.000002","completion":"0.00001"}},
{"provider_name":"OpenAI","service_tier":null,"pricing":` + standard + `},
{"provider_name":"OpenAI","service_tier":"priority","pricing":{"prompt":"0.000008","completion":"0.00004"}}]}}`))
		case "/models/openai/gpt-azure-only/endpoints":
			_, _ = w.Write([]byte(`{"data":{"endpoints":[{"provider_name":"Azure","service_tier":null,"pricing":` + standard + `}]}}`))
		default:
			http.Error(w, "unavailable", http.StatusServiceUnavailable)
		}
	}))
	defer router.Close()
	own, err := fetchCustomOpenAIVendorPrices(t.Context(), router.Client(), router.URL+"/models")
	require.NoError(t, err)
	// The image models OpenRouter does not list come with the two it does.
	assert.Len(t, own, 2+len(customOpenAIImageModels))
	imageExpr, ok := customVendorSyncExpr("gpt-image-2.6-flare", own["gpt-image-2.6-flare"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 5 + c * 30 + cr * 1.25 + img * 8 + img_cr * 2)`, imageExpr)
	assertCustomVendorPrice(t, own, "gpt-x", 4, 20)
	require.Len(t, own["gpt-x"].Tiers, 2)
	assert.Equal(t, 8.0, own["gpt-x"].Tiers[1].Input)
	assertCustomVendorPrice(t, own, "gpt-azure-only", 4.4, 22)

	_, err = parseCustomZaiPricing([]byte("nothing here"))
	assert.Error(t, err)
}

func TestCustomAlibabaVendorPrices(t *testing.T) {
	const body = `{"success":true,"output":{"models":[
{"model":"qwen3.7-flash","provider":"qwen","prices":[
{"range_name":"256k<Input<=1m","prices":[{"type":"input_token","price":"0.2","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"0.8","price_unit":"Per 1M tokens","time_band":"standard"}]},
{"range_name":"Input<=32k","prices":[{"type":"input_token","price":"0.03","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"0.13","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"input_token_cache","price":"0.006","price_unit":"Per 1M tokens","time_band":"standard"}]},
{"range_name":"32k<Input<=256k","prices":[{"type":"input_token","price":"0.1","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"0.4","price_unit":"Per 1M tokens","time_band":"standard"}]}]},
{"model":"qwen-max","provider":"qwen","prices":[{"range_name":"Default","prices":[{"type":"input_token","price":"1.6","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"6.4","price_unit":"Per 1M tokens","time_band":"standard"}]}]},
{"model":"qwen3.8-max","provider":"qwen","prices":[{"range_name":"Default","prices":[{"type":"input_token","price":"2","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"6","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"input_token_cache","price":"0.4","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"input_token_cache_creation_5m","price":"2.5","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"input_token_cache_read","price":"0.2","price_unit":"Per 1M tokens","time_band":"standard"}]}]},
{"model":"deepseek-v4-pro","provider":"deepseek","prices":[{"range_name":"Default","prices":[{"type":"input_token","price":"2.4","price_unit":"Per 1M tokens","time_band":"standard"},{"type":"output_token","price":"4.8","price_unit":"Per 1M tokens","time_band":"standard"}]}]},
{"model":"qwen-peaky","provider":"qwen","prices":[{"range_name":"Default","prices":[{"type":"input_token","price":"1","price_unit":"Per 1M tokens","time_band":"peak"},{"type":"output_token","price":"2","price_unit":"Per 1M tokens","time_band":"peak"}]}]}]}}`
	var page customAlibabaModelsPage
	require.NoError(t, common.Unmarshal([]byte(body), &page))
	prices := customAlibabaVendorPrices(page.Output.Models)

	// Creating an explicit cache entry costs more than plain input, so the
	// list price carries it and the price sync charges it as cc.
	expr, ok := customVendorSyncExpr("qwen3.8-max", prices["qwen3.8-max"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 2 + c * 6 + cr * 0.4 + cc * 2.5)`, expr)

	flash := prices["qwen3.7-flash"]
	require.Len(t, flash.Tiers, 3, "tiers are sorted by input length")
	assert.Equal(t, 0.03, flash.Input)
	assert.Equal(t, 32.0*1024, flash.Tiers[0].Upper)
	assert.Equal(t, 256.0*1024, flash.Tiers[1].Upper)
	assert.Equal(t, 0.0, flash.Tiers[2].Upper, "the last tier has no upper bound")
	assert.Equal(t, 0.2, flash.Tiers[2].Input)
	require.NotNil(t, flash.CacheRead)
	assert.Equal(t, 0.006, *flash.CacheRead)

	assert.Empty(t, prices["qwen-max"].Tiers, "a single tier needs no tier list")
	assert.Equal(t, 1.6, prices["qwen-max"].Input)
	assert.NotContains(t, prices, "deepseek-v4-pro", "third-party models are not Alibaba's own price")
	assert.NotContains(t, prices, "qwen-peaky", "time-band pricing is not guessed")

	multimodal := []customAlibabaModel{
		{Model: "qwen3.5-omni-flash", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: "0.15", PriceUnit: "per million tokens"},
			{Type: "output_token", Price: "0.47", PriceUnit: "per million tokens"},
			{Type: "input_audio_token", Price: "0.5", PriceUnit: "per million tokens"},
			{Type: "output_audio_token", Price: "1.5", PriceUnit: "per million tokens"},
			{Type: "input_image_token", Price: "0.2", PriceUnit: "per million tokens"},
		}}}},
		{Model: "qwen3-asr-flash-realtime", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_audio_token", Price: "0.0003", PriceUnit: "per 1k tokens"},
			{Type: "output_token", Price: "0.0006", PriceUnit: "per 1k tokens"},
		}}}},
		{Model: "qwen3-tts-flash", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "tts_character", Price: "0.1", PriceUnit: "per 10k characters"},
		}}}},
	}
	synced := convertCustomAlibabaModelsToBillingExpr(multimodal)
	exprs := synced[billing_setting.BillingExprField].(map[string]string)
	assert.Equal(t, `tier("base", p * 0.15 + c * 0.47 + ai * 0.5 + ao * 1.5 + img * 0.2)`, exprs["qwen3.5-omni-flash"])
	assert.Equal(t, `tier("base", p * 0 + c * 0.6 + ai * 0.3)`, exprs["qwen3-asr-flash-realtime"])
	assert.Equal(t, `tier("base", p * 10)`, exprs["qwen3-tts-flash"])

	vendorMulti := customAlibabaVendorPrices(multimodal[:2])
	omniExpr, ok := customVendorSyncExpr("qwen3.5-omni-flash", vendorMulti["qwen3.5-omni-flash"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 0.15 + c * 0.47 + ai * 0.5 + ao * 1.5 + img * 0.2)`, omniExpr)
	asrExpr, ok := customVendorSyncExpr("qwen3-asr-flash-realtime", vendorMulti["qwen3-asr-flash-realtime"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 0 + c * 0.6 + ai * 0.3)`, asrExpr)

	// Scaling avoids IEEE-754 float tails, mixed char+token is rejected, and
	// vendor tiers reject duplicate modality items or unknown types while
	// falling back to input_token_cache_read.
	precisionAndSafety := []customAlibabaModel{
		{Model: "qwen3-tts-precision", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "tts_character", Price: "0.07", PriceUnit: "per 10k characters"},
		}}}},
		{Model: "qwen3-1k-precision", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: "0.00029", PriceUnit: "per 1k tokens"},
			{Type: "output_token", Price: "0.00058", PriceUnit: "per 1k tokens"},
			{Type: "input_token_cache_read", Price: "0.00005", PriceUnit: "per 1k tokens"},
		}}}},
		{Model: "qwen3-mixed-char", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "tts_character", Price: "0.07", PriceUnit: "per 10k characters"},
			{Type: "output_audio_token", Price: "1.5", PriceUnit: "per million tokens"},
		}}}},
		{Model: "qwen3-dup-image", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: "0.1", PriceUnit: "per million tokens"},
			{Type: "output_token", Price: "0.2", PriceUnit: "per million tokens"},
			{Type: "input_image_token", Price: "0.3", PriceUnit: "per million tokens"},
			{Type: "input_video_token", Price: "0.4", PriceUnit: "per million tokens"},
		}}}},
		{Model: "qwen3-unknown-item", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "input_token", Price: "0.1", PriceUnit: "per million tokens"},
			{Type: "output_token", Price: "0.2", PriceUnit: "per million tokens"},
			{Type: "mystery_item", Price: "0.5", PriceUnit: "per million tokens"},
		}}}},
	}
	safetySynced := convertCustomAlibabaModelsToBillingExpr(precisionAndSafety)
	safetyExprs := safetySynced[billing_setting.BillingExprField].(map[string]string)
	assert.Equal(t, `tier("base", p * 7)`, safetyExprs["qwen3-tts-precision"])
	assert.Equal(t, `tier("base", p * 0.29 + c * 0.58 + cr * 0.05)`, safetyExprs["qwen3-1k-precision"])
	assert.NotContains(t, safetyExprs, "qwen3-mixed-char")
	assert.NotContains(t, safetyExprs, "qwen3-dup-image")

	safetyVendor := customAlibabaVendorPrices(precisionAndSafety)
	k1Expr, ok := customVendorSyncExpr("qwen3-1k-precision", safetyVendor["qwen3-1k-precision"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 0.29 + c * 0.58 + cr * 0.05)`, k1Expr)
	assert.NotContains(t, safetyVendor, "qwen3-dup-image")
	assert.NotContains(t, safetyVendor, "qwen3-unknown-item")

	ttsVendor := customAlibabaVendorPrices([]customAlibabaModel{
		{Model: "qwen3-tts-precision", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "tts_character", Price: "0.07", PriceUnit: "per 10k characters"},
		}}}},
		{Model: "fun-asr", Provider: "qwen", Prices: []customAlibabaPriceTier{{RangeName: "Default", Prices: []customAlibabaPriceItem{
			{Type: "audio_second", Price: "0.0005", PriceUnit: "per second"},
		}}}},
	})
	ttsExpr, ok := customVendorSyncExpr("qwen3-tts-precision", ttsVendor["qwen3-tts-precision"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 7 + c * 0)`, ttsExpr)
	assert.Equal(t, 0.0005, ttsVendor["fun-asr"].Input)
	assert.Equal(t, []customVendorTier{{Usage: map[string]float64{"seconds": 0.0005}}}, ttsVendor["fun-asr"].Tiers)

	note := customAlibabaVendorNote(precisionAndSafety, safetyVendor)
	assert.Contains(t, note, "qwen3-unknown-item (unsupported item mystery_item (per million tokens))")
}

func TestCustomAlibabaVendorNoteExplainsSkippedModels(t *testing.T) {
	models := []customAlibabaModel{
		{Model: "qwen-max", Provider: "qwen"},
		{Model: "qwen-peaky", Provider: "qwen"},
		{Model: "deepseek-v4-pro", Provider: "deepseek"},
	}
	prices := map[string]customVendorPrice{"qwen-max": {}}
	note := customAlibabaVendorNote(models, prices)
	assert.Contains(t, note, "lists 3 models; 1 are third-party")
	assert.Contains(t, note, "1 Qwen models skipped for unreadable prices (e.g. qwen-peaky (no prices))")
}

func TestParseCustomVolcengineMultiRowVideoTable(t *testing.T) {
	common.OptionMapRWMutex.Lock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	prevRate, hadRate := common.OptionMap[customVendorCNYPerUSDOption]
	common.OptionMap[customVendorCNYPerUSDOption] = "6.67"
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		common.OptionMapRWMutex.Lock()
		defer common.OptionMapRWMutex.Unlock()
		if hadRate {
			common.OptionMap[customVendorCNYPerUSDOption] = prevRate
		} else {
			delete(common.OptionMap, customVendorCNYPerUSDOption)
		}
	})

	page := `
|模型 |输出视频分辨率 |<br>在线推理单价（元/M token）<br> ||
|---|---|---|---|
|||<br>输入不含视频<br> |<br>输入包含视频<br> |
|Doubao\-Seedance\-2.5 |480p、720p |<br>70.00<br> |<br>42.00<br> |
||1080p |<br>77.00<br> |<br>46.00<br> |
|Doubao\-Seedance\-2.0 |480p、720p |<br>46.00<br> |<br>28.00<br> |
||1080p |<br>51.00<br> |<br>31.00<br> |
||4K |<br>26.00<br> |<br>16.00<br> |
|Doubao\-Seedance\-2.0\-fast |480p、720p |<br>37.00<br> |<br>22.00<br> |
|Doubao\-Seedance\-2.0\-mini |480p、720p |<br>23.00<br> |<br>14.00<br> |
`
	prices, err := parseCustomVolcenginePricing([]byte(page))
	require.NoError(t, err)
	require.Contains(t, prices, "doubao-seedance-2-0")
	assert.Len(t, prices["doubao-seedance-2-0"].Tiers, 8)
	assert.Len(t, prices["doubao-seedance-2-5"].Tiers, 6)
	assert.Len(t, prices["doubao-seedance-2-0-fast"].Tiers, 4)
	assert.Len(t, prices["doubao-seedance-2-0-mini"].Tiers, 4)

	expr, ok := customVendorSyncExpr("doubao-seedance-2-0-260128", prices["doubao-seedance-2-0"])
	require.True(t, ok)
	assert.Contains(t, expr, `tier("4k·video", u("tokens") * 2.398801 / 1000000)`)
	assert.Contains(t, expr, `7.646177`)
}

func TestParseCustomMiniMaxPricing(t *testing.T) {
	prices, err := parseCustomMiniMaxPricing(customVendorFixture(t, "minimax.md"))
	require.NoError(t, err)

	m4, ok := prices["minimax-m4"]
	require.True(t, ok)
	assert.Equal(t, customMiniMaxProvider, m4.Provider)
	assert.Equal(t, 0.80, m4.Input)
	require.NotNil(t, m4.Output)
	assert.Equal(t, 3.10, *m4.Output)
	require.NotNil(t, m4.CacheRead)
	assert.Equal(t, 0.05, *m4.CacheRead)

	flash, ok := prices["minimax-m3.1-flash"]
	require.True(t, ok)
	assert.Equal(t, 0.15, flash.Input)
	require.NotNil(t, flash.Output)
	assert.Equal(t, 0.60, *flash.Output)

	// MiniMax-M3 uses Standard 50%-off tiers (0.30/1.20 <= 512k, 0.60/2.40 > 512k),
	// ignoring the Priority* 1.5x tab.
	m3, ok := prices["minimax-m3"]
	require.True(t, ok)
	require.Len(t, m3.Tiers, 2)
	assert.Equal(t, 524288.0, m3.Tiers[0].Upper)
	assert.Equal(t, 0.30, m3.Tiers[0].Input)
	assert.Equal(t, 0.0, m3.Tiers[1].Upper)
	assert.Equal(t, 0.60, m3.Tiers[1].Input)

	h3Img, ok := prices["minimax-h3-image"]
	require.True(t, ok)
	assert.Equal(t, 2.30, h3Img.Input)
	require.NotNil(t, h3Img.Output)
	assert.Equal(t, 3.80, *h3Img.Output)
	require.Len(t, h3Img.Tiers, 1)
	require.NotNil(t, h3Img.Tiers[0].ImageInput)
	assert.Equal(t, 1.50, *h3Img.Tiers[0].ImageInput)

	assert.Equal(t, 0.0035, prices["image-01"].Input)
	assert.Equal(t, 0.0035, prices["image-01-live"].Input)
	assert.Equal(t, 100.0, prices["speech-2.8-hd"].Input)
	assert.Equal(t, 60.0, prices["speech-2.8-turbo"].Input)
	speechHDExpr, ok := customVendorSyncExpr("speech-2.8-hd", prices["speech-2.8-hd"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", u("characters") * 100 / 1000000)`, speechHDExpr)
	speechTurboExpr, ok := customVendorSyncExpr("speech-2.8-turbo", prices["speech-2.8-turbo"])
	require.True(t, ok)
	assert.Equal(t, `tier("base", u("characters") * 60 / 1000000)`, speechTurboExpr)

	expr, ok := customVendorSyncExpr("minimax-m4", m4)
	require.True(t, ok)
	assert.Equal(t, `tier("base", p * 0.8 + c * 3.1 + cr * 0.05)`, expr)

	m3Expr, ok := customVendorSyncExpr("minimax-m3", m3)
	require.True(t, ok)
	assert.Equal(t, `len <= 524288 ? tier("base", p * 0.3 + c * 1.2 + cr * 0.06) : tier("tier_2", p * 0.6 + c * 2.4 + cr * 0.12)`, m3Expr)

	// An expression written with `p <= 524288` instead of `len <= 524288` must
	// still select the upper tier at 524289 when probing output price.
	currentWithP := `p <= 524288 ? tier("base", p * 0.3088 + c * 1.2353 + cr * 0.0618) : tier("tier_2", p * 0.6176 + c * 2.4706 + cr * 0.1235)`
	_, _, _, _, below := customChargesBelow(currentWithP, m3Expr, nil)
	assert.False(t, below)
}

// An upstream's usage expression for a model no local task plugin serves is
// flagged for the sync preview instead of failing the whole save; ordinary
// token expressions and usage-free candidates are not.
func TestCustomBillingExprErrorFlagsUnservedUsageExpressions(t *testing.T) {
	var errors, conversions map[string]string
	usage := map[string]any{billing_setting.BillingExprField: `u("audio") == "on" ? tier("on", u("seconds") * 0.13) : tier("off", u("seconds") * 0.09)`}
	// Built-in plugins are registered here, so the model must be one none of them serves.
	customRecordBillingExprError(&errors, &conversions, "aigc", "vendor-video-x", usage)
	require.Contains(t, errors, "aigc")
	assert.Contains(t, errors["aigc"], "no task plugin usage schema")
	assert.Contains(t, errors["aigc"], "seconds")

	customRecordBillingExprError(&errors, &conversions, "other", "gpt-image-2.6-flare", map[string]any{billing_setting.BillingExprField: `tier("base", p * 5 + c * 1.25 + img * 8)`})
	customRecordBillingExprError(&errors, &conversions, "other", "gpt-image-2.6-flare", map[string]any{"model_ratio": 2.5})
	assert.NotContains(t, errors, "other")
	assert.Len(t, errors, 1)
	assert.Empty(t, conversions)
}

// A per-character task price of a model no local plugin serves becomes the
// ordinary expression the speech relay bills with (characters are the prompt
// tokens), and the original is reported; non-linear character prices and
// prices with a constant or request rules stay errors.
func TestCustomCharacterExpressionConversion(t *testing.T) {
	var errors, conversions map[string]string
	candidate := map[string]any{billing_setting.BillingModeField: billing_setting.BillingModeTieredExpr, billing_setting.BillingExprField: `u("characters") / 10000 * 0.4412`}
	customRecordBillingExprError(&errors, &conversions, "aigc", "other-tts-1", candidate)
	assert.Empty(t, errors)
	assert.Equal(t, `tier("base", p * 44.12)`, candidate[billing_setting.BillingExprField])
	assert.Equal(t, `u("characters") / 10000 * 0.4412`, conversions["aigc"])
	// seed-tts-2.0 is served by the doubao plugin, which meters characters, so
	// its task price is kept as the upstream has it.
	errors, conversions = nil, nil
	served := map[string]any{billing_setting.BillingExprField: `u("characters") / 10000 * 0.4412`}
	customRecordBillingExprError(&errors, &conversions, "aigc", "seed-tts-2.0", served)
	assert.Empty(t, errors)
	assert.Empty(t, conversions)
	assert.Equal(t, `u("characters") / 10000 * 0.4412`, served[billing_setting.BillingExprField])

	assert.Equal(t, `tier("base", p * 50)`, customConvertCharacterExpr(`tier("base", u("characters") * 0.00005)`))
	assert.Equal(t, `tier("base", p * 0)`, customConvertCharacterExpr(`u("characters") * 0`))
	for name, expression := range map[string]string{
		"tiered":        `u("characters") > 10000 ? tier("big", u("characters") * 0.00004) : tier("small", u("characters") * 0.00005)`,
		"constant":      `tier("base", 0.01 + u("characters") * 0.00005)`,
		"other key":     `tier("base", u("characters") * 0.00005 + u("seconds") * 0.1)`,
		"request rule":  `(tier("base", u("characters") * 0.00005)) * (header("x-fast") == "1" ? 2 : 1)`,
		"not a usage":   `tier("base", p * 5)`,
		"fixed pricing": `tier("base", fixed(0.01))`,
	} {
		assert.Empty(t, customConvertCharacterExpr(expression), name)
	}
	errors, conversions = nil, nil
	customRecordBillingExprError(&errors, &conversions, "aigc", "other-tts-1", map[string]any{billing_setting.BillingExprField: `tier("base", 0.01 + u("characters") * 0.00005)`})
	assert.Contains(t, errors, "aigc")
	assert.Empty(t, conversions)
}
