package relay

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A stream the upstream ends without a single event is refunded only on a
// channel that does not charge such failures, and it is logged even with
// error logs off.
func TestWaiveEmptyStreamFailure(t *testing.T) {
	require.NoError(t, i18n.Init())
	database := setupRelayChannelDB(t)
	require.NoError(t, database.AutoMigrate(&model.Log{}, &model.User{}))
	previousLogDB, previousRedis := model.LOG_DB, common.RedisEnabled
	previousErrorLog, previousTimeout := constant.ErrorLogEnabled, constant.StreamingTimeout
	model.LOG_DB, common.RedisEnabled = database, false
	constant.ErrorLogEnabled, constant.StreamingTimeout = false, 30
	t.Cleanup(func() {
		model.LOG_DB, common.RedisEnabled = previousLogDB, previousRedis
		constant.ErrorLogEnabled, constant.StreamingTimeout = previousErrorLog, previousTimeout
	})

	stream := func(body string, noCharge bool) (*gin.Context, *relaycommon.RelayInfo) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		info := &relaycommon.RelayInfo{IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{}}
		info.ChannelSetting.NoChargeEmptyFailure = noCharge
		helper.StreamScannerHandler(c, &http.Response{Body: io.NopCloser(strings.NewReader(body))}, info, func(string, *helper.StreamResult) {})
		return c, info
	}

	// Fork: exercise the real token reservation and asynchronous wallet refund.
	t.Run("empty stream restores both wallets, budgets and token exactly once", func(t *testing.T) {
		require.NoError(t, database.AutoMigrate(&model.Token{}, &model.WorkspaceToken{}, &model.Workspace{}, &model.Organization{}, &model.OrgAccount{}, &model.ResellerCustomerLink{}))
		token := model.Token{Id: 91173, UserId: 7, Key: "empty-stream-test", RemainQuota: 500}
		t.Cleanup(func() { model.InvalidateTokenWorkspaceCache(token.Id) })
		member := model.OrgAccount{OrgId: 1, UserId: 7, MonthlyBudget: 500}
		ws := model.Workspace{Id: 31, OrgId: 1, Name: "test", Status: model.OrgStatusActive, MonthlyBudget: 500}
		for _, row := range []any{&token, &member, &ws,
			&model.WorkspaceToken{WorkspaceId: ws.Id, TokenId: token.Id},
			&model.Organization{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 500, RetailDiscounts: `{"demo":1.5}`},
			&model.Organization{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 500, WholesaleRatios: `{"demo":1.2}`},
			&model.ResellerCustomerLink{CustomerOrgId: 1, ResellerOrgId: 2},
		} {
			require.NoError(t, database.Create(row).Error)
		}
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		info := &relaycommon.RelayInfo{UserId: 7, TokenId: token.Id, TokenKey: token.Key, OriginModelName: "demo", ForcePreConsume: true, IsStream: true, DisablePing: true, ChannelMeta: &relaycommon.ChannelMeta{}}
		info.ChannelSetting.NoChargeEmptyFailure = true
		session, apiErr := service.NewBillingSession(c, info, 100)
		require.Nil(t, apiErr)
		info.Billing = session
		check := func(retail, cost, reserve int) {
			var wallets []int
			require.NoError(t, database.Model(&model.Organization{}).Order("id").Pluck("wallet_quota", &wallets).Error)
			assert.Equal(t, []int{500 - retail, 500 - cost}, wallets)
			require.NoError(t, database.First(&member).Error)
			require.NoError(t, database.First(&ws).Error)
			require.NoError(t, database.First(&token).Error)
			assert.Equal(t, retail, member.PeriodSpend)
			assert.Equal(t, retail, ws.PeriodSpend)
			assert.Equal(t, 500-reserve, token.RemainQuota)
		}
		check(150, 120, 100)
		require.NoError(t, database.AutoMigrate(&model.CustomChannelPrice{}))
		common.SetContextKey(c, constant.ContextKeyChannelId, 9)
		c.Set("model_mapping", `{"demo":"alias","alias":"vendor"}`)
		_, err := model.RecordCustomChannelPrices(9, map[string]map[string]any{"vendor": {"model_ratio": 1.3}}, true, common.GetTimestamp())
		require.NoError(t, err)
		info.PriceData.GroupRatioInfo.GroupRatio = 1
		info.PriceData.ModelRatio = 1
		info.PriceData.CompletionRatio = 2
		// Fork: only distributor reservations impose this candidate limit.
		for _, count := range []int{-1, 0, common.MaxQuota/100 + 1} {
			for _, req := range []dto.Request{
				&dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(100)), N: &count},
				&dto.GeminiChatRequest{GenerationConfig: dto.GeminiChatGenerationConfig{MaxOutputTokens: common.GetPointer(uint(100)), CandidateCount: &count}},
			} {
				info.Request = req
				bad := CheckDistributorRisk(c, info, false)
				require.NotNil(t, bad)
				assert.Equal(t, http.StatusBadRequest, bad.StatusCode)
				assert.Nil(t, CheckDistributorRisk(c, &relaycommon.RelayInfo{Request: req}, false))
			}
		}
		info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(100))}
		rejected := CheckDistributorRisk(c, info, false)
		require.NotNil(t, rejected)
		assert.Equal(t, types.ErrorCodeModelPriceError, rejected.GetErrorCode())
		assert.False(t, RetryDistributorCost(c, rejected.Err, 9, info.OriginModelName, 0))
		require.True(t, RetryDistributorCost(c, rejected.Err, 9, info.OriginModelName, 1))
		filters := service.GetChannelConstraints(c).Filters
		allowed, _ := model.ChannelSatisfiesFilters(&model.Channel{Id: 9}, info.OriginModelName, filters)
		assert.False(t, allowed)
		allowed, _ = model.ChannelSatisfiesFilters(&model.Channel{Id: 10}, info.OriginModelName, filters)
		assert.True(t, allowed)
		check(150, 120, 100)
		// Retry on a channel without a quote. The cost check allows it, but
		// the output reservation still has to fit all wallets and budgets.
		common.SetContextKey(c, constant.ContextKeyChannelId, 10)
		info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(200))}
		require.NotNil(t, CheckDistributorRisk(c, info, false))
		check(150, 120, 100)
		info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(100))}
		require.Nil(t, CheckDistributorRisk(c, info, false))
		check(300, 240, 200)
		require.Nil(t, CheckDistributorRisk(c, info, false))
		check(300, 240, 200)
		helper.StreamScannerHandler(c, &http.Response{Body: io.NopCloser(strings.NewReader(""))}, info, func(string, *helper.StreamResult) {})
		apiErr = WaiveEmptyStreamFailure(c, info)
		require.NotNil(t, apiErr)
		RefundFailedRequestBilling(c, info, apiErr)
		RefundFailedRequestBilling(c, info, apiErr)
		require.Eventually(t, func() bool {
			var current model.Token
			return database.First(&current, token.Id).Error == nil && current.RemainQuota == 500
		}, 3*time.Second, 10*time.Millisecond)
		check(0, 0, 0)
	})

	t.Run("no-charge channel fails with the upstream message and logs it", func(t *testing.T) {
		c, info := stream(`{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"}}`+"\n", true)

		apiErr := WaiveEmptyStreamFailure(c, info)

		require.NotNil(t, apiErr)
		assert.Equal(t, http.StatusBadGateway, apiErr.StatusCode)
		assert.Equal(t, types.ErrorCodeEmptyResponse, apiErr.GetErrorCode())
		assert.Contains(t, apiErr.Error(), "Overloaded")
		assert.False(t, types.IsSkipRetryError(apiErr), "nothing reached the client, so another channel may answer")
		service.RecordRelayErrorLog(c, 1, apiErr, info)
		var log model.Log
		require.NoError(t, database.Where("type = ?", model.LogTypeError).Last(&log).Error)
		var other map[string]any
		require.NoError(t, common.UnmarshalJsonStr(log.Other, &other))
		assert.Equal(t, true, other["empty_failure"])
	})

	t.Run("charging channel settles as before with the log marked", func(t *testing.T) {
		c, info := stream("", false)

		assert.Nil(t, WaiveEmptyStreamFailure(c, info))
		other := service.GenerateTextOtherInfo(c, info, 1, 1, 1, 0, 0, 0, 1).Snapshot()
		assert.Equal(t, true, other["empty_failure"])
		assert.Equal(t, "error", other["stream_status"].(map[string]any)["status"])
	})

	t.Run("stream with an event is charged", func(t *testing.T) {
		c, info := stream("data: {\"type\":\"message_start\"}\n", true)

		assert.Nil(t, WaiveEmptyStreamFailure(c, info))
	})

	t.Run("final chunk already sent to the client stops retries", func(t *testing.T) {
		c, info := stream("", true)
		helper.Done(c)

		apiErr := WaiveEmptyStreamFailure(c, info)

		require.NotNil(t, apiErr)
		assert.True(t, types.IsSkipRetryError(apiErr))
	})
}

// Fork: cache-aware floors and output reservations for reseller traffic.
func TestDistributorFloorAndReservation(t *testing.T) {
	info := &relaycommon.RelayInfo{OrgWholesaleRatio: .75, ParentResellerId: 1, ParentRatio: .6, ResellerOrgId: 2}
	info.PriceData.GroupRatioInfo.GroupRatio = 1
	info.PriceData.ModelRatio = 1
	info.PriceData.CompletionRatio = 3
	info.PriceData.CacheRatio = .1
	info.SetEstimatePromptTokens(10)
	info.Request = &dto.GeneralOpenAIRequest{MaxCompletionTokens: common.GetPointer(uint(100)), N: common.GetPointer(2)}
	target, err := distributionReserve(info)
	require.NoError(t, err)
	assert.Equal(t, 610, target)
	for _, tc := range []struct {
		name         string
		price        map[string]any
		below, known bool
	}{
		{"no price", nil, false, false},
		{"break even", map[string]any{"model_ratio": .6, "completion_ratio": 3.0, "cache_ratio": .1}, false, true},
		{"parent funds", map[string]any{"model_ratio": .7}, true, true},
		{"output loss", map[string]any{"model_ratio": .5, "completion_ratio": 4.0}, true, true},
		{"full-price cache by default", map[string]any{"model_ratio": .5}, true, true},
		{"cache loss", map[string]any{"model_ratio": .5, "cache_ratio": .2}, true, true},
		{"tier", map[string]any{"billing_mode": "tiered_expr", "billing_expr": `tier("base",p*2+c*3)`}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			below, known := belowPurchasePrice(info, tc.price)
			assert.Equal(t, tc.known, known)
			assert.Equal(t, tc.below, below)
		})
	}
	info.ParentResellerId = 0
	info.PriceData.CacheRatio = 1
	below, known := belowPurchasePrice(info, map[string]any{"model_ratio": .7})
	assert.True(t, known)
	assert.False(t, below)
	info.PriceData.GroupRatioInfo.GroupRatio = .8
	below, known = belowPurchasePrice(info, map[string]any{"model_ratio": .7})
	assert.True(t, known)
	assert.True(t, below)
	info.PriceData.GroupRatioInfo.GroupRatio = 1
	info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{TaskUsageBilling: true, EstimatedQuotaBeforeGroup: common.QuotaPerUnit, QuotaPerUnit: common.QuotaPerUnit, UsageFacts: map[string]any{"seconds": 10.0}}
	below, known = belowPurchasePrice(info, map[string]any{"billing_mode": "tiered_expr", "billing_expr": `tier("base",u("seconds")*0.1)`})
	assert.True(t, known)
	assert.True(t, below)

	_, known = belowPurchasePrice(info, map[string]any{"billing_mode": "tiered_expr", "billing_expr": `tier("base",u("images")*0.1)`})
	assert.False(t, known)
	info.TieredBillingSnapshot = nil
	info.OrgWholesaleRatio = .7
	info.PriceData.UsePrice = true
	info.PriceData.ModelPrice = .1
	for _, tc := range []struct {
		price map[string]any
		loss  bool
	}{
		{map[string]any{"model_price": .07}, false},
		{map[string]any{"model_price": .071}, true},
		{map[string]any{"model_ratio": 200.0}, true},
		{map[string]any{"model_ratio": 100.0}, false},
	} {
		below, known = belowPurchasePrice(info, tc.price)
		assert.True(t, known)
		assert.Equal(t, tc.loss, below)
	}
	info.PriceData.ModelPrice = .002
	info.OrgWholesaleRatio = 1
	info.SetEstimatePromptTokens(1000)
	for _, price := range []map[string]any{
		{"model_ratio": .6, "cache_ratio": 3.0},
		{"billing_mode": "tiered_expr", "billing_expr": `tier("base",p*1.2+cr*3.6+c*1.2)`},
	} {
		below, known = belowPurchasePrice(info, price)
		assert.True(t, known)
		assert.True(t, below)
	}
	info.PriceData.ModelPrice = .1
	info.SetEstimatePromptTokens(10)
	info.Request = &dto.GeneralOpenAIRequest{}
	_, known = belowPurchasePrice(info, map[string]any{"model_ratio": 100.0})
	assert.False(t, known)

	// For token sales and a flat purchase, full cache hits can erase the margin.
	info.Request = &dto.GeneralOpenAIRequest{MaxTokens: common.GetPointer(uint(10))}
	info.SetEstimatePromptTokens(1000)
	info.PriceData.UsePrice = false
	info.PriceData.CacheRatio = .1
	for _, snapshot := range []*billingexpr.BillingSnapshot{nil, {ExprString: `tier("base",p*2+cr*0.2+c*2)`}} {
		info.TieredBillingSnapshot = snapshot
		below, known = belowPurchasePrice(info, map[string]any{"model_price": .001})
		assert.True(t, known)
		assert.True(t, below)
	}
}
