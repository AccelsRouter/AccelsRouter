package model

import (
	"cmp"
	"slices"
	"sort"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	"github.com/QuantumNous/new-api/setting/billing_setting"

	"github.com/shopspring/decimal"
	"gorm.io/gorm/clause"
)

// What finance reads next to the consumption reconciliation: the money that
// came in, the revenue the consumption earned, what resellers are owed, and
// the balances customers hold with the platform.

// Balance categories of FinanceBalanceSnapshot.
const (
	FinanceBalancePersonal        = "personal"
	FinanceBalanceEnterprise      = "enterprise"
	financeHistoricalReseller     = "reseller"
	FinanceBalanceReseller        = "reseller_original"
	FinanceBalanceDirectReseller  = "reseller_direct"
	FinanceBalanceGrantedReseller = "reseller_grant"
	FinanceBalancePrepaidCustomer = "prepaid_customer"
	FinanceBalanceDirectCustomer  = "direct_customer"
)

var financeBalanceCategories = []string{
	FinanceBalancePersonal, FinanceBalanceEnterprise, FinanceBalanceReseller, FinanceBalanceDirectReseller, FinanceBalanceGrantedReseller,
	FinanceBalancePrepaidCustomer, FinanceBalanceDirectCustomer,
}

// FinanceBalanceSnapshot is the total balance of one kind of account at the
// start of a day (UTC+8). Balances are not kept historically anywhere else,
// so an opening or closing balance exists only from the first snapshot on.
type FinanceBalanceSnapshot struct {
	Id          int    `json:"id" gorm:"primarykey"`
	DayBucket   int64  `json:"day_bucket" gorm:"uniqueIndex:idx_fbs_key,priority:1;not null"`
	Category    string `json:"category" gorm:"type:varchar(32);uniqueIndex:idx_fbs_key,priority:2;not null"`
	Quota       int64  `json:"quota"`
	CreatedTime int64  `json:"created_time"`
}

// currentFinanceBalances totals what each kind of account holds right now.
func currentFinanceBalances() (map[string]int64, error) {
	balances := make(map[string]int64, len(financeBalanceCategories))
	var personal struct{ Total int64 }
	if err := DB.Model(&User{}).Select("COALESCE(SUM(quota), 0) AS total").Scan(&personal).Error; err != nil {
		return nil, err
	}
	balances[FinanceBalancePersonal] = personal.Total
	customers, err := CustomerOrgIdSet()
	if err != nil {
		return nil, err
	}
	var orgs []Organization
	if err := DB.Select("id", "type", "wallet_quota", "direct_quota", "platform_quota", "parent_reseller_id", "funding_mode").Find(&orgs).Error; err != nil {
		return nil, err
	}
	for _, org := range orgs {
		category := FinanceBalanceEnterprise
		switch {
		case org.Type == OrgTypeReseller:
			balances[FinanceBalanceDirectReseller] += int64(org.DirectQuota)
			balances[FinanceBalanceGrantedReseller] += int64(org.GrantBalance())
			if org.ParentResellerId == 0 {
				balances[FinanceBalanceReseller] += int64(org.WalletQuota)
			}
			continue
		case org.FundingMode == OrgFundingDirect:
			category = FinanceBalanceDirectCustomer
		case customers[org.Id]:
			category = FinanceBalancePrepaidCustomer
		}
		balances[category] += int64(org.WalletQuota)
	}
	return balances, nil
}

// RecordFinanceBalanceSnapshot writes the day's balances once; later calls on
// the same day change nothing.
func RecordFinanceBalanceSnapshot(now int64) error {
	day := time.Unix(now, 0).In(settlementZone)
	bucket := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, settlementZone).Unix()
	var written int64
	if err := DB.Model(&FinanceBalanceSnapshot{}).Where("day_bucket = ?", bucket).Count(&written).Error; err != nil {
		return err
	}
	// Never complete a pre-split day with balances from a different instant.
	if written > 0 {
		return nil
	}
	balances, err := currentFinanceBalances()
	if err != nil {
		return err
	}
	rows := make([]FinanceBalanceSnapshot, 0, len(financeBalanceCategories))
	for _, category := range financeBalanceCategories {
		rows = append(rows, FinanceBalanceSnapshot{DayBucket: bucket, Category: category, Quota: balances[category], CreatedTime: now})
	}
	return DB.Clauses(clause.OnConflict{DoNothing: true}).Create(&rows).Error
}

// FinanceReceiptRow is the completed online payments of one kind over the
// window. Money is in the payment method's own currency, so rows of
// different methods are not added together; AmountUSD is what was credited.
type FinanceReceiptRow struct {
	// Source: "personal" (a user's own balance) or "organization" (a
	// self-funded organization's wallet).
	Source          string  `json:"source"`
	PaymentProvider string  `json:"payment_provider"`
	PaymentMethod   string  `json:"payment_method"`
	Count           int64   `json:"count"`
	Money           float64 `json:"money"`
	AmountUSD       int64   `json:"amount_usd"`
}

// FinanceNonCash is quota that entered or left accounts without a payment.
type FinanceNonCash struct {
	// Kind: credit_grant | credit_deduction | redemption | org_recorded |
	// org_debit | org_chargeback.
	Kind  string `json:"kind"`
	Count int64  `json:"count"`
	Quota int64  `json:"quota"`
}

// FinanceRevenueRow is the consumption of one kind of customer over the
// window: at list price, what the customer side paid the platform for it,
// the commission owed out of that, and what the platform keeps.
type FinanceRevenueRow struct {
	// Category: personal | enterprise | reseller_own | prepaid_customer |
	// direct_customer.
	Category        string `json:"category"`
	StandardQuota   int64  `json:"standard_quota"`
	PaidQuota       int64  `json:"paid_quota"`
	CommissionQuota int64  `json:"commission_quota"`
	NetQuota        int64  `json:"net_quota"`
	Requests        int64  `json:"requests"`
}

// FinancePayableRow is one reseller's commission account over the window.
type FinancePayableRow struct {
	ResellerOrgId int    `json:"reseller_org_id"`
	ResellerName  string `json:"reseller_name"`
	Opening       int64  `json:"opening"`
	Accrued       int64  `json:"accrued"`
	Adjusted      int64  `json:"adjusted"`
	Paid          int64  `json:"paid"`
	Closing       int64  `json:"closing"`
	// Held and Due are as of now, not of the window's end: what is closed but
	// kept back, and what a payout would settle today.
	Held int64 `json:"held"`
	Due  int64 `json:"due"`
}

// FinanceBalanceRow is the balance of one kind of account. Opening and
// Closing come from the daily snapshots at or before the window's ends and
// are nil where no snapshot is that old; Current is live.
type FinanceBalanceRow struct {
	Category string `json:"category"`
	Opening  *int64 `json:"opening"`
	Closing  *int64 `json:"closing"`
	Current  int64  `json:"current"`
}

// FinanceReport is the finance view of a window.
type FinanceReport struct {
	Margins      []FinanceMargin `json:"margins"`
	PersonalDebt int64           `json:"personal_debt"`
	OrgDebt      int64           `json:"org_debt"`
	ReversalDebt int64           `json:"reversal_debt"`

	From     int64               `json:"from"`
	To       int64               `json:"to"`
	Receipts []FinanceReceiptRow `json:"receipts"`
	NonCash  []FinanceNonCash    `json:"non_cash"`
	// Refunds paid out of personal balances over the window.
	RefundCount     int64               `json:"refund_count"`
	RefundAmountUSD float64             `json:"refund_amount_usd"`
	Revenue         []FinanceRevenueRow `json:"revenue"`
	Payables        []FinancePayableRow `json:"payables"`
	Balances        []FinanceBalanceRow `json:"balances"`
}

func financeReceipts(from, to int64) ([]FinanceReceiptRow, error) {
	placedForOrg := DB.Model(&OrgTopUp{}).Select("trade_no")
	notPayments := []string{PaymentMethodCreditGrant, PaymentMethodCreditDeduction, PaymentMethodBalance}
	rows := []FinanceReceiptRow{}
	for _, source := range []string{"personal", "organization"} {
		query := DB.Model(&TopUp{}).
			Select("payment_provider, payment_method, COUNT(*) AS count, COALESCE(SUM(money), 0) AS money, COALESCE(SUM(amount), 0) AS amount_usd").
			Where("status = ? AND complete_time >= ? AND complete_time <= ?", common.TopUpStatusSuccess, from, to).
			Where("payment_method NOT IN ?", notPayments).
			Group("payment_provider, payment_method")
		if source == "organization" {
			query = query.Where("trade_no IN (?)", placedForOrg)
		} else {
			query = query.Where("trade_no NOT IN (?)", placedForOrg)
		}
		var part []FinanceReceiptRow
		if err := query.Scan(&part).Error; err != nil {
			return nil, err
		}
		for i := range part {
			part[i].Source = source
		}
		rows = append(rows, part...)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Source != rows[j].Source {
			return rows[i].Source > rows[j].Source
		}
		return rows[i].AmountUSD > rows[j].AmountUSD
	})
	return rows, nil
}

func financeNonCash(from, to int64) ([]FinanceNonCash, error) {
	rows := []FinanceNonCash{}
	type sum struct{ Count, Quota int64 }
	for _, method := range []string{PaymentMethodCreditGrant, PaymentMethodCreditDeduction} {
		// These rows keep a whole-dollar amount, signed.
		var s struct{ Count, Amount int64 }
		if err := DB.Model(&TopUp{}).Select("COUNT(*) AS count, COALESCE(SUM(amount), 0) AS amount").
			Where("payment_method = ? AND complete_time >= ? AND complete_time <= ?", method, from, to).
			Scan(&s).Error; err != nil {
			return nil, err
		}
		// A total over many rows: bounded like a wallet, not like one request.
		quota, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(s.Amount).Mul(decimal.NewFromFloat(common.QuotaPerUnit)))
		if err != nil {
			return nil, err
		}
		rows = append(rows, FinanceNonCash{Kind: method, Count: s.Count, Quota: int64(quota)})
	}
	var redeemed sum
	if err := DB.Model(&Redemption{}).Select("COUNT(*) AS count, COALESCE(SUM(quota), 0) AS quota").
		Where("redeemed_time >= ? AND redeemed_time <= ?", from, to).Scan(&redeemed).Error; err != nil {
		return nil, err
	}
	rows = append(rows, FinanceNonCash{Kind: "redemption", Count: redeemed.Count, Quota: redeemed.Quota})
	ledgerKinds := []struct {
		kind  string
		where string
		args  []any
	}{
		// A reseller buying wallet credit with its own balance is a transfer
		// between two balances, not something recorded by an administrator.
		{"org_recorded", "type = ? AND from_org_id = 0 AND trade_no NOT LIKE ?", []any{LedgerTypePurchase, "rspur-%"}},
		{"org_debit", "type = ?", []any{LedgerTypeDebit}},
		{"org_chargeback", "type = ?", []any{LedgerTypeChargeback}},
	}
	for _, kind := range ledgerKinds {
		var s sum
		if err := DB.Model(&CreditLedger{}).Select("COUNT(*) AS count, COALESCE(SUM(quota), 0) AS quota").
			Where(kind.where, kind.args...).
			Where("created_time >= ? AND created_time <= ?", from, to).Scan(&s).Error; err != nil {
			return nil, err
		}
		rows = append(rows, FinanceNonCash{Kind: kind.kind, Count: s.Count, Quota: s.Quota})
	}
	return rows, nil
}

func financeRevenue(from, to int64) ([]FinanceRevenueRow, error) {
	totalStandard, totalRequests, _, _, err := reconTotals(from, to)
	if err != nil {
		return nil, err
	}
	// Summed in the database, per organization and the reseller it had then.
	var usage []oudRow
	if err := DB.Model(&OrgUsageDaily{}).
		Select("org_id, reseller_org_id, COALESCE(SUM(standard_quota), 0) AS standard_quota, COALESCE(SUM(charged_quota), 0) AS charged_quota, COALESCE(SUM(CASE WHEN parent_reseller_id > 0 THEN parent_cost_quota WHEN reseller_org_id = org_id THEN charged_quota ELSE cost_quota END), 0) AS cost_quota, COALESCE(SUM(COALESCE(commission_quota,0) + parent_commission_quota), 0) AS commission_quota, COALESCE(SUM(requests), 0) AS requests").
		Where("day_bucket >= ? AND day_bucket <= ?", usageBucketOf(from), to).
		Group("org_id, reseller_org_id").
		Scan(&usage).Error; err != nil {
		return nil, err
	}
	directOrgs := map[int]bool{}
	var direct []int
	if err := DB.Model(&Organization{}).Where("funding_mode = ?", OrgFundingDirect).Pluck("id", &direct).Error; err != nil {
		return nil, err
	}
	for _, id := range direct {
		directOrgs[id] = true
	}
	byCategory := map[string]*FinanceRevenueRow{}
	row := func(category string) *FinanceRevenueRow {
		if byCategory[category] == nil {
			byCategory[category] = &FinanceRevenueRow{Category: category}
		}
		return byCategory[category]
	}
	var orgStandard, orgRequests int64
	for _, u := range usage {
		orgStandard += u.StandardQuota
		orgRequests += u.Requests
		var r *FinanceRevenueRow
		switch {
		case u.ResellerOrgId == 0:
			// An organization on its own: it pays what it was charged.
			r = row("enterprise")
			r.PaidQuota += u.ChargedQuota
			r.NetQuota += u.ChargedQuota
		case u.ResellerOrgId == u.OrgId:
			r = row("reseller_own")
			r.PaidQuota += u.CostQuota
			r.NetQuota += u.CostQuota
		case directOrgs[u.OrgId]:
			// The customer paid the platform; the margin goes to the reseller.
			r = row("direct_customer")
			r.PaidQuota += u.ChargedQuota
			r.CommissionQuota += u.CommissionQuota
			r.NetQuota += u.ChargedQuota - u.CommissionQuota
		default:
			// The reseller paid the platform its wholesale price.
			r = row("prepaid_customer")
			r.PaidQuota += u.CostQuota
			r.NetQuota += u.CostQuota
		}
		r.StandardQuota += u.StandardQuota
		r.Requests += u.Requests
	}
	personal := row("personal")
	personal.StandardQuota = max(totalStandard-orgStandard, 0)
	personal.PaidQuota = personal.StandardQuota
	personal.NetQuota = personal.StandardQuota
	personal.Requests = max(totalRequests-orgRequests, 0)
	rows := make([]FinanceRevenueRow, 0, 5)
	for _, category := range []string{"personal", "enterprise", "reseller_own", "prepaid_customer", "direct_customer"} {
		rows = append(rows, *row(category))
	}
	return rows, nil
}

func financePayables(from, to, now int64) ([]FinancePayableRow, error) {
	byReseller := map[int]*FinancePayableRow{}
	row := func(resellerOrgId int) *FinancePayableRow {
		if byReseller[resellerOrgId] == nil {
			byReseller[resellerOrgId] = &FinancePayableRow{ResellerOrgId: resellerOrgId}
		}
		return byReseller[resellerOrgId]
	}
	before, err := commissionSums(0, usageBucketOf(from), 0)
	if err != nil {
		return nil, err
	}
	for _, sum := range before {
		row(sum.ResellerOrgId).Opening += sum.Commission
	}
	within, err := commissionSums(usageBucketOf(from), to+1, 0)
	if err != nil {
		return nil, err
	}
	for _, sum := range within {
		row(sum.ResellerOrgId).Accrued += sum.Commission
	}
	var adjustments []ResellerSettlementAdjustment
	if err := DB.Select("reseller_org_id", "quota", "created_time").Find(&adjustments).Error; err != nil {
		return nil, err
	}
	for _, adjustment := range adjustments {
		switch {
		case adjustment.CreatedTime < from:
			row(adjustment.ResellerOrgId).Opening += adjustment.Quota
		case adjustment.CreatedTime <= to:
			row(adjustment.ResellerOrgId).Adjusted += adjustment.Quota
		}
	}
	var payouts []ResellerPayout
	if err := DB.Select("reseller_org_id", "quota", "paid_time").Find(&payouts).Error; err != nil {
		return nil, err
	}
	for _, payout := range payouts {
		switch {
		case payout.PaidTime < from:
			row(payout.ResellerOrgId).Opening -= payout.Quota
		case payout.PaidTime <= to:
			row(payout.ResellerOrgId).Paid += payout.Quota
		}
	}
	ids := map[int]struct{}{}
	for id := range byReseller {
		ids[id] = struct{}{}
	}
	names := orgNames(ids)
	rows := make([]FinancePayableRow, 0, len(byReseller))
	for id, r := range byReseller {
		r.ResellerName = names[id]
		r.Closing = r.Opening + r.Accrued + r.Adjusted - r.Paid
		summary, err := GetResellerSettlementSummary(id, now)
		if err != nil {
			return nil, err
		}
		r.Held, r.Due = summary.Held, summary.Due
		rows = append(rows, *r)
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Closing != rows[j].Closing {
			return rows[i].Closing > rows[j].Closing
		}
		return rows[i].ResellerOrgId < rows[j].ResellerOrgId
	})
	return rows, nil
}

func financeBalances(from, to int64) ([]FinanceBalanceRow, error) {
	current, err := currentFinanceBalances()
	if err != nil {
		return nil, err
	}
	// The newest snapshot at or before a moment, per category.
	snapshotAt := func(moment int64) (map[string]int64, error) {
		var newest struct{ Day int64 }
		if err := DB.Model(&FinanceBalanceSnapshot{}).Select("COALESCE(MAX(day_bucket), 0) AS day").
			Where("day_bucket <= ?", moment).Scan(&newest).Error; err != nil {
			return nil, err
		}
		if newest.Day == 0 {
			return nil, nil
		}
		var rows []FinanceBalanceSnapshot
		if err := DB.Where("day_bucket = ?", newest.Day).Find(&rows).Error; err != nil {
			return nil, err
		}
		at := make(map[string]int64, len(rows))
		for _, r := range rows {
			at[r.Category] = r.Quota
		}
		// Early split snapshots reused the historical key. Only treat them
		// as split when all three reseller rows were captured together.
		if total, ok := at[financeHistoricalReseller]; ok {
			created := map[string]int64{}
			for _, r := range rows {
				created[r.Category] = r.CreatedTime
			}
			d, hasD := created[FinanceBalanceDirectReseller]
			g, hasG := created[FinanceBalanceGrantedReseller]
			if hasD && hasG && d == g && d == created[financeHistoricalReseller] {
				at[FinanceBalanceReseller] = total
				delete(at, financeHistoricalReseller)
			} else {
				delete(at, FinanceBalanceDirectReseller)
				delete(at, FinanceBalanceGrantedReseller)
			}
		}
		return at, nil
	}
	opening, err := snapshotAt(from)
	if err != nil {
		return nil, err
	}
	closing, err := snapshotAt(to)
	if err != nil {
		return nil, err
	}
	rows := make([]FinanceBalanceRow, 0, len(financeBalanceCategories))
	categories := financeBalanceCategories
	_, oldStart := opening[financeHistoricalReseller]
	_, oldEnd := closing[financeHistoricalReseller]
	if oldStart || oldEnd {
		categories = append(slices.Clone(categories), financeHistoricalReseller)
	}
	for _, category := range categories {
		r := FinanceBalanceRow{Category: category, Current: current[category]}
		if value, ok := opening[category]; ok {
			r.Opening = &value
		}
		if value, ok := closing[category]; ok {
			r.Closing = &value
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// GetFinanceReport builds the finance view of [from, to].
func GetFinanceReport(from, to, now int64) (*FinanceReport, error) {
	report := &FinanceReport{From: from, To: to}
	var err error
	if report.Receipts, err = financeReceipts(from, to); err != nil {
		return nil, err
	}
	if report.NonCash, err = financeNonCash(from, to); err != nil {
		return nil, err
	}
	var refunds struct {
		Count  int64
		Amount float64
	}
	if err = DB.Model(&RefundRequest{}).Select("COUNT(*) AS count, COALESCE(SUM(amount_usd), 0) AS amount").
		Where("status = ? AND processed_at >= ? AND processed_at <= ?", RefundStatusRefunded, time.Unix(from, 0), time.Unix(to, 0)).
		Scan(&refunds).Error; err != nil {
		return nil, err
	}
	report.RefundCount, report.RefundAmountUSD = refunds.Count, refunds.Amount
	if report.Revenue, err = financeRevenue(usageBucketOf(from), to); err != nil {
		return nil, err
	}
	if report.Payables, err = financePayables(from, to, now); err != nil {
		return nil, err
	}
	if report.Balances, err = financeBalances(from, to); err != nil {
		return nil, err
	}
	if report.Margins, err = financeMargins(from, to); err != nil {
		return nil, err
	}
	if err = DB.Model(&CreditLedger{}).Select("COALESCE(SUM(quota),0)").Where("type = ? AND created_time BETWEEN ? AND ?", LedgerTypeReversalDebt, from, to).Scan(&report.ReversalDebt).Error; err != nil {
		return nil, err
	}
	if err = DB.Model(&User{}).Select("COALESCE(SUM(-quota),0)").Where("quota < 0").Scan(&report.PersonalDebt).Error; err != nil {
		return nil, err
	}
	// Exclude the child's credit limit and funded customers. Their parent's
	// actual debit already carries the platform exposure.
	if err = DB.Model(&Organization{}).Select("COALESCE(SUM((CASE WHEN direct_quota<0 THEN -direct_quota ELSE 0 END) + (CASE WHEN platform_quota<0 THEN -platform_quota ELSE 0 END) + (CASE WHEN parent_reseller_id=0 AND wallet_quota<0 THEN -wallet_quota ELSE 0 END)),0)").Where("type = ? OR funding_mode = ? OR id NOT IN (?)", OrgTypeReseller, OrgFundingDirect, DB.Model(&ResellerCustomerLink{}).Select("customer_org_id")).Scan(&report.OrgDebt).Error; err != nil {
		return nil, err
	}
	return report, nil
}

// FinanceMargin prices each model's hourly traffic before deducting the
// wholesale discount once. Organization usage has no channel dimension.
type FinanceMargin struct {
	Model      string  `json:"model"`
	Net        int64   `json:"net"`
	LowUSD     float64 `json:"low_usd"`
	HighUSD    float64 `json:"high_usd"`
	Missing    []int   `json:"missing"`
	Incomplete bool    `json:"incomplete"`
}

func financeMargins(from, to int64) ([]FinanceMargin, error) {
	from = usageBucketOf(from)
	var hours []marginHour
	if err := DB.Table("quota_data").Select("channel_id, created_at, model_name, usage_unit, COALESCE(SUM(cache_creation_tokens),0) AS cache_writes, "+reconAggregates).
		Where("created_at >= ? AND created_at <= ?", from, to).Group("channel_id, created_at, model_name, usage_unit").Order("channel_id, created_at").Scan(&hours).Error; err != nil {
		return nil, err
	}
	var usage []struct {
		ModelName               string
		Standard, Net, Requests int64
	}
	if err := DB.Model(&OrgUsageDaily{}).Select("model_name, SUM(standard_quota) AS standard, SUM(requests) AS requests, SUM(CASE WHEN reseller_org_id = 0 THEN charged_quota WHEN parent_reseller_id > 0 THEN parent_cost_quota WHEN reseller_org_id = org_id THEN charged_quota ELSE cost_quota END) AS net").Where("day_bucket >= ? AND day_bucket <= ?", from, to).Group("model_name").Scan(&usage).Error; err != nil {
		return nil, err
	}
	rows := map[string]*FinanceMargin{}
	requests := map[string]int64{}
	var history map[string][]CustomChannelPrice
	var mapping map[string]string
	for i, h := range hours {
		if i == 0 || hours[i-1].ChannelID != h.ChannelID {
			var ch Channel
			if err := DB.Select("id", "model_mapping").Where("id = ?", h.ChannelID).Limit(1).Find(&ch).Error; err != nil {
				return nil, err
			}
			var err error
			history, err = customChannelPriceHistory(h.ChannelID)
			if err != nil {
				return nil, err
			}
			mapping = map[string]string{}
			if ch.Id == 0 || ch.GetModelMapping() != "" && common.UnmarshalJsonStr(ch.GetModelMapping(), &mapping) != nil {
				history = nil
			}
		}
		r := rows[h.ModelName]
		if r == nil {
			r = &FinanceMargin{Model: h.ModelName, Missing: []int{}}
			rows[h.ModelName] = r
		}
		r.Net += h.Quota
		requests[h.ModelName] += h.Requests
		if low, high, ok := h.purchaseCost(mapping, history); ok {
			r.LowUSD += low
			r.HighUSD += high
			continue
		}
		if len(r.Missing) == 0 || r.Missing[len(r.Missing)-1] != h.ChannelID {
			r.Missing = append(r.Missing, h.ChannelID)
		}
	}
	for _, u := range usage {
		r := rows[u.ModelName]
		if r == nil {
			r = &FinanceMargin{Model: u.ModelName, Missing: []int{}}
			rows[u.ModelName] = r
		}
		if u.Standard > r.Net || u.Requests > requests[u.ModelName] {
			r.Incomplete = true
		}
		r.Net += u.Net - u.Standard
	}
	out := make([]FinanceMargin, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b FinanceMargin) int { return cmp.Compare(a.Model, b.Model) })
	return out, nil
}

type marginHour struct {
	ChannelID        int
	CreatedAt        int64
	ModelName        string
	UsageUnit        string
	Requests         int64
	Quota            int64
	Tokens           int64
	PromptTokens     int64
	CompletionTokens int64
	CacheReadTokens  int64
	UsageAmount      int64
	CacheWrites      int64
}

func (h marginHour) purchaseCost(mapping map[string]string, history map[string][]CustomChannelPrice) (float64, float64, bool) {
	name := h.ModelName
	for range len(mapping) + 1 {
		next := mapping[name]
		if next == "" || next == name {
			break
		}
		name = next
	}
	list := history[name]
	price, later, found := customChannelPriceAt(list, h.CreatedAt)
	end, _, _ := customChannelPriceAt(list, h.CreatedAt+3599)
	pricing := price.decodePricing()
	if found && !later && end.ID == price.ID && pricing != nil {
		low, high, ok := customChannelCost(pricing, customChannelUsage{Requests: h.Requests, PromptTokens: h.PromptTokens, CompletionTokens: h.CompletionTokens, CacheReadTokens: h.CacheReadTokens, UsageAmount: h.UsageAmount, UsageUnit: h.UsageUnit}, name)
		call, perCall := pricing["model_price"].(float64)
		perCall = perCall && call >= 0
		if expr, _ := pricing[billing_setting.BillingExprField].(string); expr != "" && pricing[billing_setting.BillingModeField] == billing_setting.BillingModeTieredExpr {
			// Aggregated hours cannot reconstruct request-specific prices or
			// cache write lifetimes. Do not present partial costs as gross profit.
			vars := billingexpr.UsedVars(expr)
			if vars["param"] || vars["header"] || vars["image_count"] || vars["ai"] || vars["ao"] || h.CacheWrites > 0 && (vars["cc"] || vars["cc1h"] || vars["cc12h"]) {
				ok = false
			}
			perCall = billingexpr.UsesFixedPricing(expr)
			if perCall {
				low *= float64(h.Requests)
				high *= float64(h.Requests)
			}
		}
		tokens := h.PromptTokens + h.CompletionTokens
		if ok && h.Requests > 0 && (perCall || h.UsageAmount > 0 || tokens > 0 && tokens >= h.Tokens) {
			return low, high, true
		}
	}
	return 0, 0, false
}
