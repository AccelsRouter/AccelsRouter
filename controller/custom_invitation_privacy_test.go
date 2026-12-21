package controller

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestInvitationPrivacy(t *testing.T) {
	server, account := common.SMTPServer, common.SMTPAccount
	common.SMTPServer, common.SMTPAccount = "", ""
	t.Cleanup(func() { common.SMTPServer, common.SMTPAccount = server, account })
	for _, dialect := range []struct{ kind, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.kind, func(t *testing.T) {
			if dialect.env != "" && os.Getenv(dialect.env) == "" {
				t.Skip("database not configured")
			}
			db := modelManagementDB(t, dialect.kind, os.Getenv(dialect.env))
			require.NoError(t, db.AutoMigrate(&model.Organization{}, &model.OrgAccount{}, &model.OrgInvitation{}, &model.ResellerAdmin{}, &model.ResellerBindRequest{}, &model.OrgAuditLog{}, &model.CustomNotification{}, &model.ResellerCustomerLink{}, &model.ResellerRouting{}))
			org := model.Organization{Name: "Org", Type: model.OrgTypeEnterprise, Status: model.OrgStatusActive}
			reseller := model.Organization{Name: "Distributor", Type: model.OrgTypeReseller, Status: model.OrgStatusActive}
			require.NoError(t, db.Create(&org).Error)
			require.NoError(t, db.Create(&reseller).Error)
			require.NoError(t, db.Create(&model.OrgAccount{OrgId: org.Id, UserId: 1, Role: model.OrgRoleOwner, Status: model.OrgStatusActive}).Error)
			require.NoError(t, db.Create(&model.ResellerAdmin{ResellerOrgId: reseller.Id, UserId: 1, Status: model.OrgStatusActive}).Error)
			users := []model.User{
				{Id: 1, Username: "owner", AffCode: "own"},
				{Id: 2, Username: "private_user", Email: "private@example.org", AffCode: "priv"},
				{Id: 3, Username: "disabled", Status: common.UserStatusDisabled, AffCode: "dis"},
			}
			require.NoError(t, db.Create(&users).Error)
			target := users[1]
			call := func(handler gin.HandlerFunc, uid int, body, code string) string {
				recorder := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(recorder)
				c.Set("id", uid)
				method := http.MethodGet
				if body != "" {
					method = http.MethodPost
				}
				c.Request = httptest.NewRequest(method, "/?code="+code, strings.NewReader(body))
				c.Request.Header.Set("Content-Type", "application/json")
				handler(c)
				result := recorder.Body.String()
				require.True(t, gjson.Valid(result))
				assert.NotContains(t, result, target.Email)
				assert.NotContains(t, result, target.Username)
				return result
			}
			missing := call(CreateMyOrgInvitation, 1, `{"invited_user_id":999}`, "")
			require.False(t, gjson.Get(missing, "success").Bool())
			assert.Equal(t, missing, call(CreateMyOrgInvitation, 1, `{"invited_user_id":3}`, ""))
			assert.Equal(t, missing, call(CreateMyOrgInvitation, 1, `{"invited_user_id":1}`, ""))
			assert.Equal(t, missing, call(InviteExistingCustomer, 1, `{"user_id":3}`, ""))
			assert.Equal(t, missing, call(InviteExistingCustomer, 1, `{"user_id":999}`, ""))
			created := call(CreateMyOrgInvitation, 1, `{"invited_user_id":2}`, "")
			require.True(t, gjson.Get(created, "success").Bool(), created)
			var inv model.OrgInvitation
			require.NoError(t, db.First(&inv).Error)
			assert.Empty(t, inv.InvitedEmail)
			assert.Empty(t, inv.InvitedUsername)
			require.NoError(t, db.Model(&inv).Updates(map[string]any{"invited_email": target.Email, "invited_username": target.Username}).Error)
			assert.True(t, gjson.Get(call(ListMyOrgInvitations, 1, "", ""), "success").Bool())
			denied := call(PreviewOrgInvitation, 1, "", inv.Code)
			assert.Equal(t, call(PreviewOrgInvitation, 1, "", "invalid"), denied)
			assert.True(t, gjson.Get(call(PreviewOrgInvitation, 2, "", inv.Code), "success").Bool())
			require.NoError(t, db.Model(&inv).Update("expires_at", time.Now().Unix()-1).Error)
			assert.Equal(t, denied, call(PreviewOrgInvitation, 2, "", inv.Code))
			created = call(InviteExistingCustomer, 1, `{"username":"private_user"}`, "")
			require.True(t, gjson.Get(created, "success").Bool(), created)
			var bind model.ResellerBindRequest
			require.NoError(t, db.First(&bind).Error)
			assert.Empty(t, bind.InvitedEmail)
			assert.Equal(t, 2, bind.CustomerUserId)
			require.NoError(t, db.Model(&bind).Update("invited_email", target.Email).Error)
			assert.True(t, gjson.Get(call(ListMyResellerBindRequests, 1, "", ""), "success").Bool())
			assert.Equal(t, bind.Id, int(gjson.Get(call(ListMyResellerBindings, 2, "", ""), "data.0.id").Int()))
			var audit model.OrgAuditLog
			require.NoError(t, db.Where("action = ?", "bind.invite").First(&audit).Error)
			assert.Equal(t, "user:2", audit.Detail)
			require.NoError(t, db.Model(&audit).Update("detail", target.Email).Error)
			rows, _, err := model.ListOrgAuditLogs(reseller.Id, 0, 20)
			require.NoError(t, err)
			require.Len(t, rows, 1)
			assert.Empty(t, rows[0].Detail)
		})
	}
}
