package service

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

func init() {
	model.OnOrgUsageRecorded = RecordOrgModelUsageForLimits
}

const (
	orgModelSpendCacheTTL     = 10 * time.Second
	orgModelConcRedisTTL      = 5 * time.Minute
	orgModelRateWindowSeconds = 60
)

type orgModelSpendEntry struct {
	daily     int64
	monthly   int64
	expiresAt time.Time
}

type orgModelWindowEntry struct {
	bucket int64
	count  int64
}

var (
	orgModelLimitsMu   sync.Mutex
	orgModelConcCounts = make(map[string]int)
	orgModelRpmWindows = make(map[string]orgModelWindowEntry)
	orgModelTpmWindows = make(map[string]orgModelWindowEntry)
	orgModelSpendCache = make(map[string]orgModelSpendEntry)
)

func orgModelKey(orgID int, modelName string) string {
	return strconv.Itoa(orgID) + ":" + modelName
}

func resolveOrgModelLimit(limits map[string]model.OrgModelLimit, modelName string) (model.OrgModelLimit, bool) {
	if len(limits) == 0 || modelName == "" {
		return model.OrgModelLimit{}, false
	}
	lim, ok := limits[modelName]
	if !ok || lim.IsEmpty() {
		return model.OrgModelLimit{}, false
	}
	return lim, true
}

// AcquireOrgModelLimits checks and acquires per-model spend, RPM, TPM, and
// concurrency limits for the caller's organization and (when applicable) its
// owning reseller. Callers MUST invoke the returned release function when the
// request finishes.
func AcquireOrgModelLimits(ctx context.Context, payer *model.OrgPayerInfo, modelName string) (func(), error) {
	if payer == nil || modelName == "" {
		return func() {}, nil
	}

	type layer struct {
		orgID      int
		isReseller bool
		limit      model.OrgModelLimit
	}
	var layers []layer
	if lim, ok := resolveOrgModelLimit(payer.ModelLimits, modelName); ok {
		layers = append(layers, layer{
			orgID:      payer.OrgId,
			isReseller: payer.OrgType == model.OrgTypeReseller,
			limit:      lim,
		})
	}
	if payer.ResellerOrgId > 0 && payer.ResellerOrgId != payer.OrgId {
		if lim, ok := resolveOrgModelLimit(payer.ResellerModelLimits, modelName); ok {
			layers = append(layers, layer{
				orgID:      payer.ResellerOrgId,
				isReseller: true,
				limit:      lim,
			})
		}
	}
	if len(layers) == 0 {
		return func() {}, nil
	}

	var releases []func()
	releaseAll := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}

	now := time.Now()
	for _, l := range layers {
		if err := checkOrgModelSpendLimit(l.orgID, l.isReseller, modelName, l.limit, now); err != nil {
			releaseAll()
			return func() {}, err
		}
		if err := checkOrgModelTpmLimit(ctx, l.orgID, modelName, l.limit, now); err != nil {
			releaseAll()
			return func() {}, err
		}
		if err := acquireOrgModelRpmLimit(ctx, l.orgID, modelName, l.limit, now); err != nil {
			releaseAll()
			return func() {}, err
		}
		rel, err := acquireOrgModelConcurrency(ctx, l.orgID, modelName, l.limit)
		if err != nil {
			releaseAll()
			return func() {}, err
		}
		releases = append(releases, rel)
	}

	return releaseAll, nil
}

func checkOrgModelSpendLimit(orgID int, isReseller bool, modelName string, lim model.OrgModelLimit, now time.Time) error {
	if lim.DailyQuotaLimit <= 0 && lim.MonthlyQuotaLimit <= 0 {
		return nil
	}
	key := orgModelKey(orgID, modelName)

	orgModelLimitsMu.Lock()
	cached, ok := orgModelSpendCache[key]
	orgModelLimitsMu.Unlock()

	if !ok || now.After(cached.expiresAt) {
		daily, monthly, err := model.QueryOrgModelSpend(orgID, isReseller, modelName, now)
		if err != nil {
			return nil // fail-open on transient DB error
		}
		cached = orgModelSpendEntry{
			daily:     daily,
			monthly:   monthly,
			expiresAt: now.Add(orgModelSpendCacheTTL),
		}
		orgModelLimitsMu.Lock()
		orgModelSpendCache[key] = cached
		orgModelLimitsMu.Unlock()
	}

	if lim.DailyQuotaLimit > 0 && cached.daily >= lim.DailyQuotaLimit {
		return fmt.Errorf("daily spend limit reached for model %s", modelName)
	}
	if lim.MonthlyQuotaLimit > 0 && cached.monthly >= lim.MonthlyQuotaLimit {
		return fmt.Errorf("monthly spend limit reached for model %s", modelName)
	}
	return nil
}

func checkOrgModelTpmLimit(ctx context.Context, orgID int, modelName string, lim model.OrgModelLimit, now time.Time) error {
	if lim.TpmLimit <= 0 {
		return nil
	}
	bucket := now.Unix() / orgModelRateWindowSeconds
	key := orgModelKey(orgID, modelName)

	if common.RedisEnabled && common.RDB != nil {
		rKey := fmt.Sprintf("org_model_tpm:%s:%d", key, bucket)
		val, err := common.RDB.Get(ctx, rKey).Int64()
		if err == nil && val >= lim.TpmLimit {
			return fmt.Errorf("TPM rate limit reached for model %s", modelName)
		}
		return nil
	}

	orgModelLimitsMu.Lock()
	entry := orgModelTpmWindows[key]
	orgModelLimitsMu.Unlock()
	if entry.bucket == bucket && entry.count >= lim.TpmLimit {
		return fmt.Errorf("TPM rate limit reached for model %s", modelName)
	}
	return nil
}

func acquireOrgModelRpmLimit(ctx context.Context, orgID int, modelName string, lim model.OrgModelLimit, now time.Time) error {
	if lim.RpmLimit <= 0 {
		return nil
	}
	bucket := now.Unix() / orgModelRateWindowSeconds
	key := orgModelKey(orgID, modelName)

	if common.RedisEnabled && common.RDB != nil {
		rKey := fmt.Sprintf("org_model_rpm:%s:%d", key, bucket)
		n, err := common.RDB.Incr(ctx, rKey).Result()
		if err == nil {
			if n == 1 {
				_ = common.RDB.Expire(ctx, rKey, 2*time.Minute).Err()
			}
			if int(n) > lim.RpmLimit {
				return fmt.Errorf("RPM rate limit reached for model %s", modelName)
			}
		}
		return nil
	}

	orgModelLimitsMu.Lock()
	defer orgModelLimitsMu.Unlock()
	entry := orgModelRpmWindows[key]
	if entry.bucket != bucket {
		entry = orgModelWindowEntry{bucket: bucket, count: 0}
	}
	if int(entry.count) >= lim.RpmLimit {
		return fmt.Errorf("RPM rate limit reached for model %s", modelName)
	}
	entry.count++
	orgModelRpmWindows[key] = entry
	return nil
}

func acquireOrgModelConcurrency(ctx context.Context, orgID int, modelName string, lim model.OrgModelLimit) (func(), error) {
	if lim.MaxConcurrency <= 0 {
		return func() {}, nil
	}
	key := orgModelKey(orgID, modelName)

	if common.RedisEnabled && common.RDB != nil {
		rKey := "org_model_conc:" + key
		n, err := common.RDB.Incr(ctx, rKey).Result()
		if err == nil {
			if n == 1 {
				_ = common.RDB.Expire(ctx, rKey, orgModelConcRedisTTL).Err()
			}
			if int(n) > lim.MaxConcurrency {
				_ = common.RDB.Decr(ctx, rKey).Err()
				return func() {}, fmt.Errorf("concurrency limit reached for model %s", modelName)
			}
			var once sync.Once
			return func() {
				once.Do(func() {
					_, _ = common.RDB.Decr(context.Background(), rKey).Result()
				})
			}, nil
		}
	}

	orgModelLimitsMu.Lock()
	cur := orgModelConcCounts[key]
	if cur >= lim.MaxConcurrency {
		orgModelLimitsMu.Unlock()
		return func() {}, fmt.Errorf("concurrency limit reached for model %s", modelName)
	}
	orgModelConcCounts[key] = cur + 1
	orgModelLimitsMu.Unlock()

	var once sync.Once
	return func() {
		once.Do(func() {
			orgModelLimitsMu.Lock()
			if v := orgModelConcCounts[key]; v <= 1 {
				delete(orgModelConcCounts, key)
			} else {
				orgModelConcCounts[key] = v - 1
			}
			orgModelLimitsMu.Unlock()
		})
	}, nil
}

// RecordOrgModelUsageForLimits updates the per-minute TPM counter and cached
// spend after a request settles.
func RecordOrgModelUsageForLimits(orgID, resellerOrgID int, modelName string, tokens, chargedQuota, costQuota int64) {
	if modelName == "" {
		return
	}
	now := time.Now()
	bucket := now.Unix() / orgModelRateWindowSeconds

	recordLayer := func(id int, quotaDelta int64) {
		if id <= 0 {
			return
		}
		key := orgModelKey(id, modelName)
		if tokens > 0 {
			if common.RedisEnabled && common.RDB != nil {
				rKey := fmt.Sprintf("org_model_tpm:%s:%d", key, bucket)
				if n, err := common.RDB.IncrBy(context.Background(), rKey, tokens).Result(); err == nil && n == tokens {
					_ = common.RDB.Expire(context.Background(), rKey, 2*time.Minute).Err()
				}
			} else {
				orgModelLimitsMu.Lock()
				entry := orgModelTpmWindows[key]
				if entry.bucket != bucket {
					entry = orgModelWindowEntry{bucket: bucket, count: 0}
				}
				entry.count += tokens
				orgModelTpmWindows[key] = entry
				orgModelLimitsMu.Unlock()
			}
		}
		if quotaDelta != 0 {
			orgModelLimitsMu.Lock()
			if cached, ok := orgModelSpendCache[key]; ok {
				cached.daily += quotaDelta
				cached.monthly += quotaDelta
				orgModelSpendCache[key] = cached
			}
			orgModelLimitsMu.Unlock()
		}
	}

	recordLayer(orgID, chargedQuota)
	if resellerOrgID > 0 && resellerOrgID != orgID {
		recordLayer(resellerOrgID, costQuota)
	}
}
