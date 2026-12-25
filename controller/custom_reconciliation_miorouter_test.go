package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMioRouterAccountAPIReconciliationAndModelMapping(t *testing.T) {
	db := setupCustomVendorCatalogDB(t)
	require.NoError(t, db.AutoMigrate(&model.CustomChannelPrice{}, &model.QuotaData{}, &model.Option{}, &model.SystemTask{}))
	origOptionMap := common.OptionMap
	common.OptionMap = map[string]string{}
	t.Cleanup(func() { common.OptionMap = origOptionMap })

	origBase := mioRouterAccountBaseURL
	t.Cleanup(func() { mioRouterAccountBaseURL = origBase })

	// Two calls in different CST hours:
	// - 2026-11-10T02:00:00Z = 10:00 Asia/Shanghai (peak for deepseek_v4.1_flash)
	// - 2026-11-10T15:00:00Z = 23:00 Asia/Shanghai (off-peak for deepseek_v4.1_flash)
	peakTime := time.Date(2026, 11, 10, 2, 0, 0, 0, time.UTC)
	offPeakTime := time.Date(2026, 11, 10, 15, 0, 0, 0, time.UTC)

	var hits atomic.Int32
	var gotAuth atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth.Store(r.Header.Get("Authorization"))
		assert.Equal(t, "/history", r.URL.Path)
		assert.Equal(t, "2026-11-01T00:00:00.000Z", r.URL.Query().Get("from"))
		assert.Equal(t, "2026-11-30T23:59:59.999Z", r.URL.Query().Get("to"))

		n := hits.Add(1)
		// First call triggers 429 with Retry-After: 1 to verify retry behavior.
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"too many requests"}}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		page := r.URL.Query().Get("page")
		if page == "1" {
			body := `{
				"data": [
					{
						"request_id": "req_vid_1",
						"model": "mtree/Berry1.0",
						"status": "SUCCEEDED",
						"status_code": 200,
						"created_at": "2026-11-10T02:05:00Z",
						"amount": "0.50",
						"currency": "USD",
						"api_key_name": "Dev",
						"usage": {"input_video_duration": 2, "output_video_duration": 3, "total_duration": 5}
					},
					{
						"request_id": "req_vid_other_env",
						"model": "mtree/Berry1.0",
						"status": "SUCCEEDED",
						"status_code": 200,
						"created_at": "2026-11-10T02:07:00Z",
						"amount": "9.99",
						"currency": "USD",
						"api_key_name": "Production",
						"usage": {"total_duration": 99}
					},
					{
						"request_id": "req_vid_1",
						"model": "mtree/Berry1.0",
						"status": "SUCCEEDED",
						"status_code": 200,
						"created_at": "2026-11-10T02:05:00Z",
						"amount": "0.50",
						"currency": "USD",
						"api_key_name": "Dev",
						"usage": {"total_duration": 5}
					},
					{
						"request_id": "req_rejected_free",
						"model": "mtree/Berry1.0",
						"status": "REJECTED",
						"status_code": 400,
						"created_at": "2026-11-10T02:06:00Z",
						"amount": "0",
						"currency": "USD",
						"api_key_name": "Dev",
						"usage": {}
					},
					{
						"request_id": "req_vsr_1",
						"model": "mtree/Flashvsr",
						"status": "SUCCEEDED",
						"status_code": 200,
						"created_at": "2026-11-10T02:10:00Z",
						"amount": "0.24",
						"currency": "USD",
						"api_key_name": "Dev",
						"usage": {"output_video_duration": 10}
					}
				],
				"page": 1,
				"page_size": 100,
				"total": 102,
				"timezone": "UTC"
			}`
			// Fill the first page with repeated records to exercise deduplication.
			var pageBody mioRouterHistoryResp
			if err := common.UnmarshalJsonStr(body, &pageBody); err != nil {
				t.Error(err)
				return
			}
			for range 95 {
				pageBody.Data = append(pageBody.Data, pageBody.Data[0])
			}
			encoded, err := common.Marshal(pageBody)
			if err != nil {
				t.Error(err)
				return
			}
			_, _ = w.Write(encoded)
			return
		}
		_, _ = w.Write([]byte(`{
			"data": [
				{
					"request_id": "req_ds_peak",
					"model": "mtree/deepseek_v4.1_flash",
					"status": "SUCCEEDED",
					"status_code": 200,
					"created_at": "2026-11-10T02:20:00Z",
					"amount": "1.50",
					"currency": "USD",
					"api_key_name": "Dev",
					"usage": {"input_tokens": 1000000, "output_tokens": 1000000}
				},
				{
					"request_id": "req_ds_offpeak",
					"model": "mtree/deepseek_v4.1_flash",
					"status": "FAILED",
					"status_code": 500,
					"created_at": "2026-11-10T15:20:00Z",
					"amount": "0.75",
					"currency": "USD",
					"api_key_name": "Dev",
					"usage": {"input_tokens": 1000000, "output_tokens": 1000000}
				}
			],
			"page": 2,
			"page_size": 100,
			"total": 102,
			"timezone": "UTC"
		}`))
	}))
	defer srv.Close()
	mioRouterAccountBaseURL = srv.URL

	base := "https://api.miorouter.com"
	// Case-insensitive mapping target ("berry1.0", "FLASHVSR") plus served alias ("wan3.0-video").
	mappingJSON := `{"wan3.0-video":"berry1.0","vsr-pro":"FLASHVSR"}`
	channel := &model.Channel{
		Name:         "miorouter-prod",
		Key:          "sk-mio-model-key",
		Status:       common.ChannelStatusEnabled,
		Models:       "wan3.0-video,vsr-pro,deepseek_v4.1_flash",
		ModelMapping: &mappingJSON,
	}
	channel.BaseURL = &base
	require.NoError(t, db.Create(channel).Error)

	// Record prices without pre-populating custom_vendor_prices DB table
	// (verifies built-in MioRouter price fallback in recordCustomChannelPrices).
	written, err := recordCustomChannelPrices(t.Context())
	require.NoError(t, err)
	assert.GreaterOrEqual(t, written, 1)

	// Also seed canonical Berry1.0 and deepseek_v4.1_flash channel prices explicitly.
	prices := fetchCustomMioRouterVendorPrices()
	for _, name := range []string{"Berry1.0", "deepseek_v4.1_flash", "flashvsr"} {
		expr, ok := customVendorSyncExpr(name, prices[name])
		require.True(t, ok)
		encoded, err := common.Marshal(map[string]any{
			billing_setting.BillingModeField: billing_setting.BillingModeTieredExpr,
			billing_setting.BillingExprField: expr,
		})
		require.NoError(t, err)
		require.NoError(t, db.Create(&model.CustomChannelPrice{
			ChannelId:   channel.Id,
			ModelName:   name,
			EffectiveAt: peakTime.Add(-time.Hour).Unix(),
			Pricing:     string(encoded),
		}).Error)
	}
	// Seed case-variant mapping target price row to match channel's mapped name.
	for _, pair := range []struct{ mapped, canon string }{{"berry1.0", "Berry1.0"}, {"FLASHVSR", "flashvsr"}} {
		expr, ok := customVendorSyncExpr(pair.canon, prices[pair.canon])
		require.True(t, ok)
		encoded, err := common.Marshal(map[string]any{
			billing_setting.BillingModeField: billing_setting.BillingModeTieredExpr,
			billing_setting.BillingExprField: expr,
		})
		require.NoError(t, err)
		require.NoError(t, db.Create(&model.CustomChannelPrice{
			ChannelId:   channel.Id,
			ModelName:   pair.mapped,
			EffectiveAt: peakTime.Add(-time.Hour).Unix(),
			Pricing:     string(encoded),
		}).Error)
	}

	require.NoError(t, db.Create(&[]model.QuotaData{
		{ChannelID: channel.Id, ModelName: "local-only", CreatedAt: time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC).Unix(), Count: 1},
		{ChannelID: channel.Id, ModelName: "local-only", CreatedAt: time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC).Unix(), Count: 1},
		{
			ChannelID:   channel.Id,
			ModelName:   "wan3.0-video",
			CreatedAt:   peakTime.Unix(),
			Count:       1,
			UsageUnit:   model.UsageUnitSecond,
			UsageAmount: 5,
			Quota:       250,
		},
		{
			ChannelID:   channel.Id,
			ModelName:   "vsr-pro",
			CreatedAt:   peakTime.Unix(),
			Count:       1,
			UsageUnit:   model.UsageUnitSecond,
			UsageAmount: 10,
			Quota:       120,
		},
		{
			ChannelID:        channel.Id,
			ModelName:        "deepseek_v4.1_flash",
			CreatedAt:        peakTime.Unix(),
			Count:            1,
			TokenUsed:        2000000,
			PromptTokens:     1000000,
			CompletionTokens: 1000000,
			Quota:            750,
		},
		{
			ChannelID:        channel.Id,
			ModelName:        "deepseek_v4.1_flash",
			CreatedAt:        offPeakTime.Unix(),
			Count:            1,
			TokenUsed:        2000000,
			PromptTokens:     1000000,
			CompletionTokens: 1000000,
			Quota:            375,
		},
	}).Error)

	gin.SetMode(gin.TestMode)
	call := func(method, target string, body []byte) (int, []byte) {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(method, target, bytes.NewReader(body))
		if len(body) > 0 {
			c.Request.Header.Set("Content-Type", "application/json")
		}
		switch {
		case method == http.MethodPost:
			AdminCompareMioRouterBill(c)
		case method == http.MethodGet:
			AdminGetMioRouterBillCredentials(c)
		case method == http.MethodDelete:
			AdminDeleteMioRouterBillCredentials(c)
		}
		return rec.Code, rec.Body.Bytes()
	}

	accountKey := "mio_acct_secret_12345678"
	payload, err := common.Marshal(map[string]any{
		"channel_id":       channel.Id,
		"period":           "2026-11",
		"account_api_key":  accountKey,
		"api_key_name":     "dev",
		"save_credentials": true,
	})
	require.NoError(t, err)

	code, respBytes := call(http.MethodPost, "/api/admin/reconciliation/miorouter-bill", payload)
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, "Bearer "+accountKey, gotAuth.Load())

	var resp struct {
		Success bool                     `json:"success"`
		Message string                   `json:"message"`
		Data    model.UpstreamBillReport `json:"data"`
	}
	require.NoError(t, common.Unmarshal(respBytes, &resp))
	require.True(t, resp.Success, resp.Message)
	assert.Equal(t, "miorouter", resp.Data.BillSource)
	assert.Equal(t, "channel_key", resp.Data.BillScope)
	assert.Equal(t, []string{"dev"}, resp.Data.BillSplitItems)
	assert.Equal(t, int64(4), resp.Data.Bill.Requests, "deduplicates req_vid_1, filters out Production key, and skips zero-cost REJECTED")
	assert.Equal(t, int64(6), resp.Data.Ours.Requests)
	assert.InDelta(t, 2.99, resp.Data.Bill.Cost, 1e-9)

	byModel := map[string]model.UpstreamBillRow{}
	for _, row := range resp.Data.Rows {
		byModel[row.Model] = row
	}
	// wan3.0-video -> berry1.0 folded with mtree/Berry1.0
	require.Contains(t, byModel, "Berry1.0")
	assert.Equal(t, int64(1), byModel["Berry1.0"].Ours.Requests)
	assert.Equal(t, int64(1), byModel["Berry1.0"].Bill.Requests)
	assert.Equal(t, int64(5), byModel["Berry1.0"].Bill.UsageAmount)

	// vsr-pro -> FLASHVSR folded with mtree/Flashvsr -> flashvsr
	require.Contains(t, byModel, "flashvsr")
	assert.Equal(t, int64(1), byModel["flashvsr"].Ours.Requests)
	assert.Equal(t, int64(1), byModel["flashvsr"].Bill.Requests)

	// deepseek_v4.1_flash: peak hour (1.50) + off-peak hour (0.75) = 2.25 regardless of current time.
	require.Contains(t, byModel, "deepseek_v4.1_flash")
	require.NotNil(t, byModel["deepseek_v4.1_flash"].Expected)
	assert.InDelta(t, 2.25, byModel["deepseek_v4.1_flash"].Expected.Lowest, 1e-9)
	assert.InDelta(t, 2.25, byModel["deepseek_v4.1_flash"].Expected.Highest, 1e-9)

	// Credential status returns masked hint and never exposes the raw key.
	code, respBytes = call(http.MethodGet, "/api/admin/reconciliation/miorouter-credentials?channel_id="+strconv.Itoa(channel.Id), nil)
	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, string(respBytes), accountKey)
	assert.Contains(t, string(respBytes), `"configured":true`)
	assert.Contains(t, string(respBytes), `"key_hint":"mio_…5678"`)
	assert.Contains(t, string(respBytes), `"api_key_name":"dev"`)

	// Non-matching api_key_name returns the available names seen in the period.
	missPayload, err := common.Marshal(map[string]any{
		"channel_id":   channel.Id,
		"period":       "2026-11",
		"api_key_name": "nonexistent-env", "save_credentials": true, "account_api_key": "wrong",
	})
	require.NoError(t, err)
	code, respBytes = call(http.MethodPost, "/api/admin/reconciliation/miorouter-bill", missPayload)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(respBytes), `"success":false`)
	assert.Contains(t, string(respBytes), "Dev")
	assert.Contains(t, string(respBytes), "Production")

	saved, err := model.MioChannelCredentials(channel.Id)
	require.NoError(t, err)
	assert.Equal(t, model.MioCredentials{Key: accountKey, Name: "dev"}, saved)
	common.OptionMap["MioRouterAccountAPIKeyChannelSecretMap"] = accountKey
	common.OptionMap[customBytePlusChannelCredsOption] = "hidden-bp"
	for _, pat := range []bool{true, false} {
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Set("use_access_token", pat)
		GetOptions(c)
		require.Contains(t, recorder.Body.String(), "ResendKeyConfigured")
		assert.NotContains(t, recorder.Body.String(), accountKey)
		assert.NotContains(t, recorder.Body.String(), "hidden-bp")
	}
	// Clear saved credential.
	code, respBytes = call(http.MethodDelete, "/api/admin/reconciliation/miorouter-credentials?channel_id="+strconv.Itoa(channel.Id), nil)
	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, string(respBytes), `"configured":false`)
}

func TestMioRouterIncompleteHistory(t *testing.T) {
	for _, body := range []string{`{"data":[`, `{"error":{"message":"failed"}}`, `{"data":[],"page":1,"page_size":100,"total":2}`, `{"data":[],"page":1,"page_size":100}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(body)) }))
		old := mioRouterAccountBaseURL
		mioRouterAccountBaseURL = srv.URL
		_, err := fetchMioRouterHistoryPage(t.Context(), srv.Client(), "fake", time.Time{}, time.Now(), 1)
		mioRouterAccountBaseURL = old
		srv.Close()
		require.Error(t, err)
	}
}
func TestSourceRateConfirmation(t *testing.T) {
	current := map[string][]string{"vendor/chat": {"official", "other"}}
	names := []string{"~source/official/vendor/chat"}
	assert.False(t, sourcesConfirmed(names, current, nil))
	assert.True(t, sourcesConfirmed(names, current, current))
}
