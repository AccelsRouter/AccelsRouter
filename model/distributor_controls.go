package model

import (
	"fmt"
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"strings"
)

// ChangeDistributorTerms locks the primary before the child. A quote can
// only be accepted by an active administrator of the receiving distributor.
func ChangeDistributorTerms(parent, child, actor int, action string, percent int, version int64, reason string) error {
	reason = strings.TrimSpace(reason)
	if parent <= 0 || child <= 0 || actor <= 0 || len([]rune(reason)) > 200 {
		return ErrDistributor
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		decision := action == "accept" || action == "decline"
		if decision {
			var p Organization
			if err := lockForUpdate(tx).Where("id = ? AND type = ? AND parent_reseller_id = 0 AND status = ?", parent, OrgTypeReseller, OrgStatusActive).First(&p).Error; err != nil {
				return err
			}
			var admin ResellerAdmin
			if err := lockForUpdate(tx).Where("reseller_org_id = ? AND user_id = ?", child, actor).First(&admin).Error; err != nil {
				return err
			}
			if admin.Status == OrgStatusSuspended {
				return ErrDistributor
			}
		} else {
			p, err := lockPrimaryDistributor(tx, parent, actor)
			if err != nil {
				return err
			}
			if !p.ManageChildren {
				return ErrDistributor
			}
		}
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND parent_reseller_id = ? AND type = ? AND config_version = ?", child, parent, OrgTypeReseller, version).First(&org).Error; err != nil {
			return err
		}
		updates := map[string]any{"config_version": gorm.Expr("config_version + 1"), "updated_time": common.GetTimestamp()}
		detail := reason
		switch action {
		case "pause", "resume":
			if reason == "" || org.ParentPaused == (action == "pause") {
				return ErrDistributor
			}
			updates["parent_paused"] = action == "pause"
		case "price", "accept", "decline":
			if org.Status != OrgStatusActive || org.ParentPaused || percent < 1 || percent > 200 {
				return ErrDistributor
			}
			if decision && org.PendingPercent != percent {
				return ErrDistributor
			}
			rates := ParseWholesaleRatios(org.WholesaleRatios)
			old := rates["*"]
			if old <= 0 {
				old = 1
			}
			detail = fmt.Sprintf("previous=%g proposed=%d%%", old, percent)
			updates["pending_percent"] = 0
			next := float64(percent) / 100
			if action == "price" && next > old {
				updates["pending_percent"] = percent
			} else if action != "decline" {
				rates["*"] = next
				stored, err := MarshalWholesaleRatios(rates)
				if err != nil {
					return err
				}
				updates["wholesale_ratios"] = stored
			}
		default:
			return ErrDistributor
		}
		result := tx.Model(&Organization{}).Where("id = ? AND config_version = ?", child, version).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDistributor
		}
		return tx.Create(&[]OrgAuditLog{
			{OrgId: parent, ActorUserId: actor, Action: "distributor." + action, Target: fmt.Sprintf("org:%d", child), Detail: detail, CreatedTime: common.GetTimestamp()},
			{OrgId: child, ActorUserId: actor, Action: "distributor." + action, Target: fmt.Sprintf("org:%d", parent), Detail: detail, CreatedTime: common.GetTimestamp()},
		}).Error
	})
	if err == nil {
		InvalidateOrgPayerCacheForOrg(child)
	}
	return err
}

func UpdateOrganizationVersion(id int, version *int64, fields map[string]any) error {
	fields["updated_time"] = common.GetTimestamp()
	fields["config_version"] = gorm.Expr("config_version + 1")
	q := DB.Model(&Organization{}).Where("id = ?", id)
	if version != nil {
		q = q.Where("config_version = ?", *version)
	}
	result := q.Updates(fields)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return common.NewMessage("Settings changed. Reload before saving.")
	}
	return nil
}
