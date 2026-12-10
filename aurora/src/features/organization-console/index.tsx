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
"My Organization" console for a user who owns/administers an enterprise
organization. Shows the wallet balance and tabs for members, invitations,
workspaces, BYOK channels, usage, SSO, the ledger and the audit log. Reseller
customer management lives in the separate Distributor console (/reseller).

When the caller does not manage an organization, renders the self-service
ApplyPanel (apply to open an enterprise OR reseller org + latest application
status) instead. The "My Organization" nav entry is shown to every non-reseller
user so this page is reachable.
*/
import { useState } from 'react'
import dayjs from 'dayjs'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Loader2, LogOut } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { OrgLowBalanceSetting } from '@/components/org-low-balance-setting'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { SectionPageLayout } from '@/components/layout'
import { OrgKeysPanel } from '@/features/org-keys'
import { PendingBindings } from '@/features/reseller-binding/pending-bindings'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import { AccountsTab } from './accounts-tab'
import { myOrgKeysApi } from './api'
import {
  exportMyOrgLogs,
  getOrgContext,
  leaveMyOrganization,
  leaveMyReseller,
  listOrgLogs,
} from './api'
import { getOrgSelf } from './api'
import { ApplyPanel } from './apply-panel'
import { AuditTab } from './audit-tab'
import { ByokTab } from './byok-tab'
import { CallRecords } from './call-records'
import { CallableModelsTab } from './callable-models-tab'
import { InvitationsTab } from './invitations-tab'
import { LedgerTab } from './ledger-tab'
import { SsoTab } from './sso-tab'
import { UsageTab } from './usage-tab'
import { WorkspacesTab } from './workspaces-tab'

function recToUnix(date?: Date): number | undefined {
  return date ? Math.floor(date.getTime() / 1000) : undefined
}

export function OrganizationConsole({ initialTab }: { initialTab?: string }) {
  const { t } = useTranslation()
  const [tab, setTab] = useState(initialTab || 'keys')
  // Call-records date range, defaulting to today (with the picker's 7d/30d/custom
  // presets available).
  const [recordsRange, setRecordsRange] = useState<{
    start?: Date
    end?: Date
  }>(() => ({
    start: dayjs().startOf('day').toDate(),
    end: dayjs().endOf('day').toDate(),
  }))
  const recFrom = recToUnix(recordsRange.start)
  const recTo = recToUnix(recordsRange.end)

  const { data: self, isLoading } = useQuery({
    queryKey: ['org-self'],
    queryFn: getOrgSelf,
    staleTime: 60_000,
  })
  // A reseller customer's keys bind to an auto-managed default workspace, so the
  // workspace concept is hidden from them — it's reseller/enterprise plumbing.
  const { data: orgContext } = useQuery({
    queryKey: ['org-context'],
    queryFn: getOrgContext,
    staleTime: 60_000,
  })
  const isResellerCustomer = orgContext?.is_reseller_customer ?? false
  const resellerName = orgContext?.reseller_name ?? ''
  // A plain member manages only its own keys; owners and admins get the
  // management tabs (the backing endpoints are owner/admin-only anyway).
  const canManage = self?.role !== 'member'

  // Members and admins can leave on their own; the owner is the accountable
  // party and can only be removed by the platform admin.
  const queryClient = useQueryClient()
  const [leaveOpen, setLeaveOpen] = useState(false)
  // The owner of a customer that tops up its own wallet may take it out from
  // under its distributor: the balance is its own money.
  const canLeaveReseller =
    isResellerCustomer &&
    self?.role === 'owner' &&
    self.funding_mode === 'direct'
  const [leaveResellerOpen, setLeaveResellerOpen] = useState(false)
  const leaveReseller = useMutation({
    mutationFn: leaveMyReseller,
    onSuccess: () => {
      setLeaveResellerOpen(false)
      toast.success(t('Your organization is now a direct client.'))
      void queryClient.invalidateQueries({ queryKey: ['org-self'] })
      void queryClient.invalidateQueries({ queryKey: ['org-context'] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })
  const leave = useMutation({
    mutationFn: leaveMyOrganization,
    onSuccess: () => {
      setLeaveOpen(false)
      toast.success(t('You have left the organization.'))
      void queryClient.invalidateQueries({ queryKey: ['org-self'] })
      void queryClient.invalidateQueries({ queryKey: ['org-context'] })
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>{t('My Organization')}</SectionPageLayout.Title>
      <SectionPageLayout.Content>
        {isLoading ? (
          <div className='flex h-40 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : !self ? (
          <div className='flex flex-col gap-5'>
            <PendingBindings canApply />
            <ApplyPanel />
          </div>
        ) : (
          <div className='flex flex-col gap-5'>
            <PendingBindings
              canApply={
                self.type === 'enterprise' &&
                !isResellerCustomer &&
                self.role === 'owner'
              }
            />
            <div className='border-border/60 bg-muted/30 flex flex-wrap items-center justify-between gap-3 rounded-lg border p-4'>
              <div className='flex flex-col gap-1'>
                <div className='flex items-center gap-2'>
                  <span className='text-base font-semibold'>{self.name}</span>
                  <Badge
                    variant={self.type === 'reseller' ? 'default' : 'secondary'}
                  >
                    {self.type === 'reseller'
                      ? t('Reseller')
                      : isResellerCustomer
                        ? t('Customer of {{reseller}}', {
                            reseller: resellerName,
                          })
                        : t('Enterprise')}
                  </Badge>
                  <Badge
                    variant={
                      self.status === 'active' ? 'outline' : 'destructive'
                    }
                  >
                    {self.status === 'active' ? t('Active') : t('Suspended')}
                  </Badge>
                </div>
                {self.price_group && (
                  <span className='text-muted-foreground text-xs'>
                    {t('Price Group')}: {self.price_group}
                  </span>
                )}
                {isResellerCustomer && (
                  <span className='text-muted-foreground max-w-2xl text-xs'>
                    {self.funding_mode === 'direct'
                      ? t(
                          'This organization is a customer of the distributor {{reseller}}, which sets its prices and available models. Its wallet holds what the organization itself has paid in.',
                          { reseller: resellerName }
                        )
                      : t(
                          'This organization is a customer of the distributor {{reseller}}, which sets its prices and available models and allocates its credit.',
                          { reseller: resellerName }
                        )}
                  </span>
                )}
              </div>
              <div className='flex items-center gap-4'>
                <div className='flex flex-col items-end'>
                  <span className='text-muted-foreground text-xs'>
                    {t('Wallet Balance')}
                  </span>
                  <span className='text-lg font-bold tabular-nums'>
                    {formatQuotaWithCurrency(self.wallet_quota)}
                  </span>
                  {canManage && (
                    <OrgLowBalanceSetting
                      scope='org'
                      threshold={self.low_balance_threshold ?? 0}
                      effectiveThreshold={
                        self.effective_low_balance_threshold ?? 0
                      }
                    />
                  )}
                </div>
                {self.role !== 'owner' && (
                  <Button
                    variant='outline'
                    size='sm'
                    className='gap-1.5'
                    onClick={() => setLeaveOpen(true)}
                  >
                    <LogOut className='h-3.5 w-3.5' />
                    {t('Leave organization')}
                  </Button>
                )}
                {canLeaveReseller && (
                  <Button
                    variant='outline'
                    size='sm'
                    className='gap-1.5'
                    onClick={() => setLeaveResellerOpen(true)}
                  >
                    <LogOut className='h-3.5 w-3.5' />
                    {t('Leave distributor')}
                  </Button>
                )}
              </div>
            </div>
            <ConfirmDialog
              open={leaveResellerOpen}
              onOpenChange={setLeaveResellerOpen}
              title={t('Leave the distributor {{reseller}}?', {
                reseller: resellerName,
              })}
              desc={t(
                '{{org}} stops being a customer of {{reseller}} and becomes a direct client of the platform. It keeps its balance, members and API keys. The discounts and model limits set by {{reseller}} no longer apply, and usage is charged at list price from then on. This cannot be undone.',
                { org: self.name, reseller: resellerName }
              )}
              destructive
              isLoading={leaveReseller.isPending}
              confirmText={t('Leave {{reseller}}', { reseller: resellerName })}
              handleConfirm={() => leaveReseller.mutate()}
            />
            <ConfirmDialog
              open={leaveOpen}
              onOpenChange={setLeaveOpen}
              title={t('Leave this organization?')}
              desc={
                (isResellerCustomer
                  ? t(
                      '{{org}} is a customer of the distributor {{reseller}}.',
                      {
                        org: self.name,
                        reseller: resellerName,
                      }
                    ) + ' '
                  : '') +
                t(
                  'You lose access to its wallet, models and shared keys. Keys you created stay on your own account but are no longer paid by the organization. Rejoining requires a new invitation.'
                )
              }
              destructive
              isLoading={leave.isPending}
              confirmText={t('Leave')}
              handleConfirm={() => leave.mutate()}
            />

            <Tabs value={tab} onValueChange={setTab}>
              <TabsList className='max-w-full flex-wrap justify-start group-data-horizontal/tabs:h-auto'>
                <TabsTrigger value='keys'>{t('API Keys')}</TabsTrigger>
                <TabsTrigger value='models'>
                  {t('Available models')}
                </TabsTrigger>
                {canManage && (
                  <>
                    <TabsTrigger value='accounts'>{t('Members')}</TabsTrigger>
                    <TabsTrigger value='invitations'>
                      {t('Invitations')}
                    </TabsTrigger>
                    {!isResellerCustomer && (
                      <TabsTrigger value='workspaces'>
                        {t('Workspaces')}
                      </TabsTrigger>
                    )}
                    {!isResellerCustomer && self.type !== 'reseller' && (
                      <TabsTrigger value='byok'>{t('BYOK')}</TabsTrigger>
                    )}
                    <TabsTrigger value='usage'>{t('Usage')}</TabsTrigger>
                    <TabsTrigger value='records'>
                      {t('Call Records')}
                    </TabsTrigger>
                    {!isResellerCustomer && (
                      <TabsTrigger value='sso'>{t('SSO')}</TabsTrigger>
                    )}
                    <TabsTrigger value='ledger'>{t('Ledger')}</TabsTrigger>
                    <TabsTrigger value='audit'>{t('Audit')}</TabsTrigger>
                  </>
                )}
              </TabsList>
              <TabsContent value='keys' className='pt-4'>
                <OrgKeysPanel showCreatedBy={canManage} />
              </TabsContent>
              <TabsContent value='models' className='pt-4'>
                <CallableModelsTab
                  api={myOrgKeysApi}
                  queryKey='org-keys'
                  description={t(
                    'Models this organization may call: the platform catalog narrowed by the allow-lists that apply to it. A key can be limited further to a subset.'
                  )}
                />
              </TabsContent>
              <TabsContent value='accounts' className='pt-4'>
                <AccountsTab orgType={self.type} />
              </TabsContent>
              <TabsContent value='invitations' className='pt-4'>
                <InvitationsTab orgType={self.type} />
              </TabsContent>
              <TabsContent value='workspaces' className='pt-4'>
                <WorkspacesTab />
              </TabsContent>
              <TabsContent value='byok' className='pt-4'>
                <ByokTab />
              </TabsContent>
              <TabsContent value='usage' className='pt-4'>
                <UsageTab />
              </TabsContent>
              <TabsContent value='records' className='pt-4'>
                <div className='flex flex-col gap-4'>
                  <div className='w-full sm:w-auto sm:min-w-[280px]'>
                    <CompactDateTimeRangePicker
                      start={recordsRange.start}
                      end={recordsRange.end}
                      onChange={setRecordsRange}
                    />
                  </div>
                  <CallRecords
                    fetchLogs={(p) =>
                      listOrgLogs({ ...p, from: recFrom, to: recTo })
                    }
                    queryKey={`org-logs-${recFrom}-${recTo}`}
                    onExport={() => exportMyOrgLogs(recFrom, recTo)}
                  />
                </div>
              </TabsContent>
              <TabsContent value='sso' className='pt-4'>
                <SsoTab />
              </TabsContent>
              <TabsContent value='ledger' className='pt-4'>
                <LedgerTab selfOrgId={self.id} />
              </TabsContent>
              <TabsContent value='audit' className='pt-4'>
                <AuditTab />
              </TabsContent>
            </Tabs>
          </div>
        )}
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}
