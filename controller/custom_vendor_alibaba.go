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
		tiers, reason := customAlibabaVendorTiers(item.Prices)
		if reason != "" {
			continue
		}
		first := tiers[0]
		input := first.Input
		if first.Usage != nil {
			for _, u := range []string{"seconds", "image_count"} {
				if v, ok := first.Usage[u]; ok {
					input = v
					break
				}
			}
		}
		price := customVendorPrice{
			Provider:  customVendorAlibabaProvider,
			Input:     input,
			Output:    first.Output,
			CacheRead: first.CacheRead,
		}
		if len(tiers) > 1 || first.CacheWrite != nil || first.AudioInput != nil || first.AudioOutput != nil || first.ImageInput != nil || first.ImageOutput != nil || first.Usage != nil {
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
				_, reason := customAlibabaVendorTiers(item.Prices)
				if reason != "" {
					unreadable = append(unreadable, fmt.Sprintf("%s (%s)", name, reason))
				} else {
					unreadable = append(unreadable, name)
				}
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

func customAlibabaVendorTiers(tiers []customAlibabaPriceTier) ([]customVendorTier, string) {
	if len(tiers) == 0 {
		return nil, "no prices"
	}
	type boundedTier struct {
		limit float64
		tier  customVendorTier
	}
	bounded := make([]boundedTier, 0, len(tiers))
	for _, tier := range tiers {
		var input, output, cacheImplicit, cacheRead, cacheWrite, audioInput, audioOutput, imageInput, imageOutput, charInput, perSecond, perImage *float64
		assign := func(dst **float64, value float64) bool {
			if *dst != nil {
				return false
			}
			*dst = &value
			return true
		}
		for _, price := range tier.Prices {
			if band := strings.ToLower(strings.TrimSpace(price.TimeBand)); band != "" && band != "standard" {
				return nil, fmt.Sprintf("time-band %s", band)
			}
			text, valid := customAlibabaPriceString(price.Price)
			if !valid {
				return nil, fmt.Sprintf("unreadable price of %s", price.Type)
			}
			value, err := strconv.ParseFloat(text, 64)
			if err != nil {
				return nil, fmt.Sprintf("unreadable price of %s", price.Type)
			}
			unit := strings.ToLower(strings.TrimSpace(price.PriceUnit))
			if charScale, ok := customAlibabaCharScale(unit); ok && (price.Type == "tts_character" || price.Type == "character" || price.Type == "input_character" || price.Type == "output_character" || price.Type == "input_text_character") {
				if !assign(&charInput, value*charScale) {
					return nil, fmt.Sprintf("duplicate %s", price.Type)
				}
				continue
			}
			if unit == customAlibabaPerImageUnit && price.Type == "image_number" {
				if !assign(&perImage, value) {
					return nil, fmt.Sprintf("duplicate %s", price.Type)
				}
				continue
			}
			if unit == customAlibabaPerSecondUnit && (price.Type == "video_ratio" || price.Type == "audio_second" || price.Type == "audio_seconds" || price.Type == "asr_second" || price.Type == "second" || price.Type == "seconds" || price.Type == "input_audio_second" || price.Type == "duration_second" || price.Type == "audio_duration") {
				if !assign(&perSecond, value) {
					return nil, fmt.Sprintf("duplicate %s", price.Type)
				}
				continue
			}
			scale, ok := customAlibabaTokenScale(unit)
			if !ok {
				return nil, fmt.Sprintf("unsupported item %s (%s)", price.Type, price.PriceUnit)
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
				return nil, fmt.Sprintf("unsupported item %s (%s)", price.Type, price.PriceUnit)
			}
			if !assigned {
				return nil, fmt.Sprintf("duplicate %s", price.Type)
			}
		}
		if perSecond != nil || perImage != nil {
			if len(tiers) != 1 || (perSecond != nil && perImage != nil) || charInput != nil ||
				input != nil || output != nil || cacheImplicit != nil || cacheRead != nil || cacheWrite != nil ||
				audioInput != nil || audioOutput != nil || imageInput != nil || imageOutput != nil {
				return nil, "mixed usage and token prices"
			}
			usage := map[string]float64{}
			if perSecond != nil {
				if *perSecond <= 0 {
					return nil, "zero price"
				}
				usage["seconds"] = *perSecond
			} else {
				if *perImage <= 0 {
					return nil, "zero price"
				}
				usage["image_count"] = *perImage
			}
			return []customVendorTier{{Usage: usage}}, ""
		}
		if charInput != nil {
			if input != nil || output != nil || cacheImplicit != nil || cacheRead != nil || cacheWrite != nil ||
				audioInput != nil || audioOutput != nil || imageInput != nil || imageOutput != nil {
				return nil, "mixed character and token prices"
			}
			if *charInput <= 0 {
				return nil, "zero price"
			}
			limit, _, ok := customAlibabaRangeLimit(tier.RangeName, len(tiers) == 1)
			if !ok {
				return nil, fmt.Sprintf("unreadable range %q", tier.RangeName)
			}
			zero := 0.0
			bounded = append(bounded, boundedTier{limit, customVendorTier{Input: *charInput, Output: &zero}})
			continue
		}
		cache := cacheImplicit
		if cache == nil {
			cache = cacheRead
		}
		hasAltInput := (audioInput != nil && *audioInput > 0) || (imageInput != nil && *imageInput > 0)
		hasAltOutput := (audioOutput != nil && *audioOutput > 0) || (imageOutput != nil && *imageOutput > 0)
		if (input == nil && !hasAltInput) || (output == nil && !hasAltOutput) {
			return nil, "missing input or output price"
		}
		inVal := 0.0
		if input != nil {
			inVal = *input
		}
		if inVal <= 0 && !hasAltInput {
			return nil, "zero price"
		}
		outVal := 0.0
		if output != nil {
			outVal = *output
		}
		limit, _, ok := customAlibabaRangeLimit(tier.RangeName, len(tiers) == 1)
		if !ok {
			return nil, fmt.Sprintf("unreadable range %q", tier.RangeName)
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
	return result, ""
}
