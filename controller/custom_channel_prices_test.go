package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The daily record keeps what a channel charges for the models it serves, a
// new row only when a price changes, and the bill comparison prices our usage
// with the price in force in each hour. A task plugin's own price at the
// upstream is the one recorded, not the model's.
func TestCustomChannelPricesAreRecordedAndPriceTheBill(t *testing.T) {
	db := setupCustomVendorCatalogDB(t)
	require.NoError(t, db.AutoMigrate(&model.CustomChannelPrice{}, &model.QuotaData{}))
	video := `u("resolution") == "480P" ? tier("480P", u("seconds") * 0.05) : u("resolution") == "720P" ? tier("720P", u("seconds") * 0.1) : tier("1080P", u("seconds") * 0.2)`
	chatRatio := 1.0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encoded, err := common.Marshal(map[string]any{"success": true, "data": []map[string]any{
			{"model_name": "up-chat", "model_ratio": chatRatio, "completion_ratio": 4, "cache_ratio": 0.1},
			{"model_name": "wan3.0-video", "billing_mode": "tiered_expr", "billing_expr": `tier("base", u("seconds") * 0)`,
				"billing_plugin_variants": []map[string]any{{"plugin_key": "alibaba", "billing_mode": "tiered_expr", "billing_expr": video}}},
			{"model_name": "not-served", "model_ratio": 9},
		}})
		require.NoError(t, err)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(encoded)
	}))
	defer server.Close()
	mapping := `{"our-chat":"up-chat"}`
	require.NoError(t, db.Create(&model.Channel{
		Id: 7, Name: "gateway", Type: 1, Key: "k", Status: common.ChannelStatusEnabled, BaseURL: &server.URL,
		Models: "our-chat,wan3.0-video", ModelMapping: &mapping,
	}).Error)

	changed, err := recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, changed, "the two models the channel serves, under the upstream's names")
	changed, err = recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Zero(t, changed, "an unchanged price adds nothing")

	// The first prices took effect at 05:00; the chat price doubles at 07:00.
	day := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC).Unix()
	require.NoError(t, db.Model(&model.CustomChannelPrice{}).Where("channel_id = ?", 7).Update("effective_at", day+5*3600).Error)
	chatRatio = 2
	changed, err = recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, changed)
	require.NoError(t, db.Model(&model.CustomChannelPrice{}).Where("effective_at > ?", day+5*3600).Update("effective_at", day+7*3600).Error)
	var rows []model.CustomChannelPrice
	require.NoError(t, db.Order("effective_at, model_name").Find(&rows).Error)
	require.Len(t, rows, 3)
	assert.Equal(t, []string{"up-chat", "wan3.0-video", "up-chat"}, []string{rows[0].ModelName, rows[1].ModelName, rows[2].ModelName})
	assert.Contains(t, rows[1].Pricing, `seconds\") * 0.2`, "the plugin's price, not the model's")

	// The history is served newest first, for one channel or all of them.
	var listed struct {
		Success bool
		Data    []model.CustomChannelPrice
	}
	modelManagementRequest(t, ListCustomChannelPrices, http.MethodGet, "/api/ratio_sync/channel_prices?channel_id=7", nil, &listed)
	require.True(t, listed.Success)
	require.Len(t, listed.Data, 3)
	assert.Equal(t, "up-chat", listed.Data[0].ModelName)
	assert.Equal(t, day+7*3600, listed.Data[0].EffectiveAt)
	modelManagementRequest(t, ListCustomChannelPrices, http.MethodGet, "/api/ratio_sync/channel_prices?channel_id=8", nil, &listed)
	assert.Empty(t, listed.Data)

	require.NoError(t, db.Create(&[]model.QuotaData{
		// Before any price was recorded: priced at the first record, and said so.
		{ModelName: "our-chat", CreatedAt: day + 4*3600, ChannelID: 7, Count: 1, Quota: 500, TokenUsed: 1000000, PromptTokens: 1000000},
		{ModelName: "our-chat", CreatedAt: day + 6*3600, ChannelID: 7, Count: 2, Quota: 2000, TokenUsed: 1100000, PromptTokens: 1000000, CompletionTokens: 100000, CacheReadTokens: 200000},
		{ModelName: "our-chat", CreatedAt: day + 8*3600, ChannelID: 7, Count: 1, Quota: 3000, TokenUsed: 1000000, PromptTokens: 1000000},
		{ModelName: "wan3.0-video", CreatedAt: day + 6*3600, ChannelID: 7, Count: 2, Quota: 900, UsageUnit: model.UsageUnitSecond, UsageAmount: 10},
		{ModelName: "unrecorded", CreatedAt: day + 6*3600, ChannelID: 7, Count: 1, Quota: 5, TokenUsed: 10, PromptTokens: 10},
	}).Error)
	utc := 0
	report, err := model.CompareUpstreamBill(7, []model.UpstreamBillEntry{
		{Wall: day + 4*3600, Model: "up-chat", Requests: 1, PromptTokens: 1000000, Cost: 2},
		{Wall: day + 8*3600, Model: "up-chat", Requests: 1, PromptTokens: 1000000, Cost: 4},
	}, &utc, 0, nil)
	require.NoError(t, err)
	expected := make(map[string]*model.UpstreamBillExpected)
	for _, row := range report.Rows {
		expected[row.Model] = row.Expected
	}
	// 04:00 at ratio 1: 1M input at $2. 06:00: 0.8M input, 0.2M cached at a
	// tenth, 0.1M output at four times. 08:00 at ratio 2: 1M input at $4.
	require.NotNil(t, expected["up-chat"])
	assert.InDelta(t, 2+1.6+0.04+0.8+4, expected["up-chat"].Lowest, 1e-9)
	assert.InDelta(t, expected["up-chat"].Lowest, expected["up-chat"].Highest, 1e-9)
	assert.True(t, expected["up-chat"].LaterPrice)
	assert.Len(t, expected["up-chat"].Prices, 2)
	// Ten seconds of video at an unrecorded resolution: 480P at the least, 1080P at the most.
	require.NotNil(t, expected["wan3.0-video"])
	assert.InDelta(t, 0.5, expected["wan3.0-video"].Lowest, 1e-9)
	assert.InDelta(t, 2, expected["wan3.0-video"].Highest, 1e-9)
	assert.False(t, expected["wan3.0-video"].LaterPrice)
	assert.Nil(t, expected["unrecorded"], "a model the channel has no recorded price for")
	require.NotNil(t, report.Expected)
	assert.InDelta(t, 8.44+0.5, report.Expected.Lowest, 1e-9)
	assert.InDelta(t, 8.44+2, report.Expected.Highest, 1e-9)
}

// The international channel takes documented and manually configured prices
// under the names the upstream knows, without asking the endpoint itself.
func TestCustomChannelPricesOfBaiduModelService(t *testing.T) {
	db := setupCustomVendorCatalogDB(t)
	require.NoError(t, db.AutoMigrate(&model.CustomChannelPrice{}))
	for host, want := range map[string]string{
		"https://eos-sg.aigc.exp.bcevod.com":      customChannelListPriceSource,
		"https://vod.gz.baidubce.com/v3":          customChannelListPriceSource,
		"https://qianfan.baidubce.com/v2":         "",
		"https://ark.ap-southeast.bytepluses.com": "byteplus",
		"https://api.example.com":                 "",
	} {
		assert.Equal(t, want, customChannelVendorSource(host), host)
	}

	require.NoError(t, db.AutoMigrate(&model.QuotaData{}))
	text, images := 7.5, 30.0
	for name, price := range map[string]customVendorPrice{
		"claude-opus-5":  customVendorTestPrice(5, 25),
		"gemini-3-flash": customVendorTestPrice(0.5, 3),
		// Image output has a price of its own.
		"gemini-nano-banana-2.1": {Provider: "test", Input: 1.5, Output: &text, Tiers: []customVendorTier{{Input: 1.5, Output: &text, ImageOutput: &images}}},
		// Image input and cached image input have prices of their own.
		"gpt-image-2.5-flare": customOpenAIImagePrice(),
	} {
		source := "anthropic"
		if name == "claude-opus-5" || name == "gemini-3-flash" {
			source = customVendorManualSource
		}
		row := customVendorRowFromPrice(name, source, price, 100)
		require.NoError(t, db.Create(&row).Error)
	}
	base := "https://eos-sg.aigc.exp.bcevod.com"
	mapping := `{"flash":"gemini-3-flash"}`
	require.NoError(t, db.Create(&model.Channel{
		Id: 21, Name: "vod", Type: 14, Key: "k", Status: common.ChannelStatusEnabled, BaseURL: &base,
		Models: "claude-opus-5,claude-opus-5-20261101,flash,gemini-nano-banana-2.1,gpt-image-2.5-flare,not-in-the-catalog", ModelMapping: &mapping,
	}).Error)

	changed, err := recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 5, changed)
	var rows []model.CustomChannelPrice
	require.NoError(t, db.Where("channel_id = ? AND model_name <> ?", 21, "gpt-image-2.5-flare").Order("model_name").Find(&rows).Error)
	require.Len(t, rows, 4)
	// A dated snapshot costs what its model does.
	assert.Equal(t, []string{"claude-opus-5", "claude-opus-5-20261101", "gemini-3-flash", "gemini-nano-banana-2.1"}, []string{rows[0].ModelName, rows[1].ModelName, rows[2].ModelName, rows[3].ModelName})
	assert.Contains(t, rows[0].Pricing, "p * 5")
	assert.Equal(t, rows[0].Pricing, rows[1].Pricing)
	assert.Contains(t, rows[3].Pricing, "img_o * 30")
	var image model.CustomChannelPrice
	require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 21, "gpt-image-2.5-flare").First(&image).Error)
	assert.Contains(t, image.Pricing, "p * 5 + c * 30 + cr * 1.25 + img * 8 + img_cr * 2")

	// The hourly record does not tell image output from text output: the
	// expected cost runs from all of it as text to all of it as images.
	hour := rows[3].EffectiveAt - rows[3].EffectiveAt%3600 + 3600
	require.NoError(t, db.Create(&model.QuotaData{ModelName: "gemini-nano-banana-2.1", CreatedAt: hour, ChannelID: 21, Count: 1, Quota: 100, TokenUsed: 1002000, PromptTokens: 1000000, CompletionTokens: 2000}).Error)
	// Nor image input from text input: 0.8M fresh and 0.2M cached input run
	// from all text to all images, and the 10K of output cost the same.
	require.NoError(t, db.Create(&model.QuotaData{ModelName: "gpt-image-2.5-flare", CreatedAt: hour, ChannelID: 21, Count: 1, Quota: 100, TokenUsed: 1010000, PromptTokens: 1000000, CompletionTokens: 10000, CacheReadTokens: 200000}).Error)
	utc := 0
	report, err := model.CompareUpstreamBill(21, []model.UpstreamBillEntry{
		{Wall: hour, Model: "gpt-image-2.5-flare", Requests: 1, Cost: 5},
		{Wall: hour, Model: "gemini-nano-banana-2.1", Requests: 1, Cost: 1.56},
	}, &utc, 0, nil)
	require.NoError(t, err)
	require.Len(t, report.Rows, 2)
	expected := make(map[string]*model.UpstreamBillExpected, 2)
	for _, row := range report.Rows {
		expected[row.Model] = row.Expected
	}
	require.NotNil(t, expected["gemini-nano-banana-2.1"])
	assert.InDelta(t, 1.5+0.015, expected["gemini-nano-banana-2.1"].Lowest, 1e-9)
	assert.InDelta(t, 1.5+0.06, expected["gemini-nano-banana-2.1"].Highest, 1e-9)
	require.NotNil(t, expected["gpt-image-2.5-flare"])
	assert.InDelta(t, 4+0.25+0.3, expected["gpt-image-2.5-flare"].Lowest, 1e-9)
	assert.InDelta(t, 6.4+0.4+0.3, expected["gpt-image-2.5-flare"].Highest, 1e-9)
}

func TestBaiduVODPricingSyncAndRecording(t *testing.T) {
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			require.NoError(t, db.AutoMigrate(&model.CustomVendorPrice{}, &model.CustomChannelPrice{}, &model.UserChannel{}, &model.OrgChannel{}))
			base := "https://eos-sg.aigc.exp.bcevod.com"
			mapping := `{"chat":"gpt-6.2-sol"}`
			channels := []model.Channel{
				{Id: 6, Name: "vod-sg", Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled,
					BaseURL: &base, Models: "chat,gemini-nano-banana-2.1,claude-haiku-5-5,gemini-3.1-flash-image,gemini-3.1-flash-lite,unknown", ModelMapping: &mapping},
				{Id: 5, Name: "vod-sg-video", Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled,
					BaseURL: &base, Models: "doubao-seedance-2-5-260628,doubao-seedance-2-0-260128"},
			}
			require.NoError(t, db.Create(&channels).Error)
			otherVendor := customVendorRowFromPrice("unknown", "anthropic", customVendorTestPrice(42, 84), 100)
			require.NoError(t, db.Create(&otherVendor).Error)
			require.NoError(t, db.Create(&model.CustomChannelPrice{
				ChannelId: 6, ModelName: "unknown", EffectiveAt: 100, Pricing: `{"model_price":42}`,
			}).Error)

			var response struct {
				Success bool
				Data    struct {
					TestResults []dto.TestResult                                         `json:"test_results"`
					Prices      map[string]struct{ Upstreams map[string]map[string]any } `json:"prices"`
					Skipped     map[string]map[string]string                             `json:"skipped"`
				}
			}
			modelManagementRequest(t, FetchUpstreamRatios, http.MethodPost, "/api/ratio_sync/fetch", map[string]any{
				"channel_ids": []int{6, 5}, "include_unchanged": true,
			}, &response)
			require.True(t, response.Success)
			require.Len(t, response.Data.TestResults, 2)
			for _, result := range response.Data.TestResults {
				assert.Equal(t, "success", result.Status, result.Error)
			}
			chat := `len <= 272000 ? tier("base", p * 2 + c * 10 + cr * 0.1 + cc * 2.5) : tier("tier_2", p * 4 + c * 15 + cr * 0.2 + cc * 5)`
			assert.Equal(t, chat, response.Data.Prices["chat"].Upstreams["vod-sg(6)"][billing_setting.BillingExprField])
			assert.Equal(t, `tier("base", p * 1.5 + c * 7.5 + cr * 0.15 + img_o * 30)`,
				response.Data.Prices["gemini-nano-banana-2.1"].Upstreams["vod-sg(6)"][billing_setting.BillingExprField])
			haiku := `len <= 100000 ? tier("base", p * 0.1 + c * 0.5 + cr * 0.01 + cc * 0.125 + cc1h * 0.2) : tier("tier_2", p * 0.5 + c * 2.5 + cr * 0.05 + cc * 0.625 + cc1h * 1)`
			assert.Equal(t, haiku, response.Data.Prices["claude-haiku-5-5"].Upstreams["vod-sg(6)"][billing_setting.BillingExprField])
			assert.Equal(t, `tier("base", p * 0.5 + c * 3 + img_o * 60)`,
				response.Data.Prices["gemini-3.1-flash-image"].Upstreams["vod-sg(6)"][billing_setting.BillingExprField])
			assert.Contains(t, response.Data.Skipped["vod-sg(6)"]["gemini-3.1-flash-lite"], "cached audio")
			video := response.Data.Prices["doubao-seedance-2-5-260628"].Upstreams["vod-sg-video(5)"][billing_setting.BillingExprField]
			require.IsType(t, "", video)
			assert.Contains(t, video, `u("tokens") * 14.04 / 1000000`)
			assert.Contains(t, response.Data.Skipped["vod-sg-video(5)"]["doubao-seedance-2-0-260128"], "do not cover")
			assert.Contains(t, response.Data.Skipped["vod-sg(6)"]["unknown"], "No verified")
			assert.NotContains(t, response.Data.Prices, "unknown")

			changed, err := recordCustomChannelPrices(t.Context())
			require.NoError(t, err)
			assert.Equal(t, 6, changed)
			var recorded model.CustomChannelPrice
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 6, "gpt-6.2-sol").First(&recorded).Error)
			var data map[string]any
			require.NoError(t, common.UnmarshalJsonStr(recorded.Pricing, &data))
			assert.Equal(t, chat, data[billing_setting.BillingExprField])
			recorded = model.CustomChannelPrice{}
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 6, "claude-haiku-5-5").First(&recorded).Error)
			require.NoError(t, common.UnmarshalJsonStr(recorded.Pricing, &data))
			assert.Equal(t, haiku, data[billing_setting.BillingExprField])
			var expired model.CustomChannelPrice
			require.NoError(t, db.Where("channel_id = ? AND model_name = ?", 6, "unknown").Last(&expired).Error)
			assert.Empty(t, expired.Pricing)
			changed, err = recordCustomChannelPrices(t.Context())
			require.NoError(t, err)
			assert.Zero(t, changed)
		})
	}
}

func TestBaiduInternationalArgonPricingTransition(t *testing.T) {
	const host, name = "eos-sg.aigc.exp.bcevod.com", "gemini-4-argon"
	boundary := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	before, ok := baiduInternationalChannelPrice(host, name, boundary.Add(-time.Second))
	require.True(t, ok)
	assert.Equal(t, [3]float64{2, 10, 0.1}, [3]float64{before.Input, *before.Output, *before.CacheRead})
	after, ok := baiduInternationalChannelPrice(host, name, boundary)
	require.True(t, ok)
	assert.Equal(t, [3]float64{4, 20, 0.2}, [3]float64{after.Input, *after.Output, *after.CacheRead})
}

func TestBaiduInternationalFlashPricingTransition(t *testing.T) {
	const host = "eos-sg.aigc.exp.bcevod.com"
	boundary := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, name := range []string{"gemini-3.6-flash", "gemini-3.7-flash", "gemini-3.8-flash"} {
		t.Run(name, func(t *testing.T) {
			before, ok := baiduInternationalChannelPrice(host, name, boundary.Add(-time.Second))
			require.True(t, ok)
			assert.Equal(t, 0.75, before.Input)
			assert.Equal(t, 3.75, *before.Output)
			assert.Equal(t, 0.08, *before.CacheRead)
			after, ok := baiduInternationalChannelPrice(host, name, boundary)
			require.True(t, ok)
			assert.Equal(t, 1.5, after.Input)
			assert.Equal(t, 7.5, *after.Output)
			assert.Equal(t, 0.15, *after.CacheRead)
			_, ok = baiduInternationalChannelPrice("vod.gz.baidubce.com", name, boundary)
			assert.False(t, ok)
		})
	}
}

func TestMuleRouterDocParsingAndTaskExpressions(t *testing.T) {
	pages := map[string]string{
		"/berry-1.0":             "# Berry 1.0\n\n## Pricing\n\n| Resolution | Unit price |\n| :- | -: |\n| 480p | \\$0.050 / second |\n| 720p | \\$0.100 / second |\n| 1080p (default) | \\$0.200 / second |\n",
		"/berry-1.0-pro":         "# Berry 1.0 Pro\n\n## Pricing\n\n| Resolution | Unit price |\n| :- | -: |\n| 1080p (default) | \\$0.18 / second |\n| 2K | \\$0.20 / second |\n| 4K | \\$0.23 / second |\n",
		"/berry-1.0-turbo":       "# Berry 1.0 Turbo\n\n## Pricing\n\n| Resolution | Unit price |\n| :- | -: |\n| 480p | \\$0.068 / second |\n| 720p | \\$0.140 / second |\n| 1080p (default) | \\$0.280 / second |\n",
		"/berry-1.0-pro-turbo":   "# Berry 1.0 Pro Turbo\n\n## Pricing\n\n| Resolution | Unit price |\n| :- | -: |\n| 1080p (default) | \\$0.26 / second |\n| 2K | \\$0.28 / second |\n| 4K | \\$0.31 / second |\n",
		"/wan2.7-i2v-spicy":      "# Wan 2.7 I2V Spicy\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| 720p video | \\$0.13 / second |\n| 1080p video | \\$0.20 / second |\n| Prompt rewriting | Free |\n",
		"/wan2.2-i2v-spicy":      "# Wan 2.2 I2V Spicy\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| 480p video | \\$0.02 / second |\n| 720p video | \\$0.04 / second |\n| Prompt rewriting | \\$0.001 / request |\n",
		"/w2.2-i2v-lora":         "# Wan 2.2 I2V LoRA\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| 480p video | \\$0.02 / second |\n| 720p video | \\$0.04 / second |\n| LoRA weights | Free |\n",
		"/wan-animate":           "# Wan Animate\n\n## Pricing\n\n| Resolution | Price (USD) |\n| :- | -: |\n| 480p | \\$0.053 / second |\n| 720p | \\$0.11 / second |\n",
		"/flashvsr":              "# FlashVSR\n\n## Pricing\n\n| Resolution | Price (USD) |\n| :- | -: |\n| 720p | \\$0.0160 / second |\n| 1080p | \\$0.0240 / second |\n| 2k | \\$0.0320 / second |\n| 4k | \\$0.0530 / second |\n",
		"/z-image-spicy":         "# Z Image Spicy\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| Image generation | \\$0.013 / image |\n| Prompt rewriting | \\$0.001 / request |\n",
		"/z-image-spicy-pro":     "# Z Image Spicy Pro\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| Image generation | \\$0.02 / image |\n",
		"/qwen-image-edit-spicy": "# Qwen Image Edit Spicy\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| Image editing (1 image) | \\$0.04 / image |\n| Image editing (2 images) | \\$0.043 / image |\n| Image editing (3 images) | \\$0.046 / image |\n",
		"/face-swap":             "# Face Swap\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| Face Swap | \\$0.013 / image |\n",
		"/head-swap":             "# Head Swap\n\n## Pricing\n\n| Item | Price (USD) |\n| :- | -: |\n| Head Swap | \\$0.013 / image |\n",
		"/carrothub-papaya-1.0":  "> Input costs USD 0.15 per million tokens; output costs USD 0.45 per million tokens.\n",
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := pages[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprint(w, body)
	}))
	defer server.Close()

	specs := make([]customMuleRouterDocSpec, len(customMuleRouterDocPages))
	for i, spec := range customMuleRouterDocPages {
		spec.URL = server.URL + "/" + spec.Model
		specs[i] = spec
	}
	prices, err := fetchCustomMuleRouterPricesFrom(t.Context(), server.Client(), specs)
	require.NoError(t, err)
	require.Len(t, prices, len(customMuleRouterDocPages))

	assert.Equal(t, 0.15, prices["carrothub-papaya-1.0"].Input)
	require.NotNil(t, prices["carrothub-papaya-1.0"].Output)
	assert.Equal(t, 0.45, *prices["carrothub-papaya-1.0"].Output)
	assert.Equal(t, 0.05, prices["berry-1.0"].Input)
	assert.Equal(t, 0.013, prices["z-image-spicy"].Input)

	for _, spec := range specs {
		expr, ok := customVendorSyncExpr(spec.Model, prices[spec.Model])
		require.True(t, ok, "sync expression for %s", spec.Model)
		assert.Empty(t, customBillingExprError(spec.Model, expr), "validation failed for %s: %s", spec.Model, expr)
	}
}

func TestMuleRouterChannelPricingSyncRecordAndReconciliation(t *testing.T) {
	db := setupCustomVendorCatalogDB(t)
	require.NoError(t, db.AutoMigrate(&model.CustomChannelPrice{}, &model.QuotaData{}))

	now := time.Date(2026, 11, 27, 8, 0, 0, 0, time.UTC)
	wanPrice := customVendorPrice{
		Provider: customMuleRouterProvider,
		Tiers: []customVendorTier{
			{When: map[string]string{"resolution": "480p", "prompt_extend": "false"}, Usage: map[string]float64{"seconds": 0.02}},
			{When: map[string]string{"resolution": "480p", "prompt_extend": "true"}, Usage: map[string]float64{"seconds": 0.02, "per_request": 0.001}},
			{When: map[string]string{"resolution": "720p", "prompt_extend": "false"}, Usage: map[string]float64{"seconds": 0.04}},
			{When: map[string]string{"resolution": "720p", "prompt_extend": "true"}, Usage: map[string]float64{"seconds": 0.04, "per_request": 0.001}},
		},
	}
	papayaOut := 0.45
	papayaPrice := customVendorPrice{Provider: customMuleRouterProvider, Input: 0.15, Output: &papayaOut}

	for name, price := range map[string]customVendorPrice{
		"wan2.2-i2v-spicy":     wanPrice,
		"carrothub-papaya-1.0": papayaPrice,
	} {
		row := customVendorRowFromPrice(name, "mulerouter", price, now.Unix())
		require.NoError(t, db.Create(&row).Error)
	}

	syncData, handled, err := fetchCustomPricingSync(t.Context(), nil, dto.UpstreamDTO{
		ID:      1,
		Name:    "MuleRouter",
		BaseURL: "https://api.mulerouter.ai",
	})
	require.True(t, handled)
	require.NoError(t, err)
	effectiveMule := effectivePricingSyncData(syncData)
	muleModes := effectiveMule[billing_setting.BillingModeField].(map[string]any)
	muleExprs := effectiveMule[billing_setting.BillingExprField].(map[string]any)
	assert.Equal(t, billing_setting.BillingModeTieredExpr, muleModes["wan2.2-i2v-spicy"])
	assert.Equal(t, billing_setting.BillingModeTieredExpr, muleModes["carrothub-papaya-1.0"])
	assert.Contains(t, muleExprs["wan2.2-i2v-spicy"], `+ 0.001`)

	base := "https://api.mulerouter.ai"
	channel := &model.Channel{
		Name:   "mulerouter",
		Key:    "sk-mulerouter",
		Status: common.ChannelStatusEnabled,
		Models: "wan2.2-i2v-spicy,carrothub-papaya-1.0",
	}
	channel.BaseURL = &base
	require.NoError(t, db.Create(channel).Error)

	// Record skips upstream /api/pricing for mulerouter and persists catalog
	// prices under the channel.
	written, err := recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, written)

	usageTime := time.Now().UTC().Add(time.Hour).Truncate(time.Hour)
	// Multi-request usage scales the flat per_request surcharge across all requests.
	require.NoError(t, db.Create(&[]model.QuotaData{
		{
			ChannelID:   channel.Id,
			ModelName:   "wan2.2-i2v-spicy",
			CreatedAt:   usageTime.Unix(),
			Count:       3,
			UsageUnit:   model.UsageUnitSecond,
			UsageAmount: 15,
			Quota:       100,
		},
		{
			ChannelID:        channel.Id,
			ModelName:        "carrothub-papaya-1.0",
			CreatedAt:        usageTime.Unix(),
			Count:            1,
			TokenUsed:        1200000,
			PromptTokens:     1000000,
			CompletionTokens: 200000,
			Quota:            120,
		},
	}).Error)

	rep, err := model.CompareUpstreamBill(channel.Id, []model.UpstreamBillEntry{
		{Wall: usageTime.Unix() + 60, Model: "wan2.2-i2v-spicy", Cost: 0.453, Requests: 3, UsageUnit: model.UsageUnitSecond, UsageAmount: 15},
		{Wall: usageTime.Unix() + 120, Model: "carrothub-papaya-1.0", PromptTokens: 1000000, CompletionTokens: 200000, Cost: 0.24, Requests: 1},
	}, nil, 0, nil)
	require.NoError(t, err)
	require.Len(t, rep.Rows, 2)

	byModel := make(map[string]model.UpstreamBillRow, 2)
	for _, row := range rep.Rows {
		byModel[row.Model] = row
	}
	require.NotNil(t, byModel["wan2.2-i2v-spicy"].Expected)
	assert.InDelta(t, 0.30, byModel["wan2.2-i2v-spicy"].Expected.Lowest, 1e-9)
	assert.InDelta(t, 0.603, byModel["wan2.2-i2v-spicy"].Expected.Highest, 1e-9)
	require.NotNil(t, byModel["carrothub-papaya-1.0"].Expected)
	assert.InDelta(t, 0.24, byModel["carrothub-papaya-1.0"].Expected.Lowest, 1e-9)
	assert.InDelta(t, 0.24, byModel["carrothub-papaya-1.0"].Expected.Highest, 1e-9)
}

func TestMioRouterCatalogSyncChannelRecordingAndReconciliation(t *testing.T) {
	db := setupCustomVendorCatalogDB(t)
	require.NoError(t, db.AutoMigrate(&model.CustomChannelPrice{}, &model.QuotaData{}))

	prices := fetchCustomMioRouterVendorPrices()
	require.Len(t, prices, 45)
	for name, price := range prices {
		expr, ok := customVendorSyncExpr(name, price)
		require.True(t, ok, "sync expression for %s", name)
		if len(price.Tiers) > 0 && price.Tiers[0].Usage != nil {
			assert.Empty(t, customBillingExprError(name, expr), "validation failed for %s: %s", name, expr)
		}
	}

	syncData, handled, err := fetchCustomPricingSync(t.Context(), nil, dto.UpstreamDTO{
		ID:      1,
		Name:    "MioRouter",
		BaseURL: "https://api.miorouter.com",
	})
	require.True(t, handled)
	require.NoError(t, err)
	effective := effectivePricingSyncData(syncData)
	syncModes := effective[billing_setting.BillingModeField].(map[string]any)
	syncExprs := effective[billing_setting.BillingExprField].(map[string]any)
	require.Len(t, syncModes, 45)
	require.Len(t, syncExprs, 45)

	assert.Contains(t, syncExprs["deepseek_v4_flash_0731"], `hour("Asia/Shanghai") >= 8 && hour("Asia/Shanghai") < 22`)
	assert.Contains(t, syncExprs["deepseek_v4_flash_0731"], `p * 0.44 + cr * 0.044 + c * 1.32`)
	assert.Contains(t, syncExprs["deepseek_v4_flash_0731"], `p * 0.22 + cr * 0.022 + c * 0.66`)

	assert.Contains(t, syncExprs["deepseek_v4.1_flash"], `hour("Asia/Shanghai") >= 8 && hour("Asia/Shanghai") < 22`)
	assert.Contains(t, syncExprs["deepseek_v4.1_flash"], `p * 0.3 + cr * 0.006 + c * 1.2`)
	assert.Contains(t, syncExprs["deepseek_v4.1_flash"], `p * 0.15 + cr * 0.003 + c * 0.6`)

	assert.Equal(t, `tier("base", p * 2 + c * 6 + cr * 0.25 + cc * 2.5)`, syncExprs["Quenepa3.8_max"])
	assert.Equal(t, `tier("base", p * 0.15 + c * 0.47 + cr * 0.016 + cc * 0.2)`, syncExprs["Quenepa3.8_flash"])

	assert.Contains(t, syncExprs["Strawberry1.0_SD_Turbo"], `u("seconds") * 0.085`)
	assert.Contains(t, syncExprs["Strawberry1.0_SD_Turbo"], `u("input_seconds") * 0.043`)

	assert.Contains(t, syncExprs["Berry0.7_i2v_pro"], `u("seconds") * 0.13`)
	assert.Contains(t, syncExprs["Berry0.7_i2v_pro"], `u("seconds") * 0.2`)

	assert.Contains(t, syncExprs["Berry0.6_i2v_flash"], `u("audio") == true`)
	assert.Contains(t, syncExprs["Berry0.6_i2v_flash"], `u("seconds") * 0.05`)
	assert.Contains(t, syncExprs["Berry0.6_i2v_flash"], `u("seconds") * 0.025`)
	assert.Contains(t, syncExprs["Berry0.6_i2v_flash"], `u("seconds") * 0.075`)
	assert.Contains(t, syncExprs["Berry0.6_i2v_flash"], `u("seconds") * 0.0375`)

	for _, name := range []string{"Berry0.7_i2v", "Berry0.7", "Berry0.7_videoedit", "Berry0.5_i2v_preview"} {
		require.Contains(t, syncExprs, name)
	}

	assert.Contains(t, syncExprs["Quenepa_image_3.0_pro"], `u("image_count") * 0.04 + u("input_images") * 0.003`)
	assert.Contains(t, syncExprs["Quenepa_image_3.0_pro"], `u("image_count") * 0.075 + u("input_images") * 0.003`)

	assert.Equal(t, `tier("base", u("calls") * 0.001)`, syncExprs["Zimage1.0_pro_prompt"])

	now := time.Now().UTC().Unix()
	for _, name := range []string{"Berry1.0_SD_Turbo", "Papaya1.0", "Quenepa_image_3.0"} {
		row := customVendorRowFromPrice(name, "miorouter", prices[name], now)
		require.NoError(t, db.Create(&row).Error)
	}

	base := "https://api.miorouter.com"
	mappingJSON := `{"wan3.0-video":"Berry1.0","wan2.6-I2V-flash":"Berry0.6_i2v_flash","qwen3.8-max":"Quenepa3.8_max"}`
	channel := &model.Channel{
		Name:         "miorouter",
		Key:          "sk-miorouter",
		Status:       common.ChannelStatusEnabled,
		Models:       "Berry1.0_SD_Turbo,Papaya1.0",
		ModelMapping: &mappingJSON,
	}
	channel.BaseURL = &base
	require.NoError(t, db.Create(channel).Error)

	// Syncing from a MioRouter channel with model_mapping also emits prices
	// under each mapped external model name in ratio_sync's effective format.
	mappedSync, handled, err := fetchCustomPricingSync(t.Context(), nil, dto.UpstreamDTO{
		ID:      channel.Id,
		Name:    channel.Name,
		BaseURL: base,
	})
	require.True(t, handled)
	require.NoError(t, err)
	effectiveMapped := effectivePricingSyncData(mappedSync)
	mappedExprs := effectiveMapped[billing_setting.BillingExprField].(map[string]any)
	assert.Equal(t, mappedExprs["Berry1.0"], mappedExprs["wan3.0-video"])
	assert.Equal(t, mappedExprs["Berry0.6_i2v_flash"], mappedExprs["wan2.6-I2V-flash"])
	assert.Equal(t, mappedExprs["Quenepa3.8_max"], mappedExprs["qwen3.8-max"])

	// Skips /api/pricing HTTP call and records catalog prices under the channel.
	written, err := recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, written)

	usageTime := time.Now().UTC().Add(time.Hour).Truncate(time.Hour)
	require.NoError(t, db.Create(&[]model.QuotaData{
		{
			ChannelID:   channel.Id,
			ModelName:   "Berry1.0_SD_Turbo",
			CreatedAt:   usageTime.Unix(),
			Count:       2,
			UsageUnit:   model.UsageUnitSecond,
			UsageAmount: 10,
			Quota:       200,
		},
		{
			ChannelID:        channel.Id,
			ModelName:        "Papaya1.0",
			CreatedAt:        usageTime.Unix(),
			Count:            1,
			TokenUsed:        1200000,
			PromptTokens:     1000000,
			CompletionTokens: 200000,
			Quota:            120,
		},
	}).Error)

	rep, err := model.CompareUpstreamBill(channel.Id, []model.UpstreamBillEntry{
		{Wall: usageTime.Unix() + 60, Model: "Berry1.0_SD_Turbo", Cost: 0.85, Requests: 2, UsageUnit: model.UsageUnitSecond, UsageAmount: 10},
		{Wall: usageTime.Unix() + 120, Model: "Papaya1.0", PromptTokens: 1000000, CompletionTokens: 200000, Cost: 0.24, Requests: 1},
	}, nil, 0, nil)
	require.NoError(t, err)
	require.Len(t, rep.Rows, 2)

	byModel := make(map[string]model.UpstreamBillRow, 2)
	for _, row := range rep.Rows {
		byModel[row.Model] = row
	}
	require.NotNil(t, byModel["Berry1.0_SD_Turbo"].Expected)
	assert.InDelta(t, 0.75, byModel["Berry1.0_SD_Turbo"].Expected.Lowest, 1e-9)
	assert.InDelta(t, 1.20, byModel["Berry1.0_SD_Turbo"].Expected.Highest, 1e-9)
	require.NotNil(t, byModel["Papaya1.0"].Expected)
	assert.InDelta(t, 0.24, byModel["Papaya1.0"].Expected.Lowest, 1e-9)
	assert.InDelta(t, 0.24, byModel["Papaya1.0"].Expected.Highest, 1e-9)

	// Hybrid plugins expose both task models (meta.models) and chat models
	// (meta.relay[].models) in channel model preview and plugin options.
	mioPluginCh := &model.Channel{Type: constant.ChannelTypeTaskPlugin}
	mioPluginCh.SetSetting(dto.ChannelSettings{TaskPluginKey: "miorouter"})
	mioIDs, err := fetchChannelUpstreamModelIDs(mioPluginCh)
	require.NoError(t, err)
	assert.Len(t, mioIDs, 45)
	assert.Contains(t, mioIDs, "Papaya1.0")
	assert.Contains(t, mioIDs, "Quenepa_plus_character")
	assert.Contains(t, mioIDs, "Quenepa3.8_max")
	assert.Contains(t, mioIDs, "Quenepa3.8_flash")
	assert.Contains(t, mioIDs, "deepseek_v4_flash_0731")
	assert.Contains(t, mioIDs, "deepseek_v4.1_flash")
	assert.Contains(t, mioIDs, "Berry1.0_SD_Turbo")
	assert.Contains(t, mioIDs, "Strawberry1.0_SD_Turbo")

	gin.SetMode(gin.TestMode)
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/task_plugin_options", nil)
	GetTaskPluginOptions(ctx)
	var optResp struct {
		Success bool `json:"success"`
		Data    []struct {
			Key    string   `json:"key"`
			Models []string `json:"models"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &optResp))
	require.True(t, optResp.Success)
	byKey := make(map[string][]string, len(optResp.Data))
	for _, opt := range optResp.Data {
		byKey[opt.Key] = opt.Models
	}
	assert.Len(t, byKey["miorouter"], 45)
	assert.Contains(t, byKey["miorouter"], "Papaya1.0")
	assert.Contains(t, byKey["miorouter"], "deepseek_v4_flash_0731")
	assert.Contains(t, byKey["miorouter"], "deepseek_v4.1_flash")
	assert.Contains(t, byKey["miorouter"], "Strawberry1.0_SD_Turbo")
	assert.Len(t, byKey["mulerouter"], 15)
	assert.Contains(t, byKey["mulerouter"], "carrothub-papaya-1.0")
}
