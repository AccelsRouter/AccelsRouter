package controller

import (
	"net/http"
	"regexp"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

var usageBodyRequestID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// GetUsageBodyStructure serves the structure recorded for one request. It is
// admin-only and separate from log lists/exports so cached structure never
// reaches end users; recording itself is opt-in per API key.
func GetUsageBodyStructure(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	if c.GetInt("role") < common.RoleAdminUser {
		c.Status(http.StatusForbidden)
		return
	}
	requestID := c.Param("request_id")
	if !usageBodyRequestID.MatchString(requestID) {
		common.ApiErrorT(c, "Invalid request ID")
		return
	}
	record, err := service.GetUsageBodyRecord(c.Request.Context(), requestID)
	if err != nil {
		common.ApiErrorT(c, "Failed to load body structures")
		return
	}
	common.ApiSuccess(c, record)
}
