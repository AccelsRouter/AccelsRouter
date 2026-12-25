package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type DistributorAction string

const (
	DistributorActionReclaim       DistributorAction = "reclaim"
	DistributorActionWalletDirect  DistributorAction = "wallet_direct"
	DistributorActionWalletGrant   DistributorAction = "wallet_grant"
	DistributorActionAccept        DistributorAction = "accept"
	DistributorActionDecline       DistributorAction = "decline"
	DistributorActionAcceptModels  DistributorAction = "accept_models"
	DistributorActionDeclineModels DistributorAction = "decline_models"
	DistributorActionModels        DistributorAction = "models"
	DistributorActionPrice         DistributorAction = "price"
	DistributorActionPause         DistributorAction = "pause"
	DistributorActionResume        DistributorAction = "resume"
)

func (action DistributorAction) ByChild() bool {
	switch action {
	case DistributorActionWalletDirect, DistributorActionWalletGrant, DistributorActionAccept, DistributorActionDecline, DistributorActionAcceptModels, DistributorActionDeclineModels:
		return true
	}
	return false
}

// ChangeDistributorTerms locks the primary before the child. A quote can
// only be accepted by an active administrator of the receiving distributor.
func ChangeDistributorTerms(parent, child, actor int, action DistributorAction, percent int, version int64, reason string, quotes ...DistributorQuote) error {
	reason = strings.TrimSpace(reason)
	if parent <= 0 || child <= 0 || actor <= 0 || len([]rune(reason)) > 200 {
		return ErrDistributor
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		var primary *Organization
		wallet := action == DistributorActionWalletDirect || action == DistributorActionWalletGrant
		decision := action.ByChild()
		if decision {
			var p Organization
			if err := lockForUpdate(tx).Where("id = ? AND type = ? AND parent_reseller_id = 0", parent, OrgTypeReseller).First(&p).Error; err != nil {
				return err
			}
			if action != DistributorActionWalletDirect && p.Status != OrgStatusActive {
				return ErrDistributor
			}
			primary = &p
			var admin ResellerAdmin
			if err := lockForUpdate(tx).Where("reseller_org_id = ? AND user_id = ?", child, actor).First(&admin).Error; err != nil {
				return err
			}
			if admin.Status == OrgStatusSuspended {
				return ErrDistributor
			}
		} else {
			p, err := lockPrimaryDistributor(tx, parent, actor)
			if err != nil {
				return err
			}
			primary = p
			if !p.ManageChildren {
				return ErrDistributor
			}
		}
		var org Organization
		if err := lockForUpdate(tx).Where("id = ? AND parent_reseller_id = ? AND type = ? AND config_version = ?", child, parent, OrgTypeReseller, version).First(&org).Error; err != nil {
			return err
		}
		updates := map[string]any{"config_version": gorm.Expr("config_version + 1"), "updated_time": common.GetTimestamp()}
		detail := reason
		switch action {
		case DistributorActionWalletDirect, DistributorActionWalletGrant:
			direct := action == DistributorActionWalletDirect
			if org.Status != OrgStatusActive || org.DirectWallet == direct || org.SpendingBalance() != 0 || (!direct && org.ParentPaused) {
				return ErrDistributor
			}
			updates["direct_wallet"] = direct
		case DistributorActionPause, DistributorActionResume:
			if reason == "" || org.ParentPaused == (action == DistributorActionPause) {
				return ErrDistributor
			}
			updates["parent_paused"] = action == DistributorActionPause
		case DistributorActionModels, DistributorActionAcceptModels, DistributorActionDeclineModels:
			if org.Status != OrgStatusActive || org.ParentPaused || org.PendingPercent != 0 {
				return ErrDistributor
			}
			patch := org.PendingModelRates()
			if action == DistributorActionModels {
				if len(patch) > 0 || len(quotes) != 1 {
					return ErrDistributor
				}
				patch = quotes[0].Percent
			}
			if len(patch) == 0 {
				return ErrDistributor
			}
			updates["pending_models"] = ""
			if action != DistributorActionDeclineModels {
				if len(quotes) != 1 {
					return ErrDistributor
				}
				live, pending, err := org.modelQuote(primary, quotes[0], patch, decision)
				if err != nil {
					return err
				}
				updates["wholesale_ratios"] = live
				updates["pending_models"] = pending
				if org.ModelScope == OrgModelScopeQuoted {
					allowed := org.AllowedModelSet()
					current := ParseWholesaleRatios(live)
					for key := range patch {
						name, _, _ := SplitSourceRate(key)
						delete(allowed, "="+name)
						if current["="+name] > 0 {
							allowed["="+name] = true
						}
					}
					models := make([]string, 0, len(allowed))
					for exact := range allowed {
						models = append(models, strings.TrimPrefix(exact, "="))
					}
					slices.Sort(models)
					encoded, err := common.Marshal(models)
					if err != nil {
						return err
					}
					updates["allowed_models"] = string(encoded)
				}
			}
			encoded, err := common.Marshal(patch)
			if err != nil {
				return err
			}
			detail = string(encoded)
			if len(detail) > 512 {
				detail = fmt.Sprintf("models=%d", len(patch))
			}
		case DistributorActionPrice, DistributorActionAccept, DistributorActionDecline:
			if org.ModelScope == OrgModelScopeQuoted || org.PendingModels != "" {
				return ErrDistributor
			}
			if org.Status != OrgStatusActive || org.ParentPaused || percent < 1 || percent > 200 {
				return ErrDistributor
			}
			if decision && org.PendingPercent != percent {
				return ErrDistributor
			}
			rates := ParseWholesaleRatios(org.WholesaleRatios)
			old := rates["*"]
			if old <= 0 {
				old = 1
			}
			detail = fmt.Sprintf("previous=%g proposed=%d%%", old, percent)
			updates["pending_percent"] = 0
			next := float64(percent) / 100
			if action == DistributorActionPrice && next > old {
				updates["pending_percent"] = percent
			} else if action != DistributorActionDecline {
				rates["*"] = next
				stored, err := MarshalWholesaleRatios(rates)
				if err != nil {
					return err
				}
				updates["wholesale_ratios"] = stored
			}
		default:
			return ErrDistributor
		}
		result := tx.Model(&Organization{}).Where("id = ? AND config_version = ?", child, version).Updates(updates)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrDistributor
		}
		if wallet {
			return tx.Create(&OrgAuditLog{OrgId: child, ActorUserId: actor, Action: "distributor." + string(action), Target: fmt.Sprintf("org:%d", child), CreatedTime: common.GetTimestamp()}).Error
		}
		return tx.Create(&[]OrgAuditLog{
			{OrgId: parent, ActorUserId: actor, Action: "distributor." + string(action), Target: fmt.Sprintf("org:%d", child), Detail: detail, CreatedTime: common.GetTimestamp()},
			{OrgId: child, ActorUserId: actor, Action: "distributor." + string(action), Target: fmt.Sprintf("org:%d", parent), Detail: detail, CreatedTime: common.GetTimestamp()},
		}).Error
	})
	if err == nil {
		InvalidateOrgPayerCacheForOrg(child)
	}
	return err
}

func UpdateDistributorConfig(id, actor int, version *int64, fields map[string]any, route *ResellerRouting) error {
	err := DB.Transaction(func(tx *gorm.DB) error {
		fields["updated_time"] = common.GetTimestamp()
		fields["config_version"] = gorm.Expr("config_version + 1")
		q := tx.Model(&Organization{}).Where("id = ?", id)
		if route != nil {
			q = q.Where("type = ?", OrgTypeReseller)
		}
		if version != nil {
			q = q.Where("config_version = ?", *version)
		}
		result := q.Updates(fields)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return common.NewMessage("Settings changed. Reload before saving.")
		}
		// A manual permission decision also resolves open requests. Revoking the
		// permission later must never make an old request actionable again.
		if enabled, _ := fields["manage_children"].(bool); enabled {
			if err := tx.Model(&OrgApplication{}).Where("org_id = ? AND type = ? AND status = ?", id, OrgApplicationManageChildren, OrgApplicationPending).
				Updates(map[string]any{"status": OrgApplicationApproved, "reviewer_id": actor, "processed_at": common.GetTimestamp()}).Error; err != nil {
				return err
			}
		}
		if route != nil {
			route.ResellerOrgId = id
			return saveResellerRoutingTx(tx, route)
		}
		return nil
	})
	if err == nil && route != nil {
		InvalidateResellerRoutingCache(id)
		if common.MemoryCacheEnabled {
			InitChannelCache()
		}
	}
	return err
}

// Catalog is resolved by the controller, never supplied by the client.
type DistributorQuote struct {
	Sources map[string][]string
	Catalog []string
	Percent map[string]int
}

func (o *Organization) PendingModelRates() map[string]int {
	var rates map[string]int
	if o.PendingModels != "" {
		_ = common.UnmarshalJsonStr(o.PendingModels, &rates)
	}
	return rates
}

// Zero removes an override. Compare the effective fallback before deciding
// whether the removal needs consent. Only increases await approval.
func (o *Organization) modelQuote(parent *Organization, quote DistributorQuote, patch map[string]int, accepted bool) (string, string, error) {
	catalog := quote.Catalog
	available := make(map[string]bool, len(catalog))
	for _, name := range catalog {
		available[strings.ToLower(strings.TrimSpace(name))] = true
	}
	rates := ParseWholesaleRatios(o.WholesaleRatios)
	costs := ParseWholesaleRatios(parent.WholesaleRatios)
	pending := map[string]int{}
	before := maps.Clone(rates)
	for key, pct := range patch {
		name, source, valid := SplitSourceRate(key)
		if !valid || !available[name] || name == "" || name == "*" || strings.HasPrefix(name, "=") || pct < 0 || pct > 200 || source != "" && !slices.Contains(quote.Sources[name], source) {
			return "", "", ErrDistributor
		}
		if pct == 0 {
			delete(rates, "="+key)
		} else {
			rates["="+key] = float64(pct) / 100
		}
	}
	// Resolve resets against the complete draft, independent of map iteration.
	for key, pct := range patch {
		name, source, _ := SplitSourceRate(key)
		targets := []string{source}
		if source == "" {
			targets = append(targets, quote.Sources[name]...)
		}
		for _, kind := range targets {
			next := SourceWholesaleRatio(name, kind, rates)
			if next < SourceWholesaleRatio(name, kind, costs) {
				return "", "", ErrDistributor
			}
			if !accepted && next > SourceWholesaleRatio(name, kind, before) {
				if kind == source {
					pending[key] = pct
				}
			}
		}
	}
	// A reset inherits the draft base. Keep its old override until that base is approved.
	for key, pct := range patch {
		name, source, _ := SplitSourceRate(key)
		if _, waiting := pending[name]; waiting && source != "" && pct == 0 {
			pending[key] = 0
		}
	}
	for key := range pending {
		if old, ok := before["="+key]; ok {
			rates["="+key] = old
		} else {
			delete(rates, "="+key)
		}
	}
	stored, err := MarshalWholesaleRatios(rates)
	if err != nil || len(pending) == 0 {
		return stored, "", err
	}
	encoded, err := common.Marshal(pending)
	return stored, string(encoded), err
}
