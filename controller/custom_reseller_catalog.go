package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// AdminGetResellerModelUpstreams — GET /api/admin/organizations/:id/model-upstreams
// Returns a model-first catalog of all models served by enabled platform
// channels, enriched with supplier discounts/properties and the reseller's
// current configuration. Admin-only; never exposed to reseller consoles.
func AdminGetResellerModelUpstreams(c *gin.Context) {
	org := resellerOrgFromPath(c)
	if org == nil {
		return
	}
	catalog, err := model.BuildResellerModelCatalog(org)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if org.ParentResellerId > 0 {
		parent, err := model.GetOrganizationById(org.ParentResellerId)
		if err != nil || parent == nil || parent.Type != model.OrgTypeReseller || parent.ParentResellerId != 0 {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		draft := *org
		draft.AllowedModels = ""
		draft.ModelScope = "inherit"
		inherited := distributorRouteCatalog(parent, "default")
		catalog.InheritedModels, err = model.DistributorSaleCatalog(parent, &draft, distributorRouting(parent), "default")
		if err != nil {
			common.ApiError(c, err)
			return
		}
		catalog.RouteModels, err = model.DistributorSaleCatalog(parent, &draft, distributorRouting(&draft), "default")
		if err != nil {
			common.ApiError(c, err)
			return
		}
		catalog.EffectiveModels = model.OfferableCatalog(catalog.RouteModels, org.AllowedModelSet())
		catalog.ParentName = parent.Name
		catalog.BelowCost = len(inherited) - len(catalog.InheritedModels)
	}
	common.ApiSuccess(c, catalog)
}
