package model

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Separate from invitations to paid organization accounts and sub-distributors.
// An unknown user ID produces the same sender-visible invitation but cannot
// be claimed by a subsequently registered account.
type DistributorTeamInvite struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	OrgId     int    `json:"org_id" gorm:"uniqueIndex:idx_team_recipient;not null"`
	UserId    int    `json:"user_id" gorm:"uniqueIndex:idx_team_recipient;index;not null"`
	OwnerId   int    `json:"-"`
	Eligible  bool   `json:"-"`
	ExpiresAt int64  `json:"expires_at" gorm:"index"`
	OrgName   string `json:"org_name" gorm:"-"`
}

type DistributorTeamAction struct {
	OrgId  int    `json:"org_id"`
	Action string `json:"action"`
	Target int    `json:"target"` // user for invite/remove, invitation for other actions
}

func DistributorTeamInvites(user, sentOrg int) ([]DistributorTeamInvite, error) {
	rows := []DistributorTeamInvite{}
	q := DB.Where("expires_at > ?", common.GetTimestamp())
	if sentOrg > 0 {
		q = q.Where("org_id = ? AND owner_id = ?", sentOrg, user)
	} else {
		q = q.Where("user_id = ? AND eligible = ?", user, true)
	}
	if err := q.Order("id DESC").Find(&rows).Error; err != nil {
		return nil, err
	}
	ids := map[int]struct{}{}
	for _, r := range rows {
		ids[r.OrgId] = struct{}{}
	}
	names := orgNames(ids)
	for i := range rows {
		rows[i].OrgName = names[rows[i].OrgId]
	}
	return rows, nil
}

func ManageDistributorTeam(identity AuthSessionIdentity, req DistributorTeamAction) error {
	actor := identity.UserID
	if req.OrgId <= 0 || req.Target <= 0 || actor <= 0 {
		return ErrDistributor
	}
	if _, pat := ParseAccessTokenSessionID(identity.SessionID); pat {
		return ErrDistributor
	}
	var disabled []Token
	var affected int
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := ValidateAuthSessionWithTx(tx, identity); err != nil {
			return err
		}
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND type = ?", req.OrgId, OrgTypeReseller).First(&org).Error; err != nil {
			return err
		}
		incoming := req.Action == "accept" || req.Action == "decline"
		if !incoming && actor != org.OwnerUserId {
			return ErrDistributor
		}
		if req.Action != "decline" {
			if org.ParentResellerId > 0 && !org.DirectWallet {
				var parent Organization
				if err := lockForUpdate(tx).Select("id").Where("id = ? AND type = ? AND parent_reseller_id = 0 AND status = ?", org.ParentResellerId, OrgTypeReseller, OrgStatusActive).First(&parent).Error; err != nil {
					return err
				}
			}
			if org.Status != OrgStatusActive || org.ParentPaused && !org.DirectWallet {
				return ErrDistributor
			}
			var owner ResellerAdmin
			if err := lockForUpdate(tx).Where("reseller_org_id = ? AND user_id = ? AND status IN ?", org.Id, org.OwnerUserId, []string{"", OrgStatusActive}).First(&owner).Error; err != nil {
				return err
			}
			var u User
			if err := lockForUpdate(tx).Select("id").Where("id = ? AND status = ?", org.OwnerUserId, common.UserStatusEnabled).First(&u).Error; err != nil {
				return err
			}
		}
		now := common.GetTimestamp()
		target := req.Target
		switch req.Action {
		case "invite":
			if target == actor {
				return ErrDistributor
			}
			var count int64
			if err := tx.Model(&User{}).Where("id = ? AND status = ?", target, common.UserStatusEnabled).Where("id NOT IN (?)", tx.Model(&ResellerAdmin{}).Select("user_id")).Count(&count).Error; err != nil {
				return err
			}
			if err := tx.Where("org_id = ? AND user_id = ?", org.Id, target).Delete(&DistributorTeamInvite{}).Error; err != nil {
				return err
			}
			invite := DistributorTeamInvite{OrgId: org.Id, OwnerId: actor, UserId: target, Eligible: count == 1, ExpiresAt: now + distributorOfferTTL}
			if err := tx.Create(&invite).Error; err != nil {
				return err
			}
		case "cancel", "decline", "accept":
			var invite DistributorTeamInvite
			query := lockForUpdate(tx).Where("id = ? AND org_id = ? AND expires_at > ?", target, org.Id, now)
			if incoming {
				query = query.Where("user_id = ? AND eligible = ?", actor, true)
			} else {
				query = query.Where("owner_id = ?", actor)
			}
			if err := query.First(&invite).Error; err != nil {
				return err
			}
			target = invite.UserId
			res := tx.Delete(&invite)
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDistributor
			}
			if req.Action == "accept" {
				if invite.OwnerId != org.OwnerUserId || actor == org.OwnerUserId {
					return ErrDistributor
				}
				// The unique user index also protects simultaneous acceptances.
				if err := tx.Create(&ResellerAdmin{ResellerOrgId: org.Id, UserId: actor, Status: OrgStatusActive, CreatedTime: now}).Error; err != nil {
					return err
				}
				var err error
				disabled, err = disablePersonalTokensTx(tx, actor)
				if err != nil {
					return err
				}
				if err := tx.Where("user_id = ?", actor).Delete(&DistributorTeamInvite{}).Error; err != nil {
					return err
				}
				affected = actor
			}
		case "remove":
			if target == actor {
				return ErrDistributor
			}
			res := tx.Where("user_id = ? AND reseller_org_id = ? AND status IN ?", target, org.Id, []string{"", OrgStatusActive, OrgStatusSuspended}).Delete(&ResellerAdmin{})
			if res.Error != nil {
				return res.Error
			}
			if res.RowsAffected != 1 {
				return ErrDistributor
			}
			if err := tx.Where("org_id = ? AND user_id = ?", org.Id, target).Delete(&DistributorTeamInvite{}).Error; err != nil {
				return err
			}
			var err error
			disabled, err = disableOrgTokens(tx, org.Id, target, 0)
			if err != nil {
				return err
			}
			affected = target
		default:
			return ErrDistributor
		}
		if err := tx.Create(&OrgAuditLog{OrgId: org.Id, ActorUserId: actor, Action: "team." + req.Action, Target: fmt.Sprintf("team-member:%d", target), CreatedTime: now}).Error; err != nil {
			return err
		}
		if affected > 0 {
			_, err := IncrementUserAuthVersionWithTx(tx, affected)
			return err
		}
		return nil
	})
	if err != nil || affected == 0 {
		return err
	}
	InvalidateOrgPayerCache(affected)
	invalidateDisabledOrgTokens(disabled)
	if err := PublishUserAuthCache(affected); err != nil {
		common.SysError("failed to refresh distributor admin authorization cache")
	}
	if _, err := RevokeAllUserSessions(affected, "distributor_team_changed"); err != nil {
		common.SysError("failed to revoke old distributor admin sessions")
	}
	return nil
}
