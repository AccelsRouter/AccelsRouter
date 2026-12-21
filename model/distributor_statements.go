package model

import (
	"cmp"
	"github.com/QuantumNous/new-api/common"
	"slices"
	"time"
)

// Party zero is an unattributed legacy balance. Never infer a historical
// customer from today's links or disclose an ambiguous terminal identity.
func settlementParts(row *ResellerSettlementItem) []CommissionSums {
	var parts []CommissionSums
	if row.PartySnapshot != "" && common.UnmarshalJsonStr(row.PartySnapshot, &parts) == nil && len(parts) > 0 {
		return parts
	}
	return []CommissionSums{{Standard: row.StandardQuota, Charged: row.ChargedQuota, Cost: row.CostQuota, Commission: row.CommissionQuota, Requests: row.Requests}}
}

func adjustmentParts(row *ResellerSettlementAdjustment) []CommissionSums {
	var split map[int]int64
	if row.PartySnapshot != "" && common.UnmarshalJsonStr(row.PartySnapshot, &split) == nil {
		var parts []CommissionSums
		for id, value := range split {
			if value != 0 {
				parts = append(parts, CommissionSums{PartyID: id, Commission: value})
			}
		}
		if len(parts) > 0 {
			return parts
		}
	}
	party := 0
	if row.Type == SettlementAdjustAcquiringFee {
		party = row.CustomerOrgId
	}
	return []CommissionSums{{PartyID: party, Commission: row.Quota}}
}

type statementKey struct {
	month string
	party int
	kind  string
}

// Group before paging so the total and page boundaries reveal no private rows.
func ListSettlementItems(owner int, period string, offset, limit int, now int64) ([]*ResellerSettlementItem, int64, error) {
	if owner <= 0 {
		return nil, 0, ErrDistributor
	}
	q := DB.Where("reseller_org_id = ?", owner)
	if period != "" {
		q = q.Where("period = ?", period)
	}
	var rows []ResellerSettlementItem
	if err := q.Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	groups := map[statementKey]*ResellerSettlementItem{}
	ids := map[int]struct{}{owner: {}}
	out := []*ResellerSettlementItem{}
	for i := range rows {
		r := &rows[i]
		status := settlementItemStatus(r, now)
		for _, part := range settlementParts(r) {
			k := statementKey{r.Period, part.PartyID, ""}
			v := groups[k]
			if v == nil {
				v = &ResellerSettlementItem{ResellerOrgId: owner, Period: r.Period, CustomerOrgId: k.party, Status: status}
				groups[k] = v
				out = append(out, v)
				ids[k.party] = struct{}{}
			}
			if k.party == r.CustomerOrgId {
				v.ReleaseAt = r.ReleaseAt
				v.PayoutId = r.PayoutId
			}
			if v.Status != status {
				v.Status = "mixed"
			}
			switch status {
			case "held":
				v.HeldQuota += part.Commission
			case "paid":
				v.PaidQuota += part.Commission
			default:
				v.PayableQuota += part.Commission
			}
			v.StandardQuota += part.Standard
			v.ChargedQuota += part.Charged
			v.CostQuota += part.Cost
			v.CommissionQuota += part.Commission
			v.Requests += part.Requests
		}
	}
	slices.SortFunc(out, func(a, b *ResellerSettlementItem) int {
		if a.Period != b.Period {
			return cmp.Compare(b.Period, a.Period)
		}
		return cmp.Compare(a.CustomerOrgId, b.CustomerOrgId)
	})
	names := orgNames(ids)
	for i, v := range out {
		v.Id = i + 1
		v.ResellerName = names[owner]
		v.CustomerName = names[v.CustomerOrgId]
	}
	total := len(out)
	offset = min(max(0, offset), total)
	return out[offset : offset+min(max(limit, 0), total-offset)], int64(total), nil
}

func ListSettlementAdjustments(owner, offset, limit int) ([]*ResellerSettlementAdjustment, int64, error) {
	if owner <= 0 {
		return nil, 0, ErrDistributor
	}
	var rows []ResellerSettlementAdjustment
	if err := DB.Where("reseller_org_id = ?", owner).Order("id DESC").Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	groups := map[statementKey]*ResellerSettlementAdjustment{}
	ids := map[int]struct{}{owner: {}}
	out := []*ResellerSettlementAdjustment{}
	for i := range rows {
		r := &rows[i]
		for _, part := range adjustmentParts(r) {
			if part.PartyID != 0 && part.PartyID == r.CustomerOrgId {
				ids[r.CustomerOrgId] = struct{}{}
				out = append(out, r)
				continue
			}
			month := r.Period
			if month == "" {
				month = SettlementPeriodOf(r.CreatedTime)
			}
			k := statementKey{month, part.PartyID, r.Type}
			v := groups[k]
			if v == nil {
				start, _, _ := SettlementPeriodBounds(month)
				v = &ResellerSettlementAdjustment{ResellerOrgId: owner, CustomerOrgId: k.party, Period: month, CreatedTime: start, Type: k.kind, PayoutId: r.PayoutId}
				groups[k] = v
				out = append(out, v)
				ids[k.party] = struct{}{}
			}
			if v.PayoutId != r.PayoutId {
				v.PayoutId = 0
			}
			v.Quota += part.Commission
		}
	}
	names := orgNames(ids)
	slices.SortStableFunc(out, func(a, b *ResellerSettlementAdjustment) int {
		if a.CreatedTime != b.CreatedTime {
			return cmp.Compare(b.CreatedTime, a.CreatedTime)
		}
		return cmp.Compare(a.CustomerOrgId, b.CustomerOrgId)
	})
	for i, v := range out {
		v.Id = i + 1
		v.ResellerName = names[owner]
		v.CustomerName = names[v.CustomerOrgId]
	}
	total := len(out)
	offset = min(max(0, offset), total)
	return out[offset : offset+min(max(limit, 0), total-offset)], int64(total), nil
}

// DistributorMonth keeps prepaid margin separate from accrued commissions.
// Fees belong only to the merchant of record, including any reversals.
type DistributorMonth struct {
	Period     string `json:"period"`
	Sales      int64  `json:"sales"`
	Cost       int64  `json:"cost"`
	Commission int64  `json:"commission"`
	Fees       int64  `json:"fees"`
}

func DistributorMonthSummary(owner int, now int64) (*DistributorMonth, error) {
	period := SettlementPeriodOf(now)
	start, end, err := SettlementPeriodBounds(period)
	if err != nil {
		return nil, err
	}
	return distributorSummary(owner, start, end, period)
}

// DistributorRangeSummary includes both selected calendar dates in settlement time.
func DistributorRangeSummary(owner int, from, to string, now int64) (*DistributorMonth, error) {
	start, err := time.ParseInLocation(time.DateOnly, from, settlementZone)
	if err != nil || owner <= 0 || start.Year() < 1900 {
		return nil, ErrDistributor
	}
	last, err := time.ParseInLocation(time.DateOnly, to, settlementZone)
	if err != nil || last.Before(start) || last.Unix() > now {
		return nil, ErrDistributor
	}
	return distributorSummary(owner, start.Unix(), last.AddDate(0, 0, 1).Unix(), from+" – "+to)
}

func distributorSummary(owner int, start, end int64, period string) (*DistributorMonth, error) {
	var total DistributorMonth
	for _, upstream := range []bool{false, true} {
		col, amounts := "reseller_org_id", "SUM(charged_quota) AS sales, SUM(cost_quota) AS cost, SUM(commission_quota) AS commission"
		if upstream {
			col, amounts = "parent_reseller_id", "SUM(cost_quota) AS sales, SUM(parent_cost_quota) AS cost, SUM(parent_commission_quota) AS commission"
		}
		var row DistributorMonth
		if err := DB.Model(&OrgUsageDaily{}).Select(amounts).Where(col+" = ? AND org_id <> ? AND day_bucket >= ? AND day_bucket < ?", owner, owner, start, end).Scan(&row).Error; err != nil {
			return nil, err
		}
		total.Sales += row.Sales
		total.Cost += row.Cost
		total.Commission += row.Commission
	}
	var fees struct{ Amount int64 }
	if err := DB.Model(&ResellerSettlementAdjustment{}).Select("COALESCE(SUM(quota),0) AS amount").Where("reseller_org_id = ? AND created_time >= ? AND created_time < ? AND type = ?", owner, start, end, SettlementAdjustAcquiringFee).Scan(&fees).Error; err != nil {
		return nil, err
	}
	total.Fees = -fees.Amount
	total.Period = period
	return &total, nil
}
