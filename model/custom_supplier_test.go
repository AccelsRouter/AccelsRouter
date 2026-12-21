package model

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestParseSupplierMoney(t *testing.T) {
	for _, tc := range []struct {
		input string
		want  SupplierMoney
		ok    bool
	}{
		{"0", 0, true},
		{"500000", 50000000, true},
		{"12.5", 1250, true},
		{"12.05", 1205, true},
		{"12.", 0, false},
		{"12.345", 0, false},
		{"-1", 0, false},
		{"1e3", 0, false},
		{"", 0, false},
	} {
		t.Run(tc.input, func(t *testing.T) {
			got, err := ParseSupplierMoney(tc.input)
			if !tc.ok {
				assert.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
	encoded, err := common.Marshal(SupplierMoney(1205))
	require.NoError(t, err)
	assert.Equal(t, `"12.05"`, string(encoded))
}

// TestNormalizeSupplierModelsQuantity covers the column added after the model
// nature: the available quantity.
func TestNormalizeSupplierModelsQuantity(t *testing.T) {
	quantity := 12.345
	models, err := normalizeSupplierModels([]SupplierModel{{
		ModelName: "claude-opus-5", Source: "official", AvailableQuantity: &quantity,
	}})
	require.NoError(t, err)
	require.Len(t, models, 1)
	require.NotNil(t, models[0].AvailableQuantity)
	assert.Equal(t, 12.35, *models[0].AvailableQuantity, "amounts round to hundredths")

	kept, err := normalizeSupplierModels([]SupplierModel{{AvailableQuantity: &quantity}})
	require.NoError(t, err)
	assert.Len(t, kept, 1, "a row that only carries the new field is not blank")

	// The official key is a nature of its own.
	keyed, err := normalizeSupplierModels([]SupplierModel{{ModelName: "m", Source: "official_key"}})
	require.NoError(t, err)
	assert.Equal(t, "official_key", keyed[0].Source)

	negative := -1.0
	_, err = normalizeSupplierModels([]SupplierModel{{ModelName: "m", AvailableQuantity: &negative}})
	assert.Error(t, err, "a negative available quantity is rejected")
}

func TestSupplierMissingFieldsAndLowBalance(t *testing.T) {
	yes := true
	discount := 75.0
	prepaid, remaining := SupplierMoney(50000000), SupplierMoney(6200000)
	complete := Supplier{LegalName: "L", ShortName: "S", BizContact: "c", Status: SupplierStatusActive, Owner: "o", SignEntity: "sg", GstApplicable: &yes, GstRate: &discount}
	models := []SupplierModel{{ModelName: "m", Variant: "@AWS", Source: "cloud_resale", DiscountPct: &discount}}
	contract := SupplierContract{EndDate: "2027-03-14", AutoRenew: &yes, NoticePeriod: "30d", Currency: "USD", PayMode: "prepaid", PrepaidAmount: &prepaid, RemainingAmount: &remaining, LowBalancePct: 20}

	assert.Empty(t, SupplierMissingFields(&complete, models, &contract))
	assert.True(t, contract.LowBalance(), "12.4% remaining is under the 20% threshold")

	gstUnanswered := complete
	gstUnanswered.GstApplicable = nil
	assert.Equal(t, []string{"gst_applicable", "models", "contract"}, SupplierMissingFields(&gstUnanswered, nil, nil))

	prepaidWithoutAmounts := contract
	prepaidWithoutAmounts.PrepaidAmount, prepaidWithoutAmounts.RemainingAmount = nil, nil
	incompleteRow := []SupplierModel{{ModelName: "m"}}
	assert.Equal(t,
		[]string{"models.1.variant", "models.1.source", "models.1.discount_pct", "contract.prepaid_amount"},
		SupplierMissingFields(&complete, incompleteRow, &prepaidWithoutAmounts))
	assert.False(t, prepaidWithoutAmounts.LowBalance())
}

var supplierTestTables = []any{&Supplier{}, &SupplierModel{}, &SupplierContract{}, &SupplierContractSeq{}, &SupplierAttachment{}, &SupplierModelSearchLog{}, &SupplierChannel{}, &SupplierContractModel{}, &Channel{}, &User{}, &BdCompany{}, &BdLead{}, &BdLeadModel{}}

// TestSupplierDatabaseMatrix covers migrations, contract numbering, voiding
// and model comparison on every supported database.
func TestSupplierDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{TablePrefix: "supplier_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousType, previousModelNames := DB, common.MainDatabaseType(), supplierBdModelNames
			DB = db
			supplierBdModelNames = func() ([]string, error) { return []string{"claude-sonnet-4.6", "gpt-4o"}, nil }
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			t.Cleanup(func() {
				require.NoError(t, db.Migrator().DropTable(supplierTestTables...))
				DB = previousDB
				supplierBdModelNames = previousModelNames
				common.SetMainDatabaseType(previousType)
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.Migrator().DropTable(supplierTestTables...))
			// Running the migration twice proves it is idempotent.
			require.NoError(t, db.AutoMigrate(supplierTestTables...))
			require.NoError(t, db.AutoMigrate(supplierTestTables...))

			runSupplierContractScenario(t)
			runSupplierCompareScenario(t)
			runSupplierChannelScenario(t)
			runSupplierChannelSyncScenario(t)
			runSupplierToBdLeadScenario(t)
			runSupplierExportScenario(t)
		})
	}
}

func runSupplierContractScenario(t *testing.T) {
	yes := true
	discount := 75.0
	available := 250000.0
	supplier, err := CreateSupplier(&Supplier{LegalName: "Example Ltd", ShortName: "Example", GstApplicable: &yes}, []SupplierModel{
		{ModelName: "claude-opus-5", Variant: "@AWS", Source: "official_key", DiscountPct: &discount, AvailableQuantity: &available, Enabled: true},
		{},
	}, 7)
	require.NoError(t, err)
	assert.Equal(t, "B-001", supplier.Code, "the code is the BD supplier company code")
	assert.Equal(t, SupplierStatusPotential, supplier.Status)

	year := time.Now().In(supplierContractZone).Year() % 100
	preview, err := PreviewSupplierContractNo(supplier.Id, "GW", SupplierContractFramework, 0)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("ACL-P-GW-FA-%02d-0001", year), preview)

	framework, err := CreateSupplierContract(supplier.Id, &SupplierContract{BusinessLine: "GW", ContractType: SupplierContractFramework, PayMode: "prepaid"}, 7)
	require.NoError(t, err)
	assert.Equal(t, preview, framework.ContractNo)
	assert.True(t, framework.IsCurrent, "the first contract becomes current")
	assert.EqualValues(t, defaultLowBalancePct, framework.LowBalancePct)

	single, err := CreateSupplierContract(supplier.Id, &SupplierContract{BusinessLine: "MA", ContractType: SupplierContractSingle}, 7)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("ACL-P-MA-SA-%02d-0002", year), single.ContractNo)
	assert.False(t, single.IsCurrent)

	order, err := CreateSupplierContract(supplier.Id, &SupplierContract{BusinessLine: "CO", ContractType: SupplierContractOrder, ParentContractId: framework.Id}, 7)
	require.NoError(t, err)
	assert.Equal(t, framework.ContractNo+"-O01", order.ContractNo, "orders take the framework number and do not use the main counter")
	assert.Equal(t, "GW", order.BusinessLine, "orders inherit the framework business line")

	_, err = CreateSupplierContract(supplier.Id, &SupplierContract{ContractType: SupplierContractOrder, ParentContractId: single.Id}, 7)
	assert.Error(t, err, "an order must belong to a framework agreement")

	_, err = VoidSupplierContract(framework.Id, "wrong line", 7)
	assert.Error(t, err, "a framework with active orders cannot be voided")
	_, err = VoidSupplierContract(order.Id, "duplicate", 7)
	require.NoError(t, err)
	voided, err := VoidSupplierContract(framework.Id, "wrong line", 7)
	require.NoError(t, err)
	assert.False(t, voided.IsCurrent)
	_, _, err = UpdateSupplierContract(framework.Id, &SupplierContract{EndDate: "2027-01-01"}, 7)
	assert.Error(t, err, "a voided contract cannot be changed")

	replacement, err := CreateSupplierContract(supplier.Id, &SupplierContract{BusinessLine: "GW", ContractType: SupplierContractFramework}, 7)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("ACL-P-GW-FA-%02d-0003", year), replacement.ContractNo, "voided numbers are never reused")
	assert.True(t, replacement.IsCurrent, "the supplier had no current contract after the void")

	_, err = SetCurrentSupplierContract(single.Id, 7)
	require.NoError(t, err)
	var currentIDs []int
	require.NoError(t, DB.Model(&SupplierContract{}).Where("supplier_id = ? AND is_current = ?", supplier.Id, true).Pluck("id", &currentIDs).Error)
	assert.Equal(t, []int{single.Id}, currentIDs)

	prepaid, remaining := SupplierMoney(20000000), SupplierMoney(12800000)
	_, updated, err := UpdateSupplierContract(single.Id, &SupplierContract{
		BusinessLine: "TL", EndDate: "2027-01-09", AutoRenew: &yes, NoticePeriod: "15d", Currency: "USDT",
		PayMode: "prepaid", PrepaidAmount: &prepaid, RemainingAmount: &remaining, LowBalancePct: 70,
	}, 7)
	require.NoError(t, err)
	assert.Equal(t, "MA", updated.BusinessLine, "the business line is fixed once numbered")
	assert.True(t, updated.LowBalance())

	detail, err := GetSupplierDetail(supplier.Id)
	require.NoError(t, err)
	assert.Len(t, detail.Models, 1, "blank model rows are dropped")
	require.NotNil(t, detail.Models[0].AvailableQuantity)
	assert.EqualValues(t, 250000, *detail.Models[0].AvailableQuantity, "the available quantity survives the database round trip")
	assert.Equal(t, "official_key", detail.Models[0].Source, "the nature survives the database round trip")
	assert.Len(t, detail.Contracts, 4)

	// Clearing the quantity must reach the database, not keep the old one.
	cleared := detail.Models[0]
	cleared.AvailableQuantity = nil
	_, _, err = UpdateSupplier(supplier.Id, &detail.Supplier, []SupplierModel{cleared}, 7)
	require.NoError(t, err)
	updatedDetail, err := GetSupplierDetail(supplier.Id)
	require.NoError(t, err)
	require.Len(t, updatedDetail.Models, 1)
	assert.Nil(t, updatedDetail.Models[0].AvailableQuantity, "a cleared quantity is stored as empty")
	require.NotNil(t, detail.Contracts[2].PrepaidAmount)
	assert.Equal(t, prepaid, *detail.Contracts[2].PrepaidAmount, "amounts survive the database round trip")
	require.NotNil(t, detail.GstRate)
	assert.EqualValues(t, 9, *detail.GstRate, "charging GST stores the 9% rate")

	items, total, err := SearchSuppliers("OPUS", "", 0, 10)
	require.NoError(t, err)
	assert.EqualValues(t, 1, total, "the keyword matches model names case-insensitively")
	require.Len(t, items, 1)
	assert.True(t, items[0].LowBalance)
	require.NotNil(t, items[0].Current)
	assert.Equal(t, single.ContractNo, items[0].Current.ContractNo)
}

func runSupplierCompareScenario(t *testing.T) {
	cheap, dear := 55.0, 80.0
	_, err := CreateSupplier(&Supplier{ShortName: "Relay", Status: SupplierStatusTrial}, []SupplierModel{
		{ModelName: "gpt-5.6-sol", Source: "third_party_relay", DiscountPct: &cheap, Enabled: true},
	}, 7)
	require.NoError(t, err)
	_, err = CreateSupplier(&Supplier{ShortName: "Cloud", Status: SupplierStatusActive}, []SupplierModel{
		{ModelName: "gpt-5.6-sol", Source: "cloud_resale", DiscountPct: &dear, Enabled: true},
		{ModelName: "gpt-5.4-nano", Source: "cloud_resale", DiscountPct: &dear, Enabled: false},
	}, 7)
	require.NoError(t, err)
	_, err = CreateSupplier(&Supplier{ShortName: "Gone", Status: SupplierStatusTerminated}, []SupplierModel{
		{ModelName: "gpt-5.6-sol", DiscountPct: &cheap, Enabled: true},
	}, 7)
	require.NoError(t, err)

	require.NoError(t, RecordSupplierModelSearch(1, "gpt-5.6-sol"))
	require.NoError(t, RecordSupplierModelSearch(1, "gpt-5.6-sol"))
	require.NoError(t, RecordSupplierModelSearch(2, "gpt-5.6-sol"))

	catalog, err := SupplierModelCatalog("", 30, 10)
	require.NoError(t, err)
	require.NotEmpty(t, catalog)
	assert.Equal(t, "gpt-5.6-sol", catalog[0].ModelName)
	assert.Equal(t, 2, catalog[0].SearchCount, "repeat searches by one user on one day count once")
	assert.Equal(t, 2, catalog[0].SupplierCount, "terminated suppliers are excluded")
	for _, item := range catalog {
		assert.NotEqual(t, "gpt-5.4-nano", item.ModelName, "disabled model rows are not offered")
	}

	offers, err := CompareSupplierModel("gpt-5.6-sol", "discount")
	require.NoError(t, err)
	require.Len(t, offers, 2)
	assert.Equal(t, "Relay", offers[0].SupplierName)
	assert.True(t, offers[0].Best)
	assert.False(t, offers[1].Best)
}

// runSupplierChannelScenario covers stable model ids across saves, contract
// model links, channel binding and pulling, owners and name matching.
func runSupplierChannelScenario(t *testing.T) {
	owner := User{Username: "ops", AffCode: "supplier-test-1", DisplayName: "Ops Lead", Role: common.RoleAdminUser, Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&owner).Error)
	member := User{Username: "member", AffCode: "supplier-test-2", Role: common.RoleCommonUser, Status: common.UserStatusEnabled}
	require.NoError(t, DB.Create(&member).Error)

	_, err := CreateSupplier(&Supplier{ShortName: "Nope", OwnerId: member.Id}, nil, 7)
	assert.Error(t, err, "the owner must be an admin")

	discount := 70.0
	s, err := CreateSupplier(&Supplier{LegalName: "Bound Cloud Ltd", ShortName: "Bound", OwnerId: owner.Id}, []SupplierModel{
		{ModelName: "glm-5.3", Variant: "Domestic", Source: "cloud_resale", DiscountPct: &discount, Enabled: true},
	}, 7)
	require.NoError(t, err)
	assert.Equal(t, "Ops Lead", s.Owner, "the owner's name is stored with the record")

	matches, err := MatchSuppliers("  bound cloud ltd ")
	require.NoError(t, err)
	require.NotEmpty(t, matches)
	assert.Equal(t, s.Id, matches[0].Id)
	assert.True(t, matches[0].Exact)

	ch1 := Channel{Name: "relay-a", Models: "glm-5.3, kimi-k3,kimi-k3", Status: 1}
	ch2 := Channel{Name: "relay-b", Models: "qwen3.8-max", Status: 1}
	require.NoError(t, DB.Create(&ch1).Error)
	require.NoError(t, DB.Create(&ch2).Error)
	require.NoError(t, SetSupplierChannels(s.Id, []int{ch1.Id}, 7))

	other, err := CreateSupplier(&Supplier{ShortName: "Other"}, nil, 7)
	require.NoError(t, err)
	assert.Error(t, SetSupplierChannels(other.Id, []int{ch1.Id}, 7), "a channel belongs to one supplier")

	result, err := PullSupplierChannelModels(s.Id, ch1.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{Added: 1, Linked: 1, Total: 2}, result, "glm-5.3 is linked; kimi-k3 is added once")
	result, err = PullSupplierChannelModels(s.Id, ch1.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{Total: 2}, result, "syncing again is idempotent")
	_, err = PullSupplierChannelModels(s.Id, ch2.Id, 7)
	assert.Error(t, err, "only bound channels can be pulled")

	detail, err := GetSupplierDetail(s.Id)
	require.NoError(t, err)
	require.Len(t, detail.Models, 2)
	require.Len(t, detail.Channels, 1)
	assert.Equal(t, 2, detail.Channels[0].ModelCount)
	glm, kimi := detail.Models[0], detail.Models[1]
	assert.Equal(t, ch1.Id, glm.ChannelId)
	assert.Contains(t, detail.MissingFields, "models.2.discount_pct", "pulled rows still need their terms")

	contract, err := CreateSupplierContract(s.Id, &SupplierContract{BusinessLine: "GW", ContractType: SupplierContractSingle, ModelIds: []int{glm.Id, kimi.Id}}, 7)
	require.NoError(t, err)
	assert.Equal(t, []int{glm.Id, kimi.Id}, contract.ModelIds)

	var foreign []int
	require.NoError(t, DB.Model(&SupplierModel{}).Where("supplier_id <> ?", s.Id).Limit(1).Pluck("id", &foreign).Error)
	require.NotEmpty(t, foreign)
	_, err = CreateSupplierContract(s.Id, &SupplierContract{BusinessLine: "GW", ContractType: SupplierContractSingle, ModelIds: foreign}, 7)
	assert.Error(t, err, "a contract covers only its supplier's models")

	// Saving the supplier keeps the ids of listed rows; a dropped row loses its links.
	glm.DiscountPct = &discount
	_, _, err = UpdateSupplier(s.Id, &detail.Supplier, []SupplierModel{glm}, 7)
	require.NoError(t, err)
	detail, err = GetSupplierDetail(s.Id)
	require.NoError(t, err)
	require.Len(t, detail.Models, 1)
	assert.Equal(t, glm.Id, detail.Models[0].Id)
	require.Len(t, detail.Contracts, 1)
	assert.Equal(t, []int{glm.Id}, detail.Contracts[0].ModelIds)

	offers, err := SupplierChannelOffers([]int{ch1.Id, ch2.Id})
	require.NoError(t, err)
	require.Len(t, offers, 1)
	assert.Equal(t, "Bound", offers[0].SupplierName)
	assert.Equal(t, "glm-5.3", offers[0].ModelName)
	require.NotNil(t, offers[0].DiscountPct)

	require.NoError(t, SetSupplierChannels(s.Id, nil, 7))
	detail, err = GetSupplierDetail(s.Id)
	require.NoError(t, err)
	assert.Empty(t, detail.Channels)
	assert.Equal(t, 0, detail.Models[0].ChannelId, "unbinding keeps the row but drops its channel")
}

// runSupplierChannelSyncScenario protects removal, preservation and empty-list
// semantics across the supported database matrix. It never contacts an upstream.
func runSupplierChannelSyncScenario(t *testing.T) {
	t.Helper()
	s, err := CreateSupplier(&Supplier{ShortName: "Sync Scope"}, nil, 7)
	require.NoError(t, err)
	first := Channel{Name: "sync-first", Models: " keep, fresh, fresh, "}
	second := Channel{Name: "sync-second", Models: "elsewhere"}
	require.NoError(t, DB.Create(&first).Error)
	require.NoError(t, DB.Create(&second).Error)
	require.NoError(t, SetSupplierChannels(s.Id, []int{first.Id, second.Id}, 7))
	discount, quantity, concurrency := 72.5, 900.0, 4
	rows := []SupplierModel{
		{SupplierId: s.Id, ModelName: "keep", ChannelId: first.Id, Variant: "custom", DiscountPct: &discount, AvailableQuantity: &quantity, Concurrency: &concurrency, Tested: true, Enabled: false, Remark: "retained terms", Sort: 10},
		{SupplierId: s.Id, ModelName: "obsolete", ChannelId: first.Id, Enabled: true, Sort: 11},
		{SupplierId: s.Id, ModelName: "elsewhere", ChannelId: second.Id, Enabled: true, Sort: 12},
		{SupplierId: s.Id, ModelName: "manual", Enabled: true, Sort: 13},
	}
	require.NoError(t, DB.Create(&rows).Error)
	contract, err := CreateSupplierContract(s.Id, &SupplierContract{BusinessLine: "GW", ContractType: SupplierContractSingle, ModelIds: []int{rows[0].Id, rows[1].Id}}, 7)
	require.NoError(t, err)

	result, err := PullSupplierChannelModels(s.Id, first.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{Added: 1, Removed: 1, Total: 2}, result)
	var kept SupplierModel
	require.NoError(t, DB.First(&kept, rows[0].Id).Error)
	assert.Equal(t, rows[0], kept, "the surviving row keeps its id and all manually edited terms")
	assert.ErrorIs(t, DB.First(&SupplierModel{}, rows[1].Id).Error, gorm.ErrRecordNotFound)
	var covered []int
	require.NoError(t, DB.Model(&SupplierContractModel{}).Where("contract_id = ?", contract.Id).Pluck("supplier_model_id", &covered).Error)
	assert.Equal(t, []int{rows[0].Id}, covered, "obsolete contract links are removed")
	var fresh SupplierModel
	require.NoError(t, DB.Where("supplier_id = ? AND model_name = ?", s.Id, "fresh").First(&fresh).Error)
	assert.Equal(t, 14, fresh.Sort, "new rows follow the highest existing sort value")
	result, err = PullSupplierChannelModels(s.Id, first.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{Total: 2}, result)
	var freshAgain SupplierModel
	require.NoError(t, DB.First(&freshAgain, fresh.Id).Error)
	assert.Equal(t, fresh, freshAgain, "repeated sync does not replace existing rows")

	require.NoError(t, DB.Model(&Channel{}).Where("id = ?", first.Id).Update("models", " , ").Error)
	result, err = PullSupplierChannelModels(s.Id, first.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{Removed: 2}, result)
	remaining, err := GetSupplierModels(s.Id)
	require.NoError(t, err)
	assert.Equal(t, []SupplierModel{rows[2], rows[3]}, remaining, "other channels and unrelated manual rows survive")
	result, err = PullSupplierChannelModels(s.Id, first.Id, 7)
	require.NoError(t, err)
	assert.Equal(t, SupplierChannelModelSync{}, result, "empty-list sync is idempotent")

	unbound := Channel{Name: "sync-unbound", Models: "manual"}
	require.NoError(t, DB.Create(&unbound).Error)
	_, err = PullSupplierChannelModels(s.Id, unbound.Id, 7)
	require.Error(t, err)
	after, err := GetSupplierModels(s.Id)
	require.NoError(t, err)
	assert.Equal(t, remaining, after, "a refused sync does not change any model")
}

// runSupplierToBdLeadScenario checks that a new supplier opens a purchase
// lead of the same name once, with its owner and the accepted models.
func runSupplierToBdLeadScenario(t *testing.T) {
	t.Helper()
	owner := User{Username: "bd_sync_owner", DisplayName: "Sync Owner", Password: "x", Role: common.RoleAdminUser, AffCode: "bdsync1"}
	require.NoError(t, DB.Create(&owner).Error)
	rate := 80.0
	s, err := CreateSupplier(&Supplier{LegalName: "Mirror Cloud Pte Ltd", ShortName: "Mirror", OwnerId: owner.Id}, []SupplierModel{
		{ModelName: "claude-sonnet-4.6", Variant: "official", DiscountPct: &rate},
		{ModelName: "not-in-model-list"},
	}, 7)
	require.NoError(t, err)

	var leads []BdLead
	require.NoError(t, DB.Where("side = ? AND company = ?", BdSideBuy, "Mirror").Find(&leads).Error)
	require.Len(t, leads, 1)
	lead := leads[0]
	assert.Equal(t, BdStages[0], lead.Stage)
	assert.Equal(t, owner.Id, lead.OwnerId)
	assert.Equal(t, s.Owner, lead.OwnerName)
	assert.Equal(t, 7, lead.CreatedBy)
	assert.NotEmpty(t, lead.Code)
	var models []BdLeadModel
	require.NoError(t, DB.Where("lead_id = ?", lead.Id).Find(&models).Error)
	require.Len(t, models, 1, "models outside the system model list are left out")
	assert.Equal(t, "claude-sonnet-4.6", models[0].Model)
	assert.Equal(t, "official", models[0].ModelClass)
	require.NotNil(t, models[0].PriceRate)
	assert.InDelta(t, 80, *models[0].PriceRate, 0.001)

	assert.Equal(t, lead.Code, s.Code, "one number on both sides")

	// A second record of the same name would share the code: refused.
	_, err = CreateSupplier(&Supplier{LegalName: "mirror"}, nil, 7)
	require.Error(t, err)
	var count int64
	require.NoError(t, DB.Model(&BdLead{}).Where("side = ?", BdSideBuy).Where("LOWER(company) = ?", "mirror").Count(&count).Error)
	assert.Equal(t, int64(1), count)

	// Deleting frees the code for a new record of the same name.
	_, err = DeleteSupplier(s.Id)
	require.NoError(t, err)
	again, err := CreateSupplier(&Supplier{LegalName: "Mirror"}, nil, 7)
	require.NoError(t, err)
	assert.Equal(t, lead.Code, again.Code)

	// Records numbered before codes were shared move onto the company code.
	legacy := Supplier{Code: "V900", ShortName: "Legacy Relay", Status: SupplierStatusActive}
	require.NoError(t, DB.Create(&legacy).Error)
	require.NoError(t, backfillSupplierCodes())
	require.NoError(t, DB.First(&legacy, legacy.Id).Error)
	var legacyCompany BdCompany
	require.NoError(t, DB.Where("side = ? AND name = ?", BdSideBuy, "Legacy Relay").First(&legacyCompany).Error)
	assert.Equal(t, legacyCompany.Code, legacy.Code)
	require.NoError(t, DB.Model(&BdLead{}).Where("code = ?", legacyCompany.Code).Count(&count).Error)
	assert.Equal(t, int64(1), count)
}

func TestSupplierModelDiff(t *testing.T) {
	discount := func(v float64) *float64 { return &v }
	before := []SupplierModel{
		{Id: 1, ModelName: "kept", DiscountPct: discount(75)},
		{Id: 2, ModelName: "repriced", DiscountPct: nil},
		{Id: 3, ModelName: "dropped", Variant: "azure", DiscountPct: discount(80)},
		{Id: 5, ModelName: "rounding", DiscountPct: discount(75)},
	}
	after := []SupplierModel{
		{Id: 1, ModelName: "kept", DiscountPct: discount(75)},
		{Id: 2, ModelName: "repriced", DiscountPct: discount(70)},
		{Id: 4, ModelName: "new", Variant: "v2", DiscountPct: discount(90)},
		{Id: 5, ModelName: "rounding", DiscountPct: discount(75.004)},
	}
	changes := SupplierModelDiff(before, after)
	require.Len(t, changes, 3)
	assert.Equal(t, SupplierModelChange{Kind: SupplierModelRepriced, Name: "repriced", OldDiscount: nil, NewDiscount: discount(70)}, changes[0])
	assert.Equal(t, SupplierModelChange{Kind: SupplierModelAdded, Name: "new", Variant: "v2", NewDiscount: discount(90)}, changes[1])
	assert.Equal(t, SupplierModelChange{Kind: SupplierModelRemoved, Name: "dropped", Variant: "azure", OldDiscount: discount(80)}, changes[2])

	// Nothing to report when the list is unchanged, and a discount that only
	// moves below the stored precision is not a change.
	assert.Empty(t, SupplierModelDiff(before, before))
	assert.Empty(t, SupplierModelDiff(nil, nil))
	// A row removed and added again under a new id is both, which is what happened.
	readded := SupplierModelDiff([]SupplierModel{{Id: 7, ModelName: "m"}}, []SupplierModel{{Id: 8, ModelName: "m"}})
	require.Len(t, readded, 2)
	assert.Equal(t, SupplierModelAdded, readded[0].Kind)
	assert.Equal(t, SupplierModelRemoved, readded[1].Kind)
}

// runSupplierExportScenario checks that the archive-wide export takes the
// filters of the list and names the supplier and channel of every row.
func runSupplierExportScenario(t *testing.T) {
	discount := 75.0
	require.NoError(t, DB.Create(&Channel{Id: 91001, Name: "Acme Channel", Key: "k"}).Error)
	created, err := CreateSupplier(&Supplier{LegalName: "Zeta Alpha Ltd", ShortName: "Zeta Alpha", Status: SupplierStatusWatch}, []SupplierModel{
		{ModelName: "gpt-4o", Variant: "@Azure", Source: "official_key", DiscountPct: &discount, ChannelId: 91001, Enabled: true},
		{ModelName: "claude-sonnet-4.6", Source: "cloud_resale", Enabled: true},
	}, 7)
	require.NoError(t, err)

	rows, err := ExportSupplierModels("zeta alpha", "")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, created.Code, rows[0].SupplierCode)
	assert.Equal(t, "Zeta Alpha", rows[0].SupplierName)
	assert.Equal(t, "gpt-4o", rows[0].ModelName)
	assert.Equal(t, "@Azure", rows[0].Variant)
	assert.Equal(t, "official_key", rows[0].Source, "the official key is a nature for the export too")
	assert.Equal(t, "Acme Channel", rows[0].ChannelName)
	require.NotNil(t, rows[0].DiscountPct)
	assert.Equal(t, 75.0, *rows[0].DiscountPct)
	assert.True(t, rows[0].Enabled)
	assert.Equal(t, "claude-sonnet-4.6", rows[1].ModelName)

	// The status filter narrows the same rows away.
	none, err := ExportSupplierModels("zeta alpha", SupplierStatusActive)
	require.NoError(t, err)
	assert.Empty(t, none)
	kept, err := ExportSupplierModels("zeta alpha", SupplierStatusWatch)
	require.NoError(t, err)
	assert.Len(t, kept, 2)
}
