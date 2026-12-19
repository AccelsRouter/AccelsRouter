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
Admin "Organizations" page — table of enterprise/reseller organizations
with create, edit, invoiced credit (top-up), and a per-org ledger dialog.

Backend: /api/admin/organizations (see controller/organization_admin.go).
*/
import { useRef, useState } from 'react'
import {
  keepPreviousData,
  useMutation,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Inbox, Loader2, Plus, RefreshCw, Trash2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import dayjs from '@/lib/dayjs'
import { distributorTierLabel } from '@/lib/distributor'
import { handleServerError } from '@/lib/handle-server-error'
import { modelMatchesToken } from '@/lib/model-match'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import type { CustomerSection } from '@/components/layout/config/admin-workspace'
import { ModelMultiPicker } from '@/components/model-multi-picker'
import { ModelRatioRows } from '@/components/model-ratio-rows'
import { getChannelTypeConfig } from '@/features/channels/lib/channel-type-config'
import { exportAdminOrgLogs } from '@/features/organization-console/api'
import { AuditPanel } from '@/features/organization-console/audit-panel'
import { CustomerFilteredCallRecords } from '@/features/organization-console/customer-filtered-call-records'
import { UsageReport } from '@/features/organization-console/usage-report'
import { AdminBindRequests } from '@/features/reseller-binding/admin-bind-requests'
import { ResellerUsageReport } from '@/features/reseller-console/usage-report'
import { getChannelModelSummaries } from '@/features/system-settings/api'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import {
  addSsoDomain,
  adminListOrgAudit,
  adminListOrgCustomers,
  adminListOrgLogs,
  creditOrganization,
  attachOrgAccount,
  deleteSsoDomain,
  getOrgUsage,
  listOrganizations,
  listOrgLedger,
  listSsoDomains,
  listSsoProviders,
  setResellerRouting,
  updateOrganization,
} from './api'
import { ApplicationsPanel } from './applications'
import { CreateOrgDialog } from './create-org-dialog'
import { InheritancePreview } from './inheritance-preview'
import {
  ResellerModelPicker,
  type ResellerModelPickerDraft,
} from './reseller-model-picker'
import { ResellerModelsDetailDialog } from './reseller-models-detail-dialog'
import { RoutingPanel } from './routing-panel'
import type {
  CreditOrgPayload,
  Organization,
  OrgStatus,
  OrgType,
} from './types'

const PAGE_SIZE = 20
type OrgCategory =
  | 'distributors'
  | 'direct'
  | 'all'
  | 'enterprise'
  | 'customer'
  | 'primary'
  | 'secondary'

export function OrganizationsAdmin({
  section,
  orgId,
}: {
  section: CustomerSection
  orgId?: number
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const directory = section === 'directory'
  const approvals = section === 'approvals'
  const distributors = section === 'distributors'
  const [search, setSearch] = useState(orgId ? '#' + orgId : '')
  const [parent, setParent] = useState('')
  const [state, setState] = useState('')
  const [category, setCategory] = useState<OrgCategory>(
    section === 'directory' || section === 'approvals' ? 'all' : section
  )
  const [page, setPage] = useState(1)
  const [createOpen, setCreateOpen] = useState(false)
  const [editOrg, setEditOrg] = useState<Organization | null>(null)
  const [creditOrg, setCreditOrg] = useState<Organization | null>(null)
  const [ledgerOrg, setLedgerOrg] = useState<Organization | null>(null)
  const [auditOrg, setAuditOrg] = useState<Organization | null>(null)
  const [attachOrg, setAttachOrg] = useState<Organization | null>(null)
  const [ssoOrg, setSsoOrg] = useState<Organization | null>(null)
  const [usageOrg, setUsageOrg] = useState<Organization | null>(null)
  const [detailOrg, setDetailOrg] = useState<Organization | null>(null)

  const { data, isLoading, isFetching, refetch, isError } = useQuery({
    enabled: !approvals,
    queryKey: ['admin-organizations', page, category, search, parent, state],
    queryFn: () =>
      listOrganizations({
        search,
        parent,
        state,
        page,
        pageSize: PAGE_SIZE,
        category: category === 'all' ? undefined : category,
      }),
    placeholderData: keepPreviousData,
    staleTime: 30_000,
  })

  const invalidate = () =>
    queryClient.invalidateQueries({ queryKey: ['admin-organizations'] })

  const items = data?.items ?? []
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))

  return (
    <SectionPageLayout>
      <SectionPageLayout.Title>
        {
          {
            direct: t('Enterprise customers'),
            distributors: t('Distributor management'),
            customer: t('Distributor customers'),
            approvals: t('Applications & approvals'),
            directory: t('Customers & distribution'),
          }[section]
        }
      </SectionPageLayout.Title>
      {!approvals && (
        <SectionPageLayout.Actions>
          <div className='flex flex-wrap items-center gap-2'>
            <Input
              className='w-40'
              aria-label={t('Search by name or ID')}
              placeholder={t('Search by name or ID')}
              value={search}
              onChange={(e) => {
                setSearch(e.target.value)
                setPage(1)
              }}
            />
            {(distributors || directory) && category !== 'primary' && (
              <Input
                className='w-32'
                inputMode='numeric'
                aria-label={t('Parent ID')}
                placeholder={t('Parent ID')}
                value={parent}
                onChange={(e) => {
                  setParent(e.target.value.replace(/\D/g, ''))
                  setPage(1)
                }}
              />
            )}
            <NativeSelect
              aria-label={t('Status')}
              value={state}
              onChange={(e) => {
                setState(e.target.value)
                setPage(1)
              }}
            >
              <NativeSelectOption value=''>
                {t('All statuses')}
              </NativeSelectOption>
              <NativeSelectOption value='paused'>
                {t('Suspended')}
              </NativeSelectOption>
              {(directory || distributors) && (
                <>
                  <NativeSelectOption value='legacy'>
                    {t('Review inheritance')}
                  </NativeSelectOption>
                  <NativeSelectOption value='pending'>
                    {t('Pending price change')}
                  </NativeSelectOption>
                  <NativeSelectOption value='none'>
                    {t('All models disabled')}
                  </NativeSelectOption>
                </>
              )}{' '}
            </NativeSelect>
          </div>
          {(directory || distributors) && (
            <NativeSelect
              aria-label={t('Type')}
              value={category}
              onChange={(e) => {
                setParent('')
                setCategory(e.target.value as OrgCategory)
                setPage(1)
              }}
            >
              {directory && (
                <>
                  <NativeSelectOption value='all'>
                    {t('All organizations')}
                  </NativeSelectOption>
                  <NativeSelectOption value='enterprise'>
                    {t('Enterprise & resellers')}
                  </NativeSelectOption>
                </>
              )}
              <NativeSelectOption value='distributors'>
                {t('All distributors')}
              </NativeSelectOption>
              <NativeSelectOption value='primary'>
                {t('Tier 1 distributors')}
              </NativeSelectOption>
              <NativeSelectOption value='secondary'>
                {t('Tier 2 distributors')}
              </NativeSelectOption>
              {directory && (
                <NativeSelectOption value='customer'>
                  {t('Reseller customers')}
                </NativeSelectOption>
              )}
            </NativeSelect>
          )}
          {section === 'direct' && (
            <Button
              variant='outline'
              size='sm'
              render={
                <Link to='/organizations' search={{ section: 'directory' }} />
              }
            >
              {t('All organizations')}
            </Button>
          )}
          <Button
            variant='outline'
            size='sm'
            className='gap-1.5'
            onClick={() => refetch()}
            disabled={isFetching}
          >
            {isFetching ? (
              <Loader2 className='h-3.5 w-3.5 animate-spin' />
            ) : (
              <RefreshCw className='h-3.5 w-3.5' />
            )}
            {t('Refresh')}
          </Button>
          {section !== 'customer' && category !== 'secondary' && (
            <Button
              size='sm'
              className='gap-1.5'
              onClick={() => setCreateOpen(true)}
            >
              <Plus className='h-3.5 w-3.5' />
              {t('New Organization')}
            </Button>
          )}
        </SectionPageLayout.Actions>
      )}
      <SectionPageLayout.Content>
        {approvals ? (
          <Tabs defaultValue='applications'>
            <TabsList>
              <TabsTrigger value='applications'>
                {t('Applications')}
              </TabsTrigger>
              <TabsTrigger value='bindings'>
                {t('Distributor bindings')}
              </TabsTrigger>
            </TabsList>
            <TabsContent value='applications'>
              <ApplicationsPanel />
            </TabsContent>
            <TabsContent value='bindings'>
              <AdminBindRequests />
            </TabsContent>
          </Tabs>
        ) : isError ? (
          <ErrorState onRetry={() => void refetch()} />
        ) : (
          <div className='flex flex-col gap-4'>
            {isLoading ? (
              <div className='flex h-40 items-center justify-center'>
                <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
              </div>
            ) : items.length === 0 ? (
              <div className='border-border/40 flex h-48 flex-col items-center justify-center gap-2 rounded-md border border-dashed'>
                <Inbox className='text-muted-foreground/60 h-8 w-8' />
                <p className='text-muted-foreground text-sm'>
                  {t('No organizations yet.')}
                </p>
              </div>
            ) : (
              <div className='border-border/60 overflow-x-auto rounded-md border'>
                <table className='w-full text-sm'>
                  <thead className='bg-muted/40 text-muted-foreground text-xs'>
                    <tr>
                      <Th>{t('Name')}</Th>
                      <Th>{t('Type')}</Th>
                      <Th>{t('Status')}</Th>
                      <Th className='text-right'>{t('Wallet Balance')}</Th>
                      <Th>{t('Price Group')}</Th>
                      <Th>{t('Wholesale ratio')}</Th>
                      <Th>{t('Owner')}</Th>
                      <Th className='text-right'>{t('Action')}</Th>
                    </tr>
                  </thead>
                  <tbody className='divide-border/60 divide-y'>
                    {items.map((o) => (
                      <tr key={o.id} className='hover:bg-muted/30'>
                        <Td>
                          <span className='font-medium'>{o.name}</span>
                          <span className='text-muted-foreground ml-1 text-xs'>
                            #{o.id}
                          </span>
                        </Td>
                        <Td>
                          {o.type === 'reseller' ? (
                            <div className='flex flex-col items-start gap-1'>
                              <Badge
                                variant={
                                  o.parent_reseller_id ? 'secondary' : 'default'
                                }
                              >
                                {distributorTierLabel(o.parent_reseller_id, t)}
                              </Badge>
                              {!!o.parent_reseller_id && (
                                <span className='text-muted-foreground text-xs'>
                                  {t('Tier 1 distributor')} #
                                  {o.parent_reseller_id}
                                </span>
                              )}
                            </div>
                          ) : (
                            <OrgTypeBadge
                              type={o.type}
                              isCustomer={o.is_customer}
                            />
                          )}
                        </Td>
                        <Td>
                          <OrgStatusBadge status={o.status} />
                        </Td>
                        <Td className='text-right font-semibold tabular-nums'>
                          {o.parent_reseller_id ? (
                            <div className='space-y-1 text-xs'>
                              <div>
                                {t('Platform balance')} ·{' '}
                                {formatQuotaWithCurrency(o.direct_quota ?? 0)}
                              </div>
                              <div>
                                {t('Credit from primary distributor')} ·{' '}
                                {formatQuotaWithCurrency(o.wallet_quota)}
                              </div>
                            </div>
                          ) : (
                            formatQuotaWithCurrency(o.wallet_quota)
                          )}
                        </Td>
                        <Td className='text-muted-foreground'>
                          {o.price_group || '-'}
                        </Td>
                        <Td>
                          {o.type === 'reseller' ? (
                            <ResellerModelsSummaryCell
                              org={o}
                              onOpenDetail={() => setDetailOrg(o)}
                            />
                          ) : (
                            <span className='text-muted-foreground'>-</span>
                          )}
                        </Td>
                        <Td className='text-muted-foreground text-xs'>
                          <div className='flex flex-col'>
                            <span>#{o.owner_user_id}</span>
                            {o.owner_email && (
                              <span className='text-[11px]'>
                                {o.owner_email}
                              </span>
                            )}
                          </div>
                        </Td>
                        <Td className='text-right'>
                          <div className='flex justify-end gap-2'>
                            <Button
                              size='sm'
                              variant='outline'
                              onClick={() => setCreditOrg(o)}
                            >
                              {t('Adjust balance')}
                            </Button>
                            <Button
                              size='sm'
                              variant='outline'
                              onClick={() => setUsageOrg(o)}
                            >
                              {t('Usage')}
                            </Button>
                            <Button
                              size='sm'
                              variant='outline'
                              onClick={() => setLedgerOrg(o)}
                            >
                              {t('Ledger')}
                            </Button>
                            <Button
                              size='sm'
                              variant='outline'
                              onClick={() => setAuditOrg(o)}
                            >
                              {t('Audit')}
                            </Button>
                            <Button
                              size='sm'
                              variant='outline'
                              onClick={() => setEditOrg(o)}
                            >
                              {t('Edit')}
                            </Button>
                          </div>
                        </Td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {total > PAGE_SIZE && (
              <div className='flex items-center justify-center gap-3'>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={page <= 1 || isFetching}
                  onClick={() => setPage((p) => Math.max(1, p - 1))}
                >
                  {t('Previous')}
                </Button>
                <span className='text-muted-foreground text-xs tabular-nums'>
                  {page} / {totalPages} · {total}
                </span>
                <Button
                  variant='outline'
                  size='sm'
                  disabled={page >= totalPages || isFetching}
                  onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                >
                  {t('Next')}
                </Button>
              </div>
            )}
          </div>
        )}

        <CreateOrgDialog
          initialType={
            distributors
              ? 'reseller'
              : section === 'direct'
                ? 'enterprise'
                : undefined
          }
          open={createOpen}
          onOpenChange={setCreateOpen}
          onSaved={invalidate}
        />
        <EditOrgDialog
          key={editOrg?.id}
          org={editOrg}
          onClose={() => setEditOrg(null)}
          onSaved={invalidate}
        />
        <ResellerModelsDetailDialog
          org={detailOrg}
          onClose={() => setDetailOrg(null)}
          onEdit={(o) => setEditOrg(o)}
        />
        <AttachAccountDialog
          org={attachOrg}
          onClose={() => setAttachOrg(null)}
          onSaved={() => refetch()}
        />
        <CreditOrgDialog
          org={creditOrg}
          onClose={() => setCreditOrg(null)}
          onSaved={invalidate}
        />
        <LedgerDialog org={ledgerOrg} onClose={() => setLedgerOrg(null)} />
        <AuditDialog org={auditOrg} onClose={() => setAuditOrg(null)} />
        <SsoDomainsDialog org={ssoOrg} onClose={() => setSsoOrg(null)} />
        <UsageDialog org={usageOrg} onClose={() => setUsageOrg(null)} />
      </SectionPageLayout.Content>
    </SectionPageLayout>
  )
}

// Tabs of the reseller edit dialog; enterprise orgs keep the single form.
type EditTab = 'basics' | 'reseller' | 'scope' | 'permissions'

// The org's allowed_models is stored as a JSON array string; parse it for the
// admin editor (empty/invalid → []).
function parseModelsField(s?: string): string[] {
  if (!s) return []
  try {
    const v: unknown = JSON.parse(s)
    return Array.isArray(v)
      ? v.filter((x): x is string => typeof x === 'string')
      : []
  } catch {
    return []
  }
}

function ResellerModelsSummaryCell(props: {
  org: Organization
  onOpenDetail: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const allowed = parseModelsField(org.allowed_models)
  const ratios = org.wholesale_ratios ?? {}
  const ratioValues = Object.entries(ratios)
    .filter(([m]) => m !== '*')
    .map(([, rate]) => rate)
  const boundChannels = org.bound_channel_names ?? []
  const totalModels = Math.max(allowed.length, ratioValues.length)

  if (org.parent_reseller_id) {
    let mode = t('Custom')
    if (org.model_scope === 'none') mode = t('All models disabled')
    else if (!allowed.length) mode = t('Inherited')
    else if (!org.model_scope) mode = t('Review inheritance')
    return (
      <button
        type='button'
        className='text-left text-xs'
        onClick={props.onOpenDetail}
      >
        <span className='font-medium'>{mode}</span>
        <div className='text-muted-foreground'>
          {boundChannels.length
            ? boundChannels.join(', ')
            : t('Inherited routing')}
        </div>
        {org.parent_paused && (
          <Badge variant='secondary'>{t('Paused by parent')}</Badge>
        )}
      </button>
    )
  }
  let rangeText = ''
  if (ratioValues.length > 0) {
    const min = Math.min(...ratioValues)
    const max = Math.max(...ratioValues)
    rangeText =
      min === max ? min.toFixed(2) : `${min.toFixed(2)}–${max.toFixed(2)}`
  }

  if (allowed.length === 0 && boundChannels.length > 0) {
    const visible = boundChannels.slice(0, 2)
    const rest = boundChannels.length - visible.length
    return (
      <button
        type='button'
        onClick={props.onOpenDetail}
        title={boundChannels.join(', ')}
        className='bg-muted/50 hover:bg-muted inline-flex max-w-[240px] flex-wrap items-center gap-1 rounded-md border px-2 py-1 text-left text-xs transition-colors'
      >
        {visible.map((ch) => (
          <Badge
            key={ch}
            variant='secondary'
            className='max-w-[140px] truncate px-1.5 py-0 text-[11px] font-normal'
          >
            {ch}
          </Badge>
        ))}
        {rest > 0 && (
          <span className='text-muted-foreground text-[11px] tabular-nums'>
            +{rest}
          </span>
        )}
        {rangeText && (
          <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-amber-600 tabular-nums dark:text-amber-400'>
            {rangeText}
          </span>
        )}
      </button>
    )
  }

  if (totalModels === 0) {
    return (
      <Button
        type='button'
        variant='ghost'
        size='xs'
        onClick={props.onOpenDetail}
        className='text-muted-foreground h-6 px-1.5 text-xs'
      >
        {t('All models')}
      </Button>
    )
  }

  return (
    <button
      type='button'
      onClick={props.onOpenDetail}
      className='bg-muted/50 hover:bg-muted inline-flex max-w-[240px] items-center gap-1.5 rounded-md border px-2 py-1 text-left text-xs transition-colors'
    >
      <span className='font-medium tabular-nums'>
        {t('{{count}} models', { count: totalModels })}
      </span>
      {rangeText && (
        <span className='rounded bg-amber-500/15 px-1.5 py-0.5 text-[11px] font-semibold text-amber-600 tabular-nums dark:text-amber-400'>
          {rangeText}
        </span>
      )}
    </button>
  )
}

function EditOrgDialog(props: {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const org = props.org
  const [resellerMode, setResellerMode] = useState<'model' | 'channel'>('model')
  const [pickerDraft, setPickerDraft] =
    useState<ResellerModelPickerDraft | null>(null)
  const [offerableDialogOpen, setOfferableDialogOpen] = useState(false)
  const [name, setName] = useState('')
  const [priceGroup, setPriceGroup] = useState('')
  const [status, setStatus] = useState<OrgStatus>('active')
  const [remark, setRemark] = useState('')
  const [wholesaleRatios, setWholesaleRatios] = useState<
    Record<string, number>
  >({})
  const [wholesaleValid, setWholesaleValid] = useState(true)
  // What the wholesale-ratio rows are (re)seeded from: the org's saved map,
  // or the pruned map after a channel change dropped unserved models. The
  // version remounts the rows so the dropped rows actually disappear.
  const [ratioSeed, setRatioSeed] = useState<{
    map: Record<string, number>
    version: number
  }>({ map: {}, version: 0 })
  const [allowedModels, setAllowedModels] = useState('')
  const [manage, setManage] = useState(false)
  const [scope, setScope] = useState('inherit')
  const [resetRoute, setResetRoute] = useState(false)
  const [directPay, setDirectPay] = useState(false)
  const [loadedId, setLoadedId] = useState<number | null>(null)
  const isReseller = org?.type === 'reseller'
  // Reseller edit is tabbed (basics / pricing & offerable models / upstream
  // routing). Panels stay mounted so unsaved matrix edits survive tab switches.
  const [tab, setTab] = useState<EditTab>('basics')
  // Union of the bound channels' models (and the bound-channel count),
  // reported live by the routing panel so the offerable-model picker can
  // flag entries no bound channel serves — and the save can refuse them.
  const [covered, setCovered] = useState<string[]>([])
  const [boundCount, setBoundCount] = useState(0)
  const [boundProviders, setBoundProviders] = useState<Map<string, string[]>>(
    () => new Map()
  )
  // The routing panel's save, registered by the panel; the dialog's Save
  // persists org fields and routing together.
  const routingSaveRef = useRef<{
    orgId: number
    save: () => Promise<void>
  } | null>(null)

  // Sync local form state when a different org is opened.
  if (org && org.id !== loadedId) {
    setLoadedId(org.id)
    setName(org.name)
    setPriceGroup(org.price_group)
    setStatus(org.status)
    setRemark(org.remark)
    setWholesaleRatios(org.wholesale_ratios ?? {})
    setRatioSeed({ map: org.wholesale_ratios ?? {}, version: 0 })
    setWholesaleValid(true)
    setAllowedModels(parseModelsField(org.allowed_models).join('\n'))
    setManage(!!org.manage_children)
    setResetRoute(false)
    setScope(
      org.model_scope ||
        (parseModelsField(org.allowed_models).length ? 'custom' : 'inherit')
    )
    setDirectPay(org.direct_pay_enabled ?? false)
    setTab('basics')
    setResellerMode('model')
    setPickerDraft(null)
    setCovered([])
    setBoundCount(0)
    setBoundProviders(new Map())
  }

  const offerableList = allowedModels
    .split(/[\n,]/)
    .map((m) => m.trim())
    .filter(Boolean)
  // Catalog for the offerable-models picker: every model an enabled channel
  // serves, labelled with the channels (and providers) serving it.
  const summariesQuery = useQuery({
    queryKey: ['channel-model-summaries'],
    queryFn: getChannelModelSummaries,
    enabled: !!org && isReseller,
    staleTime: 60_000,
  })
  const modelCatalog = (() => {
    const names = new Map<string, string>()
    const providers = new Map<string, string[]>()
    for (const ch of summariesQuery.data ?? []) {
      const label = `${ch.name} · ${getChannelTypeConfig(ch.type).name}`
      for (const m of ch.models) {
        names.set(m.toLowerCase(), m)
        const list = providers.get(m) ?? []
        list.push(label)
        providers.set(m, list)
      }
    }
    return {
      list: Array.from(names.values()).sort((a, b) => a.localeCompare(b)),
      providers,
    }
  })()
  // Offerable models no bound channel serves. Only meaningful once at least
  // one channel is bound; before that the routing tab itself says so.
  const uncovered = (() => {
    if (!isReseller || offerableList.length === 0) return [] as string[]
    if (boundCount === 0) return offerableList
    return offerableList.filter(
      (e) => !covered.some((m) => modelMatchesToken(e, m))
    )
  })()
  const editingRoute = isReseller && tab === 'reseller'
  const useModelPicker =
    editingRoute && resellerMode === 'model' && !!pickerDraft
  const pickerPending = editingRoute && resellerMode === 'model' && !pickerDraft
  const wouldClearAllowlist =
    useModelPicker &&
    offerableList.length > 0 &&
    pickerDraft.allowedModels.length === 0
  const coverageBlocked = useModelPicker
    ? pickerDraft.uncoveredModels.length > 0 ||
      (pickerDraft.allowedModels.length > 0 &&
        pickerDraft.channelIds.length === 0)
    : editingRoute && uncovered.length > 0

  const mutation = useMutation({
    mutationFn: () => {
      if (tab === 'basics') {
        return updateOrganization(org!.id, {
          config_version: org!.config_version,
          name: name.trim() !== org!.name ? name.trim() : undefined,
          remark:
            remark.trim() !== (org!.remark ?? '') ? remark.trim() : undefined,
          status: !isReseller && status !== org!.status ? status : undefined,
          price_group:
            !isReseller && priceGroup.trim() !== org!.price_group
              ? priceGroup.trim()
              : undefined,
        })
      }
      if (tab === 'permissions') {
        return updateOrganization(org!.id, {
          config_version: org!.config_version,
          status: status !== org!.status ? status : undefined,
          direct_pay_enabled:
            directPay !== !!org!.direct_pay_enabled ? directPay : undefined,
          manage_children:
            !org!.parent_reseller_id && manage !== !!org!.manage_children
              ? manage
              : undefined,
        })
      }
      if (tab === 'scope')
        return updateOrganization(org!.id, {
          config_version: org!.config_version,
          model_scope: scope,
          allowed_models: scope === 'custom' ? offerableList : [],
        })
      const nextRatios = useModelPicker
        ? {
            ...(org?.parent_reseller_id && wholesaleRatios['*']
              ? { '*': wholesaleRatios['*'] }
              : {}),
            ...Object.fromEntries(
              Object.entries(pickerDraft.wholesaleRatios).map(
                ([name, value]) => {
                  const exact = '=' + name.toLowerCase()
                  return [wholesaleRatios[exact] != null ? exact : name, value]
                }
              )
            ),
            ...Object.fromEntries(
              Object.entries(wholesaleRatios).filter(
                ([key]) => wholesaleRatios['=' + key] != null
              )
            ),
          }
        : wholesaleRatios
      const nextModels = useModelPicker
        ? pickerDraft.allowedModels
        : allowedModels
            .split(/[\n,]/)
            .map((m) => m.trim())
            .filter(Boolean)
      return updateOrganization(org!.id, {
        config_version: org!.config_version,
        wholesale_ratios: nextRatios,
        allowed_models: nextModels,
        ...(org!.parent_reseller_id
          ? { model_scope: nextModels.length ? 'custom' : scope }
          : {}),
        ...(useModelPicker ? { model_limits: pickerDraft.modelLimits } : {}),
      })
    },
    onSuccess: async () => {
      if (tab === 'scope' && resetRoute) {
        try {
          await setResellerRouting(org!.id, {
            channel_ids: [],
            rules: [],
            fallback: false,
            affinity_off: false,
          })
          await queryClient.invalidateQueries({
            queryKey: ['admin-reseller-model-upstreams', org!.id],
          })
          await queryClient.invalidateQueries({
            queryKey: ['reseller-routing', org!.id],
          })
        } catch (e) {
          props.onSaved()
          props.onClose()
          handleServerError(e)
          return
        }
      }
      if (useModelPicker) {
        try {
          await setResellerRouting(org!.id, {
            channel_ids: pickerDraft.channelIds,
            rules: pickerDraft.rules,
            fallback: pickerDraft.fallback,
            affinity_off: pickerDraft.affinityOff,
          })
          await queryClient.invalidateQueries({
            queryKey: ['admin-reseller-model-upstreams', org!.id],
          })
          await queryClient.invalidateQueries({
            queryKey: ['reseller-routing', org!.id],
          })
        } catch (e) {
          toast.error(e instanceof Error ? e.message : String(e))
          return
        }
      } else if (
        editingRoute &&
        routingSaveRef.current &&
        routingSaveRef.current.orgId === org?.id
      ) {
        try {
          await routingSaveRef.current.save()
        } catch (e) {
          toast.error(e instanceof Error ? e.message : String(e))
          return
        }
      }
      toast.success(t('Organization updated'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const permissionFields = (
    <>
      <Field label={t('Status')}>
        <NativeSelect
          className='w-full'
          value={status}
          onChange={(e) => setStatus(e.target.value as OrgStatus)}
        >
          <NativeSelectOption value='active'>{t('Active')}</NativeSelectOption>
          <NativeSelectOption value='suspended'>
            {t('Suspended')}
          </NativeSelectOption>
        </NativeSelect>
        {isReseller && (
          <span className='text-muted-foreground text-xs'>
            {t('Direct-pay customers keep access to their own balance.')}
          </span>
        )}
      </Field>
      {isReseller && (
        <label className='border-border/60 flex items-start justify-between gap-3 rounded-md border p-3'>
          <span className='flex flex-col gap-0.5'>
            <span className='text-sm font-medium'>
              {t('Customers may top up directly')}
            </span>
            <span className='text-muted-foreground text-xs'>
              {t(
                'Lets this distributor open customers that pay the platform online themselves. Their calls are charged to their own wallet, and the distributor earns the margin over its wholesale price as commission.'
              )}
            </span>
          </span>
          <Switch
            checked={directPay}
            onCheckedChange={(c) => setDirectPay(Boolean(c))}
          />
        </label>
      )}
      {isReseller && !org?.parent_reseller_id && (
        <label className='flex items-center justify-between gap-2 rounded-md border p-3 text-sm'>
          {t('Allow recovery, suspension and rate changes')}
          <Switch checked={manage} onCheckedChange={setManage} />
        </label>
      )}
      {org?.parent_paused && (
        <Badge variant='secondary'>{t('Paused by parent')}</Badge>
      )}
    </>
  )
  const basicFields = (
    <>
      <Field label={t('Name')}>
        <Input value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label={t('Price Group')}>
        <Input
          value={isReseller ? 'default' : priceGroup}
          onChange={(e) => setPriceGroup(e.target.value)}
          disabled={isReseller}
          readOnly={isReseller}
        />
        {isReseller && (
          <span className='text-muted-foreground text-xs'>
            {t(
              'Fixed to "default"; distributor pricing is driven by the wholesale ratio.'
            )}
          </span>
        )}
      </Field>
      {!isReseller && permissionFields}
      <Field label={t('Remark')}>
        <Textarea
          value={remark}
          onChange={(e) => setRemark(e.target.value)}
          rows={2}
        />
      </Field>
    </>
  )

  const pricingFields = (
    <>
      <Field label={t('2. Offerable models (blank = all)')}>
        <div className='bg-muted/30 flex flex-wrap items-center justify-between gap-2 rounded-md border px-3 py-2'>
          <div className='flex min-w-0 flex-1 flex-wrap items-center gap-1.5'>
            {offerableList.length === 0 ? (
              <span className='text-muted-foreground text-xs'>
                {t('All models')}
              </span>
            ) : (
              <>
                <span className='text-xs font-medium tabular-nums'>
                  {t('{{count}} models', { count: offerableList.length })}
                </span>
                {offerableList.slice(0, 5).map((m) => (
                  <Badge
                    key={m}
                    variant='secondary'
                    className='font-mono text-[11px]'
                  >
                    {m}
                  </Badge>
                ))}
                {offerableList.length > 5 && (
                  <span className='text-muted-foreground text-xs'>
                    +{offerableList.length - 5}
                  </span>
                )}
              </>
            )}
          </div>
          <Button
            type='button'
            size='sm'
            variant='outline'
            onClick={() => setOfferableDialogOpen(true)}
          >
            {t('Select offerable models')}
          </Button>
        </div>
        <Dialog
          open={offerableDialogOpen}
          onOpenChange={setOfferableDialogOpen}
        >
          <DialogContent className='flex max-h-[85vh] w-[95vw] max-w-3xl flex-col overflow-hidden'>
            <DialogHeader>
              <DialogTitle>
                {t('2. Offerable models (blank = all)')}
              </DialogTitle>
            </DialogHeader>
            <div className='min-h-0 flex-1 overflow-y-auto py-1'>
              <ModelMultiPicker
                value={offerableList}
                onChange={(next) => setAllowedModels(next.join('\n'))}
                catalog={boundCount > 0 ? covered : modelCatalog.list}
                providers={
                  boundCount > 0 ? boundProviders : modelCatalog.providers
                }
                loading={summariesQuery.isLoading}
                allowCustom
              />
            </div>
            <DialogFooter>
              <Button
                type='button'
                onClick={() => setOfferableDialogOpen(false)}
              >
                {t('Done')}
              </Button>
            </DialogFooter>
          </DialogContent>
        </Dialog>
        {/* Live coverage against the bound channels above. */}
        {offerableList.length > 0 &&
          (boundCount === 0 ? (
            <span className='text-destructive text-xs'>
              {t(
                'Bind at least one upstream channel above; offerable models cannot be saved without a channel that serves them.'
              )}
            </span>
          ) : uncovered.length > 0 ? (
            <div className='flex flex-wrap items-center gap-1 text-xs'>
              <span className='text-destructive'>
                {t('Cannot save: not served by any bound channel')}:
              </span>
              {uncovered.map((m) => (
                <Badge
                  key={m}
                  variant='destructive'
                  className='font-mono text-[11px]'
                >
                  {m}
                </Badge>
              ))}
            </div>
          ) : (
            <span className='text-xs text-emerald-600 dark:text-emerald-400'>
              {t('All offerable models are served by a bound channel.')}
            </span>
          ))}
      </Field>
      <Field label={t('3. Per-model wholesale ratios (blank = no discount)')}>
        <ModelRatioRows
          key={`${org?.id}:${ratioSeed.version}`}
          initial={ratioSeed.map}
          tokens={offerableList}
          maxRatio={2}
          onChange={(map, valid) => {
            setWholesaleRatios(map)
            setWholesaleValid(valid)
          }}
        />
        <span className='text-muted-foreground text-xs'>
          {t(
            'The reseller pays standard × this ratio per call for matching models. Exact model name beats prefix.'
          )}
        </span>
      </Field>
    </>
  )

  const showOrgFooter = true

  return (
    <Dialog open={!!org} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent
        className={
          isReseller
            ? 'flex max-h-[90vh] w-[95vw] flex-col overflow-hidden sm:max-w-5xl'
            : 'sm:max-w-md'
        }
      >
        <DialogHeader>
          <DialogTitle>
            {t('Edit Organization')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
        </DialogHeader>
        {isReseller ? (
          // min-w-0: the dialog is a grid, and without it the widest thing
          // inside (the routing table, which scrolls in its own box) sets the
          // width of everything and the whole dialog scrolls sideways.
          <Tabs
            value={tab}
            onValueChange={(v) => {
              if (!mutation.isPending) setTab(v as EditTab)
            }}
            className='flex min-h-0 min-w-0 flex-1 flex-col'
          >
            <div className='flex flex-wrap items-center justify-between gap-2'>
              <TabsList className='max-w-full overflow-x-auto'>
                <TabsTrigger value='basics'>{t('Basics')}</TabsTrigger>
                <TabsTrigger value='permissions'>
                  {t('Permissions')}
                </TabsTrigger>
                {!!org?.parent_reseller_id && (
                  <TabsTrigger value='scope'>{t('Inheritance')}</TabsTrigger>
                )}
                <TabsTrigger value='reseller' className='gap-1.5'>
                  {t('Upstream, models & pricing')}
                  {editingRoute &&
                    (useModelPicker
                      ? pickerDraft.uncoveredModels.length > 0
                      : uncovered.length > 0) && (
                      <Badge
                        variant='destructive'
                        className='h-4 min-w-4 px-1 text-[10px] tabular-nums'
                      >
                        {useModelPicker
                          ? pickerDraft.uncoveredModels.length
                          : uncovered.length}
                      </Badge>
                    )}
                </TabsTrigger>
              </TabsList>
              {tab === 'reseller' && (
                <div className='bg-muted inline-flex rounded-md p-0.5 text-xs'>
                  <button
                    type='button'
                    onClick={() => setResellerMode('model')}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      resellerMode === 'model'
                        ? 'bg-background text-foreground font-medium shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('By model (quick)')}
                  </button>
                  <button
                    type='button'
                    onClick={() => {
                      setPickerDraft(null)
                      setResellerMode('channel')
                    }}
                    className={`rounded px-2.5 py-1 transition-colors ${
                      resellerMode === 'channel'
                        ? 'bg-background text-foreground font-medium shadow-xs'
                        : 'text-muted-foreground hover:text-foreground'
                    }`}
                  >
                    {t('By channel (matrix)')}
                  </button>
                </div>
              )}
            </div>
            <TabsContent
              value='permissions'
              className='min-h-0 flex-1 space-y-4 overflow-y-auto pt-3'
            >
              {permissionFields}
            </TabsContent>
            <TabsContent
              value='basics'
              keepMounted
              className='min-h-0 flex-1 overflow-y-auto pt-3'
            >
              <div className='flex flex-col gap-3'>{basicFields}</div>
            </TabsContent>
            {!!org?.parent_reseller_id && (
              <TabsContent
                value='scope'
                className='space-y-4 overflow-auto p-2'
              >
                <div className='rounded-xl border p-4'>
                  <p className='font-semibold'>
                    {t('Tier 1 distributor')} #{org.parent_reseller_id}
                  </p>
                  <p className='text-muted-foreground mt-1 text-sm'>
                    {org.bound_channel_names?.join(', ') ||
                      t('Inherited routing')}
                  </p>
                  {!!org.bound_channel_names?.length && (
                    <label className='mt-3 flex items-center justify-between gap-2 text-sm'>
                      {t('Remove local routes and inherit from parent')}
                      <Switch
                        checked={resetRoute}
                        onCheckedChange={setResetRoute}
                      />
                    </label>
                  )}
                </div>
                <label className='grid gap-2 text-sm'>
                  {t('Available models')}
                  <NativeSelect
                    value={scope}
                    onChange={(e) => setScope(e.target.value)}
                  >
                    <NativeSelectOption value='inherit'>
                      {t('Inherited')}
                    </NativeSelectOption>
                    <NativeSelectOption value='custom'>
                      {t('Custom')}
                    </NativeSelectOption>
                    <NativeSelectOption value='none'>
                      {t('All models disabled')}
                    </NativeSelectOption>
                  </NativeSelect>
                </label>
                <InheritancePreview
                  id={org.id}
                  scope={scope}
                  reset={resetRoute}
                />
                {scope === 'custom' && (
                  <Textarea
                    aria-label={t('Available models')}
                    rows={7}
                    value={allowedModels}
                    onChange={(e) => setAllowedModels(e.target.value)}
                  />
                )}
                <p className='text-muted-foreground text-sm'>
                  {t(
                    'Only models allowed by the parent and covered by the active route can be sold.'
                  )}
                </p>
                {scope !== 'custom' && offerableList.length > 0 && (
                  <p className='text-sm'>
                    {t('Remove local restrictions')} ·{' '}
                    {offerableList.join(', ')}
                  </p>
                )}
              </TabsContent>
            )}
            <TabsContent
              value='reseller'
              keepMounted
              className={
                resellerMode === 'model'
                  ? 'flex min-h-0 flex-1 flex-col overflow-hidden pt-3'
                  : 'min-h-0 flex-1 overflow-y-auto pt-3'
              }
            >
              {org && resellerMode === 'model' ? (
                <ResellerModelPicker
                  key={org.id}
                  org={org}
                  onDraftChange={setPickerDraft}
                />
              ) : (
                /* Top to bottom: upstream channels → offerable models → wholesale. */
                <div className='flex flex-col gap-5'>
                  {org && (
                    <section className='flex flex-col gap-2'>
                      <span className='text-sm font-medium'>
                        {t('1. Upstream channels')}
                      </span>
                      <RoutingPanel
                        org={org}
                        offerableModels={offerableList}
                        onCoverageChange={(c, n, p) => {
                          setCovered(c)
                          setBoundCount(n)
                          setBoundProviders(p)
                        }}
                        embedded
                        onSaveHandle={(fn) => {
                          routingSaveRef.current = { orgId: org.id, save: fn }
                        }}
                        middle={
                          <section className='flex flex-col gap-3'>
                            {pricingFields}
                          </section>
                        }
                      />
                    </section>
                  )}
                </div>
              )}
            </TabsContent>
          </Tabs>
        ) : (
          <div className='flex flex-col gap-3'>{basicFields}</div>
        )}
        {showOrgFooter && (
          <DialogFooter className='gap-2'>
            {isReseller && (
              <span className='text-muted-foreground mr-auto self-center text-xs'>
                {t('Only changes in this tab will be saved.')}
              </span>
            )}
            <Button
              variant='outline'
              onClick={props.onClose}
              disabled={mutation.isPending}
            >
              {t('Cancel')}
            </Button>
            {wouldClearAllowlist && (
              <span className='text-destructive mr-auto self-center text-xs'>
                {t(
                  'Select at least one model. An empty list allows all models.'
                )}
              </span>
            )}
            {!pickerPending && coverageBlocked && (
              <span className='text-destructive mr-auto self-center text-xs'>
                {useModelPicker
                  ? t('{{count}} selected models have no upstream channel.', {
                      count: pickerDraft.uncoveredModels.length,
                    })
                  : boundCount === 0
                    ? t('Bind an upstream channel before saving.')
                    : t(
                        '{{count}} offerable models are not served by any bound channel.',
                        {
                          count: uncovered.length,
                        }
                      )}
              </span>
            )}
            <Button
              onClick={() => mutation.mutate()}
              disabled={
                (tab === 'basics' && !name.trim()) ||
                (tab === 'scope' &&
                  scope === 'custom' &&
                  !offerableList.length) ||
                (editingRoute &&
                  (useModelPicker ? !pickerDraft.valid : !wholesaleValid)) ||
                pickerPending ||
                wouldClearAllowlist ||
                coverageBlocked ||
                mutation.isPending
              }
              className='gap-1.5'
            >
              {mutation.isPending && (
                <Loader2 className='h-4 w-4 animate-spin' />
              )}
              {t('Save')}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  )
}

function CreditOrgDialog(props: {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const [op, setOp] = useState<CreditOrgPayload['op']>('add')
  const [dollars, setDollars] = useState('')
  const [tradeNo, setTradeNo] = useState('')
  const [remark, setRemark] = useState('')
  const [loadedId, setLoadedId] = useState<number | null>(null)

  if (org && org.id !== loadedId) {
    setLoadedId(org.id)
    setOp('add')
    setDollars('')
    setTradeNo('')
    setRemark('')
  }

  // Admins enter dollars; the API works in raw quota units, so convert before
  // submitting. "set" takes the target balance, the others an amount.
  const usd = Number(dollars) || 0
  const amount = quotaFromUSD(usd)
  const current = org?.wallet_quota ?? 0
  const resulting =
    op === 'add'
      ? current + amount
      : op === 'reduce'
        ? current - amount
        : amount

  const mutation = useMutation({
    mutationFn: () =>
      creditOrganization(org!.id, {
        op,
        quota: amount,
        trade_no: tradeNo.trim(),
        remark: remark.trim(),
      }),
    onSuccess: () => {
      toast.success(t('Balance updated'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  // An addition is an invoiced top-up and needs its trade number; taking
  // quota away needs a written reason instead.
  const hasAmount = op === 'set' ? dollars.trim() !== '' : amount > 0
  const canSubmit =
    hasAmount &&
    resulting >= 0 &&
    (op === 'add' ? tradeNo.trim().length > 0 : remark.trim().length > 0)

  return (
    <Dialog open={!!org} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Adjust organization balance')}</DialogTitle>
          <DialogDescription>
            {t(
              'Add, reduce or set this organization wallet balance in USD. Additions are recorded as invoiced top-ups; reductions as platform debits.'
            )}
          </DialogDescription>
        </DialogHeader>
        {org && (
          <div className='border-border/60 bg-muted/30 mb-1 flex items-center justify-between rounded-md border px-3 py-2 text-sm'>
            <span className='text-muted-foreground text-xs'>
              {t('Current balance')}
            </span>
            <span className='font-semibold tabular-nums'>
              {formatQuotaWithCurrency(org.wallet_quota)}
            </span>
          </div>
        )}
        <div className='flex flex-col gap-3'>
          <Tabs
            value={op}
            onValueChange={(v) => setOp(v as CreditOrgPayload['op'])}
          >
            <TabsList className='w-full'>
              <TabsTrigger value='add' className='flex-1'>
                {t('Add')}
              </TabsTrigger>
              <TabsTrigger value='reduce' className='flex-1'>
                {t('Reduce')}
              </TabsTrigger>
              <TabsTrigger value='set' className='flex-1'>
                {t('Set to')}
              </TabsTrigger>
            </TabsList>
          </Tabs>
          <Field
            label={op === 'set' ? t('New balance (USD)') : t('Amount (USD)')}
          >
            <div className='relative'>
              <span className='text-muted-foreground pointer-events-none absolute top-1/2 left-3 -translate-y-1/2 text-sm'>
                $
              </span>
              <Input
                type='number'
                min={0}
                step='0.01'
                value={dollars}
                onChange={(e) => setDollars(e.target.value)}
                className='pl-6'
              />
            </div>
            {hasAmount && (
              <span
                className={`text-xs ${resulting < 0 ? 'text-destructive' : 'text-muted-foreground'}`}
              >
                {resulting < 0
                  ? t('Balance cannot go below zero')
                  : `${t('Resulting balance')}: ${formatQuotaWithCurrency(resulting)}`}
              </span>
            )}
          </Field>
          <Field label={t('Trade No.')}>
            <Input
              value={tradeNo}
              onChange={(e) => setTradeNo(e.target.value)}
            />
          </Field>
          <Field label={t('Remark')}>
            <Textarea
              value={remark}
              onChange={(e) => setRemark(e.target.value)}
              rows={2}
            />
          </Field>
        </div>
        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={!canSubmit || mutation.isPending}
            className='gap-1.5'
          >
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {op === 'add'
              ? t('Add')
              : op === 'reduce'
                ? t('Reduce')
                : t('Set to')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

const LEDGER_PAGE_SIZE = 20

function LedgerDialog(props: {
  org: Organization | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const [page, setPage] = useState(1)

  const { data, isLoading, isFetching } = useQuery({
    queryKey: ['admin-org-ledger', org?.id, page],
    queryFn: () =>
      listOrgLedger({ id: org!.id, page, pageSize: LEDGER_PAGE_SIZE }),
    enabled: !!org,
    placeholderData: keepPreviousData,
  })

  const items = data?.items ?? []
  const total = data?.total ?? 0
  const totalPages = Math.max(1, Math.ceil(total / LEDGER_PAGE_SIZE))

  return (
    <Dialog
      open={!!org}
      onOpenChange={(o) => {
        if (!o) {
          setPage(1)
          props.onClose()
        }
      }}
    >
      <DialogContent className='sm:max-w-2xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Ledger')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
        </DialogHeader>
        {isLoading ? (
          <div className='flex h-32 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : items.length === 0 ? (
          <p className='text-muted-foreground py-8 text-center text-sm'>
            {t('No ledger entries.')}
          </p>
        ) : (
          <div className='border-border/60 max-h-[50vh] overflow-auto rounded-md border'>
            <table className='w-full text-sm'>
              <thead className='bg-muted/40 text-muted-foreground text-xs'>
                <tr>
                  <Th>{t('Type')}</Th>
                  <Th className='text-right'>{t('Quota')}</Th>
                  <Th>{t('Trade No.')}</Th>
                  <Th>{t('Remark')}</Th>
                  <Th>{t('Created')}</Th>
                </tr>
              </thead>
              <tbody className='divide-border/60 divide-y'>
                {items.map((e) => (
                  <tr key={e.id} className='hover:bg-muted/30'>
                    <Td>{e.type || '-'}</Td>
                    <Td className='text-right tabular-nums'>
                      {formatQuotaWithCurrency(e.quota)}
                    </Td>
                    <Td>
                      <span className='font-mono text-[11px]'>
                        {e.trade_no || '-'}
                      </span>
                    </Td>
                    <Td className='text-muted-foreground'>{e.remark || '-'}</Td>
                    <Td className='text-muted-foreground text-xs whitespace-nowrap'>
                      {fmtTime(e.created_time)}
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        {total > LEDGER_PAGE_SIZE && (
          <div className='flex items-center justify-center gap-3'>
            <Button
              variant='outline'
              size='sm'
              disabled={page <= 1 || isFetching}
              onClick={() => setPage((p) => Math.max(1, p - 1))}
            >
              {t('Previous')}
            </Button>
            <span className='text-muted-foreground text-xs tabular-nums'>
              {page} / {totalPages}
            </span>
            <Button
              variant='outline'
              size='sm'
              disabled={page >= totalPages || isFetching}
              onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
            >
              {t('Next')}
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

function AuditDialog(props: { org: Organization | null; onClose: () => void }) {
  const { t } = useTranslation()
  const org = props.org
  const [page, setPage] = useState(1)

  return (
    <Dialog
      open={!!org}
      onOpenChange={(o) => {
        if (!o) {
          setPage(1)
          props.onClose()
        }
      }}
    >
      <DialogContent className='sm:max-w-4xl'>
        <DialogHeader>
          <DialogTitle>
            {t('Audit log')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
        </DialogHeader>
        <AuditPanel
          queryKey={['admin-org-audit', org?.id]}
          queryFn={({ pageSize }) =>
            adminListOrgAudit({ id: org!.id, page, pageSize })
          }
          page={page}
          onPageChange={setPage}
          enabled={!!org}
        />
      </DialogContent>
    </Dialog>
  )
}

function Field(props: { label: string; children: React.ReactNode }) {
  return (
    <div className='flex flex-col gap-1.5'>
      <Label className='text-xs'>{props.label}</Label>
      {props.children}
    </div>
  )
}

function Th(props: { children: React.ReactNode; className?: string }) {
  return (
    <th className={`px-3 py-2 text-left font-medium ${props.className ?? ''}`}>
      {props.children}
    </th>
  )
}

function Td(props: { children: React.ReactNode; className?: string }) {
  return (
    <td className={`px-3 py-2 align-middle ${props.className ?? ''}`}>
      {props.children}
    </td>
  )
}

function OrgTypeBadge({
  type,
  isCustomer,
}: {
  type: OrgType
  isCustomer?: boolean
}) {
  const { t } = useTranslation()
  // A reseller-provisioned customer is stored as an enterprise org; label it
  // "Customer" so the admin list distinguishes it from a direct enterprise.
  if (isCustomer) {
    return <Badge variant='outline'>{t('Customer')}</Badge>
  }
  return (
    <Badge variant={type === 'reseller' ? 'default' : 'secondary'}>
      {type === 'reseller' ? t('Reseller') : t('Enterprise')}
    </Badge>
  )
}

function OrgStatusBadge({ status }: { status: OrgStatus }) {
  const { t } = useTranslation()
  return (
    <Badge variant={status === 'active' ? 'outline' : 'destructive'}>
      {status === 'active' ? t('Active') : t('Suspended')}
    </Badge>
  )
}

function fmtTime(unixSec: number): string {
  if (!unixSec) return '-'
  return new Date(unixSec * 1000).toLocaleString()
}

function AttachAccountDialog(props: {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const [userId, setUserId] = useState('')
  const [budget, setBudget] = useState('')
  const [registeredBy, setRegisteredBy] = useState('')
  const [loadedId, setLoadedId] = useState<number | null>(null)

  if (org && org.id !== loadedId) {
    setLoadedId(org.id)
    setUserId('')
    setBudget('')
    setRegisteredBy('')
  }

  const mutation = useMutation({
    mutationFn: () =>
      attachOrgAccount({
        org_id: org!.id,
        user_id: Number(userId) || 0,
        monthly_budget: budget.trim() === '' ? 0 : Number(budget) || 0,
        registered_by: registeredBy.trim(),
      }),
    onSuccess: () => {
      toast.success(t('Account attached'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const canSubmit = Number(userId) > 0

  return (
    <Dialog open={!!org} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Attach Account')}</DialogTitle>
          <DialogDescription>
            {t(
              'Bind an existing user to this organization by user ID. Their requests will be billed to the organization wallet. Fails if the user already belongs to an organization.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-3'>
          <Field label={t('User ID')}>
            <Input
              type='number'
              value={userId}
              onChange={(e) => setUserId(e.target.value)}
            />
          </Field>
          <Field label={t('Monthly Budget (raw units, 0 = unlimited)')}>
            <Input
              type='number'
              value={budget}
              onChange={(e) => setBudget(e.target.value)}
            />
          </Field>
          <Field label={t('Deal Registration')}>
            <Input
              value={registeredBy}
              onChange={(e) => setRegisteredBy(e.target.value)}
            />
          </Field>
        </div>
        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={mutation.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => mutation.mutate()}
            disabled={!canSubmit || mutation.isPending}
            className='gap-1.5'
          >
            {mutation.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Attach Account')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

function SsoDomainsDialog(props: {
  org: Organization | null
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const org = props.org
  const [domain, setDomain] = useState('')
  const [provider, setProvider] = useState('oidc')

  const { data, isLoading } = useQuery({
    queryKey: ['admin-org-sso-domains', org?.id],
    queryFn: () => listSsoDomains(org!.id),
    enabled: !!org,
  })

  const { data: providers } = useQuery({
    queryKey: ['admin-sso-providers'],
    queryFn: listSsoProviders,
    enabled: !!org,
    staleTime: 60_000,
  })

  // Keep the selection valid: once the enabled-provider list loads, snap to the
  // first available one if the current pick is not among them.
  if (providers?.length && !providers.some((p) => p.slug === provider)) {
    setProvider(providers[0].slug)
  }

  const invalidate = () =>
    queryClient.invalidateQueries({
      queryKey: ['admin-org-sso-domains', org?.id],
    })

  const addMutation = useMutation({
    mutationFn: () => addSsoDomain(org!.id, domain.trim(), provider.trim()),
    onSuccess: () => {
      toast.success(t('SSO domain added'))
      setDomain('')
      setProvider('oidc')
      invalidate()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const deleteMutation = useMutation({
    mutationFn: (domainId: number) => deleteSsoDomain(org!.id, domainId),
    onSuccess: () => {
      toast.success(t('SSO domain removed'))
      invalidate()
    },
    onError: (e) => toast.error(e instanceof Error ? e.message : String(e)),
  })

  const domains = data ?? []
  const noProviders = !!providers && providers.length === 0
  const canAdd =
    domain.trim().length > 0 &&
    provider.trim().length > 0 &&
    !noProviders &&
    !addMutation.isPending

  return (
    <Dialog
      open={!!org}
      onOpenChange={(o) => {
        if (!o) {
          setDomain('')
          setProvider('oidc')
          props.onClose()
        }
      }}
    >
      <DialogContent className='sm:max-w-lg'>
        <DialogHeader>
          <DialogTitle>
            {t('SSO Domains')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
          <DialogDescription>
            {t(
              'New users signing in with an email at one of these domains through the matching provider are automatically added to this organization.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex items-end gap-2'>
          <div className='flex-1'>
            <Field label={t('Domain')}>
              <Input
                value={domain}
                placeholder='example.com'
                onChange={(e) => setDomain(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && canAdd) addMutation.mutate()
                }}
              />
            </Field>
          </div>
          <div className='w-40'>
            <Field label={t('SSO Provider')}>
              <NativeSelect
                className='w-full'
                value={provider}
                onChange={(e) => setProvider(e.target.value)}
                disabled={!providers || providers.length === 0}
              >
                {(providers ?? []).map((p) => (
                  <NativeSelectOption key={p.slug} value={p.slug}>
                    {p.name}
                  </NativeSelectOption>
                ))}
              </NativeSelect>
            </Field>
          </div>
          <Button
            onClick={() => addMutation.mutate()}
            disabled={!canAdd}
            className='gap-1.5'
          >
            {addMutation.isPending && (
              <Loader2 className='h-4 w-4 animate-spin' />
            )}
            {t('Add')}
          </Button>
        </div>
        {noProviders && (
          <p className='text-muted-foreground text-xs'>
            {t(
              'No OAuth providers are enabled. Enable an SSO/OAuth login method first.'
            )}
          </p>
        )}
        {isLoading ? (
          <div className='flex h-24 items-center justify-center'>
            <Loader2 className='text-muted-foreground h-5 w-5 animate-spin' />
          </div>
        ) : domains.length === 0 ? (
          <p className='text-muted-foreground py-6 text-center text-sm'>
            {t('No SSO domains configured.')}
          </p>
        ) : (
          <div className='border-border/60 max-h-[40vh] overflow-auto rounded-md border'>
            <table className='w-full text-sm'>
              <thead className='bg-muted/40 text-muted-foreground text-xs'>
                <tr>
                  <Th>{t('Domain')}</Th>
                  <Th>{t('Provider')}</Th>
                  <Th>{t('Created')}</Th>
                  <Th className='text-right'>{t('Action')}</Th>
                </tr>
              </thead>
              <tbody className='divide-border/60 divide-y'>
                {domains.map((d) => (
                  <tr key={d.id} className='hover:bg-muted/30'>
                    <Td className='font-mono text-[13px]'>{d.domain}</Td>
                    <Td className='font-mono text-[13px]'>{d.provider}</Td>
                    <Td className='text-muted-foreground text-xs whitespace-nowrap'>
                      {fmtTime(d.created_time)}
                    </Td>
                    <Td className='text-right'>
                      <Button
                        size='sm'
                        variant='ghost'
                        className='text-destructive hover:text-destructive h-7 gap-1.5'
                        onClick={() => deleteMutation.mutate(d.id)}
                        disabled={deleteMutation.isPending}
                      >
                        <Trash2 className='h-3.5 w-3.5' />
                        {t('Delete')}
                      </Button>
                    </Td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

function toUnix(date?: Date): number | undefined {
  return date ? Math.floor(date.getTime() / 1000) : undefined
}

function UsageDialog(props: { org: Organization | null; onClose: () => void }) {
  const { t } = useTranslation()
  const org = props.org
  const [range, setRange] = useState<{ start?: Date; end?: Date }>(() => ({
    start: dayjs().startOf('day').toDate(),
    end: dayjs().endOf('day').toDate(),
  }))

  const from = toUnix(range.start)
  const to = toUnix(range.end)

  const { data, isLoading } = useQuery({
    queryKey: ['admin-org-usage', org?.id, from, to],
    queryFn: () => getOrgUsage(org!.id, from, to),
    enabled: !!org,
    placeholderData: keepPreviousData,
  })

  const isReseller = org?.type === 'reseller'
  const { data: customers } = useQuery({
    queryKey: ['admin-org-customers', org?.id],
    queryFn: () => adminListOrgCustomers(org!.id),
    enabled: !!org && isReseller,
    staleTime: 60_000,
  })

  return (
    <Dialog
      open={!!org}
      onOpenChange={(o) => {
        if (!o) props.onClose()
      }}
    >
      <DialogContent className='max-h-[90vh] overflow-y-auto sm:max-w-[min(96vw,1180px)]'>
        <DialogHeader>
          <DialogTitle>
            {t('Usage')}
            {org ? ` — ${org.name}` : ''}
          </DialogTitle>
        </DialogHeader>
        <div className='mb-1 w-full sm:w-auto sm:min-w-[280px]'>
          <CompactDateTimeRangePicker
            start={range.start}
            end={range.end}
            onChange={setRange}
          />
        </div>
        <Tabs defaultValue='report'>
          <TabsList>
            <TabsTrigger value='report'>{t('Usage')}</TabsTrigger>
            <TabsTrigger value='records'>{t('Call Records')}</TabsTrigger>
          </TabsList>
          <TabsContent value='report' className='pt-3'>
            <div className='max-h-[55vh] overflow-auto'>
              {isReseller ? (
                <ResellerUsageReport
                  report={data}
                  isLoading={isLoading}
                  showPlatformDiscount
                />
              ) : (
                <UsageReport report={data} isLoading={isLoading} />
              )}
            </div>
          </TabsContent>
          <TabsContent value='records' className='pt-3'>
            {org && (
              <div className='max-h-[55vh] overflow-auto'>
                <CustomerFilteredCallRecords
                  customers={customers ?? []}
                  fetchLogs={(customerId, p) =>
                    adminListOrgLogs({ id: org.id, from, to, customerId, ...p })
                  }
                  onExport={(customerId) =>
                    exportAdminOrgLogs(org.id, from, to, customerId)
                  }
                  queryKeyBase={`admin-org-logs-${org.id}-${from}-${to}`}
                />
              </div>
            )}
          </TabsContent>
        </Tabs>
      </DialogContent>
    </Dialog>
  )
}
