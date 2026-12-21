package model

// Fork-only organization usage reporting. Key-level billing means the org's
// billable usage is exactly the consume logs of the API tokens bound to its
// workspaces. Because the log database MAY be a physically separate database
// from the main DB (LOG_DB != DB on split deployments), this never joins logs
// against workspace_tokens in SQL: it resolves the org's token set from the
// main DB, then aggregates the logs by token_id from LOG_DB, and folds the
// workspace/member attribution back together in Go.

import (
	"math"
	"sort"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// OrgUsageBucket is one aggregated line of a usage report.
type OrgUsageBucket struct {
	Key              string `json:"key"`   // workspace name / model name / member label
	Quota            int64  `json:"quota"` // summed quota (billing units)
	Requests         int64  `json:"requests"`
	PromptTokens     int64  `json:"prompt_tokens"`
	CompletionTokens int64  `json:"completion_tokens"`
	// RetailQuota is the reseller's retail amount for this line = Quota × the
	// customer's matched model-series discount. Populated only on the reseller's
	// customer statement (see ApplyRetailDiscounts); 0/omitted otherwise.
	RetailQuota int64 `json:"retail_quota,omitempty"`
	// CostQuota is the reseller's own cost for this line = Quota × the platform's
	// per-model wholesale ratio. Populated only on the reseller aggregate view
	// (GetResellerUsageFromDaily); lets the reseller see cost/profit per dimension.
	CostQuota int64 `json:"cost_quota,omitempty"`
}

// OrgUsageReport is the full breakdown over a time window.
type OrgUsageReport struct {
	OrgId           int              `json:"org_id"`
	From            int64            `json:"from"`
	To              int64            `json:"to"`
	TotalQuota      int64            `json:"total_quota"`
	TotalRequests   int64            `json:"total_requests"`
	TotalPrompt     int64            `json:"total_prompt_tokens"`
	TotalCompletion int64            `json:"total_completion_tokens"`
	ByWorkspace     []OrgUsageBucket `json:"by_workspace"`
	ByModel         []OrgUsageBucket `json:"by_model"`
	ByMember        []OrgUsageBucket `json:"by_member"`
	// TotalRetailQuota is the reseller's retail total = sum of per-model retail
	// (each model's standard quota × its matched discount). Populated only on a
	// reseller customer statement.
	TotalRetailQuota int64 `json:"total_retail_quota,omitempty"`
	// TotalCostQuota is the reseller's total cost = sum of per-model cost (standard
	// quota × wholesale ratio). Populated only on the reseller aggregate view.
	TotalCostQuota int64 `json:"total_cost_quota,omitempty"`
}

// ApplyRetailDiscounts overlays a reseller's per-model-series retail discount
// onto a usage report: for each model line it computes RetailQuota = Quota ×
// matched ratio, and sums TotalRetailQuota. Pure reporting — it never changes
// what the platform billed. A model line's Key is the model name.
func (r *OrgUsageReport) ApplyRetailDiscounts(discounts map[string]float64) {
	if len(discounts) == 0 {
		return
	}
	var total int64
	for i := range r.ByModel {
		ratio := RetailDiscountFor(r.ByModel[i].Key, discounts)
		retail := int64(math.Round(float64(r.ByModel[i].Quota) * ratio))
		r.ByModel[i].RetailQuota = retail
		total += retail
	}
	r.TotalRetailQuota = total
}

// DropResellerCost removes what the calls cost the organization's reseller
// from a report, for the organization's own members: the cost over the
// standard amount is the reseller's wholesale ratio, which is the reseller's
// to know and not its customer's.
func (r *OrgUsageReport) DropResellerCost() {
	r.TotalCostQuota = 0
	for _, buckets := range [][]OrgUsageBucket{r.ByWorkspace, r.ByModel, r.ByMember} {
		for i := range buckets {
			buckets[i].CostQuota = 0
		}
	}
}

// logUsageRow is one grouped row from LOG_DB.
type logUsageRow struct {
	TokenId          int
	ModelName        string
	Quota            int64
	Requests         int64
	PromptTokens     int64
	CompletionTokens int64
}

// UserVisibleLogOther is a log's metadata as its own user may read it: without
// the admin, root and audit sections and the legacy channel fields.
func UserVisibleLogOther(other string) string {
	return formatLogOtherJSON(other, logOtherVisibilityUser)
}

// formatOrgLogs is formatUserLogs for org and reseller call records: besides
// the channel and admin-only blobs, the upstream's own request id is dropped
// too, since a customer must not learn which provider served a call.
func formatOrgLogs(logs []*Log, startIdx int) {
	formatUserLogs(logs, startIdx)
	for i := range logs {
		logs[i].UpstreamRequestId = ""
	}
}

// orgLogCharge is what a call record's own metadata says the request was
// charged at: the discount applied to the paying org's wallet and, for a
// reseller's customer, the wholesale ratio the reseller's wallet paid. A zero
// ratio means the row does not say.
type orgLogCharge struct {
	task          bool
	discount      float64
	wholesale     float64
	charged, cost *int
}

// readOrgLogCharge reads a row's charge before formatOrgLogs strips the
// wholesale ratio, which sits under admin_info so the customer never gets it.
func readOrgLogCharge(other string) orgLogCharge {
	var values struct {
		IsTask    bool    `json:"is_task"`
		Discount  float64 `json:"org_discount_ratio"`
		Charged   *int    `json:"org_charged_quota"`
		AdminInfo struct {
			Wholesale float64 `json:"org_wholesale_ratio"`
			Cost      *int    `json:"org_cost_quota"`
		} `json:"admin_info"`
	}
	_ = common.UnmarshalJsonStr(other, &values)
	return orgLogCharge{task: values.IsTask, discount: values.Discount, wholesale: values.AdminInfo.Wholesale, charged: values.Charged, cost: values.AdminInfo.Cost}
}

// overlayOrgLogCharge sets what a call record was charged: the discount the
// request was billed with and the amount the org's wallet paid, and with
// resellerCost what the reseller's wallet paid for it. The ratios are the ones
// the row recorded. A row from before they were recorded takes the ones in
// force now (discounts, wholesale): a task row for its discount, since a text
// row has always recorded its own, and any row for the reseller's cost.
func overlayOrgLogCharge(l *Log, charge orgLogCharge, discounts, wholesale map[string]float64, resellerCost bool) {
	ratio := charge.discount
	if ratio == 0 && charge.task {
		// Legacy rows predate markup billing. A newer markup must not reprice them.
		ratio = min(1, RetailDiscountFor(l.ModelName, discounts))
	}
	if ratio > 0 && ratio <= 2 && ratio != 1 {
		l.RetailRatio = ratio
		if charge.charged != nil {
			l.RetailQuota = *charge.charged
		} else {
			l.RetailQuota = common.QuotaRound(float64(l.Quota) * ratio)
		}
	}
	if !resellerCost {
		return
	}
	ratio = charge.wholesale
	if ratio <= 0 || ratio > 2 {
		ratio = min(1, WholesaleRatioFor(l.ModelName, wholesale))
	}
	l.CostRatio = ratio
	if charge.cost != nil {
		l.CostQuota = *charge.cost
	} else {
		l.CostQuota = common.QuotaRound(float64(l.Quota) * ratio)
	}
}

// ListOrgLogs returns the org's individual consume call records (newest first,
// paginated) for [from, to]. Cross-DB safe: the org's token ids are resolved
// from the main DB, and the logs are read from LOG_DB by token_id (no join),
// mirroring GetOrgUsage. resellerView adds what each call cost the reseller the
// org is a customer of; the org's own members must not be given it.
func ListOrgLogs(orgId int, from, to int64, startIdx, num int, resellerView bool) ([]*Log, int64, error) {
	var bindings []WorkspaceToken
	if err := DB.Where("org_id = ?", orgId).Find(&bindings).Error; err != nil {
		return nil, 0, err
	}
	if len(bindings) == 0 {
		return []*Log{}, 0, nil
	}
	tokenIds := make([]int, 0, len(bindings))
	for _, b := range bindings {
		tokenIds = append(tokenIds, b.TokenId)
	}
	// Include failed requests (LogTypeError) too — e.g. a model the reseller has
	// not opened to the customer — so the org call records show blocked attempts,
	// and task refunds (LogTypeRefund) so a failed video task's money trail is visible.
	tx := LOG_DB.Model(&Log{}).Where("token_id IN ?", tokenIds).
		Where("type IN ?", []int{LogTypeConsume, LogTypeError, LogTypeRefund})
	if from > 0 {
		tx = tx.Where("created_at >= ?", from)
	}
	if to > 0 {
		tx = tx.Where("created_at <= ?", to)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []*Log
	if err := tx.Order("id desc").Limit(num).Offset(startIdx).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	charges := make([]orgLogCharge, len(logs))
	for i, l := range logs {
		charges[i] = readOrgLogCharge(l.Other)
	}
	// Strip admin-only fields (Other.admin_info/audit_info, ChannelName) — these
	// viewers (reseller admin, org owner/admin) are not platform admins.
	formatOrgLogs(logs, startIdx)
	// Overlay the discounted price the org's wallet actually paid on each row,
	// and for a reseller's view what the call cost the reseller. Reporting only.
	var discounts, wholesale map[string]float64
	if org, err := GetOrganizationById(orgId); err == nil && org != nil {
		discounts = ParseRetailDiscounts(org.RetailDiscounts)
	}
	resellerCost := false
	if resellerView {
		if resellerId, ok := ResellerOrgIdForCustomer(orgId); ok {
			resellerCost = true
			if reseller, err := GetOrganizationById(resellerId); err == nil && reseller != nil {
				wholesale = ParseWholesaleRatios(reseller.WholesaleRatios)
			}
		}
	}
	for i, l := range logs {
		overlayOrgLogCharge(l, charges[i], discounts, wholesale, resellerCost)
	}
	return logs, total, nil
}

// ListResellerLogs returns the per-request call log across ALL of a reseller's
// customer orgs plus the reseller's OWN keys (bound to the reseller org). A
// customer row's paid overlay uses that customer's retail discount and carries
// what the call cost the reseller; an own row's uses the reseller's wholesale
// ratio (what the reseller wallet actually paid).
func ListResellerLogs(resellerOrgId int, from, to int64, startIdx, num int) ([]*Log, int64, error) {
	var links []ResellerCustomerLink
	if err := DB.Where("reseller_org_id = ?", resellerOrgId).Find(&links).Error; err != nil {
		return nil, 0, err
	}
	orgIds := make([]int, 0, len(links)+1)
	for _, l := range links {
		orgIds = append(orgIds, l.CustomerOrgId)
	}
	orgIds = append(orgIds, resellerOrgId)
	var bindings []WorkspaceToken
	if err := DB.Where("org_id IN ?", orgIds).Find(&bindings).Error; err != nil {
		return nil, 0, err
	}
	if len(bindings) == 0 {
		return []*Log{}, 0, nil
	}
	tokenIds := make([]int, 0, len(bindings))
	tokenToOrg := make(map[int]int, len(bindings))
	for _, b := range bindings {
		tokenIds = append(tokenIds, b.TokenId)
		tokenToOrg[b.TokenId] = b.OrgId
	}
	tx := LOG_DB.Model(&Log{}).Where("token_id IN ?", tokenIds).
		Where("type IN ?", []int{LogTypeConsume, LogTypeError, LogTypeRefund})
	if from > 0 {
		tx = tx.Where("created_at >= ?", from)
	}
	if to > 0 {
		tx = tx.Where("created_at <= ?", to)
	}
	var total int64
	if err := tx.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var logs []*Log
	if err := tx.Order("id desc").Limit(num).Offset(startIdx).Find(&logs).Error; err != nil {
		return nil, 0, err
	}
	charges := make([]orgLogCharge, len(logs))
	for i, l := range logs {
		charges[i] = readOrgLogCharge(l.Other)
	}
	formatOrgLogs(logs, startIdx)
	// Per customer: the retail discount (for the overlay) and the org name (for
	// the aggregated call log's customer column).
	discountsByOrg := map[int]map[string]float64{}
	nameByOrg := map[int]string{}
	for _, l := range links {
		if org, err := GetOrganizationById(l.CustomerOrgId); err == nil && org != nil {
			nameByOrg[l.CustomerOrgId] = org.Name
			if org.RetailDiscounts != "" {
				discountsByOrg[l.CustomerOrgId] = ParseRetailDiscounts(org.RetailDiscounts)
			}
		}
	}
	if reseller, err := GetOrganizationById(resellerOrgId); err == nil && reseller != nil {
		nameByOrg[resellerOrgId] = reseller.Name
		if reseller.WholesaleRatios != "" {
			discountsByOrg[resellerOrgId] = ParseWholesaleRatios(reseller.WholesaleRatios)
		}
	}
	for i, lg := range logs {
		orgId := tokenToOrg[lg.TokenId]
		lg.CustomerName = nameByOrg[orgId]
		overlayOrgLogCharge(lg, charges[i], discountsByOrg[orgId], discountsByOrg[resellerOrgId], orgId != resellerOrgId)
	}
	return logs, total, nil
}

// GetOrgUsage aggregates the org's billed usage between [from, to] (unix
// seconds; a zero bound is treated as open). The result is deterministic:
// each breakdown is sorted by descending quota then key.
func GetOrgUsage(orgId int, from, to int64) (*OrgUsageReport, error) {
	// Initialize the breakdowns as empty (non-nil) slices so they always
	// marshal as JSON [] rather than null. A customer with no bound tokens hits
	// the early return below; the frontend usage tables index .length/.map on
	// these arrays and a null crashes the report view.
	report := &OrgUsageReport{
		OrgId:       orgId,
		From:        from,
		To:          to,
		ByWorkspace: []OrgUsageBucket{},
		ByModel:     []OrgUsageBucket{},
		ByMember:    []OrgUsageBucket{},
	}

	// 1. Resolve the org's bound tokens (main DB).
	var bindings []WorkspaceToken
	if err := DB.Where("org_id = ?", orgId).Find(&bindings).Error; err != nil {
		return nil, err
	}
	if len(bindings) == 0 {
		return report, nil
	}
	tokenIds := make([]int, 0, len(bindings))
	tokenToWorkspace := make(map[int]int, len(bindings))
	for _, b := range bindings {
		tokenIds = append(tokenIds, b.TokenId)
		tokenToWorkspace[b.TokenId] = b.WorkspaceId
	}

	// Workspace id -> display name.
	var workspaces []Workspace
	if err := DB.Where("org_id = ?", orgId).Find(&workspaces).Error; err != nil {
		return nil, err
	}
	workspaceName := make(map[int]string, len(workspaces))
	for _, ws := range workspaces {
		workspaceName[ws.Id] = ws.Name
	}

	// Token id -> owner user id (for member attribution).
	var tokens []Token
	if err := DB.Select("id", "user_id").Where("id IN ?", tokenIds).Find(&tokens).Error; err != nil {
		return nil, err
	}
	tokenToUser := make(map[int]int, len(tokens))
	userIds := make(map[int]struct{})
	for _, t := range tokens {
		tokenToUser[t.Id] = t.UserId
		userIds[t.UserId] = struct{}{}
	}
	memberLabel := make(map[int]string, len(userIds))
	if len(userIds) > 0 {
		ids := make([]int, 0, len(userIds))
		for id := range userIds {
			ids = append(ids, id)
		}
		var users []User
		if err := DB.Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
			return nil, err
		}
		for _, u := range users {
			memberLabel[u.Id] = u.Username
		}
	}

	// 2. Aggregate logs grouped by (token_id, model_name) from LOG_DB.
	rows, err := queryOrgUsageLogs(tokenIds, from, to)
	if err != nil {
		return nil, err
	}

	// 3. Fold into the three breakdowns.
	byWorkspace := map[string]*OrgUsageBucket{}
	byModel := map[string]*OrgUsageBucket{}
	byMember := map[string]*OrgUsageBucket{}
	accumulate := func(m map[string]*OrgUsageBucket, key string, r logUsageRow) {
		b := m[key]
		if b == nil {
			b = &OrgUsageBucket{Key: key}
			m[key] = b
		}
		b.Quota += r.Quota
		b.Requests += r.Requests
		b.PromptTokens += r.PromptTokens
		b.CompletionTokens += r.CompletionTokens
	}
	for _, r := range rows {
		report.TotalQuota += r.Quota
		report.TotalRequests += r.Requests
		report.TotalPrompt += r.PromptTokens
		report.TotalCompletion += r.CompletionTokens

		wsName := workspaceName[tokenToWorkspace[r.TokenId]]
		if wsName == "" {
			wsName = "(unassigned)"
		}
		accumulate(byWorkspace, wsName, r)

		model := r.ModelName
		if model == "" {
			model = "(unknown)"
		}
		accumulate(byModel, model, r)

		member := memberLabel[tokenToUser[r.TokenId]]
		if member == "" {
			member = "(unknown)"
		}
		accumulate(byMember, member, r)
	}

	report.ByWorkspace = sortedBuckets(byWorkspace)
	report.ByModel = sortedBuckets(byModel)
	report.ByMember = sortedBuckets(byMember)
	return report, nil
}

// queryOrgUsageLogs runs the grouped aggregation against LOG_DB. Split out so
// the token-set batching stays in one place; token sets are bounded per org.
func queryOrgUsageLogs(tokenIds []int, from, to int64) ([]logUsageRow, error) {
	tx := LOG_DB.Table("logs").
		Select("token_id, model_name, "+
			"COALESCE(SUM(quota),0) as quota, "+
			"COUNT(*) as requests, "+
			"COALESCE(SUM(prompt_tokens),0) as prompt_tokens, "+
			"COALESCE(SUM(completion_tokens),0) as completion_tokens").
		Where("type = ?", LogTypeConsume).
		Where("token_id IN ?", tokenIds)
	if from > 0 {
		tx = tx.Where("created_at >= ?", from)
	}
	if to > 0 {
		tx = tx.Where("created_at <= ?", to)
	}
	tx = tx.Group("token_id, model_name")

	var rows []logUsageRow
	if err := tx.Scan(&rows).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return rows, nil
}

func sortedBuckets(m map[string]*OrgUsageBucket) []OrgUsageBucket {
	out := make([]OrgUsageBucket, 0, len(m))
	for _, b := range m {
		out = append(out, *b)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Quota != out[j].Quota {
			return out[i].Quota > out[j].Quota
		}
		return out[i].Key < out[j].Key
	})
	return out
}
