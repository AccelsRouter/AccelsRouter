// Fork-only reseller (distributor) customer management, layered on the existing
// org credit primitives. A reseller is an Organization of type "reseller" that
// provisions downstream CUSTOMER orgs and funds them from its own wallet via
// the append-only credit_ledger. There is no parent link on Organization — the
// reseller⇄customer relationship lives only in the ledger, so request-time
// billing stays single-hop (a customer's own wallet pays for its usage). Margin
// is realized off-platform: the reseller buys quota at wholesale and its
// customers consume at their own (retail) price group.
package model

import (
	"errors"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ParseRetailDiscounts parses a customer org's retail discount map {token ->
// ratio} in (0,2]. Invalid/empty yields an empty map (no discount).
func ParseRetailDiscounts(s string) map[string]float64 {
	return ParseWholesaleRatios(s)
}

// ParseWholesaleRatios parses a reseller's per-model wholesale ratio map
// {token -> ratio} in (0,2]. Invalid/empty yields an empty map.
func ParseWholesaleRatios(s string) map[string]float64 {
	s = strings.TrimSpace(s)
	out := map[string]float64{}
	if s == "" {
		return out
	}
	var raw map[string]float64
	if err := common.Unmarshal([]byte(s), &raw); err != nil {
		return out
	}
	for token, ratio := range raw {
		token = strings.ToLower(strings.TrimSpace(token))
		if token != "" && ratio > 0 && ratio <= 2 {
			out[token] = ratio
		}
	}
	return out
}

// MarshalRetailDiscounts serializes a validated discount map for storage. An
// empty map serializes to "".
func MarshalRetailDiscounts(m map[string]float64) (string, error) {
	return MarshalWholesaleRatios(m)
}

// MarshalWholesaleRatios serializes per-model reseller wholesale ratios in (0,2].
func MarshalWholesaleRatios(m map[string]float64) (string, error) {
	clean := map[string]float64{}
	for token, ratio := range m {
		token = strings.ToLower(strings.TrimSpace(token))
		if token != "" && ratio > 0 && ratio <= 2 {
			clean[token] = ratio
		}
	}
	if len(clean) == 0 {
		return "", nil
	}
	b, err := common.Marshal(clean)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// discountRatioFor resolves the ratio for a model from a {token -> ratio} map
// with a fixed precedence: an exact full-model-name key wins over any prefix,
// and among prefixes the longest (most specific) wins; 1.0 (no discount) when
// nothing matches. Matching is case-insensitive. Shared by the retail and
// wholesale sides so both honor the same "exact beats prefix" rule.
func discountRatioFor(modelName string, ratios map[string]float64, fallback float64) float64 {
	if len(ratios) == 0 {
		return 1.0
	}
	name := strings.ToLower(modelName)
	// 1. Exact full-model-name match takes priority over any prefix.
	if r, ok := ratios[name]; ok {
		return r
	}
	// 2. Otherwise the longest matching prefix wins.
	best := 1.0
	if fallback > 0 {
		best = fallback
	}
	bestLen := -1
	for token, ratio := range ratios {
		if strings.HasPrefix(name, token) && len(token) > bestLen {
			best = ratio
			bestLen = len(token)
		}
	}
	return best
}

// RetailDiscountFor returns the reseller's retail (customer-side) ratio for a
// model. Exact model name beats prefix; 1.0 when nothing matches.
func RetailDiscountFor(modelName string, discounts map[string]float64) float64 {
	return discountRatioFor(modelName, discounts, 0)
}

// WholesaleRatioFor returns the platform's wholesale (reseller-cost) ratio for a
// model. Exact model name beats prefix. The optional "*" purchase rate
// applies when neither matches, otherwise the full list price applies.
func WholesaleRatioFor(modelName string, ratios map[string]float64) float64 {
	// An individual distributor quote must not also change similarly named variants.
	if r := ratios["="+strings.ToLower(strings.TrimSpace(modelName))]; r > 0 {
		return r
	}
	return discountRatioFor(modelName, ratios, ratios["*"])
}

// RetailFloorFor is the lowest retail ratio a reseller may set for a series or
// model token: the HIGHEST wholesale ratio among the offerable models the token
// actually applies to (exact name or prefix — the request-time rule), so a
// series like "claude" is judged against the claude-* models the reseller can
// sell, not against a literal "claude" wholesale entry. drivenBy names the model
// that sets the floor and matched how many catalog models the token covers.
//
// When no offerable model matches, the token is inert today but would go live
// if the offerable set grew, so the floor falls back to resolving the token
// itself (conservative: 1.0 unless the token has its own wholesale entry).
func RetailFloorFor(token string, catalog []string, wholesale map[string]float64) (floor float64, drivenBy string, matched int) {
	want := strings.ToLower(strings.TrimSpace(token))
	if want == "" {
		return 1.0, "", 0
	}
	for _, m := range catalog {
		have := strings.ToLower(strings.TrimSpace(m))
		if have != want && !strings.HasPrefix(have, want) {
			continue
		}
		matched++
		if r := WholesaleRatioFor(m, wholesale); matched == 1 || r > floor {
			floor, drivenBy = r, m
		}
	}
	if matched == 0 {
		return WholesaleRatioFor(want, wholesale), "", 0
	}
	return floor, drivenBy, matched
}

// EffectiveWholesaleRatio returns the reseller's wholesale price ratio, clamped
// to the sane (0,1] range; anything else (unset 0, or a nonsensical >1) means
// "no discount" = 1.0. personal quota spent = purchased credit × ratio.
func (org *Organization) EffectiveWholesaleRatio() float64 {
	if org.WholesaleRatio > 0 && org.WholesaleRatio <= 1 {
		return org.WholesaleRatio
	}
	return 1.0
}

// PurchaseResellerCredit atomically buys wallet credit for a reseller org by
// debiting the purchasing user's personal quota. `cost` (personal quota spent)
// is computed by the caller from `quota` and the reseller's wholesale ratio.
// Both movements commit together; the user debit is conditional on sufficient
// balance so it can never drive the balance negative under concurrency.
func PurchaseResellerCredit(resellerOrgId, userId, quota, cost int, tradeNo, remark string) error {
	if quota <= 0 || cost <= 0 || quota > common.MaxWalletQuota {
		return errors.New("购买额度必须为正")
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&User{}).Where("id = ? AND quota >= ?", userId, cost).
			Update("quota", gorm.Expr("quota - ?", cost))
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("个人余额不足")
		}
		cred := tx.Model(&Organization{}).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0 AND wallet_quota = 0 AND platform_quota = 0 AND direct_quota <= ?", resellerOrgId, OrgTypeReseller, OrgStatusActive, common.MaxWalletQuota-quota).
			Updates(map[string]any{
				"direct_wallet":   true,
				"platform_wallet": false,
				"direct_quota":    gorm.Expr("direct_quota + ?", quota),
				"config_version":  gorm.Expr("config_version + 1"),
				"updated_time":    common.GetTimestamp(),
			})
		if cred.Error != nil {
			return cred.Error
		}
		// Verify the credit landed (parity with PlatformCreditOrg/TransferOrgCredit):
		// if the org row is gone, roll back rather than silently debiting the buyer.
		if cred.RowsAffected != 1 {
			return ErrDistributor
		}
		return insertLedger(tx, 0, resellerOrgId, quota, userId, LedgerTypePurchase, tradeNo, remark)
	})
	if err != nil {
		return err
	}
	InvalidateOrgPayerCacheForOrg(resellerOrgId)
	// Keep the user-quota cache consistent with the committed DB debit.
	if cerr := cacheDecrUserQuota(userId, int64(cost)); cerr != nil {
		common.SysLog("reseller purchase: cache decr failed: " + cerr.Error())
	}
	return nil
}

// ResellerCustomerLink is the explicit reseller⇄customer relationship. It is
// the AUTHORIZATION record (not the ledger): a reseller may fund/view only an
// org linked to it here. CustomerOrgId is UNIQUE — a customer belongs to at
// most one reseller. This is intentionally NOT a field on Organization and is
// never consulted in the request-time billing path, so billing stays single-
// hop; it only scopes reseller-console access.
type ResellerCustomerLink struct {
	Id            int   `json:"id" gorm:"primarykey"`
	ResellerOrgId int   `json:"reseller_org_id" gorm:"index;not null"`
	CustomerOrgId int   `json:"customer_org_id" gorm:"uniqueIndex;not null"`
	CreatedTime   int64 `json:"created_time"`
}

// ResellerCustomer is one row of a reseller's customer list: the customer org
// plus how much the reseller has net-allocated to it (allocated − revoked).
type ResellerCustomer struct {
	Org          *Organization `json:"org"`
	NetAllocated int           `json:"net_allocated"`
	// OwnerEmail is the customer org's operator (the invited admin) email, so a
	// reseller can identify the contact behind each customer.
	OwnerEmail string `json:"owner_email,omitempty"`
	// Members is how many accounts the customer org has: its operator and the
	// members the customer added itself.
	Members int `json:"members"`
	// Models is what the customer can call and the reseller's discount on each
	// (1 is list price). Filled by the customer list.
	Models []ResellerCustomerModel `json:"models"`
}

// ResellerCustomerModel is one model a customer can call, at the ratio of the
// list price the reseller gives it.
type ResellerCustomerModel struct {
	Name     string  `json:"name"`
	Discount float64 `json:"discount"`
}

// CustomerCallableModels lists what a customer can call out of the catalog its
// reseller may offer, each with the reseller's discount on it: the customer's
// own selection, or the whole catalog when it has none.
func CustomerCallableModels(customer *Organization, catalog []string) []ResellerCustomerModel {
	own := customer.AllowedModelList()
	discounts := ParseRetailDiscounts(customer.RetailDiscounts)
	out := make([]ResellerCustomerModel, 0, len(catalog))
	for _, name := range catalog {
		if len(own) > 0 && !slices.Contains(own, name) {
			continue
		}
		out = append(out, ResellerCustomerModel{Name: name, Discount: RetailDiscountFor(name, discounts)})
	}
	return out
}

// ErrDirectPayNotGranted refuses a self-funded customer for a reseller the
// platform has not allowed to open one.
var ErrDirectPayNotGranted = common.NewMessage("Direct top-up is not enabled for this distributor")

// ErrCustomerFundsItself refuses to grant to, or take back from, a customer
// whose wallet holds its own payments.
var ErrCustomerFundsItself = common.NewMessage("This customer tops up its own wallet, so quota cannot be allocated to it or reclaimed from it")

// CreateResellerCustomer provisions a customer org (type enterprise, retail
// price group). A prepaid customer (fundingMode "") is seeded with an initial
// allocation from the reseller. A self-funded one (OrgFundingDirect) starts
// empty and tops its wallet up itself, which the platform must have allowed
// the reseller to offer. The customer starts ownerless (a reseller-managed
// shell); its owner is onboarded separately via the invitation flow.
func CreateResellerCustomer(resellerOrgId int, name, priceGroup, fundingMode string, initialQuota, operatorId int) (*Organization, error) {
	reseller, err := GetOrganizationById(resellerOrgId)
	if err != nil {
		return nil, err
	}
	if reseller == nil || reseller.Type != OrgTypeReseller {
		return nil, errors.New("只有分销商组织可以创建客户")
	}
	if fundingMode != "" && fundingMode != OrgFundingDirect {
		return nil, errors.New("invalid funding mode")
	}
	direct := fundingMode == OrgFundingDirect
	if direct {
		if !reseller.DirectPayEnabled {
			return nil, ErrDirectPayNotGranted
		}
		if initialQuota != 0 {
			return nil, ErrCustomerFundsItself
		}
	} else if initialQuota < 0 {
		return nil, errors.New("初始划拨额度不能为负")
	} else if initialQuota > 0 {
		// The initial allocation is optional: a customer may start empty and be
		// granted its allowance later.
		if err := common.ValidateWalletQuota(initialQuota); err != nil {
			return nil, err
		}
	}
	// Route-2: the initial allocation is a spending-cap grant to the customer, not
	// a transfer funded from the reseller wallet (that wallet is the reseller's
	// per-call cost balance), so no reseller-balance precheck is needed.
	if priceGroup == "" {
		priceGroup = "default"
	}
	customer := &Organization{Name: name, Type: OrgTypeEnterprise, PriceGroup: priceGroup, FundingMode: fundingMode}
	if err := CreateOrganization(customer); err != nil {
		return nil, err
	}
	// Record the authorization link before funding.
	if err := DB.Create(&ResellerCustomerLink{ResellerOrgId: resellerOrgId, CustomerOrgId: customer.Id, CreatedTime: common.GetTimestamp()}).Error; err != nil {
		DB.Delete(&Organization{}, customer.Id)
		return nil, err
	}
	if direct || initialQuota == 0 {
		return customer, nil
	}
	// Grant the customer its initial spending cap (+ledger). On failure remove the
	// orphan shell + link.
	if err := GrantCustomerQuota(resellerOrgId, customer.Id, initialQuota, operatorId, "initial allocation"); err != nil {
		DB.Where("customer_org_id = ?", customer.Id).Delete(&ResellerCustomerLink{})
		DB.Delete(&Organization{}, customer.Id)
		return nil, err
	}
	// Re-fetch so the returned org reflects the granted cap (GrantCustomerQuota
	// updated the DB row, not the in-memory struct).
	if fresh, err := GetOrganizationById(customer.Id); err == nil && fresh != nil {
		customer = fresh
	}
	return customer, nil
}

// ErrCustomerHoldsBalance refuses to unlink a customer that still has an
// unconsumed allowance: the reseller reclaims it first, so nothing the
// reseller granted is silently left behind.
var ErrCustomerHoldsBalance = errors.New("该客户仍有未消耗额度，请先全部回收再解除绑定")

// RemoveResellerCustomer ends the relationship with a customer: the link is
// removed, the customer org's keys are disabled and the org is suspended, so
// it neither keeps consuming on the reseller's wallet nor turns into a
// self-funded direct enterprise. Its members keep their accounts. The
// customer's allowance must already be zero (ErrCustomerHoldsBalance).
// Returns how many keys were disabled.
//
// A customer that pays the platform itself is released instead: its wallet
// holds its own money, so it keeps the balance and its keys and carries on as
// the platform's own client at list price (releaseDirectFundedCustomer).
func RemoveResellerCustomer(resellerOrgId, customerOrgId int) (int, error) {
	var tokens []Token
	released := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		var customer Organization
		if err := lockForUpdate(tx).Where("id = ?", customerOrgId).First(&customer).Error; err != nil {
			return err
		}
		if customer.FundingMode == OrgFundingDirect {
			released = true
			return releaseDirectFundedCustomer(tx, resellerOrgId, customerOrgId)
		}
		if customer.WalletQuota != 0 {
			return ErrCustomerHoldsBalance
		}
		res := tx.Where("reseller_org_id = ? AND customer_org_id = ?", resellerOrgId, customerOrgId).Delete(&ResellerCustomerLink{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("该组织不是你的客户")
		}
		if err := tx.Where("status = ?", common.TokenStatusEnabled).
			Where("id IN (?)", tx.Table("workspace_tokens").Select("token_id").Where("org_id = ?", customerOrgId)).
			Find(&tokens).Error; err != nil {
			return err
		}
		if len(tokens) > 0 {
			ids := make([]int, 0, len(tokens))
			for _, t := range tokens {
				ids = append(ids, t.Id)
			}
			if err := tx.Model(&Token{}).Where("id IN ?", ids).Update("status", common.TokenStatusDisabled).Error; err != nil {
				return err
			}
		}
		return tx.Model(&Organization{}).Where("id = ?", customerOrgId).
			Updates(map[string]any{"status": OrgStatusSuspended, "updated_time": common.GetTimestamp()}).Error
	})
	if err != nil {
		return 0, err
	}
	if released {
		InvalidateOrgPayerCacheForOrg(customerOrgId)
		return 0, nil
	}
	if err := invalidateTokensCache(tokens); err != nil {
		common.SysError("failed to invalidate removed customer token cache: " + err.Error())
	}
	for _, t := range tokens {
		InvalidateTokenWorkspaceCache(t.Id)
	}
	InvalidateOrgPayerCacheForOrg(customerOrgId)
	return len(tokens), nil
}

// ErrCannotLeaveReseller refuses a customer that asks to leave its reseller
// when its balance is an allowance the reseller granted, or it has none.
var ErrCannotLeaveReseller = common.NewMessage("Only an organization that tops up its own wallet can leave its distributor by itself")

// LeaveReseller is the customer's own exit from its reseller, open to a
// customer that pays the platform itself: the same release the reseller could
// perform (see releaseDirectFundedCustomer). Returns the reseller it left.
func LeaveReseller(customerOrgId int) (int, error) {
	resellerOrgId, err := resellerOrgIdOfCustomer(customerOrgId)
	if err != nil {
		return 0, err
	}
	if resellerOrgId == 0 {
		return 0, ErrCannotLeaveReseller
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		var customer Organization
		if err := lockForUpdate(tx).Where("id = ?", customerOrgId).First(&customer).Error; err != nil {
			return err
		}
		if customer.FundingMode != OrgFundingDirect {
			return ErrCannotLeaveReseller
		}
		return releaseDirectFundedCustomer(tx, resellerOrgId, customerOrgId)
	})
	if err != nil {
		return 0, err
	}
	InvalidateOrgPayerCacheForOrg(customerOrgId)
	return resellerOrgId, nil
}

// releaseDirectFundedCustomer unlinks a customer that pays the platform itself
// from its reseller. The offer the reseller made goes with the link: the
// discounts and the model allow-list are cleared, so the organization is
// charged list price for whatever the platform serves it. Its balance, keys
// and members are left as they are.
func releaseDirectFundedCustomer(tx *gorm.DB, resellerOrgId, customerOrgId int) error {
	res := tx.Where("reseller_org_id = ? AND customer_org_id = ?", resellerOrgId, customerOrgId).Delete(&ResellerCustomerLink{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return errors.New("该组织不是你的客户")
	}
	return tx.Model(&Organization{}).Where("id = ?", customerOrgId).
		Updates(map[string]any{"retail_discounts": "", "allowed_models": "", "updated_time": common.GetTimestamp()}).Error
}

// ListResellerCustomers returns the reseller's linked customers, each with the
// org and the current net allocation.
func ListResellerCustomers(resellerOrgId int) ([]*ResellerCustomer, error) {
	var links []ResellerCustomerLink
	if err := DB.Where("reseller_org_id = ?", resellerOrgId).Order("id ASC").Find(&links).Error; err != nil {
		return nil, err
	}
	// Resolve each customer org's operator (owner/admin) email in a couple of
	// batch queries rather than per-row.
	custIds := make([]int, 0, len(links))
	for _, l := range links {
		custIds = append(custIds, l.CustomerOrgId)
	}
	ownerByOrg := map[int]int{}
	membersByOrg := map[int]int{}
	if len(custIds) > 0 {
		var accts []OrgAccount
		if err := DB.Where("org_id IN ?", custIds).Find(&accts).Error; err == nil {
			for _, a := range accts {
				membersByOrg[a.OrgId]++
				// Prefer an explicit owner, else the first admin/member seen.
				if cur, ok := ownerByOrg[a.OrgId]; !ok || (a.Role == OrgRoleOwner && cur != 0) {
					ownerByOrg[a.OrgId] = a.UserId
				}
			}
		}
	}
	ownerIds := make([]int, 0, len(ownerByOrg))
	for _, uid := range ownerByOrg {
		ownerIds = append(ownerIds, uid)
	}
	emails := UserEmailsByIds(ownerIds)

	out := make([]*ResellerCustomer, 0, len(links))
	for _, link := range links {
		org, err := GetOrganizationById(link.CustomerOrgId)
		if err != nil || org == nil {
			continue
		}
		net, err := NetAllocatedBetween(resellerOrgId, link.CustomerOrgId)
		if err != nil {
			return nil, err
		}
		out = append(out, &ResellerCustomer{
			Org:          org,
			NetAllocated: net,
			OwnerEmail:   emails[ownerByOrg[link.CustomerOrgId]],
			Members:      membersByOrg[link.CustomerOrgId],
		})
	}
	return out, nil
}

// ResellerCustomerPaid totals what each customer has paid for its calls while
// it was this reseller's, by customer organization.
func ResellerCustomerPaid(resellerOrgId int) (map[int]int64, error) {
	var rows []struct {
		OrgId   int
		Charged int64
	}
	err := DB.Model(&OrgUsageDaily{}).
		Select("org_id, COALESCE(SUM(charged_quota), 0) AS charged").
		Where("reseller_org_id = ? AND org_id <> ?", resellerOrgId, resellerOrgId).
		Group("org_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	paid := make(map[int]int64, len(rows))
	for _, row := range rows {
		paid[row.OrgId] = row.Charged
	}
	return paid, nil
}

// IsResellerCustomer authorizes a reseller to fund/view a customer: true only
// when an explicit link exists. A ledger allocation alone does NOT grant
// access, so a reseller can never reach an org it did not provision (e.g. by
// pushing 1 quota at a stranger org to spy on its usage).
func IsResellerCustomer(resellerOrgId, customerOrgId int) (bool, error) {
	var count int64
	err := DB.Model(&ResellerCustomerLink{}).
		Where("reseller_org_id = ? AND customer_org_id = ?", resellerOrgId, customerOrgId).
		Count(&count).Error
	return count > 0, err
}

// IsCustomerOrg reports whether an org is any reseller's downstream customer
// (it appears as a customer in the link table). This is the marker that
// separates a reseller-provisioned customer from a B2B enterprise direct
// client, even though both are stored as enterprise-type organizations.
func IsCustomerOrg(orgId int) bool {
	var count int64
	if err := DB.Model(&ResellerCustomerLink{}).Where("customer_org_id = ?", orgId).Count(&count).Error; err != nil {
		return false
	}
	return count > 0
}

// ResellerOrgIdForCustomer returns the reseller org that owns a customer org,
// or (0, false) when the org is not a reseller-provisioned customer.
func ResellerOrgIdForCustomer(customerOrgId int) (int, bool) {
	resellerId, err := resellerOrgIdOfCustomer(customerOrgId)
	return resellerId, err == nil && resellerId > 0
}

// resellerOrgIdOfCustomer is ResellerOrgIdForCustomer for the request path:
// it tells "not a customer" (0, nil) from a lookup that failed. A request must
// not go on when the lookup fails, or a customer's call would be billed to its
// own wallet alone, past its reseller's wallet, suspension and model list.
func resellerOrgIdOfCustomer(customerOrgId int) (int, error) {
	var links []ResellerCustomerLink
	if err := DB.Where("customer_org_id = ?", customerOrgId).Limit(1).Find(&links).Error; err != nil {
		return 0, err
	}
	if len(links) == 0 {
		return 0, nil
	}
	return links[0].ResellerOrgId, nil
}

// ResellerLabelOfCustomer names the reseller a customer organization belongs
// to, the way that reseller presents itself to its customers: the brand it
// chose, or its organization name when it has set none. Empty when the
// organization is not a reseller's customer.
func ResellerLabelOfCustomer(customerOrgId int) string {
	resellerId, ok := ResellerOrgIdForCustomer(customerOrgId)
	if !ok {
		return ""
	}
	reseller, err := GetOrganizationById(resellerId)
	if err != nil || reseller == nil {
		return ""
	}
	return ResellerLabelOfOrg(reseller)
}

// ResellerLabelOfOrg is the name a reseller goes by towards customers: its
// brand, or its organization name when it has set none.
func ResellerLabelOfOrg(reseller *Organization) string {
	if brand := strings.TrimSpace(reseller.BrandName); brand != "" {
		return brand
	}
	return reseller.Name
}

// claimCustomerOrgOwnership makes a user the owner of a reseller's customer
// organization that has none: the first operator the reseller brings in is the
// accountable party of that organization, able to appoint other admins and,
// when the organization pays for itself, to take it out from under the
// reseller. A later operator stays an admin. Does nothing for an organization
// that is not a reseller's customer, already has an owner, or in which the
// user is not an admin. Reports whether the user became the owner.
func claimCustomerOrgOwnership(tx *gorm.DB, orgId, userId int) (bool, error) {
	var linked int64
	if err := tx.Model(&ResellerCustomerLink{}).Where("customer_org_id = ?", orgId).Count(&linked).Error; err != nil {
		return false, err
	}
	if linked == 0 {
		return false, nil
	}
	// The organization row is the lock two operators arriving together queue on.
	var org Organization
	if err := lockForUpdate(tx).Select("id").Where("id = ?", orgId).First(&org).Error; err != nil {
		return false, err
	}
	var owners int64
	if err := tx.Model(&OrgAccount{}).Where("org_id = ? AND role = ?", orgId, OrgRoleOwner).Count(&owners).Error; err != nil {
		return false, err
	}
	if owners > 0 {
		return false, nil
	}
	promoted := tx.Model(&OrgAccount{}).
		Where("org_id = ? AND user_id = ? AND role = ?", orgId, userId, OrgRoleAdmin).
		Update("role", OrgRoleOwner)
	if promoted.Error != nil || promoted.RowsAffected == 0 {
		return false, promoted.Error
	}
	err := tx.Model(&Organization{}).Where("id = ?", orgId).
		Updates(map[string]any{"owner_user_id": userId, "updated_time": common.GetTimestamp()}).Error
	return err == nil, err
}

// backfillCustomerOrgOwners gives every reseller customer organization that has
// no owner its first operator as owner (see claimCustomerOrgOwnership), for
// the organizations opened before that rule. An account still waiting for its
// activation link is passed over: nobody has come in on it yet. Idempotent.
func backfillCustomerOrgOwners() error {
	var orgIds []int
	if err := DB.Model(&ResellerCustomerLink{}).
		Where("customer_org_id NOT IN (?)", DB.Model(&OrgAccount{}).Select("org_id").Where("role = ?", OrgRoleOwner)).
		Pluck("customer_org_id", &orgIds).Error; err != nil {
		return err
	}
	for _, orgId := range orgIds {
		var operators []OrgAccount
		if err := DB.Where("org_id = ? AND role = ?", orgId, OrgRoleAdmin).
			Where("user_id NOT IN (?)", DB.Model(&OrgInvitation{}).Select("accepted_user_id").
				Where("org_id = ? AND status = ?", orgId, OrgInvitationProvisioned)).
			Order("id ASC").Limit(1).Find(&operators).Error; err != nil {
			return err
		}
		if len(operators) == 0 {
			continue
		}
		if err := DB.Transaction(func(tx *gorm.DB) error {
			_, err := claimCustomerOrgOwnership(tx, orgId, operators[0].UserId)
			return err
		}); err != nil {
			return err
		}
	}
	return nil
}

// IsResellerCustomerUser reports whether a user belongs to a reseller-
// provisioned customer org (its single-payer OrgAccount). Such users are
// downstream clients of a reseller, not platform customers, so they must not
// self-fund a personal balance. Errors bubble up so callers can fail closed.
func IsResellerCustomerUser(userId int) (bool, error) {
	acc, err := GetOrgAccountByUser(userId)
	if err != nil {
		return false, err
	}
	if acc == nil {
		return false, nil
	}
	return IsCustomerOrg(acc.OrgId), nil
}

// CustomerOrgIdSet returns the set of all customer org ids (for admin list
// separation: enterprise-direct = enterprise orgs NOT in this set).
func CustomerOrgIdSet() (map[int]bool, error) {
	var ids []int
	if err := DB.Model(&ResellerCustomerLink{}).Pluck("customer_org_id", &ids).Error; err != nil {
		return nil, err
	}
	set := make(map[int]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}
