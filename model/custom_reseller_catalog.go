package model

import (
	"cmp"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
)

// ResellerUpstreamOffer describes one enabled upstream channel that serves a
// model, enriched with the bound supplier's commercial discount and model
// properties from the supplier archive.
type ResellerUpstreamOffer struct {
	Terms           []DistributorSourceTerm `json:"terms,omitempty"`
	ChannelId       int                     `json:"channel_id"`
	ChannelName     string                  `json:"channel_name"`
	ChannelType     int                     `json:"channel_type"`
	ChannelStatus   int                     `json:"channel_status"`
	SupplierId      int                     `json:"supplier_id,omitempty"`
	SupplierName    string                  `json:"supplier_name,omitempty"`
	SupplierGrade   string                  `json:"supplier_grade,omitempty"`
	DiscountPct     *float64                `json:"discount_pct,omitempty"`
	Sources         []string                `json:"sources,omitempty"`
	Source          string                  `json:"source,omitempty"`
	Variant         string                  `json:"variant,omitempty"`
	Concurrency     *int                    `json:"concurrency,omitempty"`
	PromptRetention string                  `json:"prompt_retention,omitempty"`
	DataRegion      string                  `json:"data_region,omitempty"`
	Bound           bool                    `json:"bound"`
	Priority        *int64                  `json:"priority,omitempty"`
	Weight          *uint                   `json:"weight,omitempty"`
	Exclusive       bool                    `json:"exclusive,omitempty"`
	ModelMissing    bool                    `json:"model_missing,omitempty"`
}

// ResellerModelCatalogItem aggregates one model's vendor, billing/modality
// properties, current reseller settings, and all candidate upstream channels.
type ResellerModelCatalogItem struct {
	ModelName      string                  `json:"model_name"`
	Vendor         string                  `json:"vendor"`
	QuotaType      int                     `json:"quota_type"`
	BillingMode    string                  `json:"billing_mode,omitempty"`
	IsTaskPlugin   bool                    `json:"is_task_plugin,omitempty"`
	Endpoints      []string                `json:"endpoints,omitempty"`
	Allowed        bool                    `json:"allowed"`
	WholesaleRatio *float64                `json:"wholesale_ratio,omitempty"`
	ModelLimit     *OrgModelLimit          `json:"model_limit,omitempty"`
	MinDiscountPct *float64                `json:"min_discount_pct,omitempty"`
	Upstreams      []ResellerUpstreamOffer `json:"upstreams"`
}

// ResellerModelCatalogResponse is the admin-only payload for model-first
// reseller configuration.
type ResellerModelCatalogResponse struct {
	ParentName      string                     `json:"parent_name,omitempty"`
	EffectiveModels []string                   `json:"effective_models"`
	InheritedModels []string                   `json:"inherited_models"`
	RouteModels     []string                   `json:"route_models"`
	BelowCost       int                        `json:"below_cost"`
	ResellerOrgId   int                        `json:"reseller_org_id"`
	BoundChannels   []int                      `json:"bound_channels"`
	Fallback        bool                       `json:"fallback"`
	AffinityOff     bool                       `json:"affinity_off"`
	Vendors         []string                   `json:"vendors"`
	Models          []ResellerModelCatalogItem `json:"models"`
}

// BuildResellerModelCatalog aggregates every model served by enabled platform
// channels, attaches supplier discounts and properties from SupplierModel /
// Supplier, and merges the reseller's current allowed_models, wholesale_ratios,
// and routing rules.
func BuildResellerModelCatalog(org *Organization) (*ResellerModelCatalogResponse, error) {
	channels, err := ListResellerRoutingChannelSummaries()
	if err != nil {
		return nil, err
	}
	routing, err := GetResellerRouting(org.Id)
	if err != nil {
		return nil, err
	}
	if routing == nil {
		routing = &ResellerRouting{
			ResellerOrgId: org.Id,
			ChannelIdList: []int{},
			RuleList:      []ResellerRoutingRule{},
		}
	}

	// Include bound channels that are currently disabled (still present in DB)
	// so exclusive pins on a disabled channel remain visible and are not
	// silently rebound to another bound channel on save. Deleted channels are
	// still omitted.
	if len(routing.ChannelIdList) > 0 {
		enabledIDs := make(map[int]bool, len(channels))
		for _, ch := range channels {
			enabledIDs[ch.Id] = true
		}
		missingBoundIDs := make([]int, 0)
		for _, id := range routing.ChannelIdList {
			if !enabledIDs[id] {
				missingBoundIDs = append(missingBoundIDs, id)
			}
		}
		if len(missingBoundIDs) > 0 {
			var extra []Channel
			if err := DB.Select("id", "name", "type", "status", "models", "priority", "weight").
				Where("id IN ?", missingBoundIDs).
				Order("id asc").Find(&extra).Error; err != nil {
				return nil, err
			}
			for _, ch := range extra {
				channels = append(channels, ResellerRoutingChannelSummary{
					Id: ch.Id, Name: ch.Name, Type: ch.Type, Status: ch.Status, Models: splitModelList(ch.Models),
					Priority: ch.GetPriority(), Weight: uint(ch.GetWeight()),
				})
			}
		}
	}

	boundSet := make(map[int]bool, len(routing.ChannelIdList))
	for _, id := range routing.ChannelIdList {
		boundSet[id] = true
	}

	type ruleKey struct {
		model     string
		channelID int
	}
	ruleMap := make(map[ruleKey]ResellerRoutingRule, len(routing.RuleList))
	for _, r := range routing.RuleList {
		ruleMap[ruleKey{model: strings.ToLower(strings.TrimSpace(r.Model)), channelID: r.ChannelId}] = r
	}

	allowedSet := make(map[string]bool)
	for _, m := range parseAllowedModelsList(org.AllowedModels) {
		allowedSet[m] = true
	}
	wholesaleMap := parseWholesaleRatiosMap(org.WholesaleRatios)
	modelLimitsMap := ParseOrgModelLimits(org.ModelLimits)

	channelIDs := make([]int, 0, len(channels))
	for _, ch := range channels {
		channelIDs = append(channelIDs, ch.Id)
	}
	supplierTerms, err := loadChannelSupplierTerms(channelIDs)
	if err != nil {
		return nil, err
	}

	pricingByName, vendorByID := buildPricingLookup()
	sortedPatterns := sortedDefaultVendorPatterns()

	byModel := make(map[string]*ResellerModelCatalogItem)
	for _, ch := range channels {
		term := supplierTerms.byChannel[ch.Id]
		for _, modelName := range ch.Models {
			item, exists := byModel[modelName]
			if !exists {
				item = newCatalogItem(modelName, allowedSet, wholesaleMap, pricingByName, vendorByID, sortedPatterns)
				byModel[modelName] = item
			}

			offer := ResellerUpstreamOffer{
				ChannelId:     ch.Id,
				ChannelName:   ch.Name,
				ChannelType:   ch.Type,
				ChannelStatus: ch.Status,
				Bound:         boundSet[ch.Id],
			}
			if term != nil {
				offer.SupplierId = term.supplier.Id
				offer.SupplierName = term.supplierName
				offer.SupplierGrade = term.supplier.Grade
				offer.PromptRetention = term.supplier.PromptRetention
				offer.DataRegion = term.supplier.DataRegion
				if rows := supplierTerms.modelRows(ch.Id, modelName); len(rows) > 0 {
					sm := rows[0]
					for _, row := range rows {
						// The channel-level comparison must use one real row. A missing
						// discount disqualifies the offer from cheapest-channel selection.
						if sm.DiscountPct != nil && (row.DiscountPct == nil || *row.DiscountPct > *sm.DiscountPct) {
							sm = row
						}
						offer.Terms = append(offer.Terms, DistributorSourceTerm{Source: row.Source, DiscountPct: row.DiscountPct})
					}
					offer.DiscountPct = sm.DiscountPct
					offer.Source = sm.Source
					offer.Sources = supplierTerms.modelSources(ch.Id, modelName)
					offer.Variant = sm.Variant
					offer.Concurrency = sm.Concurrency
				}
			}
			if r, ok := ruleMap[ruleKey{model: strings.ToLower(strings.TrimSpace(modelName)), channelID: ch.Id}]; ok {
				p := r.Priority
				w := r.Weight
				offer.Priority = &p
				offer.Weight = &w
				offer.Exclusive = r.Exclusive
			}
			item.Upstreams = append(item.Upstreams, offer)
		}
	}

	// Ensure models already in allowed_models or wholesale_ratios still appear
	// even if no enabled channel currently lists them.
	for modelName := range allowedSet {
		if _, exists := byModel[modelName]; !exists {
			byModel[modelName] = newCatalogItem(modelName, allowedSet, wholesaleMap, pricingByName, vendorByID, sortedPatterns)
		}
	}
	listed := make(map[string]bool, len(byModel))
	for name := range byModel {
		listed[strings.ToLower(name)] = true
	}
	for key := range wholesaleMap {
		name := strings.TrimPrefix(key, "=")
		name, _, valid := SplitSourceRate(name)
		if !valid || name == "" || name == "*" || listed[strings.ToLower(name)] {
			continue
		}
		byModel[name] = newCatalogItem(name, allowedSet, wholesaleMap, pricingByName, vendorByID, sortedPatterns)
		listed[strings.ToLower(name)] = true
	}

	// Preserve saved exclusive rules even when the pinned channel no longer
	// lists the model in its own models column (e.g. model removed from the
	// channel while the channel itself still exists). Runtime still enforces
	// the exclusive pin, so the catalog must surface it instead of letting the
	// editor fall back to another bound channel.
	if len(routing.RuleList) > 0 {
		channelByID := make(map[int]ResellerRoutingChannelSummary, len(channels))
		for _, ch := range channels {
			channelByID[ch.Id] = ch
		}
		byLowerModel := make(map[string][]*ResellerModelCatalogItem, len(byModel))
		for modelName, item := range byModel {
			lower := strings.ToLower(strings.TrimSpace(modelName))
			byLowerModel[lower] = append(byLowerModel[lower], item)
		}
		for _, r := range routing.RuleList {
			if !r.Exclusive || !boundSet[r.ChannelId] {
				continue
			}
			ch, ok := channelByID[r.ChannelId]
			if !ok {
				continue
			}
			lower := strings.ToLower(strings.TrimSpace(r.Model))
			if lower == "" {
				continue
			}
			targets := byLowerModel[lower]
			if len(targets) == 0 {
				item := newCatalogItem(r.Model, allowedSet, wholesaleMap, pricingByName, vendorByID, sortedPatterns)
				byModel[r.Model] = item
				targets = []*ResellerModelCatalogItem{item}
				byLowerModel[lower] = targets
			}
			for _, item := range targets {
				if slices.ContainsFunc(item.Upstreams, func(o ResellerUpstreamOffer) bool {
					return o.ChannelId == ch.Id
				}) {
					continue
				}
				p := r.Priority
				w := r.Weight
				offer := ResellerUpstreamOffer{
					ChannelId:     ch.Id,
					ChannelName:   ch.Name,
					ChannelType:   ch.Type,
					ChannelStatus: ch.Status,
					Bound:         true,
					Priority:      &p,
					Weight:        &w,
					Exclusive:     true,
					ModelMissing:  true,
				}
				if term := supplierTerms.byChannel[ch.Id]; term != nil {
					offer.SupplierId = term.supplier.Id
					offer.SupplierName = term.supplierName
					offer.SupplierGrade = term.supplier.Grade
					offer.PromptRetention = term.supplier.PromptRetention
					offer.DataRegion = term.supplier.DataRegion
				}
				item.Upstreams = append(item.Upstreams, offer)
			}
		}
	}

	vendorSet := make(map[string]struct{})
	models := make([]ResellerModelCatalogItem, 0, len(byModel))
	for _, item := range byModel {
		if lim, ok := modelLimitsMap[item.ModelName]; ok && !lim.IsEmpty() {
			l := lim
			item.ModelLimit = &l
		}
		sortUpstreamOffers(item.Upstreams)
		item.MinDiscountPct = minUpstreamDiscount(item.Upstreams)
		if item.Vendor != "" {
			vendorSet[item.Vendor] = struct{}{}
		}
		models = append(models, *item)
	}

	slices.SortFunc(models, func(a, b ResellerModelCatalogItem) int {
		if a.Allowed != b.Allowed {
			if a.Allowed {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.Vendor, b.Vendor); c != 0 {
			return c
		}
		return strings.Compare(a.ModelName, b.ModelName)
	})

	vendors := make([]string, 0, len(vendorSet))
	for v := range vendorSet {
		vendors = append(vendors, v)
	}
	slices.Sort(vendors)

	return &ResellerModelCatalogResponse{
		ResellerOrgId: org.Id,
		BoundChannels: routing.ChannelIdList,
		Fallback:      routing.Fallback,
		AffinityOff:   routing.AffinityOff,
		Vendors:       vendors,
		Models:        models,
	}, nil
}

type channelSupplierTerm struct {
	supplier     Supplier
	supplierName string
}

type channelSupplierTermsIndex struct {
	byChannel map[int]*channelSupplierTerm
	models    map[channelModelKey][]SupplierModel
}
type DistributorSourceTerm struct {
	Source      string   `json:"source"`
	DiscountPct *float64 `json:"discount_pct"`
}

type channelModelKey struct {
	supplierID int
	channelID  int
	modelName  string
}

func (idx *channelSupplierTermsIndex) modelRows(channel int, name string) []SupplierModel {
	term := idx.byChannel[channel]
	if term == nil {
		return nil
	}
	if rows := idx.models[channelModelKey{term.supplier.Id, channel, name}]; len(rows) > 0 {
		return rows
	}
	return idx.models[channelModelKey{term.supplier.Id, 0, name}]
}

func loadChannelSupplierTerms(channelIDs []int) (*channelSupplierTermsIndex, error) {
	idx := &channelSupplierTermsIndex{
		byChannel: make(map[int]*channelSupplierTerm),
		models:    make(map[channelModelKey][]SupplierModel),
	}
	if len(channelIDs) == 0 {
		return idx, nil
	}

	var bindings []SupplierChannel
	if err := DB.Where("channel_id IN ?", channelIDs).Find(&bindings).Error; err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return idx, nil
	}

	supplierIDs := make([]int, 0, len(bindings))
	seenSuppliers := make(map[int]struct{}, len(bindings))
	for _, b := range bindings {
		if _, ok := seenSuppliers[b.SupplierId]; !ok {
			seenSuppliers[b.SupplierId] = struct{}{}
			supplierIDs = append(supplierIDs, b.SupplierId)
		}
	}

	var suppliers []Supplier
	if err := DB.Select("id", "short_name", "legal_name", "grade", "prompt_retention", "data_region").
		Where("id IN ?", supplierIDs).Find(&suppliers).Error; err != nil {
		return nil, err
	}
	supplierByID := make(map[int]Supplier, len(suppliers))
	for _, s := range suppliers {
		supplierByID[s.Id] = s
	}

	for _, b := range bindings {
		s, ok := supplierByID[b.SupplierId]
		if !ok {
			continue
		}
		name := strings.TrimSpace(s.ShortName)
		if name == "" {
			name = strings.TrimSpace(s.LegalName)
		}
		idx.byChannel[b.ChannelId] = &channelSupplierTerm{
			supplier:     s,
			supplierName: name,
		}
	}

	var rows []SupplierModel
	if err := DB.Where("supplier_id IN ? AND model_name <> ? AND enabled = ?", supplierIDs, "", true).Order("sort").Order("id").Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		if !slices.Contains(supplierModelSources, row.Source) {
			row.Source = ""
		}
		key := channelModelKey{row.SupplierId, row.ChannelId, row.ModelName}
		idx.models[key] = append(idx.models[key], row)
	}
	return idx, nil
}

func parseAllowedModelsList(raw string) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var list []string
	if err := common.Unmarshal([]byte(trimmed), &list); err == nil {
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	out := make([]string, 0)
	for part := range strings.SplitSeq(trimmed, ",") {
		if s := strings.TrimSpace(part); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func parseWholesaleRatiosMap(raw string) map[string]float64 {
	out := make(map[string]float64)
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return out
	}
	_ = common.Unmarshal([]byte(trimmed), &out)
	return out
}

func buildPricingLookup() (map[string]Pricing, map[int]string) {
	pricings := GetPricing()
	pricingByName := make(map[string]Pricing, len(pricings))
	for _, p := range pricings {
		pricingByName[p.ModelName] = p
	}
	vendors := GetVendors()
	vendorByID := make(map[int]string, len(vendors))
	for _, v := range vendors {
		vendorByID[v.ID] = v.Name
	}
	return pricingByName, vendorByID
}

func sortedDefaultVendorPatterns() []string {
	patterns := make([]string, 0, len(defaultVendorRules))
	for p := range defaultVendorRules {
		patterns = append(patterns, p)
	}
	slices.SortFunc(patterns, func(a, b string) int {
		if len(a) != len(b) {
			return len(b) - len(a)
		}
		return strings.Compare(a, b)
	})
	return patterns
}

func newCatalogItem(
	modelName string,
	allowedSet map[string]bool,
	wholesaleMap map[string]float64,
	pricingByName map[string]Pricing,
	vendorByID map[int]string,
	sortedPatterns []string,
) *ResellerModelCatalogItem {
	item := &ResellerModelCatalogItem{
		ModelName: modelName,
		Allowed:   allowedSet[modelName],
		Upstreams: make([]ResellerUpstreamOffer, 0),
	}
	if ratio, ok := wholesaleMap["="+strings.ToLower(modelName)]; ok {
		item.WholesaleRatio = &ratio
	} else if ratio, ok := wholesaleMap[strings.ToLower(modelName)]; ok {
		r := ratio
		item.WholesaleRatio = &r
	}
	if p, ok := pricingByName[modelName]; ok {
		item.Vendor = vendorByID[p.VendorID]
		item.QuotaType = p.QuotaType
		item.BillingMode = p.BillingMode
		item.IsTaskPlugin = len(p.BillingPluginVariants) > 0
		if len(p.SupportedEndpointTypes) > 0 {
			eps := make([]string, 0, len(p.SupportedEndpointTypes))
			for _, ep := range p.SupportedEndpointTypes {
				eps = append(eps, string(ep))
			}
			item.Endpoints = eps
		}
	}
	if item.Vendor == "" {
		lower := strings.ToLower(modelName)
		for _, pattern := range sortedPatterns {
			if strings.Contains(lower, pattern) {
				item.Vendor = defaultVendorRules[pattern]
				break
			}
		}
	}
	return item
}

func sortUpstreamOffers(offers []ResellerUpstreamOffer) {
	slices.SortStableFunc(offers, func(a, b ResellerUpstreamOffer) int {
		aUsable := a.ChannelStatus == common.ChannelStatusEnabled && !a.ModelMissing
		bUsable := b.ChannelStatus == common.ChannelStatusEnabled && !b.ModelMissing
		if aUsable != bUsable {
			if aUsable {
				return -1
			}
			return 1
		}
		switch {
		case a.DiscountPct != nil && b.DiscountPct != nil:
			if c := cmp.Compare(*a.DiscountPct, *b.DiscountPct); c != 0 {
				return c
			}
		case a.DiscountPct != nil && b.DiscountPct == nil:
			return -1
		case a.DiscountPct == nil && b.DiscountPct != nil:
			return 1
		}
		if a.Bound != b.Bound {
			if a.Bound {
				return -1
			}
			return 1
		}
		return cmp.Compare(a.ChannelId, b.ChannelId)
	})
}

func minUpstreamDiscount(offers []ResellerUpstreamOffer) *float64 {
	var best *float64
	for _, o := range offers {
		if o.ChannelStatus != common.ChannelStatusEnabled || o.ModelMissing || o.DiscountPct == nil {
			continue
		}
		if best == nil || *o.DiscountPct < *best {
			v := *o.DiscountPct
			best = &v
		}
	}
	return best
}
