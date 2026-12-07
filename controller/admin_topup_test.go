package controller

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWonderGateTopUpRecoveryDatabaseMatrix(t *testing.T) {
	originalTransport := http.DefaultTransport
	sandbox, merchant, secret := setting.WonderGateSandbox, setting.WonderGateSandboxMerchantId, setting.WonderGateSandboxSecretKey
	oldQuotaUnit := common.QuotaPerUnit
	t.Cleanup(func() {
		http.DefaultTransport = originalTransport
		setting.WonderGateSandbox, setting.WonderGateSandboxMerchantId, setting.WonderGateSandboxSecretKey = sandbox, merchant, secret
		common.QuotaPerUnit = oldQuotaUnit
	})
	setting.WonderGateSandbox, setting.WonderGateSandboxMerchantId, setting.WonderGateSandboxSecretKey = true, "test-merchant", "test-secret"
	common.QuotaPerUnit = 500000

	const syncPath = "/api/admin/topup-orders/wondergate-resync"
	const completePath = "/api/user/topup/complete"
	for _, dialect := range []struct{ name, env string }{{"sqlite", ""}, {"mysql", "TEST_MYSQL_DSN"}, {"postgres", "TEST_POSTGRES_DSN"}} {
		t.Run(dialect.name, func(t *testing.T) {
			dsn := os.Getenv(dialect.env)
			if dialect.env != "" && dsn == "" {
				t.Skip("set " + dialect.env + " to run this database")
			}
			db := modelManagementDB(t, dialect.name, dsn)
			require.NoError(t, db.AutoMigrate(&model.TopUp{}, &model.OrgAccount{}, &model.CustomNotification{}, &model.Log{}))

			for i, tc := range []struct {
				name        string
				path        string
				localStatus string
				gatewayCode int
				paidAmount  string
				wrongID     bool
				reversed    bool
				credited    bool
				wantOK      bool
				wantAction  string
			}{
				{"sync recovers a failed order", syncPath, common.TopUpStatusFailed, service.WonderGateCodeTransactionSuccess, "2.00", false, false, true, true, "credited"},
				{"manual complete verifies and recovers a failed order", completePath, common.TopUpStatusFailed, service.WonderGateCodeTransactionSuccess, "2.00", false, false, true, true, ""},
				{"manual complete cannot credit a pending payment", completePath, common.TopUpStatusPending, service.WonderGateCodeTransactionPending, "", false, false, false, false, ""},
				{"sync leaves a declined attempt retryable", syncPath, common.TopUpStatusPending, service.WonderGateCodeTransactionDeclined, "", false, false, false, true, "none"},
				{"sync rejects another order approval", syncPath, common.TopUpStatusFailed, service.WonderGateCodeTransactionSuccess, "2.00", true, false, false, false, ""},
				{"manual complete rejects an amount mismatch", completePath, common.TopUpStatusFailed, service.WonderGateCodeTransactionSuccess, "1.00", false, false, false, false, ""},
				{"sync rejects an order already reversed", syncPath, common.TopUpStatusFailed, service.WonderGateCodeTransactionSuccess, "2.00", false, true, false, false, ""},
			} {
				t.Run(tc.name, func(t *testing.T) {
					user := model.User{Username: fmt.Sprintf("wonder-test-%d", i), AffCode: fmt.Sprintf("wg%02d", i), Status: common.UserStatusEnabled}
					require.NoError(t, db.Create(&user).Error)
					order := model.TopUp{TradeNo: fmt.Sprintf("WG-RECOVERY-%d", i), UserId: user.Id, Amount: 2,
						Money: 2, Status: tc.localStatus, PaymentMethod: model.PaymentMethodWonderGate,
						PaymentProvider: model.PaymentProviderWonderGate, CreateTime: time.Now().AddDate(0, -2, 0).Unix()}
					if tc.reversed {
						order.CompleteTime = order.CreateTime + 60
					}
					require.NoError(t, db.Create(&order).Error)
					calls := 0
					http.DefaultTransport = emailHTTPTransport(func(req *http.Request) (*http.Response, error) {
						calls++
						assert.Equal(t, "/search/list/order", req.URL.Path)
						assert.Equal(t, order.TradeNo, req.URL.Query().Get("transactionId"))
						const layout = "2006-01-02 15:04:05"
						start, err := time.ParseInLocation(layout, req.URL.Query().Get("startDate"), time.Local)
						assert.NoError(t, err)
						end, err := time.ParseInLocation(layout, req.URL.Query().Get("endingDate"), time.Local)
						assert.NoError(t, err)
						assert.Equal(t, 28*24*time.Hour, end.Sub(start))
						transaction := order.TradeNo
						if tc.wrongID {
							transaction = "another-approved-order"
						}
						body, err := common.Marshal(map[string]any{"code": 121, "data": []map[string]any{{
							"code": tc.gatewayCode, "transactionId": transaction,
							"transactionAmount": tc.paidAmount, "transactionCurrency": setting.WonderGateCurrency,
						}}})
						if err != nil {
							return nil, err
						}
						return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(body)), Header: http.Header{}}, nil
					})
					t.Cleanup(func() { http.DefaultTransport = originalTransport })
					handler := gin.HandlerFunc(AdminResyncWonderGateOrder)
					if tc.path == completePath {
						handler = AdminCompleteTopUp
					}
					var reply struct {
						Success bool
						Data    struct{ Action string }
					}
					body := map[string]string{"trade_no": order.TradeNo}
					modelManagementRequest(t, handler, http.MethodPost, tc.path, body, &reply)
					require.Equal(t, tc.wantOK, reply.Success)
					assert.Equal(t, tc.wantAction, reply.Data.Action)
					assert.Equal(t, 1, calls)
					wantStatus, wantQuota := tc.localStatus, 0
					if tc.credited {
						wantStatus, wantQuota = common.TopUpStatusSuccess, 1000000
						modelManagementRequest(t, handler, http.MethodPost, tc.path, body, &reply)
						require.True(t, reply.Success)
					}
					require.NoError(t, db.First(&user, user.Id).Error)
					assert.Equal(t, wantQuota, user.Quota)
					fresh := model.GetTopUpByTradeNo(order.TradeNo)
					require.NotNil(t, fresh)
					assert.Equal(t, wantStatus, fresh.Status)
					var logs int64
					require.NoError(t, db.Model(&model.Log{}).Where("user_id = ? AND type = ?", user.Id, model.LogTypeTopup).Count(&logs).Error)
					if tc.credited {
						assert.EqualValues(t, 1, logs)
					} else {
						assert.Zero(t, logs)
					}
				})
			}
		})
	}
}
