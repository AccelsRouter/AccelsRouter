package service

// Fork-only organization budget notifications. When a request is blocked by an
// org budget/wallet gate, the org owner is alerted so they can top up or raise
// a budget. Delivery reuses the platform's per-user notification channel
// (email/webhook/bark/gotify) and its built-in hourly, per-type cooldown
// (NotifyUser -> CheckNotificationLimit), so a burst of blocked requests sends
// at most one message per hour per reason. Everything runs off the hot path in
// a goroutine and is best-effort.

import (
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/bytedance/gopkg/util/gopool"
)

// Distinct notify types keep each reason's cooldown independent and separate
// from the owner's personal quota reminders.
const (
	notifyOrgWalletInsufficient = "org_wallet_insufficient"
	notifyOrgMemberBudget       = "org_member_budget"
	notifyOrgWorkspaceBudget    = "org_workspace_budget"
	notifyOrgLowBalance         = "org_low_balance"
)

// orgNotifyThrottle collapses a storm of blocked requests before any work is
// done: it caps attempts to one per org+reason per window, so a burst does not
// spawn a goroutine + two DB reads per blocked request. Actual delivery is
// still gated by NotifyUser's hourly per-user cooldown; this only avoids the
// upstream amplification. The tiny map (bounded by active orgs) is acceptable.
var (
	orgNotifyThrottle    sync.Map // "orgId:reason" -> time.Time of last attempt
	orgNotifyThrottleTTL = 5 * time.Minute
)

func shouldAttemptOrgNotify(orgId int, reason string) bool {
	key := fmt.Sprintf("%d:%s", orgId, reason)
	now := time.Now()
	if v, ok := orgNotifyThrottle.Load(key); ok {
		if now.Sub(v.(time.Time)) < orgNotifyThrottleTTL {
			return false
		}
	}
	orgNotifyThrottle.Store(key, now)
	return true
}

// notifyOrgOwnerBudget alerts the org owner about a budget/wallet block.
// reason is one of "wallet" | "member" | "workspace".
func notifyOrgOwnerBudget(orgId int, reason string) {
	if !shouldAttemptOrgNotify(orgId, reason) {
		return
	}
	var notifyType, prompt, notice string
	switch reason {
	case "wallet":
		notifyType, prompt = notifyOrgWalletInsufficient, "组织钱包余额不足"
		notice = "Requests are being refused: the wallet of organization {{org}} is empty"
	case "member":
		notifyType, prompt = notifyOrgMemberBudget, "组织成员本月预算已用尽"
		notice = "Requests are being refused: a member of organization {{org}} has used up this month's budget"
	case "workspace":
		notifyType, prompt = notifyOrgWorkspaceBudget, "组织 workspace 本月预算已用尽"
		notice = "Requests are being refused: a workspace of organization {{org}} has used up this month's budget"
	default:
		return
	}
	gopool.Go(func() {
		org, err := model.GetOrganizationById(orgId)
		if err != nil || org == nil {
			return
		}
		// In the console too, for everyone who runs the organization.
		model.NotifyOrgAdminsOnce(orgId, common.NewMessage(notice, map[string]any{"org": org.Name}))
		if org.OwnerUserId == 0 {
			return
		}
		owner, err := model.GetUserById(org.OwnerUserId, false)
		if err != nil || owner == nil {
			return
		}
		title := prompt
		content, values := orgBudgetContent(owner.GetSetting().NotifyType, org.Name, prompt)
		if err := NotifyUser(owner.Id, owner.Email, owner.GetSetting(), dto.NewNotify(notifyType, title, content, values)); err != nil {
			// A limit-exceeded "error" is the expected cooldown, not a fault;
			// log at info level via SysLog so it stays quiet.
			logger.LogInfo(nil, fmt.Sprintf("org budget notify skipped for org %d (%s): %s", orgId, reason, err.Error()))
		}
	})
}

// orgBudgetContent renders the message body per delivery channel (HTML for
// email/webhook, plain for bark/gotify).
func orgBudgetContent(notifyType, orgName, prompt string) (string, []interface{}) {
	switch notifyType {
	case dto.NotifyTypeBark, dto.NotifyTypeGotify:
		return "组织「{{value}}」{{value}}，请及时处理。", []interface{}{orgName, prompt}
	default:
		return "组织「{{value}}」{{value}}，为了不影响使用，请及时充值或调整预算。", []interface{}{orgName, prompt}
	}
}

type orgLowBalanceState struct {
	mu        sync.Mutex
	lastCheck time.Time
	alerted   bool
}

var (
	orgLowBalanceStates        sync.Map // orgId (int) -> *orgLowBalanceState
	orgLowBalanceCheckInterval = time.Minute
)

func getOrgLowBalanceState(orgId int) *orgLowBalanceState {
	v, _ := orgLowBalanceStates.LoadOrStore(orgId, &orgLowBalanceState{})
	return v.(*orgLowBalanceState)
}

// ResetOrgLowBalanceAlert clears the low-balance alerted flag for an org (e.g.
// after its threshold is updated or funds are added).
func ResetOrgLowBalanceAlert(orgId int) {
	if v, ok := orgLowBalanceStates.Load(orgId); ok {
		st := v.(*orgLowBalanceState)
		st.mu.Lock()
		st.alerted = false
		st.lastCheck = time.Time{}
		st.mu.Unlock()
	}
}

// checkOrgLowBalanceAsync triggers an asynchronous low-balance check for an
// organization after a debit, throttled per org so hot-path calls stay cheap.
func checkOrgLowBalanceAsync(orgId int) {
	if orgId <= 0 || model.EffectiveOrgLowBalanceThreshold(orgId) <= 0 {
		return
	}
	st := getOrgLowBalanceState(orgId)
	now := time.Now()
	st.mu.Lock()
	if orgLowBalanceCheckInterval > 0 && !st.lastCheck.IsZero() && now.Sub(st.lastCheck) < orgLowBalanceCheckInterval {
		st.mu.Unlock()
		return
	}
	st.lastCheck = now
	st.mu.Unlock()
	gopool.Go(func() {
		checkOrgLowBalance(orgId, now)
	})
}

func checkOrgLowBalance(orgId int, now time.Time) {
	threshold := model.EffectiveOrgLowBalanceThreshold(orgId)
	if threshold <= 0 {
		return
	}
	org, err := model.GetOrganizationById(orgId)
	if err != nil || org == nil || org.Status != model.OrgStatusActive {
		return
	}
	st := getOrgLowBalanceState(orgId)
	st.mu.Lock()
	if org.SpendingBalance() >= threshold {
		st.alerted = false
		st.mu.Unlock()
		return
	}
	if st.alerted {
		st.mu.Unlock()
		return
	}
	st.alerted = true
	st.mu.Unlock()

	thresholdStr := logger.FormatQuota(threshold)
	remainingStr := logger.FormatQuota(max(org.SpendingBalance(), 0))
	fields := map[string]any{
		"org":       org.Name,
		"threshold": thresholdStr,
		"remaining": remainingStr,
	}

	var prompt, notice string
	if org.Type == model.OrgTypeReseller {
		prompt = fmt.Sprintf("分销商钱包余额已低于预警阈值 %s（剩余 %s）", thresholdStr, remainingStr)
		notice = "The wallet balance of distributor {{org}} is below {{threshold}} (remaining: {{remaining}}). Please top up soon."
	} else {
		resellerId, _ := model.GetCustomerResellerOrgId(orgId)
		if resellerId > 0 && org.FundingMode != model.OrgFundingDirect {
			prompt = fmt.Sprintf("组织可用额度已低于预警阈值 %s（剩余 %s），请联系分销商补充额度", thresholdStr, remainingStr)
			notice = "The available allowance of organization {{org}} is below {{threshold}} (remaining: {{remaining}}). Please contact your distributor to top up."
			model.NotifyOrgAdminsOnce(resellerId, common.NewMessage(
				"Customer {{org}} allowance is below {{threshold}} (remaining: {{remaining}}).",
				fields,
			))
		} else {
			prompt = fmt.Sprintf("组织钱包余额已低于预警阈值 %s（剩余 %s）", thresholdStr, remainingStr)
			notice = "The wallet balance of organization {{org}} is below {{threshold}} (remaining: {{remaining}}). Please top up soon."
		}
	}

	model.NotifyOrgAdminsOnce(orgId, common.NewMessage(notice, fields))
	if org.OwnerUserId == 0 {
		return
	}
	owner, err := model.GetUserById(org.OwnerUserId, false)
	if err != nil || owner == nil {
		return
	}
	content, values := orgBudgetContent(owner.GetSetting().NotifyType, org.Name, prompt)
	if err := NotifyUser(owner.Id, owner.Email, owner.GetSetting(), dto.NewNotify(notifyOrgLowBalance, "余额不足预警", content, values)); err != nil {
		logger.LogInfo(nil, fmt.Sprintf("org low-balance notify skipped for org %d: %s", orgId, err.Error()))
	}
}
