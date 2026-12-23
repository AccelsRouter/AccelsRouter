package controller

import (
	"errors"
	"fmt"
	"html"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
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
	var application *model.OrgApplication
	if !p.ManageChildren {
		application, err = model.LatestManagementRequest(p.Id)
		if err != nil {
			distributorFailure(c, err)
			return
		}
	}
	common.ApiSuccess(c, gin.H{"management_request": application, "children": rows, "pending": pending, "manage_children": p.ManageChildren, "wallet_quota": p.WalletQuota, "catalog": resellerOfferableModels(p, "default"), "rates": model.ParseWholesaleRatios(p.WholesaleRatios)})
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
		Email   string `json:"email"`
		Name    string `json:"name"`
		Percent int    `json:"percent"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	if req.Percent > 0 && !distributorQuoteAvailable(p, nil, req.Percent) {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if req.Percent < 0 || req.Percent > 200 {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	email := strings.TrimSpace(req.Email)
	if (email == "" && req.User <= 0) || (email != "" && req.User != 0) {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if email != "" {
		base, err := url.Parse(strings.TrimRight(system_setting.ServerAddress, "/"))
		if err != nil || base.Scheme != "https" || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" {
			common.ApiErrorT(c, "Distributor operation unavailable")
			return
		}
		offer, code, err := model.InviteSubResellerByEmail(p.Id, c.GetInt("id"), email, req.Name, req.Percent)
		if err != nil {
			distributorFailure(c, err)
			return
		}
		link := strings.TrimRight(base.String(), "/") + "/distributor-invite?code=" + code
		safeLink := html.EscapeString(link)
		content := fmt.Sprintf("<p>%s 邀请您注册成为其二级分销商（%s）。</p><p>受邀加入后，模型需由一级分销商逐一配置进价并开放。</p><p><a href=\"%s\">查看邀请并注册</a>。链接 7 天内有效，仅限此邮箱使用一次。</p><p>如果无法点击，请复制链接：<br/>%s</p>", html.EscapeString(p.Name), html.EscapeString(offer.Name), safeLink, safeLink)
		if offer.Percent > 0 {
			// Existing API clients may still send a legacy quoted offer.
			content = fmt.Sprintf("<p>%s 邀请您注册成为其二级分销商（%s），进价比例为 %d%%。</p><p><a href=\"%s\">查看邀请并注册</a>。链接 7 天内有效，仅限此邮箱使用一次。</p><p>如果无法点击，请复制链接：<br/>%s</p>", html.EscapeString(p.Name), html.EscapeString(offer.Name), offer.Percent, safeLink, safeLink)
		}
		if err := common.SendEmail("二级分销商邀请", offer.Email, content); err != nil {
			if cleanup := model.DB.Where("id = ? AND parent_id = ? AND code_hash IS NOT NULL", offer.Id, p.Id).Delete(&model.SubResellerOffer{}).Error; cleanup != nil {
				common.SysError("distributor invitation cleanup failed: " + cleanup.Error())
			}
			common.SysError("distributor invitation delivery failed: " + err.Error())
			common.ApiErrorT(c, "Distributor operation unavailable")
			return
		}
		common.ApiSuccess(c, true)
		return
	}
	if err := model.InviteSubReseller(p.Id, c.GetInt("id"), req.User, req.Name, req.Percent); err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}

func PreviewEmailDistributorOffer(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("Referrer-Policy", "no-referrer")
	offer, err := model.EmailDistributorOffer(c.Query("code"))
	if err != nil {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	common.ApiSuccess(c, gin.H{"parent_name": offer.ParentName, "name": offer.Name, "email": offer.Email, "percent": offer.Percent, "expires_at": offer.ExpiresAt})
}

func AcceptEmailDistributorOffer(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if c.ShouldBindJSON(&req) != nil || model.ResolveEmailDistributorOffer(req.Code, c.GetInt("id")) != nil {
		distributorFailure(c, model.ErrDistributor)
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
	route := parent
	if draft.Id != 0 {
		route = &draft
	}
	catalog, err := model.DistributorSaleCatalog(parent, &draft, distributorRouting(route), "default")
	return err == nil && len(model.OfferableCatalog(catalog, draft.AllowedModelSet())) > 0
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
	childScope := child.AllowedModelSet()
	if child.ModelScope == model.OrgModelScopeQuoted {
		// The edit catalog includes not-yet-priced models while runtime routing
		// still uses the child's closed allow-list.
		childScope = nil
	}
	for _, name := range model.OfferableCatalog(slices.Sorted(maps.Keys(channels)), childScope) {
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
			if sub == nil || sub.ParentResellerId != parent || sub.ModelScope == model.OrgModelScopeQuoted || !distributorQuoteAvailable(p, sub, req.Percent) {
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
