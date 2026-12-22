package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func RequestDistributorManagement(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	org, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		Reason string `json:"reason" binding:"max=255"`
	}
	if c.ShouldBindJSON(&req) != nil {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if err := model.RequestDistributorManagement(org.Id, c.GetInt("id"), req.Reason); err != nil {
		distributorFailure(c, err)
		return
	}
	model.NotifyPlatformAdmins(common.NewMessage("{{org}} requested secondary distributor management", map[string]any{"org": org.Name}))
	common.ApiSuccess(c, nil)
}

func AdminReviewDistributorManagement(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	id, err := strconv.Atoi(c.Param("id"))
	var req struct {
		Approve *bool  `json:"approve" binding:"required"`
		Note    string `json:"note" binding:"max=255"`
	}
	if err != nil || id <= 0 || c.ShouldBindJSON(&req) != nil {
		distributorFailure(c, model.ErrDistributor)
		return
	}
	if err := model.ReviewDistributorManagement(id, c.GetInt("id"), *req.Approve, req.Note); err != nil {
		distributorFailure(c, err)
		return
	}
	if app, err := model.GetOrgApplicationById(id); err == nil && app != nil {
		msg := "Secondary distributor management was declined for {{org}}"
		if *req.Approve {
			msg = "Secondary distributor management was approved for {{org}}"
			model.RecordOrgAudit(app.OrgId, c.GetInt("id"), "org.update", "org:"+strconv.Itoa(app.OrgId), `{"manage_children":true}`)
		}
		model.NotifyUsers([]int{app.UserId}, common.NewMessage(msg, map[string]any{"org": app.OrgName}))
	}
	common.ApiSuccess(c, nil)
}
