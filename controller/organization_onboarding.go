// Fork-only self-service org onboarding controllers: users apply to open their
// own org (auto-approved per type policy, otherwise queued for admin review),
// and orgs invite users who accept (consent-gated attach).
package controller

import (
	"errors"
	"fmt"
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
)

// orgNameForInvitee is how an organization is named to someone invited into
// it: a reseller's customer organization carries the reseller it belongs to,
// so the invitee knows whose customer they are joining. The result goes into
// the HTML of an email, and a reseller's brand is free text, so it is escaped.
func orgNameForInvitee(org *model.Organization) string {
	reseller := model.ResellerLabelOfCustomer(org.Id)
	if reseller == "" {
		return org.Name
	}
	return fmt.Sprintf("%s（分销商 %s 的客户）", org.Name, html.EscapeString(reseller))
}

// sendOrgInvitationEmail best-effort emails an org join link to the invitee.
// Returns whether an email was actually sent: false (no error surfaced) when
// SMTP is not configured or sending fails, so callers always fall back to
// returning the join code/link for out-of-band delivery.
func sendOrgInvitationEmail(invitedEmail, orgName, code string) bool {
	if strings.TrimSpace(invitedEmail) == "" {
		return false
	}
	if common.SMTPServer == "" && common.SMTPAccount == "" {
		return false
	}
	link := fmt.Sprintf("%s/organization/join?code=%s", system_setting.ServerAddress, code)
	subject := fmt.Sprintf("邀请加入组织 %s", orgName)
	content := fmt.Sprintf(
		"<p>您被邀请加入组织 <b>%s</b>。</p>"+
			"<p>请点击 <a href='%s'>此处</a> 接受邀请（需使用受邀邮箱 %s 对应的账号登录）。</p>"+
			"<p>如果链接无法点击，请复制到浏览器打开：<br/>%s</p>",
		orgName, link, invitedEmail, link)
	if err := common.SendEmail(subject, invitedEmail, content); err != nil {
		common.SysLog("org invitation email failed: " + err.Error())
		return false
	}
	return true
}

// sendOrgActivationEmail mails the activation link of a provisioned customer
// account: the recipient sets a password and lands in the org, no
// registration step. Reports whether the mail went out (SMTP may be unset).
func sendOrgActivationEmail(invitedEmail, orgName, code string, expiresAt int64) bool {
	if strings.TrimSpace(invitedEmail) == "" {
		return false
	}
	if common.SMTPServer == "" && common.SMTPAccount == "" {
		return false
	}
	link := fmt.Sprintf("%s/activate?code=%s", system_setting.ServerAddress, code)
	expires := time.Unix(expiresAt, 0).Format("2006-01-02 15:04")
	subject := fmt.Sprintf("您的 %s 账号已开通", orgName)
	content := fmt.Sprintf(
		"<p>组织 <b>%s</b> 已为您开通账号（登录邮箱：%s）。</p>"+
			"<p>请点击 <a href='%s'>此处</a> 设置密码并登录。</p>"+
			"<p>链接有效期至 %s（7 天）；过期后请联系邀请方重新发送。</p>"+
			"<p>如果链接无法点击，请复制到浏览器打开：<br/>%s</p>",
		orgName, invitedEmail, link, expires, link)
	if err := common.SendEmail(subject, invitedEmail, content); err != nil {
		common.SysLog("org activation email failed: " + err.Error())
		return false
	}
	return true
}

// PreviewOrgActivation — GET /api/organization/activation?code=
// Public: what the activation page shows before the person sets a password.
func PreviewOrgActivation(c *gin.Context) {
	inv, err := model.GetActivationByCode(c.Query("code"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	orgName := ""
	if org, _ := model.GetOrganizationById(inv.OrgId); org != nil {
		orgName = org.Name
	}
	common.ApiSuccess(c, gin.H{
		"org_name":      orgName,
		"reseller_name": model.ResellerLabelOfCustomer(inv.OrgId),
		"invited_email": inv.InvitedEmail,
		"expires_at":    inv.ExpiresAt,
	})
}

// ActivateOrgAccount — POST /api/organization/activation {code, password}
// Public, single-use: sets the provisioned account's password.
func ActivateOrgAccount(c *gin.Context) {
	var req struct {
		Code     string `json:"code"`
		Password string `json:"password"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	user, err := model.ActivateProvisionedAccount(strings.TrimSpace(req.Code), req.Password)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	// The account was opened with its membership; activating it is the joining.
	if acc, err := model.GetOrgAccountByUser(user.Id); err == nil && acc != nil {
		if org, err := model.GetOrganizationById(acc.OrgId); err == nil && org != nil {
			model.NotifyOrgAdmins(org.Id, user.Id, orgNotice("{{user}} joined organization {{org}}", org, user.Id))
		}
	}
	common.ApiSuccess(c, gin.H{"username": user.Username, "email": user.Email})
}

type applyOrgRequest struct {
	Type    string `json:"type"`
	OrgName string `json:"org_name"`
	Contact string `json:"contact"`
	Remark  string `json:"remark"`
}

// ApplyForOrganization — POST /api/organization/apply
// Any authenticated user applies to open an org for THEMSELVES (they become
// owner). No effect on other users. Auto-approved types skip the queue.
func ApplyForOrganization(c *gin.Context) {
	var req applyOrgRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	userId := c.GetInt("id")
	app := &model.OrgApplication{
		UserId:  userId,
		Type:    req.Type,
		OrgName: strings.TrimSpace(req.OrgName),
		Contact: strings.TrimSpace(req.Contact),
		Remark:  strings.TrimSpace(req.Remark),
	}
	if err := model.CreateOrgApplication(app); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	// Decoupled per-type policy: auto-approve when enabled for this type.
	if model.OrgTypeAutoApproves(app.Type) {
		org, err := model.ApproveOrgApplication(app.Id, 0, "", "auto-approved")
		if err != nil {
			// Application stays pending for manual review; not a hard failure.
			common.ApiSuccess(c, gin.H{"status": model.OrgApplicationPending, "auto_approved": false})
			return
		}
		common.ApiSuccess(c, gin.H{"status": model.OrgApplicationApproved, "auto_approved": true, "org_id": org.Id})
		return
	}
	model.NotifyPlatformAdmins(common.NewMessage("{{user}} applied to open organization {{org}}; the application awaits review", map[string]any{
		"user": model.UserDisplayLabelsByIds([]int{userId})[userId], "org": app.OrgName,
	}))
	common.ApiSuccess(c, gin.H{"status": model.OrgApplicationPending, "auto_approved": false})
}

// GetMyOrgApplication — GET /api/organization/apply/self
func GetMyOrgApplication(c *gin.Context) {
	app, err := model.GetLatestOrgApplicationByUser(c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, app) // null when none
}

// ---- admin review (decoupled by type via ?type=) ----

// AdminListOrgApplications — GET /api/admin/organizations/applications?status=&type=
func AdminListOrgApplications(c *gin.Context) {
	page := common.GetPageQuery(c)
	rows, total, err := model.ListOrgApplications(c.Query("status"), c.Query("type"), page.GetStartIdx(), page.GetPageSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page.SetTotal(int(total))
	page.SetItems(rows)
	common.ApiSuccess(c, page)
}

type reviewApplicationRequest struct {
	PriceGroup      string             `json:"price_group"`
	WholesaleRatios map[string]float64 `json:"wholesale_ratios"`
	Note            string             `json:"note"`
}

// AdminApproveOrgApplication — POST /api/admin/organizations/applications/:id/approve
func AdminApproveOrgApplication(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req reviewApplicationRequest
	_ = c.ShouldBindJSON(&req)
	app, aerr := model.GetOrgApplicationById(id)
	if aerr != nil {
		common.ApiError(c, aerr)
		return
	}
	// Per-model wholesale is optional now (unset = no discount = reseller pays full
	// standard, per call). Validate any provided ratios: (0,2], ≤2 decimals.
	for token, ratio := range req.WholesaleRatios {
		if ratio <= 0 || ratio > 2 {
			common.ApiErrorMsg(c, "批发折必须在 (0,2] 之间: "+token)
			return
		}
		if !ratioAtMost2Decimals(ratio) {
			common.ApiErrorMsg(c, "批发折最多保留两位小数: "+token)
			return
		}
	}
	// A reseller org is pinned to the default price group; its pricing is driven
	// by the per-model wholesale ratios, not a base-rate group.
	priceGroup := req.PriceGroup
	if app != nil && app.Type == model.OrgTypeReseller {
		priceGroup = "default"
	}
	org, err := model.ApproveOrgApplication(id, c.GetInt("id"), priceGroup, req.Note)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	// Persist the per-model wholesale map on the freshly created reseller org.
	if len(req.WholesaleRatios) > 0 && org != nil {
		stored, mErr := model.MarshalWholesaleRatios(req.WholesaleRatios)
		if mErr != nil {
			common.ApiError(c, mErr)
			return
		}
		if err := model.UpdateOrganizationFields(org.Id, map[string]interface{}{"wholesale_ratios": stored}); err != nil {
			common.ApiError(c, err)
			return
		}
		org.WholesaleRatios = stored
	}
	if org != nil && app != nil {
		model.NotifyUsers([]int{app.UserId}, orgNotice("Your application to open organization {{org}} was approved", org, 0))
	}
	common.ApiSuccess(c, org)
}

// AdminRejectOrgApplication — POST /api/admin/organizations/applications/:id/reject
func AdminRejectOrgApplication(c *gin.Context) {
	id, _ := strconv.Atoi(c.Param("id"))
	var req reviewApplicationRequest
	_ = c.ShouldBindJSON(&req)
	if err := model.RejectOrgApplication(id, c.GetInt("id"), req.Note); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if app, err := model.GetOrgApplicationById(id); err == nil && app != nil {
		model.NotifyUsers([]int{app.UserId}, common.NewMessage("Your application to open organization {{org}} was declined", map[string]any{"org": app.OrgName}))
	}
	common.ApiSuccess(c, nil)
}

// ---- invitations (org console: create/list/revoke) ----

type inviteRequest struct {
	Relation        string `json:"relation"`
	Role            string `json:"role"`
	MonthlyBudget   int    `json:"monthly_budget"`
	InvitedEmail    string `json:"invited_email"`
	InvitedUsername string `json:"invited_username"`
	InvitedUserId   int    `json:"invited_user_id"`
	Invitee         string `json:"invitee"`
}

// CreateMyOrgInvitation — POST /api/organization/invitations
func CreateMyOrgInvitation(c *gin.Context) {
	org, isOwner, ok := callerOrg(c)
	if !ok {
		return
	}
	var req inviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	// Making someone an admin is the owner's call, as it is when a member's
	// role is changed; an admin must not mint further admins by invitation.
	if req.Role == model.OrgRoleAdmin && !isOwner {
		common.ApiErrorMsg(c, "只有 owner 可以邀请管理员")
		return
	}
	if req.Relation == "" {
		if org.Type == model.OrgTypeReseller {
			req.Relation = model.OrgRelationCustomer
		} else {
			req.Relation = model.OrgRelationMember
		}
	}
	if req.Role == "" {
		req.Role = model.OrgRoleMember
	}

	rawTarget := strings.TrimSpace(req.Invitee)
	if rawTarget == "" {
		rawTarget = strings.TrimSpace(req.InvitedEmail)
	}
	inviteByUser := req.InvitedUserId > 0 || strings.TrimSpace(req.InvitedUsername) != "" || (rawTarget != "" && !strings.Contains(rawTarget, "@"))
	if inviteByUser {
		targetUser, err := model.FindInviteeUser(req.InvitedUserId, req.InvitedUsername, rawTarget)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if targetUser == nil {
			common.ApiErrorMsg(c, "未找到对应的用户，请检查用户名或用户 ID")
			return
		}
		if targetUser.Status != common.UserStatusEnabled {
			common.ApiErrorMsg(c, "该用户已被禁用")
			return
		}
		if existing, err := model.GetOrgAccountByUser(targetUser.Id); err != nil {
			common.ApiError(c, err)
			return
		} else if existing != nil {
			if existing.OrgId == org.Id {
				common.ApiErrorMsg(c, "该用户已是本组织成员")
			} else {
				common.ApiErrorMsg(c, "该用户已归属其他组织")
			}
			return
		}
		inv := &model.OrgInvitation{
			OrgId:           org.Id,
			Relation:        req.Relation,
			Role:            req.Role,
			MonthlyBudget:   req.MonthlyBudget,
			InvitedUserId:   targetUser.Id,
			InvitedUsername: targetUser.Username,
			InvitedEmail:    model.NormalizeEmail(strings.TrimSpace(targetUser.Email)),
			CreatedBy:       c.GetInt("id"),
		}
		if err := model.CreateOrgInvitation(inv); err != nil {
			common.ApiErrorMsg(c, err.Error())
			return
		}
		emailed := false
		if inv.InvitedEmail != "" {
			emailed = sendOrgInvitationEmail(inv.InvitedEmail, orgNameForInvitee(org), inv.Code)
		}
		common.ApiSuccess(c, gin.H{
			"code":             inv.Code,
			"invited_email":    inv.InvitedEmail,
			"invited_user_id":  inv.InvitedUserId,
			"invited_username": inv.InvitedUsername,
			"expires_at":       inv.ExpiresAt,
			"emailed":          emailed,
			"provisioned":      false,
		})
		return
	}

	if rawTarget == "" {
		common.ApiErrorMsg(c, "请输入受邀用户的邮箱、用户名或用户 ID")
		return
	}

	// Invite = open the account (same as a distributor inviting a customer's
	// operator): an email with no user yet gets an account attached to this
	// org and an activation link; a registered email keeps the consent flow.
	inv, _, err := model.ProvisionInvitedAccount(org.Id, rawTarget, req.Relation, req.Role, req.MonthlyBudget, c.GetInt("id"))
	if err == nil {
		emailed := sendOrgActivationEmail(inv.InvitedEmail, orgNameForInvitee(org), inv.Code, inv.ExpiresAt)
		model.RecordOrgAudit(org.Id, c.GetInt("id"), "invitation.provision", fmt.Sprintf("inv:%d", inv.Id), inv.InvitedEmail)
		common.ApiSuccess(c, gin.H{"code": activationCodeForInviter(inv.Code, emailed), "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": true})
		return
	}
	if !errors.Is(err, model.ErrEmailAlreadyRegistered) {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	inv = &model.OrgInvitation{
		OrgId: org.Id, Relation: req.Relation, Role: req.Role,
		MonthlyBudget: req.MonthlyBudget, InvitedEmail: rawTarget,
		CreatedBy: c.GetInt("id"),
	}
	if err := model.CreateOrgInvitation(inv); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	emailed := sendOrgInvitationEmail(inv.InvitedEmail, orgNameForInvitee(org), inv.Code)
	common.ApiSuccess(c, gin.H{"code": inv.Code, "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": false})
}

// ResendMyOrgInvitation — POST /api/organization/invitations/:id/resend
// Renews a provisioned invitation's activation link (new code, new 7-day
// window) and mails it again.
func ResendMyOrgInvitation(c *gin.Context) {
	org, _, ok := callerOrg(c)
	if !ok {
		return
	}
	invId, _ := strconv.Atoi(c.Param("id"))
	inv, err := model.RenewProvisionedInvitation(org.Id, invId)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	emailed := sendOrgActivationEmail(inv.InvitedEmail, orgNameForInvitee(org), inv.Code, inv.ExpiresAt)
	model.RecordOrgAudit(org.Id, c.GetInt("id"), "invitation.provision.resend", fmt.Sprintf("inv:%d", inv.Id), inv.InvitedEmail)
	common.ApiSuccess(c, gin.H{"code": activationCodeForInviter(inv.Code, emailed), "invited_email": inv.InvitedEmail, "expires_at": inv.ExpiresAt, "emailed": emailed, "provisioned": true})
}

// activationCodeForInviter is the activation code an inviter is given back. The
// code sets the password of the account opened for the invited address, so it
// belongs to that mailbox alone: once the email went out the inviter gets
// none. Only when no email could be sent does the inviter receive it, to hand
// the link over personally.
func activationCodeForInviter(code string, emailed bool) string {
	if emailed {
		return ""
	}
	return code
}

// withoutActivationCodes blanks the code of every invitation whose account is
// opened and awaiting its password, before a list leaves the server: whoever
// reads the list (another admin, or the distributor of a customer) could
// otherwise set that account's password. A join code stays; it only works for
// the invited address after signing in.
func withoutActivationCodes(rows []*model.OrgInvitation) []*model.OrgInvitation {
	for _, row := range rows {
		if row.Status == model.OrgInvitationProvisioned {
			row.Code = ""
		}
	}
	return rows
}

// ListMyOrgInvitations — GET /api/organization/invitations
func ListMyOrgInvitations(c *gin.Context) {
	org, _, ok := callerOrg(c)
	if !ok {
		return
	}
	rows, err := model.ListOrgInvitations(org.Id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, withoutActivationCodes(rows))
}

// RevokeMyOrgInvitation — DELETE /api/organization/invitations/:id
func RevokeMyOrgInvitation(c *gin.Context) {
	org, _, ok := callerOrg(c)
	if !ok {
		return
	}
	invId, _ := strconv.Atoi(c.Param("id"))
	if err := model.RevokeOrgInvitation(org.Id, invId); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, nil)
}

// ---- invitation accept (the invited user consents) ----

// PreviewOrgInvitation — GET /api/organization/invitations/preview?code=
// Shows the inviting org + role so the user knows what they're accepting.
func PreviewOrgInvitation(c *gin.Context) {
	inv, err := model.GetOrgInvitationByCode(c.Query("code"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if inv == nil || inv.Status != model.OrgInvitationPending {
		common.ApiErrorMsg(c, "邀请无效或已失效")
		return
	}
	org, _ := model.GetOrganizationById(inv.OrgId)
	orgName := ""
	orgType := ""
	if org != nil {
		orgName = org.Name
		orgType = org.Type
	}
	common.ApiSuccess(c, gin.H{
		"org_name":         orgName,
		"org_type":         orgType,
		"reseller_name":    model.ResellerLabelOfCustomer(inv.OrgId),
		"relation":         inv.Relation,
		"role":             inv.Role,
		"expires_at":       inv.ExpiresAt,
		"invited_email":    inv.InvitedEmail,
		"invited_user_id":  inv.InvitedUserId,
		"invited_username": inv.InvitedUsername,
	})
}

type acceptInviteRequest struct {
	Code string `json:"code"`
}

// AcceptOrgInvitation — POST /api/organization/invitations/accept
// The authenticated user consents; only then are they attached and billed to
// the org.
func AcceptOrgInvitation(c *gin.Context) {
	var req acceptInviteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiError(c, err)
		return
	}
	inv, err := model.AcceptOrgInvitation(strings.TrimSpace(req.Code), c.GetInt("id"))
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if org, err := model.GetOrganizationById(inv.OrgId); err == nil && org != nil {
		model.NotifyOrgAdmins(org.Id, c.GetInt("id"), orgNotice("{{user}} joined organization {{org}}", org, c.GetInt("id")))
	}
	common.ApiSuccess(c, gin.H{"org_id": inv.OrgId})
}
