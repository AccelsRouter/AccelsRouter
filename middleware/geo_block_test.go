package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeoBlock(t *testing.T) {
	gin.SetMode(gin.TestMode)

	orig := *system_setting.GetGeoBlockSettings()
	t.Cleanup(func() {
		*system_setting.GetGeoBlockSettings() = orig
	})

	baseFamilies := []system_setting.GeoBlockFamily{
		{
			Key:              "openai",
			Label:            "OpenAI",
			Prefixes:         []string{"gpt-"},
			BlockedCountries: []string{"CN", "HK"},
		},
		{
			Key:              "claude",
			Label:            "Anthropic Claude",
			Prefixes:         []string{"claude-"},
			BlockedCountries: []string{"ru"},
		},
	}

	tests := []struct {
		name             string
		enabled          bool
		blockAllModels   bool
		blockedCountries []string
		families         []system_setting.GeoBlockFamily
		model            string
		headerName       string
		headerValue      string
		wantStatus       int
		wantCode         string
	}{
		{
			name:        "disabled passes through",
			enabled:     false,
			families:    baseFamilies,
			model:       "gpt-4o",
			headerName:  headerCloudFrontCountry,
			headerValue: "CN",
			wantStatus:  http.StatusOK,
		},
		{
			name:        "per-family blocks matching model and country",
			enabled:     true,
			families:    baseFamilies,
			model:       "gpt-4o",
			headerName:  headerCloudFrontCountry,
			headerValue: "CN",
			wantStatus:  http.StatusForbidden,
			wantCode:    "region_not_supported",
		},
		{
			name:        "per-family allows country not in matched family",
			enabled:     true,
			families:    baseFamilies,
			model:       "gpt-4o",
			headerName:  headerCloudFrontCountry,
			headerValue: "RU",
			wantStatus:  http.StatusOK,
		},
		{
			name:        "per-family allows unmanaged model",
			enabled:     true,
			families:    baseFamilies,
			model:       "deepseek-chat",
			headerName:  headerCloudFrontCountry,
			headerValue: "CN",
			wantStatus:  http.StatusOK,
		},
		{
			name:             "block all models blocks unmanaged model from global country",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"sg", "JP"},
			families:         baseFamilies,
			model:            "deepseek-chat",
			headerName:       headerCloudFrontCountry,
			headerValue:      "SG",
			wantStatus:       http.StatusForbidden,
			wantCode:         "region_not_supported",
		},
		{
			name:             "block all models ignores family country list",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"SG"},
			families:         baseFamilies,
			model:            "gpt-4o",
			headerName:       headerCloudFrontCountry,
			headerValue:      "CN",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "block all models blocks request without model header/context",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"HK"},
			families:         baseFamilies,
			model:            "",
			headerName:       headerCloudflareCountry,
			headerValue:      "hk-01",
			wantStatus:       http.StatusForbidden,
			wantCode:         "region_not_supported",
		},
		{
			name:             "block all models allows country outside global list",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"CN", "HK"},
			families:         baseFamilies,
			model:            "deepseek-chat",
			headerName:       headerCloudFrontCountry,
			headerValue:      "US",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "block all models fails open when country header missing",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"CN", "HK"},
			families:         baseFamilies,
			model:            "gpt-4o",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "block all models fails open for unknown ZZ country",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: []string{"CN", "HK"},
			families:         baseFamilies,
			model:            "gpt-4o",
			headerName:       headerCloudFrontCountry,
			headerValue:      "ZZ",
			wantStatus:       http.StatusOK,
		},
		{
			name:             "block all models allows when global country list is empty",
			enabled:          true,
			blockAllModels:   true,
			blockedCountries: nil,
			families:         baseFamilies,
			model:            "gpt-4o",
			headerName:       headerCloudFrontCountry,
			headerValue:      "CN",
			wantStatus:       http.StatusOK,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			settings := system_setting.GetGeoBlockSettings()
			settings.Enabled = tc.enabled
			settings.BlockAllModels = tc.blockAllModels
			settings.BlockedCountries = tc.blockedCountries
			settings.Families = tc.families

			r := gin.New()
			r.Use(func(c *gin.Context) {
				if tc.model != "" {
					common.SetContextKey(c, constant.ContextKeyOriginalModel, tc.model)
				}
				c.Next()
			})
			r.Use(GeoBlock())
			r.POST("/v1/chat/completions", func(c *gin.Context) {
				c.Status(http.StatusOK)
			})

			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			if tc.headerName != "" {
				req.Header.Set(tc.headerName, tc.headerValue)
			}
			rec := httptest.NewRecorder()
			r.ServeHTTP(rec, req)

			assert.Equal(t, tc.wantStatus, rec.Code)
			if tc.wantCode != "" {
				var body struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &body))
				assert.Equal(t, tc.wantCode, body.Error.Code)
			}
		})
	}
}
