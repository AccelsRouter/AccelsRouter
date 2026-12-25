package model

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The wholesale ratio is clamped to the sane (0,1] range; anything else means
// "no discount" (1.0).
func TestEffectiveWholesaleRatio(t *testing.T) {
	assert.Equal(t, 1.0, (&Organization{WholesaleRatio: 0}).EffectiveWholesaleRatio(), "unset = no discount")
	assert.Equal(t, 1.0, (&Organization{WholesaleRatio: 1.5}).EffectiveWholesaleRatio(), ">1 is nonsensical = no discount")
	assert.Equal(t, 1.0, (&Organization{WholesaleRatio: -0.2}).EffectiveWholesaleRatio(), "negative = no discount")
	assert.Equal(t, 0.85, (&Organization{WholesaleRatio: 0.85}).EffectiveWholesaleRatio())
	assert.Equal(t, 1.0, (&Organization{WholesaleRatio: 1.0}).EffectiveWholesaleRatio())
}

// A self-service purchase atomically debits the buyer's personal quota and
// credits the reseller wallet, can never overspend the personal balance, and
// records one purchase-ledger row.
func TestPurchaseResellerCredit(t *testing.T) {
	migrateOrgTables(t)
	require.NoError(t, DB.AutoMigrate(&User{}))
	DB.Exec("DELETE FROM users")

	reseller := mustCreateOrg(t, "reseller", OrgTypeReseller, 0)
	buyer := &User{Username: "reseller-admin", Quota: 900, AffCode: "rs-adm"}
	require.NoError(t, DB.Create(buyer).Error)

	require.NoError(t, DB.AutoMigrate(&ResellerAdmin{}))
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: buyer.Id, ResellerOrgId: reseller.Id, Status: OrgStatusActive}).Error)
	const request = "b84bd7a4-614f-4427-b410-235200000001"
	for i := range 2 {
		applied, err := PurchaseDistributorCredit(0, reseller.Id, buyer.Id, 850, request)
		require.NoError(t, err)
		assert.Equal(t, i == 0, applied)
	}
	_, conflict := PurchaseDistributorCredit(0, reseller.Id, buyer.Id, 1, request)
	require.ErrorIs(t, conflict, ErrDistributor)
	var freshUser User
	require.NoError(t, DB.Where("id = ?", buyer.Id).First(&freshUser).Error)
	assert.Equal(t, 50, freshUser.Quota, "personal quota debited by cost")
	fresh, err := GetOrganizationById(reseller.Id)
	require.NoError(t, err)
	assert.Equal(t, 850, fresh.DirectQuota, "wallet credited at par")

	assert.Zero(t, fresh.WalletQuota)
	assert.True(t, fresh.DirectWallet)
	_, err = AdjustOrganizationAccount(reseller.Id, "add", 1, 1, "test", "", DistributorGrant, nil)
	require.ErrorIs(t, err, ErrDistributor)
	var ledgerCount int64
	require.NoError(t, DB.Model(&CreditLedger{}).Where("to_org_id = ? AND type = ?", reseller.Id, LedgerTypePurchase).Count(&ledgerCount).Error)
	assert.Equal(t, int64(1), ledgerCount)

	// Insufficient personal balance fails closed: no debit, no wallet change.
	_, err = PurchaseDistributorCredit(0, reseller.Id, buyer.Id, 1000, "b84bd7a4-614f-4427-b410-235200000002")
	require.Error(t, err)
	require.NoError(t, DB.Where("id = ?", buyer.Id).First(&freshUser).Error)
	assert.Equal(t, 50, freshUser.Quota, "failed purchase must not debit")
	fresh, _ = GetOrganizationById(reseller.Id)
	assert.Equal(t, 850, fresh.DirectQuota, "failed purchase must not credit the wallet")

	// Non-positive amounts are rejected.
	_, err = PurchaseDistributorCredit(0, reseller.Id, buyer.Id, 0, request)
	require.Error(t, err)
}
