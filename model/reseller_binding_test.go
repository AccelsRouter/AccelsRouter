package model

import (
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// bindFixture is a reseller allowed to have self-funded customers, and helpers
// for the people and organizations it tries to bind.
type bindFixture struct {
	t        *testing.T
	reseller *Organization
}

func newBindFixture(t *testing.T) *bindFixture {
	t.Helper()
	migrateOrgTables(t)
	require.NoError(t, DB.AutoMigrate(&User{}, &Token{}, &TopUp{}, &UserChannel{}, &ResellerBindRequest{}, &ResellerJoinCode{}))
	for _, table := range []string{"reseller_bind_requests", "reseller_join_codes", "user_channels", "org_channels"} {
		require.NoError(t, DB.Exec("DELETE FROM "+table).Error)
	}
	reseller := mustCreateOrg(t, "Bind Reseller", OrgTypeReseller, 0)
	require.NoError(t, UpdateOrganizationFields(reseller.Id, map[string]any{"direct_pay_enabled": true}))
	return &bindFixture{t: t, reseller: reseller}
}

func (f *bindFixture) user(name string, quota int) *User {
	f.t.Helper()
	u := &User{Username: name, Email: name + "@bind.test", AffCode: name + "-aff", Quota: quota}
	require.NoError(f.t, DB.Create(u).Error)
	return u
}

// ownedOrg is an enterprise organization with its owner.
func (f *bindFixture) ownedOrg(name string) (*Organization, *User) {
	f.t.Helper()
	owner := f.user(name+"-owner", 0)
	org := &Organization{Name: name, Type: OrgTypeEnterprise, OwnerUserId: owner.Id, PriceGroup: "default"}
	require.NoError(f.t, CreateOrganization(org))
	require.NoError(f.t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: owner.Id, Relation: OrgRelationMember, Role: OrgRoleOwner}))
	return org, owner
}

func (f *bindFixture) invite(email string) *ResellerBindRequest {
	f.t.Helper()
	req, err := CreateResellerBindInvite(f.reseller.Id, 1, email, `{"gpt-":0.9}`, `["gpt-4o"]`)
	require.NoError(f.t, err)
	return req
}

func (f *bindFixture) resellerOf(orgId int) int {
	id, _ := ResellerOrgIdForCustomer(orgId)
	return id
}

// An organization that never paid the platform is bound the moment its owner
// accepts: it becomes the reseller's customer under the offer, pays for itself
// from then on, and its members' personal keys stop.
func TestResellerInviteBindsAnOrganizationOnItsOwnersConsent(t *testing.T) {
	f := newBindFixture(t)
	org, owner := f.ownedOrg("Bind Fresh")
	personalKey := &Token{UserId: owner.Id, Key: "bind-fresh-personal-key", Status: common.TokenStatusEnabled, Name: "personal"}
	require.NoError(t, DB.Create(personalKey).Error)
	req := f.invite("  " + "Bind Fresh-owner@BIND.test ")
	assert.Equal(t, "bind fresh-owner@bind.test", req.InvitedEmail)

	_, err := CreateResellerBindInvite(f.reseller.Id, 1, owner.Email, "", "")
	require.ErrorIs(t, err, ErrBindAlreadyInvited)

	stranger := f.user("bind-stranger", 0)
	_, err = AcceptResellerBinding(req.Code, stranger.Id, "", false)
	require.Error(t, err, "only the invited address answers an invitation")
	assert.Zero(t, f.resellerOf(org.Id))

	done, err := AcceptResellerBinding(req.Code, owner.Id, "", false)
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, done.Status)
	assert.False(t, done.NeedsReview)
	assert.Equal(t, f.reseller.Id, f.resellerOf(org.Id))
	bound, err := GetOrganizationById(org.Id)
	require.NoError(t, err)
	assert.Equal(t, OrgFundingDirect, bound.FundingMode)
	assert.Equal(t, map[string]float64{"gpt-": 0.9}, ParseRetailDiscounts(bound.RetailDiscounts))
	assert.Equal(t, []string{"gpt-4o"}, bound.AllowedModelList())
	var key Token
	require.NoError(t, DB.First(&key, personalKey.Id).Error)
	assert.Equal(t, common.TokenStatusDisabled, key.Status)

	_, err = AcceptResellerBinding(req.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindRequestGone, "an answered request cannot be answered again")
}

// An organization that has paid the platform before waits for the platform,
// and nothing changes until it approves; a rejection leaves it as it was.
func TestResellerBindingOfAPayingOrganizationWaitsForThePlatform(t *testing.T) {
	f := newBindFixture(t)
	org, owner := f.ownedOrg("Bind Paying")
	require.NoError(t, PlatformCreditOrg(org.Id, 5000, 1, "bind-paying-credit", "offline payment"))

	req, err := AcceptResellerBinding(f.invite(owner.Email).Code, owner.Id, "", false)
	require.NoError(t, err)
	assert.Equal(t, BindStatusPendingPlatform, req.Status)
	assert.True(t, req.NeedsReview)
	assert.Zero(t, f.resellerOf(org.Id))
	pending, total, err := ListResellerBindRequestsForReview(BindStatusPendingPlatform, 0, 10)
	require.NoError(t, err)
	require.EqualValues(t, 1, total)
	assert.Equal(t, "Bind Paying", pending[0].CustomerName)

	// A second reseller cannot line up behind a request under review.
	other := mustCreateOrg(t, "Bind Other Reseller", OrgTypeReseller, 0)
	require.NoError(t, UpdateOrganizationFields(other.Id, map[string]any{"direct_pay_enabled": true}))
	rival, err := CreateResellerBindInvite(other.Id, 1, owner.Email, "", "")
	require.NoError(t, err)
	_, err = AcceptResellerBinding(rival.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindRequestPending)

	rejected, err := ReviewResellerBinding(req.Id, 9, false, "keeps its direct contract")
	require.NoError(t, err)
	assert.Equal(t, BindStatusRejected, rejected.Status)
	assert.Zero(t, f.resellerOf(org.Id))
	untouched, err := GetOrganizationById(org.Id)
	require.NoError(t, err)
	assert.Empty(t, untouched.FundingMode)

	again, err := AcceptResellerBinding(f.invite(owner.Email).Code, owner.Id, "", false)
	require.NoError(t, err)
	approved, err := ReviewResellerBinding(again.Id, 9, true, "")
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, approved.Status)
	assert.Equal(t, f.reseller.Id, f.resellerOf(org.Id))
	kept, err := GetOrganizationById(org.Id)
	require.NoError(t, err)
	assert.Equal(t, 5000, kept.WalletQuota, "the organization keeps its own money")
	assert.Equal(t, OrgFundingDirect, kept.FundingMode)
}

// What cannot be bound is refused before anything is written.
func TestResellerBindingRefusals(t *testing.T) {
	f := newBindFixture(t)

	notReseller := mustCreateOrg(t, "Bind Not Reseller", OrgTypeEnterprise, 0)
	_, err := CreateResellerBindInvite(notReseller.Id, 1, "anyone@bind.test", "", "")
	require.ErrorIs(t, err, ErrBindNotOffered, "a non-reseller organization cannot bind customers")
	plain := mustCreateOrg(t, "Bind Plain Reseller", OrgTypeReseller, 0)

	org, owner := f.ownedOrg("Bind Guarded")
	member := f.user("bind-member", 0)
	require.NoError(t, AttachOrgAccount(&OrgAccount{OrgId: org.Id, UserId: member.Id, Relation: OrgRelationMember, Role: OrgRoleAdmin}))
	_, err = AcceptResellerBinding(f.invite(member.Email).Code, member.Id, "", false)
	require.ErrorIs(t, err, ErrBindOwnerOnly)

	require.NoError(t, AddOrgChannel(org.Id, 77001))
	ownerInvite := f.invite(owner.Email)
	_, err = AcceptResellerBinding(ownerInvite.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindHasByok)
	require.NoError(t, RemoveOrgChannel(org.Id, 77001))

	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]any{"price_group": "negotiated"}))
	_, err = AcceptResellerBinding(ownerInvite.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindOrgNotEligible)
	require.NoError(t, UpdateOrganizationFields(org.Id, map[string]any{"price_group": "default"}))

	// The reseller's own administrator cannot become its customer.
	require.NoError(t, DB.Create(&ResellerAdmin{UserId: owner.Id, ResellerOrgId: f.reseller.Id, Status: OrgStatusActive}).Error)
	_, err = AcceptResellerBinding(ownerInvite.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindOwnDistributor)
	require.NoError(t, DB.Where("user_id = ?", owner.Id).Delete(&ResellerAdmin{}).Error)

	// Nor can whoever administers another reseller, with or without an
	// organization of their own.
	solo := f.user("bind-solo", 0)
	soloInvite := f.invite(solo.Email)
	for _, administrator := range []*User{owner, solo} {
		require.NoError(t, DB.Create(&ResellerAdmin{UserId: administrator.Id, ResellerOrgId: plain.Id, Status: OrgStatusActive}).Error)
	}
	_, err = AcceptResellerBinding(ownerInvite.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindIsDistributor)
	_, err = AcceptResellerBinding(soloInvite.Code, solo.Id, "", false)
	require.ErrorIs(t, err, ErrBindIsDistributor)
	require.NoError(t, DB.Where("reseller_org_id = ?", plain.Id).Delete(&ResellerAdmin{}).Error)

	// A person joins only from the standard user group, with no subscription
	// still running and no negative balance.
	subscription := &UserSubscription{UserId: solo.Id, Status: "active", EndTime: time.Now().Add(time.Hour).Unix()}
	require.NoError(t, DB.Create(subscription).Error)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", solo.Id).Update("group", "subscriber").Error)
	_, err = AcceptResellerBinding(soloInvite.Code, solo.Id, "", false)
	require.ErrorIs(t, err, ErrBindHasSubscription)
	require.NoError(t, DB.Model(subscription).Update("end_time", time.Now().Add(-time.Hour).Unix()).Error)
	_, err = AcceptResellerBinding(soloInvite.Code, solo.Id, "", false)
	require.ErrorIs(t, err, ErrBindUserGroup, "an ended subscription does not hold them back; the group does")
	require.NoError(t, DB.Model(&User{}).Where("id = ?", solo.Id).Updates(map[string]any{"group": "default", "quota": -5}).Error)
	_, err = AcceptResellerBinding(soloInvite.Code, solo.Id, "", false)
	require.ErrorIs(t, err, ErrBindNegativeBalance)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", solo.Id).Update("quota", 0).Error)
	_, err = ResellerBindOutlookFor(f.reseller.Id, solo.Id)
	require.NoError(t, err, "nothing holds them back any more")

	// An invitation nobody answered in time is gone, and is listed as expired.
	require.NoError(t, DB.Model(&ResellerBindRequest{}).Where("id = ?", ownerInvite.Id).Update("expires_at", time.Now().Add(-time.Minute).Unix()).Error)
	_, err = AcceptResellerBinding(ownerInvite.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindRequestGone)
	listed, err := ListResellerBindRequests(f.reseller.Id)
	require.NoError(t, err)
	statuses := map[int]string{}
	for _, row := range listed {
		statuses[row.Id] = row.Status
	}
	assert.Equal(t, BindStatusExpired, statuses[ownerInvite.Id])

	// The reseller withdraws an offer; the customer turns one down.
	withdrawn := f.invite(owner.Email)
	_, err = CloseResellerBindRequestAsReseller(f.reseller.Id, withdrawn.Id, 1, "")
	require.NoError(t, err)
	_, err = AcceptResellerBinding(withdrawn.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindRequestGone)
	declined := f.invite(owner.Email)
	_, err = CloseResellerBindRequestAsCustomer(declined.Id, member.Id)
	require.ErrorIs(t, err, ErrBindRequestGone, "someone else's invitation is not theirs to decline")
	closed, err := CloseResellerBindRequestAsCustomer(declined.Id, owner.Id)
	require.NoError(t, err)
	assert.Equal(t, BindStatusRejected, closed.Status)

	// An organization that already has a reseller must leave it first.
	bound, err := AcceptResellerBinding(f.invite(owner.Email).Code, owner.Id, "", false)
	require.NoError(t, err)
	require.Equal(t, BindStatusCompleted, bound.Status)
	_, err = AcceptResellerBinding(f.invite(owner.Email).Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindAlreadyCustomer)
}

// The other direction: a customer applies with the reseller's join code, the
// reseller answers with an offer, and the applicant confirms it.
func TestApplyingToAResellerWithItsJoinCode(t *testing.T) {
	f := newBindFixture(t)
	org, owner := f.ownedOrg("Bind Applicant")

	code, err := GetResellerJoinCode(f.reseller.Id)
	require.NoError(t, err)
	same, err := GetResellerJoinCode(f.reseller.Id)
	require.NoError(t, err)
	assert.Equal(t, code.Code, same.Code)

	off := false
	_, err = UpdateResellerJoinCode(f.reseller.Id, &off, false)
	require.NoError(t, err)
	_, err = ApplyToReseller(code.Code, owner.Id, "")
	require.ErrorIs(t, err, ErrJoinCodeInvalid)
	on := true
	rotated, err := UpdateResellerJoinCode(f.reseller.Id, &on, true)
	require.NoError(t, err)
	_, err = ApplyToReseller(code.Code, owner.Id, "")
	require.ErrorIs(t, err, ErrJoinCodeInvalid, "a replaced code stops working")

	application, err := ApplyToReseller(rotated.Code, owner.Id, "we use about 2k a month")
	require.NoError(t, err)
	assert.Equal(t, BindStatusPendingReseller, application.Status)
	assert.Equal(t, org.Id, application.CustomerOrgId)
	_, err = ApplyToReseller(rotated.Code, owner.Id, "")
	require.ErrorIs(t, err, ErrBindRequestPending)
	_, err = AcceptResellerBinding(application.Code, owner.Id, "", false)
	require.ErrorIs(t, err, ErrBindRequestGone, "there is no offer to accept yet")

	offered, err := OfferResellerBinding(f.reseller.Id, application.Id, 1, `{"claude-":0.95}`, "")
	require.NoError(t, err)
	assert.Equal(t, BindStatusPendingCustomer, offered.Status)
	waiting, err := OpenResellerBindRequestsOfUser(owner.Id)
	require.NoError(t, err)
	require.Len(t, waiting, 1)
	assert.Equal(t, map[string]float64{"claude-": 0.95}, waiting[0].Discounts)

	outsider := f.user("bind-outsider", 0)
	_, err = AcceptResellerBinding(application.Code, outsider.Id, "Outsider Org", false)
	require.ErrorIs(t, err, ErrBindRequestGone, "an application is confirmed by the applicant alone")

	done, err := AcceptResellerBinding(application.Code, owner.Id, "", false)
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, done.Status)
	assert.Equal(t, f.reseller.Id, f.resellerOf(org.Id))

	// The applicant may withdraw while the reseller has not answered.
	_, second := f.ownedOrg("Bind Second Applicant")
	pending, err := ApplyToReseller(rotated.Code, second.Id, "")
	require.NoError(t, err)
	_, err = CloseResellerBindRequestAsCustomer(pending.Id, second.Id)
	require.NoError(t, err)
	_, err = OfferResellerBinding(f.reseller.Id, pending.Id, 1, "", "")
	require.ErrorIs(t, err, ErrBindRequestGone)
}

// A person without an organization gets one on binding and owns it. A balance
// they bring along moves into its wallet in full, after the platform approves.
func TestBindingAPersonOpensTheirOrganization(t *testing.T) {
	f := newBindFixture(t)

	newcomer := f.user("bind-newcomer", 0)
	invite := f.invite(newcomer.Email)
	_, err := AcceptResellerBinding(invite.Code, newcomer.Id, "x", false)
	require.Error(t, err, "the organization needs a valid name")
	done, err := AcceptResellerBinding(invite.Code, newcomer.Id, "Newcomer Studio", false)
	require.NoError(t, err)
	require.Equal(t, BindStatusCompleted, done.Status)
	acc, err := GetOrgAccountByUser(newcomer.Id)
	require.NoError(t, err)
	require.NotNil(t, acc)
	assert.Equal(t, OrgRoleOwner, acc.Role)
	opened, err := GetOrganizationById(acc.OrgId)
	require.NoError(t, err)
	assert.Equal(t, "Newcomer Studio", opened.Name)
	assert.Equal(t, OrgFundingDirect, opened.FundingMode)
	assert.Equal(t, newcomer.Id, opened.OwnerUserId)
	assert.Equal(t, f.reseller.Id, f.resellerOf(opened.Id))

	saver := f.user("bind-saver", 4200)
	outlook, err := ResellerBindOutlookFor(f.reseller.Id, saver.Id)
	require.NoError(t, err)
	assert.False(t, outlook.HasOrg)
	assert.Equal(t, 4200, outlook.PersonalQuota)
	assert.False(t, outlook.NeedsReview, "a balance that was never paid for needs approval only when it is brought along")

	waiting, err := AcceptResellerBinding(f.invite(saver.Email).Code, saver.Id, "Saver Labs", true)
	require.NoError(t, err)
	require.Equal(t, BindStatusPendingPlatform, waiting.Status)
	none, err := GetOrgAccountByUser(saver.Id)
	require.NoError(t, err)
	assert.Nil(t, none, "nothing is opened before the platform approves")

	approved, err := ReviewResellerBinding(waiting.Id, 9, true, "")
	require.NoError(t, err)
	assert.Equal(t, 4200, approved.TransferQuota)
	saverAcc, err := GetOrgAccountByUser(saver.Id)
	require.NoError(t, err)
	require.NotNil(t, saverAcc)
	wallet, err := GetOrganizationById(saverAcc.OrgId)
	require.NoError(t, err)
	assert.Equal(t, 4200, wallet.WalletQuota)
	var left User
	require.NoError(t, DB.Select("id", "quota").First(&left, saver.Id).Error)
	assert.Zero(t, left.Quota)
	var moved CreditLedger
	require.NoError(t, DB.Where("to_org_id = ? AND type = ?", wallet.Id, LedgerTypeTransfer).First(&moved).Error)
	assert.Equal(t, 4200, moved.Quota)
}

// The platform opens an organization for a registered user without an
// application, with everything an approved application would do, and closes
// what the change makes moot.
func TestPlatformOpensAnOrganizationForAUser(t *testing.T) {
	f := newBindFixture(t)
	require.NoError(t, DB.Exec("DELETE FROM tokens").Error)

	// A person becomes the owner of a new enterprise. Their own balance stays.
	person := f.user("opened-enterprise", 700)
	app := &OrgApplication{UserId: person.Id, Type: OrgTypeEnterprise, OrgName: "Asked For Co"}
	require.NoError(t, CreateOrgApplication(app))
	code, err := GetResellerJoinCode(f.reseller.Id)
	require.NoError(t, err)
	joining, err := ApplyToReseller(code.Code, person.Id, "")
	require.NoError(t, err)

	org, err := OpenOrganizationForUser(person.Id, 1, " Opened Co ", OrgTypeEnterprise, "vip", "by sales")
	require.NoError(t, err)
	assert.Equal(t, "Opened Co", org.Name)
	assert.Equal(t, OrgTypeEnterprise, org.Type)
	assert.Equal(t, "vip", org.PriceGroup)
	assert.Equal(t, person.Id, org.OwnerUserId)
	assert.Equal(t, 0, org.WalletQuota)
	acc, err := GetOrgAccountByUser(person.Id)
	require.NoError(t, err)
	require.NotNil(t, acc)
	assert.Equal(t, org.Id, acc.OrgId)
	assert.Equal(t, OrgRoleOwner, acc.Role)
	var after User
	require.NoError(t, DB.First(&after, person.Id).Error)
	assert.Equal(t, 700, after.Quota, "the personal balance is not moved")

	// The pending application for this type is answered by it, and the request
	// to join a reseller as a person is withdrawn.
	gotApp, err := GetOrgApplicationById(app.Id)
	require.NoError(t, err)
	assert.Equal(t, OrgApplicationApproved, gotApp.Status)
	assert.Equal(t, org.Id, gotApp.OrgId)
	gotReq, err := GetResellerBindRequestById(joining.Id)
	require.NoError(t, err)
	assert.Equal(t, BindStatusRevoked, gotReq.Status)

	// A user who already belongs to an organization is refused, as is a name
	// already taken and a disabled user.
	_, err = OpenOrganizationForUser(person.Id, 1, "Second Co", OrgTypeEnterprise, "", "")
	require.Error(t, err)
	other := f.user("opened-other", 0)
	_, err = OpenOrganizationForUser(other.Id, 1, "opened co", OrgTypeEnterprise, "", "")
	require.ErrorIs(t, err, ErrOrgNameTaken)
	disabled := f.user("opened-disabled", 0)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", disabled.Id).Update("status", common.UserStatusDisabled).Error)
	_, err = OpenOrganizationForUser(disabled.Id, 1, "Disabled Co", OrgTypeEnterprise, "", "")
	require.Error(t, err)
	_, err = OpenOrganizationForUser(999999, 1, "Nobody Co", OrgTypeEnterprise, "", "")
	require.Error(t, err)

	// A person becomes the administrator of a new reseller: pinned to the
	// default price group, no paying account, personal keys stopped.
	seller := f.user("opened-reseller", 300)
	key := &Token{UserId: seller.Id, Key: "opened-reseller-key", Name: "own", Status: common.TokenStatusEnabled}
	require.NoError(t, DB.Create(key).Error)
	reseller, err := OpenOrganizationForUser(seller.Id, 1, "Opened Reseller", OrgTypeReseller, "vip", "")
	require.NoError(t, err)
	assert.Equal(t, OrgDefaultPriceGroup, reseller.PriceGroup)
	adminOrg, err := GetResellerAdminOrg(seller.Id)
	require.NoError(t, err)
	require.NotNil(t, adminOrg)
	assert.Equal(t, reseller.Id, adminOrg.Id)
	sellerAcc, err := GetOrgAccountByUser(seller.Id)
	require.NoError(t, err)
	assert.Nil(t, sellerAcc)
	var stopped Token
	require.NoError(t, DB.First(&stopped, key.Id).Error)
	assert.Equal(t, common.TokenStatusDisabled, stopped.Status)

	// One reseller per administrator; the roles are decoupled, so the owner of
	// an enterprise can still be given a reseller.
	_, err = OpenOrganizationForUser(seller.Id, 1, "Opened Reseller 2", OrgTypeReseller, "", "")
	require.Error(t, err)
	_, err = OpenOrganizationForUser(person.Id, 1, "Owners Reseller", OrgTypeReseller, "", "")
	require.NoError(t, err)
}

func TestPrepaidResellerBinding(t *testing.T) {
	f := newBindFixture(t)
	prepaidReseller := mustCreateOrg(t, "Prepaid Reseller", OrgTypeReseller, 0)
	joinCode, err := GetResellerJoinCode(prepaidReseller.Id)
	require.NoError(t, err)

	// Zero-balance, never-paid personal user can apply via join code and become a prepaid customer.
	freshUser := f.user("prepaid-fresh", 0)
	applied, err := ApplyToReseller(joinCode.Code, freshUser.Id, "new customer")
	require.NoError(t, err)
	offered, err := OfferResellerBinding(prepaidReseller.Id, applied.Id, 1, `{"claude":0.9}`, "")
	require.NoError(t, err)
	accepted, err := AcceptResellerBinding(offered.Code, freshUser.Id, "Fresh Prepaid Co", true)
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, accepted.Status)
	assert.False(t, accepted.NeedsReview)
	assert.False(t, accepted.TransferBalance)
	assert.Equal(t, prepaidReseller.Id, f.resellerOf(accepted.CustomerOrgId))
	createdOrg, err := GetOrganizationById(accepted.CustomerOrgId)
	require.NoError(t, err)
	assert.Empty(t, createdOrg.FundingMode)
	assert.Equal(t, 0, createdOrg.WalletQuota)

	// Zero-balance, never-paid existing enterprise org can also join a prepaid reseller.
	zeroOrg, zeroOwner := f.ownedOrg("Zero Prepaid Org")
	invite, err := CreateResellerBindInvite(prepaidReseller.Id, 1, zeroOwner.Email, `{"gpt":0.85}`, "")
	require.NoError(t, err)
	acceptedOrg, err := AcceptResellerBinding(invite.Code, zeroOwner.Id, "", false)
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, acceptedOrg.Status)
	boundOrg, err := GetOrganizationById(zeroOrg.Id)
	require.NoError(t, err)
	assert.Empty(t, boundOrg.FundingMode)

	// Accounts or orgs with balance or prior platform payments are refused.
	fundedUser := f.user("prepaid-funded", 100)
	_, err = ResellerBindOutlookFor(prepaidReseller.Id, fundedUser.Id)
	require.ErrorIs(t, err, ErrBindPrepaidZeroBalance)
	_, err = ApplyToReseller(joinCode.Code, fundedUser.Id, "")
	require.ErrorIs(t, err, ErrBindPrepaidZeroBalance)

	paidUser := f.user("prepaid-paid", 0)
	require.NoError(t, DB.Create(&TopUp{UserId: paidUser.Id, Status: common.TopUpStatusSuccess, Money: 10}).Error)
	_, err = ApplyToReseller(joinCode.Code, paidUser.Id, "")
	require.ErrorIs(t, err, ErrBindPrepaidZeroBalance)

	directOrg, directOwner := f.ownedOrg("Already Direct Org")
	require.NoError(t, UpdateOrganizationFields(directOrg.Id, map[string]any{"funding_mode": OrgFundingDirect}))
	_, err = ApplyToReseller(joinCode.Code, directOwner.Id, "")
	require.ErrorIs(t, err, ErrBindPrepaidZeroBalance)
}

func TestResellerBindInviteByUser(t *testing.T) {
	f := newBindFixture(t)

	// User without an email address.
	noEmail := &User{Username: "bind_noemail", Email: "", Status: common.UserStatusEnabled, AffCode: "bind-noemail-aff"}
	require.NoError(t, DB.Create(noEmail).Error)

	req, err := CreateResellerBindInviteByUser(f.reseller.Id, 1, noEmail, `{"gpt-":0.9}`, "")
	require.NoError(t, err)
	assert.Equal(t, noEmail.Id, req.CustomerUserId)
	assert.Empty(t, req.InvitedEmail)

	// Duplicate open invite to the same user is rejected.
	_, err = CreateResellerBindInviteByUser(f.reseller.Id, 1, noEmail, "", "")
	require.ErrorIs(t, err, ErrBindAlreadyInvited)

	// Unanswered invite appears in the user's open bind requests.
	openReqs, err := OpenResellerBindRequestsOfUser(noEmail.Id)
	require.NoError(t, err)
	require.Len(t, openReqs, 1)
	assert.Equal(t, req.Id, openReqs[0].Id)

	// Another user cannot accept this invitation.
	stranger := f.user("bind-uid-stranger", 0)
	_, err = AcceptResellerBinding(req.Code, stranger.Id, "Stranger Org", false)
	require.Error(t, err)

	// An unanswered invite from another reseller must NOT block accepting this one.
	rival := mustCreateOrg(t, "Bind Rival Reseller", OrgTypeReseller, 0)
	require.NoError(t, UpdateOrganizationFields(rival.Id, map[string]any{"direct_pay_enabled": true}))
	_, err = CreateResellerBindInviteByUser(rival.Id, 1, noEmail, "", "")
	require.NoError(t, err)

	done, err := AcceptResellerBinding(req.Code, noEmail.Id, "NoEmail Org", false)
	require.NoError(t, err)
	assert.Equal(t, BindStatusCompleted, done.Status)
	assert.Equal(t, f.reseller.Id, f.resellerOf(done.CustomerOrgId))
}
