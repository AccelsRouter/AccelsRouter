package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// An offer is addressed to an existing account. No role or key changes until
// that account accepts; the parent cannot attach an existing distributor.
type SubResellerOffer struct {
	CreatedAt  int64  `json:"created_at" gorm:"autoCreateTime"`
	Id         int    `json:"id" gorm:"primaryKey"`
	ParentId   int    `json:"parent_id" gorm:"index;not null"`
	ParentName string `json:"parent_name" gorm:"-"`
	UserId     int    `json:"user_id" gorm:"index;not null"`
	Name       string `json:"name" gorm:"type:varchar(128)"`
	Percent    int    `json:"percent"`
	ExpiresAt  int64  `json:"expires_at"`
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

func checkPrimary(tx *gorm.DB, parent, actor int) error {
	var p Organization
	if err := lockForUpdate(tx).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0", parent, OrgTypeReseller, OrgStatusActive).First(&p).Error; err != nil {
		return err
	}
	var admin ResellerAdmin
	if err := lockForUpdate(tx).Where("user_id = ? AND reseller_org_id = ?", actor, parent).First(&admin).Error; err != nil || admin.Status == OrgStatusSuspended {
		return ErrDistributor
	}
	return nil
}

func InviteSubReseller(parent, actor, user int, name string, percent int) error {
	name = strings.TrimSpace(name)
	if user <= 0 || user == actor || ValidateOrgName(name) != nil || percent < 1 || percent > 200 {
		return ErrDistributor
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := checkPrimary(tx, parent, actor); err != nil {
			return err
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

func CancelDistributorOffer(parent, actor, id int) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var offer SubResellerOffer
		if err := lockForUpdate(tx).Where("id = ? AND parent_id = ?", id, parent).First(&offer).Error; err != nil {
			return err
		}
		if err := checkPrimary(tx, parent, actor); err != nil {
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
	var opened *Organization
	err := DB.Transaction(func(tx *gorm.DB) error {
		var o SubResellerOffer
		if err := lockForUpdate(tx).Where("id = ? AND user_id = ? AND expires_at > ?", id, user, common.GetTimestamp()).First(&o).Error; err != nil {
			return err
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
		var u User
		if err := tx.Select("id").Where("id = ? AND status = ? AND created_at <= ?", user, common.UserStatusEnabled, o.CreatedAt).First(&u).Error; err != nil {
			return ErrDistributor
		}
		var p Organization
		if err := lockForUpdate(tx).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = 0", o.ParentId, OrgTypeReseller, OrgStatusActive).First(&p).Error; err != nil {
			return err
		}
		org, err := openOrganizationFor(tx, user, o.Name, OrgTypeReseller, "default", "")
		if err != nil {
			return err
		}
		rates, err := MarshalWholesaleRatios(map[string]float64{"*": float64(o.Percent) / 100})
		if err != nil {
			return err
		}
		if err = tx.Model(org).Updates(map[string]any{"parent_reseller_id": p.Id, "wholesale_ratios": rates, "allowed_models": p.AllowedModels}).Error; err != nil {
			return err
		}
		opened = org
		now := common.GetTimestamp()
		if err := tx.Create(&[]OrgAuditLog{
			{OrgId: p.Id, ActorUserId: user, Action: "distributor.created", Target: fmt.Sprintf("org:%d", org.Id), Detail: strconv.Itoa(o.Percent) + "%", CreatedTime: now},
			{OrgId: org.Id, ActorUserId: user, Action: "distributor.joined", Target: fmt.Sprintf("org:%d", p.Id), Detail: strconv.Itoa(o.Percent) + "%", CreatedTime: now},
		}).Error; err != nil {
			return err
		}
		_, err = IncrementUserAuthVersionWithTx(tx, user)
		return err
	})
	if err == nil && opened != nil {
		settleOpenedOrganization(opened)
		if err := PublishUserAuthCache(user); err != nil {
			common.SysError("distributor activation cache refresh failed: " + err.Error())
		}
	}
	return err
}

type SubReseller struct {
	Id          int                `json:"id"`
	Name        string             `json:"name"`
	Status      string             `json:"status"`
	WalletQuota int                `json:"wallet_quota"`
	Rates       map[string]float64 `json:"rates"`
	Sales       int64              `json:"sales"`
	Cost        int64              `json:"cost"`
}

func SubResellers(parent int) ([]SubReseller, error) {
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
	if err := DB.Model(&OrgUsageDaily{}).Select("reseller_org_id, SUM(cost_quota) AS sales, SUM(parent_cost_quota) AS cost").Where("parent_reseller_id = ?", parent).Group("reseller_org_id").Scan(&sums).Error; err != nil {
		return nil, err
	}
	index := map[int]int{}
	for i, s := range sums {
		index[s.ResellerOrgId] = i
	}
	rows := make([]SubReseller, 0, len(orgs))
	for _, o := range orgs {
		r := SubReseller{Id: o.Id, Name: o.Name, Status: o.Status, WalletQuota: o.WalletQuota, Rates: ParseWholesaleRatios(o.WholesaleRatios)}
		if i, ok := index[o.Id]; ok {
			r.Sales, r.Cost = sums[i].Sales, sums[i].Cost
		}
		rows = append(rows, r)
	}
	return rows, nil
}

// All three wallet mutations share a transaction, in upstream-to-customer
// order. Negative deltas refund; actual usage may overrun a reservation.
func ApplyChainQuota(parent, child, customer, parentDelta, childDelta, customerDelta int, reserve bool) (bool, error) {
	if parent <= 0 || child < 0 || customer < 0 || (child == 0 && childDelta != 0) || (customer == 0 && customerDelta != 0) || (reserve && (parentDelta < 0 || childDelta < 0 || customerDelta < 0)) {
		return false, ErrDistributor
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		for _, d := range []struct{ id, amount int }{{parent, parentDelta}, {child, childDelta}, {customer, customerDelta}} {
			if d.id <= 0 {
				continue
			}
			q := tx.Model(&Organization{}).Where("id = ?", d.id)
			if reserve {
				q = q.Where("status = ? AND wallet_quota >= ?", OrgStatusActive, d.amount)
			}
			if d.amount == 0 {
				if reserve {
					var org Organization
					if err := lockForUpdate(q).Select("id").First(&org).Error; err != nil {
						return err
					}
				}
				continue
			}
			res := q.Updates(map[string]any{"wallet_quota": gorm.Expr("wallet_quota - ?", d.amount), "updated_time": common.GetTimestamp()})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDistributor
			}
		}
		return nil
	})
	if reserve && errors.Is(err, ErrDistributor) {
		return false, nil
	}
	return err == nil, err
}

// A prepaid child gets a spending cap like a prepaid customer. The parent
// pays the platform at usage time only, never on issuing this cap.
func GrantSubReseller(parent, child, actor, quota int, request string) error {
	key, err := uuid.Parse(request)
	if err != nil || key == uuid.Nil || quota <= 0 || common.ValidateWalletQuota(quota) != nil {
		return ErrDistributor
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := checkPrimary(tx, parent, actor); err != nil {
			return err
		}
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND type = ? AND status = ? AND parent_reseller_id = ?", child, OrgTypeReseller, OrgStatusActive, parent).First(&org).Error; err != nil {
			return err
		}
		trade := "sub-" + key.String()
		var prior CreditLedger
		res := tx.Where("to_org_id = ? AND trade_no = ?", child, trade).Limit(1).Find(&prior)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected > 0 {
			if prior.Quota == quota && prior.OperatorId == actor && prior.FromOrgId == parent {
				return nil
			}
			return ErrDistributor
		}
		var available int64
		if err := tx.Model(&Organization{}).Where("id = ? AND wallet_quota >= ?", parent, quota).Count(&available).Error; err != nil {
			return err
		}
		if available == 0 {
			return ErrDistributor
		}
		res = tx.Model(&Organization{}).Where("id = ? AND wallet_quota <= ?", child, common.MaxWalletQuota-quota).Updates(map[string]any{"wallet_quota": gorm.Expr("wallet_quota + ?", quota), "updated_time": common.GetTimestamp()})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return ErrDistributor
		}
		if err := insertLedger(tx, parent, child, quota, actor, LedgerTypeAllocate, trade, ""); err != nil {
			return err
		}
		return tx.Create(&OrgAuditLog{OrgId: parent, ActorUserId: actor, Action: "credit.allocate", Target: fmt.Sprintf("org:%d", child), Detail: fmt.Sprintf("quota=%d", quota), CreatedTime: common.GetTimestamp()}).Error
	})
}
