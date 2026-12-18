package model

import (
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
)

func TestResellerHierarchy(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			sqlitePath := os.Getenv("TIER_SQLITE_PATH")
			if sqlitePath == "" {
				sqlitePath = ":memory:"
			}
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(sqlitePath)
			case "mysql":
				dsn := os.Getenv("TIER_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TIER_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TIER_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TIER_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousType := DB, common.MainDatabaseType()
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				initCol()
				assert.NoError(t, sqlDB.Close())
			})

			var version string
			query := "SELECT version()"
			if dialect == "sqlite" {
				query = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(query).Scan(&version).Error)
			t.Logf("database version: %s", version)

			// TIER_* must point to dedicated, disposable databases only.
			schemas := []any{&Organization{}, &OrgUsageDaily{}, &User{}, &Token{}, &WorkspaceToken{}, &ResellerAdmin{}, &CreditLedger{}, &OrgAuditLog{}}

			schemas = append(schemas, &SubResellerOffer{}, &UserSession{}, &ResellerSettlementItem{}, &ResellerSettlementAdjustment{}, &TopUp{}, &OrgTopUp{})
			for range 2 {
				require.NoError(t, db.AutoMigrate(schemas...))
				require.NoError(t, migrateDistributorUsageIndex(db))
			}
			if os.Getenv("TIER_UPGRADE") != "1" {

				require.NoError(t, db.Create(&Organization{Name: "Primary", Type: OrgTypeReseller, Status: OrgStatusActive, WalletQuota: 1000}).Error)
				require.NoError(t, db.Create(&OrgUsageDaily{OrgId: 1, DayBucket: 1, ModelName: "test", CostQuota: 32}).Error)
			}
			var old OrgUsageDaily
			require.NoError(t, db.First(&old).Error)
			assert.Equal(t, int64(32), old.CostQuota)
			assert.Zero(t, old.ParentCostQuota)
			assert.True(t, db.Migrator().HasIndex(&Organization{}, "ParentResellerId"))
			assert.True(t, db.Migrator().HasIndex(&OrgUsageDaily{}, "idx_oud_chain"))
			assert.False(t, db.Migrator().HasIndex(&OrgUsageDaily{}, "idx_oud_key"))
			assert.False(t, db.Migrator().HasIndex(&OrgUsageDaily{}, "idx_oud_party"))
			require.Error(t, db.Create(&OrgUsageDaily{OrgId: 1, DayBucket: 1, ModelName: "test"}).Error)
			require.NoError(t, db.Create(&ResellerAdmin{UserId: 10, ResellerOrgId: 1, Status: OrgStatusActive}).Error)
			require.NoError(t, db.Create(&User{Id: 11, Username: "tier-two", Status: common.UserStatusEnabled, AuthVersion: 1}).Error)
			require.Error(t, InviteSubReseller(1, 12, 11, "Secondary", 80))
			require.NoError(t, InviteSubReseller(1, 10, 11, "Cancelled", 85))
			pending, err := PendingDistributorOffers(1)
			require.NoError(t, err)
			require.Len(t, pending, 1)
			require.Error(t, CancelDistributorOffer(1, 99, pending[0].Id))
			require.NoError(t, CancelDistributorOffer(1, 10, pending[0].Id))
			require.Error(t, ResolveSubResellerOffer(pending[0].Id, 11, true))
			require.NoError(t, InviteSubReseller(1, 10, 11, "Secondary", 80))
			offers, err := DistributorOffers(11)
			require.NoError(t, err)
			require.Len(t, offers, 1)
			id := offers[0].Id
			require.Error(t, ResolveSubResellerOffer(id, 12, true))
			require.NoError(t, db.Create(&UserSession{SID: "prior", UserID: 11, UserAuthVersion: 1, Status: UserSessionStatusActive, ExpiresAt: common.GetTimestamp() + 3600}).Error)
			require.NoError(t, ResolveSubResellerOffer(id, 11, true))
			active, err := CountActiveUserSessions(11, common.GetTimestamp())
			require.NoError(t, err)
			assert.Zero(t, active)
			require.Error(t, ResolveSubResellerOffer(id, 11, true))
			var user User
			require.NoError(t, db.First(&user, 11).Error)
			assert.Equal(t, int64(2), user.AuthVersion)
			child, err := GetResellerAdminOrg(11)
			require.NoError(t, err)
			require.NotNil(t, child)
			assert.Equal(t, 1, child.ParentResellerId)
			filtered, total, err := ListOrganizations(0, 10, "secondary")
			require.NoError(t, err)
			require.Len(t, filtered, 1)
			assert.EqualValues(t, 1, total)
			assert.Equal(t, child.Id, filtered[0].Id)
			assert.Equal(t, 0.8, WholesaleRatioFor("chat", ParseWholesaleRatios(child.WholesaleRatios)))
			require.Error(t, InviteSubReseller(child.Id, 11, 12, "Third", 90))
			key := common.GetUUID()
			require.Error(t, GrantSubReseller(1, child.Id, 11, 100, key))
			require.Error(t, GrantSubReseller(1, child.Id, 10, 1001, key))
			require.Error(t, GrantSubReseller(9, child.Id, 10, 500, key))
			for range 2 {
				require.NoError(t, GrantSubReseller(1, child.Id, 10, 500, key))
			}
			require.Error(t, GrantSubReseller(1, child.Id, 10, 400, key))
			failed, err := ApplyChainQuota(true, WalletDelta{child.Id, 600}, WalletDelta{1, 60})
			require.NoError(t, err)
			assert.Equal(t, child.Id, failed)
			failed, err = ApplyChainQuota(true, WalletDelta{child.Id, 80}, WalletDelta{1, 60})
			require.NoError(t, err)
			assert.Zero(t, failed)
			parent, err := GetOrganizationById(1)
			require.NoError(t, err)
			assert.Equal(t, 940, parent.WalletQuota)
			require.NoError(t, RecordOrgUsageDaily(1700000000, child.Id, 0, child.Id, 11, "chat", 100, 80, 80, 0, 1, 2, ParentUsage{ID: 1, Cost: 60}))
			rows, err := SubResellers(1)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Equal(t, 420, rows[0].WalletQuota)
			assert.Equal(t, int64(20), rows[0].Sales-rows[0].Cost)
			expired := SubResellerOffer{ParentId: 1, UserId: 11, ExpiresAt: 1}
			require.NoError(t, db.Create(&expired).Error)
			require.Error(t, ResolveSubResellerOffer(expired.Id, 11, false))
			customer := Organization{Name: "Retail", Type: OrgTypeEnterprise, FundingMode: OrgFundingDirect, Status: OrgStatusActive}
			require.NoError(t, db.Create(&customer).Error)
			const ts = 1700000000
			// Before joining, that same customer called the same model in this hour.
			require.NoError(t, RecordOrgUsageDaily(ts-1, customer.Id, 0, 0, 12, "chat", 200, 200, 0, 0, 1, 2))
			require.NoError(t, RecordOrgUsageDaily(ts, customer.Id, 0, child.Id, 12, "chat", 100, 110, 80, 30, 1, 2, ParentUsage{ID: 1, Cost: 60, Commission: 20}))
			report, err := GetResellerUsageFromDaily(1, ts-3600, ts+3600)
			require.NoError(t, err)
			assert.EqualValues(t, 160, report.TotalRetailQuota)
			assert.EqualValues(t, 120, report.TotalCostQuota)
			assert.Empty(t, report.ByMember)
			daily, _, err := QueryOrgModelSpend(1, true, "chat", time.Unix(ts, 0))
			require.NoError(t, err)
			assert.EqualValues(t, 120, daily)
			period := SettlementPeriodOf(ts)
			now := int64(ts + 40*86400)
			count, _, err := CloseSettlementPeriod(period, now)
			require.NoError(t, err)
			assert.Equal(t, 2, count)
			items, _, err := ListSettlementItems(1, period, 0, 10, now)
			require.NoError(t, err)
			require.Len(t, items, 1)
			assert.Equal(t, child.Id, items[0].CustomerOrgId)
			assert.EqualValues(t, 20, items[0].CommissionQuota)
			require.NoError(t, RecordChargebackAdjustment(customer.Id, "chargeback", 155))
			var adjustments []ResellerSettlementAdjustment
			require.NoError(t, db.Order("reseller_org_id").Find(&adjustments).Error)
			require.Len(t, adjustments, 2)
			assert.EqualValues(t, -10, adjustments[0].Quota)
			assert.EqualValues(t, -15, adjustments[1].Quota)
			require.NoError(t, AdjustOrgUsageDaily(ts, customer.Id, 0, child.Id, 12, "chat", -50, -55, -40, -15, ParentUsage{ID: 1, Cost: -30, Commission: -10}))
			_, changed, err := CloseSettlementPeriod(period, now+1)
			require.NoError(t, err)
			assert.Equal(t, 2, changed)
			_, changed, err = CloseSettlementPeriod(period, now+2)
			require.NoError(t, err)
			assert.Zero(t, changed)

			// A direct customer moves from the primary to its child in one month.
			const next = ts + 40*86400
			require.NoError(t, RecordOrgUsageDaily(next, customer.Id, 1, 1, 12, "chat", 100, 90, 60, 30, 1, 1))
			require.NoError(t, RecordOrgUsageDaily(next+1, customer.Id, 1, child.Id, 12, "chat", 100, 90, 80, 10, 1, 1, ParentUsage{ID: 1, Cost: 60, Commission: 20}))
			month := SettlementPeriodOf(next)
			for i := range 2 {
				_, adjusted, err := CloseSettlementPeriod(month, next+40*86400+int64(i))
				require.NoError(t, err)
				assert.Zero(t, adjusted)
			}
			var merged ResellerSettlementItem
			require.NoError(t, db.Where("period = ? AND reseller_org_id = ?", month, 1).First(&merged).Error)
			assert.EqualValues(t, 50, merged.CommissionQuota)
			assert.EqualValues(t, 200, merged.StandardQuota)
			assert.EqualValues(t, 170, merged.ChargedQuota)
			assert.EqualValues(t, 120, merged.CostQuota)
			assert.EqualValues(t, 2, merged.Requests)
			require.NoError(t, RecordOrgUsageDaily(next+2, customer.Id, 1, child.Id, 12, "chat", 100, 90, 80, 10, 1, 1, ParentUsage{ID: 99, Cost: 65, Commission: 15}))
			var parties int64
			require.NoError(t, db.Model(&OrgUsageDaily{}).Where("day_bucket = ? AND reseller_org_id = ?", usageBucketOf(next), child.Id).Count(&parties).Error)
			assert.EqualValues(t, 2, parties)
			reportRows, _, _, err := reconResellerDiscounts(next-1, next+3)
			require.NoError(t, err)
			require.Len(t, reportRows, 2)
			for _, r := range reportRows {
				assert.NotEqual(t, child.Id, r.OrgId)
				if r.OrgId == 1 {
					assert.EqualValues(t, 120, r.ReceivedQuota)
					assert.EqualValues(t, 170, r.ChargedQuota)
				}
			}

		})
	}
}
