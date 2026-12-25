package model

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Backfill existing rows when adding NOT NULL flags. GORM owns the final
// column definitions, with no business defaults on its boolean fields.
func migrateDistributorFlags(db *gorm.DB) error {
	if !db.Migrator().HasTable(&Organization{}) {
		return nil
	}
	for _, name := range []string{"parent_paused", "manage_children", "direct_wallet", "platform_wallet"} {
		if db.Migrator().HasColumn(&Organization{}, name) {
			continue
		}
		if err := db.Exec("ALTER TABLE organizations ADD COLUMN " + name + " BOOLEAN NOT NULL DEFAULT " + commonFalseVal).Error; err != nil {
			return err
		}
	}
	return nil
}

// Existing users accept their offers; a new account may be opened through an
// email-bound single-use invitation, atomically with its secondary organization.
type SubResellerOffer struct {
	CreatedAt  int64   `json:"created_at" gorm:"autoCreateTime"`
	Id         int     `json:"id" gorm:"primaryKey"`
	ParentId   int     `json:"parent_id" gorm:"index;not null"`
	ParentName string  `json:"parent_name" gorm:"-"`
	UserId     int     `json:"user_id" gorm:"index;not null"`
	Email      string  `json:"email,omitempty" gorm:"type:varchar(128);index"`
	CodeHash   *string `json:"-" gorm:"type:char(64);uniqueIndex"`
	Name       string  `json:"name" gorm:"type:varchar(128)"`
	Percent    int     `json:"percent"`
	ExpiresAt  int64   `json:"expires_at"`
}

const distributorOfferTTL = 7 * 86400

var ErrDistributor = errors.New("Distributor operation unavailable")

// A platform-configured child route takes precedence over the inherited route.
func DistributorRouteID(id, parent int) int {
	if parent > 0 {
		if cfg := GetResellerRoutingCached(id); cfg == nil || len(cfg.ChannelIdList) == 0 {
			return parent
		}
	}
	return id
}

func lockPrimaryDistributor(tx *gorm.DB, parent, actor int) (*Organization, error) {
	var p Organization
	if err := lockForUpdate(tx).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0", parent, OrgTypeReseller, OrgStatusActive).First(&p).Error; err != nil {
		return nil, err
	}
	var admin ResellerAdmin
	if err := lockForUpdate(tx).Where("user_id = ? AND reseller_org_id = ?", actor, parent).First(&admin).Error; err != nil {
		return nil, err
	}
	if admin.Status == OrgStatusSuspended {
		return nil, ErrDistributor
	}
	return &p, nil
}

func InviteSubReseller(parent, actor, user int, name string, percent int) error {
	name = strings.TrimSpace(name)
	if user <= 0 || user == actor || ValidateOrgName(name) != nil || percent < 0 || percent > 200 {
		return ErrDistributor
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		primary, err := lockPrimaryDistributor(tx, parent, actor)
		if err != nil {
			return err
		}
		// Managing children is the permission itself; a quoted invitation must
		// not bypass it just because it carries a price.
		if !primary.ManageChildren {
			return ErrDistributor
		}
		now := common.GetTimestamp()
		var n int64
		if err := tx.Model(&SubResellerOffer{}).Where("parent_id = ? AND user_id = ? AND expires_at > ?", parent, user, now).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return ErrDistributor
		}
		// Do not disclose whether a target account exists. A subsequently
		// registered user cannot claim an offer created before their account.
		if taken, err := orgNameTaken(tx, name, 0); err != nil || taken {
			return ErrDistributor
		}
		return tx.Create(&SubResellerOffer{ParentId: parent, UserId: user, Name: name, Percent: percent, ExpiresAt: now + distributorOfferTTL}).Error
	})
}

func InviteSubResellerByEmail(parent, actor int, email, name string, percent int) (*SubResellerOffer, string, error) {
	email, name = NormalizeEmail(email), strings.TrimSpace(name)
	address, err := mail.ParseAddress(email)
	if err != nil || address.Address != email || len(email) > 50 || ValidateOrgName(name) != nil || percent < 0 || percent > 200 {
		return nil, "", ErrDistributor
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, "", err
	}
	code := hex.EncodeToString(secret)
	digest := sha256.Sum256([]byte(code))
	hash := hex.EncodeToString(digest[:])
	var offer *SubResellerOffer
	err = DB.Transaction(func(tx *gorm.DB) error {
		primary, err := lockPrimaryDistributor(tx, parent, actor)
		if err != nil {
			return err
		}
		if !primary.ManageChildren {
			return ErrDistributor
		}
		now := common.GetTimestamp()
		var pending int64
		if err := tx.Model(&SubResellerOffer{}).Where("parent_id = ? AND email = ? AND expires_at > ?", parent, email, now).Count(&pending).Error; err != nil {
			return err
		}
		if pending > 0 {
			return ErrDistributor
		}
		if taken, err := orgNameTaken(tx, name, 0); err != nil || taken {
			return ErrDistributor
		}
		offer = &SubResellerOffer{ParentId: parent, Email: email, CodeHash: &hash, Name: name, Percent: percent, ExpiresAt: now + distributorOfferTTL}
		return tx.Create(offer).Error
	})
	if err != nil {
		return nil, "", err
	}
	return offer, code, nil
}

// The raw secret is never stored, returned in offer lists, or written to an audit log.
func EmailDistributorOffer(code string) (*SubResellerOffer, error) {
	if len(code) != 64 {
		return nil, ErrDistributor
	}
	if _, err := hex.DecodeString(code); err != nil {
		return nil, ErrDistributor
	}
	digest := sha256.Sum256([]byte(code))
	hash := hex.EncodeToString(digest[:])
	var offer SubResellerOffer
	if err := DB.Where("code_hash = ? AND email <> '' AND expires_at > ?", hash, common.GetTimestamp()).First(&offer).Error; err != nil {
		return nil, ErrDistributor
	}
	var parent Organization
	if err := DB.Select("name").Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0", offer.ParentId, OrgTypeReseller, OrgStatusActive).First(&parent).Error; err != nil {
		return nil, ErrDistributor
	}
	offer.ParentName = parent.Name
	return &offer, nil
}

// An existing account must authenticate as the invited address, then accept.
func ResolveEmailDistributorOffer(code string, user int) error {
	offer, err := EmailDistributorOffer(code)
	if err != nil {
		return err
	}
	return resolveSubResellerOffer(offer.Id, user, true, offer.CodeHash)
}

func CancelDistributorOffer(parent, actor, id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var offer SubResellerOffer
		if err := lockForUpdate(tx).Where("id = ? AND parent_id = ?", id, parent).First(&offer).Error; err != nil {
			return err
		}
		if _, err := lockPrimaryDistributor(tx, parent, actor); err != nil {
			return err
		}
		res := tx.Delete(&offer)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDistributor
		}
		return nil
	})
}

func PendingDistributorOffers(parent int) ([]SubResellerOffer, error) {
	var offers []SubResellerOffer
	err := DB.Where("parent_id = ? AND expires_at > ?", parent, common.GetTimestamp()).Order("id DESC").Find(&offers).Error
	return offers, err
}

func DistributorOffers(user int) ([]SubResellerOffer, error) {
	var offers []SubResellerOffer
	if err := DB.Where("user_id = ? AND expires_at > ? AND created_at >= (?)", user, common.GetTimestamp(), DB.Model(&User{}).Select("created_at").Where("id = ?", user)).Order("id DESC").Find(&offers).Error; err != nil {
		return nil, err
	}
	ids := map[int]struct{}{}
	for _, o := range offers {
		ids[o.ParentId] = struct{}{}
	}
	names := orgNames(ids)
	for i := range offers {
		offers[i].ParentName = names[offers[i].ParentId]
	}
	return offers, nil
}

func ResolveSubResellerOffer(id, user int, accept bool) error {
	return resolveSubResellerOffer(id, user, accept, nil)
}

func resolveSubResellerOffer(id, user int, accept bool, emailCodeHash *string) error {
	var opened *Organization
	err := DB.Transaction(func(tx *gorm.DB) error {
		var o SubResellerOffer
		if err := lockForUpdate(tx).Where("id = ? AND expires_at > ?", id, common.GetTimestamp()).First(&o).Error; err != nil {
			return err
		}
		var u User
		if err := tx.Select("id", "email").Where("id = ? AND status = ? AND created_at <= ?", user, common.UserStatusEnabled, o.CreatedAt).First(&u).Error; err != nil {
			return err
		}
		if emailCodeHash == nil {
			if o.UserId != user || o.CodeHash != nil {
				return ErrDistributor
			}
		} else if o.UserId != 0 || o.CodeHash == nil || *o.CodeHash != *emailCodeHash || NormalizeEmail(u.Email) != o.Email {
			return ErrDistributor
		}
		res := tx.Delete(&o)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDistributor
		}
		if !accept {
			return nil
		}
		org, err := activateSubResellerOffer(tx, &o, user)
		if err != nil {
			return err
		}
		opened = org
		return nil
	})
	if err == nil && opened != nil {
		settleOpenedOrganization(opened)
		if _, err := RevokeAllUserSessions(user, "distributor_activated"); err != nil {
			common.SysError("distributor session revocation failed: " + err.Error())
		}
		if err := PublishUserAuthCache(user); err != nil {
			common.SysError("distributor activation cache refresh failed: " + err.Error())
		}
	}
	return err
}

func activateSubResellerOffer(tx *gorm.DB, o *SubResellerOffer, user int) (*Organization, error) {
	var p Organization
	if err := lockForUpdate(tx).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0", o.ParentId, OrgTypeReseller, OrgStatusActive).First(&p).Error; err != nil {
		return nil, err
	}
	// A pending offer cannot outlive the inviter's permission: the primary may
	// have lost managing children after the invitation was sent.
	if !p.ManageChildren {
		return nil, ErrDistributor
	}
	if o.Percent > 0 {
		if err := validateOfferCatalog(tx, &p, o.Percent); err != nil {
			return nil, err
		}
	}
	org, err := openOrganizationFor(tx, user, o.Name, OrgTypeReseller, "default", "")
	if err != nil {
		return nil, err
	}
	rate := 1.0
	scope := OrgModelScopeQuoted
	allowed := "[]"
	detail := "awaiting_model_prices"
	if o.Percent > 0 {
		rate = float64(o.Percent) / 100
		scope = "inherit"
		allowed = ""
		detail = strconv.Itoa(o.Percent) + "%"
	}
	rates, err := MarshalWholesaleRatios(map[string]float64{"*": rate})
	if err != nil {
		return nil, err
	}
	if err = tx.Model(org).Updates(map[string]any{"parent_reseller_id": p.Id, "wholesale_ratios": rates, "model_scope": scope, "allowed_models": allowed}).Error; err != nil {
		return nil, err
	}
	now := common.GetTimestamp()
	if err := tx.Create(&[]OrgAuditLog{
		{OrgId: p.Id, ActorUserId: user, Action: "distributor.created", Target: fmt.Sprintf("org:%d", org.Id), Detail: detail, CreatedTime: now},
		{OrgId: org.Id, ActorUserId: user, Action: "distributor.joined", Target: fmt.Sprintf("org:%d", p.Id), Detail: detail, CreatedTime: now},
	}).Error; err != nil {
		return nil, err
	}
	if _, err := IncrementUserAuthVersionWithTx(tx, user); err != nil {
		return nil, err
	}
	return org, nil
}

// Registration and acceptance commit together; invalid, expired or replayed
// invites cannot leave a newly created account behind without its reseller.
func RegisterInvitedSubReseller(user *User, inviterID int, code string) error {
	if user == nil || user.Email == "" || len(code) != 64 {
		return ErrDistributor
	}
	if _, err := hex.DecodeString(code); err != nil {
		return ErrDistributor
	}
	digest := sha256.Sum256([]byte(code))
	hash := hex.EncodeToString(digest[:])
	var opened *Organization
	err := DB.Transaction(func(tx *gorm.DB) error {
		var offer SubResellerOffer
		if err := lockForUpdate(tx).Where("code_hash = ? AND expires_at > ?", hash, common.GetTimestamp()).First(&offer).Error; err != nil {
			return ErrDistributor
		}
		if offer.Email == "" || NormalizeEmail(user.Email) != offer.Email || offer.UserId != 0 {
			return ErrDistributor
		}
		if err := user.InsertWithTx(tx, inviterID); err != nil {
			return err
		}
		res := tx.Where("id = ? AND code_hash = ? AND expires_at > ?", offer.Id, hash, common.GetTimestamp()).Delete(&offer)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDistributor
		}
		org, err := activateSubResellerOffer(tx, &offer, user.Id)
		opened = org
		return err
	})
	if err != nil {
		return err
	}
	user.FinishInsert(inviterID)
	settleOpenedOrganization(opened)
	if err := PublishUserAuthCache(user.Id); err != nil {
		common.SysError("distributor registration cache refresh failed: " + err.Error())
	}
	return nil
}

// Use the locked parent's current terms and the transaction's route data,
// never a cached catalog captured when the invitation was sent.
func validateOfferCatalog(tx *gorm.DB, parent *Organization, percent int) error {
	var route ResellerRouting
	if setting.ResellerRoutingEnabled {
		if err := lockForUpdate(tx).Where("reseller_org_id = ?", parent.Id).Limit(1).Find(&route).Error; err != nil {
			return err
		}
		route.parseColumns()
	}
	names, err := distributorCatalog(tx, &route, "default", true)
	if err != nil {
		return err
	}
	costs, allowed := ParseWholesaleRatios(parent.WholesaleRatios), parent.AllowedModelSet()
	for _, name := range names {
		if ModelAllowedBy(allowed, name, ratio_setting.FormatMatchingModelName(name)) && float64(percent)/100 >= WholesaleRatioFor(name, costs) {
			return nil
		}
	}
	return ErrDistributor
}

func (o *Organization) SpendingBalance() int {
	if o.DirectWallet {
		return o.DirectQuota
	}
	if o.PlatformWallet {
		return o.PlatformQuota
	}
	return o.WalletQuota
}

type SubReseller struct {
	DirectWallet   bool                `json:"direct_wallet"`
	Organization   Organization        `json:"-" gorm:"-"`
	Sources        map[string][]string `json:"sources"`
	Catalog        []string            `json:"catalog"`
	ParentPaused   bool                `json:"parent_paused"`
	PendingModels  map[string]int      `json:"pending_models"`
	PendingPercent int                 `json:"pending_percent"`
	ConfigVersion  int64               `json:"config_version"`
	Id             int                 `json:"id"`
	Name           string              `json:"name"`
	Status         string              `json:"status"`
	WalletQuota    int                 `json:"wallet_quota"`
	Rates          map[string]float64  `json:"rates"`
	PricingByModel bool                `json:"pricing_by_model"`
	QuotedModels   []string            `json:"quoted_models"`
	AwaitingPrices bool                `json:"awaiting_prices"`
	Sales          int64               `json:"sales"`
	Cost           int64               `json:"cost"`
}

func SubResellers(parent int) ([]SubReseller, error) { return SubResellersSince(parent, 0) }
func SubResellersSince(parent int, since int64) ([]SubReseller, error) {
	if parent <= 0 {
		return nil, ErrDistributor
	}
	var orgs []Organization
	if err := DB.Where("parent_reseller_id = ? AND type = ?", parent, OrgTypeReseller).Order("id DESC").Find(&orgs).Error; err != nil {
		return nil, err
	}
	var sums []struct {
		ResellerOrgId int
		Sales, Cost   int64
	}
	if err := DB.Model(&OrgUsageDaily{}).Select("reseller_org_id, SUM(cost_quota) AS sales, SUM(parent_cost_quota) AS cost").Where("parent_reseller_id = ? AND day_bucket >= ?", parent, since).Group("reseller_org_id").Scan(&sums).Error; err != nil {
		return nil, err
	}
	index := map[int]int{}
	for i, s := range sums {
		index[s.ResellerOrgId] = i
	}
	rows := make([]SubReseller, 0, len(orgs))
	for _, o := range orgs {
		r := SubReseller{DirectWallet: o.DirectWallet, Organization: o, PendingModels: o.PendingModelRates(), ParentPaused: o.ParentPaused, PendingPercent: o.PendingPercent, ConfigVersion: o.ConfigVersion, Id: o.Id, Name: o.Name, Status: o.Status, WalletQuota: o.WalletQuota, Rates: ParseWholesaleRatios(o.WholesaleRatios), PricingByModel: o.ModelScope == OrgModelScopeQuoted}
		if r.PricingByModel {
			r.QuotedModels = o.AllowedModelList()
			r.AwaitingPrices = len(r.QuotedModels) == 0
		}
		if i, ok := index[o.Id]; ok {
			r.Sales, r.Cost = sums[i].Sales, sums[i].Cost
		}
		rows = append(rows, r)
	}
	return rows, nil
}

type WalletDelta struct {
	OrgID  int
	Amount int
}

// ApplyChainQuota locks wallets in the same order as TransferOrgCredit.
// A declined reservation returns the affected organization after rollback.
// Settlement records actual usage even when it exceeds the reservation.
func ApplyChainQuota(reserve bool, deltas ...WalletDelta) (int, error) {
	return ApplyDistributorQuota(reserve, 0, deltas...)
}

// DistributorAccounts identifies the non-default wallet in a chain.
// The zero value preserves legacy holds and secondary allowances.
type DistributorAccounts struct{ DirectID, PlatformID int }

func (a DistributorAccounts) Apply(reserve bool, deltas ...WalletDelta) (int, error) {
	return a.applyDistributorQuota(reserve, false, nil, deltas)
}
func (a DistributorAccounts) Check(deltas ...WalletDelta) (int, error) {
	return a.applyDistributorQuota(true, true, nil, deltas)
}
func (a DistributorAccounts) Reprice(budget RepriceBudget, deltas ...WalletDelta) (int, error) {
	return a.applyDistributorQuota(true, false, &budget, deltas)
}

func ApplyDistributorQuota(reserve bool, directID int, deltas ...WalletDelta) (failedOrgID int, err error) {
	return DistributorAccounts{DirectID: directID}.Apply(reserve, deltas...)
}

// CheckDistributorBalances checks a positive spendable balance without
// writing a debit. A rounded zero delta on an existing hold is not a new call.
func CheckDistributorBalances(directID int, deltas ...WalletDelta) (int, error) {
	return DistributorAccounts{DirectID: directID}.Check(deltas...)
}

// A route change replaces an existing reservation. Wallet refunds, extra
// debits and the reseller's own key budget adjustment commit together.
var ErrRepriceMember = errors.New("member budget unavailable")
var ErrRepriceWorkspace = errors.New("workspace budget unavailable")

type RepriceBudget struct {
	Period                            BudgetPeriod
	OrgID, UserID, WorkspaceID, Delta int
}

// Only the original counter can be adjusted. A newer counter means the
// reservation month has closed, so leave it untouched and settle the wallets.
func (b RepriceBudget) reprice(tx *gorm.DB) error {
	period := b.Period
	if period == "" {
		period = CurrentBudgetPeriod()
	}
	member := tx.Model(&OrgAccount{}).Where("org_id = ? AND user_id = ?", b.OrgID, b.UserID)
	if err := b.adjustCounter(member, period, false); err != nil {
		return err
	}
	if b.WorkspaceID == 0 {
		return nil
	}
	return b.adjustCounter(tx.Model(&Workspace{}).Where("id = ?", b.WorkspaceID), period, true)
}

func (b RepriceBudget) adjustCounter(q *gorm.DB, period BudgetPeriod, workspace bool) error {
	var row struct {
		PeriodKey string
		Status    string
	}
	fields := []string{"period_key"}
	denied := ErrRepriceMember
	if workspace {
		fields = append(fields, "status")
		denied = ErrRepriceWorkspace
	}
	found := lockForUpdate(q.Session(&gorm.Session{})).Select(fields).Limit(1).Find(&row)
	if found.Error != nil {
		return found.Error
	}
	if found.RowsAffected == 0 {
		if workspace {
			return denied
		}
		return nil // Key-level billing allows non-member token owners.
	}
	if workspace && row.Status == OrgStatusSuspended {
		return denied
	}
	if row.PeriodKey > string(period) {
		return nil
	}
	if row.PeriodKey < string(period) {
		if b.Delta <= 0 {
			return nil
		}
		q = q.Where("period_key = ?", row.PeriodKey).Where("monthly_budget = 0 OR ? <= monthly_budget", b.Delta)
		result := q.Updates(map[string]any{"period_key": string(period), "period_spend": b.Delta})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return denied
		}
		return nil
	}
	q = q.Where("period_key = ?", period)
	if b.Delta > 0 {
		q = q.Where("monthly_budget = 0 OR period_spend + ? <= monthly_budget", b.Delta)
	}
	result := q.Update("period_spend", gorm.Expr("CASE WHEN period_spend + ? < 0 THEN 0 ELSE period_spend + ? END", b.Delta, b.Delta))
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return denied
	}
	return nil
}

func RepriceDistributorQuota(directID int, budget RepriceBudget, deltas ...WalletDelta) (int, error) {
	return DistributorAccounts{DirectID: directID}.Reprice(budget, deltas...)
}
func (a DistributorAccounts) applyDistributorQuota(reserve bool, checkOnly bool, budget *RepriceBudget, deltas []WalletDelta) (failedOrgID int, err error) {
	slices.SortFunc(deltas, func(a, b WalletDelta) int { return cmp.Compare(a.OrgID, b.OrgID) })
	err = DB.Transaction(func(tx *gorm.DB) error {
		for i, d := range deltas {
			if d.OrgID <= 0 || (i > 0 && deltas[i-1].OrgID == d.OrgID) || (reserve && budget == nil && d.Amount < 0) {
				return ErrDistributor
			}
			if !reserve && d.Amount == 0 {
				continue
			}
			q := tx.Model(&Organization{}).Where("id = ?", d.OrgID)
			required := d.Amount
			if checkOnly {
				required = 1
			}
			column := "wallet_quota"
			if d.OrgID == a.PlatformID {
				column = "platform_quota"
				q = q.Where("type = ? AND parent_reseller_id = 0", OrgTypeReseller)
				if reserve {
					q = q.Where("status = ? AND platform_wallet = ? AND direct_wallet = ? AND platform_quota >= ?", OrgStatusActive, true, false, required)
				}
			} else if d.OrgID == a.DirectID {
				column = "direct_quota"
				q = q.Where("type = ?", OrgTypeReseller)
				if reserve {
					q = q.Where("status = ? AND direct_wallet = ? AND direct_quota >= ?", OrgStatusActive, true, required)
				}
			} else if reserve {
				q = q.Where("status = ? AND parent_paused = ? AND direct_wallet = ? AND platform_wallet = ? AND wallet_quota >= ?", OrgStatusActive, false, false, false, required)
			}
			var result *gorm.DB
			if d.Amount == 0 {
				var org Organization
				result = lockForUpdate(q).Select("id").Limit(1).Find(&org)
			} else {
				result = q.Updates(map[string]any{column: gorm.Expr(column+" - ?", d.Amount), "updated_time": common.GetTimestamp()})
			}
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				failedOrgID = d.OrgID
				return ErrDistributor
			}
		}
		if budget != nil && budget.Delta != 0 {
			return budget.reprice(tx)
		}
		return nil
	})
	if reserve && failedOrgID > 0 && errors.Is(err, ErrDistributor) {
		return failedOrgID, nil
	}
	return 0, err
}

// A prepaid child gets a spending cap like a prepaid customer. The parent
// pays the platform at usage time only, never on issuing this cap.
func GrantSubReseller(parent, child, actor, quota int, request string) error {
	return ChangeChildCredit(parent, child, actor, quota, request, false, "")
}
func ChangeChildCredit(parent, child, actor, quota int, request string, reclaim bool, reason string) error {
	reason = strings.TrimSpace(reason)
	if reclaim && (reason == "" || len([]rune(reason)) > 200) {
		return ErrDistributor
	}
	key, err := uuid.Parse(request)
	if err != nil || key == uuid.Nil || quota <= 0 || common.ValidateWalletQuota(quota) != nil {
		return ErrDistributor
	}
	err = DB.Transaction(func(tx *gorm.DB) error {
		primary, err := lockPrimaryDistributor(tx, parent, actor)
		if err != nil {
			return err
		}
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND type = ? AND parent_reseller_id = ?", child, OrgTypeReseller, parent).First(&org).Error; err != nil {
			return err
		}
		trade := "sub-" + key.String()
		from, to, kind, delta := parent, child, LedgerTypeAllocate, quota
		if reclaim {
			from, to, kind, delta = child, parent, LedgerTypeRevoke, -quota
		}
		var prior CreditLedger
		res := tx.Where("trade_no = ?", trade).Limit(1).Find(&prior)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			if prior.Quota == quota && prior.OperatorId == actor && prior.FromOrgId == from && prior.ToOrgId == to && prior.Type == kind && prior.Remark == reason {
				return nil
			}
			return ErrDistributor
		}
		if reclaim {
			if !primary.ManageChildren || quota > org.WalletQuota {
				return ErrDistributor
			}
		} else if org.Status != OrgStatusActive || org.ParentPaused || org.DirectWallet || org.DirectQuota != 0 || quota > primary.SpendingBalance() {
			return ErrDistributor
		}
		q := tx.Model(&Organization{}).Where("id = ?", child)
		if reclaim {
			q = q.Where("wallet_quota >= ?", quota)
		} else {
			q = q.Where("wallet_quota <= ?", common.MaxWalletQuota-quota)
		}
		updates := map[string]any{"wallet_quota": gorm.Expr("wallet_quota + ?", delta), "updated_time": common.GetTimestamp()}
		res = q.Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDistributor
		}
		if err := insertLedger(tx, from, to, quota, actor, kind, trade, reason); err != nil {
			return err
		}
		return tx.Create(&OrgAuditLog{OrgId: parent, ActorUserId: actor, Action: "credit." + kind, Target: fmt.Sprintf("org:%d", child), Detail: fmt.Sprintf("quota=%d request=%s %s", quota, trade, reason), CreatedTime: common.GetTimestamp()}).Error
	})
	if err == nil {
		InvalidateOrgPayerCacheForOrg(child)
	}
	return err
}

// PurchaseDistributorCredit debits the administrator once per wallet/request.
// Both tiers buy at par. The parent never participates in the debit.
func PurchaseDistributorCredit(parent, child, actor, quota int, request string) (bool, error) {
	key, err := uuid.Parse(request)
	if err != nil || key == uuid.Nil || quota <= 0 || common.ValidateWalletQuota(quota) != nil || parent < 0 || child <= 0 || actor <= 0 {
		return false, ErrDistributor
	}
	trade := "rspur-" + strconv.Itoa(child) + "-" + key.String()
	applied := false
	err = DB.Transaction(func(tx *gorm.DB) error {
		var o Organization
		var admin ResellerAdmin
		if err := lockForUpdate(tx).Where("reseller_org_id = ? AND user_id = ?", child, actor).First(&admin).Error; err != nil {
			return err
		}
		if admin.Status == OrgStatusSuspended {
			return ErrDistributor
		}
		if err := lockForUpdate(tx).Where("id = ? AND type = ? AND parent_reseller_id = ? AND status = ?", child, OrgTypeReseller, parent, OrgStatusActive).First(&o).Error; err != nil {
			return err
		}
		var prior CreditLedger
		r := tx.Where("trade_no = ? AND to_org_id = ?", trade, child).Limit(1).Find(&prior)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected > 0 {
			if prior.OperatorId == actor && prior.Quota == quota && prior.FromOrgId == 0 && prior.Type == LedgerTypePurchase {
				return nil
			}
			return ErrDistributor
		}
		if o.WalletQuota != 0 || o.PlatformQuota != 0 || (!o.DirectWallet && o.DirectQuota != 0) {
			return ErrDistributor
		}
		if o.DirectQuota > common.MaxWalletQuota-quota {
			return ErrTopUpQuotaLimitExceeded
		}
		debit := tx.Model(&User{}).Where("id = ? AND quota >= ?", actor, quota).Update("quota", gorm.Expr("quota - ?", quota))
		if debit.Error != nil {
			return debit.Error
		}
		if debit.RowsAffected != 1 {
			return ErrDistributor
		}
		if err := tx.Model(&o).Updates(map[string]any{"direct_wallet": true, "platform_wallet": false, "direct_quota": o.DirectQuota + quota, "config_version": gorm.Expr("config_version + 1"), "updated_time": common.GetTimestamp()}).Error; err != nil {
			return err
		}
		if err := insertLedger(tx, 0, child, quota, actor, LedgerTypePurchase, trade, "distributor wallet purchase"); err != nil {
			return err
		}
		applied = true
		return nil
	})
	if err != nil {
		return false, err
	}
	if applied {
		InvalidateOrgPayerCacheForOrg(child)
		if err := cacheDecrUserQuota(actor, int64(quota)); err != nil {
			common.SysLog("distributor purchase: " + err.Error())
		}
	}
	return applied, nil
}

// ClassifyLegacyWallet transfers the exact reviewed balance without booking
// another payment. A concurrent debit invalidates the administrator's review.
func ClassifyLegacyWallet(id, actor, expected int, source, reason string) error {
	reason = strings.TrimSpace(reason)
	if actor <= 0 || expected == 0 || reason == "" || len([]rune(reason)) > 200 || (source != DistributorDirect && source != DistributorGrant) {
		return ErrDistributor
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND type = ? AND parent_reseller_id = 0", id, OrgTypeReseller).First(&org).Error; err != nil {
			return err
		}
		if org.WalletQuota != expected || org.DirectQuota != 0 || org.PlatformQuota != 0 {
			return ErrDistributor
		}
		column := "direct_quota"
		if source == DistributorGrant {
			column = "platform_quota"
		}
		if err := tx.Model(&org).Updates(map[string]any{"wallet_quota": 0, column: expected, "direct_wallet": source == DistributorDirect, "platform_wallet": source == DistributorGrant, "config_version": gorm.Expr("config_version + 1"), "updated_time": common.GetTimestamp()}).Error; err != nil {
			return err
		}
		return tx.Create(&OrgAuditLog{OrgId: id, ActorUserId: actor, Action: "wallet.classify", Target: source, Detail: fmt.Sprintf("quota=%d %s", expected, reason), CreatedTime: common.GetTimestamp()}).Error
	})
	if err == nil {
		InvalidateOrgPayerCacheForOrg(id)
	}
	return err
}

func (o *Organization) DistributorFundingSource() string {
	if o.DirectWallet {
		return DistributorDirect
	}
	if o.ParentResellerId > 0 || o.PlatformWallet {
		return DistributorGrant
	}
	if o.WalletQuota != 0 {
		return DistributorLegacy
	}
	return ""
}
func (o *Organization) GrantBalance() int {
	if o.ParentResellerId > 0 {
		return o.WalletQuota
	}
	return o.PlatformQuota
}
