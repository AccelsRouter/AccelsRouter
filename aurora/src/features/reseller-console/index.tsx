/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
/*
Distributor (reseller) console. Separate from the enterprise "My Organization"
console: it manages the reseller's downstream customers and shows the wallet
ledger. Only reachable by owners/admins of a reseller organization; anyone else
sees a short placeholder.
*/
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, Link } from '@tanstack/react-router'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { useAuthStore } from '@/stores/auth-store'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { formatPercent } from '@/lib/format'
import { ROLE } from '@/lib/roles'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { SectionPageLayout } from '@/components/layout'
import { OrgLowBalanceSetting } from '@/components/org-low-balance-setting'
import { OrgKeysPanel } from '@/features/org-keys'
import {
  AllocationDialog,
  type AllocationMode,
} from '@/features/organization-console/allocation-dialog'
import {
  getOrgContext,
  getResellerSelf,
  getResellerWallet,
  listResellerAudit,
  listResellerLedger,
  resellerKeysApi,
} from '@/features/organization-console/api'
import { ApplyPanel } from '@/features/organization-console/apply-panel'
import { AuditPanel } from '@/features/organization-console/audit-panel'
import { CallableModelsTab } from '@/features/organization-console/callable-models-tab'
import { CustomersTab } from '@/features/organization-console/customers-tab'
import { LedgerTab } from '@/features/organization-console/ledger-tab'
import { ResellerBindingsSection } from '@/features/reseller-binding/reseller-bindings-tab'
import { CustomerPayments } from './customer-payments'
import { PendingRate, WalletSource } from './distributor-actions'
import { EarningsRange } from './earnings-range'
import { EarningsTab, SettlementTab } from './earnings-tab'
import { distributorNavigation } from './navigation'
import { DistributorNetwork } from './network'
import { PurchasePricing } from './purchase-pricing'
import { ResellerRecordsTab } from './records-tab'
import { ResellerTopUpDialog } from './reseller-topup-dialog'
import { DistributorTeam } from './team'
import { ResellerUsageTab } from './usage-tab'

export function ResellerConsole(props: { initialTab?: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const user = useAuthStore((s) => s.auth.user)
  const requested = props.initialTab || 'customers'
  const [auditPage, setAuditPage] = useState(1)
  const [topUpOpen, setTopUpOpen] = useState(false)
  const [inviteExistingOpen, setInviteExistingOpen] = useState(false)
  const [allocationMode, setAllocationMode] = useState<AllocationMode | null>(
    null
  )

  const { data: self, isLoading } = useQuery({
    queryKey: ['reseller-self', user?.id],
    enabled: !!user?.id,
    queryFn: getResellerSelf,
    staleTime: 60_000,
  })

  const isReseller = self?.type === 'reseller'
  const paused =
    self?.status === 'suspended' ||
    (self?.parent_paused && !self?.direct_wallet)
  const earnings =
    !!self?.can_view_earnings ||
    !!self?.direct_pay_enabled ||
    !self?.parent_reseller_id

  const pages = distributorNavigation(t, self, false)
    .flatMap((group) => group.items)
    .flatMap((item) =>
      'orgSearch' in item && item.orgSearch?.tab
        ? [{ key: item.orgSearch.tab, title: item.title }]
        : []
    )
  const current = pages.find((item) => item.key === requested) ?? pages[0]
  const tab = current?.key
  const wallet = tab === 'wallet'
  const walletLabel =
    self?.wallet_source === 'legacy'
      ? t('Original balance pending review')
      : self?.direct_wallet
        ? t('Direct top-up balance')
        : self?.parent_reseller_id
          ? t('Credit from primary distributor')
          : self?.wallet_source === 'grant'
            ? t('Platform credit allowance')
            : t('No funding mode selected')
  const canTopUp = self?.wallet_source !== 'legacy' && !self?.grant_quota
  const customers = tab === 'customers'
  const context = useQuery({
    queryKey: ['org-context', user?.id],
    queryFn: getOrgContext,
    enabled: wallet,
  })
  const personalTopUp =
    context.data &&
    !context.data.is_reseller_customer &&
    context.data.org_funding_mode !== 'direct'
  const balances = useQuery({
    queryKey: ['reseller-wallet', user?.id, self?.id],
    queryFn: getResellerWallet,
    enabled: wallet && !!self && !paused,
  })
  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {current?.title ?? t('Distributor workspace')}
      </SectionPageLayout.Title>
      {self && isReseller && (
        <SectionPageLayout.Actions>
          {(user?.role ?? 0) >= ROLE.ADMIN && (
            <select
              className='bg-background h-9 max-w-48 rounded-lg border px-2 text-sm'
              aria-label={t('Distributor workspace')}
              value={tab}
              onChange={(e) =>
                void navigate({
                  to: '/organization',
                  search: { view: 'reseller', tab: e.target.value },
                })
              }
            >
              {pages.map((p) => (
                <option key={p.key} value={p.key}>
                  {p.title}
                </option>
              ))}
            </select>
          )}
          {customers && (
            <Button
              variant='outline'
              size='sm'
              onClick={() => setAllocationMode('allocate')}
            >
              {t('Adjust customer balance')}
            </Button>
          )}
          {wallet && canTopUp && self.status === 'active' && (
            <Button size='sm' onClick={() => setTopUpOpen(true)}>
              {t('Transfer to direct balance')}
            </Button>
          )}
        </SectionPageLayout.Actions>
      )}
      <SectionPageLayout.Content>
        {isLoading ? (
          <div className='flex h-40 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : !user || !self || !isReseller ? (
          // Not a reseller yet: offer the reseller application flow (reviewed by
          // an administrator) instead of a dead-end placeholder.
          <ApplyPanel fixedType='reseller' />
        ) : (
          <div key={`${user?.id}:${self.id}`} className='flex flex-col gap-5'>
            <div className='flex flex-wrap items-center gap-2 text-sm'>
              <span className='font-medium'>{self.name}</span>
              <Badge variant={paused ? 'destructive' : 'outline'}>
                {paused ? t('Suspended') : t('Active')}
              </Badge>
              {tab === 'pricing' && (
                <Badge variant='outline'>
                  {t('Purchase rate')} ·{' '}
                  {formatPercent((self.wholesale_ratios?.['*'] ?? 1) * 100)}
                </Badge>
              )}
              {!wallet && (
                <Button
                  variant='ghost'
                  size='sm'
                  className='ml-auto tabular-nums'
                  render={
                    <Link
                      to='/organization'
                      search={{ view: 'reseller', tab: 'wallet' }}
                    />
                  }
                >
                  {walletLabel} · {formatQuotaWithCurrency(self.wallet_quota)}
                </Button>
              )}
            </div>
            {wallet && (
              <section className='from-primary/5 to-card flex flex-wrap items-center justify-between gap-4 rounded-xl border bg-gradient-to-br p-5'>
                <div className='space-y-2'>
                  <h2 className='text-muted-foreground text-sm'>
                    {walletLabel}
                  </h2>
                  <div className='text-3xl font-semibold tabular-nums'>
                    {formatQuotaWithCurrency(self.wallet_quota)}
                  </div>
                  <p className='text-muted-foreground max-w-lg text-sm'>
                    {self.wallet_source === 'legacy'
                      ? t(
                          'Ask the platform to classify this original balance before adding funds.'
                        )
                      : t(
                          'Use one funding mode at a time. Clear the current balance and any debt before switching.'
                        )}
                  </p>
                  <div className='flex flex-wrap items-center gap-3 border-t pt-3'>
                    <span className='text-sm'>
                      {t('Personal balance')} ·{' '}
                      {balances.data
                        ? formatQuotaWithCurrency(balances.data.personal_quota)
                        : '—'}
                    </span>
                    <Button
                      render={<Link to='/wallet' />}
                      variant='outline'
                      size='sm'
                    >
                      {personalTopUp
                        ? t('Top up personal balance')
                        : t('Wallet')}
                    </Button>
                  </div>
                </div>
                <div className='flex flex-col items-start gap-2 sm:items-end'>
                  {!!self.parent_reseller_id && <WalletSource org={self} />}
                  {!paused && (
                    <OrgLowBalanceSetting
                      scope='reseller'
                      threshold={self.low_balance_threshold ?? 0}
                      effectiveThreshold={
                        self.effective_low_balance_threshold ?? 0
                      }
                    />
                  )}
                </div>
              </section>
            )}
            <PendingRate org={self} />
            {paused && (
              <p role='status' className='rounded-xl border p-3 text-sm'>
                {t('Suspended')} ·{' '}
                {t('Direct-pay customers keep access to their own balance.')}
              </p>
            )}
            {requested !== tab && props.initialTab && (
              <p role='status'>
                {t('This page is unavailable for your current role.')}
              </p>
            )}

            {tab === 'pricing' && <PurchasePricing self={self} />}
            {tab === 'team' && (
              <DistributorTeam id={self.id} owner={self.is_owner} />
            )}
            {tab === 'earnings' && (
              <>
                <EarningsRange id={self.id} userId={user.id} />
                {earnings && <EarningsTab userId={user.id} orgId={self.id} />}
              </>
            )}
            {tab === 'settlements' && earnings && (
              <SettlementTab userId={user.id} orgId={self.id} />
            )}
            {tab === 'customers' && (
              <div className='flex flex-col gap-6'>
                <CustomersTab
                  walletQuota={self.wallet_quota}
                  directPayEnabled={self.direct_pay_enabled ?? false}
                  onInviteExisting={() => setInviteExistingOpen(true)}
                />
                <ResellerBindingsSection
                  inviteOpen={inviteExistingOpen}
                  onInviteOpenChange={setInviteExistingOpen}
                  directPayEnabled={self.direct_pay_enabled ?? false}
                />
              </div>
            )}
            {tab === 'network' && (
              <DistributorNetwork id={self.id} userId={user?.id} />
            )}
            {tab === 'keys' && (
              <OrgKeysPanel
                api={resellerKeysApi}
                queryKey='reseller-keys'
                showCreatedBy
                description={t(
                  'Keys here draw on the distributor wallet at your wholesale price and route through your assigned upstreams, exactly like your customers’ calls. Distributors have no personal keys.'
                )}
              />
            )}
            {tab === 'models' && (
              <CallableModelsTab
                api={resellerKeysApi}
                queryKey='reseller-keys'
                description={t(
                  'Models the platform lets you offer: the catalog your own keys can call and the widest set you can assign to a customer.'
                )}
              />
            )}
            {tab === 'usage' && <ResellerUsageTab />}
            {tab === 'records' && <ResellerRecordsTab />}
            {tab === 'ledger' && (
              <div className='flex flex-col gap-6'>
                <LedgerTab
                  fetchLedger={listResellerLedger}
                  queryKey='reseller-ledger'
                  selfOrgId={self.id}
                />
                {self.direct_pay_enabled && !paused && (
                  <CustomerPayments userId={user.id} orgId={self.id} />
                )}
              </div>
            )}
            {tab === 'audit' && (
              <AuditPanel
                queryKey={['reseller-audit']}
                queryFn={listResellerAudit}
                page={auditPage}
                onPageChange={setAuditPage}
                enabled={tab === 'audit'}
              />
            )}
          </div>
        )}

        <AllocationDialog
          mode={allocationMode}
          onClose={() => setAllocationMode(null)}
        />
        <ResellerTopUpDialog
          userId={user?.id}
          open={topUpOpen && canTopUp}
          onClose={() => setTopUpOpen(false)}
        />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
