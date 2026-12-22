package service

import (
	"errors"

	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

const sourceFundingKey = "distributor-source-funding"

type sourceRates struct {
	own         bool
	buy, parent map[string]float64
}

// ApplyDistributorChannelRate returns false with no error for a channel that
// cannot be priced, so the existing distributor retry policy can skip it.
func ApplyDistributorChannelRate(c *gin.Context, info *relaycommon.RelayInfo, channel int) (bool, *types.NewAPIError) {
	var funding *OrgWalletFunding
	if session, ok := info.Billing.(*BillingSession); ok {
		session.mu.Lock()
		defer session.mu.Unlock()
		funding, _ = session.funding.(*OrgWalletFunding)
		if session.refunded || session.settled || session.fundingSettled {
			return false, orgReserveError(model.ErrDistributor)
		}
	} else if info.PriceData.FreeModel {
		raw, _ := c.Get(sourceFundingKey)
		funding, _ = raw.(*OrgWalletFunding)
	}
	if funding == nil || funding.sourceRates == nil {
		return true, nil
	}
	sources, err := model.ChannelModelSources(channel, info.OriginModelName)
	if err != nil {
		return false, types.NewError(err, types.ErrorCodeQueryDataError, types.ErrOptionWithSkipRetry())
	}
	if len(sources) == 0 {
		return false, nil
	}
	rates := funding.sourceRates
	buy := model.SourceWholesaleRatio(info.OriginModelName, sources[0], rates.buy)
	parent := 0.0
	if rates.parent != nil {
		parent = model.SourceWholesaleRatio(info.OriginModelName, sources[0], rates.parent)
	}
	// A channel with multiple supplier natures cannot identify the actual
	// upstream nature. Keep it usable only if every possible nature results in
	// the same two settlement rates; never guess a cheaper one.
	for _, source := range sources[1:] {
		if model.SourceWholesaleRatio(info.OriginModelName, source, rates.buy) != buy {
			return false, nil
		}
		if rates.parent != nil && model.SourceWholesaleRatio(info.OriginModelName, source, rates.parent) != parent {
			return false, nil
		}
	}
	if buy < parent || !rates.own && funding.discountRatio < buy {
		return false, nil
	}
	if funding.parentID == 0 {
		parent = 0
	}
	if err := funding.reprice(buy, parent); err != nil {
		funding.notifyBlocked(err)
		return false, orgReserveError(err)
	}
	info.OrgDiscountRatio = funding.discountRatio
	info.OrgWholesaleRatio = buy
	info.ParentRatio = parent
	return true, nil
}

func (o *OrgWalletFunding) reprice(buy, parent float64) error {
	next := *o
	if o.sourceRates.own {
		next.discountRatio = buy
	} else {
		next.wholesaleRatio = buy
	}
	next.parentRatio = parent
	if next.discountRatio == o.discountRatio && next.wholesaleRatio == o.wholesaleRatio && parent == o.parentRatio {
		return nil
	}
	totals := next.amountsAt(o.stdConsumed)
	if totals.retailClamp != nil || totals.wholesaleClamp != nil {
		return errResellerBalanceInsufficient
	}
	delta := totals.retail - o.consumed
	deltas := []model.WalletDelta{{OrgID: o.orgId, Amount: delta}}
	if o.debitsReseller() {
		deltas = append(deltas, model.WalletDelta{OrgID: o.resellerOrgId, Amount: totals.wholesale - o.resellerConsumed})
		next.resellerConsumed = totals.wholesale
	}
	if o.parentID > 0 && !o.directPay {
		before, _ := roundedOrgCharge(o.stdConsumed, o.parentRatio, false)
		after, clamp := roundedOrgCharge(o.stdConsumed, parent, false)
		if clamp != nil {
			return errResellerBalanceInsufficient
		}
		deltas = append(deltas, model.WalletDelta{OrgID: o.parentID, Amount: after - before})
	}
	if o.stdConsumed > 0 {
		failed, err := model.RepriceDistributorQuota(o.directID, model.RepriceBudget{OrgID: o.orgId, UserID: o.userId, WorkspaceID: o.workspaceId, Delta: delta}, deltas...)
		o.failedOrgID = failed
		switch {
		case errors.Is(err, model.ErrRepriceMember):
			return errOrgBudgetExceeded
		case errors.Is(err, model.ErrRepriceWorkspace):
			return errWorkspaceBudgetExceeded
		case err != nil:
			return err
		case failed == o.orgId:
			return errOrgWalletInsufficient
		case failed > 0:
			return errResellerBalanceInsufficient
		}
	}
	next.failedOrgID = 0
	next.consumed = totals.retail
	*o = next
	return nil
}
