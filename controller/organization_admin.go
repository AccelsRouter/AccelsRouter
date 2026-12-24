// Fork-only platform-admin controllers for the organization system: create
// orgs, credit their wallets (invoiced top-up), and attach/detach accounts.
// All routes are AdminAuth-gated in router/api-router.go. The org console
// (org owners/admins managing their own members/customers) lives in
// controller/organization_console.go.
package controller

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// AdminListOrgCustomers — GET /api/admin/organizations/:id/customers
// Lists a reseller org's downstream customers (id + name), for the admin's
// per-customer filter on the reseller's usage/call-records views. Empty for a
// non-reseller org.
func AdminListOrgCustomers(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	customers, err := model.ListResellerCustomers(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	out := make([]gin.H, 0, len(customers))
	for _, cust := range customers {
		if cust.Org == nil {
			continue
		}
		out = append(out, gin.H{"id": cust.Org.Id, "name": cust.Org.Name})
	}
	common.ApiSuccess(c, out)
}

// AdminListOrganizations — GET /api/admin/organizations
func AdminListOrganizations(c *gin.Context) {
	page := common.GetPageQuery(c)
	parent, _ := strconv.Atoi(c.Query("parent"))
	var matches [][]int
	switch state := c.Query("state"); state {
	case "below", "empty", "debt", "unavailable":
		groups, err := distributorAlerts()
		if err != nil {
			common.ApiError(c, err)
			return
		}
		matches = append(matches, groups[state])
	}
	orgs, total, err := model.SearchOrganizations(page.GetStartIdx(), page.GetPageSize(), c.Query("category"), c.Query("search"), parent, c.Query("state"), matches...)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.FillAdminDistribution(orgs); err != nil {
		common.ApiError(c, err)
		return
	}
	// Fill in each owner's email so the admin list shows a human-readable owner.
	ownerIds := make([]int, 0, len(orgs))
	for _, o := range orgs {
		if o.OwnerUserId > 0 {
			ownerIds = append(ownerIds, o.OwnerUserId)
		}
	}
	if labels := model.UserDisplayLabelsByIds(ownerIds); len(labels) > 0 {
		for _, o := range orgs {
			o.OwnerEmail = labels[o.OwnerUserId]
		}
	}
	// Expose per-model wholesale as a parsed map for the admin UI (the raw JSON
	// string field is not serialized), and attach bound channel names for
	// resellers so the admin list shows bound channels instead of "All models".
	resellerIds := make([]int, 0)
	for _, o := range orgs {
		if o.Type == model.OrgTypeReseller {
			resellerIds = append(resellerIds, o.Id)
			if o.WholesaleRatios != "" {
				o.WholesaleRatioMap = model.ParseWholesaleRatios(o.WholesaleRatios)
			}
		}
	}
	if channelNames := model.BoundChannelNamesByOrgIds(resellerIds); len(channelNames) > 0 {
		for _, o := range orgs {
			if names := channelNames[o.Id]; len(names) > 0 {
				o.BoundChannelNames = names
			}
		}
	}
	page.SetTotal(int(total))
	page.SetItems(orgs)
	common.ApiSuccess(c, page)
}

type adminCreateOrgRequest struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	PriceGroup string `json:"price_group"`
	OwnerId    int    `json:"owner_user_id"`
	Remark     string `json:"remark"`
}

// AdminCreateOrganization — POST /api/admin/organizations
// With an owner, this opens the organization for that registered user the way
// an approved application would: the user becomes its owner (enterprise) or
// its administrator (reseller), with everything that follows from it.
func AdminCreateOrganization(c *gin.Context) {
	var req adminCreateOrgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	// A reseller's pricing is driven by its wholesale ratio, not a base-rate
	// group, so reseller orgs are pinned to the default price group.
	priceGroup := req.PriceGroup
	if req.Type == model.OrgTypeReseller {
		priceGroup = "default"
	}
	var org *model.Organization
	if req.OwnerId > 0 {
		opened, err := model.OpenOrganizationForUser(req.OwnerId, c.GetInt("id"), req.Name, req.Type, priceGroup, req.Remark)
		if err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		org = opened
	} else {
		org = &model.Organization{
			Name:       req.Name,
			Type:       req.Type,
			PriceGroup: priceGroup,
			Remark:     req.Remark,
		}
		if err := model.CreateOrganization(org); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
	}
	model.RecordOrgAudit(org.Id, c.GetInt("id"), "org.create", fmt.Sprintf("org:%d", org.Id), fmt.Sprintf("%s (%s)", org.Name, org.Type))
	common.ApiSuccess(c, org)
}

type adminUpdateOrgRequest struct {
	ConfirmedSources map[string][]string             `json:"confirmed_sources"`
	Routing          *setResellerRoutingRequest      `json:"routing"`
	ManageChildren   *bool                           `json:"manage_children"`
	ModelScope       *string                         `json:"model_scope"`
	ConfigVersion    *int64                          `json:"config_version"`
	Name             *string                         `json:"name"`
	PriceGroup       *string                         `json:"price_group"`
	Status           *string                         `json:"status"`
	Remark           *string                         `json:"remark"`
	WholesaleRatio   *float64                        `json:"wholesale_ratio"`
	WholesaleRatios  *map[string]float64             `json:"wholesale_ratios"`
	AllowedModels    *[]string                       `json:"allowed_models"`
	ModelLimits      *map[string]model.OrgModelLimit `json:"model_limits"`
	// DirectPayEnabled lets a reseller open customers that pay the platform
	// themselves; it means nothing on any other organization.
	DirectPayEnabled *bool `json:"direct_pay_enabled"`
}

// Omitted fields preserve a quoted distributor's exact allow-list. Explicit
// scope changes use the same normalization for preview and persistence.
func distributionScopeDraft(org *model.Organization, scope *string, models *[]string) (model.Organization, error) {
	draft := *org
	if models != nil {
		stored, err := model.MarshalAllowedModels(*models)
		if err != nil {
			return draft, err
		}
		draft.AllowedModels = stored
	}
	if scope == nil {
		return draft, nil
	}
	if org.ParentResellerId == 0 {
		return draft, model.ErrDistributor
	}
	switch *scope {
	case "custom":
		if models == nil || draft.AllowedModels == "" || draft.AllowedModels == "[]" {
			return draft, model.ErrDistributor
		}
	case "inherit", "none":
		draft.AllowedModels = ""
	default:
		return draft, model.ErrDistributor
	}
	draft.ModelScope = *scope
	return draft, nil
}

// AdminUpdateOrganization — PUT /api/admin/organizations/:id
func AdminUpdateOrganization(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req adminUpdateOrgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	// Fork: the settings before the update, so the audit row says what changed.
	before, err := model.GetOrganizationById(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if before == nil {
		common.ApiErrorMsg(c, "organization not found")
		return
	}
	fields := map[string]interface{}{}
	if req.Name != nil {
		name := strings.TrimSpace(*req.Name)
		if err := model.ValidateOrgName(name); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		if taken, err := model.OrgNameTaken(name, id); err != nil {
			common.ApiError(c, err)
			return
		} else if taken {
			common.ApiErrorMsg(c, model.ErrOrgNameTaken.Error())
			return
		}
		fields["name"] = name
	}
	if req.PriceGroup != nil {
		// Reseller orgs are pinned to the default price group (pricing comes from
		// the wholesale ratio), so ignore any other group for them.
		priceGroup := *req.PriceGroup
		if org, gErr := model.GetOrganizationById(id); gErr == nil && org != nil && org.Type == model.OrgTypeReseller {
			priceGroup = "default"
		}
		fields["price_group"] = priceGroup
	}
	if req.Status != nil {
		if *req.Status != model.OrgStatusActive && *req.Status != model.OrgStatusSuspended {
			common.ApiErrorMsg(c, "invalid status")
			return
		}
		fields["status"] = *req.Status
	}
	if req.Remark != nil {
		fields["remark"] = *req.Remark
	}
	if req.WholesaleRatio != nil {
		// Wholesale ratio is a reseller's negotiated buy price (personal quota
		// spent = credit × ratio). Bound to (0,1]; 0 clears it (= no discount).
		if *req.WholesaleRatio < 0 || *req.WholesaleRatio > 1 {
			common.ApiErrorMsg(c, "wholesale_ratio must be within (0, 1]")
			return
		}
		if !ratioAtMost2Decimals(*req.WholesaleRatio) {
			common.ApiErrorMsg(c, "批发折最多保留两位小数")
			return
		}
		fields["wholesale_ratio"] = *req.WholesaleRatio
	}
	if req.WholesaleRatios != nil {
		// Per-model wholesale (route-2): the reseller's per-model cost basis. Each
		// ratio (0,2], ≤2 decimals; empty map clears it (= no discount = 1.0).
		for token, ratio := range *req.WholesaleRatios {
			if ratio <= 0 || ratio > 2 || !ratioAtMost2Decimals(ratio) {
				common.ApiErrorMsg(c, "批发折须为 1% 至 200% 的整数百分比："+token)
				return
			}
		}
		stored, mErr := model.MarshalWholesaleRatios(*req.WholesaleRatios)
		if mErr != nil {
			common.ApiError(c, mErr)
			return
		}
		fields["wholesale_ratios"] = stored
	}
	draft, err := distributionScopeDraft(before, req.ModelScope, req.AllowedModels)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	if req.AllowedModels != nil || req.ModelScope != nil {
		fields["allowed_models"] = draft.AllowedModels
	}
	if req.ModelScope != nil {
		fields["model_scope"] = draft.ModelScope
	}
	if req.ModelLimits != nil {
		stored, lErr := model.MarshalOrgModelLimits(*req.ModelLimits)
		if lErr != nil {
			common.ApiError(c, lErr)
			return
		}
		fields["model_limits"] = stored
	}
	if req.DirectPayEnabled != nil {
		if before.Type != model.OrgTypeReseller {
			common.ApiErrorT(c, "Direct top-up can only be enabled for a distributor")
			return
		}
		fields["direct_pay_enabled"] = *req.DirectPayEnabled
	}
	if req.ManageChildren != nil {
		if before.Type != model.OrgTypeReseller || before.ParentResellerId != 0 {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		fields["manage_children"] = *req.ManageChildren
	}
	if req.WholesaleRatios != nil && before.ParentResellerId > 0 && fields["wholesale_ratios"] != before.WholesaleRatios {
		fields["pending_percent"] = 0
		fields["pending_models"] = ""
	}
	var route *model.ResellerRouting
	if req.Routing != nil {
		if before.Type != model.OrgTypeReseller || req.ConfigVersion == nil {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		route = req.Routing.config(id)
	}
	if before.Type == model.OrgTypeReseller && (req.WholesaleRatios != nil || req.AllowedModels != nil || req.ModelScope != nil || route != nil) {
		if raw, ok := fields["wholesale_ratios"].(string); ok {
			draft.WholesaleRatios = raw
		}
		impact, err := distributionImpact(before, &draft, route, nil)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		reviewed := slices.Clone(impact.Added)
		for _, name := range impact.Repriced {
			if prices := impact.Prices[name]; prices[0] != prices[1] {
				reviewed = append(reviewed, name)
			}
		}
		if !sourcesConfirmed(reviewed, impact.Sources, req.ConfirmedSources) {
			common.ApiErrorT(c, "Settings changed. Reload before saving.")
			return
		}
	}
	if len(fields) == 0 && route == nil {
		common.ApiSuccess(c, nil)
		return
	}
	if err := model.UpdateDistributorConfig(id, c.GetInt("id"), req.ConfigVersion, fields, route); err != nil {
		common.ApiError(c, err)
		return
	}
	// Suspension and model-allow changes must reflect on the hot path for the
	// org's accounts at once (both are enforced from the cached OrgPayerInfo).
	if req.ModelScope != nil || req.Status != nil || req.AllowedModels != nil || req.ModelLimits != nil {
		invalidateOrgAccountsCache(id)
	}
	model.RecordOrgAudit(id, c.GetInt("id"), "org.update", fmt.Sprintf("org:%d", id), orgUpdateAuditDetail(before, fields))
	common.ApiSuccess(c, nil)
}

// orgAuditDetailLimit is the room an audit row has for its detail.
const orgAuditDetailLimit = 512

// orgUpdateAuditDetail says what an update changed on an organization, as the
// JSON the audit trail reads: each setting that differs from before with its
// new value, and the callable models as the names added and removed (or the
// whole list when the organization was unrestricted, or models_unrestricted
// when the list was cleared). A list too long for the audit row is replaced by
// its length.
func orgUpdateAuditDetail(before *model.Organization, fields map[string]any) string {
	changes := map[string]any{}
	for key, value := range fields {
		switch key {
		case "manage_children", "model_scope":
			changes[key] = value
		case "name":
			if value != before.Name {
				changes[key] = value
			}
		case "price_group":
			if value != before.PriceGroup {
				changes[key] = value
			}
		case "status":
			if value != before.Status {
				changes[key] = value
			}
		case "remark":
			if value != before.Remark {
				changes[key] = value
			}
		case "wholesale_ratio":
			if value != before.WholesaleRatio {
				changes[key] = value
			}
		case "direct_pay_enabled":
			if value != before.DirectPayEnabled {
				changes[key] = value
			}
		case "wholesale_ratios":
			stored, _ := value.(string)
			ratios := model.ParseWholesaleRatios(stored)
			if !maps.Equal(ratios, model.ParseWholesaleRatios(before.WholesaleRatios)) {
				changes[key] = ratios
			}
		case "allowed_models":
			stored, _ := value.(string)
			now := (&model.Organization{AllowedModels: stored}).AllowedModelList()
			was := before.AllowedModelList()
			added := slices.DeleteFunc(slices.Clone(now), func(name string) bool { return slices.Contains(was, name) })
			removed := slices.DeleteFunc(slices.Clone(was), func(name string) bool { return slices.Contains(now, name) })
			switch {
			case len(added) == 0 && len(removed) == 0:
			case len(now) == 0:
				changes["models_unrestricted"] = true
			case len(was) == 0:
				changes["models_limited"] = now
			default:
				if len(added) > 0 {
					changes["models_added"] = added
				}
				if len(removed) > 0 {
					changes["models_removed"] = removed
				}
			}
		}
	}
	for {
		detail, err := common.Marshal(changes)
		if err != nil {
			return ""
		}
		if len(detail) <= orgAuditDetailLimit {
			return string(detail)
		}
		longest, size := "", 0
		for key, value := range changes {
			switch list := value.(type) {
			case []string:
				if len(list) > size {
					longest, size = key, len(list)
				}
			case map[string]float64:
				if len(list) > size {
					longest, size = key, len(list)
				}
			}
		}
		if longest == "" {
			// Only the name and the remark are free text; the remark is the long one.
			if _, noted := changes["remark"]; !noted {
				return ""
			}
			delete(changes, "remark")
			changes["remark_changed"] = true
			continue
		}
		changes[longest] = size
	}
}

type adminCreditOrgRequest struct {
	Expected *int   `json:"expected"`
	Source   string `json:"source"`
	// add (default) | reduce | set — see model.PlatformAdjustOrg.
	Op      string `json:"op"`
	Quota   int    `json:"quota"`
	TradeNo string `json:"trade_no"`
	Remark  string `json:"remark"`
}

// AdminCreditOrganization — POST /api/admin/organizations/:id/credit
// Invoiced top-up: platform credits the org wallet, appends a purchase ledger
// row atomically.
func AdminCreditOrganization(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req adminCreditOrgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	op := req.Op
	if op == model.PlatformAdjustClassify {
		if err := model.ClassifyLegacyWallet(id, c.GetInt("id"), req.Quota, req.Source, req.Remark); err != nil {
			distributorFailure(c, err)
			return
		}
		common.ApiSuccess(c, gin.H{"delta": 0})
		return
	}
	if op == "" {
		op = model.PlatformAdjustAdd
	}
	if op != model.PlatformAdjustAdd && op != model.PlatformAdjustReduce && op != model.PlatformAdjustSet {
		common.ApiErrorMsg(c, "invalid op")
		return
	}
	if req.Quota < 0 || (op != model.PlatformAdjustSet && req.Quota <= 0) {
		common.ApiErrorMsg(c, "quota must be positive")
		return
	}
	delta, err := model.AdjustOrganizationAccount(id, op, req.Quota, c.GetInt("id"), req.TradeNo, req.Remark, req.Source, req.Expected)
	if err != nil {
		if errors.Is(err, model.ErrDistributor) {
			distributorFailure(c, err)
			return
		}
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(id, c.GetInt("id"), "org."+op, fmt.Sprintf("org:%d", id), fmt.Sprintf("quota=%d delta=%d trade=%s source=%s", req.Quota, delta, req.TradeNo, req.Source))
	if org, err := model.GetOrganizationById(id); err == nil && org != nil && delta != 0 {
		change := "The platform added {{quota}} to the wallet of organization {{org}}"
		if delta < 0 {
			change = "The platform deducted {{quota}} from the wallet of organization {{org}}"
		}
		model.NotifyOrgAdmins(id, c.GetInt("id"), orgNotice(change, org, 0, map[string]any{"quota": logger.FormatQuota(max(delta, -delta))}))
	}
	common.ApiSuccess(c, gin.H{"delta": delta})
}

// AdminListOrgAudit — GET /api/admin/organizations/:id/audit
func AdminListOrgAudit(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	page := common.GetPageQuery(c)
	rows, total, err := model.ListOrgAuditLogs(id, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}

// AdminListOrgLedger — GET /api/admin/organizations/:id/ledger
func AdminListOrgLedger(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	page := common.GetPageQuery(c)
	rows, total, err := model.ListOrgLedger(id, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}

// invalidateOrgAccountsCache drops the payer cache for every account under an
// org, its reseller admins, and its customer orgs.
func invalidateOrgAccountsCache(orgId int) {
	model.InvalidateOrgPayerCacheForOrg(orgId)
}

type adminAttachRequest struct {
	OrgId         int    `json:"org_id"`
	UserId        int    `json:"user_id"`
	Relation      string `json:"relation"`
	Role          string `json:"role"`
	MonthlyBudget int    `json:"monthly_budget"`
	RegisteredBy  string `json:"registered_by"`
}

// AdminAttachOrgAccount — POST /api/admin/organizations/accounts
// Platform-provisioned membership: only a platform admin binds a user to an
// org, so an org operator cannot conscript an arbitrary user into its billing
// (the org console can manage and detach existing accounts, never attach new
// ones). Fails if the user is already managed anywhere (UNIQUE user_id).
func AdminAttachOrgAccount(c *gin.Context) {
	var req adminAttachRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	org, err := model.GetOrganizationById(req.OrgId)
	if err != nil || org == nil {
		common.ApiErrorMsg(c, "organization not found")
		return
	}
	if u, uErr := model.GetUserById(req.UserId, false); uErr != nil || u == nil {
		common.ApiErrorMsg(c, "user not found")
		return
	}
	if existing, _ := model.GetOrgAccountByUser(req.UserId); existing != nil {
		common.ApiErrorMsg(c, "该用户已归属某个组织，请先解绑")
		return
	}
	relation := req.Relation
	if relation == "" {
		if org.Type == model.OrgTypeReseller {
			relation = model.OrgRelationCustomer
		} else {
			relation = model.OrgRelationMember
		}
	}
	role := req.Role
	if role == "" {
		role = model.OrgRoleMember
	}
	if req.MonthlyBudget < 0 {
		common.ApiErrorMsg(c, "budget cannot be negative")
		return
	}
	acc := &model.OrgAccount{
		OrgId: req.OrgId, UserId: req.UserId, Relation: relation, Role: role,
		MonthlyBudget: req.MonthlyBudget, RegisteredBy: req.RegisteredBy,
	}
	if err := model.AttachOrgAccount(acc); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(req.OrgId, c.GetInt("id"), "account.attach", fmt.Sprintf("user:%d", req.UserId), fmt.Sprintf("relation=%s role=%s", relation, role))
	model.NotifyUsers([]int{req.UserId}, orgNotice("You were added to organization {{org}}", org, 0))
	model.NotifyOrgAdmins(org.Id, req.UserId, orgNotice("{{user}} joined organization {{org}}", org, req.UserId))
	common.ApiSuccess(c, acc)
}

// AdminDetachOrgAccount — DELETE /api/admin/organizations/:id/accounts/:user_id
// Platform remediation path (a wrongly-attached user always has an exit).
func AdminDetachOrgAccount(c *gin.Context) {
	orgId, _ := strconv.Atoi(c.Param("id"))
	userId, _ := strconv.Atoi(c.Param("user_id"))
	target, err := model.GetOrgAccountByUser(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if target == nil || target.OrgId != orgId {
		common.ApiErrorMsg(c, "account not in this organization")
		return
	}
	if err := model.DetachOrgAccount(orgId, userId); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordOrgAudit(orgId, c.GetInt("id"), "account.detach", fmt.Sprintf("user:%d", userId), "")
	if org, err := model.GetOrganizationById(orgId); err == nil && org != nil {
		model.NotifyUsers([]int{userId}, orgNotice("You were removed from organization {{org}}", org, 0))
		model.NotifyOrgAdmins(orgId, c.GetInt("id"), orgNotice("{{user}} was removed from organization {{org}}", org, userId))
	}
	common.ApiSuccess(c, nil)
}

// AdminListResellerAdmins — GET /api/admin/organizations/:id/reseller-admins
func AdminListResellerAdmins(c *gin.Context) {
	orgId, _ := strconv.Atoi(c.Param("id"))
	admins, err := model.ListResellerAdmins(orgId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, admins)
}

// AdminRevokeResellerAdmin — DELETE /api/admin/organizations/:id/reseller-admins/:user_id
// Per-admin offboarding / containment lever for a reseller org: severs one
// admin's access without suspending the whole org or banning the user.
func AdminRevokeResellerAdmin(c *gin.Context) {
	orgId, _ := strconv.Atoi(c.Param("id"))
	userId, _ := strconv.Atoi(c.Param("user_id"))
	if err := model.RemoveResellerAdmin(orgId, userId); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(orgId, c.GetInt("id"), "reseller_admin.revoke", fmt.Sprintf("user:%d", userId), "")
	common.ApiSuccess(c, nil)
}

// AdminSetResellerAdminStatus — PUT /api/admin/organizations/:id/reseller-admins/:user_id
// Suspend or reactivate a single reseller admin. A suspended admin immediately
// loses console authority (GetResellerAdminOrg returns nil) while the link and
// the org's other admins are untouched — the reversible containment lever, in
// contrast to the destructive revoke above.
func AdminSetResellerAdminStatus(c *gin.Context) {
	orgId, _ := strconv.Atoi(c.Param("id"))
	userId, _ := strconv.Atoi(c.Param("user_id"))
	var req struct {
		Status string `json:"status"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SetResellerAdminStatus(orgId, userId, req.Status); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(orgId, c.GetInt("id"), "reseller_admin.status", fmt.Sprintf("user:%d", userId), req.Status)
	common.ApiSuccess(c, nil)
}

// AdminUserOrgRelations — GET /api/admin/organizations/user-relations?ids=1,2
// Organization ties of the given users for the admin user list (fork-only:
// keeps the upstream user endpoints untouched). At most 200 ids per call.
func AdminUserOrgRelations(c *gin.Context) {
	var ids []int
	for _, part := range strings.Split(c.Query("ids"), ",") {
		if id, err := strconv.Atoi(strings.TrimSpace(part)); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) > 200 {
		common.ApiErrorMsg(c, "at most 200 ids per request")
		return
	}
	rels, err := model.UserOrgRelations(ids)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rels)
}
