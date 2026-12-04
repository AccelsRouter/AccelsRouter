package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

const customVendorAlibabaProvider = "Alibaba Model Studio (intl)"

// fetchCustomAlibabaVendorPrices reads Model Studio's price list with the key of an
// enabled international Alibaba channel.
func fetchCustomAlibabaVendorPrices(ctx context.Context, client *http.Client) (map[string]customVendorPrice, string, error) {
	channels, err := model.GetPlatformChannels()
	if err != nil {
		return nil, "", err
	}
	var lastErr error
	for _, channel := range channels {
		if channel == nil || channel.Status != common.ChannelStatusEnabled || !isCustomAlibabaIntlBaseURL(channel.GetBaseURL()) {
			continue
		}
		key, _, apiErr := channel.GetNextEnabledKey()
		if apiErr != nil || strings.TrimSpace(key) == "" {
			continue
		}
		// A channel whose key no longer reads the list does not stop the next.
		models, err := fetchCustomAlibabaModels(ctx, client, channel.GetBaseURL(), strings.TrimSpace(key))
		if err != nil {
			lastErr = err
			continue
		}
		prices := customAlibabaVendorPrices(models)
		return prices, customAlibabaVendorNote(models, prices), nil
	}
	if lastErr != nil {
		return nil, "", lastErr
	}
	return nil, "", errors.New("no enabled international Alibaba channel")
}

// customAlibabaVendorPrices keeps Alibaba's own (qwen) models with every input-length
// tier, the implicit cache hit price and the explicit cache creation price. Models whose tiers cannot be read exactly, including those priced by time
// band, are left out rather than guessed.
func customAlibabaVendorPrices(models []customAlibabaModel) map[string]customVendorPrice {
	prices := make(map[string]customVendorPrice)
	for _, item := range models {
		name := strings.TrimSpace(item.Model)
		if name == "" || !strings.HasPrefix(strings.ToLower(item.Provider), "qwen") {
			continue
		}
		tiers, ok := customAlibabaVendorTiers(item.Prices)
		if !ok {
			continue
		}
		first := tiers[0]
		price := customVendorPrice{
			Provider:  customVendorAlibabaProvider,
			Input:     first.Input,
			Output:    first.Output,
			CacheRead: first.CacheRead,
		}
		if len(tiers) > 1 || first.CacheWrite != nil || first.AudioInput != nil || first.AudioOutput != nil || first.ImageInput != nil || first.ImageOutput != nil {
			price.Tiers = tiers
		}
		prices[name] = price
	}
	return prices
}

// customAlibabaVendorNote says why the price list holds fewer models than Model
// Studio returned: third-party models are priced by their own vendor's page, and
// the rest of the skipped ones have prices that cannot be read exactly.
func customAlibabaVendorNote(models []customAlibabaModel, prices map[string]customVendorPrice) string {
	thirdParty := 0
	var unreadable []string
	for _, item := range models {
		name := strings.TrimSpace(item.Model)
		if name == "" {
			continue
		}
		switch {
		case !strings.HasPrefix(strings.ToLower(item.Provider), "qwen"):
			thirdParty++
		default:
			if _, ok := prices[name]; !ok {
				unreadable = append(unreadable, name)
			}
		}
	}
	sort.Strings(unreadable)
	note := fmt.Sprintf("Model Studio lists %d models; %d are third-party and priced by their own vendor", len(models), thirdParty)
	if len(unreadable) > 0 {
		shown := unreadable
		if len(shown) > 8 {
			shown = shown[:8]
		}
		note += fmt.Sprintf("; %d Qwen models skipped for unreadable prices (e.g. %s)", len(unreadable), strings.Join(shown, ", "))
	}
	return note
}

func customAlibabaVendorTiers(tiers []customAlibabaPriceTier) ([]customVendorTier, bool) {
	if len(tiers) == 0 {
		return nil, false
	}
	type boundedTier struct {
		limit float64
		tier  customVendorTier
	}
	bounded := make([]boundedTier, 0, len(tiers))
	for _, tier := range tiers {
		var input, output, cacheImplicit, cacheRead, cacheWrite, audioInput, audioOutput, imageInput, imageOutput *float64
		assign := func(dst **float64, value float64) bool {
			if *dst != nil {
				return false
			}
			*dst = &value
			return true
		}
		for _, price := range tier.Prices {
			if band := strings.ToLower(strings.TrimSpace(price.TimeBand)); band != "" && band != "standard" {
				return nil, false
			}
			scale, ok := customAlibabaTokenScale(strings.ToLower(strings.TrimSpace(price.PriceUnit)))
			if !ok {
				return nil, false
			}
			text, valid := customAlibabaPriceString(price.Price)
			if !valid {
				return nil, false
			}
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, false
			}
			value *= scale
			var assigned bool
			switch price.Type {
			case "input_token", "input_text_token", "text_input_token":
				assigned = assign(&input, value)
			case "output_token", "output_text_token", "text_output_token":
				assigned = assign(&output, value)
			case "input_token_cache":
				assigned = assign(&cacheImplicit, value)
			case "input_token_cache_read":
				assigned = assign(&cacheRead, value)
			case "input_token_cache_creation_5m":
				assigned = assign(&cacheWrite, value)
			case "input_audio_token", "audio_input_token":
				assigned = assign(&audioInput, value)
			case "output_audio_token", "audio_output_token":
				assigned = assign(&audioOutput, value)
			case "input_image_token", "image_input_token", "input_vision_token", "input_video_token", "video_input_token":
				assigned = assign(&imageInput, value)
			case "output_image_token", "image_output_token":
				assigned = assign(&imageOutput, value)
			case "input_token_batch", "output_token_batch":
				assigned = true
			default:
				return nil, false
			}
			if !assigned {
				return nil, false
			}
		}
		cache := cacheImplicit
		if cache == nil {
			cache = cacheRead
		}
		hasAltInput := (audioInput != nil && *audioInput > 0) || (imageInput != nil && *imageInput > 0)
		hasAltOutput := (audioOutput != nil && *audioOutput > 0) || (imageOutput != nil && *imageOutput > 0)
		if (input == nil && !hasAltInput) || (output == nil && !hasAltOutput) {
			return nil, false
		}
		inVal := 0.0
		if input != nil {
			inVal = *input
		}
		if inVal <= 0 && !hasAltInput {
			return nil, false
		}
		outVal := 0.0
		if output != nil {
			outVal = *output
		}
		limit, _, ok := customAlibabaRangeLimit(tier.RangeName, len(tiers) == 1)
		if !ok {
			return nil, false
		}
		bounded = append(bounded, boundedTier{limit, customVendorTier{
			Input:       inVal,
			Output:      &outVal,
			CacheRead:   cache,
			CacheWrite:  cacheWrite,
			AudioInput:  audioInput,
			AudioOutput: audioOutput,
			ImageInput:  imageInput,
			ImageOutput: imageOutput,
		}})
	}
	sort.Slice(bounded, func(i, j int) bool { return bounded[i].limit < bounded[j].limit })
	result := make([]customVendorTier, len(bounded))
	for i, item := range bounded {
		result[i] = item.tier
		if i < len(bounded)-1 {
			result[i].Upper = item.limit
		}
	}
	return result, true
}
