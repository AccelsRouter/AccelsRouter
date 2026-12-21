package model

import (
	"fmt"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// OrgModelLimit defines per-model spend, concurrency, and rate limits for an
// organization (both reseller limits set by platform admin, and customer limits
// set by the reseller). Zero means unlimited.
type OrgModelLimit struct {
	DailyQuotaLimit   int64 `json:"daily_quota_limit,omitempty"`
	MonthlyQuotaLimit int64 `json:"monthly_quota_limit,omitempty"`
	MaxConcurrency    int   `json:"max_concurrency,omitempty"`
	RpmLimit          int   `json:"rpm_limit,omitempty"`
	TpmLimit          int64 `json:"tpm_limit,omitempty"`
}

// IsEmpty reports whether every limit field is zero (unrestricted).
func (l OrgModelLimit) IsEmpty() bool {
	return l.DailyQuotaLimit <= 0 &&
		l.MonthlyQuotaLimit <= 0 &&
		l.MaxConcurrency <= 0 &&
		l.RpmLimit <= 0 &&
		l.TpmLimit <= 0
}

// ParseOrgModelLimits parses the JSON map stored on Organization.ModelLimits.
func ParseOrgModelLimits(raw string) map[string]OrgModelLimit {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	var out map[string]OrgModelLimit
	if err := common.Unmarshal([]byte(trimmed), &out); err != nil || len(out) == 0 {
		return nil
	}
	return out
}

// MarshalOrgModelLimits validates and serializes a per-model limits map,
// dropping empty (all-zero) entries.
func MarshalOrgModelLimits(limits map[string]OrgModelLimit) (string, error) {
	if len(limits) == 0 {
		return "", nil
	}
	cleaned := make(map[string]OrgModelLimit, len(limits))
	for modelName, lim := range limits {
		name := strings.TrimSpace(modelName)
		if name == "" {
			continue
		}
		if lim.DailyQuotaLimit < 0 || lim.MonthlyQuotaLimit < 0 || lim.MaxConcurrency < 0 || lim.RpmLimit < 0 || lim.TpmLimit < 0 {
			return "", fmt.Errorf("model limit values must be non-negative for %s", name)
		}
		if lim.IsEmpty() {
			continue
		}
		cleaned[name] = lim
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	raw, err := common.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// OnOrgUsageRecorded is an optional hook wired by service/custom_org_model_limits.go
// to keep in-memory/Redis TPM and spend limit caches up to date on settlement.
var OnOrgUsageRecorded func(orgID, resellerOrgID int, modelName string, tokens, chargedQuota, costQuota int64)

// QueryOrgModelSpend returns the today's and current-month's spend (in quota)
// for a single model on orgID from org_usage_daily. For a reseller org, both
// direct reseller spend (charged_quota) and its customers' wholesale cost
// (cost_quota) are included.
func QueryOrgModelSpend(orgID int, isReseller bool, modelName string, now time.Time) (dailyQuota, monthlyQuota int64, err error) {
	if DB == nil || orgID <= 0 || modelName == "" {
		return 0, 0, nil
	}
	loc := time.FixedZone("UTC+8", 8*60*60)
	local := now.In(loc)
	dayStart := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc).Unix()
	monthStart := time.Date(local.Year(), local.Month(), 1, 0, 0, 0, 0, loc).Unix()

	type spendRow struct {
		Daily   int64
		Monthly int64
	}
	var row spendRow
	var amountExpr string
	q := DB.Model(&OrgUsageDaily{}).Where("LOWER(model_name) = LOWER(?) AND day_bucket >= ?", modelName, monthStart)
	if isReseller {
		q = q.Where("org_id = ? OR reseller_org_id = ? OR parent_reseller_id = ?", orgID, orgID, orgID)
		amountExpr = "CASE WHEN parent_reseller_id = ? THEN parent_cost_quota WHEN reseller_org_id = ? THEN cost_quota ELSE charged_quota END"
		err = q.Select(
			fmt.Sprintf("COALESCE(SUM(CASE WHEN day_bucket >= ? THEN (%s) ELSE 0 END), 0) AS daily, COALESCE(SUM(%s), 0) AS monthly", amountExpr, amountExpr),
			dayStart, orgID, orgID, orgID, orgID,
		).Scan(&row).Error
	} else {
		q = q.Where("org_id = ?", orgID)
		err = q.Select(
			"COALESCE(SUM(CASE WHEN day_bucket >= ? THEN charged_quota ELSE 0 END), 0) AS daily, COALESCE(SUM(charged_quota), 0) AS monthly",
			dayStart,
		).Scan(&row).Error
	}
	return row.Daily, row.Monthly, err
}
