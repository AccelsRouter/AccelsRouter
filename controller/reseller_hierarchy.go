package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func MyDistributorOffers(c *gin.Context) {
	rows, err := model.DistributorOffers(c.GetInt("id"))
	if err != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, rows)
}

func ResolveDistributorOffer(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	var req struct {
		Id     int   `json:"id"`
		Accept *bool `json:"accept"`
	}
	if c.ShouldBindJSON(&req) != nil || req.Id <= 0 || req.Accept == nil || model.ResolveSubResellerOffer(req.Id, c.GetInt("id"), *req.Accept) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, true)
}

func MySubResellers(c *gin.Context) {
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	if p.ParentResellerId != 0 {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	rows, err := model.SubResellers(p.Id)
	if err != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	pending, err := model.PendingDistributorOffers(p.Id)
	if err != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, gin.H{"children": rows, "pending": pending})
}

func CancelDistributorOffer(c *gin.Context) {
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		ID int `json:"id"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil || req.ID <= 0 || model.CancelDistributorOffer(p.Id, c.GetInt("id"), req.ID) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, true)
}

func InviteSubReseller(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		User    int    `json:"user_id"`
		Name    string `json:"name"`
		Percent int    `json:"percent"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil || model.InviteSubReseller(p.Id, c.GetInt("id"), req.User, req.Name, req.Percent) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, true)
}

func GrantSubReseller(c *gin.Context) {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	p, ok := callerReseller(c)
	if !ok {
		return
	}
	var req struct {
		Child   int    `json:"child_id"`
		Quota   int    `json:"quota"`
		Request string `json:"request_id"`
	}
	if p.ParentResellerId != 0 || c.ShouldBindJSON(&req) != nil || model.GrantSubReseller(p.Id, req.Child, c.GetInt("id"), req.Quota, req.Request) != nil {
		common.ApiErrorT(c, "Distributor operation unavailable")
		return
	}
	common.ApiSuccess(c, true)
}
