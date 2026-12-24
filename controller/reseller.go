// Fork-only reseller (distributor) console: a reseller org provisions and
// funds downstream customer orgs and views their balance/usage. Builds on the
// existing allocate/revoke primitives; every handler resolves the caller's own
// reseller org and refuses to touch anything it has no ledger relationship
// with.
package controller

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"

	"github.com/gin-gonic/gin"
	"github.com/xuri/excelize/v2"
)

// callerReseller resolves the caller's reseller org via the reseller-admin
// link (decoupled from the single-payer OrgAccount, so a reseller admin may
// also be an enterprise member). Returns false with an error already written
// when the caller is not a reseller admin or the org is suspended.
func callerReseller(c *gin.Context) (*model.Organization, bool) {
	org, err := model.GetResellerAdminOrg(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return nil, false
	}
	if org == nil {
		common.ApiErrorMsg(c, "仅分销商组织可访问")
		return nil, false
	}
	walletAction := c.FullPath() == "/api/reseller/wallet/purchase" || c.FullPath() == "/api/reseller/children/manage"
	if org.ParentResellerId > 0 && !org.DirectWallet && !walletAction && c.Request.Method != "GET" {
		parent, err := model.GetOrganizationById(org.ParentResellerId)
		if err != nil || parent == nil || parent.Status != model.OrgStatusActive || parent.ParentResellerId != 0 || parent.Type != model.OrgTypeReseller {
			distributorFailure(c, model.ErrDistributor)
			return nil, false
		}
	}
	if org.Status == model.OrgStatusSuspended || (org.ParentPaused && !org.DirectWallet && !walletAction) {
		switch c.FullPath() {
		case "/api/organization/reseller/self", "/api/reseller/earnings", "/api/reseller/settlements", "/api/reseller/settlements/adjustments", "/api/reseller/payouts", "/api/reseller/audit", "/api/organization/reseller/ledger":
			if c.Request.Method == "GET" {
				return org, true
			}
		}

		common.ApiErrorMsg(c, "组织已被暂停")
		return nil, false
	}
	return org, true
}

type createCustomerRequest struct {
	Name         string `json:"name"`
	PriceGroup   string `json:"price_group"`
	InitialQuota int    `json:"initial_quota"`
	// FundingMode "direct" opens a customer that tops up its own wallet
	// online; empty is the prepaid customer the distributor allocates to.
	FundingMode string `json:"funding_mode"`
	// OwnerEmail, when given, invites the customer's operator in the same
	// step: an unregistered email gets an account opened + activation link,
	// a registered one a join invitation (see inviteCustomerOwner).
	OwnerEmail string `json:"owner_email"`
}

// inviteCustomerOwner delivers a customer org to its operator by email.
// Invite = open the account: an email with no user yet gets a provisioned
// account attached to the customer org and an activation link (7 days) to set
// a password — no registration round-trip. A registered email keeps the
// consent flow (log in, then accept). Returns the invite summary the console
// shows (code = activation or join link, whether the mail went out).
func inviteCustomerOwner(c *gin.Context, reseller, customer *model.Organization, email string) (gin.H, error) {
	inv, _, err := model.ProvisionCustomerAccount(customer.Id, email, c.GetInt("id"))
	if err == nil {
		emailed := sendOrgActivationEmail(inv.InvitedEmail, orgNameForInvitee(customer), inv.Code, inv.ExpiresAt)
		model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.provision", fmt.Sprintf("org:%d", customer.Id), inv.InvitedEmail)
		return gin.H{"code": activationCodeForInviter(inv.Code, emailed), "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": true}, nil
	}
	if !errors.Is(err, model.ErrEmailAlreadyRegistered) {
		return nil, err
	}
	// An invitation carries the admin role (owner is not invitable); the first
	// operator to come in becomes the owner (model.claimCustomerOrgOwnership).
	// Relation customer marks this as a reseller-provisioned managed org.
	inv = &model.OrgInvitation{
		OrgId:        customer.Id,
		Relation:     model.OrgRelationCustomer,
		Role:         model.OrgRoleAdmin,
		InvitedEmail: strings.TrimSpace(email),
		CreatedBy:    c.GetInt("id"),
	}
	if err := model.CreateOrgInvitation(inv); err != nil {
		return nil, err
	}
	emailed := sendOrgInvitationEmail(inv.InvitedEmail, orgNameForInvitee(customer), inv.Code)
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.invite", fmt.Sprintf("org:%d", customer.Id), inv.InvitedEmail)
	return gin.H{"code": inv.Code, "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": false}, nil
}

// customersWithModels lists the reseller's customers, each with what it can
// call out of what the reseller may offer its price group.
func customersWithModels(reseller *model.Organization) ([]*model.ResellerCustomer, error) {
	customers, err := model.ListResellerCustomers(reseller.Id)
	if err != nil {
		return nil, err
	}
	catalogs := map[string][]string{}
	for _, customer := range customers {
		group := customer.Org.PriceGroup
		catalog, ok := catalogs[group]
		if !ok {
			catalog = resellerOfferableModels(reseller, group)
			catalogs[group] = catalog
		}
		customer.Models = model.CustomerCallableModels(customer.Org, catalog)
	}
	return customers, nil
}

// customersWorkbook lays the customers out as a spreadsheet: one row for each
// model a customer can call, with the customer's own columns merged over its
// rows. paid is what each customer has paid for calls, by organization.
func customersWorkbook(customers []*model.ResellerCustomer, paid map[int]int64) (*excelize.File, error) {
	const sheet = "Customers"
	f := excelize.NewFile()
	if err := f.SetSheetName("Sheet1", sheet); err != nil {
		return nil, err
	}
	header := []any{
		"Customer", "ID", "Funding", "Status", "Owner email", "Members", "Wallet balance (USD)",
		"Net allocated (USD)", "Paid for calls (USD)", "Created", "Model", "Rate (% of list price)",
	}
	if err := f.SetSheetRow(sheet, "A1", &header); err != nil {
		return nil, err
	}
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}})
	if err != nil {
		return nil, err
	}
	top, err := f.NewStyle(&excelize.Style{Alignment: &excelize.Alignment{Vertical: "top"}})
	if err != nil {
		return nil, err
	}
	// The customer's own columns end at J; K and L are per model.
	const lastOwnColumn = 'J'
	usd := func(quota int64) float64 { return float64(quota) / common.QuotaPerUnit }
	row := 2
	for _, customer := range customers {
		org := customer.Org
		own := []any{
			org.Name, org.Id, "allowance from you", org.Status, customer.OwnerEmail, customer.Members,
			usd(int64(org.WalletQuota)), usd(int64(customer.NetAllocated)), usd(paid[org.Id]),
			time.Unix(org.CreatedTime, 0).UTC().Format("2006-01-02"),
		}
		if org.FundingMode == model.OrgFundingDirect {
			// Its balance is its own money: nothing is allocated to it.
			own[2], own[7] = "tops up directly", nil
		}
		first := row
		if err := f.SetSheetRow(sheet, fmt.Sprintf("A%d", first), &own); err != nil {
			return nil, err
		}
		for _, m := range customer.Models {
			if err := f.SetSheetRow(sheet, fmt.Sprintf("K%d", row), &[]any{m.Name, m.Discount}); err != nil {
				return nil, err
			}
			row++
		}
		// A customer that can call nothing still takes a row.
		last := max(row-1, first)
		row = last + 1
		for column := 'A'; column <= lastOwnColumn && last > first; column++ {
			if err := f.MergeCell(sheet, fmt.Sprintf("%c%d", column, first), fmt.Sprintf("%c%d", column, last)); err != nil {
				return nil, err
			}
		}
		if err := f.SetCellStyle(sheet, fmt.Sprintf("A%d", first), fmt.Sprintf("%c%d", lastOwnColumn, last), top); err != nil {
			return nil, err
		}
	}
	if row > 2 {
		percent, err := f.NewStyle(&excelize.Style{NumFmt: 9})
		if err != nil {
			return nil, err
		}
		if err := f.SetCellStyle(sheet, "L2", fmt.Sprintf("L%d", row-1), percent); err != nil {
			return nil, err
		}
	}
	if err := f.SetCellStyle(sheet, "A1", "L1", bold); err != nil {
		return nil, err
	}
	if err := f.SetPanes(sheet, &excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return nil, err
	}
	for column, width := range map[string]float64{"A": 24, "C": 20, "E": 28, "G": 20, "H": 20, "I": 20, "J": 12, "K": 36, "L": 24} {
		if err := f.SetColWidth(sheet, column, column, width); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// ExportMyCustomers — GET /api/reseller/customers/export
// Every customer of the distributor as a spreadsheet: how it is funded, who
// runs it, what it holds and has paid, and each model it can call with the
// discount on it.
func ExportMyCustomers(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	customers, err := customersWithModels(reseller)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	paid, err := model.ResellerCustomerPaid(reseller.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	book, err := customersWorkbook(customers, paid)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	defer book.Close()
	c.Header("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	c.Header("Content-Disposition", "attachment; filename=\"customers.xlsx\"")
	_ = book.Write(c.Writer)
}

// CreateMyCustomer — POST /api/organization/customers
func CreateMyCustomer(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	var req createCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.ValidateOrgName(strings.TrimSpace(req.Name)); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	ownerEmail := strings.TrimSpace(req.OwnerEmail)
	if ownerEmail != "" && !strings.Contains(ownerEmail, "@") {
		common.ApiErrorMsg(c, "负责人邮箱格式无效")
		return
	}
	direct := req.FundingMode == model.OrgFundingDirect
	if direct {
		// A self-funded customer starts empty; whatever the form sent as an
		// initial allocation does not apply to it.
		req.InitialQuota = 0
	}
	// As with a later allocation (AllocateFromMyOrg): a grant is a spending
	// cap, not a transfer, but it never exceeds what the distributor holds.
	if req.InitialQuota > reseller.SpendingBalance() {
		common.ApiErrorMsg(c, "初始划拨额度不能超过分销商钱包余额")
		return
	}
	// A reseller customer always uses the default price group: its pricing is
	// driven by the reseller's retail discounts, not a per-group base rate. The
	// client field is ignored so it can never be assigned a divergent group.
	customer, err := model.CreateResellerCustomer(reseller.Id, strings.TrimSpace(req.Name), "default", req.FundingMode, req.InitialQuota, c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	detail := fmt.Sprintf("%s quota=%d", customer.Name, req.InitialQuota)
	if direct {
		detail += " funding=" + model.OrgFundingDirect
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.create", fmt.Sprintf("org:%d", customer.Id), detail)
	resp := gin.H{"customer": customer}
	if ownerEmail != "" {
		// The org exists either way; an invite failure is reported, not fatal,
		// so the distributor can retry from the customer's invite dialog.
		if invite, iErr := inviteCustomerOwner(c, reseller, customer, ownerEmail); iErr != nil {
			resp["invite_error"] = iErr.Error()
		} else {
			resp["invite"] = invite
		}
	}
	common.ApiSuccess(c, resp)
}

// ListMyCustomers — GET /api/organization/customers
func ListMyCustomers(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	customers, err := customersWithModels(reseller)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, customers)
}

// GetMyCustomerUsage — GET /api/organization/customers/:id/usage
// A reseller may view a customer's usage only if it is actually its customer
// (has ever allocated to it).
func GetMyCustomerUsage(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	customerId, _ := strconv.Atoi(c.Param("id"))
	isCustomer, err := model.IsResellerCustomer(reseller.Id, customerId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !isCustomer {
		common.ApiErrorMsg(c, "该组织不是你的客户")
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	// Immutable rollup already carries the actual charged (retail) per row.
	report, err := model.GetCustomerUsageForReseller(customerId, reseller.Id, from, to)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, report)
}

// GetMyResellerUsage — GET /api/organization/reseller/usage
// The reseller's aggregated usage across ALL its own customers (per-customer in
// ByWorkspace, merged by model/member), with each customer's retail overlay.
// callerReseller scopes it to the caller's own reseller org.
func GetMyResellerUsage(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	report, err := model.GetResellerUsageFromDaily(reseller.Id, from, to)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, report)
}

// ListMyResellerLogs — GET /api/organization/reseller/logs
// The reseller's aggregated call records across all its customers, or scoped to
// one customer when customer_id is a valid customer of it.
func ListMyResellerLogs(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	page := common.GetPageQuery(c)
	customerId, _ := strconv.Atoi(c.Query("customer_id"))
	var logs []*model.Log
	var total int64
	var err error
	if customerId > 0 {
		if isCust, _ := model.IsResellerCustomer(reseller.Id, customerId); !isCust {
			common.ApiErrorMsg(c, "该组织不是你的客户")
			return
		}
		logs, total, err = model.ListOrgLogs(customerId, from, to, page.GetStartIdx(), page.GetPageSize(), true)
	} else {
		logs, total, err = model.ListResellerLogs(reseller.Id, from, to, page.GetStartIdx(), page.GetPageSize())
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// As in GetMyCustomerLogs: a customer's end-user client IPs stay with the
	// customer.
	for _, l := range logs {
		l.Ip = ""
	}
	page.SetTotal(int(total))
	page.SetItems(logs)
	common.ApiSuccess(c, page)
}

// ExportMyResellerLogs — GET /api/organization/reseller/logs/export (CSV)
func ExportMyResellerLogs(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	customerId, _ := strconv.Atoi(c.Query("customer_id"))
	writeOrgLogsCSV(c, reseller.Id, customerId, reseller.Name, from, to, true)
}

// GetMyCustomerPricing — GET /api/reseller/customers/:id/pricing
func GetMyCustomerPricing(c *gin.Context) {
	_, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	common.ApiSuccess(c, gin.H{"discounts": model.ParseRetailDiscounts(customer.RetailDiscounts)})
}

// SetMyCustomerPricing — PUT /api/reseller/customers/:id/pricing
// Set the customer's per-model-series retail discount (reporting overlay; the
// platform still bills the customer at standard price). Ratios in (0,1].
func SetMyCustomerPricing(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	var req struct {
		Discounts map[string]float64 `json:"discounts"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	// Judged together with the customer's current allow-list: the floor of each
	// series is the highest wholesale among the models this customer can call.
	if _, msg := validateCustomerOffer(reseller, customer.PriceGroup, customer.AllowedModelList(), req.Discounts); msg != "" {
		common.ApiErrorMsg(c, msg)
		return
	}
	stored, err := model.MarshalRetailDiscounts(req.Discounts)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.UpdateOrganizationFields(customerId, map[string]interface{}{"retail_discounts": stored}); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.pricing", fmt.Sprintf("org:%d", customerId), fmt.Sprintf("count=%d", len(req.Discounts)))
	common.ApiSuccess(c, nil)
}

// callerResellerCustomer resolves the caller's reseller org and the customer id
// in the :id path param, and authorizes that the org is actually this
// reseller's customer. Writes the error and returns ok=false otherwise.
func callerResellerCustomer(c *gin.Context) (reseller *model.Organization, customerId int, ok bool) {
	reseller, ok = callerReseller(c)
	if !ok {
		return nil, 0, false
	}
	customerId, _ = strconv.Atoi(c.Param("id"))
	isCustomer, err := model.IsResellerCustomer(reseller.Id, customerId)
	if err != nil {
		common.ApiError(c, err)
		return nil, 0, false
	}
	if !isCustomer {
		common.ApiErrorMsg(c, "该组织不是你的客户")
		return nil, 0, false
	}
	return reseller, customerId, true
}

// RemoveMyCustomer — DELETE /api/reseller/customers/:id
// Ends the relationship with a customer whose allowance has been reclaimed
// in full: unlinks it, disables its keys and suspends its org (see
// model.RemoveResellerCustomer).
func RemoveMyCustomer(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	// A customer that pays the platform itself is released, not shut down: it
	// keeps its balance and keys and becomes the platform's own client.
	customer, _ := model.GetOrganizationById(customerId)
	released := customer != nil && customer.FundingMode == model.OrgFundingDirect
	disabled, err := model.RemoveResellerCustomer(reseller.Id, customerId)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if customer != nil {
		model.NotifyOrgAdmins(customerId, 0, orgNotice("{{reseller}} ended its relationship with organization {{org}}", customer, 0,
			map[string]any{"reseller": model.ResellerLabelOfOrg(reseller)}))
	}
	if released {
		model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.release", fmt.Sprintf("org:%d", customerId), "")
	} else {
		model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.remove", fmt.Sprintf("org:%d", customerId), fmt.Sprintf("keys_disabled=%d", disabled))
	}
	common.ApiSuccess(c, gin.H{"keys_disabled": disabled})
}

// InviteMyCustomerOwner — POST /api/reseller/customers/:id/invitations
// Deliver a provisioned (ownerless) customer to its operator: invite an email
// to take over the customer org as its admin. The invitee accepts via the
// standard /organization/join?code=... flow (email-scoped, consent-gated).
func InviteMyCustomerOwner(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	var req struct {
		Email string `json:"email"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	invite, err := inviteCustomerOwner(c, reseller, customer, req.Email)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, invite)
}

// ResendMyCustomerInvitation — POST /api/reseller/customers/:id/invitations/:inv_id/resend
// Renews a provisioned invitation's activation link (new code, new 7-day
// window) and mails it again.
func ResendMyCustomerInvitation(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	invId, _ := strconv.Atoi(c.Param("inv_id"))
	inv, err := model.RenewProvisionedInvitation(customerId, invId)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	orgName := fmt.Sprintf("#%d", customerId)
	if customer, err := model.GetOrganizationById(customerId); err == nil && customer != nil {
		orgName = orgNameForInvitee(customer)
	}
	emailed := sendOrgActivationEmail(inv.InvitedEmail, orgName, inv.Code, inv.ExpiresAt)
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.provision.resend", fmt.Sprintf("org:%d", customerId), inv.InvitedEmail)
	common.ApiSuccess(c, gin.H{"code": activationCodeForInviter(inv.Code, emailed), "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": true})
}

// ListMyCustomerInvitations — GET /api/reseller/customers/:id/invitations
func ListMyCustomerInvitations(c *gin.Context) {
	_, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	rows, err := model.ListOrgInvitations(customerId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, withoutActivationCodes(rows))
}

// RevokeMyCustomerInvitation — DELETE /api/reseller/customers/:id/invitations/:inv_id
func RevokeMyCustomerInvitation(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	invId, _ := strconv.Atoi(c.Param("inv_id"))
	if err := model.RevokeOrgInvitation(customerId, invId); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.invite.revoke", fmt.Sprintf("org:%d", customerId), fmt.Sprintf("inv:%d", invId))
	common.ApiSuccess(c, nil)
}

// resellerOfferableModels is the set of model names a reseller may assign to a
// customer on the given group: the group's routable models, further narrowed by
// the reseller's own admin-configured offerable set (empty = unrestricted).
// Only model NAMES are returned — never any channel/upstream information.
func resellerOfferableModels(reseller *model.Organization, group string) []string {
	catalog, _, _, err := customerOfferCatalog(reseller, group)
	if err != nil {
		common.SysError("distributor catalog lookup failed: " + err.Error())
		return []string{}
	}
	return catalog
}

// customerOfferCatalog resolves exact retail floors for the customer's group.
// Keep the stored prefix prices for validation of currently unmatched series.
func customerOfferCatalog(reseller *model.Organization, group string) ([]string, map[string]float64, bool, error) {
	if group == "" {
		group = "default"
	}
	var parent *model.Organization
	if reseller.ParentResellerId > 0 {
		var err error
		parent, err = model.GetOrganizationById(reseller.ParentResellerId)
		if err != nil {
			return nil, nil, false, err
		}
	}
	channels, err := model.DistributorChannels(distributorRouting(reseller), []string{group})
	if err != nil {
		return nil, nil, false, err
	}
	return customerOfferFloors(reseller, parent, channels, nil)
}

func customerOfferFloors(reseller, parent *model.Organization, channels map[string][]int, audit *model.DistributorAuditCatalog) ([]string, map[string]float64, bool, error) {
	var parentRates map[string]float64
	var parentScope map[string]bool
	if reseller.ParentResellerId > 0 {
		if parent == nil || parent.Type != model.OrgTypeReseller || parent.ParentResellerId != 0 {
			return nil, nil, false, model.ErrDistributor
		}
		parentRates = model.ParseWholesaleRatios(parent.WholesaleRatios)
		parentScope = parent.AllowedModelSet()
	}
	names := model.OfferableCatalog(slices.Sorted(maps.Keys(channels)), reseller.AllowedModelSet())
	buy := model.ParseWholesaleRatios(reseller.WholesaleRatios)
	hasSourceRates := false
	for key := range buy {
		if strings.HasPrefix(key, "=~source/") {
			hasSourceRates = true
			break
		}
	}
	if parentRates == nil && !hasSourceRates {
		return names, buy, false, nil
	}
	var routes model.DistributorChannelSources
	if audit != nil {
		routes = audit.Sources(channels, names)
	} else {
		pricing, err := model.DistributorPricing(channels, names)
		if err != nil {
			return nil, nil, false, err
		}
		routes = pricing.Routes
	}
	floors := maps.Clone(buy)
	catalog := make([]string, 0, len(names))
	unavailable := false
	for _, name := range names {
		if !model.ModelAllowedBy(parentScope, name, "") {
			continue
		}
		floor, ok := routes.RetailFloor(name, buy, parentRates)
		if !ok {
			unavailable = true
			continue
		}
		catalog = append(catalog, name)
		floors["="+strings.ToLower(name)] = floor
	}
	return catalog, floors, unavailable, nil
}

func distributorRouteCatalog(reseller *model.Organization, group string) []string {
	var cfg *model.ResellerRouting
	if setting.ResellerRoutingEnabled {
		cfg = model.GetResellerRoutingCached(model.DistributorRouteID(reseller.Id, reseller.ParentResellerId))
	}
	names, err := model.DistributorCatalog(cfg, group)
	if err != nil {
		common.SysError("distributor catalog lookup failed: " + err.Error())
		return []string{}
	}
	return model.OfferableCatalog(names, reseller.AllowedModelSet())
}

// GetMyCustomerModels — GET /api/reseller/customers/:id/models
// Returns the customer's current allow-list and the catalog the reseller may
// assign from (never any channel info).
func GetMyCustomerModels(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	catalog, floors, _, err := customerOfferCatalog(reseller, customer.PriceGroup)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var parentLimits map[string]model.OrgModelLimit
	if reseller.ParentResellerId > 0 {
		parent, err := model.GetOrganizationById(reseller.ParentResellerId)
		if err != nil || parent == nil {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		parentLimits = model.ParseOrgModelLimits(parent.ModelLimits)
	}
	common.ApiSuccess(c, gin.H{
		"retail_floors":       floors,
		"parent_model_limits": service.CatalogModelLimits(parentLimits, catalog),
		"allowed":             customer.AllowedModelList(),
		"catalog":             catalog,
		// The platform's offerable tokens for this reseller (exact names or
		// prefixes); empty = the whole group catalog. Lets the console show
		// which token admits each catalog model.
		"offerable":             reseller.AllowedModelList(),
		"model_limits":          model.ParseOrgModelLimits(customer.ModelLimits),
		"reseller_model_limits": service.CatalogModelLimits(model.ParseOrgModelLimits(reseller.ModelLimits), catalog),
	})
}

// SetMyCustomerModels — PUT /api/reseller/customers/:id/models
// Assign which models the customer may use. Each must be within the reseller's
// offerable catalog. An empty list means unrestricted (the group default).
func SetMyCustomerModels(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	var req struct {
		Models []string `json:"models"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	// Judged together with the customer's existing discounts: assigning a model
	// whose wholesale is above an existing series discount would make the
	// reseller resell it below cost, so the pair must stay valid as a whole.
	if _, msg := validateCustomerOffer(reseller, customer.PriceGroup, req.Models, model.ParseRetailDiscounts(customer.RetailDiscounts)); msg != "" {
		common.ApiErrorMsg(c, msg)
		return
	}
	stored, err := model.MarshalAllowedModels(req.Models)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SetOrgAllowedModels(customerId, stored); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.models", fmt.Sprintf("org:%d", customerId), fmt.Sprintf("count=%d", len(req.Models)))
	common.ApiSuccess(c, nil)
}

// validateCustomerOffer checks a customer's model allow-list and retail
// discounts TOGETHER, because they form one invariant: no model the customer
// can call may be resold below the reseller's cost. Every assigned model must
// be in the reseller's offerable catalog. Each discount token is judged against
// the models the customer will actually be able to call — the assigned set when
// one is given, otherwise the whole catalog — taking the highest wholesale among
// the models it covers (exact name or prefix, the request-time rule). Ratios
// keep at most two decimals within (0,2]. Returns the callable set and, on
// failure, a user-facing message.
func validateCustomerOffer(reseller *model.Organization, group string, assigned []string, discounts map[string]float64) (callable []string, msg string) {
	catalog, wholesale, _, err := customerOfferCatalog(reseller, group)
	if err != nil {
		common.SysError("distributor catalog lookup failed: " + err.Error())
		return nil, "Distributor operation unavailable"
	}
	inCatalog := make(map[string]bool, len(catalog))
	for _, m := range catalog {
		inCatalog[m] = true
	}
	for _, m := range assigned {
		if !inCatalog[strings.TrimSpace(m)] {
			return nil, "模型不在可分配范围内: " + m
		}
	}
	callable = catalog
	if len(assigned) > 0 {
		set := make(map[string]bool, len(assigned))
		for _, m := range assigned {
			set[strings.TrimSpace(m)] = true
		}
		callable = model.OfferableCatalog(catalog, set)
	}
	if reseller.ParentResellerId > 0 && len(callable) == 0 {
		return nil, "No available models"
	}
	normalized := map[string]float64{}
	for raw, value := range discounts {
		normalized[strings.ToLower(strings.TrimSpace(raw))] = value
	}
	for _, name := range callable {
		if model.RetailDiscountFor(name, normalized) < model.WholesaleRatioFor(name, wholesale) {
			return nil, fmt.Sprintf("客户售价低于进价: %s", name)
		}
	}
	for token, ratio := range discounts {
		if ratio <= 0 || ratio > 2 || !ratioAtMost2Decimals(ratio) {
			return nil, "客户折扣须为 1% 至 200% 的整数百分比：" + token
		}
		floor, drivenBy, matched := model.RetailFloorFor(token, callable, wholesale)
		if ratio < floor {
			if matched == 0 {
				return nil, fmt.Sprintf("客户折扣 %s=%.0f%% 不能低于 %.0f%%：该系列未匹配任何该客户可调用的模型，按条目本身的批发折校验", token, ratio*100, floor*100)
			}
			return nil, fmt.Sprintf("客户折扣 %s=%.0f%% 不能低于 %s 的批发折 %.0f%%（该系列命中 %d 个该客户可调用的模型）", token, ratio*100, drivenBy, floor*100, matched)
		}
	}
	return callable, ""
}

// SetMyCustomerOffer — PUT /api/reseller/customers/:id/offer
// Saves the customer's model allow-list and retail discounts as ONE offer:
// validated together (see validateCustomerOffer) and written in a single
// UPDATE, so there is no half-saved state in which the models changed but the
// pricing was rejected. An empty model list means unrestricted.
func SetMyCustomerOffer(c *gin.Context) {
	reseller, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	var req struct {
		Models      []string                        `json:"models"`
		Discounts   map[string]float64              `json:"discounts"`
		ModelLimits *map[string]model.OrgModelLimit `json:"model_limits"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	customer, err := model.GetOrganizationById(customerId)
	if err != nil || customer == nil {
		common.ApiErrorMsg(c, "客户组织不存在")
		return
	}
	if _, msg := validateCustomerOffer(reseller, customer.PriceGroup, req.Models, req.Discounts); msg != "" {
		common.ApiErrorMsg(c, msg)
		return
	}
	storedModels, err := model.MarshalAllowedModels(req.Models)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	storedDiscounts, err := model.MarshalRetailDiscounts(req.Discounts)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	fields := map[string]any{
		"allowed_models":   storedModels,
		"retail_discounts": storedDiscounts,
	}
	if req.ModelLimits != nil {
		storedLimits, lErr := model.MarshalOrgModelLimits(*req.ModelLimits)
		if lErr != nil {
			common.ApiError(c, lErr)
			return
		}
		fields["model_limits"] = storedLimits
	}
	if err := model.UpdateOrganizationFields(customerId, fields); err != nil {
		common.ApiError(c, err)
		return
	}
	// The distributor enforces the allow-list from the cached payer record.
	model.InvalidateOrgPayerCacheForOrg(customerId)
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "customer.offer", fmt.Sprintf("org:%d", customerId),
		fmt.Sprintf("models=%d discounts=%d", len(req.Models), len(req.Discounts)))
	common.ApiSuccess(c, nil)
}

// GetMyOrgContext — GET /api/organization/context
// One lightweight call the UI uses to decide what to show: whether the caller
// is a reseller admin, a reseller-provisioned customer, or a plain enterprise
// member. Drives the scoped "customer console" sidebar.
func GetMyOrgContext(c *gin.Context) {
	userId := c.GetInt("id")

	isResellerAdmin := false
	parentResellerID := 0
	if org, err := model.GetResellerAdminOrg(userId); err == nil && org != nil {
		isResellerAdmin = true
		parentResellerID = org.ParentResellerId
	}

	isOrgMember := false
	isResellerCustomer := false
	// A self-funded organization's wallet is topped up online by its owner or
	// admins; the wallet page shows them the payment form.
	orgFundingMode := ""
	canTopUpOrg := false
	orgType := ""
	brandName := ""
	brandLogo := ""
	// The reseller the caller's organization is a customer of, named so every
	// customer surface can say whose customer it is, branded or not.
	resellerName := ""
	if acc, err := model.GetOrgAccountByUser(userId); err == nil && acc != nil {
		isOrgMember = true
		if org, err := model.GetOrganizationById(acc.OrgId); err == nil && org != nil {
			orgType = org.Type
			isResellerCustomer = model.IsCustomerOrg(org.Id)
			orgFundingMode = org.FundingMode
			canTopUpOrg = org.FundingMode == model.OrgFundingDirect &&
				acc.Status != model.OrgStatusSuspended &&
				(acc.Role == model.OrgRoleOwner || acc.Role == model.OrgRoleAdmin)
			// White-label: a customer sees its reseller's brand in place of the
			// platform brand.
			if isResellerCustomer {
				resellerName = model.ResellerLabelOfCustomer(org.Id)
				if resellerId, ok := model.ResellerOrgIdForCustomer(org.Id); ok {
					if reseller, err := model.GetOrganizationById(resellerId); err == nil && reseller != nil {
						brandName = reseller.BrandName
						brandLogo = reseller.BrandLogo
					}
				}
			}
		}
	}

	// A reseller party (admin, reseller-org member or reseller customer) is
	// barred from BYOK — see model.IsResellerParty; derived here from values
	// already resolved so the UI can hide the entry without another lookup.
	isResellerParty := isResellerAdmin || isResellerCustomer || orgType == model.OrgTypeReseller

	common.ApiSuccess(c, gin.H{
		"is_org_member":        isOrgMember,
		"is_reseller_admin":    isResellerAdmin,
		"parent_reseller_id":   parentResellerID,
		"is_reseller_customer": isResellerCustomer,
		"is_reseller_party":    isResellerParty,
		"org_type":             orgType,
		"org_funding_mode":     orgFundingMode,
		"can_top_up_org":       canTopUpOrg,
		"brand_name":           brandName,
		"brand_logo":           brandLogo,
		"reseller_name":        resellerName,
	})
}

// GetMyCustomerLogs — GET /api/reseller/customers/:id/logs
// Individual call records (consume logs) for one of the reseller's customers,
// paginated, newest first.
// ExportMyCustomerLogs — GET /api/reseller/customers/:id/logs/export (CSV)
func ExportMyCustomerLogs(c *gin.Context) {
	_, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	name := ""
	if org, err := model.GetOrganizationById(customerId); err == nil && org != nil {
		name = org.Name
	}
	writeOrgLogsCSV(c, customerId, 0, name, from, to, true)
}

func GetMyCustomerLogs(c *gin.Context) {
	_, customerId, ok := callerResellerCustomer(c)
	if !ok {
		return
	}
	from, to, ok := parseUsageWindow(c)
	if !ok {
		return
	}
	page := common.GetPageQuery(c)
	logs, total, err := model.ListOrgLogs(customerId, from, to, page.GetStartIdx(), page.GetPageSize(), true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// Cross-org privacy: don't expose the customer's end-user client IPs to the
	// reseller (the customer sees its own IPs via GET /organization/logs).
	for _, l := range logs {
		l.Ip = ""
	}
	page.SetTotal(int(total))
	page.SetItems(logs)
	common.ApiSuccess(c, page)
}

// GetMyResellerOrg — GET /api/organization/reseller/self
// Reseller-scoped org view (wallet, price group). Resolves via the reseller-
// admin link, so it works for a reseller admin who is not an OrgAccount member.
func GetMyResellerOrg(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	month, err := model.DistributorMonthSummary(reseller.Id, common.GetTimestamp())
	if err != nil {
		common.SysError(fmt.Sprintf("distributor month unavailable (%T)", err))
	}
	catalog, floors, _, catalogErr := customerOfferCatalog(reseller, reseller.PriceGroup)
	if catalogErr != nil {
		common.SysError("distributor catalog lookup failed: " + catalogErr.Error())
		catalog = []string{}
	}
	canViewEarnings := reseller.ParentResellerId == 0 || reseller.DirectPayEnabled
	if !canViewEarnings && month != nil {
		canViewEarnings = month.Commission != 0 || month.Fees != 0
	}
	if !canViewEarnings {
		var count int64
		if err := model.DB.Model(&model.ResellerSettlementItem{}).Where("reseller_org_id = ?", reseller.Id).Limit(1).Count(&count).Error; err == nil {
			canViewEarnings = count > 0
		}
	}
	common.ApiSuccess(c, gin.H{
		"retail_floors":      floors,
		"catalog":            catalog,
		"id":                 reseller.Id,
		"parent_reseller_id": reseller.ParentResellerId,
		"paid_credit":        reseller.DirectQuota,
		"direct_wallet":      reseller.DirectWallet,
		"grant_quota":        reseller.GrantBalance(),
		"wallet_source":      reseller.DistributorFundingSource(),
		"pending_models":     reseller.PendingModelRates(),
		"pending_percent":    reseller.PendingPercent,
		"parent_paused":      reseller.ParentPaused,
		"config_version":     reseller.ConfigVersion,
		"month":              month,
		"can_view_earnings":  canViewEarnings,
		"model_scope":        reseller.ModelScope,
		"name":               reseller.Name,
		"type":               reseller.Type,
		"status":             reseller.Status,
		"wallet_quota":       reseller.SpendingBalance(),
		"price_group":        reseller.PriceGroup,
		"wholesale_ratio":    reseller.WholesaleRatio,
		"wholesale_ratios":   model.ParseWholesaleRatios(reseller.WholesaleRatios),
		// Whether the platform lets this distributor open customers that top
		// up their own wallet.
		"direct_pay_enabled":              reseller.DirectPayEnabled,
		"is_owner":                        reseller.OwnerUserId == c.GetInt("id"),
		"low_balance_threshold":           model.GetOrgLowBalanceThreshold(reseller.Id),
		"effective_low_balance_threshold": model.EffectiveOrgLowBalanceThreshold(reseller.Id),
	})
}

// UpdateMyResellerLowBalanceThreshold — PUT /api/reseller/low-balance-threshold {threshold}
func UpdateMyResellerLowBalanceThreshold(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		Threshold int `json:"threshold"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.SetOrgLowBalanceThreshold(reseller.Id, req.Threshold); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	service.ResetOrgLowBalanceAlert(reseller.Id)
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "org.low_balance_threshold", fmt.Sprintf("org:%d", reseller.Id), fmt.Sprintf("threshold=%d", req.Threshold))
	common.ApiSuccess(c, gin.H{
		"low_balance_threshold":           model.GetOrgLowBalanceThreshold(reseller.Id),
		"effective_low_balance_threshold": model.EffectiveOrgLowBalanceThreshold(reseller.Id),
	})
}

// ratioAtMost2Decimals reports whether a discount ratio has at most two decimal
// places (e.g. 0.85 ok, 0.855 not), tolerating float representation noise.
func ratioAtMost2Decimals(r float64) bool {
	scaled := r * 100
	return math.Abs(scaled-math.Round(scaled)) < 1e-6
}

// GetMyResellerAudit — GET /api/reseller/audit
// The reseller's own audit trail: every operation its admins performed on its
// customers (create / allocate / revoke / pricing / models / invite / brand …),
// recorded under the reseller org id. Read-only, paginated, newest first.
func GetMyResellerAudit(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	page := common.GetPageQuery(c)
	rows, total, err := model.ListOrgAuditLogs(reseller.Id, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}

// GetMyResellerBrand — GET /api/reseller/brand
// The reseller's white-label brand shown to its downstream customers.
func GetMyResellerBrand(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	common.ApiSuccess(c, gin.H{
		"brand_name": reseller.BrandName,
		"brand_logo": reseller.BrandLogo,
	})
}

// SetMyResellerBrand — PUT /api/reseller/brand
// Self-service: the reseller sets the name+logo its customers see in place of
// the platform brand. Empty values clear the override (fall back to platform).
func SetMyResellerBrand(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		BrandName string `json:"brand_name"`
		BrandLogo string `json:"brand_logo"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	name := strings.TrimSpace(req.BrandName)
	logo := strings.TrimSpace(req.BrandLogo)
	if len([]rune(name)) > 64 {
		common.ApiErrorMsg(c, "品牌名称过长（最多 64 字）")
		return
	}
	// Logo is rendered as an <img src>; only allow web or inline-image sources
	// so a customer page can't be pointed at an arbitrary scheme.
	if logo != "" {
		if len(logo) > 8192 {
			common.ApiErrorMsg(c, "品牌 Logo 地址过长")
			return
		}
		if !strings.HasPrefix(logo, "https://") &&
			!strings.HasPrefix(logo, "http://") &&
			!strings.HasPrefix(logo, "data:image/") {
			common.ApiErrorMsg(c, "品牌 Logo 必须是 http(s) 链接或图片数据")
			return
		}
	}
	if err := model.UpdateOrganizationFields(reseller.Id, map[string]interface{}{
		"brand_name": name,
		"brand_logo": logo,
	}); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "reseller.brand", fmt.Sprintf("org:%d", reseller.Id), name)
	common.ApiSuccess(c, gin.H{"brand_name": name, "brand_logo": logo})
}

// maxResellerPurchaseQuota bounds a single self-service credit purchase, so a
// mistyped amount can't request an absurd wallet movement (the user's personal
// balance already caps what actually clears).
const maxResellerPurchaseQuota = 100_000_000

// GetMyResellerWallet — GET /api/reseller/wallet
// Returns the reseller's wallet, its wholesale ratio, and the caller's personal
// balance so the top-up dialog can show "cost = credit × ratio".
func GetMyResellerWallet(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	personal, err := model.GetUserQuota(c.GetInt("id"), false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{
		"wallet_quota":    reseller.SpendingBalance(),
		"wholesale_ratio": reseller.EffectiveWholesaleRatio(),
		"personal_quota":  personal,
	})
}

// PurchaseMyResellerCredit — POST /api/reseller/wallet/purchase
// Self-service: buy wallet credit at the reseller's wholesale ratio, paid from
// the caller's personal balance. This is what unblocks a $0 reseller wallet.
func PurchaseMyResellerCredit(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		Request string `json:"request_id"`
		Quota   int    `json:"quota"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	if req.Quota <= 0 {
		common.ApiErrorMsg(c, "购买额度必须为正")
		return
	}
	if req.Quota > maxResellerPurchaseQuota {
		common.ApiErrorMsg(c, "单次购买额度超过上限")
		return
	}
	// A balance under a refund request is frozen: it cannot be moved into the
	// distributor wallet while the refund is being paid out.
	if locked, lockErr := model.HasActiveRefundRequest(c.GetInt("id")); lockErr != nil || locked {
		common.ApiErrorMsg(c, "您有进行中的退款申请，暂时不能购买分销商额度")
		return
	}
	// Route-2: the reseller tops up its cost balance 1:1 (personal quota spent =
	// credit bought). The wholesale discount is no longer realized at top-up — it
	// is applied per call, per model, against the reseller wallet (see
	// service/org_funding.go). ratio-at-purchase is gone.
	cost := req.Quota
	if reseller.ParentResellerId > 0 {
		applied, err := model.PurchaseChildCredit(reseller.ParentResellerId, reseller.Id, c.GetInt("id"), cost, req.Request)
		if err != nil {
			distributorFailure(c, err)
			return
		}
		if applied {
			model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "wallet.purchase", fmt.Sprintf("org:%d", reseller.Id), fmt.Sprintf("credit=%d cost=%d", cost, cost))
		}
		common.ApiSuccess(c, gin.H{"quota": cost, "cost": cost})
		return
	}
	tradeNo := "rspur-" + common.GetUUID()
	if err := model.PurchaseResellerCredit(reseller.Id, c.GetInt("id"), req.Quota, cost, tradeNo, "reseller wallet purchase"); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	model.RecordOrgAudit(reseller.Id, c.GetInt("id"), "wallet.purchase", fmt.Sprintf("trade:%s", tradeNo), fmt.Sprintf("credit=%d cost=%d", req.Quota, cost))
	// The console refetches the wallet after this call, so return only the
	// purchase result — not an in-memory-derived (possibly stale) balance.
	common.ApiSuccess(c, gin.H{"quota": req.Quota, "cost": cost})
}

// ListMyResellerLedger — GET /api/organization/reseller/ledger
func ListMyResellerLedger(c *gin.Context) {
	reseller, ok := callerReseller(c)
	if !ok {
		return
	}
	page := common.GetPageQuery(c)
	rows, total, err := model.ListOrgLedger(reseller.Id, page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}
