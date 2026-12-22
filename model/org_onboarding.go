// Fork-only self-service onboarding for the organization system: users apply
// to open their OWN org (they become owner — no effect on anyone else), and
// orgs grow by INVITING existing users who accept (consent-gated), closing the
// M1 conscription hole while removing the admin's manual create+attach step.
//
// The two org types are decoupled: each has its own auto-approve policy
// (OrgEnterpriseAutoApprove / OrgResellerAutoApprove options), so enterprise
// can be instant while reseller stays gated behind review.
package model

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

const (
	OrgApplicationPending        = "pending"
	OrgApplicationApproved       = "approved"
	OrgApplicationRejected       = "rejected"
	OrgApplicationManageChildren = "manage_children" // Permission for an existing primary reseller, never an org type.

	OrgInvitationPending  = "pending"
	OrgInvitationAccepted = "accepted"
	OrgInvitationRevoked  = "revoked"

	orgInvitationTTL = 14 * 24 * time.Hour
)

// Decoupled per-type auto-approve policy, set via the option API.
//
// Defaults mirror OpenRouter: opening an ENTERPRISE org is instant self-serve
// (their in-product "Create Organization"). It is low-risk — an org cannot
// spend until it is funded, and billing is key/workspace-scoped — so there is
// nothing for a human to gate. A RESELLER stays review-gated: a reseller can
// allocate credit to OTHER orgs (real trust / margin), which warrants a human
// decision. An admin can still flip either policy via the option API.
var (
	OrgEnterpriseAutoApprove = true
	OrgResellerAutoApprove   = false
	// Default price group assigned to an auto/blank approval. Never a wholesale
	// group by default: granting reseller margin stays an explicit admin act.
	OrgDefaultPriceGroup = "default"
)

// OrgApplication is a user's request to open an organization. Creating one has
// no billing effect; approval creates the Organization with the applicant as
// owner.
type OrgApplication struct {
	Id          int    `json:"id" gorm:"primarykey"`
	UserId      int    `json:"user_id" gorm:"index;not null"`
	Type        string `json:"type" gorm:"type:varchar(16);index"` // enterprise | reseller
	OrgName     string `json:"org_name" gorm:"type:varchar(128)"`
	Contact     string `json:"contact" gorm:"type:varchar(128)"`
	Remark      string `json:"remark" gorm:"type:varchar(255)"`
	Status      string `json:"status" gorm:"type:varchar(16);index"`
	ReviewNote  string `json:"review_note" gorm:"type:varchar(255)"`
	ReviewerId  int    `json:"reviewer_id"`
	OrgId       int    `json:"org_id"` // set on approval
	CreatedTime int64  `json:"created_time"`
	ProcessedAt int64  `json:"processed_at"`
}

// OrgInvitation is a consent token: a target user must accept it before being
// attached to the org, so no one is billed to an org without opting in.
type OrgInvitation struct {
	Id              int    `json:"id" gorm:"primarykey"`
	OrgId           int    `json:"org_id" gorm:"index;not null"`
	Code            string `json:"code" gorm:"type:varchar(64);uniqueIndex"`
	Relation        string `json:"relation" gorm:"type:varchar(16)"`
	Role            string `json:"role" gorm:"type:varchar(16)"`
	MonthlyBudget   int    `json:"monthly_budget"`
	InvitedEmail    string `json:"invited_email" gorm:"type:varchar(128)"`
	InvitedUserId   int    `json:"invited_user_id,omitempty" gorm:"index"`
	InvitedUsername string `json:"invited_username,omitempty" gorm:"type:varchar(64)"`
	Status          string `json:"status" gorm:"type:varchar(16);index"`
	CreatedBy       int    `json:"created_by"`
	AcceptedUserId  int    `json:"accepted_user_id"`
	ExpiresAt       int64  `json:"expires_at"`
	CreatedTime     int64  `json:"created_time"`
}

// ---------------------------------------------------------------------------
// Applications
// ---------------------------------------------------------------------------

// CreateOrgApplication records a pending application. A user may hold only one
// pending application and must not already belong to an organization.
func CreateOrgApplication(app *OrgApplication) error {
	app.OrgName = strings.TrimSpace(app.OrgName)
	if err := ValidateOrgName(app.OrgName); err != nil {
		return err
	}
	if app.Type != OrgTypeEnterprise && app.Type != OrgTypeReseller {
		return errors.New("invalid organization type")
	}
	// Names are unique across all organizations; also refuse a name another
	// PENDING application already claims, so the applicant learns now rather
	// than at approval.
	if taken, err := OrgNameTaken(app.OrgName, 0); err != nil {
		return err
	} else if taken {
		return ErrOrgNameTaken
	}
	var sameNamePending int64
	if err := DB.Model(&OrgApplication{}).
		Where("LOWER(org_name) = LOWER(?) AND status = ? AND type <> ?", app.OrgName, OrgApplicationPending, OrgApplicationManageChildren).
		Count(&sameNamePending).Error; err != nil {
		return err
	}
	if sameNamePending > 0 {
		return ErrOrgNameTaken
	}
	// The reseller-admin role is decoupled from the single-payer OrgAccount, so
	// an existing enterprise member MAY apply to become a reseller (and vice
	// versa). Each role is guarded against duplication on its own table.
	if app.Type == OrgTypeReseller {
		if isAdmin, _ := IsResellerAdmin(app.UserId); isAdmin {
			return errors.New("你已是分销商管理员，无法重复申请")
		}
	} else if existing, _ := GetOrgAccountByUser(app.UserId); existing != nil {
		return errors.New("你已归属某个组织，无法申请开通")
	}
	var pending int64
	if err := DB.Model(&OrgApplication{}).
		Where("user_id = ? AND status = ? AND type <> ?", app.UserId, OrgApplicationPending, OrgApplicationManageChildren).
		Count(&pending).Error; err != nil {
		return err
	}
	if pending > 0 {
		return errors.New("你已有待审批的申请")
	}
	app.Status = OrgApplicationPending
	app.CreatedTime = common.GetTimestamp()
	return DB.Create(app).Error
}

func GetOrgApplicationById(id int) (*OrgApplication, error) {
	var app OrgApplication
	err := DB.Where("id = ?", id).First(&app).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &app, err
}

// GetLatestOrgApplicationByUser returns the user's most recent application (for
// the self status view).
func GetLatestOrgApplicationByUser(userId int) (*OrgApplication, error) {
	var app OrgApplication
	err := DB.Where("user_id = ? AND type <> ?", userId, OrgApplicationManageChildren).Order("id DESC").First(&app).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &app, err
}

func ListOrgApplications(status, typ string, offset, limit int) ([]*OrgApplication, int64, error) {
	q := DB.Model(&OrgApplication{})
	if status != "" {
		q = q.Where("status = ?", status)
	}
	if typ != "" {
		q = q.Where("type = ?", typ)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var rows []*OrgApplication
	err := q.Order("id DESC").Offset(offset).Limit(limit).Find(&rows).Error
	return rows, total, err
}

// ApproveOrgApplication atomically flips a pending application to approved,
// creates the organization, and attaches the applicant as owner. Guards
// re-run: only a pending row is processed, and the applicant must still be
// unmanaged.
func ApproveOrgApplication(appId, reviewerId int, priceGroup, note string) (*Organization, error) {
	if priceGroup == "" {
		priceGroup = OrgDefaultPriceGroup
	}
	var org *Organization
	err := DB.Transaction(func(tx *gorm.DB) error {
		var app OrgApplication
		if err := lockForUpdate(tx).Where("id = ?", appId).First(&app).Error; err != nil {
			return errors.New("application not found")
		}
		if app.Type != OrgTypeReseller && app.Type != OrgTypeEnterprise {
			return ErrDistributor
		}
		if app.Status != OrgApplicationPending {
			return errors.New("申请已被处理")
		}
		newOrg, err := openOrganizationFor(tx, app.UserId, app.OrgName, app.Type, priceGroup, "")
		if err != nil {
			return err
		}
		if err := tx.Model(&OrgApplication{}).Where("id = ?", appId).Updates(map[string]interface{}{
			"status":       OrgApplicationApproved,
			"reviewer_id":  reviewerId,
			"review_note":  note,
			"org_id":       newOrg.Id,
			"processed_at": common.GetTimestamp(),
		}).Error; err != nil {
			return err
		}
		org = newOrg
		return nil
	})
	if err != nil {
		return nil, err
	}
	settleOpenedOrganization(org)
	return org, nil
}

// openOrganizationFor creates an organization and makes the user its owner:
// the owner account of an enterprise, the administrator of a reseller. It
// refuses a user who already holds that role, and a name already taken. The
// roles are decoupled: reseller admin is not a paying OrgAccount, so an
// enterprise member may open a reseller and a reseller admin an enterprise.
func openOrganizationFor(tx *gorm.DB, userId int, name, orgType, priceGroup, remark string) (*Organization, error) {
	if orgType == OrgTypeReseller {
		var already int64
		if err := tx.Model(&ResellerAdmin{}).Where("user_id = ?", userId).Count(&already).Error; err != nil {
			return nil, err
		}
		if already > 0 {
			return nil, errors.New("该用户已是分销商管理员")
		}
	} else {
		var managed int64
		if err := tx.Model(&OrgAccount{}).Where("user_id = ?", userId).Count(&managed).Error; err != nil {
			return nil, err
		}
		if managed > 0 {
			return nil, errors.New("该用户已归属某个组织")
		}
	}
	// Checked here, not only on applying: another organization may have taken
	// the name since.
	if taken, err := orgNameTaken(tx, name, 0); err != nil {
		return nil, err
	} else if taken {
		return nil, ErrOrgNameTaken
	}
	now := common.GetTimestamp()
	org := &Organization{
		Name:        name,
		Type:        orgType,
		Status:      OrgStatusActive,
		PriceGroup:  priceGroup,
		OwnerUserId: userId,
		Remark:      remark,
		CreatedTime: now,
		UpdatedTime: now,
	}
	if err := tx.Create(org).Error; err != nil {
		return nil, err
	}
	if orgType == OrgTypeReseller {
		// A reseller admin is a management role, not a paying OrgAccount: the
		// user keeps its single-payer slot free. See model/reseller_admin.go.
		if err := tx.Create(&ResellerAdmin{
			UserId: userId, ResellerOrgId: org.Id, Status: OrgStatusActive, CreatedTime: now,
		}).Error; err != nil {
			return nil, err
		}
		return org, nil
	}
	if err := tx.Create(&OrgAccount{
		OrgId: org.Id, UserId: userId, Relation: OrgRelationMember, Role: OrgRoleOwner,
		Status: OrgStatusActive, PeriodKey: currentPeriodKey(), CreatedTime: now,
	}).Error; err != nil {
		return nil, err
	}
	return org, nil
}

// settleOpenedOrganization is what follows a committed openOrganizationFor.
func settleOpenedOrganization(org *Organization) {
	InvalidateOrgPayerCache(org.OwnerUserId)
	if org.Type != OrgTypeReseller {
		return
	}
	// A reseller admin consumes only through reseller keys (reseller wallet,
	// wholesale price, reseller route): its personal keys stop here.
	if _, dErr := DisablePersonalTokens(org.OwnerUserId); dErr != nil {
		common.SysError(fmt.Sprintf("disable personal tokens for reseller admin %d failed: %s", org.OwnerUserId, dErr.Error()))
	}
}

// OpenOrganizationForUser is the platform opening an organization for a
// registered user without an application: the user becomes the owner of a new
// enterprise or the administrator of a new reseller, exactly as an approved
// application would make them. The user's own balance stays where it is. What
// the change makes moot is closed with it: the user's pending application for
// this type is marked approved, and requests to join a reseller as a person
// are withdrawn, since the user now owns an organization or is a reseller.
func OpenOrganizationForUser(userId, operatorId int, name, orgType, priceGroup, remark string) (*Organization, error) {
	name = strings.TrimSpace(name)
	if err := ValidateOrgName(name); err != nil {
		return nil, err
	}
	if orgType != OrgTypeEnterprise && orgType != OrgTypeReseller {
		return nil, errors.New("invalid organization type")
	}
	if priceGroup == "" || orgType == OrgTypeReseller {
		// A reseller is priced by its wholesale ratios, not by a group.
		priceGroup = OrgDefaultPriceGroup
	}
	var org *Organization
	err := DB.Transaction(func(tx *gorm.DB) error {
		var user User
		if err := lockForUpdate(tx).Select("id", "status").Where("id = ?", userId).First(&user).Error; err != nil {
			return errors.New("owner user not found")
		}
		if user.Status != common.UserStatusEnabled {
			return errors.New("该用户已被禁用")
		}
		opened, err := openOrganizationFor(tx, userId, name, orgType, priceGroup, remark)
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		if err := tx.Model(&OrgApplication{}).
			Where("user_id = ? AND type = ? AND status = ?", userId, orgType, OrgApplicationPending).
			Updates(map[string]interface{}{
				"status":       OrgApplicationApproved,
				"reviewer_id":  operatorId,
				"review_note":  "opened by the platform",
				"org_id":       opened.Id,
				"processed_at": now,
			}).Error; err != nil {
			return err
		}
		if err := openBindRequests(tx).
			Where("customer_user_id = ? AND customer_org_id = 0", userId).
			Updates(map[string]interface{}{
				"status":       BindStatusRevoked,
				"review_note":  "the account was opened as an organization by the platform",
				"processed_at": now,
			}).Error; err != nil {
			return err
		}
		org = opened
		return nil
	})
	if err != nil {
		return nil, err
	}
	settleOpenedOrganization(org)
	return org, nil
}

func RejectOrgApplication(appId, reviewerId int, note string) error {
	result := DB.Model(&OrgApplication{}).
		Where("id = ? AND status = ? AND type <> ?", appId, OrgApplicationPending, OrgApplicationManageChildren).
		Updates(map[string]interface{}{
			"status":       OrgApplicationRejected,
			"reviewer_id":  reviewerId,
			"review_note":  note,
			"processed_at": common.GetTimestamp(),
		})
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("申请不存在或已被处理")
	}
	return nil
}

// OrgTypeAutoApproves reports whether applications of a type skip review.
func OrgTypeAutoApproves(typ string) bool {
	switch typ {
	case OrgTypeEnterprise:
		return OrgEnterpriseAutoApprove
	case OrgTypeReseller:
		return OrgResellerAutoApprove
	}
	return false
}

// ---------------------------------------------------------------------------
// Invitations (consent-gated attach)
// ---------------------------------------------------------------------------

// Use the same response for unknown, disabled and already managed accounts.
var ErrInviteeUnavailable = common.NewMessage("User not found; check the username or user ID")

// MatchesInvitee checks the authenticated account for both preview and acceptance.
// Legacy links with neither target were deliberately open to any signed-in user.
func (inv *OrgInvitation) MatchesInvitee(db *gorm.DB, userID int) bool {
	if userID <= 0 {
		return false
	}
	if inv.InvitedUserId > 0 {
		return inv.InvitedUserId == userID
	}
	if inv.InvitedEmail == "" {
		return true
	}
	var user User
	return db.Select("email").Where("id = ?", userID).First(&user).Error == nil &&
		strings.EqualFold(NormalizeEmail(user.Email), inv.InvitedEmail)
}

func CreateOrgInvitation(inv *OrgInvitation) error {
	if inv.Relation != OrgRelationMember && inv.Relation != OrgRelationCustomer {
		return errors.New("invalid relation")
	}
	if inv.Role != OrgRoleAdmin && inv.Role != OrgRoleMember {
		return errors.New("invalid role")
	}
	if inv.MonthlyBudget < 0 {
		return errors.New("budget cannot be negative")
	}
	// An invitation must be scoped to a target: either an existing user ID
	// (invited by username or ID) or an email address.
	inv.InvitedEmail = NormalizeEmail(strings.TrimSpace(inv.InvitedEmail))
	if inv.InvitedUserId > 0 {
		inv.InvitedEmail, inv.InvitedUsername = "", ""
	}
	if inv.InvitedUserId <= 0 && (inv.InvitedEmail == "" || !strings.Contains(inv.InvitedEmail, "@")) {
		return errors.New("受邀邮箱必填")
	}
	inv.Code = common.GetUUID()
	inv.Status = OrgInvitationPending
	inv.ExpiresAt = time.Now().Add(orgInvitationTTL).Unix()
	inv.CreatedTime = common.GetTimestamp()
	return DB.Create(inv).Error
}

// FindInviteeUser resolves an existing user for org invitation by explicit user ID,
// explicit username, or a free-form identifier (positive numeric ID with optional
// leading '#', falling back to exact username match).
func FindInviteeUser(userId int, username, raw string) (*User, error) {
	queryById := func(id int) (*User, error) {
		var u User
		err := DB.Select("id", "username", "email", "status").Where("id = ?", id).First(&u).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return &u, err
	}
	queryByUsername := func(name string) (*User, error) {
		var u User
		err := DB.Select("id", "username", "email", "status").Where("username = ?", name).First(&u).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil
		}
		return &u, err
	}
	if userId > 0 {
		return queryById(userId)
	}
	if name := strings.TrimSpace(username); name != "" {
		return queryByUsername(name)
	}
	target := strings.TrimSpace(raw)
	if target == "" {
		return nil, nil
	}
	idCandidate, hasHash := strings.CutPrefix(target, "#")
	if parsedId, err := strconv.Atoi(idCandidate); err == nil && parsedId > 0 && strconv.Itoa(parsedId) == idCandidate {
		u, err := queryById(parsedId)
		if err != nil || u != nil || hasHash {
			return u, err
		}
	}
	return queryByUsername(target)
}

func ListOrgInvitations(orgId int) ([]*OrgInvitation, error) {
	var rows []*OrgInvitation
	err := DB.Where("org_id = ?", orgId).Order("id DESC").Find(&rows).Error
	// Older user-targeted rows also stored a copy of the account details.
	for _, row := range rows {
		if row.InvitedUserId > 0 {
			row.InvitedEmail, row.InvitedUsername = "", ""
		}
	}
	return rows, err
}

func RevokeOrgInvitation(orgId, invId int) error {
	result := DB.Model(&OrgInvitation{}).
		Where("id = ? AND org_id = ? AND status IN ?", invId, orgId, []string{OrgInvitationPending, OrgInvitationProvisioned}).
		Update("status", OrgInvitationRevoked)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return errors.New("邀请不存在或已被处理")
	}
	return nil
}

// GetOrgInvitationByCode returns a pending, unexpired invitation (for the
// accept-preview screen).
func GetOrgInvitationByCode(code string) (*OrgInvitation, error) {
	var inv OrgInvitation
	err := DB.Where("code = ?", code).First(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &inv, err
}

// AcceptOrgInvitation binds the accepting user to the org, atomically consuming
// the invitation. The USER performs this (consent). Fails if the invitation is
// not pending/expired or the user already belongs to an organization.
func AcceptOrgInvitation(code string, userId int) (*OrgInvitation, error) {
	var accepted *OrgInvitation
	err := DB.Transaction(func(tx *gorm.DB) error {
		var inv OrgInvitation
		if err := lockForUpdate(tx).Where("code = ?", code).First(&inv).Error; err != nil {
			return errors.New("邀请不存在")
		}
		if inv.Status != OrgInvitationPending {
			return errors.New("邀请已失效")
		}
		if inv.ExpiresAt > 0 && time.Now().Unix() >= inv.ExpiresAt {
			return errors.New("邀请已过期")
		}
		var managed int64
		if err := tx.Model(&OrgAccount{}).Where("user_id = ?", userId).Count(&managed).Error; err != nil {
			return err
		}
		if managed > 0 {
			return errors.New("你已归属某个组织，请先解绑")
		}
		if !inv.MatchesInvitee(tx, userId) {
			return errors.New("邀请无效或已失效")
		}
		acc := &OrgAccount{
			OrgId: inv.OrgId, UserId: userId, Relation: inv.Relation, Role: inv.Role,
			MonthlyBudget: inv.MonthlyBudget, Status: OrgStatusActive,
			PeriodKey: currentPeriodKey(), CreatedTime: common.GetTimestamp(),
		}
		if err := tx.Create(acc).Error; err != nil {
			return fmt.Errorf("attach failed: %w", err)
		}
		if _, err := claimCustomerOrgOwnership(tx, inv.OrgId, userId); err != nil {
			return err
		}
		if err := tx.Model(&OrgInvitation{}).Where("id = ?", inv.Id).Updates(map[string]interface{}{
			"status":           OrgInvitationAccepted,
			"accepted_user_id": userId,
		}).Error; err != nil {
			return err
		}
		accepted = &inv
		return nil
	})
	if err != nil {
		return nil, err
	}
	InvalidateOrgPayerCache(userId)
	disablePersonalTokensIfResellerParty(accepted.OrgId, userId)
	return accepted, nil
}

// ---------------------------------------------------------------------------
// Provisioned customer accounts ("invite = open the account")
//
// A distributor invites a customer by email. When that email has no account
// yet, the platform opens one on the spot — user + customer-org membership —
// and mails an activation link that lets the person set a password. The
// invitation row tracks it with status "provisioned" and a 7-day activation
// window the distributor can see and renew. An already-registered email keeps
// the consent flow (log in, then accept), because attaching an existing
// account is that person's decision.
// ---------------------------------------------------------------------------

const (
	OrgInvitationProvisioned = "provisioned"
	orgActivationTTL         = 7 * 24 * time.Hour
)

// ErrEmailAlreadyRegistered tells the caller to fall back to a consent invite.
var ErrEmailAlreadyRegistered = errors.New("email already registered")

// provisionedUsername derives a login name from the email's local part, kept
// to the User.Username length limit and made unique with a numeric suffix.
func provisionedUsername(tx *gorm.DB, email string) (string, error) {
	local := email
	if at := strings.Index(email, "@"); at > 0 {
		local = email[:at]
	}
	var b strings.Builder
	for _, r := range strings.ToLower(local) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' || r == '.' {
			b.WriteRune(r)
		}
	}
	base := b.String()
	if len(base) < 3 {
		base = "user" + base
	}
	if len(base) > 16 {
		base = base[:16]
	}
	candidate := base
	for i := 2; i < 200; i++ {
		var n int64
		if err := tx.Unscoped().Model(&User{}).Where("username = ?", candidate).Count(&n).Error; err != nil {
			return "", err
		}
		if n == 0 {
			return candidate, nil
		}
		candidate = fmt.Sprintf("%s-%d", base, i)
	}
	return "", errors.New("无法生成唯一用户名")
}

// ProvisionCustomerAccount is ProvisionInvitedAccount for a distributor
// delivering a customer org to its operator (customer relation, admin role).
func ProvisionCustomerAccount(orgId int, email string, createdBy int) (*OrgInvitation, *User, error) {
	return ProvisionInvitedAccount(orgId, email, OrgRelationCustomer, OrgRoleAdmin, 0, createdBy)
}

// ProvisionInvitedAccount opens an account for an invited email that has no
// user yet, attaches it to the org with the given relation, role and monthly
// budget, and records a provisioned invitation whose code is the activation
// link (7 days). The user cannot log in until ActivateProvisionedAccount
// sets a password. Used by every invite surface: a distributor inviting a
// customer's operator, and an org owner/admin inviting a member.
func ProvisionInvitedAccount(orgId int, email, relation, role string, monthlyBudget, createdBy int) (*OrgInvitation, *User, error) {
	email = NormalizeEmail(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, nil, errors.New("受邀邮箱必填")
	}
	if relation != OrgRelationMember && relation != OrgRelationCustomer {
		return nil, nil, errors.New("invalid relation")
	}
	if role != OrgRoleAdmin && role != OrgRoleMember {
		return nil, nil, errors.New("invalid role")
	}
	if monthlyBudget < 0 {
		return nil, nil, errors.New("budget cannot be negative")
	}
	if IsEmailAlreadyTaken(email) {
		return nil, nil, ErrEmailAlreadyRegistered
	}
	org, err := GetOrganizationById(orgId)
	if err != nil {
		return nil, nil, err
	}
	if org == nil {
		return nil, nil, errors.New("organization not found")
	}
	var user *User
	var inv *OrgInvitation
	err = DB.Transaction(func(tx *gorm.DB) error {
		username, uErr := provisionedUsername(tx, email)
		if uErr != nil {
			return uErr
		}
		user = &User{
			Username:    username,
			DisplayName: username,
			// Unknown to anyone: the activation link is the only way in.
			Password: common.GetRandomString(24),
			Email:    email,
			Role:     common.RoleCommonUser,
			Status:   common.UserStatusEnabled,
			Group:    "default",
		}
		if err := user.InsertWithTx(tx, 0); err != nil {
			return err
		}
		acc := &OrgAccount{
			OrgId: orgId, UserId: user.Id, Relation: relation, Role: role, MonthlyBudget: monthlyBudget,
			Status: OrgStatusActive, PeriodKey: currentPeriodKey(), CreatedTime: common.GetTimestamp(),
		}
		if err := tx.Create(acc).Error; err != nil {
			return err
		}
		inv = &OrgInvitation{
			OrgId: orgId, Code: common.GetUUID(), Relation: relation, Role: role, MonthlyBudget: monthlyBudget,
			InvitedEmail: email, Status: OrgInvitationProvisioned, CreatedBy: createdBy,
			AcceptedUserId: user.Id, ExpiresAt: time.Now().Add(orgActivationTTL).Unix(),
			CreatedTime: common.GetTimestamp(),
		}
		return tx.Create(inv).Error
	})
	if err != nil {
		return nil, nil, err
	}
	user.FinalizeOAuthUserCreation(0)
	InvalidateOrgPayerCache(user.Id)
	return inv, user, nil
}

// RenewProvisionedInvitation issues a fresh activation code with a new 7-day
// window for a provisioned (possibly expired) invitation of this org.
func RenewProvisionedInvitation(orgId, invId int) (*OrgInvitation, error) {
	var inv OrgInvitation
	err := DB.Where("id = ? AND org_id = ? AND status = ?", invId, orgId, OrgInvitationProvisioned).First(&inv).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, errors.New("邀请不存在或不在待激活状态")
	}
	if err != nil {
		return nil, err
	}
	inv.Code = common.GetUUID()
	inv.ExpiresAt = time.Now().Add(orgActivationTTL).Unix()
	if err := DB.Model(&OrgInvitation{}).Where("id = ?", inv.Id).
		Updates(map[string]interface{}{"code": inv.Code, "expires_at": inv.ExpiresAt}).Error; err != nil {
		return nil, err
	}
	return &inv, nil
}

// GetActivationByCode resolves a live (provisioned, unexpired) activation code.
func GetActivationByCode(code string) (*OrgInvitation, error) {
	inv, err := GetOrgInvitationByCode(code)
	if err != nil {
		return nil, err
	}
	if inv == nil || inv.Status != OrgInvitationProvisioned || inv.ExpiresAt < time.Now().Unix() {
		return nil, errors.New("激活链接无效或已过期，请联系邀请方重新发送")
	}
	return inv, nil
}

// ActivateProvisionedAccount sets the provisioned user's password and marks
// the invitation accepted. The code is single-use.
func ActivateProvisionedAccount(code, password string) (*User, error) {
	if n := len(password); n < 8 || n > 20 {
		return nil, errors.New("密码长度需为 8 到 20 位")
	}
	inv, err := GetActivationByCode(code)
	if err != nil {
		return nil, err
	}
	hashed, err := common.Password2Hash(password)
	if err != nil {
		return nil, err
	}
	var user *User
	err = DB.Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&OrgInvitation{}).
			Where("id = ? AND status = ?", inv.Id, OrgInvitationProvisioned).
			Update("status", OrgInvitationAccepted)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return errors.New("激活链接已被使用")
		}
		if err := tx.Model(&User{}).Where("id = ?", inv.AcceptedUserId).Update("password", hashed).Error; err != nil {
			return err
		}
		// Setting the password is the operator coming in: see
		// claimCustomerOrgOwnership.
		if _, err := claimCustomerOrgOwnership(tx, inv.OrgId, inv.AcceptedUserId); err != nil {
			return err
		}
		var u User
		if err := tx.Where("id = ?", inv.AcceptedUserId).First(&u).Error; err != nil {
			return err
		}
		user = &u
		return nil
	})
	if err != nil {
		return nil, err
	}
	_ = updateUserCache(*user)
	return user, nil
}
