package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A reseller admin holds no OrgAccount, yet its own keys must be reseller
// traffic on the hot path: the payer record points at the reseller org itself
// (routing + offerable-model cap), and a suspended or removed admin loses it.
func TestOrgPayerInfoForResellerAdmin(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 0)
	stored, err := MarshalAllowedModels([]string{"claude-opus-4-8"})
	require.NoError(t, err)
	require.NoError(t, SetOrgAllowedModels(reseller.Id, stored))
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: 7100, ResellerOrgId: reseller.Id, Status: OrgStatusActive}).Error)
	InvalidateOrgPayerCache(7100)

	info, err := GetOrgPayerInfo(7100)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, reseller.Id, info.OrgId)
	assert.Equal(t, OrgTypeReseller, info.OrgType)
	assert.Equal(t, reseller.Id, info.ResellerOrgId, "own keys route as this reseller's traffic")
	assert.True(t, info.AllowedModels["claude-opus-4-8"], "capped by the reseller's offerable models")
	assert.False(t, info.AllowedModels["gpt-4o"])

	require.NoError(t, SetResellerAdminStatus(reseller.Id, 7100, OrgStatusSuspended))
	info, err = GetOrgPayerInfo(7100)
	require.NoError(t, err)
	assert.Nil(t, info, "a suspended admin link carries no payer record")

	// An unrelated user still has no payer.
	info, err = GetOrgPayerInfo(7199)
	require.NoError(t, err)
	assert.Nil(t, info)
}

// A key bound to the RESELLER org's own workspace bills the reseller wallet at
// the reseller's wholesale price: the billing info carries the org type and the
// reseller's own wholesale map, with no second (customer-style) debit target.
func TestGetWorkspaceBillingInfoForResellerOwnKey(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 1000)
	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]interface{}{
		"wholesale_ratios": `{"claude-opus-4-8":0.8}`,
	}))
	ws := &Workspace{OrgId: reseller.Id, Name: "Default"}
	require.NoError(t, CreateWorkspace(ws))
	require.NoError(t, BindTokenToWorkspace(reseller.Id, ws.Id, 7301))

	info, err := GetWorkspaceBillingInfo(7301)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, OrgTypeReseller, info.OrgType)
	assert.Equal(t, reseller.Id, info.OrgId)
	assert.Zero(t, info.ResellerOrgId, "the reseller's own call has no separate reseller debit")
	assert.Equal(t, 0.8, WholesaleRatioFor("claude-opus-4-8", ParseRetailDiscounts(info.WholesaleRatios)))
	assert.Equal(t, 1.0, WholesaleRatioFor("gpt-4o", ParseRetailDiscounts(info.WholesaleRatios)), "unmatched model = full standard")
}

// Reseller parties consume only through organization keys: their personal
// (unbound) keys are disabled, org-bound keys untouched, and the startup sweep
// covers every kind of party while leaving ordinary users alone.
func TestDisablePersonalTokensForResellerParties(t *testing.T) {
	migrateOrgTables(t)
	require.NoError(t, DB.AutoMigrate(&Token{}))
	DB.Exec("DELETE FROM tokens")
	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 0)
	customer := mustCreateOrg(t, "customer", OrgTypeEnterprise, 0)
	enterprise := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	require.NoError(t, DB.Create(&ResellerCustomerLink{ResellerOrgId: reseller.Id, CustomerOrgId: customer.Id}).Error)
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: 7401, ResellerOrgId: reseller.Id, Status: OrgStatusActive}).Error)
	require.NoError(t, DB.Create(&OrgAccount{OrgId: customer.Id, UserId: 7402, Role: OrgRoleOwner, Relation: OrgRelationCustomer, Status: OrgStatusActive}).Error)
	require.NoError(t, DB.Create(&OrgAccount{OrgId: enterprise.Id, UserId: 7403, Role: OrgRoleOwner, Relation: OrgRelationMember, Status: OrgStatusActive}).Error)

	ws := &Workspace{OrgId: reseller.Id, Name: "Default"}
	require.NoError(t, CreateWorkspace(ws))
	mk := func(userId int, key string) *Token {
		tok := &Token{UserId: userId, Name: key, Key: key, Status: common.TokenStatusEnabled}
		require.NoError(t, DB.Create(tok).Error)
		return tok
	}
	adminPersonal := mk(7401, "admin-personal")
	adminOrgKey := mk(7401, "admin-org")
	require.NoError(t, BindTokenToWorkspace(reseller.Id, ws.Id, adminOrgKey.Id))
	customerPersonal := mk(7402, "customer-personal")
	enterprisePersonal := mk(7403, "enterprise-personal")

	n, err := DisablePersonalTokens(7401)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	n, err = DisablePersonalTokens(7401)
	require.NoError(t, err)
	assert.Zero(t, n, "idempotent")

	require.NoError(t, DisableResellerPartiesPersonalTokens())

	status := func(id int) int {
		var tok Token
		require.NoError(t, DB.First(&tok, id).Error)
		return tok.Status
	}
	assert.Equal(t, common.TokenStatusDisabled, status(adminPersonal.Id), "reseller admin personal key disabled")
	assert.Equal(t, common.TokenStatusEnabled, status(adminOrgKey.Id), "reseller org key untouched")
	assert.Equal(t, common.TokenStatusDisabled, status(customerPersonal.Id), "customer user personal key disabled")
	assert.Equal(t, common.TokenStatusEnabled, status(enterprisePersonal.Id), "enterprise member is not a reseller party")
}

// The reseller console must show the reseller's OWN key traffic alongside its
// customers': call records include tokens bound to the reseller org (paid
// overlay = wholesale), and the usage report counts rows billed to the reseller
// org itself — whether tagged with reseller_org_id or only with org_id.
func TestResellerConsoleIncludesOwnKeyTraffic(t *testing.T) {
	migrateOrgTables(t)
	require.NoError(t, DB.AutoMigrate(&Log{}, &OrgUsageDaily{}))
	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 1000)
	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]interface{}{
		"wholesale_ratios": `{"claude-opus-4-8":0.8}`,
	}))
	customer, err := CreateResellerCustomer(reseller.Id, "customer-one", "retail", "", 400, 1)
	require.NoError(t, err)

	ownWs := &Workspace{OrgId: reseller.Id, Name: "Default"}
	require.NoError(t, CreateWorkspace(ownWs))
	custWs := &Workspace{OrgId: customer.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(custWs))
	require.NoError(t, BindTokenToWorkspace(reseller.Id, ownWs.Id, 7501))
	require.NoError(t, BindTokenToWorkspace(customer.Id, custWs.Id, 7502))

	// Each row carries the ratios it was billed with. The customer's rows were
	// billed at a 0.9 discount and a 0.7 wholesale; the settings have since
	// moved to 0.5 and 0.8, which must not rewrite them.
	require.NoError(t, UpdateOrganizationFields(customer.Id, map[string]interface{}{
		"retail_discounts": `{"claude-opus-4-8":0.5}`,
	}))
	now := common.GetTimestamp()
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7601, Type: LogTypeConsume, TokenId: 7501, ModelName: "claude-opus-4-8", Quota: 1000, CreatedAt: now,
		Other: `{"org_discount_ratio":0.8,"org_charged_quota":800}`}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7602, Type: LogTypeConsume, TokenId: 7502, ModelName: "claude-opus-4-8", Quota: 500, CreatedAt: now,
		Other: `{"org_discount_ratio":0.9,"org_charged_quota":450,"admin_info":{"org_wholesale_ratio":0.7,"org_cost_quota":350}}`}).Error)

	logs, total, err := ListResellerLogs(reseller.Id, now-10, now+10, 0, 50)
	require.NoError(t, err)
	assert.EqualValues(t, 2, total)
	byToken := map[int]*Log{}
	for _, l := range logs {
		byToken[l.TokenId] = l
	}
	require.Contains(t, byToken, 7501, "the reseller's own key row is listed")
	assert.Equal(t, "reseller", byToken[7501].CustomerName)
	assert.Equal(t, 0.8, byToken[7501].RetailRatio, "own row's paid overlay is the wholesale ratio")
	assert.Equal(t, 800, byToken[7501].RetailQuota)
	assert.Zero(t, byToken[7501].CostQuota, "an own row is a single debit: no separate cost")
	assert.Equal(t, "customer-one", byToken[7502].CustomerName)
	assert.Equal(t, 0.9, byToken[7502].RetailRatio, "the discount the row was billed with, not today's 0.5")
	assert.Equal(t, 450, byToken[7502].RetailQuota)
	assert.Equal(t, 0.7, byToken[7502].CostRatio, "the wholesale the row was billed with, not today's 0.8")
	assert.Equal(t, 350, byToken[7502].CostQuota)

	// Rows that recorded nothing: a text row was billed without a discount; a
	// task row from before tasks recorded theirs reads today's settings; either
	// takes today's wholesale as the reseller's cost.
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7602, Type: LogTypeConsume, TokenId: 7502, ModelName: "claude-opus-4-8", Quota: 200, CreatedAt: now + 1}).Error)
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7602, Type: LogTypeConsume, TokenId: 7502, ModelName: "claude-opus-4-8", Quota: 100, CreatedAt: now + 2,
		Other: `{"is_task":true}`}).Error)
	reseen, _, err := ListOrgLogs(customer.Id, now-10, now+10, 0, 50, true)
	require.NoError(t, err)
	require.Len(t, reseen, 3)
	assert.Equal(t, []float64{0.5, 0, 0.9}, []float64{reseen[0].RetailRatio, reseen[1].RetailRatio, reseen[2].RetailRatio})
	assert.Equal(t, []int{80, 160, 350}, []int{reseen[0].CostQuota, reseen[1].CostQuota, reseen[2].CostQuota})

	// The customer reads its own records without the reseller's cost, in the
	// columns or in the row's metadata.
	own, _, err := ListOrgLogs(customer.Id, now-10, now+10, 0, 50, false)
	require.NoError(t, err)
	require.Len(t, own, 3)
	for _, l := range own {
		assert.Zero(t, l.CostQuota)
		assert.Zero(t, l.CostRatio)
		assert.NotContains(t, l.Other, "wholesale")
		assert.NotContains(t, l.Other, "org_cost_quota")
	}
	assert.Equal(t, 450, own[2].RetailQuota, "it still sees what it paid")
	for _, l := range reseen {
		assert.NotContains(t, l.Other, "wholesale", "the reseller reads the cost from the columns only")
	}

	// A task adjustment records the difference of rounded totals, not the
	// rounded price of the difference. Preserve that amount and its rates.
	require.NoError(t, LOG_DB.Create(&Log{UserId: 7602, Type: LogTypeConsume, TokenId: 7502, ModelName: "claude-opus-4-8", Quota: 1, CreatedAt: now + 3,
		Other: `{"is_task":true,"org_discount_ratio":1.5,"org_charged_quota":1,"admin_info":{"org_wholesale_ratio":1.2,"org_cost_quota":1}}`}).Error)
	marked, _, err := ListOrgLogs(customer.Id, now+3, now+10, 0, 50, true)
	require.NoError(t, err)
	require.Len(t, marked, 1)
	assert.Equal(t, 1.5, marked[0].RetailRatio)
	assert.Equal(t, 1, marked[0].RetailQuota)
	assert.Equal(t, 1.2, marked[0].CostRatio)
	assert.Equal(t, 1, marked[0].CostQuota)

	// Rollup: an own-key row written before own calls were tagged (reseller_org_id
	// 0, org_id = reseller) and one written after (tagged) both count once.
	require.NoError(t, RecordOrgUsageDaily(now, reseller.Id, ownWs.Id, 0, 7601, "claude-opus-4-8", 1000, 800, 0, 0, 10, 20))
	require.NoError(t, RecordOrgUsageDaily(now, reseller.Id, ownWs.Id, reseller.Id, 7601, "deepseek-v4-pro", 300, 300, 300, 0, 5, 5))
	require.NoError(t, RecordOrgUsageDaily(now, customer.Id, custWs.Id, reseller.Id, 7602, "claude-opus-4-8", 500, 500, 400, 0, 7, 7))
	report, err := GetResellerUsageFromDaily(reseller.Id, now-10, now+10)
	require.NoError(t, err)
	assert.EqualValues(t, 3, report.TotalRequests)
	assert.EqualValues(t, 1800, report.TotalQuota, "own (1000+300) + customer (500) standard")
	// Own rows pay their own cost: the untagged legacy row (cost 0, charged 800)
	// reads as cost 800; margin on own rows is always zero.
	assert.EqualValues(t, 1500, report.TotalCostQuota, "own 800 + own 300 + customer wholesale 400")
	assert.EqualValues(t, 1600, report.TotalRetailQuota, "own rows charged == cost (800+300) + customer retail 500")
}

// The admin user list shows each user's organization ties: distributor
// admin of a reseller org, member of a customer org (with its distributor),
// or member of an enterprise org; a user may hold two; others are absent.
func TestUserOrgRelations(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "Rel Reseller", OrgTypeReseller, 0)
	cust, err := CreateResellerCustomer(reseller.Id, "Rel Customer", "retail", "", 100, 1)
	require.NoError(t, err)
	enterprise := mustCreateOrg(t, "Rel Enterprise", OrgTypeEnterprise, 0)
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: 8101, ResellerOrgId: reseller.Id, Status: OrgStatusActive}).Error)
	require.NoError(t, DB.Create(&OrgAccount{OrgId: cust.Id, UserId: 8102, Relation: OrgRelationCustomer, Role: OrgRoleAdmin, Status: OrgStatusActive}).Error)
	require.NoError(t, DB.Create(&OrgAccount{OrgId: enterprise.Id, UserId: 8103, Relation: OrgRelationMember, Role: OrgRoleOwner, Status: OrgStatusActive}).Error)
	// Dual role: distributor admin who is also an enterprise member.
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: 8103, ResellerOrgId: reseller.Id, Status: OrgStatusActive}).Error)

	require.NoError(t, DB.Model(&Organization{}).Where("id = ?", cust.Id).Update("wallet_quota", 4200).Error)

	rels, err := UserOrgRelations([]int{8101, 8102, 8103, 8104})
	require.NoError(t, err)

	require.Len(t, rels[8101], 1)
	assert.Equal(t, "reseller_admin", rels[8101][0].Kind)
	assert.Equal(t, "Rel Reseller", rels[8101][0].OrgName)

	require.Len(t, rels[8102], 1)
	assert.Equal(t, "customer", rels[8102][0].Kind)
	assert.Equal(t, "Rel Customer", rels[8102][0].OrgName)
	assert.Equal(t, "admin", rels[8102][0].Role)
	assert.Equal(t, reseller.Id, rels[8102][0].ResellerOrgId)
	assert.Equal(t, "Rel Reseller", rels[8102][0].ResellerOrgName)
	require.NotNil(t, rels[8102][0].WalletQuota, "a member's calls are paid from the organization's wallet")
	assert.Equal(t, 4200, *rels[8102][0].WalletQuota)
	assert.Nil(t, rels[8101][0].WalletQuota, "a distributor admin is not an account of the organization")

	require.Len(t, rels[8103], 2, "distributor admin + enterprise member")
	kinds := []string{rels[8103][0].Kind, rels[8103][1].Kind}
	assert.ElementsMatch(t, []string{"reseller_admin", "member"}, kinds)

	_, has := rels[8104]
	assert.False(t, has, "a user without ties is absent")
}
