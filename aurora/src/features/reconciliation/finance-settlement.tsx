/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Download, Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { AcquiringFeesDialog } from './acquiring-fees-dialog'
import { ChargebackForm } from './chargeback-form'
import {
  acquiringFeeScheduleText,
  clawbackResellerDebt,
  closeSettlementPeriod,
  exportSettlementItems,
  getAcquiringFees,
  type FinancePayableRow,
} from './finance-api'
import { AdjustDialog, PayoutDialog } from './settlement-dialogs'
import { cell, quota, right } from './settlement-fields'
import { Adjustments, Payouts, SettlementItems } from './settlement-history'

export function FinanceSettlement(props: { payables: FinancePayableRow[] }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [period, setPeriod] = useState('')
  const [paying, setPaying] = useState<FinancePayableRow | null>(null)
  const [adjusting, setAdjusting] = useState<FinancePayableRow | null>(null)
  const [debiting, setDebiting] = useState<FinancePayableRow | null>(null)
  const [editingFees, setEditingFees] = useState(false)
  const { data: fees } = useQuery({
    queryKey: ['admin-acquiring-fees'],
    queryFn: getAcquiringFees,
  })

  const refresh = () => {
    queryClient.invalidateQueries({ queryKey: ['admin-finance-report'] })
    queryClient.invalidateQueries({ queryKey: ['admin-settlement-items'] })
    queryClient.invalidateQueries({ queryKey: ['admin-reseller-payouts'] })
    queryClient.invalidateQueries({
      queryKey: ['admin-settlement-adjustments'],
    })
  }

  const close = useMutation({
    mutationFn: () => closeSettlementPeriod(period),
    onSuccess: (res) => {
      toast.success(
        t('Month closed: {{items}} new items, {{adjustments}} adjustments', {
          items: res.items,
          adjustments: res.adjustments,
        })
      )
      refresh()
    },
    onError: (e) => handleServerError(e),
  })
  const exportItems = useMutation({
    mutationFn: () => exportSettlementItems(period || undefined),
    onError: (e) => handleServerError(e),
  })
  const debit = useMutation({
    mutationFn: (row: FinancePayableRow) =>
      clawbackResellerDebt(row.reseller_org_id),
    onSuccess: () => {
      toast.success(t('Debt taken from the distributor wallet'))
      setDebiting(null)
      refresh()
    },
    onError: (e) => handleServerError(e),
  })

  return (
    <section className='flex flex-col gap-3'>
      <div className='flex flex-col gap-0.5'>
        <h3 className='text-sm font-semibold'>
          {t('Commission owed to distributors')}
        </h3>
        <p className='text-muted-foreground text-xs'>
          {t(
            'Commission on customers that top up directly: the customer price less the wholesale price of what they used. Opening and closing are as of the ends of this period; held and due are as of now. A month is closed on the 3rd of the next one, and a customer who paid by card has its commission held for 120 days.'
          )}
        </p>
        <p className='text-muted-foreground flex flex-wrap items-center gap-x-2 gap-y-1 text-xs'>
          <span>
            {t(
              'Each top-up of such a customer also takes a payment processing fee off the distributor account, listed under adjustments: {{fees}}.',
              { fees: fees ? acquiringFeeScheduleText(fees.schedule) : '…' }
            )}
          </span>
          <Button
            size='sm'
            variant='outline'
            className='h-6 px-2 text-xs'
            disabled={!fees}
            onClick={() => setEditingFees(true)}
          >
            {t('Processing fees')}
          </Button>
        </p>
      </div>

      {props.payables.length === 0 ? (
        <p className='text-muted-foreground py-6 text-center text-sm'>
          {t('No distributor has earned commission yet.')}
        </p>
      ) : (
        <div className='border-border/60 overflow-x-auto rounded-md border'>
          <table className='w-full text-sm'>
            <thead className='bg-muted/40 text-muted-foreground text-xs'>
              <tr>
                <th className={`${cell} text-left font-medium`}>
                  {t('Distributor')}
                </th>
                <th className={`${right} font-medium`}>{t('Opening')}</th>
                <th className={`${right} font-medium`}>{t('Accrued')}</th>
                <th className={`${right} font-medium`}>{t('Adjusted')}</th>
                <th className={`${right} font-medium`}>{t('Paid out')}</th>
                <th className={`${right} font-medium`}>{t('Closing')}</th>
                <th className={`${right} font-medium`}>{t('Held now')}</th>
                <th className={`${right} font-medium`}>{t('Due now')}</th>
                <th className={`${right} font-medium`}>{t('Action')}</th>
              </tr>
            </thead>
            <tbody className='divide-border/60 divide-y'>
              {props.payables.map((row) => (
                <tr key={row.reseller_org_id}>
                  <td className={`${cell} font-medium`}>{row.reseller_name}</td>
                  <td className={`${right} text-muted-foreground`}>
                    {quota(row.opening)}
                  </td>
                  <td className={right}>{quota(row.accrued)}</td>
                  <td className={`${right} text-muted-foreground`}>
                    {quota(row.adjusted)}
                  </td>
                  <td className={right}>{quota(row.paid)}</td>
                  <td className={`${right} font-medium`}>
                    {quota(row.closing)}
                  </td>
                  <td className={`${right} text-muted-foreground`}>
                    {quota(row.held)}
                  </td>
                  <td
                    className={`${right} font-medium ${row.due < 0 ? 'text-destructive' : ''}`}
                  >
                    {quota(row.due)}
                  </td>
                  <td className={right}>
                    <div className='flex justify-end gap-2'>
                      {row.due > 0 && (
                        <Button size='sm' onClick={() => setPaying(row)}>
                          {t('Record payout')}
                        </Button>
                      )}
                      {row.due < 0 && (
                        <Button
                          size='sm'
                          variant='outline'
                          className='text-destructive'
                          onClick={() => setDebiting(row)}
                        >
                          {t('Debit wallet')}
                        </Button>
                      )}
                      <Button
                        size='sm'
                        variant='outline'
                        onClick={() => setAdjusting(row)}
                      >
                        {t('Adjust')}
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className='flex flex-wrap items-end gap-2'>
        <div className='flex flex-col gap-1.5'>
          <Label htmlFor='settlement-period' className='text-xs'>
            {t('Settlement month')}
          </Label>
          <Input
            id='settlement-period'
            type='month'
            value={period}
            onChange={(e) => setPeriod(e.target.value)}
            className='w-44'
          />
        </div>
        <Button
          size='sm'
          variant='outline'
          disabled={!period || close.isPending}
          onClick={() => close.mutate()}
          className='gap-1.5'
        >
          {close.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
          {t('Close this month')}
        </Button>
        <Button
          size='sm'
          variant='outline'
          disabled={exportItems.isPending}
          onClick={() => exportItems.mutate()}
          className='gap-1.5'
        >
          <Download className='h-3.5 w-3.5' />
          {t('Export settlements')}
        </Button>
      </div>

      <ChargebackForm />
      <SettlementItems period={period} />
      <Adjustments />
      <Payouts />

      {fees && (
        <AcquiringFeesDialog
          open={editingFees}
          schedule={fees.schedule}
          providers={fees.providers}
          onClose={() => setEditingFees(false)}
        />
      )}
      <PayoutDialog
        row={paying}
        onClose={() => setPaying(null)}
        onSaved={refresh}
      />
      <AdjustDialog
        row={adjusting}
        onClose={() => setAdjusting(null)}
        onSaved={refresh}
      />
      <ConfirmDialog
        open={!!debiting}
        onOpenChange={(open) => !open && setDebiting(null)}
        title={t('Take this debt from the distributor wallet?')}
        desc={t(
          '{{name}} owes {{amount}}: reversed payments and negative commission exceed what is payable. The whole amount is deducted from its wallet, or nothing if the wallet holds less.',
          {
            name: debiting?.reseller_name ?? '',
            amount: quota(-(debiting?.due ?? 0)),
          }
        )}
        destructive
        isLoading={debit.isPending}
        confirmText={t('Debit wallet')}
        handleConfirm={() => debiting && debit.mutate(debiting)}
      />
    </section>
  )
}
export { ChargebackForm } from './chargeback-form'
