package controller

import (
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func distributorFailure(c *gin.Context, err error) {
	if !errors.Is(err, model.ErrDistributor) && !errors.Is(err, model.ErrOrgNameTaken) && !errors.Is(err, gorm.ErrRecordNotFound) {
		common.SysError(fmt.Sprintf("distributor operation failed on %s (%T)", c.FullPath(), err))
	}
	common.ApiErrorT(c, "Distributor operation unavailable")
}

func MyDistributorOffers(c *gin.Context) {
	rows, err := model.DistributorOffers(c.GetInt("id"))
	if err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

func ResolveDistributorOffer(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	var req struct {
		Id     int   `json:"id"`
		Accept *bool `json:"accept"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Id <= 0 || req.Accept == nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	if err := model.ResolveSubResellerOffer(req.Id, c.GetInt("id"), *req.Accept); err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

func MySubResellers(c *gin.Context) {
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	if p.ParentResellerId != 0 {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	start, _, err := model.SettlementPeriodBounds(model.SettlementPeriodOf(common.GetTimestamp()))
	if err != nil {
		distributorFailure(c, err)
		return
	}
	rows, err := model.SubResellersSince(p.Id, start)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	pending, err := model.PendingDistributorOffers(p.Id)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	for i := range rows {
		rows[i].Catalog, rows[i].Sources, err = childQuoteCatalog(p, &rows[i].Organization)
		if err != nil {
			distributorFailure(c, err)
			return
		}
	}
	common.ApiSuccess(c, gin.H{"children": rows, "pending": pending, "manage_children": p.ManageChildren, "wallet_quota": p.WalletQuota, "catalog": resellerOfferableModels(p, "default"), "rates": model.ParseWholesaleRatios(p.WholesaleRatios)})
}

func CancelDistributorOffer(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		ID int `json:"id"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil || req.ID <= 0 {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	if err := model.CancelDistributorOffer(p.Id, c.GetInt("id"), req.ID); err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

func InviteSubReseller(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		User    int    `json:"user_id"`
		Name    string `json:"name"`
		Percent int    `json:"percent"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	if !distributorQuoteAvailable(p, nil, req.Percent) {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if err := model.InviteSubReseller(p.Id, c.GetInt("id"), req.User, req.Name, req.Percent); err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

func GrantSubReseller(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		Child   int    `json:"child_id"`
		Quota   int    `json:"quota"`
		Request string `json:"request_id"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	if err := model.GrantSubReseller(p.Id, req.Child, c.GetInt("id"), req.Quota, req.Request); err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

// Pricing preview uses exactly the inherited routes and cost floor that
// will be checked again by the relay. Only the parent can see its costs.
func distributorQuoteAvailable(parent, child *model.Organization, percent int) bool {
	if parent == nil || parent.ParentResellerId != 0 || parent.Type != model.OrgTypeReseller || parent.Status != model.OrgStatusActive {
		return false
	}
	draft := model.Organization{ParentResellerId: parent.Id, Type: model.OrgTypeReseller}
	if child != nil {
		draft = *child
	}
	rates := model.ParseWholesaleRatios(draft.WholesaleRatios)
	rates["*"] = float64(percent) / 100
	draft.WholesaleRatios, _ = model.MarshalWholesaleRatios(rates)
	catalog := distributorRouteCatalog(parent, "default")
	if draft.Id != 0 {
		catalog = distributorRouteCatalog(&draft, "default")
	}
	return len(model.AffordableDistributorModels(parent, &draft, catalog)) > 0
}

func distributorRouting(org *model.Organization) *model.ResellerRouting {
	if !setting.ResellerRoutingEnabled {
		return nil
	}
	return model.GetResellerRoutingCached(model.DistributorRouteID(org.Id, org.ParentResellerId))
}

func childQuoteCatalog(parent, child *model.Organization) ([]string, map[string][]string, error) {
	groups, err := model.DistributorGroups(child.Id)
	if err != nil {
		return nil, nil, err
	}
	channels, err := model.DistributorChannels(distributorRouting(child), groups)
	if err != nil {
		return nil, nil, err
	}
	allowed := parent.AllowedModelSet()
	result := []string{}
	for _, name := range model.OfferableCatalog(slices.Sorted(maps.Keys(channels)), child.AllowedModelSet()) {
		if model.ModelAllowedBy(allowed, name, ratio_setting.FormatMatchingModelName(name)) {
			result = append(result, name)
		}
	}
	sources, err := model.DistributorModelSources(channels, result)
	return result, sources, err
}

func ManageDistributor(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	org, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		ConfirmedSources map[string][]string `json:"confirmed_sources"`
		Child            int                 `json:"child_id"`
		Action           string              `json:"action"`
		Percent          int                 `json:"percent"`
		Models           map[string]int      `json:"models"`
		Version          *int64              `json:"config_version"`
		Reason           string              `json:"reason"`
		Quota            int                 `json:"quota"`
		Request          string              `json:"request_id"`
	}
	if c.ShouldBindJSON(&req) != nil {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	parent, child := org.Id, req.Child
	if req.Action == model.DistributorActionWalletDirect || req.Action == model.DistributorActionWalletGrant || req.Action == model.DistributorActionAccept || req.Action == model.DistributorActionDecline || req.Action == model.DistributorActionAcceptModels || req.Action == model.DistributorActionDeclineModels {
		parent, child = org.ParentResellerId, org.Id
		if parent <= 0 {
			distributorFailure(c, model.ErrDistributor)
			return
		}
	} else if org.ParentResellerId != 0 || child <= 0 {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if req.Action == "reclaim" {
		if err := model.ChangeChildCredit(parent, child, c.GetInt("id"), req.Quota, req.Request, true, req.Reason); err != nil {
			distributorFailure(c, err)
			return
		}
	} else {
		if req.Version == nil {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		if req.Action == model.DistributorActionPrice || req.Action == model.DistributorActionAccept {
			p, err := model.GetOrganizationById(parent)
			if err != nil {
				distributorFailure(c, err)
				return
			}
			sub, err := model.GetOrganizationById(child)
			if err != nil {
				distributorFailure(c, err)
				return
			}
			if sub == nil || sub.ParentResellerId != parent || !distributorQuoteAvailable(p, sub, req.Percent) {
				distributorFailure(c, model.ErrDistributor)
				return
			}
		}
		quote := model.DistributorQuote{Percent: req.Models}
		if req.Action == model.DistributorActionModels || req.Action == model.DistributorActionAcceptModels {
			p, err := model.GetOrganizationById(parent)
			sub, subErr := model.GetOrganizationById(child)
			if err != nil || subErr != nil || p == nil || sub == nil || sub.ParentResellerId != parent {
				distributorFailure(c, model.ErrDistributor)
				return
			}
			quote.Catalog, quote.Sources, err = childQuoteCatalog(p, sub)
			if err == nil && req.Action == model.DistributorActionModels && !sourcesConfirmed(slices.Collect(maps.Keys(req.Models)), quote.Sources, req.ConfirmedSources) {
				common.ApiErrorT(c, "Settings changed. Reload before saving.")
				return
			}
			if err != nil {
				distributorFailure(c, err)
				return
			}
		}
		if err := model.ChangeDistributorTerms(parent, child, c.GetInt("id"), req.Action, req.Percent, *req.Version, req.Reason, quote); err != nil {
			distributorFailure(c, err)
			return
		}
	}
	common.ApiSuccess(c, true)
}

func MyDistributorTeam(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	org, ok := callerReseller(c)
	if !ok {
		return
	}
	members, err := model.DistributorTeam(org.Id)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, members)
}
