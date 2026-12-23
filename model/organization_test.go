package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// migrateOrgTables makes the org schema available on the shared in-memory
// test DB (TestMain lives in task_cas_test.go).
func migrateOrgTables(t *testing.T) {
	t.Helper()
	require.NoError(t, DB.AutoMigrate(
		&Organization{}, &OrgAccount{}, &CreditLedger{}, &Workspace{}, &WorkspaceToken{}, &OrgChannel{},
		&OrgApplication{}, &OrgInvitation{}, &OrgSsoDomain{}, &OrgAuditLog{}, &ResellerCustomerLink{},
		&ResellerAdmin{}, &OrgTopUp{}, &OrgUsageDaily{}, &ResellerSettlementAdjustment{},
	))
	// isolate between tests
	DB.Exec("DELETE FROM organizations")
	DB.Exec("DELETE FROM org_usage_daily")
	DB.Exec("DELETE FROM org_accounts")
	DB.Exec("DELETE FROM credit_ledgers")
	DB.Exec("DELETE FROM workspaces")
	DB.Exec("DELETE FROM workspace_tokens")
	DB.Exec("DELETE FROM org_applications")
	DB.Exec("DELETE FROM org_invitations")
	DB.Exec("DELETE FROM org_sso_domains")
	DB.Exec("DELETE FROM org_audit_logs")
	DB.Exec("DELETE FROM reseller_customer_links")
	DB.Exec("DELETE FROM reseller_admins")
	DB.Exec("DELETE FROM org_top_ups")
	DB.Exec("DELETE FROM reseller_settlement_adjustments")
}

// The audit trail is append-only, scoped per org, and returned newest-first.
func TestOrgAuditLog(t *testing.T) {
	migrateOrgTables(t)
	orgA := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	orgB := mustCreateOrg(t, "other", OrgTypeEnterprise, 0)

	RecordOrgAudit(orgA.Id, 1, "workspace.create", "workspace:1", "prod")
	RecordOrgAudit(orgA.Id, 2, "credit.allocate", "org:999999", "quota=100")
	RecordOrgAudit(orgB.Id, 3, "org.update", "org:2", "name=x")
	RecordOrgAudit(0, 1, "ignored", "", "") // invalid org id → no row

	rows, total, err := ListOrgAuditLogs(orgA.Id, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total, "only orgA's rows, invalid ignored")
	require.Len(t, rows, 2)
	assert.Equal(t, "credit.allocate", rows[0].Action, "newest first")
	assert.Equal(t, "workspace.create", rows[1].Action)
	assert.Empty(t, rows[0].TargetName, "a target that is gone keeps its bare id")

	// A row names the organization, member or workspace it points at.
	ws := &Workspace{OrgId: orgA.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(ws))
	RecordOrgAudit(orgA.Id, 1, "credit.allocate", fmt.Sprintf("org:%d", orgB.Id), "quota=100")
	RecordOrgAudit(orgA.Id, 1, "workspace.update", fmt.Sprintf("workspace:%d", ws.Id), "")
	RecordOrgAudit(orgA.Id, 1, "sso.domain.add", "example.com", "provider=github")
	rows, _, err = ListOrgAuditLogs(orgA.Id, 0, 3)
	require.NoError(t, err)
	require.Len(t, rows, 3)
	assert.Equal(t, []string{"", "prod", "other"}, []string{rows[0].TargetName, rows[1].TargetName, rows[2].TargetName})

	// Another org's trail is isolated.
	rowsB, totalB, err := ListOrgAuditLogs(orgB.Id, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, int64(1), totalB)
	require.Len(t, rowsB, 1)
	assert.Equal(t, "org.update", rowsB[0].Action)
}

func mustCreateOrg(t *testing.T, name, typ string, wallet int) *Organization {
	t.Helper()
	org := &Organization{Name: name, Type: typ, OwnerUserId: 1}
	require.NoError(t, CreateOrganization(org))
	if wallet > 0 && typ == OrgTypeReseller {
		// Existing organization tests exercise the original wallet.
		require.NoError(t, DB.Model(org).Update("wallet_quota", wallet).Error)
		require.NoError(t, insertLedger(DB, 0, org.Id, wallet, 1, LedgerTypePurchase, "test-credit", "seed"))
	} else if wallet > 0 {
		require.NoError(t, PlatformCreditOrg(org.Id, wallet, 1, "test-credit", "seed"))
	}
	fresh, err := GetOrganizationById(org.Id)
	require.NoError(t, err)
	return fresh
}

// The org wallet is the payer for consolidated billing: reserves must be
// atomic and an insufficient balance must never mutate anything.
func TestOrgWalletReserve(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 100)

	ok, err := TryReserveOrgQuota(org.Id, 60)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = TryReserveOrgQuota(org.Id, 41) // only 40 left
	require.NoError(t, err)
	assert.False(t, ok, "insufficient balance must not reserve")

	fresh, _ := GetOrganizationById(org.Id)
	assert.Equal(t, 40, fresh.WalletQuota, "failed reserve must not change the wallet")

	// A suspended org must not reserve even with balance.
	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]interface{}{"status": OrgStatusSuspended}))
	ok, err = TryReserveOrgQuota(org.Id, 1)
	require.NoError(t, err)
	assert.False(t, ok)

	// Negative amounts are rejected outright.
	_, err = TryReserveOrgQuota(org.Id, -5)
	require.Error(t, err)
}

// Budgets gate reserves hard, record settle-overshoot unconditionally, and
// roll over between periods.
func TestOrgAccountBudget(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	require.NoError(t, AttachOrgAccount(&OrgAccount{
		OrgId: org.Id, UserId: 42, Relation: OrgRelationMember, Role: OrgRoleMember, MonthlyBudget: 100,
	}))

	ok, err := AddOrgAccountSpend(org.Id, 42, 80, true)
	require.NoError(t, err)
	assert.True(t, ok)

	ok, err = AddOrgAccountSpend(org.Id, 42, 30, true) // 80+30 > 100
	require.NoError(t, err)
	assert.False(t, ok, "budget must gate the reserve path")

	// Settle overshoot records past the budget instead of dropping the debt.
	ok, err = AddOrgAccountSpend(org.Id, 42, 30, false)
	require.NoError(t, err)
	assert.True(t, ok)

	var acc OrgAccount
	require.NoError(t, DB.Where("org_id = ? AND user_id = ?", org.Id, 42).First(&acc).Error)
	assert.Equal(t, 110, acc.PeriodSpend)

	// Refund path floors at zero.
	require.NoError(t, ReduceOrgAccountSpend(org.Id, 42, 500))
	require.NoError(t, DB.Where("org_id = ? AND user_id = ?", org.Id, 42).First(&acc).Error)
	assert.Equal(t, 0, acc.PeriodSpend)

	// Period rollover resets the counter and re-opens the budget.
	require.NoError(t, DB.Model(&OrgAccount{}).Where("user_id = ?", 42).
		Updates(map[string]interface{}{"period_key": "200001", "period_spend": 999}).Error)
	ok, err = AddOrgAccountSpend(org.Id, 42, 10, true)
	require.NoError(t, err)
	assert.True(t, ok, "a new period must reset the counter")
	require.NoError(t, DB.Where("org_id = ? AND user_id = ?", org.Id, 42).First(&acc).Error)
	assert.Equal(t, 10, acc.PeriodSpend)
}

// Ledger transfers are all-or-nothing and bounded by the source's unconsumed
// balance; every movement appends exactly one ledger row.
func TestTransferOrgCredit(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 100)
	customer := mustCreateOrg(t, "customer", OrgTypeEnterprise, 0)

	require.NoError(t, TransferOrgCredit(reseller.Id, customer.Id, 60, 1, LedgerTypeAllocate, ""))
	// The ledger row carries both counterpart names for the consoles.
	rows, total, lErr := ListOrgLedger(reseller.Id, 0, 10)
	require.NoError(t, lErr)
	require.GreaterOrEqual(t, total, int64(1))
	// Newest first: the allocation just made (the initial wallet credit from
	// mustCreateOrg is the older purchase row).
	assert.Equal(t, LedgerTypeAllocate, rows[0].Type)
	assert.Equal(t, "reseller", rows[0].FromOrgName)
	assert.Equal(t, "customer", rows[0].ToOrgName)
	r, _ := GetOrganizationById(reseller.Id)
	c, _ := GetOrganizationById(customer.Id)
	assert.Equal(t, 40, r.WalletQuota)
	assert.Equal(t, 60, c.WalletQuota)

	// Over-allocation fails atomically: neither wallet changes.
	err := TransferOrgCredit(reseller.Id, customer.Id, 41, 1, LedgerTypeAllocate, "")
	require.Error(t, err)
	r, _ = GetOrganizationById(reseller.Id)
	c, _ = GetOrganizationById(customer.Id)
	assert.Equal(t, 40, r.WalletQuota)
	assert.Equal(t, 60, c.WalletQuota)

	// Revoke is bounded by the target's unconsumed balance.
	err = TransferOrgCredit(customer.Id, reseller.Id, 61, 1, LedgerTypeRevoke, "")
	require.Error(t, err, "revoke may only reclaim unconsumed balance")
	require.NoError(t, TransferOrgCredit(customer.Id, reseller.Id, 60, 1, LedgerTypeRevoke, ""))

	// Guards.
	require.Error(t, TransferOrgCredit(reseller.Id, reseller.Id, 1, 1, LedgerTypeAllocate, ""))
	require.Error(t, TransferOrgCredit(reseller.Id, customer.Id, 0, 1, LedgerTypeAllocate, ""))
	require.Error(t, TransferOrgCredit(reseller.Id, customer.Id, 1, 1, "consume", ""))

	var count int64
	DB.Model(&CreditLedger{}).Count(&count)
	assert.Equal(t, int64(3), count, "seed purchase + allocate + revoke")
}

// UNIQUE(user_id): one account has exactly one payer, ever.
func TestOrgAccountUniquePayer(t *testing.T) {
	migrateOrgTables(t)
	a := mustCreateOrg(t, "org-a", OrgTypeEnterprise, 0)
	b := mustCreateOrg(t, "org-b", OrgTypeReseller, 0)

	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: a.Id, UserId: 7, Relation: OrgRelationMember, Role: OrgRoleMember}))
	err := AttachOrgAccount(&OrgAccount{OrgId: b.Id, UserId: 7, Relation: OrgRelationCustomer, Role: OrgRoleMember})
	require.Error(t, err, "a second payer for the same user must be rejected by the schema")

	// Payer resolution reflects attach/detach through cache invalidation.
	info, err := GetOrgPayerInfo(7)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, a.Id, info.OrgId)

	require.NoError(t, DetachOrgAccount(a.Id, 7))
	info, err = GetOrgPayerInfo(7)
	require.NoError(t, err)
	assert.Nil(t, info, "detached user pays for itself again")
}

// Workspace budgets mirror member budgets and bind tokens uniquely.
func TestWorkspaceBudgetAndBinding(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	ws := &Workspace{OrgId: org.Id, Name: "prod", MonthlyBudget: 50}
	require.NoError(t, CreateWorkspace(ws))

	ok, err := AddWorkspaceSpend(ws.Id, 50, true)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = AddWorkspaceSpend(ws.Id, 1, true)
	require.NoError(t, err)
	assert.False(t, ok, "workspace budget must gate")

	// Unbound tokens (workspaceId 0) are a no-op gate.
	ok, err = AddWorkspaceSpend(0, 100, true)
	require.NoError(t, err)
	assert.True(t, ok)

	// Token binding is unique; rebinding moves the token.
	require.NoError(t, BindTokenToWorkspace(org.Id, ws.Id, 900))
	ws2 := &Workspace{OrgId: org.Id, Name: "staging"}
	require.NoError(t, CreateWorkspace(ws2))
	require.NoError(t, BindTokenToWorkspace(org.Id, ws2.Id, 900))
	got, err := GetTokenWorkspaceId(900)
	require.NoError(t, err)
	assert.Equal(t, ws2.Id, got)

	require.NoError(t, UnbindTokenFromWorkspace(900))
	got, err = GetTokenWorkspaceId(900)
	require.NoError(t, err)
	assert.Equal(t, 0, got)
}

// Key-level billing: a request bills the org only when its TOKEN is bound to
// an org workspace; an unbound token bills personally (nil). Suspension of the
// org or workspace surfaces so the billing path can abort.
func TestGetWorkspaceBillingInfo(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 100)
	ws := &Workspace{OrgId: org.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(ws))

	// Unbound token → personal billing.
	info, err := GetWorkspaceBillingInfo(555)
	require.NoError(t, err)
	assert.Nil(t, info, "an unbound token must bill personally")

	// Bound token → org billing info.
	require.NoError(t, BindTokenToWorkspace(org.Id, ws.Id, 555))
	info, err = GetWorkspaceBillingInfo(555)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, org.Id, info.OrgId)
	assert.Equal(t, ws.Id, info.WorkspaceId)
	assert.Equal(t, OrgStatusActive, info.OrgStatus)

	// Suspending the org surfaces on the billing info (fresh status read).
	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]interface{}{"status": OrgStatusSuspended}))
	info, err = GetWorkspaceBillingInfo(555)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, OrgStatusSuspended, info.OrgStatus)

	// A deleted workspace makes the binding stale → personal billing again.
	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]interface{}{"status": OrgStatusActive}))
	require.NoError(t, DeleteWorkspace(ws.Id))
	info, err = GetWorkspaceBillingInfo(555)
	require.NoError(t, err)
	assert.Nil(t, info, "a stale binding (deleted workspace) falls back to personal")
}

// Suspending a reseller must stop every one of its customers: the billing info
// of a customer workspace token carries the owning reseller's live status, and
// reactivating the reseller lifts the block without touching the customer.
func TestGetWorkspaceBillingInfoCarriesResellerStatus(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "acme-reseller", OrgTypeReseller, 1000)
	cust, err := CreateResellerCustomer(reseller.Id, "customer-one", "retail", "", 400, 1)
	require.NoError(t, err)
	ws := &Workspace{OrgId: cust.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(ws))
	require.NoError(t, BindTokenToWorkspace(cust.Id, ws.Id, 777))

	info, err := GetWorkspaceBillingInfo(777)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, reseller.Id, info.ResellerOrgId)
	assert.Equal(t, OrgStatusActive, info.OrgStatus, "the customer itself stays active")
	assert.Equal(t, OrgStatusActive, info.ResellerOrgStatus)

	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]interface{}{"status": OrgStatusSuspended}))
	info, err = GetWorkspaceBillingInfo(777)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, OrgStatusActive, info.OrgStatus, "suspending the reseller does not rewrite the customer row")
	assert.Equal(t, OrgStatusSuspended, info.ResellerOrgStatus, "the customer's next call must see the reseller suspended")

	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]interface{}{"status": OrgStatusActive}))
	info, err = GetWorkspaceBillingInfo(777)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, OrgStatusActive, info.ResellerOrgStatus, "reactivating the reseller restores its customers")
}

// The per-seat member budget is optional: a token owner who is not a member
// of the workspace's org has no cap and is allowed.
func TestMemberSpendTolerantOfNonMember(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	ok, err := AddOrgAccountSpend(org.Id, 4242, 10, true) // no OrgAccount row
	require.NoError(t, err)
	assert.True(t, ok, "no member row ⇒ no per-seat cap ⇒ allowed")
}

// A reseller provisions and funds customer orgs; the customer relationship is
// ledger-derived and authorization is bounded to actual customers.
func TestResellerCustomers(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "acme-reseller", OrgTypeReseller, 1000)
	enterprise := mustCreateOrg(t, "not-a-reseller", OrgTypeEnterprise, 1000)

	// Only a reseller can create customers.
	_, err := CreateResellerCustomer(enterprise.Id, "cust-x", "default", "", 100, 1)
	require.Error(t, err)

	// Initial allocation is optional but never negative. Route-2: it's a
	// spending-cap grant, no longer bounded by the reseller wallet, so an
	// "over-wallet" amount succeeds.
	_, err = CreateResellerCustomer(reseller.Id, "cust-x", "retail", "", -1, 1)
	require.Error(t, err)

	// Happy path: customer org created, granted its cap, relationship established.
	cust, err := CreateResellerCustomer(reseller.Id, "customer-one", "retail", "", 400, 1)
	require.NoError(t, err)
	require.NotNil(t, cust)
	assert.Equal(t, OrgTypeEnterprise, cust.Type)
	assert.Equal(t, "retail", cust.PriceGroup)
	assert.Equal(t, 400, cust.WalletQuota, "customer granted the initial allocation cap")

	// Route-2: allocation is a free grant — the reseller wallet (its per-call cost
	// balance) is NOT debited by allocating to a customer.
	r, _ := GetOrganizationById(reseller.Id)
	assert.Equal(t, 1000, r.WalletQuota, "reseller wallet untouched by allocation")

	// The customer shows up in the reseller's customer list with net allocation.
	customers, err := ListResellerCustomers(reseller.Id)
	require.NoError(t, err)
	require.Len(t, customers, 1)
	assert.Equal(t, cust.Id, customers[0].Org.Id)
	assert.Equal(t, 400, customers[0].NetAllocated)
	assert.Zero(t, customers[0].Members)

	// The members a customer adds itself are counted for the reseller.
	for _, userId := range []int{930001, 930002} {
		require.NoError(t, DB.Create(&OrgAccount{OrgId: cust.Id, UserId: userId, Relation: OrgRelationMember, Role: OrgRoleMember, Status: OrgStatusActive}).Error)
	}
	customers, err = ListResellerCustomers(reseller.Id)
	require.NoError(t, err)
	assert.Equal(t, 2, customers[0].Members)

	// Authorization: the reseller's own customer is authorized; a stranger org
	// (the enterprise it never allocated to) is not.
	ok, err := IsResellerCustomer(reseller.Id, cust.Id)
	require.NoError(t, err)
	assert.True(t, ok)
	ok, err = IsResellerCustomer(reseller.Id, enterprise.Id)
	require.NoError(t, err)
	assert.False(t, ok, "an org the reseller never allocated to is not its customer")
}

// SSO JIT provisioning attaches a user to the org mapped to its email domain,
// but must never move an existing payer or claim an inactive org.
func TestAutoProvisionOrgMembership(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)

	// Domain normalization accepts "@Domain " / rejects non-domains.
	assert.Equal(t, "acme.com", NormalizeSsoDomain("  @Acme.com "))
	assert.Equal(t, "", NormalizeSsoDomain("notadomain"))
	assert.Equal(t, "", NormalizeSsoDomain("has space.com"))

	_, err := AddOrgSsoDomain(org.Id, "acme.com", "oidc")
	require.NoError(t, err)
	// UNIQUE(domain): a domain provisions exactly one org.
	_, err = AddOrgSsoDomain(org.Id, "acme.com", "oidc")
	require.Error(t, err)
	// Provider is mandatory.
	_, err = AddOrgSsoDomain(org.Id, "other.com", "")
	require.Error(t, err)

	// A matching domain from the WRONG provider must NOT provision (self-
	// asserted email via public GitHub can't hijack the org's billing).
	imposter := &User{Id: 90000, Username: "imposter", Email: "imposter@acme.com"}
	joined, err := AutoProvisionOrgMembership(imposter, "github")
	require.NoError(t, err)
	assert.False(t, joined, "provider mismatch must not provision")
	acc0, _ := GetOrgAccountByUser(imposter.Id)
	assert.Nil(t, acc0)

	// Matching domain AND provider → attached as a plain member.
	alice := &User{Id: 90001, Username: "alice", Email: "alice@acme.com"}
	joined, err = AutoProvisionOrgMembership(alice, "oidc")
	require.NoError(t, err)
	assert.True(t, joined)
	acc, err := GetOrgAccountByUser(alice.Id)
	require.NoError(t, err)
	require.NotNil(t, acc)
	assert.Equal(t, org.Id, acc.OrgId)
	assert.Equal(t, OrgRoleMember, acc.Role)

	// Idempotent: a second login does not re-attach.
	joined, err = AutoProvisionOrgMembership(alice, "oidc")
	require.NoError(t, err)
	assert.False(t, joined)

	// Unmapped domain → no membership.
	bob := &User{Id: 90002, Username: "bob", Email: "bob@other.com"}
	joined, err = AutoProvisionOrgMembership(bob, "oidc")
	require.NoError(t, err)
	assert.False(t, joined)
	acc, _ = GetOrgAccountByUser(bob.Id)
	assert.Nil(t, acc)

	// An existing payer is never moved by a domain match (acme.com still maps
	// to org, but carol already belongs to another org).
	other := mustCreateOrg(t, "other", OrgTypeReseller, 0)
	carol := &User{Id: 90003, Username: "carol", Email: "carol@acme.com"}
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: other.Id, UserId: carol.Id, Relation: OrgRelationMember, Role: OrgRoleMember}))
	joined, err = AutoProvisionOrgMembership(carol, "oidc")
	require.NoError(t, err)
	assert.False(t, joined, "a user already in an org must not be moved")
	acc, _ = GetOrgAccountByUser(carol.Id)
	require.NotNil(t, acc)
	assert.Equal(t, other.Id, acc.OrgId)

	// A suspended target org does not provision.
	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]interface{}{"status": OrgStatusSuspended}))
	dave := &User{Id: 90004, Username: "dave", Email: "dave@acme.com"}
	joined, err = AutoProvisionOrgMembership(dave, "oidc")
	require.NoError(t, err)
	assert.False(t, joined)
}

// Usage reporting attributes each consume log to the org via its workspace
// token binding, and never counts logs of tokens outside the org.
func TestGetOrgUsage(t *testing.T) {
	migrateOrgTables(t)
	// No global wipes here: the model tests share one in-memory DB, so this
	// test attributes only its OWN org-bound tokens and never reads foreign
	// rows (GetOrgUsage filters logs to the org's bound token set).
	org := mustCreateOrg(t, "acme", OrgTypeEnterprise, 0)
	ws := &Workspace{OrgId: org.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(ws))

	// AffCode is UNIQUE; set a distinct one so this row can't collide with
	// other tests' users on the shared in-memory DB.
	bob := &User{Username: "bob", AffCode: "usage-bob-aff"}
	require.NoError(t, DB.Create(bob).Error)
	boundTok := &Token{UserId: bob.Id, Name: "bound", Key: "usage-bound-key"}
	require.NoError(t, DB.Create(boundTok).Error)
	require.NoError(t, BindTokenToWorkspace(org.Id, ws.Id, boundTok.Id))

	// A token NOT bound to the org — its logs must be excluded.
	strayTok := &Token{UserId: bob.Id, Name: "stray", Key: "usage-stray-key"}
	require.NoError(t, DB.Create(strayTok).Error)

	seed := func(tokenId int, model string, quota, prompt, completion int, at int64) {
		require.NoError(t, DB.Create(&Log{
			UserId: bob.Id, Username: "bob", Type: LogTypeConsume,
			TokenId: tokenId, ModelName: model, Quota: quota,
			PromptTokens: prompt, CompletionTokens: completion, CreatedAt: at,
		}).Error)
	}
	seed(boundTok.Id, "gpt-4o", 100, 10, 20, 1000)
	seed(boundTok.Id, "gpt-4o", 50, 5, 10, 2000)
	seed(boundTok.Id, "claude-3", 30, 3, 6, 3000)
	seed(strayTok.Id, "gpt-4o", 999, 99, 99, 1500) // excluded: not org-bound

	report, err := GetOrgUsage(org.Id, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(180), report.TotalQuota, "only org-bound tokens count")
	assert.Equal(t, int64(3), report.TotalRequests)
	assert.Equal(t, int64(18), report.TotalPrompt)

	require.Len(t, report.ByModel, 2)
	assert.Equal(t, "gpt-4o", report.ByModel[0].Key) // highest quota first
	assert.Equal(t, int64(150), report.ByModel[0].Quota)
	require.Len(t, report.ByWorkspace, 1)
	assert.Equal(t, "prod", report.ByWorkspace[0].Key)
	require.Len(t, report.ByMember, 1)
	assert.Equal(t, "bob", report.ByMember[0].Key)

	// Time window excludes out-of-range logs.
	windowed, err := GetOrgUsage(org.Id, 2000, 3000)
	require.NoError(t, err)
	assert.Equal(t, int64(80), windowed.TotalQuota)
}

// A member or admin can leave on its own: the account row disappears and its
// workspace bindings are cleared, exactly like an admin detach. The owner is
// refused, and a user outside any org gets a clear error.
func TestLeaveOrganization(t *testing.T) {
	migrateOrgTables(t)
	require.NoError(t, DB.AutoMigrate(&Token{}))
	DB.Exec("DELETE FROM tokens")
	org := mustCreateOrg(t, "leave-org", OrgTypeEnterprise, 0)
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: 101, Relation: OrgRelationMember, Role: OrgRoleOwner}))
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: 102, Relation: OrgRelationMember, Role: OrgRoleMember}))
	ws := &Workspace{OrgId: org.Id, Name: "ws"}
	require.NoError(t, DB.Create(ws).Error)
	tok := &Token{UserId: 102, Name: "k", Key: "leave-test-key", Status: 1}
	require.NoError(t, DB.Create(tok).Error)
	require.NoError(t, DB.Create(&WorkspaceToken{WorkspaceId: ws.Id, TokenId: tok.Id}).Error)

	_, err := LeaveOrganization(101)
	require.ErrorIs(t, err, ErrOrgOwnerCannotLeave)
	_, err = LeaveOrganization(999)
	require.ErrorIs(t, err, ErrNotInOrganization)

	left, err := LeaveOrganization(102)
	require.NoError(t, err)
	assert.Equal(t, org.Id, left.OrgId, "caller audits under the org that was left")
	gone, err := GetOrgAccountByUser(102)
	require.NoError(t, err)
	assert.Nil(t, gone)
	var bindings int64
	require.NoError(t, DB.Model(&WorkspaceToken{}).Where("token_id = ?", tok.Id).Count(&bindings).Error)
	assert.Zero(t, bindings, "workspace bindings are cleared")
	var tokens int64
	require.NoError(t, DB.Model(&Token{}).Where("user_id = ?", 102).Count(&tokens).Error)
	assert.Equal(t, int64(1), tokens, "the user's own keys are kept")
	still, err := GetOrgAccountByUser(101)
	require.NoError(t, err)
	require.NotNil(t, still, "the owner stays")
}

// The admin wallet adjustment: add writes a purchase row, reduce/set write a
// debit row for the difference, nothing may take the balance below zero, and
// a "set" equal to the current balance is a no-op without a ledger row.
func TestPlatformAdjustOrg(t *testing.T) {
	migrateOrgTables(t)
	org := mustCreateOrg(t, "adjust-org", OrgTypeEnterprise, 0)
	balance := func() int {
		fresh, err := GetOrganizationById(org.Id)
		require.NoError(t, err)
		return fresh.WalletQuota
	}
	ledgerTypes := func() []string {
		var rows []CreditLedger
		require.NoError(t, DB.Where("from_org_id = ? OR to_org_id = ?", org.Id, org.Id).Order("id asc").Find(&rows).Error)
		out := make([]string, 0, len(rows))
		for _, r := range rows {
			out = append(out, r.Type)
		}
		return out
	}

	delta, err := PlatformAdjustOrg(org.Id, PlatformAdjustAdd, 1000, 1, "inv-1", "")
	require.NoError(t, err)
	assert.Equal(t, 1000, delta)
	assert.Equal(t, 1000, balance())

	delta, err = PlatformAdjustOrg(org.Id, PlatformAdjustReduce, 300, 1, "", "correction")
	require.NoError(t, err)
	assert.Equal(t, -300, delta)
	assert.Equal(t, 700, balance())

	_, err = PlatformAdjustOrg(org.Id, PlatformAdjustReduce, 701, 1, "", "")
	require.Error(t, err, "cannot go below zero")
	assert.Equal(t, 700, balance())

	delta, err = PlatformAdjustOrg(org.Id, PlatformAdjustSet, 1200, 1, "inv-2", "")
	require.NoError(t, err)
	assert.Equal(t, 500, delta)
	delta, err = PlatformAdjustOrg(org.Id, PlatformAdjustSet, 1200, 1, "", "")
	require.NoError(t, err)
	assert.Zero(t, delta, "set to the current balance is a no-op")
	delta, err = PlatformAdjustOrg(org.Id, PlatformAdjustSet, 0, 1, "", "zero out")
	require.NoError(t, err)
	assert.Equal(t, -1200, delta)
	assert.Zero(t, balance())

	_, err = PlatformAdjustOrg(org.Id, PlatformAdjustAdd, 0, 1, "", "")
	require.Error(t, err)
	_, err = PlatformAdjustOrg(org.Id, "bogus", 1, 1, "", "")
	require.Error(t, err)

	assert.Equal(t, []string{LedgerTypePurchase, LedgerTypeDebit, LedgerTypePurchase, LedgerTypeDebit}, ledgerTypes())
}

// A key issued for an organization stops working when the tie it was issued
// under ends (member detached or suspended, workspace deleted), instead of
// becoming its owner's personal key; personal keys and other members' keys are
// left alone.
func TestOrgKeysAreDisabledWhenTheirTieEnds(t *testing.T) {
	migrateOrgTables(t)
	require.NoError(t, DB.Exec("DELETE FROM tokens").Error)
	org := mustCreateOrg(t, "keys org", OrgTypeEnterprise, 0)
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: 8101, Relation: OrgRelationMember, Role: OrgRoleMember}))
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: 8102, Relation: OrgRelationMember, Role: OrgRoleMember}))
	wsA := &Workspace{OrgId: org.Id, Name: "workspace a"}
	wsB := &Workspace{OrgId: org.Id, Name: "workspace b"}
	require.NoError(t, CreateWorkspace(wsA))
	require.NoError(t, CreateWorkspace(wsB))
	key := func(id, userId, workspaceId int) {
		require.NoError(t, DB.Create(&Token{Id: id, UserId: userId, Key: fmt.Sprintf("orgkey%040d", id), Status: common.TokenStatusEnabled, Name: "k"}).Error)
		if workspaceId > 0 {
			require.NoError(t, BindTokenToWorkspace(org.Id, workspaceId, id))
		}
	}
	key(8201, 8101, wsA.Id) // member 1, workspace a
	key(8202, 8101, 0)      // member 1, personal
	key(8203, 8102, wsA.Id) // member 2, workspace a
	key(8204, 8102, wsB.Id) // member 2, workspace b
	enabled := func(id int) bool {
		var token Token
		require.NoError(t, DB.First(&token, id).Error)
		return token.Status == common.TokenStatusEnabled
	}

	tie, err := HasActiveOrgTie(org.Id, 8101)
	require.NoError(t, err)
	assert.True(t, tie)

	require.NoError(t, DetachOrgAccount(org.Id, 8101))
	assert.Equal(t, []bool{false, true, true, true}, []bool{enabled(8201), enabled(8202), enabled(8203), enabled(8204)}, "only the detached member's organization key stops")
	tie, err = HasActiveOrgTie(org.Id, 8101)
	require.NoError(t, err)
	assert.False(t, tie)

	require.NoError(t, DeleteWorkspace(wsA.Id))
	assert.Equal(t, []bool{false, true}, []bool{enabled(8203), enabled(8204)}, "the deleted workspace's key stops, the other workspace's stays")

	require.NoError(t, UpdateOrgAccountFields(org.Id, 8102, map[string]any{"status": OrgStatusSuspended}))
	n, err := DisableOrgTokensOfUser(org.Id, 8102)
	require.NoError(t, err)
	assert.Equal(t, 1, n)
	assert.False(t, enabled(8204))
	tie, err = HasActiveOrgTie(org.Id, 8102)
	require.NoError(t, err)
	assert.False(t, tie, "a suspended member cannot switch its key back on")
}

// A grant to a customer is bounded by the wallet limit, before and after it
// is added, and a customer's own usage report carries no reseller cost.
func TestCustomerGrantIsBoundedAndCostStaysWithTheReseller(t *testing.T) {
	migrateOrgTables(t)
	reseller := mustCreateOrg(t, "bounded reseller", OrgTypeReseller, 1000)
	_, err := CreateResellerCustomer(reseller.Id, "too much", "default", "", common.MaxWalletQuota+1, 1)
	require.Error(t, err)
	customer, err := CreateResellerCustomer(reseller.Id, "bounded customer", "default", "", 400, 1)
	require.NoError(t, err)
	require.Error(t, GrantCustomerQuota(reseller.Id, customer.Id, common.MaxWalletQuota+1, 1, ""))
	require.Error(t, GrantCustomerQuota(reseller.Id, customer.Id, common.MaxWalletQuota, 1, ""), "400 held plus the limit is over the limit")
	require.NoError(t, GrantCustomerQuota(reseller.Id, customer.Id, 100, 1, ""))
	after, err := GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, 500, after.WalletQuota)

	report := &OrgUsageReport{
		TotalQuota: 1000, TotalRetailQuota: 900, TotalCostQuota: 700,
		ByModel:  []OrgUsageBucket{{Key: "m", Quota: 1000, RetailQuota: 900, CostQuota: 700}},
		ByMember: []OrgUsageBucket{{Key: "u", Quota: 1000, CostQuota: 700}},
	}
	report.DropResellerCost()
	assert.Zero(t, report.TotalCostQuota)
	assert.Equal(t, OrgUsageBucket{Key: "m", Quota: 1000, RetailQuota: 900}, report.ByModel[0])
	assert.Zero(t, report.ByMember[0].CostQuota)
	assert.EqualValues(t, 900, report.TotalRetailQuota, "what the customer paid stays")
}

// A customer that pays the platform itself: only a reseller the platform has
// allowed can open one, it starts empty, the reseller can neither allocate to
// nor reclaim from its wallet, and an online payment by one of its members
// lands in the organization's wallet, never in the member's own balance.
func TestDirectFundedCustomerTopsUpItsOwnWallet(t *testing.T) {
	migrateOrgTables(t)
	truncateTables(t)
	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	reseller := mustCreateOrg(t, "acme-reseller", OrgTypeReseller, 1000)
	_, err := CreateResellerCustomer(reseller.Id, "direct-one", "default", OrgFundingDirect, 0, 1)
	require.ErrorIs(t, err, ErrDirectPayNotGranted)
	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]any{"direct_pay_enabled": true}))
	_, err = CreateResellerCustomer(reseller.Id, "direct-one", "default", OrgFundingDirect, 100, 1)
	require.ErrorIs(t, err, ErrCustomerFundsItself, "a self-funded customer takes no initial allocation")
	customer, err := CreateResellerCustomer(reseller.Id, "direct-one", "default", OrgFundingDirect, 0, 1)
	require.NoError(t, err)
	assert.Equal(t, OrgFundingDirect, customer.FundingMode)
	assert.Equal(t, 0, customer.WalletQuota)
	isCustomer, err := IsResellerCustomer(reseller.Id, customer.Id)
	require.NoError(t, err)
	assert.True(t, isCustomer)

	require.ErrorIs(t, GrantCustomerQuota(reseller.Id, customer.Id, 50, 1, ""), ErrCustomerFundsItself)
	require.ErrorIs(t, RevokeCustomerQuota(reseller.Id, customer.Id, 50, 1, ""), ErrCustomerFundsItself)

	payer := insertUserForPaymentGuardTest(t, 811, 7)
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: customer.Id, UserId: payer.Id, Relation: OrgRelationCustomer, Role: OrgRoleOwner}))
	orgId, role, err := DirectFundedOrgOfUser(payer.Id)
	require.NoError(t, err)
	assert.Equal(t, customer.Id, orgId)
	assert.Equal(t, OrgRoleOwner, role)

	since := common.GetTimestamp()
	order := createEpayTestOrder(t, payer.Id, "EPAYORGTOPUP", PaymentProviderEpay, common.TopUpStatusPending)
	require.NoError(t, RecordOrgTopUpOrders(customer.Id, payer.Id, since))
	require.NoError(t, RecordOrgTopUpOrders(customer.Id, payer.Id, since), "noting an order twice changes nothing")

	_, err = RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	fresh, err := GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, 2*500, fresh.WalletQuota, "the payment lands in the organization's wallet")
	assert.Equal(t, 7, getUserQuotaForPaymentGuardTest(t, payer.Id), "the payer's own balance is untouched")
	_, err = RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	fresh, err = GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, 2*500, fresh.WalletQuota, "a repeated notification credits nothing")

	// Collecting the payment costs the reseller a fee, 4% unless the channel
	// has its own, booked once against what it is owed; the wallet got it all.
	feesOf := func(ref string) []ResellerSettlementAdjustment {
		var fees []ResellerSettlementAdjustment
		require.NoError(t, DB.Where("type = ? AND ref = ?", SettlementAdjustAcquiringFee, ref).Find(&fees).Error)
		return fees
	}
	fees := feesOf(order.TradeNo)
	require.Len(t, fees, 1, "a repeated notification charges no second fee")
	assert.Equal(t, int64(-40), fees[0].Quota)
	assert.Equal(t, reseller.Id, fees[0].ResellerOrgId)
	assert.Equal(t, customer.Id, fees[0].CustomerOrgId)
	assert.Equal(t, "epay: 4% + $0", fees[0].Remark)
	// The reseller reads the payment and its fee together.
	payments, paid, err := ListResellerCustomerPayments(reseller.Id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, int64(1), paid)
	assert.Equal(t, ResellerCustomerPayment{
		TradeNo: order.TradeNo, CustomerOrgId: customer.Id, CustomerName: "direct-one", Provider: PaymentProviderEpay,
		Quota: 1000, Fee: 40, CreatedTime: payments[0].CreatedTime,
	}, *payments[0])

	ledger, _, err := ListOrgLedger(customer.Id, 0, 10)
	require.NoError(t, err)
	require.Len(t, ledger, 1)
	assert.Equal(t, LedgerTypeTopUp, ledger[0].Type)
	assert.Equal(t, 2*500, ledger[0].Quota)
	assert.Equal(t, payer.Id, ledger[0].OperatorId)
	assert.Equal(t, order.TradeNo, ledger[0].TradeNo, "the ledger row names the order it came from")

	orders, total, err := ListOrgTopUps(customer.Id, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(1), total)
	require.Len(t, orders, 1)
	assert.Equal(t, order.TradeNo, orders[0].TradeNo)
	assert.Equal(t, common.TopUpStatusSuccess, orders[0].Status)

	// A member of an ordinary organization keeps topping up a personal balance.
	enterprise := mustCreateOrg(t, "plain-enterprise", OrgTypeEnterprise, 0)
	member := &User{Id: 812, Username: "plain_member", Status: common.UserStatusEnabled, AffCode: "plain-member"}
	require.NoError(t, DB.Create(member).Error)
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: enterprise.Id, UserId: member.Id, Relation: OrgRelationMember, Role: OrgRoleOwner}))
	personal := createEpayTestOrder(t, member.Id, "EPAYPERSONAL", PaymentProviderEpay, common.TopUpStatusPending)
	_, err = RechargeEpay(personal.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	assert.Equal(t, 2*500, getUserQuotaForPaymentGuardTest(t, member.Id))

	// The customer's calls are paid from its own wallet: the billing info of a
	// key in one of its workspaces says so.
	ws := &Workspace{OrgId: customer.Id, Name: "prod"}
	require.NoError(t, CreateWorkspace(ws))
	require.NoError(t, BindTokenToWorkspace(customer.Id, ws.Id, 778))
	info, err := GetWorkspaceBillingInfo(778)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Equal(t, reseller.Id, info.ResellerOrgId)
	assert.True(t, info.DirectPay)

	// A payment the channel reverses comes back out of the organization's
	// wallet as far as the wallet still holds it, never out of the payer's own
	// balance, and the wallet does not go below zero.
	require.NoError(t, DB.AutoMigrate(&Option{}))
	if common.OptionMap == nil {
		common.OptionMap = map[string]string{}
	}
	t.Cleanup(func() { delete(common.OptionMap, AcquiringFeeOptionKey) })
	require.Error(t, SaveAcquiringFeeSchedule(AcquiringFeeSchedule{Default: AcquiringFee{Rate: 0.6}}), "a rate above one half is refused")
	require.Error(t, SaveAcquiringFeeSchedule(AcquiringFeeSchedule{Default: AcquiringFee{Rate: 0.04, Fixed: -1}}))
	require.Error(t, SaveAcquiringFeeSchedule(AcquiringFeeSchedule{Providers: map[string]AcquiringFee{"paypal": {Rate: 0.03}}}), "only a known channel has a fee")
	assert.Equal(t, 0.04, GetAcquiringFeeSchedule().Default.Rate, "a refused schedule changes nothing")
	require.NoError(t, SaveAcquiringFeeSchedule(AcquiringFeeSchedule{
		Default:   AcquiringFee{Rate: 0.04},
		Providers: map[string]AcquiringFee{PaymentProviderWonderGate: {Rate: 0.02, Fixed: 0.1}},
	}))
	reversible := TopUp{UserId: payer.Id, Amount: 3, Money: 15, TradeNo: "WGORGTOPUP", PaymentMethod: PaymentMethodWonderGate, PaymentProvider: PaymentProviderWonderGate, CreateTime: common.GetTimestamp(), Status: common.TopUpStatusPending}
	require.NoError(t, DB.Create(&reversible).Error)
	require.NoError(t, RecordOrgTopUpOrders(customer.Id, payer.Id, since))
	require.NoError(t, RechargeWonderGate(reversible.TradeNo, "127.0.0.1"))
	fresh, err = GetOrganizationById(customer.Id)
	require.NoError(t, err)
	require.Equal(t, 5*500, fresh.WalletQuota)
	fees = feesOf(reversible.TradeNo)
	require.Len(t, fees, 1)
	assert.Equal(t, int64(-80), fees[0].Quota, "2% of 1500 plus a fixed 0.1 USD, which is 50")
	require.NoError(t, DecreaseOrgQuota(customer.Id, 4*500), "most of the wallet is spent before the reversal")
	require.NoError(t, ReverseWonderGateTopUp(reversible.TradeNo, "127.0.0.1"))
	fees = feesOf(reversible.TradeNo + "#back")
	require.Len(t, fees, 1, "a reversed payment gives its fee back")
	assert.Equal(t, int64(80), fees[0].Quota)
	payments, paid, err = ListResellerCustomerPayments(reseller.Id, 0, 10)
	require.NoError(t, err)
	require.Equal(t, int64(2), paid)
	assert.Equal(t, reversible.TradeNo, payments[0].TradeNo, "newest first")
	assert.Equal(t, int64(80), payments[0].Fee)
	assert.True(t, payments[0].FeeReturned)
	assert.True(t, payments[0].Reversed)
	assert.False(t, payments[1].Reversed)
	other := mustCreateOrg(t, "other-reseller", OrgTypeReseller, 0)
	none, paid, err := ListResellerCustomerPayments(other.Id, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, int64(0), paid, "another reseller sees none of them")
	assert.Empty(t, none)
	fresh, err = GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, -1000, fresh.WalletQuota, "spent principal is repaid by the next credit")
	assert.Equal(t, 7, getUserQuotaForPaymentGuardTest(t, payer.Id))
	ledger, _, err = ListOrgLedger(customer.Id, 0, 10)
	require.NoError(t, err)
	require.Len(t, ledger, 4)
	assert.Equal(t, LedgerTypeReversalDebt, ledger[0].Type)
	assert.Equal(t, 1000, ledger[0].Quota)
	ledger = ledger[1:]
	assert.Equal(t, LedgerTypeChargeback, ledger[0].Type)
	assert.Equal(t, 500, ledger[0].Quota)
	assert.Equal(t, reversible.TradeNo, ledger[0].TradeNo)
	require.NoError(t, PlatformCreditOrg(customer.Id, 4*500, 1, "restore", "test"))

	// A chargeback an administrator registers on another channel's order
	// works the same way, once, and only for an organization's payment.
	_, _, err = ReverseOrgTopUpOrder(reversible.TradeNo)
	require.ErrorIs(t, err, ErrUseGatewayResync)
	_, _, err = ReverseOrgTopUpOrder(personal.TradeNo)
	require.ErrorIs(t, err, ErrNotOrgPayment)
	assert.Equal(t, common.TopUpStatusSuccess, GetTopUpByTradeNo(personal.TradeNo).Status, "a refused reversal changes nothing")
	reversedOrg, spent, err := ReverseOrgTopUpOrder(order.TradeNo)
	require.NoError(t, err)
	assert.Equal(t, customer.Id, reversedOrg)
	assert.Equal(t, 0, spent)
	assert.Equal(t, common.TopUpStatusFailed, GetTopUpByTradeNo(order.TradeNo).Status)
	fresh, err = GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, 0, fresh.WalletQuota)
	_, _, err = ReverseOrgTopUpOrder(order.TradeNo)
	require.ErrorIs(t, err, ErrTopUpStatusInvalid, "an order is reversed once")
	require.NoError(t, PlatformCreditOrg(customer.Id, 2*500, 1, "restore", "test"))

	// A customer that pays for itself may leave on its own; one living on an
	// allowance from the reseller may not.
	leaver, err := CreateResellerCustomer(reseller.Id, "direct-two", "default", OrgFundingDirect, 0, 1)
	require.NoError(t, err)
	allowance, err := CreateResellerCustomer(reseller.Id, "prepaid-one", "default", "", 100, 1)
	require.NoError(t, err)
	// The initial allocation is optional; a customer may start with nothing.
	empty, err := CreateResellerCustomer(reseller.Id, "prepaid-empty", "default", "", 0, 1)
	require.NoError(t, err)
	assert.Equal(t, 0, empty.WalletQuota)
	granted, err := NetAllocatedBetween(reseller.Id, empty.Id)
	require.NoError(t, err)
	assert.Equal(t, 0, granted)
	_, err = CreateResellerCustomer(reseller.Id, "prepaid-negative", "default", "", -1, 1)
	require.Error(t, err)
	_, err = LeaveReseller(allowance.Id)
	require.ErrorIs(t, err, ErrCannotLeaveReseller)
	left, err := LeaveReseller(leaver.Id)
	require.NoError(t, err)
	assert.Equal(t, reseller.Id, left)
	assert.False(t, IsCustomerOrg(leaver.Id))
	_, err = LeaveReseller(leaver.Id)
	require.ErrorIs(t, err, ErrCannotLeaveReseller, "it has no reseller any more")

	// Leaving the reseller does not shut the customer down: it keeps its
	// money and keys, loses the reseller's offer, and still pays for itself.
	require.NoError(t, UpdateOrganizationFields(customer.Id, map[string]any{"retail_discounts": `{"claude":0.9}`, "allowed_models": `["claude-opus"]`}))
	disabled, err := RemoveResellerCustomer(reseller.Id, customer.Id)
	require.NoError(t, err)
	assert.Equal(t, 0, disabled)
	fresh, err = GetOrganizationById(customer.Id)
	require.NoError(t, err)
	assert.Equal(t, OrgStatusActive, fresh.Status)
	assert.Equal(t, 2*500, fresh.WalletQuota)
	assert.Equal(t, OrgFundingDirect, fresh.FundingMode)
	assert.Empty(t, fresh.RetailDiscounts)
	assert.Empty(t, fresh.AllowedModels)
	assert.False(t, IsCustomerOrg(customer.Id))
	info, err = GetWorkspaceBillingInfo(778)
	require.NoError(t, err)
	require.NotNil(t, info)
	assert.Zero(t, info.ResellerOrgId)
	assert.False(t, info.DirectPay, "no reseller is owed anything once the customer has left")
	orgId, _, err = DirectFundedOrgOfUser(payer.Id)
	require.NoError(t, err)
	assert.Equal(t, customer.Id, orgId, "its members' payments still go to its wallet")
}
