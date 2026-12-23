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
import { keepPreviousData, useMutation, useQuery } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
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
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { Textarea } from '@/components/ui/textarea'
import { creditOrganization, listOrgLedger } from './api'
import { Field, Td, Th } from './organization-fields'
import { fmtTime } from './organization-format'
import type { CreditOrgPayload, Organization } from './types'

export function CreditOrgDialog(props: {
  org: Organization | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const org = props.org
  const [op, setOp] =
    useState<Exclude<CreditOrgPayload['op'], 'classify'>>('add')
  const [dollars, setDollars] = useState('')
  const [tradeNo, setTradeNo] = useState('')
  const [remark, setRemark] = useState('')

  // Admins enter dollars; the API works in raw quota units, so convert before
  // submitting. "set" takes the target balance, the others an amount.
  const usd = Number(dollars) || 0
  const amount = quotaFromUSD(usd)
  const reseller = org?.type === 'reseller'
  const original = reseller && !org.parent_reseller_id && !!org.wallet_quota
  const classify = original && !org.direct_quota && !org.platform_quota
  const clearing =
    reseller &&
    !classify &&
    ((!!org.wallet_quota && (!!org.direct_quota || !!org.platform_quota)) ||
      (!!org.direct_quota && !!org.platform_quota))
  const [source, setSource] = useState<CreditOrgPayload['source']>(
    !reseller || classify || (org.direct_quota && org.platform_quota)
      ? undefined
      : org.parent_reseller_id || org.direct_quota
        ? 'direct'
        : org.platform_quota
          ? 'grant'
          : undefined
  )
  const current =
    reseller && !classify
      ? ((source === 'direct' ? org.direct_quota : org.platform_quota) ?? 0)
      : (org?.wallet_quota ?? 0)
  const resulting = {
    add: current + amount,
    reduce: current - amount,
    set: amount,
  }[op]
  const mutation = useMutation({
    mutationFn: () =>
      creditOrganization(org!.id, {
        source,
        expected: reseller && !classify ? current : undefined,
        op: classify ? 'classify' : clearing ? 'set' : op,
        quota: classify ? current : clearing ? 0 : amount,
        trade_no: tradeNo.trim(),
        remark: remark.trim(),
      }),
    onSuccess: () => {
      toast.success(t('Balance updated'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => handleServerError(e),
  })

  // An addition is an invoiced top-up and needs its trade number; taking
  // quota away needs a written reason instead.
  const hasAmount = op === 'set' ? dollars.trim() !== '' : amount > 0
  const canSubmit =
    classify || clearing
      ? !!source && !!remark.trim()
      : (!reseller || !!source) &&
        hasAmount &&
        resulting >= 0 &&
        (op === 'add' ? tradeNo.trim().length > 0 : remark.trim().length > 0)

  return (
    <Dialog open={!!org} onOpenChange={(o) => !o && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>
            {clearing
              ? t('Clear selected account')
              : classify
                ? t('Classify balance')
                : t('Adjust organization balance')}
          </DialogTitle>
          <DialogDescription>
            {classify
              ? t(
                  'Verify the original balance and choose one account. This moves the full balance without recording another payment.'
                )
              : reseller
                ? t(
                    'Use one funding mode at a time. Clear the current balance and any debt before switching.'
                  )
                : t(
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
              {formatQuotaWithCurrency(current)}
            </span>
          </div>
        )}
        <div className='flex flex-col gap-3'>
          {reseller && (
            <Tabs
              value={source ?? 'none'}
              onValueChange={(v) => setSource(v as CreditOrgPayload['source'])}
            >
              <TabsList className='w-full'>
                <TabsTrigger
                  value='direct'
                  disabled={!!org.platform_quota && !clearing}
                >
                  {t('Direct top-up')}
                </TabsTrigger>
                {!org.parent_reseller_id && (
                  <TabsTrigger
                    value='grant'
                    disabled={!!org.direct_quota && !clearing}
                  >
                    {t('Platform credit allowance')}
                  </TabsTrigger>
                )}
              </TabsList>
            </Tabs>
          )}
          {clearing && (
            <p className='text-destructive text-sm'>
              {t(
                'A prior transaction left a separate balance. Reconcile it first. This clears only the selected account to zero.'
              )}
            </p>
          )}
          {!classify && !clearing && (
            <>
              <Tabs value={op} onValueChange={(v) => setOp(v as typeof op)}>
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
                label={
                  op === 'set' ? t('New balance (USD)') : t('Amount (USD)')
                }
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
            </>
          )}
          <Field label={t('Remark')}>
            <Textarea
              maxLength={200}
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
            {clearing
              ? t('Clear selected account')
              : classify
                ? t('Classify balance')
                : op === 'add'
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

export const LEDGER_PAGE_SIZE = 20

export function LedgerDialog(props: {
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
