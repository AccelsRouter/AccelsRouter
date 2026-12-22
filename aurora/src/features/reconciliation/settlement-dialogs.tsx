/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { quotaFromUSD } from '@/lib/currency'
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
import { Label } from '@/components/ui/label'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import {
  addSettlementAdjustment,
  registerPayout,
  type FinancePayableRow,
} from './finance-api'
import { localDate, quota } from './settlement-fields'

export function PayoutDialog(props: {
  row: FinancePayableRow | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [money, setMoney] = useState('')
  const [currency, setCurrency] = useState('USD')
  const [method, setMethod] = useState<'bank' | 'crypto'>('bank')
  const [reference, setReference] = useState('')
  const [invoiceNo, setInvoiceNo] = useState('')
  const [remark, setRemark] = useState('')
  const [paidOn, setPaidOn] = useState('')
  const [loadedFor, setLoadedFor] = useState<number | null>(null)

  const row = props.row
  if (row && row.reseller_org_id !== loadedFor) {
    setLoadedFor(row.reseller_org_id)
    setMoney('')
    setCurrency('USD')
    setMethod('bank')
    setReference('')
    setInvoiceNo('')
    setRemark('')
    setPaidOn(localDate(new Date()))
  }
  if (!row && loadedFor !== null) setLoadedFor(null)

  const save = useMutation({
    mutationFn: () =>
      registerPayout({
        reseller_org_id: row!.reseller_org_id,
        money: Number(money),
        currency: currency.trim(),
        method,
        reference: reference.trim(),
        invoice_no: invoiceNo.trim(),
        remark: remark.trim(),
        // Noon of the chosen day; the server brings a later moment back to now.
        paid_time: Math.floor(new Date(`${paidOn}T12:00:00`).getTime() / 1000),
      }),
    onSuccess: () => {
      toast.success(t('Payout recorded'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => handleServerError(e),
  })
  const today = localDate(new Date())
  const valid =
    Number(money) > 0 &&
    reference.trim() !== '' &&
    paidOn !== '' &&
    paidOn <= today

  return (
    <Dialog open={!!row} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Record payout')}</DialogTitle>
          <DialogDescription>
            {t(
              'Records a payment you have already sent to {{name}}. It settles everything due to it now: {{amount}}. The settled amount is computed by the server when you save.',
              {
                name: row?.reseller_name ?? '',
                amount: quota(row?.due ?? 0),
              }
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-3'>
          <div className='grid grid-cols-[1fr_6rem] gap-2'>
            <div className='flex flex-col gap-1.5'>
              <Label className='text-xs'>{t('Amount sent')}</Label>
              <Input
                type='number'
                min={0}
                step='0.01'
                value={money}
                onChange={(e) => setMoney(e.target.value)}
              />
            </div>
            <div className='flex flex-col gap-1.5'>
              <Label className='text-xs'>{t('Currency')}</Label>
              <Input
                value={currency}
                maxLength={8}
                onChange={(e) => setCurrency(e.target.value)}
              />
            </div>
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Paid on')}</Label>
            <Input
              type='date'
              max={today}
              value={paidOn}
              onChange={(e) => setPaidOn(e.target.value)}
            />
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Method')}</Label>
            <NativeSelect
              className='w-full'
              value={method}
              onChange={(e) =>
                setMethod(e.target.value === 'crypto' ? 'crypto' : 'bank')
              }
            >
              <NativeSelectOption value='bank'>
                {t('Bank transfer')}
              </NativeSelectOption>
              <NativeSelectOption value='crypto'>
                {t('Crypto transfer')}
              </NativeSelectOption>
            </NativeSelect>
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Bank or on-chain reference')}</Label>
            <Input
              value={reference}
              maxLength={128}
              onChange={(e) => setReference(e.target.value)}
            />
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>
              {t('Commission invoice no. (optional)')}
            </Label>
            <Input
              value={invoiceNo}
              maxLength={64}
              onChange={(e) => setInvoiceNo(e.target.value)}
            />
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Remark')}</Label>
            <Input
              value={remark}
              maxLength={255}
              onChange={(e) => setRemark(e.target.value)}
            />
          </div>
        </div>
        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={save.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => save.mutate()}
            disabled={!valid || save.isPending}
            className='gap-1.5'
          >
            {save.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Record payout')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}

export function AdjustDialog(props: {
  row: FinancePayableRow | null
  onClose: () => void
  onSaved: () => void
}) {
  const { t } = useTranslation()
  const [amount, setAmount] = useState('')
  const [remark, setRemark] = useState('')
  const [loadedFor, setLoadedFor] = useState<number | null>(null)

  const row = props.row
  if (row && row.reseller_org_id !== loadedFor) {
    setLoadedFor(row.reseller_org_id)
    setAmount('')
    setRemark('')
  }
  if (!row && loadedFor !== null) setLoadedFor(null)

  const usd = Number(amount)
  const valid = Number.isFinite(usd) && usd !== 0 && remark.trim() !== ''
  const save = useMutation({
    mutationFn: () =>
      addSettlementAdjustment({
        reseller_org_id: row!.reseller_org_id,
        quota: Math.sign(usd) * quotaFromUSD(Math.abs(usd)),
        remark: remark.trim(),
      }),
    onSuccess: () => {
      toast.success(t('Adjustment saved'))
      props.onSaved()
      props.onClose()
    },
    onError: (e) => handleServerError(e),
  })

  return (
    <Dialog open={!!row} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Adjust commission')}</DialogTitle>
          <DialogDescription>
            {t(
              'Corrects what {{name}} is owed. A positive amount is owed to the distributor, a negative one is taken back; it is settled with the next payout.',
              { name: row?.reseller_name ?? '' }
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='flex flex-col gap-3'>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Amount (USD, signed)')}</Label>
            <Input
              type='number'
              step='0.01'
              value={amount}
              onChange={(e) => setAmount(e.target.value)}
            />
          </div>
          <div className='flex flex-col gap-1.5'>
            <Label className='text-xs'>{t('Reason')}</Label>
            <Input
              value={remark}
              maxLength={255}
              onChange={(e) => setRemark(e.target.value)}
            />
          </div>
        </div>
        <DialogFooter className='gap-2'>
          <Button
            variant='outline'
            onClick={props.onClose}
            disabled={save.isPending}
          >
            {t('Cancel')}
          </Button>
          <Button
            onClick={() => save.mutate()}
            disabled={!valid || save.isPending}
            className='gap-1.5'
          >
            {save.isPending && <Loader2 className='h-4 w-4 animate-spin' />}
            {t('Save')}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
