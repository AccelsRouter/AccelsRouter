package controller

import (
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const customMioRouterProvider = "MioRouter pricing doc (2026-11-17)"

func isCustomMioRouterHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	return host == "miorouter.com" || strings.HasSuffix(host, ".miorouter.com")
}

func isCustomMioRouterBaseURL(raw string) bool {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return isCustomMioRouterHost(parsed.Hostname())
}

func customMioRouterFloatPtr(v float64) *float64 {
	return &v
}

func customMioRouterVideoPrice(rates []struct {
	res   string
	price float64
}) customVendorPrice {
	tiers := make([]customVendorTier, 0, len(rates))
	for _, rate := range rates {
		tiers = append(tiers, customVendorTier{
			When:  map[string]string{"resolution": rate.res},
			Usage: map[string]float64{"seconds": rate.price},
		})
	}
	return customVendorPrice{
		Provider: customMioRouterProvider,
		Input:    tiers[0].Usage["seconds"],
		Tiers:    tiers,
	}
}

func customMioRouterFlatImagePrice(price float64) customVendorPrice {
	return customVendorPrice{
		Provider: customMioRouterProvider,
		Input:    price,
		Tiers: []customVendorTier{
			{Usage: map[string]float64{"image_count": price}},
		},
	}
}

func customMioRouterEditBandPrice(p1, p2, p3 float64) customVendorPrice {
	return customVendorPrice{
		Provider: customMioRouterProvider,
		Input:    p1,
		Tiers: []customVendorTier{
			{When: map[string]string{"input_images": "1"}, Usage: map[string]float64{"image_count": p1}},
			{When: map[string]string{"input_images": "2"}, Usage: map[string]float64{"image_count": p2}},
			{When: map[string]string{"input_images": "3"}, Usage: map[string]float64{"image_count": p3}},
		},
	}
}

func customMioRouterPromptPrice(price float64) customVendorPrice {
	return customVendorPrice{
		Provider: customMioRouterProvider,
		Input:    price,
		Tiers: []customVendorTier{
			{Usage: map[string]float64{"calls": price}},
		},
	}
}

func fetchCustomMioRouterVendorPrices() map[string]customVendorPrice {
	res := func(res string, price float64) struct {
		res   string
		price float64
	} {
		return struct {
			res   string
			price float64
		}{res: res, price: price}
	}

	return map[string]customVendorPrice{
		// Video models (19)
		"Berry1.0": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.05), res("720p", 0.10), res("1080p", 0.20)}),
		"Berry1.0_SD": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.06), res("1080p", 0.07), res("2k", 0.075), res("4k", 0.10)}),
		"Berry1.0_HD": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("1080p", 0.12), res("2k", 0.13), res("4k", 0.15)}),
		"Berry1.0_FHD": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("2k", 0.23), res("4k", 0.25)}),
		"Berry1.0_Turbo": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.068), res("720p", 0.14), res("1080p", 0.28)}),
		"Berry1.0_SD_Turbo": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.075), res("1080p", 0.085), res("2k", 0.10), res("4k", 0.12)}),
		"Berry1.0_HD_Turbo": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("1080p", 0.14), res("2k", 0.15), res("4k", 0.17)}),
		"Berry1.0_FHD_Turbo": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("2k", 0.28), res("4k", 0.30)}),
		"Berry0.2_i2v_pro": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.02), res("720p", 0.04)}),
		"Berry0.2_i2v_lora": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.02), res("720p", 0.04)}),
		"Berry0.7_i2v_pro": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.13), res("1080p", 0.20)}),
		"Blueberry1.1": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.07), res("720p", 0.14), res("1080p", 0.18)}),
		"W_animate": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.053), res("720p", 0.11)}),
		// Canonical task model name stays lowercase "flashvsr" to match mulerouter;
		// the plugin translates it to wire name "Flashvsr" for miorouter upstream.
		"flashvsr": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.016), res("1080p", 0.024), res("2k", 0.032), res("4k", 0.053)}),
		"Berry0.7_i2v": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.10), res("1080p", 0.15)}),
		"Berry0.7_r2v": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.10), res("1080p", 0.15)}),
		"Berry0.6_i2v_flash": {
			Provider: customMioRouterProvider,
			Input:    0.025,
			Tiers: []customVendorTier{
				{When: map[string]string{"resolution": "720p", "audio": "false"}, Usage: map[string]float64{"seconds": 0.025}},
				{When: map[string]string{"resolution": "720p", "audio": "true"}, Usage: map[string]float64{"seconds": 0.05}},
				{When: map[string]string{"resolution": "1080p", "audio": "false"}, Usage: map[string]float64{"seconds": 0.0375}},
				{When: map[string]string{"resolution": "1080p", "audio": "true"}, Usage: map[string]float64{"seconds": 0.075}},
			},
		},
		"Berry0.7_videoedit": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("720p", 0.10), res("1080p", 0.15)}),
		"Berry0.5_i2v_preview": customMioRouterVideoPrice([]struct {
			res   string
			price float64
		}{res("480p", 0.05), res("720p", 0.10), res("1080p", 0.15)}),

		// Image models (13)
		"Zimage2.0_pro":             customMioRouterFlatImagePrice(0.02),
		"Zimage1.0_pro":             customMioRouterFlatImagePrice(0.013),
		"Quenepa_image_edit_pro":    customMioRouterEditBandPrice(0.04, 0.043, 0.046),
		"Quenepa_image_edit2.1_pro": customMioRouterEditBandPrice(0.05, 0.053, 0.056),
		"Faces_swap":                customMioRouterFlatImagePrice(0.013),
		"Head_swap":                 customMioRouterFlatImagePrice(0.013),
		"Quenepa_image_3.0": {
			Provider: customMioRouterProvider,
			Input:    0.03,
			Tiers: []customVendorTier{
				{Usage: map[string]float64{"image_count": 0.03, "input_images": 0.003}},
			},
		},
		"Quenepa_image_3.0_pro": {
			Provider: customMioRouterProvider,
			Input:    0.04,
			Tiers: []customVendorTier{
				{When: map[string]string{"resolution": "1k"}, Usage: map[string]float64{"image_count": 0.04, "input_images": 0.003}},
				{When: map[string]string{"resolution": "2k"}, Usage: map[string]float64{"image_count": 0.075, "input_images": 0.003}},
			},
		},
		"Quenepa_image_2.0":       customMioRouterFlatImagePrice(0.035),
		"Quenepa_image_2.0_pro":   customMioRouterFlatImagePrice(0.075),
		"Quenepa-Image-2.1-pro":   customMioRouterFlatImagePrice(0.04),
		"Quenepa-Image-2.1-turbo": customMioRouterFlatImagePrice(0.016),
		"Berry0.7_image":          customMioRouterFlatImagePrice(0.03),

		// Text / prompt-optimization models (6)
		"Papaya1.0": {
			Provider: customMioRouterProvider,
			Input:    0.15,
			Output:   customMioRouterFloatPtr(0.45),
		},
		"Quenepa_plus_character": {
			Provider:  customMioRouterProvider,
			Input:     0.115,
			Output:    customMioRouterFloatPtr(0.287),
			CacheRead: customMioRouterFloatPtr(0.023),
		},
		"Quenepa3.8_max": {
			Provider:  customMioRouterProvider,
			Input:     2.0,
			Output:    customMioRouterFloatPtr(6.0),
			CacheRead: customMioRouterFloatPtr(0.25),
			Tiers: []customVendorTier{
				{
					Input:      2.0,
					Output:     customMioRouterFloatPtr(6.0),
					CacheRead:  customMioRouterFloatPtr(0.25),
					CacheWrite: customMioRouterFloatPtr(2.5),
				},
			},
		},
		"deepseek_v4_flash_0731": {
			Provider:  customMioRouterProvider,
			Input:     0.44,
			Output:    customMioRouterFloatPtr(1.32),
			CacheRead: customMioRouterFloatPtr(0.044),
			Tiers: []customVendorTier{
				{
					Band:      "peak",
					Input:     0.44,
					Output:    customMioRouterFloatPtr(1.32),
					CacheRead: customMioRouterFloatPtr(0.044),
				},
				{
					Band:      "off_peak",
					Input:     0.22,
					Output:    customMioRouterFloatPtr(0.66),
					CacheRead: customMioRouterFloatPtr(0.022),
				},
			},
		},
		"Zimage1.0_pro_prompt": customMioRouterPromptPrice(0.001),
		"Berry0.2_pro_prompt":  customMioRouterPromptPrice(0.001),
	}
}

func customMioRouterPricingSyncData() (map[string]any, error) {
	prices := make(map[string]customVendorPrice)
	if model.DB != nil {
		var rows []model.CustomVendorPrice
		if err := model.DB.Where("source = ?", "miorouter").Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			var tiers []customVendorTier
			if row.Tiers != "" {
				if err := common.UnmarshalJsonStr(row.Tiers, &tiers); err != nil {
					continue
				}
			}
			prices[row.ModelName] = customVendorPrice{
				Provider:  row.Provider,
				Input:     row.InputPrice,
				Output:    row.OutputPrice,
				CacheRead: row.CacheReadPrice,
				Tiers:     tiers,
			}
		}
	}
	if len(prices) == 0 {
		prices = fetchCustomMioRouterVendorPrices()
	}
	data := make(map[string]any, len(prices))
	for name, price := range prices {
		expr, ok := customVendorSyncExpr(name, price)
		if !ok {
			continue
		}
		data[name] = map[string]any{
			"billing_mode": "expression",
			"billing_expr": expr,
		}
	}
	return data, nil
}
