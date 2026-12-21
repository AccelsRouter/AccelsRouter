/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'
import { registerOrgChargeback } from './finance-api'
import { quota } from './settlement-fields'

export function ChargebackForm() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [reversedOrder, setReversedOrder] = useState('')
  const [confirmReversal, setConfirmReversal] = useState(false)
  const reversal = useMutation({
    mutationFn: () => registerOrgChargeback(reversedOrder.trim()),
    onSuccess: (res) => {
      toast.success(
        res.spent > 0
          ? t(
              'Payment reversed. {{amount}} had already been spent; the commission on it was taken back.',
              { amount: quota(res.spent) }
            )
          : t('Payment reversed and taken back from the wallet in full.')
      )
      setConfirmReversal(false)
      setReversedOrder('')
      for (const key of [
        'admin-finance-report',
        'admin-settlement-items',
        'admin-reseller-payouts',
        'admin-settlement-adjustments',
        'admin-topup-list',
      ])
        void queryClient.invalidateQueries({ queryKey: [key] })
    },
    onError: (e) => {
      setConfirmReversal(false)
      handleServerError(e)
    },
  })
  return (
    <>
      {' '}
      <div className='flex flex-wrap items-end gap-2'>
        <div className='flex flex-col gap-1.5'>
          <Label htmlFor='reversed-order' className='text-xs'>
            {t('Order number of a reversed organization payment')}
          </Label>
          <Input
            id='reversed-order'
            value={reversedOrder}
            onChange={(e) => setReversedOrder(e.target.value)}
            className='w-72 font-mono text-xs'
          />
        </div>
        <Button
          size='sm'
          variant='outline'
          className='text-destructive'
          disabled={!reversedOrder.trim() || reversal.isPending}
          onClick={() => setConfirmReversal(true)}
        >
          {t('Register chargeback')}
        </Button>
      </div>
      <ConfirmDialog
        open={confirmReversal}
        onOpenChange={setConfirmReversal}
        title={t('Register this payment as reversed?')}
        desc={
          <>
            {t(
              'Use this when a payment channel has taken back a completed payment into an organization wallet, for example a card chargeback. The order {{order}} is marked failed and the amount is deducted from the wallet as far as it still holds it; commission earned on the part already spent is taken back from the distributor. This cannot be undone.',
              { order: reversedOrder.trim() }
            )}{' '}
            {t(
              'After commissions are reversed, unpaid principal becomes a wallet debt and future credits repay it first.'
            )}
          </>
        }
        destructive
        isLoading={reversal.isPending}
        confirmText={t('Register chargeback')}
        handleConfirm={() => reversal.mutate()}
      />
    </>
  )
}
