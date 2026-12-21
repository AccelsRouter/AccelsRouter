package model

import (
	"maps"
	"slices"
	"strings"
)

func (idx *channelSupplierTermsIndex) modelSources(channel int, name string) []string {
	var sources []string
	for _, row := range idx.modelRows(channel, name) {
		if !slices.Contains(sources, row.Source) {
			sources = append(sources, row.Source)
		}
	}
	if len(sources) > 0 {
		return sources
	}
	return []string{""}
}

// Include customer groups in the impact preview, including inherited customers.
func DistributorGroups(id int) ([]string, error) {
	var ids []int
	if err := DB.Model(&Organization{}).Where("parent_reseller_id = ?", id).Pluck("id", &ids).Error; err != nil {
		return nil, err
	}
	links := DB.Model(&ResellerCustomerLink{}).Select("customer_org_id").Where("reseller_org_id IN ?", append(ids, id))
	var groups []string
	if err := DB.Model(&Organization{}).Where("id IN (?) AND price_group <> ?", links, "").Distinct().Pluck("price_group", &groups).Error; err != nil {
		return nil, err
	}
	return slices.Compact(slices.Sorted(slices.Values(append(groups, "default")))), nil
}

// DistributorChannels combines private routes with eligible fallback groups.
// The channel IDs are internal and must never be returned to distributors.
func DistributorChannels(cfg *ResellerRouting, groups []string) (map[string][]int, error) {
	channels := map[string][]int{}
	if cfg != nil && len(cfg.ChannelIdList) > 0 {
		var rows []Channel
		if err := DB.Select("id", "status", "models").Where("id IN ?", cfg.ChannelIdList).Find(&rows).Error; err != nil {
			return nil, err
		}
		channels = resellerServedModels(rows, cfg.RuleList)
	}
	if cfg == nil || len(cfg.ChannelIdList) == 0 || cfg.Fallback {
		var rows []Ability
		if err := DB.Select("model", "channel_id").Where(map[string]any{"group": groups, "enabled": true}).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			channels[row.Model] = append(channels[row.Model], row.ChannelId)
		}
	}
	return channels, nil
}

type DistributorCostRange struct {
	Min     *float64 `json:"min"`
	Max     *float64 `json:"max"`
	Missing bool     `json:"missing"`
}

// Only disclose the nature of visible models. One rate applies to all sources.
func DistributorModelSources(channels map[string][]int, visible []string) (map[string][]string, error) {
	sources, _, err := DistributorPricing(channels, visible)
	return sources, err
}

// DistributorPricing also includes private commercial terms for the admin preview only.
func DistributorPricing(channels map[string][]int, visible []string) (map[string][]string, map[string]DistributorCostRange, error) {
	ids := map[int]bool{}
	for _, name := range visible {
		for _, id := range channels[name] {
			ids[id] = true
		}
	}
	idx, err := loadChannelSupplierTerms(slices.Collect(maps.Keys(ids)))
	if err != nil {
		return nil, nil, err
	}
	costs := map[string]DistributorCostRange{}
	result := map[string][]string{}
	for _, name := range visible {
		key := strings.ToLower(name)
		for _, id := range channels[name] {
			rows := idx.modelRows(id, name)
			cost := costs[key]
			if len(rows) == 0 {
				cost.Missing = true
			}
			for _, row := range rows {
				pct := row.DiscountPct
				if pct == nil {
					cost.Missing = true
					continue
				}
				if cost.Min == nil || *pct < *cost.Min {
					cost.Min = pct
				}
				if cost.Max == nil || *pct > *cost.Max {
					cost.Max = pct
				}
			}
			costs[key] = cost
			for _, source := range idx.modelSources(id, name) {
				if !slices.Contains(result[key], source) {
					result[key] = append(result[key], source)
				}
			}
		}
		slices.Sort(result[key])
	}
	return result, costs, nil
}

// Model-specific terms share the existing exact-rate map and quote workflow.
// The reserved prefix keeps these keys out of model and series matching.
const sourceRatePrefix = "~source/"

func SourceRateName(name, source string) string {
	if source == "" {
		return name
	}
	return sourceRatePrefix + source + "/" + strings.ToLower(name)
}

func SplitSourceRate(key string) (name, source string, valid bool) {
	raw, ok := strings.CutPrefix(key, sourceRatePrefix)
	if !ok {
		return key, "", true
	}
	source, name, ok = strings.Cut(raw, "/")
	return name, source, ok && name != "" && slices.Contains(supplierModelSources, source)
}

func SourceWholesaleRatio(name, source string, rates map[string]float64) float64 {
	if source != "" {
		if r := rates["="+SourceRateName(name, source)]; r > 0 {
			return r
		}
	}
	return WholesaleRatioFor(name, rates)
}

func MinimumSourceRate(name string, rates map[string]float64) (float64, bool) {
	floor := WholesaleRatioFor(name, rates)
	configured := false
	for _, source := range supplierModelSources {
		if r := rates["="+SourceRateName(name, source)]; r > 0 {
			floor = min(floor, r)
			configured = true
		}
	}
	return floor, configured
}

// Resolve only enabled supplier terms for the channel that will actually serve the call.
func ChannelModelSources(channel int, name string) ([]string, error) {
	idx, err := loadChannelSupplierTerms([]int{channel})
	if err != nil {
		return nil, err
	}
	return idx.modelSources(channel, name), nil
}
