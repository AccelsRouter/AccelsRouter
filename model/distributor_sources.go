package model

import (
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/setting/ratio_setting"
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
	Min      *float64           `json:"min"`
	Max      *float64           `json:"max"`
	Missing  bool               `json:"missing"`
	BySource map[string]float64 `json:"by_source,omitempty"`
}

// Only disclose the nature of visible models. One rate applies to all sources.
func DistributorModelSources(channels map[string][]int, visible []string) (map[string][]string, error) {
	pricing, err := DistributorPricing(channels, visible)
	return pricing.Sources, err
}

type DistributorPriceCatalog struct {
	Sources map[string][]string
	Costs   map[string]DistributorCostRange
	Routes  DistributorChannelSources
}

// DistributorPricing also includes private commercial terms for the admin preview only.
func DistributorPricing(channels map[string][]int, visible []string) (DistributorPriceCatalog, error) {
	ids := map[int]bool{}
	for _, name := range visible {
		for _, id := range channels[name] {
			ids[id] = true
		}
	}
	idx, err := loadChannelSupplierTerms(slices.Collect(maps.Keys(ids)))
	if err != nil {
		return DistributorPriceCatalog{}, err
	}
	routes := DistributorChannelSources{}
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
				if cost.BySource == nil {
					cost.BySource = make(map[string]float64)
				}
				if old, found := cost.BySource[row.Source]; !found || *pct > old {
					cost.BySource[row.Source] = *pct
				}
				if cost.Min == nil || *pct < *cost.Min {
					cost.Min = pct
				}
				if cost.Max == nil || *pct > *cost.Max {
					cost.Max = pct
				}
			}
			costs[key] = cost
			sources := idx.modelSources(id, name)
			routes[name] = append(routes[name], sources)
			for _, source := range sources {
				if !slices.Contains(result[key], source) {
					result[key] = append(result[key], source)
				}
			}
		}
		slices.Sort(result[key])
	}
	return DistributorPriceCatalog{Sources: result, Costs: costs, Routes: routes}, nil
}

// DistributorAuditCatalog is request-scoped. Route inheritance and group fallback
// use the same selection rules as single-customer pricing, with no SQL in the loop.
type DistributorAuditCatalog struct {
	routes   map[int]*ResellerRouting
	private  map[int]map[string][]int
	fallback map[string]map[string][]int
	terms    *channelSupplierTermsIndex
}

func LoadDistributorAuditCatalog(groups []string, routing bool, routeIDs ...int) (*DistributorAuditCatalog, error) {
	a := &DistributorAuditCatalog{
		routes:   map[int]*ResellerRouting{},
		private:  map[int]map[string][]int{},
		fallback: map[string]map[string][]int{},
	}
	ids := map[int]bool{}
	if routing {
		var configs []ResellerRouting
		query := DB.Model(&ResellerRouting{})
		if len(routeIDs) > 0 {
			query = query.Where("reseller_org_id IN ?", routeIDs)
		}
		if err := query.Find(&configs).Error; err != nil {
			return nil, err
		}
		for i := range configs {
			cfg := &configs[i]
			cfg.parseColumns()
			a.routes[cfg.ResellerOrgId] = cfg
			for _, id := range cfg.ChannelIdList {
				ids[id] = true
			}
		}
		if len(ids) > 0 {
			var rows []Channel
			if err := DB.Select("id", "status", "models").Where("id IN ?", slices.Collect(maps.Keys(ids))).Find(&rows).Error; err != nil {
				return nil, err
			}
			byID := make(map[int]Channel, len(rows))
			for _, row := range rows {
				byID[row.Id] = row
			}
			for id, cfg := range a.routes {
				bound := make([]Channel, 0, len(cfg.ChannelIdList))
				for _, channel := range cfg.ChannelIdList {
					if ch, ok := byID[channel]; ok {
						bound = append(bound, ch)
					}
				}
				a.private[id] = resellerServedModels(bound, cfg.RuleList)
			}
		}
	}
	var abilities []Ability
	if err := DB.Select([]string{"group", "model", "channel_id"}).Where(map[string]any{"group": groups, "enabled": true}).Find(&abilities).Error; err != nil {
		return nil, err
	}
	for _, row := range abilities {
		if a.fallback[row.Group] == nil {
			a.fallback[row.Group] = map[string][]int{}
		}
		models := a.fallback[row.Group]
		models[row.Model] = append(models[row.Model], row.ChannelId)
		ids[row.ChannelId] = true
	}
	terms, err := loadChannelSupplierTerms(slices.Collect(maps.Keys(ids)))
	if err != nil {
		return nil, err
	}
	a.terms = terms
	return a, nil
}

func (a *DistributorAuditCatalog) Channels(org *Organization, group string) map[string][]int {
	id := org.Id
	cfg := a.routes[id]
	if org.ParentResellerId > 0 && (cfg == nil || len(cfg.ChannelIdList) == 0) {
		id = org.ParentResellerId
		cfg = a.routes[id]
	}
	if cfg == nil || len(cfg.ChannelIdList) == 0 {
		return a.fallback[group]
	}
	if !cfg.Fallback {
		return a.private[id]
	}
	channels := maps.Clone(a.private[id])
	for name, ids := range a.fallback[group] {
		channels[name] = append(slices.Clip(channels[name]), ids...)
	}
	return channels
}

func (a *DistributorAuditCatalog) Sources(channels map[string][]int, names []string) DistributorChannelSources {
	routes := DistributorChannelSources{}
	for _, name := range names {
		for _, id := range channels[name] {
			routes[name] = append(routes[name], a.terms.modelSources(id, name))
		}
	}
	return routes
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

// A channel must have one unambiguous pair of settlement rates, even
// when its supplier lists several possible sources for the same model.
func DistributorChannelRates(name string, sources []string, buy, parent map[string]float64) (float64, float64, bool) {
	if len(sources) == 0 {
		return 0, 0, false
	}
	price := SourceWholesaleRatio(name, sources[0], buy)
	cost := 0.0
	if parent != nil {
		cost = SourceWholesaleRatio(name, sources[0], parent)
	}
	for _, source := range sources[1:] {
		if SourceWholesaleRatio(name, source, buy) != price || parent != nil && SourceWholesaleRatio(name, source, parent) != cost {
			return 0, 0, false
		}
	}
	return price, cost, price >= cost
}

// Keep sources grouped per channel: two independently selectable channels
// are different from one channel whose upstream nature is ambiguous.
type DistributorChannelSources map[string][][]string

// RetailFloor is the lowest price that leaves at least one usable channel.
// Higher priced channels are excluded individually by the relay.
func (routes DistributorChannelSources) RetailFloor(name string, buy, parent map[string]float64) (float64, bool) {
	var floor float64
	for _, sources := range routes[name] {
		if price, _, ok := DistributorChannelRates(name, sources, buy, parent); ok && (floor == 0 || price < floor) {
			floor = price
		}
	}
	return floor, floor > 0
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

// PopulateChildCatalogs shares route and supplier reads across siblings.
// Customer price groups remain private to the child that serves them.
func PopulateChildCatalogs(parent *Organization, rows []SubReseller, routing bool) error {
	if len(rows) == 0 {
		return nil
	}
	ids := make([]int, 0, len(rows)+1)
	for _, row := range rows {
		ids = append(ids, row.Id)
	}
	var customers []struct {
		ResellerOrgId int
		PriceGroup    string
	}
	if err := DB.Model(&ResellerCustomerLink{}).Distinct("reseller_customer_links.reseller_org_id, organizations.price_group").
		Joins("JOIN organizations ON organizations.id = reseller_customer_links.customer_org_id").
		Where("reseller_customer_links.reseller_org_id IN ? AND organizations.price_group <> ?", ids, "").Scan(&customers).Error; err != nil {
		return err
	}
	groups := map[int][]string{}
	all := map[string]bool{"default": true}
	for _, c := range customers {
		if c.PriceGroup != "default" {
			groups[c.ResellerOrgId] = append(groups[c.ResellerOrgId], c.PriceGroup)
		}
		all[c.PriceGroup] = true
	}
	index, err := LoadDistributorAuditCatalog(slices.Collect(maps.Keys(all)), routing, append(ids, parent.Id)...)
	if err != nil {
		return err
	}
	allowed := parent.AllowedModelSet()
	for i := range rows {
		row := &rows[i]
		channels := map[string][]int{}
		for _, group := range append(groups[row.Id], "default") {
			for name, ids := range index.Channels(&row.Organization, group) {
				channels[name] = append(channels[name], ids...)
			}
		}
		scope := row.Organization.AllowedModelSet()
		if row.Organization.ModelScope == OrgModelScopeQuoted {
			scope = nil
		}
		row.Catalog = []string{}
		row.Sources = map[string][]string{}
		for _, name := range OfferableCatalog(slices.Sorted(maps.Keys(channels)), scope) {
			if !ModelAllowedBy(allowed, name, ratio_setting.FormatMatchingModelName(name)) {
				continue
			}
			row.Catalog = append(row.Catalog, name)
			key := strings.ToLower(name)
			for _, id := range channels[name] {
				row.Sources[key] = append(row.Sources[key], index.terms.modelSources(id, name)...)
			}
			slices.Sort(row.Sources[key])
			row.Sources[key] = slices.Compact(row.Sources[key])
		}
	}
	return nil
}
