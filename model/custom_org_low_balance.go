package model

import (
	"errors"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
)

// CustomOrgLowBalanceThresholdsOption stores per-organization low-balance alert
// thresholds (in quota units) as a JSON object {"<orgId>": quota}.
// Value > 0: custom threshold; -1: disabled for this org; 0 / absent: inherit
// the global QuotaRemindThreshold when QuotaRemindEnabled is true.
const CustomOrgLowBalanceThresholdsOption = "OrgLowBalanceThresholds"

var orgLowBalanceMu sync.RWMutex

func loadOrgLowBalanceThresholds() map[string]int {
	common.OptionMapRWMutex.RLock()
	raw := strings.TrimSpace(common.OptionMap[CustomOrgLowBalanceThresholdsOption])
	common.OptionMapRWMutex.RUnlock()
	out := map[string]int{}
	if raw == "" {
		return out
	}
	_ = common.UnmarshalJsonStr(raw, &out)
	return out
}

// GetOrgLowBalanceThreshold returns the stored threshold setting for an org:
// > 0 custom quota, 0 inherit global, -1 explicitly disabled.
func GetOrgLowBalanceThreshold(orgId int) int {
	if orgId <= 0 {
		return 0
	}
	orgLowBalanceMu.RLock()
	defer orgLowBalanceMu.RUnlock()
	return loadOrgLowBalanceThresholds()[strconv.Itoa(orgId)]
}

// EffectiveOrgLowBalanceThreshold returns the active quota threshold for an
// org, or 0 when low-balance alerts are disabled for it.
func EffectiveOrgLowBalanceThreshold(orgId int) int {
	custom := GetOrgLowBalanceThreshold(orgId)
	if custom < 0 {
		return 0
	}
	if custom > 0 {
		return custom
	}
	if common.QuotaRemindEnabled && common.QuotaRemindThreshold > 0 {
		return common.QuotaRemindThreshold
	}
	return 0
}

// SetOrgLowBalanceThreshold updates the per-org low-balance threshold.
// threshold > 0 sets a custom quota, 0 inherits the global default, -1 disables.
func SetOrgLowBalanceThreshold(orgId, threshold int) error {
	if orgId <= 0 {
		return errors.New("invalid organization id")
	}
	if threshold < -1 || threshold > common.MaxQuota {
		return errors.New("invalid low-balance threshold")
	}
	orgLowBalanceMu.Lock()
	defer orgLowBalanceMu.Unlock()
	m := loadOrgLowBalanceThresholds()
	key := strconv.Itoa(orgId)
	if threshold == 0 {
		delete(m, key)
	} else {
		m[key] = threshold
	}
	encoded, err := common.Marshal(m)
	if err != nil {
		return err
	}
	return UpdateOption(CustomOrgLowBalanceThresholdsOption, string(encoded))
}

// GetCustomerResellerOrgId returns the reseller org ID for a customer org, or 0.
func GetCustomerResellerOrgId(customerOrgId int) (int, error) {
	return resellerOrgIdOfCustomer(customerOrgId)
}
