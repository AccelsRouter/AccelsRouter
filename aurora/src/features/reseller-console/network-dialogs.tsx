import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toIntlLocale } from '@/i18n/languages'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { v4 as uuid } from 'uuid'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import { formatNumber } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { ratioForModel } from '@/lib/wholesale-ratio'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Tabs, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  inviteDistributor,
  grantDistributor,
  changeDistributor,
  type DistributorNetworkData,
  type SubReseller,
} from '@/features/organization-console/api'
import { MONEY_OPTS } from '@/features/organization-console/shared'
import {
  invitation,
  amount,
  type InviteFields,
  type AmountFields,
} from './lib/distributor-forms'

export function InvitePriceComparison(props: {
  costRanges?: Record<string, { min: number; max: number }>
  quote: number
}) {
  const { t, i18n } = useTranslation()
  const locale = toIntlLocale(i18n.resolvedLanguage || i18n.language)
  const ranges = Object.values(props.costRanges ?? {}).filter(
    (range) => Number.isFinite(range.min) && Number.isFinite(range.max)
  )
  const min = Math.min(...ranges.map((range) => range.min))
  const max = Math.max(...ranges.map((range) => range.max))
  const cost = ranges.length
    ? `${formatNumber(min * 100, locale)}%${min === max ? '' : `–${formatNumber(max * 100, locale)}%`}`
    : '—'
  const quote = Number.isFinite(props.quote)
    ? `${formatNumber(props.quote, locale)}%`
    : '—'

  return (
    <div className='bg-muted/40 grid gap-1.5 rounded-md border p-3 text-sm'>
      <div className='flex items-center justify-between gap-2'>
        <span>{t('Your purchase cost (available models and sources)')}</span>
        <strong className='tabular-nums'>{cost}</strong>
      </div>
      <div className='flex items-center justify-between gap-2'>
        <span>{t('Secondary distributor’s default purchase rate')}</span>
        <strong className='tabular-nums'>{quote}</strong>
      </div>
      <p className='text-muted-foreground text-xs'>
        {t(
          'Costs vary by model and source; the secondary rate is a default quote, not your cost or the customer price.'
        )}
      </p>
    </div>
  )
}

export function InviteDistributorDialog(props: {
  id: number
  data?: DistributorNetworkData
}) {
  const { t } = useTranslation()
  const id = useId()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [recipientMode, setRecipientMode] = useState<'email' | 'user'>('email')
  const form = useForm<InviteFields>({
    resolver: zodResolver(invitation),
    mode: 'onChange',
    defaultValues: { user: '', email: '', name: '', rate: '100' },
  })
  const { errors, isValid } = form.formState
  const percent = Number(form.watch('rate'))
  const catalog = props.data?.catalog ?? []
  const unavailable = catalog.filter(
    (m) => ratioForModel(m, props.data?.rates ?? {}) > percent / 100
  )
  const submit = useMutation({
    mutationFn: (values: InviteFields) =>
      inviteDistributor(
        recipientMode === 'email'
          ? { email: values.email.trim() }
          : { user_id: Number(values.user) },
        values.name,
        Number(values.rate)
      ),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['sub-resellers', props.id] })
      toast.success(
        recipientMode === 'email'
          ? t('Invitation email sent. The link expires in 7 days.')
          : t('Eligible users can accept in Organization within 7 days.')
      )
      setOpen(false)
    },
    onError: (e) => handleServerError(e),
  })
  return (
    <>
      <Button
        onClick={() => {
          form.reset()
          setRecipientMode('email')
          setOpen(true)
        }}
      >
        <Plus />
        {t('Invite distributor')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('Invite distributor')}
        desc={t(
          'Set up the invited secondary distributor’s organization and your default purchase rate for them.'
        )}
        disabled={
          !isValid || unavailable.length === props.data?.catalog?.length
        }
        confirmText={t('Invite distributor')}
        isLoading={submit.isPending}
        handleConfirm={form.handleSubmit((values) => submit.mutate(values))}
      >
        <div className='grid gap-2'>
          <Tabs
            value={recipientMode}
            onValueChange={(value) => {
              setRecipientMode(value as 'email' | 'user')
              form.setValue('user', '', { shouldValidate: true })
              form.setValue('email', '', { shouldValidate: true })
            }}
          >
            <TabsList className='w-full'>
              <TabsTrigger value='email' className='flex-1'>
                {t('Invite by email')}
              </TabsTrigger>
              <TabsTrigger value='user' className='flex-1'>
                {t('Existing user ID')}
              </TabsTrigger>
            </TabsList>
          </Tabs>
          {recipientMode === 'email' ? (
            <>
              <Label htmlFor={id + 'email'}>{t('Invited email')}</Label>
              <Input
                id={id + 'email'}
                type='email'
                autoComplete='email'
                {...form.register('email')}
              />
              {errors.email && (
                <p role='alert' className='text-destructive text-xs'>
                  {t('Please enter a valid email address')}
                </p>
              )}
              <p className='text-muted-foreground text-xs'>
                {t(
                  'New users join as secondary distributors when they register with this email through the link. Existing users sign in and accept.'
                )}
              </p>
            </>
          ) : (
            <>
              <Label htmlFor={id + 'uid'}>{t('User ID')}</Label>
              <Input
                id={id + 'uid'}
                inputMode='numeric'
                {...form.register('user')}
              />
              {errors.user && (
                <p role='alert' className='text-destructive text-xs'>
                  {t('Invalid user ID')}
                </p>
              )}
            </>
          )}
          <Label htmlFor={id + 'name'}>
            {t('Secondary distributor organization name')}
          </Label>
          <Input
            id={id + 'name'}
            aria-describedby={id + 'name-help'}
            {...form.register('name')}
          />
          <p id={id + 'name-help'} className='text-muted-foreground text-xs'>
            {t(
              'This new organization is created for the invitee when they join. It is not your organization name or their username.'
            )}
          </p>
          {errors.name && (
            <p role='alert' className='text-destructive text-xs'>
              {t('Use 3–64 letters, digits, spaces, underscores or hyphens.')}
            </p>
          )}
          <Label htmlFor={id + 'rate'}>
            {t('Secondary distributor default purchase rate (%)')}
          </Label>
          <Input
            id={id + 'rate'}
            type='number'
            min={1}
            max={200}
            aria-describedby={id + 'rate-help'}
            {...form.register('rate')}
          />
          <p id={id + 'rate-help'} className='text-muted-foreground text-xs'>
            {t(
              'Based on each model’s list price: 100% is full price, 80% is 80% of list price. This is what the secondary distributor pays you, not the price they charge customers. Models below your cost are unavailable.'
            )}
          </p>
          {errors.rate && (
            <p role='alert' className='text-destructive text-xs'>
              {t('Enter an integer from 1 to 200.')}
            </p>
          )}
          <InvitePriceComparison
            costRanges={props.data?.cost_ranges}
            quote={percent}
          />
          <p className='text-sm'>
            {t('Available models')} · {catalog.length - unavailable.length} /{' '}
            {catalog.length}
          </p>
          {unavailable.length > 0 && (
            <details className='text-muted-foreground max-h-32 overflow-y-auto text-sm'>
              <summary>{t('Below cost')}</summary>
              {unavailable.join(', ')}
            </details>
          )}
        </div>
      </ConfirmDialog>
    </>
  )
}

export function GrantCreditDialog(props: {
  id: number
  child: SubReseller
  wallet?: number
  reclaim?: boolean
}) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const id = useId()
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState('')
  const [request, setRequest] = useState('')
  const [uncertain, setUncertain] = useState(false)
  const form = useForm<AmountFields>({
    resolver: zodResolver(amount),
    mode: 'onChange',
    defaultValues: { usd: '' },
  })
  const { errors, isValid } = form.formState
  const quota = quotaFromUSD(Number(form.watch('usd')) || 0)
  const child = props.child
  const reclaim = props.reclaim
  const max = reclaim ? child.wallet_quota : props.wallet
  const invalid =
    !isValid ||
    (max !== undefined && quota > max) ||
    (reclaim && !reason.trim())
  const money = (n: number) => formatQuotaWithCurrency(n, MONEY_OPTS)
  const label = reclaim ? t('Reclaim credit') : t('Grant credit')
  const submit = useMutation({
    mutationFn: () =>
      reclaim
        ? changeDistributor({
            child_id: child.id,
            action: 'reclaim',
            request_id: request,
            quota,
            reason,
          })
        : grantDistributor(child.id, quota, request),
    onSuccess: () => {
      for (const key of [
        'sub-resellers',
        'reseller-ledger',
        'reseller-audit',
        'reseller-self',
      ])
        void client.invalidateQueries({ queryKey: [key] })
      setUncertain(false)
      setOpen(false)
    },
    onError: (e) => {
      setUncertain(true)
      handleServerError(e)
    },
  })
  return (
    <>
      <Button
        variant='outline'
        disabled={
          !uncertain &&
          (reclaim
            ? child.wallet_quota <= 0
            : child.status !== 'active' || child.parent_paused)
        }
        onClick={() => {
          if (!uncertain) {
            form.reset()
            setRequest(uuid())
            setReason('')
          }
          setOpen(true)
        }}
      >
        {label}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={child.name}
        desc={t(
          'Only the credit limit changes. Your wallet balance stays the same.'
        )}
        confirmText={uncertain ? t('Retry') : label}
        isLoading={submit.isPending}
        disabled={!uncertain && invalid}
        handleConfirm={form.handleSubmit(() => submit.mutate())}
      >
        <div className='grid gap-2'>
          <Label htmlFor={id}>{t('Amount (USD)')}</Label>
          <Input
            id={id}
            readOnly={uncertain || submit.isPending}
            type='number'
            min='0'
            {...form.register('usd')}
          />
          {reclaim && (
            <>
              <Label htmlFor={id + 'reason'}>{t('Reason')}</Label>
              <Input
                id={id + 'reason'}
                maxLength={200}
                readOnly={uncertain || submit.isPending}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </>
          )}
          {max !== undefined && (
            <p className='text-muted-foreground text-xs'>
              {t('Maximum')} · {money(max)}
            </p>
          )}
          {(errors.usd || (max !== undefined && quota > max)) && (
            <p role='alert' className='text-destructive text-xs'>
              {t('Invalid amount')}
            </p>
          )}
          {!invalid && !uncertain && (
            <p className='text-sm tabular-nums'>
              {money(child.wallet_quota)} →{' '}
              {money(child.wallet_quota + (reclaim ? -quota : quota))}
            </p>
          )}
          {uncertain && (
            <div role='alert' className='text-sm'>
              {t('Check the ledger before starting a new request.')}
              <Button
                variant='link'
                onClick={() => {
                  setUncertain(false)
                  setOpen(false)
                }}
              >
                {t('Checked')}
              </Button>
            </div>
          )}
        </div>
      </ConfirmDialog>
    </>
  )
}
