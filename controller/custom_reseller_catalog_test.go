package controller

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestAdminGetResellerModelUpstreams(t *testing.T) {
	previousDB, previousMain, previousLog := model.DB, common.MainDatabaseType(), common.LogDatabaseType()
	previousPath, previousMaster := common.SQLitePath, common.IsMasterNode
	common.SQLitePath, common.IsMasterNode = t.TempDir()+"/reseller_catalog.db", false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	db := model.DB
	db.Config.NamingStrategy = schema.NamingStrategy{TablePrefix: "rcat_" + common.GetUUID() + "_"}
	require.NoError(t, db.AutoMigrate(
		&model.Organization{},
		&model.Channel{},
		&model.Ability{},
		&model.Supplier{},
		&model.SupplierChannel{},
		&model.SupplierModel{},
		&model.ResellerRouting{},
	))
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.SQLitePath, common.IsMasterNode = previousPath, previousMaster
	})

	org := model.Organization{
		Name:            "Reseller Alpha",
		Type:            model.OrgTypeReseller,
		Status:          model.OrgStatusActive,
		AllowedModels:   `["seedance-2.0","gpt-5.2"]`,
		WholesaleRatios: `{"seedance-2.0":0.85}`,
		ModelLimits:     `{"seedance-2.0":{"daily_quota_limit":500000,"max_concurrency":10,"rpm_limit":60,"tpm_limit":100000}}`,
	}
	require.NoError(t, db.Create(&org).Error)

	chCheap := model.Channel{Name: "Ark Direct", Type: 1, Status: common.ChannelStatusEnabled, Models: "seedance-2.0,gpt-5.2"}
	chPricier := model.Channel{Name: "Relay B", Type: 1, Status: common.ChannelStatusEnabled, Models: "seedance-2.0"}
	chDisabled := model.Channel{Name: "Disabled C", Type: 1, Status: common.ChannelStatusManuallyDisabled, Models: "seedance-2.0"}
	require.NoError(t, db.Create(&chCheap).Error)
	require.NoError(t, db.Create(&chPricier).Error)
	require.NoError(t, db.Create(&chDisabled).Error)

	supA := model.Supplier{Code: "SUP-A", LegalName: "Supplier A LLC", ShortName: "SupA", Status: model.SupplierStatusActive, Grade: "A", PromptRetention: "zero", DataRegion: "SG"}
	supB := model.Supplier{Code: "SUP-B", LegalName: "Supplier B LLC", ShortName: "SupB", Status: model.SupplierStatusActive, Grade: "B"}
	require.NoError(t, db.Create(&supA).Error)
	require.NoError(t, db.Create(&supB).Error)

	require.NoError(t, db.Create(&model.SupplierChannel{SupplierId: supA.Id, ChannelId: chCheap.Id}).Error)
	require.NoError(t, db.Create(&model.SupplierChannel{SupplierId: supB.Id, ChannelId: chPricier.Id}).Error)

	d72 := 72.0
	d88 := 88.0
	conc := 100
	// Exact channel row beats ChannelId=0 fallback.
	require.NoError(t, db.Create(&model.SupplierModel{
		SupplierId: supA.Id, ChannelId: 0, ModelName: "seedance-2.0", DiscountPct: &d88, Source: "fallback", Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&model.SupplierModel{
		SupplierId: supA.Id, ChannelId: chCheap.Id, ModelName: "seedance-2.0", DiscountPct: &d72, Source: "official", Variant: "std", Concurrency: &conc, Enabled: true,
	}).Error)
	require.NoError(t, db.Create(&model.SupplierModel{
		SupplierId: supB.Id, ChannelId: chPricier.Id, ModelName: "seedance-2.0", DiscountPct: &d88, Source: "third_party_relay", Enabled: true,
	}).Error)

	require.NoError(t, model.SaveResellerRouting(&model.ResellerRouting{
		ResellerOrgId: org.Id,
		ChannelIdList: []int{chPricier.Id},
		RuleList:      []model.ResellerRoutingRule{{Model: "seedance-2.0", ChannelId: chPricier.Id, Priority: 10, Weight: 5}},
	}))

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/admin/organizations/:id/model-upstreams", AdminGetResellerModelUpstreams)

	req := httptest.NewRequest(http.MethodGet, "/api/admin/organizations/"+strconv.Itoa(org.Id)+"/model-upstreams", nil)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)

	var resp struct {
		Success bool                               `json:"success"`
		Data    model.ResellerModelCatalogResponse `json:"data"`
	}
	require.NoError(t, common.Unmarshal(w.Body.Bytes(), &resp))
	require.True(t, resp.Success)
	assert.Equal(t, []int{chPricier.Id}, resp.Data.BoundChannels)
	require.Len(t, resp.Data.Models, 2)

	var seedance *model.ResellerModelCatalogItem
	for i := range resp.Data.Models {
		if resp.Data.Models[i].ModelName == "seedance-2.0" {
			seedance = &resp.Data.Models[i]
			break
		}
	}
	require.NotNil(t, seedance)
	assert.True(t, seedance.Allowed)
	assert.Equal(t, "字节跳动", seedance.Vendor)
	require.NotNil(t, seedance.WholesaleRatio)
	assert.InDelta(t, 0.85, *seedance.WholesaleRatio, 0.0001)
	require.NotNil(t, seedance.MinDiscountPct)
	assert.InDelta(t, 72.0, *seedance.MinDiscountPct, 0.0001)
	require.NotNil(t, seedance.ModelLimit)
	assert.Equal(t, int64(500000), seedance.ModelLimit.DailyQuotaLimit)
	assert.Equal(t, 10, seedance.ModelLimit.MaxConcurrency)
	assert.Equal(t, 60, seedance.ModelLimit.RpmLimit)
	assert.Equal(t, int64(100000), seedance.ModelLimit.TpmLimit)

	// Disabled channel is excluded; cheapest discount comes first.
	require.Len(t, seedance.Upstreams, 2)
	assert.Equal(t, chCheap.Id, seedance.Upstreams[0].ChannelId)
	assert.Equal(t, "SupA", seedance.Upstreams[0].SupplierName)
	assert.Equal(t, "official", seedance.Upstreams[0].Source)
	assert.Equal(t, []string{"official"}, seedance.Upstreams[0].Sources)
	cfg := &model.ResellerRouting{ChannelIdList: []int{chCheap.Id, chPricier.Id}}
	channels, err := model.DistributorChannels(cfg, nil)
	require.NoError(t, err)
	sources, err := model.DistributorModelSources(channels, []string{"seedance-2.0"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"seedance-2.0": {"official", "third_party_relay"}}, sources)
	cfg.RuleList = []model.ResellerRoutingRule{{Model: "seedance-2.0", ChannelId: chCheap.Id, Exclusive: true}}
	channels, err = model.DistributorChannels(cfg, nil)
	require.NoError(t, err)
	sources, err = model.DistributorModelSources(channels, []string{"seedance-2.0", "gpt-5.2"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"seedance-2.0": {"official"}, "gpt-5.2": {""}}, sources)
	require.NoError(t, db.Create(&[]model.SupplierModel{
		{SupplierId: supA.Id, ChannelId: chCheap.Id, ModelName: "seedance-2.0", Source: "account_pool", Variant: "alternate", Enabled: true},
		{SupplierId: supA.Id, ChannelId: chCheap.Id, ModelName: "seedance-2.0", Source: "official_key", Variant: "disabled"},
		{SupplierId: supA.Id, ModelName: "gpt-5.2", Source: "cloud_resale", Enabled: true},
	}).Error)
	sources, err = model.DistributorModelSources(channels, []string{"seedance-2.0", "gpt-5.2"})
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"seedance-2.0": {"account_pool", "official"}, "gpt-5.2": {"cloud_resale"}}, sources)
	assert.Equal(t, "zero", seedance.Upstreams[0].PromptRetention)
	assert.Equal(t, "SG", seedance.Upstreams[0].DataRegion)
	require.NotNil(t, seedance.Upstreams[0].DiscountPct)
	assert.InDelta(t, 72.0, *seedance.Upstreams[0].DiscountPct, 0.0001)
	assert.False(t, seedance.Upstreams[0].Bound)

	assert.Equal(t, chPricier.Id, seedance.Upstreams[1].ChannelId)
	assert.True(t, seedance.Upstreams[1].Bound)
	require.NotNil(t, seedance.Upstreams[1].Priority)
	assert.Equal(t, int64(10), *seedance.Upstreams[1].Priority)
	// A disabled channel-specific row must not supply the discount for a manual entry.
	require.NoError(t, db.Model(&model.SupplierModel{}).Where("supplier_id=? AND channel_id=? AND model_name=?", supA.Id, 0, "gpt-5.2").Update("discount_pct", 90).Error)
	require.NoError(t, db.Create(&model.SupplierModel{SupplierId: supA.Id, ChannelId: chCheap.Id, ModelName: "gpt-5.2", Enabled: false, Source: "account_pool", DiscountPct: &d72}).Error)
	fresh, err := model.BuildResellerModelCatalog(&org)
	require.NoError(t, err)
	var selected *model.ResellerUpstreamOffer
	for _, m := range fresh.Models {
		if m.ModelName == "gpt-5.2" {
			require.Len(t, m.Upstreams, 1)
			selected = &m.Upstreams[0]
		}
	}
	require.NotNil(t, selected)
	assert.Equal(t, "cloud_resale", selected.Source)
	require.NotNil(t, selected.DiscountPct)
	assert.Equal(t, 90.0, *selected.DiscountPct)

	// A saved nature-specific discount remains visible in the details even
	// when its model is no longer listed by any enabled channel.
	sourceOnly := org
	sourceOnly.WholesaleRatios = `{"=~source/official/retired-model":0.8,"=~source/third_party_relay/retired-model":0.9}`
	catalog, err := model.BuildResellerModelCatalog(&sourceOnly)
	require.NoError(t, err)
	found := false
	for _, item := range catalog.Models {
		if item.ModelName == "retired-model" {
			found = true
			assert.Empty(t, item.Upstreams)
		}
	}
	assert.True(t, found, "source-only prices counted in the list must appear in details")
}

func TestUnpricedSecondaryCanSeeModelCatalogForPricing(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.Organization{}, &model.ResellerCustomerLink{}, &model.Ability{}, &model.Channel{}, &model.Supplier{}, &model.SupplierChannel{}, &model.SupplierModel{}))
	previous := setting.ResellerRoutingEnabled
	setting.ResellerRoutingEnabled = false
	t.Cleanup(func() { setting.ResellerRoutingEnabled = previous })
	parent := model.Organization{Name: "Primary", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, WholesaleRatios: `{"*":0.6}`}
	require.NoError(t, db.Create(&parent).Error)
	child := model.Organization{Name: "Unpriced", Type: model.OrgTypeReseller, Status: model.OrgStatusActive, ParentResellerId: parent.Id, ModelScope: model.OrgModelScopeQuoted, AllowedModels: `[]`, WholesaleRatios: `{"*":1}`}
	require.NoError(t, db.Create(&child).Error)
	channel := model.Channel{Name: "Open", Type: 1, Status: common.ChannelStatusEnabled, Models: "chat"}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "chat", ChannelId: channel.Id, Enabled: true}).Error)
	catalog, sources, err := childQuoteCatalog(&parent, &child)
	require.NoError(t, err)
	assert.Equal(t, []string{"chat"}, catalog, "parent can quote models even while the child cannot use them")
	assert.Empty(t, model.OfferableCatalog(catalog, child.AllowedModelSet()), "runtime catalog remains closed")
	assert.Equal(t, []string{""}, sources["chat"])
}

func TestDistributorManagementReviewRequiresPlatformAdmin(t *testing.T) {
	admin, _ := setupAccessTokenAudit(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.Organization{}, &model.ResellerAdmin{}, &model.OrgApplication{}, &model.OrgAuditLog{}, &model.CustomNotification{}))
	applicant := model.User{Username: "reseller-request", Role: common.RoleCommonUser, Group: "default", Status: common.UserStatusEnabled, AuthVersion: 1, AffCode: "req001"}
	require.NoError(t, db.Create(&applicant).Error)
	org := model.Organization{Name: "Applicant distributor", Type: model.OrgTypeReseller, Status: model.OrgStatusActive}
	require.NoError(t, db.Create(&org).Error)
	require.NoError(t, db.Create(&model.ResellerAdmin{ResellerOrgId: org.Id, UserId: applicant.Id, Status: model.OrgStatusActive}).Error)
	_, userSession := createAccessTokenTestSession(t, applicant.Id, common.GetUUID())
	_, adminSession := createAccessTokenTestSession(t, admin.Id, common.GetUUID())
	const request = "/api/reseller/children/management-request"
	const applications = "/api/admin/organizations/applications"
	r := gin.New()
	r.POST(request, middleware.UserAuth(), RequestDistributorManagement)
	r.GET(applications, middleware.AdminAuth(), AdminListOrgApplications)
	r.POST(applications+"/:id/management-review", middleware.AdminAuth(), AdminReviewDistributorManagement)
	require.Contains(t, accessTokenRequest(r, http.MethodPost, request, userSession, "", `{"reason":"Open a partner network"}`).Body.String(), `"success":true`)
	app, err := model.LatestManagementRequest(org.Id)
	require.NoError(t, err)
	require.NotNil(t, app)
	review := applications + "/" + strconv.Itoa(app.Id) + "/management-review"
	inbox := accessTokenRequest(r, http.MethodGet, applications+"?type=manage_children&status=pending", adminSession, "", "")
	require.Contains(t, inbox.Body.String(), "Open a partner network")
	assert.NotContains(t, accessTokenRequest(r, http.MethodPost, review, userSession, "", `{"approve":true}`).Body.String(), `"success":true`)
	require.NoError(t, db.First(&org, org.Id).Error)
	assert.False(t, org.ManageChildren)
	require.Contains(t, accessTokenRequest(r, http.MethodPost, review, adminSession, "", `{"approve":true}`).Body.String(), `"success":true`)
	require.NoError(t, db.First(&org, org.Id).Error)
	assert.True(t, org.ManageChildren)
	notices, _, err := model.ListCustomNotifications(applicant.Id)
	require.NoError(t, err)
	require.Len(t, notices, 1)
	assert.Contains(t, notices[0].Message.Error(), org.Name)
}

func TestDistributorActivationAndCatalog(t *testing.T) {
	user, legacy := setupAccessTokenAudit(t)
	db := model.DB
	require.NoError(t, db.AutoMigrate(&model.Supplier{}, &model.SupplierChannel{}, &model.SupplierModel{}, &model.Organization{}, &model.ResellerAdmin{}, &model.SubResellerOffer{}, &model.OrgAuditLog{}, &model.Token{}, &model.WorkspaceToken{}, &model.Channel{}, &model.Ability{}, &model.ResellerRouting{}))
	parent := model.Organization{Name: "Primary", WholesaleRatios: `{"*":0.6}`, Type: model.OrgTypeReseller, Status: model.OrgStatusActive}
	require.NoError(t, db.Create(&parent).Error)
	previous := setting.ResellerRoutingEnabled
	setting.ResellerRoutingEnabled = true
	t.Cleanup(func() {
		setting.ResellerRoutingEnabled = previous
		model.InvalidateResellerRoutingCache(parent.Id)

	})
	channel := model.Channel{Name: "Tier", Group: "partner", Type: 1, Status: common.ChannelStatusEnabled, Models: "gpt-4o-gizmo-123,hidden"}
	require.NoError(t, db.Create(&channel).Error)
	require.NoError(t, model.SaveResellerRouting(&model.ResellerRouting{ResellerOrgId: parent.Id, ChannelIdList: []int{channel.Id}, Fallback: true}))
	require.NoError(t, db.Model(&parent).Update("allowed_models", `["gpt-4o-gizmo-*"]`).Error)
	offer := model.SubResellerOffer{ParentId: parent.Id, UserId: user.Id, Name: "Secondary", Percent: 80, ExpiresAt: common.GetTimestamp() + 3600}
	require.NoError(t, db.Create(&offer).Error)
	identity, jwt := createAccessTokenTestSession(t, user.Id, common.GetUUID())
	other, _ := createAccessTokenTestSession(t, user.Id, common.GetUUID())
	router := gin.New()
	const path = "/api/organization/distributor-offers"
	router.POST(path, middleware.UserAuth(), ResolveDistributorOffer)
	router.PUT("/admin/:id", AdminUpdateOrganization)
	const team = "/api/reseller/team"
	router.GET(team, middleware.UserAuth(), MyDistributorTeam)
	require.NoError(t, db.Create(&model.ResellerAdmin{UserId: user.Id, ResellerOrgId: parent.Id, Status: model.OrgStatusActive}).Error)
	require.NoError(t, db.AutoMigrate(&model.ResellerSettlementItem{}, &model.ResellerSettlementAdjustment{}))
	visible := model.Organization{Name: "Visible partner", Type: model.OrgTypeReseller, ParentResellerId: parent.Id}
	terminal := model.Organization{Name: "Private terminal"}
	require.NoError(t, db.Create(&visible).Error)
	require.NoError(t, db.Create(&terminal).Error)
	parts, err := common.Marshal([]model.CommissionSums{{PartyID: visible.Id, Commission: 123}})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.ResellerSettlementItem{ResellerOrgId: parent.Id, CustomerOrgId: terminal.Id, Period: "2026-05", PartySnapshot: string(parts)}).Error)
	router.GET("/statement", middleware.UserAuth(), ExportDistributorStatement)
	statement := accessTokenRequest(router, http.MethodGet, "/statement?period=2026-05&org_id="+strconv.Itoa(visible.Id), jwt, "", "")
	require.Contains(t, statement.Body.String(), visible.Name)
	assert.NotContains(t, statement.Body.String(), terminal.Name)
	assert.Equal(t, "private, no-store", statement.Header().Get("Cache-Control"))
	require.NoError(t, db.AutoMigrate(&model.ResellerCustomerLink{}))
	require.NoError(t, db.Create(&model.ResellerCustomerLink{ResellerOrgId: visible.Id, CustomerOrgId: terminal.Id}).Error)
	draft := visible
	draft.WholesaleRatios = `{"*":0.5}`
	preview := previewDistributorModels(&visible, &draft, &parent, []string{"gpt-4o-gizmo-123", "hidden"}, []string{"gpt-4o-gizmo-123"}, nil, nil)
	assert.Contains(t, preview.Below, "gpt-4o-gizmo-123")
	assert.NotContains(t, preview.Allowed, "hidden")
	assert.Contains(t, preview.Removed, "gpt-4o-gizmo-123")
	draft.WholesaleRatios = `{"*":0.5,"=~source/official/gpt-4o-gizmo-123":0.7}`
	bySource := previewDistributorModels(&visible, &draft, &parent, []string{"gpt-4o-gizmo-123"}, []string{"gpt-4o-gizmo-123"}, nil, model.DistributorChannelSources{"gpt-4o-gizmo-123": {{"official"}}})
	assert.NotContains(t, bySource.Below, "gpt-4o-gizmo-123", "an affordable selected source must not be marked below cost")
	assert.NotContains(t, bySource.Removed, "gpt-4o-gizmo-123")
	draft.WholesaleRatios = `{"*":0.5}`
	require.NoError(t, preview.countAffected(parent.Id))
	assert.Equal(t, 1, preview.Children)
	assert.Equal(t, 1, preview.Customers)
	require.NoError(t, db.Model(&visible).Updates(map[string]any{"wholesale_ratios": draft.WholesaleRatios, "direct_quota": -10}).Error)
	// Adding another customer price group must not add a catalogue lookup.
	queries := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("test:count_catalog_queries", func(*gorm.DB) { queries++ }))
	defer db.Callback().Query().Remove("test:count_catalog_queries")
	groups, err := distributorAlerts()
	require.NoError(t, err)
	baselineQueries := queries
	require.Positive(t, baselineQueries)
	assert.Contains(t, groups["debt"], visible.Id)
	assert.Contains(t, groups["below"], visible.Id)
	// Retail below cost must be actionable in the customer's own group and scope.
	require.NoError(t, db.Model(&visible).Updates(map[string]any{"wholesale_ratios": `{"*":0.8}`}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "special", Model: "gpt-4o-gizmo-999", ChannelId: channel.Id, Enabled: true}).Error)
	require.NoError(t, db.Model(&terminal).Updates(map[string]any{"price_group": "special", "allowed_models": `["gpt-4o-gizmo-123"]`, "retail_discounts": `{"gpt-4o-gizmo-999":0.7}`}).Error)
	queries = 0
	groups, err = distributorAlerts()
	require.NoError(t, err)
	assert.Equal(t, baselineQueries, queries, "price groups should share bulk lookups")
	t.Logf("distributor alert query count for one and two price groups: %d and %d", baselineQueries, queries)
	assert.NotContains(t, groups["below"], visible.Id)
	previewGroups, err := model.DistributorGroups(parent.Id)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"default", "special"}, previewGroups)
	grouped, err := model.DistributorChannels(nil, previewGroups)
	require.NoError(t, err)
	assert.Contains(t, grouped, "gpt-4o-gizmo-999")
	require.NoError(t, db.Model(&terminal).Update("allowed_models", `["gpt-4o-gizmo-999"]`).Error)
	groups, err = distributorAlerts()
	require.NoError(t, err)
	assert.Contains(t, groups["below"], visible.Id)
	require.NoError(t, db.Create(&model.ResellerSettlementItem{ResellerOrgId: parent.Id, CustomerOrgId: terminal.Id, Period: "2026-04", PartySnapshot: string(parts)}).Error)
	router.GET("/monthly", middleware.UserAuth(), ListMyResellerSettlements)
	second := accessTokenRequest(router, http.MethodGet, "/monthly?p=2&page_size=1", jwt, "", "")
	require.Contains(t, second.Body.String(), `"total":2`)
	assert.Contains(t, second.Body.String(), "2026-04")
	assert.NotContains(t, second.Body.String(), "2026-05")
	assert.NotContains(t, second.Body.String(), terminal.Name)
	all := accessTokenRequest(router, http.MethodGet, "/statement", jwt, "", "")
	assert.Contains(t, all.Body.String(), "2026-05")
	assert.Contains(t, all.Body.String(), "2026-04")
	assert.NotContains(t, all.Body.String(), terminal.Name)
	roster := accessTokenRequest(router, http.MethodGet, team+"?org_id=999", jwt, "", "")
	require.Contains(t, roster.Body.String(), `"success":true`)
	assert.Contains(t, roster.Body.String(), user.Username)
	assert.NotContains(t, roster.Body.String(), `"email"`)
	deniedTeam := accessTokenRequest(router, http.MethodGet, team, legacy, "", "")
	assert.NotContains(t, deniedTeam.Body.String(), `"success":true`)
	supplier := model.Supplier{Code: "mixed", LegalName: "Mixed"}
	require.NoError(t, db.Create(&supplier).Error)
	require.NoError(t, db.Create(&model.SupplierChannel{SupplierId: supplier.Id, ChannelId: channel.Id}).Error)
	const customerModel = "gpt-4o-gizmo-999"
	require.NoError(t, db.Create(&model.SupplierModel{SupplierId: supplier.Id, ChannelId: channel.Id, ModelName: customerModel, Enabled: true, Source: "official"}).Error)
	require.NoError(t, db.Model(&visible).Update("wholesale_ratios", `{"*":0.7,"=~source/official/gpt-4o-gizmo-999":0.9}`).Error)
	require.NoError(t, db.Model(&terminal).Update("retail_discounts", `{"gpt-4o-gizmo-999":0.8}`).Error)
	_, msg := validateCustomerOffer(&visible, "special", []string{customerModel}, map[string]float64{customerModel: 0.8})
	assert.Contains(t, msg, "客户售价低于进价")
	_, msg = validateCustomerOffer(&visible, "special", []string{customerModel}, map[string]float64{customerModel: 0.9})
	assert.Empty(t, msg)
	groups, err = distributorAlerts()
	require.NoError(t, err)
	assert.Contains(t, groups["below"], visible.Id)
	require.NoError(t, db.Model(&visible).Update("wholesale_ratios", `{"*":0.8}`).Error)
	const name = "gpt-4o-gizmo-123"
	low, high := 70.0, 90.0
	require.NoError(t, db.Create(&[]model.SupplierModel{
		{SupplierId: supplier.Id, ChannelId: channel.Id, ModelName: name, Enabled: true, Source: "official", DiscountPct: &high},
		{SupplierId: supplier.Id, ChannelId: channel.Id, ModelName: name, Enabled: true, Source: "account_pool", DiscountPct: &low},
	}).Error)

	require.NoError(t, db.Model(&parent).Update("manage_children", true).Error)
	require.NoError(t, db.Model(&visible).Update("status", model.OrgStatusActive).Error)
	const manage = "/api/reseller/children/manage"
	router.POST(manage, middleware.UserAuth(), ManageDistributor)
	quote := `{"action":"models","child_id":` + strconv.Itoa(visible.Id) + `,"config_version":0,"models":{"gpt-4o-gizmo-123":75}`
	deniedQuote := accessTokenRequest(router, http.MethodPost, manage, jwt, "", quote+`}`)
	assert.Contains(t, deniedQuote.Body.String(), `"success":false`)
	confirmedQuote := accessTokenRequest(router, http.MethodPost, manage, jwt, "", quote+`,"confirmed_sources":{"gpt-4o-gizmo-123":["account_pool","official"]}}`)
	require.Contains(t, confirmedQuote.Body.String(), `"success":true`)
	require.NoError(t, db.Where("user_id = ?", user.Id).Delete(&model.ResellerAdmin{}).Error)
	assert.NotContains(t, accessTokenRequest(router, http.MethodGet, team, jwt, "", "").Body.String(), `"success":true`)
	body := `{"id":` + strconv.Itoa(offer.Id) + `,"accept":true}`
	denied := accessTokenRequest(router, http.MethodPost, path, legacy, "", body)
	assert.NotContains(t, denied.Body.String(), `"success":true`)
	resp := accessTokenRequest(router, http.MethodPost, path, jwt, "", body)
	require.Contains(t, resp.Body.String(), `"success":true`)
	for _, id := range []service.AuthIdentity{identity, other} {
		_, _, err := service.ValidateLoginSession(id)
		require.ErrorIs(t, err, service.ErrLoginSessionRevoked)
	}
	replay := accessTokenRequest(router, http.MethodPost, path, jwt, "", body)
	assert.NotContains(t, replay.Body.String(), `"success":true`)
	child, err := model.GetResellerAdminOrg(user.Id)
	require.NoError(t, err)
	require.NotNil(t, child)
	t.Cleanup(func() { model.InvalidateResellerRoutingCache(child.Id) })
	assert.Empty(t, child.AllowedModels)
	assert.Equal(t, []string{"gpt-4o-gizmo-123"}, resellerOfferableModels(child, "tier"))
	effective, _, err := model.ResellerEffectiveModels(child, &model.ResellerRouting{})
	require.NoError(t, err)
	assert.Equal(t, []string{"gpt-4o-gizmo-123"}, effective)
	require.NoError(t, db.Model(&parent).Update("allowed_models", "").Error)
	assert.ElementsMatch(t, []string{"hidden", "gpt-4o-gizmo-123"}, resellerOfferableModels(child, "tier"))
	require.NoError(t, db.Model(&parent).Update("wholesale_ratios", `{"*":0.6,"hidden":0.95}`).Error)
	assert.Equal(t, []string{"gpt-4o-gizmo-123"}, resellerOfferableModels(child, "tier"))
	// A cheaper unbound source cannot make an otherwise unprofitable route usable.
	unbound := *child
	unbound.WholesaleRatios = `{"*":0.5,"=~source/cloud_resale/gpt-4o-gizmo-123":0.9}`
	assert.Empty(t, resellerOfferableModels(&unbound, "tier"))
	// The two sources share one channel. Different effective rates are ambiguous.
	unbound.WholesaleRatios = `{"*":0.8,"=~source/official/gpt-4o-gizmo-123":0.9}`
	assert.Empty(t, resellerOfferableModels(&unbound, "tier"))
	child.ModelScope = "none"
	assert.Empty(t, resellerOfferableModels(child, "tier"))
	require.NoError(t, db.AutoMigrate(&model.OrgAccount{}, &model.ResellerCustomerLink{}))
	edit := "/admin/" + strconv.Itoa(child.Id)
	saved := accessTokenRequest(router, http.MethodPut, edit, "", "", `{"remark":"operations","config_version":0}`)
	require.Contains(t, saved.Body.String(), `"success":true`)
	stale := accessTokenRequest(router, http.MethodPut, edit, "", "", `{"remark":"stale","config_version":0}`)
	assert.NotContains(t, stale.Body.String(), `"success":true`)
	after, err := model.GetOrganizationById(child.Id)
	require.NoError(t, err)
	assert.Equal(t, "operations", after.Remark)
	assert.Equal(t, "inherit", after.ModelScope)
	assert.Equal(t, child.WholesaleRatios, after.WholesaleRatios)
	assert.Equal(t, parent.Id, model.DistributorRouteID(after.Id, after.ParentResellerId))
	// Price and channel changes are one versioned write.
	failed := accessTokenRequest(router, http.MethodPut, edit, "", "", `{"config_version":1,"remark":"partial","routing":{"channel_ids":[123456]}}`)
	require.Contains(t, failed.Body.String(), `"success":false`)
	after, err = model.GetOrganizationById(child.Id)
	require.NoError(t, err)
	assert.Equal(t, "operations", after.Remark)
	assert.Equal(t, int64(1), after.ConfigVersion)
	combined := accessTokenRequest(router, http.MethodPut, edit, "", "", `{"config_version":1,"remark":"combined","routing":{"channel_ids":[`+strconv.Itoa(channel.Id)+`],"fallback":true,"affinity_off":true}}`)
	require.Contains(t, combined.Body.String(), `"success":true`)
	savedRoute, err := model.GetResellerRouting(child.Id)
	require.NoError(t, err)
	require.NotNil(t, savedRoute)
	assert.True(t, savedRoute.Fallback)
	assert.True(t, savedRoute.AffinityOff)
	assert.Equal(t, []int{channel.Id}, savedRoute.ChannelIdList)
	assert.Equal(t, child.Id, model.DistributorRouteID(after.Id, after.ParentResellerId))
	router.POST("/admin/:id/preview", AdminDistributionPreview)
	quoted := model.Organization{Name: "Quoted", Type: model.OrgTypeReseller, ParentResellerId: parent.Id, ModelScope: model.OrgModelScopeQuoted, AllowedModels: `["hidden"]`, WholesaleRatios: `{"*":1}`}
	require.NoError(t, db.Create(&quoted).Error)
	t.Cleanup(func() { model.InvalidateResellerRoutingCache(quoted.Id) })
	for _, tc := range []struct {
		payload  string
		selected []string
	}{
		{`{"channel_ids":[` + strconv.Itoa(channel.Id) + `]}`, []string{"hidden"}},
		{`{"model_scope":"none"}`, nil},
		{`{"model_scope":"inherit","allowed_models":[]}`, []string{name, "hidden"}},
	} {
		result := accessTokenRequest(router, http.MethodPost, "/admin/"+strconv.Itoa(quoted.Id)+"/preview", "", "", tc.payload)
		var response struct {
			Success bool                `json:"success"`
			Data    distributionPreview `json:"data"`
		}
		require.NoError(t, common.Unmarshal(result.Body.Bytes(), &response))
		require.True(t, response.Success, result.Body.String())
		assert.ElementsMatch(t, tc.selected, response.Data.Selected, tc.payload)
	}

	current, err := model.GetOrganizationById(child.Id)
	require.NoError(t, err)
	priceDraft := *current
	priceDraft.WholesaleRatios = `{"*":0.8,"=gpt-4o-gizmo-123":0.75}`
	impact, err := distributionImpact(current, &priceDraft, nil, nil)
	require.NoError(t, err)
	assert.Contains(t, impact.Repriced, name)
	assert.Equal(t, model.DistributorCostRange{Min: &low, Max: &high, BySource: map[string]float64{"account_pool": low, "official": high}}, impact.Costs[name])
	patch := `{"config_version":2,"wholesale_ratios":` + priceDraft.WholesaleRatios
	for _, suffix := range []string{`}`, `,"confirmed_sources":{"gpt-4o-gizmo-123":["official","third_party_relay"]}}`} {
		response := accessTokenRequest(router, http.MethodPut, edit, "", "", patch+suffix)
		assert.Contains(t, response.Body.String(), `"success":false`)
	}
	response := accessTokenRequest(router, http.MethodPut, edit, "", "", patch+`,"confirmed_sources":{"gpt-4o-gizmo-123":["account_pool","official"]}}`)
	require.Contains(t, response.Body.String(), `"success":true`)
	savedChild, err := model.GetOrganizationById(child.Id)
	require.NoError(t, err)
	assert.Equal(t, .75, model.WholesaleRatioFor(name, model.ParseWholesaleRatios(savedChild.WholesaleRatios)))
}
