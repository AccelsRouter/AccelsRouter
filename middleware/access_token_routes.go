package middleware

import (
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
)

type accessTokenRuleKind int

const (
	// accessTokenRuleScope requires the token to carry scope.
	accessTokenRuleScope accessTokenRuleKind = iota + 1
	// accessTokenRuleAny accepts every valid scoped token; the handler applies
	// its own checks.
	accessTokenRuleAny
	// accessTokenRuleSession rejects every access token, legacy ones included.
	accessTokenRuleSession
)

type accessTokenRouteRule struct {
	kind  accessTokenRuleKind
	scope string
}

var (
	accessTokenAnyRule     = accessTokenRouteRule{kind: accessTokenRuleAny}
	accessTokenSessionRule = accessTokenRouteRule{kind: accessTokenRuleSession}
)

func accessTokenScopeRule(scope string) accessTokenRouteRule {
	return accessTokenRouteRule{kind: accessTokenRuleScope, scope: scope}
}

// accessTokenRouteRules declares the token rule of every dashboard route that
// is not guarded by RequirePermission, keyed by method and gin full path.
// Casbin-guarded routes declare themselves through
// DeclareAccessTokenPermissionRoute when they are registered.
var accessTokenRouteRules = map[string]accessTokenRouteRule{
	// router/api-router.go: top level
	"GET /api/models":                     accessTokenScopeRule("profile:read"),
	"GET /api/status/test":                accessTokenScopeRule("log:read"),
	"GET /api/pricing":                    accessTokenAnyRule,
	"GET /api/perf-metrics/summary":       accessTokenAnyRule,
	"GET /api/perf-metrics":               accessTokenAnyRule,
	"GET /api/rankings":                   accessTokenAnyRule,
	"GET /api/distributor/invitation":     accessTokenSessionRule, // Fork: emailed one-time secret, not a PAT operation.
	"POST /api/oauth/state":               accessTokenSessionRule,
	"POST /api/oauth/email/bind/start":    accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind/resend":   accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/email/bind":          accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/wechat/bind":         accessTokenScopeRule("account_security:write"),
	"POST /api/oauth/telegram/bind/start": accessTokenSessionRule,
	"GET /api/oauth/:provider":            accessTokenSessionRule,
	"GET /api/verify/methods":             accessTokenAnyRule,
	"POST /api/verify":                    accessTokenAnyRule,

	// router/api-router.go: /api/user (self)
	"GET /api/user/sessions":                       accessTokenSessionRule,
	"DELETE /api/user/sessions/:sid":               accessTokenSessionRule,
	"POST /api/user/sessions/revoke-others":        accessTokenSessionRule,
	"GET /api/user/self/groups":                    accessTokenScopeRule("profile:read"),
	"GET /api/user/self":                           accessTokenScopeRule("profile:read"),
	"GET /api/user/models":                         accessTokenScopeRule("profile:read"),
	"PUT /api/user/self":                           accessTokenScopeRule("profile:write"),
	"DELETE /api/user/self":                        accessTokenScopeRule("account_security:write"),
	"GET /api/user/access_tokens":                  accessTokenSessionRule,
	"GET /api/user/access_tokens/catalog":          accessTokenSessionRule,
	"GET /api/user/access_tokens/scopes":           accessTokenSessionRule,
	"POST /api/user/access_tokens":                 accessTokenSessionRule,
	"PATCH /api/user/access_tokens/:id":            accessTokenSessionRule,
	"DELETE /api/user/access_tokens/:id":           accessTokenSessionRule,
	"DELETE /api/user/access_tokens/legacy":        accessTokenSessionRule,
	"GET /api/user/passkey":                        accessTokenScopeRule("account_security:read"),
	"POST /api/user/passkey/register/begin":        accessTokenScopeRule("account_security:write"),
	"POST /api/user/passkey/register/finish":       accessTokenScopeRule("account_security:write"),
	"POST /api/user/passkey/verify/begin":          accessTokenAnyRule,
	"POST /api/user/passkey/verify/finish":         accessTokenAnyRule,
	"DELETE /api/user/passkey":                     accessTokenScopeRule("account_security:write"),
	"GET /api/user/aff":                            accessTokenScopeRule("wallet:read"),
	"GET /api/user/topup/info":                     accessTokenScopeRule("wallet:read"),
	"GET /api/user/topup/self":                     accessTokenScopeRule("wallet:read"),
	"POST /api/user/topup":                         accessTokenScopeRule("wallet:write"),
	"POST /api/user/pay":                           accessTokenScopeRule("wallet:write"),
	"POST /api/user/amount":                        accessTokenScopeRule("wallet:read"),
	"POST /api/user/stripe/pay":                    accessTokenScopeRule("wallet:write"),
	"POST /api/user/stripe/amount":                 accessTokenScopeRule("wallet:read"),
	"POST /api/user/creem/pay":                     accessTokenScopeRule("wallet:write"),
	"POST /api/user/waffo/amount":                  accessTokenScopeRule("wallet:read"),
	"POST /api/user/waffo/pay":                     accessTokenScopeRule("wallet:write"),
	"POST /api/user/waffo-pancake/amount":          accessTokenScopeRule("wallet:read"),
	"POST /api/user/waffo-pancake/pay":             accessTokenScopeRule("wallet:write"),
	"POST /api/user/aff_transfer":                  accessTokenScopeRule("wallet:write"),
	"PUT /api/user/setting":                        accessTokenScopeRule("profile:write"),
	"GET /api/user/2fa/status":                     accessTokenScopeRule("account_security:read"),
	"POST /api/user/2fa/setup":                     accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/enable":                    accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/disable":                   accessTokenScopeRule("account_security:write"),
	"POST /api/user/2fa/backup_codes":              accessTokenScopeRule("account_security:write"),
	"GET /api/user/checkin":                        accessTokenScopeRule("wallet:read"),
	"POST /api/user/checkin":                       accessTokenScopeRule("wallet:write"),
	"GET /api/user/oauth/bindings":                 accessTokenScopeRule("account_security:read"),
	"DELETE /api/user/oauth/bindings/:provider_id": accessTokenScopeRule("account_security:write"),

	// router/api-router.go: /api/user (admin)
	"GET /api/user/":                                   accessTokenScopeRule("user:read"),
	"GET /api/user/topup":                              accessTokenScopeRule("billing:read"),
	"POST /api/user/topup/complete":                    accessTokenScopeRule("billing:write"),
	"GET /api/user/search":                             accessTokenScopeRule("user:read"),
	"GET /api/user/:id/oauth/bindings":                 accessTokenScopeRule("user:read"),
	"DELETE /api/user/:id/oauth/bindings/:provider_id": accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/bindings/:binding_type":      accessTokenScopeRule("user:write"),
	"GET /api/user/:id":                                accessTokenScopeRule("user:read"),
	"POST /api/user/":                                  accessTokenScopeRule("user:write"),
	"POST /api/user/manage":                            accessTokenScopeRule("user:write"),
	"PUT /api/user/":                                   accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id":                             accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/reset_passkey":               accessTokenScopeRule("user:write"),
	"GET /api/user/2fa/stats":                          accessTokenScopeRule("user:read"),
	"DELETE /api/user/:id/2fa":                         accessTokenScopeRule("user:write"),

	// router/api-router.go: /api/subscription
	"GET /api/subscription/plans":                                    accessTokenScopeRule("wallet:read"),
	"GET /api/subscription/self":                                     accessTokenScopeRule("wallet:read"),
	"PUT /api/subscription/self/preference":                          accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/balance/pay":                             accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/epay/pay":                                accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/stripe/pay":                              accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/creem/pay":                               accessTokenScopeRule("wallet:write"),
	"POST /api/subscription/waffo-pancake/pay":                       accessTokenScopeRule("wallet:write"),
	"GET /api/subscription/admin/plans":                              accessTokenScopeRule("billing:read"),
	"POST /api/subscription/admin/plans":                             accessTokenScopeRule("billing:write"),
	"PUT /api/subscription/admin/plans/:id":                          accessTokenScopeRule("billing:write"),
	"PATCH /api/subscription/admin/plans/:id":                        accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/bind":                              accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/plans/:id/subscriptions/reset":     accessTokenScopeRule("billing:write"),
	"GET /api/subscription/admin/users/:id/subscriptions":            accessTokenScopeRule("billing:read"),
	"POST /api/subscription/admin/users/:id/subscriptions":           accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/users/:id/subscriptions/reset":     accessTokenScopeRule("billing:write"),
	"POST /api/subscription/admin/user_subscriptions/:id/invalidate": accessTokenScopeRule("billing:write"),
	"DELETE /api/subscription/admin/user_subscriptions/:id":          accessTokenScopeRule("billing:write"),

	// router/api-router.go: /api/option
	"GET /api/option/":                                           accessTokenScopeRule("option:read"),
	"GET /api/option/request_policy":                             accessTokenScopeRule("option:read"),
	"PATCH /api/option/request_policy":                           accessTokenScopeRule("option:write"),
	"PUT /api/option/":                                           accessTokenScopeRule("option:write"),
	"PUT /api/option/passkey/domains":                            accessTokenScopeRule("option:write"),
	"GET /api/option/model_pricing":                              accessTokenScopeRule("option:read"),
	"GET /api/option/model_pricing/issues":                       accessTokenScopeRule("option:read"),
	"PATCH /api/option/model_pricing":                            accessTokenScopeRule("option:write"),
	"POST /api/option/model_pricing/convert":                     accessTokenScopeRule("option:read"),
	"POST /api/option/model_pricing/preview":                     accessTokenScopeRule("option:read"),
	"POST /api/option/payment_compliance":                        accessTokenSessionRule,
	"GET /api/option/channel_affinity_cache":                     accessTokenScopeRule("option:read"),
	"POST /api/option/auto_model/classify":                       accessTokenScopeRule("option:read"),
	"DELETE /api/option/channel_affinity_cache":                  accessTokenScopeRule("option:write"),
	"POST /api/option/rest_model_ratio":                          accessTokenScopeRule("option:write"),
	"GET /api/option/waffo-pancake/catalog":                      accessTokenScopeRule("option:read"),
	"POST /api/option/waffo-pancake/pair":                        accessTokenScopeRule("option:write"),
	"POST /api/option/waffo-pancake/save":                        accessTokenScopeRule("option:write"),
	"POST /api/option/waffo-pancake/subscription-product":        accessTokenScopeRule("option:write"),
	"GET /api/option/waffo-pancake/subscription-product-options": accessTokenScopeRule("option:read"),

	// router/api-router.go: /api/custom-oauth-provider, /api/ratio_sync
	"POST /api/custom-oauth-provider/discovery": accessTokenScopeRule("option:write"),
	"GET /api/custom-oauth-provider/":           accessTokenScopeRule("option:read"),
	"GET /api/custom-oauth-provider/:id":        accessTokenScopeRule("option:read"),
	"POST /api/custom-oauth-provider/":          accessTokenScopeRule("option:write"),
	"PUT /api/custom-oauth-provider/:id":        accessTokenScopeRule("option:write"),
	"DELETE /api/custom-oauth-provider/:id":     accessTokenScopeRule("option:write"),
	"GET /api/ratio_sync/channels":              accessTokenScopeRule("option:read"),
	"POST /api/ratio_sync/fetch":                accessTokenScopeRule("option:write"),

	// router/api-router.go: /api/performance, /api/system-task, /api/system-info
	"GET /api/performance/stats":                   accessTokenScopeRule("ops:read"),
	"DELETE /api/performance/disk_cache":           accessTokenScopeRule("ops:write"),
	"POST /api/performance/reset_stats":            accessTokenScopeRule("ops:write"),
	"POST /api/performance/gc":                     accessTokenScopeRule("ops:write"),
	"GET /api/performance/logs":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/performance/logs":                 accessTokenScopeRule("ops:write"),
	"POST /api/system-task/log-cleanup":            accessTokenScopeRule("ops:write"),
	"GET /api/system-task/list":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/system-task/history":              accessTokenScopeRule("ops:write"),
	"GET /api/system-task/current":                 accessTokenScopeRule("ops:read"),
	"GET /api/system-task/:task_id":                accessTokenScopeRule("ops:read"),
	"GET /api/system-info/instances":               accessTokenScopeRule("ops:read"),
	"GET /api/system-info/sync":                    accessTokenScopeRule("ops:read"),
	"DELETE /api/system-info/stale-instances":      accessTokenScopeRule("ops:write"),
	"DELETE /api/system-info/instances/:node_name": accessTokenScopeRule("ops:write"),

	// router/api-router.go: /api/plugin/task
	"GET /api/plugin/task":                           accessTokenScopeRule("plugin:read"),
	"POST /api/plugin/task":                          accessTokenScopeRule("plugin:write"),
	"PUT /api/plugin/task":                           accessTokenScopeRule("plugin:write"),
	"GET /api/plugin/task/runtime/status":            accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/marketplace/sources":       accessTokenScopeRule("plugin:read"),
	"PUT /api/plugin/task/marketplace/sources":       accessTokenScopeRule("plugin:write"),
	"GET /api/plugin/task/:key":                      accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/:key/icon":                 accessTokenScopeRule("plugin:read"),
	"GET /api/plugin/task/:key/versions":             accessTokenScopeRule("plugin:read"),
	"POST /api/plugin/task/:key/activate":            accessTokenScopeRule("plugin:write"),
	"POST /api/plugin/task/:key/status":              accessTokenScopeRule("plugin:write"),
	"POST /api/plugin/task/:key/dryrun":              accessTokenScopeRule("plugin:write"),
	"DELETE /api/plugin/task/:key/versions/:version": accessTokenScopeRule("plugin:write"),
	// router/api-router.go: /api/request_plugin
	"PUT /api/request_plugin/instances": accessTokenScopeRule("plugin:write"),
	"POST /api/request_plugin/dry_run":  accessTokenScopeRule("plugin:write"),

	// router/channel-router.go: the key route is RootAuth, not Casbin-guarded.
	"POST /api/channel/:id/key": accessTokenScopeRule(service.AccessTokenScopeOf(authz.ChannelSecretView)),

	// router/authz-router.go
	"GET /api/authz/catalog": accessTokenScopeRule("user:read"),

	// router/api-router.go: /api/token
	"GET /api/token/":            accessTokenScopeRule("api_key:read"),
	"GET /api/token/search":      accessTokenScopeRule("api_key:read"),
	"GET /api/token/auto-groups": accessTokenScopeRule("api_key:read"),
	"GET /api/token/:id":         accessTokenScopeRule("api_key:read"),
	"POST /api/token/:id/key":    accessTokenScopeRule("api_key:reveal"),
	"POST /api/token/":           accessTokenScopeRule("api_key:write"),
	"PUT /api/token/":            accessTokenScopeRule("api_key:write"),
	"DELETE /api/token/:id":      accessTokenScopeRule("api_key:write"),
	"POST /api/token/batch":      accessTokenScopeRule("api_key:write"),
	"POST /api/token/batch/keys": accessTokenScopeRule("api_key:reveal"),

	// router/api-router.go: /api/redemption
	"GET /api/redemption/":           accessTokenScopeRule("redemption:read"),
	"GET /api/redemption/search":     accessTokenScopeRule("redemption:read"),
	"GET /api/redemption/:id":        accessTokenScopeRule("redemption:read"),
	"POST /api/redemption/":          accessTokenScopeRule("redemption:write"),
	"POST /api/redemption/batch":     accessTokenScopeRule("redemption:write"),
	"PUT /api/redemption/":           accessTokenScopeRule("redemption:write"),
	"DELETE /api/redemption/invalid": accessTokenScopeRule("redemption:write"),
	"DELETE /api/redemption/:id":     accessTokenScopeRule("redemption:write"),

	// router/api-router.go: /api/audit, /api/log, /api/data
	"GET /api/audit/self":                       accessTokenScopeRule("usage:read"),
	"GET /api/log/":                             accessTokenScopeRule("log:read"),
	"GET /api/log/body-structure/:request_id":   accessTokenScopeRule("log:read"), // Fork: per-key opt-in diagnostics.
	"GET /api/log/stat":                         accessTokenScopeRule("log:read"),
	"GET /api/log/self/stat":                    accessTokenScopeRule("usage:read"),
	"GET /api/log/channel_affinity_usage_cache": accessTokenScopeRule("log:read"),
	"GET /api/log/search":                       accessTokenScopeRule("log:read"),
	"GET /api/log/self":                         accessTokenScopeRule("usage:read"),
	"GET /api/log/self/search":                  accessTokenScopeRule("usage:read"),
	"GET /api/log/export":                       accessTokenScopeRule("log:read"),
	"GET /api/log/self/export":                  accessTokenScopeRule("usage:read"),
	"GET /api/data/":                            accessTokenScopeRule("log:read"),
	"GET /api/data/perf-metrics/summary":        accessTokenScopeRule("log:read"),
	"GET /api/data/users":                       accessTokenScopeRule("log:read"),
	"GET /api/data/self":                        accessTokenScopeRule("usage:read"),
	"GET /api/data/flow":                        accessTokenScopeRule("log:read"),
	"GET /api/data/flow/self":                   accessTokenScopeRule("usage:read"),

	// router/api-router.go: /api/group, /api/prefill_group
	"GET /api/group/":               accessTokenScopeRule("group:read"),
	"GET /api/prefill_group/":       accessTokenScopeRule("group:read"),
	"POST /api/prefill_group/":      accessTokenScopeRule("group:write"),
	"PUT /api/prefill_group/":       accessTokenScopeRule("group:write"),
	"DELETE /api/prefill_group/:id": accessTokenScopeRule("group:write"),

	// router/api-router.go: /api/mj, /api/task
	"GET /api/mj/self":                 accessTokenScopeRule("usage:read"),
	"GET /api/mj/":                     accessTokenScopeRule("log:read"),
	"GET /api/task/self":               accessTokenScopeRule("usage:read"),
	"GET /api/task":                    accessTokenScopeRule("log:read"),
	"GET /api/task/:task_id/artifacts": accessTokenScopeRule("usage:read"),

	// router/api-router.go: /api/vendors, /api/models (admin)
	"POST /api/vendors/operations/preview":  accessTokenScopeRule("model:read"),
	"POST /api/vendors/operations":          accessTokenScopeRule("model:write"),
	"GET /api/vendors/":                     accessTokenScopeRule("model:read"),
	"GET /api/vendors/search":               accessTokenScopeRule("model:read"),
	"GET /api/vendors/:id":                  accessTokenScopeRule("model:read"),
	"POST /api/vendors/":                    accessTokenScopeRule("model:write"),
	"PUT /api/vendors/":                     accessTokenScopeRule("model:write"),
	"DELETE /api/vendors/:id":               accessTokenScopeRule("model:write"),
	"GET /api/models/sync_upstream/preview": accessTokenScopeRule("model:read"),
	"POST /api/models/sync_upstream":        accessTokenScopeRule("model:write"),
	"POST /api/models/delete":               accessTokenScopeRule("model:write"),
	"GET /api/models/missing":               accessTokenScopeRule("model:read"),
	"GET /api/models/square_usage":          accessTokenScopeRule("log:read"),
	"GET /api/models/":                      accessTokenScopeRule("model:read"),
	"GET /api/models/search":                accessTokenScopeRule("model:read"),
	"GET /api/models/:id":                   accessTokenScopeRule("model:read"),
	"POST /api/models/":                     accessTokenScopeRule("model:write"),
	"PUT /api/models/":                      accessTokenScopeRule("model:write"),
	"DELETE /api/models/:id":                accessTokenScopeRule("model:write"),

	// router/api-router.go: /api/deployments
	"GET /api/deployments/settings":                     accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/settings/test-connection":    accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/":                             accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/search":                       accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/test-connection":             accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/hardware-types":               accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/locations":                    accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/available-replicas":           accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/price-estimation":            accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/check-name":                   accessTokenScopeRule("deployment:read"),
	"POST /api/deployments/":                            accessTokenScopeRule("deployment:write"),
	"GET /api/deployments/:id":                          accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/logs":                     accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/containers":               accessTokenScopeRule("deployment:read"),
	"GET /api/deployments/:id/containers/:container_id": accessTokenScopeRule("deployment:read"),
	"PUT /api/deployments/:id":                          accessTokenScopeRule("deployment:write"),
	"PUT /api/deployments/:id/name":                     accessTokenScopeRule("deployment:write"),
	"POST /api/deployments/:id/extend":                  accessTokenScopeRule("deployment:write"),
	"DELETE /api/deployments/:id":                       accessTokenScopeRule("deployment:write"),

	// router/relay-router.go
	"POST /pg/chat/completions": accessTokenSessionRule,

	// Fork: organizations, distributors, BYOK, top-up admin, reconciliation,
	// upstream monitor. Console reads accept any scoped token of the same
	// user; console mutations are session-only.
	"DELETE /api/admin/organizations/:id/accounts/:user_id":        accessTokenScopeRule("user:write"),
	"DELETE /api/admin/organizations/:id/reseller-admins/:user_id": accessTokenScopeRule("user:write"),
	"DELETE /api/admin/organizations/:id/sso-domains/:domain_id":   accessTokenScopeRule("user:write"),
	"DELETE /api/organization/accounts/:user_id":                   accessTokenSessionRule,
	"DELETE /api/organization/byok/:channel_id":                    accessTokenSessionRule,
	"DELETE /api/organization/invitations/:id":                     accessTokenSessionRule,
	"DELETE /api/organization/reseller-binding/:id":                accessTokenSessionRule,
	"DELETE /api/organization/keys/:token_id":                      accessTokenSessionRule,
	"DELETE /api/organization/workspaces/:id":                      accessTokenSessionRule,
	"DELETE /api/personal_byok/channels/:channel_id":               accessTokenSessionRule,
	"DELETE /api/ratio_sync/vendor_prices/manual":                  accessTokenScopeRule("option:write"),
	"DELETE /api/reseller/customers/:id":                           accessTokenSessionRule,
	"DELETE /api/reseller/bind-requests/:id":                       accessTokenSessionRule,
	"DELETE /api/reseller/customers/:id/invitations/:inv_id":       accessTokenSessionRule,
	"DELETE /api/reseller/keys/:token_id":                          accessTokenSessionRule,
	"DELETE /api/user/:id/channel-bindings/:channelId":             accessTokenScopeRule("user:write"),
	"DELETE /api/user/:id/channel-bindings/:channelId/:modelName":  accessTokenScopeRule("user:write"),
	"GET /api/admin/organizations/":                                accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/audit":                       accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/customers":                   accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/ledger":                      accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/logs":                        accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/logs/export":                 accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/reseller-admins":             accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/routing":                     accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/routing/channels":            accessTokenScopeRule("user:read"),
	// Fork: comparison can persist credentials. Only masked status is read-only.
	"GET /api/admin/reconciliation/miorouter-credentials":    accessTokenScopeRule("billing:read"),
	"DELETE /api/admin/reconciliation/miorouter-credentials": accessTokenScopeRule("billing:write"),
	"POST /api/admin/reconciliation/miorouter-bill":          accessTokenScopeRule("billing:write"),
	// Fork: same read permissions as the admin catalog and own statements.
	"GET /api/admin/organizations/distribution-alerts":            accessTokenScopeRule("user:read"),
	"POST /api/admin/organizations/:id/distribution-preview":      accessTokenScopeRule("user:read"),
	"GET /api/reseller/settlements/export":                        accessTokenAnyRule,
	"GET /api/admin/organizations/:id/model-upstreams":            accessTokenScopeRule("user:read"), // Fork
	"GET /api/admin/organizations/:id/sso-domains":                accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/:id/usage":                      accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/applications":                   accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/bind-requests":                  accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/sso-providers":                  accessTokenScopeRule("user:read"),
	"GET /api/admin/organizations/user-relations":                 accessTokenScopeRule("user:read"),
	"GET /api/admin/inflight":                                     accessTokenScopeRule("ops:read"),
	"GET /api/admin/reconciliation":                               accessTokenScopeRule("billing:read"),
	"GET /api/admin/reconciliation/export":                        accessTokenScopeRule("billing:read"),
	"GET /api/admin/reconciliation/finance":                       accessTokenScopeRule("billing:read"),
	"GET /api/admin/reseller-settlements":                         accessTokenScopeRule("billing:read"),
	"GET /api/admin/reseller-settlements/export":                  accessTokenScopeRule("billing:read"),
	"GET /api/admin/reseller-adjustments":                         accessTokenScopeRule("billing:read"),
	"GET /api/admin/reseller-payouts":                             accessTokenScopeRule("billing:read"),
	"GET /api/admin/reseller-acquiring-fees":                      accessTokenScopeRule("billing:read"),
	"GET /api/admin/topup-orders/":                                accessTokenScopeRule("billing:read"),
	"GET /api/admin/topup-orders/wondergate-status":               accessTokenScopeRule("billing:read"),
	"GET /api/admin/upstream/health":                              accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/history":                             accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/identity":                            accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/identity/result":                     accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/price-source/:channel_id":            accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/prices":                              accessTokenScopeRule("ops:read"),
	"GET /api/admin/upstream/probe-config":                        accessTokenScopeRule("ops:read"),
	"GET /api/organization/accounts":                              accessTokenAnyRule,
	"GET /api/organization/apply/self":                            accessTokenAnyRule,
	"GET /api/organization/audit":                                 accessTokenAnyRule,
	"GET /api/organization/byok":                                  accessTokenAnyRule,
	"GET /api/organization/context":                               accessTokenAnyRule,
	"GET /api/organization/customers":                             accessTokenAnyRule,
	"GET /api/organization/customers/:id/usage":                   accessTokenAnyRule,
	"GET /api/organization/invitations":                           accessTokenAnyRule,
	"GET /api/organization/invitations/preview":                   accessTokenAnyRule,
	"GET /api/organization/keys":                                  accessTokenAnyRule,
	"GET /api/organization/keys/models":                           accessTokenAnyRule,
	"GET /api/organization/ledger":                                accessTokenAnyRule,
	"GET /api/organization/topups":                                accessTokenAnyRule,
	"GET /api/organization/logs":                                  accessTokenAnyRule,
	"GET /api/organization/reseller/ledger":                       accessTokenAnyRule,
	"GET /api/organization/reseller/logs":                         accessTokenAnyRule,
	"GET /api/organization/reseller/logs/export":                  accessTokenAnyRule,
	"GET /api/organization/reseller/self":                         accessTokenAnyRule,
	"GET /api/organization/reseller/usage":                        accessTokenAnyRule,
	"GET /api/organization/self":                                  accessTokenAnyRule,
	"PUT /api/organization/low-balance-threshold":                 accessTokenSessionRule,
	"GET /api/organization/sso-domains":                           accessTokenAnyRule,
	"GET /api/organization/usage":                                 accessTokenAnyRule,
	"GET /api/organization/usage/export":                          accessTokenAnyRule,
	"GET /api/organization/workspaces":                            accessTokenAnyRule,
	"GET /api/organization/workspaces/:id/keys":                   accessTokenAnyRule,
	"GET /api/personal_byok/channels":                             accessTokenAnyRule,
	"GET /api/personal_byok/fallback":                             accessTokenAnyRule,
	"GET /api/personal_byok/keys":                                 accessTokenAnyRule,
	"GET /api/ratio_sync/channel_prices":                          accessTokenScopeRule("option:read"),
	"GET /api/ratio_sync/upstream_schedule":                       accessTokenScopeRule("option:read"), // Fork
	"GET /api/ratio_sync/vendor_price_catalog":                    accessTokenScopeRule("option:read"),
	"GET /api/ratio_sync/vendor_price_changes":                    accessTokenScopeRule("option:read"),
	"GET /api/ratio_sync/vendor_prices":                           accessTokenScopeRule("option:read"),
	"GET /api/reseller/customers/:id/invitations":                 accessTokenAnyRule,
	"GET /api/reseller/customers/:id/logs":                        accessTokenAnyRule,
	"GET /api/reseller/customers/:id/logs/export":                 accessTokenAnyRule,
	"GET /api/reseller/customers/:id/topups":                      accessTokenAnyRule,
	"GET /api/reseller/customers/export":                          accessTokenAnyRule,
	"GET /api/reseller/audit":                                     accessTokenAnyRule,
	"GET /api/reseller/bind-requests":                             accessTokenAnyRule,
	"GET /api/reseller/join-code":                                 accessTokenAnyRule,
	"GET /api/organization/reseller-binding":                      accessTokenAnyRule,
	"GET /api/organization/reseller-binding/preview":              accessTokenAnyRule,
	"GET /api/reseller/brand":                                     accessTokenAnyRule,
	"GET /api/organization/logs/export":                           accessTokenAnyRule,
	"GET /api/reseller/customers/:id/models":                      accessTokenAnyRule,
	"GET /api/reseller/customers/:id/pricing":                     accessTokenAnyRule,
	"GET /api/reseller/keys":                                      accessTokenAnyRule,
	"GET /api/reseller/keys/models":                               accessTokenAnyRule,
	"GET /api/reseller/earnings":                                  accessTokenAnyRule,
	"GET /api/reseller/settlements":                               accessTokenAnyRule,
	"GET /api/reseller/settlements/adjustments":                   accessTokenAnyRule,
	"GET /api/reseller/payouts":                                   accessTokenAnyRule,
	"GET /api/reseller/customer-payments":                         accessTokenAnyRule,
	"GET /api/reseller/wallet":                                    accessTokenAnyRule,
	"PUT /api/reseller/low-balance-threshold":                     accessTokenSessionRule,
	"POST /api/reseller/model-pricing-sheet/parse":                accessTokenSessionRule,
	"POST /api/reseller/model-pricing-sheet/export":               accessTokenSessionRule,
	"GET /api/user/:id/channel-bindings":                          accessTokenScopeRule("user:read"),
	"GET /api/user/export":                                        accessTokenScopeRule("user:read"),
	"GET /api/user/invitees":                                      accessTokenScopeRule("profile:read"),
	"GET /api/user/notifications":                                 accessTokenAnyRule,
	"POST /api/admin/organizations/":                              accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/:id/credit":                    accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/:id/sso-domains":               accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/accounts":                      accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/applications/:id/approve":      accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/applications/:id/reject":       accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/bind-requests/:id/approve":     accessTokenScopeRule("user:write"),
	"POST /api/admin/organizations/bind-requests/:id/reject":      accessTokenScopeRule("user:write"),
	"POST /api/admin/reconciliation/alibaba-bill":                 accessTokenScopeRule("billing:write"),
	"POST /api/admin/reseller-settlements/close":                  accessTokenScopeRule("billing:write"),
	"POST /api/admin/reseller-settlements/clawback":               accessTokenSessionRule,
	"POST /api/admin/reseller-adjustments":                        accessTokenSessionRule,
	"POST /api/admin/reseller-payouts":                            accessTokenSessionRule,
	"PUT /api/admin/reseller-acquiring-fees":                      accessTokenSessionRule,
	"POST /api/admin/topup-orders/chargeback":                     accessTokenSessionRule,
	"POST /api/organization/reseller/leave":                       accessTokenSessionRule,
	"POST /api/organization/reseller-binding/accept":              accessTokenSessionRule,
	"POST /api/organization/reseller-binding/apply":               accessTokenSessionRule,
	"POST /api/reseller/bind-requests":                            accessTokenSessionRule,
	"POST /api/reseller/bind-requests/:id/approve":                accessTokenSessionRule,
	"POST /api/admin/topup-orders/wondergate-resync":              accessTokenScopeRule("billing:write"),
	"POST /api/admin/reconciliation/byteplus-bill":                accessTokenScopeRule("billing:write"),
	"GET /api/admin/reconciliation/byteplus-credentials":          accessTokenScopeRule("billing:read"),
	"DELETE /api/admin/reconciliation/byteplus-credentials":       accessTokenScopeRule("billing:write"),
	"POST /api/admin/organizations/model-pricing-sheet/parse":     accessTokenScopeRule("organizations:write"),
	"POST /api/admin/organizations/model-pricing-sheet/export":    accessTokenScopeRule("organizations:read"),
	"POST /api/admin/reconciliation/upstream-bill":                accessTokenScopeRule("billing:read"),
	"POST /api/admin/upstream/identity/baseline":                  accessTokenScopeRule("ops:write"),
	"POST /api/admin/upstream/identity/probe":                     accessTokenScopeRule("ops:write"),
	"POST /api/admin/upstream/price-source/test":                  accessTokenScopeRule("ops:write"),
	"POST /api/admin/upstream/probe-all":                          accessTokenScopeRule("ops:write"),
	"POST /api/organization/allocate":                             accessTokenSessionRule,
	"POST /api/organization/apply":                                accessTokenSessionRule,
	"POST /api/organization/byok":                                 accessTokenSessionRule,
	"POST /api/organization/customers":                            accessTokenSessionRule,
	"POST /api/organization/invitations":                          accessTokenSessionRule,
	"POST /api/organization/invitations/:id/resend":               accessTokenSessionRule,
	"POST /api/organization/invitations/accept":                   accessTokenSessionRule,
	"POST /api/organization/keys":                                 accessTokenSessionRule,
	"POST /api/organization/keys/:token_id/key":                   accessTokenSessionRule,
	"POST /api/organization/leave":                                accessTokenSessionRule,
	"POST /api/organization/revoke":                               accessTokenSessionRule,
	"POST /api/organization/workspaces":                           accessTokenSessionRule,
	"POST /api/organization/workspaces/:id/keys":                  accessTokenSessionRule,
	"POST /api/organization/workspaces/:id/tokens":                accessTokenSessionRule,
	"POST /api/option/lark_test":                                  accessTokenScopeRule("option:write"),
	"POST /api/personal_byok/channels":                            accessTokenSessionRule,
	"POST /api/personal_byok/keys":                                accessTokenSessionRule,
	"POST /api/ratio_sync/vendor_price_changes/:id/accept":        accessTokenScopeRule("option:write"),
	"POST /api/ratio_sync/vendor_price_changes/:id/reject":        accessTokenScopeRule("option:write"),
	"POST /api/ratio_sync/vendor_prices/refresh":                  accessTokenScopeRule("option:write"),
	"POST /api/ratio_sync/upstream_schedule/run":                  accessTokenScopeRule("option:write"), // Fork
	"POST /api/reseller/customers/:id/invitations":                accessTokenSessionRule,
	"POST /api/reseller/customers/:id/invitations/:inv_id/resend": accessTokenSessionRule,
	"POST /api/reseller/keys":                                     accessTokenSessionRule,
	"POST /api/reseller/keys/:token_id/key":                       accessTokenSessionRule,
	"POST /api/reseller/wallet/purchase":                          accessTokenSessionRule,
	"POST /api/user/:id/channel-bindings":                         accessTokenScopeRule("user:write"),
	"POST /api/user/notifications/read":                           accessTokenSessionRule,
	"POST /api/user/wondergate/amount":                            accessTokenScopeRule("wallet:read"),
	"POST /api/user/wondergate/pay":                               accessTokenScopeRule("wallet:write"),
	"PUT /api/admin/organizations/:id":                            accessTokenScopeRule("user:write"),
	"PUT /api/admin/organizations/:id/reseller-admins/:user_id":   accessTokenScopeRule("user:write"),
	"PUT /api/admin/organizations/:id/routing":                    accessTokenScopeRule("user:write"),
	"PUT /api/admin/upstream/price-source/:channel_id":            accessTokenScopeRule("ops:write"),
	"PUT /api/admin/upstream/probe-config":                        accessTokenScopeRule("ops:write"),
	"PUT /api/organization/accounts/:user_id":                     accessTokenSessionRule,
	"PUT /api/organization/keys/:token_id":                        accessTokenSessionRule,
	"PUT /api/organization/workspaces/:id":                        accessTokenSessionRule,
	"PUT /api/personal_byok/fallback":                             accessTokenSessionRule,
	"PUT /api/ratio_sync/vendor_prices/manual":                    accessTokenScopeRule("option:write"),
	"PUT /api/ratio_sync/upstream_schedule":                       accessTokenScopeRule("option:write"), // Fork
	"PUT /api/reseller/brand":                                     accessTokenSessionRule,
	"PUT /api/reseller/join-code":                                 accessTokenSessionRule,
	"PUT /api/reseller/customers/:id/models":                      accessTokenSessionRule,
	"PUT /api/reseller/customers/:id/offer":                       accessTokenSessionRule,
	"PUT /api/reseller/customers/:id/pricing":                     accessTokenSessionRule,
	"PUT /api/reseller/keys/:token_id":                            accessTokenSessionRule,
	// Fork: distributor invitations and credit are dashboard-session only.
	"GET /api/organization/distributor-team":                           accessTokenSessionRule, // Fork: session only
	"POST /api/organization/distributor-team":                          accessTokenSessionRule,
	"GET /api/organization/distributor-offers":                         accessTokenSessionRule,
	"POST /api/organization/distributor-offers":                        accessTokenSessionRule,
	"GET /api/reseller/team":                                           accessTokenSessionRule, // Fork: scoped roster
	"POST /api/reseller/children/management-request":                   accessTokenSessionRule, // Fork: self-service capability request
	"POST /api/admin/organizations/applications/:id/management-review": accessTokenSessionRule, // Fork: explicit administrator decision
	"GET /api/reseller/children":                                       accessTokenSessionRule,
	"POST /api/reseller/children":                                      accessTokenSessionRule,
	"POST /api/reseller/children/cancel":                               accessTokenSessionRule,
	"POST /api/reseller/children/accept-email":                         accessTokenSessionRule,
	"POST /api/reseller/children/manage":                               accessTokenSessionRule,
	"POST /api/reseller/children/grant":                                accessTokenSessionRule,
}

var (
	permissionRouteRulesMu sync.RWMutex
	permissionRouteRules   = map[string]accessTokenRouteRule{}
)

// DeclareAccessTokenPermissionRoute records that the Casbin permission guarding
// a route is also the token scope it requires. It runs while routes are
// registered and panics on conflicting declarations.
func DeclareAccessTokenPermissionRoute(method, fullPath string, permission authz.Permission) {
	key := method + " " + fullPath
	rule := accessTokenScopeRule(service.AccessTokenScopeOf(permission))
	if _, ok := accessTokenRouteRules[key]; ok {
		panic(fmt.Sprintf("access token route %s is declared twice", key))
	}
	permissionRouteRulesMu.Lock()
	defer permissionRouteRulesMu.Unlock()
	if existing, ok := permissionRouteRules[key]; ok && existing != rule {
		panic(fmt.Sprintf("access token route %s is declared with %s and %s", key, existing.scope, rule.scope))
	}
	permissionRouteRules[key] = rule
}

// AccessTokenRouteRule returns the rule for "METHOD /full/path".
func AccessTokenRouteRule(key string) (accessTokenRouteRule, bool) {
	if rule, ok := accessTokenRouteRules[key]; ok {
		return rule, true
	}
	permissionRouteRulesMu.RLock()
	defer permissionRouteRulesMu.RUnlock()
	rule, ok := permissionRouteRules[key]
	return rule, ok
}

// AccessTokenRouteRuleKeys lists every declared route key, sorted.
func AccessTokenRouteRuleKeys() []string {
	permissionRouteRulesMu.RLock()
	keys := slices.Collect(maps.Keys(permissionRouteRules))
	permissionRouteRulesMu.RUnlock()
	keys = slices.AppendSeq(keys, maps.Keys(accessTokenRouteRules))
	slices.Sort(keys)
	return keys
}

// Scope returns the token scope the rule requires, or "" for any/session rules.
func (rule accessTokenRouteRule) Scope() string {
	return rule.scope
}

// Kind names the rule category: "scope", "any" or "session".
func (rule accessTokenRouteRule) Kind() string {
	switch rule.kind {
	case accessTokenRuleScope:
		return "scope"
	case accessTokenRuleAny:
		return "any"
	case accessTokenRuleSession:
		return "session"
	}
	return ""
}
