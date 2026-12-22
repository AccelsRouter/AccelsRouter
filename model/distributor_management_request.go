package model

import (
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// Permission requests share the admin review inbox, but refer to an existing
// organization from submission onward. They never use onboarding auto-approval.
func LatestManagementRequest(orgID int) (*OrgApplication, error) {
	var app OrgApplication
	err := DB.Where("org_id = ? AND type = ?", orgID, OrgApplicationManageChildren).Order("id DESC").First(&app).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &app, err
}

func RequestDistributorManagement(orgID, actor int, reason string) error {
	reason = strings.TrimSpace(reason)
	if actor <= 0 || utf8.RuneCountInString(reason) > 255 {
		return ErrDistributor
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		org, err := lockPrimaryDistributor(tx, orgID, actor)
		if err != nil {
			return err
		}
		if org.ManageChildren {
			return ErrDistributor
		}
		var pending int64
		if err := tx.Model(&OrgApplication{}).Where("org_id = ? AND type = ? AND status = ?", orgID, OrgApplicationManageChildren, OrgApplicationPending).Count(&pending).Error; err != nil {
			return err
		}
		if pending != 0 {
			return ErrDistributor
		}
		return tx.Create(&OrgApplication{OrgId: orgID, UserId: actor, OrgName: org.Name, Type: OrgApplicationManageChildren, Status: OrgApplicationPending, Remark: reason, CreatedTime: common.GetTimestamp()}).Error
	})
}

// ReviewDistributorManagement is invoked only by the platform admin route.
// Revalidate the applicant and organization at approval; record the decision
// and grant the capability in one transaction. A prior decision cannot replay.
func ReviewDistributorManagement(id, reviewer int, approve bool, note string) error {
	note = strings.TrimSpace(note)
	if reviewer <= 0 || utf8.RuneCountInString(note) > 255 {
		return ErrDistributor
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var app OrgApplication
		if err := tx.Where("id = ? AND type = ? AND status = ?", id, OrgApplicationManageChildren, OrgApplicationPending).First(&app).Error; err != nil {
			return err
		}
		if app.UserId == reviewer {
			return ErrDistributor
		}
		status := OrgApplicationRejected
		now := common.GetTimestamp()
		if approve {
			org, err := lockPrimaryDistributor(tx, app.OrgId, app.UserId)
			if err != nil {
				return err
			}
			if org.ManageChildren {
				return ErrDistributor
			}
			if err := tx.Model(org).Updates(map[string]any{"manage_children": true, "config_version": gorm.Expr("config_version + 1"), "updated_time": now}).Error; err != nil {
				return err
			}
			status = OrgApplicationApproved
		}
		decision := tx.Model(&OrgApplication{}).Where("id = ? AND status = ?", id, OrgApplicationPending).Updates(map[string]any{"status": status, "reviewer_id": reviewer, "review_note": note, "processed_at": now})
		if decision.Error != nil {
			return decision.Error
		}
		if decision.RowsAffected != 1 {
			return ErrDistributor
		}
		return nil
	})
}
