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
import { useState } from 'react'
import {
  keepPreviousData,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Inbox, Loader2, Plus, RefreshCw } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { formatQuotaWithCurrency } from '@/lib/currency'
import { distributorTierLabel } from '@/lib/distributor'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ErrorState } from '@/components/error-state'
import { SectionPageLayout } from '@/components/layout'
import type { CustomerSection } from '@/components/layout/config/admin-workspace'
import { AdminBindRequests } from '@/features/reseller-binding/admin-bind-requests'
import { listOrganizations } from './api'
import { ApplicationsPanel } from './applications'
import { CreateOrgDialog } from './create-org-dialog'
import { DistributionAlerts } from './distribution-impact'
import { DistributionRow } from './distribution-row'
import { EditOrgDialog } from './edit-organization'
import { ResellerModelsSummaryCell } from './models-summary'
import { AttachAccountDialog, SsoDomainsDialog } from './organization-access'
import { AuditDialog, UsageDialog } from './organization-activity'
import { CreditOrgDialog, LedgerDialog } from './organization-balances'
import { OrgStatusBadge, OrgTypeBadge, Td, Th } from './organization-fields'
import { ResellerModelsDetailDialog } from './reseller-models-detail-dialog'
import type { Organization } from './types'

const PAGE_SIZE = 20

type OrgCategory =
  | 'distributors'
  | 'direct'
  | 'all'
  | 'enterprise'
  | 'customer'
  | 'primary'
  | 'secondary'

export function OrganizationsAdmin(props: {
  section: CustomerSection
  orgId?: number
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const directory = props.section === 'directory'
  const approvals = props.section === 'approvals'
  const distributors = props.section === 'distributors'
  const [search, setSearch] = useState(props.orgId ? '#' + props.orgId : '')
  const [parent, setParent] = useState('')
  const [state, setState] = useState('')
  const [category, setCategory] = useState<OrgCategory>(
    props.section === 'directory' || props.section === 'approvals'
      ? 'all'
      : props.section === 'distributors' && !props.orgId
        ? 'primary'
        : props.section
  )
  const parentLabel =
    category === 'customer' ? t('Direct distributor ID') : t('Parent ID')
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
          }[props.section]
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
            {(distributors || directory || props.section === 'customer') &&
              category !== 'primary' && (
                <Input
                  className='w-32'
                  inputMode='numeric'
                  aria-label={parentLabel}
                  placeholder={parentLabel}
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
                  {distributors && (
                    <>
                      <NativeSelectOption value='below'>
                        {t('Below cost')}
                      </NativeSelectOption>
                      <NativeSelectOption value='empty'>
                        {t('Insufficient balance')}
                      </NativeSelectOption>
                      <NativeSelectOption value='debt'>
                        {t('Outstanding balances')}
                      </NativeSelectOption>
                      <NativeSelectOption value='unavailable'>
                        {t('No available models')}
                      </NativeSelectOption>
                    </>
                  )}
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
          {props.section === 'direct' && (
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
            onClick={() => void invalidate()}
            disabled={isFetching}
          >
            {isFetching ? (
              <Loader2 className='h-3.5 w-3.5 animate-spin' />
            ) : (
              <RefreshCw className='h-3.5 w-3.5' />
            )}
            {t('Refresh')}
          </Button>
          {props.section !== 'customer' && category !== 'secondary' && (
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
        {distributors && (
          <DistributionAlerts
            state={state}
            select={(value) => {
              setPage(1)
              setState(value)
              setCategory('distributors')
              setSearch('')
              setParent('')
            }}
          />
        )}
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
                      <DistributionRow key={o.id} org={o}>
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
                          {o.type === 'reseller' ? (
                            <div className='space-y-1 text-xs'>
                              {!o.parent_reseller_id && !!o.wallet_quota && (
                                <div className='text-amber-700 dark:text-amber-400'>
                                  {t('Original balance pending review')} ·{' '}
                                  {formatQuotaWithCurrency(o.wallet_quota)}
                                </div>
                              )}
                              {(o.direct_wallet || !!o.direct_quota) && (
                                <div>
                                  {t('Direct top-up balance')} ·{' '}
                                  {formatQuotaWithCurrency(o.direct_quota ?? 0)}
                                </div>
                              )}
                              {(o.parent_reseller_id
                                ? !o.direct_wallet || !!o.wallet_quota
                                : o.platform_wallet || !!o.platform_quota) && (
                                <div>
                                  {o.parent_reseller_id
                                    ? t('Credit from primary distributor')
                                    : t('Platform credit allowance')}{' '}
                                  ·{' '}
                                  {formatQuotaWithCurrency(
                                    o.parent_reseller_id
                                      ? o.wallet_quota
                                      : (o.platform_quota ?? 0)
                                  )}
                                </div>
                              )}
                              {!o.parent_reseller_id &&
                                !o.wallet_quota &&
                                !o.direct_wallet &&
                                !o.platform_wallet &&
                                t('No funding mode selected')}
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
                              disabled={
                                !!o.parent_reseller_id &&
                                !!o.wallet_quota &&
                                !o.direct_quota
                              }
                              onClick={() => setCreditOrg(o)}
                            >
                              {o.type === 'reseller' &&
                              !o.platform_quota &&
                              !o.direct_quota &&
                              !o.parent_reseller_id &&
                              o.wallet_quota !== 0
                                ? t('Classify balance')
                                : t('Adjust balance')}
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
                      </DistributionRow>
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
              : props.section === 'direct'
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
          key={attachOrg?.id}
          org={attachOrg}
          onClose={() => setAttachOrg(null)}
          onSaved={() => refetch()}
        />
        <CreditOrgDialog
          key={creditOrg?.id}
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
