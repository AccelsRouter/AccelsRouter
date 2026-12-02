package controller

import (
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
)

// Baidu VOD publishes its list prices in documents rather than at /api/pricing.
func customBaiduPricingSyncData(channelID int) (map[string]any, error) {
	channel, err := model.GetChannelById(channelID, false)
	if err != nil {
		return nil, err
	}
	base := channel.GetBaseURL()
	if customChannelVendorSource(base) != customChannelListPriceSource || model.IsByokChannel(channelID) {
		return nil, errors.New("pricing source must be a saved Baidu VOD platform channel")
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	host := strings.ToLower(parsed.Hostname())
	prices, manual, err := resolveCustomVendorPrices()
	if err != nil {
		return nil, err
	}
	mapping := make(map[string]string)
	if raw := channel.GetModelMapping(); raw != "" {
		if err := common.UnmarshalJsonStr(raw, &mapping); err != nil {
			return nil, err
		}
	}
	modes := make(map[string]string)
	exprs := make(map[string]string)
	skipped := make(map[string]string)
	at := time.Now()
	for _, served := range channel.GetModels() {
		if served == "" {
			continue
		}
		name := served
		if mapped := mapping[served]; mapped != "" {
			name = mapped
		}
		price, found := baiduChannelListPrice(host, name, at, prices, manual)
		if !found {
			skipped[served] = "No verified Baidu VOD price for " + name
			if strings.HasSuffix(host, ".aigc.exp.bcevod.com") {
				switch name {
				case "gpt-5.5":
					skipped[served] = "Baidu VOD lists short and long context rates without the GPT-5.5 threshold"
				case "gpt-5.6-sol":
					skipped[served] = "Current Baidu VOD GPT-5.6 Sol promotion status is unconfirmed"
				case "gemini-3-flash-preview", "gemini-3.1-flash-lite":
					skipped[served] = "Baidu VOD prices cached audio separately, but the billing expression cannot distinguish cached audio tokens"
				case "gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-2.5-pro", "gemini-3.1-pro-preview":
					skipped[served] = "Baidu VOD lists this model as retired"
				}
			}
			continue
		}
		expr, ok := customVendorSyncExpr(served, price)
		if !ok {
			skipped[served] = "Published Baidu VOD prices do not cover the configured task billing tiers for " + name
			if price.Provider == "Baidu VOD international BS" && name == "doubao-seedance-2-0-260128" {
				skipped[served] += " (4K price missing)"
			}
			continue
		}
		modes[served] = billing_setting.BillingModeTieredExpr
		exprs[served] = expr
	}
	return map[string]any{
		billing_setting.BillingModeField: modes,
		billing_setting.BillingExprField: exprs,
		customPricingSkippedField:        skipped,
	}, nil
}

// Manual prices override the documented rates. International channels require
// a Baidu price rather than assuming that the original model vendor bills them.
func baiduChannelListPrice(host, name string, at time.Time, prices map[string]customVendorPrice, manual map[string]bool) (customVendorPrice, bool) {
	family := customSnapshotDate.ReplaceAllString(name, "")
	for _, candidate := range []string{name, family, customArkSnapshotDate.ReplaceAllString(name, "")} {
		if manual[candidate] {
			return prices[candidate], true
		}
	}
	if strings.HasSuffix(host, ".aigc.exp.bcevod.com") {
		return baiduInternationalChannelPrice(host, name, at)
	}
	for _, candidate := range []string{name, family, customArkSnapshotDate.ReplaceAllString(name, "")} {
		if price, found := prices[candidate]; found {
			return price, true
		}
	}
	return customVendorPrice{}, false
}

// BC, in USD per million tokens. The documented 5-minute and 1-hour
// cache writes are 1.25x and 2x input respectively, as in customVendorTierBody.
// https://tcnxnzs113h4.feishu.cn/wiki/Y6kTwzfvqie1likKVBmcRPr8nOh
var baiduInternationalClaudePrices = map[string][3]float64{
	// Input, output, cache hit.
	"claude-fable-5-2":           {8, 40, 0.20},
	"claude-fable-5-1":           {10, 50, 0.25},
	"claude-fable-5":             {10, 50, 1},
	"claude-opus-5-5":            {4, 20, 0.20},
	"claude-opus-5":              {5, 25, 0.50},
	"claude-opus-4-8":            {5, 25, 0.50},
	"claude-opus-4-7":            {5, 25, 0.50},
	"claude-opus-4-6":            {5, 25, 0.50},
	"claude-opus-4-5-20251101":   {5, 25, 0.50},
	"claude-sonnet-5-5":          {2, 10, 0.10},
	"claude-sonnet-5":            {2, 10, 0.20},
	"claude-sonnet-4-6":          {3, 15, 0.30},
	"claude-sonnet-4-5-20250929": {3, 15, 0.30},
	"claude-haiku-5-5":           {0.10, 0.50, 0.01},
	"claude-haiku-4-5-20251001":  {1, 5, 0.10},
}

// BG, in USD per million tokens, as checked on 2026-12-02.
// https://tcnxnzs113h4.feishu.cn/wiki/DIVfwqjmmiHY6nkjkw8cvz3fnDk
func baiduInternationalGeminiPrice(name string, at time.Time) (customVendorPrice, bool) {
	var input, output float64
	var cache, write, image *float64
	switch name {
	case "gemini-4-hydrogen":
		input, output, cache, write = 1.5, 7.5, new(0.075), new(1.875)
	case "gemini-4-argon":
		input, output, cache = 4, 20, new(0.20)
		if at.Before(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)) {
			input, output, cache = 2, 10, new(0.10)
		}
	case "gemini-3.6-flash", "gemini-3.7-flash", "gemini-3.8-flash":
		input, output, cache = 0.75, 3.75, new(0.08)
		if !at.Before(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
			input, output, cache = 1.5, 7.5, new(0.15)
		}
	case "gemini-3.5-flash":
		input, output, cache = 1.5, 9, new(0.15)
	case "gemini-3.5-flash-lite":
		input, output, cache = 0.30, 2.50, new(0.03)
	case "gemini-3-pro-image":
		input, output, image = 2, 12, new(120.0)
	case "gemini-3.1-flash-image":
		input, output, image = 0.5, 3, new(60.0)
	case "gemini-2.5-flash-image":
		input, output, image = 0.3, 2.5, new(30.0)
	case "gemini-nano-banana-2.1":
		input, output, cache, image = 1.5, 7.5, new(0.15), new(30.0)
	default:
		return customVendorPrice{}, false
	}
	price := customVendorPrice{Provider: "Baidu VOD international BG", Input: input, Output: &output, CacheRead: cache}
	if image != nil || write != nil {
		price.Tiers = []customVendorTier{{Input: input, Output: &output, CacheRead: cache, CacheWrite: write, ImageOutput: image}}
	}
	return price, true
}

// BO-CHAT, in USD per million tokens, as checked on 2026-12-01.
// https://tcnxnzs113h4.feishu.cn/wiki/UNAYwUChUi8OMbkdvOwcfw2gn4e
var baiduInternationalChatPrices = map[string][2][4]float64{
	// Input, cached input, short-lived cache write, output.
	"gpt-6.1-terra": {{1, 0.05, 1.25, 5}, {2, 0.1, 2.5, 7.5}},
	"gpt-6.1-sol":   {{2, 0.1, 2.5, 10}, {4, 0.2, 5, 15}},
	"gpt-6-astra":   {{10, 1, 12.5, 50}, {20, 2, 25, 75}},
	"gpt-6-sol":     {{2, 0.2, 2.5, 10}, {4, 0.4, 5, 15}},
	"gpt-6-luna":    {{0.1, 0.01, 0.125, 0.5}, {0.2, 0.02, 0.25, 0.75}},
	"gpt-5.6-terra": {{2, 0.2, 2.5, 12}, {4, 0.4, 5, 18}},
	"gpt-5.6-luna":  {{0.2, 0.02, 0.25, 1.2}, {0.4, 0.04, 0.5, 1.8}},
	"gpt-6.2-astra": {{8, 0.4, 10, 40}, {16, 0.8, 20, 60}},
	"gpt-6.2-sol":   {{2, 0.1, 2.5, 10}, {4, 0.2, 5, 15}},
}
