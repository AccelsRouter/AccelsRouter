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
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import dayjs from '@/lib/dayjs'
import {
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { exportAdminOrgLogs } from '@/features/organization-console/api'
import { AuditPanel } from '@/features/organization-console/audit-panel'
import { CustomerFilteredCallRecords } from '@/features/organization-console/customer-filtered-call-records'
import { UsageReport } from '@/features/organization-console/usage-report'
import { ResellerUsageReport } from '@/features/reseller-console/usage-report'
import { CompactDateTimeRangePicker } from '@/features/usage-logs/components/compact-date-time-range-picker'
import {
  adminListOrgAudit,
  adminListOrgCustomers,
  adminListOrgLogs,
  getOrgUsage,
} from './api'
import type { Organization } from './types'

export function AuditDialog(props: {
  org: Organization | null
  onClose: () => void
}) {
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

function toUnix(date?: Date): number | undefined {
  return date ? Math.floor(date.getTime() / 1000) : undefined
}

export function UsageDialog(props: {
  org: Organization | null
  onClose: () => void
}) {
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
