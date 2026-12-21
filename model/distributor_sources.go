package model

import (
	"maps"
	"slices"
	"strings"
)

func (idx *channelSupplierTermsIndex) modelSources(channel int, name string) []string {
	if term := idx.byChannel[channel]; term != nil {
		for _, id := range []int{channel, 0} {
			if sources := idx.sources[channelModelKey{term.supplier.Id, id, name}]; len(sources) > 0 {
				return sources
			}
		}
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

// Only disclose the nature of visible models. One rate applies to all sources.
func DistributorModelSources(channels map[string][]int, visible []string) (map[string][]string, error) {
	ids := map[int]bool{}
	for _, name := range visible {
		for _, id := range channels[name] {
			ids[id] = true
		}
	}
	idx, err := loadChannelSupplierTerms(slices.Collect(maps.Keys(ids)))
	if err != nil {
		return nil, err
	}
	result := map[string][]string{}
	for _, name := range visible {
		key := strings.ToLower(name)
		for _, id := range channels[name] {
			for _, source := range idx.modelSources(id, name) {
				if !slices.Contains(result[key], source) {
					result[key] = append(result[key], source)
				}
			}
		}
		slices.Sort(result[key])
	}
	return result, nil
}
