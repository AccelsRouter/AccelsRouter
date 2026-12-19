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
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Loader2, Search } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { distributorTierLabel } from '@/lib/distributor'
import { formatPercent } from '@/lib/format'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Dialog } from '@/components/dialog'
import { SectionPageLayout } from '@/components/layout'
import { OrgLowBalanceSetting } from '@/components/org-low-balance-setting'
import { OrgKeysPanel } from '@/features/org-keys'
import {
  AllocationDialog,
  type AllocationMode,
} from '@/features/organization-console/allocation-dialog'
import {
  getResellerSelf,
  listResellerAudit,
  listResellerLedger,
  resellerKeysApi,
} from '@/features/organization-console/api'
import { ApplyPanel } from '@/features/organization-console/apply-panel'
import { AuditPanel } from '@/features/organization-console/audit-panel'
import { CallableModelsTab } from '@/features/organization-console/callable-models-tab'
import { CustomersTab } from '@/features/organization-console/customers-tab'
import { LedgerTab } from '@/features/organization-console/ledger-tab'
import { usePricingData } from '@/features/pricing/hooks'
import { ResellerBindingsSection } from '@/features/reseller-binding/reseller-bindings-tab'
import { CustomerPayments } from './customer-payments'
import { PendingRate, WalletSource } from './distributor-actions'
import { EarningsTab } from './earnings-tab'
import { DistributorNetwork } from './network'
import { ResellerRecordsTab } from './records-tab'
import { ResellerTopUpDialog } from './reseller-topup-dialog'
import { ResellerUsageTab } from './usage-tab'

export function ResellerConsole({ initialTab }: { initialTab?: string }) {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const requested = initialTab || 'customers'
  const [auditPage, setAuditPage] = useState(1)
  const [topUpOpen, setTopUpOpen] = useState(false)
  const [wholesaleOpen, setWholesaleOpen] = useState(false)
  const [wholesaleSearch, setWholesaleSearch] = useState('')
  const [wholesaleVendor, setWholesaleVendor] = useState('ALL')
  const [inviteExistingOpen, setInviteExistingOpen] = useState(false)
  const [allocationMode, setAllocationMode] = useState<AllocationMode | null>(
    null
  )

  const { data: self, isLoading } = useQuery({
    queryKey: ['reseller-self'],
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
  const destinations: string[][] = []
  if (!paused) {
    destinations.push(['customers', t('Customers')])
    if (!self?.parent_reseller_id)
      destinations.push(['network', t('Tier 2 distributors')])
    destinations.push(
      ['keys', t('API Keys')],
      ['models', t('Available models')],
      ['usage', t('Usage')],
      ['records', t('Call Records')]
    )
  }
  if (earnings) destinations.push(['earnings', t('Earnings')])
  destinations.push(['ledger', t('Ledger')], ['audit', t('Audit')])
  const tab = destinations.some(([key]) => key === requested)
    ? requested
    : destinations[0][0]
  const setTab = (next: string) =>
    void navigate({
      to: '/organization',
      search: { view: 'reseller', tab: next },
    })
  const pricing = usePricingData(isReseller)

  const wholesaleItems = useMemo(() => {
    const entries = Object.entries(self?.wholesale_ratios ?? {}).filter(
      ([model]) => model !== '*'
    )
    if (entries.length === 0) return []
    const vendorMap = new Map(
      pricing.models.map((m) => [m.model_name, m.vendor_name ?? ''])
    )
    return entries
      .map(([model, ratio]) => ({
        model: model.replace(/^=/, ''),
        ratio,
        vendor: vendorMap.get(model.replace(/^=/, '')) || t('Other'),
      }))
      .sort((a, b) => a.model.localeCompare(b.model))
  }, [self?.wholesale_ratios, pricing.models, t])

  const wholesaleByVendor = useMemo(() => {
    const counts = new Map<string, number>()
    for (const item of wholesaleItems) {
      counts.set(item.vendor, (counts.get(item.vendor) ?? 0) + 1)
    }
    return Array.from(counts.entries()).sort((a, b) => b[1] - a[1])
  }, [wholesaleItems])

  const filteredWholesale = useMemo(() => {
    const q = wholesaleSearch.trim().toLowerCase()
    return wholesaleItems.filter((item) => {
      if (wholesaleVendor !== 'ALL' && item.vendor !== wholesaleVendor)
        return false
      if (q && !item.model.toLowerCase().includes(q)) return false
      return true
    })
  }, [wholesaleItems, wholesaleSearch, wholesaleVendor])

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('Distributor')}</SectionPageLayout.Title>
      {self && isReseller && self.status === 'active' && (
        <SectionPageLayout.Actions>
          <Button size='sm' onClick={() => setTopUpOpen(true)}>
            {self.parent_reseller_id ? t('Direct top-up') : t('Buy credit')}
          </Button>
          <Button
            variant='outline'
            size='sm'
            disabled={paused}
            onClick={() => setAllocationMode('allocate')}
          >
            {t('Adjust customer balance')}
          </Button>
        </SectionPageLayout.Actions>
      )}
      <SectionPageLayout.Content>
        {isLoading ? (
          <div className='flex h-40 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : !self || !isReseller ? (
          // Not a reseller yet: offer the reseller application flow (reviewed by
          // an administrator) instead of a dead-end placeholder.
          <ApplyPanel fixedType='reseller' />
        ) : (
          <div className='flex flex-col gap-5'>
            <div className='from-primary/5 to-card flex flex-wrap items-center justify-between gap-4 rounded-2xl border bg-gradient-to-br p-5'>
              <div className='flex flex-col gap-1'>
                <div className='flex flex-wrap items-center gap-2'>
                  <span className='text-base font-semibold'>{self.name}</span>
                  <Badge variant='default'>
                    {distributorTierLabel(self.parent_reseller_id, t)}
                  </Badge>
                  {(self.wholesale_ratios?.['*'] ?? 0) > 0 && (
                    <Badge variant='outline'>
                      {t('Purchase rate')}{' '}
                      {formatPercent((self.wholesale_ratios?.['*'] ?? 1) * 100)}
                    </Badge>
                  )}
                  {!!self.parent_reseller_id && (
                    <span className='text-muted-foreground text-xs'>
                      {t('Tier 1 distributor')} #{self.parent_reseller_id}
                    </span>
                  )}
                  <Badge variant={!paused ? 'outline' : 'destructive'}>
                    {!paused ? t('Active') : t('Suspended')}
                  </Badge>
                  {wholesaleItems.length > 0 && (
                    <button
                      type='button'
                      onClick={() => setWholesaleOpen(true)}
                      className='inline-flex flex-wrap items-center gap-1.5 rounded-md bg-amber-500/15 px-2.5 py-1 text-left text-xs font-medium text-amber-700 ring-1 ring-amber-500/30 transition-colors hover:bg-amber-500/20 dark:text-amber-300'
                    >
                      <span className='font-semibold'>
                        {t('Per-model wholesale')} ({wholesaleItems.length})
                      </span>
                      {wholesaleByVendor.slice(0, 6).map(([vendor, count]) => (
                        <span
                          key={vendor}
                          className='bg-background/70 rounded px-1.5 py-0.5 text-[11px] tabular-nums'
                        >
                          {vendor} ({count})
                        </span>
                      ))}
                      {wholesaleByVendor.length > 6 && (
                        <span className='text-[11px] opacity-75'>
                          +{wholesaleByVendor.length - 6}
                        </span>
                      )}
                    </button>
                  )}
                </div>
              </div>
              <div className='flex flex-col items-start sm:items-end'>
                <span className='text-muted-foreground text-xs'>
                  {self.parent_reseller_id
                    ? self.direct_wallet
                      ? t('Platform balance')
                      : t('Credit from primary distributor')
                    : t('Wallet Balance')}
                </span>
                <span className='text-lg font-bold tabular-nums'>
                  {formatQuotaWithCurrency(self.wallet_quota)}
                </span>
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
            </div>

            <PendingRate org={self} />
            {paused && (
              <p role='status' className='rounded-xl border p-3 text-sm'>
                {t('Suspended')} ·{' '}
                {t('Direct-pay customers keep access to their own balance.')}
              </p>
            )}
            {requested !== tab && initialTab && (
              <p role='status'>
                {t('This page is unavailable for your current role.')}
              </p>
            )}
            <Tabs value={tab} onValueChange={setTab}>
              <select
                className='bg-background h-10 w-full rounded-lg border px-3 md:hidden'
                aria-label={t('Distributor')}
                value={tab}
                onChange={(e) => setTab(e.target.value)}
              >
                {destinations.map(([key, label]) => (
                  <option value={key} key={key}>
                    {label}
                  </option>
                ))}
              </select>
              <TabsList className='hidden max-w-full justify-start overflow-x-auto md:flex'>
                {destinations.map(([key, label]) => (
                  <TabsTrigger
                    key={key}
                    value={key}
                    className={
                      ['keys', 'earnings', 'audit'].includes(key)
                        ? 'ml-2 border-l pl-3'
                        : ''
                    }
                  >
                    {label}
                  </TabsTrigger>
                ))}
              </TabsList>
              {!self.parent_reseller_id && (
                <TabsContent value='network' className='pt-4'>
                  <DistributorNetwork id={self.id} />
                </TabsContent>
              )}
              <TabsContent value='customers' className='pt-4'>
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
              </TabsContent>
              <TabsContent value='keys' className='pt-4'>
                <OrgKeysPanel
                  api={resellerKeysApi}
                  queryKey='reseller-keys'
                  showCreatedBy
                  description={t(
                    'Keys here draw on the distributor wallet at your wholesale price and route through your assigned upstreams, exactly like your customers’ calls. Distributors have no personal keys.'
                  )}
                />
              </TabsContent>
              <TabsContent value='models' className='pt-4'>
                <CallableModelsTab
                  api={resellerKeysApi}
                  queryKey='reseller-keys'
                  description={t(
                    'Models the platform lets you offer: the catalog your own keys can call and the widest set you can assign to a customer.'
                  )}
                />
              </TabsContent>
              <TabsContent value='usage' className='pt-4'>
                <ResellerUsageTab />
              </TabsContent>
              <TabsContent value='records' className='pt-4'>
                <ResellerRecordsTab />
              </TabsContent>
              {earnings && (
                <TabsContent value='earnings' className='pt-4'>
                  <EarningsTab />
                </TabsContent>
              )}
              <TabsContent value='ledger' className='pt-4'>
                <div className='flex flex-col gap-6'>
                  <LedgerTab
                    fetchLedger={listResellerLedger}
                    queryKey='reseller-ledger'
                    selfOrgId={self.id}
                  />
                  {self.direct_pay_enabled && !paused && <CustomerPayments />}
                </div>
              </TabsContent>
              <TabsContent value='audit' className='pt-4'>
                <AuditPanel
                  queryKey={['reseller-audit']}
                  queryFn={listResellerAudit}
                  page={auditPage}
                  onPageChange={setAuditPage}
                  enabled={tab === 'audit'}
                />
              </TabsContent>
            </Tabs>
          </div>
        )}

        <AllocationDialog
          mode={allocationMode}
          onClose={() => setAllocationMode(null)}
        />
        <ResellerTopUpDialog
          secondary={!!self?.parent_reseller_id}
          open={topUpOpen}
          onClose={() => setTopUpOpen(false)}
        />
        <Dialog
          open={wholesaleOpen}
          onOpenChange={(open) => {
            if (!open) {
              setWholesaleOpen(false)
              setWholesaleSearch('')
              setWholesaleVendor('ALL')
            }
          }}
          title={`${t('Per-model wholesale')} (${wholesaleItems.length})`}
          contentClassName='flex max-h-[85vh] w-[95vw] flex-col sm:max-w-3xl'
          bodyClassName='flex min-h-0 flex-1 flex-col gap-3 overflow-hidden'
          footer={
            <div className='flex w-full items-center justify-between gap-2'>
              <span className='text-muted-foreground text-xs'>
                {t('Showing {{shown}} of {{total}} models', {
                  shown: filteredWholesale.length,
                  total: wholesaleItems.length,
                })}
              </span>
              <Button size='sm' onClick={() => setWholesaleOpen(false)}>
                {t('Close')}
              </Button>
            </div>
          }
        >
          <div className='flex flex-col gap-2'>
            <div className='relative'>
              <Search className='text-muted-foreground absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2' />
              <Input
                value={wholesaleSearch}
                onChange={(e) => setWholesaleSearch(e.target.value)}
                placeholder={t('Search models...')}
                className='h-8 pl-8 text-xs'
              />
            </div>
            <div className='flex flex-wrap gap-1.5'>
              <Button
                type='button'
                size='xs'
                variant={wholesaleVendor === 'ALL' ? 'default' : 'outline'}
                onClick={() => setWholesaleVendor('ALL')}
              >
                {t('All')} ({wholesaleItems.length})
              </Button>
              {wholesaleByVendor.map(([vendor, count]) => (
                <Button
                  key={vendor}
                  type='button'
                  size='xs'
                  variant={wholesaleVendor === vendor ? 'default' : 'outline'}
                  onClick={() => setWholesaleVendor(vendor)}
                >
                  {vendor} ({count})
                </Button>
              ))}
            </div>
          </div>
          <div className='min-h-0 flex-1 overflow-y-auto rounded-md border'>
            <div className='divide-y'>
              {filteredWholesale.map((item) => (
                <div
                  key={item.model}
                  className='flex items-center justify-between gap-3 px-3 py-2'
                >
                  <div className='flex min-w-0 items-center gap-2'>
                    <span className='font-mono text-xs font-medium break-all sm:text-sm'>
                      {item.model}
                    </span>
                    <Badge variant='secondary' className='shrink-0 text-[10px]'>
                      {item.vendor}
                    </Badge>
                  </div>
                  <span
                    className={`shrink-0 rounded px-2 py-0.5 text-xs font-semibold tabular-nums ${
                      item.ratio > 1
                        ? 'bg-amber-500 text-white'
                        : 'bg-amber-500/15 text-amber-700 dark:text-amber-300'
                    }`}
                  >
                    {Number(item.ratio.toFixed(4))}
                  </span>
                </div>
              ))}
            </div>
          </div>
        </Dialog>
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
