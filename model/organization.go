// Fork-only organization system: enterprise orgs and resellers share one
// skeleton (design doc: "wrouter 组织与分销架构"). Upstream contact points are
// two AutoMigrate lines in model/main.go and the funding hook in
// service/billing_session.go — everything else lives in fork files.
//
// Billing invariants:
//   - The org wallet only changes through atomic conditional updates
//     (TryReserveOrgQuota) or row-locked ledger transactions.
//   - credit_ledger is append-only; every wallet movement writes one row.
//   - Each key has one payer. A customer may have two upstream distributors.
package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"gorm.io/gorm"
)

const (
	OrgTypeEnterprise = "enterprise"
	OrgTypeReseller   = "reseller"

	OrgStatusActive    = "active"
	OrgStatusSuspended = "suspended"

	// OrgModelScopeQuoted permits only models explicitly priced by the parent.
	// An empty allow-list is closed, unlike legacy empty allow-lists.
	OrgModelScopeQuoted = "quoted"

	// OrgFundingDirect is the FundingMode of a customer that pays the platform
	// itself; see Organization.FundingMode.
	OrgFundingDirect = "direct"

	OrgRelationMember   = "member"
	OrgRelationCustomer = "customer"

	OrgRoleOwner  = "owner"
	OrgRoleAdmin  = "admin"
	OrgRoleMember = "member"

	LedgerTypePurchase = "purchase"
	LedgerTypeAllocate = "allocate"
	LedgerTypeRevoke   = "revoke"
	// debit: the platform takes quota back out of an org wallet (correction,
	// refund, admin "reduce"/"set" adjustment). Row: from org → to 0.
	LedgerTypeDebit = "debit"
	// LedgerTypeTopUp is an online payment a self-funded organization made
	// into its own wallet (platform → org, like a purchase, but paid by the
	// organization itself rather than recorded by an administrator).
	LedgerTypeTopUp = "topup"
	// LedgerTypeChargeback takes back a top-up the payment channel reversed
	// (org → platform), as far as the wallet still holds it.
	LedgerTypeChargeback   = "chargeback"
	LedgerTypeReversalDebt = "reversal_debt"
)

// Organization owns its wallet. A tier-two distributor also records its
// primary distributor for routing, limits and chain settlement.
type Organization struct {
	ModelScope     string `json:"model_scope" gorm:"type:varchar(12);not null;default:''"`
	ParentPaused   bool   `json:"parent_paused" gorm:"not null"`
	ManageChildren bool   `json:"manage_children" gorm:"not null"`
	// DirectQuota holds only self-funded money. A primary's old WalletQuota
	// remains unclassified until platform review. A secondary uses WalletQuota
	// only for its parent's revocable allowance.
	PlatformQuota    int    `json:"platform_quota" gorm:"not null;default:0"`
	PlatformWallet   bool   `json:"platform_wallet" gorm:"not null"`
	DirectQuota      int    `json:"direct_quota" gorm:"not null;default:0"`
	DirectWallet     bool   `json:"direct_wallet" gorm:"not null"`
	PendingModels    string `json:"-" gorm:"type:text"`
	PendingPercent   int    `json:"pending_percent" gorm:"not null;default:0"`
	ConfigVersion    int64  `json:"config_version" gorm:"not null;default:0"`
	ParentResellerId int    `json:"parent_reseller_id" gorm:"index;not null;default:0"`
	Id               int    `json:"id" gorm:"primarykey"`
	Name             string `json:"name" gorm:"type:varchar(128);not null"`
	Type             string `json:"type" gorm:"type:varchar(16);index;not null"` // enterprise | reseller
	Status           string `json:"status" gorm:"type:varchar(16);index"`        // active | suspended
	WalletQuota      int    `json:"wallet_quota"`
	PriceGroup       string `json:"price_group" gorm:"type:varchar(64)"` // wholesale / negotiated group
	// WholesaleRatio is the reseller's wholesale price for buying wallet credit:
	// personal quota spent = purchased credit × ratio. 0 (or out of (0,1]) means
	// no discount (1.0). Admin-set per negotiated deal; it is the reseller's
	// margin lever (they resell that credit to customers at their own price).
	WholesaleRatio float64 `json:"wholesale_ratio"`
	// AllowedModels is a JSON array of model names this org may use. Empty =
	// unrestricted (whatever the org's group can route). On a RESELLER org it is
	// admin-set and bounds what the reseller may offer; on a CUSTOMER org it is
	// reseller-set and is the runtime allow-list enforced on that customer's
	// requests. See AllowedModelSet.
	AllowedModels string `json:"allowed_models" gorm:"type:text"`
	// RetailDiscounts is a reseller-set JSON map {model-series token -> ratio in
	// (0,1]} on a CUSTOMER org. It is a RETAIL/reporting overlay only (the
	// platform still bills the customer at standard price): the reseller's
	// customer statement multiplies standard cost by the matched ratio to get
	// what the customer owes the reseller. Never touches the billing hot path.
	RetailDiscounts string `json:"retail_discounts" gorm:"type:text"`
	// WholesaleRatios is a platform-set JSON map {model token -> ratio in (0,1]}
	// on a RESELLER org: the reseller's per-model cost basis. Each customer call
	// debits the reseller's wallet by standard × the matched ratio (exact model
	// name beats prefix; unset/unmatched = 1.0 = reseller pays full standard).
	// This is the platform's per-model margin floor and DOES touch the billing
	// hot path (see service/org_funding.go). Supersedes the flat WholesaleRatio.
	// Stored as the raw JSON string; the parsed map is exposed to the frontend via
	// the computed WholesaleRatioMap below (this raw field is not serialized).
	WholesaleRatios string `json:"-" gorm:"type:text"`
	// ModelLimits is a JSON map {model -> OrgModelLimit} storing per-model
	// daily/monthly spend, concurrency, RPM, and TPM limits (fork).
	ModelLimits string `json:"-" gorm:"type:text"`
	// DirectPayEnabled lets a RESELLER org open customers that pay the platform
	// themselves (FundingMode "direct"). Platform-set; off unless granted.
	DirectPayEnabled bool `json:"direct_pay_enabled"`
	// FundingMode says whose money a CUSTOMER org's wallet holds. Empty: the
	// reseller grants it a spending cap and pays the platform per call. "direct"
	// (OrgFundingDirect): the customer tops the wallet up online, each call is
	// paid from it alone, and the reseller earns the margin as commission. Set
	// when the customer is created, or when an existing organization is bound
	// to a reseller (model/reseller_binding.go), and never changed back; it
	// outlives the link to the reseller, so a customer that leaves keeps
	// paying for itself.
	FundingMode string `json:"funding_mode" gorm:"type:varchar(16)"`
	// BrandName / BrandLogo white-label a RESELLER org: its downstream customers
	// see this name+logo in place of the platform brand. Reseller self-set (see
	// Get/SetResellerBrand). Empty = fall back to the platform brand.
	BrandName   string `json:"brand_name" gorm:"type:varchar(128)"`
	BrandLogo   string `json:"brand_logo" gorm:"type:text"`
	OwnerUserId int    `json:"owner_user_id" gorm:"index"`
	Remark      string `json:"remark" gorm:"type:varchar(255)"`
	CreatedTime int64  `json:"created_time"`
	UpdatedTime int64  `json:"updated_time"`
	// IsCustomer is a computed, non-persisted flag: true when this org is a
	// reseller-provisioned customer (in ResellerCustomerLink). Lets the admin UI
	// separate enterprise direct clients from reseller customers.
	IsCustomer   bool               `json:"is_customer" gorm:"-"`
	Distribution *AdminDistribution `json:"distribution,omitempty" gorm:"-"`
	// OwnerEmail is a computed, non-persisted convenience for admin list display:
	// the owner user's email, or their username when no email is set.
	OwnerEmail string `json:"owner_email,omitempty" gorm:"-"`
	// WholesaleRatioMap is the computed, non-persisted parsed form of
	// WholesaleRatios ({model -> ratio}) for the admin frontend. Populated where an
	// org is returned to the admin UI (see AdminListOrganizations).
	WholesaleRatioMap map[string]float64       `json:"wholesale_ratios,omitempty" gorm:"-"`
	ModelLimitMap     map[string]OrgModelLimit `json:"model_limits,omitempty" gorm:"-"`
	// BoundChannelNames is the computed, non-persisted list of upstream channel
	// names bound to a reseller org. Populated ONLY in admin list endpoints so
	// the admin UI shows bound channel names instead of a misleading "All models"
	// label when allowed_models is empty.
	BoundChannelNames []string `json:"bound_channel_names,omitempty" gorm:"-"`
}

// OrgAccount binds a user to the organization that pays for it. UserId is
// UNIQUE: an account has exactly one payer at any moment — ambiguity is
// eliminated at the schema level.
type OrgAccount struct {
	Id            int    `json:"id" gorm:"primarykey"`
	OrgId         int    `json:"org_id" gorm:"index;not null"`
	UserId        int    `json:"user_id" gorm:"uniqueIndex;not null"`
	Relation      string `json:"relation" gorm:"type:varchar(16)"` // member | customer
	Role          string `json:"role" gorm:"type:varchar(16)"`     // owner | admin | member
	MonthlyBudget int    `json:"monthly_budget"`                   // 0 = unlimited
	PeriodKey     string `json:"period_key" gorm:"type:varchar(8)"`
	PeriodSpend   int    `json:"period_spend"`
	RegisteredBy  string `json:"registered_by" gorm:"type:varchar(64)"` // deal registration
	Status        string `json:"status" gorm:"type:varchar(16);index"`  // active | suspended
	CreatedTime   int64  `json:"created_time"`
	// Email is a computed, non-persisted convenience: the account user's email,
	// so member lists can show the address instead of a bare user id.
	Email string `json:"email,omitempty" gorm:"-"`
}

// UserEmailsByIds batch-loads user emails keyed by user id.
func UserEmailsByIds(ids []int) map[int]string {
	out := map[int]string{}
	if len(ids) == 0 {
		return out
	}
	type row struct {
		Id    int
		Email string
	}
	var rows []row
	if err := DB.Table("users").Select("id, email").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
		for _, r := range rows {
			out[r.Id] = r.Email
		}
	}
	return out
}

// UserDisplayLabelsByIds batch-loads a human-readable label per user id: the
// email when set, otherwise the username. Used where an admin needs to identify
// a user who may have registered with a username only (no email).
func UserDisplayLabelsByIds(ids []int) map[int]string {
	out := map[int]string{}
	if len(ids) == 0 {
		return out
	}
	type row struct {
		Id       int
		Email    string
		Username string
	}
	var rows []row
	if err := DB.Table("users").Select("id, email, username").Where("id IN ?", ids).Scan(&rows).Error; err == nil {
		for _, r := range rows {
			if r.Email != "" {
				out[r.Id] = r.Email
			} else {
				out[r.Id] = r.Username
			}
		}
	}
	return out
}

// CreditLedger is append-only: rows are never updated or deleted.
type CreditLedger struct {
	Id          int    `json:"id" gorm:"primarykey"`
	FromOrgId   int    `json:"from_org_id" gorm:"index"` // 0 = platform (purchase)
	ToOrgId     int    `json:"to_org_id" gorm:"index"`
	Quota       int    `json:"quota"`                        // always positive
	Type        string `json:"type" gorm:"type:varchar(16)"` // purchase | allocate | revoke | debit
	OperatorId  int    `json:"operator_id"`                  // acting user
	TradeNo     string `json:"trade_no" gorm:"type:varchar(64);index"`
	Remark      string `json:"remark" gorm:"type:varchar(255)"`
	CreatedTime int64  `json:"created_time"`
	// FromOrgName / ToOrgName are computed, non-persisted display names so a
	// console can read a row as "allocated to Acme" instead of org ids.
	FromOrgName string `json:"from_org_name,omitempty" gorm:"-"`
	ToOrgName   string `json:"to_org_name,omitempty" gorm:"-"`
}

// Workspace is a policy/budget container inside an organization. It is NOT a
// wallet: billing stays on the organization (unified billing, like
// OpenRouter); the workspace only carries a periodic budget and groups keys.
type Workspace struct {
	Id            int    `json:"id" gorm:"primarykey"`
	OrgId         int    `json:"org_id" gorm:"index;not null"`
	Name          string `json:"name" gorm:"type:varchar(128);not null"`
	Status        string `json:"status" gorm:"type:varchar(16)"` // active | suspended
	MonthlyBudget int    `json:"monthly_budget"`                 // 0 = unlimited
	PeriodKey     string `json:"period_key" gorm:"type:varchar(8)"`
	PeriodSpend   int    `json:"period_spend"`
	CreatedTime   int64  `json:"created_time"`
}

// WorkspaceToken binds an API token to a workspace (mapping table so the
// upstream tokens table stays untouched). TokenId is UNIQUE: a key lives in
// at most one workspace.
type WorkspaceToken struct {
	Id          int   `json:"id" gorm:"primarykey"`
	WorkspaceId int   `json:"workspace_id" gorm:"index;not null"`
	OrgId       int   `json:"org_id" gorm:"index;not null"`
	TokenId     int   `json:"token_id" gorm:"uniqueIndex;not null"`
	CreatedTime int64 `json:"created_time"`
}

// ---------------------------------------------------------------------------
// Hot-path lookup with a small TTL cache
// ---------------------------------------------------------------------------

// parseAllowedModels parses the JSON model-name array stored on an org. An
// empty/blank/invalid value yields nil = unrestricted.
func parseAllowedModels(s string) map[string]bool {
	s = strings.TrimSpace(s)
	if s == "" || s == "[]" {
		return nil
	}
	var list []string
	if err := common.Unmarshal([]byte(s), &list); err != nil {
		return nil
	}
	set := make(map[string]bool, len(list))
	for _, m := range list {
		if m = strings.TrimSpace(m); m != "" {
			set[m] = true
		}
	}
	if len(set) == 0 {
		return nil
	}
	return set
}

// AllowedModelSet returns the org's allow-list as a set, or nil if unrestricted.
func (org *Organization) AllowedModelSet() map[string]bool {
	if org.ModelScope == "none" {
		return map[string]bool{}
	}
	allowed := parseAllowedModels(org.AllowedModels)
	if org.ModelScope == OrgModelScopeQuoted {
		exact := make(map[string]bool, len(allowed))
		for name := range allowed {
			exact["="+strings.ToLower(name)] = true
		}
		return exact
	}
	return allowed
}

// ModelAllowedBy reports whether a model is permitted by an allow-set. nil set =
// unrestricted. An entry matches when it equals the requested model name (or its
// normalized alias), OR when it is a PREFIX of the requested name — so a series
// entry like "deepseek" permits "deepseek-chat", "deepseek-v3", etc. Prefix
// matching is case-insensitive; exact matching preserves the existing behavior.
func ModelAllowedBy(allowed map[string]bool, model, matchName string) bool {
	if allowed == nil {
		return true
	}
	if allowed["="+strings.ToLower(model)] {
		return true
	}
	if matchName == "" {
		matchName = ratio_setting.FormatMatchingModelName(model)
	}
	if allowed[model] || (matchName != "" && allowed[matchName]) {
		return true
	}
	name := strings.ToLower(model)
	for token := range allowed {
		t := strings.ToLower(strings.TrimSpace(token))
		if t != "" && (strings.HasPrefix(name, t) || strings.EqualFold(t, matchName)) {
			return true
		}
	}
	return false
}

// OfferableCatalog narrows a group's enabled models to those a reseller's
// offerable list admits, using the same exact-or-prefix rule the request path
// enforces (ModelAllowedBy): a "deepseek-" entry offers every deepseek-* model.
// Judging by exact set membership instead silently dropped every model behind
// a prefix entry — the catalog the reseller assigns from, validates against
// and prices against then showed none of them. nil allowed = unrestricted.
func OfferableCatalog(groupModels []string, allowed map[string]bool) []string {
	if allowed == nil {
		return groupModels
	}
	out := make([]string, 0, len(groupModels))
	for _, m := range groupModels {
		if ModelAllowedBy(allowed, m, "") {
			out = append(out, m)
		}
	}
	return out
}

// MarshalAllowedModels serializes a model-name list for storage, de-duplicated
// and trimmed. An empty result serializes to "" (= unrestricted).
func MarshalAllowedModels(models []string) (string, error) {
	cleaned := make([]string, 0, len(models))
	seen := map[string]bool{}
	for _, m := range models {
		if m = strings.TrimSpace(m); m != "" && !seen[m] {
			seen[m] = true
			cleaned = append(cleaned, m)
		}
	}
	if len(cleaned) == 0 {
		return "", nil
	}
	b, err := common.Marshal(cleaned)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// AllowedModelList returns the org's allow-list as an ordered slice (empty =
// unrestricted), for display/editing.
func (org *Organization) AllowedModelList() []string {
	s := strings.TrimSpace(org.AllowedModels)
	if s == "" {
		return []string{}
	}
	var list []string
	if err := common.Unmarshal([]byte(s), &list); err != nil {
		return []string{}
	}
	out := make([]string, 0, len(list))
	for _, m := range list {
		if m = strings.TrimSpace(m); m != "" {
			out = append(out, m)
		}
	}
	return out
}

// SetOrgAllowedModels persists an org's model allow-list (already serialized via
// MarshalAllowedModels) and invalidates the payer cache for the org's members so
// the distributor enforcement converges immediately instead of after the TTL.
func SetOrgAllowedModels(orgId int, stored string) error {
	if err := DB.Model(&Organization{}).Where("id = ?", orgId).Update("AllowedModels", stored).Error; err != nil {
		return err
	}
	InvalidateOrgPayerCacheForOrg(orgId)
	return nil
}

// InvalidateOrgPayerCacheForOrg drops the cached payer record of every account
// in an org, its reseller admins (if it is a reseller), and all customer
// accounts under it, so allow-list / model-limit / status changes converge
// immediately instead of waiting for the TTL.
func InvalidateOrgPayerCacheForOrg(orgId int) {
	if DB == nil || orgId <= 0 {
		return
	}
	orgPayerCache.Range(func(key, value any) bool {
		entry := value.(orgPayerCacheEntry)
		if entry.info != nil && entry.info.ParentResellerId == orgId {
			orgPayerCache.Delete(key)
		}
		return true
	})
	var userIds []int
	if err := DB.Model(&OrgAccount{}).Where("org_id = ?", orgId).Pluck("user_id", &userIds).Error; err == nil {
		for _, uid := range userIds {
			InvalidateOrgPayerCache(uid)
		}
	}
	var adminIds []int
	if err := DB.Model(&ResellerAdmin{}).Where("reseller_org_id = ?", orgId).Pluck("user_id", &adminIds).Error; err == nil {
		for _, uid := range adminIds {
			InvalidateOrgPayerCache(uid)
		}
	}
	var customerOrgIds []int
	if err := DB.Model(&ResellerCustomerLink{}).Where("reseller_org_id = ?", orgId).Pluck("customer_org_id", &customerOrgIds).Error; err == nil && len(customerOrgIds) > 0 {
		var custUserIds []int
		if err := DB.Model(&OrgAccount{}).Where("org_id IN ?", customerOrgIds).Pluck("user_id", &custUserIds).Error; err == nil {
			for _, uid := range custUserIds {
				InvalidateOrgPayerCache(uid)
			}
		}
	}
}

// OrgPayerInfo is everything the billing path needs to charge an organization
// for a managed account's request.
type OrgPayerInfo struct {
	ParentResellerId    int
	ParentAllowedModels map[string]bool
	ParentModelLimits   map[string]OrgModelLimit
	OrgId               int
	OrgStatus           string
	OrgType             string
	AccountStatus       string
	MonthlyBudget       int
	Relation            string
	// AllowedModels is the payer org's runtime model allow-list (nil =
	// unrestricted). Enforced in the distributor so a reseller-provisioned
	// customer can only use the models it was assigned.
	AllowedModels map[string]bool
	// ResellerAllowedModels is the OWNING reseller's offerable-model allow-list
	// (nil = unrestricted or not a reseller customer). A reseller customer's
	// request must satisfy BOTH this and AllowedModels — the reseller's set caps
	// everything it may offer, regardless of the customer's own (possibly empty)
	// list. Populated only for reseller customers.
	ResellerAllowedModels map[string]bool
	ModelLimits           map[string]OrgModelLimit
	ResellerModelLimits   map[string]OrgModelLimit
	// ResellerOrgId is the owning reseller (0 = not a reseller customer). Lets
	// the distributor resolve reseller upstream routing from this cached record
	// without another lookup on the hot path.
	ResellerOrgId int
}

type orgPayerCacheEntry struct {
	info      *OrgPayerInfo // nil = user is not managed
	expiresAt time.Time
}

var (
	orgPayerCache    sync.Map // userId -> orgPayerCacheEntry
	orgPayerCacheTTL = 30 * time.Second
)

// InvalidateOrgPayerCache must be called after attach/detach/suspend/budget
// changes so the hot path converges within one request instead of the TTL.
func InvalidateOrgPayerCache(userId int) {
	orgPayerCache.Delete(userId)
}

// GetOrgPayerInfo resolves the managing organization for a user, or nil when
// the user pays for itself. Single indexed lookup, TTL-cached.
func GetOrgPayerInfo(userId int) (*OrgPayerInfo, error) {
	if DB == nil {
		return nil, nil
	}
	if v, ok := orgPayerCache.Load(userId); ok {
		entry := v.(orgPayerCacheEntry)
		if time.Now().Before(entry.expiresAt) {
			return entry.info, nil
		}
	}

	var row struct {
		OrgId         int
		OrgStatus     string
		OrgType       string
		AccountStatus string
		MonthlyBudget int
		Relation      string
		AllowedModels string
		ModelLimits   string
	}
	// Table names go through the naming strategy so a prefixed schema (tests)
	// resolves the same way as production.
	accounts := DB.NamingStrategy.TableName("org_accounts")
	orgs := DB.NamingStrategy.TableName("organizations")
	err := DB.Table(accounts).
		Select(accounts+".org_id as org_id, "+orgs+".status as org_status, "+orgs+".type as org_type, "+accounts+".status as account_status, "+accounts+".monthly_budget as monthly_budget, "+accounts+".relation as relation, "+orgs+".allowed_models as allowed_models, "+orgs+".model_limits as model_limits").
		Joins("join "+orgs+" on "+orgs+".id = "+accounts+".org_id").
		Where(accounts+".user_id = ?", userId).
		Limit(1).
		Scan(&row).Error
	if err != nil {
		return nil, err
	}
	var info *OrgPayerInfo
	if row.OrgId == 0 {
		// A reseller admin holds no OrgAccount (its single-payer slot stays free)
		// but its OWN reseller keys must still be treated as reseller traffic:
		// capped by the reseller's offerable models, kept off BYOK, and routed
		// through the reseller's bound upstreams. Surface the reseller org as
		// the payer record, pointing ResellerOrgId at itself.
		if reseller, rErr := GetResellerAdminOrg(userId); rErr == nil && reseller != nil {
			info = &OrgPayerInfo{
				OrgId:            reseller.Id,
				OrgStatus:        reseller.Status,
				OrgType:          OrgTypeReseller,
				AccountStatus:    OrgStatusActive,
				AllowedModels:    reseller.AllowedModelSet(),
				ModelLimits:      ParseOrgModelLimits(reseller.ModelLimits),
				ResellerOrgId:    reseller.Id,
				ParentResellerId: reseller.ParentResellerId,
			}
		}
	} else {
		info = &OrgPayerInfo{
			OrgId:         row.OrgId,
			OrgStatus:     row.OrgStatus,
			OrgType:       row.OrgType,
			AccountStatus: row.AccountStatus,
			MonthlyBudget: row.MonthlyBudget,
			Relation:      row.Relation,
			AllowedModels: parseAllowedModels(row.AllowedModels),
			ModelLimits:   ParseOrgModelLimits(row.ModelLimits),
		}
		// A reseller customer is also capped by its reseller's offerable models:
		// carry the reseller's allow-list so the distributor enforces both.
		resellerId, rErr := resellerOrgIdOfCustomer(row.OrgId)
		if rErr != nil {
			return nil, rErr
		}
		if resellerId > 0 {
			info.ResellerOrgId = resellerId
			if reseller, rErr := GetOrganizationById(resellerId); rErr != nil || reseller == nil {
				return nil, ErrDistributor
			} else {
				info.ResellerAllowedModels = reseller.AllowedModelSet()
				info.ResellerModelLimits = ParseOrgModelLimits(reseller.ModelLimits)
				info.ParentResellerId = reseller.ParentResellerId
			}
		}
	}
	if info != nil && info.ParentResellerId > 0 {
		parent, err := GetOrganizationById(info.ParentResellerId)
		if err != nil || parent == nil || parent.Type != OrgTypeReseller || parent.ParentResellerId != 0 {
			return nil, ErrDistributor
		}
		info.ParentAllowedModels = parent.AllowedModelSet()
		info.ParentModelLimits = ParseOrgModelLimits(parent.ModelLimits)
	}
	orgPayerCache.Store(userId, orgPayerCacheEntry{info: info, expiresAt: time.Now().Add(orgPayerCacheTTL)})
	return info, nil
}

// ---------------------------------------------------------------------------
// Atomic wallet operations (mirror the user-quota reserve pattern)
// ---------------------------------------------------------------------------

// TryReserveOrgQuota atomically deducts quota from the org wallet when the
// balance suffices. Returns (false, nil) on insufficient balance.
func TryReserveOrgQuota(orgId int, quota int) (bool, error) {
	if quota < 0 {
		return false, errors.New("quota 不能为负数")
	}
	if quota == 0 {
		return true, nil
	}
	result := DB.Model(&Organization{}).
		Where("id = ? AND status = ? AND direct_wallet = ? AND platform_wallet = ? AND wallet_quota >= ?", orgId, OrgStatusActive, false, false, quota).
		Updates(map[string]interface{}{
			"wallet_quota": gorm.Expr("wallet_quota - ?", quota),
			"updated_time": common.GetTimestamp(),
		})
	return result.RowsAffected == 1, result.Error
}

// IncreaseOrgQuota returns quota to the org wallet (refund / negative settle).
func IncreaseOrgQuota(orgId int, quota int) error {
	if quota < 0 {
		return errors.New("quota 不能为负数")
	}
	if quota == 0 {
		return nil
	}
	return DB.Model(&Organization{}).Where("id = ?", orgId).
		Updates(map[string]interface{}{
			"wallet_quota": gorm.Expr("wallet_quota + ?", quota),
			"updated_time": common.GetTimestamp(),
		}).Error
}

// DecreaseOrgQuota deducts additional quota at settle time (positive delta).
// Unlike reserve it may drive the wallet negative: the tokens were already
// consumed upstream, so the debt must be recorded rather than dropped.
func DecreaseOrgQuota(orgId int, quota int) error {
	if quota < 0 {
		return errors.New("quota 不能为负数")
	}
	if quota == 0 {
		return nil
	}
	return DB.Model(&Organization{}).Where("id = ?", orgId).
		Updates(map[string]interface{}{
			"wallet_quota": gorm.Expr("wallet_quota - ?", quota),
			"updated_time": common.GetTimestamp(),
		}).Error
}

// ---------------------------------------------------------------------------
// Periodic budget counters (hard enforcement, cross-DB safe)
// ---------------------------------------------------------------------------

// BudgetPeriod pins a wallet reservation to its UTC accounting month.
// Only one monthly counter is retained. Never roll it back for a late task.
type BudgetPeriod string

func CurrentBudgetPeriod() BudgetPeriod { return BudgetPeriod(currentPeriodKey()) }

func (month BudgetPeriod) key() string {
	if month == "" {
		return currentPeriodKey()
	}
	return string(month)
}

func currentPeriodKey() string {
	return time.Now().UTC().Format("200601")
}

// rollPeriodIfNeeded atomically resets the spend counter when the stored
// period predates the reservation month. The guarded WHERE makes concurrent
// rollovers collapse into a single reset.
func rollPeriodIfNeeded(table string, where string, args []any, storedKey, period string) error {
	if storedKey >= period {
		return nil
	}
	q := DB.Table(table).Where(where+" AND period_key = ?", append(append([]any{}, args...), storedKey)...)
	return q.Updates(map[string]any{"period_key": period, "period_spend": 0}).Error
}

// AddOrgAccountSpend adds quota to the member's monthly counter, enforcing the
// budget atomically (a concurrent burst cannot overshoot: the conditional
// UPDATE is the arbiter). budget==0 means unlimited. Returns false when the
// budget would be exceeded.
// enforceBudget=false is the settle-overshoot path: the upstream tokens were
// already consumed, so the counter must record the spend even past the budget
// (the budget then blocks FUTURE requests instead of dropping the debt).
func AddOrgAccountSpend(orgId, userId, quota int, enforceBudget bool) (bool, error) {
	return CurrentBudgetPeriod().AddOrgAccountSpend(orgId, userId, quota, enforceBudget)
}

func (month BudgetPeriod) AddOrgAccountSpend(orgId, userId, quota int, enforceBudget bool) (bool, error) {
	period := month.key()

	if quota <= 0 {
		return true, nil
	}
	var acc OrgAccount
	if err := DB.Where("org_id = ? AND user_id = ?", orgId, userId).First(&acc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			// Key-level billing: the token owner need not be an org member; when
			// there is no member row there is no per-seat cap to enforce.
			return true, nil
		}
		return false, err
	}
	if err := rollPeriodIfNeeded("org_accounts", "org_id = ? AND user_id = ?", []any{orgId, userId}, acc.PeriodKey, period); err != nil {
		return false, err
	}

	q := DB.Model(&OrgAccount{}).Where("org_id = ? AND user_id = ? AND period_key = ?", orgId, userId, period)
	if enforceBudget {
		q = q.Where("monthly_budget = 0 OR period_spend + ? <= monthly_budget", quota)
	}
	result := q.Update("period_spend", gorm.Expr("period_spend + ?", quota))
	return result.RowsAffected == 1, result.Error
}

// ReduceOrgAccountSpend returns quota to the member counter on refund or
// negative settle. Floors at zero (CASE keeps it cross-DB portable).
func ReduceOrgAccountSpend(orgId, userId, quota int) error {
	return CurrentBudgetPeriod().ReduceOrgAccountSpend(orgId, userId, quota)
}

func (month BudgetPeriod) ReduceOrgAccountSpend(orgId, userId, quota int) error {
	period := month.key()

	if quota <= 0 {
		return nil
	}
	return DB.Model(&OrgAccount{}).
		Where("org_id = ? AND user_id = ? AND period_key = ?", orgId, userId, period).
		Update("period_spend", gorm.Expr("CASE WHEN period_spend >= ? THEN period_spend - ? ELSE 0 END", quota, quota)).Error
}

// AddWorkspaceSpend / ReduceWorkspaceSpend mirror the account counters for
// the workspace the request's token belongs to.
func AddWorkspaceSpend(workspaceId, quota int, enforceBudget bool) (bool, error) {
	return CurrentBudgetPeriod().AddWorkspaceSpend(workspaceId, quota, enforceBudget)
}

func (month BudgetPeriod) AddWorkspaceSpend(workspaceId, quota int, enforceBudget bool) (bool, error) {
	period := month.key()

	if quota <= 0 || workspaceId == 0 {
		return true, nil
	}
	var ws Workspace
	if err := DB.Where("id = ?", workspaceId).First(&ws).Error; err != nil {
		return false, err
	}
	if enforceBudget && ws.Status == OrgStatusSuspended {
		return false, nil
	}
	if err := rollPeriodIfNeeded("workspaces", "id = ?", []any{workspaceId}, ws.PeriodKey, period); err != nil {
		return false, err
	}
	q := DB.Model(&Workspace{}).Where("id = ? AND period_key = ?", workspaceId, period)
	if enforceBudget {
		q = q.Where("monthly_budget = 0 OR period_spend + ? <= monthly_budget", quota)
	}
	result := q.Update("period_spend", gorm.Expr("period_spend + ?", quota))
	return result.RowsAffected == 1, result.Error
}

func ReduceWorkspaceSpend(workspaceId, quota int) error {
	return CurrentBudgetPeriod().ReduceWorkspaceSpend(workspaceId, quota)
}

func (month BudgetPeriod) ReduceWorkspaceSpend(workspaceId, quota int) error {
	period := month.key()

	if quota <= 0 || workspaceId == 0 {
		return nil
	}
	return DB.Model(&Workspace{}).
		Where("id = ? AND period_key = ?", workspaceId, period).
		Update("period_spend", gorm.Expr("CASE WHEN period_spend >= ? THEN period_spend - ? ELSE 0 END", quota, quota)).Error
}

// GetTokenWorkspaceId returns the workspace a token is bound to (0 = none),
// TTL-cached for the hot path.
var tokenWorkspaceCache sync.Map // tokenId -> orgPayerCacheEntry-like

type tokenWorkspaceEntry struct {
	workspaceId int
	expiresAt   time.Time
}

func InvalidateTokenWorkspaceCache(tokenId int) {
	tokenWorkspaceCache.Delete(tokenId)
}

// WorkspaceBillingInfo is what the billing path needs when a request's TOKEN
// is bound to an organization workspace (OpenRouter-style key-level billing:
// a request bills the org only when its key lives in an org workspace; a
// personal/unbound key bills the user personally).
type WorkspaceBillingInfo struct {
	PlatformWallet    bool
	DirectWallet      bool
	DistributorModels map[string]bool
	ParentResellerId  int
	WorkspaceId       int
	OrgId             int
	OrgStatus         string
	WorkspaceStatus   string
	// RetailDiscounts is the customer org's per-model-series retail discount
	// map (JSON). For a reseller customer it makes the org-wallet charge honor
	// the reseller's discount; empty = standard price. Carried here from the
	// org row already loaded, so it costs no extra query.
	RetailDiscounts string
	// ResellerOrgId is the reseller that owns this customer org (0 = not a
	// reseller customer). When non-zero, each call also debits the reseller's
	// wallet at the per-model wholesale ratio below (route-2 two-pool billing).
	ResellerOrgId int
	// WholesaleRatios is that reseller's per-model wholesale map (JSON): the
	// reseller's cost basis, drained from the reseller wallet per call. Empty /
	// unmatched = 1.0 = reseller pays full standard.
	WholesaleRatios string
	// OrgType is the billed org's type. A RESELLER org's own keys pay the
	// reseller's cost basis (its per-model wholesale ratio) from the reseller
	// wallet alone — see tryOrgBillingSession.
	OrgType string
	// ResellerOrgStatus is the owning reseller's status. Suspending a reseller
	// must stop every one of its customers, so the billing session refuses a
	// customer call while this is not active. Read from the reseller row already
	// loaded for WholesaleRatios — no extra query; takes effect on the next call.
	ResellerOrgStatus string
	// DirectPay is set for a reseller's customer that pays the platform itself
	// (FundingMode "direct"): its calls are paid from its own wallet alone, the
	// reseller's wallet is not debited, and the margin over the wholesale price
	// is recorded as the reseller's commission.
	DirectPay bool
}

// GetWorkspaceBillingInfo resolves the org that pays for a token via its
// workspace binding, or nil when the token is not bound (personal billing).
// The token→workspace mapping is TTL-cached; org/workspace status is read
// live (two PK lookups) so suspension takes effect immediately.
func GetWorkspaceBillingInfo(tokenId int) (*WorkspaceBillingInfo, error) {
	wsId, err := GetTokenWorkspaceId(tokenId)
	if err != nil {
		return nil, err
	}
	if wsId == 0 {
		return nil, nil
	}
	ws, err := GetWorkspaceById(wsId)
	if err != nil {
		return nil, err
	}
	if ws == nil {
		// Stale binding (workspace deleted) — treat as unbound.
		return nil, nil
	}
	org, err := GetOrganizationById(ws.OrgId)
	if err != nil {
		return nil, err
	}
	if org == nil {
		return nil, nil
	}
	info := &WorkspaceBillingInfo{
		WorkspaceId:     wsId,
		OrgId:           ws.OrgId,
		OrgType:         org.Type,
		OrgStatus:       org.Status,
		WorkspaceStatus: ws.Status,
		RetailDiscounts: org.RetailDiscounts,
	}
	// A reseller's OWN key: the wallet debited is the reseller's, at the
	// reseller's wholesale price for the model (its cost basis) — the same
	// price a customer call would have cost it. Nothing to debit twice.
	if org.Type == OrgTypeReseller {
		info.DistributorModels = org.AllowedModelSet()
		info.PlatformWallet = org.PlatformWallet
		info.DirectWallet = org.DirectWallet
		if org.ParentPaused && !info.DirectWallet {
			info.OrgStatus = OrgStatusSuspended
		}
		info.WholesaleRatios = org.WholesaleRatios
		info.ParentResellerId = org.ParentResellerId
	}
	// Route-2: if this org is a reseller's customer, carry the reseller id and
	// its per-model wholesale map so the hot path can debit the reseller wallet
	// at wholesale alongside the customer wallet at retail.
	resellerId, rErr := resellerOrgIdOfCustomer(ws.OrgId)
	if rErr != nil {
		return nil, rErr
	}
	if resellerId > 0 {
		info.ResellerOrgId = resellerId
		info.DirectPay = org.FundingMode == OrgFundingDirect
		if reseller, rErr := GetOrganizationById(resellerId); rErr != nil || reseller == nil {
			return nil, ErrDistributor
		} else {
			info.WholesaleRatios = reseller.WholesaleRatios
			info.ParentResellerId = reseller.ParentResellerId
			info.DistributorModels = reseller.AllowedModelSet()
			info.ResellerOrgStatus = reseller.Status
			info.PlatformWallet = reseller.PlatformWallet
			info.DirectWallet = reseller.DirectWallet
			if reseller.ParentPaused && !info.DirectWallet {
				info.ResellerOrgStatus = OrgStatusSuspended
			}
		}
	}
	return info, nil
}

// GetTokenOrgId returns the organization whose workspace a key is bound to, 0
// for a personal key.
func GetTokenOrgId(tokenId int) (int, error) {
	var binding WorkspaceToken
	if err := DB.Where("token_id = ?", tokenId).Limit(1).Find(&binding).Error; err != nil {
		return 0, err
	}
	return binding.OrgId, nil
}

func GetTokenWorkspaceId(tokenId int) (int, error) {
	if tokenId == 0 || DB == nil {
		return 0, nil
	}
	if v, ok := tokenWorkspaceCache.Load(tokenId); ok {
		entry := v.(tokenWorkspaceEntry)
		if time.Now().Before(entry.expiresAt) {
			return entry.workspaceId, nil
		}
	}
	var wt WorkspaceToken
	err := DB.Where("token_id = ?", tokenId).Limit(1).Find(&wt).Error
	if err != nil {
		return 0, err
	}
	tokenWorkspaceCache.Store(tokenId, tokenWorkspaceEntry{workspaceId: wt.WorkspaceId, expiresAt: time.Now().Add(orgPayerCacheTTL)})
	return wt.WorkspaceId, nil
}

// ---------------------------------------------------------------------------
// Ledger transactions — the only ways money moves between org wallets
// ---------------------------------------------------------------------------

func insertLedger(tx *gorm.DB, fromOrg, toOrg, quota, operatorId int, ledgerType, tradeNo, remark string) error {
	return tx.Create(&CreditLedger{
		FromOrgId:   fromOrg,
		ToOrgId:     toOrg,
		Quota:       quota,
		Type:        ledgerType,
		OperatorId:  operatorId,
		TradeNo:     tradeNo,
		Remark:      remark,
		CreatedTime: common.GetTimestamp(),
	}).Error
}

// PlatformCreditOrg credits an org wallet from the platform (admin purchase /
// invoiced top-up). Appends a purchase ledger row in the same transaction.
func PlatformCreditOrg(orgId, quota, operatorId int, tradeNo, remark string) error {
	if quota <= 0 {
		return errors.New("credit quota must be positive")
	}
	_, err := PlatformAdjustOrg(orgId, PlatformAdjustAdd, quota, operatorId, tradeNo, remark)
	return err
}

const (
	PlatformAdjustAdd      = "add"      // wallet += amount (purchase row)
	PlatformAdjustReduce   = "reduce"   // wallet -= amount, never below zero (debit row)
	PlatformAdjustSet      = "set"      // wallet = amount (purchase or debit row for the difference)
	PlatformAdjustClassify = "classify" // classify legacy balance into direct/credit without changing amount
)

// PlatformAdjustOrg is the admin's wallet adjustment: add, reduce, or set the
// balance, atomically under the org row lock so "set" cannot race a
// concurrent charge. A reduce/set that would go below zero is refused, since
// consumed quota cannot be taken back. Returns the signed change applied
// (0 when "set" matched the current balance; no ledger row is written then).
func PlatformAdjustOrg(orgId int, op string, amount, operatorId int, tradeNo, remark string) (int, error) {
	return AdjustOrganizationAccount(orgId, op, amount, operatorId, tradeNo, remark, "", nil)
}

const (
	DistributorDirect = "direct"
	DistributorGrant  = "grant"
	DistributorLegacy = "legacy"
)

func AdjustOrganizationAccount(orgId int, op string, amount, operatorId int, tradeNo, remark, source string, expected *int) (int, error) {
	if amount < 0 || amount > common.MaxWalletQuota || (op != PlatformAdjustSet && amount == 0) {
		return 0, errors.New("amount must be positive")
	}
	delta := 0
	err := DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ?", orgId).First(&org).Error; err != nil {
			return errors.New("organization not found")
		}
		balance := org.WalletQuota
		column := "wallet_quota"
		updates := map[string]any{"updated_time": common.GetTimestamp()}
		if org.Type == OrgTypeReseller {
			// A late refund can leave an inactive account with a balance. Only
			// a documented zeroing adjustment is allowed until it is cleared.
			clearing := op == PlatformAdjustSet && amount == 0 && strings.TrimSpace(remark) != ""
			if org.WalletQuota != 0 && !clearing {
				return ErrDistributor
			}
			switch source {
			case DistributorGrant:
				if org.ParentResellerId != 0 || org.DirectQuota != 0 && !clearing {
					return ErrDistributor
				}
				column = "platform_quota"
				balance = org.PlatformQuota
			case DistributorDirect:
				if org.PlatformQuota != 0 && !clearing {
					return ErrDistributor
				}
				column = "direct_quota"
				balance = org.DirectQuota
			default:
				return ErrDistributor
			}
			if op == PlatformAdjustSet && (expected == nil || *expected != balance) {
				return ErrDistributor
			}
			if !clearing {
				updates["direct_wallet"] = source == DistributorDirect
				updates["platform_wallet"] = source == DistributorGrant
			}
			updates["config_version"] = gorm.Expr("config_version + 1")
		} else if source != "" {
			return ErrDistributor
		}
		switch op {
		case PlatformAdjustAdd:
			delta = amount
		case PlatformAdjustReduce:
			delta = -amount
		case PlatformAdjustSet:
			delta = amount - balance
		default:
			return errors.New("invalid adjustment")
		}
		if delta == 0 {
			return nil
		}
		if delta > 0 && balance > common.MaxWalletQuota-delta {
			return ErrTopUpQuotaLimitExceeded
		}
		if delta < 0 && balance < -delta {
			return fmt.Errorf("balance is only %d; cannot reduce by %d", balance, -delta)
		}
		updates[column] = gorm.Expr(column+" + ?", delta)
		if err := tx.Model(&Organization{}).Where("id = ?", orgId).Updates(updates).Error; err != nil {
			return err
		}
		if source == DistributorGrant {
			if delta > 0 {
				return insertLedger(tx, 0, orgId, delta, operatorId, LedgerTypeAllocate, tradeNo, remark)
			}
			return insertLedger(tx, orgId, 0, -delta, operatorId, LedgerTypeRevoke, tradeNo, remark)
		}
		if delta > 0 {
			return insertLedger(tx, 0, orgId, delta, operatorId, LedgerTypePurchase, tradeNo, remark)
		}
		return insertLedger(tx, orgId, 0, -delta, operatorId, LedgerTypeDebit, tradeNo, remark)
	})
	if err == nil && delta != 0 {
		InvalidateOrgPayerCacheForOrg(orgId)
	}
	return delta, err
}

// TransferOrgCredit moves quota between two org wallets (allocate: reseller →
// nested customer org; revoke: the reverse, limited to the source's unconsumed
// balance by the conditional deduct). Both movements are the same primitive
// with different ledger types.
func TransferOrgCredit(fromOrgId, toOrgId, quota, operatorId int, ledgerType, remark string) error {
	if quota <= 0 {
		return errors.New("transfer quota must be positive")
	}
	if fromOrgId == toOrgId {
		return errors.New("cannot transfer to the same organization")
	}
	if ledgerType != LedgerTypeAllocate && ledgerType != LedgerTypeRevoke {
		return errors.New("invalid ledger type")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		// Deterministic lock order prevents deadlocks on crossing transfers.
		firstId, secondId := fromOrgId, toOrgId
		if secondId < firstId {
			firstId, secondId = secondId, firstId
		}
		var a, b Organization
		if err := lockForUpdate(tx).Where("id = ?", firstId).First(&a).Error; err != nil {
			return errors.New("organization not found")
		}
		if err := lockForUpdate(tx).Where("id = ?", secondId).First(&b).Error; err != nil {
			return errors.New("organization not found")
		}
		if a.DirectWallet || a.PlatformWallet || b.DirectWallet || b.PlatformWallet || a.ParentResellerId > 0 || b.ParentResellerId > 0 {
			return ErrDistributor
		}
		deduct := tx.Model(&Organization{}).
			Where("id = ? AND wallet_quota >= ?", fromOrgId, quota).
			Updates(map[string]interface{}{
				"wallet_quota": gorm.Expr("wallet_quota - ?", quota),
				"updated_time": common.GetTimestamp(),
			})
		if deduct.Error != nil {
			return deduct.Error
		}
		if deduct.RowsAffected != 1 {
			return fmt.Errorf("insufficient unconsumed balance in organization %d", fromOrgId)
		}
		if err := tx.Model(&Organization{}).Where("id = ?", toOrgId).
			Updates(map[string]interface{}{
				"wallet_quota": gorm.Expr("wallet_quota + ?", quota),
				"updated_time": common.GetTimestamp(),
			}).Error; err != nil {
			return err
		}
		return insertLedger(tx, fromOrgId, toOrgId, quota, operatorId, ledgerType, "", remark)
	})
}

// GrantCustomerQuota credits a customer org's wallet as a spending cap WITHOUT
// debiting the reseller's wallet. Under route-2 two-pool billing the reseller
// wallet is its platform-cost balance (drained per call at wholesale), never the
// source of customer allocations — so allocating to a customer is a free grant,
// bounded only by the reseller's real balance at call time. An allocate ledger
// row records the grant (from reseller → customer) so NetAllocatedBetween stays
// correct.
func GrantCustomerQuota(resellerOrgId, customerOrgId, quota, operatorId int, remark string) error {
	if quota <= 0 {
		return errors.New("allocation quota must be positive")
	}
	if resellerOrgId == customerOrgId {
		return errors.New("cannot allocate to the same organization")
	}
	if err := common.ValidateWalletQuota(quota); err != nil {
		return err
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := refuseCustomerFundingItself(tx, customerOrgId); err != nil {
			return err
		}
		// The balance after the grant stays within the wallet limit, so no
		// sequence of grants can push the column out of range.
		res := tx.Model(&Organization{}).
			Where("id = ? AND wallet_quota <= ?", customerOrgId, common.MaxWalletQuota-quota).
			Updates(map[string]interface{}{
				"wallet_quota": gorm.Expr("wallet_quota + ?", quota),
				"updated_time": common.GetTimestamp(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return errors.New("customer organization not found, or the grant would exceed the wallet limit")
		}
		return insertLedger(tx, resellerOrgId, customerOrgId, quota, operatorId, LedgerTypeAllocate, "", remark)
	})
}

// refuseCustomerFundingItself keeps a reseller's hands off the wallet of a
// customer that pays for itself: that balance is the customer's money, not a
// cap the reseller granted.
func refuseCustomerFundingItself(tx *gorm.DB, customerOrgId int) error {
	var customer Organization
	err := tx.Select("funding_mode", "type").Where("id = ?", customerOrgId).First(&customer).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	if customer.Type == OrgTypeReseller || customer.FundingMode == OrgFundingDirect {
		return ErrCustomerFundsItself
	}
	return nil
}

// RevokeCustomerQuota reduces a customer org's wallet cap (bounded by its
// remaining balance) WITHOUT crediting the reseller's wallet — the mirror of
// GrantCustomerQuota. A revoke ledger row (from customer → reseller) records it.
func RevokeCustomerQuota(resellerOrgId, customerOrgId, quota, operatorId int, remark string) error {
	if quota <= 0 {
		return errors.New("revoke quota must be positive")
	}
	if resellerOrgId == customerOrgId {
		return errors.New("cannot revoke from the same organization")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := refuseCustomerFundingItself(tx, customerOrgId); err != nil {
			return err
		}
		res := tx.Model(&Organization{}).
			Where("id = ? AND wallet_quota >= ?", customerOrgId, quota).
			Updates(map[string]interface{}{
				"wallet_quota": gorm.Expr("wallet_quota - ?", quota),
				"updated_time": common.GetTimestamp(),
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return fmt.Errorf("insufficient unconsumed balance in organization %d", customerOrgId)
		}
		return insertLedger(tx, customerOrgId, resellerOrgId, quota, operatorId, LedgerTypeRevoke, "", remark)
	})
}

// ---------------------------------------------------------------------------
// CRUD & console queries
// ---------------------------------------------------------------------------

// ValidateOrgName enforces the org-name rules shared by self-serve and admin
// creation: at least 3 characters, at most 64, and no special characters —
// only letters (any script, including CJK), digits, spaces, hyphen and
// underscore. Callers should pass an already-trimmed name; it trims again to
// be safe.
func ValidateOrgName(name string) error {
	name = strings.TrimSpace(name)
	n := utf8.RuneCountInString(name)
	if n < 3 {
		return errors.New("组织名称至少 3 个字符")
	}
	if n > 64 {
		return errors.New("组织名称过长（最多 64 个字符）")
	}
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '-' || r == '_' {
			continue
		}
		return errors.New("组织名称不支持特殊字符")
	}
	return nil
}

// ErrOrgNameTaken is returned when an organization name is already in use.
var ErrOrgNameTaken = errors.New("组织名称已被使用，请换一个名称")

// orgNameTaken reports whether another organization already uses name
// (case-insensitive, trimmed). Names are unique across ALL organizations —
// enterprises, distributors and their customers — so a reseller's own name
// can never be confused with one of its customers in reports. excludeId
// lets a rename keep its own current name. Enforced here rather than by a
// unique index so pre-existing duplicate rows never block migration.
func orgNameTaken(tx *gorm.DB, name string, excludeId int) (bool, error) {
	var count int64
	q := tx.Model(&Organization{}).Where("LOWER(name) = LOWER(?)", strings.TrimSpace(name))
	if excludeId > 0 {
		q = q.Where("id <> ?", excludeId)
	}
	if err := q.Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// OrgNameTaken is orgNameTaken on the default connection.
func OrgNameTaken(name string, excludeId int) (bool, error) {
	return orgNameTaken(DB, name, excludeId)
}

func CreateOrganization(org *Organization) error {
	org.Name = strings.TrimSpace(org.Name)
	if err := ValidateOrgName(org.Name); err != nil {
		return err
	}
	if taken, err := OrgNameTaken(org.Name, 0); err != nil {
		return err
	} else if taken {
		return ErrOrgNameTaken
	}
	if org.Type != OrgTypeEnterprise && org.Type != OrgTypeReseller {
		return errors.New("invalid organization type")
	}
	org.Status = OrgStatusActive
	org.WalletQuota = 0
	org.CreatedTime = common.GetTimestamp()
	org.UpdatedTime = org.CreatedTime
	return DB.Create(org).Error
}

func GetOrganizationById(id int) (*Organization, error) {
	var org Organization
	err := DB.Where("id = ?", id).First(&org).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &org, err
}

// ListOrganizations lists orgs, optionally narrowed by category: "customer"
// (reseller-provisioned, in the link table), "enterprise" (direct clients, NOT
// in the link table), or "" / "all" (everything). This is the hard separation
// between the two user groups in the admin UI.
func ListOrganizations(offset, limit int, category string) ([]*Organization, int64, error) {
	return SearchOrganizations(offset, limit, category, "", 0, "")
}
func SearchOrganizations(offset, limit int, category, search string, parent int, state string, match ...[]int) ([]*Organization, int64, error) {
	q := DB.Model(&Organization{})
	if len(match) > 0 {
		q = q.Where("id IN ?", match[0])
	}
	if search = strings.TrimSpace(search); search != "" {
		id, _ := strconv.Atoi(strings.TrimPrefix(search, "#"))
		q = q.Where("(id = ? OR LOWER(name) LIKE ?)", id, "%"+strings.ToLower(search)+"%")
	}
	if parent > 0 && category != "customer" {
		q = q.Where("parent_reseller_id = ?", parent)
	}
	switch state {
	case "paused":
		q = q.Where("(status = ? OR parent_paused = ?)", OrgStatusSuspended, true)
	case "legacy":
		q = q.Where("parent_reseller_id > 0 AND model_scope = '' AND allowed_models IS NOT NULL AND allowed_models NOT IN ?", []string{"", "[]"})
	case "none":
		q = q.Where("model_scope = ?", "none")
	case "pending":
		q = q.Where("(pending_percent > 0 OR pending_models <> ?)", "")
	}
	sub := DB.Model(&ResellerCustomerLink{}).Select("customer_org_id")
	switch category {
	case "direct":
		q = q.Where("type = ? AND id NOT IN (?)", OrgTypeEnterprise, sub)
	case "distributors":
		q = q.Where("type = ?", OrgTypeReseller)
	case "primary":
		q = q.Where("type = ? AND parent_reseller_id = 0", OrgTypeReseller)
	case "secondary":
		q = q.Where("type = ? AND parent_reseller_id > 0", OrgTypeReseller)
	case "customer":
		if parent > 0 {
			sub = sub.Where("reseller_org_id = ?", parent)
		}
		q = q.Where("id IN (?)", sub)
	case "enterprise":
		q = q.Where("id NOT IN (?)", sub)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orgs []*Organization
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&orgs).Error
	return orgs, total, err
}

func UpdateOrganizationFields(id int, fields map[string]interface{}) error {
	fields["updated_time"] = common.GetTimestamp()
	return DB.Model(&Organization{}).Where("id = ?", id).Updates(fields).Error
}

// ErrOrgOwnerCannotLeave: the owner is the org's accountable party; it can
// only be removed by the platform admin (or after ownership changes hands).
var ErrOrgOwnerCannotLeave = errors.New("组织所有者不能退出组织")

// ErrNotInOrganization is returned when the user has no organization to leave.
var ErrNotInOrganization = errors.New("你不属于任何组织")

// LeaveOrganization is the member's own exit: the same detach an admin would
// do (account row gone, workspace bindings cleared, payer cache dropped), but
// refused for the owner. Returns the account that was removed so the caller
// can audit it under the right org.
func LeaveOrganization(userId int) (*OrgAccount, error) {
	acc, err := GetOrgAccountByUser(userId)
	if err != nil {
		return nil, err
	}
	if acc == nil {
		return nil, ErrNotInOrganization
	}
	if acc.Role == OrgRoleOwner {
		return nil, ErrOrgOwnerCannotLeave
	}
	if err := DetachOrgAccount(acc.OrgId, userId); err != nil {
		return nil, err
	}
	return acc, nil
}

// AttachOrgAccount binds a user to an organization. Fails when the user is
// already managed anywhere (UNIQUE user_id) — detach first, explicitly.
func AttachOrgAccount(acc *OrgAccount) error {
	if acc.Relation != OrgRelationMember && acc.Relation != OrgRelationCustomer {
		return errors.New("invalid relation")
	}
	if acc.Role != OrgRoleOwner && acc.Role != OrgRoleAdmin && acc.Role != OrgRoleMember {
		return errors.New("invalid role")
	}
	acc.Status = OrgStatusActive
	acc.PeriodKey = currentPeriodKey()
	acc.PeriodSpend = 0
	acc.CreatedTime = common.GetTimestamp()
	err := DB.Create(acc).Error
	if err == nil {
		InvalidateOrgPayerCache(acc.UserId)
		disablePersonalTokensIfResellerParty(acc.OrgId, acc.UserId)
	}
	return err
}

// disablePersonalTokensIfResellerParty enforces "reseller parties consume only
// through organization keys" at the moment a user joins a reseller org or a
// reseller customer org: their personal keys are disabled (non-fatal — the
// startup sweep DisableResellerPartiesPersonalTokens catches any miss).
func disablePersonalTokensIfResellerParty(orgId, userId int) {
	org, err := GetOrganizationById(orgId)
	if err != nil || org == nil {
		return
	}
	if org.Type != OrgTypeReseller && !IsCustomerOrg(orgId) {
		return
	}
	if _, err := DisablePersonalTokens(userId); err != nil {
		common.SysError(fmt.Sprintf("disable personal tokens for user %d failed: %s", userId, err.Error()))
	}
}

func DetachOrgAccount(orgId, userId int) error {
	var disabled []Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("org_id = ? AND user_id = ?", orgId, userId).Delete(&OrgAccount{}).Error; err != nil {
			return err
		}
		// The keys the organization paid for stop with the membership: once
		// unbound below they would otherwise keep working as the user's
		// personal keys, in the hands of every admin who had read them.
		var err error
		if disabled, err = disableOrgTokens(tx, orgId, userId, 0); err != nil {
			return err
		}
		// Clear the user's workspace bindings so a later re-attach to another
		// org can't be gated by / pollute this org's workspace budget.
		var tokenIds []int
		if err := tx.Model(&Token{}).Where("user_id = ?", userId).Pluck("id", &tokenIds).Error; err != nil {
			return err
		}
		if len(tokenIds) > 0 {
			if err := tx.Where("token_id IN ?", tokenIds).Delete(&WorkspaceToken{}).Error; err != nil {
				return err
			}
			for _, tid := range tokenIds {
				InvalidateTokenWorkspaceCache(tid)
			}
		}
		return nil
	})
	if err == nil {
		InvalidateOrgPayerCache(userId)
		invalidateDisabledOrgTokens(disabled)
	}
	return err
}

// disableOrgTokens disables, inside tx, the enabled keys bound to an
// organization's workspaces: those of one user (userId > 0), those in one
// workspace (workspaceId > 0), or all of them. A key issued for an
// organization is paid by it and readable by its admins, so it must stop
// working when the membership, the workspace or the admin role it was issued
// under ends, instead of falling back to its owner's personal balance. The
// caller passes the result to invalidateDisabledOrgTokens after the commit.
func disableOrgTokens(tx *gorm.DB, orgId, userId, workspaceId int) ([]Token, error) {
	bound := tx.Model(&WorkspaceToken{}).Select("token_id").Where("org_id = ?", orgId)
	if workspaceId > 0 {
		bound = bound.Where("workspace_id = ?", workspaceId)
	}
	query := tx.Where("status = ?", common.TokenStatusEnabled).Where("id IN (?)", bound)
	if userId > 0 {
		query = query.Where("user_id = ?", userId)
	}
	var tokens []Token
	if err := query.Find(&tokens).Error; err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	ids := make([]int, 0, len(tokens))
	for _, token := range tokens {
		ids = append(ids, token.Id)
	}
	if err := tx.Model(&Token{}).Where("id IN ?", ids).Update("status", common.TokenStatusDisabled).Error; err != nil {
		return nil, err
	}
	return tokens, nil
}

func invalidateDisabledOrgTokens(tokens []Token) {
	if err := invalidateTokensCache(tokens); err != nil {
		common.SysError("failed to invalidate disabled organization token cache: " + err.Error())
	}
}

// DisableOrgTokensOfUser disables the keys a user holds in an organization,
// for a membership or an admin role that is suspended or revoked while the
// user's account stays. It returns how many keys were disabled.
func DisableOrgTokensOfUser(orgId, userId int) (int, error) {
	var disabled []Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		disabled, err = disableOrgTokens(tx, orgId, userId, 0)
		return err
	})
	if err != nil {
		return 0, err
	}
	invalidateDisabledOrgTokens(disabled)
	return len(disabled), nil
}

// HasActiveOrgTie reports whether a user still acts for an organization: an
// active member account in it, or an active distributor admin link to it.
func HasActiveOrgTie(orgId, userId int) (bool, error) {
	var members int64
	if err := DB.Model(&OrgAccount{}).
		Where("org_id = ? AND user_id = ? AND status <> ?", orgId, userId, OrgStatusSuspended).
		Count(&members).Error; err != nil {
		return false, err
	}
	if members > 0 {
		return true, nil
	}
	var admins int64
	err := DB.Model(&ResellerAdmin{}).
		Where("reseller_org_id = ? AND user_id = ? AND status <> ?", orgId, userId, OrgStatusSuspended).
		Count(&admins).Error
	return admins > 0, err
}

func UpdateOrgAccountFields(orgId, userId int, fields map[string]interface{}) error {
	err := DB.Model(&OrgAccount{}).Where("org_id = ? AND user_id = ?", orgId, userId).Updates(fields).Error
	if err == nil {
		InvalidateOrgPayerCache(userId)
	}
	return err
}

func ListOrgAccounts(orgId int) ([]*OrgAccount, error) {
	var accounts []*OrgAccount
	err := DB.Where("org_id = ?", orgId).Order("id ASC").Find(&accounts).Error
	return accounts, err
}

// GetOrgAccountByUser returns the caller's own org binding (for console auth).
func GetOrgAccountByUser(userId int) (*OrgAccount, error) {
	var acc OrgAccount
	err := DB.Where("user_id = ?", userId).First(&acc).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &acc, err
}

// NetAllocatedBetween returns how much credit fromOrg has allocated to toOrg
// net of what it has already revoked. This is the authorization bound for a
// revoke: without a parent link, a reseller may only pull back what it put in.
func NetAllocatedBetween(fromOrgId, toOrgId int) (int, error) {
	type sumRow struct{ Total int64 }
	var allocated, revoked sumRow
	if err := DB.Model(&CreditLedger{}).
		Select("COALESCE(SUM(quota),0) as total").
		Where("from_org_id = ? AND to_org_id = ? AND type = ?", fromOrgId, toOrgId, LedgerTypeAllocate).
		Scan(&allocated).Error; err != nil {
		return 0, err
	}
	if err := DB.Model(&CreditLedger{}).
		Select("COALESCE(SUM(quota),0) as total").
		Where("from_org_id = ? AND to_org_id = ? AND type = ?", toOrgId, fromOrgId, LedgerTypeRevoke).
		Scan(&revoked).Error; err != nil {
		return 0, err
	}
	return int(allocated.Total - revoked.Total), nil
}

func ListOrgLedger(orgId int, offset, limit int) ([]*CreditLedger, int64, error) {
	var rows []*CreditLedger
	var total int64
	q := DB.Model(&CreditLedger{}).Where("from_org_id = ? OR to_org_id = ?", orgId, orgId)
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	if err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error; err != nil {
		return nil, 0, err
	}
	ids := map[int]struct{}{}
	for _, r := range rows {
		if r.FromOrgId > 0 {
			ids[r.FromOrgId] = struct{}{}
		}
		if r.ToOrgId > 0 {
			ids[r.ToOrgId] = struct{}{}
		}
	}
	names := orgNames(ids)
	for _, r := range rows {
		r.FromOrgName = names[r.FromOrgId]
		r.ToOrgName = names[r.ToOrgId]
	}
	return rows, total, nil
}

// ---------------------------------------------------------------------------
// Workspace CRUD
// ---------------------------------------------------------------------------

func CreateWorkspace(ws *Workspace) error {
	ws.Name = strings.TrimSpace(ws.Name)
	// Workspace names follow the same rule as org names (>= 3 chars, no
	// special characters) for a consistent, injection-safe identifier.
	if err := ValidateOrgName(ws.Name); err != nil {
		return err
	}
	ws.Status = OrgStatusActive
	ws.PeriodKey = currentPeriodKey()
	ws.PeriodSpend = 0
	ws.CreatedTime = common.GetTimestamp()
	return DB.Create(ws).Error
}

func ListWorkspaces(orgId int) ([]*Workspace, error) {
	var out []*Workspace
	err := DB.Where("org_id = ?", orgId).Order("id ASC").Find(&out).Error
	return out, err
}

func GetWorkspaceById(id int) (*Workspace, error) {
	var ws Workspace
	err := DB.Where("id = ?", id).First(&ws).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &ws, err
}

func UpdateWorkspaceFields(id int, fields map[string]interface{}) error {
	return DB.Model(&Workspace{}).Where("id = ?", id).Updates(fields).Error
}

func DeleteWorkspace(id int) error {
	var disabled []Token
	err := DB.Transaction(func(tx *gorm.DB) error {
		var bindings []WorkspaceToken
		if err := tx.Where("workspace_id = ?", id).Find(&bindings).Error; err != nil {
			return err
		}
		// The workspace's keys end with it (see disableOrgTokens).
		if len(bindings) > 0 {
			var err error
			if disabled, err = disableOrgTokens(tx, bindings[0].OrgId, 0, id); err != nil {
				return err
			}
		}
		if err := tx.Where("workspace_id = ?", id).Delete(&WorkspaceToken{}).Error; err != nil {
			return err
		}
		for _, b := range bindings {
			InvalidateTokenWorkspaceCache(b.TokenId)
		}
		return tx.Where("id = ?", id).Delete(&Workspace{}).Error
	})
	if err == nil {
		invalidateDisabledOrgTokens(disabled)
	}
	return err
}

// BindTokenToWorkspace attaches a token; rebinding moves it (upsert-ish via
// delete+create inside a transaction to stay cross-DB portable).
func BindTokenToWorkspace(orgId, workspaceId, tokenId int) error {
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("token_id = ?", tokenId).Delete(&WorkspaceToken{}).Error; err != nil {
			return err
		}
		return tx.Create(&WorkspaceToken{
			OrgId:       orgId,
			WorkspaceId: workspaceId,
			TokenId:     tokenId,
			CreatedTime: common.GetTimestamp(),
		}).Error
	})
	if err == nil {
		InvalidateTokenWorkspaceCache(tokenId)
	}
	return err
}

func UnbindTokenFromWorkspace(tokenId int) error {
	err := DB.Where("token_id = ?", tokenId).Delete(&WorkspaceToken{}).Error
	if err == nil {
		InvalidateTokenWorkspaceCache(tokenId)
	}
	return err
}

func ListWorkspaceTokens(workspaceId int) ([]*WorkspaceToken, error) {
	var out []*WorkspaceToken
	err := DB.Where("workspace_id = ?", workspaceId).Find(&out).Error
	return out, err
}
