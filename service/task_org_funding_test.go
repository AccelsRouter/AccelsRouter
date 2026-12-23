package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func orgFundingTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Organization{}, &model.OrgAccount{}, &model.Workspace{}, &model.OrgUsageDaily{}))
	previousDB, previousRedis := model.DB, common.RedisEnabled
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, common.RedisEnabled = db, false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, common.RedisEnabled = previousDB, previousRedis
		common.SetDatabaseTypes(previousMain, previousLog)
		require.NoError(t, sqlDB.Close())
	})
	return db
}

func TestOrgMarkupSettlement(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, db.Create(&[]model.Organization{
		{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 10000},
		{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 10000},
	}).Error)
	walletOf := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}

	f := &OrgWalletFunding{orgId: 1, userId: 7, resellerOrgId: 2, discountRatio: 1.5, wholesaleRatio: 1.2}
	require.ErrorIs(t, f.PreConsume(7000), errOrgWalletInsufficient)
	assert.Equal(t, 10000, walletOf(1))
	assert.Equal(t, 10000, walletOf(2))
	require.NoError(t, f.PreConsume(1))
	require.NoError(t, f.PreConsume(2))
	assert.Equal(t, 9995, walletOf(1))
	assert.Equal(t, 9996, walletOf(2))
	adjusted := &model.Task{UserId: 7, Quota: 3, SubmitTime: 1_700_000_000}
	adjusted.Properties.OriginModelName = "markup"
	adjusted.PrivateData.OrgFunding = f.Snapshot()
	require.NoError(t, taskAdjustFunding(adjusted, 1))
	assert.Equal(t, 9994, walletOf(1))
	assert.Equal(t, 9995, walletOf(2))
	var row model.OrgUsageDaily
	require.NoError(t, db.First(&row).Error)
	assert.Equal(t, int64(1), row.ChargedQuota)
	assert.Equal(t, int64(1), row.CostQuota)
	other := model.NewLogOther()
	attachTaskOrgCharge(adjusted, other, 3, 1)
	assert.Equal(t, map[string]any{
		"org_discount_ratio": 1.5, "org_charged_quota": 1,
		"admin_info": map[string]any{"org_wholesale_ratio": 1.2, "org_cost_quota": 1},
	}, other.Snapshot())

	// A later cancellation must unwind the settled total, including rounding.
	adjusted.Quota = 4
	require.NoError(t, taskAdjustFunding(adjusted, -4))
	assert.Equal(t, 10000, walletOf(1))
	assert.Equal(t, 10000, walletOf(2))
	refund := model.NewLogOther()
	attachTaskOrgCharge(adjusted, refund, 4, -4)
	assert.Equal(t, 6, refund.Snapshot()["org_charged_quota"])

	// Refund a request before output, including both budget counters.
	member := model.OrgAccount{OrgId: 1, UserId: 7, MonthlyBudget: 250}
	workspace := model.Workspace{OrgId: 1, Name: "markup", Status: model.OrgStatusActive, MonthlyBudget: 200}
	require.NoError(t, db.Create(&member).Error)
	require.NoError(t, db.Create(&workspace).Error)
	failed := &OrgWalletFunding{orgId: 1, userId: 7, workspaceId: workspace.Id, resellerOrgId: 2, discountRatio: 2, wholesaleRatio: 1.25}
	require.ErrorIs(t, failed.PreConsume(126), errOrgBudgetExceeded)
	require.ErrorIs(t, failed.PreConsume(101), errWorkspaceBudgetExceeded)
	require.NoError(t, failed.PreConsume(100))
	assert.Equal(t, 9800, walletOf(1))
	assert.Equal(t, 9875, walletOf(2))
	require.NoError(t, db.First(&member, member.Id).Error)
	require.NoError(t, db.First(&workspace, workspace.Id).Error)
	assert.Equal(t, 200, member.PeriodSpend)
	assert.Equal(t, 200, workspace.PeriodSpend)
	require.NoError(t, failed.Refund())
	require.NoError(t, db.First(&member, member.Id).Error)
	require.NoError(t, db.First(&workspace, workspace.Id).Error)
	assert.Zero(t, member.PeriodSpend)
	assert.Zero(t, workspace.PeriodSpend)
	assert.Equal(t, 10000, walletOf(1))
	assert.Equal(t, 10000, walletOf(2))

	// Old submissions saved the configured markup but reserved at face value.
	legacy := &model.Task{UserId: 7, Quota: 100, SubmitTime: adjusted.SubmitTime}
	legacy.Properties.OriginModelName = "legacy"
	legacy.PrivateData.OrgFunding = &model.TaskOrgFunding{OrgId: 1, UserId: 7, ResellerOrgId: 2, DiscountRatio: 1.5, WholesaleRatio: 1.2, StdConsumed: 100, Consumed: 100, ResellerConsumed: 100}
	require.NoError(t, taskAdjustFunding(legacy, 10))
	assert.Equal(t, 9990, walletOf(1))
	assert.Equal(t, 9990, walletOf(2))
}

func TestSourceRateRepricesSelectedChannelReservationAndRefund(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, db.Create(&[]model.Organization{
		{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 10000},
		{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 10000},
	}).Error)
	wallet := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}
	funding := &OrgWalletFunding{
		orgId: 1, userId: 7, resellerOrgId: 2,
		discountRatio: 0.9, wholesaleRatio: 0.7,
		sourceRates: &sourceRates{buy: map[string]float64{"*": 0.7, "=~source/official/chat": 0.85}},
	}
	require.NoError(t, funding.PreConsume(1000))
	assert.Equal(t, 9100, wallet(1))
	assert.Equal(t, 9300, wallet(2))
	require.NoError(t, funding.reprice(0.85, 0))
	assert.Equal(t, 9100, wallet(1), "client charge does not change when the upstream nature changes")
	assert.Equal(t, 9150, wallet(2), "official route uses its own wholesale rate")
	require.NoError(t, funding.reprice(0.7, 0))
	assert.Equal(t, 9300, wallet(2), "retrying on another route releases the previous difference")
	require.NoError(t, funding.Refund())
	assert.Equal(t, 10000, wallet(1))
	assert.Equal(t, 10000, wallet(2))
}

func TestSelectedChannelUsesItsNatureRate(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Supplier{}, &model.SupplierChannel{}, &model.SupplierModel{}))
	const official, relay = 101, 102
	require.NoError(t, db.Create(&model.Supplier{Id: 1, Code: "source-pricing", ShortName: "upstream"}).Error)
	require.NoError(t, db.Create(&[]model.SupplierChannel{
		{SupplierId: 1, ChannelId: official}, {SupplierId: 1, ChannelId: relay},
	}).Error)
	require.NoError(t, db.Create(&[]model.SupplierModel{
		{SupplierId: 1, ChannelId: official, ModelName: "chat", Source: "official", Enabled: true},
		{SupplierId: 1, ChannelId: relay, ModelName: "chat", Source: "third_party_relay", Enabled: true},
	}).Error)
	require.NoError(t, db.Create(&[]model.Organization{
		{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 10000},
		{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 10000},
	}).Error)
	wallet := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}
	funding := &OrgWalletFunding{
		orgId: 1, userId: 7, resellerOrgId: 2, discountRatio: 0.9, wholesaleRatio: 0.7,
		sourceRates: &sourceRates{buy: map[string]float64{"*": 0.7, "=~source/official/chat": 0.85}},
	}
	require.NoError(t, funding.PreConsume(1000))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	info := &relaycommon.RelayInfo{OriginModelName: "chat", Billing: &BillingSession{funding: funding}}
	ok, apiErr := ApplyDistributorChannelRate(c, info, official)
	require.Nil(t, apiErr)
	require.True(t, ok)
	assert.Equal(t, 0.85, info.OrgWholesaleRatio)
	assert.Equal(t, 9150, wallet(2))
	assert.Equal(t, 9100, wallet(1))
	ok, apiErr = ApplyDistributorChannelRate(c, info, relay)
	require.Nil(t, apiErr)
	require.True(t, ok)
	assert.Equal(t, 0.7, info.OrgWholesaleRatio)
	assert.Equal(t, 9300, wallet(2), "retry on a different upstream rebalances the reservation")
	assert.Equal(t, 9100, wallet(1), "the client still calls the same model at the same retail price")
	require.NoError(t, db.Create(&model.SupplierModel{
		SupplierId: 1, ChannelId: official, ModelName: "chat", Source: "official_key", Enabled: true,
	}).Error)
	ok, apiErr = ApplyDistributorChannelRate(c, info, official)
	require.Nil(t, apiErr)
	assert.False(t, ok, "a channel with two differently priced natures cannot be priced unambiguously")
	assert.Equal(t, 9300, wallet(2))
	funding.sourceRates.buy["=~source/official_key/chat"] = 0.85
	ok, apiErr = ApplyDistributorChannelRate(c, info, official)
	require.Nil(t, apiErr)
	require.True(t, ok, "two natures with the same effective rate remain usable")
	assert.Equal(t, 9150, wallet(2))
	require.NoError(t, funding.Refund())
	assert.Equal(t, 10000, wallet(1))
	assert.Equal(t, 10000, wallet(2))
}

// An org-funded async task must settle against the wallets the submission
// reserved from: the customer's org wallet at the retail discount and the
// reseller's wallet at the wholesale ratio — never the member's own balance.
func TestTaskAdjustFundingSettlesOrgWallets(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, db.Create(&model.User{Id: 7, Username: "member", Quota: 500}).Error)
	require.NoError(t, db.Create(&model.Organization{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 10000}).Error)
	require.NoError(t, db.Create(&model.Organization{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 10000}).Error)

	task := &model.Task{UserId: 7, Quota: 1000, SubmitTime: 1_700_000_000}
	task.Properties.OriginModelName = "seedance-2-5"
	task.PrivateData.BillingSource = BillingSourceOrgWallet
	task.PrivateData.OrgFunding = &model.TaskOrgFunding{
		OrgId: 1, UserId: 7, DiscountRatio: 0.5,
		ResellerOrgId: 2, WholesaleRatio: 0.8,
		Consumed: 500, ResellerConsumed: 800,
	}

	walletOf := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}
	userQuota := func() int {
		var user model.User
		require.NoError(t, db.First(&user, 7).Error)
		return user.Quota
	}
	rollup := func() model.OrgUsageDaily {
		var rows []model.OrgUsageDaily
		require.NoError(t, db.Find(&rows).Error)
		require.Len(t, rows, 1, "one bucket row for the submission hour")
		return rows[0]
	}

	// Overshoot: actual cost exceeded the reservation by 100 standard units.
	require.NoError(t, taskAdjustFunding(task, 100))
	assert.Equal(t, 10000-50, walletOf(1), "customer pays the delta at retail")
	assert.Equal(t, 10000-80, walletOf(2), "reseller pays the delta at wholesale")
	assert.Equal(t, 500, userQuota(), "member balance untouched")
	// The usage rollup moves with the wallets, in the submission's hour bucket,
	// without counting another request.
	row := rollup()
	assert.Equal(t, int64(1_700_000_000-1_700_000_000%3600), row.DayBucket)
	assert.Equal(t, "seedance-2-5", row.ModelName)
	assert.Equal(t, 2, row.ResellerOrgId)
	assert.Equal(t, int64(100), row.StandardQuota)
	assert.Equal(t, int64(50), row.ChargedQuota)
	assert.Equal(t, int64(80), row.CostQuota)
	assert.Equal(t, int64(0), row.Requests)

	// Full refund of a failed task returns the whole reservation.
	require.NoError(t, taskAdjustFunding(task, -1000))
	assert.Equal(t, 10000-50+500, walletOf(1))
	assert.Equal(t, 10000-80+800, walletOf(2))
	assert.Equal(t, 500, userQuota(), "member balance untouched")
	row = rollup()
	assert.Equal(t, int64(100-1000), row.StandardQuota)
	assert.Equal(t, int64(50-500), row.ChargedQuota)
	assert.Equal(t, int64(80-800), row.CostQuota)

	// A reseller's OWN task carries no reseller id in its snapshot (single
	// debit at the wholesale ratio), but its rollup row is reseller traffic
	// whose cost is what it paid, exactly as the submission recorded it.
	require.NoError(t, db.Where("1 = 1").Delete(&model.OrgUsageDaily{}).Error)
	own := &model.Task{UserId: 7, Quota: 1000, SubmitTime: 1_700_000_000}
	own.Properties.OriginModelName = "seedance-2-5"
	own.PrivateData.BillingSource = BillingSourceOrgWallet
	own.PrivateData.OrgFunding = &model.TaskOrgFunding{OrgId: 2, UserId: 7, DiscountRatio: 0.8, Consumed: 800}
	require.NoError(t, taskAdjustFunding(own, -1000))
	row = rollup()
	assert.Equal(t, 2, row.ResellerOrgId, "own traffic is tagged with the reseller itself")
	assert.Equal(t, int64(-1000), row.StandardQuota)
	assert.Equal(t, int64(-800), row.ChargedQuota)
	assert.Equal(t, int64(-800), row.CostQuota, "cost follows the refund like the submission's cost did")
}

// A pre-send org-wallet reservation (image quantity / task retry price, where the
// balance must cover the charge before the upstream call) MUST gate on the
// balance: an insufficient wallet is rejected and never driven negative, and
// successive reservations accumulate the charged amount so Refund unwinds the full
// total. Regression for the image-quantity reservation that charged the org
// wallet unconditionally via Settle and could drive it (and the reseller cost
// wallet) negative.
func TestOrgWalletFundingPreConsumeGatesBalance(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.Organization{}, &model.OrgAccount{}, &model.Workspace{}))
	previousDB, previousRedis := model.DB, common.RedisEnabled
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB, common.RedisEnabled = db, false
	common.SetDatabaseTypes(common.DatabaseTypeSQLite, common.DatabaseTypeSQLite)
	t.Cleanup(func() {
		model.DB, common.RedisEnabled = previousDB, previousRedis
		common.SetDatabaseTypes(previousMain, previousLog)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.Create(&model.Organization{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 100}).Error)

	walletOf := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}

	// No workspace/member-budget rows: the member and workspace gates pass through
	// so the test isolates the wallet balance gate.
	funding := &OrgWalletFunding{orgId: 1, userId: 7}

	// Insufficient balance: reject, wallet untouched (never negative).
	err = funding.PreConsume(500)
	require.Error(t, err)
	assert.ErrorIs(t, err, errOrgWalletInsufficient)
	assert.Equal(t, 100, walletOf(1), "a rejected reserve must not mutate the wallet")
	assert.Equal(t, 0, funding.consumed)

	// Successive reservations accumulate consumed and debit the wallet additively.
	require.NoError(t, funding.PreConsume(60))
	assert.Equal(t, 40, walletOf(1))
	assert.Equal(t, 60, funding.consumed)
	require.NoError(t, funding.PreConsume(30))
	assert.Equal(t, 10, walletOf(1))
	assert.Equal(t, 90, funding.consumed, "second reserve accumulates, never overwrites")

	// A reserve beyond the remaining balance is rejected; the wallet never goes
	// negative (the core of the fix).
	err = funding.PreConsume(50)
	require.Error(t, err)
	assert.Equal(t, 10, walletOf(1), "wallet must never go negative on a pre-send reserve")
	assert.Equal(t, 90, funding.consumed)

	// Refund returns exactly the accumulated total.
	require.NoError(t, funding.Refund())
	assert.Equal(t, 100, walletOf(1))
	assert.Equal(t, 0, funding.consumed)

	// A discounted request is rounded once, on its whole standard amount, so
	// the wallet moves by what the usage rollup records: 36 at 0.9 is 32, where
	// rounding the reserve (5 -> 5) and the settlement (31 -> 28) apart took 33.
	discounted := &OrgWalletFunding{orgId: 1, userId: 7, discountRatio: 0.9}
	require.NoError(t, discounted.PreConsume(5))
	assert.Equal(t, 95, walletOf(1))
	require.NoError(t, discounted.Settle(31))
	assert.Equal(t, 100-32, walletOf(1))
	// A task settled later from its snapshot continues the same total.
	require.NoError(t, OrgWalletFundingFromSnapshot(discounted.Snapshot()).Settle(-36))
	assert.Equal(t, 100, walletOf(1))
}

// A reseller's customer that pays the platform itself is charged from its own
// wallet alone: the reseller's wallet is never reserved from, settled against
// or refunded to, even when it is empty, and the margin over the wholesale
// price lands in the usage rollup as the reseller's commission (negative when
// the customer's discount sits below the wholesale ratio).
func TestDirectPayCustomerLeavesResellerWalletAlone(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, db.Create(&model.Organization{Id: 1, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 1000, FundingMode: model.OrgFundingDirect}).Error)
	require.NoError(t, db.Create(&model.Organization{Id: 2, Name: "reseller", Type: model.OrgTypeReseller, Status: model.OrgStatusActive}).Error)

	walletOf := func(id int) int {
		var org model.Organization
		require.NoError(t, db.First(&org, id).Error)
		return org.WalletQuota
	}
	rollup := func() model.OrgUsageDaily {
		var rows []model.OrgUsageDaily
		require.NoError(t, db.Find(&rows).Error)
		require.Len(t, rows, 1)
		return rows[0]
	}

	funding := &OrgWalletFunding{orgId: 1, userId: 7, discountRatio: 0.9, resellerOrgId: 2, wholesaleRatio: 0.8, directPay: true}
	require.NoError(t, funding.PreConsume(500), "an empty reseller wallet does not stop a customer that pays for itself")
	assert.Equal(t, 1000-450, walletOf(1))
	assert.Equal(t, 0, walletOf(2))
	require.NoError(t, funding.Settle(100))
	assert.Equal(t, 1000-540, walletOf(1))
	assert.Equal(t, 0, walletOf(2))
	require.NoError(t, funding.Refund())
	assert.Equal(t, 1000, walletOf(1))
	assert.Equal(t, 0, walletOf(2))
	assert.True(t, funding.Snapshot().DirectPay, "a task settles the way its submission was funded")

	marked := &OrgWalletFunding{orgId: 1, userId: 7, resellerOrgId: 2, discountRatio: 1.5, wholesaleRatio: 1.2, directPay: true}
	require.NoError(t, marked.PreConsume(100))
	assert.Equal(t, 850, walletOf(1))
	assert.Equal(t, 0, walletOf(2))
	recordOrgUsageDaily(&relaycommon.RelayInfo{UserId: 7, OriginModelName: "markup", OrgId: 1, ResellerOrgId: 2, OrgDiscountRatio: 1.5, OrgWholesaleRatio: 1.2, OrgDirectPay: true}, 100, 0, 0)
	markup := rollup()
	assert.Equal(t, int64(150), markup.ChargedQuota)
	assert.Equal(t, int64(120), markup.CostQuota)
	assert.Equal(t, int64(30), markup.CommissionQuota)
	require.NoError(t, marked.Refund())
	require.NoError(t, db.Where("model_name = ?", "markup").Delete(&model.OrgUsageDaily{}).Error)

	// The settled request: customer price 900, wholesale 800, commission 100.
	recordOrgUsageDaily(&relaycommon.RelayInfo{
		UserId: 7, OriginModelName: "claude-opus", OrgId: 1, ResellerOrgId: 2,
		OrgDiscountRatio: 0.9, OrgWholesaleRatio: 0.8, OrgDirectPay: true,
	}, 1000, 10, 20)
	row := rollup()
	assert.Equal(t, int64(900), row.ChargedQuota)
	assert.Equal(t, int64(800), row.CostQuota)
	assert.Equal(t, int64(100), row.CommissionQuota)

	// A prepaid customer's margin never passes through the platform.
	require.NoError(t, db.Where("1 = 1").Delete(&model.OrgUsageDaily{}).Error)
	recordOrgUsageDaily(&relaycommon.RelayInfo{
		UserId: 7, OriginModelName: "claude-opus", OrgId: 1, ResellerOrgId: 2,
		OrgDiscountRatio: 0.9, OrgWholesaleRatio: 0.8,
	}, 1000, 10, 20)
	assert.Equal(t, int64(0), rollup().CommissionQuota)

	// A task's later settlement moves the commission with the amounts, and a
	// discount below the wholesale ratio makes it negative.
	require.NoError(t, db.Where("1 = 1").Delete(&model.OrgUsageDaily{}).Error)
	task := &model.Task{UserId: 7, Quota: 1000, SubmitTime: 1_700_000_000}
	task.Properties.OriginModelName = "seedance-2-5"
	task.PrivateData.BillingSource = BillingSourceOrgWallet
	task.PrivateData.OrgFunding = &model.TaskOrgFunding{
		OrgId: 1, UserId: 7, DiscountRatio: 0.7,
		ResellerOrgId: 2, WholesaleRatio: 0.8, DirectPay: true,
	}
	require.NoError(t, taskAdjustFunding(task, 100))
	assert.Equal(t, 1000-70, walletOf(1))
	assert.Equal(t, 0, walletOf(2))
	row = rollup()
	assert.Equal(t, int64(70), row.ChargedQuota)
	assert.Equal(t, int64(80), row.CostQuota)
	assert.Equal(t, int64(-10), row.CommissionQuota)
}

func TestTwoTierFunding(t *testing.T) {
	require.NoError(t, i18n.Init())
	db := orgFundingTestDB(t)
	require.NoError(t, db.Create(&[]model.Organization{
		{Id: 1, Name: "parent", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WalletQuota: 1000},
		{Id: 2, Name: "child", Type: model.OrgTypeReseller, ParentResellerId: 1, Status: model.OrgStatusActive, WalletQuota: 1000},
		{Id: 3, Name: "customer", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 1000},
	}).Error)
	balances := func(want ...int) {
		t.Helper()
		var got []int
		require.NoError(t, db.Model(&model.Organization{}).Order("id").Pluck("wallet_quota", &got).Error)
		assert.Equal(t, want, got)
	}
	tiny := &OrgWalletFunding{orgId: 3, userId: 42, resellerOrgId: 2, parentID: 1, parentRatio: .1, wholesaleRatio: .2, discountRatio: .4}
	require.NoError(t, tiny.PreConsume(1))
	require.NoError(t, tiny.PreConsume(1))
	balances(999, 999, 999)
	require.NoError(t, OrgWalletFundingFromSnapshot(tiny.Snapshot()).Refund())
	balances(1000, 1000, 1000)
	legacy := tiny.Snapshot()
	legacy.MinimumDebit = false
	legacy.StdConsumed, legacy.Consumed, legacy.ResellerConsumed = 1, 0, 0
	require.NoError(t, OrgWalletFundingFromSnapshot(legacy).Refund())
	balances(1000, 1000, 1000)
	for _, direct := range []bool{false, true} {
		f := &OrgWalletFunding{orgId: 3, userId: 42, resellerOrgId: 2, parentID: 1, parentRatio: 0.6, wholesaleRatio: 0.8, discountRatio: 1.15, directPay: direct}
		require.ErrorIs(t, f.PreConsume(900), errOrgWalletInsufficient)
		balances(1000, 1000, 1000)
		require.NoError(t, f.PreConsume(13))
		require.NoError(t, f.PreConsume(37))
		if direct {
			balances(1000, 1000, 942)
		} else {
			balances(970, 960, 942)
		}
		info := &relaycommon.RelayInfo{OrgId: 3, ResellerOrgId: 2, ParentResellerId: 1, OrgWholesaleRatio: 0.8, ParentRatio: 0.6, OrgDiscountRatio: 1.15, OrgDirectPay: direct, UserId: 42, OriginModelName: "model"}
		recordOrgUsageDaily(info, 50, 10, 8)
		task := &model.Task{UserId: 42, Quota: 50, SubmitTime: common.GetTimestamp()}
		task.Properties.OriginModelName = "model"
		task.PrivateData.OrgFunding = f.Snapshot()
		require.NoError(t, taskAdjustFunding(task, 50))
		if direct {
			balances(1000, 1000, 885)
		} else {
			balances(940, 920, 885)
		}
		var row model.OrgUsageDaily
		require.NoError(t, db.First(&row).Error)
		assert.Equal(t, int64(60), row.ParentCostQuota)
		assert.Equal(t, int64(80), row.CostQuota)
		assert.Equal(t, int64(115), row.ChargedQuota)
		if direct {
			assert.Equal(t, int64(20), row.ParentCommissionQuota)
			assert.Equal(t, int64(35), row.CommissionQuota)
		} else {
			assert.Zero(t, row.ParentCommissionQuota)
			assert.Zero(t, row.CommissionQuota)
		}
		task.Quota = 100
		require.NoError(t, taskAdjustFunding(task, -100))
		balances(1000, 1000, 1000)
		require.NoError(t, db.First(&row).Error)
		assert.Zero(t, row.ParentCostQuota)
		assert.Zero(t, row.ParentCommissionQuota)
		assert.Zero(t, row.CostQuota)
		assert.Zero(t, row.ChargedQuota)
		assert.Zero(t, row.CommissionQuota)
	}
	for _, id := range []int{1, 2, 3} {
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("wallet_quota", -1).Error)
		for _, quota := range []int{1, 100} {
			f := &OrgWalletFunding{orgId: 3, userId: 42, resellerOrgId: 2, parentID: 1, parentRatio: 0.1, wholesaleRatio: 0.2, discountRatio: 0.3}
			err := f.PreConsume(quota)
			require.Error(t, err)
			assert.Equal(t, id, f.failedOrgID)
			assert.Equal(t, 403, orgReserveError(i18n.LangEn, err).StatusCode)
			if id == 3 {
				assert.ErrorIs(t, err, errOrgWalletInsufficient)
			} else {
				assert.ErrorIs(t, err, errResellerBalanceInsufficient)
			}
		}
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("wallet_quota", 1000).Error)
		balances(1000, 1000, 1000)
	}
	own := &OrgWalletFunding{orgId: 2, parentID: 1, parentRatio: 0.6, discountRatio: 0.8, userId: 42}
	for _, id := range []int{1, 2} {
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("wallet_quota", 0).Error)
		require.Error(t, own.PreConsume(0))
		assert.Equal(t, id, own.failedOrgID)
		err := own.PreConsume(100)
		if id == 1 {
			require.ErrorIs(t, err, errResellerBalanceInsufficient)
		} else {
			require.ErrorIs(t, err, errOrgWalletInsufficient)
		}
		assert.Equal(t, id, own.failedOrgID)
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("wallet_quota", 1000).Error)
		balances(1000, 1000, 1000)
	}
	require.NoError(t, own.PreConsume(100))
	balances(940, 920, 1000)
	require.NoError(t, own.Refund())
	require.NoError(t, own.Refund())
	balances(1000, 1000, 1000)
}

func TestTwoTierWorkspacePricing(t *testing.T) {
	db := orgFundingTestDB(t)
	require.NoError(t, i18n.Init())
	require.NoError(t, db.AutoMigrate(&model.WorkspaceToken{}, &model.ResellerCustomerLink{}))
	require.NoError(t, db.Create(&[]model.Organization{
		{Id: 1, Name: "Primary", WalletQuota: 1000, Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WholesaleRatios: `{"chat":0.6}`},
		{Id: 2, Name: "Secondary", WalletQuota: 1000, Type: model.OrgTypeReseller, Status: model.OrgStatusActive, ParentResellerId: 1, WholesaleRatios: `{"*":0.8}`},
		{Id: 3, Name: "Customer", WalletQuota: 1000, Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, RetailDiscounts: `{"chat":0.9}`},
	}).Error)
	require.NoError(t, db.Create(&model.ResellerCustomerLink{ResellerOrgId: 2, CustomerOrgId: 3}).Error)
	require.NoError(t, db.Create(&model.Workspace{Id: 4, OrgId: 3, Status: model.OrgStatusActive}).Error)
	const token = 771155
	model.InvalidateTokenWorkspaceCache(token)
	t.Cleanup(func() { model.InvalidateTokenWorkspaceCache(token) })
	require.NoError(t, db.Create(&model.WorkspaceToken{OrgId: 3, WorkspaceId: 4, TokenId: token}).Error)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	info := &relaycommon.RelayInfo{UserId: 9, TokenId: token, OriginModelName: "chat-pro"}
	session, apiErr := tryOrgBillingSession(c, info, 0)
	require.Nil(t, apiErr)
	require.NotNil(t, session)
	snapshot := session.OrgFunding()
	require.NotNil(t, snapshot)
	assert.Equal(t, 1, snapshot.ParentResellerId)
	assert.Equal(t, 2, snapshot.ResellerOrgId)
	assert.Equal(t, 0.6, snapshot.ParentRatio)
	assert.Equal(t, 0.8, snapshot.WholesaleRatio)
	assert.Equal(t, 0.9, snapshot.DiscountRatio)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Update("allowed_models", `["other"]`).Error)
	model.InvalidateTokenWorkspaceCache(token)
	_, denied := tryOrgBillingSession(c, info, 0)
	require.NotNil(t, denied)
	assert.Equal(t, 403, denied.StatusCode)
	assert.Equal(t, types.ErrorCodeAccessDenied, denied.GetErrorCode())
	assert.Contains(t, denied.Error(), i18n.T(c, i18n.MsgOrgModelDenied))
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Update("allowed_models", "").Error)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 3).Update("funding_mode", model.OrgFundingDirect).Error)
	for _, id := range []int{1, 2, 3} {
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("status", model.OrgStatusSuspended).Error)
		model.InvalidateTokenWorkspaceCache(token)
		_, e := tryOrgBillingSession(c, info, 0)
		if id == 3 {
			require.NotNil(t, e)
			assert.Equal(t, 403, e.StatusCode)
		} else {
			require.Nil(t, e)
		}
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", id).Update("status", model.OrgStatusActive).Error)
	}
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 3).Update("funding_mode", "").Error)
	model.InvalidateTokenWorkspaceCache(token)
	parent := db.Model(&model.Organization{}).Where("id = ?", 1)
	require.NoError(t, parent.Updates(map[string]any{"allowed_models": `["gpt-4o-gizmo-*"]`, "wholesale_ratios": `{"*":0.6}`}).Error)
	info.OriginModelName = "gpt-4o-gizmo-abc"
	_, apiErr = tryOrgBillingSession(c, info, 0)
	require.Nil(t, apiErr)
	info.OriginModelName = "chat-pro"
	_, apiErr = tryOrgBillingSession(c, info, 0)
	require.NotNil(t, apiErr)
	assert.Equal(t, 403, apiErr.StatusCode)
	require.NoError(t, parent.Updates(map[string]any{"allowed_models": "", "wholesale_ratios": `{"chat":0.6}`}).Error)
	for _, change := range []struct {
		id           int
		field, value string
		blocked      bool
	}{
		{3, "retail_discounts", `{"chat":0.7}`, true},
		{3, "retail_discounts", `{"chat":0.9}`, false},
		{1, "wholesale_ratios", `{"chat":0.85}`, true},
		{1, "wholesale_ratios", `{"chat":0.6}`, false},
		{1, "status", model.OrgStatusSuspended, true},
	} {
		require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", change.id).Update(change.field, change.value).Error)
		_, apiErr = tryOrgBillingSession(c, info, 0)
		if change.blocked {
			require.NotNil(t, apiErr)
			assert.Equal(t, 403, apiErr.StatusCode)
		} else {
			require.Nil(t, apiErr)
		}
	}

	// A primary price increase must not silently invert its direct customer's margin.
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Updates(map[string]any{"parent_reseller_id": 0, "wholesale_ratios": `{"*":0.95}`}).Error)
	_, apiErr = tryOrgBillingSession(c, info, 0)
	require.NotNil(t, apiErr)
	assert.Equal(t, 403, apiErr.StatusCode)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Update("parent_reseller_id", 1).Error)
	// A direct-funded secondary has no dependency on the primary wallet, even if
	// the primary is suspended. Its model quote and route limits still apply.
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Updates(map[string]any{"direct_wallet": true, "direct_quota": 100, "wallet_quota": 400, "wholesale_ratios": `{"*":0.8,"=chat-pro":0.75}`}).Error)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 3).Update("wallet_quota", 200).Error)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	require.NoError(t, db.Create(&model.Token{Id: token, UserId: 9, RemainQuota: 1000}).Error)
	session, apiErr = tryOrgBillingSession(c, info, 100)
	require.Nil(t, apiErr)
	snapshot = session.OrgFunding()
	require.NotNil(t, snapshot)
	assert.Zero(t, snapshot.ParentResellerId)
	assert.Zero(t, info.ParentResellerId)
	assert.Equal(t, 2, snapshot.DirectDistributorId)
	assert.Equal(t, 75, snapshot.ResellerConsumed)
	assert.Equal(t, 90, snapshot.Consumed)
	var child model.Organization
	require.NoError(t, db.First(&child, 2).Error)
	assert.Equal(t, 25, child.DirectQuota)
	assert.Equal(t, 400, child.WalletQuota)
	_, apiErr = tryOrgBillingSession(c, info, 100)
	require.NotNil(t, apiErr)
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Update("direct_wallet", false).Error)
	require.NoError(t, OrgWalletFundingFromSnapshot(snapshot).Refund())
	var all []model.Organization
	require.NoError(t, db.Order("id").Find(&all).Error)
	require.Len(t, all, 3)
	assert.Equal(t, 1000, all[0].WalletQuota)
	assert.Equal(t, 400, all[1].WalletQuota)
	assert.Equal(t, 100, all[1].DirectQuota)
	assert.Equal(t, 200, all[2].WalletQuota)

	// A distributor's own key pays only its own model-specific cost.
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Update("direct_wallet", true).Error)
	own := &OrgWalletFunding{orgId: 2, userId: 9, directID: 2, discountRatio: 0.75}
	require.NoError(t, own.PreConsume(100))
	require.NoError(t, own.Settle(-20))
	require.NoError(t, db.First(&child, 2).Error)
	assert.Equal(t, 40, child.DirectQuota)
	assert.Equal(t, 400, child.WalletQuota)
	require.NoError(t, OrgWalletFundingFromSnapshot(own.Snapshot()).Refund())
	require.NoError(t, db.First(&child, 2).Error)
	assert.Equal(t, 100, child.DirectQuota)
	// The parent pays only from its selected account, including when the
	// secondary spends an allowance. An old task must refund the original hold.
	require.NoError(t, db.Model(&model.Organization{}).Where("id = ?", 2).Updates(map[string]any{"direct_wallet": false, "direct_quota": 0}).Error)
	for _, direct := range []bool{true, false} {
		primary := model.Organization{Id: 1}
		balances := map[string]any{"status": model.OrgStatusActive, "direct_wallet": direct, "platform_wallet": !direct, "wallet_quota": 0, "direct_quota": 0, "platform_quota": 0}
		column := "platform_quota"
		if direct {
			column = "direct_quota"
		}
		balances[column] = 60
		require.NoError(t, db.Model(&primary).Updates(balances).Error)
		session, apiErr = tryOrgBillingSession(c, info, 100)
		require.Nil(t, apiErr)
		snapshot = session.OrgFunding()
		require.NotNil(t, snapshot)
		require.NoError(t, db.First(&primary, 1).Error)
		assert.Zero(t, primary.SpendingBalance())
		_, apiErr = tryOrgBillingSession(c, info, 1)
		require.NotNil(t, apiErr)
		require.NoError(t, db.Model(&primary).Updates(map[string]any{"direct_wallet": !direct, "platform_wallet": direct}).Error)
		require.NoError(t, OrgWalletFundingFromSnapshot(snapshot).Refund())
		require.NoError(t, db.First(&primary, 1).Error)
		assert.Zero(t, primary.SpendingBalance())
		assert.Equal(t, 60, primary.DirectQuota+primary.PlatformQuota)
		assert.Zero(t, primary.WalletQuota)
	}

}

func TestTaskBudgetMonth(t *testing.T) {
	db := orgFundingTestDB(t)
	org := model.Organization{Name: "rollover", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive, WalletQuota: 1000}
	require.NoError(t, db.Create(&org).Error)
	account := model.OrgAccount{OrgId: org.Id, UserId: 7}
	require.NoError(t, db.Create(&account).Error)
	funding := &OrgWalletFunding{orgId: org.Id, userId: 7, discountRatio: 1, budgetPeriod: "202501"}
	require.NoError(t, funding.PreConsume(100))
	snapshot := funding.Snapshot()
	require.Equal(t, model.BudgetPeriod("202501"), snapshot.BudgetPeriod)
	require.NoError(t, db.Model(&account).Updates(map[string]any{"period_key": "202502", "period_spend": 24}).Error)
	restored := OrgWalletFundingFromSnapshot(snapshot)
	require.NoError(t, restored.Settle(25))
	require.NoError(t, restored.Refund())
	require.NoError(t, db.First(&org, org.Id).Error)
	assert.Equal(t, 1000, org.WalletQuota)
	require.NoError(t, db.First(&account, account.Id).Error)
	assert.Equal(t, "202502", account.PeriodKey)
	assert.EqualValues(t, 24, account.PeriodSpend)
	snapshot.BudgetPeriod = ""
	assert.Equal(t, model.BudgetPeriod("202501"), taskOrgFundingAt(snapshot, 100, 1735689600).budgetPeriod)
}
