import { useId, useState } from 'react'
import { useForm } from 'react-hook-form'
import { zodResolver } from '@hookform/resolvers/zod'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { v4 as uuid } from 'uuid'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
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
    defaultValues: { user: '', email: '', name: '' },
  })
  const { errors, isValid } = form.formState
  const submit = useMutation({
    mutationFn: (values: InviteFields) =>
      inviteDistributor(
        recipientMode === 'email'
          ? { email: values.email.trim() }
          : { user_id: Number(values.user) },
        values.name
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
        disabled={!props.data?.manage_children}
        title={
          !props.data?.manage_children
            ? t('Enable secondary distributor management before inviting.')
            : undefined
        }
        onClick={() => {
          form.reset()
          setRecipientMode('email')
          setOpen(true)
        }}
      >
        <Plus />
        {t('Invite distributor')}
      </Button>
      {props.data && !props.data.manage_children && (
        <p className='text-muted-foreground text-xs'>
          {t('Enable secondary distributor management before inviting.')}
        </p>
      )}
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('Invite distributor')}
        desc={t(
          'Set up the secondary distributor’s organization now. Price and enable each model after they join; no models are available until then.'
        )}
        disabled={!isValid}
        confirmText={t('Invite distributor')}
        isLoading={submit.isPending}
        handleConfirm={form.handleSubmit((values) => submit.mutate(values))}
      >
        <div className='grid gap-2'>
          <Tabs
            value={recipientMode}
            onValueChange={(value) => {
              setRecipientMode(value as 'email' | 'user')
              // Clearing the other recipient field must not validate the empty
              // value, or the untouched input shows an error on tab switch.
              form.setValue('user', '', { shouldValidate: false })
              form.setValue('email', '', { shouldValidate: false })
              form.clearErrors(['user', 'email'])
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
        </div>
      </ConfirmDialog>
    </>
  )
}

export function GrantCreditDialog(props: {
  child: SubReseller
  wallet?: number
  canReclaim: boolean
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
  const [reclaim, setReclaim] = useState(false)
  const canGrant =
    !child.direct_wallet && child.status === 'active' && !child.parent_paused
  const canReclaim = props.canReclaim && child.wallet_quota > 0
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
        variant={
          canGrant && !child.awaiting_prices && child.wallet_quota <= 0
            ? 'default'
            : 'outline'
        }
        disabled={!uncertain && !canGrant && !canReclaim}
        onClick={() => {
          if (!uncertain) {
            setReclaim(!canGrant)
            form.reset()
            setRequest(uuid())
            setReason('')
          }
          setOpen(true)
        }}
      >
        {child.direct_wallet ? t('Reclaim credit') : t('Manage credit')}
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
        disabled={
          !uncertain && (invalid || (reclaim ? !canReclaim : !canGrant))
        }
        handleConfirm={form.handleSubmit(() => submit.mutate())}
      >
        <div className='grid gap-2'>
          <p>
            {t('Credit from primary distributor')} · {money(child.wallet_quota)}
          </p>
          {props.canReclaim && (
            <Tabs
              value={reclaim ? 'reclaim' : 'grant'}
              onValueChange={(v) => {
                setReclaim(v === 'reclaim')
                form.reset()
                setReason('')
                setRequest(uuid())
              }}
            >
              <TabsList className='w-full'>
                <TabsTrigger
                  value='grant'
                  disabled={!canGrant || uncertain || submit.isPending}
                >
                  {t('Grant credit')}
                </TabsTrigger>
                <TabsTrigger
                  value='reclaim'
                  disabled={!canReclaim || uncertain || submit.isPending}
                >
                  {t('Reclaim credit')}
                </TabsTrigger>
              </TabsList>
            </Tabs>
          )}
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
                aria-describedby={id + 'reason-help'}
                maxLength={200}
                readOnly={uncertain || submit.isPending}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
              {!reason.trim() && (
                <p
                  id={id + 'reason-help'}
                  role='alert'
                  className='text-destructive text-xs'
                >
                  {t('Enter a reason before reclaiming credit.')}
                </p>
              )}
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
