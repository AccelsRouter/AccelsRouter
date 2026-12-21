/*
What the platform owes each distributor for its direct top-up customers, and
the work finance does on it: close a month, record a payout already made,
correct an amount, or take a debt out of the distributor's wallet.
*/
import { Fragment, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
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
import {
  paymentChannelName,
  saveAcquiringFees,
  type AcquiringFee,
  type AcquiringFeeSchedule,
} from './finance-api'

// One row of the fee form: what the administrator typed, as text. A channel
// row left empty follows the default.
type FeeDraft = { rate: string; fixed: string }

function followsDefault(draft: FeeDraft): boolean {
  return draft.rate.trim() === '' && draft.fixed.trim() === ''
}

function feeDraft(fee: AcquiringFee | undefined): FeeDraft {
  if (!fee) return { rate: '', fixed: '' }
  return {
    rate: String(Number((fee.rate * 100).toFixed(4))),
    fixed: String(fee.fixed),
  }
}

export function AcquiringFeesDialog(props: {
  open: boolean
  schedule: AcquiringFeeSchedule
  providers: string[]
  onClose: () => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [base, setBase] = useState<FeeDraft>(feeDraft(props.schedule.default))
  const [channels, setChannels] = useState<Record<string, FeeDraft>>({})
  const [wasOpen, setWasOpen] = useState(false)

  if (props.open !== wasOpen) {
    setWasOpen(props.open)
    if (props.open) {
      setBase(feeDraft(props.schedule.default))
      setChannels(
        Object.fromEntries(
          props.providers.map((provider) => [
            provider,
            feeDraft(props.schedule.providers[provider]),
          ])
        )
      )
    }
  }

  const feeOf = (draft: FeeDraft): AcquiringFee => ({
    rate: Number(draft.rate || 0) / 100,
    fixed: Number(draft.fixed || 0),
  })
  const inRange = (draft: FeeDraft) => {
    const fee = feeOf(draft)
    return (
      fee.rate >= 0 && fee.rate <= 0.5 && fee.fixed >= 0 && fee.fixed <= 100
    )
  }
  const valid =
    base.rate.trim() !== '' &&
    inRange(base) &&
    Object.values(channels).every(inRange)

  const save = useMutation({
    mutationFn: () =>
      saveAcquiringFees({
        default: feeOf(base),
        providers: Object.fromEntries(
          Object.entries(channels)
            .filter(([, draft]) => !followsDefault(draft))
            .map(([provider, draft]) => [provider, feeOf(draft)])
        ),
      }),
    onSuccess: () => {
      toast.success(t('Processing fees saved'))
      queryClient.invalidateQueries({ queryKey: ['admin-acquiring-fees'] })
      props.onClose()
    },
    onError: (e) => handleServerError(e),
  })

  const rows: { key: string; label: string; draft: FeeDraft }[] = [
    { key: '', label: t('Default'), draft: base },
    ...props.providers.map((provider) => ({
      key: provider,
      label: paymentChannelName(provider),
      draft: channels[provider] ?? { rate: '', fixed: '' },
    })),
  ]
  const change = (key: string, draft: FeeDraft) => {
    if (key === '') setBase(draft)
    else setChannels({ ...channels, [key]: draft })
  }

  return (
    <Dialog open={props.open} onOpenChange={(open) => !open && props.onClose()}>
      <DialogContent className='sm:max-w-md'>
        <DialogHeader>
          <DialogTitle>{t('Processing fees')}</DialogTitle>
          <DialogDescription>
            {t(
              'What a top-up of a customer that pays for itself costs its distributor: a share of the payment plus a fixed amount, taken off the distributor account when the payment completes. A channel left empty uses the default. A change applies to payments completed from then on.'
            )}
          </DialogDescription>
        </DialogHeader>
        <div className='grid grid-cols-[1fr_7rem_8rem] items-center gap-x-2 gap-y-2'>
          <span className='text-muted-foreground text-xs'>
            {t('Payment channel')}
          </span>
          <span className='text-muted-foreground text-xs'>
            {t('Share of the payment (%)')}
          </span>
          <span className='text-muted-foreground text-xs'>
            {t('Fixed fee (USD)')}
          </span>
          {rows.map((row) => (
            <Fragment key={row.key}>
              <span className='text-sm'>{row.label}</span>
              <Input
                type='number'
                min={0}
                max={50}
                step='0.01'
                aria-label={`${row.label} ${t('Share of the payment (%)')}`}
                placeholder={
                  row.key === ''
                    ? ''
                    : followsDefault(row.draft)
                      ? base.rate
                      : '0'
                }
                value={row.draft.rate}
                onChange={(e) =>
                  change(row.key, { ...row.draft, rate: e.target.value })
                }
              />
              <Input
                type='number'
                min={0}
                max={100}
                step='0.01'
                aria-label={`${row.label} ${t('Fixed fee (USD)')}`}
                placeholder={
                  followsDefault(row.draft) ? base.fixed || '0' : '0'
                }
                value={row.draft.fixed}
                onChange={(e) =>
                  change(row.key, { ...row.draft, fixed: e.target.value })
                }
              />
            </Fragment>
          ))}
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
