package service

import (
	"context"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm/schema"
)

func TestAcquireOrgModelLimitsEnforcesAllDimensions(t *testing.T) {
	previousRedis := common.RedisEnabled
	common.RedisEnabled = false
	t.Cleanup(func() { common.RedisEnabled = previousRedis })

	orgModelLimitsMu.Lock()
	orgModelConcCounts = make(map[string]int)
	orgModelRpmWindows = make(map[string]orgModelWindowEntry)
	orgModelTpmWindows = make(map[string]orgModelWindowEntry)
	orgModelSpendCache = make(map[string]orgModelSpendEntry)
	orgModelLimitsMu.Unlock()

	ctx := context.Background()

	// 1. Concurrency + dual-layer (customer + reseller) enforcement.
	payer := &model.OrgPayerInfo{
		OrgId:         101,
		OrgType:       model.OrgTypeEnterprise,
		ResellerOrgId: 201,
		ModelLimits: map[string]model.OrgModelLimit{
			"gpt-5.2": {MaxConcurrency: 2, RpmLimit: 10, TpmLimit: 1000},
		},
		ResellerModelLimits: map[string]model.OrgModelLimit{
			"gpt-5.2": {MaxConcurrency: 1},
		},
	}

	rel1, err := AcquireOrgModelLimits(ctx, payer, "gpt-5.2")
	require.NoError(t, err)
	// Second request hits reseller's MaxConcurrency=1 even though customer allows 2.
	_, err = AcquireOrgModelLimits(ctx, payer, "gpt-5.2")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "concurrency limit")
	rel1()

	// After release, customer slot is also released and next call succeeds.
	rel2, err := AcquireOrgModelLimits(ctx, payer, "gpt-5.2")
	require.NoError(t, err)
	rel2()

	// 2. RPM limit enforcement.
	rpmPayer := &model.OrgPayerInfo{
		OrgId:   102,
		OrgType: model.OrgTypeEnterprise,
		ModelLimits: map[string]model.OrgModelLimit{
			"claude-opus-4-6": {RpmLimit: 2},
		},
	}
	r1, err := AcquireOrgModelLimits(ctx, rpmPayer, "claude-opus-4-6")
	require.NoError(t, err)
	r1()
	r2, err := AcquireOrgModelLimits(ctx, rpmPayer, "claude-opus-4-6")
	require.NoError(t, err)
	r2()
	_, err = AcquireOrgModelLimits(ctx, rpmPayer, "claude-opus-4-6")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "RPM rate limit")

	// 3. TPM limit enforcement via RecordOrgModelUsageForLimits.
	tpmPayer := &model.OrgPayerInfo{
		OrgId:   103,
		OrgType: model.OrgTypeEnterprise,
		ModelLimits: map[string]model.OrgModelLimit{
			"deepseek-v3": {TpmLimit: 500},
		},
	}
	t1, err := AcquireOrgModelLimits(ctx, tpmPayer, "deepseek-v3")
	require.NoError(t, err)
	t1()
	RecordOrgModelUsageForLimits(103, 0, "deepseek-v3", 500, 100, 0)
	_, err = AcquireOrgModelLimits(ctx, tpmPayer, "deepseek-v3")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "TPM rate limit")

	// 4. Case-insensitive model matching & concurrency rejection does not consume RPM.
	casePayer := &model.OrgPayerInfo{
		OrgId:   104,
		OrgType: model.OrgTypeEnterprise,
		ModelLimits: map[string]model.OrgModelLimit{
			"gpt-5.2": {MaxConcurrency: 1, RpmLimit: 1},
		},
	}
	c1, err := AcquireOrgModelLimits(ctx, casePayer, "GPT-5.2")
	require.NoError(t, err)
	// Concurrent request is rejected by concurrency limit, not RPM.
	_, err = AcquireOrgModelLimits(ctx, casePayer, "gpt-5.2")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "concurrency limit")
	c1()

	// Next request after release would be blocked by RPM=1 (c1 consumed 1, rejected call consumed 0).
	_, err = AcquireOrgModelLimits(ctx, casePayer, "GPT-5.2")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "RPM rate limit")
}

func TestOrgModelSpendLimitQueriesDailyAndMonthly(t *testing.T) {
	previousDB, previousMain, previousLog := model.DB, common.MainDatabaseType(), common.LogDatabaseType()
	previousPath, previousMaster := common.SQLitePath, common.IsMasterNode
	previousRedis := common.RedisEnabled
	common.SQLitePath, common.IsMasterNode, common.RedisEnabled = t.TempDir()+"/spend_limit.db", false, false
	t.Setenv("SQL_DSN", "")
	require.NoError(t, model.InitDB())
	db := model.DB
	db.Config.NamingStrategy = schema.NamingStrategy{TablePrefix: "oml_" + common.GetUUID() + "_"}
	require.NoError(t, db.AutoMigrate(&model.OrgUsageDaily{}))
	t.Cleanup(func() {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.SQLitePath, common.IsMasterNode, common.RedisEnabled = previousPath, previousMaster, previousRedis
	})

	orgModelLimitsMu.Lock()
	orgModelSpendCache = make(map[string]orgModelSpendEntry)
	orgModelLimitsMu.Unlock()

	now := common.GetTimestamp()
	require.NoError(t, model.RecordOrgUsageDaily(now, 301, 0, 401, 1, "gpt-5.2", 1000, 900, 750, 0, 10, 20))

	// Customer 301 has daily spend 900 -> limit 900 blocks, 901 allows.
	custPayer := &model.OrgPayerInfo{
		OrgId:         301,
		OrgType:       model.OrgTypeEnterprise,
		ResellerOrgId: 401,
		ModelLimits: map[string]model.OrgModelLimit{
			"gpt-5.2": {DailyQuotaLimit: 900},
		},
	}
	_, err := AcquireOrgModelLimits(context.Background(), custPayer, "gpt-5.2")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "daily spend limit")

	// Reseller 401 has wholesale cost 750 -> limit 750 blocks.
	custPayer.ModelLimits = nil
	custPayer.ResellerModelLimits = map[string]model.OrgModelLimit{
		"gpt-5.2": {MonthlyQuotaLimit: 750},
	}
	_, err = AcquireOrgModelLimits(context.Background(), custPayer, "gpt-5.2")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "monthly spend limit")
}
