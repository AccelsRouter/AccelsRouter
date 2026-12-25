package router

import (
	"net/http"

	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/service/authz"

	// Import oauth package to register providers via init()
	_ "github.com/QuantumNous/new-api/oauth"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

func SetApiRouter(router *gin.Engine) {
	apiRouter := router.Group("/api")
	apiRouter.Use(middleware.RouteTag("api"))
	apiRouter.Use(gzip.Gzip(gzip.DefaultCompression))
	apiRouter.Use(middleware.AccessTokenAudit())
	apiRouter.Use(middleware.BodyStorageCleanup()) // 清理请求体存储
	apiRouter.Use(middleware.GlobalAPIRateLimit())
	anonymousRequestBodyLimit := middleware.AnonymousRequestBodyLimit()
	{
		apiRouter.GET("/setup", controller.GetSetup)
		apiRouter.POST("/setup", anonymousRequestBodyLimit, controller.PostSetup)
		apiRouter.GET("/status", controller.GetStatus)
		// Provisioned customer account activation (public, code from the email).
		apiRouter.GET("/organization/activation", controller.PreviewOrgActivation)
		apiRouter.POST("/organization/activation", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ActivateOrgAccount)
		apiRouter.GET("/uptime/status", controller.GetUptimeKumaStatus)
		apiRouter.GET("/models", middleware.UserAuth(), controller.DashboardListModels)
		apiRouter.GET("/status/test", middleware.AdminAuth(), controller.TestStatus)
		apiRouter.GET("/notice", controller.GetNotice)
		apiRouter.GET("/user-agreement", controller.GetUserAgreement)
		apiRouter.GET("/privacy-policy", controller.GetPrivacyPolicy)
		apiRouter.GET("/about", controller.GetAbout)
		//apiRouter.GET("/midjourney", controller.GetMidjourney)
		apiRouter.GET("/home_page_content", controller.GetHomePageContent)
		apiRouter.GET("/pricing", middleware.DisableCache(), middleware.HeaderNavModuleAuth("pricing"), controller.GetPricing)
		perfMetricsRoute := apiRouter.Group("/perf-metrics")
		perfMetricsRoute.Use(middleware.DisableCache(), middleware.HeaderNavModulePublicOrUserAuth("pricing"))
		{
			perfMetricsRoute.GET("/summary", controller.GetPerfMetricsSummary)
			perfMetricsRoute.GET("", controller.GetPerfMetrics)
		}
		apiRouter.GET("/rankings", middleware.HeaderNavModuleAuth("rankings"), controller.GetRankings)
		apiRouter.GET("/verification", middleware.DisableCache(), middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), controller.SendEmailVerification)
		apiRouter.GET("/reset_password", middleware.DisableCache(), middleware.CriticalRateLimit(), middleware.EmailVerificationRateLimit(), middleware.TurnstileCheck(), controller.SendPasswordResetEmail)
		apiRouter.POST("/user/reset", middleware.DisableCache(), middleware.CriticalRateLimit(), anonymousRequestBodyLimit, controller.ResetPassword)
		// OAuth routes - specific routes must come before :provider wildcard
		apiRouter.POST("/oauth/state", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), anonymousRequestBodyLimit, controller.GenerateOAuthCode)
		apiRouter.POST("/oauth/email/bind/start", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.EmailVerificationRateLimit(), middleware.DisableCache(), controller.EmailBindStart)
		apiRouter.POST("/oauth/email/bind/resend", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.EmailVerificationRateLimit(), middleware.DisableCache(), controller.EmailBindResend)
		apiRouter.POST("/oauth/email/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("account-security"), middleware.DisableCache(), controller.EmailBind)
		// WeChat uses its existing authorization-code service.
		apiRouter.GET("/oauth/wechat", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.WeChatAuth)
		apiRouter.POST("/oauth/wechat/bind", middleware.UserAuth(), middleware.CriticalRateLimit(), controller.WeChatBind)
		apiRouter.GET("/oauth/telegram/login", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		apiRouter.POST("/oauth/telegram/bind/start", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		apiRouter.GET("/oauth/telegram/bind/:flow_token", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.TelegramLegacyAuth)
		// Standard OAuth providers (GitHub, Discord, OIDC, LinuxDO, Telegram) - unified route
		apiRouter.GET("/oauth/:provider", middleware.CriticalRateLimit(), middleware.DisableCache(), middleware.TryUserAuth(), controller.HandleOAuth)
		apiRouter.GET("/ratio_config", middleware.CriticalRateLimit(), controller.GetRatioConfig)

		apiRouter.POST("/stripe/webhook", anonymousRequestBodyLimit, controller.StripeWebhook)
		apiRouter.POST("/creem/webhook", anonymousRequestBodyLimit, controller.CreemWebhook)
		apiRouter.POST("/waffo/webhook", anonymousRequestBodyLimit, controller.WaffoWebhook)
		// :env separates test vs prod URLs so the operator can register each
		// in Pancake's matching webhook slot; handler enforces env match.
		apiRouter.POST("/waffo-pancake/webhook/:env", anonymousRequestBodyLimit, controller.WaffoPancakeWebhook)
		apiRouter.POST("/wondergate/webhook", anonymousRequestBodyLimit, controller.WonderGateWebhook)

		// Enterprise inquiry form proxies to Lark webhook.
		apiRouter.POST("/enterprise-inquiry", middleware.CriticalRateLimit(), controller.PostEnterpriseInquiry)

		// Universal secure verification routes
		apiRouter.GET("/verify/methods", middleware.UserAuth(), middleware.DisableCache(), controller.GetVerificationMethods)
		apiRouter.POST("/verify", middleware.UserAuth(), middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.UniversalVerify)

		// Fork: public preview requires the emailed one-time code; acceptance and
		// creation still require the invited identity (or password registration).
		apiRouter.GET("/distributor/invitation", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.PreviewEmailDistributorOffer)

		userRoute := apiRouter.Group("/user")
		{
			userRoute.POST("/auth/refresh", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.RefreshAuth)
			userRoute.POST("/auth/logout", middleware.SessionCookieOriginGuard(), middleware.CriticalRateLimit(), middleware.DisableCache(), controller.AuthLogout)
			userRoute.POST("/register", middleware.CriticalRateLimit(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Register)
			userRoute.GET("/login/encryption-key", middleware.DisableCache(), controller.GetPasswordEncryptionKey)
			userRoute.POST("/login", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, middleware.TurnstileCheck(), controller.Login)
			userRoute.POST("/login/2fa", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.Verify2FALogin)
			userRoute.POST("/login/verify", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.VerifyLogin)
			userRoute.POST("/login/passkey/begin", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.LoginPasskeyBegin)
			userRoute.POST("/login/passkey/finish", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.LoginPasskeyFinish)
			userRoute.POST("/passkey/login/begin", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginBegin)
			userRoute.POST("/passkey/login/finish", middleware.CriticalRateLimit(), middleware.DisableCache(), anonymousRequestBodyLimit, controller.PasskeyLoginFinish)
			//userRoute.POST("/tokenlog", middleware.CriticalRateLimit(), controller.TokenLog)
			userRoute.POST("/epay/notify", anonymousRequestBodyLimit, controller.EpayNotify)
			userRoute.GET("/epay/notify", controller.EpayNotify)
			userRoute.GET("/groups", controller.GetUserGroups)

			selfRoute := userRoute.Group("/")
			selfRoute.Use(middleware.DisableCache(), middleware.UserAuth())
			{
				selfRoute.GET("/sessions", middleware.DisableCache(), controller.GetLoginSessions)
				selfRoute.DELETE("/sessions/:sid", middleware.DisableCache(), controller.DeleteLoginSession)
				selfRoute.POST("/sessions/revoke-others", middleware.DisableCache(), controller.RevokeOtherLoginSessions)
				selfRoute.GET("/self/groups", controller.GetUserGroups)
				selfRoute.GET("/self", controller.GetSelf)
				selfRoute.GET("/models", controller.GetUserModels)
				selfRoute.PUT("/self", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.UpdateSelf)
				selfRoute.DELETE("/self", middleware.DisableCache(), controller.DeleteSelf)
				accessTokenRoute := selfRoute.Group("/access_tokens")
				accessTokenRoute.Use(middleware.DisableCache())
				{
					accessTokenRoute.GET("", controller.ListAccessTokens)
					accessTokenRoute.GET("/catalog", controller.GetAccessTokenCatalog)
					accessTokenRoute.GET("/scopes", controller.GetAccessTokenScopes)
					accessTokenRoute.POST("", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.CreateAccessToken)
					accessTokenRoute.PATCH("/:id", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.UpdateAccessToken)
					accessTokenRoute.DELETE("/:id", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.DeleteAccessToken)
					accessTokenRoute.DELETE("/legacy", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("access-token"), controller.RevokeLegacyAccessToken)
				}
				selfRoute.GET("/passkey", controller.PasskeyStatus)
				selfRoute.POST("/passkey/register/begin", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyRegisterBegin)
				selfRoute.POST("/passkey/register/finish", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyRegisterFinish)
				selfRoute.POST("/passkey/verify/begin", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyVerifyBegin)
				selfRoute.POST("/passkey/verify/finish", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.PasskeyVerifyFinish)
				selfRoute.DELETE("/passkey", middleware.DisableCache(), controller.PasskeyDelete)
				selfRoute.GET("/aff", controller.GetAffCode)
				selfRoute.GET("/invitees", controller.GetInvitedUsers)
				selfRoute.GET("/topup/info", controller.GetTopUpInfo)
				selfRoute.GET("/topup/self", controller.GetUserTopUps)
				// fork: Require2FAEnabled gates every money-in path so funds
				// can only be added to accounts protected by a second factor.
				// BlockResellerCustomer bars reseller-provisioned customers from
				// self-funding a personal balance (their credit comes from the
				// reseller wallet); it backs the hidden customer-console controls.
				selfRoute.POST("/topup", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), middleware.Require2FAEnabled(), controller.TopUp)
				selfRoute.POST("/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestEpay)
				selfRoute.POST("/amount", controller.RequestAmount)
				selfRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestStripePay)
				selfRoute.POST("/stripe/amount", controller.RequestStripeAmount)
				selfRoute.POST("/creem/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestCreemPay)
				selfRoute.POST("/waffo/amount", controller.RequestWaffoAmount)
				selfRoute.POST("/waffo/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestWaffoPay)
				selfRoute.POST("/waffo-pancake/amount", controller.RequestWaffoPancakeAmount)
				selfRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestWaffoPancakePay)
				selfRoute.POST("/wondergate/amount", controller.RequestWonderGateAmount)
				selfRoute.POST("/wondergate/pay", middleware.CriticalRateLimit(), middleware.OrgTopUpGate(), middleware.Require2FAEnabled(), controller.RequestWonderGatePay)
				selfRoute.POST("/aff_transfer", middleware.UserCriticalRateLimit("aff-transfer"), controller.TransferAffQuota)
				selfRoute.PUT("/setting", controller.UpdateUserSetting)
				// Fork: what the console tells the user about (top-ups,
				// organization membership, answers to their requests).
				selfRoute.GET("/notifications", controller.ListMyNotifications)
				selfRoute.POST("/notifications/read", controller.ReadMyNotifications)

				// 2FA routes
				selfRoute.GET("/2fa/status", controller.Get2FAStatus)
				selfRoute.POST("/2fa/setup", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.Setup2FA)
				selfRoute.POST("/2fa/enable", middleware.UserCriticalRateLimit("security-verification"), middleware.DisableCache(), controller.Enable2FA)
				selfRoute.POST("/2fa/disable", middleware.DisableCache(), controller.Disable2FA)
				selfRoute.POST("/2fa/backup_codes", middleware.DisableCache(), controller.RegenerateBackupCodes)

				// Check-in routes
				selfRoute.GET("/checkin", controller.GetCheckinStatus)
				selfRoute.POST("/checkin", middleware.TurnstileCheck(), controller.DoCheckin)

				// Custom OAuth bindings
				selfRoute.GET("/oauth/bindings", controller.GetUserOAuthBindings)
				selfRoute.DELETE("/oauth/bindings/:provider_id", controller.UnbindCustomOAuth)
			}

			adminRoute := userRoute.Group("/")
			adminRoute.Use(middleware.AdminAuth())
			{
				adminRoute.GET("/", controller.GetAllUsers)
				adminRoute.GET("/export", middleware.CriticalRateLimit(), controller.ExportUsers)
				adminRoute.GET("/topup", controller.GetAllTopUps)
				adminRoute.POST("/topup/complete", controller.AdminCompleteTopUp)
				adminRoute.GET("/search", controller.SearchUsers)
				adminRoute.GET("/:id/oauth/bindings", controller.GetUserOAuthBindingsByAdmin)
				adminRoute.DELETE("/:id/oauth/bindings/:provider_id", controller.UnbindCustomOAuthByAdmin)
				adminRoute.DELETE("/:id/bindings/:binding_type", controller.AdminClearUserBinding)
				adminRoute.GET("/:id/channel-bindings", controller.ListUserChannelBindings)
				adminRoute.POST("/:id/channel-bindings", controller.UpsertUserChannelBinding)
				adminRoute.DELETE("/:id/channel-bindings/:channelId", controller.DeleteUserChannelBindingsForChannel)
				adminRoute.DELETE("/:id/channel-bindings/:channelId/:modelName", controller.DeleteUserChannelBinding)
				adminRoute.GET("/:id", controller.GetUser)
				adminRoute.POST("/", controller.CreateUser)
				adminRoute.POST("/manage", controller.ManageUser)
				adminRoute.PUT("/", controller.UpdateUser)
				adminRoute.DELETE("/:id", controller.DeleteUser)
				adminRoute.DELETE("/:id/reset_passkey", controller.AdminResetPasskey)

				// Admin 2FA routes
				adminRoute.GET("/2fa/stats", controller.Admin2FAStats)
				adminRoute.DELETE("/:id/2fa", controller.AdminDisable2FA)
			}
		}

		// Fork: organization system (enterprise / reseller). Admin group manages
		// orgs and invoiced credit; the org console (UserAuth) lets org
		// owners/admins manage their own members/customers/workspaces/BYOK.
		inflightRoute := apiRouter.Group("/admin/inflight")
		inflightRoute.Use(middleware.AdminAuth())
		{
			inflightRoute.GET("", controller.AdminInflight)
		}
		reconRoute := apiRouter.Group("/admin/reconciliation")
		reconRoute.Use(middleware.AdminAuth())
		{
			reconRoute.GET("", controller.AdminGetReconciliation)
			reconRoute.GET("/export", controller.AdminExportReconciliation)
			reconRoute.POST("/upstream-bill", controller.AdminCompareUpstreamBill)
			reconRoute.POST("/byteplus-bill", controller.AdminCompareBytePlusBill)
			reconRoute.GET("/byteplus-credentials", controller.AdminGetBytePlusBillCredentials)       // Fork: per-channel BytePlus billing AK/SK status
			reconRoute.DELETE("/byteplus-credentials", controller.AdminDeleteBytePlusBillCredentials) // Fork: clear per-channel BytePlus billing AK/SK
			reconRoute.POST("/alibaba-bill", controller.AdminCompareAlibabaBill)
			reconRoute.POST("/miorouter-bill", controller.AdminCompareMioRouterBill)                   // Fork: pull MioRouter Account API history bill
			reconRoute.GET("/miorouter-credentials", controller.AdminGetMioRouterBillCredentials)       // Fork: per-channel MioRouter Account API key status
			reconRoute.DELETE("/miorouter-credentials", controller.AdminDeleteMioRouterBillCredentials) // Fork: clear per-channel MioRouter Account API key
			// The finance view: receipts, revenue, reseller payables, balances.
			reconRoute.GET("/finance", controller.AdminGetFinanceReport)
		}
		// Reseller commission settlement: monthly items, corrections, payouts.
		settlementRoute := apiRouter.Group("/admin")
		settlementRoute.Use(middleware.AdminAuth())
		{
			settlementRoute.GET("/reseller-settlements", controller.AdminListResellerSettlements)
			settlementRoute.GET("/reseller-settlements/export", controller.AdminExportResellerSettlements)
			settlementRoute.POST("/reseller-settlements/close", middleware.CriticalRateLimit(), controller.AdminCloseResellerSettlements)
			settlementRoute.POST("/reseller-settlements/clawback", middleware.CriticalRateLimit(), controller.AdminClawbackResellerDebt)
			settlementRoute.GET("/reseller-adjustments", controller.AdminListResellerSettlementAdjustments)
			settlementRoute.POST("/reseller-adjustments", middleware.CriticalRateLimit(), controller.AdminAddResellerSettlementAdjustment)
			settlementRoute.GET("/reseller-payouts", controller.AdminListResellerPayouts)
			settlementRoute.POST("/reseller-payouts", middleware.CriticalRateLimit(), controller.AdminRegisterResellerPayout)
			settlementRoute.GET("/reseller-acquiring-fees", controller.AdminGetAcquiringFees)
			settlementRoute.PUT("/reseller-acquiring-fees", middleware.CriticalRateLimit(), controller.AdminSetAcquiringFees)
		}
		// Upstream monitor: channel/model health history and price comparison.
		// These show and exercise the channels, so they follow the channel
		// permissions an administrator holds, as the channel routes do: reading
		// the inventory, health and prices needs channel.read; testing channels
		// and changing the probe schedule channel.operate; pointing the server at
		// a price address channel.sensitive_write.
		upstreamRoute := apiRouter.Group("/admin/upstream")
		upstreamRoute.Use(middleware.AdminAuth())
		{
			canRead := middleware.RequirePermission(authz.ChannelRead)
			canOperate := middleware.RequirePermission(authz.ChannelOperate)
			canSetAddress := middleware.RequirePermission(authz.ChannelSensitiveWrite)
			upstreamRoute.GET("/health", canRead, controller.AdminUpstreamHealth)
			upstreamRoute.GET("/history", canRead, controller.AdminUpstreamHistory)
			upstreamRoute.POST("/probe-all", canOperate, controller.AdminUpstreamProbeAll)
			upstreamRoute.GET("/probe-config", canRead, controller.AdminGetUpstreamProbeConfig)
			upstreamRoute.PUT("/probe-config", canOperate, controller.AdminSetUpstreamProbeConfig)
			upstreamRoute.GET("/identity", canRead, controller.AdminUpstreamIdentityList)
			upstreamRoute.GET("/identity/result", canRead, controller.AdminUpstreamIdentityResult)
			upstreamRoute.POST("/identity/probe", canOperate, controller.AdminUpstreamIdentityProbe)
			upstreamRoute.POST("/identity/baseline", canOperate, controller.AdminUpstreamIdentityBaseline)
			upstreamRoute.GET("/prices", canRead, controller.AdminUpstreamPrices)
			upstreamRoute.GET("/price-source/:channel_id", canRead, controller.AdminGetUpstreamPriceSource)
			upstreamRoute.PUT("/price-source/:channel_id", canSetAddress, controller.AdminSetUpstreamPriceSource)
			upstreamRoute.POST("/price-source/test", canSetAddress, controller.AdminTestUpstreamPriceSource)
		}

		// Business development summary (业务信息汇总): leads and deals. Opt-in
		// per admin through the bd.* permissions in the permission editor.
		bdRoute := apiRouter.Group("/admin/bd", middleware.AdminAuth())
		handlePermissionRoute(bdRoute, http.MethodGet, "/meta", authz.BdRead, controller.BdGetMeta)
		handlePermissionRoute(bdRoute, http.MethodGet, "/leads", authz.BdRead, controller.BdListLeads)
		handlePermissionRoute(bdRoute, http.MethodPost, "/leads", authz.BdWrite, controller.BdCreateLead)
		handlePermissionRoute(bdRoute, http.MethodPut, "/leads/:id", authz.BdWrite, controller.BdUpdateLead)
		handlePermissionRoute(bdRoute, http.MethodDelete, "/leads/:id", authz.BdWrite, controller.BdDeleteLead)
		handlePermissionRoute(bdRoute, http.MethodGet, "/allocations", authz.BdRead, controller.BdListAllocations)
		handlePermissionRoute(bdRoute, http.MethodPost, "/allocations", authz.BdWrite, controller.BdCreateAllocation)
		handlePermissionRoute(bdRoute, http.MethodPut, "/allocations/:id", authz.BdWrite, controller.BdUpdateAllocation)
		handlePermissionRoute(bdRoute, http.MethodDelete, "/allocations/:id", authz.BdWrite, controller.BdDeleteAllocation)

		orgAdminRoute := apiRouter.Group("/admin/organizations")
		orgAdminRoute.Use(middleware.AdminAuth())
		{
			orgAdminRoute.GET("/", controller.AdminListOrganizations)
			orgAdminRoute.GET("/user-relations", controller.AdminUserOrgRelations)
			orgAdminRoute.POST("/", controller.AdminCreateOrganization)
			orgAdminRoute.PUT("/:id", controller.AdminUpdateOrganization)
			orgAdminRoute.POST("/:id/credit", middleware.CriticalRateLimit(), controller.AdminCreditOrganization)
			orgAdminRoute.GET("/:id/ledger", controller.AdminListOrgLedger)
			orgAdminRoute.GET("/:id/logs", controller.AdminListOrgLogs)
			orgAdminRoute.GET("/:id/logs/export", controller.AdminExportOrgLogs)
			orgAdminRoute.GET("/:id/customers", controller.AdminListOrgCustomers)
			// Reseller upstream routing: admin-only, and upstream channels are never
			// exposed to the reseller itself.
			orgAdminRoute.GET("/:id/routing", controller.AdminGetResellerRouting)
			orgAdminRoute.PUT("/:id/routing", controller.AdminSetResellerRouting)
			orgAdminRoute.GET("/:id/routing/channels", controller.AdminListResellerRoutingChannels)
			// Fork: administrator-only pricing diagnostics, no changes to terms.
			orgAdminRoute.GET("/distribution-alerts", controller.AdminDistributorAlerts)
			orgAdminRoute.POST("/:id/distribution-preview", controller.AdminDistributionPreview)
			orgAdminRoute.GET("/:id/model-upstreams", controller.AdminGetResellerModelUpstreams)  // Fork: model-first reseller catalog with supplier discounts & properties
			orgAdminRoute.POST("/model-pricing-sheet/parse", controller.ParseModelPricingSheet)   // Fork: parse .xlsx/.csv model & discount sheet
			orgAdminRoute.POST("/model-pricing-sheet/export", controller.ExportModelPricingSheet) // Fork: export .xlsx model & discount sheet
			orgAdminRoute.POST("/accounts", controller.AdminAttachOrgAccount)
			orgAdminRoute.DELETE("/:id/accounts/:user_id", controller.AdminDetachOrgAccount)
			// Reseller-admin management (per-admin offboarding / containment).
			orgAdminRoute.GET("/:id/reseller-admins", controller.AdminListResellerAdmins)
			orgAdminRoute.PUT("/:id/reseller-admins/:user_id", controller.AdminSetResellerAdminStatus)
			orgAdminRoute.DELETE("/:id/reseller-admins/:user_id", controller.AdminRevokeResellerAdmin)
			orgAdminRoute.POST("/applications/:id/management-review", middleware.CriticalRateLimit(), controller.AdminReviewDistributorManagement) // Fork: permission request, not onboarding
			orgAdminRoute.GET("/applications", controller.AdminListOrgApplications)
			orgAdminRoute.POST("/applications/:id/approve", controller.AdminApproveOrgApplication)
			orgAdminRoute.POST("/applications/:id/reject", controller.AdminRejectOrgApplication)
			// Bindings of customers that have paid the platform before.
			orgAdminRoute.GET("/bind-requests", controller.AdminListResellerBindRequests)
			orgAdminRoute.POST("/bind-requests/:id/approve", middleware.CriticalRateLimit(), controller.AdminApproveResellerBindRequest)
			orgAdminRoute.POST("/bind-requests/:id/reject", controller.AdminRejectResellerBindRequest)
			// SSO domain mappings (JIT provisioning) are admin-managed only.
			orgAdminRoute.GET("/sso-providers", controller.AdminListSsoProviders)
			orgAdminRoute.GET("/:id/sso-domains", controller.AdminListOrgSsoDomains)
			orgAdminRoute.POST("/:id/sso-domains", controller.AdminAddOrgSsoDomain)
			orgAdminRoute.DELETE("/:id/sso-domains/:domain_id", controller.AdminDeleteOrgSsoDomain)
			orgAdminRoute.GET("/:id/usage", controller.AdminGetOrgUsage)
			orgAdminRoute.GET("/:id/audit", controller.AdminListOrgAudit)
		}

		orgRoute := apiRouter.Group("/organization")
		orgRoute.Use(middleware.UserAuth())
		{
			orgRoute.GET("/self", controller.GetMyOrganization)
			orgRoute.PUT("/low-balance-threshold", controller.UpdateMyOrgLowBalanceThreshold) // Fork: per-org low-balance alert threshold
			orgRoute.GET("/accounts", controller.ListMyOrgAccounts)
			orgRoute.PUT("/accounts/:user_id", controller.UpdateMyOrgAccount)
			orgRoute.DELETE("/accounts/:user_id", controller.DetachMyOrgAccount)
			orgRoute.POST("/leave", middleware.CriticalRateLimit(), controller.LeaveMyOrganization)
			orgRoute.GET("/ledger", controller.ListMyOrgLedger)
			orgRoute.GET("/topups", controller.ListMyOrgTopUps)
			orgRoute.POST("/reseller/leave", middleware.CriticalRateLimit(), controller.LeaveMyReseller)
			// Becoming a reseller's customer: answer its invitation, or apply
			// with its join code and confirm the offer it answers with.
			orgRoute.GET("/reseller-binding", controller.ListMyResellerBindings)
			orgRoute.GET("/reseller-binding/preview", controller.PreviewResellerBinding)
			orgRoute.POST("/reseller-binding/apply", middleware.CriticalRateLimit(), controller.ApplyToJoinReseller)
			orgRoute.POST("/reseller-binding/accept", middleware.CriticalRateLimit(), controller.AcceptResellerBindOffer)
			orgRoute.DELETE("/reseller-binding/:id", controller.CloseMyResellerBinding)
			orgRoute.POST("/allocate", middleware.CriticalRateLimit(), controller.AllocateFromMyOrg)
			orgRoute.POST("/revoke", middleware.CriticalRateLimit(), controller.RevokeFromMyOrg)
			// Reseller customer management (reseller orgs only). Resolved via
			// the reseller-admin link, decoupled from the paying OrgAccount.
			// NOTE: new reseller-specific endpoints go under the /api/reseller
			// group below (the bounded reseller module); these stay for
			// backward compatibility with the existing console.
			orgRoute.GET("/reseller/self", controller.GetMyResellerOrg)
			orgRoute.GET("/context", controller.GetMyOrgContext)
			orgRoute.GET("/reseller/ledger", controller.ListMyResellerLedger)
			orgRoute.GET("/customers", controller.ListMyCustomers)
			orgRoute.POST("/customers", middleware.CriticalRateLimit(), controller.CreateMyCustomer)
			orgRoute.GET("/customers/:id/usage", controller.GetMyCustomerUsage)
			orgRoute.GET("/reseller/usage", controller.GetMyResellerUsage)
			orgRoute.GET("/reseller/logs", controller.ListMyResellerLogs)
			orgRoute.GET("/reseller/logs/export", controller.ExportMyResellerLogs)
			// Member-scoped org API keys (any active member): keys bound to the
			// org's default workspace so they bill the org wallet, not a personal
			// balance. Backs the org-member "API Keys" surface.
			orgRoute.GET("/keys", controller.ListMyOrgKeys)
			orgRoute.GET("/keys/models", controller.GetMyOrgKeyModels)
			orgRoute.POST("/keys", middleware.CriticalRateLimit(), controller.CreateMyOrgKey)
			orgRoute.PUT("/keys/:token_id", controller.UpdateMyOrgKey)
			orgRoute.POST("/keys/:token_id/key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetMyOrgKey)
			orgRoute.DELETE("/keys/:token_id", controller.DeleteMyOrgKey)
			orgRoute.GET("/workspaces", controller.ListMyWorkspaces)
			orgRoute.POST("/workspaces", controller.CreateMyWorkspace)
			orgRoute.PUT("/workspaces/:id", controller.UpdateMyWorkspace)
			orgRoute.DELETE("/workspaces/:id", controller.DeleteMyWorkspace)
			orgRoute.POST("/workspaces/:id/tokens", controller.BindMyWorkspaceToken)
			orgRoute.POST("/workspaces/:id/keys", middleware.CriticalRateLimit(), controller.CreateWorkspaceKey)
			orgRoute.GET("/workspaces/:id/keys", controller.ListMyWorkspaceKeys)
			orgRoute.GET("/byok", controller.ListMyByokChannels)
			orgRoute.POST("/byok", controller.CreateMyByokChannel)
			orgRoute.DELETE("/byok/:channel_id", controller.DeleteMyByokChannel)
			// Self-service onboarding: apply to open an org, and invitations.
			orgRoute.POST("/apply", middleware.CriticalRateLimit(), controller.ApplyForOrganization)
			orgRoute.GET("/apply/self", controller.GetMyOrgApplication)
			// Fork: account-scoped distributor invitations
			orgRoute.GET("/distributor-team", controller.ListDistributorTeamInvites) // Fork: owner-managed distributor team
			orgRoute.POST("/distributor-team", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("invite"), controller.ManageDistributorTeam)
			orgRoute.GET("/distributor-offers", controller.MyDistributorOffers)
			orgRoute.POST("/distributor-offers", middleware.CriticalRateLimit(), controller.ResolveDistributorOffer)
			orgRoute.GET("/invitations", controller.ListMyOrgInvitations)
			orgRoute.POST("/invitations", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("invite"), controller.CreateMyOrgInvitation)
			orgRoute.DELETE("/invitations/:id", controller.RevokeMyOrgInvitation)
			orgRoute.POST("/invitations/:id/resend", middleware.CriticalRateLimit(), controller.ResendMyOrgInvitation)
			orgRoute.GET("/invitations/preview", controller.PreviewOrgInvitation)
			orgRoute.POST("/invitations/accept", middleware.CriticalRateLimit(), controller.AcceptOrgInvitation)
			// SSO domains (read-only) + usage reporting / invoice export.
			orgRoute.GET("/sso-domains", controller.ListMyOrgSsoDomains)
			orgRoute.GET("/usage", controller.GetMyOrgUsage)
			orgRoute.GET("/logs", controller.GetMyOrgLogs)
			orgRoute.GET("/logs/export", controller.ExportMyOrgLogs)
			orgRoute.GET("/usage/export", controller.ExportMyOrgUsage)
			orgRoute.GET("/audit", controller.ListMyOrgAudit)
		}

		// Fork: personal BYOK — an individual user brings its own upstream
		// provider credentials (channels in the user's private group) and a
		// BYOK key that routes only to them. Gated by PersonalByokEnabled.
		// Fork: bounded reseller module (/api/reseller/*). New reseller-
		// specific capabilities land here rather than under /organization,
		// so the reseller surface is a clean seam that can be extracted (own
		// service / partner portal) later. Resolved via the reseller-admin
		// link. First capability: self-service wholesale wallet top-up.
		resellerRoute := apiRouter.Group("/reseller")
		resellerRoute.Use(middleware.UserAuth())
		{
			resellerRoute.GET("/wallet", controller.GetMyResellerWallet)
			// Fork: tier-one distributor operations
			resellerRoute.GET("/team", controller.MyDistributorTeam)                                                                    // Fork: read-only distributor roster
			resellerRoute.POST("/children/management-request", middleware.CriticalRateLimit(), controller.RequestDistributorManagement) // Fork: request platform approval
			resellerRoute.GET("/children", controller.MySubResellers)
			resellerRoute.POST("/children", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("invite"), controller.InviteSubReseller)
			resellerRoute.POST("/children/cancel", middleware.CriticalRateLimit(), controller.CancelDistributorOffer)
			resellerRoute.POST("/children/accept-email", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("invite"), controller.AcceptEmailDistributorOffer)
			// Fork: distributor operating controls require a session.
			resellerRoute.POST("/children/manage", middleware.CriticalRateLimit(), controller.ManageDistributor)
			resellerRoute.POST("/children/grant", middleware.CriticalRateLimit(), controller.GrantSubReseller)
			resellerRoute.PUT("/low-balance-threshold", controller.UpdateMyResellerLowBalanceThreshold)   // Fork: per-reseller low-balance alert threshold
			resellerRoute.POST("/model-pricing-sheet/parse", controller.ResellerParseModelPricingSheet)   // Fork: parse .xlsx/.csv customer model & discount sheet
			resellerRoute.POST("/model-pricing-sheet/export", controller.ResellerExportModelPricingSheet) // Fork: export .xlsx customer model & discount sheet
			resellerRoute.POST("/wallet/purchase", middleware.CriticalRateLimit(), controller.PurchaseMyResellerCredit)
			// Reseller-owned API keys (reseller wallet, wholesale price, reseller route).
			resellerRoute.GET("/keys", controller.ListMyResellerKeys)
			resellerRoute.GET("/keys/models", controller.GetMyResellerKeyModels)
			resellerRoute.POST("/keys", middleware.CriticalRateLimit(), controller.CreateMyResellerKey)
			resellerRoute.PUT("/keys/:token_id", controller.UpdateMyResellerKey)
			resellerRoute.POST("/keys/:token_id/key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetMyResellerKey)
			resellerRoute.DELETE("/keys/:token_id", controller.DeleteMyResellerKey)
			// Customer delivery: invite a customer org's operator (admin).
			// White-label brand the reseller's customers see (self-service).
			resellerRoute.GET("/brand", controller.GetMyResellerBrand)
			resellerRoute.PUT("/brand", controller.SetMyResellerBrand)
			// Read-only audit trail of the reseller's operations on its customers.
			resellerRoute.GET("/audit", controller.GetMyResellerAudit)
			// Commission on customers that top up directly: what is accruing,
			// held, payable and paid.
			resellerRoute.GET("/earnings", controller.GetMyResellerEarnings)
			resellerRoute.GET("/settlements/export", controller.ExportDistributorStatement) // Fork: grouped statement only
			resellerRoute.GET("/settlements", controller.ListMyResellerSettlements)
			resellerRoute.GET("/settlements/adjustments", controller.ListMyResellerSettlementAdjustments)
			resellerRoute.GET("/payouts", controller.ListMyResellerPayouts)
			resellerRoute.GET("/customer-payments", controller.ListMyResellerCustomerPayments)
			resellerRoute.GET("/customers/export", controller.ExportMyCustomers)
			resellerRoute.GET("/customers/:id/logs", controller.GetMyCustomerLogs)
			resellerRoute.GET("/customers/:id/logs/export", controller.ExportMyCustomerLogs)
			resellerRoute.GET("/customers/:id/topups", controller.ListMyCustomerTopUps)
			resellerRoute.GET("/customers/:id/invitations", controller.ListMyCustomerInvitations)
			resellerRoute.POST("/customers/:id/invitations", middleware.CriticalRateLimit(), controller.InviteMyCustomerOwner)
			resellerRoute.DELETE("/customers/:id/invitations/:inv_id", controller.RevokeMyCustomerInvitation)
			resellerRoute.POST("/customers/:id/invitations/:inv_id/resend", middleware.CriticalRateLimit(), controller.ResendMyCustomerInvitation)
			// Per-customer model access: assign which models a customer may use.
			resellerRoute.GET("/customers/:id/models", controller.GetMyCustomerModels)
			resellerRoute.PUT("/customers/:id/models", controller.SetMyCustomerModels)
			// Per-customer retail discount pricing (reporting overlay).
			resellerRoute.GET("/customers/:id/pricing", controller.GetMyCustomerPricing)
			resellerRoute.PUT("/customers/:id/pricing", controller.SetMyCustomerPricing)
			// Models + pricing saved as one validated, atomic offer.
			resellerRoute.PUT("/customers/:id/offer", controller.SetMyCustomerOffer)
			// Ending the relationship: allowed once the customer's allowance is zero.
			resellerRoute.DELETE("/customers/:id", controller.RemoveMyCustomer)
			// Taking on an organization or person that already exists.
			resellerRoute.GET("/join-code", controller.GetMyResellerJoinCode)
			resellerRoute.PUT("/join-code", controller.UpdateMyResellerJoinCode)
			resellerRoute.GET("/bind-requests", controller.ListMyResellerBindRequests)
			resellerRoute.POST("/bind-requests", middleware.CriticalRateLimit(), middleware.UserCriticalRateLimit("invite"), controller.InviteExistingCustomer)
			resellerRoute.POST("/bind-requests/:id/approve", controller.OfferToBindApplicant)
			resellerRoute.DELETE("/bind-requests/:id", controller.CloseMyResellerBindRequest)
		}

		personalByokRoute := apiRouter.Group("/personal_byok")
		personalByokRoute.Use(middleware.UserAuth())
		{
			personalByokRoute.GET("/channels", controller.ListMyPersonalByok)
			personalByokRoute.POST("/channels", middleware.CriticalRateLimit(), controller.CreateMyPersonalByok)
			personalByokRoute.DELETE("/channels/:channel_id", controller.DeleteMyPersonalByok)
			personalByokRoute.GET("/keys", controller.ListMyPersonalByokKeys)
			personalByokRoute.POST("/keys", middleware.CriticalRateLimit(), controller.CreateMyPersonalByokKey)
			personalByokRoute.GET("/fallback", controller.GetMyByokFallback)
			personalByokRoute.PUT("/fallback", controller.SetMyByokFallback)
		}

		// Subscription billing (plans, purchase, admin management)
		subscriptionRoute := apiRouter.Group("/subscription")
		subscriptionRoute.Use(middleware.UserAuth())
		{
			subscriptionRoute.GET("/plans", controller.GetSubscriptionPlans)
			subscriptionRoute.GET("/self", controller.GetSubscriptionSelf)
			subscriptionRoute.PUT("/self/preference", controller.UpdateSubscriptionPreference)
			// Fork: paying a provider for a plan is money in, gated on a second
			// factor like a top-up; paying from the balance spends what is held.
			subscriptionRoute.POST("/balance/pay", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), controller.SubscriptionRequestBalancePay)
			subscriptionRoute.POST("/epay/pay", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), middleware.Require2FAEnabled(), controller.SubscriptionRequestEpay)
			subscriptionRoute.POST("/stripe/pay", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), middleware.Require2FAEnabled(), controller.SubscriptionRequestStripePay)
			subscriptionRoute.POST("/creem/pay", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), middleware.Require2FAEnabled(), controller.SubscriptionRequestCreemPay)
			subscriptionRoute.POST("/waffo-pancake/pay", middleware.CriticalRateLimit(), middleware.BlockResellerCustomer(), middleware.Require2FAEnabled(), controller.SubscriptionRequestWaffoPancakePay)
		}
		subscriptionAdminRoute := apiRouter.Group("/subscription/admin")
		subscriptionAdminRoute.Use(middleware.AdminAuth())
		{
			subscriptionAdminRoute.GET("/plans", controller.AdminListSubscriptionPlans)
			subscriptionAdminRoute.POST("/plans", controller.AdminCreateSubscriptionPlan)
			subscriptionAdminRoute.PUT("/plans/:id", controller.AdminUpdateSubscriptionPlan)
			subscriptionAdminRoute.PATCH("/plans/:id", controller.AdminUpdateSubscriptionPlanStatus)
			subscriptionAdminRoute.POST("/bind", controller.AdminBindSubscription)
			subscriptionAdminRoute.POST("/plans/:id/subscriptions/reset", controller.AdminResetPlanSubscriptions)

			// User subscription management (admin)
			subscriptionAdminRoute.GET("/users/:id/subscriptions", controller.AdminListUserSubscriptions)
			subscriptionAdminRoute.POST("/users/:id/subscriptions", controller.AdminCreateUserSubscription)
			subscriptionAdminRoute.POST("/users/:id/subscriptions/reset", controller.AdminResetUserSubscriptionsByPlan)
			subscriptionAdminRoute.POST("/user_subscriptions/:id/invalidate", controller.AdminInvalidateUserSubscription)
			subscriptionAdminRoute.DELETE("/user_subscriptions/:id", controller.AdminDeleteUserSubscription)
		}

		// Subscription payment callbacks (no auth)
		apiRouter.POST("/subscription/epay/notify", anonymousRequestBodyLimit, controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/notify", controller.SubscriptionEpayNotify)
		apiRouter.GET("/subscription/epay/return", controller.SubscriptionEpayReturn)
		apiRouter.POST("/subscription/epay/return", anonymousRequestBodyLimit, controller.SubscriptionEpayReturn)
		optionRoute := apiRouter.Group("/option")
		optionRoute.Use(middleware.RootAuth())
		{
			optionRoute.GET("/", controller.GetOptions)
			optionRoute.GET("/request_policy", controller.GetRequestPolicy)
			optionRoute.PATCH("/request_policy", controller.UpdateRequestPolicy)
			optionRoute.PUT("/", controller.UpdateOption)
			optionRoute.POST("/lark_test", controller.TestLarkNotify)
			optionRoute.PUT("/passkey/domains", controller.UpdatePasskeyDomains)
			optionRoute.GET("/model_pricing", controller.GetModelPricingConfig)
			optionRoute.GET("/model_pricing/issues", controller.GetModelPricingIssues)
			optionRoute.PATCH("/model_pricing", controller.UpdateModelPricingConfig)
			optionRoute.POST("/model_pricing/convert", controller.PreviewModelPricingConversion)
			optionRoute.POST("/model_pricing/preview", controller.PreviewModelPricing)
			optionRoute.POST("/payment_compliance", controller.ConfirmPaymentCompliance)
			optionRoute.GET("/channel_affinity_cache", controller.GetChannelAffinityCacheStats)
			optionRoute.DELETE("/channel_affinity_cache", controller.ClearChannelAffinityCache)
			optionRoute.POST("/auto_model/classify", controller.ClassifyAutoModelText)
			optionRoute.POST("/rest_model_ratio", controller.ResetModelRatio)
			optionRoute.GET("/waffo-pancake/catalog", controller.ListWaffoPancakeCatalog)
			optionRoute.POST("/waffo-pancake/pair", controller.CreateWaffoPancakePair)
			optionRoute.POST("/waffo-pancake/save", controller.SaveWaffoPancake)
			optionRoute.POST("/waffo-pancake/subscription-product", controller.CreateWaffoPancakeSubscriptionProduct)
			optionRoute.GET("/waffo-pancake/subscription-product-options", controller.ListWaffoPancakeSubscriptionProductOptions)
		}

		// Custom OAuth provider management (root only)
		customOAuthRoute := apiRouter.Group("/custom-oauth-provider")
		customOAuthRoute.Use(middleware.RootAuth())
		{
			customOAuthRoute.POST("/discovery", controller.FetchCustomOAuthDiscovery)
			customOAuthRoute.GET("/", controller.GetCustomOAuthProviders)
			customOAuthRoute.GET("/:id", controller.GetCustomOAuthProvider)
			customOAuthRoute.POST("/", controller.CreateCustomOAuthProvider)
			customOAuthRoute.PUT("/:id", controller.UpdateCustomOAuthProvider)
			customOAuthRoute.DELETE("/:id", controller.DeleteCustomOAuthProvider)
		}
		performanceRoute := apiRouter.Group("/performance")
		performanceRoute.Use(middleware.RootAuth())
		{
			performanceRoute.GET("/stats", controller.GetPerformanceStats)
			performanceRoute.DELETE("/disk_cache", controller.ClearDiskCache)
			performanceRoute.POST("/reset_stats", controller.ResetPerformanceStats)
			performanceRoute.POST("/gc", controller.ForceGC)
			performanceRoute.GET("/logs", controller.GetLogFiles)
			performanceRoute.DELETE("/logs", controller.CleanupLogFiles)
		}
		ratioSyncRoute := apiRouter.Group("/ratio_sync")
		ratioSyncRoute.Use(middleware.RootAuth())
		{
			ratioSyncRoute.GET("/channels", controller.GetSyncableChannels)
			ratioSyncRoute.POST("/fetch", controller.FetchUpstreamRatios)
			controller.RegisterCustomVendorPriceRoutes(ratioSyncRoute)
		}
		taskPluginRoute := apiRouter.Group("/plugin/task")
		taskPluginRoute.Use(middleware.RootAuth())
		{
			taskPluginRoute.GET("", controller.ListTaskPlugins)
			taskPluginRoute.POST("", controller.UploadTaskPlugin)
			taskPluginRoute.PUT("", controller.UploadTaskPlugin)
			taskPluginRoute.GET("/runtime/status", controller.GetTaskPluginRuntime)
			taskPluginRoute.GET("/marketplace/sources", controller.GetTaskPluginMarketplaceSources)
			taskPluginRoute.PUT("/marketplace/sources", controller.UpdateTaskPluginMarketplaceSources)
			taskPluginRoute.GET("/:key", controller.GetTaskPlugin)
			taskPluginRoute.GET("/:key/icon", controller.GetTaskPluginIcon)
			taskPluginRoute.GET("/:key/versions", controller.GetTaskPluginVersions)
			taskPluginRoute.POST("/:key/activate", controller.ActivateTaskPlugin)
			taskPluginRoute.POST("/:key/status", controller.SetTaskPluginStatus)
			taskPluginRoute.POST("/:key/dryrun", controller.DryRunTaskPlugin)
			taskPluginRoute.DELETE("/:key/versions/:version", controller.DeleteTaskPluginVersion)
		}
		handlePermissionRoute(apiRouter.Group("", middleware.AdminAuth()), http.MethodGet, "/task_plugin_options", authz.TaskPluginBind, controller.GetTaskPluginOptions)
		// Channel editors read the instances to bind them; changing them is
		// plugin management, as installing a plugin is.
		handlePermissionRoute(apiRouter.Group("", middleware.AdminAuth()), http.MethodGet, "/request_plugin/instances", authz.TaskPluginBind, controller.GetRequestPluginInstances)
		requestPluginRoute := apiRouter.Group("/request_plugin")
		requestPluginRoute.Use(middleware.RootAuth())
		{
			requestPluginRoute.PUT("/instances", controller.UpdateRequestPluginInstances)
			requestPluginRoute.POST("/dry_run", controller.DryRunRequestPlugins)
		}
		registerChannelRoutes(apiRouter)
		registerAuthzRoutes(apiRouter)
		tokenRoute := apiRouter.Group("/token")
		tokenRoute.Use(middleware.UserAuth())
		tokenRoute.Use(middleware.TokenOperationAudit())
		{
			tokenRoute.GET("/", controller.GetAllTokens)
			tokenRoute.GET("/search", middleware.SearchRateLimit(), controller.SearchTokens)
			tokenRoute.GET("/auto-groups", controller.GetTokenAutoGroups)
			tokenRoute.GET("/:id", controller.GetToken)
			tokenRoute.POST("/:id/key", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKey)
			tokenRoute.POST("/", controller.AddToken)
			tokenRoute.PUT("/", controller.UpdateToken)
			tokenRoute.DELETE("/:id", controller.DeleteToken)
			tokenRoute.POST("/batch", controller.DeleteTokenBatch)
			tokenRoute.POST("/batch/keys", middleware.CriticalRateLimit(), middleware.DisableCache(), controller.GetTokenKeysBatch)
		}

		usageRoute := apiRouter.Group("/usage")
		usageRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			tokenUsageRoute := usageRoute.Group("/token")
			tokenUsageRoute.Use(middleware.TokenAuthReadOnly())
			{
				tokenUsageRoute.GET("/", controller.GetTokenUsage)
			}
		}

		redemptionRoute := apiRouter.Group("/redemption")
		redemptionRoute.Use(middleware.AdminAuth())
		{
			redemptionRoute.GET("/", controller.GetAllRedemptions)
			redemptionRoute.GET("/search", controller.SearchRedemptions)
			redemptionRoute.GET("/:id", controller.GetRedemption)
			redemptionRoute.POST("/", controller.AddRedemption)
			redemptionRoute.POST("/batch", controller.DeleteRedemptionBatch)
			redemptionRoute.PUT("/", controller.UpdateRedemption)
			redemptionRoute.DELETE("/invalid", controller.DeleteInvalidRedemption)
			redemptionRoute.DELETE("/:id", controller.DeleteRedemption)
		}

		// Recharge orders — admin listing with username (fork addition).
		// Reconcile reuses POST /api/user/topup/complete.
		topupAdminRoute := apiRouter.Group("/admin/topup-orders")
		topupAdminRoute.Use(middleware.AdminAuth())
		{
			topupAdminRoute.GET("/", controller.AdminListTopUpOrders)
			topupAdminRoute.GET("/wondergate-status", controller.AdminQueryWonderGateOrderStatus)
			topupAdminRoute.POST("/wondergate-resync", controller.AdminResyncWonderGateOrder)
			topupAdminRoute.POST("/chargeback", middleware.CriticalRateLimit(), controller.AdminRegisterOrgChargeback)
		}
		handlePermissionRoute(apiRouter.Group("", middleware.DisableCache(), middleware.AdminAuth()), http.MethodGet, "/audit", authz.AuditRead, controller.GetAuditLogs)
		apiRouter.GET("/audit/self", middleware.DisableCache(), middleware.UserAuth(), controller.GetAuditLogs)
		logRoute := apiRouter.Group("/log")
		logRoute.GET("/", middleware.AdminAuth(), controller.GetAllLogs)
		logRoute.GET("/stat", middleware.AdminAuth(), controller.GetLogsStat)
		logRoute.GET("/self/stat", middleware.UserAuth(), controller.GetLogsSelfStat)
		logRoute.GET("/channel_affinity_usage_cache", middleware.AdminAuth(), controller.GetChannelAffinityUsageCacheStats)
		logRoute.GET("/search", middleware.AdminAuth(), controller.SearchAllLogs)
		logRoute.GET("/self", middleware.UserAuth(), controller.GetUserLogs)
		logRoute.GET("/export", middleware.AdminAuth(), controller.ExportAllLogs)
		logRoute.GET("/self/export", middleware.UserAuth(), controller.ExportUserLogs)
		logRoute.GET("/self/search", middleware.UserAuth(), middleware.SearchRateLimit(), controller.SearchUserLogs)
		logRoute.GET("/body-structure/:request_id", middleware.AdminAuth(), controller.GetUsageBodyStructure) // Fork: per-key opt-in diagnostics.

		systemTaskRoute := apiRouter.Group("/system-task")
		systemTaskRoute.Use(middleware.RootAuth())
		{
			systemTaskRoute.POST("/log-cleanup", controller.CreateLogCleanupSystemTask)
			systemTaskRoute.GET("/list", controller.ListSystemTasks)
			systemTaskRoute.DELETE("/history", controller.DeleteSystemTaskHistory)
			systemTaskRoute.GET("/current", controller.GetCurrentSystemTask)
			systemTaskRoute.GET("/:task_id", controller.GetSystemTask)
		}
		systemInfoRoute := apiRouter.Group("/system-info")
		systemInfoRoute.Use(middleware.RootAuth())
		{
			systemInfoRoute.GET("/instances", controller.ListSystemInstances)
			systemInfoRoute.GET("/sync", controller.GetNodeSync)
			systemInfoRoute.DELETE("/stale-instances", controller.DeleteStaleSystemInstances)
			systemInfoRoute.DELETE("/instances/:node_name", controller.DeleteStaleSystemInstance)
		}

		dataRoute := apiRouter.Group("/data")
		dataRoute.GET("/perf-metrics/summary", middleware.DisableCache(), middleware.AdminAuth(), controller.GetDashboardPerfMetricsSummary)
		dataRoute.GET("/", middleware.AdminAuth(), controller.GetAllQuotaDates)
		dataRoute.GET("/users", middleware.AdminAuth(), controller.GetQuotaDatesByUser)
		dataRoute.GET("/self", middleware.UserAuth(), controller.GetUserQuotaDates)
		dataRoute.GET("/flow", middleware.AdminAuth(), controller.GetAllFlowQuotaDates)
		dataRoute.GET("/flow/self", middleware.UserAuth(), controller.GetUserFlowQuotaDates)

		logRoute.Use(middleware.CORS(), middleware.CriticalRateLimit())
		{
			logRoute.GET("/token", middleware.TokenAuthReadOnly(), controller.GetLogByKey)
		}
		groupRoute := apiRouter.Group("/group")
		groupRoute.Use(middleware.AdminAuth())
		{
			groupRoute.GET("/", controller.GetGroups)
		}

		prefillGroupRoute := apiRouter.Group("/prefill_group")
		prefillGroupRoute.Use(middleware.AdminAuth())
		{
			prefillGroupRoute.GET("/", controller.GetPrefillGroups)
			prefillGroupRoute.POST("/", controller.CreatePrefillGroup)
			prefillGroupRoute.PUT("/", controller.UpdatePrefillGroup)
			prefillGroupRoute.DELETE("/:id", controller.DeletePrefillGroup)
		}

		mjRoute := apiRouter.Group("/mj")
		mjRoute.GET("/self", middleware.UserAuth(), controller.GetUserMidjourney)
		mjRoute.GET("/", middleware.AdminAuth(), controller.GetAllMidjourney)

		taskRoute := apiRouter.Group("/task")
		{
			taskRoute.GET("/self", middleware.UserAuth(), controller.GetUserTask)
			taskRoute.GET("", middleware.AdminAuth(), controller.GetAllTask)
			taskRoute.GET("/:task_id/artifacts", middleware.UserAuth(), controller.GetDashboardTaskArtifacts)
		}

		vendorRoute := apiRouter.Group("/vendors")
		vendorRoute.Use(middleware.AdminAuth())
		{
			vendorRoute.POST("/operations/preview", controller.PreviewVendorOperation)
			vendorRoute.POST("/operations", controller.ApplyVendorOperation)
			vendorRoute.GET("/", controller.GetAllVendors)
			vendorRoute.GET("/search", controller.SearchVendors)
			vendorRoute.GET("/:id", controller.GetVendorMeta)
			vendorRoute.POST("/", controller.CreateVendorMeta)
			vendorRoute.PUT("/", controller.UpdateVendorMeta)
			vendorRoute.DELETE("/:id", controller.DeleteVendorMeta)
		}

		modelsRoute := apiRouter.Group("/models")
		modelsRoute.Use(middleware.AdminAuth())
		{
			modelsRoute.GET("/sync_upstream/preview", controller.SyncUpstreamPreview)
			modelsRoute.POST("/sync_upstream", controller.SyncUpstreamModels)
			modelsRoute.POST("/delete", controller.BatchDeleteModelMeta)
			modelsRoute.GET("/missing", controller.GetMissingModels)
			modelsRoute.GET("/square_usage", controller.GetModelSquareUsage)
			modelsRoute.GET("/", controller.GetAllModelsMeta)
			modelsRoute.GET("/search", controller.SearchModelsMeta)
			modelsRoute.GET("/:id", controller.GetModelMeta)
			modelsRoute.POST("/", controller.CreateModelMeta)
			modelsRoute.PUT("/", controller.UpdateModelMeta)
			modelsRoute.DELETE("/:id", controller.DeleteModelMeta)
		}

		// Deployments (model deployment management)
		deploymentsRoute := apiRouter.Group("/deployments")
		deploymentsRoute.Use(middleware.AdminAuth())
		{
			deploymentsRoute.GET("/settings", controller.GetModelDeploymentSettings)
			deploymentsRoute.POST("/settings/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.GET("/", controller.GetAllDeployments)
			deploymentsRoute.GET("/search", controller.SearchDeployments)
			deploymentsRoute.POST("/test-connection", controller.TestIoNetConnection)
			deploymentsRoute.GET("/hardware-types", controller.GetHardwareTypes)
			deploymentsRoute.GET("/locations", controller.GetLocations)
			deploymentsRoute.GET("/available-replicas", controller.GetAvailableReplicas)
			deploymentsRoute.POST("/price-estimation", controller.GetPriceEstimation)
			deploymentsRoute.GET("/check-name", controller.CheckClusterNameAvailability)
			deploymentsRoute.POST("/", controller.CreateDeployment)

			deploymentsRoute.GET("/:id", controller.GetDeployment)
			deploymentsRoute.GET("/:id/logs", controller.GetDeploymentLogs)
			deploymentsRoute.GET("/:id/containers", controller.ListDeploymentContainers)
			deploymentsRoute.GET("/:id/containers/:container_id", controller.GetContainerDetails)
			deploymentsRoute.PUT("/:id", controller.UpdateDeployment)
			deploymentsRoute.PUT("/:id/name", controller.UpdateDeploymentName)
			deploymentsRoute.POST("/:id/extend", controller.ExtendDeployment)
			deploymentsRoute.DELETE("/:id", controller.DeleteDeployment)
		}

		// Fork: supplier management (供应商管理), opt-in per admin through supplier.*.
		registerSupplierRoutes(apiRouter)
	}
}
