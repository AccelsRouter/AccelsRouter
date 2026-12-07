package controller

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestCustomUpstreamScheduleConfigAndSupplierSync(t *testing.T) {
	previousDB, previousMain, previousLog := model.DB, common.MainDatabaseType(), common.LogDatabaseType()
	previousPath, previousMaster := common.SQLitePath, common.IsMasterNode
	common.SQLitePath, common.IsMasterNode = t.TempDir()+"/upstream_schedule.db", false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	common.OptionMap = make(map[string]string)
	db := model.DB
	db.Config.NamingStrategy = schema.NamingStrategy{TablePrefix: "usched_" + common.GetUUID() + "_"}
	require.NoError(t, db.AutoMigrate(
		&model.Option{},
		&model.Channel{},
		&model.Supplier{},
		&model.SupplierChannel{},
		&model.SupplierModel{},
	))
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.SQLitePath, common.IsMasterNode = previousPath, previousMaster
	})

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/ratio_sync/upstream_schedule", GetCustomUpstreamSchedule)
	r.PUT("/api/ratio_sync/upstream_schedule", PutCustomUpstreamSchedule)

	// Default config on fresh DB.
	reqGet := httptest.NewRequest(http.MethodGet, "/api/ratio_sync/upstream_schedule", nil)
	wGet := httptest.NewRecorder()
	r.ServeHTTP(wGet, reqGet)
	require.Equal(t, http.StatusOK, wGet.Code)
	var getResp struct {
		Success bool `json:"success"`
		Data    struct {
			Config CustomUpstreamSyncConfig `json:"config"`
		} `json:"data"`
	}
	require.NoError(t, common.Unmarshal(wGet.Body.Bytes(), &getResp))
	require.True(t, getResp.Success)
	assert.True(t, getResp.Data.Config.Enabled)
	assert.Equal(t, 24, getResp.Data.Config.IntervalHours)

	// Update config to 6h interval.
	body := `{"enabled":true,"interval_hours":6,"sync_channel_models":true,"sync_supplier_catalog":true}`
	reqPut := httptest.NewRequest(http.MethodPut, "/api/ratio_sync/upstream_schedule", bytes.NewBufferString(body))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	r.ServeHTTP(wPut, reqPut)
	require.Equal(t, http.StatusOK, wPut.Code)

	loaded := loadCustomUpstreamSyncConfig()
	assert.Equal(t, 6, loaded.IntervalHours)
	assert.True(t, loaded.SyncChannelModels)
	assert.True(t, loaded.SyncSupplierCatalog)

	// Verify syncAllSupplierChannelModels pulls newly added channel models into SupplierModel.
	ch := model.Channel{Name: "OpenAI Upstream", Type: 1, Status: common.ChannelStatusEnabled, Models: "gpt-5.2,gpt-5.3"}
	require.NoError(t, db.Create(&ch).Error)
	sup := model.Supplier{Code: "SUP-1", LegalName: "Sup 1", ShortName: "Sup1", Status: model.SupplierStatusActive}
	require.NoError(t, db.Create(&sup).Error)
	require.NoError(t, db.Create(&model.SupplierChannel{SupplierId: sup.Id, ChannelId: ch.Id}).Error)

	added, err := syncAllSupplierChannelModels()
	require.NoError(t, err)
	assert.Equal(t, 2, added)

	var count int64
	require.NoError(t, db.Model(&model.SupplierModel{}).Where("supplier_id = ? AND channel_id = ?", sup.Id, ch.Id).Count(&count).Error)
	assert.Equal(t, int64(2), count)

	// Idempotent second run adds 0.
	added2, err := syncAllSupplierChannelModels()
	require.NoError(t, err)
	assert.Equal(t, 0, added2)
}
