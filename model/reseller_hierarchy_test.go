package model

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// This is the released offer layout before email-bound invitations were added.
type priorSubResellerOffer struct {
	CreatedAt int64  `gorm:"autoCreateTime"`
	Id        int    `gorm:"primaryKey"`
	ParentId  int    `gorm:"index;not null"`
	UserId    int    `gorm:"index;not null"`
	Name      string `gorm:"type:varchar(128)"`
	Percent   int
	ExpiresAt int64
}

func (priorSubResellerOffer) TableName() string { return "sub_reseller_offers" }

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
			schemas := []any{&SystemTask{}, &Option{}, &FinanceBalanceSnapshot{}, &Workspace{}, &OrgApplication{}, &Organization{}, &OrgUsageDaily{}, &User{}, &Token{}, &WorkspaceToken{}, &ResellerAdmin{}, &CreditLedger{}, &OrgAuditLog{}}

			schemas = append(schemas, &Supplier{}, &SupplierChannel{}, &SupplierModel{}, &OrgAccount{}, &ResellerCustomerLink{}, &DistributorTeamInvite{}, &SubResellerOffer{}, &UserSession{}, &ResellerSettlementItem{}, &ResellerSettlementAdjustment{}, &TopUp{}, &OrgTopUp{}, &CustomChannelPrice{}, &QuotaData{}, &Channel{}, &ResellerPayout{}, &Ability{}, &ResellerRouting{}, &ChannelModel{})
			// Upgrade a pre-email-invitation offer table and preserve legacy rows.
			require.NoError(t, db.AutoMigrate(&priorSubResellerOffer{}))
			legacy := priorSubResellerOffer{ParentId: 1, UserId: 99, Name: "Legacy expired", Percent: 90, ExpiresAt: 1}
			require.NoError(t, db.Create(&legacy).Error)
			var changes []string
			require.NoError(t, db.Callback().Raw().Before("gorm:raw").Register("test:distributor_ddl", func(tx *gorm.DB) {
				sql := strings.ToLower(tx.Statement.SQL.String())
				if strings.Contains(sql, "alter table") && strings.Contains(sql, "organizations") && (strings.Contains(sql, "parent_paused") || strings.Contains(sql, "manage_children") || strings.Contains(sql, "direct_wallet")) {
					changes = append(changes, sql)
				}
			}))
			for range 2 {
				changes = nil
				require.NoError(t, migrateDistributorFlags(db))
				require.NoError(t, db.AutoMigrate(schemas...))
				require.NoError(t, migrateDistributorUsageIndex(db))
			}
			t.Run("reservation month survives rollover", func(t *testing.T) {
				const original BudgetPeriod = "202511"
				account := OrgAccount{OrgId: 9001, UserId: 9001, PeriodKey: string(original), PeriodSpend: 70, MonthlyBudget: 80}
				workspace := Workspace{OrgId: 9001, Name: "rollover", Status: OrgStatusActive, PeriodKey: string(original), PeriodSpend: 70, MonthlyBudget: 75}
				require.NoError(t, db.Create(&account).Error)
				require.NoError(t, db.Create(&workspace).Error)
				defer db.Delete(&workspace)
				defer db.Delete(&account)
				budget := RepriceBudget{OrgID: 9001, UserID: 9001, WorkspaceID: workspace.Id, Delta: 10, Period: original}
				_, err := RepriceDistributorQuota(0, budget)
				require.ErrorIs(t, err, ErrRepriceWorkspace)
				budget.Delta = -10
				_, err = RepriceDistributorQuota(0, budget)
				require.NoError(t, err)
				require.NoError(t, db.First(&account, account.Id).Error)
				assert.EqualValues(t, 60, account.PeriodSpend)
				for _, row := range []any{&workspace, &account} {
					require.NoError(t, db.Model(row).Updates(map[string]any{"period_key": "202512", "period_spend": 12}).Error)
				}
				for _, delta := range []int{10, -10} {
					budget.Delta = delta
					_, err = RepriceDistributorQuota(0, budget)
					require.NoError(t, err)
				}
				require.NoError(t, original.ReduceOrgAccountSpend(9001, 9001, 10))
				require.NoError(t, original.ReduceWorkspaceSpend(workspace.Id, 10))
				require.NoError(t, db.First(&workspace, workspace.Id).Error)
				require.NoError(t, db.First(&account, account.Id).Error)
				assert.EqualValues(t, 12, account.PeriodSpend)
				assert.EqualValues(t, 12, workspace.PeriodSpend)

				// A counter still sitting on an older period (e.g. after a zero-quota
				// reservation) ignores refunds for the newer period, enforces the
				// monthly cap on positive deltas, and rolls forward on valid charges.
				for _, row := range []any{&workspace, &account} {
					require.NoError(t, db.Model(row).Updates(map[string]any{"period_key": "202510", "period_spend": 99}).Error)
				}
				budget.Delta = -10
				_, err = RepriceDistributorQuota(0, budget)
				require.NoError(t, err)
				budget.Delta = 80
				_, err = RepriceDistributorQuota(0, budget)
				require.ErrorIs(t, err, ErrRepriceWorkspace)
				budget.Delta = 30
				_, err = RepriceDistributorQuota(0, budget)
				require.NoError(t, err)
				require.NoError(t, db.First(&workspace, workspace.Id).Error)
				require.NoError(t, db.First(&account, account.Id).Error)
				assert.Equal(t, string(original), account.PeriodKey)
				assert.EqualValues(t, 30, account.PeriodSpend)
				assert.Equal(t, string(original), workspace.PeriodKey)
				assert.EqualValues(t, 30, workspace.PeriodSpend)
			})
			assert.Empty(t, changes, "repeated migration altered distributor flags")
			var migrated SubResellerOffer
			require.NoError(t, db.First(&migrated, legacy.Id).Error)
			assert.Equal(t, legacy.UserId, migrated.UserId)
			assert.Empty(t, migrated.Email)
			assert.Nil(t, migrated.CodeHash)
			assert.True(t, db.Migrator().HasIndex(&SubResellerOffer{}, "CodeHash"))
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
			t.Run("billing credentials reject stale replacements", func(t *testing.T) {
				first := MioCredentials{Key: "fake-one", Name: "a"}
				second := MioCredentials{Key: "fake-two", Name: "b"}
				require.NoError(t, StoreMioCredentials(1, &MioCredentials{}, first))
				require.NoError(t, StoreMioCredentials(2, &MioCredentials{}, second))
				require.NoError(t, StoreMioCredentials(1, nil, MioCredentials{}))
				require.Error(t, StoreMioCredentials(1, &first, second))
				got, err := MioChannelCredentials(1)
				require.NoError(t, err)
				assert.Empty(t, got)
				got, err = MioChannelCredentials(2)
				require.NoError(t, err)
				assert.Equal(t, second, got)
			})
			t.Run("primary wallet replay and balance snapshot", func(t *testing.T) {
				tx := db.Begin()
				require.NoError(t, tx.Error)
				DB = tx
				defer func() { DB = db; tx.Rollback() }()
				require.NoError(t, tx.Create(&User{Id: 10, Username: "primary-test", Quota: 500}).Error)
				const request = "b84bd7a4-614f-4427-b410-235200000001"
				_, err := PurchaseDistributorCredit(0, 1, 10, 50, request)
				require.ErrorIs(t, err, ErrDistributor)
				require.NoError(t, tx.Model(&Organization{}).Where("id = ?", 1).Update("wallet_quota", 0).Error)
				for i := range 2 {
					applied, err := PurchaseDistributorCredit(0, 1, 10, 50, request)
					require.NoError(t, err)
					assert.Equal(t, i == 0, applied)
					require.NoError(t, RecordFinanceBalanceSnapshot(1700000000))
				}
				var rows []FinanceBalanceSnapshot
				require.NoError(t, tx.Find(&rows).Error)
				require.Len(t, rows, 7)
				for _, row := range rows {
					if row.Category == FinanceBalanceDirectReseller {
						assert.Equal(t, int64(50), row.Quota)
					}
				}
			})
			require.NoError(t, db.Create(&User{Id: 11, Username: "tier-two", Status: common.UserStatusEnabled, AuthVersion: 1}).Error)
			require.Error(t, InviteSubReseller(1, 12, 11, "Secondary", 80))
			require.Error(t, InviteSubReseller(1, 10, 11, "Unpriced without management", 0))
			require.Error(t, InviteSubReseller(1, 10, 11, "Quoted without management", 80))
			_, _, err = InviteSubResellerByEmail(1, 10, "unmanaged@example.org", "Unpriced email without management", 0)
			require.Error(t, err)
			_, _, err = InviteSubResellerByEmail(1, 10, "quoted-unmanaged@example.org", "Quoted email without management", 80)
			require.Error(t, err)
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("manage_children", true).Error)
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
			previousRouting := setting.ResellerRoutingEnabled
			setting.ResellerRoutingEnabled = true
			t.Cleanup(func() { setting.ResellerRoutingEnabled = previousRouting; InvalidateResellerRoutingCache(1) })
			ch := Channel{Name: "private", Group: "partner", Models: "chat", Status: common.ChannelStatusEnabled}
			require.NoError(t, db.Create(&ch).Error)
			var original Organization
			require.NoError(t, db.First(&original, 1).Error)
			v := original.ConfigVersion
			change := func(ids ...int) error {
				return UpdateDistributorConfig(1, 1, &v, map[string]any{"wholesale_ratios": `{"*":0.7}`}, &ResellerRouting{ChannelIdList: ids, Fallback: true})
			}
			require.Error(t, change(ch.Id, ch.Id+10000))
			var unchanged Organization
			require.NoError(t, db.First(&unchanged, 1).Error)
			assert.Equal(t, original.WholesaleRatios, unchanged.WholesaleRatios)
			assert.Equal(t, v, unchanged.ConfigVersion)
			cfg, err := GetResellerRouting(1)
			require.NoError(t, err)
			assert.Nil(t, cfg)
			assert.False(t, IsChannelEnabledForGroupModel(ResellerRoutingGroup(1), "chat", ch.Id))
			require.NoError(t, change(ch.Id))
			require.Error(t, change())
			cfg, err = GetResellerRouting(1)
			require.NoError(t, err)
			require.NotNil(t, cfg)
			assert.True(t, cfg.Fallback)
			assert.True(t, IsChannelEnabledForGroupModel(ResellerRoutingGroup(1), "chat", ch.Id))
			assert.Empty(t, GetGroupEnabledModels("default"))
			names, err := DistributorCatalog(cfg, "default")
			require.NoError(t, err)
			assert.Equal(t, []string{"chat"}, names)
			groups, err := DistributorGroups(1)
			require.NoError(t, err)
			channels, err := DistributorChannels(cfg, groups)
			require.NoError(t, err)
			sources, err := DistributorModelSources(channels, names)
			require.NoError(t, err)
			assert.Equal(t, []string{""}, sources["chat"])
			draftChild := &Organization{ParentResellerId: 1, WholesaleRatios: `{"*":0.5,"=~source/official/chat":0.9}`}
			effective, _, err := ResellerEffectiveModels(draftChild, cfg)
			require.NoError(t, err)
			assert.Empty(t, effective, "unregistered channels must use the model price, not an unrelated source price")
			supplier := Supplier{Code: "quote", LegalName: "Quote"}
			require.NoError(t, db.Create(&supplier).Error)
			require.NoError(t, db.Create(&SupplierChannel{SupplierId: supplier.Id, ChannelId: ch.Id}).Error)
			pct := 85.0
			require.NoError(t, db.Create(&SupplierModel{SupplierId: supplier.Id, ChannelId: ch.Id, ModelName: "chat", Source: "official", Enabled: true, DiscountPct: &pct}).Error)
			priced, err := DistributorPricing(channels, names)
			require.NoError(t, err)
			assert.Equal(t, map[string]float64{"official": 85}, priced.Costs["chat"].BySource)
			audit, err := LoadDistributorAuditCatalog(groups, true)
			require.NoError(t, err)
			inherited := audit.Channels(draftChild, "default")
			assert.Equal(t, channels, inherited)
			assert.Equal(t, priced.Routes, audit.Sources(inherited, names))
			floor, ok := priced.Routes.RetailFloor("chat", ParseWholesaleRatios(draftChild.WholesaleRatios), map[string]float64{"*": 0.7})
			require.True(t, ok)
			assert.Equal(t, 0.9, floor)
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("wholesale_ratios", `{"*":0.9}`).Error)
			require.ErrorIs(t, ResolveSubResellerOffer(id, 11, true), ErrDistributor)
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("wholesale_ratios", `{"*":0.6}`).Error)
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
			members, err := DistributorTeam(child.Id)
			require.NoError(t, err)
			require.Len(t, members, 1)
			assert.Equal(t, "tier-two", members[0].Username)
			assert.Equal(t, 11, members[0].UserID)
			others, err := DistributorTeam(1)
			require.NoError(t, err)
			for _, m := range others {
				assert.NotEqual(t, 11, m.UserID)
			}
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
			day := time.Unix(next, 0).In(settlementZone)
			date := day.Format(time.DateOnly)
			previous := day.AddDate(0, 0, -1).Format(time.DateOnly)
			summary, err := DistributorRangeSummary(1, date, date, next+86400)
			require.NoError(t, err)
			assert.Equal(t, &DistributorMonth{Period: date + " – " + date, Sales: 170, Cost: 120, Commission: 50}, summary)
			blank, err := DistributorRangeSummary(1, previous, previous, next)
			require.NoError(t, err)
			assert.Zero(t, blank.Sales)
			_, err = DistributorRangeSummary(1, date, previous, next)
			require.Error(t, err)
			_, err = DistributorRangeSummary(1, date, date, next-86400)
			require.Error(t, err)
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
			prev := SettlementPeriodOf(ts - 45*86400)
			require.NoError(t, RecordOrgUsageDaily(ts-45*86400, customer.Id, 1, 1, 12, "chat", 100, 90, 60, 30, 1, 1))
			_, _, err = CloseSettlementPeriod(prev, now)
			require.NoError(t, err)
			oldItems, _, err := ListSettlementItems(1, prev, 0, 10, now)
			require.NoError(t, err)
			require.Len(t, oldItems, 1)
			assert.Equal(t, customer.Id, oldItems[0].CustomerOrgId, "direct-only previous month")
			other := Organization{Name: "Second Retail", Type: OrgTypeEnterprise, FundingMode: OrgFundingDirect, Status: OrgStatusActive}
			require.NoError(t, db.Create(&other).Error)
			require.NoError(t, RecordOrgUsageDaily(ts, other.Id, 1, child.Id, 13, "chat", 100, 90, 80, 10, 1, 1, ParentUsage{ID: 1, Cost: 60, Commission: 20}))
			_, _, err = CloseSettlementPeriod(period, now)
			require.NoError(t, err)
			pair, total, err := ListSettlementItems(1, period, 0, 10, now)
			require.NoError(t, err)
			require.Len(t, pair, 1)
			assert.EqualValues(t, 1, total)
			assert.Equal(t, child.Id, pair[0].CustomerOrgId)
			assert.EqualValues(t, 40, pair[0].CommissionQuota)
			assert.Zero(t, pair[0].ReleaseAt)
			mixed, total, err := ListSettlementItems(1, month, 0, 1, now)
			require.NoError(t, err)
			require.Len(t, mixed, 1)
			assert.EqualValues(t, 2, total)
			assert.Equal(t, child.Id, mixed[0].CustomerOrgId)
			assert.EqualValues(t, 20, mixed[0].CommissionQuota)
			mixed, _, err = ListSettlementItems(1, month, 1, 1, now)
			require.NoError(t, err)
			require.Len(t, mixed, 1)
			assert.Equal(t, customer.Id, mixed[0].CustomerOrgId)
			assert.EqualValues(t, 30, mixed[0].CommissionQuota)
			require.Error(t, RequestDistributorManagement(child.Id, 11, "secondary"))
			require.Error(t, RequestDistributorManagement(1, 11, "other organization"))
			// The application queue only takes a request while the permission is off.
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("manage_children", false).Error)
			require.NoError(t, RequestDistributorManagement(1, 10, "  Expand distribution  "))
			app, err := LatestManagementRequest(1)
			require.NoError(t, err)
			require.NotNil(t, app)
			assert.Equal(t, "Expand distribution", app.Remark)
			assert.Equal(t, OrgApplicationPending, app.Status)
			require.Error(t, RequestDistributorManagement(1, 10, "duplicate"))
			require.Error(t, ReviewDistributorManagement(app.Id, 10, true, "self approval"))
			_, err = ApproveOrgApplication(app.Id, 0, "", "onboarding")
			require.Error(t, err)
			require.Error(t, RejectOrgApplication(app.Id, 2, "wrong workflow"))
			onboarding, err := GetLatestOrgApplicationByUser(10)
			require.NoError(t, err)
			assert.Nil(t, onboarding)
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "pause", 0, 0, "pending"))
			require.NoError(t, ReviewDistributorManagement(app.Id, 2, false, "More information needed"))
			app, err = LatestManagementRequest(1)
			require.NoError(t, err)
			assert.Equal(t, OrgApplicationRejected, app.Status)
			assert.Equal(t, "More information needed", app.ReviewNote)
			require.Error(t, ReviewDistributorManagement(app.Id, 2, true, "replay"))
			require.NoError(t, RequestDistributorManagement(1, 10, "Reapply"))
			app, err = LatestManagementRequest(1)
			require.NoError(t, err)
			require.NoError(t, db.Model(&ResellerAdmin{}).Where("user_id = ?", 10).Update("status", OrgStatusSuspended).Error)
			require.Error(t, ReviewDistributorManagement(app.Id, 2, true, "suspended applicant"))
			require.NoError(t, db.Model(&ResellerAdmin{}).Where("user_id = ?", 10).Update("status", OrgStatusActive).Error)
			require.NoError(t, ReviewDistributorManagement(app.Id, 2, true, "Approved"))
			require.Error(t, ReviewDistributorManagement(app.Id, 2, false, "replay"))
			require.Error(t, RequestDistributorManagement(1, 10, "already enabled"))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "pause", 0, 0, "review"))
			require.Error(t, GrantSubReseller(1, child.Id, 10, 1, common.GetUUID()))
			reclaim := common.GetUUID()
			for range 2 {
				require.NoError(t, ChangeChildCredit(1, child.Id, 10, 20, reclaim, true, "unused"))
			}
			require.Error(t, ChangeChildCredit(1, child.Id, 10, 21, reclaim, true, "unused"))
			require.Error(t, ChangeChildCredit(1, child.Id, 10, 401, common.GetUUID(), true, "unused"))
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "resume", 0, 0, "stale"))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "resume", 0, 1, "restored"))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "price", 90, 2, ""))
			actual, err := GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 400, actual.WalletQuota)
			assert.Equal(t, 90, actual.PendingPercent)
			assert.Equal(t, 0.8, ParseWholesaleRatios(actual.WholesaleRatios)["*"])
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "accept", 90, 3, ""))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 11, "accept", 90, 3, ""))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 0.9, ParseWholesaleRatios(actual.WholesaleRatios)["*"])
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "price", 70, 4, ""))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 0.7, ParseWholesaleRatios(actual.WholesaleRatios)["*"])
			parent, err = GetOrganizationById(1)
			require.NoError(t, err)
			assert.Equal(t, 940, parent.WalletQuota)
			quote := DistributorQuote{Catalog: []string{"chat", "chat-mini", "image"}, Percent: map[string]int{"chat": 65, "image": 95}}
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("wholesale_ratios", `{"*":0.6}`).Error)
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "models", 0, 5, "", DistributorQuote{Catalog: quote.Catalog, Percent: map[string]int{"chat": 59}}))
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "models", 0, 5, "", DistributorQuote{Catalog: quote.Catalog, Percent: map[string]int{"unknown": 95}}))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "models", 0, 5, "", quote))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, map[string]int{"image": 95}, actual.PendingModelRates())
			waiting, numWaiting, err := SearchOrganizations(0, 10, "distributors", "", 1, "pending")
			require.NoError(t, err)
			require.Len(t, waiting, 1)
			assert.EqualValues(t, 1, numWaiting)
			assert.Equal(t, child.Id, waiting[0].Id)
			rates := ParseWholesaleRatios(actual.WholesaleRatios)
			assert.Equal(t, 0.65, WholesaleRatioFor("CHAT", rates))
			assert.Equal(t, 0.7, WholesaleRatioFor("chat-mini", rates))
			assert.Equal(t, 0.7, WholesaleRatioFor("image", rates))
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "accept_models", 0, 6, "", quote))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 11, "accept_models", 0, 6, "", quote))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 0.95, WholesaleRatioFor("image", ParseWholesaleRatios(actual.WholesaleRatios)))
			quote.Percent = map[string]int{"chat": 0, "image": 0}
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 10, "models", 0, 7, "", quote))
			require.NoError(t, ChangeDistributorTerms(1, child.Id, 11, "decline_models", 0, 8, ""))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 0.65, WholesaleRatioFor("chat", ParseWholesaleRatios(actual.WholesaleRatios)))
			assert.Equal(t, 0.7, WholesaleRatioFor("image", ParseWholesaleRatios(actual.WholesaleRatios)))

			require.NoError(t, db.Create(&ResellerCustomerLink{ResellerOrgId: child.Id, CustomerOrgId: customer.Id}).Error)
			for _, tc := range []struct {
				category string
				offset   int
				id       int
				total    int64
			}{
				{"direct", 0, other.Id, 1}, {"customer", 0, customer.Id, 1}, {"distributors", 0, child.Id, 2}, {"distributors", 1, 1, 2}, {"enterprise", 0, other.Id, 3},
			} {
				page, count, e := ListOrganizations(tc.offset, 1, tc.category)
				require.NoError(t, e)
				require.Len(t, page, 1)
				assert.Equal(t, tc.total, count, tc.category)
				assert.Equal(t, tc.id, page[0].Id, tc.category)
			}
			require.NoError(t, db.Create(&ResellerCustomerLink{ResellerOrgId: 1, CustomerOrgId: other.Id}).Error)
			for _, tc := range []struct {
				owner, id int
				path      []DistributorRef
			}{
				{1, other.Id, []DistributorRef{{1, parent.Name}}},
				{child.Id, customer.Id, []DistributorRef{{1, parent.Name}, {child.Id, child.Name}}},
			} {
				page, total, err := SearchOrganizations(0, 1, "customer", "", tc.owner, "")
				require.NoError(t, err)
				require.Len(t, page, 1)
				assert.EqualValues(t, 1, total)
				assert.Equal(t, tc.id, page[0].Id)
				require.NoError(t, FillAdminDistribution(page))
				require.True(t, page[0].IsCustomer)
				assert.Equal(t, tc.path, page[0].Distribution.Ancestors)
			}
			network, _, err := ListOrganizations(0, 10, "distributors")
			require.NoError(t, err)
			require.NoError(t, FillAdminDistribution(network))
			require.Len(t, network, 2)
			assert.Equal(t, &AdminDistribution{Customers: 1, Children: 1}, network[1].Distribution)
			assert.Equal(t, &AdminDistribution{Customers: 1, Ancestors: []DistributorRef{{1, parent.Name}}}, network[0].Distribution)
			require.NoError(t, db.Where("customer_org_id = ?", other.Id).Delete(&ResellerCustomerLink{}).Error)
			require.NoError(t, db.Create(&TopUp{TradeNo: "direct-only", UserId: 12, PaymentProvider: PaymentProviderStripe}).Error)
			common.OptionMapRWMutex.Lock()
			prior := common.OptionMap
			common.OptionMap = map[string]string{}
			common.OptionMapRWMutex.Unlock()
			t.Cleanup(func() { common.OptionMapRWMutex.Lock(); common.OptionMap = prior; common.OptionMapRWMutex.Unlock() })
			for range 2 {
				require.NoError(t, chargeAcquiringFee(db, customer.Id, "direct-only", 10000))
			}
			var fees []ResellerSettlementAdjustment
			require.NoError(t, db.Where("type = ?", SettlementAdjustAcquiringFee).Find(&fees).Error)
			require.Len(t, fees, 1)
			assert.Equal(t, child.Id, fees[0].ResellerOrgId)
			assert.EqualValues(t, -400, fees[0].Quota)
			direct, err := DistributorMonthSummary(child.Id, common.GetTimestamp())
			require.NoError(t, err)
			assert.EqualValues(t, 400, direct.Fees)
			upstream, err := DistributorMonthSummary(1, common.GetTimestamp())
			require.NoError(t, err)
			assert.Zero(t, upstream.Fees)
			for range 2 {
				require.NoError(t, returnAcquiringFee(db, "direct-only"))
			}
			direct, err = DistributorMonthSummary(child.Id, common.GetTimestamp())
			require.NoError(t, err)
			assert.Zero(t, direct.Fees)
			require.NoError(t, db.Model(&User{}).Where("id = ?", 11).Update("quota", 120).Error)
			request := common.GetUUID()
			_, err = PurchaseDistributorCredit(1, child.Id, 10, 100, request)
			require.Error(t, err)
			_, err = PurchaseDistributorCredit(1, child.Id, 11, 121, request)
			require.Error(t, err)
			_, err = PurchaseDistributorCredit(1, child.Id, 11, 100, request)
			require.ErrorIs(t, err, ErrDistributor, "an outstanding grant blocks a direct purchase")
			require.NoError(t, ChangeChildCredit(1, child.Id, 10, 400, common.GetUUID(), true, "clear allowance"))
			for i := range 2 {
				applied, e := PurchaseDistributorCredit(1, child.Id, 11, 100, request)
				require.NoError(t, e)
				assert.Equal(t, i == 0, applied)
			}
			_, err = PurchaseDistributorCredit(1, child.Id, 11, 10, request)
			require.Error(t, err)
			require.NoError(t, db.First(&user, 11).Error)
			assert.Equal(t, 20, user.Quota)
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Zero(t, actual.WalletQuota)
			require.Error(t, GrantSubReseller(1, child.Id, 10, 100, common.GetUUID()))
			assert.Equal(t, 100, actual.SpendingBalance())
			var purchases []CreditLedger
			require.NoError(t, db.Where("trade_no LIKE ?", "rspur-%").Find(&purchases).Error)
			require.Len(t, purchases, 1)
			assert.Zero(t, purchases[0].FromOrgId)
			assert.Equal(t, child.Id, purchases[0].ToOrgId)
			require.Error(t, ChangeChildCredit(1, child.Id, 10, 401, common.GetUUID(), true, "over"))
			require.Error(t, ChangeDistributorTerms(1, child.Id, 10, "wallet_grant", 0, actual.ConfigVersion, ""))
			failed, err = ApplyDistributorQuota(true, child.Id, WalletDelta{child.Id, 80})
			require.NoError(t, err)
			assert.Zero(t, failed)
			require.Error(t, ChangeDistributorTerms(1, child.Id, 11, "wallet_grant", 0, actual.ConfigVersion, ""))
			_, err = ApplyDistributorQuota(false, child.Id, WalletDelta{child.Id, -40})
			require.NoError(t, err)
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 60, actual.SpendingBalance())
			assert.Equal(t, 60, actual.DirectQuota)
			t.Run("switch only after clearing", func(t *testing.T) {
				tx := db.Begin()
				require.NoError(t, tx.Error)
				old := DB
				DB = tx
				defer func() { DB = old; tx.Rollback() }()
				failed, e := ApplyDistributorQuota(true, child.Id, WalletDelta{child.Id, 60})
				require.NoError(t, e)
				require.Zero(t, failed)
				require.Error(t, GrantSubReseller(1, child.Id, 10, 5, common.GetUUID()), "the primary cannot switch the child")
				require.NoError(t, ChangeDistributorTerms(1, child.Id, 11, "wallet_grant", 0, actual.ConfigVersion, ""))
				require.NoError(t, GrantSubReseller(1, child.Id, 10, 5, common.GetUUID()))
				_, e = ApplyDistributorQuota(false, child.Id, WalletDelta{child.Id, -60})
				require.NoError(t, e)
				after, e := GetOrganizationById(child.Id)
				require.NoError(t, e)
				assert.Equal(t, 5, after.SpendingBalance())
				assert.Equal(t, 60, after.DirectQuota)
			})
			require.Error(t, ChangeChildCredit(1, child.Id, 10, 1, common.GetUUID(), true, "direct is private"))
			actual, err = GetOrganizationById(child.Id)
			require.NoError(t, err)
			assert.Equal(t, 60, actual.SpendingBalance())
			assert.Zero(t, actual.WalletQuota)
			parent, err = GetOrganizationById(1)
			require.NoError(t, err)
			assert.Equal(t, 940, parent.WalletQuota)
			shown, _, err := ListSettlementAdjustments(1, 0, 50)
			require.NoError(t, err)
			require.NotEmpty(t, shown)
			for _, adjustment := range shown {
				assert.Equal(t, child.Id, adjustment.CustomerOrgId)
				assert.Empty(t, adjustment.Ref)
			}
			// The child owner can grant management only after recipient confirmation.
			for _, u := range []User{{Id: 41, AffCode: "d41", Username: "delegate", Status: common.UserStatusEnabled}, {Id: 42, AffCode: "d42", Username: "someone", Status: common.UserStatusEnabled}} {
				require.NoError(t, db.Create(&u).Error)
			}
			owner := AuthSessionIdentity{UserID: 11, SessionID: "owner-active", UserAuthVersion: user.AuthVersion, SessionVersion: 1}
			member := AuthSessionIdentity{UserID: 41, SessionID: "member-active", UserAuthVersion: 1, SessionVersion: 1}
			stranger := AuthSessionIdentity{UserID: 42, SessionID: "other-active", UserAuthVersion: 1, SessionVersion: 1}
			for _, s := range []AuthSessionIdentity{owner, member, stranger} {
				require.NoError(t, db.Create(&UserSession{SID: s.SessionID, UserID: s.UserID, Version: 1, UserAuthVersion: s.UserAuthVersion, Status: UserSessionStatusActive, ExpiresAt: common.GetTimestamp() + 3600}).Error)
			}
			invite := DistributorTeamAction{child.Id, "invite", 41}
			require.Error(t, ManageDistributorTeam(stranger, invite))
			require.Error(t, ManageDistributorTeam(owner, DistributorTeamAction{1, "invite", 41}))
			require.Error(t, ManageDistributorTeam(owner, DistributorTeamAction{child.Id, "remove", 11}))
			for _, decision := range []string{"cancel", "decline", "expired", "accept"} {
				require.NoError(t, ManageDistributorTeam(owner, invite))
				pending, err := DistributorTeamInvites(41, 0)
				require.NoError(t, err)
				require.Len(t, pending, 1)
				assert.Equal(t, child.Name, pending[0].OrgName)
				role, err := GetResellerAdminOrg(41)
				require.NoError(t, err)
				assert.Nil(t, role)
				id := pending[0].Id
				accept := DistributorTeamAction{child.Id, "accept", id}
				require.Error(t, ManageDistributorTeam(stranger, accept))
				switch decision {
				case "cancel":
					require.NoError(t, ManageDistributorTeam(owner, DistributorTeamAction{child.Id, "cancel", id}))
				case "decline":
					require.NoError(t, ManageDistributorTeam(member, DistributorTeamAction{child.Id, "decline", id}))
				case "expired":
					require.NoError(t, db.Model(&DistributorTeamInvite{}).Where("id = ?", id).Update("expires_at", common.GetTimestamp()).Error)
				case "accept":
					require.NoError(t, db.Model(&ResellerAdmin{}).Where("user_id = ?", 11).Update("status", OrgStatusSuspended).Error)
					require.Error(t, ManageDistributorTeam(member, accept))
					require.NoError(t, db.Model(&ResellerAdmin{}).Where("user_id = ?", 11).Update("status", OrgStatusActive).Error)
					require.NoError(t, db.Create(&Token{UserId: 41, Key: "team-test-personal", Status: common.TokenStatusEnabled}).Error)
					require.NoError(t, ManageDistributorTeam(member, accept))
					var key Token
					require.NoError(t, db.Where("user_id = ?", 41).First(&key).Error)
					assert.Equal(t, common.TokenStatusDisabled, key.Status)
					require.Error(t, ValidateAuthSessionWithTx(db, member))
				}
				require.Error(t, ManageDistributorTeam(member, accept))
			}
			joined, err := GetResellerAdminOrg(41)
			require.NoError(t, err)
			require.NotNil(t, joined)
			assert.Equal(t, child.Id, joined.Id)
			member.UserAuthVersion = 2
			member.SessionID = "member-new"
			require.NoError(t, db.Create(&UserSession{SID: member.SessionID, UserID: 41, Version: 1, UserAuthVersion: 2, Status: UserSessionStatusActive, ExpiresAt: common.GetTimestamp() + 3600}).Error)
			require.NoError(t, ValidateAuthSessionWithTx(db, member))
			require.Error(t, ManageDistributorTeam(member, DistributorTeamAction{child.Id, "invite", 42}))
			require.Error(t, ManageDistributorTeam(member, DistributorTeamAction{child.Id, "remove", 11}))
			teamKey := Token{UserId: 41, Key: "team-test-workspace", Status: common.TokenStatusEnabled}
			require.NoError(t, db.Create(&teamKey).Error)
			require.NoError(t, db.Create(&WorkspaceToken{TokenId: teamKey.Id, OrgId: child.Id}).Error)
			require.NoError(t, db.Model(&ResellerAdmin{}).Where("user_id = ?", 41).Update("status", OrgStatusSuspended).Error)
			require.Error(t, ManageDistributorTeam(stranger, DistributorTeamAction{child.Id, "remove", 41}))
			require.NoError(t, ManageDistributorTeam(owner, DistributorTeamAction{child.Id, "remove", 41}))
			require.NoError(t, db.First(&teamKey, teamKey.Id).Error)
			assert.Equal(t, common.TokenStatusDisabled, teamKey.Status)
			require.Error(t, ValidateAuthSessionWithTx(db, member))
			joined, err = GetResellerAdminOrg(41)
			require.NoError(t, err)
			assert.Nil(t, joined)
			// A credit limit cannot pay off a reseller settlement.
			debtor := Organization{Name: "debtor", Type: OrgTypeReseller, ParentResellerId: 1, WalletQuota: 100, DirectQuota: 3}
			require.NoError(t, db.Create(&debtor).Error)
			require.NoError(t, AddManualSettlementAdjustment(debtor.Id, 0, -4, "correction", 1, now))
			_, err = ClawbackResellerDebt(debtor.Id, 1, now)
			require.ErrorIs(t, err, ErrWalletCannotCoverDebt)
			require.NoError(t, db.Model(&debtor).Update("direct_quota", 10).Error)
			_, err = ClawbackResellerDebt(debtor.Id, 1, now)
			require.NoError(t, err)
			require.NoError(t, db.First(&debtor, debtor.Id).Error)
			assert.Equal(t, 100, debtor.WalletQuota)
			assert.Equal(t, 6, debtor.DirectQuota)

			buyer := Organization{Name: "reversal", Type: OrgTypeEnterprise, FundingMode: OrgFundingDirect, WalletQuota: 20}
			require.NoError(t, db.Create(&buyer).Error)
			hour := usageBucketOf(now) + 86400
			require.NoError(t, db.Create(&OrgUsageDaily{OrgId: buyer.Id, DayBucket: hour, ModelName: "alias", Requests: 1, ResellerOrgId: child.Id, ParentResellerId: 1, StandardQuota: 100, ChargedQuota: 80, CostQuota: 65, ParentCostQuota: 55, CommissionQuota: 15, ParentCommissionQuota: 10}).Error)
			order := TopUp{TradeNo: "risk-debit", Status: common.TopUpStatusSuccess, PaymentMethod: "card"}
			require.NoError(t, db.Create(&order).Error)
			require.NoError(t, insertLedger(db, 0, buyer.Id, 100, 11, LedgerTypeTopUp, order.TradeNo, ""))
			// A failed ledger write after commission reversal must roll everything back.
			failure := db.Callback().Create()
			require.NoError(t, failure.Before("gorm:create").Register("test:debt", func(tx *gorm.DB) {
				if row, ok := tx.Statement.Dest.(*CreditLedger); ok && row.Type == LedgerTypeReversalDebt {
					tx.AddError(gorm.ErrInvalidData)
				}
			}))
			_, _, err = ReverseOrgTopUpOrder(order.TradeNo)
			require.ErrorIs(t, err, gorm.ErrInvalidData)
			require.NoError(t, failure.Remove("test:debt"))
			require.NoError(t, db.First(&buyer, buyer.Id).Error)
			assert.Equal(t, 20, buyer.WalletQuota)
			var reversed int64
			require.NoError(t, db.Model(&ResellerSettlementAdjustment{}).Where("customer_org_id = ?", buyer.Id).Count(&reversed).Error)
			assert.Zero(t, reversed)
			_, spent, err := ReverseOrgTopUpOrder(order.TradeNo)
			require.NoError(t, err)
			assert.Equal(t, 80, spent)
			_, _, err = ReverseOrgTopUpOrder(order.TradeNo)
			require.ErrorIs(t, err, ErrTopUpStatusInvalid)
			require.NoError(t, db.First(&buyer, buyer.Id).Error)
			assert.Equal(t, -55, buyer.WalletQuota)
			require.NoError(t, IncreaseOrgQuota(buyer.Id, 60))
			require.NoError(t, db.First(&buyer, buyer.Id).Error)
			assert.Equal(t, 5, buyer.WalletQuota)
			route := Channel{Name: "pricing", ModelMapping: common.GetPointer(`{"alias":"upstream"}`)}
			require.NoError(t, db.Create(&route).Error)
			require.NoError(t, db.Create(&QuotaData{ChannelID: route.Id, ModelName: "alias", CreatedAt: hour, Count: 1, Quota: 100}).Error)
			_, err = RecordCustomChannelPrices(route.Id, map[string]map[string]any{"upstream": {"model_price": 0.0001}}, true, hour)
			require.NoError(t, err)
			missing, err := ChannelPurchasePrice(route.Id, "upstream", hour-1)
			require.NoError(t, err)
			assert.Nil(t, missing)
			margins, err := financeMargins(hour+1, hour+3599)
			require.NoError(t, err)
			require.Len(t, margins, 1)
			assert.Equal(t, FinanceMargin{Model: "alias", Net: 55, LowUSD: 0.0001, HighUSD: 0.0001, Missing: []int{}}, margins[0])
			_, err = RecordCustomChannelPrices(route.Id, nil, true, hour+12)
			require.NoError(t, err)
			margins, err = financeMargins(hour, hour+3599)
			require.NoError(t, err)
			require.Len(t, margins, 1)
			assert.Equal(t, []int{route.Id}, margins[0].Missing)

			// Email invitations require the mailed secret, not a guessable offer ID.
			existing := User{Id: 72, Username: "existing-invitee", Email: "existing@example.org", AffCode: "existing-invitee", Status: common.UserStatusEnabled, AuthVersion: 1, CreatedAt: common.GetTimestamp() - 60}
			require.NoError(t, db.Create(&existing).Error)
			emailOffer, emailCode, err := InviteSubResellerByEmail(1, 10, " Existing@Example.org ", "Email Secondary", 90)
			require.NoError(t, err)
			assert.Equal(t, "existing@example.org", emailOffer.Email)
			assert.NotEqual(t, emailCode, *emailOffer.CodeHash)
			listed, err := PendingDistributorOffers(1)
			require.NoError(t, err)
			for _, entry := range listed {
				if entry.Id == emailOffer.Id {
					assert.Equal(t, existing.Email, entry.Email)
					body, err := common.Marshal(entry)
					require.NoError(t, err)
					assert.NotContains(t, string(body), emailCode)
					assert.NotContains(t, string(body), *emailOffer.CodeHash)
				}
			}
			preview, err := EmailDistributorOffer(emailCode)
			require.NoError(t, err)
			assert.Equal(t, "Primary", preview.ParentName)
			require.Error(t, ResolveSubResellerOffer(emailOffer.Id, existing.Id, true))
			require.Error(t, ResolveEmailDistributorOffer(strings.Repeat("a", 64), existing.Id))
			require.Error(t, ResolveEmailDistributorOffer(emailCode, 42))
			require.Error(t, RegisterInvitedSubReseller(&User{Username: "wrong-mail", Email: "other@example.org", Password: "SecurePass123!"}, 0, emailCode))
			_, _, err = InviteSubResellerByEmail(1, 10, existing.Email, "Duplicate Pending", 90)
			require.Error(t, err)
			require.NoError(t, ResolveEmailDistributorOffer(emailCode, existing.Id))
			require.Error(t, ResolveEmailDistributorOffer(emailCode, existing.Id))
			joined, err = GetResellerAdminOrg(existing.Id)
			require.NoError(t, err)
			require.NotNil(t, joined)
			assert.Equal(t, 1, joined.ParentResellerId)

			freshOffer, freshCode, err := InviteSubResellerByEmail(1, 10, "fresh@example.org", "Fresh Secondary", 90)
			require.NoError(t, err)
			assert.NotNil(t, freshOffer.CodeHash)
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("status", OrgStatusSuspended).Error)
			require.Error(t, RegisterInvitedSubReseller(&User{Username: "fresh-invitee", Email: freshOffer.Email, Password: "SecurePass123!"}, 0, freshCode))
			var accountCount int64
			require.NoError(t, db.Model(&User{}).Where("username = ?", "fresh-invitee").Count(&accountCount).Error)
			assert.Zero(t, accountCount, "failed activation must roll back account creation")
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("status", OrgStatusActive).Error)
			newUser := User{Username: "fresh-invitee", Email: freshOffer.Email, Password: "SecurePass123!", Role: common.RoleCommonUser}
			require.NoError(t, RegisterInvitedSubReseller(&newUser, 0, freshCode))
			require.Error(t, RegisterInvitedSubReseller(&User{Username: "replay", Email: freshOffer.Email, Password: "SecurePass123!"}, 0, freshCode))
			joined, err = GetResellerAdminOrg(newUser.Id)
			require.NoError(t, err)
			require.NotNil(t, joined)
			assert.Equal(t, 1, joined.ParentResellerId)
			assert.Equal(t, 0.9, WholesaleRatioFor("chat", ParseWholesaleRatios(joined.WholesaleRatios)))

			// New invitations carry no commercial terms. Until an exact model
			// quote is saved, the secondary has a closed model allow-list.
			unpriced, unpricedCode, err := InviteSubResellerByEmail(1, 10, "unpriced@example.org", "Unpriced Secondary", 0)
			require.NoError(t, err)
			assert.Zero(t, unpriced.Percent)
			unpricedUser := User{Username: "unpriced-invitee", Email: unpriced.Email, Password: "SecurePass123!", Role: common.RoleCommonUser}
			require.NoError(t, db.Model(&Organization{}).Where("id = ?", 1).Update("manage_children", false).Error)
			require.Error(t, RegisterInvitedSubReseller(&unpricedUser, 0, unpricedCode))
			require.NoError(t, RequestDistributorManagement(1, 10, "Renew permission"))
			require.NoError(t, UpdateDistributorConfig(1, 2, nil, map[string]any{"manage_children": true}, nil))
			manual, err := LatestManagementRequest(1)
			require.NoError(t, err)
			require.NotNil(t, manual)
			assert.Equal(t, OrgApplicationApproved, manual.Status)
			assert.Equal(t, 2, manual.ReviewerId)
			require.Error(t, ReviewDistributorManagement(manual.Id, 2, true, "already granted manually"))
			require.NoError(t, RegisterInvitedSubReseller(&unpricedUser, 0, unpricedCode))
			unpricedOrg, err := GetResellerAdminOrg(unpricedUser.Id)
			require.NoError(t, err)
			require.NotNil(t, unpricedOrg)
			assert.Equal(t, OrgModelScopeQuoted, unpricedOrg.ModelScope)
			assert.Empty(t, unpricedOrg.AllowedModelSet())
			parentOrg, err := GetOrganizationById(1)
			require.NoError(t, err)
			t.Run("legacy classification and exclusive primary funds", func(t *testing.T) {
				account := Organization{Name: "account-check", Type: OrgTypeReseller, Status: OrgStatusActive, WalletQuota: 80}
				require.NoError(t, db.Create(&account).Error)
				_, e := AdjustOrganizationAccount(account.Id, "add", 5, 10, "", "", "grant", nil)
				require.ErrorIs(t, e, ErrDistributor)
				require.Error(t, ClassifyLegacyWallet(account.Id, 10, 81, DistributorGrant, "reviewed"))
				require.NoError(t, ClassifyLegacyWallet(account.Id, 10, 80, DistributorGrant, "reviewed"))
				require.Error(t, ClassifyLegacyWallet(account.Id, 10, 80, DistributorGrant, "replay"))
				accounts := DistributorAccounts{PlatformID: account.Id}
				failed, e := accounts.Apply(true, WalletDelta{account.Id, 81})
				require.NoError(t, e)
				assert.Equal(t, account.Id, failed)
				failed, e = accounts.Apply(true, WalletDelta{account.Id, 80})
				require.NoError(t, e)
				require.Zero(t, failed)
				_, e = AdjustOrganizationAccount(account.Id, "add", 10, 10, "test-direct", "", DistributorDirect, nil)
				require.NoError(t, e)
				_, e = accounts.Apply(false, WalletDelta{account.Id, -10})
				require.NoError(t, e)
				require.NoError(t, db.First(&account, account.Id).Error)
				assert.Equal(t, 10, account.SpendingBalance())
				assert.Equal(t, 10, account.PlatformQuota)
				stale := 9
				_, e = AdjustOrganizationAccount(account.Id, "set", 0, 10, "", "clear", "grant", &stale)
				require.ErrorIs(t, e, ErrDistributor)
				reviewed := 10
				_, e = AdjustOrganizationAccount(account.Id, "set", 0, 10, "", "clear", "grant", &reviewed)
				require.NoError(t, e)
				require.NoError(t, db.First(&account, account.Id).Error)
				assert.Equal(t, 10, account.SpendingBalance())
				assert.Zero(t, account.PlatformQuota)
				assert.Zero(t, account.WalletQuota)
				failed, e = accounts.Apply(true, WalletDelta{account.Id, 1})
				require.NoError(t, e)
				assert.Equal(t, account.Id, failed)
			})
			t.Run("child catalogs isolate customer groups", func(t *testing.T) {
				tx := db.Begin()
				require.NoError(t, tx.Error)
				old := DB
				DB = tx
				defer func() { DB = old; tx.Rollback() }()
				customer := Organization{Name: "private-customer", PriceGroup: "only-one-child"}
				require.NoError(t, tx.Create(&customer).Error)
				require.NoError(t, tx.Create(&ResellerCustomerLink{ResellerOrgId: unpricedOrg.Id, CustomerOrgId: customer.Id}).Error)
				require.NoError(t, tx.Create(&Ability{Group: customer.PriceGroup, Model: "chat", ChannelId: 9991, Enabled: true}).Error)
				rows := []SubReseller{{Id: unpricedOrg.Id, Organization: *unpricedOrg}, {Id: 9999, Organization: Organization{Id: 9999, ParentResellerId: 1}}}
				require.NoError(t, PopulateChildCatalogs(&Organization{Id: 1}, rows, false))
				assert.Contains(t, rows[0].Catalog, "chat")
				assert.NotContains(t, rows[1].Catalog, "chat")
			})
			defaultRoutes := DistributorChannelSources{"chat": {{""}}, "hidden": {{""}}, "chat-pro": {{""}}}
			assert.Empty(t, OfferableCatalog(AffordableDistributorModels(parentOrg, unpricedOrg, []string{"chat", "hidden"}, defaultRoutes), unpricedOrg.AllowedModelSet()))
			assert.Equal(t, 1.0, WholesaleRatioFor("chat", ParseWholesaleRatios(unpricedOrg.WholesaleRatios)))
			newQuote := DistributorQuote{Catalog: []string{"chat", "hidden"}, Percent: map[string]int{"chat": 80}}
			require.NoError(t, ChangeDistributorTerms(1, unpricedOrg.Id, 10, DistributorActionModels, 0, unpricedOrg.ConfigVersion, "", newQuote))
			require.NoError(t, db.First(unpricedOrg, unpricedOrg.Id).Error)
			assert.Equal(t, map[string]bool{"=chat": true}, unpricedOrg.AllowedModelSet())
			assert.Equal(t, []string{"chat"}, OfferableCatalog(AffordableDistributorModels(parentOrg, unpricedOrg, []string{"chat", "chat-pro", "hidden"}, defaultRoutes), unpricedOrg.AllowedModelSet()))
			assert.Equal(t, 0.8, SourceWholesaleRatio("chat", "", ParseWholesaleRatios(unpricedOrg.WholesaleRatios)))
			childRows, err := SubResellers(1)
			require.NoError(t, err)
			for _, row := range childRows {
				if row.Id == unpricedOrg.Id {
					assert.True(t, row.PricingByModel)
					assert.Equal(t, []string{"chat"}, row.QuotedModels)
					assert.False(t, row.AwaitingPrices)
				}
			}
			// Withdrawing the last quote waits for the child's acceptance and
			// then closes the model again; the global default never grants access.
			withdraw := DistributorQuote{Catalog: []string{"chat", "hidden"}, Percent: map[string]int{"chat": 0}}
			require.NoError(t, ChangeDistributorTerms(1, unpricedOrg.Id, 10, DistributorActionModels, 0, unpricedOrg.ConfigVersion, "", withdraw))
			require.NoError(t, db.First(unpricedOrg, unpricedOrg.Id).Error)
			assert.Equal(t, map[string]bool{"=chat": true}, unpricedOrg.AllowedModelSet())
			require.NoError(t, ChangeDistributorTerms(1, unpricedOrg.Id, unpricedUser.Id, DistributorActionAcceptModels, 0, unpricedOrg.ConfigVersion, "", withdraw))
			require.NoError(t, db.First(unpricedOrg, unpricedOrg.Id).Error)
			assert.Empty(t, unpricedOrg.AllowedModelSet())
			assert.Empty(t, OfferableCatalog([]string{"chat", "chat-pro"}, unpricedOrg.AllowedModelSet()))
			require.Error(t, ChangeDistributorTerms(1, unpricedOrg.Id, 10, DistributorActionPrice, 90, unpricedOrg.ConfigVersion, "", DistributorQuote{}), "global pricing must not bypass the per-model gate")
			pendingQuote := DistributorQuote{Catalog: []string{"chat", "hidden"}, Percent: map[string]int{"chat": 120}}
			require.NoError(t, ChangeDistributorTerms(1, unpricedOrg.Id, 10, DistributorActionModels, 0, unpricedOrg.ConfigVersion, "", pendingQuote))
			require.NoError(t, db.First(unpricedOrg, unpricedOrg.Id).Error)
			assert.Empty(t, unpricedOrg.AllowedModelSet(), "an unaccepted quote must not enable the model")
			require.NoError(t, ChangeDistributorTerms(1, unpricedOrg.Id, unpricedUser.Id, DistributorActionAcceptModels, 0, unpricedOrg.ConfigVersion, "", pendingQuote))
			require.NoError(t, db.First(unpricedOrg, unpricedOrg.Id).Error)
			assert.Equal(t, map[string]bool{"=chat": true}, unpricedOrg.AllowedModelSet())

			// Existing-user invitations use the same closed-by-default path.
			existingUser := User{Username: "existing-unpriced", AffCode: "EXISTING_UNPRICED", Status: common.UserStatusEnabled, CreatedAt: common.GetTimestamp() - 1}
			require.NoError(t, db.Create(&existingUser).Error)
			require.NoError(t, InviteSubReseller(1, 10, existingUser.Id, "Existing Unpriced", 0))
			pendingUserOffers, err := DistributorOffers(existingUser.Id)
			require.NoError(t, err)
			require.Len(t, pendingUserOffers, 1)
			require.NoError(t, ResolveSubResellerOffer(pendingUserOffers[0].Id, existingUser.Id, true))
			existingUnpriced, err := GetResellerAdminOrg(existingUser.Id)
			require.NoError(t, err)
			require.NotNil(t, existingUnpriced)
			assert.Equal(t, OrgModelScopeQuoted, existingUnpriced.ModelScope)
			assert.Empty(t, existingUnpriced.AllowedModelSet())
			// A source override is optional, but cannot enable an otherwise
			// unpriced model and expose other sources at the internal 100% floor.
			sourceOnly := DistributorQuote{Catalog: []string{"chat"}, Sources: map[string][]string{"chat": {"official"}}, Percent: map[string]int{"~source/official/chat": 75}}
			require.NoError(t, ChangeDistributorTerms(1, existingUnpriced.Id, 10, DistributorActionModels, 0, existingUnpriced.ConfigVersion, "", sourceOnly))
			require.NoError(t, db.First(existingUnpriced, existingUnpriced.Id).Error)
			assert.Empty(t, existingUnpriced.AllowedModelSet())
			baseQuote := DistributorQuote{Catalog: []string{"chat"}, Sources: sourceOnly.Sources, Percent: map[string]int{"chat": 80}}
			require.NoError(t, ChangeDistributorTerms(1, existingUnpriced.Id, 10, DistributorActionModels, 0, existingUnpriced.ConfigVersion, "", baseQuote))
			require.NoError(t, db.First(existingUnpriced, existingUnpriced.Id).Error)
			assert.Equal(t, map[string]bool{"=chat": true}, existingUnpriced.AllowedModelSet())

			expiredOffer, expiredCode, err := InviteSubResellerByEmail(1, 10, "expired@example.org", "Expired Secondary", 90)
			require.NoError(t, err)
			require.NoError(t, db.Model(expiredOffer).Update("expires_at", common.GetTimestamp()-1).Error)
			_, err = EmailDistributorOffer(expiredCode)
			require.Error(t, err)
			require.Error(t, RegisterInvitedSubReseller(&User{Username: "expired-invitee", Email: expiredOffer.Email, Password: "SecurePass123!"}, 0, expiredCode))
			cancelOffer, cancelCode, err := InviteSubResellerByEmail(1, 10, "cancel@example.org", "Cancelled Secondary", 90)
			require.NoError(t, err)
			require.NoError(t, CancelDistributorOffer(1, 10, cancelOffer.Id))
			_, err = EmailDistributorOffer(cancelCode)
			require.Error(t, err)

			// Racing registrations may create at most one account and organization.
			concurrent, raceCode, err := InviteSubResellerByEmail(1, 10, "race@example.org", "Racing Secondary", 90)
			require.NoError(t, err)
			results := make(chan error, 2)
			for _, name := range []string{"racer-one", "racer-two"} {
				go func() {
					results <- RegisterInvitedSubReseller(&User{Username: name, Email: concurrent.Email, Password: "SecurePass123!", Role: common.RoleCommonUser}, 0, raceCode)
				}()
			}
			success := 0
			for range 2 {
				if <-results == nil {
					success++
				}
			}
			assert.Equal(t, 1, success)
			var racedUsers int64
			require.NoError(t, db.Model(&User{}).Where("email = ?", concurrent.Email).Count(&racedUsers).Error)
			assert.EqualValues(t, 1, racedUsers)
		})
	}
}

func TestModelQuoteDependentReset(t *testing.T) {
	parent := Organization{WholesaleRatios: `{"=chat":0.5,"=~source/official/chat":0.8}`}
	child := Organization{WholesaleRatios: `{"=chat":0.6,"=~source/official/chat":0.9}`}
	quote := DistributorQuote{Catalog: []string{"chat"}, Sources: map[string][]string{"chat": {"official"}}}
	patch := map[string]int{"chat": 85, "~source/official/chat": 0}
	live, pending, err := child.modelQuote(&parent, quote, patch, false)
	require.NoError(t, err)
	assert.JSONEq(t, child.WholesaleRatios, live)
	assert.JSONEq(t, `{"chat":85,"~source/official/chat":0}`, pending)
	live, pending, err = child.modelQuote(&parent, quote, patch, true)
	require.NoError(t, err)
	assert.JSONEq(t, `{"=chat":0.85}`, live)
	assert.Empty(t, pending)
}
