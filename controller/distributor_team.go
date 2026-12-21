package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func ListDistributorTeamInvites(c *gin.Context) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	if !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	sentOrg := 0
	if c.Query("sent") == "true" {
		org, ok := callerReseller(c)
		if !ok {
			return
		}
		if org.OwnerUserId != identity.UserID {
			distributorFailure(c, model.ErrDistributor)
			return
		}
		sentOrg = org.Id
	}
	invites, err := model.DistributorTeamInvites(identity.UserID, sentOrg)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, invites)
}

func ManageDistributorTeam(c *gin.Context) {
	identity, ok := middleware.GetSessionAuthIdentity(c)
	var req model.DistributorTeamAction
	if !ok || c.ShouldBindJSON(&req) != nil || req.OrgId <= 0 || req.Target <= 0 {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	switch req.Action {
	case "invite", "cancel", "remove":
		org, ok := callerReseller(c)
		if !ok {
			return
		}
		if org.Id != req.OrgId || org.OwnerUserId != identity.UserID {
			distributorFailure(c, model.ErrDistributor)
			return
		}
	case "accept", "decline":
	default:
		distributorFailure(c, model.ErrDistributor)
		return
	}
	payload, err := common.Marshal(req)
	if err != nil {
		distributorFailure(c, err)
		return
	}
	if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeDistributorTeam, Context: payload}) == nil {
		return
	}
	if err := model.ManageDistributorTeam(identity, req); err != nil {
		common.SysLog(common.LogText("Distributor team operation denied for user %d on organization %d", identity.UserID, req.OrgId))
		distributorFailure(c, err)
		return
	}
	common.ApiSuccess(c, true)
}
