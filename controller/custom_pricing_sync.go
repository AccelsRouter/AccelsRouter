package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// fetchCustomPricingSync serves the price-sync sources that have their own
// vendor API instead of a new-api style /api/pricing: the stored vendor list
// prices, BytePlus ModelArk and the international Alibaba Model Studio.
// handled is false for every other channel, which then follows the stock sync
// path.
func fetchCustomPricingSync(ctx context.Context, client *http.Client, upstream dto.UpstreamDTO) (data map[string]any, handled bool, err error) {
	if upstream.ID == 0 {
		return nil, false, nil
	}
	switch {
	case upstream.ID == customVendorPresetID:
		data, err := customVendorPricingSyncData()
		return data, true, err
	case isCustomBytePlusBaseURL(upstream.BaseURL):
		common.OptionMapRWMutex.RLock()
		accessKey := strings.TrimSpace(common.OptionMap[customBytePlusAccessKeyOption])
		secretKey := strings.TrimSpace(common.OptionMap[customBytePlusSecretKeyOption])
		common.OptionMapRWMutex.RUnlock()
		if accessKey == "" || secretKey == "" {
			return nil, true, errors.New("BytePlus pricing sync needs the access key ID and secret key set under Settings > Models > BytePlus pricing")
		}
		prices, err := fetchCustomBytePlusModelPrices(ctx, client, "https://"+customBytePlusPricingHost, accessKey, secretKey)
		if err != nil {
			return nil, true, err
		}
		page, err := fetchCustomVendorBody(ctx, client, customBytePlusPricingPageURL)
		if err != nil {
			return nil, true, fmt.Errorf("fetch BytePlus pricing page: %w", err)
		}
		listPrices, err := parseCustomBytePlusVendorPricing(page)
		if err != nil {
			return nil, true, fmt.Errorf("parse BytePlus pricing page: %w", err)
		}
		return customPricingSyncResult(convertCustomBytePlusPricesToBillingExpr(prices, listPrices))
	case isCustomAlibabaIntlBaseURL(upstream.BaseURL):
		channel, err := model.GetChannelById(upstream.ID, true)
		if err != nil || model.IsByokChannel(upstream.ID) {
			return nil, true, errors.New("failed to get channel key")
		}
		key, _, apiErr := channel.GetNextEnabledKey()
		if apiErr != nil || strings.TrimSpace(key) == "" {
			return nil, true, errors.New("no enabled API key configured for this channel")
		}
		models, err := fetchCustomAlibabaModels(ctx, client, upstream.BaseURL, strings.TrimSpace(key))
		if err != nil {
			return nil, true, err
		}
		return customPricingSyncResult(convertCustomAlibabaModelsToBillingExpr(models))
	case isCustomMuleRouterBaseURL(upstream.BaseURL):
		data, err := customMuleRouterPricingSyncData(ctx, client)
		return data, true, err
	case isCustomMioRouterBaseURL(upstream.BaseURL):
		data, err := customMioRouterPricingSyncData()
		return data, true, err
	}
	return nil, false, nil
}

func customPricingSyncResult(converted map[string]any) (map[string]any, bool, error) {
	if converted == nil {
		return nil, true, errors.New("no supported pricing entries found")
	}
	return converted, true, nil
}
