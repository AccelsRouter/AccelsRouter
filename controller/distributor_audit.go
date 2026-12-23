package controller

import (
	"encoding/csv"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

// Export exactly the visible party summaries, never underlying settlements.
func ExportDistributorStatement(c *gin.Context) {
	org, ok := callerReseller(c)
	if !ok {
		return
	}
	c.Header("Cache-Control", "private, no-store")
	usd := func(value int64) string { return fmt.Sprintf("%.6f", float64(value)/common.QuotaPerUnit) }
	var rows [][]string
	if c.Query("from") != "" || c.Query("to") != "" {
		s, err := model.DistributorRangeSummary(org.Id, c.Query("from"), c.Query("to"), common.GetTimestamp())
		if err != nil {
			distributorFailure(c, err)
			return
		}
		rows = [][]string{{"Period (UTC+8)", "Sales USD", "Cost USD", "Gross margin USD", "Commission USD", "Fees USD", "Margin after fees USD"}, {s.Period, usd(s.Sales), usd(s.Cost), usd(s.Sales - s.Cost), usd(s.Commission), usd(s.Fees), usd(s.Sales - s.Cost - s.Fees)}}
	} else {
		period := c.Query("period")
		items, _, err := model.ListSettlementItems(org.Id, period, 0, math.MaxInt, common.GetTimestamp())
		if err != nil {
			common.ApiError(c, err)
			return
		}
		changes, _, err := model.ListSettlementAdjustments(org.Id, 0, math.MaxInt)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		rows = append(rows, []string{"Period", "Party", "Type", "Status", "Commission or adjustment USD", "Held USD", "Payable USD", "Paid USD"})
		for _, s := range items {
			rows = append(rows, []string{csvSafe(s.Period), csvSafe(s.CustomerName), "commission", s.Status, usd(s.CommissionQuota), usd(s.HeldQuota), usd(s.PayableQuota), usd(s.PaidQuota)})
		}
		for _, a := range changes {
			if period != "" && period != a.Period {
				continue
			}
			rows = append(rows, []string{csvSafe(a.Period), csvSafe(a.CustomerName), csvSafe(a.Type), "", usd(a.Quota), "", "", ""})
		}
	}
	c.Header("Content-Disposition", `attachment; filename="statement.csv"`)
	c.Header("Content-Type", "text/csv; charset=utf-8")
	if err := csv.NewWriter(c.Writer).WriteAll(rows); err != nil {
		common.SysError("distributor statement export failed: " + err.Error())
	}
}

type distributionPreview struct {
	SourcePrices  map[string]map[string][2]float64      `json:"source_prices"`
	Costs         map[string]model.DistributorCostRange `json:"costs"`
	Rates         map[string]float64                    `json:"rates"`
	Sources       map[string][]string                   `json:"sources"`
	ConfigVersion int64                                 `json:"config_version"`
	Models        []string                              `json:"models"`
	Allowed       []string                              `json:"allowed"`
	Selected      []string                              `json:"selected"`
	Routed        []string                              `json:"routed"`
	Below         []string                              `json:"below"`
	Added         []string                              `json:"added"`
	Removed       []string                              `json:"removed"`
	Prices        map[string][2]float64                 `json:"prices"`
	Repriced      []string                              `json:"repriced"`
	Customers     int                                   `json:"customers"`
	Children      int                                   `json:"children"`
	Limits        map[string]model.OrgModelLimit        `json:"limits"`
	ParentLimits  map[string]model.OrgModelLimit        `json:"parent_limits"`
}

func AdminDistributionPreview(c *gin.Context) {
	org := resellerOrgFromPath(c)
	if org == nil {
		return
	}
	var req struct {
		Scope    *string                        `json:"model_scope"`
		Models   *[]string                      `json:"allowed_models"`
		Rates    map[string]float64             `json:"wholesale_ratios"`
		Limits   map[string]model.OrgModelLimit `json:"model_limits"`
		Channels []int                          `json:"channel_ids"`
		Rules    []model.ResellerRoutingRule    `json:"rules"`
		Reset    bool                           `json:"reset"`
		Fallback bool                           `json:"fallback"`
	}
	if c.ShouldBindJSON(&req) != nil {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	draft, err := distributionScopeDraft(org, req.Scope, req.Models)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	if req.Rates != nil {
		draft.WholesaleRatios, err = model.MarshalWholesaleRatios(req.Rates)
		if err != nil {
			common.ApiError(c, err)
			return
		}
	}
	var route *model.ResellerRouting
	if req.Reset || req.Channels != nil {
		route = &model.ResellerRouting{ChannelIdList: req.Channels, RuleList: req.Rules, Fallback: req.Fallback}
	}
	preview, err := distributionImpact(org, &draft, route, req.Limits)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if len(preview.Added)+len(preview.Removed)+len(preview.Repriced) > 0 || req.Reset || req.Channels != nil {
		if err := preview.countAffected(org.Id); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	common.ApiSuccess(c, preview)
}

// Rebuild the same view on save. Supplier edits do not bump the organization version.
func distributionImpact(org, draft *model.Organization, proposed *model.ResellerRouting, limits map[string]model.OrgModelLimit) (distributionPreview, error) {
	var parent *model.Organization
	var err error
	if org.ParentResellerId > 0 {
		parent, err = model.GetOrganizationById(org.ParentResellerId)
		if err != nil || parent == nil {
			return distributionPreview{}, model.ErrDistributor
		}
	}
	groups, err := model.DistributorGroups(org.Id)
	if err != nil {
		return distributionPreview{}, err
	}
	old, err := model.DistributorChannels(distributorRouting(org), groups)
	if err != nil {
		return distributionPreview{}, err
	}
	channels := old
	routeChanged := proposed != nil
	if routeChanged {
		if parent != nil && len(proposed.ChannelIdList) == 0 {
			proposed = distributorRouting(parent)
		}
		channels, err = model.DistributorChannels(proposed, groups)
		if err != nil {
			return distributionPreview{}, err
		}
	}
	route := slices.Sorted(maps.Keys(channels))
	current := model.OfferableCatalog(slices.Sorted(maps.Keys(old)), org.AllowedModelSet())
	pricing, err := model.DistributorPricing(channels, route)
	if err != nil {
		return distributionPreview{}, err
	}
	if parent != nil {
		previous := pricing
		if routeChanged {
			previous, err = model.DistributorPricing(old, current)
			if err != nil {
				return distributionPreview{}, err
			}
		}
		current = model.AffordableDistributorModels(parent, org, current, previous.Routes)
	}
	preview := previewDistributorModels(org, draft, parent, route, current, limits, pricing.Routes)
	preview.Sources, preview.Costs = pricing.Sources, pricing.Costs
	previous, next := model.ParseWholesaleRatios(org.WholesaleRatios), model.ParseWholesaleRatios(draft.WholesaleRatios)
	preview.SourcePrices = map[string]map[string][2]float64{}
	for _, name := range route {
		key := strings.ToLower(name)
		prices := map[string][2]float64{}
		for _, source := range preview.Sources[key] {
			if source == "" {
				continue
			}
			old, rate := model.SourceWholesaleRatio(name, source, previous), model.SourceWholesaleRatio(name, source, next)
			prices[source] = [2]float64{old, rate}
			token := "=" + model.SourceRateName(name, source)
			if (old != rate || previous[token] != next[token]) && !slices.Contains(preview.Repriced, name) {
				preview.Repriced = append(preview.Repriced, name)
			}
		}
		if len(prices) > 0 {
			preview.SourcePrices[name] = prices
		}
	}
	for token, value := range next {
		if !strings.HasPrefix(token, "=~source/") || value == previous[token] {
			continue
		}
		name, kind, valid := model.SplitSourceRate(token[1:])
		if !valid || !slices.Contains(preview.Sources[name], kind) {
			return preview, model.ErrDistributor
		}
		if parent != nil && value < model.SourceWholesaleRatio(name, kind, model.ParseWholesaleRatios(parent.WholesaleRatios)) {
			return preview, model.ErrDistributor
		}
	}
	return preview, nil
}

func sourcesConfirmed(names []string, current, confirmed map[string][]string) bool {
	for key, reviewed := range confirmed {
		if !slices.Equal(current[key], reviewed) {
			return false
		}
	}
	for _, name := range names {
		base, source, valid := model.SplitSourceRate(name)
		if !valid {
			return false
		}
		key := strings.ToLower(base)
		if source == "" && len(current[key]) > 1 && len(confirmed[key]) == 0 {
			return false
		}
	}
	return true
}

func previewDistributorModels(org, draft, parent *model.Organization, route, current []string, limits map[string]model.OrgModelLimit, routes model.DistributorChannelSources) distributionPreview {
	p := distributionPreview{Rates: map[string]float64{}, ConfigVersion: org.ConfigVersion, Routed: route, Prices: map[string][2]float64{}}
	names := map[string]bool{}
	for _, list := range [][]string{current, route, draft.AllowedModelList(), org.AllowedModelList()} {
		for _, name := range list {
			if name != "*" {
				names[name] = true
			}
		}
	}
	previous := model.ParseWholesaleRatios(org.WholesaleRatios)
	next := model.ParseWholesaleRatios(draft.WholesaleRatios)
	selected := draft.AllowedModelSet()
	var parentScope map[string]bool
	parentCost := map[string]float64{}
	if parent != nil {
		parentScope = parent.AllowedModelSet()
		parentCost = model.ParseWholesaleRatios(parent.WholesaleRatios)
		for _, name := range distributorRouteCatalog(parent, "default") {
			names[name] = true
		}
	}
	p.Models = slices.Sorted(maps.Keys(names))
	if limits == nil {
		limits = model.ParseOrgModelLimits(org.ModelLimits)
	}
	p.Limits = service.CatalogModelLimits(limits, p.Models)
	if parent != nil {
		p.ParentLimits = service.CatalogModelLimits(model.ParseOrgModelLimits(parent.ModelLimits), p.Models)
	}
	prior, routed := map[string]bool{}, map[string]bool{}
	for _, name := range current {
		prior[name] = true
	}
	for _, name := range route {
		routed[name] = true
	}
	for _, name := range p.Models {
		base := ratio_setting.FormatMatchingModelName(name)
		allowed := parent == nil || model.ModelAllowedBy(parentScope, name, base)
		if allowed {
			p.Allowed = append(p.Allowed, name)
		}
		chosen := model.ModelAllowedBy(selected, name, base)
		if chosen {
			p.Selected = append(p.Selected, name)
		}
		price := model.WholesaleRatioFor(name, next)
		p.Rates[name] = price
		below := parent != nil && price < model.WholesaleRatioFor(name, parentCost)
		if parent != nil && routed[name] {
			_, affordable := routes.RetailFloor(name, next, parentCost)
			below = !affordable
		}
		if below {
			p.Below = append(p.Below, name)
		}
		was := prior[name]
		now := allowed && chosen && !below && routed[name]
		if was && !now {
			p.Removed = append(p.Removed, name)
		}
		if !was && now {
			p.Added = append(p.Added, name)
		}
		if (was || now) && price != model.WholesaleRatioFor(name, previous) {
			p.Prices[name] = [2]float64{model.WholesaleRatioFor(name, previous), price}
			p.Repriced = append(p.Repriced, name)
		}
	}
	return p
}

// Count the whole exposed subtree for routing and terms changes, including
// customers without historical usage. No customer identifiers leave the API.
func (p *distributionPreview) countAffected(id int) error {
	var children []int
	if err := model.DB.Model(&model.Organization{}).Where("parent_reseller_id = ?", id).Pluck("id", &children).Error; err != nil {
		return err
	}
	p.Children = len(children)
	var count int64
	if err := model.DB.Model(&model.ResellerCustomerLink{}).Where("reseller_org_id IN ?", append(children, id)).Count(&count).Error; err != nil {
		return err
	}
	p.Customers = int(count)
	return nil
}

// Both counts and filtered pages use the same live distribution relationships.
func distributorAlerts() (map[string][]int, error) {
	groups := map[string][]int{"below": {}, "empty": {}, "debt": {}, "unavailable": {}}
	var orgs []model.Organization
	if err := model.DB.Where("type = ?", model.OrgTypeReseller).Find(&orgs).Error; err != nil {
		return nil, err
	}
	type customer struct {
		ResellerOrgId   int
		RetailDiscounts string
		AllowedModels   string
		PriceGroup      string
		ModelScope      string
	}
	var customers []customer
	if err := model.DB.Model(&model.ResellerCustomerLink{}).Select("reseller_customer_links.reseller_org_id, organizations.retail_discounts, organizations.allowed_models, organizations.price_group, organizations.model_scope").Joins("JOIN organizations ON organizations.id = reseller_customer_links.customer_org_id").Scan(&customers).Error; err != nil {
		return nil, err
	}
	if len(orgs) == 0 {
		return groups, nil
	}
	parents := make(map[int]*model.Organization, len(orgs))
	for i := range orgs {
		parents[orgs[i].Id] = &orgs[i]
	}
	priceGroups := map[string]bool{"default": true}
	retail := map[int][]customer{}
	for _, row := range customers {
		retail[row.ResellerOrgId] = append(retail[row.ResellerOrgId], row)
		if row.PriceGroup != "" {
			priceGroups[row.PriceGroup] = true
		}
	}
	audit, err := model.LoadDistributorAuditCatalog(slices.Collect(maps.Keys(priceGroups)), setting.ResellerRoutingEnabled)
	if err != nil {
		return nil, err
	}
	for i := range orgs {
		o := &orgs[i]
		if o.SpendingBalance() <= 0 {
			groups["empty"] = append(groups["empty"], o.Id)
		}
		if o.DirectQuota < 0 || o.ParentResellerId == 0 && o.WalletQuota < 0 {
			groups["debt"] = append(groups["debt"], o.Id)
		}

		customers := retail[o.Id]
		byGroup := map[string][]customer{"default": nil}
		for _, row := range customers {
			group := row.PriceGroup
			if group == "" {
				group = "default"
			}
			byGroup[group] = append(byGroup[group], row)
		}
		available, below := false, false
		for group, rows := range byGroup {
			catalog, costs, unavailable, err := customerOfferFloors(o, parents[o.ParentResellerId], audit.Channels(o, group), audit)
			if err != nil {
				return nil, err
			}
			below = below || unavailable
			available = available || len(catalog) > 0
			for _, row := range rows {
				rates := model.ParseRetailDiscounts(row.RetailDiscounts)
				scope := (&model.Organization{AllowedModels: row.AllowedModels, ModelScope: row.ModelScope}).AllowedModelSet()
				for _, name := range catalog {
					if model.ModelAllowedBy(scope, name, "") && model.RetailDiscountFor(name, rates) < model.WholesaleRatioFor(name, costs) {
						below = true
						break
					}
				}
			}
		}
		if !available {
			groups["unavailable"] = append(groups["unavailable"], o.Id)
		}
		if below {
			groups["below"] = append(groups["below"], o.Id)
		}
	}
	return groups, nil
}

func AdminDistributorAlerts(c *gin.Context) {
	groups, err := distributorAlerts()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	counts := map[string]int{}
	for k, ids := range groups {
		counts[k] = len(ids)
	}
	common.ApiSuccess(c, counts)
}
