package i18n

// Message keys of i18n/locales/*.yaml, for text the backend translates itself:
// errors returned to AI clients, emails and notifications. Web console messages
// are not listed here; the web console translates them (see common.Message).

// Errors returned to AI clients
const (
	MsgDatabaseError          = "common.database_error"
	MsgAuthUserBanned         = "auth.user_banned"
	MsgTokenGetInfoFailed     = "token.get_info_failed"
	MsgTokenInvalid           = "token.invalid"
	MsgTokenNotProvided       = "token.not_provided"
	MsgTokenStatusUnavailable = "token.status_unavailable"

	MsgAuthClientIPUnresolved     = "auth.client_ip_unresolved"
	MsgAuthTokenIPNotAllowed      = "auth.token_ip_not_allowed"
	MsgAuthTokenGroupForbidden    = "auth.token_group_forbidden"
	MsgAuthTokenGroupDeprecated   = "auth.token_group_deprecated"
	MsgAuthChannelSelectForbidden = "auth.channel_select_forbidden"

	MsgRateLimitReached           = "rate_limit.reached"
	MsgRateLimitTotalReached      = "rate_limit.total_reached"
	MsgRateLimitDailyTokenReached = "rate_limit.daily_token_reached"

	MsgDistributorInvalidRequest               = "distributor.invalid_request"
	MsgDistributorInvalidChannelId             = "distributor.invalid_channel_id"
	MsgDistributorChannelDisabled              = "distributor.channel_disabled"
	MsgDistributorTokenNoModelAccess           = "distributor.token_no_model_access"
	MsgDistributorTokenModelForbidden          = "distributor.token_model_forbidden"
	MsgDistributorModelNameRequired            = "distributor.model_name_required"
	MsgDistributorInvalidPlayground            = "distributor.invalid_playground_request"
	MsgDistributorGroupAccessDenied            = "distributor.group_access_denied"
	MsgDistributorGetChannelFailed             = "distributor.get_channel_failed"
	MsgDistributorModelNotFound                = "distributor.model_not_found"
	MsgDistributorNoAvailableChannel           = "distributor.no_available_channel"
	MsgDistributorNoAvailableChannelTaskPlugin = "distributor.no_available_channel_task_plugin"
	MsgDistributorInvalidParseModel            = "distributor.invalid_request_parse_model"

	// Fork: distributor pricing and availability.
	MsgDistributorUnavailable            = "quota.distributor_unavailable"
	MsgDistributorPrice                  = "quota.distributor_price"
	MsgQuotaUserInsufficient             = "quota.user_insufficient"
	MsgQuotaPreConsumeInsufficient       = "quota.pre_consume_insufficient"
	MsgQuotaSubscriptionInsufficient     = "quota.subscription_insufficient"
	MsgRelayModelPriceNotConfigured      = "relay.model_price_not_configured"
	MsgRelayModelPriceNotConfiguredAdmin = "relay.model_price_not_configured_admin"
	MsgRelayTaskUsagePriceUnsupported    = "relay.task_usage_price_unsupported"
	MsgRelaySharedTaskPriceNeedsOverride = "relay.shared_task_price_needs_override"
	MsgRelayTaskPriceNotConfigured       = "relay.task_price_not_configured"
	MsgRelayTaskChannelDisabled          = "relay.task_channel_disabled"
	MsgRelayGroupSaturated               = "relay.group_saturated"
	MsgRelayGroupUpstreamSaturated       = "relay.group_upstream_saturated"
	MsgRelayRetryGetChannelFailed        = "relay.retry_get_channel_failed"
	MsgRelayRetryNoAvailableChannel      = "relay.retry_no_available_channel"
	MsgRelayAccessTokenUnsupported       = "relay.access_token_unsupported"
	MsgRelayRequestRejected              = "relay.request_rejected"
	MsgRelayRequestPluginFailed          = "relay.request_plugin_failed"
	MsgRelayResponseRejected             = "relay.response_rejected"
	MsgRelayUpstreamNoOutput             = "relay.upstream_no_output"
)

// Emails and the name of the token created at registration, in the
// recipient's language
const (
	MsgUserDefaultTokenName = "user.default_token_name"

	MsgEmailVerificationSubject  = "email.verification.subject"
	MsgEmailVerificationGreeting = "email.verification.greeting"
	MsgEmailVerificationCode     = "email.verification.code"
	MsgEmailVerificationValidity = "email.verification.validity"

	MsgEmailPasswordResetSubject      = "email.password_reset.subject"
	MsgEmailPasswordResetGreeting     = "email.password_reset.greeting"
	MsgEmailPasswordResetLink         = "email.password_reset.link"
	MsgEmailPasswordResetLinkFallback = "email.password_reset.link_fallback"
	MsgEmailPasswordResetValidity     = "email.password_reset.validity"

	MsgEmailBindingSubject     = "email.binding.subject"
	MsgEmailBindingNewIntro    = "email.binding.new_intro"
	MsgEmailBindingOldIntro    = "email.binding.old_intro"
	MsgEmailBindingCode        = "email.binding.code"
	MsgEmailBindingNewValidity = "email.binding.new_validity"
	MsgEmailBindingOldValidity = "email.binding.old_validity"

	MsgEmailSecurityNoticeSubject = "email.security_notice.subject"
	MsgEmailSecurityNoticeChanged = "email.security_notice.changed"
	MsgEmailSecurityNoticeAdvice  = "email.security_notice.advice"

	MsgSecurityEventPasswordUpdated      = "email.security_event.password_updated"
	MsgSecurityEventEmailChangeRequested = "email.security_event.email_change_requested"
	MsgSecurityEventEmailChanged         = "email.security_event.email_changed"
	MsgSecurityEventEmailConfirmed       = "email.security_event.email_confirmed"
	MsgSecurityEventLoginLinked          = "email.security_event.login_linked"
	MsgSecurityEventLoginUnlinked        = "email.security_event.login_unlinked"
	MsgSecurityEventWeChatLinked         = "email.security_event.wechat_linked"
)

// Low-quota notices, in the recipient's saved language
const (
	MsgNotifyQuotaLowTitle             = "notify.quota_low_title"
	MsgNotifySubscriptionQuotaLowTitle = "notify.subscription_quota_low_title"
	MsgNotifyQuotaLowBark              = "notify.quota_low_bark"
	MsgNotifyQuotaLowGotify            = "notify.quota_low_gotify"
	MsgNotifyQuotaLowEmail             = "notify.quota_low_email"
)

// Channel notices sent to administrators who receive them and to model update
// watchers
const (
	MsgChannelNotifyDisabledSubject  = "channel.notify_disabled_subject"
	MsgChannelNotifyDisabledContent  = "channel.notify_disabled_content"
	MsgChannelNotifyEnabledSubject   = "channel.notify_enabled_subject"
	MsgChannelNotifyEnabledContent   = "channel.notify_enabled_content"
	MsgChannelNotifyScheduledSubject = "channel.notify_scheduled_subject"
	MsgChannelTestCompletedSubject   = "channel.test_completed_subject"
	MsgChannelTestCompletedContent   = "channel.test_completed_content"
	MsgChannelResponseTimeExceeded   = "channel.response_time_exceeded"

	MsgChannelUpstreamUpdateNotifySubject   = "channel.upstream_update_notify_subject"
	MsgChannelUpstreamUpdateSummary         = "channel.upstream_update_summary"
	MsgChannelUpstreamUpdateChangedChannels = "channel.upstream_update_changed_channels"
	MsgChannelUpstreamUpdateMoreChannels    = "channel.upstream_update_more_channels"
	MsgChannelUpstreamUpdateAddedModels     = "channel.upstream_update_added_models"
	MsgChannelUpstreamUpdateRemovedModels   = "channel.upstream_update_removed_models"
	MsgChannelUpstreamUpdateFailedChannels  = "channel.upstream_update_failed_channels"
	MsgChannelUpstreamUpdateMoreOmitted     = "channel.upstream_update_more_omitted"
)

// Lark messages: the alert card for an upstream channel that keeps failing, and
// the test card of the settings page. The same keys are used by pkg/larknotify.
const (
	MsgLarkAlertTitle            = "lark.alert_title"
	MsgLarkAlertFieldChannel     = "lark.alert_field_channel"
	MsgLarkAlertFieldModel       = "lark.alert_field_model"
	MsgLarkAlertFieldFailures    = "lark.alert_field_failures"
	MsgLarkAlertFailuresValue    = "lark.alert_failures_value"
	MsgLarkAlertFieldStatus      = "lark.alert_field_status"
	MsgLarkAlertFieldCallers     = "lark.alert_field_callers"
	MsgLarkAlertCallerToken      = "lark.alert_caller_token"
	MsgLarkAlertCallerGroup      = "lark.alert_caller_group"
	MsgLarkAlertUnknownUser      = "lark.alert_unknown_user"
	MsgLarkAlertMoreCallers      = "lark.alert_more_callers"
	MsgLarkAlertFieldError       = "lark.alert_field_error"
	MsgLarkAlertFieldRequest     = "lark.alert_field_request"
	MsgLarkAlertNote             = "lark.alert_note"
	MsgLarkTestTitle             = "lark.test_title"
	MsgLarkTestFieldPurpose      = "lark.test_field_purpose"
	MsgLarkTestFieldNote         = "lark.test_field_note"
	MsgLarkTestNoteText          = "lark.test_note_text"
	MsgLarkTestPurposeEnterprise = "lark.test_purpose_enterprise"
	MsgLarkTestPurposeAlert      = "lark.test_purpose_alert"
)

// Lark abnormal usage card. The same keys are used by pkg/larknotify.
const (
	MsgLarkUsageTitle        = "lark.usage_title"
	MsgLarkUsageKindAnomaly  = "lark.usage_kind_anomaly"
	MsgLarkUsageKindDaily    = "lark.usage_kind_daily"
	MsgLarkUsageKindMonthly  = "lark.usage_kind_monthly"
	MsgLarkUsageAnomalyValue = "lark.usage_anomaly_value"
	MsgLarkUsageNewUserValue = "lark.usage_new_user_value"
	MsgLarkUsageDailyValue   = "lark.usage_daily_value"
	MsgLarkUsageMonthlyValue = "lark.usage_monthly_value"
	MsgLarkUsageMore         = "lark.usage_more"
	MsgLarkUsageNote         = "lark.usage_note"
)

// Lark supplier archive model card. The same keys are used by pkg/larknotify.
const (
	MsgLarkSupplierModelsTitle        = "lark.supplier_models_title"
	MsgLarkSupplierModelsFieldAdded   = "lark.supplier_models_field_added"
	MsgLarkSupplierModelsFieldRemoved = "lark.supplier_models_field_removed"
	MsgLarkSupplierModelsFieldPrice   = "lark.supplier_models_field_price"
	MsgLarkSupplierModelsRow          = "lark.supplier_models_row"
	MsgLarkSupplierModelsPriceRow     = "lark.supplier_models_price_row"
	MsgLarkSupplierModelsNoDiscount   = "lark.supplier_models_no_discount"
	MsgLarkSupplierModelsMore         = "lark.supplier_models_more"
	MsgLarkSupplierModelsNote         = "lark.supplier_models_note"
)

// Lark vendor list price card. The same keys are used by pkg/larknotify.
const (
	MsgLarkVendorPriceTitle       = "lark.vendor_price_title"
	MsgLarkVendorPriceKindPending = "lark.vendor_price_kind_pending"
	MsgLarkVendorPriceKindChanged = "lark.vendor_price_kind_changed"
	MsgLarkVendorPriceKindNew     = "lark.vendor_price_kind_new"
	MsgLarkVendorPriceInUse       = "lark.vendor_price_in_use"
	MsgLarkVendorPriceTier        = "lark.vendor_price_tier"
	MsgLarkVendorPriceCacheRead   = "lark.vendor_price_cache_read"
	MsgLarkVendorPriceCacheWrite  = "lark.vendor_price_cache_write"
	MsgLarkVendorPriceAudioInput  = "lark.vendor_price_audio_input"
	MsgLarkVendorPriceAdded       = "lark.vendor_price_added"
	MsgLarkVendorPriceRemoved     = "lark.vendor_price_removed"
	MsgLarkVendorPriceBandPeak    = "lark.vendor_price_band_peak"
	MsgLarkVendorPriceBandOffPeak = "lark.vendor_price_band_off_peak"
	MsgLarkVendorPriceFieldFailed = "lark.vendor_price_field_failed"
	MsgLarkVendorPriceMore        = "lark.vendor_price_more"
	MsgLarkVendorPriceNote        = "lark.vendor_price_note"
	MsgLarkVendorPriceTitleBelow  = "lark.vendor_price_title_below"
	MsgLarkVendorPriceFieldBelow  = "lark.vendor_price_field_below"
	MsgLarkVendorPriceBelow       = "lark.vendor_price_below"
	MsgLarkVendorPriceFieldRate   = "lark.vendor_price_field_rate"
	MsgLarkVendorPriceRateDrift   = "lark.vendor_price_rate_drift"
	MsgLarkVendorPriceUnitAt      = "lark.vendor_price_unit_at"
	MsgLarkVendorPriceUnitInput   = "lark.vendor_price_unit_input"
	MsgLarkVendorPriceUnitOutput  = "lark.vendor_price_unit_output"
	MsgLarkVendorPriceUnitCacheR  = "lark.vendor_price_unit_cache_read"
	MsgLarkVendorPriceUnitCacheW  = "lark.vendor_price_unit_cache_write"
	MsgLarkVendorPriceUnitAudioIn = "lark.vendor_price_unit_audio_input"
	MsgLarkVendorPriceUnitImageIn = "lark.vendor_price_unit_image_input"
)

// Fork: distributor access and invitation messages.
const (
	MsgOrgSuspended                   = "custom.OrgSuspended"
	MsgWorkspaceSuspended             = "custom.WorkspaceSuspended"
	MsgDistributorSuspended           = "custom.DistributorSuspended"
	MsgOrgModelDenied                 = "custom.OrgModelDenied"
	MsgChildInviteSubject             = "custom.ChildInviteSubject"
	MsgChildInvite                    = "custom.ChildInvite"
	MsgChildInviteQuoted              = "custom.ChildInviteQuoted"
	MsgOrgBudgetExceeded              = "custom.OrgBudgetExceeded"
	MsgWorkspaceBudgetExceeded        = "custom.WorkspaceBudgetExceeded"
	MsgOrgWalletInsufficient          = "custom.OrgWalletInsufficient"
	MsgDistributorBalanceInsufficient = "custom.DistributorBalanceInsufficient"
)
