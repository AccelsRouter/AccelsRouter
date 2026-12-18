import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import { v4 as uuid } from 'uuid'
import { formatQuotaWithCurrency, quotaFromUSD } from '@/lib/currency'
import { handleServerError } from '@/lib/handle-server-error'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  inviteDistributor,
  grantDistributor,
  type SubReseller,
} from '@/features/organization-console/api'
import { Field, MONEY_OPTS } from '@/features/organization-console/shared'

export function InviteDistributorDialog(props: { id: number }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const [name, setName] = useState('')
  const [user, setUser] = useState('')
  const [rate, setRate] = useState('100')

  const invalid =
    !Number.isSafeInteger(Number(user)) ||
    Number(user) <= 0 ||
    !/^[\p{L}\p{Nd} _-]{3,64}$/u.test(name.trim()) ||
    !Number.isInteger(Number(rate)) ||
    Number(rate) < 1 ||
    Number(rate) > 200
  const submit = useMutation({
    mutationFn: () =>
      inviteDistributor(Number(user), name.trim(), Number(rate)),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['sub-resellers', props.id] })
      toast.success(
        t('Eligible users can accept in Organization within 7 days.')
      )
      setOpen(false)
    },
    onError: (e) => handleServerError(e),
  })
  return (
    <>
      <Button
        onClick={() => {
          setName('')
          setRate('100')
          setUser('')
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
          'The rate is a percentage of list price. Requests below cost are blocked.'
        )}
        disabled={invalid}
        confirmText={t('Invite distributor')}
        isLoading={submit.isPending}
        handleConfirm={() => submit.mutate()}
      >
        <div className='space-y-3'>
          <Field label={t('User ID')}>
            <Input
              aria-label={t('User ID')}
              inputMode='numeric'
              value={user}
              onChange={(e) => setUser(e.target.value)}
            />
          </Field>
          <Field label={t('Organization name')}>
            <Input
              aria-label={t('Organization name')}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </Field>
          <Field label={t('Purchase rate (%)')}>
            <Input
              aria-label={t('Purchase rate')}
              type='number'
              min={1}
              max={200}
              value={rate}
              onChange={(e) => setRate(e.target.value)}
            />
          </Field>
        </div>
      </ConfirmDialog>
    </>
  )
}

export function GrantCreditDialog(props: { id: number; child: SubReseller }) {
  const { t } = useTranslation()
  const client = useQueryClient()
  const [open, setOpen] = useState(false)
  const child = props.child
  const [usd, setUsd] = useState('')
  const [request, setRequest] = useState('')
  const quota = quotaFromUSD(Number(usd) || 0)

  const invalid = !Number.isSafeInteger(quota) || quota <= 0
  const money = (value: number) => formatQuotaWithCurrency(value, MONEY_OPTS)
  const submit = useMutation({
    mutationFn: () => grantDistributor(child.id, quota, request),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey: ['sub-resellers', props.id] })
      void client.invalidateQueries({ queryKey: ['reseller-ledger'] })
      void client.invalidateQueries({ queryKey: ['reseller-audit'] })
      setOpen(false)
    },
    onError: (e) => handleServerError(e),
  })
  return (
    <>
      <Button
        variant='outline'
        disabled={child.status !== 'active'}
        onClick={() => {
          setRequest(uuid())
          setUsd('')
          setOpen(true)
        }}
      >
        {t('Grant credit')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={child.name}
        desc={t(
          'Credit limits are consumed per request. Your wallet pays at your cost price.'
        )}
        disabled={invalid}
        confirmText={t('Grant credit')}
        isLoading={submit.isPending}
        handleConfirm={() => submit.mutate()}
      >
        <div className='space-y-2'>
          <Field label={t('Amount (USD)')}>
            <Input
              aria-label={t('Amount (USD)')}
              type='number'
              min='0'
              value={usd}
              onChange={(e) => setUsd(e.target.value)}
            />
          </Field>
          {!invalid && (
            <p className='text-muted-foreground text-sm'>
              {money(child.wallet_quota)} → {money(child.wallet_quota + quota)}
            </p>
          )}
        </div>
      </ConfirmDialog>
    </>
  )
}
