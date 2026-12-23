package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The discount matches an exact full-model-name key first, then the longest
// matching PREFIX, defaulting to 1.0 (no discount) when nothing matches.
func TestRetailDiscountFor(t *testing.T) {
	d := map[string]float64{"deepseek": 0.6, "kimi": 0.8, "claude": 0.9}
	assert.Equal(t, 0.6, RetailDiscountFor("deepseek-chat", d), "prefix")
	assert.Equal(t, 0.6, RetailDiscountFor("DeepSeek-Reasoner", d), "case-insensitive")
	assert.Equal(t, 0.9, RetailDiscountFor("claude-opus-4", d), "prefix")
	assert.Equal(t, 0.8, RetailDiscountFor("kimi-k2", d))
	assert.Equal(t, 1.0, RetailDiscountFor("gpt-4o", d), "no matching series = no discount")
	assert.Equal(t, 1.0, RetailDiscountFor("anything", map[string]float64{}), "empty table = no discount")

	// Exact full-model-name key beats a shorter prefix key.
	exact := map[string]float64{"claude": 0.9, "claude-opus-4-8": 0.5}
	assert.Equal(t, 0.5, RetailDiscountFor("claude-opus-4-8", exact), "exact name wins")
	assert.Equal(t, 0.9, RetailDiscountFor("claude-opus-4-1", exact), "falls back to prefix")

	// A token that is only a mid-string substring (not a prefix) no longer
	// matches — matching is prefix/exact, not "contains".
	assert.Equal(t, 1.0, RetailDiscountFor("claude-opus-4", map[string]float64{"opus": 0.7}), "mid-substring is not a prefix")

	// WholesaleRatioFor shares the same precedence.
	assert.Equal(t, 0.5, WholesaleRatioFor("claude-opus-4-8", exact))
	assert.Equal(t, 1.0, WholesaleRatioFor("gpt-4o", exact))
}

func TestSourceWholesalePricing(t *testing.T) {
	parent := &Organization{WholesaleRatios: `{"*":0.7,"=~source/official/chat":0.85}`}
	child := &Organization{WholesaleRatios: `{"*":0.8,"=~source/official/chat":0.95}`}
	quote := DistributorQuote{
		Catalog: []string{"chat"},
		Sources: map[string][]string{"chat": {"account_pool", "official"}},
	}
	patch := map[string]int{SourceRateName("chat", "official"): 90, SourceRateName("chat", "account_pool"): 75}
	stored, pending, err := child.modelQuote(parent, quote, patch, false)
	require.NoError(t, err)
	assert.Empty(t, pending, "a source-specific reduction applies without consent")
	rates := ParseWholesaleRatios(stored)
	assert.Equal(t, 0.9, SourceWholesaleRatio("chat", "official", rates))
	assert.Equal(t, 0.75, SourceWholesaleRatio("chat", "account_pool", rates))
	assert.Equal(t, 0.8, SourceWholesaleRatio("chat", "", rates), "other routes retain their model fallback")

	child.WholesaleRatios = stored
	_, pending, err = child.modelQuote(parent, quote, map[string]int{SourceRateName("chat", "account_pool"): 95}, false)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{SourceRateName("chat", "account_pool"): 95}, (&Organization{PendingModels: pending}).PendingModelRates())
	_, _, err = child.modelQuote(parent, quote, map[string]int{SourceRateName("chat", "official"): 80}, false)
	require.ErrorIs(t, err, ErrDistributor, "a source may not be quoted below its parent")
	_, _, err = child.modelQuote(parent, quote, map[string]int{SourceRateName("chat", "cloud_resale"): 100}, false)
	require.ErrorIs(t, err, ErrDistributor, "the source must be part of the actual catalog")
	routes := DistributorChannelSources{"chat": {{"official"}, {"account_pool"}}}
	assert.Equal(t, []string{"chat"}, AffordableDistributorModels(parent, child, []string{"chat"}, routes))
	parent = &Organization{WholesaleRatios: `{"*":0.85}`}
	child = &Organization{WholesaleRatios: `{"*":0.7,"=~source/official/chat":0.9}`}
	assert.Equal(t, []string{"chat"}, AffordableDistributorModels(parent, child, []string{"chat"}, routes), "a usable source keeps the model available")
	routes["chat"] = [][]string{{"account_pool"}}
	assert.Empty(t, AffordableDistributorModels(parent, child, []string{"chat"}, routes))
	child.WholesaleRatios = `{"*":1,"=~source/account_pool/chat":0.7}`
	assert.Empty(t, AffordableDistributorModels(parent, child, []string{"chat"}, routes), "an overridden source cannot use the model-wide price")
}

// The offerable-model allow-set matches an exact name (or its normalized alias)
// and also a series PREFIX, so "deepseek" permits every "deepseek*" model.
func TestModelAllowedBy(t *testing.T) {
	// nil set = unrestricted.
	assert.True(t, ModelAllowedBy(nil, "anything", "anything"))

	set := map[string]bool{"deepseek": true, "gpt-4o": true}
	assert.True(t, ModelAllowedBy(set, "deepseek-chat", "deepseek-chat"), "prefix series")
	assert.True(t, ModelAllowedBy(set, "DeepSeek-V3", "deepseek-v3"), "case-insensitive prefix")
	assert.True(t, ModelAllowedBy(set, "gpt-4o", "gpt-4o"), "exact")
	assert.False(t, ModelAllowedBy(set, "claude-opus-4", "claude-opus-4"), "no matching series")
	// An entry that is only a mid-string substring must NOT match (prefix only).
	assert.False(t, ModelAllowedBy(map[string]bool{"seek": true}, "deepseek-chat", "deepseek-chat"))
}

// Round-trip: invalid ratios/tokens are dropped; empty map serializes to "".
func TestRetailDiscountsSerialization(t *testing.T) {
	stored, err := MarshalRetailDiscounts(map[string]float64{
		"deepseek": 0.6, "  Claude ": 0.9, "markup": 1.5, "max": 2, "bad": 2.01, "zero": 0, "": 0.5,
	})
	require.NoError(t, err)
	parsed := ParseRetailDiscounts(stored)
	assert.Equal(t, 0.6, parsed["deepseek"])
	assert.Equal(t, 0.9, parsed["claude"], "trimmed + lowercased")
	assert.Equal(t, 1.5, parsed["markup"])
	assert.Equal(t, 2.0, parsed["max"])
	assert.NotContains(t, parsed, "bad", ">2 dropped")
	assert.NotContains(t, parsed, "zero", "<=0 dropped")
	assert.Len(t, parsed, 4)

	empty, err := MarshalRetailDiscounts(map[string]float64{"bad": 2.01})
	require.NoError(t, err)
	assert.Equal(t, "", empty)
	assert.Empty(t, ParseRetailDiscounts(""))
}

// The overlay computes per-model retail = standard × matched ratio and the
// total, without touching the standard (billed) quota.
func TestApplyRetailDiscounts(t *testing.T) {
	report := &OrgUsageReport{
		ByModel: []OrgUsageBucket{
			{Key: "deepseek-chat", Quota: 1000},
			{Key: "gpt-4o", Quota: 500},
		},
	}
	report.ApplyRetailDiscounts(map[string]float64{"deepseek": 0.6})
	assert.Equal(t, int64(600), report.ByModel[0].RetailQuota, "deepseek 0.6")
	assert.Equal(t, int64(500), report.ByModel[1].RetailQuota, "unmatched = standard")
	assert.Equal(t, int64(1100), report.TotalRetailQuota)
	assert.Equal(t, int64(1000), report.ByModel[0].Quota, "standard billed quota unchanged")
}

// What a customer can call is its own selection out of the reseller's catalog,
// or the whole catalog when it has none, each model at the reseller's discount.
func TestCustomerCallableModels(t *testing.T) {
	catalog := []string{"gpt-4o", "gpt-4o-mini", "claude-sonnet-5", "deepseek-chat"}
	discounts, err := MarshalRetailDiscounts(map[string]float64{"gpt-": 0.9, "gpt-4o-mini": 0.8})
	require.NoError(t, err)

	open := &Organization{RetailDiscounts: discounts}
	assert.Equal(t, []ResellerCustomerModel{
		{Name: "gpt-4o", Discount: 0.9},
		{Name: "gpt-4o-mini", Discount: 0.8},
		{Name: "claude-sonnet-5", Discount: 1},
		{Name: "deepseek-chat", Discount: 1},
	}, CustomerCallableModels(open, catalog))

	// A selected model the reseller may no longer offer is not callable.
	picked := &Organization{RetailDiscounts: discounts, AllowedModels: `["gpt-4o-mini","deepseek-chat","retired-model"]`}
	assert.Equal(t, []ResellerCustomerModel{
		{Name: "gpt-4o-mini", Discount: 0.8},
		{Name: "deepseek-chat", Discount: 1},
	}, CustomerCallableModels(picked, catalog))

	assert.Empty(t, CustomerCallableModels(&Organization{}, nil))
}
