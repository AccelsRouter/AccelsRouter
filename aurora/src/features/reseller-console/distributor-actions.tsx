import { useId, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { handleServerError } from '@/lib/handle-server-error'
import { ratioForModel } from '@/lib/wholesale-ratio'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ConfirmDialog } from '@/components/confirm-dialog'
import {
  changeDistributor,
  type DistributorNetworkData,
  type SubReseller,
} from '@/features/organization-console/api'
import type { OrgSelf } from '@/features/organization-console/types'
import { rate } from './lib/distributor-forms'
import { GrantCreditDialog } from './network-dialogs'

function useTerms() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: changeDistributor,
    onSettled: () => {
      for (const key of [
        'sub-resellers',
        'reseller-self',
        'reseller-audit',
        'org-context',
        'reseller-customers',
      ])
        void client.invalidateQueries({ queryKey: [key] })
    },
    onError: (e) => handleServerError(e),
  })
}
export function DistributorActions(props: {
  id: number
  child: SubReseller
  data: DistributorNetworkData
}) {
  const { t } = useTranslation()
  const id = useId()
  const child = props.child
  const current = Math.round((child.rates['*'] ?? 1) * 100)
  const [value, setValue] = useState('')
  const [action, setAction] = useState<'pause' | 'resume' | 'price'>('price')
  const [open, setOpen] = useState(false)
  const mutation = useTerms()
  const toggle = child.parent_paused ? t('Resume') : t('Pause')
  const pricing = action === 'price'
  const blocked =
    open && pricing
      ? props.data.catalog.filter(
          (name) =>
            ratioForModel(name, { ...child.rates, '*': Number(value) / 100 }) <
            ratioForModel(name, props.data.rates)
        )
      : []
  const invalid = pricing
    ? !rate.safeParse(value).success ||
      blocked.length === props.data.catalog.length
    : !value.trim()
  const start = (mode: typeof action) => {
    setAction(mode)
    setValue(mode === 'price' ? String(current) : '')
    setOpen(true)
  }
  return (
    <>
      <GrantCreditDialog id={props.id} child={child} reclaim />
      <Button
        variant='outline'
        onClick={() => start(child.parent_paused ? 'resume' : 'pause')}
      >
        {toggle}
      </Button>
      <Button
        variant='outline'
        disabled={child.parent_paused || child.status !== 'active'}
        onClick={() => start('price')}
      >
        {t('Purchase rate')}{' '}
        {child.pending_percent > 0 &&
          ' · ' + t('Pending') + ' ' + child.pending_percent + '%'}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={child.name}
        desc={
          pricing
            ? t(
                'Increases require acceptance. Reductions apply to new requests immediately.'
              )
            : t('Direct-pay customers keep access to their own balance.')
        }
        disabled={invalid}
        isLoading={mutation.isPending}
        confirmText={pricing ? t('Save') : toggle}
        handleConfirm={() =>
          mutation.mutate(
            {
              child_id: child.id,
              action,
              config_version: child.config_version,
              percent: pricing ? Number(value) : undefined,
              reason: pricing ? undefined : value,
            },
            { onSuccess: () => setOpen(false) }
          )
        }
      >
        <Label htmlFor={id}>
          {pricing ? t('Purchase rate (%)') : t('Reason')}
        </Label>
        <Input
          id={id}
          maxLength={200}
          type={pricing ? 'number' : 'text'}
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
        {pricing && (
          <p>
            {current}% → {value}%
          </p>
        )}
        {blocked.length > 0 && (
          <p className='text-destructive max-h-32 overflow-auto text-xs'>
            {t('Below cost')} · {blocked.join(', ')}
          </p>
        )}
      </ConfirmDialog>
    </>
  )
}

export function PendingRate(props: { org: OrgSelf }) {
  const { t } = useTranslation()
  const mutation = useTerms()
  const org = props.org
  const [open, setOpen] = useState(false)
  if (!org.pending_percent || org.parent_paused || org.status !== 'active')
    return null
  const decide = (action: 'accept' | 'decline') =>
    mutation.mutate(
      {
        action,
        percent: org.pending_percent,
        config_version: org.config_version,
      },
      { onSuccess: () => setOpen(false) }
    )
  const summary =
    Math.round((org.wholesale_ratios?.['*'] ?? 1) * 100) +
    '% → ' +
    org.pending_percent +
    '%'
  return (
    <div className='bg-muted/40 flex flex-wrap items-center gap-3 rounded-lg border p-3'>
      <strong>
        {t('Purchase rate')} · {summary}
      </strong>
      <Button disabled={mutation.isPending} onClick={() => setOpen(true)}>
        {t('Accept')}
      </Button>
      <Button
        variant='outline'
        disabled={mutation.isPending}
        onClick={() => decide('decline')}
      >
        {t('Decline')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={summary}
        desc={t(
          'Accepting changes your cost for new requests. Review customer prices first.'
        )}
        handleConfirm={() => decide('accept')}
        isLoading={mutation.isPending}
        confirmText={t('Accept')}
      />
    </div>
  )
}
