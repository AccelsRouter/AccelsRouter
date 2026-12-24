package service

// Fork-only organization funding source (design doc: "wrouter 组织与分销架构").
// OpenRouter-style key-level billing: a request bills the organization that
// owns the workspace its API token is bound to. Three enforcement tiers,
// matching OpenRouter (key limit → workspace budget → org credits): the token
// remain-quota (existing pre-consume), the workspace monthly budget, and the
// org wallet. A per-seat member budget is an optional extra gate. Plugs into
// the existing FundingSource seam next to WalletFunding and SubscriptionFunding.
//
// Invariants:
//   - Reserve is a single atomic conditional UPDATE on the org wallet; an
//     insufficient balance never mutates anything.
//   - Member and workspace budgets are enforced at reserve time (hard gate);
//     the settle-overshoot path records spend past the budget instead of
//     dropping the debt, so budgets throttle FUTURE requests, never erase
//     consumed cost.
//   - Every failure path unwinds its own partial counters.

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

const BillingSourceOrgWallet = "org_wallet"

var (
	errOrgBudgetExceeded       = errors.New("org member monthly budget exceeded")
	errWorkspaceBudgetExceeded = errors.New("workspace monthly budget exceeded")
	// Distinct from ErrInsufficientWalletQuota on purpose: preConsume rewrites
	// that sentinel into a personal-quota message, which would mislead managed
	// users; this one flows through untouched and is mapped below.
	errOrgWalletInsufficient = errors.New("organization wallet quota insufficient")
	// Route-2: the reseller's own cost balance (its wallet) could not cover the
	// per-model wholesale cost of this call, so the platform cannot be paid — the
	// call is refused rather than served at a loss.
	errResellerBalanceInsufficient = errors.New("reseller cost balance insufficient")
)

// OrgWalletFunding charges the managing organization's wallet.
type OrgWalletFunding struct {
	budgetPeriod   model.BudgetPeriod
	sourceRates    *sourceRates
	legacyRounding bool // Preserve pre-minimum asynchronous reservations.
	failedOrgID    int
	platformID     int
	directID       int
	parentID       int
	parentRatio    float64
	orgId          int
	userId         int
	workspaceId    int // 0 = token not bound to a workspace
	consumed       int // reserved org quota (for refund), in charged (discounted) units
	// stdConsumed is the standard (list-price) quota reserved and settled so
	// far. The wallets are charged up to charge(stdConsumed) in total, so a
	// request's price is rounded once, on its whole amount — the figure the
	// usage rollup records — and not once per reservation and settlement,
	// which left the wallet a unit away from the books.
	stdConsumed int
	// discountRatio in (0,2] is the reseller's per-model-series retail discount
	// for THIS request's model (1.0 = none). It scales what the org wallet and
	// the member/workspace budget counters are charged, and nothing else — the
	// platform's price computation, consume log and channel stats stay standard.
	// This is the only place a reseller customer's discount reaches actual money.
	discountRatio float64
	// Route-2 (two-pool billing): when this customer belongs to a reseller,
	// resellerOrgId is that reseller's org and wholesaleRatio is the per-model
	// wholesale ratio (in (0,2]; 1.0 = reseller pays full standard). Each call
	// debits the reseller's wallet by standard × wholesaleRatio in addition to
	// the customer wallet at retail. resellerConsumed tracks the reserved amount
	// so Refund/Settle can unwind it exactly (same discipline as `consumed`).
	resellerOrgId    int
	wholesaleRatio   float64
	resellerConsumed int
	// directPay marks a reseller's customer that pays the platform itself: the
	// customer wallet holds its own payments and covers the whole call, so the
	// reseller's wallet is never touched. resellerOrgId and wholesaleRatio stay
	// set, because the usage rollup still records the wholesale price and the
	// margin over it as the reseller's commission.
	directPay bool
}

func (o *OrgWalletFunding) accounts() model.DistributorAccounts {
	return model.DistributorAccounts{DirectID: o.directID, PlatformID: o.platformID}
}
func (o *OrgWalletFunding) usesDistributorAccounts() bool {
	return (o.parentID > 0 || o.directID > 0 || o.platformID > 0) && !o.directPay
}

// debitsReseller reports whether a call also draws on the reseller's wallet.
func (o *OrgWalletFunding) debitsReseller() bool {
	return o.resellerOrgId > 0 && !o.directPay
}

func (o *OrgWalletFunding) Source() string { return BillingSourceOrgWallet }

// Snapshot captures the funding for a task that settles after the request
// is gone (async video/image tasks); OrgWalletFundingFromSnapshot restores it.
func (o *OrgWalletFunding) Snapshot() *model.TaskOrgFunding {
	return &model.TaskOrgFunding{
		BudgetPeriod:    o.budgetPeriod,
		MinimumDebit:    !o.legacyRounding,
		PlatformGrantId: o.platformID, DirectDistributorId: o.directID,
		ParentResellerId: o.parentID,
		ParentRatio:      o.parentRatio,
		OrgId:            o.orgId,
		UserId:           o.userId,
		WorkspaceId:      o.workspaceId,
		DiscountRatio:    o.discountRatio,
		ResellerOrgId:    o.resellerOrgId,
		WholesaleRatio:   o.wholesaleRatio,
		Consumed:         o.consumed,
		StdConsumed:      o.stdConsumed,
		MarkupApplied:    o.discountRatio > 1 || o.wholesaleRatio > 1,
		ResellerConsumed: o.resellerConsumed,
		DirectPay:        o.directPay,
	}
}

func OrgWalletFundingFromSnapshot(snapshot *model.TaskOrgFunding) *OrgWalletFunding {
	funding := &OrgWalletFunding{
		budgetPeriod:   snapshot.BudgetPeriod,
		legacyRounding: !snapshot.MinimumDebit,
		platformID:     snapshot.PlatformGrantId, directID: snapshot.DirectDistributorId,
		parentID:         snapshot.ParentResellerId,
		parentRatio:      snapshot.ParentRatio,
		orgId:            snapshot.OrgId,
		userId:           snapshot.UserId,
		workspaceId:      snapshot.WorkspaceId,
		discountRatio:    snapshot.DiscountRatio,
		resellerOrgId:    snapshot.ResellerOrgId,
		wholesaleRatio:   snapshot.WholesaleRatio,
		consumed:         snapshot.Consumed,
		stdConsumed:      snapshot.StdConsumed,
		resellerConsumed: snapshot.ResellerConsumed,
		directPay:        snapshot.DirectPay,
	}
	// An in-flight task must settle at the rates used for its reservation.
	if !snapshot.MarkupApplied {
		funding.discountRatio = min(funding.discountRatio, 1)
		funding.wholesaleRatio = min(funding.wholesaleRatio, 1)
	}
	funding.discountRatio = orgBillingRatio(funding.discountRatio)
	funding.wholesaleRatio = orgBillingRatio(funding.wholesaleRatio)
	// A task submitted before snapshots carried the standard amount: recover
	// it from what the customer was charged.
	if funding.stdConsumed == 0 && funding.consumed != 0 {
		funding.stdConsumed = funding.consumed
		if r := funding.discountRatio; r != 1 {
			funding.stdConsumed = common.QuotaRound(float64(funding.consumed) / r)
		}
	}
	return funding
}

func orgBillingRatio(ratio float64) float64 {
	if ratio > 0 && ratio <= 2 {
		return ratio
	}
	return 1
}

// orgChargeAtRatio rounds the cumulative standard amount once. Decimal
// multiplication preserves half units such as 50 × 1.15 = 57.5.
func orgChargeAtRatio(amount int, ratio float64) (int, *common.QuotaClamp) {
	return roundedOrgCharge(amount, ratio, false)
}

func roundedOrgCharge(amount int, ratio float64, legacy bool) (int, *common.QuotaClamp) {
	ratio = orgBillingRatio(ratio)
	if ratio <= 1 {
		// Preserve the rounding of existing discounted reservations.
		charge, clamp := common.QuotaRoundChecked(float64(amount) * ratio)
		if !legacy && amount != 0 && charge == 0 {
			if amount < 0 {
				return -1, clamp
			}
			return 1, clamp
		}
		return charge, clamp
	}
	return common.QuotaFromDecimalChecked(decimal.NewFromInt(int64(amount)).Mul(decimal.NewFromFloat(ratio)))
}

// orgAmounts represents cumulative retail and wholesale totals. The wholesale
// amount is also needed for direct-pay reporting, even without a second debit.
type orgAmounts struct {
	retail, wholesale           int
	retailClamp, wholesaleClamp *common.QuotaClamp
}

func priceOrgUsage(standard int, retailRatio, wholesaleRatio float64, hasWholesale bool) orgAmounts {
	var amounts orgAmounts
	amounts.retail, amounts.retailClamp = orgChargeAtRatio(standard, retailRatio)
	if hasWholesale {
		amounts.wholesale, amounts.wholesaleClamp = orgChargeAtRatio(standard, wholesaleRatio)
	}
	return amounts
}

func (o *OrgWalletFunding) amountsAt(standard int) orgAmounts {
	if !o.legacyRounding {
		return priceOrgUsage(standard, o.discountRatio, o.wholesaleRatio, o.resellerOrgId > 0)
	}
	var a orgAmounts
	a.retail, a.retailClamp = roundedOrgCharge(standard, o.discountRatio, true)
	if o.resellerOrgId > 0 {
		a.wholesale, a.wholesaleClamp = roundedOrgCharge(standard, o.wholesaleRatio, true)
	}
	return a
}

func (o *OrgWalletFunding) wholesaleCharge(amount int) int {
	cost, _ := roundedOrgCharge(amount, o.wholesaleRatio, o.legacyRounding)
	return cost
}

func parentUsage(id int, ratio float64, before, after int, wholesale int64, direct, legacy bool) model.ParentUsage {
	parent := model.ParentUsage{ID: id}
	if id <= 0 {
		return parent
	}
	start, _ := roundedOrgCharge(before, ratio, legacy)
	end, _ := roundedOrgCharge(after, ratio, legacy)
	parent.Cost = int64(end - start)
	if direct {
		parent.Commission = wholesale - parent.Cost
	}
	return parent
}

// Apply differences of rounded cumulative prices, including on async refunds.
func (o *OrgWalletFunding) moveChain(total int, amounts orgAmounts, reserve bool) error {
	before, _ := roundedOrgCharge(o.stdConsumed, o.parentRatio, o.legacyRounding)
	after, clamp := roundedOrgCharge(total, o.parentRatio, o.legacyRounding)
	if reserve && clamp != nil {
		return errResellerBalanceInsufficient
	}
	deltas := []model.WalletDelta{{OrgID: o.orgId, Amount: amounts.retail - o.consumed}}
	if o.parentID > 0 {
		deltas = append(deltas, model.WalletDelta{OrgID: o.parentID, Amount: after - before})
	}
	if o.resellerOrgId > 0 {
		deltas = append(deltas, model.WalletDelta{OrgID: o.resellerOrgId, Amount: amounts.wholesale - o.resellerConsumed})
	}
	failed, err := o.accounts().Apply(reserve, deltas...)
	if err != nil {
		return err
	}
	o.failedOrgID = failed
	if failed == o.orgId {
		return errOrgWalletInsufficient
	}
	if failed > 0 {
		return errResellerBalanceInsufficient
	}
	o.resellerConsumed = amounts.wholesale
	return nil
}

func (o *OrgWalletFunding) PreConsume(stdAmount int) error {
	if o.budgetPeriod == "" {
		o.budgetPeriod = model.CurrentBudgetPeriod()
	}
	o.failedOrgID = 0
	if stdAmount < 0 {
		return errOrgWalletInsufficient
	}
	if stdAmount == 0 {
		// A zero estimate is not proof that the upstream call is free.
		deltas := []model.WalletDelta{{OrgID: o.orgId}}
		if o.debitsReseller() {
			deltas = append(deltas, model.WalletDelta{OrgID: o.resellerOrgId})
		}
		if !o.directPay && o.parentID > 0 {
			deltas = append(deltas, model.WalletDelta{OrgID: o.parentID})
		}
		failed, err := o.accounts().Check(deltas...)
		o.failedOrgID = failed
		if err != nil {
			return err
		}
		if failed == o.orgId {
			return errOrgWalletInsufficient
		}
		if failed > 0 {
			return errResellerBalanceInsufficient
		}
		return nil
	}
	// One request never costs more than a single-request quota; past it the
	// rounding below would saturate and reserve less than the request costs.
	if stdAmount > common.MaxQuota-o.stdConsumed {
		return errOrgWalletInsufficient
	}
	stdTotal := o.stdConsumed + stdAmount
	totals := o.amountsAt(stdTotal)
	if totals.retailClamp != nil {
		return errOrgWalletInsufficient
	}
	if totals.wholesaleClamp != nil {
		return errResellerBalanceInsufficient
	}
	retail, wholesale := totals.retail, totals.wholesale
	amount := retail - o.consumed
	// Rounding may leave the retail amount unchanged while wholesale rises.
	// 1. Member budget gate.
	ok, err := o.budgetPeriod.AddOrgAccountSpend(o.orgId, o.userId, amount, true)
	if err != nil {
		return err
	}
	if !ok {
		return errOrgBudgetExceeded
	}
	// 2. Workspace budget gate (unwind member counter on failure).
	ok, err = o.budgetPeriod.AddWorkspaceSpend(o.workspaceId, amount, true)
	if err == nil && !ok {
		err = errWorkspaceBudgetExceeded
	}
	if err != nil {
		if rErr := o.budgetPeriod.ReduceOrgAccountSpend(o.orgId, o.userId, amount); rErr != nil {
			common.SysError("org funding: unwind member spend failed: " + rErr.Error())
		}
		return err
	}
	// 3. Atomic wallet reserve (unwind both counters on failure).
	chain := o.usesDistributorAccounts()
	reserved := true
	if chain {
		err = o.moveChain(stdTotal, totals, true)
	} else {
		reserved, err = model.TryReserveOrgQuota(o.orgId, amount)
	}
	if err == nil && !reserved {
		err = errOrgWalletInsufficient
	}
	if err != nil {
		if rErr := o.budgetPeriod.ReduceOrgAccountSpend(o.orgId, o.userId, amount); rErr != nil {
			common.SysError("org funding: unwind member spend failed: " + rErr.Error())
		}
		if rErr := o.budgetPeriod.ReduceWorkspaceSpend(o.workspaceId, amount); rErr != nil {
			common.SysError("org funding: unwind workspace spend failed: " + rErr.Error())
		}
		return err
	}
	// 4. Reseller cost balance reserve (route-2 two-pool). The reseller pays the
	// platform at the per-model wholesale ratio. On failure, unwind the customer
	// wallet reserve and both budget counters so nothing is left charged.
	if !chain && o.debitsReseller() {
		wAmount := wholesale - o.resellerConsumed
		if wAmount > 0 {
			reservedR, rErr := model.TryReserveOrgQuota(o.resellerOrgId, wAmount)
			if rErr == nil && !reservedR {
				rErr = errResellerBalanceInsufficient
			}
			if rErr != nil {
				if e := model.IncreaseOrgQuota(o.orgId, amount); e != nil {
					common.SysError("org funding: unwind customer wallet reserve failed: " + e.Error())
				}
				if e := o.budgetPeriod.ReduceOrgAccountSpend(o.orgId, o.userId, amount); e != nil {
					common.SysError("org funding: unwind member spend failed: " + e.Error())
				}
				if e := o.budgetPeriod.ReduceWorkspaceSpend(o.workspaceId, amount); e != nil {
					common.SysError("org funding: unwind workspace spend failed: " + e.Error())
				}
				return rErr
			}
			o.resellerConsumed += wAmount
		}
	}
	// Accumulate (not assign): PreConsume runs once at base reserve (consumed
	// starts at 0, so this is identical there) and is reused by reserveFunding for
	// pre-send delta reservations (image quantity / task retry), where the charge
	// must add to what is already reserved so Refund/Settle unwind the full total.
	o.consumed += amount
	o.stdConsumed = stdTotal
	return nil
}

func (o *OrgWalletFunding) Settle(stdDelta int) error {
	if stdDelta < -o.stdConsumed || stdDelta > common.MaxQuota-o.stdConsumed {
		return errors.New("organization settlement outside standard quota range")
	}
	stdTotal := o.stdConsumed + stdDelta
	totals := o.amountsAt(stdTotal)
	chain := o.usesDistributorAccounts()
	if chain {
		if err := o.moveChain(stdTotal, totals, false); err != nil {
			return err
		}
		if stdTotal > 0 {
			checkOrgLowBalanceAsync(max(o.parentID, o.directID, o.platformID))
		}
	}
	o.stdConsumed = stdTotal
	delta := totals.retail - o.consumed
	// Customer wallet + budgets (retail side).
	if delta != 0 {
		// Track the charged amount so a later Refund (only reachable before Settle,
		// e.g. a failed mid-stream reserve) returns exactly what was charged. This
		// is why billing_session.go must NOT also adjust o.consumed for org funding.
		o.consumed += delta
		if delta > 0 {
			// Overshoot: the upstream tokens are consumed; record unconditionally.
			if !chain {
				if err := model.DecreaseOrgQuota(o.orgId, delta); err != nil {
					return err
				}
			}
			if _, err := o.budgetPeriod.AddOrgAccountSpend(o.orgId, o.userId, delta, false); err != nil {
				common.SysError("org funding: settle member spend failed: " + err.Error())
			}
			if _, err := o.budgetPeriod.AddWorkspaceSpend(o.workspaceId, delta, false); err != nil {
				common.SysError("org funding: settle workspace spend failed: " + err.Error())
			}
		} else {
			refund := -delta
			if !chain {
				if err := model.IncreaseOrgQuota(o.orgId, refund); err != nil {
					return err
				}
			}
			if err := o.budgetPeriod.ReduceOrgAccountSpend(o.orgId, o.userId, refund); err != nil {
				common.SysError("org funding: settle member spend reduce failed: " + err.Error())
			}
			if err := o.budgetPeriod.ReduceWorkspaceSpend(o.workspaceId, refund); err != nil {
				common.SysError("org funding: settle workspace spend reduce failed: " + err.Error())
			}
		}
	}
	// The chain transaction already settled its wholesale side.
	// Reseller cost balance (wholesale side) — route-2. Mirrors the customer
	// adjustment on the reseller wallet; resellerConsumed tracks it for Refund.
	if !chain && o.debitsReseller() {
		wDelta := totals.wholesale - o.resellerConsumed
		if wDelta != 0 {
			o.resellerConsumed += wDelta
			if wDelta > 0 {
				if err := model.DecreaseOrgQuota(o.resellerOrgId, wDelta); err != nil {
					return err
				}
			} else if err := model.IncreaseOrgQuota(o.resellerOrgId, -wDelta); err != nil {
				return err
			}
		}
	}
	if o.consumed > 0 {
		checkOrgLowBalanceAsync(o.orgId)
	}
	if o.debitsReseller() && o.resellerConsumed > 0 {
		checkOrgLowBalanceAsync(o.resellerOrgId)
	}
	return nil
}

func (o *OrgWalletFunding) Refund() error {
	if o.usesDistributorAccounts() {
		return o.Settle(-o.stdConsumed)
	}
	// Customer wallet + budgets.
	if o.consumed > 0 {
		// Like WalletFunding.Refund: quota += N is non-idempotent, never retry.
		if err := model.IncreaseOrgQuota(o.orgId, o.consumed); err != nil {
			return err
		}
		if err := o.budgetPeriod.ReduceOrgAccountSpend(o.orgId, o.userId, o.consumed); err != nil {
			common.SysError("org funding: refund member spend failed: " + err.Error())
		}
		if err := o.budgetPeriod.ReduceWorkspaceSpend(o.workspaceId, o.consumed); err != nil {
			common.SysError("org funding: refund workspace spend failed: " + err.Error())
		}
		o.consumed = 0
	}
	o.stdConsumed = 0
	// Reseller cost balance (route-2): return the reserved wholesale amount.
	if o.debitsReseller() && o.resellerConsumed > 0 {
		if err := model.IncreaseOrgQuota(o.resellerOrgId, o.resellerConsumed); err != nil {
			return err
		}
		o.resellerConsumed = 0
	}
	return nil
}

func orgAccessDenied(c *gin.Context, message string) *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New(i18n.T(c, message)), types.ErrorCodeAccessDenied, http.StatusForbidden, types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
}

// tryOrgBillingSession implements OpenRouter-style key-level billing: a
// request bills an organization ONLY when its API token is bound to that
// org's workspace. A personal/unbound token returns (nil, nil) and the caller
// proceeds with the user's own wallet/subscription — so a user keeps a
// personal balance for personal keys and never has it silently bypassed by
// org membership. When the token IS workspace-bound, the org wallet pays and
// there is no fallback to personal funds (that would leak the org's cost onto
// the member); a suspended org/workspace, a suspended owning reseller (its
// customers stop with it) or an empty org wallet aborts.
func tryOrgBillingSession(c *gin.Context, relayInfo *relaycommon.RelayInfo, preConsumedQuota int) (*BillingSession, *types.NewAPIError) {
	info, err := model.GetWorkspaceBillingInfo(relayInfo.TokenId)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	if info == nil {
		return nil, nil // token not bound to a workspace — personal billing
	}
	if info.OrgStatus != model.OrgStatusActive {
		return nil, orgAccessDenied(c, i18n.MsgOrgSuspended)
	}
	if !model.ModelAllowedBy(info.DistributorModels, relayInfo.OriginModelName, ratio_setting.FormatMatchingModelName(relayInfo.OriginModelName)) {
		return nil, orgAccessDenied(c, i18n.MsgOrgModelDenied)
	}
	if info.WorkspaceStatus == model.OrgStatusSuspended {
		return nil, orgAccessDenied(c, i18n.MsgWorkspaceSuspended)
	}
	// A reseller's customers stop with the reseller: while the owning reseller is
	// suspended, none of its customer orgs may consume, regardless of their own
	// status or wallet. Resumes automatically once the reseller is active again.
	// A customer that pays the platform itself is spending its own money and
	// keeps running.
	if info.ResellerOrgId > 0 && !info.DirectPay && info.ResellerOrgStatus != model.OrgStatusActive {
		return nil, orgAccessDenied(c, i18n.MsgDistributorSuspended)
	}

	// Reseller retail discount: scale THIS customer's org-wallet charge by the
	// per-model-series ratio the reseller set (1.0 = none). Reporting only for a
	// non-reseller enterprise org (empty RetailDiscounts). Model matched on the
	// requested name, same as the usage-report overlay (RetailDiscountFor).
	discountRatio := 1.0
	if info.RetailDiscounts != "" {
		discountRatio = model.RetailDiscountFor(
			relayInfo.OriginModelName,
			model.ParseRetailDiscounts(info.RetailDiscounts),
		)
	}
	// A reseller's OWN key pays the reseller's cost basis: standard × its
	// per-model wholesale ratio, from the reseller wallet alone. Reuses the
	// discount lever so the wallet charge and the logged charged price agree.
	// Before routing, hold the lowest possible rate. CheckDistributorRisk
	// replaces the hold with the actual channel rate before every submission.
	rates := model.ParseWholesaleRatios(info.WholesaleRatios)
	minimum, bySource := model.MinimumSourceRate(relayInfo.OriginModelName, rates)
	var parentRates map[string]float64
	if info.OrgType == model.OrgTypeReseller && info.WholesaleRatios != "" {
		discountRatio = minimum
	}
	// Surface the applied discount so the consume log can show the discounted
	// price (see attachOrgRetailDiscount).
	relayInfo.OrgDiscountRatio = discountRatio
	// Route-2: resolve the reseller's per-model wholesale ratio for this call, so
	// the funding source also debits the reseller wallet at wholesale. The
	// wholesale map is parsed with the same {token->ratio} validator as retail.
	wholesaleRatio := 1.0
	if info.ResellerOrgId > 0 && info.WholesaleRatios != "" {
		wholesaleRatio = minimum
	}
	if info.ResellerOrgId > 0 && discountRatio < wholesaleRatio {
		return nil, types.NewErrorWithStatusCode(errors.New(i18n.T(c, i18n.MsgDistributorPrice)), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
	}
	directID, platformID := 0, 0
	if !info.DirectPay {
		payer := info.ResellerOrgId
		if info.OrgType == model.OrgTypeReseller {
			payer = info.OrgId
		}
		if info.DirectWallet {
			directID = payer
		} else if info.PlatformWallet {
			platformID = payer
		}
	}
	relayInfo.ParentResellerId, relayInfo.ParentRatio = 0, 0
	if info.ParentResellerId > 0 {
		parent, e := model.GetOrganizationById(info.ParentResellerId)
		if e != nil {
			return nil, types.NewError(e, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
		}
		invalidParent := parent == nil || parent.Type != model.OrgTypeReseller || parent.ParentResellerId != 0 || (!info.DirectPay && !info.DirectWallet && parent.Status != model.OrgStatusActive)
		childSuspended := !info.DirectPay && info.ResellerOrgId > 0 && info.ResellerOrgStatus != model.OrgStatusActive
		if invalidParent || childSuspended {
			return nil, orgAccessDenied(c, i18n.MsgDistributorUnavailable)
		}
		if !model.ModelAllowedBy(parent.AllowedModelSet(), relayInfo.OriginModelName, ratio_setting.FormatMatchingModelName(relayInfo.OriginModelName)) {
			return nil, orgAccessDenied(c, i18n.MsgOrgModelDenied)
		}
		parentRates = model.ParseWholesaleRatios(parent.WholesaleRatios)
		parentRatio, parentBySource := model.MinimumSourceRate(relayInfo.OriginModelName, parentRates)
		bySource = bySource || parentBySource
		buy := wholesaleRatio
		if info.OrgType == model.OrgTypeReseller {
			buy = discountRatio
		}
		if !bySource && (buy < parentRatio || discountRatio < buy) {
			return nil, types.NewErrorWithStatusCode(errors.New(i18n.T(c, i18n.MsgDistributorPrice)), types.ErrorCodeInsufficientUserQuota, http.StatusForbidden, types.ErrOptionWithSkipRetry())
		}
		if !info.DirectWallet || info.DirectPay {
			if !info.DirectPay {
				if parent.DirectWallet {
					directID = parent.Id
				} else if parent.PlatformWallet {
					platformID = parent.Id
				}
			}
			relayInfo.ParentResellerId = parent.Id
			relayInfo.ParentRatio = parentRatio
		}
	}
	// Carry the org-billing context so the settle path can record the immutable
	// usage rollup (org_usage_daily) with actual standard/charged/cost amounts.
	relayInfo.OrgId = info.OrgId
	relayInfo.OrgWorkspaceId = info.WorkspaceId
	relayInfo.ResellerOrgId = info.ResellerOrgId
	relayInfo.OrgWholesaleRatio = wholesaleRatio
	relayInfo.OrgDirectPay = info.DirectPay
	if info.OrgType == model.OrgTypeReseller {
		// The reseller's OWN call is reseller traffic in the reports: tag the
		// rollup row with the reseller itself and record its cost = the wholesale
		// amount it paid. Funding above keeps resellerOrgId 0 (single debit).
		relayInfo.ResellerOrgId = info.OrgId
		relayInfo.OrgWholesaleRatio = discountRatio
	}
	funding := &OrgWalletFunding{
		platformID: platformID, directID: directID, parentID: relayInfo.ParentResellerId, parentRatio: relayInfo.ParentRatio,
		orgId:          info.OrgId,
		userId:         relayInfo.UserId,
		workspaceId:    info.WorkspaceId,
		discountRatio:  discountRatio,
		resellerOrgId:  info.ResellerOrgId,
		wholesaleRatio: wholesaleRatio,
		directPay:      info.DirectPay,
	}
	if bySource {
		funding.sourceRates = &sourceRates{own: info.OrgType == model.OrgTypeReseller, buy: rates, parent: parentRates}
		c.Set(sourceFundingKey, funding)
	} else {
		c.Set(sourceFundingKey, (*OrgWalletFunding)(nil))
	}
	session := &BillingSession{relayInfo: relayInfo, funding: funding, lang: i18n.StatedLang(c)}
	if apiErr := session.preConsume(c, preConsumedQuota); apiErr != nil {
		funding.notifyBlocked(apiErr.Err)
		return nil, orgFundingError(session.lang, apiErr)
	}
	logger.LogInfo(c.Request.Context(), fmt.Sprintf("org billing: token %d (user %d) charged to org %d workspace %d", relayInfo.TokenId, relayInfo.UserId, info.OrgId, info.WorkspaceId))
	return session, nil
}

// orgFundingError maps funding failures to user-readable 403s.
func orgFundingError(lang string, apiErr *types.NewAPIError) *types.NewAPIError {
	var msg string
	switch {
	case errors.Is(apiErr.Err, errOrgBudgetExceeded):
		msg = i18n.MsgOrgBudgetExceeded
	case errors.Is(apiErr.Err, errWorkspaceBudgetExceeded):
		msg = i18n.MsgWorkspaceBudgetExceeded
	case errors.Is(apiErr.Err, errOrgWalletInsufficient):
		msg = i18n.MsgOrgWalletInsufficient
	case errors.Is(apiErr.Err, errResellerBalanceInsufficient):
		msg = i18n.MsgDistributorBalanceInsufficient
	default:
		return apiErr
	}
	return types.NewErrorWithStatusCode(
		errors.New(i18n.Translate(lang, msg)),
		types.ErrorCodeInsufficientUserQuota, http.StatusForbidden,
		types.ErrOptionWithSkipRetry(), types.ErrOptionWithNoRecordErrorLog())
}

// orgReserveError maps a pre-send org-wallet reserve failure (image quantity or
// task retry price, where the wallet balance must cover the charge before the
// upstream call) to a user-facing 403, mirroring WalletFunding's
// insufficient-quota path. A non-sentinel error (e.g. a database failure) stays a
// generic update error.
func orgReserveError(lang string, err error) *types.NewAPIError {
	switch {
	case errors.Is(err, errOrgWalletInsufficient),
		errors.Is(err, errOrgBudgetExceeded),
		errors.Is(err, errWorkspaceBudgetExceeded),
		errors.Is(err, errResellerBalanceInsufficient):
		return orgFundingError(lang, types.NewError(err, types.ErrorCodeInsufficientUserQuota, types.ErrOptionWithSkipRetry()))
	default:
		return types.NewError(err, types.ErrorCodeUpdateDataError, types.ErrOptionWithSkipRetry())
	}
}

func (funding *OrgWalletFunding) notifyBlocked(err error) {
	// Alert the org owner about the block (best-effort, rate-limited).
	switch {
	case errors.Is(err, errOrgWalletInsufficient):
		notifyOrgOwnerBudget(funding.orgId, "wallet")
	case errors.Is(err, errOrgBudgetExceeded):
		notifyOrgOwnerBudget(funding.orgId, "member")
	case errors.Is(err, errWorkspaceBudgetExceeded):
		notifyOrgOwnerBudget(funding.orgId, "workspace")
	case errors.Is(err, errResellerBalanceInsufficient):
		// The reseller (upstream) is out of balance; alert the reseller owner.
		target := funding.resellerOrgId
		if failed := funding.failedOrgID; failed > 0 {
			target = failed
		}
		if target > 0 {
			notifyOrgOwnerBudget(target, "wallet")
		}
	}

}

// ValidateFreeOrgRequest runs the same status, price and wallet gates without
// attaching a paid session or altering personal free-model billing.
func ValidateFreeOrgRequest(c *gin.Context, info *relaycommon.RelayInfo) *types.NewAPIError {
	_, apiErr := tryOrgBillingSession(c, info, 0)
	return apiErr
}
