package controller

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const (
	customUpstreamSyncConfigOptionKey = "CustomUpstreamSyncConfig"
	customUpstreamSyncStatusOptionKey = "CustomUpstreamSyncStatus"
)

// CustomUpstreamSyncConfig controls the periodic acquisition of upstream
// vendor pages/APIs, channel pricing, channel model lists, and supplier
// archive model syncing.
type CustomUpstreamSyncConfig struct {
	Enabled             bool `json:"enabled"`
	IntervalHours       int  `json:"interval_hours"`
	SyncChannelModels   bool `json:"sync_channel_models"`
	SyncSupplierCatalog bool `json:"sync_supplier_catalog"`
}

// CustomUpstreamSyncStatus records the latest periodic sync execution.
type CustomUpstreamSyncStatus struct {
	Running              bool   `json:"running"`
	LastRunAt            int64  `json:"last_run_at"`
	NextRunAt            int64  `json:"next_run_at"`
	LastError            string `json:"last_error"`
	VendorSourcesOK      int    `json:"vendor_sources_ok"`
	VendorSourcesTotal   int    `json:"vendor_sources_total"`
	ChannelPricesChanged int    `json:"channel_prices_changed"`
	ChannelModelsAdded   int    `json:"channel_models_added"`
	SupplierModelsAdded  int    `json:"supplier_models_added"`
}

var (
	customUpstreamSyncMu     sync.Mutex
	customUpstreamWakeupCh   = make(chan struct{}, 1)
	customUpstreamStatusMu   sync.Mutex
	customUpstreamLiveStatus CustomUpstreamSyncStatus
)

func defaultCustomUpstreamSyncConfig() CustomUpstreamSyncConfig {
	return CustomUpstreamSyncConfig{
		Enabled:             true,
		IntervalHours:       24,
		SyncChannelModels:   true,
		SyncSupplierCatalog: true,
	}
}

func normalizeCustomUpstreamSyncConfig(cfg CustomUpstreamSyncConfig) CustomUpstreamSyncConfig {
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = 24
	}
	if cfg.IntervalHours > 168 {
		cfg.IntervalHours = 168
	}
	return cfg
}

func loadCustomUpstreamSyncConfig() CustomUpstreamSyncConfig {
	cfg := defaultCustomUpstreamSyncConfig()
	if model.DB == nil {
		return cfg
	}
	var opt model.Option
	if err := model.DB.Where(model.Option{Key: customUpstreamSyncConfigOptionKey}).First(&opt).Error; err != nil {
		return cfg
	}
	if opt.Value == "" {
		return cfg
	}
	if err := common.UnmarshalJsonStr(opt.Value, &cfg); err != nil {
		return defaultCustomUpstreamSyncConfig()
	}
	return normalizeCustomUpstreamSyncConfig(cfg)
}

func saveCustomUpstreamSyncConfig(cfg CustomUpstreamSyncConfig) error {
	normalized := normalizeCustomUpstreamSyncConfig(cfg)
	raw, err := common.Marshal(normalized)
	if err != nil {
		return err
	}
	return model.UpdateOption(customUpstreamSyncConfigOptionKey, string(raw))
}

func loadCustomUpstreamSyncStatus() CustomUpstreamSyncStatus {
	customUpstreamStatusMu.Lock()
	st := customUpstreamLiveStatus
	customUpstreamStatusMu.Unlock()

	if st.LastRunAt == 0 && model.DB != nil {
		var opt model.Option
		if err := model.DB.Where(model.Option{Key: customUpstreamSyncStatusOptionKey}).First(&opt).Error; err == nil && opt.Value != "" {
			var persisted CustomUpstreamSyncStatus
			if common.UnmarshalJsonStr(opt.Value, &persisted) == nil {
				persisted.Running = st.Running
				if st.NextRunAt > 0 {
					persisted.NextRunAt = st.NextRunAt
				}
				return persisted
			}
		}
	}
	return st
}

func saveCustomUpstreamSyncStatus(st CustomUpstreamSyncStatus) {
	customUpstreamStatusMu.Lock()
	customUpstreamLiveStatus = st
	customUpstreamStatusMu.Unlock()

	if model.DB == nil {
		return
	}
	persisted := st
	persisted.Running = false
	if raw, err := common.Marshal(persisted); err == nil {
		_ = model.UpdateOption(customUpstreamSyncStatusOptionKey, string(raw))
	}
}

func notifyCustomUpstreamSyncLoop() {
	select {
	case customUpstreamWakeupCh <- struct{}{}:
	default:
	}
}

func syncAllSupplierChannelModels() (int, error) {
	if model.DB == nil {
		return 0, nil
	}
	var bindings []model.SupplierChannel
	if err := model.DB.Order("id asc").Find(&bindings).Error; err != nil {
		return 0, err
	}
	totalAdded := 0
	for _, b := range bindings {
		result, err := model.PullSupplierChannelModels(b.SupplierId, b.ChannelId, 0)
		if err != nil {
			common.SysLog(common.LogText("supplier channel model sync (%d/%d) failed: %s", b.SupplierId, b.ChannelId, err.Error()))
			continue
		}
		totalAdded += result.Added
		if result.Removed > 0 {
			common.SysLog(common.LogText("supplier channel model sync (%d/%d): %d added, %d linked, %d removed", b.SupplierId, b.ChannelId, result.Added, result.Linked, result.Removed))
		}
	}
	return totalAdded, nil
}

func runCustomUpstreamSyncCycle(ctx context.Context, cfg CustomUpstreamSyncConfig) CustomUpstreamSyncStatus {
	customUpstreamSyncMu.Lock()
	defer customUpstreamSyncMu.Unlock()

	st := loadCustomUpstreamSyncStatus()
	st.Running = true
	st.LastError = ""
	saveCustomUpstreamSyncStatus(st)

	var errs []string

	if err := RefreshCustomVendorPrices(ctx, false); err != nil {
		errs = append(errs, "vendor catalog: "+err.Error())
	}

	if cfg.SyncChannelModels {
		summary := runChannelUpstreamModelUpdateTaskOnce(ctx, true, true, nil)
		st.ChannelModelsAdded = summary.DetectedAddModels
	} else {
		st.ChannelModelsAdded = 0
	}

	if cfg.SyncSupplierCatalog {
		if added, err := syncAllSupplierChannelModels(); err != nil {
			errs = append(errs, "supplier catalog: "+err.Error())
		} else {
			st.SupplierModelsAdded = added
		}
	} else {
		st.SupplierModelsAdded = 0
	}

	if changed, err := recordCustomChannelPrices(ctx); err != nil {
		errs = append(errs, "channel prices: "+err.Error())
	} else {
		st.ChannelPricesChanged = changed
	}

	// Count vendor source health for status summary.
	if model.DB != nil {
		var sources []model.CustomVendorPriceSource
		if err := model.DB.Find(&sources).Error; err == nil {
			st.VendorSourcesTotal = len(sources)
			okCount := 0
			for _, s := range sources {
				if s.Status == "ok" {
					okCount++
				}
			}
			st.VendorSourcesOK = okCount
		}
	}

	now := time.Now().Unix()
	st.LastRunAt = now
	if cfg.Enabled {
		st.NextRunAt = now + int64(normalizeCustomUpstreamSyncConfig(cfg).IntervalHours)*3600
	} else {
		st.NextRunAt = 0
	}
	st.Running = false
	if len(errs) > 0 {
		st.LastError = errs[0]
	}
	saveCustomUpstreamSyncStatus(st)
	return st
}

func runCustomUpstreamSyncLoop() {
	initCfg := loadCustomUpstreamSyncConfig()
	if initCfg.Enabled {
		customUpstreamStatusMu.Lock()
		customUpstreamLiveStatus.NextRunAt = time.Now().Add(time.Minute).Unix()
		customUpstreamStatusMu.Unlock()
	}
	bootTimer := time.NewTimer(time.Minute)
	select {
	case <-bootTimer.C:
		if cfg := loadCustomUpstreamSyncConfig(); cfg.Enabled {
			func() {
				defer customRecoverJob("upstream periodic sync")
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
				defer cancel()
				runCustomUpstreamSyncCycle(ctx, cfg)
			}()
		}
	case <-customUpstreamWakeupCh:
		bootTimer.Stop()
	}

	for {
		cfg := loadCustomUpstreamSyncConfig()
		interval := time.Duration(normalizeCustomUpstreamSyncConfig(cfg).IntervalHours) * time.Hour
		nextAt := int64(0)
		if cfg.Enabled {
			nextAt = time.Now().Add(interval).Unix()
		}
		customUpstreamStatusMu.Lock()
		customUpstreamLiveStatus.NextRunAt = nextAt
		customUpstreamStatusMu.Unlock()

		timer := time.NewTimer(interval)
		select {
		case <-timer.C:
			latestCfg := loadCustomUpstreamSyncConfig()
			if latestCfg.Enabled {
				func() {
					defer customRecoverJob("upstream periodic sync")
					ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
					defer cancel()
					runCustomUpstreamSyncCycle(ctx, latestCfg)
				}()
			}
		case <-customUpstreamWakeupCh:
			timer.Stop()
		}
	}
}

// GetCustomUpstreamSchedule — GET /api/ratio_sync/upstream_schedule
func GetCustomUpstreamSchedule(c *gin.Context) {
	common.ApiSuccess(c, gin.H{
		"config": loadCustomUpstreamSyncConfig(),
		"status": loadCustomUpstreamSyncStatus(),
	})
}

// PutCustomUpstreamSchedule — PUT /api/ratio_sync/upstream_schedule
func PutCustomUpstreamSchedule(c *gin.Context) {
	var req CustomUpstreamSyncConfig
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
		return
	}
	normalized := normalizeCustomUpstreamSyncConfig(req)
	if err := saveCustomUpstreamSyncConfig(normalized); err != nil {
		common.ApiError(c, err)
		return
	}
	notifyCustomUpstreamSyncLoop()
	common.ApiSuccess(c, gin.H{
		"config": normalized,
		"status": loadCustomUpstreamSyncStatus(),
	})
}

// RunCustomUpstreamScheduleNow — POST /api/ratio_sync/upstream_schedule/run
// Triggers an asynchronous full sync cycle and returns immediately so reverse
// proxies never time out while vendor pages and channels are fetched.
func RunCustomUpstreamScheduleNow(c *gin.Context) {
	cfg := loadCustomUpstreamSyncConfig()
	customUpstreamStatusMu.Lock()
	alreadyRunning := customUpstreamLiveStatus.Running
	if !alreadyRunning {
		customUpstreamLiveStatus.Running = true
		customUpstreamLiveStatus.LastError = ""
	}
	st := customUpstreamLiveStatus
	customUpstreamStatusMu.Unlock()

	if !alreadyRunning {
		go func() {
			defer customRecoverJob("manual upstream sync")
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
			defer cancel()
			runCustomUpstreamSyncCycle(ctx, cfg)
		}()
	}
	common.ApiSuccess(c, gin.H{
		"config": cfg,
		"status": st,
	})
}
