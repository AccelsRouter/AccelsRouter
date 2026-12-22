package relay

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDistributorPriceScenarios(t *testing.T) {
	for _, tc := range []struct {
		label, expr string
		fixed       bool
		actual      billingexpr.TokenParams
	}{
		{"image output tier", `c > 1000 ? tier("high",p+img*6+c) : tier("low",p+img+c)`, false, billingexpr.TokenParams{Img: 1000, Len: 1000, C: 1100}},
		{"audio output tier", `c > 1000 ? tier("high",p+ai*6+c) : tier("low",p+ai+c)`, false, billingexpr.TokenParams{AI: 1000, Len: 1000, C: 1100}},
		{"cache output tier", `c > 1000 ? tier("high",p+cc*6+c) : tier("low",p+cc+c)`, false, billingexpr.TokenParams{CC: 1000, Len: 1000, C: 1100}},
		{"completion tier", `c > 1000 ? tier("high",p+c*5) : tier("low",p+c)`, false, billingexpr.TokenParams{P: 1000, C: 2000, Len: 1000}},
		{"partial cache", `cr > 0 && p > 0 ? tier("partial",p*4+cr*4) : tier("other",p+cr)`, true, billingexpr.TokenParams{P: 500, CR: 500, Len: 1000}},
		{"cache write", `tier("base",p+cr+cc*4)`, true, billingexpr.TokenParams{CC: 1000, Len: 1000}},
		{"image cache", `tier("base",p+cr+img+img_cr*4+c)`, false, billingexpr.TokenParams{ImgCR: 1000, Len: 1000}},
		{"estimated length", `len > 1000 ? tier("long",p*4+c*4) : tier("short",p+c)`, false, billingexpr.TokenParams{P: 1100, Len: 1100}},
	} {
		t.Run(tc.label, func(t *testing.T) {
			info := &relaycommon.RelayInfo{ResellerOrgId: 2, OrgWholesaleRatio: 1}
			info.PriceData.GroupRatioInfo.GroupRatio = 1
			info.PriceData.ModelRatio = 1
			info.PriceData.CompletionRatio = 1
			info.PriceData.CacheRatio = 1
			info.PriceData.ImageRatio = 1
			info.PriceData.AudioRatio = 1
			info.PriceData.CacheCreationRatio = 1
			info.SetEstimatePromptTokens(1000)
			info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(2000))}
			info.PriceData.UsePrice = tc.fixed
			info.PriceData.ModelPrice = .002
			below, known := belowPurchasePrice(info, map[string]any{"billing_mode": "tiered_expr", "billing_expr": tc.expr})
			purchase, _, err := billingexpr.RunExpr(tc.expr, tc.actual)
			require.NoError(t, err)
			sale := (tc.actual.Len + tc.actual.C) * 1e6 / common.QuotaPerUnit
			if tc.fixed {
				sale = info.PriceData.ModelPrice * 1e6
			}
			require.Greater(t, purchase, sale)
			assert.True(t, below)
			assert.True(t, known)

		})
	}
}

func TestDistributorPriceUncertainty(t *testing.T) {
	info := &relaycommon.RelayInfo{ResellerOrgId: 2, OrgWholesaleRatio: 1}
	info.PriceData.GroupRatioInfo.GroupRatio = 1
	info.PriceData.ModelRatio = 1
	info.PriceData.CompletionRatio = 1
	info.PriceData.CacheRatio = 1
	info.SetEstimatePromptTokens(1000)
	info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(2000))}
	for _, tc := range []struct {
		expr  string
		known bool
	}{
		{`tier("even",p*2+c*2)`, true},
		{`tier("nonlinear",p+c*c/10000)`, false},
	} {
		below, known := belowPurchasePrice(info, map[string]any{"billing_mode": "tiered_expr", "billing_expr": tc.expr})
		assert.False(t, below)
		assert.Equal(t, tc.known, known)
	}

	info.PriceData.UsePrice = true
	info.PriceData.ModelPrice = .01
	below, known := belowPurchasePrice(info, map[string]any{"billing_mode": "tiered_expr", "billing_expr": `len > 128000 ? tier("long",p*2+c) : tier("short",p+c)`})
	assert.False(t, below)
	assert.True(t, known)
}
